package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Basa-Futura/basa-cli/internal/fail"
)

// statusError maps HTTP status onto the CLI's exit-code contract. Each branch
// tells the operator what to do, not what went wrong internally.
//
// Every error the API answers carries one envelope (see APIError), so the
// server's reason and request id are attached to whatever error results:
// commands branch on the reason, and the request id is printed for support.
func (c *Client) statusError(status int, header http.Header, body []byte) error {
	if status >= 200 && status < 300 {
		return nil
	}

	apiErr := parseAPIError(body, header)
	e := c.mapStatus(status, header, body, apiErr)
	e.Reason = apiErr.Reason
	if e.RequestID == "" {
		e.RequestID = apiErr.RequestID
	}
	return e
}

func (c *Client) mapStatus(status int, header http.Header, body []byte, apiErr APIError) *fail.Error {
	msg, hint := apiErr.Message, apiErr.Hint

	switch status {
	case http.StatusUnauthorized:
		return fail.TokenRejected(c.env, c.envNamed)

	case http.StatusForbidden:
		// The server's message and hint are in the operator's language and are
		// the same words the web app shows, so they win over anything invented
		// here. The fallbacks are for a 403 from something in front of the API.
		if msg == "" {
			msg = "You do not have access to that."
		}
		if hint == "" {
			hint = forbiddenHint(apiErr.Reason)
		}
		// The token lacks the endpoint's ability (web PR 691 gave this 403 a
		// reason). Its fix is a new token, not an administrator, so a command
		// that can say which login to redo tells it apart with errors.Is.
		switch apiErr.Reason {
		case fail.ReasonMissingAbility:
			return fail.Because(fail.CodeForbidden, msg, hint, fail.ErrMissingAbility)
		case fail.ReasonTokenScope:
			// A policy refused what the token was granted, not the caller's
			// role: a filter that answers from another kind of record the
			// token cannot read (web PR 705). Only the command knows which.
			return fail.Because(fail.CodeForbidden, msg, hint, fail.ErrTokenScope)
		case fail.ReasonTeamPermission, fail.ReasonExplicitOverride:
			// The documented role codes (Forbidden response, openapi), in
			// either spelling once normalised: the caller's role or an
			// override on the team. A command that knows
			// the team and what was refused can say so in its own words.
			return fail.Because(fail.CodeForbidden, msg, hint, fail.ErrTeamRole)
		case fail.ReasonTeamDisabled:
			return fail.Because(fail.CodeForbidden, msg, hint, fail.ErrTeamDisabled)
		}
		return fail.Forbidden(msg, hint)

	case http.StatusMethodNotAllowed:
		// The path exists but not for this method: a write sent to a server
		// from before that write, where only the read is routed.
		return fail.Because(fail.CodeUsage,
			fmt.Sprintf("The %s environment does not accept this request (405).", c.env),
			"It may need a newer Basa server.",
			fail.ErrNotOffered,
		)

	case http.StatusNotFound:
		return fail.NotFound("That does not exist, or you cannot see it.")

	case http.StatusTooManyRequests:
		return fail.RateLimited(retryAfter(header, time.Now()))

	case http.StatusUnprocessableEntity:
		// The top-level message names the first problem and counts the rest
		// ("(and 1 more error)"). With more than one, every message is shown,
		// one a line, so each names the flag to fix.
		if msgs := fieldErrors(body); len(msgs) > 1 {
			return fail.Usage(strings.Join(msgs, "\n"))
		}
		if msg == "" {
			msg = "The request was rejected as invalid."
		}
		return fail.Usage(msg)

	case http.StatusPreconditionFailed:
		// A write's If-Match was stale: the record changed since it was read,
		// and nothing was written. A command words this for what it was doing;
		// the server's own copy is the fallback.
		if msg == "" {
			msg = "The record changed since it was read, so nothing was saved."
		}
		return fail.StaleVersion(msg, hint)

	case http.StatusPreconditionRequired:
		// basa sends If-Match on every write that depends on a read, and
		// none on the rest (a tag set), so a 428 means basa
		// built the request wrong. Nothing the operator typed can fix it.
		return fail.UsageHint(
			"The server refused the edit because basa sent no version with it (428).",
			"This is a bug in basa — report it with the command you ran.",
		)

	case http.StatusBadRequest:
		// The two cursor refusals are about a --cursor the operator typed,
		// so they are theirs to fix, not basa's bug. The server's sentence
		// says what was wrong; the hint says what to do in basa's terms.
		switch apiErr.Reason {
		case fail.ReasonCursorInvalid:
			if msg == "" {
				msg = "That --cursor is not one basa can use."
			}
			return fail.UsageHint(msg, "Copy it exactly from basa's \"Next:\" line, or run the command again without --cursor to start from the first page.")
		case fail.ReasonCursorMismatch:
			if msg == "" {
				msg = "That --cursor belongs to a listing with other filters or another order."
			}
			return fail.UsageHint(msg, "Run it with the same filters as the page it came from (--limit may change), or drop --cursor to start again.")
		}
		fallthrough

	case http.StatusUnsupportedMediaType:
		// json_object_required, json_required: basa built the request, so these
		// are basa's bug, not the operator's typo. The server's sentence says
		// what was wrong with it.
		if msg == "" {
			msg = fmt.Sprintf("The server could not accept the request basa sent (%d).", status)
		}
		return fail.UsageHint(msg, "This is a bug in basa — report it with the command you ran.")

	case http.StatusServiceUnavailable:
		// Unlike the other 5xx, a 503 is often something the operator can act
		// on, by waiting: search answers one when its query times out, and says
		// so. When the server explains itself, that beats "report it". A bare
		// 503 — a proxy, maintenance mode — still gets the generic answer.
		if msg != "" {
			return fail.UsageHint(msg, "Wait a moment and try again.")
		}

	case http.StatusGatewayTimeout:
		// Answered by the edge, not the API — the body is an HTML page — so
		// there is no message to relay, only the fact that it was slow.
		return fail.GatewayTimeout(c.env)
	}

	if status >= 500 {
		return fail.ServerErrorWithID(c.env, status, apiErr.RequestID)
	}

	if msg != "" {
		return fail.UsageHint(msg, hint)
	}
	return fail.Usagef("Unexpected response from the server (%d).", status)
}

// forbiddenHint is what to do about a 403 whose body gave no hint of its own.
// Only the reasons with a fix the operator can carry out are named; the rest
// fall back to asking an administrator, which is always true of a refusal.
func forbiddenHint(reason string) string {
	switch reason {
	case fail.ReasonMissingAbility, fail.ReasonTokenScope:
		return "This login cannot do that. Log in again and tick it on the consent page, or use a token that has it."
	case fail.ReasonTeamDisabled:
		return "Use another of your teams with --team, or ask a Basa administrator."
	case fail.ReasonTeamMembership:
		return "It belongs to a team you are not in. Pick the right one with --team."
	case fail.ReasonAPIAccessDisabled, "":
		return "Ask a Basa administrator to enable API access for you."
	default:
		return "Ask a Basa administrator if you need access."
	}
}

// APIError is the body of every error the API answers (the spec's ApiError):
// message and hint for people, reason for code, errors on a 422, and the
// request id for support.
type APIError struct {
	Message   string              `json:"message"`
	Reason    string              `json:"reason"`
	Hint      string              `json:"hint,omitempty"`
	Errors    map[string][]string `json:"errors,omitempty"`
	RequestID string              `json:"request_id"`
}

// parseAPIError reads the error envelope. A body that is not one — a proxy's
// HTML page — yields an empty envelope rather than an error: the status still
// decides what the operator is told. The request id falls back to the
// X-Request-Id header, which every response carries, so a 502 from the
// platform after the API answered still has something to quote.
func parseAPIError(body []byte, header http.Header) APIError {
	var e APIError
	_ = json.Unmarshal(body, &e)
	e.Reason = normaliseReason(e.Reason)
	if e.RequestID == "" {
		e.RequestID = strings.TrimSpace(header.Get("X-Request-Id"))
	}
	return e
}

// normaliseReason maps the pre-2026-12-03 spelling (`denied.token-scope`)
// onto the current one (`token_scope`), so a server still being rolled out
// is branched on the same way. Harmless against a current server, whose codes
// already have this form.
func normaliseReason(reason string) string {
	reason = strings.TrimPrefix(reason, "denied.")
	return strings.ReplaceAll(reason, "-", "_")
}

// retryAfter reads RFC 9110's Retry-After, which is either a count of seconds
// or an HTTP date. Laravel's throttle sends seconds; the date form is parsed
// too, so a proxy or CDN in front of the API cannot make the CLI go quiet about
// how long the wait is.
//
// now is a parameter rather than a call to time.Now so the date branch is
// testable without sleeping. A zero return means "the server did not say" —
// including a header that has already elapsed, which is no longer a wait.
func retryAfter(header http.Header, now time.Time) time.Duration {
	raw := strings.TrimSpace(header.Get("Retry-After"))
	if raw == "" {
		return 0
	}

	if secs, err := strconv.ParseInt(raw, 10, 64); err == nil {
		if secs <= 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}

	if when, err := http.ParseTime(raw); err == nil {
		if wait := when.Sub(now); wait > 0 {
			return wait
		}
	}

	return 0
}

// fieldErrors is every message in a 422's `errors`, in the order the server
// listed the fields (which is the order of its rules), each message once. It
// walks the object rather than decoding it into a map, because a map would
// shuffle that order on every run.
func fieldErrors(body []byte) []string {
	var payload struct {
		Errors json.RawMessage `json:"errors"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || len(payload.Errors) == 0 {
		return nil
	}

	dec := json.NewDecoder(bytes.NewReader(payload.Errors))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}

	var out []string
	seen := map[string]bool{}
	for dec.More() {
		if _, err := dec.Token(); err != nil { // the field name
			return nil
		}
		var msgs []string
		if err := dec.Decode(&msgs); err != nil {
			return nil
		}
		for _, m := range msgs {
			if m != "" && !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}

	return out
}

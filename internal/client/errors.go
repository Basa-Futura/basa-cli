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
func (c *Client) statusError(status int, header http.Header, body []byte) error {
	if status >= 200 && status < 300 {
		return nil
	}

	switch status {
	case http.StatusUnauthorized:
		return fail.TokenRejected(c.env, c.envNamed)

	case http.StatusForbidden:
		// 403 is either "API access is off for this account" or "this token
		// lacks the ability". The server's own message distinguishes them, so
		// prefer it over anything invented here.
		msg, hint := apiMessage(body)
		if msg == "" {
			msg = "You do not have access to that."
		}
		if hint == "" {
			hint = "Ask a Basa administrator to enable API access for you."
		}
		// The token lacks the endpoint's ability (web PR 691 gave this 403 a
		// reason). Its fix is a new token, not an administrator, so a command
		// that can say which login to redo tells it apart with errors.Is.
		switch apiReason(body) {
		case "missing_ability":
			return fail.Because(fail.CodeForbidden, msg, hint, fail.ErrMissingAbility)
		case "denied.token-scope":
			// A policy refused what the token was granted, not the caller's
			// role: a filter that answers from another kind of record the
			// token cannot read (web PR 705). Only the command knows which.
			return fail.Because(fail.CodeForbidden, msg, hint, fail.ErrTokenScope)
		case "denied.team-permission", "denied.explicit-override":
			// The documented role codes (Forbidden response, openapi): the
			// caller's role or an override on the team. A command that knows
			// the team and what was refused can say so in its own words.
			return fail.Because(fail.CodeForbidden, msg, hint, fail.ErrTeamRole)
		case "denied.team-disabled":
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
		// Laravel's top-level message names the first problem and counts the
		// rest ("(and 1 more error)"). With more than one, every message is
		// shown, one a line, so each names the flag to fix.
		if msgs := fieldErrors(body); len(msgs) > 1 {
			return fail.Usage(strings.Join(msgs, "\n"))
		}
		msg, _ := apiMessage(body)
		if msg == "" {
			msg = "The request was rejected as invalid."
		}
		return fail.Usage(msg)

	case http.StatusPreconditionFailed:
		// A write's If-Match was stale: the record changed since it was read,
		// and nothing was written. A command words this for what it was doing;
		// the server's own copy is the fallback.
		msg, hint := apiMessage(body)
		if msg == "" {
			msg = "The record changed since it was read, so nothing was saved."
		}
		return fail.StaleVersion(msg, hint)

	case http.StatusPreconditionRequired:
		// Every write this CLI sends carries If-Match, so a 428 means basa
		// built the request wrong. Nothing the operator typed can fix it.
		return fail.UsageHint(
			"The server refused the edit because basa sent no version with it (428).",
			"This is a bug in basa — report it with the command you ran.",
		)

	case http.StatusServiceUnavailable:
		// Unlike the other 5xx, a 503 is often something the operator can act
		// on, by waiting: search answers one when its query times out, and says
		// so. When the server explains itself, that beats "report it". A bare
		// 503 — a proxy, maintenance mode — still gets the generic answer.
		if msg, _ := apiMessage(body); msg != "" {
			return fail.UsageHint(msg, "Wait a moment and try again.")
		}

	case http.StatusGatewayTimeout:
		// Answered by the edge, not the API — the body is an HTML page — so
		// there is no message to relay, only the fact that it was slow.
		return fail.GatewayTimeout(c.env)
	}

	if status >= 500 {
		return fail.ServerError(c.env, status)
	}

	return fail.Usagef("Unexpected response from the server (%d).", status)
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

// apiReason is a refusal's machine-readable `reason`, "" when it has none.
func apiReason(body []byte) string {
	var payload struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	return payload.Reason
}

// apiMessage pulls Laravel's conventional `message` field, plus our `hint`.
func apiMessage(body []byte) (msg, hint string) {
	var payload struct {
		Message string `json:"message"`
		Hint    string `json:"hint"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", ""
	}
	return payload.Message, payload.Hint
}

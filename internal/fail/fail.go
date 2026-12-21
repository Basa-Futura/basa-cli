// Package fail owns the CLI's failure vocabulary: the error type, the exit
// codes, and constructors for the situations an operator actually hits.
//
// It lives in its own package so the command tree and the HTTP client can both
// depend on it without depending on each other.
package fail

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Exit codes. Deliberately small: the operators are not engineers, and a code
// only earns its place if it changes what someone does next.
//
//	0  it worked
//	1  you typed something wrong   -> fix the command
//	2  it isn't there              -> check the id
//	3  you are not logged in       -> basa auth login
//	4  you are not allowed         -> ask someone for access
//
// 3 and 4 are kept apart because that is the distinction that matters to a
// non-engineer: "log in again" versus "ask a human for access".
const (
	CodeOK        = 0
	CodeUsage     = 1
	CodeNotFound  = 2
	CodeAuth      = 3
	CodeForbidden = 4
)

// Error carries a human sentence, the hint telling the operator what to do
// next, and the exit code the process should end with.
type Error struct {
	Code int
	Msg  string
	Hint string

	// Reason is the API's stable snake_case code for an error the server
	// answered (`team_disabled`, `token_scope`), or "" for one basa raised
	// itself. Commands branch on it; nobody reads it as prose.
	Reason string

	// RequestID is the server's id for the request that failed, which Basa
	// support can find in its logs. "" when no server was reached, or it sent
	// none.
	RequestID string

	cause error
}

func (e *Error) Error() string {
	if e.Hint != "" {
		return e.Msg + " " + e.Hint
	}
	return e.Msg
}

func (e *Error) Unwrap() error { return e.cause }

// CodeOf returns the exit code for an error. Anything untyped is treated as a
// usage error rather than a crash — nothing reaches the operator as a stack
// trace.
func CodeOf(err error) int {
	if err == nil {
		return CodeOK
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return CodeUsage
}

// MessageOf returns just the sentence, without the hint appended.
func MessageOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Msg
	}
	return err.Error()
}

// HintOf returns the actionable half of an error, if it has one.
func HintOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Hint
	}
	return ""
}

// ReasonOf returns the API's reason code for an error the server answered, or
// "" for any other error.
func ReasonOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Reason
	}
	return ""
}

// RequestIDOf returns the server's request id for an error it answered, or "".
func RequestIDOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.RequestID
	}
	return ""
}

// Reason codes the CLI branches on, as the API's error envelope names them.
// The full list lives in the API guide (errors.md); a code not listed here is
// handled by its HTTP status, as the guide asks, so the server can add codes
// without breaking this client.
const (
	ReasonAPIAccessDisabled = "api_access_disabled"
	ReasonMissingAbility    = "missing_ability"
	ReasonTokenScope        = "token_scope"
	ReasonTeamDisabled      = "team_disabled"
	ReasonTeamPermission    = "team_permission"
	ReasonExplicitOverride  = "explicit_override"
	ReasonTeamMembership    = "team_membership"
	ReasonStaleVersion      = "stale_version"
	ReasonIfMatchRequired   = "if_match_required"
	ReasonCursorInvalid     = "cursor_invalid"
	ReasonCursorMismatch    = "cursor_mismatch"
	ReasonValidationFailed  = "validation_failed"
)

// Usage is for "you typed something wrong".
func Usage(msg string) *Error {
	return &Error{Code: CodeUsage, Msg: msg}
}

func Usagef(format string, args ...any) *Error {
	return &Error{Code: CodeUsage, Msg: fmt.Sprintf(format, args...)}
}

func UsageHint(msg, hint string) *Error {
	return &Error{Code: CodeUsage, Msg: msg, Hint: hint}
}

func UsageHintf(hint, format string, args ...any) *Error {
	return &Error{Code: CodeUsage, Msg: fmt.Sprintf(format, args...), Hint: hint}
}

func NotFound(msg string) *Error {
	return &Error{Code: CodeNotFound, Msg: msg}
}

// NotLoggedIn is "there is no usable token on this machine", which is a
// different situation from the server rejecting one.
//
// named says whether the operator picked this environment themselves. When they
// did not — it was chosen for them, because production is all they have — the
// hint must not teach them a flag they have never needed and do not need now.
func NotLoggedIn(env string, named bool) *Error {
	hint := "Run: basa auth login"
	if named {
		hint = "Run: basa auth login --env " + ShellArg(env)
	}

	return &Error{
		Code: CodeAuth,
		Msg:  fmt.Sprintf("You are not logged in to %q.", env),
		Hint: hint,
	}
}

// TokenRejected covers expired, revoked, and malformed tokens alike. The
// operator does the same thing in every case, so they get the same message.
//
// named carries the same meaning as in NotLoggedIn: an operator who never chose
// this environment must not be handed a flag on the way back in. An expired
// token is the most likely way someone on the bare production flow meets this
// hint, so it is exactly where a stray --env would undo the change.
func TokenRejected(env string, named bool) *Error {
	hint := "Run: basa auth login"
	if named {
		hint = "Run: basa auth login --env " + ShellArg(env)
	}

	return &Error{
		Code: CodeAuth,
		Msg:  "Your session has expired or been revoked.",
		Hint: hint,
	}
}

func Forbidden(msg, hint string) *Error {
	return &Error{Code: CodeForbidden, Msg: msg, Hint: hint}
}

// ShellArg is s as one argument of a command printed for the operator to
// copy. Environment names are whatever `auth login --env` was given, so
// "qa west" is possible, and printed bare it would split into two arguments.
//
// A value of letters, digits and the punctuation a shell leaves alone (every
// environment and id basa sees in practice) is printed as it is, unless it
// starts with =, which zsh expands to a command's path (=ls is /bin/ls).
// Anything else is single-quoted, each apostrophe closing the quote, escaped,
// and reopening it. A value with a character that should not reach the
// terminal raw uses ansiQuote instead:
//
//	staging   →  staging
//	qa west   →  'qa west'
//	bob's     →  'bob'\''s'
//	qa<TAB>w  →  $'qa\tw'
//	=ls       →  '=ls'
func ShellArg(s string) string {
	if s != "" && s[0] != '=' && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789@%+=:,./_-") == "" {
		return s
	}
	for i, r := range s {
		if escaped(r, s[i:]) {
			return ansiQuote(s)
		}
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// escaped is whether r, the rune at the start of rest, is written as bytes
// rather than as itself: a control character (C0, DEL or C1), a format
// character such as a bidi override, which could reorder the printed hint,
// or a byte that is not UTF-8, which would otherwise print as U+FFFD.
func escaped(r rune, rest string) bool {
	if r == utf8.RuneError {
		_, size := utf8.DecodeRuneInString(rest)
		return size == 1
	}
	return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
}

// ansiQuote writes s in the $'…' quoting bash and zsh share, for a value with
// a control character in it. Inside '…' a tab would survive the shell but not
// the table it is printed in (a tabwriter lays it out as spaces), and a
// newline would end the printed line; as \t and \n they survive both. Any
// other escaped rune is written one \xHH per UTF-8 byte, since the shells
// read at most two hex digits (\x202e is \x20 then "2e").
func ansiQuote(s string) string {
	var b strings.Builder
	b.WriteString("$'")
	for i, r := range s {
		switch {
		case r == '\\' || r == '\'':
			b.WriteRune('\\')
			b.WriteRune(r)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case escaped(r, s[i:]):
			_, size := utf8.DecodeRuneInString(s[i:])
			for j := 0; j < size; j++ {
				fmt.Fprintf(&b, `\x%02x`, s[i+j])
			}
		default:
			b.WriteRune(r)
		}
	}
	b.WriteString("'")
	return b.String()
}

// Unreachable is the most common operator failure: VPN off, wrong URL, server
// not running. It names the environment and URL rather than surfacing a
// transport error.
func Unreachable(env, url string) *Error {
	return &Error{
		Code: CodeUsage,
		Msg:  fmt.Sprintf("Could not reach the %s environment at %s.", env, url),
		Hint: "Check you are on the network and the URL is right: basa auth status --env " + ShellArg(env),
	}
}

// RateLimited is the server's throttle answering back. retryAfter is what the
// server said to wait, which the caller reads from its Retry-After header; zero
// means it did not say, and the operator gets the vaguer sentence rather than an
// invented number.
func RateLimited(retryAfter time.Duration) *Error {
	hint := "Wait a minute and try again."
	if retryAfter > 0 {
		hint = fmt.Sprintf("Wait %s and try again.", waitPhrase(retryAfter))
	}
	return &Error{Code: CodeUsage, Msg: "Too many requests.", Hint: hint}
}

// waitPhrase renders a duration as the largest unit that keeps the number
// small, because "wait 2 minutes" is a sentence someone can act on and "wait
// 118 seconds" is one they have to think about.
//
// It always rounds up. Waiting slightly too long costs nothing; waiting
// slightly too little earns another 429.
func waitPhrase(d time.Duration) string {
	secs := int64((d + time.Second - 1) / time.Second)

	switch {
	case secs < 60:
		return count(secs, "second")
	case secs < 3600:
		return count((secs+59)/60, "minute")
	default:
		return count((secs+3599)/3600, "hour")
	}
}

func count(n int64, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}

func ServerError(env string, status int) *Error {
	return &Error{
		Code: CodeUsage,
		Msg:  fmt.Sprintf("The %s environment returned a server error (%d).", env, status),
		Hint: "This is not something you can fix — report it with the time it happened.",
	}
}

// ServerErrorWithID is ServerError when the server named the request: the id
// is what support needs, so the hint asks for it instead of the time.
func ServerErrorWithID(env string, status int, requestID string) *Error {
	e := ServerError(env, status)
	if requestID != "" {
		e.Hint = "This is not something you can fix — report it with the request id below."
		e.RequestID = requestID
	}
	return e
}

// ErrGatewayTimeout is the cause carried by GatewayTimeout, so a command that
// can do something about a slow request (search can ask for less) can tell it
// apart from other failures with errors.Is.
var ErrGatewayTimeout = errors.New("gateway timeout")

// GatewayTimeout is a 504: something in front of the API gave up on it, or —
// as staging's hosting platform does — replaced the API's own 503 with its
// error page. Unlike other server errors it is usually worth one more try,
// and often a sign the request asked for a lot, so it does not say "report
// it" first.
func GatewayTimeout(env string) *Error {
	return &Error{
		Code:  CodeUsage,
		Msg:   fmt.Sprintf("The %s environment took too long to answer (504).", env),
		Hint:  "Try again in a moment. If it keeps happening, report it with the time it happened.",
		cause: ErrGatewayTimeout,
	}
}

// ErrStaleVersion is the cause carried by StaleVersion, so the command that
// sent the write can tell a 412 apart and say what to do in its own terms.
var ErrStaleVersion = errors.New("stale version")

// StaleVersion is a 412: a write named the version it was made against, and
// the record has changed since, so nothing was written. It is exit 1 rather
// than a code of its own: what the operator does next, run it again, is what
// they do for any other usage error.
func StaleVersion(msg, hint string) *Error {
	return &Error{Code: CodeUsage, Msg: msg, Hint: hint, cause: ErrStaleVersion}
}

// ErrMissingAbility is the cause of a 403 whose reason is missing_ability: the
// token was never granted what the endpoint needs, so the fix is a new login
// or token, which the command that sent the request can name.
var ErrMissingAbility = errors.New("missing ability")

// ErrTokenScope is the cause of a 403 whose reason is token_scope: a
// policy refused the request because of what the token was granted, such as a
// filter that reads another kind of record the token cannot read.
var ErrTokenScope = errors.New("token scope")

// ErrTeamRole is the cause of a 403 whose reason is team_permission or
// explicit_override: the caller's role or a per-user override on the
// team refused it. Only someone on the team can change that.
var ErrTeamRole = errors.New("team role")

// ErrTeamDisabled is the cause of a 403 whose reason is team_disabled.
var ErrTeamDisabled = errors.New("team disabled")

// ErrNotOffered is the cause of a 405: the server routes the path but not the
// method, which for a write means a server from before that write.
var ErrNotOffered = errors.New("not offered")

// Because is an error with a sentinel cause, so the command that sent the
// request can tell it apart with errors.Is and say what to do in its terms.
func Because(code int, msg, hint string, cause error) *Error {
	return &Error{Code: code, Msg: msg, Hint: hint, cause: cause}
}

func Wrap(code int, msg string, cause error) *Error {
	return &Error{Code: code, Msg: msg, cause: cause}
}

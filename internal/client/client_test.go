package client

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/Basa-Futura/basa-cli/internal/fail"
)

// The end-to-end behaviour lives in internal/cli, against a fake server. This
// file holds what is clearer tested directly: the error envelope, id decoding,
// and the one branch that cannot be tested end to end without
// sleeping or racing the clock: Retry-After's HTTP-date form, whose result
// depends on the current time. Injecting now makes it deterministic.
func TestRetryAfter(t *testing.T) {
	now := time.Date(2026, time.August, 28, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		name  string
		value string
		want  time.Duration
	}{
		// Laravel's throttle sends this form.
		{"seconds", "34", 34 * time.Second},
		{"seconds with surrounding space", "  34  ", 34 * time.Second},
		{"a full minute", "60", time.Minute},

		// Nothing to honour: the caller must not invent a number.
		{"absent", "", 0},
		{"blank", "   ", 0},
		{"zero", "0", 0},
		{"negative", "-5", 0},
		{"unparseable", "soon", 0},
		{"float", "1.5", 0},

		// RFC 9110 also allows a date, which a proxy may substitute.
		{"future date", "Fri, 28 Aug 2026 12:00:45 GMT", 45 * time.Second},
		{"past date", "Fri, 28 Aug 2026 11:59:00 GMT", 0},
		{"the present", "Fri, 28 Aug 2026 12:00:00 GMT", 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			header := http.Header{}
			if tc.value != "" {
				header.Set("Retry-After", tc.value)
			}

			if got := retryAfter(header, now); got != tc.want {
				t.Errorf("retryAfter(%q) = %v, want %v", tc.value, got, tc.want)
			}
		})
	}
}

func TestParseAPIError(t *testing.T) {
	body := []byte(`{"message":"The given data was invalid.","reason":"validation_failed",
	  "errors":{"stage":["Unknown stage."]},"request_id":"01JQ3Z8M"}`)

	got := parseAPIError(body, http.Header{})

	if got.Message != "The given data was invalid." || got.Reason != "validation_failed" || got.RequestID != "01JQ3Z8M" {
		t.Errorf("parsed %+v", got)
	}
	if len(got.Errors["stage"]) != 1 {
		t.Errorf("errors = %v, want the stage message", got.Errors)
	}
}

// Every response carries X-Request-Id, so a body that is not the envelope —
// a proxy's HTML page — still yields something to quote to support.
func TestParseAPIErrorFallsBackToTheHeaderForTheRequestID(t *testing.T) {
	header := http.Header{}
	header.Set("X-Request-Id", "01JQHEADER")

	got := parseAPIError([]byte(`<html>Bad gateway</html>`), header)

	if got.RequestID != "01JQHEADER" || got.Reason != "" || got.Message != "" {
		t.Errorf("parsed %+v, want only the header's request id", got)
	}
}

// Reason codes from before 2026-12-03 map onto the current spelling, so a
// server mid-rollout is branched on the same way.
func TestNormaliseReason(t *testing.T) {
	for in, want := range map[string]string{
		"denied.team-disabled":   "team_disabled",
		"denied.token-scope":     "token_scope",
		"denied.team-membership": "team_membership",
		"team_disabled":          "team_disabled",
		"":                       "",
	} {
		if got := normaliseReason(in); got != want {
			t.Errorf("normaliseReason(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStatusErrorCarriesReasonAndRequestID(t *testing.T) {
	c := New("local", "http://example.test", "t", false)
	body := []byte(`{"message":"Disabled.","reason":"team_disabled","hint":"Use another team.","request_id":"r9"}`)

	err := c.statusError(http.StatusForbidden, http.Header{}, body)

	if fail.ReasonOf(err) != fail.ReasonTeamDisabled || fail.RequestIDOf(err) != "r9" {
		t.Errorf("reason %q, request id %q", fail.ReasonOf(err), fail.RequestIDOf(err))
	}
	if fail.CodeOf(err) != fail.CodeForbidden || fail.HintOf(err) != "Use another team." {
		t.Errorf("code %d, hint %q", fail.CodeOf(err), fail.HintOf(err))
	}
}

// Team and user ids are opaque strings everywhere they appear.
func TestStringIDsDecode(t *testing.T) {
	var me Me
	if err := json.Unmarshal([]byte(`{"id":"bR8kT","name":"Dana","email":"d@example.test",
	  "current_team_id":"Xz4mP","teams":[{"id":"Xz4mP","name":"Acme","personal":false,"disabled":true,"selectable":false}],
	  "token":{"name":null,"abilities":["read"],"expires_at":null}}`), &me); err != nil {
		t.Fatalf("me: %v", err)
	}
	if me.ID != "bR8kT" || me.Teams[0].ID != "Xz4mP" || !me.Teams[0].Disabled {
		t.Errorf("me = %+v", me)
	}

	var hit SearchHit
	if err := json.Unmarshal([]byte(`{"type":"contact","id":"9f3c","team":"Xz4mP","title":"Ana","subtitle":null,"status":null}`), &hit); err != nil {
		t.Fatalf("hit: %v", err)
	}
	if hit.Team != "Xz4mP" || hit.Type != "contact" {
		t.Errorf("hit = %+v", hit)
	}

	var meta SearchMeta
	if err := json.Unmarshal([]byte(`{"next_cursor":null,"has_more":false,"counts":{},"teams":["Xz4mP","Hb2Rt"]}`), &meta); err != nil {
		t.Fatalf("meta: %v", err)
	}
	if len(meta.Teams) != 2 || meta.Teams[1] != "Hb2Rt" {
		t.Errorf("meta.teams = %v", meta.Teams)
	}

	var n Notification
	if err := json.Unmarshal([]byte(`{"id":"0192f3aa","type":"something_new","message":null,"read":false,
	  "read_at":null,"created_at":null,"subject":{"type":"deal","id":"K3mQz","team":"Xz4mP"}}`), &n); err != nil {
		t.Fatalf("notification: %v", err)
	}
	if n.Subject == nil || n.Subject.Team != "Xz4mP" || n.Subject.ID != "K3mQz" {
		t.Errorf("subject = %+v", n.Subject)
	}

	var ct Contract
	if err := json.Unmarshal([]byte(`{"id":"Qp7Wn","sender_team":{"id":"Xz4mP","name":"Acme"}}`), &ct); err != nil {
		t.Fatalf("contract: %v", err)
	}
	if ct.SenderTeam == nil || ct.SenderTeam.ID != "Xz4mP" {
		t.Errorf("sender_team = %+v", ct.SenderTeam)
	}
}

// The team id goes into the path escaped, like every other id: it is opaque,
// and nothing promises it stays URL-safe.
func TestTeamIDIsEscapedInThePath(t *testing.T) {
	c := New("local", "http://example.test", "t", false)

	if got, want := c.dealPath("a/b", "K3mQz"), "/api/v1/teams/a%2Fb/deals/K3mQz"; got != want {
		t.Errorf("dealPath = %q, want %q", got, want)
	}
	if got, want := c.searchPath(SearchFilters{Term: "acme", Team: ptr("Xz4mP")}), "/api/v1/search?q=acme&team=Xz4mP"; got != want {
		t.Errorf("searchPath = %q, want %q", got, want)
	}
}

// A cleared field goes as JSON null, never "": the server reads null as
// "remove this team's value".
func TestContactUpdateSendsNullToClear(t *testing.T) {
	raw, err := json.Marshal(ContactUpdate{"email": nil})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"email":null}` {
		t.Errorf("body = %s, want {\"email\":null}", raw)
	}
}

func ptr[T any](v T) *T { return &v }

// Next is the cursor to follow, and only when the server says there is more:
// has_more with no cursor, or a cursor with has_more false, both end the walk
// rather than loop on the first page.
func TestPageMetaNext(t *testing.T) {
	for _, tc := range []struct {
		name string
		meta PageMeta
		want string
	}{
		{"more", PageMeta{NextCursor: ptr("c2"), HasMore: true}, "c2"},
		{"last page", PageMeta{NextCursor: nil, HasMore: false}, ""},
		{"more but no cursor", PageMeta{NextCursor: nil, HasMore: true}, ""},
		{"cursor but no more", PageMeta{NextCursor: ptr("c2"), HasMore: false}, ""},
		{"empty cursor", PageMeta{NextCursor: ptr(""), HasMore: true}, ""},
	} {
		if got := tc.meta.Next(); got != tc.want {
			t.Errorf("%s: Next() = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestCursorRefusalsAreTheOperatorsToFix(t *testing.T) {
	c := New("local", "http://example.test", "t", false)

	for _, tc := range []struct {
		reason, wantMsg, wantHint string
	}{
		{"cursor_invalid", "The cursor is not valid.",
			"Copy it exactly from basa's \"Next:\" line, or run the command again without --cursor to start from the first page."},
		{"cursor_mismatch", "The cursor was made for other filters.",
			"Run it with the same filters as the page it came from (--limit may change), or drop --cursor to start again."},
	} {
		body := []byte(`{"message":"` + tc.wantMsg + `","reason":"` + tc.reason + `","request_id":"r1"}`)
		err := c.statusError(http.StatusBadRequest, http.Header{}, body)

		if fail.CodeOf(err) != fail.CodeUsage || fail.MessageOf(err) != tc.wantMsg || fail.HintOf(err) != tc.wantHint {
			t.Errorf("%s: code %d, message %q, hint %q", tc.reason, fail.CodeOf(err), fail.MessageOf(err), fail.HintOf(err))
		}
		if fail.ReasonOf(err) != tc.reason || fail.RequestIDOf(err) != "r1" {
			t.Errorf("%s: reason %q, request id %q", tc.reason, fail.ReasonOf(err), fail.RequestIDOf(err))
		}
	}
}

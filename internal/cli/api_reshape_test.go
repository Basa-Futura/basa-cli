package cli_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Basa-Futura/basa-cli/internal/config"
)

// Tests for the shapes the API took on 2026-12-03 and 2026-12-04: one error
// envelope with a reason and request id on every failure, and opaque string
// ids for teams and users.

// failingDeals is a server whose /me is fine and whose deals listing answers
// status with body, plus an X-Request-Id header when headerID is set.
func failingDeals(status int, body, headerID string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/api/v1/me") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(meWith("Acme Agency")))
			return
		}
		if headerID != "" {
			w.Header().Set("X-Request-Id", headerID)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func TestAnErrorShowsTheServersMessageHintAndRequestID(t *testing.T) {
	h := newHarness(t, failingDeals(http.StatusForbidden, `{
	  "message":"This team has been disabled.",
	  "reason":"team_disabled",
	  "hint":"Its records are no longer available. Use another of your teams if you have one, or ask a Basa administrator.",
	  "request_id":"01JQ3Z8M5V8K2W4T6Y9B1C3D5F"}`, ""))
	t.Setenv(config.EnvVarToken, "42|token")

	_, stderr, code := h.run("deals", "list", "--env", "local")

	if code != 4 {
		t.Errorf("exit %d, want 4", code)
	}
	want := "This team has been disabled.\n" +
		"Its records are no longer available. Use another of your teams if you have one, or ask a Basa administrator.\n" +
		"Request id: 01JQ3Z8M5V8K2W4T6Y9B1C3D5F\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestAJSONErrorCarriesTheReasonAndRequestID(t *testing.T) {
	h := newHarness(t, failingDeals(http.StatusForbidden, `{
	  "message":"This team has been disabled.","reason":"team_disabled",
	  "hint":"Use another team.","request_id":"01JQREQ"}`, ""))
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, _, code := h.run("deals", "list", "--env", "local", "--json")

	if code != 4 {
		t.Errorf("exit %d, want 4", code)
	}
	var payload struct {
		Error map[string]string `json:"error"`
	}
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
	}
	want := map[string]string{
		"message":    "This team has been disabled.",
		"hint":       "Use another team.",
		"reason":     "team_disabled",
		"request_id": "01JQREQ",
	}
	for k, v := range want {
		if payload.Error[k] != v {
			t.Errorf("error.%s = %q, want %q", k, payload.Error[k], v)
		}
	}
}

// A 403 with no hint of its own gets one chosen by its reason rather than the
// old "enable API access", which is wrong for every reason but one.
func TestAForbiddenWithoutAHintIsHintedByItsReason(t *testing.T) {
	h := newHarness(t, failingDeals(http.StatusForbidden,
		`{"message":"This token cannot do that.","reason":"token_scope","request_id":"r1"}`, ""))
	t.Setenv(config.EnvVarToken, "42|token")

	_, stderr, _ := h.run("deals", "list", "--env", "local")

	if strings.Contains(stderr, "enable API access") {
		t.Errorf("token_scope must not be hinted as API access being off:\n%s", stderr)
	}
	if !strings.Contains(stderr, "Log in again") {
		t.Errorf("token_scope should say how to get the ability:\n%s", stderr)
	}
}

// A server error whose body is not the envelope — a platform page — still has
// the request id from the header, and the hint asks for it.
func TestAServerErrorQuotesTheRequestIDFromTheHeader(t *testing.T) {
	h := newHarness(t, failingDeals(http.StatusInternalServerError, `<html>oops</html>`, "01JQHEADER"))
	t.Setenv(config.EnvVarToken, "42|token")

	_, stderr, code := h.run("deals", "list", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "The local environment returned a server error (500).\n" +
		"This is not something you can fix — report it with the request id below.\n" +
		"Request id: 01JQHEADER\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// A 400 or 415 refuses a request basa built, so it is basa's bug, and the
// server's sentence says what was wrong.
func TestARefusedRequestBodyIsReportedAsABug(t *testing.T) {
	h := newHarness(t, failingDeals(http.StatusBadRequest,
		`{"message":"The body must be one JSON object.","reason":"json_object_required","request_id":"r2"}`, ""))
	t.Setenv(config.EnvVarToken, "42|token")

	_, stderr, code := h.run("deals", "list", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "The body must be one JSON object.\nThis is a bug in basa — report it with the command you ran.\nRequest id: r2\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// An error raised by basa itself, with no server involved, prints no request
// id line.
func TestALocalErrorHasNoRequestID(t *testing.T) {
	h := newHarness(t, apiFor(meWith("Acme Agency", "Beta Co"), dealsBody, nil))
	t.Setenv(config.EnvVarToken, "42|token")

	_, stderr, _ := h.run("deals", "list", "--env", "local")

	if strings.Contains(stderr, "Request id") {
		t.Errorf("a local refusal should not print a request id:\n%s", stderr)
	}
}

// --- string team ids -------------------------------------------------------

func TestTeamIDsAreOpaqueStringsInThePath(t *testing.T) {
	var path string
	h := newHarness(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/api/v1/me") {
			_, _ = w.Write([]byte(meWith("Acme Agency", "Beta Co")))
			return
		}
		path = r.URL.Path
		_, _ = w.Write([]byte(dealsBody))
	})
	t.Setenv(config.EnvVarToken, "42|token")

	_, stderr, code := h.run("deals", "list", "--env", "local", "--team", "Beta")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if path != "/api/v1/teams/Hb2Rt/deals" {
		t.Errorf("path = %q, want the string id in it", path)
	}
}

// A team id is matched exactly: ids that differ only in case are different
// teams, so "hb2rt" is not "Hb2Rt" (and matches no name either).
func TestTeamIDMatchIsCaseSensitive(t *testing.T) {
	h := newHarness(t, apiFor(meWith("Acme Agency", "Beta Co"), dealsBody, nil))
	t.Setenv(config.EnvVarToken, "42|token")

	if _, _, code := h.run("deals", "list", "--env", "local", "--team", "hb2rt"); code == 0 {
		t.Error("a differently-cased id must not resolve")
	}
}

// A number saved from before ids became strings gets told why it no longer
// works, with the new ids to use.
func TestANumericTeamIDSaysIdsChanged(t *testing.T) {
	h := newHarness(t, apiFor(meWith("Acme Agency", "Beta Co"), dealsBody, nil))
	t.Setenv(config.EnvVarToken, "42|token")

	_, stderr, code := h.run("deals", "list", "--env", "local", "--team", "8")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "Team ids are no longer numbers, so \"8\" names none of your teams.\n" +
		"Use the team's name, or its new id: Acme Agency (Xz4mP), Beta Co (Hb2Rt)\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestMeShowsStringIDs(t *testing.T) {
	h := newHarness(t, apiFor(meWith("Acme Agency"), dealsBody, nil))
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, stderr, code := h.run("me", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	for _, want := range []string{"bR8kT", "Acme Agency (Xz4mP)"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout should contain %q:\n%s", want, stdout)
		}
	}
}

// --- deals -----------------------------------------------------------------

func TestDealAssigneeIsAnObjectOrNull(t *testing.T) {
	body := `{"data":[
	  {"id":"K3mQz","stage":{"slug":"outreach","label":"Outreach"},"status":null,"project":null,
	   "brand":null,"role":null,"counterparty":{"name":"Jordan Lee","contact_id":null},
	   "assigned_to":{"name":"Dana Reed"},"sent_at":null,"updated_at":null},
	  {"id":"P9wXa","stage":{"slug":"outreach","label":"Outreach"},"status":null,"project":null,
	   "brand":null,"role":null,"counterparty":{"name":"Sam Rivera","contact_id":null},
	   "assigned_to":null,"sent_at":null,"updated_at":null}
	],"meta":{"next_cursor":null,"has_more":false},"links":{"next":null}}`
	h := newHarness(t, apiFor(meWith("Acme Agency"), body, nil))
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, stderr, code := h.run("deals", "list", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 3 {
		t.Fatalf("want a header and two rows:\n%s", stdout)
	}
	if !strings.Contains(lines[1], "Dana Reed") {
		t.Errorf("the assigned deal should name Dana Reed:\n%s", lines[1])
	}
	if strings.Contains(lines[2], "Dana Reed") {
		t.Errorf("the unassigned deal should not name anyone:\n%s", lines[2])
	}
}

// --- open enums ------------------------------------------------------------

// Enums in responses are open: a stage, status, notification type or search
// hit type this version has never heard of renders as what it says, not as a
// failure to read the response.
func TestUnknownEnumValuesDecode(t *testing.T) {
	body := `{"data":[
	  {"id":"K3mQz","stage":{"slug":"aftercare","label":"Aftercare"},
	   "status":{"slug":"brand_new_status","label":"Brand new"},"project":null,
	   "brand":null,"role":null,"counterparty":null,"assigned_to":null,"sent_at":null,"updated_at":null}
	],"meta":{"next_cursor":null,"has_more":false},"links":{"next":null}}`
	h := newHarness(t, apiFor(meWith("Acme Agency"), body, nil))
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, stderr, code := h.run("deals", "list", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if !strings.Contains(stdout, "Brand new") {
		t.Errorf("an unknown status should render its label:\n%s", stdout)
	}
}

// --- contacts edit ---------------------------------------------------------

// The server refusing the write for the token gets the same answer as basa's
// own check against /me: get a token that can edit. The route's refusal is
// missing_ability; the policy's is token_scope, which servers before the
// reshape spelt denied.token-scope.
func TestContactsEditTokenRefusalSaysToGetATokenThatCanEdit(t *testing.T) {
	for _, reason := range []string{"missing_ability", "token_scope", "denied.token-scope"} {
		t.Run(reason, func(t *testing.T) {
			h, s := editHarness(t)
			s.patchStatus = http.StatusForbidden
			s.patchBody = `{"message":"This token cannot change records.","reason":"` + reason + `",
			  "hint":"Sign in again.","request_id":"r3"}`

			_, stderr, code := h.run("contacts", "edit", anaID, "--notes", "x", "--env", "local")

			if code != 3 {
				t.Errorf("exit %d, want 3", code)
			}
			want := "The token in BASA_TOKEN cannot edit contacts.\n" +
				"Create a token with Edit ticked on the Contacts row in Basa under settings, then API Tokens, and use that instead.\n" +
				"Request id: r3\n"
			if stderr != want {
				t.Errorf("stderr = %q, want %q", stderr, want)
			}
		})
	}
}

// A command that rewords the server's refusal into its own words keeps what the
// server said about it: the reason a --json script branches on and the request
// id support asks for. Each case is a different command's rewording.
func TestRewordedErrorsKeepTheReasonAndRequestID(t *testing.T) {
	cases := []struct {
		name       string
		harness    func(t *testing.T, status int, body string) *harness
		status     int
		reason     string
		args       []string
		wantReason string
	}{
		{
			name:    "contacts list --tag refused for the token",
			harness: func(t *testing.T, s int, b string) *harness { h, _ := contactsHarness(t, s, b); return h },
			status:  http.StatusForbidden, reason: "token_scope", wantReason: "token_scope",
			args: []string{"contacts", "list", "--tag", "k3Xq9"},
		},
		{
			name:    "tags list refused for the token",
			harness: func(t *testing.T, s int, b string) *harness { h, _ := tagsHarness(t, s, b); return h },
			status:  http.StatusForbidden, reason: "missing_ability", wantReason: "missing_ability",
			args: []string{"tags", "list"},
		},
		{
			name:    "tags list on a server without it",
			harness: func(t *testing.T, s int, b string) *harness { h, _ := tagsHarness(t, s, b); return h },
			status:  http.StatusNotFound, reason: "not_found", wantReason: "not_found",
			args: []string{"tags", "list"},
		},
		{
			name: "contacts edit refused for the token",
			harness: func(t *testing.T, s int, b string) *harness {
				h, srv := editHarness(t)
				srv.patchStatus, srv.patchBody = s, b
				return h
			},
			status: http.StatusForbidden, reason: "denied.token-scope", wantReason: "token_scope",
			args: []string{"contacts", "edit", anaID, "--notes", "x"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := c.harness(t, c.status, `{"message":"Refused.","reason":"`+c.reason+`","request_id":"01JQRW"}`)

			stdout, _, _ := h.run(append(c.args, "--env", "local", "--json")...)

			var payload struct {
				Error map[string]string `json:"error"`
			}
			if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
				t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
			}
			if got := payload.Error["reason"]; got != c.wantReason {
				t.Errorf("error.reason = %q, want %q", got, c.wantReason)
			}
			if got := payload.Error["request_id"]; got != "01JQRW" {
				t.Errorf("error.request_id = %q, want 01JQRW", got)
			}
		})
	}
}

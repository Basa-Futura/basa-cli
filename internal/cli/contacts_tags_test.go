package cli_test

// Setting a contact's tags (basa-web C5, API changelog 2026-12-11):
// PUT /teams/{team}/contacts/{contact}/tags {"tags": [ids]} sets the whole
// set and answers the contact. If-Match is optional and honoured when sent.
// contact.update grants it; the team's own permission to manage tags decides.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Basa-Futura/basa-cli/internal/config"
)

// Ana as GET shows her: two tags, with ids.
const anaTaggedBody = `{"data":{"id":"` + anaID + `","name":"Ana Souza","email":"ana@example.com","platforms":[],
  "tags":[{"id":"k3Xq9","type":"Region","name":"LATAM"},{"id":"p7Lm2","type":"Tier","name":"Priority"}],
  "updated_at":"2026-10-21T14:03:11+00:00","notes":null}}`

// Ana as the PUT answers after `--add z1 --remove p7Lm2`.
const anaRetaggedBody = `{"data":{"id":"` + anaID + `","name":"Ana Souza","email":"ana@example.com","platforms":[],
  "tags":[{"id":"z1","type":"Category","name":"Beauty"},{"id":"k3Xq9","type":"Region","name":"LATAM"}],
  "updated_at":"2026-12-14T10:00:00+00:00","notes":null}}`

const anaUntaggedBody = `{"data":{"id":"` + anaID + `","name":"Ana Souza","email":"ana@example.com","platforms":[],
  "tags":[],"updated_at":"2026-12-14T10:00:00+00:00","notes":null}}`

type tagSetServer struct {
	readBody  string // GET /contacts/{id}
	putStatus int
	putBody   string

	requests []string
	ifMatch  string // what the PUT carried; "" when none
	sent     string

	// goneAfterPut: the contact leaves the team as the PUT arrives, so the
	// PUT and every read after it are 404s.
	goneAfterPut bool
	gone         bool

	noETag bool // the read carries no ETag

	// readStatus answers the first read with readErr instead of the contact;
	// rereadStatus answers every read after it so.
	readStatus   int
	readErr      string
	rereadStatus int
	reads        int
}

func (s *tagSetServer) handler(w http.ResponseWriter, r *http.Request) {
	s.requests = append(s.requests, r.Method+" "+r.URL.Path)
	w.Header().Set("Content-Type", "application/json")

	switch {
	case strings.HasSuffix(r.URL.Path, "/api/v1/me"):
		_, _ = w.Write([]byte(meWith("Acme Agency")))
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/teams/Xz4mP/contacts/"+anaID && !s.gone:
		s.reads++
		if status := map[bool]int{true: s.readStatus, false: s.rereadStatus}[s.reads == 1]; status != 0 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(s.readErr))
			return
		}
		if !s.noETag {
			w.Header().Set("ETag", `"v1"`)
		}
		_, _ = w.Write([]byte(s.readBody))
	case r.Method == http.MethodPut && r.URL.Path == "/api/v1/teams/Xz4mP/contacts/"+anaID+"/tags":
		raw, _ := io.ReadAll(r.Body)
		s.sent = string(raw)
		s.ifMatch = r.Header.Get("If-Match")
		if s.goneAfterPut {
			s.gone = true
		}
		w.WriteHeader(s.putStatus)
		_, _ = w.Write([]byte(s.putBody))
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not found."}`))
	}
}

func (s *tagSetServer) put() bool {
	for _, r := range s.requests {
		if strings.HasPrefix(r, http.MethodPut+" ") {
			return true
		}
	}
	return false
}

func tagSetHarness(t *testing.T, s *tagSetServer) *harness {
	t.Helper()
	if s.readBody == "" {
		s.readBody = anaTaggedBody
	}
	h := newHarness(t, s.handler)
	t.Setenv(config.EnvVarToken, "42|token")
	return h
}

// --add and --remove change the set read a moment ago, so the PUT names that
// read's version: a change made in between is refused, not overwritten.
func TestContactsTagsAddAndRemove(t *testing.T) {
	s := &tagSetServer{putStatus: http.StatusOK, putBody: anaRetaggedBody}
	h := tagSetHarness(t, s)

	stdout, stderr, code := h.run("contacts", "tags", anaID, "--add", "z1", "--remove", "p7Lm2", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := `{"tags":["k3Xq9","z1"]}`; s.sent != want {
		t.Errorf("body = %s, want %s", s.sent, want)
	}
	if want := `"v1"`; s.ifMatch != want {
		t.Errorf("If-Match = %q, want %q", s.ifMatch, want)
	}
	if want := "Saved.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if want := "Tags         Category: Beauty (z1), Region: LATAM (k3Xq9)\n"; !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant the line %q", stdout, want)
	}
}

// --set names the whole set, so it does not depend on what was there: no
// If-Match, and nobody's change in between can make it fail.
func TestContactsTagsSet(t *testing.T) {
	s := &tagSetServer{putStatus: http.StatusOK, putBody: anaRetaggedBody}
	h := tagSetHarness(t, s)

	_, stderr, code := h.run("contacts", "tags", anaID, "--set", "z1,k3Xq9", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := `{"tags":["z1","k3Xq9"]}`; s.sent != want {
		t.Errorf("body = %s, want %s", s.sent, want)
	}
	if s.ifMatch != "" {
		t.Errorf("If-Match = %q, want none", s.ifMatch)
	}
}

func TestContactsTagsClear(t *testing.T) {
	s := &tagSetServer{putStatus: http.StatusOK, putBody: anaUntaggedBody}
	h := tagSetHarness(t, s)

	stdout, stderr, code := h.run("contacts", "tags", anaID, "--clear", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := `{"tags":[]}`; s.sent != want {
		t.Errorf("body = %s, want %s", s.sent, want)
	}
	if want := "Tags         none\n"; !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant the line %q", stdout, want)
	}
}

func TestContactsTagsJSONIsTheServersReply(t *testing.T) {
	s := &tagSetServer{putStatus: http.StatusOK, putBody: anaRetaggedBody}
	h := tagSetHarness(t, s)

	stdout, stderr, code := h.run("contacts", "tags", anaID, "--add", "z1", "--json", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := `"name": "Beauty"`; !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant it to contain %s", stdout, want)
	}
}

// Adding what is there and removing what is not leaves the set as it was.
func TestContactsTagsWithNothingToChange(t *testing.T) {
	s := &tagSetServer{}
	h := tagSetHarness(t, s)

	_, stderr, code := h.run("contacts", "tags", anaID, "--add", "k3Xq9", "--remove", "nope", "--env", "local")

	if code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	if want := "Nothing to change: Ana Souza already has those tags.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.put() {
		t.Error("sent a PUT, want none")
	}
}

func TestContactsTagsFlagsThatDoNotGoTogether(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"none", []string{anaID}, "Nothing to change.\nPass --add, --remove, --set or --clear. basa tags list shows the team's tag ids.\n"},
		{"no contact", []string{"--add", "z1"}, "Which contact?\nPass its id: basa contacts tags <id> --add <tag id>\n"},
		{"set and add", []string{anaID, "--set", "z1", "--add", "k3Xq9"}, "Pass --set or --clear on its own, without --add or --remove.\n"},
		{"clear and remove", []string{anaID, "--clear", "--remove", "k3Xq9"}, "Pass --set or --clear on its own, without --add or --remove.\n"},
		{"set and clear", []string{anaID, "--set", "z1", "--clear"}, "Pass --set or --clear, not both.\n"},
		{"add and remove the same", []string{anaID, "--add", "z1", "--remove", "z1"}, "z1 is in both --add and --remove.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &tagSetServer{}
			h := tagSetHarness(t, s)

			_, stderr, code := h.run(append([]string{"contacts", "tags"}, append(tc.args, "--env", "local")...)...)

			if code != 1 {
				t.Errorf("exit %d, want 1", code)
			}
			if stderr != tc.want {
				t.Errorf("stderr = %q, want %q", stderr, tc.want)
			}
			if len(s.requests) != 0 {
				t.Errorf("requests = %v, want none", s.requests)
			}
		})
	}
}

func TestContactsTagsOfAContactNotOnTheTeam(t *testing.T) {
	s := &tagSetServer{}
	h := tagSetHarness(t, s)

	_, stderr, code := h.run("contacts", "tags", "9f3c2a4e-0000-0000-0000-000000000000", "--add", "z1", "--env", "local")

	if code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
	want := "Acme Agency has no contact 9f3c2a4e-0000-0000-0000-000000000000.\n" +
		"basa contacts list --search <name> finds a contact's id.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// The contact was just read, so a 404 on its tags is the route missing: a
// server from before tags could be set.
func TestContactsTagsOnAServerWithoutIt(t *testing.T) {
	s := &tagSetServer{putStatus: http.StatusNotFound, putBody: `{"message":"Not found."}`}
	h := tagSetHarness(t, s)

	_, stderr, code := h.run("contacts", "tags", anaID, "--set", "z1", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "The local environment does not offer setting a contact's tags yet.\n" +
		"It needs a newer Basa server; the web's Talent Network can tag the contact.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// A server from before tag ids sends tags without them, and cannot set them
// either; --add and --remove have no ids to start from.
func TestContactsTagsAddOnAServerWithoutTagIDs(t *testing.T) {
	s := &tagSetServer{readBody: contactBody}
	h := tagSetHarness(t, s)

	_, stderr, code := h.run("contacts", "tags", anaID, "--add", "z1", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "The local environment does not offer setting a contact's tags yet.\n" +
		"It needs a newer Basa server; the web's Talent Network can tag the contact.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.put() {
		t.Error("sent a PUT, want none")
	}
}

// The hint runs on the environment and team the change did. --team is left
// out when it was not given, as for one team, where there is nothing to pick.
func TestContactsTagsChangedInBetween(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		scope string
	}{
		{"without --team", nil, " --env local"},
		{"with --team", []string{"--team", "Acme"}, " --env local --team Xz4mP"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &tagSetServer{putStatus: http.StatusPreconditionFailed, putBody: `{"message":"The contact changed since you read it.","reason":"stale_version"}`}
			h := tagSetHarness(t, s)

			_, stderr, code := h.run(append([]string{"contacts", "tags", anaID, "--add", "z1", "--env", "local"}, tc.args...)...)

			if code != 1 {
				t.Errorf("exit %d, want 1", code)
			}
			want := "Someone changed this contact while basa was saving its tags, so nothing was saved.\n" +
				"See what changed with basa contacts show " + anaID + tc.scope + ", then run it again.\n"
			if stderr != want {
				t.Errorf("stderr = %q, want %q", stderr, want)
			}
		})
	}
}

func TestContactsTagsWithAnIDThatIsNotTheTeams(t *testing.T) {
	s := &tagSetServer{putStatus: http.StatusUnprocessableEntity,
		putBody: `{"message":"That tag is not one of your team's.","reason":"validation_failed","errors":{"tags.1":["That tag is not one of your team's."]}}`}
	h := tagSetHarness(t, s)

	_, stderr, code := h.run("contacts", "tags", anaID, "--add", "nope", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "That tag is not one of your team's.\nbasa tags list shows the team's tag ids.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestContactsTagsWithATokenThatCannotEditContacts(t *testing.T) {
	s := &tagSetServer{putStatus: http.StatusForbidden, putBody: `{"message":"This token does not allow that.","reason":"missing_ability"}`}
	h := tagSetHarness(t, s)

	_, stderr, code := h.run("contacts", "tags", anaID, "--set", "z1", "--env", "local")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "The token in BASA_TOKEN cannot set contacts' tags.\n" +
		"Create a token with Edit ticked on the Contacts row in Basa under settings, then API Tokens, and use that instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// Managing the team's tags, not editing contacts, decides it: a role that can
// edit a contact can still be refused its tags.
func TestContactsTagsRefusedForTheRole(t *testing.T) {
	s := &tagSetServer{putStatus: http.StatusForbidden, putBody: `{"message":"You cannot do that on this team.","reason":"team_permission"}`}
	h := tagSetHarness(t, s)

	_, stderr, code := h.run("contacts", "tags", anaID, "--set", "z1", "--env", "local")

	if code != 4 {
		t.Errorf("exit %d, want 4", code)
	}
	want := "Your access on Acme Agency does not let you set contacts' tags.\n" +
		"Managing the team's tags decides it. Ask an admin of Acme Agency if you need to.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// basa words the refusal itself, but --json still carries the server's reason
// and request id: a script branches on the one, support needs the other.
func TestContactsTagsJSONRefusalKeepsTheReasonAndRequestID(t *testing.T) {
	s := &tagSetServer{putStatus: http.StatusForbidden, putBody: `{"message":"You cannot do that on this team.","reason":"team_permission","request_id":"01JQTAG"}`}
	h := tagSetHarness(t, s)

	stdout, _, code := h.run("contacts", "tags", anaID, "--set", "z1", "--env", "local", "--json")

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
		"message":    "Your access on Acme Agency does not let you set contacts' tags.",
		"reason":     "team_permission",
		"request_id": "01JQTAG",
	}
	for k, v := range want {
		if payload.Error[k] != v {
			t.Errorf("error.%s = %q, want %q", k, payload.Error[k], v)
		}
	}
}

// A 404 on the PUT is either a server without it or a contact that left the
// team since the read. basa reads again to tell them apart.
func TestContactsTagsOfAContactRemovedWhileSaving(t *testing.T) {
	s := &tagSetServer{putStatus: http.StatusNotFound, putBody: `{"message":"Not found."}`, goneAfterPut: true}
	h := tagSetHarness(t, s)

	_, stderr, code := h.run("contacts", "tags", anaID, "--add", "z1", "--env", "local")

	if code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
	want := "Acme Agency has no contact " + anaID + " any more: it was removed while basa was saving its tags.\n" +
		"basa contacts list --search <name> finds a contact's id.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// The server refuses a repeated id and names it by position; basa sends each
// once.
func TestContactsTagsSetSendsEachIDOnce(t *testing.T) {
	s := &tagSetServer{putStatus: http.StatusOK, putBody: anaRetaggedBody}
	h := tagSetHarness(t, s)

	_, stderr, code := h.run("contacts", "tags", anaID, "--set", "z1,k3Xq9", "--set", "z1", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := `{"tags":["z1","k3Xq9"]}`; s.sent != want {
		t.Errorf("body = %s, want %s", s.sent, want)
	}
}

// Without a version, --add and --remove would send a set that overwrites any
// change made since the read. They refuse; --set, a whole set, goes ahead.
func TestContactsTagsAddWithoutAVersion(t *testing.T) {
	s := &tagSetServer{noETag: true}
	h := tagSetHarness(t, s)

	_, stderr, code := h.run("contacts", "tags", anaID, "--add", "z1", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "The server sent no version with the contact, so basa cannot add or remove tags without risking someone else's change. Nothing was saved.\n" +
		"Use --set with every tag it should have instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.put() {
		t.Error("sent a PUT, want none")
	}
}

func TestContactsTagsSetWithoutAVersion(t *testing.T) {
	s := &tagSetServer{noETag: true, putStatus: http.StatusOK, putBody: anaTaggedBody}
	h := tagSetHarness(t, s)

	_, stderr, code := h.run("contacts", "tags", anaID, "--set", "z1", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if s.sent != `{"tags":["z1"]}` || s.ifMatch != "" {
		t.Errorf("sent %s with If-Match %q, want {\"tags\":[\"z1\"]} with none", s.sent, s.ifMatch)
	}
}

// The read needs View on the Contacts row, which is not the Edit the save
// needs, so the refusal names View.
func TestContactsTagsWithATokenThatCannotViewContacts(t *testing.T) {
	s := &tagSetServer{readStatus: http.StatusForbidden, readErr: `{"message":"This token cannot do that.","reason":"missing_ability"}`}
	h := tagSetHarness(t, s)

	_, stderr, code := h.run("contacts", "tags", anaID, "--add", "z1", "--env", "local")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "The token in BASA_TOKEN cannot view contacts, which basa reads before changing their tags.\n" +
		"Create a token with View ticked on the Contacts row in Basa under settings, then API Tokens, and use that instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// basa's own wording replaces the server's 404, on the read or on a save the
// contact left in the middle of, but --json keeps the server's request id.
func TestContactsTagsJSONNotFoundKeepsTheRequestID(t *testing.T) {
	for _, tc := range []struct {
		name    string
		server  *tagSetServer
		message string
	}{
		{"on the read",
			&tagSetServer{readStatus: http.StatusNotFound, readErr: `{"message":"Not found.","reason":"not_found","request_id":"01JQ404"}`},
			"Acme Agency has no contact " + anaID + "."},
		{"on the save",
			&tagSetServer{goneAfterPut: true, putStatus: http.StatusNotFound, putBody: `{"message":"Not found.","reason":"not_found","request_id":"01JQ404"}`},
			"Acme Agency has no contact " + anaID + " any more: it was removed while basa was saving its tags."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := tagSetHarness(t, tc.server)

			stdout, _, code := h.run("contacts", "tags", anaID, "--add", "z1", "--env", "local", "--json")

			if code != 2 {
				t.Errorf("exit %d, want 2", code)
			}
			var payload struct {
				Error map[string]string `json:"error"`
			}
			if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
				t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
			}
			want := map[string]string{"message": tc.message, "reason": "not_found", "request_id": "01JQ404"}
			for k, v := range want {
				if payload.Error[k] != v {
					t.Errorf("error.%s = %q, want %q", k, payload.Error[k], v)
				}
			}
		})
	}
}

// A 404 on the save is told apart by reading again. When that read is itself
// refused (here, rate limited), basa cannot tell, and says what stopped it
// rather than calling the server one without tags.
func TestContactsTagsWhenTheCheckAfterA404Fails(t *testing.T) {
	s := &tagSetServer{putStatus: http.StatusNotFound, putBody: `{"message":"Not found."}`,
		rereadStatus: http.StatusTooManyRequests, readErr: `{"message":"Too many requests.","reason":"rate_limited"}`}
	h := tagSetHarness(t, s)

	_, stderr, code := h.run("contacts", "tags", anaID, "--add", "z1", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if want := "Too many requests.\nWait a minute and try again.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// The check after a 404 is a read, so a refusal of it names View, the box a
// read needs, not the Edit a save does.
func TestContactsTagsWhenTheCheckAfterA404IsRefused(t *testing.T) {
	s := &tagSetServer{putStatus: http.StatusNotFound, putBody: `{"message":"Not found."}`,
		rereadStatus: http.StatusForbidden, readErr: `{"message":"This token cannot do that.","reason":"missing_ability"}`}
	h := tagSetHarness(t, s)

	_, stderr, code := h.run("contacts", "tags", anaID, "--add", "z1", "--env", "local")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "The token in BASA_TOKEN cannot view contacts, which basa reads before changing their tags.\n" +
		"Create a token with View ticked on the Contacts row in Basa under settings, then API Tokens, and use that instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// --json answers with the contact even when nothing had to change, so a
// script reads one shape either way.
func TestContactsTagsJSONWithNothingToChange(t *testing.T) {
	s := &tagSetServer{}
	h := tagSetHarness(t, s)

	stdout, _, code := h.run("contacts", "tags", anaID, "--add", "k3Xq9", "--env", "local", "--json")

	if code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	var payload struct {
		Data struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Tags []struct {
				ID string `json:"id"`
			} `json:"tags"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
	}
	if payload.Data.ID != anaID || payload.Data.Name != "Ana Souza" || len(payload.Data.Tags) != 2 || payload.Data.Tags[0].ID != "k3Xq9" {
		t.Errorf("stdout = %s, want Ana Souza with k3Xq9 and p7Lm2", stdout)
	}
	if s.put() {
		t.Error("sent a PUT, want none")
	}
}

// --set with no ids, as a script's `--set "$TAGS"` gives when $TAGS is empty,
// would take every tag off. That is what --clear says on purpose; --set
// refuses instead, and sends nothing.
func TestContactsTagsSetWithNoIDs(t *testing.T) {
	for _, value := range []string{"", ",", " , "} {
		t.Run(fmt.Sprintf("%q", value), func(t *testing.T) {
			s := &tagSetServer{putStatus: http.StatusOK, putBody: anaTaggedBody}
			h := tagSetHarness(t, s)

			_, stderr, code := h.run("contacts", "tags", anaID, "--set", value, "--env", "local")

			if code != 1 {
				t.Errorf("exit %d, want 1", code)
			}
			if want := "--set needs at least one tag id; use --clear to take every tag off.\n"; stderr != want {
				t.Errorf("stderr = %q, want %q", stderr, want)
			}
			if s.put() {
				t.Errorf("sent a PUT with %s, want none", s.sent)
			}
		})
	}
}

// --add and --remove read their ids as --set does: spaces around an id are
// dropped, and an empty one is no id at all, so a stray comma neither sends
// "" to the server nor counts as a change.
func TestContactsTagsAddAndRemoveIgnoreBlankIDs(t *testing.T) {
	t.Run("spaces around ids", func(t *testing.T) {
		s := &tagSetServer{putStatus: http.StatusOK, putBody: anaTaggedBody}
		h := tagSetHarness(t, s)

		_, stderr, code := h.run("contacts", "tags", anaID, "--add", "z1, q2,", "--remove", " p7Lm2 ", "--env", "local")

		if code != 0 {
			t.Fatalf("exit %d, stderr:\n%s", code, stderr)
		}
		if want := `{"tags":["k3Xq9","z1","q2"]}`; s.sent != want {
			t.Errorf("sent %s, want %s", s.sent, want)
		}
	})

	t.Run("nothing but commas", func(t *testing.T) {
		s := &tagSetServer{putStatus: http.StatusOK, putBody: anaTaggedBody}
		h := tagSetHarness(t, s)

		_, stderr, code := h.run("contacts", "tags", anaID, "--add", ",", "--remove", " , ", "--env", "local")

		if code != 1 {
			t.Errorf("exit %d, want 1", code)
		}
		if want := "Nothing to change.\nPass --add, --remove, --set or --clear. basa tags list shows the team's tag ids.\n"; stderr != want {
			t.Errorf("stderr = %q, want %q", stderr, want)
		}
		if s.put() {
			t.Errorf("sent a PUT with %s, want none", s.sent)
		}
	})
}

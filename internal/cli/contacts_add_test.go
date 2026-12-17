package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Basa-Futura/basa-cli/internal/config"
)

const newID = "019f7000-1111-7222-8333-944455556666"

// The contact as the POST answers it: the creator just added, with the one
// social account the add sent.
const addedContactBody = `{"data":{"id":"` + newID + `","name":"Lia Mendes","email":"lia@example.com",
  "platforms":[
    {"platform":"instagram","handle":"liamendes","followers":null,"engagement_rate":null,"preferred":false}],
  "tags":[],
  "updated_at":"2026-12-08T10:00:00+00:00",
  "notes":null}}`

// addServer is a fake API for `contacts add`: /me with one team, and a POST
// to the team's contacts that records what it was sent and answers with
// status/body.
type addServer struct {
	status int
	body   string
	me     string // /me's body; meWith("Acme Agency") when empty

	posted      bool
	path        string
	ifMatch     string
	contentType string
	sent        string
}

func (s *addServer) handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	switch {
	case strings.HasSuffix(r.URL.Path, "/api/v1/me"):
		me := s.me
		if me == "" {
			me = meWith("Acme Agency")
		}
		_, _ = w.Write([]byte(me))

	case strings.HasSuffix(r.URL.Path, "/contacts") && r.Method == http.MethodPost:
		raw, _ := io.ReadAll(r.Body)
		s.posted = true
		s.path = r.URL.Path
		s.ifMatch = r.Header.Get("If-Match")
		s.contentType = r.Header.Get("Content-Type")
		s.sent = string(raw)
		if s.status == http.StatusCreated {
			w.Header().Set("Location", "/api/v1/teams/Xz4mP/contacts/"+newID)
		}
		w.WriteHeader(s.status)
		_, _ = w.Write([]byte(s.body))

	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"no route"}`))
	}
}

func addHarness(t *testing.T) (*harness, *addServer) {
	t.Helper()
	s := &addServer{status: http.StatusCreated, body: addedContactBody}
	h := newHarness(t, s.handler)
	t.Setenv(config.EnvVarToken, "42|token")
	return h, s
}

const addedRecord = "" +
	"Environment  local\n" +
	"Team         Acme Agency\n" +
	"Contact      " + newID + "\n" +
	"Name         Lia Mendes\n" +
	"Email        lia@example.com\n" +
	"Platforms    instagram · liamendes\n" +
	"Tags         none\n" +
	"Updated      2026-12-08\n" +
	"Notes        none\n"

func TestContactsAddSendsWhoToAddAndPrintsTheNewContact(t *testing.T) {
	h, s := addHarness(t)

	stdout, stderr, code := h.run("contacts", "add", "--name", "Lia Mendes", "--email", "lia@example.com",
		"--platform", "instagram", "--handle", "liamendes", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if s.path != "/api/v1/teams/Xz4mP/contacts" {
		t.Errorf("path = %q, want the team's contacts", s.path)
	}
	if want := `{"email":"lia@example.com","handle":"liamendes","name":"Lia Mendes","platform":"instagram"}`; s.sent != want {
		t.Errorf("body = %s, want %s", s.sent, want)
	}
	if s.contentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", s.contentType)
	}
	// An add names a target state and takes no version.
	if s.ifMatch != "" {
		t.Errorf("If-Match = %q, want none", s.ifMatch)
	}
	if stdout != addedRecord {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, addedRecord)
	}
	if stderr != "Added.\n" {
		t.Errorf("stderr = %q, want %q", stderr, "Added.\n")
	}
}

// The team and the creator are the key, so adding someone already on the list
// is a 200 that writes nothing. That is success, not an error, but the
// operator must know their name and handle were not applied.
func TestContactsAddWhenTheCreatorIsAlreadyAContact(t *testing.T) {
	h, s := addHarness(t)
	s.status = http.StatusOK

	stdout, stderr, code := h.run("contacts", "add", "--name", "Lia M.", "--email", "lia@example.com", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if stdout != addedRecord {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, addedRecord)
	}
	want := "Already in your contacts, so nothing was changed.\n" +
		"To change their details: basa contacts edit " + newID + "\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// Only the flags typed are sent; what is missing is the server's to say, as
// everywhere else in this CLI.
func TestContactsAddForwardsWhatWasTypedAndRelaysThe422(t *testing.T) {
	h, s := addHarness(t)
	s.status = http.StatusUnprocessableEntity
	s.body = `{"message":"The Email field is required.","errors":{"email":["The Email field is required."]}}`

	_, stderr, code := h.run("contacts", "add", "--name", "Lia Mendes", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if want := `{"name":"Lia Mendes"}`; s.sent != want {
		t.Errorf("body = %s, want %s", s.sent, want)
	}
	if want := "The Email field is required.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestContactsAddWithNothingToAdd(t *testing.T) {
	h, s := addHarness(t)

	_, stderr, code := h.run("contacts", "add", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "Who should be added?\n" +
		"Pass their name and email: basa contacts add --name \"…\" --email …\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.posted {
		t.Error("sent a POST, want none")
	}
}

// `basa contacts add Lia` is the likeliest slip: the name as an argument.
func TestContactsAddRejectsAStrayArgument(t *testing.T) {
	h, s := addHarness(t)

	_, stderr, code := h.run("contacts", "add", "Lia", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "basa contacts add takes no arguments, but got \"Lia\".\n" +
		"Did you mean: basa contacts add --name \"…\" --email …\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.posted {
		t.Error("sent a POST, want none")
	}
}

// The server's 403 names a missing ability with reason missing_ability (web
// PR 691). A stored login asks again at login, so that is the answer.
func TestContactsAddWithALoginThatCannotAdd(t *testing.T) {
	h, s := addHarness(t)
	s.status = http.StatusForbidden
	s.body = `{"message":"This token can't do that.","hint":"It needs the read and contact.create abilities.","reason":"missing_ability"}`
	t.Setenv(config.EnvVarToken, "")
	withStdin(t, "42|stored\n")
	if _, stderr, code := h.run("auth", "login", "--env", "local"); code != 0 {
		t.Fatalf("login exited %d:\n%s", code, stderr)
	}

	_, stderr, code := h.run("contacts", "add", "--name", "Lia Mendes", "--email", "lia@example.com", "--env", "local")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "Your login to local cannot add contacts.\n" +
		"Log in again and tick Add on the Contacts row: basa auth login --env local\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestContactsAddWithATokenFromTheEnvironmentThatCannotAdd(t *testing.T) {
	h, s := addHarness(t)
	s.status = http.StatusForbidden
	s.body = `{"message":"This token can't do that.","hint":"It needs the read and contact.create abilities.","reason":"missing_ability"}`

	_, stderr, code := h.run("contacts", "add", "--name", "Lia Mendes", "--email", "lia@example.com", "--env", "local")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "The token in BASA_TOKEN cannot add contacts.\n" +
		"Create a token with Add ticked on the Contacts row in Basa under settings, then API Tokens, and use that instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// Refused for another reason (a role that may not add): the server's words
// are relayed, and the exit code is "ask someone for access".
func TestContactsAddRefusedByRole(t *testing.T) {
	h, s := addHarness(t)
	s.status = http.StatusForbidden
	s.body = `{"message":"You can't add contacts on this team.","hint":"Ask a team admin.","reason":"not_permitted"}`

	_, stderr, code := h.run("contacts", "add", "--name", "Lia Mendes", "--email", "lia@example.com", "--env", "local")

	if code != 4 {
		t.Errorf("exit %d, want 4", code)
	}
	if want := "You can't add contacts on this team.\nAsk a team admin.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// A server from before adding answers a POST to the contacts list with 405:
// the GET route is there, the POST is not. Saying so beats "log in again",
// which on such a server could never help.
func TestContactsAddAgainstAServerWithoutAdding(t *testing.T) {
	h, s := addHarness(t)
	s.status = http.StatusMethodNotAllowed
	s.body = `{"message":"The POST method is not supported for route api/v1/teams/Xz4mP/contacts. Supported methods: GET, HEAD."}`

	_, stderr, code := h.run("contacts", "add", "--name", "Lia Mendes", "--email", "lia@example.com", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "The local environment does not offer adding contacts yet.\n" +
		"It needs a newer Basa server; the web's Talent Network can add the contact.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestContactsAddJSONIsTheAPIShape(t *testing.T) {
	h, _ := addHarness(t)

	stdout, stderr, code := h.run("contacts", "add", "--name", "Lia Mendes", "--email", "lia@example.com", "--env", "local", "--json")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	var got, want any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
	}
	_ = json.Unmarshal([]byte(addedContactBody), &want)
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Errorf("stdout = %s\nwant the API's payload = %s", gotJSON, wantJSON)
	}
}

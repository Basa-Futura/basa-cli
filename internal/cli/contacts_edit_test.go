package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Basa-Futura/basa-cli/internal/config"
)

// The contact as the PATCH answers it: Ana with the notes the edit sent.
const editedContactBody = `{"data":{"id":"` + anaID + `","name":"Ana Souza","email":"ana@example.com",
  "platforms":[
    {"platform":"instagram","handle":"anasouza","followers":48200,"engagement_rate":"3.1","preferred":true}],
  "tags":[{"type":null,"name":"Repeat"}],
  "updated_at":"2026-11-30T10:00:00+00:00",
  "notes":"Call Tuesday."}}`

// editServer is a fake API for `contacts edit`: /me with the given token
// abilities, a contact GET that answers with getETag (none when empty), and a
// PATCH that records what it was sent and answers with patchStatus/patchBody.
type editServer struct {
	abilities   string
	teamFields  string // appended inside the team object, e.g. `,"can":[]`
	read        bool
	getETag     string
	patchStatus int
	patchBody   string
	patchETag   string

	// What the PATCH carried, and whether one arrived at all.
	patched     bool
	path        string
	ifMatch     string
	contentType string
	body        string
}

func (s *editServer) handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	switch {
	case strings.HasSuffix(r.URL.Path, "/api/v1/me"):
		_, _ = w.Write([]byte(`{"data":{"id":"bR8kT","name":"Dana Reed","email":"dana@example.test",
		  "teams":[{"id":"Xz4mP","name":"Acme Agency","personal":false` + s.teamFields + `}],
		  "token":{"name":"Basa CLI (paired)","abilities":` + s.abilities + `,"expires_at":null}}}`))

	case strings.Contains(r.URL.Path, "/contacts/") && r.Method == http.MethodGet:
		s.read = true
		if s.getETag != "" {
			w.Header().Set("ETag", s.getETag)
		}
		_, _ = w.Write([]byte(contactBody))

	case strings.Contains(r.URL.Path, "/contacts/") && r.Method == http.MethodPatch:
		raw, _ := io.ReadAll(r.Body)
		s.patched = true
		s.path = r.URL.Path
		s.ifMatch = r.Header.Get("If-Match")
		s.contentType = r.Header.Get("Content-Type")
		s.body = string(raw)
		if s.patchETag != "" {
			w.Header().Set("ETag", s.patchETag)
		}
		w.WriteHeader(s.patchStatus)
		_, _ = w.Write([]byte(s.patchBody))

	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"no route"}`))
	}
}

// editHarness is a server that will accept the edit: an update-capable token,
// a contact with a version, and a PATCH that succeeds. Tests change one thing.
func editHarness(t *testing.T) (*harness, *editServer) {
	t.Helper()
	s := &editServer{
		abilities:   `["read","contact.update"]`,
		getETag:     `"` + anaID + `.3.ab12"`,
		patchStatus: http.StatusOK,
		patchBody:   editedContactBody,
		patchETag:   `"` + anaID + `.4.ab12"`,
	}
	h := newHarness(t, s.handler)
	t.Setenv(config.EnvVarToken, "42|token")
	return h, s
}

func TestContactsEditSendsOnlyTheFieldsGivenWithTheVersionRead(t *testing.T) {
	h, s := editHarness(t)

	stdout, stderr, code := h.run("contacts", "edit", anaID, "--notes", "Call Tuesday.", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if s.path != "/api/v1/teams/Xz4mP/contacts/"+anaID {
		t.Errorf("path = %q, want the team's contact", s.path)
	}
	if want := `"` + anaID + `.3.ab12"`; s.ifMatch != want {
		t.Errorf("If-Match = %q, want the ETag the read returned, %q", s.ifMatch, want)
	}
	if s.contentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", s.contentType)
	}
	if want := `{"notes":"Call Tuesday."}`; s.body != want {
		t.Errorf("body = %s, want %s: a field not given must not be sent", s.body, want)
	}
	// The answer is the contact as a following GET shows it, rendered as show
	// renders it.
	want := "" +
		"Environment  local\n" +
		"Team         Acme Agency\n" +
		"Contact      " + anaID + "\n" +
		"Name         Ana Souza\n" +
		"Email        ana@example.com\n" +
		"Platforms    instagram · anasouza · 48,200 followers · 3.1% engagement · preferred\n" +
		"Tags         Repeat\n" +
		"Updated      2026-11-30\n" +
		"Notes        Call Tuesday.\n"
	if stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
	if stderr != "Saved.\n" {
		t.Errorf("stderr = %q, want %q", stderr, "Saved.\n")
	}
}

// An empty value is how an operator clears a field. It goes as JSON null, which
// for name and email removes the team's override so the person's own shows.
func TestContactsEditSendsAnEmptyValueAsNull(t *testing.T) {
	h, s := editHarness(t)

	_, stderr, code := h.run("contacts", "edit", anaID, "--name", "", "--email=", "--notes", "", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := `{"email":null,"name":null,"notes":null}`; s.body != want {
		t.Errorf("body = %s, want %s", s.body, want)
	}
}

// nginx's gzip turns a strong ETag weak on the way out; the server accepts the
// weak form back, so the CLI echoes exactly what it was given.
func TestContactsEditEchoesAWeakETagAsReceived(t *testing.T) {
	h, s := editHarness(t)
	s.getETag = `W/"` + anaID + `.3.ab12"`

	_, stderr, code := h.run("contacts", "edit", anaID, "--name", "Ana S.", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := `W/"` + anaID + `.3.ab12"`; s.ifMatch != want {
		t.Errorf("If-Match = %q, want %q", s.ifMatch, want)
	}
	if want := `{"name":"Ana S."}`; s.body != want {
		t.Errorf("body = %s, want %s", s.body, want)
	}
}

func TestContactsEditReadsNotesFromAFile(t *testing.T) {
	h, s := editHarness(t)
	path := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(path, []byte("Prefers email.\r\nAgent: Jordan Lee\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes-file", path, "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	// The newlines an editor or echo leaves at the end are not part of the
	// note; the ones inside it are, as typed.
	if want := `{"notes":"Prefers email.\r\nAgent: Jordan Lee"}`; s.body != want {
		t.Errorf("body = %s, want %s", s.body, want)
	}
}

func TestContactsEditReadsNotesFromStdin(t *testing.T) {
	h, s := editHarness(t)
	withStdin(t, "Line one\nLine two\n")

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes-file", "-", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := `{"notes":"Line one\nLine two"}`; s.body != want {
		t.Errorf("body = %s, want %s", s.body, want)
	}
}

// An empty file is far more often a mistake (nothing piped in, the wrong path
// to a fresh file) than a wish to delete the notes, which --notes "" says.
func TestContactsEditRefusesAnEmptyNotesFile(t *testing.T) {
	h, s := editHarness(t)
	withStdin(t, "\n")

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes-file", "-", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "The notes file is empty, so nothing was changed.\n" +
		"To clear the notes, pass --notes \"\".\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.patched {
		t.Error("sent a PATCH, want none")
	}
}

func TestContactsEditRefusesNotesTwice(t *testing.T) {
	h, s := editHarness(t)

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes", "x", "--notes-file", "-", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if want := "Pass --notes or --notes-file, not both.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.patched {
		t.Error("sent a PATCH, want none")
	}
}

func TestContactsEditWithNothingToChange(t *testing.T) {
	h, s := editHarness(t)

	_, stderr, code := h.run("contacts", "edit", anaID, "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "Nothing to change.\n" +
		"Pass at least one of --name, --email, --notes or --notes-file.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.patched {
		t.Error("sent a PATCH, want none")
	}
}

func TestContactsEditNeedsAnID(t *testing.T) {
	h, s := editHarness(t)

	_, stderr, code := h.run("contacts", "edit", "--notes", "x", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "Which contact?\nPass its id: basa contacts edit <id> --notes \"…\" --env <name>\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.patched {
		t.Error("sent a PATCH, want none")
	}
}

// A server from before the first write answers the read with no ETag. Saying so
// beats sending the PATCH and relaying a bare 405.
func TestContactsEditAgainstAServerWithoutWrites(t *testing.T) {
	h, s := editHarness(t)
	s.getETag = ""

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes", "x", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "The local environment does not offer editing contacts yet.\n" +
		"It needs a newer Basa server; the web's Talent Network can edit the contact.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.patched {
		t.Error("sent a PATCH, want none")
	}
}

// On a server without writes, logging in again grants read alone, so "log in
// again" would send the operator round in a loop. The server is named first.
func TestContactsEditNamesAnOldServerBeforeAReadOnlyToken(t *testing.T) {
	h, s := editHarness(t)
	s.getETag = ""
	s.abilities = `["read"]`

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes", "x", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if want := "The local environment does not offer editing contacts yet.\n"; !strings.HasPrefix(stderr, want) {
		t.Errorf("stderr = %q, want it to start %q", stderr, want)
	}
}

// basa always sends If-Match, so a 428 is basa's bug, and says so rather than
// asking the operator to fix something they cannot see.
func TestContactsEditWhenTheServerWantsAVersion(t *testing.T) {
	h, s := editHarness(t)
	s.patchStatus = http.StatusPreconditionRequired
	s.patchBody = `{"message":"This request needs an If-Match header.","reason":"if_match_required"}`

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes", "x", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "The server refused the edit because basa sent no version with it (428).\n" +
		"This is a bug in basa — report it with the command you ran.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// A token from BASA_TOKEN was made by hand on the API Tokens screen, so logging
// in again would not change it: the fix is a new token with update ticked.
func TestContactsEditWithAReadOnlyTokenFromTheEnvironment(t *testing.T) {
	h, s := editHarness(t)
	s.abilities = `["read"]`

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes", "x", "--env", "local")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "The token in BASA_TOKEN cannot edit contacts.\n" +
		"Create a token with Edit ticked on the Contacts row in Basa under settings, then API Tokens, and use that instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.patched {
		t.Error("sent a PATCH, want none")
	}
}

// Every login from before the server's first write was reduced to read when it
// deployed. Logging in again asks for update, so that is the answer.
func TestContactsEditWithAReadOnlyLogin(t *testing.T) {
	h, s := editHarness(t)
	s.abilities = `["read"]`
	t.Setenv(config.EnvVarToken, "")
	withStdin(t, "42|stored\n")
	if _, stderr, code := h.run("auth", "login", "--env", "local"); code != 0 {
		t.Fatalf("login exited %d:\n%s", code, stderr)
	}

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes", "x", "--env", "local")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "Your login to local cannot edit contacts.\n" +
		"Log in again and tick Edit on the Contacts row: basa auth login --env local\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.patched {
		t.Error("sent a PATCH, want none")
	}
}

// A token minted between web PRs 687 and 691 holds the coarse `update`, which
// the server now refuses for every write. Logging in again asks for
// contact.update, so that is the answer, before any PATCH is sent.
func TestContactsEditRefusesTheRetiredUpdateAbility(t *testing.T) {
	h, s := editHarness(t)
	s.abilities = `["read","update"]`
	t.Setenv(config.EnvVarToken, "")
	withStdin(t, "42|stored\n")
	if _, stderr, code := h.run("auth", "login", "--env", "local"); code != 0 {
		t.Fatalf("login exited %d:\n%s", code, stderr)
	}

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes", "x", "--env", "local")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "Your login to local cannot edit contacts.\n" +
		"Log in again and tick Edit on the Contacts row: basa auth login --env local\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.patched {
		t.Error("sent a PATCH, want none")
	}
}

// The server answers 200 when the edit is already in place, so a 412 means
// someone else changed the contact between the read and the write.
func TestContactsEditWhenTheContactChangedMeanwhile(t *testing.T) {
	h, s := editHarness(t)
	s.patchStatus = http.StatusPreconditionFailed
	s.patchBody = `{"message":"This contact changed since you read it.",
	  "hint":"Fetch it again, make your change to what it shows now, and send its new ETag in If-Match.",
	  "reason":"stale_version"}`

	// The hint runs on the environment and team the edit did: the team as its
	// id, whatever --team was given as.
	stdout, stderr, code := h.run("contacts", "edit", anaID, "--notes", "x", "--env", "local", "--team", "Acme")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want nothing", stdout)
	}
	want := "Someone changed this contact while basa was saving your edit, so nothing was saved.\n" +
		"See what changed with basa contacts show " + anaID + " --env local --team Xz4mP, then run your edit again.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// One line per problem, in the order the server gave them, so each names the
// flag to fix. Laravel's top-level message only says "(and 1 more error)".
func TestContactsEditListsEveryInvalidField(t *testing.T) {
	h, s := editHarness(t)
	s.patchStatus = http.StatusUnprocessableEntity
	s.patchBody = `{"message":"The name field must not be greater than 255 characters. (and 1 more error)",
	  "errors":{
	    "name":["The name field must not be greater than 255 characters."],
	    "email":["The email field must be a valid email address."]}}`

	_, stderr, code := h.run("contacts", "edit", anaID, "--name", "x", "--email", "nope", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "The name field must not be greater than 255 characters.\n" +
		"The email field must be a valid email address.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// Refused by the Action (a Member without contact.update): the server's reason
// is relayed and the exit code is "ask someone for access".
func TestContactsEditRefused(t *testing.T) {
	h, s := editHarness(t)
	s.patchStatus = http.StatusForbidden
	s.patchBody = `{"message":"You do not have permission to edit this contact.","hint":"Ask a team admin."}`

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes", "x", "--env", "local")

	if code != 4 {
		t.Errorf("exit %d, want 4", code)
	}
	if want := "You do not have permission to edit this contact.\nAsk a team admin.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestContactsEditJSONIsTheAPIShape(t *testing.T) {
	h, _ := editHarness(t)

	stdout, stderr, code := h.run("contacts", "edit", anaID, "--notes", "Call Tuesday.", "--env", "local", "--json")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	var got, want any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
	}
	_ = json.Unmarshal([]byte(editedContactBody), &want)
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Errorf("stdout = %s\nwant the API's payload = %s", gotJSON, wantJSON)
	}
}

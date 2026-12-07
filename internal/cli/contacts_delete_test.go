package cli_test

// basa contacts delete: DELETE /api/v1/teams/{team}/contacts/{contact}
// (basa-web #2311, plan C3). 204 on success; the id is a 404 from then on,
// including for a repeat. It needs contact.read and contact.delete, and only
// the team's owner and admins can remove a contact.

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Basa-Futura/basa-cli/internal/config"
)

// deleteServer is a fake API for `contacts delete`: /me with the given token
// abilities and team fields, the contact (or a 404), and a DELETE that answers
// deleteStatus/deleteBody. It records every request it was sent.
type deleteServer struct {
	abilities    string
	teamFields   string
	readStatus   int
	deleteStatus int
	deleteBody   string

	requests []string // "METHOD path", in order
}

func (s *deleteServer) handler(w http.ResponseWriter, r *http.Request) {
	s.requests = append(s.requests, r.Method+" "+r.URL.Path)
	w.Header().Set("Content-Type", "application/json")

	switch {
	case strings.HasSuffix(r.URL.Path, "/api/v1/me"):
		_, _ = w.Write([]byte(meWithCan(s.abilities, s.teamFields)))

	case strings.Contains(r.URL.Path, "/contacts/") && r.Method == http.MethodGet:
		if s.readStatus != http.StatusOK {
			w.WriteHeader(s.readStatus)
			_, _ = w.Write([]byte(`{"message":"Not found."}`))
			return
		}
		_, _ = w.Write([]byte(contactBody))

	case strings.Contains(r.URL.Path, "/contacts/") && r.Method == http.MethodDelete:
		w.WriteHeader(s.deleteStatus)
		_, _ = w.Write([]byte(s.deleteBody))

	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"no route"}`))
	}
}

// deleted reports whether a DELETE was sent.
func (s *deleteServer) deleted() bool {
	for _, r := range s.requests {
		if strings.HasPrefix(r, http.MethodDelete+" ") {
			return true
		}
	}
	return false
}

// deleteHarness is a server that will accept the removal: a token and a team
// that both allow it, the contact on the team, and a DELETE that answers 204.
func deleteHarness(t *testing.T) (*harness, *deleteServer) {
	t.Helper()
	s := &deleteServer{
		abilities:    `["contact.read","contact.delete"]`,
		teamFields:   `,"disabled":false,"can":["contact.read","contact.delete"]`,
		readStatus:   http.StatusOK,
		deleteStatus: http.StatusNoContent,
	}
	h := newHarness(t, s.handler)
	t.Setenv(config.EnvVarToken, "42|token")
	return h, s
}

func TestContactsDeleteWithYesRemovesTheContact(t *testing.T) {
	h, s := deleteHarness(t)

	stdout, stderr, code := h.run("contacts", "delete", anaID, "--yes", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := "DELETE /api/v1/teams/Xz4mP/contacts/" + anaID; s.requests[len(s.requests)-1] != want {
		t.Errorf("last request = %q, want %q", s.requests[len(s.requests)-1], want)
	}
	if want := "Removed Ana Souza from Acme Agency's contacts.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want nothing", stdout)
	}
}

// The web says "Remove", so `remove` is the same command.
func TestContactsRemoveIsTheSameCommand(t *testing.T) {
	h, s := deleteHarness(t)

	_, stderr, code := h.run("contacts", "remove", anaID, "--yes", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if !s.deleted() {
		t.Error("no DELETE was sent")
	}
}

// Without --yes, basa asks first; with no terminal to ask at, it refuses
// before talking to the server at all. (A test binary's stdin is never a
// terminal; the question itself is covered in internal/commands.)
func TestContactsDeleteWithoutYesAndNoTerminalRefuses(t *testing.T) {
	h, s := deleteHarness(t)

	_, stderr, code := h.run("contacts", "delete", anaID, "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "basa asks before removing a contact, and there is no terminal here to ask at.\n" +
		"Pass --yes to remove it without asking.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if len(s.requests) != 0 {
		t.Errorf("requests = %v, want none", s.requests)
	}
}

func TestContactsDeleteWithoutAnID(t *testing.T) {
	h, s := deleteHarness(t)

	_, stderr, code := h.run("contacts", "delete", "--yes", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "Which contact?\nPass its id: basa contacts delete <id> --env <name>\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if len(s.requests) != 0 {
		t.Errorf("requests = %v, want none", s.requests)
	}
}

// Another team's contact, a made-up id and one removed already are all the
// same 404, and there is nothing to send.
func TestContactsDeleteOfAContactNotOnTheTeam(t *testing.T) {
	h, s := deleteHarness(t)
	s.readStatus = http.StatusNotFound

	_, stderr, code := h.run("contacts", "delete", anaID, "--yes", "--env", "local")

	if code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
	want := "Acme Agency has no contact " + anaID + ": it is not on the team's list, or it was removed already.\n" +
		"basa contacts list --search <name> finds a contact's id.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.deleted() {
		t.Error("sent a DELETE, want none")
	}
}

// Removed by someone else between basa's read and its DELETE: the same 404,
// and the same words.
func TestContactsDeleteRemovedMeanwhile(t *testing.T) {
	h, s := deleteHarness(t)
	s.deleteStatus = http.StatusNotFound
	s.deleteBody = `{"message":"Not found."}`

	_, stderr, code := h.run("contacts", "delete", anaID, "--yes", "--env", "local")

	if code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
	want := "Acme Agency has no contact " + anaID + ": it is not on the team's list, or it was removed already.\n" +
		"basa contacts list --search <name> finds a contact's id.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// Only owners and admins can remove a contact. The team's `can` says so
// before anything is read or sent.
func TestContactsDeleteRefusedByWhatTheTeamAllows(t *testing.T) {
	h, s := deleteHarness(t)
	s.teamFields = `,"disabled":false,"can":["contact.read","contact.update"]`

	_, stderr, code := h.run("contacts", "delete", anaID, "--yes", "--env", "local")

	if code != 4 {
		t.Errorf("exit %d, want 4", code)
	}
	want := "Your access on Acme Agency does not let you remove contacts.\n" +
		"Ask an admin of Acme Agency if you need to.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if want := []string{"GET /api/v1/me"}; strings.Join(s.requests, ",") != strings.Join(want, ",") {
		t.Errorf("requests = %v, want only %v", s.requests, want)
	}
}

func TestContactsDeleteWithATokenThatWasNotGivenRemove(t *testing.T) {
	h, s := deleteHarness(t)
	s.abilities = `["contact.read"]`
	s.teamFields = `,"disabled":false,"can":["contact.read"]`

	_, stderr, code := h.run("contacts", "delete", anaID, "--yes", "--env", "local")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "The token in BASA_TOKEN cannot remove contacts.\n" +
		"Create a token with Remove ticked on the Contacts row in Basa under settings, then API Tokens, and use that instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.deleted() {
		t.Error("sent a DELETE, want none")
	}
}

// A server without `can`: the DELETE's own 403 is what says so.
func TestContactsDeleteRefusedForTheTokenByTheServer(t *testing.T) {
	h, s := deleteHarness(t)
	s.teamFields = ""
	s.deleteStatus = http.StatusForbidden
	s.deleteBody = `{"message":"This token does not allow that.","hint":"Create a token with contact.delete.","reason":"missing_ability"}`

	_, stderr, code := h.run("contacts", "delete", anaID, "--yes", "--env", "local")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "The token in BASA_TOKEN cannot remove contacts.\n" +
		"Create a token with Remove ticked on the Contacts row in Basa under settings, then API Tokens, and use that instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// Without `can` (or with a role changed between /me and the DELETE), the
// server's own 403 is what refuses the role. Its reason is the documented
// code, so basa words it as it words the `can` refusal. The reshaped API
// spells it team_permission; servers before it, denied.team-permission.
func TestContactsDeleteRefusedForTheRoleByTheServer(t *testing.T) {
	for _, reason := range []string{"team_permission", "explicit_override", "denied.team-permission", "denied.explicit-override"} {
		t.Run(reason, func(t *testing.T) {
			h, s := deleteHarness(t)
			s.teamFields = ""
			s.deleteStatus = http.StatusForbidden
			s.deleteBody = `{"message":"You cannot do that on this team.","hint":"Ask a team admin.","reason":"` + reason + `"}`

			_, stderr, code := h.run("contacts", "delete", anaID, "--yes", "--env", "local")

			if code != 4 {
				t.Errorf("exit %d, want 4", code)
			}
			want := "Your access on Acme Agency does not let you remove contacts.\n" +
				"Ask an admin of Acme Agency if you need to.\n"
			if stderr != want {
				t.Errorf("stderr = %q, want %q", stderr, want)
			}
		})
	}
}

func TestContactsDeleteOnATeamTheServerSaysIsDisabled(t *testing.T) {
	for _, reason := range []string{"team_disabled", "denied.team-disabled"} {
		t.Run(reason, func(t *testing.T) {
			h, s := deleteHarness(t)
			s.teamFields = ""
			s.deleteStatus = http.StatusForbidden
			s.deleteBody = `{"message":"This team is disabled.","reason":"` + reason + `"}`

			_, stderr, code := h.run("contacts", "delete", anaID, "--yes", "--env", "local")

			if code != 4 {
				t.Errorf("exit %d, want 4", code)
			}
			want := "Acme Agency is disabled, so nothing on it can be changed.\n" +
				"Ask a Basa administrator if that is unexpected.\n"
			if stderr != want {
				t.Errorf("stderr = %q, want %q", stderr, want)
			}
		})
	}
}

// Any other 403, such as API access being off for the account, keeps the
// server's own words: they say what basa cannot.
func TestContactsDeleteKeepsTheServersWordsForOtherRefusals(t *testing.T) {
	h, s := deleteHarness(t)
	s.teamFields = ""
	s.deleteStatus = http.StatusForbidden
	s.deleteBody = `{"message":"API access is not enabled for your account.","hint":"Ask your Basa contact to enable it."}`

	_, stderr, code := h.run("contacts", "delete", anaID, "--yes", "--env", "local")

	if code != 4 {
		t.Errorf("exit %d, want 4", code)
	}
	want := "API access is not enabled for your account.\nAsk your Basa contact to enable it.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestContactsDeleteOnAServerWithoutIt(t *testing.T) {
	h, s := deleteHarness(t)
	s.teamFields = ""
	s.deleteStatus = http.StatusMethodNotAllowed
	s.deleteBody = `{"message":"The DELETE method is not supported for route."}`

	_, stderr, code := h.run("contacts", "delete", anaID, "--yes", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "The local environment does not offer removing contacts yet.\n" +
		"It needs a newer Basa server; the web's Talent Network can remove the contact.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// The DELETE answers 204 with no body, so --json gives the contact as basa
// read it just before removing it: a record of what was removed.
func TestContactsDeleteJSONGivesTheContactItRemoved(t *testing.T) {
	h, _ := deleteHarness(t)

	stdout, stderr, code := h.run("contacts", "delete", anaID, "--yes", "--json", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	var got struct {
		Data struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
	}
	if got.Data.ID != anaID || got.Data.Name != "Ana Souza" {
		t.Errorf("data = %+v, want Ana Souza, %s", got.Data, anaID)
	}
	if want := "Removed Ana Souza from Acme Agency's contacts.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

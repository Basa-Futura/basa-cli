package cli_test

// GET /me's teams[].can (basa-web PR 708): what this request can do on each
// team, from the token, the caller's role and overrides, the team's state and
// the account's buyer gate together. A write is listed only with its read. A
// server without it sends no `can`, and then the CLI falls back to the token's
// abilities, as before.

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Basa-Futura/basa-cli/internal/config"
)

// --- contacts edit ---------------------------------------------------------

func TestContactsEditWhenTheTeamAllowsIt(t *testing.T) {
	h, s := editHarness(t)
	s.abilities = `["contact.read","contact.update"]`
	s.teamFields = `,"disabled":false,"can":["contact.read","contact.update"]`

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes", "Call Tuesday.", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if !s.patched {
		t.Error("no PATCH was sent")
	}
}

// The token may edit, but this team does not let this person: a role, an
// override or the team's plan. Logging in again cannot change that, so it is
// "ask someone", and nothing is sent.
func TestContactsEditRefusedByWhatTheTeamAllows(t *testing.T) {
	h, s := editHarness(t)
	s.abilities = `["contact.read","contact.update"]`
	s.teamFields = `,"disabled":false,"can":["contact.read"]`

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes", "Call Tuesday.", "--env", "local")

	if code != 4 {
		t.Errorf("exit %d, want 4", code)
	}
	want := "Your access on Acme Agency does not let you edit contacts.\n" +
		"Ask an admin of Acme Agency if you need to.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.patched || s.read {
		t.Errorf("read=%v patched=%v, want neither: the answer was already known", s.read, s.patched)
	}
}

func TestContactsEditOnADisabledTeam(t *testing.T) {
	h, s := editHarness(t)
	s.abilities = `["contact.read","contact.update"]`
	s.teamFields = `,"disabled":true,"can":[]`

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes", "Call Tuesday.", "--env", "local")

	if code != 4 {
		t.Errorf("exit %d, want 4", code)
	}
	want := "Acme Agency is disabled, so nothing on it can be changed.\n" +
		"Ask a Basa administrator if that is unexpected.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.patched {
		t.Error("sent a PATCH, want none")
	}
}

// `can` lacks contact.update because the token does: the login is the fix,
// and the consent page's grid starts with nothing ticked.
func TestContactsEditWithATokenThatWasNotGivenEdit(t *testing.T) {
	h, s := editHarness(t)
	s.abilities = `["contact.read"]`
	s.teamFields = `,"disabled":false,"can":["contact.read"]`

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes", "Call Tuesday.", "--env", "local")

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

// --- contacts add ----------------------------------------------------------

func meWithCan(abilities, teamFields string) string {
	return `{"data":{"id":"bR8kT","name":"Dana Reed","email":"dana@example.test",
	  "teams":[{"id":"Xz4mP","name":"Acme Agency","personal":false` + teamFields + `}],
	  "token":{"name":"basa-cli","abilities":` + abilities + `,"expires_at":null}}}`
}

func TestContactsAddRefusedByWhatTheTeamAllows(t *testing.T) {
	h, s := addHarness(t)
	s.me = meWithCan(`["contact.read","contact.create"]`, `,"disabled":false,"can":["contact.read"]`)

	_, stderr, code := h.run("contacts", "add", "--name", "Lia Mendes", "--email", "lia@example.com", "--env", "local")

	if code != 4 {
		t.Errorf("exit %d, want 4", code)
	}
	want := "Your access on Acme Agency does not let you add contacts.\n" +
		"Ask an admin of Acme Agency if you need to.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.posted {
		t.Error("sent a POST, want none")
	}
}

func TestContactsAddWithATokenThatWasNotGivenAdd(t *testing.T) {
	h, s := addHarness(t)
	s.me = meWithCan(`["contact.read"]`, `,"disabled":false,"can":["contact.read"]`)

	_, stderr, code := h.run("contacts", "add", "--name", "Lia Mendes", "--email", "lia@example.com", "--env", "local")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "The token in BASA_TOKEN cannot add contacts.\n" +
		"Create a token with Add ticked on the Contacts row in Basa under settings, then API Tokens, and use that instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.posted {
		t.Error("sent a POST, want none")
	}
}

func TestContactsAddWhenTheTeamAllowsIt(t *testing.T) {
	h, s := addHarness(t)
	s.me = meWithCan(`["contact.read","contact.create"]`, `,"disabled":false,"can":["contact.read","contact.create"]`)

	_, stderr, code := h.run("contacts", "add", "--name", "Lia Mendes", "--email", "lia@example.com", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if !s.posted {
		t.Error("no POST was sent")
	}
}

// --- me --------------------------------------------------------------------

// A token reaches every team, and the role on each decides, so `me` says what
// each team allows, one line per team under Teams.
func TestMeShowsWhatEachTeamAllows(t *testing.T) {
	h := newHarness(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"id":"bR8kT","name":"Dana Reed","email":"dana@example.test",
		  "teams":[
		    {"id":"Xz4mP","name":"Acme Agency","personal":false,"disabled":false,"can":["contact.read","deal.read","contact.update"]},
		    {"id":"Hb2Rt","name":"Northwind","personal":false,"disabled":false,"can":[]},
		    {"id":"Qd7Lw","name":"Old Co","personal":false,"disabled":true,"can":[]}],
		  "token":{"name":"basa-cli","abilities":["contact.read","deal.read","contact.update"],"expires_at":null}}}`))
	})
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, stderr, code := h.run("me", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	want := "" +
		"Teams        Acme Agency (Xz4mP) · contact.read, deal.read, contact.update\n" +
		"             Northwind (Hb2Rt) · nothing\n" +
		"             Old Co (Qd7Lw) · nothing: the team is disabled\n" +
		"Token        basa-cli\n" +
		"Token can    contact.read, deal.read, contact.update\n"
	if !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant it to contain:\n%s", stdout, want)
	}
}

// A server without `can` cannot say: the teams stay on one line.
func TestMeWithoutCanListsTheTeamsAsBefore(t *testing.T) {
	h := newHarness(t, okHandler)
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, stderr, code := h.run("me", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if !strings.Contains(stdout, "Teams        Acme Agency (Xz4mP)\n") {
		t.Errorf("stdout:\n%s\nwant the teams on one line, with no abilities", stdout)
	}
}

// --- large replies ---------------------------------------------------------

func notificationWithMessage(message string) string {
	return `{"data":{"id":"` + assignedID + `","type":"deal_assigned","message":"` + message + `",
	  "read":false,"read_at":null,"created_at":"2026-12-09T09:30:00+00:00"}}`
}

// A valid reply over 1 MiB was cut where the reader stopped and reported as
// unreadable JSON.
func TestALargeReplyIsReadWhole(t *testing.T) {
	long := strings.Repeat("a", 2<<20)
	h := newHarness(t, notificationsAPI(notificationWithMessage(long), nil))
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, stderr, code := h.run("notifications", "show", assignedID, "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%.300s", code, stderr)
	}
	if !strings.Contains(stdout, long) {
		t.Error("stdout does not carry the whole 2 MiB message")
	}
}

// Past the cap the reply is not read on, and basa says why rather than
// reporting the first 16 MiB as unreadable.
func TestAReplyOverTheCapSaysItIsTooLarge(t *testing.T) {
	h := newHarness(t, notificationsAPI(notificationWithMessage(strings.Repeat("a", 17<<20)), nil))
	t.Setenv(config.EnvVarToken, "42|token")

	_, stderr, code := h.run("notifications", "show", assignedID, "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "The local environment's reply was larger than 16 MiB, so basa stopped reading it.\n" +
		"Ask for less at a time (a smaller --limit, or a filter), or report it with the command you ran.\n"
	if stderr != want {
		t.Errorf("stderr = %.400q, want %q", stderr, want)
	}
}

// --- review follow-ups -----------------------------------------------------

// `can` is an open set the CLI reads, not one it should fail on: a value that
// is not a list counts as not sent, and entries that are not strings are
// dropped, as the iOS app does (basa-app-ios #49). Strict, either one failed
// the whole of /me, and with it me, contacts edit and contacts add.
func TestMeToleratesACanItCannotRead(t *testing.T) {
	h := newHarness(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"id":"bR8kT","name":"Dana Reed","email":"dana@example.test",
		  "teams":[
		    {"id":"Xz4mP","name":"Acme Agency","personal":false,"can":null},
		    {"id":"Hb2Rt","name":"Northwind","personal":false,"can":"contact.read"},
		    {"id":"Qd7Lw","name":"Old Co","personal":false,"can":["contact.read",5,{}]}],
		  "token":{"name":"basa-cli","abilities":["contact.read"],"expires_at":null}}}`))
	})
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, stderr, code := h.run("me", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	want := "" +
		"Teams        Acme Agency (Xz4mP) · not reported\n" +
		"             Northwind (Hb2Rt) · not reported\n" +
		"             Old Co (Qd7Lw) · contact.read\n"
	if !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant it to contain:\n%s", stdout, want)
	}
}

// A team the server sent no `can` for is not known to allow nothing.
func TestMeSaysNotReportedForATeamWithoutCan(t *testing.T) {
	h := newHarness(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"id":"bR8kT","name":"Dana Reed","email":"dana@example.test",
		  "teams":[
		    {"id":"Xz4mP","name":"Acme Agency","personal":false,"can":["contact.read"]},
		    {"id":"Hb2Rt","name":"Northwind","personal":false}],
		  "token":{"name":"basa-cli","abilities":["contact.read"],"expires_at":null}}}`))
	})
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, stderr, code := h.run("me", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := "             Northwind (Hb2Rt) · not reported\n"; !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant the line:\n%s", stdout, want)
	}
}

// `can` is [] on a team that is not disabled, and the token lacks the write
// too. A seller-only or locked-out account looks like this on every team, so
// "log in again" alone would not help: the access comes first, then the token.
func TestContactsEditWhenNeitherTheTeamNorTheTokenAllowsIt(t *testing.T) {
	h, s := editHarness(t)
	s.abilities = `["contact.read"]`
	s.teamFields = `,"disabled":false,"can":[]`

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes", "Call Tuesday.", "--env", "local")

	if code != 4 {
		t.Errorf("exit %d, want 4", code)
	}
	want := "Your access on Acme Agency does not let you edit contacts.\n" +
		"Ask an admin of Acme Agency if you need to.\n" +
		"The token in BASA_TOKEN cannot edit contacts either. Create a token with Edit ticked on the Contacts row in Basa under settings, then API Tokens, and use that instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.patched {
		t.Error("sent a PATCH, want none")
	}
}

// The server's policy check refuses a capability the token lacks with
// reason denied.token-scope; for a write it means the same as missing_ability.
func TestContactsEditRefusedForTheTokenByTheServer(t *testing.T) {
	h, s := editHarness(t)
	s.patchStatus = http.StatusForbidden
	s.patchBody = tokenScopeBody

	_, stderr, code := h.run("contacts", "edit", anaID, "--notes", "Call Tuesday.", "--env", "local")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "The token in BASA_TOKEN cannot edit contacts.\n" +
		"Create a token with Edit ticked on the Contacts row in Basa under settings, then API Tokens, and use that instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestContactsAddRefusedForTheTokenByTheServer(t *testing.T) {
	h, s := addHarness(t)
	s.status = http.StatusForbidden
	s.body = tokenScopeBody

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

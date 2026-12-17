package cli_test

// Per-resource reads (basa-web PR 705, "R1"). A token can be granted
// contact.read, deal.read, project.read, contract.read and notification.read
// one by one; `read`, which `basa auth login` asks for, is granted as all five
// and kept on the token as a marker. These tests pin what the CLI says to a
// token narrowed below `read`, which today only a BASA_TOKEN made on the API
// Tokens screen can be.

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Basa-Futura/basa-cli/internal/config"
)

// --- search ----------------------------------------------------------------

// The server searches only the types the token can read, and leaves the rest
// out of meta.counts. The CLI asks for every type it knows, so a requested type
// with no count was not searched, and the tally must not read as if it was.
func TestSearchSaysWhichTypesTheTokenCouldNotSearch(t *testing.T) {
	body := `{"data":[
	  {"type":"project","id":"` + searchProjectID + `","team":"Xz4mP",
	   "title":"Acme Spring Launch","subtitle":"Acme Beverages","status":null}
	],"meta":{"current_page":1,"last_page":1,"per_page":25,"total":1,
	  "counts":{"project":1},"teams":["Xz4mP","Hb2Rt"]}}`
	h, _ := searchHarness(t, twoTeams, http.StatusOK, body)

	_, stderr, code := h.run("search", "acme", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	want := "local · \"acme\" · Acme Agency, Northwind\n" +
		"Deals and contracts were not searched: this token cannot view them.\n" +
		"1 hit · 1 project · all in Acme Agency\n"
	if !strings.HasPrefix(stderr, want) {
		t.Errorf("stderr:\n%s\nwant it to start:\n%s", stderr, want)
	}
}

// "Nothing matched" alone would claim the deals were searched.
func TestSearchWithNoMatchesStillSaysWhatWasNotSearched(t *testing.T) {
	body := `{"data":[],"meta":{"current_page":1,"last_page":1,"per_page":25,"total":0,
	  "counts":{"project":0,"contract":0},"teams":["Xz4mP","Hb2Rt"]}}`
	h, _ := searchHarness(t, twoTeams, http.StatusOK, body)

	_, stderr, code := h.run("search", "zzz", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	want := "local · \"zzz\" · Acme Agency, Northwind\n" +
		"Deals were not searched: this token cannot view them.\n" +
		"Nothing matched \"zzz\".\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// Only the types asked for count: --type project leaves deals out on purpose.
func TestSearchForOneTypeSaysNothingAboutTheOthers(t *testing.T) {
	body := `{"data":[],"meta":{"current_page":1,"last_page":1,"per_page":25,"total":0,
	  "counts":{"project":0},"teams":["Xz4mP","Hb2Rt"]}}`
	h, _ := searchHarness(t, twoTeams, http.StatusOK, body)

	_, stderr, _ := h.run("search", "zzz", "--env", "local", "--type", "project")

	if strings.Contains(stderr, "not searched") {
		t.Errorf("stderr:\n%s\nwant no not-searched line for types that were not asked for", stderr)
	}
}

// --- notifications ---------------------------------------------------------

// A notification about a record the token cannot read comes with message null.
// "—" means "the server did not send this" everywhere else in this CLI, which
// would read as a bug; the operator should know it was held back, and why.
func TestNotificationsListSaysAMessageWasWithheld(t *testing.T) {
	body := `{"data":[
	  {"id":"` + assignedID + `","type":"deal_assigned","message":null,"read":false,
	   "read_at":null,"created_at":"2026-12-09T09:30:00+00:00"}
	],"meta":{"current_page":1,"last_page":1,"per_page":25,"total":1}}`
	h := newHarness(t, notificationsAPI(body, nil))
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, stderr, code := h.run("notifications", "list", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if !strings.Contains(stdout, "  hidden from this token\n") {
		t.Errorf("stdout:\n%s\nwant the MESSAGE column to say it was hidden", stdout)
	}
}

func TestNotificationsShowSaysWhyAMessageWasWithheld(t *testing.T) {
	body := `{"data":{"id":"` + assignedID + `","type":"deal_assigned","message":null,
	  "read":false,"read_at":null,"created_at":"2026-12-09T09:30:00+00:00"}}`
	h := newHarness(t, notificationsAPI(body, nil))
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, stderr, code := h.run("notifications", "show", assignedID, "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	want := "Message       Hidden: it names a deal, contract or project this token cannot view.\n"
	if !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant the line:\n%s", stdout, want)
	}
}

// --- me --------------------------------------------------------------------

func meAbilities(abilities string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"id":"bR8kT","name":"Dana Reed","email":"dana@example.test",
		  "teams":[{"id":"Xz4mP","name":"Acme Agency","personal":false}],
		  "token":{"name":"basa-cli","abilities":` + abilities + `,"expires_at":null}}}`))
	}
}

// `read` is granted as the five reads and kept beside them, so /me now lists
// all six. The five say nothing `read` does not, and push the writes off the
// end of the line.
func TestMeFoldsTheReadsThatReadStandsFor(t *testing.T) {
	h := newHarness(t, meAbilities(`["read","contact.read","deal.read","project.read","contract.read","notification.read","contact.update","contact.create"]`))
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, stderr, code := h.run("me", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := "Token can    read, contact.update, contact.create\n"; !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant the line:\n%s", stdout, want)
	}
}

// Without `read`, each read is the point: it says which ones the token has.
func TestMeListsEachReadOfANarrowedToken(t *testing.T) {
	h := newHarness(t, meAbilities(`["contact.read","contact.update"]`))
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, stderr, code := h.run("me", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := "Token can    contact.read, contact.update\n"; !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant the line:\n%s", stdout, want)
	}
}

// --- filters that read another kind of record -------------------------------

// The server's words for this 403 are "This token does not allow that." and
// "Sign in again…", which name neither the read that is missing nor, for a
// token made on the API Tokens screen, a fix that works.
const tokenScopeBody = `{"message":"This token does not allow that.","hint":"Sign in again to get a token with the access this needs.","reason":"denied.token-scope"}`

func TestContactsListByProjectWithATokenThatCannotViewDeals(t *testing.T) {
	h, _ := contactsHarness(t, http.StatusForbidden, tokenScopeBody)

	_, stderr, code := h.run("contacts", "list", "--env", "local", "--project", "9f2c1111-2222-3333-4444-555566667777")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "The token in BASA_TOKEN cannot view deals, so it cannot filter contacts by project.\n" +
		"Create a token with View ticked on the Deals row in Basa under settings, then API Tokens, and use that instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestContactsListByProjectWithALoginThatCannotViewDeals(t *testing.T) {
	h, _ := contactsHarness(t, http.StatusForbidden, tokenScopeBody)
	t.Setenv(config.EnvVarToken, "")
	withStdin(t, "42|stored\n")
	if _, stderr, code := h.run("auth", "login", "--env", "local"); code != 0 {
		t.Fatalf("login exited %d:\n%s", code, stderr)
	}

	_, stderr, code := h.run("contacts", "list", "--env", "local", "--project", "9f2c1111-2222-3333-4444-555566667777")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "Your login to local cannot view deals, so it cannot filter contacts by project.\n" +
		"Log in again and tick View on the Deals row: basa auth login --env local\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// A role that may not see deals is not the token's doing: the server's words
// stand, and it is "ask someone for access".
func TestContactsListByProjectRefusedByRole(t *testing.T) {
	h, _ := contactsHarness(t, http.StatusForbidden,
		`{"message":"You do not have permission to view deals on this team.","hint":"Ask a team admin.","reason":"denied.team-permission"}`)

	_, stderr, code := h.run("contacts", "list", "--env", "local", "--project", "9f2c1111-2222-3333-4444-555566667777")

	if code != 4 {
		t.Errorf("exit %d, want 4", code)
	}
	if want := "You do not have permission to view deals on this team.\nAsk a team admin.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestDealsListByContactWithATokenThatCannotViewContacts(t *testing.T) {
	h, _ := contactDealsHarness(t, http.StatusForbidden, tokenScopeBody)

	_, stderr, code := h.run("deals", "list", "--env", "local", "--contact", contactID)

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "The token in BASA_TOKEN cannot view contacts, so it cannot filter deals by contact.\n" +
		"Create a token with View ticked on the Contacts row in Basa under settings, then API Tokens, and use that instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

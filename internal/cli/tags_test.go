package cli_test

// Tags (basa-web cb7bf3fae, API changelog 2026-12-11): GET /teams/{team}/tags
// lists the team's tags, {id, type, name}, by type then name, paged. A
// contact's tags gain the same id, and GET .../contacts?tag= takes those ids,
// comma-separated, at most 20. Both need tag.read, which `read` now grants.

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/Basa-Futura/basa-cli/internal/config"
)

const tagsBody = `{"data":[
  {"id":"k3Xq9","type":"Region","name":"LATAM"},
  {"id":"p7Lm2","type":"Tier","name":"Priority"}
],"meta":{"next_cursor":null,"has_more":false},"links":{"next":null}}`

type tagsCall struct {
	path  string
	query url.Values
}

// tagsAPI serves /me with one team (Acme Agency, id 7) and the tags listing
// with the given status and body, recording what was asked.
func tagsAPI(status int, body string, call *tagsCall) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/api/v1/me"):
			_, _ = w.Write([]byte(meWith("Acme Agency")))
		case strings.HasSuffix(r.URL.Path, "/tags"):
			call.path = r.URL.Path
			call.query = r.URL.Query()
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"no route"}`))
		}
	}
}

func tagsHarness(t *testing.T, status int, body string) (*harness, *tagsCall) {
	t.Helper()
	call := &tagsCall{}
	h := newHarness(t, tagsAPI(status, body, call))
	t.Setenv(config.EnvVarToken, "42|token")
	return h, call
}

func TestTagsListRendersATable(t *testing.T) {
	h, call := tagsHarness(t, http.StatusOK, tagsBody)

	stdout, stderr, code := h.run("tags", "list", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if call.path != "/api/v1/teams/Xz4mP/tags" {
		t.Errorf("path = %q, want the team's tags", call.path)
	}
	want := "" +
		"ID     TYPE    NAME\n" +
		"k3Xq9  Region  LATAM\n" +
		"p7Lm2  Tier    Priority\n"
	if stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
	if want := "local · Acme Agency\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestTagsListWithNoTags(t *testing.T) {
	h, _ := tagsHarness(t, http.StatusOK, `{"data":[],"meta":{"next_cursor":null,"has_more":false},"links":{"next":null}}`)

	stdout, stderr, code := h.run("tags", "list", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want nothing", stdout)
	}
	want := "local · Acme Agency\nAcme Agency has no tags. They are made in team settings in the web app.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestTagsListPassesPagingAndSaysWhatIsNext(t *testing.T) {
	h, call := tagsHarness(t, http.StatusOK, `{"data":[{"id":"k3Xq9","type":"Region","name":"LATAM"},{"id":"p7Lm2","type":"Tier","name":"Priority"}],
	  "meta":{"next_cursor":"eyJ0IjoyfQ","has_more":true},"links":{"next":"https://basa.test/api/v1/teams/Xz4mP/tags?cursor=eyJ0IjoyfQ"}}`)

	_, stderr, code := h.run("tags", "list", "--limit", "2", "--cursor", "eyJ0IjoxfQ", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if got := call.query.Get("limit") + "," + call.query.Get("cursor"); got != "2,eyJ0IjoxfQ" {
		t.Errorf("limit,cursor = %s, want 2,eyJ0IjoxfQ", got)
	}
	if call.query.Has("page") || call.query.Has("per_page") {
		t.Errorf("query %v carries the removed page paginator", call.query)
	}
	if want := "There are more. Next: --cursor eyJ0IjoyfQ.\n"; !strings.HasSuffix(stderr, want) {
		t.Errorf("stderr = %q, want it to end %q", stderr, want)
	}
}

// Reached by --cursor, an empty page is the end of the list: the team still
// has tags, so "has no tags" would be wrong.
func TestTagsListPastTheLastPage(t *testing.T) {
	h, _ := tagsHarness(t, http.StatusOK, `{"data":[],"meta":{"next_cursor":null,"has_more":false},"links":{"next":null}}`)

	_, stderr, code := h.run("tags", "list", "--cursor", "eyJ0Ijo5fQ", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := "local · Acme Agency\nNo more tags.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestTagsListJSONIsTheServersReply(t *testing.T) {
	h, _ := tagsHarness(t, http.StatusOK, tagsBody)

	stdout, stderr, code := h.run("tags", "list", "--json", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := `"id": "k3Xq9"`; !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant it to contain %s", stdout, want)
	}
}

func TestTagsListWithATokenThatCannotViewTags(t *testing.T) {
	h, _ := tagsHarness(t, http.StatusForbidden, `{"message":"This token does not allow that.","reason":"missing_ability"}`)

	_, stderr, code := h.run("tags", "list", "--env", "local")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "The token in BASA_TOKEN cannot view tags.\n" +
		"Create a token with View ticked on the Tags row in Basa under settings, then API Tokens, and use that instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// The team came from /me a moment ago, so a 404 is the route missing: a
// server from before tags.
func TestTagsListOnAServerWithoutIt(t *testing.T) {
	h, _ := tagsHarness(t, http.StatusNotFound, `{"message":"Not found."}`)

	_, stderr, code := h.run("tags", "list", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "The local environment does not offer tags yet.\n" +
		"It needs a newer Basa server; the team's tags are in team settings in the web app.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// --- contacts list --tag ---------------------------------------------------

// --tag takes ids, repeated or comma-separated; they go to the server as one
// comma-separated list, which it checks (at most 20, each one of the team's).
func TestContactsListByTag(t *testing.T) {
	h, call := contactsHarness(t, http.StatusOK, contactsBody)

	_, stderr, code := h.run("contacts", "list", "--tag", "k3Xq9,p7Lm2", "--tag", "z1", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if got := call.query.Get("tag"); got != "k3Xq9,p7Lm2,z1" {
		t.Errorf("tag = %q, want k3Xq9,p7Lm2,z1", got)
	}
	if want := "local · Acme Agency · tagged k3Xq9, p7Lm2 or z1\n"; !strings.HasPrefix(stderr, want) {
		t.Errorf("stderr = %q, want it to start %q", stderr, want)
	}
}

func TestContactsListByTagWithATokenThatCannotViewTags(t *testing.T) {
	h, _ := contactsHarness(t, http.StatusForbidden, tokenScopeBody)

	_, stderr, code := h.run("contacts", "list", "--tag", "k3Xq9", "--env", "local")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "The token in BASA_TOKEN cannot view tags, so it cannot filter contacts by tag.\n" +
		"Create a token with View ticked on the Tags row in Basa under settings, then API Tokens, and use that instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// --- tag ids on a contact --------------------------------------------------

// `show` gives each tag's id, which is what --tag takes. A server from before
// tag ids sends none, and then there is nothing in brackets.
func TestContactsShowGivesTagIDs(t *testing.T) {
	body := strings.Replace(contactBody, `"tags":[{"type":null,"name":"Repeat"}]`,
		`"tags":[{"id":"k3Xq9","type":"Region","name":"LATAM"},{"id":"q1","type":null,"name":"Repeat"}]`, 1)
	h, _ := contactsHarness(t, http.StatusOK, body)

	stdout, stderr, code := h.run("contacts", "show", anaID, "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := "Region: LATAM (k3Xq9), Repeat (q1)\n"; !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant the tags as %q", stdout, want)
	}
}

func TestContactsShowWithoutTagIDs(t *testing.T) {
	h, _ := contactsHarness(t, http.StatusOK, contactBody)

	stdout, _, _ := h.run("contacts", "show", anaID, "--env", "local")

	if want := "Repeat\n"; !strings.Contains(stdout, want) || strings.Contains(stdout, "Repeat (") {
		t.Errorf("stdout:\n%s\nwant the tag as plain %q", stdout, "Repeat")
	}
}

// --- tag.read is one of the reads `read` stands for -------------------------

func TestMeFoldsTagReadIntoRead(t *testing.T) {
	h := newHarness(t, meAbilities(`["read","contact.read","deal.read","project.read","contract.read","notification.read","tag.read","contact.update"]`))
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, stderr, code := h.run("me", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := "Token can    read, contact.update\n"; !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant the line:\n%s", stdout, want)
	}
}

package cli_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/Basa-Futura/basa-cli/internal/config"
)

// Every list reads forward with an opaque cursor: ?limit= and ?cursor= in,
// meta.next_cursor and meta.has_more out. The server refuses page and
// per_page with a 422, and a bad cursor with a 400 (cursor_invalid,
// cursor_mismatch).

// cursorAPI answers /me, and every other path with listing(query). Like the
// real server, it refuses page or per_page with a 422, so a client still
// sending them fails here rather than looping on page 1. Every listing query
// is recorded in order.
func cursorAPI(queries *[]url.Values, listing func(q url.Values) (int, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/api/v1/me") {
			_, _ = w.Write([]byte(meWith("Acme Agency")))
			return
		}
		q := r.URL.Query()
		*queries = append(*queries, q)
		if q.Has("page") || q.Has("per_page") {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"message":"The page field is prohibited.","reason":"validation_failed",
			  "errors":{"page":["The page field is prohibited."]},"request_id":"r422"}`))
			return
		}
		status, body := listing(q)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

const emptyCursorPage = `{"data":[],"meta":{"next_cursor":null,"has_more":false,"teams":["Xz4mP"]},"links":{"next":null}}`

func TestEveryListSendsLimitAndCursorAndNeverPage(t *testing.T) {
	for _, args := range [][]string{
		{"projects", "list"},
		{"contracts", "list"},
		{"deals", "list"},
		{"contacts", "list"},
		{"notifications", "list"},
		{"search", "acme"},
		{"tags", "list"},
	} {
		t.Run(args[0], func(t *testing.T) {
			var queries []url.Values
			h := newHarness(t, cursorAPI(&queries, func(url.Values) (int, string) {
				return http.StatusOK, emptyCursorPage
			}))
			t.Setenv(config.EnvVarToken, "42|token")

			_, stderr, code := h.run(append(args, "--env", "local", "--limit", "7", "--cursor", "eyJpZCI6N30")...)

			if code != 0 {
				t.Fatalf("exit %d, stderr:\n%s", code, stderr)
			}
			if len(queries) != 1 {
				t.Fatalf("made %d listing requests, want 1", len(queries))
			}
			q := queries[0]
			if q.Get("limit") != "7" || q.Get("cursor") != "eyJpZCI6N30" {
				t.Errorf("limit = %q, cursor = %q; want 7 and the cursor as typed", q.Get("limit"), q.Get("cursor"))
			}
			if q.Has("page") || q.Has("per_page") {
				t.Errorf("query %v carries the removed page paginator", q)
			}
		})
	}
}

// The first page sends neither: the server's default size, from the start.
func TestAListWithoutFlagsSendsNoPaginator(t *testing.T) {
	var queries []url.Values
	h := newHarness(t, cursorAPI(&queries, func(url.Values) (int, string) {
		return http.StatusOK, emptyCursorPage
	}))
	t.Setenv(config.EnvVarToken, "42|token")

	if _, stderr, code := h.run("projects", "list", "--env", "local"); code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if got := queries[0].Encode(); got != "" {
		t.Errorf("query = %q, want none", got)
	}
}

// --page is gone, not quietly ignored: an operator whose script still passes it
// is told so instead of seeing the first page again.
func TestThePageFlagIsGone(t *testing.T) {
	var queries []url.Values
	h := newHarness(t, cursorAPI(&queries, func(url.Values) (int, string) {
		return http.StatusOK, emptyCursorPage
	}))
	t.Setenv(config.EnvVarToken, "42|token")

	for _, args := range [][]string{{"contacts", "list"}, {"search", "acme"}, {"tags", "list"}} {
		_, stderr, code := h.run(append(args, "--env", "local", "--page", "2")...)
		if code != 1 || !strings.Contains(stderr, "unknown flag: --page") {
			t.Errorf("%s: exit %d, stderr %q; want a usage error naming --page", args[0], code, stderr)
		}
	}
	if len(queries) != 0 {
		t.Errorf("made %d requests, want none", len(queries))
	}
}

// The server's 422 for a page parameter reaches the operator as it is, with
// the request id, should anything ever send one.
func TestThe422ForAPageParameterIsRelayed(t *testing.T) {
	h := newHarness(t, failingDeals(http.StatusUnprocessableEntity,
		`{"message":"The page field is prohibited.","reason":"validation_failed",
		  "errors":{"page":["The page field is prohibited."]},"request_id":"r422"}`, ""))
	t.Setenv(config.EnvVarToken, "42|token")

	_, stderr, code := h.run("deals", "list", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if want := "The page field is prohibited.\nRequest id: r422\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestAnInvalidCursorIsTheOperatorsToFix(t *testing.T) {
	h := newHarness(t, failingDeals(http.StatusBadRequest,
		`{"message":"The cursor is not valid.","reason":"cursor_invalid","request_id":"r400"}`, ""))
	t.Setenv(config.EnvVarToken, "42|token")

	_, stderr, code := h.run("deals", "list", "--env", "local", "--cursor", "tampered")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "The cursor is not valid.\n" +
		"Copy it exactly from basa's \"Next:\" line, or run the command again without --cursor to start from the first page.\n" +
		"Request id: r400\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestACursorFromOtherFiltersSaysToKeepThem(t *testing.T) {
	h := newHarness(t, failingDeals(http.StatusBadRequest,
		`{"message":"This cursor belongs to a different listing.","reason":"cursor_mismatch","request_id":"r401"}`, ""))
	t.Setenv(config.EnvVarToken, "42|token")

	_, stderr, code := h.run("deals", "list", "--env", "local", "--stage", "outreach", "--cursor", "c2")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "This cursor belongs to a different listing.\n" +
		"Run it with the same filters as the page it came from (--limit may change), or drop --cursor to start again.\n" +
		"Request id: r401\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// --all follows next_cursor page after page until has_more is false, keeping
// the filters on every request.
func TestDealsAllFollowsTheCursorToTheEnd(t *testing.T) {
	pages := map[string]string{
		"":   dealsPage([]string{dealJSON("d1", "outreach_sent", "Outreach Sent", "P", "B", "A", "2026-06-03T10:00:00+00:00")}, "c2"),
		"c2": dealsPage([]string{dealJSON("d2", "outreach_sent", "Outreach Sent", "P", "B", "B", "2026-06-02T10:00:00+00:00")}, "c3"),
		"c3": dealsPage([]string{dealJSON("d3", "outreach_sent", "Outreach Sent", "P", "B", "C", "2026-06-01T10:00:00+00:00")}, ""),
	}
	var queries []url.Values
	h := newHarness(t, cursorAPI(&queries, func(q url.Values) (int, string) {
		body, ok := pages[q.Get("cursor")]
		if !ok {
			return http.StatusBadRequest, `{"message":"bad","reason":"cursor_invalid","request_id":"r"}`
		}
		return http.StatusOK, body
	}))
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, stderr, code := h.run("deals", "list", "--env", "local", "--stage", "outreach", "--all")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	var cursors []string
	for _, q := range queries {
		cursors = append(cursors, q.Get("cursor"))
		if q.Get("stage") != "outreach" || q.Get("limit") != "100" {
			t.Errorf("query %v lost the filter or the page size", q)
		}
	}
	if got := strings.Join(cursors, ","); got != ",c2,c3" {
		t.Errorf("cursors sent = %q, want \",c2,c3\"", got)
	}
	for _, id := range []string{"d1", "d2", "d3"} {
		if !strings.Contains(stdout, id) {
			t.Errorf("%s missing from:\n%s", id, stdout)
		}
	}
	if strings.Contains(stderr, "There are more") {
		t.Errorf("--all fetched everything, so nothing is left to mention:\n%s", stderr)
	}
}

// A server that hands back a cursor already followed would make --all loop
// forever against the rate limit. basa stops at the repeat and says so.
func TestDealsAllStopsAtARepeatedCursor(t *testing.T) {
	var queries []url.Values
	h := newHarness(t, cursorAPI(&queries, func(q url.Values) (int, string) {
		return http.StatusOK, dealsPage([]string{
			dealJSON(fmt.Sprintf("d%d", len(queries)), "outreach_sent", "Outreach Sent", "P", "B", "A", "2026-06-01T10:00:00+00:00"),
		}, "same")
	}))
	t.Setenv(config.EnvVarToken, "42|token")

	_, stderr, code := h.run("deals", "list", "--env", "local", "--all")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if len(queries) != 2 {
		t.Errorf("made %d requests, want 2: the first page, then the cursor once", len(queries))
	}
	if !strings.HasPrefix(stderr, "The server sent the same page twice while basa was fetching every deal, so basa stopped.\n") {
		t.Errorf("stderr = %q", stderr)
	}
}

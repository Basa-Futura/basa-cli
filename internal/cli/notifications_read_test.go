package cli_test

// Marking notifications read (basa-web fe0800148, API changelog 2026-12-11):
// PATCH /notifications/{id} {"read": true|false} answers the notification;
// PATCH /notifications {"read": true, "created_until": …} marks every unread
// one up to that time and answers {"data": {"updated": n}} (wrapped since the
// 2026-12-14 reshape). Both need notification.read
// and notification.update, which is a token ability only: notifications are
// on no team, so /me never lists it in a team's `can`.

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Basa-Futura/basa-cli/internal/config"
)

// The notification as the PATCH answers it: read now.
const markedReadBody = `{"data":{"id":"` + assignedID + `","type":"deal_assigned","message":"Dana assigned you to Spring Launch.",
  "read":true,"read_at":"2026-12-11T15:00:00+00:00","created_at":"2026-12-11T14:00:00+00:00"}}`

const markedUnreadBody = `{"data":{"id":"` + assignedID + `","type":"deal_assigned","message":"Dana assigned you to Spring Launch.",
  "read":false,"read_at":null,"created_at":"2026-12-11T14:00:00+00:00"}}`

// readStateServer fakes the feed and both PATCHes, and records what it got.
type readStateServer struct {
	feed        string // what GET /notifications answers
	patchStatus int
	patchBody   string

	requests []string // "METHOD path?query", in order
	sent     string   // the PATCH body
}

func (s *readStateServer) handler(w http.ResponseWriter, r *http.Request) {
	line := r.Method + " " + r.URL.Path
	if r.URL.RawQuery != "" {
		line += "?" + r.URL.RawQuery
	}
	s.requests = append(s.requests, line)
	w.Header().Set("Content-Type", "application/json")

	switch {
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/api/v1/notifications"):
		_, _ = w.Write([]byte(s.feed))
	case r.Method == http.MethodPatch && strings.Contains(r.URL.Path, "/api/v1/notifications"):
		raw, _ := io.ReadAll(r.Body)
		s.sent = string(raw)
		w.WriteHeader(s.patchStatus)
		_, _ = w.Write([]byte(s.patchBody))
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"no route"}`))
	}
}

func (s *readStateServer) patched() bool {
	for _, r := range s.requests {
		if strings.HasPrefix(r, http.MethodPatch+" ") {
			return true
		}
	}
	return false
}

func readStateHarness(t *testing.T, s *readStateServer) *harness {
	t.Helper()
	h := newHarness(t, s.handler)
	t.Setenv(config.EnvVarToken, "42|token")
	return h
}

// --- one notification ------------------------------------------------------

func TestNotificationsReadMarksOneRead(t *testing.T) {
	s := &readStateServer{patchStatus: http.StatusOK, patchBody: markedReadBody}
	h := readStateHarness(t, s)

	stdout, stderr, code := h.run("notifications", "read", assignedID, "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := []string{"PATCH /api/v1/notifications/" + assignedID}; strings.Join(s.requests, ",") != strings.Join(want, ",") {
		t.Errorf("requests = %v, want %v", s.requests, want)
	}
	if want := `{"read":true}`; s.sent != want {
		t.Errorf("body = %s, want %s", s.sent, want)
	}
	if want := "Marked read.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	for _, want := range []string{"Notification  " + assignedID + "\n", "Read          yes\n", "Read at       2026-12-11\n"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout:\n%s\nwant the line %q", stdout, want)
		}
	}
}

func TestNotificationsUnreadMarksOneUnread(t *testing.T) {
	s := &readStateServer{patchStatus: http.StatusOK, patchBody: markedUnreadBody}
	h := readStateHarness(t, s)

	stdout, stderr, code := h.run("notifications", "unread", assignedID, "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := `{"read":false}`; s.sent != want {
		t.Errorf("body = %s, want %s", s.sent, want)
	}
	if want := "Marked unread.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if want := "Read at       not read yet\n"; !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant the line %q", stdout, want)
	}
}

func TestNotificationsReadJSONIsTheServersReply(t *testing.T) {
	s := &readStateServer{patchStatus: http.StatusOK, patchBody: markedReadBody}
	h := readStateHarness(t, s)

	stdout, stderr, code := h.run("notifications", "read", assignedID, "--json", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := `"read_at": "2026-12-11T15:00:00+00:00"`; !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant it to contain %s", stdout, want)
	}
}

func TestNotificationsReadOfOneThatIsNotYours(t *testing.T) {
	s := &readStateServer{patchStatus: http.StatusNotFound, patchBody: `{"message":"Not found."}`}
	h := readStateHarness(t, s)

	_, stderr, code := h.run("notifications", "read", assignedID, "--env", "local")

	if code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
	want := "You have no notification " + assignedID + ".\n" +
		"basa notifications list --read all shows their ids.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestNotificationsReadWithATokenThatWasNotGivenEdit(t *testing.T) {
	s := &readStateServer{patchStatus: http.StatusForbidden,
		patchBody: `{"message":"This token does not allow that.","hint":"Create a token with notification.update.","reason":"missing_ability"}`}
	h := readStateHarness(t, s)

	_, stderr, code := h.run("notifications", "unread", assignedID, "--env", "local")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "The token in BASA_TOKEN cannot mark notifications read or unread.\n" +
		"Create a token with Edit ticked on the Notifications row in Basa under settings, then API Tokens, and use that instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestNotificationsReadOnAServerWithoutIt(t *testing.T) {
	s := &readStateServer{patchStatus: http.StatusMethodNotAllowed, patchBody: `{"message":"The PATCH method is not supported for route."}`}
	h := readStateHarness(t, s)

	_, stderr, code := h.run("notifications", "read", assignedID, "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "The local environment does not offer marking notifications read yet.\n" +
		"It needs a newer Basa server; the web can mark them read.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestNotificationsReadWithoutAnID(t *testing.T) {
	s := &readStateServer{}
	h := readStateHarness(t, s)

	_, stderr, code := h.run("notifications", "read", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "Which notification?\nPass its id: basa notifications read <id>, or --all for every unread one.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if len(s.requests) != 0 {
		t.Errorf("requests = %v, want none", s.requests)
	}
}

func TestNotificationsReadWithAnIDAndAll(t *testing.T) {
	s := &readStateServer{}
	h := readStateHarness(t, s)

	_, stderr, code := h.run("notifications", "read", assignedID, "--all", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if want := "Pass an id or --all, not both.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if len(s.requests) != 0 {
		t.Errorf("requests = %v, want none", s.requests)
	}
}

func TestNotificationsReadUntilWithoutAll(t *testing.T) {
	s := &readStateServer{}
	h := readStateHarness(t, s)

	_, stderr, code := h.run("notifications", "read", assignedID, "--until", "2026-12-11T14:00:00Z", "--env", "local")

	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if want := "--until goes with --all.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// --- all of them -----------------------------------------------------------

// The newest unread one, as GET /notifications answers limit=1, newest first.
const newestUnreadFeed = `{"data":[{"id":"` + assignedID + `","type":"deal_assigned","message":"Dana assigned you to Spring Launch.",
  "read":false,"read_at":null,"created_at":"2026-12-11T14:00:00+00:00"}],
  "meta":{"next_cursor":"c2","has_more":true},"links":{"next":null}}`

// basa looks up the newest unread notification and marks up to it, so one
// that arrives while the command runs stays unread, as the API asks.
func TestNotificationsReadAllMarksUpToTheNewestUnread(t *testing.T) {
	s := &readStateServer{feed: newestUnreadFeed, patchStatus: http.StatusOK, patchBody: `{"data":{"updated":3}}`}
	h := readStateHarness(t, s)

	stdout, stderr, code := h.run("notifications", "read", "--all", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	want := []string{
		"GET /api/v1/notifications?limit=1&sort_order=desc",
		"PATCH /api/v1/notifications",
	}
	if strings.Join(s.requests, ",") != strings.Join(want, ",") {
		t.Errorf("requests = %v, want %v", s.requests, want)
	}
	if want := `{"read":true,"created_until":"2026-12-11T14:00:00+00:00"}`; s.sent != want {
		t.Errorf("body = %s, want %s", s.sent, want)
	}
	if want := "Marked 3 notifications read.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want nothing", stdout)
	}
}

func TestNotificationsReadAllSaysOneInTheSingular(t *testing.T) {
	s := &readStateServer{feed: newestUnreadFeed, patchStatus: http.StatusOK, patchBody: `{"data":{"updated":1}}`}
	h := readStateHarness(t, s)

	_, stderr, _ := h.run("notifications", "read", "--all", "--env", "local")

	if want := "Marked 1 notification read.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestNotificationsReadAllWithNothingUnread(t *testing.T) {
	s := &readStateServer{feed: `{"data":[],"meta":{"next_cursor":null,"has_more":false},"links":{"next":null}}`}
	h := readStateHarness(t, s)

	_, stderr, code := h.run("notifications", "read", "--all", "--env", "local")

	if code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	if want := "Nothing unread.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if s.patched() {
		t.Error("sent a PATCH, want none")
	}
}

// A script that listed the feed earlier names the newest it saw.
func TestNotificationsReadAllUntilATime(t *testing.T) {
	s := &readStateServer{patchStatus: http.StatusOK, patchBody: `{"data":{"updated":2}}`}
	h := readStateHarness(t, s)

	_, stderr, code := h.run("notifications", "read", "--all", "--until", "2026-12-10T09:30:00Z", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := []string{"PATCH /api/v1/notifications"}; strings.Join(s.requests, ",") != strings.Join(want, ",") {
		t.Errorf("requests = %v, want %v", s.requests, want)
	}
	if want := `{"read":true,"created_until":"2026-12-10T09:30:00Z"}`; s.sent != want {
		t.Errorf("body = %s, want %s", s.sent, want)
	}
}

func TestNotificationsReadAllJSONIsTheServersReply(t *testing.T) {
	s := &readStateServer{feed: newestUnreadFeed, patchStatus: http.StatusOK, patchBody: `{"data":{"updated":3}}`}
	h := readStateHarness(t, s)

	stdout, stderr, code := h.run("notifications", "read", "--all", "--json", "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := "{\n  \"data\": {\n    \"updated\": 3\n  }\n}\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func TestNotificationsReadAllWithATokenThatWasNotGivenEdit(t *testing.T) {
	s := &readStateServer{feed: newestUnreadFeed, patchStatus: http.StatusForbidden,
		patchBody: `{"message":"This token does not allow that.","reason":"missing_ability"}`}
	h := readStateHarness(t, s)

	_, stderr, code := h.run("notifications", "read", "--all", "--env", "local")

	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	want := "The token in BASA_TOKEN cannot mark notifications read or unread.\n" +
		"Create a token with Edit ticked on the Notifications row in Basa under settings, then API Tokens, and use that instead.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

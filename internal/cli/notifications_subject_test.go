package cli_test

// A notification's subject (basa-web a3d045df9): {type, id, team} naming the
// deal, contract or project it is about, sent only when the caller can open
// that record; absent otherwise, never null.

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Basa-Futura/basa-cli/internal/config"
)

func notificationWith(subject string) string {
	return `{"data":{"id":"` + assignedID + `","type":"contract_buyer_ready_for_signature",
  "message":"Contract ready for signature: Spring Launch","read":false,"read_at":null,
  "created_at":"2026-11-17T19:01:26+00:00"` + subject + `}}`
}

func TestNotificationsShowSaysWhatItIsAbout(t *testing.T) {
	for _, tc := range []struct {
		kind, command string
	}{
		{"deal", "deals"},
		{"contract", "contracts"},
		{"project", "projects"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			call := &notificationsCall{}
			h := newHarness(t, notificationsAPI(notificationWith(`,"subject":{"type":"`+tc.kind+`","id":"zFwcw","team":"Hb2Rt"}`), call))
			t.Setenv(config.EnvVarToken, "42|token")

			stdout, stderr, code := h.run("notifications", "show", assignedID, "--env", "local")

			if code != 0 {
				t.Fatalf("exit %d, stderr:\n%s", code, stderr)
			}
			want := "About         " + tc.kind + " zFwcw: basa " + tc.command + " show zFwcw --env local --team Hb2Rt\n"
			if !strings.Contains(stdout, want) {
				t.Errorf("stdout:\n%s\nwant the line %q", stdout, want)
			}
		})
	}
}

// Absent: no subject, or one the caller cannot open. Nothing to point at.
func TestNotificationsShowWithoutASubject(t *testing.T) {
	call := &notificationsCall{}
	h := newHarness(t, notificationsAPI(notificationWith(""), call))
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, _, _ := h.run("notifications", "show", assignedID, "--env", "local")

	if want := "About         —\n"; !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant the line %q", stdout, want)
	}
}

// A kind this version of basa has no command for is still named.
func TestNotificationsShowWithASubjectOfANewKind(t *testing.T) {
	call := &notificationsCall{}
	h := newHarness(t, notificationsAPI(notificationWith(`,"subject":{"type":"invoice","id":"q9","team":"Hb2Rt"}`), call))
	t.Setenv(config.EnvVarToken, "42|token")

	stdout, _, _ := h.run("notifications", "show", assignedID, "--env", "local")

	if want := "About         invoice q9 on team Hb2Rt\n"; !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant the line %q", stdout, want)
	}
}

// read and unread print the same record as show.
func TestNotificationsReadSaysWhatItIsAbout(t *testing.T) {
	s := &readStateServer{patchStatus: http.StatusOK,
		patchBody: notificationWith(`,"subject":{"type":"deal","id":"K3mQz","team":"Xz4mP"}`)}
	h := readStateHarness(t, s)

	stdout, stderr, code := h.run("notifications", "read", assignedID, "--env", "local")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := "About         deal K3mQz: basa deals show K3mQz --env local --team Xz4mP\n"; !strings.Contains(stdout, want) {
		t.Errorf("stdout:\n%s\nwant the line %q", stdout, want)
	}
}

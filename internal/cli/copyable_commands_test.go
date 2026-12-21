package cli_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Basa-Futura/basa-cli/internal/config"
)

// Every command basa prints for the operator to copy has to run as printed.
// Environment names are whatever `auth login --env` was given, so one with a
// space or an apostrophe is quoted for the shell; a plain one (every other
// test's "local") is left bare.

// renameEnv gives the harness's environment another name, for a test of how
// basa prints it.
func renameEnv(t *testing.T, name string) {
	t.Helper()
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "basa", "config.json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	quoted, _ := json.Marshal(name)
	body = []byte(strings.Replace(string(body), `"local"`, string(quoted), 1))
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

// awkwardEnvs are names `auth login` accepts, with how a shell needs them.
var awkwardEnvs = []struct{ name, quoted string }{
	{"qa west", `'qa west'`},
	{"bob's", `'bob'\''s'`},
	// A tab would be laid out as spaces by the table, and a newline would
	// break the line, so a control character is written as its escape in
	// bash and zsh's $'…' quoting, which leaves no raw one to mangle.
	{"qa\twest", `$'qa\twest'`},
	{"it's\nnew", `$'it\'s\nnew'`},
	{"=ls", `'=ls'`},
	{"a\u202eb", `$'a\xe2\x80\xaeb'`},
}

func TestAboutQuotesTheEnvironment(t *testing.T) {
	for _, env := range awkwardEnvs {
		t.Run(env.name, func(t *testing.T) {
			h := newHarness(t, notificationsAPI(notificationWith(`,"subject":{"type":"deal","id":"K3mQz","team":"Xz4mP"}`), nil))
			renameEnv(t, env.name)
			t.Setenv(config.EnvVarToken, "42|token")

			stdout, stderr, code := h.run("notifications", "show", assignedID, "--env", env.name)

			if code != 0 {
				t.Fatalf("exit %d, stderr:\n%s", code, stderr)
			}
			if want := "About         deal K3mQz: basa deals show K3mQz --env " + env.quoted + " --team Xz4mP\n"; !strings.Contains(stdout, want) {
				t.Errorf("stdout:\n%s\nwant the line %q", stdout, want)
			}
		})
	}
}

func TestSearchHintQuotesTheEnvironment(t *testing.T) {
	body := `{"data":[{"type":"contract","id":"Xq7Lp","team":"Xz4mP","title":"NDA","subtitle":null,"status":null}],
	  "meta":{"next_cursor":null,"has_more":false,
	  "counts":{"project":0,"deal":0,"contract":1},"teams":["Xz4mP"]}}`
	h, _ := searchHarness(t, []string{"Acme Agency"}, http.StatusOK, body)
	renameEnv(t, "qa west")

	_, stderr, code := h.run("search", "nda", "--env", "qa west")

	if code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
	if want := "Show one: basa contracts show Xq7Lp --env 'qa west'\n"; !strings.HasSuffix(stderr, want) {
		t.Errorf("stderr:\n%s\nwant it to end with %q", stderr, want)
	}
}

func TestUnreachableHintQuotesTheEnvironment(t *testing.T) {
	h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
	renameEnv(t, "qa west")
	h.server.Close()
	t.Setenv(config.EnvVarToken, "42|token")

	_, stderr, code := h.run("me", "--env", "qa west")

	if code == 0 {
		t.Fatalf("exit 0, want a failure")
	}
	if want := "basa auth status --env 'qa west'\n"; !strings.HasSuffix(stderr, want) {
		t.Errorf("stderr = %q, want it to end with %q", stderr, want)
	}
}

func TestLoginHintsQuoteTheEnvironment(t *testing.T) {
	t.Run("token rejected", func(t *testing.T) {
		h := newHarness(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Unauthenticated.","reason":"unauthenticated"}`))
		})
		renameEnv(t, "qa west")
		t.Setenv(config.EnvVarToken, "42|token")

		_, stderr, code := h.run("me", "--env", "qa west")

		if code != 3 {
			t.Errorf("exit %d, want 3", code)
		}
		if want := "Run: basa auth login --env 'qa west'\n"; !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want the line %q", stderr, want)
		}
	})

	t.Run("not logged in", func(t *testing.T) {
		h := newHarness(t, func(http.ResponseWriter, *http.Request) {})
		renameEnv(t, "qa west")

		_, stderr, code := h.run("me", "--env", "qa west")

		if code != 3 {
			t.Errorf("exit %d, want 3", code)
		}
		if want := "Run: basa auth login --env 'qa west'\n"; !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want the line %q", stderr, want)
		}
	})

	t.Run("a new environment needs its URL", func(t *testing.T) {
		h := newHarness(t, func(http.ResponseWriter, *http.Request) {})

		_, stderr, code := h.run("auth", "login", "--env", "qa east")

		if code != 1 {
			t.Errorf("exit %d, want 1", code)
		}
		if want := "Run: basa auth login --env 'qa east' --url https://<host>\n"; !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want the line %q", stderr, want)
		}
	})

	t.Run("log in again to tick a box", func(t *testing.T) {
		h, s := editHarness(t)
		renameEnv(t, "qa west")
		s.abilities = `["read"]`
		t.Setenv(config.EnvVarToken, "")
		withStdin(t, "42|stored\n")
		if _, stderr, code := h.run("auth", "login", "--env", "qa west"); code != 0 {
			t.Fatalf("login exited %d:\n%s", code, stderr)
		}

		_, stderr, code := h.run("contacts", "edit", anaID, "--notes", "x", "--env", "qa west")

		if code != 3 {
			t.Errorf("exit %d, want 3", code)
		}
		if want := "Log in again and tick Edit on the Contacts row: basa auth login --env 'qa west'\n"; !strings.HasSuffix(stderr, want) {
			t.Errorf("stderr = %q, want it to end with %q", stderr, want)
		}
	})
}

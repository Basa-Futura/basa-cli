# Copilot instructions for basa-cli

**Trust these instructions.** Every command below was run and timed against this repo on
2026-12-17, at commit da7c1c8 (macOS, Go 1.26.6). Search the codebase only when something here is
missing or turns out to be wrong.

## What this is

`basa` is the command-line client for Basa Futura's public API, `/api/v1`. Basa Futura is a B2B
SaaS app for influencer and creator outreach: projects → roles → deals → contracts. Buyers are
brand teams. The API, the web app and the API's reference and changelog live in the separate
`basa-web` repo (Laravel). The two meet at HTTP and nowhere else: this module imports nothing from
the application.

- **Stack:** Go 1.26.6 (`go.mod`, and `.tool-versions` for asdf/mise), cobra for the command tree.
  Four direct dependencies: `spf13/cobra`, `zalando/go-keyring`, `golang.org/x/term` and
  `basecamp/cli`. No test framework: the standard `testing` package and `net/http/httptest`.
- **Size:** 95 tracked files. 69 are Go: 38 source files (about 7,600 lines) and 31 test files
  (about 370 tests). `CLAUDE.md` bootstraps another agent from a private config repo and can be
  ignored.
- **What it must never become:** an admin tool. It has no database access, no arbitrary code, and
  no reach into other teams' data. Everything it can reach, the operator could already reach by
  logging into Basa in a browser. The repo is public and proprietary (source-visible, all rights
  reserved).

## Build, test, lint

Linux and macOS both work. CI runs on `ubuntu-latest`. The repo has no `copilot-setup-steps.yml`
because it needs none: Go is the only toolchain, and the `go` directive fetches 1.26.6 itself
when the installed Go is older (the default `GOTOOLCHAIN=auto`).

| Command | What it does | Measured |
| --- | --- | --- |
| `make check` | `fmt-check` + `vet` + `test`. The gate to run before every commit, and the default goal. | 8 s warm. 24 s with empty module and build caches. |
| `make test` | `go test ./... -count=1` | 3.8 s |
| `make test-race` | The same tests under `-race` | 7.5 s |
| `make security` | gosec, pinned at v2.29.0 via `go run` | 3 s warm. **70 s cold:** the first run downloads 47 modules. |
| `make build` | `./basa` for this machine, with the version stamped in by ldflags | 0.7 s |
| `make build-all` | darwin and linux, arm64 and amd64, into `dist/` plus `checksums.txt` | 6.1 s |
| `make fmt` | `gofmt -w .` | — |
| `make clean` | Removes `dist/` and `./basa` | — |

Things that trip people up:

- **`make security` is not part of `make check`** (on purpose: it's slow cold). CI runs it as a
  separate step, so run it too before pushing. A finding is suppressed only with a
  `// #nosec Gxxx -- <why it is safe>` comment on the line above, as the six already in the code
  are.
- **A new or removed dependency fails `internal/licenses`.** `TestEveryDependencyHasANotice` pins
  the embedded notices against `go.mod` in both directions. Add the module's licence text as a
  file in `internal/licenses/`, named like the others (`spf13-cobra.txt`), and update
  `THIRD-PARTY-NOTICES.md`.
- Never commit `dist/` or `./basa`.

## CI (`.github/workflows/test.yml`, every push and every PR)

There is one job on `ubuntu-latest`: `make check`, `make test-race`, `make security`, then
`make build-all`. Each step calls a Makefile target rather than restating one, so CI and a laptop
can't disagree about what passing means. A push to a branch with an open PR runs it twice (push and
pull_request); that's expected.

**Releases** (`.github/workflows/release.yml`) run only when a `v*` tag is pushed. The workflow
runs `make check` and `make build-all`, then publishes the binaries, `checksums.txt` and the
third-party notices. Release notes are generated from PR titles, so use conventional titles
(`feat:`, `fix:`, `docs:`, `chore:`). Releases are **immutable**: never create one in the GitHub UI.
Its form creates the tag first, and the workflow's own publish then fails, burning the version
number (that is how v0.1.2 was lost). The asset names must stay in step with `scripts/install.sh`,
which is piped to `bash` and is the highest-risk file in the repo. Dependabot proposes weekly Go
minor and patch bumps, one grouped PR. Majors are planned work.

## Layout

```
cmd/basa/           entry point
internal/cli/       the command tree; the one place an error becomes a message and an exit code.
                    Also the end-to-end tests (*_test.go, package cli_test)
internal/commands/  one file per resource: flags, prompts and formatting only
internal/client/    HTTP client for /api/v1, one file per resource; errors.go maps status codes and
                    reason codes onto the exit-code contract
internal/config/    environments and credential storage (keyring, or a 0600 file)
internal/output/    table and JSON rendering; owns the stdout/stderr split
internal/fail/      the error type, exit codes and sentinel causes
internal/licenses/  embedded third-party notices, checked against go.mod
internal/update/    `basa update` and the once-a-day release check
scripts/install.sh  the installer
docs/INSTALL.md     install, upgrade, and why the repo is public
```

**Commands never build HTTP requests, and the client never formats output.** Keep that split.

## Rules reviewers enforce

**The API contract**
- `basa-web`'s public changelog (`openapi/site/guides/10-changelog.md`, published at
  docs.basafutura.com) is what the CLI tracks. Additive server changes ship without notice: new
  fields, new endpoints and new values in open sets (status slugs, notification types, `reason`
  codes). The CLI must survive them. **Decode leniently:** an optional field is a pointer, and an
  unknown slug or kind is shown rather than refused. Never make decoding stricter.
- **Abilities are per resource**: `contact.read`, `contact.update`, `notification.update`,
  `tag.read` and so on. `readAbilities` in `internal/commands/abilities.go` is what the coarse
  `read` stands for, and it must match basa-web's `config('api.read_abilities')`. `GET /me` gives
  each team a `can` list, which decides per team. The token's own abilities are in
  `token.abilities`.
- **Ids are opaque strings**, team ids included: escape them into paths, and never parse or
  compare them as numbers. `--team` matches a name, or an id exactly.
- **Lists page by cursor.** Send `limit` and `cursor`, never `page` or `per_page` (the server
  answers those with a 422). A response carries `meta.next_cursor` and `meta.has_more`, and no
  total. Every list takes `--cursor` and ends with a "Next: --cursor …" line when there is more.
  `deals list --all` walks every page and stops on a cursor it has already followed
  (`internal/client/deals.go`), rather than spend the rate limit on a loop. Any new walk does
  the same.
- **Every refusal names its fix.** Every failure is one envelope:
  `{message, reason, hint?, errors?, request_id}`. `internal/client/errors.go` parses it once and
  maps it onto `fail` sentinels; the reason and request id ride on the `fail.Error`, and the error
  path prints "Request id: …" on stderr (and puts both in the `--json` error). The reason codes
  are constants in `internal/fail` (`Reason…`), spelled in snake_case:
  - Every 403 leaves the client as exit 4, with the server's message and hint, or a hint chosen
    by reason (`forbiddenHint`).
  - 403 `missing_ability` and `token_scope` → the token. A command that knows the consent grid's
    box and row rewraps it through `tokenCannot` ("tick Edit on the Contacts row"), which makes it
    exit 3, because the fix is a new token, not an administrator. A command that doesn't rewrap
    it leaves it at 4.
  - 403 `team_permission` and `explicit_override` → the role; `team_disabled` → the team;
    `team_membership` → a team the caller isn't in (pick another with `--team`);
    `api_access_disabled` → an administrator must enable API access. All exit 4.
  - 405 → the server predates the request: "does not offer … yet".
  - 400 `cursor_invalid` and `cursor_mismatch` → the operator's `--cursor`, with a hint. Any other
    400, and a 415, mean basa built the request wrong: "a bug in basa".
  - 412 → `ErrStaleVersion`. 428 (`if_match_required`) → "a bug in basa", since basa should have
    sent `If-Match`. 422 → the server's own message, every field's message when there are
    several.
  A command words these for what it was doing, and keeps the server's reason and request id. A
  new `reason` gets a constant, a mapping and a test.
- **Writes that depend on a read send its ETag in `If-Match`.** Show a 412 as "someone changed
  this; nothing was saved", never retry it silently.
- **Exit codes are a contract** (README, "Exit codes"): 0 ok, 1 usage, 2 not found, 3 not logged in
  or token refused, 4 not allowed. Scripts depend on them, and on flag names and `--json`, so
  renaming or removing a flag, changing an exit code or reshaping `--json` is breaking. It needs to
  be raised with the maintainer before it's merged.

**Output**
- Only the table or the JSON goes to stdout. Every message, warning and error goes to stderr. In
  `--json` mode an error is JSON on stdout, so a pipeline can still parse it.
- `--json` is the server's payload, passed through: each record is the server's bytes, so a field
  this version doesn't know still reaches the caller. The table is worded for people and may change.
  Where the server's answer isn't the useful one, basa builds the envelope itself, on purpose and
  documented in the README; don't flag these, and hold a new one to the same rule:
  - `deals list --all`: every page's items in one envelope, as a single last page.
  - `contacts delete`: the contact as read just before the DELETE, which answers with no body.
  - `notifications read --all` with nothing unread: `{"data":{"updated":0}}`, sending no request.
  - `contacts tags` with nothing to change: the contact as `contacts show --json` gives it.
- **basa never retries on its own**, a 429 included: it says how long to wait and exits.

**Tokens and pairing**
- `basa auth login` prints a link to an approval page, where the operator ticks abilities; Basa
  shows the token once, and it's pasted at a prompt that doesn't echo. A token is **never** a
  command-line argument, because that would leave it in shell history. Scripts use `BASA_TOKEN`.
- Stored in the OS keyring, or a `0600` file at `~/.config/basa/credentials.json` where there is
  none (`BASA_NO_KEYRING`).
- **Never log, print or echo a token**, not in errors, debug output or tests. The update check
  sends nothing but a request for the release page; the token never goes to GitHub.

**Tests**
- Behaviour is tested end to end in `internal/cli`. `h.run(...)` drives the real command tree
  against an `httptest` server that serves the API's documented payloads. Assert the literal
  stdout, stderr and exit code.
- **A regression test must fail without the fix.** Ask whether it would still pass if the code
  returned an empty or default value; if so, it isn't a test. A new command needs tests for its
  success path, `--json`, and each refusal it words.

**Comments**
- **Comment the decision, not the mechanism.** House comments record *why*, often with the web PR
  or incident behind it. Match the density of the surrounding code, and don't strip such comments
  as noise.

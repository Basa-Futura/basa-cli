package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Basa-Futura/basa-cli/internal/client"
	"github.com/Basa-Futura/basa-cli/internal/fail"
)

// The ability a token needs to edit a contact, as the server names it. Web PR
// 691 replaced the coarse `update` (PR 687) with per-resource abilities and
// refuses `update` for every write, so a token holding only that is read-only.
const contactUpdateAbility = "contact.update"

func newContactsEditCmd(deps *Deps) *cobra.Command {
	var name, email, notes, notesFile string

	cmd := &cobra.Command{
		Use:   "edit <id>",
		Short: "Change your team's name, email or notes for a contact",
		Long: `Change your team's name, email or notes for a contact.

Only what you pass changes; everything else stays as it is. The change is
your team's alone, as in the web's Talent Network: another team's view of the
same person is never touched.

An empty value clears that field. For --name and --email, clearing your
team's value means the person's own account name or email shows again.

Notes can run to several lines: --notes-file reads them from a file, or from
standard input when given "-".

basa reads the contact just before saving and sends the version it read, so
an edit never silently overwrites one someone else made in the meantime. If
that happens, nothing is saved and basa says so; run the edit again.

Editing needs a login with Edit ticked on the Contacts row of the consent
page, and your role on the team has to allow it. basa says which one is
missing.`,
		Example: `  basa contacts edit 9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a10 --notes "Prefers email." --env staging
  basa contacts edit 9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a10 --name "Ana Souza" --email ana@example.com
  basa contacts edit 9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a10 --email ""
  basa contacts edit 9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a10 --notes-file notes.txt`,
		// At most one, so a bare `contacts edit` keeps its own question.
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return fail.UsageHint("Which contact?", `Pass its id: basa contacts edit <id> --notes "…" --env <name>`)
			}

			fields, err := contactEditFields(cmd, name, email, notes, notesFile)
			if err != nil {
				return err
			}

			return runContactsEdit(cmd.Context(), deps, args[0], fields)
		},
	}

	cmd.Flags().StringVar(&name, "name", "", `Your team's name for them ("" shows their own again)`)
	cmd.Flags().StringVar(&email, "email", "", `Your team's email for them ("" shows their own again)`)
	cmd.Flags().StringVar(&notes, "notes", "", `Your team's notes, replacing what is there ("" clears them)`)
	cmd.Flags().StringVar(&notesFile, "notes-file", "", `Read the notes from this file, or "-" for standard input`)

	return cmd
}

// contactEditFields turns the flags into the edit's body. Whether a flag was
// typed decides whether its field is sent, not whether it is empty: an empty
// value is how a field is cleared.
func contactEditFields(cmd *cobra.Command, name, email, notes, notesFile string) (client.ContactUpdate, error) {
	flags := cmd.Flags()

	if flags.Changed("notes") && flags.Changed("notes-file") {
		return nil, fail.Usage("Pass --notes or --notes-file, not both.")
	}

	fields := client.ContactUpdate{}
	for _, f := range []struct {
		flag, field, value string
	}{
		{"name", "name", name},
		{"email", "email", email},
		{"notes", "notes", notes},
	} {
		if flags.Changed(f.flag) {
			fields[f.field] = nullIfEmpty(f.value)
		}
	}

	if flags.Changed("notes-file") {
		text, err := readNotesFile(notesFile)
		if err != nil {
			return nil, err
		}
		fields["notes"] = &text
	}

	if len(fields) == 0 {
		return nil, fail.UsageHint("Nothing to change.", "Pass at least one of --name, --email, --notes or --notes-file.")
	}

	return fields, nil
}

// nullIfEmpty is how a typed-but-empty flag clears its field: the server takes
// null as "remove this team's value". Sending "" would mean the same after the
// server's empty-string conversion, but null says it without relying on that.
func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// readNotesFile reads notes from a path, or standard input for "-". The line
// breaks an editor or echo leaves at the end are dropped; the ones inside are
// the note's own.
//
// An empty file is refused rather than taken as "clear the notes": nothing
// piped in, or the wrong path to a new file, is far more likely than a wish
// to delete, and --notes "" already says that plainly.
func readNotesFile(path string) (string, error) {
	var (
		raw []byte
		err error
	)
	if path == "-" {
		raw, err = io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
	} else {
		// #nosec G304 -- the operator names a file of their own to read, as
		// with any command-line tool; it crosses no privilege boundary.
		raw, err = os.ReadFile(path)
	}
	if err != nil {
		return "", fail.Wrap(fail.CodeUsage, fmt.Sprintf("Could not read the notes file: %v", err), err)
	}

	text := strings.TrimRight(string(raw), "\r\n")
	if strings.TrimSpace(text) == "" {
		return "", fail.UsageHint("The notes file is empty, so nothing was changed.", `To clear the notes, pass --notes "".`)
	}

	return text, nil
}

// runContactsEdit reads the contact's version, then sends the edit with it.
//
// The order of the refusals is deliberate. A server without writes is named
// before a read-only login, because on such a server logging in again grants
// read alone: telling the operator to do it would send them round in a loop.
func runContactsEdit(ctx context.Context, deps *Deps, id string, fields client.ContactUpdate) error {
	c, env, err := clientFor(deps)
	if err != nil {
		return err
	}

	// /me answers both questions edit needs before writing: which team, and
	// whether this request may edit there.
	me, err := c.Me(ctx)
	if err != nil {
		return err
	}
	team, err := teamFrom(me, deps)
	if err != nil {
		return err
	}

	// A server that sends the team's `can` (web PR 708) has editing, so its
	// answer comes first and saves the read. It is the team's answer, not the
	// token's: a token reaches every team, and the role on each decides.
	allowed, known := teamAllows(team, contactUpdateAbility)
	if known && !allowed {
		return teamRefusal(env, envWasNamed(deps), me, team, contactUpdateAbility, "edit contacts", "Edit", "Contacts")
	}

	version, err := c.ContactVersion(ctx, team.ID, id)
	if err != nil {
		return err
	}
	if version == "" {
		return fail.UsageHint(
			fmt.Sprintf("The %s environment does not offer editing contacts yet.", env),
			"It needs a newer Basa server; the web's Talent Network can edit the contact.",
		)
	}

	// Without `can`, the token is all there is to go on. Checked after the
	// version, so a server without editing says so rather than "log in".
	if !known && !slices.Contains(me.Token.Abilities, contactUpdateAbility) {
		return tokenCannot(env, envWasNamed(deps), "edit contacts", "Edit", "Contacts")
	}

	if deps.Out.JSON {
		raw, err := c.UpdateContactRaw(ctx, team.ID, id, version, fields)
		if err != nil {
			return editError(err, env, envWasNamed(deps), id, scopeFlags(deps, env, team))
		}
		deps.Out.Notice("Saved.")
		return deps.Out.Data(raw, nil)
	}

	ct, err := c.UpdateContact(ctx, team.ID, id, version, fields)
	if err != nil {
		return editError(err, env, envWasNamed(deps), id, scopeFlags(deps, env, team))
	}

	deps.Out.Notice("Saved.")
	return deps.Out.Data(nil, func(io.Writer) error {
		return deps.Out.Record(contactRecord(env, team, ct))
	})
}

// editError words a 412 for someone at a terminal. The server's copy speaks of
// ETags and If-Match, which is right for an API client and meaningless here.
// The server answers 200 when the edit is already in place, so a 412 can only
// be someone else's change landing between basa's read and its write.
//
// A 403 for the token (missing_ability from the route, token_scope
// from the policy) gets the same words as the check before the write: one
// can still arrive when the server sends no `can` and the token's abilities
// say yes, as with a token from before the write abilities were split.
func editError(err error, env string, named bool, id, scope string) (reworded error) {
	defer func() { reworded = fromServer(err, reworded) }()

	if errors.Is(err, fail.ErrMissingAbility) || errors.Is(err, fail.ErrTokenScope) {
		return tokenCannot(env, named, "edit contacts", "Edit", "Contacts")
	}
	if !errors.Is(err, fail.ErrStaleVersion) {
		return err
	}
	return fail.UsageHint(
		"Someone changed this contact while basa was saving your edit, so nothing was saved.",
		fmt.Sprintf("See what changed with basa contacts show %s%s, then run your edit again.", fail.ShellArg(id), scope),
	)
}

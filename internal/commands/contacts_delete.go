package commands

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Basa-Futura/basa-cli/internal/fail"
)

// The ability a token needs to remove a contact, as the server names it. The
// consent grid shows it as Remove on the Contacts row.
const contactDeleteAbility = "contact.delete"

func newContactsDeleteCmd(deps *Deps) *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:     "delete <id>",
		Aliases: []string{"remove"},
		Short:   "Take a contact off your team's list",
		Long: `Take a contact off your team's list.

Only that: the creator's account, their deals and contracts, and other teams'
lists are not changed. Adding them again later gives them a new id, and brings
your team's notes about them back.

basa shows who it is about to remove and asks first. --yes removes without
asking, for scripts; without it, basa refuses when there is no terminal to ask
at.

Removing needs a login with Remove ticked on the Contacts row of the consent
page, and only a team's owner and admins can remove contacts. basa says which
one is missing.`,
		Example: `  basa contacts delete 9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a10 --env staging
  basa contacts delete 9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a10 --yes --json`,
		// At most one, so a bare `contacts delete` keeps its own question.
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return fail.UsageHint("Which contact?", "Pass its id: basa contacts delete <id> --env <name>")
			}
			return runContactsDelete(cmd.Context(), deps, args[0], yes)
		},
	}

	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Remove without asking first")

	return cmd
}

// runContactsDelete reads the contact before removing it: to name who is
// being removed when it asks, to give --json a record of what was removed
// (the DELETE answers with no body), and to say "not on this team" before
// asking a question about someone who is not there.
func runContactsDelete(ctx context.Context, deps *Deps, id string, yes bool) error {
	// Decided before anything is sent: a script that forgot --yes learns so
	// at once, whatever the server would have said.
	if !yes && !stdinIsTerminal() {
		return fail.UsageHint(
			"basa asks before removing a contact, and there is no terminal here to ask at.",
			"Pass --yes to remove it without asking.",
		)
	}

	c, env, err := clientFor(deps)
	if err != nil {
		return err
	}

	me, err := c.Me(ctx)
	if err != nil {
		return err
	}
	team, err := teamFrom(me, deps)
	if err != nil {
		return err
	}

	// As with add: without `can`, the server's answer to the DELETE is what
	// tells a server without removal (405) from a token without it (403).
	if allowed, known := teamAllows(team, contactDeleteAbility); known && !allowed {
		return teamRefusal(env, envWasNamed(deps), me, team, contactDeleteAbility, "remove contacts", "Remove", "Contacts")
	}

	raw, err := c.ContactRaw(ctx, team.ID, id)
	if err != nil {
		return deleteError(err, env, envWasNamed(deps), team.Name, id)
	}
	var who struct {
		Data struct {
			Name  string  `json:"name"`
			Email *string `json:"email"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &who); err != nil {
		return fail.Wrap(fail.CodeUsage, "The server sent a response this version of basa could not read.", err)
	}

	if !yes && !confirmRemoval(os.Stdin, deps.Out.Err, who.Data.Name, derefOr(who.Data.Email, ""), team.Name) {
		return fail.Usage("Nothing was removed.")
	}

	if err := c.DeleteContact(ctx, team.ID, id); err != nil {
		return deleteError(err, env, envWasNamed(deps), team.Name, id)
	}

	deps.Out.Notice("Removed %s from %s's contacts.", who.Data.Name, team.Name)
	return deps.Out.Data(raw, func(io.Writer) error { return nil })
}

// confirmRemoval asks on out and reads one line of answer from in. Only y or
// yes, in any case, is yes: an empty line or the end of input removes nothing.
func confirmRemoval(in io.Reader, out io.Writer, name, email, team string) bool {
	who := name
	if email != "" {
		who += " (" + email + ")"
	}
	fmt.Fprintf(out, "This takes %s off %s's contact list.\n", who, team)
	fmt.Fprintln(out, "Their account, deals and contracts stay. Adding them again later gives a new id and brings your notes back.")
	fmt.Fprintf(out, "Remove %s? [y/N] ", name)

	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && answer == "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true
	}
	return false
}

// deleteError words the refusals `delete` can name the fix for. A 404 is the
// same whether the id is another team's, made up, or removed already (by this
// command or anyone else, between basa's read and its DELETE included).
func deleteError(err error, env string, named bool, team, id string) (reworded error) {
	defer func() { reworded = fromServer(err, reworded) }()

	switch {
	case errors.Is(err, fail.ErrNotOffered):
		return fail.UsageHint(
			fmt.Sprintf("The %s environment does not offer removing contacts yet.", env),
			"It needs a newer Basa server; the web's Talent Network can remove the contact.",
		)

	case errors.Is(err, fail.ErrMissingAbility), errors.Is(err, fail.ErrTokenScope):
		return tokenCannot(env, named, "remove contacts", "Remove", "Contacts")

	// The server's own role refusal: a server without `can`, or a role that
	// changed between /me and the DELETE. Worded as the `can` check words it.
	// Any other 403 (API access off for the account, say) keeps the server's
	// words, which say what basa cannot.
	case errors.Is(err, fail.ErrTeamRole):
		return fail.Forbidden(
			fmt.Sprintf("Your access on %s does not let you remove contacts.", team),
			fmt.Sprintf("Ask an admin of %s if you need to.", team),
		)

	case errors.Is(err, fail.ErrTeamDisabled):
		return fail.Forbidden(
			fmt.Sprintf("%s is disabled, so nothing on it can be changed.", team),
			"Ask a Basa administrator if that is unexpected.",
		)

	case fail.CodeOf(err) == fail.CodeNotFound:
		return &fail.Error{
			Code: fail.CodeNotFound,
			Msg:  fmt.Sprintf("%s has no contact %s: it is not on the team's list, or it was removed already.", team, id),
			Hint: "basa contacts list --search <name> finds a contact's id.",
		}
	}
	return err
}

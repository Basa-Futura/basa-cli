package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Basa-Futura/basa-cli/internal/client"
	"github.com/Basa-Futura/basa-cli/internal/fail"
)

// Setting a contact's tags (web C5, API changelog 2026-12-11). The API takes
// the whole set; basa also offers --add and --remove, worked out from a read
// and sent with that read's version, so a change made in between is refused
// rather than undone. contact.update grants it on the token, and the team's
// permission to manage tags, not to edit contacts, decides it on the team.

func newContactsTagsCmd(deps *Deps) *cobra.Command {
	var (
		add, remove, set []string
		clear            bool
	)

	cmd := &cobra.Command{
		Use:   "tags <id>",
		Short: "Add or remove a contact's tags",
		Long: `Add or remove your team's tags on a contact.

--add and --remove change the tags it has; --set replaces them all with the
ones given, and --clear takes them all off. Each takes tag ids, from
basa tags list, repeated or comma-separated. Other teams' tags on the same
person never change.

basa reads the contact first. For --add and --remove it sends the version it
read, so a change someone made in the meantime is never undone: nothing is
saved and basa says so. When the tags are already as asked, nothing is sent.

It needs a login with Edit ticked on the Contacts row of the consent page, and
your role on the team has to allow managing its tags.`,
		Example: `  basa contacts tags 9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a10 --add k3Xq9
  basa contacts tags 9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a10 --add k3Xq9,p7Lm2 --remove z1
  basa contacts tags 9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a10 --set k3Xq9
  basa contacts tags 9f3c2a4e-0d51-4b7e-9a6b-2f1c8e7d5a10 --clear`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			change, err := tagChangeFrom(cmd, add, remove, set, clear)
			if err != nil {
				return err
			}
			if len(args) == 0 {
				return fail.UsageHint("Which contact?", "Pass its id: basa contacts tags <id> --add <tag id>")
			}
			return runContactsTags(cmd.Context(), deps, args[0], change)
		},
	}

	cmd.Flags().StringSliceVar(&add, "add", nil, "Tag ids to put on")
	cmd.Flags().StringSliceVar(&remove, "remove", nil, "Tag ids to take off")
	cmd.Flags().StringSliceVar(&set, "set", nil, "Replace every tag with these ids")
	cmd.Flags().BoolVar(&clear, "clear", false, "Take every tag off")

	return cmd
}

// tagChange is what the flags ask for: a whole set (replace), or changes to
// the set there is.
type tagChange struct {
	replace     bool
	set         []string
	add, remove []string
}

func tagChangeFrom(cmd *cobra.Command, add, remove, set []string, clear bool) (tagChange, error) {
	// A stray comma, or a space after one ("z1, q2"), is not an id.
	add, remove = nonBlank(add), nonBlank(remove)
	whole := cmd.Flags().Changed("set") || clear
	partial := len(add) > 0 || len(remove) > 0

	switch {
	case cmd.Flags().Changed("set") && clear:
		return tagChange{}, fail.Usage("Pass --set or --clear, not both.")
	case whole && partial:
		return tagChange{}, fail.Usage("Pass --set or --clear on its own, without --add or --remove.")
	case !whole && !partial:
		return tagChange{}, fail.UsageHint("Nothing to change.", "Pass --add, --remove, --set or --clear. basa tags list shows the team's tag ids.")
	}

	for _, id := range add {
		if slices.Contains(remove, id) {
			return tagChange{}, fail.Usage(fmt.Sprintf("%s is in both --add and --remove.", id))
		}
	}

	if whole {
		ids := []string{}
		if !clear {
			// An empty --set, as `--set "$TAGS"` gives when $TAGS is empty,
			// would take every tag off. Only --clear says that on purpose.
			ids = nonBlank(set)
			if len(ids) == 0 {
				return tagChange{}, fail.Usage("--set needs at least one tag id; use --clear to take every tag off.")
			}
			ids = unique(ids)
		}
		return tagChange{replace: true, set: ids}, nil
	}
	return tagChange{add: add, remove: remove}, nil
}

// apply is the set to send, worked out from the ids the contact has: those it
// keeps, in their order, then the ones added.
func (c tagChange) apply(current []string) []string {
	if c.replace {
		return c.set
	}
	out := []string{}
	for _, id := range current {
		if !slices.Contains(c.remove, id) {
			out = append(out, id)
		}
	}
	for _, id := range c.add {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func runContactsTags(ctx context.Context, deps *Deps, id string, change tagChange) error {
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

	// No `can` check before writing. It lists contact.tags.set only on a
	// server that can set tags, so on one that cannot, its absence would read
	// as a refusal for the role. The server's answer words it instead.
	ct, version, err := c.ContactWithVersion(ctx, team.ID, id)
	if err != nil {
		return tagReadError(err, env, envWasNamed(deps), team.Name, id)
	}

	current := make([]string, 0, len(ct.Tags))
	idsKnown := true
	for _, t := range ct.Tags {
		if t.ID == "" {
			idsKnown = false
		}
		current = append(current, t.ID)
	}

	// A server without tag ids cannot set tags either, and --add and
	// --remove have nothing to start from.
	if !idsKnown && !change.replace {
		return tagsNotOffered(env)
	}

	wanted := change.apply(current)
	if idsKnown && sameMembers(current, wanted) {
		deps.Out.Notice("Nothing to change: %s already has those tags.", derefOr(ct.Name, id))
		if !deps.Out.JSON {
			return nil
		}
		// --json always answers with the contact, as `contacts show --json`
		// gives it, so a script reads the same shape whether or not anything
		// had to change.
		raw, err := c.ContactRaw(ctx, team.ID, id)
		if err != nil {
			return tagReadError(err, env, envWasNamed(deps), team.Name, id)
		}
		return deps.Out.Data(raw, nil)
	}

	// Only a set worked out from the read depends on it; a whole set stands
	// on its own and should not fail for an unrelated edit to the notes.
	// Without a version, --add and --remove would send a set that undoes any
	// change made since the read, which is the one thing they promise not to.
	if change.replace {
		version = ""
	} else if version == "" {
		return fail.UsageHint(
			"The server sent no version with the contact, so basa cannot add or remove tags without risking someone else's change. Nothing was saved.",
			"Use --set with every tag it should have instead.",
		)
	}

	if deps.Out.JSON {
		raw, err := c.SetContactTagsRaw(ctx, team.ID, id, version, wanted)
		if err != nil {
			return tagSaveFailed(ctx, c, env, envWasNamed(deps), team, id, scopeFlags(deps, env, team), err)
		}
		deps.Out.Notice("Saved.")
		return deps.Out.Data(raw, nil)
	}

	saved, err := c.SetContactTags(ctx, team.ID, id, version, wanted)
	if err != nil {
		return tagSaveFailed(ctx, c, env, envWasNamed(deps), team, id, scopeFlags(deps, env, team), err)
	}

	deps.Out.Notice("Saved.")
	return deps.Out.Data(nil, func(io.Writer) error {
		return deps.Out.Record(contactRecord(env, team, saved))
	})
}

// nonBlank is ids with the spaces around each dropped, and the empty ones
// left out.
func nonBlank(ids []string) []string {
	out := []string{}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// unique keeps the first of each id, in order. The server refuses a repeat
// and names it by its position in the list basa built.
func unique(ids []string) []string {
	out := []string{}
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func sameMembers(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for _, id := range b {
		if !slices.Contains(a, id) {
			return false
		}
	}
	return true
}

// errContactGone marks a 404 on the PUT for a contact that has left the team
// since basa read it.
var errContactGone = errors.New("contact gone")

// tagSaveFailed words a failed PUT. A 404 there can mean two things, told
// apart by reading the contact again: gone now, it left the team while basa
// was saving; still there, the server has no such route. The PUT's own error
// is kept alongside, so its reason and request id survive. When that second
// read fails some other way (a 403, a 429, the network), neither is known: its
// failure is what the operator needs, worded as a read's, since it was one.
func tagSaveFailed(ctx context.Context, c *client.Client, env string, named bool, team client.Team, id, scope string, err error) error {
	if fail.CodeOf(err) == fail.CodeNotFound {
		_, rerr := c.Contact(ctx, team.ID, id)
		switch {
		case rerr == nil:
			// Still there: the route is missing.
		case fail.CodeOf(rerr) == fail.CodeNotFound:
			err = errors.Join(errContactGone, err)
		default:
			return tagReadError(rerr, env, named, team.Name, id)
		}
	}
	return tagSetError(err, env, named, team.Name, id, scope)
}

// tagReadError words a failure of the read every tag change starts from. That
// read needs View on the Contacts row, apart from the Edit the save needs.
func tagReadError(err error, env string, named bool, team, id string) (reworded error) {
	defer func() { reworded = fromServer(err, reworded) }()

	switch {
	case fail.CodeOf(err) == fail.CodeNotFound:
		return &fail.Error{
			Code: fail.CodeNotFound,
			Msg:  fmt.Sprintf("%s has no contact %s.", team, id),
			Hint: "basa contacts list --search <name> finds a contact's id.",
		}
	case errors.Is(err, fail.ErrMissingAbility), errors.Is(err, fail.ErrTokenScope):
		return tokenCannot(env, named, "view contacts, which basa reads before changing their tags", "View", "Contacts")
	}
	return err
}

func tagsNotOffered(env string) error {
	return fail.UsageHint(
		fmt.Sprintf("The %s environment does not offer setting a contact's tags yet.", env),
		"It needs a newer Basa server; the web's Talent Network can tag the contact.",
	)
}

// tagSetError words the refusals of the PUT. A 404 has been told apart by
// tagSaveFailed: what is left is the route missing. The server's reason
// and request id stay on whatever it returns, for --json and support.
func tagSetError(err error, env string, named bool, team, id, scope string) (reworded error) {
	defer func() { reworded = fromServer(err, reworded) }()

	switch {
	case errors.Is(err, errContactGone):
		return &fail.Error{
			Code: fail.CodeNotFound,
			Msg:  fmt.Sprintf("%s has no contact %s any more: it was removed while basa was saving its tags.", team, id),
			Hint: "basa contacts list --search <name> finds a contact's id.",
		}

	case errors.Is(err, fail.ErrNotOffered), fail.CodeOf(err) == fail.CodeNotFound:
		return tagsNotOffered(env)

	case errors.Is(err, fail.ErrMissingAbility), errors.Is(err, fail.ErrTokenScope):
		return tokenCannot(env, named, "set contacts' tags", "Edit", "Contacts")

	case errors.Is(err, fail.ErrTeamRole):
		return fail.Forbidden(
			fmt.Sprintf("Your access on %s does not let you set contacts' tags.", team),
			fmt.Sprintf("Managing the team's tags decides it. Ask an admin of %s if you need to.", team),
		)

	case errors.Is(err, fail.ErrTeamDisabled):
		return fail.Forbidden(
			fmt.Sprintf("%s is disabled, so nothing on it can be changed.", team),
			"Ask a Basa administrator if that is unexpected.",
		)

	case errors.Is(err, fail.ErrStaleVersion):
		return fail.UsageHint(
			"Someone changed this contact while basa was saving its tags, so nothing was saved.",
			fmt.Sprintf("See what changed with basa contacts show %s%s, then run it again.", fail.ShellArg(id), scope),
		)

	// The server's message names the problem but not the id: it numbers the
	// set basa sent, which the operator never saw.
	case fail.ReasonOf(err) == fail.ReasonValidationFailed:
		var fe *fail.Error
		if errors.As(err, &fe) {
			return fail.UsageHint(fe.Msg, "basa tags list shows the team's tag ids.")
		}
	}
	return err
}

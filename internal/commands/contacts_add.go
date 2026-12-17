package commands

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/Basa-Futura/basa-cli/internal/client"
	"github.com/Basa-Futura/basa-cli/internal/fail"
)

// The ability a token needs to add a contact, as the server names it (web PR
// 691). Login asks for it; `add` does not check it up front, see runContactsAdd.
const contactCreateAbility = "contact.create"

// The flags `add` forwards, and the API field each one fills.
var contactAddFlags = []struct{ flag, field string }{
	{"name", "name"},
	{"email", "email"},
	{"platform", "platform"},
	{"handle", "handle"},
}

func newContactsAddCmd(deps *Deps) *cobra.Command {
	values := make(map[string]*string, len(contactAddFlags))

	cmd := &cobra.Command{
		Use:   "add",
		Short: "Add someone to the team's contacts",
		Long: `Add someone to the team's contacts — the web's Talent Network — by name and
email, with one social account if you have it.

If the email has no Basa account yet, one is set up for them. Nothing is sent
to them.

Adding is safe to repeat: the team and the person are the key. If they are
already one of your contacts, basa says so and changes nothing — not the name,
not the account. To change those, use basa contacts edit.

Adding needs a login with Add ticked on the Contacts row of the consent page,
and your role on the team has to allow it. basa says which one is missing.`,
		Example: `  basa contacts add --name "Lia Mendes" --email lia@example.com --env staging
  basa contacts add --name "Lia Mendes" --email lia@example.com --platform instagram --handle liamendes`,
		Args: rejectStrayArgs("contacts add", `contacts add --name "…" --email …`),
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Whether each flag was typed, not whether it is non-empty, so an
			// empty or invalid value reaches the server and its 422 names it.
			fields := client.ContactAdd{}
			for _, f := range contactAddFlags {
				if cmd.Flags().Changed(f.flag) {
					fields[f.field] = *values[f.flag]
				}
			}
			if len(fields) == 0 {
				return fail.UsageHint("Who should be added?", `Pass their name and email: basa contacts add --name "…" --email …`)
			}

			return runContactsAdd(cmd.Context(), deps, fields)
		},
	}

	for _, f := range []struct{ flag, usage string }{
		{"name", "Their name (required)"},
		{"email", "Their email address, which identifies them (required)"},
		{"platform", "The platform --handle is on: instagram, tiktok, youtube, facebook, twitter_x, twitch, kick, linkedin, snapchat, pinterest, threads, blog or other"},
		{"handle", "One social account handle, or a link to the profile (needs --platform)"},
	} {
		values[f.flag] = cmd.Flags().String(f.flag, "", f.usage)
	}

	return cmd
}

// runContactsAdd checks the team's `can` when the server sends it (web PR
// 708), and otherwise sends the add straight away. Without `can` there is
// nothing to tell a server without adding apart from a login without
// contact.create before sending, so the server's answer does both: a 405 for
// the server, a 403 with reason missing_ability for the login. Checking the
// token's abilities first would tell an operator on an old server to log in
// again, which would never help there.
func runContactsAdd(ctx context.Context, deps *Deps, fields client.ContactAdd) error {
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

	if allowed, known := teamAllows(team, contactCreateAbility); known && !allowed {
		return teamRefusal(env, envWasNamed(deps), me, team, contactCreateAbility, "add contacts", "Add", "Contacts")
	}

	if deps.Out.JSON {
		raw, created, err := c.AddContactRaw(ctx, team.ID, fields)
		if err != nil {
			return addError(err, env, envWasNamed(deps))
		}
		addNotice(deps, created, "")
		return deps.Out.Data(raw, nil)
	}

	ct, created, err := c.AddContact(ctx, team.ID, fields)
	if err != nil {
		return addError(err, env, envWasNamed(deps))
	}

	addNotice(deps, created, ct.ID)
	return deps.Out.Data(nil, func(io.Writer) error {
		return deps.Out.Record(contactRecord(env, team, ct))
	})
}

// addNotice says which of the two successes this was. An existing contact is
// not an error, but the operator has to know that what they typed was not
// applied, and where to go to apply it.
func addNotice(deps *Deps, created bool, id string) {
	if created {
		deps.Out.Notice("Added.")
		return
	}
	deps.Out.Notice("Already in your contacts, so nothing was changed.")
	if id != "" {
		deps.Out.Notice("To change their details: basa contacts edit %s", id)
	}
}

// addError words the two refusals only `add` can name the fix for.
func addError(err error, env string, named bool) (reworded error) {
	defer func() { reworded = fromServer(err, reworded) }()

	switch {
	case errors.Is(err, fail.ErrNotOffered):
		return fail.UsageHint(
			fmt.Sprintf("The %s environment does not offer adding contacts yet.", env),
			"It needs a newer Basa server; the web's Talent Network can add the contact.",
		)

	// missing_ability is the route's check, token_scope the policy's;
	// for a write both mean the token was not given it.
	case errors.Is(err, fail.ErrMissingAbility), errors.Is(err, fail.ErrTokenScope):
		return tokenCannot(env, named, "add contacts", "Add", "Contacts")
	}

	return err
}

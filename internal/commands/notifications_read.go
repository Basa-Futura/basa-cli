package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/Basa-Futura/basa-cli/internal/client"
	"github.com/Basa-Futura/basa-cli/internal/fail"
)

// Marking notifications read (web fe0800148, API changelog 2026-12-11). The
// web app, the iOS app and the CLI share one read state, so a notification
// marked read here is read everywhere. It needs notification.update with
// notification.read. Notifications are on no team, so no team's `can` lists
// it and there is nothing to check before sending: the server's answer says.

func newNotificationsReadCmd(deps *Deps) *cobra.Command {
	var (
		all   bool
		until string
	)

	cmd := &cobra.Command{
		Use:   "read [<id>]",
		Short: "Mark a notification read, or --all of them",
		Long: `Mark a notification read, or every unread one with --all.

The web app, the iOS app and basa share one read state, so what is marked read
here is read everywhere. Marking one read again is harmless: it keeps the time
it was first read.

--all marks every unread notification up to the newest one basa finds when it
starts, so one that arrives while it runs stays unread. A script that listed
the feed earlier can pass the created_at of the newest one it showed with
--until instead.

It needs a login with Edit ticked on the Notifications row of the consent
page.`,
		Example: `  basa notifications read 9f2c1111-2222-3333-4444-555566667777
  basa notifications read --all
  basa notifications read --all --until 2026-12-11T14:00:00Z`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("until") && !all {
				return fail.Usage("--until goes with --all.")
			}
			if all && len(args) > 0 {
				return fail.Usage("Pass an id or --all, not both.")
			}
			if all {
				return runNotificationsReadAll(cmd.Context(), deps, until)
			}
			if len(args) == 0 {
				return fail.UsageHint("Which notification?", "Pass its id: basa notifications read <id>, or --all for every unread one.")
			}
			return runNotificationsSetRead(cmd.Context(), deps, args[0], true)
		},
	}

	cmd.Flags().BoolVar(&all, "all", false, "Mark every unread notification read")
	cmd.Flags().StringVar(&until, "until", "", "With --all: only those created at or before this time (a created_at, such as 2026-12-11T14:00:00Z)")

	return cmd
}

func newNotificationsUnreadCmd(deps *Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "unread <id>",
		Short: "Mark a notification unread",
		Long: `Mark a notification unread, everywhere: the web app, the iOS app and basa
share one read state. One at a time; there is no --all.

It needs a login with Edit ticked on the Notifications row of the consent
page.`,
		Example: `  basa notifications unread 9f2c1111-2222-3333-4444-555566667777`,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return fail.UsageHint("Which notification?", "Pass its id: basa notifications unread <id>")
			}
			return runNotificationsSetRead(cmd.Context(), deps, args[0], false)
		},
	}
}

func runNotificationsSetRead(ctx context.Context, deps *Deps, id string, read bool) error {
	c, env, err := clientFor(deps)
	if err != nil {
		return err
	}

	done := "Marked read."
	if !read {
		done = "Marked unread."
	}

	if deps.Out.JSON {
		raw, err := c.SetNotificationReadRaw(ctx, id, read)
		if err != nil {
			return readStateError(err, env, envWasNamed(deps), id)
		}
		deps.Out.Notice("%s", done)
		return deps.Out.Data(raw, nil)
	}

	n, err := c.SetNotificationRead(ctx, id, read)
	if err != nil {
		return readStateError(err, env, envWasNamed(deps), id)
	}

	deps.Out.Notice("%s", done)
	return deps.Out.Data(nil, func(io.Writer) error {
		return deps.Out.Record(notificationRecord(env, envWasNamed(deps), n))
	})
}

// runNotificationsReadAll marks up to until, or, without it, up to the newest
// unread notification there is now: the API asks for the newest created_at
// the caller showed, and for a command that showed nothing that is the newest
// it can see. With nothing unread there is nothing to send.
func runNotificationsReadAll(ctx context.Context, deps *Deps, until string) error {
	c, env, err := clientFor(deps)
	if err != nil {
		return err
	}

	if until == "" {
		newest, desc := 1, "desc"
		page, err := c.Notifications(ctx, client.NotificationFilters{Limit: &newest, SortOrder: &desc})
		if err != nil {
			return err
		}
		if len(page.Notifications) == 0 || page.Notifications[0].CreatedAt == nil {
			deps.Out.Notice("Nothing unread.")
			if deps.Out.JSON {
				return deps.Out.Data(map[string]map[string]int{"data": {"updated": 0}}, nil)
			}
			return nil
		}
		until = *page.Notifications[0].CreatedAt
	}

	raw, err := c.MarkAllNotificationsRead(ctx, until)
	if err != nil {
		return readStateError(err, env, envWasNamed(deps), "")
	}

	// {"data": {"updated": n}}, wrapped like every other success (API
	// changelog 2026-12-14, NotificationsMarkedRead).
	var envelope struct {
		Data struct {
			Updated int `json:"updated"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return fail.Wrap(fail.CodeUsage, "The server sent a response this version of basa could not read.", err)
	}

	noun := "notifications"
	if envelope.Data.Updated == 1 {
		noun = "notification"
	}
	deps.Out.Notice("Marked %d %s read.", envelope.Data.Updated, noun)

	if deps.Out.JSON {
		return deps.Out.Data(raw, nil)
	}
	return nil
}

// readStateError words the refusals marking read can name the fix for. id is
// "" for --all, which has no 404 of its own.
func readStateError(err error, env string, named bool, id string) (reworded error) {
	defer func() { reworded = fromServer(err, reworded) }()

	switch {
	case errors.Is(err, fail.ErrNotOffered):
		return fail.UsageHint(
			fmt.Sprintf("The %s environment does not offer marking notifications read yet.", env),
			"It needs a newer Basa server; the web can mark them read.",
		)

	case errors.Is(err, fail.ErrMissingAbility), errors.Is(err, fail.ErrTokenScope):
		return tokenCannot(env, named, "mark notifications read or unread", "Edit", "Notifications")

	case id != "" && fail.CodeOf(err) == fail.CodeNotFound:
		return &fail.Error{
			Code: fail.CodeNotFound,
			Msg:  fmt.Sprintf("You have no notification %s.", id),
			Hint: "basa notifications list --read all shows their ids.",
		}
	}
	return err
}

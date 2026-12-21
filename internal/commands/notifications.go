package commands

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/Basa-Futura/basa-cli/internal/client"
	"github.com/Basa-Futura/basa-cli/internal/fail"
	"github.com/Basa-Futura/basa-cli/internal/output"
)

// messageWidth is where a message is cut in the table.
//
// The message is the only free-text column in this CLI, and tabwriter does not
// wrap — one long sentence would push every other column off the right edge and
// take the alignment of the whole table with it. `show` and `--json` both carry
// the untruncated text, so nothing is lost, only deferred.
//
// The number is arithmetic, not taste. The other columns cost a 36-character
// UUID, a 10-character date, a type of about 16, and two spaces between each:
// 68 before a word of the message is printed. 56 puts the worst line near 124,
// which a 120-column terminal wraps once instead of shredding. The id is what
// makes this tight and it has to stay — it is the argument `show` takes.
const messageWidth = 56

// withheldMessage stands in for a message the server sent as null, which since
// web PR 705 means it names a record the token cannot read. The table says it
// shorter, in the column's own lower case: "hidden from this token".
const withheldMessage = "Hidden: it names a deal, contract or project this token cannot view."

// NewNotificationsCmd builds the `basa notifications` group.
func NewNotificationsCmd(deps *Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "notifications",
		Aliases: []string{"notification", "notifs"},
		Short:   "List, show and mark your notifications read",
		Long: `List, show and mark your notifications read.

Unread first and unread only: with no flags this answers "what's new", which is
the tab the web opens on. Pass --read all to see everything, or --read true for
only what you have already seen.

These are YOUR notifications, not a team's. The rows are addressed to you
personally, so unlike every other listing here there is no team to choose and
--team does not apply.

The feed says what happened, not what it happened to: the API publishes the
message text and no deal, contract or project id, so there is nothing to pass
to basa deals show. Read the sentence and search for the deal by name:
basa search <name>.

A token that cannot view deals, contracts or projects (one made on the API
Tokens screen without those ticked) gets no message for a notification about
one: it shows as hidden.

basa notifications read <id> marks one read, and --all every unread one;
basa notifications unread <id> marks one unread. The web app, the iOS app and
basa share one read state.`,
		Example: `  basa notifications list
  basa notifications list --read all
  basa notifications list --read all --limit 50 --sort-order asc
  basa notifications show 9f2c1111-2222-3333-4444-555566667777
  basa notifications read 9f2c1111-2222-3333-4444-555566667777
  basa notifications read --all`,
	}

	cmd.AddCommand(newNotificationsListCmd(deps), newNotificationsShowCmd(deps),
		newNotificationsReadCmd(deps), newNotificationsUnreadCmd(deps))

	return cmd
}

func newNotificationsListCmd(deps *Deps) *cobra.Command {
	var (
		read      string
		sortOrder string
		limit     int
		cursor    string
	)

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List your notifications, unread only by default",
		Args:  rejectStrayArgs("notifications list", "notifications show <id>"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			filters := client.NotificationFilters{Cursor: cursor}

			// Whether the operator typed the flag, not whether what they typed
			// was non-empty — see ProjectFilters.Archived. `--read=` is a shell
			// interpolating an empty variable, which is an invalid request the
			// server should answer, not a silent fall-through to the default.
			if cmd.Flags().Changed("read") {
				filters.Read = &read
			}
			if cmd.Flags().Changed("sort-order") {
				filters.SortOrder = &sortOrder
			}
			if cmd.Flags().Changed("limit") {
				filters.Limit = &limit
			}

			return runNotificationsList(cmd.Context(), deps, filters)
		},
	}

	// A string rather than a bool: the server's parameter has three states.
	cmd.Flags().StringVar(&read, "read", "", `Which to include: "false" for unread (the default), "true" for read only, "all" for both`)
	cmd.Flags().StringVar(&sortOrder, "sort-order", "", `Newest first ("desc", the default) or oldest first ("asc")`)
	cmd.Flags().IntVarP(&limit, "limit", "n", 0, "How many to show (1-100, default 25)")
	addCursorFlag(cmd, &cursor)

	return cmd
}

func runNotificationsList(ctx context.Context, deps *Deps, filters client.NotificationFilters) error {
	c, env, err := clientFor(deps)
	if err != nil {
		return err
	}

	// No resolveTeam, unlike every sibling listing. The caller is the scope.

	if deps.Out.JSON {
		raw, err := c.NotificationsRaw(ctx, filters)
		if err != nil {
			return err
		}
		return deps.Out.Data(raw, nil)
	}

	page, err := c.Notifications(ctx, filters)
	if err != nil {
		return err
	}

	// Which system, and which slice of the feed. The second half matters more
	// here than anywhere else in this CLI: the default hides read rows, so an
	// empty listing means "nothing unread" and not "nothing ever". Without the
	// heading saying so, silence is ambiguous in the one direction that would
	// send someone looking for a bug.
	deps.Out.Notice("%s · %s", env, readingOf(filters.Read))

	if len(page.Notifications) == 0 {
		deps.Out.Notice("%s", emptyFor(filters.Read))

		return nil
	}

	headers := []string{"ID", "WHEN", "TYPE", "MESSAGE"}
	// Only when the page actually holds both, the way projects treats ARCHIVED.
	// Under the default filter every row is unread, so the column would say the
	// same thing on every line.
	mixedRead := mixedReadState(page.Notifications)
	if mixedRead {
		headers = append(headers, "READ")
	}

	rows := make([][]string, 0, len(page.Notifications))
	for _, n := range page.Notifications {
		row := []string{
			n.ID,
			shortDate(n.CreatedAt),
			derefOr(n.Type, "—"),
			truncate(derefOr(n.Message, "hidden from this token"), messageWidth),
		}
		if mixedRead {
			row = append(row, yesNo(n.Read))
		}
		rows = append(rows, row)
	}

	if err := deps.Out.Data(nil, func(io.Writer) error {
		return deps.Out.Table(output.Table{Headers: headers, Rows: rows})
	}); err != nil {
		return err
	}

	moreNotice(deps, page.Meta)

	return nil
}

func newNotificationsShowCmd(deps *Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "Show one notification, with its full message",
		// At most one, so a bare `notifications show` keeps its own question.
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return fail.UsageHint("Which notification?", "Pass its id: basa notifications show <id>")
			}

			return runNotificationsShow(cmd.Context(), deps, args[0])
		},
	}
}

func runNotificationsShow(ctx context.Context, deps *Deps, id string) error {
	c, env, err := clientFor(deps)
	if err != nil {
		return err
	}

	if deps.Out.JSON {
		raw, err := c.NotificationRaw(ctx, id)
		if err != nil {
			return err
		}
		return deps.Out.Data(raw, nil)
	}

	n, err := c.Notification(ctx, id)
	if err != nil {
		return err
	}

	return deps.Out.Data(nil, func(io.Writer) error {
		return deps.Out.Record(notificationRecord(env, envWasNamed(deps), n))
	})
}

// notificationRecord is one notification as `show`, `read` and `unread` print
// it.
func notificationRecord(env string, named bool, n *client.Notification) output.Record {
	return output.Record{Fields: []output.Field{
		{Key: "Environment", Value: env},
		{Key: "Notification", Value: n.ID},
		{Key: "Type", Value: derefOr(n.Type, "—")},
		// Untruncated: this is the whole reason to show one. Every
		// notification has a message, so a null one was held back: the row
		// names a deal, contract or project the token cannot read (web PR
		// 705), which "—", "not sent", would hide.
		{Key: "Message", Value: derefOr(n.Message, withheldMessage)},
		{Key: "About", Value: subjectOf(n, env, named)},
		{Key: "Read", Value: yesNo(n.Read)},
		// Only meaningful when it is read, and "—" beside Read: no would read
		// as data the server failed to send rather than as nothing to send.
		// Same reasoning as the yesNo comment in projects.go.
		{Key: "Read at", Value: readAtOf(n)},
		{Key: "Received", Value: shortDate(n.CreatedAt)},
	}}
}

// --- formatting ------------------------------------------------------------

// subjectCommands are the groups that show each kind of subject.
var subjectCommands = map[string]string{
	"deal":     "deals",
	"contract": "contracts",
	"project":  "projects",
}

// subjectOf is what a notification is about, with the command that opens it.
// "—" when the server sent none: there is no subject, or the caller cannot
// open it. A kind this basa has no command for is still named, with its team.
// The team is the opaque id --team takes, and --env is added when the
// operator chose the environment (as search's hints do), so the command runs
// as printed against the deployment the notification came from.
func subjectOf(n *client.Notification, env string, named bool) string {
	s := n.Subject
	if s == nil || s.Type == "" || s.ID == "" {
		return "—"
	}
	group, ok := subjectCommands[s.Type]
	if !ok {
		return fmt.Sprintf("%s %s on team %s", s.Type, s.ID, s.Team)
	}
	cmd := fmt.Sprintf("basa %s show %s", group, s.ID)
	if named {
		cmd += " --env " + fail.ShellArg(env)
	}
	return fmt.Sprintf("%s %s: %s --team %s", s.Type, s.ID, cmd, s.Team)
}

// readingOf names the slice of the feed being shown, in the operator's words
// rather than the parameter's. A nil filter is the server's default.
func readingOf(read *string) string {
	if read == nil {
		return "unread"
	}

	switch *read {
	case "true":
		return "read"
	case "all":
		return "all"
	case "false":
		return "unread"
	default:
		// Anything else never reaches here — the server rejects it with a 422
		// before there is a page to head — but a value echoed back beats a
		// heading that quietly claims one of the three known readings.
		return *read
	}
}

// emptyFor answers the empty listing in terms of what was asked for, so "no
// unread notifications" cannot be misread as "no notifications".
func emptyFor(read *string) string {
	if read != nil && (*read == "true" || *read == "all") {
		return "No notifications matched."
	}
	return "Nothing unread. Use --read all to see the rest."
}

// readAtOf renders the read timestamp, or says plainly that there is not one.
func readAtOf(n *client.Notification) string {
	if !n.Read {
		return "not read yet"
	}
	return shortDate(n.ReadAt)
}

// mixedReadState reports whether the page holds both read and unread rows.
func mixedReadState(notifications []client.Notification) bool {
	if len(notifications) == 0 {
		return false
	}
	first := notifications[0].Read
	for _, n := range notifications[1:] {
		if n.Read != first {
			return true
		}
	}
	return false
}

// truncate cuts a string to max characters, marking the cut with an ellipsis.
//
// Counted in RUNES, not bytes. Notification messages are server-rendered and
// already translated — resources/lang carries en, es and pt — so a byte slice
// would land mid-character on any accented word and emit invalid UTF-8 into the
// operator's terminal.
func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-1]) + "…"
}

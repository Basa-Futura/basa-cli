package commands

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/Basa-Futura/basa-cli/internal/client"
)

// Every list is read forward with an opaque cursor: there is no total and no
// page number to ask for (API, cursor pagination). A listing shows one page,
// and when there is more it prints the --cursor that fetches the next one, so
// the operator can copy it rather than count.

// addCursorFlag registers --cursor on a list command.
func addCursorFlag(cmd *cobra.Command, cursor *string) {
	cmd.Flags().StringVar(cursor, "cursor", "", `Continue a listing from where the previous page ended (copy it from basa's "Next:" line)`)
}

// moreNotice tells the operator there is more than they are seeing, and how
// to get it. Silently truncating a list reads as "this is everything", which
// for a status report is worse than showing nothing. alternatives are the
// other ways forward this listing offers ("--all for everything", "narrow it
// with --search"), said after the cursor.
func moreNotice(deps *Deps, meta client.PageMeta, alternatives ...string) {
	next := meta.Next()
	if next == "" {
		return
	}
	// The cursor ends its line, with nothing after it: a full stop stuck to
	// it would be copied with it, and the server refuses "c2." as a cursor.
	deps.Out.Notice("There are more. Next: --cursor %s", next)
	if len(alternatives) > 0 {
		deps.Out.Notice("Or %s.", strings.Join(alternatives, ", or "))
	}
}

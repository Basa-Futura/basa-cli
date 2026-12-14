package commands

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/Basa-Futura/basa-cli/internal/client"
	"github.com/Basa-Futura/basa-cli/internal/fail"
	"github.com/Basa-Futura/basa-cli/internal/output"
)

// NewTagsCmd builds the `basa tags` group (web cb7bf3fae, API changelog
// 2026-12-11).
func NewTagsCmd(deps *Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "tags",
		Aliases: []string{"tag"},
		Short:   "List the team's tags",
		Long: `List the team's tags, by type and then name.

A tag's id is what basa contacts list --tag takes, to list only the contacts
carrying it. Tags and their types are made and renamed in team settings in the
web app; basa only reads them.

It needs a login with View ticked on the Tags row of the consent page.`,
		Example: `  basa tags list --env staging
  basa contacts list --tag k3Xq9 --env staging`,
	}

	cmd.AddCommand(newTagsListCmd(deps))

	return cmd
}

func newTagsListCmd(deps *Deps) *cobra.Command {
	var limit, page int

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the team's tags, with the ids --tag takes",
		Args:  rejectStrayArgs("tags list", "contacts list --tag <id>"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			var filters client.TagFilters
			if cmd.Flags().Changed("limit") {
				filters.Limit = &limit
			}
			if cmd.Flags().Changed("page") {
				filters.Page = &page
			}
			return runTagsList(cmd.Context(), deps, filters)
		},
	}

	cmd.Flags().IntVarP(&limit, "limit", "n", 0, "How many per page (1-100, default 25)")
	cmd.Flags().IntVar(&page, "page", 0, "Which page (default 1)")

	return cmd
}

func runTagsList(ctx context.Context, deps *Deps, filters client.TagFilters) error {
	c, env, err := clientFor(deps)
	if err != nil {
		return err
	}

	team, err := resolveTeam(ctx, deps, c)
	if err != nil {
		return err
	}

	if deps.Out.JSON {
		raw, err := c.TagsRaw(ctx, team.ID, filters)
		if err != nil {
			return tagsListError(err, env, envWasNamed(deps))
		}
		return deps.Out.Data(raw, nil)
	}

	page, err := c.Tags(ctx, team.ID, filters)
	if err != nil {
		return tagsListError(err, env, envWasNamed(deps))
	}

	deps.Out.Notice("%s · %s", env, team.Name)

	if len(page.Tags) == 0 {
		if page.Meta.Total > 0 {
			deps.Out.Notice("Page %d is past the end: the tags fill %d %s.", page.Meta.CurrentPage, page.Meta.LastPage, nounCount(page.Meta.LastPage, "page"))
		} else {
			deps.Out.Notice("%s has no tags. They are made in team settings in the web app.", team.Name)
		}
		return nil
	}

	rows := make([][]string, 0, len(page.Tags))
	for _, t := range page.Tags {
		rows = append(rows, []string{t.ID, derefOr(t.Type, "—"), t.Name})
	}

	if err := deps.Out.Data(nil, func(io.Writer) error {
		return deps.Out.Table(output.Table{Headers: []string{"ID", "TYPE", "NAME"}, Rows: rows})
	}); err != nil {
		return err
	}

	if page.Meta.Total > len(page.Tags) {
		from := (page.Meta.CurrentPage-1)*page.Meta.PerPage + 1
		to := from + len(page.Tags) - 1
		next := ""
		if page.Meta.CurrentPage < page.Meta.LastPage {
			next = fmt.Sprintf(" Next: --page %d.", page.Meta.CurrentPage+1)
		}
		deps.Out.Notice("Showing %d–%d of %d.%s", from, to, page.Meta.Total, next)
	}

	return nil
}

// tagsListError words what the listing can name the fix for. The team came
// from /me a moment ago, so a 404 is the route missing: a server from before
// tags, as contactsListError reasons.
func tagsListError(err error, env string, named bool) error {
	switch {
	case errors.Is(err, fail.ErrMissingAbility), errors.Is(err, fail.ErrTokenScope):
		return tokenCannot(env, named, "view tags", "View", "Tags")
	case fail.CodeOf(err) == fail.CodeNotFound:
		return fail.UsageHint(
			fmt.Sprintf("The %s environment does not offer tags yet.", env),
			"It needs a newer Basa server; the team's tags are in team settings in the web app.",
		)
	}
	return err
}

package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Basa-Futura/basa-cli/internal/client"
	"github.com/Basa-Futura/basa-cli/internal/fail"
	"github.com/Basa-Futura/basa-cli/internal/output"
)

// Where the free-text columns are cut. Names, not sentences, so most never
// reach it; a contract named after its whole template is the usual exception.
// The id column is what makes this tight — a project's is a 36-character
// UUID — and it has to stay, because it is what `show` takes. --json carries
// every value whole.
//
// When no row has a subtitle the column is dropped and the title takes its
// room. Staging showed why that matters: contract titles there run to 57
// characters, and the part that tells two apart ("… - AMMENDMENT") is the end.
const (
	searchTitleWidth     = 40
	searchSubtitleWidth  = 32
	searchTitleWidthWide = searchTitleWidth + searchSubtitleWidth
)

// NewSearchCmd builds `basa search`.
func NewSearchCmd(deps *Deps) *cobra.Command {
	var (
		types  []string
		limit  int
		cursor string
	)

	cmd := &cobra.Command{
		Use:   "search <term>",
		Short: "Search projects, deals and contracts by name",
		Long: `Search projects, deals and contracts by name, across every team you belong to.

A term matches the names you can see: a project or its brand, a deal's
counterparty, project, brand or role, and a contract or its recipient. It is
a plain, case-insensitive substring — no wildcards, no fuzzy matching — of at
least two characters. A deal found by its brand or role shows a title that
does not contain the term; that is the match, not a mistake.

Unlike the other listings, search does not need --team when you belong to
several: spanning them is the point, and every result names its team. Pass
--team to narrow it to one.

Results come in the server's order, best match first: an exact title, then a
title that starts with the term, then the rest, most recently updated first.`,
		Example: `  basa search acme
  basa search dana reed --type deal
  basa search northwind --team "Acme Agency" --limit 50
  basa search acme --json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return fail.UsageHint("What should basa search for?", "Pass a name: basa search <term>")
			}

			// Several words are one term, so a name can be typed unquoted.
			filters := client.SearchFilters{
				Term:   strings.Join(args, " "),
				Types:  client.SearchTypes,
				Cursor: cursor,
			}

			// Whether the flag was typed, not whether it is non-empty: see
			// newDealsListCmd. `--type=` reaches the server, whose 422 answers it.
			if cmd.Flags().Changed("type") {
				filters.Types = append([]string{}, types...)
			}
			if cmd.Flags().Changed("limit") {
				filters.Limit = &limit
			}

			return runSearch(cmd.Context(), deps, filters)
		},
	}

	cmd.Flags().StringSliceVar(&types, "type", nil, "Only these types: project, deal, contract (comma-separated or repeated)")
	cmd.Flags().IntVarP(&limit, "limit", "n", 0, "How many per page (1-50, default 25)")
	addCursorFlag(cmd, &cursor)

	return cmd
}

func runSearch(ctx context.Context, deps *Deps, filters client.SearchFilters) error {
	c, env, err := clientFor(deps)
	if err != nil {
		return err
	}

	// /me is needed for --team, which is matched against your teams' names,
	// and for the table, which names teams where the API gives only ids. A
	// --json search without --team needs neither and makes one request.
	var me *client.Me
	if deps.TeamFlag != "" || !deps.Out.JSON {
		if me, err = c.Me(ctx); err != nil {
			return err
		}
	}

	if deps.TeamFlag != "" {
		team, err := teamFrom(me, deps)
		if err != nil {
			return err
		}
		filters.Team = &team.ID
	}

	if deps.Out.JSON {
		raw, err := c.SearchRaw(ctx, filters)
		if err != nil {
			return searchError(err, env)
		}
		return deps.Out.Data(raw, nil)
	}

	page, err := c.Search(ctx, filters)
	if err != nil {
		return searchError(err, env)
	}

	teamName := teamNamer(me.Teams)

	searched := make([]string, 0, len(page.Meta.Teams))
	for _, id := range page.Meta.Teams {
		searched = append(searched, teamName(id))
	}
	deps.Out.Notice("%s · %q · %s", env, filters.Term, teamsPhrase(searched))

	if skipped := unsearchedTypes(filters.Types, page.Meta.Counts); skipped != "" {
		deps.Out.Notice("%s were not searched: this token cannot view them.", skipped)
	}

	if len(page.Meta.Teams) == 0 {
		deps.Out.Notice("No team was searched: those teams are disabled, or you cannot list these types in them.")
		return nil
	}

	if len(page.Hits) == 0 {
		if filters.Cursor != "" {
			// Forward only: a cursor can lead to an empty last page.
			deps.Out.Notice("No more results for %q.", filters.Term)
		} else {
			deps.Out.Notice("Nothing matched %q.", filters.Term)
		}
		return nil
	}

	oneTeam, uniformTeam := uniformSearchTeam(page.Hits)

	var summary []string
	if tally := searchTally(page.Meta); tally != "" {
		summary = append(summary, tally)
	}
	if uniformTeam && len(page.Meta.Teams) > 1 {
		// The TEAM column is dropped below when every row would repeat it, so
		// the team is said here instead, or it would be said nowhere. "All in"
		// only when this is the whole search: the first page, with nothing
		// after it. Otherwise it is a claim about rows nobody fetched, and the
		// honest scope is this page.
		if filters.Cursor == "" && !page.Meta.HasMore {
			summary = append(summary, "all in "+teamName(oneTeam))
		} else {
			summary = append(summary, "this page in "+teamName(oneTeam))
		}
	}
	if len(summary) > 0 {
		deps.Out.Notice("%s", strings.Join(summary, " · "))
	}

	showType := !uniformSearchType(page.Hits)
	showTeam := !uniformTeam
	showSubtitle := anySubtitle(page.Hits)

	titleWidth := searchTitleWidth
	if !showSubtitle {
		titleWidth = searchTitleWidthWide
	}

	var headers []string
	if showType {
		headers = append(headers, "TYPE")
	}
	headers = append(headers, "ID")
	if showTeam {
		headers = append(headers, "TEAM")
	}
	headers = append(headers, "TITLE")
	if showSubtitle {
		headers = append(headers, "SUBTITLE")
	}
	headers = append(headers, "STATUS")

	rows := make([][]string, 0, len(page.Hits))
	for _, hit := range page.Hits {
		var row []string
		if showType {
			row = append(row, hit.Type)
		}
		row = append(row, hit.ID)
		if showTeam {
			row = append(row, teamName(hit.Team))
		}
		row = append(row, truncate(hit.Title, titleWidth))
		if showSubtitle {
			row = append(row, truncate(derefOr(hit.Subtitle, "—"), searchSubtitleWidth))
		}
		rows = append(rows, append(row, searchStatus(hit)))
	}

	if err := deps.Out.Data(nil, func(io.Writer) error {
		return deps.Out.Table(output.Table{Headers: headers, Rows: rows})
	}); err != nil {
		return err
	}

	moreNotice(deps, page.Meta.PageMeta, "narrow it with --type or --team")

	if hint := showHint(page.Hits[0], deps, len(me.Teams) > 1); hint != "" {
		deps.Out.Notice("Show one: %s", hint)
	}

	return nil
}

// searchError rewords the two errors where search knows better than the rest
// of the CLI.
//
// A 404: the search contract has none — an empty search is a 200, and a team
// you cannot read is dropped rather than refused. So a 404 means the route
// itself is missing, a server from before search, and "that does not exist, or
// you cannot see it" would send the operator hunting for an id they never typed.
//
// A 504: the search was too slow. On staging (2026-10-15) a search of every
// type over every team hit the server's statement timeout, and the API's own
// 503 reached the CLI as an HTML 504 from the hosting platform
// (x-do-orig-status: 503). The same term with --team or --type answered in
// under a second. Asking for less is what the operator can do, so the hint
// says that before "try again".
func searchError(err error, env string) (reworded error) {
	defer func() { reworded = fromServer(err, reworded) }()

	if errors.Is(err, fail.ErrGatewayTimeout) {
		return fail.UsageHint(
			fmt.Sprintf("The %s environment took too long to search all of that (504).", env),
			"Ask for less: narrow it with --team or --type, or use a longer term.",
		)
	}
	if fail.CodeOf(err) != fail.CodeNotFound {
		return err
	}
	return fail.UsageHint(
		fmt.Sprintf("The %s environment does not offer search yet.", env),
		"Until it does, list instead: basa projects list, basa deals list, basa contracts list.",
	)
}

// showHint is the command that opens a hit, built from the first one so it
// can be copied as it stands. --env and --team appear only where they would
// be needed: a flag the operator has never had to type is noise in a hint.
// An environment chosen through BASA_ENV still applies to the copied command,
// so only one typed as --env is repeated.
func showHint(hit client.SearchHit, deps *Deps, severalTeams bool) string {
	group := map[string]string{"project": "projects", "deal": "deals", "contract": "contracts"}[hit.Type]
	if group == "" {
		return ""
	}

	hint := fmt.Sprintf("basa %s show %s", group, hit.ID)
	if deps.EnvFlag != "" {
		hint += " --env " + fail.ShellArg(deps.EnvFlag)
	}
	if severalTeams {
		hint += " --team " + hit.Team
	}
	return hint
}

// teamNamer names a team id from /me. The API answers in ids; an id /me does
// not list — your membership changed between the two requests — still renders,
// as the bare id rather than as nothing.
func teamNamer(teams []client.Team) func(string) string {
	names := make(map[string]string, len(teams))
	for _, t := range teams {
		names[t.ID] = t.Name
	}
	return func(id string) string {
		if name, ok := names[id]; ok {
			return name
		}
		return "team " + id
	}
}

// teamsPhrase names the searched teams in the heading, or counts them once
// listing them would crowd out the line.
func teamsPhrase(names []string) string {
	switch {
	case len(names) == 0:
		return "no teams"
	case len(names) <= 3:
		return strings.Join(names, ", ")
	default:
		return fmt.Sprintf("%d teams", len(names))
	}
}

// unsearchedTypes is "Deals and contracts", the requested types the server
// left out of meta.counts, or "" when it counted every one. Since web PR 705
// the server searches only the types the token can read and drops the rest
// without refusing; a type it did search is counted, even at zero. A nil
// Counts is a server that sent none, so it supports no claim either way.
func unsearchedTypes(requested []string, counts map[string]int) string {
	if counts == nil {
		return ""
	}

	var missing []string
	seen := map[string]bool{}
	for _, t := range requested {
		if _, counted := counts[t]; !counted && !seen[t] {
			seen[t] = true
			missing = append(missing, nounCount(2, t))
		}
	}

	switch len(missing) {
	case 0:
		return ""
	case 1:
		return capitalize(missing[0])
	default:
		return capitalize(strings.Join(missing[:len(missing)-1], ", ") + " and " + missing[len(missing)-1])
	}
}

// searchTally is "87 hits · 3 projects · 72 deals · 12 contracts": the whole
// search, not this page. Types in the order the CLI asks for them, then any
// the server counted that this CLI does not know, so none goes unmentioned.
//
// The cursor paginator has no total, so the hit count is the sum of the
// per-type counts, and with no counts there is no tally at all ("" ) rather
// than a number this page alone cannot support.
func searchTally(meta client.SearchMeta) string {
	if meta.Counts == nil {
		return ""
	}
	total := 0
	for _, n := range meta.Counts {
		total += n
	}
	parts := []string{fmt.Sprintf("%d %s", total, nounCount(total, "hit"))}

	known := map[string]bool{}
	for _, t := range client.SearchTypes {
		known[t] = true
		if n, ok := meta.Counts[t]; ok {
			parts = append(parts, fmt.Sprintf("%d %s", n, nounCount(n, t)))
		}
	}

	var others []string
	for t := range meta.Counts {
		if !known[t] {
			others = append(others, t)
		}
	}
	sort.Strings(others)
	for _, t := range others {
		parts = append(parts, fmt.Sprintf("%d %s", meta.Counts[t], t))
	}

	return strings.Join(parts, " · ")
}

func uniformSearchType(hits []client.SearchHit) bool {
	for _, h := range hits[1:] {
		if h.Type != hits[0].Type {
			return false
		}
	}
	return true
}

func uniformSearchTeam(hits []client.SearchHit) (string, bool) {
	if len(hits) == 0 {
		return "", false
	}
	for _, h := range hits[1:] {
		if h.Team != hits[0].Team {
			return "", false
		}
	}
	return hits[0].Team, true
}

// anySubtitle reports whether any row on the page has a subtitle. A column of
// nothing but dashes says nothing, and costs the title its room.
func anySubtitle(hits []client.SearchHit) bool {
	for _, h := range hits {
		if h.Subtitle != nil && *h.Subtitle != "" {
			return true
		}
	}
	return false
}

// searchStatus is the hit's status label. A live project has none, and an
// em dash says so the way every other absent value in this CLI does.
func searchStatus(hit client.SearchHit) string {
	if hit.Status == nil || hit.Status.Label == "" {
		return "—"
	}
	return hit.Status.Label
}

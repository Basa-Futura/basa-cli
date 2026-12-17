// Package cli assembles the command tree and owns the single place where an
// error becomes a message on stderr plus a process exit code.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/Basa-Futura/basa-cli/internal/commands"
	"github.com/Basa-Futura/basa-cli/internal/config"
	"github.com/Basa-Futura/basa-cli/internal/fail"
	"github.com/Basa-Futura/basa-cli/internal/licenses"
	"github.com/Basa-Futura/basa-cli/internal/output"
	"github.com/Basa-Futura/basa-cli/internal/update"
)

// Stamped at build time via -ldflags.
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// Run builds the command tree, executes it, and returns the process exit code.
// Centralising the error handling here is what keeps every command free of
// exit-code and stderr concerns.
func Run(args []string, stdout, stderr io.Writer) int {
	var (
		asJSON   bool
		envFlag  string
		teamFlag string
		check    *update.Checker
	)

	out := output.New(stdout, stderr, false)
	deps := &commands.Deps{Out: out}

	root := &cobra.Command{
		Use:         "basa",
		Annotations: noConfig(),
		Short:       "Look up Basa projects, deals, and contracts from the terminal",
		Long: `basa is a command-line client for Basa.

It reads the same data you can see in the browser, as you, with the same
permissions. It can do nothing that you could not already do in the web app.

If production is the only Basa you have, there is nothing to set up: run
basa auth login, approve the CLI in your browser, and every command works.
Production's address is built in, so you never type a hostname.

Staff reach more than one environment, so they name the one they mean with
--env or BASA_ENV. basa asks as soon as a second environment is configured —
a tool that quietly assumes production is one typo away from trouble.`,
		Example: `  basa auth login
  basa deals list
  basa auth login --env staging --url https://staging.basa.example
  basa me --env staging --json`,
		SilenceUsage:  true,
		SilenceErrors: true,
		// A bare `basa` should teach rather than fail.
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return cmd.Help()
			}
			return fail.UsageHint(fmt.Sprintf("There is no %q command.", args[0]), "Run: basa --help")
		},
	}

	root.PersistentFlags().BoolVar(&asJSON, "json", false, "Output JSON instead of a table")
	root.PersistentFlags().StringVarP(&envFlag, "env", "e", "", "Which Basa environment to talk to (defaults to production when it is your only one)")
	root.PersistentFlags().StringVarP(&teamFlag, "team", "t", "", "Which team, by name or id (needed if you belong to several)")

	// Flags are parsed before any RunE fires, so fold them into the shared deps
	// at that point rather than threading them through every constructor.
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		out.JSON = asJSON
		deps.EnvFlag = envFlag
		deps.TeamFlag = teamFlag

		// Here rather than before dispatch because only now is the command
		// known, and some commands never check. Any check it starts runs in
		// another process, and nothing waits for it.
		check = startUpdateCheck(cmd, stderr)

		// Configuration is read here, once a command is actually about to run,
		// not before dispatch. Commands that never read it say so with an
		// annotation where they are defined. That keeps a malformed config.json
		// from taking down --help, version, and licenses — and keeps the
		// credential store, whose constructor probes the keyring, from being
		// built for them.
		if cmd.Annotations[annotationNoConfig] != "" {
			return nil
		}

		cfg, err := config.Load()
		if err != nil {
			return fail.UsageHintf(
				"Fix the file in "+config.Dir()+", or move it aside and log in again.",
				"Could not read your basa configuration: %v", err,
			)
		}
		deps.Config = cfg
		return nil
	}

	root.AddCommand(
		commands.NewAuthCmd(deps),
		commands.NewMeCmd(deps),
		commands.NewNotificationsCmd(deps),
		commands.NewProjectsCmd(deps),
		commands.NewDealsCmd(deps),
		commands.NewContractsCmd(deps),
		commands.NewContactsCmd(deps),
		commands.NewTagsCmd(deps),
		commands.NewSearchCmd(deps),
		newUpdateCmd(out),
		newUpdateCheckCmd(),
		newVersionCmd(stdout),
		newLicensesCmd(stdout),
	)

	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetArgs(args)

	err := root.ExecuteContext(context.Background())

	// After the command's own output, success or failure, so the notice is the
	// last thing on stderr rather than interleaved with a table or an error.
	defer printUpdateNotice(check, stderr)

	if err != nil {
		// Cobra validates positional arguments before PersistentPreRun fires, so
		// an Args error arrives here with out.JSON still at its default even
		// though --json was already parsed. Sync it from the flag, or JSON mode
		// gets an empty stdout for exactly the error a script most needs to
		// read.
		out.JSON = asJSON
		out.Error(output.Failure{
			Message:   fail.MessageOf(err),
			Hint:      fail.HintOf(err),
			Reason:    fail.ReasonOf(err),
			RequestID: fail.RequestIDOf(err),
		})
		return fail.CodeOf(err)
	}

	return fail.CodeOK
}

// newLicensesCmd makes the embedded third-party notices reachable from the
// binary itself. THIRD-PARTY-NOTICES.md travels with the source; this travels
// with the download, which is where the MIT and BSD obligations actually bite.
func newLicensesCmd(stdout io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:         "licenses",
		Annotations: noConfig(),
		Short:       "Print third-party licence notices",
		Args:        cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return licenses.WriteTo(stdout)
		},
	}
}

func newVersionCmd(stdout io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:         "version",
		Annotations: noConfig(),
		Short:       "Print the version",
		Run: func(_ *cobra.Command, _ []string) {
			fmt.Fprintf(stdout, "basa %s (commit %s, built %s)\n", Version, Commit, Date)
		},
	}
}

// annotationNoConfig marks a command that never reads configuration, so the
// PersistentPreRun skips loading it. Declared on the command rather than kept
// as a list in Run: a new command that needs configuration gets it by default,
// and one that does not says so where it is defined.
const annotationNoConfig = "basa.config"

func noConfig() map[string]string { return map[string]string{annotationNoConfig: "not-needed"} }

// Main keeps cmd/basa/main.go trivial.
func Main() {
	os.Exit(Run(os.Args[1:], os.Stdout, os.Stderr))
}

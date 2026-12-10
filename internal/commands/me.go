package commands

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Basa-Futura/basa-cli/internal/client"
	"github.com/Basa-Futura/basa-cli/internal/config"
	"github.com/Basa-Futura/basa-cli/internal/fail"
	"github.com/Basa-Futura/basa-cli/internal/output"
)

// Deps is what every command needs: resolved config, a renderer, and the
// environment the operator asked for.
type Deps struct {
	Config   *config.Config
	Out      *output.Writer
	EnvFlag  string
	TeamFlag string
}

// NewMeCmd builds `basa me`.
func NewMeCmd(deps *Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "me",
		Short: "Show your account, teams, and current token",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runMe(cmd.Context(), deps)
		},
	}
}

// runMe backs both `basa me` and `basa auth status` — the same call answers
// "who am I" and "does my token still work".
func runMe(ctx context.Context, deps *Deps) error {
	c, env, err := clientFor(deps)
	if err != nil {
		return err
	}

	if deps.Out.JSON {
		raw, err := c.MeRaw(ctx)
		if err != nil {
			return err
		}
		return deps.Out.Data(raw, nil)
	}

	me, err := c.Me(ctx)
	if err != nil {
		return err
	}

	return deps.Out.Data(nil, func(w io.Writer) error {
		// The server reports the *effective* expiry: the earlier of the token's
		// own expires_at and the global session window. It has to compute that,
		// because Sanctum ANDs the two constraints and either alone can kill a
		// token — so the raw column would say "never" about a token with hours
		// to live. Against a server that does this, the field is populated and
		// the fallback below is the exception.
		//
		// The fallback deliberately claims nothing. Null means "unbounded" only
		// on a server that computes the effective value; one that still reports
		// the raw column returns null for every token it issues, including the
		// eight-hour ones. The client cannot tell those two servers apart from
		// a null, so it says what it actually knows rather than reassuring the
		// operator about a token that dies this afternoon.
		//
		// This is also why no duration is named here. It would restate a server
		// setting the client cannot see, and go quietly wrong the moment it
		// changed.
		expires := "not reported by this server"
		if me.Token.ExpiresAt != nil && *me.Token.ExpiresAt != "" {
			expires = *me.Token.ExpiresAt
		}

		fields := []output.Field{
			{Key: "Environment", Value: env},
			{Key: "Name", Value: me.Name},
			{Key: "Email", Value: me.Email},
			{Key: "User ID", Value: strconv.FormatInt(me.ID, 10)},
		}
		fields = append(fields, teamFields(me.Teams)...)
		fields = append(fields,
			output.Field{Key: "Token", Value: me.Token.Name},
			output.Field{Key: "Token can", Value: abilitiesPhrase(me.Token.Abilities)},
			output.Field{Key: "Expires", Value: expires},
		)

		return deps.Out.Record(output.Record{Fields: fields})
	})
}

// teamFields is the Teams part of `me`. When the server says what each team
// allows (`can`, web PR 708), each team gets its own line with it, since a
// token reaches every team and the role on each decides. The lines after the
// first have no key, so they align under it. A server without `can` keeps the
// teams on one line: it has nothing per team to say.
func teamFields(teams []client.Team) []output.Field {
	if len(teams) == 0 {
		return []output.Field{{Key: "Teams", Value: "none"}}
	}

	perTeam := false
	for _, t := range teams {
		if t.Can != nil {
			perTeam = true
			break
		}
	}

	if !perTeam {
		names := make([]string, 0, len(teams))
		for _, t := range teams {
			names = append(names, fmt.Sprintf("%s (%d)", t.Name, t.ID))
		}
		return []output.Field{{Key: "Teams", Value: strings.Join(names, ", ")}}
	}

	fields := make([]output.Field, 0, len(teams))
	for i, t := range teams {
		can := strings.Join(t.Can, ", ")
		switch {
		case t.Can == nil:
			// Sent for another team but not this one, or not as a list: not
			// known, which is not "nothing".
			can = "not reported"
		case len(t.Can) > 0:
		case t.Disabled:
			can = "nothing: the team is disabled"
		default:
			can = "nothing"
		}

		key := ""
		if i == 0 {
			key = "Teams"
		}
		fields = append(fields, output.Field{Key: key, Value: fmt.Sprintf("%s (%d) · %s", t.Name, t.ID, can)})
	}
	return fields
}

// clientFor resolves the environment and its stored token into a client.
func clientFor(deps *Deps) (*client.Client, string, error) {
	env, environment, err := deps.Config.Resolve(deps.EnvFlag)
	if err != nil {
		return nil, "", fail.Usage(capitalize(err.Error()) + ".")
	}

	token, err := deps.Config.Token(env)
	if err != nil {
		return nil, "", fail.NotLoggedIn(env, envWasNamed(deps))
	}

	return client.New(env, environment.URL, token, envWasNamed(deps)), env, nil
}

// envWasNamed reports whether the operator chose the environment themselves,
// which is exactly whether they used one of the two ways of saying so. Resolve
// chose it for them otherwise, and every "log in again" hint downstream reads
// this to decide whether to mention a flag the operator has never typed.
func envWasNamed(deps *Deps) bool {
	return deps.EnvFlag != "" || os.Getenv(config.EnvVarEnvironment) != ""
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

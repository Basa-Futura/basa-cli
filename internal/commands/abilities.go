package commands

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/Basa-Futura/basa-cli/internal/client"
	"github.com/Basa-Futura/basa-cli/internal/config"
	"github.com/Basa-Futura/basa-cli/internal/fail"
)

// readAbility is the "all reads" shortcut (web PR 705, "R1"). No route checks
// it: a token granted `read` gets the per-resource reads in readAbilities and
// keeps `read` beside them as a marker. Since R1 a CLI login is granted what
// was ticked on the consent page's grid and never `read` itself; a token a
// Basa admin issues with no abilities named still gets it.
const readAbility = "read"

// readAbilities are the reads `read` is granted as (basa-web
// config('api.read_abilities')).
var readAbilities = []string{"contact.read", "deal.read", "project.read", "contract.read", "notification.read", "tag.read"}

// abilitiesPhrase is a token's abilities as `me` shows them. With `read`, the
// reads it was granted as say nothing more and would push the writes off the
// end of the line, so they are folded into it. Without `read`, each read is
// listed, because which ones the token holds is the point.
func abilitiesPhrase(abilities []string) string {
	if !slices.Contains(abilities, readAbility) {
		return strings.Join(abilities, ", ")
	}

	shown := make([]string, 0, len(abilities))
	for _, a := range abilities {
		if !slices.Contains(readAbilities, a) {
			shown = append(shown, a)
		}
	}
	return strings.Join(shown, ", ")
}

// tokenFromEnv says whether the token in use came from BASA_TOKEN rather than
// a stored login. The fix for a token that cannot do something differs: a
// login is redone with `basa auth login`, ticking the box on the consent page,
// while a BASA_TOKEN was made by hand and needs a new one made.
func tokenFromEnv() bool {
	return strings.TrimSpace(os.Getenv(config.EnvVarToken)) != ""
}

// tokenCannot is the refusal for a token that was not granted what a command
// needs (exit 3: the fix is a new token, not an administrator). cannot finishes
// "cannot …". box and row name the tick on the grid that both the CLI consent
// page and the API Tokens screen show: kinds of data down the side (row:
// "Contacts"), View, Add and Edit across the top (box: "Edit"). The consent
// page starts with nothing ticked.
func tokenCannot(env string, named bool, cannot, box, row string) error {
	who, fix := tokenFix(env, named, box, row)
	return &fail.Error{
		Code: fail.CodeAuth,
		Msg:  who + " cannot " + cannot + ".",
		Hint: fix,
	}
}

// tokenFix names the token in use ("Your login to staging", "The token in
// BASA_TOKEN") and how to get one with box ticked on row.
func tokenFix(env string, named bool, box, row string) (who, fix string) {
	if tokenFromEnv() {
		return "The token in " + config.EnvVarToken,
			"Create a token with " + box + " ticked on the " + row + " row in Basa under settings, then API Tokens, and use that instead."
	}

	login := "basa auth login"
	if named {
		login += " --env " + fail.ShellArg(env)
	}
	return fmt.Sprintf("Your login to %s", env),
		"Log in again and tick " + box + " on the " + row + " row: " + login
}

// teamAllows reports whether the team's `can` lists ability, and whether the
// server sent `can` at all (known). Without it, the caller keeps its old
// check: the token's abilities, or the server's 403.
func teamAllows(team client.Team, ability string) (allowed, known bool) {
	if team.Can == nil {
		return false, false
	}
	return slices.Contains(team.Can, ability), true
}

// teamRefusal says why a team's `can` lacks a write. `can` folds four things
// together and /me names no role, so the CLI tells apart what it can see: the
// token (fixed by a new login or token, exit 3), the team's state, and
// otherwise the caller's access on that team, a role or an override, which
// only someone on the team can change (exit 4). doWhat finishes "let you …".
//
// An empty `can` on a team that is not disabled is the one case where both
// may be at fault: a seller-only or locked-out account gets it on every team,
// whatever the token holds. A new login alone cannot fix that, so the access
// is named first, and the token's fix follows when the token lacks it too.
func teamRefusal(env string, named bool, me *client.Me, team client.Team, ability, doWhat, box, row string) error {
	tokenLacks := !slices.Contains(me.Token.Abilities, ability)
	if tokenLacks && len(team.Can) > 0 {
		return tokenCannot(env, named, doWhat, box, row)
	}
	if team.Disabled {
		return fail.Forbidden(
			fmt.Sprintf("%s is disabled, so nothing on it can be changed.", team.Name),
			"Ask a Basa administrator if that is unexpected.",
		)
	}

	hint := fmt.Sprintf("Ask an admin of %s if you need to.", team.Name)
	if tokenLacks {
		who, fix := tokenFix(env, named, box, row)
		hint += "\n" + who + " cannot " + doWhat + " either. " + fix
	}
	return fail.Forbidden(
		fmt.Sprintf("Your access on %s does not let you %s.", team.Name, doWhat),
		hint,
	)
}

// fromServer carries what the server said about a failure — its reason code
// and request id — from the error a command is rewording onto the words it
// chose. The words are for the operator; the reason is what a --json script
// branches on, and the request id is the "Request id:" line support asks for,
// so neither may be lost to the rewording. Error-wording functions defer it
// over their result, so every branch, including ones added later, keeps both.
func fromServer(from error, to error) error {
	var e *fail.Error
	if !errors.As(to, &e) {
		return to
	}
	if e.Reason == "" {
		e.Reason = fail.ReasonOf(from)
	}
	if e.RequestID == "" {
		e.RequestID = fail.RequestIDOf(from)
	}
	return to
}

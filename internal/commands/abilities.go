package commands

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/Basa-Futura/basa-cli/internal/config"
	"github.com/Basa-Futura/basa-cli/internal/fail"
)

// readAbility is what `basa auth login` asks for to read. Since web PR 705
// ("R1") no route checks it: the server grants it as the per-resource reads in
// readAbilities and keeps `read` on the token as a marker, so /me lists both.
const readAbility = "read"

// readAbilities are the reads `read` is granted as (basa-web
// config('api.read_abilities')). A token made on the API Tokens screen can hold
// any of them without `read`.
var readAbilities = []string{"contact.read", "deal.read", "project.read", "contract.read", "notification.read"}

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
// login is redone with `basa auth login`, which approves everything the CLI
// needs, while a BASA_TOKEN was made by hand and needs a new one made.
func tokenFromEnv() bool {
	return strings.TrimSpace(os.Getenv(config.EnvVarToken)) != ""
}

// tokenCannot is the refusal for a token that was not granted what a command
// needs (exit 3: the fix is a new token, not an administrator). cannot finishes
// "cannot …"; tick names the box on the API Tokens screen, a grid of kinds of
// data (rows) by View, Add and Edit (columns), as "View ticked on the Deals
// row".
func tokenCannot(env string, named bool, cannot, tick string) error {
	if tokenFromEnv() {
		return &fail.Error{
			Code: fail.CodeAuth,
			Msg:  "The token in " + config.EnvVarToken + " cannot " + cannot + ".",
			Hint: "Create a token with " + tick + " in Basa under settings, then API Tokens, and use that instead.",
		}
	}

	login := "basa auth login"
	if named {
		login += " --env " + env
	}
	return &fail.Error{
		Code: fail.CodeAuth,
		Msg:  fmt.Sprintf("Your login to %s cannot %s.", env, cannot),
		Hint: "Log in again: " + login,
	}
}

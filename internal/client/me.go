package client

import (
	"context"
	"encoding/json"
)

// Me fetches the authenticated caller.
func (c *Client) Me(ctx context.Context) (*Me, error) {
	var envelope struct {
		Data Me `json:"data"`
	}
	if err := c.get(ctx, "/api/v1/me", &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

// MeRaw fetches the caller as undecoded JSON, so --json can emit the API's own
// shape rather than a re-serialized approximation of it.
func (c *Client) MeRaw(ctx context.Context) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.get(ctx, "/api/v1/me", &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// Me mirrors the fields of GET /api/v1/me that the CLI renders.
//
// Every id in it is an opaque string (API changelog 2026-12-04). Store and
// send them back exactly as received; the integer ids of earlier servers now
// answer 404.
type Me struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Teams []Team `json:"teams"`
	Token struct {
		Name      string   `json:"name"`
		Abilities []string `json:"abilities"`
		ExpiresAt *string  `json:"expires_at"`
	} `json:"token"`
}

type Team struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Personal bool   `json:"personal"`
	Disabled bool   `json:"disabled"`

	// Can is what this request can do on the team, as ability names (web PR
	// 708): the token, the caller's role and overrides, the team's state and
	// the account's buyer gate together. A write is listed only with its
	// read. nil means the server sent no `can` (it predates the field), which
	// is not the same as an empty list, "nothing here".
	Can Abilities `json:"can"`
}

// Abilities is a list of ability names read leniently, as the iOS app reads
// `can` (basa-app-ios #49). It is an open set the CLI only consults, so a
// malformed one must not fail the whole of /me, and with it every command
// that needs a team: a value that is not a list reads as nil, "not sent",
// and entries that are not strings are dropped. A list stays non-nil even
// when nothing in it survives, so [] keeps meaning "nothing here".
type Abilities []string

func (a *Abilities) UnmarshalJSON(raw []byte) error {
	var items []json.RawMessage
	// null, or anything that is not a list, is "not sent", not an error.
	if json.Unmarshal(raw, &items) != nil || items == nil {
		*a = nil
		return nil
	}

	names := make(Abilities, 0, len(items))
	for _, item := range items {
		var name string
		if json.Unmarshal(item, &name) == nil {
			names = append(names, name)
		}
	}
	*a = names
	return nil
}

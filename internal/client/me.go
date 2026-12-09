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
type Me struct {
	ID    int64  `json:"id"`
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
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Personal bool   `json:"personal"`
	Disabled bool   `json:"disabled"`

	// Can is what this request can do on the team, as ability names (web PR
	// 708): the token, the caller's role and overrides, the team's state and
	// the account's buyer gate together. A write is listed only with its
	// read. nil means the server sent no `can` (it predates the field), which
	// is not the same as an empty list, "nothing here".
	Can []string `json:"can"`
}

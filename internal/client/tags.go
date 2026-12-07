package client

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

// Tag is one of a team's tags (web cb7bf3fae). A contact's `tags` holds the
// same entries. Tags and their types are made and renamed in team settings in
// the web app; the API only reads them.
type Tag struct {
	// An opaque id (a Sqid): what the contacts listing's `tag` filter takes.
	// Empty from a server from before tag ids.
	ID string `json:"id"`

	// The tag's type, such as "Region". The listing always sends one; a
	// contact's tag from an older server could be null.
	Type *string `json:"type"`
	Name string  `json:"name"`
}

type TagPage struct {
	Tags []Tag
	Meta PageMeta
}

// TagFilters are the query parameters the tags listing takes: paging only.
// Pointers, for the reason ContactFilters gives.
type TagFilters struct {
	Limit *int
	Page  *int
}

func (f TagFilters) query() url.Values {
	q := url.Values{}
	if f.Limit != nil {
		q.Set("per_page", strconv.Itoa(*f.Limit))
	}
	if f.Page != nil {
		q.Set("page", strconv.Itoa(*f.Page))
	}
	return q
}

// Tags lists a team's tags, by type and then name.
func (c *Client) Tags(ctx context.Context, teamID string, filters TagFilters) (*TagPage, error) {
	var envelope struct {
		Data []Tag    `json:"data"`
		Meta PageMeta `json:"meta"`
	}
	if err := c.get(ctx, c.tagsPath(teamID, filters), &envelope); err != nil {
		return nil, err
	}
	return &TagPage{Tags: envelope.Data, Meta: envelope.Meta}, nil
}

func (c *Client) TagsRaw(ctx context.Context, teamID string, filters TagFilters) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.get(ctx, c.tagsPath(teamID, filters), &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (c *Client) tagsPath(teamID string, filters TagFilters) string {
	path := "/api/v1/teams/" + url.PathEscape(teamID) + "/tags"
	if q := filters.query(); len(q) > 0 {
		path += "?" + q.Encode()
	}
	return path
}

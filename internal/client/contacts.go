package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/Basa-Futura/basa-cli/internal/fail"
)

// Contact is one entry in a team's contact list — the web's Talent Network —
// shown the way THIS team sees the seller: the name, email, socials, tags and
// notes are this team's, never another buyer's view of the same person.
//
// What is absent is absent on purpose: phone, photo, rates and deal history
// are not published (rates and history are deal data, and belong to /deals).
type Contact struct {
	// The contacts row, not the seller: a seller is a contact of many teams,
	// and this id names the row that belongs to this one. It is what
	// `contacts show` takes, and it means nothing under another team.
	ID string `json:"id"`

	// This team's override when it set one, else the seller account's. Null
	// only when neither has a value.
	Name  *string `json:"name"`
	Email *string `json:"email"`

	// In the order the team stored them; empty when it keeps none.
	Platforms []ContactPlatform `json:"platforms"`

	// This team's tags only, ordered by type then name. Each is the same entry
	// as GET /teams/{team}/tags gives, id included (web cb7bf3fae).
	Tags []Tag `json:"tags"`

	UpdatedAt *string `json:"updated_at"`

	// Notes is this team's free-text note. Only `show` sends it; on a listing
	// it is always nil, which is not the same as "no notes".
	Notes *string `json:"notes"`
}

type ContactPlatform struct {
	// The canonical platform key ("instagram"), or the key as stored when it
	// is not one the server recognises.
	Platform  string  `json:"platform"`
	Handle    *string `json:"handle"`
	Followers *int64  `json:"followers"`
	// A string because the team types it in. By convention it is a whole
	// percent ("3.1" means 3.1%), and the web shows it with a % appended.
	EngagementRate *string `json:"engagement_rate"`
	Preferred      bool    `json:"preferred"`
}

type ContactPage struct {
	Contacts []Contact
	Meta     PageMeta
}

// ContactFilters are the query parameters the contacts listing takes. As
// everywhere else, nothing is validated here; the server's 422 names the
// problem.
type ContactFilters struct {
	// Search and Project are plain strings, sent only when non-empty — see
	// ProjectFilters.Search.
	Search  string
	Project string

	// Tags are tag ids, sent comma-separated as `tag` when there are any. The
	// server checks them: at most 20, each one of the team's.
	Tags []string

	// Pointers: sent whenever the flag was typed, even empty, so the server
	// answers an invalid value instead of it being dropped. See
	// NotificationFilters.Read.
	SortBy    *string
	SortOrder *string
	Limit     *int

	// See DealFilters.Cursor.
	Cursor string
}

func (f ContactFilters) query() url.Values {
	q := url.Values{}
	if f.Search != "" {
		q.Set("search", f.Search)
	}
	if f.Project != "" {
		q.Set("project", f.Project)
	}
	if len(f.Tags) > 0 {
		q.Set("tag", strings.Join(f.Tags, ","))
	}
	if f.SortBy != nil {
		q.Set("sort_by", *f.SortBy)
	}
	if f.SortOrder != nil {
		q.Set("sort_order", *f.SortOrder)
	}
	pageQuery(q, f.Limit, f.Cursor)
	return q
}

func (c *Client) Contacts(ctx context.Context, teamID string, filters ContactFilters) (*ContactPage, error) {
	var envelope struct {
		Data []Contact `json:"data"`
		Meta PageMeta  `json:"meta"`
	}
	if err := c.get(ctx, c.contactsPath(teamID, filters), &envelope); err != nil {
		return nil, err
	}
	return &ContactPage{Contacts: envelope.Data, Meta: envelope.Meta}, nil
}

func (c *Client) ContactsRaw(ctx context.Context, teamID string, filters ContactFilters) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.get(ctx, c.contactsPath(teamID, filters), &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (c *Client) Contact(ctx context.Context, teamID string, id string) (*Contact, error) {
	var envelope struct {
		Data Contact `json:"data"`
	}
	if err := c.get(ctx, c.contactPath(teamID, id), &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

func (c *Client) ContactRaw(ctx context.Context, teamID string, id string) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.get(ctx, c.contactPath(teamID, id), &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// ContactVersion reads a contact and returns only its ETag: the version an
// edit must name in If-Match. It is "" when the server sent none, which means
// a server from before the API's first write (web PR 687), where the PATCH
// route does not exist.
func (c *Client) ContactVersion(ctx context.Context, teamID string, id string) (string, error) {
	r, err := c.do(ctx, http.MethodGet, c.contactPath(teamID, id), nil, nil)
	if err != nil {
		return "", err
	}
	return r.header.Get("ETag"), nil
}

// ContactUpdate is the body of a contact edit, keyed by API field (name,
// email, notes). Only the keys present are sent, so a field not given is left
// alone. A nil value is sent as JSON null, which clears the team's value: for
// name and email, the person's own account value then shows again.
type ContactUpdate map[string]*string

// UpdateContact edits this team's view of a contact. version is the ETag a
// read returned, sent back exactly as received: a weak W/"…" form included,
// since a compressing proxy may have weakened it and the server accepts it.
//
// The server answers 200 with the contact as it now stands, including when
// the edit was already in place. A 412 (fail.ErrStaleVersion) means someone
// else changed the contact after the read, and nothing was written.
func (c *Client) UpdateContact(ctx context.Context, teamID string, id, version string, fields ContactUpdate) (*Contact, error) {
	body, err := c.updateContact(ctx, teamID, id, version, fields)
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Data Contact `json:"data"`
	}
	if err := decode(body, &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

// UpdateContactRaw is UpdateContact for --json: the server's reply, undecoded.
func (c *Client) UpdateContactRaw(ctx context.Context, teamID string, id, version string, fields ContactUpdate) (json.RawMessage, error) {
	body, err := c.updateContact(ctx, teamID, id, version, fields)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := decode(body, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (c *Client) updateContact(ctx context.Context, teamID string, id, version string, fields ContactUpdate) ([]byte, error) {
	payload, err := json.Marshal(fields)
	if err != nil {
		return nil, fail.Usagef("Could not build the request: %v", err)
	}
	header := http.Header{}
	header.Set("If-Match", version)

	r, err := c.do(ctx, http.MethodPatch, c.contactPath(teamID, id), payload, header)
	if err != nil {
		return nil, err
	}
	return r.body, nil
}

// SetContactTags sets which of the team's tags a contact carries, as a whole
// set (web C5): tags left out are taken off, none takes them all off. ids are
// tag ids as the API prints them. version, when not "", goes in If-Match, so
// a set worked out from a read is refused (412, fail.ErrStaleVersion) if the
// contact changed since; "" sends none, for a set that stands on its own.
// The answer is the contact as it now stands.
func (c *Client) SetContactTags(ctx context.Context, teamID, id, version string, ids []string) (*Contact, error) {
	body, err := c.setContactTags(ctx, teamID, id, version, ids)
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Data Contact `json:"data"`
	}
	if err := decode(body, &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

// SetContactTagsRaw is SetContactTags for --json.
func (c *Client) SetContactTagsRaw(ctx context.Context, teamID, id, version string, ids []string) (json.RawMessage, error) {
	body, err := c.setContactTags(ctx, teamID, id, version, ids)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := decode(body, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (c *Client) setContactTags(ctx context.Context, teamID, id, version string, ids []string) ([]byte, error) {
	if ids == nil {
		// `tags` must be a list: [] takes every tag off, and anything else,
		// null or an object, is a 422 (changelog 2026-12-14).
		ids = []string{}
	}
	payload, err := json.Marshal(struct {
		Tags []string `json:"tags"`
	}{ids})
	if err != nil {
		return nil, fail.Usagef("Could not build the request: %v", err)
	}
	var header http.Header
	if version != "" {
		header = http.Header{}
		header.Set("If-Match", version)
	}
	r, err := c.do(ctx, http.MethodPut, c.contactPath(teamID, id)+"/tags", payload, header)
	if err != nil {
		return nil, err
	}
	return r.body, nil
}

// ContactWithVersion reads a contact with its ETag, for a write worked out
// from what was read. The version is "" when the server sent none.
func (c *Client) ContactWithVersion(ctx context.Context, teamID, id string) (*Contact, string, error) {
	r, err := c.do(ctx, http.MethodGet, c.contactPath(teamID, id), nil, nil)
	if err != nil {
		return nil, "", err
	}
	var envelope struct {
		Data Contact `json:"data"`
	}
	if err := decode(r.body, &envelope); err != nil {
		return nil, "", err
	}
	return &envelope.Data, r.header.Get("ETag"), nil
}

// ContactAdd is the body of a network add, keyed by API field (name, email,
// platform, handle). Only the keys present are sent: what is missing or wrong
// is the server's 422 to name, as with every other input this CLI forwards.
type ContactAdd map[string]string

// AddContact adds a creator to the team's contact list. created is true for a
// 201, when this call added them. The team and the creator are the key, so
// adding someone already on the list is a 200 with the contact as it is:
// nothing sent was applied, not even the name or handle.
func (c *Client) AddContact(ctx context.Context, teamID string, fields ContactAdd) (ct *Contact, created bool, err error) {
	r, err := c.addContact(ctx, teamID, fields)
	if err != nil {
		return nil, false, err
	}
	var envelope struct {
		Data Contact `json:"data"`
	}
	if err := decode(r.body, &envelope); err != nil {
		return nil, false, err
	}
	return &envelope.Data, r.status == http.StatusCreated, nil
}

// AddContactRaw is AddContact for --json: the server's reply, undecoded.
func (c *Client) AddContactRaw(ctx context.Context, teamID string, fields ContactAdd) (raw json.RawMessage, created bool, err error) {
	r, err := c.addContact(ctx, teamID, fields)
	if err != nil {
		return nil, false, err
	}
	if err := decode(r.body, &raw); err != nil {
		return nil, false, err
	}
	return raw, r.status == http.StatusCreated, nil
}

// addContact sends no If-Match: an add names a target state, so there is no
// version to name, and the server ignores one.
func (c *Client) addContact(ctx context.Context, teamID string, fields ContactAdd) (*reply, error) {
	payload, err := json.Marshal(fields)
	if err != nil {
		return nil, fail.Usagef("Could not build the request: %v", err)
	}
	return c.do(ctx, http.MethodPost, "/api/v1/teams/"+url.PathEscape(teamID)+"/contacts", payload, nil)
}

// DeleteContact takes a creator off the team's contact list (web #2311, plan
// C3). The server answers 204 with no body. The id ends there: from then on it
// is a 404, a repeat included, and adding the creator again gives a new one.
// No If-Match: the removal names no version.
func (c *Client) DeleteContact(ctx context.Context, teamID string, id string) error {
	_, err := c.do(ctx, http.MethodDelete, c.contactPath(teamID, id), nil, nil)
	return err
}

func (c *Client) contactsPath(teamID string, filters ContactFilters) string {
	path := "/api/v1/teams/" + url.PathEscape(teamID) + "/contacts"
	if q := filters.query(); len(q) > 0 {
		path += "?" + q.Encode()
	}
	return path
}

// contactPath escapes the id rather than validating it, as projectPath does.
// Note the refusals run the other way round from projects: the server checks
// the path team first, so another team's contact, a made-up id and garbage are
// all the same 404, and a 403 only ever means a contact on THIS team that you
// are refused.
func (c *Client) contactPath(teamID string, id string) string {
	return "/api/v1/teams/" + url.PathEscape(teamID) + "/contacts/" + url.PathEscape(id)
}

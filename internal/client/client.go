// Package client is a thin HTTP client for the Basa /api/v1 surface.
//
// It knows how to send a bearer token and how to turn an HTTP status into the
// CLI's error contract. It holds no domain logic — every response is handed
// back as decoded JSON for a command to render.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Basa-Futura/basa-cli/internal/fail"
)

// Client talks to one Basa environment.
type Client struct {
	baseURL string
	token   string
	env     string

	// envNamed records whether the operator chose this environment themselves,
	// so a 401 can phrase its "log in again" hint the way they invoked us —
	// with a flag only if they used one.
	envNamed bool

	http *http.Client
}

func New(env, baseURL, token string, envNamed bool) *Client {
	return &Client{
		baseURL:  strings.TrimRight(baseURL, "/"),
		token:    token,
		env:      env,
		envNamed: envNamed,
		http:     &http.Client{Timeout: 30 * time.Second},
	}
}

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
}

// --- deals -----------------------------------------------------------------

// Deal mirrors the fields of the deals endpoints that the CLI renders.
type Deal struct {
	ID string `json:"id"`
	// Stage is the coarse pipeline position: outreach, negotiation,
	// contracting, execution. It is what --stage filters on.
	Stage *struct {
		Slug  string `json:"slug"`
		Label string `json:"label"`
	} `json:"stage"`
	// Status is the finer lifecycle the web UI shows, derived server-side from
	// contracts, responses and negotiations. It is NOT the same thing as Stage,
	// and it is the one to read when the question is "what does my colleague
	// see in the browser": before the API exposed it, `deals list` and the web
	// gave different answers about the same deal.
	Status *struct {
		Slug  string `json:"slug"`
		Label string `json:"label"`
	} `json:"status"`
	Project *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"project"`
	Brand *struct {
		Name string `json:"name"`
	} `json:"brand"`
	Role *struct {
		Name string `json:"name"`
	} `json:"role"`
	Counterparty *struct {
		Name string `json:"name"`
		// The creator's contact id on this team: what `contacts show` and
		// `deals list --contact` take. Null when the creator is not one of the
		// team's contacts, or the caller cannot see the team's contacts.
		ContactID *string `json:"contact_id"`
	} `json:"counterparty"`
	AssignedTo *string `json:"assigned_to"`
	SentAt     *string `json:"sent_at"`
	UpdatedAt  *string `json:"updated_at"`
}

// DealPage is one page of deals plus the paginator metadata, so the CLI can
// tell the operator when there is more than they are seeing.
type DealPage struct {
	Deals []Deal
	Meta  PageMeta
}

type PageMeta struct {
	CurrentPage int `json:"current_page"`
	LastPage    int `json:"last_page"`
	PerPage     int `json:"per_page"`
	Total       int `json:"total"`
}

// DealFilters are the query parameters the deals listing accepts.
type DealFilters struct {
	Stage   string
	Project string
	// Contact is a contact id from `contacts list`, or a deal's
	// counterparty.contact_id, in either UUID form. Forwarded as typed: the
	// server answers an id that is not one of the team's contacts with a 422,
	// and a caller without access to the team's contacts with a 403.
	Contact string
	// Limit is a POINTER so that "the flag was not given" and "the flag was
	// given the value 0" stay distinguishable. They are not the same request:
	// omitting it means "let the server choose", while `--limit 0` is an
	// operator asking for a page size the server rejects with its 1-100
	// message. Collapsing the two returned a default page and reported it as
	// success -- the same defect ProjectFilters.Archived describes.
	Limit *int
	// Page is the paginator page to fetch. Zero means the server's first, and
	// only the page-walking helpers ever set it.
	Page int
}

func (f DealFilters) query() url.Values {
	q := url.Values{}
	if f.Stage != "" {
		q.Set("stage", f.Stage)
	}
	if f.Project != "" {
		q.Set("project", f.Project)
	}
	if f.Contact != "" {
		q.Set("contact", f.Contact)
	}
	if f.Page > 0 {
		q.Set("page", strconv.Itoa(f.Page))
	}
	// Any value the operator actually typed is forwarded, 0 and negatives
	// included: the server's own 1-100 message is the right answer to an
	// invalid page size, and dropping it here returned a default page and
	// looked like success.
	if f.Limit != nil {
		q.Set("per_page", strconv.Itoa(*f.Limit))
	}
	return q
}

func (c *Client) Deals(ctx context.Context, teamID int64, filters DealFilters) (*DealPage, error) {
	var envelope struct {
		Data []Deal   `json:"data"`
		Meta PageMeta `json:"meta"`
	}
	if err := c.get(ctx, c.dealsPath(teamID, filters), &envelope); err != nil {
		return nil, err
	}
	return &DealPage{Deals: envelope.Data, Meta: envelope.Meta}, nil
}

// DealsRaw returns the listing undecoded, so --json emits the API's own shape
// including its paginator links rather than a re-serialized approximation.
func (c *Client) DealsRaw(ctx context.Context, teamID int64, filters DealFilters) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.get(ctx, c.dealsPath(teamID, filters), &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// maxPageSize is the largest page the server will serve. Restated here for the
// same reason the --limit help text restates it: --all should cost a team with
// many deals as few requests as possible against the rate limit, and the
// server rejects anything larger with a 422 the client surfaces, so a wrong
// number here fails loudly rather than silently.
const maxPageSize = 100

// eachDealsPage fetches every page of a listing in order and hands each raw
// body to visit. The first page's paginator metadata decides how many follow.
func (c *Client) eachDealsPage(ctx context.Context, teamID int64, filters DealFilters, visit func(body []byte) error) error {
	pageSize := maxPageSize
	filters.Limit = &pageSize
	for page := 1; ; page++ {
		filters.Page = page

		var raw json.RawMessage
		if err := c.get(ctx, c.dealsPath(teamID, filters), &raw); err != nil {
			return err
		}
		var envelope struct {
			Meta PageMeta `json:"meta"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return fail.Wrap(fail.CodeUsage, "The server sent a response this version of basa could not read.", err)
		}
		if err := visit(raw); err != nil {
			return err
		}
		if page >= envelope.Meta.LastPage {
			return nil
		}
	}
}

// DealsAll returns every deal the filters match, across all pages. The
// paginator metadata is rewritten to describe the combined result, because
// that is what the caller is now holding.
func (c *Client) DealsAll(ctx context.Context, teamID int64, filters DealFilters) (*DealPage, error) {
	all := &DealPage{Deals: []Deal{}}
	err := c.eachDealsPage(ctx, teamID, filters, func(body []byte) error {
		var envelope struct {
			Data []Deal `json:"data"`
		}
		if err := json.Unmarshal(body, &envelope); err != nil {
			return fail.Wrap(fail.CodeUsage, "The server sent a response this version of basa could not read.", err)
		}
		all.Deals = append(all.Deals, envelope.Data...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	all.Meta = PageMeta{CurrentPage: 1, LastPage: 1, PerPage: len(all.Deals), Total: len(all.Deals)}
	return all, nil
}

// DealsAllRaw is DealsAll for --json: every page's items spliced into one
// envelope, each item byte-for-byte as the server sent it, so a field this
// version knows nothing about still reaches the caller.
func (c *Client) DealsAllRaw(ctx context.Context, teamID int64, filters DealFilters) (json.RawMessage, error) {
	items := []json.RawMessage{}
	err := c.eachDealsPage(ctx, teamID, filters, func(body []byte) error {
		var envelope struct {
			Data []json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(body, &envelope); err != nil {
			return fail.Wrap(fail.CodeUsage, "The server sent a response this version of basa could not read.", err)
		}
		items = append(items, envelope.Data...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	out, err := json.Marshal(struct {
		Data []json.RawMessage `json:"data"`
		Meta PageMeta          `json:"meta"`
	}{items, PageMeta{CurrentPage: 1, LastPage: 1, PerPage: len(items), Total: len(items)}})
	if err != nil {
		return nil, fail.Wrap(fail.CodeUsage, "Could not assemble the combined listing.", err)
	}
	return out, nil
}

func (c *Client) Deal(ctx context.Context, teamID int64, id string) (*Deal, error) {
	var envelope struct {
		Data Deal `json:"data"`
	}
	if err := c.get(ctx, c.dealPath(teamID, id), &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

func (c *Client) DealRaw(ctx context.Context, teamID int64, id string) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.get(ctx, c.dealPath(teamID, id), &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (c *Client) dealsPath(teamID int64, filters DealFilters) string {
	path := fmt.Sprintf("/api/v1/teams/%d/deals", teamID)
	if q := filters.query(); len(q) > 0 {
		path += "?" + q.Encode()
	}
	return path
}

func (c *Client) dealPath(teamID int64, id string) string {
	// The id is a Sqid from our own API, but escape it anyway rather than
	// trusting the shape of a value that arrived on the command line.
	return fmt.Sprintf("/api/v1/teams/%d/deals/%s", teamID, url.PathEscape(id))
}

// --- contracts -------------------------------------------------------------

// Contract mirrors the fields of the contracts endpoints that the CLI renders.
type Contract struct {
	ID     string  `json:"id"`
	Name   *string `json:"name"`
	Status *struct {
		Slug  string `json:"slug"`
		Label string `json:"label"`
	} `json:"status"`
	Sequence int `json:"sequence"`
	// Null for a standalone contract, which has no deal at all.
	Deal *struct {
		ID string `json:"id"`
	} `json:"deal"`
	SenderTeam *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"sender_team"`
	Recipient  *string `json:"recipient"`
	SignedAt   *string `json:"signed_at"`
	DeclinedAt *string `json:"declined_at"`
	UpdatedAt  *string `json:"updated_at"`
}

type ContractPage struct {
	Contracts []Contract
	Meta      PageMeta
}

// ContractFilters are the query parameters the contracts listing accepts.
type ContractFilters struct {
	Status string
	// Pointer: see DealFilters.Limit.
	Limit *int
}

func (f ContractFilters) query() url.Values {
	q := url.Values{}
	if f.Status != "" {
		q.Set("status", f.Status)
	}
	// Pointer for the same reason as DealFilters: an out-of-range value, 0
	// included, is the operator asking for something invalid, and the server
	// owns that message.
	if f.Limit != nil {
		q.Set("per_page", strconv.Itoa(*f.Limit))
	}
	return q
}

func (c *Client) Contracts(ctx context.Context, teamID int64, filters ContractFilters) (*ContractPage, error) {
	var envelope struct {
		Data []Contract `json:"data"`
		Meta PageMeta   `json:"meta"`
	}
	if err := c.get(ctx, c.contractsPath(teamID, filters), &envelope); err != nil {
		return nil, err
	}
	return &ContractPage{Contracts: envelope.Data, Meta: envelope.Meta}, nil
}

func (c *Client) ContractsRaw(ctx context.Context, teamID int64, filters ContractFilters) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.get(ctx, c.contractsPath(teamID, filters), &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (c *Client) Contract(ctx context.Context, teamID int64, id string) (*Contract, error) {
	var envelope struct {
		Data Contract `json:"data"`
	}
	if err := c.get(ctx, c.contractPath(teamID, id), &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

func (c *Client) ContractRaw(ctx context.Context, teamID int64, id string) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.get(ctx, c.contractPath(teamID, id), &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (c *Client) contractsPath(teamID int64, filters ContractFilters) string {
	path := fmt.Sprintf("/api/v1/teams/%d/contracts", teamID)
	if q := filters.query(); len(q) > 0 {
		path += "?" + q.Encode()
	}
	return path
}

func (c *Client) contractPath(teamID int64, id string) string {
	return fmt.Sprintf("/api/v1/teams/%d/contracts/%s", teamID, url.PathEscape(id))
}

// --- projects --------------------------------------------------------------

// Project mirrors the fields of the projects endpoints that the CLI renders.
type Project struct {
	// A UUID, not a Sqid: `projects.id` is a uuid column, so unlike a deal or
	// a contract id this is 36 characters and already opaque. It is also the
	// value `deals list --project` takes.
	ID   string `json:"id"`
	Name string `json:"name"`
	// The buyer-set name talent sees on the outreach surface, distinct from the
	// internal Name and frequently null.
	ExternalName *string `json:"external_name"`
	// May name a client owned by another team — a declared exception the web
	// makes too, so the API does and this renders it.
	Brand *struct {
		Name string `json:"name"`
	} `json:"brand"`
	Archived bool    `json:"archived"`
	Type     *string `json:"type"`
	// Whether talent must clear the outreach gate — usually an NDA, but the
	// platform no longer presumes it — before campaign details are disclosed.
	// Renamed from `nda_required` by basa-web PR #424; a plain bool because the
	// API always emits it, and a known false has to render "no" rather than the
	// em dash that stands for absent data.
	OutreachGateRequired bool    `json:"outreach_gate_required"`
	CreatedAt            *string `json:"created_at"`
	UpdatedAt            *string `json:"updated_at"`
}

type ProjectPage struct {
	Projects []Project
	Meta     PageMeta
}

// ProjectFilters are the query parameters the projects listing accepts.
type ProjectFilters struct {
	// Archived is forwarded verbatim rather than modelled as a bool, because
	// the server's parameter is a tri-state: absent or "false" is active only,
	// "true" is archived only, "all" is both. A bool cannot say three things,
	// and the server already owns the message for anything else ("archived
	// must be one of: true, false, all.").
	//
	// It is a POINTER so that "the flag was not given" and "the flag was given
	// an empty value" stay distinguishable. They are not the same request: the
	// first is the server's active-only default, while `--archived=` — which a
	// shell writes whenever an interpolated variable is empty — is an operator
	// asking for something invalid, and the server answers it with a 422 naming
	// the valid values. Collapsing the two returned an active-only page and
	// looked like success. Limit carries the same shape, for the same reason.
	Archived *string
	Search   string
	// Pointer: see DealFilters.Limit.
	Limit *int
}

func (f ProjectFilters) query() url.Values {
	q := url.Values{}
	if f.Archived != nil {
		q.Set("archived", *f.Archived)
	}
	// Search stays a plain string: unlike archived, an empty value and an
	// absent one are the same request. `search=` passes the server's
	// `max:255` rule and filters nothing, which is exactly what omitting it
	// does, so there is no message being swallowed here and nothing to carry.
	if f.Search != "" {
		q.Set("search", f.Search)
	}
	// Pointer for the same reason as DealFilters: an out-of-range value, 0
	// included, is the operator asking for something invalid, and the server
	// owns that message.
	if f.Limit != nil {
		q.Set("per_page", strconv.Itoa(*f.Limit))
	}
	return q
}

func (c *Client) Projects(ctx context.Context, teamID int64, filters ProjectFilters) (*ProjectPage, error) {
	var envelope struct {
		Data []Project `json:"data"`
		Meta PageMeta  `json:"meta"`
	}
	if err := c.get(ctx, c.projectsPath(teamID, filters), &envelope); err != nil {
		return nil, err
	}
	return &ProjectPage{Projects: envelope.Data, Meta: envelope.Meta}, nil
}

func (c *Client) ProjectsRaw(ctx context.Context, teamID int64, filters ProjectFilters) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.get(ctx, c.projectsPath(teamID, filters), &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (c *Client) Project(ctx context.Context, teamID int64, id string) (*Project, error) {
	var envelope struct {
		Data Project `json:"data"`
	}
	if err := c.get(ctx, c.projectPath(teamID, id), &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

func (c *Client) ProjectRaw(ctx context.Context, teamID int64, id string) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.get(ctx, c.projectPath(teamID, id), &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (c *Client) projectsPath(teamID int64, filters ProjectFilters) string {
	path := fmt.Sprintf("/api/v1/teams/%d/projects", teamID)
	if q := filters.query(); len(q) > 0 {
		path += "?" + q.Encode()
	}
	return path
}

// projectPath escapes the id rather than validating its shape. The server
// accepts either the long UUID its own responses carry or the short form the
// web's URLs use, and answers anything that cannot name a project with a 404 —
// so a client-side well-formedness check would only duplicate a server rule
// and risk disagreeing with it.
func (c *Client) projectPath(teamID int64, id string) string {
	return fmt.Sprintf("/api/v1/teams/%d/projects/%s", teamID, url.PathEscape(id))
}

// --- contacts --------------------------------------------------------------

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

	// This team's tags only, ordered by type then name. Names, not ids.
	Tags []struct {
		Type *string `json:"type"`
		Name string  `json:"name"`
	} `json:"tags"`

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

	// Pointers: sent whenever the flag was typed, even empty, so the server
	// answers an invalid value instead of it being dropped. See
	// NotificationFilters.Read.
	SortBy    *string
	SortOrder *string
	Limit     *int
	Page      *int
}

func (f ContactFilters) query() url.Values {
	q := url.Values{}
	if f.Search != "" {
		q.Set("search", f.Search)
	}
	if f.Project != "" {
		q.Set("project", f.Project)
	}
	if f.SortBy != nil {
		q.Set("sort_by", *f.SortBy)
	}
	if f.SortOrder != nil {
		q.Set("sort_order", *f.SortOrder)
	}
	if f.Limit != nil {
		q.Set("per_page", strconv.Itoa(*f.Limit))
	}
	if f.Page != nil {
		q.Set("page", strconv.Itoa(*f.Page))
	}
	return q
}

func (c *Client) Contacts(ctx context.Context, teamID int64, filters ContactFilters) (*ContactPage, error) {
	var envelope struct {
		Data []Contact `json:"data"`
		Meta PageMeta  `json:"meta"`
	}
	if err := c.get(ctx, c.contactsPath(teamID, filters), &envelope); err != nil {
		return nil, err
	}
	return &ContactPage{Contacts: envelope.Data, Meta: envelope.Meta}, nil
}

func (c *Client) ContactsRaw(ctx context.Context, teamID int64, filters ContactFilters) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.get(ctx, c.contactsPath(teamID, filters), &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (c *Client) Contact(ctx context.Context, teamID int64, id string) (*Contact, error) {
	var envelope struct {
		Data Contact `json:"data"`
	}
	if err := c.get(ctx, c.contactPath(teamID, id), &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

func (c *Client) ContactRaw(ctx context.Context, teamID int64, id string) (json.RawMessage, error) {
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
func (c *Client) ContactVersion(ctx context.Context, teamID int64, id string) (string, error) {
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
func (c *Client) UpdateContact(ctx context.Context, teamID int64, id, version string, fields ContactUpdate) (*Contact, error) {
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
func (c *Client) UpdateContactRaw(ctx context.Context, teamID int64, id, version string, fields ContactUpdate) (json.RawMessage, error) {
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

func (c *Client) updateContact(ctx context.Context, teamID int64, id, version string, fields ContactUpdate) ([]byte, error) {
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

// ContactAdd is the body of a network add, keyed by API field (name, email,
// platform, handle). Only the keys present are sent: what is missing or wrong
// is the server's 422 to name, as with every other input this CLI forwards.
type ContactAdd map[string]string

// AddContact adds a creator to the team's contact list. created is true for a
// 201, when this call added them. The team and the creator are the key, so
// adding someone already on the list is a 200 with the contact as it is:
// nothing sent was applied, not even the name or handle.
func (c *Client) AddContact(ctx context.Context, teamID int64, fields ContactAdd) (ct *Contact, created bool, err error) {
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
func (c *Client) AddContactRaw(ctx context.Context, teamID int64, fields ContactAdd) (raw json.RawMessage, created bool, err error) {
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
func (c *Client) addContact(ctx context.Context, teamID int64, fields ContactAdd) (*reply, error) {
	payload, err := json.Marshal(fields)
	if err != nil {
		return nil, fail.Usagef("Could not build the request: %v", err)
	}
	return c.do(ctx, http.MethodPost, fmt.Sprintf("/api/v1/teams/%d/contacts", teamID), payload, nil)
}

func (c *Client) contactsPath(teamID int64, filters ContactFilters) string {
	path := fmt.Sprintf("/api/v1/teams/%d/contacts", teamID)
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
func (c *Client) contactPath(teamID int64, id string) string {
	return fmt.Sprintf("/api/v1/teams/%d/contacts/%s", teamID, url.PathEscape(id))
}

// --- notifications ---------------------------------------------------------

// Notification is one entry in the caller's own feed.
//
// Note what is NOT here, because its absence is a server decision rather than
// an oversight in this struct: there is no deal, contract or project id. The
// API deliberately publishes only the pre-rendered `message` out of the row's
// free-form `data` column, so there is nothing to link a notification back to
// what it is about. Adding fields here cannot conjure them.
type Notification struct {
	// A UUID, like a project's and for the same reason: `notifications.id` is a
	// uuid column, already opaque, so it is not behind a Sqid. Both the long
	// form and the short one name the same row on the way back in.
	ID string `json:"id"`

	// A namespace-free discriminator derived from the notification class —
	// `deal_assigned`, `contract_signed`. Switch on it; do not parse it. The
	// server derives it from a class basename, so the shape is stable but the
	// namespace it came from is not part of the contract.
	Type *string `json:"type"`

	// The already-translated sentence the web shows this same user. It is the
	// only thing taken out of the row's `data`, and it can be null.
	Message *string `json:"message"`

	Read      bool    `json:"read"`
	ReadAt    *string `json:"read_at"`
	CreatedAt *string `json:"created_at"`
}

type NotificationPage struct {
	Notifications []Notification
	Meta          PageMeta
}

// NotificationFilters are the query parameters the notifications listing takes.
type NotificationFilters struct {
	// Read is forwarded verbatim rather than modelled as a bool, because the
	// server's parameter is a tri-state: absent or "false" is unread only,
	// "true" is read only, "all" is both. Same shape as ProjectFilters.Archived
	// and a pointer for the same reason — "not given" and "given empty" are
	// different requests, and the server owns the message for the second.
	Read *string

	// SortOrder is "asc" or "desc" over created_at. There is no sort_by: a
	// notification has no name to sort by and no status that outranks its
	// arrival time, so the server offers only the one ordering and a flip.
	// Pointer for the same reason as Read.
	SortOrder *string

	// Pointer: see DealFilters.Limit.
	Limit *int
}

func (f NotificationFilters) query() url.Values {
	q := url.Values{}
	if f.Read != nil {
		q.Set("read", *f.Read)
	}
	if f.SortOrder != nil {
		q.Set("sort_order", *f.SortOrder)
	}
	if f.Limit != nil {
		q.Set("per_page", strconv.Itoa(*f.Limit))
	}
	return q
}

func (c *Client) Notifications(ctx context.Context, filters NotificationFilters) (*NotificationPage, error) {
	var envelope struct {
		Data []Notification `json:"data"`
		Meta PageMeta       `json:"meta"`
	}
	if err := c.get(ctx, c.notificationsPath(filters), &envelope); err != nil {
		return nil, err
	}
	return &NotificationPage{Notifications: envelope.Data, Meta: envelope.Meta}, nil
}

func (c *Client) NotificationsRaw(ctx context.Context, filters NotificationFilters) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.get(ctx, c.notificationsPath(filters), &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (c *Client) Notification(ctx context.Context, id string) (*Notification, error) {
	var envelope struct {
		Data Notification `json:"data"`
	}
	if err := c.get(ctx, c.notificationPath(id), &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

func (c *Client) NotificationRaw(ctx context.Context, id string) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.get(ctx, c.notificationPath(id), &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// notificationsPath carries no team, unlike every other listing here. A
// notification is addressed to a user and `notifications` has no team column at
// all, so the caller is the whole scope — the shape /me already has.
func (c *Client) notificationsPath(filters NotificationFilters) string {
	path := "/api/v1/notifications"
	if q := filters.query(); len(q) > 0 {
		path += "?" + q.Encode()
	}
	return path
}

// notificationPath escapes the id rather than validating it, for the reason
// projectPath gives. One difference worth knowing: this endpoint answers 404
// and never 403, deliberately, because a notification belongs to exactly one
// user and a 403 would only confirm that somebody else's row has that id.
func (c *Client) notificationPath(id string) string {
	return "/api/v1/notifications/" + url.PathEscape(id)
}

// --- search ----------------------------------------------------------------

// SearchTypes are the hit types this CLI can follow up on, each with its own
// `show` command. The search command sends exactly these unless told
// otherwise: the server's contract asks a client to name the types it renders,
// so a type added to the server later never reaches a CLI that has no command
// for it.
var SearchTypes = []string{"project", "deal", "contract"}

// SearchHit is one result of GET /api/v1/search.
//
// Type, ID and Team together are a reference, the same triple a notification
// subject carries: ID is what `basa <type>s show` takes, and Team is the team
// it has to be shown under. Title and Subtitle are what the server decided the
// row is called, already redacted for this caller; a subtitle that would
// repeat the title arrives as null.
type SearchHit struct {
	Type     string  `json:"type"`
	ID       string  `json:"id"`
	Team     int64   `json:"team"`
	Title    string  `json:"title"`
	Subtitle *string `json:"subtitle"`
	// Status is the same object the type's own endpoint publishes, a deal's
	// computed status or a contract's, and null for a live project.
	Status *struct {
		Slug  string `json:"slug"`
		Label string `json:"label"`
	} `json:"status"`
}

// SearchMeta is the usual page envelope plus what only search reports.
type SearchMeta struct {
	PageMeta

	// Counts has one entry per requested type, summing to Total. A type that
	// was not requested is absent, not zero: zero means searched and nothing
	// found.
	Counts map[string]int `json:"counts"`

	// Teams are the team ids actually searched. It can be shorter than what
	// was asked for — a team id the caller cannot read is dropped by the
	// server rather than refused — and empty means nothing was searchable.
	Teams []int64 `json:"teams"`
}

type SearchPage struct {
	Hits []SearchHit
	Meta SearchMeta
}

// SearchFilters are the query parameters GET /api/v1/search takes. None of
// them is validated here: the server owns the rules (2–255 characters, known
// types, 1–50 per page) and its 422 says which was broken.
type SearchFilters struct {
	Term string

	// Types is sent as a comma list whenever it is non-nil, including empty —
	// see NotificationFilters.Read for why "given empty" is not dropped.
	Types []string

	// Team narrows the search to one team. Nil is every team the caller reads.
	Team *int64

	// Pointers: see DealFilters.Limit.
	Limit *int
	Page  *int
}

func (f SearchFilters) query() url.Values {
	q := url.Values{}
	q.Set("q", f.Term)
	if f.Types != nil {
		q.Set("type", strings.Join(f.Types, ","))
	}
	if f.Team != nil {
		q.Set("team", strconv.FormatInt(*f.Team, 10))
	}
	if f.Limit != nil {
		q.Set("per_page", strconv.Itoa(*f.Limit))
	}
	if f.Page != nil {
		q.Set("page", strconv.Itoa(*f.Page))
	}
	return q
}

func (c *Client) Search(ctx context.Context, filters SearchFilters) (*SearchPage, error) {
	var envelope struct {
		Data []SearchHit `json:"data"`
		Meta SearchMeta  `json:"meta"`
	}
	if err := c.get(ctx, c.searchPath(filters), &envelope); err != nil {
		return nil, err
	}
	return &SearchPage{Hits: envelope.Data, Meta: envelope.Meta}, nil
}

func (c *Client) SearchRaw(ctx context.Context, filters SearchFilters) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.get(ctx, c.searchPath(filters), &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// searchPath sits outside /teams/{team}, beside /notifications, because one
// search spans every team the caller reads; `team` narrows it as a parameter.
func (c *Client) searchPath(filters SearchFilters) string {
	return "/api/v1/search?" + filters.query().Encode()
}

func (c *Client) get(ctx context.Context, path string, into any) error {
	r, err := c.do(ctx, http.MethodGet, path, nil, nil)
	if err != nil {
		return err
	}
	return decode(r.body, into)
}

// decode unmarshals a successful reply into a command's type. A nil target
// means the caller wanted only the status.
func decode(body []byte, into any) error {
	if into == nil {
		return nil
	}

	if err := json.Unmarshal(body, into); err != nil {
		return fail.Wrap(fail.CodeUsage, "The server sent a response this version of basa could not read.", err)
	}

	return nil
}

// reply is a successful answer: its status (200 and 201 mean different things
// to an add), body and headers.
type reply struct {
	status int
	body   []byte
	header http.Header
}

// do sends one request and hands back a successful reply; any other status is
// already the CLI's error. A non-nil body is sent as JSON. header carries what
// a particular call adds (If-Match), on top of the auth and Accept every
// request sends.
func (c *Client) do(ctx context.Context, method, path string, body []byte, header http.Header) (*reply, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, fail.Usagef("Could not build the request: %v", err)
	}

	for key, values := range header {
		req.Header[key] = values
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fail.Unreachable(c.env, c.baseURL)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		// A reply that is complete JSON but shorter than declared is a dropped
		// connection, not an answer. Decoding what did arrive would report the
		// first part of a result as the whole of one.
		return nil, fail.Wrap(fail.CodeUsage, "The connection was cut off before the server finished its reply — try again.", err)
	}

	if err := c.statusError(resp.StatusCode, resp.Header, raw); err != nil {
		return nil, err
	}

	return &reply{status: resp.StatusCode, body: raw, header: resp.Header}, nil
}

// statusError maps HTTP status onto the CLI's exit-code contract. Each branch
// tells the operator what to do, not what went wrong internally.
func (c *Client) statusError(status int, header http.Header, body []byte) error {
	if status >= 200 && status < 300 {
		return nil
	}

	switch status {
	case http.StatusUnauthorized:
		return fail.TokenRejected(c.env, c.envNamed)

	case http.StatusForbidden:
		// 403 is either "API access is off for this account" or "this token
		// lacks the ability". The server's own message distinguishes them, so
		// prefer it over anything invented here.
		msg, hint := apiMessage(body)
		if msg == "" {
			msg = "You do not have access to that."
		}
		if hint == "" {
			hint = "Ask a Basa administrator to enable API access for you."
		}
		// The token lacks the endpoint's ability (web PR 691 gave this 403 a
		// reason). Its fix is a new token, not an administrator, so a command
		// that can say which login to redo tells it apart with errors.Is.
		if apiReason(body) == "missing_ability" {
			return fail.Because(fail.CodeForbidden, msg, hint, fail.ErrMissingAbility)
		}
		return fail.Forbidden(msg, hint)

	case http.StatusMethodNotAllowed:
		// The path exists but not for this method: a write sent to a server
		// from before that write, where only the read is routed.
		return fail.Because(fail.CodeUsage,
			fmt.Sprintf("The %s environment does not accept this request (405).", c.env),
			"It may need a newer Basa server.",
			fail.ErrNotOffered,
		)

	case http.StatusNotFound:
		return fail.NotFound("That does not exist, or you cannot see it.")

	case http.StatusTooManyRequests:
		return fail.RateLimited(retryAfter(header, time.Now()))

	case http.StatusUnprocessableEntity:
		// Laravel's top-level message names the first problem and counts the
		// rest ("(and 1 more error)"). With more than one, every message is
		// shown, one a line, so each names the flag to fix.
		if msgs := fieldErrors(body); len(msgs) > 1 {
			return fail.Usage(strings.Join(msgs, "\n"))
		}
		msg, _ := apiMessage(body)
		if msg == "" {
			msg = "The request was rejected as invalid."
		}
		return fail.Usage(msg)

	case http.StatusPreconditionFailed:
		// A write's If-Match was stale: the record changed since it was read,
		// and nothing was written. A command words this for what it was doing;
		// the server's own copy is the fallback.
		msg, hint := apiMessage(body)
		if msg == "" {
			msg = "The record changed since it was read, so nothing was saved."
		}
		return fail.StaleVersion(msg, hint)

	case http.StatusPreconditionRequired:
		// Every write this CLI sends carries If-Match, so a 428 means basa
		// built the request wrong. Nothing the operator typed can fix it.
		return fail.UsageHint(
			"The server refused the edit because basa sent no version with it (428).",
			"This is a bug in basa — report it with the command you ran.",
		)

	case http.StatusServiceUnavailable:
		// Unlike the other 5xx, a 503 is often something the operator can act
		// on, by waiting: search answers one when its query times out, and says
		// so. When the server explains itself, that beats "report it". A bare
		// 503 — a proxy, maintenance mode — still gets the generic answer.
		if msg, _ := apiMessage(body); msg != "" {
			return fail.UsageHint(msg, "Wait a moment and try again.")
		}

	case http.StatusGatewayTimeout:
		// Answered by the edge, not the API — the body is an HTML page — so
		// there is no message to relay, only the fact that it was slow.
		return fail.GatewayTimeout(c.env)
	}

	if status >= 500 {
		return fail.ServerError(c.env, status)
	}

	return fail.Usagef("Unexpected response from the server (%d).", status)
}

// retryAfter reads RFC 9110's Retry-After, which is either a count of seconds
// or an HTTP date. Laravel's throttle sends seconds; the date form is parsed
// too, so a proxy or CDN in front of the API cannot make the CLI go quiet about
// how long the wait is.
//
// now is a parameter rather than a call to time.Now so the date branch is
// testable without sleeping. A zero return means "the server did not say" —
// including a header that has already elapsed, which is no longer a wait.
func retryAfter(header http.Header, now time.Time) time.Duration {
	raw := strings.TrimSpace(header.Get("Retry-After"))
	if raw == "" {
		return 0
	}

	if secs, err := strconv.ParseInt(raw, 10, 64); err == nil {
		if secs <= 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}

	if when, err := http.ParseTime(raw); err == nil {
		if wait := when.Sub(now); wait > 0 {
			return wait
		}
	}

	return 0
}

// fieldErrors is every message in a 422's `errors`, in the order the server
// listed the fields (which is the order of its rules), each message once. It
// walks the object rather than decoding it into a map, because a map would
// shuffle that order on every run.
func fieldErrors(body []byte) []string {
	var payload struct {
		Errors json.RawMessage `json:"errors"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || len(payload.Errors) == 0 {
		return nil
	}

	dec := json.NewDecoder(bytes.NewReader(payload.Errors))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}

	var out []string
	seen := map[string]bool{}
	for dec.More() {
		if _, err := dec.Token(); err != nil { // the field name
			return nil
		}
		var msgs []string
		if err := dec.Decode(&msgs); err != nil {
			return nil
		}
		for _, m := range msgs {
			if m != "" && !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}

	return out
}

// apiReason is a refusal's machine-readable `reason`, "" when it has none.
func apiReason(body []byte) string {
	var payload struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	return payload.Reason
}

// apiMessage pulls Laravel's conventional `message` field, plus our `hint`.
func apiMessage(body []byte) (msg, hint string) {
	var payload struct {
		Message string `json:"message"`
		Hint    string `json:"hint"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", ""
	}
	return payload.Message, payload.Hint
}

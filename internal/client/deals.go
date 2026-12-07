package client

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"

	"github.com/Basa-Futura/basa-cli/internal/fail"
)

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
	// An object rather than a bare name so the person can gain an id later
	// without another breaking change. Null when nobody is assigned.
	AssignedTo *struct {
		Name string `json:"name"`
	} `json:"assigned_to"`
	SentAt    *string `json:"sent_at"`
	UpdatedAt *string `json:"updated_at"`
}

// DealPage is one page of deals plus the paginator metadata, so the CLI can
// tell the operator when there is more than they are seeing.
type DealPage struct {
	Deals []Deal
	Meta  PageMeta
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

func (c *Client) Deals(ctx context.Context, teamID string, filters DealFilters) (*DealPage, error) {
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
func (c *Client) DealsRaw(ctx context.Context, teamID string, filters DealFilters) (json.RawMessage, error) {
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
func (c *Client) eachDealsPage(ctx context.Context, teamID string, filters DealFilters, visit func(body []byte) error) error {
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
func (c *Client) DealsAll(ctx context.Context, teamID string, filters DealFilters) (*DealPage, error) {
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
func (c *Client) DealsAllRaw(ctx context.Context, teamID string, filters DealFilters) (json.RawMessage, error) {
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

func (c *Client) Deal(ctx context.Context, teamID string, id string) (*Deal, error) {
	var envelope struct {
		Data Deal `json:"data"`
	}
	if err := c.get(ctx, c.dealPath(teamID, id), &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

func (c *Client) DealRaw(ctx context.Context, teamID string, id string) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.get(ctx, c.dealPath(teamID, id), &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (c *Client) dealsPath(teamID string, filters DealFilters) string {
	path := "/api/v1/teams/" + url.PathEscape(teamID) + "/deals"
	if q := filters.query(); len(q) > 0 {
		path += "?" + q.Encode()
	}
	return path
}

func (c *Client) dealPath(teamID string, id string) string {
	// The id is a Sqid from our own API, but escape it anyway rather than
	// trusting the shape of a value that arrived on the command line.
	return "/api/v1/teams/" + url.PathEscape(teamID) + "/deals/" + url.PathEscape(id)
}

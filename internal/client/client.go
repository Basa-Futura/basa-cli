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

// maxReplyBytes is the most of one reply the CLI reads. It was 1 MiB, which a
// valid page of contacts with long notes can pass, and the cut reply then
// failed to decode. The cap is there so a broken server cannot exhaust memory,
// not to bound real answers.
const maxReplyBytes = 16 << 20

// PageMeta is the paginator metadata every listing answers with.
// PageMeta is the cursor paginator every list answers with. There is no total
// and no page number: a list is read forward only, by sending NextCursor back
// as ?cursor= until HasMore is false.
type PageMeta struct {
	// NextCursor is opaque: pass it back exactly as received. Null on the last
	// page.
	NextCursor *string `json:"next_cursor"`
	HasMore    bool    `json:"has_more"`
}

// Next is the cursor for the following page, or "" when this is the last.
// Both fields are read, so a server that says has_more with no cursor cannot
// send a caller round in a loop on the first page.
func (m PageMeta) Next() string {
	if !m.HasMore || m.NextCursor == nil {
		return ""
	}
	return *m.NextCursor
}

// pageQuery adds the two paginator parameters every list takes. Limit is a
// pointer so that a typed --limit 0 reaches the server and its own message
// answers it, rather than being folded into the default page size and
// reported as success. page and per_page are never sent: the server refuses
// both with a 422.
func pageQuery(q url.Values, limit *int, cursor string) {
	if limit != nil {
		q.Set("limit", strconv.Itoa(*limit))
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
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

	// One byte past the cap, so a reply that fills it exactly is told apart
	// from one that would overflow it.
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxReplyBytes+1))
	if err != nil {
		// A reply that is complete JSON but shorter than declared is a dropped
		// connection, not an answer. Decoding what did arrive would report the
		// first part of a result as the whole of one.
		return nil, fail.Wrap(fail.CodeUsage, "The connection was cut off before the server finished its reply — try again.", err)
	}
	if len(raw) > maxReplyBytes {
		// Cut here, the reply would fail to decode and read as the server's
		// fault. It is a size the CLI chose not to hold, so it says so.
		return nil, fail.UsageHint(
			fmt.Sprintf("The %s environment's reply was larger than %d MiB, so basa stopped reading it.", c.env, maxReplyBytes>>20),
			"Ask for less at a time (a smaller --limit, or a filter), or report it with the command you ran.",
		)
	}

	if err := c.statusError(resp.StatusCode, resp.Header, raw); err != nil {
		return nil, err
	}

	return &reply{status: resp.StatusCode, body: raw, header: resp.Header}, nil
}

package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/Basa-Futura/basa-cli/internal/fail"
)

// Notification is one entry in the caller's own feed. Out of the row's
// free-form `data` column the API publishes the pre-rendered `message` and,
// when the caller can open it, a `subject` reference.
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

	// Subject is the record the notification is about, when the caller can
	// open it; absent otherwise. Team is the opaque team id to request it
	// under, the same string /me lists.
	Subject *struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Team string `json:"team"`
	} `json:"subject,omitempty"`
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

// SetNotificationRead marks one of the caller's notifications read or unread
// (web fe0800148). read is the state to end in, so a repeat is harmless: one
// marked read again keeps the read_at it was first read at. The answer is the
// notification as a following GET shows it. Not the caller's, or not a valid
// id, is a 404.
func (c *Client) SetNotificationRead(ctx context.Context, id string, read bool) (*Notification, error) {
	body, err := c.setNotificationRead(ctx, id, read)
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Data Notification `json:"data"`
	}
	if err := decode(body, &envelope); err != nil {
		return nil, err
	}
	return &envelope.Data, nil
}

// SetNotificationReadRaw is SetNotificationRead for --json.
func (c *Client) SetNotificationReadRaw(ctx context.Context, id string, read bool) (json.RawMessage, error) {
	body, err := c.setNotificationRead(ctx, id, read)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := decode(body, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (c *Client) setNotificationRead(ctx context.Context, id string, read bool) ([]byte, error) {
	payload, err := json.Marshal(struct {
		Read bool `json:"read"`
	}{read})
	if err != nil {
		return nil, fail.Usagef("Could not build the request: %v", err)
	}
	r, err := c.do(ctx, http.MethodPatch, c.notificationPath(id), payload, nil)
	if err != nil {
		return nil, err
	}
	return r.body, nil
}

// MarkAllNotificationsRead marks every unread notification created at or
// before until read, in one request, and returns the server's reply,
// {"data": {"updated": n}}. until is a created_at the server sent, passed back as it
// came: one that arrives later stays unread. Only read: true is accepted;
// unread is one at a time.
func (c *Client) MarkAllNotificationsRead(ctx context.Context, until string) (json.RawMessage, error) {
	payload, err := json.Marshal(struct {
		Read         bool   `json:"read"`
		CreatedUntil string `json:"created_until"`
	}{true, until})
	if err != nil {
		return nil, fail.Usagef("Could not build the request: %v", err)
	}
	r, err := c.do(ctx, http.MethodPatch, "/api/v1/notifications", payload, nil)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := decode(r.body, &raw); err != nil {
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

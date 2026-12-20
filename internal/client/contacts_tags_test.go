package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The tag set's `tags` must be present: [] takes every tag off, and null is
// refused. basa's own commands never pass nil, so this is the one place a
// caller that does is caught.
func TestSetContactTagsSendsAnEmptySetForNil(t *testing.T) {
	var sent, ifMatch string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		sent, ifMatch = string(raw), r.Header.Get("If-Match")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"id":"c1","tags":[]}}`))
	}))
	defer srv.Close()

	c := New("local", srv.URL, "42|token", true)
	if _, err := c.SetContactTags(context.Background(), "Xz4mP", "c1", "", nil); err != nil {
		t.Fatalf("SetContactTags: %v", err)
	}

	if want := `{"tags":[]}`; sent != want {
		t.Errorf("body = %s, want %s", sent, want)
	}
	if ifMatch != "" {
		t.Errorf("If-Match = %q, want none", ifMatch)
	}
}

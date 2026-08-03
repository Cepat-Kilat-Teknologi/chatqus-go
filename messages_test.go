package omnistream

import (
	"context"
	"net/http"
	"testing"
)

func TestMessagesSearch(t *testing.T) {
	var gotPath, gotQuery string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		_, _ = w.Write([]byte(`[{"conversation_id":"c1","direction":"inbound","type":"text","content":{"text":"invoice"},"status":"delivered","created_at":"2026-08-03T07:00:00Z"}]`))
	})

	msgs, err := c.Messages.Search(context.Background(), "invoice", 20)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotPath != "/api/messages/search" {
		t.Errorf("path = %q, want /api/messages/search", gotPath)
	}
	if gotQuery != "limit=20&q=invoice" {
		t.Errorf("query = %q, want limit=20&q=invoice", gotQuery)
	}
	if len(msgs) != 1 {
		t.Fatalf("msgs = %+v, want one result", msgs)
	}
}

// limit is optional; zero must not be sent.
func TestMessagesSearchOmitsZeroLimit(t *testing.T) {
	var gotQuery string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_, _ = w.Write([]byte(`[]`))
	})
	if _, err := c.Messages.Search(context.Background(), "invoice", 0); err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotQuery != "q=invoice" {
		t.Errorf("query = %q, want q=invoice", gotQuery)
	}
}

func TestMessagesSearchPropagatesError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"message":"search index unavailable","code":503}}`))
	})

	msgs, err := c.Messages.Search(context.Background(), "invoice", 20)
	if !IsServerError(err) {
		t.Errorf("err = %v, want a 503 APIError", err)
	}
	if msgs != nil {
		t.Errorf("msgs = %+v, want nil", msgs)
	}
}

func TestMessagesSearchRejectsEmptyQuery(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the client must not send a request for an empty query")
	})
	if _, err := c.Messages.Search(context.Background(), "", 10); err == nil {
		t.Error("Search(\"\") returned nil error, want an error")
	}
}

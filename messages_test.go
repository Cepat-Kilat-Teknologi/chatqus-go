package omnistream

import (
	"context"
	"net/http"
	"net/url"
	"testing"
)

// searchResponse is what GET /api/messages/search really returns: a
// MessageSearchResponse envelope of MessageSearchResult items. Field names are
// copied from the Rust structs in omni_common::models::message — note the
// results carry a snippet and contact context but no status, external_id, or
// error fields.
const searchResponse = `{
  "results": [
    {
      "_id": "66b0e3f1a2c4d5e6f7080910",
      "conversation_id": "6f1f7b8e-1f2a-4c3d-9e8f-0a1b2c3d4e5f",
      "direction": "inbound",
      "type": "text",
      "content": {"text": "where is my invoice"},
      "snippet": "where is my <mark>invoice</mark>",
      "created_at": "2026-08-03T07:00:00Z",
      "contact_name": "Ana",
      "contact_phone": "+628110000001",
      "channel": "whatsapp"
    }
  ],
  "total": 42,
  "page": 2,
  "per_page": 20,
  "total_pages": 3
}`

func TestMessageSearchParamsToQuery(t *testing.T) {
	var nilParams *MessageSearchParams
	if got := nilParams.toQuery(); len(got) != 0 {
		t.Errorf("nil params toQuery() = %v, want empty", got)
	}
	got := (&MessageSearchParams{
		Query:          "invoice",
		ConversationID: "c1",
		Channel:        "whatsapp",
		Direction:      DirectionInbound,
		From:           "2026-08-01T00:00:00Z",
		To:             "2026-08-03T00:00:00Z",
		Page:           2,
		PerPage:        25,
	}).toQuery()
	want := url.Values{
		"q":               {"invoice"},
		"conversation_id": {"c1"},
		"channel":         {"whatsapp"},
		"direction":       {"inbound"},
		"from":            {"2026-08-01T00:00:00Z"},
		"to":              {"2026-08-03T00:00:00Z"},
		"page":            {"2"},
		"per_page":        {"25"},
	}
	if got.Encode() != want.Encode() {
		t.Errorf("toQuery() = %v, want %v", got, want)
	}
}

// The handler returns an envelope of MessageSearchResult, so decoding into a
// bare []Message fails, and the result type has no status field to fill.
func TestMessagesSearchDecodesEnvelopeAndResults(t *testing.T) {
	var gotPath string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(searchResponse))
	})

	page, err := c.Messages.Search(context.Background(), &MessageSearchParams{
		Query:   "invoice",
		Page:    2,
		PerPage: 20,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotPath != "/api/messages/search" {
		t.Errorf("path = %q, want /api/messages/search", gotPath)
	}
	if page.Total != 42 || page.Page != 2 || page.PerPage != 20 || page.TotalPages != 3 {
		t.Errorf("totals = {%d %d %d %d}, want {42 2 20 3}",
			page.Total, page.Page, page.PerPage, page.TotalPages)
	}
	if len(page.Results) != 1 {
		t.Fatalf("Results = %+v, want exactly one hit", page.Results)
	}
	got := page.Results[0]
	if got.ID != "66b0e3f1a2c4d5e6f7080910" {
		t.Errorf("ID = %q, want the _id from the body", got.ID)
	}
	if got.Snippet != "where is my <mark>invoice</mark>" {
		t.Errorf("Snippet = %q, want the marked-up snippet", got.Snippet)
	}
	if got.Direction != DirectionInbound || got.Type != MessageTypeText {
		t.Errorf("direction/type = %q/%q, want inbound/text", got.Direction, got.Type)
	}
	if got.ContactName == nil || *got.ContactName != "Ana" {
		t.Errorf("ContactName = %v, want Ana", got.ContactName)
	}
	if got.Channel == nil || *got.Channel != "whatsapp" {
		t.Errorf("Channel = %v, want whatsapp", got.Channel)
	}
	if string(got.Content) != `{"text": "where is my invoice"}` {
		t.Errorf("Content = %s, want the raw content object", got.Content)
	}
}

// The handler reads page and per_page. It has no limit parameter, so sending
// one is dead weight the server ignores.
func TestMessagesSearchSendsPaginationNotLimit(t *testing.T) {
	var gotQuery url.Values
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(searchResponse))
	})

	if _, err := c.Messages.Search(context.Background(), &MessageSearchParams{Query: "invoice", PerPage: 50}); err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotQuery.Has("limit") {
		t.Errorf("query carries limit=%q; the handler has no such parameter", gotQuery.Get("limit"))
	}
	if gotQuery.Get("per_page") != "50" {
		t.Errorf("per_page = %q, want 50", gotQuery.Get("per_page"))
	}
}

func TestMessagesSearchOmitsZeroValuedFilters(t *testing.T) {
	var gotRawQuery string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotRawQuery = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"results":[],"total":0,"page":1,"per_page":20,"total_pages":0}`))
	})
	if _, err := c.Messages.Search(context.Background(), &MessageSearchParams{Query: "invoice"}); err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotRawQuery != "q=invoice" {
		t.Errorf("query = %q, want q=invoice", gotRawQuery)
	}
}

func TestMessagesSearchPropagatesError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"message":"search index unavailable","code":503}}`))
	})

	page, err := c.Messages.Search(context.Background(), &MessageSearchParams{Query: "invoice"})
	if !IsServerError(err) {
		t.Errorf("err = %v, want a 503 APIError", err)
	}
	if page != nil {
		t.Errorf("page = %+v, want nil", page)
	}
}

// The server trims the query, so a blank or whitespace-only one is a round
// trip that can only ever come back empty.
func TestMessagesSearchRejectsBlankQuery(t *testing.T) {
	cases := map[string]*MessageSearchParams{
		"nil params": nil,
		"empty":      {Query: ""},
		"spaces":     {Query: "   "},
		"tab":        {Query: "\t"},
		"newline":    {Query: "\n "},
	}
	for name, params := range cases {
		t.Run(name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				t.Error("the client must not send a request for a blank query")
			})
			page, err := c.Messages.Search(context.Background(), params)
			if err == nil {
				t.Error("Search returned nil error, want an error")
			}
			if page != nil {
				t.Errorf("page = %+v, want nil", page)
			}
		})
	}
}

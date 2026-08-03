package omnistream

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// conversationPage renders n conversations as a JSON array.
func conversationPage(n int, prefix string) string {
	items := make([]string, 0, n)
	for i := range n {
		items = append(items, fmt.Sprintf(
			`{"id":"%s-%d","contact_id":"k","status":"open","contact_channel":"whatsapp"}`, prefix, i))
	}
	return "[" + strings.Join(items, ",") + "]"
}

func TestPaginateWalksPagesAndStopsShort(t *testing.T) {
	var pages []string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		perPage := r.URL.Query().Get("per_page")
		pages = append(pages, page)
		if perPage != "2" {
			t.Errorf("per_page = %q, want 2", perPage)
		}
		switch page {
		case "1":
			_, _ = w.Write([]byte(conversationPage(2, "a")))
		case "2":
			_, _ = w.Write([]byte(conversationPage(1, "b"))) // short page ends it
		default:
			t.Errorf("unexpected page %q — iteration should have stopped", page)
		}
	})

	var ids []string
	for conv, err := range Paginate[Conversation](context.Background(), c, "/api/conversations", nil, 2) {
		if err != nil {
			t.Fatalf("iteration error: %v", err)
		}
		ids = append(ids, conv.ID)
	}

	if len(ids) != 3 {
		t.Errorf("ids = %v, want 3 items across 2 pages", ids)
	}
	if len(pages) != 2 {
		t.Errorf("pages requested = %v, want exactly 2", pages)
	}
}

func TestPaginateStopsOnEmptyFirstPage(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	})
	count := 0
	for range Paginate[Conversation](context.Background(), c, "/api/conversations", nil, 50) {
		count++
	}
	if count != 0 {
		t.Errorf("yielded %d items, want 0", count)
	}
}

func TestPaginateYieldsErrorThenStops(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"boom","code":500}}`))
	})

	var errCount, itemCount int
	for _, err := range Paginate[Conversation](context.Background(), c, "/api/conversations", nil, 50) {
		if err != nil {
			errCount++
			continue
		}
		itemCount++
	}
	if errCount != 1 || itemCount != 0 {
		t.Errorf("errors = %d, items = %d; want exactly one error and no items", errCount, itemCount)
	}
}

func TestPaginateStopsOnBreak(t *testing.T) {
	var requests int
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte(conversationPage(2, "a")))
	})

	seen := 0
	for range Paginate[Conversation](context.Background(), c, "/api/conversations", nil, 2) {
		seen++
		break
	}
	if seen != 1 {
		t.Errorf("seen = %d, want 1", seen)
	}
	if requests != 1 {
		t.Errorf("requests = %d, want 1 — breaking out must not fetch more pages", requests)
	}
}

func TestPaginateStopsOnCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel() // belt-and-suspenders: satisfies go vet's lostcancel check
	// alongside the conditional call in the loop below (idempotent).
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(conversationPage(2, "a")))
	})

	seen := 0
	for _, err := range Paginate[Conversation](ctx, c, "/api/conversations", nil, 2) {
		if err != nil {
			break
		}
		seen++
		cancel()
	}
	if seen > 2 {
		t.Errorf("seen = %d, want at most one page's worth after cancellation", seen)
	}
}

func TestConversationsAllPreservesFilters(t *testing.T) {
	var gotStatus string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotStatus = r.URL.Query().Get("status")
		_, _ = w.Write([]byte(`[]`))
	})

	for range c.Conversations.All(context.Background(), &ConversationListParams{Status: ConversationOpen}) {
		t.Fatal("expected no items")
	}
	if gotStatus != "open" {
		t.Errorf("status = %q, want open", gotStatus)
	}
}

func TestContactsAll(t *testing.T) {
	var gotPath string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`[]`))
	})
	for range c.Contacts.All(context.Background(), nil) {
		t.Fatal("expected no items")
	}
	if gotPath != "/api/contacts" {
		t.Errorf("path = %q, want /api/contacts", gotPath)
	}
}

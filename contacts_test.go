package omnistream

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// contactEnvelope renders what GET /api/contacts really returns: a
// PaginatedResponse<Contact>, not a bare array. Field names and types are
// copied from the Rust handler (routes/contacts.rs list_contacts) and
// omni_common::models::campaign::PaginatedResponse.
func contactEnvelope(prefix string, n int, total, page, perPage, totalPages int) string {
	rows := make([]string, 0, n)
	for i := range n {
		rows = append(rows, fmt.Sprintf(
			`{"id":"%s-%d","phone_number":"+628110000%02d","name":"Ana","email":null,`+
				`"channel_source":"whatsapp","tags":["vip"],`+
				`"created_at":"2026-08-01T00:00:00Z","updated_at":"2026-08-02T09:30:00Z"}`,
			prefix, i, i))
	}
	return fmt.Sprintf(`{"data":[%s],"total":%d,"page":%d,"per_page":%d,"total_pages":%d}`,
		strings.Join(rows, ","), total, page, perPage, totalPages)
}

func TestContactListParamsToQuery(t *testing.T) {
	var nilParams *ContactListParams
	if got := nilParams.toQuery(); len(got) != 0 {
		t.Errorf("nil params toQuery() = %v, want empty", got)
	}
	got := (&ContactListParams{Search: "acme", Tag: "vip", Page: 3, PerPage: 25}).toQuery()
	want := url.Values{"search": {"acme"}, "tag": {"vip"}, "page": {"3"}, "per_page": {"25"}}
	if got.Encode() != want.Encode() {
		t.Errorf("toQuery() = %v, want %v", got, want)
	}
}

// The handler returns a PaginatedResponse envelope. Decoding that into a bare
// []Contact fails outright, so List must unwrap .data.
func TestContactsListUnwrapsPaginationEnvelope(t *testing.T) {
	var gotPath, gotQuery string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		_, _ = w.Write([]byte(contactEnvelope("k", 1, 1, 1, 20, 1)))
	})

	contacts, err := c.Contacts.List(context.Background(), &ContactListParams{Search: "acme"})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if gotPath != "/api/contacts" || gotQuery != "search=acme" {
		t.Errorf("request = %s?%s, want /api/contacts?search=acme", gotPath, gotQuery)
	}
	if len(contacts) != 1 {
		t.Fatalf("contacts = %+v, want exactly one", contacts)
	}
	if contacts[0].ID != "k-0" || contacts[0].Tags[0] != "vip" {
		t.Errorf("contacts[0] = %+v, want ID k-0 tagged vip", contacts[0])
	}
	if contacts[0].Email != nil {
		t.Errorf("Email = %v, want nil for a JSON null", *contacts[0].Email)
	}
}

func TestContactsListPageExposesTotals(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(contactEnvelope("k", 2, 137, 3, 20, 7)))
	})

	page, err := c.Contacts.ListPage(context.Background(), &ContactListParams{Page: 3})
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	if len(page.Data) != 2 {
		t.Errorf("Data = %+v, want two contacts", page.Data)
	}
	if page.Total != 137 || page.Page != 3 || page.PerPage != 20 || page.TotalPages != 7 {
		t.Errorf("totals = {%d %d %d %d}, want {137 3 20 7}",
			page.Total, page.Page, page.PerPage, page.TotalPages)
	}
}

func TestContactsListPropagatesError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"error":{"message":"tag exceeds 64 characters","code":422}}`))
	})

	contacts, err := c.Contacts.List(context.Background(), &ContactListParams{Tag: "way-too-long-to-be-a-real-tag-value"})
	if !IsValidationError(err) {
		t.Errorf("err = %v, want a 422 APIError", err)
	}
	if contacts != nil {
		t.Errorf("contacts = %+v, want nil", contacts)
	}
}

func TestContactsListPagePropagatesError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"message":"missing contacts.view","code":403}}`))
	})

	page, err := c.Contacts.ListPage(context.Background(), nil)
	if !IsForbidden(err) {
		t.Errorf("err = %v, want a 403 APIError", err)
	}
	if page != nil {
		t.Errorf("page = %+v, want nil", page)
	}
}

// All must read .data out of the envelope and terminate on a short page.
func TestContactsAllWalksEnvelopePages(t *testing.T) {
	var pages, paths []string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		pages = append(pages, page)
		paths = append(paths, r.URL.Path)
		if r.URL.Query().Get("search") != "acme" {
			t.Errorf("search = %q, want acme — filters must survive paging", r.URL.Query().Get("search"))
		}
		switch page {
		case "1":
			_, _ = w.Write([]byte(contactEnvelope("a", 2, 3, 1, 2, 2)))
		case "2":
			_, _ = w.Write([]byte(contactEnvelope("b", 1, 3, 2, 2, 2))) // short page ends it
		default:
			t.Errorf("unexpected page %q — iteration should have stopped", page)
			_, _ = w.Write([]byte(contactEnvelope("z", 0, 3, 3, 2, 2)))
		}
	})

	var ids []string
	for contact, err := range c.Contacts.All(context.Background(), &ContactListParams{Search: "acme", PerPage: 2}) {
		if err != nil {
			t.Fatalf("iteration error: %v", err)
		}
		ids = append(ids, contact.ID)
	}

	if len(ids) != 3 {
		t.Errorf("ids = %v, want 3 contacts across 2 pages", ids)
	}
	if len(pages) != 2 {
		t.Errorf("pages requested = %v, want exactly 2", pages)
	}
	if paths[0] != "/api/contacts" {
		t.Errorf("path = %q, want /api/contacts", paths[0])
	}
}

func TestContactsAllYieldsErrorThenStops(t *testing.T) {
	var requests int
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"boom","code":500}}`))
	})

	var errCount, itemCount int
	for _, err := range c.Contacts.All(context.Background(), nil) {
		if err != nil {
			errCount++
			continue
		}
		itemCount++
	}
	if errCount != 1 || itemCount != 0 {
		t.Errorf("errors = %d, items = %d; want exactly one error and no items", errCount, itemCount)
	}
	if requests == 0 {
		t.Error("no request was made")
	}
}

func TestContactsAllStopsOnBreak(t *testing.T) {
	var requests int
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte(contactEnvelope("a", 2, 10, 1, 2, 5)))
	})

	seen := 0
	for range c.Contacts.All(context.Background(), &ContactListParams{PerPage: 2}) {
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

func TestContactsAllClampsPageSize(t *testing.T) {
	var gotPerPage string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPerPage = r.URL.Query().Get("per_page")
		_, _ = w.Write([]byte(contactEnvelope("a", 0, 0, 1, 100, 0)))
	})
	for range c.Contacts.All(context.Background(), &ContactListParams{PerPage: 500}) {
		t.Fatal("expected no items")
	}
	if gotPerPage != "100" {
		t.Errorf("per_page = %q, want 100", gotPerPage)
	}
}

func TestContactsAllStopsOnCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(contactEnvelope("a", 2, 10, 1, 2, 5)))
	})

	seen := 0
	for _, err := range c.Contacts.All(ctx, &ContactListParams{PerPage: 2}) {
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

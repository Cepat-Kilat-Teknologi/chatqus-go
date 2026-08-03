package omnistream

import (
	"context"
	"net/http"
	"net/url"
	"testing"
)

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

func TestContactsList(t *testing.T) {
	var gotPath, gotQuery string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		_, _ = w.Write([]byte(`[{"id":"k1","channel_source":"whatsapp","tags":["vip"],"created_at":"2026-08-01T00:00:00Z","updated_at":"2026-08-01T00:00:00Z"}]`))
	})

	contacts, err := c.Contacts.List(context.Background(), &ContactListParams{Search: "acme"})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if gotPath != "/api/contacts" || gotQuery != "search=acme" {
		t.Errorf("request = %s?%s, want /api/contacts?search=acme", gotPath, gotQuery)
	}
	if len(contacts) != 1 || contacts[0].Tags[0] != "vip" {
		t.Errorf("contacts = %+v, want one contact tagged vip", contacts)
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

package omnistream

import (
	"context"
	"net/http"
	"net/url"
	"testing"
)

func TestTemplateListParamsToQuery(t *testing.T) {
	var nilParams *TemplateListParams
	if got := nilParams.toQuery(); len(got) != 0 {
		t.Errorf("nil params toQuery() = %v, want empty", got)
	}
	got := (&TemplateListParams{Status: "APPROVED", Category: "UTILITY", WabaID: "waba-1"}).toQuery()
	want := url.Values{"status": {"APPROVED"}, "category": {"UTILITY"}, "waba_id": {"waba-1"}}
	if got.Encode() != want.Encode() {
		t.Errorf("toQuery() = %v, want %v", got, want)
	}
	got = (&TemplateListParams{IntegrationAccountID: "acc-1"}).toQuery()
	want = url.Values{"integration_account_id": {"acc-1"}}
	if got.Encode() != want.Encode() {
		t.Errorf("toQuery() = %v, want %v", got, want)
	}
}

func TestTemplatesList(t *testing.T) {
	var gotPath string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`[{"id":"t1","waba_id":"w1","name":"halo","language":"id","category":"UTILITY","status":"APPROVED","components":[],"created_at":"2026-08-01T00:00:00Z","updated_at":"2026-08-01T00:00:00Z"}]`))
	})

	tpls, err := c.Templates.List(context.Background(), &TemplateListParams{Status: "APPROVED"})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if gotPath != "/api/wa-templates" {
		t.Errorf("path = %q, want /api/wa-templates", gotPath)
	}
	if len(tpls) != 1 || tpls[0].Name != "halo" {
		t.Errorf("tpls = %+v, want one template named halo", tpls)
	}
}

func TestTemplatesListPropagatesError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"message":"needs templates.view","code":403}}`))
	})

	tpls, err := c.Templates.List(context.Background(), nil)
	if !IsForbidden(err) {
		t.Errorf("err = %v, want a 403 APIError", err)
	}
	if tpls != nil {
		t.Errorf("tpls = %+v, want nil", tpls)
	}
}

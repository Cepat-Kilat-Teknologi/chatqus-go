package omnistream

import (
	"context"
	"net/url"
)

// TemplatesService accesses the WhatsApp template endpoints.
type TemplatesService struct{ client *Client }

// TemplateListParams filters a template listing. Zero-valued fields are omitted.
type TemplateListParams struct {
	// Status is APPROVED, PENDING, REJECTED, PAUSED, or DISABLED.
	Status string
	// Category is MARKETING, UTILITY, or AUTHENTICATION.
	Category string
	// WabaID filters to one WhatsApp Business Account.
	WabaID string
}

func (p *TemplateListParams) toQuery() url.Values {
	q := url.Values{}
	if p == nil {
		return q
	}
	if p.Status != "" {
		q.Set("status", p.Status)
	}
	if p.Category != "" {
		q.Set("category", p.Category)
	}
	if p.WabaID != "" {
		q.Set("waba_id", p.WabaID)
	}
	return q
}

// List returns WhatsApp message templates matching the filters.
func (s *TemplatesService) List(ctx context.Context, params *TemplateListParams) ([]WaTemplate, error) {
	var out []WaTemplate
	if err := s.client.Get(ctx, "/api/wa-templates", params.toQuery(), &out); err != nil {
		return nil, err
	}
	return out, nil
}

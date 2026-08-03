package omnistream

import (
	"context"
	"net/url"
	"strconv"
)

// ContactsService accesses the contact endpoints.
type ContactsService struct{ client *Client }

// ContactListParams filters a contact listing. Zero-valued fields are omitted.
type ContactListParams struct {
	// Search matches name, phone, or email, case-insensitively.
	Search string
	// Tag filters to contacts carrying this tag.
	Tag string
	// Page is 1-based. Zero means the server default.
	Page int
	// PerPage is capped at 100 by the server. Zero means the server default.
	PerPage int
}

func (p *ContactListParams) toQuery() url.Values {
	q := url.Values{}
	if p == nil {
		return q
	}
	if p.Search != "" {
		q.Set("search", p.Search)
	}
	if p.Tag != "" {
		q.Set("tag", p.Tag)
	}
	if p.Page > 0 {
		q.Set("page", strconv.Itoa(p.Page))
	}
	if p.PerPage > 0 {
		q.Set("per_page", strconv.Itoa(p.PerPage))
	}
	return q
}

// List returns contacts matching the filters.
func (s *ContactsService) List(ctx context.Context, params *ContactListParams) ([]Contact, error) {
	var out []Contact
	if err := s.client.Get(ctx, "/api/contacts", params.toQuery(), &out); err != nil {
		return nil, err
	}
	return out, nil
}

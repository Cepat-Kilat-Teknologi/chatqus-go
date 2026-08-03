package omnistream

import (
	"context"
	"iter"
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

// List returns one page of contacts matching the filters.
//
// The endpoint wraps its rows in a pagination envelope; List unwraps it so the
// surface matches ConversationsService.List. Use ListPage when the totals are
// needed, or All to iterate every page.
func (s *ContactsService) List(ctx context.Context, params *ContactListParams) ([]Contact, error) {
	page, err := s.ListPage(ctx, params)
	if err != nil {
		return nil, err
	}
	return page.Data, nil
}

// ListPage returns one page of contacts together with the pagination totals,
// for callers that render page numbers or a result count.
func (s *ContactsService) ListPage(ctx context.Context, params *ContactListParams) (*ContactPage, error) {
	var out ContactPage
	if err := s.client.Get(ctx, "/api/contacts", params.toQuery(), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// All iterates every contact matching params, fetching pages lazily.
//
// Contacts need their own iterator rather than the generic Paginate because
// the endpoint returns a pagination envelope, not a bare JSON array. The
// semantics are the same: the error value is non-nil at most once and ends
// iteration, and breaking out of the loop fetches no further pages.
//
// params.PerPage sets the page size, clamped to 100; the page number in params
// is ignored, since iteration starts from the first page.
func (s *ContactsService) All(ctx context.Context, params *ContactListParams) iter.Seq2[Contact, error] {
	query := params.toQuery()
	query.Del("page")
	query.Del("per_page")
	perPage := 0
	if params != nil {
		perPage = params.PerPage
	}
	return paginateWith(ctx, perPage, func(page, size int) ([]Contact, error) {
		var envelope ContactPage
		if err := s.client.Get(ctx, "/api/contacts", pageQuery(query, page, size), &envelope); err != nil {
			return nil, err
		}
		return envelope.Data, nil
	})
}

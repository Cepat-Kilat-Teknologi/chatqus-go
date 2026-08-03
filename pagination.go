package omnistream

import (
	"context"
	"iter"
	"maps"
	"net/url"
	"strconv"
)

// Page-size bounds shared by every paginating iterator.
const (
	// defaultPageSize is used when a caller passes a non-positive perPage.
	defaultPageSize = 50
	// maxPageSize is the largest per_page the API honours. The server clamps
	// larger values to this, so asking for more and then treating the short
	// page as the end of the data would silently truncate iteration.
	maxPageSize = 100
)

// clampPageSize brings a caller's page size into the range the server honours.
func clampPageSize(perPage int) int {
	switch {
	case perPage <= 0:
		return defaultPageSize
	case perPage > maxPageSize:
		return maxPageSize
	default:
		return perPage
	}
}

// pageQuery copies base and stamps it with one page's pagination parameters,
// leaving the caller's values untouched.
func pageQuery(base url.Values, page, perPage int) url.Values {
	q := url.Values{}
	maps.Copy(q, base)
	q.Set("page", strconv.Itoa(page))
	q.Set("per_page", strconv.Itoa(perPage))
	return q
}

// paginateWith drives page-numbered iteration, calling fetch once per page with
// the page number and the clamped page size. It is the shared engine behind
// Paginate and the endpoint-specific iterators whose responses are not bare
// JSON arrays.
func paginateWith[T any](ctx context.Context, perPage int, fetch func(page, perPage int) ([]T, error)) iter.Seq2[T, error] {
	perPage = clampPageSize(perPage)
	return func(yield func(T, error) bool) {
		var zero T
		for page := 1; ; page++ {
			if err := ctx.Err(); err != nil {
				yield(zero, err)
				return
			}

			items, err := fetch(page, perPage)
			if err != nil {
				yield(zero, err)
				return
			}

			for _, item := range items {
				if !yield(item, nil) {
					return
				}
			}

			if len(items) < perPage {
				return
			}
		}
	}
}

// Paginate walks a page-numbered endpoint that returns a JSON array, yielding
// one item at a time and fetching pages lazily. Iteration stops after a page
// returns fewer than perPage items, after the first error, when the context is
// done, or when the caller breaks out of the loop.
//
// perPage is clamped to 100, the largest page the server honours. A larger
// request would come back clamped to 100 anyway, and that short page would be
// mistaken for the end of the data. A non-positive perPage uses 50.
//
// The error value is non-nil at most once, on the final iteration.
func Paginate[T any](ctx context.Context, c *Client, path string, query url.Values, perPage int) iter.Seq2[T, error] {
	return paginateWith(ctx, perPage, func(page, size int) ([]T, error) {
		var items []T
		if err := c.Get(ctx, path, pageQuery(query, page, size), &items); err != nil {
			return nil, err
		}
		return items, nil
	})
}

// All iterates every conversation matching params, fetching pages lazily.
//
// params.PerPage sets the page size, clamped to 100; the page number in params
// is ignored, since iteration starts from the first page.
func (s *ConversationsService) All(ctx context.Context, params *ConversationListParams) iter.Seq2[Conversation, error] {
	query := params.toQuery()
	query.Del("page")
	query.Del("per_page")
	perPage := 0
	if params != nil {
		perPage = params.PerPage
	}
	return Paginate[Conversation](ctx, s.client, "/api/conversations", query, perPage)
}

// All iterates every contact matching params, fetching pages lazily.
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
	return Paginate[Contact](ctx, s.client, "/api/contacts", query, perPage)
}

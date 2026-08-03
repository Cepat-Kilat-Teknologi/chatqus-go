package omnistream

import (
	"context"
	"iter"
	"maps"
	"net/url"
	"strconv"
)

// defaultPageSize is used when a caller passes a non-positive perPage.
const defaultPageSize = 50

// Paginate walks a page-numbered endpoint that returns a JSON array, yielding
// one item at a time and fetching pages lazily. Iteration stops after a page
// returns fewer than perPage items, after the first error, when the context is
// done, or when the caller breaks out of the loop.
//
// The error value is non-nil at most once, on the final iteration.
func Paginate[T any](ctx context.Context, c *Client, path string, query url.Values, perPage int) iter.Seq2[T, error] {
	if perPage <= 0 {
		perPage = defaultPageSize
	}
	return func(yield func(T, error) bool) {
		for page := 1; ; page++ {
			if err := ctx.Err(); err != nil {
				var zero T
				yield(zero, err)
				return
			}

			pageQuery := url.Values{}
			maps.Copy(pageQuery, query)
			pageQuery.Set("page", strconv.Itoa(page))
			pageQuery.Set("per_page", strconv.Itoa(perPage))

			var items []T
			if err := c.Get(ctx, path, pageQuery, &items); err != nil {
				var zero T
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

// All iterates every conversation matching params, fetching pages lazily.
func (s *ConversationsService) All(ctx context.Context, params *ConversationListParams) iter.Seq2[Conversation, error] {
	query := params.toQuery()
	perPage := defaultPageSize
	if params != nil && params.PerPage > 0 {
		perPage = params.PerPage
	}
	query.Del("page")
	query.Del("per_page")
	return Paginate[Conversation](ctx, s.client, "/api/conversations", query, perPage)
}

// All iterates every contact matching params, fetching pages lazily.
func (s *ContactsService) All(ctx context.Context, params *ContactListParams) iter.Seq2[Contact, error] {
	query := params.toQuery()
	perPage := defaultPageSize
	if params != nil && params.PerPage > 0 {
		perPage = params.PerPage
	}
	query.Del("page")
	query.Del("per_page")
	return Paginate[Contact](ctx, s.client, "/api/contacts", query, perPage)
}

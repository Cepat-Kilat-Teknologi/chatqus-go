package omnistream

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// MessagesService accesses message endpoints that span conversations.
type MessagesService struct{ client *Client }

// MessageSearchParams filters a full-text message search. Query is required;
// every other zero-valued field is omitted from the request.
type MessageSearchParams struct {
	// Query is the text matched against message content. Required, and must
	// contain more than whitespace.
	Query string
	// ConversationID scopes the search to a single conversation.
	ConversationID string
	// Channel filters by "whatsapp", "instagram", "email", or "messenger".
	Channel string
	// Direction filters to inbound or outbound messages.
	Direction MessageDirection
	// From is the ISO 8601 start of a created-at range filter.
	From string
	// To is the ISO 8601 end of a created-at range filter.
	To string
	// Page is 1-based. Zero means the server default of 1.
	Page int
	// PerPage is clamped to 1..50 by the server. Zero means its default of 20.
	PerPage int
}

func (p *MessageSearchParams) toQuery() url.Values {
	q := url.Values{}
	if p == nil {
		return q
	}
	if p.Query != "" {
		q.Set("q", p.Query)
	}
	if p.ConversationID != "" {
		q.Set("conversation_id", p.ConversationID)
	}
	if p.Channel != "" {
		q.Set("channel", p.Channel)
	}
	if p.Direction != "" {
		q.Set("direction", string(p.Direction))
	}
	if p.From != "" {
		q.Set("from", p.From)
	}
	if p.To != "" {
		q.Set("to", p.To)
	}
	if p.Page > 0 {
		q.Set("page", strconv.Itoa(p.Page))
	}
	if p.PerPage > 0 {
		q.Set("per_page", strconv.Itoa(p.PerPage))
	}
	return q
}

// Search runs a full-text search over message content across conversations,
// returning one page of hits with the totals.
//
// params must be non-nil and carry a Query with at least one non-whitespace
// character: the server trims the query and answers a blank one with an empty
// page, so the SDK rejects it rather than spending a round trip on it.
func (s *MessagesService) Search(ctx context.Context, params *MessageSearchParams) (*MessageSearchPage, error) {
	if params == nil || strings.TrimSpace(params.Query) == "" {
		return nil, errors.New("omnistream: search query must not be empty")
	}
	var out MessageSearchPage
	if err := s.client.Get(ctx, "/api/messages/search", params.toQuery(), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

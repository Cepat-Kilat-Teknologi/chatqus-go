package omnistream

import (
	"context"
	"errors"
	"net/url"
	"strconv"
)

// MessagesService accesses message endpoints that span conversations.
type MessagesService struct{ client *Client }

// Search runs a full-text search over message content. A limit of zero uses
// the server default.
func (s *MessagesService) Search(ctx context.Context, query string, limit int) ([]Message, error) {
	if query == "" {
		return nil, errors.New("omnistream: search query must not be empty")
	}
	q := url.Values{"q": {query}}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var out []Message
	if err := s.client.Get(ctx, "/api/messages/search", q, &out); err != nil {
		return nil, err
	}
	return out, nil
}

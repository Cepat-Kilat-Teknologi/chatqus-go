package chatqus

import (
	"context"
	"net/url"
	"strconv"
)

// ConversationsService accesses the conversation endpoints.
type ConversationsService struct{ client *Client }

// ConversationListParams filters a conversation listing. Zero-valued fields
// are omitted from the request.
type ConversationListParams struct {
	// Status filters by lifecycle state.
	Status ConversationStatus
	// AssignedAgentID filters to one agent's conversations.
	AssignedAgentID string
	// Page is 1-based. Zero means the server default.
	Page int
	// PerPage is capped at 100 by the server. Zero means the server default.
	PerPage int
}

func (p *ConversationListParams) toQuery() url.Values {
	q := url.Values{}
	if p == nil {
		return q
	}
	if p.Status != "" {
		q.Set("status", string(p.Status))
	}
	if p.AssignedAgentID != "" {
		q.Set("assigned_agent_id", p.AssignedAgentID)
	}
	if p.Page > 0 {
		q.Set("page", strconv.Itoa(p.Page))
	}
	if p.PerPage > 0 {
		q.Set("per_page", strconv.Itoa(p.PerPage))
	}
	return q
}

// MessageListParams pages backwards through a conversation's messages: each
// page is older than the one before, while the messages inside a page are in
// ascending chronological order.
type MessageListParams struct {
	// Cursor is the next_cursor from the previous page.
	Cursor string
	// Limit is capped at 100 by the server. Zero means the server default.
	Limit int
}

func (p *MessageListParams) toQuery() url.Values {
	q := url.Values{}
	if p == nil {
		return q
	}
	if p.Cursor != "" {
		q.Set("cursor", p.Cursor)
	}
	if p.Limit > 0 {
		q.Set("limit", strconv.Itoa(p.Limit))
	}
	return q
}

// List returns conversations visible to the calling key. Agents see their own
// and unassigned conversations; supervisors and admins see all.
func (s *ConversationsService) List(ctx context.Context, params *ConversationListParams) ([]Conversation, error) {
	var out []Conversation
	if err := s.client.Get(ctx, "/api/conversations", params.toQuery(), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Get returns a single conversation by ID.
func (s *ConversationsService) Get(ctx context.Context, id string) (*Conversation, error) {
	var out Conversation
	path := "/api/conversations/" + url.PathEscape(id)
	if err := s.client.Get(ctx, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Messages returns one cursor-paginated page of a conversation's messages,
// oldest first within the page. Follow NextCursor to walk further back in time.
func (s *ConversationsService) Messages(ctx context.Context, id string, params *MessageListParams) (*MessageListResponse, error) {
	var out MessageListResponse
	path := "/api/conversations/" + url.PathEscape(id) + "/messages"
	if err := s.client.Get(ctx, path, params.toQuery(), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SendMessage queues an outbound message. Pass WithIdempotencyKey (or set
// req.ClientMessageID) so a transient failure can be retried without sending
// twice: such a send is retried after a network error, a 5xx or a 409
// send_in_progress, and the server answers a repeat of a send that already
// went out with the stored message. Without one, only a 429 with a
// Retry-After is retried.
func (s *ConversationsService) SendMessage(ctx context.Context, id string, req SendMessageRequest, opts ...RequestOption) (*Message, error) {
	if req.ClientMessageID == "" {
		if key := newRequestConfig(opts).idempotencyKey; isClientMessageID(key) {
			req.ClientMessageID = key
		}
	}
	if req.ClientMessageID != "" {
		// A full slice expression, so the caller's backing array is never written.
		opts = append(opts[:len(opts):len(opts)], repeatableSend())
	}
	var out Message
	path := "/api/conversations/" + url.PathEscape(id) + "/messages"
	if err := s.client.Post(ctx, path, req, &out, opts...); err != nil {
		return nil, err
	}
	return &out, nil
}

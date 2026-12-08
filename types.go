package chatqus

import (
	"encoding/json"
	"fmt"
	"time"
)

// ConversationStatus is the lifecycle state of a conversation.
type ConversationStatus string

// Conversation statuses. These are the only three the server accepts; filtering
// on anything else is rejected with a 400 before the handler runs.
const (
	// ConversationOpen is active and visible in the inbox.
	ConversationOpen ConversationStatus = "open"
	// ConversationSnoozed is temporarily hidden, and reopens by itself once
	// its snooze deadline passes.
	ConversationSnoozed ConversationStatus = "snoozed"
	// ConversationResolved is closed.
	ConversationResolved ConversationStatus = "resolved"
)

// MessageDirection reports whether a message came from the customer or the business.
type MessageDirection string

// Message directions.
const (
	DirectionInbound  MessageDirection = "inbound"
	DirectionOutbound MessageDirection = "outbound"
)

// MessageType is the media kind of a message.
type MessageType string

// Message types.
const (
	MessageTypeText     MessageType = "text"
	MessageTypeImage    MessageType = "image"
	MessageTypeDocument MessageType = "document"
	MessageTypeTemplate MessageType = "template"
	MessageTypeAudio    MessageType = "audio"
	MessageTypeVideo    MessageType = "video"
	MessageTypeLocation MessageType = "location"
	MessageTypeSticker  MessageType = "sticker"
	// MessageTypeContacts is a shared contact card.
	MessageTypeContacts MessageType = "contacts"
	// MessageTypePostback is a button or quick-reply tap.
	MessageTypePostback MessageType = "postback"
	MessageTypeUnknown  MessageType = "unknown"
)

// MessageStatus is the delivery state of a message.
type MessageStatus string

// Message delivery statuses.
const (
	StatusPending   MessageStatus = "pending"
	StatusSent      MessageStatus = "sent"
	StatusDelivered MessageStatus = "delivered"
	StatusRead      MessageStatus = "read"
	StatusFailed    MessageStatus = "failed"
)

// Assignee is a human agent or AI agent attached to a conversation.
type Assignee struct {
	// AgentID is set when this assignee is a human agent.
	AgentID *string `json:"agent_id,omitempty"`
	// AIAgentID is set when this assignee is an AI agent.
	AIAgentID *string `json:"ai_agent_id,omitempty"`
	// Name is the display name of the human or AI agent.
	Name *string `json:"name,omitempty"`
	// Kind discriminates the two: "human" or "ai".
	Kind string `json:"kind"`
}

// Conversation is a customer conversation with denormalised contact fields.
type Conversation struct {
	ID                string             `json:"id"`
	ContactID         string             `json:"contact_id"`
	AssignedAgentID   *string            `json:"assigned_agent_id,omitempty"`
	AssignedAgentName *string            `json:"assigned_agent_name,omitempty"`
	Status            ConversationStatus `json:"status"`
	LastMessageAt     time.Time          `json:"last_message_at"`
	UnreadCount       int                `json:"unread_count"`
	CreatedAt         time.Time          `json:"created_at"`
	UpdatedAt         time.Time          `json:"updated_at"`
	ContactName       *string            `json:"contact_name,omitempty"`
	ContactPhone      *string            `json:"contact_phone,omitempty"`
	ContactChannel    string             `json:"contact_channel"`
	// Assignees lists every co-assignee; AssignedAgentID remains the
	// denormalised primary.
	Assignees []Assignee `json:"assignees,omitempty"`
}

// Message is a single chat message.
type Message struct {
	// ID is the MongoDB ObjectId as a hex string.
	//
	// On the wire it arrives as MongoDB extended JSON — `{"$oid": "<hex>"}` —
	// because the server serialises a bson ObjectId directly. Message's
	// UnmarshalJSON flattens that, so callers only ever see the hex.
	ID             string           `json:"_id,omitempty"`
	ConversationID string           `json:"conversation_id"`
	ExternalID     *string          `json:"external_id,omitempty"`
	Direction      MessageDirection `json:"direction"`
	Type           MessageType      `json:"type"`
	// Content is free-form JSON whose shape depends on Type. Use Text for
	// text messages.
	Content     json.RawMessage `json:"content"`
	Status      MessageStatus   `json:"status"`
	SenderPhone *string         `json:"sender_phone,omitempty"`
	// SentByAgentID identifies the agent who sent an outbound message.
	SentByAgentID *string `json:"sent_by_agent_id,omitempty"`
	// SentByAgentName is that agent's display name.
	SentByAgentName *string `json:"sent_by_agent_name,omitempty"`
	// ErrorMessage is set only when Status is StatusFailed.
	ErrorMessage *string         `json:"error_message,omitempty"`
	ErrorCode    *string         `json:"error_code,omitempty"`
	ErrorSource  *string         `json:"error_source,omitempty"`
	ErrorDetails json.RawMessage `json:"error_details,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
}

// UnmarshalJSON decodes a message, accepting either form of the `_id` field.
//
// The server emits a bson ObjectId as MongoDB extended JSON, `{"$oid": "<hex>"}`,
// on the conversation-messages endpoint, while the search endpoint emits the
// bare hex string. Decoding `_id` straight into a Go string fails on the
// former with "cannot unmarshal object into ... of type string", so both
// shapes are handled here and flattened to the hex.
func (m *Message) UnmarshalJSON(data []byte) error {
	// A distinct type breaks the recursion into this method.
	type messageAlias Message
	var raw struct {
		messageAlias
		ID json.RawMessage `json:"_id"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*m = Message(raw.messageAlias)

	id, err := decodeObjectID(raw.ID)
	if err != nil {
		return err
	}
	m.ID = id
	return nil
}

// decodeObjectID reads a MongoDB ObjectId in either the bare-hex or the
// extended-JSON form. An absent or null value yields the empty string.
func decodeObjectID(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var hex string
	if err := json.Unmarshal(raw, &hex); err == nil {
		return hex, nil
	}
	var extended struct {
		OID string `json:"$oid"`
	}
	if err := json.Unmarshal(raw, &extended); err != nil {
		return "", fmt.Errorf("chatqus: decode message _id: %w", err)
	}
	return extended.OID, nil
}

// Text decodes the message content as a text payload, returning false when the
// content is absent, is not JSON, or carries no text.
//
// It accepts both keys the platform uses. Outbound sends built by TextMessage
// carry "text", which the gateway prefers; every message the API returns
// carries "body", because that is what the channel engines normalise inbound
// and outbound content to before storing it. A reader that only looked for
// "text" would return false for every stored message.
func (m Message) Text() (string, bool) {
	if len(m.Content) == 0 {
		return "", false
	}
	var payload struct {
		Text *string `json:"text"`
		Body *string `json:"body"`
	}
	if err := json.Unmarshal(m.Content, &payload); err != nil {
		return "", false
	}
	switch {
	case payload.Text != nil:
		return *payload.Text, true
	case payload.Body != nil:
		return *payload.Body, true
	default:
		return "", false
	}
}

// MessageListResponse is one cursor-paginated page of messages.
//
// The two orderings differ, which is easy to get wrong: within a page,
// Messages is in ascending chronological order, oldest first. Successive pages
// walk backwards in time, each one older than the last — following NextCursor
// loads older history, the way a chat transcript scrolls up.
type MessageListResponse struct {
	Messages []Message `json:"messages"`
	// NextCursor is a MongoDB ObjectId hex string, nil on the last page.
	NextCursor *string `json:"next_cursor,omitempty"`
	HasMore    bool    `json:"has_more"`
}

// MessageSearchResult is one hit from a cross-conversation message search.
//
// It is deliberately not a Message: the search endpoint returns a highlighted
// snippet and denormalised contact context, and carries no delivery status,
// provider ID, or failure detail. Fetch the conversation's messages if those
// are needed.
type MessageSearchResult struct {
	// ID is the MongoDB ObjectId hex string.
	ID             string           `json:"_id"`
	ConversationID string           `json:"conversation_id"`
	Direction      MessageDirection `json:"direction"`
	Type           MessageType      `json:"type"`
	// Content is free-form JSON whose shape depends on Type.
	Content json.RawMessage `json:"content"`
	// Snippet is the matched text wrapped in <mark> tags by the server. It is
	// an HTML fragment built from customer-supplied content — escape
	// everything outside the marks before rendering it.
	Snippet   string    `json:"snippet"`
	CreatedAt time.Time `json:"created_at"`
	// ContactName is the display name from the associated conversation.
	ContactName *string `json:"contact_name,omitempty"`
	// ContactPhone is the phone number from the associated conversation.
	ContactPhone *string `json:"contact_phone,omitempty"`
	// Channel is "whatsapp", "instagram", "email", or "messenger".
	Channel *string `json:"channel,omitempty"`
}

// MessageSearchPage is one page of search hits with its pagination totals.
type MessageSearchPage struct {
	// Results holds the hits on this page.
	Results []MessageSearchResult `json:"results"`
	// Total is the number of matching messages across all pages.
	Total int64 `json:"total"`
	// Page is the 1-based number of this page.
	Page int64 `json:"page"`
	// PerPage is the page size the server actually applied, clamped to 50.
	PerPage int64 `json:"per_page"`
	// TotalPages is the number of pages at this page size.
	TotalPages int64 `json:"total_pages"`
}

// SendMessageRequest is the body of an outbound send.
type SendMessageRequest struct {
	Type MessageType `json:"type"`
	// Content is free-form JSON matching Type. Build it with TextMessage or
	// ImageMessage, or marshal your own.
	Content json.RawMessage `json:"content"`
	// ClientMessageID is your own UUID for this send. A repeat with the same
	// id gets back the message the first request stored, not a second copy,
	// so SendMessage retries a send that has one. WithIdempotencyKey fills it
	// in when empty.
	ClientMessageID string `json:"client_message_id,omitempty"`
}

// TextMessage builds a plain-text send request.
func TextMessage(text string) SendMessageRequest {
	content, err := json.Marshal(struct {
		Text string `json:"text"`
	}{Text: text})
	if err != nil {
		// Marshalling a struct of strings cannot fail.
		panic("chatqus: marshal text content: " + err.Error())
	}
	return SendMessageRequest{Type: MessageTypeText, Content: content}
}

// ImageMessage builds an image send request. An empty caption is omitted.
func ImageMessage(url, caption string) SendMessageRequest {
	content, err := json.Marshal(struct {
		URL     string `json:"url"`
		Caption string `json:"caption,omitempty"`
	}{URL: url, Caption: caption})
	if err != nil {
		panic("chatqus: marshal image content: " + err.Error())
	}
	return SendMessageRequest{Type: MessageTypeImage, Content: content}
}

// Contact is a customer record.
type Contact struct {
	ID          string  `json:"id"`
	PhoneNumber *string `json:"phone_number,omitempty"`
	Name        *string `json:"name,omitempty"`
	Email       *string `json:"email,omitempty"`
	// ChannelSource is "whatsapp", "instagram", or "email".
	ChannelSource string    `json:"channel_source"`
	Tags          []string  `json:"tags"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// ContactPage is one page of a contact listing, the pagination envelope the
// contacts endpoint wraps its rows in. Unlike conversations, which come back
// as a bare JSON array, contacts always arrive inside this envelope.
type ContactPage struct {
	// Data holds the contacts on this page.
	Data []Contact `json:"data"`
	// Total is the number of contacts matching the filters, across all pages.
	Total int64 `json:"total"`
	// Page is the 1-based number of this page.
	Page int64 `json:"page"`
	// PerPage is the page size the server actually applied, clamped to 100.
	PerPage int64 `json:"per_page"`
	// TotalPages is the number of pages at this page size.
	TotalPages int64 `json:"total_pages"`
}

// WaTemplate is a WhatsApp message template.
type WaTemplate struct {
	ID             string  `json:"id"`
	MetaTemplateID *string `json:"meta_template_id,omitempty"`
	// WabaID is the WhatsApp Business Account ID.
	WabaID string `json:"waba_id"`
	Name   string `json:"name"`
	// Language is a BCP-47 code such as "id" or "en_US".
	Language string `json:"language"`
	// Category is MARKETING, UTILITY, or AUTHENTICATION.
	Category string `json:"category"`
	// Status is APPROVED, PENDING, REJECTED, PAUSED, or DISABLED.
	Status string `json:"status"`
	// Components is Meta's component array (HEADER, BODY, FOOTER, BUTTONS).
	Components     json.RawMessage `json:"components"`
	HeaderMediaURL *string         `json:"header_media_url,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

// APIKey is an API credential belonging to an agent.
type APIKey struct {
	ID      string `json:"id"`
	AgentID string `json:"agent_id"`
	Name    string `json:"name"`
	// KeyType is "rest" or "webhook_signing".
	KeyType string `json:"key_type"`
	// KeyPrefix is the non-secret leading portion of the plaintext key.
	KeyPrefix string          `json:"key_prefix"`
	Scopes    json.RawMessage `json:"scopes"`
	// AllowedIPs restricts the source IPs accepted for a "rest" key. Empty
	// means any IP is accepted.
	AllowedIPs []string   `json:"allowed_ips,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	IsActive   bool       `json:"is_active"`
	CreatedAt  time.Time  `json:"created_at"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

// CreateAPIKeyRequest is the body for creating an API key.
type CreateAPIKeyRequest struct {
	Name string `json:"name"`
	// KeyType is "rest" or "webhook_signing".
	KeyType    string     `json:"key_type"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	AllowedIPs []string   `json:"allowed_ips,omitempty"`
}

// APIKeyCreateResponse carries the created key plus its plaintext value, which
// the API returns exactly once.
type APIKeyCreateResponse struct {
	Key APIKey `json:"key"`
	// PlaintextKey is shown only at creation time. Store it securely.
	PlaintextKey string `json:"plaintext_key"`
}

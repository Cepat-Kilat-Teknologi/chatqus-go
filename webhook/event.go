package webhook

import (
	"encoding/json"
	"time"
)

// EventType identifies what happened.
type EventType string

// Event types emitted by the OmniStream webhook dispatcher.
const (
	EventMessageReceived      EventType = "message.received"
	EventMessageSent          EventType = "message.sent"
	EventMessageStatus        EventType = "message.status"
	EventConversationCreated  EventType = "conversation.created"
	EventConversationResolved EventType = "conversation.resolved"
	EventConversationAssigned EventType = "conversation.assigned"
)

// MessagePreview is the abbreviated message carried by an event.
//
// It is not the same shape as the REST API's message resource: the preview
// carries a truncated ContentPreview instead of the full content, and its
// type field is named msg_type on the wire.
type MessagePreview struct {
	// ID is the MongoDB ObjectId hex string.
	ID string `json:"id"`
	// Direction is "inbound" or "outbound".
	Direction string `json:"direction"`
	// Type is the media kind: "text", "image", and so on.
	Type string `json:"msg_type"`
	// ContentPreview is a short rendering of the message content.
	ContentPreview string `json:"content_preview"`
	// Status carries the new delivery status on message.status events.
	Status *string `json:"status,omitempty"`
	// ExternalID is the provider's message ID, such as a WhatsApp wamid.
	ExternalID *string `json:"external_id,omitempty"`
	// ErrorMessage is set on a failed delivery.
	ErrorMessage *string `json:"error_message,omitempty"`
	// ErrorCode is the provider error code on a failed delivery.
	ErrorCode *string `json:"error_code,omitempty"`
	// ErrorSource is "meta", "smtp", or "system".
	ErrorSource *string   `json:"error_source,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// EventData is the payload body of an event.
type EventData struct {
	ConversationID  string          `json:"conversation_id"`
	ContactID       string          `json:"contact_id"`
	AssignedAgentID *string         `json:"assigned_agent_id,omitempty"`
	Message         *MessagePreview `json:"message,omitempty"`
}

// Event is one delivered webhook.
type Event struct {
	Type      EventType `json:"event_type"`
	Timestamp time.Time `json:"timestamp"`
	Data      EventData `json:"data"`
	// Raw is the exact request body, so fields this SDK does not yet model
	// stay reachable.
	Raw json.RawMessage `json:"-"`
}

package omnistream

import (
	"encoding/json"
	"testing"
)

func TestConversationUnmarshal(t *testing.T) {
	raw := `{
		"id": "11111111-1111-1111-1111-111111111111",
		"contact_id": "22222222-2222-2222-2222-222222222222",
		"assigned_agent_id": null,
		"status": "open",
		"last_message_at": "2026-08-03T07:00:00Z",
		"unread_count": 3,
		"created_at": "2026-08-01T07:00:00Z",
		"updated_at": "2026-08-03T07:00:00Z",
		"contact_name": "Budi",
		"contact_channel": "whatsapp",
		"assignees": [{"agent_id": "33333333-3333-3333-3333-333333333333", "kind": "human"}]
	}`
	var c Conversation
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if c.Status != ConversationOpen {
		t.Errorf("Status = %q, want %q", c.Status, ConversationOpen)
	}
	if c.AssignedAgentID != nil {
		t.Errorf("AssignedAgentID = %v, want nil", c.AssignedAgentID)
	}
	if c.ContactName == nil || *c.ContactName != "Budi" {
		t.Errorf("ContactName = %v, want \"Budi\"", c.ContactName)
	}
	if c.UnreadCount != 3 {
		t.Errorf("UnreadCount = %d, want 3", c.UnreadCount)
	}
	if len(c.Assignees) != 1 || c.Assignees[0].Kind != "human" {
		t.Errorf("Assignees = %+v, want one human assignee", c.Assignees)
	}
	if c.LastMessageAt.Year() != 2026 {
		t.Errorf("LastMessageAt = %v, want a 2026 timestamp", c.LastMessageAt)
	}
}

// The server's conversation_status enum is exactly open / snoozed / resolved
// (omni_common::models::conversation::ConversationStatus). A value outside that
// set is rejected by axum's Query extractor with a 400 before the handler runs,
// so exporting one would hand callers a filter that cannot work.
func TestConversationStatusConstantsMatchServerEnum(t *testing.T) {
	for got, want := range map[ConversationStatus]string{
		ConversationOpen:     "open",
		ConversationSnoozed:  "snoozed",
		ConversationResolved: "resolved",
	} {
		if string(got) != want {
			t.Errorf("constant = %q, want %q", got, want)
		}
	}
}

func TestConversationUnmarshalSnoozed(t *testing.T) {
	var c Conversation
	if err := json.Unmarshal([]byte(`{"status":"snoozed"}`), &c); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if c.Status != ConversationSnoozed {
		t.Errorf("Status = %q, want %q", c.Status, ConversationSnoozed)
	}
}

// The server emits contacts and postback alongside the media kinds
// (omni_common::models::message::MessageType).
func TestMessageTypeConstantsCoverServerEnum(t *testing.T) {
	for got, want := range map[MessageType]string{
		MessageTypeText:     "text",
		MessageTypeImage:    "image",
		MessageTypeDocument: "document",
		MessageTypeTemplate: "template",
		MessageTypeAudio:    "audio",
		MessageTypeVideo:    "video",
		MessageTypeLocation: "location",
		MessageTypeSticker:  "sticker",
		MessageTypeContacts: "contacts",
		MessageTypePostback: "postback",
		MessageTypeUnknown:  "unknown",
	} {
		if string(got) != want {
			t.Errorf("constant = %q, want %q", got, want)
		}
	}
}

func TestMessageUnmarshalPostbackType(t *testing.T) {
	var m Message
	if err := json.Unmarshal([]byte(`{"type":"postback"}`), &m); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if m.Type != MessageTypePostback {
		t.Errorf("Type = %q, want %q", m.Type, MessageTypePostback)
	}
}

func TestMessageText(t *testing.T) {
	m := Message{Content: json.RawMessage(`{"text":"halo"}`)}
	got, ok := m.Text()
	if !ok || got != "halo" {
		t.Errorf("Text() = (%q, %v), want (\"halo\", true)", got, ok)
	}

	noText := Message{Content: json.RawMessage(`{"url":"https://example.test/a.png"}`)}
	if _, ok := noText.Text(); ok {
		t.Error("Text() on an image payload returned ok=true, want false")
	}

	invalid := Message{Content: json.RawMessage(`not json`)}
	if _, ok := invalid.Text(); ok {
		t.Error("Text() on invalid JSON returned ok=true, want false")
	}

	empty := Message{}
	if _, ok := empty.Text(); ok {
		t.Error("Text() on a nil Content returned ok=true, want false")
	}
}

func TestTextMessage(t *testing.T) {
	req := TextMessage("halo")
	if req.Type != MessageTypeText {
		t.Errorf("Type = %q, want %q", req.Type, MessageTypeText)
	}
	encoded, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	want := `{"type":"text","content":{"text":"halo"}}`
	if string(encoded) != want {
		t.Errorf("Marshal = %s, want %s", encoded, want)
	}
}

// Quotes and backslashes must be escaped by the JSON encoder, not concatenated.
func TestTextMessageEscapesContent(t *testing.T) {
	req := TextMessage(`say "hi" \ bye`)
	var probe struct {
		Content struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	encoded, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if err := json.Unmarshal(encoded, &probe); err != nil {
		t.Fatalf("round-trip Unmarshal: %v", err)
	}
	if probe.Content.Text != `say "hi" \ bye` {
		t.Errorf("round-tripped text = %q, want %q", probe.Content.Text, `say "hi" \ bye`)
	}
}

func TestImageMessage(t *testing.T) {
	req := ImageMessage("https://example.test/a.png", "caption")
	if req.Type != MessageTypeImage {
		t.Errorf("Type = %q, want %q", req.Type, MessageTypeImage)
	}
	var probe struct {
		URL     string `json:"url"`
		Caption string `json:"caption"`
	}
	if err := json.Unmarshal(req.Content, &probe); err != nil {
		t.Fatalf("Unmarshal content: %v", err)
	}
	if probe.URL != "https://example.test/a.png" || probe.Caption != "caption" {
		t.Errorf("content = %+v, want url and caption set", probe)
	}
}

func TestAPIKeyUnmarshalNullableTimes(t *testing.T) {
	raw := `{
		"id": "11111111-1111-1111-1111-111111111111",
		"agent_id": "22222222-2222-2222-2222-222222222222",
		"name": "ops",
		"key_type": "rest",
		"key_prefix": "os_00000000_abcdef12",
		"scopes": ["conversations.read"],
		"allowed_ips": ["203.0.113.0/24"],
		"last_used_at": null,
		"expires_at": null,
		"is_active": true,
		"created_at": "2026-08-01T07:00:00Z",
		"revoked_at": null
	}`
	var k APIKey
	if err := json.Unmarshal([]byte(raw), &k); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if k.LastUsedAt != nil || k.ExpiresAt != nil || k.RevokedAt != nil {
		t.Error("nullable timestamps should unmarshal to nil, not zero time")
	}
	if len(k.AllowedIPs) != 1 || k.AllowedIPs[0] != "203.0.113.0/24" {
		t.Errorf("AllowedIPs = %v, want [203.0.113.0/24]", k.AllowedIPs)
	}
}

// The conversation-messages endpoint serialises a bson ObjectId as MongoDB
// extended JSON. Decoding `_id` straight into a string fails against the live
// API — this is the shape staging actually returns.
func TestMessageUnmarshalExtendedJSONObjectID(t *testing.T) {
	raw := `{
		"_id": {"$oid": "6a633aa238e98042e7f8a85c"},
		"conversation_id": "6231a4f8-5d57-4526-b3aa-8554bd585700",
		"direction": "outbound",
		"type": "text",
		"content": {"body": "halo"},
		"status": "delivered",
		"sent_by_agent_id": "cb8611b2-6527-4502-bd37-36e237e3ae6d",
		"sent_by_agent_name": "Dina",
		"created_at": "2026-07-24T04:00:03.676588407Z"
	}`
	var m Message
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if m.ID != "6a633aa238e98042e7f8a85c" {
		t.Errorf("ID = %q, want the flattened hex", m.ID)
	}
	if m.Status != StatusDelivered {
		t.Errorf("Status = %q, want delivered", m.Status)
	}
	if m.SentByAgentName == nil || *m.SentByAgentName != "Dina" {
		t.Errorf("SentByAgentName = %v, want \"Dina\"", m.SentByAgentName)
	}
	if m.CreatedAt.Year() != 2026 {
		t.Errorf("CreatedAt = %v, want a 2026 timestamp", m.CreatedAt)
	}
}

// The search endpoint emits the bare hex instead, so both forms must decode.
func TestMessageUnmarshalBareHexObjectID(t *testing.T) {
	var m Message
	if err := json.Unmarshal([]byte(`{"_id":"6a62e2736fe73edc133368b0","conversation_id":"c1","direction":"inbound","type":"text","content":{},"status":"read","created_at":"2026-07-24T03:56:34Z"}`), &m); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if m.ID != "6a62e2736fe73edc133368b0" {
		t.Errorf("ID = %q, want the bare hex preserved", m.ID)
	}
}

func TestMessageUnmarshalMissingOrNullObjectID(t *testing.T) {
	for _, raw := range []string{
		`{"conversation_id":"c1","direction":"inbound","type":"text","content":{},"status":"read","created_at":"2026-07-24T03:56:34Z"}`,
		`{"_id":null,"conversation_id":"c1","direction":"inbound","type":"text","content":{},"status":"read","created_at":"2026-07-24T03:56:34Z"}`,
	} {
		var m Message
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatalf("Unmarshal(%s): %v", raw[:20], err)
		}
		if m.ID != "" {
			t.Errorf("ID = %q, want empty", m.ID)
		}
	}
}

func TestMessageUnmarshalRejectsUnusableObjectID(t *testing.T) {
	var m Message
	err := json.Unmarshal([]byte(`{"_id":12345,"conversation_id":"c1","direction":"inbound","type":"text","content":{},"status":"read","created_at":"2026-07-24T03:56:34Z"}`), &m)
	if err == nil {
		t.Error("Unmarshal of a numeric _id returned nil error, want an error")
	}
}

// Every message the API returns carries "body", not "text" — a reader that
// only looked for "text" would return false for all real data.
func TestMessageTextReadsBody(t *testing.T) {
	m := Message{Content: json.RawMessage(`{"body":"halo"}`)}
	got, ok := m.Text()
	if !ok || got != "halo" {
		t.Errorf("Text() = (%q, %v), want (\"halo\", true)", got, ok)
	}
}

func TestMessageTextPrefersTextOverBody(t *testing.T) {
	m := Message{Content: json.RawMessage(`{"text":"dari text","body":"dari body"}`)}
	got, ok := m.Text()
	if !ok || got != "dari text" {
		t.Errorf("Text() = (%q, %v), want (\"dari text\", true)", got, ok)
	}
}

// A template payload carries "body" alongside other keys and is still readable.
func TestMessageTextOnTemplatePayload(t *testing.T) {
	m := Message{Content: json.RawMessage(`{"name":"hello_world","language":{"code":"en_US"},"body":"Welcome"}`)}
	got, ok := m.Text()
	if !ok || got != "Welcome" {
		t.Errorf("Text() = (%q, %v), want (\"Welcome\", true)", got, ok)
	}
}

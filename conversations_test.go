package chatqus

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"
)

func TestConversationListParamsToQuery(t *testing.T) {
	var nilParams *ConversationListParams
	if got := nilParams.toQuery(); len(got) != 0 {
		t.Errorf("nil params toQuery() = %v, want empty", got)
	}

	empty := (&ConversationListParams{}).toQuery()
	if len(empty) != 0 {
		t.Errorf("zero params toQuery() = %v, want empty — zero values must be omitted", empty)
	}

	full := (&ConversationListParams{
		Status:          ConversationSnoozed,
		AssignedAgentID: "agent-1",
		Page:            2,
		PerPage:         50,
	}).toQuery()
	want := url.Values{
		"status":            {"snoozed"},
		"assigned_agent_id": {"agent-1"},
		"page":              {"2"},
		"per_page":          {"50"},
	}
	if full.Encode() != want.Encode() {
		t.Errorf("toQuery() = %v, want %v", full, want)
	}
}

func TestMessageListParamsToQuery(t *testing.T) {
	var nilParams *MessageListParams
	if got := nilParams.toQuery(); len(got) != 0 {
		t.Errorf("nil params toQuery() = %v, want empty", got)
	}

	empty := (&MessageListParams{}).toQuery()
	if len(empty) != 0 {
		t.Errorf("zero params toQuery() = %v, want empty — zero values must be omitted", empty)
	}

	full := (&MessageListParams{Cursor: "xyz", Limit: 10}).toQuery()
	want := url.Values{
		"cursor": {"xyz"},
		"limit":  {"10"},
	}
	if full.Encode() != want.Encode() {
		t.Errorf("toQuery() = %v, want %v", full, want)
	}
}

func TestConversationsList(t *testing.T) {
	var gotPath, gotQuery string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		_, _ = w.Write([]byte(`[{"id":"c1","contact_id":"k1","status":"open","contact_channel":"whatsapp"}]`))
	})

	convs, err := c.Conversations.List(context.Background(), &ConversationListParams{Status: ConversationOpen})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if gotPath != "/api/conversations" || gotQuery != "status=open" {
		t.Errorf("request = %s?%s, want /api/conversations?status=open", gotPath, gotQuery)
	}
	if len(convs) != 1 || convs[0].ID != "c1" {
		t.Errorf("convs = %+v, want one conversation c1", convs)
	}
}

func TestConversationsListPropagatesError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"api key revoked","code":401}}`))
	})

	convs, err := c.Conversations.List(context.Background(), nil)
	if !IsAuthError(err) {
		t.Errorf("err = %v, want a 401 APIError", err)
	}
	if convs != nil {
		t.Errorf("convs = %+v, want nil", convs)
	}
}

func TestConversationsGetEscapesID(t *testing.T) {
	var gotPath string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		_, _ = w.Write([]byte(`{"id":"a/b","contact_id":"k1","status":"open","contact_channel":"whatsapp"}`))
	})

	if _, err := c.Conversations.Get(context.Background(), "a/b"); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if gotPath != "/api/conversations/a%2Fb" {
		t.Errorf("path = %q, want the id path-escaped", gotPath)
	}
}

func TestConversationsGetPropagatesError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"message":"conversation not found","code":404}}`))
	})

	conv, err := c.Conversations.Get(context.Background(), "missing")
	if !IsNotFound(err) {
		t.Errorf("err = %v, want a 404 APIError", err)
	}
	if conv != nil {
		t.Errorf("conv = %+v, want nil", conv)
	}
}

func TestConversationsMessages(t *testing.T) {
	var gotQuery string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"messages":[],"next_cursor":"abc","has_more":true}`))
	})

	page, err := c.Conversations.Messages(context.Background(), "c1", &MessageListParams{Cursor: "xyz", Limit: 10})
	if err != nil {
		t.Fatalf("Messages: %v", err)
	}
	if gotQuery != "cursor=xyz&limit=10" {
		t.Errorf("query = %q, want cursor=xyz&limit=10", gotQuery)
	}
	if !page.HasMore || page.NextCursor == nil || *page.NextCursor != "abc" {
		t.Errorf("page = %+v, want has_more with next_cursor abc", page)
	}
}

func TestConversationsMessagesPropagatesError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limit exceeded","code":429}}`))
	})

	page, err := c.Conversations.Messages(context.Background(), "c1", nil)
	if !IsRateLimited(err) {
		t.Errorf("err = %v, want a 429 APIError", err)
	}
	if page != nil {
		t.Errorf("page = %+v, want nil", page)
	}
}

func TestConversationsSendMessage(t *testing.T) {
	var gotMethod, gotPath, gotBody string
	var keyHeaderSent bool
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_, keyHeaderSent = r.Header["Idempotency-Key"]
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		_, _ = w.Write([]byte(`{"conversation_id":"c1","direction":"outbound","type":"text","content":{"text":"halo"},"status":"pending","created_at":"2026-08-03T07:00:00Z"}`))
	})

	msg, err := c.Conversations.SendMessage(context.Background(), "c1", TextMessage("halo"),
		WithIdempotencyKey(testSendKey))
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/conversations/c1/messages" {
		t.Errorf("request = %s %s, want POST /api/conversations/c1/messages", gotMethod, gotPath)
	}
	want := `{"type":"text","content":{"text":"halo"},"client_message_id":"` + testSendKey + `"}`
	if gotBody != want {
		t.Errorf("body = %s, want %s — the key travels as client_message_id", gotBody, want)
	}
	if keyHeaderSent {
		t.Error("Idempotency-Key header sent; the server reads none")
	}
	if text, ok := msg.Text(); !ok || text != "halo" {
		t.Errorf("msg.Text() = (%q, %v), want (\"halo\", true)", text, ok)
	}
}

func TestConversationsSendMessagePropagatesError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"error":{"message":"outside the 24-hour customer service window; a template is required","code":422}}`))
	})

	msg, err := c.Conversations.SendMessage(context.Background(), "c1", TextMessage("halo"))
	if !IsValidationError(err) {
		t.Errorf("err = %v, want a 422 APIError", err)
	}
	if msg != nil {
		t.Errorf("msg = %+v, want nil", msg)
	}
}

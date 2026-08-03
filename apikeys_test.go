package omnistream

import (
	"context"
	"net/http"
	"testing"
)

func TestAPIKeysList(t *testing.T) {
	var gotPath string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`[{"id":"k1","agent_id":"a1","name":"ops","key_type":"rest","key_prefix":"os_0","scopes":[],"is_active":true,"created_at":"2026-08-01T00:00:00Z"}]`))
	})

	keys, err := c.APIKeys.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if gotPath != "/api/api-keys" {
		t.Errorf("path = %q, want /api/api-keys", gotPath)
	}
	if len(keys) != 1 || !keys[0].IsActive {
		t.Errorf("keys = %+v, want one active key", keys)
	}
}

func TestAPIKeysCreateReturnsPlaintext(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %q, want POST", r.Method)
		}
		_, _ = w.Write([]byte(`{"key":{"id":"k1","agent_id":"a1","name":"ops","key_type":"rest","key_prefix":"os_0","scopes":[],"is_active":true,"created_at":"2026-08-01T00:00:00Z"},"plaintext_key":"os_abcdef_secret"}`))
	})

	created, err := c.APIKeys.Create(context.Background(), CreateAPIKeyRequest{Name: "ops", KeyType: "rest"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.PlaintextKey != "os_abcdef_secret" {
		t.Errorf("PlaintextKey = %q, want os_abcdef_secret", created.PlaintextKey)
	}
	if created.Key.ID != "k1" {
		t.Errorf("Key.ID = %q, want k1", created.Key.ID)
	}
}

func TestAPIKeysRevoke(t *testing.T) {
	var gotMethod, gotPath string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.EscapedPath()
		w.WriteHeader(http.StatusNoContent)
	})

	if err := c.APIKeys.Revoke(context.Background(), "a/b"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if gotMethod != http.MethodDelete {
		t.Errorf("method = %q, want DELETE", gotMethod)
	}
	if gotPath != "/api/api-keys/a%2Fb" {
		t.Errorf("path = %q, want the id path-escaped", gotPath)
	}
}

func TestAPIKeysRevokePropagatesError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"message":"needs developer.access","code":403}}`))
	})
	err := c.APIKeys.Revoke(context.Background(), "k1")
	if !IsForbidden(err) {
		t.Errorf("err = %v, want a 403 APIError", err)
	}
}

func TestAPIKeysListPropagatesError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"database unavailable","code":500}}`))
	})
	keys, err := c.APIKeys.List(context.Background())
	if !IsServerError(err) {
		t.Errorf("err = %v, want a 500 APIError", err)
	}
	if keys != nil {
		t.Errorf("keys = %+v, want nil", keys)
	}
}

func TestAPIKeysCreatePropagatesError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"message":"needs developer.access","code":403}}`))
	})
	created, err := c.APIKeys.Create(context.Background(), CreateAPIKeyRequest{Name: "ops", KeyType: "rest"})
	if !IsForbidden(err) {
		t.Errorf("err = %v, want a 403 APIError", err)
	}
	if created != nil {
		t.Errorf("created = %+v, want nil", created)
	}
}

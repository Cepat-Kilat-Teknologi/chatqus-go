package omnistream

import (
	"context"
	"net/url"
)

// APIKeysService accesses the API key endpoints. Creating a key requires the
// developer.access permission.
type APIKeysService struct{ client *Client }

// List returns the calling agent's API keys.
func (s *APIKeysService) List(ctx context.Context) ([]APIKey, error) {
	var out []APIKey
	if err := s.client.Get(ctx, "/api/api-keys", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Create issues a new API key. The plaintext key in the response is shown
// exactly once — store it before discarding the response.
func (s *APIKeysService) Create(ctx context.Context, req CreateAPIKeyRequest, opts ...RequestOption) (*APIKeyCreateResponse, error) {
	var out APIKeyCreateResponse
	if err := s.client.Post(ctx, "/api/api-keys", req, &out, opts...); err != nil {
		return nil, err
	}
	return &out, nil
}

// Revoke permanently disables an API key.
//
// Revoking is idempotent server-side, but a WithIdempotencyKey option still
// makes the DELETE eligible for retry after a transient failure, which it
// otherwise is not.
func (s *APIKeysService) Revoke(ctx context.Context, id string, opts ...RequestOption) error {
	return s.client.Delete(ctx, "/api/api-keys/"+url.PathEscape(id), nil, opts...)
}

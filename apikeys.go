package chatqus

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
// It accepts RequestOptions such as WithRequestRetries. Like any DELETE it is
// retried only on a 429 with a Retry-After, never after a network error or a
// 5xx, and WithIdempotencyKey does not change that.
func (s *APIKeysService) Revoke(ctx context.Context, id string, opts ...RequestOption) error {
	return s.client.Delete(ctx, "/api/api-keys/"+url.PathEscape(id), nil, opts...)
}

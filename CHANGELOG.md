# Changelog

## v0.1.0 — unreleased

Initial release.

- API-key authenticated client with per-attempt timeouts and configurable retries
- Retries with exponential backoff, full jitter, and `Retry-After` support
- Idempotency keys, making non-GET requests safe to retry
- Typed resources: conversations, contacts, message search, WhatsApp templates, API keys
- Lazy pagination via `iter.Seq2`
- Typed errors with `errors.As` support and status predicates
- Webhook signature verification with secret-rotation support, plus an
  `http.Handler` that dispatches typed events
- Zero dependencies

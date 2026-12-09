# Changelog

## v0.3.0 — 2026-12-09

Retries no longer risk sending a message twice. Behaviour changes for every
caller of `WithIdempotencyKey`.

- `WithIdempotencyKey` used to send an `Idempotency-Key` header, which the
  server does not read, and made any request retry after a network error or a
  `5xx`. A retried send could therefore reach the customer twice. Now no header
  is sent, and only `Conversations.SendMessage` uses the key: a UUID key becomes
  the body's `client_message_id`, which the server deduplicates on. A key that
  is not a UUID, or the nil UUID, is not sent.
- New `SendMessageRequest.ClientMessageID`; a value set there wins over the key.
- Only a `GET` or a send carrying a `client_message_id` is retried after a
  network error or a `5xx`; such a send also waits out a `409`
  `send_in_progress`. Any other `POST`, `PATCH` or `DELETE` is no longer
  retried then, even with a key.
- A `429` is retried only when it carries `Retry-After` (the rate limiter's).
  One without it (an hourly quota, an OTP cooldown, a login lockout) is
  returned at once.
- A `Retry-After` over 60 seconds is returned to the caller instead of being
  waited out.

## v0.2.0 — 2026-12-01

Renamed with the product: the module is now
`github.com/Cepat-Kilat-Teknologi/chatqus-go` and the package `chatqus`.
Breaking for importers; the API is otherwise unchanged.

- Module path `github.com/Cepat-Kilat-Teknologi/omnistream-go` becomes
  `github.com/Cepat-Kilat-Teknologi/chatqus-go`, and package `omnistream`
  becomes `chatqus` (`chatqus.NewClient`). Error messages start with
  `chatqus:` and the default User-Agent is `chatqus-go/<version>`.
- Webhooks: `SignatureHeader`, `SignaturePreviousHeader` and `EventHeader` are
  now `X-Chatqus-*`. `webhook.Signatures` reads them and falls back to the
  pre-rename `X-Omnistream-*` headers (`LegacySignatureHeader`,
  `LegacySignaturePreviousHeader`), which `webhook.Handler` uses, so a
  receiver works with servers on either side of the rename. Code that reads
  `r.Header.Get(webhook.SignatureHeader)` directly should switch to
  `webhook.Signatures`.
- Examples and `make smoke` read `CHATQUS_API_KEY`, `CHATQUS_BASE_URL` and
  `CHATQUS_WEBHOOK_SECRET`.
- `TemplateListParams.IntegrationAccountID` lists only the templates of that
  WhatsApp account's Business Account (`integration_account_id` query). Needs a
  server that supports the filter; an older one ignores it and returns every
  template of the workspace.

## v0.1.0 — 2026-08-04

Initial release. Every typed service is verified against a live API by
`make smoke`, not only against the OpenAPI spec.

- API-key authenticated client with per-attempt timeouts and configurable retries
- Retries with exponential backoff, full jitter, and `Retry-After` support
- Idempotency keys, making non-GET requests safe to retry — accepted by every
  mutating helper, `APIKeys.Revoke` included
- Typed resources: conversations, contacts, message search, WhatsApp templates, API keys
- `Contacts.ListPage` exposes the endpoint's pagination totals; `Contacts.List`
  unwraps them for callers that only want the rows
- `Messages.Search` takes a `*MessageSearchParams` (query, conversation,
  channel, direction, date range, paging) and returns a `*MessageSearchPage` of
  `MessageSearchResult` hits with highlighted snippets
- Lazy pagination via `iter.Seq2`, with the page size clamped to the server's
  maximum of 100 so iteration cannot silently truncate
- Conversation statuses match the server's enum exactly: `open`, `snoozed`,
  `resolved`
- `Request` escape hatch for any HTTP method, including the API's `PATCH`
  endpoints, with `Get`/`Post`/`Delete` as shorthands over it
- `BaseURL` accessor, so callers can build the absolute URL `Do` requires
- Typed errors with `errors.As` support and status predicates
- Webhook signature verification with secret-rotation support, plus an
  `http.Handler` that dispatches typed events. `webhook.NewHandler` returns an
  error for an empty secret rather than silently rejecting every delivery
- Zero dependencies
- `make smoke` — a live-API smoke test over every typed service, asserting on
  decoded field values rather than on a nil error

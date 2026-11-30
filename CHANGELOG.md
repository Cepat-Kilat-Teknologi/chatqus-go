# Changelog

## Unreleased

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

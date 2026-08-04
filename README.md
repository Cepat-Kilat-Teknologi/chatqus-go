# omnistream-go

Official **Go SDK** for the [OmniStream](https://github.com/Cepat-Kilat-Teknologi/omnistream)
omnichannel CRM API. The client handles auth, retries, pagination,
idempotency and webhook verification; typed helpers cover five resources,
and everything else is reachable through a generic escape hatch.

## Install

```bash
go get github.com/Cepat-Kilat-Teknologi/omnistream-go
```

Requires Go 1.23 or newer. Zero third-party dependencies.

## Quick start

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	omnistream "github.com/Cepat-Kilat-Teknologi/omnistream-go"
)

func main() {
	client, err := omnistream.NewClient(
		os.Getenv("OMNISTREAM_API_KEY"),                         // create in Developer → API Keys
		omnistream.WithBaseURL("https://your-omnistream-host"), // default http://localhost:3000
	)
	if err != nil {
		log.Fatal(err)
	}

	ctx := context.Background()

	// Typed resource helpers
	open, err := client.Conversations.List(ctx, &omnistream.ConversationListParams{
		Status: omnistream.ConversationOpen,
	})
	if err != nil {
		log.Fatal(err)
	}
	if len(open) == 0 {
		log.Fatal("no open conversations")
	}

	msg, err := client.Conversations.SendMessage(ctx, open[0].ID, omnistream.TextMessage("Hi! How can I help?"))
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(msg.ID, msg.Status)
}
```

The SDK covers **five resources** with typed helpers — `Conversations`,
`Contacts`, `Messages`, `Templates`, `APIKeys`. Everything else — the API's
other ~218 endpoints — goes through `Request` (any method, including `PATCH`),
its `Get`/`Post`/`Delete` shorthands, or `Do` (see
[Escape hatch](#escape-hatch)). This is not full API coverage.

## Features

### Auth

Every request sends your key as `X-API-Key`. Lock the key down with an **IP
allow list** when you create it:

```go
created, err := client.APIKeys.Create(ctx, omnistream.CreateAPIKeyRequest{
    Name:       "billing-service",
    KeyType:    "rest",
    AllowedIPs: []string{"203.0.113.10"},
})
if err != nil {
    log.Fatal(err)
}
// created.PlaintextKey is shown exactly once — store it now, it is not
// recoverable later. created.Key.KeyPrefix identifies it afterwards.
fmt.Println(created.PlaintextKey)
```

### Retries & rate limits

Failed requests are retried automatically with exponential backoff and full
jitter. The retry rule depends on the method:

- `GET` retries on network errors and `5xx` responses.
- Any other method (`POST`, `DELETE`, ...) retries **only** if the request
  carries an idempotency key — otherwise a retry could duplicate the effect.
- `429 Too Many Requests` always retries, regardless of method, and honours
  the `Retry-After` header when present.

```go
client, err := omnistream.NewClient(apiKey,
    omnistream.WithMaxRetries(3),
    omnistream.WithTimeout(15*time.Second),
)
```

`WithTimeout` bounds a **single HTTP attempt**, not the whole call — a
retried request gets a fresh timeout per attempt. To bound the total time
across all attempts, use a context deadline:

```go
ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
defer cancel()
client.Conversations.List(ctx, nil)
```

`WithHTTPClient` swaps in your own `*http.Client` for a custom transport, proxy,
or tracing. A `Timeout` set on that client stays in force — `net/http` enforces
it per attempt alongside `WithTimeout`, whichever is shorter — and its expiry
still reports `NetworkError.TimedOut == true`.

### Idempotency

Pass an idempotency key so a `POST` can be safely retried on transient
failures:

```go
key, err := omnistream.NewIdempotencyKey()
if err != nil {
    log.Fatal(err)
}

msg, err := client.Conversations.SendMessage(ctx, convID,
    omnistream.TextMessage("hi"),
    omnistream.WithIdempotencyKey(key),
)
```

`WithRequestRetries` overrides the client's retry count for a single call.

### Pagination

`Paginate` returns an `iter.Seq2[T, error]` that walks a page-numbered list
endpoint lazily, fetching each page only as the loop reaches it. `List`
methods still return one page; `All` methods wrap `Paginate` for the
resources that support it:

```go
for contact, err := range client.Contacts.All(ctx, &omnistream.ContactListParams{Search: "acme"}) {
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(contact.ID)
}
```

Iteration stops after the first error, when the context is done, or when the
loop body breaks. The page size is clamped to **100**, the largest page the
server honours — asking for more would come back clamped anyway, and the
paginator would mistake that short page for the end of the data.

Contacts are the one listing the API wraps in a pagination envelope.
`Contacts.List` unwraps it, so it returns `[]Contact` like every other `List`;
`Contacts.ListPage` hands back the envelope when you need the totals:

```go
page, err := client.Contacts.ListPage(ctx, &omnistream.ContactListParams{PerPage: 20})
if err != nil {
    log.Fatal(err)
}
fmt.Printf("%d contacts on page %d of %d\n", len(page.Data), page.Page, page.TotalPages)
```

### Message search

`Messages.Search` runs a full-text search across conversations and returns one
page of hits with the totals:

```go
page, err := client.Messages.Search(ctx, &omnistream.MessageSearchParams{
    Query:     "invoice",
    Channel:   "whatsapp",
    Direction: omnistream.DirectionInbound,
    From:      "2026-08-01T00:00:00Z",
    PerPage:   50, // server clamps to 1..50
})
if err != nil {
    log.Fatal(err)
}
for _, hit := range page.Results {
    fmt.Println(hit.ID, hit.Snippet) // Snippet marks the match with <mark> tags
}
fmt.Printf("page %d of %d, %d hits total\n", page.Page, page.TotalPages, page.Total)
```

A search hit is a `MessageSearchResult`, **not** a `Message`: it adds a
highlighted `Snippet` and denormalised contact fields, and carries no delivery
status, provider ID, or failure detail. The `Snippet` is an HTML fragment built
from customer-supplied text — escape everything outside the `<mark>` tags
before rendering it.

### Typed errors

```go
_, err := client.Conversations.Get(ctx, "does-not-exist")
if err != nil {
    var apiErr *omnistream.APIError
    if errors.As(err, &apiErr) && omnistream.IsNotFound(err) {
        // 404
    }
    var netErr *omnistream.NetworkError
    if errors.As(err, &netErr) && netErr.TimedOut {
        // request timed out
    }
}
```

`APIError` exposes `StatusCode`, `Code`, `Message`, and `Body`. Status
predicates: `IsAuthError` (401), `IsForbidden` (403), `IsNotFound` (404),
`IsValidationError` (422), `IsRateLimited` (429), `IsServerError` (5xx).
`NetworkError` reports a request that never produced an HTTP response — a
dial failure, a timeout, or a cancelled context — and unwraps to the
underlying cause.

### Webhook verification

Verify inbound webhooks signed by the gateway (`X-Omnistream-Signature`,
HMAC-SHA256 hex) **before** parsing the body — an unverified body is
untrusted input. A webhook configured without a secret is delivered
unsigned, and `Verify` rejects that case rather than accepting it.

```go
import "github.com/Cepat-Kilat-Teknologi/omnistream-go/webhook"

// rawBody must be the exact bytes received — verify before json.Unmarshal.
ok := webhook.Verify(rawBody, r.Header.Get(webhook.SignatureHeader), secret)

// During a secret rotation, accept the current OR previous signature:
okRotating := webhook.VerifyWithRotation(rawBody, secret,
    r.Header.Get(webhook.SignatureHeader),
    r.Header.Get(webhook.SignaturePreviousHeader),
)
```

`Verify` takes the header value exactly as delivered, `sha256=` prefix included,
and rejects a bare hex digest. If you are porting from the TypeScript SDK, note
that its equivalent expects the prefix already stripped — pass the raw header
here and do not pre-process it.

For a full endpoint, use `webhook.Handler`, which verifies, decodes, and
dispatches to typed callbacks:

```go
h, err := webhook.NewHandler(webhookSecret)
if err != nil {
    log.Fatal(err) // an empty secret is rejected here, not at delivery time
}

h.On(webhook.EventMessageReceived, func(ctx context.Context, e webhook.Event) error {
    if e.Data.Message == nil {
        return nil
    }
    log.Printf("inbound on %s: %s", e.Data.ConversationID, e.Data.Message.ContentPreview)
    return nil
})

http.Handle("/webhooks/omnistream", h)
```

`On` registers a callback per `EventType`
(`EventMessageReceived`, `EventMessageSent`, `EventMessageStatus`,
`EventConversationCreated`, `EventConversationResolved`,
`EventConversationAssigned`); `OnAny` catches types with no specific
handler, including ones this SDK version does not know about. An unhandled
event still gets acknowledged with `204`, not rejected, so a new event type
never trips the dispatcher's failure-based suspension. `WithMaxBodyBytes`
caps the body size accepted by `NewHandler` (default 1 MiB).

`NewHandler` returns an error for an empty secret rather than a handler that
rejects every delivery: `Verify` fails closed without a secret, and the
dispatcher suspends a webhook after ten consecutive failures — so a typo in an
environment variable would otherwise be a silent, self-inflicted outage.

See `examples/receive_webhook` for a runnable server and
`examples/send_message` for a runnable client call.

### Escape hatch

Every one of the API's other endpoints is reachable through the generic verbs.
Define a struct matching the response shape you expect:

```go
// Campaign is a struct you define to match the endpoint's response shape;
// the SDK has no typed helper for it.
type Campaign struct {
    ID   string `json:"id"`
    Name string `json:"name"`
}

var campaigns []Campaign
err := client.Get(ctx, "/api/campaigns", url.Values{"page": {"1"}}, &campaigns)

err = client.Delete(ctx, "/api/api-keys/"+keyID, nil)
```

`Get`, `Post`, and `Delete` are wrappers over `Request`, which takes any
method — reach the API's many `PATCH` endpoints with it:

```go
var updated Campaign
err := client.Request(ctx, http.MethodPatch, "/api/campaigns/"+id,
    nil,                                   // query
    map[string]string{"name": "renewals"}, // body
    &updated,                              // decoded into
    omnistream.WithIdempotencyKey(key),
)
```

`Request` runs the full pipeline — auth, retries, idempotency, typed errors.
Like the named verbs, it retries a non-`GET` only when the call carries an
idempotency key.

`Do` sends a caller-built `*http.Request` with auth attached and returns the
raw `*http.Response`, for streaming or non-JSON endpoints. It needs an absolute
URL, which `BaseURL` supplies:

```go
req, err := http.NewRequest(http.MethodGet, client.BaseURL()+"/api/media/"+mediaID, nil)
if err != nil {
    log.Fatal(err)
}
resp, err := client.Do(ctx, req)
if err != nil {
    log.Fatal(err)
}
defer resp.Body.Close()
```

Unlike `Get`, `Post`, `Delete`, and `Request`, `Do` never retries, since the
request body may not be replayable.

## Examples

- [`examples/send_message`](examples/send_message) — list open conversations
  and send a text message, retrying safely with an idempotency key.
- [`examples/receive_webhook`](examples/receive_webhook) — serve a webhook
  endpoint that logs inbound messages and failed deliveries.

## Development

```bash
make check     # tests with -race, vet, staticcheck, and the coverage gate
```

### Smoke test

The unit tests assert against response bodies the tests themselves write, so
they cannot see a wrong wire contract — they will happily agree with a mistaken
idea of what the API returns. `make smoke` is the only check that reads a body
the SDK did not write, and it asserts on decoded field values rather than on
`err == nil`.

```bash
OMNISTREAM_API_KEY=os_... OMNISTREAM_BASE_URL=https://your-host make smoke
```

It exercises every typed service read-only. Pass `SEND=1` to additionally
deliver one real message to the first open conversation — that reaches a real
customer, so it is opt-in.

**Run it before tagging a release.** Three separate response-shape bugs reached
the eve of v0.1.0 despite a full review pass; this test caught the last of them
on its first run.

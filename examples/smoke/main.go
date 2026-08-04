// Command smoke exercises every typed service of the OmniStream Go SDK
// against a live API and asserts on DECODED FIELD VALUES, not on err == nil.
//
// That distinction is the whole point. The two Critical bugs found in review —
// Contacts.List and Messages.Search decoding the wrong response shape — both
// returned a non-nil error, so a smoke test that only checked for a nil error
// would have caught them. But a smoke test that checks `len(contacts) > 0`
// catches them *and* catches the quieter class: a shape that decodes cleanly
// into empty fields. That class is what a stale spec produces.
//
// Read-only by default. Pass -send to additionally deliver one real message to
// the first open conversation — that reaches a real customer, so it is opt-in.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	omnistream "github.com/Cepat-Kilat-Teknologi/omnistream-go"
)

var (
	failures int
	checks   int
)

// check records one assertion.
func check(name string, ok bool, detail string) {
	checks++
	if ok {
		fmt.Printf("  ok    %-52s %s\n", name, detail)
		return
	}
	failures++
	fmt.Printf("  FAIL  %-52s %s\n", name, detail)
}

func section(name string) { fmt.Printf("\n── %s\n", name) }

func fatal(stage string, err error) {
	failures++
	var apiErr *omnistream.APIError
	if errors.As(err, &apiErr) {
		fmt.Printf("  FAIL  %-52s HTTP %d code=%d: %s\n", stage, apiErr.StatusCode, apiErr.Code, apiErr.Message)
		return
	}
	fmt.Printf("  FAIL  %-52s %v\n", stage, err)
}

func main() {
	send := flag.Bool("send", false, "also send one real message to the first open conversation")
	flag.Parse()

	apiKey := os.Getenv("OMNISTREAM_API_KEY")
	baseURL := os.Getenv("OMNISTREAM_BASE_URL")
	if apiKey == "" || baseURL == "" {
		fmt.Fprintln(os.Stderr, "set OMNISTREAM_API_KEY and OMNISTREAM_BASE_URL")
		os.Exit(2)
	}

	client, err := omnistream.NewClient(apiKey,
		omnistream.WithBaseURL(baseURL),
		omnistream.WithUserAgent("omnistream-go-smoke/1.0"),
		omnistream.WithTimeout(20*time.Second),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "build client: %v\n", err)
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	fmt.Printf("smoke test against %s\n", baseURL)

	var firstConvID string

	// ── Conversations ────────────────────────────────────────────────────
	section("Conversations")
	convs, err := client.Conversations.List(ctx, &omnistream.ConversationListParams{PerPage: 5})
	if err != nil {
		fatal("Conversations.List", err)
	} else {
		check("Conversations.List decodes", true, fmt.Sprintf("%d rows", len(convs)))
		if len(convs) > 0 {
			c := convs[0]
			firstConvID = c.ID
			check("  .ID populated", c.ID != "", c.ID)
			check("  .ContactChannel populated", c.ContactChannel != "", c.ContactChannel)
			validStatus := c.Status == omnistream.ConversationOpen ||
				c.Status == omnistream.ConversationSnoozed ||
				c.Status == omnistream.ConversationResolved
			check("  .Status is a live enum value", validStatus, string(c.Status))
			check("  .LastMessageAt decoded", !c.LastMessageAt.IsZero(), c.LastMessageAt.Format(time.RFC3339))
			check("  .CreatedAt decoded", !c.CreatedAt.IsZero(), c.CreatedAt.Format(time.RFC3339))
		} else {
			check("Conversations.List returned rows", false, "empty — cannot verify field decoding")
		}
	}

	if firstConvID != "" {
		conv, err := client.Conversations.Get(ctx, firstConvID)
		if err != nil {
			fatal("Conversations.Get", err)
		} else {
			check("Conversations.Get round-trips the id", conv.ID == firstConvID, conv.ID)
			check("  .ContactID populated", conv.ContactID != "", conv.ContactID)
		}

		page, err := client.Conversations.Messages(ctx, firstConvID, &omnistream.MessageListParams{Limit: 5})
		if err != nil {
			fatal("Conversations.Messages", err)
		} else {
			check("Conversations.Messages decodes", true,
				fmt.Sprintf("%d messages, has_more=%v", len(page.Messages), page.HasMore))
			if len(page.Messages) > 0 {
				m := page.Messages[0]
				check("  .Type populated", m.Type != "", string(m.Type))
				check("  .Direction populated", m.Direction != "", string(m.Direction))
				check("  .Status populated", m.Status != "", string(m.Status))
				check("  .CreatedAt decoded", !m.CreatedAt.IsZero(), m.CreatedAt.Format(time.RFC3339))
				check("  .Content is non-empty JSON", len(m.Content) > 0, fmt.Sprintf("%d bytes", len(m.Content)))
			}
		}
	}

	// Iterator: pull a bounded number of pages.
	convCount := 0
	for c, err := range client.Conversations.All(ctx, &omnistream.ConversationListParams{PerPage: 5}) {
		if err != nil {
			fatal("Conversations.All", err)
			break
		}
		if c.ID == "" {
			check("Conversations.All row has an ID", false, "empty ID mid-iteration")
			break
		}
		convCount++
		if convCount >= 12 {
			break
		}
	}
	check("Conversations.All iterates across pages", convCount > 0, fmt.Sprintf("%d items", convCount))

	// ── Contacts — this is where Critical bug C1 lived ───────────────────
	section("Contacts (C1: response was a pagination envelope, not an array)")
	contacts, err := client.Contacts.List(ctx, &omnistream.ContactListParams{PerPage: 5})
	if err != nil {
		fatal("Contacts.List", err)
	} else {
		check("Contacts.List unwraps the envelope", len(contacts) > 0,
			fmt.Sprintf("%d rows — a bare-array decode would error here", len(contacts)))
		if len(contacts) > 0 {
			k := contacts[0]
			check("  .ID populated", k.ID != "", k.ID)
			check("  .ChannelSource populated", k.ChannelSource != "", k.ChannelSource)
			check("  .CreatedAt decoded", !k.CreatedAt.IsZero(), k.CreatedAt.Format(time.RFC3339))
		}
	}

	cpage, err := client.Contacts.ListPage(ctx, &omnistream.ContactListParams{PerPage: 5})
	if err != nil {
		fatal("Contacts.ListPage", err)
	} else {
		check("Contacts.ListPage .Total decoded", cpage.Total > 0, fmt.Sprintf("total=%d", cpage.Total))
		check("Contacts.ListPage .PerPage decoded", cpage.PerPage > 0, fmt.Sprintf("per_page=%d", cpage.PerPage))
		check("Contacts.ListPage .TotalPages decoded", cpage.TotalPages > 0, fmt.Sprintf("total_pages=%d", cpage.TotalPages))
		check("Contacts.ListPage .Page decoded", cpage.Page > 0, fmt.Sprintf("page=%d", cpage.Page))
	}

	contactCount := 0
	for k, err := range client.Contacts.All(ctx, &omnistream.ContactListParams{PerPage: 5}) {
		if err != nil {
			fatal("Contacts.All", err)
			break
		}
		if k.ID == "" {
			check("Contacts.All row has an ID", false, "empty ID mid-iteration")
			break
		}
		contactCount++
		if contactCount >= 12 {
			break
		}
	}
	check("Contacts.All iterates the envelope across pages", contactCount > 0,
		fmt.Sprintf("%d items", contactCount))

	// ── Message search — this is where Critical bug C2 lived ─────────────
	section("Message search (C2: envelope + different item type + page/per_page, not limit)")
	for _, q := range []string{"a", "halo", "invoice"} {
		res, err := client.Messages.Search(ctx, &omnistream.MessageSearchParams{Query: q, PerPage: 5})
		if err != nil {
			fatal(fmt.Sprintf("Messages.Search(%q)", q), err)
			continue
		}
		check(fmt.Sprintf("Messages.Search(%q) decodes the envelope", q), true,
			fmt.Sprintf("%d results, total=%d, per_page=%d", len(res.Results), res.Total, res.PerPage))
		check("  .PerPage echoed by server", res.PerPage > 0, fmt.Sprintf("%d", res.PerPage))
		if len(res.Results) > 0 {
			r := res.Results[0]
			check("  .ID populated", r.ID != "", r.ID)
			check("  .ConversationID populated", r.ConversationID != "", r.ConversationID)
			check("  .Snippet populated (field absent from Message)", r.Snippet != "",
				truncate(r.Snippet, 48))
			check("  .Type populated", r.Type != "", string(r.Type))
			check("  .CreatedAt decoded", !r.CreatedAt.IsZero(), r.CreatedAt.Format(time.RFC3339))
			break // one populated result is enough
		}
	}

	// per_page must actually take effect; `limit` used to be ignored silently.
	if res, err := client.Messages.Search(ctx, &omnistream.MessageSearchParams{Query: "a", PerPage: 1}); err != nil {
		fatal("Messages.Search(per_page=1)", err)
	} else {
		check("Messages.Search honours per_page", res.PerPage == 1 && len(res.Results) <= 1,
			fmt.Sprintf("per_page=%d, %d results", res.PerPage, len(res.Results)))
	}

	// ── Templates ────────────────────────────────────────────────────────
	section("WhatsApp templates")
	tpls, err := client.Templates.List(ctx, nil)
	if err != nil {
		fatal("Templates.List", err)
	} else {
		check("Templates.List decodes", true, fmt.Sprintf("%d templates", len(tpls)))
		if len(tpls) > 0 {
			t := tpls[0]
			check("  .Name populated", t.Name != "", t.Name)
			check("  .Status populated", t.Status != "", t.Status)
			check("  .Language populated", t.Language != "", t.Language)
			check("  .Components is non-empty JSON", len(t.Components) > 0, fmt.Sprintf("%d bytes", len(t.Components)))
		}
	}

	// ── API keys ─────────────────────────────────────────────────────────
	section("API keys")
	keys, err := client.APIKeys.List(ctx)
	if err != nil {
		fatal("APIKeys.List", err)
	} else {
		check("APIKeys.List decodes", len(keys) > 0,
			fmt.Sprintf("%d keys — at least the one authenticating this run", len(keys)))
		if len(keys) > 0 {
			k := keys[0]
			check("  .KeyPrefix populated", k.KeyPrefix != "", k.KeyPrefix)
			check("  .KeyType populated", k.KeyType != "", k.KeyType)
			check("  .CreatedAt decoded", !k.CreatedAt.IsZero(), k.CreatedAt.Format(time.RFC3339))
		}
	}

	// ── Error handling ───────────────────────────────────────────────────
	section("Typed errors")
	_, err = client.Conversations.Get(ctx, "00000000-0000-0000-0000-000000000000")
	switch {
	case err == nil:
		check("missing conversation surfaces an error", false, "got nil error")
	case omnistream.IsNotFound(err):
		check("missing conversation surfaces IsNotFound", true, "404")
	default:
		var apiErr *omnistream.APIError
		if errors.As(err, &apiErr) {
			check("missing conversation surfaces a typed APIError", true,
				fmt.Sprintf("HTTP %d (not 404, but typed)", apiErr.StatusCode))
		} else {
			check("missing conversation surfaces a typed APIError", false, err.Error())
		}
	}

	// ── Optional write path ──────────────────────────────────────────────
	if *send {
		section("Send (OPT-IN — this delivers a real message)")
		if firstConvID == "" {
			check("send skipped", false, "no conversation available")
		} else {
			key, err := omnistream.NewIdempotencyKey()
			if err != nil {
				fatal("NewIdempotencyKey", err)
			} else {
				msg, err := client.Conversations.SendMessage(ctx, firstConvID,
					omnistream.TextMessage("Smoke test SDK Go — abaikan pesan ini."),
					omnistream.WithIdempotencyKey(key))
				if err != nil {
					fatal("Conversations.SendMessage", err)
				} else {
					check("SendMessage queued", msg.Status != "", string(msg.Status))
					check("  .ConversationID echoed", msg.ConversationID == firstConvID, msg.ConversationID)
				}
			}
		}
	} else {
		section("Send (skipped — pass -send to deliver a real message)")
	}

	fmt.Printf("\n%d checks, %d failed\n", checks, failures)
	if failures > 0 {
		os.Exit(1)
	}
}

func truncate(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

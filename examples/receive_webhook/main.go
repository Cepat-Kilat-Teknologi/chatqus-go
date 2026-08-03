// Command receive_webhook serves an OmniStream webhook endpoint that logs
// inbound customer messages and failed deliveries.
package main

import (
	"context"
	"log"
	"net/http"
	"os"

	"github.com/Cepat-Kilat-Teknologi/omnistream-go/webhook"
)

func main() {
	// NewHandler rejects an empty secret, so an unset environment variable is
	// caught here rather than 401-ing every delivery until the dispatcher
	// suspends the webhook.
	h, err := webhook.NewHandler(os.Getenv("OMNISTREAM_WEBHOOK_SECRET"))
	if err != nil {
		log.Fatalf("build handler: %v", err)
	}

	h.On(webhook.EventMessageReceived, func(ctx context.Context, e webhook.Event) error {
		if e.Data.Message == nil {
			return nil
		}
		log.Printf("inbound on %s: %s", e.Data.ConversationID, e.Data.Message.ContentPreview)
		return nil
	})

	h.On(webhook.EventMessageStatus, func(ctx context.Context, e webhook.Event) error {
		m := e.Data.Message
		if m == nil || m.Status == nil || *m.Status != "failed" {
			return nil
		}
		reason := "unknown"
		if m.ErrorMessage != nil {
			reason = *m.ErrorMessage
		}
		log.Printf("delivery failed for %s: %s", m.ID, reason)
		return nil
	})

	http.Handle("/webhooks/omnistream", h)

	addr := ":8080"
	log.Printf("listening on %s", addr)
	if err := http.ListenAndServe(addr, nil); err != nil {
		log.Fatal(err)
	}
}

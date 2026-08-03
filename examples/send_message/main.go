// Command send_message sends a WhatsApp text message to the first open
// conversation, retrying safely with an idempotency key.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	omnistream "github.com/Cepat-Kilat-Teknologi/omnistream-go"
)

func main() {
	opts := []omnistream.Option{omnistream.WithUserAgent("send-message-example/1.0")}
	// WithBaseURL rejects an empty string, so only override the default when
	// the variable is actually set.
	if base := os.Getenv("OMNISTREAM_BASE_URL"); base != "" {
		opts = append(opts, omnistream.WithBaseURL(base))
	}

	client, err := omnistream.NewClient(os.Getenv("OMNISTREAM_API_KEY"), opts...)
	if err != nil {
		log.Fatalf("build client: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	convs, err := client.Conversations.List(ctx, &omnistream.ConversationListParams{
		Status:  omnistream.ConversationOpen,
		PerPage: 1,
	})
	if err != nil {
		log.Fatalf("list conversations: %v", err)
	}
	if len(convs) == 0 {
		log.Fatal("no open conversations")
	}

	key, err := omnistream.NewIdempotencyKey()
	if err != nil {
		log.Fatalf("generate idempotency key: %v", err)
	}

	msg, err := client.Conversations.SendMessage(ctx, convs[0].ID,
		omnistream.TextMessage("Halo! Ada yang bisa kami bantu?"),
		omnistream.WithIdempotencyKey(key),
	)
	if err != nil {
		var apiErr *omnistream.APIError
		if errors.As(err, &apiErr) {
			log.Fatalf("send failed with status %d: %s", apiErr.StatusCode, apiErr.Message)
		}
		log.Fatalf("send failed: %v", err)
	}

	fmt.Printf("queued message %s with status %s\n", msg.ID, msg.Status)
}

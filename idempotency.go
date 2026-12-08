package chatqus

import (
	"crypto/rand"
	"fmt"
	"regexp"
)

// NewIdempotencyKey returns a random RFC 4122 version 4 UUID for
// WithIdempotencyKey, which sends it as a message's client_message_id. It
// fails only if the system entropy source does.
func NewIdempotencyKey() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("chatqus: generate idempotency key: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// uuidPattern matches a hyphenated UUID, a form the server accepts as
// client_message_id.
var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// nilUUID is refused by the server as a client_message_id (422).
const nilUUID = "00000000-0000-0000-0000-000000000000"

// isClientMessageID reports whether key can be sent as a client_message_id: a
// hyphenated UUID other than the nil one. A key the server would refuse is not
// sent, so the send still goes out, only without retries.
func isClientMessageID(key string) bool {
	return key != nilUUID && uuidPattern.MatchString(key)
}

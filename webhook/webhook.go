// Package webhook verifies and dispatches Chatqus outgoing webhooks.
//
// The gateway signs each delivery with HMAC-SHA256 over the exact request
// body. Always verify before parsing: the body is untrusted until then.
package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
)

// Headers set by the Chatqus webhook dispatcher.
const (
	// SignatureHeader carries the primary signature, formatted as
	// "sha256=<hex>". During a secret rotation it is signed with the new
	// secret.
	SignatureHeader = "X-Chatqus-Signature"
	// SignaturePreviousHeader is present only during a secret rotation, and
	// is signed with the old secret so consumers that have not yet switched
	// keep verifying.
	SignaturePreviousHeader = "X-Chatqus-Signature-Previous"
	// EventHeader names the event type of the delivery.
	EventHeader = "X-Chatqus-Event"

	// LegacySignatureHeader is the pre-rename name of SignatureHeader. The
	// server still sends it with the same value during the transition;
	// [Signatures] falls back to it.
	LegacySignatureHeader = "X-Omnistream-Signature"
	// LegacySignaturePreviousHeader is the pre-rename name of
	// SignaturePreviousHeader.
	LegacySignaturePreviousHeader = "X-Omnistream-Signature-Previous"
)

// Signatures returns the primary and previous signatures of a delivery. Each
// is read from its X-Chatqus-* header, or from the pre-rename X-Omnistream-*
// header when that one is absent, so a receiver keeps verifying against a
// server on either side of the rename.
func Signatures(h http.Header) (current, previous string) {
	current = h.Get(SignatureHeader)
	if current == "" {
		current = h.Get(LegacySignatureHeader)
	}
	previous = h.Get(SignaturePreviousHeader)
	if previous == "" {
		previous = h.Get(LegacySignaturePreviousHeader)
	}
	return current, previous
}

const signaturePrefix = "sha256="

// computeSignature returns the expected header value for a body and secret.
func computeSignature(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return signaturePrefix + hex.EncodeToString(mac.Sum(nil))
}

// Verify reports whether signature authenticates body under secret. The
// comparison is constant time.
//
// An empty secret always returns false: webhooks configured without a secret
// are delivered unsigned, and accepting those would let anyone forge events.
func Verify(body []byte, signature, secret string) bool {
	if secret == "" || signature == "" {
		return false
	}
	if !strings.HasPrefix(signature, signaturePrefix) {
		return false
	}
	expected := computeSignature(body, secret)
	return hmac.Equal([]byte(signature), []byte(expected))
}

// VerifyWithRotation reports whether either delivered signature authenticates
// body under secret.
//
// The consumer holds one secret; it is the server's secret that rotates. While
// a rotation is open the dispatcher signs the primary header with the new
// secret and the previous header with the old one, so a consumer holding
// either keeps verifying. Both headers are always checked, so the result does
// not depend on which one matched.
func VerifyWithRotation(body []byte, secret, currentHeader, previousHeader string) bool {
	currentOK := Verify(body, currentHeader, secret)
	previousOK := Verify(body, previousHeader, secret)
	return currentOK || previousOK
}

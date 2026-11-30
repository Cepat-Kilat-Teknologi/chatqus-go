package webhook

import (
	"net/http"
	"testing"
)

const testSecret = "whsec_test"

func TestVerifyAcceptsValidSignature(t *testing.T) {
	body := []byte(`{"event_type":"message.received"}`)
	sig := computeSignature(body, testSecret)
	if !Verify(body, sig, testSecret) {
		t.Error("Verify with a correct signature = false, want true")
	}
}

func TestVerifySignatureFormat(t *testing.T) {
	sig := computeSignature([]byte("x"), testSecret)
	if len(sig) != len("sha256=")+64 {
		t.Errorf("signature = %q, want sha256= followed by 64 hex characters", sig)
	}
	if sig[:7] != "sha256=" {
		t.Errorf("signature = %q, want a sha256= prefix", sig)
	}
}

func TestVerifyRejectsTamperedBody(t *testing.T) {
	sig := computeSignature([]byte(`{"a":1}`), testSecret)
	if Verify([]byte(`{"a":2}`), sig, testSecret) {
		t.Error("Verify with a tampered body = true, want false")
	}
}

func TestVerifyRejectsTamperedSignature(t *testing.T) {
	body := []byte(`{"a":1}`)
	sig := computeSignature(body, testSecret)
	tampered := sig[:len(sig)-1] + "0"
	if sig == tampered {
		tampered = sig[:len(sig)-1] + "1"
	}
	if Verify(body, tampered, testSecret) {
		t.Error("Verify with a tampered signature = true, want false")
	}
}

func TestVerifyRejectsWrongSecret(t *testing.T) {
	body := []byte(`{"a":1}`)
	if Verify(body, computeSignature(body, "other"), testSecret) {
		t.Error("Verify with the wrong secret = true, want false")
	}
}

// A webhook configured without a secret is delivered unsigned. Accepting it
// would let anyone forge events.
func TestVerifyRejectsEmptySecret(t *testing.T) {
	body := []byte(`{"a":1}`)
	if Verify(body, computeSignature(body, ""), "") {
		t.Error("Verify with an empty secret = true, want false")
	}
}

func TestVerifyRejectsEmptySignature(t *testing.T) {
	if Verify([]byte(`{"a":1}`), "", testSecret) {
		t.Error("Verify with an empty signature = true, want false")
	}
}

// The producer always sends the sha256= prefix; a bare hex digest is not a
// signature this SDK accepts.
func TestVerifyRejectsBareHex(t *testing.T) {
	body := []byte(`{"a":1}`)
	full := computeSignature(body, testSecret)
	bare := full[len("sha256="):]
	if Verify(body, bare, testSecret) {
		t.Error("Verify with a bare hex digest = true, want false")
	}
}

func TestVerifyWithRotationAcceptsPrimary(t *testing.T) {
	body := []byte(`{"a":1}`)
	primary := computeSignature(body, "new-secret")
	previous := computeSignature(body, "old-secret")

	if !VerifyWithRotation(body, "new-secret", primary, previous) {
		t.Error("a consumer holding the new secret should verify the primary header")
	}
}

func TestVerifyWithRotationAcceptsPrevious(t *testing.T) {
	body := []byte(`{"a":1}`)
	primary := computeSignature(body, "new-secret")
	previous := computeSignature(body, "old-secret")

	if !VerifyWithRotation(body, "old-secret", primary, previous) {
		t.Error("a consumer still holding the old secret should verify the previous header")
	}
}

func TestVerifyWithRotationRejectsUnknownSecret(t *testing.T) {
	body := []byte(`{"a":1}`)
	primary := computeSignature(body, "new-secret")
	previous := computeSignature(body, "old-secret")

	if VerifyWithRotation(body, "unrelated", primary, previous) {
		t.Error("VerifyWithRotation with an unrelated secret = true, want false")
	}
}

func TestVerifyWithRotationHandlesMissingPrevious(t *testing.T) {
	body := []byte(`{"a":1}`)
	primary := computeSignature(body, testSecret)
	if !VerifyWithRotation(body, testSecret, primary, "") {
		t.Error("an absent previous header must not break verification")
	}
}

func TestSignaturesPrefersChatqusHeaders(t *testing.T) {
	h := http.Header{}
	h.Set(SignatureHeader, "sha256=new")
	h.Set(LegacySignatureHeader, "sha256=old-name")
	h.Set(LegacySignaturePreviousHeader, "sha256=prev-old-name")

	current, previous := Signatures(h)
	if current != "sha256=new" {
		t.Errorf("current = %q, want the X-Chatqus-Signature value", current)
	}
	if previous != "sha256=prev-old-name" {
		t.Errorf("previous = %q, want the legacy previous header as fallback", previous)
	}
}

func TestSignaturesEmptyWithoutHeaders(t *testing.T) {
	current, previous := Signatures(http.Header{})
	if current != "" || previous != "" {
		t.Errorf("Signatures(empty) = %q, %q; want both empty", current, previous)
	}
}

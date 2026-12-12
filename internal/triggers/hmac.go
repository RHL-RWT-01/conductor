package triggers

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// GenerateWebhookSecret creates a 32-byte random hex signing secret for a trigger rule.
func GenerateWebhookSecret() string {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	return "whsec_" + hex.EncodeToString(buf)
}

// VerifyHMACSHA256 performs constant-time HMAC-SHA256 verification.
// Accepts raw hex digests or "sha256=<hex>" headers (GitHub / Sentry / Custom).
func VerifyHMACSHA256(secret string, payload []byte, signatureHeader string) bool {
	if strings.TrimSpace(secret) == "" {
		return false
	}
	sig := strings.TrimSpace(signatureHeader)
	sig = strings.TrimPrefix(sig, "sha256=")
	sig = strings.TrimPrefix(sig, "SHA256=")
	if sig == "" {
		return false
	}

	gotBytes, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	expected := mac.Sum(nil)

	return hmac.Equal(gotBytes, expected)
}

// ComputeHMACSHA256 returns "sha256=<hex>" for tests and webhook verification helpers.
func ComputeHMACSHA256(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

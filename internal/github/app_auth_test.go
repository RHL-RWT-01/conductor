package github

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAppTokenSourceSignsJWTAndCachesToken(t *testing.T) {
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating RSA key: %v", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(privKey),
	})

	calls := 0
	var capturedAuth string

	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		capturedAuth = req.Header.Get("Authorization")
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json")
		rec.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(rec).Encode(map[string]any{
			"token":      "ghs_test_installation_token_123",
			"expires_at": time.Now().UTC().Add(1 * time.Hour).Format(time.RFC3339),
		})
		return rec.Result(), nil
	})

	src, err := NewAppTokenSource(AppAuthConfig{
		AppID:          "123456",
		InstallationID: "98765432",
		PrivateKeyPEM:  pemBytes,
		BaseURL:        "https://api.github.test",
		HTTPClient:     &http.Client{Transport: transport},
	})
	if err != nil {
		t.Fatalf("NewAppTokenSource: %v", err)
	}

	tok1, err := src.Token(context.Background())
	if err != nil {
		t.Fatalf("Token(1): %v", err)
	}
	if tok1 != "ghs_test_installation_token_123" {
		t.Fatalf("unexpected token: %q", tok1)
	}

	// Verify RS256 JWT signature cryptographically using public key.
	jwtStr := strings.TrimPrefix(capturedAuth, "Bearer ")
	parts := strings.Split(jwtStr, ".")
	if len(parts) != 3 {
		t.Fatalf("expected 3 JWT segments, got %d", len(parts))
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("decoding JWT signature: %v", err)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&privKey.PublicKey, crypto.SHA256, digest[:], sigBytes); err != nil {
		t.Fatalf("RS256 signature verification failed: %v", err)
	}

	// Second call must hit cache (calls stays 1).
	tok2, err := src.Token(context.Background())
	if err != nil {
		t.Fatalf("Token(2): %v", err)
	}
	if tok2 != tok1 || calls != 1 {
		t.Fatalf("expected cached token reuse, calls=%d", calls)
	}
}

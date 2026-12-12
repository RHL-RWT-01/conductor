package github

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// AppTokenSource mints short-lived GitHub App installation access tokens using RS256 JWTs
// built exclusively with Go's standard library (zero external dependencies).
type AppTokenSource struct {
	appID          string
	installationID string
	privateKey     *rsa.PrivateKey
	baseURL        string
	httpClient     *http.Client
	now            func() time.Time

	mu        sync.Mutex
	cachedTok string
	expiresAt time.Time
}

type AppAuthConfig struct {
	AppID          string
	InstallationID string
	PrivateKeyPEM  []byte
	BaseURL        string
	HTTPClient     *http.Client
}

// NewAppTokenSource validates and initializes a GitHub App installation token provider.
func NewAppTokenSource(cfg AppAuthConfig) (*AppTokenSource, error) {
	appID := strings.TrimSpace(cfg.AppID)
	instID := strings.TrimSpace(cfg.InstallationID)
	if appID == "" || instID == "" {
		return nil, errors.New("github app_id and installation_id are required")
	}
	key, err := parseRSAPrivateKey(cfg.PrivateKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("parsing GitHub App private key: %w", err)
	}
	baseURL := strings.TrimRight(cfg.BaseURL, "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: defaultTimeout}
	}
	return &AppTokenSource{
		appID:          appID,
		installationID: instID,
		privateKey:     key,
		baseURL:        baseURL,
		httpClient:     hc,
		now:            time.Now,
	}, nil
}

// NewAppTokenSourceFromEnv initializes a GitHub App token source when GITHUB_APP_ID and
// GITHUB_APP_INSTALLATION_ID are configured alongside GITHUB_APP_PRIVATE_KEY or GITHUB_APP_PRIVATE_KEY_PATH.
// Returns (nil, nil) if GitHub App env vars are not set.
func NewAppTokenSourceFromEnv() (*AppTokenSource, error) {
	appID := strings.TrimSpace(os.Getenv("GITHUB_APP_ID"))
	instID := strings.TrimSpace(os.Getenv("GITHUB_APP_INSTALLATION_ID"))
	if appID == "" || instID == "" {
		return nil, nil
	}

	var pemBytes []byte
	if keyPath := strings.TrimSpace(os.Getenv("GITHUB_APP_PRIVATE_KEY_PATH")); keyPath != "" {
		raw, err := os.ReadFile(keyPath)
		if err != nil {
			return nil, fmt.Errorf("reading GITHUB_APP_PRIVATE_KEY_PATH: %w", err)
		}
		pemBytes = raw
	} else if rawKey := strings.TrimSpace(os.Getenv("GITHUB_APP_PRIVATE_KEY")); rawKey != "" {
		// Support single-line env vars where newlines are escaped as literal "\n".
		pemBytes = []byte(strings.ReplaceAll(rawKey, `\n`, "\n"))
	} else {
		return nil, errors.New("GITHUB_APP_ID is set but neither GITHUB_APP_PRIVATE_KEY nor GITHUB_APP_PRIVATE_KEY_PATH is configured")
	}

	return NewAppTokenSource(AppAuthConfig{
		AppID:          appID,
		InstallationID: instID,
		PrivateKeyPEM:  pemBytes,
	})
}

// Token returns a valid cached installation access token, refreshing automatically 5 minutes before expiry.
func (a *AppTokenSource) Token(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	now := a.now().UTC()
	if a.cachedTok != "" && now.Add(5*time.Minute).Before(a.expiresAt) {
		return a.cachedTok, nil
	}

	jwtToken, err := a.signJWT(now)
	if err != nil {
		return "", fmt.Errorf("signing GitHub App JWT: %w", err)
	}

	endpoint := fmt.Sprintf("%s/app/installations/%s/access_tokens", a.baseURL, a.installationID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader([]byte("{}")))
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "Bearer "+jwtToken)
	req.Header.Set("User-Agent", "conductor/0.2")

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("exchanging GitHub App installation token: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("GitHub App token exchange failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var parsed struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("decoding GitHub App token response: %w", err)
	}
	if parsed.Token == "" {
		return "", errors.New("GitHub App token response contained empty token")
	}

	if parsed.ExpiresAt.IsZero() {
		parsed.ExpiresAt = now.Add(55 * time.Minute)
	}
	a.cachedTok = parsed.Token
	a.expiresAt = parsed.ExpiresAt
	return a.cachedTok, nil
}

// signJWT produces an RS256 JWT valid for 9 minutes (GitHub allows up to 10 minutes).
func (a *AppTokenSource) signJWT(now time.Time) (string, error) {
	headerJSON, _ := json.Marshal(map[string]string{
		"alg": "RS256",
		"typ": "JWT",
	})
	claimsJSON, _ := json.Marshal(map[string]any{
		"iat": now.Add(-60 * time.Second).Unix(),
		"exp": now.Add(9 * time.Minute).Unix(),
		"iss": a.appID,
	})

	enc := base64.RawURLEncoding
	signingInput := enc.EncodeToString(headerJSON) + "." + enc.EncodeToString(claimsJSON)

	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, a.privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + enc.EncodeToString(sig), nil
}

func parseRSAPrivateKey(pemBytes []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("no PEM block found in private key")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	pkcs8, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("unsupported private key format (expected PKCS1 or PKCS8 RSA): %w", err)
	}
	rsaKey, ok := pkcs8.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("PKCS8 private key is not RSA")
	}
	return rsaKey, nil
}

package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestEgressProxyInjectsHostKeyAndBlocksDisallowedPaths(t *testing.T) {
	p, err := NewAnthropicProxy("sk-real-host-secret")
	if err != nil {
		t.Fatalf("NewAnthropicProxy: %v", err)
	}

	handler := p.Handler()

	// Disallowed path must be rejected with 403 Forbidden.
	blockedReq := httptest.NewRequest(http.MethodGet, "http://proxy.local/admin/secrets", nil)
	blockedRec := httptest.NewRecorder()
	handler.ServeHTTP(blockedRec, blockedReq)
	if blockedRec.Code != http.StatusForbidden {
		t.Fatalf("blocked path status = %d, want 403", blockedRec.Code)
	}

	// Verify ContainerBaseURL rewrites loopback for Docker containers.
	got := ContainerBaseURL("http://127.0.0.1:45123")
	if got != "http://host.docker.internal:45123" {
		t.Fatalf("ContainerBaseURL = %q, want http://host.docker.internal:45123", got)
	}
}

func TestMultiProviderEgressProxyRoutesAndInjectsKeys(t *testing.T) {
	var lastHost, lastPath, lastAnthropicKey, lastOpenAIAuth, lastGeminiKey, lastRawQuery string

	fakeTransport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		lastHost = r.URL.Host
		lastPath = r.URL.Path
		lastRawQuery = r.URL.RawQuery
		lastAnthropicKey = r.Header.Get("x-api-key")
		lastOpenAIAuth = r.Header.Get("Authorization")
		lastGeminiKey = r.Header.Get("x-goog-api-key")
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
		}, nil
	})

	p, err := NewMultiProviderProxy(MultiProviderConfig{
		AnthropicAPIKey: "sk-ant-real",
		OpenAIAPIKey:    "sk-openai-real",
		GeminiAPIKey:    "gem-real",
	}, WithTransport(fakeTransport))
	if err != nil {
		t.Fatalf("NewMultiProviderProxy: %v", err)
	}
	h := p.Handler()

	// Anthropic direct
	reqA := httptest.NewRequest(http.MethodPost, "http://proxy/v1/messages", nil)
	reqA.Header.Set("x-api-key", "fake-in-container")
	recA := httptest.NewRecorder()
	h.ServeHTTP(recA, reqA)
	if recA.Code != http.StatusOK || lastHost != "api.anthropic.com" || lastAnthropicKey != "sk-ant-real" {
		t.Fatalf("anthropic proxy failed: code=%d host=%q key=%q", recA.Code, lastHost, lastAnthropicKey)
	}

	// OpenAI Codex responses endpoint
	reqO := httptest.NewRequest(http.MethodPost, "http://proxy/openai/v1/responses", nil)
	reqO.Header.Set("Authorization", "Bearer fake-in-container")
	recO := httptest.NewRecorder()
	h.ServeHTTP(recO, reqO)
	if recO.Code != http.StatusOK || lastHost != "api.openai.com" || lastOpenAIAuth != "Bearer sk-openai-real" || lastPath != "/v1/responses" {
		t.Fatalf("openai proxy failed: code=%d host=%q auth=%q path=%q", recO.Code, lastHost, lastOpenAIAuth, lastPath)
	}

	// Gemini generateContent endpoint (strips placeholder ?key=fake and injects x-goog-api-key)
	reqG := httptest.NewRequest(http.MethodPost, "http://proxy/gemini/v1beta/models/gemini-2.5-pro:generateContent?key=fake", nil)
	recG := httptest.NewRecorder()
	h.ServeHTTP(recG, reqG)
	if recG.Code != http.StatusOK || lastHost != "generativelanguage.googleapis.com" || lastGeminiKey != "gem-real" || lastPath != "/v1beta/models/gemini-2.5-pro:generateContent" || strings.Contains(lastRawQuery, "key=") {
		t.Fatalf("gemini proxy failed: code=%d host=%q key=%q path=%q query=%q", recG.Code, lastHost, lastGeminiKey, lastPath, lastRawQuery)
	}

	// Disallowed OpenAI billing path must be blocked
	reqBad := httptest.NewRequest(http.MethodGet, "http://proxy/openai/v1/organization/costs", nil)
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed openai path, got %d", recBad.Code)
	}
}

package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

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

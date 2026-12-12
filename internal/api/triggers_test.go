package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/store"
	"github.com/rahul-rawat/engineering-factory/internal/triggers"
)

func TestAPIAuthAndSignedWebhookTriggerFlow(t *testing.T) {
	t.Setenv("FACTORY_API_AUTH_TOKEN", "super-secret-cloud-token")
	t.Setenv("FACTORY_DAILY_BUDGET_USD", "25")

	ctx := context.Background()
	mem := store.NewMemoryStore()
	eng := engine.New(mem)
	srv := NewServer(mem, eng, nil)

	proj, _ := mem.EnsureDefaultProject(ctx)
	repoRec, _ := mem.UpsertRepository(ctx, domain.Repository{
		ProjectID: proj.ID, Owner: "acme", Name: "api", FullName: "acme/api",
		CloneURL: "https://github.com/acme/api.git", DefaultBranch: "main",
	})

	// 1. Unauthenticated /api/v1/repos must be rejected with 401.
	unauthReq := httptest.NewRequest(http.MethodGet, "/api/v1/repos", nil)
	unauthRec := httptest.NewRecorder()
	srv.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth GET /api/v1/repos = %d, want 401", unauthRec.Code)
	}

	// 2. /healthz stays open without Bearer token.
	healthReq := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	healthRec := httptest.NewRecorder()
	srv.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusOK {
		t.Fatalf("GET /healthz = %d, want 200", healthRec.Code)
	}

	// 3. Create a custom webhook trigger rule with Bearer auth.
	createBody := `{"repository_id":"` + repoRec.ID + `","name":"Datadog 5xx Alert","source":"custom","autonomy_mode":"auto_draft_pr","priority":10}`
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/triggers", bytes.NewBufferString(createBody))
	createReq.Header.Set("Authorization", "Bearer super-secret-cloud-token")
	createRec := httptest.NewRecorder()
	srv.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/triggers = %d (%s)", createRec.Code, createRec.Body.String())
	}

	var created struct {
		Trigger     domain.TriggerRule `json:"trigger"`
		WebhookPath string             `json:"webhook_path"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode trigger response: %v", err)
	}
	if created.Trigger.WebhookSecret == "" || created.WebhookPath == "" {
		t.Fatalf("expected generated webhook secret & path, got %+v", created)
	}

	// 4. Unsigned webhook call is rejected with 401 (no Bearer token needed, HMAC required!).
	payload := []byte(`{"title":"Checkout 502 spike","description":"Fix upstream timeout","dedupe_key":"dd-502"}`)
	badHookReq := httptest.NewRequest(http.MethodPost, created.WebhookPath, bytes.NewReader(payload))
	badHookRec := httptest.NewRecorder()
	srv.ServeHTTP(badHookRec, badHookReq)
	if badHookRec.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned webhook = %d, want 401", badHookRec.Code)
	}

	// 5. Valid HMAC-signed webhook creates an autonomous task!
	goodHookReq := httptest.NewRequest(http.MethodPost, created.WebhookPath, bytes.NewReader(payload))
	goodHookReq.Header.Set("X-Factory-Signature", triggers.ComputeHMACSHA256(created.Trigger.WebhookSecret, payload))
	goodHookRec := httptest.NewRecorder()
	srv.ServeHTTP(goodHookRec, goodHookReq)
	if goodHookRec.Code != http.StatusAccepted {
		t.Fatalf("signed webhook = %d, want 202 (%s)", goodHookRec.Code, goodHookRec.Body.String())
	}

	// 6. Verify /api/v1/budget returns configured $25 cap.
	budReq := httptest.NewRequest(http.MethodGet, "/api/v1/budget", nil)
	budReq.Header.Set("Authorization", "Bearer super-secret-cloud-token")
	budRec := httptest.NewRecorder()
	srv.ServeHTTP(budRec, budReq)
	if budRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/budget = %d", budRec.Code)
	}
	var bud domain.BudgetStatus
	_ = json.Unmarshal(budRec.Body.Bytes(), &bud)
	if bud.DailyBudgetCapUSD != 25 || bud.BudgetExceeded {
		t.Fatalf("unexpected budget status: %+v", bud)
	}
}

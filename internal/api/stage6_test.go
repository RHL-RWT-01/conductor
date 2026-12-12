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
)

func TestCORSMetricsAndPolicyEndpoints(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	eng := engine.New(mem)
	srv := NewServer(mem, eng, nil)

	// 1. CORS preflight from separately deployed Next.js dashboard (localhost:3000)
	preReq := httptest.NewRequest(http.MethodOptions, "/api/v1/metrics", nil)
	preReq.Header.Set("Origin", "http://localhost:3000")
	preRec := httptest.NewRecorder()
	srv.ServeHTTP(preRec, preReq)
	if preRec.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS /api/v1/metrics = %d, want 204", preRec.Code)
	}
	if preRec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Fatalf("unexpected CORS origin header: %q", preRec.Header().Get("Access-Control-Allow-Origin"))
	}

	// 2. Per-repository concurrency policy update via PATCH /api/v1/repos/{id}/policy
	proj, _ := mem.EnsureDefaultProject(ctx)
	repoRec, _ := mem.UpsertRepository(ctx, domain.Repository{
		ProjectID: proj.ID, Owner: "acme", Name: "app", FullName: "acme/app",
		CloneURL: "https://github.com/acme/app.git", DefaultBranch: "main",
	})

	polReq := httptest.NewRequest(
		http.MethodPatch,
		"/api/v1/repos/"+repoRec.ID+"/policy",
		bytes.NewBufferString(`{"max_concurrent_tasks":3,"default_max_repairs":1}`),
	)
	polRec := httptest.NewRecorder()
	srv.ServeHTTP(polRec, polReq)
	if polRec.Code != http.StatusOK {
		t.Fatalf("PATCH policy status = %d (%s)", polRec.Code, polRec.Body.String())
	}

	var updatedRepo domain.Repository
	_ = json.Unmarshal(polRec.Body.Bytes(), &updatedRepo)
	if updatedRepo.MaxConcurrentTasks != 3 || updatedRepo.DefaultMaxRepairs != 1 {
		t.Fatalf("unexpected updated policy: %+v", updatedRepo)
	}

	// 3. Metrics endpoint at GET /api/v1/metrics
	mReq := httptest.NewRequest(http.MethodGet, "/api/v1/metrics", nil)
	mRec := httptest.NewRecorder()
	srv.ServeHTTP(mRec, mReq)
	if mRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/metrics status = %d", mRec.Code)
	}

	var metrics domain.FactoryMetrics
	if err := json.Unmarshal(mRec.Body.Bytes(), &metrics); err != nil {
		t.Fatalf("decoding metrics: %v", err)
	}
	if metrics.TotalRepositories != 1 {
		t.Fatalf("total_repositories = %d, want 1", metrics.TotalRepositories)
	}
}

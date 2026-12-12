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

func TestOnboardWorkflowAndInspectEndpoints(t *testing.T) {
	mem := store.NewMemoryStore()
	eng := engine.New(mem)
	srv := NewServer(mem, eng, nil)

	// 1. Trigger onboarding via POST /api/v1/repos/onboard
	body := bytes.NewBufferString(`{"repo":"acme/widget","skip_baseline":true}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/repos/onboard", body)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (%s)", rec.Code, rec.Body.String())
	}

	var onboardResp onboardRepoResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &onboardResp); err != nil {
		t.Fatalf("decoding onboard response: %v", err)
	}
	if onboardResp.WorkflowRunID == "" || onboardResp.Status != string(domain.WorkflowPending) {
		t.Fatalf("unexpected onboard response: %+v", onboardResp)
	}

	// 2. Inspect workflow run via GET /api/v1/workflows/{id}
	wfReq := httptest.NewRequest(http.MethodGet, "/api/v1/workflows/"+onboardResp.WorkflowRunID, nil)
	wfRec := httptest.NewRecorder()
	srv.ServeHTTP(wfRec, wfReq)
	if wfRec.Code != http.StatusOK {
		t.Fatalf("get workflow status = %d (%s)", wfRec.Code, wfRec.Body.String())
	}

	// 3. Cancel pending workflow via POST /api/v1/workflows/{id}/cancel
	cancelReq := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/"+onboardResp.WorkflowRunID+"/cancel", nil)
	cancelRec := httptest.NewRecorder()
	srv.ServeHTTP(cancelRec, cancelReq)
	if cancelRec.Code != http.StatusOK {
		t.Fatalf("cancel workflow status = %d (%s)", cancelRec.Code, cancelRec.Body.String())
	}
	cancelledRun, _ := mem.GetWorkflowRun(context.Background(), onboardResp.WorkflowRunID)
	if cancelledRun.Status != domain.WorkflowCancelled {
		t.Fatalf("workflow status after cancel = %q, want cancelled", cancelledRun.Status)
	}

	// 4. Persist a repository and query it via GET /api/v1/repos and /by-slug
	proj, _ := mem.EnsureDefaultProject(context.Background())
	saved, err := mem.UpsertRepository(context.Background(), domain.Repository{
		ProjectID:        proj.ID,
		Owner:            "acme",
		Name:             "widget",
		FullName:         "acme/widget",
		CloneURL:         "https://github.com/acme/widget.git",
		DefaultBranch:    "main",
		OnboardingStatus: domain.OnboardingCompleted,
	})
	if err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/repos", nil)
	listRec := httptest.NewRecorder()
	srv.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list status = %d", listRec.Code)
	}

	var listResp struct {
		Repositories []domain.Repository `json:"repositories"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decoding list response: %v", err)
	}
	if len(listResp.Repositories) != 1 || listResp.Repositories[0].ID != saved.ID {
		t.Fatalf("unexpected list response: %+v", listResp.Repositories)
	}

	slugReq := httptest.NewRequest(http.MethodGet, "/api/v1/repos/by-slug?slug=acme/widget", nil)
	slugRec := httptest.NewRecorder()
	srv.ServeHTTP(slugRec, slugReq)
	if slugRec.Code != http.StatusOK {
		t.Fatalf("by-slug status = %d (%s)", slugRec.Code, slugRec.Body.String())
	}
}

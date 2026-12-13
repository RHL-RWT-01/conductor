package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/store"
	"github.com/rahul-rawat/engineering-factory/internal/workflow"
)

func TestSlackInteractiveApprovalAndTaskDiffAndReviseEndpoints(t *testing.T) {
	t.Setenv("SLACK_SIGNING_SECRET", "slack_test_secret")

	st := store.NewMemoryStore()
	eng := engine.New(st)
	srv := NewServer(st, eng, nil)

	ctx := context.Background()
	proj, _ := st.EnsureDefaultProject(ctx)
	repo, _ := st.UpsertRepository(ctx, domain.Repository{
		ProjectID:     proj.ID,
		Owner:         "acme",
		Name:          "api",
		FullName:      "acme/api",
		DefaultBranch: "main",
	})
	wf, _ := eng.Enqueue(ctx, workflow.KindTaskPipeline, workflow.TaskPipelineInput{TaskID: "task_pending"}, engine.EnqueueOptions{})
	_ = st.PauseWorkflowRun(ctx, wf.ID, "await_signal:plan_decision_v2")

	task, _ := st.CreateTask(ctx, domain.Task{
		RepositoryID:  repo.ID,
		WorkflowRunID: wf.ID,
		Title:         "Add idempotency keys",
		Status:        domain.TaskAwaitingPlanApproval,
	})

	// 1. Test POST /api/v1/tasks/{id}/revise delivers to active signal `plan_decision_v2`
	revBody := `{"reviewer":"alice","comment":"Also add unit test for expired keys"}`
	revReq := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/"+task.ID+"/revise", bytes.NewBufferString(revBody))
	revRec := httptest.NewRecorder()
	srv.ServeHTTP(revRec, revReq)
	if revRec.Code != http.StatusAccepted {
		t.Fatalf("revise status = %d, want 202 (%s)", revRec.Code, revRec.Body.String())
	}
	sig, ok, err := st.ConsumeWorkflowSignal(ctx, wf.ID, "plan_decision_v2")
	if err != nil || !ok {
		t.Fatalf("expected signal on plan_decision_v2, ok=%v err=%v", ok, err)
	}
	var dec domain.PlanDecision
	if err := json.Unmarshal(sig.PayloadJSON, &dec); err != nil {
		t.Fatalf("unmarshal decision: %v", err)
	}
	if dec.EffectiveAction() != "revise" || dec.Comment != "Also add unit test for expired keys" {
		t.Fatalf("unexpected revision decision: %+v", dec)
	}

	// 2. Test Slack interactive button approval with valid X-Slack-Signature
	slackPayload := `{"user":{"username":"rahul"},"actions":[{"action_id":"conductor_approve_plan","value":"` + task.ID + `"}]}`
	form := url.Values{}
	form.Set("payload", slackPayload)
	rawBody := []byte(form.Encode())
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte("slack_test_secret"))
	mac.Write([]byte("v0:" + ts + ":" + string(rawBody)))
	sigHeader := "v0=" + hex.EncodeToString(mac.Sum(nil))

	slackReq := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/slack/actions", bytes.NewReader(rawBody))
	slackReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	slackReq.Header.Set("X-Slack-Request-Timestamp", ts)
	slackReq.Header.Set("X-Slack-Signature", sigHeader)
	slackRec := httptest.NewRecorder()
	srv.ServeHTTP(slackRec, slackReq)
	if slackRec.Code != http.StatusOK {
		t.Fatalf("slack action status = %d, want 200 (%s)", slackRec.Code, slackRec.Body.String())
	}

	sig2, ok, _ := st.ConsumeWorkflowSignal(ctx, wf.ID, "plan_decision_v2")
	if !ok {
		t.Fatalf("expected slack approval signal")
	}
	var dec2 domain.PlanDecision
	_ = json.Unmarshal(sig2.PayloadJSON, &dec2)
	if dec2.EffectiveAction() != "approve" || dec2.Reviewer != "slack:@rahul" {
		t.Fatalf("unexpected slack decision: %+v", dec2)
	}

	// 3. Test GET /api/v1/tasks/{id}/diff serves persisted unified diff artifact
	diffBytes, _ := json.Marshal(domain.TaskDiff{
		TaskID:       task.ID,
		HeadSHA:      "abc12345",
		BaseSHA:      "00011122",
		BranchName:   "factory/idempotency",
		ChangedFiles: []string{"handler.go"},
		DiffStats:    &contracts.DiffStats{FilesChanged: 1, Insertions: 12, Deletions: 2},
		Diff:         "diff --git a/handler.go b/handler.go\n+idempotency",
	})
	_, _ = st.CreateArtifact(ctx, domain.Artifact{
		RepositoryID:  repo.ID,
		WorkflowRunID: wf.ID,
		Kind:          "task_diff",
		ContentType:   "application/json",
		ContentJSON:   diffBytes,
	})

	diffReq := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/"+task.ID+"/diff", nil)
	diffRec := httptest.NewRecorder()
	srv.ServeHTTP(diffRec, diffReq)
	if diffRec.Code != http.StatusOK {
		t.Fatalf("diff status = %d, want 200 (%s)", diffRec.Code, diffRec.Body.String())
	}
	var gotDiff domain.TaskDiff
	if err := json.Unmarshal(diffRec.Body.Bytes(), &gotDiff); err != nil {
		t.Fatalf("decode diff: %v", err)
	}
	if len(gotDiff.ChangedFiles) != 1 || gotDiff.ChangedFiles[0] != "handler.go" {
		t.Fatalf("unexpected diff response: %+v", gotDiff)
	}
}

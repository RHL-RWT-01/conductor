package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/store"
)

func TestTaskLogsJSONAndSSEStream(t *testing.T) {
	st := store.NewMemoryStore()
	eng := engine.New(st)
	srv := NewServer(st, eng, nil)

	repo, err := st.UpsertRepository(context.Background(), domain.Repository{
		ProjectID:     "proj_1",
		Owner:         "acme",
		Name:          "demo",
		FullName:      "acme/demo",
		CloneURL:      "https://github.com/acme/demo.git",
		DefaultBranch: "main",
	})
	if err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}

	task, err := st.CreateTask(context.Background(), domain.Task{
		RepositoryID: repo.ID,
		Title:        "Stream test",
		Status:       domain.TaskPRCreated, // terminal so SSE closes cleanly after flushing backlog
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	_, _ = st.AppendTaskLog(context.Background(), domain.TaskLogEvent{
		TaskID:  task.ID,
		Stream:  "workflow",
		Level:   "info",
		Message: "Starting pipeline",
	})
	_, _ = st.AppendTaskLog(context.Background(), domain.TaskLogEvent{
		TaskID:  task.ID,
		Stream:  "verify",
		Level:   "info",
		Message: "[passed] unit-tests (120ms)",
	})

	// 1. JSON snapshot endpoint
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/"+task.ID+"/logs", nil)
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /logs status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var snap struct {
		Logs []domain.TaskLogEvent `json:"logs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decoding logs: %v", err)
	}
	if len(snap.Logs) != 2 {
		t.Fatalf("expected 2 log entries, got %d", len(snap.Logs))
	}

	// 2. SSE live stream endpoint
	sseRec := httptest.NewRecorder()
	sseReq := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/"+task.ID+"/logs/stream", nil)
	srv.ServeHTTP(sseRec, sseReq)
	if sseRec.Code != http.StatusOK {
		t.Fatalf("GET /logs/stream status = %d", sseRec.Code)
	}
	if ct := sseRec.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}
	body := sseRec.Body.String()
	if !strings.Contains(body, "event: log") || !strings.Contains(body, "[passed] unit-tests") || !strings.Contains(body, "event: done") {
		t.Fatalf("unexpected SSE stream body:\n%s", body)
	}
}

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/store"
)

func (s *Server) handleGetTaskLogs(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	if _, err := s.store.GetTask(r.Context(), taskID); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}

	afterID, _ := strconv.ParseInt(r.URL.Query().Get("after_id"), 10, 64)
	logs, err := s.store.ListTaskLogs(r.Context(), taskID, afterID, 500)
	if err != nil {
		s.logger.Error("listing task logs", "task_id", taskID, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to fetch task logs")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}

// handleStreamTaskLogs streams durable task execution logs over Server-Sent Events (SSE).
func (s *Server) handleStreamTaskLogs(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	task, err := s.store.GetTask(r.Context(), taskID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load task")
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	var cursor int64
	if raw := r.URL.Query().Get("after_id"); raw != "" {
		cursor, _ = strconv.ParseInt(raw, 10, 64)
	}
	if lastEventID := r.Header.Get("Last-Event-ID"); lastEventID != "" && cursor == 0 {
		cursor, _ = strconv.ParseInt(lastEventID, 10, 64)
	}

	emitBatch := func() (int, error) {
		items, listErr := s.store.ListTaskLogs(r.Context(), taskID, cursor, 200)
		if listErr != nil {
			return 0, listErr
		}
		for _, item := range items {
			raw, _ := json.Marshal(item)
			fmt.Fprintf(w, "id: %d\nevent: log\ndata: %s\n\n", item.ID, raw)
			cursor = item.ID
		}
		if len(items) > 0 {
			flusher.Flush()
		}
		return len(items), nil
	}

	if _, err := emitBatch(); err != nil {
		return
	}

	// If the task is already terminal and backlog is flushed, send done event and close cleanly.
	if isTerminalTaskStatus(task.Status) {
		fmt.Fprintf(w, "event: done\ndata: {\"status\":%q}\n\n", task.Status)
		flusher.Flush()
		return
	}

	pollTicker := time.NewTicker(500 * time.Millisecond)
	keepaliveTicker := time.NewTicker(15 * time.Second)
	defer pollTicker.Stop()
	defer keepaliveTicker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepaliveTicker.C:
			fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		case <-pollTicker.C:
			count, err := emitBatch()
			if err != nil {
				return
			}
			if count == 0 {
				if cur, err := s.store.GetTask(r.Context(), taskID); err == nil && isTerminalTaskStatus(cur.Status) {
					_, _ = emitBatch()
					fmt.Fprintf(w, "event: done\ndata: {\"status\":%q}\n\n", cur.Status)
					flusher.Flush()
					return
				}
			}
		}
	}
}

func isTerminalTaskStatus(st domain.TaskStatus) bool {
	switch st {
	case domain.TaskPRCreated, domain.TaskNeedsHuman, domain.TaskFailed, domain.TaskRejected, domain.TaskCancelled:
		return true
	default:
		return false
	}
}

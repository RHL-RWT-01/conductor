package api

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/github"
	"github.com/rahul-rawat/engineering-factory/internal/notify"
	"github.com/rahul-rawat/engineering-factory/internal/store"
	"github.com/rahul-rawat/engineering-factory/internal/triggers"
	"github.com/rahul-rawat/engineering-factory/internal/workflow"
)

// Server exposes the Engineering Factory control-plane HTTP JSON API.
type Server struct {
	store          store.Store
	engine         *engine.Engine
	processor      *triggers.Processor
	logger         *slog.Logger
	mux            *http.ServeMux
	allowedOrigins []string
	authToken      string
}

func NewServer(st store.Store, eng *engine.Engine, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	dailyCap, _ := strconv.ParseFloat(strings.TrimSpace(os.Getenv("FACTORY_DAILY_BUDGET_USD")), 64)
	var notifier notify.Notifier = notify.NoopNotifier{}
	if hookURL := strings.TrimSpace(os.Getenv("FACTORY_NOTIFY_WEBHOOK_URL")); hookURL != "" {
		notifier = notify.NewWebhookNotifier(hookURL)
	}

	s := &Server{
		store:  st,
		engine: eng,
		processor: &triggers.Processor{
			Store:             st,
			Engine:            eng,
			Notifier:          notifier,
			DailyBudgetCapUSD: dailyCap,
			Logger:            logger,
		},
		logger:         logger,
		mux:            http.NewServeMux(),
		allowedOrigins: parseAllowedOrigins(os.Getenv("FACTORY_CORS_ORIGINS")),
		authToken:      strings.TrimSpace(os.Getenv("FACTORY_API_AUTH_TOKEN")),
	}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if origin := r.Header.Get("Origin"); origin != "" && s.isOriginAllowed(origin) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Factory-Token")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}

	// Enforce optional Bearer token authentication for cloud deployments on all control-plane routes,
	// leaving /healthz and HMAC-verified /api/v1/webhooks/* reachable externally.
	if s.authToken != "" && requiresAPIAuth(r.URL.Path) {
		if !s.isAuthorized(r) {
			writeError(w, http.StatusUnauthorized, "unauthorized: valid bearer token required")
			return
		}
	}

	s.mux.ServeHTTP(w, r)
}

func requiresAPIAuth(path string) bool {
	if path == "/healthz" {
		return false
	}
	if strings.HasPrefix(path, "/api/v1/webhooks/") {
		return false
	}
	return strings.HasPrefix(path, "/api/")
}

func (s *Server) isAuthorized(r *http.Request) bool {
	token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if token == "" {
		token = strings.TrimSpace(r.Header.Get("X-Factory-Token"))
	}
	if token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(s.authToken)) == 1
}

func (s *Server) isOriginAllowed(origin string) bool {
	for _, allowed := range s.allowedOrigins {
		if allowed == "*" || strings.EqualFold(allowed, origin) {
			return true
		}
	}
	return false
}

func parseAllowedOrigins(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{"http://localhost:3000", "http://127.0.0.1:3000"}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /api/v1/metrics", s.handleMetrics)
	s.mux.HandleFunc("GET /api/v1/budget", s.handleBudgetStatus)

	s.mux.HandleFunc("GET /api/v1/triggers", s.handleListTriggers)
	s.mux.HandleFunc("POST /api/v1/triggers", s.handleCreateTrigger)
	s.mux.HandleFunc("PATCH /api/v1/triggers/{id}", s.handleUpdateTrigger)
	s.mux.HandleFunc("DELETE /api/v1/triggers/{id}", s.handleDeleteTrigger)
	s.mux.HandleFunc("GET /api/v1/triggers/events", s.handleListTriggerEvents)

	s.mux.HandleFunc("POST /api/v1/webhooks/github/{rule_id}", s.handleGitHubWebhook)
	s.mux.HandleFunc("POST /api/v1/webhooks/sentry/{rule_id}", s.handleSentryWebhook)
	s.mux.HandleFunc("POST /api/v1/webhooks/linear/{rule_id}", s.handleLinearWebhook)
	s.mux.HandleFunc("POST /api/v1/webhooks/jira/{rule_id}", s.handleJiraWebhook)
	s.mux.HandleFunc("POST /api/v1/webhooks/custom/{rule_id}", s.handleCustomWebhook)
	s.mux.HandleFunc("POST /api/v1/webhooks/slack/actions", s.handleSlackInteractive)

	s.mux.HandleFunc("POST /api/v1/repos/onboard", s.handleOnboardRepo)
	s.mux.HandleFunc("GET /api/v1/repos", s.handleListRepos)
	s.mux.HandleFunc("GET /api/v1/repos/by-slug", s.handleGetRepoBySlug)
	s.mux.HandleFunc("GET /api/v1/repos/{id}", s.handleGetRepo)
	s.mux.HandleFunc("PATCH /api/v1/repos/{id}/policy", s.handleUpdateRepoPolicy)
	s.mux.HandleFunc("GET /api/v1/repos/{id}/baseline", s.handleGetBaseline)

	s.mux.HandleFunc("GET /api/v1/workflows", s.handleListWorkflows)
	s.mux.HandleFunc("GET /api/v1/workflows/{id}", s.handleGetWorkflow)
	s.mux.HandleFunc("POST /api/v1/workflows/{id}/cancel", s.handleCancelWorkflow)
	s.mux.HandleFunc("POST /api/v1/workflows/{id}/signals", s.handleSignalWorkflow)

	s.mux.HandleFunc("POST /api/v1/tasks", s.handleCreateTask)
	s.mux.HandleFunc("GET /api/v1/tasks", s.handleListTasks)
	s.mux.HandleFunc("GET /api/v1/tasks/{id}", s.handleGetTask)
	s.mux.HandleFunc("GET /api/v1/tasks/{id}/plan", s.handleGetTaskPlan)
	s.mux.HandleFunc("GET /api/v1/tasks/{id}/runs", s.handleGetTaskRuns)
	s.mux.HandleFunc("GET /api/v1/tasks/{id}/logs", s.handleGetTaskLogs)
	s.mux.HandleFunc("GET /api/v1/tasks/{id}/logs/stream", s.handleStreamTaskLogs)
	s.mux.HandleFunc("GET /api/v1/tasks/{id}/review", s.handleGetTaskReview)
	s.mux.HandleFunc("GET /api/v1/tasks/{id}/diff", s.handleGetTaskDiff)
	s.mux.HandleFunc("GET /api/v1/tasks/{id}/pr", s.handleGetTaskPR)
	s.mux.HandleFunc("POST /api/v1/tasks/{id}/approve", s.handleApproveTaskPlan)
	s.mux.HandleFunc("POST /api/v1/tasks/{id}/reject", s.handleRejectTaskPlan)
	s.mux.HandleFunc("POST /api/v1/tasks/{id}/revise", s.handleReviseTaskPlan)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	metrics, err := s.store.ComputeMetrics(r.Context())
	if err != nil {
		s.logger.Error("computing factory metrics", "err", err)
		writeError(w, http.StatusInternalServerError, "failed to compute metrics")
		return
	}
	writeJSON(w, http.StatusOK, metrics)
}

func (s *Server) handleUpdateRepoPolicy(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var policy domain.RepoPolicy
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&policy); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON body: %v", err))
		return
	}
	updated, err := s.store.UpdateRepositoryPolicy(r.Context(), id, policy)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "repository not found")
		return
	}
	if err != nil {
		s.logger.Error("updating repository policy", "id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to update repository policy")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

type onboardRepoRequest struct {
	Repo           string                     `json:"repo"`
	SkipBaseline   bool                       `json:"skip_baseline"`
	OverrideConfig *domain.RepoOverrideConfig `json:"override_config,omitempty"`
}

type onboardRepoResponse struct {
	WorkflowRunID string `json:"workflow_run_id"`
	Repo          string `json:"repo"`
	Status        string `json:"status"`
}

func (s *Server) handleOnboardRepo(w http.ResponseWriter, r *http.Request) {
	var req onboardRepoRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON body: %v", err))
		return
	}

	owner, name, err := github.ParseRepoSlug(req.Repo)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	run, err := s.engine.Enqueue(
		r.Context(),
		workflow.KindRepoOnboarding,
		workflow.OnboardRepositoryInput{
			Owner:          owner,
			Name:           name,
			SkipBaseline:   req.SkipBaseline,
			OverrideConfig: req.OverrideConfig,
		},
		engine.EnqueueOptions{MaxAttempts: 3},
	)
	if err != nil {
		s.logger.Error("enqueueing onboarding workflow", "repo", owner+"/"+name, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue onboarding workflow")
		return
	}

	writeJSON(w, http.StatusAccepted, onboardRepoResponse{
		WorkflowRunID: run.ID,
		Repo:          owner + "/" + name,
		Status:        string(run.Status),
	})
}

func (s *Server) handleListRepos(w http.ResponseWriter, r *http.Request) {
	repos, err := s.store.ListRepositories(r.Context())
	if err != nil {
		s.logger.Error("listing repositories", "err", err)
		writeError(w, http.StatusInternalServerError, "failed to list repositories")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repositories": repos})
}

func (s *Server) handleGetRepo(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	repo, err := s.store.GetRepository(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "repository not found")
		return
	}
	if err != nil {
		s.logger.Error("getting repository", "id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to fetch repository")
		return
	}
	writeJSON(w, http.StatusOK, repo)
}

func (s *Server) handleGetRepoBySlug(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.URL.Query().Get("slug"))
	if slug == "" {
		writeError(w, http.StatusBadRequest, "slug query parameter is required")
		return
	}
	repo, err := s.store.GetRepositoryBySlug(r.Context(), slug)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "repository not found")
		return
	}
	if err != nil {
		s.logger.Error("getting repository by slug", "slug", slug, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to fetch repository")
		return
	}
	writeJSON(w, http.StatusOK, repo)
}

func (s *Server) handleGetBaseline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	run, err := s.store.GetLatestVerificationRun(r.Context(), id, "baseline")
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no baseline verification run found for repository")
		return
	}
	if err != nil {
		s.logger.Error("getting latest baseline", "repo_id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to fetch baseline verification")
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleListWorkflows(w http.ResponseWriter, r *http.Request) {
	runs, err := s.store.ListWorkflowRuns(r.Context(), 50)
	if err != nil {
		s.logger.Error("listing workflow runs", "err", err)
		writeError(w, http.StatusInternalServerError, "failed to list workflow runs")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workflows": runs})
}

func (s *Server) handleGetWorkflow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	run, err := s.store.GetWorkflowRun(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "workflow run not found")
		return
	}
	if err != nil {
		s.logger.Error("getting workflow run", "id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to fetch workflow run")
		return
	}

	steps, err := s.store.ListWorkflowSteps(r.Context(), id)
	if err != nil {
		s.logger.Error("listing workflow steps", "id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to fetch workflow steps")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"workflow": run,
		"steps":    steps,
	})
}

func (s *Server) handleCancelWorkflow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := s.store.RequestCancelWorkflowRun(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "workflow run not found")
		return
	}
	if err != nil {
		s.logger.Error("cancelling workflow run", "id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to cancel workflow run")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"workflow_run_id": id,
		"status":          "cancel_requested",
	})
}

type sendSignalRequest struct {
	Name    string          `json:"name"`
	Payload json.RawMessage `json:"payload"`
}

func (s *Server) handleSignalWorkflow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req sendSignalRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON body: %v", err))
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "signal name is required")
		return
	}

	err := s.store.SendWorkflowSignal(r.Context(), id, req.Name, req.Payload)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "workflow run not found")
		return
	}
	if err != nil {
		s.logger.Error("sending workflow signal", "id", id, "signal", req.Name, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to send workflow signal")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"workflow_run_id": id,
		"signal":          req.Name,
		"status":          "queued",
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

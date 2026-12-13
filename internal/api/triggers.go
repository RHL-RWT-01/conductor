package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/github"
	"github.com/rahul-rawat/engineering-factory/internal/store"
	"github.com/rahul-rawat/engineering-factory/internal/triggers"
)

func (s *Server) handleBudgetStatus(w http.ResponseWriter, r *http.Request) {
	status, err := s.processor.BudgetStatus(r.Context())
	if err != nil {
		s.logger.Error("computing budget status", "err", err)
		writeError(w, http.StatusInternalServerError, "failed to compute budget status")
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleListTriggers(w http.ResponseWriter, r *http.Request) {
	repoID := strings.TrimSpace(r.URL.Query().Get("repository_id"))
	rules, err := s.store.ListTriggerRules(r.Context(), repoID)
	if err != nil {
		s.logger.Error("listing trigger rules", "err", err)
		writeError(w, http.StatusInternalServerError, "failed to list trigger rules")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"triggers": rules})
}

type createTriggerRequest struct {
	RepositoryID      string               `json:"repository_id,omitempty"`
	Repo              string               `json:"repo,omitempty"`
	Name              string               `json:"name"`
	Source            domain.TriggerSource `json:"source"`
	Enabled           *bool                `json:"enabled,omitempty"`
	AutonomyMode      domain.AutonomyMode  `json:"autonomy_mode,omitempty"`
	Filter            domain.TriggerFilter `json:"filter,omitempty"`
	CooldownSeconds   *int                 `json:"cooldown_seconds,omitempty"`
	MaxRecursionDepth *int                 `json:"max_recursion_depth,omitempty"`
	Priority          int                  `json:"priority,omitempty"`
}

func (s *Server) handleCreateTrigger(w http.ResponseWriter, r *http.Request) {
	var req createTriggerRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON body: %v", err))
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	switch req.Source {
	case domain.TriggerSourceGitHub,
		domain.TriggerSourceSentry,
		domain.TriggerSourceLinear,
		domain.TriggerSourceJira,
		domain.TriggerSourceCustom,
		domain.TriggerSourceSchedule:
	default:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported trigger source %q", req.Source))
		return
	}

	var repository domain.Repository
	var err error
	switch {
	case strings.TrimSpace(req.RepositoryID) != "":
		repository, err = s.store.GetRepository(r.Context(), strings.TrimSpace(req.RepositoryID))
	case strings.TrimSpace(req.Repo) != "":
		owner, name, parseErr := github.ParseRepoSlug(req.Repo)
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, parseErr.Error())
			return
		}
		repository, err = s.store.GetRepositoryBySlug(r.Context(), owner+"/"+name)
	default:
		writeError(w, http.StatusBadRequest, "either repository_id or repo is required")
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "repository not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load repository")
		return
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	cooldown := 3600
	if req.CooldownSeconds != nil && *req.CooldownSeconds >= 0 {
		cooldown = *req.CooldownSeconds
	}
	maxDepth := 2
	if req.MaxRecursionDepth != nil && *req.MaxRecursionDepth > 0 {
		maxDepth = *req.MaxRecursionDepth
	}
	autonomy := req.AutonomyMode
	if autonomy != domain.AutonomyAutoDraftPR {
		autonomy = domain.AutonomyRequirePlanApproval
	}

	secret := ""
	if req.Source != domain.TriggerSourceSchedule {
		secret = triggers.GenerateWebhookSecret()
	}

	rule, err := s.store.CreateTriggerRule(r.Context(), domain.TriggerRule{
		RepositoryID:      repository.ID,
		Name:              strings.TrimSpace(req.Name),
		Source:            req.Source,
		Enabled:           enabled,
		WebhookSecret:     secret,
		AutonomyMode:      autonomy,
		Filter:            req.Filter,
		CooldownSeconds:   cooldown,
		MaxRecursionDepth: maxDepth,
		Priority:          req.Priority,
	})
	if err != nil {
		s.logger.Error("creating trigger rule", "err", err)
		writeError(w, http.StatusInternalServerError, "failed to create trigger rule")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"trigger":      rule,
		"webhook_path": webhookPathForRule(rule),
	})
}

func (s *Server) handleUpdateTrigger(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	existing, err := s.store.GetTriggerRule(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "trigger rule not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch trigger rule")
		return
	}

	var req struct {
		Name              *string               `json:"name,omitempty"`
		Enabled           *bool                 `json:"enabled,omitempty"`
		AutonomyMode      *domain.AutonomyMode  `json:"autonomy_mode,omitempty"`
		Filter            *domain.TriggerFilter `json:"filter,omitempty"`
		CooldownSeconds   *int                  `json:"cooldown_seconds,omitempty"`
		MaxRecursionDepth *int                  `json:"max_recursion_depth,omitempty"`
		Priority          *int                  `json:"priority,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON body: %v", err))
		return
	}

	if req.Name != nil {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if req.AutonomyMode != nil {
		existing.AutonomyMode = *req.AutonomyMode
	}
	if req.Filter != nil {
		existing.Filter = *req.Filter
	}
	if req.CooldownSeconds != nil {
		existing.CooldownSeconds = *req.CooldownSeconds
	}
	if req.MaxRecursionDepth != nil {
		existing.MaxRecursionDepth = *req.MaxRecursionDepth
	}
	if req.Priority != nil {
		existing.Priority = *req.Priority
	}

	updated, err := s.store.UpdateTriggerRule(r.Context(), existing)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update trigger rule")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteTrigger(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := s.store.DeleteTriggerRule(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "trigger rule not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete trigger rule")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (s *Server) handleListTriggerEvents(w http.ResponseWriter, r *http.Request) {
	events, err := s.store.ListTriggerEvents(r.Context(), 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list trigger events")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

func (s *Server) handleGitHubWebhook(w http.ResponseWriter, r *http.Request) {
	s.handleSignedWebhook(w, r, domain.TriggerSourceGitHub, func(rule domain.TriggerRule, body []byte) (triggers.ParsedEvent, error) {
		eventName := strings.TrimSpace(r.Header.Get("X-GitHub-Event"))
		if eventName == "ping" {
			return triggers.ParsedEvent{Action: triggers.ActionIgnore, EventType: "ping", IgnoreReason: "github ping"}, nil
		}
		return triggers.ParseGitHubEvent(eventName, body, rule.Filter)
	})
}

func (s *Server) handleSentryWebhook(w http.ResponseWriter, r *http.Request) {
	s.handleSignedWebhook(w, r, domain.TriggerSourceSentry, func(_ domain.TriggerRule, body []byte) (triggers.ParsedEvent, error) {
		return triggers.ParseSentryEvent(body)
	})
}

func (s *Server) handleLinearWebhook(w http.ResponseWriter, r *http.Request) {
	s.handleSignedWebhook(w, r, domain.TriggerSourceLinear, func(rule domain.TriggerRule, body []byte) (triggers.ParsedEvent, error) {
		return triggers.ParseLinearEvent(body, rule.Filter)
	})
}

func (s *Server) handleJiraWebhook(w http.ResponseWriter, r *http.Request) {
	s.handleSignedWebhook(w, r, domain.TriggerSourceJira, func(rule domain.TriggerRule, body []byte) (triggers.ParsedEvent, error) {
		return triggers.ParseJiraEvent(body, rule.Filter)
	})
}

func (s *Server) handleCustomWebhook(w http.ResponseWriter, r *http.Request) {
	s.handleSignedWebhook(w, r, domain.TriggerSourceCustom, func(rule domain.TriggerRule, body []byte) (triggers.ParsedEvent, error) {
		return triggers.ParseCustomEvent(body, rule.Filter)
	})
}

func (s *Server) handleSignedWebhook(
	w http.ResponseWriter,
	r *http.Request,
	expectedSource domain.TriggerSource,
	parse func(domain.TriggerRule, []byte) (triggers.ParsedEvent, error),
) {
	ruleID := r.PathValue("rule_id")
	rule, err := s.store.GetTriggerRule(r.Context(), ruleID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "trigger rule not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load trigger rule")
		return
	}
	if rule.Source != expectedSource {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("rule %s expects source %q, not %q", ruleID, rule.Source, expectedSource))
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed reading webhook body")
		return
	}

	sigHeader := firstHeader(r, "X-Hub-Signature-256", "Linear-Signature", "X-Jira-Signature", "Sentry-Hook-Signature", "X-Factory-Signature")
	if !triggers.VerifyHMACSHA256(rule.WebhookSecret, body, sigHeader) {
		writeError(w, http.StatusUnauthorized, "invalid webhook HMAC-SHA256 signature")
		return
	}

	parsed, err := parse(rule, body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	outcome, err := s.processor.ProcessRule(r.Context(), rule, parsed, body)
	if err != nil {
		s.logger.Error("processing webhook trigger", "rule_id", rule.ID, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to process webhook")
		return
	}

	statusCode := http.StatusOK
	if outcome.Event.Status == domain.TriggerEventAccepted {
		statusCode = http.StatusAccepted
	}
	writeJSON(w, statusCode, outcome)
}

func webhookPathForRule(rule domain.TriggerRule) string {
	switch rule.Source {
	case domain.TriggerSourceGitHub:
		return "/api/v1/webhooks/github/" + rule.ID
	case domain.TriggerSourceSentry:
		return "/api/v1/webhooks/sentry/" + rule.ID
	case domain.TriggerSourceLinear:
		return "/api/v1/webhooks/linear/" + rule.ID
	case domain.TriggerSourceJira:
		return "/api/v1/webhooks/jira/" + rule.ID
	case domain.TriggerSourceCustom:
		return "/api/v1/webhooks/custom/" + rule.ID
	default:
		return ""
	}
}

func firstHeader(r *http.Request, names ...string) string {
	for _, name := range names {
		if v := strings.TrimSpace(r.Header.Get(name)); v != "" {
			return v
		}
	}
	return ""
}

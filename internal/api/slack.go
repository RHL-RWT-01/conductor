package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/store"
)

// handleSlackInteractive handles Slack Block Kit interactive button callbacks
// (`conductor_approve_plan` and `conductor_reject_plan`) sent to POST /api/v1/webhooks/slack/actions.
func (s *Server) handleSlackInteractive(w http.ResponseWriter, r *http.Request) {
	signingSecret := strings.TrimSpace(os.Getenv("SLACK_SIGNING_SECRET"))
	if signingSecret == "" {
		writeError(w, http.StatusServiceUnavailable, "SLACK_SIGNING_SECRET is not configured")
		return
	}

	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read Slack request body")
		return
	}

	if !verifySlackSignature(
		signingSecret,
		r.Header.Get("X-Slack-Request-Timestamp"),
		r.Header.Get("X-Slack-Signature"),
		rawBody,
		time.Now(),
	) {
		writeError(w, http.StatusUnauthorized, "invalid Slack signature")
		return
	}

	values, err := url.ParseQuery(string(rawBody))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid Slack form payload")
		return
	}
	payloadRaw := values.Get("payload")
	if payloadRaw == "" {
		writeError(w, http.StatusBadRequest, "missing Slack payload field")
		return
	}

	var interaction struct {
		User struct {
			Username string `json:"username"`
			Name     string `json:"name"`
		} `json:"user"`
		Actions []struct {
			ActionID string `json:"action_id"`
			Value    string `json:"value"`
		} `json:"actions"`
	}
	if err := json.Unmarshal([]byte(payloadRaw), &interaction); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid Slack interaction JSON: %v", err))
		return
	}
	if len(interaction.Actions) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"text": "No action provided."})
		return
	}

	act := interaction.Actions[0]
	taskID := strings.TrimSpace(act.Value)
	var decisionAction string
	switch act.ActionID {
	case "conductor_approve_plan":
		decisionAction = "approve"
	case "conductor_reject_plan":
		decisionAction = "reject"
	default:
		writeJSON(w, http.StatusOK, map[string]any{"text": "Ignored unsupported action."})
		return
	}

	reviewer := strings.TrimSpace(interaction.User.Username)
	if reviewer == "" {
		reviewer = strings.TrimSpace(interaction.User.Name)
	}
	if reviewer == "" {
		reviewer = "slack-operator"
	}

	task, err := s.store.GetTask(r.Context(), taskID)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{
			"replace_original": false,
			"text":             fmt.Sprintf("Task `%s` not found.", taskID),
		})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load task")
		return
	}
	if task.Status != domain.TaskAwaitingPlanApproval || task.WorkflowRunID == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"replace_original": false,
			"text":             fmt.Sprintf("Task `%s` is currently `%s` (no longer awaiting plan approval).", task.ID, task.Status),
		})
		return
	}

	signalName := s.activePlanSignalName(r.Context(), task.WorkflowRunID)
	decision := domain.PlanDecision{
		Approved: decisionAction == "approve",
		Action:   decisionAction,
		Reviewer: "slack:@" + reviewer,
		Comment:  fmt.Sprintf("%sd via Slack interactive button", decisionAction),
	}
	payload, _ := json.Marshal(decision)
	if err := s.store.SendWorkflowSignal(r.Context(), task.WorkflowRunID, signalName, payload); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to deliver Slack decision signal")
		return
	}

	verb := "Rejected"
	if decisionAction == "approve" {
		verb = "Approved"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"replace_original": true,
		"text":             fmt.Sprintf("%s plan for `%s` by @%s.", verb, task.ID, reviewer),
	})
}

func verifySlackSignature(secret, timestampStr, signature string, body []byte, now time.Time) bool {
	if secret == "" || timestampStr == "" || !strings.HasPrefix(signature, "v0=") {
		return false
	}
	ts, err := strconv.ParseInt(strings.TrimSpace(timestampStr), 10, 64)
	if err != nil {
		return false
	}
	diff := now.Unix() - ts
	if diff < 0 {
		diff = -diff
	}
	if diff > 300 {
		return false
	}

	baseString := "v0:" + strings.TrimSpace(timestampStr) + ":" + string(body)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(baseString))
	expected := "v0=" + hex.EncodeToString(mac.Sum(nil))
	return subtle.ConstantTimeCompare([]byte(expected), []byte(strings.TrimSpace(signature))) == 1
}

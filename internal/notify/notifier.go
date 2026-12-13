package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type EventKind string

const (
	EventPlanAwaitingApproval EventKind = "plan_awaiting_approval"
	EventPRCreated            EventKind = "pr_created"
	EventNeedsHuman           EventKind = "needs_human"
	EventBudgetExceeded       EventKind = "budget_exceeded"
)

type Event struct {
	Kind         EventKind      `json:"kind"`
	Title        string         `json:"title"`
	Message      string         `json:"message"`
	Repository   string         `json:"repository,omitempty"`
	TaskID       string         `json:"task_id,omitempty"`
	URL          string         `json:"url,omitempty"`
	Metadata     map[string]any `json:"metadata,omitempty"`
	OccurredAt   time.Time      `json:"occurred_at"`
}

// Notifier delivers out-of-band factory alerts (Slack, Discord, or generic JSON webhook).
type Notifier interface {
	Notify(ctx context.Context, ev Event) error
}

type NoopNotifier struct{}

func (NoopNotifier) Notify(_ context.Context, _ Event) error { return nil }

// WebhookNotifier sends formatted notifications to Slack, Discord, or generic JSON webhooks.
type WebhookNotifier struct {
	webhookURL string
	httpClient *http.Client
}

func NewWebhookNotifier(webhookURL string) *WebhookNotifier {
	return &WebhookNotifier{
		webhookURL: strings.TrimSpace(webhookURL),
		httpClient: &http.Client{Timeout: 10 * time.Second},
	}
}

func (n *WebhookNotifier) Notify(ctx context.Context, ev Event) error {
	if n.webhookURL == "" {
		return nil
	}
	if ev.OccurredAt.IsZero() {
		ev.OccurredAt = time.Now().UTC()
	}

	line := fmt.Sprintf("[%s] %s — %s", ev.Kind, ev.Title, ev.Message)
	if ev.URL != "" {
		line += "\n" + ev.URL
	}

	var payload any
	lower := strings.ToLower(n.webhookURL)
	switch {
	case strings.Contains(lower, "discord.com/api/webhooks"):
		payload = map[string]any{"content": line}
	case strings.Contains(lower, "hooks.slack.com"):
		payload = buildSlackPayload(ev, line)
	default:
		payload = map[string]any{
			"text":  line,
			"event": ev,
		}
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshaling notification payload: %w", err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, n.webhookURL, bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := n.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("notification webhook returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func buildSlackPayload(ev Event, fallbackLine string) map[string]any {
	if ev.Kind != EventPlanAwaitingApproval || strings.TrimSpace(ev.TaskID) == "" {
		return map[string]any{"text": fallbackLine}
	}

	blocks := []map[string]any{
		{
			"type": "section",
			"text": map[string]any{
				"type": "mrkdwn",
				"text": fmt.Sprintf("*%s*\n%s\n`task: %s` · `%s`", ev.Title, ev.Message, ev.TaskID, ev.Repository),
			},
		},
		{
			"type": "actions",
			"elements": []map[string]any{
				{
					"type":      "button",
					"action_id": "conductor_approve_plan",
					"style":     "primary",
					"text":      map[string]any{"type": "plain_text", "text": "Approve Plan"},
					"value":     ev.TaskID,
				},
				{
					"type":      "button",
					"action_id": "conductor_reject_plan",
					"style":     "danger",
					"text":      map[string]any{"type": "plain_text", "text": "Reject Plan"},
					"value":     ev.TaskID,
				},
			},
		},
	}

	return map[string]any{
		"text":   fallbackLine,
		"blocks": blocks,
	}
}

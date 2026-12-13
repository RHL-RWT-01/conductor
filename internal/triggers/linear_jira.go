package triggers

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

// ParseLinearEvent parses Linear webhook payloads (type="Issue", action="create"|"update").
// When filter.Labels is non-empty, only issues carrying at least one matching label trigger a task.
func ParseLinearEvent(body []byte, filter domain.TriggerFilter) (ParsedEvent, error) {
	var p struct {
		Action string `json:"action"`
		Type   string `json:"type"`
		URL    string `json:"url"`
		Data   struct {
			ID          string `json:"id"`
			Identifier  string `json:"identifier"`
			Title       string `json:"title"`
			Description string `json:"description"`
			URL         string `json:"url"`
			Labels      []struct {
				Name string `json:"name"`
			} `json:"labels"`
			State struct {
				Name string `json:"name"`
			} `json:"state"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return ParsedEvent{}, fmt.Errorf("invalid Linear webhook payload: %w", err)
	}

	evType := strings.ToLower(strings.TrimSpace(p.Type)) + "." + strings.ToLower(strings.TrimSpace(p.Action))
	if !strings.EqualFold(p.Type, "Issue") {
		return ParsedEvent{Action: ActionIgnore, EventType: evType, IgnoreReason: "non-issue Linear event"}, nil
	}
	action := strings.ToLower(strings.TrimSpace(p.Action))
	if action != "create" && action != "update" {
		return ParsedEvent{Action: ActionIgnore, EventType: evType, IgnoreReason: "ignored Linear action " + action}, nil
	}

	if len(filter.Labels) > 0 {
		matched := false
		for _, lbl := range p.Data.Labels {
			if matchesAnyIgnoreCase(lbl.Name, filter.Labels) {
				matched = true
				break
			}
		}
		if !matched {
			return ParsedEvent{Action: ActionIgnore, EventType: evType, IgnoreReason: "Linear issue does not carry required label"}, nil
		}
	}

	key := strings.TrimSpace(p.Data.Identifier)
	if key == "" {
		key = strings.TrimSpace(p.Data.ID)
	}
	if key == "" || strings.TrimSpace(p.Data.Title) == "" {
		return ParsedEvent{Action: ActionIgnore, EventType: evType, IgnoreReason: "missing Linear issue identifier or title"}, nil
	}

	issueURL := strings.TrimSpace(p.Data.URL)
	if issueURL == "" {
		issueURL = strings.TrimSpace(p.URL)
	}
	var desc strings.Builder
	fmt.Fprintf(&desc, "Triggered by Linear issue %s", key)
	if p.Data.State.Name != "" {
		fmt.Fprintf(&desc, " (state: %s)", p.Data.State.Name)
	}
	if issueURL != "" {
		fmt.Fprintf(&desc, "\nURL: %s", issueURL)
	}
	if strings.TrimSpace(p.Data.Description) != "" {
		fmt.Fprintf(&desc, "\n\n%s", strings.TrimSpace(p.Data.Description))
	}

	return ParsedEvent{
		Action:      ActionCreateTask,
		EventType:   "linear." + evType,
		DedupeKey:   "linear:" + strings.ToLower(key),
		Title:       fmt.Sprintf("[%s] %s", key, strings.TrimSpace(p.Data.Title)),
		Description: desc.String(),
	}, nil
}

// ParseJiraEvent parses Jira Cloud / Server webhook payloads (`jira:issue_created`, `jira:issue_updated`).
// When filter.Labels is non-empty, only issues carrying at least one matching label trigger a task.
func ParseJiraEvent(body []byte, filter domain.TriggerFilter) (ParsedEvent, error) {
	var p struct {
		WebhookEvent string `json:"webhookEvent"`
		Issue        struct {
			ID     string `json:"id"`
			Key    string `json:"key"`
			Self   string `json:"self"`
			Fields struct {
				Summary     string   `json:"summary"`
				Description any      `json:"description"`
				Labels      []string `json:"labels"`
				Priority    struct {
					Name string `json:"name"`
				} `json:"priority"`
				Status struct {
					Name string `json:"name"`
				} `json:"status"`
			} `json:"fields"`
		} `json:"issue"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return ParsedEvent{}, fmt.Errorf("invalid Jira webhook payload: %w", err)
	}

	evType := strings.TrimSpace(p.WebhookEvent)
	if evType != "jira:issue_created" && evType != "jira:issue_updated" {
		return ParsedEvent{Action: ActionIgnore, EventType: evType, IgnoreReason: "ignored Jira event " + evType}, nil
	}

	if len(filter.Labels) > 0 {
		matched := false
		for _, lbl := range p.Issue.Fields.Labels {
			if matchesAnyIgnoreCase(lbl, filter.Labels) {
				matched = true
				break
			}
		}
		if !matched {
			return ParsedEvent{Action: ActionIgnore, EventType: evType, IgnoreReason: "Jira issue does not carry required label"}, nil
		}
	}

	key := strings.TrimSpace(p.Issue.Key)
	if key == "" {
		key = strings.TrimSpace(p.Issue.ID)
	}
	summary := strings.TrimSpace(p.Issue.Fields.Summary)
	if key == "" || summary == "" {
		return ParsedEvent{Action: ActionIgnore, EventType: evType, IgnoreReason: "missing Jira issue key or summary"}, nil
	}

	var desc strings.Builder
	fmt.Fprintf(&desc, "Triggered by Jira issue %s", key)
	if p.Issue.Fields.Status.Name != "" {
		fmt.Fprintf(&desc, " (status: %s", p.Issue.Fields.Status.Name)
		if p.Issue.Fields.Priority.Name != "" {
			fmt.Fprintf(&desc, ", priority: %s", p.Issue.Fields.Priority.Name)
		}
		desc.WriteString(")")
	}
	if p.Issue.Self != "" {
		fmt.Fprintf(&desc, "\nAPI URL: %s", p.Issue.Self)
	}
	if rawDesc := stringifyJiraDescription(p.Issue.Fields.Description); rawDesc != "" {
		fmt.Fprintf(&desc, "\n\n%s", rawDesc)
	}

	return ParsedEvent{
		Action:      ActionCreateTask,
		EventType:   evType,
		DedupeKey:   "jira:" + strings.ToLower(key),
		Title:       fmt.Sprintf("[%s] %s", key, summary),
		Description: desc.String(),
	}, nil
}

// stringifyJiraDescription handles both Jira v2 plain-string descriptions and
// Jira Cloud v3 Atlassian Document Format (ADF) JSON objects.
func stringifyJiraDescription(v any) string {
	switch d := v.(type) {
	case string:
		return strings.TrimSpace(d)
	case map[string]any:
		var parts []string
		collectADFText(d, &parts)
		return strings.TrimSpace(strings.Join(parts, "\n"))
	default:
		return ""
	}
}

func collectADFText(node map[string]any, out *[]string) {
	if txt, ok := node["text"].(string); ok && strings.TrimSpace(txt) != "" {
		*out = append(*out, txt)
	}
	if content, ok := node["content"].([]any); ok {
		for _, child := range content {
			if m, ok := child.(map[string]any); ok {
				collectADFText(m, out)
			}
		}
	}
}

func matchesAnyIgnoreCase(val string, candidates []string) bool {
	trimmed := strings.TrimSpace(val)
	for _, c := range candidates {
		if strings.EqualFold(trimmed, strings.TrimSpace(c)) {
			return true
		}
	}
	return false
}

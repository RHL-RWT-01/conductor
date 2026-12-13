package triggers

import (
	"strings"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

func TestParseLinearEvent(t *testing.T) {
	payload := `{
		"action": "create",
		"type": "Issue",
		"url": "https://linear.app/acme/issue/ENG-42",
		"data": {
			"id": "lin_123",
			"identifier": "ENG-42",
			"title": "Fix webhook retry backoff",
			"description": "Add jitter to retry timer.",
			"labels": [{"name": "conductor"}],
			"state": {"name": "Todo"}
		}
	}`

	ev, err := ParseLinearEvent([]byte(payload), domain.TriggerFilter{Labels: []string{"conductor"}})
	if err != nil {
		t.Fatalf("ParseLinearEvent: %v", err)
	}
	if ev.Action != ActionCreateTask {
		t.Fatalf("action = %q, want create_task (ignore=%q)", ev.Action, ev.IgnoreReason)
	}
	if ev.DedupeKey != "linear:eng-42" {
		t.Fatalf("dedupe_key = %q", ev.DedupeKey)
	}
	if !strings.Contains(ev.Title, "[ENG-42]") || !strings.Contains(ev.Description, "https://linear.app/acme/issue/ENG-42") {
		t.Fatalf("unexpected title/desc: %q / %q", ev.Title, ev.Description)
	}

	// Non-matching label is ignored cleanly
	ignored, err := ParseLinearEvent([]byte(payload), domain.TriggerFilter{Labels: []string{"other-label"}})
	if err != nil {
		t.Fatalf("ParseLinearEvent non-matching: %v", err)
	}
	if ignored.Action != ActionIgnore {
		t.Fatalf("expected ActionIgnore for non-matching label, got %q", ignored.Action)
	}
}

func TestParseJiraEvent(t *testing.T) {
	payload := `{
		"webhookEvent": "jira:issue_created",
		"issue": {
			"id": "10001",
			"key": "PAY-108",
			"self": "https://acme.atlassian.net/rest/api/3/issue/10001",
			"fields": {
				"summary": "Handle 429 rate limits in Stripe client",
				"labels": ["conductor", "backend"],
				"priority": {"name": "High"},
				"status": {"name": "To Do"},
				"description": {
					"type": "doc",
					"content": [
						{"type": "paragraph", "content": [{"type": "text", "text": "Honor Retry-After header."}]}
					]
				}
			}
		}
	}`

	ev, err := ParseJiraEvent([]byte(payload), domain.TriggerFilter{Labels: []string{"conductor"}})
	if err != nil {
		t.Fatalf("ParseJiraEvent: %v", err)
	}
	if ev.Action != ActionCreateTask {
		t.Fatalf("action = %q, want create_task (ignore=%q)", ev.Action, ev.IgnoreReason)
	}
	if ev.DedupeKey != "jira:pay-108" {
		t.Fatalf("dedupe_key = %q", ev.DedupeKey)
	}
	if !strings.Contains(ev.Description, "Honor Retry-After header.") {
		t.Fatalf("expected ADF description extraction, got %q", ev.Description)
	}
}

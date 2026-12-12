package triggers

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

type ActionKind string

const (
	ActionIgnore      ActionKind = "ignore"
	ActionCreateTask  ActionKind = "create_task"
	ActionApprovePlan ActionKind = "approve_plan"
	ActionRejectPlan  ActionKind = "reject_plan"
)

// ParsedEvent is the canonical normalized event produced by any external webhook parser.
type ParsedEvent struct {
	Action         ActionKind
	EventType      string
	RepoFullName   string
	IssueNumber    int
	PRNumber       int
	HeadBranch     string
	TaskID         string // populated for /factory approve|reject commands
	Reviewer       string
	Comment        string
	Title          string
	Description    string
	DedupeKey      string
	RecursionDepth int
	IgnoreReason   string
}

// ParseGitHubEvent normalizes GitHub issues, issue_comment, and workflow_run webhooks.
func ParseGitHubEvent(eventName string, body []byte, filter domain.TriggerFilter) (ParsedEvent, error) {
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return ParsedEvent{}, fmt.Errorf("invalid GitHub webhook JSON: %w", err)
	}

	repoFullName := extractStringPath(raw, "repository.full_name")
	action := extractStringPath(raw, "action")

	switch eventName {
	case "issues":
		if action != "labeled" && action != "opened" {
			return ParsedEvent{Action: ActionIgnore, EventType: "issues." + action, RepoFullName: repoFullName, IgnoreReason: "unhandled issue action"}, nil
		}
		if len(filter.Events) > 0 && !slices.Contains(filter.Events, "issues."+action) && !slices.Contains(filter.Events, "issues") {
			return ParsedEvent{Action: ActionIgnore, EventType: "issues." + action, RepoFullName: repoFullName, IgnoreReason: "event filtered out"}, nil
		}

		labels := extractGitHubIssueLabels(raw)
		if action == "labeled" {
			if added := extractStringPath(raw, "label.name"); added != "" && !slices.Contains(labels, added) {
				labels = append(labels, added)
			}
		}
		if len(filter.Labels) > 0 && !intersects(labels, filter.Labels) {
			return ParsedEvent{Action: ActionIgnore, EventType: "issues." + action, RepoFullName: repoFullName, IgnoreReason: "label did not match filter"}, nil
		}

		issueNum := extractIntPath(raw, "issue.number")
		title := extractStringPath(raw, "issue.title")
		issueBody := extractStringPath(raw, "issue.body")

		return ParsedEvent{
			Action:       ActionCreateTask,
			EventType:    "issues." + action,
			RepoFullName: repoFullName,
			IssueNumber:  issueNum,
			Title:        title,
			Description:  issueBody,
			DedupeKey:    fmt.Sprintf("gh:issue:%d", issueNum),
		}, nil

	case "issue_comment":
		if action != "created" {
			return ParsedEvent{Action: ActionIgnore, EventType: "issue_comment." + action, RepoFullName: repoFullName, IgnoreReason: "only created comments are processed"}, nil
		}
		prefix := filter.CommandPrefix
		if prefix == "" {
			prefix = "/factory"
		}
		commentBody := strings.TrimSpace(extractStringPath(raw, "comment.body"))
		if !strings.HasPrefix(commentBody, prefix) {
			return ParsedEvent{Action: ActionIgnore, EventType: "issue_comment", RepoFullName: repoFullName, IgnoreReason: "comment does not start with command prefix"}, nil
		}

		sender := extractStringPath(raw, "sender.login")
		fields := strings.Fields(strings.TrimSpace(strings.TrimPrefix(commentBody, prefix)))
		if len(fields) == 0 {
			return ParsedEvent{Action: ActionIgnore, EventType: "issue_comment", RepoFullName: repoFullName, IgnoreReason: "empty factory command"}, nil
		}

		cmd := strings.ToLower(fields[0])
		switch cmd {
		case "approve", "reject":
			if len(fields) < 2 {
				return ParsedEvent{Action: ActionIgnore, EventType: "issue_comment." + cmd, RepoFullName: repoFullName, IgnoreReason: "missing task_id"}, nil
			}
			act := ActionRejectPlan
			if cmd == "approve" {
				act = ActionApprovePlan
			}
			return ParsedEvent{
				Action:       act,
				EventType:    "issue_comment." + cmd,
				RepoFullName: repoFullName,
				TaskID:       fields[1],
				Reviewer:     sender,
				Comment:      strings.Join(fields[2:], " "),
				DedupeKey:    fmt.Sprintf("gh:comment:%s", extractStringPath(raw, "comment.id")),
			}, nil

		case "fix", "plan", "run":
			issueNum := extractIntPath(raw, "issue.number")
			title := extractStringPath(raw, "issue.title")
			extra := strings.Join(fields[1:], " ")
			desc := extractStringPath(raw, "issue.body")
			if extra != "" {
				desc = strings.TrimSpace(desc + "\n\nComment directive by @" + sender + ":\n" + extra)
			}
			return ParsedEvent{
				Action:       ActionCreateTask,
				EventType:    "issue_comment." + cmd,
				RepoFullName: repoFullName,
				IssueNumber:  issueNum,
				Title:        title,
				Description:  desc,
				DedupeKey:    fmt.Sprintf("gh:comment-cmd:%d:%s", issueNum, extractStringPath(raw, "comment.id")),
			}, nil
		default:
			return ParsedEvent{Action: ActionIgnore, EventType: "issue_comment", RepoFullName: repoFullName, IgnoreReason: "unknown command: " + cmd}, nil
		}

	case "workflow_run":
		conclusion := extractStringPath(raw, "workflow_run.conclusion")
		if action != "completed" || conclusion != "failure" {
			return ParsedEvent{Action: ActionIgnore, EventType: "workflow_run." + conclusion, RepoFullName: repoFullName, IgnoreReason: "only failed completed workflow runs trigger fixes"}, nil
		}
		branch := extractStringPath(raw, "workflow_run.head_branch")
		if len(filter.Branches) > 0 && !slices.Contains(filter.Branches, branch) {
			return ParsedEvent{Action: ActionIgnore, EventType: "workflow_run.failed", RepoFullName: repoFullName, IgnoreReason: "branch filtered out: " + branch}, nil
		}
		// Never recurse infinitely on factory's own branches beyond depth guard.
		depth := 0
		if strings.HasPrefix(branch, "factory/") {
			depth = 1
		}
		wfName := extractStringPath(raw, "workflow_run.name")
		headSHA := extractStringPath(raw, "workflow_run.head_sha")
		runURL := extractStringPath(raw, "workflow_run.html_url")
		return ParsedEvent{
			Action:         ActionCreateTask,
			EventType:      "workflow_run.failed",
			RepoFullName:   repoFullName,
			Title:          fmt.Sprintf("Fix failing CI workflow %q on %s", wfName, branch),
			Description:    fmt.Sprintf("GitHub Actions workflow %q failed on branch `%s` at commit `%s`.\nRun URL: %s", wfName, branch, headSHA, runURL),
			DedupeKey:      fmt.Sprintf("gh:ci:%s:%s", wfName, headSHA),
			RecursionDepth: depth,
		}, nil

	case "pull_request_review":
		if action != "submitted" {
			return ParsedEvent{Action: ActionIgnore, EventType: "pull_request_review." + action, RepoFullName: repoFullName, IgnoreReason: "only submitted PR reviews are handled"}, nil
		}
		if isBotSender(raw) {
			return ParsedEvent{Action: ActionIgnore, EventType: "pull_request_review.submitted", RepoFullName: repoFullName, IgnoreReason: "ignoring bot review to prevent recursion loops"}, nil
		}
		state := strings.ToLower(extractStringPath(raw, "review.state"))
		reviewBody := strings.TrimSpace(extractStringPath(raw, "review.body"))
		if state != "changes_requested" && (state != "commented" || reviewBody == "") {
			return ParsedEvent{Action: ActionIgnore, EventType: "pull_request_review." + state, RepoFullName: repoFullName, IgnoreReason: "review does not request changes"}, nil
		}
		prNum := extractIntPath(raw, "pull_request.number")
		headBranch := extractStringPath(raw, "pull_request.head.ref")
		prTitle := extractStringPath(raw, "pull_request.title")
		sender := extractStringPath(raw, "sender.login")
		reviewID := extractStringPath(raw, "review.id")
		if prNum <= 0 || headBranch == "" {
			return ParsedEvent{Action: ActionIgnore, EventType: "pull_request_review", RepoFullName: repoFullName, IgnoreReason: "missing pull_request number or head branch"}, nil
		}
		return ParsedEvent{
			Action:         ActionCreateTask,
			EventType:      "pull_request_review." + state,
			RepoFullName:   repoFullName,
			PRNumber:       prNum,
			HeadBranch:     headBranch,
			Reviewer:       sender,
			Title:          fmt.Sprintf("Address PR #%d review feedback: %s", prNum, prTitle),
			Description:    fmt.Sprintf("Reviewer @%s submitted a `%s` review on PR #%d (`%s`):\n\n%s\n\nUpdate the existing PR branch to address all requested changes and pass offline verification.", sender, state, prNum, headBranch, reviewBody),
			DedupeKey:      fmt.Sprintf("gh:pr-review:%d:%s", prNum, reviewID),
			RecursionDepth: 1,
		}, nil

	case "pull_request_review_comment":
		if action != "created" {
			return ParsedEvent{Action: ActionIgnore, EventType: "pull_request_review_comment." + action, RepoFullName: repoFullName, IgnoreReason: "only created inline review comments are handled"}, nil
		}
		if isBotSender(raw) {
			return ParsedEvent{Action: ActionIgnore, EventType: "pull_request_review_comment", RepoFullName: repoFullName, IgnoreReason: "ignoring bot review comment"}, nil
		}
		prNum := extractIntPath(raw, "pull_request.number")
		headBranch := extractStringPath(raw, "pull_request.head.ref")
		prTitle := extractStringPath(raw, "pull_request.title")
		sender := extractStringPath(raw, "sender.login")
		commentID := extractStringPath(raw, "comment.id")
		commentBody := strings.TrimSpace(extractStringPath(raw, "comment.body"))
		filePath := extractStringPath(raw, "comment.path")
		diffHunk := extractStringPath(raw, "comment.diff_hunk")
		if prNum <= 0 || headBranch == "" || commentBody == "" {
			return ParsedEvent{Action: ActionIgnore, EventType: "pull_request_review_comment", RepoFullName: repoFullName, IgnoreReason: "missing PR metadata or comment body"}, nil
		}
		var desc strings.Builder
		fmt.Fprintf(&desc, "Reviewer @%s left an inline review comment on PR #%d (`%s`)", sender, prNum, headBranch)
		if filePath != "" {
			fmt.Fprintf(&desc, " in `%s`", filePath)
		}
		fmt.Fprintf(&desc, ":\n\n%s\n", commentBody)
		if diffHunk != "" {
			fmt.Fprintf(&desc, "\nDiff context:\n```diff\n%s\n```\n", diffHunk)
		}
		desc.WriteString("\nApply the requested change on the existing PR branch and pass all verification checks.")

		return ParsedEvent{
			Action:         ActionCreateTask,
			EventType:      "pull_request_review_comment.created",
			RepoFullName:   repoFullName,
			PRNumber:       prNum,
			HeadBranch:     headBranch,
			Reviewer:       sender,
			Title:          fmt.Sprintf("Address PR #%d comment on %s (%s)", prNum, firstNonEmpty(filePath, "diff"), prTitle),
			Description:    desc.String(),
			DedupeKey:      fmt.Sprintf("gh:pr-comment:%d:%s", prNum, commentID),
			RecursionDepth: 1,
		}, nil

	default:
		return ParsedEvent{Action: ActionIgnore, EventType: eventName, RepoFullName: repoFullName, IgnoreReason: "unsupported GitHub event"}, nil
	}
}

func isBotSender(raw map[string]any) bool {
	senderType := strings.ToLower(extractStringPath(raw, "sender.type"))
	login := strings.ToLower(extractStringPath(raw, "sender.login"))
	return senderType == "bot" || strings.HasSuffix(login, "[bot]") || strings.Contains(login, "conductor")
}

// ParseSentryEvent normalizes Sentry issue alert webhooks into a canonical ParsedEvent.
func ParseSentryEvent(body []byte) (ParsedEvent, error) {
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return ParsedEvent{}, fmt.Errorf("invalid Sentry webhook JSON: %w", err)
	}

	issueID := firstNonEmpty(
		extractStringPath(raw, "data.issue.id"),
		extractStringPath(raw, "data.event.issue_id"),
		extractStringPath(raw, "id"),
	)
	title := firstNonEmpty(
		extractStringPath(raw, "data.issue.title"),
		extractStringPath(raw, "data.event.title"),
		extractStringPath(raw, "message"),
	)
	if title == "" {
		return ParsedEvent{Action: ActionIgnore, EventType: "sentry.issue", IgnoreReason: "missing Sentry issue title"}, nil
	}

	culprit := firstNonEmpty(
		extractStringPath(raw, "data.issue.culprit"),
		extractStringPath(raw, "data.event.culprit"),
	)
	permalink := firstNonEmpty(
		extractStringPath(raw, "data.issue.permalink"),
		extractStringPath(raw, "url"),
	)
	level := firstNonEmpty(
		extractStringPath(raw, "data.issue.level"),
		extractStringPath(raw, "level"),
		"error",
	)

	var desc strings.Builder
	fmt.Fprintf(&desc, "Sentry %s alert detected.\n", level)
	if culprit != "" {
		fmt.Fprintf(&desc, "Culprit: `%s`\n", culprit)
	}
	if permalink != "" {
		fmt.Fprintf(&desc, "Permalink: %s\n", permalink)
	}
	desc.WriteString("\nDiagnose the root cause, fix the defect, and add a regression test.")

	dedupe := "sentry:" + issueID
	if issueID == "" {
		dedupe = "sentry:" + strings.ToLower(strings.TrimSpace(title))
	}

	return ParsedEvent{
		Action:      ActionCreateTask,
		EventType:   "sentry.issue",
		Title:       fmt.Sprintf("[Sentry] %s", title),
		Description: desc.String(),
		DedupeKey:   dedupe,
	}, nil
}

// ParseCustomEvent extracts task fields from any external JSON webhook using dot-paths.
func ParseCustomEvent(body []byte, filter domain.TriggerFilter) (ParsedEvent, error) {
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return ParsedEvent{}, fmt.Errorf("invalid custom webhook JSON: %w", err)
	}

	titlePath := firstNonEmpty(filter.TitlePath, "title")
	descPath := firstNonEmpty(filter.DescriptionPath, "description")
	dedupePath := firstNonEmpty(filter.DedupeKeyPath, "dedupe_key")
	depthPath := firstNonEmpty(filter.RecursionDepthPath, "recursion_depth")

	title := extractStringPath(raw, titlePath)
	if title == "" {
		title = firstNonEmpty(extractStringPath(raw, "summary"), extractStringPath(raw, "alert.name"))
	}
	if title == "" {
		return ParsedEvent{Action: ActionIgnore, EventType: "custom.webhook", IgnoreReason: "missing title field"}, nil
	}

	desc := extractStringPath(raw, descPath)
	if desc == "" {
		desc = firstNonEmpty(extractStringPath(raw, "message"), extractStringPath(raw, "body"))
	}

	dedupe := extractStringPath(raw, dedupePath)
	if dedupe == "" {
		dedupe = firstNonEmpty(
			extractStringPath(raw, "fingerprint"),
			extractStringPath(raw, "id"),
			strings.ToLower(strings.TrimSpace(title)),
		)
	}

	return ParsedEvent{
		Action:         ActionCreateTask,
		EventType:      "custom.webhook",
		Title:          title,
		Description:    desc,
		DedupeKey:      "custom:" + dedupe,
		RecursionDepth: extractIntPath(raw, depthPath),
	}, nil
}

func extractGitHubIssueLabels(raw map[string]any) []string {
	issueObj, ok := raw["issue"].(map[string]any)
	if !ok {
		return nil
	}
	rawLabels, ok := issueObj["labels"].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(rawLabels))
	for _, item := range rawLabels {
		if m, ok := item.(map[string]any); ok {
			if name, ok := m["name"].(string); ok && name != "" {
				out = append(out, name)
			}
		}
	}
	return out
}

func extractStringPath(root map[string]any, dotPath string) string {
	val, ok := lookupPath(root, dotPath)
	if !ok || val == nil {
		return ""
	}
	switch v := val.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	default:
		return ""
	}
}

func extractIntPath(root map[string]any, dotPath string) int {
	val, ok := lookupPath(root, dotPath)
	if !ok || val == nil {
		return 0
	}
	switch v := val.(type) {
	case float64:
		return int(v)
	case int:
		return v
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(v))
		return n
	default:
		return 0
	}
}

func lookupPath(root map[string]any, dotPath string) (any, bool) {
	parts := strings.Split(strings.TrimSpace(dotPath), ".")
	var cur any = root
	for _, p := range parts {
		if p == "" {
			continue
		}
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[p]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

func intersects(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(y)) {
				return true
			}
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

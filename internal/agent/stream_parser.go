package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

// harnessStreamSummary captures structured metadata extracted from real-time
// NDJSON/JSONL streams emitted by Claude Code, OpenAI Codex, or Google Gemini CLI.
type harnessStreamSummary struct {
	SessionID        string
	FinalText        string
	IsError          bool
	InputTokens      int64
	OutputTokens     int64
	EstimatedCostUSD float64
}

// formatClaudeStreamLine parses one line from `claude --output-format stream-json --verbose`
// (or single-object `--output-format json`), updating summary and returning a clean,
// human-readable live log line (or "" if the frame is internal noise).
func formatClaudeStreamLine(line string, summary *harnessStreamSummary) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return ""
	}
	if !strings.HasPrefix(trimmed, "{") {
		return trimmed
	}

	var raw map[string]any
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return trimmed
	}

	if sid := strField(raw, "session_id"); sid != "" && summary != nil {
		summary.SessionID = sid
	}

	evType := strField(raw, "type")
	switch evType {
	case "system":
		sub := strField(raw, "subtype")
		model := strField(raw, "model")
		if sub == "init" {
			return fmt.Sprintf("session initialized (model=%s, session=%s)", nonEmptyOr(model, "default"), shortID(strField(raw, "session_id")))
		}
		return ""

	case "assistant":
		msg, _ := raw["message"].(map[string]any)
		content, _ := msg["content"].([]any)
		var parts []string
		for _, item := range content {
			block, ok := item.(map[string]any)
			if !ok {
				continue
			}
			switch strField(block, "type") {
			case "tool_use":
				name := strField(block, "name")
				target := summarizeToolInput(block["input"])
				if target != "" {
					parts = append(parts, fmt.Sprintf("[tool] %s %s", name, target))
				} else {
					parts = append(parts, fmt.Sprintf("[tool] %s", name))
				}
			case "text":
				txt := strings.TrimSpace(strField(block, "text"))
				if txt != "" {
					if summary != nil {
						summary.FinalText = txt
					}
					parts = append(parts, firstLineTrimmed(txt, 220))
				}
			}
		}
		return strings.Join(parts, " | ")

	case "result":
		if summary != nil {
			if r := strField(raw, "result"); r != "" {
				summary.FinalText = r
			}
			if isErr, ok := raw["is_error"].(bool); ok && isErr {
				summary.IsError = true
			}
			if cost, ok := raw["total_cost_usd"].(float64); ok && cost > 0 {
				summary.EstimatedCostUSD = cost
			}
			if usage, ok := raw["usage"].(map[string]any); ok {
				summary.InputTokens += int64Field(usage, "input_tokens")
				summary.InputTokens += int64Field(usage, "cache_read_input_tokens")
				summary.OutputTokens += int64Field(usage, "output_tokens")
			}
		}
		sub := strField(raw, "subtype")
		return fmt.Sprintf("completed (%s)", nonEmptyOr(sub, "done"))

	default:
		// Backward compatibility: single-object `--output-format json` payload without "type"
		if _, hasResult := raw["result"]; hasResult && summary != nil {
			if r := strField(raw, "result"); r != "" {
				summary.FinalText = r
			}
			if isErr, ok := raw["is_error"].(bool); ok && isErr {
				summary.IsError = true
			}
			if cost, ok := raw["total_cost_usd"].(float64); ok && cost > 0 {
				summary.EstimatedCostUSD = cost
			}
			if usage, ok := raw["usage"].(map[string]any); ok {
				summary.InputTokens = int64Field(usage, "input_tokens")
				summary.OutputTokens = int64Field(usage, "output_tokens")
			}
			return "completed"
		}
		return ""
	}
}

// formatCodexStreamLine parses one JSONL line from `codex exec --json`.
func formatCodexStreamLine(line string, summary *harnessStreamSummary) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return ""
	}
	if !strings.HasPrefix(trimmed, "{") {
		return trimmed
	}

	var raw map[string]any
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return trimmed
	}

	if tid := firstNonEmptyStr(strField(raw, "thread_id"), strField(raw, "session_id")); tid != "" && summary != nil {
		summary.SessionID = tid
	}

	evType := strField(raw, "type")
	switch evType {
	case "thread.started":
		return fmt.Sprintf("codex thread started (%s)", shortID(strField(raw, "thread_id")))

	case "item.completed", "item.started":
		item, _ := raw["item"].(map[string]any)
		if item == nil {
			return ""
		}
		itemType := strField(item, "type")
		switch itemType {
		case "agent_message", "message":
			txt := strings.TrimSpace(strField(item, "text"))
			if txt != "" {
				if summary != nil {
					summary.FinalText = txt
				}
				return firstLineTrimmed(txt, 220)
			}
		case "command_execution":
			if evType == "item.started" {
				return fmt.Sprintf("[bash] %s", firstLineTrimmed(strField(item, "command"), 180))
			}
		case "file_change":
			return fmt.Sprintf("[edit] %s", summarizeToolInput(item["changes"]))
		case "reasoning":
			txt := strings.TrimSpace(strField(item, "text"))
			if txt != "" {
				return "[think] " + firstLineTrimmed(txt, 180)
			}
		}
		return ""

	case "turn.completed":
		if summary != nil {
			if usage, ok := raw["usage"].(map[string]any); ok {
				summary.InputTokens += int64Field(usage, "input_tokens")
				summary.OutputTokens += int64Field(usage, "output_tokens")
			}
		}
		return "codex turn completed"

	case "error", "turn.failed":
		if summary != nil {
			summary.IsError = true
		}
		msg := firstNonEmptyStr(strField(raw, "message"), strField(raw, "error"))
		if msg != "" {
			if summary != nil {
				summary.FinalText = msg
			}
			return "error: " + msg
		}
		return "codex turn failed"

	default:
		return ""
	}
}

// formatGeminiStreamLine parses one NDJSON line from `gemini --output-format stream-json`.
func formatGeminiStreamLine(line string, summary *harnessStreamSummary) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return ""
	}
	if !strings.HasPrefix(trimmed, "{") {
		if summary != nil {
			if summary.FinalText != "" {
				summary.FinalText += "\n"
			}
			summary.FinalText += trimmed
		}
		return trimmed
	}

	var raw map[string]any
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return trimmed
	}

	if sid := strField(raw, "session_id"); sid != "" && summary != nil {
		summary.SessionID = sid
	}

	evType := strField(raw, "type")
	switch evType {
	case "init":
		return fmt.Sprintf("gemini session initialized (model=%s)", nonEmptyOr(strField(raw, "model"), "default"))
	case "message":
		role := strField(raw, "role")
		content := strField(raw, "content")
		if role == "assistant" && strings.TrimSpace(content) != "" {
			if summary != nil {
				summary.FinalText += content
			}
			return firstLineTrimmed(content, 220)
		}
		return ""
	case "tool_use":
		name := firstNonEmptyStr(strField(raw, "tool_name"), strField(raw, "name"))
		target := summarizeToolInput(raw["parameters"])
		if target != "" {
			return fmt.Sprintf("[tool] %s %s", name, target)
		}
		return fmt.Sprintf("[tool] %s", name)
	case "result":
		if summary != nil {
			if resp := strField(raw, "response"); resp != "" {
				summary.FinalText = resp
			}
			if status := strField(raw, "status"); status == "error" {
				summary.IsError = true
			}
			if stats, ok := raw["stats"].(map[string]any); ok {
				summary.InputTokens += int64Field(stats, "input_tokens")
				summary.OutputTokens += int64Field(stats, "output_tokens")
			}
		}
		return "gemini completed"
	default:
		if resp := strField(raw, "response"); resp != "" && summary != nil {
			summary.FinalText = resp
			return "gemini completed"
		}
		return ""
	}
}

// parseClaudeOutput parses either NDJSON (`--output-format stream-json`) or
// single-object JSON (`--output-format json`, single-line or pretty-printed)
// into a structured AgentResult.
func parseClaudeOutput(out contracts.ExecOutput, provider, model, logURI string) contracts.AgentResult {
	var summary harnessStreamSummary
	trimmed := strings.TrimSpace(out.Stdout)

	// Fast path: single JSON object (handles multi-line pretty-printed `--output-format json`).
	if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
		var single map[string]any
		if err := json.Unmarshal([]byte(trimmed), &single); err == nil {
			formatClaudeStreamLine(trimmed, &summary)
		} else {
			for _, line := range strings.Split(out.Stdout, "\n") {
				formatClaudeStreamLine(line, &summary)
			}
		}
	} else {
		for _, line := range strings.Split(out.Stdout, "\n") {
			formatClaudeStreamLine(line, &summary)
		}
	}

	res := contracts.AgentResult{
		SchemaVersion: contracts.SchemaAgentResultV1,
		Provider:      provider,
		Model:         model,
		SessionID:     summary.SessionID,
		Status:        "completed",
		Summary:       strings.TrimSpace(summary.FinalText),
		ChangedFiles:  []string{},
		Commits:       []string{},
		Usage: contracts.AgentUsage{
			InputTokens:      summary.InputTokens,
			OutputTokens:     summary.OutputTokens,
			EstimatedCostUSD: summary.EstimatedCostUSD,
			DurationMS:       out.DurationMS,
		},
		RawLogURI: logURI,
	}

	if res.Summary == "" {
		res.Summary = strings.TrimSpace(out.Stdout)
	}
	if summary.IsError {
		res.Status = "failed"
		res.Error = res.Summary
	}
	if len(res.Summary) > 8000 {
		res.Summary = res.Summary[:8000] + "..."
	}
	return res
}

func summarizeToolInput(v any) string {
	switch x := v.(type) {
	case map[string]any:
		for _, key := range []string{"file_path", "path", "command", "pattern", "query", "url"} {
			if s := strField(x, key); s != "" {
				return firstLineTrimmed(s, 140)
			}
		}
	case []any:
		if len(x) > 0 {
			return fmt.Sprintf("%d file(s)", len(x))
		}
	case string:
		return firstLineTrimmed(x, 140)
	}
	return ""
}

func strField(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func int64Field(m map[string]any, key string) int64 {
	switch v := m[key].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	}
	return 0
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func nonEmptyOr(val, fallback string) string {
	if strings.TrimSpace(val) != "" {
		return strings.TrimSpace(val)
	}
	return fallback
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func firstLineTrimmed(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	if len(s) > maxLen {
		return s[:maxLen] + "..."
	}
	return s
}

// wrapFormattedLogSink wraps a LogSink so structured JSON stream lines from a harness
// are turned into readable live log lines instead of dumping raw JSON blobs to the SSE UI.
func wrapFormattedLogSink(
	sink func(stream, level, line string),
	formatter func(line string) string,
) func(stream, level, line string) {
	if sink == nil {
		return nil
	}
	return func(stream, level, line string) {
		if level == "stderr" {
			sink(stream, level, line)
			return
		}
		formatted := formatter(line)
		if strings.TrimSpace(formatted) != "" {
			sink(stream, level, formatted)
		}
	}
}

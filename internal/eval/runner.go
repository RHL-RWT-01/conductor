package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/repo"
)

// Suite defines a curated benchmark of engineering tasks to compare harnesses objectively.
type Suite struct {
	Name  string `json:"name" yaml:"name"`
	Cases []Case `json:"cases" yaml:"cases"`
}

type Case struct {
	ID             string `json:"id" yaml:"id"`
	RepoPath       string `json:"repo_path" yaml:"repo_path"`
	Title          string `json:"title" yaml:"title"`
	Description    string `json:"description" yaml:"description"`
	VerifyCommand  string `json:"verify_cmd" yaml:"verify_cmd"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" yaml:"timeout_seconds,omitempty"`
}

type CaseResult struct {
	CaseID           string   `json:"case_id"`
	Harness          string   `json:"harness"`
	Model            string   `json:"model"`
	AgentStatus      string   `json:"agent_status"`
	VerifyPassed     bool     `json:"verify_passed"`
	DurationMS       int64    `json:"duration_ms"`
	InputTokens      int64    `json:"input_tokens"`
	OutputTokens     int64    `json:"output_tokens"`
	EstimatedCostUSD float64  `json:"estimated_cost_usd"`
	ChangedFiles     []string `json:"changed_files"`
	Error            string   `json:"error,omitempty"`
}

type HarnessSummary struct {
	Harness       string  `json:"harness"`
	TotalCases    int     `json:"total_cases"`
	PassedCases   int     `json:"passed_cases"`
	PassRate      float64 `json:"pass_rate"`
	AvgDurationMS int64   `json:"avg_duration_ms"`
	TotalCostUSD  float64 `json:"total_cost_usd"`
	TotalTokens   int64   `json:"total_tokens"`
}

type Report struct {
	SuiteName   string           `json:"suite_name"`
	GeneratedAt time.Time        `json:"generated_at"`
	Summaries   []HarnessSummary `json:"summaries"`
	Results     []CaseResult     `json:"results"`
}

func LoadSuite(path string) (Suite, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Suite{}, fmt.Errorf("reading eval suite %q: %w", path, err)
	}
	var s Suite
	if strings.HasSuffix(strings.ToLower(path), ".json") {
		if err := json.Unmarshal(raw, &s); err != nil {
			return Suite{}, fmt.Errorf("decoding JSON eval suite: %w", err)
		}
	} else {
		if err := yaml.Unmarshal(raw, &s); err != nil {
			return Suite{}, fmt.Errorf("decoding YAML eval suite: %w", err)
		}
	}
	if len(s.Cases) == 0 {
		return Suite{}, errors.New("eval suite contains no cases")
	}
	for i, c := range s.Cases {
		if strings.TrimSpace(c.ID) == "" {
			s.Cases[i].ID = fmt.Sprintf("case-%d", i+1)
		}
		if strings.TrimSpace(c.RepoPath) == "" || strings.TrimSpace(c.Title) == "" {
			return Suite{}, fmt.Errorf("case %q requires repo_path and title", s.Cases[i].ID)
		}
	}
	return s, nil
}

// Runner replays benchmark cases across one or more harnesses on fresh isolated temporary clones.
type Runner struct {
	Harnesses map[string]contracts.Agent
	OnEvent   func(line string)
}

func (r *Runner) Run(ctx context.Context, suite Suite, harnessNames []string) (Report, error) {
	if len(harnessNames) == 0 {
		return Report{}, errors.New("at least one harness name is required")
	}

	report := Report{
		SuiteName:   suite.Name,
		GeneratedAt: time.Now().UTC(),
		Summaries:   make([]HarnessSummary, 0, len(harnessNames)),
		Results:     make([]CaseResult, 0, len(harnessNames)*len(suite.Cases)),
	}

	for _, hName := range harnessNames {
		ag, ok := r.Harnesses[hName]
		if !ok || ag == nil {
			return Report{}, fmt.Errorf("harness %q is not available on this host", hName)
		}

		var passed int
		var totalDurMS int64
		var totalCost float64
		var totalTokens int64

		for _, c := range suite.Cases {
			r.emit(fmt.Sprintf("[%s] running case %s (%s)...", hName, c.ID, c.Title))
			res := r.runOneCase(ctx, hName, ag, c)
			report.Results = append(report.Results, res)

			if res.VerifyPassed {
				passed++
			}
			totalDurMS += res.DurationMS
			totalCost += res.EstimatedCostUSD
			totalTokens += res.InputTokens + res.OutputTokens

			statusWord := "FAIL"
			if res.VerifyPassed {
				statusWord = "PASS"
			}
			r.emit(fmt.Sprintf("[%s] case %s => %s (%dms, $%.4f)", hName, c.ID, statusWord, res.DurationMS, res.EstimatedCostUSD))
		}

		total := len(suite.Cases)
		avgDur := int64(0)
		passRate := 0.0
		if total > 0 {
			avgDur = totalDurMS / int64(total)
			passRate = float64(passed) / float64(total)
		}
		report.Summaries = append(report.Summaries, HarnessSummary{
			Harness:       hName,
			TotalCases:    total,
			PassedCases:   passed,
			PassRate:      passRate,
			AvgDurationMS: avgDur,
			TotalCostUSD:  totalCost,
			TotalTokens:   totalTokens,
		})
	}

	return report, nil
}

func (r *Runner) runOneCase(ctx context.Context, harnessName string, ag contracts.Agent, c Case) CaseResult {
	res := CaseResult{
		CaseID:       c.ID,
		Harness:      harnessName,
		ChangedFiles: []string{},
	}

	tmpDir, err := os.MkdirTemp("", "conductor-eval-*")
	if err != nil {
		res.Error = err.Error()
		return res
	}
	defer os.RemoveAll(tmpDir)

	wsDir := filepath.Join(tmpDir, "workspace")
	if err := cloneLocalRepo(ctx, c.RepoPath, wsDir); err != nil {
		res.Error = fmt.Sprintf("cloning %s: %v", c.RepoPath, err)
		return res
	}

	hc, _ := repo.LoadHarnessContext(wsDir, nil)
	cleanupMCP, _ := repo.MaterializeMCPConfig(wsDir, hc.MCPServers)
	defer cleanupMCP()

	timeoutSec := c.TimeoutSeconds
	if timeoutSec <= 0 {
		timeoutSec = 600
	}

	assignment := contracts.TaskAssignment{
		SchemaVersion:    contracts.SchemaTaskAssignmentV1,
		TaskID:           "eval_" + c.ID,
		WorkflowRunID:    "eval_" + harnessName + "_" + c.ID,
		Mode:             "implement",
		Attempt:          1,
		WorkspacePath:    wsDir,
		RepoInstructions: hc.Instructions,
		Plan: contracts.ImplementationPlan{
			SchemaVersion:      contracts.SchemaImplementationPlanV1,
			TaskID:             "eval_" + c.ID,
			Summary:            c.Title,
			Requirements:       []string{c.Description},
			AcceptanceCriteria: []string{"Verification command exits 0"},
			Steps: []contracts.PlanStep{{
				ID:        "step-1",
				Title:     c.Title,
				Details:   c.Description,
				DependsOn: []string{},
			}},
		},
		Constraints: contracts.TaskConstraints{
			TimeoutSeconds: timeoutSec,
			AllowGitPush:   false,
			MaxTurns:       30,
		},
	}

	start := time.Now()
	agRes, err := ag.Execute(ctx, assignment)
	res.DurationMS = time.Since(start).Milliseconds()
	res.Model = agRes.Model
	res.AgentStatus = agRes.Status
	res.InputTokens = agRes.Usage.InputTokens
	res.OutputTokens = agRes.Usage.OutputTokens
	res.EstimatedCostUSD = agRes.Usage.EstimatedCostUSD
	if err != nil {
		res.Error = err.Error()
		return res
	}
	if agRes.Status != "completed" {
		res.Error = agRes.Error
		return res
	}

	res.ChangedFiles = gitModifiedFiles(ctx, wsDir)

	if strings.TrimSpace(c.VerifyCommand) == "" {
		res.VerifyPassed = true
		return res
	}

	vCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	vCmd := exec.CommandContext(vCtx, "sh", "-c", c.VerifyCommand)
	vCmd.Dir = wsDir
	var vOut bytes.Buffer
	vCmd.Stdout = &vOut
	vCmd.Stderr = &vOut
	if vErr := vCmd.Run(); vErr != nil {
		msg := strings.TrimSpace(vOut.String())
		if len(msg) > 500 {
			msg = msg[len(msg)-500:]
		}
		res.Error = fmt.Sprintf("verify failed: %v (%s)", vErr, msg)
		return res
	}
	res.VerifyPassed = true
	return res
}

func (r *Runner) emit(line string) {
	if r.OnEvent != nil {
		r.OnEvent(line)
	}
}

func cloneLocalRepo(ctx context.Context, srcPath, dstPath string) error {
	absSrc, err := filepath.Abs(srcPath)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "git", "clone", "--no-hardlinks", absSrc, dstPath)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(out.String()))
	}
	return nil
}

func gitModifiedFiles(ctx context.Context, wsDir string) []string {
	cmd := exec.CommandContext(ctx, "git", "status", "--porcelain")
	cmd.Dir = wsDir
	raw, err := cmd.Output()
	if err != nil {
		return []string{}
	}
	var files []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if len(line) > 3 {
			files = append(files, strings.TrimSpace(line[3:]))
		}
	}
	return files
}

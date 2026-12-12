package verify

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/sandbox"
)

const (
	defaultBootstrapTimeout = 10 * time.Minute
	defaultCheckTimeout     = 10 * time.Minute
)

// Runner executes structured verification checks inside a SandboxRunner and persists raw logs.
type Runner struct {
	sandbox   contracts.SandboxRunner
	artifacts contracts.ArtifactStore
}

func NewRunner(sb contracts.SandboxRunner, store contracts.ArtifactStore) *Runner {
	return &Runner{
		sandbox:   sb,
		artifacts: store,
	}
}

type RunRequest struct {
	ArtifactPrefix string
	WorkspaceDir   string
	HeadSHA        string
	Profile        contracts.RepoProfile
	Limits         contracts.ResourceLimits
	SkipBootstrap  bool
}

// Run executes Phase 1 bootstrap (if configured) followed by Phase 2 offline checks,
// returning a validated VerificationReport v1.
func (r *Runner) Run(ctx context.Context, req RunRequest) (contracts.VerificationReport, error) {
	start := time.Now()
	limits := req.Limits
	if limits.CPUs <= 0 {
		limits = sandbox.DefaultLimits()
	}

	report := contracts.VerificationReport{
		SchemaVersion:    contracts.SchemaVerificationReportV1,
		Status:           contracts.VerificationStatusPassed,
		HeadSHA:          req.HeadSHA,
		Checks:           []contracts.CheckResult{},
		KnownLimitations: []string{},
	}

	if !req.SkipBootstrap && len(req.Profile.BootstrapCommands) > 0 {
		bootCfg := contracts.SandboxConfig{
			Image:        req.Profile.SuggestedSandboxImage,
			WorkspaceDir: req.WorkspaceDir,
			NetworkMode:  "bridge",
			Limits:       limits,
			Timeout:      defaultBootstrapTimeout,
		}
		bootOut, err := r.sandbox.Bootstrap(ctx, bootCfg, req.Profile.BootstrapCommands)
		logURI := r.saveLog(ctx, req.ArtifactPrefix+"/bootstrap.log", bootOut)
		if err != nil {
			report.Status = contracts.VerificationStatusError
			report.Checks = append(report.Checks, contracts.CheckResult{
				Kind:       "bootstrap",
				Command:    strings.Join(req.Profile.BootstrapCommands, " && "),
				Status:     contracts.CheckStatusError,
				DurationMS: bootOut.DurationMS,
				Summary:    fmt.Sprintf("Bootstrap execution error: %v", err),
				LogURI:     logURI,
			})
			report.DurationMS = time.Since(start).Milliseconds()
			return report, nil
		}
		if bootOut.ExitCode != 0 {
			exitCode := bootOut.ExitCode
			report.Status = contracts.VerificationStatusFailed
			report.Checks = append(report.Checks, contracts.CheckResult{
				Kind:       "bootstrap",
				Command:    strings.Join(req.Profile.BootstrapCommands, " && "),
				Status:     contracts.CheckStatusFailed,
				ExitCode:   &exitCode,
				DurationMS: bootOut.DurationMS,
				Summary:    summarizeOutput("Bootstrap failed", bootOut),
				LogURI:     logURI,
			})
			report.DurationMS = time.Since(start).Milliseconds()
			return report, nil
		}
	}

	verifyCfg := contracts.SandboxConfig{
		Image:        req.Profile.SuggestedSandboxImage,
		WorkspaceDir: req.WorkspaceDir,
		NetworkMode:  "none",
		Limits:       limits,
		Timeout:      defaultCheckTimeout,
	}

	configuredCount := 0
	for _, spec := range req.Profile.Checks {
		if !spec.Configured || strings.TrimSpace(spec.Command) == "" {
			report.Checks = append(report.Checks, contracts.CheckResult{
				Kind:    spec.Kind,
				Command: "",
				Status:  contracts.CheckStatusNotConfigured,
				Summary: fmt.Sprintf("No %s command configured for this repository", spec.Kind),
			})
			report.KnownLimitations = append(
				report.KnownLimitations,
				fmt.Sprintf("%s is not configured", spec.Kind),
			)
			continue
		}

		configuredCount++
		out, err := r.sandbox.RunCommand(ctx, verifyCfg, contracts.CommandSpec{
			Name:    spec.Kind,
			Command: spec.Command,
		})
		logURI := r.saveLog(ctx, fmt.Sprintf("%s/check-%s.log", req.ArtifactPrefix, spec.Kind), out)

		if err != nil {
			report.Status = contracts.VerificationStatusError
			report.Checks = append(report.Checks, contracts.CheckResult{
				Kind:       spec.Kind,
				Command:    spec.Command,
				Status:     contracts.CheckStatusError,
				DurationMS: out.DurationMS,
				Summary:    fmt.Sprintf("Execution error: %v", err),
				LogURI:     logURI,
			})
			continue
		}

		exitCode := out.ExitCode
		checkStatus := contracts.CheckStatusPassed
		summary := fmt.Sprintf("%s passed", spec.Kind)
		if out.TimedOut {
			checkStatus = contracts.CheckStatusFailed
			summary = fmt.Sprintf("%s timed out", spec.Kind)
			if report.Status != contracts.VerificationStatusError {
				report.Status = contracts.VerificationStatusFailed
			}
		} else if out.ExitCode != 0 {
			checkStatus = contracts.CheckStatusFailed
			summary = summarizeOutput(spec.Kind+" failed", out)
			if report.Status != contracts.VerificationStatusError {
				report.Status = contracts.VerificationStatusFailed
			}
		}

		report.Checks = append(report.Checks, contracts.CheckResult{
			Kind:       spec.Kind,
			Command:    spec.Command,
			Status:     checkStatus,
			ExitCode:   &exitCode,
			DurationMS: out.DurationMS,
			Summary:    summary,
			LogURI:     logURI,
		})
	}

	if configuredCount == 0 {
		report.KnownLimitations = append(
			report.KnownLimitations,
			"No automated verification checks were configured or detected",
		)
	}

	report.DurationMS = time.Since(start).Milliseconds()
	if err := report.Validate(); err != nil {
		return contracts.VerificationReport{}, fmt.Errorf("invalid verification report: %w", err)
	}
	return report, nil
}

func (r *Runner) saveLog(ctx context.Context, key string, out contracts.ExecOutput) string {
	if r.artifacts == nil {
		return ""
	}
	var b strings.Builder
	if out.Stdout != "" {
		b.WriteString("=== STDOUT ===\n")
		b.WriteString(out.Stdout)
		b.WriteString("\n")
	}
	if out.Stderr != "" {
		b.WriteString("=== STDERR ===\n")
		b.WriteString(out.Stderr)
		b.WriteString("\n")
	}
	if b.Len() == 0 {
		b.WriteString("(no output)\n")
	}
	uri, err := r.artifacts.Put(ctx, key, []byte(b.String()), "text/plain")
	if err != nil {
		return ""
	}
	return uri
}

func summarizeOutput(prefix string, out contracts.ExecOutput) string {
	combined := strings.TrimSpace(out.Stderr)
	if combined == "" {
		combined = strings.TrimSpace(out.Stdout)
	}
	if combined == "" {
		return fmt.Sprintf("%s (exit code %d)", prefix, out.ExitCode)
	}
	lines := strings.Split(combined, "\n")
	tail := strings.TrimSpace(lines[len(lines)-1])
	if len(tail) > 200 {
		tail = tail[:200] + "..."
	}
	return fmt.Sprintf("%s (exit %d): %s", prefix, out.ExitCode, tail)
}

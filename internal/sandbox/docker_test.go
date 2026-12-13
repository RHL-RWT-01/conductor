package sandbox

import (
	"slices"
	"strings"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

func TestBuildDockerArgsHardenedDefaults(t *testing.T) {
	cfg := contracts.SandboxConfig{
		Image:         "factory-sandbox-go:latest",
		WorkspaceDir:  "/tmp/ws/repo",
		ReadOnlyMount: true,
		Limits:        DefaultLimits(),
	}

	args := BuildDockerArgs(cfg, "/tmp/ws/repo", "/tmp/ws/cache", contracts.CommandSpec{
		Name:    "unit-tests",
		Command: "go test ./...",
	})

	requiredFlags := []string{
		"--rm",
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges",
		"--cpus=2",
		"--memory=4g",
		"--pids-limit=256",
		"--network=none",
		"/tmp/ws/repo:/workspace:ro",
		"/tmp/ws/cache:/factory-cache",
	}

	for _, flag := range requiredFlags {
		if !slices.Contains(args, flag) {
			t.Fatalf("expected docker args to contain %q, got %v", flag, args)
		}
	}

	// Ensure cache env vars are wired so Phase 1 downloads survive into offline Phase 2.
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "GOMODCACHE=/factory-cache/gomod") {
		t.Fatalf("expected GOMODCACHE in docker args: %s", joined)
	}
}

func TestBuildDockerArgsBootstrapNetwork(t *testing.T) {
	cfg := contracts.SandboxConfig{
		Image:        "factory-sandbox-node:latest",
		WorkspaceDir: "/tmp/ws/repo",
		NetworkMode:  "bridge",
	}
	args := BuildDockerArgs(cfg, "/tmp/ws/repo", "/tmp/ws/cache", contracts.CommandSpec{
		Name:    "bootstrap",
		Command: "npm ci",
	})
	if !slices.Contains(args, "--network=bridge") {
		t.Fatalf("expected --network=bridge for bootstrap, got %v", args)
	}
	if !slices.Contains(args, "/tmp/ws/repo:/workspace") {
		t.Fatalf("expected rw workspace mount for bootstrap, got %v", args)
	}
}

func TestBuildDockerArgsIncludesExtraAuthMounts(t *testing.T) {
	cfg := contracts.SandboxConfig{
		Image:        "factory-sandbox-agent:latest",
		WorkspaceDir: "/tmp/ws/repo",
		NetworkMode:  "bridge",
		ExtraMounts:  []string{"/var/lib/factory/auth/codex:/home/node/.codex"},
	}
	args := BuildDockerArgs(cfg, "/tmp/ws/repo", "/tmp/ws/cache", contracts.CommandSpec{
		Name:    "codex",
		Command: "codex --version",
	})
	if !slices.Contains(args, "/var/lib/factory/auth/codex:/home/node/.codex") {
		t.Fatalf("expected extra auth mount in docker args, got %v", args)
	}
}

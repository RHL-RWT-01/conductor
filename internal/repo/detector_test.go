package repo

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

func TestDetectProfileGo(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.24.0\n\nrequire github.com/go-chi/chi/v5 v5.1.0\n")
	writeTestFile(t, dir, ".golangci.yml", "run:\n  timeout: 3m\n")
	mkdirTest(t, dir, "cmd")
	mkdirTest(t, dir, "internal")

	profile, err := DetectProfile(context.Background(), dir, DetectOptions{
		DefaultBranch: "main",
		HeadSHA:       "abc123",
	})
	if err != nil {
		t.Fatalf("DetectProfile: %v", err)
	}

	if profile.SchemaVersion != contracts.SchemaRepoProfileV1 {
		t.Fatalf("schema_version = %q", profile.SchemaVersion)
	}
	if len(profile.Languages) != 1 || profile.Languages[0].Name != "go" || profile.Languages[0].Version != "1.24.0" {
		t.Fatalf("unexpected languages: %+v", profile.Languages)
	}
	if profile.SuggestedSandboxImage != "factory-sandbox-go:latest" {
		t.Fatalf("image = %q", profile.SuggestedSandboxImage)
	}
	assertCheck(t, profile.Checks, "unit-tests", true, "go test ./...")
	assertCheck(t, profile.Checks, "lint", true, "golangci-lint run")
	assertCheck(t, profile.Checks, "security-scan", false, "")
}

func TestDetectProfileNodeTypeScript(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "package.json", `{
		"name": "web",
		"engines": {"node": ">=22"},
		"scripts": {"test": "vitest run", "lint": "eslint .", "build": "next build"},
		"dependencies": {"next": "15.0.0", "react": "19.0.0"}
	}`)
	writeTestFile(t, dir, "tsconfig.json", `{}`)
	writeTestFile(t, dir, "pnpm-lock.yaml", "lockfileVersion: '9.0'\n")

	profile, err := DetectProfile(context.Background(), dir, DetectOptions{DefaultBranch: "main"})
	if err != nil {
		t.Fatalf("DetectProfile: %v", err)
	}

	if len(profile.Languages) != 1 || profile.Languages[0].Name != "typescript" {
		t.Fatalf("unexpected languages: %+v", profile.Languages)
	}
	if profile.SuggestedSandboxImage != "factory-sandbox-node:latest" {
		t.Fatalf("image = %q", profile.SuggestedSandboxImage)
	}
	if len(profile.BootstrapCommands) == 0 || profile.BootstrapCommands[0] != "pnpm install --frozen-lockfile" {
		t.Fatalf("unexpected bootstrap commands: %+v", profile.BootstrapCommands)
	}
	assertCheck(t, profile.Checks, "unit-tests", true, "pnpm run test")
	assertCheck(t, profile.Checks, "type-check", true, "npx tsc --noEmit")
	assertCheck(t, profile.Checks, "build", true, "pnpm run build")
}

func TestDetectProfilePythonAndOverrides(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "pyproject.toml", `
[project]
name = "svc"
requires-python = ">=3.12"
dependencies = ["fastapi", "pytest", "ruff", "mypy"]
`)
	writeTestFile(t, dir, "uv.lock", "")
	writeTestFile(t, dir, ".factory.yaml", "sandbox_image: custom-python:3.12\n")

	profile, err := DetectProfile(context.Background(), dir, DetectOptions{
		DefaultBranch: "main",
		OverrideConfig: &domain.RepoOverrideConfig{
			Checks: []contracts.CheckSpec{
				{Kind: "unit-tests", Command: "uv run pytest -q"},
			},
		},
	})
	if err != nil {
		t.Fatalf("DetectProfile: %v", err)
	}

	if profile.SuggestedSandboxImage != "custom-python:3.12" {
		t.Fatalf("expected .factory.yaml image override, got %q", profile.SuggestedSandboxImage)
	}
	assertCheck(t, profile.Checks, "unit-tests", true, "uv run pytest -q")
	assertCheck(t, profile.Checks, "lint", true, "uv run ruff check .")
	assertCheck(t, profile.Checks, "type-check", true, "uv run mypy .")
}

func assertCheck(t *testing.T, checks []contracts.CheckSpec, kind string, configured bool, cmd string) {
	t.Helper()
	for _, c := range checks {
		if c.Kind == kind {
			if c.Configured != configured || c.Command != cmd {
				t.Fatalf("check %q = (configured=%v, cmd=%q), want (configured=%v, cmd=%q)",
					kind, c.Configured, c.Command, configured, cmd)
			}
			return
		}
	}
	t.Fatalf("check %q not found in %+v", kind, checks)
}

func writeTestFile(t *testing.T, root, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", name, err)
	}
}

func mkdirTest(t *testing.T, root, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", name, err)
	}
}

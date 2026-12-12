package repo

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

var (
	goVersionRegex      = regexp.MustCompile(`^go\s+([0-9]+\.[0-9]+(?:\.[0-9]+)?)`)
	pythonRequiresRegex = regexp.MustCompile(`requires-python\s*=\s*["']([^"']+)["']`)
)

// DetectOptions supplies metadata and optional overrides for repository inspection.
type DetectOptions struct {
	DefaultBranch  string
	HeadSHA        string
	OverrideConfig *domain.RepoOverrideConfig
}

// DetectProfile inspects a checked-out repository deterministically and returns a validated RepoProfile v1.
func DetectProfile(ctx context.Context, repoDir string, opts DetectOptions) (contracts.RepoProfile, error) {
	if err := ctx.Err(); err != nil {
		return contracts.RepoProfile{}, err
	}
	if strings.TrimSpace(repoDir) == "" {
		return contracts.RepoProfile{}, errors.New("repoDir is required")
	}

	profile := contracts.RepoProfile{
		SchemaVersion:         contracts.SchemaRepoProfileV1,
		DefaultBranch:         opts.DefaultBranch,
		HeadSHA:               opts.HeadSHA,
		Languages:             []contracts.LanguageInfo{},
		PackageManagers:       []string{},
		Frameworks:            []string{},
		SuggestedSandboxImage: "factory-sandbox-go:latest",
		BootstrapCommands:     []string{},
		Checks:                []contracts.CheckSpec{},
		TopLevelDirs:          listTopLevelDirs(repoDir),
		DetectedAt:            time.Now().UTC(),
	}

	detectedGo := detectGo(repoDir, &profile)
	detectedNode := detectNode(repoDir, &profile)
	detectedPython := detectPython(repoDir, &profile)

	if len(profile.Languages) > 0 {
		profile.Languages[0].Primary = true
	}

	switch {
	case detectedGo:
		profile.SuggestedSandboxImage = "factory-sandbox-go:latest"
	case detectedNode:
		profile.SuggestedSandboxImage = "factory-sandbox-node:latest"
	case detectedPython:
		profile.SuggestedSandboxImage = "factory-sandbox-python:latest"
	}

	ensureBaselineCheckSlots(&profile)

	if fileOverride, err := loadFactoryYAML(repoDir); err != nil {
		return contracts.RepoProfile{}, err
	} else if fileOverride != nil {
		applyOverride(&profile, fileOverride)
	}

	if opts.OverrideConfig != nil {
		applyOverride(&profile, opts.OverrideConfig)
	}

	if err := profile.Validate(); err != nil {
		return contracts.RepoProfile{}, fmt.Errorf("validating detected repo profile: %w", err)
	}

	return profile, nil
}

func detectGo(repoDir string, profile *contracts.RepoProfile) bool {
	goModPath := filepath.Join(repoDir, "go.mod")
	data, err := os.ReadFile(goModPath)
	if err != nil {
		return false
	}

	version := ""
	frameworks := []string{}
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if version == "" {
			if m := goVersionRegex.FindStringSubmatch(line); len(m) == 2 {
				version = m[1]
			}
		}
		for _, candidate := range []struct {
			needle string
			name   string
		}{
			{needle: "github.com/gin-gonic/gin", name: "gin"},
			{needle: "github.com/go-chi/chi", name: "chi"},
			{needle: "github.com/labstack/echo", name: "echo"},
			{needle: "github.com/gofiber/fiber", name: "fiber"},
			{needle: "go.temporal.io/sdk", name: "temporal"},
		} {
			if strings.Contains(line, candidate.needle) && !slices.Contains(frameworks, candidate.name) {
				frameworks = append(frameworks, candidate.name)
			}
		}
	}

	profile.Languages = append(profile.Languages, contracts.LanguageInfo{
		Name:    "go",
		Version: version,
		Source:  "go.mod",
	})
	appendUnique(&profile.PackageManagers, "go-modules")
	for _, fw := range frameworks {
		appendUnique(&profile.Frameworks, fw)
	}
	appendUnique(&profile.BootstrapCommands, "go mod download")

	upsertCheck(profile, contracts.CheckSpec{
		Kind:       "unit-tests",
		Command:    "go test ./...",
		Source:     "go.mod",
		Configured: true,
	})
	upsertCheck(profile, contracts.CheckSpec{
		Kind:       "vet",
		Command:    "go vet ./...",
		Source:     "go.mod",
		Configured: true,
	})
	upsertCheck(profile, contracts.CheckSpec{
		Kind:       "build",
		Command:    "go build ./...",
		Source:     "go.mod",
		Configured: true,
	})

	if fileExists(filepath.Join(repoDir, ".golangci.yml")) || fileExists(filepath.Join(repoDir, ".golangci.yaml")) {
		upsertCheck(profile, contracts.CheckSpec{
			Kind:       "lint",
			Command:    "golangci-lint run",
			Source:     ".golangci.yml",
			Configured: true,
		})
	}

	return true
}

func detectNode(repoDir string, profile *contracts.RepoProfile) bool {
	pkgPath := filepath.Join(repoDir, "package.json")
	data, err := os.ReadFile(pkgPath)
	if err != nil {
		return false
	}

	var pkg struct {
		Engines struct {
			Node string `json:"node"`
		} `json:"engines"`
		Scripts         map[string]string `json:"scripts"`
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return false
	}

	langName := "javascript"
	if fileExists(filepath.Join(repoDir, "tsconfig.json")) {
		langName = "typescript"
	}

	nodeVersion := strings.TrimSpace(pkg.Engines.Node)
	versionSource := "package.json"
	if nodeVersion == "" {
		if v := readTrimmedFile(filepath.Join(repoDir, ".nvmrc")); v != "" {
			nodeVersion = v
			versionSource = ".nvmrc"
		} else if v := readTrimmedFile(filepath.Join(repoDir, ".node-version")); v != "" {
			nodeVersion = v
			versionSource = ".node-version"
		}
	}

	profile.Languages = append(profile.Languages, contracts.LanguageInfo{
		Name:    langName,
		Version: nodeVersion,
		Source:  versionSource,
	})

	pm := "npm"
	bootstrap := "npm ci"
	runPrefix := "npm run "
	switch {
	case fileExists(filepath.Join(repoDir, "pnpm-lock.yaml")):
		pm = "pnpm"
		bootstrap = "pnpm install --frozen-lockfile"
		runPrefix = "pnpm run "
	case fileExists(filepath.Join(repoDir, "yarn.lock")):
		pm = "yarn"
		bootstrap = "yarn install --frozen-lockfile"
		runPrefix = "yarn "
	case !fileExists(filepath.Join(repoDir, "package-lock.json")):
		bootstrap = "npm install"
	}
	appendUnique(&profile.PackageManagers, pm)
	appendUnique(&profile.BootstrapCommands, bootstrap)

	for _, fw := range []string{"next", "react", "vue", "express", "fastify", "nestjs", "vite"} {
		_, inDeps := pkg.Dependencies[fw]
		_, inDev := pkg.DevDependencies[fw]
		if inDeps || inDev {
			appendUnique(&profile.Frameworks, fw)
		}
	}

	if _, ok := pkg.Scripts["test"]; ok {
		upsertCheck(profile, contracts.CheckSpec{
			Kind:       "unit-tests",
			Command:    runPrefix + "test",
			Source:     "package.json",
			Configured: true,
		})
	}
	if _, ok := pkg.Scripts["lint"]; ok {
		upsertCheck(profile, contracts.CheckSpec{
			Kind:       "lint",
			Command:    runPrefix + "lint",
			Source:     "package.json",
			Configured: true,
		})
	}
	switch {
	case pkg.Scripts["typecheck"] != "":
		upsertCheck(profile, contracts.CheckSpec{
			Kind:       "type-check",
			Command:    runPrefix + "typecheck",
			Source:     "package.json",
			Configured: true,
		})
	case pkg.Scripts["type-check"] != "":
		upsertCheck(profile, contracts.CheckSpec{
			Kind:       "type-check",
			Command:    runPrefix + "type-check",
			Source:     "package.json",
			Configured: true,
		})
	case langName == "typescript":
		upsertCheck(profile, contracts.CheckSpec{
			Kind:       "type-check",
			Command:    "npx tsc --noEmit",
			Source:     "tsconfig.json",
			Configured: true,
		})
	}
	if _, ok := pkg.Scripts["build"]; ok {
		upsertCheck(profile, contracts.CheckSpec{
			Kind:       "build",
			Command:    runPrefix + "build",
			Source:     "package.json",
			Configured: true,
		})
	}

	return true
}

func detectPython(repoDir string, profile *contracts.RepoProfile) bool {
	pyprojectPath := filepath.Join(repoDir, "pyproject.toml")
	reqPath := filepath.Join(repoDir, "requirements.txt")
	hasPyproject := fileExists(pyprojectPath)
	hasReqs := fileExists(reqPath)
	hasSetupPy := fileExists(filepath.Join(repoDir, "setup.py"))
	if !hasPyproject && !hasReqs && !hasSetupPy {
		return false
	}

	pyprojectText := readTrimmedFile(pyprojectPath)
	version := readTrimmedFile(filepath.Join(repoDir, ".python-version"))
	versionSource := ".python-version"
	if version == "" && pyprojectText != "" {
		if m := pythonRequiresRegex.FindStringSubmatch(pyprojectText); len(m) == 2 {
			version = m[1]
			versionSource = "pyproject.toml"
		}
	}
	if version == "" {
		versionSource = "pyproject.toml"
		if !hasPyproject {
			versionSource = "requirements.txt"
		}
	}

	profile.Languages = append(profile.Languages, contracts.LanguageInfo{
		Name:    "python",
		Version: version,
		Source:  versionSource,
	})

	pm := "pip"
	bootstrap := "pip install -r requirements.txt"
	cmdPrefix := ""
	switch {
	case fileExists(filepath.Join(repoDir, "uv.lock")):
		pm = "uv"
		bootstrap = "uv sync --frozen"
		cmdPrefix = "uv run "
	case fileExists(filepath.Join(repoDir, "poetry.lock")):
		pm = "poetry"
		bootstrap = "poetry install --no-interaction"
		cmdPrefix = "poetry run "
	case hasPyproject && !hasReqs:
		bootstrap = "pip install -e ."
	}
	appendUnique(&profile.PackageManagers, pm)
	appendUnique(&profile.BootstrapCommands, bootstrap)

	lower := strings.ToLower(pyprojectText + "\n" + readTrimmedFile(reqPath))
	for _, fw := range []string{"fastapi", "django", "flask", "starlette"} {
		if strings.Contains(lower, fw) {
			appendUnique(&profile.Frameworks, fw)
		}
	}

	hasTestsDir := dirExists(filepath.Join(repoDir, "tests"))
	if strings.Contains(lower, "pytest") || hasTestsDir {
		upsertCheck(profile, contracts.CheckSpec{
			Kind:       "unit-tests",
			Command:    cmdPrefix + "pytest",
			Source:     versionSource,
			Configured: true,
		})
	}
	if strings.Contains(lower, "ruff") || fileExists(filepath.Join(repoDir, "ruff.toml")) {
		upsertCheck(profile, contracts.CheckSpec{
			Kind:       "lint",
			Command:    cmdPrefix + "ruff check .",
			Source:     versionSource,
			Configured: true,
		})
	}
	switch {
	case strings.Contains(lower, "mypy"):
		upsertCheck(profile, contracts.CheckSpec{
			Kind:       "type-check",
			Command:    cmdPrefix + "mypy .",
			Source:     versionSource,
			Configured: true,
		})
	case strings.Contains(lower, "pyright"):
		upsertCheck(profile, contracts.CheckSpec{
			Kind:       "type-check",
			Command:    cmdPrefix + "pyright",
			Source:     versionSource,
			Configured: true,
		})
	}

	return true
}

func loadFactoryYAML(repoDir string) (*domain.RepoOverrideConfig, error) {
	path := filepath.Join(repoDir, ".factory.yaml")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading .factory.yaml: %w", err)
	}

	var cfg domain.RepoOverrideConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing .factory.yaml: %w", err)
	}
	return &cfg, nil
}

func applyOverride(profile *contracts.RepoProfile, override *domain.RepoOverrideConfig) {
	if override.SandboxImage != "" {
		profile.SuggestedSandboxImage = override.SandboxImage
	}
	if len(override.BootstrapCommands) > 0 {
		profile.BootstrapCommands = slices.Clone(override.BootstrapCommands)
	}
	for _, check := range override.Checks {
		if check.Source == "" {
			check.Source = "override"
		}
		if check.Command != "" {
			check.Configured = true
		}
		upsertCheck(profile, check)
	}
}

// ensureBaselineCheckSlots guarantees standard check kinds are explicitly listed as
// not_configured when absent, so downstream verification never treats missing checks as passing.
func ensureBaselineCheckSlots(profile *contracts.RepoProfile) {
	for _, kind := range []string{"unit-tests", "lint", "type-check", "build", "security-scan"} {
		found := false
		for _, c := range profile.Checks {
			if c.Kind == kind {
				found = true
				break
			}
		}
		if !found {
			profile.Checks = append(profile.Checks, contracts.CheckSpec{
				Kind:       kind,
				Command:    "",
				Configured: false,
			})
		}
	}
}

func upsertCheck(profile *contracts.RepoProfile, spec contracts.CheckSpec) {
	for i := range profile.Checks {
		if profile.Checks[i].Kind == spec.Kind {
			profile.Checks[i] = spec
			return
		}
	}
	profile.Checks = append(profile.Checks, spec)
}

func listTopLevelDirs(repoDir string) []string {
	entries, err := os.ReadDir(repoDir)
	if err != nil {
		return []string{}
	}
	ignored := map[string]bool{
		".git":         true,
		"node_modules": true,
		".venv":        true,
		"venv":         true,
		"__pycache__":  true,
		"vendor":       true,
	}
	dirs := []string{}
	for _, e := range entries {
		if !e.IsDir() || ignored[e.Name()] {
			continue
		}
		dirs = append(dirs, e.Name())
	}
	slices.Sort(dirs)
	return dirs
}

func appendUnique(slice *[]string, val string) {
	if val == "" || slices.Contains(*slice, val) {
		return
	}
	*slice = append(*slice, val)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func readTrimmedFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

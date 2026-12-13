package repo

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

const (
	maxSkillFileBytes = 16 << 10
	maxTotalSkillBytes = 48 << 10
)

// HarnessContext holds per-repository instructions, loaded skill markdown files,
// and declared MCP servers assembled from `.factory.yaml` and `.factory/skills/*.md`.
type HarnessContext struct {
	Instructions string
	SkillFiles   []string
	MCPServers   map[string]domain.MCPServerConfig
}

// LoadHarnessContext safely loads repo-scoped instructions, skill files, and MCP server
// declarations from `.factory.yaml`, `.factory/skills/*.md`, and any API-level RepoOverrideConfig.
func LoadHarnessContext(workspaceDir string, override *domain.RepoOverrideConfig) (HarnessContext, error) {
	if strings.TrimSpace(workspaceDir) == "" {
		return HarnessContext{}, nil
	}
	absRoot, err := filepath.Abs(workspaceDir)
	if err != nil {
		return HarnessContext{}, err
	}

	merged := &domain.RepoOverrideConfig{
		MCPServers: map[string]domain.MCPServerConfig{},
	}
	if fileCfg, err := loadFactoryYAML(absRoot); err == nil && fileCfg != nil {
		mergeHarnessConfig(merged, fileCfg)
	}
	if override != nil {
		mergeHarnessConfig(merged, override)
	}

	// Auto-discover `.factory/skills/*.md` inside the repository.
	skillsDir := filepath.Join(absRoot, ".factory", "skills")
	if entries, err := os.ReadDir(skillsDir); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
				continue
			}
			rel := filepath.ToSlash(filepath.Join(".factory", "skills", e.Name()))
			if !slices.Contains(merged.Skills, rel) {
				merged.Skills = append(merged.Skills, rel)
			}
		}
	}

	var b strings.Builder
	if strings.TrimSpace(merged.Instructions) != "" {
		b.WriteString(strings.TrimSpace(merged.Instructions))
		b.WriteString("\n")
	}

	var loadedSkills []string
	totalBytes := 0
	for _, relPath := range merged.Skills {
		cleanRel := filepath.Clean(strings.TrimSpace(relPath))
		if cleanRel == "" || cleanRel == "." || filepath.IsAbs(cleanRel) || strings.HasPrefix(cleanRel, "..") {
			continue
		}
		full := filepath.Join(absRoot, cleanRel)
		absFull, err := filepath.Abs(full)
		if err != nil || !strings.HasPrefix(absFull, absRoot+string(filepath.Separator)) {
			continue
		}
		raw, err := os.ReadFile(absFull)
		if err != nil || len(raw) == 0 {
			continue
		}
		if len(raw) > maxSkillFileBytes {
			raw = raw[:maxSkillFileBytes]
		}
		if totalBytes+len(raw) > maxTotalSkillBytes {
			break
		}
		totalBytes += len(raw)
		loadedSkills = append(loadedSkills, filepath.ToSlash(cleanRel))
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "--- SKILL: %s ---\n%s\n", filepath.ToSlash(cleanRel), strings.TrimSpace(string(raw)))
	}

	return HarnessContext{
		Instructions: strings.TrimSpace(b.String()),
		SkillFiles:   loadedSkills,
		MCPServers:   merged.MCPServers,
	}, nil
}

// MaterializeMCPConfig writes a temporary `.mcp.json` in workspaceDir when MCP servers
// are configured (and `.mcp.json` does not already exist in the repo) and returns a cleanup
// function that removes it before Conductor commits changes.
func MaterializeMCPConfig(workspaceDir string, servers map[string]domain.MCPServerConfig) (func(), error) {
	noop := func() {}
	if strings.TrimSpace(workspaceDir) == "" || len(servers) == 0 {
		return noop, nil
	}
	target := filepath.Join(workspaceDir, ".mcp.json")
	if _, err := os.Stat(target); err == nil {
		// Repository already provides its own .mcp.json; do not overwrite it.
		return noop, nil
	}
	payload := map[string]any{
		"mcpServers": servers,
	}
	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return noop, fmt.Errorf("marshaling .mcp.json: %w", err)
	}
	if err := os.WriteFile(target, encoded, 0o600); err != nil {
		return noop, fmt.Errorf("writing temporary .mcp.json: %w", err)
	}
	return func() {
		_ = os.Remove(target)
	}, nil
}

func mergeHarnessConfig(dst, src *domain.RepoOverrideConfig) {
	if strings.TrimSpace(src.Instructions) != "" {
		if dst.Instructions != "" {
			dst.Instructions += "\n\n"
		}
		dst.Instructions += strings.TrimSpace(src.Instructions)
	}
	for _, s := range src.Skills {
		if trimmed := strings.TrimSpace(s); trimmed != "" && !slices.Contains(dst.Skills, trimmed) {
			dst.Skills = append(dst.Skills, trimmed)
		}
	}
	for name, srv := range src.MCPServers {
		if strings.TrimSpace(name) == "" {
			continue
		}
		dst.MCPServers[name] = srv
	}
}

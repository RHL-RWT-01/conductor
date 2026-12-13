package repo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadHarnessContextAndMaterializeMCPConfig(t *testing.T) {
	dir := t.TempDir()

	factoryYAML := `
instructions: |
  Always wrap errors with fmt.Errorf and keep handlers thin.
skills:
  - docs/style.md
mcp_servers:
  docs:
    command: npx
    args: ["-y", "@modelcontextprotocol/server-filesystem", "/workspace"]
`
	if err := os.WriteFile(filepath.Join(dir, ".factory.yaml"), []byte(factoryYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "style.md"), []byte("Use table-driven tests."), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".factory", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".factory", "skills", "security.md"), []byte("Never log raw secrets."), 0o644); err != nil {
		t.Fatal(err)
	}

	hc, err := LoadHarnessContext(dir, nil)
	if err != nil {
		t.Fatalf("LoadHarnessContext: %v", err)
	}
	if !strings.Contains(hc.Instructions, "Always wrap errors") ||
		!strings.Contains(hc.Instructions, "Use table-driven tests.") ||
		!strings.Contains(hc.Instructions, "Never log raw secrets.") {
		t.Fatalf("unexpected instructions:\n%s", hc.Instructions)
	}
	if len(hc.MCPServers) != 1 || hc.MCPServers["docs"].Command != "npx" {
		t.Fatalf("unexpected mcp servers: %+v", hc.MCPServers)
	}

	cleanup, err := MaterializeMCPConfig(dir, hc.MCPServers)
	if err != nil {
		t.Fatalf("MaterializeMCPConfig: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".mcp.json"))
	if err != nil || !strings.Contains(string(raw), `"mcpServers"`) {
		t.Fatalf("expected .mcp.json written, err=%v raw=%q", err, string(raw))
	}
	cleanup()
	if _, err := os.Stat(filepath.Join(dir, ".mcp.json")); !os.IsNotExist(err) {
		t.Fatalf("expected .mcp.json removed on cleanup")
	}
}

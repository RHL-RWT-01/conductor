package repo

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestGatherContextRanksExplicitAndLexicalMatches(t *testing.T) {
	dir := t.TempDir()
	mkdirTest(t, dir, "internal/github")
	mkdirTest(t, dir, "internal/billing")

	writeTestFile(t, dir, "internal/github/client.go", `package github
// RetryTransport retries 503 responses with exponential backoff.
func RetryTransport() {}
`)
	writeTestFile(t, dir, "internal/github/client_test.go", `package github
func TestRetryTransport() {}
`)
	writeTestFile(t, dir, "internal/billing/invoice.go", `package billing
func RenderInvoice() {}
`)

	// Also ensure ignored dirs do not pollute file tree.
	mkdirTest(t, dir, "node_modules/pkg")
	if err := os.WriteFile(filepath.Join(dir, "node_modules/pkg/index.js"), []byte("retry"), 0o644); err != nil {
		t.Fatalf("write ignored file: %v", err)
	}

	rc, err := GatherContext(context.Background(), dir, ContextOptions{
		Title:       "Add retry backoff in internal/github/client.go",
		Description: "Handle HTTP 503 errors with exponential backoff in RetryTransport",
	})
	if err != nil {
		t.Fatalf("GatherContext: %v", err)
	}

	if len(rc.FileTree) != 3 {
		t.Fatalf("expected 3 non-ignored files in tree, got %v", rc.FileTree)
	}
	if len(rc.RelevantFiles) == 0 {
		t.Fatal("expected relevant files to be discovered")
	}
	if rc.RelevantFiles[0].Path != "internal/github/client.go" {
		t.Fatalf("top ranked file = %q, want internal/github/client.go", rc.RelevantFiles[0].Path)
	}
}

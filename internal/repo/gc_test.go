package repo

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

type fakeRetentionStore struct {
	expired []domain.Workspace
	cleaned []string
}

func (f *fakeRetentionStore) ListExpiredWorkspaces(_ context.Context, _, _ time.Time) ([]domain.Workspace, error) {
	return f.expired, nil
}

func (f *fakeRetentionStore) UpdateWorkspaceStatus(_ context.Context, id string, status domain.WorkspaceStatus) error {
	if status == domain.WorkspaceCleaned {
		f.cleaned = append(f.cleaned, id)
	}
	return nil
}

func TestGarbageCollectorCleansExpiredWorkspaces(t *testing.T) {
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	wsPath := mgr.WorkspacePath("ws_old")
	if err := os.MkdirAll(wsPath, 0o755); err != nil {
		t.Fatalf("mkdir ws: %v", err)
	}
	writeTestFile(t, wsPath, "README.md", "stale")

	st := &fakeRetentionStore{
		expired: []domain.Workspace{
			{ID: "ws_old", Path: wsPath, Status: domain.WorkspaceFailed},
		},
	}

	gc := NewGarbageCollector(mgr, st, nil)
	n, err := gc.SweepOnce(context.Background(), time.Now().UTC())
	if err != nil || n != 1 {
		t.Fatalf("SweepOnce = (%d, %v), want (1, nil)", n, err)
	}
	if _, err := os.Stat(filepath.Dir(wsPath)); !os.IsNotExist(err) {
		t.Fatal("expected expired workspace directory to be removed")
	}
	if len(st.cleaned) != 1 || st.cleaned[0] != "ws_old" {
		t.Fatalf("cleaned IDs = %v, want [ws_old]", st.cleaned)
	}
}

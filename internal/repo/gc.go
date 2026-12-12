package repo

import (
	"context"
	"log/slog"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

// WorkspaceRetentionStore is the narrow store surface required by the workspace GC sweeper.
type WorkspaceRetentionStore interface {
	ListExpiredWorkspaces(ctx context.Context, readyCutoff, failedCutoff time.Time) ([]domain.Workspace, error)
	UpdateWorkspaceStatus(ctx context.Context, id string, status domain.WorkspaceStatus) error
}

// GarbageCollector removes abandoned or aged workspaces according to ADR-001 retention limits
// (24h for idle/ready workspaces, 7d for preserved failed workspaces).
type GarbageCollector struct {
	mgr             *Manager
	store           WorkspaceRetentionStore
	readyRetention  time.Duration
	failedRetention time.Duration
	logger          *slog.Logger
}

func NewGarbageCollector(mgr *Manager, st WorkspaceRetentionStore, logger *slog.Logger) *GarbageCollector {
	if logger == nil {
		logger = slog.Default()
	}
	return &GarbageCollector{
		mgr:             mgr,
		store:           st,
		readyRetention:  24 * time.Hour,
		failedRetention: 7 * 24 * time.Hour,
		logger:          logger,
	}
}

// SweepOnce finds expired workspaces, removes their directories safely, and marks them cleaned.
func (gc *GarbageCollector) SweepOnce(ctx context.Context, now time.Time) (int, error) {
	expired, err := gc.store.ListExpiredWorkspaces(
		ctx,
		now.Add(-gc.readyRetention),
		now.Add(-gc.failedRetention),
	)
	if err != nil {
		return 0, err
	}

	cleaned := 0
	for _, ws := range expired {
		if err := gc.mgr.CleanupWorkspace(ws.Path); err != nil {
			gc.logger.Warn("workspace GC failed", "workspace_id", ws.ID, "err", err)
			continue
		}
		if err := gc.store.UpdateWorkspaceStatus(ctx, ws.ID, domain.WorkspaceCleaned); err != nil {
			gc.logger.Warn("updating cleaned workspace status", "workspace_id", ws.ID, "err", err)
			continue
		}
		cleaned++
	}
	return cleaned, nil
}

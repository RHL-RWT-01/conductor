package engine

import (
	"context"
	"testing"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/store"
)

func TestPerRepoConcurrencyLimitAndPriorityScheduling(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	proj, _ := mem.EnsureDefaultProject(ctx)

	repoA, _ := mem.UpsertRepository(ctx, domain.Repository{
		ProjectID: proj.ID, Owner: "acme", Name: "alpha", FullName: "acme/alpha",
		CloneURL: "https://example.com/a.git", DefaultBranch: "main", MaxConcurrentTasks: 1,
	})
	repoB, _ := mem.UpsertRepository(ctx, domain.Repository{
		ProjectID: proj.ID, Owner: "acme", Name: "beta", FullName: "acme/beta",
		CloneURL: "https://example.com/b.git", DefaultBranch: "main", MaxConcurrentTasks: 1,
	})

	eng := New(mem)
	runA1, _ := eng.Enqueue(ctx, "job", nil, EnqueueOptions{RepositoryID: repoA.ID, Priority: 5})
	runA2, _ := eng.Enqueue(ctx, "job", nil, EnqueueOptions{RepositoryID: repoA.ID, Priority: 10})
	runB1, _ := eng.Enqueue(ctx, "job", nil, EnqueueOptions{RepositoryID: repoB.ID, Priority: 1})

	// First claim must pick highest priority (runA2, priority=10).
	claimed1, ok, err := mem.ClaimNextWorkflowRun(ctx, "worker-1", time.Minute)
	if err != nil || !ok || claimed1.ID != runA2.ID {
		t.Fatalf("claim #1 = (%q, %v, %v), want %q", claimed1.ID, ok, err, runA2.ID)
	}

	// Second claim while repoA is at its max_concurrent_tasks=1 MUST skip runA1 and claim repoB (runB1)!
	claimed2, ok, err := mem.ClaimNextWorkflowRun(ctx, "worker-2", time.Minute)
	if err != nil || !ok || claimed2.ID != runB1.ID {
		t.Fatalf("claim #2 = (%q, %v, %v), want %q (fairness across repos)", claimed2.ID, ok, err, runB1.ID)
	}

	// Third claim must find nothing claimable because both repos are at concurrency limit 1.
	_, ok, err = mem.ClaimNextWorkflowRun(ctx, "worker-3", time.Minute)
	if err != nil || ok {
		t.Fatalf("claim #3 should have respected backpressure, got ok=%v err=%v", ok, err)
	}

	// Once runA2 finishes, runA1 becomes claimable!
	_ = mem.CompleteWorkflowRun(ctx, runA2.ID, nil)
	claimed3, ok, err := mem.ClaimNextWorkflowRun(ctx, "worker-3", time.Minute)
	if err != nil || !ok || claimed3.ID != runA1.ID {
		t.Fatalf("claim #4 = (%q, %v, %v), want %q", claimed3.ID, ok, err, runA1.ID)
	}
}

package domain

import (
	"strings"
	"testing"
)

func TestNewID(t *testing.T) {
	id1 := NewID("repo")
	id2 := NewID("repo")

	if !strings.HasPrefix(id1, "repo_") {
		t.Fatalf("expected repo_ prefix, got %q", id1)
	}
	if id1 == id2 {
		t.Fatalf("expected unique IDs, got collision %q", id1)
	}
}

func TestCanTransitionTask(t *testing.T) {
	tests := []struct {
		name string
		from TaskStatus
		to   TaskStatus
		want bool
	}{
		{name: "queued to analyzing", from: TaskQueued, to: TaskAnalyzing, want: true},
		{name: "awaiting approval to implementing", from: TaskAwaitingPlanApproval, to: TaskImplementing, want: true},
		{name: "awaiting approval to rejected", from: TaskAwaitingPlanApproval, to: TaskRejected, want: true},
		{name: "verifying to repairing", from: TaskVerifying, to: TaskRepairing, want: true},
		{name: "verifying to needs_human", from: TaskVerifying, to: TaskNeedsHuman, want: true},
		{name: "queued cannot skip to pr_created", from: TaskQueued, to: TaskPRCreated, want: false},
		{name: "pr_created is terminal", from: TaskPRCreated, to: TaskImplementing, want: false},
		{name: "self transition disallowed", from: TaskVerifying, to: TaskVerifying, want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanTransitionTask(tc.from, tc.to); got != tc.want {
				t.Fatalf("CanTransitionTask(%q, %q) = %v, want %v", tc.from, tc.to, got, tc.want)
			}
		})
	}
}

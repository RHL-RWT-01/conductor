package engine

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/store"
)

func TestStepReplayAndRetryRecovery(t *testing.T) {
	mem := store.NewMemoryStore()
	eng := New(
		mem,
		WithBaseBackoff(10*time.Millisecond),
		WithPollInterval(10*time.Millisecond),
	)

	var step1Calls atomic.Int32
	var step2Calls atomic.Int32

	eng.Register("demo_retry", func(ctx context.Context, rc *RunContext) (any, error) {
		val, err := Step(ctx, rc, "step_one", func(_ context.Context) (string, error) {
			step1Calls.Add(1)
			return "from-step-1", nil
		})
		if err != nil {
			return nil, err
		}

		out, err := Step(ctx, rc, "step_two", func(_ context.Context) (string, error) {
			n := step2Calls.Add(1)
			if n == 1 {
				return "", errors.New("transient network blip")
			}
			return val + "+step-2", nil
		})
		if err != nil {
			return nil, err
		}
		return map[string]string{"result": out}, nil
	})

	run, err := eng.Enqueue(context.Background(), "demo_retry", map[string]string{"x": "1"}, EnqueueOptions{
		MaxAttempts: 3,
	})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	// Attempt 1: step_one succeeds, step_two fails -> scheduled for retry.
	processed, err := eng.ProcessOnce(context.Background())
	if err != nil || !processed {
		t.Fatalf("ProcessOnce #1 = (%v, %v)", processed, err)
	}
	mid, _ := mem.GetWorkflowRun(context.Background(), run.ID)
	if mid.Status != domain.WorkflowPending {
		t.Fatalf("status after transient failure = %q, want pending", mid.Status)
	}

	// Wait past backoff and run attempt 2: step_one MUST replay from cache without re-executing!
	time.Sleep(20 * time.Millisecond)
	processed, err = eng.ProcessOnce(context.Background())
	if err != nil || !processed {
		t.Fatalf("ProcessOnce #2 = (%v, %v)", processed, err)
	}

	final, _ := mem.GetWorkflowRun(context.Background(), run.ID)
	if final.Status != domain.WorkflowCompleted {
		t.Fatalf("final status = %q, want completed (err=%q)", final.Status, final.ErrorMessage)
	}
	if step1Calls.Load() != 1 {
		t.Fatalf("step_one executed %d times, want 1 (should have replayed)", step1Calls.Load())
	}
	if step2Calls.Load() != 2 {
		t.Fatalf("step_two executed %d times, want 2", step2Calls.Load())
	}
}

func TestPauseAndResumeWithSignal(t *testing.T) {
	mem := store.NewMemoryStore()
	eng := New(mem)

	type planDecision struct {
		Approved bool   `json:"approved"`
		Comment  string `json:"comment"`
	}

	var planCalls atomic.Int32
	eng.Register("plan_approval_demo", func(ctx context.Context, rc *RunContext) (any, error) {
		plan, err := Step(ctx, rc, "generate_plan", func(_ context.Context) (string, error) {
			planCalls.Add(1)
			return "plan-v1", nil
		})
		if err != nil {
			return nil, err
		}

		decision, err := AwaitSignal[planDecision](ctx, rc, "plan_decision")
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"plan":     plan,
			"approved": decision.Approved,
			"comment":  decision.Comment,
		}, nil
	})

	run, err := eng.Enqueue(context.Background(), "plan_approval_demo", nil, EnqueueOptions{})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	// Run until it pauses waiting for human approval.
	if _, err := eng.ProcessOnce(context.Background()); err != nil {
		t.Fatalf("ProcessOnce #1: %v", err)
	}
	paused, _ := mem.GetWorkflowRun(context.Background(), run.ID)
	if paused.Status != domain.WorkflowWaitingSignal {
		t.Fatalf("status = %q, want waiting_signal", paused.Status)
	}

	// Send human approval signal; this wakes the run back to pending.
	payload, _ := json.Marshal(planDecision{Approved: true, Comment: "LGTM"})
	if err := mem.SendWorkflowSignal(context.Background(), run.ID, "plan_decision", payload); err != nil {
		t.Fatalf("SendWorkflowSignal: %v", err)
	}

	if _, err := eng.ProcessOnce(context.Background()); err != nil {
		t.Fatalf("ProcessOnce #2: %v", err)
	}

	done, _ := mem.GetWorkflowRun(context.Background(), run.ID)
	if done.Status != domain.WorkflowCompleted {
		t.Fatalf("final status = %q, want completed (err=%q)", done.Status, done.ErrorMessage)
	}
	if planCalls.Load() != 1 {
		t.Fatalf("generate_plan ran %d times, want 1", planCalls.Load())
	}
}

func TestCancellationViaHeartbeat(t *testing.T) {
	mem := store.NewMemoryStore()
	eng := New(
		mem,
		WithLeaseDuration(90*time.Millisecond),
		WithPollInterval(10*time.Millisecond),
	)

	started := make(chan struct{})
	eng.Register("long_task", func(ctx context.Context, _ *RunContext) (any, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	})

	run, err := eng.Enqueue(context.Background(), "long_task", nil, EnqueueOptions{})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	done := make(chan struct{})
	go func() {
		_, _ = eng.ProcessOnce(context.Background())
		close(done)
	}()

	<-started
	if err := mem.RequestCancelWorkflowRun(context.Background(), run.ID); err != nil {
		t.Fatalf("RequestCancelWorkflowRun: %v", err)
	}

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for cancelled workflow to exit")
	}

	final, _ := mem.GetWorkflowRun(context.Background(), run.ID)
	if final.Status != domain.WorkflowCancelled {
		t.Fatalf("status = %q, want cancelled", final.Status)
	}
}

func TestPermanentErrorSkipsRetries(t *testing.T) {
	mem := store.NewMemoryStore()
	eng := New(mem)

	eng.Register("bad_input", func(_ context.Context, _ *RunContext) (any, error) {
		return nil, Permanent(errors.New("invalid slug"))
	})

	run, _ := eng.Enqueue(context.Background(), "bad_input", nil, EnqueueOptions{MaxAttempts: 5})
	_, _ = eng.ProcessOnce(context.Background())

	final, _ := mem.GetWorkflowRun(context.Background(), run.ID)
	if final.Status != domain.WorkflowFailed {
		t.Fatalf("status = %q, want failed", final.Status)
	}
	if final.Attempt != 1 {
		t.Fatalf("attempts = %d, want 1", final.Attempt)
	}
}

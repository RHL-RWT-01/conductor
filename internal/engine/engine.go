package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/store"
)

const (
	defaultPollInterval  = 500 * time.Millisecond
	defaultLeaseDuration = 30 * time.Second
	defaultBaseBackoff   = 2 * time.Second
	defaultMaxBackoff    = 2 * time.Minute
	defaultMaxAttempts   = 3
)

// Handler executes a workflow run and returns a JSON-serializable output value.
type Handler func(ctx context.Context, rc *RunContext) (any, error)

// permanentError marks a failure that should not be retried.
type permanentError struct {
	err error
}

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

// Permanent wraps err to signal that the workflow should fail immediately without retrying.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanentError{err: err}
}

type waitingSignalError struct {
	stepName string
}

func (e waitingSignalError) Error() string {
	return fmt.Sprintf("waiting for signal at %s", e.stepName)
}

// RunContext carries the active WorkflowRun and store for durable step checkpointing.
type RunContext struct {
	Run   domain.WorkflowRun
	store store.WorkflowStore
}

// DecodeInput unmarshals the workflow run's JSON input into dst.
func (rc *RunContext) DecodeInput(dst any) error {
	if len(rc.Run.InputJSON) == 0 {
		return nil
	}
	if err := json.Unmarshal(rc.Run.InputJSON, dst); err != nil {
		return fmt.Errorf("decoding workflow input: %w", err)
	}
	return nil
}

// Step executes fn durably. If stepName already completed for this workflow run,
// its persisted JSON result is replayed without re-running fn.
func Step[T any](
	ctx context.Context,
	rc *RunContext,
	stepName string,
	fn func(context.Context) (T, error),
) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}

	existing, err := rc.store.GetWorkflowStep(ctx, rc.Run.ID, stepName)
	if err == nil && existing.Status == domain.WorkflowStepCompleted {
		var cached T
		if len(existing.OutputJSON) > 0 {
			if err := json.Unmarshal(existing.OutputJSON, &cached); err != nil {
				return zero, Permanent(fmt.Errorf("decoding cached step %q output: %w", stepName, err))
			}
		}
		return cached, nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return zero, fmt.Errorf("checking step %q checkpoint: %w", stepName, err)
	}

	if _, err := rc.store.RecordWorkflowStepStart(ctx, rc.Run.ID, stepName); err != nil {
		return zero, fmt.Errorf("recording start of step %q: %w", stepName, err)
	}

	result, fnErr := fn(ctx)
	if fnErr != nil {
		var waitErr waitingSignalError
		if !errors.As(fnErr, &waitErr) {
			// Use a detached short context so step failure is recorded even if ctx was cancelled.
			recCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = rc.store.RecordWorkflowStepFailed(recCtx, rc.Run.ID, stepName, fnErr.Error())
		}
		return zero, fnErr
	}

	encoded, err := json.Marshal(result)
	if err != nil {
		return zero, Permanent(fmt.Errorf("encoding step %q output: %w", stepName, err))
	}
	if err := rc.store.RecordWorkflowStepComplete(ctx, rc.Run.ID, stepName, encoded); err != nil {
		return zero, fmt.Errorf("persisting step %q completion: %w", stepName, err)
	}

	return result, nil
}

// AwaitSignal durably waits for a named signal. If the signal has not arrived yet,
// the run pauses in status waiting_signal (holding zero worker resources) until SendSignal wakes it.
func AwaitSignal[T any](ctx context.Context, rc *RunContext, signalName string) (T, error) {
	stepName := "signal:" + signalName
	return Step(ctx, rc, stepName, func(ctx context.Context) (T, error) {
		var zero T
		sig, ok, err := rc.store.ConsumeWorkflowSignal(ctx, rc.Run.ID, signalName)
		if err != nil {
			return zero, err
		}
		if !ok {
			return zero, waitingSignalError{stepName: stepName}
		}
		var payload T
		if len(sig.PayloadJSON) > 0 {
			if err := json.Unmarshal(sig.PayloadJSON, &payload); err != nil {
				return zero, Permanent(fmt.Errorf("decoding signal %q payload: %w", signalName, err))
			}
		}
		return payload, nil
	})
}

// Engine schedules, claims, executes, heartbeats, retries, pauses, and cancels durable workflows.
type Engine struct {
	store          store.WorkflowStore
	handlers       map[string]Handler
	mu             sync.RWMutex
	workerID       string
	pollInterval   time.Duration
	leaseDuration  time.Duration
	baseBackoff    time.Duration
	maxConcurrency int
	logger         *slog.Logger
}

type Option func(*Engine)

func WithWorkerID(id string) Option {
	return func(e *Engine) { e.workerID = id }
}

func WithPollInterval(d time.Duration) Option {
	return func(e *Engine) { e.pollInterval = d }
}

func WithLeaseDuration(d time.Duration) Option {
	return func(e *Engine) { e.leaseDuration = d }
}

func WithBaseBackoff(d time.Duration) Option {
	return func(e *Engine) { e.baseBackoff = d }
}

func WithMaxConcurrency(n int) Option {
	return func(e *Engine) {
		if n > 0 {
			e.maxConcurrency = n
		}
	}
}

func WithLogger(logger *slog.Logger) Option {
	return func(e *Engine) { e.logger = logger }
}

func New(st store.WorkflowStore, opts ...Option) *Engine {
	e := &Engine{
		store:          st,
		handlers:       map[string]Handler{},
		workerID:       domain.NewID("worker"),
		pollInterval:   defaultPollInterval,
		leaseDuration:  defaultLeaseDuration,
		baseBackoff:    defaultBaseBackoff,
		maxConcurrency: 1,
		logger:         slog.Default(),
	}
	for _, opt := range opts {
		opt(e)
	}
	return e
}

// Register binds a workflow kind name to its execution handler.
func (e *Engine) Register(kind string, handler Handler) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.handlers[kind] = handler
}

type EnqueueOptions struct {
	ID           string
	RepositoryID string
	TaskID       string
	Priority     int
	MaxAttempts  int
}

// Enqueue persists a new pending WorkflowRun ready to be claimed by any worker.
func (e *Engine) Enqueue(
	ctx context.Context,
	kind string,
	input any,
	opts EnqueueOptions,
) (domain.WorkflowRun, error) {
	inputJSON, err := json.Marshal(input)
	if err != nil {
		return domain.WorkflowRun{}, fmt.Errorf("marshaling workflow input: %w", err)
	}
	maxAttempts := opts.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = defaultMaxAttempts
	}

	return e.store.EnqueueWorkflowRun(ctx, domain.WorkflowRun{
		ID:           opts.ID,
		Kind:         kind,
		RepositoryID: opts.RepositoryID,
		TaskID:       opts.TaskID,
		Status:       domain.WorkflowPending,
		Priority:     opts.Priority,
		InputJSON:    inputJSON,
		MaxAttempts:  maxAttempts,
		NextRunAt:    time.Now().UTC(),
	})
}

// Run starts the worker polling loop until ctx is cancelled, then waits for in-flight runs to exit.
func (e *Engine) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	for i := range e.maxConcurrency {
		wg.Add(1)
		go func(slot int) {
			defer wg.Done()
			e.workerLoop(ctx, slot)
		}(i)
	}
	<-ctx.Done()
	wg.Wait()
	return nil
}

func (e *Engine) workerLoop(ctx context.Context, slot int) {
	for {
		if ctx.Err() != nil {
			return
		}
		processed, err := e.ProcessOnce(ctx)
		if err != nil && ctx.Err() == nil {
			e.logger.Error("workflow engine poll error", "slot", slot, "err", err)
		}
		if processed {
			continue
		}

		timer := time.NewTimer(e.pollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// ProcessOnce attempts to claim and execute a single ready workflow run.
func (e *Engine) ProcessOnce(ctx context.Context) (bool, error) {
	run, ok, err := e.store.ClaimNextWorkflowRun(ctx, e.workerID, e.leaseDuration)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}

	e.executeRun(ctx, run)
	return true, nil
}

func (e *Engine) executeRun(parentCtx context.Context, run domain.WorkflowRun) {
	e.mu.RLock()
	handler, ok := e.handlers[run.Kind]
	e.mu.RUnlock()

	if !ok {
		_ = e.store.FailWorkflowRun(
			context.Background(),
			run.ID,
			fmt.Sprintf("no workflow handler registered for kind %q", run.Kind),
			nil,
		)
		return
	}

	if run.CancelRequested {
		_ = e.store.MarkWorkflowRunCancelled(context.Background(), run.ID)
		return
	}

	runCtx, cancelRun := context.WithCancel(parentCtx)
	defer cancelRun()

	stopHeartbeat := e.startHeartbeat(runCtx, cancelRun, run.ID)
	defer stopHeartbeat()

	rc := &RunContext{
		Run:   run,
		store: e.store,
	}

	output, err := handler(runCtx, rc)
	finishCtx, cancelFinish := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelFinish()

	if err == nil {
		var outJSON []byte
		if output != nil {
			var marshalErr error
			outJSON, marshalErr = json.Marshal(output)
			if marshalErr != nil {
				_ = e.store.FailWorkflowRun(finishCtx, run.ID, fmt.Sprintf("encoding output: %v", marshalErr), nil)
				return
			}
		}
		if completeErr := e.store.CompleteWorkflowRun(finishCtx, run.ID, outJSON); completeErr != nil {
			e.logger.Error("completing workflow run", "run_id", run.ID, "err", completeErr)
		}
		return
	}

	var waitErr waitingSignalError
	if errors.As(err, &waitErr) {
		if pauseErr := e.store.PauseWorkflowRun(finishCtx, run.ID, waitErr.stepName); pauseErr != nil {
			e.logger.Error("pausing workflow run", "run_id", run.ID, "err", pauseErr)
		}
		return
	}

	// Distinguish user cancellation from worker shutdown.
	latest, getErr := e.store.GetWorkflowRun(finishCtx, run.ID)
	if getErr == nil && latest.CancelRequested {
		_ = e.store.MarkWorkflowRunCancelled(finishCtx, run.ID)
		return
	}
	if parentCtx.Err() != nil {
		// Worker shutting down gracefully: release run back to pending immediately for another worker.
		now := time.Now().UTC()
		_ = e.store.FailWorkflowRun(finishCtx, run.ID, "worker shutdown interrupted run", &now)
		return
	}

	var permErr permanentError
	isPermanent := errors.As(err, &permErr)
	if !isPermanent && run.Attempt < run.MaxAttempts {
		retryAt := time.Now().UTC().Add(e.backoffForAttempt(run.Attempt))
		e.logger.Warn("workflow run failed; scheduling retry",
			"run_id", run.ID,
			"kind", run.Kind,
			"attempt", run.Attempt,
			"retry_at", retryAt,
			"err", err,
		)
		_ = e.store.FailWorkflowRun(finishCtx, run.ID, err.Error(), &retryAt)
		return
	}

	e.logger.Error("workflow run failed permanently",
		"run_id", run.ID,
		"kind", run.Kind,
		"attempt", run.Attempt,
		"err", err,
	)
	_ = e.store.FailWorkflowRun(finishCtx, run.ID, err.Error(), nil)
}

func (e *Engine) startHeartbeat(
	runCtx context.Context,
	cancelRun context.CancelFunc,
	runID string,
) func() {
	interval := e.leaseDuration / 3
	if interval < 25*time.Millisecond {
		interval = 25 * time.Millisecond
	}

	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-done:
				return
			case <-runCtx.Done():
				return
			case <-ticker.C:
				hbCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				cancelReq, err := e.store.HeartbeatWorkflowRun(hbCtx, runID, e.workerID, e.leaseDuration)
				cancel()
				if err == nil && cancelReq {
					cancelRun()
					return
				}
			}
		}
	}()

	return func() {
		close(done)
		wg.Wait()
	}
}

func (e *Engine) backoffForAttempt(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := e.baseBackoff
	for range attempt - 1 {
		delay *= 2
		if delay >= defaultMaxBackoff {
			return defaultMaxBackoff
		}
	}
	return delay
}

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/github"
	"github.com/rahul-rawat/engineering-factory/internal/store"
	"github.com/rahul-rawat/engineering-factory/internal/workflow"
)

type createTaskRequest struct {
	RepositoryID  string              `json:"repository_id,omitempty"`
	Repo          string              `json:"repo,omitempty"`
	IssueNumber   int                 `json:"issue_number,omitempty"`
	PRNumber      int                 `json:"pr_number,omitempty"`
	BranchName    string              `json:"branch_name,omitempty"`
	Title         string              `json:"title,omitempty"`
	Description   string              `json:"description,omitempty"`
	Priority      int                 `json:"priority,omitempty"`
	AutonomyMode  domain.AutonomyMode `json:"autonomy_mode,omitempty"`
	AgentProvider string              `json:"agent_provider,omitempty"`
	AgentModel    string              `json:"agent_model,omitempty"`
	PlannerModel  string              `json:"planner_model,omitempty"`
	ReviewerModel string              `json:"reviewer_model,omitempty"`
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var req createTaskRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON body: %v", err))
		return
	}

	if req.IssueNumber <= 0 && strings.TrimSpace(req.Title) == "" {
		writeError(w, http.StatusBadRequest, "either issue_number or title is required")
		return
	}

	var repository domain.Repository
	var err error
	switch {
	case strings.TrimSpace(req.RepositoryID) != "":
		repository, err = s.store.GetRepository(r.Context(), strings.TrimSpace(req.RepositoryID))
	case strings.TrimSpace(req.Repo) != "":
		owner, name, parseErr := github.ParseRepoSlug(req.Repo)
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, parseErr.Error())
			return
		}
		repository, err = s.store.GetRepositoryBySlug(r.Context(), owner+"/"+name)
	default:
		writeError(w, http.StatusBadRequest, "either repository_id or repo (owner/name) is required")
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "repository not found; onboard the repository first")
		return
	}
	if err != nil {
		s.logger.Error("looking up repository for task", "err", err)
		writeError(w, http.StatusInternalServerError, "failed to load repository")
		return
	}

	title := strings.TrimSpace(req.Title)
	if title == "" && req.IssueNumber > 0 {
		title = fmt.Sprintf("GitHub Issue #%d", req.IssueNumber)
	}

	maxRepairs := repository.DefaultMaxRepairs
	if maxRepairs <= 0 {
		maxRepairs = 2
	}

	autonomy := req.AutonomyMode
	if autonomy != domain.AutonomyAutoDraftPR {
		autonomy = domain.AutonomyRequirePlanApproval
	}

	agentProvider := strings.TrimSpace(req.AgentProvider)
	if agentProvider == "" {
		agentProvider = repository.DefaultAgentProvider
	}
	agentModel := strings.TrimSpace(req.AgentModel)
	if agentModel == "" {
		agentModel = repository.DefaultAgentModel
	}
	plannerModel := strings.TrimSpace(req.PlannerModel)
	if plannerModel == "" {
		plannerModel = repository.DefaultPlannerModel
	}
	reviewerModel := strings.TrimSpace(req.ReviewerModel)
	if reviewerModel == "" {
		reviewerModel = repository.DefaultReviewerModel
	}

	task, err := s.store.CreateTask(r.Context(), domain.Task{
		RepositoryID:      repository.ID,
		PRNumber:          req.PRNumber,
		BranchName:        strings.TrimSpace(req.BranchName),
		Title:             title,
		Description:       strings.TrimSpace(req.Description),
		Status:            domain.TaskQueued,
		AutonomyMode:      autonomy,
		AgentProvider:     agentProvider,
		AgentModel:        agentModel,
		PlannerModel:      plannerModel,
		ReviewerModel:     reviewerModel,
		Priority:          req.Priority,
		MaxRepairAttempts: maxRepairs,
	})
	if err != nil {
		s.logger.Error("creating task", "err", err)
		writeError(w, http.StatusInternalServerError, "failed to create task")
		return
	}

	run, err := s.engine.Enqueue(
		r.Context(),
		workflow.KindTaskPipeline,
		workflow.TaskPipelineInput{
			TaskID:      task.ID,
			IssueNumber: req.IssueNumber,
		},
		engine.EnqueueOptions{
			RepositoryID: repository.ID,
			TaskID:       task.ID,
			Priority:     req.Priority,
			MaxAttempts:  3,
		},
	)
	if err != nil {
		s.logger.Error("enqueueing task pipeline workflow", "task_id", task.ID, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue task workflow")
		return
	}

	if err := s.store.AttachTaskWorkflowRun(r.Context(), task.ID, run.ID); err == nil {
		task.WorkflowRunID = run.ID
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"task":            task,
		"workflow_run_id": run.ID,
	})
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	tasks, err := s.store.ListTasks(r.Context(), store.TaskFilter{
		RepositoryID: strings.TrimSpace(q.Get("repository_id")),
		Status:       domain.TaskStatus(strings.TrimSpace(q.Get("status"))),
		Limit:        50,
	})
	if err != nil {
		s.logger.Error("listing tasks", "err", err)
		writeError(w, http.StatusInternalServerError, "failed to list tasks")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	task, err := s.store.GetTask(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	if err != nil {
		s.logger.Error("getting task", "id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to fetch task")
		return
	}

	resp := map[string]any{"task": task}
	if plan, planErr := s.store.GetLatestImplementationPlan(r.Context(), task.ID); planErr == nil {
		resp["plan"] = plan
	}
	if task.WorkflowRunID != "" {
		if wf, wfErr := s.store.GetWorkflowRun(r.Context(), task.WorkflowRunID); wfErr == nil {
			resp["workflow"] = wf
		}
	}
	if rev, revErr := s.store.GetLatestReviewByTask(r.Context(), task.ID); revErr == nil {
		resp["review"] = rev
	}
	if pr, prErr := s.store.GetPullRequestByTask(r.Context(), task.ID); prErr == nil {
		resp["pull_request"] = pr
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGetTaskRuns(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.store.GetTask(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	agentRuns, err := s.store.ListAgentRunsByTask(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list agent runs")
		return
	}
	verifyRuns, err := s.store.ListVerificationRunsByTask(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list verification runs")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agent_runs":        agentRuns,
		"verification_runs": verifyRuns,
	})
}

func (s *Server) handleGetTaskReview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rev, err := s.store.GetLatestReviewByTask(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no review found for task")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch review")
		return
	}
	writeJSON(w, http.StatusOK, rev)
}

func (s *Server) handleGetTaskPR(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	pr, err := s.store.GetPullRequestByTask(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no pull request found for task")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch pull request")
		return
	}
	writeJSON(w, http.StatusOK, pr)
}

func (s *Server) handleGetTaskPlan(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	plan, err := s.store.GetLatestImplementationPlan(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no implementation plan found for task")
		return
	}
	if err != nil {
		s.logger.Error("getting task plan", "task_id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to fetch implementation plan")
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

type planDecisionRequest struct {
	Reviewer string `json:"reviewer,omitempty"`
	Comment  string `json:"comment,omitempty"`
}

func (s *Server) handleApproveTaskPlan(w http.ResponseWriter, r *http.Request) {
	s.handlePlanDecision(w, r, true)
}

func (s *Server) handleRejectTaskPlan(w http.ResponseWriter, r *http.Request) {
	s.handlePlanDecision(w, r, false)
}

func (s *Server) handlePlanDecision(w http.ResponseWriter, r *http.Request, approved bool) {
	id := r.PathValue("id")

	var req planDecisionRequest
	if r.Body != nil {
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&req)
		if err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON body: %v", err))
			return
		}
	}

	task, err := s.store.GetTask(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	if err != nil {
		s.logger.Error("loading task for plan decision", "task_id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to load task")
		return
	}
	if task.Status != domain.TaskAwaitingPlanApproval {
		writeError(
			w,
			http.StatusConflict,
			fmt.Sprintf("task is in status %q, expected %q", task.Status, domain.TaskAwaitingPlanApproval),
		)
		return
	}
	if task.WorkflowRunID == "" {
		writeError(w, http.StatusConflict, "task has no attached workflow run")
		return
	}

	decision := domain.PlanDecision{
		Approved: approved,
		Reviewer: strings.TrimSpace(req.Reviewer),
		Comment:  strings.TrimSpace(req.Comment),
	}
	payload, err := json.Marshal(decision)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encode decision")
		return
	}

	if err := s.store.SendWorkflowSignal(
		r.Context(),
		task.WorkflowRunID,
		workflow.SignalPlanDecision,
		payload,
	); err != nil {
		s.logger.Error("sending plan decision signal", "task_id", task.ID, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to deliver plan decision signal")
		return
	}

	action := "rejected"
	if approved {
		action = "approved"
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"task_id":         task.ID,
		"workflow_run_id": task.WorkflowRunID,
		"decision":        action,
	})
}

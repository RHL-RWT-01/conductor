package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/repo"
	"github.com/rahul-rawat/engineering-factory/internal/sandbox"
	"github.com/rahul-rawat/engineering-factory/internal/store"
	"github.com/rahul-rawat/engineering-factory/internal/verify"
)

const KindRepoOnboarding = "repo_onboarding"

type OnboardRepositoryInput struct {
	Owner          string                     `json:"owner"`
	Name           string                     `json:"name"`
	SkipBaseline   bool                       `json:"skip_baseline"`
	OverrideConfig *domain.RepoOverrideConfig `json:"override_config,omitempty"`
}

type OnboardRepositoryResult struct {
	RepositoryID     string                        `json:"repository_id"`
	FullName         string                        `json:"full_name"`
	OnboardingStatus domain.OnboardingStatus       `json:"onboarding_status"`
	BaselineStatus   domain.BaselineStatus         `json:"baseline_status"`
	Profile          *contracts.RepoProfile        `json:"profile,omitempty"`
	BaselineReport   *contracts.VerificationReport `json:"baseline_report,omitempty"`
}

// OnboardingHandler executes Stage 1 repository onboarding durably on internal/engine.
type OnboardingHandler struct {
	Store    store.Store
	GitHub   contracts.GitHubClient
	RepoMgr  *repo.Manager
	Verifier *verify.Runner
}

type checkoutStepOutput struct {
	MirrorPath    string `json:"mirror_path"`
	WorkspaceID   string `json:"workspace_id"`
	WorkspacePath string `json:"workspace_path"`
	HeadSHA       string `json:"head_sha"`
}

// Register binds the repository onboarding workflow handler to the engine.
func (h *OnboardingHandler) Register(eng *engine.Engine) {
	eng.Register(KindRepoOnboarding, h.Run)
}

func (h *OnboardingHandler) Run(ctx context.Context, rc *engine.RunContext) (any, error) {
	var input OnboardRepositoryInput
	if err := rc.DecodeInput(&input); err != nil {
		return nil, engine.Permanent(err)
	}
	if input.Owner == "" || input.Name == "" {
		return nil, engine.Permanent(fmt.Errorf("owner and name are required"))
	}

	registered, err := engine.Step(ctx, rc, "fetch_and_register_repo", func(ctx context.Context) (domain.Repository, error) {
		return h.fetchAndRegisterRepo(ctx, input)
	})
	if err != nil {
		return nil, err
	}

	wsCheckout, err := engine.Step(ctx, rc, "sync_and_checkout_repo", func(ctx context.Context) (checkoutStepOutput, error) {
		return h.syncAndCheckoutRepo(ctx, rc.Run.ID, registered)
	})
	if err != nil {
		h.markRepoFailed(registered.ID)
		return nil, err
	}

	preserveWorkspace := false
	completedOK := false
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if preserveWorkspace || !completedOK {
			_ = h.Store.UpdateWorkspaceStatus(cleanupCtx, wsCheckout.WorkspaceID, domain.WorkspaceFailed)
			return
		}
		if cleanupErr := h.RepoMgr.CleanupWorkspace(wsCheckout.WorkspacePath); cleanupErr == nil {
			_ = h.Store.UpdateWorkspaceStatus(cleanupCtx, wsCheckout.WorkspaceID, domain.WorkspaceCleaned)
		}
	}()

	profile, err := engine.Step(ctx, rc, "inspect_repository", func(ctx context.Context) (contracts.RepoProfile, error) {
		return h.inspectRepository(ctx, rc.Run.ID, registered, wsCheckout)
	})
	if err != nil {
		h.markRepoFailed(registered.ID)
		return nil, err
	}

	baselineStatus := domain.BaselineNotRun
	var baselineReport *contracts.VerificationReport

	if !input.SkipBaseline {
		report, err := engine.Step(ctx, rc, "run_baseline_verification", func(ctx context.Context) (contracts.VerificationReport, error) {
			return h.runBaselineVerification(ctx, rc.Run.ID, registered.ID, wsCheckout, profile)
		})
		if err != nil {
			h.markRepoFailed(registered.ID)
			return nil, err
		}

		baselineReport = &report
		switch report.Status {
		case contracts.VerificationStatusPassed:
			baselineStatus = domain.BaselinePassed
		case contracts.VerificationStatusFailed:
			baselineStatus = domain.BaselineFailed
			preserveWorkspace = true
		default:
			baselineStatus = domain.BaselineError
			preserveWorkspace = true
		}
	}

	_, err = engine.Step(ctx, rc, "finalize_onboarding", func(ctx context.Context) (bool, error) {
		now := time.Now().UTC()
		_, err := h.Store.UpdateRepositoryOnboarding(ctx, store.RepositoryOnboardingUpdate{
			RepositoryID:     registered.ID,
			MirrorPath:       wsCheckout.MirrorPath,
			OnboardingStatus: domain.OnboardingCompleted,
			BaselineStatus:   baselineStatus,
			Profile:          &profile,
			LastOnboardedAt:  &now,
		})
		return true, err
	})
	if err != nil {
		return nil, err
	}

	completedOK = true
	return OnboardRepositoryResult{
		RepositoryID:     registered.ID,
		FullName:         registered.FullName,
		OnboardingStatus: domain.OnboardingCompleted,
		BaselineStatus:   baselineStatus,
		Profile:          &profile,
		BaselineReport:   baselineReport,
	}, nil
}

func (h *OnboardingHandler) fetchAndRegisterRepo(
	ctx context.Context,
	input OnboardRepositoryInput,
) (domain.Repository, error) {
	proj, err := h.Store.EnsureDefaultProject(ctx)
	if err != nil {
		return domain.Repository{}, err
	}

	ghRepo, err := h.GitHub.GetRepository(ctx, input.Owner, input.Name)
	if err != nil {
		return domain.Repository{}, fmt.Errorf("fetching GitHub repository %s/%s: %w", input.Owner, input.Name, err)
	}

	return h.Store.UpsertRepository(ctx, domain.Repository{
		ProjectID:        proj.ID,
		Owner:            ghRepo.Owner,
		Name:             ghRepo.Name,
		FullName:         ghRepo.FullName,
		CloneURL:         ghRepo.CloneURL,
		DefaultBranch:    ghRepo.DefaultBranch,
		OnboardingStatus: domain.OnboardingRunning,
		OverrideConfig:   input.OverrideConfig,
	})
}

func (h *OnboardingHandler) syncAndCheckoutRepo(
	ctx context.Context,
	workflowRunID string,
	registered domain.Repository,
) (checkoutStepOutput, error) {
	token, err := h.GitHub.GetCloneToken(ctx, registered.Owner, registered.Name)
	if err != nil {
		return checkoutStepOutput{}, fmt.Errorf("resolving clone token: %w", err)
	}

	mirrorPath, err := h.RepoMgr.SyncMirror(ctx, registered.ID, registered.CloneURL, token)
	if err != nil {
		return checkoutStepOutput{}, err
	}

	wsID := domain.NewID("ws")
	checkedOut, err := h.RepoMgr.CheckoutWorkspace(ctx, repo.CheckoutOptions{
		MirrorPath:    mirrorPath,
		WorkspaceID:   wsID,
		DefaultBranch: registered.DefaultBranch,
	})
	if err != nil {
		return checkoutStepOutput{}, err
	}

	_, err = h.Store.CreateWorkspace(ctx, domain.Workspace{
		ID:            wsID,
		RepositoryID:  registered.ID,
		WorkflowRunID: workflowRunID,
		Path:          checkedOut.WorkspacePath,
		BranchName:    registered.DefaultBranch,
		BaseSHA:       checkedOut.HeadSHA,
		Status:        domain.WorkspaceReady,
	})
	if err != nil {
		return checkoutStepOutput{}, fmt.Errorf("recording workspace: %w", err)
	}

	return checkoutStepOutput{
		MirrorPath:    mirrorPath,
		WorkspaceID:   wsID,
		WorkspacePath: checkedOut.WorkspacePath,
		HeadSHA:       checkedOut.HeadSHA,
	}, nil
}

func (h *OnboardingHandler) inspectRepository(
	ctx context.Context,
	workflowRunID string,
	registered domain.Repository,
	ws checkoutStepOutput,
) (contracts.RepoProfile, error) {
	profile, err := repo.DetectProfile(ctx, ws.WorkspacePath, repo.DetectOptions{
		DefaultBranch:  registered.DefaultBranch,
		HeadSHA:        ws.HeadSHA,
		OverrideConfig: registered.OverrideConfig,
	})
	if err != nil {
		return contracts.RepoProfile{}, err
	}

	profileJSON, err := json.Marshal(profile)
	if err != nil {
		return contracts.RepoProfile{}, fmt.Errorf("marshaling repo profile artifact: %w", err)
	}
	_, err = h.Store.CreateArtifact(ctx, domain.Artifact{
		RepositoryID:  registered.ID,
		WorkflowRunID: workflowRunID,
		Kind:          "repo_profile",
		SchemaVersion: contracts.SchemaRepoProfileV1,
		ContentType:   "application/json",
		ContentJSON:   profileJSON,
	})
	if err != nil {
		return contracts.RepoProfile{}, fmt.Errorf("persisting repo profile artifact: %w", err)
	}
	return profile, nil
}

func (h *OnboardingHandler) runBaselineVerification(
	ctx context.Context,
	workflowRunID string,
	repoID string,
	ws checkoutStepOutput,
	profile contracts.RepoProfile,
) (contracts.VerificationReport, error) {
	report, err := h.Verifier.Run(ctx, verify.RunRequest{
		ArtifactPrefix: fmt.Sprintf("onboarding/%s/%s", repoID, workflowRunID),
		WorkspaceDir:   ws.WorkspacePath,
		HeadSHA:        ws.HeadSHA,
		Profile:        profile,
		Limits:         sandbox.DefaultLimits(),
	})
	if err != nil {
		return contracts.VerificationReport{}, err
	}

	_, err = h.Store.UpsertVerificationRun(ctx, domain.VerificationRun{
		IdempotencyKey: fmt.Sprintf("%s:baseline:1", workflowRunID),
		RepositoryID:   repoID,
		WorkflowRunID:  workflowRunID,
		Kind:           "baseline",
		Status:         report.Status,
		HeadSHA:        ws.HeadSHA,
		Report:         report,
	})
	if err != nil {
		return contracts.VerificationReport{}, fmt.Errorf("persisting baseline verification run: %w", err)
	}
	return report, nil
}

func (h *OnboardingHandler) markRepoFailed(repoID string) {
	if repoID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = h.Store.UpdateRepositoryOnboarding(ctx, store.RepositoryOnboardingUpdate{
		RepositoryID:     repoID,
		OnboardingStatus: domain.OnboardingFailed,
	})
}

package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/agent"
	"github.com/rahul-rawat/engineering-factory/internal/artifacts"
	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/github"
	"github.com/rahul-rawat/engineering-factory/internal/notify"
	"github.com/rahul-rawat/engineering-factory/internal/planning"
	"github.com/rahul-rawat/engineering-factory/internal/proxy"
	"github.com/rahul-rawat/engineering-factory/internal/repo"
	"github.com/rahul-rawat/engineering-factory/internal/review"
	"github.com/rahul-rawat/engineering-factory/internal/sandbox"
	"github.com/rahul-rawat/engineering-factory/internal/store"
	"github.com/rahul-rawat/engineering-factory/internal/triggers"
	"github.com/rahul-rawat/engineering-factory/internal/verify"
	"github.com/rahul-rawat/engineering-factory/internal/workflow"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	dbURL := envOrDefault("DATABASE_URL", "postgres://factory:factory_dev_password@localhost:5432/factory?sslmode=disable")
	dataDir := envOrDefault("FACTORY_DATA_DIR", "./data")
	concurrency := envIntOrDefault("FACTORY_WORKER_CONCURRENCY", 1)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pgStore, err := store.NewPostgresStore(ctx, dbURL)
	if err != nil {
		logger.Error("connecting to postgres", "err", err)
		os.Exit(1)
	}
	defer pgStore.Close()

	if err := pgStore.RunMigrations(ctx); err != nil {
		logger.Error("running migrations", "err", err)
		os.Exit(1)
	}

	repoMgr, err := repo.NewManager(dataDir)
	if err != nil {
		logger.Error("initializing repo manager", "err", err)
		os.Exit(1)
	}

	artStore, artBackend, err := artifacts.NewStoreFromEnv(filepath.Join(dataDir, "artifacts"))
	if err != nil {
		logger.Error("initializing artifact store", "err", err)
		os.Exit(1)
	}
	logger.Info("artifact store initialized", "backend", artBackend)

	ghClient := github.NewClient()
	sbRunner := sandbox.NewDockerRunner()
	verifier := verify.NewRunner(sbRunner, artStore)

	claudeBin := agent.FindClaudeBinary()
	egressProxy, proxyURL, closeProxy := startEgressProxy(logger)
	defer closeProxy()

	codingAgent, hasRealHarness := buildAgent(sbRunner, artStore, egressProxy, proxyURL, claudeBin, logger)
	planner := buildPlanner(codingAgent, hasRealHarness, claudeBin, logger)
	reviewer := buildReviewer(codingAgent, hasRealHarness, claudeBin, logger)

	eng := engine.New(
		pgStore,
		engine.WithMaxConcurrency(concurrency),
		engine.WithPollInterval(500*time.Millisecond),
		engine.WithLeaseDuration(30*time.Second),
		engine.WithLogger(logger),
	)

	onboarding := &workflow.OnboardingHandler{
		Store:    pgStore,
		GitHub:   ghClient,
		RepoMgr:  repoMgr,
		Verifier: verifier,
	}
	onboarding.Register(eng)

	dryRun := strings.EqualFold(os.Getenv("FACTORY_SKIP_PUSH"), "true") ||
		strings.EqualFold(os.Getenv("FACTORY_DRY_RUN"), "true")
	dailyBudgetCap, _ := strconv.ParseFloat(strings.TrimSpace(os.Getenv("FACTORY_DAILY_BUDGET_USD")), 64)

	var notifier notify.Notifier = notify.NoopNotifier{}
	if hookURL := strings.TrimSpace(os.Getenv("FACTORY_NOTIFY_WEBHOOK_URL")); hookURL != "" {
		notifier = notify.NewWebhookNotifier(hookURL)
	}

	taskPipeline := &workflow.TaskPipelineHandler{
		Store:     pgStore,
		GitHub:    ghClient,
		RepoMgr:   repoMgr,
		Artifacts: artStore,
		Planner:   planner,
		Agent:     codingAgent,
		Verifier:  verifier,
		Reviewer:  reviewer,
		Notifier:  notifier,
		SkipPush:  dryRun,
		DryRunPR:  dryRun,
	}
	taskPipeline.Register(eng)

	// Start periodic workspace garbage collection (ADR-001: 24h ready, 7d failed).
	gc := repo.NewGarbageCollector(repoMgr, pgStore, logger)
	go runWorkspaceGC(ctx, gc, logger)

	// Start recurring autonomous trigger scheduler (source="schedule").
	sched := &triggers.Scheduler{
		Store: pgStore,
		Processor: &triggers.Processor{
			Store:             pgStore,
			Engine:            eng,
			Notifier:          notifier,
			DailyBudgetCapUSD: dailyBudgetCap,
			Logger:            logger,
		},
		Interval: 1 * time.Minute,
		Logger:   logger,
	}
	go sched.Run(ctx)

	logger.Info(
		"factory-worker starting (built-in Postgres workflow engine)",
		"data_dir", dataDir,
		"concurrency", concurrency,
		"planner", planner.Name(),
		"agent", codingAgent.Name(),
		"reviewer", reviewer.Name(),
		"claude_bin", claudeBin,
		"daily_budget_usd", dailyBudgetCap,
		"dry_run", dryRun,
	)
	if err := eng.Run(ctx); err != nil {
		logger.Error("worker stopped with error", "err", err)
		os.Exit(1)
	}
	logger.Info("factory-worker stopped cleanly")
}

func startEgressProxy(logger *slog.Logger) (*proxy.EgressProxy, string, func()) {
	cfg := proxy.MultiProviderConfig{
		AnthropicAPIKey: strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY")),
		OpenAIAPIKey:    strings.TrimSpace(os.Getenv("OPENAI_API_KEY")),
		GeminiAPIKey:    strings.TrimSpace(os.Getenv("GEMINI_API_KEY")),
		ListenAddr:      envOrDefault("FACTORY_PROXY_ADDR", "127.0.0.1:0"),
	}
	if cfg.AnthropicAPIKey == "" && cfg.OpenAIAPIKey == "" && cfg.GeminiAPIKey == "" {
		return nil, "", func() {}
	}
	p, err := proxy.NewMultiProviderProxy(cfg)
	if err != nil {
		logger.Warn("initializing multi-provider egress proxy failed", "err", err)
		return nil, "", func() {}
	}
	addr, err := p.Start()
	if err != nil {
		logger.Warn("starting multi-provider egress proxy failed", "err", err)
		return nil, "", func() {}
	}
	logger.Info(
		"multi-provider host-side egress proxy listening",
		"url", addr,
		"anthropic", p.HasAnthropic(),
		"openai", p.HasOpenAI(),
		"gemini", p.HasGemini(),
	)
	return p, addr, func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = p.Close(shutdownCtx)
	}
}

// buildPlanner defaults to HarnessPlanner so the active coding harness (Claude Code,
// Codex, Gemini CLI, Antigravity, or custom CLI) performs read-only codebase inspection
// and planning directly without needing a separate raw-API model.
func buildPlanner(codingAgent contracts.Agent, hasRealHarness bool, claudeBin string, logger *slog.Logger) planning.Planner {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("FACTORY_PLANNER")))
	apiKey := strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY"))
	model := firstNonEmpty(os.Getenv("CLAUDE_MODEL"), os.Getenv("ANTHROPIC_MODEL"))

	switch mode {
	case "heuristic":
		return planning.NewHeuristicPlanner()
	case "claude-cli":
		if p, err := planning.NewClaudeCLIPlanner(claudeBin, planning.WithClaudeCLIModel(model)); err == nil {
			return p
		} else {
			logger.Warn("ClaudeCLIPlanner init failed; falling back to heuristic", "err", err)
		}
		return planning.NewHeuristicPlanner()
	case "anthropic":
		if p, err := planning.NewAnthropicPlanner(apiKey, planning.WithModel(model)); err == nil {
			return p
		} else {
			logger.Warn("AnthropicPlanner init failed; falling back to heuristic", "err", err)
		}
		return planning.NewHeuristicPlanner()
	case "harness", "auto", "":
		if hasRealHarness && codingAgent != nil {
			if p, err := planning.NewHarnessPlanner(codingAgent); err == nil {
				return p
			}
		}
		if claudeBin != "" {
			if p, err := planning.NewClaudeCLIPlanner(claudeBin, planning.WithClaudeCLIModel(model)); err == nil {
				return p
			}
		}
		if apiKey != "" {
			if p, err := planning.NewAnthropicPlanner(apiKey, planning.WithModel(model)); err == nil {
				return p
			}
		}
		return planning.NewHeuristicPlanner()
	default:
		if hasRealHarness && codingAgent != nil {
			if p, err := planning.NewHarnessPlanner(codingAgent); err == nil {
				return p
			}
		}
		return planning.NewHeuristicPlanner()
	}
}

// buildReviewer defaults to HarnessReviewer so independent code review runs in a
// fresh, zero-memory read-only session of the configured coding harness itself.
func buildReviewer(codingAgent contracts.Agent, hasRealHarness bool, claudeBin string, logger *slog.Logger) review.Reviewer {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("FACTORY_REVIEWER")))
	apiKey := strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY"))
	model := firstNonEmpty(os.Getenv("ANTHROPIC_REVIEW_MODEL"), os.Getenv("CLAUDE_MODEL"))

	switch mode {
	case "heuristic":
		return review.NewHeuristicReviewer()
	case "claude-cli":
		if r, err := review.NewClaudeCLIReviewer(claudeBin, review.WithClaudeCLIReviewModel(model)); err == nil {
			return r
		} else {
			logger.Warn("ClaudeCLIReviewer init failed; falling back to heuristic", "err", err)
		}
		return review.NewHeuristicReviewer()
	case "anthropic":
		if r, err := review.NewAnthropicReviewer(apiKey, review.WithModel(model)); err == nil {
			return r
		} else {
			logger.Warn("AnthropicReviewer init failed; falling back to heuristic", "err", err)
		}
		return review.NewHeuristicReviewer()
	case "harness", "auto", "":
		if hasRealHarness && codingAgent != nil {
			if r, err := review.NewHarnessReviewer(codingAgent); err == nil {
				return r
			}
		}
		if claudeBin != "" {
			if r, err := review.NewClaudeCLIReviewer(claudeBin, review.WithClaudeCLIReviewModel(model)); err == nil {
				return r
			}
		}
		if apiKey != "" {
			if r, err := review.NewAnthropicReviewer(apiKey, review.WithModel(model)); err == nil {
				return r
			}
		}
		return review.NewHeuristicReviewer()
	default:
		if hasRealHarness && codingAgent != nil {
			if r, err := review.NewHarnessReviewer(codingAgent); err == nil {
				return r
			}
		}
		return review.NewHeuristicReviewer()
	}
}

func buildAgent(
	sb contracts.SandboxRunner,
	artStore contracts.ArtifactStore,
	egressProxy *proxy.EgressProxy,
	proxyURL string,
	claudeBin string,
	logger *slog.Logger,
) (contracts.Agent, bool) {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("FACTORY_AGENT")))
	model := firstNonEmpty(os.Getenv("CLAUDE_MODEL"), os.Getenv("ANTHROPIC_MODEL"))
	agentImage := strings.TrimSpace(os.Getenv("FACTORY_AGENT_IMAGE"))

	providers := map[string]contracts.Agent{
		"stub": agent.NewStubAgent(nil),
	}

	// Containerized multi-harness adapters (safe for 24/7 cloud VMs; supports API key egress proxy OR subscription OAuth/auth-dir mounts)
	claudeOAuth := strings.TrimSpace(os.Getenv("CLAUDE_CODE_OAUTH_TOKEN"))
	claudeAuthDir := strings.TrimSpace(os.Getenv("CLAUDE_AUTH_DIR"))
	codexAuthDir := strings.TrimSpace(os.Getenv("CODEX_AUTH_DIR"))
	geminiAuthDir := strings.TrimSpace(os.Getenv("GEMINI_AUTH_DIR"))

	if agentImage != "" {
		if (egressProxy.HasAnthropic() && proxyURL != "") || claudeOAuth != "" || claudeAuthDir != "" {
			var opts []agent.ClaudeCodeOption
			opts = append(opts, agent.WithModel(model), agent.WithSandboxImage(agentImage))
			if egressProxy.HasAnthropic() && proxyURL != "" {
				opts = append(opts, agent.WithEgressProxyURL(proxyURL))
			} else if claudeOAuth != "" {
				opts = append(opts, agent.WithOAuthToken(claudeOAuth))
			} else if claudeAuthDir != "" {
				opts = append(opts, agent.WithAuthDir(claudeAuthDir))
			}
			providers["claude-docker"] = agent.NewClaudeCodeAgent(sb, artStore, opts...)
		}
		if (egressProxy.HasOpenAI() && proxyURL != "") || codexAuthDir != "" {
			pURL := ""
			if egressProxy.HasOpenAI() {
				pURL = proxyURL
			}
			providers["codex-docker"] = agent.NewCodexDockerAgent(
				sb,
				artStore,
				agentImage,
				os.Getenv("CODEX_MODEL"),
				pURL,
				codexAuthDir,
			)
		}
		if (egressProxy.HasGemini() && proxyURL != "") || geminiAuthDir != "" {
			pURL := ""
			if egressProxy.HasGemini() {
				pURL = proxyURL
			}
			providers["gemini-docker"] = agent.NewGeminiDockerAgent(
				sb,
				artStore,
				agentImage,
				os.Getenv("GEMINI_MODEL"),
				pURL,
				geminiAuthDir,
			)
		}
	}

	// Host CLI harnesses (local dev / self-hosted runners with pre-authenticated CLIs)
	if claudeBin != "" {
		if ag, err := agent.NewLocalClaudeCodeAgent(
			artStore,
			agent.WithLocalClaudeBinary(claudeBin),
			agent.WithLocalClaudeModel(model),
		); err == nil {
			providers["claude-cli"] = ag
		}
	}
	if codexBin := agent.FindCLIBinary("CODEX_BIN", "codex"); codexBin != "" {
		if ag, err := agent.NewCodexLocalAgent(codexBin, os.Getenv("CODEX_MODEL"), artStore); err == nil {
			providers["codex-cli"] = ag
		}
	}
	if geminiBin := agent.FindCLIBinary("GEMINI_BIN", "gemini"); geminiBin != "" {
		if ag, err := agent.NewGeminiLocalAgent(geminiBin, os.Getenv("GEMINI_MODEL"), artStore); err == nil {
			providers["gemini-cli"] = ag
		}
	}
	if agyBin := agent.FindCLIBinary("AGY_BIN", "agy"); agyBin != "" {
		if ag, err := agent.NewAntigravityLocalAgent(agyBin, os.Getenv("AGY_MODEL"), artStore); err == nil {
			providers["agy-cli"] = ag
			providers["antigravity"] = ag
		}
	}
	if customCmd := strings.TrimSpace(os.Getenv("FACTORY_CUSTOM_HARNESS_CMD")); customCmd != "" {
		customName := envOrDefault("FACTORY_CUSTOM_HARNESS_NAME", "custom-cli")
		if ag, err := agent.NewCustomCommandAgent(customCmd, customName, artStore); err == nil {
			providers["custom-cli"] = ag
			providers[strings.ToLower(customName)] = ag
		}
	}

	var defaultAg contracts.Agent
	switch mode {
	case "stub":
		defaultAg = providers["stub"]
	case "claude-docker":
		if ag, ok := providers["claude-docker"]; ok {
			defaultAg = ag
		} else {
			defaultAg = agent.NewClaudeCodeAgent(
				sb,
				artStore,
				agent.WithModel(model),
				agent.WithSandboxImage(agentImage),
				agent.WithEgressProxyURL(proxyURL),
			)
			providers["claude-docker"] = defaultAg
		}
	case "codex-docker", "gemini-docker", "claude-cli", "codex-cli", "gemini-cli", "agy-cli", "antigravity", "custom-cli":
		defaultAg = providers[mode]
	default:
		for _, pref := range []string{
			"claude-docker",
			"codex-docker",
			"gemini-docker",
			"claude-cli",
			"codex-cli",
			"gemini-cli",
			"agy-cli",
			"custom-cli",
		} {
			if ag, ok := providers[pref]; ok {
				defaultAg = ag
				break
			}
		}
	}
	hasRealHarness := defaultAg != nil && defaultAg.Name() != "stub"
	if defaultAg == nil {
		logger.Info("no external coding harness configured; defaulting router to offline StubAgent")
		defaultAg = providers["stub"]
	}

	return agent.NewRouterAgent(defaultAg, providers), hasRealHarness
}

func runWorkspaceGC(ctx context.Context, gc *repo.GarbageCollector, logger *slog.Logger) {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			cleaned, err := gc.SweepOnce(ctx, now)
			if err != nil {
				logger.Warn("workspace GC sweep error", "err", err)
			} else if cleaned > 0 {
				logger.Info("workspace GC sweep completed", "cleaned", cleaned)
			}
		}
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envIntOrDefault(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

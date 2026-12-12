"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  ArrowUpRight,
  CheckCircle2,
  FolderGit2,
  FolderPlus,
  GitBranch,
  GitPullRequest,
  Kanban,
  LayoutList,
  LogOut,
  Menu,
  Moon,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Search,
  SlidersHorizontal,
  Sun,
  X,
  Zap,
} from "lucide-react";
import { CommandPalette } from "@/components/CommandPalette";
import { ErrorBoundary } from "@/components/ErrorBoundary";
import { CreateTaskModal, OnboardRepoModal } from "@/components/Modals";
import { RepoDetailModal } from "@/components/RepoDetailModal";
import { StatusBadge } from "@/components/StatusBadge";
import { TaskDetailDrawer } from "@/components/TaskDetailDrawer";
import { TelemetryCharts } from "@/components/TelemetryCharts";
import { TriggersView } from "@/components/TriggersView";
import { factoryApi, formatRelativeTime } from "@/lib/api";
import { useFactoryData } from "@/lib/useFactoryData";
import { useTheme } from "@/lib/useTheme";
import type { Repository, Task, TriggerRule } from "@/lib/types";

type NavSection = "overview" | "tasks" | "repos" | "triggers" | "workflows";
type TaskViewMode = "table" | "board";

export default function ControlPlanePage() {
  return (
    <ErrorBoundary>
      <ControlPlaneShell />
    </ErrorBoundary>
  );
}

function FactoryMark() {
  return (
    <span
      aria-hidden={true}
      className="grid h-6 w-6 shrink-0 grid-cols-2 gap-[2px] bg-[var(--color-ink)] p-[3px]"
    >
      <span className="bg-[var(--color-on-ink)]" />
      <span className="bg-[var(--color-on-ink)]/30" />
      <span className="bg-[var(--color-on-ink)]/55" />
      <span className="bg-[var(--color-on-ink)]" />
    </span>
  );
}

function ControlPlaneShell() {
  const { theme, mounted: themeMounted, toggleTheme } = useTheme();
  const [section, setSection] = useState<NavSection>("overview");
  const [taskViewMode, setTaskViewMode] = useState<TaskViewMode>("table");
  const [mobileNavOpen, setMobileNavOpen] = useState(false);

  const [autoRefresh, setAutoRefresh] = useState(true);
  const [search, setSearch] = useState("");
  const [taskStatusFilter, setTaskStatusFilter] = useState<string>("all");
  const [focusedTaskIdx, setFocusedTaskIdx] = useState<number>(-1);

  const [selectedTaskId, setSelectedTaskId] = useState<string | null>(null);
  const [selectedRepo, setSelectedRepo] = useState<Repository | null>(null);
  const [onboardOpen, setOnboardOpen] = useState(false);
  const [createTaskOpen, setCreateTaskOpen] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);

  const [toast, setToast] = useState<{ kind: "ok" | "err"; message: string } | null>(null);
  const [authEnabled, setAuthEnabled] = useState(false);
  const [authUser, setAuthUser] = useState<{
    login: string;
    name?: string;
    provider: string;
  } | null>(null);

  useEffect(() => {
    let active = true;
    fetch("/api/auth/me", { cache: "no-store" })
      .then((res) => (res.ok ? res.json() : null))
      .then(
        (
          data: {
            auth_enabled?: boolean;
            user?: { login: string; name?: string; provider: string } | null;
          } | null,
        ) => {
          if (!active || !data) return;
          setAuthEnabled(Boolean(data.auth_enabled));
          setAuthUser(data.user ?? null);
        },
      )
      .catch(() => {
        // Ignore auth check failures in offline / static modes
      });
    return () => {
      active = false;
    };
  }, []);

  const handleSignOut = async () => {
    try {
      await fetch("/api/auth/logout", { method: "POST" });
    } finally {
      window.location.href = "/login";
    }
  };

  const showToast = useCallback((message: string, kind: "ok" | "err" = "ok") => {
    setToast({ kind, message });
    setTimeout(() => {
      setToast((curr) => (curr?.message === message ? null : curr));
    }, 4500);
  }, []);

  const handleApiError = useCallback((msg: string) => showToast(msg, "err"), [showToast]);
  const handleReconnect = useCallback(
    () => showToast("Reconnected to Conductor API."),
    [showToast],
  );

  const {
    metrics,
    budget,
    repos,
    tasks,
    workflows,
    triggers,
    triggerEvents,
    loading,
    refreshing,
    apiOnline,
    latencyMs,
    lastSyncedAt,
    demoMode,
    setDemoMode,
    refresh,
    optimisticUpdateTaskStatus,
    optimisticCancelWorkflow,
    optimisticUpdateRepoPolicy,
    optimisticToggleTrigger,
    optimisticDeleteTrigger,
    optimisticAddTrigger,
  } = useFactoryData(autoRefresh, handleApiError, handleReconnect);

  const repoNameById = useMemo(() => {
    const map: Record<string, string> = {};
    for (const r of repos) map[r.id] = r.full_name;
    return map;
  }, [repos]);

  const pendingApprovals = useMemo(
    () => tasks.filter((t) => t.status === "awaiting_plan_approval"),
    [tasks],
  );

  const q = search.trim().toLowerCase();

  const filteredTasks = useMemo(() => {
    return tasks.filter((t) => {
      if (taskStatusFilter !== "all" && t.status !== taskStatusFilter) return false;
      if (!q) return true;
      const repoName = (repoNameById[t.repository_id] || "").toLowerCase();
      return (
        t.title.toLowerCase().includes(q) ||
        t.id.toLowerCase().includes(q) ||
        repoName.includes(q) ||
        (t.branch_name || "").toLowerCase().includes(q)
      );
    });
  }, [tasks, taskStatusFilter, q, repoNameById]);

  const filteredRepos = useMemo(() => {
    if (!q) return repos;
    return repos.filter(
      (r) =>
        r.full_name.toLowerCase().includes(q) ||
        r.id.toLowerCase().includes(q) ||
        (r.profile?.languages.some((l) => l.name.toLowerCase().includes(q)) ?? false),
    );
  }, [repos, q]);

  const filteredWorkflows = useMemo(() => {
    if (!q) return workflows;
    return workflows.filter(
      (w) =>
        w.id.toLowerCase().includes(q) ||
        w.kind.toLowerCase().includes(q) ||
        w.status.toLowerCase().includes(q) ||
        (w.current_step || "").toLowerCase().includes(q),
    );
  }, [workflows, q]);

  // Global keyboard shortcuts
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPaletteOpen((open) => !open);
        return;
      }

      const target = e.target as HTMLElement | null;
      const isTyping =
        target &&
        (target.tagName === "INPUT" ||
          target.tagName === "TEXTAREA" ||
          target.tagName === "SELECT" ||
          target.isContentEditable);
      if (
        isTyping ||
        paletteOpen ||
        selectedTaskId ||
        selectedRepo ||
        onboardOpen ||
        createTaskOpen
      ) {
        return;
      }

      switch (e.key.toLowerCase()) {
        case "c":
          e.preventDefault();
          setCreateTaskOpen(true);
          break;
        case "o":
          e.preventDefault();
          setOnboardOpen(true);
          break;
        case "r":
          e.preventDefault();
          void refresh(false);
          break;
        case "t":
          e.preventDefault();
          toggleTheme();
          break;
        case "j":
          if (filteredTasks.length > 0) {
            e.preventDefault();
            setFocusedTaskIdx((i) => Math.min(filteredTasks.length - 1, i + 1));
          }
          break;
        case "k":
          if (filteredTasks.length > 0) {
            e.preventDefault();
            setFocusedTaskIdx((i) => Math.max(0, i - 1));
          }
          break;
        case "enter":
          if (focusedTaskIdx >= 0 && filteredTasks[focusedTaskIdx]) {
            e.preventDefault();
            setSelectedTaskId(filteredTasks[focusedTaskIdx].id);
          }
          break;
      }
    };

    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [
    paletteOpen,
    selectedTaskId,
    selectedRepo,
    onboardOpen,
    createTaskOpen,
    filteredTasks,
    focusedTaskIdx,
    refresh,
    toggleTheme,
  ]);

  const handleCancelWorkflow = async (id: string) => {
    optimisticCancelWorkflow(id);
    if (demoMode) {
      showToast(`[Demo] Cancellation requested for ${id}.`);
      return;
    }
    try {
      await factoryApi.cancelWorkflow(id);
      showToast(`Cancellation requested for ${id}.`);
      void refresh(true);
    } catch (e) {
      showToast(e instanceof Error ? e.message : "Failed to cancel workflow", "err");
      void refresh(true);
    }
  };

  const handleToggleTrigger = async (rule: TriggerRule, nextEnabled: boolean) => {
    optimisticToggleTrigger(rule.id, nextEnabled);
    if (demoMode) {
      showToast(`[Demo] Trigger "${rule.name}" ${nextEnabled ? "enabled" : "paused"}.`);
      return;
    }
    try {
      await factoryApi.updateTrigger(rule.id, { enabled: nextEnabled });
      showToast(`Trigger "${rule.name}" ${nextEnabled ? "enabled" : "paused"}.`);
      void refresh(true);
    } catch (e) {
      showToast(e instanceof Error ? e.message : "Failed to update trigger rule", "err");
      void refresh(true);
    }
  };

  const handleDeleteTrigger = async (rule: TriggerRule) => {
    optimisticDeleteTrigger(rule.id);
    if (demoMode) {
      showToast(`[Demo] Deleted trigger "${rule.name}".`);
      return;
    }
    try {
      await factoryApi.deleteTrigger(rule.id);
      showToast(`Deleted trigger "${rule.name}".`);
      void refresh(true);
    } catch (e) {
      showToast(e instanceof Error ? e.message : "Failed to delete trigger rule", "err");
      void refresh(true);
    }
  };

  const handleCreatedTrigger = (rule: TriggerRule, webhookPath: string) => {
    optimisticAddTrigger(rule);
    showToast(
      webhookPath
        ? `Trigger "${rule.name}" created — endpoint ready at ${webhookPath}.`
        : `Scheduled trigger "${rule.name}" armed.`,
    );
    if (!demoMode) void refresh(true);
  };

  const enabledTriggersCount = useMemo(
    () => triggers.filter((t) => t.enabled).length,
    [triggers],
  );

  const navItems: {
    id: NavSection;
    code: string;
    label: string;
    badge?: number;
    badgeAccent?: "warn" | "accent";
  }[] = [
    { id: "overview", code: "01", label: "Overview" },
    {
      id: "tasks",
      code: "02",
      label: "Tasks & Gates",
      badge: pendingApprovals.length > 0 ? pendingApprovals.length : undefined,
      badgeAccent: "warn",
    },
    { id: "repos", code: "03", label: "Repositories", badge: repos.length || undefined },
    {
      id: "triggers",
      code: "04",
      label: "Triggers",
      badge: enabledTriggersCount > 0 ? enabledTriggersCount : undefined,
      badgeAccent: "accent",
    },
    { id: "workflows", code: "05", label: "Workflow Engine" },
  ];

  const sectionMeta: Record<
    NavSection,
    { index: string; breadcrumb: string; title: string; subtitle: string }
  > = {
    overview: {
      index: "01 // CONTROL PLANE",
      breadcrumb: "01 / OVERVIEW",
      title: "Operations & Telemetry",
      subtitle: "Live reliability metrics, human approval gates, and active engineering pipelines.",
    },
    tasks: {
      index: "02 // EXECUTION PIPELINE",
      breadcrumb: "02 / TASKS & GATES",
      title: "Engineering Tasks",
      subtitle: "Inspect machine-readable plans, verify offline sandbox evidence, and review Draft PRs.",
    },
    repos: {
      index: "03 // CODEBASE INVENTORY",
      breadcrumb: "03 / REPOSITORIES",
      title: "Onboarded Repositories",
      subtitle: "Detected repo_profile/v1 manifests, baseline check health, and concurrency guardrails.",
    },
    triggers: {
      index: "04 // AUTONOMOUS INTAKE",
      breadcrumb: "04 / TRIGGERS & GUARDRAILS",
      title: "Webhooks, Schedules & Circuit Breakers",
      subtitle: "HMAC-SHA256 inbound routing, deduplication cooldowns, recursion caps, and UTC spend limits.",
    },
    workflows: {
      index: "05 // DURABLE ENGINE",
      breadcrumb: "05 / WORKFLOW ENGINE",
      title: "PostgreSQL Durable Runs",
      subtitle: "Lease-locked workflow execution, step checkpoint replay, and signal orchestration.",
    },
  };

  const renderSidebarContent = () => (
    <div className="flex h-full flex-col justify-between bg-[var(--color-card)]">
      <div>
        {/* Flush 52px Brand Lockup */}
        <div className="flex h-[52px] items-center justify-between border-b border-[var(--color-border)] px-4">
          <div className="flex items-center gap-2.5">
            <FactoryMark />
            <div className="leading-tight">
              <div className="font-sans text-[13px] font-semibold tracking-[-0.02em] text-[var(--color-foreground)]">
                Conductor
              </div>
              <div className="font-mono text-[9px] uppercase tracking-[0.14em] text-[var(--color-muted-foreground)]">
                CTRL PLANE · V2
              </div>
            </div>
          </div>
          <span className="font-mono text-[9px] uppercase tracking-[0.12em] text-[var(--color-muted-foreground)]">
            SYS
          </span>
        </div>

        {/* Command Palette Trigger */}
        <div className="border-b border-[var(--color-border)] p-3">
          <button
            type="button"
            onClick={() => {
              setPaletteOpen(true);
              setMobileNavOpen(false);
            }}
            className="flex w-full cursor-pointer items-center justify-between rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card-elevated)] px-2.5 py-1.5 font-mono text-[11px] text-[var(--color-muted-foreground)] transition-colors hover:border-[var(--color-ink)] hover:text-[var(--color-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
          >
            <span className="flex items-center gap-2">
              <Search aria-hidden={true} className="h-3.5 w-3.5" />
              Jump to...
            </span>
            <span className="kbd-chip">⌘K</span>
          </button>
        </div>

        {/* Indexed Navigation */}
        <nav aria-label="Main navigation" className="divide-y divide-[var(--color-border)] border-b border-[var(--color-border)]">
          {navItems.map((item) => {
            const active = section === item.id;
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => {
                  setSection(item.id);
                  setMobileNavOpen(false);
                }}
                className={`relative flex w-full cursor-pointer items-center justify-between px-4 py-3 text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-[var(--color-ring)] ${
                  active
                    ? "bg-[var(--color-card-elevated)] text-[var(--color-foreground)]"
                    : "bg-[var(--color-card)] text-[var(--color-muted-foreground)] hover:bg-[var(--color-card-elevated)] hover:text-[var(--color-foreground)]"
                }`}
              >
                {active && (
                  <span
                    aria-hidden={true}
                    className="absolute inset-y-0 left-0 w-[2px] bg-[var(--color-ink)]"
                  />
                )}
                <span className="flex items-center gap-3">
                  <span
                    className={`font-mono text-[10px] ${
                      active ? "font-semibold text-[var(--color-foreground)]" : "text-[var(--color-muted-foreground)]"
                    }`}
                  >
                    {item.code}
                  </span>
                  <span className={`text-[13px] ${active ? "font-semibold" : "font-medium"}`}>
                    {item.label}
                  </span>
                </span>

                {item.badge !== undefined && (
                  <span className="rounded-[2px] border border-[var(--color-border)] bg-[var(--color-muted)] px-1.5 py-0.5 font-mono text-[10px] font-medium tabular-nums text-[var(--color-foreground)]">
                    {item.badge}
                  </span>
                )}
              </button>
            );
          })}
        </nav>
      </div>

      {/* Terminal Instrument Bay Footer */}
      <div className="border-t border-[var(--color-terminal-border)] bg-[var(--color-terminal)] p-4 text-[var(--color-terminal-fg)]">
        <div className="flex items-center justify-between font-mono text-[10px]">
          <span className="uppercase tracking-[0.12em] text-[var(--color-terminal-subtle)]">
            CONDUCTOR API
          </span>
          <span className="inline-flex items-center gap-1.5 tabular-nums">
            <span
              className={`h-1.5 w-1.5 ${
                demoMode
                  ? "bg-[var(--color-warn)]"
                  : apiOnline === true
                    ? "bg-[var(--color-ok)]"
                    : apiOnline === false
                      ? "bg-[var(--color-danger)]"
                      : "bg-[var(--color-warn)]"
              }`}
            />
            {demoMode
              ? "DEMO"
              : apiOnline === true
                ? `${latencyMs ?? 1}ms`
                : apiOnline === false
                  ? "OFFLINE"
                  : "SYNC"}
          </span>
        </div>

        {lastSyncedAt && (
          <p className="mt-1 font-mono text-[10px] text-[var(--color-terminal-subtle)]">
            SYNCED {lastSyncedAt}
          </p>
        )}

        <button
          type="button"
          onClick={() => {
            const next = !demoMode;
            setDemoMode(next);
            showToast(
              next
                ? "Interactive Demo Mode enabled — inspect plans, approvals, triggers, and Draft PRs."
                : "Reconnected to live Conductor API mode.",
            );
          }}
          className={`mt-3 flex w-full cursor-pointer items-center justify-between rounded-[2px] border px-2.5 py-1.5 font-mono text-[10px] uppercase tracking-[0.08em] transition-colors ${
            demoMode
              ? "border-[#F3F3F0] bg-[#F3F3F0] text-[#141413]"
              : "border-white/15 bg-white/[0.04] text-[var(--color-terminal-fg)]/85 hover:border-white/35"
          }`}
        >
          <span>Demo Sandbox</span>
          <span>{demoMode ? "ON" : "OFF"}</span>
        </button>

        <div className="mt-3 flex flex-wrap gap-2 border-t border-white/10 pt-2.5 font-mono text-[10px] text-[var(--color-terminal-subtle)]">
          <span className="inline-flex items-center gap-1">
            <span className="kbd-chip-dark">C</span> Task
          </span>
          <span className="inline-flex items-center gap-1">
            <span className="kbd-chip-dark">O</span> Repo
          </span>
          <span className="inline-flex items-center gap-1">
            <span className="kbd-chip-dark">T</span> Theme
          </span>
        </div>

        {authEnabled && authUser && (
          <div className="mt-3 flex items-center justify-between gap-2 border-t border-white/10 pt-2.5 font-mono text-[10px]">
            <span className="truncate text-[var(--color-terminal-fg)]/85">
              @{authUser.login}
            </span>
            <button
              type="button"
              onClick={() => void handleSignOut()}
              className="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-[2px] border border-white/15 px-2 py-0.5 text-[9px] uppercase tracking-[0.08em] text-[var(--color-terminal-subtle)] transition-colors hover:border-white/35 hover:text-[var(--color-terminal-fg)]"
            >
              <LogOut aria-hidden={true} className="h-2.5 w-2.5" />
              Sign Out
            </button>
          </div>
        )}
      </div>
    </div>
  );

  const meta = sectionMeta[section];

  return (
    <div className="flex min-h-screen bg-[var(--color-background)]">
      {/* Desktop Rail */}
      <aside className="hidden w-[236px] shrink-0 border-r border-[var(--color-border)] lg:block">
        <div className="sticky top-0 h-screen">{renderSidebarContent()}</div>
      </aside>

      {/* Mobile Rail */}
      {mobileNavOpen && (
        <div
          className="fixed inset-0 z-40 flex bg-[var(--color-backdrop)] backdrop-blur-[2px] lg:hidden"
          onClick={(e) => {
            if (e.target === e.currentTarget) setMobileNavOpen(false);
          }}
        >
          <div className="relative h-full w-[250px] border-r border-[var(--color-border-strong)] bg-[var(--color-card)]">
            <button
              type="button"
              onClick={() => setMobileNavOpen(false)}
              aria-label="Close navigation menu"
              className="absolute right-3 top-3 z-10 cursor-pointer rounded-[2px] border border-[var(--color-border)] p-1 text-[var(--color-muted-foreground)]"
            >
              <X aria-hidden={true} className="h-4 w-4" />
            </button>
            {renderSidebarContent()}
          </div>
        </div>
      )}

      {/* Main Column */}
      <div className="flex min-w-0 flex-1 flex-col">
        {/* Flush 52px Architectural Header */}
        <header className="sticky top-0 z-30 flex h-[52px] items-center justify-between gap-3 border-b border-[var(--color-border)] bg-[var(--color-card)]/95 px-4 backdrop-blur-xs sm:px-6">
          <div className="flex min-w-0 items-center gap-3">
            <button
              type="button"
              onClick={() => setMobileNavOpen(true)}
              aria-label="Open navigation menu"
              className="cursor-pointer rounded-[2px] border border-[var(--color-border)] p-1.5 text-[var(--color-muted-foreground)] lg:hidden"
            >
              <Menu aria-hidden={true} className="h-4 w-4" />
            </button>

            <span className="hidden font-mono text-[11px] font-medium uppercase tracking-[0.12em] text-[var(--color-muted-foreground)] md:inline">
              CONDUCTOR <span className="text-[var(--color-border-strong)]">/</span>{" "}
              <span className="text-[var(--color-foreground)]">{meta.breadcrumb}</span>
            </span>

            <div className="relative w-44 sm:w-60">
              <Search
                aria-hidden={true}
                className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[var(--color-muted-foreground)]"
              />
              <input
                type="search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                aria-label="Filter current view"
                placeholder="Filter view..."
                className="w-full rounded-[2px] border border-[var(--color-border)] bg-[var(--color-card-elevated)] py-1.5 pl-8 pr-2.5 font-mono text-xs text-[var(--color-foreground)] placeholder:text-[var(--color-muted-foreground)] focus-visible:border-[var(--color-ink)] focus-visible:outline-none"
              />
            </div>
          </div>

          <div className="flex items-center gap-2">
            {demoMode && (
              <span className="hidden items-center gap-1.5 rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-muted)] px-2 py-1 font-mono text-[10px] font-medium uppercase tracking-[0.08em] text-[var(--color-foreground)] sm:inline-flex">
                <span className="h-1.5 w-1.5 bg-[var(--color-ink)]" />
                DEMO
              </span>
            )}

            <button
              type="button"
              onClick={toggleTheme}
              aria-label={theme === "dark" ? "Switch to light mode" : "Switch to dark mode"}
              title={theme === "dark" ? "Light mode (T)" : "Dark mode (T)"}
              className="inline-flex cursor-pointer items-center gap-1.5 rounded-[2px] border border-[var(--color-border)] bg-[var(--color-card)] px-2.5 py-1.5 font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[var(--color-muted-foreground)] transition-colors hover:border-[var(--color-ink)] hover:text-[var(--color-foreground)]"
            >
              {themeMounted && theme === "dark" ? (
                <Sun aria-hidden={true} className="h-3.5 w-3.5" />
              ) : (
                <Moon aria-hidden={true} className="h-3.5 w-3.5" />
              )}
              <span className="hidden xl:inline">
                {themeMounted ? (theme === "dark" ? "Light" : "Dark") : "Theme"}
              </span>
            </button>

            <button
              type="button"
              onClick={() => setAutoRefresh((v) => !v)}
              aria-pressed={autoRefresh}
              className="inline-flex cursor-pointer items-center gap-1.5 rounded-[2px] border border-[var(--color-border)] bg-[var(--color-card)] px-2.5 py-1.5 font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[var(--color-muted-foreground)] transition-colors hover:border-[var(--color-ink)] hover:text-[var(--color-foreground)]"
            >
              {autoRefresh ? (
                <Pause aria-hidden={true} className="h-3 w-3 text-[var(--color-foreground)]" />
              ) : (
                <Play aria-hidden={true} className="h-3 w-3" />
              )}
              <span className="hidden md:inline">5s Poll</span>
            </button>

            <button
              type="button"
              onClick={() => void refresh(false)}
              aria-label="Sync control plane"
              className="inline-flex cursor-pointer items-center gap-1.5 rounded-[2px] border border-[var(--color-border)] bg-[var(--color-card)] px-2.5 py-1.5 font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[var(--color-foreground)] transition-colors hover:border-[var(--color-ink)]"
            >
              <RefreshCw
                aria-hidden={true}
                className={`h-3 w-3 ${refreshing ? "animate-spin" : ""}`}
              />
              <span className="hidden md:inline">Sync</span>
            </button>

            <button
              type="button"
              onClick={() => setOnboardOpen(true)}
              className="inline-flex cursor-pointer items-center gap-1.5 rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-1.5 font-mono text-[11px] font-medium uppercase tracking-[0.06em] text-[var(--color-foreground)] transition-colors hover:border-[var(--color-ink)] hover:bg-[var(--color-card-elevated)]"
            >
              <FolderPlus aria-hidden={true} className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">Onboard</span>
            </button>

            <button
              type="button"
              onClick={() => setCreateTaskOpen(true)}
              className="inline-flex cursor-pointer items-center gap-1.5 rounded-[2px] bg-[var(--color-ink)] px-3.5 py-1.5 font-mono text-[11px] font-medium uppercase tracking-[0.06em] text-[var(--color-on-ink)] transition-colors duration-150 hover:bg-[var(--color-ink-hover)]"
            >
              <Plus aria-hidden={true} className="h-3.5 w-3.5" />
              New Task
            </button>
          </div>
        </header>

        {/* Main Workspace */}
        <main className="mx-auto w-full max-w-[1440px] flex-1 space-y-6 p-5 sm:p-8">
          {/* Editorial Section Header */}
          <div className="flex flex-wrap items-end justify-between gap-4 border-b border-[var(--color-border)] pb-5">
            <div>
              <span className="section-eyebrow">{meta.index}</span>
              <h1 className="mt-1 font-sans text-2xl font-medium tracking-[-0.035em] text-[var(--color-foreground)] sm:text-[28px]">
                {meta.title}
              </h1>
              <p className="mt-1 text-xs text-[var(--color-muted-foreground)]">{meta.subtitle}</p>
            </div>
            <div className="hidden font-mono text-[10px] uppercase tracking-[0.12em] text-[var(--color-muted-foreground)] sm:block">
              ISOLATION: DOCKER --NETWORK=NONE · ENGINE: POSTGRESQL
            </div>
          </div>

          {/* Toast */}
          {toast && (
            <div
              role="status"
              className={`flex items-center justify-between border border-[var(--color-border)] border-l-2 bg-[var(--color-card)] px-4 py-3 font-mono text-xs ${
                toast.kind === "ok"
                  ? "border-l-[var(--color-ok)] text-[var(--color-foreground)]"
                  : "border-l-[var(--color-danger)] text-[var(--color-danger-text)]"
              }`}
            >
              <span className="flex items-center gap-2">
                {toast.kind === "ok" ? (
                  <CheckCircle2 aria-hidden={true} className="h-4 w-4 shrink-0" />
                ) : (
                  <AlertTriangle aria-hidden={true} className="h-4 w-4 shrink-0" />
                )}
                {toast.message}
              </span>
              <button
                type="button"
                onClick={() => setToast(null)}
                aria-label="Dismiss notification"
                className="cursor-pointer opacity-70 hover:opacity-100"
              >
                <X aria-hidden={true} className="h-3.5 w-3.5" />
              </button>
            </div>
          )}

          {/* Offline Notice */}
          {apiOnline === false && !demoMode && (
            <div className="arch-terminal flex flex-wrap items-center justify-between gap-4 px-5 py-4 text-xs">
              <div>
                <span className="font-mono text-[10px] uppercase tracking-[0.12em] text-[var(--color-terminal-subtle)]">
                  CONNECTION // OFFLINE
                </span>
                <p className="mt-1 text-[var(--color-terminal-fg)]/80">
                  <strong className="text-[var(--color-terminal-fg)]">Conductor API is unreachable.</strong> Start{" "}
                  <code className="border border-white/15 bg-white/5 px-1.5 py-0.5 font-mono text-[var(--color-terminal-fg)]">
                    make up &amp;&amp; make run-api
                  </code>{" "}
                  or inspect the control plane immediately in Demo Sandbox mode.
                </p>
              </div>
              <button
                type="button"
                onClick={() => setDemoMode(true)}
                className="cursor-pointer rounded-[2px] bg-[#F3F3F0] px-3.5 py-2 font-mono text-[11px] font-medium uppercase tracking-[0.06em] text-[#141413] transition-colors hover:bg-white"
              >
                Launch Demo Mode
              </button>
            </div>
          )}

          {/* Daily Budget Circuit Breaker Banner */}
          {budget?.budget_exceeded && (
            <div className="flex flex-wrap items-center justify-between gap-3 border border-[var(--color-border)] border-l-2 border-l-[var(--color-danger)] bg-[var(--color-card)] px-5 py-3.5 text-xs text-[var(--color-foreground)]">
              <div>
                <strong className="font-mono uppercase text-[var(--color-danger-text)]">
                  CIRCUIT BREAKER TRIPPED —
                </strong>{" "}
                Daily spend (${budget.daily_spend_usd.toFixed(2)}) reached the $
                {budget.daily_budget_cap_usd.toFixed(2)} UTC cap. Autonomous webhook &amp; scheduled
                intake is paused.
              </div>
              <button
                type="button"
                onClick={() => setSection("triggers")}
                className="cursor-pointer rounded-[2px] border border-[var(--color-border-strong)] px-3 py-1.5 font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[var(--color-foreground)] hover:border-[var(--color-ink)]"
              >
                Inspect Guardrails
              </button>
            </div>
          )}

          {/* 01 // OVERVIEW */}
          {section === "overview" && (
            <>
              <TelemetryCharts
                metrics={metrics}
                tasks={tasks}
                loading={loading}
                onFilterStatus={(status) => {
                  setTaskStatusFilter(status);
                  setSection("tasks");
                }}
              />

              {pendingApprovals.length > 0 && (
                <section className="arch-panel border-l-2 border-l-[var(--color-warn)]">
                  <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] px-5 py-3">
                    <span className="flex items-center gap-2 font-mono text-[11px] font-medium uppercase tracking-[0.08em] text-[var(--color-foreground)]">
                      <span className="h-1.5 w-1.5 bg-[var(--color-warn)]" />
                      GATE REQUIRED // {pendingApprovals.length} PLAN(S) AWAITING HUMAN APPROVAL
                    </span>
                    <button
                      type="button"
                      onClick={() => {
                        setTaskStatusFilter("awaiting_plan_approval");
                        setSection("tasks");
                      }}
                      className="cursor-pointer font-mono text-[11px] font-medium uppercase tracking-[0.06em] text-[var(--color-muted-foreground)] underline-offset-2 hover:text-[var(--color-foreground)] hover:underline"
                    >
                      Open Gate Queue →
                    </button>
                  </div>

                  <div className="grid grid-cols-1 gap-px bg-[var(--color-border)] md:grid-cols-2">
                    {pendingApprovals.map((t) => (
                      <button
                        key={t.id}
                        type="button"
                        onClick={() => setSelectedTaskId(t.id)}
                        className="group flex cursor-pointer items-center justify-between gap-4 bg-[var(--color-card)] px-5 py-3.5 text-left transition-colors hover:bg-[var(--color-card-elevated)]"
                      >
                        <div className="min-w-0">
                          <p className="truncate text-sm font-medium text-[var(--color-foreground)]">
                            {t.title}
                          </p>
                          <p className="mt-0.5 font-mono text-[11px] text-[var(--color-muted-foreground)]">
                            {repoNameById[t.repository_id] || t.repository_id} · priority {t.priority}
                          </p>
                        </div>
                        <span className="shrink-0 rounded-[2px] bg-[var(--color-ink)] px-3 py-1.5 font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[var(--color-on-ink)] transition-colors group-hover:bg-[var(--color-ink-hover)]">
                          Review Plan
                        </span>
                      </button>
                    ))}
                  </div>
                </section>
              )}

              <div className="grid grid-cols-1 gap-6 xl:grid-cols-12">
                <section className="arch-panel xl:col-span-8">
                  <div className="flex items-center justify-between border-b border-[var(--color-border)] px-5 py-3.5">
                    <div>
                      <span className="section-eyebrow">01.1 // ACTIVE QUEUE</span>
                      <h2 className="mt-0.5 text-sm font-semibold text-[var(--color-foreground)]">
                        Recent Engineering Tasks
                      </h2>
                    </div>
                    <button
                      type="button"
                      onClick={() => setSection("tasks")}
                      className="inline-flex cursor-pointer items-center gap-1 font-mono text-[11px] uppercase tracking-[0.06em] text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
                    >
                      All ({tasks.length})
                      <ArrowUpRight aria-hidden={true} className="h-3.5 w-3.5" />
                    </button>
                  </div>
                  <TaskTable
                    tasks={filteredTasks.slice(0, 8)}
                    focusedIdx={focusedTaskIdx}
                    repoNameById={repoNameById}
                    onSelect={setSelectedTaskId}
                    onCreateClick={() => setCreateTaskOpen(true)}
                  />
                </section>

                <section className="arch-panel xl:col-span-4">
                  <div className="flex items-center justify-between border-b border-[var(--color-border)] px-5 py-3.5">
                    <div>
                      <span className="section-eyebrow">01.2 // INVENTORY</span>
                      <h2 className="mt-0.5 text-sm font-semibold text-[var(--color-foreground)]">
                        Repositories
                      </h2>
                    </div>
                    <button
                      type="button"
                      onClick={() => setSection("repos")}
                      className="inline-flex cursor-pointer items-center gap-1 font-mono text-[11px] uppercase tracking-[0.06em] text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
                    >
                      All ({repos.length})
                      <ArrowUpRight aria-hidden={true} className="h-3.5 w-3.5" />
                    </button>
                  </div>

                  {filteredRepos.length === 0 ? (
                    <div className="arch-hatch p-8 text-center font-mono text-xs text-[var(--color-muted-foreground)]">
                      No repositories onboarded yet.
                    </div>
                  ) : (
                    <ul className="divide-y divide-[var(--color-border)]">
                      {filteredRepos.slice(0, 6).map((r) => (
                        <li key={r.id}>
                          <button
                            type="button"
                            onClick={() => setSelectedRepo(r)}
                            className="flex w-full cursor-pointer items-center justify-between gap-3 px-5 py-3 text-left transition-colors hover:bg-[var(--color-card-elevated)]"
                          >
                            <div className="min-w-0">
                              <p className="truncate font-mono text-xs font-semibold text-[var(--color-foreground)]">
                                {r.full_name}
                              </p>
                              <p className="mt-0.5 font-mono text-[11px] text-[var(--color-muted-foreground)]">
                                {r.profile?.languages[0]?.name || "unknown"} · slots=
                                {r.max_concurrent_tasks || 1}
                              </p>
                            </div>
                            <StatusBadge status={r.baseline_status} />
                          </button>
                        </li>
                      ))}
                    </ul>
                  )}
                </section>
              </div>
            </>
          )}

          {/* 02 // TASKS & PLAN APPROVALS */}
          {section === "tasks" && (
            <section className="arch-panel">
              <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] px-5 py-3">
                <div className="flex flex-wrap gap-1">
                  {[
                    "all",
                    "awaiting_plan_approval",
                    "implementing",
                    "verifying",
                    "needs_human",
                    "pr_created",
                    "failed",
                  ].map((st) => (
                    <button
                      key={st}
                      type="button"
                      onClick={() => setTaskStatusFilter(st)}
                      className={`cursor-pointer rounded-[2px] border px-2.5 py-1 font-mono text-[10px] font-medium uppercase tracking-[0.06em] transition-colors ${
                        taskStatusFilter === st
                          ? "border-[var(--color-ink)] bg-[var(--color-ink)] text-[var(--color-on-ink)]"
                          : "border-[var(--color-border)] bg-[var(--color-card)] text-[var(--color-muted-foreground)] hover:border-[var(--color-border-strong)] hover:text-[var(--color-foreground)]"
                      }`}
                    >
                      {st === "all" ? `All (${tasks.length})` : st.replaceAll("_", " ")}
                    </button>
                  ))}
                </div>

                <div
                  role="group"
                  aria-label="Task view mode"
                  className="inline-flex border border-[var(--color-border-strong)] bg-[var(--color-card)]"
                >
                  <button
                    type="button"
                    onClick={() => setTaskViewMode("table")}
                    className={`inline-flex cursor-pointer items-center gap-1.5 px-2.5 py-1 font-mono text-[10px] font-medium uppercase tracking-[0.06em] transition-colors ${
                      taskViewMode === "table"
                        ? "bg-[var(--color-ink)] text-[var(--color-on-ink)]"
                        : "text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
                    }`}
                  >
                    <LayoutList aria-hidden={true} className="h-3 w-3" />
                    Table
                  </button>
                  <button
                    type="button"
                    onClick={() => setTaskViewMode("board")}
                    className={`inline-flex cursor-pointer items-center gap-1.5 border-l border-[var(--color-border-strong)] px-2.5 py-1 font-mono text-[10px] font-medium uppercase tracking-[0.06em] transition-colors ${
                      taskViewMode === "board"
                        ? "bg-[var(--color-ink)] text-[var(--color-on-ink)]"
                        : "text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
                    }`}
                  >
                    <Kanban aria-hidden={true} className="h-3 w-3" />
                    Board
                  </button>
                </div>
              </div>

              {taskViewMode === "table" ? (
                <TaskTable
                  tasks={filteredTasks}
                  focusedIdx={focusedTaskIdx}
                  repoNameById={repoNameById}
                  onSelect={setSelectedTaskId}
                  onCreateClick={() => setCreateTaskOpen(true)}
                />
              ) : (
                <TaskKanbanBoard
                  tasks={filteredTasks}
                  repoNameById={repoNameById}
                  onSelect={setSelectedTaskId}
                />
              )}
            </section>
          )}

          {/* 03 // REPOSITORIES */}
          {section === "repos" && (
            <section className="arch-panel">
              <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--color-border)] px-5 py-3.5">
                <p className="font-mono text-xs text-[var(--color-muted-foreground)]">
                  Select a repository to inspect <code className="text-[var(--color-foreground)]">repo_profile/v1</code>, baseline checks, and concurrency limits.
                </p>
                <button
                  type="button"
                  onClick={() => setOnboardOpen(true)}
                  className="inline-flex cursor-pointer items-center gap-1.5 rounded-[2px] bg-[var(--color-ink)] px-3.5 py-2 font-mono text-[11px] font-medium uppercase tracking-[0.06em] text-[var(--color-on-ink)] hover:bg-[var(--color-accent)]"
                >
                  <FolderPlus aria-hidden={true} className="h-3.5 w-3.5" />
                  Onboard Repository
                </button>
              </div>

              {filteredRepos.length === 0 ? (
                <div className="arch-hatch p-12 text-center font-mono text-xs text-[var(--color-muted-foreground)]">
                  No repositories onboarded yet.
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full text-left text-xs">
                    <thead>
                      <tr className="border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] font-mono text-[10px] uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]">
                        <th className="px-5 py-2.5 font-medium">Repository</th>
                        <th className="px-4 py-2.5 font-medium">Stack &amp; Sandbox Image</th>
                        <th className="px-4 py-2.5 font-medium">Onboarding</th>
                        <th className="px-4 py-2.5 font-medium">Baseline</th>
                        <th className="px-4 py-2.5 font-medium">Policy</th>
                        <th className="px-5 py-2.5 text-right font-medium">Inspect</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[var(--color-border)]">
                      {filteredRepos.map((r) => (
                        <tr
                          key={r.id}
                          onClick={() => setSelectedRepo(r)}
                          className="cursor-pointer transition-colors hover:bg-[var(--color-card-elevated)]"
                        >
                          <td className="px-5 py-3.5">
                            <div className="flex items-center gap-2 font-mono text-xs font-semibold text-[var(--color-foreground)]">
                              <FolderGit2
                                aria-hidden={true}
                                className="h-3.5 w-3.5 text-[var(--color-muted-foreground)]"
                              />
                              {r.full_name}
                            </div>
                            <div className="mt-0.5 font-mono text-[11px] text-[var(--color-muted-foreground)]">
                              branch: {r.default_branch}
                            </div>
                          </td>
                          <td className="px-4 py-3.5 font-mono text-[var(--color-muted-foreground)]">
                            <div>
                              {r.profile?.languages
                                .map((l) => `${l.name} ${l.version || ""}`)
                                .join(", ") || "—"}
                            </div>
                            <div className="mt-0.5 text-[11px] text-[var(--color-foreground)]">
                              {r.profile?.suggested_sandbox_image || "—"}
                            </div>
                          </td>
                          <td className="px-4 py-3.5">
                            <StatusBadge status={r.onboarding_status} />
                          </td>
                          <td className="px-4 py-3.5">
                            <StatusBadge status={r.baseline_status} />
                          </td>
                          <td className="px-4 py-3.5 font-mono tabular-nums text-[var(--color-muted-foreground)]">
                            slots={r.max_concurrent_tasks || 1} · repairs=
                            {r.default_max_repairs ?? 2}
                          </td>
                          <td className="px-5 py-3.5 text-right">
                            <span className="inline-flex items-center gap-1 rounded-[2px] border border-[var(--color-border-strong)] px-2.5 py-1 font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[var(--color-foreground)]">
                              <SlidersHorizontal aria-hidden={true} className="h-3 w-3" />
                              Policy
                            </span>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </section>
          )}

          {/* 04 // TRIGGERS & AUTONOMY */}
          {section === "triggers" && (
            <TriggersView
              budget={budget}
              triggers={triggers}
              triggerEvents={triggerEvents}
              repos={repos}
              repoNameById={repoNameById}
              demoMode={demoMode}
              searchQuery={search}
              onSelectTask={setSelectedTaskId}
              onToggleTrigger={handleToggleTrigger}
              onDeleteTrigger={handleDeleteTrigger}
              onCreatedTrigger={handleCreatedTrigger}
              onNotify={showToast}
            />
          )}

          {/* 05 // DURABLE WORKFLOW ENGINE */}
          {section === "workflows" && (
            <section className="arch-panel">
              <div className="border-b border-[var(--color-border)] px-5 py-3.5">
                <span className="section-eyebrow">POSTGRESQL FOR UPDATE SKIP LOCKED</span>
                <p className="mt-0.5 text-xs text-[var(--color-muted-foreground)]">
                  Crash-safe worker leases, checkpointed step replay, durable signals, and cancellation.
                </p>
              </div>

              {filteredWorkflows.length === 0 ? (
                <div className="arch-hatch p-12 text-center font-mono text-xs text-[var(--color-muted-foreground)]">
                  No workflow runs recorded yet.
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full text-left text-xs">
                    <thead>
                      <tr className="border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] font-mono text-[10px] uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]">
                        <th className="px-5 py-2.5 font-medium">Run ID</th>
                        <th className="px-4 py-2.5 font-medium">Kind</th>
                        <th className="px-4 py-2.5 font-medium">Status</th>
                        <th className="px-4 py-2.5 font-medium">Current Step</th>
                        <th className="px-4 py-2.5 font-medium">Priority / Attempt</th>
                        <th className="px-4 py-2.5 font-medium">Updated</th>
                        <th className="px-5 py-2.5 text-right font-medium">Action</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[var(--color-border)]">
                      {filteredWorkflows.map((w) => (
                        <tr
                          key={w.id}
                          className="transition-colors hover:bg-[var(--color-card-elevated)]"
                        >
                          <td className="px-5 py-3 font-mono text-[var(--color-foreground)]">
                            {w.task_id ? (
                              <button
                                type="button"
                                onClick={() => setSelectedTaskId(w.task_id!)}
                                className="cursor-pointer font-medium text-[var(--color-foreground)] underline decoration-[var(--color-border-strong)] underline-offset-2 hover:decoration-[var(--color-ink)]"
                              >
                                {w.id}
                              </button>
                            ) : (
                              w.id
                            )}
                          </td>
                          <td className="px-4 py-3 font-mono text-[var(--color-muted-foreground)]">
                            {w.kind}
                          </td>
                          <td className="px-4 py-3">
                            <StatusBadge status={w.status} />
                          </td>
                          <td className="px-4 py-3 font-mono text-[var(--color-foreground)]">
                            {w.current_step || "—"}
                          </td>
                          <td className="px-4 py-3 font-mono tabular-nums text-[var(--color-muted-foreground)]">
                            p={w.priority} · {w.attempt}/{w.max_attempts}
                          </td>
                          <td className="px-4 py-3 font-mono tabular-nums text-[var(--color-muted-foreground)]">
                            {formatRelativeTime(w.updated_at)}
                          </td>
                          <td className="px-5 py-3 text-right">
                            {["pending", "running", "waiting_signal"].includes(w.status) ? (
                              <button
                                type="button"
                                onClick={() => void handleCancelWorkflow(w.id)}
                                className="cursor-pointer rounded-[2px] border border-[var(--color-border-strong)] px-2.5 py-1 font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[var(--color-muted-foreground)] transition-colors hover:border-[var(--color-danger)] hover:text-[var(--color-danger-text)]"
                              >
                                Cancel
                              </button>
                            ) : (
                              <span className="font-mono text-[var(--color-muted-foreground)]">
                                —
                              </span>
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </section>
          )}
        </main>
      </div>

      {/* Overlays */}
      <CommandPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        tasks={tasks}
        repos={repos}
        workflows={workflows}
        demoMode={demoMode}
        theme={theme}
        onNavigate={setSection}
        onSelectTask={setSelectedTaskId}
        onSelectRepo={setSelectedRepo}
        onOpenNewTask={() => setCreateTaskOpen(true)}
        onOpenOnboardRepo={() => setOnboardOpen(true)}
        onRefresh={() => void refresh(false)}
        onToggleDemo={() => setDemoMode(!demoMode)}
        onToggleTheme={toggleTheme}
      />

      <TaskDetailDrawer
        taskId={selectedTaskId}
        demoMode={demoMode}
        repoNameById={repoNameById}
        currentUserLogin={authUser?.login}
        onClose={() => setSelectedTaskId(null)}
        onActionSuccess={(msg) => {
          showToast(msg);
          if (!demoMode) void refresh(true);
        }}
        onOptimisticStatus={optimisticUpdateTaskStatus}
        onOptimisticCancelWorkflow={optimisticCancelWorkflow}
      />

      <RepoDetailModal
        repo={selectedRepo}
        onClose={() => setSelectedRepo(null)}
        onUpdated={(msg) => {
          showToast(msg);
          if (selectedRepo) {
            optimisticUpdateRepoPolicy(
              selectedRepo.id,
              selectedRepo.max_concurrent_tasks,
              selectedRepo.default_max_repairs,
            );
          }
          if (!demoMode) void refresh(true);
        }}
      />

      <OnboardRepoModal
        open={onboardOpen}
        onClose={() => setOnboardOpen(false)}
        onCreated={(msg) => {
          showToast(msg);
          if (!demoMode) void refresh(true);
        }}
      />

      <CreateTaskModal
        open={createTaskOpen}
        repos={repos}
        onClose={() => setCreateTaskOpen(false)}
        onCreated={(msg, taskId) => {
          showToast(msg);
          setSelectedTaskId(taskId);
          if (!demoMode) void refresh(true);
        }}
      />
    </div>
  );
}

function TaskTable({
  tasks,
  focusedIdx,
  repoNameById,
  onSelect,
  onCreateClick,
}: {
  tasks: Task[];
  focusedIdx: number;
  repoNameById: Record<string, string>;
  onSelect: (id: string) => void;
  onCreateClick: () => void;
}) {
  if (tasks.length === 0) {
    return (
      <div className="arch-hatch p-12 text-center">
        <p className="font-mono text-xs uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]">
          NO TASKS MATCH CURRENT FILTER
        </p>
        <button
          type="button"
          onClick={onCreateClick}
          className="mt-4 inline-flex cursor-pointer items-center gap-1.5 rounded-[2px] bg-[var(--color-ink)] px-3.5 py-2 font-mono text-[11px] font-medium uppercase tracking-[0.06em] text-[var(--color-on-ink)] hover:bg-[var(--color-accent)]"
        >
          <Plus aria-hidden={true} className="h-3.5 w-3.5" />
          Submit Task
        </button>
      </div>
    );
  }

  return (
    <div className="overflow-x-auto">
      <table className="w-full text-left text-xs">
        <thead>
          <tr className="border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] font-mono text-[10px] uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]">
            <th className="px-5 py-2.5 font-medium">Task</th>
            <th className="px-4 py-2.5 font-medium">Repository</th>
            <th className="px-4 py-2.5 font-medium">Status</th>
            <th className="px-4 py-2.5 font-medium">Repairs</th>
            <th className="px-5 py-2.5 text-right font-medium">Updated</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-[var(--color-border)]">
          {tasks.map((t, idx) => (
            <tr
              key={t.id}
              onClick={() => onSelect(t.id)}
              className={`cursor-pointer transition-colors ${
                idx === focusedIdx
                  ? "bg-[var(--color-muted)]"
                  : "hover:bg-[var(--color-card-elevated)]"
              }`}
            >
              <td className="px-5 py-3.5">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-medium text-[var(--color-foreground)]">{t.title}</span>
                  {t.autonomy_mode === "auto_draft_pr" && (
                    <span className="inline-flex items-center gap-0.5 rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-muted)] px-1.5 py-0.5 font-mono text-[9px] font-medium uppercase tracking-[0.06em] text-[var(--color-foreground)]">
                      <Zap aria-hidden={true} className="h-2.5 w-2.5" />
                      AUTO
                    </span>
                  )}
                  {t.pr_number ? (
                    <span className="inline-flex items-center gap-0.5 rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card-elevated)] px-1.5 py-0.5 font-mono text-[9px] font-medium uppercase tracking-[0.06em] text-[var(--color-foreground)]">
                      <GitPullRequest aria-hidden={true} className="h-2.5 w-2.5" />
                      PR #{t.pr_number}
                    </span>
                  ) : null}
                  {t.priority >= 5 && (
                    <span className="rounded-[2px] border border-[var(--color-border-strong)] px-1.5 py-0.5 font-mono text-[9px] font-medium text-[var(--color-foreground)]">
                      P{t.priority}
                    </span>
                  )}
                </div>
                <div className="mt-1 flex flex-wrap items-center gap-2.5 font-mono text-[11px] text-[var(--color-muted-foreground)]">
                  <span>{t.id}</span>
                  {t.branch_name && (
                    <span className="inline-flex items-center gap-1 text-[var(--color-muted-foreground)]">
                      <GitBranch aria-hidden={true} className="h-3 w-3" />
                      {t.branch_name}
                    </span>
                  )}
                </div>
              </td>
              <td className="px-4 py-3.5 font-mono text-[var(--color-muted-foreground)]">
                {repoNameById[t.repository_id] || t.repository_id}
              </td>
              <td className="px-4 py-3.5">
                <StatusBadge status={t.status} />
              </td>
              <td className="px-4 py-3.5 font-mono tabular-nums text-[var(--color-muted-foreground)]">
                {t.repair_attempts}/{t.max_repair_attempts}
              </td>
              <td className="px-5 py-3.5 text-right font-mono tabular-nums text-[var(--color-muted-foreground)]">
                {formatRelativeTime(t.updated_at)}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function TaskKanbanBoard({
  tasks,
  repoNameById,
  onSelect,
}: {
  tasks: Task[];
  repoNameById: Record<string, string>;
  onSelect: (id: string) => void;
}) {
  const columns: { code: string; title: string; accent: string; statuses: Task["status"][] }[] = [
    {
      code: "01",
      title: "Intake",
      accent: "bg-[var(--color-dot-idle)]",
      statuses: ["queued", "analyzing"],
    },
    {
      code: "02",
      title: "Plan Gate",
      accent: "bg-[var(--color-warn)]",
      statuses: ["awaiting_plan_approval"],
    },
    {
      code: "03",
      title: "Executing",
      accent: "bg-[var(--color-ink)]",
      statuses: ["implementing", "verifying", "repairing", "reviewing", "creating_pr"],
    },
    {
      code: "04",
      title: "Escalated",
      accent: "bg-[var(--color-danger)]",
      statuses: ["needs_human", "failed", "rejected", "cancelled"],
    },
    {
      code: "05",
      title: "Draft PR",
      accent: "bg-[var(--color-ok)]",
      statuses: ["pr_created"],
    },
  ];

  return (
    <div className="grid grid-cols-1 gap-px bg-[var(--color-border)] md:grid-cols-2 xl:grid-cols-5">
      {columns.map((col) => {
        const colTasks = tasks.filter((t) => col.statuses.includes(t.status));
        return (
          <div key={col.title} className="flex min-h-[320px] flex-col bg-[var(--color-card-elevated)]">
            <div className="flex items-center justify-between border-b border-[var(--color-border)] bg-[var(--color-card)] px-3.5 py-2.5">
              <span className="flex items-center gap-2 font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-foreground)]">
                <span className={`h-1.5 w-1.5 ${col.accent}`} />
                {col.code} {col.title}
              </span>
              <span className="font-mono text-[11px] font-semibold tabular-nums text-[var(--color-muted-foreground)]">
                {colTasks.length}
              </span>
            </div>

            <div className="flex-1 space-y-2 p-2.5">
              {colTasks.length === 0 ? (
                <div className="arch-hatch border border-dashed border-[var(--color-border)] py-10 text-center font-mono text-[10px] uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]">
                  EMPTY
                </div>
              ) : (
                colTasks.map((t) => (
                  <button
                    key={t.id}
                    type="button"
                    onClick={() => onSelect(t.id)}
                    className="w-full cursor-pointer border border-[var(--color-border)] bg-[var(--color-card)] p-3 text-left transition-colors hover:border-[var(--color-ink)]"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <StatusBadge status={t.status} />
                      {t.priority >= 5 && (
                        <span className="font-mono text-[10px] font-semibold text-[var(--color-foreground)]">
                          P{t.priority}
                        </span>
                      )}
                    </div>
                    <p className="mt-2.5 line-clamp-2 text-xs font-medium leading-snug text-[var(--color-foreground)]">
                      {t.title}
                    </p>
                    <p className="mt-1.5 truncate font-mono text-[10px] text-[var(--color-muted-foreground)]">
                      {repoNameById[t.repository_id] || t.repository_id}
                    </p>
                    <div className="mt-2.5 flex items-center justify-between border-t border-[var(--color-border)] pt-2 font-mono text-[10px] tabular-nums text-[var(--color-muted-foreground)]">
                      <span>repairs {t.repair_attempts}/{t.max_repair_attempts}</span>
                      <span>{formatRelativeTime(t.updated_at)}</span>
                    </div>
                  </button>
                ))
              )}
            </div>
          </div>
        );
      })}
    </div>
  );
}

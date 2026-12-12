"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Activity,
  AlertTriangle,
  ChevronRight,
  CheckCircle2,
  FlaskConical,
  FolderGit2,
  FolderPlus,
  GitBranch,
  GitPullRequest,
  Kanban,
  LayoutGrid,
  LayoutList,
  ListChecks,
  LogOut,
  Menu,
  Moon,
  PanelLeft,
  PanelRight,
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

const SIDEBAR_STORAGE_KEY = "conductor:sidebar-collapsed";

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
      className="grid h-6 w-6 shrink-0 grid-cols-2 gap-[2px] rounded-[6px] bg-[var(--color-ink)] p-[3.5px]"
    >
      <span className="rounded-[1px] bg-[var(--color-on-ink)]" />
      <span className="rounded-[1px] bg-[var(--color-on-ink)]/30" />
      <span className="rounded-[1px] bg-[var(--color-on-ink)]/55" />
      <span className="rounded-[1px] bg-[var(--color-on-ink)]" />
    </span>
  );
}

function ControlPlaneShell() {
  const { theme, mounted: themeMounted, toggleTheme } = useTheme();
  const [section, setSection] = useState<NavSection>("overview");
  const [taskViewMode, setTaskViewMode] = useState<TaskViewMode>("table");
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);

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
    try {
      if (localStorage.getItem(SIDEBAR_STORAGE_KEY) === "1") {
        setSidebarCollapsed(true);
      }
    } catch {
      // Ignore storage access errors
    }
  }, []);

  const toggleSidebar = useCallback(() => {
    setSidebarCollapsed((prev) => {
      const next = !prev;
      try {
        localStorage.setItem(SIDEBAR_STORAGE_KEY, next ? "1" : "0");
      } catch {
        // Ignore storage errors
      }
      return next;
    });
  }, []);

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
        case "[":
          e.preventDefault();
          toggleSidebar();
          break;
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
    toggleSidebar,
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

  const handleToggleDemo = () => {
    const next = !demoMode;
    setDemoMode(next);
    showToast(
      next
        ? "Interactive Demo Mode enabled — inspect plans, live logs, triggers, and Draft PRs."
        : "Reconnected to live Conductor API mode.",
    );
  };

  const enabledTriggersCount = useMemo(
    () => triggers.filter((t) => t.enabled).length,
    [triggers],
  );

  const navItems: {
    id: NavSection;
    label: string;
    icon: React.ComponentType<{ className?: string; "aria-hidden"?: boolean }>;
    badge?: number;
    badgeTone?: "warn" | "neutral";
  }[] = [
    { id: "overview", label: "Overview", icon: LayoutGrid },
    {
      id: "tasks",
      label: "Tasks & Gates",
      icon: ListChecks,
      badge: pendingApprovals.length > 0 ? pendingApprovals.length : undefined,
      badgeTone: "warn",
    },
    { id: "repos", label: "Repositories", icon: FolderGit2, badge: repos.length || undefined },
    {
      id: "triggers",
      label: "Triggers",
      icon: Zap,
      badge: enabledTriggersCount > 0 ? enabledTriggersCount : undefined,
    },
    { id: "workflows", label: "Workflow Engine", icon: Activity },
  ];

  const sectionMeta: Record<NavSection, { title: string; subtitle: string }> = {
    overview: {
      title: "Operations & Telemetry",
      subtitle: "Live reliability metrics, human approval gates, and autonomous engineering pipelines.",
    },
    tasks: {
      title: "Engineering Tasks",
      subtitle: "Inspect structured plans, stream live logs, verify offline evidence, and review Draft PRs.",
    },
    repos: {
      title: "Repositories",
      subtitle: "Detected stack manifests, baseline health, model routing, and concurrency limits.",
    },
    triggers: {
      title: "Triggers & Guardrails",
      subtitle: "HMAC-SHA256 webhooks, recurring schedules, cooldowns, recursion caps, and UTC spend limits.",
    },
    workflows: {
      title: "Durable Workflows",
      subtitle: "PostgreSQL lease-locked execution, step checkpoint replay, and durable signal orchestration.",
    },
  };

  const statusDotClass = demoMode
    ? "bg-[var(--color-warn)]"
    : apiOnline === true
      ? "bg-[var(--color-ok)]"
      : apiOnline === false
        ? "bg-[var(--color-danger)]"
        : "bg-[var(--color-warn)]";

  const statusText = demoMode
    ? "Demo Sandbox"
    : apiOnline === true
      ? `Live · ${latencyMs ?? 1}ms`
      : apiOnline === false
        ? "Offline"
        : "Syncing";

  const renderSidebarNav = (collapsed: boolean) => (
    <div className="flex h-full flex-col justify-between">
      <nav
        aria-label="Main navigation"
        className={collapsed ? "flex flex-col items-center gap-1.5 pt-1" : "space-y-1 pt-1"}
      >
        {navItems.map((item) => {
          const Icon = item.icon;
          const active = section === item.id;

          if (collapsed) {
            return (
              <button
                key={item.id}
                type="button"
                title={item.badge ? `${item.label} (${item.badge})` : item.label}
                aria-label={item.label}
                aria-current={active ? "page" : undefined}
                onClick={() => {
                  setSection(item.id);
                  setMobileNavOpen(false);
                }}
                className={`relative flex h-10 w-10 cursor-pointer items-center justify-center rounded-xl transition-all focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)] ${
                  active
                    ? "bg-[var(--color-card)] text-[var(--color-foreground)] shadow-[var(--shadow-card)]"
                    : "text-[var(--color-muted-foreground)] hover:bg-[var(--color-chrome-pill)] hover:text-[var(--color-foreground)]"
                }`}
              >
                <Icon aria-hidden={true} className="h-[18px] w-[18px]" />
                {item.badge !== undefined && (
                  <span
                    aria-hidden={true}
                    className={`absolute right-1.5 top-1.5 h-2 w-2 rounded-full ring-2 ring-[var(--color-chrome)] ${
                      item.badgeTone === "warn"
                        ? "bg-[var(--color-warn)]"
                        : "bg-[var(--color-ink)]"
                    }`}
                  />
                )}
              </button>
            );
          }

          return (
            <button
              key={item.id}
              type="button"
              aria-current={active ? "page" : undefined}
              onClick={() => {
                setSection(item.id);
                setMobileNavOpen(false);
              }}
              className={`relative flex w-full cursor-pointer items-center justify-between rounded-xl px-3.5 py-2.5 text-left text-[13px] transition-all focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)] ${
                active
                  ? "bg-[var(--color-card)] font-semibold text-[var(--color-foreground)] shadow-[var(--shadow-card)]"
                  : "font-medium text-[var(--color-muted-foreground)] hover:bg-[var(--color-chrome-pill)]/75 hover:text-[var(--color-foreground)]"
              }`}
            >
              {active && (
                <span
                  aria-hidden={true}
                  className="absolute left-1.5 top-2.5 bottom-2.5 w-[2.5px] rounded-full bg-[var(--color-ink)]"
                />
              )}
              <span className="flex min-w-0 items-center gap-3">
                <Icon aria-hidden={true} className="h-4 w-4 shrink-0" />
                <span className="truncate">{item.label}</span>
              </span>

              {item.badge !== undefined && (
                <span
                  className={`rounded-full px-2 py-0.5 font-mono text-[10px] font-medium tabular-nums ${
                    item.badgeTone === "warn"
                      ? "bg-[var(--color-warn)]/15 text-[var(--color-foreground)]"
                      : "bg-[var(--color-chrome-pill)] text-[var(--color-muted-foreground)]"
                  }`}
                >
                  {item.badge}
                </span>
              )}
            </button>
          );
        })}
      </nav>

      {/* Bottom-left Collapse Toggle (Deel signature placement) */}
      <div className={collapsed ? "flex flex-col items-center gap-2 pt-3" : "flex items-center justify-between pt-3"}>
        <button
          type="button"
          onClick={toggleSidebar}
          title={collapsed ? "Expand sidebar ([)" : "Collapse sidebar ([)"}
          aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
          className="hidden h-9 w-9 cursor-pointer items-center justify-center rounded-xl text-[var(--color-muted-foreground)] transition-colors hover:bg-[var(--color-chrome-pill)] hover:text-[var(--color-foreground)] lg:inline-flex"
        >
          {collapsed ? (
            <PanelRight aria-hidden={true} className="h-4 w-4" />
          ) : (
            <PanelLeft aria-hidden={true} className="h-4 w-4" />
          )}
        </button>

        {!collapsed && (
          <span className="font-mono text-[10px] text-[var(--color-muted-foreground)]">
            {lastSyncedAt ? `Synced ${lastSyncedAt}` : "Conductor v2"}
          </span>
        )}
      </div>
    </div>
  );

  const meta = sectionMeta[section];

  return (
    <div className="flex h-screen w-screen flex-col overflow-hidden bg-[var(--color-chrome)]">
      {/* Stationary Full-Width Top Chrome Bar */}
      <header className="flex h-15 shrink-0 items-center justify-between gap-3 px-4 sm:px-5">
        {/* Left Brand Lockup */}
        <div className="flex shrink-0 items-center gap-2.5">
          <button
            type="button"
            onClick={() => setMobileNavOpen(true)}
            aria-label="Open navigation menu"
            className="inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg bg-[var(--color-chrome-pill)] text-[var(--color-foreground)] transition-colors hover:bg-[var(--color-chrome-pill-hover)] lg:hidden"
          >
            <Menu aria-hidden={true} className="h-4 w-4" />
          </button>

          <button
            type="button"
            onClick={() => setSection("overview")}
            className="flex cursor-pointer items-center gap-2.5 rounded-lg px-1 py-1 text-left transition-opacity hover:opacity-85"
          >
            <FactoryMark />
            <div className="flex items-center gap-1.5">
              <span className="font-sans text-[15px] font-semibold tracking-[-0.025em] text-[var(--color-foreground)]">
                Conductor
              </span>
              <span className="rounded-md border border-[var(--color-border-strong)] bg-[var(--color-card)] px-1.5 py-0.5 font-mono text-[9px] font-medium text-[var(--color-muted-foreground)]">
                v2
              </span>
            </div>
          </button>
        </div>

        {/* Clean Command / Filter Bar */}
        <div className="relative mx-auto hidden w-full max-w-md md:block lg:max-w-lg">
          <Search
            aria-hidden={true}
            className="pointer-events-none absolute left-3.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[var(--color-muted-foreground)]"
          />
          <input
            type="search"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            aria-label="Search tasks, repositories, or workflows"
            placeholder="Filter tasks, repos, workflows..."
            className="h-9 w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-card)]/80 pl-10 pr-14 text-xs text-[var(--color-foreground)] placeholder:text-[var(--color-muted-foreground)] transition-colors focus:border-[var(--color-border-strong)] focus:bg-[var(--color-card)] focus:outline-none"
          />
          <button
            type="button"
            onClick={() => setPaletteOpen(true)}
            title="Open Command Palette (⌘K)"
            className="kbd-chip absolute right-2 top-1/2 -translate-y-1/2 cursor-pointer"
          >
            ⌘K
          </button>
        </div>

        {/* Right Engineering Controls & Status Cluster */}
        <div className="flex shrink-0 items-center gap-2">
          <button
            type="button"
            onClick={() => setPaletteOpen(true)}
            aria-label="Open command palette"
            className="inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg border border-[var(--color-border)] bg-[var(--color-card)] text-[var(--color-foreground)] md:hidden"
          >
            <Search aria-hidden={true} className="h-3.5 w-3.5" />
          </button>

          <button
            type="button"
            onClick={handleToggleDemo}
            title={demoMode ? "Demo Sandbox: ON (click to switch to live API)" : "Enable Demo Sandbox"}
            aria-label="Toggle Demo Sandbox"
            aria-pressed={demoMode}
            className={`inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border px-2.5 text-[11px] font-medium transition-colors ${
              demoMode
                ? "border-[var(--color-ink)] bg-[var(--color-ink)] text-[var(--color-on-ink)]"
                : "border-[var(--color-border)] bg-[var(--color-card)] text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
            }`}
          >
            <FlaskConical aria-hidden={true} className="h-3.5 w-3.5" />
            <span className="hidden sm:inline">{demoMode ? "Demo On" : "Demo"}</span>
          </button>

          {/* Compact Segmented Utility Group */}
          <div className="inline-flex h-8 items-center overflow-hidden rounded-lg border border-[var(--color-border)] bg-[var(--color-card)]">
            <button
              type="button"
              onClick={toggleTheme}
              aria-label={theme === "dark" ? "Switch to light mode" : "Switch to dark mode"}
              title={theme === "dark" ? "Light mode (T)" : "Dark mode (T)"}
              className="inline-flex h-full w-8 cursor-pointer items-center justify-center text-[var(--color-muted-foreground)] transition-colors hover:bg-[var(--color-muted)] hover:text-[var(--color-foreground)]"
            >
              {themeMounted && theme === "dark" ? (
                <Sun aria-hidden={true} className="h-3.5 w-3.5" />
              ) : (
                <Moon aria-hidden={true} className="h-3.5 w-3.5" />
              )}
            </button>
            <button
              type="button"
              onClick={() => setAutoRefresh((v) => !v)}
              aria-pressed={autoRefresh}
              title={autoRefresh ? "5s Auto-Sync: ON (click to pause)" : "5s Auto-Sync: Paused"}
              className="hidden h-full w-8 cursor-pointer items-center justify-center border-l border-[var(--color-border)] text-[var(--color-muted-foreground)] transition-colors hover:bg-[var(--color-muted)] hover:text-[var(--color-foreground)] sm:inline-flex"
            >
              {autoRefresh ? (
                <Pause aria-hidden={true} className="h-3 w-3 text-[var(--color-foreground)]" />
              ) : (
                <Play aria-hidden={true} className="h-3 w-3" />
              )}
            </button>
            <button
              type="button"
              onClick={() => void refresh(false)}
              aria-label="Sync control plane"
              title="Sync now (R)"
              className="inline-flex h-full w-8 cursor-pointer items-center justify-center border-l border-[var(--color-border)] text-[var(--color-muted-foreground)] transition-colors hover:bg-[var(--color-muted)] hover:text-[var(--color-foreground)]"
            >
              <RefreshCw
                aria-hidden={true}
                className={`h-3.5 w-3.5 ${refreshing ? "animate-spin" : ""}`}
              />
            </button>
          </div>

          {/* Live Engine / Operator Status Chip */}
          <div className="hidden h-8 items-center gap-2 rounded-lg border border-[var(--color-border)] bg-[var(--color-card)] px-2.5 sm:inline-flex">
            <span className={`h-1.5 w-1.5 rounded-full ${statusDotClass}`} />
            <span className="font-mono text-[11px] font-medium text-[var(--color-foreground)]">
              {authUser ? `@${authUser.login}` : statusText}
            </span>
            {authEnabled && authUser && (
              <button
                type="button"
                onClick={() => void handleSignOut()}
                title="Sign out"
                aria-label="Sign out"
                className="ml-0.5 inline-flex h-5 w-5 cursor-pointer items-center justify-center rounded text-[var(--color-muted-foreground)] transition-colors hover:bg-[var(--color-muted)] hover:text-[var(--color-foreground)]"
              >
                <LogOut aria-hidden={true} className="h-3 w-3" />
              </button>
            )}
          </div>
        </div>
      </header>

      {/* Lower Body: Stationary Sidebar + Independently Scrolling Rounded Sheet */}
      <div className="flex min-h-0 flex-1 overflow-hidden">
        {/* Stationary Collapsible Sidebar (Desktop — NEVER scrolls with main content) */}
        <aside
          className={`hidden shrink-0 flex-col px-3 pb-4 transition-[width] duration-200 ease-out lg:flex ${
            sidebarCollapsed ? "w-[68px]" : "w-[228px]"
          }`}
        >
          {renderSidebarNav(sidebarCollapsed)}
        </aside>

        {/* Mobile Drawer Sidebar */}
        {mobileNavOpen && (
          <div
            className="fixed inset-0 z-40 flex bg-[var(--color-backdrop)] p-3 backdrop-blur-[2px] lg:hidden"
            onClick={(e) => {
              if (e.target === e.currentTarget) setMobileNavOpen(false);
            }}
          >
            <div className="relative flex h-full w-[256px] flex-col rounded-2xl bg-[var(--color-chrome)] p-4 shadow-[var(--shadow-popover)]">
              <div className="mb-4 flex items-center justify-between">
                <div className="flex items-center gap-2">
                  <FactoryMark />
                  <span className="font-sans text-sm font-semibold tracking-[-0.02em] text-[var(--color-foreground)]">
                    Conductor
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => setMobileNavOpen(false)}
                  aria-label="Close navigation menu"
                  className="cursor-pointer rounded-full bg-[var(--color-chrome-pill)] p-1.5 text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
                >
                  <X aria-hidden={true} className="h-4 w-4" />
                </button>
              </div>
              <div className="min-h-0 flex-1">{renderSidebarNav(false)}</div>
            </div>
          </div>
        )}

        {/* Independently Scrolling Detached Main Sheet */}
        <main className="min-w-0 flex-1 overflow-y-auto bg-[var(--color-sheet)] lg:rounded-tl-[18px] lg:border-l lg:border-t lg:border-[var(--color-border)]">
          <div className="mx-auto w-full max-w-[1320px] space-y-6 p-5 sm:p-8">
            {/* Clean Sheet Header + Right Action Pills (Deel Quick Actions style) */}
            <div className="flex flex-wrap items-center justify-between gap-4">
              <div>
                <h1 className="font-sans text-2xl font-semibold tracking-[-0.035em] text-[var(--color-foreground)] sm:text-[30px]">
                  {meta.title}
                </h1>
                <p className="mt-1 text-sm text-[var(--color-muted-foreground)]">
                  {meta.subtitle}
                </p>
              </div>

              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setOnboardOpen(true)}
                  className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-full border border-[var(--color-border)] bg-[var(--color-card)] px-4 text-xs font-medium text-[var(--color-foreground)] shadow-2xs transition-colors hover:bg-[var(--color-card-elevated)]"
                >
                  <FolderPlus aria-hidden={true} className="h-3.5 w-3.5" />
                  Onboard Repo
                </button>

                <button
                  type="button"
                  onClick={() => setCreateTaskOpen(true)}
                  className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-full bg-[var(--color-ink)] px-4 text-xs font-medium text-[var(--color-on-ink)] shadow-2xs transition-colors hover:bg-[var(--color-ink-hover)]"
                >
                  <Plus aria-hidden={true} className="h-3.5 w-3.5" />
                  New Task
                </button>
              </div>
            </div>

            {/* Toast */}
            {toast && (
              <div
                role="status"
                className={`flex items-center justify-between rounded-2xl border bg-[var(--color-card)] px-4 py-3 text-xs shadow-[var(--shadow-card)] ${
                  toast.kind === "ok"
                    ? "border-[var(--color-border)] text-[var(--color-foreground)]"
                    : "border-[var(--color-danger)]/40 text-[var(--color-danger-text)]"
                }`}
              >
                <span className="flex items-center gap-2.5 font-medium">
                  {toast.kind === "ok" ? (
                    <CheckCircle2 aria-hidden={true} className="h-4 w-4 shrink-0 text-[var(--color-ok)]" />
                  ) : (
                    <AlertTriangle aria-hidden={true} className="h-4 w-4 shrink-0 text-[var(--color-danger)]" />
                  )}
                  {toast.message}
                </span>
                <button
                  type="button"
                  onClick={() => setToast(null)}
                  aria-label="Dismiss notification"
                  className="cursor-pointer rounded-lg p-1 opacity-70 hover:bg-[var(--color-muted)] hover:opacity-100"
                >
                  <X aria-hidden={true} className="h-3.5 w-3.5" />
                </button>
              </div>
            )}

            {/* Offline Notice */}
            {apiOnline === false && !demoMode && (
              <div className="arch-panel flex flex-wrap items-center justify-between gap-4 px-5 py-4">
                <div className="min-w-0">
                  <div className="text-sm font-semibold text-[var(--color-foreground)]">
                    Conductor API is offline
                  </div>
                  <p className="mt-0.5 text-xs text-[var(--color-muted-foreground)]">
                    Start{" "}
                    <code className="rounded-md bg-[var(--color-muted)] px-1.5 py-0.5 font-mono text-[11px] text-[var(--color-foreground)]">
                      make up &amp;&amp; make run-api
                    </code>{" "}
                    or explore the full control plane immediately in Demo Sandbox mode.
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() => setDemoMode(true)}
                  className="cursor-pointer rounded-full bg-[var(--color-ink)] px-4 py-2 text-xs font-medium text-[var(--color-on-ink)] transition-colors hover:bg-[var(--color-ink-hover)]"
                >
                  Launch Demo Mode
                </button>
              </div>
            )}

            {/* Daily Budget Circuit Breaker Banner */}
            {budget?.budget_exceeded && (
              <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-[var(--color-danger)]/40 bg-[var(--color-card)] px-5 py-3.5 text-xs text-[var(--color-foreground)] shadow-[var(--shadow-card)]">
                <div className="flex items-center gap-2.5">
                  <AlertTriangle aria-hidden={true} className="h-4 w-4 shrink-0 text-[var(--color-danger)]" />
                  <span>
                    <strong className="text-[var(--color-danger-text)]">Daily budget cap reached:</strong>{" "}
                    Spend (${budget.daily_spend_usd.toFixed(2)}) hit the $
                    {budget.daily_budget_cap_usd.toFixed(2)} UTC cap. Autonomous trigger intake is paused.
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => setSection("triggers")}
                  className="cursor-pointer rounded-full border border-[var(--color-border-strong)] px-3.5 py-1.5 text-xs font-medium text-[var(--color-foreground)] hover:bg-[var(--color-muted)]"
                >
                  Inspect Guardrails
                </button>
              </div>
            )}

            {/* 01 // OVERVIEW */}
            {section === "overview" && (
              <>
                {pendingApprovals.length > 0 && (
                  <section className="arch-panel p-5">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="flex items-center gap-2 text-sm font-semibold text-[var(--color-foreground)]">
                        <span className="h-2 w-2 rounded-full bg-[var(--color-warn)]" />
                        {pendingApprovals.length} implementation plan(s) awaiting sign-off
                      </span>
                      <button
                        type="button"
                        onClick={() => {
                          setTaskStatusFilter("awaiting_plan_approval");
                          setSection("tasks");
                        }}
                        className="inline-flex cursor-pointer items-center gap-1 text-xs font-medium text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
                      >
                        View queue
                        <ChevronRight aria-hidden={true} className="h-3.5 w-3.5" />
                      </button>
                    </div>

                    <div className="mt-3.5 grid grid-cols-1 gap-3 md:grid-cols-2">
                      {pendingApprovals.map((t) => (
                        <button
                          key={t.id}
                          type="button"
                          onClick={() => setSelectedTaskId(t.id)}
                          className="group flex cursor-pointer items-center justify-between gap-4 rounded-xl border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-4 py-3.5 text-left transition-colors hover:border-[var(--color-border-strong)] hover:bg-[var(--color-card)]"
                        >
                          <div className="min-w-0">
                            <p className="truncate text-sm font-medium text-[var(--color-foreground)]">
                              {t.title}
                            </p>
                            <p className="mt-1 font-mono text-[11px] text-[var(--color-muted-foreground)]">
                              {repoNameById[t.repository_id] || t.repository_id} · priority {t.priority}
                            </p>
                          </div>
                          <span className="shrink-0 rounded-full bg-[var(--color-ink)] px-3.5 py-1.5 text-xs font-medium text-[var(--color-on-ink)] transition-colors group-hover:bg-[var(--color-ink-hover)]">
                            Review
                          </span>
                        </button>
                      ))}
                    </div>
                  </section>
                )}

                <TelemetryCharts
                  metrics={metrics}
                  tasks={tasks}
                  loading={loading}
                  onFilterStatus={(status) => {
                    setTaskStatusFilter(status);
                    setSection("tasks");
                  }}
                />

                <div className="grid grid-cols-1 gap-5 xl:grid-cols-12">
                  {/* Soft Deel Tray: Recent Tasks */}
                  <section className="arch-tray xl:col-span-8">
                    <div className="mb-3 flex items-center justify-between px-1">
                      <button
                        type="button"
                        onClick={() => setSection("tasks")}
                        className="inline-flex cursor-pointer items-center gap-1.5 text-sm font-semibold text-[var(--color-foreground)] hover:opacity-75"
                      >
                        Recent tasks
                        <span className="rounded-full bg-[var(--color-card)] px-2 py-0.5 font-mono text-[11px] font-medium text-[var(--color-muted-foreground)]">
                          {tasks.length}
                        </span>
                        <ChevronRight aria-hidden={true} className="h-4 w-4 text-[var(--color-muted-foreground)]" />
                      </button>
                    </div>
                    <div className="arch-panel">
                      <TaskTable
                        tasks={filteredTasks.slice(0, 8)}
                        focusedIdx={focusedTaskIdx}
                        repoNameById={repoNameById}
                        onSelect={setSelectedTaskId}
                        onCreateClick={() => setCreateTaskOpen(true)}
                      />
                    </div>
                  </section>

                  {/* Soft Deel Tray: Repositories */}
                  <section className="arch-tray xl:col-span-4">
                    <div className="mb-3 flex items-center justify-between px-1">
                      <button
                        type="button"
                        onClick={() => setSection("repos")}
                        className="inline-flex cursor-pointer items-center gap-1.5 text-sm font-semibold text-[var(--color-foreground)] hover:opacity-75"
                      >
                        Repositories
                        <span className="rounded-full bg-[var(--color-card)] px-2 py-0.5 font-mono text-[11px] font-medium text-[var(--color-muted-foreground)]">
                          {repos.length}
                        </span>
                        <ChevronRight aria-hidden={true} className="h-4 w-4 text-[var(--color-muted-foreground)]" />
                      </button>
                    </div>

                    <div className="arch-panel">
                      {filteredRepos.length === 0 ? (
                        <div className="arch-hatch p-8 text-center text-xs text-[var(--color-muted-foreground)]">
                          No repositories onboarded yet.
                        </div>
                      ) : (
                        <ul className="divide-y divide-[var(--color-border)]">
                          {filteredRepos.slice(0, 6).map((r) => (
                            <li key={r.id}>
                              <button
                                type="button"
                                onClick={() => setSelectedRepo(r)}
                                className="flex w-full cursor-pointer items-center justify-between gap-3 px-4 py-3.5 text-left transition-colors hover:bg-[var(--color-card-elevated)]"
                              >
                                <div className="min-w-0">
                                  <p className="truncate font-mono text-xs font-semibold text-[var(--color-foreground)]">
                                    {r.full_name}
                                  </p>
                                  <p className="mt-0.5 text-xs text-[var(--color-muted-foreground)]">
                                    {r.profile?.languages[0]?.name || "unknown"} ·{" "}
                                    {r.max_concurrent_tasks || 1} slot
                                    {(r.max_concurrent_tasks || 1) === 1 ? "" : "s"}
                                  </p>
                                </div>
                                <StatusBadge status={r.baseline_status} />
                              </button>
                            </li>
                          ))}
                        </ul>
                      )}
                    </div>
                  </section>
                </div>
              </>
            )}

            {/* 02 // TASKS & PLAN APPROVALS */}
            {section === "tasks" && (
              <section className="arch-panel">
                <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] px-5 py-3.5">
                  <div className="flex flex-wrap gap-1.5">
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
                        className={`cursor-pointer rounded-full border px-3 py-1 text-xs font-medium capitalize transition-colors ${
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
                    className="inline-flex rounded-full border border-[var(--color-border)] bg-[var(--color-card)] p-0.5"
                  >
                    <button
                      type="button"
                      onClick={() => setTaskViewMode("table")}
                      className={`inline-flex cursor-pointer items-center gap-1.5 rounded-full px-3 py-1 text-xs font-medium transition-colors ${
                        taskViewMode === "table"
                          ? "bg-[var(--color-ink)] text-[var(--color-on-ink)]"
                          : "text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
                      }`}
                    >
                      <LayoutList aria-hidden={true} className="h-3.5 w-3.5" />
                      Table
                    </button>
                    <button
                      type="button"
                      onClick={() => setTaskViewMode("board")}
                      className={`inline-flex cursor-pointer items-center gap-1.5 rounded-full px-3 py-1 text-xs font-medium transition-colors ${
                        taskViewMode === "board"
                          ? "bg-[var(--color-ink)] text-[var(--color-on-ink)]"
                          : "text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
                      }`}
                    >
                      <Kanban aria-hidden={true} className="h-3.5 w-3.5" />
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
                <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--color-border)] px-5 py-4">
                  <p className="text-xs text-[var(--color-muted-foreground)]">
                    Select a repository to inspect{" "}
                    <code className="rounded bg-[var(--color-muted)] px-1.5 py-0.5 font-mono text-[11px] text-[var(--color-foreground)]">
                      repo_profile/v1
                    </code>
                    , baseline checks, model routing, and concurrency limits.
                  </p>
                  <button
                    type="button"
                    onClick={() => setOnboardOpen(true)}
                    className="inline-flex cursor-pointer items-center gap-1.5 rounded-full bg-[var(--color-ink)] px-4 py-2 text-xs font-medium text-[var(--color-on-ink)] transition-colors hover:bg-[var(--color-ink-hover)]"
                  >
                    <FolderPlus aria-hidden={true} className="h-3.5 w-3.5" />
                    Onboard Repository
                  </button>
                </div>

                {filteredRepos.length === 0 ? (
                  <div className="arch-hatch p-12 text-center text-xs text-[var(--color-muted-foreground)]">
                    No repositories onboarded yet.
                  </div>
                ) : (
                  <div className="overflow-x-auto">
                    <table className="w-full text-left text-xs">
                      <thead>
                        <tr className="border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] text-[11px] font-medium text-[var(--color-muted-foreground)]">
                          <th className="px-5 py-3 font-medium">Repository</th>
                          <th className="px-4 py-3 font-medium">Stack &amp; Sandbox Image</th>
                          <th className="px-4 py-3 font-medium">Onboarding</th>
                          <th className="px-4 py-3 font-medium">Baseline</th>
                          <th className="px-4 py-3 font-medium">Policy</th>
                          <th className="px-5 py-3 text-right font-medium">Manage</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-[var(--color-border)]">
                        {filteredRepos.map((r) => (
                          <tr
                            key={r.id}
                            onClick={() => setSelectedRepo(r)}
                            className="cursor-pointer transition-colors hover:bg-[var(--color-card-elevated)]"
                          >
                            <td className="px-5 py-4">
                              <div className="flex items-center gap-2 font-mono text-xs font-semibold text-[var(--color-foreground)]">
                                <FolderGit2
                                  aria-hidden={true}
                                  className="h-4 w-4 text-[var(--color-muted-foreground)]"
                                />
                                {r.full_name}
                              </div>
                              <div className="mt-0.5 font-mono text-[11px] text-[var(--color-muted-foreground)]">
                                branch: {r.default_branch}
                              </div>
                            </td>
                            <td className="px-4 py-4 font-mono text-[var(--color-muted-foreground)]">
                              <div>
                                {r.profile?.languages
                                  .map((l) => `${l.name} ${l.version || ""}`)
                                  .join(", ") || "—"}
                              </div>
                              <div className="mt-0.5 text-[11px] text-[var(--color-foreground)]">
                                {r.profile?.suggested_sandbox_image || "—"}
                              </div>
                            </td>
                            <td className="px-4 py-4">
                              <StatusBadge status={r.onboarding_status} />
                            </td>
                            <td className="px-4 py-4">
                              <StatusBadge status={r.baseline_status} />
                            </td>
                            <td className="px-4 py-4 font-mono tabular-nums text-[var(--color-muted-foreground)]">
                              slots={r.max_concurrent_tasks || 1} · repairs=
                              {r.default_max_repairs ?? 2}
                            </td>
                            <td className="px-5 py-4 text-right">
                              <span className="inline-flex items-center gap-1.5 rounded-full border border-[var(--color-border-strong)] px-3 py-1 text-[11px] font-medium text-[var(--color-foreground)]">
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
                <div className="border-b border-[var(--color-border)] px-5 py-4">
                  <h2 className="text-sm font-semibold text-[var(--color-foreground)]">
                    PostgreSQL Durable Queue
                  </h2>
                  <p className="mt-0.5 text-xs text-[var(--color-muted-foreground)]">
                    Crash-safe worker leases (<code className="font-mono">FOR UPDATE SKIP LOCKED</code>), checkpointed step replay, and durable signals.
                  </p>
                </div>

                {filteredWorkflows.length === 0 ? (
                  <div className="arch-hatch p-12 text-center text-xs text-[var(--color-muted-foreground)]">
                    No workflow runs recorded yet.
                  </div>
                ) : (
                  <div className="overflow-x-auto">
                    <table className="w-full text-left text-xs">
                      <thead>
                        <tr className="border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] text-[11px] font-medium text-[var(--color-muted-foreground)]">
                          <th className="px-5 py-3 font-medium">Run ID</th>
                          <th className="px-4 py-3 font-medium">Kind</th>
                          <th className="px-4 py-3 font-medium">Status</th>
                          <th className="px-4 py-3 font-medium">Current Step</th>
                          <th className="px-4 py-3 font-medium">Priority / Attempt</th>
                          <th className="px-4 py-3 font-medium">Updated</th>
                          <th className="px-5 py-3 text-right font-medium">Action</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-[var(--color-border)]">
                        {filteredWorkflows.map((w) => (
                          <tr
                            key={w.id}
                            className="transition-colors hover:bg-[var(--color-card-elevated)]"
                          >
                            <td className="px-5 py-3.5 font-mono text-[var(--color-foreground)]">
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
                            <td className="px-4 py-3.5 font-mono text-[var(--color-muted-foreground)]">
                              {w.kind}
                            </td>
                            <td className="px-4 py-3.5">
                              <StatusBadge status={w.status} />
                            </td>
                            <td className="px-4 py-3.5 font-mono text-[var(--color-foreground)]">
                              {w.current_step || "—"}
                            </td>
                            <td className="px-4 py-3.5 font-mono tabular-nums text-[var(--color-muted-foreground)]">
                              p={w.priority} · {w.attempt}/{w.max_attempts}
                            </td>
                            <td className="px-4 py-3.5 font-mono tabular-nums text-[var(--color-muted-foreground)]">
                              {formatRelativeTime(w.updated_at)}
                            </td>
                            <td className="px-5 py-3.5 text-right">
                              {["pending", "running", "waiting_signal"].includes(w.status) ? (
                                <button
                                  type="button"
                                  onClick={() => void handleCancelWorkflow(w.id)}
                                  className="cursor-pointer rounded-full border border-[var(--color-border-strong)] px-3 py-1 text-[11px] font-medium text-[var(--color-muted-foreground)] transition-colors hover:border-[var(--color-danger)] hover:text-[var(--color-danger-text)]"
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
          </div>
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
        onToggleDemo={handleToggleDemo}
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
        <p className="text-sm font-medium text-[var(--color-muted-foreground)]">
          No tasks match the current filter
        </p>
        <button
          type="button"
          onClick={onCreateClick}
          className="mt-4 inline-flex cursor-pointer items-center gap-1.5 rounded-full bg-[var(--color-ink)] px-4 py-2 text-xs font-medium text-[var(--color-on-ink)] transition-colors hover:bg-[var(--color-ink-hover)]"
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
          <tr className="border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] text-[11px] font-medium text-[var(--color-muted-foreground)]">
            <th className="px-5 py-3 font-medium">Task</th>
            <th className="px-4 py-3 font-medium">Repository</th>
            <th className="px-4 py-3 font-medium">Status</th>
            <th className="px-4 py-3 font-medium">Repairs</th>
            <th className="px-5 py-3 text-right font-medium">Updated</th>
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
              <td className="px-5 py-4">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-[13px] font-medium text-[var(--color-foreground)]">
                    {t.title}
                  </span>
                  {t.autonomy_mode === "auto_draft_pr" && (
                    <span className="inline-flex items-center gap-0.5 rounded-full border border-[var(--color-border-strong)] bg-[var(--color-muted)] px-2 py-0.5 font-mono text-[10px] font-medium text-[var(--color-foreground)]">
                      <Zap aria-hidden={true} className="h-2.5 w-2.5" />
                      Auto
                    </span>
                  )}
                  {t.pr_number ? (
                    <span className="inline-flex items-center gap-0.5 rounded-full border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 font-mono text-[10px] font-medium text-[var(--color-foreground)]">
                      <GitPullRequest aria-hidden={true} className="h-2.5 w-2.5" />
                      PR #{t.pr_number}
                    </span>
                  ) : null}
                  {t.priority >= 5 && (
                    <span className="rounded-full border border-[var(--color-border-strong)] px-2 py-0.5 font-mono text-[10px] font-medium text-[var(--color-foreground)]">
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
              <td className="px-4 py-4 font-mono text-[var(--color-muted-foreground)]">
                {repoNameById[t.repository_id] || t.repository_id}
              </td>
              <td className="px-4 py-4">
                <StatusBadge status={t.status} />
              </td>
              <td className="px-4 py-4 font-mono tabular-nums text-[var(--color-muted-foreground)]">
                {t.repair_attempts}/{t.max_repair_attempts}
              </td>
              <td className="px-5 py-4 text-right font-mono tabular-nums text-[var(--color-muted-foreground)]">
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
  const columns: { title: string; accent: string; statuses: Task["status"][] }[] = [
    {
      title: "Intake",
      accent: "bg-[var(--color-dot-idle)]",
      statuses: ["queued", "analyzing"],
    },
    {
      title: "Plan Gate",
      accent: "bg-[var(--color-warn)]",
      statuses: ["awaiting_plan_approval"],
    },
    {
      title: "Executing",
      accent: "bg-[var(--color-ink)]",
      statuses: ["implementing", "verifying", "repairing", "reviewing", "creating_pr"],
    },
    {
      title: "Escalated",
      accent: "bg-[var(--color-danger)]",
      statuses: ["needs_human", "failed", "rejected", "cancelled"],
    },
    {
      title: "Draft PR",
      accent: "bg-[var(--color-ok)]",
      statuses: ["pr_created"],
    },
  ];

  return (
    <div className="grid grid-cols-1 gap-3 p-4 md:grid-cols-2 xl:grid-cols-5">
      {columns.map((col) => {
        const colTasks = tasks.filter((t) => col.statuses.includes(t.status));
        return (
          <div
            key={col.title}
            className="flex min-h-[340px] flex-col rounded-2xl border border-[var(--color-border)] bg-[var(--color-tray)] p-2.5"
          >
            <div className="flex items-center justify-between px-2 py-2">
              <span className="flex items-center gap-2 text-xs font-semibold text-[var(--color-foreground)]">
                <span className={`h-2 w-2 rounded-full ${col.accent}`} />
                {col.title}
              </span>
              <span className="rounded-full bg-[var(--color-card)] px-2 py-0.5 font-mono text-[11px] font-medium tabular-nums text-[var(--color-muted-foreground)]">
                {colTasks.length}
              </span>
            </div>

            <div className="mt-1 flex-1 space-y-2">
              {colTasks.length === 0 ? (
                <div className="arch-hatch rounded-xl border border-dashed border-[var(--color-border)] py-10 text-center text-xs text-[var(--color-muted-foreground)]">
                  Empty
                </div>
              ) : (
                colTasks.map((t) => (
                  <button
                    key={t.id}
                    type="button"
                    onClick={() => onSelect(t.id)}
                    className="w-full cursor-pointer rounded-xl border border-[var(--color-border)] bg-[var(--color-card)] p-3.5 text-left shadow-xs transition-colors hover:border-[var(--color-border-strong)]"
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
                      <span>
                        repairs {t.repair_attempts}/{t.max_repair_attempts}
                      </span>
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

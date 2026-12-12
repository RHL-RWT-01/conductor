"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Activity,
  AlertTriangle,
  ArrowUpRight,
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
  PanelLeftClose,
  PanelLeftOpen,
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
      className="grid h-7 w-7 shrink-0 grid-cols-2 gap-[2px] rounded-[7px] bg-[var(--color-ink)] p-[4px]"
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

  const sectionMeta: Record<NavSection, { label: string; title: string; subtitle: string }> = {
    overview: {
      label: "Overview",
      title: "Operations & Telemetry",
      subtitle: "Live reliability metrics, human approval gates, and active engineering pipelines.",
    },
    tasks: {
      label: "Tasks & Gates",
      title: "Engineering Tasks",
      subtitle: "Inspect structured plans, stream live logs, verify offline evidence, and review Draft PRs.",
    },
    repos: {
      label: "Repositories",
      title: "Onboarded Repositories",
      subtitle: "Detected stack manifests, baseline check health, model routing, and concurrency limits.",
    },
    triggers: {
      label: "Triggers",
      title: "Webhooks, Schedules & Guardrails",
      subtitle: "HMAC-SHA256 inbound routing, deduplication cooldowns, recursion caps, and UTC spend limits.",
    },
    workflows: {
      label: "Workflow Engine",
      title: "Durable Workflow Runs",
      subtitle: "PostgreSQL lease-locked execution, step checkpoint replay, and durable signal orchestration.",
    },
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

  const renderSidebarContent = (collapsed: boolean) => {
    const statusDotClass = demoMode
      ? "bg-[var(--color-warn)]"
      : apiOnline === true
        ? "bg-[var(--color-ok)]"
        : apiOnline === false
          ? "bg-[var(--color-danger)]"
          : "bg-[var(--color-warn)]";

    const statusLabel = demoMode
      ? "Demo Sandbox"
      : apiOnline === true
        ? `API Live · ${latencyMs ?? 1}ms`
        : apiOnline === false
          ? "API Offline"
          : "Connecting...";

    return (
      <div className="flex h-full flex-col justify-between bg-[var(--color-card)]">
        <div className="flex flex-col">
          {/* Brand Header + Collapse Toggle */}
          <div
            className={`flex h-16 items-center border-b border-[var(--color-border)] ${
              collapsed ? "justify-center px-2" : "justify-between px-4"
            }`}
          >
            {collapsed ? (
              <button
                type="button"
                onClick={toggleSidebar}
                title="Expand sidebar ([)"
                aria-label="Expand sidebar"
                className="group relative flex h-10 w-10 cursor-pointer items-center justify-center rounded-xl transition-colors hover:bg-[var(--color-muted)]"
              >
                <FactoryMark />
              </button>
            ) : (
              <>
                <div className="flex min-w-0 items-center gap-2.5">
                  <FactoryMark />
                  <div className="min-w-0 leading-tight">
                    <div className="flex items-center gap-1.5">
                      <span className="truncate font-sans text-sm font-semibold tracking-[-0.02em] text-[var(--color-foreground)]">
                        Conductor
                      </span>
                      <span className="rounded-full border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-1.5 py-0.2 font-mono text-[9px] font-medium text-[var(--color-muted-foreground)]">
                        v2
                      </span>
                    </div>
                    <div className="truncate text-[11px] text-[var(--color-muted-foreground)]">
                      Control Plane
                    </div>
                  </div>
                </div>

                <button
                  type="button"
                  onClick={toggleSidebar}
                  title="Collapse sidebar ([)"
                  aria-label="Collapse sidebar"
                  className="hidden h-8 w-8 cursor-pointer items-center justify-center rounded-lg text-[var(--color-muted-foreground)] transition-colors hover:bg-[var(--color-muted)] hover:text-[var(--color-foreground)] lg:inline-flex"
                >
                  <PanelLeftClose aria-hidden={true} className="h-4 w-4" />
                </button>
              </>
            )}
          </div>

          {/* Quick Command Trigger */}
          <div className={collapsed ? "flex flex-col items-center gap-1.5 p-2.5" : "p-3"}>
            {collapsed && (
              <button
                type="button"
                onClick={toggleSidebar}
                title="Expand sidebar ([)"
                aria-label="Expand sidebar"
                className="flex h-10 w-10 cursor-pointer items-center justify-center rounded-xl text-[var(--color-muted-foreground)] transition-colors hover:bg-[var(--color-muted)] hover:text-[var(--color-foreground)]"
              >
                <PanelLeftOpen aria-hidden={true} className="h-4 w-4" />
              </button>
            )}

            <button
              type="button"
              onClick={() => {
                setPaletteOpen(true);
                setMobileNavOpen(false);
              }}
              title={collapsed ? "Quick search (⌘K)" : undefined}
              aria-label="Open command palette"
              className={
                collapsed
                  ? "flex h-10 w-10 cursor-pointer items-center justify-center rounded-xl border border-[var(--color-border)] bg-[var(--color-card-elevated)] text-[var(--color-muted-foreground)] transition-colors hover:border-[var(--color-border-strong)] hover:text-[var(--color-foreground)]"
                  : "flex w-full cursor-pointer items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-3 py-2 text-xs text-[var(--color-muted-foreground)] transition-colors hover:border-[var(--color-border-strong)] hover:text-[var(--color-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
              }
            >
              <span className="flex items-center gap-2">
                <Search aria-hidden={true} className="h-3.5 w-3.5 shrink-0" />
                {!collapsed && <span>Quick search...</span>}
              </span>
              {!collapsed && <span className="kbd-chip">⌘K</span>}
            </button>
          </div>

          {/* Navigation */}
          <nav
            aria-label="Main navigation"
            className={collapsed ? "flex flex-col items-center gap-1.5 px-2.5 py-1" : "space-y-1 px-3 py-1"}
          >
            {!collapsed && (
              <div className="px-2.5 pb-1 pt-1 text-[11px] font-medium text-[var(--color-muted-foreground)]">
                Workspace
              </div>
            )}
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
                    className={`relative flex h-10 w-10 cursor-pointer items-center justify-center rounded-xl transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)] ${
                      active
                        ? "bg-[var(--color-ink)] text-[var(--color-on-ink)] shadow-xs"
                        : "text-[var(--color-muted-foreground)] hover:bg-[var(--color-muted)] hover:text-[var(--color-foreground)]"
                    }`}
                  >
                    <Icon aria-hidden={true} className="h-[18px] w-[18px]" />
                    {item.badge !== undefined && (
                      <span
                        aria-hidden={true}
                        className={`absolute right-1.5 top-1.5 h-2 w-2 rounded-full ring-2 ring-[var(--color-card)] ${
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
                  className={`flex w-full cursor-pointer items-center justify-between rounded-xl px-3 py-2.5 text-left text-[13px] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)] ${
                    active
                      ? "bg-[var(--color-ink)] font-medium text-[var(--color-on-ink)] shadow-xs"
                      : "font-medium text-[var(--color-muted-foreground)] hover:bg-[var(--color-muted)] hover:text-[var(--color-foreground)]"
                  }`}
                >
                  <span className="flex min-w-0 items-center gap-2.5">
                    <Icon aria-hidden={true} className="h-4 w-4 shrink-0" />
                    <span className="truncate">{item.label}</span>
                  </span>

                  {item.badge !== undefined && (
                    <span
                      className={`rounded-full px-2 py-0.5 font-mono text-[10px] font-medium tabular-nums ${
                        active
                          ? "bg-white/15 text-[var(--color-on-ink)]"
                          : item.badgeTone === "warn"
                            ? "border border-[var(--color-warn)]/30 bg-[var(--color-card-elevated)] text-[var(--color-foreground)]"
                            : "bg-[var(--color-muted)] text-[var(--color-muted-foreground)]"
                      }`}
                    >
                      {item.badge}
                    </span>
                  )}
                </button>
              );
            })}
          </nav>
        </div>

        {/* Soft Detached Sidebar Footer */}
        <div className={collapsed ? "flex flex-col items-center gap-2 border-t border-[var(--color-border)] p-2.5" : "p-3"}>
          {collapsed ? (
            <>
              <div
                title={`${statusLabel}${lastSyncedAt ? ` · Synced ${lastSyncedAt}` : ""}`}
                className="flex h-9 w-9 items-center justify-center rounded-xl border border-[var(--color-border)] bg-[var(--color-card-elevated)]"
              >
                <span className={`h-2 w-2 rounded-full ${statusDotClass}`} />
              </div>

              <button
                type="button"
                onClick={handleToggleDemo}
                title={demoMode ? "Demo Sandbox: ON (click to exit)" : "Enable Demo Sandbox"}
                aria-label="Toggle Demo Sandbox"
                className={`flex h-9 w-9 cursor-pointer items-center justify-center rounded-xl border transition-colors ${
                  demoMode
                    ? "border-[var(--color-ink)] bg-[var(--color-ink)] text-[var(--color-on-ink)]"
                    : "border-[var(--color-border)] bg-[var(--color-card-elevated)] text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
                }`}
              >
                <FlaskConical aria-hidden={true} className="h-4 w-4" />
              </button>

              {authEnabled && authUser && (
                <button
                  type="button"
                  onClick={() => void handleSignOut()}
                  title={`Sign out (@${authUser.login})`}
                  aria-label="Sign out"
                  className="flex h-9 w-9 cursor-pointer items-center justify-center rounded-xl border border-[var(--color-border)] text-[var(--color-muted-foreground)] transition-colors hover:border-[var(--color-border-strong)] hover:text-[var(--color-foreground)]"
                >
                  <LogOut aria-hidden={true} className="h-4 w-4" />
                </button>
              )}
            </>
          ) : (
            <div className="space-y-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-card-elevated)] p-3">
              <div className="flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-2 text-xs font-medium text-[var(--color-foreground)]">
                  <span className={`h-2 w-2 shrink-0 rounded-full ${statusDotClass}`} />
                  <span className="truncate">{statusLabel}</span>
                </span>
              </div>

              {lastSyncedAt && (
                <p className="font-mono text-[10px] text-[var(--color-muted-foreground)]">
                  Synced {lastSyncedAt}
                </p>
              )}

              {/* Pill Switch for Demo Sandbox */}
              <div className="flex items-center justify-between gap-2 border-t border-[var(--color-border)] pt-2.5">
                <span className="inline-flex items-center gap-1.5 text-xs text-[var(--color-muted-foreground)]">
                  <FlaskConical aria-hidden={true} className="h-3.5 w-3.5" />
                  Demo Sandbox
                </span>
                <button
                  type="button"
                  role="switch"
                  aria-checked={demoMode}
                  onClick={handleToggleDemo}
                  className={`relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full border transition-colors ${
                    demoMode
                      ? "border-[var(--color-ink)] bg-[var(--color-ink)]"
                      : "border-[var(--color-border-strong)] bg-[var(--color-muted)]"
                  }`}
                >
                  <span
                    className={`inline-block h-3.5 w-3.5 rounded-full transition-transform ${
                      demoMode
                        ? "translate-x-[18px] bg-[var(--color-on-ink)]"
                        : "translate-x-[2px] bg-[var(--color-muted-foreground)]"
                    }`}
                  />
                </button>
              </div>

              {authEnabled && authUser && (
                <div className="flex items-center justify-between gap-2 border-t border-[var(--color-border)] pt-2.5">
                  <div className="flex min-w-0 items-center gap-2">
                    <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-[var(--color-ink)] font-mono text-[10px] font-semibold uppercase text-[var(--color-on-ink)]">
                      {authUser.login.slice(0, 2)}
                    </span>
                    <span className="truncate text-xs font-medium text-[var(--color-foreground)]">
                      @{authUser.login}
                    </span>
                  </div>
                  <button
                    type="button"
                    onClick={() => void handleSignOut()}
                    title="Sign out"
                    aria-label="Sign out"
                    className="inline-flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-lg text-[var(--color-muted-foreground)] transition-colors hover:bg-[var(--color-muted)] hover:text-[var(--color-foreground)]"
                  >
                    <LogOut aria-hidden={true} className="h-3.5 w-3.5" />
                  </button>
                </div>
              )}

              <div className="flex flex-wrap items-center gap-2 border-t border-[var(--color-border)] pt-2.5 text-[10px] text-[var(--color-muted-foreground)]">
                <span className="inline-flex items-center gap-1">
                  <span className="kbd-chip">C</span> Task
                </span>
                <span className="inline-flex items-center gap-1">
                  <span className="kbd-chip">[</span> Rail
                </span>
                <span className="inline-flex items-center gap-1">
                  <span className="kbd-chip">T</span> Theme
                </span>
              </div>
            </div>
          )}
        </div>
      </div>
    );
  };

  const meta = sectionMeta[section];

  return (
    <div className="min-h-screen bg-[var(--color-background)] p-2.5 sm:p-3.5 lg:flex lg:items-start lg:gap-3.5">
      {/* Detached Collapsible Floating Sidebar (Desktop) */}
      <aside
        className={`hidden shrink-0 transition-[width] duration-200 ease-out lg:block ${
          sidebarCollapsed ? "w-[72px]" : "w-[252px]"
        }`}
      >
        <div className="sticky top-3.5 h-[calc(100vh-1.75rem)] overflow-hidden rounded-2xl border border-[var(--color-border)] bg-[var(--color-card)] shadow-[var(--shadow-shell)]">
          {renderSidebarContent(sidebarCollapsed)}
        </div>
      </aside>

      {/* Detached Floating Drawer Sidebar (Mobile) */}
      {mobileNavOpen && (
        <div
          className="fixed inset-0 z-40 flex bg-[var(--color-backdrop)] p-3 backdrop-blur-[2px] lg:hidden"
          onClick={(e) => {
            if (e.target === e.currentTarget) setMobileNavOpen(false);
          }}
        >
          <div className="relative h-full w-[264px] overflow-hidden rounded-2xl border border-[var(--color-border)] bg-[var(--color-card)] shadow-[var(--shadow-popover)]">
            <button
              type="button"
              onClick={() => setMobileNavOpen(false)}
              aria-label="Close navigation menu"
              className="absolute right-3 top-4 z-10 cursor-pointer rounded-lg border border-[var(--color-border)] p-1.5 text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
            >
              <X aria-hidden={true} className="h-4 w-4" />
            </button>
            {renderSidebarContent(false)}
          </div>
        </div>
      )}

      {/* Detached Floating Main Workspace Container */}
      <div className="flex min-h-[calc(100vh-1.75rem)] min-w-0 flex-1 flex-col overflow-clip rounded-2xl border border-[var(--color-border)] bg-[var(--color-card)] shadow-[var(--shadow-shell)]">
        {/* Deel-Style Sticky Header */}
        <header className="sticky top-0 z-30 flex h-16 items-center justify-between gap-3 border-b border-[var(--color-border)] bg-[var(--color-card)]/90 px-4 backdrop-blur-md sm:px-6">
          <div className="flex min-w-0 items-center gap-3">
            <button
              type="button"
              onClick={() => setMobileNavOpen(true)}
              aria-label="Open navigation menu"
              className="inline-flex h-9 w-9 cursor-pointer items-center justify-center rounded-xl border border-[var(--color-border)] text-[var(--color-muted-foreground)] hover:bg-[var(--color-muted)] hover:text-[var(--color-foreground)] lg:hidden"
            >
              <Menu aria-hidden={true} className="h-4 w-4" />
            </button>

            <div className="hidden items-center gap-2 text-sm md:flex">
              <span className="font-medium text-[var(--color-muted-foreground)]">Conductor</span>
              <span className="text-[var(--color-border-strong)]">/</span>
              <span className="font-semibold text-[var(--color-foreground)]">{meta.label}</span>
            </div>

            <div className="relative w-44 sm:w-64">
              <Search
                aria-hidden={true}
                className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[var(--color-muted-foreground)]"
              />
              <input
                type="search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                aria-label="Filter current view"
                placeholder="Filter view..."
                className="w-full rounded-full border border-[var(--color-border)] bg-[var(--color-card-elevated)] py-1.5 pl-9 pr-3 text-xs text-[var(--color-foreground)] placeholder:text-[var(--color-muted-foreground)] transition-colors focus-visible:border-[var(--color-ink)] focus-visible:outline-none"
              />
            </div>
          </div>

          <div className="flex items-center gap-2">
            {demoMode && (
              <span className="hidden items-center gap-1.5 rounded-full border border-[var(--color-border-strong)] bg-[var(--color-muted)] px-2.5 py-1 text-[11px] font-medium text-[var(--color-foreground)] sm:inline-flex">
                <span className="h-1.5 w-1.5 rounded-full bg-[var(--color-warn)]" />
                Demo
              </span>
            )}

            <button
              type="button"
              onClick={toggleTheme}
              aria-label={theme === "dark" ? "Switch to light mode" : "Switch to dark mode"}
              title={theme === "dark" ? "Light mode (T)" : "Dark mode (T)"}
              className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-full border border-[var(--color-border)] bg-[var(--color-card)] px-3 text-xs font-medium text-[var(--color-muted-foreground)] transition-colors hover:border-[var(--color-border-strong)] hover:bg-[var(--color-card-elevated)] hover:text-[var(--color-foreground)]"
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
              title="Toggle 5-second auto sync"
              className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-full border border-[var(--color-border)] bg-[var(--color-card)] px-3 text-xs font-medium text-[var(--color-muted-foreground)] transition-colors hover:border-[var(--color-border-strong)] hover:bg-[var(--color-card-elevated)] hover:text-[var(--color-foreground)]"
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
              title="Sync now (R)"
              className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-full border border-[var(--color-border)] bg-[var(--color-card)] px-3 text-xs font-medium text-[var(--color-foreground)] transition-colors hover:border-[var(--color-border-strong)] hover:bg-[var(--color-card-elevated)]"
            >
              <RefreshCw
                aria-hidden={true}
                className={`h-3.5 w-3.5 ${refreshing ? "animate-spin" : ""}`}
              />
              <span className="hidden md:inline">Sync</span>
            </button>

            <button
              type="button"
              onClick={() => setOnboardOpen(true)}
              className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-full border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3.5 text-xs font-medium text-[var(--color-foreground)] transition-colors hover:bg-[var(--color-card-elevated)]"
            >
              <FolderPlus aria-hidden={true} className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">Onboard</span>
            </button>

            <button
              type="button"
              onClick={() => setCreateTaskOpen(true)}
              className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-full bg-[var(--color-ink)] px-4 text-xs font-medium text-[var(--color-on-ink)] transition-colors hover:bg-[var(--color-ink-hover)]"
            >
              <Plus aria-hidden={true} className="h-3.5 w-3.5" />
              New Task
            </button>
          </div>
        </header>

        {/* Airy Workspace Content */}
        <main className="flex-1 bg-[var(--color-card-elevated)]/45 p-5 sm:p-7">
          <div className="mx-auto w-full max-w-[1380px] space-y-6">
            {/* Clean Editorial Section Header */}
            <div className="flex flex-wrap items-end justify-between gap-4">
              <div>
                <h1 className="font-sans text-2xl font-semibold tracking-[-0.03em] text-[var(--color-foreground)] sm:text-[26px]">
                  {meta.title}
                </h1>
                <p className="mt-1 text-sm text-[var(--color-muted-foreground)]">
                  {meta.subtitle}
                </p>
              </div>
              <div className="hidden items-center gap-2 rounded-full border border-[var(--color-border)] bg-[var(--color-card)] px-3 py-1 font-mono text-[11px] text-[var(--color-muted-foreground)] sm:inline-flex">
                <span className="h-1.5 w-1.5 rounded-full bg-[var(--color-ok)]" />
                Docker --network=none · PostgreSQL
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
              <div className="arch-terminal flex flex-wrap items-center justify-between gap-4 px-5 py-4 text-xs">
                <div>
                  <span className="font-mono text-[10px] font-medium uppercase tracking-[0.08em] text-[var(--color-terminal-subtle)]">
                    Connection Offline
                  </span>
                  <p className="mt-1 text-sm text-[var(--color-terminal-fg)]/85">
                    <strong className="text-[var(--color-terminal-fg)]">Conductor API is unreachable.</strong>{" "}
                    Start{" "}
                    <code className="rounded-md border border-white/15 bg-white/5 px-1.5 py-0.5 font-mono text-xs text-[var(--color-terminal-fg)]">
                      make up &amp;&amp; make run-api
                    </code>{" "}
                    or explore the workspace right now in Demo Sandbox mode.
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() => setDemoMode(true)}
                  className="cursor-pointer rounded-full bg-white px-4 py-2 text-xs font-medium text-[#111113] transition-colors hover:bg-neutral-200"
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
                    {budget.daily_budget_cap_usd.toFixed(2)} UTC cap. Autonomous webhook &amp; scheduled
                    intake is paused.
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
                  <section className="arch-panel">
                    <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] px-5 py-3.5">
                      <span className="flex items-center gap-2 text-xs font-semibold text-[var(--color-foreground)]">
                        <span className="h-2 w-2 rounded-full bg-[var(--color-warn)]" />
                        Action Required — {pendingApprovals.length} plan(s) awaiting your sign-off
                      </span>
                      <button
                        type="button"
                        onClick={() => {
                          setTaskStatusFilter("awaiting_plan_approval");
                          setSection("tasks");
                        }}
                        className="inline-flex cursor-pointer items-center gap-1 text-xs font-medium text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
                      >
                        Open gate queue
                        <ArrowUpRight aria-hidden={true} className="h-3.5 w-3.5" />
                      </button>
                    </div>

                    <div className="grid grid-cols-1 gap-3 p-4 md:grid-cols-2">
                      {pendingApprovals.map((t) => (
                        <button
                          key={t.id}
                          type="button"
                          onClick={() => setSelectedTaskId(t.id)}
                          className="group flex cursor-pointer items-center justify-between gap-4 rounded-xl border border-[var(--color-border)] bg-[var(--color-card)] px-4 py-3.5 text-left transition-colors hover:border-[var(--color-border-strong)] hover:bg-[var(--color-card-elevated)]"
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
                            Review Plan
                          </span>
                        </button>
                      ))}
                    </div>
                  </section>
                )}

                <div className="grid grid-cols-1 gap-5 xl:grid-cols-12">
                  <section className="arch-panel xl:col-span-8">
                    <div className="flex items-center justify-between border-b border-[var(--color-border)] px-5 py-4">
                      <div>
                        <h2 className="text-sm font-semibold text-[var(--color-foreground)]">
                          Recent Engineering Tasks
                        </h2>
                        <p className="mt-0.5 text-xs text-[var(--color-muted-foreground)]">
                          Active runs, plan gates, and delivered Draft PRs
                        </p>
                      </div>
                      <button
                        type="button"
                        onClick={() => setSection("tasks")}
                        className="inline-flex cursor-pointer items-center gap-1 rounded-full border border-[var(--color-border)] px-3 py-1 text-xs font-medium text-[var(--color-muted-foreground)] transition-colors hover:border-[var(--color-border-strong)] hover:text-[var(--color-foreground)]"
                      >
                        View all ({tasks.length})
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
                    <div className="flex items-center justify-between border-b border-[var(--color-border)] px-5 py-4">
                      <div>
                        <h2 className="text-sm font-semibold text-[var(--color-foreground)]">
                          Repositories
                        </h2>
                        <p className="mt-0.5 text-xs text-[var(--color-muted-foreground)]">
                          Connected codebases &amp; baselines
                        </p>
                      </div>
                      <button
                        type="button"
                        onClick={() => setSection("repos")}
                        className="inline-flex cursor-pointer items-center gap-1 rounded-full border border-[var(--color-border)] px-3 py-1 text-xs font-medium text-[var(--color-muted-foreground)] transition-colors hover:border-[var(--color-border-strong)] hover:text-[var(--color-foreground)]"
                      >
                        All ({repos.length})
                        <ArrowUpRight aria-hidden={true} className="h-3.5 w-3.5" />
                      </button>
                    </div>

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
                              className="flex w-full cursor-pointer items-center justify-between gap-3 px-5 py-3.5 text-left transition-colors hover:bg-[var(--color-card-elevated)]"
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
            className="flex min-h-[340px] flex-col rounded-2xl border border-[var(--color-border)] bg-[var(--color-card-elevated)] p-2.5"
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

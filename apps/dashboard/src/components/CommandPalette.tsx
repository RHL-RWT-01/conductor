"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import {
  Activity,
  CornerDownLeft,
  FolderGit2,
  FolderPlus,
  LayoutDashboard,
  ListChecks,
  Moon,
  Plus,
  RefreshCw,
  Search,
  Sparkles,
  Sun,
  Terminal,
  Zap,
} from "lucide-react";
import type { Repository, Task, WorkflowRun } from "@/lib/types";
import type { ThemeMode } from "@/lib/useTheme";
import { StatusBadge } from "./StatusBadge";

export interface CommandItem {
  id: string;
  group: "Actions" | "Navigate" | "Tasks" | "Repositories" | "Workflows";
  title: string;
  subtitle?: string;
  status?: string;
  shortcut?: string;
  keywords: string;
  icon: React.ComponentType<{ className?: string; "aria-hidden"?: boolean }>;
  onSelect: () => void;
}

interface CommandPaletteProps {
  open: boolean;
  onClose: () => void;
  tasks: Task[];
  repos: Repository[];
  workflows: WorkflowRun[];
  demoMode: boolean;
  theme: ThemeMode;
  onNavigate: (section: "overview" | "tasks" | "repos" | "triggers" | "workflows") => void;
  onSelectTask: (taskId: string) => void;
  onSelectRepo: (repo: Repository) => void;
  onOpenNewTask: () => void;
  onOpenOnboardRepo: () => void;
  onRefresh: () => void;
  onToggleDemo: () => void;
  onToggleTheme: () => void;
}

export function CommandPalette({
  open,
  onClose,
  tasks,
  repos,
  workflows,
  demoMode,
  theme,
  onNavigate,
  onSelectTask,
  onSelectRepo,
  onOpenNewTask,
  onOpenOnboardRepo,
  onRefresh,
  onToggleDemo,
  onToggleTheme,
}: CommandPaletteProps) {
  const [query, setQuery] = useState("");
  const [activeIdx, setActiveIdx] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!open) return;
    setQuery("");
    setActiveIdx(0);
    requestAnimationFrame(() => inputRef.current?.focus());
  }, [open]);

  const items = useMemo<CommandItem[]>(() => {
    const base: CommandItem[] = [
      {
        id: "act-new-task",
        group: "Actions",
        title: "Submit New Engineering Task",
        subtitle: "Create from GitHub issue # or manual specification",
        shortcut: "C",
        keywords: "create submit task issue new",
        icon: Plus,
        onSelect: () => {
          onClose();
          onOpenNewTask();
        },
      },
      {
        id: "act-onboard-repo",
        group: "Actions",
        title: "Onboard GitHub Repository",
        subtitle: "Sync bare mirror, detect stack, run baseline checks",
        shortcut: "O",
        keywords: "onboard repository connect github",
        icon: FolderPlus,
        onSelect: () => {
          onClose();
          onOpenOnboardRepo();
        },
      },
      {
        id: "act-refresh",
        group: "Actions",
        title: "Force Sync Control Plane",
        subtitle: "Revalidate metrics, tasks, repos, triggers, and workflows",
        shortcut: "R",
        keywords: "refresh reload sync",
        icon: RefreshCw,
        onSelect: () => {
          onClose();
          onRefresh();
        },
      },
      {
        id: "act-theme",
        group: "Actions",
        title: theme === "dark" ? "Switch to Light Theme" : "Switch to Dark Theme",
        subtitle: "Toggle minimalist monochrome appearance",
        shortcut: "T",
        keywords: "theme dark light mode appearance",
        icon: theme === "dark" ? Sun : Moon,
        onSelect: () => {
          onClose();
          onToggleTheme();
        },
      },
      {
        id: "act-demo",
        group: "Actions",
        title: demoMode ? "Exit Demo Sandbox" : "Launch Demo Sandbox",
        subtitle: demoMode
          ? "Reconnect to live Conductor API backend"
          : "Explore full pipeline & triggers with realistic fixtures",
        keywords: "demo preview sample sandbox",
        icon: Sparkles,
        onSelect: () => {
          onClose();
          onToggleDemo();
        },
      },
      {
        id: "nav-overview",
        group: "Navigate",
        title: "01 / Overview & Telemetry",
        keywords: "overview metrics home dashboard",
        icon: LayoutDashboard,
        onSelect: () => {
          onNavigate("overview");
          onClose();
        },
      },
      {
        id: "nav-tasks",
        group: "Navigate",
        title: "02 / Tasks & Plan Gates",
        keywords: "tasks approvals plans board kanban",
        icon: ListChecks,
        onSelect: () => {
          onNavigate("tasks");
          onClose();
        },
      },
      {
        id: "nav-repos",
        group: "Navigate",
        title: "03 / Onboarded Repositories",
        keywords: "repositories repos policies baselines",
        icon: FolderGit2,
        onSelect: () => {
          onNavigate("repos");
          onClose();
        },
      },
      {
        id: "nav-triggers",
        group: "Navigate",
        title: "04 / Triggers & Autonomy",
        subtitle: "Webhooks, schedules, HMAC secrets & budget breaker",
        keywords: "triggers webhooks sentry github schedule autonomy budget",
        icon: Zap,
        onSelect: () => {
          onNavigate("triggers");
          onClose();
        },
      },
      {
        id: "nav-workflows",
        group: "Navigate",
        title: "05 / Durable Workflow Engine",
        keywords: "workflows steps signals leases",
        icon: Terminal,
        onSelect: () => {
          onNavigate("workflows");
          onClose();
        },
      },
    ];

    const taskItems: CommandItem[] = tasks.slice(0, 15).map((t) => ({
      id: `task-${t.id}`,
      group: "Tasks",
      title: t.title,
      subtitle: `${t.id}${t.branch_name ? ` · ${t.branch_name}` : ""}`,
      status: t.status,
      keywords: `${t.title} ${t.id} ${t.status} ${t.branch_name || ""}`,
      icon: ListChecks,
      onSelect: () => {
        onSelectTask(t.id);
        onClose();
      },
    }));

    const repoItems: CommandItem[] = repos.slice(0, 10).map((r) => ({
      id: `repo-${r.id}`,
      group: "Repositories",
      title: r.full_name,
      subtitle: `${r.default_branch} · slots=${r.max_concurrent_tasks || 1}`,
      status: r.baseline_status,
      keywords: `${r.full_name} ${r.id} ${r.profile?.languages.map((l) => l.name).join(" ") || ""}`,
      icon: FolderGit2,
      onSelect: () => {
        onSelectRepo(r);
        onClose();
      },
    }));

    const wfItems: CommandItem[] = workflows.slice(0, 8).map((w) => ({
      id: `wf-${w.id}`,
      group: "Workflows",
      title: `${w.id} (${w.kind})`,
      subtitle: w.current_step ? `step: ${w.current_step}` : `attempt ${w.attempt}/${w.max_attempts}`,
      status: w.status,
      keywords: `${w.id} ${w.kind} ${w.status} ${w.current_step || ""}`,
      icon: Activity,
      onSelect: () => {
        if (w.task_id) {
          onSelectTask(w.task_id);
        } else {
          onNavigate("workflows");
        }
        onClose();
      },
    }));

    return [...base, ...taskItems, ...repoItems, ...wfItems];
  }, [
    tasks,
    repos,
    workflows,
    demoMode,
    theme,
    onClose,
    onNavigate,
    onSelectTask,
    onSelectRepo,
    onOpenNewTask,
    onOpenOnboardRepo,
    onRefresh,
    onToggleDemo,
    onToggleTheme,
  ]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return items.slice(0, 14);
    const terms = q.split(/\s+/).filter(Boolean);
    return items
      .filter((item) => {
        const hay = `${item.title} ${item.subtitle || ""} ${item.keywords} ${item.group}`.toLowerCase();
        return terms.every((term) => hay.includes(term));
      })
      .slice(0, 14);
  }, [items, query]);

  useEffect(() => {
    setActiveIdx(0);
  }, [query]);

  if (!open) return null;

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      onClose();
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      setActiveIdx((i) => (filtered.length ? (i + 1) % filtered.length : 0));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setActiveIdx((i) =>
        filtered.length ? (i - 1 + filtered.length) % filtered.length : 0,
      );
    } else if (e.key === "Enter" && filtered[activeIdx]) {
      e.preventDefault();
      filtered[activeIdx].onSelect();
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-[var(--color-backdrop)] px-4 pt-[12vh] backdrop-blur-[2px]"
      role="dialog"
      aria-modal="true"
      aria-label="Command palette"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        onKeyDown={handleKeyDown}
        className="w-full max-w-xl overflow-hidden rounded-2xl border border-[var(--color-border)] bg-[var(--color-card)] shadow-[var(--shadow-popover)]"
      >
        <div className="flex items-center gap-3 border-b border-[var(--color-border)] px-4 py-3.5">
          <Search aria-hidden={true} className="h-4 w-4 shrink-0 text-[var(--color-muted-foreground)]" />
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Jump to task, repository, workflow, or run a command..."
            aria-label="Command palette search"
            className="w-full bg-transparent font-mono text-xs text-[var(--color-foreground)] placeholder:text-[var(--color-muted-foreground)] focus:outline-none"
          />
          <span className="kbd-chip">ESC</span>
        </div>

        <div className="max-h-[380px] overflow-y-auto divide-y divide-[var(--color-border)]">
          {filtered.length === 0 ? (
            <div className="py-12 text-center font-mono text-xs text-[var(--color-muted-foreground)]">
              No matching commands or entities for &ldquo;{query}&rdquo;.
            </div>
          ) : (
            <ul role="listbox" aria-label="Command results" className="divide-y divide-[var(--color-border)]/70">
              {filtered.map((item, idx) => {
                const Icon = item.icon;
                const active = idx === activeIdx;
                return (
                  <li key={item.id} role="option" aria-selected={active}>
                    <button
                      type="button"
                      onMouseEnter={() => setActiveIdx(idx)}
                      onClick={item.onSelect}
                      className={`relative flex w-full cursor-pointer items-center justify-between gap-3 px-4 py-2.5 text-left transition-colors ${
                        active
                          ? "bg-[var(--color-card-elevated)] text-[var(--color-foreground)]"
                          : "bg-[var(--color-card)] text-[var(--color-foreground)]"
                      }`}
                    >
                      {active && (
                        <span
                          aria-hidden={true}
                          className="absolute inset-y-0 left-0 w-[2px] bg-[var(--color-ink)]"
                        />
                      )}
                      <div className="flex min-w-0 items-center gap-3">
                        <span
                          className={`flex h-8 w-8 shrink-0 items-center justify-center rounded-xl border ${
                            active
                              ? "border-[var(--color-ink)] bg-[var(--color-ink)] text-[var(--color-on-ink)]"
                              : "border-[var(--color-border)] bg-[var(--color-card-elevated)] text-[var(--color-muted-foreground)]"
                          }`}
                        >
                          <Icon aria-hidden={true} className="h-3.5 w-3.5" />
                        </span>
                        <div className="min-w-0">
                          <div className="flex items-center gap-2">
                            <span className="truncate text-xs font-medium">{item.title}</span>
                            <span className="border border-[var(--color-border)] bg-[var(--color-muted)] px-1.5 py-0.5 font-mono text-[9px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]">
                              {item.group}
                            </span>
                          </div>
                          {item.subtitle && (
                            <p className="truncate font-mono text-[11px] text-[var(--color-muted-foreground)]">
                              {item.subtitle}
                            </p>
                          )}
                        </div>
                      </div>

                      <div className="flex shrink-0 items-center gap-2">
                        {item.status && <StatusBadge status={item.status} />}
                        {item.shortcut && <span className="kbd-chip">{item.shortcut}</span>}
                        {active && (
                          <CornerDownLeft
                            aria-hidden={true}
                            className="h-3.5 w-3.5 text-[var(--color-foreground)]"
                          />
                        )}
                      </div>
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
        </div>

        <div className="flex items-center justify-between border-t border-[var(--color-border)] bg-[var(--color-card-elevated)] px-4 py-2.5 text-[11px] text-[var(--color-muted-foreground)]">
          <div className="flex items-center gap-3">
            <span className="inline-flex items-center gap-1">
              <span className="kbd-chip">↑</span>
              <span className="kbd-chip">↓</span> Navigate
            </span>
            <span className="inline-flex items-center gap-1">
              <span className="kbd-chip">↵</span> Select
            </span>
          </div>
          <span className="font-mono text-[10px]">Conductor · ⌘K</span>
        </div>
      </div>
    </div>
  );
}

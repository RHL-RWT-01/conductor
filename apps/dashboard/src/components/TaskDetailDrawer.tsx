"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Activity,
  AlertTriangle,
  ArrowDownToLine,
  Check,
  CheckCircle2,
  Clipboard,
  Code2,
  Cpu,
  ExternalLink,
  FileCode2,
  FileDiff,
  GitBranch,
  GitPullRequest,
  Layers,
  MessageSquarePlus,
  ShieldCheck,
  Terminal,
  X,
  XCircle,
} from "lucide-react";
import {
  factoryApi,
  formatDurationMS,
  formatRelativeTime,
  formatUSD,
} from "@/lib/api";
import {
  getDemoTaskDetail,
  getDemoTaskDiff,
  getDemoTaskLogs,
  getDemoTaskRuns,
  getDemoWorkflowDetail,
} from "@/lib/demoData";
import type {
  DiffStats,
  Task,
  TaskDetailResponse,
  TaskDiff,
  TaskLogEvent,
  TaskRunsResponse,
  WorkflowDetailResponse,
} from "@/lib/types";
import { PipelineStepper } from "./PipelineStepper";
import { StatusBadge } from "./StatusBadge";

type DrawerTab = "plan" | "logs" | "diff" | "verify" | "review" | "workflow" | "raw";
type LogStreamStatus = "idle" | "connecting" | "streaming" | "complete" | "error";

const ACTIVE_TASK_STATUSES = new Set<Task["status"]>([
  "queued",
  "analyzing",
  "implementing",
  "verifying",
  "repairing",
  "reviewing",
  "creating_pr",
]);

interface TaskDetailDrawerProps {
  taskId: string | null;
  demoMode: boolean;
  repoNameById: Record<string, string>;
  currentUserLogin?: string;
  onClose: () => void;
  onActionSuccess: (message: string) => void;
  onOptimisticStatus?: (taskId: string, status: Task["status"]) => void;
  onOptimisticCancelWorkflow?: (workflowId: string) => void;
}

function DiffStatMeter({ stats }: { stats: DiffStats }) {
  const total = Math.max(1, stats.insertions + stats.deletions);
  const greenBlocks = Math.round((stats.insertions / total) * 5);
  const redBlocks = 5 - greenBlocks;

  return (
    <div className="inline-flex items-center gap-2 font-mono text-xs tabular-nums">
      <span className="text-[var(--color-muted-foreground)]">{stats.files_changed} files</span>
      <span className="font-medium text-[var(--color-ok)]">+{stats.insertions}</span>
      <span className="font-medium text-[var(--color-danger)]">-{stats.deletions}</span>
      <span className="inline-flex gap-0.5" aria-hidden={true}>
        {Array.from({ length: greenBlocks }).map((_, i) => (
          <span key={`g-${i}`} className="h-2.5 w-2 bg-[var(--color-ok)]" />
        ))}
        {Array.from({ length: redBlocks }).map((_, i) => (
          <span key={`r-${i}`} className="h-2.5 w-2 bg-[var(--color-danger)]" />
        ))}
      </span>
    </div>
  );
}

function stepDurationLabel(startedAt?: string, completedAt?: string): string {
  if (!startedAt || !completedAt) return "in progress";
  const ms = Date.parse(completedAt) - Date.parse(startedAt);
  if (Number.isNaN(ms) || ms < 0) return "—";
  return formatDurationMS(ms);
}

function formatLogTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "--:--:--";
  return d.toISOString().slice(11, 19);
}

export function TaskDetailDrawer({
  taskId,
  demoMode,
  repoNameById,
  currentUserLogin,
  onClose,
  onActionSuccess,
  onOptimisticStatus,
  onOptimisticCancelWorkflow,
}: TaskDetailDrawerProps) {
  const [tab, setTab] = useState<DrawerTab>("plan");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [detail, setDetail] = useState<TaskDetailResponse | null>(null);
  const [runs, setRuns] = useState<TaskRunsResponse | null>(null);
  const [taskDiff, setTaskDiff] = useState<TaskDiff | null>(null);
  const [workflowDetail, setWorkflowDetail] = useState<WorkflowDetailResponse | null>(null);

  const [logs, setLogs] = useState<TaskLogEvent[]>([]);
  const [logStatus, setLogStatus] = useState<LogStreamStatus>("idle");
  const [logStreamFilter, setLogStreamFilter] = useState<string>("all");
  const [autoScrollLogs, setAutoScrollLogs] = useState(true);
  const logsEndRef = useRef<HTMLDivElement | null>(null);

  const [reviewer, setReviewer] = useState(currentUserLogin || "engineering-lead");
  const [comment, setComment] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (currentUserLogin) {
      setReviewer(currentUserLogin);
    }
  }, [currentUserLogin]);

  const loadAll = useCallback(
    async (silent = false) => {
      if (!taskId) return;
      if (demoMode) {
        const d = getDemoTaskDetail(taskId);
        setDetail(d);
        setRuns(getDemoTaskRuns(taskId));
        setTaskDiff(getDemoTaskDiff(taskId));
        setWorkflowDetail(
          d?.task.workflow_run_id ? getDemoWorkflowDetail(d.task.workflow_run_id) : null,
        );
        setLoading(false);
        return;
      }

      if (!silent) setLoading(true);
      setError(null);
      try {
        const [d, r, diffRes] = await Promise.all([
          factoryApi.getTaskDetail(taskId),
          factoryApi.getTaskRuns(taskId),
          factoryApi.getTaskDiff(taskId).catch(() => null),
        ]);
        setDetail(d);
        setRuns(r);
        setTaskDiff(diffRes);

        if (d.task.workflow_run_id) {
          const wf = await factoryApi.getWorkflowDetail(d.task.workflow_run_id);
          setWorkflowDetail(wf);
        } else {
          setWorkflowDetail(null);
        }
      } catch (e) {
        if (!silent) {
          setError(e instanceof Error ? e.message : "Failed to load task details");
        }
      } finally {
        setLoading(false);
      }
    },
    [taskId, demoMode],
  );

  useEffect(() => {
    if (!taskId) return;
    setTab("plan");
    setComment("");
    setDetail(null);
    setLogs([]);
    setLogStreamFilter("all");
    void loadAll(false);
  }, [taskId, loadAll]);

  // Live SSE execution log streaming (or instant demo snapshot)
  useEffect(() => {
    if (!taskId) return;
    if (demoMode) {
      setLogs(getDemoTaskLogs(taskId));
      setLogStatus("complete");
      return;
    }

    let closed = false;
    setLogStatus("connecting");
    const source = new EventSource(factoryApi.taskLogsStreamURL(taskId));

    source.onopen = () => {
      if (!closed) setLogStatus("streaming");
    };

    const onLogEvent = (event: Event) => {
      if (closed) return;
      const msgEvent = event as MessageEvent<string>;
      try {
        const parsed = JSON.parse(msgEvent.data) as TaskLogEvent;
        setLogStatus("streaming");
        setLogs((prev) => {
          if (prev.some((item) => item.id === parsed.id)) return prev;
          return [...prev, parsed];
        });
      } catch {
        // Ignore malformed frame
      }
    };

    const onDoneEvent = () => {
      if (closed) return;
      setLogStatus("complete");
      source.close();
    };

    source.addEventListener("log", onLogEvent);
    source.addEventListener("done", onDoneEvent);

    source.onerror = () => {
      if (closed) return;
      // Fallback to snapshot if SSE fails or closes on a terminal task
      setLogStatus((curr) => (curr === "complete" ? "complete" : "error"));
      source.close();
      void factoryApi
        .getTaskLogs(taskId, 0)
        .then((res) => {
          if (closed) return;
          setLogs(res || []);
          setLogStatus("complete");
        })
        .catch(() => {
          // Keep error state
        });
    };

    return () => {
      closed = true;
      source.removeEventListener("log", onLogEvent);
      source.removeEventListener("done", onDoneEvent);
      source.close();
    };
  }, [taskId, demoMode]);

  const filteredLogs = useMemo(() => {
    if (logStreamFilter === "all") return logs;
    return logs.filter((l) => l.stream === logStreamFilter);
  }, [logs, logStreamFilter]);

  useEffect(() => {
    if (tab === "logs" && autoScrollLogs) {
      logsEndRef.current?.scrollIntoView({ behavior: "smooth", block: "end" });
    }
  }, [filteredLogs.length, tab, autoScrollLogs]);

  useEffect(() => {
    if (!taskId || demoMode || !detail) return;
    if (!ACTIVE_TASK_STATUSES.has(detail.task.status)) return;
    const id = setInterval(() => {
      if (!document.hidden) void loadAll(true);
    }, 3000);
    return () => clearInterval(id);
  }, [taskId, demoMode, detail, loadAll]);

  useEffect(() => {
    if (!taskId) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [taskId, onClose]);

  if (!taskId) return null;

  const handlePlanDecision = async (approved: boolean) => {
    if (!detail) return;
    const nextStatus: Task["status"] = approved ? "implementing" : "rejected";
    onOptimisticStatus?.(detail.task.id, nextStatus);

    if (demoMode) {
      setDetail((prev) =>
        prev
          ? {
              ...prev,
              task: { ...prev.task, status: nextStatus },
              plan: prev.plan
                ? {
                    ...prev.plan,
                    status: approved ? "approved" : "rejected",
                    reviewed_by: reviewer.trim() || "demo-reviewer",
                    review_comment: comment.trim(),
                  }
                : undefined,
            }
          : prev,
      );
      onActionSuccess(
        `[Demo] Plan ${approved ? "approved" : "rejected"} — durable signal delivered.`,
      );
      return;
    }

    setSubmitting(true);
    setError(null);
    try {
      await factoryApi.decidePlan(detail.task.id, approved, {
        reviewer: reviewer.trim() || "human-reviewer",
        comment: comment.trim(),
      });
      onActionSuccess(
        `Plan ${approved ? "approved" : "rejected"} — durable workflow resumed.`,
      );
      await loadAll(true);
    } catch (e) {
      onOptimisticStatus?.(detail.task.id, "awaiting_plan_approval");
      setError(e instanceof Error ? e.message : "Failed to submit decision");
    } finally {
      setSubmitting(false);
    }
  };

  const handlePlanRevision = async () => {
    if (!detail) return;
    const feedback = comment.trim();
    if (!feedback) {
      setError("Enter revision instructions in the Review Note field before requesting changes.");
      return;
    }
    onOptimisticStatus?.(detail.task.id, "analyzing");

    if (demoMode) {
      onActionSuccess("[Demo] Revision requested — harness planner will regenerate plan v2.");
      setComment("");
      return;
    }

    setSubmitting(true);
    setError(null);
    try {
      await factoryApi.revisePlan(detail.task.id, {
        reviewer: reviewer.trim() || "human-reviewer",
        comment: feedback,
      });
      setComment("");
      onActionSuccess("Revision requested — HarnessPlanner is regenerating the plan with your feedback.");
      await loadAll(true);
    } catch (e) {
      onOptimisticStatus?.(detail.task.id, "awaiting_plan_approval");
      setError(e instanceof Error ? e.message : "Failed to request plan revision");
    } finally {
      setSubmitting(false);
    }
  };

  const handleCancelWorkflow = async () => {
    if (!detail?.task.workflow_run_id) return;
    onOptimisticCancelWorkflow?.(detail.task.workflow_run_id);

    if (demoMode) {
      onActionSuccess("[Demo] Cancellation signal delivered.");
      return;
    }

    setSubmitting(true);
    try {
      await factoryApi.cancelWorkflow(detail.task.workflow_run_id);
      onActionSuccess("Cancellation requested for workflow run.");
      await loadAll(true);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to cancel workflow");
    } finally {
      setSubmitting(false);
    }
  };

  const handleCopyJSON = async () => {
    const payload = JSON.stringify({ detail, runs, workflow: workflowDetail }, null, 2);
    await navigator.clipboard.writeText(payload);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };

  const task = detail?.task;
  const planRec = detail?.plan;
  const plan = planRec?.plan;
  const latestVerify =
    runs?.verification_runs && runs.verification_runs.length > 0
      ? runs.verification_runs[runs.verification_runs.length - 1]
      : null;
  const isActivelyRunning = task ? ACTIVE_TASK_STATUSES.has(task.status) : false;

  const tabs: {
    id: DrawerTab;
    label: string;
    count?: number;
    icon: React.ComponentType<{ className?: string; "aria-hidden"?: boolean }>;
  }[] = [
    { id: "plan", label: "Plan & Gate", icon: Layers },
    {
      id: "logs",
      label: "Live Logs",
      count: logs.length || undefined,
      icon: Terminal,
    },
    {
      id: "diff",
      label: "Diff",
      count: taskDiff?.changed_files?.length || undefined,
      icon: FileDiff,
    },
    {
      id: "verify",
      label: "Verification",
      count: (runs?.agent_runs.length || 0) + (runs?.verification_runs.length || 0) || undefined,
      icon: ShieldCheck,
    },
    { id: "review", label: "Review & PR", icon: GitPullRequest },
    {
      id: "workflow",
      label: "Engine Steps",
      count: workflowDetail?.steps.length || undefined,
      icon: Activity,
    },
    { id: "raw", label: "Raw JSON", icon: Code2 },
  ];

  return (
    <div
      className="fixed inset-0 z-50 flex justify-end bg-[var(--color-backdrop)] p-0 backdrop-blur-[2px] sm:p-3"
      role="dialog"
      aria-modal="true"
      aria-labelledby="task-drawer-title"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="flex h-full w-full max-w-4xl flex-col overflow-hidden border border-[var(--color-border)] bg-[var(--color-card)] shadow-[var(--shadow-popover)] sm:rounded-2xl">
        {/* Header */}
        <div className="border-b border-[var(--color-border)] bg-[var(--color-card)] px-6 pt-5">
          <div className="flex items-start justify-between gap-4">
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                {task && <StatusBadge status={task.status} />}
                {task?.autonomy_mode && <StatusBadge status={task.autonomy_mode} />}
                {isActivelyRunning && !demoMode && (
                  <span className="inline-flex items-center gap-1.5 rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card-elevated)] px-2 py-0.5 font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[var(--color-foreground)]">
                    <span className="h-1.5 w-1.5 animate-pulse bg-[var(--color-ink)]" />
                    LIVE 3S
                  </span>
                )}
                {task && (
                  <span className="font-mono text-xs text-[var(--color-muted-foreground)]">
                    {repoNameById[task.repository_id] || task.repository_id}
                  </span>
                )}
                {task?.branch_name && (
                  <span className="inline-flex items-center gap-1 border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 font-mono text-[11px] text-[var(--color-foreground)]">
                    <GitBranch aria-hidden={true} className="h-3 w-3 text-[var(--color-muted-foreground)]" />
                    {task.branch_name}
                  </span>
                )}
                {task?.pr_number ? (
                  <span className="inline-flex items-center gap-1 border border-[var(--color-border-strong)] bg-[var(--color-card-elevated)] px-2 py-0.5 font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[var(--color-foreground)]">
                    <GitPullRequest aria-hidden={true} className="h-3 w-3 text-[var(--color-muted-foreground)]" />
                    PR #{task.pr_number} follow-up
                  </span>
                ) : null}
                {(task?.agent_provider || task?.agent_model) && (
                  <span className="inline-flex items-center gap-1 border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 font-mono text-[10px] text-[var(--color-muted-foreground)]">
                    <Cpu aria-hidden={true} className="h-3 w-3" />
                    {task.agent_provider || "default"}
                    {task.agent_model ? ` · ${task.agent_model}` : ""}
                  </span>
                )}
              </div>

              <h2
                id="task-drawer-title"
                className="mt-2.5 truncate font-sans text-lg font-semibold tracking-[-0.025em] text-[var(--color-foreground)]"
              >
                {task ? task.title : "Loading task..."}
              </h2>

              {task && (
                <p className="mt-1 font-mono text-[11px] text-[var(--color-muted-foreground)]">
                  {task.id} · priority={task.priority} · repairs={task.repair_attempts}/
                  {task.max_repair_attempts} · updated {formatRelativeTime(task.updated_at)}
                </p>
              )}
            </div>

            <div className="flex items-center gap-2">
              <span className="kbd-chip hidden sm:inline-flex">ESC</span>
              <button
                type="button"
                onClick={onClose}
                aria-label="Close task inspector"
                className="cursor-pointer rounded-xl border border-[var(--color-border)] p-1.5 text-[var(--color-muted-foreground)] transition-colors hover:bg-[var(--color-muted)] hover:text-[var(--color-foreground)]"
              >
                <X aria-hidden={true} className="h-4 w-4" />
              </button>
            </div>
          </div>

          {task && (
            <div className="mt-4">
              <PipelineStepper status={task.status} />
            </div>
          )}

          {/* Human Approval Gate */}
          {task?.status === "awaiting_plan_approval" && (
            <div className="mt-4 rounded-2xl border border-[var(--color-warn)]/40 bg-[var(--color-card-elevated)] p-4">
              <div className="flex items-center gap-2 font-mono text-xs font-semibold uppercase tracking-[0.08em] text-[var(--color-foreground)]">
                <AlertTriangle aria-hidden={true} className="h-3.5 w-3.5 shrink-0 text-[var(--color-warn)]" />
                HUMAN APPROVAL GATE // PLAN SIGN-OFF REQUIRED
              </div>
              <p className="mt-1 text-xs text-[var(--color-muted-foreground)]">
                Inspect the machine-readable plan below. Approving delivers the durable workflow
                signal and launches isolated Docker execution.
              </p>
              <div className="mt-3 grid grid-cols-1 gap-2 sm:grid-cols-3">
                <div>
                  <label
                    htmlFor="approval-reviewer"
                    className="mb-1 block font-mono text-[10px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]"
                  >
                    Reviewer
                  </label>
                  <input
                    id="approval-reviewer"
                    value={reviewer}
                    onChange={(e) => setReviewer(e.target.value)}
                    className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-2.5 py-1.5 font-mono text-xs text-[var(--color-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
                  />
                </div>
                <div className="sm:col-span-2">
                  <label
                    htmlFor="approval-comment"
                    className="mb-1 block font-mono text-[10px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]"
                  >
                    Review Note (Optional)
                  </label>
                  <input
                    id="approval-comment"
                    value={comment}
                    onChange={(e) => setComment(e.target.value)}
                    placeholder="Looks scoped and safe to proceed..."
                    className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-2.5 py-1.5 text-xs text-[var(--color-foreground)] placeholder:text-[var(--color-muted-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
                  />
                </div>
              </div>
              <div className="mt-3 flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  disabled={submitting}
                  onClick={() => handlePlanDecision(true)}
                  className="inline-flex cursor-pointer items-center gap-1.5 rounded-full bg-[var(--color-ink)] px-4 py-2 text-xs font-medium text-[var(--color-on-ink)] transition-colors hover:bg-[var(--color-ink-hover)] disabled:opacity-50"
                >
                  <CheckCircle2 aria-hidden={true} className="h-3.5 w-3.5" />
                  Approve Plan &amp; Execute
                </button>
                <button
                  type="button"
                  disabled={submitting}
                  onClick={() => void handlePlanRevision()}
                  className="inline-flex cursor-pointer items-center gap-1.5 rounded-full border border-[var(--color-border-strong)] bg-[var(--color-card)] px-4 py-2 text-xs font-medium text-[var(--color-foreground)] transition-colors hover:border-[var(--color-ink)] disabled:opacity-50"
                >
                  <MessageSquarePlus aria-hidden={true} className="h-3.5 w-3.5" />
                  Request Changes
                </button>
                <button
                  type="button"
                  disabled={submitting}
                  onClick={() => handlePlanDecision(false)}
                  className="inline-flex cursor-pointer items-center gap-1.5 rounded-full border border-[var(--color-border-strong)] px-4 py-2 text-xs font-medium text-[var(--color-muted-foreground)] transition-colors hover:border-[var(--color-danger)] hover:text-[var(--color-danger-text)] disabled:opacity-50"
                >
                  <XCircle aria-hidden={true} className="h-3.5 w-3.5" />
                  Reject Plan
                </button>
              </div>
            </div>
          )}

          {/* Flush Bottom Underline Tabs */}
          <div role="tablist" className="mt-4 flex gap-1 overflow-x-auto border-t border-[var(--color-border)] pt-1">
            {tabs.map((t) => {
              const Icon = t.icon;
              const active = tab === t.id;
              return (
                <button
                  key={t.id}
                  role="tab"
                  type="button"
                  aria-selected={active}
                  onClick={() => setTab(t.id)}
                  className={`relative inline-flex cursor-pointer items-center gap-1.5 whitespace-nowrap px-3.5 py-2.5 font-mono text-[11px] font-medium uppercase tracking-[0.06em] transition-colors ${
                    active
                      ? "text-[var(--color-foreground)]"
                      : "text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
                  }`}
                >
                  <Icon
                    aria-hidden={true}
                    className={`h-3.5 w-3.5 ${active ? "text-[var(--color-foreground)]" : ""}`}
                  />
                  {t.label}
                  {t.count !== undefined && (
                    <span className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-1.5 py-0.5 text-[10px] tabular-nums text-[var(--color-muted-foreground)]">
                      {t.count}
                    </span>
                  )}
                  {active && (
                    <span
                      aria-hidden={true}
                      className="absolute inset-x-0 bottom-0 h-[2px] bg-[var(--color-ink)]"
                    />
                  )}
                </button>
              );
            })}
          </div>
        </div>

        {/* Body */}
        <div className="flex-1 overflow-y-auto p-6">
          {error && (
            <div className="mb-4 border border-[var(--color-border)] border-l-2 border-l-[var(--color-danger)] bg-[var(--color-card)] px-4 py-3 font-mono text-xs text-[var(--color-danger-text)]">
              {error}
            </div>
          )}

          {loading && !detail ? (
            <div className="space-y-4">
              <div className="arch-panel h-24 p-4">
                <div className="skeleton h-3 w-32" />
                <div className="skeleton mt-3 h-4 w-full" />
                <div className="skeleton mt-2 h-4 w-2/3" />
              </div>
              <div className="grid grid-cols-2 gap-4">
                <div className="arch-panel h-36 p-4">
                  <div className="skeleton h-3 w-24" />
                  <div className="skeleton mt-3 h-3 w-full" />
                  <div className="skeleton mt-2 h-3 w-5/6" />
                </div>
                <div className="arch-panel h-36 p-4">
                  <div className="skeleton h-3 w-28" />
                  <div className="skeleton mt-3 h-3 w-full" />
                  <div className="skeleton mt-2 h-3 w-4/5" />
                </div>
              </div>
            </div>
          ) : null}

          {/* TAB 1: Plan & Gate */}
          {tab === "plan" && detail && (
            <div className="space-y-5">
              {task?.description && (
                <div className="arch-panel p-4">
                  <h3 className="section-eyebrow">TASK SPECIFICATION</h3>
                  <p className="mt-2 whitespace-pre-wrap text-sm leading-relaxed text-[var(--color-foreground)]">
                    {task.description}
                  </p>
                </div>
              )}

              {!plan ? (
                <div className="arch-hatch border border-dashed border-[var(--color-border-strong)] p-8 text-center font-mono text-xs text-[var(--color-muted-foreground)]">
                  Implementation plan has not been generated yet.
                </div>
              ) : (
                <>
                  <div className="arch-panel p-4">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex items-center gap-2">
                        <span className="font-mono text-xs font-semibold text-[var(--color-foreground)]">
                          {plan.schema_version}
                        </span>
                        <StatusBadge status={planRec.status} />
                      </div>
                      <span className="font-mono text-[11px] text-[var(--color-muted-foreground)]">
                        {planRec.provider} / {planRec.model} ·{" "}
                        {(planRec.input_tokens + planRec.output_tokens).toLocaleString()} tok
                      </span>
                    </div>
                    <p className="mt-3 text-sm font-medium text-[var(--color-foreground)]">
                      {plan.summary}
                    </p>
                    {planRec.reviewed_by && (
                      <p className="mt-2 font-mono text-xs text-[var(--color-muted-foreground)]">
                        Reviewed by{" "}
                        <strong className="text-[var(--color-foreground)]">
                          {planRec.reviewed_by}
                        </strong>
                        {planRec.review_comment ? ` — "${planRec.review_comment}"` : ""}
                      </p>
                    )}
                  </div>

                  <div className="grid grid-cols-1 gap-px border border-[var(--color-border)] bg-[var(--color-border)] md:grid-cols-2">
                    <div className="bg-[var(--color-card)] p-4">
                      <h3 className="section-eyebrow">REQUIREMENTS</h3>
                      <ul className="mt-2.5 space-y-2 text-xs leading-relaxed text-[var(--color-foreground)]">
                        {plan.requirements.map((r, i) => (
                          <li key={i} className="flex gap-2">
                            <span className="mt-1.5 h-1.5 w-1.5 shrink-0 bg-[var(--color-ink)]" />
                            <span>{r}</span>
                          </li>
                        ))}
                      </ul>
                    </div>

                    <div className="bg-[var(--color-card)] p-4">
                      <h3 className="section-eyebrow">ACCEPTANCE CRITERIA</h3>
                      <ul className="mt-2.5 space-y-2 text-xs leading-relaxed text-[var(--color-foreground)]">
                        {plan.acceptance_criteria.map((c, i) => (
                          <li key={i} className="flex gap-2">
                            <Check
                              aria-hidden={true}
                              className="mt-0.5 h-3.5 w-3.5 shrink-0 text-[var(--color-ok)]"
                            />
                            <span>{c}</span>
                          </li>
                        ))}
                      </ul>
                    </div>
                  </div>

                  <div className="arch-panel">
                    <div className="border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] px-4 py-2.5">
                      <h3 className="section-eyebrow">
                        EXECUTION STEPS ({plan.steps.length})
                      </h3>
                    </div>
                    <ol className="divide-y divide-[var(--color-border)]">
                      {plan.steps.map((step, i) => (
                        <li key={step.id || i} className="p-4">
                          <div className="flex flex-wrap items-center justify-between gap-2">
                            <span className="text-sm font-medium text-[var(--color-foreground)]">
                              <span className="mr-2 border border-[var(--color-ink)] bg-[var(--color-ink)] px-1.5 py-0.5 font-mono text-[10px] text-[var(--color-on-ink)]">
                                {step.id || `S-${String(i + 1).padStart(2, "0")}`}
                              </span>
                              {step.title}
                            </span>
                            {step.depends_on.length > 0 && (
                              <span className="font-mono text-[11px] text-[var(--color-muted-foreground)]">
                                depends: {step.depends_on.join(", ")}
                              </span>
                            )}
                          </div>
                          <p className="mt-1.5 text-xs leading-relaxed text-[var(--color-muted-foreground)]">
                            {step.details}
                          </p>
                        </li>
                      ))}
                    </ol>
                  </div>

                  {plan.affected_files.length > 0 && (
                    <div className="arch-panel">
                      <div className="border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] px-4 py-2.5">
                        <h3 className="section-eyebrow">
                          AFFECTED FILES ({plan.affected_files.length})
                        </h3>
                      </div>
                      <ul className="divide-y divide-[var(--color-border)]">
                        {plan.affected_files.map((af, i) => (
                          <li
                            key={i}
                            className="flex flex-wrap items-baseline justify-between gap-2 px-4 py-2.5 text-xs"
                          >
                            <span className="inline-flex items-center gap-1.5 font-mono font-medium text-[var(--color-foreground)]">
                              <FileCode2 aria-hidden={true} className="h-3.5 w-3.5 text-[var(--color-muted-foreground)]" />
                              {af.path}
                            </span>
                            <span className="text-[var(--color-muted-foreground)]">{af.reason}</span>
                          </li>
                        ))}
                      </ul>
                    </div>
                  )}

                  {(plan.risks.length > 0 || plan.out_of_scope.length > 0) && (
                    <div className="grid grid-cols-1 gap-px border border-[var(--color-border)] bg-[var(--color-border)] md:grid-cols-2">
                      <div className="bg-[var(--color-card)] p-4">
                        <h3 className="section-eyebrow">RISKS</h3>
                        <ul className="mt-2 space-y-1.5 text-xs text-[var(--color-muted-foreground)]">
                          {plan.risks.map((r, i) => (
                            <li key={i}>— {r}</li>
                          ))}
                        </ul>
                      </div>
                      <div className="bg-[var(--color-card)] p-4">
                        <h3 className="section-eyebrow">OUT OF SCOPE</h3>
                        <ul className="mt-2 space-y-1.5 text-xs text-[var(--color-muted-foreground)]">
                          {plan.out_of_scope.map((o, i) => (
                            <li key={i}>— {o}</li>
                          ))}
                        </ul>
                      </div>
                    </div>
                  )}
                </>
              )}
            </div>
          )}

          {/* TAB 1.5: Live Streaming Logs (SSE) */}
          {tab === "logs" && (
            <div className="arch-terminal flex min-h-[420px] flex-col">
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-white/10 px-4 py-2.5">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="flex items-center gap-2 font-mono text-[10px] uppercase tracking-[0.12em] text-[var(--color-terminal-subtle)]">
                    <span
                      className={`h-1.5 w-1.5 ${
                        logStatus === "streaming" || logStatus === "connecting"
                          ? "animate-pulse bg-[var(--color-ok)]"
                          : logStatus === "error"
                            ? "bg-[var(--color-danger)]"
                            : "bg-[var(--color-terminal-subtle)]"
                      }`}
                    />
                    {logStatus === "streaming"
                      ? "SSE // STREAMING"
                      : logStatus === "connecting"
                        ? "SSE // CONNECTING"
                        : logStatus === "error"
                          ? "SSE // DISCONNECTED"
                          : "SSE // COMPLETE"}
                  </span>

                  <div className="ml-1 flex flex-wrap gap-1">
                    {["all", "workflow", "agent", "verify", "review"].map((stream) => (
                      <button
                        key={stream}
                        type="button"
                        onClick={() => setLogStreamFilter(stream)}
                        className={`cursor-pointer rounded-[2px] border px-2 py-0.5 font-mono text-[10px] uppercase tracking-[0.06em] transition-colors ${
                          logStreamFilter === stream
                            ? "border-[#F3F3F0] bg-[#F3F3F0] text-[#141413]"
                            : "border-white/15 bg-white/[0.03] text-[var(--color-terminal-subtle)] hover:border-white/35 hover:text-[var(--color-terminal-fg)]"
                        }`}
                      >
                        {stream}
                      </button>
                    ))}
                  </div>
                </div>

                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => setAutoScrollLogs((v) => !v)}
                    aria-pressed={autoScrollLogs}
                    className={`inline-flex cursor-pointer items-center gap-1 rounded-[2px] border px-2 py-1 font-mono text-[10px] uppercase tracking-[0.06em] transition-colors ${
                      autoScrollLogs
                        ? "border-white/30 bg-white/10 text-[var(--color-terminal-fg)]"
                        : "border-white/15 text-[var(--color-terminal-subtle)] hover:text-[var(--color-terminal-fg)]"
                    }`}
                  >
                    <ArrowDownToLine aria-hidden={true} className="h-3 w-3" />
                    Follow
                  </button>
                </div>
              </div>

              <div className="max-h-[62vh] flex-1 overflow-y-auto p-4 font-mono text-xs leading-relaxed">
                {filteredLogs.length === 0 ? (
                  <p className="text-[var(--color-terminal-subtle)]">
                    {logStatus === "connecting" || logStatus === "streaming"
                      ? "Waiting for execution output..."
                      : "No log lines recorded for this filter."}
                  </p>
                ) : (
                  <div className="space-y-1">
                    {filteredLogs.map((entry) => {
                      const levelClass =
                        entry.level === "error" || entry.level === "stderr"
                          ? "text-[var(--color-danger-text)]"
                          : entry.level === "warn"
                            ? "text-[var(--color-warn)]"
                            : "text-[var(--color-terminal-fg)]";
                      return (
                        <div
                          key={entry.id}
                          className="grid grid-cols-[64px_76px_1fr] gap-2.5 border-b border-white/[0.04] py-0.5"
                        >
                          <span className="tabular-nums text-[var(--color-terminal-subtle)]">
                            {formatLogTime(entry.created_at)}
                          </span>
                          <span className="truncate uppercase tracking-[0.06em] text-[var(--color-terminal-subtle)]">
                            [{entry.stream}]
                          </span>
                          <span className={`whitespace-pre-wrap break-words ${levelClass}`}>
                            {entry.message}
                          </span>
                        </div>
                      );
                    })}
                    <div ref={logsEndRef} />
                  </div>
                )}
              </div>
            </div>
          )}

          {/* TAB 1.75: Built-in Unified Diff Viewer */}
          {tab === "diff" && (
            <div className="space-y-4">
              {!taskDiff || !taskDiff.diff ? (
                <div className="arch-hatch rounded-2xl border border-dashed border-[var(--color-border-strong)] p-8 text-center font-mono text-xs text-[var(--color-muted-foreground)]">
                  Unified diff has not been recorded for this task yet.
                </div>
              ) : (
                <>
                  <div className="arch-panel flex flex-wrap items-center justify-between gap-3 p-4">
                    <div className="flex flex-wrap items-center gap-2">
                      {taskDiff.changed_files.map((f) => (
                        <span
                          key={f}
                          className="inline-flex items-center gap-1.5 rounded-full border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2.5 py-0.5 font-mono text-[11px] text-[var(--color-foreground)]"
                        >
                          <FileCode2 aria-hidden={true} className="h-3 w-3 text-[var(--color-muted-foreground)]" />
                          {f}
                        </span>
                      ))}
                    </div>
                    {taskDiff.diff_stats && <DiffStatMeter stats={taskDiff.diff_stats} />}
                  </div>

                  <div className="arch-terminal">
                    <div className="flex items-center justify-between border-b border-white/10 px-4 py-2.5">
                      <span className="font-mono text-[10px] uppercase tracking-[0.1em] text-[var(--color-terminal-subtle)]">
                        UNIFIED DIFF · {taskDiff.base_sha.slice(0, 8)} → {taskDiff.head_sha.slice(0, 8)}
                        {taskDiff.truncated ? " (TRUNCATED)" : ""}
                      </span>
                      <button
                        type="button"
                        onClick={() => void navigator.clipboard.writeText(taskDiff.diff)}
                        className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-white/15 bg-white/5 px-2.5 py-1 font-mono text-[10px] text-[var(--color-terminal-fg)] transition-colors hover:bg-white/15"
                      >
                        <Clipboard aria-hidden={true} className="h-3 w-3" />
                        Copy Patch
                      </button>
                    </div>
                    <div className="max-h-[60vh] overflow-auto p-3 font-mono text-xs leading-relaxed">
                      {taskDiff.diff.split("\n").map((line, i) => {
                        let cls = "text-[var(--color-terminal-fg)]";
                        let bg = "";
                        if (line.startsWith("+") && !line.startsWith("+++")) {
                          cls = "text-[#8CE0B3]";
                          bg = "bg-[#2E7D5B]/15";
                        } else if (line.startsWith("-") && !line.startsWith("---")) {
                          cls = "text-[#F29C96]";
                          bg = "bg-[#B42318]/15";
                        } else if (line.startsWith("@@") || line.startsWith("diff --git")) {
                          cls = "text-[var(--color-terminal-subtle)] font-semibold";
                          bg = "bg-white/[0.04]";
                        }
                        return (
                          <div key={i} className={`whitespace-pre px-2 py-0.5 ${bg} ${cls}`}>
                            {line || " "}
                          </div>
                        );
                      })}
                    </div>
                  </div>
                </>
              )}
            </div>
          )}

          {/* TAB 2: Verification & Runs */}
          {tab === "verify" && (
            <div className="space-y-5">
              {!latestVerify ? (
                <div className="arch-hatch border border-dashed border-[var(--color-border-strong)] p-8 text-center font-mono text-xs text-[var(--color-muted-foreground)]">
                  No verification runs recorded for this task yet.
                </div>
              ) : (
                <div className="arch-panel">
                  <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] px-4 py-3">
                    <div className="flex items-center gap-2">
                      <h3 className="section-eyebrow text-[var(--color-foreground)]">
                        OFFLINE VERIFICATION EVIDENCE
                      </h3>
                      <StatusBadge status={latestVerify.status} />
                    </div>
                    {latestVerify.report.diff_stats && (
                      <DiffStatMeter stats={latestVerify.report.diff_stats} />
                    )}
                  </div>

                  <div className="overflow-x-auto">
                    <table className="w-full text-left text-xs">
                      <thead>
                        <tr className="border-b border-[var(--color-border)] font-mono text-[10px] uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]">
                          <th className="px-4 py-2 font-medium">Check</th>
                          <th className="px-3 py-2 font-medium">Status</th>
                          <th className="px-3 py-2 font-medium">Command</th>
                          <th className="px-3 py-2 font-medium">Duration</th>
                          <th className="px-4 py-2 font-medium">Summary</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-[var(--color-border)]">
                        {latestVerify.report.checks.map((c, idx) => (
                          <tr key={idx}>
                            <td className="px-4 py-2.5 font-mono font-medium text-[var(--color-foreground)]">
                              {c.kind}
                            </td>
                            <td className="px-3 py-2.5">
                              <StatusBadge status={c.status} />
                            </td>
                            <td className="px-3 py-2.5 font-mono text-[var(--color-muted-foreground)]">
                              {c.command || "—"}
                            </td>
                            <td className="px-3 py-2.5 font-mono tabular-nums text-[var(--color-muted-foreground)]">
                              {formatDurationMS(c.duration_ms)}
                            </td>
                            <td className="px-4 py-2.5 text-[var(--color-muted-foreground)]">
                              {c.summary}
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>

                  {latestVerify.report.known_limitations.length > 0 && (
                    <div className="border-t border-[var(--color-border)] bg-[var(--color-card-elevated)] px-4 py-2.5 font-mono text-[11px] text-[var(--color-muted-foreground)]">
                      <strong className="text-[var(--color-foreground)]">KNOWN LIMITATIONS:</strong>{" "}
                      {latestVerify.report.known_limitations.join(" · ")}
                    </div>
                  )}
                </div>
              )}

              <div className="arch-panel">
                <div className="border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] px-4 py-2.5">
                  <h3 className="section-eyebrow">
                    AGENT EXECUTION HISTORY ({runs?.agent_runs.length || 0})
                  </h3>
                </div>
                {!runs?.agent_runs.length ? (
                  <p className="p-4 font-mono text-xs text-[var(--color-muted-foreground)]">
                    No coding-agent executions recorded yet.
                  </p>
                ) : (
                  <div className="divide-y divide-[var(--color-border)]">
                    {runs.agent_runs.map((ar) => (
                      <div key={ar.id} className="p-4 text-xs">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex items-center gap-2">
                            <span className="bg-[var(--color-ink)] px-2 py-0.5 font-mono text-[10px] uppercase text-[var(--color-on-ink)]">
                              {ar.phase} #{ar.attempt}
                            </span>
                            <StatusBadge status={ar.status} />
                            <span className="font-mono text-[var(--color-muted-foreground)]">
                              {ar.provider} ({ar.model})
                            </span>
                          </div>
                          <div className="flex items-center gap-3 font-mono tabular-nums text-[var(--color-muted-foreground)]">
                            <span>{(ar.input_tokens + ar.output_tokens).toLocaleString()} tok</span>
                            <span className="font-semibold text-[var(--color-foreground)]">
                              {formatUSD(ar.estimated_cost_usd)}
                            </span>
                            <span>{formatDurationMS(ar.duration_ms)}</span>
                          </div>
                        </div>
                        {ar.summary && (
                          <p className="mt-2 text-[var(--color-foreground)]">{ar.summary}</p>
                        )}
                        {ar.changed_files.length > 0 && (
                          <p className="mt-1.5 font-mono text-[11px] text-[var(--color-muted-foreground)]">
                            Changed: {ar.changed_files.join(", ")}
                          </p>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </div>
          )}

          {/* TAB 3: Review & PR */}
          {tab === "review" && (
            <div className="space-y-5">
              {detail?.pull_request && (
                <div className="arch-panel border-l-2 border-l-[var(--color-ok)] p-4">
                  <div className="flex flex-wrap items-center justify-between gap-3">
                    <div>
                      <div className="flex items-center gap-2">
                        <GitPullRequest aria-hidden={true} className="h-4 w-4 text-[var(--color-ok)]" />
                        <span className="text-sm font-semibold text-[var(--color-foreground)]">
                          {detail.pull_request.state === "dry_run"
                            ? "Draft Pull Request (Local Dry Run)"
                            : `Draft Pull Request #${detail.pull_request.pr_number}`}
                        </span>
                        <StatusBadge status="pr_created" />
                      </div>
                      <p className="mt-1 font-mono text-xs text-[var(--color-muted-foreground)]">
                        {detail.pull_request.head_branch} → {detail.pull_request.base_branch} (
                        {detail.pull_request.head_sha.slice(0, 8)})
                      </p>
                    </div>
                    {detail.pull_request.url.startsWith("http") ? (
                      <a
                        href={detail.pull_request.url}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex cursor-pointer items-center gap-1.5 rounded-[2px] bg-[var(--color-ink)] px-3.5 py-2 font-mono text-[11px] font-medium uppercase tracking-[0.06em] text-[var(--color-on-ink)] transition-colors hover:bg-[var(--color-ink-hover)]"
                      >
                        Open on GitHub
                        <ExternalLink aria-hidden={true} className="h-3.5 w-3.5" />
                      </a>
                    ) : (
                      <span className="border border-[var(--color-border-strong)] bg-[var(--color-card-elevated)] px-3 py-1.5 font-mono text-[11px] text-[var(--color-muted-foreground)]">
                        Dry-run (not pushed)
                      </span>
                    )}
                  </div>
                </div>
              )}

              {!detail?.review ? (
                <div className="arch-hatch border border-dashed border-[var(--color-border-strong)] p-8 text-center font-mono text-xs text-[var(--color-muted-foreground)]">
                  Independent read-only review has not run yet.
                </div>
              ) : (
                <div className="space-y-4">
                  <div className="arch-panel p-4">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex items-center gap-2">
                        <h3 className="section-eyebrow text-[var(--color-foreground)]">
                          INDEPENDENT READ-ONLY REVIEW
                        </h3>
                        <StatusBadge status={detail.review.verdict} />
                      </div>
                      <span className="font-mono text-xs text-[var(--color-muted-foreground)]">
                        {detail.review.provider} / {detail.review.model}
                      </span>
                    </div>
                    <p className="mt-2.5 text-sm leading-relaxed text-[var(--color-foreground)]">
                      {detail.review.report.summary}
                    </p>
                  </div>

                  {detail.review.report.findings.length > 0 && (
                    <div className="arch-panel">
                      <div className="border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] px-4 py-2.5">
                        <h3 className="section-eyebrow">
                          REVIEW FINDINGS ({detail.review.report.findings.length})
                        </h3>
                      </div>
                      <ul className="divide-y divide-[var(--color-border)] text-xs">
                        {detail.review.report.findings.map((f, i) => (
                          <li key={i} className="p-4">
                            <div className="flex items-center gap-2 font-mono">
                              <span
                                className={`border px-1.5 py-0.5 text-[10px] font-medium uppercase ${
                                  f.severity === "high"
                                    ? "border-[var(--color-danger)]/40 bg-[var(--color-card-elevated)] text-[var(--color-danger-text)]"
                                    : f.severity === "medium"
                                      ? "border-[var(--color-warn)]/40 bg-[var(--color-card-elevated)] text-[var(--color-warn)]"
                                      : "border-[var(--color-border)] bg-[var(--color-card-elevated)] text-[var(--color-muted-foreground)]"
                                }`}
                              >
                                {f.severity}
                              </span>
                              <span className="font-medium text-[var(--color-foreground)]">
                                {f.file}
                                {f.line ? `:${f.line}` : ""}
                              </span>
                            </div>
                            <p className="mt-1.5 text-[var(--color-foreground)]">{f.message}</p>
                          </li>
                        ))}
                      </ul>
                    </div>
                  )}

                  {detail.review.report.requirements_coverage.length > 0 && (
                    <div className="arch-panel">
                      <div className="border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] px-4 py-2.5">
                        <h3 className="section-eyebrow">REQUIREMENTS COVERAGE</h3>
                      </div>
                      <div className="divide-y divide-[var(--color-border)] text-xs">
                        {detail.review.report.requirements_coverage.map((rc, i) => (
                          <div
                            key={i}
                            className="flex flex-wrap items-start justify-between gap-2 p-4"
                          >
                            <div>
                              <p className="font-medium text-[var(--color-foreground)]">
                                {rc.requirement}
                              </p>
                              <p className="mt-0.5 font-mono text-[11px] text-[var(--color-muted-foreground)]">
                                {rc.evidence}
                              </p>
                            </div>
                            <StatusBadge
                              status={
                                rc.status === "met"
                                  ? "passed"
                                  : rc.status === "partial"
                                    ? "needs_human"
                                    : "failed"
                              }
                            />
                          </div>
                        ))}
                      </div>
                    </div>
                  )}
                </div>
              )}
            </div>
          )}

          {/* TAB 4: Workflow Steps */}
          {tab === "workflow" && (
            <div className="space-y-4">
              {!workflowDetail ? (
                <div className="arch-hatch border border-dashed border-[var(--color-border-strong)] p-8 text-center font-mono text-xs text-[var(--color-muted-foreground)]">
                  No workflow run attached to this task.
                </div>
              ) : (
                <>
                  <div className="arch-panel flex flex-wrap items-center justify-between gap-3 p-4">
                    <div>
                      <div className="flex items-center gap-2">
                        <span className="font-mono text-sm font-semibold text-[var(--color-foreground)]">
                          {workflowDetail.workflow.id}
                        </span>
                        <StatusBadge status={workflowDetail.workflow.status} />
                      </div>
                      <p className="mt-1 font-mono text-xs text-[var(--color-muted-foreground)]">
                        kind={workflowDetail.workflow.kind} · attempt{" "}
                        {workflowDetail.workflow.attempt}/{workflowDetail.workflow.max_attempts} ·
                        step {workflowDetail.workflow.current_step || "—"}
                      </p>
                      {workflowDetail.workflow.error_message && (
                        <p className="mt-1.5 font-mono text-xs text-[var(--color-danger-text)]">
                          {workflowDetail.workflow.error_message}
                        </p>
                      )}
                    </div>
                    {["pending", "running", "waiting_signal"].includes(
                      workflowDetail.workflow.status,
                    ) && (
                      <button
                        type="button"
                        disabled={submitting}
                        onClick={handleCancelWorkflow}
                        className="cursor-pointer rounded-[2px] border border-[var(--color-border-strong)] px-3 py-1.5 font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[var(--color-muted-foreground)] transition-colors hover:border-[var(--color-danger)] hover:text-[var(--color-danger-text)]"
                      >
                        Cancel Workflow
                      </button>
                    )}
                  </div>

                  <div className="arch-panel">
                    <div className="border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] px-4 py-2.5">
                      <h3 className="section-eyebrow">
                        DURABLE STEP CHECKPOINTS ({workflowDetail.steps.length})
                      </h3>
                    </div>
                    <ol className="divide-y divide-[var(--color-border)]">
                      {workflowDetail.steps.map((s) => (
                        <li
                          key={s.id}
                          className="flex flex-wrap items-center justify-between gap-2 px-4 py-3 text-xs"
                        >
                          <div className="flex items-center gap-2.5">
                            <StatusBadge status={s.status} />
                            <span className="font-mono font-medium text-[var(--color-foreground)]">
                              {s.step_name}
                            </span>
                            <span className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-1.5 py-0.5 font-mono text-[10px] text-[var(--color-muted-foreground)]">
                              #{s.attempt}
                            </span>
                          </div>
                          <div className="flex items-center gap-3 font-mono text-[11px] tabular-nums text-[var(--color-muted-foreground)]">
                            <span className="font-medium text-[var(--color-foreground)]">
                              {stepDurationLabel(s.started_at, s.completed_at)}
                            </span>
                            <span>{formatRelativeTime(s.completed_at || s.started_at)}</span>
                          </div>
                          {s.error_message && (
                            <p className="w-full font-mono text-[11px] text-[var(--color-danger-text)]">
                              {s.error_message}
                            </p>
                          )}
                        </li>
                      ))}
                    </ol>
                  </div>
                </>
              )}
            </div>
          )}

          {/* TAB 5: Raw JSON (Dark Terminal Slab) */}
          {tab === "raw" && (
            <div className="arch-terminal">
              <div className="flex items-center justify-between border-b border-white/10 px-4 py-2.5">
                <span className="flex items-center gap-2 font-mono text-[10px] uppercase tracking-[0.12em] text-[var(--color-terminal-subtle)]">
                  <span className="h-1.5 w-1.5 bg-[var(--color-terminal-subtle)]" />
                  PAYLOAD // RAW JSON SNAPSHOT
                </span>
                <button
                  type="button"
                  onClick={handleCopyJSON}
                  className="inline-flex cursor-pointer items-center gap-1.5 rounded-[2px] border border-white/20 bg-white/5 px-2.5 py-1 font-mono text-[10px] uppercase tracking-[0.06em] text-[var(--color-terminal-fg)] transition-colors hover:bg-[#F3F3F0] hover:text-[#141413]"
                >
                  {copied ? (
                    <Check aria-hidden={true} className="h-3 w-3" />
                  ) : (
                    <Clipboard aria-hidden={true} className="h-3 w-3" />
                  )}
                  {copied ? "Copied" : "Copy JSON"}
                </button>
              </div>
              <pre className="overflow-x-auto p-4 font-mono text-xs leading-relaxed text-[#E4E1DA]">
                {JSON.stringify({ detail, runs, workflow: workflowDetail }, null, 2)}
              </pre>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

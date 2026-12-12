"use client";

import {
  AlertTriangle,
  ArrowUpRight,
  CheckCircle2,
  Coins,
  GitPullRequest,
  ShieldCheck,
} from "lucide-react";
import { formatDurationSeconds, formatPercent, formatUSD } from "@/lib/api";
import type { FactoryMetrics, Task } from "@/lib/types";

interface TelemetryChartsProps {
  metrics: FactoryMetrics | null;
  tasks: Task[];
  loading: boolean;
  onFilterStatus?: (status: string) => void;
}

function MetricCard({
  label,
  value,
  sub,
  badge,
  ratio,
  icon: Icon,
}: {
  label: string;
  value: string;
  sub: string;
  badge?: string;
  ratio?: number;
  icon: React.ComponentType<{ className?: string; "aria-hidden"?: boolean }>;
}) {
  const clamped = ratio !== undefined ? Math.max(0, Math.min(1, ratio || 0)) : undefined;

  return (
    <div className="arch-panel flex flex-col justify-between p-5 transition-colors hover:border-[var(--color-border-strong)]">
      <div className="flex items-center justify-between gap-2">
        <span className="text-xs font-medium text-[var(--color-muted-foreground)]">{label}</span>
        <span className="flex h-8 w-8 items-center justify-center rounded-xl border border-[var(--color-border)] bg-[var(--color-card-elevated)] text-[var(--color-muted-foreground)]">
          <Icon aria-hidden={true} className="h-4 w-4" />
        </span>
      </div>

      <div className="mt-3">
        <div className="flex items-baseline justify-between gap-2">
          <span className="font-sans text-[30px] font-semibold leading-none tracking-[-0.03em] tabular-nums text-[var(--color-foreground)]">
            {value}
          </span>
          {badge && (
            <span className="rounded-full border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 font-mono text-[10px] font-medium text-[var(--color-muted-foreground)]">
              {badge}
            </span>
          )}
        </div>
        <p className="mt-2 text-xs text-[var(--color-muted-foreground)]">{sub}</p>
      </div>

      {clamped !== undefined ? (
        <div className="mt-4 h-1.5 w-full overflow-hidden rounded-full bg-[var(--color-muted)]">
          <div
            className="h-full rounded-full bg-[var(--color-ink)] transition-[width] duration-500 ease-out"
            style={{ width: `${Math.round(clamped * 100)}%` }}
          />
        </div>
      ) : (
        <div className="mt-4 h-1.5 w-full overflow-hidden rounded-full bg-[var(--color-muted)]">
          <div className="h-full w-full rounded-full bg-[var(--color-border-strong)]" />
        </div>
      )}
    </div>
  );
}

export function TelemetryCharts({
  metrics,
  tasks,
  loading,
  onFilterStatus,
}: TelemetryChartsProps) {
  if (loading && !metrics) {
    return (
      <section aria-label="Loading telemetry" className="space-y-4">
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
          {[0, 1, 2, 3].map((i) => (
            <div key={i} className="arch-panel h-[156px] p-5">
              <div className="skeleton h-3 w-28" />
              <div className="skeleton mt-5 h-8 w-24" />
              <div className="skeleton mt-3 h-3 w-36" />
            </div>
          ))}
        </div>
      </section>
    );
  }

  const m: FactoryMetrics = metrics || {
    total_repositories: 0,
    total_tasks: 0,
    pr_created_count: 0,
    needs_human_count: 0,
    failed_count: 0,
    rejected_count: 0,
    issue_to_pr_completion_rate: 0,
    verification_runs_total: 0,
    verification_pass_rate: 0,
    first_pass_verification_rate: 0,
    avg_repair_attempts_per_task: 0,
    total_estimated_cost_usd: 0,
    avg_cost_per_successful_task_usd: 0,
    avg_time_to_pr_seconds: 0,
  };

  const buckets = [
    {
      key: "pr_created",
      label: "Draft PR",
      count: tasks.filter((t) => t.status === "pr_created").length,
      bar: "bg-[var(--color-bar-1)]",
      dot: "bg-[var(--color-ok)]",
    },
    {
      key: "awaiting_plan_approval",
      label: "Plan Gate",
      count: tasks.filter((t) => t.status === "awaiting_plan_approval").length,
      bar: "bg-[var(--color-bar-2)]",
      dot: "bg-[var(--color-warn)]",
    },
    {
      key: "verifying",
      label: "In Flight",
      count: tasks.filter((t) =>
        [
          "queued",
          "analyzing",
          "implementing",
          "verifying",
          "repairing",
          "reviewing",
          "creating_pr",
        ].includes(t.status),
      ).length,
      bar: "bg-[var(--color-bar-3)]",
      dot: "bg-[var(--color-ink)]",
    },
    {
      key: "needs_human",
      label: "Needs Human",
      count: tasks.filter((t) => t.status === "needs_human").length,
      bar: "bg-[var(--color-bar-4)]",
      dot: "bg-[var(--color-warn)]",
    },
    {
      key: "failed",
      label: "Stopped",
      count: tasks.filter((t) => ["failed", "rejected", "cancelled"].includes(t.status)).length,
      bar: "bg-[var(--color-danger)]",
      dot: "bg-[var(--color-danger)]",
    },
  ];
  const totalBucketTasks = Math.max(1, tasks.length);

  return (
    <section aria-label="Conductor Reliability & Telemetry" className="arch-tray space-y-3.5">
      <div className="grid grid-cols-1 gap-3.5 sm:grid-cols-2 xl:grid-cols-4">
        <MetricCard
          label="Issue → Draft PR"
          value={formatPercent(m.issue_to_pr_completion_rate)}
          sub={`${m.pr_created_count} of ${m.total_tasks} tasks delivered`}
          ratio={m.issue_to_pr_completion_rate}
          icon={GitPullRequest}
        />
        <MetricCard
          label="Verification Pass"
          value={formatPercent(m.verification_pass_rate)}
          sub={`${m.verification_runs_total} offline sandbox runs`}
          ratio={m.verification_pass_rate}
          icon={ShieldCheck}
        />
        <MetricCard
          label="First-Pass Clean"
          value={formatPercent(m.first_pass_verification_rate)}
          sub={`Avg ${(m.avg_repair_attempts_per_task || 0).toFixed(2)} repairs per task`}
          ratio={m.first_pass_verification_rate}
          icon={CheckCircle2}
        />
        <MetricCard
          label="Compute & Spend"
          value={formatUSD(m.total_estimated_cost_usd)}
          badge={`${m.total_repositories} repos`}
          sub={`Avg ${formatUSD(m.avg_cost_per_successful_task_usd)} / PR · ${formatDurationSeconds(m.avg_time_to_pr_seconds)}`}
          icon={Coins}
        />
      </div>

      <div className="arch-panel px-5 py-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <span className="text-xs font-semibold text-[var(--color-foreground)]">
              Pipeline Distribution
            </span>
            <span className="rounded-full bg-[var(--color-muted)] px-2 py-0.5 font-mono text-[11px] tabular-nums text-[var(--color-muted-foreground)]">
              {tasks.length} tasks
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {buckets.map((b) => (
              <button
                key={b.key}
                type="button"
                onClick={() => onFilterStatus?.(b.key)}
                className="group inline-flex cursor-pointer items-center gap-1.5 rounded-full border border-transparent px-2.5 py-1 text-xs text-[var(--color-muted-foreground)] transition-colors hover:border-[var(--color-border)] hover:bg-[var(--color-card-elevated)] hover:text-[var(--color-foreground)]"
              >
                <span className={`h-2 w-2 rounded-full ${b.dot}`} />
                <span>{b.label}</span>
                <span className="font-mono text-[11px] font-semibold tabular-nums text-[var(--color-foreground)]">
                  {b.count}
                </span>
                <ArrowUpRight
                  aria-hidden={true}
                  className="h-3 w-3 opacity-0 transition-opacity group-hover:opacity-100"
                />
              </button>
            ))}
          </div>
        </div>

        <div className="mt-3 flex h-2 w-full gap-1 overflow-hidden rounded-full bg-[var(--color-muted)] p-[1px]">
          {tasks.length === 0 ? (
            <div className="h-full w-full rounded-full bg-[var(--color-muted)]" />
          ) : (
            buckets.map((b) =>
              b.count > 0 ? (
                <button
                  key={b.key}
                  type="button"
                  title={`${b.label}: ${b.count}`}
                  aria-label={`Filter by ${b.label} (${b.count})`}
                  onClick={() => onFilterStatus?.(b.key)}
                  className={`h-full cursor-pointer rounded-full transition-opacity duration-150 hover:opacity-75 ${b.bar}`}
                  style={{ width: `${(b.count / totalBucketTasks) * 100}%` }}
                />
              ) : null,
            )
          )}
        </div>

        {m.needs_human_count > 0 && (
          <div className="mt-3 flex items-center gap-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-3 py-2 text-xs text-[var(--color-muted-foreground)]">
            <AlertTriangle aria-hidden={true} className="h-3.5 w-3.5 shrink-0 text-[var(--color-warn)]" />
            <span>
              {m.needs_human_count} task(s) escalated to human intervention with preserved workspaces.
            </span>
          </div>
        )}
      </div>
    </section>
  );
}

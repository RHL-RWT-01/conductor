"use client";

import { AlertTriangle, ArrowUpRight } from "lucide-react";
import { formatDurationSeconds, formatPercent, formatUSD } from "@/lib/api";
import type { FactoryMetrics, Task } from "@/lib/types";

interface TelemetryChartsProps {
  metrics: FactoryMetrics | null;
  tasks: Task[];
  loading: boolean;
  onFilterStatus?: (status: string) => void;
}

function MetricCell({
  index,
  label,
  value,
  sub,
  ratio,
}: {
  index: string;
  label: string;
  value: string;
  sub: string;
  ratio?: number;
}) {
  const clamped = ratio !== undefined ? Math.max(0, Math.min(1, ratio || 0)) : undefined;

  return (
    <div className="flex flex-col justify-between bg-[var(--color-card)] p-5">
      <span className="section-eyebrow">
        {index} // {label}
      </span>

      <div className="mt-4">
        <div className="font-sans text-[34px] font-medium leading-none tracking-[-0.04em] tabular-nums text-[var(--color-foreground)]">
          {value}
        </div>
        <p className="mt-2 font-mono text-[11px] text-[var(--color-muted-foreground)]">{sub}</p>
      </div>

      {clamped !== undefined && (
        <div className="mt-4 h-[2px] w-full bg-[var(--color-muted)]">
          <div
            className="h-full bg-[var(--color-ink)] transition-[width] duration-500 ease-out"
            style={{ width: `${Math.round(clamped * 100)}%` }}
          />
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
      <section aria-label="Loading telemetry" className="arch-panel">
        <div className="grid grid-cols-1 gap-px bg-[var(--color-border)] sm:grid-cols-2 xl:grid-cols-4">
          {[0, 1, 2, 3].map((i) => (
            <div key={i} className="h-[146px] bg-[var(--color-card)] p-5">
              <div className="skeleton h-2.5 w-28" />
              <div className="skeleton mt-5 h-8 w-24" />
              <div className="skeleton mt-3 h-2.5 w-36" />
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
    <section
      aria-label="Conductor Reliability & Telemetry"
      className="arch-crosshair border border-[var(--color-border)] bg-[var(--color-card)]"
    >
      <div className="grid grid-cols-1 gap-px bg-[var(--color-border)] sm:grid-cols-2 xl:grid-cols-4">
        <MetricCell
          index="M-01"
          label="Issue → Draft PR"
          value={formatPercent(m.issue_to_pr_completion_rate)}
          sub={`${m.pr_created_count} of ${m.total_tasks} tasks delivered`}
          ratio={m.issue_to_pr_completion_rate}
        />
        <MetricCell
          index="M-02"
          label="Verification Pass"
          value={formatPercent(m.verification_pass_rate)}
          sub={`${m.verification_runs_total} offline sandbox runs`}
          ratio={m.verification_pass_rate}
        />
        <MetricCell
          index="M-03"
          label="First-Pass Clean"
          value={formatPercent(m.first_pass_verification_rate)}
          sub={`avg ${(m.avg_repair_attempts_per_task || 0).toFixed(2)} repairs / task`}
          ratio={m.first_pass_verification_rate}
        />

        <div className="flex flex-col justify-between bg-[var(--color-card)] p-5">
          <div className="flex items-center justify-between gap-2">
            <span className="section-eyebrow">M-04 // ECONOMICS</span>
            <span className="font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[var(--color-muted-foreground)]">
              {m.total_repositories} REPOS
            </span>
          </div>

          <div className="mt-4">
            <div className="flex items-baseline justify-between gap-2">
              <span className="font-sans text-[34px] font-medium leading-none tracking-[-0.04em] tabular-nums text-[var(--color-foreground)]">
                {formatUSD(m.total_estimated_cost_usd)}
              </span>
              <span className="font-mono text-xs tabular-nums text-[var(--color-muted-foreground)]">
                {formatDurationSeconds(m.avg_time_to_pr_seconds)} / PR
              </span>
            </div>
            <p className="mt-2 font-mono text-[11px] text-[var(--color-muted-foreground)]">
              avg {formatUSD(m.avg_cost_per_successful_task_usd)} per successful PR
            </p>
          </div>

          <div className="mt-4 h-[2px] w-full bg-[var(--color-muted)]">
            <div className="h-full w-full bg-[var(--color-border-strong)]" />
          </div>
        </div>
      </div>

      <div className="border-t border-[var(--color-border)] bg-[var(--color-card-elevated)] px-5 py-3.5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <span className="section-eyebrow text-[var(--color-foreground)]">
            PIPELINE DISTRIBUTION · {tasks.length} TOTAL TASKS
          </span>

          <div className="flex flex-wrap items-center gap-4">
            {buckets.map((b) => (
              <button
                key={b.key}
                type="button"
                onClick={() => onFilterStatus?.(b.key)}
                className="group inline-flex cursor-pointer items-center gap-1.5 font-mono text-[11px] text-[var(--color-muted-foreground)] transition-colors hover:text-[var(--color-foreground)]"
              >
                <span className={`h-1.5 w-1.5 ${b.dot}`} />
                <span>{b.label}</span>
                <span className="font-semibold tabular-nums text-[var(--color-foreground)]">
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

        <div className="mt-3 flex h-[5px] w-full gap-px bg-[var(--color-border)]">
          {tasks.length === 0 ? (
            <div className="h-full w-full bg-[var(--color-muted)]" />
          ) : (
            buckets.map((b) =>
              b.count > 0 ? (
                <button
                  key={b.key}
                  type="button"
                  title={`${b.label}: ${b.count}`}
                  aria-label={`Filter by ${b.label} (${b.count})`}
                  onClick={() => onFilterStatus?.(b.key)}
                  className={`h-full cursor-pointer transition-opacity duration-150 hover:opacity-75 ${b.bar}`}
                  style={{ width: `${(b.count / totalBucketTasks) * 100}%` }}
                />
              ) : null,
            )
          )}
        </div>

        {m.needs_human_count > 0 && (
          <div className="mt-2.5 flex items-center gap-1.5 font-mono text-[11px] text-[var(--color-muted-foreground)]">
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

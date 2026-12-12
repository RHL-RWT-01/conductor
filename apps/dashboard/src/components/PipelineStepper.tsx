"use client";

import { Check, CircleAlert } from "lucide-react";
import type { TaskStatus } from "@/lib/types";

const STAGES: { key: string; code: string; label: string }[] = [
  { key: "intake", code: "01", label: "Intake" },
  { key: "analysis", code: "02", label: "Analysis" },
  { key: "approval", code: "03", label: "Plan Gate" },
  { key: "implement", code: "04", label: "Agent" },
  { key: "verify", code: "05", label: "Verify" },
  { key: "review", code: "06", label: "Review" },
  { key: "pr", code: "07", label: "Draft PR" },
];

function stageIndexForStatus(status: TaskStatus): number {
  switch (status) {
    case "queued":
      return 0;
    case "analyzing":
      return 1;
    case "awaiting_plan_approval":
    case "rejected":
      return 2;
    case "implementing":
      return 3;
    case "verifying":
    case "repairing":
      return 4;
    case "reviewing":
      return 5;
    case "creating_pr":
    case "pr_created":
      return 6;
    case "needs_human":
      return 4;
    default:
      return 1;
  }
}

export function PipelineStepper({ status }: { status: TaskStatus }) {
  const activeIdx = stageIndexForStatus(status);
  const isAllDone = status === "pr_created";
  const isError = status === "failed" || status === "rejected" || status === "cancelled";
  const isWarning =
    status === "awaiting_plan_approval" || status === "needs_human" || status === "repairing";

  return (
    <nav aria-label="Task Pipeline Progress" className="w-full overflow-x-auto">
      <ol className="grid min-w-[560px] grid-cols-7 gap-px border border-[var(--color-border)] bg-[var(--color-border)]">
        {STAGES.map((stage, idx) => {
          const completed = isAllDone || idx < activeIdx;
          const active = !isAllDone && idx === activeIdx;

          let barColor = "bg-transparent";
          let textClass = "text-[var(--color-muted-foreground)]";
          let cellBg = "bg-[var(--color-card-elevated)]";

          if (completed) {
            barColor = "bg-[var(--color-ink)]";
            textClass = "text-[var(--color-foreground)]";
            cellBg = "bg-[var(--color-card)]";
          } else if (active && isError) {
            barColor = "bg-[var(--color-danger)]";
            textClass = "text-[var(--color-danger-text)]";
            cellBg = "bg-[var(--color-card)]";
          } else if (active && isWarning) {
            barColor = "bg-[var(--color-warn)]";
            textClass = "text-[var(--color-foreground)]";
            cellBg = "bg-[var(--color-card)]";
          } else if (active) {
            barColor = "bg-[var(--color-ink)]";
            textClass = "text-[var(--color-foreground)]";
            cellBg = "bg-[var(--color-card)]";
          }

          return (
            <li key={stage.key} className={`relative px-2.5 py-2 ${cellBg}`}>
              <div className={`absolute inset-x-0 top-0 h-[2px] ${barColor}`} />
              <div className="flex items-center justify-between gap-1 font-mono text-[10px]">
                <span className="text-[var(--color-muted-foreground)]">{stage.code}</span>
                {completed ? (
                  <Check aria-hidden={true} className="h-3 w-3 text-[var(--color-ok)]" />
                ) : active && (isError || isWarning) ? (
                  <CircleAlert
                    aria-hidden={true}
                    className={`h-3 w-3 ${isError ? "text-[var(--color-danger)]" : "text-[var(--color-warn)]"}`}
                  />
                ) : active ? (
                  <span className="h-1.5 w-1.5 animate-pulse bg-[var(--color-ink)]" />
                ) : (
                  <span className="h-1 w-1 bg-[var(--color-border-strong)]" />
                )}
              </div>
              <div className={`mt-1 truncate font-mono text-[11px] font-medium ${textClass}`}>
                {stage.label}
              </div>
            </li>
          );
        })}
      </ol>
    </nav>
  );
}

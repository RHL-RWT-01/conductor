"use client";

interface StatusStyle {
  label: string;
  dot: string;
  text?: string;
  pulse?: boolean;
}

const STATUS_MAP: Record<string, StatusStyle> = {
  completed: { label: "Completed", dot: "bg-[var(--color-ok)]" },
  passed: { label: "Passed", dot: "bg-[var(--color-ok)]" },
  approved: { label: "Approved", dot: "bg-[var(--color-ok)]" },
  approve: { label: "Approve", dot: "bg-[var(--color-ok)]" },
  approve_with_notes: { label: "Approve w/ Notes", dot: "bg-[var(--color-ok)]" },
  pr_created: { label: "Draft PR Ready", dot: "bg-[var(--color-ok)]" },
  accepted: { label: "Accepted", dot: "bg-[var(--color-ok)]" },

  auto_draft_pr: { label: "Auto Draft PR", dot: "bg-[var(--color-ink)]" },
  require_plan_approval: { label: "Plan Gate", dot: "bg-[var(--color-dot-idle)]" },

  awaiting_plan_approval: { label: "Awaiting Approval", dot: "bg-[var(--color-warn)]", pulse: true },
  pending_approval: { label: "Pending Approval", dot: "bg-[var(--color-warn)]", pulse: true },
  waiting_signal: { label: "Waiting Signal", dot: "bg-[var(--color-warn)]", pulse: true },
  needs_human: { label: "Needs Human", dot: "bg-[var(--color-warn)]" },

  repairing: { label: "Repairing", dot: "bg-[var(--color-warn)]", pulse: true },
  running: { label: "Running", dot: "bg-[var(--color-ink)]", pulse: true },
  analyzing: { label: "Analyzing", dot: "bg-[var(--color-ink)]", pulse: true },
  implementing: { label: "Implementing", dot: "bg-[var(--color-ink)]", pulse: true },
  verifying: { label: "Verifying", dot: "bg-[var(--color-ink)]", pulse: true },
  reviewing: { label: "Reviewing", dot: "bg-[var(--color-ink)]", pulse: true },
  creating_pr: { label: "Creating PR", dot: "bg-[var(--color-ok)]", pulse: true },

  pending: { label: "Pending", dot: "bg-[var(--color-dot-idle)]", text: "text-[var(--color-muted-foreground)]" },
  queued: { label: "Queued", dot: "bg-[var(--color-dot-idle)]", text: "text-[var(--color-muted-foreground)]" },
  not_run: { label: "Not Run", dot: "bg-[var(--color-dot-idle)]", text: "text-[var(--color-muted-foreground)]" },
  not_configured: { label: "Unconfigured", dot: "bg-[var(--color-dot-idle)]", text: "text-[var(--color-muted-foreground)]" },
  deduplicated: { label: "Deduplicated", dot: "bg-[var(--color-dot-idle)]", text: "text-[var(--color-muted-foreground)]" },
  ignored: { label: "Ignored", dot: "bg-[var(--color-dot-idle)]", text: "text-[var(--color-muted-foreground)]" },
  cancelled: { label: "Cancelled", dot: "bg-[var(--color-dot-idle)]", text: "text-[var(--color-muted-foreground)]" },

  failed: { label: "Failed", dot: "bg-[var(--color-danger)]", text: "text-[var(--color-danger-text)]" },
  error: { label: "Error", dot: "bg-[var(--color-danger)]", text: "text-[var(--color-danger-text)]" },
  rejected: { label: "Rejected", dot: "bg-[var(--color-danger)]", text: "text-[var(--color-danger-text)]" },
  block: { label: "Blocked", dot: "bg-[var(--color-danger)]", text: "text-[var(--color-danger-text)]" },
  blocked_budget: { label: "Budget Cap", dot: "bg-[var(--color-danger)]", text: "text-[var(--color-danger-text)]" },
  blocked_recursion: { label: "Recursion Cap", dot: "bg-[var(--color-warn)]" },
};

export function StatusBadge({ status }: { status?: string }) {
  const key = (status || "pending").toLowerCase();
  const cfg = STATUS_MAP[key] || {
    label: status || "Unknown",
    dot: "bg-[var(--color-dot-idle)]",
    text: "text-[var(--color-muted-foreground)]",
  };

  return (
    <span
      className={`inline-flex items-center gap-1.5 whitespace-nowrap rounded-[2px] border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 font-mono text-[10px] font-medium uppercase tracking-[0.06em] ${
        cfg.text || "text-[var(--color-foreground)]"
      }`}
    >
      <span
        aria-hidden={true}
        className={`h-1.5 w-1.5 shrink-0 ${cfg.dot} ${cfg.pulse ? "animate-pulse" : ""}`}
      />
      <span>{cfg.label}</span>
    </span>
  );
}

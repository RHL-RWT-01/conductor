"use client";

import { useMemo, useState } from "react";
import {
  Bug,
  Check,
  Clock,
  Copy,
  Eye,
  EyeOff,
  GitBranch,
  Layers,
  ListTodo,
  Plus,
  ShieldAlert,
  ShieldCheck,
  Trash2,
  Webhook,
  X,
  Zap,
} from "lucide-react";
import { factoryApi, formatRelativeTime } from "@/lib/api";
import type {
  AutonomyMode,
  BudgetStatus,
  Repository,
  TriggerEvent,
  TriggerFilter,
  TriggerRule,
  TriggerSource,
} from "@/lib/types";
import { StatusBadge } from "./StatusBadge";

interface TriggersViewProps {
  budget: BudgetStatus | null;
  triggers: TriggerRule[];
  triggerEvents: TriggerEvent[];
  repos: Repository[];
  repoNameById: Record<string, string>;
  demoMode: boolean;
  searchQuery: string;
  onSelectTask: (taskId: string) => void;
  onToggleTrigger: (rule: TriggerRule, nextEnabled: boolean) => Promise<void>;
  onDeleteTrigger: (rule: TriggerRule) => Promise<void>;
  onCreatedTrigger: (rule: TriggerRule, webhookPath: string) => void;
  onNotify: (msg: string, kind?: "ok" | "err") => void;
}

const SOURCE_META: Record<
  TriggerSource,
  {
    label: string;
    description: string;
    icon: React.ComponentType<{ className?: string; "aria-hidden"?: boolean }>;
  }
> = {
  github: {
    label: "GitHub",
    description: "Issues, /factory comments & CI failures",
    icon: GitBranch,
  },
  sentry: {
    label: "Sentry",
    description: "Production errors & alert webhooks",
    icon: Bug,
  },
  linear: {
    label: "Linear",
    description: "Linear issue create/update webhooks",
    icon: Layers,
  },
  jira: {
    label: "Jira",
    description: "Jira issue created/updated webhooks",
    icon: ListTodo,
  },
  custom: {
    label: "Custom JSON",
    description: "Any system via HMAC + dot-path mapping",
    icon: Webhook,
  },
  schedule: {
    label: "Schedule",
    description: "Recurring autonomous maintenance loop",
    icon: Clock,
  },
};

function webhookPath(rule: TriggerRule): string {
  if (rule.source === "schedule") return "";
  return `/api/v1/webhooks/${rule.source}/${rule.id}`;
}

function formatBudgetUSD(val?: number): string {
  return `$${(val ?? 0).toFixed(2)}`;
}

export function TriggersView({
  budget,
  triggers,
  triggerEvents,
  repos,
  repoNameById,
  demoMode,
  searchQuery,
  onSelectTask,
  onToggleTrigger,
  onDeleteTrigger,
  onCreatedTrigger,
  onNotify,
}: TriggersViewProps) {
  const [createOpen, setCreateOpen] = useState(false);
  const [revealedSecrets, setRevealedSecrets] = useState<Record<string, boolean>>({});
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);

  const q = searchQuery.trim().toLowerCase();

  const filteredTriggers = useMemo(() => {
    if (!q) return triggers;
    return triggers.filter((tr) => {
      const repoName = (repoNameById[tr.repository_id] || "").toLowerCase();
      return (
        tr.name.toLowerCase().includes(q) ||
        tr.id.toLowerCase().includes(q) ||
        tr.source.toLowerCase().includes(q) ||
        repoName.includes(q)
      );
    });
  }, [triggers, q, repoNameById]);

  const filteredEvents = useMemo(() => {
    if (!q) return triggerEvents;
    return triggerEvents.filter((ev) => {
      const repoName = (ev.repository_id ? repoNameById[ev.repository_id] || "" : "").toLowerCase();
      return (
        ev.event_type.toLowerCase().includes(q) ||
        ev.status.toLowerCase().includes(q) ||
        (ev.dedupe_key || "").toLowerCase().includes(q) ||
        (ev.reason || "").toLowerCase().includes(q) ||
        (ev.task_id || "").toLowerCase().includes(q) ||
        repoName.includes(q)
      );
    });
  }, [triggerEvents, q, repoNameById]);

  const enabledCount = triggers.filter((t) => t.enabled).length;
  const scheduledCount = triggers.filter((t) => t.source === "schedule").length;
  const acceptedEvents = triggerEvents.filter((e) => e.status === "accepted").length;
  const blockedEvents = triggerEvents.filter(
    (e) => e.status === "blocked_budget" || e.status === "blocked_recursion",
  ).length;
  const dedupedEvents = triggerEvents.filter((e) => e.status === "deduplicated").length;

  const spend = budget?.daily_spend_usd ?? 0;
  const cap = budget?.daily_budget_cap_usd ?? 0;
  const exceeded = budget?.budget_exceeded ?? false;
  const budgetPct = cap > 0 ? Math.min(100, Math.round((spend / cap) * 100)) : 0;

  const copyText = async (key: string, value: string, label: string) => {
    try {
      await navigator.clipboard.writeText(value);
      setCopiedKey(key);
      onNotify(`Copied ${label} to clipboard.`);
      setTimeout(() => {
        setCopiedKey((curr) => (curr === key ? null : curr));
      }, 2000);
    } catch {
      onNotify(`Could not copy ${label}.`, "err");
    }
  };

  const fullWebhookUrl = (rule: TriggerRule): string => {
    const path = webhookPath(rule);
    if (!path) return "";
    if (typeof window !== "undefined") {
      return `${window.location.origin}${path}`;
    }
    return path;
  };

  const handleToggle = async (rule: TriggerRule) => {
    setBusyId(rule.id);
    try {
      await onToggleTrigger(rule, !rule.enabled);
    } finally {
      setBusyId(null);
    }
  };

  const handleDelete = async (rule: TriggerRule) => {
    setBusyId(rule.id);
    try {
      await onDeleteTrigger(rule);
    } finally {
      setBusyId(null);
    }
  };

  return (
    <div className="space-y-6">
      {/* 3-Cell Hairline Guardrail & Autonomy Matrix */}
      <div className="arch-crosshair grid grid-cols-1 gap-px border border-[var(--color-border)] bg-[var(--color-border)] lg:grid-cols-3">
        {/* Daily Budget Circuit Breaker */}
        <section className="flex flex-col justify-between bg-[var(--color-card)] p-5">
          <div className="flex items-start justify-between gap-2">
            <span className="section-eyebrow">G-01 // DAILY BUDGET BREAKER</span>
            <span className="inline-flex items-center gap-1.5 rounded-[2px] border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[var(--color-foreground)]">
              <span
                className={`h-1.5 w-1.5 ${exceeded ? "bg-[var(--color-danger)]" : "bg-[var(--color-ok)]"}`}
              />
              {exceeded ? "Tripped" : "Armed"}
            </span>
          </div>

          <div className="mt-4 flex items-baseline gap-2">
            <span className="font-sans text-[32px] font-medium leading-none tracking-[-0.04em] tabular-nums text-[var(--color-foreground)]">
              {formatBudgetUSD(spend)}
            </span>
            <span className="font-mono text-xs tabular-nums text-[var(--color-muted-foreground)]">
              / {cap > 0 ? `${formatBudgetUSD(cap)} UTC cap` : "Uncapped"}
            </span>
          </div>

          <div className="mt-4">
            <div className="h-[3px] w-full bg-[var(--color-muted)]">
              <div
                className={`h-full transition-[width] duration-300 ${
                  exceeded ? "bg-[var(--color-danger)]" : "bg-[var(--color-ink)]"
                }`}
                style={{ width: `${cap > 0 ? Math.max(budgetPct, spend > 0 ? 3 : 0) : 0}%` }}
              />
            </div>
            <p className="mt-2 font-mono text-[11px] text-[var(--color-muted-foreground)]">
              {exceeded
                ? "Autonomous intake paused until UTC midnight reset."
                : cap > 0
                  ? `${budgetPct}% of daily autonomous LLM cap consumed.`
                  : "Set FACTORY_DAILY_BUDGET_USD to enforce spend limits."}
            </p>
          </div>
        </section>

        {/* Active Autonomous Rules */}
        <section className="flex flex-col justify-between bg-[var(--color-card)] p-5">
          <div className="flex items-start justify-between gap-2">
            <span className="section-eyebrow">G-02 // AUTONOMOUS RULES</span>
            <Zap aria-hidden={true} className="h-4 w-4 text-[var(--color-muted-foreground)]" />
          </div>

          <div className="mt-4 flex items-baseline gap-2">
            <span className="font-sans text-[32px] font-medium leading-none tracking-[-0.04em] tabular-nums text-[var(--color-foreground)]">
              {enabledCount}
            </span>
            <span className="font-mono text-xs tabular-nums text-[var(--color-muted-foreground)]">
              enabled / {triggers.length} configured
            </span>
          </div>

          <div className="mt-4 flex flex-wrap gap-2 font-mono text-[11px] text-[var(--color-muted-foreground)]">
            <span className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 tabular-nums">
              {triggers.length - scheduledCount} webhooks
            </span>
            <span className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 tabular-nums">
              {scheduledCount} scheduled
            </span>
            <span className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 tabular-nums text-[var(--color-foreground)]">
              {triggers.filter((t) => t.autonomy_mode === "auto_draft_pr").length} auto-PR
            </span>
          </div>
        </section>

        {/* Recent Trigger Events Summary */}
        <section className="flex flex-col justify-between bg-[var(--color-card)] p-5">
          <div className="flex items-start justify-between gap-2">
            <span className="section-eyebrow">G-03 // INBOUND EVALUATIONS</span>
            <span className="font-mono text-[10px] uppercase text-[var(--color-muted-foreground)]">
              LAST 50
            </span>
          </div>

          <div className="mt-4 flex items-baseline gap-2">
            <span className="font-sans text-[32px] font-medium leading-none tracking-[-0.04em] tabular-nums text-[var(--color-foreground)]">
              {triggerEvents.length}
            </span>
            <span className="font-mono text-xs text-[var(--color-muted-foreground)]">
              audited webhook &amp; cron ticks
            </span>
          </div>

          <div className="mt-4 flex flex-wrap gap-2 font-mono text-[11px] text-[var(--color-muted-foreground)]">
            <span className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 tabular-nums text-[var(--color-foreground)]">
              {acceptedEvents} accepted
            </span>
            <span className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 tabular-nums">
              {dedupedEvents} deduped
            </span>
            <span className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 tabular-nums">
              {blockedEvents} guardrailed
            </span>
          </div>
        </section>
      </div>

      {/* Configured Rules Panel */}
      <section className="arch-panel">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--color-border)] px-5 py-4">
          <div>
            <span className="section-eyebrow">04.1 // WEBHOOK &amp; CRON ROUTING</span>
            <h2 className="mt-1 text-base font-semibold tracking-[-0.02em] text-[var(--color-foreground)]">
              Configured Autonomous Triggers
            </h2>
          </div>
          <button
            type="button"
            onClick={() => setCreateOpen(true)}
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-[2px] bg-[var(--color-ink)] px-3.5 py-2 font-mono text-[11px] font-medium uppercase tracking-[0.06em] text-[var(--color-on-ink)] transition-colors duration-150 hover:bg-[var(--color-accent)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
          >
            <Plus aria-hidden={true} className="h-3.5 w-3.5" />
            New Trigger Rule
          </button>
        </div>

        {filteredTriggers.length === 0 ? (
          <div className="arch-hatch p-12 text-center">
            <p className="font-mono text-xs uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]">
              NO AUTONOMOUS TRIGGERS CONFIGURED
            </p>
            <p className="mx-auto mt-2 max-w-md text-xs text-[var(--color-muted-foreground)]">
              Attach HMAC-verified GitHub, Sentry, or Custom JSON webhooks—or schedule recurring
              autonomous maintenance loops—so Conductor operates continuously.
            </p>
            <button
              type="button"
              onClick={() => setCreateOpen(true)}
              className="mt-5 inline-flex cursor-pointer items-center gap-1.5 rounded-[2px] bg-[var(--color-ink)] px-4 py-2 font-mono text-[11px] font-medium uppercase tracking-[0.06em] text-[var(--color-on-ink)] hover:bg-[var(--color-accent)]"
            >
              <Plus aria-hidden={true} className="h-3.5 w-3.5" />
              Create First Trigger
            </button>
          </div>
        ) : (
          <div className="divide-y divide-[var(--color-border)]">
            {filteredTriggers.map((rule) => {
              const meta = SOURCE_META[rule.source] || SOURCE_META.custom;
              const SourceIcon = meta.icon;
              const isWebhook = rule.source !== "schedule";
              const url = fullWebhookUrl(rule);
              const secretVisible = !!revealedSecrets[rule.id];
              const isBusy = busyId === rule.id;

              return (
                <div
                  key={rule.id}
                  className={`p-5 transition-colors ${
                    rule.enabled ? "bg-[var(--color-card)]" : "bg-[var(--color-card-elevated)] opacity-75"
                  }`}
                >
                  <div className="flex flex-wrap items-start justify-between gap-4">
                    <div className="flex min-w-0 items-start gap-3.5">
                      <span
                        className={`mt-0.5 flex h-9 w-9 shrink-0 items-center justify-center rounded-[2px] border ${
                          rule.enabled
                            ? "border-[var(--color-ink)] bg-[var(--color-ink)] text-[var(--color-on-ink)]"
                            : "border-[var(--color-border-strong)] bg-[var(--color-muted)] text-[var(--color-muted-foreground)]"
                        }`}
                      >
                        <SourceIcon aria-hidden={true} className="h-4 w-4" />
                      </span>

                      <div className="min-w-0">
                        <div className="flex flex-wrap items-center gap-2">
                          <h3 className="text-sm font-semibold tracking-[-0.01em] text-[var(--color-foreground)]">
                            {rule.name}
                          </h3>
                          <span className="rounded-[2px] border border-[var(--color-border)] bg-[var(--color-muted)] px-1.5 py-0.5 font-mono text-[10px] uppercase tracking-[0.06em] text-[var(--color-muted-foreground)]">
                            {meta.label}
                          </span>
                          <StatusBadge status={rule.autonomy_mode} />
                        </div>

                        <div className="mt-1.5 flex flex-wrap items-center gap-x-3.5 gap-y-1 font-mono text-[11px] text-[var(--color-muted-foreground)]">
                          <span className="font-medium text-[var(--color-foreground)]">
                            {repoNameById[rule.repository_id] || rule.repository_id}
                          </span>
                          <span>cooldown={rule.cooldown_seconds}s</span>
                          <span>max_depth={rule.max_recursion_depth}</span>
                          <span>priority={rule.priority}</span>
                          {rule.last_triggered_at && (
                            <span>last fired {formatRelativeTime(rule.last_triggered_at)}</span>
                          )}
                        </div>

                        {/* Filter Spec Chips */}
                        <div className="mt-2.5 flex flex-wrap gap-1.5 font-mono text-[10px]">
                          {rule.filter.labels && rule.filter.labels.length > 0 && (
                            <span className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 text-[var(--color-muted-foreground)]">
                              labels={rule.filter.labels.join(",")}
                            </span>
                          )}
                          {rule.filter.command_prefix && (
                            <span className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 text-[var(--color-muted-foreground)]">
                              cmd={rule.filter.command_prefix}
                            </span>
                          )}
                          {rule.filter.branches && rule.filter.branches.length > 0 && (
                            <span className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 text-[var(--color-muted-foreground)]">
                              branches={rule.filter.branches.join(",")}
                            </span>
                          )}
                          {rule.source === "schedule" && rule.filter.interval_minutes && (
                            <span className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 text-[var(--color-foreground)]">
                              every {rule.filter.interval_minutes}m
                            </span>
                          )}
                          {rule.source === "schedule" && rule.filter.prompt_title && (
                            <span className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 text-[var(--color-foreground)]">
                              task=&ldquo;{rule.filter.prompt_title}&rdquo;
                            </span>
                          )}
                          {rule.source === "custom" && rule.filter.title_path && (
                            <span className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-2 py-0.5 text-[var(--color-muted-foreground)]">
                              title={rule.filter.title_path}
                            </span>
                          )}
                        </div>
                      </div>
                    </div>

                    {/* Industrial Rocker Switch & Delete */}
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        role="switch"
                        aria-checked={rule.enabled}
                        aria-label={`${rule.enabled ? "Disable" : "Enable"} trigger ${rule.name}`}
                        disabled={isBusy}
                        onClick={() => void handleToggle(rule)}
                        className={`inline-flex cursor-pointer items-center gap-1.5 rounded-[2px] border px-2.5 py-1 font-mono text-[10px] font-medium uppercase tracking-[0.08em] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)] disabled:opacity-50 ${
                          rule.enabled
                            ? "border-[var(--color-border-strong)] bg-[var(--color-card-elevated)] text-[var(--color-foreground)]"
                            : "border-[var(--color-border)] bg-[var(--color-muted)] text-[var(--color-muted-foreground)]"
                        }`}
                      >
                        <span
                          className={`h-1.5 w-1.5 ${rule.enabled ? "bg-[var(--color-ok)]" : "bg-[var(--color-dot-idle)]"}`}
                        />
                        {rule.enabled ? "ACTIVE" : "PAUSED"}
                      </button>

                      <button
                        type="button"
                        disabled={isBusy}
                        onClick={() => void handleDelete(rule)}
                        aria-label={`Delete trigger ${rule.name}`}
                        className="cursor-pointer rounded-[2px] border border-[var(--color-border)] p-1.5 text-[var(--color-muted-foreground)] transition-colors hover:border-[var(--color-danger)] hover:text-[var(--color-danger-text)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)] disabled:opacity-50"
                      >
                        <Trash2 aria-hidden={true} className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  </div>

                  {/* Terminal Slab for Webhook URL & HMAC Secret */}
                  {isWebhook && (
                    <div className="mt-4 grid grid-cols-1 gap-px border border-[var(--color-terminal-border)] bg-[var(--color-terminal-border)] md:grid-cols-2">
                      <div className="flex items-center justify-between gap-3 bg-[var(--color-terminal)] px-3.5 py-2.5">
                        <div className="min-w-0">
                          <span className="flex items-center gap-1.5 font-mono text-[9px] uppercase tracking-[0.14em] text-[var(--color-terminal-subtle)]">
                            <span className="h-1.5 w-1.5 bg-[var(--color-terminal-subtle)]" />
                            POST WEBHOOK ENDPOINT
                          </span>
                          <code className="mt-0.5 block truncate font-mono text-[11px] text-[var(--color-terminal-fg)]">
                            {url}
                          </code>
                        </div>
                        <button
                          type="button"
                          onClick={() => void copyText(`url-${rule.id}`, url, "webhook URL")}
                          aria-label="Copy webhook URL"
                          className="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-[2px] border border-white/20 bg-white/5 px-2 py-1 font-mono text-[10px] uppercase tracking-[0.06em] text-[var(--color-terminal-fg)] transition-colors hover:bg-[#F3F3F0] hover:text-[#141413]"
                        >
                          {copiedKey === `url-${rule.id}` ? (
                            <Check aria-hidden={true} className="h-3 w-3" />
                          ) : (
                            <Copy aria-hidden={true} className="h-3 w-3" />
                          )}
                          Copy
                        </button>
                      </div>

                      {rule.webhook_secret && (
                        <div className="flex items-center justify-between gap-3 bg-[var(--color-terminal)] px-3.5 py-2.5">
                          <div className="min-w-0">
                            <span className="block font-mono text-[9px] uppercase tracking-[0.14em] text-[var(--color-terminal-subtle)]">
                              HMAC-SHA256 SIGNING SECRET
                            </span>
                            <code className="mt-0.5 block truncate font-mono text-[11px] text-[var(--color-terminal-fg)]">
                              {secretVisible ? rule.webhook_secret : "whsec_••••••••••••••••••••••••"}
                            </code>
                          </div>
                          <div className="flex shrink-0 items-center gap-1">
                            <button
                              type="button"
                              onClick={() =>
                                setRevealedSecrets((prev) => ({
                                  ...prev,
                                  [rule.id]: !prev[rule.id],
                                }))
                              }
                              aria-label={secretVisible ? "Hide webhook secret" : "Reveal webhook secret"}
                              className="cursor-pointer rounded-[2px] border border-white/20 bg-white/5 p-1.5 text-[var(--color-terminal-subtle)] transition-colors hover:text-[var(--color-terminal-fg)]"
                            >
                              {secretVisible ? (
                                <EyeOff aria-hidden={true} className="h-3 w-3" />
                              ) : (
                                <Eye aria-hidden={true} className="h-3 w-3" />
                              )}
                            </button>
                            <button
                              type="button"
                              onClick={() =>
                                void copyText(
                                  `sec-${rule.id}`,
                                  rule.webhook_secret || "",
                                  "HMAC secret",
                                )
                              }
                              aria-label="Copy webhook secret"
                              className="inline-flex cursor-pointer items-center gap-1 rounded-[2px] border border-white/20 bg-white/5 px-2 py-1 font-mono text-[10px] uppercase tracking-[0.06em] text-[var(--color-terminal-fg)] transition-colors hover:bg-[#F3F3F0] hover:text-[#141413]"
                            >
                              {copiedKey === `sec-${rule.id}` ? (
                                <Check aria-hidden={true} className="h-3 w-3" />
                              ) : (
                                <Copy aria-hidden={true} className="h-3 w-3" />
                              )}
                              Copy
                            </button>
                          </div>
                        </div>
                      )}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </section>

      {/* Inbound Trigger Audit Ledger */}
      <section className="arch-panel">
        <div className="border-b border-[var(--color-border)] px-5 py-4">
          <span className="section-eyebrow">04.2 // AUDIT LEDGER</span>
          <h2 className="mt-1 text-base font-semibold tracking-[-0.02em] text-[var(--color-foreground)]">
            Recent Webhook &amp; Schedule Evaluations
          </h2>
        </div>

        {filteredEvents.length === 0 ? (
          <div className="arch-hatch p-10 text-center font-mono text-xs text-[var(--color-muted-foreground)]">
            No trigger events recorded yet.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead>
                <tr className="border-b border-[var(--color-border)] bg-[var(--color-card-elevated)] font-mono text-[10px] uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]">
                  <th className="px-5 py-2.5 font-medium">Outcome</th>
                  <th className="px-4 py-2.5 font-medium">Source / Event</th>
                  <th className="px-4 py-2.5 font-medium">Dedupe Key</th>
                  <th className="px-4 py-2.5 font-medium">Reason</th>
                  <th className="px-4 py-2.5 font-medium">Task</th>
                  <th className="px-5 py-2.5 text-right font-medium">Received</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[var(--color-border)]">
                {filteredEvents.map((ev) => (
                  <tr
                    key={ev.id}
                    className="transition-colors hover:bg-[var(--color-card-elevated)]"
                  >
                    <td className="px-5 py-3">
                      <StatusBadge status={ev.status} />
                    </td>
                    <td className="px-4 py-3">
                      <div className="font-mono font-medium text-[var(--color-foreground)]">
                        {ev.event_type}
                      </div>
                      <div className="font-mono text-[10px] uppercase text-[var(--color-muted-foreground)]">
                        {ev.source}
                        {ev.repository_id
                          ? ` · ${repoNameById[ev.repository_id] || ev.repository_id}`
                          : ""}
                      </div>
                    </td>
                    <td className="px-4 py-3 font-mono text-[11px] text-[var(--color-muted-foreground)]">
                      {ev.dedupe_key || "—"}
                    </td>
                    <td className="max-w-xs truncate px-4 py-3 text-[var(--color-muted-foreground)]">
                      {ev.reason || "—"}
                    </td>
                    <td className="px-4 py-3 font-mono">
                      {ev.task_id ? (
                        <button
                          type="button"
                          onClick={() => onSelectTask(ev.task_id!)}
                          className="cursor-pointer font-medium text-[var(--color-foreground)] underline decoration-[var(--color-border-strong)] underline-offset-2 hover:decoration-[var(--color-ink)]"
                        >
                          {ev.task_id}
                        </button>
                      ) : (
                        <span className="text-[var(--color-muted-foreground)]">—</span>
                      )}
                    </td>
                    <td className="px-5 py-3 text-right font-mono tabular-nums text-[var(--color-muted-foreground)]">
                      {formatRelativeTime(ev.created_at)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <CreateTriggerModal
        open={createOpen}
        repos={repos}
        demoMode={demoMode}
        onClose={() => setCreateOpen(false)}
        onCreated={onCreatedTrigger}
      />
    </div>
  );
}

interface CreateTriggerModalProps {
  open: boolean;
  repos: Repository[];
  demoMode: boolean;
  onClose: () => void;
  onCreated: (rule: TriggerRule, webhookPath: string) => void;
}

function CreateTriggerModal({
  open,
  repos,
  demoMode,
  onClose,
  onCreated,
}: CreateTriggerModalProps) {
  const [repoId, setRepoId] = useState("");
  const [name, setName] = useState("");
  const [source, setSource] = useState<TriggerSource>("github");
  const [autonomyMode, setAutonomyMode] = useState<AutonomyMode>("require_plan_approval");

  const [labels, setLabels] = useState("factory:auto, bug");
  const [commandPrefix, setCommandPrefix] = useState("/factory");
  const [branches, setBranches] = useState("main");

  const [titlePath, setTitlePath] = useState("alert.title");
  const [descriptionPath, setDescriptionPath] = useState("alert.description");
  const [dedupeKeyPath, setDedupeKeyPath] = useState("alert.id");
  const [recursionDepthPath, setRecursionDepthPath] = useState("metadata.recursion_depth");

  const [intervalMinutes, setIntervalMinutes] = useState(1440);
  const [promptTitle, setPromptTitle] = useState("");
  const [promptDescription, setPromptDescription] = useState("");

  const [cooldownSeconds, setCooldownSeconds] = useState(3600);
  const [maxRecursionDepth, setMaxRecursionDepth] = useState(2);
  const [priority, setPriority] = useState(5);

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  if (!open) return null;

  const selectedRepoId = repoId || repos[0]?.id || "";

  const splitCSV = (raw: string): string[] =>
    raw
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    if (!selectedRepoId) {
      setError("Onboard a repository before creating a trigger rule.");
      return;
    }
    if (!name.trim()) {
      setError("Rule name is required.");
      return;
    }
    if (source === "schedule" && !promptTitle.trim()) {
      setError("Scheduled triggers require a task title prompt.");
      return;
    }

    const filter: TriggerFilter = {};
    if (source === "github") {
      const parsedLabels = splitCSV(labels);
      const parsedBranches = splitCSV(branches);
      if (parsedLabels.length > 0) filter.labels = parsedLabels;
      if (commandPrefix.trim()) filter.command_prefix = commandPrefix.trim();
      if (parsedBranches.length > 0) filter.branches = parsedBranches;
    } else if (source === "custom") {
      if (titlePath.trim()) filter.title_path = titlePath.trim();
      if (descriptionPath.trim()) filter.description_path = descriptionPath.trim();
      if (dedupeKeyPath.trim()) filter.dedupe_key_path = dedupeKeyPath.trim();
      if (recursionDepthPath.trim()) filter.recursion_depth_path = recursionDepthPath.trim();
    } else if (source === "linear" || source === "jira") {
      const parsedLabels = labels
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean);
      if (parsedLabels.length > 0) filter.labels = parsedLabels;
    } else if (source === "schedule") {
      filter.interval_minutes = Math.max(5, Number(intervalMinutes) || 60);
      filter.prompt_title = promptTitle.trim();
      if (promptDescription.trim()) filter.prompt_description = promptDescription.trim();
    }

    if (demoMode) {
      const demoRule: TriggerRule = {
        id: `trg_demo_${Date.now().toString(36)}`,
        repository_id: selectedRepoId,
        name: name.trim(),
        source,
        enabled: true,
        webhook_secret: source === "schedule" ? undefined : `whsec_demo_${Date.now().toString(16)}`,
        autonomy_mode: autonomyMode,
        filter,
        cooldown_seconds: Math.max(0, cooldownSeconds),
        max_recursion_depth: Math.max(1, maxRecursionDepth),
        priority,
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
      };
      onCreated(demoRule, webhookPath(demoRule));
      setName("");
      onClose();
      return;
    }

    setSubmitting(true);
    try {
      const resp = await factoryApi.createTrigger({
        repository_id: selectedRepoId,
        name: name.trim(),
        source,
        enabled: true,
        autonomy_mode: autonomyMode,
        filter,
        cooldown_seconds: Math.max(0, cooldownSeconds),
        max_recursion_depth: Math.max(1, maxRecursionDepth),
        priority,
      });
      onCreated(resp.trigger, resp.webhook_path);
      setName("");
      setPromptTitle("");
      setPromptDescription("");
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create trigger rule");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-[var(--color-backdrop)] p-4 backdrop-blur-[2px]"
      role="dialog"
      aria-modal="true"
      aria-labelledby="create-trigger-title"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="max-h-[90vh] w-full max-w-2xl overflow-y-auto border border-[var(--color-border-strong)] bg-[var(--color-card)]">
        <div className="sticky top-0 z-10 flex items-center justify-between border-b border-[var(--color-border)] bg-[var(--color-card)] px-6 py-4">
          <div>
            <span className="section-eyebrow">AUTONOMY // NEW RULE</span>
            <h2
              id="create-trigger-title"
              className="mt-0.5 text-base font-semibold tracking-[-0.02em] text-[var(--color-foreground)]"
            >
              Configure Trigger &amp; Guardrails
            </h2>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close modal"
            className="cursor-pointer rounded-[2px] border border-[var(--color-border)] p-1.5 text-[var(--color-muted-foreground)] hover:border-[var(--color-ink)] hover:text-[var(--color-foreground)]"
          >
            <X aria-hidden={true} className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="space-y-5 p-6">
          {error && (
            <div className="border border-[var(--color-border)] border-l-2 border-l-[var(--color-danger)] bg-[var(--color-card-elevated)] px-3.5 py-2.5 font-mono text-xs text-[var(--color-danger-text)]">
              {error}
            </div>
          )}

          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <label
                htmlFor="trigger-repo-select"
                className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
              >
                Target Repository
              </label>
              <select
                id="trigger-repo-select"
                value={selectedRepoId}
                onChange={(e) => setRepoId(e.target.value)}
                className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-xs text-[var(--color-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
              >
                {repos.length === 0 ? (
                  <option value="">No onboarded repositories</option>
                ) : (
                  repos.map((r) => (
                    <option key={r.id} value={r.id}>
                      {r.full_name}
                    </option>
                  ))
                )}
              </select>
            </div>

            <div>
              <label
                htmlFor="trigger-name-input"
                className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
              >
                Rule Name
              </label>
              <input
                id="trigger-name-input"
                required
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="Auto-fix production bugs"
                className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 text-sm text-[var(--color-foreground)] placeholder:text-[var(--color-muted-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
              />
            </div>
          </div>

          {/* Source Picker */}
          <div>
            <span className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]">
              Trigger Source
            </span>
            <div className="grid grid-cols-2 gap-px border border-[var(--color-border)] bg-[var(--color-border)] sm:grid-cols-3">
              {(["github", "linear", "jira", "sentry", "custom", "schedule"] as TriggerSource[]).map((src) => {
                const meta = SOURCE_META[src];
                const Icon = meta.icon;
                const active = source === src;
                return (
                  <button
                    key={src}
                    type="button"
                    onClick={() => setSource(src)}
                    className={`cursor-pointer p-3 text-left transition-colors ${
                      active
                        ? "bg-[var(--color-ink)] text-[var(--color-on-ink)]"
                        : "bg-[var(--color-card)] text-[var(--color-foreground)] hover:bg-[var(--color-card-elevated)]"
                    }`}
                  >
                    <Icon
                      aria-hidden={true}
                      className={`h-4 w-4 ${active ? "text-[var(--color-on-ink)]" : "text-[var(--color-muted-foreground)]"}`}
                    />
                    <div className="mt-2 font-mono text-[11px] font-semibold uppercase">
                      {meta.label}
                    </div>
                    <div
                      className={`mt-0.5 line-clamp-2 text-[10px] ${
                        active ? "text-[var(--color-on-ink)]/75" : "text-[var(--color-muted-foreground)]"
                      }`}
                    >
                      {meta.description}
                    </div>
                  </button>
                );
              })}
            </div>
          </div>

          {/* Autonomy Mode */}
          <div>
            <span className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]">
              Autonomy Policy
            </span>
            <div className="grid grid-cols-1 gap-px border border-[var(--color-border)] bg-[var(--color-border)] sm:grid-cols-2">
              <button
                type="button"
                onClick={() => setAutonomyMode("require_plan_approval")}
                className={`relative cursor-pointer p-3.5 text-left transition-colors ${
                  autonomyMode === "require_plan_approval"
                    ? "bg-[var(--color-card)]"
                    : "bg-[var(--color-card-elevated)] opacity-75 hover:opacity-100"
                }`}
              >
                {autonomyMode === "require_plan_approval" && (
                  <span className="absolute inset-x-0 top-0 h-[2px] bg-[var(--color-ink)]" />
                )}
                <div className="flex items-center gap-2 font-mono text-xs font-semibold text-[var(--color-foreground)]">
                  <ShieldCheck aria-hidden={true} className="h-4 w-4 text-[var(--color-foreground)]" />
                  PLAN APPROVAL GATE
                </div>
                <p className="mt-1 text-[11px] text-[var(--color-muted-foreground)]">
                  Generates plan &amp; alerts Slack/Discord. Approve in dashboard or via{" "}
                  <code className="font-mono text-[var(--color-foreground)]">/factory approve</code>.
                </p>
              </button>

              <button
                type="button"
                onClick={() => setAutonomyMode("auto_draft_pr")}
                className={`relative cursor-pointer p-3.5 text-left transition-colors ${
                  autonomyMode === "auto_draft_pr"
                    ? "bg-[var(--color-card)]"
                    : "bg-[var(--color-card-elevated)] opacity-75 hover:opacity-100"
                }`}
              >
                {autonomyMode === "auto_draft_pr" && (
                  <span className="absolute inset-x-0 top-0 h-[2px] bg-[var(--color-ink)]" />
                )}
                <div className="flex items-center gap-2 font-mono text-xs font-semibold text-[var(--color-foreground)]">
                  <Zap aria-hidden={true} className="h-4 w-4 text-[var(--color-foreground)]" />
                  HANDS-FREE AUTO DRAFT PR
                </div>
                <p className="mt-1 text-[11px] text-[var(--color-muted-foreground)]">
                  Executes end-to-end, passes offline verification &amp; review, and opens a Draft PR (never auto-merges).
                </p>
              </button>
            </div>
          </div>

          {/* Source-specific filters */}
          {(source === "linear" || source === "jira") && (
            <div className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] p-4">
              <label
                htmlFor="issue-tracker-labels"
                className="mb-1 block font-mono text-[10px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]"
              >
                Required Issue Labels (CSV, optional)
              </label>
              <input
                id="issue-tracker-labels"
                value={labels}
                onChange={(e) => setLabels(e.target.value)}
                placeholder="conductor, auto-fix"
                className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-2.5 py-1.5 font-mono text-xs text-[var(--color-foreground)]"
              />
              <p className="mt-1.5 text-[11px] text-[var(--color-muted-foreground)]">
                Leave empty to trigger on all created/updated issues, or restrict to labeled issues.
                Sign webhook deliveries with the generated HMAC-SHA256 secret (
                <code className="font-mono">{source === "linear" ? "Linear-Signature" : "X-Jira-Signature"}</code>).
              </p>
            </div>
          )}

          {source === "github" && (
            <div className="grid grid-cols-1 gap-3 border border-[var(--color-border)] bg-[var(--color-card-elevated)] p-4 sm:grid-cols-3">
              <div>
                <label
                  htmlFor="gh-labels"
                  className="mb-1 block font-mono text-[10px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]"
                >
                  Trigger Labels (CSV)
                </label>
                <input
                  id="gh-labels"
                  value={labels}
                  onChange={(e) => setLabels(e.target.value)}
                  placeholder="factory:auto, bug"
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-2.5 py-1.5 font-mono text-xs text-[var(--color-foreground)]"
                />
              </div>
              <div>
                <label
                  htmlFor="gh-cmd"
                  className="mb-1 block font-mono text-[10px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]"
                >
                  Comment Prefix
                </label>
                <input
                  id="gh-cmd"
                  value={commandPrefix}
                  onChange={(e) => setCommandPrefix(e.target.value)}
                  placeholder="/factory"
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-2.5 py-1.5 font-mono text-xs text-[var(--color-foreground)]"
                />
              </div>
              <div>
                <label
                  htmlFor="gh-branches"
                  className="mb-1 block font-mono text-[10px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]"
                >
                  CI Branches (CSV)
                </label>
                <input
                  id="gh-branches"
                  value={branches}
                  onChange={(e) => setBranches(e.target.value)}
                  placeholder="main"
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-2.5 py-1.5 font-mono text-xs text-[var(--color-foreground)]"
                />
              </div>
            </div>
          )}

          {source === "sentry" && (
            <div className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] p-4 font-mono text-xs text-[var(--color-muted-foreground)]">
              Copy the generated Webhook URL and HMAC Secret into Sentry Internal Integration (
              <code className="text-[var(--color-foreground)]">Sentry-Hook-Signature</code>).
              Duplicate Sentry issue fingerprints are suppressed during the cooldown window.
            </div>
          )}

          {source === "custom" && (
            <div className="grid grid-cols-1 gap-3 border border-[var(--color-border)] bg-[var(--color-card-elevated)] p-4 sm:grid-cols-2">
              <div>
                <label
                  htmlFor="custom-title-path"
                  className="mb-1 block font-mono text-[10px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]"
                >
                  Title JSON Dot-Path
                </label>
                <input
                  id="custom-title-path"
                  value={titlePath}
                  onChange={(e) => setTitlePath(e.target.value)}
                  placeholder="alert.title"
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-2.5 py-1.5 font-mono text-xs text-[var(--color-foreground)]"
                />
              </div>
              <div>
                <label
                  htmlFor="custom-desc-path"
                  className="mb-1 block font-mono text-[10px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]"
                >
                  Description Dot-Path
                </label>
                <input
                  id="custom-desc-path"
                  value={descriptionPath}
                  onChange={(e) => setDescriptionPath(e.target.value)}
                  placeholder="alert.description"
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-2.5 py-1.5 font-mono text-xs text-[var(--color-foreground)]"
                />
              </div>
              <div>
                <label
                  htmlFor="custom-dedupe-path"
                  className="mb-1 block font-mono text-[10px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]"
                >
                  Dedupe Key Dot-Path
                </label>
                <input
                  id="custom-dedupe-path"
                  value={dedupeKeyPath}
                  onChange={(e) => setDedupeKeyPath(e.target.value)}
                  placeholder="alert.id"
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-2.5 py-1.5 font-mono text-xs text-[var(--color-foreground)]"
                />
              </div>
              <div>
                <label
                  htmlFor="custom-depth-path"
                  className="mb-1 block font-mono text-[10px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]"
                >
                  Recursion Depth Dot-Path
                </label>
                <input
                  id="custom-depth-path"
                  value={recursionDepthPath}
                  onChange={(e) => setRecursionDepthPath(e.target.value)}
                  placeholder="metadata.recursion_depth"
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-2.5 py-1.5 font-mono text-xs text-[var(--color-foreground)]"
                />
              </div>
            </div>
          )}

          {source === "schedule" && (
            <div className="space-y-3 border border-[var(--color-border)] bg-[var(--color-card-elevated)] p-4">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                <div>
                  <label
                    htmlFor="sched-interval"
                    className="mb-1 block font-mono text-[10px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]"
                  >
                    Interval (Minutes)
                  </label>
                  <input
                    id="sched-interval"
                    type="number"
                    min={5}
                    value={intervalMinutes}
                    onChange={(e) => setIntervalMinutes(Number(e.target.value))}
                    className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-2.5 py-1.5 font-mono text-xs text-[var(--color-foreground)]"
                  />
                </div>
                <div className="sm:col-span-2">
                  <label
                    htmlFor="sched-title"
                    className="mb-1 block font-mono text-[10px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]"
                  >
                    Recurring Task Title
                  </label>
                  <input
                    id="sched-title"
                    required
                    value={promptTitle}
                    onChange={(e) => setPromptTitle(e.target.value)}
                    placeholder="Audit flaky tests and fix warnings"
                    className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-2.5 py-1.5 text-xs text-[var(--color-foreground)]"
                  />
                </div>
              </div>
              <div>
                <label
                  htmlFor="sched-desc"
                  className="mb-1 block font-mono text-[10px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]"
                >
                  Task Instructions
                </label>
                <textarea
                  id="sched-desc"
                  rows={2}
                  value={promptDescription}
                  onChange={(e) => setPromptDescription(e.target.value)}
                  placeholder="Inspect recent failures, keep diffs minimal, and open a Draft PR if a real issue is found."
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-2.5 py-1.5 text-xs text-[var(--color-foreground)]"
                />
              </div>
            </div>
          )}

          {/* Guardrails */}
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div>
              <label
                htmlFor="trigger-cooldown"
                className="mb-1 block font-mono text-[10px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]"
              >
                Cooldown (sec)
              </label>
              <input
                id="trigger-cooldown"
                type="number"
                min={0}
                value={cooldownSeconds}
                onChange={(e) => setCooldownSeconds(Number(e.target.value))}
                className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-xs text-[var(--color-foreground)]"
              />
            </div>
            <div>
              <label
                htmlFor="trigger-max-depth"
                className="mb-1 block font-mono text-[10px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]"
              >
                Max Recursion Depth
              </label>
              <input
                id="trigger-max-depth"
                type="number"
                min={1}
                max={5}
                value={maxRecursionDepth}
                onChange={(e) => setMaxRecursionDepth(Number(e.target.value))}
                className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-xs text-[var(--color-foreground)]"
              />
            </div>
            <div>
              <label
                htmlFor="trigger-priority"
                className="mb-1 block font-mono text-[10px] uppercase tracking-[0.08em] text-[var(--color-muted-foreground)]"
              >
                Queue Priority
              </label>
              <select
                id="trigger-priority"
                value={priority}
                onChange={(e) => setPriority(Number(e.target.value))}
                className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-xs text-[var(--color-foreground)]"
              >
                <option value={0}>Normal (0)</option>
                <option value={5}>High (5)</option>
                <option value={10}>Urgent (10)</option>
              </select>
            </div>
          </div>

          <div className="flex justify-end gap-2 border-t border-[var(--color-border)] pt-4">
            <button
              type="button"
              onClick={onClose}
              className="cursor-pointer rounded-[2px] border border-[var(--color-border-strong)] px-4 py-2 font-mono text-[11px] font-medium uppercase tracking-[0.06em] text-[var(--color-muted-foreground)] hover:border-[var(--color-ink)] hover:text-[var(--color-foreground)]"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting || repos.length === 0}
              className="cursor-pointer rounded-[2px] bg-[var(--color-ink)] px-4 py-2 font-mono text-[11px] font-medium uppercase tracking-[0.06em] text-[var(--color-on-ink)] transition-colors hover:bg-[var(--color-accent)] disabled:opacity-50"
            >
              {submitting ? "Creating..." : "Create Rule"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}

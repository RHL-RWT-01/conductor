"use client";

import { useEffect, useState } from "react";
import { Save, X } from "lucide-react";
import { factoryApi, formatDurationMS } from "@/lib/api";
import type { Repository, VerificationRun } from "@/lib/types";
import { StatusBadge } from "./StatusBadge";

interface RepoDetailModalProps {
  repo: Repository | null;
  onClose: () => void;
  onUpdated: (msg: string) => void;
}

export function RepoDetailModal({ repo, onClose, onUpdated }: RepoDetailModalProps) {
  const [baseline, setBaseline] = useState<VerificationRun | null>(null);
  const [maxConcurrent, setMaxConcurrent] = useState(1);
  const [maxRepairs, setMaxRepairs] = useState(2);
  const [agentProvider, setAgentProvider] = useState("");
  const [agentModel, setAgentModel] = useState("");
  const [plannerModel, setPlannerModel] = useState("");
  const [reviewerModel, setReviewerModel] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!repo) return;
    setMaxConcurrent(repo.max_concurrent_tasks || 1);
    setMaxRepairs(repo.default_max_repairs ?? 2);
    setAgentProvider(repo.default_agent_provider || "");
    setAgentModel(repo.default_agent_model || "");
    setPlannerModel(repo.default_planner_model || "");
    setReviewerModel(repo.default_reviewer_model || "");
    setError(null);
    setBaseline(null);

    factoryApi
      .getRepoBaseline(repo.id)
      .then((b) => setBaseline(b))
      .catch(() => setBaseline(null));
  }, [repo]);

  if (!repo) return null;

  const handleSavePolicy = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError(null);
    try {
      await factoryApi.updateRepoPolicy(repo.id, {
        max_concurrent_tasks: maxConcurrent,
        default_max_repairs: maxRepairs,
        default_agent_provider: agentProvider.trim(),
        default_agent_model: agentModel.trim(),
        default_planner_model: plannerModel.trim(),
        default_reviewer_model: reviewerModel.trim(),
      });
      onUpdated(`Updated policy & model routing for ${repo.full_name}.`);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to update policy");
    } finally {
      setSaving(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-[var(--color-backdrop)] p-4 backdrop-blur-[2px]"
      role="dialog"
      aria-modal="true"
      aria-labelledby="repo-modal-title"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="max-h-[90vh] w-full max-w-3xl overflow-y-auto rounded-2xl border border-[var(--color-border)] bg-[var(--color-card)] shadow-[var(--shadow-popover)]">
        <div className="flex items-start justify-between border-b border-[var(--color-border)] px-6 py-4">
          <div>
            <span className="section-eyebrow">REPOSITORY PROFILE &amp; POLICY</span>
            <div className="mt-1 flex flex-wrap items-center gap-2">
              <h2
                id="repo-modal-title"
                className="font-mono text-base font-semibold text-[var(--color-foreground)]"
              >
                {repo.full_name}
              </h2>
              <StatusBadge status={repo.onboarding_status} />
              <StatusBadge status={repo.baseline_status} />
            </div>
            <p className="mt-1 font-mono text-[11px] text-[var(--color-muted-foreground)]">
              {repo.id} · default branch: {repo.default_branch}
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close repository modal"
            className="cursor-pointer rounded-xl border border-[var(--color-border)] p-1.5 text-[var(--color-muted-foreground)] hover:bg-[var(--color-muted)] hover:text-[var(--color-foreground)]"
          >
            <X aria-hidden={true} className="h-4 w-4" />
          </button>
        </div>

        <div className="space-y-5 p-6">
          {repo.profile && (
            <div className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] p-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h3 className="section-eyebrow">DETECTED PROFILE ({repo.profile.schema_version})</h3>
                <span className="border border-[var(--color-terminal-border)] bg-[var(--color-terminal)] px-2 py-0.5 font-mono text-[11px] text-[var(--color-terminal-fg)]">
                  {repo.profile.suggested_sandbox_image}
                </span>
              </div>

              <div className="mt-3 flex flex-wrap gap-1.5 font-mono text-[11px]">
                {repo.profile.languages.map((lang) => (
                  <span
                    key={lang.name}
                    className="border border-[var(--color-border-strong)] bg-[var(--color-card)] px-2 py-0.5 text-[var(--color-foreground)]"
                  >
                    {lang.name} {lang.version || ""}
                  </span>
                ))}
                {repo.profile.frameworks.map((fw) => (
                  <span
                    key={fw}
                    className="border border-[var(--color-border)] bg-[var(--color-muted)] px-2 py-0.5 text-[var(--color-foreground)]"
                  >
                    {fw}
                  </span>
                ))}
              </div>

              <div className="mt-4 overflow-x-auto border-t border-[var(--color-border)] pt-3">
                <table className="w-full text-left text-xs">
                  <thead>
                    <tr className="border-b border-[var(--color-border)] font-mono text-[10px] uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]">
                      <th className="py-1.5 pr-3 font-medium">Check</th>
                      <th className="py-1.5 pr-3 font-medium">Configured</th>
                      <th className="py-1.5 font-medium">Command</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-[var(--color-border)]">
                    {repo.profile.checks.map((c) => (
                      <tr key={c.kind}>
                        <td className="py-2 pr-3 font-mono text-[var(--color-foreground)]">
                          {c.kind}
                        </td>
                        <td className="py-2 pr-3">
                          <StatusBadge status={c.configured ? "passed" : "not_configured"} />
                        </td>
                        <td className="py-2 font-mono text-[var(--color-muted-foreground)]">
                          {c.command || "—"}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}

          {baseline && (
            <div className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] p-4">
              <div className="flex items-center justify-between">
                <h3 className="section-eyebrow">LATEST BASELINE HEALTH</h3>
                <StatusBadge status={baseline.status} />
              </div>
              <div className="mt-3 divide-y divide-[var(--color-border)] text-xs">
                {baseline.report.checks.map((c, idx) => (
                  <div key={idx} className="flex items-center justify-between gap-2 py-2">
                    <span className="font-mono text-[var(--color-foreground)]">{c.kind}</span>
                    <div className="flex items-center gap-3">
                      <span className="font-mono tabular-nums text-[var(--color-muted-foreground)]">
                        {formatDurationMS(c.duration_ms)}
                      </span>
                      <StatusBadge status={c.status} />
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}

          <form
            onSubmit={handleSavePolicy}
            className="border border-[var(--color-border)] bg-[var(--color-card-elevated)] p-4"
          >
            <h3 className="section-eyebrow">PER-REPOSITORY GUARDRAIL POLICY</h3>
            {error && (
              <p className="mt-2 font-mono text-xs text-[var(--color-danger-text)]">{error}</p>
            )}
            <div className="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label
                  htmlFor="policy-concurrent"
                  className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
                >
                  Max Concurrent Tasks
                </label>
                <input
                  id="policy-concurrent"
                  type="number"
                  min={1}
                  max={16}
                  value={maxConcurrent}
                  onChange={(e) => setMaxConcurrent(Number(e.target.value))}
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-sm text-[var(--color-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
                />
              </div>
              <div>
                <label
                  htmlFor="policy-repairs"
                  className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
                >
                  Default Max Repair Attempts
                </label>
                <input
                  id="policy-repairs"
                  type="number"
                  min={0}
                  max={10}
                  value={maxRepairs}
                  onChange={(e) => setMaxRepairs(Number(e.target.value))}
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-sm text-[var(--color-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
                />
              </div>
              <div>
                <label
                  htmlFor="policy-agent-provider"
                  className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
                >
                  Default Agent Provider
                </label>
                <select
                  id="policy-agent-provider"
                  value={agentProvider}
                  onChange={(e) => setAgentProvider(e.target.value)}
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-xs text-[var(--color-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
                >
                  <option value="">Auto (Worker Default)</option>
                  <option value="claude-docker">Claude Code (Docker Sandbox)</option>
                  <option value="codex-docker">OpenAI Codex (Docker Sandbox)</option>
                  <option value="gemini-docker">Google Gemini (Docker Sandbox)</option>
                  <option value="claude-cli">Claude Code (Local CLI)</option>
                  <option value="codex-cli">OpenAI Codex (Local CLI)</option>
                  <option value="gemini-cli">Google Gemini (Local CLI)</option>
                  <option value="agy-cli">Antigravity (agy CLI)</option>
                  <option value="custom-cli">Custom Harness CLI</option>
                </select>
              </div>
              <div>
                <label
                  htmlFor="policy-agent-model"
                  className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
                >
                  Default Agent Model Override
                </label>
                <input
                  id="policy-agent-model"
                  value={agentModel}
                  onChange={(e) => setAgentModel(e.target.value)}
                  placeholder="e.g. claude-sonnet-4-20250514, gpt-5-codex"
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-xs text-[var(--color-foreground)] placeholder:text-[var(--color-muted-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
                />
              </div>
              <div>
                <label
                  htmlFor="policy-planner-model"
                  className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
                >
                  Planner Model Override
                </label>
                <input
                  id="policy-planner-model"
                  value={plannerModel}
                  onChange={(e) => setPlannerModel(e.target.value)}
                  placeholder="Optional (defaults to worker model)"
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-xs text-[var(--color-foreground)] placeholder:text-[var(--color-muted-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
                />
              </div>
              <div>
                <label
                  htmlFor="policy-reviewer-model"
                  className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
                >
                  Reviewer Model Override
                </label>
                <input
                  id="policy-reviewer-model"
                  value={reviewerModel}
                  onChange={(e) => setReviewerModel(e.target.value)}
                  placeholder="Optional (defaults to review model)"
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-xs text-[var(--color-foreground)] placeholder:text-[var(--color-muted-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
                />
              </div>
            </div>
            <div className="mt-4 flex justify-end">
              <button
                type="submit"
                disabled={saving}
                className="inline-flex cursor-pointer items-center gap-1.5 rounded-[2px] bg-[var(--color-ink)] px-4 py-2 font-mono text-[11px] font-medium uppercase tracking-[0.06em] text-[var(--color-on-ink)] transition-colors hover:bg-[var(--color-accent)] disabled:opacity-50"
              >
                <Save aria-hidden={true} className="h-3.5 w-3.5" />
                {saving ? "Saving..." : "Save Policy"}
              </button>
            </div>
          </form>
        </div>
      </div>
    </div>
  );
}

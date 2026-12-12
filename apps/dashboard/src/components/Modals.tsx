"use client";

import { useState } from "react";
import { ShieldCheck, X, Zap } from "lucide-react";
import { factoryApi } from "@/lib/api";
import type { AutonomyMode, Repository } from "@/lib/types";

interface OnboardRepoModalProps {
  open: boolean;
  onClose: () => void;
  onCreated: (msg: string) => void;
}

export function OnboardRepoModal({ open, onClose, onCreated }: OnboardRepoModalProps) {
  const [slug, setSlug] = useState("");
  const [skipBaseline, setSkipBaseline] = useState(false);
  const [sandboxImage, setSandboxImage] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  if (!open) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    if (!slug.trim()) {
      setError("Repository slug (owner/repo) is required.");
      return;
    }
    setSubmitting(true);
    try {
      const resp = await factoryApi.onboardRepo({
        repo: slug.trim(),
        skip_baseline: skipBaseline,
        override_config: sandboxImage.trim()
          ? { sandbox_image: sandboxImage.trim() }
          : undefined,
      });
      onCreated(`Onboarding queued for ${resp.repo} (run ${resp.workflow_run_id}).`);
      setSlug("");
      setSandboxImage("");
      setSkipBaseline(false);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to onboard repository");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-[var(--color-backdrop)] p-4 backdrop-blur-[2px]"
      role="dialog"
      aria-modal="true"
      aria-labelledby="onboard-modal-title"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="w-full max-w-lg overflow-hidden rounded-2xl border border-[var(--color-border)] bg-[var(--color-card)] shadow-[var(--shadow-popover)]">
        <div className="flex items-center justify-between border-b border-[var(--color-border)] px-6 py-4">
          <div>
            <span className="section-eyebrow">STAGE 01 // REPOSITORY ONBOARDING</span>
            <h2
              id="onboard-modal-title"
              className="mt-0.5 text-base font-semibold tracking-[-0.02em] text-[var(--color-foreground)]"
            >
              Onboard GitHub Repository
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

        <form onSubmit={handleSubmit} className="space-y-4 p-6">
          {error && (
            <div className="border border-[var(--color-border)] border-l-2 border-l-[var(--color-danger)] bg-[var(--color-card-elevated)] px-3 py-2 font-mono text-xs text-[var(--color-danger-text)]">
              {error}
            </div>
          )}

          <div>
            <label
              htmlFor="onboard-slug"
              className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
            >
              GitHub Repository Slug
            </label>
            <input
              id="onboard-slug"
              required
              value={slug}
              onChange={(e) => setSlug(e.target.value)}
              placeholder="owner/repository or https://github.com/owner/repo"
              className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-xs text-[var(--color-foreground)] placeholder:text-[var(--color-muted-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
            />
          </div>

          <div>
            <label
              htmlFor="onboard-image"
              className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
            >
              Custom Sandbox Image Override (Optional)
            </label>
            <input
              id="onboard-image"
              value={sandboxImage}
              onChange={(e) => setSandboxImage(e.target.value)}
              placeholder="Auto-detected (e.g. factory-sandbox-go:latest)"
              className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-xs text-[var(--color-foreground)] placeholder:text-[var(--color-muted-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
            />
          </div>

          <label className="flex cursor-pointer items-center gap-2.5 border border-[var(--color-border)] bg-[var(--color-card-elevated)] px-3 py-2.5 text-xs text-[var(--color-muted-foreground)]">
            <input
              type="checkbox"
              checked={skipBaseline}
              onChange={(e) => setSkipBaseline(e.target.checked)}
              className="h-3.5 w-3.5 accent-[var(--color-ink)]"
            />
            Skip Docker baseline verification (inspect structure and commands only)
          </label>

          <div className="flex justify-end gap-2 border-t border-[var(--color-border)] pt-4">
            <button
              type="button"
              onClick={onClose}
              className="cursor-pointer rounded-full border border-[var(--color-border-strong)] px-4 py-2 text-xs font-medium text-[var(--color-muted-foreground)] hover:bg-[var(--color-muted)] hover:text-[var(--color-foreground)]"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="cursor-pointer rounded-full bg-[var(--color-ink)] px-4 py-2 text-xs font-medium text-[var(--color-on-ink)] transition-colors hover:bg-[var(--color-ink-hover)] disabled:opacity-50"
            >
              {submitting ? "Enqueueing..." : "Start Onboarding"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}

interface CreateTaskModalProps {
  open: boolean;
  repos: Repository[];
  onClose: () => void;
  onCreated: (msg: string, taskId: string) => void;
}

export function CreateTaskModal({ open, repos, onClose, onCreated }: CreateTaskModalProps) {
  const [mode, setMode] = useState<"manual" | "issue">("manual");
  const [repoSlug, setRepoSlug] = useState("");
  const [issueNumber, setIssueNumber] = useState("");
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [priority, setPriority] = useState(0);
  const [autonomyMode, setAutonomyMode] = useState<AutonomyMode>("require_plan_approval");
  const [agentProvider, setAgentProvider] = useState("");
  const [agentModel, setAgentModel] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  if (!open) return null;

  const selectedRepo = repoSlug || (repos[0]?.full_name ?? "");

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    if (!selectedRepo) {
      setError("Onboard a repository first before creating a task.");
      return;
    }
    if (mode === "issue" && (!issueNumber || Number(issueNumber) <= 0)) {
      setError("Enter a valid positive GitHub issue number.");
      return;
    }
    if (mode === "manual" && !title.trim()) {
      setError("Task title is required.");
      return;
    }

    setSubmitting(true);
    try {
      const resp = await factoryApi.createTask({
        repo: selectedRepo,
        issue_number: mode === "issue" ? Number(issueNumber) : undefined,
        title: mode === "manual" ? title.trim() : undefined,
        description: description.trim() || undefined,
        priority,
        autonomy_mode: autonomyMode,
        agent_provider: agentProvider || undefined,
        agent_model: agentModel.trim() || undefined,
      });
      onCreated(
        autonomyMode === "auto_draft_pr"
          ? `Task ${resp.task.id} queued in hands-free Auto Draft PR mode.`
          : `Task ${resp.task.id} queued for analysis & planning.`,
        resp.task.id,
      );
      setTitle("");
      setDescription("");
      setIssueNumber("");
      setPriority(0);
      setAutonomyMode("require_plan_approval");
      setAgentProvider("");
      setAgentModel("");
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create task");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-[var(--color-backdrop)] p-4 backdrop-blur-[2px]"
      role="dialog"
      aria-modal="true"
      aria-labelledby="create-task-title"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="w-full max-w-lg overflow-hidden rounded-2xl border border-[var(--color-border)] bg-[var(--color-card)] shadow-[var(--shadow-popover)]">
        <div className="flex items-center justify-between border-b border-[var(--color-border)] px-6 py-4">
          <div>
            <span className="section-eyebrow">STAGE 02 // TASK INTAKE</span>
            <h2
              id="create-task-title"
              className="mt-0.5 text-base font-semibold tracking-[-0.02em] text-[var(--color-foreground)]"
            >
              Submit Engineering Task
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

        <form onSubmit={handleSubmit} className="space-y-4 p-6">
          {error && (
            <div className="border border-[var(--color-border)] border-l-2 border-l-[var(--color-danger)] bg-[var(--color-card-elevated)] px-3 py-2 font-mono text-xs text-[var(--color-danger-text)]">
              {error}
            </div>
          )}

          <div>
            <label
              htmlFor="task-repo-select"
              className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
            >
              Target Repository
            </label>
            <select
              id="task-repo-select"
              value={selectedRepo}
              onChange={(e) => setRepoSlug(e.target.value)}
              className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-xs text-[var(--color-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
            >
              {repos.length === 0 ? (
                <option value="">No onboarded repositories yet</option>
              ) : (
                repos.map((r) => (
                  <option key={r.id} value={r.full_name}>
                    {r.full_name}
                  </option>
                ))
              )}
            </select>
          </div>

          <div className="grid grid-cols-2 border border-[var(--color-border-strong)] bg-[var(--color-card-elevated)]">
            <button
              type="button"
              onClick={() => setMode("manual")}
              className={`cursor-pointer py-2 font-mono text-[10px] font-semibold uppercase tracking-[0.08em] transition-colors ${
                mode === "manual"
                  ? "bg-[var(--color-ink)] text-[var(--color-on-ink)]"
                  : "text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
              }`}
            >
              Manual Spec
            </button>
            <button
              type="button"
              onClick={() => setMode("issue")}
              className={`cursor-pointer border-l border-[var(--color-border-strong)] py-2 font-mono text-[10px] font-semibold uppercase tracking-[0.08em] transition-colors ${
                mode === "issue"
                  ? "bg-[var(--color-ink)] text-[var(--color-on-ink)]"
                  : "text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
              }`}
            >
              GitHub Issue #
            </button>
          </div>

          {mode === "issue" ? (
            <div>
              <label
                htmlFor="task-issue-num"
                className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
              >
                GitHub Issue Number
              </label>
              <input
                id="task-issue-num"
                type="number"
                min={1}
                required
                value={issueNumber}
                onChange={(e) => setIssueNumber(e.target.value)}
                placeholder="42"
                className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-sm text-[var(--color-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
              />
            </div>
          ) : (
            <>
              <div>
                <label
                  htmlFor="task-title-input"
                  className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
                >
                  Task Title
                </label>
                <input
                  id="task-title-input"
                  required
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  placeholder="Add bounded exponential backoff on GitHub 5xx responses"
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 text-sm text-[var(--color-foreground)] placeholder:text-[var(--color-muted-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
                />
              </div>
              <div>
                <label
                  htmlFor="task-desc-input"
                  className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
                >
                  Requirements &amp; Constraints
                </label>
                <textarea
                  id="task-desc-input"
                  rows={4}
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  placeholder="Describe acceptance criteria, relevant files, and out-of-scope boundaries..."
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 text-sm text-[var(--color-foreground)] placeholder:text-[var(--color-muted-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
                />
              </div>
            </>
          )}

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label
                htmlFor="task-priority-select"
                className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
              >
                Queue Priority
              </label>
              <select
                id="task-priority-select"
                value={priority}
                onChange={(e) => setPriority(Number(e.target.value))}
                className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-xs text-[var(--color-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
              >
                <option value={0}>Normal (0)</option>
                <option value={5}>High (5)</option>
                <option value={10}>Urgent (10)</option>
              </select>
            </div>

            <div>
              <span className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]">
                Autonomy Mode
              </span>
              <div className="grid grid-cols-2 border border-[var(--color-border-strong)] bg-[var(--color-card-elevated)]">
                <button
                  type="button"
                  onClick={() => setAutonomyMode("require_plan_approval")}
                  className={`inline-flex cursor-pointer items-center justify-center gap-1 py-2 font-mono text-[10px] font-semibold uppercase tracking-[0.06em] transition-colors ${
                    autonomyMode === "require_plan_approval"
                      ? "bg-[var(--color-ink)] text-[var(--color-on-ink)]"
                      : "text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
                  }`}
                >
                  <ShieldCheck aria-hidden={true} className="h-3 w-3" />
                  Plan Gate
                </button>
                <button
                  type="button"
                  onClick={() => setAutonomyMode("auto_draft_pr")}
                  className={`inline-flex cursor-pointer items-center justify-center gap-1 border-l border-[var(--color-border-strong)] py-2 font-mono text-[10px] font-semibold uppercase tracking-[0.06em] transition-colors ${
                    autonomyMode === "auto_draft_pr"
                      ? "bg-[var(--color-ink)] text-[var(--color-on-ink)]"
                      : "text-[var(--color-muted-foreground)] hover:text-[var(--color-foreground)]"
                  }`}
                >
                  <Zap aria-hidden={true} className="h-3 w-3" />
                  Auto PR
                </button>
              </div>
            </div>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label
                htmlFor="task-agent-provider"
                className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
              >
                Agent Provider (Optional)
              </label>
              <select
                id="task-agent-provider"
                value={agentProvider}
                onChange={(e) => setAgentProvider(e.target.value)}
                className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-xs text-[var(--color-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
              >
                <option value="">Repo / Worker Default</option>
                <option value="claude-docker">Claude Code (Docker)</option>
                <option value="codex-docker">OpenAI Codex (Docker)</option>
                <option value="gemini-docker">Google Gemini (Docker)</option>
                <option value="claude-cli">Claude Code (CLI)</option>
                <option value="codex-cli">OpenAI Codex (CLI)</option>
                <option value="gemini-cli">Google Gemini (CLI)</option>
                <option value="agy-cli">Antigravity (agy CLI)</option>
                <option value="custom-cli">Custom Harness CLI</option>
              </select>
            </div>
            <div>
              <label
                htmlFor="task-agent-model"
                className="mb-1.5 block font-mono text-[10px] font-semibold uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
              >
                Model Override (Optional)
              </label>
              <input
                id="task-agent-model"
                value={agentModel}
                onChange={(e) => setAgentModel(e.target.value)}
                placeholder="e.g. claude-sonnet-4-20250514"
                className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-xs text-[var(--color-foreground)] placeholder:text-[var(--color-muted-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
              />
            </div>
          </div>

          <div className="flex justify-end gap-2 border-t border-[var(--color-border)] pt-4">
            <button
              type="button"
              onClick={onClose}
              className="cursor-pointer rounded-full border border-[var(--color-border-strong)] px-4 py-2 text-xs font-medium text-[var(--color-muted-foreground)] hover:bg-[var(--color-muted)] hover:text-[var(--color-foreground)]"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting || repos.length === 0}
              className="cursor-pointer rounded-full bg-[var(--color-ink)] px-4 py-2 text-xs font-medium text-[var(--color-on-ink)] transition-colors hover:bg-[var(--color-ink-hover)] disabled:opacity-50"
            >
              {submitting ? "Submitting..." : "Create & Analyze"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}

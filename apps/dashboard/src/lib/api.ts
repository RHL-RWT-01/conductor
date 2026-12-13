import type {
  AutonomyMode,
  BudgetStatus,
  FactoryMetrics,
  Repository,
  Task,
  TaskDetailResponse,
  TaskDiff,
  TaskLogEvent,
  TaskRunsResponse,
  TriggerEvent,
  TriggerFilter,
  TriggerRule,
  TriggerSource,
  VerificationRun,
  WorkflowDetailResponse,
  WorkflowRun,
} from "./types";

const API_BASE =
  (process.env.NEXT_PUBLIC_FACTORY_API_URL || "/api/factory").replace(/\/$/, "");

const DEFAULT_TIMEOUT_MS = 12_000;

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

interface RequestOptions extends RequestInit {
  timeoutMs?: number;
  retries?: number;
}

async function fetchWithTimeout(
  url: string,
  init: RequestInit,
  timeoutMs: number,
): Promise<Response> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  try {
    return await fetch(url, {
      ...init,
      signal: controller.signal,
      cache: "no-store",
    });
  } catch (err) {
    if (err instanceof DOMException && err.name === "AbortError") {
      throw new ApiError(504, `Request timed out after ${Math.round(timeoutMs / 1000)}s`);
    }
    throw err;
  } finally {
    clearTimeout(timer);
  }
}

async function request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const method = (opts.method || "GET").toUpperCase();
  const timeoutMs = opts.timeoutMs ?? DEFAULT_TIMEOUT_MS;
  const maxRetries = opts.retries ?? (method === "GET" ? 1 : 0);

  let lastErr: unknown;
  for (let attempt = 0; attempt <= maxRetries; attempt++) {
    try {
      const res = await fetchWithTimeout(
        `${API_BASE}${path}`,
        {
          ...opts,
          headers: {
            "Content-Type": "application/json",
            ...(opts.headers || {}),
          },
        },
        timeoutMs,
      );

      const text = await res.text();
      let parsed: unknown = {};
      if (text) {
        try {
          parsed = JSON.parse(text);
        } catch {
          parsed = { error: text };
        }
      }

      if (!res.ok) {
        const errMsg =
          typeof parsed === "object" && parsed !== null && "error" in parsed
            ? String((parsed as { error: unknown }).error)
            : `Request failed with HTTP ${res.status}`;
        const apiErr = new ApiError(res.status, errMsg);
        if (res.status >= 500 && attempt < maxRetries) {
          lastErr = apiErr;
          await new Promise((r) => setTimeout(r, 250 * (attempt + 1)));
          continue;
        }
        throw apiErr;
      }

      return parsed as T;
    } catch (err) {
      lastErr = err;
      if (attempt < maxRetries && !(err instanceof ApiError && err.status < 500)) {
        await new Promise((r) => setTimeout(r, 250 * (attempt + 1)));
        continue;
      }
      throw err;
    }
  }

  throw lastErr;
}

export const factoryApi = {
  health: () => request<{ status: string }>("/healthz", { timeoutMs: 4000, retries: 0 }),
  getMetrics: () => request<FactoryMetrics>("/api/v1/metrics"),

  listRepos: async () => {
    const data = await request<{ repositories: Repository[] }>("/api/v1/repos");
    return data.repositories || [];
  },

  getRepo: (id: string) => request<Repository>(`/api/v1/repos/${encodeURIComponent(id)}`),

  getRepoBaseline: (id: string) =>
    request<VerificationRun>(`/api/v1/repos/${encodeURIComponent(id)}/baseline`, { retries: 0 }),

  onboardRepo: (payload: {
    repo: string;
    skip_baseline?: boolean;
    override_config?: { sandbox_image?: string };
  }) =>
    request<{ workflow_run_id: string; repo: string; status: string }>(
      "/api/v1/repos/onboard",
      {
        method: "POST",
        body: JSON.stringify(payload),
      },
    ),

  updateRepoPolicy: (
    id: string,
    policy: {
      max_concurrent_tasks: number;
      default_max_repairs: number;
      default_agent_provider?: string;
      default_agent_model?: string;
      default_planner_model?: string;
      default_reviewer_model?: string;
    },
  ) =>
    request<Repository>(`/api/v1/repos/${encodeURIComponent(id)}/policy`, {
      method: "PATCH",
      body: JSON.stringify(policy),
    }),

  listTasks: async (filters?: { repository_id?: string; status?: string }) => {
    const params = new URLSearchParams();
    if (filters?.repository_id) params.set("repository_id", filters.repository_id);
    if (filters?.status) params.set("status", filters.status);
    const qs = params.toString();
    const data = await request<{ tasks: Task[] }>(
      `/api/v1/tasks${qs ? `?${qs}` : ""}`,
    );
    return data.tasks || [];
  },

  createTask: (payload: {
    repo?: string;
    repository_id?: string;
    issue_number?: number;
    title?: string;
    description?: string;
    priority?: number;
    autonomy_mode?: AutonomyMode;
    agent_provider?: string;
    agent_model?: string;
  }) =>
    request<{ task: Task; workflow_run_id: string }>("/api/v1/tasks", {
      method: "POST",
      body: JSON.stringify(payload),
    }),

  getTaskDetail: (id: string) =>
    request<TaskDetailResponse>(`/api/v1/tasks/${encodeURIComponent(id)}`),

  getTaskRuns: (id: string) =>
    request<TaskRunsResponse>(`/api/v1/tasks/${encodeURIComponent(id)}/runs`),

  getTaskDiff: (id: string) =>
    request<TaskDiff>(`/api/v1/tasks/${encodeURIComponent(id)}/diff`, { retries: 0 }),

  getTaskLogs: async (id: string, afterId = 0) => {
    const qs = afterId > 0 ? `?after_id=${afterId}` : "";
    const data = await request<{ logs: TaskLogEvent[] }>(
      `/api/v1/tasks/${encodeURIComponent(id)}/logs${qs}`,
    );
    return data.logs || [];
  },

  taskLogsStreamURL: (id: string) =>
    `${API_BASE}/api/v1/tasks/${encodeURIComponent(id)}/logs/stream`,

  decidePlan: (
    id: string,
    approved: boolean,
    payload: { reviewer?: string; comment?: string },
  ) =>
    request<{ task_id: string; workflow_run_id: string; decision: string }>(
      `/api/v1/tasks/${encodeURIComponent(id)}/${approved ? "approve" : "reject"}`,
      {
        method: "POST",
        body: JSON.stringify(payload),
      },
    ),

  revisePlan: (id: string, payload: { reviewer?: string; comment: string }) =>
    request<{ task_id: string; workflow_run_id: string; decision: string }>(
      `/api/v1/tasks/${encodeURIComponent(id)}/revise`,
      {
        method: "POST",
        body: JSON.stringify(payload),
      },
    ),

  listWorkflows: async () => {
    const data = await request<{ workflows: WorkflowRun[] }>("/api/v1/workflows");
    return data.workflows || [];
  },

  getWorkflowDetail: (id: string) =>
    request<WorkflowDetailResponse>(`/api/v1/workflows/${encodeURIComponent(id)}`),

  cancelWorkflow: (id: string) =>
    request<{ workflow_run_id: string; status: string }>(
      `/api/v1/workflows/${encodeURIComponent(id)}/cancel`,
      { method: "POST" },
    ),

  getBudget: () => request<BudgetStatus>("/api/v1/budget"),

  listTriggers: async (repositoryId?: string) => {
    const qs = repositoryId ? `?repository_id=${encodeURIComponent(repositoryId)}` : "";
    const data = await request<{ triggers: TriggerRule[] }>(`/api/v1/triggers${qs}`);
    return data.triggers || [];
  },

  createTrigger: (payload: {
    repository_id?: string;
    repo?: string;
    name: string;
    source: TriggerSource;
    enabled?: boolean;
    autonomy_mode?: AutonomyMode;
    filter?: TriggerFilter;
    cooldown_seconds?: number;
    max_recursion_depth?: number;
    priority?: number;
  }) =>
    request<{ trigger: TriggerRule; webhook_path: string }>("/api/v1/triggers", {
      method: "POST",
      body: JSON.stringify(payload),
    }),

  updateTrigger: (
    id: string,
    patch: {
      name?: string;
      enabled?: boolean;
      autonomy_mode?: AutonomyMode;
      filter?: TriggerFilter;
      cooldown_seconds?: number;
      max_recursion_depth?: number;
      priority?: number;
    },
  ) =>
    request<TriggerRule>(`/api/v1/triggers/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(patch),
    }),

  deleteTrigger: (id: string) =>
    request<{ deleted: string }>(`/api/v1/triggers/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),

  listTriggerEvents: async () => {
    const data = await request<{ events: TriggerEvent[] }>("/api/v1/triggers/events");
    return data.events || [];
  },
};

export function formatPercent(value?: number): string {
  return `${((value || 0) * 100).toFixed(1)}%`;
}

export function formatUSD(value?: number): string {
  return `$${(value || 0).toFixed(4)}`;
}

export function formatDurationSeconds(sec?: number): string {
  if (!sec || sec <= 0) return "—";
  if (sec < 60) return `${Math.round(sec)}s`;
  const mins = Math.floor(sec / 60);
  const rem = Math.round(sec % 60);
  return `${mins}m ${rem}s`;
}

export function formatDurationMS(ms?: number): string {
  if (!ms || ms <= 0) return "—";
  if (ms < 1000) return `${ms}ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)}s`;
  const m = Math.floor(ms / 60_000);
  const s = Math.round((ms % 60_000) / 1000);
  return `${m}m ${s}s`;
}

export function formatRelativeTime(iso?: string): string {
  if (!iso) return "—";
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return "—";
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 60) return `${diffSec}s ago`;
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m ago`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h ago`;
  return `${Math.floor(diffSec / 86400)}d ago`;
}

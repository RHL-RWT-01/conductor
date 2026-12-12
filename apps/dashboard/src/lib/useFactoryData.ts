"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { factoryApi } from "./api";
import {
  DEMO_BUDGET,
  DEMO_METRICS,
  DEMO_REPOS,
  DEMO_TASKS,
  DEMO_TRIGGER_EVENTS,
  DEMO_TRIGGERS,
  DEMO_WORKFLOWS,
} from "./demoData";
import type {
  BudgetStatus,
  FactoryMetrics,
  Repository,
  Task,
  TriggerEvent,
  TriggerRule,
  WorkflowRun,
} from "./types";

const CACHE_KEY = "engineering-factory:snapshot:v2";

interface Snapshot {
  metrics: FactoryMetrics | null;
  budget: BudgetStatus | null;
  repos: Repository[];
  tasks: Task[];
  workflows: WorkflowRun[];
  triggers: TriggerRule[];
  triggerEvents: TriggerEvent[];
  savedAt: number;
}

export interface UseFactoryDataResult {
  metrics: FactoryMetrics | null;
  budget: BudgetStatus | null;
  repos: Repository[];
  tasks: Task[];
  workflows: WorkflowRun[];
  triggers: TriggerRule[];
  triggerEvents: TriggerEvent[];
  loading: boolean;
  refreshing: boolean;
  apiOnline: boolean | null;
  latencyMs: number | null;
  lastSyncedAt: string;
  demoMode: boolean;
  setDemoMode: (v: boolean) => void;
  refresh: (silent?: boolean) => Promise<void>;
  optimisticUpdateTaskStatus: (taskId: string, status: Task["status"]) => void;
  optimisticCancelWorkflow: (workflowId: string) => void;
  optimisticUpdateRepoPolicy: (repoId: string, maxConcurrent: number, maxRepairs: number) => void;
  optimisticToggleTrigger: (triggerId: string, enabled: boolean) => void;
  optimisticDeleteTrigger: (triggerId: string) => void;
  optimisticAddTrigger: (rule: TriggerRule) => void;
}

export function useFactoryData(
  autoRefresh: boolean,
  onError?: (message: string) => void,
  onReconnect?: () => void,
): UseFactoryDataResult {
  const [metrics, setMetrics] = useState<FactoryMetrics | null>(null);
  const [budget, setBudget] = useState<BudgetStatus | null>(null);
  const [repos, setRepos] = useState<Repository[]>([]);
  const [tasks, setTasks] = useState<Task[]>([]);
  const [workflows, setWorkflows] = useState<WorkflowRun[]>([]);
  const [triggers, setTriggers] = useState<TriggerRule[]>([]);
  const [triggerEvents, setTriggerEvents] = useState<TriggerEvent[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [apiOnline, setApiOnline] = useState<boolean | null>(null);
  const [latencyMs, setLatencyMs] = useState<number | null>(null);
  const [lastSyncedAt, setLastSyncedAt] = useState("");
  const [demoMode, setDemoModeState] = useState(false);

  const inFlightRef = useRef(false);
  const failCountRef = useRef(0);
  const wasOfflineRef = useRef(false);

  // Instantaneous 0ms SWR hydration from localStorage on mount.
  useEffect(() => {
    try {
      const raw = window.localStorage.getItem(CACHE_KEY);
      if (!raw) return;
      const snap = JSON.parse(raw) as Snapshot;
      if (snap && Array.isArray(snap.repos) && Array.isArray(snap.tasks)) {
        setMetrics(snap.metrics);
        setBudget(snap.budget ?? null);
        setRepos(snap.repos);
        setTasks(snap.tasks);
        setWorkflows(snap.workflows || []);
        setTriggers(snap.triggers || []);
        setTriggerEvents(snap.triggerEvents || []);
        setLoading(false);
      }
    } catch {
      // Ignore corrupt cache.
    }
  }, []);

  const setDemoMode = useCallback((enabled: boolean) => {
    setDemoModeState(enabled);
    if (enabled) {
      setMetrics(DEMO_METRICS);
      setBudget(DEMO_BUDGET);
      setRepos(DEMO_REPOS);
      setTasks(DEMO_TASKS);
      setWorkflows(DEMO_WORKFLOWS);
      setTriggers(DEMO_TRIGGERS);
      setTriggerEvents(DEMO_TRIGGER_EVENTS);
      setLoading(false);
      setLatencyMs(1);
      setLastSyncedAt("Demo snapshot");
    }
  }, []);

  const refresh = useCallback(
    async (silent = false) => {
      if (demoMode) {
        setMetrics(DEMO_METRICS);
        setBudget(DEMO_BUDGET);
        setRepos(DEMO_REPOS);
        setTasks(DEMO_TASKS);
        setWorkflows(DEMO_WORKFLOWS);
        setTriggers(DEMO_TRIGGERS);
        setTriggerEvents(DEMO_TRIGGER_EVENTS);
        setLoading(false);
        return;
      }
      if (inFlightRef.current) return;
      inFlightRef.current = true;
      if (!silent) setRefreshing(true);

      const started = performance.now();
      try {
        const [m, r, t, w, b, tr, te] = await Promise.all([
          factoryApi.getMetrics(),
          factoryApi.listRepos(),
          factoryApi.listTasks(),
          factoryApi.listWorkflows(),
          factoryApi.getBudget().catch(() => null),
          factoryApi.listTriggers().catch(() => []),
          factoryApi.listTriggerEvents().catch(() => []),
        ]);
        const elapsed = Math.max(1, Math.round(performance.now() - started));

        setMetrics(m);
        setBudget(b);
        setRepos(r);
        setTasks(t);
        setWorkflows(w);
        setTriggers(tr);
        setTriggerEvents(te);
        setLatencyMs(elapsed);
        setApiOnline(true);
        setLastSyncedAt(new Date().toLocaleTimeString());
        failCountRef.current = 0;

        if (wasOfflineRef.current) {
          wasOfflineRef.current = false;
          onReconnect?.();
        }

        try {
          const snap: Snapshot = {
            metrics: m,
            budget: b,
            repos: r,
            tasks: t,
            workflows: w,
            triggers: tr,
            triggerEvents: te,
            savedAt: Date.now(),
          };
          window.localStorage.setItem(CACHE_KEY, JSON.stringify(snap));
        } catch {
          // Quota exceeded or disabled storage.
        }
      } catch (e) {
        failCountRef.current += 1;
        wasOfflineRef.current = true;
        setApiOnline(false);
        if (!silent && onError) {
          onError(e instanceof Error ? e.message : "Could not reach Conductor API");
        }
      } finally {
        inFlightRef.current = false;
        setLoading(false);
        setRefreshing(false);
      }
    },
    [demoMode, onError, onReconnect],
  );

  useEffect(() => {
    if (!demoMode) {
      void refresh(false);
    }
  }, [demoMode, refresh]);

  // Visibility-aware polling with exponential backoff when API is unreachable.
  useEffect(() => {
    if (!autoRefresh || demoMode) return;

    let timer: ReturnType<typeof setTimeout> | null = null;
    let cancelled = false;

    const schedule = () => {
      if (cancelled) return;
      const baseMs = 5000;
      const backoffFactor = Math.min(4, Math.pow(2, failCountRef.current));
      const delay = baseMs * backoffFactor;
      timer = setTimeout(async () => {
        if (!document.hidden) {
          await refresh(true);
        }
        schedule();
      }, delay);
    };

    schedule();

    const onFocusOrVisible = () => {
      if (!document.hidden) {
        void refresh(true);
      }
    };
    window.addEventListener("visibilitychange", onFocusOrVisible);
    window.addEventListener("online", onFocusOrVisible);

    return () => {
      cancelled = true;
      if (timer) clearTimeout(timer);
      window.removeEventListener("visibilitychange", onFocusOrVisible);
      window.removeEventListener("online", onFocusOrVisible);
    };
  }, [autoRefresh, demoMode, refresh]);

  const optimisticUpdateTaskStatus = useCallback((taskId: string, status: Task["status"]) => {
    setTasks((prev) =>
      prev.map((t) =>
        t.id === taskId ? { ...t, status, updated_at: new Date().toISOString() } : t,
      ),
    );
  }, []);

  const optimisticCancelWorkflow = useCallback((workflowId: string) => {
    setWorkflows((prev) =>
      prev.map((w) =>
        w.id === workflowId
          ? { ...w, status: "cancelled", cancel_requested: true, updated_at: new Date().toISOString() }
          : w,
      ),
    );
  }, []);

  const optimisticUpdateRepoPolicy = useCallback(
    (repoId: string, maxConcurrent: number, maxRepairs: number) => {
      setRepos((prev) =>
        prev.map((r) =>
          r.id === repoId
            ? {
                ...r,
                max_concurrent_tasks: maxConcurrent,
                default_max_repairs: maxRepairs,
              }
            : r,
        ),
      );
    },
    [],
  );

  const optimisticToggleTrigger = useCallback((triggerId: string, enabled: boolean) => {
    setTriggers((prev) =>
      prev.map((tr) =>
        tr.id === triggerId ? { ...tr, enabled, updated_at: new Date().toISOString() } : tr,
      ),
    );
  }, []);

  const optimisticDeleteTrigger = useCallback((triggerId: string) => {
    setTriggers((prev) => prev.filter((tr) => tr.id !== triggerId));
  }, []);

  const optimisticAddTrigger = useCallback((rule: TriggerRule) => {
    setTriggers((prev) => [rule, ...prev]);
  }, []);

  return {
    metrics,
    budget,
    repos,
    tasks,
    workflows,
    triggers,
    triggerEvents,
    loading,
    refreshing,
    apiOnline,
    latencyMs,
    lastSyncedAt,
    demoMode,
    setDemoMode,
    refresh,
    optimisticUpdateTaskStatus,
    optimisticCancelWorkflow,
    optimisticUpdateRepoPolicy,
    optimisticToggleTrigger,
    optimisticDeleteTrigger,
    optimisticAddTrigger,
  };
}

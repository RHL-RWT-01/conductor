export type CheckStatus = "passed" | "failed" | "not_configured" | "error";
export type VerificationStatus = "passed" | "failed" | "error";

export type OnboardingStatus = "pending" | "running" | "completed" | "failed";
export type BaselineStatus = "not_run" | "passed" | "failed" | "error";
export type PlanStatus = "pending_approval" | "approved" | "rejected";
export type AutonomyMode = "require_plan_approval" | "auto_draft_pr";
export type TriggerSource = "github" | "sentry" | "linear" | "jira" | "custom" | "schedule";
export type TriggerEventStatus =
  | "accepted"
  | "deduplicated"
  | "ignored"
  | "blocked_budget"
  | "blocked_recursion"
  | "error";

export type TaskStatus =
  | "queued"
  | "analyzing"
  | "awaiting_plan_approval"
  | "rejected"
  | "implementing"
  | "verifying"
  | "repairing"
  | "reviewing"
  | "creating_pr"
  | "pr_created"
  | "needs_human"
  | "failed"
  | "cancelled";

export type WorkflowRunStatus =
  | "pending"
  | "running"
  | "waiting_signal"
  | "completed"
  | "failed"
  | "cancelled";

export type WorkflowStepStatus = "running" | "completed" | "failed";

export interface LanguageInfo {
  name: string;
  version?: string;
  source?: string;
  primary: boolean;
}

export interface CheckSpec {
  kind: string;
  command: string;
  source?: string;
  configured: boolean;
}

export interface RepoProfile {
  schema_version: string;
  default_branch: string;
  head_sha: string;
  languages: LanguageInfo[];
  package_managers: string[];
  frameworks: string[];
  suggested_sandbox_image: string;
  bootstrap_commands: string[];
  checks: CheckSpec[];
  top_level_dirs: string[];
  detected_at: string;
}

export interface Repository {
  id: string;
  project_id: string;
  owner: string;
  name: string;
  full_name: string;
  clone_url: string;
  default_branch: string;
  mirror_path: string;
  onboarding_status: OnboardingStatus;
  baseline_status: BaselineStatus;
  max_concurrent_tasks: number;
  default_max_repairs: number;
  default_agent_provider?: string;
  default_agent_model?: string;
  default_planner_model?: string;
  default_reviewer_model?: string;
  profile?: RepoProfile;
  last_onboarded_at?: string;
  created_at: string;
  updated_at: string;
}

export interface AffectedFile {
  path: string;
  reason: string;
}

export interface PlanStep {
  id: string;
  title: string;
  details: string;
  depends_on: string[];
}

export interface ImplementationPlan {
  schema_version: string;
  task_id: string;
  summary: string;
  requirements: string[];
  acceptance_criteria: string[];
  affected_files: AffectedFile[];
  steps: PlanStep[];
  verification_plan: string[];
  risks: string[];
  out_of_scope: string[];
}

export interface ImplementationPlanRecord {
  id: string;
  task_id: string;
  workflow_run_id?: string;
  version: number;
  status: PlanStatus;
  plan: ImplementationPlan;
  provider: string;
  model: string;
  input_tokens: number;
  output_tokens: number;
  reviewed_by?: string;
  review_comment?: string;
  reviewed_at?: string;
  created_at: string;
}

export interface Task {
  id: string;
  repository_id: string;
  issue_id?: string;
  workflow_run_id?: string;
  parent_task_id?: string;
  pr_number?: number;
  title: string;
  description: string;
  status: TaskStatus;
  branch_name?: string;
  agent_provider?: string;
  agent_model?: string;
  planner_model?: string;
  reviewer_model?: string;
  priority: number;
  max_repair_attempts: number;
  repair_attempts: number;
  autonomy_mode?: AutonomyMode;
  origin_trigger_id?: string;
  recursion_depth?: number;
  created_at: string;
  updated_at: string;
}

export interface TaskDiff {
  task_id: string;
  head_sha: string;
  base_sha: string;
  branch_name?: string;
  changed_files: string[];
  diff_stats?: DiffStats;
  diff: string;
  truncated: boolean;
}

export interface TaskLogEvent {
  id: number;
  task_id: string;
  workflow_run_id?: string;
  stream: "workflow" | "agent" | "verify" | "review" | string;
  level: "info" | "warn" | "error" | "stdout" | "stderr" | string;
  message: string;
  created_at: string;
}

export interface CheckResult {
  kind: string;
  command: string;
  status: CheckStatus;
  exit_code: number | null;
  duration_ms: number;
  summary: string;
  log_uri: string;
}

export interface DiffStats {
  files_changed: number;
  insertions: number;
  deletions: number;
}

export interface VerificationReport {
  schema_version: string;
  status: VerificationStatus;
  head_sha: string;
  duration_ms: number;
  checks: CheckResult[];
  diff_stats?: DiffStats;
  known_limitations: string[];
}

export interface VerificationRun {
  id: string;
  idempotency_key: string;
  repository_id: string;
  workflow_run_id?: string;
  task_id?: string;
  kind: string;
  status: VerificationStatus;
  head_sha: string;
  report: VerificationReport;
  created_at: string;
}

export interface AgentRun {
  id: string;
  idempotency_key: string;
  task_id: string;
  workflow_run_id?: string;
  workspace_id?: string;
  phase: string;
  attempt: number;
  provider: string;
  model: string;
  status: string;
  summary: string;
  changed_files: string[];
  commits: string[];
  input_tokens: number;
  output_tokens: number;
  estimated_cost_usd: number;
  duration_ms: number;
  raw_log_uri?: string;
  error_message?: string;
  created_at: string;
}

export interface RequirementCoverage {
  requirement: string;
  status: "met" | "partial" | "missing" | string;
  evidence: string;
}

export interface ReviewFinding {
  severity: "high" | "medium" | "low" | string;
  file: string;
  line?: number;
  message: string;
}

export interface ReviewReport {
  schema_version: string;
  verdict: "approve" | "approve_with_notes" | "block" | string;
  summary: string;
  requirements_coverage: RequirementCoverage[];
  findings: ReviewFinding[];
  risks: string[];
  recommended_pr_title: string;
}

export interface ReviewRecord {
  id: string;
  idempotency_key: string;
  task_id: string;
  workflow_run_id?: string;
  verdict: string;
  provider: string;
  model: string;
  report: ReviewReport;
  created_at: string;
}

export interface PullRequestRecord {
  id: string;
  idempotency_key: string;
  repository_id: string;
  task_id: string;
  workflow_run_id?: string;
  pr_number: number;
  url: string;
  head_branch: string;
  base_branch: string;
  head_sha: string;
  state: string;
  draft: boolean;
  created_at: string;
}

export interface WorkflowRun {
  id: string;
  kind: string;
  repository_id?: string;
  task_id?: string;
  status: WorkflowRunStatus;
  current_step?: string;
  priority: number;
  attempt: number;
  max_attempts: number;
  next_run_at: string;
  lease_owner?: string;
  cancel_requested: boolean;
  error_message?: string;
  started_at: string;
  updated_at: string;
  completed_at?: string;
}

export interface WorkflowStep {
  id: string;
  workflow_run_id: string;
  step_name: string;
  attempt: number;
  status: WorkflowStepStatus;
  error_message?: string;
  started_at: string;
  completed_at?: string;
}

export interface FactoryMetrics {
  total_repositories: number;
  total_tasks: number;
  pr_created_count: number;
  needs_human_count: number;
  failed_count: number;
  rejected_count: number;
  issue_to_pr_completion_rate: number;
  verification_runs_total: number;
  verification_pass_rate: number;
  first_pass_verification_rate: number;
  avg_repair_attempts_per_task: number;
  total_estimated_cost_usd: number;
  avg_cost_per_successful_task_usd: number;
  avg_time_to_pr_seconds: number;
}

export interface TaskDetailResponse {
  task: Task;
  plan?: ImplementationPlanRecord;
  workflow?: WorkflowRun;
  review?: ReviewRecord;
  pull_request?: PullRequestRecord;
}

export interface TaskRunsResponse {
  agent_runs: AgentRun[];
  verification_runs: VerificationRun[];
}

export interface WorkflowDetailResponse {
  workflow: WorkflowRun;
  steps: WorkflowStep[];
}

export interface TriggerFilter {
  events?: string[];
  labels?: string[];
  command_prefix?: string;
  branches?: string[];
  title_path?: string;
  description_path?: string;
  dedupe_key_path?: string;
  recursion_depth_path?: string;
  interval_minutes?: number;
  prompt_title?: string;
  prompt_description?: string;
}

export interface TriggerRule {
  id: string;
  repository_id: string;
  name: string;
  source: TriggerSource;
  enabled: boolean;
  webhook_secret?: string;
  autonomy_mode: AutonomyMode;
  filter: TriggerFilter;
  cooldown_seconds: number;
  max_recursion_depth: number;
  priority: number;
  last_triggered_at?: string;
  created_at: string;
  updated_at: string;
}

export interface TriggerEvent {
  id: string;
  trigger_rule_id?: string;
  repository_id?: string;
  source: TriggerSource;
  event_type: string;
  dedupe_key?: string;
  status: TriggerEventStatus;
  task_id?: string;
  reason?: string;
  created_at: string;
}

export interface BudgetStatus {
  daily_spend_usd: number;
  daily_budget_cap_usd: number;
  budget_exceeded: boolean;
}

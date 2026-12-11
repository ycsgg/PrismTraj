import type { DisplayStatus, TrialSummary } from './traj';

// ---------------------------------------------------------------------------
// 1. POST /api/v1/analytics/pareto
// ---------------------------------------------------------------------------

export type ParetoXMetric = 'cost' | 'duration' | 'turns' | 'tokens' | 'ttft';
export type ParetoYMetric = 'pass_rate' | 'avg_score' | 'cache_hit' | 'tps';

export interface ParetoRequest {
  dataset_ids?: string[];
  job_ids?: string[];
  group_by: string[];
  x_metric: string; // 'cost' | 'duration' | 'turns' | 'tokens' | 'ttft'
  y_metric: string; // 'pass_rate' | 'avg_score' | 'cache_hit' | 'tps'
  filters?: Record<string, string>;
  mode?: 'group' | 'trial';
}

export interface MetricCI {
  mean: number;
  ci_low: number;
  ci_high: number;
}

export interface ParetoPoint {
  id: string; // group label or trial_id
  label: string;
  axes: Record<string, string>;
  count: number;
  passed: number;
  failed: number;
  x: number;
  y: number;
  is_frontier: boolean;
  pass_rate: MetricCI; // 0..100 percentage
  avg_score: MetricCI;
  avg_cost: number;
  currency: string;
  avg_wall_ms: number;
  avg_turns: number;
  avg_tokens: number;
  avg_ttft_ms: number;
  avg_tps: number;
  cache_hit_pct: number; // 0..100
  pass_at_k?: Record<string, number>;
  pass_pow_k?: Record<string, number>;
  trial_ids: string[];
}

export interface ParetoResponse {
  x_metric: string;
  y_metric: string;
  x_higher_better: boolean;
  y_higher_better: boolean;
  total_trials: number;
  available_axes: string[];
  axis_values: Record<string, string[]>;
  points: ParetoPoint[];
  frontier_ids: string[];
}

// ---------------------------------------------------------------------------
// 2. POST /api/v1/analytics/ab-compare
// ---------------------------------------------------------------------------

export interface GroupFilter {
  label?: string;
  dataset_id?: string;
  job_id?: string;
  group_key?: string;
  axes?: Record<string, string>;
}

export interface ABCompareRequest {
  dataset_ids?: string[];
  group_a: GroupFilter;
  group_b: GroupFilter;
}

export interface ABMetricRow {
  key: string; // 'pass_rate' | 'score' | 'cost' | 'duration' | 'turns' | 'tokens' | 'cache_hit' | 'tps'
  label: string;
  unit: string; // '%' | '' | '$' | 'ms' | 'tok' | 'tok/s'
  higher_better: boolean;
  mean_a: number;
  ci_a_low: number;
  ci_a_high: number;
  mean_b: number;
  ci_b_low: number;
  ci_b_high: number;
  delta: number; // mean_b - mean_a
  delta_pct?: number; // relative % change if mean_a != 0
  p_value: number; // Exact McNemar for pass_rate; Paired Bootstrap for continuous
  wilcoxon_p?: number; // Wilcoxon Signed-Rank p-value for continuous
  test_name: string; // 'Exact McNemar' | 'Paired Bootstrap'
  significant: boolean; // p_value < 0.05
}

export interface DivergenceInfo {
  turn: number;
  msg_ref_a: string;
  msg_ref_b: string;
  tools_a: string[];
  tools_b: string[];
  summary: string;
}

export type FlipQuadrant = 'both_pass' | 'a_only' | 'b_only' | 'both_fail' | 'evaluated';

export interface ABTaskPair {
  pair_key: string;
  task_id: string;
  control_axes: Record<string, string>;
  quadrant: FlipQuadrant;
  trial_a: TrialSummary;
  trial_b: TrialSummary;
  delta_score: number;
  delta_cost: number;
  delta_wall_ms: number;
  delta_turns: number;
  divergence?: DivergenceInfo;
}

export interface ABCompareResponse {
  label_a: string;
  label_b: string;
  currency: string;
  matched_pairs: number;
  unmatched_a: number;
  unmatched_b: number;
  pass_at_k_a?: Record<string, number>;
  pass_pow_k_a?: Record<string, number>;
  pass_at_k_b?: Record<string, number>;
  pass_pow_k_b?: Record<string, number>;
  metrics: ABMetricRow[];
  flip_counts: {
    both_pass: number;
    a_only: number;
    b_only: number;
    both_fail: number;
    evaluated?: number;
  };
  pairs: ABTaskPair[];
}

// ---------------------------------------------------------------------------
// 3. POST /api/v1/search (Cross-Trajectory Full-Text Search)
// ---------------------------------------------------------------------------

export interface SearchRequest {
  query: string;
  regex?: boolean;
  case_sensitive?: boolean;
  dataset_ids?: string[];
  job_ids?: string[];
  trial_ids?: string[];
  axes?: Record<string, string>;
  status?: string; // 'all' | 'passed' | 'failed' | 'issues' | ...
  roles?: string[];
  block_types?: string[]; // 'text' | 'thinking' | 'tool_use' | 'tool_result' | 'tool_span' | 'net' | 'diagnostic' | 'verifier'
  tool_names?: string[];
  only_errors?: boolean;
  limit?: number;
  offset?: number;
}

export interface SnippetSegment {
  text: string;
  highlight?: boolean;
}

export interface SearchHit {
  trial_id: string;
  dataset_id: string;
  trial_name: string;
  task_id: string;
  display_status: DisplayStatus;
  axes: Record<string, string>;
  conv_id: string;
  conv_title: string;
  is_subagent?: boolean;
  msg_ref: string;
  turn?: number;
  seq?: number;
  role: string;
  block_type: string;
  tool_name?: string;
  domain?: string;
  is_error?: boolean;
  match_count: number;
  segments: SnippetSegment[];
}

export interface FacetCount {
  key: string;
  count: number;
}

export interface SearchFacets {
  by_status: FacetCount[];
  by_role: FacetCount[];
  by_block_type: FacetCount[];
  by_tool: FacetCount[];
}

export interface SearchResponse {
  query: string;
  elapsed_ms: number;
  total_hits: number;
  total_trials_matched: number;
  offset: number;
  limit: number;
  available_axes: string[];
  axis_values: Record<string, string[]>;
  available_tools: string[];
  facets: SearchFacets;
  hits: SearchHit[];
}

export interface SearchPreset {
  id?: number; // monotonic nonce so repeated clicks on the same preset still trigger
  query?: string;
  trial_id?: string;
  tool_name?: string;
  block_types?: string[];
  only_errors?: boolean;
  axes?: Record<string, string>;
  status?: string;
  scope_all_datasets?: boolean;
}

// ---------------------------------------------------------------------------
// 4. POST /api/v1/analytics/funnel (Tool & NetDock Funnel Statistics)
// ---------------------------------------------------------------------------

export interface FunnelRequest {
  dataset_ids?: string[];
  job_ids?: string[];
  trial_ids?: string[];
  filters?: Record<string, string>;
  group_by?: string;
}

export interface FunnelTrialRef {
  trial_id: string;
  name: string;
  display_status: DisplayStatus;
  count: number;
  errors?: number;
}

export interface FunnelCallRef {
  conv_id: string;
  msg_ref: string;
  turn?: number;
  seq?: number;
  duration_ms?: number;
  is_estimated?: boolean;
  is_error?: boolean;
  exit_code?: number;
  action?: string;
  preview?: string;
}

export interface UnusedToolStat {
  name: string;
  declared_in_trials: number;
}

export interface ToolFunnelRow {
  name: string;
  calls: number;
  succeeded: number;
  errors: number;
  timeouts: number;
  self_healed: number;
  error_rate_pct: number;
  timeout_rate_pct: number;
  trials_used: number;
  trial_coverage_pct: number;
  declared_in_trials: number;
  total_ms: number;
  avg_ms: number;
  p95_ms: number;
  cold_start_ms: number;
  is_estimated?: boolean;
  sample_trials: FunnelTrialRef[];
  call_refs?: FunnelCallRef[];
}

export interface ToolFunnelSummary {
  declared_tools_count: number;
  used_tools_count: number;
  unused_tools: UnusedToolStat[];
  total_calls: number;
  succeeded_calls: number;
  error_calls: number;
  timeout_calls: number;
  self_healed_calls: number;
  error_rate_pct: number;
  timeout_rate_pct: number;
  total_duration_ms: number;
  total_cold_start_ms: number;
  has_estimated_duration?: boolean;
  tools: ToolFunnelRow[];
}

export interface NetActionStat {
  action: string;
  count: number;
  pct: number;
  is_blocked?: boolean;
}

export interface NetDomainFunnelRow {
  domain: string;
  requests: number;
  allowed: number;
  blocked: number;
  cache_hits: number;
  block_rate_pct: number;
  trials_count: number;
  avg_duration_ms: number;
  total_bytes: number;
  actions: string[];
  sample_trials: FunnelTrialRef[];
  call_refs?: FunnelCallRef[];
}

export interface NetFunnelSummary {
  trials_with_net: number;
  total_requests: number;
  allowed: number;
  blocked: number;
  cache_hits: number;
  allow_rate_pct: number;
  block_rate_pct: number;
  cache_hit_rate_pct: number;
  total_duration_ms: number;
  total_bytes: number;
  unique_domains: number;
  actions: NetActionStat[];
  domains: NetDomainFunnelRow[];
}

export interface FunnelGroupRow {
  label: string;
  trials: number;
  total_tool_calls: number;
  avg_tool_calls: number;
  tool_errors: number;
  tool_error_rate_pct: number;
  avg_tool_ms: number;
  has_estimated_tool_ms?: boolean;
  net_requests: number;
  avg_net_requests: number;
  net_blocked: number;
  net_block_rate_pct: number;
  net_cache_hits: number;
  net_cache_hit_pct: number;
  top_tools: string[];
}

export interface ShellCommandRow {
  command: string;
  base_command: string;
  is_glue?: boolean;
  occurrences: number;
  shell_calls: number;
  shell_errors: number;
  error_rate_pct: number;
  trials_used: number;
  trial_coverage_pct: number;
  sample_trials: FunnelTrialRef[];
  call_refs?: FunnelCallRef[];
}

export interface ShellFunnelSummary {
  total_shell_calls: number;
  total_subcommands: number;
  unique_commands: number;
  unique_domain_commands: number;
  glue_subcommands: number;
  parse_fallback_calls?: number;
  commands: ShellCommandRow[];
}

export interface ToolDockPodRow {
  pod: string;
  executions: number;
  errors: number;
  timeouts: number;
  error_rate_pct: number;
  total_ms: number;
  avg_ms: number;
  p95_ms: number;
  cold_start_ms: number;
  top_commands: string[];
}

export interface ToolDockCommandRow {
  name: string;
  pod?: string;
  cmd: string;
  executions: number;
  succeeded: number;
  errors: number;
  timeouts: number;
  self_healed: number;
  error_rate_pct: number;
  total_ms: number;
  avg_ms: number;
  p95_ms: number;
  cold_start_ms: number;
  trials_used: number;
  trial_coverage_pct: number;
  sample_trials: FunnelTrialRef[];
  call_refs?: FunnelCallRef[];
}

export interface ToolDockFunnelSummary {
  has_runtime_trace: boolean;
  total_executions: number;
  succeeded_executions: number;
  error_executions: number;
  timeout_executions: number;
  self_healed_executions: number;
  error_rate_pct: number;
  timeout_rate_pct: number;
  total_duration_ms: number;
  total_cold_start_ms: number;
  unique_pods: number;
  unique_commands: number;
  pods: ToolDockPodRow[];
  commands: ToolDockCommandRow[];
}

export interface FunnelResponse {
  total_trials: number;
  available_axes: string[];
  axis_values: Record<string, string[]>;
  group_by: string;
  tool_funnel: ToolFunnelSummary;
  shell_funnel?: ShellFunnelSummary;
  tooldock_funnel?: ToolDockFunnelSummary;
  net_funnel: NetFunnelSummary;
  by_group: FunnelGroupRow[];
}

// ---------------------------------------------------------------------------
// UI Navigation Helpers
// ---------------------------------------------------------------------------

export type AppViewMode = 'workspace' | 'search' | 'analytics' | 'compare';
export type AnalyticsSubTab = 'pareto' | 'ab' | 'funnel';

export interface CompareContext {
  trialIdA: string;
  trialIdB: string;
  labelA?: string;
  labelB?: string;
  pair?: ABTaskPair;
}

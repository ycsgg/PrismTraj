export type SourceKind = 'zip' | 'dir' | 'file' | 'upload';

export type DatasetFormat =
  | 'prismbench-v1'
  | 'claude-code'
  | 'codex-cli'
  | 'antigravity'
  | 'atif-v1'
  | 'trajviewer-v1'
  | 'generic-jsonl';

export type DisplayStatus =
  | 'passed'
  | 'failed'
  | 'evaluated'
  | 'pending_evaluation'
  | 'abandoned'
  | 'running'
  | 'cancelled'
  | 'unknown';

export interface MetricValue {
  kind: 'bool' | 'number' | 'category' | 'text' | string;
  bool?: boolean;
  number?: number;
  text?: string;
  unit?: string;
  direction?: 'higher' | 'lower' | 'none' | string;
  baseline?: number;
  min?: number;
  max?: number;
  is_gate?: boolean;
  evaluator_id?: string;
}

export interface MilestoneResult {
  id: string;
  label?: string;
  group?: string;
  order?: number;
  achieved: boolean;
  value?: number;
  max_value?: number;
  achieved_at?: string;
  achieved_at_ms?: number;
  detail?: string;
}

export interface ObservationRecord {
  id: string;
  trial_id: string;
  job_id: string;
  source: string;
  judge_id?: string;
  evaluator_id?: string;
  input_scope?: string;
  passed?: boolean;
  score?: number;
  metrics?: Record<string, MetricValue>;
  milestones?: MilestoneResult[];
  rationale?: string;
  created_at: string;
}

export interface DatasetSummary {
  id: string;
  label: string;
  source_path: string;
  source_kind: SourceKind;
  format: DatasetFormat;
  watchable?: boolean;
  job_count: number;
  trial_count: number;
  passed_count: number;
  failed_count: number;
  evaluated_count?: number;
  total_cost_native: number;
  currency: string;
  loaded_at: string;
}

export interface DatasetLiveEvent {
  dataset_id: string;
  watchable?: boolean;
  changed_trials?: string[];
  added_trials?: string[];
  removed_trials?: string[];
  metadata_changed?: boolean;
  has_running?: boolean;
  dataset?: DatasetSummary;
  ts?: string;
}

export interface JobSummary {
  id: string;
  dataset_id: string;
  name: string;
  description?: string;
  status: string;
  created_at: string;
  manifest_digest?: string;
  trial_count: number;
  passed_count: number;
  failed_count: number;
  evaluated_count?: number;
  axes_order?: string[];
}

export interface TrialMetrics {
  turns: number;
  message_count: number;
  input_tokens: number;
  output_tokens: number;
  cached_tokens: number;
  cache_write_tokens: number;
  cache_write_1h_tokens: number;
  reasoning_tokens: number;
  cache_hit_rate: number;
  cost_native: number;
  currency: string;
  wall_ms: number;
  queued_ms: number;
  avg_ttft_ms: number;
  tps: number;
  tool_calls: number;
  tool_errors: number;
  tool_timeouts: number;
  total_cold_start_ms: number;
  net_requests: number;
  net_blocked: number;
  net_cache_hits: number;
}

export interface TrialSummary {
  id: string;
  dataset_id: string;
  job_id: string;
  task_id: string;
  name: string;
  group_key: string;
  repeat_index: number;
  source_path: string;
  format: DatasetFormat;
  axes: Record<string, string>;
  mounted?: Record<string, string[]>;
  model_slots?: Record<string, string>;
  display_status: DisplayStatus;
  score?: number;
  passed?: boolean;
  primary_metric?: string;
  primary_metric_value?: MetricValue;
  issue_count: number;
  metrics: TrialMetrics;
  started_at?: string;
  finished_at?: string;
}

export interface ContentBlock {
  type: 'text' | 'thinking' | 'tool_use' | 'tool_result' | 'image_ref' | 'tools_delta';
  text?: string;
  signature?: string;
  tool_call_id?: string;
  tool_name?: string;
  tool_input?: unknown;
  tool_input_raw?: string;
  is_error?: boolean;
  content?: unknown;
  media_type?: string;
  url?: string;
  data_bytes?: number;
  data_sha256?: string;
  tools_added?: string[];
  tools_removed?: string[];
}

export interface LinkedSpan {
  stream: 'tool' | 'net';
  seq: number;
  ts?: string;
  duration_ms: number;
  cold_start_ms?: number;
  is_estimated?: boolean;
  pod?: string;
  cmd?: string;
  args?: string[];
  exit_code?: number | null;
  timed_out?: boolean;
  self_healed?: boolean;
  stdout_preview?: string;
  stderr_preview?: string;
  method?: string;
  url?: string;
  domain?: string;
  query?: string;
  action?: string;
  cache_hit?: boolean;
  bytes?: number;
}

export interface MessageUsage {
  input_tokens: number;
  output_tokens: number;
  cached_tokens: number;
  cache_write_tokens: number;
  reasoning_tokens: number;
  cost_native: number;
  currency: string;
}

export interface MessageRawRef {
  file?: string;
  line?: number;
  offset?: number;
  length?: number;
  seq?: number;
}

export interface Message {
  ref: string;
  conv_id: string;
  seg_idx: number;
  msg_idx: number;
  seq?: number;
  turn?: number;
  role: 'system' | 'user' | 'assistant' | 'tool';
  protocol_role?: string;
  is_injected?: boolean;
  is_auxiliary?: boolean;
  loss_mask?: number | null;
  ts?: string;
  duration_ms?: number;
  duration_estimated?: boolean;
  ttft_ms?: number;
  queued_ms?: number;
  tps?: number;
  stop_reason?: string;
  status_code?: number;
  model?: string;
  summary: string;
  usage?: MessageUsage;
  blocks: ContentBlock[];
  linked_spans?: LinkedSpan[];
  issue_ids?: string[];
  has_format_error?: boolean;
  raw_ref?: MessageRawRef;
}

export interface Segment {
  index: number;
  boundary_kind: 'initial' | 'compaction' | 'toolset_change' | 'context_update';
  boundary_reason?: string;
  compaction_summary?: string;
  tools_added?: string[];
  tools_removed?: string[];
  repeated_prefix_len?: number;
  messages: Message[];
}

export interface Conversation {
  id: string;
  title: string;
  is_main: boolean;
  parent_conv_id?: string;
  agent_role?: string;
  spawn_msg_ref?: string;
  collect_msg_ref?: string;
  system_prompt?: string;
  message_count: number;
  segments: Segment[];
}

export interface ToolDecl {
  name: string;
  description?: string;
  parameters?: unknown;
  call_count: number;
  error_count: number;
  first_msg_ref?: string;
}

export interface ToolActivityStat {
  name: string;
  calls: number;
  errors: number;
  timeouts: number;
  total_ms: number;
  avg_ms: number;
  cold_start_ms: number;
  is_estimated?: boolean;
  msg_refs: string[];
}

export interface Diagnostic {
  id: string;
  severity: 'error' | 'warning' | 'info';
  category: string;
  rule_id: string;
  title: string;
  summary: string;
  msg_ref?: string;
  conv_id?: string;
  seq?: number;
  raw_json_path?: string;
  trigger_value?: string;
  evidence?: unknown;
}

export interface NetDomainStat {
  domain: string;
  count: number;
  blocked: number;
}

export interface NetSummary {
  total: number;
  allowed: number;
  blocked: number;
  cache_hits: number;
  domains: NetDomainStat[];
}

export interface RewardOutcome {
  passed: boolean;
  score: number;
  status?: string;
  primary_metric?: string;
  metrics?: Record<string, MetricValue>;
  milestones?: MilestoneResult[];
  breakdown?: Record<string, number>;
  verifier_output?: string;
  graded_at?: string;
  extra?: Record<string, unknown>;
}

export interface TrialOutcome {
  display_status: DisplayStatus;
  reward?: RewardOutcome;
  observations?: ObservationRecord[];
  comparisons?: unknown[];
  deliverables?: unknown[];
}

export interface TrialIR {
  summary: TrialSummary;
  outcome: TrialOutcome;
  conversations: Conversation[];
  tools: ToolDecl[];
  tool_stats: ToolActivityStat[];
  net_summary?: NetSummary;
  diagnostics: Diagnostic[];
  extra?: Record<string, unknown>;
}

export type TimelineStageKey =
  | 'queue'
  | 'ttft'
  | 'decode'
  | 'tool_cold_start'
  | 'tool_exec'
  | 'net_proxy';

export interface TimelineStage {
  key: TimelineStageKey;
  label: string;
  ms: number;
  pct: number;
  is_estimated?: boolean;
}

export interface TimelineSpan {
  id: string;
  lane: 'llm' | 'tool' | 'net' | 'agent';
  stage: TimelineStageKey | string;
  label: string;
  start_ms: number;
  end_ms: number;
  duration_ms: number;
  msg_ref?: string;
  seq?: number;
  is_error?: boolean;
  is_estimated?: boolean;
  meta?: Record<string, unknown>;
}

export interface KVCachePoint {
  turn: number;
  seq: number;
  msg_ref: string;
  input_tokens: number;
  cached_tokens: number;
  cache_write_tokens: number;
  output_tokens: number;
  cache_hit_pct: number;
  hit_drop_pct: number;
  is_thrash_drop: boolean;
}

export interface SlowLLMItem {
  label: string;
  msg_ref?: string;
  seq?: number;
  duration_ms: number;
  ttft_ms?: number;
  queued_ms?: number;
  tokens?: number;
}

export interface SlowToolItem {
  label: string;
  msg_ref?: string;
  seq?: number;
  duration_ms: number;
  cold_start_ms?: number;
  is_error?: boolean;
  is_estimated?: boolean;
}

export interface TimelineReport {
  trial_id: string;
  total_wall_ms: number;
  stages: TimelineStage[];
  spans: TimelineSpan[];
  kv_cache: KVCachePoint[];
  slowest_llm: SlowLLMItem[];
  slowest_tools: SlowToolItem[];
}

export interface FileTreeNode {
  name: string;
  path: string;
  kind: 'dir' | 'file' | 'trial';
  trial_id?: string;
  display_status?: DisplayStatus;
  turns?: number;
  size_bytes?: number;
  children?: FileTreeNode[];
}

// REST Response envelopes
export interface HealthResponse {
  status: string;
  version: string;
  datasets: number;
}

export interface DatasetsResponse {
  datasets: DatasetSummary[];
}

export interface DatasetSingleResponse {
  dataset: DatasetSummary;
}

export interface DatasetTrialsResponse {
  dataset: DatasetSummary;
  jobs: JobSummary[];
  trials: TrialSummary[];
  tree: FileTreeNode;
}

export interface TrialIssuesResponse {
  trial_id: string;
  total_locations: number;
  issues: Diagnostic[];
}

export interface TrialRawResponse {
  trial_id: string;
  source_path: string;
  format: DatasetFormat;
  total_lines: number;
  records: unknown[];
}

export type FileOpKind = 'read' | 'create' | 'write' | 'edit' | 'delete';
export type FileProvenance = 'declared' | 'observed' | 'inferred' | 'verified';
export type FileConfidence = 'exact' | 'partial' | 'stale' | 'unknown';
export type FileChangeStatus = 'created' | 'modified' | 'deleted' | 'created_then_deleted' | 'read_only';
export type VerifiedStatus = 'verified' | 'diverged' | 'unverified';

export interface ChangeStep {
  step_index: number;
  conv_id: string;
  msg_ref: string;
  seq?: number;
  turn?: number;
  ts?: string;
  tool_name: string;
  path: string;
  op: FileOpKind;
  provenance: FileProvenance;
  confidence: FileConfidence;
  is_partial?: boolean;
  is_error?: boolean;
  summary: string;
  step_before: string;
  step_after: string;
  cum_before: string;
  cum_after: string;
  step_additions: number;
  step_deletions: number;
  cum_additions: number;
  cum_deletions: number;
  step_patch: string;
  cum_patch: string;
}

export interface FileActivityEvent {
  msg_ref: string;
  conv_id: string;
  turn?: number;
  step_index?: number;
  tool_name: string;
  op: FileOpKind;
  provenance: FileProvenance;
  summary: string;
  additions?: number;
  deletions?: number;
}

export interface FileChangeSummary {
  path: string;
  status: FileChangeStatus;
  provenance: FileProvenance;
  confidence: FileConfidence;
  verified_status: VerifiedStatus;
  is_partial?: boolean;
  read_count: number;
  edit_count: number;
  first_msg_ref: string;
  last_msg_ref: string;
  last_step_index: number;
  additions: number;
  deletions: number;
  initial_content: string;
  final_content: string;
  verified_disk_content?: string;
  final_patch: string;
  events: FileActivityEvent[];
}

export interface ChangesReport {
  trial_id: string;
  total_steps: number;
  mutated_files: number;
  read_only_files: number;
  total_additions: number;
  total_deletions: number;
  has_workspace_verify: boolean;
  files: FileChangeSummary[];
  steps: ChangeStep[];
  full_patch: string;
}

export type ActiveTab = 'trace' | 'changes' | 'timeline' | 'funnel' | 'raw';

export interface PinnedTarget {
  conv_id: string;
  msg_idx: number;
}

// Non-destructive AI Curation Overlay (matches internal/curation/store.go)
export interface ConvAnnotation {
  conv_id: string;
  display_title?: string;
  role_tag?: string;
  task_id?: string;
  task_title?: string;
  summary?: string;
  stateless_runs?: boolean;
  hide_by_default?: boolean;
  order?: number;
}

export interface SegmentSelector {
  conv_id: string;
  segments?: number[];
  turn_range?: number[];
  msg_refs?: string[];
}

export interface VirtualLane {
  lane_id: string;
  title: string;
  role_tag?: string;
  task_id?: string;
  mode: string; // 'split' | 'merge' | 'stateless_runs'
  summary?: string;
  selectors: SegmentSelector[];
}

export interface TopologyNode {
  node_id: string;
  kind?: string; // 'session' | 'task' | 'worker' | 'verifier'
  title: string;
  parent_node_id?: string;
  role_tag?: string;
  status?: string;
  conv_ids?: string[];
  lane_ids?: string[];
}

export interface TopologyEdge {
  from_id?: string;
  from_ref?: string;
  to_id: string;
  edge_type: string; // 'split' | 'restart' | 'triggers_verify' | 'handoff' | 'spawn' | 'notice'
  label?: string;
}

export interface TopologyOverlay {
  replace_heuristic_links?: boolean;
  nodes?: TopologyNode[];
  edges?: TopologyEdge[];
}

export interface Chapter {
  chapter_id: string;
  title: string;
  turn_range?: number[];
  primary_lanes?: string[];
  summary: string;
  outcome_badge?: string;
  key_refs?: string[];
}

export interface Milestone {
  turn?: number;
  ref: string;
  conv_id?: string;
  msg_ref?: string;
  kind: string; // 'split' | 'pivot' | 'restart' | 'breakthrough' | 'submit' | 'complete' | 'blocker' | 'info'
  title: string;
  note?: string;
}

export interface DiagnosticDisposition {
  issue_id: string;
  disposition: string; // 'benign_stateless_reset' | 'noise' | 'root_cause' | 'note'
  reason?: string;
}

export interface TrialCuration {
  trial_id: string;
  updated_at: string;
  curated_by?: string;
  logical_main_conv_id?: string;
  task_summary?: string;
  final_outcome_summary?: string;
  key_artifacts?: string[];
  key_evidence_refs?: string[];
  conversations?: Record<string, ConvAnnotation>;
  virtual_lanes?: VirtualLane[];
  topology?: TopologyOverlay;
  chapters?: Chapter[];
  milestones?: Milestone[];
  diagnostic_dispositions?: Record<string, DiagnosticDisposition>;
}

export interface TrialCurationResponse {
  trial_id: string;
  has_curation: boolean;
  curation?: TrialCuration;
}

export type ViewCurationMode = 'curated' | 'raw';

// One-click AI Curation API (matches internal/ai/curate.go)
export type AIProtocol = 'openai' | 'anthropic';

export interface AIServerConfig {
  server_configured: boolean;
  protocol: AIProtocol;
  base_url?: string;
  model?: string;
}

export interface AICurateRequest {
  protocol?: AIProtocol;
  base_url?: string;
  api_key?: string;
  model?: string;
  max_steps?: number;
  language?: 'zh' | 'en';
}

export interface AICurateEvent {
  type: 'start' | 'step' | 'curation' | 'done' | 'error';
  trial_id?: string;
  model?: string;
  step?: number;
  max_steps?: number;
  tool?: string;
  args_preview?: string;
  ok?: boolean;
  is_curate_write?: boolean;
  approx_tokens?: number;
  total_tokens?: number;
  error?: string;
  summary?: string;
  has_curation?: boolean;
  curation?: TrialCuration;
}

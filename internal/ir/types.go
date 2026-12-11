package ir

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// SourceKind identifies how a dataset was loaded into PrismTraj.
type SourceKind string

const (
	SourceZip    SourceKind = "zip"
	SourceDir    SourceKind = "dir"
	SourceFile   SourceKind = "file"
	SourceUpload SourceKind = "upload"
)

// FormatKind identifies the detected trajectory / experiment format.
type FormatKind string

const (
	FormatPrismBenchV1 FormatKind = "prismbench-v1"
	FormatATIFV1       FormatKind = "atif-v1"
	FormatClaudeCode   FormatKind = "claude-code"
	FormatCodexCLI     FormatKind = "codex-cli"
	FormatAntigravity  FormatKind = "antigravity"
	FormatTrajViewerV1 FormatKind = "trajviewer-v1"
	FormatGenericJSONL FormatKind = "generic-jsonl"
)

// DisplayStatus mirrors PrismBench's evaluation display state machine and extends cleanly to external trajectories.
type DisplayStatus string

const (
	StatusPassed            DisplayStatus = "passed"
	StatusFailed            DisplayStatus = "failed"
	StatusEvaluated         DisplayStatus = "evaluated"
	StatusPendingEvaluation DisplayStatus = "pending_evaluation"
	StatusAbandoned         DisplayStatus = "abandoned"
	StatusRunning           DisplayStatus = "running"
	StatusCancelled         DisplayStatus = "cancelled"
	StatusUnknown           DisplayStatus = "unknown"
)

// DatasetBundle is the top-level parsed unit for a loaded file, directory, or export archive.
type DatasetBundle struct {
	Summary DatasetSummary
	Jobs    []JobSummary
	Trials  []*TrialRecord
	Tree    *FileTreeNode
}

// DatasetSummary is returned by GET /api/v1/datasets.
type DatasetSummary struct {
	ID              string     `json:"id"`
	Label           string     `json:"label"`
	SourcePath      string     `json:"source_path"`
	SourceKind      SourceKind `json:"source_kind"`
	Watchable       bool       `json:"watchable,omitempty"`
	Format          FormatKind `json:"format"`
	JobCount        int        `json:"job_count"`
	TrialCount      int        `json:"trial_count"`
	PassedCount     int        `json:"passed_count"`
	FailedCount     int        `json:"failed_count"`
	EvaluatedCount  int        `json:"evaluated_count,omitempty"`
	TotalCostNative float64    `json:"total_cost_native"`
	Currency        string     `json:"currency"`
	LoadedAt        time.Time  `json:"loaded_at"`
}

// JobSummary summarizes a job or logical grouping inside a dataset.
type JobSummary struct {
	ID             string    `json:"id"`
	DatasetID      string    `json:"dataset_id"`
	Name           string    `json:"name"`
	Description    string    `json:"description,omitempty"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
	ManifestDigest string    `json:"manifest_digest,omitempty"`
	TrialCount     int       `json:"trial_count"`
	PassedCount    int       `json:"passed_count"`
	FailedCount    int       `json:"failed_count"`
	EvaluatedCount int       `json:"evaluated_count,omitempty"`
	AxesOrder      []string  `json:"axes_order,omitempty"`
}

// TrialRecord holds a parsed trial's IR alongside its raw telemetry streams and raw source handle.
type TrialRecord struct {
	IR           *TrialIR
	RawSpans     []RawTelemetryEvent // Unified chronological events for timeline/Perfetto generation
	RawRecords   []json.RawMessage   // Original JSON records for /raw endpoint (populated lazily or cached)
	RawFile      string              // Source file path (or zip entry name) for /raw
	WorkspaceDir string              // Optional local workspace/ dir for ground-truth file change verification
}

// TrialSummary is the lightweight list representation of a single trial or standalone trajectory.
type TrialSummary struct {
	ID            string              `json:"id"`
	DatasetID     string              `json:"dataset_id"`
	JobID         string              `json:"job_id"`
	TaskID        string              `json:"task_id"`
	Name          string              `json:"name"`
	GroupKey      string              `json:"group_key"`
	RepeatIndex   int                 `json:"repeat_index"`
	SourcePath    string              `json:"source_path"`
	Format        FormatKind          `json:"format"`
	Axes          map[string]string   `json:"axes"`
	Mounted       map[string][]string `json:"mounted,omitempty"`
	ModelSlots    map[string]string   `json:"model_slots,omitempty"`
	DisplayStatus      DisplayStatus       `json:"display_status"`
	Score              *float64            `json:"score,omitempty"`
	Passed             *bool               `json:"passed,omitempty"`
	PrimaryMetric      string              `json:"primary_metric,omitempty"`
	PrimaryMetricValue *MetricValue        `json:"primary_metric_value,omitempty"`
	IssueCount         int                 `json:"issue_count"`
	Metrics       TrialMetrics        `json:"metrics"`
	StartedAt     *time.Time          `json:"started_at,omitempty"`
	FinishedAt    *time.Time          `json:"finished_at,omitempty"`
}

// TrialMetrics aggregates token, cost, latency, tool, and network telemetry.
type TrialMetrics struct {
	Turns              int     `json:"turns"`
	MessageCount       int     `json:"message_count"`
	InputTokens        int     `json:"input_tokens"`
	OutputTokens       int     `json:"output_tokens"`
	CachedTokens       int     `json:"cached_tokens"`
	CacheWriteTokens   int     `json:"cache_write_tokens"`
	CacheWrite1hTokens int     `json:"cache_write_1h_tokens"`
	ReasoningTokens    int     `json:"reasoning_tokens"`
	CacheHitRate       float64 `json:"cache_hit_rate"`
	CostNative         float64 `json:"cost_native"`
	Currency           string  `json:"currency"`
	WallMS             int64   `json:"wall_ms"`
	QueuedMS           int64   `json:"queued_ms"`
	AvgTTFTMS          float64 `json:"avg_ttft_ms"`
	TPS                float64 `json:"tps"`
	ToolCalls          int     `json:"tool_calls"`
	ToolErrors         int     `json:"tool_errors"`
	ToolTimeouts       int     `json:"tool_timeouts"`
	TotalColdStartMS   int64   `json:"total_cold_start_ms"`
	NetRequests        int     `json:"net_requests"`
	NetBlocked         int     `json:"net_blocked"`
	NetCacheHits       int     `json:"net_cache_hits"`
}

// TrialIR is the full Canonical Trajectory IR returned by GET /api/v1/trials/{id}/ir.
type TrialIR struct {
	Summary       TrialSummary       `json:"summary"`
	Outcome       Outcome            `json:"outcome"`
	Conversations []Conversation     `json:"conversations"`
	Tools         []ToolDecl         `json:"tools"`
	ToolStats     []ToolActivityStat `json:"tool_stats"`
	NetSummary    *NetSummary        `json:"net_summary,omitempty"`
	Diagnostics   []Diagnostic       `json:"diagnostics"`
	Extra         map[string]any     `json:"extra,omitempty"`
}

// Outcome holds grading / evaluation records associated with a trial.
type Outcome struct {
	DisplayStatus DisplayStatus `json:"display_status"`
	Reward        *Reward       `json:"reward,omitempty"`
	Observations  []Observation `json:"observations,omitempty"`
	Comparisons   []Comparison  `json:"comparisons,omitempty"`
	Deliverables  []Deliverable `json:"deliverables,omitempty"`
}

// MetricValue represents a single strongly-typed evaluation metric value
// supporting bool, number, category, and text primitives with optional inline metadata.
// Custom UnmarshalJSON accepts both bare JSON primitives (true, 2.41, "none") and
// structured objects ({"kind":"number","number":2.41,"unit":"x"} or {"value":2.41,"unit":"x"}).
type MetricValue struct {
	Kind        string   `json:"kind"` // "bool" | "number" | "category" | "text"
	Bool        *bool    `json:"bool,omitempty"`
	Number      *float64 `json:"number,omitempty"`
	Text        string   `json:"text,omitempty"`
	Unit        string   `json:"unit,omitempty"`
	Direction   string   `json:"direction,omitempty"` // "higher" | "lower" | "none"
	Baseline    *float64 `json:"baseline,omitempty"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	IsGate      bool     `json:"is_gate,omitempty"`
	EvaluatorID string   `json:"evaluator_id,omitempty"`
}

// BoolMetric constructs a boolean MetricValue.
func BoolMetric(v bool) MetricValue {
	b := v
	return MetricValue{Kind: "bool", Bool: &b}
}

// NumberMetric constructs a numeric MetricValue.
func NumberMetric(v float64) MetricValue {
	n := v
	return MetricValue{Kind: "number", Number: &n}
}

// CategoryMetric constructs a categorical MetricValue.
func CategoryMetric(v string) MetricValue {
	return MetricValue{Kind: "category", Text: v}
}

// TextMetric constructs a free-text MetricValue.
func TextMetric(v string) MetricValue {
	return MetricValue{Kind: "text", Text: v}
}

// MarshalJSON always emits a structured JSON object with `kind` and typed value field
// so downstream Go, TypeScript, and Python consumers observe a consistent schema.
func (m MetricValue) MarshalJSON() ([]byte, error) {
	type metricValueWire struct {
		Kind        string   `json:"kind"`
		Bool        *bool    `json:"bool,omitempty"`
		Number      *float64 `json:"number,omitempty"`
		Text        string   `json:"text,omitempty"`
		Unit        string   `json:"unit,omitempty"`
		Direction   string   `json:"direction,omitempty"`
		Baseline    *float64 `json:"baseline,omitempty"`
		Min         *float64 `json:"min,omitempty"`
		Max         *float64 `json:"max,omitempty"`
		IsGate      bool     `json:"is_gate,omitempty"`
		EvaluatorID string   `json:"evaluator_id,omitempty"`
	}
	w := metricValueWire{
		Kind:        strings.ToLower(strings.TrimSpace(m.Kind)),
		Bool:        m.Bool,
		Number:      m.Number,
		Text:        m.Text,
		Unit:        m.Unit,
		Direction:   m.Direction,
		Baseline:    m.Baseline,
		Min:         m.Min,
		Max:         m.Max,
		IsGate:      m.IsGate,
		EvaluatorID: m.EvaluatorID,
	}
	if w.Kind == "" {
		switch {
		case w.Bool != nil:
			w.Kind = "bool"
		case w.Number != nil:
			w.Kind = "number"
		case w.Text != "":
			w.Kind = "text"
		}
	}
	return json.Marshal(w)
}

// UnmarshalJSON decodes either a bare JSON primitive (bool, number, string) or a
// structured MetricValue object (canonical or {"value": ...} shorthand).
func (m *MetricValue) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*m = MetricValue{}
		return nil
	}

	switch trimmed[0] {
	case 't', 'f':
		var b bool
		if err := json.Unmarshal(trimmed, &b); err != nil {
			return err
		}
		*m = BoolMetric(b)
		return nil
	case '"':
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*m = CategoryMetric(s)
		return nil
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		var n float64
		if err := json.Unmarshal(trimmed, &n); err != nil {
			return err
		}
		*m = NumberMetric(n)
		return nil
	case '{':
		type metricValueObj struct {
			Kind        string          `json:"kind"`
			Bool        *bool           `json:"bool"`
			Number      *float64        `json:"number"`
			Text        string          `json:"text"`
			Value       json.RawMessage `json:"value"`
			Unit        string          `json:"unit"`
			Direction   string          `json:"direction"`
			Baseline    *float64        `json:"baseline"`
			Min         *float64        `json:"min"`
			Max         *float64        `json:"max"`
			IsGate      bool            `json:"is_gate"`
			EvaluatorID string          `json:"evaluator_id"`
		}
		var obj metricValueObj
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return err
		}
		out := MetricValue{
			Kind:        strings.ToLower(strings.TrimSpace(obj.Kind)),
			Bool:        obj.Bool,
			Number:      obj.Number,
			Text:        obj.Text,
			Unit:        strings.TrimSpace(obj.Unit),
			Direction:   strings.ToLower(strings.TrimSpace(obj.Direction)),
			Baseline:    obj.Baseline,
			Min:         obj.Min,
			Max:         obj.Max,
			IsGate:      obj.IsGate,
			EvaluatorID: strings.TrimSpace(obj.EvaluatorID),
		}
		if len(obj.Value) > 0 {
			valTrim := bytes.TrimSpace(obj.Value)
			if len(valTrim) > 0 && !bytes.Equal(valTrim, []byte("null")) {
				switch valTrim[0] {
				case 't', 'f':
					var b bool
					if err := json.Unmarshal(valTrim, &b); err != nil {
						return err
					}
					if out.Bool == nil {
						out.Bool = &b
					}
					if out.Kind == "" {
						out.Kind = "bool"
					}
				case '"':
					var s string
					if err := json.Unmarshal(valTrim, &s); err != nil {
						return err
					}
					if out.Text == "" {
						out.Text = s
					}
					if out.Kind == "" {
						out.Kind = "category"
					}
				case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
					var n float64
					if err := json.Unmarshal(valTrim, &n); err != nil {
						return err
					}
					if out.Number == nil {
						out.Number = &n
					}
					if out.Kind == "" {
						out.Kind = "number"
					}
				default:
					return fmt.Errorf("unsupported MetricValue.value JSON: %s", string(valTrim))
				}
			}
		}
		if out.Kind == "" {
			switch {
			case out.Bool != nil:
				out.Kind = "bool"
			case out.Number != nil:
				out.Kind = "number"
			case out.Text != "":
				out.Kind = "text"
			}
		}
		*m = out
		return nil
	default:
		return fmt.Errorf("unsupported MetricValue JSON: %s", string(trimmed))
	}
}

// MilestoneResult records a sub-objective, checkpoint, or cyber-range flag achievement
// with optional partial value and active-elapsed timestamp projection.
type MilestoneResult struct {
	ID           string     `json:"id"`
	Label        string     `json:"label,omitempty"`
	Group        string     `json:"group,omitempty"`
	Order        int        `json:"order,omitempty"`
	Achieved     bool       `json:"achieved"`
	Value        *float64   `json:"value,omitempty"`
	MaxValue     *float64   `json:"max_value,omitempty"`
	AchievedAt   *time.Time `json:"achieved_at,omitempty"`
	AchievedAtMS *int64     `json:"achieved_at_ms,omitempty"`
	Detail       string     `json:"detail,omitempty"`
}

type Reward struct {
	Passed         bool                   `json:"passed"`
	Score          float64                `json:"score"`
	Status         string                 `json:"status,omitempty"`
	PrimaryMetric  string                 `json:"primary_metric,omitempty"`
	Metrics        map[string]MetricValue `json:"metrics,omitempty"`
	Milestones     []MilestoneResult      `json:"milestones,omitempty"`
	Breakdown      map[string]float64     `json:"breakdown,omitempty"`
	VerifierOutput string                 `json:"verifier_output,omitempty"`
	GradedAt       *time.Time             `json:"graded_at,omitempty"`
	Extra          map[string]any         `json:"extra,omitempty"`
}

type Observation struct {
	ID          string                 `json:"id"`
	TrialID     string                 `json:"trial_id"`
	JobID       string                 `json:"job_id"`
	Source      string                 `json:"source"`
	JudgeID     string                 `json:"judge_id,omitempty"`
	EvaluatorID string                 `json:"evaluator_id,omitempty"`
	InputScope  string                 `json:"input_scope,omitempty"`
	Passed      *bool                  `json:"passed,omitempty"`
	Score       *float64               `json:"score,omitempty"`
	Metrics     map[string]MetricValue `json:"metrics,omitempty"`
	Milestones  []MilestoneResult      `json:"milestones,omitempty"`
	Rationale   string                 `json:"rationale,omitempty"`
	CreatedAt   time.Time              `json:"created_at"`
}

type Comparison struct {
	ID        string    `json:"id"`
	JobID     string    `json:"job_id"`
	TaskID    string    `json:"task_id"`
	Mode      string    `json:"mode"`
	JudgeKind string    `json:"judge_kind"`
	JudgeID   string    `json:"judge_id,omitempty"`
	Blind     bool      `json:"blind"`
	TrialAID  string    `json:"trial_a_id,omitempty"`
	TrialBID  string    `json:"trial_b_id,omitempty"`
	Winner    string    `json:"winner,omitempty"`
	Ranking   []string  `json:"ranking,omitempty"`
	Rubric    string    `json:"rubric,omitempty"`
	Rationale string    `json:"rationale,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type Deliverable struct {
	ID         string    `json:"id"`
	TrialID    string    `json:"trial_id"`
	JobID      string    `json:"job_id"`
	Name       string    `json:"name"`
	Kind       string    `json:"kind"`
	Path       string    `json:"path"`
	MIME       string    `json:"mime,omitempty"`
	SizeBytes  int64     `json:"size_bytes"`
	PreviewURL string    `json:"preview_url,omitempty"`
	InlineText string    `json:"inline_text,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// Conversation models the main conversation or a spawned subagent conversation.
type Conversation struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	IsMain        bool      `json:"is_main"`
	ParentConvID  string    `json:"parent_conv_id,omitempty"`
	AgentRole     string    `json:"agent_role,omitempty"`
	SpawnMsgRef   string    `json:"spawn_msg_ref,omitempty"`
	CollectMsgRef string    `json:"collect_msg_ref,omitempty"`
	SystemPrompt  string    `json:"system_prompt,omitempty"`
	MessageCount  int       `json:"message_count"`
	Segments      []Segment `json:"segments"`
}

// BoundaryKind describes why a conversation started a new segment.
type BoundaryKind string

const (
	BoundaryInitial       BoundaryKind = "initial"
	BoundaryCompaction    BoundaryKind = "compaction"
	BoundaryToolsetChange BoundaryKind = "toolset_change"
	BoundaryContextUpdate BoundaryKind = "context_update"
)

// Segment is a contiguous message sequence between compaction or toolset-change boundaries.
type Segment struct {
	Index             int          `json:"index"`
	BoundaryKind      BoundaryKind `json:"boundary_kind"`
	BoundaryReason    string       `json:"boundary_reason,omitempty"`
	CompactionSummary string       `json:"compaction_summary,omitempty"`
	ToolsAdded        []string     `json:"tools_added,omitempty"`
	ToolsRemoved      []string     `json:"tools_removed,omitempty"`
	RepeatedPrefixLen int          `json:"repeated_prefix_len,omitempty"`
	Messages          []Message    `json:"messages"`
}

// Message is a single normalized conversation turn/message.
type Message struct {
	Ref               string         `json:"ref"`
	ConvID            string         `json:"conv_id"`
	SegIdx            int            `json:"seg_idx"`
	MsgIdx            int            `json:"msg_idx"`
	Seq               int64          `json:"seq,omitempty"`
	Turn              int            `json:"turn,omitempty"`
	Role              string         `json:"role"`                    // system | user | assistant | tool
	ProtocolRole      string         `json:"protocol_role,omitempty"` // original role before semantic reclassification
	IsInjected        bool           `json:"is_injected,omitempty"`
	IsAuxiliary       bool           `json:"is_auxiliary,omitempty"`
	LossMask          *int           `json:"loss_mask,omitempty"`
	TS                *time.Time     `json:"ts,omitempty"`
	DurationMS        int64          `json:"duration_ms,omitempty"`
	DurationEstimated bool           `json:"duration_estimated,omitempty"`
	TTFTMS            int64          `json:"ttft_ms,omitempty"`
	QueuedMS          int64          `json:"queued_ms,omitempty"`
	TPS               float64        `json:"tps,omitempty"`
	StopReason        string         `json:"stop_reason,omitempty"`
	StatusCode        int            `json:"status_code,omitempty"`
	Model             string         `json:"model,omitempty"`
	Summary           string         `json:"summary"`
	Usage             *MessageUsage  `json:"usage,omitempty"`
	Blocks            []ContentBlock `json:"blocks"`
	LinkedSpans       []LinkedSpan   `json:"linked_spans,omitempty"`
	IssueIDs          []string       `json:"issue_ids,omitempty"`
	HasFormatError    bool           `json:"has_format_error,omitempty"`
	RawRef            *RawRef        `json:"raw_ref,omitempty"`
}

type MessageUsage struct {
	InputTokens        int     `json:"input_tokens"`
	OutputTokens       int     `json:"output_tokens"`
	CachedTokens       int     `json:"cached_tokens"`
	CacheWriteTokens   int     `json:"cache_write_tokens"`
	CacheWrite1hTokens int     `json:"cache_write_1h_tokens,omitempty"`
	ReasoningTokens    int     `json:"reasoning_tokens"`
	CostNative         float64 `json:"cost_native"`
	Currency           string  `json:"currency,omitempty"`
}

type RawRef struct {
	File   string `json:"file,omitempty"`
	Line   int    `json:"line,omitempty"`
	Offset int64  `json:"offset,omitempty"`
	Length int64  `json:"length,omitempty"`
	Seq    int64  `json:"seq,omitempty"`
}

// ContentBlock represents one structured content item inside a Message.
type ContentBlock struct {
	Type         string   `json:"type"` // text | thinking | tool_use | tool_result | image_ref | tools_delta
	Text         string   `json:"text,omitempty"`
	Signature    string   `json:"signature,omitempty"`
	ToolCallID   string   `json:"tool_call_id,omitempty"`
	ToolName     string   `json:"tool_name,omitempty"`
	ToolInput    any      `json:"tool_input,omitempty"`
	ToolInputRaw string   `json:"tool_input_raw,omitempty"`
	IsError      bool     `json:"is_error,omitempty"`
	Content      string   `json:"content,omitempty"`
	MediaType    string   `json:"media_type,omitempty"`
	URL          string   `json:"url,omitempty"`
	DataBytes    int64    `json:"data_bytes,omitempty"`
	DataSHA256   string   `json:"data_sha256,omitempty"`
	ToolsAdded   []string `json:"tools_added,omitempty"`
	ToolsRemoved []string `json:"tools_removed,omitempty"`
}

// LinkedSpan attaches a tool_trace or net_trace record to a message.
type LinkedSpan struct {
	Stream        string     `json:"stream"` // tool | net
	Seq           int64      `json:"seq"`
	TS            *time.Time `json:"ts,omitempty"`
	DurationMS    int64      `json:"duration_ms"`
	ColdStartMS   int64      `json:"cold_start_ms,omitempty"`
	IsEstimated   bool       `json:"is_estimated,omitempty"`
	Synthetic     bool       `json:"-"` // internal: true when synthesized by enrichToolTimings (not a real tool_trace.jsonl invocation)
	Pod           string     `json:"pod,omitempty"`
	Cmd           string     `json:"cmd,omitempty"`
	Args          []string   `json:"args,omitempty"`
	ExitCode      *int       `json:"exit_code,omitempty"`
	TimedOut      bool       `json:"timed_out,omitempty"`
	SelfHealed    bool       `json:"self_healed,omitempty"`
	StdoutPreview string     `json:"stdout_preview,omitempty"`
	StderrPreview string     `json:"stderr_preview,omitempty"`
	Method        string     `json:"method,omitempty"`
	URL           string     `json:"url,omitempty"`
	Domain        string     `json:"domain,omitempty"`
	Query         string     `json:"query,omitempty"`
	Action        string     `json:"action,omitempty"`
	CacheHit      bool       `json:"cache_hit,omitempty"`
	Bytes         int64      `json:"bytes,omitempty"`
}

// ToolDecl describes a declared tool available to the model.
type ToolDecl struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Parameters  any    `json:"parameters,omitempty"`
	CallCount   int    `json:"call_count"`
	ErrorCount  int    `json:"error_count"`
	FirstMsgRef string `json:"first_msg_ref,omitempty"`
}

// ToolActivityStat summarizes runtime activity for one tool name.
type ToolActivityStat struct {
	Name        string   `json:"name"`
	Calls       int      `json:"calls"`
	Errors      int      `json:"errors"`
	Timeouts    int      `json:"timeouts"`
	TotalMS     int64    `json:"total_ms"`
	AvgMS       float64  `json:"avg_ms"`
	ColdStartMS int64    `json:"cold_start_ms"`
	IsEstimated bool     `json:"is_estimated,omitempty"`
	MsgRefs     []string `json:"msg_refs"`
}

// NetSummary aggregates NetDock activity for the trial.
type NetSummary struct {
	Total     int              `json:"total"`
	Allowed   int              `json:"allowed"`
	Blocked   int              `json:"blocked"`
	CacheHits int              `json:"cache_hits"`
	Domains   []NetDomainCount `json:"domains"`
}

type NetDomainCount struct {
	Domain  string `json:"domain"`
	Count   int    `json:"count"`
	Blocked int    `json:"blocked"`
}

// Diagnostic represents one evidence-backed issue detected in a trajectory.
type Diagnostic struct {
	ID           string `json:"id"`
	Severity     string `json:"severity"` // error | warning | info
	Category     string `json:"category"` // tool_error | timeout | net_blocked | api_error | budget | format_error | cache_drop | abandonment
	RuleID       string `json:"rule_id"`
	Title        string `json:"title"`
	Summary      string `json:"summary"`
	MsgRef       string `json:"msg_ref,omitempty"`
	ConvID       string `json:"conv_id,omitempty"`
	Seq          int64  `json:"seq,omitempty"`
	RawJSONPath  string `json:"raw_json_path,omitempty"`
	TriggerValue string `json:"trigger_value,omitempty"`
	Evidence     any    `json:"evidence,omitempty"`
}

// RawTelemetryEvent is the normalized low-level event used by the timeline/Perfetto engine.
type RawTelemetryEvent struct {
	Stream             string
	Seq                int64
	TS                 time.Time
	Turn               int
	MsgRef             string
	ConvID             string
	Label              string
	Model              string
	DurationMS         int64
	QueuedMS           int64
	TTFTMS             int64
	ColdStartMS        int64
	IsEstimated        bool
	InputTokens        int
	OutputTokens       int
	CachedTokens       int
	CacheWriteTokens   int
	CacheWrite1hTokens int
	ReasoningTokens    int
	CostNative         float64
	Currency           string
	StopReason         string
	StatusCode         int
	BudgetTripped      string
	IsError            bool
	TimedOut           bool
	ExitCode           *int
	Pod                string
	Cmd                string
	Domain             string
	URL                string
	Action             string
	CacheHit           bool
	Tools              []string
	Error              string
}

// FileTreeNode is a hierarchical node for the sidebar file/trial browser.
type FileTreeNode struct {
	Name          string          `json:"name"`
	Path          string          `json:"path"`
	Kind          string          `json:"kind"` // dir | file | trial
	TrialID       string          `json:"trial_id,omitempty"`
	DisplayStatus DisplayStatus   `json:"display_status,omitempty"`
	Turns         int             `json:"turns,omitempty"`
	SizeBytes     int64           `json:"size_bytes,omitempty"`
	Children      []*FileTreeNode `json:"children,omitempty"`
}

// TimelineReport is returned by GET /api/v1/trials/{id}/timeline.
type TimelineReport struct {
	TrialID      string           `json:"trial_id"`
	TotalWallMS  int64            `json:"total_wall_ms"`
	Stages       []StageBreakdown `json:"stages"`
	Spans        []TelemetrySpan  `json:"spans"`
	KVCache      []KVCachePoint   `json:"kv_cache"`
	SlowestLLM   []SlowStep       `json:"slowest_llm"`
	SlowestTools []SlowStep       `json:"slowest_tools"`
}

type StageBreakdown struct {
	Key         string  `json:"key"` // queue | ttft | decode | tool_cold_start | tool_exec | net_proxy
	Label       string  `json:"label"`
	MS          int64   `json:"ms"`
	Pct         float64 `json:"pct"`
	IsEstimated bool    `json:"is_estimated,omitempty"`
}

type TelemetrySpan struct {
	ID          string         `json:"id"`
	Lane        string         `json:"lane"`  // llm | tool | net | agent
	Stage       string         `json:"stage"` // queue | ttft | decode | tool_cold_start | tool_exec | net_proxy
	Label       string         `json:"label"`
	StartMS     int64          `json:"start_ms"`
	EndMS       int64          `json:"end_ms"`
	DurationMS  int64          `json:"duration_ms"`
	MsgRef      string         `json:"msg_ref,omitempty"`
	Seq         int64          `json:"seq,omitempty"`
	IsError     bool           `json:"is_error,omitempty"`
	IsEstimated bool           `json:"is_estimated,omitempty"`
	Meta        map[string]any `json:"meta,omitempty"`
}

type KVCachePoint struct {
	Turn             int     `json:"turn"`
	Seq              int64   `json:"seq"`
	ConvID           string  `json:"conv_id,omitempty"`
	MsgRef           string  `json:"msg_ref"`
	InputTokens      int     `json:"input_tokens"`
	CachedTokens     int     `json:"cached_tokens"`
	CacheWriteTokens int     `json:"cache_write_tokens"`
	OutputTokens     int     `json:"output_tokens"`
	CacheHitPct      float64 `json:"cache_hit_pct"`
	HitDropPct       float64 `json:"hit_drop_pct"`
	IsThrashDrop     bool    `json:"is_thrash_drop"`
}

type SlowStep struct {
	Label       string `json:"label"`
	MsgRef      string `json:"msg_ref,omitempty"`
	Seq         int64  `json:"seq,omitempty"`
	DurationMS  int64  `json:"duration_ms"`
	TTFTMS      int64  `json:"ttft_ms,omitempty"`
	QueuedMS    int64  `json:"queued_ms,omitempty"`
	ColdStartMS int64  `json:"cold_start_ms,omitempty"`
	Tokens      int    `json:"tokens,omitempty"`
	IsError     bool   `json:"is_error,omitempty"`
	IsEstimated bool   `json:"is_estimated,omitempty"`
}

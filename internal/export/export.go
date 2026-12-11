package export

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/prismtraj/prismtraj/internal/analytics"
	"github.com/prismtraj/prismtraj/internal/ir"
	"github.com/prismtraj/prismtraj/internal/replay"
	"github.com/prismtraj/prismtraj/internal/timeline"
)

// TrialRow is a flat, analysis-ready row for one trial (ideal for pandas / DuckDB / R).
type TrialRow struct {
	TrialID          string            `json:"trial_id"`
	DatasetID        string            `json:"dataset_id"`
	JobID            string            `json:"job_id"`
	TaskID           string            `json:"task_id"`
	Name             string            `json:"name"`
	GroupKey         string            `json:"group_key"`
	RepeatIndex      int               `json:"repeat_index"`
	Format           string            `json:"format"`
	DisplayStatus    string            `json:"display_status"`
	Passed           *bool             `json:"passed,omitempty"`
	Score            *float64          `json:"score,omitempty"`
	IssueCount       int               `json:"issue_count"`
	Turns            int               `json:"turns"`
	MessageCount     int               `json:"message_count"`
	InputTokens      int               `json:"input_tokens"`
	OutputTokens     int               `json:"output_tokens"`
	CachedTokens     int               `json:"cached_tokens"`
	CacheWriteTokens int               `json:"cache_write_tokens"`
	ReasoningTokens  int               `json:"reasoning_tokens"`
	CacheHitRate     float64           `json:"cache_hit_rate"`
	CostNative       float64           `json:"cost_native"`
	Currency         string            `json:"currency"`
	WallMS           int64             `json:"wall_ms"`
	QueuedMS         int64             `json:"queued_ms"`
	AvgTTFTMS        float64           `json:"avg_ttft_ms"`
	TPS              float64           `json:"tps"`
	ToolCalls        int               `json:"tool_calls"`
	ToolErrors       int               `json:"tool_errors"`
	ToolTimeouts     int               `json:"tool_timeouts"`
	TotalColdStartMS int64             `json:"total_cold_start_ms"`
	NetRequests      int               `json:"net_requests"`
	NetBlocked       int               `json:"net_blocked"`
	NetCacheHits     int               `json:"net_cache_hits"`
	Axes             map[string]string `json:"axes"`
	StartedAt        string            `json:"started_at,omitempty"`
	FinishedAt       string            `json:"finished_at,omitempty"`
}

// TurnRow captures per-LLM-turn latency, token, and KV Cache dynamics.
type TurnRow struct {
	TrialID          string   `json:"trial_id"`
	DatasetID        string   `json:"dataset_id"`
	TaskID           string   `json:"task_id"`
	ConvID           string   `json:"conv_id"`
	MsgRef           string   `json:"msg_ref"`
	Turn             int      `json:"turn"`
	Seq              int64    `json:"seq"`
	TS               string   `json:"ts,omitempty"`
	Model            string   `json:"model,omitempty"`
	DurationMS       int64    `json:"duration_ms"`
	TTFTMS           int64    `json:"ttft_ms"`
	QueuedMS         int64    `json:"queued_ms"`
	InputTokens      int      `json:"input_tokens"`
	OutputTokens     int      `json:"output_tokens"`
	CachedTokens     int      `json:"cached_tokens"`
	CacheWriteTokens int      `json:"cache_write_tokens"`
	ReasoningTokens  int      `json:"reasoning_tokens"`
	CacheHitPct      float64  `json:"cache_hit_pct"`
	HitDropPct       float64  `json:"hit_drop_pct"`
	IsThrashDrop     bool     `json:"is_thrash_drop"`
	CostNative       float64  `json:"cost_native"`
	StatusCode       int      `json:"status_code,omitempty"`
	StopReason       string   `json:"stop_reason,omitempty"`
	IsError          bool     `json:"is_error"`
	ToolsCalled      []string `json:"tools_called,omitempty"`
}

// ToolCallRow captures one normalized tool invocation (real tool_trace span or LLM tool_use).
type ToolCallRow struct {
	TrialID     string `json:"trial_id"`
	DatasetID   string `json:"dataset_id"`
	TaskID      string `json:"task_id"`
	ConvID      string `json:"conv_id"`
	MsgRef      string `json:"msg_ref"`
	Turn        int    `json:"turn,omitempty"`
	Seq         int64  `json:"seq,omitempty"`
	TS          string `json:"ts,omitempty"`
	Source      string `json:"source"` // tool_trace | llm_tool_use
	ToolName    string `json:"tool_name"`
	Pod         string `json:"pod,omitempty"`
	DurationMS  int64  `json:"duration_ms"`
	ColdStartMS int64  `json:"cold_start_ms,omitempty"`
	IsEstimated bool   `json:"is_estimated,omitempty"`
	IsError     bool   `json:"is_error"`
	TimedOut    bool   `json:"timed_out,omitempty"`
	SelfHealed  bool   `json:"self_healed,omitempty"`
	ExitCode    *int   `json:"exit_code,omitempty"`
	Preview     string `json:"preview,omitempty"`
}

// NetRequestRow captures one NetDock proxy audit record.
type NetRequestRow struct {
	TrialID    string `json:"trial_id"`
	DatasetID  string `json:"dataset_id"`
	TaskID     string `json:"task_id"`
	ConvID     string `json:"conv_id"`
	MsgRef     string `json:"msg_ref"`
	Turn       int    `json:"turn,omitempty"`
	Seq        int64  `json:"seq,omitempty"`
	TS         string `json:"ts,omitempty"`
	Method     string `json:"method,omitempty"`
	Domain     string `json:"domain"`
	URL        string `json:"url,omitempty"`
	Action     string `json:"action"`
	Blocked    bool   `json:"blocked"`
	CacheHit   bool   `json:"cache_hit"`
	DurationMS int64  `json:"duration_ms"`
	Bytes      int64  `json:"bytes"`
}

// FileChangeRow summarizes one file's net activity/mutation within a trial.
type FileChangeRow struct {
	TrialID        string `json:"trial_id"`
	DatasetID      string `json:"dataset_id"`
	TaskID         string `json:"task_id"`
	Path           string `json:"path"`
	Status         string `json:"status"`
	Provenance     string `json:"provenance"`
	Confidence     string `json:"confidence"`
	VerifiedStatus string `json:"verified_status"`
	ReadCount      int    `json:"read_count"`
	EditCount      int    `json:"edit_count"`
	Additions      int    `json:"additions"`
	Deletions      int    `json:"deletions"`
	FirstMsgRef    string `json:"first_msg_ref"`
	LastMsgRef     string `json:"last_msg_ref"`
}

// DiagnosticRow captures one evidence-backed diagnostic issue.
type DiagnosticRow struct {
	TrialID      string `json:"trial_id"`
	DatasetID    string `json:"dataset_id"`
	TaskID       string `json:"task_id"`
	Severity     string `json:"severity"`
	Category     string `json:"category"`
	RuleID       string `json:"rule_id"`
	Title        string `json:"title"`
	Summary      string `json:"summary"`
	ConvID       string `json:"conv_id,omitempty"`
	MsgRef       string `json:"msg_ref,omitempty"`
	Seq          int64  `json:"seq,omitempty"`
	TriggerValue string `json:"trigger_value,omitempty"`
}

// ShellCommandRow captures one normalized AST-extracted shell command occurrence.
type ShellCommandRow struct {
	TrialID     string `json:"trial_id"`
	DatasetID   string `json:"dataset_id"`
	TaskID      string `json:"task_id"`
	ConvID      string `json:"conv_id"`
	MsgRef      string `json:"msg_ref"`
	Turn        int    `json:"turn,omitempty"`
	Seq         int64  `json:"seq,omitempty"`
	TS          string `json:"ts,omitempty"`
	ShellTool   string `json:"shell_tool"`
	Command     string `json:"command"`
	BaseCommand string `json:"base_command"`
	IsGlue      bool   `json:"is_glue"`
	IsError     bool   `json:"is_error"`
	Preview     string `json:"preview,omitempty"`
}

// Tables holds all 7 normalized analytical tables ready for JSONL, CSV, or ZIP export.
type Tables struct {
	Trials        []TrialRow
	Turns         []TurnRow
	ToolCalls     []ToolCallRow
	ShellCommands []ShellCommandRow
	NetRequests   []NetRequestRow
	FileChanges   []FileChangeRow
	Diagnostics   []DiagnosticRow
	AxisColumns   []string // sorted distinct axis keys across Trials (for CSV expansion)
}

// ExportManifest describes the exported bundle so agents/scripts can discover schemas immediately.
type ExportManifest struct {
	SchemaVersion string         `json:"schema_version"`
	GeneratedAt   string         `json:"generated_at"`
	Format        string         `json:"format"`
	AxisColumns   []string       `json:"axis_columns"`
	RowCounts     map[string]int `json:"row_counts"`
	Files         []string       `json:"files"`
}

// BuildTables projects TrialRecords into normalized flat analytical tables.
// timelines and changes maps are optional caches; missing entries are computed on demand.
func BuildTables(
	records []*ir.TrialRecord,
	timelines map[string]*ir.TimelineReport,
	changes map[string]*replay.ChangesReport,
) *Tables {
	t := &Tables{
		Trials:        make([]TrialRow, 0, len(records)),
		Turns:         []TurnRow{},
		ToolCalls:     []ToolCallRow{},
		ShellCommands: []ShellCommandRow{},
		NetRequests:   []NetRequestRow{},
		FileChanges:   []FileChangeRow{},
		Diagnostics:   []DiagnosticRow{},
	}

	axisSet := map[string]bool{}
	for _, rec := range records {
		if rec == nil || rec.IR == nil {
			continue
		}
		sum := rec.IR.Summary
		for k := range sum.Axes {
			if k != "" {
				axisSet[k] = true
			}
		}

		// Compute total tool calls/errors accurately from ToolStats when available.
		toolCalls := sum.Metrics.ToolCalls
		toolErrors := sum.Metrics.ToolErrors
		toolTimeouts := sum.Metrics.ToolTimeouts
		if len(rec.IR.ToolStats) > 0 {
			tc, te, tto := 0, 0, 0
			for _, st := range rec.IR.ToolStats {
				tc += st.Calls
				te += st.Errors
				tto += st.Timeouts
			}
			toolCalls = tc
			toolErrors = te
			toolTimeouts = tto
		}

		trRow := TrialRow{
			TrialID:          sum.ID,
			DatasetID:        sum.DatasetID,
			JobID:            sum.JobID,
			TaskID:           sum.TaskID,
			Name:             sum.Name,
			GroupKey:         sum.GroupKey,
			RepeatIndex:      sum.RepeatIndex,
			Format:           string(sum.Format),
			DisplayStatus:    string(sum.DisplayStatus),
			Passed:           sum.Passed,
			Score:            sum.Score,
			IssueCount:       sum.IssueCount,
			Turns:            sum.Metrics.Turns,
			MessageCount:     sum.Metrics.MessageCount,
			InputTokens:      sum.Metrics.InputTokens,
			OutputTokens:     sum.Metrics.OutputTokens,
			CachedTokens:     sum.Metrics.CachedTokens,
			CacheWriteTokens: sum.Metrics.CacheWriteTokens,
			ReasoningTokens:  sum.Metrics.ReasoningTokens,
			CacheHitRate:     sum.Metrics.CacheHitRate,
			CostNative:       sum.Metrics.CostNative,
			Currency:         sum.Metrics.Currency,
			WallMS:           sum.Metrics.WallMS,
			QueuedMS:         sum.Metrics.QueuedMS,
			AvgTTFTMS:        sum.Metrics.AvgTTFTMS,
			TPS:              sum.Metrics.TPS,
			ToolCalls:        toolCalls,
			ToolErrors:       toolErrors,
			ToolTimeouts:     toolTimeouts,
			TotalColdStartMS: sum.Metrics.TotalColdStartMS,
			NetRequests:      sum.Metrics.NetRequests,
			NetBlocked:       sum.Metrics.NetBlocked,
			NetCacheHits:     sum.Metrics.NetCacheHits,
			Axes:             sum.Axes,
		}
		if sum.StartedAt != nil {
			trRow.StartedAt = sum.StartedAt.UTC().Format(time.RFC3339Nano)
		}
		if sum.FinishedAt != nil {
			trRow.FinishedAt = sum.FinishedAt.UTC().Format(time.RFC3339Nano)
		}
		t.Trials = append(t.Trials, trRow)

		// 2. Turns (joined with KV cache metrics from TimelineReport)
		var tl *ir.TimelineReport
		if timelines != nil {
			tl = timelines[sum.ID]
		}
		if tl == nil {
			tl = timeline.BuildReport(rec)
		}
		kvBySeq := map[int64]ir.KVCachePoint{}
		for _, pt := range tl.KVCache {
			kvBySeq[pt.Seq] = pt
		}
		for _, ev := range rec.RawSpans {
			if ev.Stream != "llm" {
				continue
			}
			kv := kvBySeq[ev.Seq]
			tsStr := ""
			if !ev.TS.IsZero() {
				tsStr = ev.TS.UTC().Format(time.RFC3339Nano)
			}
			t.Turns = append(t.Turns, TurnRow{
				TrialID:          sum.ID,
				DatasetID:        sum.DatasetID,
				TaskID:           sum.TaskID,
				ConvID:           ev.ConvID,
				MsgRef:           ev.MsgRef,
				Turn:             ev.Turn,
				Seq:              ev.Seq,
				TS:               tsStr,
				Model:            ev.Model,
				DurationMS:       ev.DurationMS,
				TTFTMS:           ev.TTFTMS,
				QueuedMS:         ev.QueuedMS,
				InputTokens:      ev.InputTokens,
				OutputTokens:     ev.OutputTokens,
				CachedTokens:     ev.CachedTokens,
				CacheWriteTokens: ev.CacheWriteTokens,
				ReasoningTokens:  ev.ReasoningTokens,
				CacheHitPct:      kv.CacheHitPct,
				HitDropPct:       kv.HitDropPct,
				IsThrashDrop:     kv.IsThrashDrop,
				CostNative:       ev.CostNative,
				StatusCode:       ev.StatusCode,
				StopReason:       ev.StopReason,
				IsError:          ev.IsError,
				ToolsCalled:      ev.Tools,
			})
		}

		// 3. Tool calls & NetDock requests
		callIDErr := map[string]bool{}
		for _, conv := range rec.IR.Conversations {
			for _, seg := range conv.Segments {
				for _, msg := range seg.Messages {
					for _, b := range msg.Blocks {
						if b.Type == "tool_result" && b.ToolCallID != "" && b.IsError {
							callIDErr[b.ToolCallID] = true
						}
					}
				}
			}
		}

		for _, conv := range rec.IR.Conversations {
			for _, seg := range conv.Segments {
				for _, msg := range seg.Messages {
					msgTS := ""
					if msg.TS != nil {
						msgTS = msg.TS.UTC().Format(time.RFC3339Nano)
					}
					for _, b := range msg.Blocks {
						if b.Type != "tool_use" {
							continue
						}
						isErr := callIDErr[b.ToolCallID]
						t.ToolCalls = append(t.ToolCalls, ToolCallRow{
							TrialID:   sum.ID,
							DatasetID: sum.DatasetID,
							TaskID:    sum.TaskID,
							ConvID:    conv.ID,
							MsgRef:    msg.Ref,
							Turn:      msg.Turn,
							Seq:       msg.Seq,
							TS:        msgTS,
							Source:    "llm_tool_use",
							ToolName:  b.ToolName,
							IsError:   isErr,
							Preview:   compactToolPreview(b.ToolInput, b.ToolInputRaw),
						})
						if analytics.IsShellToolName(b.ToolName) {
							cmdStr := analytics.ExtractShellCommand(b.ToolInput, b.ToolInputRaw)
							if cmdStr != "" {
								parsed := analytics.ParseShellCommands(cmdStr)
								preview := truncateRunes(cmdStr, 140)
								for _, sc := range parsed.Commands {
									t.ShellCommands = append(t.ShellCommands, ShellCommandRow{
										TrialID:     sum.ID,
										DatasetID:   sum.DatasetID,
										TaskID:      sum.TaskID,
										ConvID:      conv.ID,
										MsgRef:      msg.Ref,
										Turn:        msg.Turn,
										Seq:         msg.Seq,
										TS:          msgTS,
										ShellTool:   b.ToolName,
										Command:     sc.Command,
										BaseCommand: sc.BaseCommand,
										IsGlue:      sc.IsGlue,
										IsError:     isErr,
										Preview:     preview,
									})
								}
							}
						}
					}
					for _, sp := range msg.LinkedSpans {
						spTS := msgTS
						if sp.TS != nil {
							spTS = sp.TS.UTC().Format(time.RFC3339Nano)
						}
						switch sp.Stream {
						case "tool":
							if sp.Synthetic {
								continue
							}
							name := sp.Cmd
							if sp.Pod != "" && sp.Cmd != "" {
								name = sp.Pod + ":" + sp.Cmd
							} else if name == "" {
								name = sp.Pod
							}
							isTimeout := sp.TimedOut || (sp.ExitCode != nil && *sp.ExitCode == 124)
							isErr := isTimeout || (sp.ExitCode != nil && *sp.ExitCode != 0)
							preview := strings.TrimSpace(sp.Cmd + " " + strings.Join(sp.Args, " "))
							t.ToolCalls = append(t.ToolCalls, ToolCallRow{
								TrialID:     sum.ID,
								DatasetID:   sum.DatasetID,
								TaskID:      sum.TaskID,
								ConvID:      conv.ID,
								MsgRef:      msg.Ref,
								Turn:        msg.Turn,
								Seq:         sp.Seq,
								TS:          spTS,
								Source:      "tool_trace",
								ToolName:    name,
								Pod:         sp.Pod,
								DurationMS:  sp.DurationMS,
								ColdStartMS: sp.ColdStartMS,
								IsEstimated: sp.IsEstimated,
								IsError:     isErr,
								TimedOut:    isTimeout,
								SelfHealed:  sp.SelfHealed,
								ExitCode:    sp.ExitCode,
								Preview:     truncateRunes(preview, 140),
							})
						case "net":
							blocked := isNetBlocked(sp.Action)
							cacheHit := sp.CacheHit || strings.EqualFold(sp.Action, "cache_hit")
							t.NetRequests = append(t.NetRequests, NetRequestRow{
								TrialID:    sum.ID,
								DatasetID:  sum.DatasetID,
								TaskID:     sum.TaskID,
								ConvID:     conv.ID,
								MsgRef:     msg.Ref,
								Turn:       msg.Turn,
								Seq:        sp.Seq,
								TS:         spTS,
								Method:     sp.Method,
								Domain:     sp.Domain,
								URL:        sp.URL,
								Action:     sp.Action,
								Blocked:    blocked,
								CacheHit:   cacheHit,
								DurationMS: sp.DurationMS,
								Bytes:      sp.Bytes,
							})
						}
					}
				}
			}
		}

		// 4. File changes
		var ch *replay.ChangesReport
		if changes != nil {
			ch = changes[sum.ID]
		}
		if ch == nil {
			ch = replay.BuildChangesReport(rec)
		}
		for _, f := range ch.Files {
			t.FileChanges = append(t.FileChanges, FileChangeRow{
				TrialID:        sum.ID,
				DatasetID:      sum.DatasetID,
				TaskID:         sum.TaskID,
				Path:           f.Path,
				Status:         f.Status,
				Provenance:     f.Provenance,
				Confidence:     f.Confidence,
				VerifiedStatus: f.VerifiedStatus,
				ReadCount:      f.ReadCount,
				EditCount:      f.EditCount,
				Additions:      f.Additions,
				Deletions:      f.Deletions,
				FirstMsgRef:    f.FirstMsgRef,
				LastMsgRef:     f.LastMsgRef,
			})
		}

		// 5. Diagnostics
		for _, d := range rec.IR.Diagnostics {
			t.Diagnostics = append(t.Diagnostics, DiagnosticRow{
				TrialID:      sum.ID,
				DatasetID:    sum.DatasetID,
				TaskID:       sum.TaskID,
				Severity:     d.Severity,
				Category:     d.Category,
				RuleID:       d.RuleID,
				Title:        d.Title,
				Summary:      d.Summary,
				ConvID:       d.ConvID,
				MsgRef:       d.MsgRef,
				Seq:          d.Seq,
				TriggerValue: d.TriggerValue,
			})
		}
	}

	axes := make([]string, 0, len(axisSet))
	for k := range axisSet {
		axes = append(axes, k)
	}
	sort.Strings(axes)
	t.AxisColumns = axes
	return t
}

// WriteDirectory writes all tables to outDir in "jsonl" (default) or "csv" format along with manifest.json.
func (t *Tables) WriteDirectory(outDir, format string) (*ExportManifest, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "jsonl"
	}
	if format != "jsonl" && format != "csv" {
		return nil, fmt.Errorf("unsupported directory export format %q (use jsonl or csv)", format)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("create export dir %q: %w", outDir, err)
	}

	files := []string{}
	writeFile := func(name string, fn func(w io.Writer) error) error {
		p := filepath.Join(outDir, name)
		f, err := os.Create(p)
		if err != nil {
			return err
		}
		bw := bufio.NewWriterSize(f, 64*1024)
		if err := fn(bw); err != nil {
			_ = f.Close()
			return err
		}
		if err := bw.Flush(); err != nil {
			_ = f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		files = append(files, name)
		return nil
	}

	if format == "csv" {
		if err := writeFile("trials.csv", t.WriteTrialsCSV); err != nil {
			return nil, err
		}
		if err := writeFile("turns.csv", t.WriteTurnsCSV); err != nil {
			return nil, err
		}
		if err := writeFile("tool_calls.csv", t.WriteToolCallsCSV); err != nil {
			return nil, err
		}
		if err := writeFile("shell_commands.csv", t.WriteShellCommandsCSV); err != nil {
			return nil, err
		}
		if err := writeFile("net_requests.csv", t.WriteNetRequestsCSV); err != nil {
			return nil, err
		}
		if err := writeFile("file_changes.csv", t.WriteFileChangesCSV); err != nil {
			return nil, err
		}
		if err := writeFile("diagnostics.csv", t.WriteDiagnosticsCSV); err != nil {
			return nil, err
		}
	} else {
		if err := writeFile("trials.jsonl", func(w io.Writer) error { return writeJSONL(w, t.Trials) }); err != nil {
			return nil, err
		}
		if err := writeFile("trials.csv", t.WriteTrialsCSV); err != nil {
			return nil, err
		}
		if err := writeFile("turns.jsonl", func(w io.Writer) error { return writeJSONL(w, t.Turns) }); err != nil {
			return nil, err
		}
		if err := writeFile("tool_calls.jsonl", func(w io.Writer) error { return writeJSONL(w, t.ToolCalls) }); err != nil {
			return nil, err
		}
		if err := writeFile("shell_commands.jsonl", func(w io.Writer) error { return writeJSONL(w, t.ShellCommands) }); err != nil {
			return nil, err
		}
		if err := writeFile("net_requests.jsonl", func(w io.Writer) error { return writeJSONL(w, t.NetRequests) }); err != nil {
			return nil, err
		}
		if err := writeFile("file_changes.jsonl", func(w io.Writer) error { return writeJSONL(w, t.FileChanges) }); err != nil {
			return nil, err
		}
		if err := writeFile("diagnostics.jsonl", func(w io.Writer) error { return writeJSONL(w, t.Diagnostics) }); err != nil {
			return nil, err
		}
	}

	manifest := t.makeManifest(format, append(files, "manifest.json"))
	if err := writeFile("manifest.json", func(w io.Writer) error {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(manifest)
	}); err != nil {
		return nil, err
	}
	return manifest, nil
}

// WriteZip streams a complete analysis bundle (.zip) containing manifest.json, trials.csv, and all 7 .jsonl tables.
func (t *Tables) WriteZip(w io.Writer) error {
	zw := zip.NewWriter(w)
	add := func(name string, fn func(w io.Writer) error) error {
		ew, err := zw.Create(name)
		if err != nil {
			return err
		}
		return fn(ew)
	}

	files := []string{
		"manifest.json",
		"trials.csv",
		"trials.jsonl",
		"turns.jsonl",
		"tool_calls.jsonl",
		"shell_commands.jsonl",
		"net_requests.jsonl",
		"file_changes.jsonl",
		"diagnostics.jsonl",
	}
	manifest := t.makeManifest("zip", files)

	if err := add("manifest.json", func(w io.Writer) error {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(manifest)
	}); err != nil {
		return err
	}
	if err := add("trials.csv", t.WriteTrialsCSV); err != nil {
		return err
	}
	if err := add("trials.jsonl", func(w io.Writer) error { return writeJSONL(w, t.Trials) }); err != nil {
		return err
	}
	if err := add("turns.jsonl", func(w io.Writer) error { return writeJSONL(w, t.Turns) }); err != nil {
		return err
	}
	if err := add("tool_calls.jsonl", func(w io.Writer) error { return writeJSONL(w, t.ToolCalls) }); err != nil {
		return err
	}
	if err := add("shell_commands.jsonl", func(w io.Writer) error { return writeJSONL(w, t.ShellCommands) }); err != nil {
		return err
	}
	if err := add("net_requests.jsonl", func(w io.Writer) error { return writeJSONL(w, t.NetRequests) }); err != nil {
		return err
	}
	if err := add("file_changes.jsonl", func(w io.Writer) error { return writeJSONL(w, t.FileChanges) }); err != nil {
		return err
	}
	if err := add("diagnostics.jsonl", func(w io.Writer) error { return writeJSONL(w, t.Diagnostics) }); err != nil {
		return err
	}
	return zw.Close()
}

// WriteSingleTable writes one named table ("trials", "turns", "tool_calls", "shell_commands", "net_requests", "file_changes", "diagnostics")
// in either "jsonl" or "csv" format.
func (t *Tables) WriteSingleTable(w io.Writer, table, format string) error {
	table = strings.ToLower(strings.TrimSpace(table))
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "jsonl"
	}
	switch table {
	case "trials":
		if format == "csv" {
			return t.WriteTrialsCSV(w)
		}
		return writeJSONL(w, t.Trials)
	case "turns":
		if format == "csv" {
			return t.WriteTurnsCSV(w)
		}
		return writeJSONL(w, t.Turns)
	case "tool_calls":
		if format == "csv" {
			return t.WriteToolCallsCSV(w)
		}
		return writeJSONL(w, t.ToolCalls)
	case "shell_commands":
		if format == "csv" {
			return t.WriteShellCommandsCSV(w)
		}
		return writeJSONL(w, t.ShellCommands)
	case "net_requests":
		if format == "csv" {
			return t.WriteNetRequestsCSV(w)
		}
		return writeJSONL(w, t.NetRequests)
	case "file_changes":
		if format == "csv" {
			return t.WriteFileChangesCSV(w)
		}
		return writeJSONL(w, t.FileChanges)
	case "diagnostics":
		if format == "csv" {
			return t.WriteDiagnosticsCSV(w)
		}
		return writeJSONL(w, t.Diagnostics)
	default:
		return fmt.Errorf("unknown table %q (supported: trials, turns, tool_calls, shell_commands, net_requests, file_changes, diagnostics)", table)
	}
}

func (t *Tables) makeManifest(format string, files []string) *ExportManifest {
	return &ExportManifest{
		SchemaVersion: "prismtraj.export.v1",
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
		Format:        format,
		AxisColumns:   t.AxisColumns,
		RowCounts: map[string]int{
			"trials":         len(t.Trials),
			"turns":          len(t.Turns),
			"tool_calls":     len(t.ToolCalls),
			"shell_commands": len(t.ShellCommands),
			"net_requests":   len(t.NetRequests),
			"file_changes":   len(t.FileChanges),
			"diagnostics":    len(t.Diagnostics),
		},
		Files: files,
	}
}

func writeJSONL[T any](w io.Writer, rows []T) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, r := range rows {
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	return nil
}

func (t *Tables) WriteTrialsCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	header := []string{
		"trial_id", "dataset_id", "job_id", "task_id", "name", "group_key", "repeat_index",
		"format", "display_status", "passed", "score", "issue_count",
		"turns", "message_count", "input_tokens", "output_tokens", "cached_tokens",
		"cache_write_tokens", "reasoning_tokens", "cache_hit_rate", "cost_native", "currency",
		"wall_ms", "queued_ms", "avg_ttft_ms", "tps",
		"tool_calls", "tool_errors", "tool_timeouts", "total_cold_start_ms",
		"net_requests", "net_blocked", "net_cache_hits", "started_at", "finished_at",
	}
	for _, ax := range t.AxisColumns {
		header = append(header, "axis_"+ax)
	}
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, r := range t.Trials {
		passedStr := ""
		if r.Passed != nil {
			passedStr = strconv.FormatBool(*r.Passed)
		}
		scoreStr := ""
		if r.Score != nil {
			scoreStr = strconv.FormatFloat(*r.Score, 'f', -1, 64)
		}
		rec := []string{
			r.TrialID, r.DatasetID, r.JobID, r.TaskID, r.Name, r.GroupKey, strconv.Itoa(r.RepeatIndex),
			r.Format, r.DisplayStatus, passedStr, scoreStr, strconv.Itoa(r.IssueCount),
			strconv.Itoa(r.Turns), strconv.Itoa(r.MessageCount), strconv.Itoa(r.InputTokens),
			strconv.Itoa(r.OutputTokens), strconv.Itoa(r.CachedTokens), strconv.Itoa(r.CacheWriteTokens),
			strconv.Itoa(r.ReasoningTokens), strconv.FormatFloat(r.CacheHitRate, 'f', 4, 64),
			strconv.FormatFloat(r.CostNative, 'f', 6, 64), r.Currency,
			strconv.FormatInt(r.WallMS, 10), strconv.FormatInt(r.QueuedMS, 10),
			strconv.FormatFloat(r.AvgTTFTMS, 'f', 2, 64), strconv.FormatFloat(r.TPS, 'f', 2, 64),
			strconv.Itoa(r.ToolCalls), strconv.Itoa(r.ToolErrors), strconv.Itoa(r.ToolTimeouts),
			strconv.FormatInt(r.TotalColdStartMS, 10), strconv.Itoa(r.NetRequests),
			strconv.Itoa(r.NetBlocked), strconv.Itoa(r.NetCacheHits), r.StartedAt, r.FinishedAt,
		}
		for _, ax := range t.AxisColumns {
			rec = append(rec, r.Axes[ax])
		}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func (t *Tables) WriteTurnsCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{
		"trial_id", "dataset_id", "task_id", "conv_id", "msg_ref", "turn", "seq", "ts", "model",
		"duration_ms", "ttft_ms", "queued_ms", "input_tokens", "output_tokens", "cached_tokens",
		"cache_write_tokens", "reasoning_tokens", "cache_hit_pct", "hit_drop_pct", "is_thrash_drop",
		"cost_native", "status_code", "stop_reason", "is_error", "tools_called",
	}); err != nil {
		return err
	}
	for _, r := range t.Turns {
		if err := cw.Write([]string{
			r.TrialID, r.DatasetID, r.TaskID, r.ConvID, r.MsgRef, strconv.Itoa(r.Turn), strconv.FormatInt(r.Seq, 10),
			r.TS, r.Model, strconv.FormatInt(r.DurationMS, 10), strconv.FormatInt(r.TTFTMS, 10),
			strconv.FormatInt(r.QueuedMS, 10), strconv.Itoa(r.InputTokens), strconv.Itoa(r.OutputTokens),
			strconv.Itoa(r.CachedTokens), strconv.Itoa(r.CacheWriteTokens), strconv.Itoa(r.ReasoningTokens),
			strconv.FormatFloat(r.CacheHitPct, 'f', 2, 64), strconv.FormatFloat(r.HitDropPct, 'f', 2, 64),
			strconv.FormatBool(r.IsThrashDrop), strconv.FormatFloat(r.CostNative, 'f', 6, 64),
			strconv.Itoa(r.StatusCode), r.StopReason, strconv.FormatBool(r.IsError), strings.Join(r.ToolsCalled, "|"),
		}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func (t *Tables) WriteToolCallsCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{
		"trial_id", "dataset_id", "task_id", "conv_id", "msg_ref", "turn", "seq", "ts",
		"source", "tool_name", "pod", "duration_ms", "cold_start_ms", "is_estimated",
		"is_error", "timed_out", "self_healed", "exit_code", "preview",
	}); err != nil {
		return err
	}
	for _, r := range t.ToolCalls {
		ec := ""
		if r.ExitCode != nil {
			ec = strconv.Itoa(*r.ExitCode)
		}
		if err := cw.Write([]string{
			r.TrialID, r.DatasetID, r.TaskID, r.ConvID, r.MsgRef, strconv.Itoa(r.Turn),
			strconv.FormatInt(r.Seq, 10), r.TS, r.Source, r.ToolName, r.Pod,
			strconv.FormatInt(r.DurationMS, 10), strconv.FormatInt(r.ColdStartMS, 10),
			strconv.FormatBool(r.IsEstimated), strconv.FormatBool(r.IsError),
			strconv.FormatBool(r.TimedOut), strconv.FormatBool(r.SelfHealed), ec, r.Preview,
		}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func (t *Tables) WriteShellCommandsCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{
		"trial_id", "dataset_id", "task_id", "conv_id", "msg_ref", "turn", "seq", "ts",
		"shell_tool", "command", "base_command", "is_glue", "is_error", "preview",
	}); err != nil {
		return err
	}
	for _, r := range t.ShellCommands {
		if err := cw.Write([]string{
			r.TrialID, r.DatasetID, r.TaskID, r.ConvID, r.MsgRef, strconv.Itoa(r.Turn),
			strconv.FormatInt(r.Seq, 10), r.TS, r.ShellTool, r.Command, r.BaseCommand,
			strconv.FormatBool(r.IsGlue), strconv.FormatBool(r.IsError), r.Preview,
		}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func (t *Tables) WriteNetRequestsCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{
		"trial_id", "dataset_id", "task_id", "conv_id", "msg_ref", "turn", "seq", "ts",
		"method", "domain", "url", "action", "blocked", "cache_hit", "duration_ms", "bytes",
	}); err != nil {
		return err
	}
	for _, r := range t.NetRequests {
		if err := cw.Write([]string{
			r.TrialID, r.DatasetID, r.TaskID, r.ConvID, r.MsgRef, strconv.Itoa(r.Turn),
			strconv.FormatInt(r.Seq, 10), r.TS, r.Method, r.Domain, r.URL, r.Action,
			strconv.FormatBool(r.Blocked), strconv.FormatBool(r.CacheHit),
			strconv.FormatInt(r.DurationMS, 10), strconv.FormatInt(r.Bytes, 10),
		}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func (t *Tables) WriteFileChangesCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{
		"trial_id", "dataset_id", "task_id", "path", "status", "provenance", "confidence",
		"verified_status", "read_count", "edit_count", "additions", "deletions", "first_msg_ref", "last_msg_ref",
	}); err != nil {
		return err
	}
	for _, r := range t.FileChanges {
		if err := cw.Write([]string{
			r.TrialID, r.DatasetID, r.TaskID, r.Path, r.Status, r.Provenance, r.Confidence,
			r.VerifiedStatus, strconv.Itoa(r.ReadCount), strconv.Itoa(r.EditCount),
			strconv.Itoa(r.Additions), strconv.Itoa(r.Deletions), r.FirstMsgRef, r.LastMsgRef,
		}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func (t *Tables) WriteDiagnosticsCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{
		"trial_id", "dataset_id", "task_id", "severity", "category", "rule_id",
		"title", "summary", "conv_id", "msg_ref", "seq", "trigger_value",
	}); err != nil {
		return err
	}
	for _, r := range t.Diagnostics {
		if err := cw.Write([]string{
			r.TrialID, r.DatasetID, r.TaskID, r.Severity, r.Category, r.RuleID,
			r.Title, r.Summary, r.ConvID, r.MsgRef, strconv.FormatInt(r.Seq, 10), r.TriggerValue,
		}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// ZipBytes is a convenience helper returning the zip archive in memory.
func (t *Tables) ZipBytes() ([]byte, error) {
	var buf bytes.Buffer
	if err := t.WriteZip(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func isNetBlocked(action string) bool {
	a := strings.ToLower(strings.TrimSpace(action))
	return a == "domain_blocked" || a == "time_cutoff_filtered" || a == "content_guard_silenced" ||
		strings.Contains(a, "block") || strings.Contains(a, "silenced") || strings.Contains(a, "deny")
}

func compactToolPreview(input any, raw string) string {
	if m, ok := input.(map[string]any); ok {
		for _, k := range []string{"command", "cmd", "file_path", "path", "pattern", "query", "url"} {
			if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
				return truncateRunes(s, 140)
			}
		}
	}
	return truncateRunes(raw, 140)
}

func truncateRunes(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", " "), "\n", " "))
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

package export

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prismtraj/prismtraj/internal/ir"
)

func TestBuildTablesAndExportFormats(t *testing.T) {
	passed := true
	score := 1.0
	exit1 := 1
	rec := &ir.TrialRecord{
		IR: &ir.TrialIR{
			Summary: ir.TrialSummary{
				ID:            "tr_exp_1",
				DatasetID:     "ds_exp",
				JobID:         "job_exp",
				TaskID:        "task_1",
				Name:          "task_1 / gpt-4.1",
				DisplayStatus: ir.StatusPassed,
				Passed:        &passed,
				Score:         &score,
				Axes:          map[string]string{"model": "gpt-4.1", "harness": "claude-code"},
				Metrics:       ir.TrialMetrics{Turns: 1, InputTokens: 1000, OutputTokens: 100, CostNative: 0.01, Currency: "USD"},
			},
			ToolStats: []ir.ToolActivityStat{
				{Name: "Bash", Calls: 1, Errors: 0},
				{Name: "pwn:python3", Calls: 1, Errors: 1},
			},
			Conversations: []ir.Conversation{
				{
					ID:     "main",
					IsMain: true,
					Segments: []ir.Segment{
						{
							Messages: []ir.Message{
								{
									Ref:  "m/0/1",
									Turn: 1,
									Seq:  1,
									Role: "assistant",
									Blocks: []ir.ContentBlock{
										{Type: "tool_use", ToolCallID: "c1", ToolName: "Bash", ToolInput: map[string]any{"command": "cd /app && python3 -m pytest test.py | head -20"}},
									},
									LinkedSpans: []ir.LinkedSpan{
										{Stream: "tool", Seq: 1, Pod: "pwn", Cmd: "python3", Args: []string{"test.py"}, DurationMS: 120, ExitCode: &exit1},
										{Stream: "net", Seq: 2, Method: "GET", Domain: "pypi.org", URL: "https://pypi.org/simple/", Action: "domain_blocked", DurationMS: 4},
									},
								},
							},
						},
					},
				},
			},
			Diagnostics: []ir.Diagnostic{
				{ID: "d1", Severity: "error", Category: "net_blocked", RuleID: "NET_BLOCKED", Title: "Blocked pypi.org", MsgRef: "m/0/1"},
			},
		},
		RawSpans: []ir.RawTelemetryEvent{
			{Stream: "llm", Seq: 1, Turn: 1, ConvID: "main", MsgRef: "m/0/1", Model: "gpt-4.1", DurationMS: 500, InputTokens: 1000, OutputTokens: 100, CachedTokens: 600},
		},
	}

	tables := BuildTables([]*ir.TrialRecord{rec}, nil, nil)
	if len(tables.Trials) != 1 || len(tables.Turns) != 1 || len(tables.ToolCalls) != 2 || len(tables.ShellCommands) != 3 || len(tables.NetRequests) != 1 || len(tables.Diagnostics) != 1 {
		t.Fatalf("unexpected row counts: trials=%d turns=%d tools=%d shell_cmds=%d net=%d diag=%d",
			len(tables.Trials), len(tables.Turns), len(tables.ToolCalls), len(tables.ShellCommands), len(tables.NetRequests), len(tables.Diagnostics))
	}
	if tables.ShellCommands[0].Command != "cd" || !tables.ShellCommands[0].IsGlue ||
		tables.ShellCommands[1].Command != "python3 -m pytest" || tables.ShellCommands[1].IsGlue ||
		tables.ShellCommands[2].Command != "head" || !tables.ShellCommands[2].IsGlue {
		t.Fatalf("unexpected shell_commands rows: %+v", tables.ShellCommands)
	}
	if tables.Trials[0].ToolCalls != 2 || tables.Trials[0].ToolErrors != 1 {
		t.Fatalf("expected aggregated tool_calls=2 tool_errors=1, got %+v", tables.Trials[0])
	}

	// Directory JSONL export
	outDir := filepath.Join(t.TempDir(), "jsonl_out")
	manifest, err := tables.WriteDirectory(outDir, "jsonl")
	if err != nil {
		t.Fatalf("WriteDirectory jsonl failed: %v", err)
	}
	if manifest.RowCounts["tool_calls"] != 2 || manifest.RowCounts["shell_commands"] != 3 {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
	var shellCSV bytes.Buffer
	if err := tables.WriteSingleTable(&shellCSV, "shell_commands", "csv"); err != nil {
		t.Fatalf("WriteSingleTable shell_commands csv failed: %v", err)
	}
	if !strings.Contains(shellCSV.String(), "python3 -m pytest") {
		t.Fatalf("expected python3 -m pytest in shell_commands CSV, got: %s", shellCSV.String())
	}
	csvData, err := os.ReadFile(filepath.Join(outDir, "trials.csv"))
	if err != nil || !strings.Contains(string(csvData), "axis_harness") || !strings.Contains(string(csvData), "axis_model") {
		t.Fatalf("expected expanded axis columns in trials.csv, got: %s (err=%v)", string(csvData), err)
	}

	// ZIP export
	zipData, err := tables.ZipBytes()
	if err != nil {
		t.Fatalf("ZipBytes failed: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		t.Fatalf("open exported zip: %v", err)
	}
	if len(zr.File) != 9 {
		t.Fatalf("expected 9 files in export zip, got %d", len(zr.File))
	}
}

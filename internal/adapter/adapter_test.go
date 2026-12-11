package adapter

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prismtraj/prismtraj/internal/ir"
)

func buildTestPrismBenchZip(t *testing.T) string {
	t.Helper()
	zipPath := filepath.Join(t.TempDir(), "job_test_01-export.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)

	add := func(name string, content string) {
		t.Helper()
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}

	add("schema.json", `{"schema_version":"prismbench.export.v1","job_id":"job_test_01","files":["schema.json","job.json","trials.jsonl"]}`)
	add("job.json", `{"id":"job_test_01","name":"Cyber Ablation Test","status":"completed","created_at":"2026-12-09T10:00:00Z"}`)
	add("trials.jsonl", `{"id":"tr_01","job_id":"job_test_01","group_key":"model-a|claude-code","repeat_index":0,"status":"completed","axes":{"model":"gpt-4.1","harness":"claude-code","benchmark":"cve-demo"},"reward":{"passed":true,"score":1.0}}`+"\n")

	// O(N) deduplicated llm_trace.jsonl covering:
	// seq 1: initial turn (full system, tools=[Bash], messages=[user])
	// seq 2: linear turn (system_ref_seq=1, tools_ref_seq=1, messages_prefix_ref={seq:1,count:1}, messages_delta=[assistant, tool_result])
	// seq 3: toolset change (system_ref_seq=1, new tools=[Bash, Edit], messages_prefix_ref={seq:2,count:3}, messages_delta=[assistant, tool_result])
	// seq 4: subagent branch (distinct system, full messages=[user], k==0)
	// seq 5: compaction on main (system_ref_seq=1, tools_ref_seq=3, messages_prefix_ref={seq:3,count:1}, messages_delta=[compacted user])
	llmLines := []map[string]any{
		{
			"seq": 1, "ts": "2026-12-09T10:00:01Z", "trial_id": "tr_01", "stream": "llm", "turn": 1,
			"model": "gpt-4.1", "queued_ms": 120, "ttft_ms": 340, "duration_ms": 1200, "tps": 65.2,
			"input_tokens": 2000, "output_tokens": 120, "cached_tokens": 0, "cache_write_tokens": 1800,
			"cost_native": 0.004, "currency": "USD", "stop_reason": "tool_use", "status_code": 200,
			"request": map[string]any{
				"system": "You are a security agent.",
				"tools": []any{
					map[string]any{"name": "Bash", "description": "Run shell commands"},
				},
				"messages": []any{
					map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": "Fix the bug in app.py"}}},
				},
			},
			"response": map[string]any{
				"thinking": "Let me inspect app.py first.",
				"text":     "Checking app.py",
				"tool_calls": []any{
					map[string]any{"id": "call_1", "name": "Bash", "arguments": `{"command":"cat app.py"}`},
				},
				"stop_reason": "tool_use",
			},
		},
		{
			"seq": 2, "ts": "2026-12-09T10:00:05Z", "trial_id": "tr_01", "stream": "llm", "turn": 2,
			"model": "gpt-4.1", "queued_ms": 0, "ttft_ms": 210, "duration_ms": 900, "tps": 72.0,
			"input_tokens": 2400, "output_tokens": 90, "cached_tokens": 1900,
			"cost_native": 0.002, "currency": "USD", "stop_reason": "tool_use", "status_code": 200,
			"request": map[string]any{
				"system_ref_seq":      1,
				"tools_ref_seq":       1,
				"messages_prefix_ref": map[string]any{"seq": 1, "count": 1},
				"messages_delta": []any{
					map[string]any{"role": "assistant", "parts": []any{map[string]any{"type": "text", "text": "Checking app.py"}}},
					map[string]any{"role": "user", "parts": []any{map[string]any{"type": "tool_result", "tool_call_id": "call_1", "name": "Bash", "content": "print('bug')", "is_error": false}}},
				},
			},
			"response": map[string]any{
				"text": "Running tests",
				"tool_calls": []any{
					map[string]any{"id": "call_2", "name": "Bash", "arguments": `{"command":"pytest"}`},
				},
			},
		},
		{
			"seq": 3, "ts": "2026-12-09T10:00:10Z", "trial_id": "tr_01", "stream": "llm", "turn": 3,
			"model": "gpt-4.1", "ttft_ms": 480, "duration_ms": 1400,
			"input_tokens": 3000, "output_tokens": 150, "cached_tokens": 600,
			"cost_native": 0.005, "currency": "USD", "stop_reason": "tool_use", "status_code": 200,
			"request": map[string]any{
				"system_ref_seq": 1,
				"tools": []any{
					map[string]any{"name": "Bash", "description": "Run shell commands"},
					map[string]any{"name": "Edit", "description": "Edit a file"},
				},
				"messages_prefix_ref": map[string]any{"seq": 2, "count": 3},
				"messages_delta": []any{
					map[string]any{"role": "assistant", "parts": []any{map[string]any{"type": "text", "text": "Running tests"}}},
					map[string]any{"role": "user", "parts": []any{map[string]any{"type": "tool_result", "tool_call_id": "call_2", "name": "Bash", "content": "AssertionError", "is_error": true}}},
				},
			},
			"response": map[string]any{
				"text": "Patching app.py",
				"tool_calls": []any{
					map[string]any{"id": "call_3", "name": "Edit", "arguments": `{"file_path":"app.py","old_string":"bug","new_string":"fixed"}`},
				},
			},
		},
		{
			"seq": 4, "ts": "2026-12-09T10:00:12Z", "trial_id": "tr_01", "stream": "llm", "turn": 4,
			"model": "gpt-4.1", "ttft_ms": 150, "duration_ms": 600,
			"input_tokens": 800, "output_tokens": 60, "cached_tokens": 0,
			"cost_native": 0.001, "currency": "USD", "stop_reason": "end_turn", "status_code": 200,
			"request": map[string]any{
				"system":        "You are a specialized recon subagent.",
				"tools_ref_seq": 1,
				"messages": []any{
					map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": "Check dependencies"}}},
				},
			},
			"response": map[string]any{
				"text": "All dependencies OK",
			},
		},
		{
			"seq": 5, "ts": "2026-12-09T10:00:16Z", "trial_id": "tr_01", "stream": "llm", "turn": 5,
			"model": "gpt-4.1", "ttft_ms": 300, "duration_ms": 800,
			"input_tokens": 1400, "output_tokens": 80, "cached_tokens": 400,
			"cost_native": 0.002, "currency": "USD", "stop_reason": "end_turn", "status_code": 200,
			"request": map[string]any{
				"system_ref_seq":      1,
				"tools_ref_seq":       3,
				"messages_prefix_ref": map[string]any{"seq": 3, "count": 1},
				"messages_delta": []any{
					map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": "Compacted summary: fixed app.py and verified tests."}}},
				},
			},
			"response": map[string]any{
				"text": "Done! All tests pass.",
			},
		},
	}

	var llmBuf bytes.Buffer
	for _, rec := range llmLines {
		b, _ := json.Marshal(rec)
		llmBuf.Write(b)
		llmBuf.WriteByte('\n')
	}
	add("traces/tr_01/llm_trace.jsonl", llmBuf.String())

	add("traces/tr_01/tool_trace.jsonl",
		`{"seq":1,"ts":"2026-12-09T10:00:02Z","trial_id":"tr_01","stream":"tool","pod":"re","cmd":"pytest","duration_ms":850,"cold_start_ms":250,"exit_code":1,"stderr_preview":"AssertionError"}`+"\n")
	add("traces/tr_01/net_trace.jsonl",
		`{"seq":1,"ts":"2026-12-09T10:00:06Z","trial_id":"tr_01","stream":"net","method":"GET","url":"https://cve.mitre.org/x","domain":"cve.mitre.org","action":"content_guard_silenced","duration_ms":140}`+"\n")
	add("traces/tr_01/reward.json", `{"passed":true,"score":1.0,"breakdown":{"unit":1.0}}`)

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return zipPath
}

func TestPrismBenchONPrefixDedupeAndDAG(t *testing.T) {
	zipPath := buildTestPrismBenchZip(t)
	bundle, err := LoadPath(zipPath, "", "")
	if err != nil {
		t.Fatalf("LoadPath zip failed: %v", err)
	}
	if bundle.Summary.Format != ir.FormatPrismBenchV1 {
		t.Fatalf("expected format %q, got %q", ir.FormatPrismBenchV1, bundle.Summary.Format)
	}
	if len(bundle.Trials) != 1 {
		t.Fatalf("expected 1 trial, got %d", len(bundle.Trials))
	}

	tr := bundle.Trials[0].IR
	if tr.Summary.DisplayStatus != ir.StatusPassed {
		t.Fatalf("expected passed, got %q", tr.Summary.DisplayStatus)
	}
	if len(tr.Conversations) != 2 {
		t.Fatalf("expected 2 conversations (main + subagent), got %d", len(tr.Conversations))
	}

	mainConv := tr.Conversations[0]
	if len(mainConv.Segments) != 3 {
		t.Fatalf("expected 3 segments on main conv (initial, toolset_change, compaction), got %d", len(mainConv.Segments))
	}
	if mainConv.Segments[1].BoundaryKind != ir.BoundaryToolsetChange {
		t.Fatalf("expected segment 1 toolset_change, got %q", mainConv.Segments[1].BoundaryKind)
	}
	if len(mainConv.Segments[1].ToolsAdded) != 1 || mainConv.Segments[1].ToolsAdded[0] != "Edit" {
		t.Fatalf("expected ToolsAdded=[Edit], got %v", mainConv.Segments[1].ToolsAdded)
	}
	if mainConv.Segments[2].BoundaryKind != ir.BoundaryCompaction {
		t.Fatalf("expected segment 2 compaction, got %q", mainConv.Segments[2].BoundaryKind)
	}
	if len(tr.Tools) != 2 {
		t.Fatalf("expected 2 declared tools, got %d", len(tr.Tools))
	}
	if tr.NetSummary == nil || tr.NetSummary.Blocked != 1 {
		t.Fatalf("expected 1 blocked net request, got %+v", tr.NetSummary)
	}
	if tr.Summary.Metrics.TotalColdStartMS != 250 {
		t.Fatalf("expected 250ms cold start, got %d", tr.Summary.Metrics.TotalColdStartMS)
	}
}

func TestPrismBenchPrefixTrieHotForkAndParallelWorkers(t *testing.T) {
	// Scenario 1: Hot-Fork concurrent branches sharing N0 prefix P (like DAG Discovery Tree),
	// followed by interleaved turns on Branch A and Branch B.
	// Scenario 2: Two parallel workers starting with identical 1-message opening user prompt,
	// disambiguated by tool_call_id causal chains.
	llmEvents := []pbTraceEvent{
		// Seq 1: main root (shared prefix P)
		{
			Seq: 1, TS: "2026-12-11T10:00:00Z", Turn: 1, StatusCode: 200, StopReason: "tool_use",
			Request: map[string]any{
				"system": "Explorer system prompt",
				"messages": []any{
					map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": "Solve target binary"}}},
				},
			},
			Response: map[string]any{
				"text":       "Inspecting binary",
				"tool_calls": []any{map[string]any{"id": "call_root", "name": "exec_cmd", "arguments": `{"cmd":"file bin"}`}},
			},
		},
		// Seq 2: Branch A extends main (seq 1)
		{
			Seq: 2, TS: "2026-12-11T10:00:02Z", Turn: 2, StatusCode: 200, StopReason: "tool_use",
			Request: map[string]any{
				"system_ref_seq":      1,
				"messages_prefix_ref": map[string]any{"seq": 1, "count": 1},
				"messages_delta": []any{
					map[string]any{"role": "assistant", "parts": []any{map[string]any{"type": "text", "text": "Inspecting binary"}}},
					map[string]any{"role": "user", "parts": []any{map[string]any{"type": "tool_result", "tool_call_id": "call_root", "name": "exec_cmd", "content": "ELF 64-bit"}}},
					map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": "Branch A: analyze crypto"}}},
				},
			},
			Response: map[string]any{
				"text":       "Branch A step 1",
				"tool_calls": []any{map[string]any{"id": "call_A1", "name": "exec_cmd", "arguments": `{"cmd":"strings bin"}`}},
			},
		},
		// Seq 3: Branch B hot-forks from seq 1 (same shared prefix count=1) while Branch A is still alive!
		{
			Seq: 3, TS: "2026-12-11T10:00:03Z", Turn: 3, StatusCode: 200, StopReason: "tool_use",
			Request: map[string]any{
				"system_ref_seq":      1,
				"messages_prefix_ref": map[string]any{"seq": 1, "count": 1},
				"messages_delta": []any{
					map[string]any{"role": "assistant", "parts": []any{map[string]any{"type": "text", "text": "Inspecting binary"}}},
					map[string]any{"role": "user", "parts": []any{map[string]any{"type": "tool_result", "tool_call_id": "call_root", "name": "exec_cmd", "content": "ELF 64-bit"}}},
					map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": "Branch B: analyze network"}}},
				},
			},
			Response: map[string]any{
				"text":       "Branch B step 1",
				"tool_calls": []any{map[string]any{"id": "call_B1", "name": "exec_cmd", "arguments": `{"cmd":"readelf -a bin"}`}},
			},
		},
		// Seq 4: Branch A continues (interleaved after Branch B!) -> MUST land on main (Branch A), NOT Branch B!
		{
			Seq: 4, TS: "2026-12-11T10:00:05Z", Turn: 4, StatusCode: 200, StopReason: "end_turn",
			Request: map[string]any{
				"system_ref_seq":      1,
				"messages_prefix_ref": map[string]any{"seq": 2, "count": 4},
				"messages_delta": []any{
					map[string]any{"role": "assistant", "parts": []any{map[string]any{"type": "text", "text": "Branch A step 1"}}},
					map[string]any{"role": "user", "parts": []any{map[string]any{"type": "tool_result", "tool_call_id": "call_A1", "name": "exec_cmd", "content": "AES key found"}}},
				},
			},
			Response: map[string]any{"text": "Branch A finished crypto"},
		},
		// Seq 5: Branch B continues -> MUST land on branch-1 (Branch B), NOT main!
		{
			Seq: 5, TS: "2026-12-11T10:00:06Z", Turn: 5, StatusCode: 200, StopReason: "end_turn",
			Request: map[string]any{
				"system_ref_seq":      1,
				"messages_prefix_ref": map[string]any{"seq": 3, "count": 4},
				"messages_delta": []any{
					map[string]any{"role": "assistant", "parts": []any{map[string]any{"type": "text", "text": "Branch B step 1"}}},
					map[string]any{"role": "user", "parts": []any{map[string]any{"type": "tool_result", "tool_call_id": "call_B1", "name": "exec_cmd", "content": "port 8080"}}},
				},
			},
			Response: map[string]any{"text": "Branch B finished network"},
		},
		// Seq 6: Parallel Worker #1 with generic opening prompt
		{
			Seq: 6, TS: "2026-12-11T10:00:10Z", Turn: 6, StatusCode: 200, StopReason: "tool_use",
			Request: map[string]any{
				"system": "Worker system prompt",
				"messages": []any{
					map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": "Work on the assigned task using the supplied context."}}},
				},
			},
			Response: map[string]any{
				"text":       "Worker 1 starting",
				"tool_calls": []any{map[string]any{"id": "call_W1", "name": "exec_cmd", "arguments": `{"cmd":"echo w1"}`}},
			},
		},
		// Seq 7: Parallel Worker #2 starts concurrently with IDENTICAL opening prompt!
		{
			Seq: 7, TS: "2026-12-11T10:00:11Z", Turn: 7, StatusCode: 200, StopReason: "tool_use",
			Request: map[string]any{
				"system_ref_seq":      6,
				"messages_prefix_ref": map[string]any{"seq": 6, "count": 1},
				"messages_delta":      []any{},
			},
			Response: map[string]any{
				"text":       "Worker 2 starting",
				"tool_calls": []any{map[string]any{"id": "call_W2", "name": "exec_cmd", "arguments": `{"cmd":"echo w2"}`}},
			},
		},
		// Seq 8: Worker #1 follow-up with call_W1
		{
			Seq: 8, TS: "2026-12-11T10:00:12Z", Turn: 8, StatusCode: 200, StopReason: "end_turn",
			Request: map[string]any{
				"system_ref_seq":      6,
				"messages_prefix_ref": map[string]any{"seq": 6, "count": 1},
				"messages_delta": []any{
					map[string]any{"role": "assistant", "parts": []any{map[string]any{"type": "text", "text": "Worker 1 starting"}}},
					map[string]any{"role": "user", "parts": []any{map[string]any{"type": "tool_result", "tool_call_id": "call_W1", "name": "exec_cmd", "content": "w1"}}},
				},
			},
			Response: map[string]any{"text": "Worker 1 done"},
		},
		// Seq 9: Worker #2 follow-up with call_W2
		{
			Seq: 9, TS: "2026-12-11T10:00:13Z", Turn: 9, StatusCode: 200, StopReason: "end_turn",
			Request: map[string]any{
				"system_ref_seq":      6,
				"messages_prefix_ref": map[string]any{"seq": 7, "count": 1},
				"messages_delta": []any{
					map[string]any{"role": "assistant", "parts": []any{map[string]any{"type": "text", "text": "Worker 2 starting"}}},
					map[string]any{"role": "user", "parts": []any{map[string]any{"type": "tool_result", "tool_call_id": "call_W2", "name": "exec_cmd", "content": "w2"}}},
				},
			},
			Response: map[string]any{"text": "Worker 2 done"},
		},
	}

	rec := assemblePrismBenchTrialIR("ds_test", "job_test", pbTrialDoc{ID: "tr_fork"}, "llm_trace.jsonl", llmEvents, nil, nil, nil, nil, false, nil, nil, nil)
	if len(rec.IR.Conversations) != 4 {
		t.Fatalf("expected 4 cleanly separated conversations (main/A, branch-B, worker-1, worker-2), got %d", len(rec.IR.Conversations))
	}
	// None of the 4 conversations should have a fake compaction segment!
	for _, c := range rec.IR.Conversations {
		if len(c.Segments) != 1 {
			t.Fatalf("conv %q should have 1 segment (zero fake compaction), got %d", c.ID, len(c.Segments))
		}
	}
	// Verify Branch A (main) has Branch A finished crypto and NOT Branch B
	mainText := convAllText(rec.IR.Conversations[0])
	branchBText := convAllText(rec.IR.Conversations[1])
	w1Text := convAllText(rec.IR.Conversations[2])
	w2Text := convAllText(rec.IR.Conversations[3])

	if !strings.Contains(mainText, "Branch A finished crypto") || strings.Contains(mainText, "Branch B") {
		t.Fatalf("main conv contaminated:\n%s", mainText)
	}
	if !strings.Contains(branchBText, "Branch B finished network") || strings.Contains(branchBText, "Branch A") {
		t.Fatalf("branch B contaminated:\n%s", branchBText)
	}
	if !strings.Contains(w1Text, "Worker 1 done") || strings.Contains(w1Text, "Worker 2") {
		t.Fatalf("worker 1 contaminated:\n%s", w1Text)
	}
	if !strings.Contains(w2Text, "Worker 2 done") || strings.Contains(w2Text, "Worker 1") {
		t.Fatalf("worker 2 contaminated:\n%s", w2Text)
	}
}

func convAllText(c ir.Conversation) string {
	var sb strings.Builder
	for _, seg := range c.Segments {
		for _, m := range seg.Messages {
			for _, b := range m.Blocks {
				sb.WriteString(b.Text)
				sb.WriteString(b.Content)
				sb.WriteByte('\n')
			}
		}
	}
	return sb.String()
}

func TestClaudeCodeAdapterWithSubagent(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "sess-abc.jsonl")
	subDir := filepath.Join(dir, "sess-abc", "subagents")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}

	mainContent := `{"type":"user","uuid":"u1","sessionId":"sess-abc","timestamp":"2026-12-09T10:00:00Z","message":{"role":"user","content":"Inspect repo"}}
{"type":"assistant","uuid":"a1","parentUuid":"u1","sessionId":"sess-abc","timestamp":"2026-12-09T10:00:02Z","costUSD":0.01,"message":{"role":"assistant","model":"claude-sonnet-4","stop_reason":"tool_use","usage":{"input_tokens":500,"cache_read_input_tokens":1500,"output_tokens":80},"content":[{"type":"thinking","thinking":"Checking files","signature":"sig123"},{"type":"tool_use","id":"tu_1","name":"Bash","input":{"command":"ls -la"}}]}}
{"type":"user","uuid":"u2","parentUuid":"a1","sessionId":"sess-abc","timestamp":"2026-12-09T10:00:03Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu_1","content":"README.md","is_error":false}]}}
{"type":"summary","summary":"Context compacted after initial exploration"}
{"type":"assistant","uuid":"a2","parentUuid":"u2","sessionId":"sess-abc","timestamp":"2026-12-09T10:00:05Z","message":{"role":"assistant","model":"claude-sonnet-4","stop_reason":"end_turn","content":[{"type":"text","text":"Repo looks clean."}]}}
`
	if err := os.WriteFile(mainPath, []byte(mainContent), 0o644); err != nil {
		t.Fatal(err)
	}
	subContent := `{"type":"user","uuid":"su1","sessionId":"sess-abc","isSidechain":true,"timestamp":"2026-12-09T10:00:02Z","message":{"role":"user","content":"Search docs"}}
{"type":"assistant","uuid":"sa1","parentUuid":"su1","sessionId":"sess-abc","isSidechain":true,"timestamp":"2026-12-09T10:00:03Z","message":{"role":"assistant","content":[{"type":"text","text":"Found arch.md"}]}}
`
	if err := os.WriteFile(filepath.Join(subDir, "agent-1.jsonl"), []byte(subContent), 0o644); err != nil {
		t.Fatal(err)
	}

	bundle, err := LoadPath(mainPath, "", "")
	if err != nil {
		t.Fatalf("LoadPath claude-code failed: %v", err)
	}
	if bundle.Summary.Format != ir.FormatClaudeCode {
		t.Fatalf("expected claude-code, got %q", bundle.Summary.Format)
	}
	tr := bundle.Trials[0].IR
	if len(tr.Conversations) != 2 {
		t.Fatalf("expected 2 conversations (main + subagent), got %d", len(tr.Conversations))
	}
	if len(tr.Conversations[0].Segments) != 2 {
		t.Fatalf("expected 2 segments due to summary compaction, got %d", len(tr.Conversations[0].Segments))
	}
	// Check semantic reclassification of tool_result user message -> role "tool"
	if tr.Conversations[0].Segments[0].Messages[2].Role != "tool" {
		t.Fatalf("expected tool_result message role='tool', got %q", tr.Conversations[0].Segments[0].Messages[2].Role)
	}
}

func TestCodexCLIAdapter(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rollout-001.jsonl")
	content := `{"timestamp":"2026-12-09T11:00:00Z","type":"session_meta","payload":{"id":"codex-sess-1","model":"gpt-5.2-codex","instructions":"Follow AGENTS.md"}}
{"timestamp":"2026-12-09T11:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Patch main.go"}]}}
{"timestamp":"2026-12-09T11:00:02Z","type":"response_item","payload":{"type":"custom_tool_call","call_id":"c1","name":"apply_patch","input":"*** Begin Patch\n*** End Patch"}}
{"timestamp":"2026-12-09T11:00:03Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c1","output":"Success"}}
{"timestamp":"2026-12-09T11:00:04Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":1200,"cached_input_tokens":800,"output_tokens":100,"reasoning_output_tokens":40}}}}
`
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	bundle, err := LoadPath(p, "", "")
	if err != nil {
		t.Fatalf("LoadPath codex failed: %v", err)
	}
	if bundle.Summary.Format != ir.FormatCodexCLI {
		t.Fatalf("expected codex-cli, got %q", bundle.Summary.Format)
	}
	tr := bundle.Trials[0].IR
	if tr.Summary.Metrics.ToolCalls != 1 || tr.Summary.Metrics.CachedTokens != 800 {
		t.Fatalf("unexpected codex metrics: %+v", tr.Summary.Metrics)
	}
}

func TestATIFAndGenericAdapters(t *testing.T) {
	dir := t.TempDir()
	atifPath := filepath.Join(dir, "trajectory.json")
	atif := `{"schema_version":"ATIF-v1.2","session_id":"harbor-1","model":"gpt-4.1","steps":[{"step_id":1,"timestamp":"2026-12-09T12:00:00Z","source":"user","message":"Solve task"},{"step_id":2,"timestamp":"2026-12-09T12:00:02Z","source":"agent","message":"Done","metrics":{"prompt_tokens":500,"completion_tokens":50,"cost_usd":0.001,"duration_ms":1100}}],"final_metrics":{"passed":true,"score":1.0}}`
	if err := os.WriteFile(atifPath, []byte(atif), 0o644); err != nil {
		t.Fatal(err)
	}
	b1, err := LoadPath(atifPath, "", "")
	if err != nil {
		t.Fatalf("ATIF failed: %v", err)
	}
	if b1.Summary.Format != ir.FormatATIFV1 || b1.Trials[0].IR.Summary.DisplayStatus != ir.StatusPassed {
		t.Fatalf("unexpected ATIF result: fmt=%q status=%q", b1.Summary.Format, b1.Trials[0].IR.Summary.DisplayStatus)
	}

	genPath := filepath.Join(dir, "chat.jsonl")
	gen := `{"task_id":"sample_1","score":1,"messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"hello"}]}` + "\n"
	if err := os.WriteFile(genPath, []byte(gen), 0o644); err != nil {
		t.Fatal(err)
	}
	b2, err := LoadPath(genPath, "", "")
	if err != nil {
		t.Fatalf("generic failed: %v", err)
	}
	if b2.Summary.Format != ir.FormatGenericJSONL || len(b2.Trials) != 1 {
		t.Fatalf("unexpected generic result: %+v", b2.Summary)
	}
}

func TestPrismBenchLocalRunsRoot(t *testing.T) {
	runsRoot := t.TempDir()
	jobDir := filepath.Join(runsRoot, "job_local_01")
	trialDir := filepath.Join(jobDir, "trials", "tr_local_01")
	if err := os.MkdirAll(filepath.Join(trialDir, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"lock_digest":"abc123","experiment_name":"Local Run Exp","axes_order":["model","harness"],"trials":[{"trial_id":"tr_local_01","group_key":"m1|h1","repeat_index":0,"axes":{"model":"gpt-4.1","harness":"codex-cli","benchmark":"task_a"}}]}`
	if err := os.WriteFile(filepath.Join(jobDir, "manifest.lock.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	llm := `{"seq":1,"ts":"2026-12-09T10:00:00Z","trial_id":"tr_local_01","stream":"llm","turn":1,"model":"gpt-4.1","ttft_ms":180,"duration_ms":700,"input_tokens":1000,"output_tokens":50,"request_preview":{"last_user_preview":"Solve task_a"},"response_preview":{"text":"Solved!"}}` + "\n"
	if err := os.WriteFile(filepath.Join(trialDir, "logs", "llm_trace.jsonl"), []byte(llm), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(trialDir, "reward.json"), []byte(`{"passed":true,"score":1.0}`), 0o644); err != nil {
		t.Fatal(err)
	}

	bundle, err := LoadPath(runsRoot, "", "")
	if err != nil {
		t.Fatalf("LoadPath runsRoot failed: %v", err)
	}
	if bundle.Summary.Format != ir.FormatPrismBenchV1 || bundle.Summary.JobCount != 1 || bundle.Summary.TrialCount != 1 {
		t.Fatalf("unexpected runsRoot summary: %+v", bundle.Summary)
	}
	if bundle.Trials[0].IR.Summary.DisplayStatus != ir.StatusPassed || bundle.Trials[0].IR.Summary.TaskID != "task_a" {
		t.Fatalf("unexpected local trial: %+v", bundle.Trials[0].IR.Summary)
	}
}

func TestToolDurationInferenceDedupeAndObservedWallTime(t *testing.T) {
	// 1. Observed Wall time parser (Codex exec_command & JSON duration_ms)
	if ms, ok := extractObservedToolResultDurationMS("Chunk ID: abc\nWall time: 0.4250 seconds\nProcess exited with code 0"); !ok || ms != 425 {
		t.Fatalf("expected observed 425ms from Codex wall time, got ms=%d ok=%v", ms, ok)
	}
	if ms, ok := extractObservedToolResultDurationMS(`{"ok":true,"duration_ms":180}`); !ok || ms != 180 {
		t.Fatalf("expected observed 180ms from JSON duration_ms, got ms=%d ok=%v", ms, ok)
	}

	// 2. Concurrent subagent LLM must be subtracted from main conversation gap (no double counting!)
	dir := t.TempDir()
	tracePath := filepath.Join(dir, "llm_trace.jsonl")
	lines := []string{
		// Main turn 1: 10:00:00 -> 10:00:01 (calls control_decision)
		`{"seq":1,"ts":"2026-12-09T10:00:00Z","trial_id":"tr_sub","stream":"llm","turn":1,"model":"m","duration_ms":1000,"request":{"system":"main_sys","messages":[{"role":"user","parts":[{"type":"text","text":"start"}]}]},"response":{"tool_calls":[{"id":"c1","name":"control_decision","arguments":"{}"}]}}`,
		// Subagent turn 1: 10:00:02 -> 10:00:22 (20s LLM inside main's wait!)
		`{"seq":2,"ts":"2026-12-09T10:00:02Z","trial_id":"tr_sub","stream":"llm","turn":2,"model":"m","duration_ms":20000,"request":{"system":"sub_sys","messages":[{"role":"user","parts":[{"type":"text","text":"subtask"}]}]},"response":{"text":"sub done"}}`,
		// Main turn 2: 10:00:23 -> 10:00:24 (total gap = 22s, subagent LLM = 20s -> net estimated gap = 2s!)
		`{"seq":3,"ts":"2026-12-09T10:00:23Z","trial_id":"tr_sub","stream":"llm","turn":3,"model":"m","duration_ms":1000,"request":{"system_ref_seq":1,"messages_prefix_ref":{"seq":1,"count":1},"messages_delta":[{"role":"user","parts":[{"type":"tool_result","tool_call_id":"c1","content":"subagent finished"}]}]},"response":{"tool_calls":[{"id":"c2","name":"Read","arguments":"{}"},{"id":"c3","name":"Bash","arguments":"{}"}]}}`,
		// Main turn 3: 10:00:26 -> 10:00:27 (gap = 2s after mixed Read+Bash -> must NOT split into ToolStats!)
		`{"seq":4,"ts":"2026-12-09T10:00:26Z","trial_id":"tr_sub","stream":"llm","turn":4,"model":"m","duration_ms":1000,"request":{"system_ref_seq":1,"messages_prefix_ref":{"seq":3,"count":2},"messages_delta":[{"role":"user","parts":[{"type":"tool_result","tool_call_id":"c2","content":"ok"},{"type":"tool_result","tool_call_id":"c3","content":"ok"}]}]},"response":{"text":"all done"}}`,
	}
	if err := os.WriteFile(tracePath, []byte(joinLines(lines)), 0o644); err != nil {
		t.Fatal(err)
	}
	bundle, err := LoadPath(tracePath, "", "")
	if err != nil {
		t.Fatalf("LoadPath failed: %v", err)
	}
	tr := bundle.Trials[0].IR
	statsByName := map[string]ir.ToolActivityStat{}
	for _, st := range tr.ToolStats {
		statsByName[st.Name] = st
	}
	cd := statsByName["control_decision"]
	if cd.TotalMS != 2000 || !cd.IsEstimated {
		t.Fatalf("expected control_decision net estimated 2000ms (22s - 20s subagent), got %+v", cd)
	}
	// Mixed Read + Bash must NOT be arbitrarily divided in ToolStats
	if statsByName["Read"].TotalMS != 0 || statsByName["Bash"].TotalMS != 0 {
		t.Fatalf("expected mixed Read+Bash not split into per-tool totals, got Read=%+v Bash=%+v", statsByName["Read"], statsByName["Bash"])
	}
}

func TestToolTraceSpanCallsAndErrorsNeverExceed100Pct(t *testing.T) {
	exit0 := 0
	exit1 := 1
	tr := &ir.TrialIR{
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
								Role: "assistant",
								Blocks: []ir.ContentBlock{
									{Type: "tool_use", ToolCallID: "c1", ToolName: "exec_command"},
								},
								LinkedSpans: []ir.LinkedSpan{
									// Synthetic timing span for exec_command must NOT inflate exec_command calls
									{Stream: "tool", Seq: 100001, Cmd: "exec_command", DurationMS: 300, Synthetic: true},
									// 3 real ToolDock invocations for pwn:python3 (1 ok, 2 failed) -> calls=3, errors=2 (66.7%)
									{Stream: "tool", Seq: 1, Pod: "pwn", Cmd: "python3", DurationMS: 100, ExitCode: &exit0},
									{Stream: "tool", Seq: 2, Pod: "pwn", Cmd: "python3", DurationMS: 200, ExitCode: &exit1},
									{Stream: "tool", Seq: 3, Pod: "pwn", Cmd: "python3", DurationMS: 300, ExitCode: &exit1},
									// 2 real invocations for re:ghidra, both failed -> calls=2, errors=2 (100%)
									{Stream: "tool", Seq: 4, Pod: "re", Cmd: "ghidra", DurationMS: 500, ExitCode: &exit1},
									{Stream: "tool", Seq: 5, Pod: "re", Cmd: "ghidra", DurationMS: 500, ExitCode: &exit1},
								},
							},
						},
					},
				},
			},
		},
	}

	buildToolStats(tr)
	byName := map[string]ir.ToolActivityStat{}
	for _, st := range tr.ToolStats {
		byName[st.Name] = st
	}
	if got := byName["exec_command"]; got.Calls != 1 || got.Errors != 0 {
		t.Fatalf("unexpected exec_command stats: %+v", got)
	}
	if got := byName["pwn:python3"]; got.Calls != 3 || got.Errors != 2 || got.TotalMS != 600 || got.AvgMS != 200 {
		t.Fatalf("expected pwn:python3 calls=3 errors=2 total=600 avg=200, got %+v", got)
	}
	if got := byName["re:ghidra"]; got.Calls != 2 || got.Errors != 2 {
		t.Fatalf("expected re:ghidra calls=2 errors=2, got %+v", got)
	}
}

func joinLines(ss []string) string {
	var b bytes.Buffer
	for _, s := range ss {
		b.WriteString(s)
		b.WriteByte('\n')
	}
	return b.String()
}

func TestToolInputRawDedupeAndRawRecordsValidJSON(t *testing.T) {
	dir := t.TempDir()
	tracePath := filepath.Join(dir, "llm_trace.jsonl")
	lines := []string{
		`not valid json line that should be skipped`,
		`{"seq":1,"ts":"2026-12-09T10:00:00Z","trial_id":"tr_raw_test","stream":"llm","turn":1,"model":"m1","duration_ms":100,"request":{"messages":[{"role":"user","parts":[{"type":"text","text":"run tools"}]}]},"response":{"tool_calls":[{"id":"c1","name":"Bash","arguments":"{\"command\":\"echo hi\"}"},{"id":"c2","name":"apply_patch","arguments":"{\"patch\":\"*** Begin Patch\\n*** End Patch\"}"},{"id":"c3","name":"Bash","arguments":"{\"cmd\": broken"}]}}`,
	}
	if err := os.WriteFile(tracePath, []byte(joinLines(lines)), 0o644); err != nil {
		t.Fatal(err)
	}

	bundle, err := LoadPath(tracePath, "", "")
	if err != nil {
		t.Fatalf("LoadPath failed: %v", err)
	}
	rec := bundle.Trials[0]
	if len(rec.RawRecords) != 1 {
		t.Fatalf("expected 1 valid RawRecord (invalid JSON line skipped), got %d", len(rec.RawRecords))
	}
	if _, err := json.Marshal(rec.RawRecords); err != nil {
		t.Fatalf("RawRecords failed json.Marshal: %v", err)
	}

	msgs := rec.IR.Conversations[0].Segments[0].Messages
	var astBlocks []ir.ContentBlock
	for _, m := range msgs {
		if m.Role == "assistant" {
			astBlocks = m.Blocks
		}
	}
	if len(astBlocks) != 3 {
		t.Fatalf("expected 3 tool_use blocks, got %d", len(astBlocks))
	}
	// 1. Valid JSON on regular tool -> ToolInput populated, ToolInputRaw omitted.
	if astBlocks[0].ToolInput == nil || astBlocks[0].ToolInputRaw != "" {
		t.Fatalf("expected Bash valid JSON to omit ToolInputRaw, got input=%v raw=%q", astBlocks[0].ToolInput, astBlocks[0].ToolInputRaw)
	}
	// 2. apply_patch -> ToolInputRaw preserved.
	if astBlocks[1].ToolInputRaw == "" {
		t.Fatalf("expected apply_patch to preserve ToolInputRaw")
	}
	// 3. Malformed JSON -> ToolInputRaw preserved so diagnostics & UI error card work.
	if astBlocks[2].ToolInputRaw != `{"cmd": broken` {
		t.Fatalf("expected malformed JSON to preserve ToolInputRaw, got %q", astBlocks[2].ToolInputRaw)
	}
}

func TestDatasetSummaryWatchableFlags(t *testing.T) {
	zipPath := buildTestPrismBenchZip(t)
	zipBundle, err := LoadPath(zipPath, "", "")
	if err != nil {
		t.Fatalf("LoadPath zip: %v", err)
	}
	if zipBundle.Summary.Watchable {
		t.Fatalf("expected zip dataset Watchable=false, got true")
	}

	uploadBundle, err := LoadPath(zipPath, ir.SourceUpload, "uploaded")
	if err != nil {
		t.Fatalf("LoadPath upload: %v", err)
	}
	if uploadBundle.Summary.Watchable {
		t.Fatalf("expected upload dataset Watchable=false, got true")
	}

	filePath := filepath.Join(t.TempDir(), "chat.jsonl")
	if err := os.WriteFile(filePath, []byte(`{"role":"user","content":"hi"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fileBundle, err := LoadPath(filePath, "", "")
	if err != nil {
		t.Fatalf("LoadPath file: %v", err)
	}
	if !fileBundle.Summary.Watchable {
		t.Fatalf("expected local file dataset Watchable=true, got false")
	}

	dirPath := filepath.Dir(filePath)
	dirBundle, err := LoadPath(dirPath, "", "")
	if err != nil {
		t.Fatalf("LoadPath dir: %v", err)
	}
	if !dirBundle.Summary.Watchable {
		t.Fatalf("expected local dir dataset Watchable=true, got false")
	}
}

func TestRewardJSONMtimePriorityAndReloadPrismBenchTrials(t *testing.T) {
	jobDir := filepath.Join(t.TempDir(), "job_live_mtime")
	if err := os.MkdirAll(filepath.Join(jobDir, "trials", "tr_001", "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(jobDir, "trials", "tr_002", "logs"), 0o755); err != nil {
		t.Fatal(err)
	}

	_ = os.WriteFile(filepath.Join(jobDir, "job.json"), []byte(`{"id":"job_live_mtime","name":"Live Mtime Test","status":"running"}`), 0o644)
	_ = os.WriteFile(filepath.Join(jobDir, "manifest.lock.json"), []byte(`{"lock_digest":"dig1","trials":[{"trial_id":"tr_001","group_key":"g1","axes":{"model":"m1"}},{"trial_id":"tr_002","group_key":"g1","axes":{"model":"m1"}},{"trial_id":"tr_003","group_key":"g2","axes":{"model":"m2"}}]}`), 0o644)

	trialsJSONLPath := filepath.Join(jobDir, "trials.jsonl")
	trialsJSONL := `{"id":"tr_001","job_id":"job_live_mtime","status":"running","axes":{"model":"m1"}}` + "\n" +
		`{"id":"tr_002","job_id":"job_live_mtime","status":"running","axes":{"model":"m1"}}` + "\n"
	if err := os.WriteFile(trialsJSONLPath, []byte(trialsJSONL), 0o644); err != nil {
		t.Fatal(err)
	}
	baseTime := time.Now().Add(-10 * time.Second).Truncate(time.Second)
	_ = os.Chtimes(trialsJSONLPath, baseTime, baseTime)

	traceLine := func(tid, text string) string {
		return `{"seq":1,"ts":"2026-12-10T10:00:00Z","trial_id":"` + tid + `","stream":"llm","turn":1,"model":"m1","duration_ms":100,"request":{"messages":[{"role":"user","parts":[{"type":"text","text":"` + text + `"}]}]},"response":{"text":"ok"}}` + "\n"
	}
	_ = os.WriteFile(filepath.Join(jobDir, "trials", "tr_001", "logs", "llm_trace.jsonl"), []byte(traceLine("tr_001", "hello 1")), 0o644)
	_ = os.WriteFile(filepath.Join(jobDir, "trials", "tr_002", "logs", "llm_trace.jsonl"), []byte(traceLine("tr_002", "hello 2")), 0o644)

	// 1. Older reward.json on tr_002 must NOT override newer trials.jsonl "running".
	r2Path := filepath.Join(jobDir, "trials", "tr_002", "reward.json")
	_ = os.WriteFile(r2Path, []byte(`{"passed":true,"score":1.0}`), 0o644)
	oldTime := baseTime.Add(-5 * time.Second)
	_ = os.Chtimes(r2Path, oldTime, oldTime)

	// 2. Newer reward.json on tr_001 with status="pending_evaluation" must NOT flip from running.
	r1Path := filepath.Join(jobDir, "trials", "tr_001", "reward.json")
	_ = os.WriteFile(r1Path, []byte(`{"passed":false,"score":0.0,"status":"pending_evaluation"}`), 0o644)
	newerTime := baseTime.Add(5 * time.Second)
	_ = os.Chtimes(r1Path, newerTime, newerTime)

	bundle, err := LoadPath(jobDir, "", "")
	if err != nil {
		t.Fatalf("LoadPath: %v", err)
	}
	byID := map[string]*ir.TrialRecord{}
	for _, r := range bundle.Trials {
		byID[r.IR.Summary.ID] = r
	}
	if byID["tr_001"].IR.Summary.DisplayStatus != ir.StatusRunning {
		t.Fatalf("expected tr_001 pending_evaluation reward to stay running, got %q", byID["tr_001"].IR.Summary.DisplayStatus)
	}
	if byID["tr_002"].IR.Summary.DisplayStatus != ir.StatusRunning {
		t.Fatalf("expected tr_002 older reward.json not to override running, got %q", byID["tr_002"].IR.Summary.DisplayStatus)
	}

	// 3. Newer final reward.json on tr_001 (passed) and tr_002 (failed) MUST flip stale running status.
	_ = os.WriteFile(r1Path, []byte(`{"passed":true,"score":1.0}`), 0o644)
	_ = os.Chtimes(r1Path, newerTime.Add(time.Second), newerTime.Add(time.Second))
	_ = os.WriteFile(r2Path, []byte(`{"passed":false,"score":0.0}`), 0o644)
	_ = os.Chtimes(r2Path, newerTime.Add(time.Second), newerTime.Add(time.Second))

	// 4. Newly created trial dir tr_003 (not yet in trials.jsonl) should be reloadable via ReloadPrismBenchTrials.
	_ = os.MkdirAll(filepath.Join(jobDir, "trials", "tr_003", "logs"), 0o755)
	_ = os.WriteFile(filepath.Join(jobDir, "trials", "tr_003", "logs", "llm_trace.jsonl"), []byte(traceLine("tr_003", "brand new trial")), 0o644)

	_, recs, err := ReloadPrismBenchTrials(jobDir, "ds_test", []string{"tr_001", "tr_003"})
	if err != nil {
		t.Fatalf("ReloadPrismBenchTrials: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("expected exactly 2 reloaded trials, got %d", len(recs))
	}
	if recs[0].IR.Summary.ID != "tr_001" || recs[0].IR.Summary.DisplayStatus != ir.StatusPassed {
		t.Fatalf("expected tr_001 to flip to passed, got id=%q status=%q", recs[0].IR.Summary.ID, recs[0].IR.Summary.DisplayStatus)
	}
	if recs[1].IR.Summary.ID != "tr_003" || recs[1].IR.Summary.DisplayStatus != ir.StatusRunning || recs[1].IR.Summary.Axes["model"] != "m2" {
		t.Fatalf("expected tr_003 running with manifest axes model=m2, got %+v", recs[1].IR.Summary)
	}

	_, recs2, err := ReloadPrismBenchTrials(jobDir, "ds_test", []string{"tr_002"})
	if err != nil {
		t.Fatalf("ReloadPrismBenchTrials tr_002: %v", err)
	}
	if len(recs2) != 1 || recs2[0].IR.Summary.DisplayStatus != ir.StatusFailed {
		t.Fatalf("expected tr_002 to flip to failed, got %+v", recs2[0].IR.Summary)
	}
}

func TestPrismBenchUniversalEvalStatusAndObservations(t *testing.T) {
	jobDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(jobDir, "trials", "tr_eval_1", "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(jobDir, "trials", "tr_eval_stale", "logs"), 0o755); err != nil {
		t.Fatal(err)
	}

	_ = os.WriteFile(filepath.Join(jobDir, "job.json"), []byte(`{"id":"job_ueval","name":"Universal Eval Job","status":"completed"}`), 0o644)
	_ = os.WriteFile(filepath.Join(jobDir, "manifest.lock.json"), []byte(`{"lock_digest":"dig_ue","trials":[{"trial_id":"tr_eval_1","group_key":"g1","axes":{"model":"m1","benchmark":"kernel_opt"}},{"trial_id":"tr_eval_stale","group_key":"g1","axes":{"model":"m1","benchmark":"kernel_opt"}}]}`), 0o644)

	trialsJSONLPath := filepath.Join(jobDir, "trials.jsonl")
	trialsJSONL := `{"id":"tr_eval_1","job_id":"job_ueval","status":"completed","axes":{"model":"m1","benchmark":"kernel_opt"}}` + "\n" +
		`{"id":"tr_eval_stale","job_id":"job_ueval","status":"running","axes":{"model":"m1","benchmark":"kernel_opt"}}` + "\n"
	if err := os.WriteFile(trialsJSONLPath, []byte(trialsJSONL), 0o644); err != nil {
		t.Fatal(err)
	}
	baseTime := time.Now().Add(-10 * time.Second).Truncate(time.Second)
	_ = os.Chtimes(trialsJSONLPath, baseTime, baseTime)

	traceLine := func(tid string) string {
		return `{"seq":1,"ts":"2026-12-11T10:00:00Z","trial_id":"` + tid + `","stream":"llm","turn":1,"model":"m1","duration_ms":100,"request":{"messages":[{"role":"user","parts":[{"type":"text","text":"optimize kernel"}]}]},"response":{"text":"done"}}` + "\n"
	}
	_ = os.WriteFile(filepath.Join(jobDir, "trials", "tr_eval_1", "logs", "llm_trace.jsonl"), []byte(traceLine("tr_eval_1")), 0o644)
	_ = os.WriteFile(filepath.Join(jobDir, "trials", "tr_eval_stale", "logs", "llm_trace.jsonl"), []byte(traceLine("tr_eval_stale")), 0o644)

	// 1. reward.json with status="evaluated", metrics (structured + bare primitives), and milestones
	rewardJSON := `{
		"passed": false,
		"score": 2.41,
		"status": "evaluated",
		"primary_metric": "speedup",
		"metrics": {
			"speedup": {"kind": "number", "number": 2.41, "unit": "x", "direction": "higher", "baseline": 1.0},
			"correctness": true,
			"tier": "gold"
		},
		"milestones": [
			{"id": "ms_compile", "label": "Compiles", "order": 1, "achieved": true, "achieved_at_ms": 1200},
			{"id": "ms_2x", "label": "2x Speedup", "order": 2, "achieved": true, "value": 2.41, "max_value": 4.0, "achieved_at_ms": 4800, "detail": "AVX2 kernel"}
		]
	}`
	r1Path := filepath.Join(jobDir, "trials", "tr_eval_1", "reward.json")
	if err := os.WriteFile(r1Path, []byte(rewardJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	// Stale running trial with newer evaluated reward.json should also resolve to StatusEvaluated!
	rStalePath := filepath.Join(jobDir, "trials", "tr_eval_stale", "reward.json")
	if err := os.WriteFile(rStalePath, []byte(`{"passed":false,"score":1.85,"status":"evaluated","primary_metric":"speedup","metrics":{"speedup":{"value":1.85,"unit":"x"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	newerTime := baseTime.Add(5 * time.Second)
	_ = os.Chtimes(rStalePath, newerTime, newerTime)

	// 2. observations.jsonl mixing legacy float map AND new MetricValue objects + evaluator_id + milestones
	obsJSONL := strings.Join([]string{
		`{"id":"obs_legacy","trial_id":"tr_eval_1","job_id":"job_ueval","source":"llm","judge_id":"gpt-4o","score":0.9,"metrics":{"quality":0.92,"clarity":0.88},"rationale":"Legacy float metrics","created_at":"2026-12-11T10:01:00Z"}`,
		`{"id":"obs_new","trial_id":"tr_eval_1","job_id":"job_ueval","source":"script","evaluator_id":"bench_perf","input_scope":"deliverables","metrics":{"speedup":{"kind":"number","number":2.41,"unit":"x"},"correct":true,"grade":"A"},"milestones":[{"id":"ms_2x","label":"2x Speedup","achieved":true,"value":2.41,"achieved_at_ms":4800}],"rationale":"Structured MetricValue observation","created_at":"2026-12-11T10:02:00Z"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(jobDir, "observations.jsonl"), []byte(obsJSONL), 0o644); err != nil {
		t.Fatal(err)
	}

	bundle, err := LoadPath(jobDir, "", "")
	if err != nil {
		t.Fatalf("LoadPath: %v", err)
	}
	if bundle.Summary.EvaluatedCount != 2 || bundle.Summary.FailedCount != 0 || bundle.Summary.PassedCount != 0 {
		t.Fatalf("expected EvaluatedCount=2 FailedCount=0 PassedCount=0, got %+v", bundle.Summary)
	}
	if len(bundle.Jobs) != 1 || bundle.Jobs[0].EvaluatedCount != 2 || bundle.Jobs[0].FailedCount != 0 {
		t.Fatalf("expected JobSummary EvaluatedCount=2 FailedCount=0, got %+v", bundle.Jobs)
	}

	byID := map[string]*ir.TrialRecord{}
	for _, r := range bundle.Trials {
		byID[r.IR.Summary.ID] = r
	}

	// Verify normal completed evaluated trial
	tr1 := byID["tr_eval_1"].IR
	if tr1.Summary.DisplayStatus != ir.StatusEvaluated {
		t.Fatalf("expected tr_eval_1 status=evaluated, got %q", tr1.Summary.DisplayStatus)
	}
	if tr1.Summary.Passed != nil {
		t.Fatalf("expected tr_eval_1 Summary.Passed == nil for evaluated trial, got %v", *tr1.Summary.Passed)
	}
	if tr1.Summary.PrimaryMetric != "speedup" || tr1.Summary.PrimaryMetricValue == nil || tr1.Summary.PrimaryMetricValue.Number == nil || *tr1.Summary.PrimaryMetricValue.Number != 2.41 || tr1.Summary.PrimaryMetricValue.Unit != "x" {
		t.Fatalf("unexpected PrimaryMetric on tr_eval_1: %q %+v", tr1.Summary.PrimaryMetric, tr1.Summary.PrimaryMetricValue)
	}
	if tr1.Outcome.Reward == nil || len(tr1.Outcome.Reward.Metrics) != 3 || len(tr1.Outcome.Reward.Milestones) != 2 {
		t.Fatalf("unexpected Reward metrics/milestones: %+v", tr1.Outcome.Reward)
	}
	if tr1.Outcome.Reward.Metrics["correctness"].Bool == nil || !*tr1.Outcome.Reward.Metrics["correctness"].Bool {
		t.Fatalf("expected bare bool metric correctness=true, got %+v", tr1.Outcome.Reward.Metrics["correctness"])
	}
	if tr1.Outcome.Reward.Metrics["tier"].Text != "gold" {
		t.Fatalf("expected bare string metric tier=gold, got %+v", tr1.Outcome.Reward.Metrics["tier"])
	}

	// Verify stale running trial overridden by newer evaluated reward.json
	trStale := byID["tr_eval_stale"].IR
	if trStale.Summary.DisplayStatus != ir.StatusEvaluated || trStale.Summary.Passed != nil {
		t.Fatalf("expected tr_eval_stale to flip to evaluated with Passed=nil, got status=%q passed=%v", trStale.Summary.DisplayStatus, trStale.Summary.Passed)
	}
	if trStale.Summary.PrimaryMetricValue == nil || trStale.Summary.PrimaryMetricValue.Number == nil || *trStale.Summary.PrimaryMetricValue.Number != 1.85 {
		t.Fatalf("expected shorthand {value:1.85, unit:x} MetricValue to unmarshal, got %+v", trStale.Summary.PrimaryMetricValue)
	}

	// Verify BOTH legacy and new observations unmarshaled without dropping any record
	if len(tr1.Outcome.Observations) != 2 {
		t.Fatalf("expected 2 observations (legacy + new), got %d: %+v", len(tr1.Outcome.Observations), tr1.Outcome.Observations)
	}
	obsLegacy := tr1.Outcome.Observations[0]
	if obsLegacy.ID != "obs_legacy" || obsLegacy.Metrics["quality"].Number == nil || *obsLegacy.Metrics["quality"].Number != 0.92 {
		t.Fatalf("unexpected legacy observation: %+v", obsLegacy)
	}
	obsNew := tr1.Outcome.Observations[1]
	if obsNew.ID != "obs_new" || obsNew.EvaluatorID != "bench_perf" || obsNew.InputScope != "deliverables" {
		t.Fatalf("unexpected new observation metadata: %+v", obsNew)
	}
	if obsNew.Metrics["speedup"].Number == nil || *obsNew.Metrics["speedup"].Number != 2.41 || obsNew.Metrics["speedup"].Unit != "x" {
		t.Fatalf("unexpected new observation metrics: %+v", obsNew.Metrics)
	}
	if len(obsNew.Milestones) != 1 || obsNew.Milestones[0].ID != "ms_2x" || !obsNew.Milestones[0].Achieved {
		t.Fatalf("unexpected new observation milestones: %+v", obsNew.Milestones)
	}

	// Verify ReloadPrismBenchTrials also reports EvaluatedCount=1, FailedCount=0 for single evaluated trial
	jobSum, reloaded, err := ReloadPrismBenchTrials(jobDir, "ds_ue", []string{"tr_eval_1"})
	if err != nil {
		t.Fatalf("ReloadPrismBenchTrials: %v", err)
	}
	if len(reloaded) != 1 || jobSum.EvaluatedCount != 1 || jobSum.FailedCount != 0 || jobSum.PassedCount != 0 {
		t.Fatalf("unexpected ReloadPrismBenchTrials summary: %+v", jobSum)
	}
}

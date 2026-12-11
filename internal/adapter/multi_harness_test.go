package adapter_test

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prismtraj/prismtraj/internal/adapter"
	"github.com/prismtraj/prismtraj/internal/ir"
	"github.com/prismtraj/prismtraj/internal/replay"
)

// tinyPNGBytes is a valid 1x1 transparent PNG used for synthetic multimodal fixtures.
const tinyPNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII="

func writeTinyPNG(t *testing.T, p string) {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(tinyPNGBase64)
	if err != nil {
		t.Fatalf("decode tiny png: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir png dir: %v", err)
	}
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatalf("write png: %v", err)
	}
}

func TestAntigravityTranscriptAndBrainDir(t *testing.T) {
	brainRoot := t.TempDir()
	convDir := filepath.Join(brainRoot, "conv-0001-demo")
	logsDir := filepath.Join(convDir, ".system_generated", "logs")
	mediaFile := filepath.Join(logsDir, "media", "step_3_media_0.png")
	writeTinyPNG(t, mediaFile)

	compactLines := []string{
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-06-01T10:00:00Z","content":"System instructions."}`,
		`{"step_index":1,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-06-01T10:00:01Z","content":"<USER_REQUEST>\nFix greeting in /workspace/app/main.go\n</USER_REQUEST>"}`,
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-06-01T10:00:02Z","model":"model-a","input_tokens":1000,"cache_read_tokens":0,"output_tokens":120,"thinking":"Inspect main.go first.","tool_calls":[{"name":"read_file","args":{"Path":"\"/workspace/app/main.go\""}}]}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-06-01T10:00:03Z","content":"Created At: 2026-06-01T10:00:03Z\nCompleted At: 2026-06-01T10:00:04Z\n<truncated>","truncated_fields":["content"]}`,
	}
	fullLines := []string{
		compactLines[0],
		compactLines[1],
		compactLines[2],
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-06-01T10:00:03Z","content":"Created At: 2026-06-01T10:00:03Z\nCompleted At: 2026-06-01T10:00:05Z\nShowing lines 1-3 of 3\n1: package main\n2: \n3: const msg = \"old\"","media":[{"mime_type":"image/png","uri":"file://` + mediaFile + `"}]}`,
		`{"step_index":4,"source":"SYSTEM","type":"CHECKPOINT","status":"DONE","created_at":"2026-06-01T10:00:06Z","input_tokens":50,"cache_read_tokens":950,"output_tokens":80,"content":"# Resuming from a compaction\nRead main.go."}`,
		`{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-06-01T10:00:07Z","model":"model-a","input_tokens":200,"cache_read_tokens":1800,"output_tokens":140,"content":"Updating greeting now.","tool_calls":[{"name":"edit_file","args":{"Path":"\"/workspace/app/main.go\"","Edits":"[{\"Target\":\"const msg = \\\"old\\\"\",\"Replacement\":\"const msg = \\\"new\\\"\"}]"}},{"name":"run_command","args":{"CommandLine":"\"go test ./...\""}}]}`,
		`{"step_index":6,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-06-01T10:00:08Z","content":"Created At: 2026-06-01T10:00:08Z\nCompleted At: 2026-06-01T10:00:09Z\nApplied 1 edit."}`,
		`{"step_index":7,"source":"MODEL","type":"GENERIC","status":"ERROR","error":"tests failed","created_at":"2026-06-01T10:00:09Z","content":"Created At: 2026-06-01T10:00:09Z\nCompleted At: 2026-06-01T10:00:12Z\nCommand exited with code 1.\n\nCommand output:\nFAIL"}`,
	}

	compactPath := filepath.Join(logsDir, "transcript.jsonl")
	fullPath := filepath.Join(logsDir, "transcript_full.jsonl")
	if err := os.WriteFile(compactPath, []byte(strings.Join(compactLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, []byte(strings.Join(fullLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Opening brainRoot directory must discover 1 single TrialRecord (not hidden-dir skipped, not duplicated).
	bundle, err := adapter.LoadPath(brainRoot, ir.SourceDir, "agy-brain")
	if err != nil {
		t.Fatalf("LoadPath(brainRoot) error: %v", err)
	}
	if bundle.Summary.Format != ir.FormatAntigravity {
		t.Fatalf("expected format %q, got %q", ir.FormatAntigravity, bundle.Summary.Format)
	}
	if len(bundle.Trials) != 1 {
		t.Fatalf("expected 1 trial from AGY brain dir, got %d", len(bundle.Trials))
	}

	tr := bundle.Trials[0]
	sum := tr.IR.Summary
	if sum.Axes["harness"] != "antigravity" || sum.Axes["model"] != "model-a" {
		t.Fatalf("unexpected axes: %+v", sum.Axes)
	}
	if !strings.Contains(sum.Name, "Fix greeting") {
		t.Fatalf("expected readable <USER_REQUEST> title, got %q", sum.Name)
	}
	if sum.Metrics.Turns != 2 {
		t.Fatalf("expected 2 PLANNER_RESPONSE turns, got %d", sum.Metrics.Turns)
	}
	if sum.Metrics.ToolCalls != 3 || sum.Metrics.ToolErrors != 1 {
		t.Fatalf("expected 3 tool calls and 1 error, got calls=%d errors=%d", sum.Metrics.ToolCalls, sum.Metrics.ToolErrors)
	}
	if sum.Metrics.CacheHitRate <= 0.5 {
		t.Fatalf("expected cache hit rate > 0.5, got %v", sum.Metrics.CacheHitRate)
	}
	if len(tr.RawRecords) != len(fullLines) {
		t.Fatalf("expected %d raw records from transcript_full.jsonl, got %d", len(fullLines), len(tr.RawRecords))
	}

	// Verify compaction segment boundary from CHECKPOINT.
	segs := tr.IR.Conversations[0].Segments
	if len(segs) != 2 || segs[1].BoundaryKind != ir.BoundaryCompaction {
		t.Fatalf("expected 2 segments with compaction boundary, got %d segments", len(segs))
	}

	// Verify tool_result duration (2000ms for step 3) and inlined multimodal image.
	var foundImg bool
	var foundObservedDur bool
	for _, seg := range segs {
		for _, m := range seg.Messages {
			if m.Role == "tool" && m.DurationMS == 2000 && !m.DurationEstimated {
				foundObservedDur = true
			}
			for _, b := range m.Blocks {
				if b.Type == "image_ref" && strings.HasPrefix(b.URL, "data:image/png;base64,") {
					foundImg = true
				}
			}
		}
	}
	if !foundObservedDur {
		t.Fatalf("expected observed 2000ms tool duration from Created At / Completed At")
	}
	if !foundImg {
		t.Fatalf("expected inlined data:image/png image_ref block from AGY media")
	}

	// 2. Opening compact transcript.jsonl directly must automatically prefer sibling transcript_full.jsonl.
	singleBundle, err := adapter.LoadPath(compactPath, ir.SourceFile, "compact")
	if err != nil {
		t.Fatalf("LoadPath(compactPath) error: %v", err)
	}
	if len(singleBundle.Trials) != 1 || len(singleBundle.Trials[0].RawRecords) != len(fullLines) {
		t.Fatalf("expected sibling transcript_full.jsonl preference, got %d records", len(singleBundle.Trials[0].RawRecords))
	}

	// 3. Verify replay works cleanly on AGY read_file + edit_file(Edits[]).
	rep := replay.BuildChangesReport(tr)
	if rep.MutatedFiles != 1 {
		t.Fatalf("expected 1 mutated file in AGY replay, got %d (files=%+v)", rep.MutatedFiles, rep.Files)
	}
	if !strings.Contains(rep.Files[0].FinalContent, `const msg = "new"`) {
		t.Fatalf("expected AGY edit_file applied cleanly, got final=%q", rep.Files[0].FinalContent)
	}
}

func TestCodexCompactionTurnsModelAndMultimodal(t *testing.T) {
	dir := t.TempDir()
	fp := filepath.Join(dir, "rollout-2026-06-01-test.jsonl")

	lines := []string{
		`{"timestamp":"2026-06-01T10:00:00Z","type":"session_meta","payload":{"id":"codex-ses-1","cwd":"/workspace/app","base_instructions":{"text":"You are a coding agent.","provenance":{"model":"model-a"}}}}`,
		`{"timestamp":"2026-06-01T10:00:01Z","type":"turn_context","payload":{"model":"model-a","cwd":"/workspace/app"}}`,
		`{"timestamp":"2026-06-01T10:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Inspect this screenshot and fix the button"},{"type":"input_image","image_url":"data:image/png;base64,` + tinyPNGBase64 + `"}]}}`,
		// Single LLM turn consisting of reasoning + assistant text + 2 parallel function_calls.
		`{"timestamp":"2026-06-01T10:00:03Z","type":"response_item","payload":{"type":"reasoning","summary":[{"text":"Checking layout files."}]}}`,
		`{"timestamp":"2026-06-01T10:00:03Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Let me inspect two files."}]}}`,
		`{"timestamp":"2026-06-01T10:00:03Z","type":"response_item","payload":{"type":"function_call","name":"exec_command","call_id":"call_1","arguments":"{\"cmd\":\"ls\"}"}}`,
		`{"timestamp":"2026-06-01T10:00:03Z","type":"response_item","payload":{"type":"function_call","name":"exec_command","call_id":"call_2","arguments":"{\"cmd\":\"pwd\"}"}}`,
		`{"timestamp":"2026-06-01T10:00:04Z","type":"token_usage_record","payload":{"response_id":"resp_1","model":"model-a","usage":{"input_tokens":2000,"cached_input_tokens":500,"cache_write_input_tokens":100,"output_tokens":150,"reasoning_output_tokens":40}}}`,
		`{"timestamp":"2026-06-01T10:00:05Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call_1","output":"Wall time: 0.120 seconds\nOutput:\nmain.go"}}`,
		`{"timestamp":"2026-06-01T10:00:05Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call_2","output":"Wall time: 0.050 seconds\nOutput:\n/workspace/app"}}`,
		// Duplicate token_count event for the same turn — must NOT double-count!
		`{"timestamp":"2026-06-01T10:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":2000,"cached_input_tokens":500,"output_tokens":150,"reasoning_output_tokens":40},"total_token_usage":{"input_tokens":2000,"cached_input_tokens":500,"output_tokens":150,"reasoning_output_tokens":40}}}}`,
		// Compaction boundary.
		`{"timestamp":"2026-06-01T10:00:06Z","type":"compacted","payload":{"window_number":1,"message":"Compacted history summary."}}`,
		// Second LLM turn after compaction.
		`{"timestamp":"2026-06-01T10:00:07Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"All fixed!"}]}}`,
		`{"timestamp":"2026-06-01T10:00:08Z","type":"token_usage_record","payload":{"response_id":"resp_2","model":"model-a","usage":{"input_tokens":1000,"cached_input_tokens":800,"output_tokens":60,"reasoning_output_tokens":10}}}`,
	}
	if err := os.WriteFile(fp, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	bundle, err := adapter.LoadPath(fp, ir.SourceFile, "codex")
	if err != nil {
		t.Fatalf("LoadPath(codex) error: %v", err)
	}
	tr := bundle.Trials[0]
	sum := tr.IR.Summary
	if sum.Format != ir.FormatCodexCLI {
		t.Fatalf("expected format %q, got %q", ir.FormatCodexCLI, sum.Format)
	}
	if sum.Metrics.Turns != 2 {
		t.Fatalf("expected 2 LLM turns (not double-counted per function_call), got %d", sum.Metrics.Turns)
	}
	if sum.Metrics.InputTokens != 3000 || sum.Metrics.CachedTokens != 1300 || sum.Metrics.OutputTokens != 210 {
		t.Fatalf("unexpected token totals (double-counted?): in=%d cached=%d out=%d",
			sum.Metrics.InputTokens, sum.Metrics.CachedTokens, sum.Metrics.OutputTokens)
	}
	if sum.Axes["model"] != "model-a" || sum.Axes["harness"] != "codex-cli" || sum.Axes["cwd"] != "app" {
		t.Fatalf("unexpected axes: %+v", sum.Axes)
	}
	if !strings.Contains(sum.Name, "app · Inspect this screenshot") {
		t.Fatalf("expected readable cwd + prompt name, got %q", sum.Name)
	}
	segs := tr.IR.Conversations[0].Segments
	if len(segs) != 2 || segs[1].BoundaryKind != ir.BoundaryCompaction || segs[1].CompactionSummary != "Compacted history summary." {
		t.Fatalf("expected compaction boundary segment, got %+v", segs)
	}
	var foundImg bool
	for _, m := range segs[0].Messages {
		for _, b := range m.Blocks {
			if b.Type == "image_ref" && b.MediaType == "image/png" && strings.HasPrefix(b.URL, "data:image/png;base64,") {
				foundImg = true
			}
		}
	}
	if !foundImg {
		t.Fatalf("expected input_image parsed into image_ref block")
	}
}

func TestClaudeCodeMultimodalCompactAndSubagents(t *testing.T) {
	dir := t.TempDir()
	sessionID := "cc-session-001"
	fp := filepath.Join(dir, sessionID+".jsonl")

	lines := []string{
		`{"type":"queue-operation","operation":"enqueue","sessionId":"` + sessionID + `","timestamp":"2026-06-01T10:00:00Z"}`,
		`{"type":"user","sessionId":"` + sessionID + `","uuid":"u1","cwd":"/workspace/app","timestamp":"2026-06-01T10:00:01Z","message":{"role":"user","content":[{"type":"text","text":"Check this UI mockup"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + tinyPNGBase64 + `"}}]}}`,
		`{"type":"assistant","sessionId":"` + sessionID + `","uuid":"a1","cwd":"/workspace/app","timestamp":"2026-06-01T10:00:02Z","message":{"id":"msg_1","role":"assistant","model":"model-b","content":[{"type":"thinking","thinking":"Inspecting screenshot","signature":"sig123"}],"usage":{"input_tokens":100,"cache_read_input_tokens":400,"cache_creation_input_tokens":50,"cache_creation":{"ephemeral_1h_input_tokens":25},"output_tokens":10}}}`,
		`{"type":"assistant","sessionId":"` + sessionID + `","uuid":"a2","cwd":"/workspace/app","timestamp":"2026-06-01T10:00:03Z","message":{"id":"msg_1","role":"assistant","model":"model-b","stop_reason":"tool_use","content":[{"type":"tool_use","id":"tu_1","name":"Read","input":{"file_path":"/workspace/app/preview.png"}}],"usage":{"input_tokens":100,"cache_read_input_tokens":400,"cache_creation_input_tokens":50,"output_tokens":45}}}`,
		`{"type":"user","sessionId":"` + sessionID + `","uuid":"u2","cwd":"/workspace/app","timestamp":"2026-06-01T10:00:04Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu_1","content":[{"type":"text","text":"Loaded preview.png"},{"type":"image","source":{"type":"url","media_type":"image/png","url":"https://example.com/preview.png"}}]}]}}`,
		`{"type":"system","subtype":"compact_boundary","sessionId":"` + sessionID + `","uuid":"s1","timestamp":"2026-06-01T10:00:05Z","content":"Conversation compacted","compactMetadata":{"trigger":"auto","preTokens":120000}}`,
		`{"type":"assistant","sessionId":"` + sessionID + `","uuid":"a3","cwd":"/workspace/app","timestamp":"2026-06-01T10:00:06Z","message":{"id":"msg_2","role":"assistant","model":"model-b","stop_reason":"end_turn","content":[{"type":"text","text":"Looks good!"}],"usage":{"input_tokens":50,"cache_read_input_tokens":450,"cache_creation_input_tokens":0,"output_tokens":20}}}`,
		`{"type":"cost-state","sessionId":"` + sessionID + `","totalCostUSD":0.0125}`,
	}
	if err := os.WriteFile(fp, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Add sibling subagent JSONL
	subPath := filepath.Join(dir, sessionID, "subagents", "agent-helper.jsonl")
	if err := os.MkdirAll(filepath.Dir(subPath), 0o755); err != nil {
		t.Fatal(err)
	}
	subLines := []string{
		`{"type":"user","sessionId":"` + sessionID + `","uuid":"su1","timestamp":"2026-06-01T10:00:03Z","message":{"role":"user","content":"Check styles"}}`,
		`{"type":"assistant","sessionId":"` + sessionID + `","uuid":"sa1","timestamp":"2026-06-01T10:00:04Z","message":{"id":"smsg_1","role":"assistant","model":"model-b","content":[{"type":"text","text":"Styles OK"}],"usage":{"input_tokens":100,"cache_read_input_tokens":0,"output_tokens":15}}}`,
	}
	if err := os.WriteFile(subPath, []byte(strings.Join(subLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	bundle, err := adapter.LoadPath(fp, ir.SourceFile, "claude")
	if err != nil {
		t.Fatalf("LoadPath(claude) error: %v", err)
	}
	tr := bundle.Trials[0]
	sum := tr.IR.Summary
	if sum.Format != ir.FormatClaudeCode {
		t.Fatalf("expected format %q, got %q", ir.FormatClaudeCode, sum.Format)
	}
	if sum.Axes["harness"] != "claude-code" || sum.Axes["model"] != "model-b" || sum.Axes["cwd"] != "app" {
		t.Fatalf("unexpected axes: %+v", sum.Axes)
	}
	if !strings.Contains(sum.Name, "app · Check this UI mockup") {
		t.Fatalf("expected readable title, got %q", sum.Name)
	}
	if sum.Metrics.CostNative != 0.0125 {
		t.Fatalf("expected cost-state fallback 0.0125, got %v", sum.Metrics.CostNative)
	}
	if sum.Metrics.OutputTokens != 80 { // 45 (updated streaming chunk) + 20 + 15 subagent
		t.Fatalf("expected 80 output tokens (with streaming chunk update), got %d", sum.Metrics.OutputTokens)
	}
	if sum.Metrics.CacheWrite1hTokens != 25 {
		t.Fatalf("expected 25 cache_write_1h_tokens, got %d", sum.Metrics.CacheWrite1hTokens)
	}
	if len(tr.IR.Conversations) != 2 {
		t.Fatalf("expected main + 1 subagent conversation, got %d", len(tr.IR.Conversations))
	}
	mainSegs := tr.IR.Conversations[0].Segments
	if len(mainSegs) != 2 || mainSegs[1].BoundaryKind != ir.BoundaryCompaction {
		t.Fatalf("expected compact_boundary to create 2nd segment, got %d segments", len(mainSegs))
	}

	// Verify base64 user image AND nested tool_result URL image.
	var hasDataImg, hasToolResultURLImg bool
	for _, m := range mainSegs[0].Messages {
		for _, b := range m.Blocks {
			if b.Type == "image_ref" && strings.HasPrefix(b.URL, "data:image/png;base64,") {
				hasDataImg = true
			}
			if m.Role == "tool" && b.Type == "image_ref" && b.URL == "https://example.com/preview.png" {
				hasToolResultURLImg = true
			}
		}
	}
	if !hasDataImg || !hasToolResultURLImg {
		t.Fatalf("expected both user base64 image (%v) and tool_result URL image (%v)", hasDataImg, hasToolResultURLImg)
	}
}

func TestATIFMultimodalAndLocalImageInlining(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "assets", "screen.png")
	writeTinyPNG(t, imgPath)

	// Also create a PNG outside dir to ensure path traversal is blocked!
	outsideDir := t.TempDir()
	outsidePNG := filepath.Join(outsideDir, "secret.png")
	writeTinyPNG(t, outsidePNG)
	relEscape, err := filepath.Rel(dir, outsidePNG)
	if err != nil {
		t.Fatal(err)
	}

	atifPath := filepath.Join(dir, "trajectory.json")
	doc := map[string]any{
		"schema_version": "ATIF-v1.6",
		"session_id":     "atif-mm-001",
		"agent":          map[string]any{"name": "demo-agent", "model_name": "model-v"},
		"steps": []any{
			map[string]any{
				"step_id":   1,
				"timestamp": "2026-06-01T10:00:00Z",
				"source":    "user",
				"message": []any{
					map[string]any{"type": "text", "text": "Analyze this local screenshot"},
					map[string]any{"type": "image", "source": map[string]any{"media_type": "image/png", "path": "assets/screen.png"}},
					map[string]any{"type": "image", "source": map[string]any{"media_type": "image/png", "path": relEscape}},
				},
			},
			map[string]any{
				"step_id":           2,
				"timestamp":         "2026-06-01T10:00:02Z",
				"source":            "agent",
				"reasoning_content": "Capturing updated view",
				"message":           []any{map[string]any{"type": "text", "text": "Taking screenshot"}},
				"tool_calls": []any{
					map[string]any{"tool_call_id": "tc_1", "function_name": "screenshot", "arguments": map[string]any{"full_page": true}},
				},
				"observation": map[string]any{
					"results": []any{
						map[string]any{
							"source_call_id": "tc_1",
							"content": []any{
								map[string]any{"type": "text", "text": "Captured 1x1 preview"},
								map[string]any{"type": "image", "source": map[string]any{"media_type": "image/png", "data": tinyPNGBase64}},
								map[string]any{"type": "image", "source": map[string]any{"media_type": "image/jpeg", "url": "https://example.com/after.jpg"}},
							},
						},
					},
				},
				"metrics": map[string]any{
					"prompt_tokens":     500,
					"completion_tokens": 80,
					"cached_tokens":     250,
				},
			},
		},
	}
	raw, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(atifPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	bundle, err := adapter.LoadPath(atifPath, ir.SourceFile, "atif-mm")
	if err != nil {
		t.Fatalf("LoadPath(atif-mm) error: %v", err)
	}
	if bundle.Summary.Format != ir.FormatATIFV1 {
		t.Fatalf("expected format %q, got %q", ir.FormatATIFV1, bundle.Summary.Format)
	}
	msgs := bundle.Trials[0].IR.Conversations[0].Segments[0].Messages
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(msgs))
	}

	// Step 1: local safe path must be inlined as data:image/png;base64,..., traversal path must NOT be inlined.
	var inlinedSafe, blockedEscape bool
	for _, b := range msgs[0].Blocks {
		if b.Type == "image_ref" {
			if strings.HasPrefix(b.URL, "data:image/png;base64,") {
				inlinedSafe = true
			}
			if b.URL == relEscape {
				blockedEscape = true
			}
		}
	}
	if !inlinedSafe {
		t.Fatalf("expected safe local ATIF image path to be inlined as data URL")
	}
	if !blockedEscape {
		t.Fatalf("expected parent-dir traversal image path NOT to be inlined")
	}

	// Step 2: observation.results[].content ContentPart[] -> tool_result text + base64 image + remote URL image.
	var hasObsText, hasObsDataImg, hasObsURLImg bool
	for _, b := range msgs[1].Blocks {
		if b.Type == "tool_result" && b.ToolName == "screenshot" && b.Content == "Captured 1x1 preview" {
			hasObsText = true
		}
		if b.Type == "image_ref" && strings.HasPrefix(b.URL, "data:image/png;base64,") {
			hasObsDataImg = true
		}
		if b.Type == "image_ref" && b.URL == "https://example.com/after.jpg" && b.MediaType == "image/jpeg" {
			hasObsURLImg = true
		}
	}
	if !hasObsText || !hasObsDataImg || !hasObsURLImg {
		t.Fatalf("expected ATIF observation ContentPart[] text (%v), base64 image (%v), and URL image (%v)",
			hasObsText, hasObsDataImg, hasObsURLImg)
	}
}

func TestAntigravitySubagentLinkingAndBrainDedup(t *testing.T) {
	brainRoot := t.TempDir()
	parentID := "aaaa1111-1111-4111-8111-111111111111"
	subID := "bbbb2222-2222-4222-8222-222222222222"

	parentLogs := filepath.Join(brainRoot, parentID, ".system_generated", "logs")
	subLogs := filepath.Join(brainRoot, subID, ".system_generated", "logs")
	if err := os.MkdirAll(parentLogs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(subLogs, 0o755); err != nil {
		t.Fatal(err)
	}

	parentLines := []string{
		`{"step_index":0,"source":"USER","type":"USER_INPUT","status":"DONE","created_at":"2026-12-10T10:00:00Z","content":"<USER_REQUEST>\nDelegate analysis\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T10:00:01Z","model":"model-a","input_tokens":500,"cache_read_tokens":200,"output_tokens":60,"tool_calls":[{"name":"invoke_subagent","args":{"Role":"Backend Researcher","Prompt":"Inspect parser","TypeName":"self"}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-10T10:00:02Z","content":"Created At: 2026-12-10T10:00:01Z\nCompleted At: 2026-12-10T10:00:02Z\nCreated the following subagent:\n{\n  \"conversationId\": \"` + subID + `\"\n}"}`,
		`{"step_index":3,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-10T10:00:10Z","content":"[Message] sender=` + subID + ` content=All done!"}`,
	}
	subLines := []string{
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-10T10:00:02Z","content":"Inspect parser"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T10:00:03Z","model":"model-a","input_tokens":300,"cache_read_tokens":100,"output_tokens":40,"content":"Finished inspecting parser."}`,
	}
	if err := os.WriteFile(filepath.Join(parentLogs, "transcript_full.jsonl"), []byte(strings.Join(parentLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subLogs, "transcript_full.jsonl"), []byte(strings.Join(subLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Loading brainRoot should merge subID under parentID and expose 1 root trial (deduplicated!).
	bundle, err := adapter.LoadPath(brainRoot, ir.SourceDir, "agy-brain")
	if err != nil {
		t.Fatalf("LoadPath(brainRoot) error: %v", err)
	}
	if len(bundle.Trials) != 1 {
		t.Fatalf("expected 1 root trial (subagent deduplicated under parent), got %d", len(bundle.Trials))
	}
	tr := bundle.Trials[0]
	if len(tr.IR.Conversations) != 2 {
		t.Fatalf("expected 2 conversations (main + subagent-1), got %d", len(tr.IR.Conversations))
	}
	subConv := tr.IR.Conversations[1]
	if subConv.ID != "subagent-1" || subConv.IsMain || subConv.ParentConvID != "main" {
		t.Fatalf("unexpected subagent metadata: %+v", subConv)
	}
	if subConv.AgentRole != "Backend Researcher" || subConv.SpawnMsgRef != "m/0/1" || subConv.CollectMsgRef != "m/0/3" {
		t.Fatalf("expected role/spawn/collect anchors, got role=%q spawn=%q collect=%q", subConv.AgentRole, subConv.SpawnMsgRef, subConv.CollectMsgRef)
	}

	// Verify invoke_subagent tool_use block was stamped with subagent_id="subagent-1".
	spawnMsg := tr.IR.Conversations[0].Segments[0].Messages[1]
	ti, _ := spawnMsg.Blocks[0].ToolInput.(map[string]any)
	if ti["subagent_id"] != "subagent-1" {
		t.Fatalf("expected subagent_id='subagent-1' stamped on invoke_subagent tool_input, got %+v", ti)
	}

	// Also verify loading the single parent transcript file directly attaches sibling subagent!
	singleBundle, err := adapter.LoadPath(filepath.Join(parentLogs, "transcript_full.jsonl"), ir.SourceFile, "single")
	if err != nil {
		t.Fatalf("LoadPath(single parent) error: %v", err)
	}
	if len(singleBundle.Trials[0].IR.Conversations) != 2 {
		t.Fatalf("expected single parent file load to attach sibling subagent, got %d conversations", len(singleBundle.Trials[0].IR.Conversations))
	}
}

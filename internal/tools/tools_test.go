package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prismtraj/prismtraj/internal/index"
	"github.com/prismtraj/prismtraj/internal/ir"
)

func buildTestManager(t *testing.T) (*index.Manager, string, string) {
	t.Helper()
	mgr, err := index.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()

	// Trial A: ATIF v1 trajectory with thinking, Read, Edit, failing Bash, and retry
	trialA := `{
  "schema_version": "ATIF-v1.6",
  "session_id": "tr_alpha",
  "agent": {"name": "test-agent", "model_name": "model-x"},
  "final_metrics": {"total_prompt_tokens": 1200, "total_completion_tokens": 300, "total_cost_usd": 0.012},
  "steps": [
    {"step_id": 1, "source": "user", "message": "Fix the division by zero bug in math.py"},
    {
      "step_id": 2,
      "source": "agent",
      "reasoning_content": "I should inspect math.py first and run pytest to reproduce the failure.",
      "message": "Reading math.py now.",
      "tool_calls": [
        {"tool_call_id": "c1", "function_name": "Read", "arguments": {"file_path": "src/math.py"}}
      ],
      "observation": {
        "results": [
          {"source_call_id": "c1", "content": "def div(a, b):\n    return a / b\n"}
        ]
      }
    },
    {
      "step_id": 3,
      "source": "agent",
      "message": "Editing src/math.py and running tests.",
      "tool_calls": [
        {"tool_call_id": "c2", "function_name": "Edit", "arguments": {"file_path": "src/math.py", "old_string": "return a / b", "new_string": "return a / b if b != 0 else 0"}},
        {"tool_call_id": "c3", "function_name": "Bash", "arguments": {"command": "pytest -q tests/test_math.py"}}
      ],
      "observation": {
        "results": [
          {"source_call_id": "c2", "content": "ok"},
          {"source_call_id": "c3", "content": "` + strings.Repeat("setup line\\n", 120) + `FAILED tests/test_math.py::test_zero - AssertionError: expected None got 0\n"}
        ]
      }
    }
  ]
}`

	// Trial B: diverges at step 3 with a different edit returning None
	trialB := `{
  "schema_version": "ATIF-v1.6",
  "session_id": "tr_beta",
  "agent": {"name": "test-agent", "model_name": "model-y"},
  "final_metrics": {"total_prompt_tokens": 1100, "total_completion_tokens": 280, "total_cost_usd": 0.010},
  "steps": [
    {"step_id": 1, "source": "user", "message": "Fix the division by zero bug in math.py"},
    {
      "step_id": 2,
      "source": "agent",
      "message": "Reading math.py now.",
      "tool_calls": [
        {"tool_call_id": "c1", "function_name": "Read", "arguments": {"file_path": "src/math.py"}}
      ],
      "observation": {
        "results": [
          {"source_call_id": "c1", "content": "def div(a, b):\n    return a / b\n"}
        ]
      }
    },
    {
      "step_id": 3,
      "source": "agent",
      "message": "Returning None when b == 0.",
      "tool_calls": [
        {"tool_call_id": "c2", "function_name": "Write", "arguments": {"file_path": "src/math.py", "content": "def div(a, b):\n    return None if b == 0 else a / b\n"}}
      ],
      "observation": {
        "results": [
          {"source_call_id": "c2", "content": "wrote src/math.py"}
        ]
      }
    }
  ]
}`

	pA := filepath.Join(dir, "tr_alpha.json")
	pB := filepath.Join(dir, "tr_beta.json")
	if err := os.WriteFile(pA, []byte(trialA), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pB, []byte(trialB), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.MountPath(pA, "", "alpha"); err != nil {
		t.Fatalf("mount alpha: %v", err)
	}
	if _, err := mgr.MountPath(pB, "", "beta"); err != nil {
		t.Fatalf("mount beta: %v", err)
	}

	var idA, idB string
	for _, rec := range mgr.ListAllTrialRecords() {
		if strings.Contains(rec.IR.Summary.SourcePath, "tr_alpha") {
			idA = rec.IR.Summary.ID
		}
		if strings.Contains(rec.IR.Summary.SourcePath, "tr_beta") {
			idB = rec.IR.Summary.ID
		}
	}
	if idA == "" || idB == "" {
		t.Fatalf("expected both trials mounted, got idA=%q idB=%q", idA, idB)
	}
	return mgr, idA, idB
}

func TestRegistryProjectionsAndScopes(t *testing.T) {
	mgr, _, _ := buildTestManager(t)
	reg := NewRegistry(mgr)

	readSpecs := reg.Specs(ReadOnlyScopes())
	allSpecs := reg.Specs(AllScopes())
	if len(allSpecs) <= len(readSpecs) {
		t.Fatalf("expected AllScopes (%d) > ReadOnlyScopes (%d)", len(allSpecs), len(readSpecs))
	}
	if len(reg.MCPTools(ReadOnlyScopes())) != len(readSpecs) ||
		len(reg.OpenAITools(ReadOnlyScopes())) != len(readSpecs) ||
		len(reg.AnthropicTools(ReadOnlyScopes())) != len(readSpecs) {
		t.Fatalf("all single-source projections must have identical tool counts")
	}

	// Scope enforcement: mount_dataset must be rejected under ReadOnlyScopes.
	res := reg.Call("mount_dataset", json.RawMessage(`{"path":"/tmp"}`), ReadOnlyScopes())
	if !res.IsError || !strings.Contains(res.ErrorText, "requires scope") {
		t.Fatalf("expected scope error for mount_dataset on ReadOnlyScopes, got: %+v", res)
	}
}

func TestClipHeadTailPreservesTraceback(t *testing.T) {
	raw := "pytest -q\n" + strings.Repeat("verbose log line\n", 200) + "AssertionError: expected None got 0"
	clipped, truncated := ClipHeadTail(raw, 260, 0.30)
	if !truncated {
		t.Fatal("expected truncation")
	}
	if !strings.HasPrefix(clipped, "pytest -q") {
		t.Fatalf("head not preserved: %q", clipped[:40])
	}
	if !strings.HasSuffix(clipped, "AssertionError: expected None got 0") {
		t.Fatalf("tail traceback not preserved: %q", clipped[len(clipped)-80:])
	}
}

func TestDeepToolsAndEvidenceVerification(t *testing.T) {
	mgr, idA, idB := buildTestManager(t)
	reg := NewRegistry(mgr)

	// 1. L0: get_trial_digest
	digestRes := reg.Call("get_trial_digest", mustRaw(map[string]any{"trial_id": idA}), ReadOnlyScopes())
	if digestRes.IsError {
		t.Fatalf("get_trial_digest failed: %s", digestRes.ErrorText)
	}
	if digestRes.Meta == nil || digestRes.Meta.ApproxTokens <= 0 {
		t.Fatalf("expected populated ResponseMeta, got %+v", digestRes.Meta)
	}
	digestJSON := digestRes.TextPayload()
	if !strings.Contains(digestJSON, "ev:"+idA+"@") || !strings.Contains(digestJSON, "src/math.py") {
		t.Fatalf("digest missing canonical ev: refs or file index:\n%s", digestJSON)
	}

	// 2. L1: get_message_window (thinking collapsed by default, tail traceback preserved)
	recA, _ := mgr.GetTrial(idA)
	var firstAssistRef, toolResultRef string
	var toolResultBlockIdx int
	for _, m := range flattenConvMessages(selectConversation(recA.IR, "")) {
		if m.Role == "assistant" && firstAssistRef == "" {
			firstAssistRef = m.Ref
		}
		for idx, b := range m.Blocks {
			if b.Type == "tool_result" && strings.Contains(b.Content, "AssertionError") {
				toolResultRef = m.Ref
				toolResultBlockIdx = idx
			}
		}
	}
	if firstAssistRef == "" || toolResultRef == "" {
		t.Fatalf("failed to find expected refs: assist=%q toolRes=%q", firstAssistRef, toolResultRef)
	}

	winRes := reg.Call("get_message_window", mustRaw(map[string]any{
		"trial_id":  idA,
		"msg_ref":   toolResultRef,
		"before":    3,
		"after":     1,
		"max_chars": 400,
	}), ReadOnlyScopes())
	if winRes.IsError {
		t.Fatalf("get_message_window failed: %s", winRes.ErrorText)
	}
	winText := winRes.TextPayload()
	if !strings.Contains(winText, "thinking collapsed") {
		t.Fatalf("expected thinking collapsed by default:\n%s", winText)
	}
	if !strings.Contains(winText, "AssertionError: expected None got 0") {
		t.Fatalf("expected head+tail clipping to preserve tail AssertionError:\n%s", winText)
	}

	// 3. L2: get_block_content via full ev: block_ref
	blockURI := BlockRefURI(idA, toolResultRef, toolResultBlockIdx)
	blkRes := reg.Call("get_block_content", mustRaw(map[string]any{
		"block_ref":  blockURI,
		"start_line": 115,
		"end_line":   125,
	}), ReadOnlyScopes())
	if blkRes.IsError {
		t.Fatalf("get_block_content failed: %s", blkRes.ErrorText)
	}
	if !strings.Contains(blkRes.TextPayload(), "AssertionError: expected None got 0") {
		t.Fatalf("expected AssertionError in tail lines:\n%s", blkRes.TextPayload())
	}

	// 4. L1/L2: get_file_diff
	diffRes := reg.Call("get_file_diff", mustRaw(map[string]any{
		"trial_id": idA,
		"path":     "src/math.py",
	}), ReadOnlyScopes())
	if diffRes.IsError {
		t.Fatalf("get_file_diff failed: %s", diffRes.ErrorText)
	}
	if !strings.Contains(diffRes.TextPayload(), "if b != 0 else 0") {
		t.Fatalf("expected edited line in diff:\n%s", diffRes.TextPayload())
	}

	// 5. compare_trial_pair
	cmpRes := reg.Call("compare_trial_pair", mustRaw(map[string]any{
		"trial_a_id": idA,
		"trial_b_id": idB,
	}), ReadOnlyScopes())
	if cmpRes.IsError {
		t.Fatalf("compare_trial_pair failed: %s", cmpRes.ErrorText)
	}
	cmpText := cmpRes.TextPayload()
	if !strings.Contains(cmpText, `"is_divergence": true`) || !strings.Contains(cmpText, `"same_final_content": false`) {
		t.Fatalf("expected divergence and differing file content:\n%s", cmpText)
	}

	// 6. verify_citations (markdown extraction + quote verification + hallucination catch)
	mdReport := "Alpha edited [src/math.py](" + DiffRefURI(idA, "src/math.py") + ") and hit [pytest failure](" + blockURI + "), while hallucinating [fake step](ev:" + idA + "@m/0/999)."
	verRes := reg.Call("verify_citations", mustRaw(map[string]any{
		"markdown": mdReport,
		"citations": []map[string]any{
			{"ref": blockURI, "quote": "AssertionError: expected None got 0"},
			{"ref": blockURI, "quote": "this text definitely does not exist"},
		},
	}), ReadOnlyScopes())
	if verRes.IsError {
		t.Fatalf("verify_citations failed: %s", verRes.ErrorText)
	}
	verText := verRes.TextPayload()
	if !strings.Contains(verText, `"valid_count": 4`) || !strings.Contains(verText, `"invalid_count": 1`) || !strings.Contains(verText, `"quote_mismatch_count": 1`) {
		t.Fatalf("unexpected verification counts:\n%s", verText)
	}
}

func TestConvScopedRefsAndCurationLifecycle(t *testing.T) {
	mgr, idA, _ := buildTestManager(t)
	rec, _ := mgr.GetTrial(idA)

	// Attach a synthetic subagent with colliding m/0/0 and m/0/1 refs to prove conv-scoping works end-to-end.
	rec.IR.Conversations = append(rec.IR.Conversations, ir.Conversation{
		ID:           "subagent-1",
		Title:        "Subagent #1",
		IsMain:       false,
		ParentConvID: "main",
		AgentRole:    "subagent",
		MessageCount: 2,
		Segments: []ir.Segment{{
			Index:        0,
			BoundaryKind: ir.BoundaryInitial,
			Messages: []ir.Message{
				{
					Ref:    "m/0/0",
					ConvID: "subagent-1",
					Turn:   4,
					Role:   "user",
					Blocks: []ir.ContentBlock{{Type: "text", Text: "Verify math.py fix in subagent-1"}},
				},
				{
					Ref:    "m/0/1",
					ConvID: "subagent-1",
					Turn:   5,
					Role:   "assistant",
					Blocks: []ir.ContentBlock{{Type: "text", Text: "SUBAGENT_UNIQUE_VERDICT: APPROVED"}},
				},
			},
		}},
	})

	reg := NewRegistry(mgr)

	// 1. list_conversations should expose both main and subagent-1 with turn ranges & snippets.
	lcRes := reg.Call("list_conversations", mustRaw(map[string]any{"trial_id": idA}), ReadOnlyScopes())
	if lcRes.IsError || !strings.Contains(lcRes.TextPayload(), "Verify math.py fix in subagent-1") {
		t.Fatalf("list_conversations failed: %+v", lcRes)
	}

	// 2. Conv-qualified block ref must read subagent-1@m/0/1#b0 and NEVER collide with main@m/0/1#b0.
	subBlockURI := ConvBlockRefURI(idA, "subagent-1", "m/0/1", 0)
	if subBlockURI != "ev:"+idA+"@subagent-1:m/0/1#b0" {
		t.Fatalf("unexpected conv-scoped block URI: %s", subBlockURI)
	}
	blkRes := reg.Call("get_block_content", mustRaw(map[string]any{"block_ref": subBlockURI}), ReadOnlyScopes())
	if blkRes.IsError || !strings.Contains(blkRes.TextPayload(), "SUBAGENT_UNIQUE_VERDICT: APPROVED") {
		t.Fatalf("get_block_content failed to resolve subagent block: %+v", blkRes)
	}

	// 3. verify_citations must resolve subagent quote cleanly without colliding with main!
	vcRes := reg.Call("verify_citations", mustRaw(map[string]any{
		"citations": []map[string]any{
			{"ref": subBlockURI, "quote": "SUBAGENT_UNIQUE_VERDICT: APPROVED"},
		},
	}), ReadOnlyScopes())
	if vcRes.IsError || !strings.Contains(vcRes.TextPayload(), `"all_valid": true`) {
		t.Fatalf("verify_citations failed on conv-scoped ref: %s", vcRes.TextPayload())
	}

	// 4. get_message_window with before=0, after=0 must return exactly 1 message.
	winRes := reg.Call("get_message_window", mustRaw(map[string]any{
		"trial_id": idA,
		"msg_ref":  "ev:" + idA + "@subagent-1:m/0/1",
		"before":   0,
		"after":    0,
	}), ReadOnlyScopes())
	if winRes.IsError || !strings.Contains(winRes.TextPayload(), `"window_start": 1`) || !strings.Contains(winRes.TextPayload(), `"window_end": 2`) {
		t.Fatalf("get_message_window before=0,after=0 failed: %s", winRes.TextPayload())
	}

	// 5. Scope check: curate tools blocked on ReadOnlyScopes, allowed on ReadAndCurateScopes.
	scopeDeny := reg.Call("annotate_conversations", mustRaw(map[string]any{
		"trial_id": idA,
		"updates":  []map[string]any{{"conv_id": "subagent-1", "display_title": "Verifier"}},
	}), ReadOnlyScopes())
	if !scopeDeny.IsError || !strings.Contains(scopeDeny.ErrorText, "requires scope") {
		t.Fatalf("expected scope denial on ReadOnlyScopes: %+v", scopeDeny)
	}

	// 6. Full non-destructive curation lifecycle.
	annRes := reg.Call("annotate_conversations", mustRaw(map[string]any{
		"trial_id":             idA,
		"logical_main_conv_id": "subagent-1",
		"updates": []map[string]any{
			{"conv_id": "main", "display_title": "Executor (math.py)", "role_tag": "Executor"},
			{"conv_id": "subagent-1", "display_title": "Result Verifier", "role_tag": "Verifier"},
		},
	}), ReadAndCurateScopes())
	if annRes.IsError {
		t.Fatalf("annotate_conversations failed: %s", annRes.ErrorText)
	}

	// Invalid milestone ref must be rejected deterministically!
	badMs := reg.Call("define_chapters_and_milestones", mustRaw(map[string]any{
		"trial_id": idA,
		"milestones": []map[string]any{
			{"ref": "ev:" + idA + "@subagent-1:m/0/999", "kind": "complete", "title": "Hallucinated"},
		},
	}), ReadAndCurateScopes())
	if !badMs.IsError {
		t.Fatalf("expected invalid milestone ref rejection")
	}

	// Valid conv-scoped milestone + chapter must succeed and persist!
	goodMs := reg.Call("define_chapters_and_milestones", mustRaw(map[string]any{
		"trial_id": idA,
		"chapters": []map[string]any{
			{"chapter_id": "ch1", "title": "Fix & Verify", "turn_range": []int{1, 5}, "summary": "Edited math.py and verified.", "key_refs": []string{subBlockURI}},
		},
		"milestones": []map[string]any{
			{"turn": 5, "ref": "ev:" + idA + "@subagent-1:m/0/1", "kind": "complete", "title": "Verifier Approved"},
		},
	}), ReadAndCurateScopes())
	if goodMs.IsError {
		t.Fatalf("define_chapters_and_milestones failed: %s", goodMs.ErrorText)
	}

	getCur := reg.Call("get_curation", mustRaw(map[string]any{"trial_id": idA}), ReadOnlyScopes())
	if getCur.IsError || !strings.Contains(getCur.TextPayload(), `"has_curation": true`) || !strings.Contains(getCur.TextPayload(), "Result Verifier") {
		t.Fatalf("get_curation missing saved overlay: %s", getCur.TextPayload())
	}

	// Reset curation restores clean state.
	rst := reg.Call("reset_curation", mustRaw(map[string]any{"trial_id": idA}), ReadAndCurateScopes())
	if rst.IsError {
		t.Fatalf("reset_curation failed: %s", rst.ErrorText)
	}
	getCur2 := reg.Call("get_curation", mustRaw(map[string]any{"trial_id": idA}), ReadOnlyScopes())
	if !strings.Contains(getCur2.TextPayload(), `"has_curation": false`) {
		t.Fatalf("expected has_curation=false after reset: %s", getCur2.TextPayload())
	}
}

func mustRaw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

package replay

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prismtraj/prismtraj/internal/ir"
)

func TestReplayClaudeReadEditWriteAndWorkspaceVerify(t *testing.T) {
	wsDir := t.TempDir()
	srcDir := filepath.Join(wsDir, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Ground-truth final content on disk matches step 2 exactly!
	finalDisk := "def add(a, b):\n    return a + b\n\ndef mul(a, b):\n    return a * b\n"
	if err := os.WriteFile(filepath.Join(srcDir, "math.py"), []byte(finalDisk), 0o644); err != nil {
		t.Fatal(err)
	}

	t0 := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Second)
	t2 := t0.Add(2 * time.Second)
	t3 := t0.Add(3 * time.Second)

	rec := &ir.TrialRecord{
		WorkspaceDir: wsDir,
		IR: &ir.TrialIR{
			Summary: ir.TrialSummary{ID: "tr_claude_replay"},
			Conversations: []ir.Conversation{{
				ID: "main", IsMain: true,
				Segments: []ir.Segment{{
					Index: 0,
					Messages: []ir.Message{
						{
							Ref: "m/0/1", ConvID: "main", Role: "assistant", Turn: 1, TS: &t0,
							Blocks: []ir.ContentBlock{{
								Type: "tool_use", ToolCallID: "c1", ToolName: "Read",
								ToolInput: map[string]any{"file_path": "/workspace/src/math.py"},
							}},
						},
						{
							Ref: "m/0/2", ConvID: "main", Role: "tool", Turn: 1,
							Blocks: []ir.ContentBlock{{
								Type: "tool_result", ToolCallID: "c1",
								Content: "     1→def add(a, b):\n     2→    return a - b\n",
							}},
						},
						{
							Ref: "m/0/3", ConvID: "main", Role: "assistant", Turn: 2, TS: &t1,
							Blocks: []ir.ContentBlock{{
								Type: "tool_use", ToolCallID: "c2", ToolName: "Edit",
								ToolInput: map[string]any{
									"file_path":  "/workspace/src/math.py",
									"old_string": "    return a - b",
									"new_string": "    return a + b",
								},
							}},
						},
						{
							Ref: "m/0/4", ConvID: "main", Role: "assistant", Turn: 3, TS: &t2,
							Blocks: []ir.ContentBlock{{
								Type: "tool_use", ToolCallID: "c3", ToolName: "Edit",
								ToolInput: map[string]any{
									"file_path":  "/workspace/src/math.py",
									"old_string": "    return a + b",
									"new_string": "    return a + b\n\ndef mul(a, b):\n    return a * b",
								},
							}},
						},
						{
							Ref: "m/0/5", ConvID: "main", Role: "assistant", Turn: 4, TS: &t3,
							Blocks: []ir.ContentBlock{{
								Type: "tool_use", ToolCallID: "c4", ToolName: "Write",
								ToolInput: map[string]any{
									"file_path": "/workspace/tests/test_math.py",
									"content":   "assert True\n",
								},
							}},
						},
					},
				}},
			}},
		},
	}

	rep := BuildChangesReport(rec)
	if rep.TotalSteps != 3 || rep.MutatedFiles != 2 {
		t.Fatalf("expected 3 steps & 2 mutated files, got steps=%d files=%d", rep.TotalSteps, rep.MutatedFiles)
	}

	var mathFile *FileChangeSummary
	for i := range rep.Files {
		if rep.Files[i].Path == "src/math.py" {
			mathFile = &rep.Files[i]
		}
	}
	if mathFile == nil {
		t.Fatalf("missing src/math.py in %+v", rep.Files)
	}
	if mathFile.VerifiedStatus != "verified" || mathFile.Confidence != "exact" || mathFile.IsPartial {
		t.Fatalf("expected verified exact non-partial src/math.py, got verified=%q conf=%q partial=%v",
			mathFile.VerifiedStatus, mathFile.Confidence, mathFile.IsPartial)
	}
	if !strings.Contains(mathFile.FinalPatch, "--- a/src/math.py") || !strings.Contains(mathFile.FinalPatch, "+    return a + b") {
		t.Fatalf("unexpected final patch:\n%s", mathFile.FinalPatch)
	}
	// Step 1 should only have +1/-1, Step 2 cumulative should have +4/-1
	if rep.Steps[0].StepAdditions != 1 || rep.Steps[0].StepDeletions != 1 {
		t.Fatalf("unexpected step 1 diff counts: +%d -%d", rep.Steps[0].StepAdditions, rep.Steps[0].StepDeletions)
	}
	if rep.Steps[1].CumAdditions != 4 || rep.Steps[1].CumDeletions != 1 {
		t.Fatalf("unexpected step 2 cum diff counts: +%d -%d", rep.Steps[1].CumAdditions, rep.Steps[1].CumDeletions)
	}
}

func TestReplayCodexEmbeddedApplyPatchAndHeredoc(t *testing.T) {
	t0 := time.Date(2026, 12, 9, 11, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Second)
	t2 := t0.Add(2 * time.Second)
	t3 := t0.Add(3 * time.Second)

	rec := &ir.TrialRecord{
		IR: &ir.TrialIR{
			Summary: ir.TrialSummary{ID: "tr_codex_replay"},
			Conversations: []ir.Conversation{{
				ID: "main", IsMain: true,
				Segments: []ir.Segment{{
					Index: 0,
					Messages: []ir.Message{
						{
							Ref: "m/0/1", ConvID: "main", Role: "assistant", Turn: 1, TS: &t0,
							Blocks: []ir.ContentBlock{{
								Type: "tool_use", ToolCallID: "c1", ToolName: "exec_command",
								ToolInput: map[string]any{"cmd": "cd /workspace && cat -n src/app.py"},
							}},
						},
						{
							Ref: "m/0/2", ConvID: "main", Role: "tool", Turn: 1,
							Blocks: []ir.ContentBlock{{
								Type: "tool_result", ToolCallID: "c1",
								Content: "Chunk ID: a1\nWall time: 0.01 seconds\nOutput:\n     1\tdef run():\n     2\t    return 1\n",
							}},
						},
						{
							Ref: "m/0/3", ConvID: "main", Role: "assistant", Turn: 2, TS: &t1,
							Blocks: []ir.ContentBlock{{
								Type: "tool_use", ToolCallID: "c2", ToolName: "exec_command",
								ToolInput: map[string]any{
									"cmd": "cd /workspace && apply_patch <<'PATCH'\n*** Begin Patch\n*** Update File: src/app.py\n@@\n def run():\n-    return 1\n+    return 42\n*** End Patch\nPATCH",
								},
							}},
						},
						{
							Ref: "m/0/4", ConvID: "main", Role: "assistant", Turn: 3, TS: &t2,
							Blocks: []ir.ContentBlock{{
								Type: "tool_use", ToolCallID: "c3", ToolName: "exec_command",
								ToolInput: map[string]any{
									"cmd": "cd /workspace && cat > /tmp/check.py <<'PY'\nprint('ok')\nPY",
								},
							}},
						},
						{
							Ref: "m/0/5", ConvID: "main", Role: "assistant", Turn: 4, TS: &t3,
							Blocks: []ir.ContentBlock{{
								Type: "tool_use", ToolCallID: "c4", ToolName: "exec_command",
								ToolInput: map[string]any{"cmd": "rm -f /tmp/check.py"},
							}},
						},
					},
				}},
			}},
		},
	}

	rep := BuildChangesReport(rec)
	if rep.TotalSteps != 3 {
		t.Fatalf("expected 3 steps (patch + heredoc write + rm), got %d", rep.TotalSteps)
	}
	byPath := map[string]FileChangeSummary{}
	for _, f := range rep.Files {
		byPath[f.Path] = f
	}
	app := byPath["src/app.py"]
	if app.Status != "modified" || app.IsPartial || !strings.Contains(app.FinalContent, "return 42") {
		t.Fatalf("unexpected src/app.py replay: %+v", app)
	}
	tmp := byPath["/tmp/check.py"]
	if tmp.Status != "created_then_deleted" {
		t.Fatalf("expected /tmp/check.py created_then_deleted, got %q", tmp.Status)
	}
}

func TestSafeWorkspaceFilePathBlocksTraversal(t *testing.T) {
	ws := t.TempDir()
	if _, ok := safeWorkspaceFilePath(ws, "src/main.go"); !ok {
		t.Fatalf("expected valid relative path inside workspace")
	}
	for _, bad := range []string{"../secret.txt", "a/../../secret.txt", "/etc/passwd", ""} {
		if _, ok := safeWorkspaceFilePath(ws, bad); ok {
			t.Fatalf("expected traversal/invalid path %q to be rejected", bad)
		}
	}
}

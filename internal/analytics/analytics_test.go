package analytics

import (
	"math"
	"testing"

	"github.com/prismtraj/prismtraj/internal/ir"
)

func TestStatisticalPrimitives(t *testing.T) {
	// 1. Exact McNemar two-sided p-value
	if p := ExactMcNemarPValue(0, 0); p != 1.0 {
		t.Fatalf("expected 1.0 for (0,0), got %f", p)
	}
	if p := ExactMcNemarPValue(5, 5); math.Abs(p-1.0) > 1e-9 {
		t.Fatalf("expected 1.0 for (5,5), got %f", p)
	}
	// b=10, c=0 => 2 * 0.5^10 = 2/1024 = 0.001953125
	if p := ExactMcNemarPValue(10, 0); math.Abs(p-0.001953125) > 1e-9 {
		t.Fatalf("expected 0.001953125 for (10,0), got %f", p)
	}
	// b=8, c=1 => 2 * (C(9,0)+C(9,1)) / 2^9 = 20/512 = 0.0390625
	if p := ExactMcNemarPValue(8, 1); math.Abs(p-0.0390625) > 1e-9 {
		t.Fatalf("expected 0.0390625 for (8,1), got %f", p)
	}

	// 2. Unbiased Pass@k and Pass^k
	if got := unbiasedPassAtK(4, 2, 2); math.Abs(got-(5.0/6.0)) > 1e-9 {
		t.Fatalf("expected Pass@2(4,2)=5/6, got %f", got)
	}
	if got := passPowKFormula(4, 2, 2); math.Abs(got-0.25) > 1e-9 {
		t.Fatalf("expected Pass^2(4,2)=0.25, got %f", got)
	}

	// 3. Wilcoxon & Paired Bootstrap on clearly separated vs zero-mean diffs
	strongDiffs := []float64{10, 12, 9, 11, 14, 8, 13, 15, 10, 12}
	if p := PairedBootstrapPValue(strongDiffs, 42); p >= 0.01 {
		t.Fatalf("expected strongly significant bootstrap p < 0.01, got %f", p)
	}
	if p := WilcoxonSignedRankPValue(strongDiffs); p >= 0.01 {
		t.Fatalf("expected strongly significant wilcoxon p < 0.01, got %f", p)
	}

	noiseDiffs := []float64{1, -1, 2, -2, 0.5, -0.5, 1.5, -1.5}
	if p := WilcoxonSignedRankPValue(noiseDiffs); p < 0.5 {
		t.Fatalf("expected non-significant wilcoxon p >= 0.5, got %f", p)
	}
}

func makeMockTrial(id, task, model, harness string, passed bool, cost float64, wallMS int64, turns int, tools []string) *ir.TrialRecord {
	status := ir.StatusFailed
	sc := 0.0
	if passed {
		status = ir.StatusPassed
		sc = 1.0
	}
	var msgs []ir.Message
	for i, tn := range tools {
		msgs = append(msgs, ir.Message{
			Ref:    "m/0/" + string(rune('0'+i)),
			ConvID: "main",
			Role:   "assistant",
			Blocks: []ir.ContentBlock{{Type: "tool_use", ToolName: tn}},
		})
	}
	return &ir.TrialRecord{
		IR: &ir.TrialIR{
			Summary: ir.TrialSummary{
				ID:            id,
				DatasetID:     "ds1",
				JobID:         "job1",
				TaskID:        task,
				Name:          id,
				Axes:          map[string]string{"model": model, "harness": harness, "benchmark": task},
				DisplayStatus: status,
				Score:         &sc,
				Passed:        &passed,
				Metrics: ir.TrialMetrics{
					Turns:        turns,
					CostNative:   cost,
					Currency:     "USD",
					WallMS:       wallMS,
					InputTokens:  10000,
					CachedTokens: 8000,
					CacheHitRate: 0.8,
					TPS:          120,
				},
			},
			Conversations: []ir.Conversation{{
				ID:       "main",
				IsMain:   true,
				Segments: []ir.Segment{{Index: 0, Messages: msgs}},
			}},
		},
	}
}

func TestParetoAndABCompare(t *testing.T) {
	recs := []*ir.TrialRecord{
		// Group 1 (m1|hA): cheap & high pass (Pareto optimal)
		makeMockTrial("t1", "task1", "m1", "hA", true, 0.01, 5000, 4, []string{"Read", "Bash"}),
		makeMockTrial("t2", "task2", "m1", "hA", true, 0.02, 6000, 5, []string{"Read", "Edit"}),
		// Group 2 (m1|hB): expensive & lower pass (dominated by m1|hA!)
		makeMockTrial("t3", "task1", "m1", "hB", true, 0.05, 15000, 12, []string{"Read", "Grep"}),
		makeMockTrial("t4", "task2", "m1", "hB", false, 0.06, 18000, 15, []string{"Bash", "Bash"}),
	}

	pareto := ComputePareto(recs, ParetoRequest{
		GroupBy: []string{"model", "harness"},
		XMetric: "cost",
		YMetric: "pass_rate",
	})
	if len(pareto.Points) != 2 {
		t.Fatalf("expected 2 points, got %d", len(pareto.Points))
	}
	if len(pareto.FrontierIDs) != 1 || pareto.FrontierIDs[0] != "model=m1|harness=hA" {
		t.Fatalf("expected only model=m1|harness=hA on Pareto frontier, got %v", pareto.FrontierIDs)
	}

	ab := ComputeABCompare(recs, ABCompareRequest{
		GroupA: GroupFilter{Axes: map[string]string{"harness": "hA"}},
		GroupB: GroupFilter{Axes: map[string]string{"harness": "hB"}},
	})
	if ab.MatchedPairs != 2 || ab.UnmatchedA != 0 || ab.UnmatchedB != 0 {
		t.Fatalf("expected 2 matched pairs, got matched=%d ua=%d ub=%d", ab.MatchedPairs, ab.UnmatchedA, ab.UnmatchedB)
	}
	if ab.FlipCounts.BothPass != 1 || ab.FlipCounts.AOnly != 1 || ab.FlipCounts.BOnly != 0 || ab.FlipCounts.BothFail != 0 {
		t.Fatalf("unexpected flip counts: %+v", ab.FlipCounts)
	}
	// Check divergence turn on task1: T1 both Read, T2 Bash vs Grep!
	if ab.Pairs[0].Divergence == nil || ab.Pairs[0].Divergence.Turn != 2 {
		t.Fatalf("expected divergence at turn 2 for task1, got %+v", ab.Pairs[0].Divergence)
	}
}

func TestComputeFunnelShellASTAndToolDockLayers(t *testing.T) {
	exit0 := 0
	exit1 := 1
	exit124 := 124

	// Trial 1: Has shell tool_use blocks AND real tool_trace.jsonl spans (!Synthetic).
	recWithRuntime := &ir.TrialRecord{
		IR: &ir.TrialIR{
			Summary: ir.TrialSummary{
				ID:            "tr_rt",
				DatasetID:     "ds_shell",
				JobID:         "job1",
				Name:          "task-rt",
				DisplayStatus: ir.StatusPassed,
				Axes:          map[string]string{"harness": "claude-code", "model": "claude-sonnet"},
			},
			ToolStats: []ir.ToolActivityStat{
				{Name: "Bash", Calls: 2, Errors: 1, TotalMS: 600},
				{Name: "Read", Calls: 1, Errors: 0, TotalMS: 50},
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
										{
											Type:       "tool_use",
											ToolCallID: "call_1",
											ToolName:   "Bash",
											ToolInput: map[string]any{
												"command": `cd /repo && git -C /repo diff | head -20 && python3 -c "a | b; rm -rf /"`,
											},
										},
										{
											Type:       "tool_use",
											ToolCallID: "call_2",
											ToolName:   "Bash",
											ToolInput: map[string]any{
												"command": `timeout 30 sudo -u app env X=1 python3 -m pytest tests/ && grep foo a.txt | grep bar`,
											},
										},
										{
											Type:       "tool_use",
											ToolCallID: "call_3",
											ToolName:   "Read",
											ToolInput:  map[string]any{"file_path": "/repo/main.py"},
										},
									},
									LinkedSpans: []ir.LinkedSpan{
										{Stream: "tool", Seq: 10, Pod: "pwn", Cmd: "python3", Args: []string{"-m", "pytest"}, DurationMS: 400, ColdStartMS: 120, ExitCode: &exit0},
										{Stream: "tool", Seq: 11, Pod: "pwn", Cmd: "python3", Args: []string{"exploit.py"}, DurationMS: 800, ExitCode: &exit1, SelfHealed: true},
										{Stream: "tool", Seq: 12, Pod: "net", Cmd: "curl", Args: []string{"http://target"}, DurationMS: 3000, TimedOut: true, ExitCode: &exit124},
										// Synthetic span must NOT be counted in ToolDockFunnel
										{Stream: "tool", Seq: 13, Cmd: "Read", DurationMS: 50, Synthetic: true, IsEstimated: true},
									},
								},
								{
									Ref:  "m/0/2",
									Turn: 1,
									Seq:  2,
									Role: "user",
									Blocks: []ir.ContentBlock{
										{Type: "tool_result", ToolCallID: "call_1", IsError: false},
										{Type: "tool_result", ToolCallID: "call_2", IsError: true},
										{Type: "tool_result", ToolCallID: "call_3", IsError: false},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	// Trial 2: Pure LLM shell calls + ONLY synthetic timing spans (no tool_trace.jsonl).
	recSyntheticOnly := &ir.TrialRecord{
		IR: &ir.TrialIR{
			Summary: ir.TrialSummary{
				ID:            "tr_synth",
				DatasetID:     "ds_shell",
				JobID:         "job1",
				Name:          "task-synth",
				DisplayStatus: ir.StatusFailed,
				Axes:          map[string]string{"harness": "codex-cli", "model": "gpt-4.1"},
			},
			ToolStats: []ir.ToolActivityStat{
				{Name: "exec_command", Calls: 1, Errors: 0, TotalMS: 200, IsEstimated: true},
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
										{
											Type:       "tool_use",
											ToolCallID: "c_exec",
											ToolName:   "exec_command",
											ToolInput:  map[string]any{"cmd": "git status && rg TODO src/"},
										},
									},
									LinkedSpans: []ir.LinkedSpan{
										{Stream: "tool", Seq: 1, Cmd: "exec_command", DurationMS: 200, Synthetic: true, IsEstimated: true},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	// Case A: Trial with NO real runtime spans -> ShellFunnel active, ToolDockFunnel nil!
	respSynth := ComputeFunnel([]*ir.TrialRecord{recSyntheticOnly}, FunnelRequest{TrialIDs: []string{"tr_synth"}})
	if respSynth.ToolDockFunnel != nil {
		t.Fatalf("expected ToolDockFunnel=nil when only synthetic spans exist, got %+v", respSynth.ToolDockFunnel)
	}
	if respSynth.ShellFunnel == nil {
		t.Fatalf("expected ShellFunnel to be populated for exec_command")
	}
	if respSynth.ShellFunnel.TotalShellCalls != 1 || respSynth.ShellFunnel.TotalSubcommands != 2 || respSynth.ShellFunnel.UniqueDomainCommands != 2 {
		t.Fatalf("unexpected synthetic-trial shell funnel: %+v", respSynth.ShellFunnel)
	}

	// Case B: Single trial with real runtime spans -> BOTH ShellFunnel and ToolDockFunnel active, with CallRefs!
	respRT := ComputeFunnel([]*ir.TrialRecord{recWithRuntime}, FunnelRequest{TrialIDs: []string{"tr_rt"}})
	if respRT.ShellFunnel == nil {
		t.Fatalf("expected ShellFunnel populated")
	}
	sf := respRT.ShellFunnel
	// call_1: cd (glue), git diff, head (glue), python3
	// call_2: python3 -m pytest, grep, grep
	// TotalShellCalls=2, TotalSubcommands=7, GlueSubcommands=2, UniqueCommands=6, UniqueDomainCommands=4
	if sf.TotalShellCalls != 2 || sf.TotalSubcommands != 7 || sf.GlueSubcommands != 2 || sf.UniqueCommands != 6 || sf.UniqueDomainCommands != 4 {
		t.Fatalf("unexpected shell funnel summary: %+v", sf)
	}
	byCmd := map[string]ShellCommandRow{}
	for _, row := range sf.Commands {
		byCmd[row.Command] = row
	}
	if _, leaked := byCmd["rm"]; leaked {
		t.Fatalf("string literal rm leaked into ShellFunnel!")
	}
	// grep occurred twice inside 1 failing shell call: Occurrences=2, ShellCalls=1, ShellErrors=1, ErrorRatePct=100
	grepRow := byCmd["grep"]
	if grepRow.Occurrences != 2 || grepRow.ShellCalls != 1 || grepRow.ShellErrors != 1 || grepRow.ErrorRatePct != 100.0 {
		t.Fatalf("unexpected grep row: %+v", grepRow)
	}
	if len(grepRow.CallRefs) != 1 || grepRow.CallRefs[0].MsgRef != "m/0/1" || !grepRow.CallRefs[0].IsError {
		t.Fatalf("unexpected grep call_refs: %+v", grepRow.CallRefs)
	}
	if !byCmd["cd"].IsGlue || !byCmd["head"].IsGlue || byCmd["git diff"].IsGlue || byCmd["python3 -m pytest"].IsGlue {
		t.Fatalf("unexpected glue flags in ShellFunnel: %+v", byCmd)
	}

	// Verify ToolDockFunnel on Case B
	td := respRT.ToolDockFunnel
	if td == nil || !td.HasRuntimeTrace {
		t.Fatalf("expected active ToolDockFunnel, got %+v", td)
	}
	// 3 real spans (synthetic Read excluded): 2 in pwn (1 ok, 1 err+self-healed), 1 in net (timeout+err)
	if td.TotalExecutions != 3 || td.SucceededExecutions != 1 || td.ErrorExecutions != 2 || td.TimeoutExecutions != 1 || td.SelfHealedExecutions != 1 {
		t.Fatalf("unexpected ToolDockFunnel counts: %+v", td)
	}
	if td.UniquePods != 2 || td.UniqueCommands != 2 || td.TotalColdStartMS != 120 || td.TotalDurationMS != 4200 {
		t.Fatalf("unexpected ToolDockFunnel pods/latency: %+v", td)
	}
	if len(td.Pods) != 2 || td.Pods[0].Pod != "pwn" || td.Pods[0].Executions != 2 || td.Pods[0].P95MS != 800 {
		t.Fatalf("unexpected ToolDock pods: %+v", td.Pods)
	}
	if len(td.Commands) != 2 || td.Commands[0].Name != "pwn:python3" || len(td.Commands[0].CallRefs) != 2 {
		t.Fatalf("unexpected ToolDock commands: %+v", td.Commands)
	}

	// Case C: Multi-trial funnel conserves outer ToolFunnel and computes cross-trial coverage
	respMulti := ComputeFunnel([]*ir.TrialRecord{recWithRuntime, recSyntheticOnly}, FunnelRequest{DatasetIDs: []string{"ds_shell"}})
	if respMulti.ToolFunnel.TotalCalls != 4 {
		t.Fatalf("expected outer ToolFunnel conserved (4 calls), got %d", respMulti.ToolFunnel.TotalCalls)
	}
	if respMulti.ShellFunnel == nil || respMulti.ShellFunnel.TotalShellCalls != 3 {
		t.Fatalf("expected multi-trial TotalShellCalls=3, got %+v", respMulti.ShellFunnel)
	}
	if respMulti.ToolDockFunnel == nil || respMulti.ToolDockFunnel.TotalExecutions != 3 {
		t.Fatalf("expected multi-trial ToolDockFunnel active with 3 executions, got %+v", respMulti.ToolDockFunnel)
	}
}

func TestEvaluatedStatusNotTreatedAsFailed(t *testing.T) {
	sc1, sc2 := 1.5, 2.4
	makeEval := func(id, task, harness string, sc float64) *ir.TrialRecord {
		s := sc
		return &ir.TrialRecord{
			IR: &ir.TrialIR{
				Summary: ir.TrialSummary{
					ID:            id,
					DatasetID:     "ds_eval",
					JobID:         "job_eval",
					TaskID:        task,
					Name:          id,
					Axes:          map[string]string{"harness": harness, "benchmark": task},
					DisplayStatus: ir.StatusEvaluated,
					Score:         &s,
					Passed:        nil,
					Metrics:       ir.TrialMetrics{Turns: 3, CostNative: 0.02, Currency: "USD", WallMS: 1000},
				},
			},
		}
	}

	recs := []*ir.TrialRecord{
		makeEval("e1", "task_k", "hA", sc1),
		makeEval("e2", "task_k", "hB", sc2),
	}

	pareto := ComputePareto(recs, ParetoRequest{
		GroupBy: []string{"harness"},
		XMetric: "cost",
		YMetric: "avg_score",
	})
	if len(pareto.Points) != 2 {
		t.Fatalf("expected 2 pareto points, got %d", len(pareto.Points))
	}
	for _, pt := range pareto.Points {
		if pt.Failed != 0 || pt.Passed != 0 || pt.Evaluated != 1 {
			t.Fatalf("expected Failed=0 Passed=0 Evaluated=1 for evaluated point, got %+v", pt)
		}
	}

	ab := ComputeABCompare(recs, ABCompareRequest{
		GroupA: GroupFilter{Axes: map[string]string{"harness": "hA"}},
		GroupB: GroupFilter{Axes: map[string]string{"harness": "hB"}},
	})
	if ab.MatchedPairs != 1 {
		t.Fatalf("expected 1 matched pair, got %d", ab.MatchedPairs)
	}
	if ab.FlipCounts.BothFail != 0 || ab.FlipCounts.Evaluated != 1 {
		t.Fatalf("expected BothFail=0 Evaluated=1, got %+v", ab.FlipCounts)
	}
	if ab.Pairs[0].Quadrant != "evaluated" {
		t.Fatalf("expected pair quadrant=evaluated, got %q", ab.Pairs[0].Quadrant)
	}
	for _, row := range ab.Metrics {
		if row.Key == "pass_rate" {
			t.Fatalf("expected pass_rate row omitted for pure evaluated benchmark, got %+v", row)
		}
	}
}

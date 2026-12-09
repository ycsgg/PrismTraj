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

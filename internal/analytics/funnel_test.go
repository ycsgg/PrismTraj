package analytics

import (
	"testing"

	"github.com/prismtraj/prismtraj/internal/ir"
)

func TestComputeFunnelToolAndNetDock(t *testing.T) {
	rec1 := &ir.TrialRecord{
		IR: &ir.TrialIR{
			Summary: ir.TrialSummary{
				ID:            "t1",
				DatasetID:     "ds1",
				JobID:         "job1",
				Name:          "task-a / claude",
				DisplayStatus: ir.StatusPassed,
				Axes:          map[string]string{"harness": "claude-code", "model": "gpt-4.1"},
			},
			Tools: []ir.ToolDecl{
				{Name: "Bash"},
				{Name: "Edit"},
				{Name: "WebFetch"}, // declared but never called
			},
			ToolStats: []ir.ToolActivityStat{
				{Name: "Bash", Calls: 4, Errors: 1, Timeouts: 0, TotalMS: 1200, ColdStartMS: 200, IsEstimated: false},
				{Name: "Edit", Calls: 2, Errors: 0, Timeouts: 0, TotalMS: 100, IsEstimated: true},
			},
			Conversations: []ir.Conversation{
				{
					ID:     "main",
					IsMain: true,
					Segments: []ir.Segment{
						{
							Messages: []ir.Message{
								{
									Ref: "m/0/0",
									LinkedSpans: []ir.LinkedSpan{
										{Stream: "tool", Cmd: "Bash", DurationMS: 100, SelfHealed: true},
										{Stream: "tool", Cmd: "Bash", DurationMS: 200},
										{Stream: "tool", Cmd: "Bash", DurationMS: 300},
										{Stream: "tool", Cmd: "Bash", DurationMS: 600},
										{Stream: "net", Domain: "proxy.golang.org", Action: "allowed", DurationMS: 50, Bytes: 4096},
										{Stream: "net", Domain: "proxy.golang.org", Action: "cache_hit", CacheHit: true, DurationMS: 4, Bytes: 4096},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	rec2 := &ir.TrialRecord{
		IR: &ir.TrialIR{
			Summary: ir.TrialSummary{
				ID:            "t2",
				DatasetID:     "ds1",
				JobID:         "job1",
				Name:          "task-a / codex",
				DisplayStatus: ir.StatusFailed,
				Axes:          map[string]string{"harness": "codex-cli", "model": "gpt-4.1"},
			},
			Tools: []ir.ToolDecl{
				{Name: "exec_command"},
				{Name: "WebFetch"},
			},
			ToolStats: []ir.ToolActivityStat{
				{Name: "exec_command", Calls: 3, Errors: 2, Timeouts: 1, TotalMS: 900},
			},
			Conversations: []ir.Conversation{
				{
					ID:     "main",
					IsMain: true,
					Segments: []ir.Segment{
						{
							Messages: []ir.Message{
								{
									Ref: "m/0/0",
									LinkedSpans: []ir.LinkedSpan{
										{Stream: "net", Domain: "pypi.org", Action: "domain_blocked", DurationMS: 2, Bytes: 0},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	resp := ComputeFunnel([]*ir.TrialRecord{rec1, rec2}, FunnelRequest{DatasetIDs: []string{"ds1"}})
	if resp.TotalTrials != 2 {
		t.Fatalf("expected 2 trials, got %d", resp.TotalTrials)
	}
	if resp.GroupBy != "harness" {
		t.Fatalf("expected default group_by=harness, got %q", resp.GroupBy)
	}

	// Tool funnel checks
	tf := resp.ToolFunnel
	if tf.DeclaredToolsCount != 4 || tf.UsedToolsCount != 3 {
		t.Fatalf("expected declared=4 used=3, got declared=%d used=%d", tf.DeclaredToolsCount, tf.UsedToolsCount)
	}
	if len(tf.UnusedTools) != 1 || tf.UnusedTools[0].Name != "WebFetch" || tf.UnusedTools[0].DeclaredInTrials != 2 {
		t.Fatalf("unexpected unused tools: %+v", tf.UnusedTools)
	}
	if tf.TotalCalls != 9 || tf.ErrorCalls != 3 || tf.TimeoutCalls != 1 || tf.SelfHealedCalls != 1 {
		t.Fatalf("unexpected tool totals: %+v", tf)
	}
	if tf.Tools[0].Name != "Bash" || tf.Tools[0].P95MS != 600 || tf.Tools[0].SelfHealed != 1 {
		t.Fatalf("unexpected top tool row: %+v", tf.Tools[0])
	}

	// NetDock funnel checks
	nf := resp.NetFunnel
	if nf.TrialsWithNet != 2 || nf.TotalRequests != 3 || nf.Allowed != 2 || nf.Blocked != 1 || nf.CacheHits != 1 {
		t.Fatalf("unexpected net funnel: %+v", nf)
	}
	if nf.UniqueDomains != 2 || nf.TotalBytes != 8192 {
		t.Fatalf("unexpected net domains/bytes: %+v", nf)
	}
	if len(resp.ByGroup) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(resp.ByGroup))
	}

	// Single-trial scope via TrialIDs
	single := ComputeFunnel([]*ir.TrialRecord{rec1, rec2}, FunnelRequest{TrialIDs: []string{"t1"}})
	if single.TotalTrials != 1 || single.ToolFunnel.TotalCalls != 6 || single.NetFunnel.TotalRequests != 2 {
		t.Fatalf("unexpected single-trial funnel: trials=%d calls=%d net=%d",
			single.TotalTrials, single.ToolFunnel.TotalCalls, single.NetFunnel.TotalRequests)
	}
}

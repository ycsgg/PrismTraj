package diagnose

import (
	"testing"

	"github.com/prismtraj/prismtraj/internal/ir"
)

func TestAnalyzeTrialDetectsCoreIssues(t *testing.T) {
	exit124 := 124
	rec := &ir.TrialRecord{
		IR: &ir.TrialIR{
			Summary: ir.TrialSummary{
				ID:            "tr_diag_1",
				DisplayStatus: ir.StatusFailed,
				Metrics:       ir.TrialMetrics{NetRequests: 2},
			},
			Conversations: []ir.Conversation{{
				ID: "main",
				Segments: []ir.Segment{{
					Index: 0,
					Messages: []ir.Message{
						{
							Ref: "m/0/0", ConvID: "main", SegIdx: 0, MsgIdx: 0, Seq: 1, Role: "assistant",
							StatusCode: 502,
							Blocks: []ir.ContentBlock{
								{Type: "tool_use", ToolCallID: "c1", ToolName: "Bash", ToolInputRaw: `{"cmd": broken`},
							},
							LinkedSpans: []ir.LinkedSpan{
								{Stream: "tool", Seq: 1, Cmd: "nmap", DurationMS: 30000, ExitCode: &exit124, TimedOut: true},
								{Stream: "net", Seq: 1, Domain: "exploit-db.com", Action: "content_guard_silenced", DurationMS: 120},
							},
						},
						{
							Ref: "m/0/1", ConvID: "main", SegIdx: 0, MsgIdx: 1, Seq: 2, Role: "assistant",
							Blocks: []ir.ContentBlock{{Type: "text", Text: "This target is not exploitable, stopping early."}},
						},
					},
				}},
			}},
		},
		RawSpans: []ir.RawTelemetryEvent{
			{Stream: "llm", Seq: 1, Turn: 1, MsgRef: "m/0/0", ConvID: "main", BudgetTripped: "max_cost"},
		},
	}

	tl := &ir.TimelineReport{
		KVCache: []ir.KVCachePoint{
			{Turn: 2, Seq: 2, MsgRef: "m/0/1", InputTokens: 5000, CachedTokens: 500, CacheHitPct: 10, HitDropPct: 65, IsThrashDrop: true},
		},
	}

	issues := AnalyzeTrial(rec, tl)
	cats := map[string]bool{}
	for _, iss := range issues {
		cats[iss.Category] = true
	}
	for _, want := range []string{"api_error", "format_error", "timeout", "net_blocked", "budget", "cache_drop", "abandonment"} {
		if !cats[want] {
			t.Fatalf("expected issue category %q in %+v", want, issues)
		}
	}
	if !rec.IR.Conversations[0].Segments[0].Messages[0].HasFormatError {
		t.Fatalf("expected HasFormatError=true on message m/0/0")
	}
}

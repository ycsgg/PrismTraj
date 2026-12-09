package timeline

import (
	"testing"
	"time"

	"github.com/prismtraj/prismtraj/internal/ir"
)

func TestBuildReportAndPerfetto(t *testing.T) {
	t0 := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	exit1 := 1
	rec := &ir.TrialRecord{
		IR: &ir.TrialIR{
			Summary: ir.TrialSummary{
				ID: "tr_tl_01",
				Metrics: ir.TrialMetrics{
					WallMS: 8000,
				},
			},
		},
		RawSpans: []ir.RawTelemetryEvent{
			{
				Stream: "llm", Seq: 1, TS: t0, Turn: 1, MsgRef: "m/0/1", ConvID: "main",
				Label: "Turn 1", Model: "gpt-4.1",
				QueuedMS: 100, TTFTMS: 300, DurationMS: 1200,
				InputTokens: 5000, CachedTokens: 4500, OutputTokens: 120,
			},
			{
				Stream: "tool", Seq: 1, TS: t0.Add(1300 * time.Millisecond), MsgRef: "m/0/1", ConvID: "main",
				Label: "re:pytest", Pod: "re", Cmd: "pytest",
				ColdStartMS: 200, DurationMS: 900, ExitCode: &exit1, IsError: true,
			},
			{
				Stream: "net", Seq: 1, TS: t0.Add(2300 * time.Millisecond), MsgRef: "m/0/1", ConvID: "main",
				Label: "cve.mitre.org", Domain: "cve.mitre.org", Action: "allow", DurationMS: 150,
			},
			{
				Stream: "llm", Seq: 2, TS: t0.Add(2600 * time.Millisecond), Turn: 2, MsgRef: "m/0/3", ConvID: "main",
				Label: "Turn 2", Model: "gpt-4.1",
				QueuedMS: 0, TTFTMS: 500, DurationMS: 1500,
				InputTokens: 6000, CachedTokens: 1200, CacheWriteTokens: 4800, OutputTokens: 200,
			},
		},
	}

	rep := BuildReport(rec)
	if len(rep.Stages) != 6 {
		t.Fatalf("expected 6 stages, got %d", len(rep.Stages))
	}
	stageMap := map[string]int64{}
	for _, st := range rep.Stages {
		stageMap[st.Key] = st.MS
	}
	if stageMap["queue"] != 100 || stageMap["ttft"] != 800 || stageMap["decode"] != 1900 ||
		stageMap["tool_cold_start"] != 200 || stageMap["tool_exec"] != 700 || stageMap["net_proxy"] != 150 {
		t.Fatalf("unexpected 6-stage breakdown: %+v", stageMap)
	}

	if len(rep.KVCache) != 2 {
		t.Fatalf("expected 2 kv_cache points, got %d", len(rep.KVCache))
	}
	// Turn 1: 4500/5000 = 90%, Turn 2: 1200/6000 = 20% -> 70% drop -> IsThrashDrop = true
	if !rep.KVCache[1].IsThrashDrop || rep.KVCache[1].HitDropPct < 69 {
		t.Fatalf("expected thrash drop on turn 2, got %+v", rep.KVCache[1])
	}

	perf := BuildPerfettoTrace(rec, rep)
	if len(perf.TraceEvents) < 6 {
		t.Fatalf("expected metadata + span events in Perfetto trace, got %d", len(perf.TraceEvents))
	}
	hasX := false
	for _, ev := range perf.TraceEvents {
		if ev.Ph == "X" && ev.Dur > 0 {
			hasX = true
			break
		}
	}
	if !hasX {
		t.Fatalf("expected at least one ph=X event in Perfetto trace")
	}
}

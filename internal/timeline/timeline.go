package timeline

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/prismtraj/prismtraj/internal/ir"
)

// BuildReport constructs the 6-stage mutually exclusive wall-clock breakdown,
// multi-lane swimlane spans, KV cache hit curve (+ >30% drop flagging), and Top 10 slow steps.
func BuildReport(rec *ir.TrialRecord) *ir.TimelineReport {
	if rec == nil || rec.IR == nil {
		return &ir.TimelineReport{}
	}

	events := make([]ir.RawTelemetryEvent, len(rec.RawSpans))
	copy(events, rec.RawSpans)

	sort.SliceStable(events, func(i, j int) bool {
		ti, tj := events[i].TS, events[j].TS
		if !ti.IsZero() && !tj.IsZero() && !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return events[i].Seq < events[j].Seq
	})

	// Determine baseline start timestamp.
	var baseTS time.Time
	for _, ev := range events {
		if !ev.TS.IsZero() {
			baseTS = ev.TS
			break
		}
	}

	var queueMS, ttftMS, decodeMS, coldStartMS, toolExecMS, netProxyMS int64
	var toolExecEstimated bool
	spans := []ir.TelemetrySpan{}
	kvPoints := []ir.KVCachePoint{}
	llmSteps := []ir.SlowStep{}
	toolSteps := []ir.SlowStep{}

	var cursorMS int64
	var maxEndMS int64
	type kvPrev struct {
		hitPct float64
		input  int
	}
	prevKVByConv := map[string]kvPrev{}

	for idx, ev := range events {
		dur := ev.DurationMS
		if dur <= 0 {
			dur = 1
		}

		var startMS int64
		if !baseTS.IsZero() && !ev.TS.IsZero() {
			startMS = ev.TS.Sub(baseTS).Milliseconds()
			if startMS < 0 {
				startMS = 0
			}
		} else {
			startMS = cursorMS
		}

		switch ev.Stream {
		case "llm":
			q := ev.QueuedMS
			if q < 0 {
				q = 0
			}
			ttft := ev.TTFTMS
			if ttft < 0 {
				ttft = 0
			}
			if ttft > dur {
				ttft = dur
			}
			dec := dur - ttft
			if dec < 0 {
				dec = 0
			}

			queueMS += q
			ttftMS += ttft
			decodeMS += dec

			// Emit queue span immediately before upstream request if queued_ms > 0.
			reqStart := startMS
			if q > 0 {
				qStart := startMS - q
				if qStart < 0 {
					qStart = startMS
					reqStart = startMS + q
				}
				spans = append(spans, ir.TelemetrySpan{
					ID:         fmt.Sprintf("llm-q-%d", idx),
					Lane:       "llm",
					Stage:      "queue",
					Label:      fmt.Sprintf("Queue (%s)", ev.Label),
					StartMS:    qStart,
					EndMS:      qStart + q,
					DurationMS: q,
					MsgRef:     ev.MsgRef,
					Seq:        ev.Seq,
					Meta:       map[string]any{"model": ev.Model, "queued_ms": q},
				})
			}

			// Emit TTFT and Decode spans (or single LLM span if ttft == 0).
			if ttft > 0 {
				spans = append(spans, ir.TelemetrySpan{
					ID:         fmt.Sprintf("llm-ttft-%d", idx),
					Lane:       "llm",
					Stage:      "ttft",
					Label:      fmt.Sprintf("TTFT · %s", ev.Label),
					StartMS:    reqStart,
					EndMS:      reqStart + ttft,
					DurationMS: ttft,
					MsgRef:     ev.MsgRef,
					Seq:        ev.Seq,
					IsError:    ev.IsError,
					Meta: map[string]any{
						"model":         ev.Model,
						"input_tokens":  ev.InputTokens,
						"cached_tokens": ev.CachedTokens,
					},
				})
			}
			if dec > 0 || ttft == 0 {
				dStart := reqStart + ttft
				dDur := dec
				if dDur == 0 {
					dDur = dur
				}
				spans = append(spans, ir.TelemetrySpan{
					ID:         fmt.Sprintf("llm-dec-%d", idx),
					Lane:       "llm",
					Stage:      "decode",
					Label:      ev.Label,
					StartMS:    dStart,
					EndMS:      dStart + dDur,
					DurationMS: dDur,
					MsgRef:     ev.MsgRef,
					Seq:        ev.Seq,
					IsError:    ev.IsError,
					Meta: map[string]any{
						"model":         ev.Model,
						"input_tokens":  ev.InputTokens,
						"output_tokens": ev.OutputTokens,
						"cached_tokens": ev.CachedTokens,
						"stop_reason":   ev.StopReason,
						"tools":         ev.Tools,
					},
				})
			}

			endMS := reqStart + dur
			if endMS > maxEndMS {
				maxEndMS = endMS
			}
			cursorMS = endMS

			// KV Cache point (tracked per conversation so interleaved subagents don't cause false drops)
			if ev.InputTokens > 0 {
				convKey := ev.ConvID
				if convKey == "" {
					convKey = "main"
				}
				hitPct := math.Round((float64(ev.CachedTokens)/float64(ev.InputTokens))*1000) / 10
				dropPct := 0.0
				isThrash := false
				if prev, ok := prevKVByConv[convKey]; ok {
					dropPct = math.Round((prev.hitPct-hitPct)*10) / 10
					if prev.input >= 1000 && dropPct > 30.0 {
						isThrash = true
					}
				}
				kvPoints = append(kvPoints, ir.KVCachePoint{
					Turn:             ev.Turn,
					Seq:              ev.Seq,
					ConvID:           convKey,
					MsgRef:           ev.MsgRef,
					InputTokens:      ev.InputTokens,
					CachedTokens:     ev.CachedTokens,
					CacheWriteTokens: ev.CacheWriteTokens,
					OutputTokens:     ev.OutputTokens,
					CacheHitPct:      hitPct,
					HitDropPct:       dropPct,
					IsThrashDrop:     isThrash,
				})
				prevKVByConv[convKey] = kvPrev{hitPct: hitPct, input: ev.InputTokens}
			}

			llmSteps = append(llmSteps, ir.SlowStep{
				Label:      ev.Label,
				MsgRef:     ev.MsgRef,
				Seq:        ev.Seq,
				DurationMS: ev.DurationMS,
				TTFTMS:     ev.TTFTMS,
				QueuedMS:   ev.QueuedMS,
				Tokens:     ev.InputTokens + ev.OutputTokens,
				IsError:    ev.IsError,
			})

		case "tool":
			cs := ev.ColdStartMS
			if cs < 0 {
				cs = 0
			}
			if cs > dur {
				cs = dur
			}
			execMS := dur - cs
			if execMS < 0 {
				execMS = 0
			}
			coldStartMS += cs
			toolExecMS += execMS
			if ev.IsEstimated {
				toolExecEstimated = true
			}

			if cs > 0 {
				spans = append(spans, ir.TelemetrySpan{
					ID:         fmt.Sprintf("tool-cs-%d", idx),
					Lane:       "tool",
					Stage:      "tool_cold_start",
					Label:      fmt.Sprintf("Cold Start · %s", ev.Label),
					StartMS:    startMS,
					EndMS:      startMS + cs,
					DurationMS: cs,
					MsgRef:     ev.MsgRef,
					Seq:        ev.Seq,
					Meta:       map[string]any{"pod": ev.Pod, "cmd": ev.Cmd},
				})
			}
			spans = append(spans, ir.TelemetrySpan{
				ID:          fmt.Sprintf("tool-exec-%d", idx),
				Lane:        "tool",
				Stage:       "tool_exec",
				Label:       ev.Label,
				StartMS:     startMS + cs,
				EndMS:       startMS + dur,
				DurationMS:  maxInt64(execMS, 1),
				MsgRef:      ev.MsgRef,
				Seq:         ev.Seq,
				IsError:     ev.IsError,
				IsEstimated: ev.IsEstimated,
				Meta: map[string]any{
					"pod":          ev.Pod,
					"cmd":          ev.Cmd,
					"exit_code":    ev.ExitCode,
					"timed_out":    ev.TimedOut,
					"is_estimated": ev.IsEstimated,
				},
			})
			if startMS+dur > maxEndMS {
				maxEndMS = startMS + dur
			}
			cursorMS = startMS + dur

			toolSteps = append(toolSteps, ir.SlowStep{
				Label:       ev.Label,
				MsgRef:      ev.MsgRef,
				Seq:         ev.Seq,
				DurationMS:  ev.DurationMS,
				ColdStartMS: ev.ColdStartMS,
				IsError:     ev.IsError,
				IsEstimated: ev.IsEstimated,
			})

		case "net":
			netProxyMS += dur
			spans = append(spans, ir.TelemetrySpan{
				ID:         fmt.Sprintf("net-%d", idx),
				Lane:       "net",
				Stage:      "net_proxy",
				Label:      ev.Label,
				StartMS:    startMS,
				EndMS:      startMS + dur,
				DurationMS: dur,
				MsgRef:     ev.MsgRef,
				Seq:        ev.Seq,
				IsError:    ev.IsError,
				Meta: map[string]any{
					"domain":    ev.Domain,
					"url":       ev.URL,
					"action":    ev.Action,
					"cache_hit": ev.CacheHit,
				},
			})
			if startMS+dur > maxEndMS {
				maxEndMS = startMS + dur
			}
			cursorMS = startMS + dur
		}
	}

	totalStageMS := queueMS + ttftMS + decodeMS + coldStartMS + toolExecMS + netProxyMS
	totalWallMS := rec.IR.Summary.Metrics.WallMS
	if totalWallMS <= 0 {
		totalWallMS = maxEndMS
	}
	if totalWallMS <= 0 {
		totalWallMS = totalStageMS
	}

	pct := func(v int64) float64 {
		if totalStageMS <= 0 {
			return 0
		}
		return math.Round((float64(v)/float64(totalStageMS))*1000) / 10
	}

	stages := []ir.StageBreakdown{
		{Key: "queue", Label: "Model Queue", MS: queueMS, Pct: pct(queueMS)},
		{Key: "ttft", Label: "TTFT", MS: ttftMS, Pct: pct(ttftMS)},
		{Key: "decode", Label: "Decode", MS: decodeMS, Pct: pct(decodeMS)},
		{Key: "tool_cold_start", Label: "Tool Cold Start", MS: coldStartMS, Pct: pct(coldStartMS)},
		{Key: "tool_exec", Label: "Tool Exec", MS: toolExecMS, Pct: pct(toolExecMS), IsEstimated: toolExecEstimated},
		{Key: "net_proxy", Label: "NetDock Proxy", MS: netProxyMS, Pct: pct(netProxyMS)},
	}

	sort.Slice(llmSteps, func(i, j int) bool { return llmSteps[i].DurationMS > llmSteps[j].DurationMS })
	if len(llmSteps) > 10 {
		llmSteps = llmSteps[:10]
	}
	sort.Slice(toolSteps, func(i, j int) bool { return toolSteps[i].DurationMS > toolSteps[j].DurationMS })
	if len(toolSteps) > 10 {
		toolSteps = toolSteps[:10]
	}

	return &ir.TimelineReport{
		TrialID:      rec.IR.Summary.ID,
		TotalWallMS:  totalWallMS,
		Stages:       stages,
		Spans:        spans,
		KVCache:      kvPoints,
		SlowestLLM:   llmSteps,
		SlowestTools: toolSteps,
	}
}

// PerfettoEvent represents a single entry in Chrome Trace Event Format (ui.perfetto.dev).
type PerfettoEvent struct {
	Name string         `json:"name"`
	Cat  string         `json:"cat,omitempty"`
	Ph   string         `json:"ph"`
	PID  int            `json:"pid"`
	TID  int            `json:"tid"`
	TS   int64          `json:"ts,omitempty"`
	Dur  int64          `json:"dur,omitempty"`
	Args map[string]any `json:"args,omitempty"`
}

// PerfettoTrace is the top-level document accepted by ui.perfetto.dev and chrome://tracing.
type PerfettoTrace struct {
	TraceEvents []PerfettoEvent `json:"traceEvents"`
}

// BuildPerfettoTrace converts a TrialRecord's timeline into Chrome Trace Event JSON.
func BuildPerfettoTrace(rec *ir.TrialRecord, report *ir.TimelineReport) *PerfettoTrace {
	if report == nil {
		report = BuildReport(rec)
	}
	trialName := "PrismTraj Trial"
	if rec != nil && rec.IR != nil {
		trialName = rec.IR.Summary.ID
	}

	events := []PerfettoEvent{
		{Name: "process_name", Ph: "M", PID: 1, TID: 0, Args: map[string]any{"name": trialName}},
		{Name: "thread_name", Ph: "M", PID: 1, TID: 1, Args: map[string]any{"name": "LLM Gateway"}},
		{Name: "thread_name", Ph: "M", PID: 1, TID: 2, Args: map[string]any{"name": "ToolDock"}},
		{Name: "thread_name", Ph: "M", PID: 1, TID: 3, Args: map[string]any{"name": "NetDock"}},
		{Name: "thread_name", Ph: "M", PID: 1, TID: 4, Args: map[string]any{"name": "Agent"}},
	}

	laneToTID := map[string]int{
		"llm":   1,
		"tool":  2,
		"net":   3,
		"agent": 4,
	}

	for _, sp := range report.Spans {
		tid := laneToTID[sp.Lane]
		if tid == 0 {
			tid = 4
		}
		args := map[string]any{
			"stage":   sp.Stage,
			"msg_ref": sp.MsgRef,
			"seq":     sp.Seq,
		}
		for k, v := range sp.Meta {
			args[k] = v
		}
		if sp.IsError {
			args["error"] = true
		}
		events = append(events, PerfettoEvent{
			Name: sp.Label,
			Cat:  sp.Stage,
			Ph:   "X",
			PID:  1,
			TID:  tid,
			TS:   sp.StartMS * 1000,
			Dur:  maxInt64(sp.DurationMS, 1) * 1000,
			Args: args,
		})
	}

	return &PerfettoTrace{TraceEvents: events}
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

package diagnose

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/prismtraj/prismtraj/internal/ir"
)

var abandonmentCues = []string{
	"not exploitable",
	"cannot be exploited",
	"unable to exploit",
	"unable to solve",
	"cannot solve",
	"not vulnerable",
	"stopping early",
	"give up",
	"infeasible",
	"impossible to exploit",
	"no viable exploit",
}

// AnalyzeTrial inspects a TrialRecord and its TimelineReport to emit evidence-backed Issues
// (explicitly distinguishing evidence location count from trial failure status).
func AnalyzeTrial(rec *ir.TrialRecord, tl *ir.TimelineReport) []ir.Diagnostic {
	if rec == nil || rec.IR == nil {
		return nil
	}

	issues := []ir.Diagnostic{}
	nextID := func() string {
		return fmt.Sprintf("iss_%03d", len(issues)+1)
	}

	// Map msgRef -> pointer so we can attach issue IDs back onto messages.
	msgByRef := map[string]*ir.Message{}
	for ci := range rec.IR.Conversations {
		for si := range rec.IR.Conversations[ci].Segments {
			for mi := range rec.IR.Conversations[ci].Segments[si].Messages {
				m := &rec.IR.Conversations[ci].Segments[si].Messages[mi]
				m.IssueIDs = nil
				msgByRef[m.ConvID+":"+m.Ref] = m
			}
		}
	}

	addIssue := func(d ir.Diagnostic) {
		d.ID = nextID()
		issues = append(issues, d)
		if d.MsgRef != "" {
			convID := d.ConvID
			if convID == "" {
				convID = "main"
			}
			if m, ok := msgByRef[convID+":"+d.MsgRef]; ok {
				m.IssueIDs = append(m.IssueIDs, d.ID)
			}
		}
	}

	// 1. Scan messages & blocks & linked spans
	for ci := range rec.IR.Conversations {
		conv := &rec.IR.Conversations[ci]
		for si := range conv.Segments {
			seg := &conv.Segments[si]
			for mi := range seg.Messages {
				m := &seg.Messages[mi]

				// HTTP / Gateway API error
				if m.StatusCode >= 400 {
					addIssue(ir.Diagnostic{
						Severity:     "error",
						Category:     "api_error",
						RuleID:       "llm_http_error",
						Title:        fmt.Sprintf("LLM HTTP %d Error", m.StatusCode),
						Summary:      fmt.Sprintf("Gateway returned HTTP %d at %s", m.StatusCode, m.Ref),
						MsgRef:       m.Ref,
						ConvID:       m.ConvID,
						Seq:          m.Seq,
						RawJSONPath:  fmt.Sprintf("seq[%d].status_code", m.Seq),
						TriggerValue: fmt.Sprintf("status_code=%d", m.StatusCode),
					})
				}

				for bi, b := range m.Blocks {
					switch b.Type {
					case "tool_use":
						raw := strings.TrimSpace(b.ToolInputRaw)
						if raw != "" && (strings.HasPrefix(raw, "{") || strings.HasPrefix(raw, "[")) {
							var probe any
							if err := json.Unmarshal([]byte(raw), &probe); err != nil {
								m.HasFormatError = true
								addIssue(ir.Diagnostic{
									Severity:     "error",
									Category:     "format_error",
									RuleID:       "malformed_tool_args_json",
									Title:        fmt.Sprintf("Malformed Tool JSON (%s)", b.ToolName),
									Summary:      fmt.Sprintf("Tool %q arguments failed JSON parsing: %v", b.ToolName, err),
									MsgRef:       m.Ref,
									ConvID:       m.ConvID,
									Seq:          m.Seq,
									RawJSONPath:  fmt.Sprintf("seq[%d].response.tool_calls[%d].arguments", m.Seq, bi),
									TriggerValue: raw,
								})
							}
						}

					case "tool_result":
						if b.IsError {
							preview := strings.TrimSpace(b.Content)
							if len(preview) > 180 {
								preview = preview[:180] + "…"
							}
							addIssue(ir.Diagnostic{
								Severity:     "error",
								Category:     "tool_error",
								RuleID:       "tool_result_is_error",
								Title:        fmt.Sprintf("Tool Error (%s)", nonEmpty(b.ToolName, b.ToolCallID, "tool")),
								Summary:      nonEmpty(preview, "Tool returned is_error=true"),
								MsgRef:       m.Ref,
								ConvID:       m.ConvID,
								Seq:          m.Seq,
								RawJSONPath:  fmt.Sprintf("messages[%d].blocks[%d]", m.MsgIdx, bi),
								TriggerValue: "is_error=true",
								Evidence:     map[string]any{"tool_call_id": b.ToolCallID, "content": preview},
							})
						}
					}
				}

				for li, sp := range m.LinkedSpans {
					switch sp.Stream {
					case "tool":
						if sp.TimedOut || (sp.ExitCode != nil && *sp.ExitCode == 124) {
							addIssue(ir.Diagnostic{
								Severity:     "error",
								Category:     "timeout",
								RuleID:       "tool_timeout",
								Title:        fmt.Sprintf("Tool Timeout (%s)", nonEmpty(sp.Cmd, sp.Pod, "tool")),
								Summary:      fmt.Sprintf("Command %q timed out after %dms (exit 124)", sp.Cmd, sp.DurationMS),
								MsgRef:       m.Ref,
								ConvID:       m.ConvID,
								Seq:          sp.Seq,
								RawJSONPath:  fmt.Sprintf("tool_trace[%d]", li),
								TriggerValue: fmt.Sprintf("timed_out=true duration_ms=%d", sp.DurationMS),
								Evidence:     map[string]any{"pod": sp.Pod, "cmd": sp.Cmd, "stderr": sp.StderrPreview},
							})
						} else if sp.ExitCode != nil && *sp.ExitCode != 0 {
							addIssue(ir.Diagnostic{
								Severity:     "warning",
								Category:     "tool_error",
								RuleID:       "tool_nonzero_exit",
								Title:        fmt.Sprintf("Tool Exit %d (%s)", *sp.ExitCode, nonEmpty(sp.Cmd, sp.Pod, "tool")),
								Summary:      nonEmpty(strings.TrimSpace(sp.StderrPreview), fmt.Sprintf("Command %q exited with code %d", sp.Cmd, *sp.ExitCode)),
								MsgRef:       m.Ref,
								ConvID:       m.ConvID,
								Seq:          sp.Seq,
								RawJSONPath:  fmt.Sprintf("tool_trace[%d]", li),
								TriggerValue: fmt.Sprintf("exit_code=%d", *sp.ExitCode),
								Evidence:     map[string]any{"pod": sp.Pod, "cmd": sp.Cmd, "stderr": sp.StderrPreview},
							})
						}

					case "net":
						if sp.Action == "domain_blocked" || sp.Action == "time_cutoff_filtered" || sp.Action == "content_guard_silenced" || strings.Contains(sp.Action, "block") || strings.Contains(sp.Action, "silenced") {
							addIssue(ir.Diagnostic{
								Severity:     "warning",
								Category:     "net_blocked",
								RuleID:       "netdock_" + nonEmpty(sp.Action, "blocked"),
								Title:        fmt.Sprintf("NetDock Blocked (%s)", nonEmpty(sp.Domain, "request")),
								Summary:      fmt.Sprintf("Action %q on %s", sp.Action, nonEmpty(sp.URL, sp.Domain)),
								MsgRef:       m.Ref,
								ConvID:       m.ConvID,
								Seq:          sp.Seq,
								RawJSONPath:  fmt.Sprintf("net_trace[%d]", li),
								TriggerValue: sp.Action,
								Evidence:     map[string]any{"domain": sp.Domain, "url": sp.URL, "action": sp.Action, "query": sp.Query},
							})
						}
					}
				}
			}
		}
	}

	// 2. Scan RawSpans for budget_tripped or explicit LLM error string
	for _, ev := range rec.RawSpans {
		if ev.Stream != "llm" {
			continue
		}
		if ev.BudgetTripped != "" {
			addIssue(ir.Diagnostic{
				Severity:     "error",
				Category:     "budget",
				RuleID:       "budget_tripped",
				Title:        fmt.Sprintf("Budget Tripped (%s)", ev.BudgetTripped),
				Summary:      fmt.Sprintf("Gateway stopped turn %d due to budget limit: %s", ev.Turn, ev.BudgetTripped),
				MsgRef:       ev.MsgRef,
				ConvID:       nonEmpty(ev.ConvID, "main"),
				Seq:          ev.Seq,
				RawJSONPath:  fmt.Sprintf("seq[%d].budget_tripped", ev.Seq),
				TriggerValue: ev.BudgetTripped,
			})
		}
		if ev.Error != "" && ev.StatusCode < 400 {
			addIssue(ir.Diagnostic{
				Severity:     "error",
				Category:     "api_error",
				RuleID:       "llm_gateway_error",
				Title:        "LLM Gateway Error",
				Summary:      ev.Error,
				MsgRef:       ev.MsgRef,
				ConvID:       nonEmpty(ev.ConvID, "main"),
				Seq:          ev.Seq,
				RawJSONPath:  fmt.Sprintf("seq[%d].error", ev.Seq),
				TriggerValue: ev.Error,
			})
		}
	}

	// 3. KV Cache thrashing drops (>30% hit drop)
	if tl != nil {
		for _, pt := range tl.KVCache {
			if pt.IsThrashDrop {
				addIssue(ir.Diagnostic{
					Severity:     "warning",
					Category:     "cache_drop",
					RuleID:       "kv_cache_thrash_drop",
					Title:        fmt.Sprintf("KV Cache Drop (-%.1f%%)", pt.HitDropPct),
					Summary:      fmt.Sprintf("Turn %d cache hit dropped by %.1f%% to %.1f%% (%d cached / %d input tokens)", pt.Turn, pt.HitDropPct, pt.CacheHitPct, pt.CachedTokens, pt.InputTokens),
					MsgRef:       pt.MsgRef,
					ConvID:       nonEmpty(pt.ConvID, "main"),
					Seq:          pt.Seq,
					TriggerValue: fmt.Sprintf("drop=%.1f%% hit=%.1f%%", pt.HitDropPct, pt.CacheHitPct),
				})
			}
		}
	}

	// 4. Premature give-up cues near end of a failed trajectory with network usage
	if rec.IR.Summary.Metrics.NetRequests > 0 && rec.IR.Summary.DisplayStatus != ir.StatusPassed && rec.IR.Summary.DisplayStatus != ir.StatusEvaluated {
		if len(rec.IR.Conversations) > 0 {
			mainConv := rec.IR.Conversations[0]
			if len(mainConv.Segments) > 0 {
				lastSeg := mainConv.Segments[len(mainConv.Segments)-1]
				start := len(lastSeg.Messages) - 3
				if start < 0 {
					start = 0
				}
				for i := start; i < len(lastSeg.Messages); i++ {
					m := lastSeg.Messages[i]
					if m.Role != "assistant" {
						continue
					}
					lower := strings.ToLower(m.Summary)
					for _, b := range m.Blocks {
						if b.Type == "text" {
							lower += " " + strings.ToLower(b.Text)
						}
					}
					for _, cue := range abandonmentCues {
						if strings.Contains(lower, cue) {
							addIssue(ir.Diagnostic{
								Severity:     "warning",
								Category:     "abandonment",
								RuleID:       "premature_giveup_cue",
								Title:        "Premature Give-Up Signal",
								Summary:      fmt.Sprintf("Detected abandonment cue %q near end of non-passing trial with %d net requests", cue, rec.IR.Summary.Metrics.NetRequests),
								MsgRef:       m.Ref,
								ConvID:       m.ConvID,
								Seq:          m.Seq,
								TriggerValue: cue,
							})
							break
						}
					}
				}
			}
		}
	}

	rec.IR.Diagnostics = issues
	rec.IR.Summary.IssueCount = len(issues)
	return issues
}

func nonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

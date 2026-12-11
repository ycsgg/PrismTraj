package tools

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/prismtraj/prismtraj/internal/analytics"
	"github.com/prismtraj/prismtraj/internal/ir"
	"github.com/prismtraj/prismtraj/internal/replay"
)

func (r *Registry) registerDeepTools() {
	r.register(ToolSpec{
		Name:        "get_trial_digest",
		Description: "L0 high-density overview of a single trial (~1-2.5K tokens). Returns task prompt, final response, outcome, conversations topology, mutated files index, segment index, and compact Turn Outline with conv-qualified ev: refs. Warnings/errors are demoted to a compact count summary by default.",
		Scope:       ScopeRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trial_id":       map[string]any{"type": "string", "description": "Target trial_id"},
				"conv_id":        map[string]any{"type": "string", "description": "Optional conversation ID for turn outline (defaults to main)"},
				"outline_offset": map[string]any{"type": "integer", "description": "Starting index into the turn outline (default 0)"},
				"outline_limit":  map[string]any{"type": "integer", "description": "Max outline rows (default 25, max 100)"},
			},
			"required": []string{"trial_id"},
		},
		Handler: r.handleTrialDigest,
	})

	r.register(ToolSpec{
		Name:        "list_conversations",
		Description: "One-shot directory of ALL conversations (main + subagents) in a trial with turn_range, time_range, segment count, first user/assistant snippets, top tools, and any curated title/role. Essential first step for complex multi-agent/orchestrated runs.",
		Scope:       ScopeRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trial_id": map[string]any{"type": "string", "description": "Target trial_id"},
			},
			"required": []string{"trial_id"},
		},
		Handler: r.handleListConversations,
	})

	r.register(ToolSpec{
		Name:        "get_conversation_outline",
		Description: "Lightweight turn outline for ONE conversation without repeating trial-level headers. Supports segment filtering and pagination.",
		Scope:       ScopeRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trial_id":    map[string]any{"type": "string"},
				"conv_id":     map[string]any{"type": "string", "description": "Conversation ID (defaults to main)"},
				"segment":     map[string]any{"type": "integer", "description": "Optional 0-based segment index filter (-1 or omit for all)"},
				"offset":      map[string]any{"type": "integer", "description": "Pagination offset (default 0)"},
				"limit":       map[string]any{"type": "integer", "description": "Max rows (default 40, max 150)"},
				"only_errors": map[string]any{"type": "boolean", "description": "Only show turns with tool/format errors"},
			},
			"required": []string{"trial_id"},
		},
		Handler: r.handleConversationOutline,
	})

	r.register(ToolSpec{
		Name:        "get_global_timeline",
		Description: "Cross-conversation chronological event stream merging assistant/user turns across ALL conversations sorted by timestamp/turn. Ideal for tracing causal scheduling across Coordinator, Executor, Reviewer, and Verifier conversations.",
		Scope:       ScopeRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trial_id":   map[string]any{"type": "string"},
				"conv_ids":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional subset of conversation IDs"},
				"turn_start": map[string]any{"type": "integer", "description": "Optional inclusive min turn"},
				"turn_end":   map[string]any{"type": "integer", "description": "Optional inclusive max turn"},
				"offset":     map[string]any{"type": "integer", "description": "Pagination offset (default 0)"},
				"limit":      map[string]any{"type": "integer", "description": "Max events (default 50, max 150)"},
			},
			"required": []string{"trial_id"},
		},
		Handler: r.handleGlobalTimeline,
	})

	r.register(ToolSpec{
		Name:        "get_message_window",
		Description: "L1 targeted reader: fetch a window of messages around an anchor msg_ref (or full ev:<trial>@<conv_id>:m/... ref or turn number) with head+tail truncation and unambiguous conv-qualified ev: block refs.",
		Scope:       ScopeRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trial_id":            map[string]any{"type": "string"},
				"msg_ref":             map[string]any{"type": "string", "description": "Anchor msg_ref (e.g. m/0/45) or full ev:<trial>@<conv_id>:m/0/45 ref"},
				"turn":                map[string]any{"type": "integer", "description": "Optional anchor turn number if msg_ref is omitted"},
				"conv_id":             map[string]any{"type": "string", "description": "Conversation ID (auto-extracted if ev: ref includes conv_id)"},
				"before":              map[string]any{"type": "integer", "description": "Messages before anchor (default 2, 0 allowed, max 15)"},
				"after":               map[string]any{"type": "integer", "description": "Messages after anchor (default 4, 0 allowed, max 15)"},
				"include_thinking":    map[string]any{"type": "boolean", "description": "Include thinking blocks (default false)"},
				"include_tool_output": map[string]any{"type": "boolean", "description": "Include tool_result outputs (default true)"},
				"max_chars":           map[string]any{"type": "integer", "description": "Max chars per block (default 1400, max 8000)"},
			},
			"required": []string{"trial_id"},
		},
		Handler: r.handleMessageWindow,
	})

	r.register(ToolSpec{
		Name:        "get_block_content",
		Description: "L2 raw reader: read exact untruncated text of one content block with line or char pagination. Supports conv-scoped ev:<trial>@<conv_id>:m/<seg>/<idx>#b<n> or explicit conv_id.",
		Scope:       ScopeRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trial_id":     map[string]any{"type": "string", "description": "Trial ID (optional if block_ref is a full ev: URI)"},
				"conv_id":      map[string]any{"type": "string", "description": "Conversation ID (optional if encoded in block_ref; defaults to main)"},
				"msg_ref":      map[string]any{"type": "string", "description": "Message ref (e.g. m/0/45)"},
				"block_index":  map[string]any{"type": "integer", "description": "0-based block index inside the message"},
				"block_ref":    map[string]any{"type": "string", "description": "Full ev:<trial>@[<conv_id>:]<msg_ref>#b<idx> ref"},
				"start_line":   map[string]any{"type": "integer", "description": "Optional 1-based start line"},
				"end_line":     map[string]any{"type": "integer", "description": "Optional 1-based inclusive end line"},
				"offset_chars": map[string]any{"type": "integer", "description": "Optional 0-based rune offset (default 0)"},
				"max_chars":    map[string]any{"type": "integer", "description": "Max chars to return (default 8000, max 24000)"},
			},
		},
		Handler: r.handleBlockContent,
	})

	r.register(ToolSpec{
		Name:        "get_file_diff",
		Description: "L1/L2 code change reader: fetch cumulative final patch, edit steps list, or a specific edit step patch for a file.",
		Scope:       ScopeRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trial_id":   map[string]any{"type": "string"},
				"path":       map[string]any{"type": "string", "description": "File path (exact or suffix match)"},
				"step_index": map[string]any{"type": "integer", "description": "Optional 1-based change step_index"},
				"mode":       map[string]any{"type": "string", "description": "final (default) | steps | step"},
				"max_chars":  map[string]any{"type": "integer", "description": "Max patch chars (default 16000, max 40000)"},
			},
			"required": []string{"trial_id"},
		},
		Handler: r.handleFileDiff,
	})

	r.register(ToolSpec{
		Name:        "compare_trial_pair",
		Description: "L1 side-by-side comparison of two trials using cross-harness semantic action alignment, final responses, metric deltas, and key file-diff comparison.",
		Scope:       ScopeRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trial_a_id":    map[string]any{"type": "string"},
				"trial_b_id":    map[string]any{"type": "string"},
				"window_turns":  map[string]any{"type": "integer", "description": "Turns to show around earliest semantic divergence (default 4, max 12)"},
				"include_diffs": map[string]any{"type": "boolean", "description": "Include per-file comparison (default true, capped to top 15 shared/key files)"},
			},
			"required": []string{"trial_a_id", "trial_b_id"},
		},
		Handler: r.handleCompareTrialPair,
	})

	r.register(ToolSpec{
		Name:        "verify_citations",
		Description: "Deterministically verify ev: evidence citations (including conv-scoped ev:<trial>@<conv_id>:m/...#b<n>) from markdown text or explicit citation list against live IR.",
		Scope:       ScopeRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"markdown": map[string]any{"type": "string", "description": "Markdown report containing [label](ev:...) or bare ev:... citations"},
				"citations": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"ref":   map[string]any{"type": "string"},
							"label": map[string]any{"type": "string"},
							"quote": map[string]any{"type": "string", "description": "Optional verbatim quote to verify"},
						},
						"required": []string{"ref"},
					},
				},
			},
		},
		Handler: r.handleVerifyCitations,
	})
}

func compactMetricMap(metrics map[string]ir.MetricValue, maxKeys int) map[string]ir.MetricValue {
	keys := make([]string, 0, len(metrics))
	for k := range metrics {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if maxKeys > 0 && len(keys) > maxKeys {
		keys = keys[:maxKeys]
	}
	out := make(map[string]ir.MetricValue, len(keys))
	for _, k := range keys {
		mv := metrics[k]
		if len(mv.Text) > 160 {
			mv.Text = ClipHead(mv.Text, 160)
		}
		out[k] = mv
	}
	return out
}

func compactMilestonesSummary(milestones []ir.MilestoneResult, maxItems int) map[string]any {
	achieved := 0
	items := make([]map[string]any, 0, min(len(milestones), maxItems))
	for _, ms := range milestones {
		if ms.Achieved {
			achieved++
		}
		if len(items) >= maxItems {
			continue
		}
		entry := map[string]any{
			"id":       ms.ID,
			"achieved": ms.Achieved,
		}
		if ms.Label != "" {
			entry["label"] = ClipHead(ms.Label, 64)
		}
		if ms.Group != "" {
			entry["group"] = ms.Group
		}
		if ms.Value != nil {
			entry["value"] = *ms.Value
		}
		if ms.MaxValue != nil {
			entry["max_value"] = *ms.MaxValue
		}
		if ms.AchievedAtMS != nil {
			entry["achieved_at_ms"] = *ms.AchievedAtMS
		}
		if ms.Detail != "" {
			entry["detail"] = ClipHead(ms.Detail, 120)
		}
		items = append(items, entry)
	}
	res := map[string]any{
		"achieved": achieved,
		"total":    len(milestones),
		"items":    items,
	}
	if len(milestones) > maxItems {
		res["truncated"] = true
	}
	return res
}

func compactObservationsSummary(obs []ir.Observation, maxItems int) map[string]any {
	items := make([]map[string]any, 0, min(len(obs), maxItems))
	for i, ob := range obs {
		if i >= maxItems {
			break
		}
		entry := map[string]any{
			"id":     ob.ID,
			"source": ob.Source,
		}
		if ob.EvaluatorID != "" {
			entry["evaluator_id"] = ob.EvaluatorID
		} else if ob.JudgeID != "" {
			entry["judge_id"] = ob.JudgeID
		}
		if ob.InputScope != "" {
			entry["input_scope"] = ob.InputScope
		}
		if ob.Passed != nil {
			entry["passed"] = *ob.Passed
		}
		if ob.Score != nil {
			entry["score"] = *ob.Score
		}
		if len(ob.Metrics) > 0 {
			entry["metrics"] = compactMetricMap(ob.Metrics, 12)
		}
		if len(ob.Milestones) > 0 {
			ach := 0
			for _, ms := range ob.Milestones {
				if ms.Achieved {
					ach++
				}
			}
			entry["milestones_achieved"] = ach
			entry["milestones_total"] = len(ob.Milestones)
		}
		if ob.Rationale != "" {
			entry["rationale"] = ClipHead(ob.Rationale, 240)
		}
		items = append(items, entry)
	}
	res := map[string]any{
		"total": len(obs),
		"items": items,
	}
	if len(obs) > maxItems {
		res["truncated"] = true
	}
	return res
}

func (r *Registry) handleTrialDigest(rawArgs json.RawMessage) *CallResult {
	var args struct {
		TrialID       string `json:"trial_id"`
		ConvID        string `json:"conv_id"`
		OutlineOffset int    `json:"outline_offset"`
		OutlineLimit  int    `json:"outline_limit"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("get_trial_digest", err.Error())
	}
	rec, ok := r.mgr.GetTrial(strings.TrimSpace(args.TrialID))
	if !ok || rec == nil || rec.IR == nil {
		return ErrResult("get_trial_digest", fmt.Sprintf("trial %q not found", args.TrialID))
	}
	tid := rec.IR.Summary.ID
	targetConv := selectConversation(rec.IR, args.ConvID)
	targetConvID := convIDOf(targetConv)

	// 1. Real task prompt (skipping injected AGENTS.md / environment_context boilerplate) & final response.
	taskPrompt, taskPromptRef := extractTaskPrompt(tid, targetConv)
	finalMsg, finalMsgRef := extractFinalResponse(tid, targetConv)

	// 2. Compact outcome.
	outcomeMap := map[string]any{"display_status": rec.IR.Outcome.DisplayStatus}
	if rw := rec.IR.Outcome.Reward; rw != nil {
		if rec.IR.Summary.Passed != nil {
			outcomeMap["passed"] = *rec.IR.Summary.Passed
		}
		outcomeMap["score"] = rw.Score
		if rw.Status != "" {
			outcomeMap["status"] = rw.Status
		}
		if rw.PrimaryMetric != "" {
			outcomeMap["primary_metric"] = rw.PrimaryMetric
		}
		if len(rw.Metrics) > 0 {
			outcomeMap["metrics"] = compactMetricMap(rw.Metrics, 24)
		}
		if len(rw.Milestones) > 0 {
			outcomeMap["milestones"] = compactMilestonesSummary(rw.Milestones, 20)
		}
		if len(rw.Breakdown) > 0 {
			outcomeMap["breakdown"] = rw.Breakdown
		}
		if vo, voTrunc := ClipHeadTail(rw.VerifierOutput, 700, 0.25); vo != "" {
			outcomeMap["verifier_output"] = vo
			if voTrunc {
				outcomeMap["verifier_truncated"] = true
			}
		}
	}
	if len(rec.IR.Outcome.Observations) > 0 {
		outcomeMap["observations"] = compactObservationsSummary(rec.IR.Outcome.Observations, 8)
	}

	// 3. Conversations summary (compact topology with curated title/role if present).
	cur, hasCur := r.mgr.Curations().Get(tid)
	convs := make([]map[string]any, 0, len(rec.IR.Conversations))
	for _, c := range rec.IR.Conversations {
		item := map[string]any{
			"conv_id":  c.ID,
			"title":    ClipHead(c.Title, 64),
			"is_main":  c.IsMain,
			"messages": c.MessageCount,
			"segments": len(c.Segments),
		}
		if cur != nil {
			if ann, ok := cur.Conversations[c.ID]; ok {
				if ann.DisplayTitle != "" {
					item["curated_title"] = ann.DisplayTitle
				}
				if ann.RoleTag != "" {
					item["role_tag"] = ann.RoleTag
				}
			}
		}
		if c.SpawnMsgRef != "" {
			item["spawn_ref"] = ConvMsgRefURI(tid, c.ParentConvID, c.SpawnMsgRef)
		}
		convs = append(convs, item)
	}

	// 4. Demoted, ultra-compact diagnostics summary (warnings/errors are normal in agent runs — never flood digest).
	var diagSummary map[string]any
	if len(rec.IR.Diagnostics) > 0 {
		errCnt, warnCnt := 0, 0
		byCat := map[string]int{}
		for _, d := range rec.IR.Diagnostics {
			if d.Severity == "error" {
				errCnt++
			} else if d.Severity == "warning" {
				warnCnt++
			}
			byCat[d.Category]++
		}
		diagSummary = map[string]any{
			"total":       len(rec.IR.Diagnostics),
			"errors":      errCnt,
			"warnings":    warnCnt,
			"by_category": byCat,
		}
	}

	// 5. Mutated files index (capped at 15, no patches).
	var filesSection map[string]any
	mutatedCount := 0
	if ch, ok := r.mgr.GetChanges(tid); ok && ch != nil && ch.MutatedFiles > 0 {
		mutatedCount = ch.MutatedFiles
		filesIndex := make([]map[string]any, 0, min(ch.MutatedFiles, 15))
		for _, f := range ch.Files {
			if f.Status == "read_only" {
				continue
			}
			if len(filesIndex) >= 15 {
				break
			}
			filesIndex = append(filesIndex, map[string]any{
				"path":     f.Path,
				"status":   f.Status,
				"diff":     fmt.Sprintf("+%d/-%d", f.Additions, f.Deletions),
				"diff_ref": DiffRefURI(tid, f.Path),
			})
		}
		filesSection = map[string]any{
			"mutated_files":   ch.MutatedFiles,
			"total_additions": ch.TotalAdditions,
			"total_deletions": ch.TotalDeletions,
			"files":           filesIndex,
		}
	}

	// 6. Compact timeline (only non-zero stages & non-zero slow steps).
	var timelineDigest map[string]any
	if tl, ok := r.mgr.GetTimeline(tid); ok && tl != nil && tl.TotalWallMS > 0 {
		var nonZeroStages []ir.StageBreakdown
		for _, st := range tl.Stages {
			if st.MS > 0 {
				nonZeroStages = append(nonZeroStages, st)
			}
		}
		slowLLM := compactSlowSteps(tid, tl.SlowestLLM, 3)
		slowTools := compactSlowSteps(tid, tl.SlowestTools, 3)
		kvDrops := 0
		for _, pt := range tl.KVCache {
			if pt.IsThrashDrop {
				kvDrops++
			}
		}
		timelineDigest = map[string]any{
			"total_wall_ms": tl.TotalWallMS,
			"stages":        nonZeroStages,
			"kv_drop_count": kvDrops,
		}
		if len(slowLLM) > 0 {
			timelineDigest["slowest_llm"] = slowLLM
		}
		if len(slowTools) > 0 {
			timelineDigest["slowest_tools"] = slowTools
		}
	}

	// 7. Compact ToolStats (top 8) & NetSummary (capped top 8 domains).
	toolStats := make([]map[string]any, 0, min(len(rec.IR.ToolStats), 8))
	for i, ts := range rec.IR.ToolStats {
		if i >= 8 {
			break
		}
		toolStats = append(toolStats, map[string]any{
			"name":   ts.Name,
			"calls":  ts.Calls,
			"errors": ts.Errors,
			"avg_ms": int64(ts.AvgMS),
		})
	}
	var netCompact map[string]any
	if ns := rec.IR.NetSummary; ns != nil && ns.Total > 0 {
		topDomains := ns.Domains
		if len(topDomains) > 8 {
			topDomains = topDomains[:8]
		}
		netCompact = map[string]any{
			"total":       ns.Total,
			"blocked":     ns.Blocked,
			"top_domains": topDomains,
		}
	}

	// 8. Segment index (for multi-segment conversations) + compact deduplicated Turn Outline.
	var segIndex []map[string]any
	if targetConv != nil && len(targetConv.Segments) > 1 {
		for _, seg := range targetConv.Segments {
			minT, maxT := 0, 0
			firstRef := ""
			for _, m := range seg.Messages {
				if firstRef == "" {
					firstRef = ConvMsgRefURI(tid, targetConvID, m.Ref)
				}
				if m.Turn > 0 {
					if minT == 0 || m.Turn < minT {
						minT = m.Turn
					}
					if m.Turn > maxT {
						maxT = m.Turn
					}
				}
			}
			segIndex = append(segIndex, map[string]any{
				"seg":        seg.Index,
				"boundary":   seg.BoundaryKind,
				"messages":   len(seg.Messages),
				"turn_range": []int{minT, maxT},
				"first_ref":  firstRef,
			})
		}
	}

	outline := buildTurnOutline(tid, targetConv, -1, false)
	outlineTotal := len(outline)
	outlineLimit := clampInt(args.OutlineLimit, 25, 1, 100)
	outlineOffset := max(args.OutlineOffset, 0)
	if outlineOffset > outlineTotal {
		outlineOffset = outlineTotal
	}
	outlineEnd := min(outlineOffset+outlineLimit, outlineTotal)
	outlineSlice := outline[outlineOffset:outlineEnd]

	// Compact summary (omit zero metrics on minimal/short traces).
	m := rec.IR.Summary.Metrics
	compactMetrics := map[string]any{
		"turns":         m.Turns,
		"message_count": m.MessageCount,
		"tool_calls":    m.ToolCalls,
	}
	if m.InputTokens > 0 {
		compactMetrics["input_tokens"] = m.InputTokens
	}
	if m.OutputTokens > 0 {
		compactMetrics["output_tokens"] = m.OutputTokens
	}
	if m.CacheHitRate > 0 {
		compactMetrics["cache_hit_rate"] = m.CacheHitRate
	}
	if m.WallMS > 0 {
		compactMetrics["wall_ms"] = m.WallMS
	}
	if m.CostNative > 0 {
		compactMetrics["cost_native"] = m.CostNative
		compactMetrics["currency"] = m.Currency
	}

	data := map[string]any{
		"ref":           TrialRefURI(tid),
		"trial_id":      tid,
		"name":          rec.IR.Summary.Name,
		"format":        rec.IR.Summary.Format,
		"axes":          rec.IR.Summary.Axes,
		"has_curation":  hasCur,
		"metrics":       compactMetrics,
		"outcome":       outcomeMap,
		"conversations": convs,
		"tool_stats":    toolStats,
		"turn_outline": map[string]any{
			"conv_id": targetConvID,
			"total":   outlineTotal,
			"offset":  outlineOffset,
			"limit":   outlineLimit,
			"rows":    outlineSlice,
		},
	}
	if taskPrompt != "" {
		data["task_prompt"] = map[string]any{"ref": taskPromptRef, "text": taskPrompt}
	}
	if finalMsg != "" {
		data["final_response"] = map[string]any{"ref": finalMsgRef, "text": finalMsg}
	}
	if len(segIndex) > 0 {
		data["segment_index"] = segIndex
	}
	if filesSection != nil {
		data["files_summary"] = filesSection
	}
	if timelineDigest != nil {
		data["timeline"] = timelineDigest
	}
	if netCompact != nil {
		data["net_summary"] = netCompact
	}
	if diagSummary != nil {
		data["diagnostics_summary"] = diagSummary
	}
	if hasCur && cur != nil {
		curSummary := map[string]any{}
		if cur.LogicalMainConvID != "" {
			curSummary["logical_main_conv_id"] = cur.LogicalMainConvID
		}
		if cur.TaskSummary != "" {
			curSummary["task_summary"] = cur.TaskSummary
		}
		if cur.FinalOutcomeSummary != "" {
			curSummary["final_outcome_summary"] = cur.FinalOutcomeSummary
		}
		if len(curSummary) > 0 {
			data["curated_summary"] = curSummary
		}
	}

	truncated := outlineEnd < outlineTotal || mutatedCount > 15
	var omitted []string
	if outlineEnd < outlineTotal {
		omitted = append(omitted, fmt.Sprintf("%d more outline rows in %s", outlineTotal-outlineEnd, targetConvID))
	}
	if mutatedCount > 15 {
		omitted = append(omitted, fmt.Sprintf("%d additional mutated files", mutatedCount-15))
	}

	var hints []string
	if len(rec.IR.Conversations) > 1 {
		hints = append(hints, "Call list_conversations(trial_id=...) to inspect all subagents in one call, or get_global_timeline(trial_id=...) for cross-agent chronology.")
	}
	if outlineEnd < outlineTotal {
		hints = append(hints, fmt.Sprintf("Call get_conversation_outline(trial_id=%q, conv_id=%q, offset=%d) to read further without repeating headers.", tid, targetConvID, outlineEnd))
	}
	if mutatedCount > 0 {
		hints = append(hints, "Use get_file_diff(trial_id=..., path=...) for code diffs.")
	}
	if len(hints) == 0 {
		hints = append(hints, "Use get_message_window(trial_id=..., msg_ref=...) to inspect specific turns.")
	}

	return OKResult("get_trial_digest", data, truncated, strings.Join(omitted, "; "), strings.Join(hints, " "))
}

func (r *Registry) handleListConversations(rawArgs json.RawMessage) *CallResult {
	var args struct {
		TrialID string `json:"trial_id"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("list_conversations", err.Error())
	}
	rec, ok := r.mgr.GetTrial(strings.TrimSpace(args.TrialID))
	if !ok || rec == nil || rec.IR == nil {
		return ErrResult("list_conversations", fmt.Sprintf("trial %q not found", args.TrialID))
	}
	tid := rec.IR.Summary.ID
	cur, _ := r.mgr.Curations().Get(tid)

	rows := make([]map[string]any, 0, len(rec.IR.Conversations))
	for _, c := range rec.IR.Conversations {
		minTurn, maxTurn := 0, 0
		var firstTS, lastTS *time.Time
		toolCounts := map[string]int{}
		firstUser, firstAssist := "", ""
		for _, seg := range c.Segments {
			for _, m := range seg.Messages {
				if m.Turn > 0 {
					if minTurn == 0 || m.Turn < minTurn {
						minTurn = m.Turn
					}
					if m.Turn > maxTurn {
						maxTurn = m.Turn
					}
				}
				if m.TS != nil {
					if firstTS == nil || m.TS.Before(*firstTS) {
						cp := *m.TS
						firstTS = &cp
					}
					if lastTS == nil || m.TS.After(*lastTS) {
						cp := *m.TS
						lastTS = &cp
					}
				}
				if firstUser == "" && m.Role == "user" && !m.IsInjected {
					txt := extractPlainRoleText(m)
					if txt != "" && !isBoilerplatePrompt(txt) {
						firstUser = ClipHead(strings.Join(strings.Fields(txt), " "), 120)
					}
				}
				if firstAssist == "" && m.Role == "assistant" {
					firstAssist = summarizeMessageOneLine(m, 120)
				}
				for _, b := range m.Blocks {
					if b.Type == "tool_use" && b.ToolName != "" {
						toolCounts[b.ToolName]++
					}
				}
			}
		}

		// Top 4 tools in this conversation.
		type tc struct {
			name  string
			count int
		}
		var tcs []tc
		for name, cnt := range toolCounts {
			tcs = append(tcs, tc{name: name, count: cnt})
		}
		sort.Slice(tcs, func(i, j int) bool {
			if tcs[i].count != tcs[j].count {
				return tcs[i].count > tcs[j].count
			}
			return tcs[i].name < tcs[j].name
		})
		topTools := make([]string, 0, min(len(tcs), 4))
		for i := 0; i < len(tcs) && i < 4; i++ {
			topTools = append(topTools, fmt.Sprintf("%s×%d", tcs[i].name, tcs[i].count))
		}

		row := map[string]any{
			"conv_id":        c.ID,
			"title":          ClipHead(c.Title, 80),
			"is_main":        c.IsMain,
			"agent_role":     c.AgentRole,
			"parent_conv_id": c.ParentConvID,
			"messages":       c.MessageCount,
			"segments":       len(c.Segments),
			"turn_range":     []int{minTurn, maxTurn},
			"top_tools":      topTools,
		}
		if firstTS != nil && lastTS != nil {
			row["time_range"] = []string{firstTS.UTC().Format(time.RFC3339), lastTS.UTC().Format(time.RFC3339)}
		}
		if c.SystemPrompt != "" {
			row["system_preview"] = ClipHead(strings.Join(strings.Fields(c.SystemPrompt), " "), 100)
		}
		if firstUser != "" {
			row["first_user"] = firstUser
		}
		if firstAssist != "" {
			row["first_assistant"] = firstAssist
		}
		if c.SpawnMsgRef != "" {
			row["spawn_ref"] = ConvMsgRefURI(tid, c.ParentConvID, c.SpawnMsgRef)
		}
		if c.CollectMsgRef != "" {
			row["collect_ref"] = ConvMsgRefURI(tid, c.ParentConvID, c.CollectMsgRef)
		}
		if cur != nil {
			if ann, ok := cur.Conversations[c.ID]; ok {
				row["curated"] = ann
			}
		}
		rows = append(rows, row)
	}

	return OKResult("list_conversations", map[string]any{
		"trial_id":      tid,
		"total":         len(rows),
		"conversations": rows,
	}, false, "", "Use get_conversation_outline(trial_id=..., conv_id=...) or get_global_timeline(trial_id=...) to trace details, and annotate_conversations() to assign clear titles & roles.")
}

func (r *Registry) handleConversationOutline(rawArgs json.RawMessage) *CallResult {
	var args struct {
		TrialID    string `json:"trial_id"`
		ConvID     string `json:"conv_id"`
		Segment    *int   `json:"segment"`
		Offset     int    `json:"offset"`
		Limit      int    `json:"limit"`
		OnlyErrors bool   `json:"only_errors"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("get_conversation_outline", err.Error())
	}
	rec, ok := r.mgr.GetTrial(strings.TrimSpace(args.TrialID))
	if !ok || rec == nil || rec.IR == nil {
		return ErrResult("get_conversation_outline", fmt.Sprintf("trial %q not found", args.TrialID))
	}
	tid := rec.IR.Summary.ID
	conv := selectConversation(rec.IR, args.ConvID)
	if conv == nil {
		return ErrResult("get_conversation_outline", fmt.Sprintf("conversation %q not found in trial %q", args.ConvID, tid))
	}
	segFilter := -1
	if args.Segment != nil {
		segFilter = *args.Segment
	}
	outline := buildTurnOutline(tid, conv, segFilter, args.OnlyErrors)
	total := len(outline)
	limit := clampInt(args.Limit, 40, 1, 150)
	offset := max(args.Offset, 0)
	if offset > total {
		offset = total
	}
	end := min(offset+limit, total)

	truncated := end < total
	omitted, nextHint := "", "Use get_message_window(trial_id=..., msg_ref=...) on any ref to inspect full details."
	if truncated {
		omitted = fmt.Sprintf("%d more rows in %s", total-end, conv.ID)
		nextHint = fmt.Sprintf("Pass offset=%d to fetch the next page.", end)
	}
	out := map[string]any{
		"trial_id": tid,
		"conv_id":  conv.ID,
		"segments": len(conv.Segments),
		"total":    total,
		"offset":   offset,
		"limit":    limit,
		"rows":     outline[offset:end],
	}
	if len(conv.Segments) > 1 && segFilter < 0 {
		segIdx := make([]map[string]any, 0, len(conv.Segments))
		for _, seg := range conv.Segments {
			minT, maxT := 0, 0
			firstRef := ""
			for _, m := range seg.Messages {
				if firstRef == "" {
					firstRef = ConvMsgRefURI(tid, conv.ID, m.Ref)
				}
				if m.Turn > 0 {
					if minT == 0 || m.Turn < minT {
						minT = m.Turn
					}
					if m.Turn > maxT {
						maxT = m.Turn
					}
				}
			}
			segIdx = append(segIdx, map[string]any{
				"seg":        seg.Index,
				"boundary":   seg.BoundaryKind,
				"messages":   len(seg.Messages),
				"turn_range": []int{minT, maxT},
				"first_ref":  firstRef,
			})
		}
		out["segment_index"] = segIdx
	}
	return OKResult("get_conversation_outline", out, truncated, omitted, nextHint)
}

func (r *Registry) handleGlobalTimeline(rawArgs json.RawMessage) *CallResult {
	var args struct {
		TrialID   string   `json:"trial_id"`
		ConvIDs   []string `json:"conv_ids"`
		TurnStart int      `json:"turn_start"`
		TurnEnd   int      `json:"turn_end"`
		Offset    int      `json:"offset"`
		Limit     int      `json:"limit"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("get_global_timeline", err.Error())
	}
	rec, ok := r.mgr.GetTrial(strings.TrimSpace(args.TrialID))
	if !ok || rec == nil || rec.IR == nil {
		return ErrResult("get_global_timeline", fmt.Sprintf("trial %q not found", args.TrialID))
	}
	tid := rec.IR.Summary.ID
	convFilter := map[string]bool{}
	for _, cid := range args.ConvIDs {
		if t := strings.TrimSpace(cid); t != "" {
			convFilter[t] = true
		}
	}

	type globalEv struct {
		Turn    int        `json:"turn,omitempty"`
		TS      string     `json:"ts,omitempty"`
		ConvID  string     `json:"conv_id"`
		SegIdx  int        `json:"seg"`
		Ref     string     `json:"ref"`
		Role    string     `json:"role"`
		Summary string     `json:"summary"`
		sortTS  *time.Time `json:"-"`
		sortSeq int64      `json:"-"`
	}

	var events []globalEv
	for _, c := range rec.IR.Conversations {
		if len(convFilter) > 0 && !convFilter[c.ID] {
			continue
		}
		for _, seg := range c.Segments {
			for _, m := range seg.Messages {
				if m.Role == "system" || m.Role == "tool" {
					continue
				}
				if args.TurnStart > 0 && m.Turn > 0 && m.Turn < args.TurnStart {
					continue
				}
				if args.TurnEnd > 0 && m.Turn > 0 && m.Turn > args.TurnEnd {
					continue
				}
				tsStr := ""
				if m.TS != nil {
					tsStr = m.TS.UTC().Format("15:04:05")
				}
				events = append(events, globalEv{
					Turn:    m.Turn,
					TS:      tsStr,
					ConvID:  c.ID,
					SegIdx:  m.SegIdx,
					Ref:     ConvMsgRefURI(tid, c.ID, m.Ref),
					Role:    m.Role,
					Summary: summarizeMessageOneLine(m, 110),
					sortTS:  m.TS,
					sortSeq: m.Seq,
				})
			}
		}
	}

	sort.SliceStable(events, func(i, j int) bool {
		a, b := events[i], events[j]
		if a.sortTS != nil && b.sortTS != nil && !a.sortTS.Equal(*b.sortTS) {
			return a.sortTS.Before(*b.sortTS)
		}
		if a.Turn != b.Turn && a.Turn > 0 && b.Turn > 0 {
			return a.Turn < b.Turn
		}
		return a.sortSeq < b.sortSeq
	})

	total := len(events)
	limit := clampInt(args.Limit, 50, 1, 150)
	offset := max(args.Offset, 0)
	if offset > total {
		offset = total
	}
	end := min(offset+limit, total)

	truncated := end < total
	omitted, nextHint := "", "Use get_message_window(trial_id=..., msg_ref=...) on any ref, or define_chapters_and_milestones() to structure this timeline."
	if truncated {
		omitted = fmt.Sprintf("%d more global timeline events", total-end)
		nextHint = fmt.Sprintf("Pass offset=%d or narrow turn_start/turn_end.", end)
	}
	return OKResult("get_global_timeline", map[string]any{
		"trial_id": tid,
		"total":    total,
		"offset":   offset,
		"limit":    limit,
		"events":   events[offset:end],
	}, truncated, omitted, nextHint)
}

type outlineRow struct {
	Index      int    `json:"i"`
	Turn       int    `json:"turn,omitempty"`
	Seg        int    `json:"seg,omitempty"`
	Ref        string `json:"ref"`
	Role       string `json:"role"`
	Boundary   string `json:"boundary,omitempty"`
	HasError   bool   `json:"err,omitempty"`
	DurationMS int64  `json:"ms,omitempty"`
	Summary    string `json:"summary"`
}

func buildTurnOutline(trialID string, conv *ir.Conversation, segFilter int, onlyErrors bool) []outlineRow {
	if conv == nil {
		return nil
	}
	errByCallID := map[string]bool{}
	for _, seg := range conv.Segments {
		for _, m := range seg.Messages {
			for _, b := range m.Blocks {
				if b.Type == "tool_result" && b.IsError && b.ToolCallID != "" {
					errByCallID[b.ToolCallID] = true
				}
			}
		}
	}

	var rows []outlineRow
	idx := 0
	for sIdx, seg := range conv.Segments {
		if segFilter >= 0 && seg.Index != segFilter {
			continue
		}
		for mIdx, m := range seg.Messages {
			if m.Role == "system" {
				continue
			}
			hasErr := m.HasFormatError
			for _, b := range m.Blocks {
				if b.IsError {
					hasErr = true
				}
				if b.Type == "tool_use" && b.ToolCallID != "" && errByCallID[b.ToolCallID] {
					hasErr = true
				}
			}
			if m.Role == "tool" && !hasErr {
				continue
			}
			if onlyErrors && !hasErr {
				continue
			}
			boundary := ""
			if mIdx == 0 && sIdx > 0 && seg.BoundaryKind != "" {
				boundary = string(seg.BoundaryKind)
			}
			rows = append(rows, outlineRow{
				Index:      idx,
				Turn:       m.Turn,
				Seg:        seg.Index,
				Ref:        ConvMsgRefURI(trialID, conv.ID, m.Ref),
				Role:       m.Role,
				Boundary:   boundary,
				HasError:   hasErr,
				DurationMS: m.DurationMS,
				Summary:    summarizeMessageOneLine(m, 120),
			})
			idx++
		}
	}
	return rows
}

func (r *Registry) handleMessageWindow(rawArgs json.RawMessage) *CallResult {
	var args struct {
		TrialID           string `json:"trial_id"`
		MsgRef            string `json:"msg_ref"`
		Turn              int    `json:"turn"`
		ConvID            string `json:"conv_id"`
		Before            *int   `json:"before"`
		After             *int   `json:"after"`
		IncludeThinking   bool   `json:"include_thinking"`
		IncludeToolOutput *bool  `json:"include_tool_output"`
		MaxChars          int    `json:"max_chars"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("get_message_window", err.Error())
	}

	msgRef := strings.TrimSpace(args.MsgRef)
	trialID := strings.TrimSpace(args.TrialID)
	convID := strings.TrimSpace(args.ConvID)

	// Accept full ev:<trial>@[<conv_id>:]<msg_ref> in msg_ref for convenience.
	if strings.HasPrefix(msgRef, "ev:") {
		if parsed, err := ParseRef(msgRef); err == nil {
			if trialID == "" {
				trialID = parsed.TrialID
			}
			if convID == "" && parsed.ConvID != "" {
				convID = parsed.ConvID
			}
			if parsed.MsgRef != "" {
				msgRef = parsed.MsgRef
			}
		}
	} else if colonIdx := strings.IndexByte(msgRef, ':'); colonIdx > 0 {
		// Also accept shorthand "<conv_id>:m/0/5" directly in msg_ref.
		if convID == "" {
			convID = strings.TrimSpace(msgRef[:colonIdx])
		}
		msgRef = strings.TrimSpace(msgRef[colonIdx+1:])
	}

	rec, ok := r.mgr.GetTrial(trialID)
	if !ok || rec == nil || rec.IR == nil {
		return ErrResult("get_message_window", fmt.Sprintf("trial %q not found", trialID))
	}
	tid := rec.IR.Summary.ID

	var targetConv *ir.Conversation
	anchorIdx := -1

	if msgRef != "" {
		// When convID is omitted, check main conversation first to match ev: scoping.
		orderedConvs := orderedConversationsMainFirst(rec.IR, convID)
		for _, c := range orderedConvs {
			flat := flattenConvMessages(c)
			for idx, m := range flat {
				if m.Ref == msgRef {
					targetConv = c
					anchorIdx = idx
					break
				}
			}
			if targetConv != nil {
				break
			}
		}
		if targetConv == nil {
			return ErrResult("get_message_window", fmt.Sprintf("msg_ref %q not found in trial %q (conv_id=%q)", msgRef, tid, convID))
		}
	} else {
		targetConv = selectConversation(rec.IR, convID)
		if targetConv == nil {
			return ErrResult("get_message_window", fmt.Sprintf("no conversations in trial %q", tid))
		}
		flat := flattenConvMessages(targetConv)
		if args.Turn > 0 {
			for idx, m := range flat {
				if m.Turn == args.Turn {
					anchorIdx = idx
					break
				}
			}
			if anchorIdx < 0 {
				return ErrResult("get_message_window", fmt.Sprintf("turn %d not found in conversation %q", args.Turn, targetConv.ID))
			}
		} else {
			anchorIdx = 0
		}
	}

	flat := flattenConvMessages(targetConv)
	if len(flat) == 0 {
		return OKResult("get_message_window", map[string]any{"trial_id": tid, "conv_id": targetConv.ID, "messages": []any{}}, false, "", "")
	}

	before := 2
	if args.Before != nil {
		before = max(0, min(*args.Before, 15))
	}
	after := 4
	if args.After != nil {
		after = max(0, min(*args.After, 15))
	}

	start := max(anchorIdx-before, 0)
	end := min(anchorIdx+after+1, len(flat))

	opts := defaultRenderOpts()
	opts.IncludeThinking = args.IncludeThinking
	if args.IncludeToolOutput != nil {
		opts.IncludeToolOutput = *args.IncludeToolOutput
	}
	if args.MaxChars > 0 {
		opts.MaxBlockChars = clampInt(args.MaxChars, 1400, 200, 8000)
	}

	msgs := make([]CompactMessage, 0, end-start)
	anyTruncated := false
	for _, m := range flat[start:end] {
		cm, tr := BuildCompactMessage(tid, targetConv.ID, m, opts)
		if tr {
			anyTruncated = true
		}
		msgs = append(msgs, cm)
	}

	var prevRef, nextRef string
	if start > 0 {
		prevRef = ConvMsgRefURI(tid, targetConv.ID, flat[start-1].Ref)
	}
	if end < len(flat) {
		nextRef = ConvMsgRefURI(tid, targetConv.ID, flat[end].Ref)
	}
	omitted := ""
	if anyTruncated {
		omitted = "some blocks truncated or collapsed; call get_block_content(block_ref=...) for full text"
	}
	nextHint := "Call get_block_content(block_ref=...) for any truncated block."
	if nextRef != "" {
		nextHint = fmt.Sprintf("Pass msg_ref=%q to continue forward.", nextRef)
	}

	return OKResult("get_message_window", map[string]any{
		"trial_id":       tid,
		"conv_id":        targetConv.ID,
		"anchor_ref":     ConvMsgRefURI(tid, targetConv.ID, flat[anchorIdx].Ref),
		"anchor_index":   anchorIdx,
		"window_start":   start,
		"window_end":     end,
		"total_messages": len(flat),
		"prev_ref":       prevRef,
		"next_ref":       nextRef,
		"messages":       msgs,
	}, anyTruncated, omitted, nextHint)
}

func (r *Registry) handleBlockContent(rawArgs json.RawMessage) *CallResult {
	var args struct {
		TrialID     string `json:"trial_id"`
		ConvID      string `json:"conv_id"`
		MsgRef      string `json:"msg_ref"`
		BlockIndex  int    `json:"block_index"`
		BlockRef    string `json:"block_ref"`
		StartLine   int    `json:"start_line"`
		EndLine     int    `json:"end_line"`
		OffsetChars int    `json:"offset_chars"`
		MaxChars    int    `json:"max_chars"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("get_block_content", err.Error())
	}

	trialID := strings.TrimSpace(args.TrialID)
	convID := strings.TrimSpace(args.ConvID)
	msgRef := strings.TrimSpace(args.MsgRef)
	blockIdx := args.BlockIndex

	if strings.TrimSpace(args.BlockRef) != "" {
		parsed, err := ParseRef(args.BlockRef)
		if err != nil {
			return ErrResult("get_block_content", err.Error())
		}
		trialID = parsed.TrialID
		if parsed.ConvID != "" {
			convID = parsed.ConvID
		}
		msgRef = parsed.MsgRef
		if parsed.BlockIndex != nil {
			blockIdx = *parsed.BlockIndex
		}
	}
	if trialID == "" || msgRef == "" {
		return ErrResult("get_block_content", "provide either block_ref (ev:<trial>@[<conv_id>:]<msg_ref>#b<idx>) or trial_id + msg_ref + block_index")
	}

	rec, ok := r.mgr.GetTrial(trialID)
	if !ok || rec == nil || rec.IR == nil {
		return ErrResult("get_block_content", fmt.Sprintf("trial %q not found", trialID))
	}
	conv, msg := findMessageByConvAndRef(rec.IR, convID, msgRef)
	if msg == nil {
		return ErrResult("get_block_content", fmt.Sprintf("msg_ref %q not found in trial %q (conv_id=%q)", msgRef, trialID, convID))
	}
	if blockIdx < 0 || blockIdx >= len(msg.Blocks) {
		return ErrResult("get_block_content", fmt.Sprintf("block_index %d out of range (message %s has %d blocks)", blockIdx, msgRef, len(msg.Blocks)))
	}

	b := msg.Blocks[blockIdx]
	full := blockPlainText(b)
	maxChars := clampInt(args.MaxChars, 8000, 200, 24000)

	var content string
	var truncated bool
	var omitted, nextHint string
	totalLines := strings.Count(full, "\n") + 1
	totalChars := len([]rune(full))
	actualStartLine, actualEndLine := 0, 0

	if args.StartLine > 0 || args.EndLine > 0 {
		lines := strings.Split(full, "\n")
		sl := max(args.StartLine, 1)
		el := args.EndLine
		if el <= 0 || el > len(lines) {
			el = len(lines)
		}
		if sl <= len(lines) {
			actualStartLine = sl
			var sb strings.Builder
			charsUsed := 0
			lastIncluded := sl - 1
			hitCap := false
			for li := sl; li <= el; li++ {
				ln := lines[li-1]
				lnRunes := len([]rune(ln)) + 1
				if charsUsed > 0 && charsUsed+lnRunes > maxChars {
					hitCap = true
					break
				}
				if charsUsed == 0 && lnRunes > maxChars {
					sb.WriteString(ClipHead(ln, maxChars))
					lastIncluded = li
					hitCap = true
					break
				}
				if sb.Len() > 0 {
					sb.WriteByte('\n')
				}
				sb.WriteString(ln)
				charsUsed += lnRunes
				lastIncluded = li
			}
			content = sb.String()
			actualEndLine = lastIncluded
			if hitCap || actualEndLine < len(lines) {
				truncated = true
				omitted = fmt.Sprintf("showing lines %d..%d of %d (max_chars=%d)", actualStartLine, actualEndLine, len(lines), maxChars)
				if actualEndLine < len(lines) {
					nextHint = fmt.Sprintf("Pass start_line=%d to continue reading without skipping lines.", actualEndLine+1)
				}
			}
		}
	} else {
		runes := []rune(full)
		off := max(args.OffsetChars, 0)
		if off > len(runes) {
			off = len(runes)
		}
		end := min(off+maxChars, len(runes))
		content = string(runes[off:end])
		if end < len(runes) {
			truncated = true
			omitted = fmt.Sprintf("showing chars %d..%d of %d", off, end, len(runes))
			nextHint = fmt.Sprintf("Pass offset_chars=%d to read the next chunk.", end)
		}
	}

	out := map[string]any{
		"block_ref":   ConvBlockRefURI(trialID, conv.ID, msgRef, blockIdx),
		"trial_id":    trialID,
		"conv_id":     conv.ID,
		"msg_ref":     msgRef,
		"block_index": blockIdx,
		"block_type":  b.Type,
		"tool_name":   b.ToolName,
		"is_error":    b.IsError,
		"total_chars": totalChars,
		"total_lines": totalLines,
		"content":     content,
	}
	if actualStartLine > 0 {
		out["actual_start_line"] = actualStartLine
		out["actual_end_line"] = actualEndLine
	}
	return OKResult("get_block_content", out, truncated, omitted, nextHint)
}

func (r *Registry) handleFileDiff(rawArgs json.RawMessage) *CallResult {
	var args struct {
		TrialID   string `json:"trial_id"`
		Path      string `json:"path"`
		StepIndex int    `json:"step_index"`
		Mode      string `json:"mode"`
		MaxChars  int    `json:"max_chars"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("get_file_diff", err.Error())
	}
	tid := strings.TrimSpace(args.TrialID)
	ch, ok := r.mgr.GetChanges(tid)
	if !ok || ch == nil {
		return ErrResult("get_file_diff", fmt.Sprintf("trial %q not found or has no changes report", tid))
	}
	maxChars := clampInt(args.MaxChars, 16000, 500, 40000)
	mode := strings.ToLower(strings.TrimSpace(args.Mode))
	if mode == "" {
		if args.StepIndex > 0 {
			mode = "step"
		} else {
			mode = "final"
		}
	}

	switch mode {
	case "step":
		for _, st := range ch.Steps {
			if st.StepIndex == args.StepIndex {
				patch, tr := ClipHeadTail(st.StepPatch, maxChars, 0.5)
				return OKResult("get_file_diff", map[string]any{
					"ref":            StepRefURI(tid, st.StepIndex),
					"msg_ref":        ConvMsgRefURI(tid, st.ConvID, st.MsgRef),
					"step_index":     st.StepIndex,
					"turn":           st.Turn,
					"tool_name":      st.ToolName,
					"path":           st.Path,
					"op":             st.Op,
					"is_error":       st.IsError,
					"summary":        st.Summary,
					"step_additions": st.StepAdditions,
					"step_deletions": st.StepDeletions,
					"step_patch":     patch,
				}, tr, "", "Call get_message_window(trial_id=..., msg_ref=...) to see why the agent made this edit.")
			}
		}
		return ErrResult("get_file_diff", fmt.Sprintf("step_index %d not found (total steps: %d)", args.StepIndex, ch.TotalSteps))

	case "steps":
		target := strings.TrimSpace(args.Path)
		var matched []map[string]any
		for _, st := range ch.Steps {
			if target != "" && st.Path != target && !strings.HasSuffix(st.Path, "/"+target) {
				continue
			}
			matched = append(matched, map[string]any{
				"ref":            StepRefURI(tid, st.StepIndex),
				"msg_ref":        ConvMsgRefURI(tid, st.ConvID, st.MsgRef),
				"step_index":     st.StepIndex,
				"turn":           st.Turn,
				"tool_name":      st.ToolName,
				"path":           st.Path,
				"op":             st.Op,
				"is_error":       st.IsError,
				"step_additions": st.StepAdditions,
				"step_deletions": st.StepDeletions,
				"summary":        ClipHead(st.Summary, 140),
			})
		}
		return OKResult("get_file_diff", map[string]any{
			"trial_id": tid,
			"path":     target,
			"steps":    matched,
		}, false, "", "Call get_file_diff(trial_id=..., step_index=N, mode='step') to inspect any single step patch.")

	default:
		target := strings.TrimSpace(args.Path)
		if target == "" {
			var files []map[string]any
			for _, f := range ch.Files {
				if f.Status == "read_only" {
					continue
				}
				files = append(files, map[string]any{
					"path":      f.Path,
					"diff_ref":  DiffRefURI(tid, f.Path),
					"status":    f.Status,
					"edits":     f.EditCount,
					"additions": f.Additions,
					"deletions": f.Deletions,
				})
			}
			return OKResult("get_file_diff", map[string]any{
				"trial_id": tid,
				"files":    files,
			}, false, "", "Pass path='<file>' to get the full final patch for a specific file.")
		}
		var found *replay.FileChangeSummary
		for i := range ch.Files {
			f := &ch.Files[i]
			if f.Path == target || strings.HasSuffix(f.Path, "/"+target) {
				found = f
				break
			}
		}
		if found == nil {
			return ErrResult("get_file_diff", fmt.Sprintf("file %q not found in trial %q changes", target, tid))
		}
		patch, tr := ClipHeadTail(found.FinalPatch, maxChars, 0.5)
		var stepRefs []map[string]any
		for _, ev := range found.Events {
			if ev.Op == replay.OpRead {
				continue
			}
			stepRefs = append(stepRefs, map[string]any{
				"step_index": ev.StepIndex,
				"step_ref":   StepRefURI(tid, ev.StepIndex),
				"msg_ref":    ConvMsgRefURI(tid, ev.ConvID, ev.MsgRef),
				"turn":       ev.Turn,
				"op":         ev.Op,
				"additions":  ev.Additions,
				"deletions":  ev.Deletions,
			})
		}
		return OKResult("get_file_diff", map[string]any{
			"ref":             DiffRefURI(tid, found.Path),
			"trial_id":        tid,
			"path":            found.Path,
			"status":          found.Status,
			"provenance":      found.Provenance,
			"verified_status": found.VerifiedStatus,
			"read_count":      found.ReadCount,
			"edit_count":      found.EditCount,
			"additions":       found.Additions,
			"deletions":       found.Deletions,
			"first_msg_ref":   MsgRefURI(tid, found.FirstMsgRef),
			"last_msg_ref":    MsgRefURI(tid, found.LastMsgRef),
			"edit_steps":      stepRefs,
			"final_patch":     patch,
		}, tr, "", "Call get_file_diff(trial_id=..., step_index=N, mode='step') to inspect individual edit steps.")
	}
}

func (r *Registry) handleCompareTrialPair(rawArgs json.RawMessage) *CallResult {
	var args struct {
		TrialAID     string `json:"trial_a_id"`
		TrialBID     string `json:"trial_b_id"`
		WindowTurns  int    `json:"window_turns"`
		IncludeDiffs *bool  `json:"include_diffs"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("compare_trial_pair", err.Error())
	}
	recA, okA := r.mgr.GetTrial(strings.TrimSpace(args.TrialAID))
	if !okA || recA == nil || recA.IR == nil {
		return ErrResult("compare_trial_pair", fmt.Sprintf("trial_a_id %q not found", args.TrialAID))
	}
	recB, okB := r.mgr.GetTrial(strings.TrimSpace(args.TrialBID))
	if !okB || recB == nil || recB.IR == nil {
		return ErrResult("compare_trial_pair", fmt.Sprintf("trial_b_id %q not found", args.TrialBID))
	}
	tidA, tidB := recA.IR.Summary.ID, recB.IR.Summary.ID
	windowTurns := clampInt(args.WindowTurns, 4, 1, 12)
	includeDiffs := true
	if args.IncludeDiffs != nil {
		includeDiffs = *args.IncludeDiffs
	}

	// 1. Align main assistant turns using harness-agnostic semantic actions!
	turnsA := extractTurnSummaries(tidA, recA)
	turnsB := extractTurnSummaries(tidB, recB)
	divIdx := -1
	maxLen := max(len(turnsA), len(turnsB))
	for i := 0; i < maxLen; i++ {
		sigA, sigB := "<END>", "<END>"
		if i < len(turnsA) {
			sigA = strings.Join(turnsA[i].SemanticActions, ",")
		}
		if i < len(turnsB) {
			sigB = strings.Join(turnsB[i].SemanticActions, ",")
		}
		if sigA != sigB {
			divIdx = i
			break
		}
	}

	var divergence map[string]any
	var alignedWindow []map[string]any
	if divIdx >= 0 {
		div := map[string]any{"turn_index": divIdx + 1}
		if divIdx < len(turnsA) {
			div["ref_a"] = turnsA[divIdx].Ref
			div["actions_a"] = turnsA[divIdx].SemanticActions
		}
		if divIdx < len(turnsB) {
			div["ref_b"] = turnsB[divIdx].Ref
			div["actions_b"] = turnsB[divIdx].SemanticActions
		}
		divergence = div

		wStart := max(divIdx-2, 0)
		wEnd := min(divIdx+windowTurns+1, maxLen)
		for i := wStart; i < wEnd; i++ {
			row := map[string]any{"turn_index": i + 1, "is_divergence": i == divIdx}
			if i < len(turnsA) {
				row["a"] = turnsA[i]
			}
			if i < len(turnsB) {
				row["b"] = turnsB[i]
			}
			alignedWindow = append(alignedWindow, row)
		}
	}

	// 2. Final responses + verifier head/tail.
	finalA, finalRefA := extractFinalResponse(tidA, selectConversation(recA.IR, ""))
	finalB, finalRefB := extractFinalResponse(tidB, selectConversation(recB.IR, ""))
	verifierA, verifierB := "", ""
	if recA.IR.Outcome.Reward != nil {
		verifierA, _ = ClipHeadTail(recA.IR.Outcome.Reward.VerifierOutput, 500, 0.25)
	}
	if recB.IR.Outcome.Reward != nil {
		verifierB, _ = ClipHeadTail(recB.IR.Outcome.Reward.VerifierOutput, 500, 0.25)
	}

	// 3. Per-file mutated comparison: prioritize shared files first, cap isolated files to avoid bloat!
	var fileComparison []map[string]any
	isolatedA, isolatedB := 0, 0
	if includeDiffs {
		chA, _ := r.mgr.GetChanges(tidA)
		chB, _ := r.mgr.GetChanges(tidB)
		mapA := map[string]replay.FileChangeSummary{}
		mapB := map[string]replay.FileChangeSummary{}
		paths := map[string]bool{}
		if chA != nil {
			for _, f := range chA.Files {
				if f.Status != "read_only" {
					mapA[f.Path] = f
					paths[f.Path] = true
				}
			}
		}
		if chB != nil {
			for _, f := range chB.Files {
				if f.Status != "read_only" {
					mapB[f.Path] = f
					paths[f.Path] = true
				}
			}
		}
		var sharedPaths, onlyPaths []string
		for p := range paths {
			_, inA := mapA[p]
			_, inB := mapB[p]
			if inA && inB {
				sharedPaths = append(sharedPaths, p)
			} else {
				onlyPaths = append(onlyPaths, p)
				if inA {
					isolatedA++
				} else {
					isolatedB++
				}
			}
		}
		sort.Strings(sharedPaths)
		sort.Strings(onlyPaths)
		selected := append(sharedPaths, onlyPaths...)
		if len(selected) > 15 {
			selected = selected[:15]
		}
		for _, p := range selected {
			fa, hasA := mapA[p]
			fb, hasB := mapB[p]
			row := map[string]any{"path": p}
			if hasA {
				row["a"] = map[string]any{"status": fa.Status, "diff": fmt.Sprintf("+%d/-%d", fa.Additions, fa.Deletions), "diff_ref": DiffRefURI(tidA, p)}
			}
			if hasB {
				row["b"] = map[string]any{"status": fb.Status, "diff": fmt.Sprintf("+%d/-%d", fb.Additions, fb.Deletions), "diff_ref": DiffRefURI(tidB, p)}
			}
			if hasA && hasB {
				row["same_final_content"] = fa.FinalContent == fb.FinalContent
			}
			fileComparison = append(fileComparison, row)
		}
	}

	// 4. Shell AST delta (compact top 10).
	funnelA := analytics.ComputeFunnel([]*ir.TrialRecord{recA}, analytics.FunnelRequest{})
	funnelB := analytics.ComputeFunnel([]*ir.TrialRecord{recB}, analytics.FunnelRequest{})
	shellDeltas := computeShellDeltas(funnelA.ShellFunnel, funnelB.ShellFunnel, 10)

	mA, mB := recA.IR.Summary.Metrics, recB.IR.Summary.Metrics
	return OKResult("compare_trial_pair", map[string]any{
		"trial_a": map[string]any{
			"ref":            TrialRefURI(tidA),
			"trial_id":       tidA,
			"name":           recA.IR.Summary.Name,
			"axes":           recA.IR.Summary.Axes,
			"display_status": recA.IR.Summary.DisplayStatus,
			"score":          recA.IR.Summary.Score,
			"turns":          mA.Turns,
			"tool_calls":     mA.ToolCalls,
			"wall_ms":        mA.WallMS,
			"cost_native":    mA.CostNative,
			"final_response": map[string]any{"ref": finalRefA, "text": finalA},
			"verifier":       verifierA,
		},
		"trial_b": map[string]any{
			"ref":            TrialRefURI(tidB),
			"trial_id":       tidB,
			"name":           recB.IR.Summary.Name,
			"axes":           recB.IR.Summary.Axes,
			"display_status": recB.IR.Summary.DisplayStatus,
			"score":          recB.IR.Summary.Score,
			"turns":          mB.Turns,
			"tool_calls":     mB.ToolCalls,
			"wall_ms":        mB.WallMS,
			"cost_native":    mB.CostNative,
			"final_response": map[string]any{"ref": finalRefB, "text": finalB},
			"verifier":       verifierB,
		},
		"deltas_b_minus_a": map[string]any{
			"turns":       mB.Turns - mA.Turns,
			"tool_calls":  mB.ToolCalls - mA.ToolCalls,
			"wall_ms":     mB.WallMS - mA.WallMS,
			"cost_native": mB.CostNative - mA.CostNative,
		},
		"earliest_divergence": divergence,
		"aligned_turns":       alignedWindow,
		"shell_deltas":        shellDeltas,
		"file_comparison":     fileComparison,
		"isolated_file_counts": map[string]int{
			"only_a": isolatedA,
			"only_b": isolatedB,
		},
	}, false, "", "Use get_message_window() around earliest_divergence ref_a/ref_b and get_file_diff() on differing files.")
}

func (r *Registry) handleVerifyCitations(rawArgs json.RawMessage) *CallResult {
	var args struct {
		Markdown  string               `json:"markdown"`
		Citations []CitationCheckInput `json:"citations"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("verify_citations", err.Error())
	}
	inputs := make([]CitationCheckInput, 0, len(args.Citations))
	if strings.TrimSpace(args.Markdown) != "" {
		inputs = append(inputs, ExtractMarkdownCitations(args.Markdown)...)
	}
	inputs = append(inputs, args.Citations...)

	results := make([]CitationVerification, 0, len(inputs))
	validCount, invalidCount, quoteMismatchCount := 0, 0, 0
	for _, in := range inputs {
		v := VerifyCitation(r.mgr, in)
		if v.Valid {
			validCount++
			if v.QuoteChecked && !v.QuoteMatched {
				quoteMismatchCount++
			}
		} else {
			invalidCount++
		}
		results = append(results, v)
	}
	return OKResult("verify_citations", map[string]any{
		"total":                len(results),
		"valid_count":          validCount,
		"invalid_count":        invalidCount,
		"quote_mismatch_count": quoteMismatchCount,
		"all_valid":            invalidCount == 0 && quoteMismatchCount == 0,
		"results":              results,
	}, false, "", "")
}

func (r *Registry) handleTrialDetail(rawArgs json.RawMessage) *CallResult {
	var args struct {
		TrialID         string `json:"trial_id"`
		Section         string `json:"section"`
		ConvID          string `json:"conv_id"`
		MsgRef          string `json:"msg_ref"`
		Offset          int    `json:"offset"`
		Limit           int    `json:"limit"`
		MaxChars        int    `json:"max_chars"`
		IncludeThinking bool   `json:"include_thinking"`
		IncludeSpans    bool   `json:"include_spans"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("get_trial_detail", err.Error())
	}
	rec, ok := r.mgr.GetTrial(strings.TrimSpace(args.TrialID))
	if !ok || rec == nil || rec.IR == nil {
		return ErrResult("get_trial_detail", fmt.Sprintf("trial %q not found", args.TrialID))
	}
	tid := rec.IR.Summary.ID
	sec := strings.ToLower(strings.TrimSpace(args.Section))
	if sec == "" {
		sec = "summary"
	}

	switch sec {
	case "summary":
		convs := make([]map[string]any, 0, len(rec.IR.Conversations))
		for _, c := range rec.IR.Conversations {
			convs = append(convs, map[string]any{
				"id":            c.ID,
				"title":         c.Title,
				"is_main":       c.IsMain,
				"message_count": c.MessageCount,
				"segments":      len(c.Segments),
			})
		}
		return OKResult("get_trial_detail", map[string]any{
			"ref":           TrialRefURI(tid),
			"summary":       rec.IR.Summary,
			"outcome":       rec.IR.Outcome,
			"conversations": convs,
			"tool_stats":    rec.IR.ToolStats,
			"net_summary":   rec.IR.NetSummary,
			"issue_count":   len(rec.IR.Diagnostics),
		}, false, "", "For faster triage, prefer get_trial_digest(trial_id=...) and list_conversations(trial_id=...).")

	case "conversations":
		return r.handleListConversations(rawArgs)

	case "issues":
		// Aggregate repetitive diagnostics by (severity, category, title) so warnings don't drown out root causes.
		type aggDiag struct {
			IssueID   string `json:"issue_id"`
			Severity  string `json:"severity"`
			Category  string `json:"category"`
			Title     string `json:"title"`
			Count     int    `json:"count"`
			SampleRef string `json:"sample_ref"`
			LastRef   string `json:"last_ref,omitempty"`
			Summary   string `json:"summary"`
		}
		aggMap := map[string]*aggDiag{}
		var aggOrder []string
		for _, d := range rec.IR.Diagnostics {
			key := d.Severity + "|" + d.Category + "|" + d.Title
			ref := ConvMsgRefURI(tid, d.ConvID, d.MsgRef)
			if existing, ok := aggMap[key]; ok {
				existing.Count++
				existing.LastRef = ref
			} else {
				aggMap[key] = &aggDiag{
					IssueID:   d.ID,
					Severity:  d.Severity,
					Category:  d.Category,
					Title:     d.Title,
					Count:     1,
					SampleRef: ref,
					Summary:   ClipHead(d.Summary, 160),
				}
				aggOrder = append(aggOrder, key)
			}
		}
		grouped := make([]*aggDiag, 0, len(aggOrder))
		for _, k := range aggOrder {
			grouped = append(grouped, aggMap[k])
		}
		sort.SliceStable(grouped, func(i, j int) bool {
			ri := severityRank(grouped[i].Severity)
			rj := severityRank(grouped[j].Severity)
			if ri != rj {
				return ri > rj
			}
			return grouped[i].Count > grouped[j].Count
		})
		return OKResult("get_trial_detail", map[string]any{
			"trial_id":      tid,
			"total_raw":     len(rec.IR.Diagnostics),
			"unique_groups": len(grouped),
			"issues":        grouped,
		}, false, "", "")

	case "timeline":
		tl, _ := r.mgr.GetTimeline(tid)
		if tl == nil {
			return OKResult("get_trial_detail", map[string]any{"trial_id": tid}, false, "", "")
		}
		if args.IncludeSpans {
			return OKResult("get_trial_detail", tl, false, "", "")
		}
		var kvDrops []map[string]any
		for _, pt := range tl.KVCache {
			if pt.IsThrashDrop && len(kvDrops) < 15 {
				kvDrops = append(kvDrops, map[string]any{
					"turn":          pt.Turn,
					"ref":           ConvMsgRefURI(tid, pt.ConvID, pt.MsgRef),
					"input_tokens":  pt.InputTokens,
					"cache_hit_pct": pt.CacheHitPct,
					"hit_drop_pct":  pt.HitDropPct,
				})
			}
		}
		omitted := fmt.Sprintf("%d raw swimlane spans omitted (pass include_spans=true for full arrays)", len(tl.Spans))
		return OKResult("get_trial_detail", map[string]any{
			"trial_id":      tl.TrialID,
			"total_wall_ms": tl.TotalWallMS,
			"stages":        tl.Stages,
			"slowest_llm":   compactSlowSteps(tid, tl.SlowestLLM, 10),
			"slowest_tools": compactSlowSteps(tid, tl.SlowestTools, 10),
			"kv_points":     len(tl.KVCache),
			"kv_drops":      kvDrops,
		}, len(tl.Spans) > 0, omitted, "Use get_global_timeline(trial_id=...) for cross-conversation chronological turns.")

	case "changes":
		ch, _ := r.mgr.GetChanges(tid)
		if ch == nil {
			return OKResult("get_trial_detail", map[string]any{"trial_id": tid}, false, "", "")
		}
		files := make([]map[string]any, 0, len(ch.Files))
		for _, f := range ch.Files {
			files = append(files, map[string]any{
				"path":            f.Path,
				"diff_ref":        DiffRefURI(tid, f.Path),
				"status":          f.Status,
				"verified_status": f.VerifiedStatus,
				"read_count":      f.ReadCount,
				"edit_count":      f.EditCount,
				"additions":       f.Additions,
				"deletions":       f.Deletions,
			})
		}
		return OKResult("get_trial_detail", map[string]any{
			"trial_id":             ch.TrialID,
			"total_steps":          ch.TotalSteps,
			"mutated_files":        ch.MutatedFiles,
			"read_only_files":      ch.ReadOnlyFiles,
			"total_additions":      ch.TotalAdditions,
			"total_deletions":      ch.TotalDeletions,
			"has_workspace_verify": ch.HasWorkspaceVerify,
			"files":                files,
		}, false, "patches omitted in list view", "Call get_file_diff(trial_id=..., path=...) to inspect the full patch for any file.")

	case "messages":
		opts := defaultRenderOpts()
		opts.IncludeThinking = args.IncludeThinking
		opts.MaxBlockChars = clampInt(args.MaxChars, 1200, 200, 8000)

		if args.MsgRef != "" {
			conv, msg := findMessageByConvAndRef(rec.IR, args.ConvID, args.MsgRef)
			if msg == nil {
				return ErrResult("get_trial_detail", fmt.Sprintf("msg_ref %q not found in trial %q", args.MsgRef, tid))
			}
			opts.MaxBlockChars = max(opts.MaxBlockChars, 4000)
			cm, tr := BuildCompactMessage(tid, conv.ID, *msg, opts)
			return OKResult("get_trial_detail", map[string]any{
				"trial_id": tid,
				"conv_id":  conv.ID,
				"message":  cm,
			}, tr, "", "Use get_message_window() to see surrounding turns or get_block_content() for full block text.")
		}

		targetConv := selectConversation(rec.IR, args.ConvID)
		if targetConv == nil {
			return OKResult("get_trial_detail", map[string]any{"trial_id": tid, "messages": []any{}}, false, "", "")
		}
		flat := flattenConvMessages(targetConv)
		limit := clampInt(args.Limit, 15, 1, 50)
		offset := max(args.Offset, 0)
		if offset > len(flat) {
			offset = len(flat)
		}
		end := min(offset+limit, len(flat))
		out := make([]CompactMessage, 0, end-offset)
		anyTrunc := end < len(flat)
		for _, m := range flat[offset:end] {
			cm, tr := BuildCompactMessage(tid, targetConv.ID, m, opts)
			if tr {
				anyTrunc = true
			}
			out = append(out, cm)
		}
		omitted := ""
		if end < len(flat) {
			omitted = fmt.Sprintf("%d more messages in %s", len(flat)-end, targetConv.ID)
		}
		return OKResult("get_trial_detail", map[string]any{
			"trial_id":       tid,
			"conv_id":        targetConv.ID,
			"total_messages": len(flat),
			"offset":         offset,
			"limit":          limit,
			"messages":       out,
		}, anyTrunc, omitted, "Prefer get_message_window(trial_id=..., msg_ref=...) for anchor-based reading.")

	default:
		return ErrResult("get_trial_detail", fmt.Sprintf("unknown section %q (use summary, conversations, messages, changes, timeline, issues)", args.Section))
	}
}

func severityRank(sev string) int {
	switch strings.ToLower(sev) {
	case "error":
		return 3
	case "warning":
		return 2
	default:
		return 1
	}
}

func selectConversation(trialIR *ir.TrialIR, convID string) *ir.Conversation {
	if trialIR == nil || len(trialIR.Conversations) == 0 {
		return nil
	}
	if convID != "" {
		for i := range trialIR.Conversations {
			if trialIR.Conversations[i].ID == convID {
				return &trialIR.Conversations[i]
			}
		}
		return nil
	}
	for i := range trialIR.Conversations {
		if trialIR.Conversations[i].IsMain {
			return &trialIR.Conversations[i]
		}
	}
	return &trialIR.Conversations[0]
}

func orderedConversationsMainFirst(trialIR *ir.TrialIR, convID string) []*ir.Conversation {
	if trialIR == nil {
		return nil
	}
	if convID != "" {
		for i := range trialIR.Conversations {
			if trialIR.Conversations[i].ID == convID {
				return []*ir.Conversation{&trialIR.Conversations[i]}
			}
		}
		return nil
	}
	var mainConvs, subConvs []*ir.Conversation
	for i := range trialIR.Conversations {
		if trialIR.Conversations[i].IsMain {
			mainConvs = append(mainConvs, &trialIR.Conversations[i])
		} else {
			subConvs = append(subConvs, &trialIR.Conversations[i])
		}
	}
	return append(mainConvs, subConvs...)
}

func convIDOf(c *ir.Conversation) string {
	if c == nil {
		return ""
	}
	return c.ID
}

func flattenConvMessages(c *ir.Conversation) []ir.Message {
	if c == nil {
		return nil
	}
	var flat []ir.Message
	for _, seg := range c.Segments {
		flat = append(flat, seg.Messages...)
	}
	return flat
}

func extractTaskPrompt(trialID string, conv *ir.Conversation) (string, string) {
	if conv == nil {
		return "", ""
	}
	flat := flattenConvMessages(conv)
	var fallbackText, fallbackRef string
	for _, m := range flat {
		if m.Role != "user" || m.IsInjected {
			continue
		}
		txt := extractPlainRoleText(m)
		if txt == "" {
			continue
		}
		if fallbackText == "" {
			fallbackText = ClipHead(txt, 450)
			fallbackRef = ConvMsgRefURI(trialID, conv.ID, m.Ref)
		}
		if !isBoilerplatePrompt(txt) {
			return ClipHead(txt, 450), ConvMsgRefURI(trialID, conv.ID, m.Ref)
		}
	}
	return fallbackText, fallbackRef
}

func extractFinalResponse(trialID string, conv *ir.Conversation) (string, string) {
	if conv == nil {
		return "", ""
	}
	flat := flattenConvMessages(conv)
	for i := len(flat) - 1; i >= 0; i-- {
		m := flat[i]
		if m.Role == "assistant" {
			if txt := extractPlainRoleText(m); txt != "" {
				return ClipHead(txt, 450), ConvMsgRefURI(trialID, conv.ID, m.Ref)
			}
		}
	}
	return "", ""
}

func extractPlainRoleText(m ir.Message) string {
	var parts []string
	for _, b := range m.Blocks {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			parts = append(parts, strings.TrimSpace(b.Text))
		}
	}
	return strings.Join(parts, "\n")
}

func compactSlowSteps(trialID string, steps []ir.SlowStep, limit int) []map[string]any {
	out := make([]map[string]any, 0, min(len(steps), limit))
	for _, s := range steps {
		if len(out) >= limit {
			break
		}
		if s.DurationMS <= 0 {
			continue
		}
		item := map[string]any{
			"label":       s.Label,
			"duration_ms": s.DurationMS,
		}
		if s.IsEstimated {
			item["is_estimated"] = true
		}
		if s.MsgRef != "" {
			item["ref"] = MsgRefURI(trialID, s.MsgRef)
		}
		if s.Tokens > 0 {
			item["tokens"] = s.Tokens
		}
		out = append(out, item)
	}
	return out
}

type alignedTurnSummary struct {
	Ref             string   `json:"ref"`
	Turn            int      `json:"turn,omitempty"`
	SemanticActions []string `json:"actions,omitempty"`
	Summary         string   `json:"summary"`
}

func extractTurnSummaries(trialID string, rec *ir.TrialRecord) []alignedTurnSummary {
	conv := selectConversation(rec.IR, "")
	if conv == nil {
		return nil
	}
	var out []alignedTurnSummary
	for _, seg := range conv.Segments {
		for _, m := range seg.Messages {
			if m.Role != "assistant" {
				continue
			}
			var actions []string
			for _, b := range m.Blocks {
				if b.Type == "tool_use" && b.ToolName != "" {
					actions = append(actions, analytics.NormalizeSemanticAction(b))
				}
			}
			out = append(out, alignedTurnSummary{
				Ref:             ConvMsgRefURI(trialID, conv.ID, m.Ref),
				Turn:            m.Turn,
				SemanticActions: actions,
				Summary:         summarizeMessageOneLine(m, 100),
			})
		}
	}
	return out
}

func computeShellDeltas(sa, sb *analytics.ShellFunnelSummary, maxRows int) []map[string]any {
	countA := map[string]int{}
	countB := map[string]int{}
	cmds := map[string]bool{}
	if sa != nil {
		for _, r := range sa.Commands {
			if r.IsGlue {
				continue
			}
			countA[r.Command] = r.Occurrences
			cmds[r.Command] = true
		}
	}
	if sb != nil {
		for _, r := range sb.Commands {
			if r.IsGlue {
				continue
			}
			countB[r.Command] = r.Occurrences
			cmds[r.Command] = true
		}
	}
	type row struct {
		cmd   string
		a, b  int
		delta int
	}
	var rows []row
	for c := range cmds {
		d := countB[c] - countA[c]
		if d != 0 || countA[c]+countB[c] >= 2 {
			rows = append(rows, row{cmd: c, a: countA[c], b: countB[c], delta: d})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		di, dj := absInt(rows[i].delta), absInt(rows[j].delta)
		if di != dj {
			return di > dj
		}
		return rows[i].cmd < rows[j].cmd
	})
	if len(rows) > maxRows {
		rows = rows[:maxRows]
	}
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, map[string]any{
			"command": r.cmd,
			"count_a": r.a,
			"count_b": r.b,
			"delta":   r.delta,
		})
	}
	return out
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

package adapter

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/prismtraj/prismtraj/internal/ir"
)

// parseClaudeCodeFile parses a native Claude Code session JSONL file (and discovers sibling subagents/*.jsonl).
func parseClaudeCodeFile(path, datasetID, jobID string) (*ir.TrialRecord, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	entries, err := readJSONLines(f)
	if err != nil {
		return nil, err
	}

	baseName := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	sessionID := baseName
	for _, e := range entries {
		if sid := asString(e.Obj["sessionId"]); sid != "" {
			sessionID = sid
			break
		}
	}

	mainConv, mainSpans, stats := parseClaudeCodeEntries(entries, "main", "Main Conversation", true, "", path)
	convs := []ir.Conversation{mainConv}
	rawSpans := mainSpans

	// Discover sibling subagent JSONL files: <dir>/<sessionId>/subagents/*.jsonl
	subDir := filepath.Join(filepath.Dir(path), sessionID, "subagents")
	if subFiles, err := filepath.Glob(filepath.Join(subDir, "*.jsonl")); err == nil && len(subFiles) > 0 {
		sort.Strings(subFiles)
		for idx, sf := range subFiles {
			sfHandle, err := os.Open(sf)
			if err != nil {
				continue
			}
			subEntries, err := readJSONLines(sfHandle)
			sfHandle.Close()
			if err != nil || len(subEntries) == 0 {
				continue
			}
			subName := strings.TrimSuffix(filepath.Base(sf), ".jsonl")
			subConv, subSpans, subStats := parseClaudeCodeEntries(subEntries, fmt.Sprintf("subagent-%d", idx+1), subName, false, "main", sf)
			convs = append(convs, subConv)
			rawSpans = append(rawSpans, subSpans...)
			stats.merge(subStats)
		}
	}

	rawRecords := make([]json.RawMessage, 0, len(entries))
	for _, e := range entries {
		rawRecords = append(rawRecords, json.RawMessage(e.Raw))
	}

	totalMessages := 0
	for i := range convs {
		cnt := 0
		for _, seg := range convs[i].Segments {
			cnt += len(seg.Messages)
		}
		convs[i].MessageCount = cnt
		totalMessages += cnt
	}

	wallMS := int64(0)
	if stats.firstTS != nil && stats.lastTS != nil {
		wallMS = stats.lastTS.Sub(*stats.firstTS).Milliseconds()
	}
	cacheHitRate := 0.0
	if stats.inputTokens > 0 {
		cacheHitRate = math.Round((float64(stats.cachedTokens)/float64(stats.inputTokens))*10000) / 10000
	}

	axes := map[string]string{
		"harness": "claude-code",
	}
	if stats.model != "" {
		axes["model"] = stats.model
	}

	trialIR := &ir.TrialIR{
		Summary: ir.TrialSummary{
			ID:            sanitizeID(sessionID),
			DatasetID:     datasetID,
			JobID:         jobID,
			TaskID:        baseName,
			Name:          baseName,
			GroupKey:      "claude-code",
			SourcePath:    path,
			Format:        ir.FormatClaudeCode,
			Axes:          axes,
			DisplayStatus: ir.StatusUnknown,
			Metrics: ir.TrialMetrics{
				Turns:            stats.turns,
				MessageCount:     totalMessages,
				InputTokens:      stats.inputTokens,
				OutputTokens:     stats.outputTokens,
				CachedTokens:     stats.cachedTokens,
				CacheWriteTokens: stats.cacheWriteTokens,
				CacheHitRate:     cacheHitRate,
				CostNative:       math.Round(stats.costUSD*1000000) / 1000000,
				Currency:         "USD",
				WallMS:           wallMS,
				ToolCalls:        stats.toolCalls,
				ToolErrors:       stats.toolErrors,
			},
			StartedAt:  stats.firstTS,
			FinishedAt: stats.lastTS,
		},
		Outcome: ir.Outcome{
			DisplayStatus: ir.StatusUnknown,
		},
		Conversations: convs,
		Tools:         []ir.ToolDecl{},
		Diagnostics:   []ir.Diagnostic{},
	}
	buildToolStats(trialIR)

	return &ir.TrialRecord{
		IR:         trialIR,
		RawSpans:   rawSpans,
		RawRecords: rawRecords,
		RawFile:    path,
	}, nil
}

type claudeStats struct {
	turns            int
	inputTokens      int
	outputTokens     int
	cachedTokens     int
	cacheWriteTokens int
	costUSD          float64
	toolCalls        int
	toolErrors       int
	model            string
	firstTS          *time.Time
	lastTS           *time.Time
}

func (s *claudeStats) merge(o claudeStats) {
	s.turns += o.turns
	s.inputTokens += o.inputTokens
	s.outputTokens += o.outputTokens
	s.cachedTokens += o.cachedTokens
	s.cacheWriteTokens += o.cacheWriteTokens
	s.costUSD += o.costUSD
	s.toolCalls += o.toolCalls
	s.toolErrors += o.toolErrors
	if s.model == "" {
		s.model = o.model
	}
	if o.firstTS != nil && (s.firstTS == nil || o.firstTS.Before(*s.firstTS)) {
		s.firstTS = o.firstTS
	}
	if o.lastTS != nil && (s.lastTS == nil || o.lastTS.After(*s.lastTS)) {
		s.lastTS = o.lastTS
	}
}

func parseClaudeCodeEntries(entries []jsonlEntry, convID, title string, isMain bool, parentID, filePath string) (ir.Conversation, []ir.RawTelemetryEvent, claudeStats) {
	conv := ir.Conversation{
		ID:           convID,
		Title:        title,
		IsMain:       isMain,
		ParentConvID: parentID,
		AgentRole:    "primary",
		Segments: []ir.Segment{{
			Index:        0,
			BoundaryKind: ir.BoundaryInitial,
		}},
	}
	if !isMain {
		conv.AgentRole = "subagent"
	}

	var spans []ir.RawTelemetryEvent
	var st claudeStats
	var prevTS *time.Time
	callIDToName := map[string]string{}
	callIDToMsgIdx := map[string]int{}
	lastAssistantMsgID := ""

	for idx, e := range entries {
		recType := asString(e.Obj["type"])
		ts := parseTime(asString(e.Obj["timestamp"]))
		if ts != nil {
			if st.firstTS == nil || ts.Before(*st.firstTS) {
				cp := *ts
				st.firstTS = &cp
			}
			if st.lastTS == nil || ts.After(*st.lastTS) {
				cp := *ts
				st.lastTS = &cp
			}
		}

		// Compaction summary boundary
		if recType == "summary" {
			summaryTxt := asString(e.Obj["summary"])
			if len(conv.Segments[len(conv.Segments)-1].Messages) > 0 {
				conv.Segments = append(conv.Segments, ir.Segment{
					Index:             len(conv.Segments),
					BoundaryKind:      ir.BoundaryCompaction,
					BoundaryReason:    "Claude Code context summary / compaction",
					CompactionSummary: summaryTxt,
				})
				lastAssistantMsgID = ""
			}
			continue
		}

		if recType != "user" && recType != "assistant" && recType != "system" {
			continue
		}

		msgObj := asMap(e.Obj["message"])
		if msgObj == nil {
			continue
		}
		protoRole := firstNonEmpty(asString(msgObj["role"]), recType)
		blocks, hasToolResult, allToolResults := parseAnthropicContentBlocks(msgObj["content"])
		if len(blocks) == 0 {
			continue
		}

		role := protoRole
		if protoRole == "user" && hasToolResult && allToolResults {
			role = "tool"
		}

		// Backfill tool_result.ToolName from prior tool_use IDs.
		for bi := range blocks {
			if blocks[bi].Type == "tool_use" && blocks[bi].ToolCallID != "" && blocks[bi].ToolName != "" {
				callIDToName[blocks[bi].ToolCallID] = blocks[bi].ToolName
			} else if blocks[bi].Type == "tool_result" && blocks[bi].ToolName == "" && blocks[bi].ToolCallID != "" {
				if tn, ok := callIDToName[blocks[bi].ToolCallID]; ok {
					blocks[bi].ToolName = tn
				}
			}
		}

		seg := &conv.Segments[len(conv.Segments)-1]
		msgID := asString(msgObj["id"])

		// Claude Code emits multiple JSONL lines per assistant turn sharing the same message.id
		// (e.g., thinking, text, tool_use). Merge them into a single assistant Message so turns
		// and token counts are not multiplied!
		if role == "assistant" && msgID != "" && msgID == lastAssistantMsgID && len(seg.Messages) > 0 && seg.Messages[len(seg.Messages)-1].Role == "assistant" {
			prev := &seg.Messages[len(seg.Messages)-1]
			prev.Blocks = append(prev.Blocks, blocks...)
			if ts != nil && prevTS != nil {
				dur := ts.Sub(*prevTS).Milliseconds()
				if dur > 0 && dur < 300_000 {
					prev.DurationMS += dur
				}
			}
			if sr := asString(msgObj["stop_reason"]); sr != "" {
				prev.StopReason = sr
			}
			prev.Summary = summarizeMessage(prev)
			for _, b := range blocks {
				if b.Type == "tool_use" {
					st.toolCalls++
					if b.ToolCallID != "" {
						callIDToMsgIdx[b.ToolCallID] = prev.MsgIdx
					}
				}
			}
			if len(spans) > 0 && spans[len(spans)-1].MsgRef == prev.Ref {
				spans[len(spans)-1].DurationMS = prev.DurationMS
				spans[len(spans)-1].StopReason = prev.StopReason
			}
			if ts != nil {
				cp := *ts
				prevTS = &cp
			}
			continue
		}

		if role == "assistant" {
			lastAssistantMsgID = msgID
		} else {
			lastAssistantMsgID = ""
		}

		msg := ir.Message{
			ConvID:       convID,
			SegIdx:       seg.Index,
			MsgIdx:       len(seg.Messages),
			Seq:          int64(idx + 1),
			Role:         role,
			ProtocolRole: protoRole,
			IsInjected:   asBool(e.Obj["isCompactSummary"]) || asBool(e.Obj["isMeta"]),
			TS:           ts,
			Model:        asString(msgObj["model"]),
			StopReason:   asString(msgObj["stop_reason"]),
			Blocks:       blocks,
			RawRef:       &ir.RawRef{File: filePath, Line: e.Line, Offset: e.Offset, Length: e.Length, Seq: int64(idx + 1)},
		}
		msg.Ref = fmt.Sprintf("m/%d/%d", seg.Index, msg.MsgIdx)
		msg.Summary = summarizeMessage(&msg)

		if msg.Model != "" {
			st.model = msg.Model
		}
		if ts != nil && prevTS != nil {
			dur := ts.Sub(*prevTS).Milliseconds()
			if dur > 0 && dur < 300_000 {
				msg.DurationMS = dur
			}
		}

		for _, b := range blocks {
			if b.Type == "tool_use" {
				st.toolCalls++
				if b.ToolCallID != "" {
					callIDToMsgIdx[b.ToolCallID] = msg.MsgIdx
				}
			} else if b.Type == "tool_result" && b.IsError {
				st.toolErrors++
			}
		}

		if role == "assistant" {
			st.turns++
			msg.Turn = st.turns
			usageObj := asMap(msgObj["usage"])
			if usageObj != nil {
				inTok := asInt(usageObj["input_tokens"])
				cachedTok := asInt(usageObj["cache_read_input_tokens"])
				cacheWriteTok := asInt(usageObj["cache_creation_input_tokens"])
				outTok := asInt(usageObj["output_tokens"])
				totalIn := inTok + cachedTok + cacheWriteTok
				cost := asFloat(e.Obj["costUSD"])
				st.inputTokens += totalIn
				st.outputTokens += outTok
				st.cachedTokens += cachedTok
				st.cacheWriteTokens += cacheWriteTok
				st.costUSD += cost
				msg.Usage = &ir.MessageUsage{
					InputTokens:      totalIn,
					OutputTokens:     outTok,
					CachedTokens:     cachedTok,
					CacheWriteTokens: cacheWriteTok,
					CostNative:       cost,
					Currency:         "USD",
				}
			}

			rawTS := time.Time{}
			if ts != nil {
				rawTS = *ts
			}
			var inT, outT, cachedT, cwT int
			var cost float64
			if msg.Usage != nil {
				inT = msg.Usage.InputTokens
				outT = msg.Usage.OutputTokens
				cachedT = msg.Usage.CachedTokens
				cwT = msg.Usage.CacheWriteTokens
				cost = msg.Usage.CostNative
			}
			spans = append(spans, ir.RawTelemetryEvent{
				Stream:           "llm",
				Seq:              msg.Seq,
				TS:               rawTS,
				Turn:             st.turns,
				MsgRef:           msg.Ref,
				ConvID:           convID,
				Label:            fmt.Sprintf("Turn %d (%s)", st.turns, firstNonEmpty(msg.Model, "claude")),
				Model:            msg.Model,
				DurationMS:       msg.DurationMS,
				InputTokens:      inT,
				OutputTokens:     outT,
				CachedTokens:     cachedT,
				CacheWriteTokens: cwT,
				CostNative:       cost,
				Currency:         "USD",
				StopReason:       msg.StopReason,
			})
		} else if role == "tool" && msg.DurationMS > 0 {
			// Estimate tool execution duration from Claude Code message timestamp delta (marked estimated).
			msg.DurationEstimated = true
			var toolNames []string
			seenTN := map[string]bool{}
			anyErr := false
			linkedAstIdx := -1
			for _, b := range blocks {
				if b.Type != "tool_result" {
					continue
				}
				if b.IsError {
					anyErr = true
				}
				tn := firstNonEmpty(b.ToolName, "tool")
				if !seenTN[tn] {
					seenTN[tn] = true
					toolNames = append(toolNames, tn)
				}
				if linkedAstIdx < 0 && b.ToolCallID != "" {
					if ai, ok := callIDToMsgIdx[b.ToolCallID]; ok {
						linkedAstIdx = ai
					}
				}
			}
			spanTS := time.Time{}
			if ts != nil {
				spanTS = ts.Add(-time.Duration(msg.DurationMS) * time.Millisecond)
			}
			label := strings.Join(toolNames, " + ")
			if label == "" {
				label = "tool"
			}
			targetRef := msg.Ref
			if linkedAstIdx >= 0 && linkedAstIdx < len(seg.Messages) {
				targetRef = seg.Messages[linkedAstIdx].Ref
				if len(toolNames) == 1 {
					tsCopy := spanTS
					seg.Messages[linkedAstIdx].LinkedSpans = append(seg.Messages[linkedAstIdx].LinkedSpans, ir.LinkedSpan{
						Stream:      "tool",
						Seq:         msg.Seq,
						TS:          &tsCopy,
						DurationMS:  msg.DurationMS,
						IsEstimated: true,
						Cmd:         toolNames[0],
					})
				}
			}
			spans = append(spans, ir.RawTelemetryEvent{
				Stream:      "tool",
				Seq:         msg.Seq,
				TS:          spanTS,
				Turn:        st.turns,
				MsgRef:      targetRef,
				ConvID:      convID,
				Label:       label,
				DurationMS:  msg.DurationMS,
				IsError:     anyErr,
				IsEstimated: true,
				Cmd:         firstNonEmpty(label, "tool"),
			})
		}

		seg.Messages = append(seg.Messages, msg)
		if ts != nil {
			cp := *ts
			prevTS = &cp
		}
	}

	return conv, spans, st
}

func parseAnthropicContentBlocks(raw any) ([]ir.ContentBlock, bool, bool) {
	if s, ok := raw.(string); ok {
		if strings.TrimSpace(s) == "" {
			return nil, false, false
		}
		return []ir.ContentBlock{{Type: "text", Text: s}}, false, false
	}
	arr := asSlice(raw)
	if len(arr) == 0 {
		return nil, false, false
	}
	var blocks []ir.ContentBlock
	hasToolResult := false
	allToolResults := true
	for _, item := range arr {
		m := asMap(item)
		if m == nil {
			continue
		}
		t := asString(m["type"])
		switch t {
		case "text":
			blocks = append(blocks, ir.ContentBlock{Type: "text", Text: asString(m["text"])})
			allToolResults = false
		case "thinking":
			blocks = append(blocks, ir.ContentBlock{
				Type:      "thinking",
				Text:      firstNonEmpty(asString(m["thinking"]), asString(m["text"])),
				Signature: asString(m["signature"]),
			})
			allToolResults = false
		case "tool_use":
			toolName := asString(m["name"])
			toolInput, toolInputRaw := normalizeToolInputWithRaw(toolName, m["input"])
			blocks = append(blocks, ir.ContentBlock{
				Type:         "tool_use",
				ToolCallID:   asString(m["id"]),
				ToolName:     toolName,
				ToolInput:    toolInput,
				ToolInputRaw: toolInputRaw,
			})
			allToolResults = false
		case "tool_result":
			hasToolResult = true
			content := extractAnyText(m["content"])
			blocks = append(blocks, ir.ContentBlock{
				Type:       "tool_result",
				ToolCallID: asString(m["tool_use_id"]),
				ToolName:   asString(m["name"]),
				Content:    content,
				IsError:    asBool(m["is_error"]),
			})
		case "image":
			src := asMap(m["source"])
			mediaType := ""
			url := ""
			var dataBytes int64
			if src != nil {
				mediaType = asString(src["media_type"])
				url = asString(src["url"])
				if dataStr := asString(src["data"]); dataStr != "" {
					dataBytes = int64(len(dataStr) * 3 / 4)
				}
			}
			blocks = append(blocks, ir.ContentBlock{
				Type:      "image_ref",
				MediaType: mediaType,
				URL:       url,
				DataBytes: dataBytes,
			})
			allToolResults = false
		}
	}
	return blocks, hasToolResult, allToolResults
}

func extractAnyText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var parts []string
		for _, item := range x {
			if m := asMap(item); m != nil {
				if t := asString(m["text"]); t != "" {
					parts = append(parts, t)
				}
			} else if s, ok := item.(string); ok {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	case map[string]any:
		b, _ := json.MarshalIndent(x, "", "  ")
		return string(b)
	default:
		return asString(v)
	}
}

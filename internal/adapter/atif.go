package adapter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/prismtraj/prismtraj/internal/ir"
)

// parseATIFFile parses a Harbor / PrismBench standard ATIF trajectory.json file.
func parseATIFFile(path, datasetID, jobID string) (*ir.TrialRecord, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse ATIF %q: %w", path, err)
	}

	baseDir := filepath.Dir(path)
	baseName := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	sessionID := firstNonEmpty(asString(doc["session_id"]), baseName)
	model := asString(doc["model"])
	if agent := asMap(doc["agent"]); agent != nil && model == "" {
		model = firstNonEmpty(asString(agent["model_name"]), asString(agent["model"]))
	}

	axes := map[string]string{}
	if axMap := asMap(doc["axes"]); axMap != nil {
		for k, v := range axMap {
			axes[k] = asString(v)
		}
	}
	if model != "" && axes["model"] == "" {
		axes["model"] = model
	}

	seg := ir.Segment{
		Index:        0,
		BoundaryKind: ir.BoundaryInitial,
	}

	var rawSpans []ir.RawTelemetryEvent
	var firstTS, lastTS *time.Time
	var turns, totalIn, totalOut, totalCached, toolCalls, toolErrors, netRequests int
	var totalCost float64
	callIDToName := map[string]string{}

	steps := asSlice(doc["steps"])
	for idx, rawStep := range steps {
		sm := asMap(rawStep)
		if sm == nil {
			continue
		}
		stepID := asInt(sm["step_id"])
		if stepID == 0 {
			stepID = idx + 1
		}
		ts := parseTime(asString(sm["timestamp"]))
		if ts != nil {
			if firstTS == nil || ts.Before(*firstTS) {
				cp := *ts
				firstTS = &cp
			}
			if lastTS == nil || ts.After(*lastTS) {
				cp := *ts
				lastTS = &cp
			}
		}

		source := strings.ToLower(asString(sm["source"]))
		stream := strings.ToLower(asString(sm["stream"]))
		role := "assistant"
		switch source {
		case "user":
			role = "user"
		case "system":
			role = "system"
		case "tool", "environment":
			role = "tool"
		}

		var blocks []ir.ContentBlock
		if reasoning := asString(sm["reasoning_content"]); reasoning != "" {
			blocks = append(blocks, ir.ContentBlock{Type: "thinking", Text: reasoning})
		}
		if sm["message"] != nil {
			msgBlocks := parseATIFContentParts(sm["message"], baseDir)
			blocks = append(blocks, msgBlocks...)
		}
		for _, tcRaw := range asSlice(sm["tool_calls"]) {
			tc := asMap(tcRaw)
			if tc == nil {
				continue
			}
			toolCalls++
			name := firstNonEmpty(asString(tc["function_name"]), asString(tc["name"]))
			callID := firstNonEmpty(asString(tc["tool_call_id"]), asString(tc["id"]))
			if callID != "" && name != "" {
				callIDToName[callID] = name
			}
			var toolInput any
			var toolInputRaw string
			if rawArgs := asString(tc["arguments"]); rawArgs != "" {
				toolInput, toolInputRaw = parseToolInputWithRaw(name, rawArgs)
			} else if tc["arguments"] != nil {
				toolInput, toolInputRaw = normalizeToolInputWithRaw(name, tc["arguments"])
			}
			blocks = append(blocks, ir.ContentBlock{
				Type:         "tool_use",
				ToolCallID:   callID,
				ToolName:     name,
				ToolInput:    toolInput,
				ToolInputRaw: toolInputRaw,
			})
		}
		if obs := asMap(sm["observation"]); obs != nil {
			if results := asSlice(obs["results"]); len(results) > 0 {
				for _, rr := range results {
					rm := asMap(rr)
					if rm == nil {
						continue
					}
					isErr := asBool(rm["is_error"])
					if isErr {
						toolErrors++
					}
					srcCallID := asString(rm["source_call_id"])
					resText, resImages := splitATIFObservationContent(rm["content"], baseDir)
					blocks = append(blocks, ir.ContentBlock{
						Type:       "tool_result",
						ToolCallID: srcCallID,
						ToolName:   callIDToName[srcCallID],
						Content:    resText,
						IsError:    isErr,
					})
					blocks = append(blocks, resImages...)
				}
			} else {
				content := extractAnyText(obs)
				if content != "" {
					blocks = append(blocks, ir.ContentBlock{
						Type:    "tool_result",
						Content: content,
					})
				}
			}
		}

		metrics := asMap(sm["metrics"])
		var usage *ir.MessageUsage
		var durMS, ttftMS int64
		if metrics != nil {
			inT := asInt(firstNonNil(metrics["prompt_tokens"], metrics["input_tokens"]))
			outT := asInt(firstNonNil(metrics["completion_tokens"], metrics["output_tokens"]))
			cachedT := asInt(firstNonNil(metrics["cached_tokens"], metrics["cache_read_tokens"]))
			cost := asFloat(firstNonNil(metrics["cost_usd"], metrics["cost_native"]))
			durMS = int64(asInt(metrics["duration_ms"]))
			ttftMS = int64(asInt(metrics["ttft_ms"]))
			totalIn += inT
			totalOut += outT
			totalCached += cachedT
			totalCost += cost
			if inT > 0 || outT > 0 || cost > 0 {
				usage = &ir.MessageUsage{
					InputTokens:  inT,
					OutputTokens: outT,
					CachedTokens: cachedT,
					CostNative:   cost,
					Currency:     "USD",
				}
			}
		}

		if role == "assistant" {
			turns++
		}
		if stream == "net" {
			netRequests++
		}

		msg := ir.Message{
			ConvID:     "main",
			SegIdx:     0,
			MsgIdx:     len(seg.Messages),
			Seq:        int64(stepID),
			Turn:       turns,
			Role:       role,
			TS:         ts,
			DurationMS: durMS,
			TTFTMS:     ttftMS,
			Model:      model,
			Usage:      usage,
			Blocks:     blocks,
			RawRef:     &ir.RawRef{File: path, Line: stepID, Seq: int64(stepID)},
		}
		msg.Ref = fmt.Sprintf("m/0/%d", msg.MsgIdx)
		msg.Summary = summarizeMessage(&msg)
		seg.Messages = append(seg.Messages, msg)

		rawTS := time.Time{}
		if ts != nil {
			rawTS = *ts
		}
		spanStream := stream
		if spanStream == "" {
			if role == "assistant" {
				spanStream = "llm"
			} else {
				spanStream = "tool"
			}
		}
		ev := ir.RawTelemetryEvent{
			Stream:     spanStream,
			Seq:        int64(stepID),
			TS:         rawTS,
			Turn:       turns,
			MsgRef:     msg.Ref,
			ConvID:     "main",
			Label:      fmt.Sprintf("Step %d (%s)", stepID, firstNonEmpty(source, role)),
			Model:      model,
			DurationMS: durMS,
			TTFTMS:     ttftMS,
		}
		if usage != nil {
			ev.InputTokens = usage.InputTokens
			ev.OutputTokens = usage.OutputTokens
			ev.CachedTokens = usage.CachedTokens
			ev.CostNative = usage.CostNative
			ev.Currency = usage.Currency
		}
		rawSpans = append(rawSpans, ev)
	}

	// Read final_metrics if present
	var reward *ir.Reward
	displayStatus := ir.StatusUnknown
	if fm := asMap(doc["final_metrics"]); fm != nil {
		if totalIn == 0 {
			totalIn = asInt(firstNonNil(fm["total_prompt_tokens"], fm["input_tokens"]))
		}
		if totalOut == 0 {
			totalOut = asInt(firstNonNil(fm["total_completion_tokens"], fm["output_tokens"]))
		}
		if totalCached == 0 {
			totalCached = asInt(firstNonNil(fm["total_cached_tokens"], fm["cached_tokens"]))
		}
		if totalCost == 0 {
			totalCost = asFloat(firstNonNil(fm["total_cost_usd"], fm["cost_usd"]))
		}
		if passedVal, ok := fm["passed"].(bool); ok {
			score := asFloat(fm["score"])
			if score == 0 && passedVal {
				score = 1
			}
			reward = &ir.Reward{Passed: passedVal, Score: score}
			if passedVal {
				displayStatus = ir.StatusPassed
			} else {
				displayStatus = ir.StatusFailed
			}
		}
	}

	wallMS := int64(0)
	if firstTS != nil && lastTS != nil {
		wallMS = lastTS.Sub(*firstTS).Milliseconds()
	}
	cacheHitRate := 0.0
	if totalIn > 0 {
		cacheHitRate = math.Round((float64(totalCached)/float64(totalIn))*10000) / 10000
	}

	var scorePtr *float64
	var passedPtr *bool
	if reward != nil {
		s := reward.Score
		p := reward.Passed
		scorePtr = &s
		passedPtr = &p
	}

	conv := ir.Conversation{
		ID:           "main",
		Title:        "Main Conversation",
		IsMain:       true,
		AgentRole:    "primary",
		MessageCount: len(seg.Messages),
		Segments:     []ir.Segment{seg},
	}

	trialIR := &ir.TrialIR{
		Summary: ir.TrialSummary{
			ID:            sanitizeID(sessionID),
			DatasetID:     datasetID,
			JobID:         jobID,
			TaskID:        firstNonEmpty(axes["benchmark"], baseName),
			Name:          baseName,
			GroupKey:      "atif-v1",
			SourcePath:    path,
			Format:        ir.FormatATIFV1,
			Axes:          axes,
			DisplayStatus: displayStatus,
			Score:         scorePtr,
			Passed:        passedPtr,
			Metrics: ir.TrialMetrics{
				Turns:        turns,
				MessageCount: len(seg.Messages),
				InputTokens:  totalIn,
				OutputTokens: totalOut,
				CachedTokens: totalCached,
				CacheHitRate: cacheHitRate,
				CostNative:   math.Round(totalCost*1000000) / 1000000,
				Currency:     "USD",
				WallMS:       wallMS,
				ToolCalls:    toolCalls,
				ToolErrors:   toolErrors,
				NetRequests:  netRequests,
			},
			StartedAt:  firstTS,
			FinishedAt: lastTS,
		},
		Outcome: ir.Outcome{
			DisplayStatus: displayStatus,
			Reward:        reward,
		},
		Conversations: []ir.Conversation{conv},
		Tools:         []ir.ToolDecl{},
		Diagnostics:   []ir.Diagnostic{},
	}
	buildToolStats(trialIR)

	return &ir.TrialRecord{
		IR:         trialIR,
		RawSpans:   rawSpans,
		RawRecords: []json.RawMessage{json.RawMessage(bytes.TrimSpace(data))},
		RawFile:    path,
	}, nil
}

func firstNonNil(vals ...any) any {
	for _, v := range vals {
		if v != nil {
			return v
		}
	}
	return nil
}

// parseATIFContentParts handles both ATIF v1.0-v1.5 string messages and ATIF v1.6+ ContentPart[] arrays.
func parseATIFContentParts(raw any, baseDir string) []ir.ContentBlock {
	if s, ok := raw.(string); ok {
		if s == "" {
			return nil
		}
		return []ir.ContentBlock{{Type: "text", Text: s}}
	}
	arr := asSlice(raw)
	if len(arr) == 0 {
		return nil
	}
	var blocks []ir.ContentBlock
	for _, item := range arr {
		if s, ok := item.(string); ok {
			if s != "" {
				blocks = append(blocks, ir.ContentBlock{Type: "text", Text: s})
			}
			continue
		}
		m := asMap(item)
		if m == nil {
			continue
		}
		switch strings.ToLower(asString(m["type"])) {
		case "text":
			if t := asString(m["text"]); t != "" {
				blocks = append(blocks, ir.ContentBlock{Type: "text", Text: t})
			}
		case "image", "image_url", "input_image":
			if img, ok := parseATIFImagePart(m, baseDir); ok {
				blocks = append(blocks, img)
			}
		default:
			if t := asString(m["text"]); t != "" {
				blocks = append(blocks, ir.ContentBlock{Type: "text", Text: t})
			}
		}
	}
	return blocks
}

func splitATIFObservationContent(raw any, baseDir string) (string, []ir.ContentBlock) {
	if arr := asSlice(raw); len(arr) > 0 {
		parts := parseATIFContentParts(arr, baseDir)
		var texts []string
		var images []ir.ContentBlock
		for _, b := range parts {
			switch b.Type {
			case "text":
				if b.Text != "" {
					texts = append(texts, b.Text)
				}
			case "image_ref":
				images = append(images, b)
			}
		}
		return strings.Join(texts, "\n"), images
	}
	return extractAnyText(raw), nil
}

func parseATIFImagePart(m map[string]any, baseDir string) (ir.ContentBlock, bool) {
	src := asMap(m["source"])
	mediaType := firstNonEmpty(asString(m["media_type"]), asString(m["mime_type"]))
	refPath := asString(m["path"])
	rawURL := asString(m["url"])
	dataStr := asString(m["data"])
	if uObj := asMap(m["image_url"]); uObj != nil && rawURL == "" {
		rawURL = asString(uObj["url"])
	} else if uStr, ok := m["image_url"].(string); ok && rawURL == "" {
		rawURL = uStr
	}

	if src != nil {
		if mt := firstNonEmpty(asString(src["media_type"]), asString(src["mime_type"])); mt != "" {
			mediaType = mt
		}
		if p := asString(src["path"]); p != "" {
			refPath = p
		}
		if u := asString(src["url"]); u != "" {
			rawURL = u
		}
		if d := asString(src["data"]); d != "" {
			dataStr = d
		}
	}

	var dataBytes int64
	finalURL := rawURL

	if dataStr != "" && finalURL == "" {
		if mediaType == "" {
			mediaType = "image/png"
		}
		finalURL = "data:" + mediaType + ";base64," + dataStr
		dataBytes = int64(len(dataStr) * 3 / 4)
	} else if refPath != "" {
		if inlined, resolvedMT, sz, ok := inlineLocalImageIfSafe(baseDir, refPath, mediaType); ok {
			finalURL = inlined
			mediaType = resolvedMT
			dataBytes = sz
		} else if finalURL == "" {
			finalURL = refPath
		}
	} else if finalURL != "" {
		if strings.HasPrefix(finalURL, "data:") {
			dm, db := parseDataURLMeta(finalURL)
			if mediaType == "" {
				mediaType = dm
			}
			dataBytes = db
		} else if !strings.HasPrefix(finalURL, "http://") && !strings.HasPrefix(finalURL, "https://") {
			if inlined, resolvedMT, sz, ok := inlineLocalImageIfSafe(baseDir, finalURL, mediaType); ok {
				finalURL = inlined
				mediaType = resolvedMT
				dataBytes = sz
			}
		}
	}

	if finalURL == "" && mediaType == "" {
		return ir.ContentBlock{}, false
	}
	if mediaType == "" {
		mediaType = inferImageMediaType(firstNonEmpty(refPath, finalURL))
	}
	return ir.ContentBlock{
		Type:      "image_ref",
		MediaType: mediaType,
		URL:       finalURL,
		DataBytes: dataBytes,
	}, true
}

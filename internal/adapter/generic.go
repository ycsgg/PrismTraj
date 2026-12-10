package adapter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/prismtraj/prismtraj/internal/ir"
)

// parseGenericFile parses TrajViewer v1 (*.v1.json / records.jsonl) and generic OpenAI / Anthropic messages JSON/JSONL.
func parseGenericFile(path, datasetID, jobID string) ([]*ir.TrialRecord, ir.FormatKind, error) {
	baseName := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))

	// Try single JSON document first if extension is .json
	if strings.HasSuffix(strings.ToLower(path), ".json") {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, "", err
		}
		var single any
		if err := json.Unmarshal(data, &single); err == nil {
			switch v := single.(type) {
			case map[string]any:
				rec, fmtKind := parseGenericRecordObject(v, []json.RawMessage{json.RawMessage(bytes.TrimSpace(data))}, path, 1, 0, int64(len(data)), datasetID, jobID, baseName)
				return []*ir.TrialRecord{rec}, fmtKind, nil
			case []any:
				var out []*ir.TrialRecord
				detected := ir.FormatGenericJSONL
				for idx, item := range v {
					if m := asMap(item); m != nil {
						rec, fk := parseGenericRecordObject(m, nil, path, idx+1, 0, 0, datasetID, jobID, fmt.Sprintf("%s_%03d", baseName, idx+1))
						out = append(out, rec)
						if fk == ir.FormatTrajViewerV1 {
							detected = fk
						}
					}
				}
				return out, detected, nil
			}
		}
	}

	// JSONL mode: one record per line
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()

	entries, err := readJSONLines(f)
	if err != nil {
		return nil, "", err
	}
	if len(entries) == 0 {
		return nil, ir.FormatGenericJSONL, fmt.Errorf("no valid JSON records found in %q", path)
	}

	// Check if every line is a single chat message ({role, content}) rather than a record with messages[].
	if entries[0].Obj["role"] != nil && entries[0].Obj["messages"] == nil && entries[0].Obj["trajs"] == nil && entries[0].Obj["record"] == nil {
		msgs := make([]any, 0, len(entries))
		rawRecords := make([]json.RawMessage, 0, len(entries))
		for _, e := range entries {
			msgs = append(msgs, e.Obj)
			rawRecords = append(rawRecords, json.RawMessage(e.Raw))
		}
		wrapper := map[string]any{"messages": msgs}
		rec, _ := parseGenericRecordObject(wrapper, rawRecords, path, 1, 0, 0, datasetID, jobID, baseName)
		return []*ir.TrialRecord{rec}, ir.FormatGenericJSONL, nil
	}

	var out []*ir.TrialRecord
	detected := ir.FormatGenericJSONL
	for idx, e := range entries {
		fallbackID := fmt.Sprintf("%s_%03d", baseName, idx+1)
		if len(entries) == 1 {
			fallbackID = baseName
		}
		rec, fk := parseGenericRecordObject(e.Obj, []json.RawMessage{json.RawMessage(e.Raw)}, path, e.Line, e.Offset, e.Length, datasetID, jobID, fallbackID)
		out = append(out, rec)
		if fk == ir.FormatTrajViewerV1 {
			detected = fk
		}
	}
	return out, detected, nil
}

func parseGenericRecordObject(
	obj map[string]any,
	rawRecords []json.RawMessage,
	path string,
	line int,
	offset, length int64,
	datasetID, jobID, fallbackID string,
) (*ir.TrialRecord, ir.FormatKind) {
	fmtKind := ir.FormatGenericJSONL

	// Detect TrajViewer v1 shapes: {trajs: [...]} or {context: {trajs: [...]}} or {request_id, record: {...}}
	var rawTrajs []any
	if t := asSlice(obj["trajs"]); len(t) > 0 {
		rawTrajs = t
		fmtKind = ir.FormatTrajViewerV1
	} else if ctxObj := asMap(obj["context"]); ctxObj != nil {
		if t := asSlice(ctxObj["trajs"]); len(t) > 0 {
			rawTrajs = t
			fmtKind = ir.FormatTrajViewerV1
		}
	} else if recObj := asMap(obj["record"]); recObj != nil && obj["request_id"] != nil {
		fmtKind = ir.FormatTrajViewerV1
		prompt := asString(recObj["prompt"])
		rawOutput := asString(recObj["raw_output"])
		rawTrajs = []any{
			map[string]any{
				"messages": []any{
					map[string]any{"role": "user", "content": prompt},
					map[string]any{"role": "assistant", "content": rawOutput},
				},
			},
		}
	}

	if len(rawTrajs) == 0 {
		if msgs := asSlice(obj["messages"]); len(msgs) > 0 {
			rawTrajs = []any{map[string]any{"messages": msgs}}
		} else if sample := asMap(obj["sample"]); sample != nil {
			if msgs := asSlice(sample["messages"]); len(msgs) > 0 {
				rawTrajs = []any{map[string]any{"messages": msgs}}
			}
		}
	}

	var convs []ir.Conversation
	var turns, totalMessages, toolCalls, toolErrors int
	var rawSpans []ir.RawTelemetryEvent

	for ci, rt := range rawTrajs {
		tm := asMap(rt)
		if tm == nil {
			continue
		}
		convID := "main"
		title := "Main Conversation"
		if ci > 0 {
			convID = fmt.Sprintf("traj-%d", ci)
			title = fmt.Sprintf("Trajectory #%d", ci)
		}
		if idStr := asString(tm["id"]); idStr != "" {
			convID = idStr
		}
		seg := ir.Segment{Index: 0, BoundaryKind: ir.BoundaryInitial}
		for mi, rm := range asSlice(tm["messages"]) {
			mm := asMap(rm)
			if mm == nil {
				continue
			}
			msg := convertGenericChatMessage(mm)
			msg.ConvID = convID
			msg.SegIdx = 0
			msg.MsgIdx = mi
			msg.Ref = fmt.Sprintf("m/0/%d", mi)
			msg.Seq = int64(mi + 1)
			msg.RawRef = &ir.RawRef{File: path, Line: line, Offset: offset, Length: length, Seq: int64(mi + 1)}
			if msg.Role == "assistant" {
				turns++
				msg.Turn = turns
			}
			for _, b := range msg.Blocks {
				if b.Type == "tool_use" {
					toolCalls++
				} else if b.Type == "tool_result" && b.IsError {
					toolErrors++
				}
			}
			seg.Messages = append(seg.Messages, msg)
			totalMessages++
		}
		convs = append(convs, ir.Conversation{
			ID:           convID,
			Title:        title,
			IsMain:       ci == 0,
			AgentRole:    "primary",
			MessageCount: len(seg.Messages),
			Segments:     []ir.Segment{seg},
		})
	}

	if len(convs) == 0 {
		convs = []ir.Conversation{{
			ID:           "main",
			Title:        "Raw Record",
			IsMain:       true,
			MessageCount: 0,
			Segments:     []ir.Segment{{Index: 0, BoundaryKind: ir.BoundaryInitial}},
		}}
	}

	recID := firstNonEmpty(asString(obj["trial_id"]), asString(obj["task_id"]), asString(obj["request_id"]), asString(obj["id"]), fallbackID)
	taskID := firstNonEmpty(asString(obj["task_id"]), recID)
	model := asString(obj["model"])

	var reward *ir.Reward
	displayStatus := ir.StatusUnknown
	if scoreVal, ok := obj["score"]; ok {
		sc := asFloat(scoreVal)
		passed := sc > 0
		if pv, hasP := obj["passed"].(bool); hasP {
			passed = pv
		}
		reward = &ir.Reward{Passed: passed, Score: sc}
		if passed {
			displayStatus = ir.StatusPassed
		} else {
			displayStatus = ir.StatusFailed
		}
	}

	var scorePtr *float64
	var passedPtr *bool
	if reward != nil {
		s := reward.Score
		p := reward.Passed
		scorePtr = &s
		passedPtr = &p
	}

	axes := map[string]string{}
	if model != "" {
		axes["model"] = model
	}

	trialIR := &ir.TrialIR{
		Summary: ir.TrialSummary{
			ID:            sanitizeID(recID),
			DatasetID:     datasetID,
			JobID:         jobID,
			TaskID:        taskID,
			Name:          recID,
			GroupKey:      string(fmtKind),
			SourcePath:    path,
			Format:        fmtKind,
			Axes:          axes,
			DisplayStatus: displayStatus,
			Score:         scorePtr,
			Passed:        passedPtr,
			Metrics: ir.TrialMetrics{
				Turns:        turns,
				MessageCount: totalMessages,
				Currency:     "USD",
				ToolCalls:    toolCalls,
				ToolErrors:   toolErrors,
			},
		},
		Outcome: ir.Outcome{
			DisplayStatus: displayStatus,
			Reward:        reward,
		},
		Conversations: convs,
		Tools:         []ir.ToolDecl{},
		Diagnostics:   []ir.Diagnostic{},
	}
	buildToolStats(trialIR)

	if len(rawRecords) == 0 {
		if b, err := json.Marshal(obj); err == nil {
			rawRecords = []json.RawMessage{json.RawMessage(b)}
		}
	}

	return &ir.TrialRecord{
		IR:         trialIR,
		RawSpans:   rawSpans,
		RawRecords: rawRecords,
		RawFile:    path,
	}, fmtKind
}

func convertGenericChatMessage(m map[string]any) ir.Message {
	protoRole := firstNonEmpty(asString(m["role"]), "user")
	var blocks []ir.ContentBlock

	if think := firstNonEmpty(asString(m["reasoning_content"]), asString(m["thinking"])); think != "" {
		blocks = append(blocks, ir.ContentBlock{Type: "thinking", Text: think})
	}

	// OpenAI tool role message
	if protoRole == "tool" {
		blocks = append(blocks, ir.ContentBlock{
			Type:       "tool_result",
			ToolCallID: firstNonEmpty(asString(m["tool_call_id"]), asString(m["id"])),
			ToolName:   asString(m["name"]),
			Content:    extractAnyText(m["content"]),
			IsError:    asBool(m["is_error"]),
		})
	} else {
		parsedBlocks, hasTR, allTR := parseAnthropicContentBlocks(m["content"])
		blocks = append(blocks, parsedBlocks...)
		if protoRole == "user" && hasTR && allTR {
			protoRole = "user"
			msg := ir.Message{
				Role:         "tool",
				ProtocolRole: "user",
				Blocks:       blocks,
			}
			msg.Summary = summarizeMessage(&msg)
			return msg
		}
	}

	// OpenAI assistant tool_calls[]
	for _, tcRaw := range asSlice(m["tool_calls"]) {
		tc := asMap(tcRaw)
		if tc == nil {
			continue
		}
		fn := asMap(tc["function"])
		name := asString(tc["name"])
		rawArgs := asString(tc["arguments"])
		if fn != nil {
			name = firstNonEmpty(asString(fn["name"]), name)
			rawArgs = firstNonEmpty(asString(fn["arguments"]), rawArgs)
		}
		toolInput, toolInputRaw := parseToolInputWithRaw(name, rawArgs)
		blocks = append(blocks, ir.ContentBlock{
			Type:         "tool_use",
			ToolCallID:   asString(tc["id"]),
			ToolName:     name,
			ToolInput:    toolInput,
			ToolInputRaw: toolInputRaw,
		})
	}

	var lossMask *int
	if lm, ok := asInt64(m["loss_mask"]); ok {
		v := int(lm)
		lossMask = &v
	}

	msg := ir.Message{
		Role:         protoRole,
		ProtocolRole: protoRole,
		LossMask:     lossMask,
		Blocks:       blocks,
	}
	msg.Summary = summarizeMessage(&msg)
	return msg
}

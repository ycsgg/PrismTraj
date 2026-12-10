package adapter

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/prismtraj/prismtraj/internal/ir"
)

// parseCodexFile parses a Codex CLI session JSONL file (~/.codex/sessions/**/*.jsonl).
func parseCodexFile(path, datasetID, jobID string) (*ir.TrialRecord, error) {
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
	modelName := ""
	sysPrompt := ""

	seg := ir.Segment{
		Index:        0,
		BoundaryKind: ir.BoundaryInitial,
	}

	var rawSpans []ir.RawTelemetryEvent
	rawRecords := make([]json.RawMessage, 0, len(entries))
	var firstTS, lastTS, prevTS *time.Time
	var turns, totalIn, totalOut, totalCached, totalReasoning, toolCalls, toolErrors int
	callIDToName := map[string]string{}
	callIDToMsgIdx := map[string]int{}

	appendMsg := func(msg ir.Message, entry jsonlEntry, ts *time.Time) {
		msg.ConvID = "main"
		msg.SegIdx = 0
		msg.MsgIdx = len(seg.Messages)
		msg.Ref = fmt.Sprintf("m/0/%d", msg.MsgIdx)
		msg.Seq = int64(entry.Line)
		msg.TS = ts
		msg.RawRef = &ir.RawRef{File: path, Line: entry.Line, Offset: entry.Offset, Length: entry.Length, Seq: int64(entry.Line)}
		if ts != nil && prevTS != nil {
			dur := ts.Sub(*prevTS).Milliseconds()
			if dur > 0 && dur < 300_000 {
				msg.DurationMS = dur
			}
		}
		msg.Summary = summarizeMessage(&msg)
		seg.Messages = append(seg.Messages, msg)
		if ts != nil {
			cp := *ts
			prevTS = &cp
		}
	}

	for _, e := range entries {
		rawRecords = append(rawRecords, json.RawMessage(e.Raw))
		ts := parseTime(asString(e.Obj["timestamp"]))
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

		recType := asString(e.Obj["type"])
		payload := asMap(e.Obj["payload"])
		if payload == nil {
			payload = e.Obj
		}

		switch recType {
		case "session_meta":
			if sid := asString(payload["id"]); sid != "" {
				sessionID = sid
			}
			if m := asString(payload["model"]); m != "" {
				modelName = m
			}
			if instr := asString(payload["instructions"]); instr != "" {
				sysPrompt = instr
				appendMsg(ir.Message{
					Role:   "system",
					Blocks: []ir.ContentBlock{{Type: "text", Text: instr}},
				}, e, ts)
			}

		case "turn_context":
			if m := asString(payload["model"]); m != "" {
				modelName = m
			}

		case "response_item":
			itemType := asString(payload["type"])
			switch itemType {
			case "message":
				protoRole := firstNonEmpty(asString(payload["role"]), "assistant")
				role := protoRole
				if role == "developer" {
					role = "system"
				}
				var blocks []ir.ContentBlock
				for _, c := range asSlice(payload["content"]) {
					cm := asMap(c)
					if cm == nil {
						continue
					}
					txt := firstNonEmpty(asString(cm["text"]), asString(cm["input_text"]), asString(cm["output_text"]))
					if txt != "" {
						blocks = append(blocks, ir.ContentBlock{Type: "text", Text: txt})
					}
				}
				if len(blocks) == 0 {
					continue
				}
				if role == "assistant" {
					turns++
				}
				appendMsg(ir.Message{
					Role:         role,
					ProtocolRole: protoRole,
					Turn:         turns,
					Model:        modelName,
					Blocks:       blocks,
				}, e, ts)

			case "reasoning":
				var texts []string
				for _, s := range asSlice(payload["summary"]) {
					if sm := asMap(s); sm != nil {
						if t := asString(sm["text"]); t != "" {
							texts = append(texts, t)
						}
					}
				}
				if len(texts) == 0 {
					if c := extractAnyText(payload["content"]); c != "" {
						texts = append(texts, c)
					}
				}
				if len(texts) > 0 {
					appendMsg(ir.Message{
						Role:   "assistant",
						Turn:   turns,
						Model:  modelName,
						Blocks: []ir.ContentBlock{{Type: "thinking", Text: strings.Join(texts, "\n")}},
					}, e, ts)
				}

			case "function_call", "custom_tool_call":
				turns++
				toolCalls++
				name := asString(payload["name"])
				callID := firstNonEmpty(asString(payload["call_id"]), asString(payload["id"]))
				rawArgs := firstNonEmpty(asString(payload["arguments"]), asString(payload["input"]))
				if callID != "" && name != "" {
					callIDToName[callID] = name
				}
				parsedInput, toolInputRaw := parseToolInputWithRaw(name, rawArgs)
				if strings.EqualFold(name, "apply_patch") && rawArgs != "" {
					if _, isStr := parsedInput.(string); isStr {
						parsedInput = map[string]any{"patch": rawArgs}
					}
				}
				appendMsg(ir.Message{
					Role:  "assistant",
					Turn:  turns,
					Model: modelName,
					Blocks: []ir.ContentBlock{{
						Type:         "tool_use",
						ToolCallID:   callID,
						ToolName:     name,
						ToolInput:    parsedInput,
						ToolInputRaw: toolInputRaw,
					}},
				}, e, ts)
				if callID != "" {
					callIDToMsgIdx[callID] = len(seg.Messages) - 1
				}

			case "function_call_output", "custom_tool_call_output":
				callID := firstNonEmpty(asString(payload["call_id"]), asString(payload["id"]))
				output := extractAnyText(payload["output"])
				isErr := strings.Contains(output, "Exit code: 1") || strings.Contains(output, "exit_code: 1") || strings.Contains(strings.ToLower(output), "error:")
				if isErr {
					toolErrors++
				}
				toolName := firstNonEmpty(callIDToName[callID], "tool")
				appendMsg(ir.Message{
					Role:         "tool",
					ProtocolRole: "tool",
					Turn:         turns,
					Blocks: []ir.ContentBlock{{
						Type:       "tool_result",
						ToolCallID: callID,
						ToolName:   toolName,
						Content:    output,
						IsError:    isErr,
					}},
				}, e, ts)

				// Extract measured Wall time (if present) or fall back to timestamp delta (marked estimated).
				lastMsg := &seg.Messages[len(seg.Messages)-1]
				durMS, isObserved := extractObservedToolResultDurationMS(output)
				isEst := false
				if isObserved {
					lastMsg.DurationMS = durMS
					lastMsg.DurationEstimated = false
				} else if lastMsg.DurationMS > 0 {
					durMS = lastMsg.DurationMS
					lastMsg.DurationEstimated = true
					isEst = true
				}
				if durMS > 0 || isObserved {
					spanTS := time.Time{}
					if ts != nil {
						spanTS = ts.Add(-time.Duration(durMS) * time.Millisecond)
					}
					msgRef := lastMsg.Ref
					if callIdx, ok := callIDToMsgIdx[callID]; ok && callIdx >= 0 && callIdx < len(seg.Messages) {
						msgRef = seg.Messages[callIdx].Ref
						tsCopy := spanTS
						seg.Messages[callIdx].LinkedSpans = append(seg.Messages[callIdx].LinkedSpans, ir.LinkedSpan{
							Stream:      "tool",
							Seq:         int64(e.Line),
							TS:          &tsCopy,
							DurationMS:  durMS,
							IsEstimated: isEst,
							Cmd:         toolName,
						})
					}
					rawSpans = append(rawSpans, ir.RawTelemetryEvent{
						Stream:      "tool",
						Seq:         int64(e.Line),
						TS:          spanTS,
						Turn:        turns,
						MsgRef:      msgRef,
						ConvID:      "main",
						Label:       toolName,
						DurationMS:  durMS,
						IsError:     isErr,
						IsEstimated: isEst,
						Cmd:         toolName,
					})
				}
			}

		case "event_msg":
			evType := asString(payload["type"])
			switch evType {
			case "token_count":
				info := asMap(payload["info"])
				if info == nil {
					continue
				}
				usage := asMap(info["last_token_usage"])
				if usage == nil {
					usage = asMap(info["total_token_usage"])
				}
				if usage != nil {
					inT := asInt(usage["input_tokens"])
					cachedT := asInt(usage["cached_input_tokens"])
					outT := asInt(usage["output_tokens"])
					reasonT := asInt(usage["reasoning_output_tokens"])
					totalIn += inT
					totalCached += cachedT
					totalOut += outT
					totalReasoning += reasonT

					// Attach usage to last assistant message
					for i := len(seg.Messages) - 1; i >= 0; i-- {
						if seg.Messages[i].Role == "assistant" {
							seg.Messages[i].Usage = &ir.MessageUsage{
								InputTokens:     inT,
								OutputTokens:    outT,
								CachedTokens:    cachedT,
								ReasoningTokens: reasonT,
								Currency:        "USD",
							}
							rawTS := time.Time{}
							if ts != nil {
								rawTS = *ts
							}
							rawSpans = append(rawSpans, ir.RawTelemetryEvent{
								Stream:          "llm",
								Seq:             seg.Messages[i].Seq,
								TS:              rawTS,
								Turn:            seg.Messages[i].Turn,
								MsgRef:          seg.Messages[i].Ref,
								ConvID:          "main",
								Label:           fmt.Sprintf("Turn %d (%s)", seg.Messages[i].Turn, firstNonEmpty(modelName, "codex")),
								Model:           modelName,
								DurationMS:      seg.Messages[i].DurationMS,
								InputTokens:     inT,
								OutputTokens:    outT,
								CachedTokens:    cachedT,
								ReasoningTokens: reasonT,
							})
							break
						}
					}
				}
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

	axes := map[string]string{"harness": "codex-cli"}
	if modelName != "" {
		axes["model"] = modelName
	}

	conv := ir.Conversation{
		ID:           "main",
		Title:        "Main Conversation",
		IsMain:       true,
		AgentRole:    "primary",
		SystemPrompt: sysPrompt,
		MessageCount: len(seg.Messages),
		Segments:     []ir.Segment{seg},
	}

	trialIR := &ir.TrialIR{
		Summary: ir.TrialSummary{
			ID:            sanitizeID(sessionID),
			DatasetID:     datasetID,
			JobID:         jobID,
			TaskID:        baseName,
			Name:          baseName,
			GroupKey:      "codex-cli",
			SourcePath:    path,
			Format:        ir.FormatCodexCLI,
			Axes:          axes,
			DisplayStatus: ir.StatusUnknown,
			Metrics: ir.TrialMetrics{
				Turns:           turns,
				MessageCount:    len(seg.Messages),
				InputTokens:     totalIn,
				OutputTokens:    totalOut,
				CachedTokens:    totalCached,
				ReasoningTokens: totalReasoning,
				CacheHitRate:    cacheHitRate,
				Currency:        "USD",
				WallMS:          wallMS,
				ToolCalls:       toolCalls,
				ToolErrors:      toolErrors,
			},
			StartedAt:  firstTS,
			FinishedAt: lastTS,
		},
		Outcome:       ir.Outcome{DisplayStatus: ir.StatusUnknown},
		Conversations: []ir.Conversation{conv},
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

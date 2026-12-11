package adapter

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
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

	baseDir := filepath.Dir(path)
	baseName := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	sessionID := baseName
	modelName := ""
	sysPrompt := ""
	cwd := ""
	firstUserPrompt := ""

	conv := ir.Conversation{
		ID:        "main",
		Title:     "Main Conversation",
		IsMain:    true,
		AgentRole: "primary",
		Segments: []ir.Segment{{
			Index:        0,
			BoundaryKind: ir.BoundaryInitial,
		}},
	}

	type msgCoord struct {
		segIdx int
		msgIdx int
	}

	var rawSpans []ir.RawTelemetryEvent
	rawRecords := make([]json.RawMessage, 0, len(entries))
	var firstTS, lastTS, prevTS *time.Time
	var turns, totalIn, totalOut, totalCached, totalCacheWrite, totalReasoning, toolCalls, toolErrors int
	callIDToName := map[string]string{}
	callIDToLoc := map[string]msgCoord{}

	inAssistantTurn := false
	hasTokenUsageRecord := false
	seenRespIDs := map[string]bool{}
	lastTokenCountKey := ""

	beginAssistantTurn := func() {
		if !inAssistantTurn {
			turns++
			inAssistantTurn = true
		}
	}

	appendMsg := func(msg ir.Message, entry jsonlEntry, ts *time.Time) *ir.Message {
		seg := &conv.Segments[len(conv.Segments)-1]
		msg.ConvID = "main"
		msg.SegIdx = seg.Index
		msg.MsgIdx = len(seg.Messages)
		msg.Ref = fmt.Sprintf("m/%d/%d", seg.Index, msg.MsgIdx)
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
		return &seg.Messages[len(seg.Messages)-1]
	}

	attachUsageToLastAssistant := func(usage map[string]any, recModel string, ts *time.Time) {
		if usage == nil {
			return
		}
		inT := asInt(usage["input_tokens"])
		cachedT := asInt(usage["cached_input_tokens"])
		cwT := asInt(usage["cache_write_input_tokens"])
		outT := asInt(usage["output_tokens"])
		reasonT := asInt(usage["reasoning_output_tokens"])
		if inT == 0 && outT == 0 && cachedT == 0 && cwT == 0 && reasonT == 0 {
			return
		}
		totalIn += inT
		totalCached += cachedT
		totalCacheWrite += cwT
		totalOut += outT
		totalReasoning += reasonT

		useModel := firstNonEmpty(recModel, modelName)
		if useModel != "" {
			modelName = useModel
		}

		// Attach usage to most recent assistant message (searching backward across segments).
		for si := len(conv.Segments) - 1; si >= 0; si-- {
			seg := &conv.Segments[si]
			for mi := len(seg.Messages) - 1; mi >= 0; mi-- {
				if seg.Messages[mi].Role == "assistant" {
					if seg.Messages[mi].Model == "" && useModel != "" {
						seg.Messages[mi].Model = useModel
					}
					seg.Messages[mi].Usage = &ir.MessageUsage{
						InputTokens:      inT,
						OutputTokens:     outT,
						CachedTokens:     cachedT,
						CacheWriteTokens: cwT,
						ReasoningTokens:  reasonT,
						Currency:         "USD",
					}
					rawTS := time.Time{}
					if ts != nil {
						rawTS = *ts
					}
					rawSpans = append(rawSpans, ir.RawTelemetryEvent{
						Stream:           "llm",
						Seq:              seg.Messages[mi].Seq,
						TS:               rawTS,
						Turn:             seg.Messages[mi].Turn,
						MsgRef:           seg.Messages[mi].Ref,
						ConvID:           "main",
						Label:            fmt.Sprintf("Turn %d (%s)", seg.Messages[mi].Turn, firstNonEmpty(useModel, "codex")),
						Model:            useModel,
						DurationMS:       seg.Messages[mi].DurationMS,
						InputTokens:      inT,
						OutputTokens:     outT,
						CachedTokens:     cachedT,
						CacheWriteTokens: cwT,
						ReasoningTokens:  reasonT,
					})
					return
				}
			}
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
			if sid := firstNonEmpty(asString(payload["id"]), asString(payload["session_id"])); sid != "" {
				// Codex forked rollouts copy parent session_meta.id into a new rollout filename.
				// Keep sessionID only when it matches the filename (or filename is generic);
				// otherwise keep unique baseName so forks never shadow the parent session.
				if strings.Contains(baseName, sid) || !strings.HasPrefix(baseName, "rollout-") {
					sessionID = sid
				} else {
					sessionID = baseName
				}
			}
			if c := asString(payload["cwd"]); c != "" {
				cwd = c
			}
			if m := asString(payload["model"]); m != "" {
				modelName = m
			}
			instr := asString(payload["instructions"])
			if bi := asMap(payload["base_instructions"]); bi != nil {
				if instr == "" {
					instr = asString(bi["text"])
				}
				if prov := asMap(bi["provenance"]); prov != nil {
					if m := asString(prov["model"]); m != "" && modelName == "" {
						modelName = m
					}
				}
			} else if biStr := asString(payload["base_instructions"]); biStr != "" && instr == "" {
				instr = biStr
			}
			if instr != "" && sysPrompt == "" {
				sysPrompt = instr
				inAssistantTurn = false
				appendMsg(ir.Message{
					Role:   "system",
					Blocks: []ir.ContentBlock{{Type: "text", Text: instr}},
				}, e, ts)
			}

		case "turn_context":
			if m := asString(payload["model"]); m != "" {
				modelName = m
			}
			if c := asString(payload["cwd"]); c != "" {
				cwd = c
			}

		case "compacted":
			inAssistantTurn = false
			if latestTUR := asMap(payload["latest_token_usage_record"]); latestTUR != nil {
				if m := asString(latestTUR["model"]); m != "" {
					modelName = m
				}
			}
			compSummary := firstNonEmpty(asString(payload["message"]), asString(payload["summary"]))
			reason := "Codex CLI context compaction"
			if wn := asInt(payload["window_number"]); wn > 0 {
				reason = fmt.Sprintf("Codex CLI context compaction (window %d)", wn)
			}
			if len(conv.Segments[len(conv.Segments)-1].Messages) > 0 {
				conv.Segments = append(conv.Segments, ir.Segment{
					Index:             len(conv.Segments),
					BoundaryKind:      ir.BoundaryCompaction,
					BoundaryReason:    reason,
					CompactionSummary: compSummary,
				})
			}

		case "token_usage_record":
			hasTokenUsageRecord = true
			inAssistantTurn = false
			recModel := asString(payload["model"])
			if recModel != "" {
				modelName = recModel
			}
			respID := asString(payload["response_id"])
			if respID != "" {
				if seenRespIDs[respID] {
					continue
				}
				seenRespIDs[respID] = true
			}
			usage := asMap(payload["usage"])
			if usage == nil {
				usage = asMap(payload["turn_token_usage"])
			}
			attachUsageToLastAssistant(usage, recModel, ts)

		case "response_item":
			itemType := asString(payload["type"])
			switch itemType {
			case "message":
				protoRole := firstNonEmpty(asString(payload["role"]), "assistant")
				role := protoRole
				if role == "developer" {
					role = "system"
				}
				blocks := parseCodexContentBlocks(payload["content"], baseDir)
				if len(blocks) == 0 {
					continue
				}
				if role == "assistant" {
					beginAssistantTurn()
				} else {
					inAssistantTurn = false
					if role == "user" {
						captureCodexUserPrompt(&firstUserPrompt, blocks)
					}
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
					beginAssistantTurn()
					appendMsg(ir.Message{
						Role:   "assistant",
						Turn:   turns,
						Model:  modelName,
						Blocks: []ir.ContentBlock{{Type: "thinking", Text: strings.Join(texts, "\n")}},
					}, e, ts)
				}

			case "function_call", "custom_tool_call":
				beginAssistantTurn()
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
				saved := appendMsg(ir.Message{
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
					callIDToLoc[callID] = msgCoord{segIdx: saved.SegIdx, msgIdx: saved.MsgIdx}
				}

			case "function_call_output", "custom_tool_call_output":
				inAssistantTurn = false
				callID := firstNonEmpty(asString(payload["call_id"]), asString(payload["id"]))
				output := extractAnyText(payload["output"])
				isErr := isCodexToolOutputError(output)
				if isErr {
					toolErrors++
				}
				toolName := firstNonEmpty(callIDToName[callID], "tool")
				blocks := []ir.ContentBlock{{
					Type:       "tool_result",
					ToolCallID: callID,
					ToolName:   toolName,
					Content:    output,
					IsError:    isErr,
				}}
				// Extract any multimodal images returned inside array-form tool outputs.
				if outSlice := asSlice(payload["output"]); len(outSlice) > 0 {
					for _, imgB := range parseCodexContentBlocks(outSlice, baseDir) {
						if imgB.Type == "image_ref" {
							blocks = append(blocks, imgB)
						}
					}
				}

				lastMsg := appendMsg(ir.Message{
					Role:         "tool",
					ProtocolRole: "tool",
					Turn:         turns,
					Blocks:       blocks,
				}, e, ts)

				// Extract measured Wall time (if present) or fall back to timestamp delta (marked estimated).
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
					if loc, ok := callIDToLoc[callID]; ok && loc.segIdx >= 0 && loc.segIdx < len(conv.Segments) &&
						loc.msgIdx >= 0 && loc.msgIdx < len(conv.Segments[loc.segIdx].Messages) {
						astMsg := &conv.Segments[loc.segIdx].Messages[loc.msgIdx]
						msgRef = astMsg.Ref
						tsCopy := spanTS
						astMsg.LinkedSpans = append(astMsg.LinkedSpans, ir.LinkedSpan{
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
				if hasTokenUsageRecord {
					continue
				}
				info := asMap(payload["info"])
				if info == nil {
					continue
				}
				if tot := asMap(info["total_token_usage"]); tot != nil {
					key := fmt.Sprintf("%d:%d:%d:%d",
						asInt(tot["input_tokens"]),
						asInt(tot["cached_input_tokens"]),
						asInt(tot["output_tokens"]),
						asInt(tot["reasoning_output_tokens"]),
					)
					if key == lastTokenCountKey {
						continue
					}
					lastTokenCountKey = key
				}
				usage := asMap(info["last_token_usage"])
				if usage == nil {
					usage = asMap(info["total_token_usage"])
				}
				inAssistantTurn = false
				attachUsageToLastAssistant(usage, "", ts)
			}
		}
	}

	// Backfill model on earlier assistant messages if model was learned mid-file.
	totalMessages := 0
	for si := range conv.Segments {
		for mi := range conv.Segments[si].Messages {
			if modelName != "" && conv.Segments[si].Messages[mi].Role == "assistant" && conv.Segments[si].Messages[mi].Model == "" {
				conv.Segments[si].Messages[mi].Model = modelName
			}
		}
		totalMessages += len(conv.Segments[si].Messages)
	}
	conv.MessageCount = totalMessages
	conv.SystemPrompt = sysPrompt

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
	if cwd != "" {
		if cwdBase := filepath.Base(filepath.Clean(cwd)); cwdBase != "" && cwdBase != "." && cwdBase != "/" {
			axes["cwd"] = cwdBase
		}
	}

	displayName := buildReadableSessionName(cwd, firstUserPrompt, baseName)

	trialIR := &ir.TrialIR{
		Summary: ir.TrialSummary{
			ID:            sanitizeID(sessionID),
			DatasetID:     datasetID,
			JobID:         jobID,
			TaskID:        baseName,
			Name:          displayName,
			GroupKey:      "codex-cli",
			SourcePath:    path,
			Format:        ir.FormatCodexCLI,
			Axes:          axes,
			DisplayStatus: ir.StatusUnknown,
			Metrics: ir.TrialMetrics{
				Turns:            turns,
				MessageCount:     totalMessages,
				InputTokens:      totalIn,
				OutputTokens:     totalOut,
				CachedTokens:     totalCached,
				CacheWriteTokens: totalCacheWrite,
				ReasoningTokens:  totalReasoning,
				CacheHitRate:     cacheHitRate,
				Currency:         "USD",
				WallMS:           wallMS,
				ToolCalls:        toolCalls,
				ToolErrors:       toolErrors,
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

var codexExitCodeRe = regexp.MustCompile(`(?im)(?:^Process exited with code\s+(-?\d+)|^Exit code:\s*(-?\d+)|"exit_code"\s*:\s*(-?\d+)|\bexit_code:\s*(-?\d+))`)

// isCodexToolOutputError checks explicit exit code headers first so zero-exit stdout
// containing source code strings like "except OSError:" is never misflagged as a tool error.
func isCodexToolOutputError(output string) bool {
	if m := codexExitCodeRe.FindStringSubmatch(output); len(m) > 0 {
		for _, sub := range m[1:] {
			if sub == "" {
				continue
			}
			if code, err := strconv.Atoi(sub); err == nil {
				return code != 0
			}
		}
	}
	lower := strings.ToLower(output)
	if strings.Contains(lower, "command timed out") || strings.Contains(lower, "traceback (most recent call last)") {
		return true
	}
	// Only treat "error:" as a fallback error if it appears at the start of a line (not inside code).
	for _, ln := range strings.Split(lower, "\n") {
		tr := strings.TrimSpace(ln)
		if strings.HasPrefix(tr, "error:") || strings.HasPrefix(tr, "fatal:") {
			return true
		}
	}
	return false
}

func parseCodexContentBlocks(raw any, baseDir string) []ir.ContentBlock {
	if s, ok := raw.(string); ok {
		if strings.TrimSpace(s) == "" {
			return nil
		}
		return []ir.ContentBlock{{Type: "text", Text: s}}
	}
	var blocks []ir.ContentBlock
	for _, c := range asSlice(raw) {
		cm := asMap(c)
		if cm == nil {
			continue
		}
		ct := strings.ToLower(asString(cm["type"]))
		switch ct {
		case "input_image", "image_url", "image":
			imgURL := ""
			mediaType := firstNonEmpty(asString(cm["media_type"]), asString(cm["mime_type"]))
			var dataBytes int64

			if uStr, ok := cm["image_url"].(string); ok {
				imgURL = uStr
			} else if uObj := asMap(cm["image_url"]); uObj != nil {
				imgURL = asString(uObj["url"])
			}
			if imgURL == "" {
				imgURL = firstNonEmpty(asString(cm["url"]), asString(cm["path"]))
			}
			if src := asMap(cm["source"]); src != nil {
				if mediaType == "" {
					mediaType = firstNonEmpty(asString(src["media_type"]), asString(src["mime_type"]))
				}
				if imgURL == "" {
					imgURL = firstNonEmpty(asString(src["url"]), asString(src["path"]))
				}
				if dataStr := asString(src["data"]); dataStr != "" && imgURL == "" {
					if mediaType == "" {
						mediaType = "image/png"
					}
					imgURL = "data:" + mediaType + ";base64," + dataStr
					dataBytes = int64(len(dataStr) * 3 / 4)
				}
			}
			if strings.HasPrefix(imgURL, "data:") {
				dm, db := parseDataURLMeta(imgURL)
				if mediaType == "" {
					mediaType = dm
				}
				if dataBytes == 0 {
					dataBytes = db
				}
			} else if imgURL != "" {
				if inlined, resolvedMT, sz, ok := inlineLocalImageIfSafe(baseDir, imgURL, mediaType); ok {
					imgURL = inlined
					mediaType = resolvedMT
					dataBytes = sz
				}
			}
			if mediaType == "" {
				mediaType = inferImageMediaType(imgURL)
			}
			blocks = append(blocks, ir.ContentBlock{
				Type:      "image_ref",
				MediaType: mediaType,
				URL:       imgURL,
				DataBytes: dataBytes,
			})

		default:
			txt := firstNonEmpty(asString(cm["text"]), asString(cm["input_text"]), asString(cm["output_text"]))
			if txt != "" {
				blocks = append(blocks, ir.ContentBlock{Type: "text", Text: txt})
			}
		}
	}
	return blocks
}

func captureCodexUserPrompt(firstUserPrompt *string, blocks []ir.ContentBlock) {
	if *firstUserPrompt != "" {
		return
	}
	for _, b := range blocks {
		if b.Type != "text" {
			continue
		}
		trimmed := strings.TrimSpace(b.Text)
		if trimmed == "" {
			continue
		}
		// Skip injected Codex environment/instruction/image wrapper tags when choosing the display title.
		if strings.HasPrefix(trimmed, "<environment_context>") ||
			strings.HasPrefix(trimmed, "# AGENTS.md instructions") ||
			strings.HasPrefix(trimmed, "<permissions ") ||
			strings.HasPrefix(trimmed, "<INSTRUCTIONS>") ||
			strings.HasPrefix(trimmed, "<image ") ||
			strings.HasPrefix(trimmed, "<image>") ||
			trimmed == "</image>" {
			continue
		}
		*firstUserPrompt = trimmed
		return
	}
}

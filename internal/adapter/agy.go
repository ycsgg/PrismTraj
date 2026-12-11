package adapter

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prismtraj/prismtraj/internal/ir"
)

var (
	reAGYUserRequest    = regexp.MustCompile(`(?s)<USER_REQUEST>\s*(.*?)\s*</USER_REQUEST>`)
	reAGYCreatedAt      = regexp.MustCompile(`(?m)^Created At:\s*(.+?)\s*$`)
	reAGYCompletedAt    = regexp.MustCompile(`(?m)^Completed At:\s*(.+?)\s*$`)
	reAGYExitCode       = regexp.MustCompile(`(?m)^Command exited with code\s+([0-9]+)\b`)
	reAGYSubagentConvID = regexp.MustCompile(`"conversationId"\s*:\s*"([0-9a-zA-Z_-]+)"`)
	reAGYSystemSender   = regexp.MustCompile(`sender=([0-9a-zA-Z_-]+)`)
)

// isAGYRecordObject reports whether a decoded JSONL object matches the Antigravity transcript schema.
func isAGYRecordObject(obj map[string]any) bool {
	if obj == nil {
		return false
	}
	if _, hasStep := obj["step_index"]; !hasStep {
		return false
	}
	src := strings.ToUpper(asString(obj["source"]))
	switch src {
	case "SYSTEM", "USER", "USER_EXPLICIT", "MODEL", "TOOL", "AGENT":
	default:
		return false
	}
	typ := strings.ToUpper(asString(obj["type"]))
	switch typ {
	case "SYSTEM_MESSAGE", "USER_INPUT", "PLANNER_RESPONSE", "GENERIC", "CHECKPOINT", "ERROR_MESSAGE", "TOOL_RESULT":
		return true
	}
	return false
}

// resolveAGYTranscriptPath returns the best transcript file inside a single AGY conversation dir,
// preferring transcript_full.jsonl over transcript.jsonl.
func resolveAGYTranscriptPath(convDir string) string {
	logsDir := filepath.Join(convDir, ".system_generated", "logs")
	for _, name := range []string{"transcript_full.jsonl", "transcript.jsonl"} {
		cand := filepath.Join(logsDir, name)
		if info, err := os.Stat(cand); err == nil && !info.IsDir() && info.Size() > 0 {
			return cand
		}
	}
	return ""
}

// isAGYConversationDir reports whether dir is a single Antigravity conversation directory
// containing .system_generated/logs/transcript(.jsonl|_full.jsonl).
func isAGYConversationDir(dir string) bool {
	return resolveAGYTranscriptPath(dir) != ""
}

// findAGYTranscriptFiles checks if root is an Antigravity brain root directory containing
// child conversation directories with .system_generated/logs/transcript*.jsonl.
func findAGYTranscriptFiles(root string) []string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if tp := resolveAGYTranscriptPath(filepath.Join(root, e.Name())); tp != "" {
			out = append(out, tp)
		}
	}
	sort.Strings(out)
	return out
}

// loadAGYBrainDir loads an Antigravity brain root (or single conversation directory) into a DatasetBundle.
// Subagent conversations spawned by a parent conversation are attached under the parent's
// Conversations tree (with spawn/collect anchors) rather than duplicated as orphan trials.
func loadAGYBrainDir(dir string, transcriptFiles []string, datasetID string, sourceKind ir.SourceKind, label string) (*ir.DatasetBundle, error) {
	// Parse all transcript files concurrently in a single pass.
	parsed := make([]*agyParsedConv, len(transcriptFiles))
	if len(transcriptFiles) <= 1 {
		for i, fp := range transcriptFiles {
			if p, err := parseAGYRawConv(fp); err == nil {
				parsed[i] = p
			}
		}
	} else {
		workers := runtime.GOMAXPROCS(0)
		if workers < 2 {
			workers = 2
		}
		if workers > len(transcriptFiles) {
			workers = len(transcriptFiles)
		}
		var nextIdx atomic.Int64
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for {
					idx := int(nextIdx.Add(1) - 1)
					if idx >= len(transcriptFiles) {
						return
					}
					if p, err := parseAGYRawConv(transcriptFiles[idx]); err == nil {
						parsed[idx] = p
					}
				}
			}()
		}
		wg.Wait()
	}

	bySession := make(map[string]*agyParsedConv, len(parsed))
	for _, p := range parsed {
		if p != nil && p.sessionID != "" {
			bySession[p.sessionID] = p
		}
	}

	// Identify child subagents that belong to a parent present in this directory.
	isChild := map[string]bool{}
	for _, p := range parsed {
		if p == nil {
			continue
		}
		for _, sp := range p.spawns {
			if sp.subSessionID != "" && sp.subSessionID != p.sessionID {
				if _, exists := bySession[sp.subSessionID]; exists {
					isChild[sp.subSessionID] = true
				}
			}
		}
	}

	trials := make([]*ir.TrialRecord, 0, len(parsed))
	for _, p := range parsed {
		if p == nil || isChild[p.sessionID] {
			continue
		}
		tr := assembleAGYTrial(p, bySession, datasetID, "default")
		if rel, err := filepath.Rel(dir, p.actualPath); err == nil && rel != "" {
			tr.IR.Summary.SourcePath = rel
		}
		tr.IR.Summary.DatasetID = datasetID
		trials = append(trials, tr)
	}

	job := ir.JobSummary{
		ID:         "default",
		DatasetID:  datasetID,
		Name:       label,
		Status:     "completed",
		CreatedAt:  time.Now().UTC(),
		TrialCount: len(trials),
	}
	for _, tr := range trials {
		if tr.IR.Summary.DisplayStatus == ir.StatusPassed {
			job.PassedCount++
		} else if tr.IR.Summary.DisplayStatus == ir.StatusFailed || tr.IR.Summary.DisplayStatus == ir.StatusAbandoned {
			job.FailedCount++
		}
	}

	bundle := &ir.DatasetBundle{
		Summary: ir.DatasetSummary{
			ID:         datasetID,
			Label:      label,
			SourcePath: dir,
			SourceKind: sourceKind,
			Format:     ir.FormatAntigravity,
			LoadedAt:   time.Now().UTC(),
		},
		Jobs:   []ir.JobSummary{job},
		Trials: trials,
		Tree:   buildFileTree(label, trials),
	}
	finalizeDatasetSummary(bundle)
	return bundle, nil
}

type agySubagentSpawn struct {
	subSessionID  string
	role          string
	spawnMsgRef   string
	collectMsgRef string
	astSegIdx     int
	astMsgIdx     int
	callID        string
}

type agyParsedConv struct {
	actualPath      string
	brainRoot       string
	sessionID       string
	conv            ir.Conversation
	rawSpans        []ir.RawTelemetryEvent
	rawRecords      []json.RawMessage
	firstTS         *time.Time
	lastTS          *time.Time
	turns           int
	totalIn         int
	totalOut        int
	totalCached     int
	toolCalls       int
	toolErrors      int
	modelName       string
	firstUserPrompt string
	spawns          []*agySubagentSpawn
}

// parseAGYFile parses an Antigravity transcript.jsonl (or transcript_full.jsonl) into a single TrialRecord,
// automatically attaching any sibling subagent conversations found under the same brain root.
func parseAGYFile(path, datasetID, jobID string) (*ir.TrialRecord, error) {
	root, err := parseAGYRawConv(path)
	if err != nil {
		return nil, err
	}
	return assembleAGYTrial(root, nil, datasetID, jobID), nil
}

func parseAGYRawConv(path string) (*agyParsedConv, error) {
	actualPath := path
	// Prefer sibling transcript_full.jsonl when opening compact transcript.jsonl.
	if filepath.Base(path) == "transcript.jsonl" {
		fullCand := filepath.Join(filepath.Dir(path), "transcript_full.jsonl")
		if info, err := os.Stat(fullCand); err == nil && !info.IsDir() && info.Size() > 0 {
			actualPath = fullCand
		}
	}

	f, err := os.Open(actualPath)
	if err != nil {
		if actualPath != path {
			actualPath = path
			f, err = os.Open(path)
		}
		if err != nil {
			return nil, err
		}
	}
	entries, readErr := readJSONLines(f)
	f.Close()
	if (readErr != nil || len(entries) == 0) && actualPath != path {
		actualPath = path
		f2, err2 := os.Open(path)
		if err2 != nil {
			return nil, err2
		}
		entries, readErr = readJSONLines(f2)
		f2.Close()
	}
	if readErr != nil {
		return nil, readErr
	}

	baseDir := filepath.Dir(actualPath)
	sessionID := deriveAGYSessionID(actualPath)
	brainRoot := deriveAGYBrainRoot(actualPath)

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

	type pendingCall struct {
		callID    string
		toolName  string
		astSegIdx int
		astMsgIdx int
	}
	var pending []pendingCall
	var spawns []*agySubagentSpawn
	spawnBySubID := map[string]*agySubagentSpawn{}

	var rawSpans []ir.RawTelemetryEvent
	rawRecords := make([]json.RawMessage, 0, len(entries))
	var firstTS, lastTS, prevTS *time.Time
	var turns, totalIn, totalOut, totalCached, toolCalls, toolErrors int
	modelName := ""
	sysPrompt := ""
	firstUserPrompt := ""

	appendMsg := func(msg ir.Message, entry jsonlEntry, ts *time.Time) *ir.Message {
		seg := &conv.Segments[len(conv.Segments)-1]
		msg.ConvID = "main"
		msg.SegIdx = seg.Index
		msg.MsgIdx = len(seg.Messages)
		msg.Ref = fmt.Sprintf("m/%d/%d", seg.Index, msg.MsgIdx)
		if msg.Seq == 0 {
			msg.Seq = int64(entry.Line)
		}
		msg.TS = ts
		msg.RawRef = &ir.RawRef{
			File:   actualPath,
			Line:   entry.Line,
			Offset: entry.Offset,
			Length: entry.Length,
			Seq:    msg.Seq,
		}
		if msg.DurationMS == 0 && ts != nil && prevTS != nil {
			dur := ts.Sub(*prevTS).Milliseconds()
			if dur > 0 && dur < 300_000 {
				msg.DurationMS = dur
				msg.DurationEstimated = true
			}
		}
		if msg.Summary == "" {
			msg.Summary = summarizeMessage(&msg)
		}
		seg.Messages = append(seg.Messages, msg)
		if ts != nil {
			cp := *ts
			prevTS = &cp
		}
		return &seg.Messages[len(seg.Messages)-1]
	}

	for _, e := range entries {
		rawRecords = append(rawRecords, json.RawMessage(e.Raw))
		ts := parseTime(asString(e.Obj["created_at"]))
		if ts == nil {
			ts = parseTime(asString(e.Obj["timestamp"]))
		}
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

		stepIdx := asInt(e.Obj["step_index"])
		seq := int64(stepIdx + 1)
		if _, hasStep := e.Obj["step_index"]; !hasStep {
			seq = int64(e.Line)
		}
		stepType := strings.ToUpper(asString(e.Obj["type"]))
		source := strings.ToUpper(asString(e.Obj["source"]))
		content := asString(e.Obj["content"])
		errStr := asString(e.Obj["error"])
		statusStr := strings.ToUpper(asString(e.Obj["status"]))

		switch stepType {
		case "SYSTEM_MESSAGE":
			blocks := []ir.ContentBlock{}
			if content != "" {
				blocks = append(blocks, ir.ContentBlock{Type: "text", Text: content})
				if sysPrompt == "" {
					sysPrompt = content
				}
			}
			blocks = append(blocks, extractAGYMediaBlocks(e.Obj, baseDir)...)
			if len(blocks) == 0 {
				continue
			}
			savedSys := appendMsg(ir.Message{
				Seq:          seq,
				Turn:         turns,
				Role:         "system",
				ProtocolRole: strings.ToLower(source),
				Blocks:       blocks,
			}, e, ts)
			if content != "" && len(spawnBySubID) > 0 {
				if m := reAGYSystemSender.FindStringSubmatch(content); len(m) == 2 {
					if sp, ok := spawnBySubID[m[1]]; ok && sp.collectMsgRef == "" {
						sp.collectMsgRef = savedSys.Ref
					}
				}
			}

		case "USER_INPUT":
			pending = nil
			reqText := extractAGYUserRequest(content)
			if firstUserPrompt == "" {
				firstUserPrompt = firstNonEmpty(reqText, content)
			}
			blocks := []ir.ContentBlock{}
			if content != "" {
				blocks = append(blocks, ir.ContentBlock{Type: "text", Text: content})
			}
			blocks = append(blocks, extractAGYMediaBlocks(e.Obj, baseDir)...)
			if len(blocks) == 0 {
				continue
			}
			summary := ""
			if reqText != "" {
				summary = truncateText(reqText, 140)
			}
			appendMsg(ir.Message{
				Seq:          seq,
				Turn:         turns,
				Role:         "user",
				ProtocolRole: strings.ToLower(source),
				Summary:      summary,
				Blocks:       blocks,
			}, e, ts)

		case "CHECKPOINT":
			pending = nil
			rawIn := asInt(e.Obj["input_tokens"])
			cached := asInt(e.Obj["cache_read_tokens"])
			out := asInt(e.Obj["output_tokens"])
			if rawIn > 0 || cached > 0 || out > 0 {
				totalIn += rawIn + cached
				totalCached += cached
				totalOut += out
			}
			curSeg := &conv.Segments[len(conv.Segments)-1]
			if len(curSeg.Messages) > 0 {
				conv.Segments = append(conv.Segments, ir.Segment{
					Index:             len(conv.Segments),
					BoundaryKind:      ir.BoundaryCompaction,
					BoundaryReason:    "Antigravity context compaction checkpoint",
					CompactionSummary: content,
				})
			} else if content != "" {
				appendMsg(ir.Message{
					Seq:        seq,
					Turn:       turns,
					Role:       "system",
					IsInjected: true,
					Blocks:     []ir.ContentBlock{{Type: "text", Text: content}},
				}, e, ts)
			}

		case "PLANNER_RESPONSE":
			pending = nil
			turns++
			if m := asString(e.Obj["model"]); m != "" {
				modelName = m
			}

			var blocks []ir.ContentBlock
			if thinking := asString(e.Obj["thinking"]); thinking != "" {
				blocks = append(blocks, ir.ContentBlock{Type: "thinking", Text: thinking})
			}
			if content != "" {
				blocks = append(blocks, ir.ContentBlock{Type: "text", Text: content})
			} else if errStr != "" {
				blocks = append(blocks, ir.ContentBlock{Type: "text", Text: "Error: " + errStr})
			}
			blocks = append(blocks, extractAGYMediaBlocks(e.Obj, baseDir)...)

			var calledTools []string
			rawToolCalls := asSlice(e.Obj["tool_calls"])
			segIdx := conv.Segments[len(conv.Segments)-1].Index
			msgIdx := len(conv.Segments[len(conv.Segments)-1].Messages)
			for tcIdx, tcRaw := range rawToolCalls {
				tc := asMap(tcRaw)
				if tc == nil {
					continue
				}
				name := firstNonEmpty(asString(tc["name"]), asString(tc["function_name"]), "tool")
				callID := firstNonEmpty(asString(tc["id"]), asString(tc["tool_call_id"]), fmt.Sprintf("agy_s%d_t%d", stepIdx, tcIdx))
				toolInput, toolInputRaw := parseAGYToolArgs(name, tc["args"])
				if toolInput == nil && tc["arguments"] != nil {
					toolInput, toolInputRaw = parseAGYToolArgs(name, tc["arguments"])
				}
				blocks = append(blocks, ir.ContentBlock{
					Type:         "tool_use",
					ToolCallID:   callID,
					ToolName:     name,
					ToolInput:    toolInput,
					ToolInputRaw: toolInputRaw,
				})
				calledTools = append(calledTools, name)
				pending = append(pending, pendingCall{
					callID:    callID,
					toolName:  name,
					astSegIdx: segIdx,
					astMsgIdx: msgIdx,
				})
				toolCalls++
			}
			if len(blocks) == 0 {
				continue
			}

			rawIn := asInt(e.Obj["input_tokens"])
			cached := asInt(e.Obj["cache_read_tokens"])
			out := asInt(e.Obj["output_tokens"])
			turnIn := rawIn + cached
			var usage *ir.MessageUsage
			if turnIn > 0 || out > 0 || cached > 0 {
				totalIn += turnIn
				totalCached += cached
				totalOut += out
				usage = &ir.MessageUsage{
					InputTokens:  turnIn,
					OutputTokens: out,
					CachedTokens: cached,
					Currency:     "USD",
				}
			}

			msg := appendMsg(ir.Message{
				Seq:          seq,
				Turn:         turns,
				Role:         "assistant",
				ProtocolRole: "model",
				Model:        modelName,
				Usage:        usage,
				Blocks:       blocks,
			}, e, ts)

			rawTS := time.Time{}
			if ts != nil {
				rawTS = *ts
			}
			ev := ir.RawTelemetryEvent{
				Stream:      "llm",
				Seq:         msg.Seq,
				TS:          rawTS,
				Turn:        turns,
				MsgRef:      msg.Ref,
				ConvID:      "main",
				Label:       fmt.Sprintf("Turn %d (%s)", turns, firstNonEmpty(modelName, "antigravity")),
				Model:       modelName,
				DurationMS:  msg.DurationMS,
				IsEstimated: msg.DurationEstimated,
				IsError:     statusStr == "ERROR" || errStr != "",
				Tools:       calledTools,
				Error:       errStr,
			}
			if usage != nil {
				ev.InputTokens = usage.InputTokens
				ev.OutputTokens = usage.OutputTokens
				ev.CachedTokens = usage.CachedTokens
			}
			rawSpans = append(rawSpans, ev)

		case "ERROR_MESSAGE":
			txt := firstNonEmpty(content, errStr)
			if txt == "" {
				continue
			}
			appendMsg(ir.Message{
				Seq:          seq,
				Turn:         turns,
				Role:         "system",
				ProtocolRole: "error",
				IsInjected:   true,
				Blocks:       []ir.ContentBlock{{Type: "text", Text: txt}},
			}, e, ts)

		default:
			// GENERIC and any tool result step types in AGY.
			var callID, toolName string
			astSegIdx, astMsgIdx := -1, -1
			if len(pending) > 0 {
				pc := pending[0]
				pending = pending[1:]
				callID = pc.callID
				toolName = pc.toolName
				astSegIdx = pc.astSegIdx
				astMsgIdx = pc.astMsgIdx
			} else {
				callID = firstNonEmpty(asString(e.Obj["tool_call_id"]), fmt.Sprintf("agy_s%d", stepIdx))
				toolName = firstNonEmpty(asString(e.Obj["tool_name"]), "tool")
			}

			createdTS, completedTS, observedDurMS, hasObservedDur := parseAGYToolTimestamps(content)
			if completedTS != nil {
				if lastTS == nil || completedTS.After(*lastTS) {
					cp := *completedTS
					lastTS = &cp
				}
			}

			var exitCodePtr *int
			isErr := statusStr == "ERROR" || errStr != ""
			if m := reAGYExitCode.FindStringSubmatch(content); len(m) == 2 {
				var code int
				if _, scanErr := fmt.Sscanf(m[1], "%d", &code); scanErr == nil {
					exitCodePtr = &code
					if code != 0 {
						isErr = true
					}
				}
			}
			if !isErr && strings.Contains(content, "Encountered error in step execution:") {
				isErr = true
			}
			if isErr {
				toolErrors++
			}

			resultText := content
			if resultText == "" && errStr != "" {
				resultText = errStr
			}

			blocks := []ir.ContentBlock{{
				Type:       "tool_result",
				ToolCallID: callID,
				ToolName:   toolName,
				Content:    resultText,
				IsError:    isErr,
			}}
			blocks = append(blocks, extractAGYMediaBlocks(e.Obj, baseDir)...)

			msg := ir.Message{
				Seq:          seq,
				Turn:         turns,
				Role:         "tool",
				ProtocolRole: strings.ToLower(stepType),
				Blocks:       blocks,
			}
			if hasObservedDur {
				msg.DurationMS = observedDurMS
				msg.DurationEstimated = false
			}
			saved := appendMsg(msg, e, firstNonNilTime(createdTS, ts))
			if completedTS != nil {
				cp := *completedTS
				prevTS = &cp
			}

			// Detect invoke_subagent spawn result ("Created the following subagent: { conversationId: ... }").
			if (strings.EqualFold(toolName, "invoke_subagent") || strings.Contains(resultText, "Created the following subagent:")) &&
				strings.Contains(resultText, "conversationId") {
				if m := reAGYSubagentConvID.FindStringSubmatch(resultText); len(m) == 2 {
					subSID := m[1]
					if subSID != "" && subSID != sessionID {
						role := ""
						spawnRef := saved.Ref
						if astSegIdx >= 0 && astSegIdx < len(conv.Segments) &&
							astMsgIdx >= 0 && astMsgIdx < len(conv.Segments[astSegIdx].Messages) {
							astMsg := &conv.Segments[astSegIdx].Messages[astMsgIdx]
							spawnRef = astMsg.Ref
							for _, b := range astMsg.Blocks {
								if b.Type == "tool_use" && b.ToolCallID == callID {
									if tm := asMap(b.ToolInput); tm != nil {
										role = firstNonEmpty(asString(tm["Role"]), asString(tm["role"]), asString(tm["TypeName"]))
									}
									break
								}
							}
						}
						if _, dup := spawnBySubID[subSID]; !dup {
							sp := &agySubagentSpawn{
								subSessionID: subSID,
								role:         role,
								spawnMsgRef:  spawnRef,
								astSegIdx:    astSegIdx,
								astMsgIdx:    astMsgIdx,
								callID:       callID,
							}
							spawns = append(spawns, sp)
							spawnBySubID[subSID] = sp
						}
					}
				}
			}

			durMS := saved.DurationMS
			isEst := !hasObservedDur
			if hasObservedDur || durMS > 0 {
				spanTS := time.Time{}
				if createdTS != nil {
					spanTS = *createdTS
				} else if ts != nil {
					spanTS = *ts
				}
				targetRef := saved.Ref
				if astSegIdx >= 0 && astSegIdx < len(conv.Segments) &&
					astMsgIdx >= 0 && astMsgIdx < len(conv.Segments[astSegIdx].Messages) {
					astMsg := &conv.Segments[astSegIdx].Messages[astMsgIdx]
					targetRef = astMsg.Ref
					tsCopy := spanTS
					astMsg.LinkedSpans = append(astMsg.LinkedSpans, ir.LinkedSpan{
						Stream:      "tool",
						Seq:         saved.Seq,
						TS:          &tsCopy,
						DurationMS:  durMS,
						IsEstimated: isEst,
						Synthetic:   isEst,
						Cmd:         toolName,
						ExitCode:    exitCodePtr,
					})
				}
				rawSpans = append(rawSpans, ir.RawTelemetryEvent{
					Stream:      "tool",
					Seq:         saved.Seq,
					TS:          spanTS,
					Turn:        turns,
					MsgRef:      targetRef,
					ConvID:      "main",
					Label:       toolName,
					DurationMS:  durMS,
					IsError:     isErr,
					IsEstimated: isEst,
					ExitCode:    exitCodePtr,
					Cmd:         toolName,
				})
			}
		}
	}

	totalMessages := 0
	for _, seg := range conv.Segments {
		totalMessages += len(seg.Messages)
	}
	conv.MessageCount = totalMessages
	conv.SystemPrompt = sysPrompt

	return &agyParsedConv{
		actualPath:      actualPath,
		brainRoot:       brainRoot,
		sessionID:       sessionID,
		conv:            conv,
		rawSpans:        rawSpans,
		rawRecords:      rawRecords,
		firstTS:         firstTS,
		lastTS:          lastTS,
		turns:           turns,
		totalIn:         totalIn,
		totalOut:        totalOut,
		totalCached:     totalCached,
		toolCalls:       toolCalls,
		toolErrors:      toolErrors,
		modelName:       modelName,
		firstUserPrompt: firstUserPrompt,
		spawns:          spawns,
	}, nil
}

func assembleAGYTrial(root *agyParsedConv, preloaded map[string]*agyParsedConv, datasetID, jobID string) *ir.TrialRecord {
	convs := []ir.Conversation{root.conv}
	rawSpans := append([]ir.RawTelemetryEvent(nil), root.rawSpans...)

	turns := root.turns
	totalMessages := root.conv.MessageCount
	totalIn := root.totalIn
	totalOut := root.totalOut
	totalCached := root.totalCached
	toolCalls := root.toolCalls
	toolErrors := root.toolErrors
	firstTS := root.firstTS
	lastTS := root.lastTS
	modelName := root.modelName

	visited := map[string]bool{root.sessionID: true}
	subCounter := 0

	var attachChildren func(parent *agyParsedConv, parentConvIdx int, parentConvID string, depth int)
	attachChildren = func(parent *agyParsedConv, parentConvIdx int, parentConvID string, depth int) {
		if depth > 3 || len(parent.spawns) == 0 {
			return
		}
		for _, sp := range parent.spawns {
			if sp.subSessionID == "" || visited[sp.subSessionID] {
				continue
			}
			var child *agyParsedConv
			if preloaded != nil {
				child = preloaded[sp.subSessionID]
			}
			if child == nil && parent.brainRoot != "" {
				if subPath := resolveAGYTranscriptPath(filepath.Join(parent.brainRoot, sp.subSessionID)); subPath != "" {
					if parsedChild, err := parseAGYRawConv(subPath); err == nil {
						child = parsedChild
					}
				}
			}
			if child == nil {
				continue
			}
			visited[sp.subSessionID] = true
			subCounter++
			subConvID := fmt.Sprintf("subagent-%d", subCounter)

			// Stamp subagent_id onto the parent's invoke_subagent tool_use block so UI jumps directly to this subagent.
			if sp.astSegIdx >= 0 && sp.astSegIdx < len(convs[parentConvIdx].Segments) &&
				sp.astMsgIdx >= 0 && sp.astMsgIdx < len(convs[parentConvIdx].Segments[sp.astSegIdx].Messages) {
				astMsg := &convs[parentConvIdx].Segments[sp.astSegIdx].Messages[sp.astMsgIdx]
				for bi := range astMsg.Blocks {
					if astMsg.Blocks[bi].Type == "tool_use" && astMsg.Blocks[bi].ToolCallID == sp.callID {
						if tm := asMap(astMsg.Blocks[bi].ToolInput); tm != nil {
							cloned := make(map[string]any, len(tm)+1)
							for k, v := range tm {
								cloned[k] = v
							}
							cloned["subagent_id"] = subConvID
							astMsg.Blocks[bi].ToolInput = cloned
						}
						break
					}
				}
			}

			subConv := cloneAGYConversation(child.conv, subConvID)
			subConv.IsMain = false
			subConv.ParentConvID = parentConvID
			subConv.AgentRole = firstNonEmpty(sp.role, "subagent")
			if sp.role != "" {
				subConv.Title = fmt.Sprintf("%s (%s)", sp.role, shortAGYID(sp.subSessionID))
			} else {
				subConv.Title = fmt.Sprintf("Subagent %d (%s)", subCounter, shortAGYID(sp.subSessionID))
			}
			subConv.SpawnMsgRef = sp.spawnMsgRef
			subConv.CollectMsgRef = sp.collectMsgRef

			childConvIdx := len(convs)
			convs = append(convs, subConv)

			for _, ev := range child.rawSpans {
				ev.ConvID = subConvID
				rawSpans = append(rawSpans, ev)
			}

			turns += child.turns
			totalMessages += subConv.MessageCount
			totalIn += child.totalIn
			totalOut += child.totalOut
			totalCached += child.totalCached
			toolCalls += child.toolCalls
			toolErrors += child.toolErrors
			if modelName == "" && child.modelName != "" {
				modelName = child.modelName
			}
			if child.firstTS != nil && (firstTS == nil || child.firstTS.Before(*firstTS)) {
				cp := *child.firstTS
				firstTS = &cp
			}
			if child.lastTS != nil && (lastTS == nil || child.lastTS.After(*lastTS)) {
				cp := *child.lastTS
				lastTS = &cp
			}

			attachChildren(child, childConvIdx, subConvID, depth+1)
		}
	}
	attachChildren(root, 0, "main", 0)

	wallMS := int64(0)
	if firstTS != nil && lastTS != nil {
		wallMS = lastTS.Sub(*firstTS).Milliseconds()
	}
	cacheHitRate := 0.0
	if totalIn > 0 {
		cacheHitRate = math.Round((float64(totalCached)/float64(totalIn))*10000) / 10000
	}

	axes := map[string]string{
		"harness": "antigravity",
	}
	if modelName != "" {
		axes["model"] = modelName
	}

	baseName := root.sessionID
	displayName := buildReadableSessionName("", root.firstUserPrompt, baseName)

	trialIR := &ir.TrialIR{
		Summary: ir.TrialSummary{
			ID:            sanitizeID(root.sessionID),
			DatasetID:     datasetID,
			JobID:         jobID,
			TaskID:        baseName,
			Name:          displayName,
			GroupKey:      "antigravity",
			SourcePath:    root.actualPath,
			Format:        ir.FormatAntigravity,
			Axes:          axes,
			DisplayStatus: ir.StatusUnknown,
			Metrics: ir.TrialMetrics{
				Turns:        turns,
				MessageCount: totalMessages,
				InputTokens:  totalIn,
				OutputTokens: totalOut,
				CachedTokens: totalCached,
				CacheHitRate: cacheHitRate,
				Currency:     "USD",
				WallMS:       wallMS,
				ToolCalls:    toolCalls,
				ToolErrors:   toolErrors,
			},
			StartedAt:  firstTS,
			FinishedAt: lastTS,
		},
		Outcome:       ir.Outcome{DisplayStatus: ir.StatusUnknown},
		Conversations: convs,
		Tools:         []ir.ToolDecl{},
		Diagnostics:   []ir.Diagnostic{},
	}
	buildToolStats(trialIR)

	return &ir.TrialRecord{
		IR:         trialIR,
		RawSpans:   rawSpans,
		RawRecords: root.rawRecords,
		RawFile:    root.actualPath,
	}
}

func cloneAGYConversation(src ir.Conversation, newConvID string) ir.Conversation {
	cp := src
	cp.ID = newConvID
	cp.Segments = make([]ir.Segment, len(src.Segments))
	for si, seg := range src.Segments {
		segCopy := seg
		segCopy.Messages = make([]ir.Message, len(seg.Messages))
		for mi, m := range seg.Messages {
			mCopy := m
			mCopy.ConvID = newConvID
			segCopy.Messages[mi] = mCopy
		}
		cp.Segments[si] = segCopy
	}
	return cp
}

func shortAGYID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func deriveAGYBrainRoot(p string) string {
	clean := filepath.Clean(p)
	dir := filepath.Dir(clean)
	if filepath.Base(dir) == "logs" {
		parent := filepath.Dir(dir)
		if filepath.Base(parent) == ".system_generated" {
			convDir := filepath.Dir(parent)
			return filepath.Dir(convDir)
		}
	}
	return ""
}

func deriveAGYSessionID(p string) string {
	clean := filepath.Clean(p)
	// Match <conv-id>/.system_generated/logs/transcript*.jsonl
	dir := filepath.Dir(clean)
	if filepath.Base(dir) == "logs" {
		parent := filepath.Dir(dir)
		if filepath.Base(parent) == ".system_generated" {
			convDir := filepath.Dir(parent)
			if id := filepath.Base(convDir); id != "" && id != "." && id != "/" {
				return id
			}
		}
	}
	return strings.TrimSuffix(filepath.Base(clean), filepath.Ext(clean))
}

func extractAGYUserRequest(content string) string {
	if m := reAGYUserRequest.FindStringSubmatch(content); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func parseAGYToolTimestamps(content string) (created, completed *time.Time, durMS int64, ok bool) {
	if m := reAGYCreatedAt.FindStringSubmatch(content); len(m) == 2 {
		created = parseTime(m[1])
	}
	if m := reAGYCompletedAt.FindStringSubmatch(content); len(m) == 2 {
		completed = parseTime(m[1])
	}
	if created != nil && completed != nil {
		d := completed.Sub(*created).Milliseconds()
		if d < 0 {
			d = 0
		}
		return created, completed, d, true
	}
	return created, completed, 0, false
}

// parseAGYToolArgs unwraps AGY's JSON-encoded string values inside tool_calls[].args
// (e.g. {"Path": "\"/workspace/a.go\"", "StartLine": "1"}) into native structured values.
func parseAGYToolArgs(toolName string, raw any) (any, string) {
	if raw == nil {
		return nil, ""
	}
	if s, ok := raw.(string); ok {
		return parseToolInputWithRaw(toolName, s)
	}
	if m, ok := raw.(map[string]any); ok {
		decoded := make(map[string]any, len(m))
		for k, v := range m {
			if vs, ok := v.(string); ok {
				trimmed := strings.TrimSpace(vs)
				if trimmed != "" {
					var inner any
					if err := json.Unmarshal([]byte(trimmed), &inner); err == nil {
						decoded[k] = inner
						continue
					}
				}
			}
			decoded[k] = v
		}
		return normalizeToolInputWithRaw(toolName, decoded)
	}
	return normalizeToolInputWithRaw(toolName, raw)
}

func extractAGYMediaBlocks(obj map[string]any, baseDir string) []ir.ContentBlock {
	var blocks []ir.ContentBlock
	for _, key := range []string{"media", "images"} {
		for _, item := range asSlice(obj[key]) {
			m := asMap(item)
			if m == nil {
				continue
			}
			mime := firstNonEmpty(asString(m["mime_type"]), asString(m["media_type"]), asString(m["mime"]))
			uri := firstNonEmpty(asString(m["uri"]), asString(m["url"]), asString(m["path"]))
			dataStr := asString(m["data"])
			var dataBytes int64

			if dataStr != "" && uri == "" {
				if mime == "" {
					mime = "image/png"
				}
				uri = "data:" + mime + ";base64," + dataStr
				dataBytes = int64(len(dataStr) * 3 / 4)
			} else if uri != "" {
				if strings.HasPrefix(uri, "data:") {
					dm, db := parseDataURLMeta(uri)
					if mime == "" {
						mime = dm
					}
					dataBytes = db
				} else if inlined, resolvedMT, sz, ok := inlineLocalImageIfSafe(baseDir, uri, mime); ok {
					uri = inlined
					mime = resolvedMT
					dataBytes = sz
				}
			}
			if mime == "" && uri == "" {
				continue
			}
			if mime == "" {
				mime = inferImageMediaType(uri)
			}
			blocks = append(blocks, ir.ContentBlock{
				Type:      "image_ref",
				MediaType: mime,
				URL:       uri,
				DataBytes: dataBytes,
			})
		}
	}
	return blocks
}

func firstNonNilTime(ts ...*time.Time) *time.Time {
	for _, t := range ts {
		if t != nil {
			return t
		}
	}
	return nil
}

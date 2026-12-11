package adapter

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/prismtraj/prismtraj/internal/ir"
)

type jsonlEntry struct {
	Line   int
	Offset int64
	Length int64
	Raw    []byte
	Obj    map[string]any
}

type rawJSONLEntry struct {
	Line   int
	Offset int64
	Length int64
	Raw    json.RawMessage
}

// readJSONLines streams arbitrarily long JSONL lines without hitting bufio.Scanner limits.
func readJSONLines(r io.Reader) ([]jsonlEntry, error) {
	br := bufio.NewReaderSize(r, 256*1024)
	var entries []jsonlEntry
	var offset int64
	lineNum := 0

	for {
		raw, readErr := br.ReadBytes('\n')
		lineLen := int64(len(raw))
		if lineLen > 0 {
			lineNum++
			trimmed := bytes.TrimSpace(raw)
			if len(trimmed) > 0 {
				var obj map[string]any
				if err := json.Unmarshal(trimmed, &obj); err == nil && obj != nil {
					entries = append(entries, jsonlEntry{
						Line:   lineNum,
						Offset: offset,
						Length: int64(len(trimmed)),
						Raw:    trimmed,
						Obj:    obj,
					})
				}
			}
			offset += lineLen
		}
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			return entries, readErr
		}
	}
	return entries, nil
}

// readJSONLinesRaw splits arbitrarily long JSONL lines without unmarshaling into map[string]any.
// Callers decode e.Raw directly into target structs so each line is unmarshaled only once.
func readJSONLinesRaw(r io.Reader) ([]rawJSONLEntry, error) {
	br := bufio.NewReaderSize(r, 256*1024)
	var entries []rawJSONLEntry
	var offset int64
	lineNum := 0

	for {
		raw, readErr := br.ReadBytes('\n')
		lineLen := int64(len(raw))
		if lineLen > 0 {
			lineNum++
			trimmed := bytes.TrimSpace(raw)
			if len(trimmed) > 0 {
				entries = append(entries, rawJSONLEntry{
					Line:   lineNum,
					Offset: offset,
					Length: int64(len(trimmed)),
					Raw:    json.RawMessage(trimmed),
				})
			}
			offset += lineLen
		}
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			return entries, readErr
		}
	}
	return entries, nil
}

func shortHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:6])
}

func makeDatasetID(path string) string {
	base := sanitizeID(filepath.Base(path))
	if base == "" {
		base = "dataset"
	}
	return fmt.Sprintf("ds_%s_%s", base, shortHash(path))
}

func sanitizeID(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == '.' || r == ' ' || r == '/' {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if len(out) > 48 {
		out = out[:48]
	}
	return out
}

func asString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		if math.Trunc(x) == x {
			return fmt.Sprintf("%.0f", x)
		}
		return fmt.Sprintf("%g", x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func asInt(v any) int {
	n, _ := asInt64(v)
	return int(n)
}

func asInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case int:
		return int64(x), true
	case int64:
		return x, true
	case float64:
		return int64(x), true
	case json.Number:
		n, err := x.Int64()
		return n, err == nil
	default:
		return 0, false
	}
}

func asFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case json.Number:
		f, _ := x.Float64()
		return f
	default:
		return 0
	}
}

func asBool(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func parseTime(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.999999999",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			u := t.UTC()
			return &u
		}
	}
	return nil
}

func truncateText(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", " "), "\n", " "))
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

func parseToolArguments(raw string) any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
		return parsed
	}
	return raw
}

// parseToolInputWithRaw parses rawArgs JSON into a structured ToolInput value and omits
// duplicate ToolInputRaw when JSON parsing succeeds into a non-nil value and the tool is
// not apply_patch. Malformed JSON, nil values, and apply_patch preserve ToolInputRaw.
func parseToolInputWithRaw(toolName, rawArgs string) (any, string) {
	trimmed := strings.TrimSpace(rawArgs)
	if trimmed == "" {
		return nil, ""
	}
	var parsed any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
		if parsed != nil && !strings.EqualFold(toolName, "apply_patch") {
			return parsed, ""
		}
		return parsed, rawArgs
	}
	return trimmed, rawArgs
}

// normalizeToolInputWithRaw handles already-parsed tool input values (e.g. Anthropic blocks)
// without re-marshaling a duplicate ToolInputRaw unless toolName is apply_patch.
func normalizeToolInputWithRaw(toolName string, input any) (any, string) {
	if input == nil {
		return nil, ""
	}
	if strings.EqualFold(toolName, "apply_patch") {
		if s, ok := input.(string); ok {
			return input, s
		}
		if b, err := json.Marshal(input); err == nil {
			return input, string(b)
		}
	}
	return input, ""
}

func summarizeMessage(m *ir.Message) string {
	var textParts []string
	var toolNames []string
	var resultCount int
	var errorResults int
	var hasThinking bool

	for _, b := range m.Blocks {
		switch b.Type {
		case "text":
			if t := strings.TrimSpace(b.Text); t != "" {
				textParts = append(textParts, t)
			}
		case "thinking":
			if strings.TrimSpace(b.Text) != "" {
				hasThinking = true
			}
		case "tool_use":
			if b.ToolName != "" {
				toolNames = append(toolNames, b.ToolName)
			}
		case "tool_result":
			resultCount++
			if b.IsError {
				errorResults++
			}
			if len(textParts) == 0 && strings.TrimSpace(b.Content) != "" {
				textParts = append(textParts, b.Content)
			}
		case "tools_delta":
			if len(b.ToolsAdded) > 0 || len(b.ToolsRemoved) > 0 {
				textParts = append(textParts, fmt.Sprintf("Tools +%d / -%d", len(b.ToolsAdded), len(b.ToolsRemoved)))
			}
		}
	}

	if len(textParts) > 0 {
		return truncateText(strings.Join(textParts, " "), 140)
	}
	if len(toolNames) > 0 {
		shown := toolNames
		suffix := ""
		if len(shown) > 3 {
			suffix = fmt.Sprintf(" +%d", len(shown)-3)
			shown = shown[:3]
		}
		return "→ " + strings.Join(shown, ", ") + suffix
	}
	if resultCount > 0 {
		if errorResults > 0 {
			return fmt.Sprintf("← %d tool result(s) (%d error)", resultCount, errorResults)
		}
		return fmt.Sprintf("← %d tool result(s)", resultCount)
	}
	if hasThinking {
		return "(thinking)"
	}
	if m.Role == "system" {
		return "System prompt"
	}
	return fmt.Sprintf("[%s]", m.Role)
}

var reWallTimeSec = regexp.MustCompile(`(?i)\bWall time:\s*([0-9]+(?:\.[0-9]+)?)\s*seconds\b`)

// extractObservedToolResultDurationMS parses explicit measured durations reported directly
// inside a tool_result payload (e.g., Codex CLI "Wall time: 0.1234 seconds" or JSON duration_ms).
func extractObservedToolResultDurationMS(content string) (int64, bool) {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return 0, false
	}
	if m := reWallTimeSec.FindStringSubmatch(trimmed); len(m) == 2 {
		if sec, err := strconv.ParseFloat(m[1], 64); err == nil && sec >= 0 {
			ms := int64(math.Round(sec * 1000))
			if ms == 0 && sec > 0 {
				ms = 1
			}
			return ms, true
		}
	}
	if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
		var obj map[string]any
		if json.Unmarshal([]byte(trimmed), &obj) == nil {
			for _, k := range []string{"duration_ms", "elapsed_ms", "wall_time_ms"} {
				if v, ok := obj[k]; ok {
					ms := int64(math.Round(asFloat(v)))
					if ms >= 0 {
						return ms, true
					}
				}
			}
		}
	}
	return 0, false
}

type timeInterval struct {
	start time.Time
	end   time.Time
}

// subtractIntervals computes the net milliseconds of [start, end] not covered by any busy interval.
func subtractIntervals(start, end time.Time, busy []timeInterval) int64 {
	total := end.Sub(start).Milliseconds()
	if total <= 0 {
		return 0
	}
	var clipped []timeInterval
	for _, iv := range busy {
		if !iv.end.After(start) || !iv.start.Before(end) {
			continue
		}
		s, e := iv.start, iv.end
		if s.Before(start) {
			s = start
		}
		if e.After(end) {
			e = end
		}
		if e.After(s) {
			clipped = append(clipped, timeInterval{start: s, end: e})
		}
	}
	if len(clipped) == 0 {
		return total
	}
	sort.Slice(clipped, func(i, j int) bool {
		return clipped[i].start.Before(clipped[j].start)
	})
	var covered int64
	curS, curE := clipped[0].start, clipped[0].end
	for _, iv := range clipped[1:] {
		if !iv.start.After(curE) {
			if iv.end.After(curE) {
				curE = iv.end
			}
		} else {
			covered += curE.Sub(curS).Milliseconds()
			curS, curE = iv.start, iv.end
		}
	}
	covered += curE.Sub(curS).Milliseconds()
	net := total - covered
	if net < 0 {
		return 0
	}
	return net
}

// inferToolDurationsFromLLMGaps resolves tool execution timings cleanly in priority order:
//  1. Explicit tool_trace.jsonl spans (observed, never overridden or double-counted).
//  2. Explicit measured wall times embedded inside tool_result payloads (observed).
//  3. Net inter-turn gateway gap within the same conversation AFTER subtracting overlapping
//     concurrent subagent/auxiliary LLM spans and NetDock proxy spans (marked IsEstimated=true).
//     Multi-tool mixed turns are kept as whole-step timeline spans without dividing across tools.
func inferToolDurationsFromLLMGaps(rec *ir.TrialRecord) {
	if rec == nil || rec.IR == nil || len(rec.RawSpans) == 0 {
		return
	}

	var explicitTools []timeInterval
	var netIntervals []timeInterval
	llmByConv := map[string][]ir.RawTelemetryEvent{}
	llmIntervalsByConv := map[string][]timeInterval{}

	for _, ev := range rec.RawSpans {
		if ev.TS.IsZero() {
			continue
		}
		switch ev.Stream {
		case "tool":
			explicitTools = append(explicitTools, timeInterval{
				start: ev.TS,
				end:   ev.TS.Add(time.Duration(ev.DurationMS) * time.Millisecond),
			})
		case "net":
			netIntervals = append(netIntervals, timeInterval{
				start: ev.TS,
				end:   ev.TS.Add(time.Duration(ev.DurationMS) * time.Millisecond),
			})
		case "llm":
			cid := ev.ConvID
			if cid == "" {
				cid = "main"
			}
			llmByConv[cid] = append(llmByConv[cid], ev)
			reqStart := ev.TS
			if ev.QueuedMS > 0 {
				reqStart = reqStart.Add(-time.Duration(ev.QueuedMS) * time.Millisecond)
			}
			llmIntervalsByConv[cid] = append(llmIntervalsByConv[cid], timeInterval{
				start: reqStart,
				end:   ev.TS.Add(time.Duration(ev.DurationMS) * time.Millisecond),
			})
		}
	}

	hasExplicitToolOverlap := func(s, e time.Time) bool {
		sPad := s.Add(-200 * time.Millisecond)
		ePad := e.Add(200 * time.Millisecond)
		for _, iv := range explicitTools {
			if !iv.end.Before(sPad) && !iv.start.After(ePad) {
				return true
			}
		}
		return false
	}

	type msgLoc struct {
		convIdx int
		segIdx  int
		msgIdx  int
	}
	locByRef := map[string]msgLoc{}
	for ci := range rec.IR.Conversations {
		conv := &rec.IR.Conversations[ci]
		for si := range conv.Segments {
			seg := &conv.Segments[si]
			for mi := range seg.Messages {
				locByRef[conv.ID+":"+seg.Messages[mi].Ref] = msgLoc{ci, si, mi}
			}
		}
	}

	var addedSpans []ir.RawTelemetryEvent
	var syntheticSeq int64 = 100000

	for cid, events := range llmByConv {
		sort.SliceStable(events, func(i, j int) bool {
			if !events[i].TS.Equal(events[j].TS) {
				return events[i].TS.Before(events[j].TS)
			}
			return events[i].Seq < events[j].Seq
		})

		// Build busy list of OTHER conversations' LLM spans + NetDock spans so concurrent subagents
		// and network proxy durations are never double-counted as tool execution time.
		var externalBusy []timeInterval
		externalBusy = append(externalBusy, netIntervals...)
		for otherCID, ivs := range llmIntervalsByConv {
			if otherCID != cid {
				externalBusy = append(externalBusy, ivs...)
			}
		}

		for i := 0; i+1 < len(events); i++ {
			prev := events[i]
			next := events[i+1]
			if len(prev.Tools) == 0 {
				continue
			}

			prevEnd := prev.TS.Add(time.Duration(prev.DurationMS) * time.Millisecond)
			nextStart := next.TS
			if next.QueuedMS > 0 {
				nextStart = nextStart.Add(-time.Duration(next.QueuedMS) * time.Millisecond)
			}
			if !nextStart.After(prevEnd) {
				continue
			}
			if hasExplicitToolOverlap(prevEnd, nextStart) {
				continue
			}

			// Inspect subsequent tool_result messages for observed wall-time fields & error flags.
			type observedResult struct {
				toolName string
				durMS    int64
				isErr    bool
				msgPtr   *ir.Message
			}
			var toolMsgs []*ir.Message
			var observedResults []observedResult
			totalToolResults := 0
			anyErr := false

			if loc, ok := locByRef[cid+":"+prev.MsgRef]; ok {
				seg := &rec.IR.Conversations[loc.convIdx].Segments[loc.segIdx]
				for k := loc.msgIdx + 1; k < len(seg.Messages); k++ {
					nm := &seg.Messages[k]
					if nm.Role == "assistant" {
						break
					}
					if nm.Role == "tool" {
						toolMsgs = append(toolMsgs, nm)
						for _, b := range nm.Blocks {
							if b.Type != "tool_result" {
								continue
							}
							totalToolResults++
							if b.IsError {
								anyErr = true
							}
							if ms, ok := extractObservedToolResultDurationMS(b.Content); ok {
								tn := b.ToolName
								if tn == "" && len(prev.Tools) > 0 {
									tn = prev.Tools[0]
								}
								observedResults = append(observedResults, observedResult{
									toolName: tn,
									durMS:    ms,
									isErr:    b.IsError,
									msgPtr:   nm,
								})
							}
						}
					}
				}
			}

			// Priority 2: Every tool_result in this turn reported an explicit measured duration (e.g. Codex Wall time).
			if totalToolResults > 0 && len(observedResults) == totalToolResults {
				cursor := prevEnd
				var astMsg *ir.Message
				if loc, ok := locByRef[cid+":"+prev.MsgRef]; ok {
					astMsg = &rec.IR.Conversations[loc.convIdx].Segments[loc.segIdx].Messages[loc.msgIdx]
				}
				for _, or := range observedResults {
					syntheticSeq++
					tsCopy := cursor
					if or.msgPtr != nil && or.msgPtr.DurationMS == 0 && or.durMS > 0 {
						or.msgPtr.DurationMS = or.durMS
						or.msgPtr.DurationEstimated = false
					}
					addedSpans = append(addedSpans, ir.RawTelemetryEvent{
						Stream:      "tool",
						Seq:         syntheticSeq,
						TS:          tsCopy,
						Turn:        prev.Turn,
						MsgRef:      prev.MsgRef,
						ConvID:      cid,
						Label:       or.toolName,
						DurationMS:  or.durMS,
						IsError:     or.isErr,
						IsEstimated: false,
						Cmd:         or.toolName,
					})
					if astMsg != nil {
						astMsg.LinkedSpans = append(astMsg.LinkedSpans, ir.LinkedSpan{
							Stream:      "tool",
							Seq:         syntheticSeq,
							TS:          &tsCopy,
							DurationMS:  or.durMS,
							IsEstimated: false,
							Synthetic:   true,
							Cmd:         or.toolName,
						})
					}
					cursor = cursor.Add(time.Duration(or.durMS) * time.Millisecond)
				}
				continue
			}

			// Priority 3: Net inter-turn gap minus concurrent subagent LLM & NetDock intervals (marked estimated).
			netGapMS := subtractIntervals(prevEnd, nextStart, externalBusy)
			if netGapMS <= 0 {
				continue
			}

			// Annotate tool result message(s) with estimated step duration when single tool message follows.
			if len(toolMsgs) == 1 && toolMsgs[0].DurationMS == 0 {
				toolMsgs[0].DurationMS = netGapMS
				toolMsgs[0].DurationEstimated = true
			}

			toolCounts := map[string]int{}
			var toolOrder []string
			for _, tn := range prev.Tools {
				if tn == "" {
					tn = "tool"
				}
				if toolCounts[tn] == 0 {
					toolOrder = append(toolOrder, tn)
				}
				toolCounts[tn]++
			}
			var labelParts []string
			for _, tn := range toolOrder {
				if toolCounts[tn] > 1 {
					labelParts = append(labelParts, fmt.Sprintf("%s ×%d", tn, toolCounts[tn]))
				} else {
					labelParts = append(labelParts, tn)
				}
			}
			label := strings.Join(labelParts, " + ")

			syntheticSeq++
			addedSpans = append(addedSpans, ir.RawTelemetryEvent{
				Stream:      "tool",
				Seq:         syntheticSeq,
				TS:          prevEnd,
				Turn:        prev.Turn,
				MsgRef:      prev.MsgRef,
				ConvID:      cid,
				Label:       label,
				DurationMS:  netGapMS,
				IsError:     anyErr,
				IsEstimated: true,
				Cmd:         toolOrder[0],
			})

			// Only attribute estimated time back to a specific tool in ToolStats when all calls
			// in the turn are to the SAME tool type (never arbitrarily split across mixed tools!).
			if len(toolOrder) == 1 {
				if loc, ok := locByRef[cid+":"+prev.MsgRef]; ok {
					m := &rec.IR.Conversations[loc.convIdx].Segments[loc.segIdx].Messages[loc.msgIdx]
					tsCopy := prevEnd
					m.LinkedSpans = append(m.LinkedSpans, ir.LinkedSpan{
						Stream:      "tool",
						Seq:         syntheticSeq,
						TS:          &tsCopy,
						DurationMS:  netGapMS,
						IsEstimated: true,
						Synthetic:   true,
						Cmd:         toolOrder[0],
					})
				}
			}
		}
	}

	if len(addedSpans) > 0 {
		rec.RawSpans = append(rec.RawSpans, addedSpans...)
	}
}

// buildToolStats aggregates tool call counts, error rates, and linked timings across all conversations.
// Real tool_trace.jsonl spans (non-synthetic) are counted as individual invocations (including failed calls),
// while synthetic timing annotations from enrichToolTimings only contribute duration metrics.
func buildToolStats(tr *ir.TrialIR) {
	type acc struct {
		name         string
		llmCalls     int
		llmErrors    int
		spanCalls    int
		spanErrors   int
		spanTimeouts int
		timedTurns   int
		totalMS      int64
		coldStartMS  int64
		hasObserved  bool
		hasEstimate  bool
		refs         []string
		refSeen      map[string]bool
	}
	statsMap := map[string]*acc{}
	ensure := func(name string) *acc {
		if name == "" {
			name = "unknown"
		}
		a, ok := statsMap[name]
		if !ok {
			a = &acc{name: name, refSeen: map[string]bool{}}
			statsMap[name] = a
		}
		return a
	}

	// Track tool_call_id -> tool_name for attributing tool_result errors.
	callIDToName := map[string]string{}

	for _, conv := range tr.Conversations {
		for _, seg := range conv.Segments {
			for _, msg := range seg.Messages {
				msgToolCalls := map[string]int{}
				for _, b := range msg.Blocks {
					if b.Type == "tool_use" {
						name := b.ToolName
						if name == "" {
							name = "tool"
						}
						if b.ToolCallID != "" {
							callIDToName[b.ToolCallID] = name
						}
						a := ensure(name)
						a.llmCalls++
						msgToolCalls[name]++
						if !a.refSeen[msg.Ref] {
							a.refSeen[msg.Ref] = true
							a.refs = append(a.refs, msg.Ref)
						}
					} else if b.Type == "tool_result" && b.IsError {
						name := b.ToolName
						if name == "" && b.ToolCallID != "" {
							name = callIDToName[b.ToolCallID]
						}
						if name != "" {
							a := ensure(name)
							a.llmErrors++
							if !a.refSeen[msg.Ref] {
								a.refSeen[msg.Ref] = true
								a.refs = append(a.refs, msg.Ref)
							}
						}
					}
				}
				for _, sp := range msg.LinkedSpans {
					if sp.Stream != "tool" {
						continue
					}
					name := sp.Cmd
					if sp.Pod != "" && sp.Cmd != "" {
						name = sp.Pod + ":" + sp.Cmd
					} else if name == "" {
						name = sp.Pod
					}
					a := ensure(name)
					a.totalMS += sp.DurationMS
					a.coldStartMS += sp.ColdStartMS

					if sp.Synthetic {
						if sp.IsEstimated {
							// One estimated span covers all calls to `name` in this turn.
							cnt := msgToolCalls[name]
							if cnt <= 0 {
								cnt = 1
							}
							a.timedTurns += cnt
							a.hasEstimate = true
						} else {
							a.timedTurns++
							a.hasObserved = true
						}
					} else {
						// Real tool_trace.jsonl invocation: every span (success or error) is 1 call.
						a.spanCalls++
						a.timedTurns++
						a.hasObserved = true
						if sp.TimedOut || (sp.ExitCode != nil && *sp.ExitCode == 124) {
							a.spanTimeouts++
							a.spanErrors++
						} else if sp.ExitCode != nil && *sp.ExitCode != 0 {
							a.spanErrors++
						}
					}
					if !a.refSeen[msg.Ref] {
						a.refSeen[msg.Ref] = true
						a.refs = append(a.refs, msg.Ref)
					}
				}
			}
		}
	}

	resolveCounts := func(a *acc) (calls, errors, timeouts int) {
		switch {
		case a.spanCalls > 0 && a.llmCalls == 0:
			calls = a.spanCalls
			errors = a.spanErrors
			timeouts = a.spanTimeouts
		case a.llmCalls > 0 && a.spanCalls == 0:
			calls = a.llmCalls
			errors = a.llmErrors
			if errors > calls {
				calls = errors
			}
		case a.llmCalls > 0 && a.spanCalls > 0:
			calls = a.llmCalls
			if a.spanCalls > calls {
				calls = a.spanCalls
			}
			errors = a.llmErrors
			if a.spanErrors > errors {
				errors = a.spanErrors
			}
			if errors > calls {
				errors = calls
			}
			timeouts = a.spanTimeouts
			if timeouts > errors {
				timeouts = errors
			}
		default:
			// Fallback if only llmErrors were recorded without a matching tool_use.
			errors = a.llmErrors
			calls = errors
		}
		return calls, errors, timeouts
	}

	// Sync call/error counts back into Tools declarations.
	for i := range tr.Tools {
		if a, ok := statsMap[tr.Tools[i].Name]; ok {
			calls, errs, _ := resolveCounts(a)
			tr.Tools[i].CallCount = calls
			tr.Tools[i].ErrorCount = errs
		}
	}

	out := make([]ir.ToolActivityStat, 0, len(statsMap))
	for _, a := range statsMap {
		calls, errs, timeouts := resolveCounts(a)
		if calls == 0 {
			continue
		}
		avg := 0.0
		denom := a.timedTurns
		if denom <= 0 {
			denom = calls
		}
		if denom > 0 && a.totalMS > 0 {
			avg = math.Round((float64(a.totalMS)/float64(denom))*10) / 10
		}
		out = append(out, ir.ToolActivityStat{
			Name:        a.name,
			Calls:       calls,
			Errors:      errs,
			Timeouts:    timeouts,
			TotalMS:     a.totalMS,
			AvgMS:       avg,
			ColdStartMS: a.coldStartMS,
			IsEstimated: a.hasEstimate,
			MsgRefs:     a.refs,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Calls != out[j].Calls {
			return out[i].Calls > out[j].Calls
		}
		return out[i].Name < out[j].Name
	})
	tr.ToolStats = out
}

// BuildFileTree builds a clean hierarchical FileTreeNode for the sidebar file browser.
func BuildFileTree(rootName string, trials []*ir.TrialRecord) *ir.FileTreeNode {
	return buildFileTree(rootName, trials)
}

// buildFileTree builds a clean hierarchical FileTreeNode for the sidebar file browser.
func buildFileTree(rootName string, trials []*ir.TrialRecord) *ir.FileTreeNode {
	root := &ir.FileTreeNode{
		Name: rootName,
		Path: "/",
		Kind: "dir",
	}
	if len(trials) == 0 {
		return root
	}

	// Group by job_id if there are multiple jobs or PrismBench format, else by relative path segments.
	jobDirs := map[string]*ir.FileTreeNode{}
	for _, rec := range trials {
		sum := rec.IR.Summary
		parent := root
		if sum.JobID != "" && sum.JobID != "default" {
			jd, ok := jobDirs[sum.JobID]
			if !ok {
				jd = &ir.FileTreeNode{
					Name: sum.JobID,
					Path: "/" + sum.JobID,
					Kind: "dir",
				}
				jobDirs[sum.JobID] = jd
				root.Children = append(root.Children, jd)
			}
			parent = jd
		}
		label := sum.Name
		if label == "" {
			label = sum.ID
		}
		parent.Children = append(parent.Children, &ir.FileTreeNode{
			Name:          label,
			Path:          sum.SourcePath,
			Kind:          "trial",
			TrialID:       sum.ID,
			DisplayStatus: sum.DisplayStatus,
			Turns:         sum.Metrics.Turns,
		})
	}

	sortTree(root)
	return root
}

func sortTree(n *ir.FileTreeNode) {
	if n == nil || len(n.Children) == 0 {
		return
	}
	sort.Slice(n.Children, func(i, j int) bool {
		if n.Children[i].Kind != n.Children[j].Kind {
			return n.Children[i].Kind == "dir"
		}
		return n.Children[i].Name < n.Children[j].Name
	})
	for _, c := range n.Children {
		sortTree(c)
	}
}

func finalizeDatasetSummary(bundle *ir.DatasetBundle) {
	var passed, failed, evaluated int
	var totalCost float64
	currency := ""

	for _, tr := range bundle.Trials {
		sum := tr.IR.Summary
		switch sum.DisplayStatus {
		case ir.StatusPassed:
			passed++
		case ir.StatusFailed, ir.StatusAbandoned:
			failed++
		case ir.StatusEvaluated:
			evaluated++
		}
		totalCost += sum.Metrics.CostNative
		if sum.Metrics.Currency != "" {
			if currency == "" {
				currency = sum.Metrics.Currency
			} else if currency != sum.Metrics.Currency {
				currency = "MIXED"
			}
		}
	}
	bundle.Summary.Watchable = bundle.Summary.SourceKind == ir.SourceDir || bundle.Summary.SourceKind == ir.SourceFile
	bundle.Summary.JobCount = len(bundle.Jobs)
	bundle.Summary.TrialCount = len(bundle.Trials)
	bundle.Summary.PassedCount = passed
	bundle.Summary.FailedCount = failed
	bundle.Summary.EvaluatedCount = evaluated
	bundle.Summary.TotalCostNative = math.Round(totalCost*1000000) / 1000000
	bundle.Summary.Currency = currency
	if bundle.Summary.Currency == "" {
		bundle.Summary.Currency = "USD"
	}
}

const maxInlineImageBytes int64 = 4 << 20 // 4 MiB

// inferImageMediaType guesses a standard image MIME type from a file path or URL extension.
func inferImageMediaType(p string) string {
	ext := strings.ToLower(filepath.Ext(p))
	switch ext {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".bmp":
		return "image/bmp"
	case ".avif":
		return "image/avif"
	default:
		return "image/png"
	}
}

// inlineLocalImageIfSafe resolves refPath (relative path or file:// URI) inside baseDir,
// verifies it does not escape baseDir, is a regular file <= 4 MiB, and encodes it as a data URL.
func inlineLocalImageIfSafe(baseDir, refPath, mediaType string) (dataURL, resolvedMediaType string, sizeBytes int64, ok bool) {
	refPath = strings.TrimSpace(refPath)
	if baseDir == "" || refPath == "" {
		return "", mediaType, 0, false
	}
	if strings.HasPrefix(refPath, "data:") || strings.HasPrefix(refPath, "http://") || strings.HasPrefix(refPath, "https://") {
		return "", mediaType, 0, false
	}

	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", mediaType, 0, false
	}
	if evalBase, err := filepath.EvalSymlinks(absBase); err == nil {
		absBase = evalBase
	}

	var candidate string
	if strings.HasPrefix(refPath, "file://") {
		u, err := url.Parse(refPath)
		if err != nil || u.Path == "" {
			return "", mediaType, 0, false
		}
		candidate = filepath.Clean(u.Path)
	} else if filepath.IsAbs(refPath) {
		candidate = filepath.Clean(refPath)
	} else {
		candidate = filepath.Join(absBase, filepath.Clean(refPath))
	}

	absCand, err := filepath.Abs(candidate)
	if err != nil {
		return "", mediaType, 0, false
	}
	info, err := os.Lstat(absCand)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxInlineImageBytes {
		return "", mediaType, 0, false
	}
	if evalCand, err := filepath.EvalSymlinks(absCand); err == nil {
		absCand = evalCand
	}
	rel, err := filepath.Rel(absBase, absCand)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", mediaType, 0, false
	}

	raw, err := os.ReadFile(absCand)
	if err != nil || int64(len(raw)) > maxInlineImageBytes {
		return "", mediaType, 0, false
	}
	mt := strings.TrimSpace(mediaType)
	if mt == "" {
		mt = inferImageMediaType(absCand)
	}
	return "data:" + mt + ";base64," + base64.StdEncoding.EncodeToString(raw), mt, int64(len(raw)), true
}

// parseDataURLMeta extracts media type and approximate decoded byte size from a data: URL.
func parseDataURLMeta(u string) (mediaType string, dataBytes int64) {
	if !strings.HasPrefix(u, "data:") {
		return "", 0
	}
	comma := strings.IndexByte(u, ',')
	if comma < 0 {
		return "", 0
	}
	header := u[len("data:"):comma]
	payload := u[comma+1:]
	parts := strings.Split(header, ";")
	if len(parts) > 0 && parts[0] != "" {
		mediaType = parts[0]
	}
	if strings.Contains(header, "base64") {
		dataBytes = int64(len(payload) * 3 / 4)
	} else {
		dataBytes = int64(len(payload))
	}
	return mediaType, dataBytes
}

// buildReadableSessionName builds a concise human-readable trial/session title from cwd and first user prompt.
func buildReadableSessionName(cwd, firstUserPrompt, fallback string) string {
	cwdBase := ""
	if c := strings.TrimSpace(cwd); c != "" {
		b := filepath.Base(filepath.Clean(c))
		if b != "" && b != "." && b != "/" && b != string(filepath.Separator) {
			cwdBase = b
		}
	}
	prompt := truncateText(firstUserPrompt, 56)
	switch {
	case cwdBase != "" && prompt != "":
		return cwdBase + " · " + prompt
	case prompt != "":
		return prompt
	case cwdBase != "" && fallback != "":
		return cwdBase + " · " + fallback
	case cwdBase != "":
		return cwdBase
	default:
		return fallback
	}
}

// parseEpochTime parses an integer/float Unix timestamp (in ms or s) or RFC3339 string.
func parseEpochTime(v any) *time.Time {
	if s, ok := v.(string); ok {
		return parseTime(s)
	}
	n, ok := asInt64(v)
	if !ok || n <= 0 {
		return nil
	}
	var t time.Time
	if n > 1_000_000_000_000 { // milliseconds
		t = time.UnixMilli(n).UTC()
	} else {
		t = time.Unix(n, 0).UTC()
	}
	return &t
}

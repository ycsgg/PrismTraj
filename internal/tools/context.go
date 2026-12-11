package tools

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/prismtraj/prismtraj/internal/ir"
)

// ClipHead truncates s from the end after maxRunes, noting how many chars were omitted.
func ClipHead(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + fmt.Sprintf(" … [truncated %d chars]", len(r)-maxRunes)
}

// ClipHeadTail keeps headRatio of maxRunes at the start and (1-headRatio) at the end.
// Preserves stack traces and exit summaries at the tail while keeping commands/headers at the head.
func ClipHeadTail(s string, maxRunes int, headRatio float64) (string, bool) {
	if maxRunes <= 0 {
		return s, false
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s, false
	}
	if headRatio <= 0 || headRatio >= 1 {
		headRatio = 0.30
	}
	headLen := int(float64(maxRunes) * headRatio)
	tailLen := maxRunes - headLen
	if headLen < 1 {
		headLen = 1
	}
	if tailLen < 1 {
		tailLen = 1
	}
	omitted := len(r) - headLen - tailLen
	if omitted <= 0 {
		return s, false
	}
	return string(r[:headLen]) +
		fmt.Sprintf("\n… [omitted %d middle chars; use get_block_content to read full] …\n", omitted) +
		string(r[len(r)-tailLen:]), true
}

// CompactBlock is a lean, token-budgeted representation of an ir.ContentBlock.
type CompactBlock struct {
	Index      int    `json:"index"`
	BlockRef   string `json:"block_ref"`
	Type       string `json:"type"`
	ToolName   string `json:"tool_name,omitempty"`
	ToolCallID string `json:"tool_call_id,omitempty"`
	IsError    bool   `json:"is_error,omitempty"`
	Text       string `json:"text,omitempty"`
	Input      string `json:"input,omitempty"`
	Output     string `json:"output,omitempty"`
	MediaType  string `json:"media_type,omitempty"`
	TotalChars int    `json:"total_chars,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
	Collapsed  bool   `json:"collapsed,omitempty"`
}

// CompactMessage is a lean, LLM-friendly representation of an ir.Message with unambiguous ev: refs.
type CompactMessage struct {
	Ref               string         `json:"ref"`
	MsgRef            string         `json:"msg_ref"`
	ConvID            string         `json:"conv_id,omitempty"`
	Turn              int            `json:"turn,omitempty"`
	Role              string         `json:"role"`
	Model             string         `json:"model,omitempty"`
	StopReason        string         `json:"stop_reason,omitempty"`
	DurationMS        int64          `json:"duration_ms,omitempty"`
	DurationEstimated bool           `json:"duration_estimated,omitempty"`
	InputTokens       int            `json:"input_tokens,omitempty"`
	OutputTokens      int            `json:"output_tokens,omitempty"`
	CachedTokens      int            `json:"cached_tokens,omitempty"`
	HasError          bool           `json:"has_error,omitempty"`
	Blocks            []CompactBlock `json:"blocks"`
}

// MessageRenderOptions controls how CompactMessage budgets tokens per block.
type MessageRenderOptions struct {
	IncludeThinking   bool
	MaxBlockChars     int
	MaxThinkingChars  int
	IncludeToolOutput bool
}

func defaultRenderOpts() MessageRenderOptions {
	return MessageRenderOptions{
		IncludeThinking:   false,
		MaxBlockChars:     1400,
		MaxThinkingChars:  500,
		IncludeToolOutput: true,
	}
}

// BuildCompactMessage converts an ir.Message to a compact DTO with conv-qualified ev: refs.
func BuildCompactMessage(trialID, convID string, m ir.Message, opts MessageRenderOptions) (CompactMessage, bool) {
	if convID == "" {
		convID = m.ConvID
	}
	if opts.MaxBlockChars <= 0 {
		opts.MaxBlockChars = 1400
	}
	if opts.MaxThinkingChars <= 0 {
		opts.MaxThinkingChars = 500
	}
	cm := CompactMessage{
		Ref:               ConvMsgRefURI(trialID, convID, m.Ref),
		MsgRef:            m.Ref,
		ConvID:            convID,
		Turn:              m.Turn,
		Role:              m.Role,
		Model:             m.Model,
		StopReason:        m.StopReason,
		DurationMS:        m.DurationMS,
		DurationEstimated: m.DurationEstimated,
		Blocks:            make([]CompactBlock, 0, len(m.Blocks)),
	}
	if m.Usage != nil {
		cm.InputTokens = m.Usage.InputTokens
		cm.OutputTokens = m.Usage.OutputTokens
		cm.CachedTokens = m.Usage.CachedTokens
	}
	anyTruncated := false
	for idx, b := range m.Blocks {
		cb := CompactBlock{
			Index:      idx,
			BlockRef:   ConvBlockRefURI(trialID, convID, m.Ref, idx),
			Type:       b.Type,
			ToolName:   b.ToolName,
			ToolCallID: b.ToolCallID,
			IsError:    b.IsError,
		}
		if b.IsError {
			cm.HasError = true
		}
		switch b.Type {
		case "thinking":
			total := len([]rune(b.Text))
			cb.TotalChars = total
			if !opts.IncludeThinking {
				cb.Collapsed = true
				anyTruncated = true
				cb.Text = fmt.Sprintf("[thinking collapsed: %d chars; call get_block_content(block_ref=%q)]", total, cb.BlockRef)
			} else {
				clipped, tr := ClipHeadTail(b.Text, opts.MaxThinkingChars, 0.5)
				cb.Text = clipped
				cb.Truncated = tr
				if tr {
					anyTruncated = true
				}
			}
		case "text":
			total := len([]rune(b.Text))
			cb.TotalChars = total
			clipped, tr := ClipHeadTail(b.Text, opts.MaxBlockChars, 0.6)
			cb.Text = clipped
			cb.Truncated = tr
			if tr {
				anyTruncated = true
			}
		case "tool_use":
			rawIn := formatToolInputSingle(b)
			total := len([]rune(rawIn))
			cb.TotalChars = total
			clipped, tr := ClipHeadTail(rawIn, opts.MaxBlockChars, 0.7)
			cb.Input = clipped
			cb.Truncated = tr
			if tr {
				anyTruncated = true
			}
		case "tool_result":
			total := len([]rune(b.Content))
			cb.TotalChars = total
			if !opts.IncludeToolOutput {
				cb.Collapsed = true
				anyTruncated = true
				cb.Output = fmt.Sprintf("[tool_result collapsed: %d chars; call get_block_content(block_ref=%q)]", total, cb.BlockRef)
			} else {
				clipped, tr := ClipHeadTail(b.Content, opts.MaxBlockChars, 0.30)
				cb.Output = clipped
				cb.Truncated = tr
				if tr {
					anyTruncated = true
				}
			}
		case "image_ref":
			cb.MediaType = b.MediaType
			cb.Text = fmt.Sprintf("[image %s, %d bytes]", b.MediaType, b.DataBytes)
		case "tools_delta":
			cb.Text = fmt.Sprintf("tools_added=%v tools_removed=%v", b.ToolsAdded, b.ToolsRemoved)
		default:
			raw := blockPlainText(b)
			cb.TotalChars = len([]rune(raw))
			cb.Text = ClipHead(raw, opts.MaxBlockChars)
		}
		cm.Blocks = append(cm.Blocks, cb)
	}
	return cm, anyTruncated
}

func formatToolInputSingle(b ir.ContentBlock) string {
	if strings.TrimSpace(b.ToolInputRaw) != "" {
		return strings.TrimSpace(b.ToolInputRaw)
	}
	if b.ToolInput != nil {
		if raw, err := json.Marshal(b.ToolInput); err == nil {
			return string(raw)
		}
	}
	return ""
}

func blockPlainText(b ir.ContentBlock) string {
	switch b.Type {
	case "text", "thinking":
		return b.Text
	case "tool_use":
		return formatToolInputSingle(b)
	case "tool_result":
		return b.Content
	case "image_ref":
		return fmt.Sprintf("[image %s %s %d bytes]", b.MediaType, b.URL, b.DataBytes)
	case "tools_delta":
		return fmt.Sprintf("added=%v removed=%v", b.ToolsAdded, b.ToolsRemoved)
	default:
		if b.Text != "" {
			return b.Text
		}
		return b.Content
	}
}

func fullMessageText(m ir.Message) string {
	var parts []string
	for _, b := range m.Blocks {
		if t := blockPlainText(b); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n")
}

// extractToolCallBrief produces a concise 1-line label for a tool_use block, including
// key orchestration/control args (action, task_id, decision, title) as well as shell/file args.
func extractToolCallBrief(b ir.ContentBlock) string {
	name := b.ToolName
	if name == "" {
		name = "tool"
	}
	m := parseToolInputMap(b)
	if len(m) == 0 {
		return name + "()"
	}
	// Multi-field orchestration/control tools (e.g. control_decision, read_task, finish_task, invoke_subagent)
	var kvParts []string
	for _, key := range []string{"action", "decision", "status", "task_id", "node_id", "Role", "TypeName", "title"} {
		if v, ok := m[key]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				kvParts = append(kvParts, fmt.Sprintf("%s=%s", key, ClipHead(strings.Join(strings.Fields(s), " "), 32)))
				if len(kvParts) >= 2 {
					break
				}
			}
		}
	}
	if len(kvParts) > 0 {
		return fmt.Sprintf("%s(%s)", name, strings.Join(kvParts, ", "))
	}
	// Standard shell/file/search parameters
	for _, key := range []string{"command", "CommandLine", "cmd", "path", "Path", "file_path", "TargetFile", "pattern", "Pattern", "query", "Query", "description", "toolSummary"} {
		if v, ok := m[key]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				oneLine := strings.Join(strings.Fields(s), " ")
				return fmt.Sprintf("%s(%q)", name, ClipHead(oneLine, 68))
			}
		}
	}
	// Generic fallback: show first scalar string key=val instead of opaque "(...)"
	for k, v := range m {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			return fmt.Sprintf("%s(%s=%q)", name, k, ClipHead(strings.Join(strings.Fields(s), " "), 48))
		}
	}
	return name + "(...)"
}

func parseToolInputMap(b ir.ContentBlock) map[string]any {
	if m, ok := b.ToolInput.(map[string]any); ok && len(m) > 0 {
		return m
	}
	if strings.TrimSpace(b.ToolInputRaw) != "" {
		var m map[string]any
		if err := json.Unmarshal([]byte(b.ToolInputRaw), &m); err == nil {
			return m
		}
	}
	return nil
}

// summarizeMessageOneLine creates a dense single-line summary for Turn Outline / previews.
func summarizeMessageOneLine(m ir.Message, maxRunes int) string {
	var parts []string
	for _, b := range m.Blocks {
		switch b.Type {
		case "tool_use":
			parts = append(parts, extractToolCallBrief(b))
		case "tool_result":
			status := "ok"
			if b.IsError {
				status = "ERR"
			}
			snippet := lastNonEmptyLine(b.Content)
			if snippet != "" {
				parts = append(parts, fmt.Sprintf("%s[%s]: %s", b.ToolName, status, ClipHead(snippet, 56)))
			} else {
				parts = append(parts, fmt.Sprintf("%s[%s]", b.ToolName, status))
			}
		case "text":
			t := strings.Join(strings.Fields(b.Text), " ")
			if t != "" {
				parts = append(parts, ClipHead(t, 80))
			}
		}
	}
	if len(parts) == 0 {
		if m.Summary != "" {
			return ClipHead(m.Summary, maxRunes)
		}
		return fmt.Sprintf("[%s]", m.Role)
	}
	return ClipHead(strings.Join(parts, " | "), maxRunes)
}

// isBoilerplatePrompt returns true for injected harness scaffolding blocks that shouldn't
// be presented as the human/task prompt in digests (e.g. Codex AGENTS.md / environment_context).
func isBoilerplatePrompt(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" {
		return true
	}
	prefixes := []string{
		"# AGENTS.md",
		"<INSTRUCTIONS>",
		"<environment_context>",
		"<permissions instructions>",
		"<user_instructions>",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

func lastNonEmptyLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		ln := strings.TrimSpace(lines[i])
		if ln != "" {
			return ln
		}
	}
	return ""
}

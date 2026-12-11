package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/prismtraj/prismtraj/internal/curation"
	"github.com/prismtraj/prismtraj/internal/index"
	"github.com/prismtraj/prismtraj/internal/tools"
)

// LLMConfig configures an OpenAI-compatible or Anthropic BYOK endpoint.
type LLMConfig struct {
	Protocol string `json:"protocol"` // openai (default) | anthropic
	BaseURL  string `json:"base_url"`
	APIKey   string `json:"api_key"`
	Model    string `json:"model"`
	MaxSteps int    `json:"max_steps,omitempty"`
	Language string `json:"language,omitempty"` // zh (default) | en
}

// ServerDefaults exposes non-secret default LLM config detected from environment variables.
type ServerDefaults struct {
	ServerConfigured bool   `json:"server_configured"`
	Protocol         string `json:"protocol"`
	BaseURL          string `json:"base_url,omitempty"`
	Model            string `json:"model,omitempty"`
}

// DetectServerDefaults reads optional PRISMTRAJ_LLM_* environment variables.
func DetectServerDefaults() ServerDefaults {
	proto := strings.ToLower(strings.TrimSpace(os.Getenv("PRISMTRAJ_LLM_PROTOCOL")))
	if proto == "" {
		proto = "openai"
	}
	baseURL := strings.TrimSpace(os.Getenv("PRISMTRAJ_LLM_BASE_URL"))
	apiKey := strings.TrimSpace(os.Getenv("PRISMTRAJ_LLM_API_KEY"))
	model := strings.TrimSpace(os.Getenv("PRISMTRAJ_LLM_MODEL"))
	return ServerDefaults{
		ServerConfigured: baseURL != "" && model != "" && (apiKey != "" || strings.Contains(baseURL, "127.0.0.1") || strings.Contains(baseURL, "localhost")),
		Protocol:         proto,
		BaseURL:          baseURL,
		Model:            model,
	}
}

// MergeWithEnv fills any blank fields in cfg from PRISMTRAJ_LLM_* environment variables.
func MergeWithEnv(cfg LLMConfig) LLMConfig {
	if strings.TrimSpace(cfg.Protocol) == "" {
		cfg.Protocol = strings.TrimSpace(os.Getenv("PRISMTRAJ_LLM_PROTOCOL"))
	}
	if strings.TrimSpace(cfg.Protocol) == "" {
		cfg.Protocol = "openai"
	}
	cfg.Protocol = strings.ToLower(strings.TrimSpace(cfg.Protocol))
	if strings.TrimSpace(cfg.BaseURL) == "" {
		cfg.BaseURL = strings.TrimSpace(os.Getenv("PRISMTRAJ_LLM_BASE_URL"))
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		cfg.APIKey = strings.TrimSpace(os.Getenv("PRISMTRAJ_LLM_API_KEY"))
	}
	if strings.TrimSpace(cfg.Model) == "" {
		cfg.Model = strings.TrimSpace(os.Getenv("PRISMTRAJ_LLM_MODEL"))
	}
	if cfg.MaxSteps <= 0 {
		cfg.MaxSteps = 40
	}
	if cfg.MaxSteps > 64 {
		cfg.MaxSteps = 64
	}
	if strings.TrimSpace(cfg.Language) == "" {
		cfg.Language = "zh"
	}
	return cfg
}

// CurateEvent is emitted to the SSE stream during an AI curation run.
type CurateEvent struct {
	Type          string                  `json:"type"` // start | step | curation | done | error
	TrialID       string                  `json:"trial_id,omitempty"`
	Model         string                  `json:"model,omitempty"`
	Step          int                     `json:"step,omitempty"`
	MaxSteps      int                     `json:"max_steps,omitempty"`
	Tool          string                  `json:"tool,omitempty"`
	ArgsPreview   string                  `json:"args_preview,omitempty"`
	OK            bool                    `json:"ok,omitempty"`
	IsCurateWrite bool                    `json:"is_curate_write,omitempty"`
	ApproxTokens  int                     `json:"approx_tokens,omitempty"`
	TotalTokens   int                     `json:"total_tokens,omitempty"`
	Error         string                  `json:"error,omitempty"`
	Summary       string                  `json:"summary,omitempty"`
	HasCuration   bool                    `json:"has_curation,omitempty"`
	Curation      *curation.TrialCuration `json:"curation,omitempty"`
}

// Curator executes a bounded tool-calling loop over PrismTraj's single-source tools.Registry.
type Curator struct {
	mgr        *index.Manager
	reg        *tools.Registry
	httpClient *http.Client
}

// NewCurator constructs a Curator wired to mgr and reg.
func NewCurator(mgr *index.Manager, reg *tools.Registry) *Curator {
	return &Curator{
		mgr: mgr,
		reg: reg,
		httpClient: &http.Client{
			Timeout: 120 * time.Second,
		},
	}
}

var curateWriteTools = map[string]bool{
	"annotate_conversations":         true,
	"regroup_segments":               true,
	"relink_topology":                true,
	"define_chapters_and_milestones": true,
	"curate_summary":                 true,
	"reset_curation":                 true,
}

// CurateTrial runs an autonomous AI curation loop on trialID, emitting real-time CurateEvents.
func (c *Curator) CurateTrial(ctx context.Context, trialID string, rawCfg LLMConfig, emit func(CurateEvent)) error {
	trialID = strings.TrimSpace(trialID)
	if _, ok := c.mgr.GetTrial(trialID); !ok {
		return fmt.Errorf("trial %q not found", trialID)
	}
	cfg := MergeWithEnv(rawCfg)
	if cfg.BaseURL == "" {
		return fmt.Errorf("LLM base_url is required (set in UI or PRISMTRAJ_LLM_BASE_URL)")
	}
	if cfg.Model == "" {
		return fmt.Errorf("LLM model is required (set in UI or PRISMTRAJ_LLM_MODEL)")
	}

	emit(CurateEvent{
		Type:     "start",
		TrialID:  trialID,
		Model:    cfg.Model,
		MaxSteps: cfg.MaxSteps,
	})

	sysPrompt := buildCurationSystemPrompt(cfg.Language)
	userPrompt := buildCurationUserPrompt(trialID, cfg.Language)

	var (
		finalSummary string
		stepsUsed    int
		totalTokens  int
		err          error
	)

	switch cfg.Protocol {
	case "anthropic":
		finalSummary, stepsUsed, totalTokens, err = c.runAnthropicLoop(ctx, trialID, cfg, sysPrompt, userPrompt, emit)
	default:
		finalSummary, stepsUsed, totalTokens, err = c.runOpenAILoop(ctx, trialID, cfg, sysPrompt, userPrompt, emit)
	}

	if err != nil {
		emit(CurateEvent{
			Type:        "error",
			TrialID:     trialID,
			Step:        stepsUsed,
			MaxSteps:    cfg.MaxSteps,
			TotalTokens: totalTokens,
			Error:       err.Error(),
		})
		return err
	}

	cur, hasCur := c.mgr.Curations().Get(trialID)
	emit(CurateEvent{
		Type:        "done",
		TrialID:     trialID,
		Model:       cfg.Model,
		Step:        stepsUsed,
		MaxSteps:    cfg.MaxSteps,
		TotalTokens: totalTokens,
		HasCuration: hasCur,
		Curation:    cur,
		Summary:     finalSummary,
	})
	return nil
}

func (c *Curator) executeTool(trialID string, step, maxSteps int, name string, rawArgs json.RawMessage, emit func(CurateEvent)) (string, int) {
	res := c.reg.Call(name, rawArgs, tools.ReadAndCurateScopes())
	toks := 0
	if res.Meta != nil {
		toks = res.Meta.ApproxTokens
	}
	isWrite := curateWriteTools[name]

	ev := CurateEvent{
		Type:          "step",
		TrialID:       trialID,
		Step:          step,
		MaxSteps:      maxSteps,
		Tool:          name,
		ArgsPreview:   clipOneLine(string(rawArgs), 120),
		OK:            !res.IsError,
		IsCurateWrite: isWrite,
		ApproxTokens:  toks,
	}
	if res.IsError {
		ev.Error = clipOneLine(res.ErrorText, 200)
	}
	emit(ev)

	// Push live curation overlay immediately after any successful write tool so UI hot-updates!
	if isWrite && !res.IsError {
		if cur, ok := c.mgr.Curations().Get(trialID); ok {
			emit(CurateEvent{
				Type:        "curation",
				TrialID:     trialID,
				Step:        step,
				MaxSteps:    maxSteps,
				Tool:        name,
				HasCuration: true,
				Curation:    cur,
			})
		}
	}

	return res.TextPayload(), toks
}

// --- OpenAI Chat Completions Tool-Calling Loop ---

type openAIMsg struct {
	Role       string           `json:"role"`
	Content    any              `json:"content,omitempty"`
	ToolCalls  []openAIToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
	Name       string           `json:"name,omitempty"`
}

type openAIToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func (c *Curator) runOpenAILoop(ctx context.Context, trialID string, cfg LLMConfig, sysPrompt, userPrompt string, emit func(CurateEvent)) (string, int, int, error) {
	endpoint := normalizeOpenAIEndpoint(cfg.BaseURL)
	toolDefs := c.reg.OpenAITools(tools.ReadAndCurateScopes())

	messages := []openAIMsg{
		{Role: "system", Content: sysPrompt},
		{Role: "user", Content: userPrompt},
	}

	step := 0
	totalTokens := 0

	for round := 0; round < cfg.MaxSteps; round++ {
		if err := ctx.Err(); err != nil {
			return "", step, totalTokens, err
		}

		reqPayload := map[string]any{
			"model":       cfg.Model,
			"messages":    messages,
			"tools":       toolDefs,
			"tool_choice": "auto",
			"temperature": 0.2,
		}
		bodyBytes, err := json.Marshal(reqPayload)
		if err != nil {
			return "", step, totalTokens, err
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
		if err != nil {
			return "", step, totalTokens, err
		}
		req.Header.Set("Content-Type", "application/json")
		if cfg.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			return "", step, totalTokens, fmt.Errorf("llm request failed: %w", err)
		}
		respBody, rErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if rErr != nil {
			return "", step, totalTokens, fmt.Errorf("read llm response: %w", rErr)
		}
		if resp.StatusCode >= 400 {
			return "", step, totalTokens, fmt.Errorf("llm HTTP %d: %s", resp.StatusCode, clipOneLine(string(respBody), 300))
		}

		var parsed struct {
			Choices []struct {
				Message struct {
					Role      string           `json:"role"`
					Content   any              `json:"content"`
					ToolCalls []openAIToolCall `json:"tool_calls"`
				} `json:"message"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage *struct {
				TotalTokens int `json:"total_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(respBody, &parsed); err != nil {
			return "", step, totalTokens, fmt.Errorf("parse llm json: %w", err)
		}
		if parsed.Usage != nil && parsed.Usage.TotalTokens > 0 {
			totalTokens += parsed.Usage.TotalTokens
		}
		if len(parsed.Choices) == 0 {
			return "", step, totalTokens, fmt.Errorf("llm returned empty choices")
		}

		msg := parsed.Choices[0].Message
		textContent := extractAnyContentText(msg.Content)
		if len(msg.ToolCalls) == 0 {
			return textContent, step, totalTokens, nil
		}

		messages = append(messages, openAIMsg{
			Role:      "assistant",
			Content:   msg.Content,
			ToolCalls: msg.ToolCalls,
		})

		for _, tc := range msg.ToolCalls {
			step++
			rawArgs := json.RawMessage(strings.TrimSpace(tc.Function.Arguments))
			if len(rawArgs) == 0 {
				rawArgs = json.RawMessage("{}")
			}
			out, approxToks := c.executeTool(trialID, step, cfg.MaxSteps, tc.Function.Name, rawArgs, emit)
			if parsed.Usage == nil || parsed.Usage.TotalTokens == 0 {
				totalTokens += approxToks
			}
			messages = append(messages, openAIMsg{
				Role:       "tool",
				ToolCallID: tc.ID,
				Name:       tc.Function.Name,
				Content:    out,
			})
			if step >= cfg.MaxSteps {
				return "Reached max tool steps; saved all completed curation overlays.", step, totalTokens, nil
			}
		}
	}

	return "Completed curation within step budget.", step, totalTokens, nil
}

// --- Anthropic Messages API Tool-Calling Loop ---

type anthropicMsg struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type anthropicContentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
}

func (c *Curator) runAnthropicLoop(ctx context.Context, trialID string, cfg LLMConfig, sysPrompt, userPrompt string, emit func(CurateEvent)) (string, int, int, error) {
	endpoint := normalizeAnthropicEndpoint(cfg.BaseURL)
	toolDefs := c.reg.AnthropicTools(tools.ReadAndCurateScopes())

	messages := []anthropicMsg{
		{Role: "user", Content: userPrompt},
	}

	step := 0
	totalTokens := 0

	for round := 0; round < cfg.MaxSteps; round++ {
		if err := ctx.Err(); err != nil {
			return "", step, totalTokens, err
		}

		reqPayload := map[string]any{
			"model":       cfg.Model,
			"max_tokens":  4096,
			"system":      sysPrompt,
			"messages":    messages,
			"tools":       toolDefs,
			"temperature": 0.2,
		}
		bodyBytes, err := json.Marshal(reqPayload)
		if err != nil {
			return "", step, totalTokens, err
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
		if err != nil {
			return "", step, totalTokens, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("anthropic-version", "2023-06-01")
		if cfg.APIKey != "" {
			req.Header.Set("x-api-key", cfg.APIKey)
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			return "", step, totalTokens, fmt.Errorf("anthropic request failed: %w", err)
		}
		respBody, rErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if rErr != nil {
			return "", step, totalTokens, fmt.Errorf("read anthropic response: %w", rErr)
		}
		if resp.StatusCode >= 400 {
			return "", step, totalTokens, fmt.Errorf("anthropic HTTP %d: %s", resp.StatusCode, clipOneLine(string(respBody), 300))
		}

		var parsed struct {
			Content []anthropicContentBlock `json:"content"`
			Usage   *struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(respBody, &parsed); err != nil {
			return "", step, totalTokens, fmt.Errorf("parse anthropic json: %w", err)
		}
		if parsed.Usage != nil {
			totalTokens += parsed.Usage.InputTokens + parsed.Usage.OutputTokens
		}

		var textParts []string
		var toolUses []anthropicContentBlock
		for _, blk := range parsed.Content {
			switch blk.Type {
			case "text":
				if strings.TrimSpace(blk.Text) != "" {
					textParts = append(textParts, blk.Text)
				}
			case "tool_use":
				toolUses = append(toolUses, blk)
			}
		}

		if len(toolUses) == 0 {
			return strings.Join(textParts, "\n"), step, totalTokens, nil
		}

		messages = append(messages, anthropicMsg{Role: "assistant", Content: parsed.Content})
		var toolResults []anthropicContentBlock
		for _, tu := range toolUses {
			step++
			rawArgs := tu.Input
			if len(rawArgs) == 0 {
				rawArgs = json.RawMessage("{}")
			}
			out, approxToks := c.executeTool(trialID, step, cfg.MaxSteps, tu.Name, rawArgs, emit)
			if parsed.Usage == nil {
				totalTokens += approxToks
			}
			toolResults = append(toolResults, anthropicContentBlock{
				Type:      "tool_result",
				ToolUseID: tu.ID,
				Content:   out,
			})
			if step >= cfg.MaxSteps {
				return "Reached max tool steps; saved all completed curation overlays.", step, totalTokens, nil
			}
		}
		messages = append(messages, anthropicMsg{Role: "user", Content: toolResults})
	}

	return "Completed curation within step budget.", step, totalTokens, nil
}

func normalizeOpenAIEndpoint(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(b, "/chat/completions") {
		return b
	}
	if strings.HasSuffix(b, "/v1") {
		return b + "/chat/completions"
	}
	return b + "/v1/chat/completions"
}

func normalizeAnthropicEndpoint(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(b, "/messages") {
		return b
	}
	if strings.HasSuffix(b, "/v1") {
		return b + "/messages"
	}
	return b + "/v1/messages"
}

func extractAnyContentText(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case []any:
		var parts []string
		for _, item := range x {
			if m, ok := item.(map[string]any); ok {
				if s, ok := m["text"].(string); ok && strings.TrimSpace(s) != "" {
					parts = append(parts, s)
				}
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}

func clipOneLine(s string, maxRunes int) string {
	one := strings.Join(strings.Fields(s), " ")
	r := []rune(one)
	if len(r) <= maxRunes {
		return one
	}
	return string(r[:maxRunes]) + "…"
}

func buildCurationSystemPrompt(lang string) string {
	langRule := "Write all titles, summaries, chapter titles, and milestone notes in concise, natural Chinese (keep code identifiers, file paths, and role_tags like Coordinator/Executor/Reviewer/Verifier/Researcher crisp)."
	if strings.HasPrefix(strings.ToLower(lang), "en") {
		langRule = "Write all titles, summaries, chapter titles, and milestone notes in concise, clear English."
	}
	return fmt.Sprintf(`You are PrismTraj's Trajectory Curation Specialist.
Your goal is to turn a raw, possibly complex or multi-agent execution trace into a crystal-clear, human-readable Curated View using PrismTraj's non-destructive overlay tools.

Workflow (stay token-efficient, typically 8-24 tool calls depending on trace complexity):
1. Call list_conversations(trial_id) and get_trial_digest(trial_id) FIRST.
2. If the trial has multiple conversations or many segments, inspect key outlines with get_conversation_outline / get_global_timeline / search_trajectories / get_message_window to understand:
   - Who is actually doing primary execution vs coordination, review, verification, or auxiliary logging;
   - Whether any single conversation mixes/interleaves multiple distinct tasks across segments (if so, call regroup_segments with mode="split" to separate them cleanly!);
   - Whether periodic stateless loopers were misclassified as compactions (mark stateless_runs=true);
   - What chronological phases (chapters) and turning points (milestones) occurred.
3. Persist the curated view using the write tools:
   - annotate_conversations: give clear human-readable display_title, role_tag, task_id/task_title (for grouping related agents), summary, order, hide_by_default for noisy auxiliary sessions, and logical_main_conv_id if the primary worker is not "main".
   - regroup_segments (only when a conversation actually interleaves multiple tasks or splits one logical worker across fragments).
   - relink_topology (when multi-agent orchestration exists): nodes + real causal edges (split/restart/triggers_verify/handoff/spawn).
   - define_chapters_and_milestones: 3-6 concise chapters + 4-10 clickable milestones with EXACT verified ev: refs copied verbatim from tool outputs (including conv_id for non-main convs, e.g. ev:<trial>@subagent-2:m/0/5).
   - curate_summary: concise task_summary, final_outcome_summary, key_artifacts, and key_evidence_refs.
4. Rules:
   - NEVER invent or guess ev: refs; only copy refs returned by tools. If a write tool rejects a ref, fix it and retry.
   - Focus on understanding WHAT the agent did and HOW work was organized; routine tool warnings/errors are normal unless they caused a major pivot or failure.
   - %s
   - Once all overlay tools succeed, reply with a 2-3 sentence summary of the curated view.`, langRule)
}

func buildCurationUserPrompt(trialID, lang string) string {
	if strings.HasPrefix(strings.ToLower(lang), "en") {
		return fmt.Sprintf("Inspect and curate trial %q so a human engineer can understand its structure, roles, phases, and key turning points in 30 seconds.", trialID)
	}
	return fmt.Sprintf("请分析并整理轨迹 %q，调用整理写工具为其建立清晰的会话命名/角色归组、必要的分段拆分、阶段章节、关键里程碑和任务结论摘要，让人类 30 秒看懂整条轨迹。", trialID)
}

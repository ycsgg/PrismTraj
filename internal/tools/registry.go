package tools

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

// Scope classifies tool capability level so different transports (stdio MCP, HTTP MCP,
// REST API, BYOK LLM agent) share one single-source registry while enforcing least privilege.
type Scope string

const (
	// ScopeRead covers pure read-only inspection, search, analytics, and citation verification.
	ScopeRead Scope = "read"
	// ScopeCurate covers non-destructive AI view curation overlays (rename, regroup, relink, chapters, milestones).
	// Raw trajectory files and canonical IR are NEVER mutated.
	ScopeCurate Scope = "curate"
	// ScopeLocalFS covers operations that read or write arbitrary local filesystem paths (mount, export).
	ScopeLocalFS Scope = "local_fs"
)

// ToolHandler executes a tool with raw JSON arguments and returns a structured CallResult.
type ToolHandler func(rawArgs json.RawMessage) *CallResult

// ToolSpec is the single-source definition of an analytical tool.
type ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Scope       Scope          `json:"scope"`
	InputSchema map[string]any `json:"input_schema"`
	Handler     ToolHandler    `json:"-"`
}

// ResponseMeta attaches context-budget telemetry and drill-down guidance to every tool response.
type ResponseMeta struct {
	Tool         string `json:"tool"`
	ApproxTokens int    `json:"approx_tokens"`
	CharCount    int    `json:"char_count"`
	Truncated    bool   `json:"truncated,omitempty"`
	Omitted      string `json:"omitted,omitempty"`
	NextHint     string `json:"next_hint,omitempty"`
}

// CallResult is the canonical return envelope from Registry.Call.
type CallResult struct {
	Data      any           `json:"data,omitempty"`
	Meta      *ResponseMeta `json:"meta,omitempty"`
	IsError   bool          `json:"is_error,omitempty"`
	ErrorText string        `json:"error,omitempty"`
}

// EstimateTokens gives a conservative token estimate for mixed English/CJK/JSON text.
func EstimateTokens(charCount int) int {
	if charCount <= 0 {
		return 0
	}
	return int(math.Ceil(float64(charCount) / 3.5))
}

// OKResult builds a successful CallResult with ResponseMeta populated.
func OKResult(toolName string, data any, truncated bool, omitted, nextHint string) *CallResult {
	res := &CallResult{
		Data: data,
		Meta: &ResponseMeta{
			Tool:      toolName,
			Truncated: truncated,
			Omitted:   omitted,
			NextHint:  nextHint,
		},
	}
	b, err := json.Marshal(data)
	if err == nil {
		res.Meta.CharCount = len(b)
		res.Meta.ApproxTokens = EstimateTokens(len(b))
	}
	return res
}

// ErrResult builds an error CallResult.
func ErrResult(toolName, msg string) *CallResult {
	return &CallResult{
		IsError:   true,
		ErrorText: msg,
		Meta: &ResponseMeta{
			Tool:         toolName,
			CharCount:    len(msg),
			ApproxTokens: EstimateTokens(len(msg)),
		},
	}
}

// TextPayload renders a CallResult into compact human/LLM-friendly JSON text for MCP / tool_result blocks.
func (r *CallResult) TextPayload() string {
	if r == nil {
		return `{"error":"nil result"}`
	}
	if r.IsError {
		return r.ErrorText
	}
	payload := map[string]any{
		"data": r.Data,
	}
	if r.Meta != nil {
		payload["meta"] = r.Meta
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Sprintf(`{"error":%q}`, "marshal tool result: "+err.Error())
	}
	return string(b)
}

// MCPToolDefinition matches the MCP tools/list schema.
type MCPToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// OpenAIToolDefinition matches OpenAI Chat Completions / Responses function tool format.
type OpenAIToolDefinition struct {
	Type     string               `json:"type"`
	Function OpenAIFunctionSchema `json:"function"`
}

type OpenAIFunctionSchema struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// AnthropicToolDefinition matches Anthropic Messages API tool format.
type AnthropicToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"input_schema"`
}

// ScopeSet represents an allowed set of scopes.
type ScopeSet map[Scope]bool

// ReadOnlyScopes permits only ScopeRead tools.
func ReadOnlyScopes() ScopeSet {
	return ScopeSet{ScopeRead: true}
}

// ReadAndCurateScopes permits ScopeRead and ScopeCurate (non-destructive overlay writes).
// This is the default safe scope for HTTP /mcp, REST /api/v1/tools, and Web BYOK agents.
func ReadAndCurateScopes() ScopeSet {
	return ScopeSet{ScopeRead: true, ScopeCurate: true}
}

// AllScopes permits ScopeRead, ScopeCurate, and ScopeLocalFS (for local stdio MCP and CLI).
func AllScopes() ScopeSet {
	return ScopeSet{ScopeRead: true, ScopeCurate: true, ScopeLocalFS: true}
}

func (ss ScopeSet) Allows(s Scope) bool {
	if len(ss) == 0 {
		return s == ScopeRead
	}
	return ss[s]
}

// Specs returns all registered tools permitted by allowedScopes in deterministic order.
func (r *Registry) Specs(allowed ScopeSet) []ToolSpec {
	out := make([]ToolSpec, 0, len(r.order))
	for _, name := range r.order {
		spec := r.specs[name]
		if allowed.Allows(spec.Scope) {
			out = append(out, spec)
		}
	}
	return out
}

// MCPTools projects the registry to MCP tools/list definitions.
func (r *Registry) MCPTools(allowed ScopeSet) []MCPToolDefinition {
	specs := r.Specs(allowed)
	out := make([]MCPToolDefinition, 0, len(specs))
	for _, s := range specs {
		out = append(out, MCPToolDefinition{
			Name:        s.Name,
			Description: s.Description,
			InputSchema: s.InputSchema,
		})
	}
	return out
}

// OpenAITools projects the registry to OpenAI function tool definitions (for BYOK).
func (r *Registry) OpenAITools(allowed ScopeSet) []OpenAIToolDefinition {
	specs := r.Specs(allowed)
	out := make([]OpenAIToolDefinition, 0, len(specs))
	for _, s := range specs {
		out = append(out, OpenAIToolDefinition{
			Type: "function",
			Function: OpenAIFunctionSchema{
				Name:        s.Name,
				Description: s.Description,
				Parameters:  s.InputSchema,
			},
		})
	}
	return out
}

// AnthropicTools projects the registry to Anthropic tool definitions (for BYOK).
func (r *Registry) AnthropicTools(allowed ScopeSet) []AnthropicToolDefinition {
	specs := r.Specs(allowed)
	out := make([]AnthropicToolDefinition, 0, len(specs))
	for _, s := range specs {
		out = append(out, AnthropicToolDefinition{
			Name:        s.Name,
			Description: s.Description,
			InputSchema: s.InputSchema,
		})
	}
	return out
}

// Call dispatches a single tool invocation after enforcing scope restrictions.
func (r *Registry) Call(name string, rawArgs json.RawMessage, allowed ScopeSet) *CallResult {
	name = strings.TrimSpace(name)
	spec, ok := r.specs[name]
	if !ok {
		names := make([]string, 0, len(r.order))
		for _, n := range r.order {
			if allowed.Allows(r.specs[n].Scope) {
				names = append(names, n)
			}
		}
		sort.Strings(names)
		return ErrResult(name, fmt.Sprintf("unknown tool %q (available: %s)", name, strings.Join(names, ", ")))
	}
	if !allowed.Allows(spec.Scope) {
		return ErrResult(name, fmt.Sprintf("tool %q requires scope %q which is not enabled on this transport", name, spec.Scope))
	}
	return spec.Handler(rawArgs)
}

func (r *Registry) register(spec ToolSpec) {
	if _, exists := r.specs[spec.Name]; !exists {
		r.order = append(r.order, spec.Name)
	}
	r.specs[spec.Name] = spec
}

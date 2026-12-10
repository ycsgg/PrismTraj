package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/prismtraj/prismtraj/internal/analytics"
	"github.com/prismtraj/prismtraj/internal/index"
	"github.com/prismtraj/prismtraj/internal/ir"
	"github.com/prismtraj/prismtraj/internal/search"
)

const ProtocolVersion = "2024-11-05"

// Server implements a pure-Go Model Context Protocol (MCP) server over stdio (newline-delimited JSON-RPC 2.0).
type Server struct {
	mgr     *index.Manager
	version string
}

// NewServer constructs an MCP server backed by an index.Manager.
func NewServer(mgr *index.Manager, version string) *Server {
	if version == "" {
		version = "0.2.0"
	}
	return &Server{mgr: mgr, version: version}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type toolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type toolCallResult struct {
	Content []toolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ServeStdio runs the JSON-RPC loop reading from r and writing line-delimited responses to w.
func (s *Server) ServeStdio(r io.Reader, w io.Writer) error {
	br := bufio.NewReaderSize(r, 256*1024)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)

	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := strings.TrimSpace(string(line))
			if trimmed != "" {
				if resp := s.handleLine([]byte(trimmed)); resp != nil {
					if wErr := enc.Encode(resp); wErr != nil {
						return wErr
					}
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func (s *Server) handleLine(raw []byte) *rpcResponse {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: -32700, Message: "parse error: " + err.Error()},
		}
	}

	// Notifications have no id and expect no response.
	isNotification := len(req.ID) == 0 || string(req.ID) == "null"

	switch req.Method {
	case "initialize":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": ProtocolVersion,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    "prismtraj",
					"version": s.version,
				},
			},
		}
	case "notifications/initialized", "notifications/cancelled":
		return nil
	case "ping":
		if isNotification {
			return nil
		}
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"tools": toolCatalog(),
			},
		}
	case "tools/call":
		var params toolCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "invalid tools/call params: " + err.Error()},
			}
		}
		res := s.dispatchTool(params.Name, params.Arguments)
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: res}
	default:
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)},
		}
	}
}

func toolCatalog() []toolDefinition {
	return []toolDefinition{
		{
			Name:        "mount_dataset",
			Description: "Mount a local trajectory file, PrismBench job/runs directory, or .zip export archive into PrismTraj.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":  map[string]any{"type": "string", "description": "Absolute or ~/ path to directory, .zip, or .jsonl/.json file"},
					"label": map[string]any{"type": "string", "description": "Optional display label"},
				},
				"required": []string{"path"},
			},
		},
		{
			Name:        "list_datasets",
			Description: "List all mounted trajectory datasets with trial counts, pass/fail counts, format, and total cost.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "list_trials",
			Description: "List trials with optional dataset, status, keyword search, sorting, and pagination.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"dataset_id": map[string]any{"type": "string", "description": "Optional dataset ID (defaults to all mounted datasets)"},
					"status":     map[string]any{"type": "string", "description": "all | passed | failed | issues | abandoned | running"},
					"search":     map[string]any{"type": "string", "description": "Filter by task_id, trial_id, name, or axis value"},
					"sort_by":    map[string]any{"type": "string", "description": "score | turns | cost | duration | issues | name"},
					"order":      map[string]any{"type": "string", "description": "asc | desc"},
					"limit":      map[string]any{"type": "integer", "description": "Max rows (default 50, max 500)"},
					"offset":     map[string]any{"type": "integer", "description": "Pagination offset"},
				},
			},
		},
		{
			Name:        "search_trajectories",
			Description: "Full-text, regex, and structured filter search across messages, thinking, tool inputs/outputs, tool/net spans, diagnostics, and verifier logs.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":          map[string]any{"type": "string", "description": "Keywords (AND), quoted phrase, regex, or empty string for filter-only"},
					"regex":          map[string]any{"type": "boolean"},
					"case_sensitive": map[string]any{"type": "boolean"},
					"dataset_ids":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"trial_ids":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"axes":           map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
					"status":         map[string]any{"type": "string"},
					"block_types":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"tool_names":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"only_errors":    map[string]any{"type": "boolean"},
					"limit":          map[string]any{"type": "integer"},
					"offset":         map[string]any{"type": "integer"},
				},
			},
		},
		{
			Name:        "analyze_pareto",
			Description: "Compute grouped cost-performance metrics, 95% Bootstrap CIs, Pass@k / Pass^k, and the Pareto frontier.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"dataset_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"group_by":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Axes to group by, e.g. [\"model\", \"harness\"]"},
					"x_metric":    map[string]any{"type": "string", "description": "cost | duration | turns | tokens | ttft"},
					"y_metric":    map[string]any{"type": "string", "description": "pass_rate | avg_score | cache_hit | tps"},
					"filters":     map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
					"mode":        map[string]any{"type": "string", "description": "group | trial"},
				},
			},
		},
		{
			Name:        "compare_ab",
			Description: "Paired A/B statistical comparison (Exact McNemar, Paired Bootstrap, Wilcoxon) with 4-quadrant flip counts and earliest divergence turn per task.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"dataset_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"group_a":     map[string]any{"type": "object", "description": "{label?, dataset_id?, job_id?, axes?: {k: v}}"},
					"group_b":     map[string]any{"type": "object", "description": "{label?, dataset_id?, job_id?, axes?: {k: v}}"},
				},
				"required": []string{"group_a", "group_b"},
			},
		},
		{
			Name:        "analyze_funnel",
			Description: "Compute Tool & NetDock execution funnel: declared vs used tools, unused tools, call counts, error/timeout rates, P95 latency, NetDock actions/domains, group breakdown, and single-trial call_refs.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"dataset_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"trial_ids":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"filters":     map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
					"group_by":    map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "get_trial_detail",
			Description: "Inspect a single trial with controlled token budget: summary, conversations, paginated/targeted messages, code changes, timeline/KV cache, or diagnostics.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"trial_id":  map[string]any{"type": "string"},
					"section":   map[string]any{"type": "string", "description": "summary | conversations | messages | changes | timeline | issues (default summary)"},
					"conv_id":   map[string]any{"type": "string", "description": "Conversation ID for messages section (defaults to main)"},
					"msg_ref":   map[string]any{"type": "string", "description": "Optional exact msg_ref (e.g. m/0/12) to inspect a single message with full blocks"},
					"offset":    map[string]any{"type": "integer", "description": "Message pagination offset"},
					"limit":     map[string]any{"type": "integer", "description": "Max messages to return (default 20, max 100)"},
					"max_chars": map[string]any{"type": "integer", "description": "Max chars per content block when listing messages (default 1200)"},
				},
				"required": []string{"trial_id"},
			},
		},
		{
			Name:        "export_tables",
			Description: "Export normalized analytical tables (trials, turns, tool_calls, net_requests, file_changes, diagnostics + manifest.json) to a local directory for Python/DuckDB/pandas analysis.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"output_dir":  map[string]any{"type": "string", "description": "Target directory path to write exported files"},
					"format":      map[string]any{"type": "string", "description": "jsonl (default, includes trials.csv) | csv"},
					"dataset_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"required": []string{"output_dir"},
			},
		},
	}
}

func (s *Server) dispatchTool(name string, rawArgs json.RawMessage) toolCallResult {
	switch name {
	case "mount_dataset":
		var args struct {
			Path  string `json:"path"`
			Label string `json:"label"`
		}
		if err := unmarshalArgs(rawArgs, &args); err != nil {
			return errResult(err.Error())
		}
		p := expandHome(strings.TrimSpace(args.Path))
		if p == "" {
			return errResult("path is required")
		}
		ds, err := s.mgr.MountPath(p, "", strings.TrimSpace(args.Label))
		if err != nil {
			return errResult(err.Error())
		}
		return jsonResult(map[string]any{"dataset": ds})

	case "list_datasets":
		return jsonResult(map[string]any{"datasets": s.mgr.ListDatasets()})

	case "list_trials":
		var args struct {
			DatasetID string `json:"dataset_id"`
			Status    string `json:"status"`
			Search    string `json:"search"`
			SortBy    string `json:"sort_by"`
			Order     string `json:"order"`
			Limit     int    `json:"limit"`
			Offset    int    `json:"offset"`
		}
		if err := unmarshalArgs(rawArgs, &args); err != nil {
			return errResult(err.Error())
		}
		limit := args.Limit
		if limit <= 0 {
			limit = 50
		}
		if limit > 500 {
			limit = 500
		}
		offset := args.Offset
		if offset < 0 {
			offset = 0
		}
		var all []ir.TrialSummary
		if args.DatasetID != "" {
			res, ok := s.mgr.QueryDatasetTrials(args.DatasetID, index.TrialQuery{
				Status: args.Status,
				Search: args.Search,
				SortBy: args.SortBy,
				Order:  args.Order,
			})
			if !ok {
				return errResult(fmt.Sprintf("dataset %q not found", args.DatasetID))
			}
			all = res.Trials
		} else {
			for _, ds := range s.mgr.ListDatasets() {
				if res, ok := s.mgr.QueryDatasetTrials(ds.ID, index.TrialQuery{
					Status: args.Status,
					Search: args.Search,
					SortBy: args.SortBy,
					Order:  args.Order,
				}); ok {
					all = append(all, res.Trials...)
				}
			}
		}
		total := len(all)
		if offset > total {
			offset = total
		}
		end := offset + limit
		if end > total {
			end = total
		}
		return jsonResult(map[string]any{
			"total":  total,
			"offset": offset,
			"limit":  limit,
			"trials": all[offset:end],
		})

	case "search_trajectories":
		var req search.SearchRequest
		if err := unmarshalArgs(rawArgs, &req); err != nil {
			return errResult(err.Error())
		}
		if req.Limit <= 0 {
			req.Limit = 30
		}
		resp, err := s.mgr.Search(req)
		if err != nil {
			return errResult(err.Error())
		}
		return jsonResult(resp)

	case "analyze_pareto":
		var req analytics.ParetoRequest
		if err := unmarshalArgs(rawArgs, &req); err != nil {
			return errResult(err.Error())
		}
		resp := analytics.ComputePareto(s.mgr.ListAllTrialRecords(), req)
		return jsonResult(resp)

	case "compare_ab":
		var req analytics.ABCompareRequest
		if err := unmarshalArgs(rawArgs, &req); err != nil {
			return errResult(err.Error())
		}
		resp := analytics.ComputeABCompare(s.mgr.ListAllTrialRecords(), req)
		return jsonResult(resp)

	case "analyze_funnel":
		var req analytics.FunnelRequest
		if err := unmarshalArgs(rawArgs, &req); err != nil {
			return errResult(err.Error())
		}
		resp := analytics.ComputeFunnel(s.mgr.ListAllTrialRecords(), req)
		return jsonResult(resp)

	case "get_trial_detail":
		var args struct {
			TrialID  string `json:"trial_id"`
			Section  string `json:"section"`
			ConvID   string `json:"conv_id"`
			MsgRef   string `json:"msg_ref"`
			Offset   int    `json:"offset"`
			Limit    int    `json:"limit"`
			MaxChars int    `json:"max_chars"`
		}
		if err := unmarshalArgs(rawArgs, &args); err != nil {
			return errResult(err.Error())
		}
		rec, ok := s.mgr.GetTrial(args.TrialID)
		if !ok {
			return errResult(fmt.Sprintf("trial %q not found", args.TrialID))
		}
		return s.handleTrialDetail(rec, args.Section, args.ConvID, args.MsgRef, args.Offset, args.Limit, args.MaxChars)

	case "export_tables":
		var args struct {
			OutputDir  string   `json:"output_dir"`
			Format     string   `json:"format"`
			DatasetIDs []string `json:"dataset_ids"`
		}
		if err := unmarshalArgs(rawArgs, &args); err != nil {
			return errResult(err.Error())
		}
		outDir := expandHome(strings.TrimSpace(args.OutputDir))
		if outDir == "" {
			return errResult("output_dir is required")
		}
		tables, ok := s.mgr.ExportTables(args.DatasetIDs)
		if !ok {
			return errResult("requested dataset_ids not found")
		}
		manifest, err := tables.WriteDirectory(outDir, args.Format)
		if err != nil {
			return errResult(err.Error())
		}
		absOut, _ := filepath.Abs(outDir)
		return jsonResult(map[string]any{
			"output_dir": absOut,
			"manifest":   manifest,
		})

	default:
		return errResult(fmt.Sprintf("unknown tool: %s", name))
	}
}

func (s *Server) handleTrialDetail(rec *ir.TrialRecord, section, convID, msgRef string, offset, limit, maxChars int) toolCallResult {
	sec := strings.ToLower(strings.TrimSpace(section))
	if sec == "" {
		sec = "summary"
	}
	switch sec {
	case "summary":
		convs := make([]map[string]any, 0, len(rec.IR.Conversations))
		for _, c := range rec.IR.Conversations {
			convs = append(convs, map[string]any{
				"id":            c.ID,
				"title":         c.Title,
				"is_main":       c.IsMain,
				"message_count": c.MessageCount,
				"segments":      len(c.Segments),
			})
		}
		return jsonResult(map[string]any{
			"summary":       rec.IR.Summary,
			"outcome":       rec.IR.Outcome,
			"conversations": convs,
			"tool_stats":    rec.IR.ToolStats,
			"net_summary":   rec.IR.NetSummary,
			"issue_count":   len(rec.IR.Diagnostics),
		})

	case "conversations":
		convs := make([]map[string]any, 0, len(rec.IR.Conversations))
		for _, c := range rec.IR.Conversations {
			convs = append(convs, map[string]any{
				"id":              c.ID,
				"title":           c.Title,
				"is_main":         c.IsMain,
				"parent_conv_id":  c.ParentConvID,
				"spawn_msg_ref":   c.SpawnMsgRef,
				"collect_msg_ref": c.CollectMsgRef,
				"message_count":   c.MessageCount,
				"segments":        len(c.Segments),
			})
		}
		return jsonResult(map[string]any{"trial_id": rec.IR.Summary.ID, "conversations": convs})

	case "issues":
		return jsonResult(map[string]any{
			"trial_id": rec.IR.Summary.ID,
			"issues":   rec.IR.Diagnostics,
		})

	case "timeline":
		tl, _ := s.mgr.GetTimeline(rec.IR.Summary.ID)
		return jsonResult(tl)

	case "changes":
		ch, _ := s.mgr.GetChanges(rec.IR.Summary.ID)
		// Return compact file summary + patches without duplicating full initial/final file contents.
		type compactFile struct {
			Path           string `json:"path"`
			Status         string `json:"status"`
			Provenance     string `json:"provenance"`
			VerifiedStatus string `json:"verified_status"`
			ReadCount      int    `json:"read_count"`
			EditCount      int    `json:"edit_count"`
			Additions      int    `json:"additions"`
			Deletions      int    `json:"deletions"`
			FirstMsgRef    string `json:"first_msg_ref"`
			LastMsgRef     string `json:"last_msg_ref"`
			FinalPatch     string `json:"final_patch,omitempty"`
		}
		files := make([]compactFile, 0, len(ch.Files))
		for _, f := range ch.Files {
			files = append(files, compactFile{
				Path:           f.Path,
				Status:         f.Status,
				Provenance:     f.Provenance,
				VerifiedStatus: f.VerifiedStatus,
				ReadCount:      f.ReadCount,
				EditCount:      f.EditCount,
				Additions:      f.Additions,
				Deletions:      f.Deletions,
				FirstMsgRef:    f.FirstMsgRef,
				LastMsgRef:     f.LastMsgRef,
				FinalPatch:     clipString(f.FinalPatch, 4000),
			})
		}
		return jsonResult(map[string]any{
			"trial_id":             ch.TrialID,
			"total_steps":          ch.TotalSteps,
			"mutated_files":        ch.MutatedFiles,
			"read_only_files":      ch.ReadOnlyFiles,
			"total_additions":      ch.TotalAdditions,
			"total_deletions":      ch.TotalDeletions,
			"has_workspace_verify": ch.HasWorkspaceVerify,
			"files":                files,
		})

	case "messages":
		if maxChars <= 0 {
			maxChars = 1200
		}
		var targetConv *ir.Conversation
		for i := range rec.IR.Conversations {
			c := &rec.IR.Conversations[i]
			if convID != "" && c.ID == convID {
				targetConv = c
				break
			}
			if convID == "" && c.IsMain {
				targetConv = c
				break
			}
		}
		if targetConv == nil && len(rec.IR.Conversations) > 0 {
			targetConv = &rec.IR.Conversations[0]
		}
		if targetConv == nil {
			return jsonResult(map[string]any{"trial_id": rec.IR.Summary.ID, "messages": []any{}})
		}

		// If exact msg_ref requested, search across all conversations if not in targetConv.
		if msgRef != "" {
			for _, c := range rec.IR.Conversations {
				for _, seg := range c.Segments {
					for _, m := range seg.Messages {
						if m.Ref == msgRef && (convID == "" || c.ID == convID) {
							return jsonResult(map[string]any{
								"trial_id": rec.IR.Summary.ID,
								"conv_id":  c.ID,
								"message":  clipMessage(m, max(maxChars, 8000)),
							})
						}
					}
				}
			}
			return errResult(fmt.Sprintf("msg_ref %q not found in trial %q", msgRef, rec.IR.Summary.ID))
		}

		var flat []ir.Message
		for _, seg := range targetConv.Segments {
			flat = append(flat, seg.Messages...)
		}
		if limit <= 0 {
			limit = 20
		}
		if limit > 100 {
			limit = 100
		}
		if offset < 0 {
			offset = 0
		}
		total := len(flat)
		if offset > total {
			offset = total
		}
		end := offset + limit
		if end > total {
			end = total
		}
		out := make([]ir.Message, 0, end-offset)
		for _, m := range flat[offset:end] {
			out = append(out, clipMessage(m, maxChars))
		}
		return jsonResult(map[string]any{
			"trial_id":       rec.IR.Summary.ID,
			"conv_id":        targetConv.ID,
			"total_messages": total,
			"offset":         offset,
			"limit":          limit,
			"messages":       out,
		})

	default:
		return errResult(fmt.Sprintf("unknown section %q (use summary, conversations, messages, changes, timeline, issues)", section))
	}
}

func clipMessage(m ir.Message, maxChars int) ir.Message {
	cp := m
	cp.Blocks = make([]ir.ContentBlock, len(m.Blocks))
	for i, b := range m.Blocks {
		b.Text = clipString(b.Text, maxChars)
		b.Content = clipString(b.Content, maxChars)
		b.ToolInputRaw = clipString(b.ToolInputRaw, maxChars)
		if b.ToolInput != nil && len(b.ToolInputRaw) >= maxChars {
			b.ToolInput = nil
		}
		cp.Blocks[i] = b
	}
	return cp
}

func clipString(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + fmt.Sprintf("… [truncated %d chars]", len(r)-maxRunes)
}

func unmarshalArgs(raw json.RawMessage, dst any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func jsonResult(v any) toolCallResult {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return errResult("marshal result: " + err.Error())
	}
	return toolCallResult{
		Content: []toolContent{{Type: "text", Text: string(b)}},
	}
}

func errResult(msg string) toolCallResult {
	return toolCallResult{
		Content: []toolContent{{Type: "text", Text: msg}},
		IsError: true,
	}
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

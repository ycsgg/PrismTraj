package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/prismtraj/prismtraj/internal/index"
	"github.com/prismtraj/prismtraj/internal/tools"
)

const ProtocolVersion = "2024-11-05"

// Server implements a pure-Go Model Context Protocol (MCP) server over stdio and Streamable HTTP
// (JSON-RPC 2.0), projecting directly from the single-source internal/tools.Registry.
type Server struct {
	registry *tools.Registry
	scopes   tools.ScopeSet
	version  string
}

// NewServer constructs a full-capability local MCP server (stdio/CLI: read + local_fs scopes).
func NewServer(mgr *index.Manager, version string) *Server {
	return NewServerWithRegistry(tools.NewRegistry(mgr), tools.AllScopes(), version)
}

// NewReadOnlyServer constructs a strict read-only MCP server.
func NewReadOnlyServer(reg *tools.Registry, version string) *Server {
	return NewServerWithRegistry(reg, tools.ReadOnlyScopes(), version)
}

// NewInteractiveServer constructs a safe HTTP MCP server allowing read + non-destructive view curation
// (blocking local_fs tools like mount_dataset / export_tables).
func NewInteractiveServer(reg *tools.Registry, version string) *Server {
	return NewServerWithRegistry(reg, tools.ReadAndCurateScopes(), version)
}

// NewServerWithRegistry constructs an MCP server backed by an existing Registry and scope set.
func NewServerWithRegistry(reg *tools.Registry, scopes tools.ScopeSet, version string) *Server {
	if version == "" {
		version = "0.2.0"
	}
	if len(scopes) == 0 {
		scopes = tools.ReadOnlyScopes()
	}
	return &Server{
		registry: reg,
		scopes:   scopes,
		version:  version,
	}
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

// ServeHTTP handles Streamable HTTP MCP requests (POST /mcp with single or batch JSON-RPC 2.0 body).
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST, OPTIONS")
		http.Error(w, "MCP Streamable HTTP endpoint accepts POST JSON-RPC 2.0", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(&rpcResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: -32700, Message: "read body: " + err.Error()},
		})
		return
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)

	// Support JSON-RPC 2.0 batch arrays as well as single request objects.
	if strings.HasPrefix(trimmed, "[") {
		var rawBatch []json.RawMessage
		if err := json.Unmarshal([]byte(trimmed), &rawBatch); err != nil {
			_ = enc.Encode(&rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: -32700, Message: "parse batch: " + err.Error()},
			})
			return
		}
		var responses []*rpcResponse
		for _, item := range rawBatch {
			if resp := s.handleLine(item); resp != nil {
				responses = append(responses, resp)
			}
		}
		if len(responses) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		_ = enc.Encode(responses)
		return
	}

	resp := s.handleLine([]byte(trimmed))
	if resp == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	_ = enc.Encode(resp)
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
				"tools": s.registry.MCPTools(s.scopes),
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
		callRes := s.registry.Call(params.Name, params.Arguments, s.scopes)
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: toolCallResult{
				Content: []toolContent{{Type: "text", Text: callRes.TextPayload()}},
				IsError: callRes.IsError,
			},
		}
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

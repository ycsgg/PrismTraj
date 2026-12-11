package mcp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prismtraj/prismtraj/internal/index"
	"github.com/prismtraj/prismtraj/internal/tools"
)

func TestMCPStdioLifecycleAndTools(t *testing.T) {
	mgr, err := index.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Create a sample trajectory file
	sampleDir := t.TempDir()
	tracePath := filepath.Join(sampleDir, "chat.jsonl")
	if err := os.WriteFile(tracePath, []byte(`{"role":"user","content":"debug segfault"}`+"\n"+`{"role":"assistant","content":"found null pointer dereference"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := NewServer(mgr, "0.2.0")

	outDir := filepath.Join(t.TempDir(), "exported")
	reqs := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"mount_dataset","arguments":{"path":` + mustJSON(tracePath) + `}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"search_trajectories","arguments":{"query":"segfault"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"export_tables","arguments":{"output_dir":` + mustJSON(outDir) + `,"format":"jsonl"}}}`,
	}

	var out bytes.Buffer
	if err := srv.ServeStdio(strings.NewReader(strings.Join(reqs, "\n")+"\n"), &out); err != nil {
		t.Fatalf("ServeStdio failed: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 5 {
		t.Fatalf("expected 5 JSON-RPC responses (notification produces none), got %d:\n%s", len(lines), out.String())
	}

	// Verify tools/list
	if !strings.Contains(lines[1], "search_trajectories") || !strings.Contains(lines[1], "export_tables") {
		t.Fatalf("unexpected tools/list response: %s", lines[1])
	}
	// Verify search hit by unmarshaling JSON-RPC response payload
	var searchResp struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[3]), &searchResp); err != nil {
		t.Fatalf("unmarshal search response: %v", err)
	}
	if searchResp.Result.IsError || len(searchResp.Result.Content) == 0 || !strings.Contains(searchResp.Result.Content[0].Text, `"total_hits": 1`) {
		t.Fatalf("unexpected search_trajectories response: %s", lines[3])
	}
	// Verify export created manifest.json + trials.jsonl + trials.csv
	for _, fname := range []string{"manifest.json", "trials.jsonl", "trials.csv"} {
		if _, err := os.Stat(filepath.Join(outDir, fname)); err != nil {
			t.Fatalf("expected exported file %s: %v", fname, err)
		}
	}
}

func TestMCPStreamableHTTPReadOnlyScope(t *testing.T) {
	mgr, err := index.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry(mgr)
	srv := NewReadOnlyServer(reg, "0.2.0")

	// 1. tools/list over POST /mcp should include get_trial_digest and exclude mount_dataset.
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "get_trial_digest") || !strings.Contains(body, "verify_citations") {
		t.Fatalf("expected new deep tools in HTTP MCP list: %s", body)
	}
	if strings.Contains(body, `"mount_dataset"`) {
		t.Fatalf("read-only HTTP MCP must not expose mount_dataset: %s", body)
	}

	// 2. Direct call to mount_dataset over read-only HTTP MCP must return isError=true.
	req2 := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"mount_dataset","arguments":{"path":"/tmp"}}}`))
	rec2 := httptest.NewRecorder()
	srv.ServeHTTP(rec2, req2)
	if !strings.Contains(rec2.Body.String(), `"isError":true`) {
		t.Fatalf("expected scope rejection for mount_dataset, got: %s", rec2.Body.String())
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

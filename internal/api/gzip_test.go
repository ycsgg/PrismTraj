package api

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prismtraj/prismtraj/internal/index"
)

func TestGzipMiddlewareCompressesJSONAndSkipsPrecompressed(t *testing.T) {
	mgr, err := index.NewManager(t.TempDir())
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	srv, err := NewServer(mgr)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	// 1. Client accepting gzip receives valid gzipped JSON.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if got := rr.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("expected Content-Encoding=gzip, got %q", got)
	}
	if !strings.Contains(rr.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("expected Vary to include Accept-Encoding, got %q", rr.Header().Get("Vary"))
	}
	gr, err := gzip.NewReader(rr.Body)
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer gr.Close()
	body, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("read gzip body: %v", err)
	}
	var health map[string]any
	if err := json.Unmarshal(body, &health); err != nil {
		t.Fatalf("unmarshal health json: %v (body=%q)", err, string(body))
	}
	if health["status"] != "ok" {
		t.Fatalf("unexpected health status: %+v", health)
	}

	// 2. Client NOT accepting gzip receives plain JSON.
	reqPlain := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rrPlain := httptest.NewRecorder()
	srv.ServeHTTP(rrPlain, reqPlain)
	if got := rrPlain.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("expected no Content-Encoding when client omits Accept-Encoding, got %q", got)
	}
	if err := json.Unmarshal(rrPlain.Body.Bytes(), &health); err != nil {
		t.Fatalf("unmarshal plain health json: %v", err)
	}

	// 3. Precompressed zip export is NOT double-compressed.
	reqZip := httptest.NewRequest(http.MethodGet, "/api/v1/export", nil)
	reqZip.Header.Set("Accept-Encoding", "gzip")
	rrZip := httptest.NewRecorder()
	srv.ServeHTTP(rrZip, reqZip)
	if rrZip.Code != http.StatusOK {
		t.Fatalf("expected 200 for /api/v1/export, got %d", rrZip.Code)
	}
	if got := rrZip.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("expected zip export to skip gzip, got Content-Encoding=%q", got)
	}
	if got := rrZip.Header().Get("Content-Type"); got != "application/zip" {
		t.Fatalf("expected application/zip, got %q", got)
	}

	// 4. Explicit q=0 disables gzip.
	if acceptsGzip("gzip;q=0") {
		t.Fatalf("expected acceptsGzip('gzip;q=0') == false")
	}
	if !acceptsGzip("br, gzip;q=0.8") {
		t.Fatalf("expected acceptsGzip('br, gzip;q=0.8') == true")
	}
}

func TestPreGzippedTrialResponseCacheHitAndInvalidation(t *testing.T) {
	mgr, err := index.NewManager(t.TempDir())
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	srv, err := NewServer(mgr)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	jobDir := filepath.Join(t.TempDir(), "job_gz_cache")
	traceDir := filepath.Join(jobDir, "traces", "tr_gz_1")
	if err := os.MkdirAll(traceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTrace := func(marker string, fileContent string) {
		t.Helper()
		_ = os.WriteFile(filepath.Join(jobDir, "schema.json"), []byte(`{"schema_version":"prismbench.export.v1","job_id":"job_gz_cache"}`), 0o644)
		_ = os.WriteFile(filepath.Join(jobDir, "job.json"), []byte(`{"id":"job_gz_cache","name":"Gzip Cache Job","status":"completed"}`), 0o644)
		_ = os.WriteFile(filepath.Join(jobDir, "trials.jsonl"), []byte(`{"id":"tr_gz_1","job_id":"job_gz_cache","status":"completed","axes":{"model":"m1"}}`+"\n"), 0o644)
		line := `{"seq":1,"ts":"2026-12-09T10:00:00Z","trial_id":"tr_gz_1","stream":"llm","turn":1,"model":"m1","ttft_ms":100,"duration_ms":400,"input_tokens":500,"output_tokens":40,"status_code":200,"request":{"messages":[{"role":"user","parts":[{"type":"text","text":"` + marker + `"}]}]},"response":{"text":"writing file","tool_calls":[{"id":"c1","name":"Write","arguments":"{\"file_path\":\"/workspace/hello.txt\",\"content\":\"` + fileContent + `\"}"}]}}` + "\n"
		if err := os.WriteFile(filepath.Join(traceDir, "llm_trace.jsonl"), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeTrace("version_alpha_marker", "hello_v1")

	ds, err := mgr.MountPath(jobDir, "", "Gzip Cache Test")
	if err != nil {
		t.Fatalf("MountPath: %v", err)
	}

	fetchGzip := func(path string) (rawCompressed []byte, decoded []byte) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s (gzip) returned %d: %s", path, rr.Code, rr.Body.String())
		}
		if got := rr.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("GET %s: expected Content-Encoding=gzip, got %q", path, got)
		}
		if got := rr.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
			t.Fatalf("GET %s: expected application/json, got %q", path, got)
		}
		varyVals := rr.Header().Values("Vary")
		if len(varyVals) != 1 || varyVals[0] != "Accept-Encoding" {
			t.Fatalf("GET %s: expected single Vary=Accept-Encoding, got %v", path, varyVals)
		}
		rawCompressed = append([]byte(nil), rr.Body.Bytes()...)
		gr, err := gzip.NewReader(bytes.NewReader(rawCompressed))
		if err != nil {
			t.Fatalf("GET %s: gzip.NewReader: %v", path, err)
		}
		defer gr.Close()
		decoded, err = io.ReadAll(gr)
		if err != nil {
			t.Fatalf("GET %s: read gunzip: %v", path, err)
		}
		return rawCompressed, decoded
	}

	fetchPlain := func(path string) []byte {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s (plain) returned %d: %s", path, rr.Code, rr.Body.String())
		}
		if got := rr.Header().Get("Content-Encoding"); got != "" {
			t.Fatalf("GET %s (plain): expected no Content-Encoding, got %q", path, got)
		}
		return rr.Body.Bytes()
	}

	endpoints := []string{
		"/api/v1/trials/tr_gz_1/ir",
		"/api/v1/trials/tr_gz_1/timeline",
		"/api/v1/trials/tr_gz_1/changes",
	}

	// 1. First request populates cache; second request returns identical pre-gzipped bytes and matches plain JSON.
	for _, ep := range endpoints {
		gz1, dec1 := fetchGzip(ep)
		gz2, dec2 := fetchGzip(ep)
		if !bytes.Equal(gz1, gz2) {
			t.Fatalf("GET %s: expected identical cached gzipped bytes on repeat hit", ep)
		}
		plain := fetchPlain(ep)
		if !bytes.Equal(dec1, plain) || !bytes.Equal(dec2, plain) {
			t.Fatalf("GET %s: gunzipped payload differs from plain JSON response", ep)
		}
	}

	// Verify v1 content is present in /ir and /changes.
	_, irV1 := fetchGzip("/api/v1/trials/tr_gz_1/ir")
	if !strings.Contains(string(irV1), "version_alpha_marker") {
		t.Fatalf("expected version_alpha_marker in v1 /ir")
	}
	_, chV1 := fetchGzip("/api/v1/trials/tr_gz_1/changes")
	if !strings.Contains(string(chV1), "hello_v1") {
		t.Fatalf("expected hello_v1 in v1 /changes, got: %s", string(chV1))
	}

	// 2. Reload dataset with updated content -> pre-gzipped cache MUST be invalidated.
	writeTrace("version_beta_marker", "hello_v2")
	if _, err := mgr.ReloadDataset(ds.ID); err != nil {
		t.Fatalf("ReloadDataset: %v", err)
	}

	_, irV2 := fetchGzip("/api/v1/trials/tr_gz_1/ir")
	if !strings.Contains(string(irV2), "version_beta_marker") || strings.Contains(string(irV2), "version_alpha_marker") {
		t.Fatalf("expected reloaded /ir to serve fresh content, got: %s", string(irV2))
	}
	_, chV2 := fetchGzip("/api/v1/trials/tr_gz_1/changes")
	if !strings.Contains(string(chV2), "hello_v2") || strings.Contains(string(chV2), "hello_v1") {
		t.Fatalf("expected reloaded /changes to serve fresh content, got: %s", string(chV2))
	}
	// Timeline should also still decode cleanly after reload.
	_, tlV2 := fetchGzip("/api/v1/trials/tr_gz_1/timeline")
	var tlObj map[string]any
	if err := json.Unmarshal(tlV2, &tlObj); err != nil || tlObj["trial_id"] != "tr_gz_1" {
		t.Fatalf("unexpected reloaded /timeline: err=%v body=%s", err, string(tlV2))
	}

	// 3. Delete dataset -> cache invalidated and endpoints return 404.
	if !mgr.DeleteDataset(ds.ID) {
		t.Fatalf("DeleteDataset returned false")
	}
	for _, ep := range endpoints {
		req := httptest.NewRequest(http.MethodGet, ep, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		if rr.Code != http.StatusNotFound {
			t.Fatalf("GET %s after DeleteDataset: expected 404, got %d", ep, rr.Code)
		}
	}
}

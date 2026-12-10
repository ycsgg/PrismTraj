package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prismtraj/prismtraj/internal/index"
)

func TestAPIEndToEnd(t *testing.T) {
	mgr, err := index.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(mgr)
	if err != nil {
		t.Fatal(err)
	}

	doReq := func(method, target string, body *bytes.Buffer, contentType string) *httptest.ResponseRecorder {
		t.Helper()
		var req *http.Request
		if body != nil {
			req = httptest.NewRequest(method, target, body)
		} else {
			req = httptest.NewRequest(method, target, nil)
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}

	// 1. Create a sample PrismBench zip
	zipPath := filepath.Join(t.TempDir(), "sample-export.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	writeEntry := func(name, body string) {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(body))
	}
	writeEntry("schema.json", `{"schema_version":"prismbench.export.v1","job_id":"job_api_1"}`)
	writeEntry("job.json", `{"id":"job_api_1","name":"API Test Job","status":"completed"}`)
	writeEntry("trials.jsonl", `{"id":"tr_api_1","job_id":"job_api_1","group_key":"g1","status":"completed","axes":{"model":"gpt-4.1"},"reward":{"passed":false,"score":0.0}}`+"\n")
	writeEntry("traces/tr_api_1/llm_trace.jsonl",
		`{"seq":1,"ts":"2026-12-09T10:00:00Z","trial_id":"tr_api_1","stream":"llm","turn":1,"model":"gpt-4.1","ttft_ms":200,"duration_ms":900,"input_tokens":3000,"cached_tokens":2700,"output_tokens":50,"status_code":200,"request":{"system":"sys","messages":[{"role":"user","parts":[{"type":"text","text":"hello"}]}]},"response":{"text":"world","tool_calls":[{"id":"c1","name":"Bash","arguments":"{broken_json"}]}}`+"\n"+
			`{"seq":2,"ts":"2026-12-09T10:00:03Z","trial_id":"tr_api_1","stream":"llm","turn":2,"model":"gpt-4.1","ttft_ms":250,"duration_ms":1000,"input_tokens":3200,"cached_tokens":400,"output_tokens":40,"status_code":200,"request":{"system_ref_seq":1,"messages_prefix_ref":{"seq":1,"count":1},"messages_delta":[{"role":"user","parts":[{"type":"tool_result","tool_call_id":"c1","name":"Bash","content":"boom","is_error":true}]}]},"response":{"text":"done"}}`+"\n")
	_ = zw.Close()
	_ = f.Close()

	// 2. Upload via POST /api/v1/datasets/upload
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "sample-export.zip")
	if err != nil {
		t.Fatal(err)
	}
	zipBytes, _ := os.ReadFile(zipPath)
	_, _ = part.Write(zipBytes)
	_ = mw.Close()

	recUp := doReq(http.MethodPost, "/api/v1/datasets/upload", &body, mw.FormDataContentType())
	if recUp.Code != http.StatusOK {
		t.Fatalf("upload failed (%d): %s", recUp.Code, recUp.Body.String())
	}
	var upResp struct {
		Dataset struct {
			ID         string `json:"id"`
			TrialCount int    `json:"trial_count"`
		} `json:"dataset"`
	}
	_ = json.Unmarshal(recUp.Body.Bytes(), &upResp)
	if upResp.Dataset.ID == "" || upResp.Dataset.TrialCount != 1 {
		t.Fatalf("unexpected upload response: %+v", upResp)
	}

	// 3. Query trials with sorting
	recTrials := doReq(http.MethodGet, "/api/v1/datasets/"+upResp.Dataset.ID+"/trials?sort=issues", nil, "")
	if recTrials.Code != http.StatusOK {
		t.Fatalf("trials query failed (%d): %s", recTrials.Code, recTrials.Body.String())
	}

	// 4. Fetch Trial IR, Timeline, Perfetto, Issues, Raw
	for _, ep := range []string{
		"/api/v1/trials/tr_api_1/ir",
		"/api/v1/trials/tr_api_1/timeline",
		"/api/v1/trials/tr_api_1/perfetto.json",
		"/api/v1/trials/tr_api_1/issues",
		"/api/v1/trials/tr_api_1/raw",
	} {
		rec := doReq(http.MethodGet, ep, nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s returned %d: %s", ep, rec.Code, rec.Body.String())
		}
		if ep == "/api/v1/trials/tr_api_1/issues" {
			s := rec.Body.String()
			if !strings.Contains(s, "malformed_tool_args_json") || !strings.Contains(s, "tool_result_is_error") || !strings.Contains(s, "kv_cache_thrash_drop") {
				t.Fatalf("expected malformed_tool_args_json + tool_result_is_error + kv_cache_thrash_drop, got: %s", s)
			}
		}
		if ep == "/api/v1/trials/tr_api_1/perfetto.json" && !strings.Contains(rec.Body.String(), `"traceEvents"`) {
			t.Fatalf("expected traceEvents in perfetto response")
		}
	}

	// 5. Verify cross-trajectory search (POST & GET)
	searchBody := bytes.NewBufferString(`{"query":"boom","only_errors":true}`)
	recSearch := doReq(http.MethodPost, "/api/v1/search", searchBody, "application/json")
	if recSearch.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/search failed (%d): %s", recSearch.Code, recSearch.Body.String())
	}
	if !strings.Contains(recSearch.Body.String(), `"total_hits":2`) || !strings.Contains(recSearch.Body.String(), `"tr_api_1"`) {
		t.Fatalf("unexpected search response: %s", recSearch.Body.String())
	}
	recSearchGet := doReq(http.MethodGet, "/api/v1/search?q=world&block_type=text", nil, "")
	if recSearchGet.Code != http.StatusOK || !strings.Contains(recSearchGet.Body.String(), `"total_hits":1`) {
		t.Fatalf("GET /api/v1/search failed (%d): %s", recSearchGet.Code, recSearchGet.Body.String())
	}

	// 6. Verify Tool / NetDock funnel endpoint
	funnelBody := bytes.NewBufferString(`{"dataset_ids":["` + upResp.Dataset.ID + `"]}`)
	recFunnel := doReq(http.MethodPost, "/api/v1/analytics/funnel", funnelBody, "application/json")
	if recFunnel.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/analytics/funnel failed (%d): %s", recFunnel.Code, recFunnel.Body.String())
	}
	if !strings.Contains(recFunnel.Body.String(), `"Bash"`) || !strings.Contains(recFunnel.Body.String(), `"total_calls":1`) {
		t.Fatalf("unexpected funnel response: %s", recFunnel.Body.String())
	}

	// 7. Verify embedded SPA serves index.html
	recHome := doReq(http.MethodGet, "/", nil, "")
	if recHome.Code != http.StatusOK || !strings.Contains(recHome.Body.String(), "PrismTraj") {
		t.Fatalf("GET / failed (%d)", recHome.Code)
	}

	// 8. Verify idempotent .zip upload deduplication by PrismBench job.id
	var body2 bytes.Buffer
	mw2 := multipart.NewWriter(&body2)
	part2, err := mw2.CreateFormFile("file", "sample-export-v2.zip")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part2.Write(zipBytes)
	_ = mw2.Close()

	recUp2 := doReq(http.MethodPost, "/api/v1/datasets/upload", &body2, mw2.FormDataContentType())
	if recUp2.Code != http.StatusOK {
		t.Fatalf("second upload failed (%d): %s", recUp2.Code, recUp2.Body.String())
	}
	var upResp2 struct {
		Dataset struct {
			ID         string `json:"id"`
			TrialCount int    `json:"trial_count"`
		} `json:"dataset"`
	}
	_ = json.Unmarshal(recUp2.Body.Bytes(), &upResp2)
	if upResp2.Dataset.ID != upResp.Dataset.ID {
		t.Fatalf("expected idempotent dataset ID %q on re-upload of same job_id, got %q", upResp.Dataset.ID, upResp2.Dataset.ID)
	}
	if len(mgr.ListDatasets()) != 1 {
		t.Fatalf("expected 1 deduplicated dataset after re-upload, got %d", len(mgr.ListDatasets()))
	}

	// 9. Verify explicit dataset_key upload deduplication
	uploadWithKey := func(fname, key, content string) string {
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		_ = w.WriteField("dataset_key", key)
		_ = w.WriteField("label", "Keyed Upload")
		p, _ := w.CreateFormFile("file", fname)
		_, _ = p.Write([]byte(content))
		_ = w.Close()
		r := doReq(http.MethodPost, "/api/v1/datasets/upload", &b, w.FormDataContentType())
		if r.Code != http.StatusOK {
			t.Fatalf("keyed upload failed (%d): %s", r.Code, r.Body.String())
		}
		var resp struct {
			Dataset struct {
				ID string `json:"id"`
			} `json:"dataset"`
		}
		_ = json.Unmarshal(r.Body.Bytes(), &resp)
		return resp.Dataset.ID
	}
	kID1 := uploadWithKey("run1.jsonl", "remote-job-42", `{"role":"user","content":"first upload"}`+"\n")
	kID2 := uploadWithKey("run2.jsonl", "remote-job-42", `{"role":"user","content":"second upload"}`+"\n")
	if kID1 != kID2 {
		t.Fatalf("expected same dataset ID for same dataset_key, got %q vs %q", kID1, kID2)
	}
	if len(mgr.ListDatasets()) != 2 {
		t.Fatalf("expected 2 datasets total, got %d", len(mgr.ListDatasets()))
	}

	// 10. Verify POST /api/v1/datasets/{id}/reload picks up fresh files on disk in-place
	liveDir := filepath.Join(t.TempDir(), "job_live_1")
	_ = os.MkdirAll(filepath.Join(liveDir, "traces", "tr_live_1"), 0o755)
	_ = os.WriteFile(filepath.Join(liveDir, "schema.json"), []byte(`{"schema_version":"prismbench.export.v1","job_id":"job_live_1"}`), 0o644)
	_ = os.WriteFile(filepath.Join(liveDir, "job.json"), []byte(`{"id":"job_live_1","name":"Live Job","status":"running"}`), 0o644)
	_ = os.WriteFile(filepath.Join(liveDir, "trials.jsonl"), []byte(`{"id":"tr_live_1","job_id":"job_live_1","status":"running","axes":{"model":"m1"}}`+"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(liveDir, "traces", "tr_live_1", "llm_trace.jsonl"),
		[]byte(`{"seq":1,"ts":"2026-12-09T10:00:00Z","trial_id":"tr_live_1","stream":"llm","turn":1,"model":"m1","duration_ms":100,"request":{"messages":[{"role":"user","parts":[{"type":"text","text":"initial_token"}]}]},"response":{"text":"ok"}}`+"\n"), 0o644)

	mountBody := bytes.NewBufferString(`{"path":` + mustJSON(liveDir) + `}`)
	recMount := doReq(http.MethodPost, "/api/v1/datasets", mountBody, "application/json")
	if recMount.Code != http.StatusOK {
		t.Fatalf("mount live dir failed (%d): %s", recMount.Code, recMount.Body.String())
	}
	var mountResp struct {
		Dataset struct {
			ID         string `json:"id"`
			TrialCount int    `json:"trial_count"`
		} `json:"dataset"`
	}
	_ = json.Unmarshal(recMount.Body.Bytes(), &mountResp)
	if mountResp.Dataset.TrialCount != 1 {
		t.Fatalf("expected 1 trial before reload, got %d", mountResp.Dataset.TrialCount)
	}

	// Simulate running job writing a second trial to disk
	_ = os.MkdirAll(filepath.Join(liveDir, "traces", "tr_live_2"), 0o755)
	_ = os.WriteFile(filepath.Join(liveDir, "trials.jsonl"),
		[]byte(`{"id":"tr_live_1","job_id":"job_live_1","status":"completed","axes":{"model":"m1"},"reward":{"passed":true,"score":1.0}}`+"\n"+
			`{"id":"tr_live_2","job_id":"job_live_1","status":"completed","axes":{"model":"m1"},"reward":{"passed":false,"score":0.0}}`+"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(liveDir, "traces", "tr_live_2", "llm_trace.jsonl"),
		[]byte(`{"seq":1,"ts":"2026-12-09T10:01:00Z","trial_id":"tr_live_2","stream":"llm","turn":1,"model":"m1","duration_ms":120,"request":{"messages":[{"role":"user","parts":[{"type":"text","text":"freshly_reloaded_keyword"}]}]},"response":{"text":"ok"}}`+"\n"), 0o644)

	recReload := doReq(http.MethodPost, "/api/v1/datasets/"+mountResp.Dataset.ID+"/reload", nil, "")
	if recReload.Code != http.StatusOK {
		t.Fatalf("reload failed (%d): %s", recReload.Code, recReload.Body.String())
	}
	var reloadResp struct {
		Dataset struct {
			ID          string `json:"id"`
			TrialCount  int    `json:"trial_count"`
			PassedCount int    `json:"passed_count"`
			FailedCount int    `json:"failed_count"`
		} `json:"dataset"`
	}
	_ = json.Unmarshal(recReload.Body.Bytes(), &reloadResp)
	if reloadResp.Dataset.ID != mountResp.Dataset.ID || reloadResp.Dataset.TrialCount != 2 || reloadResp.Dataset.PassedCount != 1 || reloadResp.Dataset.FailedCount != 1 {
		t.Fatalf("unexpected reload result: %+v", reloadResp.Dataset)
	}

	// Confirm search index also reflects newly reloaded trial
	recFreshSearch := doReq(http.MethodGet, "/api/v1/search?q=freshly_reloaded_keyword", nil, "")
	if recFreshSearch.Code != http.StatusOK || !strings.Contains(recFreshSearch.Body.String(), `"tr_live_2"`) {
		t.Fatalf("expected search index to contain newly reloaded trial, got: %s", recFreshSearch.Body.String())
	}

	// Confirm unknown dataset reload returns 404
	rec404 := doReq(http.MethodPost, "/api/v1/datasets/does_not_exist/reload", nil, "")
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on unknown dataset reload, got %d", rec404.Code)
	}

	// 11. Verify structured export API (zip bundle + single CSV table)
	recExpZip := doReq(http.MethodGet, "/api/v1/datasets/"+mountResp.Dataset.ID+"/export?format=zip", nil, "")
	if recExpZip.Code != http.StatusOK || !strings.Contains(recExpZip.Header().Get("Content-Type"), "application/zip") {
		t.Fatalf("export zip failed (%d): %s", recExpZip.Code, recExpZip.Header().Get("Content-Type"))
	}
	recExpCSV := doReq(http.MethodGet, "/api/v1/datasets/"+mountResp.Dataset.ID+"/export?table=trials&format=csv", nil, "")
	if recExpCSV.Code != http.StatusOK || !strings.Contains(recExpCSV.Body.String(), "tr_live_2") || !strings.Contains(recExpCSV.Body.String(), "axis_model") {
		t.Fatalf("export csv failed (%d): %s", recExpCSV.Code, recExpCSV.Body.String())
	}
}

func mustJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

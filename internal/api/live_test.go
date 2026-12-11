package api

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prismtraj/prismtraj/internal/index"
)

type streamingResponseWriter struct {
	mu           sync.Mutex
	header       http.Header
	status       int
	wroteHeader  bool
	headersReady chan struct{}
	readyOnce    sync.Once
	pw           *io.PipeWriter
}

func newStreamingResponseWriter() (*streamingResponseWriter, *io.PipeReader) {
	pr, pw := io.Pipe()
	return &streamingResponseWriter{
		header:       make(http.Header),
		status:       http.StatusOK,
		headersReady: make(chan struct{}),
		pw:           pw,
	}, pr
}

func (w *streamingResponseWriter) Header() http.Header {
	return w.header
}

func (w *streamingResponseWriter) WriteHeader(code int) {
	w.mu.Lock()
	if !w.wroteHeader {
		w.status = code
		w.wroteHeader = true
		w.readyOnce.Do(func() { close(w.headersReady) })
	}
	w.mu.Unlock()
}

func (w *streamingResponseWriter) Write(p []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.pw.Write(p)
}

func (w *streamingResponseWriter) Flush() {
	w.WriteHeader(http.StatusOK)
}

func (w *streamingResponseWriter) statusAndHeader() (int, http.Header) {
	<-w.headersReady
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.status, w.header.Clone()
}

type sseClient struct {
	status int
	header http.Header
	reader *bufio.Reader
	pr     *io.PipeReader
	cancel context.CancelFunc
	done   chan struct{}
}

func openSSEStream(t *testing.T, srv *Server, path string, acceptEncoding string) *sseClient {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, path, nil).WithContext(ctx)
	if acceptEncoding != "" {
		req.Header.Set("Accept-Encoding", acceptEncoding)
	}
	sw, pr := newStreamingResponseWriter()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer sw.pw.Close()
		srv.ServeHTTP(sw, req)
		sw.readyOnce.Do(func() { close(sw.headersReady) })
	}()
	status, hdr := sw.statusAndHeader()
	return &sseClient{
		status: status,
		header: hdr,
		reader: bufio.NewReader(pr),
		pr:     pr,
		cancel: cancel,
		done:   done,
	}
}

func (c *sseClient) close() {
	c.cancel()
	_ = c.pr.Close()
	<-c.done
}

type sseFrame struct {
	Event string
	Data  index.LiveEvent
}

func readNextSSE(t *testing.T, r *bufio.Reader, timeout time.Duration) sseFrame {
	t.Helper()
	type result struct {
		frame sseFrame
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		var evName string
		var dataLines []string
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				ch <- result{err: err}
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				if evName != "" || len(dataLines) > 0 {
					var payload index.LiveEvent
					if uErr := json.Unmarshal([]byte(strings.Join(dataLines, "\n")), &payload); uErr != nil {
						ch <- result{err: uErr}
						return
					}
					payload.Event = evName
					ch <- result{frame: sseFrame{Event: evName, Data: payload}}
					return
				}
				continue
			}
			if strings.HasPrefix(line, ":") {
				continue // heartbeat comment
			}
			if strings.HasPrefix(line, "event:") {
				evName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			} else if strings.HasPrefix(line, "data:") {
				dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
			}
		}
	}()

	select {
	case res := <-ch:
		if res.err != nil {
			t.Fatalf("readNextSSE error: %v", res.err)
		}
		return res.frame
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for SSE event after %s", timeout)
		return sseFrame{}
	}
}

func TestDatasetEventsSSEEndToEnd(t *testing.T) {
	mgr, err := index.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetWatchInterval(40 * time.Millisecond)

	srv, err := NewServer(mgr)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Mount a local live PrismBench job directory.
	jobDir := filepath.Join(t.TempDir(), "job_sse_live")
	if err := os.MkdirAll(filepath.Join(jobDir, "trials", "tr_001", "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(jobDir, "job.json"), []byte(`{"id":"job_sse_live","name":"SSE Live Job","status":"running"}`), 0o644)
	_ = os.WriteFile(filepath.Join(jobDir, "manifest.lock.json"), []byte(`{"lock_digest":"dig_sse","trials":[{"trial_id":"tr_001","group_key":"g1","axes":{"model":"m1"}},{"trial_id":"tr_002","group_key":"g2","axes":{"model":"m2"}}]}`), 0o644)
	trialsPath := filepath.Join(jobDir, "trials.jsonl")
	_ = os.WriteFile(trialsPath, []byte(`{"id":"tr_001","job_id":"job_sse_live","status":"running","axes":{"model":"m1"}}`+"\n"), 0o644)
	oldTS := time.Now().Add(-10 * time.Second).Truncate(time.Second)
	_ = os.Chtimes(trialsPath, oldTS, oldTS)

	tracePath := filepath.Join(jobDir, "trials", "tr_001", "logs", "llm_trace.jsonl")
	_ = os.WriteFile(tracePath, []byte(`{"seq":1,"ts":"2026-12-10T10:00:00Z","trial_id":"tr_001","stream":"llm","turn":1,"model":"m1","duration_ms":200,"request":{"messages":[{"role":"user","parts":[{"type":"text","text":"step 1"}]}]},"response":{"text":"working"}}`+"\n"), 0o644)

	ds, err := mgr.MountPath(jobDir, "", "SSE Live Job")
	if err != nil {
		t.Fatalf("MountPath: %v", err)
	}
	if !ds.Watchable {
		t.Fatalf("expected Watchable=true on mounted dir")
	}

	// 2. Verify unknown dataset returns 404.
	rr404 := httptest.NewRecorder()
	srv.ServeHTTP(rr404, httptest.NewRequest(http.MethodGet, "/api/v1/datasets/ds_missing/events", nil))
	if rr404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown dataset events, got %d", rr404.Code)
	}

	// 3. Verify uploaded/zip dataset returns 400 (not watchable).
	zipPath := filepath.Join(t.TempDir(), "upload.zip")
	zf, _ := os.Create(zipPath)
	zw := zip.NewWriter(zf)
	w1, _ := zw.Create("schema.json")
	_, _ = w1.Write([]byte(`{"schema_version":"prismbench.export.v1","job_id":"job_up_nw"}`))
	w2, _ := zw.Create("job.json")
	_, _ = w2.Write([]byte(`{"id":"job_up_nw","name":"Uploaded Job","status":"completed"}`))
	w3, _ := zw.Create("trials.jsonl")
	_, _ = w3.Write([]byte(`{"id":"tr_nw_1","job_id":"job_up_nw","status":"completed"}` + "\n"))
	_ = zw.Close()
	_ = zf.Close()

	var upBody bytes.Buffer
	mw := multipart.NewWriter(&upBody)
	part, _ := mw.CreateFormFile("file", "upload.zip")
	zBytes, _ := os.ReadFile(zipPath)
	_, _ = part.Write(zBytes)
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/datasets/upload", &upBody)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	rrUp := httptest.NewRecorder()
	srv.ServeHTTP(rrUp, upReq)
	if rrUp.Code != http.StatusOK {
		t.Fatalf("upload failed (%d): %s", rrUp.Code, rrUp.Body.String())
	}
	var upDecoded struct {
		Dataset struct {
			ID        string `json:"id"`
			Watchable bool   `json:"watchable"`
		} `json:"dataset"`
	}
	_ = json.Unmarshal(rrUp.Body.Bytes(), &upDecoded)
	if upDecoded.Dataset.Watchable {
		t.Fatalf("expected uploaded dataset Watchable=false")
	}

	rr400 := httptest.NewRecorder()
	srv.ServeHTTP(rr400, httptest.NewRequest(http.MethodGet, "/api/v1/datasets/"+upDecoded.Dataset.ID+"/events", nil))
	if rr400.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-watchable uploaded dataset, got %d", rr400.Code)
	}

	// 4. Open SSE stream with explicit Accept-Encoding: gzip (MUST bypass gzip and stream immediately!).
	stream := openSSEStream(t, srv, "/api/v1/datasets/"+ds.ID+"/events", "gzip, deflate")
	if stream.status != http.StatusOK {
		t.Fatalf("expected 200 for SSE stream, got %d", stream.status)
	}
	if ct := stream.header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("expected Content-Type text/event-stream, got %q", ct)
	}
	if ce := stream.header.Get("Content-Encoding"); ce != "" {
		t.Fatalf("expected uncompressed SSE stream (empty Content-Encoding), got %q", ce)
	}

	// 4a. Immediately receives `connected` event.
	connFrame := readNextSSE(t, stream.reader, 2*time.Second)
	if connFrame.Event != "connected" || connFrame.Data.DatasetID != ds.ID || !connFrame.Data.Watchable || !connFrame.Data.HasRunning {
		t.Fatalf("unexpected connected frame: %+v", connFrame)
	}
	if mgr.ActiveWatcherCount() != 1 {
		t.Fatalf("expected 1 active watcher, got %d", mgr.ActiveWatcherCount())
	}

	// 4b. Append a new turn to trials/tr_001/logs/llm_trace.jsonl -> emits dataset.changed with changed_trials:["tr_001"].
	f, err := os.OpenFile(tracePath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"seq":2,"ts":"2026-12-10T10:00:05Z","trial_id":"tr_001","stream":"llm","turn":2,"model":"m1","duration_ms":250,"request":{"messages_prefix_ref":{"seq":1,"count":1},"messages_delta":[{"role":"user","parts":[{"type":"text","text":"step 2 live"}]}]},"response":{"text":"still going"}}` + "\n")
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}

	turnFrame := readNextSSE(t, stream.reader, 2*time.Second)
	if turnFrame.Event != "dataset.changed" {
		t.Fatalf("expected dataset.changed, got %+v", turnFrame)
	}
	if len(turnFrame.Data.ChangedTrials) != 1 || turnFrame.Data.ChangedTrials[0] != "tr_001" {
		t.Fatalf("expected changed_trials=[tr_001], got %+v", turnFrame.Data)
	}
	if !turnFrame.Data.HasRunning {
		t.Fatalf("expected has_running=true while tr_001 is still running")
	}

	// Verify /ir reflects 2 turns now.
	tr1, ok := mgr.GetTrial("tr_001")
	if !ok || tr1.IR.Summary.Metrics.Turns != 2 {
		t.Fatalf("expected tr_001 to have 2 turns after SSE reload, got %+v", tr1)
	}

	// 4c. Write trials/tr_001/reward.json (newer than stale trials.jsonl) -> flips to passed, has_running=false!
	if err := os.WriteFile(filepath.Join(jobDir, "trials", "tr_001", "reward.json"), []byte(`{"passed":true,"score":1.0}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rewardFrame := readNextSSE(t, stream.reader, 2*time.Second)
	if rewardFrame.Event != "dataset.changed" || len(rewardFrame.Data.ChangedTrials) != 1 || rewardFrame.Data.ChangedTrials[0] != "tr_001" {
		t.Fatalf("expected changed_trials=[tr_001] on reward.json write, got %+v", rewardFrame)
	}
	if rewardFrame.Data.HasRunning {
		t.Fatalf("expected has_running=false after reward.json flipped tr_001 to passed")
	}
	if rewardFrame.Data.Dataset == nil || rewardFrame.Data.Dataset.PassedCount != 1 {
		t.Fatalf("expected PassedCount=1, got %+v", rewardFrame.Data.Dataset)
	}

	// 4d. Create a brand new trial dir trials/tr_002/logs/llm_trace.jsonl -> emits added_trials:["tr_002"].
	if err := os.MkdirAll(filepath.Join(jobDir, "trials", "tr_002", "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jobDir, "trials", "tr_002", "logs", "llm_trace.jsonl"),
		[]byte(`{"seq":1,"ts":"2026-12-10T10:01:00Z","trial_id":"tr_002","stream":"llm","turn":1,"model":"m2","duration_ms":150,"request":{"messages":[{"role":"user","parts":[{"type":"text","text":"new trial"}]}]},"response":{"text":"hello"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	addedSeen := false
	deadline := time.Now().Add(2 * time.Second)
	for !addedSeen && time.Now().Before(deadline) {
		frame := readNextSSE(t, stream.reader, 2*time.Second)
		for _, id := range frame.Data.AddedTrials {
			if id == "tr_002" {
				addedSeen = true
				break
			}
		}
	}
	if !addedSeen {
		t.Fatalf("expected added_trials to contain tr_002")
	}

	// 5. Disconnect SSE client and verify active watcher count returns to 0!
	stream.close()

	waitDeadline := time.Now().Add(2 * time.Second)
	for mgr.ActiveWatcherCount() != 0 && time.Now().Before(waitDeadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if got := mgr.ActiveWatcherCount(); got != 0 {
		t.Fatalf("expected active watcher count to return to 0 after client disconnect, got %d", got)
	}
}

func TestDatasetEventsSSEDeleteAndSingleFileWatch(t *testing.T) {
	mgr, err := index.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetWatchInterval(35 * time.Millisecond)

	srv, err := NewServer(mgr)
	if err != nil {
		t.Fatal(err)
	}

	// Mount a single local JSONL file (SourceFile -> Watchable=true).
	filePath := filepath.Join(t.TempDir(), "session.jsonl")
	initial := `{"task_id":"single_1","messages":[{"role":"user","content":"hello"}]}` + "\n"
	if err := os.WriteFile(filePath, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	ds, err := mgr.MountPath(filePath, "", "Single File")
	if err != nil {
		t.Fatalf("MountPath single file: %v", err)
	}
	if !ds.Watchable {
		t.Fatalf("expected Watchable=true for local file")
	}

	stream := openSSEStream(t, srv, "/api/v1/datasets/"+ds.ID+"/events", "gzip")
	defer stream.close()

	conn := readNextSSE(t, stream.reader, 2*time.Second)
	if conn.Event != "connected" || conn.Data.ChangedTrials == nil || conn.Data.AddedTrials == nil || conn.Data.RemovedTrials == nil {
		t.Fatalf("expected non-nil arrays in connected event, got %+v", conn)
	}

	// Update file on disk -> emits dataset.changed.
	updated := `{"task_id":"single_1","messages":[{"role":"user","content":"hello"},{"role":"assistant","content":"world"}]}` + "\n"
	if err := os.WriteFile(filePath, []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
	chg := readNextSSE(t, stream.reader, 2*time.Second)
	if chg.Event != "dataset.changed" || len(chg.Data.ChangedTrials) != 1 {
		t.Fatalf("expected dataset.changed with 1 changed trial, got %+v", chg)
	}
	if chg.Data.AddedTrials == nil || chg.Data.RemovedTrials == nil {
		t.Fatalf("expected non-nil empty slices for added/removed trials, got %+v", chg.Data)
	}

	// Delete dataset -> emits dataset.deleted and stops watcher.
	if !mgr.DeleteDataset(ds.ID) {
		t.Fatalf("DeleteDataset returned false")
	}
	del := readNextSSE(t, stream.reader, 2*time.Second)
	if del.Event != "dataset.deleted" || del.Data.DatasetID != ds.ID {
		t.Fatalf("expected dataset.deleted for %q, got %+v", ds.ID, del)
	}
	if got := mgr.ActiveWatcherCount(); got != 0 {
		t.Fatalf("expected 0 active watchers after delete, got %d", got)
	}
}

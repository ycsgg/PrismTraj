package index

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/prismtraj/prismtraj/internal/ir"
	"github.com/prismtraj/prismtraj/internal/search"
)

func createLivePrismBenchJobDir(t *testing.T, root, jobID string) string {
	t.Helper()
	jobDir := filepath.Join(root, jobID)
	for _, tid := range []string{"tr_001", "tr_002"} {
		if err := os.MkdirAll(filepath.Join(jobDir, "trials", tid, "logs"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile := func(rel, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(jobDir, filepath.FromSlash(rel)), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("job.json", `{"id":"`+jobID+`","name":"Live Test Job","status":"running"}`)
	writeFile("manifest.lock.json", `{"lock_digest":"dig_live","trials":[{"trial_id":"tr_001","group_key":"g1","axes":{"model":"m1"}},{"trial_id":"tr_002","group_key":"g1","axes":{"model":"m1"}},{"trial_id":"tr_003","group_key":"g2","axes":{"model":"m2"}}]}`)

	trialsJSONL := `{"id":"tr_001","job_id":"` + jobID + `","status":"running","axes":{"model":"m1"}}` + "\n" +
		`{"id":"tr_002","job_id":"` + jobID + `","status":"completed","axes":{"model":"m1"},"reward":{"passed":true,"score":1.0}}` + "\n"
	writeFile("trials.jsonl", trialsJSONL)
	// Ensure trials.jsonl has an older timestamp so subsequent reward.json writes are strictly newer.
	oldTS := time.Now().Add(-10 * time.Second).Truncate(time.Second)
	_ = os.Chtimes(filepath.Join(jobDir, "trials.jsonl"), oldTS, oldTS)

	writeFile("trials/tr_001/logs/llm_trace.jsonl",
		`{"seq":1,"ts":"2026-12-10T10:00:00Z","trial_id":"tr_001","stream":"llm","turn":1,"model":"m1","ttft_ms":100,"duration_ms":400,"input_tokens":500,"output_tokens":40,"cost_native":0.002,"currency":"USD","status_code":200,"request":{"messages":[{"role":"user","parts":[{"type":"text","text":"initial_alpha_token"}]}]},"response":{"text":"working","tool_calls":[{"id":"c1","name":"Write","arguments":"{\"file_path\":\"/workspace/a.txt\",\"content\":\"v1\"}"}]}}`+"\n")
	writeFile("trials/tr_002/logs/llm_trace.jsonl",
		`{"seq":1,"ts":"2026-12-10T10:00:00Z","trial_id":"tr_002","stream":"llm","turn":1,"model":"m1","ttft_ms":120,"duration_ms":300,"input_tokens":400,"output_tokens":30,"cost_native":0.001,"currency":"USD","status_code":200,"request":{"messages":[{"role":"user","parts":[{"type":"text","text":"untouched_beta_token"}]}]},"response":{"text":"done","tool_calls":[{"id":"c2","name":"Write","arguments":"{\"file_path\":\"/workspace/b.txt\",\"content\":\"stable\"}"}]}}`+"\n")

	return jobDir
}

func TestReloadTrialsPreservesUntouchedCachesAndUpdatesTarget(t *testing.T) {
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	jobDir := createLivePrismBenchJobDir(t, t.TempDir(), "job_inc_01")

	ds, err := mgr.MountPath(jobDir, "", "Live Inc Job")
	if err != nil {
		t.Fatalf("MountPath: %v", err)
	}
	if !ds.Watchable {
		t.Fatalf("expected Watchable=true for local dir")
	}
	if ds.TrialCount != 2 || ds.PassedCount != 1 || ds.FailedCount != 0 {
		t.Fatalf("unexpected initial summary: %+v", ds)
	}

	// Warm caches for BOTH tr_001 and tr_002 (IR, timeline, changes, pre-gzipped bytes).
	for _, tid := range []string{"tr_001", "tr_002"} {
		if _, ok := mgr.GetChanges(tid); !ok {
			t.Fatalf("GetChanges(%s) failed", tid)
		}
		if _, ok, err := mgr.GetGzippedIR(tid); !ok || err != nil {
			t.Fatalf("GetGzippedIR(%s) failed: ok=%v err=%v", tid, ok, err)
		}
		if _, ok, err := mgr.GetGzippedTimeline(tid); !ok || err != nil {
			t.Fatalf("GetGzippedTimeline(%s) failed: ok=%v err=%v", tid, ok, err)
		}
		if _, ok, err := mgr.GetGzippedChanges(tid); !ok || err != nil {
			t.Fatalf("GetGzippedChanges(%s) failed: ok=%v err=%v", tid, ok, err)
		}
	}

	// Capture exact cache pointers for untouched tr_002 before incremental reload.
	mgr.mu.RLock()
	tr2RecBefore := mgr.trials["tr_002"]
	tr2TLBefore := mgr.timelines["tr_002"]
	tr2ChangesBefore := mgr.changes["tr_002"]
	tr2GzipBefore := mgr.gzipCache["tr_002"]
	mgr.mu.RUnlock()

	if tr2ChangesBefore == nil || tr2GzipBefore == nil || len(tr2GzipBefore.ir) == 0 {
		t.Fatalf("expected tr_002 caches to be warm before ReloadTrials")
	}

	// Append turn 2 to tr_001 and write reward.json newer than stale trials.jsonl ("running").
	f, err := os.OpenFile(filepath.Join(jobDir, "trials", "tr_001", "logs", "llm_trace.jsonl"), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"seq":2,"ts":"2026-12-10T10:00:05Z","trial_id":"tr_001","stream":"llm","turn":2,"model":"m1","ttft_ms":110,"duration_ms":500,"input_tokens":600,"output_tokens":50,"cost_native":0.003,"currency":"USD","status_code":200,"request":{"messages_prefix_ref":{"seq":1,"count":1},"messages_delta":[{"role":"user","parts":[{"type":"text","text":"fresh_incremental_keyword"}]}]},"response":{"text":"all fixed"}}` + "\n")
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	rewardPath := filepath.Join(jobDir, "trials", "tr_001", "reward.json")
	if err := os.WriteFile(rewardPath, []byte(`{"passed":true,"score":1.0}`), 0o644); err != nil {
		t.Fatal(err)
	}

	ev, err := mgr.ReloadTrials(ds.ID, []string{"tr_001"}, nil, nil)
	if err != nil {
		t.Fatalf("ReloadTrials: %v", err)
	}
	if ev.Event != "dataset.changed" {
		t.Fatalf("expected dataset.changed, got %q", ev.Event)
	}
	if len(ev.ChangedTrials) != 1 || ev.ChangedTrials[0] != "tr_001" {
		t.Fatalf("expected ChangedTrials=[tr_001], got %v", ev.ChangedTrials)
	}
	if ev.HasRunning {
		t.Fatalf("expected HasRunning=false after newer reward.json flipped tr_001 to passed")
	}
	if ev.Dataset == nil || ev.Dataset.PassedCount != 2 || ev.Dataset.TrialCount != 2 {
		t.Fatalf("unexpected updated dataset summary: %+v", ev.Dataset)
	}

	// Verify tr_002's TrialRecord, Timeline, Changes, and GzipCache pointers are 100% preserved!
	mgr.mu.RLock()
	tr2RecAfter := mgr.trials["tr_002"]
	tr2TLAfter := mgr.timelines["tr_002"]
	tr2ChangesAfter := mgr.changes["tr_002"]
	tr2GzipAfter := mgr.gzipCache["tr_002"]
	tr1ChangesAfter := mgr.changes["tr_001"]
	tr1GzipAfter := mgr.gzipCache["tr_001"]
	mgr.mu.RUnlock()

	if tr2RecAfter != tr2RecBefore || tr2TLAfter != tr2TLBefore || tr2ChangesAfter != tr2ChangesBefore || tr2GzipAfter != tr2GzipBefore {
		t.Fatalf("expected untouched tr_002 caches to be 100%% preserved across ReloadTrials")
	}
	if tr1ChangesAfter != nil || tr1GzipAfter != nil {
		t.Fatalf("expected changed tr_001 lazy caches (changes & gzip) to be invalidated")
	}

	// Verify tr_001 IR, timeline, and search index reflect the new turn and passed status.
	tr1, ok := mgr.GetTrial("tr_001")
	if !ok {
		t.Fatalf("tr_001 missing")
	}
	if tr1.IR.Summary.DisplayStatus != ir.StatusPassed || tr1.IR.Summary.Metrics.Turns != 2 {
		t.Fatalf("expected tr_001 passed with 2 turns, got status=%q turns=%d", tr1.IR.Summary.DisplayStatus, tr1.IR.Summary.Metrics.Turns)
	}
	tl1, ok := mgr.GetTimeline("tr_001")
	if !ok || tl1 == nil || len(tl1.KVCache) != 2 {
		t.Fatalf("expected tr_001 timeline with 2 KV points, got %+v", tl1)
	}
	searchRes, err := mgr.Search(search.SearchRequest{Query: "fresh_incremental_keyword"})
	if err != nil || searchRes.TotalHits == 0 || searchRes.Hits[0].TrialID != "tr_001" {
		t.Fatalf("expected search index updated for tr_001, got err=%v res=%+v", err, searchRes)
	}
	// Untouched tr_002 must still be searchable!
	searchRes2, err := mgr.Search(search.SearchRequest{Query: "untouched_beta_token"})
	if err != nil || searchRes2.TotalHits == 0 || searchRes2.Hits[0].TrialID != "tr_002" {
		t.Fatalf("expected untouched tr_002 still searchable, got err=%v res=%+v", err, searchRes2)
	}
}

func TestReloadTrialsPreservesDisambiguatedIDs(t *testing.T) {
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir1 := createLivePrismBenchJobDir(t, t.TempDir(), "job_clash_a")
	dir2 := createLivePrismBenchJobDir(t, t.TempDir(), "job_clash_b")

	if _, err := mgr.MountPath(dir1, "", "Job A"); err != nil {
		t.Fatal(err)
	}
	ds2, err := mgr.MountPath(dir2, "", "Job B")
	if err != nil {
		t.Fatal(err)
	}

	expectedDisambig := ds2.ID + "__tr_001"
	if _, ok := mgr.GetTrial(expectedDisambig); !ok {
		t.Fatalf("expected disambiguated trial ID %q", expectedDisambig)
	}

	// Write reward.json in dir2's tr_001 and reload raw "tr_001" in ds2.
	if err := os.WriteFile(filepath.Join(dir2, "trials", "tr_001", "reward.json"), []byte(`{"passed":false,"score":0.0}`), 0o644); err != nil {
		t.Fatal(err)
	}

	ev, err := mgr.ReloadTrials(ds2.ID, []string{"tr_001"}, nil, nil)
	if err != nil {
		t.Fatalf("ReloadTrials ds2: %v", err)
	}
	if len(ev.ChangedTrials) != 1 || ev.ChangedTrials[0] != expectedDisambig {
		t.Fatalf("expected resolved disambiguated ID %q, got %v", expectedDisambig, ev.ChangedTrials)
	}
	rec, ok := mgr.GetTrial(expectedDisambig)
	if !ok || rec.IR.Summary.DisplayStatus != ir.StatusFailed {
		t.Fatalf("expected disambiguated trial to be failed, got ok=%v status=%v", ok, rec.IR.Summary.DisplayStatus)
	}
	// ds1's tr_001 must remain untouched (still running).
	rec1, ok := mgr.GetTrial("tr_001")
	if !ok || rec1.IR.Summary.DisplayStatus != ir.StatusRunning {
		t.Fatalf("expected ds1 tr_001 untouched (running), got ok=%v status=%v", ok, rec1.IR.Summary.DisplayStatus)
	}
}

func TestWatchDatasetLifecycleAndDeleteBroadcast(t *testing.T) {
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetWatchInterval(30 * time.Millisecond)

	jobDir := createLivePrismBenchJobDir(t, t.TempDir(), "job_watch_life")
	ds, err := mgr.MountPath(jobDir, "", "Watch Lifecycle")
	if err != nil {
		t.Fatal(err)
	}
	if mgr.ActiveWatcherCount() != 0 {
		t.Fatalf("expected 0 watchers before any subscriber, got %d", mgr.ActiveWatcherCount())
	}

	ctx1, cancel1 := context.WithCancel(context.Background())
	ch1, init1, err := mgr.WatchDataset(ctx1, ds.ID)
	if err != nil {
		t.Fatalf("WatchDataset 1: %v", err)
	}
	if init1.Event != "connected" || !init1.HasRunning || !init1.Watchable {
		t.Fatalf("unexpected initial connected event: %+v", init1)
	}
	if mgr.ActiveWatcherCount() != 1 {
		t.Fatalf("expected 1 active watcher, got %d", mgr.ActiveWatcherCount())
	}

	// Second subscriber shares the same watcher.
	ctx2, cancel2 := context.WithCancel(context.Background())
	ch2, _, err := mgr.WatchDataset(ctx2, ds.ID)
	if err != nil {
		t.Fatalf("WatchDataset 2: %v", err)
	}
	if mgr.ActiveWatcherCount() != 1 {
		t.Fatalf("expected 1 shared watcher for 2 subscribers, got %d", mgr.ActiveWatcherCount())
	}

	// Cancel first subscriber -> watcher must stay alive for second subscriber.
	cancel1()
	time.Sleep(40 * time.Millisecond)
	if mgr.ActiveWatcherCount() != 1 {
		t.Fatalf("expected watcher to stay alive while 2nd subscriber active, got %d", mgr.ActiveWatcherCount())
	}
	// Drain ch1 to ensure it closed.
	select {
	case _, open := <-ch1:
		if open {
			t.Fatalf("expected ch1 to close on cancel")
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for ch1 close")
	}

	// DeleteDataset while ch2 is active -> emits dataset.deleted and stops watcher.
	if !mgr.DeleteDataset(ds.ID) {
		t.Fatalf("DeleteDataset returned false")
	}
	select {
	case ev, open := <-ch2:
		if !open || ev.Event != "dataset.deleted" || ev.DatasetID != ds.ID {
			t.Fatalf("expected dataset.deleted event, got open=%v ev=%+v", open, ev)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for dataset.deleted")
	}
	cancel2()
	if mgr.ActiveWatcherCount() != 0 {
		t.Fatalf("expected 0 watchers after DeleteDataset, got %d", mgr.ActiveWatcherCount())
	}
}

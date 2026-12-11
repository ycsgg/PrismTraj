package index

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/prismtraj/prismtraj/internal/adapter"
	"github.com/prismtraj/prismtraj/internal/ir"
	"github.com/prismtraj/prismtraj/internal/search"
)

// ErrDatasetNotWatchable is returned when attempting to watch a non-watchable dataset (e.g. upload or zip).
var ErrDatasetNotWatchable = errors.New("dataset is not watchable")

// LiveEvent is emitted over SSE by GET /api/v1/datasets/{id}/events.
type LiveEvent struct {
	Event           string             `json:"-"` // "connected" | "dataset.changed" | "dataset.deleted"
	DatasetID       string             `json:"dataset_id"`
	Watchable       bool               `json:"watchable,omitempty"`
	ChangedTrials   []string           `json:"changed_trials"`
	AddedTrials     []string           `json:"added_trials"`
	RemovedTrials   []string           `json:"removed_trials"`
	MetadataChanged bool               `json:"metadata_changed,omitempty"`
	HasRunning      bool               `json:"has_running"`
	Dataset         *ir.DatasetSummary `json:"dataset,omitempty"`
	TS              time.Time          `json:"ts"`
}

// SetWatchInterval configures the polling interval used by newly started dataset watchers.
func (m *Manager) SetWatchInterval(d time.Duration) {
	if d <= 0 {
		return
	}
	m.watchMu.Lock()
	m.watchInterval = d
	m.watchMu.Unlock()
}

// ActiveWatcherCount returns the number of currently active dataset filesystem watchers.
func (m *Manager) ActiveWatcherCount() int {
	m.watchMu.Lock()
	n := len(m.watchers)
	m.watchMu.Unlock()
	return n
}

func datasetHasRunningLocked(b *ir.DatasetBundle) bool {
	if b == nil {
		return false
	}
	for _, tr := range b.Trials {
		if tr != nil && tr.IR != nil && tr.IR.Summary.DisplayStatus == ir.StatusRunning {
			return true
		}
	}
	return false
}

// ReloadTrials incrementally reloads ONLY the specified changed/added/removed raw trial IDs
// in a local PrismBench dataset, preserving all untouched trials' cached IR, timeline, changes,
// pre-gzipped payloads, and search index entries.
func (m *Manager) ReloadTrials(dsID string, changedRawIDs, addedRawIDs, removedRawIDs []string) (*LiveEvent, error) {
	m.mu.RLock()
	existing, ok := m.datasets[dsID]
	if !ok {
		m.mu.RUnlock()
		return nil, fmt.Errorf("%w: %s", ErrDatasetNotFound, dsID)
	}
	sourcePath := existing.Summary.SourcePath
	m.mu.RUnlock()

	removedSet := make(map[string]bool, len(removedRawIDs))
	dedupRemoved := make([]string, 0, len(removedRawIDs))
	for _, id := range removedRawIDs {
		id = strings.TrimSpace(id)
		if id != "" && !removedSet[id] {
			removedSet[id] = true
			dedupRemoved = append(dedupRemoved, id)
		}
	}

	toParseSeen := make(map[string]bool, len(changedRawIDs)+len(addedRawIDs))
	toParse := make([]string, 0, len(changedRawIDs)+len(addedRawIDs))
	for _, id := range addedRawIDs {
		id = strings.TrimSpace(id)
		if id != "" && !removedSet[id] && !toParseSeen[id] {
			toParseSeen[id] = true
			toParse = append(toParse, id)
		}
	}
	for _, id := range changedRawIDs {
		id = strings.TrimSpace(id)
		if id != "" && !removedSet[id] && !toParseSeen[id] {
			toParseSeen[id] = true
			toParse = append(toParse, id)
		}
	}

	jobSummary, parsedRecs, err := adapter.ReloadPrismBenchTrials(sourcePath, dsID, toParse)
	if err != nil {
		return nil, err
	}
	prepared := prepareTrialArtifacts(parsedRecs)

	m.mu.Lock()
	defer m.mu.Unlock()

	bundle, ok := m.datasets[dsID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrDatasetNotFound, dsID)
	}

	disambigPrefix := dsID + "__"
	rawToResolved := make(map[string]string, len(bundle.Trials))
	resolvedIdx := make(map[string]int, len(bundle.Trials))
	for i, tr := range bundle.Trials {
		if tr == nil || tr.IR == nil {
			continue
		}
		tid := tr.IR.Summary.ID
		raw := strings.TrimPrefix(tid, disambigPrefix)
		rawToResolved[raw] = tid
		resolvedIdx[tid] = i
	}

	removedResolved := make([]string, 0, len(dedupRemoved))
	removedResolvedSet := make(map[string]bool, len(dedupRemoved))
	for _, rawID := range dedupRemoved {
		tid, found := rawToResolved[rawID]
		if !found {
			if _, direct := resolvedIdx[rawID]; direct {
				tid = rawID
				found = true
			}
		}
		if !found || removedResolvedSet[tid] {
			continue
		}
		delete(m.trials, tid)
		delete(m.timelines, tid)
		delete(m.changes, tid)
		delete(m.gzipCache, tid)
		removedResolved = append(removedResolved, tid)
		removedResolvedSet[tid] = true
	}

	// Copy bundle.Trials into a fresh slice so concurrent readers holding a reference to the old slice never race.
	newTrials := make([]*ir.TrialRecord, 0, len(bundle.Trials)+len(parsedRecs))
	newResolvedIdx := make(map[string]int, len(bundle.Trials)+len(parsedRecs))
	for _, tr := range bundle.Trials {
		if tr == nil || tr.IR == nil {
			continue
		}
		tid := tr.IR.Summary.ID
		if removedResolvedSet[tid] {
			continue
		}
		newResolvedIdx[tid] = len(newTrials)
		newTrials = append(newTrials, tr)
	}

	changedResolved := make([]string, 0, len(parsedRecs))
	addedResolved := make([]string, 0, len(parsedRecs))
	searchPrepared := make([]*search.PreparedTrial, 0, len(parsedRecs))
	searchResolvedIDs := make([]string, 0, len(parsedRecs))

	for i, rec := range parsedRecs {
		if rec == nil || rec.IR == nil {
			continue
		}
		rawID := rec.IR.Summary.ID
		tid := rawID
		if oldTID, existed := rawToResolved[rawID]; existed && !removedResolvedSet[oldTID] {
			tid = oldTID
		} else if existingOther, clash := m.trials[tid]; clash && existingOther.IR.Summary.DatasetID != dsID {
			tid = disambigPrefix + rawID
		}

		rec.IR.Summary.ID = tid
		rec.IR.Summary.DatasetID = dsID
		tl := prepared.timelines[i]
		if tl != nil {
			tl.TrialID = tid
		}

		m.trials[tid] = rec
		m.timelines[tid] = tl
		delete(m.changes, tid)
		delete(m.gzipCache, tid)

		searchPrepared = append(searchPrepared, prepared.searchIdx[i])
		searchResolvedIDs = append(searchResolvedIDs, tid)

		if idx, exists := newResolvedIdx[tid]; exists {
			newTrials[idx] = rec
			changedResolved = append(changedResolved, tid)
		} else {
			newResolvedIdx[tid] = len(newTrials)
			newTrials = append(newTrials, rec)
			addedResolved = append(addedResolved, tid)
		}
	}

	if len(removedResolved) > 0 {
		m.searchEng.RemoveTrials(removedResolved)
	}
	if len(searchPrepared) > 0 {
		m.searchEng.IndexPreparedBatch(searchPrepared, searchResolvedIDs)
	}

	bundle.Trials = newTrials

	// Recompute totals across bundle.Trials and allocate fresh Jobs slice & FileTree.
	var passedCount, failedCount, evaluatedCount int
	var totalCost float64
	currency := ""
	for _, tr := range bundle.Trials {
		sum := tr.IR.Summary
		switch sum.DisplayStatus {
		case ir.StatusPassed:
			passedCount++
		case ir.StatusFailed, ir.StatusAbandoned:
			failedCount++
		case ir.StatusEvaluated:
			evaluatedCount++
		}
		totalCost += sum.Metrics.CostNative
		if sum.Metrics.Currency != "" {
			if currency == "" {
				currency = sum.Metrics.Currency
			} else if currency != sum.Metrics.Currency {
				currency = "MIXED"
			}
		}
	}
	if currency == "" {
		currency = "USD"
	}

	if len(bundle.Jobs) > 0 {
		newJobs := make([]ir.JobSummary, len(bundle.Jobs))
		copy(newJobs, bundle.Jobs)
		if len(newJobs) == 1 {
			if jobSummary.ID != "" {
				newJobs[0].ID = jobSummary.ID
			}
			if jobSummary.Name != "" {
				newJobs[0].Name = jobSummary.Name
			}
			if jobSummary.Description != "" {
				newJobs[0].Description = jobSummary.Description
			}
			if jobSummary.Status != "" {
				newJobs[0].Status = jobSummary.Status
			}
			if jobSummary.ManifestDigest != "" {
				newJobs[0].ManifestDigest = jobSummary.ManifestDigest
			}
			if len(jobSummary.AxesOrder) > 0 {
				newJobs[0].AxesOrder = jobSummary.AxesOrder
			}
			newJobs[0].TrialCount = len(bundle.Trials)
			newJobs[0].PassedCount = passedCount
			newJobs[0].FailedCount = failedCount
			newJobs[0].EvaluatedCount = evaluatedCount
		}
		bundle.Jobs = newJobs
	} else if jobSummary.ID != "" {
		jobSummary.TrialCount = len(bundle.Trials)
		jobSummary.PassedCount = passedCount
		jobSummary.FailedCount = failedCount
		jobSummary.EvaluatedCount = evaluatedCount
		bundle.Jobs = []ir.JobSummary{jobSummary}
	}

	bundle.Summary.JobCount = len(bundle.Jobs)
	bundle.Summary.TrialCount = len(bundle.Trials)
	bundle.Summary.PassedCount = passedCount
	bundle.Summary.FailedCount = failedCount
	bundle.Summary.EvaluatedCount = evaluatedCount
	bundle.Summary.TotalCostNative = math.Round(totalCost*1000000) / 1000000
	bundle.Summary.Currency = currency
	bundle.Summary.LoadedAt = time.Now().UTC()

	bundle.Tree = adapter.BuildFileTree(bundle.Summary.Label, bundle.Trials)
	syncTreeTrialIDs(bundle.Tree, bundle.Trials)

	sort.Strings(changedResolved)
	sort.Strings(addedResolved)
	sort.Strings(removedResolved)

	summaryCopy := bundle.Summary
	return &LiveEvent{
		Event:         "dataset.changed",
		DatasetID:     dsID,
		Watchable:     summaryCopy.Watchable,
		ChangedTrials: changedResolved,
		AddedTrials:   addedResolved,
		RemovedTrials: removedResolved,
		HasRunning:    datasetHasRunningLocked(bundle),
		Dataset:       &summaryCopy,
		TS:            time.Now().UTC(),
	}, nil
}

// --- On-demand lightweight stat-based filesystem watcher ---

type watchSubscriber struct {
	ch chan LiveEvent
}

type watchMode int

const (
	watchModePrismBenchDir watchMode = iota
	watchModeSingleFile
	watchModeGenericDir
)

type fileStamp struct {
	exists  bool
	size    int64
	modNano int64
}

func statFile(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{
		exists:  true,
		size:    info.Size(),
		modNano: info.ModTime().UnixNano(),
	}
}

type pbDirSnapshot struct {
	// Root metadata files:
	// [0] job.json, [1] manifest.lock.json, [2] trials.jsonl,
	// [3] observations.jsonl, [4] comparisons.jsonl, [5] deliverables.jsonl
	root [6]fileStamp
	// Per-trial file stamps keyed by raw trial ID.
	trials map[string][11]fileStamp
	// Raw line contents of trials.jsonl keyed by trial ID (populated lazily when trials.jsonl exists/changes).
	trialsJSONLLines map[string]string
}

var pbRootFiles = [6]string{
	"job.json",
	"manifest.lock.json",
	"trials.jsonl",
	"observations.jsonl",
	"comparisons.jsonl",
	"deliverables.jsonl",
}

func snapshotPBDir(root string, prevLines map[string]string, readLinesIfChanged bool, prevTrialsStamp fileStamp) pbDirSnapshot {
	var snap pbDirSnapshot
	for i, name := range pbRootFiles {
		snap.root[i] = statFile(filepath.Join(root, name))
	}

	if snap.root[2].exists {
		if readLinesIfChanged && (prevLines == nil || snap.root[2] != prevTrialsStamp) {
			snap.trialsJSONLLines = readTrialsJSONLLines(filepath.Join(root, "trials.jsonl"))
		} else {
			snap.trialsJSONLLines = prevLines
		}
	}

	trialsMap := make(map[string][11]fileStamp)
	trialsDir := filepath.Join(root, "trials")
	if entries, err := os.ReadDir(trialsDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			tid := e.Name()
			tdir := filepath.Join(trialsDir, tid)
			logsDir := filepath.Join(tdir, "logs")
			var st [11]fileStamp
			st[0] = statFile(filepath.Join(logsDir, "llm_trace.jsonl"))
			st[1] = statFile(filepath.Join(logsDir, "tool_trace.jsonl"))
			st[2] = statFile(filepath.Join(logsDir, "net_trace.jsonl"))
			st[3] = statFile(filepath.Join(tdir, "llm_trace.jsonl"))
			st[4] = statFile(filepath.Join(tdir, "tool_trace.jsonl"))
			st[5] = statFile(filepath.Join(tdir, "net_trace.jsonl"))
			st[6] = statFile(filepath.Join(tdir, "reward.json"))
			trialsMap[tid] = st
		}
	}

	tracesDir := filepath.Join(root, "traces")
	if entries, err := os.ReadDir(tracesDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			tid := e.Name()
			tdir := filepath.Join(tracesDir, tid)
			st := trialsMap[tid]
			st[7] = statFile(filepath.Join(tdir, "llm_trace.jsonl"))
			st[8] = statFile(filepath.Join(tdir, "tool_trace.jsonl"))
			st[9] = statFile(filepath.Join(tdir, "net_trace.jsonl"))
			st[10] = statFile(filepath.Join(tdir, "reward.json"))
			trialsMap[tid] = st
		}
	}

	snap.trials = trialsMap
	return snap
}

func readTrialsJSONLLines(path string) map[string]string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	out := make(map[string]string)
	br := bufio.NewReaderSize(f, 64*1024)
	for {
		raw, readErr := br.ReadBytes('\n')
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) > 0 {
			var header struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(trimmed, &header) == nil && header.ID != "" {
				out[header.ID] = string(trimmed)
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			break
		}
	}
	return out
}

func snapshotSingleFile(path string, format ir.FormatKind) [5]fileStamp {
	var st [5]fileStamp
	st[0] = statFile(path)
	if format == ir.FormatPrismBenchV1 {
		dir := filepath.Dir(path)
		st[1] = statFile(filepath.Join(dir, "tool_trace.jsonl"))
		st[2] = statFile(filepath.Join(dir, "net_trace.jsonl"))
		st[3] = statFile(filepath.Join(dir, "reward.json"))
		st[4] = statFile(filepath.Join(dir, "observations.jsonl"))
	}
	return st
}

func snapshotGenericDir(root string) map[string]fileStamp {
	out := make(map[string]fileStamp)
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "workspace") {
				return filepath.SkipDir
			}
			return nil
		}
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".jsonl") && !strings.HasSuffix(lower, ".json") {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return nil
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			rel = p
		}
		out[rel] = fileStamp{
			exists:  true,
			size:    info.Size(),
			modNano: info.ModTime().UnixNano(),
		}
		return nil
	})
	return out
}

func genericSnapshotsEqual(a, b map[string]fileStamp) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		if vb, ok := b[k]; !ok || va != vb {
			return false
		}
	}
	return true
}

type trialFingerprint struct {
	turns         int
	msgCount      int
	status        ir.DisplayStatus
	hasScore      bool
	score         float64
	hasPassed     bool
	passed        bool
	cost          float64
	obsCount      int
	cmpCount      int
	dlvCount      int
	issueCount    int
	inputTokens   int
	outputTokens  int
	outcomeDigest [32]byte
}

func makeTrialFingerprint(rec *ir.TrialRecord) trialFingerprint {
	if rec == nil || rec.IR == nil {
		return trialFingerprint{}
	}
	s := rec.IR.Summary
	fp := trialFingerprint{
		turns:        s.Metrics.Turns,
		msgCount:     s.Metrics.MessageCount,
		status:       s.DisplayStatus,
		cost:         s.Metrics.CostNative,
		obsCount:     len(rec.IR.Outcome.Observations),
		cmpCount:     len(rec.IR.Outcome.Comparisons),
		dlvCount:     len(rec.IR.Outcome.Deliverables),
		issueCount:   s.IssueCount,
		inputTokens:  s.Metrics.InputTokens,
		outputTokens: s.Metrics.OutputTokens,
	}
	if s.Score != nil {
		fp.hasScore = true
		fp.score = *s.Score
	}
	if s.Passed != nil {
		fp.hasPassed = true
		fp.passed = *s.Passed
	}
	if rec.IR.Outcome.Reward != nil || len(rec.IR.Outcome.Observations) > 0 {
		if raw, err := json.Marshal(struct {
			Reward       *ir.Reward       `json:"reward,omitempty"`
			Observations []ir.Observation `json:"observations,omitempty"`
		}{
			Reward:       rec.IR.Outcome.Reward,
			Observations: rec.IR.Outcome.Observations,
		}); err == nil {
			fp.outcomeDigest = sha256.Sum256(raw)
		}
	}
	return fp
}

func (m *Manager) snapshotDatasetFingerprints(dsID string) map[string]trialFingerprint {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.datasets[dsID]
	if !ok {
		return nil
	}
	out := make(map[string]trialFingerprint, len(b.Trials))
	for _, tr := range b.Trials {
		if tr != nil && tr.IR != nil {
			out[tr.IR.Summary.ID] = makeTrialFingerprint(tr)
		}
	}
	return out
}

func diffFingerprints(oldMap, newMap map[string]trialFingerprint) (changed, added, removed []string) {
	changed = []string{}
	added = []string{}
	removed = []string{}
	for id, newFP := range newMap {
		oldFP, existed := oldMap[id]
		if !existed {
			added = append(added, id)
		} else if oldFP != newFP {
			changed = append(changed, id)
		}
	}
	for id := range oldMap {
		if _, exists := newMap[id]; !exists {
			removed = append(removed, id)
		}
	}
	sort.Strings(changed)
	sort.Strings(added)
	sort.Strings(removed)
	return changed, added, removed
}

type datasetWatcher struct {
	mgr        *Manager
	dsID       string
	sourcePath string
	sourceKind ir.SourceKind
	format     ir.FormatKind
	mode       watchMode
	interval   time.Duration

	cancel   context.CancelFunc
	stopped  chan struct{}
	stopOnce sync.Once

	// Protected by mgr.watchMu
	closed bool
	subs   map[*watchSubscriber]struct{}

	// Owned exclusively by runDatasetWatcher goroutine after init
	pbSnap   pbDirSnapshot
	fileSnap [5]fileStamp
	dirSnap  map[string]fileStamp
}

func (w *datasetWatcher) markStopped() {
	w.stopOnce.Do(func() {
		close(w.stopped)
	})
}

func (w *datasetWatcher) broadcast(ev LiveEvent) {
	w.mgr.watchMu.Lock()
	defer w.mgr.watchMu.Unlock()
	if w.closed {
		return
	}
	for sub := range w.subs {
		sendNonBlocking(sub.ch, ev)
	}
}

func sendNonBlocking(ch chan LiveEvent, ev LiveEvent) {
	select {
	case ch <- ev:
		return
	default:
	}
	select {
	case old := <-ch:
		if old.Event == "dataset.changed" && ev.Event == "dataset.changed" {
			ev = coalesceChangedEvents(old, ev)
		}
	default:
	}
	select {
	case ch <- ev:
	default:
	}
}

func coalesceChangedEvents(old, cur LiveEvent) LiveEvent {
	merged := cur
	merged.ChangedTrials = mergeUniqueStrings(old.ChangedTrials, cur.ChangedTrials)
	merged.AddedTrials = mergeUniqueStrings(old.AddedTrials, cur.AddedTrials)
	merged.RemovedTrials = mergeUniqueStrings(old.RemovedTrials, cur.RemovedTrials)
	merged.MetadataChanged = old.MetadataChanged || cur.MetadataChanged
	return merged
}

func mergeUniqueStrings(a, b []string) []string {
	if len(a) == 0 && len(b) == 0 {
		return []string{}
	}
	seen := make(map[string]bool, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, s := range a {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, s := range b {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// WatchDataset subscribes to live filesystem change events for dsID.
// A per-dataset polling goroutine starts on the first subscriber (0 -> 1) and stops
// immediately when the last subscriber disconnects (1 -> 0) or when DeleteDataset is called.
func (m *Manager) WatchDataset(ctx context.Context, dsID string) (<-chan LiveEvent, *LiveEvent, error) {
	m.watchMu.Lock()

	m.mu.RLock()
	b, ok := m.datasets[dsID]
	if !ok {
		m.mu.RUnlock()
		m.watchMu.Unlock()
		return nil, nil, fmt.Errorf("%w: %s", ErrDatasetNotFound, dsID)
	}
	if !b.Summary.Watchable {
		m.mu.RUnlock()
		m.watchMu.Unlock()
		return nil, nil, fmt.Errorf("%w: %s", ErrDatasetNotWatchable, dsID)
	}
	summaryCopy := b.Summary
	hasRunning := datasetHasRunningLocked(b)
	m.mu.RUnlock()

	initEv := &LiveEvent{
		Event:         "connected",
		DatasetID:     dsID,
		Watchable:     summaryCopy.Watchable,
		ChangedTrials: []string{},
		AddedTrials:   []string{},
		RemovedTrials: []string{},
		HasRunning:    hasRunning,
		Dataset:       &summaryCopy,
		TS:            time.Now().UTC(),
	}

	ch := make(chan LiveEvent, 16)
	if ctx.Err() != nil {
		close(ch)
		m.watchMu.Unlock()
		return ch, initEv, nil
	}

	sub := &watchSubscriber{ch: ch}
	w, exists := m.watchers[dsID]
	if !exists {
		mode := watchModeGenericDir
		if summaryCopy.SourceKind == ir.SourceFile {
			mode = watchModeSingleFile
		} else if summaryCopy.SourceKind == ir.SourceDir &&
			summaryCopy.Format == ir.FormatPrismBenchV1 &&
			adapter.IsSinglePrismBenchDir(summaryCopy.SourcePath) {
			mode = watchModePrismBenchDir
		}

		wCtx, wCancel := context.WithCancel(context.Background())
		w = &datasetWatcher{
			mgr:        m,
			dsID:       dsID,
			sourcePath: summaryCopy.SourcePath,
			sourceKind: summaryCopy.SourceKind,
			format:     summaryCopy.Format,
			mode:       mode,
			interval:   m.watchInterval,
			cancel:     wCancel,
			stopped:    make(chan struct{}),
			subs:       make(map[*watchSubscriber]struct{}),
		}

		// Take initial baseline stat snapshot synchronously before returning so any
		// writes made immediately after WatchDataset returns are guaranteed to be detected.
		switch mode {
		case watchModePrismBenchDir:
			w.pbSnap = snapshotPBDir(w.sourcePath, nil, true, fileStamp{})
		case watchModeSingleFile:
			w.fileSnap = snapshotSingleFile(w.sourcePath, w.format)
		case watchModeGenericDir:
			w.dirSnap = snapshotGenericDir(w.sourcePath)
		}

		m.watchers[dsID] = w
		go m.runDatasetWatcher(w, wCtx)
	}

	w.subs[sub] = struct{}{}
	m.watchMu.Unlock()

	go func() {
		select {
		case <-ctx.Done():
			m.unsubscribeWatcher(dsID, w, sub)
		case <-w.stopped:
		}
	}()

	return ch, initEv, nil
}

func (m *Manager) unsubscribeWatcher(dsID string, w *datasetWatcher, sub *watchSubscriber) {
	m.watchMu.Lock()
	defer m.watchMu.Unlock()

	if w.closed {
		return
	}
	if _, ok := w.subs[sub]; !ok {
		return
	}
	delete(w.subs, sub)
	close(sub.ch)

	if len(w.subs) == 0 {
		w.closed = true
		if m.watchers[dsID] == w {
			delete(m.watchers, dsID)
		}
		w.cancel()
		w.markStopped()
	}
}

func (m *Manager) stopWatcherForDeletedDataset(dsID string) {
	m.watchMu.Lock()
	w, ok := m.watchers[dsID]
	if !ok {
		m.watchMu.Unlock()
		return
	}
	delete(m.watchers, dsID)
	w.closed = true
	w.cancel()

	delEv := LiveEvent{
		Event:         "dataset.deleted",
		DatasetID:     dsID,
		ChangedTrials: []string{},
		AddedTrials:   []string{},
		RemovedTrials: []string{},
		HasRunning:    false,
		TS:            time.Now().UTC(),
	}
	for sub := range w.subs {
		sendNonBlocking(sub.ch, delEv)
		close(sub.ch)
	}
	w.subs = nil
	w.markStopped()
	m.watchMu.Unlock()
}

func (m *Manager) runDatasetWatcher(w *datasetWatcher, ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if ctx.Err() != nil {
				return
			}
			w.pollOnce(ctx)
		}
	}
}

func (w *datasetWatcher) pollOnce(ctx context.Context) {
	switch w.mode {
	case watchModePrismBenchDir:
		w.pollPrismBenchDir(ctx)
	case watchModeSingleFile:
		w.pollSingleFile(ctx)
	case watchModeGenericDir:
		w.pollGenericDir(ctx)
	}
}

func (w *datasetWatcher) pollPrismBenchDir(ctx context.Context) {
	curr := snapshotPBDir(w.sourcePath, w.pbSnap.trialsJSONLLines, true, w.pbSnap.root[2])

	jobChanged := curr.root[0] != w.pbSnap.root[0]
	manifestChanged := curr.root[1] != w.pbSnap.root[1]
	trialsJSONLChanged := curr.root[2] != w.pbSnap.root[2]
	obsChanged := curr.root[3] != w.pbSnap.root[3]
	cmpChanged := curr.root[4] != w.pbSnap.root[4]
	dlvChanged := curr.root[5] != w.pbSnap.root[5]
	rootChanged := jobChanged || manifestChanged || trialsJSONLChanged || obsChanged || cmpChanged || dlvChanged

	var changedRaw, addedRaw, removedRaw []string
	for tid, currSt := range curr.trials {
		prevSt, existed := w.pbSnap.trials[tid]
		if !existed {
			addedRaw = append(addedRaw, tid)
		} else if currSt != prevSt {
			changedRaw = append(changedRaw, tid)
		}
	}
	for tid := range w.pbSnap.trials {
		if _, exists := curr.trials[tid]; !exists {
			removedRaw = append(removedRaw, tid)
		}
	}

	if !rootChanged && len(changedRaw) == 0 && len(addedRaw) == 0 && len(removedRaw) == 0 {
		return
	}
	if ctx.Err() != nil {
		return
	}

	// Fast incremental path: per-trial file changes, job.json changes, and/or trials.jsonl changes
	// (without observations/comparisons/deliverables/manifest.lock changes).
	if !manifestChanged && !obsChanged && !cmpChanged && !dlvChanged {
		if trialsJSONLChanged {
			prevLines := w.pbSnap.trialsJSONLLines
			currLines := curr.trialsJSONLLines
			for tid, line := range currLines {
				prevLine, existed := prevLines[tid]
				if !existed {
					// If trial directory didn't previously exist, treat as added; otherwise changed.
					if _, hadDir := w.pbSnap.trials[tid]; hadDir {
						changedRaw = append(changedRaw, tid)
					} else {
						addedRaw = append(addedRaw, tid)
					}
				} else if line != prevLine {
					changedRaw = append(changedRaw, tid)
				}
			}
			for tid := range prevLines {
				if _, exists := currLines[tid]; !exists {
					if _, hasDir := curr.trials[tid]; !hasDir {
						removedRaw = append(removedRaw, tid)
					} else {
						changedRaw = append(changedRaw, tid)
					}
				}
			}
		}

		ev, err := w.mgr.ReloadTrials(w.dsID, changedRaw, addedRaw, removedRaw)
		if err != nil {
			return
		}
		if rootChanged {
			ev.MetadataChanged = true
		}
		w.pbSnap = curr
		w.broadcast(*ev)
		return
	}

	// Fallback full reload for manifest.lock.json / observations / comparisons / deliverables changes.
	oldFPs := w.mgr.snapshotDatasetFingerprints(w.dsID)
	summary, err := w.mgr.ReloadDataset(w.dsID)
	if err != nil {
		return
	}
	newFPs := w.mgr.snapshotDatasetFingerprints(w.dsID)
	changedIDs, addedIDs, removedIDs := diffFingerprints(oldFPs, newFPs)

	w.mgr.mu.RLock()
	hasRunning := datasetHasRunningLocked(w.mgr.datasets[w.dsID])
	w.mgr.mu.RUnlock()

	w.pbSnap = curr
	w.broadcast(LiveEvent{
		Event:           "dataset.changed",
		DatasetID:       w.dsID,
		Watchable:       summary.Watchable,
		ChangedTrials:   changedIDs,
		AddedTrials:     addedIDs,
		RemovedTrials:   removedIDs,
		MetadataChanged: true,
		HasRunning:      hasRunning,
		Dataset:         summary,
		TS:              time.Now().UTC(),
	})
}

func (w *datasetWatcher) pollSingleFile(ctx context.Context) {
	curr := snapshotSingleFile(w.sourcePath, w.format)
	if curr == w.fileSnap {
		return
	}
	if ctx.Err() != nil {
		return
	}

	oldFPs := w.mgr.snapshotDatasetFingerprints(w.dsID)
	summary, err := w.mgr.ReloadDataset(w.dsID)
	if err != nil {
		return
	}
	newFPs := w.mgr.snapshotDatasetFingerprints(w.dsID)
	changedIDs, addedIDs, removedIDs := diffFingerprints(oldFPs, newFPs)
	// If the single file changed on disk (e.g. content edited without changing aggregate counts),
	// still report existing trial(s) as changed so connected UIs refresh the transcript.
	if len(changedIDs) == 0 && len(addedIDs) == 0 && len(removedIDs) == 0 {
		for id := range newFPs {
			changedIDs = append(changedIDs, id)
		}
		sort.Strings(changedIDs)
	}

	w.mgr.mu.RLock()
	hasRunning := datasetHasRunningLocked(w.mgr.datasets[w.dsID])
	w.mgr.mu.RUnlock()

	w.fileSnap = curr
	w.broadcast(LiveEvent{
		Event:         "dataset.changed",
		DatasetID:     w.dsID,
		Watchable:     summary.Watchable,
		ChangedTrials: changedIDs,
		AddedTrials:   addedIDs,
		RemovedTrials: removedIDs,
		HasRunning:    hasRunning,
		Dataset:       summary,
		TS:            time.Now().UTC(),
	})
}

func (w *datasetWatcher) pollGenericDir(ctx context.Context) {
	curr := snapshotGenericDir(w.sourcePath)
	if genericSnapshotsEqual(curr, w.dirSnap) {
		return
	}
	if ctx.Err() != nil {
		return
	}

	oldFPs := w.mgr.snapshotDatasetFingerprints(w.dsID)
	summary, err := w.mgr.ReloadDataset(w.dsID)
	if err != nil {
		return
	}
	newFPs := w.mgr.snapshotDatasetFingerprints(w.dsID)
	changedIDs, addedIDs, removedIDs := diffFingerprints(oldFPs, newFPs)
	metaChanged := len(changedIDs) == 0 && len(addedIDs) == 0 && len(removedIDs) == 0

	w.mgr.mu.RLock()
	hasRunning := datasetHasRunningLocked(w.mgr.datasets[w.dsID])
	w.mgr.mu.RUnlock()

	w.dirSnap = curr
	w.broadcast(LiveEvent{
		Event:           "dataset.changed",
		DatasetID:       w.dsID,
		Watchable:       summary.Watchable,
		ChangedTrials:   changedIDs,
		AddedTrials:     addedIDs,
		RemovedTrials:   removedIDs,
		MetadataChanged: metaChanged,
		HasRunning:      hasRunning,
		Dataset:         summary,
		TS:              time.Now().UTC(),
	})
}

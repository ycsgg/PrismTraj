package index

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prismtraj/prismtraj/internal/adapter"
	"github.com/prismtraj/prismtraj/internal/curation"
	"github.com/prismtraj/prismtraj/internal/diagnose"
	"github.com/prismtraj/prismtraj/internal/export"
	"github.com/prismtraj/prismtraj/internal/ir"
	"github.com/prismtraj/prismtraj/internal/replay"
	"github.com/prismtraj/prismtraj/internal/search"
	"github.com/prismtraj/prismtraj/internal/timeline"
)

// ErrDatasetNotFound is returned when operating on an unknown dataset ID.
var ErrDatasetNotFound = errors.New("dataset not found")

// Manager owns all mounted datasets, resolved TrialRecords, and cached timelines/changes.
type Manager struct {
	mu            sync.RWMutex
	cacheDir      string
	datasets      map[string]*ir.DatasetBundle
	datasetOrder  []string
	trials        map[string]*ir.TrialRecord
	timelines     map[string]*ir.TimelineReport
	changes       map[string]*replay.ChangesReport
	gzipCache     map[string]*trialGzipCache
	searchEng     *search.Engine
	curations     *curation.Store
	watchMu       sync.Mutex
	watchInterval time.Duration
	watchers      map[string]*datasetWatcher
}

// NewManager creates an in-memory dataset & trial registry with a persistent upload/cache directory.
func NewManager(cacheDir string) (*Manager, error) {
	if cacheDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			cacheDir = filepath.Join(os.TempDir(), "prismtraj-cache")
		} else {
			cacheDir = filepath.Join(home, ".cache", "prismtraj")
		}
	}
	if err := os.MkdirAll(filepath.Join(cacheDir, "uploads"), 0o755); err != nil {
		return nil, fmt.Errorf("create cache dir %q: %w", cacheDir, err)
	}
	return &Manager{
		cacheDir:      cacheDir,
		datasets:      make(map[string]*ir.DatasetBundle),
		trials:        make(map[string]*ir.TrialRecord),
		timelines:     make(map[string]*ir.TimelineReport),
		changes:       make(map[string]*replay.ChangesReport),
		gzipCache:     make(map[string]*trialGzipCache),
		searchEng:     search.NewEngine(),
		curations:     curation.NewStore(cacheDir),
		watchInterval: 1500 * time.Millisecond,
		watchers:      make(map[string]*datasetWatcher),
	}, nil
}

// Curations returns the non-destructive AI view curation overlay store.
func (m *Manager) Curations() *curation.Store {
	if m == nil {
		return nil
	}
	return m.curations
}

// MountPath loads a local file, directory, or .zip archive and registers all its trials.
func (m *Manager) MountPath(path string, sourceKind ir.SourceKind, label string) (*ir.DatasetSummary, error) {
	bundle, err := adapter.LoadPath(path, sourceKind, label)
	if err != nil {
		return nil, err
	}
	return m.registerBundle(bundle), nil
}

// UploadOptions configures optional idempotency key and display label for uploaded datasets.
type UploadOptions struct {
	DatasetKey string
	Label      string
}

// SaveUpload persists an uploaded archive/file into cacheDir/uploads and mounts it.
// Repeated uploads sharing the same DatasetKey or PrismBench job.id overwrite the existing
// dataset in-place instead of creating duplicates.
func (m *Manager) SaveUpload(filename string, r io.Reader, opts ...UploadOptions) (*ir.DatasetSummary, error) {
	var opt UploadOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	safeName := filepath.Base(strings.TrimSpace(filename))
	if safeName == "" || safeName == "." || safeName == "/" {
		safeName = "upload.jsonl"
	}
	label := strings.TrimSpace(opt.Label)
	if label == "" {
		label = safeName
	}

	uploadsDir := filepath.Join(m.cacheDir, "uploads")
	tmpFile, err := os.CreateTemp(uploadsDir, "tmp_*_"+safeName)
	if err != nil {
		return nil, fmt.Errorf("create upload temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmpFile, r); err != nil {
		_ = tmpFile.Close()
		return nil, fmt.Errorf("write upload file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return nil, err
	}

	bundle, err := adapter.LoadPath(tmpPath, ir.SourceUpload, label)
	if err != nil {
		return nil, err
	}

	// Determine a stable dataset ID when caller provides dataset_key or archive contains PrismBench job ID(s).
	canonicalKey := strings.TrimSpace(opt.DatasetKey)
	if canonicalKey == "" {
		canonicalKey = deriveUploadCanonicalKey(bundle)
	}

	var finalPath string
	if canonicalKey != "" {
		stableID := makeStableUploadDatasetID(canonicalKey)
		applyDatasetID(bundle, stableID)
		finalPath = filepath.Join(uploadsDir, stableID+"_"+safeName)
	} else {
		finalPath = filepath.Join(uploadsDir, fmt.Sprintf("%d_%s", time.Now().UnixMilli(), safeName))
	}

	if err := os.Rename(tmpPath, finalPath); err != nil {
		return nil, fmt.Errorf("finalize upload file: %w", err)
	}
	cleanupTmp = false
	bundle.Summary.SourcePath = finalPath
	for _, tr := range bundle.Trials {
		if tr == nil {
			continue
		}
		if tr.RawFile == tmpPath {
			tr.RawFile = finalPath
		}
		if tr.IR != nil && tr.IR.Summary.SourcePath == tmpPath {
			tr.IR.Summary.SourcePath = finalPath
		}
	}
	if canonicalKey == "" {
		// Re-sync dataset ID with finalized path when non-keyed so ReloadDataset matches reliably.
		applyDatasetID(bundle, makeStableUploadDatasetID(finalPath))
	}

	// If overwriting an existing uploaded dataset stored under a different path, remove the old archive.
	var staleUploadPath string
	m.mu.RLock()
	if old, exists := m.datasets[bundle.Summary.ID]; exists && old.Summary.SourceKind == ir.SourceUpload && old.Summary.SourcePath != finalPath {
		staleUploadPath = old.Summary.SourcePath
	}
	m.mu.RUnlock()

	summary := m.registerBundle(bundle)
	if staleUploadPath != "" && strings.HasPrefix(staleUploadPath, uploadsDir+string(os.PathSeparator)) {
		_ = os.Remove(staleUploadPath)
	}
	return summary, nil
}

// ReloadDataset re-reads an existing mounted dataset from its SourcePath in-place,
// preserving its dataset ID and list order while refreshing all trials, timelines, changes, and search index.
func (m *Manager) ReloadDataset(dsID string) (*ir.DatasetSummary, error) {
	m.mu.RLock()
	existing, ok := m.datasets[dsID]
	if !ok {
		m.mu.RUnlock()
		return nil, fmt.Errorf("%w: %s", ErrDatasetNotFound, dsID)
	}
	sourcePath := existing.Summary.SourcePath
	sourceKind := existing.Summary.SourceKind
	label := existing.Summary.Label
	m.mu.RUnlock()

	bundle, err := adapter.LoadPath(sourcePath, sourceKind, label)
	if err != nil {
		return nil, err
	}
	applyDatasetID(bundle, dsID)
	return m.replaceExistingBundle(dsID, bundle)
}

func (m *Manager) replaceExistingBundle(dsID string, bundle *ir.DatasetBundle) (*ir.DatasetSummary, error) {
	prepared := prepareBundleArtifacts(bundle)
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.datasets[dsID]; !exists {
		return nil, fmt.Errorf("%w: %s", ErrDatasetNotFound, dsID)
	}
	return m.registerBundleLocked(bundle, prepared), nil
}

func deriveUploadCanonicalKey(bundle *ir.DatasetBundle) string {
	if bundle == nil || bundle.Summary.Format != ir.FormatPrismBenchV1 || len(bundle.Jobs) == 0 {
		return ""
	}
	jobIDs := make([]string, 0, len(bundle.Jobs))
	seen := map[string]bool{}
	for _, j := range bundle.Jobs {
		id := strings.TrimSpace(j.ID)
		if id != "" && !seen[id] {
			seen[id] = true
			jobIDs = append(jobIDs, id)
		}
	}
	if len(jobIDs) == 0 {
		return ""
	}
	sort.Strings(jobIDs)
	return "prismbench_job:" + strings.Join(jobIDs, ",")
}

func makeStableUploadDatasetID(key string) string {
	h := sha256.Sum256([]byte(key))
	short := hex.EncodeToString(h[:6])
	var b strings.Builder
	for _, r := range key {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	clean := strings.Trim(b.String(), "_")
	clean = strings.TrimPrefix(clean, "prismbench_job_")
	if len(clean) > 40 {
		clean = clean[:40]
	}
	if clean == "" {
		clean = "upload"
	}
	return fmt.Sprintf("ds_up_%s_%s", clean, short)
}

func applyDatasetID(bundle *ir.DatasetBundle, dsID string) {
	if bundle == nil || dsID == "" {
		return
	}
	bundle.Summary.ID = dsID
	for i := range bundle.Jobs {
		bundle.Jobs[i].DatasetID = dsID
	}
	for _, tr := range bundle.Trials {
		if tr != nil && tr.IR != nil {
			tr.IR.Summary.DatasetID = dsID
		}
	}
}

type preparedBundleArtifacts struct {
	timelines []*ir.TimelineReport
	searchIdx []*search.PreparedTrial
}

// prepareBundleArtifacts computes timeline reports, diagnostics, and full-text search tokens
// concurrently across trials without holding Manager.mu.
func prepareBundleArtifacts(bundle *ir.DatasetBundle) *preparedBundleArtifacts {
	return prepareTrialArtifacts(bundle.Trials)
}

func prepareTrialArtifacts(trials []*ir.TrialRecord) *preparedBundleArtifacts {
	n := len(trials)
	res := &preparedBundleArtifacts{
		timelines: make([]*ir.TimelineReport, n),
		searchIdx: make([]*search.PreparedTrial, n),
	}
	processOne := func(i int) {
		rec := trials[i]
		tl := timeline.BuildReport(rec)
		diagnose.AnalyzeTrial(rec, tl)
		res.timelines[i] = tl
		res.searchIdx[i] = search.PrepareTrial(rec)
	}
	if n <= 1 {
		for i := 0; i < n; i++ {
			processOne(i)
		}
		return res
	}
	workers := runtime.GOMAXPROCS(0)
	if workers < 2 {
		workers = 2
	}
	if workers > n {
		workers = n
	}
	var nextIdx atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for {
				idx := int(nextIdx.Add(1) - 1)
				if idx >= n {
					return
				}
				processOne(idx)
			}
		}()
	}
	wg.Wait()
	return res
}

func (m *Manager) registerBundle(bundle *ir.DatasetBundle) *ir.DatasetSummary {
	prepared := prepareBundleArtifacts(bundle)
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.registerBundleLocked(bundle, prepared)
}

func (m *Manager) registerBundleLocked(bundle *ir.DatasetBundle, prepared *preparedBundleArtifacts) *ir.DatasetSummary {

	dsID := bundle.Summary.ID

	// If reloading the same dataset ID, remove stale trial links first in one batch.
	if old, exists := m.datasets[dsID]; exists {
		staleIDs := make([]string, 0, len(old.Trials))
		for _, tr := range old.Trials {
			tid := tr.IR.Summary.ID
			delete(m.trials, tid)
			delete(m.timelines, tid)
			delete(m.changes, tid)
			delete(m.gzipCache, tid)
			staleIDs = append(staleIDs, tid)
		}
		m.searchEng.RemoveTrials(staleIDs)
	} else {
		m.datasetOrder = append(m.datasetOrder, dsID)
	}

	// Ensure globally unique trial IDs across mounted datasets & commit precomputed artifacts.
	resolvedIDs := make([]string, len(bundle.Trials))
	for i, rec := range bundle.Trials {
		tid := rec.IR.Summary.ID
		if existing, clash := m.trials[tid]; clash && existing.IR.Summary.DatasetID != dsID {
			tid = dsID + "__" + tid
			rec.IR.Summary.ID = tid
		}
		tl := prepared.timelines[i]
		if tl != nil {
			tl.TrialID = tid
		}
		resolvedIDs[i] = tid
		m.trials[tid] = rec
		m.timelines[tid] = tl
		delete(m.gzipCache, tid)
	}
	m.searchEng.IndexPreparedBatch(prepared.searchIdx, resolvedIDs)

	// Sync tree node trial IDs in case any were disambiguated.
	if bundle.Tree != nil {
		syncTreeTrialIDs(bundle.Tree, bundle.Trials)
	}

	m.datasets[dsID] = bundle
	cp := bundle.Summary
	return &cp
}

func syncTreeTrialIDs(node *ir.FileTreeNode, trials []*ir.TrialRecord) {
	if node == nil {
		return
	}
	byPath := make(map[string]string, len(trials))
	for _, tr := range trials {
		byPath[tr.IR.Summary.SourcePath] = tr.IR.Summary.ID
	}
	var walk func(n *ir.FileTreeNode)
	walk = func(n *ir.FileTreeNode) {
		if n.Kind == "trial" {
			if id, ok := byPath[n.Path]; ok {
				n.TrialID = id
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(node)
}

// ListDatasets returns all mounted datasets in load order.
func (m *Manager) ListDatasets() []ir.DatasetSummary {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]ir.DatasetSummary, 0, len(m.datasetOrder))
	for _, id := range m.datasetOrder {
		if b, ok := m.datasets[id]; ok {
			out = append(out, b.Summary)
		}
	}
	return out
}

// DeleteDataset unmounts a dataset from memory and cleans up any cached upload archive on disk.
func (m *Manager) DeleteDataset(dsID string) bool {
	m.mu.Lock()
	b, ok := m.datasets[dsID]
	if !ok {
		m.mu.Unlock()
		return false
	}
	var uploadToRemove string
	if b.Summary.SourceKind == ir.SourceUpload {
		uploadsPrefix := filepath.Join(m.cacheDir, "uploads") + string(os.PathSeparator)
		if strings.HasPrefix(b.Summary.SourcePath, uploadsPrefix) {
			uploadToRemove = b.Summary.SourcePath
		}
	}
	staleIDs := make([]string, 0, len(b.Trials))
	for _, tr := range b.Trials {
		tid := tr.IR.Summary.ID
		delete(m.trials, tid)
		delete(m.timelines, tid)
		delete(m.changes, tid)
		delete(m.gzipCache, tid)
		staleIDs = append(staleIDs, tid)
	}
	m.searchEng.RemoveTrials(staleIDs)
	delete(m.datasets, dsID)
	filtered := m.datasetOrder[:0]
	for _, id := range m.datasetOrder {
		if id != dsID {
			filtered = append(filtered, id)
		}
	}
	m.datasetOrder = filtered
	m.mu.Unlock()

	m.stopWatcherForDeletedDataset(dsID)

	if uploadToRemove != "" {
		_ = os.Remove(uploadToRemove)
	}
	return true
}

// TrialQuery specifies filtering and sorting for GET /api/v1/datasets/{id}/trials.
type TrialQuery struct {
	JobID  string
	Status string
	Search string
	SortBy string // score | turns | cost | duration | issues | random | name
	Order  string // asc | desc
}

// DatasetTrialsResult is the response envelope for GET /api/v1/datasets/{id}/trials.
type DatasetTrialsResult struct {
	Dataset ir.DatasetSummary `json:"dataset"`
	Jobs    []ir.JobSummary   `json:"jobs"`
	Trials  []ir.TrialSummary `json:"trials"`
	Tree    *ir.FileTreeNode  `json:"tree"`
}

func (m *Manager) QueryDatasetTrials(dsID string, q TrialQuery) (*DatasetTrialsResult, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	b, ok := m.datasets[dsID]
	if !ok {
		return nil, false
	}

	needle := strings.ToLower(strings.TrimSpace(q.Search))
	statusFilter := strings.ToLower(strings.TrimSpace(q.Status))

	var trials []ir.TrialSummary
	for _, rec := range b.Trials {
		sum := rec.IR.Summary
		if q.JobID != "" && sum.JobID != q.JobID {
			continue
		}
		if statusFilter != "" && statusFilter != "all" {
			switch statusFilter {
			case "issues":
				if sum.IssueCount == 0 {
					continue
				}
			default:
				if string(sum.DisplayStatus) != statusFilter {
					continue
				}
			}
		}
		if needle != "" {
			hay := strings.ToLower(sum.ID + " " + sum.TaskID + " " + sum.Name + " " + sum.GroupKey)
			for k, v := range sum.Axes {
				hay += " " + strings.ToLower(k+"="+v)
			}
			if !strings.Contains(hay, needle) {
				continue
			}
		}
		trials = append(trials, sum)
	}

	desc := strings.ToLower(q.Order) != "asc"
	switch strings.ToLower(q.SortBy) {
	case "score":
		sort.SliceStable(trials, func(i, j int) bool {
			si, sj := -1.0, -1.0
			if trials[i].Score != nil {
				si = *trials[i].Score
			}
			if trials[j].Score != nil {
				sj = *trials[j].Score
			}
			if desc {
				return si > sj
			}
			return si < sj
		})
	case "turns":
		sort.SliceStable(trials, func(i, j int) bool {
			if desc {
				return trials[i].Metrics.Turns > trials[j].Metrics.Turns
			}
			return trials[i].Metrics.Turns < trials[j].Metrics.Turns
		})
	case "cost":
		sort.SliceStable(trials, func(i, j int) bool {
			if desc {
				return trials[i].Metrics.CostNative > trials[j].Metrics.CostNative
			}
			return trials[i].Metrics.CostNative < trials[j].Metrics.CostNative
		})
	case "duration":
		sort.SliceStable(trials, func(i, j int) bool {
			if desc {
				return trials[i].Metrics.WallMS > trials[j].Metrics.WallMS
			}
			return trials[i].Metrics.WallMS < trials[j].Metrics.WallMS
		})
	case "issues":
		sort.SliceStable(trials, func(i, j int) bool {
			if desc {
				return trials[i].IssueCount > trials[j].IssueCount
			}
			return trials[i].IssueCount < trials[j].IssueCount
		})
	case "random":
		// Deterministic pseudo-random sort seeded by dataset path + trial ID (matches TrajViewer sampling UX).
		sort.SliceStable(trials, func(i, j int) bool {
			return deterministicRank(b.Summary.SourcePath, trials[i].ID) < deterministicRank(b.Summary.SourcePath, trials[j].ID)
		})
	default:
		if q.SortBy == "name" {
			sort.SliceStable(trials, func(i, j int) bool {
				if desc {
					return trials[i].Name > trials[j].Name
				}
				return trials[i].Name < trials[j].Name
			})
		}
	}

	if trials == nil {
		trials = []ir.TrialSummary{}
	}
	return &DatasetTrialsResult{
		Dataset: b.Summary,
		Jobs:    b.Jobs,
		Trials:  trials,
		Tree:    b.Tree,
	}, true
}

func deterministicRank(seed, key string) uint64 {
	h := sha256.Sum256([]byte(seed + "::" + key))
	return binary.LittleEndian.Uint64(h[:8])
}

func (m *Manager) GetTrial(trialID string) (*ir.TrialRecord, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.trials[trialID]
	return rec, ok
}

func (m *Manager) GetTimeline(trialID string) (*ir.TimelineReport, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	tl, ok := m.timelines[trialID]
	return tl, ok
}

// GetChanges lazily computes and caches the step-by-step file changes replay for a trial.
func (m *Manager) GetChanges(trialID string) (*replay.ChangesReport, bool) {
	m.mu.RLock()
	if rep, ok := m.changes[trialID]; ok {
		m.mu.RUnlock()
		return rep, true
	}
	rec, exists := m.trials[trialID]
	m.mu.RUnlock()
	if !exists {
		return nil, false
	}

	rep := replay.BuildChangesReport(rec)

	m.mu.Lock()
	if cur, stillExists := m.trials[trialID]; stillExists && cur == rec {
		m.changes[trialID] = rep
	}
	m.mu.Unlock()
	return rep, true
}

// ListAllTrialRecords returns all mounted TrialRecords across datasets in load order.
func (m *Manager) ListAllTrialRecords() []*ir.TrialRecord {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var out []*ir.TrialRecord
	for _, dsID := range m.datasetOrder {
		if b, ok := m.datasets[dsID]; ok {
			out = append(out, b.Trials...)
		}
	}
	return out
}

// Search executes a cross-trajectory full-text and structured filter query.
func (m *Manager) Search(req search.SearchRequest) (*search.SearchResponse, error) {
	return m.searchEng.Search(req)
}

// ExportTables builds normalized analytical tables for the specified dataset IDs (or all datasets if empty).
func (m *Manager) ExportTables(datasetIDs []string) (*export.Tables, bool) {
	m.mu.RLock()
	var recs []*ir.TrialRecord
	if len(datasetIDs) == 0 {
		for _, dsID := range m.datasetOrder {
			if b, ok := m.datasets[dsID]; ok {
				recs = append(recs, b.Trials...)
			}
		}
	} else {
		foundAny := false
		for _, dsID := range datasetIDs {
			if b, ok := m.datasets[dsID]; ok {
				foundAny = true
				recs = append(recs, b.Trials...)
			}
		}
		if !foundAny {
			m.mu.RUnlock()
			return nil, false
		}
	}
	tlSnap := make(map[string]*ir.TimelineReport, len(recs))
	chSnap := make(map[string]*replay.ChangesReport, len(recs))
	for _, r := range recs {
		if r == nil || r.IR == nil {
			continue
		}
		tid := r.IR.Summary.ID
		if tl, ok := m.timelines[tid]; ok {
			tlSnap[tid] = tl
		}
		if ch, ok := m.changes[tid]; ok {
			chSnap[tid] = ch
		}
	}
	m.mu.RUnlock()

	return export.BuildTables(recs, tlSnap, chSnap), true
}

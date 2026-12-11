package adapter

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prismtraj/prismtraj/internal/ir"
)

// pbSource abstracts read-only file access across a prismbench.export.v1 .zip archive or a local directory.
type pbSource interface {
	ReadFile(rel string) ([]byte, error)
	Exists(rel string) bool
	ListDir(rel string) []string
	Describe(rel string) string
}

type dirPBSource struct {
	root string
}

func (d *dirPBSource) ReadFile(rel string) ([]byte, error) {
	return os.ReadFile(filepath.Join(d.root, filepath.FromSlash(rel)))
}

func (d *dirPBSource) Exists(rel string) bool {
	_, err := os.Stat(filepath.Join(d.root, filepath.FromSlash(rel)))
	return err == nil
}

func (d *dirPBSource) ListDir(rel string) []string {
	entries, err := os.ReadDir(filepath.Join(d.root, filepath.FromSlash(rel)))
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

func (d *dirPBSource) Describe(rel string) string {
	return filepath.Join(d.root, filepath.FromSlash(rel))
}

type zipPBSource struct {
	path  string
	files map[string]*zip.File
}

func newZipPBSource(path string, zr *zip.Reader) *zipPBSource {
	m := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		clean := strings.TrimPrefix(filepath.ToSlash(f.Name), "./")
		m[clean] = f
	}
	return &zipPBSource{path: path, files: m}
}

const maxZipEntryBytes = 256 << 20 // 256 MiB safety cap per zip entry

func (z *zipPBSource) ReadFile(rel string) ([]byte, error) {
	clean := strings.TrimPrefix(filepath.ToSlash(rel), "./")
	f, ok := z.files[clean]
	if !ok {
		return nil, os.ErrNotExist
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, maxZipEntryBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxZipEntryBytes {
		return nil, fmt.Errorf("zip entry %q exceeds %d MiB limit", clean, maxZipEntryBytes>>20)
	}
	return data, nil
}

func (z *zipPBSource) Exists(rel string) bool {
	clean := strings.TrimPrefix(filepath.ToSlash(rel), "./")
	_, ok := z.files[clean]
	return ok
}

func (z *zipPBSource) ListDir(rel string) []string {
	prefix := strings.Trim(filepath.ToSlash(rel), "/")
	if prefix != "" {
		prefix += "/"
	}
	seen := map[string]bool{}
	for name := range z.files {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		rest := strings.TrimPrefix(name, prefix)
		if rest == "" {
			continue
		}
		seg := rest
		if idx := strings.IndexByte(rest, '/'); idx >= 0 {
			seg = rest[:idx]
		}
		if seg != "" {
			seen[seg] = true
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (z *zipPBSource) Describe(rel string) string {
	return z.path + "!/" + strings.TrimPrefix(filepath.ToSlash(rel), "./")
}

// --- PrismBench JSON DTOs (decoupled from PrismBench repo) ---

type pbJobDoc struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Description    string          `json:"description"`
	Status         string          `json:"status"`
	ManifestDigest string          `json:"manifest_digest"`
	CreatedAt      time.Time       `json:"created_at"`
	Manifest       *pbManifestLock `json:"manifest"`
}

type pbManifestLock struct {
	LockDigest     string        `json:"lock_digest"`
	CompiledAt     time.Time     `json:"compiled_at"`
	ExperimentName string        `json:"experiment_name"`
	Description    string        `json:"description"`
	AxesOrder      []string      `json:"axes_order"`
	Trials         []pbTrialLock `json:"trials"`
}

type pbTrialLock struct {
	TrialID     string              `json:"trial_id"`
	GroupKey    string              `json:"group_key"`
	RepeatIndex int                 `json:"repeat_index"`
	Axes        map[string]string   `json:"axes"`
	Mounted     map[string][]string `json:"mounted"`
	ModelSlots  map[string]string   `json:"model_slots"`
}

type pbTrialDoc struct {
	ID                  string              `json:"id"`
	JobID               string              `json:"job_id"`
	LockTrialID         string              `json:"lock_trial_id"`
	GroupKey            string              `json:"group_key"`
	RepeatIndex         int                 `json:"repeat_index"`
	Status              string              `json:"status"`
	Axes                map[string]string   `json:"axes"`
	Mounted             map[string][]string `json:"mounted"`
	ModelSlots          map[string]string   `json:"model_slots"`
	Reward              *ir.Reward          `json:"reward"`
	Turns               int                 `json:"turns"`
	InputTokens         int                 `json:"input_tokens"`
	OutputTokens        int                 `json:"output_tokens"`
	CachedTokens        int                 `json:"cached_tokens"`
	CostNative          float64             `json:"cost_native"`
	Currency            string              `json:"currency"`
	CostUSD             float64             `json:"cost_usd"`
	DurationMS          int64               `json:"duration_ms"`
	AvgTTFTMS           float64             `json:"avg_ttft_ms"`
	TPS                 float64             `json:"tps"`
	ToolCalls           int                 `json:"tool_calls"`
	NetRequests         int                 `json:"net_requests"`
	PostSearchAbandoned bool                `json:"post_search_abandoned"`
	StartedAt           *time.Time          `json:"started_at"`
	FinishedAt          *time.Time          `json:"finished_at"`
	Error               string              `json:"error"`
}

type pbToolCallSummary struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Arguments        string `json:"arguments"`
	ArgumentsPreview string `json:"arguments_preview"`
}

type pbTraceEvent struct {
	Seq                int64               `json:"seq"`
	TS                 string              `json:"ts"`
	TrialID            string              `json:"trial_id"`
	Stream             string              `json:"stream"`
	Turn               int                 `json:"turn"`
	RequestID          string              `json:"request_id"`
	ClientProtocol     string              `json:"client_protocol"`
	UpstreamProtocol   string              `json:"upstream_protocol"`
	Model              string              `json:"model"`
	UpstreamModel      string              `json:"upstream_model"`
	IsAuxiliary        bool                `json:"is_auxiliary"`
	PromptMutations    []string            `json:"prompt_mutations"`
	StrippedTools      []string            `json:"stripped_tools"`
	QueuedMS           int64               `json:"queued_ms"`
	TTFTMS             int64               `json:"ttft_ms"`
	DurationMS         int64               `json:"duration_ms"`
	TPS                float64             `json:"tps"`
	InputTokens        int                 `json:"input_tokens"`
	OutputTokens       int                 `json:"output_tokens"`
	CachedTokens       int                 `json:"cached_tokens"`
	CacheWriteTokens   int                 `json:"cache_write_tokens"`
	CacheWrite1hTokens int                 `json:"cache_write_1h_tokens"`
	ReasoningTokens    int                 `json:"reasoning_tokens"`
	CostNative         float64             `json:"cost_native"`
	Currency           string              `json:"currency"`
	CostUSD            float64             `json:"cost_usd"`
	StopReason         string              `json:"stop_reason"`
	StatusCode         int                 `json:"status_code"`
	BudgetTripped      string              `json:"budget_tripped"`
	RequestPreview     map[string]any      `json:"request_preview"`
	ResponsePreview    map[string]any      `json:"response_preview"`
	Request            map[string]any      `json:"request"`
	Response           map[string]any      `json:"response"`
	ToolCalls          []pbToolCallSummary `json:"tool_calls"`
	Error              string              `json:"error"`

	// Tool stream fields
	Pod           string   `json:"pod"`
	Cmd           string   `json:"cmd"`
	Args          []string `json:"args"`
	ColdStartMS   int64    `json:"cold_start_ms"`
	ExitCode      *int     `json:"exit_code"`
	TimedOut      bool     `json:"timed_out"`
	SelfHealed    bool     `json:"self_healed"`
	StdoutPreview string   `json:"stdout_preview"`
	StderrPreview string   `json:"stderr_preview"`

	// Net stream fields
	Mode     string `json:"mode"`
	Method   string `json:"method"`
	URL      string `json:"url"`
	Domain   string `json:"domain"`
	Query    string `json:"query"`
	Action   string `json:"action"`
	CacheHit bool   `json:"cache_hit"`
	Bytes    int64  `json:"bytes"`
}

func loadPrismBenchZip(zipPath, datasetID string, sourceKind ir.SourceKind, label string) (*ir.DatasetBundle, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("open zip %q: %w", zipPath, err)
	}
	defer zr.Close()

	if !isZipPrismBench(&zr.Reader) {
		return nil, fmt.Errorf("zip %q is not a recognized prismbench.export.v1 archive", zipPath)
	}
	src := newZipPBSource(zipPath, &zr.Reader)
	job, trials, err := parsePrismBenchSource(src, datasetID, strings.TrimSuffix(filepath.Base(zipPath), ".zip"))
	if err != nil {
		return nil, err
	}

	bundle := &ir.DatasetBundle{
		Summary: ir.DatasetSummary{
			ID:         datasetID,
			Label:      label,
			SourcePath: zipPath,
			SourceKind: sourceKind,
			Format:     ir.FormatPrismBenchV1,
			LoadedAt:   time.Now().UTC(),
		},
		Jobs:   []ir.JobSummary{job},
		Trials: trials,
		Tree:   buildFileTree(label, trials),
	}
	finalizeDatasetSummary(bundle)
	return bundle, nil
}

func loadPrismBenchDir(dir, datasetID string, sourceKind ir.SourceKind, label string) (*ir.DatasetBundle, error) {
	src := &dirPBSource{root: dir}
	job, trials, err := parsePrismBenchSource(src, datasetID, filepath.Base(dir))
	if err != nil {
		return nil, err
	}

	bundle := &ir.DatasetBundle{
		Summary: ir.DatasetSummary{
			ID:         datasetID,
			Label:      label,
			SourcePath: dir,
			SourceKind: sourceKind,
			Format:     ir.FormatPrismBenchV1,
			LoadedAt:   time.Now().UTC(),
		},
		Jobs:   []ir.JobSummary{job},
		Trials: trials,
		Tree:   buildFileTree(label, trials),
	}
	finalizeDatasetSummary(bundle)
	return bundle, nil
}

func loadPrismBenchRunsRoot(root string, jobDirs []string, datasetID string, sourceKind ir.SourceKind, label string) (*ir.DatasetBundle, error) {
	var jobs []ir.JobSummary
	var allTrials []*ir.TrialRecord

	for _, jdir := range jobDirs {
		src := &dirPBSource{root: jdir}
		job, trials, err := parsePrismBenchSource(src, datasetID, filepath.Base(jdir))
		if err != nil {
			continue
		}
		jobs = append(jobs, job)
		allTrials = append(allTrials, trials...)
	}

	bundle := &ir.DatasetBundle{
		Summary: ir.DatasetSummary{
			ID:         datasetID,
			Label:      label,
			SourcePath: root,
			SourceKind: sourceKind,
			Format:     ir.FormatPrismBenchV1,
			LoadedAt:   time.Now().UTC(),
		},
		Jobs:   jobs,
		Trials: allTrials,
		Tree:   buildFileTree(label, allTrials),
	}
	finalizeDatasetSummary(bundle)
	return bundle, nil
}

type pbJobMeta struct {
	jobDoc       pbJobDoc
	manifest     pbManifestLock
	jobID        string
	jobName      string
	createdAt    time.Time
	status       string
	digest       string
	obsByTrial   map[string][]ir.Observation
	cmpByTrial   map[string][]ir.Comparison
	dlvByTrial   map[string][]ir.Deliverable
	trialDocs    []pbTrialDoc
	trialDocByID map[string]pbTrialDoc
	lockByID     map[string]pbTrialLock
}

func statPBSourceModTime(src pbSource, rel string) (time.Time, bool) {
	dirSrc, ok := src.(*dirPBSource)
	if !ok || rel == "" {
		return time.Time{}, false
	}
	info, err := os.Stat(filepath.Join(dirSrc.root, filepath.FromSlash(rel)))
	if err != nil {
		return time.Time{}, false
	}
	return info.ModTime(), true
}

func listPBSubdirs(src pbSource, rel string) []string {
	if dirSrc, ok := src.(*dirPBSource); ok {
		entries, err := os.ReadDir(filepath.Join(dirSrc.root, filepath.FromSlash(rel)))
		if err != nil {
			return nil
		}
		out := make([]string, 0, len(entries))
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				out = append(out, e.Name())
			}
		}
		sort.Strings(out)
		return out
	}
	raw := src.ListDir(rel)
	out := make([]string, 0, len(raw))
	for _, name := range raw {
		if !strings.HasPrefix(name, ".") {
			out = append(out, name)
		}
	}
	return out
}

func pbTrialDirExists(src pbSource, trialID string) bool {
	if dirSrc, ok := src.(*dirPBSource); ok {
		for _, sub := range []string{"trials", "traces"} {
			if info, err := os.Stat(filepath.Join(dirSrc.root, sub, trialID)); err == nil && info.IsDir() {
				return true
			}
		}
		return false
	}
	for _, sub := range []string{"trials", "traces"} {
		for _, name := range src.ListDir(sub) {
			if name == trialID {
				return true
			}
		}
	}
	return false
}

func loadPrismBenchJobMeta(src pbSource, fallbackJobID string) pbJobMeta {
	var jobDoc pbJobDoc
	if b, err := src.ReadFile("job.json"); err == nil {
		_ = json.Unmarshal(b, &jobDoc)
	}
	var manifest pbManifestLock
	if jobDoc.Manifest != nil {
		manifest = *jobDoc.Manifest
	} else if b, err := src.ReadFile("manifest.lock.json"); err == nil {
		_ = json.Unmarshal(b, &manifest)
	}

	jobID := jobDoc.ID
	if jobID == "" {
		jobID = fallbackJobID
	}
	jobName := jobDoc.Name
	if jobName == "" {
		jobName = manifest.ExperimentName
	}
	if jobName == "" {
		jobName = jobID
	}
	createdAt := jobDoc.CreatedAt
	if createdAt.IsZero() {
		createdAt = manifest.CompiledAt
	}
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	obsByTrial := map[string][]ir.Observation{}
	if b, err := src.ReadFile("observations.jsonl"); err == nil {
		if entries, err := readJSONLinesRaw(bytes.NewReader(b)); err == nil {
			for _, e := range entries {
				var o ir.Observation
				if json.Unmarshal(e.Raw, &o) == nil && o.TrialID != "" {
					obsByTrial[o.TrialID] = append(obsByTrial[o.TrialID], o)
				}
			}
		}
	}
	cmpByTrial := map[string][]ir.Comparison{}
	if b, err := src.ReadFile("comparisons.jsonl"); err == nil {
		if entries, err := readJSONLinesRaw(bytes.NewReader(b)); err == nil {
			for _, e := range entries {
				var c ir.Comparison
				if json.Unmarshal(e.Raw, &c) == nil {
					if c.TrialAID != "" {
						cmpByTrial[c.TrialAID] = append(cmpByTrial[c.TrialAID], c)
					}
					if c.TrialBID != "" && c.TrialBID != c.TrialAID {
						cmpByTrial[c.TrialBID] = append(cmpByTrial[c.TrialBID], c)
					}
				}
			}
		}
	}
	dlvByTrial := map[string][]ir.Deliverable{}
	if b, err := src.ReadFile("deliverables.jsonl"); err == nil {
		if entries, err := readJSONLinesRaw(bytes.NewReader(b)); err == nil {
			for _, e := range entries {
				var d ir.Deliverable
				if json.Unmarshal(e.Raw, &d) == nil && d.TrialID != "" {
					dlvByTrial[d.TrialID] = append(dlvByTrial[d.TrialID], d)
				}
			}
		}
	}

	lockByID := map[string]pbTrialLock{}
	for _, tl := range manifest.Trials {
		lockByID[tl.TrialID] = tl
	}

	var trialDocs []pbTrialDoc
	trialDocByID := map[string]pbTrialDoc{}
	if b, err := src.ReadFile("trials.jsonl"); err == nil {
		if entries, err := readJSONLinesRaw(bytes.NewReader(b)); err == nil {
			for _, e := range entries {
				var td pbTrialDoc
				if json.Unmarshal(e.Raw, &td) == nil && td.ID != "" {
					if idx, exists := findTrialDocIdx(trialDocs, td.ID); exists {
						trialDocs[idx] = td
					} else {
						trialDocs = append(trialDocs, td)
					}
					trialDocByID[td.ID] = td
				}
			}
		}
	}

	status := jobDoc.Status
	if status == "" {
		status = "completed"
	}
	digest := jobDoc.ManifestDigest
	if digest == "" {
		digest = manifest.LockDigest
	}

	return pbJobMeta{
		jobDoc:       jobDoc,
		manifest:     manifest,
		jobID:        jobID,
		jobName:      jobName,
		createdAt:    createdAt,
		status:       status,
		digest:       digest,
		obsByTrial:   obsByTrial,
		cmpByTrial:   cmpByTrial,
		dlvByTrial:   dlvByTrial,
		trialDocs:    trialDocs,
		trialDocByID: trialDocByID,
		lockByID:     lockByID,
	}
}

func findTrialDocIdx(docs []pbTrialDoc, id string) (int, bool) {
	for i := range docs {
		if docs[i].ID == id {
			return i, true
		}
	}
	return -1, false
}

func synthesizeTrialDoc(meta pbJobMeta, tid string, fallbackIdx int) pbTrialDoc {
	defaultStatus := "completed"
	if strings.EqualFold(meta.jobDoc.Status, "running") || strings.EqualFold(meta.jobDoc.Status, "pending") {
		defaultStatus = "running"
	}
	td := pbTrialDoc{
		ID:     tid,
		JobID:  meta.jobID,
		Status: defaultStatus,
	}
	if tl, ok := meta.lockByID[tid]; ok {
		td.GroupKey = tl.GroupKey
		td.RepeatIndex = tl.RepeatIndex
		td.Axes = tl.Axes
		td.Mounted = tl.Mounted
		td.ModelSlots = tl.ModelSlots
	} else if fallbackIdx >= 0 && fallbackIdx < len(meta.manifest.Trials) {
		tl := meta.manifest.Trials[fallbackIdx]
		td.GroupKey = tl.GroupKey
		td.RepeatIndex = tl.RepeatIndex
		td.Axes = tl.Axes
		td.Mounted = tl.Mounted
		td.ModelSlots = tl.ModelSlots
	}
	return td
}

type pbTrialBuildSpec struct {
	td            pbTrialDoc
	inTrialsJSONL bool
}

func buildPrismBenchTrialsConcurrent(src pbSource, datasetID string, meta pbJobMeta, specs []pbTrialBuildSpec) []*ir.TrialRecord {
	records := make([]*ir.TrialRecord, len(specs))
	if len(specs) <= 1 {
		for i, sp := range specs {
			records[i] = buildPrismBenchTrial(src, datasetID, meta.jobID, sp.td, sp.inTrialsJSONL, meta.obsByTrial[sp.td.ID], meta.cmpByTrial[sp.td.ID], meta.dlvByTrial[sp.td.ID])
		}
		return records
	}
	workers := runtime.GOMAXPROCS(0)
	if workers < 2 {
		workers = 2
	}
	if workers > len(specs) {
		workers = len(specs)
	}
	var nextIdx atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for {
				idx := int(nextIdx.Add(1) - 1)
				if idx >= len(specs) {
					return
				}
				sp := specs[idx]
				records[idx] = buildPrismBenchTrial(src, datasetID, meta.jobID, sp.td, sp.inTrialsJSONL, meta.obsByTrial[sp.td.ID], meta.cmpByTrial[sp.td.ID], meta.dlvByTrial[sp.td.ID])
			}
		}()
	}
	wg.Wait()
	return records
}

// ReloadPrismBenchTrials parses ONLY the requested targetTrialIDs from a local PrismBench job/export dir
// without reparsing untouched trials in the job. It also supports newly created trial directories under
// trials/<tid> or traces/<tid> even if they are not yet listed in trials.jsonl.
func ReloadPrismBenchTrials(dir, datasetID string, targetTrialIDs []string) (ir.JobSummary, []*ir.TrialRecord, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return ir.JobSummary{}, nil, fmt.Errorf("stat prismbench dir %q: %w", dir, err)
	}
	if !info.IsDir() {
		return ir.JobSummary{}, nil, fmt.Errorf("%q is not a directory", dir)
	}

	src := &dirPBSource{root: dir}
	meta := loadPrismBenchJobMeta(src, filepath.Base(dir))

	seen := make(map[string]bool, len(targetTrialIDs))
	specs := make([]pbTrialBuildSpec, 0, len(targetTrialIDs))
	for _, tid := range targetTrialIDs {
		tid = strings.TrimSpace(tid)
		if tid == "" || seen[tid] {
			continue
		}
		seen[tid] = true
		if td, ok := meta.trialDocByID[tid]; ok {
			specs = append(specs, pbTrialBuildSpec{td: td, inTrialsJSONL: true})
			continue
		}
		if pbTrialDirExists(src, tid) {
			specs = append(specs, pbTrialBuildSpec{
				td:            synthesizeTrialDoc(meta, tid, -1),
				inTrialsJSONL: false,
			})
		}
	}

	records := buildPrismBenchTrialsConcurrent(src, datasetID, meta, specs)

	var passedCount, failedCount, evaluatedCount int
	for _, rec := range records {
		switch rec.IR.Summary.DisplayStatus {
		case ir.StatusPassed:
			passedCount++
		case ir.StatusFailed, ir.StatusAbandoned:
			failedCount++
		case ir.StatusEvaluated:
			evaluatedCount++
		}
	}

	jobSummary := ir.JobSummary{
		ID:             meta.jobID,
		DatasetID:      datasetID,
		Name:           meta.jobName,
		Description:    meta.jobDoc.Description,
		Status:         meta.status,
		CreatedAt:      meta.createdAt,
		ManifestDigest: meta.digest,
		TrialCount:     len(records),
		PassedCount:    passedCount,
		FailedCount:    failedCount,
		EvaluatedCount: evaluatedCount,
		AxesOrder:      meta.manifest.AxesOrder,
	}
	return jobSummary, records, nil
}

func parsePrismBenchSource(src pbSource, datasetID, fallbackJobID string) (ir.JobSummary, []*ir.TrialRecord, error) {
	meta := loadPrismBenchJobMeta(src, fallbackJobID)

	var specs []pbTrialBuildSpec
	seenIDs := make(map[string]bool, len(meta.trialDocs))
	for _, td := range meta.trialDocs {
		specs = append(specs, pbTrialBuildSpec{td: td, inTrialsJSONL: true})
		seenIDs[td.ID] = true
	}

	// Discover trials from trials/ or traces/ dirs (both when trials.jsonl is absent and when
	// a live run has created new trial directories before updating trials.jsonl).
	dirNames := listPBSubdirs(src, "trials")
	if len(dirNames) == 0 {
		dirNames = listPBSubdirs(src, "traces")
	} else if traceDirs := listPBSubdirs(src, "traces"); len(traceDirs) > 0 {
		dirSet := make(map[string]bool, len(dirNames))
		for _, n := range dirNames {
			dirSet[n] = true
		}
		for _, n := range traceDirs {
			if !dirSet[n] {
				dirNames = append(dirNames, n)
			}
		}
		sort.Strings(dirNames)
	}

	useFallbackIdx := len(meta.trialDocs) == 0
	for idx, tid := range dirNames {
		if seenIDs[tid] {
			continue
		}
		seenIDs[tid] = true
		fbIdx := -1
		if useFallbackIdx {
			fbIdx = idx
		}
		specs = append(specs, pbTrialBuildSpec{
			td:            synthesizeTrialDoc(meta, tid, fbIdx),
			inTrialsJSONL: false,
		})
	}

	records := buildPrismBenchTrialsConcurrent(src, datasetID, meta, specs)

	var passedCount, failedCount, evaluatedCount int
	for _, rec := range records {
		switch rec.IR.Summary.DisplayStatus {
		case ir.StatusPassed:
			passedCount++
		case ir.StatusFailed, ir.StatusAbandoned:
			failedCount++
		case ir.StatusEvaluated:
			evaluatedCount++
		}
	}

	jobSummary := ir.JobSummary{
		ID:             meta.jobID,
		DatasetID:      datasetID,
		Name:           meta.jobName,
		Description:    meta.jobDoc.Description,
		Status:         meta.status,
		CreatedAt:      meta.createdAt,
		ManifestDigest: meta.digest,
		TrialCount:     len(records),
		PassedCount:    passedCount,
		FailedCount:    failedCount,
		EvaluatedCount: evaluatedCount,
		AxesOrder:      meta.manifest.AxesOrder,
	}
	return jobSummary, records, nil
}

func readTrialArtifact(src pbSource, trialID, filename string) ([]byte, string) {
	candidates := []string{
		"traces/" + trialID + "/" + filename,
		"trials/" + trialID + "/" + filename,
		"trials/" + trialID + "/logs/" + filename,
	}
	for _, rel := range candidates {
		if b, err := src.ReadFile(rel); err == nil {
			return b, rel
		}
	}
	return nil, ""
}

func buildPrismBenchTrial(
	src pbSource,
	datasetID, jobID string,
	td pbTrialDoc,
	inTrialsJSONL bool,
	obs []ir.Observation,
	cmps []ir.Comparison,
	dlvs []ir.Deliverable,
) *ir.TrialRecord {
	llmBytes, llmRel := readTrialArtifact(src, td.ID, "llm_trace.jsonl")
	toolBytes, _ := readTrialArtifact(src, td.ID, "tool_trace.jsonl")
	netBytes, _ := readTrialArtifact(src, td.ID, "net_trace.jsonl")
	rewardBytes, rewardRel := readTrialArtifact(src, td.ID, "reward.json")

	reward := td.Reward
	rewardOverridesStaleStatus := false
	if len(rewardBytes) > 0 {
		var r ir.Reward
		if json.Unmarshal(rewardBytes, &r) == nil {
			rewardMtime, hasRewardMtime := statPBSourceModTime(src, rewardRel)
			trialsMtime, hasTrialsMtime := statPBSourceModTime(src, "trials.jsonl")
			isNewer := hasRewardMtime && (!hasTrialsMtime || rewardMtime.After(trialsMtime) || (rewardMtime.Equal(trialsMtime) && td.Reward == nil))
			if reward == nil || isNewer {
				reward = &r
				if isNewer || !inTrialsJSONL || td.Status == "" {
					rewardOverridesStaleStatus = true
				}
			}
		}
	}

	var llmEntries, toolEntries, netEntries []rawJSONLEntry
	if len(llmBytes) > 0 {
		llmEntries, _ = readJSONLinesRaw(bytes.NewReader(llmBytes))
		llmBytes = nil
	}
	if len(toolBytes) > 0 {
		toolEntries, _ = readJSONLinesRaw(bytes.NewReader(toolBytes))
		toolBytes = nil
	}
	if len(netBytes) > 0 {
		netEntries, _ = readJSONLinesRaw(bytes.NewReader(netBytes))
		netBytes = nil
	}

	llmEvents, validLLMEntries := decodeTraceEvents(llmEntries, "llm")
	toolEvents, _ := decodeTraceEvents(toolEntries, "tool")
	netEvents, _ := decodeTraceEvents(netEntries, "net")

	sourceDesc := llmRel
	if sourceDesc == "" {
		sourceDesc = "trials/" + td.ID
	}

	rec := assemblePrismBenchTrialIR(
		datasetID, jobID, td, sourceDesc,
		llmEvents, validLLMEntries, toolEvents, netEvents,
		reward, rewardOverridesStaleStatus, obs, cmps, dlvs,
	)
	if dirSrc, ok := src.(*dirPBSource); ok {
		wsDir := filepath.Join(dirSrc.root, "trials", td.ID, "workspace")
		if info, err := os.Stat(wsDir); err == nil && info.IsDir() {
			rec.WorkspaceDir = wsDir
		}
	}
	return rec
}

func decodeTraceEvents(entries []rawJSONLEntry, defaultStream string) ([]pbTraceEvent, []rawJSONLEntry) {
	out := make([]pbTraceEvent, 0, len(entries))
	valid := make([]rawJSONLEntry, 0, len(entries))
	for _, e := range entries {
		var ev pbTraceEvent
		if err := json.Unmarshal(e.Raw, &ev); err != nil {
			continue
		}
		if ev.Stream == "" {
			ev.Stream = defaultStream
		}
		out = append(out, ev)
		valid = append(valid, e)
	}
	return out, valid
}

func parseStandalonePrismBenchLLMTrace(path, datasetID, jobID string) (*ir.TrialRecord, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	entries, err := readJSONLinesRaw(f)
	if err != nil {
		return nil, err
	}
	llmEvents, validLLMEntries := decodeTraceEvents(entries, "llm")
	trialID := sanitizeID(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	if len(llmEvents) > 0 && llmEvents[0].TrialID != "" {
		trialID = llmEvents[0].TrialID
	}

	// Check sibling tool_trace.jsonl / net_trace.jsonl / reward.json in the same directory!
	dir := filepath.Dir(path)
	var toolEvents, netEvents []pbTraceEvent
	if b, err := os.ReadFile(filepath.Join(dir, "tool_trace.jsonl")); err == nil {
		if es, err := readJSONLinesRaw(bytes.NewReader(b)); err == nil {
			toolEvents, _ = decodeTraceEvents(es, "tool")
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "net_trace.jsonl")); err == nil {
		if es, err := readJSONLinesRaw(bytes.NewReader(b)); err == nil {
			netEvents, _ = decodeTraceEvents(es, "net")
		}
	}
	var reward *ir.Reward
	if b, err := os.ReadFile(filepath.Join(dir, "reward.json")); err == nil {
		var r ir.Reward
		if json.Unmarshal(b, &r) == nil {
			reward = &r
		}
	}

	td := pbTrialDoc{
		ID:     trialID,
		JobID:  jobID,
		Status: "completed",
	}
	return assemblePrismBenchTrialIR(datasetID, jobID, td, path, llmEvents, validLLMEntries, toolEvents, netEvents, reward, true, nil, nil, nil), nil
}

// turnAnchor tracks a response message's timestamp window for aligning tool/net spans.
type turnAnchor struct {
	convIdx int
	segIdx  int
	msgIdx  int
	msgRef  string
	ts      time.Time
	endTS   time.Time
}

// chainState tracks an active conversation branch while streaming llm_trace.jsonl in O(N).
type chainState struct {
	convIdx       int
	lastSeq       int64
	tipNode       int32
	tipDepth      int
	lastSucceeded bool
	toolsSeq      int64
	toolNames     []string
	systemSeq     int64
	systemHash    [32]byte
}

func assemblePrismBenchTrialIR(
	datasetID, jobID string,
	td pbTrialDoc,
	sourcePath string,
	llmEvents []pbTraceEvent,
	llmEntries []rawJSONLEntry,
	toolEvents []pbTraceEvent,
	netEvents []pbTraceEvent,
	reward *ir.Reward,
	rewardOverridesStaleStatus bool,
	obs []ir.Observation,
	cmps []ir.Comparison,
	dlvs []ir.Deliverable,
) *ir.TrialRecord {
	toolsBySeq := map[int64][]ir.ToolDecl{}
	toolDeclsMap := map[string]ir.ToolDecl{}
	toolDeclsOrder := []string{}

	// Pass 1: Build exact immutable Prefix Trie + maxEventIdx lookahead + delta tool_call_ids.
	trie, preIndexed := buildPBPrefixIndex(llmEvents)
	toolCallToChain := map[string]int{}

	var convs []ir.Conversation
	var chains []*chainState

	rawRecords := make([]json.RawMessage, 0, len(llmEntries))
	for _, e := range llmEntries {
		rawRecords = append(rawRecords, e.Raw)
	}

	addToolDecls := func(decls []ir.ToolDecl, msgRef string) {
		for _, d := range decls {
			if _, exists := toolDeclsMap[d.Name]; !exists {
				d.FirstMsgRef = msgRef
				toolDeclsMap[d.Name] = d
				toolDeclsOrder = append(toolDeclsOrder, d.Name)
			}
		}
	}

	// Track per-turn anchor info for aligning tool_trace and net_trace spans.
	var anchors []turnAnchor
	callIDToToolName := map[string]string{}

	var rawSpans []ir.RawTelemetryEvent
	var totalIn, totalOut, totalCached, totalCacheWrite, totalCacheWrite1h, totalReasoning int
	var totalQueuedMS, totalTTFTMS, totalGenMS int64
	var ttftCount, tpsOutTokens int
	var totalCost float64
	currency := td.Currency
	var firstTS, lastTS *time.Time
	var llmToolCalls int
	var lastModel string

	for idx, ev := range llmEvents {
		seq := ev.Seq
		if seq == 0 {
			seq = int64(idx + 1)
		}
		var entry rawJSONLEntry
		if idx < len(llmEntries) {
			entry = llmEntries[idx]
		}
		evTS := parseTime(ev.TS)
		if evTS != nil {
			if firstTS == nil || evTS.Before(*firstTS) {
				cp := *evTS
				firstTS = &cp
			}
			end := evTS.Add(time.Duration(ev.DurationMS) * time.Millisecond)
			if lastTS == nil || end.After(*lastTS) {
				cp := end
				lastTS = &cp
			}
		}

		// Accumulate telemetry
		totalIn += ev.InputTokens
		totalOut += ev.OutputTokens
		totalCached += ev.CachedTokens
		totalCacheWrite += ev.CacheWriteTokens
		totalCacheWrite1h += ev.CacheWrite1hTokens
		totalReasoning += ev.ReasoningTokens
		totalQueuedMS += ev.QueuedMS
		if ev.TTFTMS > 0 {
			totalTTFTMS += ev.TTFTMS
			ttftCount++
		}
		if ev.OutputTokens > 0 && ev.DurationMS > 0 {
			genMS := ev.DurationMS - ev.TTFTMS
			if ev.TTFTMS <= 0 || genMS <= 0 {
				genMS = ev.DurationMS
			}
			tpsOutTokens += ev.OutputTokens
			totalGenMS += genMS
		}
		evCost := ev.CostNative
		evCur := ev.Currency
		if evCost == 0 && ev.CostUSD > 0 {
			evCost = ev.CostUSD
			if evCur == "" {
				evCur = "USD"
			}
		}
		totalCost += evCost
		if evCur != "" {
			if currency == "" {
				currency = evCur
			} else if currency != evCur {
				currency = "MIXED"
			}
		}
		if ev.Model != "" {
			lastModel = ev.Model
		} else if ev.UpstreamModel != "" {
			lastModel = ev.UpstreamModel
		}

		// Resolve system & tools from pre-indexed Pass 1 + request tools.
		pre := preIndexed[idx]
		reqSystem := pre.reqSystem
		reqSystemSeq := pre.reqSystemSeq
		sysHash := pre.sysHash
		var reqTools []ir.ToolDecl
		var reqToolsSeq int64
		deltaMsgs := pre.deltaMsgs
		hasRef := pre.hasRef
		refCount := pre.refCount
		hasFullRequest := pre.hasFullRequest

		if hasFullRequest {
			if ts, ok := asInt64(ev.Request["tools_ref_seq"]); ok {
				reqTools = toolsBySeq[ts]
				reqToolsSeq = ts
			} else if rawTools := asSlice(ev.Request["tools"]); len(rawTools) > 0 {
				reqTools = parsePBTools(rawTools)
				reqToolsSeq = seq
				toolsBySeq[seq] = reqTools
			}
		}

		// Determine which conversation branch this turn belongs to using Prefix Trie + tool_call_id causal chains.
		var chain *chainState
		boundaryKind := ir.BoundaryKind("")
		boundaryReason := ""
		var toolsAdded, toolsRemoved []string
		repeatedPrefixLen := 0
		forkParentIdx := -1
		forkAnchorRef := ""
		isBranchFork := false

		startNewConv := func(parentIdx int, spawnRef string, forked bool) *chainState {
			convIdx := len(convs)
			convID := "main"
			title := "Main Conversation"
			isMain := convIdx == 0
			parentID := ""
			roleLabel := "primary"
			if !isMain {
				if parentIdx >= 0 && parentIdx < len(convs) {
					parentID = convs[parentIdx].ID
				} else {
					parentID = "main"
				}
				if ev.IsAuxiliary {
					convID = fmt.Sprintf("aux-%d", convIdx)
					title = fmt.Sprintf("Auxiliary #%d", convIdx)
					roleLabel = "auxiliary"
				} else if forked {
					convID = fmt.Sprintf("branch-%d", convIdx)
					title = fmt.Sprintf("Branch #%d", convIdx)
					roleLabel = "branch"
				} else {
					convID = fmt.Sprintf("subagent-%d", convIdx)
					title = fmt.Sprintf("Subagent #%d", convIdx)
					roleLabel = "subagent"
				}
			}
			convs = append(convs, ir.Conversation{
				ID:           convID,
				Title:        title,
				IsMain:       isMain,
				ParentConvID: parentID,
				AgentRole:    roleLabel,
				SpawnMsgRef:  spawnRef,
				SystemPrompt: reqSystem,
				Segments: []ir.Segment{{
					Index:        0,
					BoundaryKind: ir.BoundaryInitial,
				}},
			})
			cs := &chainState{
				convIdx:    convIdx,
				lastSeq:    seq,
				tipNode:    pre.endNode,
				tipDepth:   pre.depth,
				toolsSeq:   reqToolsSeq,
				toolNames:  toolNamesOf(reqTools),
				systemSeq:  reqSystemSeq,
				systemHash: sysHash,
			}
			chains = append(chains, cs)

			// Emit initial system message if present (omit duplicate full system prompt on forked child branches).
			if reqSystem != "" && !forked {
				sysMsg := ir.Message{
					ConvID: convID,
					SegIdx: 0,
					MsgIdx: 0,
					Role:   "system",
					Blocks: []ir.ContentBlock{{Type: "text", Text: reqSystem}},
				}
				sysMsg.Ref = fmt.Sprintf("m/%d/%d", 0, 0)
				sysMsg.Summary = summarizeMessage(&sysMsg)
				convs[convIdx].Segments[0].Messages = append(convs[convIdx].Segments[0].Messages, sysMsg)
				addToolDecls(reqTools, sysMsg.Ref)
			} else if len(reqTools) > 0 {
				addToolDecls(reqTools, "m/0/0")
			}
			return cs
		}

		if hasFullRequest && pre.endNode > 0 {
			// Priority 1: Exact tool_call_id causal continuation.
			for _, cid := range pre.deltaToolResultIDs {
				if cIdx, ok := toolCallToChain[cid]; ok && cIdx < len(chains) {
					cand := chains[cIdx]
					if cand.tipNode > 0 && trie.isAncestor(cand.tipNode, pre.endNode) {
						chain = cand
						if !hasRef && cand.tipDepth > 0 && cand.tipDepth <= len(deltaMsgs) {
							deltaMsgs = deltaMsgs[cand.tipDepth:]
						} else if hasRef && cand.tipDepth > refCount {
							skip := cand.tipDepth - refCount
							if skip <= len(deltaMsgs) {
								deltaMsgs = deltaMsgs[skip:]
							}
						}
						break
					}
				}
			}

			// Priority 2: Exact tip extension (normal linear next turn or error retry).
			if chain == nil {
				bestTipIdx := -1
				bestTipDepth := -1
				for ci := len(chains) - 1; ci >= 0; ci-- {
					cand := chains[ci]
					if cand.tipNode <= 0 {
						continue
					}
					if !trie.isAncestor(cand.tipNode, pre.endNode) {
						continue
					}
					// If endNode == cand.tipNode (0 new messages), only reuse cand if its prior turn errored (retry);
					// if cand already succeeded, this is a parallel worker / stateless duplicate with identical opening prompt!
					if pre.endNode == cand.tipNode && cand.lastSucceeded {
						continue
					}
					// Require matching system prompt when extending a shallow depth-1 tip to prevent unrelated subagents merging.
					if cand.tipDepth <= 1 && reqSystem != "" && cand.systemHash != sysHash {
						continue
					}
					if cand.tipDepth > bestTipDepth {
						bestTipDepth = cand.tipDepth
						bestTipIdx = ci
					}
				}
				if bestTipIdx >= 0 {
					chain = chains[bestTipIdx]
					if !hasRef && chain.tipDepth > 0 && chain.tipDepth <= len(deltaMsgs) {
						deltaMsgs = deltaMsgs[chain.tipDepth:]
					} else if hasRef && chain.tipDepth > refCount {
						skip := chain.tipDepth - refCount
						if skip <= len(deltaMsgs) {
							deltaMsgs = deltaMsgs[skip:]
						}
					}
				}
			}

			// Priority 3: Strict ancestor match (0 < lcaDepth < cand.tipDepth) OR identical-tip parallel start -> Fork vs Compaction!
			if chain == nil {
				bestAncIdx := -1
				var bestLCA int32
				bestLCADepth := 0
				for ci := len(chains) - 1; ci >= 0; ci-- {
					cand := chains[ci]
					if cand.tipNode <= 0 {
						continue
					}
					lca := trie.lca(cand.tipNode, pre.endNode)
					d := trie.nodes[lca].depth
					if d > bestLCADepth {
						bestLCADepth = d
						bestLCA = lca
						bestAncIdx = ci
					}
				}

				if bestAncIdx >= 0 && bestLCADepth > 0 {
					parentCand := chains[bestAncIdx]
					// Compute exact post-LCA delta slice.
					postLCADelta := deltaMsgs
					if !hasRef && bestLCADepth <= len(deltaMsgs) {
						postLCADelta = deltaMsgs[bestLCADepth:]
					} else if hasRef && bestLCADepth > refCount {
						skip := bestLCADepth - refCount
						if skip <= len(deltaMsgs) {
							postLCADelta = deltaMsgs[skip:]
						}
					}

					// Theorem: if parentCand.tipNode still receives future turns after idx (maxEventIdx > idx),
					// this CANNOT be a compaction of parentCand — it is deterministically a concurrent Fork!
					parentStillAlive := trie.nodes[parentCand.tipNode].maxEventIdx > idx
					isIdenticalRootRestart := pre.depth == bestLCADepth && len(postLCADelta) == 0
					isLinearRecovery := !parentStillAlive &&
						!isIdenticalRootRestart &&
						bestLCADepth >= parentCand.tipDepth-2 &&
						len(postLCADelta) > 0 &&
						(reqSystem == "" || sysHash == parentCand.systemHash)
					isCompaction := !parentStillAlive &&
						!isIdenticalRootRestart &&
						pre.depth < parentCand.tipDepth &&
						(isPBCompactionDelta(postLCADelta) || (bestLCADepth <= 2 && parentCand.tipDepth >= 4 && len(postLCADelta) > 0 && reqSystem != "" && sysHash == parentCand.systemHash))

					if isCompaction {
						chain = parentCand
						deltaMsgs = postLCADelta
						boundaryKind = ir.BoundaryCompaction
						boundaryReason = fmt.Sprintf("Context prefix shortened from %d to %d messages", parentCand.tipDepth, bestLCADepth)
					} else if isLinearRecovery {
						// Replaced last 1-2 messages after an aborted/errored turn (e.g. "Continue from where you left off") -> stay on parentCand!
						chain = parentCand
						deltaMsgs = postLCADelta
						boundaryKind = ir.BoundaryContextUpdate
						boundaryReason = fmt.Sprintf("Recovered conversation from depth %d (replaced %d trailing messages)", bestLCADepth, parentCand.tipDepth-bestLCADepth)
					} else {
						// Hot-Fork or parallel worker branch!
						isBranchFork = true
						forkParentIdx = parentCand.convIdx
						if bestLCA > 0 && trie.nodes[bestLCA].firstConvIdx >= 0 {
							forkParentIdx = trie.nodes[bestLCA].firstConvIdx
							forkAnchorRef = trie.nodes[bestLCA].firstMsgRef
						}
						if !isIdenticalRootRestart {
							deltaMsgs = postLCADelta
						}
						chain = startNewConv(forkParentIdx, forkAnchorRef, true)
					}
				}
			}

			// Priority 4: Zero prefix match (k == 0) -> Full compaction on main (if main is not still alive on old tip) OR new subagent.
			startedNew := isBranchFork
			if chain == nil {
				if len(chains) > 0 && !ev.IsAuxiliary && sysHash == chains[0].systemHash && reqSystem != "" {
					mainStillAlive := chains[0].tipNode > 0 && trie.nodes[chains[0].tipNode].maxEventIdx > idx
					if !mainStillAlive {
						chain = chains[0]
						boundaryKind = ir.BoundaryCompaction
						boundaryReason = fmt.Sprintf("Full context compaction (previous %d messages compressed)", chains[0].tipDepth)
					} else {
						chain = startNewConv(0, "", false)
						startedNew = true
					}
				} else {
					chain = startNewConv(0, "", false)
					startedNew = true
				}
			}
			if !startedNew {
				// Existing chain matched (including Priority 4 compaction!): check toolset change boundary & ALWAYS advance tip.
				if boundaryKind == "" && reqToolsSeq != 0 && chain.toolsSeq != 0 && reqToolsSeq != chain.toolsSeq {
					boundaryKind = ir.BoundaryToolsetChange
					toolsAdded, toolsRemoved = diffToolNames(chain.toolNames, toolNamesOf(reqTools))
					repeatedPrefixLen = chain.tipDepth
					boundaryReason = fmt.Sprintf("Toolset updated (+%d / -%d)", len(toolsAdded), len(toolsRemoved))
				}
				chain.tipNode = pre.endNode
				chain.tipDepth = pre.depth
				chain.lastSeq = seq
			}
		}

		// Ensure at least main conversation exists (handles preview-only fallback or empty request turns).
		if chain == nil {
			if len(chains) == 0 {
				convs = append(convs, ir.Conversation{
					ID:           "main",
					Title:        "Main Conversation",
					IsMain:       true,
					AgentRole:    "primary",
					SystemPrompt: asString(ev.RequestPreview["system_preview"]),
					Segments: []ir.Segment{{
						Index:        0,
						BoundaryKind: ir.BoundaryInitial,
					}},
				})
				cs := &chainState{convIdx: 0, lastSeq: seq}
				chains = append(chains, cs)
			}
			chain = chains[0]
		}

		if reqToolsSeq != 0 {
			chain.toolsSeq = reqToolsSeq
			chain.toolNames = toolNamesOf(reqTools)
		}

		conv := &convs[chain.convIdx]

		// Start a new segment if compaction or toolset change was detected.
		if boundaryKind != "" {
			newSegIdx := len(conv.Segments)
			seg := ir.Segment{
				Index:             newSegIdx,
				BoundaryKind:      boundaryKind,
				BoundaryReason:    boundaryReason,
				ToolsAdded:        toolsAdded,
				ToolsRemoved:      toolsRemoved,
				RepeatedPrefixLen: repeatedPrefixLen,
			}
			if boundaryKind == ir.BoundaryCompaction && len(deltaMsgs) > 0 {
				if firstMap := asMap(deltaMsgs[0]); firstMap != nil {
					seg.CompactionSummary = truncateText(extractPBMessagePlainText(firstMap), 400)
				}
			}
			conv.Segments = append(conv.Segments, seg)
			if boundaryKind == ir.BoundaryToolsetChange && len(reqTools) > 0 {
				addToolDecls(reqTools, fmt.Sprintf("m/%d/0", newSegIdx))
			}
		}

		seg := &conv.Segments[len(conv.Segments)-1]

		// Append request delta messages (user / tool_result / injected messages; skip echoed leading assistant messages from prior response).
		if hasFullRequest {
			isContinuation := hasRef || (len(seg.Messages) > 0 && boundaryKind == "")
			skippingLeadingAssistant := isContinuation && len(seg.Messages) > 0 && seg.Messages[len(seg.Messages)-1].Role == "assistant"
			for di, rawM := range deltaMsgs {
				mObj := asMap(rawM)
				if mObj == nil {
					continue
				}
				msg := convertPBRequestMessage(mObj)
				if skippingLeadingAssistant && msg.Role == "assistant" {
					// Backfill thinking signature from echoed assistant message onto previous response message if missing.
					prev := &seg.Messages[len(seg.Messages)-1]
					for _, eb := range msg.Blocks {
						if eb.Type == "thinking" && eb.Signature != "" {
							for pi := range prev.Blocks {
								if prev.Blocks[pi].Type == "thinking" && prev.Blocks[pi].Signature == "" {
									prev.Blocks[pi].Signature = eb.Signature
									break
								}
							}
						}
					}
					continue
				}
				skippingLeadingAssistant = false

				// Backfill tool_result.ToolName from prior tool_use call IDs.
				for bi := range msg.Blocks {
					if msg.Blocks[bi].Type == "tool_use" && msg.Blocks[bi].ToolCallID != "" && msg.Blocks[bi].ToolName != "" {
						callIDToToolName[msg.Blocks[bi].ToolCallID] = msg.Blocks[bi].ToolName
					} else if msg.Blocks[bi].Type == "tool_result" && msg.Blocks[bi].ToolName == "" && msg.Blocks[bi].ToolCallID != "" {
						if tn, ok := callIDToToolName[msg.Blocks[bi].ToolCallID]; ok {
							msg.Blocks[bi].ToolName = tn
						}
					}
				}

				if boundaryKind == ir.BoundaryCompaction && di == 0 && msg.Role == "user" {
					msg.IsInjected = true
				}
				msg.ConvID = conv.ID
				msg.SegIdx = seg.Index
				msg.MsgIdx = len(seg.Messages)
				msg.Ref = fmt.Sprintf("m/%d/%d", seg.Index, msg.MsgIdx)
				msg.Seq = seq
				msg.Turn = ev.Turn
				msg.RawRef = &ir.RawRef{File: sourcePath, Line: entry.Line, Offset: entry.Offset, Length: entry.Length, Seq: seq}
				seg.Messages = append(seg.Messages, msg)
			}
		} else {
			// Preview-only fallback: synthesize user turn from request_preview.last_user_preview
			if lastUser := asString(ev.RequestPreview["last_user_preview"]); lastUser != "" {
				uMsg := ir.Message{
					ConvID: conv.ID,
					SegIdx: seg.Index,
					MsgIdx: len(seg.Messages),
					Seq:    seq,
					Turn:   ev.Turn,
					Role:   "user",
					Blocks: []ir.ContentBlock{{Type: "text", Text: lastUser}},
					RawRef: &ir.RawRef{File: sourcePath, Line: entry.Line, Offset: entry.Offset, Length: entry.Length, Seq: seq},
				}
				uMsg.Ref = fmt.Sprintf("m/%d/%d", seg.Index, uMsg.MsgIdx)
				uMsg.Summary = summarizeMessage(&uMsg)
				seg.Messages = append(seg.Messages, uMsg)
			}
		}

		// Build Assistant response message with full telemetry.
		respMsg := convertPBResponseMessage(ev)
		respMsg.ConvID = conv.ID
		respMsg.SegIdx = seg.Index
		respMsg.MsgIdx = len(seg.Messages)
		respMsg.Ref = fmt.Sprintf("m/%d/%d", seg.Index, respMsg.MsgIdx)
		respMsg.Seq = seq
		respMsg.Turn = ev.Turn
		respMsg.IsAuxiliary = ev.IsAuxiliary
		respMsg.TS = evTS
		respMsg.DurationMS = ev.DurationMS
		respMsg.TTFTMS = ev.TTFTMS
		respMsg.QueuedMS = ev.QueuedMS
		respMsg.TPS = ev.TPS
		respMsg.StopReason = ev.StopReason
		respMsg.StatusCode = ev.StatusCode
		respMsg.Model = firstNonEmpty(ev.UpstreamModel, ev.Model)
		respMsg.Usage = &ir.MessageUsage{
			InputTokens:        ev.InputTokens,
			OutputTokens:       ev.OutputTokens,
			CachedTokens:       ev.CachedTokens,
			CacheWriteTokens:   ev.CacheWriteTokens,
			CacheWrite1hTokens: ev.CacheWrite1hTokens,
			ReasoningTokens:    ev.ReasoningTokens,
			CostNative:         evCost,
			Currency:           evCur,
		}
		respMsg.RawRef = &ir.RawRef{File: sourcePath, Line: entry.Line, Offset: entry.Offset, Length: entry.Length, Seq: seq}

		var turnTools []string
		for _, b := range respMsg.Blocks {
			if b.Type == "tool_use" {
				llmToolCalls++
				turnTools = append(turnTools, b.ToolName)
				if b.ToolCallID != "" {
					if b.ToolName != "" {
						callIDToToolName[b.ToolCallID] = b.ToolName
					}
					toolCallToChain[b.ToolCallID] = chain.convIdx
				}
			}
		}

		seg.Messages = append(seg.Messages, respMsg)
		chain.lastSucceeded = ev.Error == "" && ev.StatusCode < 400 && ev.StopReason != "error" && len(respMsg.Blocks) > 0
		if pre.endNode > 0 {
			trie.claimAnchor(pre.endNode, chain.convIdx, respMsg.Ref)
		}

		// Record turn anchor for tool/net alignment.
		if evTS != nil {
			anchors = append(anchors, turnAnchor{
				convIdx: chain.convIdx,
				segIdx:  seg.Index,
				msgIdx:  respMsg.MsgIdx,
				msgRef:  respMsg.Ref,
				ts:      *evTS,
				endTS:   evTS.Add(time.Duration(ev.DurationMS) * time.Millisecond),
			})
		}

		// Emit RawTelemetryEvent for Timeline & Perfetto engine.
		rawEvTS := time.Time{}
		if evTS != nil {
			rawEvTS = *evTS
		}
		turnNum := ev.Turn
		if turnNum == 0 {
			turnNum = idx + 1
		}
		rawSpans = append(rawSpans, ir.RawTelemetryEvent{
			Stream:             "llm",
			Seq:                seq,
			TS:                 rawEvTS,
			Turn:               turnNum,
			MsgRef:             respMsg.Ref,
			ConvID:             conv.ID,
			Label:              fmt.Sprintf("LLM Turn %d (%s)", turnNum, firstNonEmpty(respMsg.Model, "model")),
			Model:              respMsg.Model,
			DurationMS:         ev.DurationMS,
			QueuedMS:           ev.QueuedMS,
			TTFTMS:             ev.TTFTMS,
			InputTokens:        ev.InputTokens,
			OutputTokens:       ev.OutputTokens,
			CachedTokens:       ev.CachedTokens,
			CacheWriteTokens:   ev.CacheWriteTokens,
			CacheWrite1hTokens: ev.CacheWrite1hTokens,
			ReasoningTokens:    ev.ReasoningTokens,
			CostNative:         evCost,
			Currency:           evCur,
			StopReason:         ev.StopReason,
			StatusCode:         ev.StatusCode,
			BudgetTripped:      ev.BudgetTripped,
			IsError:            ev.Error != "" || (ev.StatusCode >= 400),
			Tools:              turnTools,
			Error:              ev.Error,
		})
	}

	// Link subagent conversations to parent spawn/collect messages by timestamp
	// (preserving exact Prefix Trie fork anchors already recorded in SpawnMsgRef!).
	if len(convs) > 1 {
		convIDToIdx := make(map[string]int, len(convs))
		for ci := range convs {
			convIDToIdx[convs[ci].ID] = ci
		}
		for ci := 1; ci < len(convs); ci++ {
			if len(convs[ci].Segments) == 0 || len(convs[ci].Segments[0].Messages) == 0 {
				continue
			}
			parentIdx := 0
			if pIdx, ok := convIDToIdx[convs[ci].ParentConvID]; ok {
				parentIdx = pIdx
			}
			var subStart, subEnd *time.Time
			for _, seg := range convs[ci].Segments {
				for _, m := range seg.Messages {
					if m.TS != nil {
						if subStart == nil || m.TS.Before(*subStart) {
							cp := *m.TS
							subStart = &cp
						}
						if subEnd == nil || m.TS.After(*subEnd) {
							cp := *m.TS
							subEnd = &cp
						}
					}
				}
			}
			if subStart != nil {
				hasExactSpawn := convs[ci].SpawnMsgRef != ""
				var spawnTS *time.Time
				for _, a := range anchors {
					if a.convIdx != parentIdx {
						continue
					}
					if !hasExactSpawn && !a.ts.After(*subStart) {
						convs[ci].SpawnMsgRef = a.msgRef
						cp := a.ts
						spawnTS = &cp
					} else if hasExactSpawn && a.msgRef == convs[ci].SpawnMsgRef && spawnTS == nil {
						cp := a.ts
						spawnTS = &cp
					}
				}
				if subEnd != nil && convs[ci].CollectMsgRef == "" {
					for _, a := range anchors {
						if a.convIdx != parentIdx {
							continue
						}
						if !a.ts.Before(*subEnd) && (spawnTS == nil || !a.ts.Before(*spawnTS)) {
							convs[ci].CollectMsgRef = a.msgRef
							break
						}
					}
				}
			}
		}
	}

	// Align tool_trace.jsonl events onto assistant messages and RawTelemetryEvents.
	var toolStreamCalls, toolErrors, toolTimeouts int
	var totalColdStartMS int64
	for i, te := range toolEvents {
		toolStreamCalls++
		totalColdStartMS += te.ColdStartMS
		isTimeout := te.TimedOut || (te.ExitCode != nil && *te.ExitCode == 124)
		isErr := isTimeout || (te.ExitCode != nil && *te.ExitCode != 0)
		if isTimeout {
			toolTimeouts++
		}
		if isErr {
			toolErrors++
		}
		evTS := parseTime(te.TS)
		span := ir.LinkedSpan{
			Stream:        "tool",
			Seq:           te.Seq,
			TS:            evTS,
			DurationMS:    te.DurationMS,
			ColdStartMS:   te.ColdStartMS,
			Pod:           te.Pod,
			Cmd:           te.Cmd,
			Args:          te.Args,
			ExitCode:      te.ExitCode,
			TimedOut:      te.TimedOut,
			SelfHealed:    te.SelfHealed,
			StdoutPreview: te.StdoutPreview,
			StderrPreview: te.StderrPreview,
		}
		linkedRef := ""
		linkedConv := "main"
		if len(anchors) > 0 {
			best := findAnchorForTime(anchors, evTS)
			convs[best.convIdx].Segments[best.segIdx].Messages[best.msgIdx].LinkedSpans = append(
				convs[best.convIdx].Segments[best.segIdx].Messages[best.msgIdx].LinkedSpans, span,
			)
			linkedRef = best.msgRef
			linkedConv = convs[best.convIdx].ID
		}
		rawTS := time.Time{}
		if evTS != nil {
			rawTS = *evTS
		}
		label := firstNonEmpty(te.Cmd, te.Pod, fmt.Sprintf("tool#%d", i+1))
		if te.Pod != "" && te.Cmd != "" {
			label = te.Pod + ":" + te.Cmd
		}
		rawSpans = append(rawSpans, ir.RawTelemetryEvent{
			Stream:      "tool",
			Seq:         te.Seq,
			TS:          rawTS,
			MsgRef:      linkedRef,
			ConvID:      linkedConv,
			Label:       label,
			DurationMS:  te.DurationMS,
			ColdStartMS: te.ColdStartMS,
			IsError:     isErr,
			TimedOut:    isTimeout,
			ExitCode:    te.ExitCode,
			Pod:         te.Pod,
			Cmd:         te.Cmd,
		})
	}

	// Align net_trace.jsonl events.
	var netRequests, netBlocked, netCacheHits int
	domainCounts := map[string]*ir.NetDomainCount{}
	for i, ne := range netEvents {
		netRequests++
		blocked := ne.Action == "domain_blocked" || ne.Action == "time_cutoff_filtered" || ne.Action == "content_guard_silenced" || strings.Contains(ne.Action, "block") || strings.Contains(ne.Action, "silenced")
		if blocked {
			netBlocked++
		}
		if ne.CacheHit || ne.Action == "cache_hit" {
			netCacheHits++
		}
		dom := firstNonEmpty(ne.Domain, "unknown")
		dc, ok := domainCounts[dom]
		if !ok {
			dc = &ir.NetDomainCount{Domain: dom}
			domainCounts[dom] = dc
		}
		dc.Count++
		if blocked {
			dc.Blocked++
		}

		evTS := parseTime(ne.TS)
		span := ir.LinkedSpan{
			Stream:     "net",
			Seq:        ne.Seq,
			TS:         evTS,
			DurationMS: ne.DurationMS,
			Method:     ne.Method,
			URL:        ne.URL,
			Domain:     ne.Domain,
			Query:      ne.Query,
			Action:     ne.Action,
			CacheHit:   ne.CacheHit,
			Bytes:      ne.Bytes,
		}
		linkedRef := ""
		linkedConv := "main"
		if len(anchors) > 0 {
			best := findAnchorForTime(anchors, evTS)
			convs[best.convIdx].Segments[best.segIdx].Messages[best.msgIdx].LinkedSpans = append(
				convs[best.convIdx].Segments[best.segIdx].Messages[best.msgIdx].LinkedSpans, span,
			)
			linkedRef = best.msgRef
			linkedConv = convs[best.convIdx].ID
		}
		rawTS := time.Time{}
		if evTS != nil {
			rawTS = *evTS
		}
		rawSpans = append(rawSpans, ir.RawTelemetryEvent{
			Stream:     "net",
			Seq:        ne.Seq,
			TS:         rawTS,
			MsgRef:     linkedRef,
			ConvID:     linkedConv,
			Label:      firstNonEmpty(ne.Domain, ne.URL, fmt.Sprintf("net#%d", i+1)),
			DurationMS: ne.DurationMS,
			IsError:    blocked,
			Domain:     ne.Domain,
			URL:        ne.URL,
			Action:     ne.Action,
			CacheHit:   ne.CacheHit,
		})
	}

	// Count total messages across conversations.
	totalMessages := 0
	for i := range convs {
		cnt := 0
		for _, seg := range convs[i].Segments {
			cnt += len(seg.Messages)
		}
		convs[i].MessageCount = cnt
		totalMessages += cnt
	}

	// Compute derived metrics (combining trace totals with trial metadata fallbacks).
	turns := len(llmEvents)
	if turns == 0 {
		turns = td.Turns
	}
	if totalIn == 0 {
		totalIn = td.InputTokens
	}
	if totalOut == 0 {
		totalOut = td.OutputTokens
	}
	if totalCached == 0 {
		totalCached = td.CachedTokens
	}
	if totalCost == 0 {
		totalCost = td.CostNative
		if totalCost == 0 {
			totalCost = td.CostUSD
		}
	}
	if currency == "" {
		currency = "USD"
	}
	cacheHitRate := 0.0
	if totalIn > 0 {
		cacheHitRate = math.Round((float64(totalCached)/float64(totalIn))*10000) / 10000
	}
	avgTTFT := td.AvgTTFTMS
	if ttftCount > 0 {
		avgTTFT = math.Round((float64(totalTTFTMS)/float64(ttftCount))*100) / 100
	}
	tps := td.TPS
	if totalGenMS > 0 && tpsOutTokens > 0 {
		tps = math.Round((float64(tpsOutTokens)/(float64(totalGenMS)/1000.0))*100) / 100
	}
	wallMS := td.DurationMS
	if wallMS == 0 && firstTS != nil && lastTS != nil {
		wallMS = lastTS.Sub(*firstTS).Milliseconds()
	}
	toolCalls := toolStreamCalls
	if toolCalls == 0 {
		toolCalls = llmToolCalls
	}
	if toolCalls == 0 {
		toolCalls = td.ToolCalls
	}
	if netRequests == 0 {
		netRequests = td.NetRequests
	}

	// Build NetSummary if any network activity occurred.
	var netSummary *ir.NetSummary
	if netRequests > 0 {
		doms := make([]ir.NetDomainCount, 0, len(domainCounts))
		for _, dc := range domainCounts {
			doms = append(doms, *dc)
		}
		sort.Slice(doms, func(i, j int) bool {
			if doms[i].Count != doms[j].Count {
				return doms[i].Count > doms[j].Count
			}
			return doms[i].Domain < doms[j].Domain
		})
		netSummary = &ir.NetSummary{
			Total:     netRequests,
			Allowed:   netRequests - netBlocked,
			Blocked:   netBlocked,
			CacheHits: netCacheHits,
			Domains:   doms,
		}
	}

	// Build Tools slice in declaration order.
	tools := make([]ir.ToolDecl, 0, len(toolDeclsOrder))
	for _, name := range toolDeclsOrder {
		tools = append(tools, toolDeclsMap[name])
	}

	// Compute display status matching PrismBench's state machine.
	displayStatus := resolvePrismBenchDisplayStatus(td, reward, rewardOverridesStaleStatus)
	var scorePtr *float64
	var passedPtr *bool
	var primaryMetric string
	var primaryMetricVal *ir.MetricValue
	if reward != nil {
		s := reward.Score
		scorePtr = &s
		rewardStatus := strings.ToLower(strings.TrimSpace(reward.Status))
		if displayStatus != ir.StatusEvaluated &&
			displayStatus != ir.StatusPendingEvaluation &&
			rewardStatus != "evaluated" &&
			rewardStatus != "pending_evaluation" {
			p := reward.Passed
			passedPtr = &p
		}
		if reward.PrimaryMetric != "" {
			primaryMetric = reward.PrimaryMetric
			if mv, ok := reward.Metrics[reward.PrimaryMetric]; ok {
				mvCopy := mv
				primaryMetricVal = &mvCopy
			}
		}
	}

	axes := td.Axes
	if axes == nil {
		axes = map[string]string{}
	}
	if axes["model"] == "" && lastModel != "" {
		axes["model"] = lastModel
	}
	taskID := axes["benchmark"]
	if taskID == "" {
		taskID = axes["task"]
	}
	if taskID == "" {
		taskID = td.ID
	}

	startedAt := td.StartedAt
	if startedAt == nil {
		startedAt = firstTS
	}
	finishedAt := td.FinishedAt
	if finishedAt == nil {
		finishedAt = lastTS
	}

	trialIR := &ir.TrialIR{
		Summary: ir.TrialSummary{
			ID:            td.ID,
			DatasetID:     datasetID,
			JobID:         jobID,
			TaskID:        taskID,
			Name:          td.ID,
			GroupKey:      td.GroupKey,
			RepeatIndex:   td.RepeatIndex,
			SourcePath:    sourcePath,
			Format:        ir.FormatPrismBenchV1,
			Axes:          axes,
			Mounted:       td.Mounted,
			ModelSlots:    td.ModelSlots,
			DisplayStatus:      displayStatus,
			Score:              scorePtr,
			Passed:             passedPtr,
			PrimaryMetric:      primaryMetric,
			PrimaryMetricValue: primaryMetricVal,
			Metrics: ir.TrialMetrics{
				Turns:              turns,
				MessageCount:       totalMessages,
				InputTokens:        totalIn,
				OutputTokens:       totalOut,
				CachedTokens:       totalCached,
				CacheWriteTokens:   totalCacheWrite,
				CacheWrite1hTokens: totalCacheWrite1h,
				ReasoningTokens:    totalReasoning,
				CacheHitRate:       cacheHitRate,
				CostNative:         math.Round(totalCost*1000000) / 1000000,
				Currency:           currency,
				WallMS:             wallMS,
				QueuedMS:           totalQueuedMS,
				AvgTTFTMS:          avgTTFT,
				TPS:                tps,
				ToolCalls:          toolCalls,
				ToolErrors:         toolErrors,
				ToolTimeouts:       toolTimeouts,
				TotalColdStartMS:   totalColdStartMS,
				NetRequests:        netRequests,
				NetBlocked:         netBlocked,
				NetCacheHits:       netCacheHits,
			},
			StartedAt:  startedAt,
			FinishedAt: finishedAt,
		},
		Outcome: ir.Outcome{
			DisplayStatus: displayStatus,
			Reward:        reward,
			Observations:  obs,
			Comparisons:   cmps,
			Deliverables:  dlvs,
		},
		Conversations: convs,
		Tools:         tools,
		NetSummary:    netSummary,
		Diagnostics:   []ir.Diagnostic{},
	}

	rec := &ir.TrialRecord{
		IR:         trialIR,
		RawSpans:   rawSpans,
		RawRecords: rawRecords,
		RawFile:    sourcePath,
	}
	inferToolDurationsFromLLMGaps(rec)
	buildToolStats(trialIR)
	return rec
}

func resolvePrismBenchDisplayStatus(td pbTrialDoc, reward *ir.Reward, rewardOverridesStaleStatus bool) ir.DisplayStatus {
	rewardStatus := ""
	if reward != nil {
		rewardStatus = strings.ToLower(strings.TrimSpace(reward.Status))
	}
	if rewardOverridesStaleStatus && reward != nil && rewardStatus != "pending_evaluation" {
		if td.Status == "" || td.Status == "running" || td.Status == "grading" || td.Status == "pending" {
			if rewardStatus == "evaluated" {
				return ir.StatusEvaluated
			}
			if reward.Passed {
				return ir.StatusPassed
			}
			if td.PostSearchAbandoned {
				return ir.StatusAbandoned
			}
			return ir.StatusFailed
		}
	}
	switch td.Status {
	case "running", "grading", "pending":
		return ir.StatusRunning
	case "cancelled":
		return ir.StatusCancelled
	case "failed":
		return ir.StatusFailed
	}
	if reward != nil {
		if rewardStatus == "pending_evaluation" {
			return ir.StatusPendingEvaluation
		}
		if rewardStatus == "evaluated" {
			return ir.StatusEvaluated
		}
		if reward.Passed {
			return ir.StatusPassed
		}
		if td.PostSearchAbandoned {
			return ir.StatusAbandoned
		}
		return ir.StatusFailed
	}
	if td.PostSearchAbandoned {
		return ir.StatusAbandoned
	}
	if td.Error != "" {
		return ir.StatusFailed
	}
	if td.Status == "completed" {
		return ir.StatusPendingEvaluation
	}
	return ir.StatusUnknown
}

func findAnchorForTime(anchors []turnAnchor, evTS *time.Time) turnAnchor {
	if evTS == nil || len(anchors) == 0 {
		return anchors[len(anchors)-1]
	}
	best := anchors[0]
	for _, a := range anchors {
		if !a.ts.After(*evTS) {
			best = a
		} else {
			break
		}
	}
	return best
}

func parsePBTools(raw []any) []ir.ToolDecl {
	out := make([]ir.ToolDecl, 0, len(raw))
	for _, item := range raw {
		m := asMap(item)
		if m == nil {
			continue
		}
		name := asString(m["name"])
		if name == "" {
			if fn := asMap(m["function"]); fn != nil {
				name = asString(fn["name"])
				out = append(out, ir.ToolDecl{
					Name:        name,
					Description: asString(fn["description"]),
					Parameters:  fn["parameters"],
				})
				continue
			}
			continue
		}
		out = append(out, ir.ToolDecl{
			Name:        name,
			Description: asString(m["description"]),
			Parameters:  m["parameters"],
		})
	}
	return out
}

func toolNamesOf(decls []ir.ToolDecl) []string {
	out := make([]string, 0, len(decls))
	for _, d := range decls {
		out = append(out, d.Name)
	}
	return out
}

func diffToolNames(oldNames, newNames []string) (added, removed []string) {
	oldSet := make(map[string]bool, len(oldNames))
	for _, n := range oldNames {
		oldSet[n] = true
	}
	newSet := make(map[string]bool, len(newNames))
	for _, n := range newNames {
		newSet[n] = true
		if !oldSet[n] {
			added = append(added, n)
		}
	}
	for _, n := range oldNames {
		if !newSet[n] {
			removed = append(removed, n)
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	return added, removed
}

func hashJSONAny(v any) [32]byte {
	b, _ := json.Marshal(v)
	return sha256.Sum256(b)
}

func extractPBMessagePlainText(m map[string]any) string {
	var parts []string
	for _, p := range asSlice(m["parts"]) {
		pm := asMap(p)
		if pm == nil {
			continue
		}
		if t := asString(pm["text"]); t != "" {
			parts = append(parts, t)
		}
	}
	if len(parts) == 0 {
		if c := asString(m["content"]); c != "" {
			parts = append(parts, c)
		}
	}
	return strings.Join(parts, "\n")
}

func convertPBRequestMessage(m map[string]any) ir.Message {
	protoRole := asString(m["role"])
	if protoRole == "" {
		protoRole = "user"
	}
	var blocks []ir.ContentBlock
	allToolResults := true
	hasToolResult := false

	for _, rawP := range asSlice(m["parts"]) {
		pm := asMap(rawP)
		if pm == nil {
			continue
		}
		kind := asString(pm["type"])
		if kind == "" {
			kind = asString(pm["kind"])
		}
		switch kind {
		case "text":
			txt := asString(pm["text"])
			if txt != "" {
				blocks = append(blocks, ir.ContentBlock{Type: "text", Text: txt})
				allToolResults = false
			}
		case "thinking":
			blocks = append(blocks, ir.ContentBlock{
				Type:      "thinking",
				Text:      asString(pm["text"]),
				Signature: asString(pm["signature"]),
			})
			allToolResults = false
		case "tool_call", "tool_use":
			toolName := asString(pm["name"])
			var toolInput any
			var toolInputRaw string
			if rawArgs := asString(pm["arguments"]); rawArgs != "" {
				toolInput, toolInputRaw = parseToolInputWithRaw(toolName, rawArgs)
			} else if pm["input"] != nil {
				toolInput, toolInputRaw = normalizeToolInputWithRaw(toolName, pm["input"])
			}
			blocks = append(blocks, ir.ContentBlock{
				Type:         "tool_use",
				ToolCallID:   firstNonEmpty(asString(pm["id"]), asString(pm["tool_call_id"])),
				ToolName:     toolName,
				ToolInput:    toolInput,
				ToolInputRaw: toolInputRaw,
			})
			allToolResults = false
		case "tool_result":
			hasToolResult = true
			blocks = append(blocks, ir.ContentBlock{
				Type:       "tool_result",
				ToolCallID: firstNonEmpty(asString(pm["tool_call_id"]), asString(pm["id"])),
				ToolName:   asString(pm["name"]),
				Content:    asString(pm["content"]),
				IsError:    asBool(pm["is_error"]),
			})
		case "image":
			blocks = append(blocks, ir.ContentBlock{
				Type:       "image_ref",
				MediaType:  asString(pm["media_type"]),
				URL:        asString(pm["url"]),
				DataBytes:  int64(asInt(pm["data_bytes"])),
				DataSHA256: asString(pm["data_sha256"]),
			})
			allToolResults = false
		default:
			if txt := asString(pm["text"]); txt != "" {
				blocks = append(blocks, ir.ContentBlock{Type: "text", Text: txt})
				allToolResults = false
			}
		}
	}

	if len(blocks) == 0 {
		if content := asString(m["content"]); content != "" {
			blocks = append(blocks, ir.ContentBlock{Type: "text", Text: content})
			allToolResults = false
		}
	}

	role := protoRole
	if protoRole == "user" && hasToolResult && allToolResults {
		role = "tool"
	}

	msg := ir.Message{
		Role:         role,
		ProtocolRole: protoRole,
		Blocks:       blocks,
	}
	msg.Summary = summarizeMessage(&msg)
	return msg
}

func convertPBResponseMessage(ev pbTraceEvent) ir.Message {
	blocks := []ir.ContentBlock{}

	if len(ev.Response) > 0 {
		if think := asString(ev.Response["thinking"]); think != "" {
			blocks = append(blocks, ir.ContentBlock{Type: "thinking", Text: think})
		}
		if text := asString(ev.Response["text"]); text != "" {
			blocks = append(blocks, ir.ContentBlock{Type: "text", Text: text})
		}
		if rawTCs := asSlice(ev.Response["tool_calls"]); len(rawTCs) > 0 {
			for _, item := range rawTCs {
				tc := asMap(item)
				if tc == nil {
					continue
				}
				toolName := asString(tc["name"])
				rawArgs := asString(tc["arguments"])
				toolInput, toolInputRaw := parseToolInputWithRaw(toolName, rawArgs)
				blocks = append(blocks, ir.ContentBlock{
					Type:         "tool_use",
					ToolCallID:   asString(tc["id"]),
					ToolName:     toolName,
					ToolInput:    toolInput,
					ToolInputRaw: toolInputRaw,
				})
			}
		}
	} else {
		// Preview fallback
		if think := asString(ev.ResponsePreview["thinking"]); think != "" {
			blocks = append(blocks, ir.ContentBlock{Type: "thinking", Text: think})
		}
		if text := asString(ev.ResponsePreview["text"]); text != "" {
			blocks = append(blocks, ir.ContentBlock{Type: "text", Text: text})
		}
		for _, tc := range ev.ToolCalls {
			rawArgs := firstNonEmpty(tc.Arguments, tc.ArgumentsPreview)
			toolInput, toolInputRaw := parseToolInputWithRaw(tc.Name, rawArgs)
			blocks = append(blocks, ir.ContentBlock{
				Type:         "tool_use",
				ToolCallID:   tc.ID,
				ToolName:     tc.Name,
				ToolInput:    toolInput,
				ToolInputRaw: toolInputRaw,
			})
		}
	}

	if ev.Error != "" && len(blocks) == 0 {
		blocks = append(blocks, ir.ContentBlock{Type: "text", Text: "[Gateway Error] " + ev.Error})
	}

	msg := ir.Message{
		Role:         "assistant",
		ProtocolRole: "assistant",
		Blocks:       blocks,
	}
	msg.Summary = summarizeMessage(&msg)
	return msg
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

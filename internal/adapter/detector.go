package adapter

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io/fs"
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

// LoadPath inspects path (zip archive, directory, or single json/jsonl file), detects its format,
// and normalizes it into a Canonical DatasetBundle.
func LoadPath(path string, sourceKind ir.SourceKind, label string) (*ir.DatasetBundle, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve path %q: %w", path, err)
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return nil, fmt.Errorf("stat %q: %w", absPath, err)
	}
	if label == "" {
		label = filepath.Base(absPath)
	}
	datasetID := makeDatasetID(absPath)

	if !info.IsDir() {
		lower := strings.ToLower(absPath)
		if strings.HasSuffix(lower, ".zip") {
			if sourceKind == "" {
				sourceKind = ir.SourceZip
			}
			return loadPrismBenchZip(absPath, datasetID, sourceKind, label)
		}
		if sourceKind == "" {
			sourceKind = ir.SourceFile
		}
		return loadSingleFile(absPath, datasetID, sourceKind, label)
	}

	if sourceKind == "" {
		sourceKind = ir.SourceDir
	}

	// 1. Check if directory itself is a PrismBench export or job dir.
	if isPrismBenchExportDir(absPath) || isPrismBenchJobDir(absPath) {
		return loadPrismBenchDir(absPath, datasetID, sourceKind, label)
	}

	// 2. Check if directory is a PrismBench runs root (contains child job dirs).
	if jobDirs := findPrismBenchJobDirs(absPath); len(jobDirs) > 0 {
		return loadPrismBenchRunsRoot(absPath, jobDirs, datasetID, sourceKind, label)
	}

	// 3. Check if directory is a single Antigravity conversation dir or brain root.
	if tp := resolveAGYTranscriptPath(absPath); tp != "" {
		return loadAGYBrainDir(absPath, []string{tp}, datasetID, sourceKind, label)
	}
	if agyFiles := findAGYTranscriptFiles(absPath); len(agyFiles) > 0 {
		return loadAGYBrainDir(absPath, agyFiles, datasetID, sourceKind, label)
	}

	// 4. Generic directory scan of trajectory files (.jsonl / .json).
	return loadGenericDir(absPath, datasetID, sourceKind, label)
}

// IsSinglePrismBenchDir reports whether dir is a single PrismBench job or export directory.
func IsSinglePrismBenchDir(dir string) bool {
	return isPrismBenchExportDir(dir) || isPrismBenchJobDir(dir)
}

func isPrismBenchExportDir(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "schema.json"))
	if err != nil {
		return false
	}
	return strings.Contains(string(data), "prismbench.export")
}

func isPrismBenchJobDir(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "manifest.lock.json")); err == nil {
		if info, err := os.Stat(filepath.Join(dir, "trials")); err == nil && info.IsDir() {
			return true
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "trials.jsonl")); err == nil {
		if _, err := os.Stat(filepath.Join(dir, "job.json")); err == nil {
			return true
		}
	}
	return false
}

func findPrismBenchJobDirs(root string) []string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		child := filepath.Join(root, e.Name())
		if isPrismBenchExportDir(child) || isPrismBenchJobDir(child) {
			out = append(out, child)
		}
	}
	sort.Strings(out)
	return out
}

func detectFileFormat(path string) (ir.FormatKind, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	// Check filename hints first for PrismBench raw llm_trace.jsonl
	base := filepath.Base(path)
	if base == "llm_trace.jsonl" {
		return ir.FormatPrismBenchV1, nil
	}

	// Read first 64 KiB to sniff JSON / JSONL structure.
	buf := make([]byte, 64*1024)
	n, err := f.Read(buf)
	if err != nil && n == 0 {
		return ir.FormatGenericJSONL, nil
	}
	sample := strings.TrimSpace(string(buf[:n]))
	if sample == "" {
		return ir.FormatGenericJSONL, nil
	}

	// Try first line as JSON object (for JSONL), or full file for small JSON.
	firstLine := sample
	if idx := strings.IndexByte(sample, '\n'); idx >= 0 {
		firstLine = strings.TrimSpace(sample[:idx])
	}

	var obj map[string]any
	if err := json.Unmarshal([]byte(firstLine), &obj); err != nil {
		// Might be a pretty-printed multi-line JSON file: read full file (up to 32MB) or inspect keys.
		if strings.HasSuffix(strings.ToLower(path), ".json") {
			data, rErr := os.ReadFile(path)
			if rErr == nil {
				_ = json.Unmarshal(data, &obj)
			}
		}
	}

	if obj != nil {
		// ATIF trajectory.json
		if _, hasSteps := obj["steps"]; hasSteps {
			if _, hasSchema := obj["schema_version"]; hasSchema || obj["session_id"] != nil {
				return ir.FormatATIFV1, nil
			}
		}
		// Antigravity (AGY) transcript JSONL
		if isAGYRecordObject(obj) {
			return ir.FormatAntigravity, nil
		}
		// PrismBench standalone llm_trace.jsonl
		if asString(obj["stream"]) == "llm" && (obj["trial_id"] != nil || obj["ttft_ms"] != nil) {
			return ir.FormatPrismBenchV1, nil
		}
		// Codex CLI session JSONL
		t := asString(obj["type"])
		if t == "session_meta" || t == "response_item" || t == "event_msg" || t == "turn_context" || t == "token_usage_record" || t == "compacted" {
			return ir.FormatCodexCLI, nil
		}
		// Claude Code JSONL
		if obj["sessionId"] != nil || obj["parentUuid"] != nil || t == "file-history-snapshot" || t == "progress" || t == "queue-operation" ||
			((t == "user" || t == "assistant" || t == "system" || t == "summary") && obj["uuid"] != nil) {
			return ir.FormatClaudeCode, nil
		}
		// TrajViewer v1
		if obj["trajs"] != nil || (obj["request_id"] != nil && obj["record"] != nil) {
			return ir.FormatTrajViewerV1, nil
		}
		if ctxObj := asMap(obj["context"]); ctxObj != nil && ctxObj["trajs"] != nil {
			return ir.FormatTrajViewerV1, nil
		}
	}

	// Fallback check on raw text markers for multi-line JSONL where line 1 is metadata
	if strings.Contains(sample, `"step_index"`) && (strings.Contains(sample, `"PLANNER_RESPONSE"`) || strings.Contains(sample, `"USER_INPUT"`) || strings.Contains(sample, `"SYSTEM_MESSAGE"`)) {
		return ir.FormatAntigravity, nil
	}
	if strings.Contains(sample, `"session_meta"`) || strings.Contains(sample, `"response_item"`) {
		return ir.FormatCodexCLI, nil
	}
	if strings.Contains(sample, `"sessionId"`) || strings.Contains(sample, `"parentUuid"`) {
		return ir.FormatClaudeCode, nil
	}
	if strings.Contains(sample, `"schema_version"`) && strings.Contains(sample, `"steps"`) {
		return ir.FormatATIFV1, nil
	}

	return ir.FormatGenericJSONL, nil
}

func loadSingleFile(path, datasetID string, sourceKind ir.SourceKind, label string) (*ir.DatasetBundle, error) {
	format, err := detectFileFormat(path)
	if err != nil {
		return nil, err
	}

	var trials []*ir.TrialRecord
	switch format {
	case ir.FormatPrismBenchV1:
		tr, err := parseStandalonePrismBenchLLMTrace(path, datasetID, "default")
		if err != nil {
			return nil, err
		}
		trials = []*ir.TrialRecord{tr}
	case ir.FormatClaudeCode:
		tr, err := parseClaudeCodeFile(path, datasetID, "default")
		if err != nil {
			return nil, err
		}
		trials = []*ir.TrialRecord{tr}
	case ir.FormatCodexCLI:
		tr, err := parseCodexFile(path, datasetID, "default")
		if err != nil {
			return nil, err
		}
		trials = []*ir.TrialRecord{tr}
	case ir.FormatAntigravity:
		tr, err := parseAGYFile(path, datasetID, "default")
		if err != nil {
			return nil, err
		}
		trials = []*ir.TrialRecord{tr}
	case ir.FormatATIFV1:
		tr, err := parseATIFFile(path, datasetID, "default")
		if err != nil {
			return nil, err
		}
		trials = []*ir.TrialRecord{tr}
	case ir.FormatTrajViewerV1, ir.FormatGenericJSONL:
		trs, detectedFmt, err := parseGenericFile(path, datasetID, "default")
		if err != nil {
			return nil, err
		}
		if detectedFmt != "" {
			format = detectedFmt
		}
		trials = trs
	default:
		return nil, fmt.Errorf("unsupported format %q", format)
	}

	job := ir.JobSummary{
		ID:         "default",
		DatasetID:  datasetID,
		Name:       label,
		Status:     "completed",
		CreatedAt:  time.Now().UTC(),
		TrialCount: len(trials),
	}
	for _, tr := range trials {
		if tr.IR.Summary.DisplayStatus == ir.StatusPassed {
			job.PassedCount++
		} else if tr.IR.Summary.DisplayStatus == ir.StatusFailed || tr.IR.Summary.DisplayStatus == ir.StatusAbandoned {
			job.FailedCount++
		}
	}

	bundle := &ir.DatasetBundle{
		Summary: ir.DatasetSummary{
			ID:         datasetID,
			Label:      label,
			SourcePath: path,
			SourceKind: sourceKind,
			Format:     format,
			LoadedAt:   time.Now().UTC(),
		},
		Jobs:   []ir.JobSummary{job},
		Trials: trials,
		Tree:   buildFileTree(label, trials),
	}
	finalizeDatasetSummary(bundle)
	return bundle, nil
}

func loadGenericDir(dir, datasetID string, sourceKind ir.SourceKind, label string) (*ir.DatasetBundle, error) {
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != dir && ((strings.HasPrefix(name, ".") && name != ".system_generated") || name == "node_modules" || name == "subagents") {
				return filepath.SkipDir
			}
			return nil
		}
		lower := strings.ToLower(name)
		if strings.HasSuffix(lower, ".jsonl") || strings.HasSuffix(lower, ".json") {
			if lower == "transcript.jsonl" {
				// Avoid duplicate trial if sibling transcript_full.jsonl exists.
				if info, statErr := os.Stat(filepath.Join(filepath.Dir(p), "transcript_full.jsonl")); statErr == nil && !info.IsDir() && info.Size() > 0 {
					return nil
				}
			}
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)

	type fileLoadResult struct {
		format ir.FormatKind
		trials []*ir.TrialRecord
	}
	loaded := make([]fileLoadResult, len(files))
	loadOne := func(idx int) {
		fpath := files[idx]
		if _, err := detectFileFormat(fpath); err != nil {
			return
		}
		sub, err := loadSingleFile(fpath, datasetID, ir.SourceFile, filepath.Base(fpath))
		if err != nil || len(sub.Trials) == 0 {
			return
		}
		for _, tr := range sub.Trials {
			rel, _ := filepath.Rel(dir, fpath)
			if rel != "" {
				tr.IR.Summary.SourcePath = rel
			}
			tr.IR.Summary.DatasetID = datasetID
		}
		loaded[idx] = fileLoadResult{format: sub.Summary.Format, trials: sub.Trials}
	}

	if len(files) <= 1 {
		for i := range files {
			loadOne(i)
		}
	} else {
		workers := runtime.GOMAXPROCS(0)
		if workers < 2 {
			workers = 2
		}
		if workers > len(files) {
			workers = len(files)
		}
		var nextIdx atomic.Int64
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for {
					idx := int(nextIdx.Add(1) - 1)
					if idx >= len(files) {
						return
					}
					loadOne(idx)
				}
			}()
		}
		wg.Wait()
	}

	var trials []*ir.TrialRecord
	formatCounts := map[ir.FormatKind]int{}
	seenIDs := map[string]int{}
	for _, res := range loaded {
		if len(res.trials) == 0 {
			continue
		}
		formatCounts[res.format] += len(res.trials)
		for _, tr := range res.trials {
			if tr != nil && tr.IR != nil {
				baseID := tr.IR.Summary.ID
				seenIDs[baseID]++
				if seenIDs[baseID] > 1 {
					tr.IR.Summary.ID = fmt.Sprintf("%s__%d", baseID, seenIDs[baseID])
				}
			}
			trials = append(trials, tr)
		}
	}

	dominant := ir.FormatGenericJSONL
	best := 0
	for fk, c := range formatCounts {
		if c > best {
			best = c
			dominant = fk
		}
	}

	job := ir.JobSummary{
		ID:         "default",
		DatasetID:  datasetID,
		Name:       label,
		Status:     "completed",
		CreatedAt:  time.Now().UTC(),
		TrialCount: len(trials),
	}
	for _, tr := range trials {
		if tr.IR.Summary.DisplayStatus == ir.StatusPassed {
			job.PassedCount++
		} else if tr.IR.Summary.DisplayStatus == ir.StatusFailed || tr.IR.Summary.DisplayStatus == ir.StatusAbandoned {
			job.FailedCount++
		}
	}

	bundle := &ir.DatasetBundle{
		Summary: ir.DatasetSummary{
			ID:         datasetID,
			Label:      label,
			SourcePath: dir,
			SourceKind: sourceKind,
			Format:     dominant,
			LoadedAt:   time.Now().UTC(),
		},
		Jobs:   []ir.JobSummary{job},
		Trials: trials,
		Tree:   buildFileTree(label, trials),
	}
	finalizeDatasetSummary(bundle)
	return bundle, nil
}

// isZipPrismBench verifies a zip archive looks like prismbench.export.v1.
func isZipPrismBench(zr *zip.Reader) bool {
	for _, f := range zr.File {
		name := strings.TrimPrefix(f.Name, "./")
		if name == "schema.json" || name == "trials.jsonl" || name == "manifest.lock.json" {
			return true
		}
	}
	return false
}

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/prismtraj/prismtraj/internal/export"
	"github.com/prismtraj/prismtraj/internal/index"
	"github.com/prismtraj/prismtraj/internal/ir"
	"github.com/prismtraj/prismtraj/internal/mcp"
	"github.com/prismtraj/prismtraj/internal/timeline"
	"github.com/prismtraj/prismtraj/internal/tools"
	"github.com/prismtraj/prismtraj/internal/webembed"
)

const (
	Version          = "0.2.0"
	maxJSONBodyBytes = 4 << 20   // 4 MiB for JSON API payloads
	maxUploadBytes   = 512 << 20 // 512 MiB for archive uploads
)

// Server exposes the PrismTraj REST API, Streamable HTTP MCP, and embedded React SPA.
type Server struct {
	mgr      *index.Manager
	registry *tools.Registry
	mcpSrv   *mcp.Server
	mux      *http.ServeMux
	webFS    fs.FS
	version  string
}

// NewServer constructs an HTTP handler wired to mgr and the embedded web dist.
func NewServer(mgr *index.Manager) (*Server, error) {
	distFS, err := webembed.DistFS()
	if err != nil {
		return nil, fmt.Errorf("load embedded web dist: %w", err)
	}
	reg := tools.NewRegistry(mgr)
	s := &Server{
		mgr:      mgr,
		registry: reg,
		mcpSrv:   mcp.NewInteractiveServer(reg, Version),
		mux:      http.NewServeMux(),
		webFS:    distFS,
		version:  Version,
	}
	s.registerRoutes()
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	serveWithGzip(w, r, s.mux)
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/v1/datasets", s.handleListDatasets)
	s.mux.HandleFunc("POST /api/v1/datasets", s.handleMountDataset)
	s.mux.HandleFunc("POST /api/v1/datasets/upload", s.handleUploadDataset)
	s.mux.HandleFunc("POST /api/v1/datasets/{id}/reload", s.handleReloadDataset)
	s.mux.HandleFunc("DELETE /api/v1/datasets/{id}", s.handleDeleteDataset)
	s.mux.HandleFunc("GET /api/v1/datasets/{id}/events", s.handleDatasetEvents)
	s.mux.HandleFunc("GET /api/v1/datasets/{id}/trials", s.handleDatasetTrials)
	s.mux.HandleFunc("GET /api/v1/datasets/{id}/export", s.handleDatasetExport)
	s.mux.HandleFunc("GET /api/v1/export", s.handleExportAll)

	s.mux.HandleFunc("GET /api/v1/trials/{id}/ir", s.handleTrialIR)
	s.mux.HandleFunc("GET /api/v1/trials/{id}/changes", s.handleTrialChanges)
	s.mux.HandleFunc("GET /api/v1/trials/{id}/timeline", s.handleTrialTimeline)
	s.mux.HandleFunc("GET /api/v1/trials/{id}/perfetto.json", s.handleTrialPerfetto)
	s.mux.HandleFunc("GET /api/v1/trials/{id}/issues", s.handleTrialIssues)
	s.mux.HandleFunc("GET /api/v1/trials/{id}/raw", s.handleTrialRaw)
	s.mux.HandleFunc("GET /api/v1/trials/{id}/curation", s.handleGetTrialCuration)
	s.mux.HandleFunc("DELETE /api/v1/trials/{id}/curation", s.handleDeleteTrialCuration)
	s.mux.HandleFunc("GET /api/v1/ai/config", s.handleAIConfig)
	s.mux.HandleFunc("POST /api/v1/trials/{id}/ai/curate", s.handleTrialAICurate)

	s.mux.HandleFunc("POST /api/v1/search", s.handleSearchPost)
	s.mux.HandleFunc("GET /api/v1/search", s.handleSearchGet)

	s.mux.HandleFunc("POST /api/v1/analytics/pareto", s.handleAnalyticsPareto)
	s.mux.HandleFunc("POST /api/v1/analytics/ab-compare", s.handleAnalyticsABCompare)
	s.mux.HandleFunc("POST /api/v1/analytics/funnel", s.handleAnalyticsFunnel)

	// Single-source AI analysis tools (read-only scope) + Streamable HTTP MCP endpoint
	s.mux.HandleFunc("GET /api/v1/tools", s.handleListTools)
	s.mux.HandleFunc("POST /api/v1/tools/{name}", s.handleCallTool)
	s.mux.Handle("POST /mcp", s.mcpSrv)

	// Embedded SPA static files + fallback
	s.mux.HandleFunc("/", s.handleSPA)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ok",
		"version":  s.version,
		"datasets": len(s.mgr.ListDatasets()),
	})
}

func (s *Server) handleListDatasets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"datasets": s.mgr.ListDatasets(),
	})
}

func (s *Server) handleMountDataset(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	var body struct {
		Path  string `json:"path"`
		Label string `json:"label"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body: "+err.Error())
		return
	}
	p := expandTilde(strings.TrimSpace(body.Path))
	if p == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	ds, err := s.mgr.MountPath(p, "", strings.TrimSpace(body.Label))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dataset": ds,
	})
}

func (s *Server) handleUploadDataset(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "parse multipart upload: "+err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing multipart field 'file': "+err.Error())
		return
	}
	defer file.Close()

	datasetKey := strings.TrimSpace(r.FormValue("dataset_key"))
	if datasetKey == "" {
		datasetKey = strings.TrimSpace(r.URL.Query().Get("dataset_key"))
	}
	label := strings.TrimSpace(r.FormValue("label"))
	if label == "" {
		label = strings.TrimSpace(r.URL.Query().Get("label"))
	}

	ds, err := s.mgr.SaveUpload(header.Filename, file, index.UploadOptions{
		DatasetKey: datasetKey,
		Label:      label,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dataset": ds,
	})
}

func (s *Server) handleReloadDataset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ds, err := s.mgr.ReloadDataset(id)
	if err != nil {
		if errors.Is(err, index.ErrDatasetNotFound) {
			writeError(w, http.StatusNotFound, fmt.Sprintf("dataset %q not found", id))
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dataset": ds,
	})
}

func (s *Server) handleDeleteDataset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.mgr.DeleteDataset(id) {
		writeError(w, http.StatusNotFound, fmt.Sprintf("dataset %q not found", id))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleDatasetEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	id := r.PathValue("id")
	eventsCh, initEv, err := s.mgr.WatchDataset(r.Context(), id)
	if err != nil {
		if errors.Is(err, index.ErrDatasetNotFound) {
			writeError(w, http.StatusNotFound, fmt.Sprintf("dataset %q not found", id))
			return
		}
		if errors.Is(err, index.ErrDatasetNotWatchable) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("dataset %q is not watchable", id))
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	writeSSE := func(ev index.LiveEvent) bool {
		payload, err := json.Marshal(ev)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Event, payload); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if initEv != nil {
		if !writeSSE(*initEv) {
			return
		}
	}

	pingTicker := time.NewTicker(20 * time.Second)
	defer pingTicker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-pingTicker.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case ev, open := <-eventsCh:
			if !open {
				return
			}
			if !writeSSE(ev) {
				return
			}
			if ev.Event == "dataset.deleted" {
				return
			}
		}
	}
}

func (s *Server) handleDatasetTrials(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	q := r.URL.Query()
	res, ok := s.mgr.QueryDatasetTrials(id, index.TrialQuery{
		JobID:  q.Get("job_id"),
		Status: q.Get("status"),
		Search: q.Get("q"),
		SortBy: q.Get("sort"),
		Order:  q.Get("order"),
	})
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("dataset %q not found", id))
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDatasetExport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tables, ok := s.mgr.ExportTables([]string{id})
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("dataset %q not found", id))
		return
	}
	s.writeExportResponse(w, r, sanitizeDownloadFilename(id), tables)
}

func (s *Server) handleExportAll(w http.ResponseWriter, r *http.Request) {
	var dsIDs []string
	if raw := strings.TrimSpace(r.URL.Query().Get("dataset_id")); raw != "" {
		dsIDs = strings.Split(raw, ",")
	}
	tables, ok := s.mgr.ExportTables(dsIDs)
	if !ok {
		writeError(w, http.StatusNotFound, "requested dataset not found")
		return
	}
	baseName := "prismtraj-export"
	if len(dsIDs) == 1 {
		baseName = sanitizeDownloadFilename(dsIDs[0])
	}
	s.writeExportResponse(w, r, baseName, tables)
}

func (s *Server) writeExportResponse(w http.ResponseWriter, r *http.Request, baseName string, tables *export.Tables) {
	q := r.URL.Query()
	table := strings.TrimSpace(q.Get("table"))
	format := strings.ToLower(strings.TrimSpace(q.Get("format")))

	if table != "" {
		if format == "" {
			format = "jsonl"
		}
		if format != "jsonl" && format != "csv" {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported table format %q (use jsonl or csv)", format))
			return
		}
		ct := "application/x-ndjson; charset=utf-8"
		if format == "csv" {
			ct = "text/csv; charset=utf-8"
		}
		safeTable := sanitizeDownloadFilename(table)
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s.%s"`, baseName, safeTable, format))
		if err := tables.WriteSingleTable(w, table, format); err != nil {
			// If headers weren't flushed yet, report error cleanly.
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}

	if format != "" && format != "zip" {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported bundle format %q (use zip, or specify ?table=...&format=csv|jsonl)", format))
		return
	}
	zipBytes, err := tables.ZipBytes()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "build export zip: "+err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-analysis.zip"`, baseName))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(zipBytes)
}

func (s *Server) handleTrialIR(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if r.Method != http.MethodHead && acceptsGzip(r.Header.Get("Accept-Encoding")) {
		gzBytes, ok, err := s.mgr.GetGzippedIR(id)
		if !ok {
			writeError(w, http.StatusNotFound, fmt.Sprintf("trial %q not found", id))
			return
		}
		if err == nil {
			writeGzippedJSON(w, gzBytes)
			return
		}
	}
	rec, ok := s.mgr.GetTrial(id)
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("trial %q not found", id))
		return
	}
	writeJSON(w, http.StatusOK, rec.IR)
}

func (s *Server) handleTrialChanges(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if r.Method != http.MethodHead && acceptsGzip(r.Header.Get("Accept-Encoding")) {
		gzBytes, ok, err := s.mgr.GetGzippedChanges(id)
		if !ok {
			writeError(w, http.StatusNotFound, fmt.Sprintf("trial %q not found", id))
			return
		}
		if err == nil {
			writeGzippedJSON(w, gzBytes)
			return
		}
	}
	rep, ok := s.mgr.GetChanges(id)
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("trial %q not found", id))
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleTrialTimeline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if r.Method != http.MethodHead && acceptsGzip(r.Header.Get("Accept-Encoding")) {
		gzBytes, ok, err := s.mgr.GetGzippedTimeline(id)
		if !ok {
			writeError(w, http.StatusNotFound, fmt.Sprintf("trial %q not found", id))
			return
		}
		if err == nil {
			writeGzippedJSON(w, gzBytes)
			return
		}
	}
	tl, ok := s.mgr.GetTimeline(id)
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("trial %q not found", id))
		return
	}
	writeJSON(w, http.StatusOK, tl)
}

func (s *Server) handleTrialPerfetto(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, ok := s.mgr.GetTrial(id)
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("trial %q not found", id))
		return
	}
	tl, _ := s.mgr.GetTimeline(id)
	trace := timeline.BuildPerfettoTrace(rec, tl)

	safeID := sanitizeDownloadFilename(id)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-perfetto.json"`, safeID))
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(trace)
}

func (s *Server) handleTrialIssues(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, ok := s.mgr.GetTrial(id)
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("trial %q not found", id))
		return
	}
	issues := rec.IR.Diagnostics
	if issues == nil {
		issues = []ir.Diagnostic{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"trial_id":        id,
		"total_locations": len(issues),
		"issues":          issues,
	})
}

func (s *Server) handleTrialRaw(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, ok := s.mgr.GetTrial(id)
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("trial %q not found", id))
		return
	}
	records := rec.RawRecords
	if records == nil {
		records = []json.RawMessage{}
	}
	total := len(records)

	q := r.URL.Query()
	offset := 0
	limit := 200
	if v, err := strconv.Atoi(q.Get("offset")); err == nil && v >= 0 {
		offset = v
	}
	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 && v <= 2000 {
		limit = v
	}
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"trial_id":    id,
		"source_path": rec.RawFile,
		"format":      rec.IR.Summary.Format,
		"total_lines": total,
		"offset":      offset,
		"limit":       limit,
		"records":     records[offset:end],
	})
}

func (s *Server) handleListTools(w http.ResponseWriter, r *http.Request) {
	scopes := tools.ReadAndCurateScopes()
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("scope")), "read") {
		scopes = tools.ReadOnlyScopes()
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	switch format {
	case "mcp":
		writeJSON(w, http.StatusOK, map[string]any{
			"format":        "mcp",
			"scope":         "read+curate",
			"mcp_endpoint":  "POST /mcp",
			"call_endpoint": "POST /api/v1/tools/{name}",
			"tools":         s.registry.MCPTools(scopes),
		})
	case "openai":
		writeJSON(w, http.StatusOK, map[string]any{
			"format":        "openai",
			"scope":         "read+curate",
			"call_endpoint": "POST /api/v1/tools/{name}",
			"tools":         s.registry.OpenAITools(scopes),
		})
	case "anthropic":
		writeJSON(w, http.StatusOK, map[string]any{
			"format":        "anthropic",
			"scope":         "read+curate",
			"call_endpoint": "POST /api/v1/tools/{name}",
			"tools":         s.registry.AnthropicTools(scopes),
		})
	default:
		writeJSON(w, http.StatusOK, map[string]any{
			"format":        "native",
			"scope":         "read+curate",
			"mcp_endpoint":  "POST /mcp",
			"call_endpoint": "POST /api/v1/tools/{name}",
			"tools":         s.registry.Specs(scopes),
		})
	}
}

func (s *Server) handleCallTool(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("name"))
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "read request body: "+err.Error())
		return
	}
	res := s.registry.Call(name, json.RawMessage(rawBody), tools.ReadAndCurateScopes())
	if res.IsError {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": res.ErrorText,
			"meta":  res.Meta,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"data": res.Data,
		"meta": res.Meta,
	})
}

func (s *Server) handleGetTrialCuration(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.mgr.GetTrial(id); !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("trial %q not found", id))
		return
	}
	cur, ok := s.mgr.Curations().Get(id)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{
			"trial_id":     id,
			"has_curation": false,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"trial_id":     id,
		"has_curation": true,
		"curation":     cur,
	})
}

func (s *Server) handleDeleteTrialCuration(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.mgr.Curations().Delete(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"trial_id": id,
		"reset":    true,
	})
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "unknown api endpoint")
		return
	}
	clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(r.URL.Path)), "/")
	if clean == "" || clean == "." {
		clean = "index.html"
	}
	if f, err := s.webFS.Open(clean); err == nil {
		stat, _ := f.Stat()
		f.Close()
		if stat != nil && !stat.IsDir() {
			http.FileServer(http.FS(s.webFS)).ServeHTTP(w, r)
			return
		}
	}
	// Fallback to index.html for SPA client routing
	data, err := fs.ReadFile(s.webFS, "index.html")
	if err != nil {
		http.Error(w, "embedded index.html missing", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func expandTilde(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeGzippedJSON(w http.ResponseWriter, gzBytes []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Set("Content-Length", strconv.Itoa(len(gzBytes)))
	if !hasVaryAcceptEncoding(w.Header().Values("Vary")) {
		w.Header().Add("Vary", "Accept-Encoding")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(gzBytes)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

func sanitizeDownloadFilename(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "._")
	if out == "" {
		return "trial"
	}
	return out
}

package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/prismtraj/prismtraj/internal/analytics"
	"github.com/prismtraj/prismtraj/internal/search"
)

func (s *Server) handleSearchPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	var req search.SearchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid search request: "+err.Error())
		return
	}
	resp, err := s.mgr.Search(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSearchGet(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	req := search.SearchRequest{
		Query:         q.Get("q"),
		Regex:         q.Get("regex") == "1" || strings.EqualFold(q.Get("regex"), "true"),
		CaseSensitive: q.Get("case") == "1" || strings.EqualFold(q.Get("case"), "true"),
		Status:        q.Get("status"),
		OnlyErrors:    q.Get("only_errors") == "1" || strings.EqualFold(q.Get("only_errors"), "true"),
	}
	if ds := strings.TrimSpace(q.Get("dataset_id")); ds != "" {
		req.DatasetIDs = strings.Split(ds, ",")
	}
	if tids := strings.TrimSpace(q.Get("trial_id")); tids != "" {
		req.TrialIDs = strings.Split(tids, ",")
	}
	if roles := strings.TrimSpace(q.Get("role")); roles != "" {
		req.Roles = strings.Split(roles, ",")
	}
	if bts := strings.TrimSpace(q.Get("block_type")); bts != "" {
		req.BlockTypes = strings.Split(bts, ",")
	}
	if tools := strings.TrimSpace(q.Get("tool")); tools != "" {
		req.ToolNames = strings.Split(tools, ",")
	}
	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 {
		req.Limit = v
	}
	if v, err := strconv.Atoi(q.Get("offset")); err == nil && v >= 0 {
		req.Offset = v
	}
	resp, err := s.mgr.Search(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAnalyticsPareto(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	var req analytics.ParetoRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid pareto request: "+err.Error())
		return
	}
	recs := s.mgr.ListAllTrialRecords()
	resp := analytics.ComputePareto(recs, req)
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAnalyticsABCompare(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	var req analytics.ABCompareRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid ab-compare request: "+err.Error())
		return
	}
	recs := s.mgr.ListAllTrialRecords()
	resp := analytics.ComputeABCompare(recs, req)
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAnalyticsFunnel(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	var req analytics.FunnelRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid funnel request: "+err.Error())
		return
	}
	recs := s.mgr.ListAllTrialRecords()
	resp := analytics.ComputeFunnel(recs, req)
	writeJSON(w, http.StatusOK, resp)
}

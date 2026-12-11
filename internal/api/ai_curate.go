package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/prismtraj/prismtraj/internal/ai"
)

func (s *Server) handleAIConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, ai.DetectServerDefaults())
}

func (s *Server) handleTrialAICurate(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if _, ok := s.mgr.GetTrial(id); !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("trial %q not found", id))
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	var cfg ai.LLMConfig
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&cfg)
	}

	merged := ai.MergeWithEnv(cfg)
	if merged.BaseURL == "" || merged.Model == "" {
		writeError(w, http.StatusBadRequest, "LLM base_url and model are required (configure in UI or via PRISMTRAJ_LLM_BASE_URL / PRISMTRAJ_LLM_MODEL)")
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	curator := ai.NewCurator(s.mgr, s.registry)
	_ = curator.CurateTrial(r.Context(), id, merged, func(ev ai.CurateEvent) {
		b, err := json.Marshal(ev)
		if err != nil {
			return
		}
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, string(b))
		flusher.Flush()
	})
}

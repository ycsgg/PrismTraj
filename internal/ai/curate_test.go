package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/prismtraj/prismtraj/internal/index"
	"github.com/prismtraj/prismtraj/internal/tools"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCuratorOpenAILoopEndToEnd(t *testing.T) {
	mgr, err := index.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	tracePath := filepath.Join(dir, "sample.jsonl")
	if err := os.WriteFile(tracePath, []byte(`{"role":"user","content":"Fix login timeout"}`+"\n"+`{"role":"assistant","content":"Fixed timeout in auth.go"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.MountPath(tracePath, "", "sample"); err != nil {
		t.Fatal(err)
	}
	trialID := mgr.ListAllTrialRecords()[0].IR.Summary.ID

	var round atomic.Int32
	reg := tools.NewRegistry(mgr)
	curator := NewCurator(mgr, reg)
	curator.httpClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			n := round.Add(1)
			var payload map[string]any
			switch n {
			case 1:
				payload = map[string]any{
					"choices": []map[string]any{{
						"message": map[string]any{
							"role": "assistant",
							"tool_calls": []map[string]any{{
								"id":   "call_1",
								"type": "function",
								"function": map[string]any{
									"name":      "list_conversations",
									"arguments": `{"trial_id":"` + trialID + `"}`,
								},
							}},
						},
					}},
				}
			case 2:
				payload = map[string]any{
					"choices": []map[string]any{{
						"message": map[string]any{
							"role": "assistant",
							"tool_calls": []map[string]any{
								{
									"id":   "call_2",
									"type": "function",
									"function": map[string]any{
										"name":      "annotate_conversations",
										"arguments": `{"trial_id":"` + trialID + `","curated_by":"mock-llm","updates":[{"conv_id":"main","display_title":"Auth Timeout Fix","role_tag":"Executor"}]}`,
									},
								},
								{
									"id":   "call_3",
									"type": "function",
									"function": map[string]any{
										"name":      "curate_summary",
										"arguments": `{"trial_id":"` + trialID + `","task_summary":"Fixed login timeout in auth.go","final_outcome_summary":"Completed cleanly."}`,
									},
								},
							},
						},
					}},
				}
			default:
				payload = map[string]any{
					"choices": []map[string]any{{
						"message": map[string]any{
							"role":    "assistant",
							"content": "Curation finished cleanly.",
						},
					}},
				}
			}
			b, _ := json.Marshal(payload)
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(b)),
			}, nil
		}),
	}

	var events []CurateEvent
	err = curator.CurateTrial(context.Background(), trialID, LLMConfig{
		Protocol: "openai",
		BaseURL:  "http://mock.local",
		APIKey:   "test-key",
		Model:    "mock-model",
	}, func(ev CurateEvent) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatalf("CurateTrial failed: %v", err)
	}

	curationEvents := 0
	doneSeen := false
	for _, ev := range events {
		if ev.Type == "curation" && ev.Curation != nil {
			curationEvents++
		}
		if ev.Type == "done" && ev.HasCuration {
			doneSeen = true
		}
	}
	if curationEvents < 2 || !doneSeen {
		t.Fatalf("expected >=2 live curation events and doneSeen=true, got curationEvents=%d doneSeen=%v", curationEvents, doneSeen)
	}
	saved, ok := mgr.Curations().Get(trialID)
	if !ok || saved.TaskSummary != "Fixed login timeout in auth.go" {
		t.Fatalf("unexpected persisted curation: %+v", saved)
	}
}

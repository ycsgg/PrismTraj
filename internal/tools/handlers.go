package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/prismtraj/prismtraj/internal/analytics"
	"github.com/prismtraj/prismtraj/internal/index"
	"github.com/prismtraj/prismtraj/internal/ir"
	"github.com/prismtraj/prismtraj/internal/search"
)

// Registry is the single-source analytical & curation tool catalog backed by an index.Manager.
// MCP (stdio & HTTP), REST /api/v1/tools, CLI, and future BYOK agents all project from here.
type Registry struct {
	mgr   *index.Manager
	specs map[string]ToolSpec
	order []string
}

// NewRegistry constructs a Registry with all built-in PrismTraj read, curate, and local_fs tools.
func NewRegistry(mgr *index.Manager) *Registry {
	r := &Registry{
		mgr:   mgr,
		specs: make(map[string]ToolSpec),
	}
	r.registerCoreTools()
	r.registerDeepTools()
	r.registerCurateTools()
	return r
}

func (r *Registry) registerCoreTools() {
	r.register(ToolSpec{
		Name:        "list_datasets",
		Description: "List all mounted trajectory datasets with dataset_id, format, trial/pass/fail counts, and total cost.",
		Scope:       ScopeRead,
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		Handler:     r.handleListDatasets,
	})

	r.register(ToolSpec{
		Name:        "list_trials",
		Description: "List trials across one or all mounted datasets with global sorting, pagination, subagent counts, and curation status.",
		Scope:       ScopeRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"dataset_id":    map[string]any{"type": "string", "description": "Optional dataset ID (defaults to all mounted datasets, globally sorted)"},
				"status":        map[string]any{"type": "string", "description": "all | passed | failed | evaluated | pending_evaluation | issues | abandoned | running"},
				"search":        map[string]any{"type": "string", "description": "Filter by task_id, trial_id, name, or axis value"},
				"has_subagents": map[string]any{"type": "boolean", "description": "If true, only return trials with >1 conversations"},
				"sort_by":       map[string]any{"type": "string", "description": "score | turns | cost | duration | issues | subagents | name"},
				"order":         map[string]any{"type": "string", "description": "asc | desc"},
				"limit":         map[string]any{"type": "integer", "description": "Max rows (default 30, max 200)"},
				"offset":        map[string]any{"type": "integer", "description": "Pagination offset"},
			},
		},
		Handler: r.handleListTrials,
	})

	r.register(ToolSpec{
		Name:        "search_trajectories",
		Description: "Cross-trajectory full-text, regex, and structured filter search. Each hit includes a conv-qualified canonical ev: citation ref (e.g. ev:<trial>@<conv_id>:m/0/5).",
		Scope:       ScopeRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query":          map[string]any{"type": "string", "description": "Keywords (AND), quoted phrase, regex, or empty string for filter-only"},
				"regex":          map[string]any{"type": "boolean"},
				"case_sensitive": map[string]any{"type": "boolean"},
				"dataset_ids":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"trial_ids":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"axes":           map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
				"status":         map[string]any{"type": "string", "description": "Optional display_status filter (passed | failed | evaluated | pending_evaluation | abandoned | running)"},
				"roles":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"block_types":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "text | thinking | tool_use | tool_result | tool_span | net | diagnostic | verifier"},
				"tool_names":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"only_errors":    map[string]any{"type": "boolean"},
				"limit":          map[string]any{"type": "integer", "description": "Max hits (default 20, max 100)"},
				"offset":         map[string]any{"type": "integer"},
			},
		},
		Handler: r.handleSearchTrajectories,
	})

	r.register(ToolSpec{
		Name:        "analyze_pareto",
		Description: "Compute grouped cost-performance metrics, 95% Bootstrap CIs, Pass@k / Pass^k, and the Pareto frontier. Unscored local sessions are excluded by default unless include_unscored=true.",
		Scope:       ScopeRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"dataset_ids":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"group_by":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Axes to group by, e.g. [\"model\", \"harness\"]"},
				"x_metric":         map[string]any{"type": "string", "description": "cost | duration | turns | tokens | ttft"},
				"y_metric":         map[string]any{"type": "string", "description": "pass_rate | avg_score | cache_hit | tps"},
				"filters":          map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
				"mode":             map[string]any{"type": "string", "description": "group | trial"},
				"include_unscored": map[string]any{"type": "boolean", "description": "Include trials without pass/score labels (default false)"},
			},
		},
		Handler: r.handleAnalyzePareto,
	})

	r.register(ToolSpec{
		Name:        "compare_ab",
		Description: "Paired A/B statistical comparison (Exact McNemar, Paired Bootstrap, Wilcoxon) with 4-quadrant flip counts and semantic-action divergence turns.",
		Scope:       ScopeRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"dataset_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"group_a":     map[string]any{"type": "object", "description": "{label?, dataset_id?, job_id?, axes?: {k: v}}"},
				"group_b":     map[string]any{"type": "object", "description": "{label?, dataset_id?, job_id?, axes?: {k: v}}"},
				"max_pairs":   map[string]any{"type": "integer", "description": "Max task pairs to return (default 40; flipped pairs prioritized)"},
			},
			"required": []string{"group_a", "group_b"},
		},
		Handler: r.handleCompareAB,
	})

	r.register(ToolSpec{
		Name:        "analyze_funnel",
		Description: "Compute Tool, Shell AST subcommand, ToolDock runtime, and NetDock execution funnel with tight token budget (selectable sections & capped samples).",
		Scope:       ScopeRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"dataset_ids":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"trial_ids":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"filters":         map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
				"group_by":        map[string]any{"type": "string"},
				"sections":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Subset of [tools, shell_ast, tooldock, net, groups] (defaults to all non-empty)"},
				"top_k":           map[string]any{"type": "integer", "description": "Max rows per table (default 15, max 100)"},
				"samples_per_row": map[string]any{"type": "integer", "description": "Sample call refs per row (default 1, max 5; set 0 for pure counts)"},
				"include_glue":    map[string]any{"type": "boolean", "description": "Include shell glue commands like cd/echo/head (default false)"},
			},
		},
		Handler: r.handleAnalyzeFunnel,
	})

	r.register(ToolSpec{
		Name:        "get_trial_detail",
		Description: "General single-trial section inspector: summary | conversations | messages | changes | timeline | issues. For triage prefer get_trial_digest + list_conversations; for reading prefer get_message_window / get_file_diff.",
		Scope:       ScopeRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trial_id":         map[string]any{"type": "string"},
				"section":          map[string]any{"type": "string", "description": "summary | conversations | messages | changes | timeline | issues (default summary)"},
				"conv_id":          map[string]any{"type": "string", "description": "Conversation ID for messages section (defaults to main)"},
				"msg_ref":          map[string]any{"type": "string", "description": "Optional exact msg_ref (e.g. m/0/12) to inspect a single message"},
				"offset":           map[string]any{"type": "integer", "description": "Message pagination offset"},
				"limit":            map[string]any{"type": "integer", "description": "Max messages to return (default 15, max 50)"},
				"max_chars":        map[string]any{"type": "integer", "description": "Max chars per content block (default 1200)"},
				"include_thinking": map[string]any{"type": "boolean", "description": "Include thinking text in messages (default false)"},
				"include_spans":    map[string]any{"type": "boolean", "description": "Include raw swimlane spans in timeline (default false)"},
			},
			"required": []string{"trial_id"},
		},
		Handler: r.handleTrialDetail,
	})

	r.register(ToolSpec{
		Name:        "mount_dataset",
		Description: "Mount a local trajectory file, PrismBench job/runs directory, or .zip export archive into PrismTraj (local filesystem scope only).",
		Scope:       ScopeLocalFS,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":  map[string]any{"type": "string", "description": "Absolute or ~/ path to directory, .zip, or .jsonl/.json file"},
				"label": map[string]any{"type": "string", "description": "Optional display label"},
			},
			"required": []string{"path"},
		},
		Handler: r.handleMountDataset,
	})

	r.register(ToolSpec{
		Name:        "export_tables",
		Description: "Export normalized analytical tables (trials, turns, tool_calls, shell_commands, net_requests, file_changes, diagnostics + manifest.json) to a local directory (local filesystem scope only).",
		Scope:       ScopeLocalFS,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"output_dir":  map[string]any{"type": "string", "description": "Target directory path to write exported files"},
				"format":      map[string]any{"type": "string", "description": "jsonl (default, includes trials.csv) | csv"},
				"dataset_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			},
			"required": []string{"output_dir"},
		},
		Handler: r.handleExportTables,
	})
}

func (r *Registry) handleMountDataset(rawArgs json.RawMessage) *CallResult {
	var args struct {
		Path  string `json:"path"`
		Label string `json:"label"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("mount_dataset", err.Error())
	}
	p := expandHome(strings.TrimSpace(args.Path))
	if p == "" {
		return ErrResult("mount_dataset", "path is required")
	}
	ds, err := r.mgr.MountPath(p, "", strings.TrimSpace(args.Label))
	if err != nil {
		return ErrResult("mount_dataset", err.Error())
	}
	return OKResult("mount_dataset", map[string]any{"dataset": ds}, false, "", "Call list_trials(dataset_id=...) or analyze_pareto() to explore the mounted dataset.")
}

func (r *Registry) handleListDatasets(rawArgs json.RawMessage) *CallResult {
	ds := r.mgr.ListDatasets()
	return OKResult("list_datasets", map[string]any{
		"count":    len(ds),
		"datasets": ds,
	}, false, "", "Call list_trials(dataset_id=...) to browse trials, or analyze_pareto() / analyze_funnel() for aggregate statistics.")
}

func (r *Registry) handleListTrials(rawArgs json.RawMessage) *CallResult {
	var args struct {
		DatasetID    string `json:"dataset_id"`
		Status       string `json:"status"`
		Search       string `json:"search"`
		HasSubagents bool   `json:"has_subagents"`
		SortBy       string `json:"sort_by"`
		Order        string `json:"order"`
		Limit        int    `json:"limit"`
		Offset       int    `json:"offset"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("list_trials", err.Error())
	}
	limit := clampInt(args.Limit, 30, 1, 200)
	offset := max(args.Offset, 0)

	type trialRowWithMeta struct {
		summary       ir.TrialSummary
		convCount     int
		subagentCount int
		hasCuration   bool
	}

	var rawSummaries []ir.TrialSummary
	if args.DatasetID != "" {
		res, ok := r.mgr.QueryDatasetTrials(args.DatasetID, index.TrialQuery{
			Status: args.Status,
			Search: args.Search,
		})
		if !ok {
			return ErrResult("list_trials", fmt.Sprintf("dataset %q not found", args.DatasetID))
		}
		rawSummaries = res.Trials
	} else {
		for _, ds := range r.mgr.ListDatasets() {
			if res, ok := r.mgr.QueryDatasetTrials(ds.ID, index.TrialQuery{
				Status: args.Status,
				Search: args.Search,
			}); ok {
				rawSummaries = append(rawSummaries, res.Trials...)
			}
		}
	}

	enriched := make([]trialRowWithMeta, 0, len(rawSummaries))
	curStore := r.mgr.Curations()
	for _, ts := range rawSummaries {
		convCount := 1
		if rec, ok := r.mgr.GetTrial(ts.ID); ok && rec != nil && rec.IR != nil {
			convCount = len(rec.IR.Conversations)
		}
		subCount := max(convCount-1, 0)
		if args.HasSubagents && subCount == 0 {
			continue
		}
		enriched = append(enriched, trialRowWithMeta{
			summary:       ts,
			convCount:     convCount,
			subagentCount: subCount,
			hasCuration:   curStore != nil && curStore.Has(ts.ID),
		})
	}

	// Global sort across all matched datasets!
	sortBy := strings.ToLower(strings.TrimSpace(args.SortBy))
	desc := !strings.EqualFold(strings.TrimSpace(args.Order), "asc")
	if sortBy != "" {
		sort.SliceStable(enriched, func(i, j int) bool {
			a, b := enriched[i], enriched[j]
			var less bool
			switch sortBy {
			case "turns":
				less = a.summary.Metrics.Turns < b.summary.Metrics.Turns
			case "cost":
				less = a.summary.Metrics.CostNative < b.summary.Metrics.CostNative
			case "duration":
				less = a.summary.Metrics.WallMS < b.summary.Metrics.WallMS
			case "issues":
				less = a.summary.IssueCount < b.summary.IssueCount
			case "subagents":
				less = a.subagentCount < b.subagentCount
			case "score":
				sa, sb := -1.0, -1.0
				if a.summary.Score != nil {
					sa = *a.summary.Score
				}
				if b.summary.Score != nil {
					sb = *b.summary.Score
				}
				less = sa < sb
			case "name":
				less = a.summary.Name < b.summary.Name
			default:
				less = a.summary.ID < b.summary.ID
			}
			if desc {
				return !less && a.summary.ID != b.summary.ID
			}
			return less
		})
	}

	total := len(enriched)
	if offset > total {
		offset = total
	}
	end := min(offset+limit, total)

	type compactTrialRow struct {
		Ref           string            `json:"ref"`
		TrialID       string            `json:"trial_id"`
		DatasetID     string            `json:"dataset_id"`
		TaskID        string            `json:"task_id,omitempty"`
		Name          string            `json:"name"`
		Format        ir.FormatKind     `json:"format"`
		Axes          map[string]string `json:"axes,omitempty"`
		DisplayStatus      ir.DisplayStatus  `json:"display_status"`
		Score              *float64          `json:"score,omitempty"`
		Passed             *bool             `json:"passed,omitempty"`
		PrimaryMetric      string            `json:"primary_metric,omitempty"`
		PrimaryMetricValue *ir.MetricValue   `json:"primary_metric_value,omitempty"`
		Turns         int               `json:"turns"`
		ToolCalls     int               `json:"tool_calls"`
		ConvCount     int               `json:"conv_count"`
		SubagentCount int               `json:"subagent_count,omitempty"`
		HasCuration   bool              `json:"has_curation,omitempty"`
		WallMS        int64             `json:"wall_ms,omitempty"`
		CostNative    float64           `json:"cost_native,omitempty"`
		Currency      string            `json:"currency,omitempty"`
		CacheHitRate  float64           `json:"cache_hit_rate,omitempty"`
	}

	rows := make([]compactTrialRow, 0, end-offset)
	for _, item := range enriched[offset:end] {
		t := item.summary
		rows = append(rows, compactTrialRow{
			Ref:           TrialRefURI(t.ID),
			TrialID:       t.ID,
			DatasetID:     t.DatasetID,
			TaskID:        t.TaskID,
			Name:          t.Name,
			Format:        t.Format,
			Axes:          t.Axes,
			DisplayStatus:      t.DisplayStatus,
			Score:              t.Score,
			Passed:             t.Passed,
			PrimaryMetric:      t.PrimaryMetric,
			PrimaryMetricValue: t.PrimaryMetricValue,
			Turns:         t.Metrics.Turns,
			ToolCalls:     t.Metrics.ToolCalls,
			ConvCount:     item.convCount,
			SubagentCount: item.subagentCount,
			HasCuration:   item.hasCuration,
			WallMS:        t.Metrics.WallMS,
			CostNative:    t.Metrics.CostNative,
			Currency:      t.Metrics.Currency,
			CacheHitRate:  t.Metrics.CacheHitRate,
		})
	}

	truncated := end < total
	omitted := ""
	nextHint := "Call get_trial_digest(trial_id=...) for an L0 overview, or list_conversations(trial_id=...) for multi-agent runs."
	if truncated {
		omitted = fmt.Sprintf("%d additional trials not shown (showing %d..%d of %d)", total-end, offset, end, total)
		nextHint = fmt.Sprintf("Pass offset=%d to fetch next page, or call get_trial_digest(trial_id=...).", end)
	}
	return OKResult("list_trials", map[string]any{
		"total":  total,
		"offset": offset,
		"limit":  limit,
		"trials": rows,
	}, truncated, omitted, nextHint)
}

func (r *Registry) handleSearchTrajectories(rawArgs json.RawMessage) *CallResult {
	var req search.SearchRequest
	if err := unmarshalArgs(rawArgs, &req); err != nil {
		return ErrResult("search_trajectories", err.Error())
	}
	req.Limit = clampInt(req.Limit, 20, 1, 100)
	resp, err := r.mgr.Search(req)
	if err != nil {
		return ErrResult("search_trajectories", err.Error())
	}

	singleTrialScope := len(req.TrialIDs) == 1

	type compactHit struct {
		Ref           string            `json:"ref"`
		TrialID       string            `json:"trial_id"`
		TrialName     string            `json:"trial_name,omitempty"`
		DisplayStatus ir.DisplayStatus  `json:"display_status,omitempty"`
		Axes          map[string]string `json:"axes,omitempty"`
		ConvID        string            `json:"conv_id,omitempty"`
		IsSubagent    bool              `json:"is_subagent,omitempty"`
		MsgRef        string            `json:"msg_ref"`
		Turn          int               `json:"turn,omitempty"`
		Role          string            `json:"role"`
		BlockType     string            `json:"block_type"`
		ToolName      string            `json:"tool_name,omitempty"`
		Domain        string            `json:"domain,omitempty"`
		IsError       bool              `json:"is_error,omitempty"`
		Snippet       string            `json:"snippet"`
	}

	trialHitCounts := map[string]int{}
	hits := make([]compactHit, 0, len(resp.Hits))
	for _, h := range resp.Hits {
		trialHitCounts[h.TrialID]++
		var sb strings.Builder
		for _, seg := range h.Segments {
			if seg.Highlight {
				sb.WriteString("«")
				sb.WriteString(seg.Text)
				sb.WriteString("»")
			} else {
				sb.WriteString(seg.Text)
			}
		}
		ch := compactHit{
			Ref:        ConvMsgRefURI(h.TrialID, h.ConvID, h.MsgRef),
			TrialID:    h.TrialID,
			ConvID:     h.ConvID,
			IsSubagent: h.IsSubagent,
			MsgRef:     h.MsgRef,
			Turn:       h.Turn,
			Role:       h.Role,
			BlockType:  h.BlockType,
			ToolName:   h.ToolName,
			Domain:     h.Domain,
			IsError:    h.IsError,
			Snippet:    ClipHead(strings.TrimSpace(sb.String()), 260),
		}
		if !singleTrialScope {
			ch.TrialName = h.TrialName
			ch.DisplayStatus = h.DisplayStatus
			ch.Axes = h.Axes
		}
		hits = append(hits, ch)
	}

	// Build compact by_trial facet from returned page.
	type trialCount struct {
		TrialID string `json:"trial_id"`
		Hits    int    `json:"hits"`
	}
	byTrial := make([]trialCount, 0, len(trialHitCounts))
	for tid, c := range trialHitCounts {
		byTrial = append(byTrial, trialCount{TrialID: tid, Hits: c})
	}
	sort.Slice(byTrial, func(i, j int) bool {
		if byTrial[i].Hits != byTrial[j].Hits {
			return byTrial[i].Hits > byTrial[j].Hits
		}
		return byTrial[i].TrialID < byTrial[j].TrialID
	})

	truncated := resp.Offset+len(hits) < resp.TotalHits
	omitted := ""
	if truncated {
		omitted = fmt.Sprintf("%d more matching hits across %d trials", resp.TotalHits-(resp.Offset+len(hits)), resp.TotalTrialsMatched)
	}
	return OKResult("search_trajectories", map[string]any{
		"query":                resp.Query,
		"total_hits":           resp.TotalHits,
		"total_trials_matched": resp.TotalTrialsMatched,
		"offset":               resp.Offset,
		"limit":                resp.Limit,
		"facets":               resp.Facets,
		"page_by_trial":        byTrial,
		"hits":                 hits,
	}, truncated, omitted, "Use get_message_window(trial_id=..., msg_ref=..., conv_id=...) or pass the hit's ev: ref directly.")
}

func (r *Registry) handleAnalyzePareto(rawArgs json.RawMessage) *CallResult {
	var args struct {
		DatasetIDs      []string          `json:"dataset_ids,omitempty"`
		JobIDs          []string          `json:"job_ids,omitempty"`
		GroupBy         []string          `json:"group_by,omitempty"`
		XMetric         string            `json:"x_metric,omitempty"`
		YMetric         string            `json:"y_metric,omitempty"`
		Filters         map[string]string `json:"filters,omitempty"`
		Mode            string            `json:"mode,omitempty"`
		IncludeUnscored bool              `json:"include_unscored,omitempty"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("analyze_pareto", err.Error())
	}
	recs := r.mgr.ListAllTrialRecords()
	excludedUnscored := 0
	if !args.IncludeUnscored {
		filtered := make([]*ir.TrialRecord, 0, len(recs))
		for _, rec := range recs {
			if rec == nil || rec.IR == nil {
				continue
			}
			s := rec.IR.Summary
			if s.Passed == nil && s.Score == nil && s.DisplayStatus != ir.StatusEvaluated {
				excludedUnscored++
				continue
			}
			filtered = append(filtered, rec)
		}
		if len(filtered) > 0 {
			recs = filtered
		} else {
			excludedUnscored = 0 // keep all if no scored trials exist at all
		}
	}
	resp := analytics.ComputePareto(recs, analytics.ParetoRequest{
		DatasetIDs: args.DatasetIDs,
		JobIDs:     args.JobIDs,
		GroupBy:    args.GroupBy,
		XMetric:    args.XMetric,
		YMetric:    args.YMetric,
		Filters:    args.Filters,
		Mode:       args.Mode,
	})
	omitted := ""
	if excludedUnscored > 0 {
		omitted = fmt.Sprintf("%d unscored local sessions excluded (pass include_unscored=true to include)", excludedUnscored)
	}
	return OKResult("analyze_pareto", resp, excludedUnscored > 0, omitted, "Use compare_ab(group_a=..., group_b=...) to run paired significance tests between two groups.")
}

func (r *Registry) handleCompareAB(rawArgs json.RawMessage) *CallResult {
	var args struct {
		DatasetIDs []string              `json:"dataset_ids,omitempty"`
		GroupA     analytics.GroupFilter `json:"group_a"`
		GroupB     analytics.GroupFilter `json:"group_b"`
		MaxPairs   int                   `json:"max_pairs,omitempty"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("compare_ab", err.Error())
	}
	resp := analytics.ComputeABCompare(r.mgr.ListAllTrialRecords(), analytics.ABCompareRequest{
		DatasetIDs: args.DatasetIDs,
		GroupA:     args.GroupA,
		GroupB:     args.GroupB,
	})
	maxPairs := clampInt(args.MaxPairs, 40, 1, 200)

	var flipped, stable []analytics.ABTaskPair
	for _, p := range resp.Pairs {
		if p.Quadrant == "a_only" || p.Quadrant == "b_only" {
			flipped = append(flipped, p)
		} else {
			stable = append(stable, p)
		}
	}
	ordered := append(flipped, stable...)
	truncated := len(ordered) > maxPairs
	if truncated {
		ordered = ordered[:maxPairs]
	}

	type compactPair struct {
		TaskID         string                    `json:"task_id"`
		Quadrant       string                    `json:"quadrant"`
		TrialAID       string                    `json:"trial_a_id"`
		TrialBID       string                    `json:"trial_b_id"`
		StatusA        ir.DisplayStatus          `json:"status_a"`
		StatusB        ir.DisplayStatus          `json:"status_b"`
		TurnsA         int                       `json:"turns_a"`
		TurnsB         int                       `json:"turns_b"`
		DeltaScore     float64                   `json:"delta_score"`
		DeltaCost      float64                   `json:"delta_cost"`
		DeltaWallMS    int64                     `json:"delta_wall_ms"`
		Divergence     *analytics.DivergenceInfo `json:"divergence,omitempty"`
		DivergenceRefA string                    `json:"divergence_ref_a,omitempty"`
		DivergenceRefB string                    `json:"divergence_ref_b,omitempty"`
	}
	pairs := make([]compactPair, 0, len(ordered))
	for _, p := range ordered {
		cp := compactPair{
			TaskID:      p.TaskID,
			Quadrant:    p.Quadrant,
			TrialAID:    p.TrialA.ID,
			TrialBID:    p.TrialB.ID,
			StatusA:     p.TrialA.DisplayStatus,
			StatusB:     p.TrialB.DisplayStatus,
			TurnsA:      p.TrialA.Metrics.Turns,
			TurnsB:      p.TrialB.Metrics.Turns,
			DeltaScore:  p.DeltaScore,
			DeltaCost:   p.DeltaCost,
			DeltaWallMS: p.DeltaWallMS,
			Divergence:  p.Divergence,
		}
		if p.Divergence != nil {
			if p.Divergence.MsgRefA != "" {
				cp.DivergenceRefA = MsgRefURI(p.TrialA.ID, p.Divergence.MsgRefA)
			}
			if p.Divergence.MsgRefB != "" {
				cp.DivergenceRefB = MsgRefURI(p.TrialB.ID, p.Divergence.MsgRefB)
			}
		}
		pairs = append(pairs, cp)
	}

	omitted := ""
	if truncated {
		omitted = fmt.Sprintf("%d additional non-flipped pairs omitted (total %d pairs)", len(resp.Pairs)-maxPairs, len(resp.Pairs))
	}
	return OKResult("compare_ab", map[string]any{
		"label_a":       resp.LabelA,
		"label_b":       resp.LabelB,
		"currency":      resp.Currency,
		"matched_pairs": resp.MatchedPairs,
		"unmatched_a":   resp.UnmatchedA,
		"unmatched_b":   resp.UnmatchedB,
		"pass_at_k_a":   resp.PassAtKA,
		"pass_pow_k_a":  resp.PassPowKA,
		"pass_at_k_b":   resp.PassAtKB,
		"pass_pow_k_b":  resp.PassPowKB,
		"flip_counts":   resp.FlipCounts,
		"metrics":       resp.Metrics,
		"pairs":         pairs,
	}, truncated, omitted, "Call compare_trial_pair(trial_a_id=..., trial_b_id=...) on any flipped pair for divergence turns and file-diff comparison.")
}

func (r *Registry) handleAnalyzeFunnel(rawArgs json.RawMessage) *CallResult {
	var args struct {
		DatasetIDs    []string          `json:"dataset_ids,omitempty"`
		TrialIDs      []string          `json:"trial_ids,omitempty"`
		Filters       map[string]string `json:"filters,omitempty"`
		GroupBy       string            `json:"group_by,omitempty"`
		Sections      []string          `json:"sections,omitempty"`
		TopK          int               `json:"top_k,omitempty"`
		SamplesPerRow *int              `json:"samples_per_row,omitempty"`
		IncludeGlue   bool              `json:"include_glue,omitempty"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("analyze_funnel", err.Error())
	}
	topK := clampInt(args.TopK, 15, 1, 100)
	samplesPerRow := 1
	if args.SamplesPerRow != nil {
		samplesPerRow = max(0, min(*args.SamplesPerRow, 5))
	}
	wantSec := map[string]bool{}
	if len(args.Sections) == 0 {
		wantSec["tools"] = true
		wantSec["shell_ast"] = true
		wantSec["tooldock"] = true
		wantSec["net"] = true
		wantSec["groups"] = true
	} else {
		for _, s := range args.Sections {
			wantSec[strings.ToLower(strings.TrimSpace(s))] = true
		}
	}

	resp := analytics.ComputeFunnel(r.mgr.ListAllTrialRecords(), analytics.FunnelRequest{
		DatasetIDs: args.DatasetIDs,
		TrialIDs:   args.TrialIDs,
		Filters:    args.Filters,
		GroupBy:    args.GroupBy,
	})

	singleTrialID := ""
	if len(args.TrialIDs) == 1 {
		singleTrialID = args.TrialIDs[0]
	}

	truncated := false
	var omittedParts []string
	out := map[string]any{
		"total_trials": resp.TotalTrials,
	}

	if wantSec["tools"] {
		toolsOut := make([]map[string]any, 0, min(len(resp.ToolFunnel.Tools), topK))
		for i, row := range resp.ToolFunnel.Tools {
			if i >= topK {
				truncated = true
				omittedParts = append(omittedParts, fmt.Sprintf("%d outer tools", len(resp.ToolFunnel.Tools)-topK))
				break
			}
			item := map[string]any{
				"name":           row.Name,
				"calls":          row.Calls,
				"errors":         row.Errors,
				"error_rate_pct": row.ErrorRatePct,
				"avg_ms":         row.AvgMS,
				"p95_ms":         row.P95MS,
			}
			if row.Timeouts > 0 {
				item["timeouts"] = row.Timeouts
			}
			if row.IsEstimated {
				item["is_estimated"] = true
			}
			if singleTrialID != "" {
				item["ref"] = ToolRefURI(singleTrialID, row.Name)
			} else if len(row.SampleTrials) > 0 && samplesPerRow > 0 {
				item["sample_trials"] = capTrialRefs(row.SampleTrials, min(samplesPerRow, 2))
			}
			if samplesPerRow > 0 {
				if refs := capCallRefs(singleTrialID, row.CallRefs, samplesPerRow); len(refs) > 0 {
					item["samples"] = refs
				}
			}
			toolsOut = append(toolsOut, item)
		}
		out["tools"] = map[string]any{
			"used_tools_count": resp.ToolFunnel.UsedToolsCount,
			"declared_count":   resp.ToolFunnel.DeclaredToolsCount,
			"total_calls":      resp.ToolFunnel.TotalCalls,
			"error_calls":      resp.ToolFunnel.ErrorCalls,
			"error_rate_pct":   resp.ToolFunnel.ErrorRatePct,
			"rows":             toolsOut,
		}
	}

	if wantSec["shell_ast"] && resp.ShellFunnel != nil && resp.ShellFunnel.TotalShellCalls > 0 {
		shellOut := make([]map[string]any, 0, topK)
		kept := 0
		totalMatched := 0
		for _, sc := range resp.ShellFunnel.Commands {
			if !args.IncludeGlue && sc.IsGlue {
				continue
			}
			totalMatched++
			if kept >= topK {
				continue
			}
			kept++
			item := map[string]any{
				"command":        sc.Command,
				"occurrences":    sc.Occurrences,
				"shell_calls":    sc.ShellCalls,
				"shell_errors":   sc.ShellErrors,
				"error_rate_pct": sc.ErrorRatePct,
			}
			if samplesPerRow > 0 {
				if refs := capCallRefs(singleTrialID, sc.CallRefs, samplesPerRow); len(refs) > 0 {
					item["samples"] = refs
				}
			}
			shellOut = append(shellOut, item)
		}
		if totalMatched > topK {
			truncated = true
			omittedParts = append(omittedParts, fmt.Sprintf("%d shell commands", totalMatched-topK))
		}
		out["shell_ast"] = map[string]any{
			"total_shell_calls":      resp.ShellFunnel.TotalShellCalls,
			"total_subcommands":      resp.ShellFunnel.TotalSubcommands,
			"unique_domain_commands": resp.ShellFunnel.UniqueDomainCommands,
			"glue_omitted":           !args.IncludeGlue,
			"commands":               shellOut,
		}
	}

	if wantSec["tooldock"] && resp.ToolDockFunnel != nil && resp.ToolDockFunnel.HasRuntimeTrace {
		tdRows := make([]map[string]any, 0, min(len(resp.ToolDockFunnel.Commands), topK))
		for i, c := range resp.ToolDockFunnel.Commands {
			if i >= topK {
				truncated = true
				omittedParts = append(omittedParts, fmt.Sprintf("%d tooldock cmds", len(resp.ToolDockFunnel.Commands)-topK))
				break
			}
			item := map[string]any{
				"name":           c.Name,
				"pod":            c.Pod,
				"executions":     c.Executions,
				"errors":         c.Errors,
				"error_rate_pct": c.ErrorRatePct,
				"avg_ms":         c.AvgMS,
				"p95_ms":         c.P95MS,
			}
			if samplesPerRow > 0 {
				if refs := capCallRefs(singleTrialID, c.CallRefs, samplesPerRow); len(refs) > 0 {
					item["samples"] = refs
				}
			}
			tdRows = append(tdRows, item)
		}
		out["tooldock_runtime"] = map[string]any{
			"total_executions": resp.ToolDockFunnel.TotalExecutions,
			"error_executions": resp.ToolDockFunnel.ErrorExecutions,
			"pods":             resp.ToolDockFunnel.Pods,
			"commands":         tdRows,
		}
	}

	if wantSec["net"] && resp.NetFunnel.TotalRequests > 0 {
		domainsOut := make([]map[string]any, 0, min(len(resp.NetFunnel.Domains), topK))
		for i, d := range resp.NetFunnel.Domains {
			if i >= topK {
				truncated = true
				omittedParts = append(omittedParts, fmt.Sprintf("%d net domains", len(resp.NetFunnel.Domains)-topK))
				break
			}
			item := map[string]any{
				"domain":         d.Domain,
				"requests":       d.Requests,
				"blocked":        d.Blocked,
				"block_rate_pct": d.BlockRatePct,
			}
			if samplesPerRow > 0 {
				if refs := capCallRefs(singleTrialID, d.CallRefs, samplesPerRow); len(refs) > 0 {
					item["samples"] = refs
				}
			}
			domainsOut = append(domainsOut, item)
		}
		out["net"] = map[string]any{
			"total_requests": resp.NetFunnel.TotalRequests,
			"allowed":        resp.NetFunnel.Allowed,
			"blocked":        resp.NetFunnel.Blocked,
			"block_rate_pct": resp.NetFunnel.BlockRatePct,
			"actions":        resp.NetFunnel.Actions,
			"domains":        domainsOut,
		}
	}

	if wantSec["groups"] && len(resp.ByGroup) > 0 {
		out["groups"] = resp.ByGroup
	}

	return OKResult("analyze_funnel", out, truncated, strings.Join(omittedParts, "; "), "Pass sections=['tools'] or samples_per_row=0 to reduce size further, or inspect any sample ref via get_message_window().")
}

func (r *Registry) handleExportTables(rawArgs json.RawMessage) *CallResult {
	var args struct {
		OutputDir  string   `json:"output_dir"`
		Format     string   `json:"format"`
		DatasetIDs []string `json:"dataset_ids"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("export_tables", err.Error())
	}
	outDir := expandHome(strings.TrimSpace(args.OutputDir))
	if outDir == "" {
		return ErrResult("export_tables", "output_dir is required")
	}
	tables, ok := r.mgr.ExportTables(args.DatasetIDs)
	if !ok {
		return ErrResult("export_tables", "requested dataset_ids not found")
	}
	manifest, err := tables.WriteDirectory(outDir, args.Format)
	if err != nil {
		return ErrResult("export_tables", err.Error())
	}
	absOut, _ := filepath.Abs(outDir)
	return OKResult("export_tables", map[string]any{
		"output_dir": absOut,
		"manifest":   manifest,
	}, false, "", "")
}

func capTrialRefs(in []analytics.FunnelTrialRef, maxN int) []analytics.FunnelTrialRef {
	if len(in) <= maxN {
		return in
	}
	return in[:maxN]
}

// capCallRefs returns compact, conv-qualified sample call refs (errors prioritized only if present).
func capCallRefs(trialID string, in []analytics.FunnelCallRef, maxN int) []map[string]any {
	if len(in) == 0 || maxN <= 0 {
		return nil
	}
	selected := in
	if len(selected) > maxN {
		selected = selected[:maxN]
	}
	out := make([]map[string]any, 0, len(selected))
	for _, c := range selected {
		item := map[string]any{
			"turn":    c.Turn,
			"preview": ClipHead(c.Preview, 72),
		}
		if trialID != "" && c.MsgRef != "" {
			item["ref"] = ConvMsgRefURI(trialID, c.ConvID, c.MsgRef)
		} else {
			item["msg_ref"] = c.MsgRef
			if c.ConvID != "" {
				item["conv_id"] = c.ConvID
			}
		}
		if c.IsError {
			item["is_error"] = true
		}
		out = append(out, item)
	}
	return out
}

func unmarshalArgs(raw json.RawMessage, dst any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func clampInt(val, def, minVal, maxVal int) int {
	if val <= 0 {
		val = def
	}
	if val < minVal {
		return minVal
	}
	if val > maxVal {
		return maxVal
	}
	return val
}

func expandHome(p string) string {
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

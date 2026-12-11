package tools

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/prismtraj/prismtraj/internal/curation"
)

func (r *Registry) registerCurateTools() {
	r.register(ToolSpec{
		Name:        "get_curation",
		Description: "Read the current non-destructive AI curation overlay (renamed conversations, virtual lanes, topology, chapters, milestones, summary) for a trial.",
		Scope:       ScopeRead,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trial_id": map[string]any{"type": "string"},
			},
			"required": []string{"trial_id"},
		},
		Handler: r.handleGetCuration,
	})

	r.register(ToolSpec{
		Name:        "annotate_conversations",
		Description: "Non-destructively rename conversations, assign role tags (Coordinator/Executor/Reviewer/Verifier/Knowledge), group by task_id, mark stateless periodic loopers, or override the logical main conversation for human-friendly UI display.",
		Scope:       ScopeCurate,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trial_id":             map[string]any{"type": "string"},
				"curated_by":           map[string]any{"type": "string", "description": "Optional agent/model name authoring this curation"},
				"logical_main_conv_id": map[string]any{"type": "string", "description": "Optional conv_id to promote as the default primary view in Curated mode"},
				"updates": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"conv_id":         map[string]any{"type": "string"},
							"display_title":   map[string]any{"type": "string"},
							"role_tag":        map[string]any{"type": "string"},
							"task_id":         map[string]any{"type": "string"},
							"task_title":      map[string]any{"type": "string"},
							"summary":         map[string]any{"type": "string"},
							"stateless_runs":  map[string]any{"type": "boolean"},
							"hide_by_default": map[string]any{"type": "boolean"},
							"order":           map[string]any{"type": "integer"},
						},
						"required": []string{"conv_id"},
					},
				},
			},
			"required": []string{"trial_id", "updates"},
		},
		Handler: r.handleAnnotateConversations,
	})

	r.register(ToolSpec{
		Name:        "regroup_segments",
		Description: "Non-destructively stitch fragmented conversations into a merged lane OR split an interleaved multi-task conversation into separate virtual lanes by segments, turn ranges, or msg_refs. Raw IR is untouched.",
		Scope:       ScopeCurate,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trial_id": map[string]any{"type": "string"},
				"replace":  map[string]any{"type": "boolean", "description": "If true, replace existing virtual_lanes; otherwise upsert by lane_id"},
				"lanes": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"lane_id":  map[string]any{"type": "string"},
							"title":    map[string]any{"type": "string"},
							"role_tag": map[string]any{"type": "string"},
							"task_id":  map[string]any{"type": "string"},
							"mode":     map[string]any{"type": "string", "description": "split | merge | stateless_runs"},
							"summary":  map[string]any{"type": "string"},
							"selectors": map[string]any{
								"type": "array",
								"items": map[string]any{
									"type": "object",
									"properties": map[string]any{
										"conv_id":    map[string]any{"type": "string"},
										"segments":   map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
										"turn_range": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
										"msg_refs":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
									},
									"required": []string{"conv_id"},
								},
							},
						},
						"required": []string{"lane_id", "title", "selectors"},
					},
				},
			},
			"required": []string{"trial_id", "lanes"},
		},
		Handler: r.handleRegroupSegments,
	})

	r.register(ToolSpec{
		Name:        "relink_topology",
		Description: "Define the curated orchestration graph (logical task/agent nodes and causal edges like split, restart, triggers_verify, handoff) replacing broken heuristic spawn/collect links. All from_ref ev: anchors are verified on write.",
		Scope:       ScopeCurate,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trial_id":                map[string]any{"type": "string"},
				"replace_heuristic_links": map[string]any{"type": "boolean"},
				"nodes": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"node_id":        map[string]any{"type": "string"},
							"kind":           map[string]any{"type": "string"},
							"title":          map[string]any{"type": "string"},
							"parent_node_id": map[string]any{"type": "string"},
							"role_tag":       map[string]any{"type": "string"},
							"status":         map[string]any{"type": "string"},
							"conv_ids":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
							"lane_ids":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						},
						"required": []string{"node_id", "title"},
					},
				},
				"edges": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"from_id":   map[string]any{"type": "string"},
							"from_ref":  map[string]any{"type": "string", "description": "Optional verified ev: citation ref triggering this edge"},
							"to_id":     map[string]any{"type": "string"},
							"edge_type": map[string]any{"type": "string", "description": "split | restart | triggers_verify | handoff | spawn | notice"},
							"label":     map[string]any{"type": "string"},
						},
						"required": []string{"to_id", "edge_type"},
					},
				},
			},
			"required": []string{"trial_id"},
		},
		Handler: r.handleRelinkTopology,
	})

	r.register(ToolSpec{
		Name:        "define_chapters_and_milestones",
		Description: "Organize a complex or long trajectory into chronological Chapters and pinned clickable Milestones. Every ev: ref is verified deterministically against live IR before saving.",
		Scope:       ScopeCurate,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trial_id": map[string]any{"type": "string"},
				"chapters": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"chapter_id":    map[string]any{"type": "string"},
							"title":         map[string]any{"type": "string"},
							"turn_range":    map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
							"primary_lanes": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
							"summary":       map[string]any{"type": "string"},
							"outcome_badge": map[string]any{"type": "string"},
							"key_refs":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						},
						"required": []string{"chapter_id", "title", "summary"},
					},
				},
				"milestones": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"turn":  map[string]any{"type": "integer"},
							"ref":   map[string]any{"type": "string", "description": "Verified ev:<trial>@[<conv_id>:]<msg_ref> anchor"},
							"kind":  map[string]any{"type": "string", "description": "split | pivot | restart | breakthrough | submit | complete | blocker | info"},
							"title": map[string]any{"type": "string"},
							"note":  map[string]any{"type": "string"},
						},
						"required": []string{"ref", "kind", "title"},
					},
				},
			},
			"required": []string{"trial_id"},
		},
		Handler: r.handleDefineChaptersAndMilestones,
	})

	r.register(ToolSpec{
		Name:        "curate_summary",
		Description: "Set a human-readable task summary, final outcome card, key artifacts, verified evidence refs, and optional diagnostic dispositions (e.g. suppressing benign stateless-reset noise).",
		Scope:       ScopeCurate,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trial_id":              map[string]any{"type": "string"},
				"curated_by":            map[string]any{"type": "string"},
				"task_summary":          map[string]any{"type": "string"},
				"final_outcome_summary": map[string]any{"type": "string"},
				"key_artifacts":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"key_evidence_refs":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"diagnostic_dispositions": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"issue_id":    map[string]any{"type": "string"},
							"disposition": map[string]any{"type": "string", "description": "benign_stateless_reset | noise | root_cause | note"},
							"reason":      map[string]any{"type": "string"},
						},
						"required": []string{"issue_id", "disposition"},
					},
				},
			},
			"required": []string{"trial_id"},
		},
		Handler: r.handleCurateSummary,
	})

	r.register(ToolSpec{
		Name:        "reset_curation",
		Description: "Remove all AI curation overlays for a trial, restoring the raw heuristic view.",
		Scope:       ScopeCurate,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"trial_id": map[string]any{"type": "string"},
			},
			"required": []string{"trial_id"},
		},
		Handler: r.handleResetCuration,
	})
}

func (r *Registry) handleGetCuration(rawArgs json.RawMessage) *CallResult {
	var args struct {
		TrialID string `json:"trial_id"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("get_curation", err.Error())
	}
	tid := strings.TrimSpace(args.TrialID)
	if _, ok := r.mgr.GetTrial(tid); !ok {
		return ErrResult("get_curation", fmt.Sprintf("trial %q not found", tid))
	}
	cur, exists := r.mgr.Curations().Get(tid)
	if !exists {
		return OKResult("get_curation", map[string]any{
			"trial_id":     tid,
			"has_curation": false,
		}, false, "", "Use annotate_conversations / regroup_segments / define_chapters_and_milestones to create a curated view.")
	}
	return OKResult("get_curation", map[string]any{
		"trial_id":     tid,
		"has_curation": true,
		"curation":     cur,
	}, false, "", "")
}

func (r *Registry) handleAnnotateConversations(rawArgs json.RawMessage) *CallResult {
	var args struct {
		TrialID           string                    `json:"trial_id"`
		CuratedBy         string                    `json:"curated_by"`
		LogicalMainConvID string                    `json:"logical_main_conv_id"`
		Updates           []curation.ConvAnnotation `json:"updates"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("annotate_conversations", err.Error())
	}
	tid := strings.TrimSpace(args.TrialID)
	rec, ok := r.mgr.GetTrial(tid)
	if !ok || rec == nil || rec.IR == nil {
		return ErrResult("annotate_conversations", fmt.Sprintf("trial %q not found", tid))
	}
	validConvs := map[string]bool{}
	for _, c := range rec.IR.Conversations {
		validConvs[c.ID] = true
	}
	if args.LogicalMainConvID != "" && !validConvs[args.LogicalMainConvID] {
		return ErrResult("annotate_conversations", fmt.Sprintf("logical_main_conv_id %q does not exist in trial %q", args.LogicalMainConvID, tid))
	}
	for _, u := range args.Updates {
		if !validConvs[u.ConvID] {
			return ErrResult("annotate_conversations", fmt.Sprintf("conv_id %q does not exist in trial %q", u.ConvID, tid))
		}
	}

	updated, err := r.mgr.Curations().Update(tid, func(c *curation.TrialCuration) error {
		if args.CuratedBy != "" {
			c.CuratedBy = args.CuratedBy
		}
		if args.LogicalMainConvID != "" {
			c.LogicalMainConvID = args.LogicalMainConvID
		}
		if c.Conversations == nil {
			c.Conversations = map[string]curation.ConvAnnotation{}
		}
		for _, u := range args.Updates {
			c.Conversations[u.ConvID] = u
		}
		return nil
	})
	if err != nil {
		return ErrResult("annotate_conversations", err.Error())
	}
	return OKResult("annotate_conversations", map[string]any{
		"trial_id":             tid,
		"annotated_count":      len(updated.Conversations),
		"logical_main_conv_id": updated.LogicalMainConvID,
		"updated_at":           updated.UpdatedAt,
	}, false, "", "Next: call regroup_segments() if any conversation interleaves multiple tasks, or define_chapters_and_milestones() to add phases & landmarks.")
}

func (r *Registry) handleRegroupSegments(rawArgs json.RawMessage) *CallResult {
	var args struct {
		TrialID string                 `json:"trial_id"`
		Replace bool                   `json:"replace"`
		Lanes   []curation.VirtualLane `json:"lanes"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("regroup_segments", err.Error())
	}
	tid := strings.TrimSpace(args.TrialID)
	rec, ok := r.mgr.GetTrial(tid)
	if !ok || rec == nil || rec.IR == nil {
		return ErrResult("regroup_segments", fmt.Sprintf("trial %q not found", tid))
	}
	validConvs := map[string]bool{}
	for _, c := range rec.IR.Conversations {
		validConvs[c.ID] = true
	}
	for _, ln := range args.Lanes {
		if strings.TrimSpace(ln.LaneID) == "" || strings.TrimSpace(ln.Title) == "" {
			return ErrResult("regroup_segments", "each lane requires non-empty lane_id and title")
		}
		for _, sel := range ln.Selectors {
			if !validConvs[sel.ConvID] {
				return ErrResult("regroup_segments", fmt.Sprintf("lane %q references unknown conv_id %q", ln.LaneID, sel.ConvID))
			}
		}
	}

	updated, err := r.mgr.Curations().Update(tid, func(c *curation.TrialCuration) error {
		if args.Replace {
			c.VirtualLanes = args.Lanes
			return nil
		}
		byID := map[string]int{}
		for i, existing := range c.VirtualLanes {
			byID[existing.LaneID] = i
		}
		for _, ln := range args.Lanes {
			if idx, exists := byID[ln.LaneID]; exists {
				c.VirtualLanes[idx] = ln
			} else {
				byID[ln.LaneID] = len(c.VirtualLanes)
				c.VirtualLanes = append(c.VirtualLanes, ln)
			}
		}
		return nil
	})
	if err != nil {
		return ErrResult("regroup_segments", err.Error())
	}
	return OKResult("regroup_segments", map[string]any{
		"trial_id":      tid,
		"virtual_lanes": len(updated.VirtualLanes),
		"updated_at":    updated.UpdatedAt,
	}, false, "", "Virtual lanes saved non-destructively. Users can now select these lanes in the Web UI Curated view.")
}

func (r *Registry) handleRelinkTopology(rawArgs json.RawMessage) *CallResult {
	var args struct {
		TrialID               string                  `json:"trial_id"`
		ReplaceHeuristicLinks bool                    `json:"replace_heuristic_links"`
		Nodes                 []curation.TopologyNode `json:"nodes"`
		Edges                 []curation.TopologyEdge `json:"edges"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("relink_topology", err.Error())
	}
	tid := strings.TrimSpace(args.TrialID)
	if _, ok := r.mgr.GetTrial(tid); !ok {
		return ErrResult("relink_topology", fmt.Sprintf("trial %q not found", tid))
	}
	// Deterministically verify any from_ref ev: anchors before persisting.
	for i, e := range args.Edges {
		if strings.TrimSpace(e.FromRef) != "" {
			v := VerifyCitation(r.mgr, CitationCheckInput{Ref: e.FromRef})
			if !v.Valid {
				return ErrResult("relink_topology", fmt.Sprintf("edge[%d].from_ref %q failed verification: %s", i, e.FromRef, v.Reason))
			}
		}
	}

	updated, err := r.mgr.Curations().Update(tid, func(c *curation.TrialCuration) error {
		c.Topology = &curation.TopologyOverlay{
			ReplaceHeuristicLinks: args.ReplaceHeuristicLinks,
			Nodes:                 args.Nodes,
			Edges:                 args.Edges,
		}
		return nil
	})
	if err != nil {
		return ErrResult("relink_topology", err.Error())
	}
	return OKResult("relink_topology", map[string]any{
		"trial_id":   tid,
		"nodes":      len(updated.Topology.Nodes),
		"edges":      len(updated.Topology.Edges),
		"updated_at": updated.UpdatedAt,
	}, false, "", "")
}

func (r *Registry) handleDefineChaptersAndMilestones(rawArgs json.RawMessage) *CallResult {
	var args struct {
		TrialID    string               `json:"trial_id"`
		Chapters   []curation.Chapter   `json:"chapters"`
		Milestones []curation.Milestone `json:"milestones"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("define_chapters_and_milestones", err.Error())
	}
	tid := strings.TrimSpace(args.TrialID)
	if _, ok := r.mgr.GetTrial(tid); !ok {
		return ErrResult("define_chapters_and_milestones", fmt.Sprintf("trial %q not found", tid))
	}

	// Verify every chapter key_ref and milestone ref deterministically; enrich milestones with resolved conv_id & msg_ref for 1-click UI jump!
	for ci, ch := range args.Chapters {
		for ri, ref := range ch.KeyRefs {
			v := VerifyCitation(r.mgr, CitationCheckInput{Ref: ref})
			if !v.Valid {
				return ErrResult("define_chapters_and_milestones", fmt.Sprintf("chapter[%d].key_refs[%d] %q failed verification: %s", ci, ri, ref, v.Reason))
			}
		}
	}
	resolvedMilestones := make([]curation.Milestone, 0, len(args.Milestones))
	for mi, ms := range args.Milestones {
		v := VerifyCitation(r.mgr, CitationCheckInput{Ref: ms.Ref})
		if !v.Valid {
			return ErrResult("define_chapters_and_milestones", fmt.Sprintf("milestone[%d].ref %q failed verification: %s", mi, ms.Ref, v.Reason))
		}
		if parsed, err := ParseRef(ms.Ref); err == nil {
			if ms.ConvID == "" {
				ms.ConvID = v.ConvID
				if ms.ConvID == "" {
					ms.ConvID = parsed.ConvID
				}
			}
			if ms.MsgRef == "" {
				ms.MsgRef = parsed.MsgRef
			}
		}
		resolvedMilestones = append(resolvedMilestones, ms)
	}

	updated, err := r.mgr.Curations().Update(tid, func(c *curation.TrialCuration) error {
		if len(args.Chapters) > 0 {
			c.Chapters = args.Chapters
		}
		if len(resolvedMilestones) > 0 {
			c.Milestones = resolvedMilestones
		}
		return nil
	})
	if err != nil {
		return ErrResult("define_chapters_and_milestones", err.Error())
	}
	return OKResult("define_chapters_and_milestones", map[string]any{
		"trial_id":   tid,
		"chapters":   len(updated.Chapters),
		"milestones": len(updated.Milestones),
		"updated_at": updated.UpdatedAt,
	}, false, "", "All chapter and milestone ev: anchors passed deterministic verification and are live in Curated view.")
}

func (r *Registry) handleCurateSummary(rawArgs json.RawMessage) *CallResult {
	var args struct {
		TrialID                string                           `json:"trial_id"`
		CuratedBy              string                           `json:"curated_by"`
		TaskSummary            string                           `json:"task_summary"`
		FinalOutcomeSummary    string                           `json:"final_outcome_summary"`
		KeyArtifacts           []string                         `json:"key_artifacts"`
		KeyEvidenceRefs        []string                         `json:"key_evidence_refs"`
		DiagnosticDispositions []curation.DiagnosticDisposition `json:"diagnostic_dispositions"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("curate_summary", err.Error())
	}
	tid := strings.TrimSpace(args.TrialID)
	if _, ok := r.mgr.GetTrial(tid); !ok {
		return ErrResult("curate_summary", fmt.Sprintf("trial %q not found", tid))
	}
	for i, ref := range args.KeyEvidenceRefs {
		v := VerifyCitation(r.mgr, CitationCheckInput{Ref: ref})
		if !v.Valid {
			return ErrResult("curate_summary", fmt.Sprintf("key_evidence_refs[%d] %q failed verification: %s", i, ref, v.Reason))
		}
	}

	updated, err := r.mgr.Curations().Update(tid, func(c *curation.TrialCuration) error {
		if args.CuratedBy != "" {
			c.CuratedBy = args.CuratedBy
		}
		if args.TaskSummary != "" {
			c.TaskSummary = args.TaskSummary
		}
		if args.FinalOutcomeSummary != "" {
			c.FinalOutcomeSummary = args.FinalOutcomeSummary
		}
		if len(args.KeyArtifacts) > 0 {
			c.KeyArtifacts = args.KeyArtifacts
		}
		if len(args.KeyEvidenceRefs) > 0 {
			c.KeyEvidenceRefs = args.KeyEvidenceRefs
		}
		if len(args.DiagnosticDispositions) > 0 {
			if c.DiagnosticDispositions == nil {
				c.DiagnosticDispositions = map[string]curation.DiagnosticDisposition{}
			}
			for _, dd := range args.DiagnosticDispositions {
				c.DiagnosticDispositions[dd.IssueID] = dd
			}
		}
		return nil
	})
	if err != nil {
		return ErrResult("curate_summary", err.Error())
	}
	return OKResult("curate_summary", map[string]any{
		"trial_id":   tid,
		"updated_at": updated.UpdatedAt,
	}, false, "", "")
}

func (r *Registry) handleResetCuration(rawArgs json.RawMessage) *CallResult {
	var args struct {
		TrialID string `json:"trial_id"`
	}
	if err := unmarshalArgs(rawArgs, &args); err != nil {
		return ErrResult("reset_curation", err.Error())
	}
	tid := strings.TrimSpace(args.TrialID)
	if err := r.mgr.Curations().Delete(tid); err != nil {
		return ErrResult("reset_curation", err.Error())
	}
	return OKResult("reset_curation", map[string]any{
		"trial_id": tid,
		"reset":    true,
	}, false, "", "")
}

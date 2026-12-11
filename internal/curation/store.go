package curation

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ConvAnnotation renames and classifies a raw conversation without mutating underlying IR.
type ConvAnnotation struct {
	ConvID        string `json:"conv_id"`
	DisplayTitle  string `json:"display_title,omitempty"`
	RoleTag       string `json:"role_tag,omitempty"` // e.g. Coordinator | Executor | Reviewer | Verifier | Knowledge | Research
	TaskID        string `json:"task_id,omitempty"`
	TaskTitle     string `json:"task_title,omitempty"`
	Summary       string `json:"summary,omitempty"`
	StatelessRuns bool   `json:"stateless_runs,omitempty"` // true when multi-segment periodic stateless looper (not compaction)
	HideByDefault bool   `json:"hide_by_default,omitempty"`
	Order         int    `json:"order,omitempty"`
}

// SegmentSelector selects a non-destructive slice of messages from a raw conversation.
type SegmentSelector struct {
	ConvID    string   `json:"conv_id"`
	Segments  []int    `json:"segments,omitempty"`
	TurnRange []int    `json:"turn_range,omitempty"` // [startTurn, endTurn] inclusive
	MsgRefs   []string `json:"msg_refs,omitempty"`
}

// VirtualLane stitches or splits raw conversations/segments into a logical execution lane for UI display.
type VirtualLane struct {
	LaneID    string            `json:"lane_id"`
	Title     string            `json:"title"`
	RoleTag   string            `json:"role_tag,omitempty"`
	TaskID    string            `json:"task_id,omitempty"`
	Mode      string            `json:"mode"` // split | merge | stateless_runs
	Summary   string            `json:"summary,omitempty"`
	Selectors []SegmentSelector `json:"selectors"`
}

// TopologyNode represents a logical task/agent node in the curated orchestration graph.
type TopologyNode struct {
	NodeID       string   `json:"node_id"`
	Kind         string   `json:"kind,omitempty"` // session | task | worker | verifier
	Title        string   `json:"title"`
	ParentNodeID string   `json:"parent_node_id,omitempty"`
	RoleTag      string   `json:"role_tag,omitempty"`
	Status       string   `json:"status,omitempty"`
	ConvIDs      []string `json:"conv_ids,omitempty"`
	LaneIDs      []string `json:"lane_ids,omitempty"`
}

// TopologyEdge represents a curated causal link between conversations, lanes, or nodes.
type TopologyEdge struct {
	FromID   string `json:"from_id,omitempty"`  // conv_id, lane_id, or node_id
	FromRef  string `json:"from_ref,omitempty"` // verified ev: ref
	ToID     string `json:"to_id"`              // conv_id, lane_id, or node_id
	EdgeType string `json:"edge_type"`          // split | restart | triggers_verify | handoff | spawn | notice
	Label    string `json:"label,omitempty"`
}

// TopologyOverlay holds the AI-curated orchestration graph.
type TopologyOverlay struct {
	ReplaceHeuristicLinks bool           `json:"replace_heuristic_links,omitempty"`
	Nodes                 []TopologyNode `json:"nodes,omitempty"`
	Edges                 []TopologyEdge `json:"edges,omitempty"`
}

// Chapter organizes a long/multi-agent trajectory into human-readable chronological phases.
type Chapter struct {
	ChapterID    string   `json:"chapter_id"`
	Title        string   `json:"title"`
	TurnRange    []int    `json:"turn_range,omitempty"` // [start, end]
	PrimaryLanes []string `json:"primary_lanes,omitempty"`
	Summary      string   `json:"summary"`
	OutcomeBadge string   `json:"outcome_badge,omitempty"`
	KeyRefs      []string `json:"key_refs,omitempty"`
}

// Milestone pins a single high-signal turning point with a verified ev: anchor.
type Milestone struct {
	Turn   int    `json:"turn,omitempty"`
	Ref    string `json:"ref"`
	ConvID string `json:"conv_id,omitempty"`
	MsgRef string `json:"msg_ref,omitempty"`
	Kind   string `json:"kind"` // split | pivot | restart | breakthrough | submit | complete | blocker | info
	Title  string `json:"title"`
	Note   string `json:"note,omitempty"`
}

// DiagnosticDisposition annotates or suppresses noisy/benign heuristic diagnostics without deleting them.
type DiagnosticDisposition struct {
	IssueID     string `json:"issue_id"`
	Disposition string `json:"disposition"` // benign_stateless_reset | noise | root_cause | note
	Reason      string `json:"reason,omitempty"`
}

// TrialCuration is the non-destructive presentation overlay for one trial.
type TrialCuration struct {
	TrialID                string                           `json:"trial_id"`
	UpdatedAt              time.Time                        `json:"updated_at"`
	CuratedBy              string                           `json:"curated_by,omitempty"`
	LogicalMainConvID      string                           `json:"logical_main_conv_id,omitempty"`
	TaskSummary            string                           `json:"task_summary,omitempty"`
	FinalOutcomeSummary    string                           `json:"final_outcome_summary,omitempty"`
	KeyArtifacts           []string                         `json:"key_artifacts,omitempty"`
	KeyEvidenceRefs        []string                         `json:"key_evidence_refs,omitempty"`
	Conversations          map[string]ConvAnnotation        `json:"conversations,omitempty"`
	VirtualLanes           []VirtualLane                    `json:"virtual_lanes,omitempty"`
	Topology               *TopologyOverlay                 `json:"topology,omitempty"`
	Chapters               []Chapter                        `json:"chapters,omitempty"`
	Milestones             []Milestone                      `json:"milestones,omitempty"`
	DiagnosticDispositions map[string]DiagnosticDisposition `json:"diagnostic_dispositions,omitempty"`
}

// Store persists TrialCuration overlays atomically inside <cacheDir>/curations/.
type Store struct {
	mu    sync.RWMutex
	dir   string
	items map[string]*TrialCuration
}

// NewStore creates a Store backed by <cacheDir>/curations (or memory-only if cacheDir is empty).
func NewStore(cacheDir string) *Store {
	dir := ""
	if strings.TrimSpace(cacheDir) != "" {
		dir = filepath.Join(cacheDir, "curations")
		_ = os.MkdirAll(dir, 0o755)
	}
	return &Store{
		dir:   dir,
		items: make(map[string]*TrialCuration),
	}
}

// Get returns a deep copy of the TrialCuration for trialID if one exists.
func (s *Store) Get(trialID string) (*TrialCuration, bool) {
	if s == nil || strings.TrimSpace(trialID) == "" {
		return nil, false
	}
	trialID = strings.TrimSpace(trialID)

	s.mu.RLock()
	cur, ok := s.items[trialID]
	s.mu.RUnlock()
	if ok && cur != nil {
		return cloneCuration(cur), true
	}

	// Lazy load from disk if persisted across restarts.
	if s.dir != "" {
		p := s.filePath(trialID)
		if data, err := os.ReadFile(p); err == nil {
			var loaded TrialCuration
			if json.Unmarshal(data, &loaded) == nil && loaded.TrialID != "" {
				s.mu.Lock()
				s.items[trialID] = &loaded
				s.mu.Unlock()
				return cloneCuration(&loaded), true
			}
		}
	}
	return nil, false
}

// Has returns true if trialID has a saved curation overlay.
func (s *Store) Has(trialID string) bool {
	_, ok := s.Get(trialID)
	return ok
}

// Update atomically mutates (or creates) the TrialCuration for trialID and persists it to disk.
func (s *Store) Update(trialID string, fn func(*TrialCuration) error) (*TrialCuration, error) {
	if s == nil {
		return nil, fmt.Errorf("curation store not initialized")
	}
	trialID = strings.TrimSpace(trialID)
	if trialID == "" {
		return nil, fmt.Errorf("trial_id is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	cur := s.items[trialID]
	if cur == nil && s.dir != "" {
		if data, err := os.ReadFile(s.filePath(trialID)); err == nil {
			var loaded TrialCuration
			if json.Unmarshal(data, &loaded) == nil && loaded.TrialID != "" {
				cur = &loaded
			}
		}
	}
	if cur == nil {
		cur = &TrialCuration{TrialID: trialID}
	} else {
		cur = cloneCuration(cur)
	}

	if err := fn(cur); err != nil {
		return nil, err
	}
	cur.TrialID = trialID
	cur.UpdatedAt = time.Now().UTC()

	if err := s.saveLocked(cur); err != nil {
		return nil, err
	}
	s.items[trialID] = cur
	return cloneCuration(cur), nil
}

// Delete removes any saved curation overlay for trialID (reverting UI to Raw view).
func (s *Store) Delete(trialID string) error {
	if s == nil {
		return nil
	}
	trialID = strings.TrimSpace(trialID)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.items, trialID)
	if s.dir != "" {
		if err := os.Remove(s.filePath(trialID)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func (s *Store) saveLocked(cur *TrialCuration) error {
	if s.dir == "" {
		return nil
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cur, "", "  ")
	if err != nil {
		return err
	}
	target := s.filePath(cur.TrialID)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

func (s *Store) filePath(trialID string) string {
	var b strings.Builder
	for _, r := range trialID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	name := b.String()
	if name == "" {
		name = "trial"
	}
	return filepath.Join(s.dir, name+".json")
}

func cloneCuration(in *TrialCuration) *TrialCuration {
	if in == nil {
		return nil
	}
	b, err := json.Marshal(in)
	if err != nil {
		cp := *in
		return &cp
	}
	var out TrialCuration
	if err := json.Unmarshal(b, &out); err != nil {
		cp := *in
		return &cp
	}
	return &out
}

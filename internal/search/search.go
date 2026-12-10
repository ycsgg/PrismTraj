package search

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/prismtraj/prismtraj/internal/ir"
)

// SearchRequest configures a cross-trajectory full-text and structured filter query.
type SearchRequest struct {
	Query         string            `json:"query"`
	Regex         bool              `json:"regex,omitempty"`
	CaseSensitive bool              `json:"case_sensitive,omitempty"`
	DatasetIDs    []string          `json:"dataset_ids,omitempty"`
	JobIDs        []string          `json:"job_ids,omitempty"`
	TrialIDs      []string          `json:"trial_ids,omitempty"`
	Axes          map[string]string `json:"axes,omitempty"`
	Status        string            `json:"status,omitempty"` // all | passed | failed | issues | ...
	Roles         []string          `json:"roles,omitempty"`
	BlockTypes    []string          `json:"block_types,omitempty"` // text | thinking | tool_use | tool_result | tool_span | net | diagnostic | verifier
	ToolNames     []string          `json:"tool_names,omitempty"`
	OnlyErrors    bool              `json:"only_errors,omitempty"`
	Limit         int               `json:"limit,omitempty"`
	Offset        int               `json:"offset,omitempty"`
}

// SnippetSegment represents one plain or highlighted span inside a matched snippet.
type SnippetSegment struct {
	Text      string `json:"text"`
	Highlight bool   `json:"highlight,omitempty"`
}

// SearchHit is a single matched content block, telemetry span, or diagnostic across trials.
type SearchHit struct {
	TrialID       string            `json:"trial_id"`
	DatasetID     string            `json:"dataset_id"`
	TrialName     string            `json:"trial_name"`
	TaskID        string            `json:"task_id"`
	DisplayStatus ir.DisplayStatus  `json:"display_status"`
	Axes          map[string]string `json:"axes"`
	ConvID        string            `json:"conv_id"`
	ConvTitle     string            `json:"conv_title"`
	IsSubagent    bool              `json:"is_subagent,omitempty"`
	MsgRef        string            `json:"msg_ref"`
	Turn          int               `json:"turn,omitempty"`
	Seq           int64             `json:"seq,omitempty"`
	Role          string            `json:"role"`
	BlockType     string            `json:"block_type"`
	ToolName      string            `json:"tool_name,omitempty"`
	Domain        string            `json:"domain,omitempty"`
	IsError       bool              `json:"is_error,omitempty"`
	MatchCount    int               `json:"match_count"`
	Segments      []SnippetSegment  `json:"segments"`
}

// FacetCount reports hit distribution for one filter dimension.
type FacetCount struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

// SearchFacets summarizes matched hits across dimensions for instant refinement.
type SearchFacets struct {
	ByStatus    []FacetCount `json:"by_status"`
	ByRole      []FacetCount `json:"by_role"`
	ByBlockType []FacetCount `json:"by_block_type"`
	ByTool      []FacetCount `json:"by_tool"`
}

// SearchResponse is returned by POST/GET /api/v1/search.
type SearchResponse struct {
	Query              string              `json:"query"`
	ElapsedMS          float64             `json:"elapsed_ms"`
	TotalHits          int                 `json:"total_hits"`
	TotalTrialsMatched int                 `json:"total_trials_matched"`
	Offset             int                 `json:"offset"`
	Limit              int                 `json:"limit"`
	AvailableAxes      []string            `json:"available_axes"`
	AxisValues         map[string][]string `json:"axis_values"`
	AvailableTools     []string            `json:"available_tools"`
	Facets             SearchFacets        `json:"facets"`
	Hits               []SearchHit         `json:"hits"`
}

type indexedDoc struct {
	id            uint32
	trialID       string
	datasetID     string
	jobID         string
	trialName     string
	taskID        string
	displayStatus ir.DisplayStatus
	issueCount    int
	axes          map[string]string
	convID        string
	convTitle     string
	isSubagent    bool
	msgRef        string
	turn          int
	seq           int64
	role          string
	blockType     string
	toolName      string
	domain        string
	isError       bool
	text          string
	lowerText     string
}

// Engine is a concurrency-safe, pure-Go full-text inverted index across all mounted trials.
// It supports multi-term AND queries, quoted exact phrases, CJK & code substrings, and regex.
type Engine struct {
	mu            sync.RWMutex
	docs          map[uint32]*indexedDoc
	docOrder      []uint32
	byTrial       map[string][]uint32
	asciiPostings map[uint32][]uint32 // packed ASCII alnum 3-gram -> sorted doc IDs
	postings      map[string][]uint32 // CJK unigram / bigram -> sorted doc IDs
	nextID        uint32
}

// NewEngine constructs an empty full-text search engine.
func NewEngine() *Engine {
	return &Engine{
		docs:          make(map[uint32]*indexedDoc),
		byTrial:       make(map[string][]uint32),
		asciiPostings: make(map[uint32][]uint32),
		postings:      make(map[string][]uint32),
	}
}

type preparedDoc struct {
	doc        *indexedDoc
	asciiStart int
	asciiEnd   int
	cjkTokens  []string
}

// PreparedTrial holds pre-extracted searchable documents and deduplicated index tokens
// built outside the Engine lock so multi-trial indexing can run concurrently.
type PreparedTrial struct {
	trialID  string
	docs     []preparedDoc
	asciiBuf []uint32
}

// PrepareTrial extracts and tokenizes all searchable documents for a TrialRecord without locking.
func PrepareTrial(rec *ir.TrialRecord) *PreparedTrial {
	if rec == nil || rec.IR == nil {
		return nil
	}
	extracted := extractTrialDocs(rec)
	if len(extracted) == 0 {
		return &PreparedTrial{trialID: rec.IR.Summary.ID}
	}
	pdocs := make([]preparedDoc, len(extracted))
	asciiSeen := make(map[uint32]uint32, 256)
	var cjkSeen map[string]uint32
	asciiBuf := make([]uint32, 0, len(extracted)*32)

	for i, d := range extracted {
		gen := uint32(i + 1)
		start := len(asciiBuf)
		cjkToks := extractIndexTokensInto(d.lowerText, gen, asciiSeen, &asciiBuf, &cjkSeen)
		pdocs[i] = preparedDoc{
			doc:        d,
			asciiStart: start,
			asciiEnd:   len(asciiBuf),
			cjkTokens:  cjkToks,
		}
	}
	return &PreparedTrial{
		trialID:  rec.IR.Summary.ID,
		docs:     pdocs,
		asciiBuf: asciiBuf,
	}
}

// IndexTrial extracts all searchable text from a TrialRecord and adds it to the inverted index.
// If the trial was already indexed, its previous entries are replaced.
func (e *Engine) IndexTrial(rec *ir.TrialRecord) {
	prep := PrepareTrial(rec)
	if prep == nil {
		return
	}
	e.IndexPreparedBatch([]*PreparedTrial{prep}, nil)
}

// IndexPreparedBatch atomically merges a batch of pre-tokenized trials into the inverted index.
// Optional overrideTrialIDs (same length as batch) rebinds trial IDs if disambiguated at mount time.
func (e *Engine) IndexPreparedBatch(batch []*PreparedTrial, overrideTrialIDs []string) {
	if len(batch) == 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	// Collect any existing trial IDs being replaced so we can clean them in a single pass.
	var stale []string
	for i, pt := range batch {
		if pt == nil {
			continue
		}
		tid := pt.trialID
		if i < len(overrideTrialIDs) && overrideTrialIDs[i] != "" {
			tid = overrideTrialIDs[i]
		}
		if oldIDs, exists := e.byTrial[tid]; exists && len(oldIDs) > 0 {
			stale = append(stale, tid)
		}
	}
	if len(stale) > 0 {
		e.removeTrialsLocked(stale)
	}

	for i, pt := range batch {
		if pt == nil || len(pt.docs) == 0 {
			continue
		}
		tid := pt.trialID
		if i < len(overrideTrialIDs) && overrideTrialIDs[i] != "" {
			tid = overrideTrialIDs[i]
		}
		ids := make([]uint32, 0, len(pt.docs))
		for _, pd := range pt.docs {
			d := pd.doc
			d.trialID = tid
			e.nextID++
			d.id = e.nextID
			e.docs[d.id] = d
			e.docOrder = append(e.docOrder, d.id)
			ids = append(ids, d.id)
			for _, gram := range pt.asciiBuf[pd.asciiStart:pd.asciiEnd] {
				e.asciiPostings[gram] = append(e.asciiPostings[gram], d.id)
			}
			for _, tok := range pd.cjkTokens {
				e.postings[tok] = append(e.postings[tok], d.id)
			}
		}
		e.byTrial[tid] = ids
	}
}

// RemoveTrial deletes a trial's documents from the search index.
func (e *Engine) RemoveTrial(trialID string) {
	e.RemoveTrials([]string{trialID})
}

// RemoveTrials deletes multiple trials' documents from the search index in a single pass.
func (e *Engine) RemoveTrials(trialIDs []string) {
	if len(trialIDs) == 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.removeTrialsLocked(trialIDs)
}

func (e *Engine) removeTrialsLocked(trialIDs []string) {
	removed := make(map[uint32]bool)
	for _, trialID := range trialIDs {
		ids, ok := e.byTrial[trialID]
		if !ok {
			continue
		}
		for _, id := range ids {
			removed[id] = true
			delete(e.docs, id)
		}
		delete(e.byTrial, trialID)
	}
	if len(removed) == 0 {
		return
	}
	keptOrder := e.docOrder[:0]
	for _, id := range e.docOrder {
		if !removed[id] {
			keptOrder = append(keptOrder, id)
		}
	}
	e.docOrder = keptOrder

	for gram, list := range e.asciiPostings {
		kept := list[:0]
		for _, id := range list {
			if !removed[id] {
				kept = append(kept, id)
			}
		}
		if len(kept) == 0 {
			delete(e.asciiPostings, gram)
		} else {
			e.asciiPostings[gram] = kept
		}
	}

	for tok, list := range e.postings {
		kept := list[:0]
		for _, id := range list {
			if !removed[id] {
				kept = append(kept, id)
			}
		}
		if len(kept) == 0 {
			delete(e.postings, tok)
		} else {
			e.postings[tok] = kept
		}
	}
}

// Search executes a full-text and/or structured filter search across indexed trajectories.
func (e *Engine) Search(req SearchRequest) (*SearchResponse, error) {
	start := time.Now()

	limit := req.Limit
	if limit <= 0 {
		limit = 60
	}
	if limit > 300 {
		limit = 300
	}
	offset := req.Offset
	if offset < 0 {
		offset = 0
	}

	rawQuery := strings.TrimSpace(req.Query)

	var re *regexp.Regexp
	var terms []string
	var err error
	if rawQuery != "" {
		if req.Regex {
			pattern := rawQuery
			if !req.CaseSensitive && !strings.HasPrefix(pattern, "(?") {
				pattern = "(?i)" + pattern
			}
			re, err = regexp.Compile(pattern)
			if err != nil {
				return nil, fmt.Errorf("invalid regex %q: %w", rawQuery, err)
			}
		} else {
			terms = parseQueryTerms(rawQuery)
		}
	}

	dsSet := toSet(req.DatasetIDs)
	jobSet := toSet(req.JobIDs)
	trialSet := toSet(req.TrialIDs)
	roleSet := toLowerSet(req.Roles)
	blockSet := toLowerSet(req.BlockTypes)
	toolSet := toLowerSet(req.ToolNames)
	statusFilter := strings.ToLower(strings.TrimSpace(req.Status))

	e.mu.RLock()
	defer e.mu.RUnlock()

	// Collect available axes/tools within dataset+job scope so UI dropdowns stay populated.
	axisValSets := map[string]map[string]bool{}
	toolNameSet := map[string]bool{}
	seenTrialMeta := map[string]bool{}
	for _, id := range e.docOrder {
		d := e.docs[id]
		if d == nil {
			continue
		}
		if len(dsSet) > 0 && !dsSet[d.datasetID] {
			continue
		}
		if len(jobSet) > 0 && !jobSet[d.jobID] {
			continue
		}
		if d.toolName != "" {
			toolNameSet[d.toolName] = true
		}
		if !seenTrialMeta[d.trialID] {
			seenTrialMeta[d.trialID] = true
			for k, v := range d.axes {
				if k == "" || v == "" {
					continue
				}
				if axisValSets[k] == nil {
					axisValSets[k] = map[string]bool{}
				}
				axisValSets[k][v] = true
			}
		}
	}

	availableAxes, axisValues := buildAxisInventory(axisValSets)
	availableTools := make([]string, 0, len(toolNameSet))
	for tn := range toolNameSet {
		availableTools = append(availableTools, tn)
	}
	sort.Strings(availableTools)

	// Narrow candidates via inverted index when doing non-regex text search.
	candidateIDs := e.selectCandidatesLocked(terms, req.Regex)

	var matchedDocs []*indexedDoc
	var matchedRanges [][][2]int

	statusFacets := map[string]int{}
	roleFacets := map[string]int{}
	blockFacets := map[string]int{}
	toolFacets := map[string]int{}
	matchedTrials := map[string]bool{}

	for _, id := range candidateIDs {
		d := e.docs[id]
		if d == nil {
			continue
		}
		if len(dsSet) > 0 && !dsSet[d.datasetID] {
			continue
		}
		if len(jobSet) > 0 && !jobSet[d.jobID] {
			continue
		}
		if len(trialSet) > 0 && !trialSet[d.trialID] {
			continue
		}
		if !matchesStatus(d, statusFilter) {
			continue
		}
		if !matchesAxes(d.axes, req.Axes) {
			continue
		}
		if len(roleSet) > 0 && !roleSet[strings.ToLower(d.role)] {
			continue
		}
		if len(blockSet) > 0 && !blockSet[strings.ToLower(d.blockType)] {
			continue
		}
		if len(toolSet) > 0 && !toolSet[strings.ToLower(d.toolName)] {
			continue
		}
		if req.OnlyErrors && !d.isError {
			continue
		}

		var ranges [][2]int
		if re != nil {
			found := re.FindAllStringIndex(d.text, 50)
			if len(found) == 0 {
				continue
			}
			ranges = make([][2]int, len(found))
			for i, pair := range found {
				ranges[i] = [2]int{pair[0], pair[1]}
			}
		} else if len(terms) > 0 {
			ok, found := matchAllTerms(d.text, d.lowerText, terms, req.CaseSensitive)
			if !ok {
				continue
			}
			ranges = found
		}

		matchedDocs = append(matchedDocs, d)
		matchedRanges = append(matchedRanges, ranges)
		matchedTrials[d.trialID] = true
		statusFacets[string(d.displayStatus)]++
		if d.role != "" {
			roleFacets[d.role]++
		}
		if d.blockType != "" {
			blockFacets[d.blockType]++
		}
		if d.toolName != "" {
			toolFacets[d.toolName]++
		}
	}

	totalHits := len(matchedDocs)
	end := offset + limit
	if offset > totalHits {
		offset = totalHits
	}
	if end > totalHits {
		end = totalHits
	}

	hits := make([]SearchHit, 0, end-offset)
	for i := offset; i < end; i++ {
		d := matchedDocs[i]
		ranges := matchedRanges[i]
		mc := len(ranges)
		if mc == 0 && rawQuery == "" {
			mc = 1
		}
		hits = append(hits, SearchHit{
			TrialID:       d.trialID,
			DatasetID:     d.datasetID,
			TrialName:     d.trialName,
			TaskID:        d.taskID,
			DisplayStatus: d.displayStatus,
			Axes:          d.axes,
			ConvID:        d.convID,
			ConvTitle:     d.convTitle,
			IsSubagent:    d.isSubagent,
			MsgRef:        d.msgRef,
			Turn:          d.turn,
			Seq:           d.seq,
			Role:          d.role,
			BlockType:     d.blockType,
			ToolName:      d.toolName,
			Domain:        d.domain,
			IsError:       d.isError,
			MatchCount:    mc,
			Segments:      buildSnippetSegments(d.text, ranges, 220),
		})
	}

	elapsedMS := float64(time.Since(start).Microseconds()) / 1000.0
	return &SearchResponse{
		Query:              rawQuery,
		ElapsedMS:          elapsedMS,
		TotalHits:          totalHits,
		TotalTrialsMatched: len(matchedTrials),
		Offset:             offset,
		Limit:              limit,
		AvailableAxes:      availableAxes,
		AxisValues:         axisValues,
		AvailableTools:     availableTools,
		Facets: SearchFacets{
			ByStatus:    sortFacets(statusFacets),
			ByRole:      sortFacets(roleFacets),
			ByBlockType: sortFacets(blockFacets),
			ByTool:      sortFacets(toolFacets),
		},
		Hits: hits,
	}, nil
}

// selectCandidatesLocked uses the inverted index to narrow non-regex queries to candidate doc IDs.
func (e *Engine) selectCandidatesLocked(terms []string, isRegex bool) []uint32 {
	if isRegex || len(terms) == 0 {
		return e.docOrder
	}

	var lists [][]uint32
	for _, term := range terms {
		lower := strings.ToLower(term)
		asciiGrams, cjkToks := extractQueryIndexTokens(lower)
		for _, gram := range asciiGrams {
			posting := e.asciiPostings[gram]
			if len(posting) == 0 {
				return nil
			}
			lists = append(lists, posting)
		}
		for _, tok := range cjkToks {
			posting := e.postings[tok]
			if len(posting) == 0 {
				return nil
			}
			lists = append(lists, posting)
		}
	}
	if len(lists) == 0 {
		return e.docOrder
	}

	// Intersect from shortest posting list first for optimal speed.
	sort.Slice(lists, func(i, j int) bool {
		return len(lists[i]) < len(lists[j])
	})
	cur := lists[0]
	for i := 1; i < len(lists) && len(cur) > 0; i++ {
		cur = intersectSorted(cur, lists[i])
	}
	return cur
}

func intersectSorted(a, b []uint32) []uint32 {
	out := make([]uint32, 0, minInt(len(a), len(b)))
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if a[i] == b[j] {
			out = append(out, a[i])
			i++
			j++
		} else if a[i] < b[j] {
			i++
		} else {
			j++
		}
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// extractTrialDocs converts one TrialRecord into atomic searchable documents.
func extractTrialDocs(rec *ir.TrialRecord) []*indexedDoc {
	sum := rec.IR.Summary
	var docs []*indexedDoc

	makeBaseWithLower := func(convID, convTitle string, isSub bool, msgRef string, turn int, seq int64, role, blockType, toolName, domain string, isErr bool, text, lowerText string) *indexedDoc {
		if text == "" {
			return nil
		}
		return &indexedDoc{
			trialID:       sum.ID,
			datasetID:     sum.DatasetID,
			jobID:         sum.JobID,
			trialName:     sum.Name,
			taskID:        sum.TaskID,
			displayStatus: sum.DisplayStatus,
			issueCount:    sum.IssueCount,
			axes:          sum.Axes,
			convID:        convID,
			convTitle:     convTitle,
			isSubagent:    isSub,
			msgRef:        msgRef,
			turn:          turn,
			seq:           seq,
			role:          role,
			blockType:     blockType,
			toolName:      toolName,
			domain:        domain,
			isError:       isErr,
			text:          text,
			lowerText:     lowerText,
		}
	}

	makeBase := func(convID, convTitle string, isSub bool, msgRef string, turn int, seq int64, role, blockType, toolName, domain string, isErr bool, text string) *indexedDoc {
		text = strings.TrimSpace(text)
		if text == "" {
			return nil
		}
		return makeBaseWithLower(convID, convTitle, isSub, msgRef, turn, seq, role, blockType, toolName, domain, isErr, text, strings.ToLower(text))
	}

	for _, conv := range rec.IR.Conversations {
		isSub := !conv.IsMain
		for _, seg := range conv.Segments {
			for _, msg := range seg.Messages {
				msgHasAPIError := msg.StatusCode >= 400
				for _, b := range msg.Blocks {
					switch b.Type {
					case "text":
						if d := makeBase(conv.ID, conv.Title, isSub, msg.Ref, msg.Turn, msg.Seq, msg.Role, "text", "", "", msgHasAPIError, b.Text); d != nil {
							docs = append(docs, d)
						}
					case "thinking":
						if d := makeBase(conv.ID, conv.Title, isSub, msg.Ref, msg.Turn, msg.Seq, msg.Role, "thinking", "", "", false, b.Text); d != nil {
							docs = append(docs, d)
						}
					case "tool_use":
						payload := b.ToolInputRaw
						if strings.TrimSpace(payload) == "" && b.ToolInput != nil {
							if raw, err := json.Marshal(b.ToolInput); err == nil {
								payload = string(raw)
							}
						}
						combined := b.ToolName
						if payload != "" {
							combined = b.ToolName + " " + payload
						}
						if d := makeBase(conv.ID, conv.Title, isSub, msg.Ref, msg.Turn, msg.Seq, msg.Role, "tool_use", b.ToolName, "", false, combined); d != nil {
							docs = append(docs, d)
						}
					case "tool_result":
						trimmed := strings.TrimSpace(b.Content)
						lowerTrimmed := strings.ToLower(trimmed)
						text := trimmed
						lowerText := lowerTrimmed
						if b.ToolName != "" {
							lowerTool := strings.ToLower(b.ToolName)
							if !strings.Contains(lowerTrimmed, lowerTool) {
								if trimmed == "" {
									text = "[" + b.ToolName + "]"
									lowerText = "[" + lowerTool + "]"
								} else {
									text = "[" + b.ToolName + "] " + trimmed
									lowerText = "[" + lowerTool + "] " + lowerTrimmed
								}
							}
						}
						if d := makeBaseWithLower(conv.ID, conv.Title, isSub, msg.Ref, msg.Turn, msg.Seq, msg.Role, "tool_result", b.ToolName, "", b.IsError, text, lowerText); d != nil {
							docs = append(docs, d)
						}
					}
				}

				for _, sp := range msg.LinkedSpans {
					switch sp.Stream {
					case "tool":
						if sp.IsEstimated && sp.StdoutPreview == "" && sp.StderrPreview == "" && len(sp.Args) == 0 {
							// Synthetic gap span already represented by tool_use/tool_result blocks.
							continue
						}
						isErr := sp.TimedOut || (sp.ExitCode != nil && *sp.ExitCode != 0)
						parts := []string{}
						if sp.Pod != "" {
							parts = append(parts, "pod="+sp.Pod)
						}
						if sp.Cmd != "" {
							parts = append(parts, sp.Cmd)
						}
						if len(sp.Args) > 0 {
							parts = append(parts, strings.Join(sp.Args, " "))
						}
						if sp.StdoutPreview != "" {
							parts = append(parts, sp.StdoutPreview)
						}
						if sp.StderrPreview != "" {
							parts = append(parts, sp.StderrPreview)
						}
						toolName := sp.Cmd
						if sp.Pod != "" && sp.Cmd != "" {
							toolName = sp.Pod + ":" + sp.Cmd
						}
						if d := makeBase(conv.ID, conv.Title, isSub, msg.Ref, msg.Turn, sp.Seq, "tool", "tool_span", toolName, "", isErr, strings.Join(parts, "\n")); d != nil {
							docs = append(docs, d)
						}
					case "net":
						blocked := isNetBlockedAction(sp.Action)
						parts := []string{}
						if sp.Action != "" {
							parts = append(parts, "["+sp.Action+"]")
						}
						if sp.Method != "" {
							parts = append(parts, sp.Method)
						}
						if sp.URL != "" {
							parts = append(parts, sp.URL)
						} else if sp.Domain != "" {
							parts = append(parts, sp.Domain)
						}
						if sp.Query != "" {
							parts = append(parts, "query="+sp.Query)
						}
						if d := makeBase(conv.ID, conv.Title, isSub, msg.Ref, msg.Turn, sp.Seq, "tool", "net", "netdock", sp.Domain, blocked, strings.Join(parts, " ")); d != nil {
							docs = append(docs, d)
						}
					}
				}
			}
		}
	}

	// Index diagnostics for direct search on rule IDs / error titles.
	for _, diag := range rec.IR.Diagnostics {
		convID := diag.ConvID
		if convID == "" {
			convID = "main"
		}
		isErr := diag.Severity == "error" || diag.Severity == "warning"
		parts := []string{diag.RuleID, diag.Title, diag.Summary, diag.TriggerValue}
		var nonEmpty []string
		for _, p := range parts {
			if strings.TrimSpace(p) != "" {
				nonEmpty = append(nonEmpty, p)
			}
		}
		if d := makeBase(convID, convID, convID != "main", diag.MsgRef, 0, diag.Seq, "system", "diagnostic", "", "", isErr, strings.Join(nonEmpty, " — ")); d != nil {
			docs = append(docs, d)
		}
	}

	// Index verifier output if present.
	if rec.IR.Outcome.Reward != nil && strings.TrimSpace(rec.IR.Outcome.Reward.VerifierOutput) != "" {
		isErr := !rec.IR.Outcome.Reward.Passed
		if d := makeBase("main", "Main Conversation", false, "", 0, 0, "system", "verifier", "", "", isErr, rec.IR.Outcome.Reward.VerifierOutput); d != nil {
			docs = append(docs, d)
		}
	}

	return docs
}

func isNetBlockedAction(action string) bool {
	a := strings.ToLower(action)
	return a == "domain_blocked" || a == "time_cutoff_filtered" || a == "content_guard_silenced" ||
		strings.Contains(a, "block") || strings.Contains(a, "silenced") || strings.Contains(a, "deny")
}

// extractIndexTokensInto scans lowercase UTF-8 bytes directly (zero []rune conversion and
// zero string allocations for ASCII 3-grams) to append deduplicated packed ASCII alnum 3-grams
// into *asciiBuf and return deduplicated CJK unigrams/bigrams.
func extractIndexTokensInto(
	lower string,
	gen uint32,
	asciiSeen map[uint32]uint32,
	asciiBuf *[]uint32,
	cjkSeen *map[string]uint32,
) []string {
	var cjkTokens []string
	var prevCJK rune
	var b0, b1 byte
	asciiRun := 0

	for i := 0; i < len(lower); {
		c := lower[i]
		if c < utf8.RuneSelf {
			prevCJK = 0
			if isASCIIAlphaNumByte(c) {
				asciiRun++
				if asciiRun >= 3 {
					gram := uint32(b0)<<16 | uint32(b1)<<8 | uint32(c)
					if asciiSeen[gram] != gen {
						asciiSeen[gram] = gen
						*asciiBuf = append(*asciiBuf, gram)
					}
				}
				b0, b1 = b1, c
			} else {
				asciiRun = 0
			}
			i++
			continue
		}

		asciiRun = 0
		r, size := utf8.DecodeRuneInString(lower[i:])
		i += size
		if isCJK(r) {
			if *cjkSeen == nil {
				*cjkSeen = make(map[string]uint32, 32)
			}
			uni := string(r)
			if (*cjkSeen)[uni] != gen {
				(*cjkSeen)[uni] = gen
				cjkTokens = append(cjkTokens, uni)
			}
			if prevCJK != 0 {
				bi := string([]rune{prevCJK, r})
				if (*cjkSeen)[bi] != gen {
					(*cjkSeen)[bi] = gen
					cjkTokens = append(cjkTokens, bi)
				}
			}
			prevCJK = r
		} else {
			prevCJK = 0
		}
	}
	return cjkTokens
}

// extractQueryIndexTokens extracts guaranteed-subset index keys for a query term.
// Every returned key MUST appear in extractIndexTokensInto(doc.lowerText, ...) if doc contains the term!
func extractQueryIndexTokens(lowerTerm string) ([]uint32, []string) {
	var asciiGrams []uint32
	var asciiSeen map[uint32]bool
	var cjkTokens []string
	var cjkSeen map[string]bool

	addASCII := func(gram uint32) {
		if asciiSeen == nil {
			asciiSeen = make(map[uint32]bool, 8)
		}
		if !asciiSeen[gram] {
			asciiSeen[gram] = true
			asciiGrams = append(asciiGrams, gram)
		}
	}
	addCJK := func(s string) {
		if cjkSeen == nil {
			cjkSeen = make(map[string]bool, 8)
		}
		if !cjkSeen[s] {
			cjkSeen[s] = true
			cjkTokens = append(cjkTokens, s)
		}
	}

	var prevCJK rune
	var b0, b1 byte
	asciiRun := 0

	for i := 0; i < len(lowerTerm); {
		c := lowerTerm[i]
		if c < utf8.RuneSelf {
			prevCJK = 0
			if isASCIIAlphaNumByte(c) {
				asciiRun++
				if asciiRun >= 3 {
					addASCII(uint32(b0)<<16 | uint32(b1)<<8 | uint32(c))
				}
				b0, b1 = b1, c
			} else {
				asciiRun = 0
			}
			i++
			continue
		}

		asciiRun = 0
		r, size := utf8.DecodeRuneInString(lowerTerm[i:])
		i += size
		if isCJK(r) {
			if prevCJK != 0 {
				addCJK(string([]rune{prevCJK, r}))
			} else {
				addCJK(string(r))
			}
			prevCJK = r
		} else {
			prevCJK = 0
		}
	}
	return asciiGrams, cjkTokens
}

func isASCIIAlphaNumByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
}

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}

// parseQueryTerms splits a query into AND terms while preserving double-quoted phrases.
func parseQueryTerms(q string) []string {
	var terms []string
	var buf strings.Builder
	inQuote := false
	for _, r := range q {
		switch {
		case r == '"':
			if inQuote {
				if s := strings.TrimSpace(buf.String()); s != "" {
					terms = append(terms, s)
				}
				buf.Reset()
				inQuote = false
			} else {
				if s := strings.TrimSpace(buf.String()); s != "" {
					terms = append(terms, s)
				}
				buf.Reset()
				inQuote = true
			}
		case !inQuote && unicode.IsSpace(r):
			if s := strings.TrimSpace(buf.String()); s != "" {
				terms = append(terms, s)
			}
			buf.Reset()
		default:
			buf.WriteRune(r)
		}
	}
	if s := strings.TrimSpace(buf.String()); s != "" {
		terms = append(terms, s)
	}
	return terms
}

// matchAllTerms verifies that all terms appear in text and returns merged non-overlapping byte ranges in text.
func matchAllTerms(text, lowerText string, terms []string, caseSensitive bool) (bool, [][2]int) {
	if len(terms) == 0 {
		return true, nil
	}
	hay := lowerText
	if caseSensitive {
		hay = text
	}
	// Note: for case-insensitive matching, strings.ToLower can rarely change UTF-8 byte length on special unicode chars.
	// When byte lengths match (99.99% of inputs), offsets map 1-to-1 to original text; otherwise fall back to lowerText.
	sameLen := len(hay) == len(text)

	var rawRanges [][2]int
	for _, rawTerm := range terms {
		needle := rawTerm
		if !caseSensitive {
			needle = strings.ToLower(rawTerm)
		}
		if needle == "" {
			continue
		}
		first := strings.Index(hay, needle)
		if first < 0 {
			return false, nil
		}
		// Collect up to 16 occurrences per term.
		pos := first
		count := 0
		for pos >= 0 && count < 16 {
			if sameLen {
				rawRanges = append(rawRanges, [2]int{pos, pos + len(needle)})
			}
			count++
			next := strings.Index(hay[pos+len(needle):], needle)
			if next < 0 {
				break
			}
			pos = pos + len(needle) + next
		}
	}

	if !sameLen {
		// Rare unicode length-changing fold: match cleanly via case-insensitive regexp on original text.
		for _, rawTerm := range terms {
			if r, err := regexp.Compile("(?i)" + regexp.QuoteMeta(rawTerm)); err == nil {
				for _, pair := range r.FindAllStringIndex(text, 16) {
					rawRanges = append(rawRanges, [2]int{pair[0], pair[1]})
				}
			}
		}
	}

	return true, mergeRanges(rawRanges)
}

func mergeRanges(ranges [][2]int) [][2]int {
	if len(ranges) <= 1 {
		return ranges
	}
	sort.Slice(ranges, func(i, j int) bool {
		if ranges[i][0] != ranges[j][0] {
			return ranges[i][0] < ranges[j][0]
		}
		return ranges[i][1] < ranges[j][1]
	})
	merged := make([][2]int, 0, len(ranges))
	cur := ranges[0]
	for i := 1; i < len(ranges); i++ {
		if ranges[i][0] <= cur[1] {
			if ranges[i][1] > cur[1] {
				cur[1] = ranges[i][1]
			}
		} else {
			merged = append(merged, cur)
			cur = ranges[i]
		}
	}
	merged = append(merged, cur)
	return merged
}

// buildSnippetSegments extracts a clean UTF-8-safe window around the first match and splits it into plain/highlight segments.
func buildSnippetSegments(text string, ranges [][2]int, maxBytes int) []SnippetSegment {
	if text == "" {
		return []SnippetSegment{}
	}
	if len(ranges) == 0 {
		win := clampUTF8(text, 0, maxBytes)
		suffix := ""
		if len(win) < len(text) {
			suffix = "…"
		}
		return []SnippetSegment{{Text: cleanSnippetText(win) + suffix}}
	}

	first := ranges[0]
	lead := maxBytes / 3
	winStart := first[0] - lead
	if winStart < 0 {
		winStart = 0
	}
	winEnd := winStart + maxBytes
	if winEnd < first[1]+24 {
		winEnd = first[1] + 24
	}
	if winEnd > len(text) {
		winEnd = len(text)
	}

	// Align winStart and winEnd to valid UTF-8 rune boundaries.
	for winStart > 0 && winStart < len(text) && !utf8.RuneStart(text[winStart]) {
		winStart--
	}
	for winEnd < len(text) && !utf8.RuneStart(text[winEnd]) {
		winEnd++
	}

	var segs []SnippetSegment
	if winStart > 0 {
		segs = append(segs, SnippetSegment{Text: "…"})
	}

	cursor := winStart
	for _, r := range ranges {
		if r[1] <= winStart {
			continue
		}
		if r[0] >= winEnd {
			break
		}
		s := r[0]
		if s < cursor {
			s = cursor
		}
		e := r[1]
		if e > winEnd {
			e = winEnd
		}
		if s > cursor {
			segs = append(segs, SnippetSegment{Text: cleanSnippetText(text[cursor:s])})
		}
		if e > s {
			segs = append(segs, SnippetSegment{Text: cleanSnippetText(text[s:e]), Highlight: true})
		}
		cursor = e
	}
	if cursor < winEnd {
		segs = append(segs, SnippetSegment{Text: cleanSnippetText(text[cursor:winEnd])})
	}
	if winEnd < len(text) {
		segs = append(segs, SnippetSegment{Text: "…"})
	}
	return segs
}

func clampUTF8(s string, start, end int) string {
	if start < 0 {
		start = 0
	}
	if end >= len(s) {
		return s[start:]
	}
	for end > start && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[start:end]
}

func cleanSnippetText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	return s
}

func matchesStatus(d *indexedDoc, statusFilter string) bool {
	if statusFilter == "" || statusFilter == "all" {
		return true
	}
	if statusFilter == "issues" {
		return d.issueCount > 0
	}
	return strings.ToLower(string(d.displayStatus)) == statusFilter
}

func matchesAxes(trialAxes, filters map[string]string) bool {
	for k, v := range filters {
		if strings.TrimSpace(v) == "" {
			continue
		}
		if trialAxes[k] != v {
			return false
		}
	}
	return true
}

func toSet(items []string) map[string]bool {
	if len(items) == 0 {
		return nil
	}
	m := make(map[string]bool, len(items))
	for _, x := range items {
		if x != "" {
			m[x] = true
		}
	}
	return m
}

func toLowerSet(items []string) map[string]bool {
	if len(items) == 0 {
		return nil
	}
	m := make(map[string]bool, len(items))
	for _, x := range items {
		if s := strings.ToLower(strings.TrimSpace(x)); s != "" {
			m[s] = true
		}
	}
	return m
}

func sortFacets(counts map[string]int) []FacetCount {
	out := make([]FacetCount, 0, len(counts))
	for k, c := range counts {
		out = append(out, FacetCount{Key: k, Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func buildAxisInventory(valSets map[string]map[string]bool) ([]string, map[string][]string) {
	preferred := []string{"model", "harness", "benchmark", "net_profile", "net_policy", "sandbox"}
	prefIdx := map[string]int{}
	for i, k := range preferred {
		prefIdx[k] = i
	}
	axes := make([]string, 0, len(valSets))
	for k := range valSets {
		axes = append(axes, k)
	}
	sort.Slice(axes, func(i, j int) bool {
		pi, oki := prefIdx[axes[i]]
		pj, okj := prefIdx[axes[j]]
		if oki && okj {
			return pi < pj
		}
		if oki {
			return true
		}
		if okj {
			return false
		}
		return axes[i] < axes[j]
	})
	vals := make(map[string][]string, len(axes))
	for _, ax := range axes {
		list := make([]string, 0, len(valSets[ax]))
		for v := range valSets[ax] {
			list = append(list, v)
		}
		sort.Strings(list)
		vals[ax] = list
	}
	return axes, vals
}

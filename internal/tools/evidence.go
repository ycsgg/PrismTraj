package tools

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/prismtraj/prismtraj/internal/index"
	"github.com/prismtraj/prismtraj/internal/ir"
)

// EvidenceKind identifies the target granularity of a canonical ev: anchor.
type EvidenceKind string

const (
	EvidenceMessage EvidenceKind = "message" // ev:<trial_id>@[<conv_id>:]<msg_ref>
	EvidenceBlock   EvidenceKind = "block"   // ev:<trial_id>@[<conv_id>:]<msg_ref>#b<idx>
	EvidenceRange   EvidenceKind = "range"   // ev:<trial_id>@[<conv_id>:]<msg_ref_start>..<msg_ref_end>
	EvidenceDiff    EvidenceKind = "diff"    // ev:<trial_id>@diff:<path>
	EvidenceStep    EvidenceKind = "step"    // ev:<trial_id>@step:<step_index>
	EvidenceTurn    EvidenceKind = "turn"    // ev:<trial_id>@turn:<turn>
	EvidenceTool    EvidenceKind = "tool"    // ev:<trial_id>@tool:<tool_name>
	EvidenceTrial   EvidenceKind = "trial"   // ev:<trial_id>
)

// ParsedRef is the structured representation of an ev: URI.
type ParsedRef struct {
	Raw        string       `json:"raw"`
	Kind       EvidenceKind `json:"kind"`
	TrialID    string       `json:"trial_id"`
	ConvID     string       `json:"conv_id,omitempty"`
	MsgRef     string       `json:"msg_ref,omitempty"`
	EndMsgRef  string       `json:"end_msg_ref,omitempty"`
	BlockIndex *int         `json:"block_index,omitempty"`
	Path       string       `json:"path,omitempty"`
	StepIndex  *int         `json:"step_index,omitempty"`
	Turn       *int         `json:"turn,omitempty"`
	ToolName   string       `json:"tool_name,omitempty"`
}

// Canonical ref constructors — tools emit these directly so LLMs copy verified anchors verbatim.

func TrialRefURI(trialID string) string {
	return "ev:" + strings.TrimSpace(trialID)
}

// MsgRefURI creates a main-conversation message ref (use ConvMsgRefURI when conv_id is known).
func MsgRefURI(trialID, msgRef string) string {
	return ConvMsgRefURI(trialID, "", msgRef)
}

// ConvMsgRefURI creates an unambiguous conversation-scoped message ref:
// main conv -> ev:<trial>@m/0/5 ; non-main conv -> ev:<trial>@subagent-2:m/0/5.
func ConvMsgRefURI(trialID, convID, msgRef string) string {
	trialID = strings.TrimSpace(trialID)
	convID = strings.TrimSpace(convID)
	msgRef = strings.TrimSpace(msgRef)
	if msgRef == "" {
		return TrialRefURI(trialID)
	}
	if convID == "" || convID == "main" {
		return fmt.Sprintf("ev:%s@%s", trialID, msgRef)
	}
	return fmt.Sprintf("ev:%s@%s:%s", trialID, convID, msgRef)
}

func BlockRefURI(trialID, msgRef string, blockIdx int) string {
	return ConvBlockRefURI(trialID, "", msgRef, blockIdx)
}

func ConvBlockRefURI(trialID, convID, msgRef string, blockIdx int) string {
	return fmt.Sprintf("%s#b%d", ConvMsgRefURI(trialID, convID, msgRef), blockIdx)
}

func ConvRangeRefURI(trialID, convID, startMsgRef, endMsgRef string) string {
	trialID = strings.TrimSpace(trialID)
	convID = strings.TrimSpace(convID)
	startMsgRef = strings.TrimSpace(startMsgRef)
	endMsgRef = strings.TrimSpace(endMsgRef)
	if convID == "" || convID == "main" {
		return fmt.Sprintf("ev:%s@%s..%s", trialID, startMsgRef, endMsgRef)
	}
	return fmt.Sprintf("ev:%s@%s:%s..%s", trialID, convID, startMsgRef, endMsgRef)
}

func DiffRefURI(trialID, filePath string) string {
	return fmt.Sprintf("ev:%s@diff:%s", strings.TrimSpace(trialID), strings.TrimSpace(filePath))
}

func StepRefURI(trialID string, stepIdx int) string {
	return fmt.Sprintf("ev:%s@step:%d", strings.TrimSpace(trialID), stepIdx)
}

func TurnRefURI(trialID string, turn int) string {
	return fmt.Sprintf("ev:%s@turn:%d", strings.TrimSpace(trialID), turn)
}

func ToolRefURI(trialID, toolName string) string {
	return fmt.Sprintf("ev:%s@tool:%s", strings.TrimSpace(trialID), strings.TrimSpace(toolName))
}

// ParseRef parses a canonical ev: citation URI into a ParsedRef.
// Supports both main-conv short form (ev:<trial>@m/0/5) and explicit conv-scoped form
// (ev:<trial>@<conv_id>:m/0/5, ev:<trial>@<conv_id>:m/0/5#b1, ev:<trial>@<conv_id>:m/0/1..m/0/5).
func ParseRef(raw string) (*ParsedRef, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "prismtraj://")
	if !strings.HasPrefix(s, "ev:") {
		return nil, fmt.Errorf("citation must start with 'ev:', got %q", raw)
	}
	body := strings.TrimPrefix(s, "ev:")
	if body == "" {
		return nil, fmt.Errorf("empty evidence ref")
	}

	atIdx := strings.IndexByte(body, '@')
	if atIdx < 0 {
		return &ParsedRef{
			Raw:     "ev:" + body,
			Kind:    EvidenceTrial,
			TrialID: body,
		}, nil
	}

	trialID := strings.TrimSpace(body[:atIdx])
	target := strings.TrimSpace(body[atIdx+1:])
	if trialID == "" || target == "" {
		return nil, fmt.Errorf("invalid evidence ref %q: missing trial_id or target", raw)
	}

	pr := &ParsedRef{
		Raw:     "ev:" + trialID + "@" + target,
		TrialID: trialID,
	}

	// Typed prefixes (diff:, step:, turn:, tool:) take precedence over conv_id:msg_ref.
	switch {
	case strings.HasPrefix(target, "diff:"):
		p := strings.TrimPrefix(target, "diff:")
		if p == "" {
			return nil, fmt.Errorf("empty diff path in %q", raw)
		}
		pr.Kind = EvidenceDiff
		pr.Path = p
		return pr, nil

	case strings.HasPrefix(target, "step:"):
		n, err := strconv.Atoi(strings.TrimPrefix(target, "step:"))
		if err != nil || n < 0 {
			return nil, fmt.Errorf("invalid step index in %q", raw)
		}
		pr.Kind = EvidenceStep
		pr.StepIndex = &n
		return pr, nil

	case strings.HasPrefix(target, "turn:"):
		n, err := strconv.Atoi(strings.TrimPrefix(target, "turn:"))
		if err != nil || n < 0 {
			return nil, fmt.Errorf("invalid turn number in %q", raw)
		}
		pr.Kind = EvidenceTurn
		pr.Turn = &n
		return pr, nil

	case strings.HasPrefix(target, "tool:"):
		name := strings.TrimPrefix(target, "tool:")
		if name == "" {
			return nil, fmt.Errorf("empty tool name in %q", raw)
		}
		pr.Kind = EvidenceTool
		pr.ToolName = name
		return pr, nil
	}

	// Optional conversation namespace prefix: <conv_id>:<msg_target> (e.g. subagent-4:m/0/17#b1)
	if colonIdx := strings.IndexByte(target, ':'); colonIdx > 0 {
		prefix := strings.TrimSpace(target[:colonIdx])
		rest := strings.TrimSpace(target[colonIdx+1:])
		if prefix != "" && rest != "" {
			pr.ConvID = prefix
			target = rest
		}
	}

	switch {
	case strings.Contains(target, ".."):
		parts := strings.SplitN(target, "..", 2)
		if parts[0] == "" || parts[1] == "" {
			return nil, fmt.Errorf("invalid message range in %q", raw)
		}
		pr.Kind = EvidenceRange
		pr.MsgRef = parts[0]
		pr.EndMsgRef = parts[1]
		return pr, nil

	case strings.Contains(target, "#b"):
		parts := strings.SplitN(target, "#b", 2)
		idx, err := strconv.Atoi(parts[1])
		if err != nil || idx < 0 || parts[0] == "" {
			return nil, fmt.Errorf("invalid block ref in %q", raw)
		}
		pr.Kind = EvidenceBlock
		pr.MsgRef = parts[0]
		pr.BlockIndex = &idx
		return pr, nil

	default:
		pr.Kind = EvidenceMessage
		pr.MsgRef = target
		return pr, nil
	}
}

// CitationCheckInput is one item to verify deterministically against live IR.
type CitationCheckInput struct {
	Ref   string `json:"ref"`
	Label string `json:"label,omitempty"`
	Quote string `json:"quote,omitempty"`
}

// CitationVerification reports the deterministic verification result for one citation.
type CitationVerification struct {
	Ref          string       `json:"ref"`
	Label        string       `json:"label,omitempty"`
	Kind         EvidenceKind `json:"kind,omitempty"`
	ConvID       string       `json:"conv_id,omitempty"`
	Valid        bool         `json:"valid"`
	Reason       string       `json:"reason,omitempty"`
	QuoteChecked bool         `json:"quote_checked,omitempty"`
	QuoteMatched bool         `json:"quote_matched,omitempty"`
	WebURL       string       `json:"web_url,omitempty"`
	Preview      string       `json:"preview,omitempty"`
}

var (
	mdEvLinkRe = regexp.MustCompile(`\[([^\]]+)\]\((ev:[^)\s]+)\)`)
	bareEvRe   = regexp.MustCompile(`\bev:[A-Za-z0-9_.\-]+(?:@[A-Za-z0-9_./:#\-]+)?`)
)

// ExtractMarkdownCitations extracts [label](ev:...) links and bare ev:... tokens from markdown text.
func ExtractMarkdownCitations(md string) []CitationCheckInput {
	seen := map[string]bool{}
	var out []CitationCheckInput

	for _, m := range mdEvLinkRe.FindAllStringSubmatch(md, -1) {
		label, ref := strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
		key := ref + "|" + label
		if !seen[key] {
			seen[key] = true
			out = append(out, CitationCheckInput{Ref: ref, Label: label})
		}
	}
	stripped := mdEvLinkRe.ReplaceAllString(md, " ")
	for _, ref := range bareEvRe.FindAllString(stripped, -1) {
		ref = strings.TrimRight(ref, ".,;:!?)`]")
		if !seen[ref+"|"] {
			seen[ref+"|"] = true
			out = append(out, CitationCheckInput{Ref: ref})
		}
	}
	return out
}

// VerifyCitation validates a single citation against the mounted index.Manager.
func VerifyCitation(mgr *index.Manager, input CitationCheckInput) CitationVerification {
	res := CitationVerification{
		Ref:   strings.TrimSpace(input.Ref),
		Label: strings.TrimSpace(input.Label),
	}
	parsed, err := ParseRef(res.Ref)
	if err != nil {
		res.Reason = err.Error()
		return res
	}
	res.Kind = parsed.Kind

	rec, ok := mgr.GetTrial(parsed.TrialID)
	if !ok || rec == nil || rec.IR == nil {
		res.Reason = fmt.Sprintf("trial %q not found in mounted datasets", parsed.TrialID)
		return res
	}
	dsID := rec.IR.Summary.DatasetID

	switch parsed.Kind {
	case EvidenceTrial:
		res.Valid = true
		res.WebURL = buildWebURL(dsID, parsed.TrialID, "", "", "trace")
		res.Preview = fmt.Sprintf("%s (%s, %d turns)", rec.IR.Summary.Name, rec.IR.Summary.DisplayStatus, rec.IR.Summary.Metrics.Turns)
		return res

	case EvidenceMessage:
		conv, msg := findMessageByConvAndRef(rec.IR, parsed.ConvID, parsed.MsgRef)
		if msg == nil {
			if parsed.ConvID != "" {
				res.Reason = fmt.Sprintf("msg_ref %q not found in conversation %q of trial %q", parsed.MsgRef, parsed.ConvID, parsed.TrialID)
			} else {
				res.Reason = fmt.Sprintf("msg_ref %q not found in trial %q", parsed.MsgRef, parsed.TrialID)
			}
			return res
		}
		res.Valid = true
		res.ConvID = conv.ID
		res.WebURL = buildWebURL(dsID, parsed.TrialID, conv.ID, msg.Ref, "trace")
		res.Preview = summarizeMessageOneLine(*msg, 120)
		checkQuote(&res, input.Quote, fullMessageText(*msg))
		return res

	case EvidenceBlock:
		conv, msg := findMessageByConvAndRef(rec.IR, parsed.ConvID, parsed.MsgRef)
		if msg == nil {
			if parsed.ConvID != "" {
				res.Reason = fmt.Sprintf("msg_ref %q not found in conversation %q of trial %q", parsed.MsgRef, parsed.ConvID, parsed.TrialID)
			} else {
				res.Reason = fmt.Sprintf("msg_ref %q not found in trial %q", parsed.MsgRef, parsed.TrialID)
			}
			return res
		}
		idx := *parsed.BlockIndex
		if idx < 0 || idx >= len(msg.Blocks) {
			res.Reason = fmt.Sprintf("block index b%d out of range (message %s has %d blocks)", idx, parsed.MsgRef, len(msg.Blocks))
			return res
		}
		res.Valid = true
		res.ConvID = conv.ID
		res.WebURL = buildWebURL(dsID, parsed.TrialID, conv.ID, msg.Ref, "trace")
		b := msg.Blocks[idx]
		res.Preview = fmt.Sprintf("[%s%s] %s", b.Type, formatOptionalTool(b.ToolName), ClipHead(blockPlainText(b), 120))
		checkQuote(&res, input.Quote, blockPlainText(b))
		return res

	case EvidenceRange:
		convA, msgA := findMessageByConvAndRef(rec.IR, parsed.ConvID, parsed.MsgRef)
		if msgA == nil {
			res.Reason = fmt.Sprintf("start msg_ref %q not found in trial %q", parsed.MsgRef, parsed.TrialID)
			return res
		}
		_, msgB := findMessageByConvAndRef(rec.IR, convA.ID, parsed.EndMsgRef)
		if msgB == nil {
			res.Reason = fmt.Sprintf("end msg_ref %q not found in conversation %q of trial %q", parsed.EndMsgRef, convA.ID, parsed.TrialID)
			return res
		}
		res.Valid = true
		res.ConvID = convA.ID
		res.WebURL = buildWebURL(dsID, parsed.TrialID, convA.ID, msgA.Ref, "trace")
		res.Preview = fmt.Sprintf("%s:%s → %s (%s .. %s)", convA.ID, msgA.Ref, msgB.Ref, msgA.Role, msgB.Role)
		if strings.TrimSpace(input.Quote) != "" {
			combined := collectRangeText(convA, parsed.MsgRef, parsed.EndMsgRef)
			checkQuote(&res, input.Quote, combined)
		}
		return res

	case EvidenceDiff:
		ch, ok := mgr.GetChanges(parsed.TrialID)
		if !ok || ch == nil {
			res.Reason = "changes report unavailable"
			return res
		}
		for _, f := range ch.Files {
			if f.Path == parsed.Path || strings.HasSuffix(f.Path, "/"+parsed.Path) {
				res.Valid = true
				res.WebURL = buildWebURL(dsID, parsed.TrialID, "", f.LastMsgRef, "changes")
				res.Preview = fmt.Sprintf("%s (%s, +%d/-%d, %d edits)", f.Path, f.Status, f.Additions, f.Deletions, f.EditCount)
				checkQuote(&res, input.Quote, f.FinalPatch+"\n"+f.FinalContent)
				return res
			}
		}
		res.Reason = fmt.Sprintf("file %q not found in trial changes", parsed.Path)
		return res

	case EvidenceStep:
		ch, ok := mgr.GetChanges(parsed.TrialID)
		if !ok || ch == nil {
			res.Reason = "changes report unavailable"
			return res
		}
		idx := *parsed.StepIndex
		for _, st := range ch.Steps {
			if st.StepIndex == idx {
				res.Valid = true
				res.ConvID = st.ConvID
				res.WebURL = buildWebURL(dsID, parsed.TrialID, st.ConvID, st.MsgRef, "changes")
				res.Preview = fmt.Sprintf("step %d: %s %s (+%d/-%d)", st.StepIndex, st.Op, st.Path, st.StepAdditions, st.StepDeletions)
				checkQuote(&res, input.Quote, st.StepPatch)
				return res
			}
		}
		res.Reason = fmt.Sprintf("change step %d not found (total steps: %d)", idx, ch.TotalSteps)
		return res

	case EvidenceTurn:
		turn := *parsed.Turn
		for _, c := range rec.IR.Conversations {
			for _, seg := range c.Segments {
				for _, m := range seg.Messages {
					if m.Turn == turn && m.Role == "assistant" {
						res.Valid = true
						res.ConvID = c.ID
						res.WebURL = buildWebURL(dsID, parsed.TrialID, c.ID, m.Ref, "timeline")
						res.Preview = summarizeMessageOneLine(m, 120)
						checkQuote(&res, input.Quote, fullMessageText(m))
						return res
					}
				}
			}
		}
		res.Reason = fmt.Sprintf("turn %d not found in trial %q", turn, parsed.TrialID)
		return res

	case EvidenceTool:
		for _, ts := range rec.IR.ToolStats {
			if strings.EqualFold(ts.Name, parsed.ToolName) {
				firstRef := ""
				if len(ts.MsgRefs) > 0 {
					firstRef = ts.MsgRefs[0]
				}
				res.Valid = true
				res.WebURL = buildWebURL(dsID, parsed.TrialID, "", firstRef, "funnel")
				res.Preview = fmt.Sprintf("tool %s: %d calls, %d errors, avg %.0fms", ts.Name, ts.Calls, ts.Errors, ts.AvgMS)
				return res
			}
		}
		res.Reason = fmt.Sprintf("tool %q not recorded in trial %q", parsed.ToolName, parsed.TrialID)
		return res
	}

	res.Reason = "unsupported citation kind"
	return res
}

func checkQuote(res *CitationVerification, quote, haystack string) {
	q := strings.TrimSpace(quote)
	if q == "" {
		return
	}
	res.QuoteChecked = true
	normQ := strings.Join(strings.Fields(strings.ToLower(q)), " ")
	normH := strings.Join(strings.Fields(strings.ToLower(haystack)), " ")
	if normQ != "" && strings.Contains(normH, normQ) {
		res.QuoteMatched = true
	} else {
		res.QuoteMatched = false
		res.Reason = "anchor exists, but quoted text was not found verbatim in target content"
	}
}

func buildWebURL(dsID, trialID, convID, msgRef, tab string) string {
	v := url.Values{}
	if dsID != "" {
		v.Set("ds", dsID)
	}
	if trialID != "" {
		v.Set("trial", trialID)
	}
	if convID != "" && convID != "main" {
		v.Set("conv", convID)
	}
	if msgRef != "" {
		v.Set("at", msgRef)
	}
	if tab != "" && tab != "trace" {
		v.Set("tab", tab)
	}
	return "/?" + v.Encode()
}

// findMessageByConvAndRef resolves msgRef inside convID if specified; when convID is empty,
// it checks the main conversation first to prevent accidental collisions with subagents, then falls back.
func findMessageByConvAndRef(trialIR *ir.TrialIR, convID, msgRef string) (*ir.Conversation, *ir.Message) {
	if trialIR == nil {
		return nil, nil
	}
	convID = strings.TrimSpace(convID)
	if convID != "" {
		for i := range trialIR.Conversations {
			c := &trialIR.Conversations[i]
			if c.ID != convID {
				continue
			}
			for j := range c.Segments {
				seg := &c.Segments[j]
				for k := range seg.Messages {
					if seg.Messages[k].Ref == msgRef {
						return c, &seg.Messages[k]
					}
				}
			}
			return nil, nil
		}
		return nil, nil
	}
	// Prefer main conversation first when convID is omitted.
	for i := range trialIR.Conversations {
		c := &trialIR.Conversations[i]
		if !c.IsMain {
			continue
		}
		for j := range c.Segments {
			seg := &c.Segments[j]
			for k := range seg.Messages {
				if seg.Messages[k].Ref == msgRef {
					return c, &seg.Messages[k]
				}
			}
		}
	}
	// Fallback to any conversation if not in main.
	for i := range trialIR.Conversations {
		c := &trialIR.Conversations[i]
		if c.IsMain {
			continue
		}
		for j := range c.Segments {
			seg := &c.Segments[j]
			for k := range seg.Messages {
				if seg.Messages[k].Ref == msgRef {
					return c, &seg.Messages[k]
				}
			}
		}
	}
	return nil, nil
}

func collectRangeText(conv *ir.Conversation, startRef, endRef string) string {
	if conv == nil {
		return ""
	}
	var sb strings.Builder
	inside := false
	for _, seg := range conv.Segments {
		for _, m := range seg.Messages {
			if m.Ref == startRef {
				inside = true
			}
			if inside {
				sb.WriteString(fullMessageText(m))
				sb.WriteByte('\n')
			}
			if m.Ref == endRef && inside {
				return sb.String()
			}
		}
	}
	return sb.String()
}

func formatOptionalTool(name string) string {
	if name == "" {
		return ""
	}
	return ":" + name
}

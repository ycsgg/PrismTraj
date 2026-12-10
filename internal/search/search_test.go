package search

import (
	"strings"
	"testing"

	"github.com/prismtraj/prismtraj/internal/ir"
)

func makeSearchFixtureTrials() []*ir.TrialRecord {
	exitErr := 1
	passedTrue := true
	passedFalse := false
	return []*ir.TrialRecord{
		{
			IR: &ir.TrialIR{
				Summary: ir.TrialSummary{
					ID:            "t_pass_claude",
					DatasetID:     "ds_1",
					JobID:         "job_1",
					TaskID:        "swe-tx",
					Name:          "swe-tx / claude-code",
					DisplayStatus: ir.StatusPassed,
					Passed:        &passedTrue,
					IssueCount:    0,
					Axes: map[string]string{
						"model":       "gpt-4.1",
						"harness":     "claude-code",
						"benchmark":   "swe-tx",
						"net_profile": "full-audit",
					},
				},
				Conversations: []ir.Conversation{
					{
						ID:     "main",
						Title:  "Main Conversation",
						IsMain: true,
						Segments: []ir.Segment{
							{
								Index: 0,
								Messages: []ir.Message{
									{
										Ref:    "m/0/0",
										ConvID: "main",
										Turn:   1,
										Seq:    1,
										Role:   "assistant",
										Blocks: []ir.ContentBlock{
											{Type: "thinking", Text: "需要检查事务引擎的 deadlock 处理逻辑"},
											{Type: "tool_use", ToolName: "Bash", ToolInput: map[string]any{"command": "go test ./tx_engine/..."}},
										},
									},
									{
										Ref:    "m/0/1",
										ConvID: "main",
										Turn:   1,
										Seq:    2,
										Role:   "tool",
										Blocks: []ir.ContentBlock{
											{Type: "tool_result", ToolName: "Bash", Content: "PASS\nok github.com/demo/tx_engine 0.42s", IsError: false},
										},
										LinkedSpans: []ir.LinkedSpan{
											{
												Stream:     "net",
												Seq:        10,
												Method:     "GET",
												Domain:     "proxy.golang.org",
												URL:        "https://proxy.golang.org/sumdb",
												Action:     "allowed",
												DurationMS: 45,
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
		{
			IR: &ir.TrialIR{
				Summary: ir.TrialSummary{
					ID:            "t_fail_codex",
					DatasetID:     "ds_1",
					JobID:         "job_1",
					TaskID:        "swe-tx",
					Name:          "swe-tx / codex-cli",
					DisplayStatus: ir.StatusFailed,
					Passed:        &passedFalse,
					IssueCount:    2,
					Axes: map[string]string{
						"model":       "gpt-4.1",
						"harness":     "codex-cli",
						"benchmark":   "swe-tx",
						"net_profile": "offline",
					},
				},
				Outcome: ir.Outcome{
					DisplayStatus: ir.StatusFailed,
					Reward: &ir.Reward{
						Passed:         false,
						Score:          0.0,
						VerifierOutput: "FAIL TestDeadlockRecovery: ECONNREFUSED 127.0.0.1:5432",
					},
				},
				Conversations: []ir.Conversation{
					{
						ID:     "main",
						Title:  "Main Conversation",
						IsMain: true,
						Segments: []ir.Segment{
							{
								Index: 0,
								Messages: []ir.Message{
									{
										Ref:    "m/0/0",
										ConvID: "main",
										Turn:   2,
										Seq:    5,
										Role:   "tool",
										Blocks: []ir.ContentBlock{
											{Type: "tool_result", ToolName: "exec_command", Content: "Error: ECONNREFUSED when connecting to postgres", IsError: true},
										},
										LinkedSpans: []ir.LinkedSpan{
											{
												Stream:        "tool",
												Seq:           11,
												Pod:           "sandbox-1",
												Cmd:           "pytest",
												ExitCode:      &exitErr,
												StderrPreview: "AssertionError: deadlock retry failed",
											},
											{
												Stream:     "net",
												Seq:        12,
												Method:     "GET",
												Domain:     "pypi.org",
												URL:        "https://pypi.org/simple/requests/",
												Action:     "domain_blocked",
												DurationMS: 5,
											},
										},
									},
								},
							},
						},
					},
				},
				Diagnostics: []ir.Diagnostic{
					{
						ID:       "diag_1",
						Severity: "error",
						Category: "net_blocked",
						RuleID:   "NET_BLOCKED",
						Title:    "Blocked outbound request to pypi.org",
						Summary:  "NetDock denied access to pypi.org in offline profile",
						MsgRef:   "m/0/0",
						ConvID:   "main",
					},
				},
			},
		},
	}
}

func TestSearchFullTextAndCJK(t *testing.T) {
	eng := NewEngine()
	for _, rec := range makeSearchFixtureTrials() {
		eng.IndexTrial(rec)
	}

	// 1. CJK substring search
	res, err := eng.Search(SearchRequest{Query: "事务引擎"})
	if err != nil {
		t.Fatalf("CJK search failed: %v", err)
	}
	if res.TotalHits != 1 || res.Hits[0].TrialID != "t_pass_claude" || res.Hits[0].BlockType != "thinking" {
		t.Fatalf("unexpected CJK search result: %+v", res)
	}
	hasHighlight := false
	for _, seg := range res.Hits[0].Segments {
		if seg.Highlight && seg.Text == "事务引擎" {
			hasHighlight = true
		}
	}
	if !hasHighlight {
		t.Fatalf("expected highlighted CJK segment, got %+v", res.Hits[0].Segments)
	}

	// 2. Multi-term AND search across tool_result + verifier
	res, err = eng.Search(SearchRequest{Query: "ECONNREFUSED"})
	if err != nil {
		t.Fatalf("ECONNREFUSED search failed: %v", err)
	}
	if res.TotalHits != 2 || res.TotalTrialsMatched != 1 {
		t.Fatalf("expected 2 hits in 1 trial, got hits=%d trials=%d", res.TotalHits, res.TotalTrialsMatched)
	}

	// 3. Quoted exact phrase
	res, err = eng.Search(SearchRequest{Query: `"deadlock retry"`})
	if err != nil {
		t.Fatalf("quoted phrase search failed: %v", err)
	}
	if res.TotalHits != 1 || res.Hits[0].BlockType != "tool_span" {
		t.Fatalf("expected 1 tool_span hit, got %+v", res.Hits)
	}

	// 4. Filter-only query (only_errors + empty query)
	res, err = eng.Search(SearchRequest{OnlyErrors: true})
	if err != nil {
		t.Fatalf("only_errors search failed: %v", err)
	}
	if res.TotalHits == 0 {
		t.Fatalf("expected error hits, got 0")
	}
	for _, h := range res.Hits {
		if !h.IsError {
			t.Fatalf("expected only error hits, got non-error %+v", h)
		}
	}

	// 5. Regex search
	res, err = eng.Search(SearchRequest{Query: `127\.0\.0\.1:\d+`, Regex: true})
	if err != nil {
		t.Fatalf("regex search failed: %v", err)
	}
	if res.TotalHits != 1 || res.Hits[0].BlockType != "verifier" {
		t.Fatalf("expected 1 verifier hit, got %+v", res.Hits)
	}

	// 6. Invalid regex returns error
	if _, err := eng.Search(SearchRequest{Query: `[unclosed`, Regex: true}); err == nil {
		t.Fatalf("expected error on invalid regex")
	}

	// 7. Structured axis & tool filters
	res, err = eng.Search(SearchRequest{
		Axes:       map[string]string{"harness": "codex-cli"},
		BlockTypes: []string{"net"},
	})
	if err != nil {
		t.Fatalf("structured filter failed: %v", err)
	}
	if res.TotalHits != 1 || res.Hits[0].Domain != "pypi.org" {
		t.Fatalf("expected 1 net hit for pypi.org, got %+v", res.Hits)
	}

	// 8. RemoveTrial removes from index cleanly
	eng.RemoveTrial("t_fail_codex")
	res, err = eng.Search(SearchRequest{Query: "ECONNREFUSED"})
	if err != nil {
		t.Fatalf("post-remove search failed: %v", err)
	}
	if res.TotalHits != 0 {
		t.Fatalf("expected 0 hits after RemoveTrial, got %d", res.TotalHits)
	}
	if strings.Join(res.AvailableTools, ",") != "Bash,netdock" {
		t.Fatalf("unexpected remaining tools: %v", res.AvailableTools)
	}
}

func TestSearchPackedASCII3GramAndCJKAndSignatureExclusion(t *testing.T) {
	eng := NewEngine()
	rec := &ir.TrialRecord{
		IR: &ir.TrialIR{
			Summary: ir.TrialSummary{
				ID:            "t_ascii_cjk",
				DatasetID:     "ds_1",
				JobID:         "job_1",
				TaskID:        "task_1",
				Name:          "mixed-test",
				DisplayStatus: ir.StatusPassed,
			},
			Conversations: []ir.Conversation{
				{
					ID:     "main",
					Title:  "Main Conversation",
					IsMain: true,
					Segments: []ir.Segment{
						{
							Index: 0,
							Messages: []ir.Message{
								{
									Ref:    "m/0/0",
									ConvID: "main",
									Turn:   1,
									Seq:    1,
									Role:   "assistant",
									Blocks: []ir.ContentBlock{
										{
											Type:      "thinking",
											Text:      "检查 HTTP2_FRAME 处理器和 内存泄漏 问题",
											Signature: "SECRET_CRYPTO_SIGNATURE_XYZ987654",
										},
										{
											Type:      "tool_use",
											ToolName:  "Bash",
											ToolInput: map[string]any{"command": "grep -rn 'ab' ./src/tx_pool.go"},
										},
									},
								},
								{
									Ref:    "m/0/1",
									ConvID: "main",
									Turn:   1,
									Seq:    2,
									Role:   "tool",
									Blocks: []ir.ContentBlock{
										{
											Type:     "tool_result",
											ToolName: "Bash",
											Content:  "src/tx_pool.go:42: func AcquireSlot() error",
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	eng.IndexTrial(rec)

	// Verify ASCII 3-grams are stored in asciiPostings and CJK tokens in postings.
	eng.mu.RLock()
	asciiCount := len(eng.asciiPostings)
	cjkCount := len(eng.postings)
	eng.mu.RUnlock()
	if asciiCount == 0 {
		t.Fatalf("expected non-empty asciiPostings")
	}
	if cjkCount == 0 {
		t.Fatalf("expected non-empty CJK postings")
	}

	// 1. Mixed ASCII + CJK query
	res, err := eng.Search(SearchRequest{Query: "http2_frame 内存泄漏"})
	if err != nil {
		t.Fatalf("mixed search failed: %v", err)
	}
	if res.TotalHits != 1 || res.Hits[0].BlockType != "thinking" {
		t.Fatalf("expected 1 thinking hit for mixed ASCII+CJK query, got %+v", res.Hits)
	}

	// 2. Short 2-char ASCII term (< 3 chars) still matches via fallback scan
	res, err = eng.Search(SearchRequest{Query: "ab"})
	if err != nil {
		t.Fatalf("short ASCII search failed: %v", err)
	}
	if res.TotalHits != 1 || res.Hits[0].BlockType != "tool_use" {
		t.Fatalf("expected 1 tool_use hit for 2-char query 'ab', got %+v", res.Hits)
	}

	// 3. Tool input indexed cleanly even when ToolInputRaw is omitted
	res, err = eng.Search(SearchRequest{Query: "tx_pool.go"})
	if err != nil {
		t.Fatalf("tool_use search failed: %v", err)
	}
	if res.TotalHits != 2 {
		t.Fatalf("expected 2 hits (tool_use + tool_result) for tx_pool.go, got %d", res.TotalHits)
	}

	// 4. Case-sensitive ASCII search
	res, err = eng.Search(SearchRequest{Query: "AcquireSlot", CaseSensitive: true})
	if err != nil || res.TotalHits != 1 {
		t.Fatalf("expected 1 case-sensitive hit for AcquireSlot, got err=%v hits=%d", err, res.TotalHits)
	}
	res, err = eng.Search(SearchRequest{Query: "acquireslot", CaseSensitive: true})
	if err != nil || res.TotalHits != 0 {
		t.Fatalf("expected 0 case-sensitive hits for lowercase acquireslot, got err=%v hits=%d", err, res.TotalHits)
	}

	// 5. Thinking cryptographic Signature MUST NOT be indexed
	res, err = eng.Search(SearchRequest{Query: "SECRET_CRYPTO_SIGNATURE_XYZ987654"})
	if err != nil {
		t.Fatalf("signature search failed: %v", err)
	}
	if res.TotalHits != 0 {
		t.Fatalf("expected thinking Signature NOT to be indexed, got %d hits", res.TotalHits)
	}

	// 6. RemoveTrial cleans both asciiPostings and postings completely
	eng.RemoveTrial("t_ascii_cjk")
	eng.mu.RLock()
	remASCII := len(eng.asciiPostings)
	remCJK := len(eng.postings)
	eng.mu.RUnlock()
	if remASCII != 0 || remCJK != 0 {
		t.Fatalf("expected empty postings after RemoveTrial, got ascii=%d cjk=%d", remASCII, remCJK)
	}
}

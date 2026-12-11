package adapter

import (
	"crypto/sha256"
	"strings"
)

// pbTrieNode is one immutable node in the per-trial request message Prefix Trie.
// Keeping the full trie instead of overwriting a single linear tip lets PrismTraj
// deterministically separate concurrent Hot-Fork branches and identical-prompt parallel
// workers from genuine linear context compaction.
type pbTrieNode struct {
	parent       int32
	depth        int
	hash         [32]byte
	children     map[[32]byte]int32
	maxEventIdx  int
	firstConvIdx int
	firstMsgRef  string
}

type pbPrefixTrie struct {
	nodes []pbTrieNode
}

func newPBPrefixTrie() *pbPrefixTrie {
	return &pbPrefixTrie{
		nodes: []pbTrieNode{{
			parent:       -1,
			depth:        0,
			maxEventIdx:  -1,
			firstConvIdx: -1,
		}},
	}
}

func (t *pbPrefixTrie) walkUp(node int32, targetDepth int) int32 {
	if node < 0 || int(node) >= len(t.nodes) {
		return 0
	}
	if targetDepth <= 0 {
		return 0
	}
	cur := node
	for cur > 0 && t.nodes[cur].depth > targetDepth {
		cur = t.nodes[cur].parent
	}
	return cur
}

func (t *pbPrefixTrie) appendHashes(startNode int32, hashes [][32]byte) int32 {
	cur := startNode
	if cur < 0 || int(cur) >= len(t.nodes) {
		cur = 0
	}
	for _, h := range hashes {
		n := &t.nodes[cur]
		if n.children == nil {
			n.children = make(map[[32]byte]int32, 2)
		}
		if next, ok := n.children[h]; ok {
			cur = next
			continue
		}
		nextIdx := int32(len(t.nodes))
		n.children[h] = nextIdx
		t.nodes = append(t.nodes, pbTrieNode{
			parent:       cur,
			depth:        n.depth + 1,
			hash:         h,
			maxEventIdx:  -1,
			firstConvIdx: -1,
		})
		cur = nextIdx
	}
	return cur
}

// markReachable updates maxEventIdx on all ancestors of endNode.
// Early-exits as soon as an ancestor already has maxEventIdx >= eventIdx (total O(nodes)).
func (t *pbPrefixTrie) markReachable(endNode int32, eventIdx int) {
	cur := endNode
	for cur >= 0 && int(cur) < len(t.nodes) {
		if t.nodes[cur].maxEventIdx >= eventIdx {
			return
		}
		t.nodes[cur].maxEventIdx = eventIdx
		cur = t.nodes[cur].parent
	}
}

func (t *pbPrefixTrie) isAncestor(ancestor, descendant int32) bool {
	if ancestor < 0 || descendant < 0 || int(ancestor) >= len(t.nodes) || int(descendant) >= len(t.nodes) {
		return false
	}
	ancDepth := t.nodes[ancestor].depth
	if t.nodes[descendant].depth < ancDepth {
		return false
	}
	return t.walkUp(descendant, ancDepth) == ancestor
}

func (t *pbPrefixTrie) lca(a, b int32) int32 {
	if a <= 0 || b <= 0 || int(a) >= len(t.nodes) || int(b) >= len(t.nodes) {
		return 0
	}
	da, db := t.nodes[a].depth, t.nodes[b].depth
	if da > db {
		a = t.walkUp(a, db)
	} else if db > da {
		b = t.walkUp(b, da)
	}
	for a != b && a > 0 && b > 0 {
		a = t.nodes[a].parent
		b = t.nodes[b].parent
	}
	if a == b && a >= 0 {
		return a
	}
	return 0
}

func (t *pbPrefixTrie) claimAnchor(endNode int32, convIdx int, msgRef string) {
	if endNode <= 0 || int(endNode) >= len(t.nodes) {
		return
	}
	if t.nodes[endNode].firstConvIdx < 0 {
		t.nodes[endNode].firstConvIdx = convIdx
		t.nodes[endNode].firstMsgRef = msgRef
	}
}

type pbPreIndexedEvent struct {
	seq                int64
	hasFullRequest     bool
	hasRef             bool
	refSeq             int64
	refCount           int
	deltaMsgs          []any
	endNode            int32
	depth              int
	sysHash            [32]byte
	reqSystem          string
	reqSystemSeq       int64
	deltaToolResultIDs []string
}

// buildPBPrefixIndex executes Pass 1 over llmEvents to construct the exact Prefix Trie,
// compute each request's trie endNode & maxEventIdx lookahead, and extract consumed tool_call_ids.
func buildPBPrefixIndex(llmEvents []pbTraceEvent) (*pbPrefixTrie, []pbPreIndexedEvent) {
	trie := newPBPrefixTrie()
	indexed := make([]pbPreIndexedEvent, len(llmEvents))
	seqToNode := make(map[int64]int32, len(llmEvents))
	systemsBySeq := make(map[int64]string, 16)

	for idx, ev := range llmEvents {
		seq := ev.Seq
		if seq == 0 {
			seq = int64(idx + 1)
		}
		rec := pbPreIndexedEvent{
			seq:            seq,
			hasFullRequest: len(ev.Request) > 0,
		}
		if rec.hasFullRequest {
			if rs, ok := asInt64(ev.Request["system_ref_seq"]); ok {
				rec.reqSystem = systemsBySeq[rs]
				rec.reqSystemSeq = rs
			} else if sys := asString(ev.Request["system"]); sys != "" {
				rec.reqSystem = sys
				rec.reqSystemSeq = seq
				systemsBySeq[seq] = sys
			}
			if rec.reqSystem != "" {
				rec.sysHash = sha256.Sum256([]byte(rec.reqSystem))
			}

			var startNode int32
			if refMap := asMap(ev.Request["messages_prefix_ref"]); refMap != nil {
				rs, okS := asInt64(refMap["seq"])
				rc, okC := asInt64(refMap["count"])
				if okS && okC && rc >= 0 {
					rec.hasRef = true
					rec.refSeq = rs
					rec.refCount = int(rc)
					rec.deltaMsgs = asSlice(ev.Request["messages_delta"])
					if baseNode, ok := seqToNode[rs]; ok {
						startNode = trie.walkUp(baseNode, int(rc))
					}
				}
			} else if fullMsgs := asSlice(ev.Request["messages"]); len(fullMsgs) > 0 {
				rec.deltaMsgs = fullMsgs
			}

			if len(rec.deltaMsgs) > 0 {
				hashes := make([][32]byte, len(rec.deltaMsgs))
				for i, m := range rec.deltaMsgs {
					hashes[i] = hashJSONAny(m)
					rec.deltaToolResultIDs = append(rec.deltaToolResultIDs, extractPBDeltaToolResultIDs(m)...)
				}
				rec.endNode = trie.appendHashes(startNode, hashes)
			} else {
				rec.endNode = startNode
			}
			rec.depth = trie.nodes[rec.endNode].depth
			seqToNode[seq] = rec.endNode
			if rec.endNode > 0 {
				trie.markReachable(rec.endNode, idx)
			}
		}
		indexed[idx] = rec
	}

	return trie, indexed
}

func extractPBDeltaToolResultIDs(rawMsg any) []string {
	mObj := asMap(rawMsg)
	if mObj == nil {
		return nil
	}
	var ids []string
	if cid := firstNonEmpty(asString(mObj["tool_call_id"]), asString(mObj["call_id"])); cid != "" {
		ids = append(ids, cid)
	}
	for _, key := range []string{"parts", "content"} {
		for _, p := range asSlice(mObj[key]) {
			pm := asMap(p)
			if pm == nil {
				continue
			}
			pt := strings.ToLower(asString(pm["type"]))
			if pt == "tool_result" || pt == "function_response" || pm["tool_use_id"] != nil || pm["tool_call_id"] != nil {
				if cid := firstNonEmpty(asString(pm["tool_call_id"]), asString(pm["tool_use_id"]), asString(pm["call_id"])); cid != "" {
					ids = append(ids, cid)
				}
			}
		}
	}
	return ids
}

// isPBCompactionDelta checks whether the leading delta messages carry explicit context compaction / handoff markers.
func isPBCompactionDelta(deltaMsgs []any) bool {
	if len(deltaMsgs) == 0 {
		return false
	}
	first := asMap(deltaMsgs[0])
	if first == nil {
		return false
	}
	txt := strings.ToLower(extractPBMessagePlainText(first))
	if txt == "" {
		return false
	}
	markers := []string{
		"compacted summary",
		"context checkpoint compaction",
		"this session is being continued",
		"=== pinned facts ===",
		"=== compacted middle ===",
		"<summary>",
		"conversation summary",
		"previous conversation was compacted",
		"handoff summary",
	}
	for _, m := range markers {
		if strings.Contains(txt, m) {
			return true
		}
	}
	return false
}

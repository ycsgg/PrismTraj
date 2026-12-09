package replay

import (
	"fmt"
	"strings"
)

type diffOp byte

const (
	opEqual  diffOp = ' '
	opDelete diffOp = '-'
	opInsert diffOp = '+'
)

type diffLine struct {
	op   diffOp
	text string
}

func splitLinesPreserve(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	// If the string ends with a trailing newline, drop the empty element after it
	// so line counts match git diff conventions.
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// computeLineDiff runs Myers O(ND) diff on two line slices, falling back cleanly
// if inputs are enormous to prevent pathological memory usage.
func computeLineDiff(a, b []string) []diffLine {
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil
	}
	if n == 0 {
		out := make([]diffLine, m)
		for i, l := range b {
			out[i] = diffLine{op: opInsert, text: l}
		}
		return out
	}
	if m == 0 {
		out := make([]diffLine, n)
		for i, l := range a {
			out[i] = diffLine{op: opDelete, text: l}
		}
		return out
	}

	// Trim common prefix & suffix for speed.
	prefix := 0
	for prefix < n && prefix < m && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < (n-prefix) && suffix < (m-prefix) && a[n-1-suffix] == b[m-1-suffix] {
		suffix++
	}

	aMid := a[prefix : n-suffix]
	bMid := b[prefix : m-suffix]

	var midDiff []diffLine
	if len(aMid) == 0 && len(bMid) == 0 {
		// identical
	} else if len(aMid)+len(bMid) > 6000 {
		// Large-file safe fallback: replace middle block
		midDiff = make([]diffLine, 0, len(aMid)+len(bMid))
		for _, l := range aMid {
			midDiff = append(midDiff, diffLine{op: opDelete, text: l})
		}
		for _, l := range bMid {
			midDiff = append(midDiff, diffLine{op: opInsert, text: l})
		}
	} else {
		midDiff = myersDiff(aMid, bMid)
	}

	out := make([]diffLine, 0, prefix+len(midDiff)+suffix)
	for i := 0; i < prefix; i++ {
		out = append(out, diffLine{op: opEqual, text: a[i]})
	}
	out = append(out, midDiff...)
	for i := n - suffix; i < n; i++ {
		out = append(out, diffLine{op: opEqual, text: a[i]})
	}
	return out
}

func myersDiff(a, b []string) []diffLine {
	n, m := len(a), len(b)
	maxD := n + m
	offset := maxD
	v := make([]int, 2*maxD+1)
	trace := make([][]int, 0, minInt(maxD+1, 256))

	foundD := -1
	for d := 0; d <= maxD; d++ {
		vCopy := make([]int, len(v))
		copy(vCopy, v)
		trace = append(trace, vCopy)

		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1]
			} else {
				x = v[offset+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[offset+k] = x
			if x >= n && y >= m {
				foundD = d
				break
			}
		}
		if foundD >= 0 {
			break
		}
	}

	if foundD < 0 {
		out := make([]diffLine, 0, n+m)
		for _, l := range a {
			out = append(out, diffLine{op: opDelete, text: l})
		}
		for _, l := range b {
			out = append(out, diffLine{op: opInsert, text: l})
		}
		return out
	}

	// Backtrack
	var rev []diffLine
	x, y := n, m
	for d := foundD; d > 0; d-- {
		prevV := trace[d]
		k := x - y
		var prevK int
		if k == -d || (k != d && prevV[offset+k-1] < prevV[offset+k+1]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := prevV[offset+prevK]
		prevY := prevX - prevK

		for x > prevX && y > prevY {
			rev = append(rev, diffLine{op: opEqual, text: a[x-1]})
			x--
			y--
		}
		if x == prevX {
			rev = append(rev, diffLine{op: opInsert, text: b[y-1]})
			y--
		} else {
			rev = append(rev, diffLine{op: opDelete, text: a[x-1]})
			x--
		}
	}
	for x > 0 && y > 0 {
		rev = append(rev, diffLine{op: opEqual, text: a[x-1]})
		x--
		y--
	}

	// Reverse
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}

// BuildUnifiedPatch creates a git-apply compatible unified diff patch and returns (patch, additions, deletions).
func BuildUnifiedPatch(relPath, before, after string, isCreate, isDelete bool) (string, int, int) {
	aLines := splitLinesPreserve(before)
	bLines := splitLinesPreserve(after)
	ops := computeLineDiff(aLines, bLines)

	var adds, dels int
	for _, dl := range ops {
		switch dl.op {
		case opInsert:
			adds++
		case opDelete:
			dels++
		}
	}
	if adds == 0 && dels == 0 && !isCreate && !isDelete {
		return "", 0, 0
	}

	cleanPath := strings.TrimPrefix(relPath, "/")
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("diff --git a/%s b/%s\n", cleanPath, cleanPath))
	if isCreate {
		sb.WriteString("new file mode 100644\n")
		sb.WriteString("--- /dev/null\n")
		sb.WriteString(fmt.Sprintf("+++ b/%s\n", cleanPath))
	} else if isDelete {
		sb.WriteString("deleted file mode 100644\n")
		sb.WriteString(fmt.Sprintf("--- a/%s\n", cleanPath))
		sb.WriteString("+++ /dev/null\n")
	} else {
		sb.WriteString(fmt.Sprintf("--- a/%s\n", cleanPath))
		sb.WriteString(fmt.Sprintf("+++ b/%s\n", cleanPath))
	}

	const ctxLines = 3
	type hunkRange struct {
		startIdx int
		endIdx   int // exclusive
	}
	var ranges []hunkRange
	for i, dl := range ops {
		if dl.op == opEqual {
			continue
		}
		s := i - ctxLines
		if s < 0 {
			s = 0
		}
		e := i + ctxLines + 1
		if e > len(ops) {
			e = len(ops)
		}
		if len(ranges) > 0 && s <= ranges[len(ranges)-1].endIdx {
			ranges[len(ranges)-1].endIdx = e
		} else {
			ranges = append(ranges, hunkRange{startIdx: s, endIdx: e})
		}
	}

	// Track 1-based line numbers into ops
	oldPos := make([]int, len(ops)+1)
	newPos := make([]int, len(ops)+1)
	oLine, nLine := 1, 1
	for i, dl := range ops {
		oldPos[i] = oLine
		newPos[i] = nLine
		switch dl.op {
		case opEqual:
			oLine++
			nLine++
		case opDelete:
			oLine++
		case opInsert:
			nLine++
		}
	}
	oldPos[len(ops)] = oLine
	newPos[len(ops)] = nLine

	for _, hr := range ranges {
		oStart := oldPos[hr.startIdx]
		nStart := newPos[hr.startIdx]
		oCount := oldPos[hr.endIdx] - oStart
		nCount := newPos[hr.endIdx] - nStart
		if oCount == 0 {
			oStart = 0
		}
		if nCount == 0 {
			nStart = 0
		}
		sb.WriteString(fmt.Sprintf("@@ -%d,%d +%d,%d @@\n", oStart, oCount, nStart, nCount))
		for i := hr.startIdx; i < hr.endIdx; i++ {
			sb.WriteByte(byte(ops[i].op))
			sb.WriteString(ops[i].text)
			sb.WriteByte('\n')
		}
	}

	return sb.String(), adds, dels
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

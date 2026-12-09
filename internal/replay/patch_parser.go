package replay

import (
	"regexp"
	"strings"
)

type patchOpKind string

const (
	patchAdd    patchOpKind = "create"
	patchUpdate patchOpKind = "edit"
	patchDelete patchOpKind = "delete"
)

type patchHunkLine struct {
	op   byte // ' ', '-', '+'
	text string
}

type patchHunk struct {
	header string
	lines  []patchHunkLine
}

type parsedPatchFile struct {
	op         patchOpKind
	path       string
	moveTo     string
	addContent string
	hunks      []patchHunk
}

// ParseApplyPatch parses OpenAI/Codex "*** Begin Patch ... *** End Patch" payloads.
func ParseApplyPatch(patchText string) []parsedPatchFile {
	patchText = strings.ReplaceAll(patchText, "\r\n", "\n")
	lines := strings.Split(patchText, "\n")

	var out []parsedPatchFile
	var cur *parsedPatchFile
	var curHunk *patchHunk
	var addBuf []string

	flush := func() {
		if cur == nil {
			return
		}
		if curHunk != nil && len(curHunk.lines) > 0 {
			cur.hunks = append(cur.hunks, *curHunk)
			curHunk = nil
		}
		if cur.op == patchAdd {
			cur.addContent = strings.Join(addBuf, "\n")
			if cur.addContent != "" {
				cur.addContent += "\n"
			}
			addBuf = nil
		}
		out = append(out, *cur)
		cur = nil
	}

	inPatch := !strings.Contains(patchText, "*** Begin Patch")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "*** Begin Patch" {
			inPatch = true
			continue
		}
		if trimmed == "*** End Patch" {
			flush()
			inPatch = false
			continue
		}
		if !inPatch {
			continue
		}

		if strings.HasPrefix(line, "*** Add File:") {
			flush()
			p := strings.TrimSpace(strings.TrimPrefix(line, "*** Add File:"))
			cur = &parsedPatchFile{op: patchAdd, path: p}
			continue
		}
		if strings.HasPrefix(line, "*** Update File:") {
			flush()
			p := strings.TrimSpace(strings.TrimPrefix(line, "*** Update File:"))
			cur = &parsedPatchFile{op: patchUpdate, path: p}
			continue
		}
		if strings.HasPrefix(line, "*** Delete File:") {
			flush()
			p := strings.TrimSpace(strings.TrimPrefix(line, "*** Delete File:"))
			cur = &parsedPatchFile{op: patchDelete, path: p}
			continue
		}
		if cur == nil {
			continue
		}
		if strings.HasPrefix(line, "*** Move to:") {
			cur.moveTo = strings.TrimSpace(strings.TrimPrefix(line, "*** Move to:"))
			continue
		}
		if trimmed == "*** End of File" {
			continue
		}

		if cur.op == patchAdd {
			if strings.HasPrefix(line, "+") {
				addBuf = append(addBuf, line[1:])
			} else if line != "" {
				addBuf = append(addBuf, line)
			}
			continue
		}

		if cur.op == patchUpdate {
			if strings.HasPrefix(line, "@@") {
				if curHunk != nil && len(curHunk.lines) > 0 {
					cur.hunks = append(cur.hunks, *curHunk)
				}
				curHunk = &patchHunk{header: strings.TrimSpace(strings.TrimPrefix(line, "@@"))}
				continue
			}
			if curHunk == nil {
				curHunk = &patchHunk{}
			}
			if len(line) > 0 && (line[0] == ' ' || line[0] == '-' || line[0] == '+') {
				curHunk.lines = append(curHunk.lines, patchHunkLine{op: line[0], text: line[1:]})
			} else if line == "" {
				curHunk.lines = append(curHunk.lines, patchHunkLine{op: ' ', text: ""})
			}
		}
	}
	flush()
	return out
}

// ApplyPatchHunks applies parsed apply_patch hunks onto a full baseline file string.
// Returns (newContent, allMatched). If baseline is empty or a hunk cannot be matched,
// callers can fall back to hunk-level before/after extraction.
func ApplyPatchHunks(base string, hunks []patchHunk) (string, bool) {
	if len(hunks) == 0 {
		return base, true
	}
	hadTrailingNL := strings.HasSuffix(base, "\n")
	curLines := splitLinesPreserve(base)
	allOK := true

	for _, h := range hunks {
		var oldBlock, newBlock []string
		for _, hl := range h.lines {
			switch hl.op {
			case ' ':
				oldBlock = append(oldBlock, hl.text)
				newBlock = append(newBlock, hl.text)
			case '-':
				oldBlock = append(oldBlock, hl.text)
			case '+':
				newBlock = append(newBlock, hl.text)
			}
		}
		if len(oldBlock) == 0 {
			curLines = append(curLines, newBlock...)
			continue
		}
		idx := findLineSequence(curLines, oldBlock, false)
		if idx < 0 {
			idx = findLineSequence(curLines, oldBlock, true)
		}
		if idx < 0 {
			allOK = false
			continue
		}
		next := make([]string, 0, len(curLines)-len(oldBlock)+len(newBlock))
		next = append(next, curLines[:idx]...)
		next = append(next, newBlock...)
		next = append(next, curLines[idx+len(oldBlock):]...)
		curLines = next
	}

	out := strings.Join(curLines, "\n")
	if (hadTrailingNL || len(curLines) > 0) && out != "" {
		out += "\n"
	}
	return out, allOK
}

// HunksToBeforeAfter extracts local before/after text from apply_patch hunks when full baseline is unavailable.
func HunksToBeforeAfter(hunks []patchHunk) (string, string) {
	var oldParts, newParts []string
	for _, h := range hunks {
		var oLines, nLines []string
		for _, hl := range h.lines {
			switch hl.op {
			case ' ':
				oLines = append(oLines, hl.text)
				nLines = append(nLines, hl.text)
			case '-':
				oLines = append(oLines, hl.text)
			case '+':
				nLines = append(nLines, hl.text)
			}
		}
		oldParts = append(oldParts, strings.Join(oLines, "\n"))
		newParts = append(newParts, strings.Join(nLines, "\n"))
	}
	o := strings.Join(oldParts, "\n")
	n := strings.Join(newParts, "\n")
	if o != "" {
		o += "\n"
	}
	if n != "" {
		n += "\n"
	}
	return o, n
}

func findLineSequence(haystack, needle []string, trimRight bool) int {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return -1
	}
	for i := 0; i <= len(haystack)-len(needle); i++ {
		match := true
		for j := 0; j < len(needle); j++ {
			a, b := haystack[i+j], needle[j]
			if trimRight {
				a = strings.TrimRight(a, " \t")
				b = strings.TrimRight(b, " \t")
			}
			if a != b {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// --- Shell Command File-Operation Extraction ---

type shellFileOp struct {
	kind       string // apply_patch | write | read | delete | move | sed | opaque_write
	path       string
	moveTo     string
	content    string
	patchFiles []parsedPatchFile
	cwd        string
	provenance string // declared | observed | inferred
}

var (
	reCDPrefix       = regexp.MustCompile(`(?:^|&&|;)\s*cd\s+['"]?([^\s'"&;]+)['"]?`)
	reHeredocStart1  = regexp.MustCompile(`(?:cat|tee)\s+(?:-[a-zA-Z]+\s+)*>\s*['"]?([^\s'"<>|;&]+)['"]?\s*<<-?\s*['"]?([A-Za-z0-9_]+)['"]?`)
	reHeredocStart2  = regexp.MustCompile(`cat\s+<<-?\s*['"]?([A-Za-z0-9_]+)['"]?\s*>\s*['"]?([^\s'"<>|;&]+)['"]?`)
	reSingleCatRead  = regexp.MustCompile(`^(?:cd\s+[^\s;&]+\s*&&\s*)?cat\s+(?:-n\s+)?['"]?([^\s'"|;&><]+)['"]?\s*$`)
	reRemoveCmd      = regexp.MustCompile(`(?:^|&&|;)\s*rm\s+(?:-[a-zA-Z]+\s+)*([^\n;&|]+)`)
	reMoveCmd        = regexp.MustCompile(`(?:^|&&|;)\s*mv\s+(?:-[a-zA-Z]+\s+)*['"]?([^\s'";&|]+)['"]?\s+['"]?([^\s'";&|]+)['"]?`)
	reSedInPlace     = regexp.MustCompile(`(?:^|&&|;)\s*sed\s+-i(?:\s+''|\s+"")?\s+['"]([^'"]+)['"]\s+['"]?([^\s'";&|]+)['"]?`)
	reSimpleEchoRed  = regexp.MustCompile(`(?:^|&&|;)\s*(?:printf|echo)\s+['"]([^'"]*)['"]\s*>\s*['"]?([^\s'"<>|;&]+)['"]?`)
)

// ParseShellCommand extracts file operations from Bash / exec_command / run_command strings.
func ParseShellCommand(cmd string) []shellFileOp {
	cmd = strings.ReplaceAll(cmd, "\r\n", "\n")
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return nil
	}

	cwd := "/workspace"
	if m := reCDPrefix.FindStringSubmatch(trimmed); len(m) == 2 {
		cwd = m[1]
	}

	var ops []shellFileOp

	// 1. Embedded Codex apply_patch heredoc (e.g. `cd /workspace && apply_patch <<'PATCH'\n*** Begin Patch\n...`)
	if strings.Contains(trimmed, "*** Begin Patch") {
		pFiles := ParseApplyPatch(trimmed)
		if len(pFiles) > 0 {
			ops = append(ops, shellFileOp{
				kind:       "apply_patch",
				patchFiles: pFiles,
				cwd:        cwd,
				provenance: "declared",
			})
			return ops
		}
	}

	// 2. Single-file `cat <file>` or `cat -n <file>` (observed read baseline)
	if !strings.Contains(trimmed, "\n") {
		if m := reSingleCatRead.FindStringSubmatch(trimmed); len(m) == 2 {
			p := m[1]
			if !strings.ContainsAny(p, "*?[") {
				ops = append(ops, shellFileOp{
					kind:       "read",
					path:       p,
					cwd:        cwd,
					provenance: "observed",
				})
				return ops
			}
		}
	}

	// 3. Heredoc writes (`cat > file <<'EOF'` or `cat <<'EOF' > file`)
	if strings.Contains(trimmed, "<<") {
		if target, content, ok := extractHeredocWrite(trimmed); ok {
			ops = append(ops, shellFileOp{
				kind:       "write",
				path:       target,
				content:    content,
				cwd:        cwd,
				provenance: "inferred",
			})
		}
	}

	// 4. Simple echo/printf redirect (`echo "..." > file`)
	if len(ops) == 0 && !strings.Contains(trimmed, "<<") {
		for _, m := range reSimpleEchoRed.FindAllStringSubmatch(trimmed, -1) {
			if len(m) == 3 && !strings.HasPrefix(m[2], "/dev/") {
				ops = append(ops, shellFileOp{
					kind:       "write",
					path:       m[2],
					content:    m[1] + "\n",
					cwd:        cwd,
					provenance: "inferred",
				})
			}
		}
	}

	// 5. `sed -i 's/old/new/g' file`
	for _, m := range reSedInPlace.FindAllStringSubmatch(trimmed, -1) {
		if len(m) == 3 {
			ops = append(ops, shellFileOp{
				kind:       "sed",
				path:       m[2],
				content:    m[1],
				cwd:        cwd,
				provenance: "inferred",
			})
		}
	}

	// 6. `mv src dst`
	for _, m := range reMoveCmd.FindAllStringSubmatch(trimmed, -1) {
		if len(m) == 3 {
			ops = append(ops, shellFileOp{
				kind:       "move",
				path:       m[1],
				moveTo:     m[2],
				cwd:        cwd,
				provenance: "inferred",
			})
		}
	}

	// 7. `rm [-rf] files...`
	for _, m := range reRemoveCmd.FindAllStringSubmatch(trimmed, -1) {
		if len(m) == 2 {
			fields := strings.Fields(m[1])
			for _, f := range fields {
				f = strings.Trim(f, `'"`)
				if f == "" || strings.HasPrefix(f, "-") || strings.ContainsAny(f, "*?$") {
					continue
				}
				ops = append(ops, shellFileOp{
					kind:       "delete",
					path:       f,
					cwd:        cwd,
					provenance: "inferred",
				})
			}
		}
	}

	return ops
}

func extractHeredocWrite(cmd string) (targetPath, body string, ok bool) {
	lines := strings.Split(cmd, "\n")
	for i, line := range lines {
		var delim, target string
		if m := reHeredocStart1.FindStringSubmatch(line); len(m) == 3 {
			target, delim = m[1], m[2]
		} else if m := reHeredocStart2.FindStringSubmatch(line); len(m) == 3 {
			delim, target = m[1], m[2]
		}
		if delim == "" || target == "" {
			continue
		}
		var bodyLines []string
		closed := false
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == delim {
				closed = true
				break
			}
			bodyLines = append(bodyLines, lines[j])
		}
		if closed || len(bodyLines) > 0 {
			content := strings.Join(bodyLines, "\n")
			if content != "" {
				content += "\n"
			}
			return target, content, true
		}
	}
	return "", "", false
}

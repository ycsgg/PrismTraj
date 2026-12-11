package replay

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/prismtraj/prismtraj/internal/ir"
)

// FileOpKind describes one file interaction.
type FileOpKind string

const (
	OpRead   FileOpKind = "read"
	OpCreate FileOpKind = "create"
	OpWrite  FileOpKind = "write"
	OpEdit   FileOpKind = "edit"
	OpDelete FileOpKind = "delete"
)

type ChangeStep struct {
	StepIndex     int        `json:"step_index"`
	ConvID        string     `json:"conv_id"`
	MsgRef        string     `json:"msg_ref"`
	Seq           int64      `json:"seq,omitempty"`
	Turn          int        `json:"turn,omitempty"`
	TS            *time.Time `json:"ts,omitempty"`
	ToolName      string     `json:"tool_name"`
	Path          string     `json:"path"`
	Op            FileOpKind `json:"op"`
	Provenance    string     `json:"provenance"` // declared | observed | inferred | verified
	Confidence    string     `json:"confidence"` // exact | partial | stale | unknown
	IsPartial     bool       `json:"is_partial,omitempty"`
	IsError       bool       `json:"is_error,omitempty"`
	Summary       string     `json:"summary"`
	StepBefore    string     `json:"step_before"`
	StepAfter     string     `json:"step_after"`
	CumBefore     string     `json:"cum_before"`
	CumAfter      string     `json:"cum_after"`
	StepAdditions int        `json:"step_additions"`
	StepDeletions int        `json:"step_deletions"`
	CumAdditions  int        `json:"cum_additions"`
	CumDeletions  int        `json:"cum_deletions"`
	StepPatch     string     `json:"step_patch"`
	CumPatch      string     `json:"cum_patch"`
}

type FileActivityEvent struct {
	MsgRef     string     `json:"msg_ref"`
	ConvID     string     `json:"conv_id"`
	Turn       int        `json:"turn,omitempty"`
	StepIndex  int        `json:"step_index,omitempty"`
	ToolName   string     `json:"tool_name"`
	Op         FileOpKind `json:"op"`
	Provenance string     `json:"provenance"`
	Summary    string     `json:"summary"`
	Additions  int        `json:"additions,omitempty"`
	Deletions  int        `json:"deletions,omitempty"`
}

type FileChangeSummary struct {
	Path                string              `json:"path"`
	Status              string              `json:"status"` // created | modified | deleted | created_then_deleted | read_only
	Provenance          string              `json:"provenance"`
	Confidence          string              `json:"confidence"`
	VerifiedStatus      string              `json:"verified_status"` // verified | diverged | unverified
	IsPartial           bool                `json:"is_partial,omitempty"`
	ReadCount           int                 `json:"read_count"`
	EditCount           int                 `json:"edit_count"`
	FirstMsgRef         string              `json:"first_msg_ref"`
	LastMsgRef          string              `json:"last_msg_ref"`
	LastStepIndex       int                 `json:"last_step_index"`
	Additions           int                 `json:"additions"`
	Deletions           int                 `json:"deletions"`
	InitialContent      string              `json:"initial_content"`
	FinalContent        string              `json:"final_content"`
	VerifiedDiskContent string              `json:"verified_disk_content,omitempty"`
	FinalPatch          string              `json:"final_patch"`
	Events              []FileActivityEvent `json:"events"`
}

type ChangesReport struct {
	TrialID            string              `json:"trial_id"`
	TotalSteps         int                 `json:"total_steps"`
	MutatedFiles       int                 `json:"mutated_files"`
	ReadOnlyFiles      int                 `json:"read_only_files"`
	TotalAdditions     int                 `json:"total_additions"`
	TotalDeletions     int                 `json:"total_deletions"`
	HasWorkspaceVerify bool                `json:"has_workspace_verify"`
	Files              []FileChangeSummary `json:"files"`
	Steps              []ChangeStep        `json:"steps"`
	FullPatch          string              `json:"full_patch"`
}

type virtualFile struct {
	path            string
	existedInitial  bool
	existsNow       bool
	createdByAgent  bool
	hasFullBaseline bool
	initialContent  string
	currentContent  string
	provenance      string
	confidence      string
	readCount       int
	editCount       int
	firstMsgRef     string
	lastMsgRef      string
	lastStepIndex   int
	events          []FileActivityEvent
}

// BuildChangesReport replays all file read/write/edit/patch/shell operations chronologically across
// all conversations in a TrialRecord and verifies final states against WorkspaceDir when available.
func BuildChangesReport(rec *ir.TrialRecord) *ChangesReport {
	if rec == nil || rec.IR == nil {
		return &ChangesReport{
			Files: []FileChangeSummary{},
			Steps: []ChangeStep{},
		}
	}

	// 1. Collect all tool_result blocks keyed by tool_call_id across all conversations.
	type toolRes struct {
		content string
		isError bool
	}
	resultsByCallID := map[string]toolRes{}

	type msgEntry struct {
		convIdx int
		segIdx  int
		msgIdx  int
		msg     ir.Message
	}
	var allMsgs []msgEntry
	for ci, conv := range rec.IR.Conversations {
		for si, seg := range conv.Segments {
			for mi, msg := range seg.Messages {
				allMsgs = append(allMsgs, msgEntry{ci, si, mi, msg})
				for _, b := range msg.Blocks {
					if b.Type == "tool_result" && b.ToolCallID != "" {
						resultsByCallID[b.ToolCallID] = toolRes{content: b.Content, isError: b.IsError}
					}
				}
			}
		}
	}

	// Sort chronologically by TS (when available), then Seq, then original order.
	sort.SliceStable(allMsgs, func(i, j int) bool {
		ti, tj := allMsgs[i].msg.TS, allMsgs[j].msg.TS
		if ti != nil && tj != nil && !ti.Equal(*tj) {
			return ti.Before(*tj)
		}
		if allMsgs[i].msg.Seq != 0 && allMsgs[j].msg.Seq != 0 && allMsgs[i].msg.Seq != allMsgs[j].msg.Seq {
			return allMsgs[i].msg.Seq < allMsgs[j].msg.Seq
		}
		return false
	})

	filesMap := map[string]*virtualFile{}
	var fileOrder []string
	ensureFile := func(p, msgRef string) *virtualFile {
		vf, ok := filesMap[p]
		if !ok {
			vf = &virtualFile{
				path:        p,
				provenance:  "declared",
				confidence:  "exact",
				firstMsgRef: msgRef,
				lastMsgRef:  msgRef,
				events:      []FileActivityEvent{},
			}
			filesMap[p] = vf
			fileOrder = append(fileOrder, p)
		}
		vf.lastMsgRef = msgRef
		return vf
	}

	steps := []ChangeStep{}

	recordMutation := func(
		msg ir.Message,
		toolName string,
		vf *virtualFile,
		op FileOpKind,
		provenance string,
		isPartial bool,
		isError bool,
		summary string,
		stepBefore, stepAfter string,
	) {
		stepIdx := len(steps) + 1
		isCreate := op == OpCreate || (vf.createdByAgent && vf.editCount == 0 && op == OpWrite)
		isDelete := op == OpDelete

		stepPatch, stepAdds, stepDels := BuildUnifiedPatch(vf.path, stepBefore, stepAfter, isCreate, isDelete)
		cumPatch, cumAdds, cumDels := BuildUnifiedPatch(vf.path, vf.initialContent, vf.currentContent, vf.createdByAgent && vf.existsNow, !vf.existsNow && vf.existedInitial)

		vf.editCount++
		vf.lastStepIndex = stepIdx
		if provenance == "inferred" && vf.provenance != "inferred" {
			vf.provenance = "inferred"
		}

		steps = append(steps, ChangeStep{
			StepIndex:     stepIdx,
			ConvID:        msg.ConvID,
			MsgRef:        msg.Ref,
			Seq:           msg.Seq,
			Turn:          msg.Turn,
			TS:            msg.TS,
			ToolName:      toolName,
			Path:          vf.path,
			Op:            op,
			Provenance:    provenance,
			Confidence:    vf.confidence,
			IsPartial:     isPartial,
			IsError:       isError,
			Summary:       summary,
			StepBefore:    stepBefore,
			StepAfter:     stepAfter,
			CumBefore:     vf.initialContent,
			CumAfter:      vf.currentContent,
			StepAdditions: stepAdds,
			StepDeletions: stepDels,
			CumAdditions:  cumAdds,
			CumDeletions:  cumDels,
			StepPatch:     stepPatch,
			CumPatch:      cumPatch,
		})
		vf.events = append(vf.events, FileActivityEvent{
			MsgRef:     msg.Ref,
			ConvID:     msg.ConvID,
			Turn:       msg.Turn,
			StepIndex:  stepIdx,
			ToolName:   toolName,
			Op:         op,
			Provenance: provenance,
			Summary:    summary,
			Additions:  stepAdds,
			Deletions:  stepDels,
		})
	}

	applyWrite := func(msg ir.Message, toolName, rawPath, cwd, content, provenance string, isErr bool) {
		np := normalizeFilePath(rawPath, cwd)
		if np == "" {
			return
		}
		vf := ensureFile(np, msg.Ref)
		stepBefore := vf.currentContent
		op := OpWrite
		if vf.editCount == 0 && !vf.existedInitial && !vf.hasFullBaseline {
			vf.createdByAgent = true
			vf.existedInitial = false
			vf.hasFullBaseline = true
			vf.initialContent = ""
			op = OpCreate
		} else if !vf.existsNow {
			op = OpCreate
		}
		if !isErr {
			vf.existsNow = true
			vf.currentContent = content
			if vf.confidence == "unknown" || vf.confidence == "partial" {
				vf.confidence = "exact"
			}
		}
		recordMutation(msg, toolName, vf, op, provenance, false, isErr, fmt.Sprintf("%s %s", op, np), stepBefore, content)
	}

	applyEdit := func(msg ir.Message, toolName, rawPath, cwd, oldStr, newStr string, replaceAll bool, provenance string, isErr bool) {
		np := normalizeFilePath(rawPath, cwd)
		if np == "" {
			return
		}
		vf := ensureFile(np, msg.Ref)
		if vf.editCount == 0 && !vf.createdByAgent {
			vf.existedInitial = true
			vf.existsNow = true
		}

		if isErr {
			recordMutation(msg, toolName, vf, OpEdit, provenance, !vf.hasFullBaseline, true, fmt.Sprintf("edit failed: %s", np), oldStr, newStr)
			return
		}

		if vf.hasFullBaseline && oldStr != "" && strings.Contains(vf.currentContent, oldStr) {
			stepBefore := vf.currentContent
			var nextContent string
			if replaceAll {
				nextContent = strings.ReplaceAll(vf.currentContent, oldStr, newStr)
			} else {
				nextContent = strings.Replace(vf.currentContent, oldStr, newStr, 1)
			}
			vf.currentContent = nextContent
			vf.existsNow = true
			recordMutation(msg, toolName, vf, OpEdit, provenance, false, false, fmt.Sprintf("edit %s", np), stepBefore, nextContent)
			return
		}

		// Partial edit (no full baseline observed, or target snippet didn't match current snapshot)
		if vf.hasFullBaseline && oldStr != "" {
			vf.confidence = "stale"
		} else if vf.confidence == "exact" {
			vf.confidence = "partial"
		}
		if vf.initialContent == "" {
			vf.initialContent = oldStr
			vf.currentContent = newStr
		} else {
			vf.initialContent = vf.initialContent + "\n" + oldStr
			vf.currentContent = vf.currentContent + "\n" + newStr
		}
		vf.existsNow = true
		recordMutation(msg, toolName, vf, OpEdit, provenance, true, false, fmt.Sprintf("edit %s (hunk)", np), oldStr, newStr)
	}

	applyPatchFiles := func(msg ir.Message, toolName, cwd string, pFiles []parsedPatchFile, provenance string, isErr bool) {
		for _, pf := range pFiles {
			np := normalizeFilePath(pf.path, cwd)
			if np == "" {
				continue
			}
			switch pf.op {
			case patchAdd:
				applyWrite(msg, toolName, pf.path, cwd, pf.addContent, provenance, isErr)
			case patchDelete:
				vf := ensureFile(np, msg.Ref)
				if vf.editCount == 0 {
					vf.existedInitial = true
				}
				stepBefore := vf.currentContent
				if !isErr {
					vf.existsNow = false
					vf.currentContent = ""
				}
				recordMutation(msg, toolName, vf, OpDelete, provenance, !vf.hasFullBaseline, isErr, fmt.Sprintf("delete %s", np), stepBefore, "")
			case patchUpdate:
				vf := ensureFile(np, msg.Ref)
				if vf.editCount == 0 && !vf.createdByAgent {
					vf.existedInitial = true
					vf.existsNow = true
				}
				if vf.hasFullBaseline && !isErr {
					stepBefore := vf.currentContent
					nextContent, ok := ApplyPatchHunks(vf.currentContent, pf.hunks)
					if ok {
						vf.currentContent = nextContent
						vf.existsNow = true
						recordMutation(msg, toolName, vf, OpEdit, provenance, false, false, fmt.Sprintf("patch %s", np), stepBefore, nextContent)
						continue
					}
					// Keep full baseline intact instead of appending hunks to EOF; mark stale honestly.
					vf.confidence = "stale"
					hBefore, hAfter := HunksToBeforeAfter(pf.hunks)
					recordMutation(msg, toolName, vf, OpEdit, provenance, true, false, fmt.Sprintf("patch %s (hunk mismatch)", np), hBefore, hAfter)
					continue
				}
				// Partial hunk fallback (no full baseline observed, or failed patch attempt)
				hBefore, hAfter := HunksToBeforeAfter(pf.hunks)
				if !vf.hasFullBaseline && vf.confidence == "exact" {
					vf.confidence = "partial"
				}
				if !isErr {
					if vf.initialContent == "" {
						vf.initialContent = hBefore
						vf.currentContent = hAfter
					} else {
						vf.initialContent += "\n" + hBefore
						vf.currentContent += "\n" + hAfter
					}
					vf.existsNow = true
				}
				recordMutation(msg, toolName, vf, OpEdit, provenance, true, isErr, fmt.Sprintf("patch %s", np), hBefore, hAfter)
			}
		}
	}

	seedRead := func(msg ir.Message, toolName, rawPath, cwd, resultContent string, isErr bool, provenance string) {
		np := normalizeFilePath(rawPath, cwd)
		if np == "" {
			return
		}
		vf := ensureFile(np, msg.Ref)
		vf.readCount++
		if !isErr {
			if vf.editCount == 0 && !vf.createdByAgent {
				vf.existedInitial = true
				vf.existsNow = true
				cleaned := cleanObservedReadContent(resultContent)
				if cleaned != "" && !vf.hasFullBaseline {
					vf.hasFullBaseline = true
					vf.initialContent = cleaned
					vf.currentContent = cleaned
				}
			}
		}
		vf.events = append(vf.events, FileActivityEvent{
			MsgRef:     msg.Ref,
			ConvID:     msg.ConvID,
			Turn:       msg.Turn,
			ToolName:   toolName,
			Op:         OpRead,
			Provenance: provenance,
			Summary:    fmt.Sprintf("read %s", np),
		})
	}

	// 2. Walk every tool_use block chronologically
	for _, entry := range allMsgs {
		msg := entry.msg
		for _, b := range msg.Blocks {
			if b.Type != "tool_use" {
				continue
			}
			norm := strings.ToLower(strings.TrimSpace(b.ToolName))
			inp, _ := b.ToolInput.(map[string]any)
			res := resultsByCallID[b.ToolCallID]

			switch norm {
			case "read", "read_file", "view_file":
				p := strField(inp, "file_path", "path", "file", "Path", "AbsolutePath")
				if p != "" {
					// Only seed full baseline if no partial offset/limit was requested.
					isPartialRead := intField(inp, "offset", "start_line", "StartLine") > 1 || intField(inp, "limit", "end_line", "EndLine") > 0
					content := res.content
					if isPartialRead {
						content = ""
					}
					seedRead(msg, b.ToolName, p, "/workspace", content, res.isError, "declared")
				}

			case "write", "write_file", "write_to_file":
				p := strField(inp, "file_path", "path", "file", "Path", "TargetFile")
				content := strField(inp, "content", "text", "code", "Content", "CodeContent")
				if p != "" {
					applyWrite(msg, b.ToolName, p, "/workspace", content, "declared", res.isError)
				}

			case "edit", "edit_file", "str_replace_editor", "replace_file_content":
				p := strField(inp, "file_path", "path", "file", "Path", "TargetFile")
				if p != "" {
					// Support AGY edit_file with Edits[] array as well as single Target/Replacement.
					if editsSlice, ok := sliceField(inp, "edits", "Edits", "ReplacementChunks"); ok && len(editsSlice) > 0 {
						for _, rawEd := range editsSlice {
							if ed, ok := rawEd.(map[string]any); ok {
								oldStr := strField(ed, "old_string", "old_text", "old_str", "target", "Target", "TargetContent")
								newStr := strField(ed, "new_string", "new_text", "new_str", "replacement", "Replacement", "ReplacementContent")
								repAll := boolField(ed, "replace_all", "AllowMultiple")
								if oldStr != "" || newStr != "" {
									applyEdit(msg, b.ToolName, p, "/workspace", oldStr, newStr, repAll, "declared", res.isError)
								}
							}
						}
					} else {
						oldStr := strField(inp, "old_string", "old_text", "old_str", "target", "Target", "TargetContent")
						newStr := strField(inp, "new_string", "new_text", "new_str", "replacement", "Replacement", "ReplacementContent")
						replaceAll := boolField(inp, "replace_all", "AllowMultiple")
						if oldStr != "" || newStr != "" {
							applyEdit(msg, b.ToolName, p, "/workspace", oldStr, newStr, replaceAll, "declared", res.isError)
						}
					}
				}

			case "multiedit", "multi_edit", "multi_replace_file_content":
				p := strField(inp, "file_path", "path", "file", "Path", "TargetFile")
				if p != "" && inp != nil {
					if editsSlice, ok := sliceField(inp, "edits", "Edits", "ReplacementChunks"); ok {
						for _, rawEd := range editsSlice {
							if ed, ok := rawEd.(map[string]any); ok {
								oldStr := strField(ed, "old_string", "old_text", "old_str", "target", "Target", "TargetContent")
								newStr := strField(ed, "new_string", "new_text", "new_str", "replacement", "Replacement", "ReplacementContent")
								repAll := boolField(ed, "replace_all", "AllowMultiple")
								if oldStr != "" || newStr != "" {
									applyEdit(msg, b.ToolName, p, "/workspace", oldStr, newStr, repAll, "declared", res.isError)
								}
							}
						}
					}
				}

			case "apply_patch":
				patchText := strField(inp, "patch", "input", "command")
				if patchText == "" {
					patchText = b.ToolInputRaw
				}
				if pFiles := ParseApplyPatch(patchText); len(pFiles) > 0 {
					applyPatchFiles(msg, b.ToolName, "/workspace", pFiles, "declared", res.isError)
				}

			case "bash", "shell", "exec_command", "execute_command", "run_command":
				cmd := strField(inp, "command", "cmd", "CommandLine")
				if cmd == "" {
					continue
				}
				shErr := isToolResultFailed(res.content, res.isError)
				shOps := ParseShellCommand(cmd)
				for _, sop := range shOps {
					switch sop.kind {
					case "apply_patch":
						applyPatchFiles(msg, b.ToolName, sop.cwd, sop.patchFiles, sop.provenance, shErr)
					case "read":
						seedRead(msg, b.ToolName, sop.path, sop.cwd, res.content, shErr, "observed")
					case "write":
						applyWrite(msg, b.ToolName, sop.path, sop.cwd, sop.content, sop.provenance, shErr)
					case "delete":
						np := normalizeFilePath(sop.path, sop.cwd)
						if np != "" {
							vf := ensureFile(np, msg.Ref)
							if vf.editCount == 0 && !vf.createdByAgent {
								vf.existedInitial = true
							}
							stepBefore := vf.currentContent
							if !shErr {
								vf.existsNow = false
								vf.currentContent = ""
							}
							recordMutation(msg, b.ToolName, vf, OpDelete, "inferred", !vf.hasFullBaseline, shErr, fmt.Sprintf("rm %s", np), stepBefore, "")
						}
					case "move":
						srcP := normalizeFilePath(sop.path, sop.cwd)
						dstP := normalizeFilePath(sop.moveTo, sop.cwd)
						if srcP != "" && dstP != "" {
							var movedContent string
							if srcVF, ok := filesMap[srcP]; ok {
								movedContent = srcVF.currentContent
								srcVF.existsNow = false
								srcVF.currentContent = ""
								recordMutation(msg, b.ToolName, srcVF, OpDelete, "inferred", !srcVF.hasFullBaseline, shErr, fmt.Sprintf("mv %s -> %s", srcP, dstP), movedContent, "")
							}
							applyWrite(msg, b.ToolName, sop.moveTo, sop.cwd, movedContent, "inferred", shErr)
						}
					case "sed":
						np := normalizeFilePath(sop.path, sop.cwd)
						if np != "" {
							vf := ensureFile(np, msg.Ref)
							vf.confidence = "stale"
							if oldS, newS, repAll, ok := parseSimpleSedSub(sop.content); ok && vf.hasFullBaseline && strings.Contains(vf.currentContent, oldS) {
								vf.confidence = "exact"
								applyEdit(msg, b.ToolName, sop.path, sop.cwd, oldS, newS, repAll, "inferred", shErr)
							} else {
								recordMutation(msg, b.ToolName, vf, OpEdit, "inferred", true, shErr, fmt.Sprintf("sed -i on %s (may be stale)", np), "", "")
							}
						}
					}
				}
			}
		}
	}

	// 3. Build final FileChangeSummary[] + optional WorkspaceDir ground-truth verification.
	hasWorkspaceVerify := rec.WorkspaceDir != ""
	files := make([]FileChangeSummary, 0, len(fileOrder))
	var fullPatchBuf strings.Builder
	var mutatedCount, readOnlyCount, totalAdds, totalDels int

	for _, p := range fileOrder {
		vf := filesMap[p]
		status := "read_only"
		if vf.editCount > 0 {
			mutatedCount++
			switch {
			case vf.createdByAgent && !vf.existsNow:
				status = "created_then_deleted"
			case vf.createdByAgent:
				status = "created"
			case !vf.existsNow:
				status = "deleted"
			default:
				status = "modified"
			}
		} else {
			readOnlyCount++
		}

		verifiedStatus := "unverified"
		verifiedDiskContent := ""
		if hasWorkspaceVerify {
			if diskPath, ok := safeWorkspaceFilePath(rec.WorkspaceDir, p); ok {
				info, statErr := os.Lstat(diskPath)
				if statErr == nil && info.Mode().IsRegular() && info.Size() <= maxWorkspaceVerifyBytes {
					if diskBytes, err := os.ReadFile(diskPath); err == nil {
						diskStr := strings.ReplaceAll(string(diskBytes), "\r\n", "\n")
						if status == "deleted" || status == "created_then_deleted" {
							verifiedStatus = "diverged"
							verifiedDiskContent = diskStr
						} else if vf.editCount > 0 {
							if normalizeTrailingNL(diskStr) == normalizeTrailingNL(vf.currentContent) {
								verifiedStatus = "verified"
							} else {
								verifiedStatus = "diverged"
								verifiedDiskContent = diskStr
							}
						}
					}
				} else if os.IsNotExist(statErr) && (status == "deleted" || status == "created_then_deleted") {
					verifiedStatus = "verified"
				}
			}
		}

		var finalPatch string
		var adds, dels int
		if vf.editCount > 0 && status != "created_then_deleted" {
			finalPatch, adds, dels = BuildUnifiedPatch(
				vf.path,
				vf.initialContent,
				vf.currentContent,
				status == "created",
				status == "deleted",
			)
			totalAdds += adds
			totalDels += dels
			if finalPatch != "" && !strings.HasPrefix(vf.path, "/tmp/") {
				fullPatchBuf.WriteString(finalPatch)
			}
		}

		files = append(files, FileChangeSummary{
			Path:                vf.path,
			Status:              status,
			Provenance:          vf.provenance,
			Confidence:          vf.confidence,
			VerifiedStatus:      verifiedStatus,
			IsPartial:           !vf.hasFullBaseline && vf.editCount > 0,
			ReadCount:           vf.readCount,
			EditCount:           vf.editCount,
			FirstMsgRef:         vf.firstMsgRef,
			LastMsgRef:          vf.lastMsgRef,
			LastStepIndex:       vf.lastStepIndex,
			Additions:           adds,
			Deletions:           dels,
			InitialContent:      vf.initialContent,
			FinalContent:        vf.currentContent,
			VerifiedDiskContent: verifiedDiskContent,
			FinalPatch:          finalPatch,
			Events:              vf.events,
		})
	}

	// Sort mutated files first (workspace files before /tmp), then read-only files alphabetically.
	sort.SliceStable(files, func(i, j int) bool {
		mi := files[i].Status != "read_only"
		mj := files[j].Status != "read_only"
		if mi != mj {
			return mi
		}
		tmpI := strings.HasPrefix(files[i].Path, "/tmp/")
		tmpJ := strings.HasPrefix(files[j].Path, "/tmp/")
		if tmpI != tmpJ {
			return !tmpI
		}
		return files[i].Path < files[j].Path
	})

	return &ChangesReport{
		TrialID:            rec.IR.Summary.ID,
		TotalSteps:         len(steps),
		MutatedFiles:       mutatedCount,
		ReadOnlyFiles:      readOnlyCount,
		TotalAdditions:     totalAdds,
		TotalDeletions:     totalDels,
		HasWorkspaceVerify: hasWorkspaceVerify,
		Files:              files,
		Steps:              steps,
		FullPatch:          fullPatchBuf.String(),
	}
}

func normalizeFilePath(raw, cwd string) string {
	p := strings.TrimSpace(strings.Trim(raw, `'"`))
	if p == "" || p == "/dev/null" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		base := cwd
		if base == "" {
			base = "/workspace"
		}
		p = path.Clean(base + "/" + p)
	} else {
		p = path.Clean(p)
	}
	// Strip standard /workspace/ prefix for clean PR-style relative paths.
	if strings.HasPrefix(p, "/workspace/") {
		return strings.TrimPrefix(p, "/workspace/")
	}
	return p
}

var (
	reLineNumPrefix   = regexp.MustCompile(`^\s*\d+(?:→|\t|: )`)
	reCodexOutput     = regexp.MustCompile(`(?s)^Chunk ID:.*?\nOutput:\n(.*)$`)
	reAGYReadHeader   = regexp.MustCompile(`(?s)^(?:Created At:[^\n]*\n)?(?:Completed At:[^\n]*\n)?Showing lines \d+-\d+ of \d+\n(.*)$`)
	reShellFailedExit = regexp.MustCompile(`(?i)(?:(?:Process|Command) exited with code|Exit code:?)\s+[1-9]\d*|Failed to find expected lines|apply_patch verification failed`)
)

func isToolResultFailed(content string, isErr bool) bool {
	if isErr {
		return true
	}
	return reShellFailedExit.MatchString(content)
}

func cleanObservedReadContent(raw string) string {
	s := strings.ReplaceAll(raw, "\r\n", "\n")
	if strings.TrimSpace(s) == "" {
		return ""
	}
	// Strip Codex exec_command envelope if present
	if m := reCodexOutput.FindStringSubmatch(s); len(m) == 2 {
		s = m[1]
	}
	// Strip AGY read_file timestamp + header envelope if present
	if m := reAGYReadHeader.FindStringSubmatch(s); len(m) == 2 {
		s = m[1]
	}
	// If JSON envelope (e.g. run_command {"ok": true, "stdout": "..."}), extract stdout
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
		var obj map[string]any
		if json.Unmarshal([]byte(trimmed), &obj) == nil {
			if out, ok := obj["stdout"].(string); ok {
				s = out
			} else if content, ok := obj["content"].(string); ok {
				s = content
			}
		}
	}
	// Strip Claude Code `Read` / `cat -n` line number prefixes if nearly all non-empty lines have them.
	lines := strings.Split(s, "\n")
	nonEmpty, prefixed := 0, 0
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		nonEmpty++
		if reLineNumPrefix.MatchString(l) {
			prefixed++
		}
	}
	if nonEmpty > 0 && prefixed*10 >= nonEmpty*8 {
		for i, l := range lines {
			lines[i] = reLineNumPrefix.ReplaceAllString(l, "")
		}
		s = strings.Join(lines, "\n")
	}
	return s
}

func normalizeTrailingNL(s string) string {
	return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
}

func parseSimpleSedSub(expr string) (oldS, newS string, global bool, ok bool) {
	if len(expr) < 5 || expr[0] != 's' {
		return "", "", false, false
	}
	sep := expr[1]
	parts := strings.Split(expr[2:], string(sep))
	if len(parts) < 3 {
		return "", "", false, false
	}
	// Skip regex metacharacters so we don't produce wrong literal replacements
	if strings.ContainsAny(parts[0], `.*+?[]()^$\`) {
		return "", "", false, false
	}
	return parts[0], parts[1], strings.Contains(parts[2], "g"), true
}

func strField(m map[string]any, keys ...string) string {
	if m == nil {
		return ""
	}
	for _, k := range keys {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func intField(m map[string]any, keys ...string) int {
	if m == nil {
		return 0
	}
	for _, k := range keys {
		if v, ok := m[k]; ok {
			switch n := v.(type) {
			case float64:
				return int(n)
			case int:
				return n
			case int64:
				return int(n)
			}
		}
	}
	return 0
}

func boolField(m map[string]any, keys ...string) bool {
	if m == nil {
		return false
	}
	for _, k := range keys {
		if b, ok := m[k].(bool); ok {
			return b
		}
	}
	return false
}

func sliceField(m map[string]any, keys ...string) ([]any, bool) {
	if m == nil {
		return nil, false
	}
	for _, k := range keys {
		if s, ok := m[k].([]any); ok {
			return s, true
		}
	}
	return nil, false
}

const maxWorkspaceVerifyBytes int64 = 4 << 20 // 4 MiB max file size for workspace verification

// safeWorkspaceFilePath resolves rel inside wsDir and rejects absolute paths or ".." traversal.
func safeWorkspaceFilePath(wsDir, rel string) (string, bool) {
	if wsDir == "" || rel == "" || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "\\") {
		return "", false
	}
	absWS, err := filepath.Abs(wsDir)
	if err != nil {
		return "", false
	}
	absTarget, err := filepath.Abs(filepath.Join(absWS, filepath.FromSlash(rel)))
	if err != nil {
		return "", false
	}
	relToWS, err := filepath.Rel(absWS, absTarget)
	if err != nil || relToWS == "." || relToWS == ".." || strings.HasPrefix(relToWS, ".."+string(filepath.Separator)) {
		return "", false
	}
	return absTarget, true
}

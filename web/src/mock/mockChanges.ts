import type {
  ChangeStep,
  ChangesReport,
  ContentBlock,
  FileActivityEvent,
  FileChangeStatus,
  FileChangeSummary,
  FileConfidence,
  FileOpKind,
  FileProvenance,
  Message,
  TrialIR,
  VerifiedStatus,
} from '../types/traj';
import { computeMyersDiff } from '../utils/format';

/**
 * Generates a valid `git apply`-compatible unified diff patch for a single file.
 */
export function buildUnifiedPatch(
  filePath: string,
  before: string,
  after: string,
  op: FileOpKind = 'edit'
): string {
  const cleanPath = filePath.replace(/^\/+/, '');
  const isCreate = op === 'create' || (before.length === 0 && after.length > 0);
  const isDelete = op === 'delete' || (before.length > 0 && after.length === 0);

  const diff = computeMyersDiff(before, after);
  const hasChange = diff.some((l) => l.type !== 'equal');
  if (!hasChange) return '';

  const contextRadius = 3;
  const keep = new Array<boolean>(diff.length).fill(false);
  for (let i = 0; i < diff.length; i++) {
    if (diff[i].type !== 'equal') {
      const start = Math.max(0, i - contextRadius);
      const end = Math.min(diff.length - 1, i + contextRadius);
      for (let j = start; j <= end; j++) keep[j] = true;
    }
  }

  const hunks: string[] = [];
  let i = 0;
  while (i < diff.length) {
    if (!keep[i]) {
      i++;
      continue;
    }
    const group = [];
    while (i < diff.length && keep[i]) {
      group.push(diff[i]);
      i++;
    }

    let oldStart = 0;
    let oldCount = 0;
    let newStart = 0;
    let newCount = 0;

    for (const line of group) {
      if (line.type !== 'insert') {
        if (oldStart === 0 && line.oldLine) oldStart = line.oldLine;
        oldCount++;
      }
      if (line.type !== 'delete') {
        if (newStart === 0 && line.newLine) newStart = line.newLine;
        newCount++;
      }
    }

    if (oldCount === 0) {
      oldStart = isCreate ? 0 : Math.max(0, newStart - 1);
    }
    if (newCount === 0) {
      newStart = isDelete ? 0 : Math.max(0, oldStart - 1);
    }

    const bodyLines = group.map((line) => {
      if (line.type === 'insert') return `+${line.text}`;
      if (line.type === 'delete') return `-${line.text}`;
      return ` ${line.text}`;
    });

    hunks.push(`@@ -${oldStart},${oldCount} +${newStart},${newCount} @@\n${bodyLines.join('\n')}`);
  }

  const headerLines = [`diff --git a/${cleanPath} b/${cleanPath}`];
  if (isCreate) {
    headerLines.push('new file mode 100644');
    headerLines.push('--- /dev/null');
    headerLines.push(`+++ b/${cleanPath}`);
  } else if (isDelete) {
    headerLines.push('deleted file mode 100644');
    headerLines.push(`--- a/${cleanPath}`);
    headerLines.push('+++ /dev/null');
  } else {
    headerLines.push(`--- a/${cleanPath}`);
    headerLines.push(`+++ b/${cleanPath}`);
  }

  return `${headerLines.join('\n')}\n${hunks.join('\n')}\n`;
}

function countDiffStats(before: string, after: string): { additions: number; deletions: number } {
  const diff = computeMyersDiff(before, after);
  let additions = 0;
  let deletions = 0;
  for (const line of diff) {
    if (line.type === 'insert') additions++;
    else if (line.type === 'delete') deletions++;
  }
  return { additions, deletions };
}

interface ParsedPatchFile {
  path: string;
  op: FileOpKind;
  oldBlock: string;
  newBlock: string;
  rawSection: string;
}

function parseApplyPatch(patchText: string): ParsedPatchFile[] {
  const results: ParsedPatchFile[] = [];
  const lines = patchText.split('\n');
  let curPath: string | null = null;
  let curOp: FileOpKind = 'edit';
  let oldLines: string[] = [];
  let newLines: string[] = [];
  let rawLines: string[] = [];

  const flush = () => {
    if (!curPath) return;
    results.push({
      path: curPath,
      op: curOp,
      oldBlock: oldLines.join('\n'),
      newBlock: newLines.join('\n'),
      rawSection: rawLines.join('\n'),
    });
    curPath = null;
    oldLines = [];
    newLines = [];
    rawLines = [];
  };

  for (const line of lines) {
    const updateMatch = line.match(/^\*\*\* Update File:\s*(.+)$/);
    const addMatch = line.match(/^\*\*\* Add File:\s*(.+)$/);
    const deleteMatch = line.match(/^\*\*\* Delete File:\s*(.+)$/);
    if (updateMatch || addMatch || deleteMatch) {
      flush();
      if (addMatch) {
        curPath = addMatch[1].trim();
        curOp = 'create';
      } else if (deleteMatch) {
        curPath = deleteMatch[1].trim();
        curOp = 'delete';
      } else if (updateMatch) {
        curPath = updateMatch[1].trim();
        curOp = 'edit';
      }
      rawLines.push(line);
      continue;
    }
    if (line.startsWith('*** Begin Patch') || line.startsWith('*** End Patch')) {
      continue;
    }
    if (!curPath) continue;
    rawLines.push(line);
    if (line.startsWith('@@') || line.startsWith('--- ') || line.startsWith('+++ ')) {
      continue;
    }
    if (line.startsWith('-')) {
      oldLines.push(line.slice(1));
    } else if (line.startsWith('+')) {
      newLines.push(line.slice(1));
    } else if (line.startsWith(' ')) {
      oldLines.push(line.slice(1));
      newLines.push(line.slice(1));
    }
  }
  flush();
  return results;
}

/**
 * Applies a snippet replacement onto a full file content.
 * Supports exact match first, then indentation-normalized match (tabs vs spaces).
 */
function applySnippetToContent(
  fullContent: string,
  oldSnippet: string,
  newSnippet: string
): { content: string; matched: boolean } {
  if (!oldSnippet) {
    return { content: newSnippet, matched: true };
  }
  if (fullContent.includes(oldSnippet)) {
    return { content: fullContent.replace(oldSnippet, newSnippet), matched: true };
  }
  // Try whitespace-normalized line matching (e.g., tabs in Go file vs 4 spaces in patch)
  const fileLines = fullContent.split('\n');
  const oldLines = oldSnippet.split('\n');
  const norm = (s: string) => s.replace(/\t/g, '    ').trimEnd();
  const normOld = oldLines.map(norm);

  for (let i = 0; i <= fileLines.length - oldLines.length; i++) {
    let ok = true;
    for (let j = 0; j < oldLines.length; j++) {
      if (norm(fileLines[i + j]) !== normOld[j]) {
        ok = false;
        break;
      }
    }
    if (ok) {
      const usesTabs = fileLines.slice(i, i + oldLines.length).some((l) => l.startsWith('\t'));
      const replacementLines = newSnippet.split('\n').map((l) => {
        if (!usesTabs) return l;
        return l.replace(/^( {4})+/g, (m) => '\t'.repeat(m.length / 4));
      });
      const merged = [
        ...fileLines.slice(0, i),
        ...replacementLines,
        ...fileLines.slice(i + oldLines.length),
      ];
      return { content: merged.join('\n'), matched: true };
    }
  }
  return { content: newSnippet, matched: false };
}

interface TrackedFile {
  path: string;
  initialContent: string;
  hasInitialBaseline: boolean;
  currentContent: string;
  createdByAgent: boolean;
  deletedByAgent: boolean;
  readCount: number;
  editCount: number;
  isPartial: boolean;
  provenance: FileProvenance;
  confidence: FileConfidence;
  verifiedStatus: VerifiedStatus;
  verifiedDiskContent?: string;
  firstMsgRef: string;
  lastMsgRef: string;
  lastStepIndex: number;
  events: FileActivityEvent[];
}

export function buildMockChangesReport(ir: TrialIR): ChangesReport {
  // Collect all messages across conversations in chronological order
  const allMessages: Array<{ msg: Message; order: number }> = [];
  let orderCounter = 0;
  for (const conv of ir.conversations) {
    for (const seg of conv.segments) {
      for (const msg of seg.messages) {
        allMessages.push({ msg, order: orderCounter++ });
      }
    }
  }

  allMessages.sort((a, b) => {
    const ta = a.msg.ts ? Date.parse(a.msg.ts) : NaN;
    const tb = b.msg.ts ? Date.parse(b.msg.ts) : NaN;
    if (!Number.isNaN(ta) && !Number.isNaN(tb) && ta !== tb) return ta - tb;
    return a.order - b.order;
  });

  // Index tool_result blocks by tool_call_id
  const toolResults = new Map<string, ContentBlock>();
  for (const { msg } of allMessages) {
    for (const block of msg.blocks) {
      if (block.type === 'tool_result' && block.tool_call_id) {
        toolResults.set(block.tool_call_id, block);
      }
    }
  }

  const fileMap = new Map<string, TrackedFile>();
  const steps: ChangeStep[] = [];

  const getOrCreateFile = (path: string, msgRef: string): TrackedFile => {
    let f = fileMap.get(path);
    if (!f) {
      f = {
        path,
        initialContent: '',
        hasInitialBaseline: false,
        currentContent: '',
        createdByAgent: false,
        deletedByAgent: false,
        readCount: 0,
        editCount: 0,
        isPartial: false,
        provenance: 'declared',
        confidence: 'exact',
        verifiedStatus: 'unverified',
        firstMsgRef: msgRef,
        lastMsgRef: msgRef,
        lastStepIndex: 0,
        events: [],
      };
      fileMap.set(path, f);
    }
    return f;
  };

  for (const { msg } of allMessages) {
    for (const block of msg.blocks) {
      if (block.type !== 'tool_use') continue;
      const toolName = block.tool_name || 'tool';
      const norm = toolName.toLowerCase();
      const input =
        block.tool_input && typeof block.tool_input === 'object'
          ? (block.tool_input as Record<string, unknown>)
          : null;
      const resultBlock = block.tool_call_id ? toolResults.get(block.tool_call_id) : undefined;
      const isErr = Boolean(resultBlock?.is_error);

      // 1. Read / read_file
      if (norm === 'read' || norm === 'read_file') {
        const path = String(input?.file_path ?? input?.path ?? '').trim();
        if (!path) continue;
        const f = getOrCreateFile(path, msg.ref);
        f.readCount++;
        f.lastMsgRef = msg.ref;
        const contentStr = typeof resultBlock?.content === 'string' ? resultBlock.content : '';
        if (contentStr && !f.hasInitialBaseline && f.editCount === 0) {
          f.initialContent = contentStr;
          f.currentContent = contentStr;
          f.hasInitialBaseline = true;
          f.provenance = 'observed';
        }
        const lineCount = contentStr ? contentStr.split('\n').length : 0;
        f.events.push({
          msg_ref: msg.ref,
          conv_id: msg.conv_id,
          turn: msg.turn,
          tool_name: toolName,
          op: 'read',
          provenance: contentStr ? 'observed' : 'declared',
          summary: lineCount > 0 ? `Read ${path} (${lineCount} lines)` : `Read ${path}`,
        });
        continue;
      }

      // 2. Grep: infer read-only reference for matched files not already read (e.g., tests/test_ssrf.py)
      if (norm === 'grep' && typeof resultBlock?.content === 'string') {
        const matchedPaths = new Set<string>();
        for (const line of resultBlock.content.split('\n')) {
          const m = line.match(/^([A-Za-z0-9_./-]+\.[A-Za-z0-9]+):\d+:/);
          if (m) matchedPaths.add(m[1]);
        }
        for (const mp of matchedPaths) {
          if (!fileMap.has(mp)) {
            const f = getOrCreateFile(mp, msg.ref);
            f.readCount++;
            f.provenance = 'inferred';
            f.confidence = 'partial';
            f.events.push({
              msg_ref: msg.ref,
              conv_id: msg.conv_id,
              turn: msg.turn,
              tool_name: toolName,
              op: 'read',
              provenance: 'inferred',
              summary: `Matched in Grep search (${String(input?.pattern ?? '')})`,
            });
          }
        }
        continue;
      }

      // 3. Write / write_file
      if (norm === 'write' || norm === 'write_file') {
        const path = String(input?.file_path ?? input?.path ?? '').trim();
        const content = typeof input?.content === 'string' ? input.content : '';
        if (!path) continue;
        const f = getOrCreateFile(path, msg.ref);
        const isCreate = !f.hasInitialBaseline && f.editCount === 0 && f.readCount === 0;
        const op: FileOpKind = isCreate ? 'create' : 'write';
        const stepBefore = f.currentContent;
        const stepAfter = isErr ? stepBefore : content;

        if (!isErr) {
          if (isCreate) {
            f.createdByAgent = true;
            f.initialContent = '';
            f.hasInitialBaseline = true;
          }
          f.currentContent = stepAfter;
          f.deletedByAgent = false;
          f.editCount++;
          f.provenance = 'observed';
          f.confidence = 'exact';
        }

        const stepIdx = steps.length + 1;
        f.lastMsgRef = msg.ref;
        f.lastStepIndex = stepIdx;

        const stepStats = countDiffStats(stepBefore, stepAfter);
        const cumStats = countDiffStats(f.initialContent, f.currentContent);
        const stepPatch = buildUnifiedPatch(path, stepBefore, stepAfter, op);
        const cumPatch = buildUnifiedPatch(
          path,
          f.initialContent,
          f.currentContent,
          f.createdByAgent ? 'create' : 'write'
        );

        const summary = isErr
          ? `Failed to write ${path}`
          : isCreate
            ? `Create ${path} (+${stepStats.additions} lines)`
            : `Overwrite ${path} (+${stepStats.additions} / -${stepStats.deletions})`;

        steps.push({
          step_index: stepIdx,
          conv_id: msg.conv_id,
          msg_ref: msg.ref,
          seq: msg.seq,
          turn: msg.turn,
          ts: msg.ts,
          tool_name: toolName,
          path,
          op,
          provenance: f.provenance,
          confidence: f.confidence,
          is_partial: f.isPartial,
          is_error: isErr,
          summary,
          step_before: stepBefore,
          step_after: stepAfter,
          cum_before: f.initialContent,
          cum_after: f.currentContent,
          step_additions: stepStats.additions,
          step_deletions: stepStats.deletions,
          cum_additions: cumStats.additions,
          cum_deletions: cumStats.deletions,
          step_patch: stepPatch,
          cum_patch: cumPatch,
        });

        f.events.push({
          msg_ref: msg.ref,
          conv_id: msg.conv_id,
          turn: msg.turn,
          step_index: stepIdx,
          tool_name: toolName,
          op,
          provenance: f.provenance,
          summary,
          additions: stepStats.additions,
          deletions: stepStats.deletions,
        });
        continue;
      }

      // 4. Edit / edit_file / str_replace_editor
      if (norm === 'edit' || norm === 'edit_file' || norm === 'str_replace_editor') {
        let path = String(input?.file_path ?? input?.path ?? input?.file ?? '').trim();
        if (!path && block.tool_input_raw) {
          const m = block.tool_input_raw.match(/"file_path"\s*:\s*"([^"]+)"/);
          if (m) path = m[1];
        }
        if (!path) continue;

        const oldStr =
          typeof input?.old_string === 'string'
            ? input.old_string
            : typeof input?.old_str === 'string'
              ? input.old_str
              : typeof input?.old_text === 'string'
                ? input.old_text
                : null;
        const newStr =
          typeof input?.new_string === 'string'
            ? input.new_string
            : typeof input?.new_str === 'string'
              ? input.new_str
              : typeof input?.new_text === 'string'
                ? input.new_text
                : null;

        const f = getOrCreateFile(path, msg.ref);

        // Handle malformed / failed edit cleanly
        if (isErr || oldStr === null || newStr === null) {
          const stepIdx = steps.length + 1;
          f.lastMsgRef = msg.ref;
          const summary = `Edit ${path} failed (${
            typeof resultBlock?.content === 'string' ? resultBlock.content : 'tool error'
          })`;
          steps.push({
            step_index: stepIdx,
            conv_id: msg.conv_id,
            msg_ref: msg.ref,
            seq: msg.seq,
            turn: msg.turn,
            ts: msg.ts,
            tool_name: toolName,
            path,
            op: 'edit',
            provenance: 'declared',
            confidence: 'unknown',
            is_partial: true,
            is_error: true,
            summary,
            step_before: f.currentContent,
            step_after: f.currentContent,
            cum_before: f.initialContent,
            cum_after: f.currentContent,
            step_additions: 0,
            step_deletions: 0,
            cum_additions: 0,
            cum_deletions: 0,
            step_patch: '',
            cum_patch: '',
          });
          f.events.push({
            msg_ref: msg.ref,
            conv_id: msg.conv_id,
            turn: msg.turn,
            step_index: stepIdx,
            tool_name: toolName,
            op: 'edit',
            provenance: 'declared',
            summary,
          });
          continue;
        }

        let stepBefore: string;
        let stepAfter: string;

        if (f.hasInitialBaseline) {
          stepBefore = f.currentContent;
          const applied = applySnippetToContent(f.currentContent, oldStr, newStr);
          stepAfter = applied.content;
          f.currentContent = stepAfter;
          f.confidence = applied.matched ? 'exact' : 'partial';
          if (!applied.matched) f.isPartial = true;
        } else {
          // No prior Read — reconstruct snippet-only partial diff
          f.initialContent = oldStr;
          f.hasInitialBaseline = true;
          f.currentContent = newStr;
          f.isPartial = true;
          f.confidence = 'partial';
          f.provenance = 'declared';
          stepBefore = oldStr;
          stepAfter = newStr;
        }

        f.editCount++;
        const stepIdx = steps.length + 1;
        f.lastMsgRef = msg.ref;
        f.lastStepIndex = stepIdx;

        const stepStats = countDiffStats(stepBefore, stepAfter);
        const cumStats = countDiffStats(f.initialContent, f.currentContent);
        const stepPatch = buildUnifiedPatch(path, stepBefore, stepAfter, 'edit');
        const cumPatch = buildUnifiedPatch(path, f.initialContent, f.currentContent, 'edit');
        const summary = `Edit ${path} (+${stepStats.additions} / -${stepStats.deletions})`;

        steps.push({
          step_index: stepIdx,
          conv_id: msg.conv_id,
          msg_ref: msg.ref,
          seq: msg.seq,
          turn: msg.turn,
          ts: msg.ts,
          tool_name: toolName,
          path,
          op: 'edit',
          provenance: f.provenance,
          confidence: f.confidence,
          is_partial: f.isPartial,
          is_error: false,
          summary,
          step_before: stepBefore,
          step_after: stepAfter,
          cum_before: f.initialContent,
          cum_after: f.currentContent,
          step_additions: stepStats.additions,
          step_deletions: stepStats.deletions,
          cum_additions: cumStats.additions,
          cum_deletions: cumStats.deletions,
          step_patch: stepPatch,
          cum_patch: cumPatch,
        });

        f.events.push({
          msg_ref: msg.ref,
          conv_id: msg.conv_id,
          turn: msg.turn,
          step_index: stepIdx,
          tool_name: toolName,
          op: 'edit',
          provenance: f.provenance,
          summary,
          additions: stepStats.additions,
          deletions: stepStats.deletions,
        });
        continue;
      }

      // 5. apply_patch
      if (norm === 'apply_patch') {
        const patchText =
          typeof input?.patch === 'string'
            ? input.patch
            : typeof input?.input === 'string'
              ? input.input
              : block.tool_input_raw || '';
        if (!patchText) continue;

        const parsedFiles = parseApplyPatch(patchText);
        for (const pf of parsedFiles) {
          const f = getOrCreateFile(pf.path, msg.ref);
          let stepBefore = f.currentContent;
          let stepAfter = f.currentContent;

          if (!isErr) {
            if (pf.op === 'create') {
              f.createdByAgent = true;
              f.initialContent = '';
              f.hasInitialBaseline = true;
              stepBefore = '';
              stepAfter = pf.newBlock;
              f.currentContent = stepAfter;
              f.provenance = 'observed';
              f.confidence = 'exact';
            } else if (pf.op === 'delete') {
              stepBefore = f.currentContent || pf.oldBlock;
              if (!f.hasInitialBaseline) {
                f.initialContent = stepBefore;
                f.hasInitialBaseline = true;
              }
              stepAfter = '';
              f.currentContent = '';
              f.deletedByAgent = true;
              f.confidence = 'exact';
            } else if (f.hasInitialBaseline) {
              stepBefore = f.currentContent;
              const applied = applySnippetToContent(f.currentContent, pf.oldBlock, pf.newBlock);
              stepAfter = applied.content;
              f.currentContent = stepAfter;
              f.confidence = applied.matched ? 'exact' : 'partial';
              if (!applied.matched) f.isPartial = true;
            } else {
              f.initialContent = pf.oldBlock;
              f.hasInitialBaseline = true;
              f.currentContent = pf.newBlock;
              f.isPartial = true;
              f.confidence = 'partial';
              f.provenance = 'declared';
              stepBefore = pf.oldBlock;
              stepAfter = pf.newBlock;
            }
            f.editCount++;
          }

          const stepIdx = steps.length + 1;
          f.lastMsgRef = msg.ref;
          f.lastStepIndex = stepIdx;

          const stepStats = countDiffStats(stepBefore, stepAfter);
          const cumStats = countDiffStats(f.initialContent, f.currentContent);
          const stepPatch = buildUnifiedPatch(pf.path, stepBefore, stepAfter, pf.op);
          const cumPatch = buildUnifiedPatch(
            pf.path,
            f.initialContent,
            f.currentContent,
            f.createdByAgent ? 'create' : f.deletedByAgent ? 'delete' : 'edit'
          );
          const summary = `apply_patch ${pf.path} (+${stepStats.additions} / -${stepStats.deletions})`;

          steps.push({
            step_index: stepIdx,
            conv_id: msg.conv_id,
            msg_ref: msg.ref,
            seq: msg.seq,
            turn: msg.turn,
            ts: msg.ts,
            tool_name: toolName,
            path: pf.path,
            op: pf.op,
            provenance: f.provenance,
            confidence: f.confidence,
            is_partial: f.isPartial,
            is_error: isErr,
            summary,
            step_before: stepBefore,
            step_after: stepAfter,
            cum_before: f.initialContent,
            cum_after: f.currentContent,
            step_additions: stepStats.additions,
            step_deletions: stepStats.deletions,
            cum_additions: cumStats.additions,
            cum_deletions: cumStats.deletions,
            step_patch: stepPatch,
            cum_patch: cumPatch,
          });

          f.events.push({
            msg_ref: msg.ref,
            conv_id: msg.conv_id,
            turn: msg.turn,
            step_index: stepIdx,
            tool_name: toolName,
            op: pf.op,
            provenance: f.provenance,
            summary,
            additions: stepStats.additions,
            deletions: stepStats.deletions,
          });
        }
      }
    }
  }

  // Enrich mock trials with realistic workspace verification signals for demo showcase
  let hasWorkspaceVerify = false;
  if (ir.summary.id === 'tr_001_passed' || ir.summary.id === 'tr_003_passed') {
    hasWorkspaceVerify = true;
    for (const f of fileMap.values()) {
      if (f.editCount > 0) {
        f.verifiedStatus = 'verified';
        f.provenance = 'verified';
        f.verifiedDiskContent = f.currentContent;
      }
    }
  } else if (ir.summary.id === 'tr_002_failed') {
    hasWorkspaceVerify = true;
    const guard = fileMap.get('services/fetcher/url_guard.py');
    if (guard) {
      guard.verifiedStatus = 'diverged';
      guard.confidence = 'stale';
      guard.verifiedDiskContent = `${guard.currentContent}\n    # Workspace hotfix residue from shell redirection\n    if host.startswith("169.254."):\n        return False`;
    }
  }

  // Build final FileChangeSummary list
  const files: FileChangeSummary[] = [];
  let mutatedFiles = 0;
  let readOnlyFiles = 0;
  let totalAdditions = 0;
  let totalDeletions = 0;
  const fullPatches: string[] = [];

  for (const f of fileMap.values()) {
    let status: FileChangeStatus;
    if (f.editCount === 0) {
      status = 'read_only';
      readOnlyFiles++;
    } else if (f.createdByAgent && f.deletedByAgent) {
      status = 'created_then_deleted';
      mutatedFiles++;
    } else if (f.createdByAgent) {
      status = 'created';
      mutatedFiles++;
    } else if (f.deletedByAgent) {
      status = 'deleted';
      mutatedFiles++;
    } else {
      status = 'modified';
      mutatedFiles++;
    }

    const stats =
      status === 'read_only'
        ? { additions: 0, deletions: 0 }
        : countDiffStats(f.initialContent, f.currentContent);

    totalAdditions += stats.additions;
    totalDeletions += stats.deletions;

    const finalPatch =
      status === 'read_only'
        ? ''
        : buildUnifiedPatch(
            f.path,
            f.initialContent,
            f.currentContent,
            status === 'created' ? 'create' : status === 'deleted' ? 'delete' : 'edit'
          );

    if (finalPatch) fullPatches.push(finalPatch);

    files.push({
      path: f.path,
      status,
      provenance: f.provenance,
      confidence: f.confidence,
      verified_status: f.verifiedStatus,
      is_partial: f.isPartial || undefined,
      read_count: f.readCount,
      edit_count: f.editCount,
      first_msg_ref: f.firstMsgRef,
      last_msg_ref: f.lastMsgRef,
      last_step_index: f.lastStepIndex,
      additions: stats.additions,
      deletions: stats.deletions,
      initial_content: f.initialContent,
      final_content: f.currentContent,
      verified_disk_content: f.verifiedDiskContent,
      final_patch: finalPatch,
      events: f.events,
    });
  }

  // Sort mutated files first, then by path
  files.sort((a, b) => {
    const aMut = a.status === 'read_only' ? 1 : 0;
    const bMut = b.status === 'read_only' ? 1 : 0;
    if (aMut !== bMut) return aMut - bMut;
    return a.path.localeCompare(b.path);
  });

  return {
    trial_id: ir.summary.id,
    total_steps: steps.length,
    mutated_files: mutatedFiles,
    read_only_files: readOnlyFiles,
    total_additions: totalAdditions,
    total_deletions: totalDeletions,
    has_workspace_verify: hasWorkspaceVerify,
    files,
    steps,
    full_patch: fullPatches.join('\n'),
  };
}

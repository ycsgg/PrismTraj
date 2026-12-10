import type { FileOpKind } from '../types/traj';
import { computeMyersDiff } from './format';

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

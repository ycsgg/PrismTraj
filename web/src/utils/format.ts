import type { DisplayStatus, Message, ContentBlock, MetricValue } from '../types/traj';

export function formatTokens(n?: number | null): string {
  if (n == null || Number.isNaN(n)) return '0';
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`;
  if (n >= 10_000) return `${(n / 1_000).toFixed(1)}k`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(2)}k`;
  return String(Math.round(n));
}

export function formatDuration(ms?: number | null): string {
  if (ms == null || Number.isNaN(ms)) return '—';
  if (ms < 1000) return `${Math.round(ms)}ms`;
  const sec = ms / 1000;
  if (sec < 60) return `${sec.toFixed(sec < 10 ? 2 : 1)}s`;
  const min = Math.floor(sec / 60);
  const rem = sec % 60;
  return `${min}m ${rem.toFixed(0)}s`;
}

export function formatCost(cost?: number | null, currency?: string): string {
  if (cost == null || Number.isNaN(cost)) return '—';
  const sym = currency === 'CNY' || currency === 'RMB' ? '¥' : '$';
  if (cost === 0) return `${sym}0.00`;
  if (cost < 0.001) return `${sym}${cost.toFixed(5)}`;
  if (cost < 0.1) return `${sym}${cost.toFixed(4)}`;
  return `${sym}${cost.toFixed(3)}`;
}

export function formatPct(val?: number | null, alreadyPercent = false): string {
  if (val == null || Number.isNaN(val)) return '—';
  const pct = alreadyPercent ? val : val * 100;
  return `${pct.toFixed(1)}%`;
}

export function formatBytes(bytes?: number | null): string {
  if (bytes == null) return '—';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export function hashStringDeterministic(s: string): number {
  let h = 2166136261;
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

export function getStatusClasses(status: DisplayStatus): {
  bg: string;
  text: string;
  dot: string;
  border: string;
} {
  switch (status) {
    case 'passed':
      return {
        bg: 'bg-emerald-500/12 dark:bg-emerald-500/18',
        text: 'text-emerald-700 dark:text-emerald-300',
        dot: 'bg-emerald-500',
        border: 'border-emerald-500/30',
      };
    case 'failed':
      return {
        bg: 'bg-rose-500/12 dark:bg-rose-500/18',
        text: 'text-rose-700 dark:text-rose-300',
        dot: 'bg-rose-500',
        border: 'border-rose-500/30',
      };
    case 'evaluated':
      return {
        bg: 'bg-teal-500/12 dark:bg-teal-500/18',
        text: 'text-teal-700 dark:text-teal-300',
        dot: 'bg-teal-500',
        border: 'border-teal-500/30',
      };
    case 'abandoned':
      return {
        bg: 'bg-amber-500/12 dark:bg-amber-500/18',
        text: 'text-amber-700 dark:text-amber-300',
        dot: 'bg-amber-500',
        border: 'border-amber-500/30',
      };
    case 'running':
      return {
        bg: 'bg-blue-500/12 dark:bg-blue-500/18',
        text: 'text-blue-700 dark:text-blue-300',
        dot: 'bg-blue-500',
        border: 'border-blue-500/30',
      };
    case 'pending_evaluation':
      return {
        bg: 'bg-indigo-500/12 dark:bg-indigo-500/18',
        text: 'text-indigo-700 dark:text-indigo-300',
        dot: 'bg-indigo-500',
        border: 'border-indigo-500/30',
      };
    case 'cancelled':
      return {
        bg: 'bg-slate-500/12 dark:bg-slate-500/20',
        text: 'text-slate-600 dark:text-slate-300',
        dot: 'bg-slate-400',
        border: 'border-slate-400/30',
      };
    default:
      return {
        bg: 'bg-slate-500/10',
        text: 'text-slate-600 dark:text-slate-400',
        dot: 'bg-slate-400',
        border: 'border-slate-400/30',
      };
  }
}

export function formatMetricValue(
  mv?: MetricValue | number | boolean | string | null
): string {
  if (mv === null || mv === undefined) return '—';
  if (typeof mv === 'boolean') return mv ? 'true' : 'false';
  if (typeof mv === 'number') {
    if (Number.isNaN(mv)) return '—';
    return formatMetricNumber(mv);
  }
  if (typeof mv === 'string') return mv || '—';

  const kind = (mv.kind || '').toLowerCase();
  if (kind === 'bool' || (mv.bool !== undefined && mv.number === undefined && !mv.text)) {
    return mv.bool ? 'true' : 'false';
  }
  if (mv.number !== undefined && mv.number !== null && !Number.isNaN(mv.number)) {
    const numStr = formatMetricNumber(mv.number);
    const unit = (mv.unit || '').trim();
    if (!unit) return numStr;
    if (unit === '%' || unit === 'x' || unit === '×') {
      return `${numStr}${unit}`;
    }
    return `${numStr} ${unit}`;
  }
  if (mv.text !== undefined && mv.text !== '') {
    return mv.text;
  }
  return '—';
}

function formatMetricNumber(n: number): string {
  if (Number.isInteger(n)) return String(n);
  const abs = Math.abs(n);
  if (abs >= 100) return n.toFixed(1).replace(/\.0$/, '');
  if (abs >= 1) return n.toFixed(2).replace(/\.?0+$/, '');
  return n.toFixed(3).replace(/\.?0+$/, '');
}

export function formatPrimaryMetricChip(
  name?: string | null,
  mv?: MetricValue | number | boolean | string | null,
  includeName = true
): string | null {
  if (mv === null || mv === undefined) return null;
  const valStr = formatMetricValue(mv);
  if (valStr === '—') return null;
  const trimmedName = (name || '').trim();
  if (includeName && trimmedName) {
    return `${trimmedName}: ${valStr}`;
  }
  return valStr;
}

export function blockToSearchText(b: ContentBlock): string {
  const parts: string[] = [];
  if (b.text) parts.push(b.text);
  if (b.tool_name) parts.push(b.tool_name);
  if (b.tool_call_id) parts.push(b.tool_call_id);
  if (b.tool_input_raw) {
    parts.push(b.tool_input_raw);
  } else if (b.tool_input !== undefined) {
    try {
      parts.push(typeof b.tool_input === 'string' ? b.tool_input : JSON.stringify(b.tool_input));
    } catch {
      // ignore
    }
  }
  if (b.content !== undefined) {
    try {
      parts.push(typeof b.content === 'string' ? b.content : JSON.stringify(b.content));
    } catch {
      // ignore
    }
  }
  if (b.tools_added?.length) parts.push(b.tools_added.join(' '));
  if (b.tools_removed?.length) parts.push(b.tools_removed.join(' '));
  return parts.join('\n');
}

export function messageToSearchText(m: Message): string {
  const parts: string[] = [m.ref, m.role, m.summary];
  if (m.model) parts.push(m.model);
  if (m.stop_reason) parts.push(m.stop_reason);
  for (const b of m.blocks) {
    parts.push(blockToSearchText(b));
  }
  if (m.linked_spans) {
    for (const s of m.linked_spans) {
      if (s.cmd) parts.push(s.cmd);
      if (s.url) parts.push(s.url);
      if (s.domain) parts.push(s.domain);
      if (s.stdout_preview) parts.push(s.stdout_preview);
      if (s.stderr_preview) parts.push(s.stderr_preview);
      if (s.action) parts.push(s.action);
    }
  }
  return parts.join('\n');
}

// --- Myers Line Diff Algorithm ---

export type DiffLineType = 'equal' | 'insert' | 'delete';

export interface DiffLine {
  type: DiffLineType;
  oldLine?: number;
  newLine?: number;
  text: string;
}

export interface DiffHunkChunk {
  kind: 'lines' | 'collapsed';
  lines: DiffLine[];
}

export function computeMyersDiff(oldText: string, newText: string): DiffLine[] {
  const a = oldText.length === 0 ? [] : oldText.split('\n');
  const b = newText.length === 0 ? [] : newText.split('\n');
  const n = a.length;
  const m = b.length;

  // Guard for very large files: fallback to simple LCS/prefix-suffix diff
  if (n + m > 2000) {
    const out: DiffLine[] = [];
    a.forEach((line, i) => out.push({ type: 'delete', oldLine: i + 1, text: line }));
    b.forEach((line, i) => out.push({ type: 'insert', newLine: i + 1, text: line }));
    return out;
  }

  const max = n + m;
  const offset = max;
  const v = new Int32Array(2 * max + 1);
  const trace: Int32Array[] = [];

  for (let d = 0; d <= max; d++) {
    trace.push(v.slice());
    for (let k = -d; k <= d; k += 2) {
      let x: number;
      if (k === -d || (k !== d && v[offset + k - 1] < v[offset + k + 1])) {
        x = v[offset + k + 1];
      } else {
        x = v[offset + k - 1] + 1;
      }
      let y = x - k;
      while (x < n && y < m && a[x] === b[y]) {
        x++;
        y++;
      }
      v[offset + k] = x;
      if (x >= n && y >= m) {
        return backtrackMyers(a, b, trace, offset, d);
      }
    }
  }
  return [];
}

function backtrackMyers(
  a: string[],
  b: string[],
  trace: Int32Array[],
  offset: number,
  maxD: number
): DiffLine[] {
  let x = a.length;
  let y = b.length;
  const ops: DiffLine[] = [];

  for (let d = maxD; d > 0; d--) {
    const prevV = trace[d];
    const k = x - y;
    let prevK: number;
    if (k === -d || (k !== d && prevV[offset + k - 1] < prevV[offset + k + 1])) {
      prevK = k + 1;
    } else {
      prevK = k - 1;
    }
    const prevX = prevV[offset + prevK];
    const prevY = prevX - prevK;

    while (x > prevX && y > prevY) {
      ops.push({ type: 'equal', oldLine: x, newLine: y, text: a[x - 1] });
      x--;
      y--;
    }
    if (x === prevX) {
      ops.push({ type: 'insert', newLine: y, text: b[y - 1] });
      y--;
    } else {
      ops.push({ type: 'delete', oldLine: x, text: a[x - 1] });
      x--;
    }
  }

  while (x > 0 && y > 0) {
    ops.push({ type: 'equal', oldLine: x, newLine: y, text: a[x - 1] });
    x--;
    y--;
  }
  while (x > 0) {
    ops.push({ type: 'delete', oldLine: x, text: a[x - 1] });
    x--;
  }
  while (y > 0) {
    ops.push({ type: 'insert', newLine: y, text: b[y - 1] });
    y--;
  }

  return ops.reverse();
}

export function collapseDiffContext(lines: DiffLine[], contextRadius = 2): DiffHunkChunk[] {
  const isChange = lines.map((l) => l.type !== 'equal');
  const keep = new Array<boolean>(lines.length).fill(false);

  for (let i = 0; i < lines.length; i++) {
    if (isChange[i]) {
      const start = Math.max(0, i - contextRadius);
      const end = Math.min(lines.length - 1, i + contextRadius);
      for (let j = start; j <= end; j++) keep[j] = true;
    }
  }

  const chunks: DiffHunkChunk[] = [];
  let i = 0;
  while (i < lines.length) {
    if (keep[i]) {
      const group: DiffLine[] = [];
      while (i < lines.length && keep[i]) {
        group.push(lines[i]);
        i++;
      }
      chunks.push({ kind: 'lines', lines: group });
    } else {
      const hidden: DiffLine[] = [];
      while (i < lines.length && !keep[i]) {
        hidden.push(lines[i]);
        i++;
      }
      if (hidden.length <= 2) {
        chunks.push({ kind: 'lines', lines: hidden });
      } else {
        chunks.push({ kind: 'collapsed', lines: hidden });
      }
    }
  }
  return chunks;
}

export interface SplitRow {
  left?: DiffLine;
  right?: DiffLine;
}

export function pairSplitRows(lines: DiffLine[]): SplitRow[] {
  const rows: SplitRow[] = [];
  let i = 0;
  while (i < lines.length) {
    const cur = lines[i];
    if (cur.type === 'equal') {
      rows.push({ left: cur, right: cur });
      i++;
      continue;
    }
    const dels: DiffLine[] = [];
    const ins: DiffLine[] = [];
    while (i < lines.length && lines[i].type !== 'equal') {
      if (lines[i].type === 'delete') dels.push(lines[i]);
      else ins.push(lines[i]);
      i++;
    }
    const maxLen = Math.max(dels.length, ins.length);
    for (let k = 0; k < maxLen; k++) {
      rows.push({ left: dels[k], right: ins[k] });
    }
  }
  return rows;
}

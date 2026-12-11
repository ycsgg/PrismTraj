import type {
  ConvAnnotation,
  Conversation,
  Message,
  TrialCuration,
  TrialIR,
  VirtualLane,
} from '../types/traj';

export interface ParsedEvidenceRef {
  raw: string;
  trialId?: string;
  convId?: string;
  msgRef?: string;
  endMsgRef?: string;
  blockIndex?: number;
  kind?: 'trial' | 'message' | 'block' | 'range' | 'turn' | 'diff' | 'step' | 'tool';
  turn?: number;
  diffPath?: string;
  stepIndex?: number;
  toolName?: string;
}

/**
 * Parses `ev:<trial>@[<conv_id>:]<msg_ref>[#b<n>]` (and typed variants like turn:/diff:/step:/tool:)
 * matching internal/tools/evidence.go ParseRef.
 */
export function parseEvidenceRef(raw: string): ParsedEvidenceRef | null {
  let s = raw.trim();
  if (!s) return null;
  if (s.startsWith('prismtraj://')) {
    s = s.slice('prismtraj://'.length);
  }
  if (!s.startsWith('ev:')) {
    // Graceful fallback if a raw conv_id:msg_ref or msg_ref was passed directly
    const colonIdx = s.indexOf(':');
    if (colonIdx > 0 && !s.startsWith('m/')) {
      return {
        raw: s,
        kind: 'message',
        convId: s.slice(0, colonIdx).trim(),
        msgRef: s.slice(colonIdx + 1).trim(),
      };
    }
    return { raw: s, kind: 'message', msgRef: s };
  }

  const body = s.slice(3).trim();
  if (!body) return null;

  const atIdx = body.indexOf('@');
  if (atIdx < 0) {
    return { raw: `ev:${body}`, kind: 'trial', trialId: body };
  }

  const trialId = body.slice(0, atIdx).trim();
  let target = body.slice(atIdx + 1).trim();
  if (!trialId || !target) return null;

  const out: ParsedEvidenceRef = {
    raw: `ev:${trialId}@${target}`,
    trialId,
  };

  if (target.startsWith('diff:')) {
    out.kind = 'diff';
    out.diffPath = target.slice('diff:'.length);
    return out;
  }
  if (target.startsWith('step:')) {
    const n = Number.parseInt(target.slice('step:'.length), 10);
    if (!Number.isNaN(n)) {
      out.kind = 'step';
      out.stepIndex = n;
    }
    return out;
  }
  if (target.startsWith('turn:')) {
    const n = Number.parseInt(target.slice('turn:'.length), 10);
    if (!Number.isNaN(n)) {
      out.kind = 'turn';
      out.turn = n;
    }
    return out;
  }
  if (target.startsWith('tool:')) {
    out.kind = 'tool';
    out.toolName = target.slice('tool:'.length);
    return out;
  }

  // Optional conversation namespace prefix: <conv_id>:<msg_target>
  const colonIdx = target.indexOf(':');
  if (colonIdx > 0) {
    const prefix = target.slice(0, colonIdx).trim();
    const rest = target.slice(colonIdx + 1).trim();
    if (prefix && rest) {
      out.convId = prefix;
      target = rest;
    }
  }

  if (target.includes('..')) {
    const [startRef, endRef] = target.split('..', 2);
    out.kind = 'range';
    out.msgRef = startRef.trim();
    out.endMsgRef = endRef?.trim();
    return out;
  }

  const blockMarker = target.indexOf('#b');
  if (blockMarker > 0) {
    const msgRef = target.slice(0, blockMarker).trim();
    const idx = Number.parseInt(target.slice(blockMarker + 2), 10);
    out.kind = 'block';
    out.msgRef = msgRef;
    if (!Number.isNaN(idx)) out.blockIndex = idx;
    return out;
  }

  out.kind = 'message';
  out.msgRef = target;
  return out;
}

export function formatShortEvidenceRef(raw: string): string {
  const parsed = parseEvidenceRef(raw);
  if (!parsed) return raw;
  if (parsed.kind === 'diff' && parsed.diffPath) return `diff:${parsed.diffPath}`;
  if (parsed.kind === 'turn' && parsed.turn !== undefined) return `T${parsed.turn}`;
  if (parsed.kind === 'step' && parsed.stepIndex !== undefined) return `step:${parsed.stepIndex}`;
  if (parsed.kind === 'tool' && parsed.toolName) return `tool:${parsed.toolName}`;
  const base = parsed.msgRef ?? parsed.raw;
  const withBlock = parsed.blockIndex !== undefined ? `${base}#b${parsed.blockIndex}` : base;
  return parsed.convId ? `${parsed.convId}:${withBlock}` : withBlock;
}

function parseTsMs(ts?: string): number | null {
  if (!ts) return null;
  const ms = Date.parse(ts);
  return Number.isNaN(ms) ? null : ms;
}

/**
 * Builds a client-side virtual Conversation from a VirtualLane's selectors over raw TrialIR conversations.
 * Sorted chronologically by (ts, turn, seq, seg_idx, msg_idx) with deduplication.
 */
export function buildVirtualLaneConversation(lane: VirtualLane, ir: TrialIR): Conversation {
  const convMap = new Map<string, Conversation>();
  for (const c of ir.conversations) {
    convMap.set(c.id, c);
  }

  const seen = new Set<string>();
  const collected: Message[] = [];

  for (const sel of lane.selectors ?? []) {
    const conv = convMap.get(sel.conv_id);
    if (!conv) continue;

    const segFilter =
      sel.segments && sel.segments.length > 0 ? new Set<number>(sel.segments) : null;
    const refFilter =
      sel.msg_refs && sel.msg_refs.length > 0 ? new Set<string>(sel.msg_refs) : null;
    const hasTurnRange = Array.isArray(sel.turn_range) && sel.turn_range.length > 0;
    const turnStart = hasTurnRange ? sel.turn_range![0] : undefined;
    const turnEnd =
      hasTurnRange && sel.turn_range!.length >= 2 ? sel.turn_range![1] : turnStart;

    for (const seg of conv.segments) {
      if (segFilter && !segFilter.has(seg.index)) continue;
      for (const msg of seg.messages) {
        if (hasTurnRange && turnStart !== undefined && turnEnd !== undefined) {
          if (typeof msg.turn !== 'number' || msg.turn < turnStart || msg.turn > turnEnd) {
            continue;
          }
        }
        if (refFilter && !refFilter.has(msg.ref)) continue;

        const dedupKey = `${msg.conv_id}:${msg.ref}`;
        if (seen.has(dedupKey)) continue;
        seen.add(dedupKey);
        collected.push(msg);
      }
    }
  }

  collected.sort((a, b) => {
    const tsA = parseTsMs(a.ts);
    const tsB = parseTsMs(b.ts);
    if (tsA !== null && tsB !== null && tsA !== tsB) return tsA - tsB;
    if (a.ts && b.ts && a.ts !== b.ts) return a.ts.localeCompare(b.ts);

    const turnA = typeof a.turn === 'number' ? a.turn : Number.MAX_SAFE_INTEGER;
    const turnB = typeof b.turn === 'number' ? b.turn : Number.MAX_SAFE_INTEGER;
    if (turnA !== turnB) return turnA - turnB;

    const seqA = typeof a.seq === 'number' ? a.seq : Number.MAX_SAFE_INTEGER;
    const seqB = typeof b.seq === 'number' ? b.seq : Number.MAX_SAFE_INTEGER;
    if (seqA !== seqB) return seqA - seqB;

    if (a.conv_id !== b.conv_id) return a.conv_id.localeCompare(b.conv_id);
    if (a.seg_idx !== b.seg_idx) return a.seg_idx - b.seg_idx;
    return a.msg_idx - b.msg_idx;
  });

  return {
    id: `lane:${lane.lane_id}`,
    title: lane.title,
    is_main: false,
    agent_role: lane.role_tag,
    message_count: collected.length,
    segments: [
      {
        index: 0,
        boundary_kind: 'initial',
        messages: collected,
      },
    ],
  };
}

export interface UnifiedSessionItem {
  key: string;
  kind: 'conv' | 'lane';
  id: string;
  title: string;
  roleTag?: string;
  taskId?: string;
  taskTitle?: string;
  summary?: string;
  messageCount: number;
  segmentCount: number;
  badgeText?: string; // e.g. AI 拆分 | AI 拼接 | 已拆分原会话
  subtitleId?: string;
  tooltip: string;
  sortOrder: number;
  isAux: boolean;
  lane?: VirtualLane;
  conv?: Conversation;
}

export interface UnifiedSessionLabels {
  mainConv: string;
  splitBadge: string;
  mergedBadge: string;
  supersededBadge: string;
  statelessRuns: string;
}

function roleWeight(role?: string): number {
  const r = (role ?? '').toLowerCase();
  if (r.includes('exec') || r.includes('worker')) return 10;
  if (r.includes('coord') || r.includes('plan')) return 20;
  if (r.includes('review')) return 30;
  if (r.includes('verif') || r.includes('result')) return 40;
  if (r.includes('know')) return 50;
  return 60;
}

/**
 * Builds the unified curated/raw session list shared between LeftSidebar and RightSummaryPanel.
 * In Curated mode, combines virtual_lanes (split/merge) + non-superseded curated conversations,
 * auto-folding hide_by_default aux convs and raw convs superseded by split/merge lanes into auxItems.
 */
export function buildUnifiedSessions(
  ir: TrialIR | null,
  curation: TrialCuration | null,
  isCurated: boolean,
  labels: UnifiedSessionLabels
): { primaryItems: UnifiedSessionItem[]; auxItems: UnifiedSessionItem[] } {
  if (!ir) {
    return { primaryItems: [], auxItems: [] };
  }

  if (!isCurated || !curation) {
    const rawList: UnifiedSessionItem[] = ir.conversations.map((conv, idx) => ({
      key: `conv:${conv.id}`,
      kind: 'conv',
      id: conv.id,
      title: conv.is_main
        ? labels.mainConv
        : conv.title && conv.title !== conv.id
          ? `${conv.id} · ${conv.title}`
          : conv.id,
      messageCount: conv.message_count,
      segmentCount: conv.segments.length,
      tooltip: conv.id,
      sortOrder: conv.is_main ? -100 : idx,
      isAux: false,
      conv,
    }));
    return { primaryItems: rawList, auxItems: [] };
  }

  const taskTitleById = new Map<string, string>();
  for (const ann of Object.values(curation.conversations ?? {})) {
    if (ann.task_id && ann.task_title && !taskTitleById.has(ann.task_id)) {
      taskTitleById.set(ann.task_id, ann.task_title);
    }
  }
  for (const node of curation.topology?.nodes ?? []) {
    if (node.node_id && node.title && !taskTitleById.has(node.node_id)) {
      taskTitleById.set(node.node_id, node.title);
    }
  }

  const supersededConvIds = new Set<string>();
  const laneItems: UnifiedSessionItem[] = [];
  for (let i = 0; i < (curation.virtual_lanes ?? []).length; i++) {
    const lane = curation.virtual_lanes![i];
    const built = buildVirtualLaneConversation(lane, ir);
    const sourceIds = Array.from(new Set((lane.selectors ?? []).map((s) => s.conv_id)));
    if (lane.mode === 'split' || lane.mode === 'merge') {
      for (const sid of sourceIds) supersededConvIds.add(sid);
    }
    const badgeText =
      lane.mode === 'split'
        ? labels.splitBadge
        : lane.mode === 'merge'
          ? labels.mergedBadge
          : undefined;
    const tip = [
      lane.summary,
      sourceIds.length > 0 ? `来源: ${sourceIds.join(', ')}` : null,
      lane.task_id ? `Task: ${lane.task_id}` : null,
    ]
      .filter(Boolean)
      .join('\n');

    laneItems.push({
      key: `lane:${lane.lane_id}`,
      kind: 'lane',
      id: lane.lane_id,
      title: lane.title,
      roleTag: lane.role_tag,
      taskId: lane.task_id,
      taskTitle: lane.task_id ? taskTitleById.get(lane.task_id) : undefined,
      summary: lane.summary,
      messageCount: built.message_count,
      segmentCount: built.segments.length,
      badgeText,
      subtitleId: sourceIds.length === 1 ? sourceIds[0] : undefined,
      tooltip: tip || lane.title,
      sortOrder: -20 + i,
      isAux: false,
      lane,
    });
  }

  const primary: UnifiedSessionItem[] = [...laneItems];
  const aux: UnifiedSessionItem[] = [];

  ir.conversations.forEach((conv, origIdx) => {
    const ann: ConvAnnotation | undefined = curation.conversations?.[conv.id];
    const isSuperseded = supersededConvIds.has(conv.id);
    const isAux = Boolean(ann?.hide_by_default) || isSuperseded;

    let sortOrder = 1000 + origIdx;
    if (ann && typeof ann.order === 'number' && ann.order !== 0) {
      sortOrder = ann.order;
    } else if (curation.logical_main_conv_id && conv.id === curation.logical_main_conv_id) {
      sortOrder = -100;
    } else if (conv.is_main) {
      sortOrder = -50;
    } else if (ann?.role_tag) {
      sortOrder = roleWeight(ann.role_tag) * 10 + origIdx;
    }

    const label = ann?.display_title || (conv.is_main ? labels.mainConv : conv.id);
    const tipParts: string[] = [];
    if (ann?.task_title) tipParts.push(`[${ann.task_id || 'Task'}] ${ann.task_title}`);
    if (ann?.summary) tipParts.push(ann.summary);
    if (ann?.stateless_runs) tipParts.push(labels.statelessRuns);
    if (isSuperseded) tipParts.push(labels.supersededBadge);
    if (ann?.display_title && ann.display_title !== conv.id) tipParts.push(`ID: ${conv.id}`);

    const item: UnifiedSessionItem = {
      key: `conv:${conv.id}`,
      kind: 'conv',
      id: conv.id,
      title: label,
      roleTag: ann?.role_tag,
      taskId: ann?.task_id,
      taskTitle: ann?.task_title || (ann?.task_id ? taskTitleById.get(ann.task_id) : undefined),
      summary: ann?.summary,
      messageCount: conv.message_count,
      segmentCount: conv.segments.length,
      badgeText: isSuperseded ? labels.supersededBadge : undefined,
      subtitleId: ann?.display_title && ann.display_title !== conv.id ? conv.id : undefined,
      tooltip: tipParts.join('\n') || conv.id,
      sortOrder,
      isAux,
      conv,
    };

    if (isAux) {
      aux.push(item);
    } else {
      primary.push(item);
    }
  });

  primary.sort((a, b) => a.sortOrder - b.sortOrder);
  aux.sort((a, b) => a.sortOrder - b.sortOrder);

  return { primaryItems: primary, auxItems: aux };
}

export function getRoleTagClasses(roleTag?: string, active = false): string {
  if (active) {
    return 'bg-white/20 text-white border-white/25';
  }
  const key = (roleTag ?? '').trim().toLowerCase();
  if (key.includes('coord') || key.includes('lead') || key.includes('orchestr') || key.includes('plan')) {
    return 'bg-violet-500/14 text-violet-700 dark:text-violet-300 border-violet-500/30';
  }
  if (key.includes('exec') || key.includes('work') || key.includes('coder') || key.includes('impl')) {
    return 'bg-blue-500/14 text-blue-700 dark:text-blue-300 border-blue-500/30';
  }
  if (key.includes('review') || key.includes('audit') || key.includes('critic')) {
    return 'bg-amber-500/14 text-amber-700 dark:text-amber-300 border-amber-500/30';
  }
  if (key.includes('verif') || key.includes('test') || key.includes('eval') || key.includes('judge')) {
    return 'bg-emerald-500/14 text-emerald-700 dark:text-emerald-300 border-emerald-500/30';
  }
  if (key.includes('know') || key.includes('mem') || key.includes('doc')) {
    return 'bg-cyan-500/14 text-cyan-700 dark:text-cyan-300 border-cyan-500/30';
  }
  if (key.includes('research') || key.includes('explor') || key.includes('search')) {
    return 'bg-indigo-500/14 text-indigo-700 dark:text-indigo-300 border-indigo-500/30';
  }
  return 'bg-slate-500/12 text-slate-700 dark:text-slate-300 border-slate-400/30';
}

export function getMilestoneKindClasses(kind?: string): {
  chip: string;
  dot: string;
} {
  const k = (kind ?? '').trim().toLowerCase();
  switch (k) {
    case 'breakthrough':
    case 'complete':
      return {
        chip: 'bg-emerald-500/10 hover:bg-emerald-500/18 text-emerald-800 dark:text-emerald-200 border-emerald-500/30',
        dot: 'bg-emerald-500',
      };
    case 'submit':
      return {
        chip: 'bg-blue-500/10 hover:bg-blue-500/18 text-blue-800 dark:text-blue-200 border-blue-500/30',
        dot: 'bg-blue-500',
      };
    case 'blocker':
      return {
        chip: 'bg-rose-500/10 hover:bg-rose-500/18 text-rose-800 dark:text-rose-200 border-rose-500/30',
        dot: 'bg-rose-500',
      };
    case 'restart':
    case 'pivot':
      return {
        chip: 'bg-amber-500/10 hover:bg-amber-500/18 text-amber-800 dark:text-amber-200 border-amber-500/30',
        dot: 'bg-amber-500',
      };
    case 'split':
      return {
        chip: 'bg-violet-500/10 hover:bg-violet-500/18 text-violet-800 dark:text-violet-200 border-violet-500/30',
        dot: 'bg-violet-500',
      };
    default:
      return {
        chip: 'bg-[var(--pt-surface-2)] hover:bg-[var(--pt-surface-3)] text-[var(--pt-text-secondary)] border-[var(--pt-border)]',
        dot: 'bg-slate-400',
      };
  }
}

export function getOutcomeBadgeClasses(badge?: string): string {
  const b = (badge ?? '').trim().toLowerCase();
  if (
    b.includes('pass') ||
    b.includes('ok') ||
    b.includes('done') ||
    b.includes('success') ||
    b.includes('solved') ||
    b.includes('verified') ||
    b.includes('完成') ||
    b.includes('通过') ||
    b.includes('成功')
  ) {
    return 'bg-emerald-500/14 text-emerald-700 dark:text-emerald-300 border-emerald-500/30';
  }
  if (
    b.includes('fail') ||
    b.includes('err') ||
    b.includes('block') ||
    b.includes('abort') ||
    b.includes('失败') ||
    b.includes('阻塞')
  ) {
    return 'bg-rose-500/14 text-rose-700 dark:text-rose-300 border-rose-500/30';
  }
  if (
    b.includes('pivot') ||
    b.includes('retry') ||
    b.includes('warn') ||
    b.includes('partial') ||
    b.includes('重启') ||
    b.includes('转向')
  ) {
    return 'bg-amber-500/14 text-amber-700 dark:text-amber-300 border-amber-500/30';
  }
  return 'bg-blue-500/12 text-blue-700 dark:text-blue-300 border-blue-500/25';
}

export function getEdgeTypeClasses(edgeType?: string): string {
  const e = (edgeType ?? '').trim().toLowerCase();
  switch (e) {
    case 'split':
    case 'spawn':
      return 'bg-violet-500/14 text-violet-700 dark:text-violet-300 border-violet-500/30';
    case 'restart':
      return 'bg-amber-500/14 text-amber-700 dark:text-amber-300 border-amber-500/30';
    case 'triggers_verify':
      return 'bg-emerald-500/14 text-emerald-700 dark:text-emerald-300 border-emerald-500/30';
    case 'handoff':
      return 'bg-blue-500/14 text-blue-700 dark:text-blue-300 border-blue-500/30';
    default:
      return 'bg-slate-500/12 text-slate-700 dark:text-slate-300 border-slate-400/30';
  }
}

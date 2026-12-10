import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ArrowLeft,
  ExternalLink,
  GitFork,
  Maximize2,
  Minimize2,
  GitBranch,
  AlertCircle,
  Loader2,
  Layers,
} from 'lucide-react';
import { apiClient } from '../api/client';
import { computeDivergenceFromIRs } from '../api/analyticsClient';
import { useI18n } from '../i18n';
import type { ABTaskPair, DivergenceInfo } from '../types/analytics';
import type { Conversation, Diagnostic, TrialIR } from '../types/traj';
import {
  formatCost,
  formatDuration,
  formatPct,
  formatTokens,
  getStatusClasses,
} from '../utils/format';
import { MessageRow } from './MessageRow';

interface CompareViewProps {
  trialIdA: string;
  trialIdB: string;
  labelA?: string;
  labelB?: string;
  pair?: ABTaskPair;
  reloadToken?: number;
  onBackToAB: () => void;
  onOpenSingleTrial: (trialId: string) => void;
  onOpenRawForTrial: (trialId: string, seq?: number) => void;
}

function formatSignedDuration(ms: number): string {
  if (Math.abs(ms) < 1) return '0ms';
  const sign = ms > 0 ? '+' : '-';
  return `${sign}${formatDuration(Math.abs(ms))}`;
}

function formatSignedCost(cost: number, currency?: string): string {
  if (Math.abs(cost) < 1e-6) return `${currency === 'CNY' || currency === 'RMB' ? '¥' : '$'}0.00`;
  const sign = cost > 0 ? '+' : '-';
  return `${sign}${formatCost(Math.abs(cost), currency)}`;
}

function formatSignedTokens(tokens: number): string {
  if (tokens === 0) return '0';
  const sign = tokens > 0 ? '+' : '-';
  return `${sign}${formatTokens(Math.abs(tokens))}`;
}

function deltaTone(val: number, higherBetter: boolean): string {
  if (Math.abs(val) < 1e-9) return 'text-[var(--pt-text-muted)]';
  const better = higherBetter ? val > 0 : val < 0;
  return better
    ? 'text-emerald-600 dark:text-emerald-400 font-semibold'
    : 'text-rose-600 dark:text-rose-400 font-semibold';
}

export function CompareView({
  trialIdA,
  trialIdB,
  labelA,
  labelB,
  pair,
  reloadToken = 0,
  onBackToAB,
  onOpenSingleTrial,
  onOpenRawForTrial,
}: CompareViewProps) {
  const { t } = useI18n();
  const [irA, setIrA] = useState<TrialIR | null>(null);
  const [irB, setIrB] = useState<TrialIR | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [jumpSignal, setJumpSignal] = useState<{ nonce: number; refA?: string; refB?: string } | null>(
    null
  );

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    (async () => {
      try {
        const [a, b] = await Promise.all([
          apiClient.getTrialIR(trialIdA),
          apiClient.getTrialIR(trialIdB),
        ]);
        if (cancelled) return;
        setIrA(a);
        setIrB(b);
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : String(err));
        }
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [trialIdA, trialIdB, reloadToken]);

  const divergence: DivergenceInfo | undefined = useMemo(() => {
    if (pair?.divergence) return pair.divergence;
    return computeDivergenceFromIRs(irA, irB);
  }, [pair?.divergence, irA, irB]);

  const taskId = pair?.task_id || irA?.summary.task_id || irB?.summary.task_id || `${trialIdA} vs ${trialIdB}`;

  const controlAxes = useMemo(() => {
    if (pair?.control_axes && Object.keys(pair.control_axes).length > 0) {
      return pair.control_axes;
    }
    const out: Record<string, string> = {};
    if (irA && irB) {
      for (const [k, v] of Object.entries(irA.summary.axes ?? {})) {
        if (v && (irB.summary.axes ?? {})[k] === v) {
          out[k] = v;
        }
      }
    }
    return out;
  }, [pair?.control_axes, irA, irB]);

  const metricDiffs = useMemo(() => {
    if (!irA || !irB) return null;
    const mA = irA.summary.metrics;
    const mB = irB.summary.metrics;
    const tokA = (mA.input_tokens || 0) + (mA.output_tokens || 0);
    const tokB = (mB.input_tokens || 0) + (mB.output_tokens || 0);
    const cacheA = mA.cache_hit_rate > 1 ? mA.cache_hit_rate : mA.cache_hit_rate * 100;
    const cacheB = mB.cache_hit_rate > 1 ? mB.cache_hit_rate : mB.cache_hit_rate * 100;
    return {
      cost: (mB.cost_native || 0) - (mA.cost_native || 0),
      currency: mA.currency || mB.currency || 'USD',
      wallMs: (mB.wall_ms || 0) - (mA.wall_ms || 0),
      turns: (mB.turns || 0) - (mA.turns || 0),
      tokens: tokB - tokA,
      cacheHitPct: cacheB - cacheA,
    };
  }, [irA, irB]);

  const resolvedLabelA = useMemo(() => {
    if (labelA?.trim()) return labelA;
    if (irA) {
      const ax = Object.values(irA.summary.axes ?? {}).slice(0, 2).join(' × ');
      return ax || irA.summary.name;
    }
    return trialIdA;
  }, [labelA, irA, trialIdA]);

  const resolvedLabelB = useMemo(() => {
    if (labelB?.trim()) return labelB;
    if (irB) {
      const ax = Object.values(irB.summary.axes ?? {}).slice(0, 2).join(' × ');
      return ax || irB.summary.name;
    }
    return trialIdB;
  }, [labelB, irB, trialIdB]);

  const handleJumpDivergence = useCallback(() => {
    if (!divergence) return;
    setJumpSignal({
      nonce: Date.now(),
      refA: divergence.msg_ref_a || undefined,
      refB: divergence.msg_ref_b || undefined,
    });
  }, [divergence]);

  return (
    <div className="flex-1 flex flex-col min-h-0 overflow-hidden blueprint-grid">
      {/* Top Summary Bar */}
      <div className="shrink-0 bg-[var(--pt-surface)] border-b border-[var(--pt-border)] px-4 py-2.5 space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2 min-w-0">
            <button
              type="button"
              onClick={onBackToAB}
              className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-blue-500/50 text-[12px] font-semibold text-[var(--pt-text)] transition cursor-pointer"
            >
              <ArrowLeft className="w-3.5 h-3.5" />
              <span>{t('backToAB')}</span>
            </button>

            <div className="h-4 w-px bg-[var(--pt-border)] hidden sm:block" />

            <h1 className="m-0 text-[14px] font-bold text-[var(--pt-text)] truncate font-mono">
              {taskId}
            </h1>

            {Object.entries(controlAxes).map(([k, v]) => (
              <span
                key={k}
                className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-[var(--pt-surface-2)] border border-[var(--pt-border)] font-mono text-[10.5px] text-[var(--pt-text-secondary)]"
              >
                <span className="text-[var(--pt-text-muted)]">{k}:</span>
                <span>{v}</span>
              </span>
            ))}
          </div>

          {divergence && (
            <button
              type="button"
              onClick={handleJumpDivergence}
              className="inline-flex items-center gap-1.5 px-3 py-1 rounded-lg border border-amber-500/45 bg-amber-500/12 hover:bg-amber-500/20 text-amber-800 dark:text-amber-200 text-[12px] font-semibold transition cursor-pointer"
            >
              <GitFork className="w-3.5 h-3.5 text-amber-600 dark:text-amber-400" />
              <span>
                {t('jumpToDivergence')} (Turn {divergence.turn})
              </span>
              <span className="hidden md:inline font-mono text-[11px] opacity-85">
                · {divergence.summary}
              </span>
            </button>
          )}
        </div>

        {/* A vs B Metric Diff Strip */}
        {metricDiffs && (
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11.5px] font-mono tabular-nums text-[var(--pt-text-muted)]">
            <span className="text-[11px] font-sans font-semibold text-[var(--pt-text-secondary)]">
              B − A:
            </span>
            <span>
              {t('deltaCost')}:{' '}
              <span className={deltaTone(metricDiffs.cost, false)}>
                {formatSignedCost(metricDiffs.cost, metricDiffs.currency)}
              </span>
            </span>
            <span>
              {t('deltaDuration')}:{' '}
              <span className={deltaTone(metricDiffs.wallMs, false)}>
                {formatSignedDuration(metricDiffs.wallMs)}
              </span>
            </span>
            <span>
              {t('deltaTurns')}:{' '}
              <span className={deltaTone(metricDiffs.turns, false)}>
                {metricDiffs.turns > 0 ? `+${metricDiffs.turns}` : metricDiffs.turns}
              </span>
            </span>
            <span>
              {t('deltaTokens')}:{' '}
              <span className={deltaTone(metricDiffs.tokens, false)}>
                {formatSignedTokens(metricDiffs.tokens)}
              </span>
            </span>
            <span>
              {t('deltaCacheHit')}:{' '}
              <span className={deltaTone(metricDiffs.cacheHitPct, true)}>
                {metricDiffs.cacheHitPct > 0 ? '+' : ''}
                {metricDiffs.cacheHitPct.toFixed(1)}%
              </span>
            </span>
          </div>
        )}
      </div>

      {/* Body */}
      {loading ? (
        <div className="flex-1 flex items-center justify-center text-[var(--pt-text-muted)] gap-2">
          <Loader2 className="w-4 h-4 animate-spin text-blue-600" />
          <span>{t('loading')}</span>
        </div>
      ) : error || !irA || !irB ? (
        <div className="flex-1 flex items-center justify-center p-6">
          <div className="surface-card p-6 max-w-md text-center space-y-3">
            <AlertCircle className="w-7 h-7 text-rose-500 mx-auto" />
            <div className="font-bold text-[14px] text-[var(--pt-text)]">
              {t('compareLoadError')}
            </div>
            {error && <div className="text-[12px] text-[var(--pt-text-muted)] font-mono">{error}</div>}
            <button
              type="button"
              onClick={onBackToAB}
              className="px-3.5 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-[12px] font-semibold cursor-pointer"
            >
              {t('backToAB')}
            </button>
          </div>
        </div>
      ) : (
        <div className="flex-1 min-h-0 grid grid-cols-1 xl:grid-cols-2 divide-y xl:divide-y-0 xl:divide-x divide-[var(--pt-border)] overflow-hidden">
          <CompareTracePane
            side="A"
            label={resolvedLabelA}
            ir={irA}
            divergence={divergence}
            divergenceMsgRef={divergence?.msg_ref_a || undefined}
            jumpSignal={jumpSignal ? { nonce: jumpSignal.nonce, ref: jumpSignal.refA } : null}
            onOpenSingleTrial={() => onOpenSingleTrial(irA.summary.id)}
            onOpenRaw={(seq) => onOpenRawForTrial(irA.summary.id, seq)}
          />
          <CompareTracePane
            side="B"
            label={resolvedLabelB}
            ir={irB}
            divergence={divergence}
            divergenceMsgRef={divergence?.msg_ref_b || undefined}
            jumpSignal={jumpSignal ? { nonce: jumpSignal.nonce, ref: jumpSignal.refB } : null}
            onOpenSingleTrial={() => onOpenSingleTrial(irB.summary.id)}
            onOpenRaw={(seq) => onOpenRawForTrial(irB.summary.id, seq)}
          />
        </div>
      )}
    </div>
  );
}

// ---------------------------------------------------------------------------
// Single Side Trace Pane (reuses MessageRow natively)
// ---------------------------------------------------------------------------

interface CompareTracePaneProps {
  side: 'A' | 'B';
  label: string;
  ir: TrialIR;
  divergence?: DivergenceInfo;
  divergenceMsgRef?: string;
  jumpSignal: { nonce: number; ref?: string } | null;
  onOpenSingleTrial: () => void;
  onOpenRaw: (seq?: number) => void;
}

const EMPTY_COMPARE_DIAGS: Diagnostic[] = [];

function CompareTracePane({
  side,
  label,
  ir,
  divergence,
  divergenceMsgRef,
  jumpSignal,
  onOpenSingleTrial,
  onOpenRaw,
}: CompareTracePaneProps) {
  const { t } = useI18n();
  const mainConv = ir.conversations.find((c) => c.is_main) ?? ir.conversations[0];
  const [activeConvId, setActiveConvId] = useState<string>(mainConv?.id ?? 'main');
  const [selectedRef, setSelectedRef] = useState<string | null>(divergenceMsgRef ?? null);
  const [jumpTargetRef, setJumpTargetRef] = useState<string | null>(null);
  const [expandedRefs, setExpandedRefs] = useState<Set<string>>(() => {
    const initial = new Set<string>();
    if (divergenceMsgRef) {
      initial.add(divergenceMsgRef);
    } else {
      const msgs = mainConv?.segments.flatMap((s) => s.messages) ?? [];
      if (msgs[1]) initial.add(msgs[1].ref);
    }
    return initial;
  });

  const listRef = useRef<HTMLDivElement>(null);

  const scrollToRef = useCallback((ref: string) => {
    if (!listRef.current) return;
    const escaped =
      typeof CSS !== 'undefined' && typeof CSS.escape === 'function'
        ? CSS.escape(ref)
        : ref.replace(/["\\]/g, '\\$&');
    listRef.current
      .querySelector<HTMLDivElement>(`[data-msg-ref="${escaped}"]`)
      ?.scrollIntoView({ behavior: 'smooth', block: 'center' });
  }, []);

  // Reset when trial changes
  useEffect(() => {
    const mc = ir.conversations.find((c) => c.is_main) ?? ir.conversations[0];
    setActiveConvId(mc?.id ?? 'main');
    const nextExp = new Set<string>();
    if (divergenceMsgRef) {
      nextExp.add(divergenceMsgRef);
    } else {
      const msgs = mc?.segments.flatMap((s) => s.messages) ?? [];
      if (msgs[1]) nextExp.add(msgs[1].ref);
    }
    setExpandedRefs(nextExp);
    setSelectedRef(divergenceMsgRef ?? null);
  }, [ir, divergenceMsgRef]);

  // React to top-bar "Jump to Divergence" click
  useEffect(() => {
    if (!jumpSignal?.ref) return;
    const mc = ir.conversations.find((c) => c.is_main) ?? ir.conversations[0];
    if (mc && activeConvId !== mc.id) {
      setActiveConvId(mc.id);
    }
    const targetRef = jumpSignal.ref;
    setExpandedRefs((prev) => {
      const next = new Set(prev);
      next.add(targetRef);
      return next;
    });
    setSelectedRef(targetRef);
    setJumpTargetRef(targetRef);
    const scrollTimer = setTimeout(() => {
      scrollToRef(targetRef);
    }, 40);
    const clearTimer = setTimeout(() => setJumpTargetRef(null), 950);
    return () => {
      clearTimeout(scrollTimer);
      clearTimeout(clearTimer);
    };
  }, [jumpSignal, ir.conversations, activeConvId, scrollToRef]);

  const activeConv: Conversation | undefined =
    ir.conversations.find((c) => c.id === activeConvId) ?? ir.conversations[0];

  const allMessages = useMemo(
    () => activeConv?.segments.flatMap((s) => s.messages) ?? [],
    [activeConv]
  );

  const toolCallToMsgRef = useMemo(() => {
    const map: Record<string, string> = {};
    for (const m of allMessages) {
      for (const b of m.blocks) {
        if (b.type === 'tool_use' && b.tool_call_id) {
          map[b.tool_call_id] = m.ref;
        }
      }
    }
    return map;
  }, [allMessages]);

  const diagsByRef = useMemo(() => {
    const map: Record<string, Diagnostic[]> = {};
    for (const d of ir.diagnostics) {
      if (d.msg_ref && (!d.conv_id || d.conv_id === activeConv?.id)) {
        if (!map[d.msg_ref]) map[d.msg_ref] = [];
        map[d.msg_ref].push(d);
      }
    }
    return map;
  }, [ir.diagnostics, activeConv]);

  const toggleExpand = useCallback((ref: string) => {
    setSelectedRef(ref);
    setExpandedRefs((prev) => {
      const next = new Set(prev);
      if (next.has(ref)) next.delete(ref);
      else next.add(ref);
      return next;
    });
  }, []);

  const noopPin = useCallback(() => {
    // Cross-trial pin is specific to single-trace workspace
  }, []);

  const handleJumpSubagent = useCallback(
    (subId?: string) => {
      if (subId && ir.conversations.some((c) => c.id === subId)) {
        setActiveConvId(subId);
      } else {
        const firstSub = ir.conversations.find((c) => !c.is_main);
        if (firstSub) setActiveConvId(firstSub.id);
      }
    },
    [ir.conversations]
  );

  const jumpToRef = useCallback(
    (ref: string) => {
      setExpandedRefs((prev) => {
        const next = new Set(prev);
        next.add(ref);
        return next;
      });
      setSelectedRef(ref);
      setJumpTargetRef(ref);
      setTimeout(() => {
        scrollToRef(ref);
      }, 30);
      setTimeout(() => setJumpTargetRef(null), 950);
    },
    [scrollToRef]
  );

  const st = getStatusClasses(ir.summary.display_status);
  const isA = side === 'A';
  const badgeColor = isA
    ? 'bg-blue-600 text-white'
    : 'bg-violet-600 text-white';
  const headerAccent = isA
    ? 'border-t-2 border-t-blue-600'
    : 'border-t-2 border-t-violet-600';

  return (
    <section className={`flex flex-col min-h-0 overflow-hidden bg-[var(--pt-bg)]/60 ${headerAccent}`}>
      {/* Pane Header */}
      <div className="shrink-0 bg-[var(--pt-surface)] border-b border-[var(--pt-border)] px-3.5 py-2 space-y-1.5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 min-w-0">
            <span className={`px-2 py-0.5 rounded font-bold text-[11px] shrink-0 ${badgeColor}`}>
              {t('groupBadgeSuffix') ? `${side} ${t('groupBadgeSuffix')}` : `Group ${side}`}
            </span>
            <span className="font-bold text-[13px] text-[var(--pt-text)] truncate" title={label}>
              {label}
            </span>
            <span
              className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-full border text-[10px] font-bold uppercase shrink-0 ${st.bg} ${st.text} ${st.border}`}
            >
              <span className={`w-1.5 h-1.5 rounded-full ${st.dot}`} />
              {ir.summary.display_status}
            </span>
            {ir.summary.score !== undefined && (
              <span className="px-1.5 py-0.5 rounded bg-[var(--pt-surface-2)] border border-[var(--pt-border)] font-mono text-[10.5px] font-semibold text-[var(--pt-text)] tabular-nums shrink-0">
                {ir.summary.score.toFixed(2)}
              </span>
            )}
          </div>

          <div className="flex items-center gap-1 shrink-0">
            <button
              type="button"
              onClick={() => setExpandedRefs(new Set(allMessages.map((m) => m.ref)))}
              title={t('expandAll')}
              className="p-1 rounded border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] transition cursor-pointer"
            >
              <Maximize2 className="w-3.5 h-3.5" />
            </button>
            <button
              type="button"
              onClick={() => setExpandedRefs(new Set())}
              title={t('collapseAll')}
              className="p-1 rounded border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] transition cursor-pointer"
            >
              <Minimize2 className="w-3.5 h-3.5" />
            </button>
            <button
              type="button"
              onClick={onOpenSingleTrial}
              className="inline-flex items-center gap-1 px-2 py-1 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-blue-500/50 text-[11px] font-semibold text-[var(--pt-text-secondary)] hover:text-blue-600 dark:hover:text-blue-400 transition cursor-pointer"
            >
              <span>{t('openSingleTrace')}</span>
              <ExternalLink className="w-3 h-3" />
            </button>
          </div>
        </div>

        {/* Pane Compact Metrics */}
        <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[11px] font-mono tabular-nums text-[var(--pt-text-muted)]">
          <span>
            {t('turns')}: <strong className="text-[var(--pt-text)]">{ir.summary.metrics.turns}</strong>
          </span>
          <span>
            {t('wallClock')}:{' '}
            <strong className="text-[var(--pt-text)]">
              {formatDuration(ir.summary.metrics.wall_ms)}
            </strong>
          </span>
          <span>
            {t('cost')}:{' '}
            <strong className="text-[var(--pt-text)]">
              {formatCost(ir.summary.metrics.cost_native, ir.summary.metrics.currency)}
            </strong>
          </span>
          <span>
            {t('cacheHit')}:{' '}
            <strong className="text-emerald-600 dark:text-emerald-400">
              {formatPct(ir.summary.metrics.cache_hit_rate)}
            </strong>
          </span>
          <span className="text-[10px] opacity-80 truncate">{ir.summary.id}</span>
        </div>

        {/* Subagent Conversation Switcher (if >1 conversations) */}
        {ir.conversations.length > 1 && (
          <div className="flex flex-wrap items-center gap-1 pt-1">
            {ir.conversations.map((conv) => (
              <button
                key={conv.id}
                type="button"
                onClick={() => setActiveConvId(conv.id)}
                className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-[11px] font-medium border transition cursor-pointer ${
                  conv.id === activeConv?.id
                    ? isA
                      ? 'bg-blue-600/12 border-blue-500/50 text-blue-700 dark:text-blue-300 font-semibold'
                      : 'bg-violet-600/12 border-violet-500/50 text-violet-700 dark:text-violet-300 font-semibold'
                    : 'bg-[var(--pt-surface-2)] border-[var(--pt-border)] text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
                }`}
              >
                {!conv.is_main && <GitBranch className="w-3 h-3" />}
                <span>{conv.is_main ? t('mainConv') : conv.title}</span>
                <span className="font-mono text-[10px] opacity-75">({conv.message_count})</span>
              </button>
            ))}
          </div>
        )}
      </div>

      {/* Scrollable Messages List */}
      <div ref={listRef} className="flex-1 overflow-y-auto p-3 space-y-2.5">
        {activeConv?.segments.map((seg) => (
          <div key={seg.index} className="space-y-2">
            {seg.index > 0 && (
              <div className="flex items-center gap-2 px-2.5 py-1 rounded-md bg-[var(--pt-surface-2)] border border-[var(--pt-border)] text-[11px] text-[var(--pt-text-muted)]">
                <Layers className="w-3.5 h-3.5 text-amber-500 shrink-0" />
                <span className="font-semibold text-[var(--pt-text-secondary)]">
                  Segment #{seg.index} · {seg.boundary_kind}
                </span>
                {seg.boundary_reason && <span className="truncate">{seg.boundary_reason}</span>}
              </div>
            )}

            {seg.messages.map((msg) => {
              const isDivergenceMsg =
                Boolean(divergenceMsgRef) &&
                activeConv.is_main &&
                msg.ref === divergenceMsgRef;

              const row = (
                <MessageRow
                  key={msg.ref}
                  message={msg}
                  expanded={expandedRefs.has(msg.ref)}
                  selected={selectedRef === msg.ref}
                  isPinned={false}
                  isJumpTarget={jumpTargetRef === msg.ref}
                  diagnostics={diagsByRef[msg.ref] ?? EMPTY_COMPARE_DIAGS}
                  toolCallToMsgRef={toolCallToMsgRef}
                  onToggleExpand={toggleExpand}
                  onTogglePin={noopPin}
                  onOpenRaw={onOpenRaw}
                  onJumpToMsg={jumpToRef}
                  onJumpSubagent={handleJumpSubagent}
                />
              );

              if (!isDivergenceMsg) return row;

              return (
                <div
                  key={msg.ref}
                  className="rounded-xl p-1.5 ring-2 ring-amber-500/75 bg-amber-500/8 space-y-1.5"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2 px-2 pt-0.5 text-[11px]">
                    <span className="inline-flex items-center gap-1.5 font-bold text-amber-800 dark:text-amber-300">
                      <span>⚡ {t('divergenceStartBadge')}</span>
                      {divergence && (
                        <span className="px-1.5 py-0.2 rounded bg-amber-500/18 font-mono text-[10.5px]">
                          Turn {divergence.turn}
                        </span>
                      )}
                    </span>
                    {divergence && (
                      <span className="font-mono text-[10.5px] text-amber-800/90 dark:text-amber-200/90">
                        {divergence.summary}
                      </span>
                    )}
                  </div>
                  {row}
                </div>
              );
            })}
          </div>
        ))}
      </div>
    </section>
  );
}

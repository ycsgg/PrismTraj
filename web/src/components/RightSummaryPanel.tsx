import React, { useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  XCircle,
  ChevronDown,
  ChevronRight,
  GitBranch,
  Wrench,
  Activity,
  Globe,
  ShieldAlert,
  ShieldCheck,
  Award,
  Info,
  FileDiff,
  ArrowRight,
  Layers,
  Split,
  MessageSquare,
  EyeOff,
  BarChart3,
  Clock,
  Circle,
  Flag,
} from 'lucide-react';
import type { ChangesReport, TrialCuration, TrialIR, ViewCurationMode } from '../types/traj';
import { useI18n } from '../i18n';
import {
  formatDuration,
  formatMetricValue,
  formatPrimaryMetricChip,
  getStatusClasses,
} from '../utils/format';
import {
  buildUnifiedSessions,
  getRoleTagClasses,
  type UnifiedSessionItem,
} from '../utils/curation';

interface RightSummaryPanelProps {
  ir: TrialIR;
  changes?: ChangesReport | null;
  activeConvId: string;
  curation?: TrialCuration | null;
  viewCurationMode?: ViewCurationMode;
  activeLaneId?: string | null;
  onJumpToMsg: (msgRef: string, convId?: string) => void;
  onSelectConv: (convId: string) => void;
  onSelectLane?: (laneId: string | null) => void;
  onOpenFileChange?: (path: string) => void;
  onOpenChangesTab?: () => void;
}

export const RightSummaryPanel = React.memo(function RightSummaryPanel({
  ir,
  changes,
  activeConvId,
  curation = null,
  viewCurationMode = 'raw',
  activeLaneId = null,
  onJumpToMsg,
  onSelectConv,
  onSelectLane,
  onOpenFileChange,
  onOpenChangesTab,
}: RightSummaryPanelProps) {
  const { t } = useI18n();
  const [toolCycleIdx, setToolCycleIdx] = useState<Record<string, number>>({});
  const [showAuxConvs, setShowAuxConvs] = useState(false);
  const statusStyle = getStatusClasses(ir.outcome.display_status);
  const reward = ir.outcome.reward;
  const observations = ir.outcome.observations ?? [];
  const rewardMetricEntries = reward?.metrics ? Object.entries(reward.metrics) : [];
  const rewardMilestones = reward?.milestones ?? [];
  const primaryMetricVal =
    reward?.primary_metric && reward.metrics
      ? reward.metrics[reward.primary_metric]
      : ir.summary.primary_metric_value;
  const primaryMetricChip = formatPrimaryMetricChip(
    reward?.primary_metric ?? ir.summary.primary_metric,
    primaryMetricVal,
    false
  );
  const statusLabel =
    ir.outcome.display_status === 'passed'
      ? t('statusPassed')
      : ir.outcome.display_status === 'failed'
        ? t('statusFailed')
        : ir.outcome.display_status === 'evaluated'
          ? t('statusEvaluated')
          : ir.outcome.display_status === 'pending_evaluation'
            ? t('statusPending')
            : ir.outcome.display_status === 'abandoned'
              ? t('statusAbandoned')
              : ir.outcome.display_status === 'running'
                ? t('statusRunning')
                : ir.outcome.display_status === 'cancelled'
                  ? t('statusCancelled')
                  : t('statusUnknown');

  const isCurated = Boolean(curation && viewCurationMode === 'curated');

  useEffect(() => {
    setShowAuxConvs(false);
  }, [ir.summary.id]);

  const { primaryItems, auxItems } = useMemo(
    () =>
      buildUnifiedSessions(ir, curation, isCurated, {
        mainConv: t('mainConv'),
        splitBadge: t('curationSplitBadge'),
        mergedBadge: t('curationMergedBadge'),
        supersededBadge: t('curationSupersededBadge'),
        statelessRuns: t('curationStatelessRuns'),
      }),
    [ir, curation, isCurated, t]
  );

  const isActiveInAux =
    isCurated &&
    !activeLaneId &&
    auxItems.some((item) => item.kind === 'conv' && item.id === activeConvId);
  const effectiveShowAux = showAuxConvs || isActiveInAux;

  const showConversationsCard = isCurated
    ? primaryItems.length + auxItems.length > 1
    : ir.conversations.length > 1;

  const renderCuratedSessionRow = (item: UnifiedSessionItem) => {
    const active =
      item.kind === 'lane' ? activeLaneId === item.id : !activeLaneId && activeConvId === item.id;
    const Icon =
      item.kind === 'lane'
        ? item.lane?.mode === 'split'
          ? Split
          : Layers
        : MessageSquare;

    return (
      <button
        key={item.key}
        type="button"
        title={item.tooltip}
        onClick={() => {
          if (item.kind === 'lane') {
            onSelectLane?.(item.id);
          } else {
            onSelectLane?.(null);
            onSelectConv(item.id);
          }
        }}
        className={`w-full text-left p-2 rounded-md border cursor-pointer transition ${
          active
            ? 'border-blue-500 bg-[var(--pt-accent-soft)]'
            : item.isAux
              ? 'border-dashed border-[var(--pt-border)] bg-[var(--pt-surface-2)]/55 text-[var(--pt-text-muted)] hover:border-[var(--pt-border-strong)] hover:text-[var(--pt-text)]'
              : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-[var(--pt-border-strong)]'
        }`}
      >
        <div className="flex items-center justify-between gap-1.5 text-[11.5px]">
          <div className="flex items-center gap-1.5 min-w-0">
            <Icon
              className={`w-3 h-3 shrink-0 ${
                active
                  ? 'text-blue-600 dark:text-blue-400'
                  : item.kind === 'lane'
                    ? 'text-violet-600 dark:text-violet-400'
                    : 'text-[var(--pt-text-muted)]'
              }`}
            />
            <span className="font-semibold text-[var(--pt-text)] truncate">{item.title}</span>
          </div>
          <span className="font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums shrink-0">
            {item.messageCount} msgs
          </span>
        </div>

        {(item.roleTag || item.badgeText || item.subtitleId) && (
          <div className="mt-1 flex flex-wrap items-center gap-1">
            {item.roleTag && (
              <span
                className={`px-1.5 py-0 rounded border text-[9.5px] font-semibold leading-tight ${getRoleTagClasses(
                  item.roleTag,
                  false
                )}`}
              >
                {item.roleTag}
              </span>
            )}
            {item.badgeText && (
              <span
                className={`px-1 py-0 rounded text-[9.5px] font-medium ${
                  item.kind === 'lane'
                    ? 'bg-violet-500/12 text-violet-700 dark:text-violet-300'
                    : 'bg-amber-500/12 text-amber-700 dark:text-amber-300'
                }`}
              >
                {item.badgeText}
              </span>
            )}
            {item.subtitleId && (
              <span className="text-[9.5px] font-mono text-[var(--pt-text-muted)] ml-auto truncate">
                {item.subtitleId}
              </span>
            )}
          </div>
        )}
      </button>
    );
  };

  return (
    <aside className="w-[300px] xl:w-[320px] shrink-0 border-l border-[var(--pt-border)] bg-[var(--pt-surface-2)]/70 overflow-y-auto p-3 space-y-2.5">
      {/* Outcome / Reward Card */}
      <CollapsibleCard
        title={t('outcomeReward')}
        icon={<Award className="w-3.5 h-3.5 text-blue-600 dark:text-blue-400" />}
        badge={
          <span
            className={`px-1.5 py-0.2 rounded border text-[10px] font-bold uppercase ${statusStyle.bg} ${statusStyle.text} ${statusStyle.border}`}
          >
            {statusLabel}
          </span>
        }
        defaultOpen
      >
        {reward || observations.length > 0 ? (
          <div className="space-y-2.5">
            {reward && (
              <>
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-1.5 min-w-0">
                    {ir.outcome.display_status === 'evaluated' ? (
                      <BarChart3 className="w-4 h-4 text-teal-500 shrink-0" />
                    ) : ir.outcome.display_status === 'pending_evaluation' ? (
                      <Clock className="w-4 h-4 text-indigo-500 shrink-0" />
                    ) : reward.passed ? (
                      <CheckCircle2 className="w-4 h-4 text-emerald-500 shrink-0" />
                    ) : (
                      <XCircle className="w-4 h-4 text-rose-500 shrink-0" />
                    )}
                    <span className="font-semibold text-[12.5px] text-[var(--pt-text)] truncate">
                      {ir.outcome.display_status === 'evaluated'
                        ? t('statusEvaluated')
                        : ir.outcome.display_status === 'pending_evaluation'
                          ? t('statusPending')
                          : reward.passed
                            ? t('statusPassed')
                            : t('statusFailed')}
                    </span>
                    {reward.status &&
                      reward.status.toLowerCase() !== ir.outcome.display_status && (
                        <span className="font-mono text-[10.5px] text-[var(--pt-text-muted)] truncate">
                          ({reward.status})
                        </span>
                      )}
                  </div>
                  {primaryMetricChip ? (
                    <span
                      title={
                        reward.primary_metric
                          ? `${reward.primary_metric}: ${primaryMetricChip}`
                          : primaryMetricChip
                      }
                      className={`font-mono text-[12px] font-bold tabular-nums px-2 py-0.5 rounded border shrink-0 ${statusStyle.bg} ${statusStyle.text} ${statusStyle.border}`}
                    >
                      {primaryMetricChip}
                    </span>
                  ) : ir.outcome.display_status === 'evaluated' ? (
                    <span className="font-mono text-[13px] font-bold text-teal-700 dark:text-teal-300 tabular-nums shrink-0">
                      {Number.isFinite(reward.score) ? reward.score.toFixed(2) : '—'}
                    </span>
                  ) : ir.outcome.display_status === 'pending_evaluation' ? null : (
                    <span className="font-mono text-[14px] font-bold text-[var(--pt-text)] tabular-nums shrink-0">
                      {(reward.score * 100).toFixed(0)}
                      <span className="text-[11px] font-normal text-[var(--pt-text-muted)]">/100</span>
                    </span>
                  )}
                </div>

                {/* Typed Evaluation Metrics */}
                {rewardMetricEntries.length > 0 && (
                  <div className="space-y-1 pt-1 border-t border-[var(--pt-border)]/70">
                    <div className="text-[10px] font-semibold uppercase tracking-wider text-[var(--pt-text-muted)]">
                      {t('evalMetrics')}
                    </div>
                    <div className="space-y-1">
                      {rewardMetricEntries.map(([k, mv]) => {
                        const isPrimary = reward.primary_metric === k;
                        const valText = formatMetricValue(mv);
                        const isBoolPass =
                          mv?.kind === 'bool' ||
                          (mv?.bool !== undefined && mv?.number === undefined && !mv?.text);
                        return (
                          <div
                            key={k}
                            className={`flex items-center justify-between gap-2 px-2 py-1 rounded text-[11px] ${
                              isPrimary
                                ? 'bg-teal-500/10 border border-teal-500/25'
                                : 'bg-[var(--pt-surface-2)] border border-[var(--pt-border)]/60'
                            }`}
                          >
                            <div className="flex items-center gap-1 min-w-0">
                              <span className="font-mono text-[var(--pt-text-secondary)] truncate" title={k}>
                                {k}
                              </span>
                              {isPrimary && (
                                <span className="px-1 py-0 rounded bg-teal-500/20 text-teal-700 dark:text-teal-300 text-[9px] font-bold uppercase shrink-0">
                                  {t('primaryMetricLabel')}
                                </span>
                              )}
                              {mv?.is_gate && (
                                <span className="px-1 py-0 rounded bg-amber-500/15 text-amber-700 dark:text-amber-300 text-[9px] font-semibold uppercase shrink-0">
                                  gate
                                </span>
                              )}
                            </div>
                            <span
                              className={`font-mono font-semibold tabular-nums shrink-0 ${
                                isBoolPass
                                  ? mv?.bool
                                    ? 'text-emerald-600 dark:text-emerald-400'
                                    : 'text-rose-600 dark:text-rose-400'
                                  : isPrimary
                                    ? 'text-teal-700 dark:text-teal-300'
                                    : 'text-[var(--pt-text)]'
                              }`}
                            >
                              {valText}
                            </span>
                          </div>
                        );
                      })}
                    </div>
                  </div>
                )}

                {/* Milestones */}
                {rewardMilestones.length > 0 && (() => {
                  const achievedCount = rewardMilestones.filter((m) => m.achieved).length;
                  const pct = Math.round((achievedCount / rewardMilestones.length) * 100);
                  return (
                    <div className="space-y-1.5 pt-1 border-t border-[var(--pt-border)]/70">
                      <div className="flex items-center justify-between text-[10px] font-semibold uppercase tracking-wider text-[var(--pt-text-muted)]">
                        <span className="inline-flex items-center gap-1">
                          <Flag className="w-3 h-3 text-teal-500" />
                          {t('evalMilestones')}
                        </span>
                        <span className="font-mono tabular-nums text-[var(--pt-text-secondary)]">
                          {achievedCount}/{rewardMilestones.length}
                        </span>
                      </div>
                      <div className="h-1.5 w-full rounded-full bg-[var(--pt-surface-3)] overflow-hidden">
                        <div
                          className="h-full rounded-full bg-teal-500 transition-all"
                          style={{ width: `${pct}%` }}
                        />
                      </div>
                      <div className="space-y-1">
                        {rewardMilestones.map((ms) => (
                          <div
                            key={ms.id}
                            className="flex items-start justify-between gap-2 px-1.5 py-1 rounded bg-[var(--pt-surface-2)]/80 border border-[var(--pt-border)]/50 text-[10.5px]"
                          >
                            <div className="flex items-start gap-1.5 min-w-0">
                              {ms.achieved ? (
                                <CheckCircle2 className="w-3.5 h-3.5 text-emerald-500 shrink-0 mt-0.5" />
                              ) : (
                                <Circle className="w-3.5 h-3.5 text-[var(--pt-text-muted)] shrink-0 mt-0.5" />
                              )}
                              <div className="min-w-0">
                                <div className="font-medium text-[var(--pt-text)] truncate" title={ms.label || ms.id}>
                                  {ms.label || ms.id}
                                </div>
                                {ms.detail && (
                                  <div className="text-[10px] text-[var(--pt-text-muted)] truncate" title={ms.detail}>
                                    {ms.detail}
                                  </div>
                                )}
                              </div>
                            </div>
                            <div className="flex flex-col items-end font-mono text-[10px] text-[var(--pt-text-muted)] tabular-nums shrink-0">
                              {ms.value !== undefined && ms.value !== null && (
                                <span className="text-[var(--pt-text-secondary)] font-semibold">
                                  {ms.value}
                                  {ms.max_value !== undefined && ms.max_value !== null
                                    ? `/${ms.max_value}`
                                    : ''}
                                </span>
                              )}
                              {ms.achieved_at_ms !== undefined && ms.achieved_at_ms !== null && (
                                <span>@{formatDuration(ms.achieved_at_ms)}</span>
                              )}
                            </div>
                          </div>
                        ))}
                      </div>
                    </div>
                  );
                })()}

                {reward.breakdown && Object.keys(reward.breakdown).length > 0 && (
                  <div className="space-y-1.5 pt-1">
                    {Object.entries(reward.breakdown).map(([k, val]) => (
                      <div key={k} className="space-y-0.5">
                        <div className="flex items-center justify-between text-[11px]">
                          <span className="font-mono text-[var(--pt-text-secondary)] truncate">{k}</span>
                          <span className="font-mono tabular-nums text-[var(--pt-text-muted)]">
                            {(val * 100).toFixed(0)}%
                          </span>
                        </div>
                        <div className="h-1.5 w-full rounded-full bg-[var(--pt-surface-3)] overflow-hidden">
                          <div
                            className={`h-full rounded-full ${
                              val >= 0.8 ? 'bg-emerald-500' : val >= 0.4 ? 'bg-amber-500' : 'bg-rose-500'
                            }`}
                            style={{ width: `${Math.min(100, Math.max(0, val * 100))}%` }}
                          />
                        </div>
                      </div>
                    ))}
                  </div>
                )}

                {reward.verifier_output && (
                  <details className="pt-1">
                    <summary className="text-[11px] font-medium text-blue-600 dark:text-blue-400 cursor-pointer select-none">
                      {t('verifierOutput')}
                    </summary>
                    <pre className="mt-1.5 p-2 rounded bg-[var(--pt-code-bg)] text-[var(--pt-code-text)] font-mono text-[10.5px] whitespace-pre-wrap overflow-x-auto max-h-40">
                      {reward.verifier_output}
                    </pre>
                  </details>
                )}
              </>
            )}

            {/* Observations */}
            {observations.length > 0 && (
              <div className="space-y-1.5 pt-1 border-t border-[var(--pt-border)]/70">
                <div className="flex items-center justify-between text-[10px] font-semibold uppercase tracking-wider text-[var(--pt-text-muted)]">
                  <span>{t('evalObservations')}</span>
                  <span className="font-mono tabular-nums">{observations.length}</span>
                </div>
                <div className="space-y-1.5">
                  {observations.map((ob, idx) => {
                    const obsMetrics = ob?.metrics ? Object.entries(ob.metrics) : [];
                    const actor = ob?.evaluator_id || ob?.judge_id || ob?.source || 'evaluator';
                    return (
                      <div
                        key={ob?.id || `obs-${idx}`}
                        className="p-2 rounded bg-[var(--pt-surface-2)] border border-[var(--pt-border)]/70 space-y-1 text-[10.5px]"
                      >
                        <div className="flex items-center justify-between gap-1.5">
                          <div className="flex items-center gap-1 min-w-0">
                            <span className="font-mono font-semibold text-[var(--pt-text)] truncate" title={actor}>
                              {actor}
                            </span>
                            {ob?.source && (
                              <span className="px-1 py-0 rounded bg-[var(--pt-surface-3)] text-[9.5px] font-mono text-[var(--pt-text-muted)] shrink-0">
                                {ob.source}
                              </span>
                            )}
                          </div>
                          <div className="flex items-center gap-1 shrink-0 font-mono tabular-nums">
                            {ob?.passed !== undefined && ob?.passed !== null && (
                              <span
                                className={`px-1 py-0 rounded text-[9.5px] font-bold ${
                                  ob.passed
                                    ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                                    : 'bg-rose-500/15 text-rose-700 dark:text-rose-300'
                                }`}
                              >
                                {ob.passed ? 'PASS' : 'FAIL'}
                              </span>
                            )}
                            {ob?.score !== undefined && ob?.score !== null && (
                              <span className="text-[10.5px] font-semibold text-[var(--pt-text-secondary)]">
                                {ob.score.toFixed(2)}
                              </span>
                            )}
                          </div>
                        </div>

                        {obsMetrics.length > 0 && (
                          <div className="flex flex-wrap gap-1">
                            {obsMetrics.map(([mk, mv]) => (
                              <span
                                key={mk}
                                className="inline-flex items-center gap-1 px-1.5 py-0.2 rounded bg-teal-500/10 border border-teal-500/20 font-mono text-[10px] text-teal-700 dark:text-teal-300"
                              >
                                <span className="opacity-75">{mk}:</span>
                                <span className="font-semibold">{formatMetricValue(mv)}</span>
                              </span>
                            ))}
                          </div>
                        )}

                        {ob?.rationale && (
                          <div className="text-[10.5px] text-[var(--pt-text-secondary)] whitespace-pre-wrap leading-relaxed line-clamp-4">
                            {ob.rationale}
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              </div>
            )}
          </div>
        ) : (
          <div className="text-[11.5px] text-[var(--pt-text-muted)]">No reward telemetry attached.</div>
        )}
      </CollapsibleCard>

      {/* Issues (Diagnostics) Card */}
      <CollapsibleCard
        title={t('issuesTitle')}
        icon={<AlertTriangle className="w-3.5 h-3.5 text-amber-500" />}
        badge={
          <span
            className={`px-1.5 py-0.2 rounded font-mono text-[10.5px] font-semibold tabular-nums ${
              ir.diagnostics.length > 0
                ? 'bg-amber-500/15 text-amber-700 dark:text-amber-300'
                : 'bg-[var(--pt-surface-3)] text-[var(--pt-text-muted)]'
            }`}
          >
            {ir.diagnostics.length} {t('issuesCountSuffix')}
          </span>
        }
        defaultOpen
      >
        <div className="mb-2 px-2 py-1 rounded bg-[var(--pt-surface-2)] border border-[var(--pt-border)] text-[10.5px] text-[var(--pt-text-muted)] flex items-start gap-1.5">
          <Info className="w-3.5 h-3.5 shrink-0 mt-0.5 text-blue-500" />
          <span>{t('issuesDisclaimer')}</span>
        </div>

        {ir.diagnostics.length === 0 ? (
          <div className="text-[11.5px] text-[var(--pt-text-muted)] py-1">{t('noIssues')}</div>
        ) : (
          <div className="space-y-1.5">
            {ir.diagnostics.map((d) => (
              <button
                key={d.id}
                type="button"
                onClick={() => d.msg_ref && onJumpToMsg(d.msg_ref, d.conv_id)}
                className={`w-full text-left p-2 rounded-md border transition cursor-pointer ${
                  d.severity === 'error'
                    ? 'border-rose-500/30 bg-rose-500/5 hover:bg-rose-500/10'
                    : d.severity === 'warning'
                      ? 'border-amber-500/30 bg-amber-500/5 hover:bg-amber-500/10'
                      : 'border-blue-500/25 bg-blue-500/5 hover:bg-blue-500/10'
                }`}
              >
                <div className="flex items-center justify-between gap-1.5">
                  <span
                    className={`px-1.5 py-0 rounded text-[9.5px] font-bold uppercase ${
                      d.severity === 'error'
                        ? 'bg-rose-600 text-white'
                        : d.severity === 'warning'
                          ? 'bg-amber-500 text-slate-950'
                          : 'bg-blue-600 text-white'
                    }`}
                  >
                    {d.severity}
                  </span>
                  {d.msg_ref && (
                    <span className="font-mono text-[10.5px] text-blue-600 dark:text-blue-400">
                      → {d.msg_ref}
                    </span>
                  )}
                </div>
                <div className="mt-1 font-semibold text-[11.5px] text-[var(--pt-text)] leading-snug">
                  {d.title}
                </div>
                <div className="mt-0.5 text-[11px] text-[var(--pt-text-muted)] line-clamp-2">
                  {d.summary}
                </div>
              </button>
            ))}
          </div>
        )}
      </CollapsibleCard>

      {/* File Changes Summary Card */}
      {changes && changes.mutated_files > 0 && (
        <CollapsibleCard
          title={t('changesRightCardTitle')}
          icon={<FileDiff className="w-3.5 h-3.5 text-blue-600 dark:text-blue-400" />}
          badge={
            <span className="font-mono text-[10.5px] tabular-nums inline-flex items-center gap-1">
              <span className="text-emerald-600 dark:text-emerald-400 font-semibold">
                +{changes.total_additions}
              </span>
              <span className="text-rose-600 dark:text-rose-400 font-semibold">
                -{changes.total_deletions}
              </span>
            </span>
          }
          defaultOpen
        >
          <div className="space-y-1.5">
            <div className="flex items-center justify-between text-[11px] text-[var(--pt-text-muted)]">
              <span className="tabular-nums">
                <strong className="text-[var(--pt-text)]">{changes.mutated_files}</strong>{' '}
                {t('changesFilesModified')} (+{changes.total_additions} / -{changes.total_deletions})
              </span>
            </div>
            <div className="space-y-1">
              {changes.files
                .filter((f) => f.status !== 'read_only')
                .slice(0, 6)
                .map((f) => {
                  const letter =
                    f.status === 'created'
                      ? 'A'
                      : f.status === 'deleted'
                        ? 'D'
                        : f.status === 'created_then_deleted'
                          ? 'A→D'
                          : 'M';
                  const badgeCls =
                    f.status === 'created'
                      ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                      : f.status === 'deleted'
                        ? 'bg-rose-500/15 text-rose-700 dark:text-rose-300'
                        : 'bg-blue-500/15 text-blue-700 dark:text-blue-300';
                  return (
                    <button
                      key={f.path}
                      type="button"
                      onClick={() => onOpenFileChange?.(f.path)}
                      title={f.path}
                      className="w-full px-2 py-1.5 rounded-md hover:bg-[var(--pt-surface-2)] border border-transparent hover:border-[var(--pt-border)] flex items-center justify-between gap-2 text-[11px] transition cursor-pointer"
                    >
                      <div className="flex items-center gap-1.5 min-w-0">
                        <span
                          className={`px-1 py-0 rounded font-mono text-[9.5px] font-bold shrink-0 ${badgeCls}`}
                        >
                          {letter}
                        </span>
                        <span className="font-mono text-[var(--pt-text)] truncate">{f.path}</span>
                      </div>
                      <span className="font-mono text-[10px] tabular-nums shrink-0 flex items-center gap-1">
                        {f.additions > 0 && (
                          <span className="text-emerald-600 dark:text-emerald-400 font-semibold">
                            +{f.additions}
                          </span>
                        )}
                        {f.deletions > 0 && (
                          <span className="text-rose-600 dark:text-rose-400 font-semibold">
                            -{f.deletions}
                          </span>
                        )}
                      </span>
                    </button>
                  );
                })}
            </div>
            {onOpenChangesTab && (
              <button
                type="button"
                onClick={onOpenChangesTab}
                className="w-full mt-1 py-1 px-2 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-blue-500/40 text-[11px] font-medium text-blue-600 dark:text-blue-400 inline-flex items-center justify-center gap-1 transition cursor-pointer"
              >
                <span>{t('changesViewAllDiffs')}</span>
                <ArrowRight className="w-3 h-3" />
              </button>
            )}
          </div>
        </CollapsibleCard>
      )}

      {/* Conversations Card (synced with AI Curation Overlay when curated) */}
      {showConversationsCard && (
        <CollapsibleCard
          title={t('conversations')}
          icon={<GitBranch className="w-3.5 h-3.5 text-indigo-500" />}
          badge={
            <span className="font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums">
              {isCurated ? primaryItems.length : ir.conversations.length}
            </span>
          }
          defaultOpen
        >
          {isCurated ? (
            <div className="space-y-1.5">
              {primaryItems.map((item) => renderCuratedSessionRow(item))}

              {auxItems.length > 0 && (
                <div className="space-y-1.5 pt-1 border-t border-[var(--pt-border)]/70">
                  <button
                    type="button"
                    onClick={() => setShowAuxConvs((s) => !s)}
                    className="w-full px-2 py-1 rounded-md border border-dashed border-[var(--pt-border-strong)] bg-[var(--pt-surface-2)] text-[11px] font-medium text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] hover:border-blue-400/60 transition flex items-center justify-between cursor-pointer"
                  >
                    <span className="inline-flex items-center gap-1.5">
                      {effectiveShowAux ? (
                        <EyeOff className="w-3 h-3" />
                      ) : (
                        <ChevronRight className="w-3 h-3" />
                      )}
                      <span>
                        {effectiveShowAux
                          ? t('curationHideAuxConvs')
                          : t('curationAuxConvs').replace('{n}', String(auxItems.length))}
                      </span>
                    </span>
                    <span className="font-mono text-[10px] tabular-nums">{auxItems.length}</span>
                  </button>
                  {effectiveShowAux && (
                    <div className="space-y-1.5">
                      {auxItems.map((item) => renderCuratedSessionRow(item))}
                    </div>
                  )}
                </div>
              )}
            </div>
          ) : (
            <div className="space-y-1.5">
              {ir.conversations.map((conv) => {
                const active = conv.id === activeConvId;
                return (
                  <div
                    key={conv.id}
                    onClick={() => {
                      onSelectLane?.(null);
                      onSelectConv(conv.id);
                    }}
                    className={`p-2 rounded-md border cursor-pointer transition ${
                      active
                        ? 'border-blue-500 bg-[var(--pt-accent-soft)]'
                        : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-[var(--pt-border-strong)]'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-1 text-[11.5px]">
                      <span className="font-semibold text-[var(--pt-text)] truncate">{conv.title}</span>
                      <span className="font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums shrink-0">
                        {conv.message_count} msgs
                      </span>
                    </div>
                    {!conv.is_main && (conv.spawn_msg_ref || conv.collect_msg_ref) && (
                      <div className="mt-1 flex items-center gap-1.5 text-[10.5px] font-mono text-indigo-600 dark:text-indigo-400">
                        {conv.spawn_msg_ref && <span>spawn {conv.spawn_msg_ref}</span>}
                        <span>→</span>
                        {conv.collect_msg_ref && <span>collect {conv.collect_msg_ref}</span>}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}
        </CollapsibleCard>
      )}

      {/* Tool Activity Card */}
      <CollapsibleCard
        title={t('toolActivity')}
        icon={<Activity className="w-3.5 h-3.5 text-emerald-600 dark:text-emerald-400" />}
        badge={
          <span className="font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums">
            {ir.summary.metrics.tool_calls}
          </span>
        }
        defaultOpen
      >
        <div className="space-y-1">
          {ir.tool_stats.map((st) => {
            const refs = st.msg_refs ?? [];
            const nextIdx = refs.length > 0 ? (toolCycleIdx[st.name] ?? 0) % refs.length : 0;
            const nextRef = refs[nextIdx];
            return (
            <button
              key={st.name}
              type="button"
              title={
                nextRef
                  ? `${t('funnelJumpMsg')} ${nextRef} (${nextIdx + 1}/${refs.length})`
                  : undefined
              }
              onClick={() => {
                if (!nextRef) return;
                onJumpToMsg(nextRef);
                setToolCycleIdx((prev) => ({
                  ...prev,
                  [st.name]: (nextIdx + 1) % refs.length,
                }));
              }}
              className="w-full px-2 py-1.5 rounded-md hover:bg-[var(--pt-surface-2)] border border-transparent hover:border-[var(--pt-border)] flex items-center justify-between gap-2 text-[11.5px] transition cursor-pointer"
            >
              <div className="flex items-center gap-1.5 min-w-0">
                <span className="font-mono font-semibold text-[var(--pt-text)] truncate">{st.name}</span>
                {st.errors > 0 && (
                  <span className="px-1 py-0 rounded bg-rose-500/15 text-rose-700 dark:text-rose-300 font-mono text-[9.5px] font-bold">
                    {st.errors} err
                  </span>
                )}
                {st.timeouts > 0 && (
                  <span className="px-1 py-0 rounded bg-amber-500/20 text-amber-700 dark:text-amber-300 font-mono text-[9.5px] font-bold">
                    TO
                  </span>
                )}
              </div>
              <div className="flex items-center gap-1.5 font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums shrink-0">
                <span>×{st.calls}</span>
                {st.avg_ms > 0 ? (
                  <span
                    className="inline-flex items-center gap-1"
                    title={st.is_estimated ? t('estimatedHint') : undefined}
                  >
                    <span>
                      {st.is_estimated ? '~' : ''}
                      {formatDuration(st.avg_ms)}
                    </span>
                    {st.is_estimated && (
                      <span className="px-1 py-0 rounded bg-slate-500/12 text-[var(--pt-text-muted)] text-[9px] font-sans font-medium">
                        {t('estimatedBadge')}
                      </span>
                    )}
                  </span>
                ) : (
                  <span>—</span>
                )}
              </div>
            </button>
            );
          })}
        </div>
      </CollapsibleCard>

      {/* NetDock Summary Card */}
      {ir.net_summary && ir.net_summary.total > 0 && (
        <CollapsibleCard
          title={t('netDockSummary')}
          icon={<Globe className="w-3.5 h-3.5 text-cyan-600 dark:text-cyan-400" />}
          badge={
            <span className="font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums">
              {ir.net_summary.total} req
            </span>
          }
          defaultOpen
        >
          <div className="grid grid-cols-3 gap-1.5 mb-2 text-center">
            <div className="p-1.5 rounded bg-emerald-500/10 border border-emerald-500/20">
              <div className="font-mono font-bold text-[13px] text-emerald-700 dark:text-emerald-300 tabular-nums">
                {ir.net_summary.allowed}
              </div>
              <div className="text-[10px] text-[var(--pt-text-muted)]">{t('netAllowed')}</div>
            </div>
            <div className="p-1.5 rounded bg-rose-500/10 border border-rose-500/20">
              <div className="font-mono font-bold text-[13px] text-rose-700 dark:text-rose-300 tabular-nums">
                {ir.net_summary.blocked}
              </div>
              <div className="text-[10px] text-[var(--pt-text-muted)]">{t('netBlocked')}</div>
            </div>
            <div className="p-1.5 rounded bg-blue-500/10 border border-blue-500/20">
              <div className="font-mono font-bold text-[13px] text-blue-700 dark:text-blue-300 tabular-nums">
                {ir.net_summary.cache_hits}
              </div>
              <div className="text-[10px] text-[var(--pt-text-muted)]">{t('netCacheHits')}</div>
            </div>
          </div>
          <div className="space-y-1">
            {ir.net_summary.domains.map((dom) => (
              <div
                key={dom.domain}
                className="flex items-center justify-between gap-2 text-[11px] font-mono py-0.5"
              >
                <span className="inline-flex items-center gap-1 text-[var(--pt-text-secondary)] truncate">
                  {dom.blocked > 0 ? (
                    <ShieldAlert className="w-3 h-3 text-rose-500 shrink-0" />
                  ) : (
                    <ShieldCheck className="w-3 h-3 text-emerald-500 shrink-0" />
                  )}
                  <span className="truncate">{dom.domain}</span>
                </span>
                <span className="text-[var(--pt-text-muted)] tabular-nums shrink-0">
                  {dom.count}
                  {dom.blocked > 0 ? ` (${dom.blocked} blk)` : ''}
                </span>
              </div>
            ))}
          </div>
        </CollapsibleCard>
      )}

      {/* Available Tools Card */}
      <CollapsibleCard
        title={t('availableTools')}
        icon={<Wrench className="w-3.5 h-3.5 text-slate-500" />}
        badge={
          <span className="font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums">
            {ir.tools.length}
          </span>
        }
        defaultOpen={false}
      >
        <div className="flex flex-wrap gap-1.5">
          {ir.tools.map((tool) => (
            <button
              key={tool.name}
              type="button"
              onClick={() => tool.first_msg_ref && onJumpToMsg(tool.first_msg_ref)}
              title={tool.description}
              className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-blue-500/50 text-[11px] font-mono text-[var(--pt-text-secondary)] cursor-pointer transition"
            >
              <span>{tool.name}</span>
              <span className="text-[10px] text-[var(--pt-text-muted)] tabular-nums">
                {tool.call_count}
              </span>
            </button>
          ))}
        </div>
      </CollapsibleCard>
    </aside>
  );
});

function CollapsibleCard({
  title,
  icon,
  badge,
  defaultOpen = true,
  children,
}: {
  title: string;
  icon: React.ReactNode;
  badge?: React.ReactNode;
  defaultOpen?: boolean;
  children: React.ReactNode;
}) {
  const [open, setOpen] = useState(defaultOpen);

  return (
    <div className="surface-card overflow-hidden">
      <button
        type="button"
        onClick={() => setOpen((o) => !o)}
        className="w-full px-3 py-2 flex items-center justify-between gap-2 bg-[var(--pt-surface)] hover:bg-[var(--pt-surface-2)]/80 transition cursor-pointer"
      >
        <div className="flex items-center gap-1.5 min-w-0">
          {open ? (
            <ChevronDown className="w-3.5 h-3.5 text-[var(--pt-text-muted)] shrink-0" />
          ) : (
            <ChevronRight className="w-3.5 h-3.5 text-[var(--pt-text-muted)] shrink-0" />
          )}
          {icon}
          <span className="font-semibold text-[12px] text-[var(--pt-text)] truncate">{title}</span>
        </div>
        {badge}
      </button>
      {open && <div className="px-3 pb-3 pt-1 border-t border-[var(--pt-border)]/70">{children}</div>}
    </div>
  );
}

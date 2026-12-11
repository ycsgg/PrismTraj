import React, { useEffect, useMemo, useState } from 'react';
import {
  Search,
  ListFilter,
  GitBranch,
  ChevronRight,
  AlertTriangle,
  ArrowUpDown,
  Layers,
  Split,
  Sparkles,
  RotateCcw,
  EyeOff,
  MessageSquare,
  FolderKanban,
} from 'lucide-react';
import type {
  TrialCuration,
  TrialIR,
  TrialSummary,
  ViewCurationMode,
} from '../types/traj';
import { useI18n } from '../i18n';
import {
  formatCost,
  formatDuration,
  formatPrimaryMetricChip,
  getStatusClasses,
  hashStringDeterministic,
} from '../utils/format';
import {
  buildUnifiedSessions,
  getRoleTagClasses,
  type UnifiedSessionItem,
} from '../utils/curation';

export type TrialFilter = 'all' | 'passed' | 'failed' | 'evaluated' | 'issues';
export type TrialSort = 'score' | 'turns' | 'cost' | 'duration' | 'random';

interface SessionGroup {
  key: string;
  title: string;
  taskId?: string;
  items: UnifiedSessionItem[];
}

interface LeftSidebarProps {
  trials: TrialSummary[];
  activeTrialId: string | null;
  width: number;
  onWidthChange: (w: number) => void;
  onSelectTrial: (trialId: string) => void;
  onFilteredTrialsChange?: (ids: string[]) => void;
  // Active trial conversation & curation view state
  ir?: TrialIR | null;
  activeConvId?: string;
  onSelectConv?: (convId: string) => void;
  curation?: TrialCuration | null;
  viewCurationMode?: ViewCurationMode;
  onChangeViewCurationMode?: (mode: ViewCurationMode) => void;
  onResetCuration?: () => void;
  activeLaneId?: string | null;
  onSelectLane?: (laneId: string | null) => void;
}

export const LeftSidebar = React.memo(function LeftSidebar({
  trials,
  activeTrialId,
  width,
  onWidthChange,
  onSelectTrial,
  onFilteredTrialsChange,
  ir = null,
  activeConvId = '',
  onSelectConv,
  curation = null,
  viewCurationMode = 'raw',
  onChangeViewCurationMode,
  onResetCuration,
  activeLaneId = null,
  onSelectLane,
}: LeftSidebarProps) {
  const { t } = useI18n();
  // Left tab: 'sessions' (selected trial's unified session list)
  // Right tab: 'overview' (full trial list, moved to old File Tree slot)
  const [sidebarTab, setSidebarTab] = useState<'sessions' | 'overview'>(() =>
    activeTrialId ? 'sessions' : 'overview'
  );
  const [search, setSearch] = useState('');
  const [sessionSearch, setSessionSearch] = useState('');
  const [filter, setFilter] = useState<TrialFilter>('all');
  const [sort, setSort] = useState<TrialSort>('score');
  const [showAuxConvs, setShowAuxConvs] = useState(false);

  const isCurated = Boolean(curation && viewCurationMode === 'curated');

  useEffect(() => {
    setShowAuxConvs(false);
    setSessionSearch('');
  }, [activeTrialId]);

  const filteredTrials = useMemo(() => {
    const q = search.trim().toLowerCase();
    const list = trials.filter((tr) => {
      if (filter === 'passed' && tr.display_status !== 'passed') return false;
      if (filter === 'failed' && tr.display_status !== 'failed' && tr.display_status !== 'abandoned') {
        return false;
      }
      if (filter === 'evaluated' && tr.display_status !== 'evaluated') return false;
      if (filter === 'issues' && tr.issue_count === 0) return false;
      if (q) {
        const hay = [
          tr.id,
          tr.task_id,
          tr.name,
          ...Object.values(tr.axes ?? {}),
        ]
          .join(' ')
          .toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });

    const sorted = [...list].sort((a, b) => {
      switch (sort) {
        case 'score':
          return (b.score ?? -1) - (a.score ?? -1);
        case 'turns':
          return b.metrics.turns - a.metrics.turns;
        case 'cost':
          return b.metrics.cost_native - a.metrics.cost_native;
        case 'duration':
          return b.metrics.wall_ms - a.metrics.wall_ms;
        case 'random':
          return hashStringDeterministic(a.id) - hashStringDeterministic(b.id);
        default:
          return 0;
      }
    });
    return sorted;
  }, [trials, search, filter, sort]);

  useEffect(() => {
    onFilteredTrialsChange?.(filteredTrials.map((x) => x.id));
  }, [filteredTrials, onFilteredTrialsChange]);

  // Build unified session list (Curated merges AI-split/merged sessions directly alongside
  // annotated conversations, auto-folding superseded raw mixed convs & hide_by_default aux convs).
  const { primaryItems, auxItems } = useMemo(
    () =>
      buildUnifiedSessions(ir, curation, isCurated, {
        mainConv: t('mainConv'),
        splitBadge: t('curationSplitBadge'),
        mergedBadge: t('curationMergedBadge'),
        supersededBadge: t('curationSupersededBadge'),
        statelessRuns: t('curationStatelessRuns'),
      }),
    [ir, isCurated, curation, t]
  );

  const totalPrimaryCount = primaryItems.length;
  const totalAllSessionsCount = primaryItems.length + auxItems.length;
  const sessionQ = sessionSearch.trim().toLowerCase();

  const filterUnified = (items: UnifiedSessionItem[]) => {
    if (!sessionQ) return items;
    return items.filter((it) =>
      [it.title, it.id, it.roleTag, it.taskId, it.taskTitle, it.summary, it.badgeText]
        .filter(Boolean)
        .join(' ')
        .toLowerCase()
        .includes(sessionQ)
    );
  };

  const visiblePrimary = useMemo(() => filterUnified(primaryItems), [primaryItems, sessionQ]);
  const visibleAux = useMemo(() => filterUnified(auxItems), [auxItems, sessionQ]);

  // Group primary curated sessions by task_id when there are >=2 distinct tasks!
  const groupedPrimary = useMemo<SessionGroup[] | null>(() => {
    if (!isCurated) return null;
    const distinctTasks = new Set<string>();
    for (const it of visiblePrimary) {
      if (it.taskId) distinctTasks.add(it.taskId);
    }
    if (distinctTasks.size < 2) return null;

    const groupsMap = new Map<string, SessionGroup>();
    const orderedKeys: string[] = [];

    const ensureGroup = (key: string, title: string, taskId?: string) => {
      let g = groupsMap.get(key);
      if (!g) {
        g = { key, title, taskId, items: [] };
        groupsMap.set(key, g);
        orderedKeys.push(key);
      }
      return g;
    };

    for (const it of visiblePrimary) {
      if (it.taskId) {
        const gTitle = it.taskTitle || it.taskId;
        ensureGroup(`task:${it.taskId}`, gTitle, it.taskId).items.push(it);
      } else {
        const isGlobal = (it.roleTag ?? '').toLowerCase().includes('coord');
        ensureGroup(
          isGlobal ? '_global' : '_other',
          isGlobal ? t('curationGlobalGroup') : t('curationOtherGroup')
        ).items.push(it);
      }
    }

    // Put Global Orchestration first if present, then tasks in natural order, then Other last.
    orderedKeys.sort((a, b) => {
      if (a === '_global') return -1;
      if (b === '_global') return 1;
      if (a === '_other') return 1;
      if (b === '_other') return -1;
      return 0;
    });

    return orderedKeys.map((k) => groupsMap.get(k)!);
  }, [isCurated, visiblePrimary, t]);

  const isActiveInAux =
    isCurated &&
    !activeLaneId &&
    auxItems.some((item) => item.kind === 'conv' && item.id === activeConvId);
  const effectiveShowAux = showAuxConvs || isActiveInAux || Boolean(sessionQ);

  const handleSelectTrialAndShowSessions = (trialId: string) => {
    onSelectTrial(trialId);
    setSidebarTab('sessions');
  };

  const startResize = (e: React.MouseEvent) => {
    e.preventDefault();
    const startX = e.clientX;
    const startW = width;
    const onMove = (ev: MouseEvent) => {
      const next = Math.min(460, Math.max(220, startW + (ev.clientX - startX)));
      onWidthChange(next);
    };
    const onUp = () => {
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
    };
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
  };

  const renderSessionCard = (item: UnifiedSessionItem, showTaskChip: boolean) => {
    const isActive =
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
        onClick={() => {
          if (item.kind === 'lane') {
            onSelectLane?.(item.id);
          } else {
            onSelectLane?.(null);
            onSelectConv?.(item.id);
          }
        }}
        title={item.tooltip}
        className={`w-full px-2.5 py-2 rounded-md text-left transition cursor-pointer border ${
          isActive
            ? 'bg-blue-600 text-white border-blue-600 shadow-xs'
            : item.isAux
              ? 'bg-[var(--pt-surface-2)]/55 text-[var(--pt-text-muted)] border-dashed border-[var(--pt-border)] hover:border-[var(--pt-border-strong)] hover:text-[var(--pt-text)]'
              : 'bg-[var(--pt-surface-2)]/75 text-[var(--pt-text)] border-transparent hover:border-[var(--pt-border-strong)] hover:bg-[var(--pt-surface-2)]'
        }`}
      >
        <div className="flex items-center justify-between gap-1.5">
          <div className="flex items-center gap-1.5 min-w-0">
            <Icon
              className={`w-3 h-3 shrink-0 ${
                isActive
                  ? 'text-white/90'
                  : item.kind === 'lane'
                    ? 'text-blue-600 dark:text-blue-400'
                    : 'text-[var(--pt-text-muted)]'
              }`}
            />
            <span className="text-[11.5px] font-medium truncate">{item.title}</span>
          </div>
          <span
            className={`px-1.5 py-0 rounded text-[10px] font-mono tabular-nums shrink-0 ${
              isActive
                ? 'bg-white/20 text-white'
                : 'bg-[var(--pt-surface-3)] text-[var(--pt-text-muted)]'
            }`}
          >
            {item.messageCount}
          </span>
        </div>

        {(item.roleTag ||
          item.badgeText ||
          (showTaskChip && item.taskId) ||
          item.subtitleId ||
          (!isCurated && item.segmentCount > 1)) && (
          <div className="mt-1 flex flex-wrap items-center gap-1">
            {item.roleTag && (
              <span
                className={`px-1.5 py-0 rounded border text-[9.5px] font-semibold leading-tight ${getRoleTagClasses(
                  item.roleTag,
                  isActive
                )}`}
              >
                {item.roleTag}
              </span>
            )}
            {item.badgeText && (
              <span
                className={`px-1 py-0 rounded text-[9.5px] font-medium ${
                  isActive
                    ? 'bg-white/20 text-white'
                    : item.kind === 'lane'
                      ? 'bg-blue-500/12 text-blue-700 dark:text-blue-300'
                      : 'bg-amber-500/12 text-amber-700 dark:text-amber-300'
                }`}
              >
                {item.badgeText}
              </span>
            )}
            {showTaskChip && item.taskId && (
              <span
                className={`px-1 py-0 rounded font-mono text-[9.5px] ${
                  isActive
                    ? 'bg-white/20 text-white'
                    : 'bg-[var(--pt-surface-3)] text-[var(--pt-text-muted)]'
                }`}
              >
                {item.taskId}
              </span>
            )}
            {!isCurated && item.segmentCount > 1 && (
              <span
                className={`text-[9.5px] font-mono ${
                  isActive ? 'text-white/75' : 'text-[var(--pt-text-muted)]'
                }`}
              >
                {item.segmentCount} segs
              </span>
            )}
            {item.subtitleId && (
              <span
                className={`text-[9.5px] font-mono ml-auto ${
                  isActive ? 'text-white/70' : 'text-[var(--pt-text-muted)]'
                }`}
              >
                {item.subtitleId}
              </span>
            )}
          </div>
        )}

        {item.summary && (
          <div
            className={`mt-1 text-[10.5px] line-clamp-1 ${
              isActive ? 'text-white/85' : 'text-[var(--pt-text-muted)]'
            }`}
          >
            {item.summary}
          </div>
        )}
      </button>
    );
  };

  return (
    <aside
      style={{ width }}
      className="relative shrink-0 border-r border-[var(--pt-border)] bg-[var(--pt-surface)] flex flex-col min-h-0 select-none"
    >
      {/* Tabs: Left = Active Trial Sessions | Right = Trajectories Overview */}
      <div className="p-2 border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)]">
        <div className="grid grid-cols-2 gap-1 p-0.5 rounded-lg bg-[var(--pt-surface-3)]">
          <button
            type="button"
            onClick={() => setSidebarTab('sessions')}
            className={`inline-flex items-center justify-center gap-1.5 py-1 rounded-md text-[11.5px] font-semibold transition cursor-pointer ${
              sidebarTab === 'sessions'
                ? 'bg-[var(--pt-surface)] text-[var(--pt-text)] shadow-xs'
                : 'text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
            }`}
          >
            <GitBranch className="w-3.5 h-3.5" />
            <span>{t('sidebarSessions')}</span>
            {totalPrimaryCount > 1 && (
              <span className="px-1 rounded text-[10px] font-mono tabular-nums bg-[var(--pt-surface-3)] text-[var(--pt-text-muted)]">
                {totalPrimaryCount}
              </span>
            )}
          </button>
          <button
            type="button"
            onClick={() => setSidebarTab('overview')}
            className={`inline-flex items-center justify-center gap-1.5 py-1 rounded-md text-[11.5px] font-semibold transition cursor-pointer ${
              sidebarTab === 'overview'
                ? 'bg-[var(--pt-surface)] text-[var(--pt-text)] shadow-xs'
                : 'text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
            }`}
          >
            <ListFilter className="w-3.5 h-3.5" />
            <span>{t('sidebarOverview')}</span>
            {trials.length > 0 && (
              <span className="px-1 rounded text-[10px] font-mono tabular-nums bg-[var(--pt-surface-3)] text-[var(--pt-text-muted)]">
                {trials.length}
              </span>
            )}
          </button>
        </div>
      </div>

      {sidebarTab === 'sessions' ? (
        !ir ? (
          <div className="flex-1 flex flex-col items-center justify-center gap-2 p-6 text-center text-[12px] text-[var(--pt-text-muted)]">
            <GitBranch className="w-5 h-5 opacity-40" />
            <span>{t('noTrialSelected')}</span>
            <button
              type="button"
              onClick={() => setSidebarTab('overview')}
              className="mt-1 px-2.5 py-1 rounded-md bg-blue-600 text-white text-[11.5px] font-medium hover:bg-blue-700 transition cursor-pointer"
            >
              {t('sidebarOverview')}
            </button>
          </div>
        ) : (
          <>
            {/* Active Trial Mini-Header + Curated/Raw Toggle + Optional Filter */}
            <div className="p-2.5 border-b border-[var(--pt-border)] space-y-2 bg-[var(--pt-surface)]">
              <div className="flex items-center justify-between gap-1.5 min-w-0">
                <span
                  className="text-[11.5px] font-semibold text-[var(--pt-text)] truncate"
                  title={ir.summary.name}
                >
                  {ir.summary.task_id || ir.summary.name}
                </span>
                <span className="text-[10px] font-mono text-[var(--pt-text-muted)] tabular-nums shrink-0">
                  {ir.summary.metrics.turns}T
                </span>
              </div>

              {curation && onChangeViewCurationMode && (
                <div className="flex items-center gap-1">
                  <div className="flex-1 grid grid-cols-2 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] p-0.5 text-[11px]">
                    <button
                      type="button"
                      onClick={() => onChangeViewCurationMode('curated')}
                      className={`inline-flex items-center justify-center gap-1 py-0.5 rounded font-medium transition cursor-pointer ${
                        isCurated
                          ? 'bg-violet-600 text-white shadow-xs'
                          : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
                      }`}
                    >
                      <Sparkles className="w-3 h-3" />
                      <span className="truncate">{t('curationModeCurated')}</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => onChangeViewCurationMode('raw')}
                      className={`inline-flex items-center justify-center py-0.5 rounded font-medium transition cursor-pointer ${
                        !isCurated
                          ? 'bg-[var(--pt-surface)] text-[var(--pt-text)] shadow-xs'
                          : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
                      }`}
                    >
                      <span className="truncate">{t('curationModeRaw')}</span>
                    </button>
                  </div>
                  {onResetCuration && (
                    <button
                      type="button"
                      onClick={() => {
                        if (window.confirm(t('curationResetConfirm'))) {
                          onResetCuration();
                        }
                      }}
                      title={t('curationReset')}
                      className="p-1.5 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-muted)] hover:text-rose-600 hover:border-rose-400/60 transition cursor-pointer shrink-0"
                    >
                      <RotateCcw className="w-3 h-3" />
                    </button>
                  )}
                </div>
              )}

              {totalAllSessionsCount > 6 && (
                <div className="relative">
                  <Search className="w-3.5 h-3.5 text-[var(--pt-text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2" />
                  <input
                    type="text"
                    value={sessionSearch}
                    onChange={(e) => setSessionSearch(e.target.value)}
                    placeholder={t('searchSessions')}
                    className="w-full pl-8 pr-2.5 py-1 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[11.5px] text-[var(--pt-text)] focus:outline-none focus:border-blue-500"
                  />
                </div>
              )}
            </div>

            {/* Unified Scrollable Sessions List (auto-grouped by task_id when multi-task) */}
            <div className="flex-1 overflow-y-auto p-2 space-y-3">
              {groupedPrimary ? (
                groupedPrimary.map((grp) => (
                  <div key={grp.key} className="space-y-1">
                    <div className="px-1 flex items-center justify-between gap-1.5 text-[10.5px] font-semibold text-[var(--pt-text-muted)]">
                      <span className="inline-flex items-center gap-1 min-w-0 truncate">
                        <FolderKanban className="w-3 h-3 text-blue-500/80 shrink-0" />
                        <span className="truncate" title={grp.title}>
                          {grp.title}
                        </span>
                      </span>
                      {grp.taskId && (
                        <span className="font-mono text-[9.5px] opacity-75 shrink-0">
                          {grp.taskId.slice(0, 6)}
                        </span>
                      )}
                    </div>
                    <div className="space-y-1 pl-1.5 border-l border-[var(--pt-border)]/80">
                      {grp.items.map((it) => renderSessionCard(it, false))}
                    </div>
                  </div>
                ))
              ) : (
                <div className="space-y-1">
                  {visiblePrimary.map((it) => renderSessionCard(it, true))}
                </div>
              )}

              {/* Folded Auxiliary & Pre-Split Raw Conversations */}
              {isCurated && visibleAux.length > 0 && (
                <div className="space-y-1 pt-1.5 border-t border-[var(--pt-border)]">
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
                          : t('curationAuxConvs').replace('{n}', String(visibleAux.length))}
                      </span>
                    </span>
                    <span className="font-mono text-[10px] tabular-nums">{visibleAux.length}</span>
                  </button>
                  {effectiveShowAux && (
                    <div className="space-y-1 pt-0.5">
                      {visibleAux.map((it) => renderSessionCard(it, true))}
                    </div>
                  )}
                </div>
              )}
            </div>
          </>
        )
      ) : (
        /* Right Tab: Trajectories Overview (Trial List) */
        <>
          <div className="p-2.5 border-b border-[var(--pt-border)] space-y-2">
            <div className="relative">
              <Search className="w-3.5 h-3.5 text-[var(--pt-text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2" />
              <input
                type="text"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={t('searchTrials')}
                className="w-full pl-8 pr-2.5 py-1.5 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[12px] text-[var(--pt-text)] focus:outline-none focus:border-blue-500"
              />
            </div>

            <div className="flex flex-wrap gap-1">
              {(
                [
                  ['all', t('filterAll')],
                  ['passed', t('filterPassed')],
                  ['failed', t('filterFailed')],
                  ['evaluated', t('filterEvaluated')],
                  ['issues', t('filterIssues')],
                ] as const
              ).map(([key, label]) => (
                <button
                  key={key}
                  type="button"
                  onClick={() => setFilter(key)}
                  className={`px-2 py-0.5 rounded-full text-[11px] font-medium border transition cursor-pointer ${
                    filter === key
                      ? 'bg-blue-600 text-white border-blue-600'
                      : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:border-[var(--pt-border-strong)]'
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>

            <div className="flex items-center justify-between gap-2 text-[11px] text-[var(--pt-text-muted)]">
              <span className="font-mono tabular-nums">
                {filteredTrials.length} {t('trialsCount')}
              </span>
              <div className="inline-flex items-center gap-1">
                <ArrowUpDown className="w-3 h-3" />
                <select
                  value={sort}
                  onChange={(e) => setSort(e.target.value as TrialSort)}
                  className="bg-[var(--pt-surface-2)] border border-[var(--pt-border)] rounded px-1.5 py-0.5 text-[11px] text-[var(--pt-text)] focus:outline-none cursor-pointer"
                >
                  <option value="score">{t('sortScore')}</option>
                  <option value="turns">{t('sortTurns')}</option>
                  <option value="cost">{t('sortCost')}</option>
                  <option value="duration">{t('sortDuration')}</option>
                  <option value="random">{t('sortRandom')}</option>
                </select>
              </div>
            </div>
          </div>

          <div className="flex-1 overflow-y-auto divide-y divide-[var(--pt-border)]/70">
            {filteredTrials.length === 0 ? (
              <div className="p-6 text-center text-[12px] text-[var(--pt-text-muted)]">
                {t('noTrialsMatch')}
              </div>
            ) : (
              filteredTrials.map((tr) => {
                const active = tr.id === activeTrialId;
                const st = getStatusClasses(tr.display_status);
                return (
                  <button
                    key={tr.id}
                    type="button"
                    onClick={() => handleSelectTrialAndShowSessions(tr.id)}
                    className={`w-full px-3 py-2.5 text-left transition cursor-pointer border-l-2 ${
                      active
                        ? 'bg-[var(--pt-accent-soft)] border-l-blue-600'
                        : 'border-l-transparent hover:bg-[var(--pt-surface-2)]'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-1.5">
                      <div className="flex items-center gap-1.5 min-w-0">
                        <span className={`w-2 h-2 rounded-full shrink-0 ${st.dot}`} />
                        <span className="font-semibold text-[12px] text-[var(--pt-text)] truncate">
                          {tr.task_id}
                        </span>
                      </div>
                      {(() => {
                        const pmChip = formatPrimaryMetricChip(
                          tr.primary_metric,
                          tr.primary_metric_value,
                          false
                        );
                        if (pmChip) {
                          return (
                            <span
                              title={
                                tr.primary_metric
                                  ? `${tr.primary_metric}: ${pmChip}`
                                  : pmChip
                              }
                              className={`font-mono text-[10.5px] font-bold tabular-nums px-1.5 py-0 rounded border shrink-0 max-w-[110px] truncate ${st.bg} ${st.text} ${st.border}`}
                            >
                              {pmChip}
                            </span>
                          );
                        }
                        if (tr.display_status === 'evaluated') {
                          return (
                            <span
                              className={`font-mono text-[10px] font-bold px-1.5 py-0 rounded border shrink-0 ${st.bg} ${st.text} ${st.border}`}
                            >
                              {tr.score !== undefined ? tr.score.toFixed(2) : t('statusEvaluated')}
                            </span>
                          );
                        }
                        if (tr.score !== undefined) {
                          return (
                            <span
                              className={`font-mono text-[11px] font-bold tabular-nums px-1.5 py-0 rounded ${st.bg} ${st.text}`}
                            >
                              {(tr.score * 100).toFixed(0)}
                            </span>
                          );
                        }
                        return null;
                      })()}
                    </div>

                    <div className="mt-1 flex flex-wrap gap-1">
                      {Object.entries(tr.axes ?? {})
                        .slice(0, 2)
                        .map(([k, v]) => (
                          <span
                            key={k}
                            className="px-1.5 py-0 rounded bg-[var(--pt-surface-3)] text-[10px] font-mono text-[var(--pt-text-secondary)] truncate max-w-[130px]"
                          >
                            {v}
                          </span>
                        ))}
                      {tr.issue_count > 0 && (
                        <span className="inline-flex items-center gap-0.5 px-1 py-0 rounded bg-amber-500/15 text-amber-700 dark:text-amber-300 font-mono text-[10px] font-semibold">
                          <AlertTriangle className="w-2.5 h-2.5" />
                          {tr.issue_count}
                        </span>
                      )}
                    </div>

                    <div className="mt-1.5 flex items-center justify-between text-[10.5px] font-mono text-[var(--pt-text-muted)] tabular-nums">
                      <span>{tr.metrics.turns}T · {tr.metrics.message_count}M</span>
                      <span>{formatDuration(tr.metrics.wall_ms)}</span>
                      <span>{formatCost(tr.metrics.cost_native, tr.metrics.currency)}</span>
                    </div>
                  </button>
                );
              })
            )}
          </div>
        </>
      )}

      {/* Resize Handle */}
      <div
        onMouseDown={startResize}
        title="Drag to resize"
        className="absolute top-0 right-0 bottom-0 w-1 cursor-col-resize hover:bg-blue-500/50 transition"
      />
    </aside>
  );
});

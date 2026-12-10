import React, { useMemo, useState } from 'react';
import {
  Search,
  ListFilter,
  FolderTree,
  Folder,
  FolderOpen,
  FileText,
  ChevronRight,
  ChevronDown,
  AlertTriangle,
  ArrowUpDown,
} from 'lucide-react';
import type { FileTreeNode, TrialSummary } from '../types/traj';
import { useI18n } from '../i18n';
import {
  formatCost,
  formatDuration,
  getStatusClasses,
  hashStringDeterministic,
} from '../utils/format';

export type TrialFilter = 'all' | 'passed' | 'failed' | 'issues';
export type TrialSort = 'score' | 'turns' | 'cost' | 'duration' | 'random';

interface LeftSidebarProps {
  trials: TrialSummary[];
  tree: FileTreeNode | null;
  activeTrialId: string | null;
  width: number;
  onWidthChange: (w: number) => void;
  onSelectTrial: (trialId: string) => void;
  onFilteredTrialsChange?: (ids: string[]) => void;
}

export const LeftSidebar = React.memo(function LeftSidebar({
  trials,
  tree,
  activeTrialId,
  width,
  onWidthChange,
  onSelectTrial,
  onFilteredTrialsChange,
}: LeftSidebarProps) {
  const { t } = useI18n();
  const [sidebarTab, setSidebarTab] = useState<'overview' | 'tree'>('overview');
  const [search, setSearch] = useState('');
  const [filter, setFilter] = useState<TrialFilter>('all');
  const [sort, setSort] = useState<TrialSort>('score');

  const filteredTrials = useMemo(() => {
    const q = search.trim().toLowerCase();
    const list = trials.filter((tr) => {
      if (filter === 'passed' && tr.display_status !== 'passed') return false;
      if (filter === 'failed' && tr.display_status !== 'failed' && tr.display_status !== 'abandoned') {
        return false;
      }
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

  React.useEffect(() => {
    onFilteredTrialsChange?.(filteredTrials.map((x) => x.id));
  }, [filteredTrials, onFilteredTrialsChange]);

  const startResize = (e: React.MouseEvent) => {
    e.preventDefault();
    const startX = e.clientX;
    const startW = width;
    const onMove = (ev: MouseEvent) => {
      const next = Math.min(440, Math.max(220, startW + (ev.clientX - startX)));
      onWidthChange(next);
    };
    const onUp = () => {
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
    };
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
  };

  return (
    <aside
      style={{ width }}
      className="relative shrink-0 border-r border-[var(--pt-border)] bg-[var(--pt-surface)] flex flex-col min-h-0 select-none"
    >
      {/* Tabs: Trajectory Overview / File Tree */}
      <div className="p-2 border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)]">
        <div className="grid grid-cols-2 gap-1 p-0.5 rounded-lg bg-[var(--pt-surface-3)]">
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
            {t('sidebarOverview')}
          </button>
          <button
            type="button"
            onClick={() => setSidebarTab('tree')}
            className={`inline-flex items-center justify-center gap-1.5 py-1 rounded-md text-[11.5px] font-semibold transition cursor-pointer ${
              sidebarTab === 'tree'
                ? 'bg-[var(--pt-surface)] text-[var(--pt-text)] shadow-xs'
                : 'text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
            }`}
          >
            <FolderTree className="w-3.5 h-3.5" />
            {t('sidebarTree')}
          </button>
        </div>
      </div>

      {sidebarTab === 'overview' ? (
        <>
          {/* Search, Filter Chips & Sort */}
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

          {/* Trial List */}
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
                    onClick={() => onSelectTrial(tr.id)}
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
                      {tr.score !== undefined && (
                        <span
                          className={`font-mono text-[11px] font-bold tabular-nums px-1.5 py-0 rounded ${st.bg} ${st.text}`}
                        >
                          {(tr.score * 100).toFixed(0)}
                        </span>
                      )}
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
      ) : (
        /* File Tree Tab */
        <div className="flex-1 overflow-y-auto p-2 text-[12px]">
          {tree ? (
            <TreeNodeView
              node={tree}
              depth={0}
              activeTrialId={activeTrialId}
              onSelectTrial={onSelectTrial}
            />
          ) : (
            <div className="p-4 text-center text-[var(--pt-text-muted)]">No file tree</div>
          )}
        </div>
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

function TreeNodeView({
  node,
  depth,
  activeTrialId,
  onSelectTrial,
}: {
  node: FileTreeNode;
  depth: number;
  activeTrialId: string | null;
  onSelectTrial: (trialId: string) => void;
}) {
  const [open, setOpen] = useState(true);

  if (node.kind === 'dir') {
    return (
      <div>
        <button
          type="button"
          onClick={() => setOpen((o) => !o)}
          style={{ paddingLeft: `${depth * 12 + 6}px` }}
          className="w-full py-1 pr-2 rounded flex items-center gap-1.5 text-left hover:bg-[var(--pt-surface-2)] text-[var(--pt-text)] font-medium cursor-pointer"
        >
          {open ? (
            <ChevronDown className="w-3.5 h-3.5 text-[var(--pt-text-muted)] shrink-0" />
          ) : (
            <ChevronRight className="w-3.5 h-3.5 text-[var(--pt-text-muted)] shrink-0" />
          )}
          {open ? (
            <FolderOpen className="w-3.5 h-3.5 text-blue-500 shrink-0" />
          ) : (
            <Folder className="w-3.5 h-3.5 text-blue-500 shrink-0" />
          )}
          <span className="truncate">{node.name}</span>
        </button>
        {open &&
          node.children?.map((child) => (
            <TreeNodeView
              key={child.path}
              node={child}
              depth={depth + 1}
              activeTrialId={activeTrialId}
              onSelectTrial={onSelectTrial}
            />
          ))}
      </div>
    );
  }

  const isTrial = node.kind === 'trial' && Boolean(node.trial_id);
  const active = isTrial && node.trial_id === activeTrialId;
  const st = node.display_status ? getStatusClasses(node.display_status) : null;

  return (
    <button
      type="button"
      disabled={!isTrial}
      onClick={() => node.trial_id && onSelectTrial(node.trial_id)}
      style={{ paddingLeft: `${depth * 12 + 22}px` }}
      className={`w-full py-1.5 pr-2 rounded flex items-center justify-between gap-1.5 text-left transition ${
        isTrial ? 'cursor-pointer' : 'opacity-65 cursor-default'
      } ${
        active
          ? 'bg-[var(--pt-accent-soft)] text-blue-700 dark:text-blue-300 font-semibold'
          : 'hover:bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)]'
      }`}
    >
      <div className="flex items-center gap-1.5 min-w-0">
        {st ? (
          <span className={`w-2 h-2 rounded-full shrink-0 ${st.dot}`} />
        ) : (
          <FileText className="w-3.5 h-3.5 text-[var(--pt-text-muted)] shrink-0" />
        )}
        <span className="truncate font-mono text-[11px]">{node.name}</span>
      </div>
      {node.turns !== undefined && (
        <span className="font-mono text-[10px] text-[var(--pt-text-muted)] tabular-nums shrink-0">
          {node.turns}T
        </span>
      )}
    </button>
  );
}

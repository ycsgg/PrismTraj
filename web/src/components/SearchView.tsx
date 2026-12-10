import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Search,
  AlertTriangle,
  ExternalLink,
  Loader2,
  X,
  Layers,
  List,
  ChevronLeft,
  ChevronRight,
  GitBranch,
  Filter,
  RotateCcw,
} from 'lucide-react';
import { analyticsClient } from '../api/analyticsClient';
import { useI18n, type I18nKey } from '../i18n';
import type { DatasetSummary } from '../types/traj';
import type {
  SearchHit,
  SearchPreset,
  SearchResponse,
  SnippetSegment,
} from '../types/analytics';
import { getStatusClasses } from '../utils/format';

interface SearchViewProps {
  datasets: DatasetSummary[];
  activeDatasetId: string | null;
  initialQuery?: string;
  initialPreset?: SearchPreset | null;
  focusTick?: number;
  reloadToken?: number;
  onQueryChange?: (q: string) => void;
  onOpenHit: (hit: SearchHit, query: string) => void;
  onOpenTrial: (trialId: string, datasetId?: string) => void;
}

const PAGE_LIMIT = 60;

const BLOCK_TYPE_OPTIONS: Array<{ value: string; labelKey: I18nKey }> = [
  { value: '', labelKey: 'searchBlockAll' },
  { value: 'text', labelKey: 'searchBlockText' },
  { value: 'thinking', labelKey: 'searchBlockThinking' },
  { value: 'tool_use', labelKey: 'searchBlockToolUse' },
  { value: 'tool_result', labelKey: 'searchBlockToolResult' },
  { value: 'tool_span', labelKey: 'searchBlockToolSpan' },
  { value: 'net', labelKey: 'searchBlockNet' },
  { value: 'diagnostic', labelKey: 'searchBlockDiagnostic' },
  { value: 'verifier', labelKey: 'searchBlockVerifier' },
];

function blockTypeBadgeStyle(bt: string, isError?: boolean): string {
  if (isError) {
    return 'border-rose-500/40 bg-rose-500/12 text-rose-700 dark:text-rose-300';
  }
  switch (bt) {
    case 'text':
      return 'border-slate-400/35 bg-slate-500/10 text-[var(--pt-text-secondary)]';
    case 'thinking':
      return 'border-violet-500/35 bg-violet-500/10 text-violet-700 dark:text-violet-300';
    case 'tool_use':
      return 'border-blue-500/35 bg-blue-500/10 text-blue-700 dark:text-blue-300';
    case 'tool_result':
      return 'border-emerald-500/35 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300';
    case 'tool_span':
      return 'border-cyan-500/35 bg-cyan-500/10 text-cyan-700 dark:text-cyan-300';
    case 'net':
      return 'border-indigo-500/35 bg-indigo-500/10 text-indigo-700 dark:text-indigo-300';
    case 'diagnostic':
      return 'border-amber-500/40 bg-amber-500/12 text-amber-800 dark:text-amber-300';
    case 'verifier':
      return 'border-teal-500/35 bg-teal-500/10 text-teal-700 dark:text-teal-300';
    default:
      return 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)]';
  }
}

function blockTypeLabelKey(bt: string): I18nKey | null {
  const found = BLOCK_TYPE_OPTIONS.find((opt) => opt.value === bt);
  return found ? found.labelKey : null;
}

export function SearchView({
  datasets,
  activeDatasetId,
  initialQuery = '',
  initialPreset,
  focusTick = 0,
  reloadToken = 0,
  onQueryChange,
  onOpenHit,
  onOpenTrial,
}: SearchViewProps) {
  const { t } = useI18n();
  const inputRef = useRef<HTMLInputElement | null>(null);

  // Query & search flags
  const [queryInput, setQueryInput] = useState(() =>
    initialPreset ? (initialPreset.query ?? '') : initialQuery
  );
  const [debouncedQuery, setDebouncedQuery] = useState(() =>
    initialPreset ? (initialPreset.query ?? '') : initialQuery
  );
  const [regexMode, setRegexMode] = useState(false);
  const [caseSensitive, setCaseSensitive] = useState(false);
  const [onlyErrors, setOnlyErrors] = useState(() => Boolean(initialPreset?.only_errors));

  // Filters
  const [scopeAllDatasets, setScopeAllDatasets] = useState(() =>
    Boolean(initialPreset?.scope_all_datasets)
  );
  const [statusFilter, setStatusFilter] = useState<string>(() => initialPreset?.status ?? 'all');
  const [axisFilters, setAxisFilters] = useState<Record<string, string>>(() =>
    initialPreset?.axes ? { ...initialPreset.axes } : {}
  );
  const [toolFilter, setToolFilter] = useState<string>(() => initialPreset?.tool_name ?? '');
  const [trialFilter, setTrialFilter] = useState<string>(() => initialPreset?.trial_id ?? '');
  const [blockType, setBlockType] = useState<string>(() => initialPreset?.block_types?.[0] ?? '');

  // Display & pagination
  const [groupMode, setGroupMode] = useState<'trial' | 'flat'>('trial');
  const [offset, setOffset] = useState(0);

  // Response state
  const [data, setData] = useState<SearchResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Track last applied preset id so we don't reapply unnecessarily
  const lastPresetIdRef = useRef<number | undefined>(initialPreset?.id);

  // Apply initialPreset whenever a new preset arrives (e.g. from FunnelView "搜调用" / "搜域名")
  useEffect(() => {
    if (!initialPreset) return;
    if (initialPreset.id !== undefined && initialPreset.id === lastPresetIdRef.current) return;
    lastPresetIdRef.current = initialPreset.id;

    const nextQ = initialPreset.query ?? '';
    setQueryInput(nextQ);
    setDebouncedQuery(nextQ);
    onQueryChange?.(nextQ);
    setRegexMode(false);
    setCaseSensitive(false);
    setOnlyErrors(Boolean(initialPreset.only_errors));
    setToolFilter(initialPreset.tool_name ?? '');
    setTrialFilter(initialPreset.trial_id ?? '');
    setBlockType(initialPreset.block_types?.[0] ?? '');
    setStatusFilter(initialPreset.status ?? 'all');
    setAxisFilters(initialPreset.axes ? { ...initialPreset.axes } : {});
    if (typeof initialPreset.scope_all_datasets === 'boolean') {
      setScopeAllDatasets(initialPreset.scope_all_datasets);
    }
    setOffset(0);
  }, [initialPreset, onQueryChange]);

  // Auto-focus search input on mount or Cmd+K
  useEffect(() => {
    const id = requestAnimationFrame(() => {
      inputRef.current?.focus();
      inputRef.current?.select();
    });
    return () => cancelAnimationFrame(id);
  }, [focusTick]);

  // 200ms debounced search on queryInput changes
  useEffect(() => {
    const timer = setTimeout(() => {
      setDebouncedQuery(queryInput);
      onQueryChange?.(queryInput);
      setOffset(0);
    }, 200);
    return () => clearTimeout(timer);
  }, [queryInput, onQueryChange]);

  const scopedDatasetIds = useMemo(() => {
    if (scopeAllDatasets || !activeDatasetId) return undefined;
    return [activeDatasetId];
  }, [scopeAllDatasets, activeDatasetId]);

  // Reset offset whenever any filter changes
  useEffect(() => {
    setOffset(0);
  }, [scopedDatasetIds, trialFilter, statusFilter, axisFilters, toolFilter, blockType, regexMode, caseSensitive, onlyErrors]);

  // Execute search request
  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);

    const cleanAxes: Record<string, string> = {};
    for (const [k, v] of Object.entries(axisFilters)) {
      if (v) cleanAxes[k] = v;
    }

    (async () => {
      try {
        const res = await analyticsClient.searchTrajectories({
          query: debouncedQuery,
          regex: regexMode || undefined,
          case_sensitive: caseSensitive || undefined,
          dataset_ids: scopedDatasetIds,
          trial_ids: trialFilter ? [trialFilter] : undefined,
          axes: Object.keys(cleanAxes).length > 0 ? cleanAxes : undefined,
          status: statusFilter !== 'all' ? statusFilter : undefined,
          block_types: blockType ? [blockType] : undefined,
          tool_names: toolFilter ? [toolFilter] : undefined,
          only_errors: onlyErrors || undefined,
          limit: PAGE_LIMIT,
          offset,
        });
        if (!cancelled) {
          setData(res);
        }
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
  }, [
    debouncedQuery,
    regexMode,
    caseSensitive,
    onlyErrors,
    scopedDatasetIds,
    statusFilter,
    axisFilters,
    toolFilter,
    trialFilter,
    blockType,
    offset,
    reloadToken,
  ]);

  const triggerImmediateSearch = useCallback(() => {
    setDebouncedQuery(queryInput);
    onQueryChange?.(queryInput);
    setOffset(0);
  }, [queryInput, onQueryChange]);

  const hasActiveFilters = useMemo(() => {
    return (
      statusFilter !== 'all' ||
      Boolean(toolFilter) ||
      Boolean(trialFilter) ||
      Boolean(blockType) ||
      onlyErrors ||
      regexMode ||
      caseSensitive ||
      Object.values(axisFilters).some(Boolean)
    );
  }, [statusFilter, toolFilter, trialFilter, blockType, onlyErrors, regexMode, caseSensitive, axisFilters]);

  const clearAllFilters = () => {
    setStatusFilter('all');
    setToolFilter('');
    setTrialFilter('');
    setBlockType('');
    setOnlyErrors(false);
    setRegexMode(false);
    setCaseSensitive(false);
    setAxisFilters({});
    setOffset(0);
  };

  // Group hits by trial preserving result order
  const groupedByTrial = useMemo(() => {
    const groups: Array<{
      trial_id: string;
      dataset_id: string;
      trial_name: string;
      task_id: string;
      display_status: SearchHit['display_status'];
      axes: Record<string, string>;
      hits: SearchHit[];
    }> = [];
    const byId = new Map<string, (typeof groups)[number]>();
    for (const h of data?.hits ?? []) {
      let g = byId.get(h.trial_id);
      if (!g) {
        g = {
          trial_id: h.trial_id,
          dataset_id: h.dataset_id,
          trial_name: h.trial_name,
          task_id: h.task_id,
          display_status: h.display_status,
          axes: h.axes ?? {},
          hits: [],
        };
        byId.set(h.trial_id, g);
        groups.push(g);
      }
      g.hits.push(h);
    }
    return groups;
  }, [data]);

  const availableAxes = data?.available_axes ?? [];
  const axisValues = data?.axis_values ?? {};
  const availableTools = data?.available_tools ?? [];

  const totalHits = data?.total_hits ?? 0;
  const currentPage = Math.floor(offset / PAGE_LIMIT) + 1;
  const totalPages = Math.max(1, Math.ceil(totalHits / PAGE_LIMIT));

  // Top clickable facets for quick drill-down
  const topBlockFacets = useMemo(() => (data?.facets?.by_block_type ?? []).slice(0, 5), [data]);
  const topToolFacets = useMemo(() => (data?.facets?.by_tool ?? []).slice(0, 6), [data]);

  const renderBlockTypeLabel = (bt: string) => {
    const k = blockTypeLabelKey(bt);
    return k ? t(k) : bt;
  };

  return (
    <div className="flex-1 flex flex-col min-h-0 overflow-hidden blueprint-grid">
      {/* Compact Top Search + Filter Header */}
      <div className="shrink-0 bg-[var(--pt-surface)] border-b border-[var(--pt-border)] px-4 py-2.5 space-y-2">
        <div className="max-w-[1440px] mx-auto space-y-2">
          {/* Row 1: Main Search Input + Regex / Case / Only Errors Toggles */}
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative flex-1 min-w-[260px] flex items-center">
              <Search className="w-4 h-4 text-[var(--pt-text-muted)] absolute left-3 pointer-events-none" />
              <input
                ref={inputRef}
                type="text"
                value={queryInput}
                onChange={(e) => setQueryInput(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    e.preventDefault();
                    triggerImmediateSearch();
                  }
                }}
                placeholder={t('searchPlaceholder')}
                className="w-full pl-9 pr-24 py-1.5 rounded-lg border border-[var(--pt-border-strong)] bg-[var(--pt-surface-2)] text-[13px] text-[var(--pt-text)] placeholder:text-[var(--pt-text-muted)] focus:outline-none focus:border-blue-500 focus:ring-2 focus:ring-blue-500/15 transition"
              />
              {/* Inline clear + Regex + Case toggles inside right edge of input */}
              <div className="absolute right-1.5 flex items-center gap-1">
                {queryInput && (
                  <button
                    type="button"
                    onClick={() => {
                      setQueryInput('');
                      setDebouncedQuery('');
                      onQueryChange?.('');
                      inputRef.current?.focus();
                    }}
                    title="Clear"
                    className="p-1 rounded text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] cursor-pointer"
                  >
                    <X className="w-3.5 h-3.5" />
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => setRegexMode((v) => !v)}
                  title={t('searchRegex')}
                  className={`px-1.5 py-0.5 rounded font-mono text-[11px] font-semibold border transition cursor-pointer ${
                    regexMode
                      ? 'border-blue-500 bg-blue-600 text-white'
                      : 'border-[var(--pt-border)] bg-[var(--pt-surface)] text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
                  }`}
                >
                  .*
                </button>
                <button
                  type="button"
                  onClick={() => setCaseSensitive((v) => !v)}
                  title={t('searchCaseSensitive')}
                  className={`px-1.5 py-0.5 rounded font-mono text-[11px] font-semibold border transition cursor-pointer ${
                    caseSensitive
                      ? 'border-blue-500 bg-blue-600 text-white'
                      : 'border-[var(--pt-border)] bg-[var(--pt-surface)] text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
                  }`}
                >
                  Aa
                </button>
              </div>
            </div>

            {/* Errors Only Toggle */}
            <button
              type="button"
              onClick={() => setOnlyErrors((v) => !v)}
              className={`inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg border text-[12px] font-semibold transition cursor-pointer shrink-0 ${
                onlyErrors
                  ? 'border-rose-500 bg-rose-600 text-white shadow-xs'
                  : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:border-rose-500/50 hover:text-rose-600 dark:hover:text-rose-400'
              }`}
            >
              <AlertTriangle className="w-3.5 h-3.5" />
              <span>{t('searchOnlyErrors')}</span>
            </button>

            {/* Dataset Scope Toggle */}
            {datasets.length > 1 && (
              <div className="inline-flex items-center rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)] p-0.5 text-[11.5px] shrink-0">
                <button
                  type="button"
                  onClick={() => setScopeAllDatasets(false)}
                  className={`px-2.5 py-1 rounded-md font-medium transition cursor-pointer ${
                    !scopeAllDatasets
                      ? 'bg-[var(--pt-surface)] text-[var(--pt-text)] shadow-2xs font-semibold'
                      : 'text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
                  }`}
                >
                  {t('scopeCurrentDataset')}
                </button>
                <button
                  type="button"
                  onClick={() => setScopeAllDatasets(true)}
                  className={`px-2.5 py-1 rounded-md font-medium transition cursor-pointer ${
                    scopeAllDatasets
                      ? 'bg-[var(--pt-surface)] text-[var(--pt-text)] shadow-2xs font-semibold'
                      : 'text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
                  }`}
                >
                  {t('scopeAllDatasets')} ({datasets.length})
                </button>
              </div>
            )}
          </div>

          {/* Row 2: Compact Filter Strip (Status, Dynamic Axes, Tool Name, Clear) */}
          <div className="flex flex-wrap items-center gap-1.5 text-[11.5px]">
            <span className="inline-flex items-center gap-1 text-[11px] font-semibold text-[var(--pt-text-muted)] mr-0.5">
              <Filter className="w-3 h-3" />
              {t('axisFilters')}:
            </span>

            {trialFilter && (
              <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md border border-blue-500/40 bg-blue-600/12 text-blue-700 dark:text-blue-300 font-mono text-[11px] font-semibold">
                <span>
                  {t('searchScopedTrial')}: {trialFilter}
                </span>
                <button
                  type="button"
                  onClick={() => setTrialFilter('')}
                  className="hover:text-blue-900 dark:hover:text-white cursor-pointer"
                >
                  <X className="w-3 h-3" />
                </button>
              </span>
            )}

            {/* Status dropdown */}
            <label className="inline-flex items-center gap-1 bg-[var(--pt-surface-2)] border border-[var(--pt-border)] rounded-md px-2 py-0.5">
              <span className="text-[var(--pt-text-muted)]">{t('searchStatusLabel')}=</span>
              <select
                value={statusFilter}
                onChange={(e) => setStatusFilter(e.target.value)}
                className="bg-transparent text-[var(--pt-text)] font-medium focus:outline-none cursor-pointer"
              >
                <option value="all">{t('filterAll')}</option>
                <option value="passed">{t('filterPassed')}</option>
                <option value="failed">{t('filterFailed')}</option>
                <option value="issues">{t('filterIssues')}</option>
              </select>
            </label>

            {/* Dynamic Axis dropdowns */}
            {availableAxes.map((ax) => {
              const vals = axisValues[ax] ?? [];
              if (vals.length === 0) return null;
              return (
                <label
                  key={ax}
                  className="inline-flex items-center gap-1 bg-[var(--pt-surface-2)] border border-[var(--pt-border)] rounded-md px-2 py-0.5"
                >
                  <span className="font-mono text-[var(--pt-text-muted)]">{ax}=</span>
                  <select
                    value={axisFilters[ax] ?? ''}
                    onChange={(e) =>
                      setAxisFilters((prev) => ({ ...prev, [ax]: e.target.value }))
                    }
                    className="bg-transparent text-[var(--pt-text)] font-mono focus:outline-none cursor-pointer max-w-[140px]"
                  >
                    <option value="">{t('allValues')}</option>
                    {vals.map((v) => (
                      <option key={v} value={v}>
                        {v}
                      </option>
                    ))}
                  </select>
                </label>
              );
            })}

            {/* Tool Name dropdown */}
            {availableTools.length > 0 && (
              <label className="inline-flex items-center gap-1 bg-[var(--pt-surface-2)] border border-[var(--pt-border)] rounded-md px-2 py-0.5">
                <span className="text-[var(--pt-text-muted)]">{t('searchToolLabel')}=</span>
                <select
                  value={toolFilter}
                  onChange={(e) => setToolFilter(e.target.value)}
                  className="bg-transparent text-[var(--pt-text)] font-mono focus:outline-none cursor-pointer max-w-[160px]"
                >
                  <option value="">{t('allValues')}</option>
                  {availableTools.map((tn) => (
                    <option key={tn} value={tn}>
                      {tn}
                    </option>
                  ))}
                </select>
              </label>
            )}

            {hasActiveFilters && (
              <button
                type="button"
                onClick={clearAllFilters}
                className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-[11px] font-medium text-blue-600 dark:text-blue-400 hover:bg-blue-500/10 transition cursor-pointer"
              >
                <RotateCcw className="w-3 h-3" />
                <span>{t('searchClearFilters')}</span>
              </button>
            )}
          </div>

          {/* Row 3: Block Type Pill Bar */}
          <div className="flex flex-wrap items-center gap-1">
            {BLOCK_TYPE_OPTIONS.map((opt) => {
              const active = blockType === opt.value;
              const facetCount =
                opt.value === ''
                  ? undefined
                  : data?.facets?.by_block_type?.find((f) => f.key === opt.value)?.count;
              return (
                <button
                  key={opt.value || 'all'}
                  type="button"
                  onClick={() => setBlockType(opt.value)}
                  className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-md border text-[11.5px] font-medium transition cursor-pointer ${
                    active
                      ? 'border-blue-500/60 bg-blue-600 text-white shadow-2xs'
                      : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:border-[var(--pt-border-strong)] hover:text-[var(--pt-text)]'
                  }`}
                >
                  <span>{t(opt.labelKey)}</span>
                  {facetCount != null && facetCount > 0 && (
                    <span
                      className={`font-mono text-[10px] tabular-nums ${
                        active ? 'text-white/85' : 'text-[var(--pt-text-muted)]'
                      }`}
                    >
                      {facetCount}
                    </span>
                  )}
                </button>
              );
            })}
          </div>
        </div>
      </div>

      {/* Results Header Bar (Summary + Facet Drill-down Chips + Group Toggle) */}
      <div className="shrink-0 bg-[var(--pt-surface-2)] border-b border-[var(--pt-border)] px-4 py-1.5">
        <div className="max-w-[1440px] mx-auto flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2 min-w-0">
            <span className="font-mono text-[11.5px] tabular-nums text-[var(--pt-text-secondary)] flex items-center gap-1.5">
              {loading && <Loader2 className="w-3.5 h-3.5 animate-spin text-blue-600" />}
              <span>
                {t('searchHitsPrefix')}{' '}
                <strong className="text-[var(--pt-text)]">{totalHits}</strong>{' '}
                {t('searchHitsUnit')} · {t('searchTrialsCoveredPrefix')}{' '}
                <strong className="text-[var(--pt-text)]">
                  {data?.total_trials_matched ?? 0}
                </strong>{' '}
                {t('trialsCount')} ·{' '}
                <span className="text-[var(--pt-text-muted)]">
                  {(data?.elapsed_ms ?? 0).toFixed(1)} ms
                </span>
              </span>
            </span>

            {/* Clickable Facet Chips (Top Tools & Block Types) */}
            {(topToolFacets.length > 0 || topBlockFacets.length > 0) && (
              <div className="hidden xl:flex items-center gap-1 pl-2 border-l border-[var(--pt-border)]">
                <span className="text-[10.5px] text-[var(--pt-text-muted)] mr-0.5">
                  {t('searchFacetsLabel')}:
                </span>
                {topToolFacets.slice(0, 4).map((fc) => {
                  const active = toolFilter === fc.key;
                  return (
                    <button
                      key={`tool-${fc.key}`}
                      type="button"
                      onClick={() => setToolFilter(active ? '' : fc.key)}
                      className={`inline-flex items-center gap-1 px-1.5 py-0 rounded border font-mono text-[10.5px] tabular-nums transition cursor-pointer ${
                        active
                          ? 'border-blue-500 bg-blue-600/15 text-blue-700 dark:text-blue-300 font-semibold'
                          : 'border-[var(--pt-border)] bg-[var(--pt-surface)] text-[var(--pt-text-secondary)] hover:border-blue-500/50'
                      }`}
                    >
                      <span>{fc.key}</span>
                      <span className="text-[var(--pt-text-muted)]">{fc.count}</span>
                    </button>
                  );
                })}
                {topBlockFacets.slice(0, 3).map((fc) => {
                  const active = blockType === fc.key;
                  return (
                    <button
                      key={`bt-${fc.key}`}
                      type="button"
                      onClick={() => setBlockType(active ? '' : fc.key)}
                      className={`inline-flex items-center gap-1 px-1.5 py-0 rounded border text-[10.5px] tabular-nums transition cursor-pointer ${
                        active
                          ? 'border-blue-500 bg-blue-600/15 text-blue-700 dark:text-blue-300 font-semibold'
                          : 'border-[var(--pt-border)] bg-[var(--pt-surface)] text-[var(--pt-text-muted)] hover:border-blue-500/50 hover:text-[var(--pt-text)]'
                      }`}
                    >
                      <span>{renderBlockTypeLabel(fc.key)}</span>
                      <span className="font-mono">{fc.count}</span>
                    </button>
                  );
                })}
              </div>
            )}
          </div>

          {/* Grouping Toggle: 按轨迹分组 | 按命中平铺 */}
          <div className="inline-flex items-center rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface)] p-0.5 text-[11.5px] shrink-0">
            <button
              type="button"
              onClick={() => setGroupMode('trial')}
              className={`inline-flex items-center gap-1 px-2 py-0.5 rounded font-medium transition cursor-pointer ${
                groupMode === 'trial'
                  ? 'bg-blue-600 text-white'
                  : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
              }`}
            >
              <Layers className="w-3 h-3" />
              <span>{t('searchGroupByTrial')}</span>
            </button>
            <button
              type="button"
              onClick={() => setGroupMode('flat')}
              className={`inline-flex items-center gap-1 px-2 py-0.5 rounded font-medium transition cursor-pointer ${
                groupMode === 'flat'
                  ? 'bg-blue-600 text-white'
                  : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
              }`}
            >
              <List className="w-3 h-3" />
              <span>{t('searchFlatList')}</span>
            </button>
          </div>
        </div>
      </div>

      {/* Main Scrollable Results Viewport */}
      <div className="flex-1 overflow-y-auto p-4">
        <div className="max-w-[1440px] mx-auto space-y-3">
          {error ? (
            <div className="surface-card p-6 text-center space-y-1.5 border-rose-500/40">
              <div className="inline-flex items-center gap-1.5 text-rose-600 dark:text-rose-400 font-semibold text-[13px]">
                <AlertTriangle className="w-4 h-4" />
                <span>{error}</span>
              </div>
            </div>
          ) : loading && !data ? (
            <div className="surface-card p-10 flex items-center justify-center gap-2 text-[var(--pt-text-muted)]">
              <Loader2 className="w-4 h-4 animate-spin text-blue-600" />
              <span>{t('loading')}</span>
            </div>
          ) : !data || data.hits.length === 0 ? (
            <div className="surface-card p-10 text-center space-y-2">
              <Search className="w-6 h-6 text-[var(--pt-text-muted)] mx-auto opacity-60" />
              <div className="text-[13.5px] font-semibold text-[var(--pt-text)]">
                {t('searchNoHits')}
              </div>
              <div className="text-[12px] text-[var(--pt-text-muted)]">
                {t('searchNoHitsHint')}
              </div>
            </div>
          ) : groupMode === 'trial' ? (
            /* Grouped by Trial View */
            <div className="space-y-3">
              {groupedByTrial.map((grp) => {
                const st = getStatusClasses(grp.display_status);
                const axisEntries = Object.entries(grp.axes).filter(([, v]) => Boolean(v));
                return (
                  <div key={grp.trial_id} className="surface-card overflow-hidden">
                    {/* Trial Card Header */}
                    <div className="px-3.5 py-2 bg-[var(--pt-surface-2)] border-b border-[var(--pt-border)] flex flex-wrap items-center justify-between gap-2">
                      <div className="flex flex-wrap items-center gap-2 min-w-0">
                        <span
                          className={`inline-flex items-center gap-1 px-1.5 py-0 rounded-full border text-[10px] font-bold uppercase shrink-0 ${st.bg} ${st.text} ${st.border}`}
                        >
                          <span className={`w-1.5 h-1.5 rounded-full ${st.dot}`} />
                          {grp.display_status}
                        </span>
                        <button
                          type="button"
                          onClick={() => onOpenTrial(grp.trial_id, grp.dataset_id)}
                          className="font-mono text-[12.5px] font-bold text-[var(--pt-text)] hover:text-blue-600 dark:hover:text-blue-400 truncate cursor-pointer"
                        >
                          {grp.trial_name}
                        </button>
                        {axisEntries.slice(0, 4).map(([k, v]) => (
                          <span
                            key={k}
                            className="hidden md:inline-flex items-center gap-0.5 px-1.5 py-0 rounded bg-[var(--pt-surface)] border border-[var(--pt-border)] font-mono text-[10px] text-[var(--pt-text-secondary)]"
                          >
                            <span className="text-[var(--pt-text-muted)]">{k}:</span>
                            <span>{v}</span>
                          </span>
                        ))}
                      </div>

                      <div className="flex items-center gap-2 shrink-0">
                        <span className="px-2 py-0.5 rounded-full bg-blue-600/10 text-blue-700 dark:text-blue-300 font-mono text-[10.5px] font-semibold tabular-nums">
                          {grp.hits.length} {t('searchHitsUnit')}
                        </span>
                        <button
                          type="button"
                          onClick={() => onOpenTrial(grp.trial_id, grp.dataset_id)}
                          className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface)] hover:border-blue-500/50 hover:text-blue-600 dark:hover:text-blue-400 text-[11px] font-medium text-[var(--pt-text-secondary)] transition cursor-pointer"
                        >
                          <span>{t('searchOpenTrial')}</span>
                          <ExternalLink className="w-3 h-3" />
                        </button>
                      </div>
                    </div>

                    {/* Hit Rows under this Trial */}
                    <div className="divide-y divide-[var(--pt-border)]/70">
                      {grp.hits.map((hit, idx) => (
                        <SearchHitRow
                          key={`${hit.trial_id}-${hit.conv_id}-${hit.msg_ref}-${hit.block_type}-${idx}`}
                          hit={hit}
                          showTrialInfo={false}
                          renderBlockTypeLabel={renderBlockTypeLabel}
                          onClick={() => onOpenHit(hit, debouncedQuery)}
                        />
                      ))}
                    </div>
                  </div>
                );
              })}
            </div>
          ) : (
            /* Flat List View */
            <div className="surface-card overflow-hidden divide-y divide-[var(--pt-border)]/70">
              {data.hits.map((hit, idx) => (
                <SearchHitRow
                  key={`${hit.trial_id}-${hit.conv_id}-${hit.msg_ref}-${hit.block_type}-${idx}`}
                  hit={hit}
                  showTrialInfo={true}
                  renderBlockTypeLabel={renderBlockTypeLabel}
                  onClick={() => onOpenHit(hit, debouncedQuery)}
                />
              ))}
            </div>
          )}

          {/* Pagination Bar */}
          {totalHits > PAGE_LIMIT && (
            <div className="surface-card px-3.5 py-2 flex items-center justify-between gap-2 text-[12px]">
              <span className="font-mono text-[11.5px] text-[var(--pt-text-muted)] tabular-nums">
                {offset + 1}–{Math.min(offset + PAGE_LIMIT, totalHits)} / {totalHits}
              </span>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  disabled={offset <= 0}
                  onClick={() => setOffset((o) => Math.max(0, o - PAGE_LIMIT))}
                  className="inline-flex items-center gap-1 px-2.5 py-1 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text)] disabled:opacity-40 disabled:cursor-not-allowed hover:border-blue-500/50 transition cursor-pointer"
                >
                  <ChevronLeft className="w-3.5 h-3.5" />
                  <span>{t('searchPrevPage')}</span>
                </button>
                <span className="font-mono text-[11.5px] tabular-nums text-[var(--pt-text-secondary)]">
                  {currentPage} {t('searchPageOf')} {totalPages}
                </span>
                <button
                  type="button"
                  disabled={offset + PAGE_LIMIT >= totalHits}
                  onClick={() => setOffset((o) => o + PAGE_LIMIT)}
                  className="inline-flex items-center gap-1 px-2.5 py-1 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text)] disabled:opacity-40 disabled:cursor-not-allowed hover:border-blue-500/50 transition cursor-pointer"
                >
                  <span>{t('searchNextPage')}</span>
                  <ChevronRight className="w-3.5 h-3.5" />
                </button>
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

function SearchHitRow({
  hit,
  showTrialInfo,
  renderBlockTypeLabel,
  onClick,
}: {
  hit: SearchHit;
  showTrialInfo: boolean;
  renderBlockTypeLabel: (bt: string) => string;
  onClick: () => void;
}) {
  const { t } = useI18n();
  const st = getStatusClasses(hit.display_status);

  return (
    <button
      type="button"
      onClick={onClick}
      className="w-full text-left px-3.5 py-2.5 hover:bg-blue-500/5 transition flex flex-col gap-1.5 cursor-pointer group"
    >
      {/* Metadata row */}
      <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
        {showTrialInfo && (
          <>
            <span
              className={`inline-flex items-center gap-1 px-1.5 py-0 rounded-full border text-[9.5px] font-bold uppercase ${st.bg} ${st.text} ${st.border}`}
            >
              <span className={`w-1.5 h-1.5 rounded-full ${st.dot}`} />
              {hit.display_status}
            </span>
            <span className="font-mono font-semibold text-[var(--pt-text)] max-w-[240px] truncate">
              {hit.trial_name}
            </span>
          </>
        )}

        {/* Turn + msg_ref */}
        {(hit.turn || hit.msg_ref) && (
          <span className="inline-flex items-center gap-1 px-1.5 py-0 rounded bg-[var(--pt-surface-2)] border border-[var(--pt-border)] font-mono text-[10.5px] text-[var(--pt-text-secondary)] tabular-nums">
            {hit.turn ? <span>T{hit.turn}</span> : null}
            {hit.turn && hit.msg_ref ? <span className="opacity-40">·</span> : null}
            {hit.msg_ref ? <span>{hit.msg_ref}</span> : null}
          </span>
        )}

        {/* Subagent badge */}
        {hit.is_subagent && (
          <span className="inline-flex items-center gap-0.5 px-1.5 py-0 rounded border border-violet-500/35 bg-violet-500/10 text-violet-700 dark:text-violet-300 text-[10px] font-medium">
            <GitBranch className="w-2.5 h-2.5" />
            <span>{hit.conv_title || t('searchSubagentBadge')}</span>
          </span>
        )}

        {/* Block type + Tool / Domain badge */}
        <span
          className={`inline-flex items-center gap-1 px-1.5 py-0 rounded border font-mono text-[10.5px] font-medium ${blockTypeBadgeStyle(
            hit.block_type,
            hit.is_error
          )}`}
        >
          <span>{renderBlockTypeLabel(hit.block_type)}</span>
          {hit.tool_name && (
            <>
              <span className="opacity-50">·</span>
              <span className="font-semibold">{hit.tool_name}</span>
            </>
          )}
          {hit.domain && (
            <>
              <span className="opacity-50">·</span>
              <span className="font-semibold">{hit.domain}</span>
            </>
          )}
        </span>

        {hit.is_error && (
          <span className="px-1.5 py-0 rounded bg-rose-500/15 text-rose-700 dark:text-rose-300 text-[10px] font-semibold">
            {t('searchErrorBadge')}
          </span>
        )}

        {hit.match_count > 1 && (
          <span className="ml-auto font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums">
            {hit.match_count} {t('searchMatchesSuffix')}
          </span>
        )}
      </div>

      {/* Highlighted Snippet */}
      <div className="font-mono text-[12px] leading-relaxed text-[var(--pt-text-secondary)] group-hover:text-[var(--pt-text)] break-all line-clamp-2">
        <HighlightedSnippet segments={hit.segments} />
      </div>
    </button>
  );
}

function HighlightedSnippet({ segments }: { segments: SnippetSegment[] }) {
  if (!segments || segments.length === 0) return null;
  return (
    <>
      {segments.map((seg, i) =>
        seg.highlight ? (
          <mark
            key={i}
            className="bg-amber-300/65 dark:bg-amber-500/40 text-slate-950 dark:text-amber-100 rounded-[2px] px-0.5 font-semibold"
          >
            {seg.text}
          </mark>
        ) : (
          <span key={i}>{seg.text}</span>
        )
      )}
    </>
  );
}

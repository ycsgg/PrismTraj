import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  ScatterChart,
  Scatter,
  XAxis,
  YAxis,
  ZAxis,
  CartesianGrid,
  Tooltip,
  ResponsiveContainer,
} from 'recharts';
import {
  ScatterChart as ScatterIcon,
  GitCompareArrows,
  ArrowLeftRight,
  ArrowUpDown,
  ArrowRight,
  ChevronDown,
  ChevronRight,
  ExternalLink,
  GitFork,
  Loader2,
  Sparkles,
  Filter,
  CheckCircle2,
  XCircle,
  AlertCircle,
  Layers,
  Wrench,
} from 'lucide-react';
import { analyticsClient } from '../api/analyticsClient';
import { FunnelView } from './FunnelView';
import { useI18n, type I18nKey } from '../i18n';
import type {
  ABCompareResponse,
  ABMetricRow,
  ABTaskPair,
  AnalyticsSubTab,
  FlipQuadrant,
  GroupFilter,
  ParetoPoint,
  ParetoResponse,
  ParetoXMetric,
  ParetoYMetric,
  SearchPreset,
} from '../types/analytics';
import type { DatasetSummary } from '../types/traj';
import {
  formatCost,
  formatDuration,
  formatTokens,
  getStatusClasses,
} from '../utils/format';

interface AnalyticsViewProps {
  datasets: DatasetSummary[];
  activeDatasetId: string | null;
  reloadToken?: number;
  subTab: AnalyticsSubTab;
  onSubTabChange: (tab: AnalyticsSubTab) => void;
  groupA: GroupFilter;
  groupB: GroupFilter;
  onGroupAChange: (g: GroupFilter) => void;
  onGroupBChange: (g: GroupFilter) => void;
  onOpenTrial: (trialId: string) => void;
  onOpenCompare: (pair: ABTaskPair, labelA: string, labelB: string) => void;
  onOpenSearchPreset: (preset: SearchPreset) => void;
}

const X_METRIC_OPTIONS: Array<{ value: ParetoXMetric; i18nKey: I18nKey }> = [
  { value: 'cost', i18nKey: 'metricCost' },
  { value: 'duration', i18nKey: 'metricDuration' },
  { value: 'turns', i18nKey: 'metricTurns' },
  { value: 'tokens', i18nKey: 'metricTokens' },
  { value: 'ttft', i18nKey: 'metricTtft' },
];

const Y_METRIC_OPTIONS: Array<{ value: ParetoYMetric; i18nKey: I18nKey }> = [
  { value: 'pass_rate', i18nKey: 'metricPassRate' },
  { value: 'avg_score', i18nKey: 'metricAvgScore' },
  { value: 'cache_hit', i18nKey: 'metricCacheHit' },
  { value: 'tps', i18nKey: 'metricTps' },
];

function formatParetoMetric(metric: string, val: number, currency?: string): string {
  if (val == null || Number.isNaN(val)) return '—';
  switch (metric) {
    case 'cost':
      return formatCost(val, currency);
    case 'duration':
    case 'ttft':
      return formatDuration(val);
    case 'turns':
      return val.toFixed(1);
    case 'tokens':
      return formatTokens(val);
    case 'pass_rate':
    case 'cache_hit':
      return `${val.toFixed(1)}%`;
    case 'avg_score':
      return val.toFixed(2);
    case 'tps':
      return `${val.toFixed(1)}`;
    default:
      return String(val);
  }
}

function formatABMetricValue(row: ABMetricRow, val: number, currency?: string): string {
  if (val == null || Number.isNaN(val)) return '—';
  switch (row.key) {
    case 'pass_rate':
    case 'cache_hit':
      return `${val.toFixed(1)}%`;
    case 'score':
      return val.toFixed(3);
    case 'cost':
      return formatCost(val, currency);
    case 'duration':
      return formatDuration(val);
    case 'turns':
      return val.toFixed(1);
    case 'tokens':
      return formatTokens(val);
    case 'tps':
      return `${val.toFixed(1)} tok/s`;
    default:
      return row.unit ? `${val.toFixed(2)} ${row.unit}` : val.toFixed(2);
  }
}

function formatABDelta(row: ABMetricRow, currency?: string): string {
  const d = row.delta;
  if (Math.abs(d) < 1e-9) return '0';
  const sign = d > 0 ? '+' : '-';
  const abs = Math.abs(d);
  switch (row.key) {
    case 'pass_rate':
    case 'cache_hit':
      return `${sign}${abs.toFixed(1)}pp`;
    case 'score':
      return `${sign}${abs.toFixed(3)}`;
    case 'cost':
      return `${sign}${formatCost(abs, currency)}`;
    case 'duration':
      return `${sign}${formatDuration(abs)}`;
    case 'turns':
      return `${sign}${abs.toFixed(1)}`;
    case 'tokens':
      return `${sign}${formatTokens(abs)}`;
    case 'tps':
      return `${sign}${abs.toFixed(1)}`;
    default:
      return `${sign}${abs.toFixed(2)}`;
  }
}

function formatPValue(p: number): string {
  if (p < 0.001) return '< 0.001';
  if (p < 0.01) return p.toFixed(3);
  return p.toFixed(3);
}

function hasAnyGroupCriteria(g: GroupFilter): boolean {
  if (g.dataset_id || g.job_id || g.group_key) return true;
  if (g.axes && Object.values(g.axes).some(Boolean)) return true;
  return false;
}

function summarizeGroupFilter(g: GroupFilter, fallback: string): string {
  if (g.label?.trim()) return g.label.trim();
  const vals = Object.entries(g.axes ?? {})
    .filter(([, v]) => Boolean(v))
    .map(([, v]) => v);
  if (vals.length > 0) return vals.join(' × ');
  if (g.group_key) return g.group_key;
  if (g.dataset_id) return g.dataset_id;
  return fallback;
}

function metricLabelKey(key: string): I18nKey | null {
  switch (key) {
    case 'pass_rate':
      return 'metricPassRate';
    case 'score':
    case 'avg_score':
      return 'metricAvgScore';
    case 'cost':
      return 'metricCost';
    case 'duration':
      return 'metricDuration';
    case 'turns':
      return 'metricTurns';
    case 'tokens':
      return 'metricTokens';
    case 'ttft':
      return 'metricTtft';
    case 'cache_hit':
      return 'metricCacheHit';
    case 'tps':
      return 'metricTps';
    default:
      return null;
  }
}

// Custom SVG Scatter Node for crisp Frontier Ring + Hover/Selection
interface ScatterNodeProps {
  cx?: number;
  cy?: number;
  payload?: ParetoPoint;
  selectedId: string | null;
  isFrontierSeries: boolean;
  onSelectPoint: (id: string) => void;
}

function ParetoDotShape({
  cx,
  cy,
  payload,
  selectedId,
  isFrontierSeries,
  onSelectPoint,
}: ScatterNodeProps) {
  if (cx == null || cy == null || !payload) return null;
  const isSelected = payload.id === selectedId;
  const baseRadius = isFrontierSeries ? 7 : 5.5;
  const r = Math.min(13, Math.max(baseRadius, baseRadius + Math.sqrt(payload.count || 1) * 0.9));
  const shortLabel = payload.label.length > 26 ? `${payload.label.slice(0, 24)}…` : payload.label;

  return (
    <g
      style={{ cursor: 'pointer' }}
      onClick={(e) => {
        e.stopPropagation();
        onSelectPoint(payload.id);
      }}
    >
      {isSelected && (
        <circle
          cx={cx}
          cy={cy}
          r={r + 6}
          fill="none"
          stroke="#f59e0b"
          strokeWidth={2.5}
          strokeDasharray="3 2"
        />
      )}
      {isFrontierSeries ? (
        <>
          <circle
            cx={cx}
            cy={cy}
            r={r + 3.5}
            fill="rgba(37, 99, 235, 0.16)"
            stroke="#2563eb"
            strokeWidth={2}
          />
          <circle cx={cx} cy={cy} r={r * 0.68} fill="#2563eb" />
          <text
            x={cx + r + 7}
            y={cy + 4}
            fill="var(--pt-text)"
            fontSize={10.5}
            fontWeight={600}
            style={{ pointerEvents: 'none', userSelect: 'none' }}
          >
            {shortLabel}
          </text>
        </>
      ) : (
        <circle
          cx={cx}
          cy={cy}
          r={r}
          fill="rgba(100, 116, 139, 0.45)"
          stroke="#64748b"
          strokeWidth={1.5}
        />
      )}
    </g>
  );
}

type ParetoSortCol =
  | 'label'
  | 'count'
  | 'pass_rate'
  | 'avg_score'
  | 'avg_cost'
  | 'avg_wall_ms'
  | 'avg_turns'
  | 'cache_hit_pct'
  | 'avg_tps';

type ABSortCol = 'wall' | 'cost' | 'turns' | 'score' | 'task';

export function AnalyticsView({
  datasets,
  activeDatasetId,
  reloadToken = 0,
  subTab,
  onSubTabChange,
  groupA,
  groupB,
  onGroupAChange,
  onGroupBChange,
  onOpenTrial,
  onOpenCompare,
  onOpenSearchPreset,
}: AnalyticsViewProps) {
  const { t } = useI18n();

  // Dataset scope
  const [scopeAllDatasets, setScopeAllDatasets] = useState(false);
  const scopedDatasetIds = useMemo(() => {
    if (scopeAllDatasets || !activeDatasetId) return undefined;
    return [activeDatasetId];
  }, [scopeAllDatasets, activeDatasetId]);

  // Pareto state
  const [groupBy, setGroupBy] = useState<string[]>([]);
  const [groupByInitialized, setGroupByInitialized] = useState(false);
  const [paretoMode, setParetoMode] = useState<'group' | 'trial'>('group');
  const [xMetric, setXMetric] = useState<ParetoXMetric>('cost');
  const [yMetric, setYMetric] = useState<ParetoYMetric>('pass_rate');
  const [axisFilters, setAxisFilters] = useState<Record<string, string>>({});
  const [paretoData, setParetoData] = useState<ParetoResponse | null>(null);
  const [paretoLoading, setParetoLoading] = useState(false);
  const [paretoError, setParetoError] = useState<string | null>(null);
  const [selectedPointId, setSelectedPointId] = useState<string | null>(null);
  const [expandedRowId, setExpandedRowId] = useState<string | null>(null);
  const [paretoSort, setParetoSort] = useState<{ col: ParetoSortCol; desc: boolean }>({
    col: 'pass_rate',
    desc: true,
  });

  // A/B Compare state
  const [abData, setAbData] = useState<ABCompareResponse | null>(null);
  const [abLoading, setAbLoading] = useState(false);
  const [abError, setAbError] = useState<string | null>(null);
  const [quadrantFilter, setQuadrantFilter] = useState<'all' | FlipQuadrant>('all');
  const [abSort, setAbSort] = useState<{ col: ABSortCol; desc: boolean }>({
    col: 'wall',
    desc: true,
  });

  // Reset axis initialization when dataset changes
  useEffect(() => {
    setGroupByInitialized(false);
    setAxisFilters({});
    setSelectedPointId(null);
  }, [activeDatasetId, scopeAllDatasets]);

  // Fetch Pareto (also provides available_axes & axis_values for A/B Compare)
  useEffect(() => {
    let cancelled = false;
    setParetoLoading(true);
    setParetoError(null);
    const activeFilters: Record<string, string> = {};
    for (const [k, v] of Object.entries(axisFilters)) {
      if (v) activeFilters[k] = v;
    }
    (async () => {
      try {
        const res = await analyticsClient.fetchPareto({
          dataset_ids: scopedDatasetIds,
          group_by: groupByInitialized ? groupBy : ['model', 'harness'],
          x_metric: xMetric,
          y_metric: yMetric,
          filters: Object.keys(activeFilters).length > 0 ? activeFilters : undefined,
          mode: paretoMode,
        });
        if (cancelled) return;
        setParetoData(res);

        // Initialize groupBy cleanly from available_axes on first load
        if (!groupByInitialized && res.available_axes.length > 0) {
          const defaultAxes: string[] = [];
          if (res.available_axes.includes('model')) defaultAxes.push('model');
          if (res.available_axes.includes('harness')) defaultAxes.push('harness');
          const picked =
            defaultAxes.length > 0 ? defaultAxes : res.available_axes.slice(0, Math.min(2, res.available_axes.length));
          setGroupBy(picked);
          setGroupByInitialized(true);
        }
      } catch (err) {
        if (!cancelled) {
          setParetoError(err instanceof Error ? err.message : String(err));
        }
      } finally {
        if (!cancelled) setParetoLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [scopedDatasetIds, groupBy, groupByInitialized, xMetric, yMetric, axisFilters, paretoMode, reloadToken]);

  const availableAxes = paretoData?.available_axes ?? [];
  const axisValues = paretoData?.axis_values ?? {};

  // Build quick A/B presets from any axis that has >= 2 distinct values
  const quickPresets = useMemo(() => {
    const presets: Array<{ id: string; axis: string; valA: string; valB: string }> = [];
    for (const ax of availableAxes) {
      const vals = axisValues[ax] ?? [];
      if (vals.length >= 2) {
        presets.push({
          id: `${ax}:${vals[0]}:${vals[1]}`,
          axis: ax,
          valA: vals[0],
          valB: vals[1],
        });
      }
    }
    return presets;
  }, [availableAxes, axisValues]);

  // Auto-seed Group A & Group B on first open of A/B tab if empty
  useEffect(() => {
    if (subTab !== 'ab') return;
    if (hasAnyGroupCriteria(groupA) || hasAnyGroupCriteria(groupB)) return;
    if (quickPresets.length > 0) {
      const first = quickPresets[0];
      onGroupAChange({ label: first.valA, axes: { [first.axis]: first.valA } });
      onGroupBChange({ label: first.valB, axes: { [first.axis]: first.valB } });
    }
  }, [subTab, groupA, groupB, quickPresets, onGroupAChange, onGroupBChange]);

  // Fetch A/B Compare whenever Group A / Group B / scope changes and we are on A/B tab
  useEffect(() => {
    if (subTab !== 'ab') return;
    if (!hasAnyGroupCriteria(groupA) && !hasAnyGroupCriteria(groupB)) {
      setAbData(null);
      return;
    }
    let cancelled = false;
    setAbLoading(true);
    setAbError(null);
    (async () => {
      try {
        const res = await analyticsClient.fetchABCompare({
          dataset_ids: scopedDatasetIds,
          group_a: groupA,
          group_b: groupB,
        });
        if (cancelled) return;
        setAbData(res);
      } catch (err) {
        if (!cancelled) {
          setAbError(err instanceof Error ? err.message : String(err));
        }
      } finally {
        if (!cancelled) setAbLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [subTab, scopedDatasetIds, groupA, groupB, reloadToken]);

  // Pareto derived series (frontier sorted by X for crisp dashed polyline)
  const { frontierPoints, otherPoints } = useMemo(() => {
    const pts = paretoData?.points ?? [];
    const frontier = pts.filter((p) => p.is_frontier).sort((a, b) => a.x - b.x);
    const other = pts.filter((p) => !p.is_frontier);
    return { frontierPoints: frontier, otherPoints: other };
  }, [paretoData]);

  const selectedPoint = useMemo(() => {
    if (!selectedPointId || !paretoData) return null;
    return paretoData.points.find((p) => p.id === selectedPointId) ?? null;
  }, [selectedPointId, paretoData]);

  const sortedParetoPoints = useMemo(() => {
    const pts = [...(paretoData?.points ?? [])];
    const dir = paretoSort.desc ? -1 : 1;
    pts.sort((a, b) => {
      switch (paretoSort.col) {
        case 'label':
          return a.label.localeCompare(b.label) * dir;
        case 'count':
          return (a.count - b.count) * dir;
        case 'pass_rate':
          return (a.pass_rate.mean - b.pass_rate.mean) * dir;
        case 'avg_score':
          return (a.avg_score.mean - b.avg_score.mean) * dir;
        case 'avg_cost':
          return (a.avg_cost - b.avg_cost) * dir;
        case 'avg_wall_ms':
          return (a.avg_wall_ms - b.avg_wall_ms) * dir;
        case 'avg_turns':
          return (a.avg_turns - b.avg_turns) * dir;
        case 'cache_hit_pct':
          return (a.cache_hit_pct - b.cache_hit_pct) * dir;
        case 'avg_tps':
          return (a.avg_tps - b.avg_tps) * dir;
        default:
          return 0;
      }
    });
    return pts;
  }, [paretoData, paretoSort]);

  const toggleParetoSort = (col: ParetoSortCol) => {
    setParetoSort((cur) => (cur.col === col ? { col, desc: !cur.desc } : { col, desc: true }));
  };

  const toggleGroupAxis = (ax: string) => {
    setGroupByInitialized(true);
    setGroupBy((prev) => {
      if (prev.includes(ax)) {
        if (prev.length === 1) return prev; // Keep at least 1 axis selected
        return prev.filter((k) => k !== ax);
      }
      return [...prev, ax];
    });
  };

  const assignPointAsGroup = useCallback(
    (pt: ParetoPoint, target: 'A' | 'B') => {
      const cleanAxes: Record<string, string> = {};
      for (const [k, v] of Object.entries(pt.axes ?? {})) {
        if (v && v !== '—') cleanAxes[k] = v;
      }
      const nextFilter: GroupFilter = {
        label: pt.label,
        axes: Object.keys(cleanAxes).length > 0 ? cleanAxes : undefined,
      };
      if (target === 'A') onGroupAChange(nextFilter);
      else onGroupBChange(nextFilter);
    },
    [onGroupAChange, onGroupBChange]
  );

  // A/B filtered & sorted pairs
  const visiblePairs = useMemo(() => {
    const all = abData?.pairs ?? [];
    const filtered =
      quadrantFilter === 'all' ? all : all.filter((p) => p.quadrant === quadrantFilter);
    const dir = abSort.desc ? -1 : 1;
    return [...filtered].sort((a, b) => {
      switch (abSort.col) {
        case 'wall':
          return (Math.abs(a.delta_wall_ms) - Math.abs(b.delta_wall_ms)) * dir;
        case 'cost':
          return (Math.abs(a.delta_cost) - Math.abs(b.delta_cost)) * dir;
        case 'turns':
          return (Math.abs(a.delta_turns) - Math.abs(b.delta_turns)) * dir;
        case 'score':
          return (Math.abs(a.delta_score) - Math.abs(b.delta_score)) * dir;
        case 'task':
          return a.task_id.localeCompare(b.task_id) * dir;
        default:
          return 0;
      }
    });
  }, [abData, quadrantFilter, abSort]);

  const betterCornerLabel = useMemo(() => {
    const xH = paretoData?.x_higher_better ?? false;
    const yH = paretoData?.y_higher_better ?? true;
    if (!xH && yH) return t('paretoBetterTopLeft');
    if (xH && yH) return t('paretoBetterTopRight');
    if (!xH && !yH) return t('paretoBetterBottomLeft');
    return t('paretoBetterBottomRight');
  }, [paretoData, t]);

  const currency = paretoData?.points[0]?.currency || abData?.currency || 'USD';

  const handleSwapAB = () => {
    const prevA = groupA;
    const prevB = groupB;
    onGroupAChange(prevB);
    onGroupBChange(prevA);
  };

  return (
    <div className="flex-1 flex flex-col min-h-0 overflow-hidden blueprint-grid">
      {/* Sub-tab Header Bar */}
      <div className="shrink-0 bg-[var(--pt-surface)] border-b border-[var(--pt-border)] px-4 py-2 flex flex-wrap items-center justify-between gap-2">
        <div className="inline-flex items-center rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)] p-0.5">
          <button
            type="button"
            onClick={() => onSubTabChange('pareto')}
            className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md text-[12.5px] font-semibold transition cursor-pointer ${
              subTab === 'pareto'
                ? 'bg-blue-600 text-white shadow-xs'
                : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
            }`}
          >
            <ScatterIcon className="w-3.5 h-3.5" />
            <span>{t('subTabPareto')}</span>
          </button>
          <button
            type="button"
            onClick={() => onSubTabChange('ab')}
            className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md text-[12.5px] font-semibold transition cursor-pointer ${
              subTab === 'ab'
                ? 'bg-blue-600 text-white shadow-xs'
                : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
            }`}
          >
            <GitCompareArrows className="w-3.5 h-3.5" />
            <span>{t('subTabAB')}</span>
          </button>
          <button
            type="button"
            onClick={() => onSubTabChange('funnel')}
            className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md text-[12.5px] font-semibold transition cursor-pointer ${
              subTab === 'funnel'
                ? 'bg-blue-600 text-white shadow-xs'
                : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
            }`}
          >
            <Wrench className="w-3.5 h-3.5" />
            <span>{t('subTabFunnel')}</span>
          </button>
        </div>

        {/* Right: Quick A/B Selection Pill + Dataset Scope */}
        <div className="flex flex-wrap items-center gap-2">
          {subTab === 'pareto' && (hasAnyGroupCriteria(groupA) || hasAnyGroupCriteria(groupB)) && (
            <div className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg border border-blue-500/35 bg-blue-500/8 text-[11.5px]">
              <span className="font-semibold text-blue-700 dark:text-blue-300">
                A: {summarizeGroupFilter(groupA, '—')}
              </span>
              <span className="text-[var(--pt-text-muted)]">vs</span>
              <span className="font-semibold text-violet-700 dark:text-violet-300">
                B: {summarizeGroupFilter(groupB, '—')}
              </span>
              <button
                type="button"
                onClick={() => onSubTabChange('ab')}
                className="ml-1 inline-flex items-center gap-1 px-2 py-0.5 rounded bg-blue-600 hover:bg-blue-700 text-white text-[11px] font-semibold transition cursor-pointer"
              >
                <span>{t('goToABCompare')}</span>
                <ArrowRight className="w-3 h-3" />
              </button>
            </div>
          )}

          {datasets.length > 1 && (
            <div className="inline-flex items-center rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)] p-0.5 text-[11.5px]">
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
      </div>

      {/* Main Scrollable Analytics Body */}
      <div className="flex-1 overflow-y-auto p-4">
        <div className="max-w-[1440px] mx-auto space-y-4">
          {subTab === 'pareto' ? (
            <>
              {/* 1. Filter / Config Bar */}
              <div className="surface-card p-3.5 space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  {/* Group By Axes + Group/Trial Mode */}
                  <div className="flex flex-wrap items-center gap-2">
                    <div className="inline-flex items-center rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)] p-0.5 text-[11.5px]">
                      <button
                        type="button"
                        onClick={() => setParetoMode('group')}
                        className={`px-2.5 py-1 rounded-md font-semibold transition cursor-pointer ${
                          paretoMode === 'group'
                            ? 'bg-blue-600 text-white'
                            : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
                        }`}
                      >
                        {t('modeByGroup')}
                      </button>
                      <button
                        type="button"
                        onClick={() => setParetoMode('trial')}
                        className={`px-2.5 py-1 rounded-md font-semibold transition cursor-pointer ${
                          paretoMode === 'trial'
                            ? 'bg-blue-600 text-white'
                            : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
                        }`}
                      >
                        {t('modeByTrial')}
                      </button>
                    </div>

                    {paretoMode === 'group' && availableAxes.length > 0 && (
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="text-[11.5px] font-semibold text-[var(--pt-text-muted)] mr-0.5">
                          {t('groupByAxes')}:
                        </span>
                        {availableAxes.map((ax) => {
                          const active = groupBy.includes(ax);
                          return (
                            <button
                              key={ax}
                              type="button"
                              onClick={() => toggleGroupAxis(ax)}
                              className={`px-2 py-0.5 rounded-md border font-mono text-[11.5px] transition cursor-pointer ${
                                active
                                  ? 'border-blue-500/60 bg-blue-600/12 text-blue-700 dark:text-blue-300 font-semibold'
                                  : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
                              }`}
                            >
                              {ax}
                            </button>
                          );
                        })}
                      </div>
                    )}
                  </div>

                  {/* X / Y Axis Selectors */}
                  <div className="flex flex-wrap items-center gap-2.5">
                    <label className="inline-flex items-center gap-1.5 text-[12px]">
                      <span className="font-semibold text-[var(--pt-text-muted)]">{t('xAxisLabel')}</span>
                      <select
                        value={xMetric}
                        onChange={(e) => setXMetric(e.target.value as ParetoXMetric)}
                        className="px-2.5 py-1 rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text)] text-[12px] font-medium focus:outline-none focus:border-blue-500 cursor-pointer"
                      >
                        {X_METRIC_OPTIONS.map((opt) => (
                          <option key={opt.value} value={opt.value}>
                            {t(opt.i18nKey)}
                          </option>
                        ))}
                      </select>
                    </label>

                    <label className="inline-flex items-center gap-1.5 text-[12px]">
                      <span className="font-semibold text-[var(--pt-text-muted)]">{t('yAxisLabel')}</span>
                      <select
                        value={yMetric}
                        onChange={(e) => setYMetric(e.target.value as ParetoYMetric)}
                        className="px-2.5 py-1 rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text)] text-[12px] font-medium focus:outline-none focus:border-blue-500 cursor-pointer"
                      >
                        {Y_METRIC_OPTIONS.map((opt) => (
                          <option key={opt.value} value={opt.value}>
                            {t(opt.i18nKey)}
                          </option>
                        ))}
                      </select>
                    </label>
                  </div>
                </div>

                {/* Optional Axis Filter Dropdowns */}
                {availableAxes.length > 0 && (
                  <div className="flex flex-wrap items-center gap-2 pt-2 border-t border-[var(--pt-border)]/70">
                    <span className="inline-flex items-center gap-1 text-[11px] font-semibold text-[var(--pt-text-muted)]">
                      <Filter className="w-3 h-3" />
                      {t('axisFilters')}:
                    </span>
                    {availableAxes.map((ax) => {
                      const vals = axisValues[ax] ?? [];
                      if (vals.length === 0) return null;
                      return (
                        <label
                          key={ax}
                          className="inline-flex items-center gap-1 text-[11.5px] bg-[var(--pt-surface-2)] border border-[var(--pt-border)] rounded-md px-2 py-0.5"
                        >
                          <span className="font-mono text-[var(--pt-text-muted)]">{ax}=</span>
                          <select
                            value={axisFilters[ax] ?? ''}
                            onChange={(e) =>
                              setAxisFilters((prev) => ({ ...prev, [ax]: e.target.value }))
                            }
                            className="bg-transparent text-[var(--pt-text)] font-mono text-[11.5px] focus:outline-none cursor-pointer"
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
                    {Object.values(axisFilters).some(Boolean) && (
                      <button
                        type="button"
                        onClick={() => setAxisFilters({})}
                        className="text-[11px] text-blue-600 dark:text-blue-400 hover:underline cursor-pointer"
                      >
                        {t('resetFilters')}
                      </button>
                    )}
                    <span className="ml-auto font-mono text-[11px] text-[var(--pt-text-muted)] tabular-nums">
                      n = {paretoData?.total_trials ?? 0} {t('trialsCount')}
                    </span>
                  </div>
                )}
              </div>

              {/* 2. Interactive Scatter Chart Card */}
              <div className="surface-card p-4 space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-3">
                    <h2 className="m-0 text-[14px] font-bold text-[var(--pt-text)]">
                      {t('subTabPareto')}
                    </h2>
                    <span className="inline-flex items-center gap-1.5 text-[11.5px] text-[var(--pt-text-secondary)]">
                      <span className="w-3 h-3 rounded-full border-2 border-blue-600 bg-blue-600/25 inline-block" />
                      <span className="font-semibold text-blue-700 dark:text-blue-300">
                        {t('paretoFrontier')} ({frontierPoints.length})
                      </span>
                    </span>
                    <span className="inline-flex items-center gap-1.5 text-[11.5px] text-[var(--pt-text-muted)]">
                      <span className="w-2.5 h-2.5 rounded-full bg-slate-400/70 border border-slate-500 inline-block" />
                      <span>
                        {t('paretoOther')} ({otherPoints.length})
                      </span>
                    </span>
                  </div>

                  <div className="flex items-center gap-2">
                    <span className="text-[11px] text-[var(--pt-text-muted)] hidden md:inline">
                      {t('paretoClickHint')}
                    </span>
                    <span className="px-2 py-0.5 rounded-full bg-emerald-500/12 border border-emerald-500/30 text-emerald-700 dark:text-emerald-300 text-[11px] font-semibold">
                      {betterCornerLabel}
                    </span>
                  </div>
                </div>

                {paretoLoading && !paretoData ? (
                  <div className="h-[340px] flex items-center justify-center gap-2 text-[var(--pt-text-muted)]">
                    <Loader2 className="w-4 h-4 animate-spin text-blue-600" />
                    <span>{t('loading')}</span>
                  </div>
                ) : paretoError ? (
                  <div className="h-[240px] flex items-center justify-center text-rose-600 dark:text-rose-400 text-[12.5px]">
                    {paretoError}
                  </div>
                ) : !paretoData || paretoData.points.length === 0 ? (
                  <div className="h-[240px] flex items-center justify-center text-[var(--pt-text-muted)] text-[12.5px]">
                    {t('paretoNoData')}
                  </div>
                ) : (
                  <div className="h-[360px] w-full">
                    <ResponsiveContainer width="100%" height="100%">
                      <ScatterChart margin={{ top: 18, right: 28, bottom: 26, left: 16 }}>
                        <CartesianGrid strokeDasharray="3 3" stroke="var(--pt-border)" />
                        <XAxis
                          type="number"
                          dataKey="x"
                          name={xMetric}
                          tick={{ fill: 'var(--pt-text-muted)', fontSize: 11 }}
                          stroke="var(--pt-border-strong)"
                          tickFormatter={(v) => formatParetoMetric(xMetric, Number(v), currency)}
                          domain={['auto', 'auto']}
                          label={{
                            value: t(
                              X_METRIC_OPTIONS.find((o) => o.value === xMetric)?.i18nKey ?? 'metricCost'
                            ),
                            position: 'insideBottom',
                            offset: -14,
                            fill: 'var(--pt-text-muted)',
                            fontSize: 11.5,
                          }}
                        />
                        <YAxis
                          type="number"
                          dataKey="y"
                          name={yMetric}
                          tick={{ fill: 'var(--pt-text-muted)', fontSize: 11 }}
                          stroke="var(--pt-border-strong)"
                          tickFormatter={(v) => formatParetoMetric(yMetric, Number(v), currency)}
                          domain={yMetric === 'pass_rate' || yMetric === 'cache_hit' ? [0, 100] : ['auto', 'auto']}
                          label={{
                            value: t(
                              Y_METRIC_OPTIONS.find((o) => o.value === yMetric)?.i18nKey ?? 'metricPassRate'
                            ),
                            angle: -90,
                            position: 'insideLeft',
                            offset: -2,
                            fill: 'var(--pt-text-muted)',
                            fontSize: 11.5,
                          }}
                        />
                        <ZAxis type="number" dataKey="count" range={[60, 220]} />
                        <Tooltip
                          cursor={{ strokeDasharray: '4 4', stroke: 'var(--pt-border-strong)' }}
                          content={({ active, payload }) => {
                            if (!active || !payload || payload.length === 0) return null;
                            const pt = payload[0]?.payload as ParetoPoint | undefined;
                            if (!pt) return null;
                            return (
                              <div className="rounded-lg border border-[var(--pt-border-strong)] bg-[var(--pt-surface)] shadow-xl p-3 text-[11.5px] space-y-1.5 min-w-[230px]">
                                <div className="flex items-center justify-between gap-2 border-b border-[var(--pt-border)] pb-1.5">
                                  <span className="font-bold text-[var(--pt-text)]">{pt.label}</span>
                                  {pt.is_frontier && (
                                    <span className="px-1.5 py-0.2 rounded bg-blue-600/15 text-blue-700 dark:text-blue-300 text-[10px] font-bold">
                                      ★ {t('frontierShort')}
                                    </span>
                                  )}
                                </div>
                                <div className="grid grid-cols-2 gap-x-4 gap-y-1 font-mono tabular-nums text-[11px]">
                                  <span className="text-[var(--pt-text-muted)]">{t('colSamples')}:</span>
                                  <span className="text-right text-[var(--pt-text)] font-semibold">
                                    {pt.passed}/{pt.count} (n={pt.count})
                                  </span>
                                  <span className="text-[var(--pt-text-muted)]">{t('metricPassRate')}:</span>
                                  <span className="text-right text-emerald-600 dark:text-emerald-400 font-semibold">
                                    {pt.pass_rate.mean.toFixed(1)}% [{pt.pass_rate.ci_low.toFixed(0)}–{pt.pass_rate.ci_high.toFixed(0)}%]
                                  </span>
                                  <span className="text-[var(--pt-text-muted)]">{t('metricAvgScore')}:</span>
                                  <span className="text-right text-[var(--pt-text)]">
                                    {pt.avg_score.mean.toFixed(2)}
                                  </span>
                                  <span className="text-[var(--pt-text-muted)]">{t('metricCost')}:</span>
                                  <span className="text-right text-[var(--pt-text)]">
                                    {formatCost(pt.avg_cost, pt.currency)}
                                  </span>
                                  <span className="text-[var(--pt-text-muted)]">{t('metricDuration')}:</span>
                                  <span className="text-right text-[var(--pt-text)]">
                                    {formatDuration(pt.avg_wall_ms)}
                                  </span>
                                  <span className="text-[var(--pt-text-muted)]">{t('metricTurns')}:</span>
                                  <span className="text-right text-[var(--pt-text)]">
                                    {pt.avg_turns.toFixed(1)}
                                  </span>
                                  <span className="text-[var(--pt-text-muted)]">{t('metricCacheHit')}:</span>
                                  <span className="text-right text-[var(--pt-text)]">
                                    {pt.cache_hit_pct.toFixed(1)}%
                                  </span>
                                  <span className="text-[var(--pt-text-muted)]">{t('colTps')}:</span>
                                  <span className="text-right text-[var(--pt-text)]">
                                    {pt.avg_tps.toFixed(1)} tok/s
                                  </span>
                                </div>
                              </div>
                            );
                          }}
                        />

                        {/* Non-frontier points */}
                        <Scatter
                          name={t('paretoOther')}
                          data={otherPoints}
                          fill="#64748b"
                          isAnimationActive={false}
                          shape={(props: unknown) => {
                            const p = props as ScatterNodeProps;
                            return (
                              <ParetoDotShape
                                cx={p.cx}
                                cy={p.cy}
                                payload={p.payload}
                                selectedId={selectedPointId}
                                isFrontierSeries={false}
                                onSelectPoint={setSelectedPointId}
                              />
                            );
                          }}
                          onClick={(data) => {
                            const pt = (data as { payload?: ParetoPoint })?.payload ?? (data as ParetoPoint);
                            if (pt?.id) setSelectedPointId(pt.id);
                          }}
                        />

                        {/* Pareto Frontier points connected with crisp blue dashed line */}
                        <Scatter
                          name={t('paretoFrontier')}
                          data={frontierPoints}
                          fill="#2563eb"
                          isAnimationActive={false}
                          line={{ stroke: '#2563eb', strokeWidth: 2, strokeDasharray: '6 4' }}
                          lineType="joint"
                          shape={(props: unknown) => {
                            const p = props as ScatterNodeProps;
                            return (
                              <ParetoDotShape
                                cx={p.cx}
                                cy={p.cy}
                                payload={p.payload}
                                selectedId={selectedPointId}
                                isFrontierSeries={true}
                                onSelectPoint={setSelectedPointId}
                              />
                            );
                          }}
                          onClick={(data) => {
                            const pt = (data as { payload?: ParetoPoint })?.payload ?? (data as ParetoPoint);
                            if (pt?.id) setSelectedPointId(pt.id);
                          }}
                        />
                      </ScatterChart>
                    </ResponsiveContainer>
                  </div>
                )}

                {/* Clicked Point Inline Detail Strip */}
                {selectedPoint && (
                  <div className="surface-panel p-3 flex flex-wrap items-center justify-between gap-3 border-blue-500/40">
                    <div className="space-y-1.5 min-w-0">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-bold text-[13px] text-[var(--pt-text)]">
                          {selectedPoint.label}
                        </span>
                        {selectedPoint.is_frontier && (
                          <span className="px-1.5 py-0.5 rounded bg-blue-600/15 text-blue-700 dark:text-blue-300 text-[10.5px] font-bold">
                            ★ {t('paretoFrontier')}
                          </span>
                        )}
                        <span className="font-mono text-[11px] text-[var(--pt-text-muted)] tabular-nums">
                          {selectedPoint.passed}/{selectedPoint.count} passed ·{' '}
                          {formatCost(selectedPoint.avg_cost, selectedPoint.currency)} ·{' '}
                          {formatDuration(selectedPoint.avg_wall_ms)}
                        </span>
                      </div>

                      {/* Pass@k / Pass^k if available */}
                      {selectedPoint.pass_at_k && Object.keys(selectedPoint.pass_at_k).length > 0 && (
                        <div className="flex flex-wrap items-center gap-1.5 font-mono text-[10.5px]">
                          {Object.entries(selectedPoint.pass_at_k).map(([k, v]) => (
                            <span
                              key={`at-${k}`}
                              className="px-1.5 py-0.5 rounded bg-emerald-500/12 text-emerald-700 dark:text-emerald-300"
                            >
                              Pass@{k}: {(v * 100).toFixed(1)}%
                            </span>
                          ))}
                          {selectedPoint.pass_pow_k &&
                            Object.entries(selectedPoint.pass_pow_k).map(([k, v]) => (
                              <span
                                key={`pow-${k}`}
                                className="px-1.5 py-0.5 rounded bg-indigo-500/12 text-indigo-700 dark:text-indigo-300"
                              >
                                Pass^{k}: {(v * 100).toFixed(1)}%
                              </span>
                            ))}
                        </div>
                      )}

                      {/* Trial links */}
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="text-[11px] text-[var(--pt-text-muted)]">
                          {t('selectedGroupTrials')}:
                        </span>
                        {selectedPoint.trial_ids.slice(0, 8).map((tid) => (
                          <button
                            key={tid}
                            type="button"
                            onClick={() => onOpenTrial(tid)}
                            className="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-[var(--pt-border)] bg-[var(--pt-surface)] hover:border-blue-500/60 hover:text-blue-600 dark:hover:text-blue-400 font-mono text-[11px] text-[var(--pt-text-secondary)] transition cursor-pointer"
                          >
                            <span>{tid}</span>
                            <ExternalLink className="w-2.5 h-2.5" />
                          </button>
                        ))}
                        {selectedPoint.trial_ids.length > 8 && (
                          <span className="text-[11px] font-mono text-[var(--pt-text-muted)]">
                            +{selectedPoint.trial_ids.length - 8}
                          </span>
                        )}
                      </div>
                    </div>

                    <div className="flex items-center gap-1.5 shrink-0">
                      {paretoMode === 'trial' && selectedPoint.trial_ids[0] ? (
                        <button
                          type="button"
                          onClick={() => onOpenTrial(selectedPoint.trial_ids[0])}
                          className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-[12px] font-semibold cursor-pointer"
                        >
                          <span>{t('openSingleTrace')}</span>
                          <ExternalLink className="w-3.5 h-3.5" />
                        </button>
                      ) : (
                        <>
                          <button
                            type="button"
                            onClick={() => assignPointAsGroup(selectedPoint, 'A')}
                            className="px-2.5 py-1 rounded-md border border-blue-500/50 bg-blue-600/12 hover:bg-blue-600/20 text-blue-700 dark:text-blue-300 text-[11.5px] font-semibold transition cursor-pointer"
                          >
                            {t('setAsGroupA')}
                          </button>
                          <button
                            type="button"
                            onClick={() => assignPointAsGroup(selectedPoint, 'B')}
                            className="px-2.5 py-1 rounded-md border border-violet-500/50 bg-violet-600/12 hover:bg-violet-600/20 text-violet-700 dark:text-violet-300 text-[11.5px] font-semibold transition cursor-pointer"
                          >
                            {t('setAsGroupB')}
                          </button>
                        </>
                      )}
                    </div>
                  </div>
                )}
              </div>

              {/* 3. Sortable Group Summary Table */}
              <div className="surface-card overflow-hidden">
                <div className="overflow-x-auto">
                  <table className="w-full text-left border-collapse text-[12px]">
                    <thead>
                      <tr className="border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[11px] font-semibold text-[var(--pt-text-muted)]">
                        <SortableTh
                          label={t('colCombination')}
                          active={paretoSort.col === 'label'}
                          onClick={() => toggleParetoSort('label')}
                        />
                        <SortableTh
                          label={t('colSamples')}
                          align="right"
                          active={paretoSort.col === 'count'}
                          onClick={() => toggleParetoSort('count')}
                        />
                        <SortableTh
                          label={t('colPassRateCI')}
                          align="right"
                          active={paretoSort.col === 'pass_rate'}
                          onClick={() => toggleParetoSort('pass_rate')}
                        />
                        <SortableTh
                          label={t('colAvgScore')}
                          align="right"
                          active={paretoSort.col === 'avg_score'}
                          onClick={() => toggleParetoSort('avg_score')}
                        />
                        <SortableTh
                          label={t('colAvgCost')}
                          align="right"
                          active={paretoSort.col === 'avg_cost'}
                          onClick={() => toggleParetoSort('avg_cost')}
                        />
                        <SortableTh
                          label={t('colAvgDuration')}
                          align="right"
                          active={paretoSort.col === 'avg_wall_ms'}
                          onClick={() => toggleParetoSort('avg_wall_ms')}
                        />
                        <SortableTh
                          label={t('colAvgTurns')}
                          align="right"
                          active={paretoSort.col === 'avg_turns'}
                          onClick={() => toggleParetoSort('avg_turns')}
                        />
                        <SortableTh
                          label={t('colCacheHit')}
                          align="right"
                          active={paretoSort.col === 'cache_hit_pct'}
                          onClick={() => toggleParetoSort('cache_hit_pct')}
                        />
                        <SortableTh
                          label={t('colTps')}
                          align="right"
                          active={paretoSort.col === 'avg_tps'}
                          onClick={() => toggleParetoSort('avg_tps')}
                        />
                        <th className="px-3 py-2.5 text-right">{t('colActions')}</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[var(--pt-border)]/70">
                      {sortedParetoPoints.map((pt) => {
                        const isExpanded = expandedRowId === pt.id;
                        const isSelected = selectedPointId === pt.id;
                        const isGroupA = Boolean(groupA.label && groupA.label === pt.label);
                        const isGroupB = Boolean(groupB.label && groupB.label === pt.label);
                        return (
                          <ParetoTableRowGroup
                            key={pt.id}
                            point={pt}
                            isExpanded={isExpanded}
                            isSelected={isSelected}
                            isGroupA={isGroupA}
                            isGroupB={isGroupB}
                            paretoMode={paretoMode}
                            onSelect={() => setSelectedPointId(pt.id)}
                            onToggleExpand={() =>
                              setExpandedRowId((cur) => (cur === pt.id ? null : pt.id))
                            }
                            onSetA={() => assignPointAsGroup(pt, 'A')}
                            onSetB={() => assignPointAsGroup(pt, 'B')}
                            onOpenTrial={onOpenTrial}
                          />
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              </div>
            </>
          ) : subTab === 'funnel' ? (
            /* --------------------------------------------------------------- */
            /* SUB-TAB 3: 工具与网络漏斗                                        */
            /* --------------------------------------------------------------- */
            <FunnelView
              datasets={datasets}
              activeDatasetId={activeDatasetId}
              scopedDatasetIds={scopedDatasetIds}
              reloadToken={reloadToken}
              onOpenTrial={onOpenTrial}
              onOpenSearchPreset={onOpenSearchPreset}
            />
          ) : (
            /* --------------------------------------------------------------- */
            /* SUB-TAB 2: A/B 组对比                                           */
            /* --------------------------------------------------------------- */
            <>
              {/* 1. A 组 & B 组 Selector Panel */}
              <div className="surface-card p-4 space-y-3">
                {/* Quick Presets */}
                {quickPresets.length > 0 && (
                  <div className="flex flex-wrap items-center gap-1.5 pb-2.5 border-b border-[var(--pt-border)]/70">
                    <span className="inline-flex items-center gap-1 text-[11.5px] font-semibold text-[var(--pt-text-muted)] mr-1">
                      <Sparkles className="w-3.5 h-3.5 text-amber-500" />
                      {t('quickPresets')}:
                    </span>
                    {quickPresets.map((pr) => (
                      <button
                        key={pr.id}
                        type="button"
                        onClick={() => {
                          onGroupAChange({ label: pr.valA, axes: { [pr.axis]: pr.valA } });
                          onGroupBChange({ label: pr.valB, axes: { [pr.axis]: pr.valB } });
                        }}
                        className="px-2.5 py-1 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-blue-500/50 text-[11.5px] font-mono text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] transition cursor-pointer"
                      >
                        <span className="text-[var(--pt-text-muted)]">{pr.axis}:</span>{' '}
                        <span className="text-blue-700 dark:text-blue-300 font-semibold">
                          {pr.valA}
                        </span>{' '}
                        vs{' '}
                        <span className="text-violet-700 dark:text-violet-300 font-semibold">
                          {pr.valB}
                        </span>
                      </button>
                    ))}
                  </div>
                )}

                {/* Two-column Group A / Swap / Group B */}
                <div className="grid grid-cols-1 lg:grid-cols-[1fr_auto_1fr] gap-3 items-stretch">
                  <GroupSelectorCard
                    side="A"
                    title={t('groupALabel')}
                    filter={groupA}
                    availableAxes={availableAxes}
                    axisValues={axisValues}
                    datasets={datasets}
                    onChange={onGroupAChange}
                  />

                  <div className="flex items-center justify-center">
                    <button
                      type="button"
                      onClick={handleSwapAB}
                      title={t('swapAB')}
                      className="inline-flex items-center gap-1.5 px-3 py-2 rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-blue-500/50 text-[11.5px] font-semibold text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] transition cursor-pointer"
                    >
                      <ArrowLeftRight className="w-3.5 h-3.5" />
                      <span>{t('swapAB')}</span>
                    </button>
                  </div>

                  <GroupSelectorCard
                    side="B"
                    title={t('groupBLabel')}
                    filter={groupB}
                    availableAxes={availableAxes}
                    axisValues={axisValues}
                    datasets={datasets}
                    onChange={onGroupBChange}
                  />
                </div>
              </div>

              {/* 2. Matched Pairs & Statistical Summary Grid */}
              {abLoading && !abData ? (
                <div className="surface-card p-10 flex items-center justify-center gap-2 text-[var(--pt-text-muted)]">
                  <Loader2 className="w-4 h-4 animate-spin text-blue-600" />
                  <span>{t('loading')}</span>
                </div>
              ) : abError ? (
                <div className="surface-card p-6 text-center text-rose-600 dark:text-rose-400 text-[12.5px]">
                  {abError}
                </div>
              ) : !abData || abData.matched_pairs === 0 ? (
                <div className="surface-card p-8 text-center space-y-2">
                  <AlertCircle className="w-6 h-6 text-amber-500 mx-auto" />
                  <p className="m-0 text-[13px] text-[var(--pt-text-secondary)]">
                    {t('noMatchedPairs')}
                  </p>
                </div>
              ) : (
                <>
                  {/* Matched Pairs + Pass@k Banner + Metrics Table */}
                  <div className="surface-card overflow-hidden">
                    <div className="px-4 py-3 border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)] flex flex-wrap items-center justify-between gap-2">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="inline-flex items-center gap-1.5 font-bold text-[13.5px] text-[var(--pt-text)]">
                          <Layers className="w-4 h-4 text-blue-600 dark:text-blue-400" />
                          <span>
                            {t('matchedPairsLabel')}: {abData.matched_pairs} {t('pairsUnit')}
                          </span>
                        </span>
                        {abData.unmatched_a > 0 && (
                          <span className="px-2 py-0.5 rounded-full bg-blue-500/10 border border-blue-500/25 text-blue-700 dark:text-blue-300 font-mono text-[11px]">
                            {t('unmatchedA')}: {abData.unmatched_a}
                          </span>
                        )}
                        {abData.unmatched_b > 0 && (
                          <span className="px-2 py-0.5 rounded-full bg-violet-500/10 border border-violet-500/25 text-violet-700 dark:text-violet-300 font-mono text-[11px]">
                            {t('unmatchedB')}: {abData.unmatched_b}
                          </span>
                        )}
                      </div>

                      {/* Pass@k / Pass^k pills when k > 1 */}
                      {((abData.pass_at_k_a && Object.keys(abData.pass_at_k_a).length > 0) ||
                        (abData.pass_at_k_b && Object.keys(abData.pass_at_k_b).length > 0)) && (
                        <div className="flex flex-wrap items-center gap-1.5 font-mono text-[11px]">
                          {Object.entries(abData.pass_at_k_a ?? {}).map(([k, vA]) => {
                            const vB = abData.pass_at_k_b?.[k];
                            return (
                              <span
                                key={`pk-${k}`}
                                className="px-2 py-0.5 rounded bg-[var(--pt-surface)] border border-[var(--pt-border)] tabular-nums"
                              >
                                <span className="text-[var(--pt-text-muted)]">Pass@{k}:</span>{' '}
                                <span className="text-blue-700 dark:text-blue-300 font-semibold">
                                  {(vA * 100).toFixed(1)}%
                                </span>
                                {vB !== undefined && (
                                  <>
                                    {' → '}
                                    <span className="text-violet-700 dark:text-violet-300 font-semibold">
                                      {(vB * 100).toFixed(1)}%
                                    </span>
                                  </>
                                )}
                              </span>
                            );
                          })}
                          {Object.entries(abData.pass_pow_k_a ?? {}).map(([k, vA]) => {
                            const vB = abData.pass_pow_k_b?.[k];
                            return (
                              <span
                                key={`ppk-${k}`}
                                className="px-2 py-0.5 rounded bg-[var(--pt-surface)] border border-[var(--pt-border)] tabular-nums"
                              >
                                <span className="text-[var(--pt-text-muted)]">Pass^{k}:</span>{' '}
                                <span className="text-blue-700 dark:text-blue-300 font-semibold">
                                  {(vA * 100).toFixed(1)}%
                                </span>
                                {vB !== undefined && (
                                  <>
                                    {' → '}
                                    <span className="text-violet-700 dark:text-violet-300 font-semibold">
                                      {(vB * 100).toFixed(1)}%
                                    </span>
                                  </>
                                )}
                              </span>
                            );
                          })}
                        </div>
                      )}
                    </div>

                    <div className="overflow-x-auto">
                      <table className="w-full text-left border-collapse text-[12px]">
                        <thead>
                          <tr className="border-b border-[var(--pt-border)] bg-[var(--pt-surface)] text-[11px] font-semibold text-[var(--pt-text-muted)]">
                            <th className="px-4 py-2.5">{t('metricCol')}</th>
                            <th className="px-3 py-2.5 text-right">
                              <span className="text-blue-700 dark:text-blue-300">
                                A: {abData.label_a}
                              </span>
                              <span className="ml-1 font-normal opacity-75">{t('ci95Label')}</span>
                            </th>
                            <th className="px-3 py-2.5 text-right">
                              <span className="text-violet-700 dark:text-violet-300">
                                B: {abData.label_b}
                              </span>
                              <span className="ml-1 font-normal opacity-75">{t('ci95Label')}</span>
                            </th>
                            <th className="px-3 py-2.5 text-right">{t('deltaCol')}</th>
                            <th className="px-4 py-2.5 text-right">{t('statTestCol')}</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-[var(--pt-border)]/70">
                          {abData.metrics.map((row) => {
                            const i18nK = metricLabelKey(row.key);
                            const displayName = i18nK ? t(i18nK) : row.label;
                            const isZero = Math.abs(row.delta) < 1e-9;
                            const isBetter = row.higher_better ? row.delta > 0 : row.delta < 0;
                            const deltaColor = isZero
                              ? 'text-[var(--pt-text-muted)]'
                              : isBetter
                                ? 'text-emerald-600 dark:text-emerald-400 font-bold'
                                : 'text-rose-600 dark:text-rose-400 font-bold';

                            return (
                              <tr
                                key={row.key}
                                className="hover:bg-[var(--pt-surface-2)]/70 transition-colors"
                              >
                                <td className="px-4 py-2.5 font-semibold text-[var(--pt-text)]">
                                  {displayName}
                                </td>
                                <td className="px-3 py-2.5 text-right font-mono tabular-nums">
                                  <div className="font-semibold text-[var(--pt-text)]">
                                    {formatABMetricValue(row, row.mean_a, abData.currency)}
                                  </div>
                                  <div className="text-[10.5px] text-[var(--pt-text-muted)]">
                                    [{formatABMetricValue(row, row.ci_a_low, abData.currency)},{' '}
                                    {formatABMetricValue(row, row.ci_a_high, abData.currency)}]
                                  </div>
                                </td>
                                <td className="px-3 py-2.5 text-right font-mono tabular-nums">
                                  <div className="font-semibold text-[var(--pt-text)]">
                                    {formatABMetricValue(row, row.mean_b, abData.currency)}
                                  </div>
                                  <div className="text-[10.5px] text-[var(--pt-text-muted)]">
                                    [{formatABMetricValue(row, row.ci_b_low, abData.currency)},{' '}
                                    {formatABMetricValue(row, row.ci_b_high, abData.currency)}]
                                  </div>
                                </td>
                                <td className={`px-3 py-2.5 text-right font-mono tabular-nums ${deltaColor}`}>
                                  <div>{formatABDelta(row, abData.currency)}</div>
                                  {row.delta_pct !== undefined && !Number.isNaN(row.delta_pct) && (
                                    <div className="text-[10.5px] font-normal opacity-85">
                                      ({row.delta_pct > 0 ? '+' : ''}
                                      {row.delta_pct.toFixed(1)}%)
                                    </div>
                                  )}
                                </td>
                                <td className="px-4 py-2.5 text-right">
                                  <div className="inline-flex flex-col items-end gap-0.5">
                                    <span
                                      className={`inline-flex items-center px-2 py-0.5 rounded-full text-[10.5px] font-semibold border ${
                                        row.significant
                                          ? 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300 border-emerald-500/35'
                                          : 'bg-[var(--pt-surface-2)] text-[var(--pt-text-muted)] border-[var(--pt-border)]'
                                      }`}
                                    >
                                      {row.significant
                                        ? t('significantBadge')
                                        : t('notSignificantBadge')}
                                    </span>
                                    <span
                                      className="font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums"
                                      title={
                                        row.wilcoxon_p !== undefined
                                          ? `Wilcoxon p = ${formatPValue(row.wilcoxon_p)}`
                                          : undefined
                                      }
                                    >
                                      p = {formatPValue(row.p_value)} · {row.test_name}
                                    </span>
                                  </div>
                                </td>
                              </tr>
                            );
                          })}
                        </tbody>
                      </table>
                    </div>
                  </div>

                  {/* 3. Per-Task Comparison (4-Quadrant Filter + Table) */}
                  <div className="surface-card p-4 space-y-3">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <h2 className="m-0 text-[14px] font-bold text-[var(--pt-text)]">
                        {t('taskCompareTitle')} ({visiblePairs.length}/{abData.pairs.length})
                      </h2>

                      {/* Sort Selector */}
                      <div className="flex items-center gap-1.5 text-[11.5px]">
                        <ArrowUpDown className="w-3.5 h-3.5 text-[var(--pt-text-muted)]" />
                        {(
                          [
                            ['wall', 'sortByWallDiff'],
                            ['cost', 'sortByCostDiff'],
                            ['turns', 'sortByTurnsDiff'],
                            ['score', 'sortByScoreDiff'],
                            ['task', 'sortByTaskName'],
                          ] as Array<[ABSortCol, I18nKey]>
                        ).map(([col, key]) => (
                          <button
                            key={col}
                            type="button"
                            onClick={() =>
                              setAbSort((cur) =>
                                cur.col === col ? { col, desc: !cur.desc } : { col, desc: true }
                              )
                            }
                            className={`px-2 py-0.5 rounded-md border text-[11.5px] transition cursor-pointer ${
                              abSort.col === col
                                ? 'border-blue-500/60 bg-blue-600/12 text-blue-700 dark:text-blue-300 font-semibold'
                                : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
                            }`}
                          >
                            {t(key)}
                            {abSort.col === col && (abSort.desc ? ' ↓' : ' ↑')}
                          </button>
                        ))}
                      </div>
                    </div>

                    {/* 4 Quadrant Filter Cards + All */}
                    <div className="grid grid-cols-2 sm:grid-cols-5 gap-2">
                      <QuadrantCard
                        label={t('quadrantAll')}
                        count={abData.pairs.length}
                        active={quadrantFilter === 'all'}
                        tone="slate"
                        onClick={() => setQuadrantFilter('all')}
                      />
                      <QuadrantCard
                        label={t('quadrantBothPass')}
                        count={abData.flip_counts.both_pass}
                        active={quadrantFilter === 'both_pass'}
                        tone="emerald"
                        onClick={() => setQuadrantFilter('both_pass')}
                      />
                      <QuadrantCard
                        label={t('quadrantAOnly')}
                        count={abData.flip_counts.a_only}
                        active={quadrantFilter === 'a_only'}
                        tone="blue"
                        onClick={() => setQuadrantFilter('a_only')}
                      />
                      <QuadrantCard
                        label={t('quadrantBOnly')}
                        count={abData.flip_counts.b_only}
                        active={quadrantFilter === 'b_only'}
                        tone="violet"
                        onClick={() => setQuadrantFilter('b_only')}
                      />
                      <QuadrantCard
                        label={t('quadrantBothFail')}
                        count={abData.flip_counts.both_fail}
                        active={quadrantFilter === 'both_fail'}
                        tone="rose"
                        onClick={() => setQuadrantFilter('both_fail')}
                      />
                    </div>

                    {/* Task Pair Table */}
                    <div className="overflow-x-auto border border-[var(--pt-border)] rounded-lg">
                      <table className="w-full text-left border-collapse text-[12px]">
                        <thead>
                          <tr className="border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[11px] font-semibold text-[var(--pt-text-muted)]">
                            <th className="px-3 py-2">{t('colTask')}</th>
                            <th className="px-3 py-2 text-blue-700 dark:text-blue-300">
                              {t('colGroupAState')}
                            </th>
                            <th className="px-3 py-2 text-violet-700 dark:text-violet-300">
                              {t('colGroupBState')}
                            </th>
                            <th className="px-3 py-2">{t('colDeltaSummary')} (B − A)</th>
                            <th className="px-3 py-2">{t('colDivergence')}</th>
                            <th className="px-3 py-2 text-right">{t('colActions')}</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-[var(--pt-border)]/70">
                          {visiblePairs.map((pair) => {
                            const stA = getStatusClasses(pair.trial_a.display_status);
                            const stB = getStatusClasses(pair.trial_b.display_status);
                            return (
                              <tr
                                key={pair.pair_key}
                                onClick={() => onOpenCompare(pair, abData.label_a, abData.label_b)}
                                className="hover:bg-blue-600/5 transition-colors cursor-pointer"
                              >
                                <td className="px-3 py-2.5">
                                  <div className="font-mono font-semibold text-[var(--pt-text)]">
                                    {pair.task_id}
                                  </div>
                                  {Object.keys(pair.control_axes ?? {}).length > 0 && (
                                    <div className="flex flex-wrap gap-1 mt-1">
                                      {Object.entries(pair.control_axes).map(([k, v]) => (
                                        <span
                                          key={k}
                                          className="px-1.5 py-0.2 rounded bg-[var(--pt-surface-2)] border border-[var(--pt-border)] font-mono text-[10px] text-[var(--pt-text-muted)]"
                                        >
                                          {k}:{v}
                                        </span>
                                      ))}
                                    </div>
                                  )}
                                </td>

                                <td className="px-3 py-2.5 font-mono text-[11px] tabular-nums">
                                  <div className="flex items-center gap-1.5">
                                    <span
                                      className={`inline-flex items-center gap-1 px-1.5 py-0.2 rounded-full border text-[10px] font-bold uppercase ${stA.bg} ${stA.text} ${stA.border}`}
                                    >
                                      {pair.trial_a.display_status === 'passed' ? (
                                        <CheckCircle2 className="w-2.5 h-2.5" />
                                      ) : pair.trial_a.display_status === 'evaluated' ? (
                                        <span className={`w-1.5 h-1.5 rounded-full ${stA.dot}`} />
                                      ) : (
                                        <XCircle className="w-2.5 h-2.5" />
                                      )}
                                      {pair.trial_a.display_status}
                                    </span>
                                    {pair.trial_a.score !== undefined && (
                                      <span className="font-semibold text-[var(--pt-text)]">
                                        {pair.trial_a.score.toFixed(2)}
                                      </span>
                                    )}
                                  </div>
                                  <div className="text-[var(--pt-text-muted)] mt-0.5">
                                    {formatDuration(pair.trial_a.metrics.wall_ms)} ·{' '}
                                    {formatCost(
                                      pair.trial_a.metrics.cost_native,
                                      pair.trial_a.metrics.currency
                                    )}{' '}
                                    · {pair.trial_a.metrics.turns}T
                                  </div>
                                </td>

                                <td className="px-3 py-2.5 font-mono text-[11px] tabular-nums">
                                  <div className="flex items-center gap-1.5">
                                    <span
                                      className={`inline-flex items-center gap-1 px-1.5 py-0.2 rounded-full border text-[10px] font-bold uppercase ${stB.bg} ${stB.text} ${stB.border}`}
                                    >
                                      {pair.trial_b.display_status === 'passed' ? (
                                        <CheckCircle2 className="w-2.5 h-2.5" />
                                      ) : pair.trial_b.display_status === 'evaluated' ? (
                                        <span className={`w-1.5 h-1.5 rounded-full ${stB.dot}`} />
                                      ) : (
                                        <XCircle className="w-2.5 h-2.5" />
                                      )}
                                      {pair.trial_b.display_status}
                                    </span>
                                    {pair.trial_b.score !== undefined && (
                                      <span className="font-semibold text-[var(--pt-text)]">
                                        {pair.trial_b.score.toFixed(2)}
                                      </span>
                                    )}
                                  </div>
                                  <div className="text-[var(--pt-text-muted)] mt-0.5">
                                    {formatDuration(pair.trial_b.metrics.wall_ms)} ·{' '}
                                    {formatCost(
                                      pair.trial_b.metrics.cost_native,
                                      pair.trial_b.metrics.currency
                                    )}{' '}
                                    · {pair.trial_b.metrics.turns}T
                                  </div>
                                </td>

                                <td className="px-3 py-2.5 font-mono text-[11px] tabular-nums space-y-0.5">
                                  <div
                                    className={
                                      pair.delta_wall_ms <= 0
                                        ? 'text-emerald-600 dark:text-emerald-400'
                                        : 'text-rose-600 dark:text-rose-400'
                                    }
                                  >
                                    {pair.delta_wall_ms > 0 ? '+' : '-'}
                                    {formatDuration(Math.abs(pair.delta_wall_ms))}
                                  </div>
                                  <div className="text-[var(--pt-text-muted)]">
                                    <span
                                      className={
                                        pair.delta_cost <= 0
                                          ? 'text-emerald-600 dark:text-emerald-400'
                                          : 'text-rose-600 dark:text-rose-400'
                                      }
                                    >
                                      {pair.delta_cost > 0 ? '+' : '-'}
                                      {formatCost(Math.abs(pair.delta_cost), abData.currency)}
                                    </span>{' '}
                                    · {pair.delta_turns > 0 ? `+${pair.delta_turns}` : pair.delta_turns}T
                                  </div>
                                </td>

                                <td className="px-3 py-2.5">
                                  {pair.divergence ? (
                                    <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-amber-500/12 border border-amber-500/35 text-amber-800 dark:text-amber-300 font-mono text-[11px] font-medium">
                                      <GitFork className="w-3 h-3 shrink-0" />
                                      <span className="truncate max-w-[200px]" title={pair.divergence.summary}>
                                        {pair.divergence.summary}
                                      </span>
                                    </span>
                                  ) : (
                                    <span className="text-[11px] text-[var(--pt-text-muted)]">
                                      {t('noDivergence')}
                                    </span>
                                  )}
                                </td>

                                <td className="px-3 py-2.5 text-right">
                                  <button
                                    type="button"
                                    onClick={(e) => {
                                      e.stopPropagation();
                                      onOpenCompare(pair, abData.label_a, abData.label_b);
                                    }}
                                    className="inline-flex items-center gap-1 px-2.5 py-1 rounded-md bg-blue-600 hover:bg-blue-700 text-white text-[11.5px] font-semibold transition cursor-pointer"
                                  >
                                    <span>{t('sideBySideBtn')}</span>
                                    <ArrowRight className="w-3 h-3" />
                                  </button>
                                </td>
                              </tr>
                            );
                          })}
                        </tbody>
                      </table>
                    </div>
                  </div>
                </>
              )}
            </>
          )}
        </div>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Subcomponents
// ---------------------------------------------------------------------------

function SortableTh({
  label,
  active,
  align = 'left',
  onClick,
}: {
  label: string;
  active: boolean;
  align?: 'left' | 'right';
  onClick: () => void;
}) {
  return (
    <th
      onClick={onClick}
      className={`px-3 py-2.5 cursor-pointer select-none hover:text-[var(--pt-text)] transition ${
        align === 'right' ? 'text-right' : 'text-left'
      } ${active ? 'text-blue-700 dark:text-blue-300' : ''}`}
    >
      <span className="inline-flex items-center gap-1">
        {label}
        <ArrowUpDown className={`w-3 h-3 ${active ? 'opacity-100' : 'opacity-40'}`} />
      </span>
    </th>
  );
}

function ParetoTableRowGroup({
  point,
  isExpanded,
  isSelected,
  isGroupA,
  isGroupB,
  paretoMode,
  onSelect,
  onToggleExpand,
  onSetA,
  onSetB,
  onOpenTrial,
}: {
  point: ParetoPoint;
  isExpanded: boolean;
  isSelected: boolean;
  isGroupA: boolean;
  isGroupB: boolean;
  paretoMode: 'group' | 'trial';
  onSelect: () => void;
  onToggleExpand: () => void;
  onSetA: () => void;
  onSetB: () => void;
  onOpenTrial: (id: string) => void;
}) {
  const { t } = useI18n();
  return (
    <>
      <tr
        onClick={onSelect}
        className={`transition-colors cursor-pointer ${
          isSelected ? 'bg-blue-600/8' : 'hover:bg-[var(--pt-surface-2)]/70'
        }`}
      >
        <td className="px-3 py-2.5">
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                onToggleExpand();
              }}
              className="p-0.5 text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] cursor-pointer"
            >
              {isExpanded ? (
                <ChevronDown className="w-3.5 h-3.5" />
              ) : (
                <ChevronRight className="w-3.5 h-3.5" />
              )}
            </button>
            <span className="font-semibold text-[var(--pt-text)]">{point.label}</span>
            {point.is_frontier && (
              <span className="px-1.5 py-0.2 rounded bg-blue-600/15 text-blue-700 dark:text-blue-300 text-[10px] font-bold shrink-0">
                ★ {t('frontierShort')}
              </span>
            )}
          </div>
        </td>
        <td className="px-3 py-2.5 text-right font-mono tabular-nums text-[var(--pt-text-secondary)]">
          {point.passed}/{point.count}
        </td>
        <td className="px-3 py-2.5 text-right font-mono tabular-nums">
          <span className="font-semibold text-emerald-600 dark:text-emerald-400">
            {point.pass_rate.mean.toFixed(1)}%
          </span>
          <span className="block text-[10px] text-[var(--pt-text-muted)]">
            [{point.pass_rate.ci_low.toFixed(0)}–{point.pass_rate.ci_high.toFixed(0)}%]
          </span>
        </td>
        <td className="px-3 py-2.5 text-right font-mono tabular-nums text-[var(--pt-text)]">
          {point.avg_score.mean.toFixed(2)}
        </td>
        <td className="px-3 py-2.5 text-right font-mono tabular-nums text-[var(--pt-text)]">
          {formatCost(point.avg_cost, point.currency)}
        </td>
        <td className="px-3 py-2.5 text-right font-mono tabular-nums text-[var(--pt-text)]">
          {formatDuration(point.avg_wall_ms)}
        </td>
        <td className="px-3 py-2.5 text-right font-mono tabular-nums text-[var(--pt-text-secondary)]">
          {point.avg_turns.toFixed(1)}
        </td>
        <td className="px-3 py-2.5 text-right font-mono tabular-nums text-[var(--pt-text-secondary)]">
          {point.cache_hit_pct.toFixed(1)}%
        </td>
        <td className="px-3 py-2.5 text-right font-mono tabular-nums text-[var(--pt-text-secondary)]">
          {point.avg_tps.toFixed(1)}
        </td>
        <td className="px-3 py-2.5 text-right">
          <div className="inline-flex items-center gap-1" onClick={(e) => e.stopPropagation()}>
            {paretoMode === 'trial' && point.trial_ids[0] ? (
              <button
                type="button"
                onClick={() => onOpenTrial(point.trial_ids[0])}
                className="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-blue-500/40 bg-blue-600/10 hover:bg-blue-600/20 text-blue-700 dark:text-blue-300 text-[11px] font-semibold cursor-pointer"
              >
                <span>{t('openSingleTrace')}</span>
                <ExternalLink className="w-2.5 h-2.5" />
              </button>
            ) : (
              <>
                <button
                  type="button"
                  onClick={onSetA}
                  className={`px-2 py-0.5 rounded border text-[11px] font-semibold transition cursor-pointer ${
                    isGroupA
                      ? 'border-blue-600 bg-blue-600 text-white'
                      : 'border-blue-500/45 bg-blue-600/10 hover:bg-blue-600/20 text-blue-700 dark:text-blue-300'
                  }`}
                >
                  {t('setAsAShort')}
                </button>
                <button
                  type="button"
                  onClick={onSetB}
                  className={`px-2 py-0.5 rounded border text-[11px] font-semibold transition cursor-pointer ${
                    isGroupB
                      ? 'border-violet-600 bg-violet-600 text-white'
                      : 'border-violet-500/45 bg-violet-600/10 hover:bg-violet-600/20 text-violet-700 dark:text-violet-300'
                  }`}
                >
                  {t('setAsBShort')}
                </button>
              </>
            )}
          </div>
        </td>
      </tr>

      {isExpanded && (
        <tr className="bg-[var(--pt-surface-2)]/60">
          <td colSpan={10} className="px-6 py-2.5">
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="text-[11px] font-semibold text-[var(--pt-text-muted)] mr-1">
                {t('selectedGroupTrials')} ({point.trial_ids.length}):
              </span>
              {point.trial_ids.map((tid) => (
                <button
                  key={tid}
                  type="button"
                  onClick={() => onOpenTrial(tid)}
                  className="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-[var(--pt-border)] bg-[var(--pt-surface)] hover:border-blue-500/60 hover:text-blue-600 dark:hover:text-blue-400 font-mono text-[11px] text-[var(--pt-text-secondary)] transition cursor-pointer"
                >
                  <span>{tid}</span>
                  <ExternalLink className="w-2.5 h-2.5" />
                </button>
              ))}
            </div>
          </td>
        </tr>
      )}
    </>
  );
}

function GroupSelectorCard({
  side,
  title,
  filter,
  availableAxes,
  axisValues,
  datasets,
  onChange,
}: {
  side: 'A' | 'B';
  title: string;
  filter: GroupFilter;
  availableAxes: string[];
  axisValues: Record<string, string[]>;
  datasets: DatasetSummary[];
  onChange: (next: GroupFilter) => void;
}) {
  const { t } = useI18n();
  const isA = side === 'A';
  const accentBorder = isA
    ? 'border-blue-500/40 bg-blue-500/4'
    : 'border-violet-500/40 bg-violet-500/4';
  const badgeStyle = isA ? 'bg-blue-600 text-white' : 'bg-violet-600 text-white';

  const updateAxis = (ax: string, val: string) => {
    const nextAxes = { ...(filter.axes ?? {}) };
    if (val) nextAxes[ax] = val;
    else delete nextAxes[ax];
    const autoLabel = Object.values(nextAxes).filter(Boolean).join(' × ');
    onChange({
      ...filter,
      label: autoLabel || undefined,
      axes: Object.keys(nextAxes).length > 0 ? nextAxes : undefined,
    });
  };

  return (
    <div className={`rounded-lg border p-3 space-y-2.5 ${accentBorder}`}>
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2 min-w-0">
          <span className={`px-2 py-0.5 rounded font-bold text-[11px] shrink-0 ${badgeStyle}`}>
            {side}
          </span>
          <span className="font-bold text-[12.5px] text-[var(--pt-text)]">{title}</span>
          <span className="font-mono text-[11px] text-[var(--pt-text-muted)] truncate">
            {summarizeGroupFilter(filter, t('allValues'))}
          </span>
        </div>

        {hasAnyGroupCriteria(filter) && (
          <button
            type="button"
            onClick={() => onChange({})}
            className="text-[11px] text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] cursor-pointer shrink-0"
          >
            {t('clearGroup')}
          </button>
        )}
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
        {availableAxes.map((ax) => {
          const vals = axisValues[ax] ?? [];
          if (vals.length === 0) return null;
          return (
            <label
              key={ax}
              className="flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface)] text-[11.5px]"
            >
              <span className="font-mono text-[var(--pt-text-muted)] shrink-0">{ax}</span>
              <select
                value={filter.axes?.[ax] ?? ''}
                onChange={(e) => updateAxis(ax, e.target.value)}
                className="bg-transparent text-[var(--pt-text)] font-mono text-[11.5px] font-medium text-right focus:outline-none min-w-0 cursor-pointer"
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

        {datasets.length > 1 && (
          <label className="flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface)] text-[11.5px]">
            <span className="text-[var(--pt-text-muted)] shrink-0">{t('datasetFilter')}</span>
            <select
              value={filter.dataset_id ?? ''}
              onChange={(e) =>
                onChange({ ...filter, dataset_id: e.target.value || undefined })
              }
              className="bg-transparent text-[var(--pt-text)] text-[11.5px] font-medium text-right focus:outline-none min-w-0 max-w-[160px] cursor-pointer"
            >
              <option value="">{t('allValues')}</option>
              {datasets.map((d) => (
                <option key={d.id} value={d.id}>
                  {d.label}
                </option>
              ))}
            </select>
          </label>
        )}
      </div>
    </div>
  );
}

function QuadrantCard({
  label,
  count,
  active,
  tone,
  onClick,
}: {
  label: string;
  count: number;
  active: boolean;
  tone: 'slate' | 'emerald' | 'blue' | 'violet' | 'rose';
  onClick: () => void;
}) {
  const toneStyles: Record<typeof tone, string> = {
    slate: active
      ? 'border-slate-500 bg-slate-500/12 text-[var(--pt-text)]'
      : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:border-slate-400',
    emerald: active
      ? 'border-emerald-500 bg-emerald-500/14 text-emerald-800 dark:text-emerald-200'
      : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:border-emerald-500/50',
    blue: active
      ? 'border-blue-500 bg-blue-500/14 text-blue-800 dark:text-blue-200'
      : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:border-blue-500/50',
    violet: active
      ? 'border-violet-500 bg-violet-500/14 text-violet-800 dark:text-violet-200'
      : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:border-violet-500/50',
    rose: active
      ? 'border-rose-500 bg-rose-500/14 text-rose-800 dark:text-rose-200'
      : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:border-rose-500/50',
  };

  return (
    <button
      type="button"
      onClick={onClick}
      className={`px-3 py-2 rounded-lg border text-left transition cursor-pointer flex items-center justify-between gap-2 ${toneStyles[tone]}`}
    >
      <span className="text-[12px] font-semibold truncate">{label}</span>
      <span className="font-mono text-[15px] font-bold tabular-nums">{count}</span>
    </button>
  );
}

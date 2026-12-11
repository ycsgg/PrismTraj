import { Fragment, useEffect, useMemo, useRef, useState } from 'react';
import {
  BarChart,
  Bar,
  XAxis,
  YAxis,
  CartesianGrid,
  Tooltip,
  ResponsiveContainer,
} from 'recharts';
import {
  Wrench,
  Shield,
  Clock,
  Layers,
  Filter,
  Loader2,
  AlertCircle,
  Search,
  ChevronDown,
  ChevronRight,
  ExternalLink,
  ArrowUpDown,
  Sparkles,
  CheckCircle2,
  XCircle,
  Globe,
  Ban,
  Terminal,
  Cpu,
  Info,
} from 'lucide-react';
import { analyticsClient } from '../api/analyticsClient';
import { useI18n } from '../i18n';
import type { DatasetSummary } from '../types/traj';
import type {
  FunnelCallRef,
  FunnelResponse,
  FunnelTrialRef,
  NetDomainFunnelRow,
  SearchPreset,
  ShellCommandRow,
  ToolDockCommandRow,
  ToolFunnelRow,
} from '../types/analytics';
import { formatBytes, formatDuration, getStatusClasses } from '../utils/format';

interface FunnelViewProps {
  datasets: DatasetSummary[];
  activeDatasetId: string | null;
  scopedDatasetIds?: string[];
  trialId?: string;
  reloadToken?: number;
  onOpenTrial: (trialId: string) => void;
  onJumpToMsg?: (msgRef: string, convId?: string) => void;
  onOpenSearchPreset: (preset: SearchPreset) => void;
}

type ToolSortCol =
  | 'name'
  | 'calls'
  | 'coverage'
  | 'error_rate'
  | 'timeouts'
  | 'total_ms'
  | 'avg_ms'
  | 'p95_ms'
  | 'cold_start_ms';

type DomainSortCol =
  | 'domain'
  | 'requests'
  | 'allowed'
  | 'blocked'
  | 'cache_hits'
  | 'trials'
  | 'avg_duration_ms'
  | 'total_bytes';

type ShellSortCol = 'command' | 'occurrences' | 'shell_calls' | 'error_rate' | 'coverage';

type ToolDockSortCol =
  | 'name'
  | 'executions'
  | 'coverage'
  | 'error_rate'
  | 'timeouts'
  | 'total_ms'
  | 'avg_ms'
  | 'p95_ms'
  | 'cold_start_ms';

const SHELL_TOOL_NAMES = new Set([
  'bash',
  'exec_command',
  'shell',
  'run_command',
  'execute_command',
  'terminal',
  'sh',
]);

function isShellToolName(name: string): boolean {
  return SHELL_TOOL_NAMES.has(name.trim().toLowerCase());
}

function actionBadgeTone(action: string, isBlocked?: boolean): string {
  if (isBlocked) {
    return 'border-rose-500/35 bg-rose-500/10 text-rose-700 dark:text-rose-300';
  }
  const lower = action.toLowerCase();
  if (lower === 'cache_hit') {
    return 'border-cyan-500/35 bg-cyan-500/10 text-cyan-700 dark:text-cyan-300';
  }
  if (lower === 'allowed') {
    return 'border-emerald-500/35 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300';
  }
  return 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)]';
}

export function FunnelView({
  datasets,
  activeDatasetId,
  scopedDatasetIds,
  trialId,
  reloadToken = 0,
  onOpenTrial,
  onJumpToMsg,
  onOpenSearchPreset,
}: FunnelViewProps) {
  const { t } = useI18n();
  const isSingleTrial = Boolean(trialId);

  const [axisFilters, setAxisFilters] = useState<Record<string, string>>({});
  const [groupBy, setGroupBy] = useState<string>('');
  const [data, setData] = useState<FunnelResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Tool table state
  const [toolSort, setToolSort] = useState<{ col: ToolSortCol; desc: boolean }>({
    col: 'calls',
    desc: true,
  });
  const [expandedTool, setExpandedTool] = useState<string | null>(null);

  // Domain table state
  const [domainFilter, setDomainFilter] = useState<'all' | 'blocked'>('all');
  const [domainSort, setDomainSort] = useState<{ col: DomainSortCol; desc: boolean }>({
    col: 'requests',
    desc: true,
  });
  const [expandedDomain, setExpandedDomain] = useState<string | null>(null);

  // Layer 1: Shell AST Breakdown state
  const shellSectionRef = useRef<HTMLDivElement | null>(null);
  const [shellSectionOpen, setShellSectionOpen] = useState(true);
  const [shellHighlight, setShellHighlight] = useState(false);
  const [hideGlueCmds, setHideGlueCmds] = useState(true);
  const [shellSort, setShellSort] = useState<{ col: ShellSortCol; desc: boolean }>({
    col: 'occurrences',
    desc: true,
  });
  const [expandedShellCmd, setExpandedShellCmd] = useState<string | null>(null);

  // Layer 2: ToolDock Runtime Enhancement state
  const [selectedPod, setSelectedPod] = useState<string>('');
  const [tdSort, setTdSort] = useState<{ col: ToolDockSortCol; desc: boolean }>({
    col: 'executions',
    desc: true,
  });
  const [expandedTdCmd, setExpandedTdCmd] = useState<string | null>(null);

  // Reset filters when scope or trial changes
  useEffect(() => {
    setAxisFilters({});
    setGroupBy('');
    setExpandedTool(null);
    setExpandedDomain(null);
    setExpandedShellCmd(null);
    setExpandedTdCmd(null);
    setSelectedPod('');
  }, [activeDatasetId, scopedDatasetIds, trialId]);

  // Fetch funnel statistics
  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);

    const activeFilters: Record<string, string> = {};
    if (!trialId) {
      for (const [k, v] of Object.entries(axisFilters)) {
        if (v) activeFilters[k] = v;
      }
    }

    (async () => {
      try {
        const res = await analyticsClient.fetchFunnel(
          trialId
            ? { trial_ids: [trialId] }
            : {
                dataset_ids: scopedDatasetIds,
                filters: Object.keys(activeFilters).length > 0 ? activeFilters : undefined,
                group_by: groupBy || undefined,
              }
        );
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
  }, [scopedDatasetIds, trialId, axisFilters, groupBy, reloadToken]);

  const availableAxes = data?.available_axes ?? [];
  const axisValues = data?.axis_values ?? {};
  const effectiveGroupBy = groupBy || data?.group_by || '';

  const toolFunnel = data?.tool_funnel;
  const shellFunnel = data?.shell_funnel;
  const toolDockFunnel = data?.tooldock_funnel;
  const netFunnel = data?.net_funnel;
  const showColdStartCol = (toolFunnel?.total_cold_start_ms ?? 0) > 0;
  const hasShellBreakdown = Boolean(shellFunnel && shellFunnel.total_subcommands > 0);
  const hasToolDockRuntime = Boolean(toolDockFunnel?.has_runtime_trace);
  const showTdColdStartCol = (toolDockFunnel?.total_cold_start_ms ?? 0) > 0;

  // Top 10 tools for horizontal stacked bar chart
  const topToolsChartData = useMemo(() => {
    return (toolFunnel?.tools ?? []).slice(0, 10).map((row) => ({
      name: row.name.length > 22 ? `${row.name.slice(0, 20)}…` : row.name,
      fullName: row.name,
      succeeded: row.succeeded,
      errors: row.errors,
      calls: row.calls,
    }));
  }, [toolFunnel]);

  // Sorted tools
  const sortedTools = useMemo(() => {
    const list = [...(toolFunnel?.tools ?? [])];
    const dir = toolSort.desc ? -1 : 1;
    list.sort((a, b) => {
      switch (toolSort.col) {
        case 'name':
          return a.name.localeCompare(b.name) * dir;
        case 'calls':
          return (a.calls - b.calls) * dir;
        case 'coverage':
          return (a.trial_coverage_pct - b.trial_coverage_pct) * dir;
        case 'error_rate':
          return (a.error_rate_pct - b.error_rate_pct) * dir;
        case 'timeouts':
          return (a.timeouts - b.timeouts) * dir;
        case 'total_ms':
          return (a.total_ms - b.total_ms) * dir;
        case 'avg_ms':
          return (a.avg_ms - b.avg_ms) * dir;
        case 'p95_ms':
          return (a.p95_ms - b.p95_ms) * dir;
        case 'cold_start_ms':
          return (a.cold_start_ms - b.cold_start_ms) * dir;
        default:
          return 0;
      }
    });
    return list;
  }, [toolFunnel, toolSort]);

  // Filtered & sorted domains
  const visibleDomains = useMemo(() => {
    const all = netFunnel?.domains ?? [];
    const filtered = domainFilter === 'blocked' ? all.filter((d) => d.blocked > 0) : all;
    const dir = domainSort.desc ? -1 : 1;
    return [...filtered].sort((a, b) => {
      switch (domainSort.col) {
        case 'domain':
          return a.domain.localeCompare(b.domain) * dir;
        case 'requests':
          return (a.requests - b.requests) * dir;
        case 'allowed':
          return (a.allowed - b.allowed) * dir;
        case 'blocked':
          return (a.blocked - b.blocked) * dir;
        case 'cache_hits':
          return (a.cache_hits - b.cache_hits) * dir;
        case 'trials':
          return (a.trials_count - b.trials_count) * dir;
        case 'avg_duration_ms':
          return (a.avg_duration_ms - b.avg_duration_ms) * dir;
        case 'total_bytes':
          return (a.total_bytes - b.total_bytes) * dir;
        default:
          return 0;
      }
    });
  }, [netFunnel, domainFilter, domainSort]);

  const toggleToolSort = (col: ToolSortCol) => {
    setToolSort((cur) => (cur.col === col ? { col, desc: !cur.desc } : { col, desc: true }));
  };

  const toggleDomainSort = (col: DomainSortCol) => {
    setDomainSort((cur) => (cur.col === col ? { col, desc: !cur.desc } : { col, desc: true }));
  };

  const toggleShellSort = (col: ShellSortCol) => {
    setShellSort((cur) => (cur.col === col ? { col, desc: !cur.desc } : { col, desc: true }));
  };

  const toggleTdSort = (col: ToolDockSortCol) => {
    setTdSort((cur) => (cur.col === col ? { col, desc: !cur.desc } : { col, desc: true }));
  };

  const handleJumpToShellBreakdown = () => {
    setShellSectionOpen(true);
    setShellHighlight(true);
    requestAnimationFrame(() => {
      shellSectionRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    });
    window.setTimeout(() => setShellHighlight(false), 1400);
  };

  // Filtered & sorted Shell AST commands
  const glueHiddenStats = useMemo(() => {
    const all = shellFunnel?.commands ?? [];
    let cmds = 0;
    let occs = 0;
    for (const c of all) {
      if (c.is_glue) {
        cmds++;
        occs += c.occurrences;
      }
    }
    return { cmds, occs };
  }, [shellFunnel]);

  const visibleShellCmds = useMemo(() => {
    const all = shellFunnel?.commands ?? [];
    const filtered = hideGlueCmds ? all.filter((c) => !c.is_glue) : all;
    const dir = shellSort.desc ? -1 : 1;
    return [...filtered].sort((a, b) => {
      switch (shellSort.col) {
        case 'command':
          return a.command.localeCompare(b.command) * dir;
        case 'occurrences':
          return (a.occurrences - b.occurrences) * dir;
        case 'shell_calls':
          return (a.shell_calls - b.shell_calls) * dir;
        case 'error_rate':
          return (a.error_rate_pct - b.error_rate_pct) * dir;
        case 'coverage':
          return (a.trial_coverage_pct - b.trial_coverage_pct) * dir;
        default:
          return 0;
      }
    });
  }, [shellFunnel, hideGlueCmds, shellSort]);

  const topShellChartData = useMemo(() => {
    return visibleShellCmds.slice(0, 10).map((row) => ({
      name: row.command.length > 22 ? `${row.command.slice(0, 20)}…` : row.command,
      fullName: row.command,
      occurrences: row.occurrences,
      shell_calls: row.shell_calls,
      shell_errors: row.shell_errors,
    }));
  }, [visibleShellCmds]);

  // Filtered & sorted ToolDock runtime commands
  const visibleTdCmds = useMemo(() => {
    const all = toolDockFunnel?.commands ?? [];
    const filtered = selectedPod ? all.filter((c) => c.pod === selectedPod) : all;
    const dir = tdSort.desc ? -1 : 1;
    return [...filtered].sort((a, b) => {
      switch (tdSort.col) {
        case 'name':
          return a.name.localeCompare(b.name) * dir;
        case 'executions':
          return (a.executions - b.executions) * dir;
        case 'coverage':
          return (a.trial_coverage_pct - b.trial_coverage_pct) * dir;
        case 'error_rate':
          return (a.error_rate_pct - b.error_rate_pct) * dir;
        case 'timeouts':
          return (a.timeouts - b.timeouts) * dir;
        case 'total_ms':
          return (a.total_ms - b.total_ms) * dir;
        case 'avg_ms':
          return (a.avg_ms - b.avg_ms) * dir;
        case 'p95_ms':
          return (a.p95_ms - b.p95_ms) * dir;
        case 'cold_start_ms':
          return (a.cold_start_ms - b.cold_start_ms) * dir;
        default:
          return 0;
      }
    });
  }, [toolDockFunnel, selectedPod, tdSort]);

  const scopeAll = !scopedDatasetIds && datasets.length > 1;

  const activeFiltersClean = useMemo(() => {
    const out: Record<string, string> = {};
    for (const [k, v] of Object.entries(axisFilters)) {
      if (v) out[k] = v;
    }
    return out;
  }, [axisFilters]);

  const handleSearchTool = (toolName: string) => {
    onOpenSearchPreset({
      trial_id: trialId,
      tool_name: toolName,
      axes: !trialId && Object.keys(activeFiltersClean).length > 0 ? activeFiltersClean : undefined,
      scope_all_datasets: trialId ? false : scopeAll,
    });
  };

  const handleSearchDomain = (domain: string) => {
    onOpenSearchPreset({
      trial_id: trialId,
      query: domain,
      block_types: ['net'],
      axes: !trialId && Object.keys(activeFiltersClean).length > 0 ? activeFiltersClean : undefined,
      scope_all_datasets: trialId ? false : scopeAll,
    });
  };

  const handleSearchShellCmd = (cmd: string) => {
    onOpenSearchPreset({
      trial_id: trialId,
      query: cmd,
      block_types: ['tool_use'],
      axes: !trialId && Object.keys(activeFiltersClean).length > 0 ? activeFiltersClean : undefined,
      scope_all_datasets: trialId ? false : scopeAll,
    });
  };

  const successRatePct = useMemo(() => {
    if (!toolFunnel || toolFunnel.total_calls <= 0) return 0;
    return (toolFunnel.succeeded_calls / toolFunnel.total_calls) * 100;
  }, [toolFunnel]);

  return (
    <div className="space-y-4">
      {/* 1. Compact Filter Bar (multi-trial analytics mode only) */}
      {!isSingleTrial && (
      <div className="surface-card p-3 flex flex-wrap items-center gap-2 text-[11.5px]">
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

        {availableAxes.length > 0 && (
          <label className="inline-flex items-center gap-1.5 bg-[var(--pt-surface-2)] border border-[var(--pt-border)] rounded-md px-2 py-0.5 ml-1">
            <span className="font-semibold text-[var(--pt-text-muted)]">
              {t('funnelGroupByLabel')}:
            </span>
            <select
              value={effectiveGroupBy}
              onChange={(e) => setGroupBy(e.target.value)}
              className="bg-transparent text-[var(--pt-text)] font-mono font-semibold focus:outline-none cursor-pointer"
            >
              {availableAxes.map((ax) => (
                <option key={ax} value={ax}>
                  {ax}
                </option>
              ))}
            </select>
          </label>
        )}

        {Object.values(axisFilters).some(Boolean) && (
          <button
            type="button"
            onClick={() => setAxisFilters({})}
            className="text-[11px] text-blue-600 dark:text-blue-400 hover:underline cursor-pointer"
          >
            {t('resetFilters')}
          </button>
        )}

        <span className="ml-auto inline-flex items-center gap-1.5 font-mono text-[11px] text-[var(--pt-text-muted)] tabular-nums">
          {loading && <Loader2 className="w-3.5 h-3.5 animate-spin text-blue-600" />}
          <span>
            n = {data?.total_trials ?? 0} {t('trialsCount')}
          </span>
        </span>
      </div>
      )}

      {loading && !data ? (
        <div className="surface-card p-10 flex items-center justify-center gap-2 text-[var(--pt-text-muted)]">
          <Loader2 className="w-4 h-4 animate-spin text-blue-600" />
          <span>{t('loading')}</span>
        </div>
      ) : error ? (
        <div className="surface-card p-6 text-center text-rose-600 dark:text-rose-400 text-[12.5px] flex items-center justify-center gap-2">
          <AlertCircle className="w-4 h-4" />
          <span>{error}</span>
        </div>
      ) : !data || !toolFunnel || !netFunnel ? null : (
        <>
          {/* 2. Top 4 KPI Cards */}
          <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-3">
            {/* KPI 1: Tool Calls */}
            <div className="surface-card p-3.5 space-y-1.5">
              <div className="flex items-center justify-between text-[11.5px] font-semibold text-[var(--pt-text-muted)]">
                <span>{t('funnelKpiTotalCalls')}</span>
                <Wrench className="w-3.5 h-3.5 text-blue-600 dark:text-blue-400" />
              </div>
              <div className="flex items-baseline gap-2 tabular-nums">
                <span className="font-mono text-[22px] font-bold text-[var(--pt-text)] leading-none">
                  {toolFunnel.total_calls}
                </span>
                <span className="font-mono text-[11.5px] font-semibold text-emerald-600 dark:text-emerald-400">
                  {t('funnelSuccessRate')} {successRatePct.toFixed(1)}%
                </span>
              </div>
              <div className="flex flex-wrap items-center gap-2 font-mono text-[11px] text-[var(--pt-text-muted)] tabular-nums">
                <span
                  className={
                    toolFunnel.error_calls > 0 ? 'text-rose-600 dark:text-rose-400 font-medium' : ''
                  }
                >
                  {t('funnelErrors')}: {toolFunnel.error_calls} ({toolFunnel.error_rate_pct.toFixed(1)}%)
                </span>
                <span>·</span>
                <span
                  className={
                    toolFunnel.timeout_calls > 0 ? 'text-amber-600 dark:text-amber-400 font-medium' : ''
                  }
                >
                  {t('funnelTimeouts')}: {toolFunnel.timeout_calls}
                </span>
              </div>
            </div>

            {/* KPI 2: Tool Coverage */}
            <div className="surface-card p-3.5 space-y-1.5">
              <div className="flex items-center justify-between text-[11.5px] font-semibold text-[var(--pt-text-muted)]">
                <span>{t('funnelKpiToolCoverage')}</span>
                <Layers className="w-3.5 h-3.5 text-violet-600 dark:text-violet-400" />
              </div>
              <div className="flex items-baseline gap-1.5 tabular-nums">
                <span className="font-mono text-[22px] font-bold text-[var(--pt-text)] leading-none">
                  {toolFunnel.used_tools_count}
                </span>
                <span className="font-mono text-[13px] text-[var(--pt-text-muted)]">
                  / {Math.max(toolFunnel.declared_tools_count, toolFunnel.used_tools_count)}
                </span>
                {toolFunnel.declared_tools_count > 0 && (
                  <span className="ml-1 font-mono text-[11.5px] text-blue-600 dark:text-blue-400 font-semibold">
                    {(
                      (toolFunnel.used_tools_count /
                        Math.max(toolFunnel.declared_tools_count, toolFunnel.used_tools_count)) *
                      100
                    ).toFixed(0)}
                    %
                  </span>
                )}
              </div>
              <div className="font-mono text-[11px] text-[var(--pt-text-muted)] tabular-nums">
                {t('funnelDeclared')}: {toolFunnel.declared_tools_count} · {t('funnelUnused')}:{' '}
                <strong className="text-[var(--pt-text-secondary)]">
                  {toolFunnel.unused_tools.length}
                </strong>
              </div>
            </div>

            {/* KPI 3: Total Tool Duration */}
            <div className="surface-card p-3.5 space-y-1.5">
              <div className="flex items-center justify-between text-[11.5px] font-semibold text-[var(--pt-text-muted)]">
                <span className="inline-flex items-center gap-1.5">
                  <span>{t('funnelKpiToolDuration')}</span>
                  {toolFunnel.has_estimated_duration && (
                    <span
                      title={t('estimatedHint')}
                      className="px-1 py-0 rounded bg-slate-500/12 text-[var(--pt-text-muted)] text-[9.5px] font-sans font-medium"
                    >
                      {t('estimatedBadge')}
                    </span>
                  )}
                </span>
                <Clock className="w-3.5 h-3.5 text-cyan-600 dark:text-cyan-400" />
              </div>
              <div
                className="flex items-baseline gap-2 tabular-nums"
                title={toolFunnel.has_estimated_duration ? t('estimatedHint') : undefined}
              >
                <span className="font-mono text-[22px] font-bold text-[var(--pt-text)] leading-none">
                  {toolFunnel.has_estimated_duration && toolFunnel.total_duration_ms > 0 ? '~' : ''}
                  {formatDuration(toolFunnel.total_duration_ms)}
                </span>
              </div>
              <div className="font-mono text-[11px] text-[var(--pt-text-muted)] tabular-nums">
                {toolFunnel.total_cold_start_ms > 0 ? (
                  <span className="text-cyan-600 dark:text-cyan-400">
                    {t('coldStart')}: {formatDuration(toolFunnel.total_cold_start_ms)}
                  </span>
                ) : (
                  <span>
                    {t('funnelColAvgTime')}:{' '}
                    {toolFunnel.total_calls > 0
                      ? formatDuration(toolFunnel.total_duration_ms / toolFunnel.total_calls)
                      : '—'}
                  </span>
                )}
              </div>
            </div>

            {/* KPI 4: NetDock Audit */}
            <div className="surface-card p-3.5 space-y-1.5">
              <div className="flex items-center justify-between text-[11.5px] font-semibold text-[var(--pt-text-muted)]">
                <span>{t('funnelKpiNetDock')}</span>
                <Shield className="w-3.5 h-3.5 text-emerald-600 dark:text-emerald-400" />
              </div>
              <div className="flex items-baseline gap-2 tabular-nums">
                <span className="font-mono text-[22px] font-bold text-[var(--pt-text)] leading-none">
                  {netFunnel.total_requests}
                </span>
                {netFunnel.total_requests > 0 && (
                  <span className="font-mono text-[11.5px] font-semibold text-emerald-600 dark:text-emerald-400">
                    {t('netAllowed')} {netFunnel.allow_rate_pct.toFixed(1)}%
                  </span>
                )}
              </div>
              <div className="flex flex-wrap items-center gap-2 font-mono text-[11px] text-[var(--pt-text-muted)] tabular-nums">
                <span
                  className={
                    netFunnel.blocked > 0 ? 'text-rose-600 dark:text-rose-400 font-medium' : ''
                  }
                >
                  {t('netBlocked')}: {netFunnel.blocked}
                </span>
                <span>·</span>
                <span className="text-cyan-600 dark:text-cyan-400">
                  {t('netCacheHits')}: {netFunnel.cache_hit_rate_pct.toFixed(1)}%
                </span>
              </div>
            </div>
          </div>

          {/* 3. Tool Execution Funnel Section */}
          <div className="surface-card overflow-hidden">
            <div className="px-4 py-2.5 border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)] flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Wrench className="w-4 h-4 text-blue-600 dark:text-blue-400" />
                <h3 className="m-0 text-[13.5px] font-bold text-[var(--pt-text)]">
                  {t('funnelToolSectionTitle')}
                </h3>
                {toolFunnel.self_healed_calls > 0 && (
                  <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full border border-emerald-500/35 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300 font-mono text-[10.5px] font-semibold">
                    <Sparkles className="w-3 h-3" />
                    {t('selfHealed')}: {toolFunnel.self_healed_calls}
                  </span>
                )}
              </div>
              <span className="font-mono text-[11px] text-[var(--pt-text-muted)] tabular-nums">
                {toolFunnel.tools.length} tools · {toolFunnel.total_calls} calls
              </span>
            </div>

            {toolFunnel.total_calls === 0 && toolFunnel.unused_tools.length === 0 ? (
              <div className="p-6 text-center text-[12.5px] text-[var(--pt-text-muted)]">
                {t('funnelNoToolCalls')}
              </div>
            ) : (
              <div className="p-4 space-y-4">
                {/* Visual Horizontal Funnel Progress Bar */}
                <div className="grid grid-cols-1 lg:grid-cols-[auto_1fr] gap-3 items-center p-3 rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)]">
                  {/* Funnel Stage Pills */}
                  <div className="flex flex-wrap items-center gap-1.5 text-[11.5px] font-mono tabular-nums">
                    <span className="px-2 py-0.5 rounded bg-[var(--pt-surface)] border border-[var(--pt-border)] text-[var(--pt-text-secondary)]">
                      {t('funnelDeclared')}{' '}
                      <strong className="text-[var(--pt-text)]">
                        {toolFunnel.declared_tools_count}
                      </strong>
                    </span>
                    <span className="text-[var(--pt-text-muted)]">→</span>
                    <span className="px-2 py-0.5 rounded bg-blue-500/10 border border-blue-500/30 text-blue-700 dark:text-blue-300">
                      {t('funnelUsed')} <strong>{toolFunnel.used_tools_count}</strong>
                    </span>
                    <span className="text-[var(--pt-text-muted)]">→</span>
                    <span className="px-2 py-0.5 rounded bg-[var(--pt-surface)] border border-[var(--pt-border)] text-[var(--pt-text)]">
                      {t('funnelTotalCallsStage')} <strong>{toolFunnel.total_calls}</strong>
                    </span>
                  </div>

                  {/* Stacked Succeeded / Error / Timeout Bar */}
                  <div className="space-y-1.5 min-w-[200px]">
                    <div className="h-3 w-full rounded-full overflow-hidden bg-[var(--pt-surface-3)] flex">
                      {toolFunnel.total_calls > 0 && (
                        <>
                          <div
                            style={{
                              width: `${(toolFunnel.succeeded_calls / toolFunnel.total_calls) * 100}%`,
                            }}
                            className="bg-emerald-500 h-full transition-all"
                            title={`${t('funnelSucceeded')}: ${toolFunnel.succeeded_calls}`}
                          />
                          <div
                            style={{
                              width: `${
                                (Math.max(0, toolFunnel.error_calls - toolFunnel.timeout_calls) /
                                  toolFunnel.total_calls) *
                                100
                              }%`,
                            }}
                            className="bg-rose-500 h-full transition-all"
                            title={`${t('funnelErrors')}: ${toolFunnel.error_calls}`}
                          />
                          {toolFunnel.timeout_calls > 0 && (
                            <div
                              style={{
                                width: `${(toolFunnel.timeout_calls / toolFunnel.total_calls) * 100}%`,
                              }}
                              className="bg-amber-500 h-full transition-all"
                              title={`${t('funnelTimeouts')}: ${toolFunnel.timeout_calls}`}
                            />
                          )}
                        </>
                      )}
                    </div>
                    <div className="flex flex-wrap items-center gap-3 text-[11px] font-mono tabular-nums text-[var(--pt-text-muted)]">
                      <span className="inline-flex items-center gap-1 text-emerald-700 dark:text-emerald-300">
                        <CheckCircle2 className="w-3 h-3" />
                        {t('funnelSucceeded')} {toolFunnel.succeeded_calls} (
                        {successRatePct.toFixed(1)}%)
                      </span>
                      <span className="inline-flex items-center gap-1 text-rose-700 dark:text-rose-300">
                        <XCircle className="w-3 h-3" />
                        {t('funnelErrors')} {toolFunnel.error_calls} (
                        {toolFunnel.error_rate_pct.toFixed(1)}%)
                      </span>
                      {toolFunnel.timeout_calls > 0 && (
                        <span className="inline-flex items-center gap-1 text-amber-700 dark:text-amber-300">
                          {t('funnelTimeouts')} {toolFunnel.timeout_calls} (
                          {toolFunnel.timeout_rate_pct.toFixed(1)}%)
                        </span>
                      )}
                    </div>
                  </div>
                </div>

                {/* Top 10 Horizontal Stacked BarChart */}
                {topToolsChartData.length > 0 && (
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between text-[11.5px]">
                      <span className="font-semibold text-[var(--pt-text-secondary)]">
                        {t('funnelTopToolsChart')}
                      </span>
                      <div className="flex items-center gap-3 text-[11px] text-[var(--pt-text-muted)]">
                        <span className="inline-flex items-center gap-1">
                          <span className="w-2.5 h-2.5 rounded-xs bg-blue-500 inline-block" />
                          {t('funnelSucceeded')}
                        </span>
                        <span className="inline-flex items-center gap-1">
                          <span className="w-2.5 h-2.5 rounded-xs bg-rose-500 inline-block" />
                          {t('funnelErrors')}
                        </span>
                      </div>
                    </div>
                    <div
                      style={{ height: Math.max(160, topToolsChartData.length * 28 + 30) }}
                      className="w-full"
                    >
                      <ResponsiveContainer width="100%" height="100%">
                        <BarChart
                          data={topToolsChartData}
                          layout="vertical"
                          margin={{ top: 4, right: 20, bottom: 4, left: 8 }}
                        >
                          <CartesianGrid
                            strokeDasharray="3 3"
                            horizontal={false}
                            stroke="var(--pt-border)"
                          />
                          <XAxis
                            type="number"
                            tick={{ fill: 'var(--pt-text-muted)', fontSize: 11 }}
                            stroke="var(--pt-border)"
                          />
                          <YAxis
                            type="category"
                            dataKey="name"
                            width={130}
                            tick={{ fill: 'var(--pt-text-secondary)', fontSize: 11, fontFamily: 'JetBrains Mono, monospace' }}
                            stroke="var(--pt-border)"
                          />
                          <Tooltip
                            cursor={{ fill: 'rgba(37, 99, 235, 0.06)' }}
                            contentStyle={{
                              backgroundColor: 'var(--pt-surface)',
                              border: '1px solid var(--pt-border-strong)',
                              borderRadius: '8px',
                              fontSize: '11.5px',
                              color: 'var(--pt-text)',
                            }}
                            formatter={(value: number, name: string) => [
                              value,
                              name === 'succeeded' ? t('funnelSucceeded') : t('funnelErrors'),
                            ]}
                            labelFormatter={(_label, payload) =>
                              payload?.[0]?.payload?.fullName ?? _label
                            }
                          />
                          <Bar
                            dataKey="succeeded"
                            stackId="a"
                            fill="#2563eb"
                            radius={[0, 0, 0, 0]}
                            barSize={16}
                            isAnimationActive={false}
                          />
                          <Bar
                            dataKey="errors"
                            stackId="a"
                            fill="#f43f5e"
                            radius={[0, 4, 4, 0]}
                            barSize={16}
                            isAnimationActive={false}
                          />
                        </BarChart>
                      </ResponsiveContainer>
                    </div>
                  </div>
                )}

                {/* Sortable Tool Detail Table */}
                {sortedTools.length > 0 && (
                  <div className="overflow-x-auto rounded-lg border border-[var(--pt-border)]">
                    <table className="w-full text-left border-collapse text-[12px]">
                      <thead>
                        <tr className="bg-[var(--pt-surface-2)] border-b border-[var(--pt-border)] text-[11px] text-[var(--pt-text-muted)]">
                          <FunnelSortTh
                            label={t('funnelColToolName')}
                            active={toolSort.col === 'name'}
                            onClick={() => toggleToolSort('name')}
                          />
                          <FunnelSortTh
                            label={t('funnelColCalls')}
                            active={toolSort.col === 'calls'}
                            align="right"
                            onClick={() => toggleToolSort('calls')}
                          />
                          {!isSingleTrial && (
                            <FunnelSortTh
                              label={t('funnelColCoverage')}
                              active={toolSort.col === 'coverage'}
                              align="right"
                              onClick={() => toggleToolSort('coverage')}
                            />
                          )}
                          <FunnelSortTh
                            label={t('funnelColErrorRate')}
                            active={toolSort.col === 'error_rate'}
                            align="right"
                            onClick={() => toggleToolSort('error_rate')}
                          />
                          <FunnelSortTh
                            label={t('funnelColTimeouts')}
                            active={toolSort.col === 'timeouts'}
                            align="right"
                            onClick={() => toggleToolSort('timeouts')}
                          />
                          <FunnelSortTh
                            label={t('funnelColTotalTime')}
                            active={toolSort.col === 'total_ms'}
                            align="right"
                            onClick={() => toggleToolSort('total_ms')}
                          />
                          <FunnelSortTh
                            label={t('funnelColAvgTime')}
                            active={toolSort.col === 'avg_ms'}
                            align="right"
                            onClick={() => toggleToolSort('avg_ms')}
                          />
                          <FunnelSortTh
                            label={t('funnelColP95Time')}
                            active={toolSort.col === 'p95_ms'}
                            align="right"
                            onClick={() => toggleToolSort('p95_ms')}
                          />
                          {showColdStartCol && (
                            <FunnelSortTh
                              label={t('funnelColColdStart')}
                              active={toolSort.col === 'cold_start_ms'}
                              align="right"
                              onClick={() => toggleToolSort('cold_start_ms')}
                            />
                          )}
                          <th className="px-3 py-2 font-semibold text-right">{t('colActions')}</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-[var(--pt-border)]/70">
                        {sortedTools.map((row) => (
                          <ToolFunnelTableRow
                            key={row.name}
                            row={row}
                            totalTrials={data.total_trials}
                            isSingleTrial={isSingleTrial}
                            showColdStartCol={showColdStartCol}
                            canInspectShell={hasShellBreakdown && isShellToolName(row.name)}
                            expanded={expandedTool === row.name}
                            onToggleExpand={() =>
                              setExpandedTool((cur) => (cur === row.name ? null : row.name))
                            }
                            onInspectShell={handleJumpToShellBreakdown}
                            onSearchCalls={() => handleSearchTool(row.name)}
                            onOpenTrial={onOpenTrial}
                            onJumpToMsg={onJumpToMsg}
                          />
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}

                {/* Declared but Unused Tools Pill Strip */}
                {toolFunnel.unused_tools.length > 0 && (
                  <div className="p-2.5 rounded-lg border border-amber-500/25 bg-amber-500/5 flex flex-wrap items-center gap-1.5">
                    <span className="text-[11px] font-semibold text-amber-800 dark:text-amber-300 mr-1">
                      {t('funnelUnusedToolsTitle')} ({toolFunnel.unused_tools.length}):
                    </span>
                    {toolFunnel.unused_tools.map((ut) => (
                      <span
                        key={ut.name}
                        title={`${t('funnelDeclaredInPrefix')} ${ut.declared_in_trials} ${t('funnelDeclaredInSuffix')}`}
                        className="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-amber-500/30 bg-[var(--pt-surface)] font-mono text-[11px] text-[var(--pt-text-secondary)]"
                      >
                        <span>{ut.name}</span>
                        <span className="text-[10px] text-[var(--pt-text-muted)] tabular-nums">
                          ({ut.declared_in_trials})
                        </span>
                      </span>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>

          {/* 3b. Layer 1: Shell Command Breakdown (AST) Section */}
          {hasShellBreakdown && shellFunnel && (
            <div
              ref={shellSectionRef}
              className={`surface-card overflow-hidden transition-shadow ${
                shellHighlight ? 'ring-2 ring-indigo-500/70' : ''
              }`}
            >
              <div className="px-4 py-2.5 border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)] flex flex-wrap items-center justify-between gap-2">
                <button
                  type="button"
                  onClick={() => setShellSectionOpen((o) => !o)}
                  className="flex items-center gap-2 text-left cursor-pointer"
                >
                  {shellSectionOpen ? (
                    <ChevronDown className="w-4 h-4 text-[var(--pt-text-muted)]" />
                  ) : (
                    <ChevronRight className="w-4 h-4 text-[var(--pt-text-muted)]" />
                  )}
                  <Terminal className="w-4 h-4 text-indigo-600 dark:text-indigo-400" />
                  <h3 className="m-0 text-[13.5px] font-bold text-[var(--pt-text)]">
                    {t('funnelShellSectionTitle')}
                  </h3>
                  <span className="font-mono text-[11px] text-[var(--pt-text-muted)] tabular-nums">
                    {shellFunnel.total_shell_calls} {t('funnelShellMetaCalls')} →{' '}
                    <strong className="text-[var(--pt-text-secondary)]">
                      {shellFunnel.total_subcommands}
                    </strong>{' '}
                    {t('funnelShellMetaSubcmds')} · {shellFunnel.unique_domain_commands}{' '}
                    {t('funnelShellMetaDomain')}
                  </span>
                </button>

                {/* Glue folding toggle switch */}
                <label className="inline-flex items-center gap-2 text-[11.5px] text-[var(--pt-text-secondary)] select-none cursor-pointer">
                  <input
                    type="checkbox"
                    checked={hideGlueCmds}
                    onChange={(e) => setHideGlueCmds(e.target.checked)}
                    className="rounded border-[var(--pt-border)] accent-indigo-600 cursor-pointer"
                  />
                  <span>{t('funnelShellHideGlue')}</span>
                  {glueHiddenStats.cmds > 0 && (
                    <span className="px-1.5 py-0 rounded-full border border-[var(--pt-border)] bg-[var(--pt-surface)] font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums">
                      {hideGlueCmds
                        ? `${t('funnelShellHiddenBadge')} ${glueHiddenStats.cmds} (${glueHiddenStats.occs})`
                        : `${glueHiddenStats.cmds} (${glueHiddenStats.occs})`}
                    </span>
                  )}
                </label>
              </div>

              {shellSectionOpen && (
                <div className="p-4 space-y-4">
                  {visibleShellCmds.length === 0 ? (
                    <div className="p-4 text-center text-[12px] text-[var(--pt-text-muted)]">
                      {t('funnelShellAllHiddenHint')}
                    </div>
                  ) : (
                    <>
                      {/* Compact Top 10 Horizontal BarChart */}
                      {topShellChartData.length > 0 && (
                        <div className="space-y-1.5">
                          <div className="flex items-center justify-between text-[11.5px]">
                            <span className="font-semibold text-[var(--pt-text-secondary)]">
                              {t('funnelShellChartTitle')}
                            </span>
                          </div>
                          <div
                            style={{ height: Math.max(140, topShellChartData.length * 26 + 26) }}
                            className="w-full"
                          >
                            <ResponsiveContainer width="100%" height="100%">
                              <BarChart
                                data={topShellChartData}
                                layout="vertical"
                                margin={{ top: 4, right: 20, bottom: 4, left: 8 }}
                              >
                                <CartesianGrid
                                  strokeDasharray="3 3"
                                  horizontal={false}
                                  stroke="var(--pt-border)"
                                />
                                <XAxis
                                  type="number"
                                  tick={{ fill: 'var(--pt-text-muted)', fontSize: 11 }}
                                  stroke="var(--pt-border)"
                                />
                                <YAxis
                                  type="category"
                                  dataKey="name"
                                  width={140}
                                  tick={{
                                    fill: 'var(--pt-text-secondary)',
                                    fontSize: 11,
                                    fontFamily: 'JetBrains Mono, monospace',
                                  }}
                                  stroke="var(--pt-border)"
                                />
                                <Tooltip
                                  cursor={{ fill: 'rgba(99, 102, 241, 0.08)' }}
                                  contentStyle={{
                                    backgroundColor: 'var(--pt-surface)',
                                    border: '1px solid var(--pt-border-strong)',
                                    borderRadius: '8px',
                                    fontSize: '11.5px',
                                    color: 'var(--pt-text)',
                                  }}
                                  formatter={(value: number) => [value, t('funnelShellColOccurrences')]}
                                  labelFormatter={(_label, payload) =>
                                    payload?.[0]?.payload?.fullName ?? _label
                                  }
                                />
                                <Bar
                                  dataKey="occurrences"
                                  fill="#6366f1"
                                  radius={[0, 4, 4, 0]}
                                  barSize={15}
                                  isAnimationActive={false}
                                />
                              </BarChart>
                            </ResponsiveContainer>
                          </div>
                        </div>
                      )}

                      {/* Sortable Shell AST Command Table */}
                      <div className="overflow-x-auto rounded-lg border border-[var(--pt-border)]">
                        <table className="w-full text-left border-collapse text-[12px]">
                          <thead>
                            <tr className="bg-[var(--pt-surface-2)] border-b border-[var(--pt-border)] text-[11px] text-[var(--pt-text-muted)]">
                              <FunnelSortTh
                                label={t('funnelShellColCommand')}
                                active={shellSort.col === 'command'}
                                onClick={() => toggleShellSort('command')}
                              />
                              <FunnelSortTh
                                label={t('funnelShellColOccurrences')}
                                active={shellSort.col === 'occurrences'}
                                align="right"
                                onClick={() => toggleShellSort('occurrences')}
                              />
                              <FunnelSortTh
                                label={t('funnelShellColShellCalls')}
                                active={shellSort.col === 'shell_calls'}
                                align="right"
                                onClick={() => toggleShellSort('shell_calls')}
                              />
                              <th
                                className="px-3 py-2 font-semibold text-right"
                                title={t('funnelShellOuterErrHint')}
                              >
                                <button
                                  type="button"
                                  onClick={() => toggleShellSort('error_rate')}
                                  className={`inline-flex items-center gap-1 hover:text-[var(--pt-text)] transition cursor-pointer ${
                                    shellSort.col === 'error_rate'
                                      ? 'text-blue-600 dark:text-blue-400'
                                      : ''
                                  }`}
                                >
                                  <span>{t('funnelShellColOuterErrRate')}</span>
                                  <Info className="w-3 h-3 opacity-75" />
                                  <ArrowUpDown className="w-3 h-3 opacity-70" />
                                </button>
                              </th>
                              {!isSingleTrial && (
                                <FunnelSortTh
                                  label={t('funnelColCoverage')}
                                  active={shellSort.col === 'coverage'}
                                  align="right"
                                  onClick={() => toggleShellSort('coverage')}
                                />
                              )}
                              <th className="px-3 py-2 font-semibold text-right">
                                {t('colActions')}
                              </th>
                            </tr>
                          </thead>
                          <tbody className="divide-y divide-[var(--pt-border)]/70">
                            {visibleShellCmds.map((row) => (
                              <ShellCmdTableRow
                                key={row.command}
                                row={row}
                                totalTrials={data.total_trials}
                                isSingleTrial={isSingleTrial}
                                expanded={expandedShellCmd === row.command}
                                onToggleExpand={() =>
                                  setExpandedShellCmd((cur) =>
                                    cur === row.command ? null : row.command
                                  )
                                }
                                onSearchCmd={() => handleSearchShellCmd(row.command)}
                                onOpenTrial={onOpenTrial}
                                onJumpToMsg={onJumpToMsg}
                              />
                            ))}
                          </tbody>
                        </table>
                      </div>
                    </>
                  )}
                </div>
              )}
            </div>
          )}

          {/* 3c. Layer 2: ToolDock Runtime Execution Telemetry (On-Demand — only when real tool_trace.jsonl spans exist) */}
          {hasToolDockRuntime && toolDockFunnel && (
            <div className="surface-card overflow-hidden border-cyan-500/30">
              <div className="px-4 py-2.5 border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)] flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <Cpu className="w-4 h-4 text-cyan-600 dark:text-cyan-400" />
                  <h3 className="m-0 text-[13.5px] font-bold text-[var(--pt-text)]">
                    {t('funnelTdSectionTitle')}
                  </h3>
                  <span className="px-2 py-0.5 rounded-full border border-cyan-500/35 bg-cyan-500/10 text-cyan-700 dark:text-cyan-300 font-mono text-[10.5px] font-semibold">
                    {t('funnelTdSourceBadge')}
                  </span>
                  {toolDockFunnel.self_healed_executions > 0 && (
                    <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full border border-emerald-500/35 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300 font-mono text-[10.5px] font-semibold">
                      <Sparkles className="w-3 h-3" />
                      {t('selfHealed')}: {toolDockFunnel.self_healed_executions}
                    </span>
                  )}
                </div>
                <span className="font-mono text-[11px] text-[var(--pt-text-muted)] tabular-nums">
                  {toolDockFunnel.unique_pods > 0 ? `${toolDockFunnel.unique_pods} pods · ` : ''}
                  {toolDockFunnel.unique_commands} cmds · {toolDockFunnel.total_executions} execs
                </span>
              </div>

              <div className="p-4 space-y-4">
                {/* Runtime KPI Strip */}
                <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-5 gap-2.5">
                  <div className="p-2.5 rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)]">
                    <div className="text-[10.5px] font-semibold text-[var(--pt-text-muted)]">
                      {t('funnelTdKpiExecs')}
                    </div>
                    <div className="mt-1 font-mono text-[17px] font-bold text-[var(--pt-text)] tabular-nums">
                      {toolDockFunnel.total_executions}
                    </div>
                    <div className="font-mono text-[10.5px] text-emerald-600 dark:text-emerald-400 tabular-nums">
                      {t('funnelSucceeded')} {toolDockFunnel.succeeded_executions}
                    </div>
                  </div>

                  <div className="p-2.5 rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)]">
                    <div className="text-[10.5px] font-semibold text-[var(--pt-text-muted)]">
                      {t('funnelTdKpiErrRate')}
                    </div>
                    <div
                      className={`mt-1 font-mono text-[17px] font-bold tabular-nums ${
                        toolDockFunnel.error_executions > 0
                          ? 'text-rose-600 dark:text-rose-400'
                          : 'text-[var(--pt-text)]'
                      }`}
                    >
                      {toolDockFunnel.error_rate_pct.toFixed(1)}%
                    </div>
                    <div className="font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums">
                      {t('funnelErrors')}: {toolDockFunnel.error_executions}
                    </div>
                  </div>

                  <div className="p-2.5 rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)]">
                    <div className="text-[10.5px] font-semibold text-[var(--pt-text-muted)]">
                      {t('funnelTdKpiTimeoutRate')}
                    </div>
                    <div
                      className={`mt-1 font-mono text-[17px] font-bold tabular-nums ${
                        toolDockFunnel.timeout_executions > 0
                          ? 'text-amber-600 dark:text-amber-400'
                          : 'text-[var(--pt-text)]'
                      }`}
                    >
                      {toolDockFunnel.timeout_rate_pct.toFixed(1)}%
                    </div>
                    <div className="font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums">
                      {t('funnelTimeouts')}: {toolDockFunnel.timeout_executions}
                    </div>
                  </div>

                  <div className="p-2.5 rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)]">
                    <div className="text-[10.5px] font-semibold text-[var(--pt-text-muted)]">
                      {t('funnelTdKpiLatency')}
                    </div>
                    <div className="mt-1 font-mono text-[17px] font-bold text-[var(--pt-text)] tabular-nums">
                      {formatDuration(toolDockFunnel.total_duration_ms)}
                    </div>
                    <div className="font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums">
                      {t('funnelColAvgTime')}:{' '}
                      {toolDockFunnel.total_executions > 0
                        ? formatDuration(
                            toolDockFunnel.total_duration_ms / toolDockFunnel.total_executions
                          )
                        : '—'}
                    </div>
                  </div>

                  <div className="p-2.5 rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)]">
                    <div className="text-[10.5px] font-semibold text-[var(--pt-text-muted)]">
                      {t('funnelTdKpiColdStart')}
                    </div>
                    <div className="mt-1 font-mono text-[17px] font-bold text-cyan-600 dark:text-cyan-400 tabular-nums">
                      {toolDockFunnel.total_cold_start_ms > 0
                        ? formatDuration(toolDockFunnel.total_cold_start_ms)
                        : '0ms'}
                    </div>
                    <div className="font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums">
                      {toolDockFunnel.unique_pods > 0 ? `${toolDockFunnel.unique_pods} pods` : '—'}
                    </div>
                  </div>
                </div>

                {/* Pod Distribution Filter Pills */}
                {toolDockFunnel.pods.length > 0 && (
                  <div className="space-y-1.5">
                    <div className="text-[11px] font-semibold text-[var(--pt-text-muted)]">
                      {t('funnelTdPodsTitle')}
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      <button
                        type="button"
                        onClick={() => setSelectedPod('')}
                        className={`px-2.5 py-1 rounded-md border text-[11.5px] font-medium transition cursor-pointer ${
                          selectedPod === ''
                            ? 'border-cyan-600 bg-cyan-600 text-white'
                            : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:border-cyan-500/50'
                        }`}
                      >
                        {t('funnelTdAllPods')} ({toolDockFunnel.total_executions})
                      </button>
                      {toolDockFunnel.pods.map((pod) => {
                        const active = selectedPod === pod.pod;
                        return (
                          <button
                            key={pod.pod}
                            type="button"
                            onClick={() =>
                              setSelectedPod((cur) => (cur === pod.pod ? '' : pod.pod))
                            }
                            className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md border font-mono text-[11px] tabular-nums transition cursor-pointer ${
                              active
                                ? 'border-cyan-600 bg-cyan-600 text-white'
                                : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:border-cyan-500/50'
                            }`}
                            title={
                              pod.top_commands.length > 0
                                ? `Top: ${pod.top_commands.join(', ')}`
                                : undefined
                            }
                          >
                            <span className="font-bold">{pod.pod}</span>
                            <span className={active ? 'opacity-90' : 'text-[var(--pt-text-muted)]'}>
                              ×{pod.executions}
                            </span>
                            {pod.errors > 0 && (
                              <span
                                className={
                                  active
                                    ? 'text-rose-200 font-semibold'
                                    : 'text-rose-600 dark:text-rose-400 font-semibold'
                                }
                              >
                                {pod.errors} err
                              </span>
                            )}
                            <span className={active ? 'opacity-85' : 'text-[var(--pt-text-muted)]'}>
                              P95 {formatDuration(pod.p95_ms)}
                            </span>
                            {pod.cold_start_ms > 0 && (
                              <span
                                className={
                                  active
                                    ? 'text-cyan-100'
                                    : 'text-cyan-600 dark:text-cyan-400'
                                }
                              >
                                +{formatDuration(pod.cold_start_ms)}
                              </span>
                            )}
                          </button>
                        );
                      })}
                    </div>
                  </div>
                )}

                {/* Per-Command Runtime Telemetry Table */}
                {visibleTdCmds.length > 0 && (
                  <div className="overflow-x-auto rounded-lg border border-[var(--pt-border)]">
                    <table className="w-full text-left border-collapse text-[12px]">
                      <thead>
                        <tr className="bg-[var(--pt-surface-2)] border-b border-[var(--pt-border)] text-[11px] text-[var(--pt-text-muted)]">
                          <FunnelSortTh
                            label={t('funnelTdColCmd')}
                            active={tdSort.col === 'name'}
                            onClick={() => toggleTdSort('name')}
                          />
                          <FunnelSortTh
                            label={t('funnelTdColExecs')}
                            active={tdSort.col === 'executions'}
                            align="right"
                            onClick={() => toggleTdSort('executions')}
                          />
                          {!isSingleTrial && (
                            <FunnelSortTh
                              label={t('funnelColCoverage')}
                              active={tdSort.col === 'coverage'}
                              align="right"
                              onClick={() => toggleTdSort('coverage')}
                            />
                          )}
                          <FunnelSortTh
                            label={t('funnelTdColErrRate')}
                            active={tdSort.col === 'error_rate'}
                            align="right"
                            onClick={() => toggleTdSort('error_rate')}
                          />
                          <FunnelSortTh
                            label={t('funnelColTimeouts')}
                            active={tdSort.col === 'timeouts'}
                            align="right"
                            onClick={() => toggleTdSort('timeouts')}
                          />
                          <FunnelSortTh
                            label={t('funnelColTotalTime')}
                            active={tdSort.col === 'total_ms'}
                            align="right"
                            onClick={() => toggleTdSort('total_ms')}
                          />
                          <FunnelSortTh
                            label={t('funnelColAvgTime')}
                            active={tdSort.col === 'avg_ms'}
                            align="right"
                            onClick={() => toggleTdSort('avg_ms')}
                          />
                          <FunnelSortTh
                            label={t('funnelColP95Time')}
                            active={tdSort.col === 'p95_ms'}
                            align="right"
                            onClick={() => toggleTdSort('p95_ms')}
                          />
                          {showTdColdStartCol && (
                            <FunnelSortTh
                              label={t('funnelColColdStart')}
                              active={tdSort.col === 'cold_start_ms'}
                              align="right"
                              onClick={() => toggleTdSort('cold_start_ms')}
                            />
                          )}
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-[var(--pt-border)]/70">
                        {visibleTdCmds.map((row) => (
                          <ToolDockCmdTableRow
                            key={row.name}
                            row={row}
                            totalTrials={data.total_trials}
                            isSingleTrial={isSingleTrial}
                            showColdStartCol={showTdColdStartCol}
                            expanded={expandedTdCmd === row.name}
                            onToggleExpand={() =>
                              setExpandedTdCmd((cur) => (cur === row.name ? null : row.name))
                            }
                            onOpenTrial={onOpenTrial}
                            onJumpToMsg={onJumpToMsg}
                          />
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </div>
            </div>
          )}

          {/* 4. NetDock Audit Funnel Section */}
          <div className="surface-card overflow-hidden">
            <div className="px-4 py-2.5 border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)] flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Globe className="w-4 h-4 text-emerald-600 dark:text-emerald-400" />
                <h3 className="m-0 text-[13.5px] font-bold text-[var(--pt-text)]">
                  {t('funnelNetSectionTitle')}
                </h3>
              </div>
              {netFunnel.total_requests > 0 && (
                <div className="flex flex-wrap items-center gap-3 font-mono text-[11px] text-[var(--pt-text-muted)] tabular-nums">
                  <span>
                    {t('funnelNetTrialsWithNet')}:{' '}
                    <strong className="text-[var(--pt-text)]">{netFunnel.trials_with_net}</strong>
                  </span>
                  <span>
                    {t('funnelNetUniqueDomains')}:{' '}
                    <strong className="text-[var(--pt-text)]">{netFunnel.unique_domains}</strong>
                  </span>
                  {netFunnel.total_bytes > 0 && (
                    <span>
                      {t('funnelNetTotalTraffic')}:{' '}
                      <strong className="text-[var(--pt-text)]">
                        {formatBytes(netFunnel.total_bytes)}
                      </strong>
                    </span>
                  )}
                </div>
              )}
            </div>

            {netFunnel.total_requests === 0 ? (
              <div className="px-4 py-5 text-center text-[12px] text-[var(--pt-text-muted)]">
                {t('funnelNetEmpty')}
              </div>
            ) : (
              <div className="p-4 space-y-4">
                {/* Visual Horizontal Stacked Bar (Direct Allowed / Cache Hit / Blocked) + Action Pills */}
                <div className="p-3 rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)] space-y-2.5">
                  {(() => {
                    const cachePart = Math.min(netFunnel.cache_hits, netFunnel.allowed);
                    const directAllowed = Math.max(0, netFunnel.allowed - cachePart);
                    const total = Math.max(1, netFunnel.total_requests);
                    return (
                      <div className="h-3 w-full rounded-full overflow-hidden bg-[var(--pt-surface-3)] flex">
                        {directAllowed > 0 && (
                          <div
                            style={{ width: `${(directAllowed / total) * 100}%` }}
                            className="bg-emerald-500 h-full"
                            title={`${t('netAllowed')}: ${directAllowed}`}
                          />
                        )}
                        {cachePart > 0 && (
                          <div
                            style={{ width: `${(cachePart / total) * 100}%` }}
                            className="bg-cyan-500 h-full"
                            title={`${t('netCacheHits')}: ${cachePart}`}
                          />
                        )}
                        {netFunnel.blocked > 0 && (
                          <div
                            style={{ width: `${(netFunnel.blocked / total) * 100}%` }}
                            className="bg-rose-500 h-full"
                            title={`${t('netBlocked')}: ${netFunnel.blocked}`}
                          />
                        )}
                      </div>
                    );
                  })()}

                  {/* Action breakdown pills */}
                  <div className="flex flex-wrap items-center gap-1.5">
                    {netFunnel.actions.map((act) => (
                      <span
                        key={act.action}
                        className={`inline-flex items-center gap-1 px-2 py-0.5 rounded border font-mono text-[11px] tabular-nums ${actionBadgeTone(
                          act.action,
                          act.is_blocked
                        )}`}
                      >
                        <span className="font-semibold">{act.action}</span>
                        <span>{act.count}</span>
                        <span className="opacity-75">({act.pct.toFixed(1)}%)</span>
                      </span>
                    ))}
                  </div>
                </div>

                {/* Domain Filter Bar */}
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="inline-flex items-center rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] p-0.5 text-[11.5px]">
                    <button
                      type="button"
                      onClick={() => setDomainFilter('all')}
                      className={`px-2.5 py-0.5 rounded font-medium transition cursor-pointer ${
                        domainFilter === 'all'
                          ? 'bg-blue-600 text-white'
                          : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
                      }`}
                    >
                      {t('funnelNetAllDomains')} ({netFunnel.domains.length})
                    </button>
                    <button
                      type="button"
                      onClick={() => setDomainFilter('blocked')}
                      className={`inline-flex items-center gap-1 px-2.5 py-0.5 rounded font-medium transition cursor-pointer ${
                        domainFilter === 'blocked'
                          ? 'bg-rose-600 text-white'
                          : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
                      }`}
                    >
                      <Ban className="w-3 h-3" />
                      {t('funnelNetBlockedOnly')} (
                      {netFunnel.domains.filter((d) => d.blocked > 0).length})
                    </button>
                  </div>
                </div>

                {/* Sortable Domain Table */}
                <div className="overflow-x-auto rounded-lg border border-[var(--pt-border)]">
                  <table className="w-full text-left border-collapse text-[12px]">
                    <thead>
                      <tr className="bg-[var(--pt-surface-2)] border-b border-[var(--pt-border)] text-[11px] text-[var(--pt-text-muted)]">
                        <FunnelSortTh
                          label={t('funnelColDomain')}
                          active={domainSort.col === 'domain'}
                          onClick={() => toggleDomainSort('domain')}
                        />
                        <FunnelSortTh
                          label={t('funnelColRequests')}
                          active={domainSort.col === 'requests'}
                          align="right"
                          onClick={() => toggleDomainSort('requests')}
                        />
                        <FunnelSortTh
                          label={t('funnelColAllowed')}
                          active={domainSort.col === 'allowed'}
                          align="right"
                          onClick={() => toggleDomainSort('allowed')}
                        />
                        <FunnelSortTh
                          label={t('funnelColBlocked')}
                          active={domainSort.col === 'blocked'}
                          align="right"
                          onClick={() => toggleDomainSort('blocked')}
                        />
                        <FunnelSortTh
                          label={t('funnelColCacheHits')}
                          active={domainSort.col === 'cache_hits'}
                          align="right"
                          onClick={() => toggleDomainSort('cache_hits')}
                        />
                        {!isSingleTrial && (
                          <FunnelSortTh
                            label={t('funnelColTrials')}
                            active={domainSort.col === 'trials'}
                            align="right"
                            onClick={() => toggleDomainSort('trials')}
                          />
                        )}
                        <FunnelSortTh
                          label={t('funnelColAvgLatency')}
                          active={domainSort.col === 'avg_duration_ms'}
                          align="right"
                          onClick={() => toggleDomainSort('avg_duration_ms')}
                        />
                        <FunnelSortTh
                          label={t('funnelColTraffic')}
                          active={domainSort.col === 'total_bytes'}
                          align="right"
                          onClick={() => toggleDomainSort('total_bytes')}
                        />
                        <th className="px-3 py-2 font-semibold">{t('funnelColNetActions')}</th>
                        <th className="px-3 py-2 font-semibold text-right">{t('colActions')}</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[var(--pt-border)]/70">
                      {visibleDomains.map((dom) => (
                        <NetDomainTableRow
                          key={dom.domain}
                          row={dom}
                          isSingleTrial={isSingleTrial}
                          expanded={expandedDomain === dom.domain}
                          onToggleExpand={() =>
                            setExpandedDomain((cur) => (cur === dom.domain ? null : dom.domain))
                          }
                          onSearchDomain={() => handleSearchDomain(dom.domain)}
                          onOpenTrial={onOpenTrial}
                          onJumpToMsg={onJumpToMsg}
                        />
                      ))}
                    </tbody>
                  </table>
                </div>
              </div>
            )}
          </div>

          {/* 5. Breakdown By Axis Table (by_group — multi-trial mode only) */}
          {!isSingleTrial && data.by_group.length > 0 && (
            <div className="surface-card overflow-hidden">
              <div className="px-4 py-2.5 border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)] flex items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <Layers className="w-4 h-4 text-violet-600 dark:text-violet-400" />
                  <h3 className="m-0 text-[13.5px] font-bold text-[var(--pt-text)]">
                    {t('funnelGroupSectionTitle')}
                  </h3>
                  {effectiveGroupBy && (
                    <span className="px-2 py-0.5 rounded bg-[var(--pt-surface)] border border-[var(--pt-border)] font-mono text-[11px] text-[var(--pt-text-secondary)]">
                      {effectiveGroupBy}
                    </span>
                  )}
                </div>
                <span className="font-mono text-[11px] text-[var(--pt-text-muted)] tabular-nums">
                  {data.by_group.length} {t('groupBadgeSuffix') || 'groups'}
                </span>
              </div>

              <div className="overflow-x-auto">
                <table className="w-full text-left border-collapse text-[12px]">
                  <thead>
                    <tr className="bg-[var(--pt-surface-2)] border-b border-[var(--pt-border)] text-[11px] text-[var(--pt-text-muted)]">
                      <th className="px-3 py-2 font-semibold">{t('funnelColGroup')}</th>
                      <th className="px-3 py-2 font-semibold text-right">{t('funnelColTrials')}</th>
                      <th className="px-3 py-2 font-semibold text-right">
                        {t('funnelColAvgToolCalls')}
                      </th>
                      <th className="px-3 py-2 font-semibold text-right">
                        {t('funnelColToolErrRate')}
                      </th>
                      <th className="px-3 py-2 font-semibold text-right">
                        {t('funnelColAvgToolTime')}
                      </th>
                      <th className="px-3 py-2 font-semibold text-right">
                        {t('funnelColAvgNetReqs')}
                      </th>
                      <th className="px-3 py-2 font-semibold text-right">
                        {t('funnelColNetBlockRate')}
                      </th>
                      <th className="px-3 py-2 font-semibold text-right">
                        {t('funnelColNetCacheHit')}
                      </th>
                      <th className="px-3 py-2 font-semibold">{t('funnelColTopTools')}</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-[var(--pt-border)]/70">
                    {data.by_group.map((grp) => (
                      <tr
                        key={grp.label}
                        className="hover:bg-[var(--pt-surface-2)]/70 transition"
                      >
                        <td className="px-3 py-2 font-mono font-semibold text-[var(--pt-text)]">
                          {grp.label}
                        </td>
                        <td className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text-secondary)]">
                          {grp.trials}
                        </td>
                        <td className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text)]">
                          {grp.avg_tool_calls.toFixed(1)}
                          <span className="text-[10.5px] text-[var(--pt-text-muted)] ml-1">
                            ({grp.total_tool_calls})
                          </span>
                        </td>
                        <td
                          className={`px-3 py-2 font-mono text-right tabular-nums ${
                            grp.tool_error_rate_pct > 15
                              ? 'text-rose-600 dark:text-rose-400 font-semibold'
                              : grp.tool_errors > 0
                                ? 'text-amber-700 dark:text-amber-300'
                                : 'text-[var(--pt-text-muted)]'
                          }`}
                        >
                          {grp.tool_error_rate_pct.toFixed(1)}%
                        </td>
                        <td
                          className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text-secondary)]"
                          title={grp.has_estimated_tool_ms ? t('estimatedHint') : undefined}
                        >
                          <span className="inline-flex items-center justify-end gap-1">
                            <span>
                              {grp.has_estimated_tool_ms && grp.avg_tool_ms > 0 ? '~' : ''}
                              {grp.avg_tool_ms > 0 ? formatDuration(grp.avg_tool_ms) : '—'}
                            </span>
                            {grp.has_estimated_tool_ms && (
                              <span className="px-1 py-0 rounded bg-slate-500/12 text-[var(--pt-text-muted)] text-[9px] font-sans font-medium">
                                {t('estimatedBadge')}
                              </span>
                            )}
                          </span>
                        </td>
                        <td className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text-secondary)]">
                          {grp.net_requests > 0 ? grp.avg_net_requests.toFixed(1) : '—'}
                        </td>
                        <td
                          className={`px-3 py-2 font-mono text-right tabular-nums ${
                            grp.net_blocked > 0
                              ? 'text-rose-600 dark:text-rose-400 font-medium'
                              : 'text-[var(--pt-text-muted)]'
                          }`}
                        >
                          {grp.net_requests > 0 ? `${grp.net_block_rate_pct.toFixed(1)}%` : '—'}
                        </td>
                        <td className="px-3 py-2 font-mono text-right tabular-nums text-cyan-700 dark:text-cyan-300">
                          {grp.net_requests > 0 ? `${grp.net_cache_hit_pct.toFixed(1)}%` : '—'}
                        </td>
                        <td className="px-3 py-2">
                          <div className="flex flex-wrap items-center gap-1">
                            {grp.top_tools.map((tn) => (
                              <button
                                key={tn}
                                type="button"
                                onClick={() => handleSearchTool(tn)}
                                className="px-1.5 py-0 rounded bg-[var(--pt-surface-2)] border border-[var(--pt-border)] hover:border-blue-500/50 hover:text-blue-600 dark:hover:text-blue-400 font-mono text-[10.5px] text-[var(--pt-text-secondary)] transition cursor-pointer"
                              >
                                {tn}
                              </button>
                            ))}
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </>
      )}
    </div>
  );
}

// ---------------------------------------------------------------------------
// Subcomponents
// ---------------------------------------------------------------------------

function FunnelSortTh({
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
    <th className={`px-3 py-2 font-semibold ${align === 'right' ? 'text-right' : 'text-left'}`}>
      <button
        type="button"
        onClick={onClick}
        className={`inline-flex items-center gap-1 hover:text-[var(--pt-text)] transition cursor-pointer ${
          active ? 'text-blue-600 dark:text-blue-400' : ''
        }`}
      >
        <span>{label}</span>
        <ArrowUpDown className="w-3 h-3 opacity-70" />
      </button>
    </th>
  );
}

function SampleTrialsStrip({
  trials,
  onOpenTrial,
}: {
  trials: FunnelTrialRef[];
  onOpenTrial: (trialId: string) => void;
}) {
  const { t } = useI18n();
  if (!trials || trials.length === 0) return null;
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <span className="text-[11px] font-semibold text-[var(--pt-text-muted)] mr-1">
        {t('funnelSampleTrials')}:
      </span>
      {trials.map((tr) => {
        const st = getStatusClasses(tr.display_status);
        return (
          <button
            key={tr.trial_id}
            type="button"
            onClick={() => onOpenTrial(tr.trial_id)}
            className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded border border-[var(--pt-border)] bg-[var(--pt-surface)] hover:border-blue-500/60 hover:text-blue-600 dark:hover:text-blue-400 font-mono text-[11px] text-[var(--pt-text-secondary)] transition cursor-pointer"
          >
            <span className={`w-1.5 h-1.5 rounded-full ${st.dot}`} />
            <span className="max-w-[200px] truncate">{tr.name}</span>
            <span className="text-[10px] text-[var(--pt-text-muted)] tabular-nums">
              ×{tr.count}
              {tr.errors ? ` (${tr.errors} err)` : ''}
            </span>
            <ExternalLink className="w-2.5 h-2.5 opacity-70" />
          </button>
        );
      })}
    </div>
  );
}

function CallRefsPanel({
  calls,
  onJumpToMsg,
}: {
  calls: FunnelCallRef[];
  onJumpToMsg?: (msgRef: string, convId?: string) => void;
}) {
  const { t } = useI18n();
  const [onlyErrors, setOnlyErrors] = useState(false);
  const errorCount = calls.filter((c) => c.is_error).length;
  const shown = onlyErrors ? calls.filter((c) => c.is_error) : calls;

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-[11px] font-semibold text-[var(--pt-text-muted)]">
          {t('funnelCallLocations')} ({shown.length}/{calls.length})
        </span>
        {errorCount > 0 && (
          <div className="inline-flex items-center rounded border border-[var(--pt-border)] bg-[var(--pt-surface)] p-0.5 text-[10.5px]">
            <button
              type="button"
              onClick={() => setOnlyErrors(false)}
              className={`px-2 py-0.5 rounded font-medium cursor-pointer ${
                !onlyErrors
                  ? 'bg-blue-600 text-white'
                  : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
              }`}
            >
              {t('funnelAllCallsFilter')} ({calls.length})
            </button>
            <button
              type="button"
              onClick={() => setOnlyErrors(true)}
              className={`px-2 py-0.5 rounded font-medium cursor-pointer ${
                onlyErrors
                  ? 'bg-rose-600 text-white'
                  : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
              }`}
            >
              {t('funnelErrorsOnlyFilter')} ({errorCount})
            </button>
          </div>
        )}
      </div>

      <div className="max-h-56 overflow-y-auto divide-y divide-[var(--pt-border)]/60 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface)]">
        {shown.map((c, idx) => (
          <button
            key={`${c.msg_ref}-${c.seq ?? idx}-${idx}`}
            type="button"
            onClick={() => c.msg_ref && onJumpToMsg?.(c.msg_ref, c.conv_id)}
            className="w-full px-2.5 py-1.5 hover:bg-[var(--pt-surface-2)] flex items-center justify-between gap-2 text-left text-[11.5px] transition cursor-pointer"
          >
            <div className="flex items-center gap-2 min-w-0 flex-1">
              <span className="px-1.5 py-0 rounded bg-blue-600/10 text-blue-700 dark:text-blue-300 font-mono text-[10.5px] font-semibold shrink-0">
                {c.turn ? `T${c.turn} · ` : ''}
                {c.msg_ref}
              </span>
              {c.is_error ? (
                <span className="px-1.5 py-0 rounded bg-rose-500/15 text-rose-700 dark:text-rose-300 font-mono text-[10px] font-semibold shrink-0">
                  {c.exit_code !== undefined ? `exit ${c.exit_code}` : c.action || 'ERR'}
                </span>
              ) : c.action ? (
                <span
                  className={`px-1.5 py-0 rounded border font-mono text-[10px] shrink-0 ${actionBadgeTone(
                    c.action,
                    false
                  )}`}
                >
                  {c.action}
                </span>
              ) : (
                <span className="px-1.5 py-0 rounded bg-emerald-500/12 text-emerald-700 dark:text-emerald-300 font-mono text-[10px] font-semibold shrink-0">
                  OK
                </span>
              )}
              <span className="font-mono text-[11px] text-[var(--pt-text-secondary)] truncate">
                {c.preview || '—'}
              </span>
            </div>
            <div className="flex items-center gap-2 shrink-0 font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums">
              {c.duration_ms && c.duration_ms > 0 ? (
                <span>
                  {c.is_estimated ? '~' : ''}
                  {formatDuration(c.duration_ms)}
                </span>
              ) : null}
              <span className="text-blue-600 dark:text-blue-400 font-sans font-medium">
                {t('funnelJumpMsg')} →
              </span>
            </div>
          </button>
        ))}
      </div>
    </div>
  );
}

function ToolFunnelTableRow({
  row,
  totalTrials,
  isSingleTrial,
  showColdStartCol,
  canInspectShell,
  expanded,
  onToggleExpand,
  onInspectShell,
  onSearchCalls,
  onOpenTrial,
  onJumpToMsg,
}: {
  row: ToolFunnelRow;
  totalTrials: number;
  isSingleTrial: boolean;
  showColdStartCol: boolean;
  canInspectShell: boolean;
  expanded: boolean;
  onToggleExpand: () => void;
  onInspectShell: () => void;
  onSearchCalls: () => void;
  onOpenTrial: (trialId: string) => void;
  onJumpToMsg?: (msgRef: string, convId?: string) => void;
}) {
  const { t } = useI18n();
  const baseCols = isSingleTrial ? 8 : 9;
  const colSpan = showColdStartCol ? baseCols + 1 : baseCols;

  return (
    <Fragment>
      <tr
        onClick={onToggleExpand}
        className="hover:bg-[var(--pt-surface-2)]/70 transition cursor-pointer"
      >
        <td className="px-3 py-2 font-mono font-semibold text-[var(--pt-text)]">
          <div className="flex items-center gap-1.5 flex-wrap">
            {expanded ? (
              <ChevronDown className="w-3.5 h-3.5 text-[var(--pt-text-muted)] shrink-0" />
            ) : (
              <ChevronRight className="w-3.5 h-3.5 text-[var(--pt-text-muted)] shrink-0" />
            )}
            <span>{row.name}</span>
            {canInspectShell && (
              <button
                type="button"
                onClick={(e) => {
                  e.stopPropagation();
                  onInspectShell();
                }}
                className="inline-flex items-center gap-1 px-1.5 py-0 rounded-full border border-indigo-500/35 bg-indigo-500/10 hover:bg-indigo-500/20 text-indigo-700 dark:text-indigo-300 font-sans text-[10px] font-semibold transition cursor-pointer"
              >
                <Terminal className="w-2.5 h-2.5" />
                <span>{t('funnelExpandShellCmds')}</span>
              </button>
            )}
            {row.self_healed > 0 && (
              <span className="px-1 py-0 rounded bg-emerald-500/12 text-emerald-700 dark:text-emerald-300 text-[9.5px] font-sans font-semibold">
                {t('selfHealed')} ×{row.self_healed}
              </span>
            )}
          </div>
        </td>
        <td className="px-3 py-2 font-mono text-right tabular-nums font-semibold text-[var(--pt-text)]">
          {row.calls}
        </td>
        {!isSingleTrial && (
          <td className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text-secondary)]">
            {row.trials_used}/{totalTrials}{' '}
            <span className="text-[10.5px] text-[var(--pt-text-muted)]">
              ({row.trial_coverage_pct.toFixed(0)}%)
            </span>
          </td>
        )}
        <td
          className={`px-3 py-2 font-mono text-right tabular-nums ${
            row.error_rate_pct > 20
              ? 'text-rose-600 dark:text-rose-400 font-semibold'
              : row.errors > 0
                ? 'text-amber-700 dark:text-amber-300'
                : 'text-[var(--pt-text-muted)]'
          }`}
        >
          {row.error_rate_pct.toFixed(1)}%
          {row.errors > 0 && (
            <span className="text-[10.5px] opacity-80 ml-1">({row.errors})</span>
          )}
        </td>
        <td
          className={`px-3 py-2 font-mono text-right tabular-nums ${
            row.timeouts > 0
              ? 'text-amber-700 dark:text-amber-300 font-semibold'
              : 'text-[var(--pt-text-muted)]'
          }`}
        >
          {row.timeouts}
        </td>
        <td
          className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text-secondary)]"
          title={row.is_estimated ? t('estimatedHint') : undefined}
        >
          <span className="inline-flex items-center justify-end gap-1">
            <span>
              {row.is_estimated && row.total_ms > 0 ? '~' : ''}
              {row.total_ms > 0 ? formatDuration(row.total_ms) : '—'}
            </span>
            {row.is_estimated && (
              <span className="px-1 py-0 rounded bg-slate-500/12 text-[var(--pt-text-muted)] text-[9px] font-sans font-medium">
                {t('estimatedBadge')}
              </span>
            )}
          </span>
        </td>
        <td className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text-secondary)]">
          {row.avg_ms > 0 ? `${row.is_estimated ? '~' : ''}${formatDuration(row.avg_ms)}` : '—'}
        </td>
        <td className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text-secondary)]">
          {row.p95_ms > 0 ? `${row.is_estimated ? '~' : ''}${formatDuration(row.p95_ms)}` : '—'}
        </td>
        {showColdStartCol && (
          <td className="px-3 py-2 font-mono text-right tabular-nums text-cyan-600 dark:text-cyan-400">
            {row.cold_start_ms > 0 ? formatDuration(row.cold_start_ms) : '—'}
          </td>
        )}
        <td className="px-3 py-2 text-right">
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              onSearchCalls();
            }}
            className="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-blue-500/60 hover:text-blue-600 dark:hover:text-blue-400 text-[11px] font-medium text-[var(--pt-text-secondary)] transition cursor-pointer"
          >
            <Search className="w-3 h-3" />
            <span>{t('funnelSearchCalls')}</span>
          </button>
        </td>
      </tr>
      {expanded && isSingleTrial && row.call_refs && row.call_refs.length > 0 && (
        <tr className="bg-[var(--pt-surface-2)]/60">
          <td colSpan={colSpan} className="px-4 py-2.5">
            <CallRefsPanel calls={row.call_refs} onJumpToMsg={onJumpToMsg} />
          </td>
        </tr>
      )}
      {expanded && !isSingleTrial && row.sample_trials.length > 0 && (
        <tr className="bg-[var(--pt-surface-2)]/60">
          <td colSpan={colSpan} className="px-4 py-2.5">
            <SampleTrialsStrip trials={row.sample_trials} onOpenTrial={onOpenTrial} />
          </td>
        </tr>
      )}
    </Fragment>
  );
}

function ShellCmdTableRow({
  row,
  totalTrials,
  isSingleTrial,
  expanded,
  onToggleExpand,
  onSearchCmd,
  onOpenTrial,
  onJumpToMsg,
}: {
  row: ShellCommandRow;
  totalTrials: number;
  isSingleTrial: boolean;
  expanded: boolean;
  onToggleExpand: () => void;
  onSearchCmd: () => void;
  onOpenTrial: (trialId: string) => void;
  onJumpToMsg?: (msgRef: string, convId?: string) => void;
}) {
  const { t } = useI18n();
  const colSpan = isSingleTrial ? 5 : 6;

  return (
    <Fragment>
      <tr
        onClick={onToggleExpand}
        className="hover:bg-[var(--pt-surface-2)]/70 transition cursor-pointer"
      >
        <td className="px-3 py-2 font-mono font-semibold text-[var(--pt-text)]">
          <div className="flex items-center gap-1.5">
            {expanded ? (
              <ChevronDown className="w-3.5 h-3.5 text-[var(--pt-text-muted)] shrink-0" />
            ) : (
              <ChevronRight className="w-3.5 h-3.5 text-[var(--pt-text-muted)] shrink-0" />
            )}
            <span>{row.command}</span>
            {row.is_glue && (
              <span className="px-1.5 py-0 rounded bg-slate-500/15 text-[var(--pt-text-muted)] font-sans text-[9.5px] font-medium">
                {t('funnelShellGlueBadge')}
              </span>
            )}
          </div>
        </td>
        <td className="px-3 py-2 font-mono text-right tabular-nums font-semibold text-[var(--pt-text)]">
          {row.occurrences}
        </td>
        <td className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text-secondary)]">
          {row.shell_calls}
        </td>
        <td
          title={t('funnelShellOuterErrHint')}
          className={`px-3 py-2 font-mono text-right tabular-nums ${
            row.error_rate_pct > 20
              ? 'text-rose-600 dark:text-rose-400 font-semibold'
              : row.shell_errors > 0
                ? 'text-amber-700 dark:text-amber-300'
                : 'text-[var(--pt-text-muted)]'
          }`}
        >
          {row.error_rate_pct.toFixed(1)}%
          {row.shell_errors > 0 && (
            <span className="text-[10.5px] opacity-80 ml-1">({row.shell_errors})</span>
          )}
        </td>
        {!isSingleTrial && (
          <td className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text-secondary)]">
            {row.trials_used}/{totalTrials}{' '}
            <span className="text-[10.5px] text-[var(--pt-text-muted)]">
              ({row.trial_coverage_pct.toFixed(0)}%)
            </span>
          </td>
        )}
        <td className="px-3 py-2 text-right">
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              onSearchCmd();
            }}
            className="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-indigo-500/60 hover:text-indigo-600 dark:hover:text-indigo-400 text-[11px] font-medium text-[var(--pt-text-secondary)] transition cursor-pointer"
          >
            <Search className="w-3 h-3" />
            <span>{t('funnelShellSearchCmd')}</span>
          </button>
        </td>
      </tr>
      {expanded && isSingleTrial && row.call_refs && row.call_refs.length > 0 && (
        <tr className="bg-[var(--pt-surface-2)]/60">
          <td colSpan={colSpan} className="px-4 py-2.5">
            <CallRefsPanel calls={row.call_refs} onJumpToMsg={onJumpToMsg} />
          </td>
        </tr>
      )}
      {expanded && !isSingleTrial && row.sample_trials.length > 0 && (
        <tr className="bg-[var(--pt-surface-2)]/60">
          <td colSpan={colSpan} className="px-4 py-2.5">
            <SampleTrialsStrip trials={row.sample_trials} onOpenTrial={onOpenTrial} />
          </td>
        </tr>
      )}
    </Fragment>
  );
}

function ToolDockCmdTableRow({
  row,
  totalTrials,
  isSingleTrial,
  showColdStartCol,
  expanded,
  onToggleExpand,
  onOpenTrial,
  onJumpToMsg,
}: {
  row: ToolDockCommandRow;
  totalTrials: number;
  isSingleTrial: boolean;
  showColdStartCol: boolean;
  expanded: boolean;
  onToggleExpand: () => void;
  onOpenTrial: (trialId: string) => void;
  onJumpToMsg?: (msgRef: string, convId?: string) => void;
}) {
  const { t } = useI18n();
  const baseCols = isSingleTrial ? 7 : 8;
  const colSpan = showColdStartCol ? baseCols + 1 : baseCols;

  return (
    <Fragment>
      <tr
        onClick={onToggleExpand}
        className="hover:bg-[var(--pt-surface-2)]/70 transition cursor-pointer"
      >
        <td className="px-3 py-2 font-mono font-semibold text-[var(--pt-text)]">
          <div className="flex items-center gap-1.5 flex-wrap">
            {expanded ? (
              <ChevronDown className="w-3.5 h-3.5 text-[var(--pt-text-muted)] shrink-0" />
            ) : (
              <ChevronRight className="w-3.5 h-3.5 text-[var(--pt-text-muted)] shrink-0" />
            )}
            {row.pod ? (
              <span className="inline-flex items-center gap-1">
                <span className="px-1.5 py-0 rounded bg-cyan-500/12 text-cyan-700 dark:text-cyan-300 text-[10.5px] font-semibold">
                  {row.pod}
                </span>
                <span>{row.cmd}</span>
              </span>
            ) : (
              <span>{row.name}</span>
            )}
            {row.self_healed > 0 && (
              <span className="px-1 py-0 rounded bg-emerald-500/12 text-emerald-700 dark:text-emerald-300 text-[9.5px] font-sans font-semibold">
                {t('selfHealed')} ×{row.self_healed}
              </span>
            )}
          </div>
        </td>
        <td className="px-3 py-2 font-mono text-right tabular-nums font-semibold text-[var(--pt-text)]">
          {row.executions}
        </td>
        {!isSingleTrial && (
          <td className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text-secondary)]">
            {row.trials_used}/{totalTrials}{' '}
            <span className="text-[10.5px] text-[var(--pt-text-muted)]">
              ({row.trial_coverage_pct.toFixed(0)}%)
            </span>
          </td>
        )}
        <td
          className={`px-3 py-2 font-mono text-right tabular-nums ${
            row.error_rate_pct > 20
              ? 'text-rose-600 dark:text-rose-400 font-semibold'
              : row.errors > 0
                ? 'text-amber-700 dark:text-amber-300'
                : 'text-[var(--pt-text-muted)]'
          }`}
        >
          {row.error_rate_pct.toFixed(1)}%
          {row.errors > 0 && (
            <span className="text-[10.5px] opacity-80 ml-1">({row.errors})</span>
          )}
        </td>
        <td
          className={`px-3 py-2 font-mono text-right tabular-nums ${
            row.timeouts > 0
              ? 'text-amber-700 dark:text-amber-300 font-semibold'
              : 'text-[var(--pt-text-muted)]'
          }`}
        >
          {row.timeouts}
        </td>
        <td className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text-secondary)]">
          {row.total_ms > 0 ? formatDuration(row.total_ms) : '—'}
        </td>
        <td className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text-secondary)]">
          {row.avg_ms > 0 ? formatDuration(row.avg_ms) : '—'}
        </td>
        <td className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text-secondary)]">
          {row.p95_ms > 0 ? formatDuration(row.p95_ms) : '—'}
        </td>
        {showColdStartCol && (
          <td className="px-3 py-2 font-mono text-right tabular-nums text-cyan-600 dark:text-cyan-400">
            {row.cold_start_ms > 0 ? formatDuration(row.cold_start_ms) : '—'}
          </td>
        )}
      </tr>
      {expanded && isSingleTrial && row.call_refs && row.call_refs.length > 0 && (
        <tr className="bg-[var(--pt-surface-2)]/60">
          <td colSpan={colSpan} className="px-4 py-2.5">
            <CallRefsPanel calls={row.call_refs} onJumpToMsg={onJumpToMsg} />
          </td>
        </tr>
      )}
      {expanded && !isSingleTrial && row.sample_trials.length > 0 && (
        <tr className="bg-[var(--pt-surface-2)]/60">
          <td colSpan={colSpan} className="px-4 py-2.5">
            <SampleTrialsStrip trials={row.sample_trials} onOpenTrial={onOpenTrial} />
          </td>
        </tr>
      )}
    </Fragment>
  );
}

function NetDomainTableRow({
  row,
  isSingleTrial,
  expanded,
  onToggleExpand,
  onSearchDomain,
  onOpenTrial,
  onJumpToMsg,
}: {
  row: NetDomainFunnelRow;
  isSingleTrial: boolean;
  expanded: boolean;
  onToggleExpand: () => void;
  onSearchDomain: () => void;
  onOpenTrial: (trialId: string) => void;
  onJumpToMsg?: (msgRef: string, convId?: string) => void;
}) {
  const { t } = useI18n();
  const colSpan = isSingleTrial ? 9 : 10;

  return (
    <Fragment>
      <tr
        onClick={onToggleExpand}
        className="hover:bg-[var(--pt-surface-2)]/70 transition cursor-pointer"
      >
        <td className="px-3 py-2 font-mono font-semibold text-[var(--pt-text)]">
          <div className="flex items-center gap-1.5">
            {expanded ? (
              <ChevronDown className="w-3.5 h-3.5 text-[var(--pt-text-muted)] shrink-0" />
            ) : (
              <ChevronRight className="w-3.5 h-3.5 text-[var(--pt-text-muted)] shrink-0" />
            )}
            <span className="truncate max-w-[260px]" title={row.domain}>
              {row.domain}
            </span>
          </div>
        </td>
        <td className="px-3 py-2 font-mono text-right tabular-nums font-semibold text-[var(--pt-text)]">
          {row.requests}
        </td>
        <td className="px-3 py-2 font-mono text-right tabular-nums text-emerald-700 dark:text-emerald-300">
          {row.allowed}
        </td>
        <td
          className={`px-3 py-2 font-mono text-right tabular-nums ${
            row.blocked > 0
              ? 'text-rose-600 dark:text-rose-400 font-semibold'
              : 'text-[var(--pt-text-muted)]'
          }`}
        >
          {row.blocked}
          {row.blocked > 0 && (
            <span className="text-[10.5px] opacity-80 ml-1">
              ({row.block_rate_pct.toFixed(0)}%)
            </span>
          )}
        </td>
        <td className="px-3 py-2 font-mono text-right tabular-nums text-cyan-700 dark:text-cyan-300">
          {row.cache_hits}
        </td>
        {!isSingleTrial && (
          <td className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text-secondary)]">
            {row.trials_count}
          </td>
        )}
        <td className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text-secondary)]">
          {row.avg_duration_ms > 0 ? formatDuration(row.avg_duration_ms) : '—'}
        </td>
        <td className="px-3 py-2 font-mono text-right tabular-nums text-[var(--pt-text-secondary)]">
          {row.total_bytes > 0 ? formatBytes(row.total_bytes) : '—'}
        </td>
        <td className="px-3 py-2">
          <div className="flex flex-wrap items-center gap-1">
            {row.actions.map((a) => (
              <span
                key={a}
                className={`px-1.5 py-0 rounded border font-mono text-[10px] ${actionBadgeTone(
                  a,
                  a.includes('block') || a.includes('silenced') || a.includes('filtered')
                )}`}
              >
                {a}
              </span>
            ))}
          </div>
        </td>
        <td className="px-3 py-2 text-right">
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              onSearchDomain();
            }}
            className="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-blue-500/60 hover:text-blue-600 dark:hover:text-blue-400 text-[11px] font-medium text-[var(--pt-text-secondary)] transition cursor-pointer"
          >
            <Search className="w-3 h-3" />
            <span>{t('funnelSearchDomain')}</span>
          </button>
        </td>
      </tr>
      {expanded && isSingleTrial && row.call_refs && row.call_refs.length > 0 && (
        <tr className="bg-[var(--pt-surface-2)]/60">
          <td colSpan={colSpan} className="px-4 py-2.5">
            <CallRefsPanel calls={row.call_refs} onJumpToMsg={onJumpToMsg} />
          </td>
        </tr>
      )}
      {expanded && !isSingleTrial && row.sample_trials.length > 0 && (
        <tr className="bg-[var(--pt-surface-2)]/60">
          <td colSpan={colSpan} className="px-4 py-2.5">
            <SampleTrialsStrip trials={row.sample_trials} onOpenTrial={onOpenTrial} />
          </td>
        </tr>
      )}
    </Fragment>
  );
}

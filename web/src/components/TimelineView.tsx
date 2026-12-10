import React, { useMemo, useState } from 'react';
import {
  Download,
  ZoomIn,
  ZoomOut,
  AlertTriangle,
  Clock,
  Cpu,
  Wrench,
  Activity,
} from 'lucide-react';
import {
  ResponsiveContainer,
  ComposedChart,
  Bar,
  Line,
  XAxis,
  YAxis,
  CartesianGrid,
  Tooltip,
  Legend,
} from 'recharts';
import type { KVCachePoint, TimelineReport, TimelineSpan, TimelineStageKey } from '../types/traj';
import { useI18n } from '../i18n';
import { formatDuration, formatTokens } from '../utils/format';

interface TimelineViewProps {
  timeline: TimelineReport | null;
  onJumpToMsg: (msgRef: string) => void;
  onExportPerfetto: () => void;
}

const STAGE_COLORS: Record<TimelineStageKey, { bar: string; dot: string; label: string }> = {
  queue: { bar: 'bg-slate-400 dark:bg-slate-500', dot: '#94a3b8', label: 'Model Queue' },
  ttft: { bar: 'bg-amber-500', dot: '#f59e0b', label: 'TTFT' },
  decode: { bar: 'bg-blue-600', dot: '#2563eb', label: 'Decode' },
  tool_cold_start: { bar: 'bg-cyan-500', dot: '#06b6d4', label: 'Tool Cold Start' },
  tool_exec: { bar: 'bg-emerald-500', dot: '#10b981', label: 'Tool Exec' },
  net_proxy: { bar: 'bg-violet-500', dot: '#8b5cf6', label: 'NetDock Proxy' },
};

const LANE_META: Array<{ key: TimelineSpan['lane']; label: string }> = [
  { key: 'llm', label: 'LLM' },
  { key: 'tool', label: 'ToolDock' },
  { key: 'net', label: 'NetDock' },
  { key: 'agent', label: 'Agent' },
];

export function TimelineView({
  timeline,
  onJumpToMsg,
  onExportPerfetto,
}: TimelineViewProps) {
  const { t } = useI18n();
  const [zoom, setZoom] = useState(1);
  const [hoveredSpan, setHoveredSpan] = useState<{ span: TimelineSpan; x: number; y: number } | null>(null);

  const maxMs = useMemo(() => {
    if (!timeline) return 1000;
    const spanMax = timeline.spans.reduce((acc, s) => Math.max(acc, s.end_ms), 0);
    return Math.max(timeline.total_wall_ms || 0, spanMax, 1000);
  }, [timeline]);

  const ticks = useMemo(() => {
    const count = Math.min(16, Math.max(5, Math.round(6 * zoom)));
    const arr: number[] = [];
    for (let i = 0; i <= count; i++) {
      arr.push(Math.round((maxMs * i) / count));
    }
    return arr;
  }, [maxMs, zoom]);

  if (!timeline) {
    return (
      <div className="p-10 text-center text-[var(--pt-text-muted)]">{t('noTimelineData')}</div>
    );
  }

  const handleWheelZoom = (e: React.WheelEvent) => {
    if (e.ctrlKey || e.metaKey) {
      e.preventDefault();
      const delta = e.deltaY < 0 ? 0.35 : -0.35;
      setZoom((z) => Math.min(8, Math.max(1, Number((z + delta).toFixed(2)))));
    }
  };

  return (
    <div className="h-full overflow-y-auto p-4 space-y-4">
      {/* Header Row */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Clock className="w-4 h-4 text-blue-600 dark:text-blue-400" />
          <span className="font-semibold text-[14px] text-[var(--pt-text)]">
            {t('stageBreakdown')}
          </span>
          <span className="px-2 py-0.5 rounded-full bg-[var(--pt-surface)] border border-[var(--pt-border)] font-mono text-[11.5px] text-[var(--pt-text-secondary)] tabular-nums">
            {t('wallClock')}: {formatDuration(timeline.total_wall_ms)}
          </span>
        </div>

        <button
          type="button"
          onClick={onExportPerfetto}
          className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-[12px] font-medium shadow-xs transition cursor-pointer"
        >
          <Download className="w-3.5 h-3.5" />
          {t('exportPerfetto')}
        </button>
      </div>

      {/* 1. 6-Stage Mutually Exclusive Wall-Clock Bar */}
      <div className="surface-card p-4 space-y-3">
        <div className="h-6 w-full rounded-md overflow-hidden flex bg-[var(--pt-surface-3)] border border-[var(--pt-border)]">
          {timeline.stages.map((st) => {
            if (st.pct <= 0) return null;
            const color = STAGE_COLORS[st.key]?.bar ?? 'bg-slate-400';
            return (
              <div
                key={st.key}
                style={{ width: `${Math.max(st.pct, 0.8)}%` }}
                title={`${st.label}: ${formatDuration(st.ms)} (${st.pct.toFixed(1)}%)`}
                className={`${color} h-full transition-all border-r border-white/25 last:border-r-0`}
              />
            );
          })}
        </div>

        <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-2">
          {timeline.stages.map((st) => {
            const meta = STAGE_COLORS[st.key];
            return (
              <div
                key={st.key}
                className="px-2.5 py-2 rounded-lg bg-[var(--pt-surface-2)] border border-[var(--pt-border)]"
              >
                <div className="flex items-center gap-1.5 text-[11px] text-[var(--pt-text-muted)]">
                  <span
                    className="w-2.5 h-2.5 rounded-xs shrink-0"
                    style={{ backgroundColor: meta?.dot ?? '#94a3b8' }}
                  />
                  <span className="truncate font-medium">{st.label}</span>
                  {st.is_estimated && (
                    <span
                      title={t('estimatedHint')}
                      className="px-1 py-0 rounded bg-slate-500/12 text-[var(--pt-text-muted)] text-[9.5px] font-normal shrink-0"
                    >
                      {t('estimatedBadge')}
                    </span>
                  )}
                </div>
                <div className="mt-1 flex items-baseline justify-between font-mono tabular-nums">
                  <span className="text-[13px] font-bold text-[var(--pt-text)]">
                    {st.is_estimated && st.ms > 0 ? '~' : ''}
                    {formatDuration(st.ms)}
                  </span>
                  <span className="text-[11px] text-[var(--pt-text-muted)]">{st.pct.toFixed(1)}%</span>
                </div>
              </div>
            );
          })}
        </div>
      </div>

      {/* 2. Interactive Multi-Lane Swimlane Timeline */}
      <div className="surface-card p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <div className="font-semibold text-[13px] text-[var(--pt-text)] flex items-center gap-1.5">
              <Activity className="w-4 h-4 text-blue-600 dark:text-blue-400" />
              {t('swimlaneTimeline')}
            </div>
            <div className="text-[11px] text-[var(--pt-text-muted)]">{t('zoomHint')}</div>
          </div>

          <div className="flex items-center gap-2 text-[11.5px]">
            <ZoomOut className="w-3.5 h-3.5 text-[var(--pt-text-muted)]" />
            <input
              type="range"
              min={1}
              max={8}
              step={0.25}
              value={zoom}
              onChange={(e) => setZoom(Number(e.target.value))}
              className="w-28 accent-blue-600 cursor-pointer"
            />
            <ZoomIn className="w-3.5 h-3.5 text-[var(--pt-text-muted)]" />
            <span className="font-mono text-[11px] tabular-nums w-10 text-right text-[var(--pt-text-secondary)]">
              {zoom.toFixed(1)}x
            </span>
          </div>
        </div>

        <div
          onWheel={handleWheelZoom}
          className="relative overflow-x-auto rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)]"
        >
          <div style={{ width: `${Math.max(100, zoom * 100)}%`, minWidth: '640px' }}>
            {/* Time Ruler */}
            <div className="flex border-b border-[var(--pt-border)] bg-[var(--pt-surface)]">
              <div className="w-24 shrink-0 px-2.5 py-1.5 text-[10.5px] font-semibold text-[var(--pt-text-muted)] border-r border-[var(--pt-border)]">
                Lane
              </div>
              <div className="flex-1 relative h-7">
                {ticks.map((ms, i) => {
                  const pct = (ms / maxMs) * 100;
                  return (
                    <span
                      key={i}
                      style={{ left: `${pct}%` }}
                      className="absolute top-1.5 -translate-x-1/2 font-mono text-[10px] text-[var(--pt-text-muted)] tabular-nums select-none"
                    >
                      {formatDuration(ms)}
                    </span>
                  );
                })}
              </div>
            </div>

            {/* Lanes */}
            {LANE_META.map((lane) => {
              const laneSpans = timeline.spans.filter((s) => s.lane === lane.key);
              return (
                <div
                  key={lane.key}
                  className="flex border-b last:border-b-0 border-[var(--pt-border)] hover:bg-[var(--pt-surface)]/40"
                >
                  <div className="w-24 shrink-0 px-2.5 py-3 text-[11.5px] font-semibold text-[var(--pt-text-secondary)] border-r border-[var(--pt-border)] flex items-center justify-between">
                    <span>{lane.label}</span>
                    <span className="font-mono text-[10px] text-[var(--pt-text-muted)] tabular-nums">
                      {laneSpans.length}
                    </span>
                  </div>
                  <div className="flex-1 relative h-11">
                    {/* Vertical gridlines */}
                    {ticks.map((ms, i) => (
                      <div
                        key={i}
                        style={{ left: `${(ms / maxMs) * 100}%` }}
                        className="absolute top-0 bottom-0 w-px bg-[var(--pt-border)]/50 pointer-events-none"
                      />
                    ))}

                    {laneSpans.map((span) => {
                      const leftPct = (span.start_ms / maxMs) * 100;
                      const widthPct = Math.max(0.65, (span.duration_ms / maxMs) * 100);
                      const stageColor =
                        STAGE_COLORS[span.stage as TimelineStageKey]?.bar ?? 'bg-blue-600';
                      return (
                        <button
                          key={span.id}
                          type="button"
                          onClick={() => span.msg_ref && onJumpToMsg(span.msg_ref)}
                          onMouseEnter={(e) =>
                            setHoveredSpan({ span, x: e.clientX, y: e.clientY })
                          }
                          onMouseMove={(e) =>
                            setHoveredSpan({ span, x: e.clientX, y: e.clientY })
                          }
                          onMouseLeave={() => setHoveredSpan(null)}
                          style={{
                            left: `${leftPct}%`,
                            width: `${widthPct}%`,
                          }}
                          className={`absolute top-2 h-7 rounded px-1.5 text-left text-[10.5px] font-medium text-white truncate shadow-xs hover:brightness-110 transition cursor-pointer ${
                            span.is_error
                              ? 'bg-rose-600 ring-1 ring-rose-300'
                              : stageColor
                          }`}
                        >
                          {span.label}
                        </button>
                      );
                    })}
                  </div>
                </div>
              );
            })}
          </div>
        </div>

        {/* Floating Tooltip */}
        {hoveredSpan && (
          <div
            style={{
              position: 'fixed',
              left: Math.min(window.innerWidth - 260, hoveredSpan.x + 14),
              top: Math.max(12, hoveredSpan.y - 76),
              zIndex: 60,
            }}
            className="pointer-events-none w-60 rounded-lg border border-[var(--pt-border-strong)] bg-[var(--pt-surface)] shadow-lg p-2.5 text-[11px]"
          >
            <div className="font-semibold text-[var(--pt-text)] truncate">
              {hoveredSpan.span.label}
            </div>
            <div className="mt-1 grid grid-cols-2 gap-1 font-mono tabular-nums text-[var(--pt-text-secondary)]">
              <span>Start: {formatDuration(hoveredSpan.span.start_ms)}</span>
              <span>
                Dur: {hoveredSpan.span.is_estimated ? '~' : ''}
                {formatDuration(hoveredSpan.span.duration_ms)}
                {hoveredSpan.span.is_estimated ? ` (${t('estimatedBadge')})` : ''}
              </span>
              <span>Stage: {hoveredSpan.span.stage}</span>
              {hoveredSpan.span.msg_ref && (
                <span className="text-blue-600 dark:text-blue-400">
                  → {hoveredSpan.span.msg_ref}
                </span>
              )}
            </div>
          </div>
        )}
      </div>

      {/* 3. KV Cache Hit Rate & Token Curve (Recharts) */}
      <div className="surface-card p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="font-semibold text-[13px] text-[var(--pt-text)]">
            {t('kvCacheTitle')}
          </div>
          <div className="flex items-center gap-3 text-[11px]">
            <span className="inline-flex items-center gap-1.5 text-rose-600 dark:text-rose-400 font-medium">
              <span className="w-2.5 h-2.5 rounded-full bg-rose-600 inline-block" />
              {t('kvThrashLegend')}
            </span>
          </div>
        </div>

        {timeline.kv_cache.length > 0 ? (
          <div className="h-64 w-full">
            <ResponsiveContainer width="100%" height="100%">
              <ComposedChart
                data={timeline.kv_cache}
                margin={{ top: 10, right: 16, left: 0, bottom: 4 }}
                onClick={(state) => {
                  const pt = state?.activePayload?.[0]?.payload as KVCachePoint | undefined;
                  if (pt?.msg_ref) onJumpToMsg(pt.msg_ref);
                }}
              >
                <CartesianGrid strokeDasharray="3 3" stroke="var(--pt-border)" />
                <XAxis
                  dataKey="turn"
                  tickFormatter={(v) => `T${v}`}
                  tick={{ fontSize: 11, fill: 'var(--pt-text-muted)' }}
                />
                <YAxis
                  yAxisId="tokens"
                  tickFormatter={(v) => formatTokens(v)}
                  tick={{ fontSize: 11, fill: 'var(--pt-text-muted)' }}
                />
                <YAxis
                  yAxisId="pct"
                  orientation="right"
                  domain={[0, 100]}
                  tickFormatter={(v) => `${v}%`}
                  tick={{ fontSize: 11, fill: 'var(--pt-text-muted)' }}
                />
                <Tooltip
                  contentStyle={{
                    backgroundColor: 'var(--pt-surface)',
                    borderColor: 'var(--pt-border-strong)',
                    borderRadius: '8px',
                    fontSize: '12px',
                  }}
                  formatter={(value: number, name: string) => {
                    if (name === 'Cache Hit %') return [`${value.toFixed(1)}%`, name];
                    return [formatTokens(value), name];
                  }}
                  labelFormatter={(label) => `Turn ${label} (click to jump)`}
                />
                <Legend wrapperStyle={{ fontSize: '11.5px' }} />
                <Bar
                  yAxisId="tokens"
                  dataKey="cached_tokens"
                  name="Cached Tokens"
                  stackId="tok"
                  fill="#10b981"
                  radius={[0, 0, 0, 0]}
                  isAnimationActive={false}
                />
                <Bar
                  yAxisId="tokens"
                  dataKey="cache_write_tokens"
                  name="Cache Write"
                  stackId="tok"
                  fill="#f59e0b"
                  radius={[0, 0, 0, 0]}
                  isAnimationActive={false}
                />
                <Bar
                  yAxisId="tokens"
                  dataKey="input_tokens"
                  name="Total Input"
                  fill="rgba(37, 99, 235, 0.25)"
                  radius={[3, 3, 0, 0]}
                  isAnimationActive={false}
                />
                <Line
                  yAxisId="pct"
                  type="monotone"
                  dataKey="cache_hit_pct"
                  name="Cache Hit %"
                  stroke="#2563eb"
                  strokeWidth={2.5}
                  isAnimationActive={false}
                  activeDot={{ r: 4 }}
                  dot={
                    timeline.kv_cache.length > 40
                      ? false
                      : (props) => {
                          const { cx, cy, payload } = props as {
                            cx?: number;
                            cy?: number;
                            payload?: KVCachePoint;
                          };
                          if (cx == null || cy == null || !payload) return <g key="empty" />;
                          const thrash = payload.is_thrash_drop;
                          return (
                            <circle
                              key={`dot-${payload.turn}`}
                              cx={cx}
                              cy={cy}
                              r={thrash ? 6.5 : 4}
                              fill={thrash ? '#e11d48' : '#2563eb'}
                              stroke="#ffffff"
                              strokeWidth={2}
                              style={{ cursor: 'pointer' }}
                              onClick={() => onJumpToMsg(payload.msg_ref)}
                            />
                          );
                        }
                  }
                />
              </ComposedChart>
            </ResponsiveContainer>
          </div>
        ) : (
          <div className="text-[12px] text-[var(--pt-text-muted)] py-6 text-center">No KV cache points</div>
        )}

        {/* Thrash callout pills */}
        {timeline.kv_cache.some((p) => p.is_thrash_drop) && (
          <div className="flex flex-wrap gap-2 pt-1">
            {timeline.kv_cache
              .filter((p) => p.is_thrash_drop)
              .map((p) => (
                <button
                  key={p.turn}
                  type="button"
                  onClick={() => onJumpToMsg(p.msg_ref)}
                  className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md border border-rose-500/40 bg-rose-500/10 text-rose-700 dark:text-rose-300 text-[11.5px] font-medium hover:bg-rose-500/18 transition cursor-pointer"
                >
                  <AlertTriangle className="w-3.5 h-3.5" />
                  Turn {p.turn}: KV Cache dropped -{p.hit_drop_pct.toFixed(1)}% (to {p.cache_hit_pct.toFixed(1)}%) →{' '}
                  <span className="font-mono underline">{p.msg_ref}</span>
                </button>
              ))}
          </div>
        )}
      </div>

      {/* 4. Top 10 Slowest LLM & Top 10 Slowest Tools Leaderboards */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <div className="surface-card p-4 space-y-2.5">
          <div className="font-semibold text-[13px] text-[var(--pt-text)] flex items-center gap-1.5">
            <Cpu className="w-4 h-4 text-blue-600 dark:text-blue-400" />
            {t('slowestLlm')}
          </div>
          <div className="divide-y divide-[var(--pt-border)]">
            {timeline.slowest_llm.slice(0, 10).map((item, idx) => (
              <button
                key={idx}
                type="button"
                onClick={() => item.msg_ref && onJumpToMsg(item.msg_ref)}
                className="w-full py-2 px-1.5 flex items-center justify-between gap-2 text-left hover:bg-[var(--pt-surface-2)] rounded transition cursor-pointer"
              >
                <div className="flex items-center gap-2 min-w-0">
                  <span className="w-5 h-5 rounded bg-[var(--pt-surface-3)] text-[10.5px] font-mono font-bold text-[var(--pt-text-muted)] inline-flex items-center justify-center shrink-0 tabular-nums">
                    {idx + 1}
                  </span>
                  <div className="min-w-0">
                    <div className="text-[12px] font-medium text-[var(--pt-text)] truncate">
                      {item.label}
                    </div>
                    <div className="text-[10.5px] font-mono text-[var(--pt-text-muted)] tabular-nums">
                      {item.msg_ref && <span className="text-blue-600 dark:text-blue-400 mr-2">{item.msg_ref}</span>}
                      {item.ttft_ms !== undefined && <span className="mr-2">TTFT {formatDuration(item.ttft_ms)}</span>}
                      {item.tokens !== undefined && <span>{formatTokens(item.tokens)} tok</span>}
                    </div>
                  </div>
                </div>
                <span className="font-mono text-[12px] font-bold text-[var(--pt-text)] tabular-nums shrink-0">
                  {formatDuration(item.duration_ms)}
                </span>
              </button>
            ))}
          </div>
        </div>

        <div className="surface-card p-4 space-y-2.5">
          <div className="font-semibold text-[13px] text-[var(--pt-text)] flex items-center gap-1.5">
            <Wrench className="w-4 h-4 text-emerald-600 dark:text-emerald-400" />
            {t('slowestTools')}
          </div>
          <div className="divide-y divide-[var(--pt-border)]">
            {timeline.slowest_tools.slice(0, 10).map((item, idx) => (
              <button
                key={idx}
                type="button"
                onClick={() => item.msg_ref && onJumpToMsg(item.msg_ref)}
                className="w-full py-2 px-1.5 flex items-center justify-between gap-2 text-left hover:bg-[var(--pt-surface-2)] rounded transition cursor-pointer"
              >
                <div className="flex items-center gap-2 min-w-0">
                  <span className="w-5 h-5 rounded bg-[var(--pt-surface-3)] text-[10.5px] font-mono font-bold text-[var(--pt-text-muted)] inline-flex items-center justify-center shrink-0 tabular-nums">
                    {idx + 1}
                  </span>
                  <div className="min-w-0">
                    <div className="text-[12px] font-medium text-[var(--pt-text)] truncate flex items-center gap-1.5">
                      <span className="truncate">{item.label}</span>
                      {item.is_error && (
                        <span className="px-1 py-0 rounded bg-rose-500/15 text-rose-700 dark:text-rose-300 font-mono text-[9.5px] font-bold shrink-0">
                          ERR
                        </span>
                      )}
                    </div>
                    <div className="text-[10.5px] font-mono text-[var(--pt-text-muted)] tabular-nums">
                      {item.msg_ref && <span className="text-blue-600 dark:text-blue-400 mr-2">{item.msg_ref}</span>}
                      {item.cold_start_ms ? (
                        <span className="text-cyan-600 dark:text-cyan-400">
                          cold {formatDuration(item.cold_start_ms)}
                        </span>
                      ) : null}
                    </div>
                  </div>
                </div>
                <span
                  className="inline-flex items-center gap-1 font-mono text-[12px] font-bold text-[var(--pt-text)] tabular-nums shrink-0"
                  title={item.is_estimated ? t('estimatedHint') : undefined}
                >
                  {item.is_estimated && (
                    <span className="px-1 py-0 rounded bg-slate-500/12 text-[var(--pt-text-muted)] text-[9.5px] font-sans font-normal">
                      {t('estimatedBadge')}
                    </span>
                  )}
                  <span>
                    {item.is_estimated ? '~' : ''}
                    {formatDuration(item.duration_ms)}
                  </span>
                </span>
              </button>
            ))}
          </div>
        </div>
      </div>
    </div>
  );
}

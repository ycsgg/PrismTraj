import React, { useMemo, useState } from 'react';
import {
  ChevronRight,
  ChevronDown,
  Pin,
  Braces,
  Sparkles,
  AlertTriangle,
  Globe,
  Terminal,
  ShieldAlert,
  ShieldCheck,
  Image as ImageIcon,
  Plus,
  Minus,
  ZoomIn,
  X,
} from 'lucide-react';
import type { ContentBlock, Diagnostic, Message } from '../types/traj';
import { useI18n } from '../i18n';
import { formatCost, formatDuration, formatTokens } from '../utils/format';
import { ToolResultCard, ToolUseCard } from './ToolCards';
import { highlightMatch } from './JsonTree';

interface MessageRowProps {
  message: Message;
  expanded: boolean;
  selected: boolean;
  isPinned: boolean;
  isJumpTarget: boolean;
  diagnostics: Diagnostic[];
  toolCallToMsgRef: Record<string, string>;
  searchQuery?: string;
  onToggleExpand: (ref: string) => void;
  onTogglePin: (msg: Message) => void;
  onOpenRaw: (seq?: number) => void;
  onJumpToMsg: (msgRef: string) => void;
  onJumpSubagent: (subConvId?: string) => void;
}

const MAX_INLINE_SPANS = 24;

const roleStyles: Record<Message['role'], string> = {
  system: 'bg-slate-500/15 text-slate-700 dark:text-slate-300 border-slate-400/30',
  user: 'bg-blue-500/12 text-blue-700 dark:text-blue-300 border-blue-500/30',
  assistant: 'bg-indigo-500/12 text-indigo-700 dark:text-indigo-300 border-indigo-500/30',
  tool: 'bg-amber-500/12 text-amber-700 dark:text-amber-300 border-amber-500/30',
};

export const MessageRow = React.memo(function MessageRow({
  message,
  expanded,
  selected,
  isPinned,
  isJumpTarget,
  diagnostics,
  toolCallToMsgRef,
  searchQuery,
  onToggleExpand,
  onTogglePin,
  onOpenRaw,
  onJumpToMsg,
  onJumpSubagent,
}: MessageRowProps) {
  const { t } = useI18n();
  const [showAllSpans, setShowAllSpans] = useState(false);

  const meta = useMemo(() => {
    const toolUses = message.blocks.filter((b) => b.type === 'tool_use');
    const toolResults = message.blocks.filter((b) => b.type === 'tool_result');
    const thinkingBlock = message.blocks.find((b) => b.type === 'thinking');
    const hasTodo = toolUses.some((b) => (b.tool_name || '').toLowerCase().includes('todo'));
    const hasErr =
      Boolean(message.has_format_error) ||
      toolResults.some((b) => b.is_error) ||
      (message.linked_spans?.some((s) => (s.exit_code != null && s.exit_code !== 0) || s.timed_out) ?? false);
    const netSpans = message.linked_spans?.filter((s) => s.stream === 'net') ?? [];
    const nonTodoToolUses = toolUses.filter((b) => !(b.tool_name || '').toLowerCase().includes('todo')).slice(0, 2);
    return { toolUses, toolResults, thinkingBlock, hasTodo, hasErr, netSpans, nonTodoToolUses };
  }, [message]);

  const { toolUses, toolResults, thinkingBlock, hasTodo, hasErr, netSpans, nonTodoToolUses } = meta;
  const hasIssues = diagnostics.length > 0 || (message.issue_ids?.length ?? 0) > 0;

  const usage = message.usage;
  const cachePct =
    usage && usage.input_tokens > 0
      ? Math.round((usage.cached_tokens / usage.input_tokens) * 100)
      : null;

  const totalSpans = message.linked_spans?.length ?? 0;
  const visibleSpans =
    expanded && message.linked_spans
      ? showAllSpans || totalSpans <= MAX_INLINE_SPANS
        ? message.linked_spans
        : message.linked_spans.slice(0, MAX_INLINE_SPANS)
      : [];

  return (
    <div
      data-msg-ref={message.ref}
      className={`rounded-lg border transition-colors ${
        isJumpTarget ? 'pt-jump-flash' : ''
      } ${
        selected
          ? 'border-blue-500/70 bg-[var(--pt-surface)] shadow-sm'
          : expanded
            ? 'border-[var(--pt-border-strong)] bg-[var(--pt-surface)]'
            : 'border-[var(--pt-border)] bg-[var(--pt-surface)] hover:border-[var(--pt-border-strong)]'
      }`}
    >
      {/* Compact 1-Line Collapsed Row */}
      <div
        role="button"
        tabIndex={0}
        onClick={() => onToggleExpand(message.ref)}
        onKeyDown={(e) => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault();
            onToggleExpand(message.ref);
          }
        }}
        className={`flex items-center gap-2 px-2.5 py-1.5 cursor-pointer select-none text-[12px] ${
          expanded ? 'border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)]/70 rounded-t-lg' : 'rounded-lg'
        }`}
      >
        <span className="text-[var(--pt-text-muted)] shrink-0">
          {expanded ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
        </span>

        {/* seg:#idx */}
        <span className="font-mono text-[11px] font-semibold text-[var(--pt-text-muted)] w-11 shrink-0 tabular-nums">
          {message.seg_idx}:#{message.msg_idx}
        </span>

        {/* Role Pill */}
        <span
          className={`px-1.5 py-0.2 rounded border text-[10px] font-bold tracking-wide uppercase w-[72px] text-center shrink-0 ${roleStyles[message.role]}`}
        >
          {message.role}
        </span>

        {/* Pin indicator */}
        {isPinned && (
          <span
            title={t('pinned')}
            className="inline-flex items-center text-blue-600 dark:text-blue-400 shrink-0"
          >
            <Pin className="w-3 h-3 fill-current" />
          </span>
        )}

        {/* Smart Summary */}
        <span className="text-[var(--pt-text)] truncate min-w-0 flex-1 font-medium">
          {highlightMatch(message.summary, searchQuery)}
        </span>

        {/* Inline Semantic Badges */}
        <div className="hidden sm:flex items-center gap-1 shrink-0">
          {message.is_injected && (
            <span className="px-1.5 py-0.5 rounded bg-violet-500/12 text-violet-700 dark:text-violet-300 text-[10px] font-semibold">
              ⤷ {t('injectedBadge')}
            </span>
          )}
          {thinkingBlock && (
            <span className="px-1.5 py-0.5 rounded bg-fuchsia-500/12 text-fuchsia-700 dark:text-fuchsia-300 font-mono text-[10px] font-semibold">
              ◈ THINK{thinkingBlock.signature ? '+sig' : ''}
            </span>
          )}
          {hasTodo && (
            <span className="px-1 py-0.5 rounded bg-emerald-500/12 text-[10.5px]" title="TodoWrite">
              📝
            </span>
          )}
          {nonTodoToolUses.map((tu, idx) => (
              <span
                key={idx}
                className="px-1.5 py-0.5 rounded bg-blue-500/10 text-blue-700 dark:text-blue-300 font-mono text-[10px] font-semibold uppercase"
              >
                → {tu.tool_name}
              </span>
            ))}
          {toolUses.length > 2 && (
            <span className="px-1 py-0.5 rounded bg-[var(--pt-surface-3)] text-[var(--pt-text-muted)] text-[10px] font-mono">
              +{toolUses.length - 2}
            </span>
          )}
          {toolResults.length > 0 && (
            <span className="px-1.5 py-0.5 rounded bg-amber-500/12 text-amber-700 dark:text-amber-300 font-mono text-[10px] font-semibold">
              ← {toolResults.length} {toolResults.length === 1 ? 'RESULT' : 'RESULTS'}
            </span>
          )}
          {netSpans.length > 0 && (
            <span className="px-1.5 py-0.5 rounded bg-cyan-500/12 text-cyan-700 dark:text-cyan-300 font-mono text-[10px] font-semibold">
              NET ×{netSpans.length}
            </span>
          )}
          {hasErr && (
            <span className="px-1.5 py-0.5 rounded bg-rose-500/18 text-rose-700 dark:text-rose-300 font-mono text-[10px] font-bold">
              ERR
            </span>
          )}
          {hasIssues && (
            <span
              className="px-1 py-0.5 rounded bg-amber-500/18 text-amber-700 dark:text-amber-300 text-[10.5px] font-bold"
              title="Diagnostic attached"
            >
              ⚠
            </span>
          )}
        </div>

        {/* Right-Aligned Tabular Metrics */}
        <div className="hidden md:flex items-center gap-2 text-[10.5px] font-mono text-[var(--pt-text-muted)] tabular-nums shrink-0 pl-2 border-l border-[var(--pt-border)]">
          {usage && (
            <>
              <span title="Input tokens">↓{formatTokens(usage.input_tokens)}</span>
              <span title="Output tokens">↑{formatTokens(usage.output_tokens)}</span>
              {cachePct !== null && (
                <span
                  title="KV Cache hit %"
                  className={
                    cachePct < 50 && usage.input_tokens > 8000
                      ? 'text-rose-600 dark:text-rose-400 font-semibold'
                      : 'text-emerald-600 dark:text-emerald-400'
                  }
                >
                  ◈{cachePct}%
                </span>
              )}
            </>
          )}
          {message.duration_ms !== undefined && (
            <span
              title={message.duration_estimated ? t('estimatedHint') : 'Duration'}
              className="inline-flex items-center gap-0.5"
            >
              <span>
                ⏱{message.duration_estimated ? '~' : ''}
                {formatDuration(message.duration_ms)}
              </span>
              {message.duration_estimated && (
                <span className="text-[9px] font-sans text-[var(--pt-text-muted)]">
                  ({t('estimatedBadge')})
                </span>
              )}
            </span>
          )}
          {usage && usage.cost_native > 0 && (
            <span title="Cost" className="text-[var(--pt-text-secondary)]">
              {formatCost(usage.cost_native, usage.currency)}
            </span>
          )}
        </div>
      </div>

      {/* Expanded Body */}
      {expanded && (
        <div className="p-3 space-y-2.5">
          {/* Action & Metadata Toolbar */}
          <div className="flex flex-wrap items-center justify-between gap-2 pb-2 border-b border-[var(--pt-border)]/70 text-[11px]">
            <div className="flex flex-wrap items-center gap-2 text-[var(--pt-text-muted)] font-mono tabular-nums">
              <span className="px-1.5 py-0.5 rounded bg-[var(--pt-surface-3)] text-[var(--pt-text-secondary)]">
                ref:{message.ref}
              </span>
              {message.seq !== undefined && <span>seq #{message.seq}</span>}
              {message.model && (
                <span className="px-1.5 py-0.5 rounded bg-blue-500/10 text-blue-700 dark:text-blue-300">
                  {message.model}
                </span>
              )}
              {message.stop_reason && <span>stop:{message.stop_reason}</span>}
              {message.ttft_ms !== undefined && <span>TTFT:{formatDuration(message.ttft_ms)}</span>}
              {message.queued_ms !== undefined && <span>Q:{formatDuration(message.queued_ms)}</span>}
              {message.tps !== undefined && <span>{message.tps.toFixed(1)} tok/s</span>}
            </div>

            <div className="flex items-center gap-1.5">
              <button
                type="button"
                onClick={(e) => {
                  e.stopPropagation();
                  onTogglePin(message);
                }}
                title={t('pinTooltip')}
                className={`inline-flex items-center gap-1 px-2 py-0.5 rounded border text-[11px] font-medium transition cursor-pointer ${
                  isPinned
                    ? 'bg-blue-600 text-white border-blue-600'
                    : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:border-blue-500/50 hover:text-blue-600 dark:hover:text-blue-400'
                }`}
              >
                <Pin className={`w-3 h-3 ${isPinned ? 'fill-current' : ''}`} />
                {isPinned ? t('pinned') : t('pin')}
              </button>
              <button
                type="button"
                onClick={(e) => {
                  e.stopPropagation();
                  onOpenRaw(message.seq);
                }}
                title={t('openInRaw')}
                className="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] hover:border-[var(--pt-border-strong)] font-mono text-[11px] transition cursor-pointer"
              >
                <Braces className="w-3 h-3" />
                {'{ }'}
              </button>
            </div>
          </div>

          {/* Attached Diagnostics */}
          {diagnostics.length > 0 && (
            <div className="space-y-1.5">
              {diagnostics.map((d) => (
                <div
                  key={d.id}
                  className={`px-3 py-2 rounded-lg border text-[12px] flex items-start gap-2 ${
                    d.severity === 'error'
                      ? 'border-rose-500/40 bg-rose-500/8 text-rose-800 dark:text-rose-200'
                      : d.severity === 'warning'
                        ? 'border-amber-500/40 bg-amber-500/8 text-amber-800 dark:text-amber-200'
                        : 'border-blue-500/35 bg-blue-500/8 text-blue-800 dark:text-blue-200'
                  }`}
                >
                  <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
                  <div className="min-w-0">
                    <div className="font-semibold flex flex-wrap items-center gap-2">
                      <span>{d.title}</span>
                      <span className="font-mono text-[10px] px-1.5 py-0.2 rounded bg-black/10 dark:bg-white/10">
                        {d.rule_id}
                      </span>
                      {d.trigger_value && (
                        <span className="font-mono text-[10.5px] font-bold">{d.trigger_value}</span>
                      )}
                    </div>
                    <p className="m-0 mt-0.5 text-[11.5px] opacity-90">{d.summary}</p>
                  </div>
                </div>
              ))}
            </div>
          )}

          {/* Content Blocks */}
          <div className="space-y-2.5">
            {message.blocks.map((block, bIdx) => {
              if (block.type === 'thinking') {
                return <ThinkingCard key={bIdx} text={block.text ?? ''} signature={block.signature} searchQuery={searchQuery} />;
              }
              if (block.type === 'text') {
                return (
                  <div
                    key={bIdx}
                    className="rounded-lg bg-[var(--pt-surface-2)] border border-[var(--pt-border)] px-3 py-2.5 text-[12.5px] text-[var(--pt-text)] whitespace-pre-wrap leading-relaxed break-words"
                  >
                    {highlightMatch(block.text ?? '', searchQuery)}
                  </div>
                );
              }
              if (block.type === 'tools_delta') {
                return (
                  <div
                    key={bIdx}
                    className="flex flex-wrap items-center gap-1.5 px-3 py-1.5 rounded-lg bg-[var(--pt-surface-2)] border border-[var(--pt-border)] text-[11.5px] font-mono"
                  >
                    <span className="font-sans font-semibold text-[var(--pt-text-muted)] mr-1">
                      Tools Delta:
                    </span>
                    {block.tools_added?.map((tool) => (
                      <span
                        key={`add-${tool}`}
                        className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 font-semibold"
                      >
                        <Plus className="w-3 h-3" />
                        {tool}
                      </span>
                    ))}
                    {block.tools_removed?.map((tool) => (
                      <span
                        key={`rem-${tool}`}
                        className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded bg-rose-500/15 text-rose-700 dark:text-rose-300 font-semibold"
                      >
                        <Minus className="w-3 h-3" />
                        {tool}
                      </span>
                    ))}
                  </div>
                );
              }
              if (block.type === 'tool_use') {
                return (
                  <ToolUseCard
                    key={bIdx}
                    block={block}
                    linkedSpans={message.linked_spans}
                    searchQuery={searchQuery}
                    onJumpSubagent={onJumpSubagent}
                  />
                );
              }
              if (block.type === 'tool_result') {
                const targetRef = block.tool_call_id ? toolCallToMsgRef[block.tool_call_id] : undefined;
                return (
                  <ToolResultCard
                    key={bIdx}
                    block={block}
                    toolUseMsgRef={targetRef}
                    searchQuery={searchQuery}
                    onJumpToMsg={onJumpToMsg}
                  />
                );
              }
              if (block.type === 'image_ref') {
                return <ImageRefCard key={bIdx} block={block} />;
              }
              return null;
            })}
          </div>

          {/* Linked Infra Spans Summary (ToolDock / NetDock) */}
          {totalSpans > 0 && (
            <div className="pt-1.5 border-t border-[var(--pt-border)]/70">
              <div className="flex items-center justify-between text-[10.5px] font-semibold uppercase tracking-wider text-[var(--pt-text-muted)] mb-1.5">
                <span>
                  {t('linkedSpans')} ({totalSpans})
                </span>
                {totalSpans > MAX_INLINE_SPANS && (
                  <button
                    type="button"
                    onClick={() => setShowAllSpans((s) => !s)}
                    className="normal-case tracking-normal font-medium text-blue-600 dark:text-blue-400 hover:underline cursor-pointer"
                  >
                    {showAllSpans
                      ? `Collapse to ${MAX_INLINE_SPANS}`
                      : `Show all ${totalSpans} spans (+${totalSpans - MAX_INLINE_SPANS})`}
                  </button>
                )}
              </div>
              <div className="space-y-1">
                {visibleSpans.map((span) => {
                  if (span.stream === 'net') {
                    const isBlocked =
                      span.action?.startsWith('blocked') || span.action?.includes('silenced');
                    return (
                      <div
                        key={`net-${span.seq}`}
                        className="flex flex-wrap items-center gap-2 px-2.5 py-1.5 rounded-md bg-[var(--pt-surface-2)] border border-[var(--pt-border)] text-[11px] font-mono"
                      >
                        <Globe className="w-3.5 h-3.5 text-cyan-500 shrink-0" />
                        <span className="font-semibold text-[var(--pt-text)]">{span.method ?? 'GET'}</span>
                        <span className="text-[var(--pt-text-secondary)] truncate max-w-md" title={span.url}>
                          {highlightMatch(span.url ?? span.domain ?? '', searchQuery)}
                        </span>
                        <span
                          className={`inline-flex items-center gap-1 px-1.5 py-0.2 rounded text-[10px] font-semibold ${
                            isBlocked
                              ? 'bg-rose-500/15 text-rose-700 dark:text-rose-300'
                              : 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                          }`}
                        >
                          {isBlocked ? <ShieldAlert className="w-3 h-3" /> : <ShieldCheck className="w-3 h-3" />}
                          {span.action ?? 'allowed'}
                        </span>
                        {span.cache_hit && (
                          <span className="px-1.5 py-0.2 rounded bg-blue-500/15 text-blue-700 dark:text-blue-300 text-[10px]">
                            CACHE HIT
                          </span>
                        )}
                        <span className="ml-auto text-[var(--pt-text-muted)] tabular-nums">
                          {formatDuration(span.duration_ms)}
                        </span>
                      </div>
                    );
                  }
                  return (
                    <div
                      key={`tool-${span.seq}`}
                      className="flex flex-wrap items-center gap-2 px-2.5 py-1.5 rounded-md bg-[var(--pt-surface-2)] border border-[var(--pt-border)] text-[11px] font-mono"
                    >
                      <Terminal className="w-3.5 h-3.5 text-emerald-500 shrink-0" />
                      <span className="font-semibold text-[var(--pt-text)]">
                        {span.cmd} {span.args?.join(' ')}
                      </span>
                      {span.pod && <span className="text-[var(--pt-text-muted)]">pod:{span.pod}</span>}
                      {span.cold_start_ms ? (
                        <span className="px-1.5 py-0.2 rounded bg-cyan-500/15 text-cyan-700 dark:text-cyan-300 text-[10px]">
                          cold:{formatDuration(span.cold_start_ms)}
                        </span>
                      ) : null}
                      {span.exit_code !== undefined && span.exit_code !== null && (
                        <span
                          className={`px-1.5 py-0.2 rounded text-[10px] font-semibold ${
                            span.exit_code === 0
                              ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                              : 'bg-rose-500/15 text-rose-700 dark:text-rose-300'
                          }`}
                        >
                          exit:{span.exit_code}
                        </span>
                      )}
                      {span.timed_out && (
                        <span className="px-1.5 py-0.2 rounded bg-amber-500/20 text-amber-700 dark:text-amber-300 text-[10px] font-semibold">
                          TIMEOUT
                        </span>
                      )}
                      <span className="ml-auto text-[var(--pt-text-muted)] tabular-nums">
                        {formatDuration(span.duration_ms)}
                      </span>
                    </div>
                  );
                })}
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
});

function ThinkingCard({
  text,
  signature,
  searchQuery,
}: {
  text: string;
  signature?: string;
  searchQuery?: string;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(true);

  return (
    <div className="rounded-lg border border-fuchsia-500/25 bg-fuchsia-500/5 overflow-hidden">
      <button
        type="button"
        onClick={() => setOpen((o) => !o)}
        className="w-full px-3 py-1.5 flex items-center justify-between text-[11px] bg-fuchsia-500/8 hover:bg-fuchsia-500/12 transition cursor-pointer"
      >
        <span className="inline-flex items-center gap-1.5 font-semibold text-fuchsia-800 dark:text-fuchsia-300">
          {open ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
          <Sparkles className="w-3.5 h-3.5" />
          {t('thinkingBlock')}
          {signature && (
            <span className="px-1.5 py-0.2 rounded bg-fuchsia-500/15 font-mono text-[10px] font-medium">
              ◈ {t('signedBadge')} ({signature.slice(0, 12)}…)
            </span>
          )}
        </span>
        <span className="text-[10.5px] font-mono text-[var(--pt-text-muted)] tabular-nums">
          {text.length} chars
        </span>
      </button>
      {open && (
        <div className="px-3 py-2 text-[12px] text-[var(--pt-text-secondary)] italic whitespace-pre-wrap leading-relaxed">
          {highlightMatch(text, searchQuery)}
        </div>
      )}
    </div>
  );
}

function isRenderableImageURL(url?: string): boolean {
  if (!url) return false;
  return (
    url.startsWith('data:image/') ||
    url.startsWith('https://') ||
    url.startsWith('http://')
  );
}

function formatImageBytes(bytes?: number): string | null {
  if (!bytes || bytes <= 0) return null;
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function ImageRefCard({ block }: { block: ContentBlock }) {
  const [loadErr, setLoadErr] = useState(false);
  const [zoomed, setZoomed] = useState(false);

  const canRender = isRenderableImageURL(block.url) && !loadErr;
  const sizeLabel = formatImageBytes(block.data_bytes);
  const urlPreview =
    block.url && block.url.startsWith('data:')
      ? `${block.url.slice(0, 42)}…`
      : block.url;

  return (
    <div className="rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)] overflow-hidden text-[12px]">
      <div className="flex items-center gap-2 px-3 py-1.5 border-b border-[var(--pt-border)]/70">
        <ImageIcon className="w-3.5 h-3.5 text-blue-500 shrink-0" />
        <span className="font-mono text-[11px] font-semibold text-[var(--pt-text)]">
          {block.media_type ?? 'image/*'}
        </span>
        {sizeLabel && (
          <span className="font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums">
            {sizeLabel}
          </span>
        )}
        {urlPreview && (
          <span
            className="text-[11px] text-[var(--pt-text-muted)] truncate min-w-0 flex-1 font-mono"
            title={block.url?.startsWith('data:') ? 'Inline data URL image' : block.url}
          >
            {urlPreview}
          </span>
        )}
        {canRender && (
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              setZoomed(true);
            }}
            className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-[var(--pt-border)] bg-[var(--pt-surface)] text-[10.5px] text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] hover:border-blue-500/50 transition cursor-pointer shrink-0"
            title="Zoom image"
          >
            <ZoomIn className="w-3 h-3" />
            Zoom
          </button>
        )}
      </div>

      {canRender && block.url ? (
        <div className="p-2.5 bg-black/[0.03] dark:bg-black/20 flex items-center">
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              setZoomed(true);
            }}
            className="group relative rounded-md overflow-hidden border border-[var(--pt-border)] bg-[var(--pt-surface)] cursor-zoom-in focus:outline-none focus:ring-2 focus:ring-blue-500"
          >
            <img
              src={block.url}
              alt={block.media_type ?? 'Trajectory image attachment'}
              loading="lazy"
              onError={() => setLoadErr(true)}
              className="max-h-56 max-w-full object-contain block"
            />
          </button>
        </div>
      ) : (
        <div className="px-3 py-2 text-[11px] text-[var(--pt-text-muted)]">
          {loadErr
            ? 'Image preview could not be loaded.'
            : 'External or non-renderable image reference.'}
        </div>
      )}

      {zoomed && canRender && block.url && (
        <div
          role="dialog"
          aria-modal="true"
          onClick={(e) => {
            e.stopPropagation();
            setZoomed(false);
          }}
          className="fixed inset-0 z-50 bg-black/80 backdrop-blur-xs flex items-center justify-center p-6 cursor-zoom-out"
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="relative max-w-[92vw] max-h-[90vh] flex flex-col items-center gap-2"
          >
            <button
              type="button"
              onClick={() => setZoomed(false)}
              className="self-end inline-flex items-center gap-1 px-2.5 py-1 rounded-md bg-black/60 text-white hover:bg-black/80 text-[12px] cursor-pointer"
              aria-label="Close image preview"
            >
              <X className="w-4 h-4" />
              Close
            </button>
            <img
              src={block.url}
              alt={block.media_type ?? 'Zoomed image attachment'}
              className="max-w-[90vw] max-h-[82vh] object-contain rounded-lg border border-white/15 shadow-2xl bg-black/40"
            />
          </div>
        </div>
      )}
    </div>
  );
}

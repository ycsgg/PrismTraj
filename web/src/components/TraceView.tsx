import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Search,
  ChevronUp,
  ChevronDown,
  X,
  List,
  Zap,
  ArrowLeftRight,
  ArrowDown,
  GitBranch,
  Pin,
  Maximize2,
  Minimize2,
  Layers,
  Plus,
  Minus,
} from 'lucide-react';
import type { Conversation, Diagnostic, Message, PinnedTarget, Segment, TrialIR } from '../types/traj';
import { useI18n } from '../i18n';
import { messageToSearchText } from '../utils/format';
import { MessageRow } from './MessageRow';
import {
  VirtualMessageList,
  type VirtualMessageListHandle,
  type VirtualStreamItem,
} from './VirtualMessageList';

interface TraceViewProps {
  ir: TrialIR;
  activeConvId: string;
  onSelectConv: (convId: string, jumpRef?: string) => void;
  expandedRefs: Set<string>;
  selectedRef: string | null;
  jumpTargetRef: string | null;
  pinnedTarget: PinnedTarget | null;
  findOpen: boolean;
  findQuery: string;
  onFindOpenChange: (open: boolean) => void;
  onFindQueryChange: (q: string) => void;
  onToggleExpand: (ref: string) => void;
  onExpandAll: () => void;
  onCollapseAll: () => void;
  onTogglePin: (msg: Message) => void;
  onClearPin: () => void;
  onOpenRaw: (seq?: number) => void;
  onJumpToRef: (ref: string, convId?: string) => void;
}

const EMPTY_DIAGNOSTICS: Diagnostic[] = [];

export function TraceView({
  ir,
  activeConvId,
  onSelectConv,
  expandedRefs,
  selectedRef,
  jumpTargetRef,
  pinnedTarget,
  findOpen,
  findQuery,
  onFindOpenChange,
  onFindQueryChange,
  onToggleExpand,
  onExpandAll,
  onCollapseAll,
  onTogglePin,
  onClearPin,
  onOpenRaw,
  onJumpToRef,
}: TraceViewProps) {
  const { t } = useI18n();
  const findInputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<VirtualMessageListHandle>(null);
  const [hitIdx, setHitIdx] = useState(0);
  const [showHitsList, setShowHitsList] = useState(false);
  const prevStreamRef = useRef<{
    convKey: string;
    msgCount: number;
    turnCount: number;
  } | null>(null);
  const isNearBottomRef = useRef<boolean>(false);
  const [pendingNewTurns, setPendingNewTurns] = useState(0);
  const [pendingNewMsgs, setPendingNewMsgs] = useState(0);

  const activeConv: Conversation =
    ir.conversations.find((c) => c.id === activeConvId) ?? ir.conversations[0];
  const resolvedConvId = activeConv?.id ?? activeConvId;
  const convKey = `${ir.summary.id}:${resolvedConvId}`;

  const streamItems = useMemo<VirtualStreamItem[]>(() => {
    if (!activeConv) return [];
    const out: VirtualStreamItem[] = [];
    for (const seg of activeConv.segments) {
      if (seg.index > 0) {
        out.push({
          type: 'segment_divider',
          key: `seg-${seg.index}`,
          segment: seg,
        });
      }
      for (const msg of seg.messages) {
        out.push({
          type: 'message',
          key: msg.ref,
          message: msg,
        });
      }
    }
    return out;
  }, [activeConv]);

  const allMessages = useMemo(
    () => activeConv?.segments.flatMap((s) => s.messages) ?? [],
    [activeConv]
  );

  const turnCount = useMemo(() => {
    let maxTurn = 0;
    let assistantCount = 0;
    for (const m of allMessages) {
      if (typeof m.turn === 'number' && m.turn > maxTurn) {
        maxTurn = m.turn;
      }
      if (m.role === 'assistant') {
        assistantCount++;
      }
    }
    return maxTurn > 0 ? maxTurn : assistantCount;
  }, [allMessages]);

  const handleNearBottomChange = useCallback((nearBottom: boolean) => {
    isNearBottomRef.current = nearBottom;
    if (nearBottom) {
      setPendingNewTurns(0);
      setPendingNewMsgs(0);
    }
  }, []);

  const handleJumpToBottom = useCallback(() => {
    setPendingNewTurns(0);
    setPendingNewMsgs(0);
    isNearBottomRef.current = true;
    listRef.current?.scrollToBottom(true);
  }, []);

  // Smart bottom-follow & floating new-turns pill when live messages append
  useEffect(() => {
    const prev = prevStreamRef.current;

    // Initial mount or trial / subagent conversation switch
    if (!prev || prev.convKey !== convKey) {
      prevStreamRef.current = {
        convKey,
        msgCount: allMessages.length,
        turnCount,
      };
      setPendingNewTurns(0);
      setPendingNewMsgs(0);
      const rafId = requestAnimationFrame(() => {
        isNearBottomRef.current = listRef.current?.isNearBottom(80) ?? false;
      });
      return () => cancelAnimationFrame(rafId);
    }

    if (allMessages.length > prev.msgCount) {
      const turnDelta = Math.max(0, turnCount - prev.turnCount);
      const msgDelta = allMessages.length - prev.msgCount;
      const shouldFollow =
        isNearBottomRef.current || (listRef.current?.isNearBottom(80) ?? false);

      prevStreamRef.current = {
        convKey,
        msgCount: allMessages.length,
        turnCount,
      };

      if (shouldFollow) {
        setPendingNewTurns(0);
        setPendingNewMsgs(0);
        const rafId = requestAnimationFrame(() => {
          listRef.current?.scrollToBottom(true);
        });
        return () => cancelAnimationFrame(rafId);
      } else {
        if (turnDelta > 0) {
          setPendingNewTurns((n) => n + turnDelta);
        }
        setPendingNewMsgs((m) => m + msgDelta);
      }
      return;
    }

    prevStreamRef.current = {
      convKey,
      msgCount: allMessages.length,
      turnCount,
    };
  }, [convKey, allMessages.length, turnCount]);

  // Map tool_call_id -> msg_ref so tool_result can jump to tool_use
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

  // Map msg_ref -> Diagnostics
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

  // Build searchable corpus lazily when ⌘F is open or a findQuery is active,
  // avoiding repeated JSON.stringify across hundreds of messages on every keystroke.
  const hasActiveFind = findOpen || findQuery.trim().length > 0;
  const searchCorpus = useMemo(() => {
    if (!hasActiveFind) return null;
    return allMessages.map((msg) => {
      const fullText = messageToSearchText(msg);
      return { msg, fullText, lower: fullText.toLowerCase() };
    });
  }, [allMessages, hasActiveFind]);

  // Cross-collapsed search hits
  const searchHits = useMemo(() => {
    const q = findQuery.trim().toLowerCase();
    if (!q || !searchCorpus) return [] as Array<{ msg: Message; snippet: string; count: number }>;
    const hits: Array<{ msg: Message; snippet: string; count: number }> = [];
    for (const entry of searchCorpus) {
      const { msg, fullText, lower } = entry;
      const idx = lower.indexOf(q);
      if (idx !== -1) {
        let count = 0;
        let pos = 0;
        while ((pos = lower.indexOf(q, pos)) !== -1) {
          count++;
          pos += q.length;
        }
        const start = Math.max(0, idx - 36);
        const end = Math.min(fullText.length, idx + q.length + 64);
        const snippet =
          (start > 0 ? '…' : '') +
          fullText.slice(start, end).replace(/\s+/g, ' ') +
          (end < fullText.length ? '…' : '');
        hits.push({ msg, snippet, count });
      }
    }
    return hits;
  }, [searchCorpus, findQuery]);

  const effectiveSearchQuery = findQuery.trim() ? findQuery : undefined;

  const handleRowJumpToMsg = useCallback(
    (ref: string) => {
      onJumpToRef(ref, resolvedConvId);
    },
    [onJumpToRef, resolvedConvId]
  );

  const handleRowJumpSubagent = useCallback(
    (subConvId?: string) => {
      const target =
        (subConvId && ir.conversations.find((c) => c.id === subConvId)) ||
        ir.conversations.find((c) => !c.is_main);
      if (target) onSelectConv(target.id);
    },
    [ir.conversations, onSelectConv]
  );

  useEffect(() => {
    setHitIdx(0);
  }, [findQuery, activeConvId]);

  useEffect(() => {
    if (findOpen) {
      setTimeout(() => findInputRef.current?.focus(), 30);
    } else {
      setShowHitsList(false);
    }
  }, [findOpen]);

  // Scroll into view on jumpTargetRef or selectedRef change (including trial/conv switch)
  useEffect(() => {
    const target = jumpTargetRef ?? selectedRef;
    if (!target || !listRef.current) return;
    listRef.current.scrollToRef(target, { forceCenter: Boolean(jumpTargetRef) });
  }, [jumpTargetRef, selectedRef, ir.summary.id, resolvedConvId]);

  const renderSegmentDivider = useCallback(
    (seg: Segment) => <SegmentBoundaryDivider segment={seg} />,
    []
  );

  const renderMessage = useCallback(
    (msg: Message) => {
      const isPinned =
        pinnedTarget !== null &&
        pinnedTarget.conv_id === msg.conv_id &&
        pinnedTarget.msg_idx === msg.msg_idx;

      return (
        <MessageRow
          message={msg}
          expanded={expandedRefs.has(msg.ref)}
          selected={selectedRef === msg.ref}
          isPinned={isPinned}
          isJumpTarget={jumpTargetRef === msg.ref}
          diagnostics={diagsByRef[msg.ref] ?? EMPTY_DIAGNOSTICS}
          toolCallToMsgRef={toolCallToMsgRef}
          searchQuery={effectiveSearchQuery}
          onToggleExpand={onToggleExpand}
          onTogglePin={onTogglePin}
          onOpenRaw={onOpenRaw}
          onJumpToMsg={handleRowJumpToMsg}
          onJumpSubagent={handleRowJumpSubagent}
        />
      );
    },
    [
      pinnedTarget,
      expandedRefs,
      selectedRef,
      jumpTargetRef,
      diagsByRef,
      toolCallToMsgRef,
      effectiveSearchQuery,
      onToggleExpand,
      onTogglePin,
      onOpenRaw,
      handleRowJumpToMsg,
      handleRowJumpSubagent,
    ]
  );

  const jumpToHit = (index: number) => {
    if (searchHits.length === 0) return;
    const wrapped = ((index % searchHits.length) + searchHits.length) % searchHits.length;
    setHitIdx(wrapped);
    const target = searchHits[wrapped].msg;
    onJumpToRef(target.ref, activeConv.id);
  };

  if (!activeConv) {
    return (
      <div className="p-8 text-center text-[var(--pt-text-muted)]">No conversations in this trial.</div>
    );
  }

  return (
    <div className="flex flex-col h-full min-h-0">
      {/* Sub-toolbar: Conversations breadcrumb + Controls + Pin badge */}
      <div className="px-4 py-2 border-b border-[var(--pt-border)] bg-[var(--pt-surface)] flex flex-wrap items-center justify-between gap-2 shrink-0">
        <div className="flex flex-wrap items-center gap-1.5 min-w-0">
          {ir.conversations.length > 1 ? (
            <div className="flex flex-wrap items-center gap-1">
              <GitBranch className="w-3.5 h-3.5 text-indigo-500 mr-0.5" />
              {ir.conversations.map((conv) => {
                const isActive = conv.id === activeConv.id;
                return (
                  <button
                    key={conv.id}
                    type="button"
                    onClick={() => onSelectConv(conv.id)}
                    className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md text-[11.5px] font-medium border transition cursor-pointer ${
                      isActive
                        ? 'bg-blue-600 text-white border-blue-600 shadow-xs'
                        : 'bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] border-[var(--pt-border)] hover:border-[var(--pt-border-strong)]'
                    }`}
                  >
                    <span>{conv.is_main ? t('mainConv') : conv.id}</span>
                    <span
                      className={`px-1 py-0 rounded text-[10px] font-mono tabular-nums ${
                        isActive ? 'bg-white/20 text-white' : 'bg-[var(--pt-surface-3)] text-[var(--pt-text-muted)]'
                      }`}
                    >
                      {conv.message_count}
                    </span>
                  </button>
                );
              })}

              {/* Spawn / Collect Anchor Links when viewing a subagent */}
              {!activeConv.is_main && activeConv.parent_conv_id && (
                <div className="flex items-center gap-1.5 ml-2 pl-2 border-l border-[var(--pt-border)] text-[11px]">
                  {activeConv.spawn_msg_ref && (
                    <button
                      type="button"
                      onClick={() => onJumpToRef(activeConv.spawn_msg_ref!, activeConv.parent_conv_id)}
                      className="px-1.5 py-0.5 rounded bg-indigo-500/12 text-indigo-700 dark:text-indigo-300 hover:bg-indigo-500/20 font-mono transition cursor-pointer"
                    >
                      #{t('spawnAnchor')} {activeConv.spawn_msg_ref}
                    </button>
                  )}
                  <span className="text-[var(--pt-text-muted)]">→</span>
                  {activeConv.collect_msg_ref && (
                    <button
                      type="button"
                      onClick={() => onJumpToRef(activeConv.collect_msg_ref!, activeConv.parent_conv_id)}
                      className="px-1.5 py-0.5 rounded bg-indigo-500/12 text-indigo-700 dark:text-indigo-300 hover:bg-indigo-500/20 font-mono transition cursor-pointer"
                    >
                      #{t('collectAnchor')} {activeConv.collect_msg_ref}
                    </button>
                  )}
                </div>
              )}
            </div>
          ) : (
            <div className="flex items-center gap-2 text-[12px] text-[var(--pt-text-secondary)]">
              <Layers className="w-3.5 h-3.5 text-blue-600 dark:text-blue-400" />
              <span className="font-semibold text-[var(--pt-text)]">{activeConv.title}</span>
              <span className="text-[11px] font-mono text-[var(--pt-text-muted)] tabular-nums">
                ({allMessages.length} {t('messages')})
              </span>
            </div>
          )}

          {pinnedTarget && (
            <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full bg-blue-500/12 text-blue-700 dark:text-blue-300 border border-blue-500/30 text-[11px] font-mono ml-1">
              <Pin className="w-3 h-3 fill-current" />
              {pinnedTarget.conv_id}:#{pinnedTarget.msg_idx}
              <button
                type="button"
                onClick={onClearPin}
                title={t('unpin')}
                className="ml-0.5 hover:text-rose-500 cursor-pointer"
              >
                <X className="w-3 h-3" />
              </button>
            </span>
          )}
        </div>

        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={() => onFindOpenChange(!findOpen)}
            className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md border text-[11.5px] font-medium transition cursor-pointer ${
              findOpen
                ? 'bg-blue-600 text-white border-blue-600'
                : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
            }`}
          >
            <Search className="w-3.5 h-3.5" />
            <span className="hidden sm:inline">⌘F</span>
          </button>
          <button
            type="button"
            onClick={onExpandAll}
            title={t('expandAll')}
            className="inline-flex items-center gap-1 px-2 py-1 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] text-[11.5px] transition cursor-pointer"
          >
            <Maximize2 className="w-3.5 h-3.5" />
            <span className="hidden lg:inline">{t('expandAll')}</span>
          </button>
          <button
            type="button"
            onClick={onCollapseAll}
            title={t('collapseAll')}
            className="inline-flex items-center gap-1 px-2 py-1 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] text-[11.5px] transition cursor-pointer"
          >
            <Minimize2 className="w-3.5 h-3.5" />
            <span className="hidden lg:inline">{t('collapseAll')}</span>
          </button>
        </div>
      </div>

      {/* In-Record Cross-Collapsed Find Bar (⌘F) */}
      {findOpen && (
        <div className="px-4 py-2 border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)] shrink-0">
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative flex-1 min-w-[200px]">
              <Search className="w-3.5 h-3.5 text-[var(--pt-text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2" />
              <input
                ref={findInputRef}
                type="text"
                value={findQuery}
                onChange={(e) => onFindQueryChange(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    e.preventDefault();
                    jumpToHit(e.shiftKey ? hitIdx - 1 : hitIdx + (searchHits.length > 0 ? 0 : 0));
                    if (!e.shiftKey && searchHits.length > 0) jumpToHit(hitIdx);
                  } else if (e.key === 'Escape') {
                    onFindOpenChange(false);
                  }
                }}
                placeholder={t('findPlaceholder')}
                className="w-full pl-8 pr-3 py-1.5 rounded-md border border-[var(--pt-border-strong)] bg-[var(--pt-surface)] text-[var(--pt-text)] text-[12px] focus:outline-none focus:border-blue-500"
              />
            </div>

            <div className="flex items-center gap-1 text-[11.5px] font-mono tabular-nums text-[var(--pt-text-muted)]">
              {findQuery.trim() ? (
                searchHits.length > 0 ? (
                  <span className="px-2 py-0.5 rounded bg-[var(--pt-surface)] border border-[var(--pt-border)] text-[var(--pt-text)]">
                    {hitIdx + 1} / {searchHits.length}
                  </span>
                ) : (
                  <span className="text-rose-500">{t('noMatches')}</span>
                )
              ) : null}
              <button
                type="button"
                disabled={searchHits.length === 0}
                onClick={() => jumpToHit(hitIdx - 1)}
                className="p-1 rounded border border-[var(--pt-border)] bg-[var(--pt-surface)] hover:bg-[var(--pt-surface-3)] disabled:opacity-40 cursor-pointer"
              >
                <ChevronUp className="w-3.5 h-3.5" />
              </button>
              <button
                type="button"
                disabled={searchHits.length === 0}
                onClick={() => jumpToHit(hitIdx + 1)}
                className="p-1 rounded border border-[var(--pt-border)] bg-[var(--pt-surface)] hover:bg-[var(--pt-surface-3)] disabled:opacity-40 cursor-pointer"
              >
                <ChevronDown className="w-3.5 h-3.5" />
              </button>
              <button
                type="button"
                disabled={searchHits.length === 0}
                onClick={() => setShowHitsList((s) => !s)}
                className={`inline-flex items-center gap-1 px-2 py-1 rounded border text-[11px] font-sans font-medium transition cursor-pointer disabled:opacity-40 ${
                  showHitsList
                    ? 'bg-blue-600 text-white border-blue-600'
                    : 'border-[var(--pt-border)] bg-[var(--pt-surface)] text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
                }`}
              >
                <List className="w-3.5 h-3.5" />
                {t('listAllHits')}
              </button>
              <button
                type="button"
                onClick={() => onFindOpenChange(false)}
                className="p-1 rounded text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] cursor-pointer"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
          </div>

          {showHitsList && searchHits.length > 0 && (
            <div className="mt-2 max-h-44 overflow-y-auto rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface)] divide-y divide-[var(--pt-border)]">
              {searchHits.map((hit, i) => (
                <button
                  key={hit.msg.ref}
                  type="button"
                  onClick={() => {
                    setHitIdx(i);
                    onJumpToRef(hit.msg.ref, activeConv.id);
                  }}
                  className={`w-full px-3 py-1.5 text-left flex items-center gap-2 text-[11.5px] hover:bg-[var(--pt-accent-soft)] transition cursor-pointer ${
                    i === hitIdx ? 'bg-[var(--pt-accent-soft)]' : ''
                  }`}
                >
                  <span className="font-mono font-semibold text-blue-600 dark:text-blue-400 shrink-0 tabular-nums">
                    {hit.msg.seg_idx}:#{hit.msg.msg_idx}
                  </span>
                  <span className="uppercase text-[10px] font-bold text-[var(--pt-text-muted)] shrink-0">
                    {hit.msg.role}
                  </span>
                  <span className="text-[var(--pt-text-secondary)] truncate flex-1">{hit.snippet}</span>
                  <span className="px-1.5 py-0 rounded bg-[var(--pt-surface-3)] text-[10px] font-mono text-[var(--pt-text-muted)] shrink-0">
                    ×{hit.count}
                  </span>
                </button>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Message Stream (variable-height virtualized when > 80 items) */}
      <div className="relative flex-1 flex flex-col min-h-0">
        <VirtualMessageList
          ref={listRef}
          items={streamItems}
          resetKey={convKey}
          expandedRefs={expandedRefs}
          renderSegmentDivider={renderSegmentDivider}
          renderMessage={renderMessage}
          onNearBottomChange={handleNearBottomChange}
        />

        {(pendingNewTurns > 0 || pendingNewMsgs > 0) && (
          <button
            type="button"
            onClick={handleJumpToBottom}
            title={t('liveJumpToBottom')}
            className="absolute bottom-4 right-5 z-20 inline-flex items-center gap-1.5 px-3 py-1.5 rounded-full bg-emerald-600 hover:bg-emerald-700 text-white text-[12px] font-semibold shadow-lg shadow-emerald-950/25 border border-emerald-400/40 transition cursor-pointer"
          >
            <ArrowDown className="w-3.5 h-3.5" />
            <span className="tabular-nums">
              {pendingNewTurns > 0
                ? t('liveNewTurns').replace('{n}', String(pendingNewTurns))
                : t('liveNewMsgs').replace('{n}', String(pendingNewMsgs))}
            </span>
          </button>
        )}
      </div>
    </div>
  );
}

function SegmentBoundaryDivider({ segment }: { segment: Segment }) {
  const { t } = useI18n();
  const [summaryOpen, setSummaryOpen] = useState(false);
  const [prefixOpen, setPrefixOpen] = useState(false);

  const isCompaction = segment.boundary_kind === 'compaction';
  const isToolset = segment.boundary_kind === 'toolset_change';

  return (
    <div className="rounded-lg border border-dashed border-amber-500/45 bg-amber-500/6 dark:bg-amber-500/10 px-3 py-2">
      <div className="flex flex-wrap items-center justify-between gap-2 text-[11.5px]">
        <div className="flex flex-wrap items-center gap-2">
          <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full bg-amber-500/20 text-amber-800 dark:text-amber-200 font-semibold">
            {isCompaction ? <Zap className="w-3.5 h-3.5" /> : <ArrowLeftRight className="w-3.5 h-3.5" />}
            Segment {segment.index}:{' '}
            {isCompaction
              ? t('compactionBoundary')
              : isToolset
                ? t('toolsetBoundary')
                : t('contextUpdateBoundary')}
          </span>

          {segment.tools_added?.map((tool) => (
            <span
              key={`add-${tool}`}
              className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 font-mono text-[10.5px] font-semibold"
            >
              <Plus className="w-3 h-3" />
              {tool}
            </span>
          ))}
          {segment.tools_removed?.map((tool) => (
            <span
              key={`rem-${tool}`}
              className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded bg-rose-500/15 text-rose-700 dark:text-rose-300 font-mono text-[10.5px] font-semibold"
            >
              <Minus className="w-3 h-3" />
              {tool}
            </span>
          ))}

          {segment.repeated_prefix_len ? (
            <button
              type="button"
              onClick={() => setPrefixOpen((o) => !o)}
              className="px-2 py-0.5 rounded border border-[var(--pt-border)] bg-[var(--pt-surface)] text-[10.5px] text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] cursor-pointer"
            >
              {prefixOpen ? t('hideRepeatedPrefix') : `${t('showRepeatedPrefix')} (${segment.repeated_prefix_len})`}
            </button>
          ) : null}
        </div>

        {segment.compaction_summary && (
          <button
            type="button"
            onClick={() => setSummaryOpen((o) => !o)}
            className="text-[11px] font-medium text-amber-700 dark:text-amber-300 hover:underline cursor-pointer"
          >
            {summaryOpen ? '▲ Hide Summary' : '▼ Compaction Summary'}
          </button>
        )}
      </div>

      {segment.boundary_reason && (
        <div className="mt-1 text-[11px] text-[var(--pt-text-muted)]">{segment.boundary_reason}</div>
      )}

      {summaryOpen && segment.compaction_summary && (
        <div className="mt-2 p-2.5 rounded-md bg-[var(--pt-surface)] border border-[var(--pt-border)] text-[12px] text-[var(--pt-text-secondary)] leading-relaxed">
          {segment.compaction_summary}
        </div>
      )}

      {prefixOpen && segment.repeated_prefix_len && (
        <div className="mt-2 px-2.5 py-1.5 rounded-md bg-[var(--pt-surface)] border border-[var(--pt-border)] text-[11px] font-mono text-[var(--pt-text-muted)]">
          [Deduplicated {segment.repeated_prefix_len} prefix messages inherited from Segment {segment.index - 1}: system prompt + initial task specification]
        </div>
      )}
    </div>
  );
}

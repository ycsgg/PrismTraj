import React, { useMemo, useState } from 'react';
import {
  Terminal,
  FileDiff,
  FileCode2,
  Search,
  Globe,
  CheckSquare,
  Square,
  Clock,
  Copy,
  Check,
  ArrowRight,
  ArrowUpLeft,
  AlertTriangle,
  Bot,
  Snowflake,
  ShieldAlert,
  ShieldCheck,
  Wrench,
  ChevronDown,
  ChevronRight,
} from 'lucide-react';
import type { ContentBlock, LinkedSpan } from '../types/traj';
import { useI18n } from '../i18n';
import {
  collapseDiffContext,
  computeMyersDiff,
  formatDuration,
  pairSplitRows,
  type DiffHunkChunk,
} from '../utils/format';
import { JsonTree, highlightMatch } from './JsonTree';

interface ToolUseCardProps {
  block: ContentBlock;
  linkedSpans?: LinkedSpan[];
  searchQuery?: string;
  onJumpSubagent?: (subConvId?: string) => void;
}

export function ToolUseCard({
  block,
  linkedSpans = [],
  searchQuery,
  onJumpSubagent,
}: ToolUseCardProps) {
  const name = block.tool_name || 'tool';
  const norm = name.toLowerCase();
  const input = (block.tool_input && typeof block.tool_input === 'object'
    ? (block.tool_input as Record<string, unknown>)
    : null);

  if (norm === 'apply_patch') {
    return <EditDiffCard block={block} input={input} searchQuery={searchQuery} />;
  }

  if (block.tool_input_raw && !input) {
    return (
      <div className="rounded-lg border border-rose-500/40 bg-rose-500/5 overflow-hidden">
        <div className="px-3 py-1.5 flex items-center justify-between border-b border-rose-500/20 bg-rose-500/10 text-[12px]">
          <span className="inline-flex items-center gap-1.5 font-semibold text-rose-700 dark:text-rose-300">
            <AlertTriangle className="w-3.5 h-3.5" />
            {name} (Malformed JSON Payload)
          </span>
          {block.tool_call_id && (
            <span className="font-mono text-[11px] text-[var(--pt-text-muted)]">{block.tool_call_id}</span>
          )}
        </div>
        <pre className="p-3 text-[12px] font-mono text-rose-700 dark:text-rose-200 overflow-x-auto whitespace-pre-wrap">
          {highlightMatch(block.tool_input_raw, searchQuery)}
        </pre>
      </div>
    );
  }

  if (
    norm === 'bash' ||
    norm === 'shell' ||
    norm === 'exec_command' ||
    norm === 'execute_command' ||
    norm === 'run_command' ||
    norm === 'write_stdin'
  ) {
    return <BashCard block={block} input={input} linkedSpans={linkedSpans} searchQuery={searchQuery} />;
  }
  if (
    norm === 'edit' ||
    norm === 'str_replace_editor' ||
    norm === 'edit_file' ||
    norm === 'replace_file_content' ||
    norm === 'multi_replace_file_content'
  ) {
    return <EditDiffCard block={block} input={input} searchQuery={searchQuery} />;
  }
  if (
    norm === 'read' ||
    norm === 'write' ||
    norm === 'read_file' ||
    norm === 'view_file' ||
    norm === 'write_file' ||
    norm === 'write_to_file'
  ) {
    return <ReadWriteCard block={block} input={input} isWrite={norm.includes('write')} searchQuery={searchQuery} />;
  }
  if (
    norm === 'grep' ||
    norm === 'grep_search' ||
    norm === 'glob' ||
    norm === 'find_by_name' ||
    norm === 'search' ||
    norm === 'websearch' ||
    norm === 'web_search' ||
    norm === 'search_web' ||
    norm === 'ripgrep'
  ) {
    return <SearchCard block={block} input={input} linkedSpans={linkedSpans} searchQuery={searchQuery} />;
  }
  if (norm === 'todowrite' || norm === 'todo_write') {
    return <TodoWriteCard block={block} input={input} searchQuery={searchQuery} />;
  }
  if (norm === 'subagent' || norm === 'agent' || norm === 'task' || norm === 'invoke_subagent') {
    return <SubagentCard block={block} input={input} onJumpSubagent={onJumpSubagent} searchQuery={searchQuery} />;
  }

  return <GenericToolCard block={block} searchQuery={searchQuery} />;
}

function CopyButton({ text, dark = false }: { text: string; dark?: boolean }) {
  const { t } = useI18n();
  const [copied, setCopied] = useState(false);

  const onCopy = () => {
    navigator.clipboard?.writeText(text).catch(() => {});
    setCopied(true);
    setTimeout(() => setCopied(false), 1400);
  };

  return (
    <button
      type="button"
      onClick={onCopy}
      className={`inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11px] font-medium transition cursor-pointer ${
        dark
          ? 'text-slate-300 hover:text-white hover:bg-white/10'
          : 'text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] hover:bg-[var(--pt-surface-3)]'
      }`}
    >
      {copied ? <Check className="w-3 h-3 text-emerald-400" /> : <Copy className="w-3 h-3" />}
      {copied ? t('copied') : t('copyCode')}
    </button>
  );
}

// --- Bash / Shell Card ---
function BashCard({
  block,
  input,
  linkedSpans,
  searchQuery,
}: {
  block: ContentBlock;
  input: Record<string, unknown> | null;
  linkedSpans: LinkedSpan[];
  searchQuery?: string;
}) {
  const { t } = useI18n();
  const cmd = String(
    input?.command ??
      input?.cmd ??
      input?.CommandLine ??
      input?.command_line ??
      input?.script ??
      input?.chars ??
      block.tool_input_raw ??
      ''
  );
  const summaryLabel = typeof input?.toolSummary === 'string' ? input.toolSummary : null;
  const toolSpan = linkedSpans.find((s) => s.stream === 'tool');

  return (
    <div className="rounded-lg overflow-hidden border border-slate-700/60 bg-[var(--pt-code-bg)] text-[var(--pt-code-text)] shadow-sm">
      <div className="px-3 py-1.5 flex flex-wrap items-center justify-between gap-2 bg-slate-900/90 border-b border-slate-800 text-[11px]">
        <div className="flex items-center gap-2">
          <Terminal className="w-3.5 h-3.5 text-emerald-400" />
          <span className="font-mono font-semibold text-slate-100">{block.tool_name}</span>
          {summaryLabel && (
            <span className="text-slate-300 font-sans truncate max-w-[280px]" title={summaryLabel}>
              · {summaryLabel}
            </span>
          )}
          {toolSpan?.pod && (
            <span className="px-1.5 py-0.5 rounded bg-slate-800 text-slate-300 font-mono text-[10px]">
              pod:{toolSpan.pod}
            </span>
          )}
          {toolSpan?.cold_start_ms ? (
            <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-cyan-500/20 text-cyan-300 font-mono text-[10px] tabular-nums">
              <Snowflake className="w-3 h-3" />
              {t('coldStart')} {formatDuration(toolSpan.cold_start_ms)}
            </span>
          ) : null}
          {toolSpan?.exit_code !== undefined && toolSpan.exit_code !== null && (
            <span
              className={`px-1.5 py-0.5 rounded font-mono text-[10px] tabular-nums font-semibold ${
                toolSpan.exit_code === 0
                  ? 'bg-emerald-500/20 text-emerald-300'
                  : 'bg-rose-500/25 text-rose-300'
              }`}
            >
              {t('exitCode')} {toolSpan.exit_code}
            </span>
          )}
          {toolSpan?.timed_out && (
            <span className="px-1.5 py-0.5 rounded bg-amber-500/25 text-amber-300 font-semibold text-[10px]">
              {t('timeout')}
            </span>
          )}
          {toolSpan?.duration_ms !== undefined && (
            <span
              className="inline-flex items-center gap-1 text-slate-400 font-mono tabular-nums"
              title={toolSpan.is_estimated ? t('estimatedHint') : undefined}
            >
              <span>
                {toolSpan.is_estimated ? '~' : ''}
                {formatDuration(toolSpan.duration_ms)}
              </span>
              {toolSpan.is_estimated && (
                <span className="px-1 py-0 rounded bg-slate-800 text-slate-400 text-[9.5px] font-sans">
                  {t('estimatedBadge')}
                </span>
              )}
            </span>
          )}
        </div>
        <div className="flex items-center gap-2">
          {block.tool_call_id && <span className="font-mono text-[10px] text-slate-500">{block.tool_call_id}</span>}
          <CopyButton text={cmd} dark />
        </div>
      </div>
      <div className="p-3 font-mono text-[12px] overflow-x-auto">
        <div className="flex items-start gap-2">
          <span className="text-emerald-400 select-none">$</span>
          <pre className="m-0 whitespace-pre-wrap break-all text-slate-100">{highlightMatch(cmd, searchQuery)}</pre>
        </div>
        {toolSpan?.stdout_preview && (
          <div className="mt-2 pt-2 border-t border-slate-800/80 text-[11px] text-slate-300 whitespace-pre-wrap">
            {highlightMatch(toolSpan.stdout_preview, searchQuery)}
          </div>
        )}
        {toolSpan?.stderr_preview && (
          <div className="mt-1.5 text-[11px] text-rose-300 whitespace-pre-wrap">
            {highlightMatch(toolSpan.stderr_preview, searchQuery)}
          </div>
        )}
      </div>
    </div>
  );
}

// --- Edit / apply_patch Diff Card (Unified & Split with Myers Diff + Context Collapsing) ---
function EditDiffCard({
  block,
  input,
  searchQuery,
}: {
  block: ContentBlock;
  input: Record<string, unknown> | null;
  searchQuery?: string;
}) {
  const { t } = useI18n();
  const [diffMode, setDiffMode] = useState<'unified' | 'split'>('unified');
  const [expandedChunks, setExpandedChunks] = useState<Record<number, boolean>>({});

  const parsed = useMemo(() => {
    const filePath = String(
      input?.file_path ??
        input?.path ??
        input?.file ??
        input?.Path ??
        input?.TargetFile ??
        input?.AbsolutePath ??
        ''
    );
    const oldStr =
      typeof input?.old_string === 'string'
        ? input.old_string
        : typeof input?.old_str === 'string'
          ? input.old_str
          : typeof input?.old_text === 'string'
            ? input.old_text
            : typeof input?.Target === 'string'
              ? input.Target
              : typeof input?.TargetContent === 'string'
                ? input.TargetContent
                : null;
    const newStr =
      typeof input?.new_string === 'string'
        ? input.new_string
        : typeof input?.new_str === 'string'
          ? input.new_str
          : typeof input?.new_text === 'string'
            ? input.new_text
            : typeof input?.Replacement === 'string'
              ? input.Replacement
              : typeof input?.ReplacementContent === 'string'
                ? input.ReplacementContent
                : null;
    if (oldStr !== null && newStr !== null) {
      const diff = computeMyersDiff(oldStr, newStr);
      const chunks = collapseDiffContext(diff, 2);
      const adds = diff.filter((d) => d.type === 'insert').length;
      const dels = diff.filter((d) => d.type === 'delete').length;
      return { filePath: filePath || 'edited_file', chunks, adds, dels, rawPatch: null as string | null };
    }
    const rawEdits = Array.isArray(input?.Edits)
      ? input.Edits
      : Array.isArray(input?.ReplacementChunks)
        ? input.ReplacementChunks
        : null;
    if (rawEdits && rawEdits.length > 0) {
      const allChunks: DiffHunkChunk[] = [];
      let adds = 0;
      let dels = 0;
      const copyParts: string[] = [];
      for (const item of rawEdits) {
        if (!item || typeof item !== 'object') continue;
        const rec = item as Record<string, unknown>;
        const tStr =
          typeof rec.Target === 'string'
            ? rec.Target
            : typeof rec.TargetContent === 'string'
              ? rec.TargetContent
              : null;
        const rStr =
          typeof rec.Replacement === 'string'
            ? rec.Replacement
            : typeof rec.ReplacementContent === 'string'
              ? rec.ReplacementContent
              : null;
        if (tStr === null || rStr === null) continue;
        const diff = computeMyersDiff(tStr, rStr);
        adds += diff.filter((d) => d.type === 'insert').length;
        dels += diff.filter((d) => d.type === 'delete').length;
        allChunks.push(...collapseDiffContext(diff, 2));
        copyParts.push(rStr);
      }
      if (allChunks.length > 0) {
        return {
          filePath: filePath || 'edited_file',
          chunks: allChunks,
          adds,
          dels,
          rawPatch: copyParts.join('\n\n'),
        };
      }
    }
    const patchText =
      typeof input?.patch === 'string'
        ? input.patch
        : typeof input?.input === 'string'
          ? input.input
          : block.tool_name?.toLowerCase() === 'apply_patch' && block.tool_input_raw
            ? block.tool_input_raw
            : null;
    if (patchText !== null) {
      // Parse unified/apply_patch hunk into old/new strings for full Myers unified+split rendering
      const fileMatch = patchText.match(/\*\*\* (?:Update|Add|Delete) File:\s*(.+)/);
      const oldLines: string[] = [];
      const newLines: string[] = [];
      for (const line of patchText.split('\n')) {
        if (
          line.startsWith('***') ||
          line.startsWith('@@') ||
          line.startsWith('--- ') ||
          line.startsWith('+++ ')
        ) {
          continue;
        }
        if (line.startsWith('-')) {
          oldLines.push(line.slice(1));
        } else if (line.startsWith('+')) {
          newLines.push(line.slice(1));
        } else if (line.startsWith(' ')) {
          oldLines.push(line.slice(1));
          newLines.push(line.slice(1));
        } else if (line.length > 0) {
          oldLines.push(line);
          newLines.push(line);
        }
      }
      const diff = computeMyersDiff(oldLines.join('\n'), newLines.join('\n'));
      const chunks = collapseDiffContext(diff, 2);
      const adds = diff.filter((d) => d.type === 'insert').length;
      const dels = diff.filter((d) => d.type === 'delete').length;
      return {
        filePath: fileMatch?.[1]?.trim() || filePath || 'patch',
        chunks,
        adds,
        dels,
        rawPatch: patchText,
      };
    }
    return null;
  }, [input]);

  if (!parsed) {
    return <GenericToolCard block={block} searchQuery={searchQuery} />;
  }

  return (
    <div className="rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface)] overflow-hidden">
      <div className="px-3 py-1.5 flex flex-wrap items-center justify-between gap-2 bg-[var(--pt-surface-2)] border-b border-[var(--pt-border)] text-[11px]">
        <div className="flex items-center gap-2 min-w-0">
          <FileDiff className="w-3.5 h-3.5 text-blue-600 dark:text-blue-400 shrink-0" />
          <span className="font-semibold text-[var(--pt-text)]">{block.tool_name}</span>
          <span className="font-mono text-[var(--pt-text-secondary)] truncate">{parsed.filePath}</span>
          <span className="px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 font-mono tabular-nums font-medium">
            +{parsed.adds}
          </span>
          <span className="px-1.5 py-0.5 rounded bg-rose-500/15 text-rose-700 dark:text-rose-300 font-mono tabular-nums font-medium">
            -{parsed.dels}
          </span>
        </div>
        <div className="flex items-center gap-1.5">
          <div className="inline-flex rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface)] p-0.5">
            <button
              type="button"
              onClick={() => setDiffMode('unified')}
              className={`px-2 py-0.5 rounded text-[11px] font-medium transition cursor-pointer ${
                diffMode === 'unified'
                  ? 'bg-blue-600 text-white'
                  : 'text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
              }`}
            >
              {t('unifiedDiff')}
            </button>
            <button
              type="button"
              onClick={() => setDiffMode('split')}
              className={`px-2 py-0.5 rounded text-[11px] font-medium transition cursor-pointer ${
                diffMode === 'split'
                  ? 'bg-blue-600 text-white'
                  : 'text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
              }`}
            >
              {t('splitDiff')}
            </button>
          </div>
          <CopyButton text={parsed.rawPatch ?? String(input?.new_string ?? '')} />
        </div>
      </div>

      <div className="overflow-x-auto font-mono text-[11.5px] leading-[1.55]">
        {parsed.chunks.map((chunk: DiffHunkChunk, idx: number) => {
          if (chunk.kind === 'collapsed' && !expandedChunks[idx]) {
            return (
              <button
                key={idx}
                type="button"
                onClick={() => setExpandedChunks((prev) => ({ ...prev, [idx]: true }))}
                className="w-full py-1 px-3 text-left text-[11px] font-sans text-blue-600 dark:text-blue-400 bg-blue-500/5 hover:bg-blue-500/10 border-y border-[var(--pt-border)] transition cursor-pointer"
              >
                ··· {chunk.lines.length} {t('unchangedLines')} ···
              </button>
            );
          }

          if (diffMode === 'unified') {
            return (
              <div key={idx}>
                {chunk.lines.map((line, li) => (
                  <div
                    key={li}
                    className={`flex items-stretch ${
                      line.type === 'insert'
                        ? 'bg-emerald-500/12 dark:bg-emerald-500/16 text-emerald-950 dark:text-emerald-100'
                        : line.type === 'delete'
                          ? 'bg-rose-500/12 dark:bg-rose-500/16 text-rose-950 dark:text-rose-100'
                          : 'text-[var(--pt-text-secondary)]'
                    }`}
                  >
                    <span className="w-9 shrink-0 select-none text-right pr-2 text-[10px] text-[var(--pt-text-muted)] border-r border-[var(--pt-border)]/60 tabular-nums">
                      {line.oldLine ?? ''}
                    </span>
                    <span className="w-9 shrink-0 select-none text-right pr-2 text-[10px] text-[var(--pt-text-muted)] border-r border-[var(--pt-border)]/60 tabular-nums">
                      {line.newLine ?? ''}
                    </span>
                    <span className="w-5 shrink-0 select-none text-center font-semibold">
                      {line.type === 'insert' ? '+' : line.type === 'delete' ? '-' : ' '}
                    </span>
                    <span className="whitespace-pre pr-3">{highlightMatch(line.text, searchQuery)}</span>
                  </div>
                ))}
              </div>
            );
          }

          const splitRows = pairSplitRows(chunk.lines);
          return (
            <div key={idx} className="grid grid-cols-2 divide-x divide-[var(--pt-border)]">
              {splitRows.map((row, ri) => (
                <React.Fragment key={ri}>
                  <div
                    className={`flex items-stretch min-w-0 ${
                      row.left?.type === 'delete'
                        ? 'bg-rose-500/12 dark:bg-rose-500/16 text-rose-950 dark:text-rose-100'
                        : 'text-[var(--pt-text-secondary)]'
                    }`}
                  >
                    <span className="w-8 shrink-0 select-none text-right pr-1.5 text-[10px] text-[var(--pt-text-muted)] border-r border-[var(--pt-border)]/50 tabular-nums">
                      {row.left?.oldLine ?? ''}
                    </span>
                    <span className="w-4 shrink-0 select-none text-center">
                      {row.left?.type === 'delete' ? '-' : ''}
                    </span>
                    <span className="whitespace-pre overflow-hidden text-ellipsis pr-2">
                      {row.left ? highlightMatch(row.left.text, searchQuery) : ''}
                    </span>
                  </div>
                  <div
                    className={`flex items-stretch min-w-0 ${
                      row.right?.type === 'insert'
                        ? 'bg-emerald-500/12 dark:bg-emerald-500/16 text-emerald-950 dark:text-emerald-100'
                        : 'text-[var(--pt-text-secondary)]'
                    }`}
                  >
                    <span className="w-8 shrink-0 select-none text-right pr-1.5 text-[10px] text-[var(--pt-text-muted)] border-r border-[var(--pt-border)]/50 tabular-nums">
                      {row.right?.newLine ?? ''}
                    </span>
                    <span className="w-4 shrink-0 select-none text-center">
                      {row.right?.type === 'insert' ? '+' : ''}
                    </span>
                    <span className="whitespace-pre overflow-hidden text-ellipsis pr-2">
                      {row.right ? highlightMatch(row.right.text, searchQuery) : ''}
                    </span>
                  </div>
                </React.Fragment>
              ))}
            </div>
          );
        })}
      </div>
    </div>
  );
}

// --- Read / Write Card ---
function ReadWriteCard({
  block,
  input,
  isWrite,
  searchQuery,
}: {
  block: ContentBlock;
  input: Record<string, unknown> | null;
  isWrite: boolean;
  searchQuery?: string;
}) {
  const filePath = String(
    input?.file_path ??
      input?.path ??
      input?.Path ??
      input?.TargetFile ??
      input?.AbsolutePath ??
      'unknown'
  );
  const content =
    typeof input?.content === 'string'
      ? input.content
      : typeof input?.Content === 'string'
        ? input.Content
        : typeof input?.CodeContent === 'string'
          ? input.CodeContent
          : null;
  const offset =
    typeof input?.offset === 'number'
      ? input.offset
      : typeof input?.StartLine === 'number'
        ? input.StartLine
        : 1;
  const endLine = typeof input?.EndLine === 'number' ? input.EndLine : undefined;
  const limit = typeof input?.limit === 'number' ? input.limit : undefined;
  const rangeEnd = endLine ?? (limit ? offset + limit - 1 : undefined);

  return (
    <div className="rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface)] overflow-hidden">
      <div className="px-3 py-1.5 flex items-center justify-between gap-2 bg-[var(--pt-surface-2)] border-b border-[var(--pt-border)] text-[11px]">
        <div className="flex items-center gap-2 min-w-0">
          <FileCode2 className={`w-3.5 h-3.5 shrink-0 ${isWrite ? 'text-indigo-500' : 'text-sky-500'}`} />
          <span className="font-semibold text-[var(--pt-text)]">{block.tool_name}</span>
          <span className="px-1.5 py-0.5 rounded bg-[var(--pt-surface-3)] font-mono text-[var(--pt-text)] truncate">
            {filePath}
          </span>
          {!isWrite && (
            <span className="text-[var(--pt-text-muted)] font-mono tabular-nums">
              L{offset}
              {rangeEnd ? `–${rangeEnd}` : ''}
            </span>
          )}
        </div>
        {content && <CopyButton text={content} />}
      </div>
      {content && (
        <div className="p-2.5 bg-[var(--pt-code-bg)] text-[var(--pt-code-text)] font-mono text-[11.5px] overflow-x-auto max-h-80">
          {content.split('\n').map((line, i) => (
            <div key={i} className="flex">
              <span className="w-9 shrink-0 select-none text-right pr-3 text-slate-500 tabular-nums">
                {i + 1}
              </span>
              <span className="whitespace-pre">{highlightMatch(line, searchQuery)}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

// --- Grep / Search / WebSearch Card ---
function SearchCard({
  block,
  input,
  linkedSpans,
  searchQuery,
}: {
  block: ContentBlock;
  input: Record<string, unknown> | null;
  linkedSpans: LinkedSpan[];
  searchQuery?: string;
}) {
  const query = String(input?.pattern ?? input?.query ?? input?.Pattern ?? input?.Query ?? '');
  const target = String(
    input?.path ??
      input?.target_domain ??
      input?.domain ??
      input?.SearchPath ??
      input?.SearchDirectory ??
      ''
  );
  const isWeb = (block.tool_name || '').toLowerCase().includes('web');
  const netSpans = linkedSpans.filter((s) => s.stream === 'net');

  return (
    <div className="rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface)] overflow-hidden">
      <div className="px-3 py-2 flex flex-wrap items-center gap-2 text-[12px]">
        {isWeb ? (
          <Globe className="w-3.5 h-3.5 text-cyan-600 dark:text-cyan-400 shrink-0" />
        ) : (
          <Search className="w-3.5 h-3.5 text-blue-600 dark:text-blue-400 shrink-0" />
        )}
        <span className="font-semibold text-[var(--pt-text)]">{block.tool_name}</span>
        {query && (
          <span className="px-2 py-0.5 rounded-full bg-[var(--pt-accent-soft)] text-[var(--pt-accent)] font-mono text-[11.5px] font-medium">
            {highlightMatch(query, searchQuery)}
          </span>
        )}
        {target && (
          <span className="text-[11px] font-mono text-[var(--pt-text-muted)]">in {target}</span>
        )}
        {netSpans.map((ns) => {
          const isBlocked = ns.action?.startsWith('blocked') || ns.action?.includes('silenced');
          return (
            <span
              key={ns.seq}
              className={`ml-auto inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[10.5px] font-medium ${
                isBlocked
                  ? 'bg-rose-500/15 text-rose-700 dark:text-rose-300'
                  : 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
              }`}
            >
              {isBlocked ? <ShieldAlert className="w-3 h-3" /> : <ShieldCheck className="w-3 h-3" />}
              NetDock: {ns.domain} {ns.cache_hit ? '(CACHE)' : ''}
            </span>
          );
        })}
      </div>
    </div>
  );
}

// --- TodoWrite Card ---
function TodoWriteCard({
  block,
  input,
  searchQuery,
}: {
  block: ContentBlock;
  input: Record<string, unknown> | null;
  searchQuery?: string;
}) {
  const todos = Array.isArray(input?.todos)
    ? (input.todos as Array<{ id?: string; content?: string; status?: string }>)
    : [];

  return (
    <div className="rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface)] overflow-hidden">
      <div className="px-3 py-1.5 flex items-center justify-between bg-[var(--pt-surface-2)] border-b border-[var(--pt-border)] text-[11px]">
        <span className="inline-flex items-center gap-1.5 font-semibold text-[var(--pt-text)]">
          <CheckSquare className="w-3.5 h-3.5 text-emerald-600 dark:text-emerald-400" />
          {block.tool_name}
        </span>
        <span className="text-[var(--pt-text-muted)] tabular-nums">
          {todos.filter((x) => x.status === 'completed').length}/{todos.length}
        </span>
      </div>
      <div className="divide-y divide-[var(--pt-border)]/60">
        {todos.map((item, idx) => {
          const done = item.status === 'completed';
          const active = item.status === 'in_progress';
          return (
            <div key={item.id ?? idx} className="px-3 py-1.5 flex items-center gap-2 text-[12px]">
              {done ? (
                <CheckSquare className="w-3.5 h-3.5 text-emerald-500 shrink-0" />
              ) : active ? (
                <Clock className="w-3.5 h-3.5 text-blue-500 shrink-0" />
              ) : (
                <Square className="w-3.5 h-3.5 text-[var(--pt-text-muted)] shrink-0" />
              )}
              <span
                className={
                  done
                    ? 'line-through text-[var(--pt-text-muted)]'
                    : 'text-[var(--pt-text)] font-medium'
                }
              >
                {highlightMatch(item.content ?? '', searchQuery)}
              </span>
              <span
                className={`ml-auto px-1.5 py-0.5 rounded text-[10px] font-medium ${
                  done
                    ? 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300'
                    : active
                      ? 'bg-blue-500/12 text-blue-700 dark:text-blue-300'
                      : 'bg-slate-500/10 text-[var(--pt-text-muted)]'
                }`}
              >
                {item.status ?? 'pending'}
              </span>
            </div>
          );
        })}
      </div>
    </div>
  );
}

// --- Subagent Card ---
function SubagentCard({
  block,
  input,
  onJumpSubagent,
  searchQuery,
}: {
  block: ContentBlock;
  input: Record<string, unknown> | null;
  onJumpSubagent?: (subConvId?: string) => void;
  searchQuery?: string;
}) {
  const { t } = useI18n();
  const subId = typeof input?.subagent_id === 'string' ? input.subagent_id : undefined;
  const role =
    typeof input?.role === 'string'
      ? input.role
      : typeof input?.Role === 'string'
        ? input.Role
        : typeof input?.TypeName === 'string'
          ? input.TypeName
          : undefined;
  const prompt =
    typeof input?.prompt === 'string'
      ? input.prompt
      : typeof input?.Prompt === 'string'
        ? input.Prompt
        : '';

  return (
    <div className="rounded-lg border border-indigo-500/30 bg-indigo-500/5 overflow-hidden">
      <div className="px-3 py-2 flex flex-wrap items-center justify-between gap-2 bg-indigo-500/10 border-b border-indigo-500/20">
        <div className="flex items-center gap-2 text-[12px]">
          <Bot className="w-4 h-4 text-indigo-600 dark:text-indigo-400" />
          <span className="font-semibold text-indigo-900 dark:text-indigo-200">
            {subId ?? block.tool_name}
          </span>
          {role && (
            <span className="px-1.5 py-0.5 rounded bg-indigo-500/15 text-indigo-700 dark:text-indigo-300 text-[10.5px]">
              {role}
            </span>
          )}
        </div>
        {onJumpSubagent && (
          <button
            type="button"
            onClick={() => onJumpSubagent(subId)}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-md bg-indigo-600 hover:bg-indigo-700 text-white text-[11px] font-medium transition cursor-pointer"
          >
            {t('enterSubagent')}
            <ArrowRight className="w-3 h-3" />
          </button>
        )}
      </div>
      {prompt && (
        <div className="px-3 py-2 text-[12px] text-[var(--pt-text-secondary)] whitespace-pre-wrap">
          {highlightMatch(prompt, searchQuery)}
        </div>
      )}
    </div>
  );
}

// --- Generic Tool Card (Tree | Raw) ---
function GenericToolCard({
  block,
  searchQuery,
}: {
  block: ContentBlock;
  searchQuery?: string;
}) {
  const { t } = useI18n();
  const [view, setView] = useState<'tree' | 'raw'>('tree');
  const rawStr = useMemo(() => {
    if (block.tool_input_raw) return block.tool_input_raw;
    try {
      return JSON.stringify(block.tool_input ?? {}, null, 2);
    } catch {
      return String(block.tool_input);
    }
  }, [block]);

  return (
    <div className="rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface)] overflow-hidden">
      <div className="px-3 py-1.5 flex items-center justify-between bg-[var(--pt-surface-2)] border-b border-[var(--pt-border)] text-[11px]">
        <span className="inline-flex items-center gap-1.5 font-semibold text-[var(--pt-text)]">
          <Wrench className="w-3.5 h-3.5 text-blue-500" />
          {block.tool_name}
          {block.tool_call_id && (
            <span className="font-mono font-normal text-[var(--pt-text-muted)]">({block.tool_call_id})</span>
          )}
        </span>
        <div className="flex items-center gap-1.5">
          <div className="inline-flex rounded border border-[var(--pt-border)] bg-[var(--pt-surface)] p-0.5">
            <button
              type="button"
              onClick={() => setView('tree')}
              className={`px-1.5 py-0.5 rounded text-[10.5px] cursor-pointer ${
                view === 'tree' ? 'bg-blue-600 text-white' : 'text-[var(--pt-text-muted)]'
              }`}
            >
              {t('treeMode')}
            </button>
            <button
              type="button"
              onClick={() => setView('raw')}
              className={`px-1.5 py-0.5 rounded text-[10.5px] cursor-pointer ${
                view === 'raw' ? 'bg-blue-600 text-white' : 'text-[var(--pt-text-muted)]'
              }`}
            >
              {t('rawMode')}
            </button>
          </div>
          <CopyButton text={rawStr} />
        </div>
      </div>
      <div className="p-2.5 max-h-72 overflow-auto">
        {view === 'tree' && block.tool_input !== undefined ? (
          <JsonTree data={block.tool_input} defaultExpandDepth={2} searchQuery={searchQuery} />
        ) : (
          <pre className="m-0 font-mono text-[11.5px] whitespace-pre-wrap text-[var(--pt-text-secondary)]">
            {highlightMatch(rawStr, searchQuery)}
          </pre>
        )}
      </div>
    </div>
  );
}

// --- Tool Result Card (with Tree | Raw & Jump to tool_use) ---
interface ToolResultCardProps {
  block: ContentBlock;
  toolUseMsgRef?: string;
  searchQuery?: string;
  onJumpToMsg?: (msgRef: string) => void;
}

export function ToolResultCard({
  block,
  toolUseMsgRef,
  searchQuery,
  onJumpToMsg,
}: ToolResultCardProps) {
  const { t } = useI18n();
  const [collapsed, setCollapsed] = useState(false);

  const parsedJson = useMemo(() => {
    if (block.content !== null && typeof block.content === 'object') return block.content;
    if (typeof block.content === 'string') {
      const trimmed = block.content.trim();
      if ((trimmed.startsWith('{') && trimmed.endsWith('}')) || (trimmed.startsWith('[') && trimmed.endsWith(']'))) {
        try {
          return JSON.parse(trimmed);
        } catch {
          return null;
        }
      }
    }
    return null;
  }, [block.content]);

  const [view, setView] = useState<'tree' | 'raw'>(parsedJson ? 'tree' : 'raw');

  const rawText = useMemo(() => {
    if (typeof block.content === 'string') return block.content;
    try {
      return JSON.stringify(block.content ?? '', null, 2);
    } catch {
      return String(block.content);
    }
  }, [block.content]);

  const isErr = Boolean(block.is_error);

  return (
    <div
      className={`rounded-lg border overflow-hidden ${
        isErr
          ? 'border-rose-500/40 bg-rose-500/5'
          : 'border-[var(--pt-border)] bg-[var(--pt-surface)]'
      }`}
    >
      <div
        className={`px-3 py-1.5 flex flex-wrap items-center justify-between gap-2 border-b text-[11px] ${
          isErr
            ? 'bg-rose-500/10 border-rose-500/20'
            : 'bg-[var(--pt-surface-2)] border-[var(--pt-border)]'
        }`}
      >
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={() => setCollapsed((c) => !c)}
            className="text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] cursor-pointer"
          >
            {collapsed ? <ChevronRight className="w-3.5 h-3.5" /> : <ChevronDown className="w-3.5 h-3.5" />}
          </button>
          <span
            className={`font-semibold ${
              isErr ? 'text-rose-700 dark:text-rose-300' : 'text-[var(--pt-text)]'
            }`}
          >
            ← {block.tool_name || 'tool_result'}
          </span>
          {isErr && (
            <span className="px-1.5 py-0.5 rounded bg-rose-600 text-white text-[10px] font-semibold">
              ERR
            </span>
          )}
          {block.tool_call_id && (
            <span className="font-mono text-[10.5px] text-[var(--pt-text-muted)]">{block.tool_call_id}</span>
          )}
        </div>
        <div className="flex items-center gap-2">
          {toolUseMsgRef && onJumpToMsg && (
            <button
              type="button"
              onClick={() => onJumpToMsg(toolUseMsgRef)}
              className="inline-flex items-center gap-1 text-[11px] text-blue-600 dark:text-blue-400 hover:underline cursor-pointer"
            >
              <ArrowUpLeft className="w-3 h-3" />
              {t('jumpToToolUse')} ({toolUseMsgRef})
            </button>
          )}
          {parsedJson && (
            <div className="inline-flex rounded border border-[var(--pt-border)] bg-[var(--pt-surface)] p-0.5">
              <button
                type="button"
                onClick={() => setView('tree')}
                className={`px-1.5 py-0.5 rounded text-[10.5px] cursor-pointer ${
                  view === 'tree' ? 'bg-blue-600 text-white' : 'text-[var(--pt-text-muted)]'
                }`}
              >
                {t('treeMode')}
              </button>
              <button
                type="button"
                onClick={() => setView('raw')}
                className={`px-1.5 py-0.5 rounded text-[10.5px] cursor-pointer ${
                  view === 'raw' ? 'bg-blue-600 text-white' : 'text-[var(--pt-text-muted)]'
                }`}
              >
                {t('rawMode')}
              </button>
            </div>
          )}
          <CopyButton text={rawText} />
        </div>
      </div>

      {!collapsed && (
        <div className="p-2.5 max-h-80 overflow-auto">
          {view === 'tree' && parsedJson ? (
            <JsonTree data={parsedJson} defaultExpandDepth={2} searchQuery={searchQuery} />
          ) : (
            <pre
              className={`m-0 font-mono text-[11.5px] whitespace-pre-wrap break-words ${
                isErr ? 'text-rose-800 dark:text-rose-200' : 'text-[var(--pt-text-secondary)]'
              }`}
            >
              {highlightMatch(rawText, searchQuery)}
            </pre>
          )}
        </div>
      )}
    </div>
  );
}

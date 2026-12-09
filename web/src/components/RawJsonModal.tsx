import { useEffect, useMemo, useState } from 'react';
import { X, Search, Copy, Check, Braces } from 'lucide-react';
import type { TrialRawResponse } from '../types/traj';
import { useI18n } from '../i18n';
import { JsonTree, highlightMatch } from './JsonTree';

interface RawJsonContentProps {
  raw: TrialRawResponse | null;
  focusSeq?: number | null;
}

export function RawJsonContent({ raw, focusSeq }: RawJsonContentProps) {
  const { t } = useI18n();
  const [mode, setMode] = useState<'pretty' | 'tree' | 'raw'>('pretty');
  const [filter, setFilter] = useState('');
  const [selectedIdx, setSelectedIdx] = useState<number | null>(null);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!raw || focusSeq == null) return;
    const idx = raw.records.findIndex(
      (r) => typeof r === 'object' && r !== null && (r as { seq?: number }).seq === focusSeq
    );
    if (idx >= 0) {
      setSelectedIdx(idx);
      setMode('pretty');
    }
  }, [raw, focusSeq]);

  const filteredRecords = useMemo(() => {
    if (!raw) return [] as Array<{ idx: number; rec: unknown; str: string }>;
    const q = filter.trim().toLowerCase();
    return raw.records
      .map((rec, idx) => ({ idx, rec, str: JSON.stringify(rec) }))
      .filter((item) => !q || item.str.toLowerCase().includes(q));
  }, [raw, filter]);

  const fullRawString = useMemo(() => {
    if (!raw) return '';
    return filteredRecords.map((r) => JSON.stringify(r.rec)).join('\n');
  }, [raw, filteredRecords]);

  if (!raw) {
    return (
      <div className="p-8 text-center text-[var(--pt-text-muted)]">{t('loading')}</div>
    );
  }

  const handleCopy = () => {
    navigator.clipboard?.writeText(fullRawString).catch(() => {});
    setCopied(true);
    setTimeout(() => setCopied(false), 1400);
  };

  return (
    <div className="flex flex-col h-full min-h-0">
      {/* Mode & Search Bar */}
      <div className="px-4 py-2.5 border-b border-[var(--pt-border)] bg-[var(--pt-surface)] flex flex-wrap items-center justify-between gap-2 shrink-0">
        <div className="flex items-center gap-2">
          <div className="inline-flex rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)] p-0.5">
            {(['raw', 'tree', 'pretty'] as const).map((m) => (
              <button
                key={m}
                type="button"
                onClick={() => setMode(m)}
                className={`px-2.5 py-1 rounded-md text-[11.5px] font-medium transition cursor-pointer ${
                  mode === m
                    ? 'bg-blue-600 text-white shadow-xs'
                    : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
                }`}
              >
                {m === 'raw' ? t('rawMode') : m === 'tree' ? t('treeMode') : t('prettyMode')}
              </button>
            ))}
          </div>
          <span className="font-mono text-[11px] text-[var(--pt-text-muted)] hidden sm:inline tabular-nums">
            {raw.format} · {filteredRecords.length}/{raw.total_lines} lines
          </span>
        </div>

        <div className="flex items-center gap-2">
          <div className="relative">
            <Search className="w-3.5 h-3.5 text-[var(--pt-text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2" />
            <input
              type="text"
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              placeholder={t('filterRecords')}
              className="pl-8 pr-3 py-1 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[12px] text-[var(--pt-text)] focus:outline-none focus:border-blue-500 w-52"
            />
          </div>
          <button
            type="button"
            onClick={handleCopy}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[11.5px] text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] cursor-pointer"
          >
            {copied ? <Check className="w-3.5 h-3.5 text-emerald-500" /> : <Copy className="w-3.5 h-3.5" />}
            {copied ? t('copied') : t('copyCode')}
          </button>
        </div>
      </div>

      {/* Body */}
      <div className="flex-1 min-h-0 overflow-hidden">
        {mode === 'raw' && (
          <div className="h-full overflow-auto p-4 bg-[var(--pt-code-bg)] text-[var(--pt-code-text)] font-mono text-[11.5px] leading-relaxed">
            {filteredRecords.map((item) => (
              <div key={item.idx} className="flex border-b border-slate-800/70 py-1">
                <span className="w-10 shrink-0 select-none text-right pr-3 text-slate-500 tabular-nums">
                  {item.idx + 1}
                </span>
                <span className="whitespace-pre-wrap break-all">
                  {highlightMatch(item.str, filter)}
                </span>
              </div>
            ))}
          </div>
        )}

        {mode === 'tree' && (
          <div className="h-full overflow-auto p-4 bg-[var(--pt-surface)]">
            <JsonTree
              data={selectedIdx !== null && raw.records[selectedIdx] ? raw.records[selectedIdx] : filteredRecords.map((r) => r.rec)}
              defaultExpandDepth={2}
              searchQuery={filter}
            />
          </div>
        )}

        {mode === 'pretty' && (
          <div className="h-full flex min-h-0">
            {/* Left Per-Record Index */}
            <div className="w-60 shrink-0 border-r border-[var(--pt-border)] bg-[var(--pt-surface-2)] overflow-y-auto divide-y divide-[var(--pt-border)]/70">
              {filteredRecords.map((item) => {
                const obj = item.rec as { seq?: number; ref?: string; role?: string; model?: string };
                const active = selectedIdx === item.idx || (selectedIdx === null && item.idx === filteredRecords[0]?.idx);
                return (
                  <button
                    key={item.idx}
                    type="button"
                    onClick={() => setSelectedIdx(item.idx)}
                    className={`w-full px-3 py-2 text-left transition cursor-pointer ${
                      active
                        ? 'bg-[var(--pt-accent-soft)] border-l-2 border-l-blue-600'
                        : 'hover:bg-[var(--pt-surface)]'
                    }`}
                  >
                    <div className="flex items-center justify-between text-[11px] font-mono">
                      <span className="font-semibold text-[var(--pt-text)] tabular-nums">
                        #{obj?.seq ?? item.idx + 1} {obj?.ref ? `(${obj.ref})` : ''}
                      </span>
                      {obj?.role && (
                        <span className="uppercase text-[10px] text-[var(--pt-text-muted)]">
                          {obj.role}
                        </span>
                      )}
                    </div>
                    <div className="mt-0.5 text-[10.5px] font-mono text-[var(--pt-text-muted)] truncate">
                      {item.str.slice(0, 72)}
                    </div>
                  </button>
                );
              })}
            </div>

            {/* Right Pretty JSON Panel */}
            <div className="flex-1 overflow-auto p-4 bg-[var(--pt-surface)]">
              {(() => {
                const target =
                  (selectedIdx !== null ? raw.records[selectedIdx] : filteredRecords[0]?.rec) ?? null;
                if (!target) {
                  return <div className="text-[var(--pt-text-muted)]">{t('noMatches')}</div>;
                }
                return (
                  <div className="space-y-3">
                    <JsonTree data={target} defaultExpandDepth={3} searchQuery={filter} />
                    <details className="pt-2 border-t border-[var(--pt-border)]">
                      <summary className="text-[11px] font-medium text-[var(--pt-text-muted)] cursor-pointer">
                        Formatted JSON Source
                      </summary>
                      <pre className="mt-2 p-3 rounded-lg bg-[var(--pt-code-bg)] text-[var(--pt-code-text)] font-mono text-[11.5px] overflow-x-auto whitespace-pre-wrap">
                        {highlightMatch(JSON.stringify(target, null, 2), filter)}
                      </pre>
                    </details>
                  </div>
                );
              })()}
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

interface RawJsonModalProps {
  open: boolean;
  raw: TrialRawResponse | null;
  focusSeq?: number | null;
  onClose: () => void;
}

export function RawJsonModal({ open, raw, focusSeq, onClose }: RawJsonModalProps) {
  const { t } = useI18n();
  if (!open) return null;

  return (
    <div
      className="fixed inset-0 z-50 bg-slate-950/55 backdrop-blur-[2px] flex items-center justify-center p-4"
      onClick={onClose}
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-5xl h-[82vh] rounded-xl border border-[var(--pt-border-strong)] bg-[var(--pt-surface)] shadow-2xl flex flex-col overflow-hidden"
      >
        <div className="px-4 py-2.5 border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)] flex items-center justify-between">
          <div className="flex items-center gap-2 text-[13px] font-semibold text-[var(--pt-text)]">
            <Braces className="w-4 h-4 text-blue-600 dark:text-blue-400" />
            <span>{t('rawJson')}</span>
            {raw?.source_path && (
              <span className="font-mono text-[11px] font-normal text-[var(--pt-text-muted)] truncate max-w-md">
                {raw.source_path}
              </span>
            )}
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1 rounded-md text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] hover:bg-[var(--pt-surface-3)] cursor-pointer"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
        <div className="flex-1 min-h-0">
          <RawJsonContent raw={raw} focusSeq={focusSeq} />
        </div>
      </div>
    </div>
  );
}

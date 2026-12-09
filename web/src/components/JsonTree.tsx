import React, { useState } from 'react';
import { ChevronRight, ChevronDown, Copy, Check } from 'lucide-react';
import { useI18n } from '../i18n';

interface JsonTreeProps {
  data: unknown;
  defaultExpandDepth?: number;
  rootPath?: string;
  searchQuery?: string;
}

export function JsonTree({
  data,
  defaultExpandDepth = 2,
  rootPath = '$',
  searchQuery,
}: JsonTreeProps) {
  const { t } = useI18n();
  const [expandAllVersion, setExpandAllVersion] = useState(0);
  const [expandAllTarget, setExpandAllTarget] = useState<boolean | null>(null);

  return (
    <div className="font-mono text-[12px] leading-relaxed">
      <div className="flex items-center gap-2 mb-1.5 text-[11px] font-sans">
        <button
          type="button"
          onClick={() => {
            setExpandAllTarget(true);
            setExpandAllVersion((v) => v + 1);
          }}
          className="px-2 py-0.5 rounded border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] hover:border-[var(--pt-border-strong)] transition cursor-pointer"
        >
          {t('expandTreeAll')}
        </button>
        <button
          type="button"
          onClick={() => {
            setExpandAllTarget(false);
            setExpandAllVersion((v) => v + 1);
          }}
          className="px-2 py-0.5 rounded border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] hover:border-[var(--pt-border-strong)] transition cursor-pointer"
        >
          {t('collapseTreeAll')}
        </button>
      </div>
      <div className="overflow-x-auto">
        <JsonNode
          value={data}
          path={rootPath}
          depth={0}
          defaultExpandDepth={defaultExpandDepth}
          expandAllVersion={expandAllVersion}
          expandAllTarget={expandAllTarget}
          searchQuery={searchQuery}
        />
      </div>
    </div>
  );
}

interface JsonNodeProps {
  keyName?: string;
  value: unknown;
  path: string;
  depth: number;
  defaultExpandDepth: number;
  expandAllVersion: number;
  expandAllTarget: boolean | null;
  searchQuery?: string;
}

function JsonNode({
  keyName,
  value,
  path,
  depth,
  defaultExpandDepth,
  expandAllVersion,
  expandAllTarget,
  searchQuery,
}: JsonNodeProps) {
  const { t } = useI18n();
  const [open, setOpen] = useState(depth < defaultExpandDepth);
  const [copiedPath, setCopiedPath] = useState(false);

  React.useEffect(() => {
    if (expandAllVersion > 0 && expandAllTarget !== null) {
      setOpen(expandAllTarget);
    }
  }, [expandAllVersion, expandAllTarget]);

  const handleCopyPath = (e: React.MouseEvent) => {
    e.stopPropagation();
    navigator.clipboard?.writeText(path).catch(() => {});
    setCopiedPath(true);
    setTimeout(() => setCopiedPath(false), 1200);
  };

  const isArr = Array.isArray(value);
  const isObj = value !== null && typeof value === 'object' && !isArr;

  const renderKey = () =>
    keyName !== undefined ? (
      <span className="text-sky-700 dark:text-sky-300 font-medium mr-1">
        {highlightMatch(keyName, searchQuery)}
        <span className="text-[var(--pt-text-muted)]">:</span>
      </span>
    ) : null;

  const copyBtn = (
    <button
      type="button"
      onClick={handleCopyPath}
      title={`${t('copyPath')}: ${path}`}
      className="opacity-0 group-hover/node:opacity-100 ml-1.5 inline-flex items-center gap-0.5 px-1 py-0 rounded text-[10px] font-sans text-[var(--pt-text-muted)] hover:text-[var(--pt-accent)] hover:bg-[var(--pt-accent-soft)] transition cursor-pointer"
    >
      {copiedPath ? <Check className="w-2.5 h-2.5 text-emerald-500" /> : <Copy className="w-2.5 h-2.5" />}
    </button>
  );

  if (!isArr && !isObj) {
    return (
      <div className="group/node flex items-start py-0.5 pl-4 hover:bg-[var(--pt-surface-3)]/60 rounded">
        {renderKey()}
        <PrimitiveValue value={value} searchQuery={searchQuery} />
        {copyBtn}
      </div>
    );
  }

  const entries = isArr
    ? (value as unknown[]).map((v, i) => [String(i), v] as const)
    : Object.entries(value as Record<string, unknown>);

  const openBracket = isArr ? '[' : '{';
  const closeBracket = isArr ? ']' : '}';

  if (entries.length === 0) {
    return (
      <div className="group/node flex items-center py-0.5 pl-4 hover:bg-[var(--pt-surface-3)]/60 rounded">
        {renderKey()}
        <span className="text-[var(--pt-text-muted)]">
          {openBracket}
          {closeBracket}
        </span>
        {copyBtn}
      </div>
    );
  }

  return (
    <div>
      <div
        onClick={() => setOpen((o) => !o)}
        className="group/node flex items-center py-0.5 hover:bg-[var(--pt-surface-3)]/60 rounded cursor-pointer select-none"
      >
        <span className="w-4 h-4 inline-flex items-center justify-center text-[var(--pt-text-muted)] shrink-0">
          {open ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
        </span>
        {renderKey()}
        <span className="text-[var(--pt-text-muted)]">{openBracket}</span>
        {!open && (
          <span className="text-[11px] text-[var(--pt-text-muted)] mx-1">
            {isArr ? `${entries.length} items` : `${entries.length} keys`}
          </span>
        )}
        {!open && <span className="text-[var(--pt-text-muted)]">{closeBracket}</span>}
        {copyBtn}
      </div>
      {open && (
        <div className="pl-4 border-l border-[var(--pt-border)] ml-2">
          {entries.map(([k, v]) => {
            const childPath = isArr ? `${path}[${k}]` : `${path}.${k}`;
            return (
              <JsonNode
                key={k}
                keyName={isArr ? `[${k}]` : k}
                value={v}
                path={childPath}
                depth={depth + 1}
                defaultExpandDepth={defaultExpandDepth}
                expandAllVersion={expandAllVersion}
                expandAllTarget={expandAllTarget}
                searchQuery={searchQuery}
              />
            );
          })}
          <div className="pl-4 text-[var(--pt-text-muted)]">{closeBracket}</div>
        </div>
      )}
    </div>
  );
}

function PrimitiveValue({ value, searchQuery }: { value: unknown; searchQuery?: string }) {
  if (value === null) {
    return <span className="text-slate-400 italic">null</span>;
  }
  if (typeof value === 'boolean') {
    return <span className="text-violet-600 dark:text-violet-400 font-medium">{String(value)}</span>;
  }
  if (typeof value === 'number') {
    return <span className="text-amber-600 dark:text-amber-400 tabular-nums">{String(value)}</span>;
  }
  if (typeof value === 'string') {
    const display = value.length > 600 ? `${value.slice(0, 600)}… (${value.length} chars)` : value;
    return (
      <span className="text-emerald-700 dark:text-emerald-300 break-all whitespace-pre-wrap">
        "{highlightMatch(display, searchQuery)}"
      </span>
    );
  }
  return <span className="text-[var(--pt-text-secondary)]">{String(value)}</span>;
}

export function highlightMatch(text: string, query?: string): React.ReactNode {
  if (!query || !query.trim()) return text;
  const q = query.trim();
  const escaped = q.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const re = new RegExp(`(${escaped})`, 'gi');
  const parts = text.split(re);
  if (parts.length === 1) return text;
  return parts.map((part, i) =>
    part.toLowerCase() === q.toLowerCase() ? (
      <mark key={i} className="pt-hl">
        {part}
      </mark>
    ) : (
      part
    )
  );
}

import React, { useRef, useState } from 'react';
import {
  X,
  FolderOpen,
  Upload,
  Download,
  Trash2,
  RefreshCw,
  CheckCircle2,
  XCircle,
  BarChart3,
  Database,
  AlertCircle,
} from 'lucide-react';
import type { DatasetSummary } from '../types/traj';
import { useI18n } from '../i18n';
import { formatCost } from '../utils/format';

interface DatasetModalProps {
  open: boolean;
  datasets: DatasetSummary[];
  activeDatasetId: string | null;
  onClose: () => void;
  onSelectDataset: (id: string) => void;
  onOpenLocalPath: (path: string, label?: string) => Promise<void>;
  onUploadFile: (file: File) => Promise<void>;
  onReloadDataset?: (id: string) => Promise<void>;
  reloadingDatasetId?: string | null;
  onExportDataset?: (id: string, label: string) => Promise<void>;
  onDeleteDataset: (id: string) => Promise<void>;
}

const FORMAT_BADGE: Record<string, string> = {
  'prismbench-v1': 'bg-blue-600/12 text-blue-700 dark:text-blue-300 border-blue-500/30',
  'claude-code': 'bg-indigo-600/12 text-indigo-700 dark:text-indigo-300 border-indigo-500/30',
  'codex-cli': 'bg-emerald-600/12 text-emerald-700 dark:text-emerald-300 border-emerald-500/30',
  'atif-v1': 'bg-amber-600/12 text-amber-700 dark:text-amber-300 border-amber-500/30',
  'trajviewer-v1': 'bg-fuchsia-600/12 text-fuchsia-700 dark:text-fuchsia-300 border-fuchsia-500/30',
  'generic-jsonl': 'bg-slate-500/12 text-slate-700 dark:text-slate-300 border-slate-400/30',
};

export function DatasetModal({
  open,
  datasets,
  activeDatasetId,
  onClose,
  onSelectDataset,
  onOpenLocalPath,
  onUploadFile,
  onReloadDataset,
  reloadingDatasetId = null,
  onExportDataset,
  onDeleteDataset,
}: DatasetModalProps) {
  const { t } = useI18n();
  const [path, setPath] = useState('');
  const [label, setLabel] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [dragOver, setDragOver] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);

  if (!open) return null;

  const handleLocalSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!path.trim()) return;
    setBusy(true);
    setError(null);
    try {
      await onOpenLocalPath(path.trim(), label.trim() || undefined);
      setPath('');
      setLabel('');
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  const handleFiles = async (files: FileList | null) => {
    if (!files || files.length === 0) return;
    setBusy(true);
    setError(null);
    try {
      await onUploadFile(files[0]);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 bg-slate-950/55 backdrop-blur-[2px] flex items-center justify-center p-4"
      onClick={onClose}
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-3xl max-h-[86vh] rounded-xl border border-[var(--pt-border-strong)] bg-[var(--pt-surface)] shadow-2xl flex flex-col overflow-hidden"
      >
        {/* Header */}
        <div className="px-5 py-3.5 border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)] flex items-center justify-between">
          <div className="flex items-center gap-2">
            <Database className="w-4 h-4 text-blue-600 dark:text-blue-400" />
            <h2 className="m-0 text-[14px] font-bold text-[var(--pt-text)]">{t('manageDatasets')}</h2>
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={onClose}
              className="p-1 rounded-md text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] hover:bg-[var(--pt-surface-3)] cursor-pointer"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        <div className="flex-1 overflow-y-auto p-5 space-y-5">
          {error && (
            <div className="px-3 py-2 rounded-lg border border-rose-500/40 bg-rose-500/10 text-rose-700 dark:text-rose-200 text-[12px] flex items-center gap-2">
              <AlertCircle className="w-4 h-4 shrink-0" />
              <span>{error}</span>
            </div>
          )}

          {/* Open Local Path Form + Drag-Drop Upload */}
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <form onSubmit={handleLocalSubmit} className="surface-panel p-3.5 space-y-2.5">
              <div className="flex items-center gap-1.5 font-semibold text-[12.5px] text-[var(--pt-text)]">
                <FolderOpen className="w-4 h-4 text-blue-600 dark:text-blue-400" />
                {t('openLocalPath')}
              </div>
              <input
                type="text"
                value={path}
                onChange={(e) => setPath(e.target.value)}
                placeholder={t('localPathPlaceholder')}
                className="w-full px-2.5 py-1.5 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface)] text-[12px] font-mono text-[var(--pt-text)] focus:outline-none focus:border-blue-500"
              />
              <div className="flex items-center gap-2">
                <input
                  type="text"
                  value={label}
                  onChange={(e) => setLabel(e.target.value)}
                  placeholder={t('optionalLabelPlaceholder')}
                  className="flex-1 px-2.5 py-1.5 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface)] text-[12px] text-[var(--pt-text)] focus:outline-none focus:border-blue-500"
                />
                <button
                  type="submit"
                  disabled={busy || !path.trim()}
                  className="px-3 py-1.5 rounded-md bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white text-[12px] font-medium transition cursor-pointer shrink-0"
                >
                  {t('loadPath')}
                </button>
              </div>
            </form>

            {/* Upload Dropzone */}
            <div
              onDragOver={(e) => {
                e.preventDefault();
                setDragOver(true);
              }}
              onDragLeave={() => setDragOver(false)}
              onDrop={(e) => {
                e.preventDefault();
                setDragOver(false);
                void handleFiles(e.dataTransfer.files);
              }}
              onClick={() => fileRef.current?.click()}
              className={`surface-panel p-3.5 flex flex-col items-center justify-center text-center border-2 border-dashed transition cursor-pointer ${
                dragOver
                  ? 'border-blue-500 bg-[var(--pt-accent-soft)]'
                  : 'border-[var(--pt-border-strong)] hover:border-blue-500/60'
              }`}
            >
              <Upload className="w-6 h-6 text-blue-600 dark:text-blue-400 mb-1.5" />
              <div className="font-semibold text-[12.5px] text-[var(--pt-text)]">
                {t('uploadArchive')}
              </div>
              <div className="text-[11px] text-[var(--pt-text-muted)] mt-0.5">{t('uploadHint')}</div>
              <input
                ref={fileRef}
                type="file"
                accept=".zip,.jsonl,.json"
                className="hidden"
                onChange={(e) => void handleFiles(e.target.files)}
              />
            </div>
          </div>

          {/* Loaded Dataset Cards */}
          <div className="space-y-2">
            <div className="text-[11.5px] font-semibold uppercase tracking-wider text-[var(--pt-text-muted)]">
              {t('datasets')} ({datasets.length})
            </div>

            {datasets.length === 0 ? (
              <div className="surface-panel p-6 text-center text-[12.5px] text-[var(--pt-text-muted)]">
                {t('emptyDatasetHint')}
              </div>
            ) : (
              <div className="grid grid-cols-1 gap-2.5">
                {datasets.map((ds) => {
                  const active = ds.id === activeDatasetId;
                  const fmtClass = FORMAT_BADGE[ds.format] ?? FORMAT_BADGE['generic-jsonl'];
                  return (
                    <div
                      key={ds.id}
                      onClick={() => {
                        onSelectDataset(ds.id);
                        onClose();
                      }}
                      className={`p-3.5 rounded-lg border transition cursor-pointer flex flex-wrap items-center justify-between gap-3 ${
                        active
                          ? 'border-blue-500 bg-[var(--pt-accent-soft)] shadow-xs'
                          : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-[var(--pt-border-strong)]'
                      }`}
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="font-bold text-[13px] text-[var(--pt-text)] truncate">
                            {ds.label}
                          </span>
                          <span
                            className={`px-1.5 py-0.2 rounded border font-mono text-[10px] font-semibold ${fmtClass}`}
                          >
                            {ds.format}
                          </span>
                          <span className="px-1.5 py-0.2 rounded bg-[var(--pt-surface-3)] font-mono text-[10px] text-[var(--pt-text-muted)]">
                            {ds.source_kind}
                          </span>
                        </div>
                        <div className="mt-1 font-mono text-[11px] text-[var(--pt-text-muted)] truncate">
                          {ds.source_path}
                        </div>
                      </div>

                      <div className="flex items-center gap-3 text-[11.5px] font-mono tabular-nums shrink-0">
                        <span className="inline-flex items-center gap-1 text-emerald-600 dark:text-emerald-400 font-semibold">
                          <CheckCircle2 className="w-3.5 h-3.5" />
                          {ds.passed_count}
                        </span>
                        <span className="inline-flex items-center gap-1 text-rose-600 dark:text-rose-400 font-semibold">
                          <XCircle className="w-3.5 h-3.5" />
                          {ds.failed_count}
                        </span>
                        {(ds.evaluated_count ?? 0) > 0 && (
                          <span
                            title={t('statusEvaluated')}
                            className="inline-flex items-center gap-1 text-teal-600 dark:text-teal-400 font-semibold"
                          >
                            <BarChart3 className="w-3.5 h-3.5" />
                            {ds.evaluated_count}
                          </span>
                        )}
                        <span className="text-[var(--pt-text-secondary)]">
                          {formatCost(ds.total_cost_native, ds.currency)}
                        </span>
                        {onReloadDataset && (
                          <button
                            type="button"
                            title={reloadingDatasetId === ds.id ? t('reloadingDataset') : t('reloadDataset')}
                            disabled={reloadingDatasetId === ds.id}
                            onClick={async (e) => {
                              e.stopPropagation();
                              setError(null);
                              try {
                                await onReloadDataset(ds.id);
                              } catch (err) {
                                setError(err instanceof Error ? err.message : String(err));
                              }
                            }}
                            className="p-1 rounded text-[var(--pt-text-muted)] hover:text-blue-600 dark:hover:text-blue-400 hover:bg-blue-500/10 disabled:opacity-60 transition cursor-pointer"
                          >
                            <RefreshCw
                              className={`w-3.5 h-3.5 ${
                                reloadingDatasetId === ds.id ? 'animate-spin text-blue-600 dark:text-blue-400' : ''
                              }`}
                            />
                          </button>
                        )}
                        {onExportDataset && (
                          <button
                            type="button"
                            title={t('exportDataset')}
                            onClick={async (e) => {
                              e.stopPropagation();
                              setError(null);
                              try {
                                await onExportDataset(ds.id, ds.label);
                              } catch (err) {
                                setError(err instanceof Error ? err.message : String(err));
                              }
                            }}
                            className="p-1 rounded text-[var(--pt-text-muted)] hover:text-blue-600 dark:hover:text-blue-400 hover:bg-blue-500/10 transition cursor-pointer"
                          >
                            <Download className="w-3.5 h-3.5" />
                          </button>
                        )}
                        <button
                          type="button"
                          title={t('deleteDataset')}
                          onClick={(e) => {
                            e.stopPropagation();
                            void onDeleteDataset(ds.id);
                          }}
                          className="p-1 rounded text-[var(--pt-text-muted)] hover:text-rose-600 hover:bg-rose-500/10 transition cursor-pointer"
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}

import { useState } from 'react';
import {
  Database,
  Sun,
  Moon,
  Link2,
  Check,
  Braces,
  PanelLeftClose,
  PanelLeftOpen,
  Keyboard,
  FileSearch,
  Search,
  BarChart3,
  RefreshCw,
  Download,
} from 'lucide-react';
import type { DatasetSummary } from '../types/traj';
import type { AppViewMode } from '../types/analytics';
import { useI18n } from '../i18n';

interface TopBarProps {
  activeDataset: DatasetSummary | null;
  datasetsCount: number;
  dark: boolean;
  sidebarOpen: boolean;
  viewMode: AppViewMode;
  onChangeViewMode: (mode: 'workspace' | 'search' | 'analytics') => void;
  onToggleSidebar: () => void;
  onOpenDatasets: () => void;
  reloadingDataset?: boolean;
  onReloadDataset?: () => void;
  liveEnabled?: boolean;
  liveConnected?: boolean;
  lastSyncAt?: Date | null;
  liveAutoStopped?: boolean;
  onToggleLive?: () => void;
  onExportDataset?: () => void;
  onToggleDark: () => void;
  onCopyLink: () => void;
  onOpenRawModal: () => void;
  onOpenShortcuts: () => void;
}

function formatSyncTime(date?: Date | null): string {
  if (!date) return '';
  const hh = String(date.getHours()).padStart(2, '0');
  const mm = String(date.getMinutes()).padStart(2, '0');
  const ss = String(date.getSeconds()).padStart(2, '0');
  return `${hh}:${mm}:${ss}`;
}

export function TopBar({
  activeDataset,
  datasetsCount,
  dark,
  sidebarOpen,
  viewMode,
  onChangeViewMode,
  onToggleSidebar,
  onOpenDatasets,
  reloadingDataset = false,
  onReloadDataset,
  liveEnabled = false,
  liveConnected = false,
  lastSyncAt = null,
  liveAutoStopped = false,
  onToggleLive,
  onExportDataset,
  onToggleDark,
  onCopyLink,
  onOpenRawModal,
  onOpenShortcuts,
}: TopBarProps) {
  const { locale, toggleLocale, t } = useI18n();
  const [copied, setCopied] = useState(false);

  const handleCopy = () => {
    onCopyLink();
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  };

  const isSearchActive = viewMode === 'search';
  const isAnalyticsActive = viewMode === 'analytics' || viewMode === 'compare';
  const isWorkspaceActive = viewMode === 'workspace';
  const isWatchable = Boolean(
    activeDataset &&
      (activeDataset.watchable ??
        (activeDataset.source_kind !== 'upload' && activeDataset.source_kind !== 'zip'))
  );
  const showReload = Boolean(activeDataset && onReloadDataset);
  const showLive = Boolean(activeDataset && isWatchable && onToggleLive);
  const showExport = Boolean(activeDataset && onExportDataset);
  const syncTimeStr = formatSyncTime(lastSyncAt);
  const liveTooltip = liveEnabled
    ? `${t('liveFollow')}: ${liveConnected ? t('liveWatching') : t('liveConnecting')}${
        syncTimeStr ? ` · ${t('liveLastSync')} ${syncTimeStr}` : ''
      } (${t('liveClickToDisable')})`
    : `${t('liveFollow')}: ${liveAutoStopped ? t('liveAutoStopped') : t('livePaused')}${
        syncTimeStr ? ` · ${t('liveLastSync')} ${syncTimeStr}` : ''
      } (${t('liveClickToEnable')})`;

  return (
    <header className="shrink-0 bg-[var(--pt-surface)] border-b border-[var(--pt-border)] z-30">
      {/* 2px PrismBench signature top accent stripe */}
      <div className="h-[2px] w-full bg-blue-600" />

      <div className="h-12 px-3 flex items-center justify-between gap-2">
        {/* Left: Sidebar toggle + PrismTraj Brand + Mode Switcher + Dataset Selector */}
        <div className="flex items-center gap-2.5 min-w-0">
          {viewMode === 'workspace' && (
            <button
              type="button"
              onClick={onToggleSidebar}
              title="Toggle Sidebar"
              className="p-1.5 rounded-md text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] hover:bg-[var(--pt-surface-2)] transition cursor-pointer"
            >
              {sidebarOpen ? (
                <PanelLeftClose className="w-4 h-4" />
              ) : (
                <PanelLeftOpen className="w-4 h-4" />
              )}
            </button>
          )}

          {/* Brand Logo */}
          <div className="flex items-center gap-2 shrink-0">
            <div className="w-7 h-7 rounded-lg bg-blue-600 flex items-center justify-center shadow-xs">
              <svg
                viewBox="0 0 24 24"
                className="w-4 h-4 text-white"
                fill="none"
                stroke="currentColor"
                strokeWidth="2"
                strokeLinecap="round"
                strokeLinejoin="round"
              >
                <polygon points="12 3 21 19 3 19 12 3" />
                <line x1="12" y1="3" x2="12" y2="19" />
                <line x1="12" y1="12" x2="21" y2="19" />
              </svg>
            </div>
            <div className="leading-tight">
              <div className="font-bold text-[14px] tracking-tight text-[var(--pt-text)] flex items-center gap-1.5">
                <span>PrismTraj</span>
              </div>
              <div className="hidden 2xl:block text-[10px] text-[var(--pt-text-muted)] -mt-0.5">
                {t('appTagline')}
              </div>
            </div>
          </div>

          <div className="h-5 w-px bg-[var(--pt-border)] mx-0.5 hidden sm:block" />

          {/* Top-level Mode Switcher: 轨迹精读 | 全文搜索 | 实验对比 */}
          <div className="inline-flex items-center rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)] p-0.5 shrink-0">
            <button
              type="button"
              onClick={() => onChangeViewMode('workspace')}
              className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md text-[12px] font-semibold transition cursor-pointer ${
                isWorkspaceActive
                  ? 'bg-blue-600 text-white shadow-xs'
                  : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
              }`}
            >
              <FileSearch className="w-3.5 h-3.5" />
              <span>{t('modeWorkspace')}</span>
            </button>
            <button
              type="button"
              onClick={() => onChangeViewMode('search')}
              title={`${t('modeSearch')} (⌘K)`}
              className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md text-[12px] font-semibold transition cursor-pointer ${
                isSearchActive
                  ? 'bg-blue-600 text-white shadow-xs'
                  : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
              }`}
            >
              <Search className="w-3.5 h-3.5" />
              <span>{t('modeSearch')}</span>
              <kbd
                className={`hidden md:inline-block px-1 py-0 rounded font-mono text-[9.5px] font-medium ${
                  isSearchActive
                    ? 'bg-white/20 text-white'
                    : 'bg-[var(--pt-surface)] border border-[var(--pt-border)] text-[var(--pt-text-muted)]'
                }`}
              >
                ⌘K
              </kbd>
            </button>
            <button
              type="button"
              onClick={() => onChangeViewMode('analytics')}
              className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md text-[12px] font-semibold transition cursor-pointer ${
                isAnalyticsActive
                  ? 'bg-blue-600 text-white shadow-xs'
                  : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
              }`}
            >
              <BarChart3 className="w-3.5 h-3.5" />
              <span>{t('modeAnalytics')}</span>
            </button>
          </div>

          {/* Dataset Selector + Inline Reload / Live / Export Buttons */}
          <div className="inline-flex items-stretch min-w-0 max-w-[300px] sm:max-w-[420px] lg:max-w-[500px]">
            <button
              type="button"
              onClick={onOpenDatasets}
              className={`flex items-center gap-2 px-2.5 py-1 border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-blue-500/50 transition min-w-0 cursor-pointer ${
                showReload || showLive || showExport ? 'rounded-l-lg border-r-0' : 'rounded-lg'
              }`}
            >
              <Database className="w-3.5 h-3.5 text-blue-600 dark:text-blue-400 shrink-0" />
              <span className="text-[12px] font-medium text-[var(--pt-text)] truncate">
                {activeDataset ? activeDataset.label : t('manageDatasets')}
              </span>
              {activeDataset && (
                <span className="hidden lg:inline px-1.5 py-0 rounded bg-[var(--pt-surface-3)] font-mono text-[10px] text-[var(--pt-text-muted)] shrink-0">
                  {activeDataset.format}
                </span>
              )}
              <span className="px-1.5 py-0 rounded-full bg-blue-600/12 text-blue-700 dark:text-blue-300 font-mono text-[10px] font-semibold tabular-nums shrink-0">
                {datasetsCount}
              </span>
            </button>
            {showReload && (
              <button
                type="button"
                onClick={onReloadDataset}
                disabled={reloadingDataset}
                title={reloadingDataset ? t('reloadingDataset') : t('reloadDataset')}
                className={`inline-flex items-center px-2 py-1 border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-blue-500/50 hover:text-blue-600 dark:hover:text-blue-400 text-[var(--pt-text-secondary)] disabled:opacity-60 transition cursor-pointer shrink-0 ${
                  showLive || showExport ? 'border-r-0' : 'rounded-r-lg'
                }`}
              >
                <RefreshCw className={`w-3.5 h-3.5 ${reloadingDataset ? 'animate-spin text-blue-600 dark:text-blue-400' : ''}`} />
              </button>
            )}
            {showLive && (
              <button
                type="button"
                onClick={onToggleLive}
                title={liveTooltip}
                aria-pressed={liveEnabled}
                className={`inline-flex items-center gap-1.5 px-2.5 py-1 border text-[11.5px] transition cursor-pointer shrink-0 ${
                  showExport ? 'border-r-0' : 'rounded-r-lg'
                } ${
                  liveEnabled
                    ? 'border-emerald-500/45 bg-emerald-500/12 dark:bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 font-semibold hover:bg-emerald-500/20'
                    : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] font-medium hover:text-[var(--pt-text)] hover:border-blue-500/50'
                }`}
              >
                <span className="relative flex h-2 w-2 shrink-0">
                  {liveEnabled && (
                    <span className="animate-ping absolute inline-flex h-full w-full rounded-full bg-emerald-400 opacity-75" />
                  )}
                  <span
                    className={`relative inline-flex rounded-full h-2 w-2 ${
                      liveEnabled
                        ? 'bg-emerald-500'
                        : 'bg-[var(--pt-text-muted)]/45'
                    }`}
                  />
                </span>
                <span>{t('liveLabel')}</span>
                {liveEnabled && syncTimeStr && (
                  <span className="hidden lg:inline font-mono text-[10px] tabular-nums opacity-80">
                    {syncTimeStr}
                  </span>
                )}
              </button>
            )}
            {showExport && (
              <button
                type="button"
                onClick={onExportDataset}
                title={t('exportDataset')}
                className="inline-flex items-center px-2 py-1 rounded-r-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-blue-500/50 hover:text-blue-600 dark:hover:text-blue-400 text-[var(--pt-text-secondary)] transition cursor-pointer shrink-0"
              >
                <Download className="w-3.5 h-3.5" />
              </button>
            )}
          </div>
        </div>

        {/* Right: Actions + i18n + Theme */}
        <div className="flex items-center gap-1.5 shrink-0">
          <button
            type="button"
            onClick={onOpenRawModal}
            title={`${t('rawJson')} (⌘J)`}
            className="hidden sm:inline-flex items-center gap-1 px-2 py-1 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-[var(--pt-border-strong)] text-[11.5px] font-mono text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] transition cursor-pointer"
          >
            <Braces className="w-3.5 h-3.5" />
            <span className="hidden md:inline">⌘J</span>
          </button>

          <button
            type="button"
            onClick={handleCopy}
            title={t('copyLink')}
            className="hidden sm:inline-flex items-center gap-1 px-2 py-1 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-[var(--pt-border-strong)] text-[11.5px] text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] transition cursor-pointer"
          >
            {copied ? (
              <Check className="w-3.5 h-3.5 text-emerald-500" />
            ) : (
              <Link2 className="w-3.5 h-3.5" />
            )}
            <span className="hidden lg:inline">{copied ? t('linkCopied') : t('copyLink')}</span>
          </button>

          <button
            type="button"
            onClick={onOpenShortcuts}
            title={t('keyboardHelp')}
            className="p-1.5 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] transition cursor-pointer"
          >
            <Keyboard className="w-3.5 h-3.5" />
          </button>

          {/* 中文 / EN Toggle */}
          <button
            type="button"
            onClick={toggleLocale}
            className="px-2 py-1 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-blue-500/50 text-[11px] font-semibold text-[var(--pt-text)] transition cursor-pointer"
          >
            {locale === 'zh' ? '中文 / EN' : 'EN / 中文'}
          </button>

          {/* Light / Dark Toggle */}
          <button
            type="button"
            onClick={onToggleDark}
            title={dark ? 'Light Mode' : 'Dark Mode'}
            className="p-1.5 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-blue-500/50 text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] transition cursor-pointer"
          >
            {dark ? <Sun className="w-3.5 h-3.5 text-amber-400" /> : <Moon className="w-3.5 h-3.5" />}
          </button>
        </div>
      </div>
    </header>
  );
}

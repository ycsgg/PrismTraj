import { useCallback, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import {
  Sparkles,
  ChevronDown,
  Settings2,
  Copy,
  Check,
  RotateCcw,
  RefreshCw,
  Loader2,
  CheckCircle2,
  XCircle,
  Square,
  X,
  Eye,
  EyeOff,
  Server,
  Terminal,
  AlertCircle,
} from 'lucide-react';
import { apiClient } from '../api/client';
import { useI18n } from '../i18n';
import type {
  AICurateEvent,
  AICurateRequest,
  AIProtocol,
  AIServerConfig,
  TrialCuration,
} from '../types/traj';
import { formatTokens } from '../utils/format';

const STORAGE_KEY = 'pt_ai_config';

interface StoredAIConfig {
  protocol: AIProtocol;
  base_url: string;
  api_key: string;
  model: string;
}

const DEFAULT_LOCAL_CONFIG: StoredAIConfig = {
  protocol: 'openai',
  base_url: '',
  api_key: '',
  model: '',
};

function loadLocalConfig(): StoredAIConfig {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return { ...DEFAULT_LOCAL_CONFIG };
    const parsed = JSON.parse(raw) as Partial<StoredAIConfig>;
    return {
      protocol: parsed.protocol === 'anthropic' ? 'anthropic' : 'openai',
      base_url: typeof parsed.base_url === 'string' ? parsed.base_url : '',
      api_key: typeof parsed.api_key === 'string' ? parsed.api_key : '',
      model: typeof parsed.model === 'string' ? parsed.model : '',
    };
  } catch {
    return { ...DEFAULT_LOCAL_CONFIG };
  }
}

function saveLocalConfig(cfg: StoredAIConfig): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(cfg));
  } catch {
    // ignore storage quota errors
  }
}

function buildMcpPrompt(trialId: string, trialName: string | undefined, locale: 'zh' | 'en'): string {
  const mcpUrl = `${window.location.origin}/mcp`;
  const trialLabel = trialName && trialName !== trialId ? `${trialId} (${trialName})` : trialId;
  if (locale === 'zh') {
    return [
      `请连接 PrismTraj MCP 服务（${mcpUrl}），对轨迹 \`${trialLabel}\` 进行非破坏性 AI 整理（不修改原始轨迹）：`,
      `1. 先调用概览与对话索引工具了解本条轨迹的结构、子代理/多任务边界、关键转折点与最终评测结果；`,
      `2. 使用 curate_trial_* 工具为各会话标注清晰的中文标题、role_tag、task_id 与摘要；如存在混杂会话或多段拼接需求，创建干净的 virtual_lanes（split/merge）；`,
      `3. 补充 task_summary、final_outcome_summary、关键里程碑（milestones）、阶段章节（chapters）与编排拓扑（topology），并用精确的证据引用关联关键消息。`,
      `目标 trial_id: ${trialId}`,
    ].join('\n');
  }
  return [
    `Please connect to the PrismTraj MCP server (${mcpUrl}) and create a non-destructive AI curation overlay for trial \`${trialLabel}\`:`,
    `1. Inspect the trial overview, conversation list, subagent/task boundaries, key pivots, and final evaluation outcome;`,
    `2. Use the curate_trial_* tools to annotate conversations with clear titles, role_tag, task_id, and summaries, and create virtual_lanes (split/merge) if mixed or fragmented sessions exist;`,
    `3. Populate task_summary, final_outcome_summary, milestones, chapters, and topology with accurate evidence refs.`,
    `Target trial_id: ${trialId}`,
  ].join('\n');
}

async function copyTextToClipboard(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // fallback below
  }
  try {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    const ok = document.execCommand('copy');
    ta.remove();
    return ok;
  } catch {
    return false;
  }
}

interface StepLogEntry {
  id: string;
  step: number;
  maxSteps: number;
  tool: string;
  argsPreview: string;
  ok: boolean;
  isCurateWrite: boolean;
  approxTokens: number;
  error?: string;
}

type RunStatus = 'idle' | 'running' | 'done' | 'error' | 'stopped';

interface AICurateControlProps {
  trialId: string;
  trialName?: string;
  curation: TrialCuration | null;
  onCurationLiveUpdate: (trialId: string, curation: TrialCuration) => void;
  onResetCuration: () => Promise<void> | void;
}

export function AICurateControl({
  trialId,
  trialName,
  curation,
  onCurationLiveUpdate,
  onResetCuration,
}: AICurateControlProps) {
  const { t, locale } = useI18n();

  const [serverConfig, setServerConfig] = useState<AIServerConfig | null>(null);
  const [localConfig, setLocalConfig] = useState<StoredAIConfig>(() => loadLocalConfig());

  // Popover / Dropdown / Modal open state
  const [menuOpen, setMenuOpen] = useState(false);
  const [progressOpen, setProgressOpen] = useState(false);
  const [configOpen, setConfigOpen] = useState(false);

  // Config Modal draft fields
  const [draftProtocol, setDraftProtocol] = useState<AIProtocol>(localConfig.protocol);
  const [draftBaseUrl, setDraftBaseUrl] = useState(localConfig.base_url);
  const [draftApiKey, setDraftApiKey] = useState(localConfig.api_key);
  const [draftModel, setDraftModel] = useState(localConfig.model);
  const [showApiKey, setShowApiKey] = useState(false);
  const [configError, setConfigError] = useState<string | null>(null);

  // Copy toast feedback
  const [copiedToast, setCopiedToast] = useState(false);
  const copiedTimerRef = useRef<number | null>(null);

  // Live Run state
  const [runStatus, setRunStatus] = useState<RunStatus>('idle');
  const [runModel, setRunModel] = useState<string>('');
  const [currentStep, setCurrentStep] = useState<number>(0);
  const [, setMaxSteps] = useState<number>(40);
  const [totalTokens, setTotalTokens] = useState<number>(0);
  const [steps, setSteps] = useState<StepLogEntry[]>([]);
  const [runSummary, setRunSummary] = useState<string>('');
  const [runError, setRunError] = useState<string | null>(null);

  const abortRef = useRef<AbortController | null>(null);
  const activeRunTrialIdRef = useRef<string | null>(null);
  const rootRef = useRef<HTMLDivElement>(null);
  const stepsScrollRef = useRef<HTMLDivElement>(null);

  // Load server AI default config once
  useEffect(() => {
    let cancelled = false;
    apiClient
      .getAIConfig()
      .then((cfg) => {
        if (!cancelled) setServerConfig(cfg);
      })
      .catch(() => {
        if (!cancelled) setServerConfig(null);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  // Abort in-flight curation and reset ephemeral run log when switching trials
  useEffect(() => {
    if (abortRef.current) {
      abortRef.current.abort();
      abortRef.current = null;
    }
    activeRunTrialIdRef.current = null;
    setRunStatus('idle');
    setRunModel('');
    setCurrentStep(0);
    setMaxSteps(40);
    setTotalTokens(0);
    setSteps([]);
    setRunSummary('');
    setRunError(null);
    setProgressOpen(false);
    setMenuOpen(false);
  }, [trialId]);

  // Cleanup on unmount
  useEffect(() => {
    return () => {
      if (abortRef.current) {
        abortRef.current.abort();
        abortRef.current = null;
      }
      if (copiedTimerRef.current !== null) {
        window.clearTimeout(copiedTimerRef.current);
      }
    };
  }, []);

  // Close dropdown / progress popover on outside click or Escape
  useEffect(() => {
    if (!menuOpen && !progressOpen) return;
    const onPointerDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setMenuOpen(false);
        setProgressOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setMenuOpen(false);
        setProgressOpen(false);
      }
    };
    document.addEventListener('mousedown', onPointerDown);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onPointerDown);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [menuOpen, progressOpen]);

  // Close config modal on Escape
  useEffect(() => {
    if (!configOpen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        setConfigOpen(false);
      }
    };
    window.addEventListener('keydown', onKeyDown, true);
    return () => window.removeEventListener('keydown', onKeyDown, true);
  }, [configOpen]);

  // Auto-scroll live progress list to newest step
  useEffect(() => {
    if (!progressOpen) return;
    const el = stepsScrollRef.current;
    if (el) {
      el.scrollTop = el.scrollHeight;
    }
  }, [steps.length, progressOpen]);

  const isLocalConfigured = Boolean(localConfig.base_url.trim() && localConfig.model.trim());
  const isConfigured = Boolean(serverConfig?.server_configured || isLocalConfigured);

  const openConfigModal = useCallback(() => {
    setMenuOpen(false);
    setProgressOpen(false);
    const fresh = loadLocalConfig();
    setLocalConfig(fresh);
    setDraftProtocol(
      fresh.base_url.trim() || fresh.model.trim()
        ? fresh.protocol
        : serverConfig?.protocol === 'anthropic'
          ? 'anthropic'
          : fresh.protocol
    );
    setDraftBaseUrl(fresh.base_url);
    setDraftApiKey(fresh.api_key);
    setDraftModel(fresh.model);
    setShowApiKey(false);
    setConfigError(null);
    setConfigOpen(true);
  }, [serverConfig]);

  const startCurate = useCallback(
    async (overrideCfg?: StoredAIConfig) => {
      const cfg = overrideCfg ?? loadLocalConfig();
      const canRun = Boolean(
        serverConfig?.server_configured || (cfg.base_url.trim() && cfg.model.trim())
      );
      if (!canRun) {
        openConfigModal();
        return;
      }

      if (abortRef.current) {
        abortRef.current.abort();
      }
      const controller = new AbortController();
      abortRef.current = controller;
      activeRunTrialIdRef.current = trialId;

      setMenuOpen(false);
      setRunStatus('running');
      setRunModel(cfg.model.trim() || serverConfig?.model || '');
      setCurrentStep(0);
      setMaxSteps(40);
      setTotalTokens(0);
      setSteps([]);
      setRunSummary('');
      setRunError(null);
      setProgressOpen(true);

      const reqBody: AICurateRequest = {
        language: locale,
      };
      if (cfg.base_url.trim() || cfg.model.trim() || cfg.api_key.trim()) {
        reqBody.protocol = cfg.protocol;
      }
      if (cfg.base_url.trim()) reqBody.base_url = cfg.base_url.trim();
      if (cfg.api_key.trim()) reqBody.api_key = cfg.api_key.trim();
      if (cfg.model.trim()) reqBody.model = cfg.model.trim();

      let terminalEventReceived = false;

      const handleEvent = (ev: AICurateEvent) => {
        if (activeRunTrialIdRef.current !== trialId) return;

        switch (ev.type) {
          case 'start':
            if (ev.model) setRunModel(ev.model);
            if (typeof ev.max_steps === 'number' && ev.max_steps > 0) {
              setMaxSteps(ev.max_steps);
            }
            break;

          case 'step': {
            const stepNum = ev.step ?? 0;
            const maxNum = ev.max_steps ?? 18;
            if (stepNum > 0) setCurrentStep(stepNum);
            if (maxNum > 0) setMaxSteps(maxNum);
            if (typeof ev.approx_tokens === 'number' && ev.approx_tokens > 0) {
              setTotalTokens((prev) => Math.max(prev, ev.approx_tokens!));
            }
            setSteps((prev) => [
              ...prev,
              {
                id: `${stepNum}-${prev.length}-${ev.tool ?? 'tool'}`,
                step: stepNum,
                maxSteps: maxNum,
                tool: ev.tool ?? 'tool',
                argsPreview: ev.args_preview ?? '',
                ok: Boolean(ev.ok),
                isCurateWrite: Boolean(ev.is_curate_write),
                approxTokens: ev.approx_tokens ?? 0,
                error: ev.error,
              },
            ]);
            break;
          }

          case 'curation':
            if (ev.curation) {
              onCurationLiveUpdate(trialId, ev.curation);
            }
            break;

          case 'done':
            terminalEventReceived = true;
            if (typeof ev.step === 'number' && ev.step > 0) setCurrentStep(ev.step);
            if (typeof ev.total_tokens === 'number' && ev.total_tokens > 0) {
              setTotalTokens(ev.total_tokens);
            }
            if (ev.curation) {
              onCurationLiveUpdate(trialId, ev.curation);
            }
            if (ev.summary) {
              setRunSummary(ev.summary);
            }
            setRunStatus('done');
            break;

          case 'error':
            terminalEventReceived = true;
            setRunError(ev.error || 'Unknown AI curation error');
            setRunStatus('error');
            break;
        }
      };

      try {
        await apiClient.streamTrialAICurate(trialId, reqBody, handleEvent, controller.signal);
        if (activeRunTrialIdRef.current !== trialId) return;
        if (!terminalEventReceived) {
          setRunStatus((prev) => (prev === 'running' ? 'done' : prev));
        }
      } catch (err) {
        if (activeRunTrialIdRef.current !== trialId) return;
        if (controller.signal.aborted) {
          setRunStatus('stopped');
        } else {
          const msg = err instanceof Error ? err.message : String(err);
          setRunError(msg || 'AI curation failed');
          setRunStatus('error');
        }
      } finally {
        if (abortRef.current === controller) {
          abortRef.current = null;
        }
      }
    },
    [trialId, locale, serverConfig, openConfigModal, onCurationLiveUpdate]
  );

  const handleStopRun = useCallback(() => {
    if (abortRef.current) {
      abortRef.current.abort();
      abortRef.current = null;
    }
    setRunStatus('stopped');
  }, []);

  const handleCopyMcpPrompt = useCallback(async () => {
    const prompt = buildMcpPrompt(trialId, trialName, locale);
    await copyTextToClipboard(prompt);
    setMenuOpen(false);
    setCopiedToast(true);
    if (copiedTimerRef.current !== null) {
      window.clearTimeout(copiedTimerRef.current);
    }
    copiedTimerRef.current = window.setTimeout(() => {
      setCopiedToast(false);
      copiedTimerRef.current = null;
    }, 2200);
  }, [trialId, trialName, locale]);

  const handleReset = useCallback(() => {
    setMenuOpen(false);
    if (window.confirm(t('curationResetConfirm'))) {
      void onResetCuration();
    }
  }, [onResetCuration, t]);

  const handleSaveConfig = (andRun: boolean) => {
    const next: StoredAIConfig = {
      protocol: draftProtocol,
      base_url: draftBaseUrl.trim(),
      api_key: draftApiKey.trim(),
      model: draftModel.trim(),
    };
    const valid = Boolean(
      serverConfig?.server_configured || (next.base_url && next.model)
    );
    if (andRun && !valid) {
      setConfigError(t('aiCurateConfigRequired'));
      return;
    }
    saveLocalConfig(next);
    setLocalConfig(next);
    setConfigError(null);
    setConfigOpen(false);
    if (andRun) {
      void startCurate(next);
    }
  };

  const isRunning = runStatus === 'running';
  const isCurated = Boolean(curation);
  const hasRunHistory = steps.length > 0 || Boolean(runSummary) || Boolean(runError);

  return (
    <div ref={rootRef} className="relative inline-flex items-center shrink-0">
      {/* Main Trigger Control */}
      {isRunning ? (
        <button
          type="button"
          onClick={() => {
            setMenuOpen(false);
            setProgressOpen((o) => !o);
          }}
          className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg border border-violet-500/45 bg-violet-500/12 text-violet-700 dark:text-violet-300 hover:bg-violet-500/18 text-[12px] font-semibold transition cursor-pointer shadow-xs"
        >
          <Loader2 className="w-3.5 h-3.5 animate-spin text-violet-600 dark:text-violet-400" />
          <span>{t('aiCurateRunning')}</span>
          {currentStep > 0 && (
            <span className="font-mono text-[11px] tabular-nums opacity-90">
              · {t('aiCurateStepLabel').replace('{n}', String(currentStep))}
            </span>
          )}
        </button>
      ) : isCurated ? (
        <button
          type="button"
          onClick={() => {
            setProgressOpen(false);
            setMenuOpen((o) => !o);
          }}
          className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg border text-[12px] font-semibold transition cursor-pointer ${
            menuOpen
              ? 'border-violet-500/60 bg-violet-500/15 text-violet-800 dark:text-violet-200'
              : 'border-violet-500/35 bg-violet-500/10 hover:bg-violet-500/16 text-violet-700 dark:text-violet-300'
          }`}
        >
          <span className="w-1.5 h-1.5 rounded-full bg-emerald-500 shadow-[0_0_0_2px_rgba(16,185,129,0.22)]" />
          <Sparkles className="w-3.5 h-3.5 text-violet-600 dark:text-violet-400" />
          <span>{t('aiCurateDoneBadge')}</span>
          <ChevronDown className="w-3.5 h-3.5 opacity-75" />
        </button>
      ) : (
        <div className="inline-flex items-stretch rounded-lg overflow-hidden shadow-xs border border-violet-600/80 dark:border-violet-500/70">
          <button
            type="button"
            onClick={() => {
              setMenuOpen(false);
              if (isConfigured) {
                void startCurate();
              } else {
                openConfigModal();
              }
            }}
            className="inline-flex items-center gap-1.5 px-2.5 py-1 bg-violet-600 hover:bg-violet-700 text-white text-[12px] font-semibold transition cursor-pointer"
          >
            <Sparkles className="w-3.5 h-3.5" />
            <span>{t('aiCurateBtn')}</span>
          </button>
          <button
            type="button"
            onClick={() => {
              setProgressOpen(false);
              setMenuOpen((o) => !o);
            }}
            aria-label={t('aiCurateModelConfig')}
            className="inline-flex items-center justify-center px-1.5 py-1 bg-violet-600 hover:bg-violet-700 text-white/90 hover:text-white border-l border-white/25 transition cursor-pointer"
          >
            <ChevronDown className="w-3.5 h-3.5" />
          </button>
        </div>
      )}

      {/* Brief "Copied" Toast */}
      {copiedToast && (
        <div className="absolute right-0 top-full mt-1.5 z-50 px-2.5 py-1.5 rounded-lg border border-emerald-500/40 bg-[var(--pt-surface)] shadow-lg flex items-center gap-1.5 text-[11.5px] font-medium text-emerald-700 dark:text-emerald-300 whitespace-nowrap">
          <Check className="w-3.5 h-3.5 text-emerald-500" />
          <span>{t('aiCurateMcpCopied')}</span>
        </div>
      )}

      {/* Dropdown Menu (Idle or Curated) */}
      {menuOpen && !isRunning && (
        <div className="absolute right-0 top-full mt-1.5 z-40 w-52 rounded-xl border border-[var(--pt-border-strong)] bg-[var(--pt-surface)] shadow-xl py-1.5 text-[12px]">
          {isCurated && (
            <button
              type="button"
              onClick={() => {
                setMenuOpen(false);
                if (isConfigured) {
                  void startCurate();
                } else {
                  openConfigModal();
                }
              }}
              className="w-full px-3 py-1.5 text-left flex items-center gap-2 text-[var(--pt-text)] hover:bg-[var(--pt-surface-2)] transition cursor-pointer"
            >
              <RefreshCw className="w-3.5 h-3.5 text-violet-600 dark:text-violet-400" />
              <span>{t('aiCurateRerun')}</span>
            </button>
          )}

          <button
            type="button"
            onClick={openConfigModal}
            className="w-full px-3 py-1.5 text-left flex items-center justify-between gap-2 text-[var(--pt-text)] hover:bg-[var(--pt-surface-2)] transition cursor-pointer"
          >
            <span className="inline-flex items-center gap-2">
              <Settings2 className="w-3.5 h-3.5 text-[var(--pt-text-muted)]" />
              <span>{t('aiCurateModelConfig')}</span>
            </span>
            {isConfigured && (
              <span className="w-1.5 h-1.5 rounded-full bg-emerald-500" title="Configured" />
            )}
          </button>

          <button
            type="button"
            onClick={() => void handleCopyMcpPrompt()}
            className="w-full px-3 py-1.5 text-left flex items-center gap-2 text-[var(--pt-text)] hover:bg-[var(--pt-surface-2)] transition cursor-pointer"
          >
            <Copy className="w-3.5 h-3.5 text-[var(--pt-text-muted)]" />
            <span>{t('aiCurateCopyMcpPrompt')}</span>
          </button>

          {hasRunHistory && (
            <button
              type="button"
              onClick={() => {
                setMenuOpen(false);
                setProgressOpen(true);
              }}
              className="w-full px-3 py-1.5 text-left flex items-center gap-2 text-[var(--pt-text)] hover:bg-[var(--pt-surface-2)] transition cursor-pointer"
            >
              <Terminal className="w-3.5 h-3.5 text-[var(--pt-text-muted)]" />
              <span>{t('aiCurateViewLog')}</span>
            </button>
          )}

          {isCurated && (
            <>
              <div className="my-1 border-t border-[var(--pt-border)]" />
              <button
                type="button"
                onClick={handleReset}
                className="w-full px-3 py-1.5 text-left flex items-center gap-2 text-rose-600 dark:text-rose-400 hover:bg-rose-500/10 transition cursor-pointer"
              >
                <RotateCcw className="w-3.5 h-3.5" />
                <span>{t('aiCurateResetToRaw')}</span>
              </button>
            </>
          )}
        </div>
      )}

      {/* Floating Live Progress Popover */}
      {progressOpen && (
        <div className="absolute right-0 top-full mt-1.5 z-40 w-[360px] sm:w-[420px] rounded-xl border border-[var(--pt-border-strong)] bg-[var(--pt-surface)] shadow-2xl overflow-hidden">
          {/* Popover Header */}
          <div className="px-3 py-2.5 border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)] flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 min-w-0">
              {runStatus === 'running' ? (
                <Loader2 className="w-3.5 h-3.5 animate-spin text-violet-600 dark:text-violet-400 shrink-0" />
              ) : runStatus === 'done' ? (
                <CheckCircle2 className="w-3.5 h-3.5 text-emerald-500 shrink-0" />
              ) : runStatus === 'error' ? (
                <AlertCircle className="w-3.5 h-3.5 text-rose-500 shrink-0" />
              ) : (
                <Sparkles className="w-3.5 h-3.5 text-violet-500 shrink-0" />
              )}
              <div className="min-w-0">
                <div className="text-[12px] font-semibold text-[var(--pt-text)] truncate">
                  {runStatus === 'running'
                    ? t('aiCurateProgressTitle')
                    : runStatus === 'done'
                      ? t('aiCurateProgressDone')
                      : runStatus === 'error'
                        ? t('aiCurateProgressError')
                        : t('aiCurateProgressStopped')}
                </div>
                <div className="flex items-center gap-2 text-[10.5px] font-mono text-[var(--pt-text-muted)] tabular-nums">
                  {runModel && <span className="truncate max-w-[160px]">{runModel}</span>}
                  {currentStep > 0 && (
                    <span>{t('aiCurateStepLabel').replace('{n}', String(currentStep))}</span>
                  )}
                  {totalTokens > 0 && <span>~{formatTokens(totalTokens)} tok</span>}
                </div>
              </div>
            </div>

            <div className="flex items-center gap-1 shrink-0">
              {runStatus === 'running' && (
                <button
                  type="button"
                  onClick={handleStopRun}
                  className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md border border-rose-500/40 bg-rose-500/10 hover:bg-rose-500/20 text-rose-700 dark:text-rose-300 text-[11px] font-semibold transition cursor-pointer"
                >
                  <Square className="w-2.5 h-2.5 fill-current" />
                  <span>{t('aiCurateStop')}</span>
                </button>
              )}
              <button
                type="button"
                onClick={() => setProgressOpen(false)}
                className="p-1 rounded text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] cursor-pointer"
              >
                <X className="w-3.5 h-3.5" />
              </button>
            </div>
          </div>

          {/* Indeterminate Activity Strip */}
          {runStatus === 'running' && (
            <div className="h-0.5 w-full bg-violet-500/20 overflow-hidden">
              <div className="h-full w-full bg-gradient-to-r from-violet-500/20 via-violet-500 to-violet-500/20 animate-pulse" />
            </div>
          )}

          {/* Streamed Tool Steps List */}
          <div
            ref={stepsScrollRef}
            className="max-h-[260px] overflow-y-auto p-2.5 space-y-1.5 bg-[var(--pt-surface)]"
          >
            {steps.length === 0 ? (
              <div className="py-5 text-center text-[11.5px] text-[var(--pt-text-muted)]">
                {runStatus === 'running' ? t('aiCurateWaitingStep') : t('aiCurateProgressRunning')}
              </div>
            ) : (
              steps.map((st) => (
                <div
                  key={st.id}
                  className={`px-2 py-1.5 rounded-md border text-[11px] transition ${
                    !st.ok
                      ? 'border-rose-500/30 bg-rose-500/6'
                      : st.isCurateWrite
                        ? 'border-violet-500/35 bg-violet-500/8'
                        : 'border-[var(--pt-border)] bg-[var(--pt-surface-2)]/70'
                  }`}
                >
                  <div className="flex items-center justify-between gap-1.5">
                    <div className="flex items-center gap-1.5 min-w-0">
                      {st.ok ? (
                        <CheckCircle2
                          className={`w-3.5 h-3.5 shrink-0 ${
                            st.isCurateWrite ? 'text-violet-600 dark:text-violet-400' : 'text-emerald-500'
                          }`}
                        />
                      ) : (
                        <XCircle className="w-3.5 h-3.5 text-rose-500 shrink-0" />
                      )}
                      <span className="font-mono font-semibold text-[var(--pt-text)] truncate">
                        {st.tool}
                      </span>
                      {st.isCurateWrite && (
                        <span className="px-1.5 py-0 rounded bg-violet-500/15 text-violet-700 dark:text-violet-300 text-[9.5px] font-semibold shrink-0">
                          {t('aiCurateWriteBadge')}
                        </span>
                      )}
                    </div>
                    <span className="font-mono text-[10px] text-[var(--pt-text-muted)] tabular-nums shrink-0">
                      #{st.step}
                    </span>
                  </div>

                  {st.argsPreview && (
                    <div className="mt-0.5 pl-5 font-mono text-[10px] text-[var(--pt-text-muted)] truncate">
                      {st.argsPreview}
                    </div>
                  )}
                  {st.error && (
                    <div className="mt-0.5 pl-5 text-[10.5px] text-rose-600 dark:text-rose-400 break-words">
                      {st.error}
                    </div>
                  )}
                </div>
              ))
            )}
          </div>

          {/* Summary / Error Footer */}
          {runSummary && runStatus === 'done' && (
            <div className="px-3 py-2 border-t border-emerald-500/25 bg-emerald-500/8 text-[11px] text-emerald-800 dark:text-emerald-200 leading-relaxed max-h-28 overflow-y-auto">
              {runSummary}
            </div>
          )}

          {runError && runStatus === 'error' && (
            <div className="px-3 py-2.5 border-t border-rose-500/30 bg-rose-500/8 space-y-2">
              <div className="text-[11px] text-rose-700 dark:text-rose-300 break-words">
                {runError}
              </div>
              <div className="flex items-center justify-end gap-1.5">
                <button
                  type="button"
                  onClick={openConfigModal}
                  className="px-2 py-1 rounded-md border border-[var(--pt-border-strong)] bg-[var(--pt-surface)] hover:bg-[var(--pt-surface-2)] text-[11px] font-medium text-[var(--pt-text)] transition cursor-pointer"
                >
                  {t('aiCurateModelConfig')}
                </button>
                <button
                  type="button"
                  onClick={() => void startCurate()}
                  className="px-2.5 py-1 rounded-md bg-violet-600 hover:bg-violet-700 text-white text-[11px] font-semibold transition cursor-pointer"
                >
                  {t('aiCurateRetry')}
                </button>
              </div>
            </div>
          )}
        </div>
      )}

      {/* AI Model Configuration Modal */}
      {configOpen &&
        createPortal(
          <div
            className="fixed inset-0 z-50 bg-slate-950/55 backdrop-blur-[2px] flex items-center justify-center p-4"
            onClick={() => setConfigOpen(false)}
          >
            <div
              onClick={(e) => e.stopPropagation()}
              className="w-full max-w-md rounded-xl border border-[var(--pt-border-strong)] bg-[var(--pt-surface)] shadow-2xl overflow-hidden"
            >
              <div className="px-4 py-3 border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)] flex items-center justify-between">
                <div className="flex items-center gap-2">
                  <Sparkles className="w-4 h-4 text-violet-600 dark:text-violet-400" />
                  <span className="font-bold text-[13.5px] text-[var(--pt-text)]">
                    {t('aiCurateConfigTitle')}
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => setConfigOpen(false)}
                  className="p-1 rounded text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] cursor-pointer"
                >
                  <X className="w-4 h-4" />
                </button>
              </div>

              <div className="p-4 space-y-3.5 text-[12px]">
                <p className="m-0 text-[11.5px] text-[var(--pt-text-muted)] leading-relaxed">
                  {t('aiCurateConfigDesc')}
                </p>

                {serverConfig?.server_configured && (
                  <div className="px-2.5 py-2 rounded-lg border border-emerald-500/30 bg-emerald-500/8 text-[11px] text-emerald-800 dark:text-emerald-200 flex items-start gap-2">
                    <Server className="w-3.5 h-3.5 mt-0.5 shrink-0 text-emerald-600 dark:text-emerald-400" />
                    <span>
                      {t('aiCurateServerDefaultHint').replace(
                        '{model}',
                        serverConfig.model || serverConfig.base_url || 'env'
                      )}
                    </span>
                  </div>
                )}

                {/* Protocol Toggle */}
                <div className="space-y-1">
                  <label className="block text-[11.5px] font-semibold text-[var(--pt-text)]">
                    {t('aiCurateProtocol')}
                  </label>
                  <div className="grid grid-cols-2 gap-1 p-0.5 rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)]">
                    <button
                      type="button"
                      onClick={() => setDraftProtocol('openai')}
                      className={`py-1.5 rounded-md text-[11.5px] font-semibold transition cursor-pointer ${
                        draftProtocol === 'openai'
                          ? 'bg-[var(--pt-surface)] text-[var(--pt-text)] shadow-xs'
                          : 'text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
                      }`}
                    >
                      {t('aiCurateProtocolOpenAI')}
                    </button>
                    <button
                      type="button"
                      onClick={() => setDraftProtocol('anthropic')}
                      className={`py-1.5 rounded-md text-[11.5px] font-semibold transition cursor-pointer ${
                        draftProtocol === 'anthropic'
                          ? 'bg-[var(--pt-surface)] text-[var(--pt-text)] shadow-xs'
                          : 'text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
                      }`}
                    >
                      {t('aiCurateProtocolAnthropic')}
                    </button>
                  </div>
                </div>

                {/* Base URL */}
                <div className="space-y-1">
                  <label className="block text-[11.5px] font-semibold text-[var(--pt-text)]">
                    {t('aiCurateBaseUrl')}
                  </label>
                  <input
                    type="text"
                    value={draftBaseUrl}
                    onChange={(e) => {
                      setDraftBaseUrl(e.target.value);
                      if (configError) setConfigError(null);
                    }}
                    placeholder={
                      draftProtocol === 'anthropic'
                        ? serverConfig?.base_url || 'https://api.anthropic.com'
                        : serverConfig?.base_url || 'https://api.openai.com/v1'
                    }
                    className="w-full px-2.5 py-1.5 rounded-md border border-[var(--pt-border-strong)] bg-[var(--pt-surface-2)] text-[var(--pt-text)] font-mono text-[12px] focus:outline-none focus:border-violet-500"
                  />
                </div>

                {/* API Key */}
                <div className="space-y-1">
                  <label className="block text-[11.5px] font-semibold text-[var(--pt-text)]">
                    {t('aiCurateApiKey')}
                  </label>
                  <div className="relative">
                    <input
                      type={showApiKey ? 'text' : 'password'}
                      value={draftApiKey}
                      onChange={(e) => setDraftApiKey(e.target.value)}
                      placeholder={t('aiCurateApiKeyPlaceholder')}
                      className="w-full pl-2.5 pr-8 py-1.5 rounded-md border border-[var(--pt-border-strong)] bg-[var(--pt-surface-2)] text-[var(--pt-text)] font-mono text-[12px] focus:outline-none focus:border-violet-500"
                    />
                    <button
                      type="button"
                      onClick={() => setShowApiKey((s) => !s)}
                      className="absolute right-2 top-1/2 -translate-y-1/2 text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] cursor-pointer"
                    >
                      {showApiKey ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
                    </button>
                  </div>
                </div>

                {/* Model */}
                <div className="space-y-1">
                  <label className="block text-[11.5px] font-semibold text-[var(--pt-text)]">
                    {t('aiCurateModel')}
                  </label>
                  <input
                    type="text"
                    value={draftModel}
                    onChange={(e) => {
                      setDraftModel(e.target.value);
                      if (configError) setConfigError(null);
                    }}
                    placeholder={
                      draftProtocol === 'anthropic'
                        ? serverConfig?.model || 'claude-sonnet-4-20250514'
                        : serverConfig?.model || 'gpt-4o'
                    }
                    className="w-full px-2.5 py-1.5 rounded-md border border-[var(--pt-border-strong)] bg-[var(--pt-surface-2)] text-[var(--pt-text)] font-mono text-[12px] focus:outline-none focus:border-violet-500"
                  />
                </div>

                {configError && (
                  <div className="px-2.5 py-1.5 rounded-md border border-rose-500/30 bg-rose-500/10 text-[11px] text-rose-700 dark:text-rose-300">
                    {configError}
                  </div>
                )}
              </div>

              <div className="px-4 py-3 border-t border-[var(--pt-border)] bg-[var(--pt-surface-2)] flex items-center justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setConfigOpen(false)}
                  className="px-3 py-1.5 rounded-lg border border-[var(--pt-border-strong)] bg-[var(--pt-surface)] hover:bg-[var(--pt-surface-3)] text-[12px] font-medium text-[var(--pt-text-secondary)] transition cursor-pointer"
                >
                  {t('aiCurateCancel')}
                </button>
                <button
                  type="button"
                  onClick={() => handleSaveConfig(false)}
                  className="px-3 py-1.5 rounded-lg border border-violet-500/40 bg-violet-500/10 hover:bg-violet-500/18 text-[12px] font-semibold text-violet-700 dark:text-violet-300 transition cursor-pointer"
                >
                  {t('aiCurateSaveOnly')}
                </button>
                <button
                  type="button"
                  onClick={() => handleSaveConfig(true)}
                  className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-lg bg-violet-600 hover:bg-violet-700 text-white text-[12px] font-semibold shadow-xs transition cursor-pointer"
                >
                  <Sparkles className="w-3.5 h-3.5" />
                  <span>{t('aiCurateSaveAndRun')}</span>
                </button>
              </div>
            </div>
          </div>,
          document.body
        )}
    </div>
  );
}

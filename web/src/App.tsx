import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  MessageSquareText,
  FileDiff,
  Clock,
  Wrench,
  Braces,
  ChevronLeft,
  ChevronRight,
  Database,
  Loader2,
  X,
} from 'lucide-react';
import { apiClient } from './api/client';
import { I18nProvider, useI18n } from './i18n';
import type {
  ActiveTab,
  ChangesReport,
  DatasetLiveEvent,
  DatasetSummary,
  Message,
  PinnedTarget,
  TimelineReport,
  TrialCuration,
  TrialIR,
  TrialRawResponse,
  TrialSummary,
  ViewCurationMode,
} from './types/traj';
import type {
  ABTaskPair,
  AnalyticsSubTab,
  AppViewMode,
  CompareContext,
  GroupFilter,
  SearchHit,
  SearchPreset,
} from './types/analytics';
import {
  formatCost,
  formatDuration,
  formatPct,
  formatPrimaryMetricChip,
  formatTokens,
  getStatusClasses,
} from './utils/format';
import { buildVirtualLaneConversation, parseEvidenceRef } from './utils/curation';
import { TopBar } from './components/TopBar';
import { LeftSidebar } from './components/LeftSidebar';
import { TraceView } from './components/TraceView';
import { RightSummaryPanel } from './components/RightSummaryPanel';
import { AICurateControl } from './components/AICurateControl';
import { RawJsonContent, RawJsonModal } from './components/RawJsonModal';
import { DatasetModal } from './components/DatasetModal';

// Code-split heavy non-default views so initial load on Trace tab skips vendor-charts (Recharts/D3)
const ChangesView = lazy(() =>
  import('./components/ChangesView').then((m) => ({ default: m.ChangesView }))
);
const TimelineView = lazy(() =>
  import('./components/TimelineView').then((m) => ({ default: m.TimelineView }))
);
const AnalyticsView = lazy(() =>
  import('./components/AnalyticsView').then((m) => ({ default: m.AnalyticsView }))
);
const FunnelView = lazy(() =>
  import('./components/FunnelView').then((m) => ({ default: m.FunnelView }))
);
const CompareView = lazy(() =>
  import('./components/CompareView').then((m) => ({ default: m.CompareView }))
);
const SearchView = lazy(() =>
  import('./components/SearchView').then((m) => ({ default: m.SearchView }))
);

function readInitialUrlState() {
  const p = new URLSearchParams(window.location.search);
  const tab = p.get('tab');
  const rawView = p.get('view');
  const rawSub = p.get('sub');
  const trialA = p.get('trialA') || null;
  const trialB = p.get('trialB') || null;
  const view: AppViewMode =
    rawView === 'compare' && trialA && trialB
      ? 'compare'
      : rawView === 'analytics'
        ? 'analytics'
        : rawView === 'search'
          ? 'search'
          : 'workspace';
  const sub: AnalyticsSubTab =
    rawSub === 'ab' || rawSub === 'funnel' ? rawSub : 'pareto';
  return {
    ds: p.get('ds') || null,
    trial: p.get('trial') || null,
    conv: p.get('conv') || null,
    at: p.get('at') || null,
    hl: p.get('hl') || '',
    q: p.get('q') || '',
    live: p.get('live') === '1' || p.get('live') === 'true',
    tab: (tab === 'changes' || tab === 'timeline' || tab === 'funnel' || tab === 'raw' ? tab : 'trace') as ActiveTab,
    view,
    sub,
    trialA,
    trialB,
  };
}

function PrismTrajApp() {
  const { t } = useI18n();
  const initialUrl = useRef(readInitialUrlState());

  // Theme
  const [dark, setDark] = useState<boolean>(() => {
    const saved = localStorage.getItem('pt_theme');
    if (saved === 'dark') return true;
    if (saved === 'light') return false;
    return window.matchMedia?.('(prefers-color-scheme: dark)').matches ?? false;
  });

  useEffect(() => {
    document.documentElement.classList.toggle('dark', dark);
    try {
      localStorage.setItem('pt_theme', dark ? 'dark' : 'light');
    } catch {
      // ignore
    }
  }, [dark]);

  // Datasets
  const [datasets, setDatasets] = useState<DatasetSummary[]>([]);
  const [activeDatasetId, setActiveDatasetId] = useState<string | null>(initialUrl.current.ds);
  const [trials, setTrials] = useState<TrialSummary[]>([]);
  const [trialsDatasetId, setTrialsDatasetId] = useState<string | null>(null);
  const [filteredTrialIds, setFilteredTrialIds] = useState<string[]>([]);
  const [activeTrialId, setActiveTrialId] = useState<string | null>(initialUrl.current.trial);

  // Live Auto-Refresh State & Refs
  const [liveEnabled, setLiveEnabled] = useState<boolean>(false);
  const [liveConnected, setLiveConnected] = useState<boolean>(false);
  const [lastSyncAt, setLastSyncAt] = useState<Date | null>(null);
  const [liveAutoStopped, setLiveAutoStopped] = useState<boolean>(false);
  const userDisabledLiveForDatasetRef = useRef<Set<string>>(new Set());
  const sawRunningForDatasetRef = useRef<boolean>(false);
  const prevDatasetIdForLiveRef = useRef<string | null>(null);
  const liveRefreshSeqRef = useRef<number>(0);
  const staleTabsRef = useRef<Set<'timeline' | 'changes' | 'raw'>>(new Set());

  // Active Trial Data
  const [ir, setIr] = useState<TrialIR | null>(null);
  const [timeline, setTimeline] = useState<TimelineReport | null>(null);
  const [changes, setChanges] = useState<ChangesReport | null>(null);
  const [loadingChanges, setLoadingChanges] = useState(false);
  const [focusChangePath, setFocusChangePath] = useState<string | null>(null);
  const [raw, setRaw] = useState<TrialRawResponse | null>(null);
  const [curation, setCuration] = useState<TrialCuration | null>(null);
  const [viewCurationMode, setViewCurationMode] = useState<ViewCurationMode>('raw');
  const [activeLaneId, setActiveLaneId] = useState<string | null>(null);
  const curationRef = useRef<TrialCuration | null>(null);
  curationRef.current = curation;
  const [loadingTrial, setLoadingTrial] = useState(false);
  const [reloadTick, setReloadTick] = useState(0);
  const [reloadingDatasetId, setReloadingDatasetId] = useState<string | null>(null);

  // View State
  const [viewMode, setViewMode] = useState<AppViewMode>(initialUrl.current.view);
  const [analyticsSubTab, setAnalyticsSubTab] = useState<AnalyticsSubTab>(initialUrl.current.sub);
  const [abGroupA, setAbGroupA] = useState<GroupFilter>({});
  const [abGroupB, setAbGroupB] = useState<GroupFilter>({});
  const [compareContext, setCompareContext] = useState<CompareContext | null>(() =>
    initialUrl.current.view === 'compare' &&
    initialUrl.current.trialA &&
    initialUrl.current.trialB
      ? {
          trialIdA: initialUrl.current.trialA,
          trialIdB: initialUrl.current.trialB,
        }
      : null
  );
  const [rawModalOverride, setRawModalOverride] = useState<TrialRawResponse | null>(null);

  // Cross-Trajectory Search State & Pending Jump
  const [searchQuery, setSearchQuery] = useState(initialUrl.current.q);
  const [searchPreset, setSearchPreset] = useState<SearchPreset | null>(null);
  const [searchFocusTick, setSearchFocusTick] = useState(0);
  const pendingJumpRef = useRef<{
    trialId: string;
    convId?: string;
    msgRef?: string;
  } | null>(null);

  const [activeTab, setActiveTab] = useState<ActiveTab>(initialUrl.current.tab);
  const [activeConvId, setActiveConvId] = useState<string>(initialUrl.current.conv || 'main');
  const [expandedRefs, setExpandedRefs] = useState<Set<string>>(() => new Set());
  const [selectedRef, setSelectedRef] = useState<string | null>(initialUrl.current.at);
  const [jumpTargetRef, setJumpTargetRef] = useState<string | null>(null);
  const [pinnedTarget, setPinnedTarget] = useState<PinnedTarget | null>(null);
  const pinnedTargetRef = useRef<PinnedTarget | null>(pinnedTarget);
  pinnedTargetRef.current = pinnedTarget;

  // Panels & Modals
  const [sidebarOpen, setSidebarOpen] = useState(true);
  const [sidebarWidth, setSidebarWidth] = useState(272);
  const [datasetModalOpen, setDatasetModalOpen] = useState(false);
  const [rawModalOpen, setRawModalOpen] = useState(false);
  const [rawFocusSeq, setRawFocusSeq] = useState<number | null>(null);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);

  // Find Bar
  const [findOpen, setFindOpen] = useState(Boolean(initialUrl.current.hl));
  const [findQuery, setFindQuery] = useState(initialUrl.current.hl);

  const activeDataset = useMemo(
    () => datasets.find((d) => d.id === activeDatasetId) ?? null,
    [datasets, activeDatasetId]
  );

  const isActiveDatasetWatchable = useMemo(() => {
    if (!activeDataset) return false;
    return (
      activeDataset.watchable ??
      (activeDataset.source_kind !== 'upload' && activeDataset.source_kind !== 'zip')
    );
  }, [activeDataset]);

  // Live-safe latest value refs (avoid stale closures in SSE / visibility handlers)
  const activeDatasetIdRef = useRef<string | null>(activeDatasetId);
  activeDatasetIdRef.current = activeDatasetId;
  const activeTrialIdRef = useRef<string | null>(activeTrialId);
  activeTrialIdRef.current = activeTrialId;
  const activeTabRef = useRef<ActiveTab>(activeTab);
  activeTabRef.current = activeTab;
  const rawModalOpenRef = useRef<boolean>(rawModalOpen);
  rawModalOpenRef.current = rawModalOpen;
  const liveEnabledRef = useRef<boolean>(liveEnabled);
  liveEnabledRef.current = liveEnabled;

  // Load datasets list helper
  const refreshDatasets = useCallback(async (preferredId?: string | null) => {
    const list = await apiClient.listDatasets();
    setDatasets(list);
    if (list.length === 0) {
      setActiveDatasetId(null);
      setTrials([]);
      setTrialsDatasetId(null);
      setActiveTrialId(null);
      setIr(null);
      setTimeline(null);
      setChanges(null);
      setRaw(null);
      setCuration(null);
      setViewCurationMode('raw');
      setActiveLaneId(null);
      return;
    }
    const targetId =
      (preferredId && list.some((d) => d.id === preferredId) ? preferredId : null) ??
      list[0].id;
    setActiveDatasetId(targetId);
  }, []);

  // Bootstrap datasets from backend API
  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        if (!cancelled) {
          await refreshDatasets(initialUrl.current.ds);
        }
      } catch {
        // backend unavailable; keep empty state
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [refreshDatasets]);

  // Load trials when activeDatasetId changes
  useEffect(() => {
    if (!activeDatasetId) return;
    let cancelled = false;
    (async () => {
      try {
        const res = await apiClient.getDatasetTrials(activeDatasetId);
        if (cancelled) return;
        setTrials(res.trials);
        setTrialsDatasetId(activeDatasetId);
        const pendingTid = pendingJumpRef.current?.trialId;
        const preferredTrial =
          (pendingTid && res.trials.some((tr) => tr.id === pendingTid) ? pendingTid : null) ??
          (activeTrialId && res.trials.some((tr) => tr.id === activeTrialId)
            ? activeTrialId
            : null) ??
          (initialUrl.current.trial && res.trials.some((tr) => tr.id === initialUrl.current.trial)
            ? initialUrl.current.trial
            : null) ??
          res.trials[0]?.id ??
          null;
        setActiveTrialId(preferredTrial);
      } catch {
        if (!cancelled) {
          setTrials([]);
          setTrialsDatasetId(null);
        }
      }
    })();
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeDatasetId, reloadTick]);

  // Load active trial IR, timeline, raw
  useEffect(() => {
    staleTabsRef.current.clear();
    if (!activeTrialId) {
      setIr(null);
      setTimeline(null);
      setChanges(null);
      setRaw(null);
      setCuration(null);
      setViewCurationMode('raw');
      setActiveLaneId(null);
      return;
    }
    let cancelled = false;
    setLoadingTrial(true);
    (async () => {
      try {
        const [irData, tlData, rawData, curData] = await Promise.all([
          apiClient.getTrialIR(activeTrialId),
          apiClient.getTrialTimeline(activeTrialId).catch(() => null),
          apiClient.getTrialRaw(activeTrialId).catch(() => null),
          apiClient.getTrialCuration(activeTrialId).catch(() => null),
        ]);
        if (cancelled) return;
        const nextCur = curData?.has_curation && curData.curation ? curData.curation : null;
        setIr(irData);
        setTimeline(tlData);
        setRaw(rawData);
        setCuration(nextCur);
        setViewCurationMode(nextCur ? 'curated' : 'raw');
        setActiveLaneId(null);

        // Apply Pending Search Hit Jump first, then Cross-Trial Pin, then URL deep-link, else smart default expansion
        const mainConv = irData.conversations.find((c) => c.is_main) ?? irData.conversations[0];
        const logicalMainConv = nextCur?.logical_main_conv_id
          ? irData.conversations.find((c) => c.id === nextCur.logical_main_conv_id)
          : undefined;
        const defaultConv = logicalMainConv ?? mainConv;

        const pendingJump = pendingJumpRef.current;
        if (pendingJump && pendingJump.trialId === activeTrialId) {
          const targetConv =
            (pendingJump.convId &&
              irData.conversations.find((c) => c.id === pendingJump.convId)) ||
            defaultConv;
          if (targetConv) setActiveConvId(targetConv.id);
          if (pendingJump.msgRef) {
            setExpandedRefs(new Set([pendingJump.msgRef]));
            setSelectedRef(pendingJump.msgRef);
            setJumpTargetRef(pendingJump.msgRef);
            setTimeout(() => setJumpTargetRef(null), 950);
          } else {
            setExpandedRefs(new Set());
            setSelectedRef(null);
          }
          pendingJumpRef.current = null;
        } else if (pinnedTargetRef.current) {
          const activePin = pinnedTargetRef.current;
          const targetConv =
            irData.conversations.find((c) => c.id === activePin.conv_id) ?? defaultConv;
          const convMsgs = targetConv?.segments.flatMap((s) => s.messages) ?? [];
          const match = convMsgs.find((m) => m.msg_idx === activePin.msg_idx);
          if (targetConv) setActiveConvId(targetConv.id);
          if (match) {
            setExpandedRefs(new Set([match.ref]));
            setSelectedRef(match.ref);
            setJumpTargetRef(match.ref);
            setTimeout(() => setJumpTargetRef(null), 950);
          } else {
            setExpandedRefs(new Set());
            setSelectedRef(null);
          }
        } else if (initialUrl.current.at && initialUrl.current.trial === activeTrialId) {
          const deepLinkRef = initialUrl.current.at;
          const targetConv =
            (initialUrl.current.conv &&
              irData.conversations.find((c) => c.id === initialUrl.current.conv)) ||
            defaultConv;
          if (targetConv) setActiveConvId(targetConv.id);
          setExpandedRefs(new Set([deepLinkRef]));
          setSelectedRef(deepLinkRef);
          setJumpTargetRef(deepLinkRef);
          setTimeout(() => setJumpTargetRef(null), 950);
          initialUrl.current.at = null;
          initialUrl.current.conv = null;
        } else {
          const explicitConv =
            initialUrl.current.conv &&
            (!initialUrl.current.trial || initialUrl.current.trial === activeTrialId)
              ? irData.conversations.find((c) => c.id === initialUrl.current.conv)
              : undefined;
          if (explicitConv) {
            setActiveConvId(explicitConv.id);
            initialUrl.current.conv = null;
          } else if (defaultConv) {
            setActiveConvId(defaultConv.id);
          }
          setExpandedRefs(new Set());
          setSelectedRef(null);
        }
      } finally {
        if (!cancelled) setLoadingTrial(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [activeTrialId, reloadTick]);

  // Load active trial Code Changes lazily (non-blocking for fast Trace rendering)
  useEffect(() => {
    if (!activeTrialId) {
      setChanges(null);
      setLoadingChanges(false);
      return;
    }
    let cancelled = false;
    setLoadingChanges(true);
    apiClient
      .getTrialChanges(activeTrialId)
      .then((res) => {
        if (!cancelled) setChanges(res);
      })
      .catch(() => {
        if (!cancelled) setChanges(null);
      })
      .finally(() => {
        if (!cancelled) setLoadingChanges(false);
      });
    return () => {
      cancelled = true;
    };
  }, [activeTrialId, reloadTick]);

  // Silent Merge for Live SSE updates (zero focus steal, zero loading flash)
  const silentSyncDataset = useCallback(
    async (datasetId: string, ev?: DatasetLiveEvent) => {
      const seq = ++liveRefreshSeqRef.current;

      if (ev?.dataset) {
        const updatedDs = ev.dataset;
        setDatasets((prev) => prev.map((d) => (d.id === updatedDs.id ? updatedDs : d)));
      }

      try {
        const trialsRes = await apiClient.getDatasetTrials(datasetId);
        if (seq !== liveRefreshSeqRef.current || activeDatasetIdRef.current !== datasetId) {
          return;
        }

        const curTid = activeTrialIdRef.current;
        const hasCurrentTrial = Boolean(
          curTid && trialsRes.trials.some((tr) => tr.id === curTid)
        );
        const shouldRefreshActiveTrial =
          hasCurrentTrial &&
          (!ev ||
            Boolean(ev.metadata_changed) ||
            Boolean(ev.changed_trials?.includes(curTid!)) ||
            Boolean(ev.added_trials?.includes(curTid!)));

        let freshIr: TrialIR | null = null;
        let freshTl: TimelineReport | null | undefined = undefined;
        let freshChanges: ChangesReport | null | undefined = undefined;
        let freshRaw: TrialRawResponse | null | undefined = undefined;
        let freshCurRes: { has_curation: boolean; curation?: TrialCuration } | null = null;
        let needTimeline = false;
        let needChanges = false;
        let needRaw = false;

        if (shouldRefreshActiveTrial && curTid) {
          const curTab = activeTabRef.current;
          needTimeline = curTab === 'timeline';
          needChanges = curTab === 'changes';
          needRaw = curTab === 'raw' || rawModalOpenRef.current;

          if (!needTimeline) staleTabsRef.current.add('timeline');
          if (!needChanges) staleTabsRef.current.add('changes');
          if (!needRaw) staleTabsRef.current.add('raw');

          [freshIr, freshTl, freshChanges, freshRaw, freshCurRes] = await Promise.all([
            apiClient.getTrialIR(curTid).catch(() => null),
            needTimeline
              ? apiClient.getTrialTimeline(curTid).catch(() => null)
              : Promise.resolve(undefined),
            needChanges
              ? apiClient.getTrialChanges(curTid).catch(() => null)
              : Promise.resolve(undefined),
            needRaw
              ? apiClient.getTrialRaw(curTid).catch(() => null)
              : Promise.resolve(undefined),
            apiClient.getTrialCuration(curTid).catch(() => null),
          ]);

          if (seq !== liveRefreshSeqRef.current || activeDatasetIdRef.current !== datasetId) {
            return;
          }
        }

        // Commit dataset, trial list, and active trial updates atomically in one React batch
        setTrials(trialsRes.trials);
        setTrialsDatasetId(datasetId);
        if (trialsRes.dataset) {
          const updatedDs = trialsRes.dataset;
          setDatasets((prev) => prev.map((d) => (d.id === updatedDs.id ? updatedDs : d)));
        }

        if (!curTid) {
          if (trialsRes.trials.length > 0) {
            setActiveTrialId(trialsRes.trials[0].id);
          }
        } else if (!hasCurrentTrial) {
          setActiveTrialId(trialsRes.trials[0]?.id ?? null);
        } else if (shouldRefreshActiveTrial && activeTrialIdRef.current === curTid) {
          if (freshIr) {
            setIr(freshIr);
          }
          if (needTimeline && freshTl !== undefined && freshTl !== null) {
            staleTabsRef.current.delete('timeline');
            setTimeline(freshTl);
          }
          if (needChanges && freshChanges !== undefined && freshChanges !== null) {
            staleTabsRef.current.delete('changes');
            setChanges(freshChanges);
          }
          if (needRaw && freshRaw !== undefined && freshRaw !== null) {
            staleTabsRef.current.delete('raw');
            setRaw(freshRaw);
          }
          if (freshCurRes) {
            const nextCur =
              freshCurRes.has_curation && freshCurRes.curation ? freshCurRes.curation : null;
            const prevHadCur = Boolean(curationRef.current);
            setCuration(nextCur);
            if (!prevHadCur && nextCur) {
              setViewCurationMode('curated');
            } else if (prevHadCur && !nextCur) {
              setViewCurationMode('raw');
              setActiveLaneId(null);
            }
          }
        }

        setLastSyncAt(new Date());
      } catch {
        // Silent refresh: never disrupt current UI on transient network error
      }
    },
    []
  );

  // Silently catch up a secondary tab if live updates arrived while viewing another tab
  useEffect(() => {
    const tid = activeTrialId;
    if (!tid) return;
    let cancelled = false;

    if (activeTab === 'timeline' && staleTabsRef.current.has('timeline')) {
      staleTabsRef.current.delete('timeline');
      apiClient
        .getTrialTimeline(tid)
        .then((res) => {
          if (!cancelled && activeTrialIdRef.current === tid) setTimeline(res);
        })
        .catch(() => {});
    }
    if (activeTab === 'changes' && staleTabsRef.current.has('changes')) {
      staleTabsRef.current.delete('changes');
      apiClient
        .getTrialChanges(tid)
        .then((res) => {
          if (!cancelled && activeTrialIdRef.current === tid) setChanges(res);
        })
        .catch(() => {});
    }
    if ((activeTab === 'raw' || rawModalOpen) && staleTabsRef.current.has('raw')) {
      staleTabsRef.current.delete('raw');
      apiClient
        .getTrialRaw(tid)
        .then((res) => {
          if (!cancelled && activeTrialIdRef.current === tid) setRaw(res);
        })
        .catch(() => {});
    }

    return () => {
      cancelled = true;
    };
  }, [activeTab, rawModalOpen, activeTrialId]);

  // Reset Live state when switching between datasets
  useEffect(() => {
    const prevId = prevDatasetIdForLiveRef.current;
    prevDatasetIdForLiveRef.current = activeDatasetId;
    if (prevId !== null && prevId !== activeDatasetId) {
      sawRunningForDatasetRef.current = false;
      setLiveAutoStopped(false);
      setLiveConnected(false);
      setLiveEnabled(false);
    }
  }, [activeDatasetId]);

  // Auto-enable & Auto-stop Live based on watchability, URL &live=1, and running trials
  useEffect(() => {
    if (!activeDatasetId) {
      sawRunningForDatasetRef.current = false;
      setLiveAutoStopped(false);
      if (liveEnabled) setLiveEnabled(false);
      return;
    }

    if (activeDataset && !isActiveDatasetWatchable) {
      sawRunningForDatasetRef.current = false;
      setLiveAutoStopped(false);
      if (liveEnabled) setLiveEnabled(false);
      return;
    }

    if (!activeDataset || !isActiveDatasetWatchable) return;

    if (initialUrl.current.live && !userDisabledLiveForDatasetRef.current.has(activeDatasetId)) {
      initialUrl.current.live = false;
      setLiveAutoStopped(false);
      setLiveEnabled(true);
      return;
    }

    if (trialsDatasetId !== activeDatasetId) return;

    const hasRunning = trials.some((tr) => tr.display_status === 'running');
    if (hasRunning) {
      if (liveEnabled) {
        sawRunningForDatasetRef.current = true;
      } else if (!userDisabledLiveForDatasetRef.current.has(activeDatasetId)) {
        sawRunningForDatasetRef.current = true;
        setLiveAutoStopped(false);
        setLiveEnabled(true);
      }
    } else if (liveEnabled && sawRunningForDatasetRef.current) {
      sawRunningForDatasetRef.current = false;
      setLiveAutoStopped(true);
      setLiveEnabled(false);
    }
  }, [activeDatasetId, activeDataset, isActiveDatasetWatchable, trials, trialsDatasetId, liveEnabled]);

  // Visibility-aware SSE EventSource lifecycle
  useEffect(() => {
    if (!liveEnabled || !activeDatasetId || !isActiveDatasetWatchable) {
      setLiveConnected(false);
      return;
    }

    let es: EventSource | null = null;
    let closed = false;

    const closeStream = () => {
      if (es) {
        es.close();
        es = null;
      }
      setLiveConnected(false);
    };

    const openStream = () => {
      if (closed || document.hidden) return;
      closeStream();

      const source = new EventSource(apiClient.getDatasetEventsUrl(activeDatasetId));
      es = source;

      source.onopen = () => {
        if (!closed && es === source) {
          setLiveConnected(true);
        }
      };

      source.onerror = () => {
        if (!closed && es === source) {
          setLiveConnected(false);
        }
      };

      source.addEventListener('connected', (event: Event) => {
        if (closed || es !== source) return;
        setLiveConnected(true);
        try {
          const data = JSON.parse((event as MessageEvent).data) as DatasetLiveEvent;
          if (data.dataset) {
            const updatedDs = data.dataset;
            setDatasets((prev) => prev.map((d) => (d.id === updatedDs.id ? updatedDs : d)));
          }
          if (data.watchable === false) {
            sawRunningForDatasetRef.current = false;
            setLiveEnabled(false);
            return;
          }
          if (data.has_running === true) {
            sawRunningForDatasetRef.current = true;
          } else if (data.has_running === false && sawRunningForDatasetRef.current) {
            void silentSyncDataset(activeDatasetId).then(() => {
              if (!closed && activeDatasetIdRef.current === activeDatasetId) {
                sawRunningForDatasetRef.current = false;
                setLiveAutoStopped(true);
                setLiveEnabled(false);
              }
            });
            return;
          }
          setLastSyncAt(new Date());
        } catch {
          // ignore malformed event payload
        }
      });

      source.addEventListener('dataset.changed', (event: Event) => {
        if (closed || es !== source) return;
        try {
          const data = JSON.parse((event as MessageEvent).data) as DatasetLiveEvent;
          if (data.has_running === true) {
            sawRunningForDatasetRef.current = true;
          }
          void silentSyncDataset(activeDatasetId, data).then(() => {
            if (
              !closed &&
              activeDatasetIdRef.current === activeDatasetId &&
              data.has_running === false &&
              sawRunningForDatasetRef.current
            ) {
              sawRunningForDatasetRef.current = false;
              setLiveAutoStopped(true);
              setLiveEnabled(false);
            }
          });
        } catch {
          void silentSyncDataset(activeDatasetId);
        }
      });

      source.addEventListener('dataset.deleted', () => {
        if (closed || es !== source) return;
        sawRunningForDatasetRef.current = false;
        setLiveAutoStopped(false);
        setLiveEnabled(false);
        setLiveConnected(false);
        void refreshDatasets(null);
      });
    };

    const handleVisibilityChange = () => {
      if (document.hidden) {
        // Immediately close EventSource so background tabs hold zero HTTP/1.1 slots
        closeStream();
      } else if (liveEnabledRef.current && !closed) {
        openStream();
        void silentSyncDataset(activeDatasetId);
      }
    };

    if (!document.hidden) {
      openStream();
    }
    document.addEventListener('visibilitychange', handleVisibilityChange);

    return () => {
      closed = true;
      document.removeEventListener('visibilitychange', handleVisibilityChange);
      closeStream();
    };
  }, [liveEnabled, activeDatasetId, isActiveDatasetWatchable, silentSyncDataset, refreshDatasets]);

  const handleToggleLive = useCallback(() => {
    if (!activeDatasetId || !isActiveDatasetWatchable) return;
    if (liveEnabled) {
      userDisabledLiveForDatasetRef.current.add(activeDatasetId);
      sawRunningForDatasetRef.current = false;
      setLiveAutoStopped(false);
      setLiveEnabled(false);
    } else {
      userDisabledLiveForDatasetRef.current.delete(activeDatasetId);
      setLiveAutoStopped(false);
      sawRunningForDatasetRef.current =
        trialsDatasetId === activeDatasetId &&
        trials.some((tr) => tr.display_status === 'running');
      setLiveEnabled(true);
    }
  }, [activeDatasetId, isActiveDatasetWatchable, liveEnabled, trials, trialsDatasetId]);

  // URL Deep-Link State Sync
  useEffect(() => {
    const params = new URLSearchParams();
    if (activeDatasetId) params.set('ds', activeDatasetId);
    if (liveEnabled) params.set('live', '1');
    if (viewMode === 'search') {
      params.set('view', 'search');
      if (searchQuery.trim()) params.set('q', searchQuery.trim());
    } else if (viewMode === 'analytics') {
      params.set('view', 'analytics');
      if (analyticsSubTab !== 'pareto') params.set('sub', analyticsSubTab);
    } else if (viewMode === 'compare' && compareContext) {
      params.set('view', 'compare');
      params.set('trialA', compareContext.trialIdA);
      params.set('trialB', compareContext.trialIdB);
    } else {
      if (activeTrialId) params.set('trial', activeTrialId);
      if (activeConvId && activeConvId !== 'main') params.set('conv', activeConvId);
      if (selectedRef) params.set('at', selectedRef);
      if (findQuery.trim()) params.set('hl', findQuery.trim());
      if (activeTab !== 'trace') params.set('tab', activeTab);
    }
    const qs = params.toString();
    const nextUrl = `${window.location.pathname}${qs ? `?${qs}` : ''}`;
    window.history.replaceState(null, '', nextUrl);
  }, [
    activeDatasetId,
    activeTrialId,
    activeConvId,
    selectedRef,
    findQuery,
    searchQuery,
    activeTab,
    viewMode,
    analyticsSubTab,
    compareContext,
    liveEnabled,
  ]);

  // Active conversation (or virtual lane) messages list (for j/k navigation & Expand All)
  const activeMessages = useMemo(() => {
    if (!ir) return [] as Message[];
    if (viewCurationMode === 'curated' && activeLaneId && curation?.virtual_lanes) {
      const lane = curation.virtual_lanes.find((l) => l.lane_id === activeLaneId);
      if (lane) {
        return buildVirtualLaneConversation(lane, ir).segments.flatMap((s) => s.messages);
      }
    }
    const conv = ir.conversations.find((c) => c.id === activeConvId) ?? ir.conversations[0];
    return conv?.segments.flatMap((s) => s.messages) ?? [];
  }, [ir, activeConvId, activeLaneId, viewCurationMode, curation]);

  const jumpToMessageRef = useCallback(
    (ref: string, convId?: string) => {
      if (convId) {
        setActiveLaneId(null);
        if (convId !== activeConvId) {
          setActiveConvId(convId);
        }
      }
      setActiveTab('trace');
      setExpandedRefs((prev) => {
        const next = new Set(prev);
        next.add(ref);
        return next;
      });
      setSelectedRef(ref);
      setJumpTargetRef(ref);
      setTimeout(() => setJumpTargetRef(null), 950);
    },
    [activeConvId]
  );

  const handleJumpToEvidenceRef = useCallback(
    (ref: string, fallbackConvId?: string, fallbackMsgRef?: string) => {
      const parsed = parseEvidenceRef(ref);
      if (parsed?.kind === 'diff' && parsed.diffPath) {
        setFocusChangePath(parsed.diffPath);
        setActiveTab('changes');
        return;
      }

      let targetConvId = parsed?.convId || fallbackConvId;
      let targetMsgRef = parsed?.msgRef || fallbackMsgRef;

      if (ir) {
        // Resolve turn:<n> ref to the first message of that turn
        if (parsed?.kind === 'turn' && parsed.turn !== undefined && !targetMsgRef) {
          const preferredConv =
            (targetConvId && ir.conversations.find((c) => c.id === targetConvId)) ||
            (curation?.logical_main_conv_id &&
              ir.conversations.find((c) => c.id === curation.logical_main_conv_id)) ||
            ir.conversations.find((c) => c.id === activeConvId) ||
            ir.conversations.find((c) => c.is_main) ||
            ir.conversations[0];
          const match = preferredConv?.segments
            .flatMap((s) => s.messages)
            .find((m) => m.turn === parsed.turn);
          if (preferredConv && match) {
            targetConvId = preferredConv.id;
            targetMsgRef = match.ref;
          }
        }

        // If convId wasn't explicitly specified, locate which conversation contains targetMsgRef
        if (targetMsgRef && !targetConvId) {
          const orderedConvs = [
            ...(curation?.logical_main_conv_id
              ? ir.conversations.filter((c) => c.id === curation.logical_main_conv_id)
              : []),
            ...ir.conversations.filter((c) => c.id === activeConvId),
            ...ir.conversations,
          ];
          const seen = new Set<string>();
          for (const c of orderedConvs) {
            if (seen.has(c.id)) continue;
            seen.add(c.id);
            if (c.segments.some((s) => s.messages.some((m) => m.ref === targetMsgRef))) {
              targetConvId = c.id;
              break;
            }
          }
        }
      }

      if (targetMsgRef) {
        jumpToMessageRef(targetMsgRef, targetConvId);
      } else if (targetConvId) {
        setActiveLaneId(null);
        setActiveConvId(targetConvId);
        setActiveTab('trace');
      }
    },
    [ir, curation, activeConvId, jumpToMessageRef]
  );

  const handleChangeViewCurationMode = useCallback((mode: ViewCurationMode) => {
    setViewCurationMode(mode);
    if (mode === 'raw') {
      setActiveLaneId(null);
    }
  }, []);

  const handleResetCuration = useCallback(async () => {
    if (!activeTrialId) return;
    try {
      await apiClient.deleteTrialCuration(activeTrialId);
      setCuration(null);
      setViewCurationMode('raw');
      setActiveLaneId(null);
    } catch {
      // ignore transient delete errors
    }
  }, [activeTrialId]);

  const handleCurationLiveUpdate = useCallback((trialId: string, nextCur: TrialCuration) => {
    if (activeTrialIdRef.current !== trialId) return;
    setCuration(nextCur);
    setViewCurationMode('curated');
  }, []);

  const handleSelectLane = useCallback((laneId: string | null) => {
    setActiveLaneId(laneId);
    if (laneId !== null) {
      setActiveTab('trace');
    }
  }, []);

  const toggleExpand = useCallback((ref: string) => {
    setSelectedRef(ref);
    setExpandedRefs((prev) => {
      const next = new Set(prev);
      if (next.has(ref)) next.delete(ref);
      else next.add(ref);
      return next;
    });
  }, []);

  const switchTrialDelta = useCallback(
    (delta: number) => {
      const order = filteredTrialIds.length > 0 ? filteredTrialIds : trials.map((x) => x.id);
      if (order.length <= 1 || !activeTrialId) return;
      const idx = order.indexOf(activeTrialId);
      if (idx === -1) return;
      const nextIdx = (idx + delta + order.length) % order.length;
      setActiveTrialId(order[nextIdx]);
    },
    [filteredTrialIds, trials, activeTrialId]
  );

  // Global Keyboard Navigation: j/k, Enter, Esc, ←/→, ⌘F, ⌘J
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName?.toLowerCase();
      const isEditing = tag === 'input' || tag === 'textarea' || tag === 'select';

      // ⌘K / Ctrl+K -> Cross-Trajectory Full-Text Search
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setViewMode('search');
        setSearchFocusTick((n) => n + 1);
        return;
      }

      // ⌘F / Ctrl+F
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'f') {
        if (viewMode !== 'workspace') return;
        e.preventDefault();
        setActiveTab('trace');
        setFindOpen(true);
        return;
      }

      // ⌘J / Ctrl+J
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'j') {
        e.preventDefault();
        setRawModalOverride(null);
        setRawModalOpen((o) => !o);
        return;
      }

      if (e.key === 'Escape') {
        if (shortcutsOpen) {
          setShortcutsOpen(false);
          return;
        }
        if (rawModalOpen) {
          setRawModalOpen(false);
          return;
        }
        if (datasetModalOpen) {
          setDatasetModalOpen(false);
          return;
        }
        if (findOpen) {
          setFindOpen(false);
          return;
        }
        if (selectedRef) {
          setExpandedRefs((prev) => {
            const next = new Set(prev);
            next.delete(selectedRef);
            return next;
          });
        }
        return;
      }

      if (isEditing || e.metaKey || e.ctrlKey || e.altKey) return;

      if (e.key === '?') {
        e.preventDefault();
        setShortcutsOpen((o) => !o);
        return;
      }

      if (viewMode !== 'workspace') return;

      if (e.key === 'ArrowLeft') {
        e.preventDefault();
        switchTrialDelta(-1);
        return;
      }
      if (e.key === 'ArrowRight') {
        e.preventDefault();
        switchTrialDelta(1);
        return;
      }

      if (activeTab === 'trace' && activeMessages.length > 0) {
        if (e.key === 'j' || e.key === 'k') {
          e.preventDefault();
          const curIdx = selectedRef
            ? activeMessages.findIndex((m) => m.ref === selectedRef)
            : -1;
          const nextIdx =
            e.key === 'j'
              ? Math.min(activeMessages.length - 1, curIdx + 1)
              : Math.max(0, curIdx <= 0 ? 0 : curIdx - 1);
          const target = activeMessages[nextIdx];
          if (target) {
            setSelectedRef(target.ref);
            setExpandedRefs((prev) => {
              const next = new Set(prev);
              next.add(target.ref);
              return next;
            });
          }
          return;
        }

        if (e.key === 'Enter' && selectedRef) {
          e.preventDefault();
          toggleExpand(selectedRef);
        }
      }
    };

    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [
    activeMessages,
    activeTab,
    datasetModalOpen,
    findOpen,
    rawModalOpen,
    selectedRef,
    shortcutsOpen,
    switchTrialDelta,
    toggleExpand,
    viewMode,
  ]);

  const handleOpenTrialInWorkspace = useCallback(
    async (trialId: string, datasetId?: string) => {
      setActiveTrialId(trialId);
      setActiveTab('trace');
      setViewMode('workspace');
      if (datasetId && datasetId !== activeDatasetId) {
        setActiveDatasetId(datasetId);
        return;
      }
      // If the trial belongs to a different dataset, sync activeDatasetId gracefully
      if (!trials.some((tr) => tr.id === trialId)) {
        try {
          const trialIr = await apiClient.getTrialIR(trialId);
          if (trialIr.summary.dataset_id && trialIr.summary.dataset_id !== activeDatasetId) {
            setActiveDatasetId(trialIr.summary.dataset_id);
          }
        } catch {
          // ignore
        }
      }
    },
    [trials, activeDatasetId]
  );

  const handleOpenSearchHit = useCallback(
    (hit: SearchHit, query: string) => {
      pendingJumpRef.current = {
        trialId: hit.trial_id,
        convId: hit.conv_id,
        msgRef: hit.msg_ref,
      };

      const cleanedQuery = query.trim().replace(/^"+|"+$/g, '');
      if (cleanedQuery) {
        setFindQuery(cleanedQuery);
        setFindOpen(true);
      } else {
        setFindQuery('');
        setFindOpen(false);
      }

      setViewMode('workspace');
      setActiveTab('trace');

      if (hit.dataset_id && hit.dataset_id !== activeDatasetId) {
        setActiveDatasetId(hit.dataset_id);
      }
      setActiveTrialId(hit.trial_id);

      // If this trial's IR is already loaded, apply the jump immediately
      if (ir && ir.summary.id === hit.trial_id) {
        const mainConv = ir.conversations.find((c) => c.is_main) ?? ir.conversations[0];
        const targetConv =
          (hit.conv_id && ir.conversations.find((c) => c.id === hit.conv_id)) || mainConv;
        setActiveLaneId(null);
        if (targetConv) setActiveConvId(targetConv.id);
        if (hit.msg_ref) {
          setExpandedRefs((prev) => {
            const next = new Set(prev);
            next.add(hit.msg_ref);
            return next;
          });
          setSelectedRef(hit.msg_ref);
          setJumpTargetRef(hit.msg_ref);
          setTimeout(() => setJumpTargetRef(null), 950);
        }
        pendingJumpRef.current = null;
      }
    },
    [activeDatasetId, ir]
  );

  const handleOpenSearchPreset = useCallback((preset: SearchPreset) => {
    setSearchPreset({ ...preset, id: Date.now() });
    setSearchQuery(preset.query ?? '');
    setViewMode('search');
    setSearchFocusTick((n) => n + 1);
  }, []);

  const handleOpenComparePair = useCallback(
    (pair: ABTaskPair, labelA: string, labelB: string) => {
      setCompareContext({
        trialIdA: pair.trial_a.id,
        trialIdB: pair.trial_b.id,
        labelA,
        labelB,
        pair,
      });
      setViewMode('compare');
    },
    []
  );

  const handleOpenRawForTrial = useCallback(async (trialId: string, seq?: number) => {
    setRawFocusSeq(seq ?? null);
    try {
      const r = await apiClient.getTrialRaw(trialId);
      setRawModalOverride(r);
      setRawModalOpen(true);
    } catch {
      setRawModalOverride(null);
      setRawModalOpen(true);
    }
  }, []);

  const handleReloadDataset = useCallback(
    async (targetId?: string | null) => {
      const dsId = targetId ?? activeDatasetId;
      if (!dsId) return;
      setReloadingDatasetId(dsId);
      try {
        const updated = await apiClient.reloadDataset(dsId);
        await refreshDatasets(activeDatasetId ?? updated.id);
        setReloadTick((n) => n + 1);
        setLastSyncAt(new Date());
      } finally {
        setReloadingDatasetId(null);
      }
    },
    [activeDatasetId, refreshDatasets]
  );

  const handleTogglePin = useCallback((msg: Message) => {
    setPinnedTarget((cur) => {
      if (cur && cur.conv_id === msg.conv_id && cur.msg_idx === msg.msg_idx) {
        return null;
      }
      return { conv_id: msg.conv_id, msg_idx: msg.msg_idx };
    });
  }, []);

  const handleOpenRawFromRow = useCallback((seq?: number) => {
    setRawModalOverride(null);
    setRawFocusSeq(seq ?? null);
    setRawModalOpen(true);
  }, []);

  const handleSelectConvFromTrace = useCallback(
    (convId: string, jumpRef?: string) => {
      setActiveLaneId(null);
      setActiveConvId(convId);
      if (jumpRef) jumpToMessageRef(jumpRef, convId);
    },
    [jumpToMessageRef]
  );

  const handleSelectConvFromRight = useCallback((convId: string) => {
    setActiveLaneId(null);
    setActiveConvId(convId);
    setActiveTab('trace');
  }, []);

  const handleOpenFileChangeFromRight = useCallback((path: string) => {
    setFocusChangePath(path);
    setActiveTab('changes');
  }, []);

  const handleOpenChangesTab = useCallback(() => {
    setActiveTab('changes');
  }, []);

  const handleSelectTrialFromSidebar = useCallback((id: string) => {
    setActiveTrialId(id);
  }, []);

  const trialIndex = useMemo(() => {
    const order = filteredTrialIds.length > 0 ? filteredTrialIds : trials.map((x) => x.id);
    if (!activeTrialId) return { pos: 0, total: order.length };
    return { pos: order.indexOf(activeTrialId) + 1, total: order.length };
  }, [filteredTrialIds, trials, activeTrialId]);

  const lazyViewFallback = (
    <div className="flex-1 h-full flex items-center justify-center gap-2 p-8 text-[12.5px] text-[var(--pt-text-muted)]">
      <Loader2 className="w-4 h-4 animate-spin text-blue-600" />
      <span>{t('loading')}</span>
    </div>
  );

  return (
    <div className="h-screen w-screen flex flex-col overflow-hidden bg-[var(--pt-bg)] text-[var(--pt-text)]">
      {/* Top Navigation Bar */}
      <TopBar
        activeDataset={activeDataset}
        datasetsCount={datasets.length}
        dark={dark}
        sidebarOpen={sidebarOpen}
        viewMode={viewMode}
        onChangeViewMode={(next) => {
          setViewMode(next);
          if (next === 'search') {
            setSearchFocusTick((n) => n + 1);
          }
        }}
        onToggleSidebar={() => setSidebarOpen((o) => !o)}
        onOpenDatasets={() => setDatasetModalOpen(true)}
        reloadingDataset={Boolean(activeDatasetId && reloadingDatasetId === activeDatasetId)}
        onReloadDataset={() => {
          void handleReloadDataset(activeDatasetId);
        }}
        liveEnabled={liveEnabled}
        liveConnected={liveConnected}
        lastSyncAt={lastSyncAt}
        liveAutoStopped={liveAutoStopped}
        onToggleLive={handleToggleLive}
        onExportDataset={() => {
          if (activeDatasetId) {
            void apiClient.exportDatasetZip(activeDatasetId, activeDataset?.label);
          }
        }}
        onToggleDark={() => setDark((d) => !d)}
        onCopyLink={() => {
          navigator.clipboard?.writeText(window.location.href).catch(() => {});
        }}
        onOpenRawModal={() => {
          setRawModalOverride(null);
          setRawFocusSeq(null);
          setRawModalOpen(true);
        }}
        onOpenShortcuts={() => setShortcutsOpen(true)}
      />

      {/* Main Content Area: Workspace | Search | Analytics | Side-by-Side Compare */}
      {viewMode === 'compare' && compareContext ? (
        <Suspense fallback={lazyViewFallback}>
          <CompareView
            trialIdA={compareContext.trialIdA}
            trialIdB={compareContext.trialIdB}
            labelA={compareContext.labelA}
            labelB={compareContext.labelB}
            pair={compareContext.pair}
            reloadToken={reloadTick}
            onBackToAB={() => {
              setAnalyticsSubTab('ab');
              setViewMode('analytics');
            }}
            onOpenSingleTrial={(tid) => void handleOpenTrialInWorkspace(tid)}
            onOpenRawForTrial={(tid, seq) => void handleOpenRawForTrial(tid, seq)}
          />
        </Suspense>
      ) : viewMode === 'search' ? (
        <Suspense fallback={lazyViewFallback}>
          <SearchView
            datasets={datasets}
            activeDatasetId={activeDatasetId}
            reloadToken={reloadTick}
            initialQuery={searchQuery}
            initialPreset={searchPreset}
            focusTick={searchFocusTick}
            onQueryChange={setSearchQuery}
            onOpenHit={handleOpenSearchHit}
            onOpenTrial={(tid, dsId) => void handleOpenTrialInWorkspace(tid, dsId)}
          />
        </Suspense>
      ) : viewMode === 'analytics' ? (
        <Suspense fallback={lazyViewFallback}>
          <AnalyticsView
            datasets={datasets}
            activeDatasetId={activeDatasetId}
            reloadToken={reloadTick}
            subTab={analyticsSubTab}
            onSubTabChange={setAnalyticsSubTab}
            groupA={abGroupA}
            groupB={abGroupB}
            onGroupAChange={setAbGroupA}
            onGroupBChange={setAbGroupB}
            onOpenTrial={(tid) => void handleOpenTrialInWorkspace(tid)}
            onOpenCompare={handleOpenComparePair}
            onOpenSearchPreset={handleOpenSearchPreset}
          />
        </Suspense>
      ) : (
        <div className="flex-1 flex min-h-0 overflow-hidden">
        {sidebarOpen && (
          <LeftSidebar
            trials={trials}
            activeTrialId={activeTrialId}
            width={sidebarWidth}
            onWidthChange={setSidebarWidth}
            onSelectTrial={handleSelectTrialFromSidebar}
            onFilteredTrialsChange={setFilteredTrialIds}
            ir={ir}
            activeConvId={activeConvId}
            onSelectConv={handleSelectConvFromRight}
            curation={curation}
            viewCurationMode={viewCurationMode}
            onChangeViewCurationMode={handleChangeViewCurationMode}
            onResetCuration={handleResetCuration}
            activeLaneId={activeLaneId}
            onSelectLane={handleSelectLane}
          />
        )}

        {/* Center Main Content */}
        <main className="flex-1 flex flex-col min-w-0 min-h-0 overflow-hidden blueprint-grid">
          {!ir ? (
            <div className="flex-1 flex items-center justify-center p-6">
              <div className="surface-card p-8 max-w-md text-center space-y-4">
                <div className="w-12 h-12 rounded-xl bg-blue-600/12 text-blue-600 dark:text-blue-400 mx-auto flex items-center justify-center">
                  <Database className="w-6 h-6" />
                </div>
                <div className="space-y-1">
                  <h2 className="m-0 text-[16px] font-bold text-[var(--pt-text)]">
                    {loadingTrial ? t('loading') : 'PrismTraj'}
                  </h2>
                  <p className="m-0 text-[12.5px] text-[var(--pt-text-muted)]">
                    {t('emptyDatasetHint')}
                  </p>
                </div>
                <div className="flex items-center justify-center gap-2">
                  <button
                    type="button"
                    onClick={() => setDatasetModalOpen(true)}
                    className="px-3.5 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-[12px] font-semibold transition cursor-pointer"
                  >
                    {t('manageDatasets')}
                  </button>
                </div>
              </div>
            </div>
          ) : (
            <>
              {/* Trial Header Strip + Primary Tabs */}
              <div
                className={`px-4 bg-[var(--pt-surface)] border-b border-[var(--pt-border)] shrink-0 ${
                  activeTab === 'changes' ? 'py-1.5' : 'py-2.5 space-y-2'
                }`}
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2 min-w-0">
                    {/* Prev / Next Trial Quick Buttons */}
                    <div className="inline-flex items-center rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)]">
                      <button
                        type="button"
                        onClick={() => switchTrialDelta(-1)}
                        title="Previous Trial (←)"
                        className="p-1 text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] cursor-pointer"
                      >
                        <ChevronLeft className="w-3.5 h-3.5" />
                      </button>
                      <span className="px-1.5 font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums border-x border-[var(--pt-border)]">
                        {trialIndex.pos}/{trialIndex.total}
                      </span>
                      <button
                        type="button"
                        onClick={() => switchTrialDelta(1)}
                        title="Next Trial (→)"
                        className="p-1 text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] cursor-pointer"
                      >
                        <ChevronRight className="w-3.5 h-3.5" />
                      </button>
                    </div>

                    <h1 className="m-0 text-[13.5px] font-bold text-[var(--pt-text)] truncate">
                      {ir.summary.name}
                    </h1>

                    {(() => {
                      const st = getStatusClasses(ir.summary.display_status);
                      const statusText =
                        ir.summary.display_status === 'evaluated'
                          ? t('statusEvaluated')
                          : ir.summary.display_status;
                      const pmVal =
                        ir.outcome.reward?.primary_metric && ir.outcome.reward.metrics
                          ? ir.outcome.reward.metrics[ir.outcome.reward.primary_metric]
                          : ir.summary.primary_metric_value;
                      const pmChip = formatPrimaryMetricChip(
                        ir.outcome.reward?.primary_metric ?? ir.summary.primary_metric,
                        pmVal,
                        true
                      );
                      return (
                        <>
                          <span
                            className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-full border text-[10px] font-bold uppercase ${st.bg} ${st.text} ${st.border}`}
                          >
                            <span className={`w-1.5 h-1.5 rounded-full ${st.dot}`} />
                            {statusText}
                          </span>
                          {pmChip && (
                            <span
                              className="inline-flex items-center px-2 py-0.5 rounded-full border border-teal-500/30 bg-teal-500/12 dark:bg-teal-500/18 text-teal-700 dark:text-teal-300 font-mono text-[10.5px] font-semibold tabular-nums shrink-0"
                            >
                              {pmChip}
                            </span>
                          )}
                        </>
                      );
                    })()}

                    {activeTab !== 'changes' &&
                      Object.entries(ir.summary.axes ?? {}).map(([k, v]) => (
                        <span
                          key={k}
                          className="hidden lg:inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-[var(--pt-surface-2)] border border-[var(--pt-border)] font-mono text-[10.5px] text-[var(--pt-text-secondary)]"
                        >
                          <span className="text-[var(--pt-text-muted)]">{k}:</span>
                          <span>{v}</span>
                        </span>
                      ))}
                  </div>

                  {/* Primary Tabs + One-Click AI Curation Trigger */}
                  <div className="flex flex-wrap items-center gap-2 shrink-0">
                    <div className="inline-flex rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface-2)] p-0.5 shrink-0">
                      <button
                        type="button"
                        onClick={() => setActiveTab('trace')}
                        className={`inline-flex items-center gap-1.5 px-3 py-1 rounded-md text-[12px] font-semibold transition cursor-pointer ${
                          activeTab === 'trace'
                            ? 'bg-blue-600 text-white shadow-xs'
                            : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
                        }`}
                      >
                        <MessageSquareText className="w-3.5 h-3.5" />
                        {t('tabTrace')}
                      </button>
                      <button
                        type="button"
                        onClick={() => setActiveTab('changes')}
                        className={`inline-flex items-center gap-1.5 px-3 py-1 rounded-md text-[12px] font-semibold transition cursor-pointer ${
                          activeTab === 'changes'
                            ? 'bg-blue-600 text-white shadow-xs'
                            : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
                        }`}
                      >
                        <FileDiff className="w-3.5 h-3.5" />
                        {t('tabChanges')}
                        {changes && changes.mutated_files > 0 && (
                          <span
                            className={`px-1.5 py-0 rounded-full font-mono text-[10px] tabular-nums ${
                              activeTab === 'changes'
                                ? 'bg-white/20 text-white'
                                : 'bg-blue-500/12 text-blue-700 dark:text-blue-300'
                            }`}
                          >
                            {changes.mutated_files}
                          </span>
                        )}
                      </button>
                      <button
                        type="button"
                        onClick={() => setActiveTab('timeline')}
                        className={`inline-flex items-center gap-1.5 px-3 py-1 rounded-md text-[12px] font-semibold transition cursor-pointer ${
                          activeTab === 'timeline'
                            ? 'bg-blue-600 text-white shadow-xs'
                            : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
                        }`}
                      >
                        <Clock className="w-3.5 h-3.5" />
                        {t('tabTimeline')}
                      </button>
                      <button
                        type="button"
                        onClick={() => setActiveTab('funnel')}
                        className={`inline-flex items-center gap-1.5 px-3 py-1 rounded-md text-[12px] font-semibold transition cursor-pointer ${
                          activeTab === 'funnel'
                            ? 'bg-blue-600 text-white shadow-xs'
                            : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
                        }`}
                      >
                        <Wrench className="w-3.5 h-3.5" />
                        {t('tabFunnel')}
                      </button>
                      <button
                        type="button"
                        onClick={() => setActiveTab('raw')}
                        className={`inline-flex items-center gap-1.5 px-3 py-1 rounded-md text-[12px] font-semibold transition cursor-pointer ${
                          activeTab === 'raw'
                            ? 'bg-blue-600 text-white shadow-xs'
                            : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
                        }`}
                      >
                        <Braces className="w-3.5 h-3.5" />
                        {t('tabRaw')}
                      </button>
                    </div>

                    <AICurateControl
                      trialId={ir.summary.id}
                      trialName={ir.summary.name}
                      curation={curation}
                      onCurationLiveUpdate={handleCurationLiveUpdate}
                      onResetCuration={handleResetCuration}
                    />
                  </div>
                </div>

                {/* Compact KPI Metric Strip (hidden on Changes tab to maximize code viewport) */}
                {activeTab !== 'changes' && (
                  <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] font-mono tabular-nums text-[var(--pt-text-muted)]">
                    <span>
                      {t('turns')}: <strong className="text-[var(--pt-text)]">{ir.summary.metrics.turns}</strong>
                    </span>
                    <span>
                      In/Out:{' '}
                      <strong className="text-[var(--pt-text)]">
                        {formatTokens(ir.summary.metrics.input_tokens)} / {formatTokens(ir.summary.metrics.output_tokens)}
                      </strong>
                    </span>
                    <span>
                      {t('cacheHit')}:{' '}
                      <strong className="text-emerald-600 dark:text-emerald-400">
                        {formatPct(ir.summary.metrics.cache_hit_rate)}
                      </strong>
                    </span>
                    <span>
                      {t('wallClock')}: <strong className="text-[var(--pt-text)]">{formatDuration(ir.summary.metrics.wall_ms)}</strong>
                    </span>
                    <span>
                      {t('avgTtft')}: <strong className="text-[var(--pt-text)]">{formatDuration(ir.summary.metrics.avg_ttft_ms)}</strong>
                    </span>
                    <span>
                      {t('tps')}: <strong className="text-[var(--pt-text)]">{ir.summary.metrics.tps.toFixed(1)}</strong>
                    </span>
                    <span>
                      {t('cost')}:{' '}
                      <strong className="text-[var(--pt-text)]">
                        {formatCost(ir.summary.metrics.cost_native, ir.summary.metrics.currency)}
                      </strong>
                    </span>
                    {ir.summary.metrics.total_cold_start_ms > 0 && (
                      <span className="text-cyan-600 dark:text-cyan-400">
                        {t('coldStart')}: <strong>{formatDuration(ir.summary.metrics.total_cold_start_ms)}</strong>
                      </span>
                    )}
                  </div>
                )}
              </div>

              {/* Active Tab Body + Right Summary Panel */}
              <div className="flex-1 flex min-h-0 overflow-hidden">
                <div className="flex-1 min-w-0 min-h-0 overflow-hidden">
                  {activeTab === 'trace' && (
                    <TraceView
                      ir={ir}
                      activeConvId={activeConvId}
                      onSelectConv={handleSelectConvFromTrace}
                      expandedRefs={expandedRefs}
                      selectedRef={selectedRef}
                      jumpTargetRef={jumpTargetRef}
                      pinnedTarget={pinnedTarget}
                      findOpen={findOpen}
                      findQuery={findQuery}
                      onFindOpenChange={setFindOpen}
                      onFindQueryChange={setFindQuery}
                      onToggleExpand={toggleExpand}
                      onExpandAll={() => setExpandedRefs(new Set(activeMessages.map((m) => m.ref)))}
                      onCollapseAll={() => setExpandedRefs(new Set())}
                      onTogglePin={handleTogglePin}
                      onClearPin={() => setPinnedTarget(null)}
                      onOpenRaw={handleOpenRawFromRow}
                      onJumpToRef={jumpToMessageRef}
                      curation={curation}
                      viewCurationMode={viewCurationMode}
                      activeLaneId={activeLaneId}
                      onSelectLane={setActiveLaneId}
                      onJumpToEvidenceRef={handleJumpToEvidenceRef}
                    />
                  )}

                  {activeTab === 'changes' && (
                    <Suspense fallback={lazyViewFallback}>
                      <ChangesView
                        changes={changes}
                        loading={loadingChanges}
                        focusPath={focusChangePath}
                        onFocusPathHandled={() => setFocusChangePath(null)}
                        onJumpToMsg={(ref, convId) => jumpToMessageRef(ref, convId)}
                      />
                    </Suspense>
                  )}

                  {activeTab === 'timeline' && (
                    <Suspense fallback={lazyViewFallback}>
                      <TimelineView
                        timeline={timeline}
                        onJumpToMsg={(ref) => jumpToMessageRef(ref)}
                        onExportPerfetto={() => {
                          if (activeTrialId) {
                            void apiClient.downloadPerfettoTrace(activeTrialId);
                          }
                        }}
                      />
                    </Suspense>
                  )}

                  {activeTab === 'funnel' && (
                    <div className="h-full overflow-y-auto p-4">
                      <div className="max-w-[1440px] mx-auto">
                        <Suspense fallback={lazyViewFallback}>
                          <FunnelView
                            datasets={datasets}
                            activeDatasetId={activeDatasetId}
                            trialId={ir.summary.id}
                            reloadToken={reloadTick}
                            onOpenTrial={(tid) => void handleOpenTrialInWorkspace(tid)}
                            onJumpToMsg={(ref, convId) => jumpToMessageRef(ref, convId)}
                            onOpenSearchPreset={handleOpenSearchPreset}
                          />
                        </Suspense>
                      </div>
                    </div>
                  )}

                  {activeTab === 'raw' && (
                    <RawJsonContent raw={raw} focusSeq={rawFocusSeq} />
                  )}
                </div>

                {/* Right Summary Panel (auto-hidden on Changes & Funnel tabs so Diff and Funnel tables get full width) */}
                {activeTab !== 'changes' && activeTab !== 'funnel' && (
                  <div className="hidden lg:flex min-h-0">
                    <RightSummaryPanel
                      ir={ir}
                      changes={changes}
                      activeConvId={activeConvId}
                      curation={curation}
                      viewCurationMode={viewCurationMode}
                      activeLaneId={activeLaneId}
                      onJumpToMsg={jumpToMessageRef}
                      onSelectConv={handleSelectConvFromRight}
                      onSelectLane={handleSelectLane}
                      onOpenFileChange={handleOpenFileChangeFromRight}
                      onOpenChangesTab={handleOpenChangesTab}
                    />
                  </div>
                )}
              </div>
            </>
          )}
        </main>
        </div>
      )}

      {/* Dataset Drawer / Manager Modal */}
      <DatasetModal
        open={datasetModalOpen}
        datasets={datasets}
        activeDatasetId={activeDatasetId}
        onClose={() => setDatasetModalOpen(false)}
        onSelectDataset={(id) => setActiveDatasetId(id)}
        onOpenLocalPath={async (path, label) => {
          const created = await apiClient.openLocalDataset(path, label);
          await refreshDatasets(created.id);
        }}
        onUploadFile={async (file) => {
          const created = await apiClient.uploadDataset(file);
          await refreshDatasets(created.id);
        }}
        onReloadDataset={async (id) => {
          await handleReloadDataset(id);
        }}
        reloadingDatasetId={reloadingDatasetId}
        onExportDataset={async (id, label) => {
          await apiClient.exportDatasetZip(id, label);
        }}
        onDeleteDataset={async (id) => {
          await apiClient.deleteDataset(id);
          await refreshDatasets(id === activeDatasetId ? null : activeDatasetId);
        }}
      />

      {/* Tri-Mode Raw JSON Modal (⌘J) */}
      <RawJsonModal
        open={rawModalOpen}
        raw={rawModalOverride ?? raw}
        focusSeq={rawFocusSeq}
        onClose={() => {
          setRawModalOpen(false);
          setRawModalOverride(null);
        }}
      />

      {/* Keyboard Shortcuts Modal */}
      {shortcutsOpen && (
        <div
          className="fixed inset-0 z-50 bg-slate-950/55 backdrop-blur-[2px] flex items-center justify-center p-4"
          onClick={() => setShortcutsOpen(false)}
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-md rounded-xl border border-[var(--pt-border-strong)] bg-[var(--pt-surface)] shadow-2xl overflow-hidden"
          >
            <div className="px-4 py-3 border-b border-[var(--pt-border)] bg-[var(--pt-surface-2)] flex items-center justify-between">
              <span className="font-bold text-[13px] text-[var(--pt-text)]">{t('keyboardHelp')}</span>
              <button
                type="button"
                onClick={() => setShortcutsOpen(false)}
                className="p-1 text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] cursor-pointer"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            <div className="p-4 space-y-2 text-[12px]">
              {[
                ['j / k', 'Next / Previous message & expand'],
                ['Enter', 'Toggle expand selected message'],
                ['← / →', 'Switch Previous / Next Trial (preserves Pin)'],
                ['⌘K / Ctrl+K', t('shortcutSearch')],
                ['⌘F / Ctrl+F', 'Cross-collapsed Find across all messages'],
                ['⌘J / Ctrl+J', 'Toggle Tri-Mode Raw JSON Viewer'],
                ['⌘ / Ctrl + Wheel', 'Zoom Multi-Lane Swimlane Timeline'],
                ['Esc', 'Close Modal / Find Bar / Collapse row'],
              ].map(([keys, desc]) => (
                <div key={keys} className="flex items-center justify-between gap-4 py-1 border-b last:border-b-0 border-[var(--pt-border)]/60">
                  <kbd className="px-2 py-0.5 rounded bg-[var(--pt-surface-2)] border border-[var(--pt-border-strong)] font-mono text-[11px] font-semibold text-[var(--pt-text)]">
                    {keys}
                  </kbd>
                  <span className="text-[var(--pt-text-secondary)] text-right">{desc}</span>
                </div>
              ))}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

export default function App() {
  return (
    <I18nProvider>
      <PrismTrajApp />
    </I18nProvider>
  );
}

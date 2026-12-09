import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  ArrowUpRight,
  Check,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Copy,
  Eye,
  FileCode2,
  FileDiff,
  FileMinus2,
  FilePlus2,
  FileText,
  FolderOpen,
  GitCommitHorizontal,
  History,
  Maximize2,
  Minimize2,
  Pause,
  Play,
  Search,
  SplitSquareHorizontal,
  AlignJustify,
  UnfoldVertical,
  FoldVertical,
  X,
  Info,
} from 'lucide-react';
import type {
  ChangeStep,
  ChangesReport,
  FileChangeStatus,
  FileChangeSummary,
  FileOpKind,
} from '../types/traj';
import { useI18n, type I18nKey } from '../i18n';
import {
  collapseDiffContext,
  computeMyersDiff,
  pairSplitRows,
  type DiffHunkChunk,
} from '../utils/format';
import { buildUnifiedPatch } from '../mock/mockChanges';

export interface ChangesViewProps {
  changes: ChangesReport | null;
  loading?: boolean;
  focusPath?: string | null;
  onFocusPathHandled?: () => void;
  onJumpToMsg: (msgRef: string, convId?: string) => void;
}

type SubViewMode = 'diff' | 'activity';
type DiffScopeMode = 'cumulative' | 'step';
type DiffLayoutMode = 'unified' | 'split';

function splitDirAndBase(filePath: string): { dir: string; base: string } {
  const idx = filePath.lastIndexOf('/');
  if (idx === -1) return { dir: '', base: filePath };
  return { dir: filePath.slice(0, idx), base: filePath.slice(idx + 1) };
}

function getStatusBadgeMeta(status: FileChangeStatus, t: (k: I18nKey) => string): {
  letter: string;
  label: string;
  cls: string;
} {
  switch (status) {
    case 'created':
      return {
        letter: 'A',
        label: t('changesStatusCreated'),
        cls: 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 border-emerald-500/30',
      };
    case 'deleted':
      return {
        letter: 'D',
        label: t('changesStatusDeleted'),
        cls: 'bg-rose-500/15 text-rose-700 dark:text-rose-300 border-rose-500/30',
      };
    case 'created_then_deleted':
      return {
        letter: 'A→D',
        label: t('changesStatusCreatedThenDeleted'),
        cls: 'bg-amber-500/15 text-amber-700 dark:text-amber-300 border-amber-500/30',
      };
    case 'read_only':
      return {
        letter: 'R',
        label: t('changesStatusReadOnly'),
        cls: 'bg-slate-500/12 text-slate-600 dark:text-slate-300 border-slate-500/25',
      };
    default:
      return {
        letter: 'M',
        label: t('changesStatusModified'),
        cls: 'bg-blue-500/15 text-blue-700 dark:text-blue-300 border-blue-500/30',
      };
  }
}

function getOpBadgeMeta(op: FileOpKind): { label: string; cls: string } {
  switch (op) {
    case 'create':
      return {
        label: 'CREATE',
        cls: 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 border-emerald-500/30',
      };
    case 'write':
      return {
        label: 'WRITE',
        cls: 'bg-indigo-500/15 text-indigo-700 dark:text-indigo-300 border-indigo-500/30',
      };
    case 'edit':
      return {
        label: 'EDIT',
        cls: 'bg-blue-500/15 text-blue-700 dark:text-blue-300 border-blue-500/30',
      };
    case 'delete':
      return {
        label: 'DELETE',
        cls: 'bg-rose-500/15 text-rose-700 dark:text-rose-300 border-rose-500/30',
      };
    default:
      return {
        label: 'READ',
        cls: 'bg-sky-500/15 text-sky-700 dark:text-sky-300 border-sky-500/30',
      };
  }
}

export function ChangesView({
  changes,
  loading = false,
  focusPath,
  onFocusPathHandled,
  onJumpToMsg,
}: ChangesViewProps) {
  const { t, locale } = useI18n();

  const [subView, setSubView] = useState<SubViewMode>('diff');
  const [diffScope, setDiffScope] = useState<DiffScopeMode>('step');
  const [diffLayout, setDiffLayout] = useState<DiffLayoutMode>('unified');
  const [currentStepIdx, setCurrentStepIdx] = useState<number>(
    changes && changes.steps.length > 0 ? 1 : 0
  );
  const [playing, setPlaying] = useState(false);
  const [selectedPath, setSelectedPath] = useState<string | null>(null);
  const [showReadOnly, setShowReadOnly] = useState(false);
  const [fileFilter, setFileFilter] = useState('');
  const [isFullscreen, setIsFullscreen] = useState(false);
  const [showDiskDiff, setShowDiskDiff] = useState(false);
  const [expandedChunks, setExpandedChunks] = useState<Record<number, boolean>>({});
  const [expandAllContext, setExpandAllContext] = useState(false);
  const [copiedKey, setCopiedKey] = useState<'all' | 'file' | 'plain' | null>(null);

  const steps = changes?.steps ?? [];
  const files = changes?.files ?? [];
  const totalSteps = steps.length;

  // Reset state when trial changes (default to Step 1 in 'step' mode)
  useEffect(() => {
    setPlaying(false);
    setShowDiskDiff(false);
    setExpandedChunks({});
    setExpandAllContext(false);
    const hasSteps = Boolean(changes && changes.steps.length > 0);
    setCurrentStepIdx(hasSteps ? 1 : 0);
    if (changes && changes.steps.length > 0) {
      setSelectedPath(changes.steps[0].path);
    } else if (changes && changes.files.length > 0) {
      const firstMut = changes.files.find((f) => f.status !== 'read_only');
      setSelectedPath(firstMut ? firstMut.path : changes.files[0].path);
    } else {
      setSelectedPath(null);
    }
  }, [changes?.trial_id]); // eslint-disable-line react-hooks/exhaustive-deps

  // Handle external focusPath (e.g., clicked from RightSummaryPanel)
  useEffect(() => {
    if (!focusPath || !changes) return;
    const target = changes.files.find((f) => f.path === focusPath);
    if (target) {
      setSelectedPath(target.path);
      if (target.status === 'read_only') {
        setShowReadOnly(true);
      } else {
        setSubView('diff');
        const fileStepPositions = changes.steps
          .map((s, idx) => ({ path: s.path, pos: idx + 1 }))
          .filter((x) => x.path === target.path);
        if (fileStepPositions.length > 0) {
          setCurrentStepIdx(fileStepPositions[0].pos);
        }
      }
      setShowDiskDiff(false);
    }
    onFocusPathHandled?.();
  }, [focusPath, changes, onFocusPathHandled]);

  // Reset expanded chunk state whenever file/step/scope/diskDiff changes
  useEffect(() => {
    setExpandedChunks({});
  }, [selectedPath, currentStepIdx, diffScope, showDiskDiff]);

  // Auto-playback timer (900ms per step)
  useEffect(() => {
    if (!playing || totalSteps === 0) return;
    const timer = window.setInterval(() => {
      setCurrentStepIdx((prev) => {
        if (prev >= totalSteps) {
          setPlaying(false);
          return totalSteps;
        }
        const next = prev + 1;
        const step = steps[next - 1];
        if (step) setSelectedPath(step.path);
        if (next >= totalSteps) {
          setPlaying(false);
        }
        return next;
      });
    }, 900);
    return () => window.clearInterval(timer);
  }, [playing, totalSteps, steps]);

  // Esc closes fullscreen PR review modal cleanly
  useEffect(() => {
    if (!isFullscreen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        setIsFullscreen(false);
      }
    };
    window.addEventListener('keydown', onKeyDown, true);
    return () => window.removeEventListener('keydown', onKeyDown, true);
  }, [isFullscreen]);

  const currentStep: ChangeStep | null = useMemo(() => {
    if (totalSteps === 0 || currentStepIdx <= 0) return null;
    return steps[currentStepIdx - 1] ?? null;
  }, [steps, totalSteps, currentStepIdx]);

  // Map raw ChangeStep.step_index -> 1-based slider position (works for both 0-based and 1-based backend indices)
  const stepIndexToPos = useMemo(() => {
    const map = new Map<number, number>();
    steps.forEach((s, i) => {
      map.set(s.step_index, i + 1);
    });
    return map;
  }, [steps]);

  const jumpToStep = useCallback(
    (stepPos: number, followFile = true) => {
      if (totalSteps === 0) return;
      const clamped = Math.max(1, Math.min(totalSteps, stepPos));
      setCurrentStepIdx(clamped);
      setShowDiskDiff(false);
      if (followFile) {
        const targetStep = steps[clamped - 1];
        if (targetStep) setSelectedPath(targetStep.path);
      }
    },
    [steps, totalSteps]
  );

  const handleTogglePlay = useCallback(() => {
    if (totalSteps === 0) return;
    if (playing) {
      setPlaying(false);
      return;
    }
    if (currentStepIdx >= totalSteps) {
      const first = steps[0];
      setCurrentStepIdx(1);
      if (first) setSelectedPath(first.path);
      setShowDiskDiff(false);
    }
    setPlaying(true);
  }, [playing, totalSteps, currentStepIdx, steps]);

  // Map file path -> its ChangeSteps with 1-based slider positions
  const stepsByFile = useMemo(() => {
    const map = new Map<string, Array<{ step: ChangeStep; pos: number }>>();
    steps.forEach((s, idx) => {
      const entry = { step: s, pos: idx + 1 };
      const arr = map.get(s.path);
      if (arr) arr.push(entry);
      else map.set(s.path, [entry]);
    });
    return map;
  }, [steps]);

  // Per-file state at currentStepIdx (for left file tree highlighting & dimming)
  const fileStateAtStep = useMemo(() => {
    const map = new Map<
      string,
      {
        touched: boolean;
        future: boolean;
        isCurrentStep: boolean;
        latestStep: ChangeStep | null;
        firstPos: number | null;
        additions: number;
        deletions: number;
      }
    >();
    for (const f of files) {
      const fSteps = stepsByFile.get(f.path) ?? [];
      const firstPos = fSteps[0]?.pos ?? null;
      let latestStep: ChangeStep | null = null;
      for (const item of fSteps) {
        if (item.pos <= currentStepIdx) latestStep = item.step;
      }
      const isReadOnly = f.status === 'read_only';
      const touched = isReadOnly || latestStep !== null;
      const future = !isReadOnly && latestStep === null && fSteps.length > 0;
      const isCurrentStep = currentStep?.path === f.path;
      const additions =
        diffScope === 'cumulative' && subView === 'diff'
          ? latestStep
            ? latestStep.cum_additions
            : 0
          : f.additions;
      const deletions =
        diffScope === 'cumulative' && subView === 'diff'
          ? latestStep
            ? latestStep.cum_deletions
            : 0
          : f.deletions;
      map.set(f.path, {
        touched,
        future,
        isCurrentStep,
        latestStep,
        firstPos,
        additions,
        deletions,
      });
    }
    return map;
  }, [files, stepsByFile, currentStepIdx, currentStep, diffScope, subView]);

  // Filtered & directory-grouped files for Left File Tree
  const effectiveShowReadOnly =
    subView === 'activity' || showReadOnly || (changes?.mutated_files ?? 0) === 0;
  const visibleFiles = useMemo(() => {
    const q = fileFilter.trim().toLowerCase();
    return files.filter((f) => {
      if (!effectiveShowReadOnly && f.status === 'read_only') return false;
      if (q && !f.path.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [files, effectiveShowReadOnly, fileFilter]);

  const groupedFiles = useMemo(() => {
    const groups = new Map<string, FileChangeSummary[]>();
    for (const f of visibleFiles) {
      const { dir } = splitDirAndBase(f.path);
      const key = dir || '.';
      const list = groups.get(key);
      if (list) list.push(f);
      else groups.set(key, [f]);
    }
    return Array.from(groups.entries()).sort(([a], [b]) => a.localeCompare(b));
  }, [visibleFiles]);

  const selectedFile: FileChangeSummary | null = useMemo(() => {
    if (!selectedPath) return visibleFiles[0] ?? files[0] ?? null;
    return files.find((f) => f.path === selectedPath) ?? visibleFiles[0] ?? files[0] ?? null;
  }, [files, visibleFiles, selectedPath]);

  const selectedFileSteps = useMemo(
    () => (selectedFile ? stepsByFile.get(selectedFile.path) ?? [] : []),
    [selectedFile, stepsByFile]
  );

  // Compute active diff payload for selectedFile
  const activeDiff = useMemo(() => {
    if (!selectedFile) return null;

    // Special mode: Diverged Disk Final Diff
    if (
      showDiskDiff &&
      selectedFile.verified_status === 'diverged' &&
      selectedFile.verified_disk_content !== undefined
    ) {
      const before = selectedFile.final_content;
      const after = selectedFile.verified_disk_content;
      const diffLines = computeMyersDiff(before, after);
      const chunks = collapseDiffContext(diffLines, 3);
      let adds = 0;
      let dels = 0;
      for (const l of diffLines) {
        if (l.type === 'insert') adds++;
        else if (l.type === 'delete') dels++;
      }
      return {
        kind: 'disk_diff' as const,
        before,
        after,
        chunks,
        diffLines,
        additions: adds,
        deletions: dels,
        patch: buildUnifiedPatch(selectedFile.path, before, after, 'edit'),
        step: null as ChangeStep | null,
        msgRef: selectedFile.last_msg_ref,
        convId: selectedFile.events[selectedFile.events.length - 1]?.conv_id,
      };
    }

    // Read-only file preview
    if (selectedFile.status === 'read_only') {
      return {
        kind: 'read_only' as const,
        before: selectedFile.initial_content,
        after: selectedFile.initial_content,
        chunks: [] as DiffHunkChunk[],
        diffLines: [],
        additions: 0,
        deletions: 0,
        patch: '',
        step: null as ChangeStep | null,
        msgRef: selectedFile.first_msg_ref,
        convId: selectedFile.events[0]?.conv_id,
      };
    }

    // Mutated file
    let targetStep: ChangeStep | null = null;
    if (diffScope === 'step') {
      if (currentStep && currentStep.path === selectedFile.path) {
        targetStep = currentStep;
      } else {
        // Latest step for this file up to currentStepIdx, or future state
        for (const item of selectedFileSteps) {
          if (item.pos <= currentStepIdx) targetStep = item.step;
        }
        if (!targetStep && selectedFileSteps.length > 0) {
          return {
            kind: 'future' as const,
            firstPos: selectedFileSteps[0].pos,
            before: '',
            after: '',
            chunks: [] as DiffHunkChunk[],
            diffLines: [],
            additions: 0,
            deletions: 0,
            patch: '',
            step: null as ChangeStep | null,
            msgRef: selectedFileSteps[0].step.msg_ref,
            convId: selectedFileSteps[0].step.conv_id,
          };
        }
      }
    } else {
      // Cumulative mode
      for (const item of selectedFileSteps) {
        if (item.pos <= currentStepIdx) targetStep = item.step;
      }
      if (!targetStep && selectedFileSteps.length > 0) {
        return {
          kind: 'future' as const,
          firstPos: selectedFileSteps[0].pos,
          before: '',
          after: '',
          chunks: [] as DiffHunkChunk[],
          diffLines: [],
          additions: 0,
          deletions: 0,
          patch: '',
          step: null as ChangeStep | null,
          msgRef: selectedFileSteps[0].step.msg_ref,
          convId: selectedFileSteps[0].step.conv_id,
        };
      }
    }

    if (targetStep) {
      const before = diffScope === 'step' ? targetStep.step_before : targetStep.cum_before;
      const after = diffScope === 'step' ? targetStep.step_after : targetStep.cum_after;
      const diffLines = computeMyersDiff(before, after);
      const chunks = collapseDiffContext(diffLines, 3);
      const additions =
        diffScope === 'step' ? targetStep.step_additions : targetStep.cum_additions;
      const deletions =
        diffScope === 'step' ? targetStep.step_deletions : targetStep.cum_deletions;
      const patch =
        (diffScope === 'step' ? targetStep.step_patch : targetStep.cum_patch) ||
        buildUnifiedPatch(selectedFile.path, before, after, targetStep.op);
      return {
        kind: 'diff' as const,
        before,
        after,
        chunks,
        diffLines,
        additions,
        deletions,
        patch,
        step: targetStep,
        msgRef: targetStep.msg_ref,
        convId: targetStep.conv_id,
      };
    }

    // Fallback: use file summary initial -> final
    const diffLines = computeMyersDiff(selectedFile.initial_content, selectedFile.final_content);
    const chunks = collapseDiffContext(diffLines, 3);
    const patch =
      selectedFile.final_patch ||
      buildUnifiedPatch(
        selectedFile.path,
        selectedFile.initial_content,
        selectedFile.final_content,
        selectedFile.status === 'created'
          ? 'create'
          : selectedFile.status === 'deleted'
            ? 'delete'
            : 'edit'
      );
    return {
      kind: 'diff' as const,
      before: selectedFile.initial_content,
      after: selectedFile.final_content,
      chunks,
      diffLines,
      additions: selectedFile.additions,
      deletions: selectedFile.deletions,
      patch,
      step: null as ChangeStep | null,
      msgRef: selectedFile.last_msg_ref,
      convId: selectedFile.events[selectedFile.events.length - 1]?.conv_id,
    };
  }, [selectedFile, selectedFileSteps, diffScope, currentStep, currentStepIdx, showDiskDiff]);

  // Copy helpers
  const triggerCopy = useCallback((text: string, key: 'all' | 'file' | 'plain') => {
    if (!text) return;
    navigator.clipboard?.writeText(text).catch(() => {});
    setCopiedKey(key);
    window.setTimeout(() => {
      setCopiedKey((cur) => (cur === key ? null : cur));
    }, 1500);
  }, []);

  const handleCopyAllPatch = useCallback(() => {
    if (!changes) return;
    if (diffScope === 'step' && currentStep) {
      const p =
        currentStep.step_patch ||
        buildUnifiedPatch(
          currentStep.path,
          currentStep.step_before,
          currentStep.step_after,
          currentStep.op
        );
      triggerCopy(p, 'all');
      return;
    }
    if (currentStepIdx >= totalSteps && changes.full_patch) {
      triggerCopy(changes.full_patch, 'all');
      return;
    }
    const patches: string[] = [];
    for (const f of files) {
      if (f.status === 'read_only') continue;
      const st = fileStateAtStep.get(f.path);
      if (!st?.latestStep) continue;
      const p =
        st.latestStep.cum_patch ||
        buildUnifiedPatch(
          f.path,
          st.latestStep.cum_before,
          st.latestStep.cum_after,
          st.latestStep.op
        );
      if (p) patches.push(p);
    }
    triggerCopy(patches.join('\n'), 'all');
  }, [changes, diffScope, currentStep, currentStepIdx, totalSteps, files, fileStateAtStep, triggerCopy]);

  const handleSelectFile = useCallback(
    (file: FileChangeSummary) => {
      setSelectedPath(file.path);
      setShowDiskDiff(false);
      if (diffScope === 'step' && file.status !== 'read_only') {
        const fSteps = stepsByFile.get(file.path) ?? [];
        if (fSteps.length > 0 && currentStep?.path !== file.path) {
          // Jump to the latest step <= currentStepIdx for this file, or its last step
          let matchPos: number | null = null;
          for (const item of fSteps) {
            if (item.pos <= currentStepIdx) matchPos = item.pos;
          }
          const targetPos = matchPos ?? fSteps[fSteps.length - 1].pos;
          setCurrentStepIdx(targetPos);
        }
      }
    },
    [diffScope, stepsByFile, currentStep, currentStepIdx]
  );

  if (loading && !changes) {
    return (
      <div className="h-full flex items-center justify-center p-8 text-[12.5px] text-[var(--pt-text-muted)]">
        {t('loading')}
      </div>
    );
  }

  if (!changes || (changes.files.length === 0 && changes.steps.length === 0)) {
    return (
      <div className="h-full flex items-center justify-center p-8">
        <div className="surface-card px-8 py-7 text-center max-w-md space-y-2">
          <div className="w-10 h-10 rounded-xl bg-slate-500/10 text-[var(--pt-text-muted)] mx-auto flex items-center justify-center">
            <FileDiff className="w-5 h-5" />
          </div>
          <div className="text-[13.5px] font-semibold text-[var(--pt-text)]">
            {t('changesNoChanges')}
          </div>
        </div>
      </div>
    );
  }

  const renderWorkspace = (fullscreenMode: boolean) => (
    <div
      className={`flex flex-col min-h-0 bg-[var(--pt-surface)] ${
        fullscreenMode
          ? 'h-full rounded-xl border border-[var(--pt-border-strong)] shadow-2xl overflow-hidden'
          : 'h-full overflow-hidden'
      }`}
    >
      {/* Compact Single-Line Time-Travel & View Toolbar */}
      <div className="shrink-0 border-b border-[var(--pt-border)] bg-[var(--pt-surface)] px-2.5 py-1.5 flex items-center justify-between gap-2 overflow-x-auto">
        <div className="flex items-center gap-2 shrink-0">
          {/* Sub-View Toggle: Diff | Activity */}
          <div className="inline-flex rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] p-0.5">
            <button
              type="button"
              onClick={() => setSubView('diff')}
              className={`inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11px] font-semibold transition cursor-pointer ${
                subView === 'diff'
                  ? 'bg-blue-600 text-white'
                  : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
              }`}
            >
              <FileDiff className="w-3 h-3" />
              {locale === 'zh' ? 'Diff' : 'Diff'}
              {changes.mutated_files > 0 && (
                <span
                  className={`font-mono text-[10px] tabular-nums ${
                    subView === 'diff' ? 'text-white/85' : 'text-[var(--pt-text-muted)]'
                  }`}
                >
                  {changes.mutated_files}
                </span>
              )}
            </button>
            <button
              type="button"
              onClick={() => setSubView('activity')}
              className={`inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11px] font-semibold transition cursor-pointer ${
                subView === 'activity'
                  ? 'bg-blue-600 text-white'
                  : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
              }`}
            >
              <Activity className="w-3 h-3" />
              {locale === 'zh' ? '活动' : 'Log'}
              <span
                className={`font-mono text-[10px] tabular-nums ${
                  subView === 'activity' ? 'text-white/85' : 'text-[var(--pt-text-muted)]'
                }`}
              >
                {changes.files.length}
              </span>
            </button>
          </div>

          {/* Scope Toggle: Step (default) | Cumulative */}
          {subView === 'diff' && totalSteps > 0 && (
            <div className="inline-flex rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] p-0.5">
              <button
                type="button"
                onClick={() => {
                  setDiffScope('step');
                  setShowDiskDiff(false);
                }}
                className={`inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11px] font-medium transition cursor-pointer ${
                  diffScope === 'step'
                    ? 'bg-[var(--pt-surface)] text-[var(--pt-text)] shadow-2xs border border-[var(--pt-border)]'
                    : 'text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
                }`}
              >
                <GitCommitHorizontal className="w-3 h-3" />
                {t('changesModeStep')}
              </button>
              <button
                type="button"
                onClick={() => {
                  setDiffScope('cumulative');
                  setShowDiskDiff(false);
                }}
                className={`inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11px] font-medium transition cursor-pointer ${
                  diffScope === 'cumulative'
                    ? 'bg-[var(--pt-surface)] text-[var(--pt-text)] shadow-2xs border border-[var(--pt-border)]'
                    : 'text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
                }`}
              >
                <History className="w-3 h-3" />
                {t('changesModeCumulative')}
              </button>
            </div>
          )}

          {/* Inline Stepper + Slider */}
          {totalSteps > 0 && (
            <div className="flex items-center gap-1.5 pl-1 border-l border-[var(--pt-border)]">
              <div className="inline-flex items-center rounded border border-[var(--pt-border)] bg-[var(--pt-surface-2)] overflow-hidden">
                <button
                  type="button"
                  onClick={() => {
                    setPlaying(false);
                    jumpToStep(currentStepIdx - 1);
                  }}
                  disabled={currentStepIdx <= 1}
                  title={t('changesPrevStep')}
                  className="p-1 text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] hover:bg-[var(--pt-surface)] disabled:opacity-35 disabled:cursor-not-allowed cursor-pointer"
                >
                  <ChevronLeft className="w-3.5 h-3.5" />
                </button>
                <button
                  type="button"
                  onClick={handleTogglePlay}
                  title={playing ? t('changesPause') : t('changesPlay')}
                  className={`px-1.5 py-1 border-x border-[var(--pt-border)] transition cursor-pointer ${
                    playing
                      ? 'bg-blue-600 text-white'
                      : 'text-[var(--pt-text)] hover:bg-[var(--pt-surface)]'
                  }`}
                >
                  {playing ? <Pause className="w-3 h-3" /> : <Play className="w-3 h-3" />}
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setPlaying(false);
                    jumpToStep(currentStepIdx + 1);
                  }}
                  disabled={currentStepIdx >= totalSteps}
                  title={t('changesNextStep')}
                  className="p-1 text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] hover:bg-[var(--pt-surface)] disabled:opacity-35 disabled:cursor-not-allowed cursor-pointer"
                >
                  <ChevronRight className="w-3.5 h-3.5" />
                </button>
              </div>
              <input
                type="range"
                min={1}
                max={totalSteps}
                step={1}
                value={Math.max(1, Math.min(totalSteps, currentStepIdx))}
                onChange={(e) => {
                  setPlaying(false);
                  jumpToStep(Number(e.target.value));
                }}
                className="w-24 sm:w-32 accent-blue-600 cursor-pointer h-1.5"
                aria-label="Time-travel step slider"
              />
              <span className="font-mono text-[11px] font-semibold text-[var(--pt-text)] tabular-nums">
                {currentStepIdx}/{totalSteps}
              </span>
              {currentStep && (
                <span
                  className={`px-1 py-0 rounded border font-mono text-[9.5px] font-bold uppercase ${
                    getOpBadgeMeta(currentStep.op).cls
                  }`}
                >
                  {currentStep.op}
                </span>
              )}
            </div>
          )}
        </div>

        {/* Right Controls: Unified/Split, Copy All Patch, Fullscreen */}
        <div className="flex items-center gap-1.5 shrink-0">
          {subView === 'diff' && (
            <div className="inline-flex rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] p-0.5">
              <button
                type="button"
                onClick={() => setDiffLayout('unified')}
                title={t('unifiedDiff')}
                className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10.5px] font-medium transition cursor-pointer ${
                  diffLayout === 'unified'
                    ? 'bg-blue-600 text-white'
                    : 'text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
                }`}
              >
                <AlignJustify className="w-3 h-3" />
                <span className="hidden sm:inline">{t('unifiedDiff')}</span>
              </button>
              <button
                type="button"
                onClick={() => setDiffLayout('split')}
                title={t('splitDiff')}
                className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10.5px] font-medium transition cursor-pointer ${
                  diffLayout === 'split'
                    ? 'bg-blue-600 text-white'
                    : 'text-[var(--pt-text-muted)] hover:text-[var(--pt-text)]'
                }`}
              >
                <SplitSquareHorizontal className="w-3 h-3" />
                <span className="hidden sm:inline">{t('splitDiff')}</span>
              </button>
            </div>
          )}

          {changes.mutated_files > 0 && (
            <button
              type="button"
              onClick={handleCopyAllPatch}
              title={t('changesCopyAllPatch')}
              className="inline-flex items-center gap-1 px-2 py-1 rounded border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:bg-[var(--pt-surface-3)] text-[11px] font-medium text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] transition cursor-pointer"
            >
              {copiedKey === 'all' ? (
                <Check className="w-3 h-3 text-emerald-500" />
              ) : (
                <Copy className="w-3 h-3" />
              )}
              <span className="hidden md:inline">
                {copiedKey === 'all' ? t('copied') : locale === 'zh' ? '全部补丁' : 'All Patch'}
              </span>
            </button>
          )}

          <button
            type="button"
            onClick={() => setIsFullscreen((v) => !v)}
            title={fullscreenMode ? `${t('changesExitFullscreen')} (Esc)` : t('changesFullscreen')}
            className={`inline-flex items-center gap-1 px-2 py-1 rounded border text-[11px] font-semibold transition cursor-pointer ${
              fullscreenMode
                ? 'border-rose-500/30 bg-rose-500/10 text-rose-700 dark:text-rose-300 hover:bg-rose-500/15'
                : 'border-blue-500/30 bg-blue-500/10 text-blue-700 dark:text-blue-300 hover:bg-blue-500/15'
            }`}
          >
            {fullscreenMode ? <Minimize2 className="w-3 h-3" /> : <Maximize2 className="w-3 h-3" />}
            <span className="hidden sm:inline">
              {fullscreenMode ? t('changesExitFullscreen') : locale === 'zh' ? '全屏' : 'Full'}
            </span>
          </button>
        </div>
      </div>

      {/* 2-Pane GitHub PR Review Body */}
      <div className="flex-1 flex min-h-0 overflow-hidden">
        {/* Compact Left File Tree Pane */}
        <aside className="w-[205px] xl:w-[225px] shrink-0 border-r border-[var(--pt-border)] bg-[var(--pt-surface-2)]/60 flex flex-col min-h-0">
          {/* File Tree Filter + Read-only Toggle */}
          <div className="p-2 border-b border-[var(--pt-border)] space-y-1.5 shrink-0">
            <div className="relative">
              <Search className="w-3.5 h-3.5 text-[var(--pt-text-muted)] absolute left-2 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                type="text"
                value={fileFilter}
                onChange={(e) => setFileFilter(e.target.value)}
                placeholder={t('changesFilterFiles')}
                className="w-full pl-7 pr-6 py-1 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface)] text-[11.5px] text-[var(--pt-text)] placeholder:text-[var(--pt-text-muted)] focus:outline-none focus:border-blue-500"
              />
              {fileFilter && (
                <button
                  type="button"
                  onClick={() => setFileFilter('')}
                  className="absolute right-1.5 top-1/2 -translate-y-1/2 text-[var(--pt-text-muted)] hover:text-[var(--pt-text)] cursor-pointer"
                >
                  <X className="w-3 h-3" />
                </button>
              )}
            </div>

            {subView === 'diff' && changes.read_only_files > 0 && (
              <label className="flex items-center justify-between gap-2 px-1 py-0.5 text-[11px] text-[var(--pt-text-secondary)] cursor-pointer select-none">
                <span className="inline-flex items-center gap-1.5">
                  <input
                    type="checkbox"
                    checked={showReadOnly}
                    onChange={(e) => setShowReadOnly(e.target.checked)}
                    className="rounded accent-blue-600 cursor-pointer"
                  />
                  <span>{t('changesShowReadOnly')}</span>
                </span>
                <span className="font-mono text-[10px] px-1.5 py-0 rounded bg-[var(--pt-surface-3)] text-[var(--pt-text-muted)] tabular-nums">
                  {changes.read_only_files}
                </span>
              </label>
            )}
          </div>

          {/* Directory-Grouped File List */}
          <div className="flex-1 overflow-y-auto p-2 space-y-2.5">
            {groupedFiles.length === 0 ? (
              <div className="py-6 text-center text-[11.5px] text-[var(--pt-text-muted)]">
                {t('changesNoFilesMatch')}
              </div>
            ) : (
              groupedFiles.map(([dir, dirFiles]) => (
                <div key={dir} className="space-y-1">
                  <div className="px-1.5 flex items-center gap-1.5 text-[10.5px] font-mono text-[var(--pt-text-muted)]">
                    <FolderOpen className="w-3 h-3 shrink-0 opacity-75" />
                    <span className="truncate" title={dir}>
                      {dir === '.' ? '(root)' : dir}
                    </span>
                  </div>
                  <div className="space-y-0.5">
                    {dirFiles.map((file) => {
                      const { base } = splitDirAndBase(file.path);
                      const statusMeta = getStatusBadgeMeta(file.status, t);
                      const isSelected = selectedFile?.path === file.path;
                      const st = fileStateAtStep.get(file.path);
                      const isFuture =
                        subView === 'diff' && diffScope === 'cumulative' && Boolean(st?.future);
                      const isStepActive =
                        subView === 'diff' && Boolean(st?.isCurrentStep) && totalSteps > 0;

                      return (
                        <button
                          key={file.path}
                          type="button"
                          onClick={() => handleSelectFile(file)}
                          title={file.path}
                          className={`w-full text-left px-2 py-1.5 rounded-md border transition cursor-pointer ${
                            isSelected
                              ? 'border-blue-500/70 bg-[var(--pt-accent-soft)] shadow-2xs'
                              : isStepActive
                                ? 'border-blue-400/50 bg-blue-500/6 hover:bg-blue-500/10'
                                : 'border-transparent hover:border-[var(--pt-border)] hover:bg-[var(--pt-surface)]'
                          } ${isFuture ? 'opacity-45 hover:opacity-80' : ''}`}
                        >
                          {/* Compact Inline Status Indicators */}
                          <div className="flex items-center justify-between gap-1">
                            <div className="flex items-center gap-1 min-w-0">
                              <span
                                className={`px-1 py-0 rounded border font-mono text-[9px] font-bold shrink-0 ${statusMeta.cls}`}
                                title={statusMeta.label}
                              >
                                {statusMeta.letter}
                              </span>
                              <span className="font-mono text-[11px] font-medium text-[var(--pt-text)] truncate">
                                {base}
                              </span>
                              {file.verified_status === 'verified' && (
                                <span title={t('changesBadgeVerified')} className="shrink-0 text-emerald-500">
                                  <CheckCircle2 className="w-3 h-3" />
                                </span>
                              )}
                              {file.verified_status === 'diverged' && (
                                <span title={t('changesBadgeDiverged')} className="shrink-0 text-amber-500">
                                  <AlertTriangle className="w-3 h-3" />
                                </span>
                              )}
                            </div>

                            {file.status !== 'read_only' ? (
                              <span className="font-mono text-[10px] tabular-nums shrink-0 flex items-center gap-1">
                                {isStepActive && (
                                  <span className="px-1 py-0 rounded bg-blue-600 text-white text-[9px] font-semibold">
                                    #{currentStepIdx}
                                  </span>
                                )}
                                {(st?.additions ?? file.additions) > 0 && (
                                  <span className="text-emerald-600 dark:text-emerald-400 font-semibold">
                                    +{st?.additions ?? file.additions}
                                  </span>
                                )}
                                {(st?.deletions ?? file.deletions) > 0 && (
                                  <span className="text-rose-600 dark:text-rose-400 font-semibold">
                                    -{st?.deletions ?? file.deletions}
                                  </span>
                                )}
                              </span>
                            ) : (
                              <span className="font-mono text-[10px] text-[var(--pt-text-muted)] tabular-nums shrink-0">
                                {file.read_count}R
                              </span>
                            )}
                          </div>
                        </button>
                      );
                    })}
                  </div>
                </div>
              ))
            )}
          </div>
        </aside>

        {/* Right Diff / Activity Canvas */}
        <section className="flex-1 min-w-0 min-h-0 flex flex-col overflow-hidden bg-[var(--pt-bg)]/40">
          {!selectedFile ? (
            <div className="flex-1 flex items-center justify-center text-[12.5px] text-[var(--pt-text-muted)]">
              {t('changesNoFilesMatch')}
            </div>
          ) : subView === 'activity' ? (
            /* FILE ACTIVITY TIMELINE MODE */
            <div className="flex-1 flex flex-col min-h-0 overflow-hidden">
              <div className="shrink-0 px-4 py-2.5 bg-[var(--pt-surface)] border-b border-[var(--pt-border)] flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2 min-w-0">
                  <FileText className="w-4 h-4 text-blue-600 dark:text-blue-400 shrink-0" />
                  <span className="font-mono text-[12.5px] font-semibold text-[var(--pt-text)] truncate">
                    {selectedFile.path}
                  </span>
                  <StatusPill status={selectedFile.status} />
                  <FileMetaPills file={selectedFile} />
                </div>
                <div className="flex items-center gap-2 font-mono text-[11px] text-[var(--pt-text-muted)] tabular-nums">
                  <span>
                    {selectedFile.read_count} {t('changesReadsCount')}
                  </span>
                  <span>·</span>
                  <span>
                    {selectedFile.edit_count} {t('changesEditsCount')}
                  </span>
                </div>
              </div>

              <div className="flex-1 overflow-y-auto p-4 space-y-2.5">
                {selectedFile.events.map((ev, idx) => {
                  const opMeta = getOpBadgeMeta(ev.op);
                  return (
                    <div
                      key={`${ev.msg_ref}-${ev.op}-${idx}`}
                      className="surface-card p-3 flex flex-wrap items-start justify-between gap-3"
                    >
                      <div className="space-y-1 min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span className="font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums">
                            #{idx + 1}
                          </span>
                          <span
                            className={`px-1.5 py-0 rounded border font-mono text-[10px] font-bold ${opMeta.cls}`}
                          >
                            {opMeta.label}
                          </span>
                          <span className="px-1.5 py-0 rounded bg-[var(--pt-surface-2)] border border-[var(--pt-border)] font-mono text-[10.5px] font-medium text-[var(--pt-text)]">
                            {ev.tool_name}
                          </span>
                          {ev.conv_id !== 'main' && (
                            <span className="px-1.5 py-0 rounded bg-indigo-500/12 text-indigo-700 dark:text-indigo-300 font-mono text-[10px]">
                              {ev.conv_id}
                            </span>
                          )}
                          {ev.turn !== undefined && (
                            <span className="font-mono text-[10.5px] text-[var(--pt-text-muted)] tabular-nums">
                              Turn {ev.turn}
                            </span>
                          )}
                          <span className="px-1.5 py-0 rounded bg-slate-500/10 text-[var(--pt-text-muted)] text-[10px]">
                            {ev.provenance}
                          </span>
                          {(ev.additions || ev.deletions) ? (
                            <span className="font-mono text-[10.5px] tabular-nums flex items-center gap-1">
                              {ev.additions ? (
                                <span className="text-emerald-600 dark:text-emerald-400 font-semibold">
                                  +{ev.additions}
                                </span>
                              ) : null}
                              {ev.deletions ? (
                                <span className="text-rose-600 dark:text-rose-400 font-semibold">
                                  -{ev.deletions}
                                </span>
                              ) : null}
                            </span>
                          ) : null}
                        </div>
                        <div className="text-[12px] text-[var(--pt-text-secondary)]">
                          {ev.summary}
                        </div>
                      </div>

                      <div className="flex items-center gap-1.5 shrink-0">
                        <button
                          type="button"
                          onClick={() => {
                            if (fullscreenMode) setIsFullscreen(false);
                            onJumpToMsg(ev.msg_ref, ev.conv_id);
                          }}
                          className="inline-flex items-center gap-1 px-2 py-1 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:border-blue-500/40 text-blue-600 dark:text-blue-400 font-mono text-[11px] transition cursor-pointer"
                        >
                          <span>
                            → {t('changesJumpToMsg')} {ev.msg_ref}
                          </span>
                        </button>
                        {ev.step_index !== undefined && (
                          <button
                            type="button"
                            onClick={() => {
                              const pos = stepIndexToPos.get(ev.step_index!) ?? ev.step_index!;
                              setSubView('diff');
                              setDiffScope('step');
                              setSelectedPath(selectedFile.path);
                              setCurrentStepIdx(Math.max(1, Math.min(totalSteps, pos)));
                              setShowDiskDiff(false);
                            }}
                            className="inline-flex items-center gap-1 px-2 py-1 rounded-md bg-blue-600 hover:bg-blue-700 text-white text-[11px] font-semibold transition cursor-pointer"
                          >
                            <FileDiff className="w-3 h-3" />
                            <span>
                              {t('changesJumpToStepDiff')} (#{stepIndexToPos.get(ev.step_index) ?? ev.step_index})
                            </span>
                          </button>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          ) : (
            /* PR DIFF REVIEW CANVAS MODE */
            <div className="flex-1 flex flex-col min-h-0 overflow-hidden">
              {/* Slim Single-Line File Header Bar */}
              <div className="shrink-0 px-3 py-1.5 bg-[var(--pt-surface)] border-b border-[var(--pt-border)] flex items-center justify-between gap-2 overflow-x-auto">
                <div className="flex items-center gap-1.5 min-w-0 shrink">
                  {selectedFile.status === 'created' ? (
                    <FilePlus2 className="w-3.5 h-3.5 text-emerald-500 shrink-0" />
                  ) : selectedFile.status === 'deleted' ? (
                    <FileMinus2 className="w-3.5 h-3.5 text-rose-500 shrink-0" />
                  ) : selectedFile.status === 'read_only' ? (
                    <Eye className="w-3.5 h-3.5 text-slate-500 shrink-0" />
                  ) : (
                    <FileCode2 className="w-3.5 h-3.5 text-blue-600 dark:text-blue-400 shrink-0" />
                  )}
                  <span
                    className="font-mono text-[12px] font-semibold text-[var(--pt-text)] truncate"
                    title={selectedFile.path}
                  >
                    {selectedFile.path}
                  </span>
                  {activeDiff && (activeDiff.kind === 'diff' || activeDiff.kind === 'disk_diff') && (
                    <span className="font-mono text-[10.5px] tabular-nums inline-flex items-center gap-1 shrink-0">
                      <span className="text-emerald-600 dark:text-emerald-400 font-semibold">
                        +{activeDiff.additions}
                      </span>
                      <span className="text-rose-600 dark:text-rose-400 font-semibold">
                        -{activeDiff.deletions}
                      </span>
                    </span>
                  )}
                  <FileMetaPills file={selectedFile} />

                  {/* Inline Compact Per-File Step Chips (only when edited >1 time) */}
                  {selectedFileSteps.length > 1 && (
                    <div className="inline-flex items-center gap-1 pl-1.5 ml-0.5 border-l border-[var(--pt-border)] shrink-0">
                      {selectedFileSteps.map(({ step: s, pos }) => {
                        const active = pos === currentStepIdx;
                        return (
                          <button
                            key={pos}
                            type="button"
                            onClick={() => {
                              setPlaying(false);
                              setShowDiskDiff(false);
                              setCurrentStepIdx(pos);
                            }}
                            title={`#${pos} ${s.tool_name} (${s.msg_ref}): ${s.summary}`}
                            className={`px-1.5 py-0 rounded font-mono text-[10px] border transition cursor-pointer ${
                              active
                                ? 'bg-blue-600 text-white border-blue-600 font-semibold'
                                : 'bg-[var(--pt-surface-2)] text-[var(--pt-text-muted)] border-[var(--pt-border)] hover:text-[var(--pt-text)]'
                            }`}
                          >
                            #{pos}
                          </button>
                        );
                      })}
                    </div>
                  )}

                  {/* Compact Inline Disk Diff Toggle when Diverged */}
                  {selectedFile.verified_status === 'diverged' &&
                    selectedFile.verified_disk_content !== undefined && (
                      <button
                        type="button"
                        onClick={() => setShowDiskDiff((v) => !v)}
                        title={t('changesDivergedNotice')}
                        className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10.5px] font-semibold transition cursor-pointer shrink-0 ${
                          showDiskDiff
                            ? 'bg-amber-600 text-white'
                            : 'border border-amber-500/45 bg-amber-500/10 text-amber-800 dark:text-amber-200 hover:bg-amber-500/18'
                        }`}
                      >
                        <AlertTriangle className="w-3 h-3" />
                        <span>{showDiskDiff ? t('changesBackToReplayDiff') : t('changesViewDiskDiff')}</span>
                      </button>
                    )}
                </div>

                {/* Compact File Action Buttons */}
                <div className="flex items-center gap-1 shrink-0">
                  {activeDiff && (activeDiff.kind === 'diff' || activeDiff.kind === 'disk_diff') && (
                    <button
                      type="button"
                      onClick={() => setExpandAllContext((v) => !v)}
                      title={
                        expandAllContext
                          ? t('changesCollapseUnchanged')
                          : t('changesExpandAllUnchanged')
                      }
                      className="p-1 rounded border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:bg-[var(--pt-surface-3)] text-[var(--pt-text-secondary)] transition cursor-pointer"
                    >
                      {expandAllContext ? (
                        <FoldVertical className="w-3.5 h-3.5" />
                      ) : (
                        <UnfoldVertical className="w-3.5 h-3.5" />
                      )}
                    </button>
                  )}

                  {activeDiff?.msgRef && (
                    <button
                      type="button"
                      onClick={() => {
                        if (fullscreenMode) setIsFullscreen(false);
                        onJumpToMsg(activeDiff.msgRef, activeDiff.convId);
                      }}
                      title={`${t('changesJumpToMsg')} ${activeDiff.msgRef}`}
                      className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded border border-blue-500/30 bg-blue-500/8 hover:bg-blue-500/15 text-blue-600 dark:text-blue-400 font-mono text-[10.5px] font-medium transition cursor-pointer"
                    >
                      <span>{activeDiff.msgRef}</span>
                      <ArrowUpRight className="w-3 h-3" />
                    </button>
                  )}

                  {activeDiff && activeDiff.after && (
                    <button
                      type="button"
                      onClick={() => triggerCopy(activeDiff.after, 'plain')}
                      title={t('changesCopyPlainText')}
                      className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:bg-[var(--pt-surface-3)] text-[10.5px] text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] transition cursor-pointer"
                    >
                      {copiedKey === 'plain' ? (
                        <Check className="w-3 h-3 text-emerald-500" />
                      ) : (
                        <Copy className="w-3 h-3" />
                      )}
                      <span className="hidden lg:inline">
                        {copiedKey === 'plain' ? t('copied') : locale === 'zh' ? '纯文本' : 'Text'}
                      </span>
                    </button>
                  )}

                  {activeDiff && activeDiff.patch && (
                    <button
                      type="button"
                      onClick={() => triggerCopy(activeDiff.patch, 'file')}
                      title={t('changesCopyFilePatch')}
                      className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-[var(--pt-border)] bg-[var(--pt-surface-2)] hover:bg-[var(--pt-surface-3)] text-[10.5px] text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)] transition cursor-pointer"
                    >
                      {copiedKey === 'file' ? (
                        <Check className="w-3 h-3 text-emerald-500" />
                      ) : (
                        <FileDiff className="w-3 h-3" />
                      )}
                      <span className="hidden lg:inline">
                        {copiedKey === 'file' ? t('copied') : locale === 'zh' ? '补丁' : 'Patch'}
                      </span>
                    </button>
                  )}
                </div>
              </div>

              {/* Diff Body Scroll Container */}
              <div className="flex-1 overflow-auto bg-[var(--pt-surface)]">
                {!activeDiff ? null : activeDiff.kind === 'future' ? (
                  <div className="h-full flex flex-col items-center justify-center p-8 text-center space-y-3">
                    <div className="text-[13px] font-medium text-[var(--pt-text-secondary)]">
                      {t('changesNotYetModified').replace('{step}', String(currentStepIdx))}
                    </div>
                    <button
                      type="button"
                      onClick={() => jumpToStep(activeDiff.firstPos, false)}
                      className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-[12px] font-semibold transition cursor-pointer"
                    >
                      <span>
                        {t('changesJumpToFirstEdit')} (#{activeDiff.firstPos})
                      </span>
                    </button>
                  </div>
                ) : activeDiff.kind === 'read_only' ? (
                  <div className="flex flex-col">
                    <div className="px-3.5 py-1.5 bg-sky-500/8 border-b border-[var(--pt-border)] text-[11px] text-sky-800 dark:text-sky-200 flex items-center gap-1.5">
                      <Info className="w-3.5 h-3.5 shrink-0" />
                      <span>{t('changesReadOnlyPreview')}</span>
                    </div>
                    {activeDiff.after ? (
                      <div className="font-mono text-[11.5px] leading-[1.6] py-1">
                        {activeDiff.after.split('\n').map((line, i) => (
                          <div key={i} className="flex items-stretch hover:bg-[var(--pt-surface-2)]/70">
                            <span className="w-12 shrink-0 select-none text-right pr-3 text-[10.5px] text-[var(--pt-text-muted)] border-r border-[var(--pt-border)]/60 tabular-nums">
                              {i + 1}
                            </span>
                            <span className="whitespace-pre pl-3 pr-4 text-[var(--pt-text-secondary)]">
                              {line}
                            </span>
                          </div>
                        ))}
                      </div>
                    ) : (
                      <div className="p-8 text-center text-[12px] text-[var(--pt-text-muted)]">
                        {t('changesNoContentPreview')}
                      </div>
                    )}
                  </div>
                ) : activeDiff.step?.is_error ? (
                  <div className="p-6">
                    <div className="p-4 rounded-lg border border-rose-500/35 bg-rose-500/8 text-rose-800 dark:text-rose-200 space-y-1.5">
                      <div className="flex items-center gap-2 font-semibold text-[12.5px]">
                        <AlertTriangle className="w-4 h-4 text-rose-500" />
                        <span>{t('changesErrorStepNotice')}</span>
                      </div>
                      <div className="font-mono text-[11.5px] opacity-90">{activeDiff.step.summary}</div>
                    </div>
                  </div>
                ) : activeDiff.diffLines.length === 0 ? (
                  <div className="p-8 text-center text-[12.5px] text-[var(--pt-text-muted)]">
                    {t('changesNoDiffLines')}
                  </div>
                ) : (
                  <div className="min-w-full">
                    {activeDiff.kind === 'disk_diff' && (
                      <div className="px-3.5 py-1.5 bg-amber-500/12 border-b border-amber-500/25 text-[11px] font-semibold text-amber-800 dark:text-amber-200">
                        {t('changesDiskDiffHeader')}
                      </div>
                    )}
                    <DiffCodeCanvas
                      chunks={activeDiff.chunks}
                      layout={diffLayout}
                      expandedChunks={expandedChunks}
                      expandAll={expandAllContext}
                      onExpandChunk={(idx) =>
                        setExpandedChunks((prev) => ({ ...prev, [idx]: true }))
                      }
                    />
                  </div>
                )}
              </div>
            </div>
          )}
        </section>
      </div>
    </div>
  );

  if (isFullscreen) {
    return (
      <>
        <div
          className="fixed inset-0 z-40 bg-slate-950/60 backdrop-blur-[2px]"
          onClick={() => setIsFullscreen(false)}
        />
        <div className="fixed inset-4 z-50">{renderWorkspace(true)}</div>
      </>
    );
  }

  return renderWorkspace(false);
}

// --- Subcomponents ---

function StatusPill({ status }: { status: FileChangeStatus }) {
  const { t } = useI18n();
  const meta = getStatusBadgeMeta(status, t);
  return (
    <span
      className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded border text-[10px] font-semibold ${meta.cls}`}
    >
      <span className="font-mono font-bold">{meta.letter}</span>
      <span>{meta.label}</span>
    </span>
  );
}

function FileMetaPills({ file }: { file: FileChangeSummary }) {
  const { t } = useI18n();
  return (
    <>
      {file.verified_status === 'verified' && (
        <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-emerald-500/12 border border-emerald-500/25 text-emerald-700 dark:text-emerald-300 text-[10px] font-medium">
          <CheckCircle2 className="w-3 h-3" />
          {t('changesBadgeVerified')}
        </span>
      )}
      {file.verified_status === 'diverged' && (
        <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-amber-500/15 border border-amber-500/30 text-amber-700 dark:text-amber-300 text-[10px] font-medium">
          <AlertTriangle className="w-3 h-3" />
          {t('changesBadgeDiverged')}
        </span>
      )}
      {file.confidence === 'stale' && (
        <span className="px-1.5 py-0.5 rounded bg-amber-500/15 border border-amber-500/30 text-amber-700 dark:text-amber-300 text-[10px] font-medium">
          {t('changesBadgeStale')}
        </span>
      )}
      {file.provenance === 'inferred' && (
        <span className="px-1.5 py-0.5 rounded bg-slate-500/12 border border-slate-500/25 text-slate-600 dark:text-slate-300 text-[10px]">
          {t('changesBadgeInferred')}
        </span>
      )}
      {file.is_partial && (
        <span className="px-1.5 py-0.5 rounded bg-slate-500/12 border border-slate-500/25 text-slate-600 dark:text-slate-300 text-[10px]">
          {t('changesBadgePartial')}
        </span>
      )}
    </>
  );
}

function DiffCodeCanvas({
  chunks,
  layout,
  expandedChunks,
  expandAll,
  onExpandChunk,
}: {
  chunks: DiffHunkChunk[];
  layout: DiffLayoutMode;
  expandedChunks: Record<number, boolean>;
  expandAll: boolean;
  onExpandChunk: (idx: number) => void;
}) {
  const { t } = useI18n();

  return (
    <div className="font-mono text-[11.5px] leading-[1.6] min-w-max">
      {chunks.map((chunk, idx) => {
        if (chunk.kind === 'collapsed' && !expandAll && !expandedChunks[idx]) {
          return (
            <button
              key={idx}
              type="button"
              onClick={() => onExpandChunk(idx)}
              className="w-full py-1 px-4 text-left text-[11px] font-sans text-blue-600 dark:text-blue-400 bg-blue-500/6 hover:bg-blue-500/12 border-y border-[var(--pt-border)] transition cursor-pointer select-none flex items-center gap-2"
            >
              <UnfoldVertical className="w-3 h-3 shrink-0" />
              <span>
                ··· {chunk.lines.length} {t('changesUnchangedCount')} ···
              </span>
            </button>
          );
        }

        if (layout === 'unified') {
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
                  <span className="w-11 shrink-0 select-none text-right pr-2 text-[10px] text-[var(--pt-text-muted)] border-r border-[var(--pt-border)]/60 tabular-nums">
                    {line.oldLine ?? ''}
                  </span>
                  <span className="w-11 shrink-0 select-none text-right pr-2 text-[10px] text-[var(--pt-text-muted)] border-r border-[var(--pt-border)]/60 tabular-nums">
                    {line.newLine ?? ''}
                  </span>
                  <span
                    className={`w-6 shrink-0 select-none text-center font-bold ${
                      line.type === 'insert'
                        ? 'text-emerald-600 dark:text-emerald-400'
                        : line.type === 'delete'
                          ? 'text-rose-600 dark:text-rose-400'
                          : 'text-[var(--pt-text-muted)]'
                    }`}
                  >
                    {line.type === 'insert' ? '+' : line.type === 'delete' ? '-' : ' '}
                  </span>
                  <span className="whitespace-pre pr-4">{line.text}</span>
                </div>
              ))}
            </div>
          );
        }

        const splitRows = pairSplitRows(chunk.lines);
        return (
          <div key={idx} className="grid grid-cols-2 divide-x divide-[var(--pt-border)] min-w-[720px]">
            {splitRows.map((row, ri) => (
              <React.Fragment key={ri}>
                <div
                  className={`flex items-stretch min-w-0 ${
                    row.left?.type === 'delete'
                      ? 'bg-rose-500/12 dark:bg-rose-500/16 text-rose-950 dark:text-rose-100'
                      : !row.left
                        ? 'bg-[var(--pt-surface-2)]/50'
                        : 'text-[var(--pt-text-secondary)]'
                  }`}
                >
                  <span className="w-10 shrink-0 select-none text-right pr-2 text-[10px] text-[var(--pt-text-muted)] border-r border-[var(--pt-border)]/50 tabular-nums">
                    {row.left?.oldLine ?? ''}
                  </span>
                  <span className="w-5 shrink-0 select-none text-center font-bold text-rose-600 dark:text-rose-400">
                    {row.left?.type === 'delete' ? '-' : ''}
                  </span>
                  <span className="whitespace-pre overflow-x-auto pr-3 flex-1">
                    {row.left ? row.left.text : ''}
                  </span>
                </div>
                <div
                  className={`flex items-stretch min-w-0 ${
                    row.right?.type === 'insert'
                      ? 'bg-emerald-500/12 dark:bg-emerald-500/16 text-emerald-950 dark:text-emerald-100'
                      : !row.right
                        ? 'bg-[var(--pt-surface-2)]/50'
                        : 'text-[var(--pt-text-secondary)]'
                  }`}
                >
                  <span className="w-10 shrink-0 select-none text-right pr-2 text-[10px] text-[var(--pt-text-muted)] border-r border-[var(--pt-border)]/50 tabular-nums">
                    {row.right?.newLine ?? ''}
                  </span>
                  <span className="w-5 shrink-0 select-none text-center font-bold text-emerald-600 dark:text-emerald-400">
                    {row.right?.type === 'insert' ? '+' : ''}
                  </span>
                  <span className="whitespace-pre overflow-x-auto pr-3 flex-1">
                    {row.right ? row.right.text : ''}
                  </span>
                </div>
              </React.Fragment>
            ))}
          </div>
        );
      })}
    </div>
  );
}

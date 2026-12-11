import { useMemo, useState } from 'react';
import {
  Sparkles,
  ChevronDown,
  ChevronUp,
  BookOpen,
  Network,
  ArrowRight,
  Flag,
  Layers,
  MessageSquare,
  FileCode2,
  Link2,
  Cpu,
  CheckCircle2,
  FolderKanban,
  ShieldCheck,
} from 'lucide-react';
import type {
  Chapter,
  Milestone,
  TopologyEdge,
  TopologyNode,
  TrialCuration,
  TrialIR,
} from '../types/traj';
import { useI18n } from '../i18n';
import {
  formatShortEvidenceRef,
  getEdgeTypeClasses,
  getMilestoneKindClasses,
  getOutcomeBadgeClasses,
  getRoleTagClasses,
} from '../utils/curation';

interface CurationPanelProps {
  curation: TrialCuration;
  ir: TrialIR;
  activeConvId: string;
  activeLaneId: string | null;
  onSelectConv: (convId: string) => void;
  onSelectLane: (laneId: string) => void;
  onJumpToEvidenceRef: (ref: string, fallbackConvId?: string, fallbackMsgRef?: string) => void;
}

type DrawerTab = 'chapters' | 'topology';

interface TreeNodeItem {
  node: TopologyNode;
  children: TreeNodeItem[];
}

function buildTopologyForest(nodes: TopologyNode[]): TreeNodeItem[] {
  const byId = new Map<string, TopologyNode>();
  for (const n of nodes) {
    byId.set(n.node_id, n);
  }

  const childrenMap = new Map<string, TopologyNode[]>();
  const roots: TopologyNode[] = [];

  for (const n of nodes) {
    const parentId = n.parent_node_id?.trim();
    if (parentId && parentId !== n.node_id && byId.has(parentId)) {
      const list = childrenMap.get(parentId) ?? [];
      list.push(n);
      childrenMap.set(parentId, list);
    } else {
      roots.push(n);
    }
  }

  const visited = new Set<string>();
  const buildSubtree = (node: TopologyNode): TreeNodeItem => {
    visited.add(node.node_id);
    const kids = (childrenMap.get(node.node_id) ?? [])
      .filter((child) => !visited.has(child.node_id))
      .map((child) => buildSubtree(child));
    return { node, children: kids };
  };

  const forest = roots.map((r) => buildSubtree(r));
  // Guard against disconnected cycles
  for (const n of nodes) {
    if (!visited.has(n.node_id)) {
      forest.push(buildSubtree(n));
    }
  }
  return forest;
}

function NodeKindIcon({ kind }: { kind?: string }) {
  const k = (kind ?? '').toLowerCase();
  if (k === 'verifier') return <ShieldCheck className="w-3.5 h-3.5 text-emerald-500 shrink-0" />;
  if (k === 'task') return <FolderKanban className="w-3.5 h-3.5 text-blue-500 shrink-0" />;
  if (k === 'worker') return <Cpu className="w-3.5 h-3.5 text-indigo-500 shrink-0" />;
  return <Network className="w-3.5 h-3.5 text-violet-500 shrink-0" />;
}

export function CurationPanel({
  curation,
  ir,
  activeConvId,
  activeLaneId,
  onSelectConv,
  onSelectLane,
  onJumpToEvidenceRef,
}: CurationPanelProps) {
  const { t } = useI18n();
  const [expanded, setExpanded] = useState(false);

  const chapters = curation.chapters ?? [];
  const milestones = curation.milestones ?? [];
  const topoNodes = curation.topology?.nodes ?? [];
  const topoEdges = curation.topology?.edges ?? [];
  const keyArtifacts = curation.key_artifacts ?? [];
  const keyEvidenceRefs = curation.key_evidence_refs ?? [];

  const hasChapters = chapters.length > 0;
  const hasTopology = topoNodes.length > 0 || topoEdges.length > 0;
  const hasDrawerContent =
    hasChapters ||
    hasTopology ||
    milestones.length > 0 ||
    keyArtifacts.length > 0 ||
    keyEvidenceRefs.length > 0 ||
    Boolean(curation.task_summary && curation.final_outcome_summary);

  const [activeDrawerTab, setActiveDrawerTab] = useState<DrawerTab>(() =>
    hasChapters ? 'chapters' : 'topology'
  );

  // Keep drawer tab valid if chapters/topology availability changes across trials
  const effectiveDrawerTab: DrawerTab =
    activeDrawerTab === 'chapters' && !hasChapters && hasTopology
      ? 'topology'
      : activeDrawerTab === 'topology' && !hasTopology && hasChapters
        ? 'chapters'
        : activeDrawerTab;

  const convIdSet = useMemo(() => new Set(ir.conversations.map((c) => c.id)), [ir.conversations]);
  const laneIdSet = useMemo(
    () => new Set((curation.virtual_lanes ?? []).map((l) => l.lane_id)),
    [curation.virtual_lanes]
  );

  // Friendly display lookup for node/conv/lane IDs referenced in topology edges or chapters
  const labelById = useMemo(() => {
    const map = new Map<string, string>();
    for (const c of ir.conversations) {
      const ann = curation.conversations?.[c.id];
      map.set(c.id, ann?.display_title || c.title || c.id);
    }
    for (const l of curation.virtual_lanes ?? []) {
      map.set(l.lane_id, l.title);
    }
    for (const n of topoNodes) {
      map.set(n.node_id, n.title);
    }
    return map;
  }, [ir.conversations, curation.conversations, curation.virtual_lanes, topoNodes]);

  const topologyForest = useMemo(() => buildTopologyForest(topoNodes), [topoNodes]);

  const hasSummaryBar =
    Boolean(curation.task_summary) ||
    Boolean(curation.final_outcome_summary) ||
    milestones.length > 0 ||
    hasDrawerContent;

  if (!hasSummaryBar) {
    return null;
  }

  const handleSelectTargetId = (id: string) => {
    if (laneIdSet.has(id)) {
      onSelectLane(id);
      return;
    }
    if (convIdSet.has(id)) {
      onSelectConv(id);
      return;
    }
    // Check if it's a topology node with linked lane or conv
    const node = topoNodes.find((n) => n.node_id === id);
    if (node?.lane_ids?.[0] && laneIdSet.has(node.lane_ids[0])) {
      onSelectLane(node.lane_ids[0]);
    } else if (node?.conv_ids?.[0] && convIdSet.has(node.conv_ids[0])) {
      onSelectConv(node.conv_ids[0]);
    }
  };

  const canNavigateToId = (id?: string): boolean => {
    if (!id) return false;
    if (laneIdSet.has(id) || convIdSet.has(id)) return true;
    const node = topoNodes.find((n) => n.node_id === id);
    return Boolean(
      (node?.lane_ids && node.lane_ids.some((lid) => laneIdSet.has(lid))) ||
        (node?.conv_ids && node.conv_ids.some((cid) => convIdSet.has(cid)))
    );
  };

  const renderTreeNodes = (items: TreeNodeItem[], depth = 0) => (
    <div className={depth > 0 ? 'ml-3.5 pl-3 border-l border-[var(--pt-border)] space-y-1.5 mt-1.5' : 'space-y-1.5'}>
      {items.map(({ node, children }) => (
        <div key={node.node_id}>
          <div className="flex flex-wrap items-center gap-1.5 px-2 py-1 rounded-md bg-[var(--pt-surface)] border border-[var(--pt-border)] text-[11.5px]">
            <NodeKindIcon kind={node.kind} />
            <span className="font-semibold text-[var(--pt-text)]">{node.title}</span>
            {node.role_tag && (
              <span
                className={`px-1.5 py-0 rounded border text-[10px] font-medium ${getRoleTagClasses(
                  node.role_tag
                )}`}
              >
                {node.role_tag}
              </span>
            )}
            {node.status && (
              <span
                className={`px-1.5 py-0 rounded border text-[10px] font-medium ${getOutcomeBadgeClasses(
                  node.status
                )}`}
              >
                {node.status}
              </span>
            )}

            {/* Linked conversations & virtual lanes */}
            {(node.conv_ids?.length || node.lane_ids?.length) ? (
              <div className="flex flex-wrap items-center gap-1 ml-auto">
                {node.lane_ids?.map((lid) => {
                  const isActive = activeLaneId === lid;
                  const exists = laneIdSet.has(lid);
                  return (
                    <button
                      key={`lane-${lid}`}
                      type="button"
                      disabled={!exists}
                      onClick={() => exists && onSelectLane(lid)}
                      className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] font-mono border transition ${
                        exists ? 'cursor-pointer' : 'opacity-50 cursor-default'
                      } ${
                        isActive
                          ? 'bg-violet-600 text-white border-violet-600'
                          : 'bg-violet-500/10 text-violet-700 dark:text-violet-300 border-violet-500/25 hover:bg-violet-500/20'
                      }`}
                    >
                      <Layers className="w-2.5 h-2.5" />
                      {labelById.get(lid) ?? lid}
                    </button>
                  );
                })}
                {node.conv_ids?.map((cid) => {
                  const isActive = !activeLaneId && activeConvId === cid;
                  const exists = convIdSet.has(cid);
                  return (
                    <button
                      key={`conv-${cid}`}
                      type="button"
                      disabled={!exists}
                      onClick={() => exists && onSelectConv(cid)}
                      className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] font-mono border transition ${
                        exists ? 'cursor-pointer' : 'opacity-50 cursor-default'
                      } ${
                        isActive
                          ? 'bg-blue-600 text-white border-blue-600'
                          : 'bg-[var(--pt-surface-2)] text-[var(--pt-text-secondary)] border-[var(--pt-border)] hover:border-blue-400'
                      }`}
                    >
                      <MessageSquare className="w-2.5 h-2.5" />
                      {labelById.get(cid) ?? cid}
                    </button>
                  );
                })}
              </div>
            ) : null}
          </div>
          {children.length > 0 && renderTreeNodes(children, depth + 1)}
        </div>
      ))}
    </div>
  );

  return (
    <div className="border-b border-[var(--pt-border)] bg-gradient-to-r from-violet-500/[0.045] via-blue-500/[0.03] to-transparent dark:from-violet-500/[0.09] dark:via-blue-500/[0.05] shrink-0">
      {/* Ultra-Compact Single-Line Summary Bar (maximizes vertical space for message stream) */}
      <div className="px-4 py-1.5 flex items-center justify-between gap-3">
        <div className="flex items-center gap-2 min-w-0 flex-1">
          <Sparkles className="w-3.5 h-3.5 text-violet-600 dark:text-violet-400 shrink-0" />
          <span
            className="text-[11.5px] text-[var(--pt-text)] truncate"
            title={curation.final_outcome_summary || curation.task_summary || ''}
          >
            {curation.final_outcome_summary || curation.task_summary || t('curationModeCurated')}
          </span>
        </div>

        {hasDrawerContent && (
          <button
            type="button"
            onClick={() => setExpanded((o) => !o)}
            className={`inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-md border text-[11px] font-medium transition shrink-0 cursor-pointer ${
              expanded
                ? 'bg-violet-600 text-white border-violet-600 shadow-xs'
                : 'bg-[var(--pt-surface)] text-[var(--pt-text-secondary)] border-[var(--pt-border)] hover:border-violet-400/60 hover:text-[var(--pt-text)]'
            }`}
          >
            <span>{expanded ? t('curationCollapseDetails') : t('curationExpandDetails')}</span>
            {expanded ? (
              <ChevronUp className="w-3.5 h-3.5" />
            ) : (
              <ChevronDown className="w-3.5 h-3.5" />
            )}
          </button>
        )}
      </div>

      {/* Expandable Details Drawer: Full Summary, Clickable Milestones, Chapters & Topology */}
      {expanded && hasDrawerContent && (
        <div className="border-t border-[var(--pt-border)] bg-[var(--pt-surface-2)]/85 px-4 py-2.5 max-h-[45vh] overflow-y-auto space-y-2.5">
          {/* Full Task & Outcome Summary */}
          {(curation.task_summary || curation.final_outcome_summary) && (
            <div className="space-y-1 text-[12px] leading-snug">
              {curation.task_summary && (
                <div className="text-[var(--pt-text)] font-medium">{curation.task_summary}</div>
              )}
              {curation.final_outcome_summary && (
                <div className="text-[11.5px] text-[var(--pt-text-secondary)] flex items-baseline gap-1.5">
                  <span className="inline-flex items-center gap-0.5 px-1.5 py-0 rounded bg-emerald-500/12 text-emerald-700 dark:text-emerald-300 border border-emerald-500/25 text-[10px] font-semibold shrink-0">
                    <CheckCircle2 className="w-2.5 h-2.5" />
                    {t('curationOutcome')}
                  </span>
                  <span>{curation.final_outcome_summary}</span>
                </div>
              )}
            </div>
          )}

          {/* Clickable Milestone Chips */}
          {milestones.length > 0 && (
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="inline-flex items-center gap-1 text-[10.5px] font-semibold text-[var(--pt-text-muted)] mr-0.5">
                <Flag className="w-3 h-3 text-violet-500" />
                {t('curationMilestones')}:
              </span>
              {milestones.map((ms: Milestone, idx: number) => {
                const style = getMilestoneKindClasses(ms.kind);
                const tooltip = [ms.note, ms.ref].filter(Boolean).join('\n');
                return (
                  <button
                    key={`${ms.ref}-${idx}`}
                    type="button"
                    onClick={() => onJumpToEvidenceRef(ms.ref, ms.conv_id, ms.msg_ref)}
                    title={tooltip}
                    className={`inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full border text-[11px] font-medium transition cursor-pointer ${style.chip}`}
                  >
                    <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${style.dot}`} />
                    {typeof ms.turn === 'number' && ms.turn > 0 && (
                      <span className="font-mono font-semibold text-[10.5px] opacity-85 tabular-nums">
                        T{ms.turn}
                      </span>
                    )}
                    <span className="truncate max-w-[200px]">{ms.title}</span>
                  </button>
                );
              })}
            </div>
          )}
          {/* Sub-tabs header + curated_by badge */}
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="inline-flex items-center rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface)] p-0.5">
              {hasChapters && (
                <button
                  type="button"
                  onClick={() => setActiveDrawerTab('chapters')}
                  className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded text-[11.5px] font-semibold transition cursor-pointer ${
                    effectiveDrawerTab === 'chapters'
                      ? 'bg-violet-600 text-white shadow-xs'
                      : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
                  }`}
                >
                  <BookOpen className="w-3.5 h-3.5" />
                  {t('curationChaptersTab')}
                  <span
                    className={`px-1 rounded text-[10px] font-mono tabular-nums ${
                      effectiveDrawerTab === 'chapters'
                        ? 'bg-white/20 text-white'
                        : 'bg-[var(--pt-surface-3)] text-[var(--pt-text-muted)]'
                    }`}
                  >
                    {chapters.length}
                  </span>
                </button>
              )}
              {hasTopology && (
                <button
                  type="button"
                  onClick={() => setActiveDrawerTab('topology')}
                  className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded text-[11.5px] font-semibold transition cursor-pointer ${
                    effectiveDrawerTab === 'topology'
                      ? 'bg-violet-600 text-white shadow-xs'
                      : 'text-[var(--pt-text-secondary)] hover:text-[var(--pt-text)]'
                  }`}
                >
                  <Network className="w-3.5 h-3.5" />
                  {t('curationTopologyTab')}
                  <span
                    className={`px-1 rounded text-[10px] font-mono tabular-nums ${
                      effectiveDrawerTab === 'topology'
                        ? 'bg-white/20 text-white'
                        : 'bg-[var(--pt-surface-3)] text-[var(--pt-text-muted)]'
                    }`}
                  >
                    {topoNodes.length}
                    {topoEdges.length > 0 ? `/${topoEdges.length}` : ''}
                  </span>
                </button>
              )}
            </div>

            {curation.curated_by && (
              <span className="text-[10.5px] font-mono text-[var(--pt-text-muted)]">
                {t('curationBy')}: {curation.curated_by}
              </span>
            )}
          </div>

          {/* Chapters Tab */}
          {effectiveDrawerTab === 'chapters' && hasChapters && (
            <div className="grid grid-cols-1 md:grid-cols-2 gap-2">
              {chapters.map((ch: Chapter, idx: number) => (
                <div
                  key={ch.chapter_id || idx}
                  className="rounded-lg border border-[var(--pt-border)] bg-[var(--pt-surface)] p-2.5 flex flex-col gap-1.5"
                >
                  <div className="flex flex-wrap items-center justify-between gap-1.5">
                    <div className="flex items-center gap-1.5 min-w-0">
                      <span className="w-5 h-5 rounded-md bg-violet-500/12 text-violet-700 dark:text-violet-300 font-mono text-[10.5px] font-bold flex items-center justify-center shrink-0 tabular-nums">
                        {idx + 1}
                      </span>
                      <span className="font-semibold text-[12px] text-[var(--pt-text)] truncate">
                        {ch.title}
                      </span>
                    </div>
                    <div className="flex items-center gap-1 shrink-0">
                      {ch.turn_range && ch.turn_range.length > 0 && (
                        <span className="px-1.5 py-0 rounded bg-[var(--pt-surface-2)] border border-[var(--pt-border)] font-mono text-[10px] text-[var(--pt-text-muted)] tabular-nums">
                          {ch.turn_range.length >= 2
                            ? `T${ch.turn_range[0]}–T${ch.turn_range[1]}`
                            : `T${ch.turn_range[0]}`}
                        </span>
                      )}
                      {ch.outcome_badge && (
                        <span
                          className={`px-1.5 py-0 rounded border text-[10px] font-semibold ${getOutcomeBadgeClasses(
                            ch.outcome_badge
                          )}`}
                        >
                          {ch.outcome_badge}
                        </span>
                      )}
                    </div>
                  </div>

                  {ch.summary && (
                    <p className="m-0 text-[11.5px] text-[var(--pt-text-secondary)] leading-relaxed">
                      {ch.summary}
                    </p>
                  )}

                  {((ch.primary_lanes && ch.primary_lanes.length > 0) ||
                    (ch.key_refs && ch.key_refs.length > 0)) && (
                    <div className="flex flex-wrap items-center gap-1 pt-0.5">
                      {ch.primary_lanes?.map((laneOrConv) => {
                        const clickable = canNavigateToId(laneOrConv);
                        return (
                          <button
                            key={laneOrConv}
                            type="button"
                            disabled={!clickable}
                            onClick={() => clickable && handleSelectTargetId(laneOrConv)}
                            className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] font-medium border transition ${
                              clickable
                                ? 'bg-violet-500/10 text-violet-700 dark:text-violet-300 border-violet-500/25 hover:bg-violet-500/20 cursor-pointer'
                                : 'bg-[var(--pt-surface-2)] text-[var(--pt-text-muted)] border-[var(--pt-border)] cursor-default'
                            }`}
                          >
                            <Layers className="w-2.5 h-2.5" />
                            {labelById.get(laneOrConv) ?? laneOrConv}
                          </button>
                        );
                      })}
                      {ch.key_refs?.map((ref) => (
                        <button
                          key={ref}
                          type="button"
                          onClick={() => onJumpToEvidenceRef(ref)}
                          title={ref}
                          className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-blue-500/10 hover:bg-blue-500/20 text-blue-700 dark:text-blue-300 border border-blue-500/25 font-mono text-[10px] transition cursor-pointer"
                        >
                          <Link2 className="w-2.5 h-2.5" />
                          {formatShortEvidenceRef(ref)}
                        </button>
                      ))}
                    </div>
                  )}
                </div>
              ))}
            </div>
          )}

          {/* Topology Tab */}
          {effectiveDrawerTab === 'topology' && hasTopology && (
            <div className="space-y-3">
              {topologyForest.length > 0 && <div>{renderTreeNodes(topologyForest)}</div>}

              {topoEdges.length > 0 && (
                <div className="space-y-1.5">
                  <div className="text-[10.5px] font-semibold uppercase tracking-wide text-[var(--pt-text-muted)]">
                    {t('curationCausalEdges')} ({topoEdges.length})
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {topoEdges.map((edge: TopologyEdge, idx: number) => {
                      const fromLabel = edge.from_id
                        ? labelById.get(edge.from_id) ?? edge.from_id
                        : undefined;
                      const toLabel = labelById.get(edge.to_id) ?? edge.to_id;
                      const fromNavigable = canNavigateToId(edge.from_id);
                      const toNavigable = canNavigateToId(edge.to_id);
                      return (
                        <div
                          key={`${edge.from_id ?? ''}-${edge.to_id}-${edge.edge_type}-${idx}`}
                          className="inline-flex flex-wrap items-center gap-1 px-2 py-1 rounded-md border border-[var(--pt-border)] bg-[var(--pt-surface)] text-[11px]"
                        >
                          {fromLabel && (
                            <button
                              type="button"
                              disabled={!fromNavigable}
                              onClick={() => fromNavigable && edge.from_id && handleSelectTargetId(edge.from_id)}
                              className={`font-medium text-[var(--pt-text-secondary)] ${
                                fromNavigable ? 'hover:text-blue-600 dark:hover:text-blue-400 hover:underline cursor-pointer' : 'cursor-default'
                              }`}
                            >
                              {fromLabel}
                            </button>
                          )}
                          <span
                            className={`px-1.5 py-0 rounded border font-mono text-[10px] font-semibold ${getEdgeTypeClasses(
                              edge.edge_type
                            )}`}
                          >
                            {edge.edge_type}
                          </span>
                          <ArrowRight className="w-3 h-3 text-[var(--pt-text-muted)] shrink-0" />
                          <button
                            type="button"
                            disabled={!toNavigable}
                            onClick={() => toNavigable && handleSelectTargetId(edge.to_id)}
                            className={`font-semibold text-[var(--pt-text)] ${
                              toNavigable ? 'hover:text-blue-600 dark:hover:text-blue-400 hover:underline cursor-pointer' : 'cursor-default'
                            }`}
                          >
                            {toLabel}
                          </button>
                          {edge.label && (
                            <span className="text-[10.5px] text-[var(--pt-text-muted)]">
                              ({edge.label})
                            </span>
                          )}
                          {edge.from_ref && (
                            <button
                              type="button"
                              onClick={() => onJumpToEvidenceRef(edge.from_ref!)}
                              title={edge.from_ref}
                              className="inline-flex items-center gap-0.5 ml-0.5 px-1.5 py-0 rounded bg-blue-500/10 hover:bg-blue-500/20 text-blue-700 dark:text-blue-300 border border-blue-500/25 font-mono text-[10px] transition cursor-pointer"
                            >
                              <Link2 className="w-2.5 h-2.5" />
                              {formatShortEvidenceRef(edge.from_ref)}
                            </button>
                          )}
                        </div>
                      );
                    })}
                  </div>
                </div>
              )}
            </div>
          )}

          {/* Optional Key Artifacts & Key Evidence Refs Footer */}
          {(keyArtifacts.length > 0 || keyEvidenceRefs.length > 0) && (
            <div className="pt-1.5 border-t border-[var(--pt-border)] flex flex-wrap items-center gap-2 text-[11px]">
              {keyArtifacts.length > 0 && (
                <div className="flex flex-wrap items-center gap-1">
                  <span className="inline-flex items-center gap-1 text-[10.5px] font-semibold text-[var(--pt-text-muted)]">
                    <FileCode2 className="w-3 h-3" />
                    {t('curationArtifacts')}:
                  </span>
                  {keyArtifacts.map((art) => (
                    <span
                      key={art}
                      className="px-1.5 py-0 rounded bg-[var(--pt-surface)] border border-[var(--pt-border)] font-mono text-[10.5px] text-[var(--pt-text-secondary)]"
                    >
                      {art}
                    </span>
                  ))}
                </div>
              )}
              {keyEvidenceRefs.length > 0 && (
                <div className="flex flex-wrap items-center gap-1">
                  <span className="inline-flex items-center gap-1 text-[10.5px] font-semibold text-[var(--pt-text-muted)]">
                    <Link2 className="w-3 h-3" />
                    {t('curationKeyRefs')}:
                  </span>
                  {keyEvidenceRefs.map((ref) => (
                    <button
                      key={ref}
                      type="button"
                      onClick={() => onJumpToEvidenceRef(ref)}
                      title={ref}
                      className="px-1.5 py-0 rounded bg-blue-500/10 hover:bg-blue-500/20 text-blue-700 dark:text-blue-300 border border-blue-500/25 font-mono text-[10.5px] transition cursor-pointer"
                    >
                      {formatShortEvidenceRef(ref)}
                    </button>
                  ))}
                </div>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

import { apiClient } from './client';
import type {
  ABCompareRequest,
  ABCompareResponse,
  ABMetricRow,
  ABTaskPair,
  DivergenceInfo,
  FacetCount,
  FlipQuadrant,
  FunnelGroupRow,
  FunnelRequest,
  FunnelResponse,
  FunnelTrialRef,
  GroupFilter,
  MetricCI,
  NetActionStat,
  NetDomainFunnelRow,
  NetFunnelSummary,
  ParetoPoint,
  ParetoRequest,
  ParetoResponse,
  SearchHit,
  SearchRequest,
  SearchResponse,
  SnippetSegment,
  ToolFunnelRow,
  ToolFunnelSummary,
  UnusedToolStat,
} from '../types/analytics';
import type { DisplayStatus, Message, TrialIR, TrialSummary } from '../types/traj';

// ---------------------------------------------------------------------------
// Public API Client (Live REST + Seamless Mock Fallback)
// ---------------------------------------------------------------------------

async function postJson<T>(url: string, body: unknown): Promise<T> {
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  if (!res.ok) {
    let detail = `${res.status} ${res.statusText}`;
    try {
      const errBody = await res.json();
      if (errBody?.error) detail = errBody.error;
    } catch {
      // ignore
    }
    throw new Error(detail);
  }
  return (await res.json()) as T;
}

export const analyticsClient = {
  async fetchPareto(req: ParetoRequest): Promise<ParetoResponse> {
    if (apiClient.getMode() === 'mock') {
      return computeMockPareto(req);
    }
    return postJson<ParetoResponse>('/api/v1/analytics/pareto', req);
  },

  async fetchABCompare(req: ABCompareRequest): Promise<ABCompareResponse> {
    if (apiClient.getMode() === 'mock') {
      return computeMockABCompare(req);
    }
    return postJson<ABCompareResponse>('/api/v1/analytics/ab-compare', req);
  },

  async searchTrajectories(req: SearchRequest): Promise<SearchResponse> {
    if (apiClient.getMode() === 'mock') {
      return computeMockSearch(req);
    }
    return postJson<SearchResponse>('/api/v1/search', req);
  },

  async fetchFunnel(req: FunnelRequest): Promise<FunnelResponse> {
    if (apiClient.getMode() === 'mock') {
      return computeMockFunnel(req);
    }
    return postJson<FunnelResponse>('/api/v1/analytics/funnel', req);
  },
};

// ---------------------------------------------------------------------------
// Shared Divergence Helper (also used by CompareView on direct URL deep-link)
// ---------------------------------------------------------------------------

function extractAssistantTurns(ir: TrialIR): Array<{ turn: number; msg: Message; tools: string[] }> {
  const mainConv = ir.conversations.find((c) => c.is_main) ?? ir.conversations[0];
  if (!mainConv) return [];
  const msgs = mainConv.segments.flatMap((s) => s.messages);
  const assistantMsgs = msgs.filter((m) => m.role === 'assistant');
  return assistantMsgs.map((msg, idx) => {
    const tools = msg.blocks
      .filter((b) => b.type === 'tool_use' && b.tool_name)
      .map((b) => b.tool_name as string);
    return {
      turn: msg.turn ?? idx + 1,
      msg,
      tools,
    };
  });
}

export function computeDivergenceFromIRs(irA?: TrialIR | null, irB?: TrialIR | null): DivergenceInfo | undefined {
  if (!irA || !irB) return undefined;
  const turnsA = extractAssistantTurns(irA);
  const turnsB = extractAssistantTurns(irB);
  const maxLen = Math.max(turnsA.length, turnsB.length);
  if (maxLen === 0) return undefined;

  for (let i = 0; i < maxLen; i++) {
    const a = turnsA[i];
    const b = turnsB[i];
    if (!a || !b) {
      const turn = a?.turn ?? b?.turn ?? i + 1;
      const toolsA = a?.tools ?? [];
      const toolsB = b?.tools ?? [];
      const labelA = a ? (toolsA.length > 0 ? toolsA.join(', ') : 'text') : 'ended';
      const labelB = b ? (toolsB.length > 0 ? toolsB.join(', ') : 'text') : 'ended';
      return {
        turn,
        msg_ref_a: a?.msg.ref ?? turnsA[turnsA.length - 1]?.msg.ref ?? '',
        msg_ref_b: b?.msg.ref ?? turnsB[turnsB.length - 1]?.msg.ref ?? '',
        tools_a: toolsA,
        tools_b: toolsB,
        summary: `T${turn}: ${labelA} vs ${labelB}`,
      };
    }

    const sigA = a.tools.join('+');
    const sigB = b.tools.join('+');
    if (sigA !== sigB) {
      const turn = Math.min(a.turn, b.turn);
      const labelA = a.tools.length > 0 ? a.tools.join(', ') : 'text';
      const labelB = b.tools.length > 0 ? b.tools.join(', ') : 'text';
      return {
        turn,
        msg_ref_a: a.msg.ref,
        msg_ref_b: b.msg.ref,
        tools_a: a.tools,
        tools_b: b.tools,
        summary: `T${turn}: ${labelA} vs ${labelB}`,
      };
    }
  }
  return undefined;
}

// ---------------------------------------------------------------------------
// Statistical Helpers (Wilson CI, Bootstrap CI, Exact McNemar, Paired Bootstrap, Wilcoxon)
// ---------------------------------------------------------------------------

function isTrialPassed(t: TrialSummary): boolean {
  if (typeof t.passed === 'boolean') return t.passed;
  return t.display_status === 'passed';
}

function getTrialScore(t: TrialSummary): number {
  if (typeof t.score === 'number' && !Number.isNaN(t.score)) return t.score;
  return isTrialPassed(t) ? 1 : 0;
}

function getTrialTotalTokens(t: TrialSummary): number {
  return (t.metrics.input_tokens || 0) + (t.metrics.output_tokens || 0);
}

function getTrialCacheHitPct(t: TrialSummary): number {
  const rate = t.metrics.cache_hit_rate ?? 0;
  return rate > 1 ? rate : rate * 100;
}

function mean(vals: number[]): number {
  if (vals.length === 0) return 0;
  return vals.reduce((acc, v) => acc + v, 0) / vals.length;
}

function wilsonCI(passed: number, total: number): MetricCI {
  if (total <= 0) return { mean: 0, ci_low: 0, ci_high: 0 };
  const p = passed / total;
  const z = 1.959963984540054;
  const z2 = z * z;
  const denom = 1 + z2 / total;
  const center = (p + z2 / (2 * total)) / denom;
  const half = (z * Math.sqrt((p * (1 - p) + z2 / (4 * total)) / total)) / denom;
  return {
    mean: p * 100,
    ci_low: Math.max(0, (center - half) * 100),
    ci_high: Math.min(100, (center + half) * 100),
  };
}

function meanCI(vals: number[]): MetricCI {
  const n = vals.length;
  if (n === 0) return { mean: 0, ci_low: 0, ci_high: 0 };
  const m = mean(vals);
  if (n === 1) return { mean: m, ci_low: m, ci_high: m };
  const variance = vals.reduce((acc, v) => acc + (v - m) ** 2, 0) / (n - 1);
  const se = Math.sqrt(variance / n);
  const half = 1.96 * se;
  return { mean: m, ci_low: m - half, ci_high: m + half };
}

function binomialCoeff(n: number, k: number): number {
  if (k < 0 || k > n) return 0;
  if (k === 0 || k === n) return 1;
  const kk = Math.min(k, n - k);
  let res = 1;
  for (let i = 1; i <= kk; i++) {
    res = (res * (n - kk + i)) / i;
  }
  return res;
}

function exactMcNemarP(aOnly: number, bOnly: number): number {
  const n = aOnly + bOnly;
  if (n === 0) return 1.0;
  const k = Math.min(aOnly, bOnly);
  let sum = 0;
  const factor = Math.pow(0.5, n);
  for (let i = 0; i <= k; i++) {
    sum += binomialCoeff(n, i) * factor;
  }
  return Math.min(1.0, 2 * sum);
}

function mulberry32(seed: number) {
  let a = seed >>> 0;
  return function () {
    a |= 0;
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

function pairedBootstrapP(valsA: number[], valsB: number[], seed = 42): number {
  const n = Math.min(valsA.length, valsB.length);
  if (n <= 1) return 1.0;
  const diffs = Array.from({ length: n }, (_, i) => valsB[i] - valsA[i]);
  const obsMean = mean(diffs);
  if (Math.abs(obsMean) < 1e-12) return 1.0;

  const rng = mulberry32(seed);
  const B = 2000;
  let countNeg = 0;
  let countPos = 0;
  for (let b = 0; b < B; b++) {
    let s = 0;
    for (let i = 0; i < n; i++) {
      s += diffs[Math.floor(rng() * n)];
    }
    const m = s / n;
    if (m <= 0) countNeg++;
    if (m >= 0) countPos++;
  }
  const p = 2 * Math.min(countNeg / B, countPos / B);
  return Math.min(1.0, Math.max(0.0005, p));
}

function erf(x: number): number {
  const sign = x < 0 ? -1 : 1;
  const ax = Math.abs(x);
  const a1 = 0.254829592;
  const a2 = -0.284496736;
  const a3 = 1.421413741;
  const a4 = -1.453152027;
  const a5 = 1.061405429;
  const p = 0.3275911;
  const t = 1 / (1 + p * ax);
  const y = 1 - ((((a5 * t + a4) * t + a3) * t + a2) * t + a1) * t * Math.exp(-ax * ax);
  return sign * y;
}

function wilcoxonSignedRankP(valsA: number[], valsB: number[]): number {
  const diffs: Array<{ abs: number; sign: number }> = [];
  const n = Math.min(valsA.length, valsB.length);
  for (let i = 0; i < n; i++) {
    const d = valsB[i] - valsA[i];
    if (Math.abs(d) > 1e-12) {
      diffs.push({ abs: Math.abs(d), sign: d > 0 ? 1 : -1 });
    }
  }
  const m = diffs.length;
  if (m === 0) return 1.0;
  if (m <= 1) return 1.0;

  diffs.sort((a, b) => a.abs - b.abs);
  const ranks = new Array<number>(m);
  let i = 0;
  while (i < m) {
    let j = i;
    while (j + 1 < m && Math.abs(diffs[j + 1].abs - diffs[i].abs) < 1e-12) {
      j++;
    }
    const avgRank = (i + j + 2) / 2;
    for (let k = i; k <= j; k++) ranks[k] = avgRank;
    i = j + 1;
  }

  let wPos = 0;
  let wNeg = 0;
  for (let k = 0; k < m; k++) {
    if (diffs[k].sign > 0) wPos += ranks[k];
    else wNeg += ranks[k];
  }
  const w = Math.min(wPos, wNeg);
  const mu = (m * (m + 1)) / 4;
  const sigma = Math.sqrt((m * (m + 1) * (2 * m + 1)) / 24);
  if (sigma === 0) return 1.0;
  const z = (Math.abs(w - mu) - 0.5) / sigma;
  const p = 1 - erf(Math.max(0, z) / Math.SQRT2);
  return Math.min(1.0, Math.max(0, p));
}

function computePassK(trials: TrialSummary[]): {
  passAtK?: Record<string, number>;
  passPowK?: Record<string, number>;
} {
  const byTask = new Map<string, TrialSummary[]>();
  for (const t of trials) {
    const key = t.task_id || t.id;
    const arr = byTask.get(key) ?? [];
    arr.push(t);
    byTask.set(key, arr);
  }
  let maxN = 0;
  for (const arr of byTask.values()) {
    if (arr.length > maxN) maxN = arr.length;
  }
  if (maxN <= 1) return {};

  const passAtK: Record<string, number> = {};
  const passPowK: Record<string, number> = {};
  const ks = [1, 2, 3, 4, 5].filter((k) => k <= maxN);
  for (const k of ks) {
    const atVals: number[] = [];
    const powVals: number[] = [];
    for (const arr of byTask.values()) {
      const n = arr.length;
      if (n < k) continue;
      const c = arr.filter(isTrialPassed).length;
      const denom = binomialCoeff(n, k);
      if (denom > 0) {
        atVals.push(1 - binomialCoeff(n - c, k) / denom);
        powVals.push(binomialCoeff(c, k) / denom);
      }
    }
    if (atVals.length > 0) {
      passAtK[String(k)] = mean(atVals);
      passPowK[String(k)] = mean(powVals);
    }
  }
  return { passAtK, passPowK };
}

// ---------------------------------------------------------------------------
// Mock Pareto Computation
// ---------------------------------------------------------------------------

function extractAxisInventory(trials: TrialSummary[]): {
  availableAxes: string[];
  axisValues: Record<string, string[]>;
} {
  const map = new Map<string, Set<string>>();
  for (const t of trials) {
    for (const [k, v] of Object.entries(t.axes ?? {})) {
      if (!v) continue;
      let set = map.get(k);
      if (!set) {
        set = new Set<string>();
        map.set(k, set);
      }
      set.add(v);
    }
  }
  const preferredOrder = ['model', 'harness', 'benchmark', 'net_profile', 'net_policy', 'sandbox'];
  const availableAxes = Array.from(map.keys()).sort((a, b) => {
    const ia = preferredOrder.indexOf(a);
    const ib = preferredOrder.indexOf(b);
    if (ia !== -1 && ib !== -1) return ia - ib;
    if (ia !== -1) return -1;
    if (ib !== -1) return 1;
    return a.localeCompare(b);
  });
  const axisValues: Record<string, string[]> = {};
  for (const ax of availableAxes) {
    axisValues[ax] = Array.from(map.get(ax) ?? []).sort();
  }
  return { availableAxes, axisValues };
}

function getParetoMetricValue(point: ParetoPoint, metric: string): number {
  switch (metric) {
    case 'cost':
      return point.avg_cost;
    case 'duration':
      return point.avg_wall_ms;
    case 'turns':
      return point.avg_turns;
    case 'tokens':
      return point.avg_tokens;
    case 'ttft':
      return point.avg_ttft_ms;
    case 'pass_rate':
      return point.pass_rate.mean;
    case 'avg_score':
      return point.avg_score.mean;
    case 'cache_hit':
      return point.cache_hit_pct;
    case 'tps':
      return point.avg_tps;
    default:
      return point.avg_cost;
  }
}

function isMetricHigherBetter(metric: string): boolean {
  return metric === 'pass_rate' || metric === 'avg_score' || metric === 'cache_hit' || metric === 'tps';
}

function computeMockPareto(req: ParetoRequest): ParetoResponse {
  let allTrials = apiClient.getMockTrials(req.dataset_ids);
  if (req.job_ids && req.job_ids.length > 0) {
    const jobSet = new Set(req.job_ids);
    allTrials = allTrials.filter((t) => jobSet.has(t.job_id));
  }

  const { availableAxes, axisValues } = extractAxisInventory(allTrials);

  // Apply axis filters
  const filters = req.filters ?? {};
  const filtered = allTrials.filter((t) =>
    Object.entries(filters).every(([k, v]) => !v || (t.axes ?? {})[k] === v)
  );

  const xHigher = isMetricHigherBetter(req.x_metric);
  const yHigher = isMetricHigherBetter(req.y_metric);

  const buckets = new Map<string, { label: string; axes: Record<string, string>; trials: TrialSummary[] }>();

  if (req.mode === 'trial') {
    for (const t of filtered) {
      buckets.set(t.id, {
        label: t.name || t.id,
        axes: { ...(t.axes ?? {}) },
        trials: [t],
      });
    }
  } else {
    const groupBy =
      req.group_by && req.group_by.length > 0
        ? req.group_by
        : availableAxes.slice(0, Math.min(2, availableAxes.length));

    for (const t of filtered) {
      const axesObj: Record<string, string> = {};
      const parts: string[] = [];
      for (const ax of groupBy) {
        const val = (t.axes ?? {})[ax] || '—';
        axesObj[ax] = val;
        parts.push(val);
      }
      const key = parts.length > 0 ? parts.join(' × ') : t.group_key || 'All';
      const existing = buckets.get(key);
      if (existing) {
        existing.trials.push(t);
      } else {
        buckets.set(key, { label: key, axes: axesObj, trials: [t] });
      }
    }
  }

  const points: ParetoPoint[] = [];
  for (const [id, bucket] of buckets.entries()) {
    const ts = bucket.trials;
    const count = ts.length;
    const passed = ts.filter(isTrialPassed).length;
    const failed = count - passed;
    const scores = ts.map(getTrialScore);
    const currency = ts.find((t) => t.metrics.currency)?.metrics.currency || 'USD';
    const { passAtK, passPowK } = computePassK(ts);

    const pt: ParetoPoint = {
      id,
      label: bucket.label,
      axes: bucket.axes,
      count,
      passed,
      failed,
      x: 0,
      y: 0,
      is_frontier: false,
      pass_rate: wilsonCI(passed, count),
      avg_score: meanCI(scores),
      avg_cost: mean(ts.map((t) => t.metrics.cost_native || 0)),
      currency,
      avg_wall_ms: mean(ts.map((t) => t.metrics.wall_ms || 0)),
      avg_turns: mean(ts.map((t) => t.metrics.turns || 0)),
      avg_tokens: mean(ts.map(getTrialTotalTokens)),
      avg_ttft_ms: mean(ts.map((t) => t.metrics.avg_ttft_ms || 0)),
      avg_tps: mean(ts.map((t) => t.metrics.tps || 0)),
      cache_hit_pct: mean(ts.map(getTrialCacheHitPct)),
      pass_at_k: passAtK,
      pass_pow_k: passPowK,
      trial_ids: ts.map((t) => t.id),
    };
    pt.x = getParetoMetricValue(pt, req.x_metric);
    pt.y = getParetoMetricValue(pt, req.y_metric);
    points.push(pt);
  }

  // Compute Pareto frontier
  const frontierIds: string[] = [];
  for (let i = 0; i < points.length; i++) {
    const p = points[i];
    let dominated = false;
    for (let j = 0; j < points.length; j++) {
      if (i === j) continue;
      const q = points[j];
      const qBetterOrEqX = xHigher ? q.x >= p.x - 1e-12 : q.x <= p.x + 1e-12;
      const qBetterOrEqY = yHigher ? q.y >= p.y - 1e-12 : q.y <= p.y + 1e-12;
      const qStrictX = xHigher ? q.x > p.x + 1e-12 : q.x < p.x - 1e-12;
      const qStrictY = yHigher ? q.y > p.y + 1e-12 : q.y < p.y - 1e-12;
      if (qBetterOrEqX && qBetterOrEqY && (qStrictX || qStrictY)) {
        dominated = true;
        break;
      }
    }
    p.is_frontier = !dominated;
    if (p.is_frontier) frontierIds.push(p.id);
  }

  return {
    x_metric: req.x_metric,
    y_metric: req.y_metric,
    x_higher_better: xHigher,
    y_higher_better: yHigher,
    total_trials: filtered.length,
    available_axes: availableAxes,
    axis_values: axisValues,
    points,
    frontier_ids: frontierIds,
  };
}

// ---------------------------------------------------------------------------
// Mock A/B Compare Computation
// ---------------------------------------------------------------------------

function matchesGroupFilter(trial: TrialSummary, filter: GroupFilter): boolean {
  if (filter.dataset_id && trial.dataset_id !== filter.dataset_id) return false;
  if (filter.job_id && trial.job_id !== filter.job_id) return false;
  if (filter.group_key && trial.group_key !== filter.group_key) return false;
  if (filter.axes) {
    for (const [k, v] of Object.entries(filter.axes)) {
      if (!v) continue;
      if ((trial.axes ?? {})[k] !== v) return false;
    }
  }
  return true;
}

function buildGroupLabel(filter: GroupFilter, fallback: string): string {
  if (filter.label?.trim()) return filter.label.trim();
  const entries = Object.entries(filter.axes ?? {}).filter(([, v]) => Boolean(v));
  if (entries.length > 0) return entries.map(([, v]) => v).join(' × ');
  if (filter.group_key) return filter.group_key;
  if (filter.dataset_id) return filter.dataset_id;
  return fallback;
}

function computeMockABCompare(req: ABCompareRequest): ABCompareResponse {
  const allTrials = apiClient.getMockTrials(req.dataset_ids);
  const trialsA = allTrials.filter((t) => matchesGroupFilter(t, req.group_a));
  const trialsB = allTrials.filter((t) => matchesGroupFilter(t, req.group_b));

  const selectorAxes = new Set<string>([
    ...Object.keys(req.group_a.axes ?? {}).filter((k) => Boolean(req.group_a.axes?.[k])),
    ...Object.keys(req.group_b.axes ?? {}).filter((k) => Boolean(req.group_b.axes?.[k])),
  ]);

  const usedB = new Set<string>();
  const matchedRaw: Array<{ a: TrialSummary; b: TrialSummary }> = [];

  // Pass 1: exact match on task_id + repeat_index + all non-selector axes
  for (const a of trialsA) {
    const exactMatch = trialsB.find((b) => {
      if (usedB.has(b.id) || b.id === a.id) return false;
      if (b.task_id !== a.task_id || b.repeat_index !== a.repeat_index) return false;
      const keys = new Set([...Object.keys(a.axes ?? {}), ...Object.keys(b.axes ?? {})]);
      for (const k of keys) {
        if (selectorAxes.has(k)) continue;
        if ((a.axes ?? {})[k] !== (b.axes ?? {})[k]) return false;
      }
      return true;
    });
    if (exactMatch) {
      usedB.add(exactMatch.id);
      matchedRaw.push({ a, b: exactMatch });
    }
  }

  // Pass 2: fallback match by task_id + repeat_index for remaining unmatched trials
  const matchedAIds = new Set(matchedRaw.map((p) => p.a.id));
  for (const a of trialsA) {
    if (matchedAIds.has(a.id)) continue;
    const fallbackMatch = trialsB.find(
      (b) =>
        !usedB.has(b.id) &&
        b.id !== a.id &&
        b.task_id === a.task_id &&
        b.repeat_index === a.repeat_index
    );
    if (fallbackMatch) {
      usedB.add(fallbackMatch.id);
      matchedAIds.add(a.id);
      matchedRaw.push({ a, b: fallbackMatch });
    }
  }

  const flipCounts = { both_pass: 0, a_only: 0, b_only: 0, both_fail: 0 };
  const pairs: ABTaskPair[] = matchedRaw.map(({ a, b }) => {
    const passA = isTrialPassed(a);
    const passB = isTrialPassed(b);
    let quadrant: FlipQuadrant;
    if (passA && passB) {
      quadrant = 'both_pass';
      flipCounts.both_pass++;
    } else if (passA && !passB) {
      quadrant = 'a_only';
      flipCounts.a_only++;
    } else if (!passA && passB) {
      quadrant = 'b_only';
      flipCounts.b_only++;
    } else {
      quadrant = 'both_fail';
      flipCounts.both_fail++;
    }

    const controlAxes: Record<string, string> = {};
    for (const [k, v] of Object.entries(a.axes ?? {})) {
      if (!selectorAxes.has(k) && v && (b.axes ?? {})[k] === v) {
        controlAxes[k] = v;
      }
    }

    const irA = apiClient.getMockTrialIR(a.id);
    const irB = apiClient.getMockTrialIR(b.id);
    const divergence = computeDivergenceFromIRs(irA, irB);

    return {
      pair_key: `${a.task_id}#${a.repeat_index}`,
      task_id: a.task_id,
      control_axes: controlAxes,
      quadrant,
      trial_a: a,
      trial_b: b,
      delta_score: getTrialScore(b) - getTrialScore(a),
      delta_cost: (b.metrics.cost_native || 0) - (a.metrics.cost_native || 0),
      delta_wall_ms: (b.metrics.wall_ms || 0) - (a.metrics.wall_ms || 0),
      delta_turns: (b.metrics.turns || 0) - (a.metrics.turns || 0),
      divergence,
    };
  });

  const matchedA = matchedRaw.map((p) => p.a);
  const matchedB = matchedRaw.map((p) => p.b);
  const currency =
    matchedA[0]?.metrics.currency || matchedB[0]?.metrics.currency || allTrials[0]?.metrics.currency || 'USD';
  const currencyUnit = currency === 'CNY' || currency === 'RMB' ? '¥' : '$';

  const passA = matchedA.filter(isTrialPassed).length;
  const passB = matchedB.filter(isTrialPassed).length;
  const ciPassA = wilsonCI(passA, matchedA.length);
  const ciPassB = wilsonCI(passB, matchedB.length);
  const pMcNemar = exactMcNemarP(flipCounts.a_only, flipCounts.b_only);

  const buildContRow = (
    key: string,
    label: string,
    unit: string,
    higherBetter: boolean,
    extractor: (t: TrialSummary) => number,
    seed: number
  ): ABMetricRow => {
    const valsA = matchedA.map(extractor);
    const valsB = matchedB.map(extractor);
    const ciA = meanCI(valsA);
    const ciB = meanCI(valsB);
    const delta = ciB.mean - ciA.mean;
    const deltaPct = Math.abs(ciA.mean) > 1e-12 ? (delta / ciA.mean) * 100 : undefined;
    const pVal = pairedBootstrapP(valsA, valsB, seed);
    const wilcoxP = wilcoxonSignedRankP(valsA, valsB);
    return {
      key,
      label,
      unit,
      higher_better: higherBetter,
      mean_a: ciA.mean,
      ci_a_low: ciA.ci_low,
      ci_a_high: ciA.ci_high,
      mean_b: ciB.mean,
      ci_b_low: ciB.ci_low,
      ci_b_high: ciB.ci_high,
      delta,
      delta_pct: deltaPct,
      p_value: pVal,
      wilcoxon_p: wilcoxP,
      test_name: 'Paired Bootstrap',
      significant: pVal < 0.05,
    };
  };

  const passDelta = ciPassB.mean - ciPassA.mean;
  const metrics: ABMetricRow[] = [
    {
      key: 'pass_rate',
      label: 'Pass Rate',
      unit: '%',
      higher_better: true,
      mean_a: ciPassA.mean,
      ci_a_low: ciPassA.ci_low,
      ci_a_high: ciPassA.ci_high,
      mean_b: ciPassB.mean,
      ci_b_low: ciPassB.ci_low,
      ci_b_high: ciPassB.ci_high,
      delta: passDelta,
      delta_pct: Math.abs(ciPassA.mean) > 1e-12 ? (passDelta / ciPassA.mean) * 100 : undefined,
      p_value: pMcNemar,
      test_name: 'Exact McNemar',
      significant: pMcNemar < 0.05,
    },
    buildContRow('score', 'Avg Score', '', true, getTrialScore, 101),
    buildContRow('cost', 'Avg Cost', currencyUnit, false, (t) => t.metrics.cost_native || 0, 102),
    buildContRow('duration', 'Avg Wall Time', 'ms', false, (t) => t.metrics.wall_ms || 0, 103),
    buildContRow('turns', 'Avg Turns', '', false, (t) => t.metrics.turns || 0, 104),
    buildContRow('tokens', 'Avg Tokens', 'tok', false, getTrialTotalTokens, 105),
    buildContRow('cache_hit', 'Cache Hit', '%', true, getTrialCacheHitPct, 106),
    buildContRow('tps', 'Throughput', 'tok/s', true, (t) => t.metrics.tps || 0, 107),
  ];

  const kA = computePassK(matchedA);
  const kB = computePassK(matchedB);

  return {
    label_a: buildGroupLabel(req.group_a, 'Group A'),
    label_b: buildGroupLabel(req.group_b, 'Group B'),
    currency,
    matched_pairs: pairs.length,
    unmatched_a: Math.max(0, trialsA.length - pairs.length),
    unmatched_b: Math.max(0, trialsB.length - pairs.length),
    pass_at_k_a: kA.passAtK,
    pass_pow_k_a: kA.passPowK,
    pass_at_k_b: kB.passAtK,
    pass_pow_k_b: kB.passPowK,
    metrics,
    flip_counts: flipCounts,
    pairs,
  };
}

// ---------------------------------------------------------------------------
// Mock Cross-Trajectory Full-Text Search (mirrors internal/search/search.go)
// ---------------------------------------------------------------------------

interface MockIndexedDoc {
  trial_id: string;
  dataset_id: string;
  job_id: string;
  trial_name: string;
  task_id: string;
  display_status: DisplayStatus;
  issue_count: number;
  axes: Record<string, string>;
  conv_id: string;
  conv_title: string;
  is_subagent: boolean;
  msg_ref: string;
  turn: number;
  seq: number;
  role: string;
  block_type: string;
  tool_name: string;
  domain: string;
  is_error: boolean;
  text: string;
  lower_text: string;
}

function isNetBlockedAction(action?: string): boolean {
  const a = (action ?? '').trim().toLowerCase();
  return (
    a === 'domain_blocked' ||
    a === 'time_cutoff_filtered' ||
    a === 'content_guard_silenced' ||
    a.includes('block') ||
    a.includes('silenced') ||
    a.includes('deny')
  );
}

function normalizeNetAction(action: string | undefined, blocked: boolean, cacheHit: boolean): string {
  const a = (action ?? '').trim();
  if (a) return a;
  if (blocked) return 'domain_blocked';
  if (cacheHit) return 'cache_hit';
  return 'allowed';
}

function extractMockTrialDocs(ir: TrialIR): MockIndexedDoc[] {
  const sum = ir.summary;
  const docs: MockIndexedDoc[] = [];

  const pushDoc = (
    conv_id: string,
    conv_title: string,
    is_subagent: boolean,
    msg_ref: string,
    turn: number,
    seq: number,
    role: string,
    block_type: string,
    tool_name: string,
    domain: string,
    is_error: boolean,
    rawText: string
  ) => {
    const text = rawText.trim();
    if (!text) return;
    docs.push({
      trial_id: sum.id,
      dataset_id: sum.dataset_id,
      job_id: sum.job_id,
      trial_name: sum.name,
      task_id: sum.task_id,
      display_status: sum.display_status,
      issue_count: sum.issue_count ?? 0,
      axes: sum.axes ?? {},
      conv_id,
      conv_title,
      is_subagent,
      msg_ref,
      turn,
      seq,
      role,
      block_type,
      tool_name,
      domain,
      is_error,
      text,
      lower_text: text.toLowerCase(),
    });
  };

  for (const conv of ir.conversations ?? []) {
    const isSub = !conv.is_main;
    for (const seg of conv.segments ?? []) {
      for (const msg of seg.messages ?? []) {
        const msgHasAPIError = (msg.status_code ?? 0) >= 400;
        for (const b of msg.blocks ?? []) {
          switch (b.type) {
            case 'text':
              pushDoc(
                conv.id,
                conv.title,
                isSub,
                msg.ref,
                msg.turn ?? 0,
                msg.seq ?? 0,
                msg.role,
                'text',
                '',
                '',
                msgHasAPIError,
                b.text ?? ''
              );
              break;
            case 'thinking':
              pushDoc(
                conv.id,
                conv.title,
                isSub,
                msg.ref,
                msg.turn ?? 0,
                msg.seq ?? 0,
                msg.role,
                'thinking',
                '',
                '',
                false,
                b.text ?? ''
              );
              break;
            case 'tool_use': {
              let payload = b.tool_input_raw ?? '';
              if (!payload.trim() && b.tool_input !== undefined) {
                try {
                  payload =
                    typeof b.tool_input === 'string'
                      ? b.tool_input
                      : JSON.stringify(b.tool_input);
                } catch {
                  payload = '';
                }
              }
              const tn = b.tool_name ?? '';
              const combined = payload ? `${tn} ${payload}`.trim() : tn;
              pushDoc(
                conv.id,
                conv.title,
                isSub,
                msg.ref,
                msg.turn ?? 0,
                msg.seq ?? 0,
                msg.role,
                'tool_use',
                tn,
                '',
                false,
                combined
              );
              break;
            }
            case 'tool_result': {
              let content = '';
              if (b.content !== undefined) {
                try {
                  content =
                    typeof b.content === 'string' ? b.content : JSON.stringify(b.content);
                } catch {
                  content = '';
                }
              }
              const tn = b.tool_name ?? '';
              if (tn && !content.toLowerCase().includes(tn.toLowerCase())) {
                content = `[${tn}] ${content}`;
              }
              pushDoc(
                conv.id,
                conv.title,
                isSub,
                msg.ref,
                msg.turn ?? 0,
                msg.seq ?? 0,
                msg.role,
                'tool_result',
                tn,
                '',
                Boolean(b.is_error),
                content
              );
              break;
            }
            default:
              break;
          }
        }

        for (const sp of msg.linked_spans ?? []) {
          if (sp.stream === 'tool') {
            if (
              sp.is_estimated &&
              !sp.stdout_preview &&
              !sp.stderr_preview &&
              (!sp.args || sp.args.length === 0)
            ) {
              continue;
            }
            const isErr = Boolean(sp.timed_out) || (sp.exit_code != null && sp.exit_code !== 0);
            const parts: string[] = [];
            if (sp.pod) parts.push(`pod=${sp.pod}`);
            if (sp.cmd) parts.push(sp.cmd);
            if (sp.args && sp.args.length > 0) parts.push(sp.args.join(' '));
            if (sp.stdout_preview) parts.push(sp.stdout_preview);
            if (sp.stderr_preview) parts.push(sp.stderr_preview);
            const toolName = sp.pod && sp.cmd ? `${sp.pod}:${sp.cmd}` : sp.cmd ?? '';
            pushDoc(
              conv.id,
              conv.title,
              isSub,
              msg.ref,
              msg.turn ?? 0,
              sp.seq ?? 0,
              'tool',
              'tool_span',
              toolName,
              '',
              isErr,
              parts.join('\n')
            );
          } else if (sp.stream === 'net') {
            const blocked = isNetBlockedAction(sp.action);
            const parts: string[] = [];
            if (sp.action) parts.push(`[${sp.action}]`);
            if (sp.method) parts.push(sp.method);
            if (sp.url) parts.push(sp.url);
            else if (sp.domain) parts.push(sp.domain);
            if (sp.query) parts.push(`query=${sp.query}`);
            pushDoc(
              conv.id,
              conv.title,
              isSub,
              msg.ref,
              msg.turn ?? 0,
              sp.seq ?? 0,
              'tool',
              'net',
              'netdock',
              sp.domain ?? '',
              blocked,
              parts.join(' ')
            );
          }
        }
      }
    }
  }

  for (const diag of ir.diagnostics ?? []) {
    const convId = diag.conv_id || 'main';
    const isErr = diag.severity === 'error' || diag.severity === 'warning';
    const parts = [diag.rule_id, diag.title, diag.summary, diag.trigger_value]
      .map((s) => (s ?? '').trim())
      .filter(Boolean);
    pushDoc(
      convId,
      convId,
      convId !== 'main',
      diag.msg_ref ?? '',
      0,
      diag.seq ?? 0,
      'system',
      'diagnostic',
      '',
      '',
      isErr,
      parts.join(' — ')
    );
  }

  if (ir.outcome?.reward?.verifier_output?.trim()) {
    pushDoc(
      'main',
      'Main Conversation',
      false,
      '',
      0,
      0,
      'system',
      'verifier',
      '',
      '',
      !ir.outcome.reward.passed,
      ir.outcome.reward.verifier_output
    );
  }

  return docs;
}

function parseSearchQueryTerms(q: string): string[] {
  const terms: string[] = [];
  let buf = '';
  let inQuote = false;
  for (let i = 0; i < q.length; i++) {
    const ch = q[i];
    if (ch === '"') {
      const s = buf.trim();
      if (s) terms.push(s);
      buf = '';
      inQuote = !inQuote;
    } else if (!inQuote && /\s/.test(ch)) {
      const s = buf.trim();
      if (s) terms.push(s);
      buf = '';
    } else {
      buf += ch;
    }
  }
  const s = buf.trim();
  if (s) terms.push(s);
  return terms;
}

function mergeMatchRanges(ranges: Array<[number, number]>): Array<[number, number]> {
  if (ranges.length <= 1) return ranges;
  const sorted = [...ranges].sort((a, b) => (a[0] !== b[0] ? a[0] - b[0] : a[1] - b[1]));
  const merged: Array<[number, number]> = [];
  let cur: [number, number] = [sorted[0][0], sorted[0][1]];
  for (let i = 1; i < sorted.length; i++) {
    if (sorted[i][0] <= cur[1]) {
      if (sorted[i][1] > cur[1]) cur[1] = sorted[i][1];
    } else {
      merged.push(cur);
      cur = [sorted[i][0], sorted[i][1]];
    }
  }
  merged.push(cur);
  return merged;
}

function matchAllSearchTerms(
  text: string,
  lowerText: string,
  terms: string[],
  caseSensitive: boolean
): { ok: boolean; ranges: Array<[number, number]> } {
  if (terms.length === 0) return { ok: true, ranges: [] };
  const hay = caseSensitive ? text : lowerText;
  const rawRanges: Array<[number, number]> = [];
  for (const rawTerm of terms) {
    const needle = caseSensitive ? rawTerm : rawTerm.toLowerCase();
    if (!needle) continue;
    let pos = hay.indexOf(needle);
    if (pos === -1) return { ok: false, ranges: [] };
    let count = 0;
    while (pos !== -1 && count < 16) {
      rawRanges.push([pos, pos + needle.length]);
      count++;
      pos = hay.indexOf(needle, pos + needle.length);
    }
  }
  return { ok: true, ranges: mergeMatchRanges(rawRanges) };
}

function cleanSnippetStr(s: string): string {
  return s.replace(/\r\n/g, ' ').replace(/[\n\t]/g, ' ');
}

function buildMockSnippetSegments(
  text: string,
  ranges: Array<[number, number]>,
  maxChars = 220
): SnippetSegment[] {
  if (!text) return [];
  if (ranges.length === 0) {
    const win = text.slice(0, maxChars);
    const suffix = win.length < text.length ? '…' : '';
    return [{ text: cleanSnippetStr(win) + suffix }];
  }

  const first = ranges[0];
  const lead = Math.floor(maxChars / 3);
  const winStart = Math.max(0, first[0] - lead);
  const winEnd = Math.min(text.length, Math.max(winStart + maxChars, first[1] + 24));

  const segs: SnippetSegment[] = [];
  if (winStart > 0) segs.push({ text: '…' });

  let cursor = winStart;
  for (const [rs, re] of ranges) {
    if (re <= winStart) continue;
    if (rs >= winEnd) break;
    const s = Math.max(rs, cursor);
    const e = Math.min(re, winEnd);
    if (s > cursor) segs.push({ text: cleanSnippetStr(text.slice(cursor, s)) });
    if (e > s) segs.push({ text: cleanSnippetStr(text.slice(s, e)), highlight: true });
    cursor = e;
  }
  if (cursor < winEnd) segs.push({ text: cleanSnippetStr(text.slice(cursor, winEnd)) });
  if (winEnd < text.length) segs.push({ text: '…' });
  return segs;
}

function sortFacetMap(counts: Map<string, number>): FacetCount[] {
  return Array.from(counts.entries())
    .map(([key, count]) => ({ key, count }))
    .sort((a, b) => (b.count !== a.count ? b.count - a.count : a.key.localeCompare(b.key)));
}

function computeMockSearch(req: SearchRequest): SearchResponse {
  const t0 = performance.now();
  const limit = Math.min(300, Math.max(1, req.limit && req.limit > 0 ? req.limit : 60));
  const rawOffset = Math.max(0, req.offset ?? 0);
  const rawQuery = (req.query ?? '').trim();

  let regex: RegExp | null = null;
  let terms: string[] = [];
  if (rawQuery) {
    if (req.regex) {
      try {
        regex = new RegExp(rawQuery, req.case_sensitive ? 'g' : 'gi');
      } catch (err) {
        throw new Error(`Invalid regex "${rawQuery}": ${err instanceof Error ? err.message : String(err)}`);
      }
    } else {
      terms = parseSearchQueryTerms(rawQuery);
    }
  }

  let scopedTrials = apiClient.getMockTrials(req.dataset_ids);
  if (req.job_ids && req.job_ids.length > 0) {
    const jobSet = new Set(req.job_ids);
    scopedTrials = scopedTrials.filter((tr) => jobSet.has(tr.job_id));
  }

  const { availableAxes, axisValues } = extractAxisInventory(scopedTrials);

  const allDocs: MockIndexedDoc[] = [];
  const toolSetAll = new Set<string>();
  for (const tr of scopedTrials) {
    const ir = apiClient.getMockTrialIR(tr.id);
    if (!ir) continue;
    const docs = extractMockTrialDocs(ir);
    for (const d of docs) {
      if (d.tool_name) toolSetAll.add(d.tool_name);
      allDocs.push(d);
    }
  }
  const availableTools = Array.from(toolSetAll).sort();

  const roleSet = req.roles?.length ? new Set(req.roles.map((r) => r.toLowerCase())) : null;
  const blockSet = req.block_types?.length
    ? new Set(req.block_types.map((b) => b.toLowerCase()))
    : null;
  const toolSet = req.tool_names?.length
    ? new Set(req.tool_names.map((n) => n.toLowerCase()))
    : null;
  const statusFilter = (req.status ?? '').trim().toLowerCase();
  const axisFilters = req.axes ?? {};

  const matchedDocs: MockIndexedDoc[] = [];
  const matchedRanges: Array<Array<[number, number]>> = [];
  const matchedTrials = new Set<string>();
  const statusFacets = new Map<string, number>();
  const roleFacets = new Map<string, number>();
  const blockFacets = new Map<string, number>();
  const toolFacets = new Map<string, number>();

  for (const d of allDocs) {
    if (statusFilter && statusFilter !== 'all') {
      if (statusFilter === 'issues') {
        if (d.issue_count <= 0) continue;
      } else if (d.display_status.toLowerCase() !== statusFilter) {
        continue;
      }
    }
    let axesOk = true;
    for (const [k, v] of Object.entries(axisFilters)) {
      if (v && v.trim() && d.axes[k] !== v) {
        axesOk = false;
        break;
      }
    }
    if (!axesOk) continue;
    if (roleSet && !roleSet.has(d.role.toLowerCase())) continue;
    if (blockSet && !blockSet.has(d.block_type.toLowerCase())) continue;
    if (toolSet && !toolSet.has(d.tool_name.toLowerCase())) continue;
    if (req.only_errors && !d.is_error) continue;

    let ranges: Array<[number, number]> = [];
    if (regex) {
      regex.lastIndex = 0;
      let m: RegExpExecArray | null;
      let safety = 0;
      while ((m = regex.exec(d.text)) !== null && safety < 50) {
        safety++;
        if (m[0].length === 0) {
          regex.lastIndex++;
          continue;
        }
        ranges.push([m.index, m.index + m[0].length]);
      }
      if (ranges.length === 0) continue;
      ranges = mergeMatchRanges(ranges);
    } else if (terms.length > 0) {
      const res = matchAllSearchTerms(d.text, d.lower_text, terms, Boolean(req.case_sensitive));
      if (!res.ok) continue;
      ranges = res.ranges;
    }

    matchedDocs.push(d);
    matchedRanges.push(ranges);
    matchedTrials.add(d.trial_id);
    statusFacets.set(d.display_status, (statusFacets.get(d.display_status) ?? 0) + 1);
    if (d.role) roleFacets.set(d.role, (roleFacets.get(d.role) ?? 0) + 1);
    if (d.block_type) blockFacets.set(d.block_type, (blockFacets.get(d.block_type) ?? 0) + 1);
    if (d.tool_name) toolFacets.set(d.tool_name, (toolFacets.get(d.tool_name) ?? 0) + 1);
  }

  const totalHits = matchedDocs.length;
  const offset = Math.min(rawOffset, totalHits);
  const end = Math.min(offset + limit, totalHits);

  const hits: SearchHit[] = [];
  for (let i = offset; i < end; i++) {
    const d = matchedDocs[i];
    const ranges = matchedRanges[i];
    hits.push({
      trial_id: d.trial_id,
      dataset_id: d.dataset_id,
      trial_name: d.trial_name,
      task_id: d.task_id,
      display_status: d.display_status,
      axes: d.axes,
      conv_id: d.conv_id,
      conv_title: d.conv_title,
      is_subagent: d.is_subagent || undefined,
      msg_ref: d.msg_ref,
      turn: d.turn || undefined,
      seq: d.seq || undefined,
      role: d.role,
      block_type: d.block_type,
      tool_name: d.tool_name || undefined,
      domain: d.domain || undefined,
      is_error: d.is_error || undefined,
      match_count: ranges.length === 0 && !rawQuery ? 1 : ranges.length,
      segments: buildMockSnippetSegments(d.text, ranges, 220),
    });
  }

  return {
    query: rawQuery,
    elapsed_ms: Math.round((performance.now() - t0) * 100) / 100,
    total_hits: totalHits,
    total_trials_matched: matchedTrials.size,
    offset,
    limit,
    available_axes: availableAxes,
    axis_values: axisValues,
    available_tools: availableTools,
    facets: {
      by_status: sortFacetMap(statusFacets),
      by_role: sortFacetMap(roleFacets),
      by_block_type: sortFacetMap(blockFacets),
      by_tool: sortFacetMap(toolFacets),
    },
    hits,
  };
}

// ---------------------------------------------------------------------------
// Mock Tool & NetDock Funnel Statistics (mirrors internal/analytics/funnel.go)
// ---------------------------------------------------------------------------

function roundTo(val: number, digits: number): number {
  const f = Math.pow(10, digits);
  return Math.round(val * f) / f;
}

function pctOf(num: number, den: number): number {
  if (den <= 0) return 0;
  return (num / den) * 100;
}

function percentileNum(vals: number[], p: number): number {
  if (vals.length === 0) return 0;
  const cp = [...vals].sort((a, b) => a - b);
  let idx = Math.ceil(p * cp.length) - 1;
  if (idx < 0) idx = 0;
  if (idx >= cp.length) idx = cp.length - 1;
  return cp[idx];
}

function topTrialRefs(map: Map<string, FunnelTrialRef>, maxN: number): FunnelTrialRef[] {
  return Array.from(map.values())
    .sort((a, b) => {
      if ((b.errors ?? 0) !== (a.errors ?? 0)) return (b.errors ?? 0) - (a.errors ?? 0);
      if (b.count !== a.count) return b.count - a.count;
      return a.name.localeCompare(b.name);
    })
    .slice(0, maxN);
}

function topMapKeys(map: Map<string, number>, maxN: number): string[] {
  return Array.from(map.entries())
    .sort((a, b) => (b[1] !== a[1] ? b[1] - a[1] : a[0].localeCompare(b[0])))
    .slice(0, maxN)
    .map(([k]) => k);
}

function computeMockFunnel(req: FunnelRequest): FunnelResponse {
  let allTrials = apiClient.getMockTrials(req.dataset_ids);
  if (req.job_ids && req.job_ids.length > 0) {
    const jobSet = new Set(req.job_ids);
    allTrials = allTrials.filter((tr) => jobSet.has(tr.job_id));
  }

  const { availableAxes, axisValues } = extractAxisInventory(allTrials);
  const filters = req.filters ?? {};
  const scopedTrials = allTrials.filter((tr) =>
    Object.entries(filters).every(([k, v]) => !v || (tr.axes ?? {})[k] === v)
  );

  let groupBy = (req.group_by ?? '').trim();
  if (!groupBy) {
    for (const cand of ['harness', 'model', 'net_profile']) {
      if ((axisValues[cand]?.length ?? 0) >= 2) {
        groupBy = cand;
        break;
      }
    }
    if (!groupBy && availableAxes.length > 0) {
      groupBy =
        availableAxes.find((ax) => (axisValues[ax]?.length ?? 0) >= 2) ?? availableAxes[0];
    }
  }

  interface ToolAgg {
    name: string;
    calls: number;
    errors: number;
    timeouts: number;
    selfHealed: number;
    trialsUsed: Set<string>;
    declaredInTrials: Set<string>;
    totalMS: number;
    coldStartMS: number;
    isEstimated: boolean;
    durations: number[];
    trialHits: Map<string, FunnelTrialRef>;
  }

  interface DomainAgg {
    domain: string;
    requests: number;
    allowed: number;
    blocked: number;
    cacheHits: number;
    totalMS: number;
    durCount: number;
    totalBytes: number;
    trials: Set<string>;
    actions: Set<string>;
    trialHits: Map<string, FunnelTrialRef>;
  }

  interface GroupAgg {
    label: string;
    trials: number;
    toolCalls: number;
    toolErrors: number;
    toolMS: number;
    toolEst: boolean;
    netReqs: number;
    netBlocked: number;
    netCacheHits: number;
    toolCallCounts: Map<string, number>;
  }

  const toolsMap = new Map<string, ToolAgg>();
  const getTool = (name: string): ToolAgg => {
    let t = toolsMap.get(name);
    if (!t) {
      t = {
        name,
        calls: 0,
        errors: 0,
        timeouts: 0,
        selfHealed: 0,
        trialsUsed: new Set(),
        declaredInTrials: new Set(),
        totalMS: 0,
        coldStartMS: 0,
        isEstimated: false,
        durations: [],
        trialHits: new Map(),
      };
      toolsMap.set(name, t);
    }
    return t;
  };

  const domainsMap = new Map<string, DomainAgg>();
  const getDomain = (rawDom?: string): DomainAgg => {
    const dom = rawDom?.trim() || 'unknown';
    let d = domainsMap.get(dom);
    if (!d) {
      d = {
        domain: dom,
        requests: 0,
        allowed: 0,
        blocked: 0,
        cacheHits: 0,
        totalMS: 0,
        durCount: 0,
        totalBytes: 0,
        trials: new Set(),
        actions: new Set(),
        trialHits: new Map(),
      };
      domainsMap.set(dom, d);
    }
    return d;
  };

  const actionCounts = new Map<string, number>();
  const groupsMap = new Map<string, GroupAgg>();
  const getGroup = (rawLabel?: string): GroupAgg => {
    const label = rawLabel?.trim() || '—';
    let g = groupsMap.get(label);
    if (!g) {
      g = {
        label,
        trials: 0,
        toolCalls: 0,
        toolErrors: 0,
        toolMS: 0,
        toolEst: false,
        netReqs: 0,
        netBlocked: 0,
        netCacheHits: 0,
        toolCallCounts: new Map(),
      };
      groupsMap.set(label, g);
    }
    return g;
  };

  let trialsWithNet = 0;
  let totalNetReqs = 0;
  let totalNetAllowed = 0;
  let totalNetBlocked = 0;
  let totalNetCacheHits = 0;
  let totalNetDurMS = 0;
  let totalNetBytes = 0;

  for (const sum of scopedTrials) {
    const ir = apiClient.getMockTrialIR(sum.id);
    if (!ir) continue;
    const tid = sum.id;

    let grp: GroupAgg | null = null;
    if (groupBy) {
      grp = getGroup((sum.axes ?? {})[groupBy]);
      grp.trials++;
    }

    // 1. Declared tools
    for (const decl of ir.tools ?? []) {
      const name = decl.name?.trim();
      if (!name) continue;
      getTool(name).declaredInTrials.add(tid);
    }

    // 2. Per-trial ToolStats
    for (const ts of ir.tool_stats ?? []) {
      const name = ts.name?.trim();
      if (!name) continue;
      const ta = getTool(name);
      ta.calls += ts.calls;
      ta.errors += ts.errors;
      ta.timeouts += ts.timeouts;
      ta.totalMS += ts.total_ms;
      ta.coldStartMS += ts.cold_start_ms;
      if (ts.is_estimated) ta.isEstimated = true;
      if (ts.calls > 0) {
        ta.trialsUsed.add(tid);
        ta.trialHits.set(tid, {
          trial_id: tid,
          name: sum.name,
          display_status: sum.display_status,
          count: ts.calls,
          errors: ts.errors || undefined,
        });
      }
      if (grp) {
        grp.toolCalls += ts.calls;
        grp.toolErrors += ts.errors;
        grp.toolMS += ts.total_ms;
        if (ts.is_estimated) grp.toolEst = true;
        grp.toolCallCounts.set(name, (grp.toolCallCounts.get(name) ?? 0) + ts.calls);
      }
    }

    // 3. LinkedSpans
    let netSpansSeen = 0;
    for (const conv of ir.conversations ?? []) {
      for (const seg of conv.segments ?? []) {
        for (const msg of seg.messages ?? []) {
          for (const sp of msg.linked_spans ?? []) {
            if (sp.stream === 'tool') {
              const tName = sp.pod && sp.cmd ? `${sp.pod}:${sp.cmd}` : sp.cmd ?? '';
              const ta = tName ? toolsMap.get(tName) : undefined;
              if (ta) {
                if (sp.duration_ms > 0) ta.durations.push(sp.duration_ms);
                if (sp.self_healed) ta.selfHealed++;
              }
            } else if (sp.stream === 'net') {
              netSpansSeen++;
              const blocked = isNetBlockedAction(sp.action);
              const cacheHit = Boolean(sp.cache_hit) || sp.action?.toLowerCase() === 'cache_hit';
              const act = normalizeNetAction(sp.action, blocked, cacheHit);

              totalNetReqs++;
              if (blocked) totalNetBlocked++;
              else totalNetAllowed++;
              if (cacheHit) totalNetCacheHits++;
              totalNetDurMS += sp.duration_ms ?? 0;
              totalNetBytes += sp.bytes ?? 0;
              actionCounts.set(act, (actionCounts.get(act) ?? 0) + 1);

              const da = getDomain(sp.domain);
              da.requests++;
              if (blocked) da.blocked++;
              else da.allowed++;
              if (cacheHit) da.cacheHits++;
              if ((sp.duration_ms ?? 0) > 0) {
                da.totalMS += sp.duration_ms;
                da.durCount++;
              }
              da.totalBytes += sp.bytes ?? 0;
              da.trials.add(tid);
              da.actions.add(act);
              let ref = da.trialHits.get(tid);
              if (!ref) {
                ref = {
                  trial_id: tid,
                  name: sum.name,
                  display_status: sum.display_status,
                  count: 0,
                  errors: 0,
                };
                da.trialHits.set(tid, ref);
              }
              ref.count++;
              if (blocked) ref.errors = (ref.errors ?? 0) + 1;

              if (grp) {
                grp.netReqs++;
                if (blocked) grp.netBlocked++;
                if (cacheHit) grp.netCacheHits++;
              }
            }
          }
        }
      }
    }

    // Fallback to NetSummary
    if (netSpansSeen === 0 && ir.net_summary && ir.net_summary.total > 0) {
      const ns = ir.net_summary;
      netSpansSeen = ns.total;
      totalNetReqs += ns.total;
      totalNetAllowed += ns.allowed;
      totalNetBlocked += ns.blocked;
      totalNetCacheHits += ns.cache_hits;
      if (ns.allowed > 0) {
        actionCounts.set('allowed', (actionCounts.get('allowed') ?? 0) + ns.allowed);
      }
      if (ns.blocked > 0) {
        actionCounts.set('domain_blocked', (actionCounts.get('domain_blocked') ?? 0) + ns.blocked);
      }
      for (const dc of ns.domains ?? []) {
        const da = getDomain(dc.domain);
        da.requests += dc.count;
        da.blocked += dc.blocked;
        da.allowed += Math.max(0, dc.count - dc.blocked);
        da.trials.add(tid);
        if (dc.blocked > 0) da.actions.add('domain_blocked');
        if (dc.count > dc.blocked) da.actions.add('allowed');
        da.trialHits.set(tid, {
          trial_id: tid,
          name: sum.name,
          display_status: sum.display_status,
          count: dc.count,
          errors: dc.blocked || undefined,
        });
      }
      if (grp) {
        grp.netReqs += ns.total;
        grp.netBlocked += ns.blocked;
        grp.netCacheHits += ns.cache_hits;
      }
    }

    if (netSpansSeen > 0) trialsWithNet++;
  }

  const nTrials = scopedTrials.length;
  const unusedTools: UnusedToolStat[] = [];
  const toolRows: ToolFunnelRow[] = [];
  let declaredToolsCount = 0;
  let usedToolsCount = 0;
  let totalCalls = 0;
  let succeededCalls = 0;
  let errorCalls = 0;
  let timeoutCalls = 0;
  let selfHealedCalls = 0;
  let totalToolDurMS = 0;
  let totalColdStartMS = 0;
  let hasEstimatedDuration = false;

  for (const ta of toolsMap.values()) {
    if (ta.declaredInTrials.size > 0) declaredToolsCount++;
    if (ta.calls === 0) {
      if (ta.declaredInTrials.size > 0) {
        unusedTools.push({ name: ta.name, declared_in_trials: ta.declaredInTrials.size });
      }
      continue;
    }
    usedToolsCount++;
    const succeeded = Math.max(0, ta.calls - ta.errors);
    totalCalls += ta.calls;
    succeededCalls += succeeded;
    errorCalls += ta.errors;
    timeoutCalls += ta.timeouts;
    selfHealedCalls += ta.selfHealed;
    totalToolDurMS += ta.totalMS;
    totalColdStartMS += ta.coldStartMS;
    if (ta.isEstimated) hasEstimatedDuration = true;

    const avgMS = ta.calls > 0 ? roundTo(ta.totalMS / ta.calls, 1) : 0;
    let p95 = percentileNum(ta.durations, 0.95);
    if (p95 === 0 && avgMS > 0) p95 = Math.round(avgMS);
    const covPct = nTrials > 0 ? roundTo((ta.trialsUsed.size / nTrials) * 100, 1) : 0;

    toolRows.push({
      name: ta.name,
      calls: ta.calls,
      succeeded,
      errors: ta.errors,
      timeouts: ta.timeouts,
      self_healed: ta.selfHealed,
      error_rate_pct: roundTo(pctOf(ta.errors, ta.calls), 1),
      timeout_rate_pct: roundTo(pctOf(ta.timeouts, ta.calls), 1),
      trials_used: ta.trialsUsed.size,
      trial_coverage_pct: covPct,
      declared_in_trials: ta.declaredInTrials.size,
      total_ms: ta.totalMS,
      avg_ms: avgMS,
      p95_ms: p95,
      cold_start_ms: ta.coldStartMS,
      is_estimated: ta.isEstimated || undefined,
      sample_trials: topTrialRefs(ta.trialHits, 5),
    });
  }

  toolRows.sort((a, b) => (b.calls !== a.calls ? b.calls - a.calls : a.name.localeCompare(b.name)));
  unusedTools.sort((a, b) =>
    b.declared_in_trials !== a.declared_in_trials
      ? b.declared_in_trials - a.declared_in_trials
      : a.name.localeCompare(b.name)
  );

  const toolFunnel: ToolFunnelSummary = {
    declared_tools_count: declaredToolsCount,
    used_tools_count: usedToolsCount,
    unused_tools: unusedTools,
    total_calls: totalCalls,
    succeeded_calls: succeededCalls,
    error_calls: errorCalls,
    timeout_calls: timeoutCalls,
    self_healed_calls: selfHealedCalls,
    error_rate_pct: roundTo(pctOf(errorCalls, totalCalls), 1),
    timeout_rate_pct: roundTo(pctOf(timeoutCalls, totalCalls), 1),
    total_duration_ms: totalToolDurMS,
    total_cold_start_ms: totalColdStartMS,
    has_estimated_duration: hasEstimatedDuration || undefined,
    tools: toolRows,
  };

  const actions: NetActionStat[] = Array.from(actionCounts.entries())
    .map(([action, count]) => ({
      action,
      count,
      pct: roundTo(pctOf(count, totalNetReqs), 1),
      is_blocked: isNetBlockedAction(action) || undefined,
    }))
    .sort((a, b) => (b.count !== a.count ? b.count - a.count : a.action.localeCompare(b.action)));

  const domains: NetDomainFunnelRow[] = Array.from(domainsMap.values())
    .map((da) => ({
      domain: da.domain,
      requests: da.requests,
      allowed: da.allowed,
      blocked: da.blocked,
      cache_hits: da.cacheHits,
      block_rate_pct: roundTo(pctOf(da.blocked, da.requests), 1),
      trials_count: da.trials.size,
      avg_duration_ms: da.durCount > 0 ? roundTo(da.totalMS / da.durCount, 1) : 0,
      total_bytes: da.totalBytes,
      actions: Array.from(da.actions).sort(),
      sample_trials: topTrialRefs(da.trialHits, 5),
    }))
    .sort((a, b) =>
      b.requests !== a.requests ? b.requests - a.requests : a.domain.localeCompare(b.domain)
    );

  const netFunnel: NetFunnelSummary = {
    trials_with_net: trialsWithNet,
    total_requests: totalNetReqs,
    allowed: totalNetAllowed,
    blocked: totalNetBlocked,
    cache_hits: totalNetCacheHits,
    allow_rate_pct: roundTo(pctOf(totalNetAllowed, totalNetReqs), 1),
    block_rate_pct: roundTo(pctOf(totalNetBlocked, totalNetReqs), 1),
    cache_hit_rate_pct: roundTo(pctOf(totalNetCacheHits, totalNetReqs), 1),
    total_duration_ms: totalNetDurMS,
    total_bytes: totalNetBytes,
    unique_domains: domainsMap.size,
    actions,
    domains,
  };

  const byGroup: FunnelGroupRow[] = Array.from(groupsMap.values())
    .map((g) => ({
      label: g.label,
      trials: g.trials,
      total_tool_calls: g.toolCalls,
      avg_tool_calls: g.trials > 0 ? roundTo(g.toolCalls / g.trials, 1) : 0,
      tool_errors: g.toolErrors,
      tool_error_rate_pct: roundTo(pctOf(g.toolErrors, g.toolCalls), 1),
      avg_tool_ms: g.toolCalls > 0 ? roundTo(g.toolMS / g.toolCalls, 1) : 0,
      has_estimated_tool_ms: g.toolEst || undefined,
      net_requests: g.netReqs,
      avg_net_requests: g.trials > 0 ? roundTo(g.netReqs / g.trials, 1) : 0,
      net_blocked: g.netBlocked,
      net_block_rate_pct: roundTo(pctOf(g.netBlocked, g.netReqs), 1),
      net_cache_hits: g.netCacheHits,
      net_cache_hit_pct: roundTo(pctOf(g.netCacheHits, g.netReqs), 1),
      top_tools: topMapKeys(g.toolCallCounts, 3),
    }))
    .sort((a, b) => (b.trials !== a.trials ? b.trials - a.trials : a.label.localeCompare(b.label)));

  return {
    total_trials: nTrials,
    available_axes: availableAxes,
    axis_values: axisValues,
    group_by: groupBy,
    tool_funnel: toolFunnel,
    net_funnel: netFunnel,
    by_group: byGroup,
  };
}

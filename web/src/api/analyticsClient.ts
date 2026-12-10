import type {
  ABCompareRequest,
  ABCompareResponse,
  DivergenceInfo,
  FunnelRequest,
  FunnelResponse,
  ParetoRequest,
  ParetoResponse,
  SearchRequest,
  SearchResponse,
} from '../types/analytics';
import type { Message, TrialIR } from '../types/traj';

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
      // ignore non-JSON error body
    }
    throw new Error(detail);
  }
  return (await res.json()) as T;
}

export const analyticsClient = {
  async fetchPareto(req: ParetoRequest): Promise<ParetoResponse> {
    return postJson<ParetoResponse>('/api/v1/analytics/pareto', req);
  },

  async fetchABCompare(req: ABCompareRequest): Promise<ABCompareResponse> {
    return postJson<ABCompareResponse>('/api/v1/analytics/ab-compare', req);
  },

  async searchTrajectories(req: SearchRequest): Promise<SearchResponse> {
    return postJson<SearchResponse>('/api/v1/search', req);
  },

  async fetchFunnel(req: FunnelRequest): Promise<FunnelResponse> {
    return postJson<FunnelResponse>('/api/v1/analytics/funnel', req);
  },
};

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

export function computeDivergenceFromIRs(
  irA?: TrialIR | null,
  irB?: TrialIR | null
): DivergenceInfo | undefined {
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

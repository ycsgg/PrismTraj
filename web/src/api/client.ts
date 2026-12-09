import { createInitialMockStore, type MockStore } from '../mock/mockData';
import { buildMockChangesReport } from '../mock/mockChanges';
import type {
  ChangesReport,
  DatasetSingleResponse,
  DatasetSummary,
  DatasetsResponse,
  DatasetTrialsResponse,
  HealthResponse,
  TimelineReport,
  TrialIR,
  TrialIssuesResponse,
  TrialRawResponse,
  TrialSummary,
} from '../types/traj';

export type DataMode = 'live' | 'mock';

class PrismTrajClient {
  private mode: DataMode = 'live';
  private liveAvailable = false;
  private mockStore: MockStore = createInitialMockStore();
  private mockChangesCache: Record<string, ChangesReport> = {};

  getMode(): DataMode {
    return this.mode;
  }

  isLiveAvailable(): boolean {
    return this.liveAvailable;
  }

  setMode(mode: DataMode) {
    this.mode = mode;
  }

  resetMockDemo() {
    this.mockStore = createInitialMockStore();
    this.mockChangesCache = {};
    this.mode = 'mock';
  }

  getMockTrials(datasetIds?: string[]): TrialSummary[] {
    const ids =
      datasetIds && datasetIds.length > 0
        ? datasetIds
        : this.mockStore.datasets.map((d) => d.id);
    const out: TrialSummary[] = [];
    for (const id of ids) {
      const ds = this.mockStore.datasetTrials[id];
      if (ds?.trials) {
        out.push(...ds.trials);
      }
    }
    return out;
  }

  getMockTrialIR(trialId: string): TrialIR | undefined {
    return this.mockStore.trialIRs[trialId];
  }

  async detectMode(): Promise<{ mode: DataMode; liveAvailable: boolean; health?: HealthResponse }> {
    const params = new URLSearchParams(window.location.search);
    const forceMock = params.get('mock') === '1';

    try {
      const res = await fetch('/api/v1/health', { signal: AbortSignal.timeout(2000) });
      if (res.ok) {
        const health = (await res.json()) as HealthResponse;
        this.liveAvailable = true;
        if (!forceMock && (health.datasets ?? 0) > 0) {
          this.mode = 'live';
          return { mode: 'live', liveAvailable: true, health };
        }
        // Check datasets endpoint in case health.datasets isn't populated
        if (!forceMock) {
          const dsRes = await fetch('/api/v1/datasets', { signal: AbortSignal.timeout(2000) });
          if (dsRes.ok) {
            const dsData = (await dsRes.json()) as DatasetsResponse;
            if (dsData.datasets && dsData.datasets.length > 0) {
              this.mode = 'live';
              return { mode: 'live', liveAvailable: true, health };
            }
          }
        }
        this.mode = 'mock';
        return { mode: 'mock', liveAvailable: true, health };
      }
    } catch {
      this.liveAvailable = false;
    }

    this.mode = 'mock';
    return { mode: 'mock', liveAvailable: false };
  }

  private async fetchJson<T>(url: string, init?: RequestInit): Promise<T> {
    const res = await fetch(url, init);
    if (!res.ok) {
      let detail = `${res.status} ${res.statusText}`;
      try {
        const body = await res.json();
        if (body?.error) detail = body.error;
      } catch {
        // ignore
      }
      throw new Error(detail);
    }
    return (await res.json()) as T;
  }

  async getHealth(): Promise<HealthResponse> {
    if (this.mode === 'mock') {
      return { status: 'ok', version: '0.1.0-mock', datasets: this.mockStore.datasets.length };
    }
    return this.fetchJson<HealthResponse>('/api/v1/health');
  }

  async listDatasets(): Promise<DatasetSummary[]> {
    if (this.mode === 'mock') {
      return [...this.mockStore.datasets];
    }
    const data = await this.fetchJson<DatasetsResponse>('/api/v1/datasets');
    return data.datasets ?? [];
  }

  async openLocalDataset(path: string, label?: string): Promise<DatasetSummary> {
    if (this.mode === 'live' || this.liveAvailable) {
      try {
        const data = await this.fetchJson<DatasetSingleResponse>('/api/v1/datasets', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ path, label: label || undefined }),
        });
        this.mode = 'live';
        this.liveAvailable = true;
        return data.dataset;
      } catch (err) {
        if (this.mode === 'live') throw err;
      }
    }
    // Mock fallback: clone local dataset preview
    const id = `ds_local_${Date.now()}`;
    const base = this.mockStore.datasets[1] ?? this.mockStore.datasets[0];
    const created: DatasetSummary = {
      ...base,
      id,
      label: label?.trim() || path.split('/').filter(Boolean).pop() || path,
      source_path: path,
      source_kind: path.endsWith('.zip') ? 'zip' : path.endsWith('.jsonl') || path.endsWith('.json') ? 'file' : 'dir',
      loaded_at: new Date().toISOString(),
    };
    this.mockStore.datasets = [created, ...this.mockStore.datasets];
    const baseTrials = this.mockStore.datasetTrials[base.id];
    this.mockStore.datasetTrials[id] = {
      ...baseTrials,
      dataset: created,
    };
    return created;
  }

  async uploadDataset(
    file: File,
    opts?: { datasetKey?: string; label?: string }
  ): Promise<DatasetSummary> {
    if (this.mode === 'live' || this.liveAvailable) {
      try {
        const form = new FormData();
        form.append('file', file);
        if (opts?.datasetKey?.trim()) {
          form.append('dataset_key', opts.datasetKey.trim());
        }
        if (opts?.label?.trim()) {
          form.append('label', opts.label.trim());
        }
        const data = await this.fetchJson<DatasetSingleResponse>('/api/v1/datasets/upload', {
          method: 'POST',
          body: form,
        });
        this.mode = 'live';
        this.liveAvailable = true;
        return data.dataset;
      } catch (err) {
        if (this.mode === 'live') throw err;
      }
    }
    // Mock upload fallback
    const id = opts?.datasetKey?.trim()
      ? `ds_upload_${opts.datasetKey.trim()}`
      : `ds_upload_${Date.now()}`;
    const base = this.mockStore.datasets[0];
    const created: DatasetSummary = {
      ...base,
      id,
      label: opts?.label?.trim() || file.name,
      source_path: `uploaded://${file.name}`,
      source_kind: 'upload',
      loaded_at: new Date().toISOString(),
    };
    const existingIdx = this.mockStore.datasets.findIndex((d) => d.id === id);
    if (existingIdx >= 0) {
      this.mockStore.datasets = this.mockStore.datasets.map((d) => (d.id === id ? created : d));
    } else {
      this.mockStore.datasets = [created, ...this.mockStore.datasets];
    }
    this.mockStore.datasetTrials[id] = {
      ...this.mockStore.datasetTrials[base.id],
      dataset: created,
    };
    return created;
  }

  async reloadDataset(id: string): Promise<DatasetSummary> {
    if (this.mode === 'live') {
      const data = await this.fetchJson<DatasetSingleResponse>(
        `/api/v1/datasets/${encodeURIComponent(id)}/reload`,
        { method: 'POST' }
      );
      return data.dataset;
    }
    const existing = this.mockStore.datasets.find((d) => d.id === id);
    if (!existing) throw new Error(`Dataset not found: ${id}`);
    const updated: DatasetSummary = {
      ...existing,
      loaded_at: new Date().toISOString(),
    };
    this.mockStore.datasets = this.mockStore.datasets.map((d) => (d.id === id ? updated : d));
    if (this.mockStore.datasetTrials[id]) {
      this.mockStore.datasetTrials[id] = {
        ...this.mockStore.datasetTrials[id],
        dataset: updated,
      };
    }
    return updated;
  }

  async deleteDataset(id: string): Promise<void> {
    if (this.mode === 'live') {
      await this.fetchJson<{ deleted: boolean }>(`/api/v1/datasets/${encodeURIComponent(id)}`, {
        method: 'DELETE',
      });
      return;
    }
    this.mockStore.datasets = this.mockStore.datasets.filter((d) => d.id !== id);
    delete this.mockStore.datasetTrials[id];
  }

  async getDatasetTrials(datasetId: string): Promise<DatasetTrialsResponse> {
    if (this.mode === 'mock') {
      const found = this.mockStore.datasetTrials[datasetId];
      if (!found) throw new Error(`Dataset not found: ${datasetId}`);
      return found;
    }
    return this.fetchJson<DatasetTrialsResponse>(
      `/api/v1/datasets/${encodeURIComponent(datasetId)}/trials`
    );
  }

  async getTrialIR(trialId: string): Promise<TrialIR> {
    if (this.mode === 'mock') {
      const found = this.mockStore.trialIRs[trialId];
      if (!found) throw new Error(`Trial IR not found: ${trialId}`);
      return found;
    }
    return this.fetchJson<TrialIR>(`/api/v1/trials/${encodeURIComponent(trialId)}/ir`);
  }

  async getTrialTimeline(trialId: string): Promise<TimelineReport> {
    if (this.mode === 'mock') {
      const found = this.mockStore.timelines[trialId];
      if (!found) throw new Error(`Timeline not found: ${trialId}`);
      return found;
    }
    return this.fetchJson<TimelineReport>(
      `/api/v1/trials/${encodeURIComponent(trialId)}/timeline`
    );
  }

  async getTrialChanges(trialId: string): Promise<ChangesReport> {
    if (this.mode === 'mock') {
      if (this.mockChangesCache[trialId]) {
        return this.mockChangesCache[trialId];
      }
      const ir = this.mockStore.trialIRs[trialId];
      if (!ir) throw new Error(`Trial changes not found: ${trialId}`);
      const report = buildMockChangesReport(ir);
      this.mockChangesCache[trialId] = report;
      return report;
    }
    return this.fetchJson<ChangesReport>(
      `/api/v1/trials/${encodeURIComponent(trialId)}/changes`
    );
  }

  async getTrialIssues(trialId: string): Promise<TrialIssuesResponse> {
    if (this.mode === 'mock') {
      const ir = this.mockStore.trialIRs[trialId];
      const issues = ir?.diagnostics ?? [];
      return {
        trial_id: trialId,
        total_locations: issues.length,
        issues,
      };
    }
    return this.fetchJson<TrialIssuesResponse>(
      `/api/v1/trials/${encodeURIComponent(trialId)}/issues`
    );
  }

  async getTrialRaw(trialId: string): Promise<TrialRawResponse> {
    if (this.mode === 'mock') {
      const found = this.mockStore.rawRecords[trialId];
      if (!found) throw new Error(`Raw records not found: ${trialId}`);
      return found;
    }
    return this.fetchJson<TrialRawResponse>(
      `/api/v1/trials/${encodeURIComponent(trialId)}/raw`
    );
  }

  async downloadPerfettoTrace(trialId: string, timeline?: TimelineReport | null): Promise<void> {
    if (this.mode === 'live') {
      const res = await fetch(`/api/v1/trials/${encodeURIComponent(trialId)}/perfetto.json`);
      if (res.ok) {
        const blob = await res.blob();
        triggerBlobDownload(blob, `${trialId}.perfetto.json`);
        return;
      }
    }
    // Client-side valid Chrome Trace Event JSON generator for mock mode or fallback
    const tl = timeline ?? this.mockStore.timelines[trialId];
    const laneTid: Record<string, number> = { llm: 1, tool: 2, net: 3, agent: 4 };
    const traceEvents: Record<string, unknown>[] = [
      { name: 'process_name', ph: 'M', pid: 1, tid: 0, args: { name: `PrismTraj: ${trialId}` } },
      { name: 'thread_name', ph: 'M', pid: 1, tid: 1, args: { name: 'LLM' } },
      { name: 'thread_name', ph: 'M', pid: 1, tid: 2, args: { name: 'ToolDock' } },
      { name: 'thread_name', ph: 'M', pid: 1, tid: 3, args: { name: 'NetDock' } },
      { name: 'thread_name', ph: 'M', pid: 1, tid: 4, args: { name: 'Agent / Subagent' } },
    ];
    if (tl) {
      for (const s of tl.spans) {
        traceEvents.push({
          name: s.label,
          cat: `${s.lane},${s.stage}`,
          ph: 'X',
          pid: 1,
          tid: laneTid[s.lane] ?? 1,
          ts: Math.round(s.start_ms * 1000),
          dur: Math.max(1000, Math.round(s.duration_ms * 1000)),
          args: {
            msg_ref: s.msg_ref,
            seq: s.seq,
            stage: s.stage,
            is_error: Boolean(s.is_error),
            ...(s.meta ?? {}),
          },
        });
      }
    }
    const payload = JSON.stringify({ traceEvents, displayTimeUnit: 'ms' }, null, 2);
    triggerBlobDownload(new Blob([payload], { type: 'application/json' }), `${trialId}.perfetto.json`);
  }
}

function triggerBlobDownload(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export const apiClient = new PrismTrajClient();

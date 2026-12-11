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
} from '../types/traj';

class PrismTrajClient {
  private async fetchJson<T>(url: string, init?: RequestInit): Promise<T> {
    const res = await fetch(url, init);
    if (!res.ok) {
      let detail = `${res.status} ${res.statusText}`;
      try {
        const body = await res.json();
        if (body?.error) detail = body.error;
      } catch {
        // ignore non-JSON error body
      }
      throw new Error(detail);
    }
    return (await res.json()) as T;
  }

  async getHealth(): Promise<HealthResponse> {
    return this.fetchJson<HealthResponse>('/api/v1/health');
  }

  async listDatasets(): Promise<DatasetSummary[]> {
    const data = await this.fetchJson<DatasetsResponse>('/api/v1/datasets');
    return data.datasets ?? [];
  }

  async openLocalDataset(path: string, label?: string): Promise<DatasetSummary> {
    const data = await this.fetchJson<DatasetSingleResponse>('/api/v1/datasets', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ path, label: label || undefined }),
    });
    return data.dataset;
  }

  async uploadDataset(
    file: File,
    opts?: { datasetKey?: string; label?: string }
  ): Promise<DatasetSummary> {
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
    return data.dataset;
  }

  async reloadDataset(id: string): Promise<DatasetSummary> {
    const data = await this.fetchJson<DatasetSingleResponse>(
      `/api/v1/datasets/${encodeURIComponent(id)}/reload`,
      { method: 'POST' }
    );
    return data.dataset;
  }

  async deleteDataset(id: string): Promise<void> {
    await this.fetchJson<{ deleted: boolean }>(`/api/v1/datasets/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    });
  }

  async getDatasetTrials(datasetId: string): Promise<DatasetTrialsResponse> {
    return this.fetchJson<DatasetTrialsResponse>(
      `/api/v1/datasets/${encodeURIComponent(datasetId)}/trials`
    );
  }

  getDatasetEventsUrl(datasetId: string): string {
    return `/api/v1/datasets/${encodeURIComponent(datasetId)}/events`;
  }

  async getTrialIR(trialId: string): Promise<TrialIR> {
    return this.fetchJson<TrialIR>(`/api/v1/trials/${encodeURIComponent(trialId)}/ir`);
  }

  async getTrialTimeline(trialId: string): Promise<TimelineReport> {
    return this.fetchJson<TimelineReport>(
      `/api/v1/trials/${encodeURIComponent(trialId)}/timeline`
    );
  }

  async getTrialChanges(trialId: string): Promise<ChangesReport> {
    return this.fetchJson<ChangesReport>(
      `/api/v1/trials/${encodeURIComponent(trialId)}/changes`
    );
  }

  async getTrialIssues(trialId: string): Promise<TrialIssuesResponse> {
    return this.fetchJson<TrialIssuesResponse>(
      `/api/v1/trials/${encodeURIComponent(trialId)}/issues`
    );
  }

  async getTrialRaw(trialId: string): Promise<TrialRawResponse> {
    return this.fetchJson<TrialRawResponse>(`/api/v1/trials/${encodeURIComponent(trialId)}/raw`);
  }

  async downloadPerfettoTrace(trialId: string): Promise<void> {
    const res = await fetch(`/api/v1/trials/${encodeURIComponent(trialId)}/perfetto.json`);
    if (!res.ok) {
      throw new Error(`Failed to export Perfetto trace: ${res.status} ${res.statusText}`);
    }
    const blob = await res.blob();
    triggerBlobDownload(blob, `${trialId}.perfetto.json`);
  }

  async exportDatasetZip(datasetId?: string | null, label?: string): Promise<void> {
    const url = datasetId
      ? `/api/v1/datasets/${encodeURIComponent(datasetId)}/export?format=zip`
      : '/api/v1/export?format=zip';
    const res = await fetch(url);
    if (!res.ok) {
      throw new Error(`Failed to export dataset: ${res.status} ${res.statusText}`);
    }
    const blob = await res.blob();
    const safeName = (label || datasetId || 'prismtraj-export').replace(/[^a-zA-Z0-9._-]+/g, '_');
    triggerBlobDownload(blob, `${safeName}-analysis.zip`);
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

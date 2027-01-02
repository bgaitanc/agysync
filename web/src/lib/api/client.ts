import {
  ApiError,
  type BackupSummary,
  type BrowseResult,
  type CheckIgnoreReport,
  type Config,
  type ConfigEntry,
  type ConfigMutationResult,
  type ConvBrief,
  type ExportMarkdownOptions,
  type IgnoreCheckRequest,
  type IgnoreFileContent,
  type IgnoreShowResult,
  type IgnoreValidationResult,
  type InitDefaultsResponse,
  type InitOptions,
  type InitResult,
  type JobInfo,
  type Locale,
  type ManDocument,
  type MergeProjectsOptions,
  type MergeProjectsReport,
  type MetaResponse,
  type ProjectListItem,
  type PullOptions,
  type PullReport,
  type PushOptions,
  type PushReport,
  type RunningProcessInfo,
  type SSEEvent,
  type StatusReport,
} from './types';

export interface AgysyncClient {
  getMeta(): Promise<MetaResponse>;
  getAntigravityStatus(): Promise<{ running: RunningProcessInfo | null; config_missing?: boolean }>;
  getInitDefaults(): Promise<InitDefaultsResponse>;
  init(opts: InitOptions): Promise<{ job?: JobInfo } & Partial<InitResult>>;
  getConfig(): Promise<{ config_path: string; config: Config; entries: ConfigEntry[] }>;
  setConfig(key: string, value: string): Promise<ConfigMutationResult>;
  unsetConfig(key: string): Promise<ConfigMutationResult>;
  getStatus(noIgnore?: boolean): Promise<{ config_path: string; report: StatusReport }>;
  push(opts: PushOptions): Promise<{ report?: PushReport; job?: JobInfo }>;
  pull(opts: PullOptions): Promise<{ report?: PullReport; job?: JobInfo }>;
  listProjects(): Promise<{ config_dir: string; projects: ProjectListItem[] }>;
  mergeProjects(opts: MergeProjectsOptions): Promise<{ report?: MergeProjectsReport; job?: JobInfo }>;
  listBackups(): Promise<{ backup_dir: string; backups: BackupSummary[] }>;
  restoreBackup(target: string, keepCreated: boolean): Promise<{ job: JobInfo }>;
  readIgnore(local: boolean): Promise<IgnoreFileContent>;
  initIgnore(opts: { local: boolean; force?: boolean; locale?: string }): Promise<IgnoreFileContent>;
  saveIgnore(local: boolean, content: string): Promise<IgnoreValidationResult>;
  showIgnore(local?: boolean): Promise<IgnoreShowResult>;
  checkIgnore(req: IgnoreCheckRequest): Promise<CheckIgnoreReport>;
  listConversations(): Promise<{ conversations: ConvBrief[] }>;
  exportMarkdown(opts: ExportMarkdownOptions): Promise<{ job: JobInfo }>;
  getHelpMan(locale?: Locale): Promise<ManDocument>;
  runDoctor(): Promise<{ job: JobInfo }>;
  cancelJob(jobId: string): Promise<{ canceled: boolean }>;
  browseDir(path: string, showHidden: boolean): Promise<BrowseResult>;
  subscribeEvents(onEvent: (ev: SSEEvent) => void): () => void;
}

class HttpClient implements AgysyncClient {
  private async request<T>(method: string, url: string, body?: unknown): Promise<T> {
    const headers: Record<string, string> = {};
    if (method !== 'GET' && method !== 'HEAD') {
      headers['X-Agysync-CSRF'] = '1';
    }
    if (body !== undefined) {
      headers['Content-Type'] = 'application/json';
    }
    const resp = await fetch(url, {
      method,
      headers,
      credentials: 'same-origin',
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
    const text = await resp.text();
    let data: Record<string, unknown> = {};
    if (text) {
      try {
        data = JSON.parse(text) as Record<string, unknown>;
      } catch {
        data = { error: text };
      }
    }
    if (!resp.ok) {
      throw new ApiError(
        resp.status,
        String(data.code ?? 'http_error'),
        String(data.error ?? `HTTP ${resp.status}`),
        String(data.hint_code ?? ''),
        {
          source: typeof data.source === 'string' ? data.source : undefined,
          line: typeof data.line === 'number' ? data.line : undefined,
          detail: typeof data.detail === 'string' ? data.detail : undefined,
        }
      );
    }
    return data as T;
  }

  getMeta() {
    return this.request<MetaResponse>('GET', '/api/v1/meta');
  }

  getAntigravityStatus() {
    return this.request<{ running: RunningProcessInfo | null; config_missing?: boolean }>(
      'GET',
      '/api/v1/antigravity/status'
    );
  }

  getInitDefaults() {
    return this.request<InitDefaultsResponse>('GET', '/api/v1/init/defaults');
  }

  init(opts: InitOptions) {
    return this.request<{ job?: JobInfo } & Partial<InitResult>>('POST', '/api/v1/init', opts);
  }

  getConfig() {
    return this.request<{ config_path: string; config: Config; entries: ConfigEntry[] }>(
      'GET',
      '/api/v1/config'
    );
  }

  setConfig(key: string, value: string) {
    return this.request<ConfigMutationResult>('PUT', '/api/v1/config/key', { key, value });
  }

  unsetConfig(key: string) {
    return this.request<ConfigMutationResult>(
      'DELETE',
      `/api/v1/config/key?key=${encodeURIComponent(key)}`
    );
  }

  getStatus(noIgnore = false) {
    return this.request<{ config_path: string; report: StatusReport }>(
      'GET',
      `/api/v1/status?no_ignore=${noIgnore ? 'true' : 'false'}`
    );
  }

  push(opts: PushOptions) {
    return this.request<{ report?: PushReport; job?: JobInfo }>('POST', '/api/v1/push', opts);
  }

  pull(opts: PullOptions) {
    return this.request<{ report?: PullReport; job?: JobInfo }>('POST', '/api/v1/pull', opts);
  }

  listProjects() {
    return this.request<{ config_dir: string; projects: ProjectListItem[] }>(
      'GET',
      '/api/v1/projects'
    );
  }

  mergeProjects(opts: MergeProjectsOptions) {
    return this.request<{ report?: MergeProjectsReport; job?: JobInfo }>(
      'POST',
      '/api/v1/projects/merge',
      opts
    );
  }

  listBackups() {
    return this.request<{ backup_dir: string; backups: BackupSummary[] }>('GET', '/api/v1/backups');
  }

  restoreBackup(target: string, keepCreated: boolean) {
    return this.request<{ job: JobInfo }>('POST', '/api/v1/backups/restore', {
      target,
      keep_created: keepCreated,
    });
  }

  readIgnore(local: boolean) {
    return this.request<IgnoreFileContent>(
      'GET',
      `/api/v1/ignore?local=${local ? 'true' : 'false'}`
    );
  }

  initIgnore(opts: { local: boolean; force?: boolean; locale?: string }) {
    return this.request<IgnoreFileContent>('POST', '/api/v1/ignore/init', opts);
  }

  saveIgnore(local: boolean, content: string) {
    return this.request<IgnoreValidationResult>('PUT', '/api/v1/ignore', { local, content });
  }

  showIgnore(local = false) {
    return this.request<IgnoreShowResult>(
      'GET',
      `/api/v1/ignore/show?local=${local ? 'true' : 'false'}`
    );
  }

  checkIgnore(req: IgnoreCheckRequest) {
    return this.request<CheckIgnoreReport>('POST', '/api/v1/ignore/check', req);
  }

  listConversations() {
    return this.request<{ conversations: ConvBrief[] }>('GET', '/api/v1/conversations');
  }

  exportMarkdown(opts: ExportMarkdownOptions) {
    return this.request<{ job: JobInfo }>('POST', '/api/v1/export-md', opts);
  }

  getHelpMan(locale?: Locale) {
    const q = locale ? `?locale=${encodeURIComponent(locale)}` : '';
    return this.request<ManDocument>('GET', `/api/v1/help/man${q}`);
  }

  runDoctor() {
    return this.request<{ job: JobInfo }>('POST', '/api/v1/doctor', {});
  }

  cancelJob(jobId: string) {
    return this.request<{ canceled: boolean }>(
      'POST',
      `/api/v1/jobs/${encodeURIComponent(jobId)}/cancel`
    );
  }

  browseDir(path: string, showHidden: boolean) {
    const q = new URLSearchParams();
    if (path) q.set('path', path);
    q.set('show_hidden', showHidden ? 'true' : 'false');
    return this.request<BrowseResult>('GET', `/api/v1/fs/browse?${q.toString()}`);
  }

  subscribeEvents(onEvent: (ev: SSEEvent) => void): () => void {
    const es = new EventSource('/api/v1/events', { withCredentials: true });
    const types: SSEEvent['type'][] = [
      'connected',
      'heartbeat',
      'job_started',
      'job_progress',
      'job_warning',
      'doctor_item',
      'job_completed',
      'job_failed',
      'job_canceled',
    ];
    for (const type of types) {
      es.addEventListener(type, (msg: Event) => {
        try {
          const data = JSON.parse((msg as MessageEvent).data) as SSEEvent;
          onEvent(data);
        } catch {
          // Ignore malformed event payloads.
        }
      });
    }
    return () => {
      es.close();
    };
  }
}

// Phase 2 (Wails) can swap this instance for a WailsClient implementing AgysyncClient.
export const apiClient: AgysyncClient = new HttpClient();

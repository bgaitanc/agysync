export type Locale = 'en' | 'es';
export type ViewName =
  | 'dashboard'
  | 'projects'
  | 'export'
  | 'ignore'
  | 'backups'
  | 'doctor'
  | 'settings'
  | 'help';

export interface RunningProcessInfo {
  file: string;
  file_name: string;
  pid: number;
  http_port: number;
  reason_kind: 'pid' | 'port' | string;
  reason: string;
}

export interface JobInfo {
  id: string;
  op: string;
  status: 'running' | 'completed' | 'failed' | 'canceled';
  started_at: string;
  finished_at?: string;
  error?: string;
  hint_code?: string;
}

export interface ProgressEvent {
  phase?: string;
  message: string;
  current?: number;
  total?: number;
}

export interface WarningEvent {
  code: string;
  message: string;
  path?: string;
}

export interface SSEEvent<T = unknown> {
  type:
    | 'connected'
    | 'heartbeat'
    | 'job_started'
    | 'job_progress'
    | 'job_warning'
    | 'doctor_item'
    | 'job_completed'
    | 'job_failed'
    | 'job_canceled';
  job_id?: string;
  op?: string;
  payload?: T;
  timestamp: string;
}

export interface MetaResponse {
  version: string;
  goos: string;
  goarch: string;
  locale: Locale;
  config_exists: boolean;
  config_path: string;
  active_job: JobInfo | null;
}

export interface SyncOptions {
  include_step_outputs: boolean;
  include_thinking_in_md: boolean;
  max_file_size_mb: number;
  keep_pre_sync_backups: number;
  include_global_rules?: boolean;
  include_global_skills?: boolean;
  include_plugins_manifest?: boolean;
  include_mcp_config?: boolean;
}

export interface Config {
  machine_name: string;
  tags?: string[];
  language?: string;
  color?: string;
  gemini_dir?: string;
  antigravity_dir: string;
  config_dir: string;
  repo_path: string;
  remote_url: string;
  branch: string;
  backup_dir: string;
  roots: Record<string, string>;
  sync: SyncOptions;
  config_path?: string;
}

export interface ConfigEntry {
  key: string;
  value: string;
}

export interface RemoteMismatchInfo {
  repo_path: string;
  git_url: string;
  config_url: string;
  config_empty: boolean;
}

export interface ConfigMutationResult {
  config_path: string;
  config: Config;
  key: string;
  value: string;
  removed?: boolean;
  remote_mismatch?: RemoteMismatchInfo;
}

export interface InitOptions {
  language?: string;
  machine_name?: string;
  remote_url?: string;
  repo_path?: string;
  branch?: string;
  antigravity_dir?: string;
  config_dir?: string;
  extra_roots?: Record<string, string>;
  force?: boolean;
  clone_repo?: boolean;
}

export interface InitDefaultsResponse {
  config_path: string;
  config: Config;
  config_exists: boolean;
}

export interface InitResult {
  config_path: string;
  config: Config;
  repo_ready: boolean;
}

export interface ConvBrief {
  id: string;
  title: string;
  last_modified_time: string;
  step_count: number;
  project_id?: string;
  project_name?: string;
}

export interface CustStatusResult {
  local_rules?: string[];
  repo_rules?: string[];
  local_skills?: string[];
  repo_skills?: string[];
  pending_push_files: number;
  pending_pull_files: number;
  pending_prune_skills: number;
  pending_prune_files: number;
  filtered_skills: number;
  filtered_files: number;
  stale_ignored_in_repo: number;
  mcp_enabled: boolean;
  plugins_count: number;
}

export interface StatusReport {
  running?: RunningProcessInfo;
  repo_exists: boolean;
  repo_ignore_exists: boolean;
  local_ignore_exists: boolean;
  local_count: number;
  repo_count: number;
  only_local?: ConvBrief[];
  only_repo?: ConvBrief[];
  repo_newer?: ConvBrief[];
  local_newer?: ConvBrief[];
  synced_count: number;
  filtered_convs: number;
  filtered_projects: number;
  filtered_skills: number;
  filtered_files: number;
  stale_ignored_convs: number;
  stale_ignored_projects: number;
  stale_ignored_cust: number;
  pending_prune_convs: number;
  pending_prune_projects: number;
  pending_prune_skills: number;
  pending_prune_files: number;
  customizations?: CustStatusResult;
  unmapped_uris?: string[];
}

export interface PushOptions {
  only_uuid?: string;
  only_uuids?: string[];
  pretend?: boolean;
  no_git_push?: boolean;
  include_thinking?: boolean;
  force?: boolean;
  prune?: boolean;
  prune_ignored?: boolean;
  no_ignore?: boolean;
  commit_message?: string;
}

export interface PushReport {
  total_local: number;
  exported?: string[];
  skipped_unchanged?: string[];
  filtered_conversations: number;
  projects_exported: number;
  filtered_projects: number;
  pruned_conversations?: string[];
  pruned_projects?: string[];
  pruned_ignored_conversations?: string[];
  pruned_ignored_projects?: string[];
  customizations?: {
    rules_exported: number;
    skill_files_exported: number;
    mcp_exported: boolean;
    plugins_manifest_updated: boolean;
    pruned_skills?: string[];
    pruned_files?: string[];
    pruned_ignored_skills?: string[];
    pruned_ignored_files?: string[];
  };
  unmapped_uris?: string[];
  committed: boolean;
  pushed: boolean;
}

export interface PullOptions {
  only_uuid?: string;
  only_uuids?: string[];
  pretend?: boolean;
  no_backup?: boolean;
  force_overwrite?: boolean;
  refresh_hub_cache?: boolean;
  prune?: boolean;
  prune_ignored?: boolean;
  no_ignore?: boolean;
}

export interface PullConvAction {
  conversation_id: string;
  title: string;
  action: string;
  reason: string;
}

export interface PullReport {
  actions?: PullConvAction[];
  project_plan?: {
    new_projects?: Array<{ id: string; name: string }>;
    deduplicated?: Array<{ remote_id: string; local_id: string; name: string }>;
    renamed_projects?: Array<{ id: string; old_name: string; new_name: string }>;
    pruned_projects?: Array<{ id: string; name: string; skipped_local_newer?: boolean }>;
    pruned_ignored_projects?: Array<{ id: string; name: string }>;
  };
  customizations?: {
    imported_count: number;
    updated_count: number;
    pruned_count: number;
    pruned_ignored_count: number;
    skipped_count: number;
  };
  backup_path?: string;
  imported_count: number;
  updated_count: number;
  pruned_count: number;
  pruned_ignored_count: number;
  filtered_count: number;
  skipped_count: number;
  hub_cache_refreshed: boolean;
  unmapped_uris?: string[];
}

export interface ProjectListItem {
  id: string;
  name: string;
  file_path: string;
  folder_uris?: string[];
  canonical_key?: string;
  conversation_count: number;
  duplicate_folder: boolean;
}

export interface MergeProjectsOptions {
  source: string;
  target: string;
  new_name?: string;
  pretend?: boolean;
  no_backup?: boolean;
  no_repo_cleanup?: boolean;
}

export interface MergeProjectsReport {
  source_id: string;
  source_name: string;
  target_id: string;
  target_old_name: string;
  target_new_name: string;
  renamed_target: boolean;
  moved_conversations?: Array<{ id: string; title: string }>;
  backup_path?: string;
  hub_cache_refreshed: boolean;
  repo_project_removed: boolean;
  repo_tombstone_recorded: boolean;
}

export interface BackupSummary {
  timestamp: string;
  path: string;
  created_at: string;
  file_count: number;
}

export interface DoctorCheckItem {
  id: string;
  severity: 'ok' | 'warn' | 'error';
  message: string;
  detail?: string;
}

export interface DoctorReport {
  checks: DoctorCheckItem[];
  has_errors: boolean;
  has_warnings: boolean;
}

export interface DirEntry {
  name: string;
  path: string;
  hidden: boolean;
}

export interface BrowseResult {
  path: string;
  parent?: string;
  home_dir?: string;
  gemini_dir?: string;
  drives?: string[];
  entries: DirEntry[];
  show_hidden: boolean;
}

export interface IgnoreEnv {
  os: string;
  machine: string;
  tags?: string[];
}

export interface IgnoreRule {
  source: string;
  is_local: boolean;
  line: number;
  section: 'ignore' | 'only' | 'exclude' | string;
  expr_raw?: string;
  negated?: boolean;
  kind: 'project' | 'conv' | 'title' | 'path' | 'skill' | 'file' | string;
  pattern: string;
  raw: string;
}

export interface IgnoreFileContent {
  path: string;
  local: boolean;
  exists: boolean;
  content: string;
}

export interface IgnoreValidationResult {
  path: string;
  local: boolean;
  rule_count: number;
}

export interface IgnoreShowResult {
  env: IgnoreEnv;
  repo_path?: string;
  local_path?: string;
  repo_exists: boolean;
  local_exists: boolean;
  rules: IgnoreRule[];
}

export interface IgnoreCheckRequest {
  os?: string;
  machine?: string;
  tags?: string[];
  use_custom?: boolean;
  include_all?: boolean;
  filters?: string[];
}

export interface CheckIgnoreItem {
  kind: 'project' | 'conv' | 'skill' | 'file' | string;
  id: string;
  name: string;
  action: 'include' | 'out_of_scope' | 'ignore' | string;
  rule?: IgnoreRule;
  inherited_from?: string;
  in_local: boolean;
  in_repo: boolean;
}

export interface CheckIgnoreReport {
  env: IgnoreEnv;
  repo_ignore_path: string;
  repo_ignore_exists: boolean;
  local_ignore_path: string;
  local_ignore_exists: boolean;
  rule_count: number;
  items: CheckIgnoreItem[];
  stale_ignored_in_repo: number;
}

export interface ExportMarkdownOptions {
  out_dir: string;
  only_uuid?: string;
  only_uuids?: string[];
  include_thinking?: boolean;
  no_ignore?: boolean;
}

export interface ExportMarkdownResult {
  out_dir: string;
  files: string[];
  count: number;
}

export interface ManSpan {
  text: string;
  style: 'plain' | 'bold' | 'italic' | string;
}

export interface ManBlock {
  type: 'subheading' | 'paragraph' | 'definition' | 'code' | string;
  heading?: string;
  term?: ManSpan[];
  spans?: ManSpan[];
  lines?: string[];
}

export interface ManSection {
  id: string;
  heading: string;
  blocks: ManBlock[];
}

export interface ManDocument {
  locale: Locale | string;
  title: string;
  section: string;
  date?: string;
  source?: string;
  manual?: string;
  sections: ManSection[];
}

export class ApiError extends Error {
  status: number;
  code: string;
  hintCode: string;
  source?: string;
  line?: number;
  detail?: string;

  constructor(
    status: number,
    code: string,
    message: string,
    hintCode = '',
    extra?: { source?: string; line?: number; detail?: string }
  ) {
    super(message);
    this.status = status;
    this.code = code;
    this.hintCode = hintCode;
    this.source = extra?.source;
    this.line = extra?.line;
    this.detail = extra?.detail;
  }
}

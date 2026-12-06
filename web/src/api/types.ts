export type UserRole = 'admin' | 'operator' | 'viewer'

export interface SessionInfo {
  authenticated: boolean
  csrf?: string
  username?: string
  role?: UserRole
}

export interface DashboardStats {
  media: number
  jobs: number
  pending: number
  failed: number
}

export interface DashboardLibrarySummary {
  active_total: number
  movie_titles: number
  movie_files: number
  tv_shows: number
  tv_episodes: number
  other_files: number
  unavailable: number
}

export interface DashboardWork {
  key: string
  kind: 'movie' | 'tv' | 'other' | string
  tmdb_id?: number
  title: string
  year?: string
  category?: string
  output_path: string
  title_path?: string
  item_count: number
  latest_season?: number
  latest_episode?: number
  quality?: MediaQuality
  updated_at: string
}

export interface DashboardResponse {
  stats: DashboardStats
  cookie_ok: boolean
  library?: DashboardLibrarySummary
  recent_works?: DashboardWork[]
  playback_7d?: PlaybackStatsReport | null
  rate_limit?: PanRateLimitStatus | null
  failed_executions?: ExecutionStep[]
  recent_logs?: AuditLog[]
}

export interface PanAccountResponse {
  user_id?: number
  username?: string
  vip?: boolean
  vip_level?: number
  vip_expire?: number
  space_total?: number
  space_used?: number
  space_remain?: number
  updated_at?: string
}

export interface PanAccountState {
  userID: number
  username: string
  vip: string
  expire: string
  usedTB: number
  totalTB: number
  remainTB: number
  ready: boolean
  updated: string
}

export interface OpenOAuthStatus {
  authorized: boolean
  client_id: string
  expires_at?: number
}

export interface OpenDeviceCodeResponse {
  device_code: string
  user_code?: string
  verification_uri?: string
  expires_in?: number
  interval?: number
}

export interface TransferJob {
  id: string
  source: string
  sender?: string
  share_url?: string
  share_code?: string
  status: string
  stage_cid?: string
  tmdb_kind?: string
  tmdb_id?: number
  title?: string
  expected?: unknown
  actual?: unknown
  candidates?: unknown
  error?: string
  cleanup_at?: string
  created_at: string
  updated_at?: string
  duplicate?: boolean
  submission_message?: string
  share_update?: boolean
}

export interface MediaQuality {
  resolution?: number
  fps?: string
  hdr?: string
  codec?: string
  audio?: string
}

export interface OrganizationRecord {
  id: string
  task_id: string
  file_id?: string
  remote_id: string
  inbox_id?: string
  name: string
  source_path?: string
  output_path?: string
  mode?: string
  version_group?: string
  cloud_source_path?: string
  cloud_target_path?: string
  cloud_operation?: string
  kind?: string
  tmdb_id?: number
  season?: number
  episode?: number
  episode_end?: number
  quality?: MediaQuality
  status?: string
  error?: string
  updated_at?: string
}

export interface CloudProjection {
  record_count: number
  source_count: number
  target_count: number
  source_ready: boolean
  target_ready: boolean
  source_reason?: string
  target_reason?: string
  retryable: boolean
}

export interface JobPreviewResponse {
  job_id: string
  status: string
  title: string
  items: OrganizationRecord[]
  mode: string
  available: boolean
  message?: string
  projection?: CloudProjection
}

export interface SyncStatus {
  running: boolean
  mode?: string
  record_id?: string
  files: number
  created: number
  unavailable: number
  last_run?: string
  last_error?: string
}

export interface SyncRecord {
  id: string
  mode: string
  trigger: string
  library_cid: string
  status: string
  files: number
  created: number
  unavailable: number
  error?: string
  started_at: string
  finished_at?: string
}

export interface DeletionReview {
  id: string
  remote_id: string
  reason: string
  status: string
  updated_at: string
}

export interface ExecutionStep {
  id: string
  kind: string
  kind_label?: string
  status: string
  title?: string
  item?: string
  target_path?: string
  source?: string
  error?: string
  error_summary?: string
  updated_at: string
}

export interface DeletePreviewResponse {
  remote_id: string
  policy?: string
  output?: string
  source?: string
  cloud?: string
  retained?: string[]
  assets?: string[]
  digest: string
}

export interface TMDBCandidate {
  id: number
  kind: 'movie' | 'tv'
  title: string
  original_title?: string
  year?: number
  overview?: string
  poster_path?: string
  score?: number
}

export interface TMDBSeasonSummary {
  id?: number
  season_number: number
  name?: string
  episode_count?: number
  poster_path?: string
}

export interface TMDBEpisode {
  id?: number
  episode_number: number
  name?: string
  overview?: string
  air_date?: string
  still_path?: string
  vote_average?: number
}

export interface TMDBSeasonDetails {
  id?: number
  season_number: number
  name?: string
  poster_path?: string
  episode_count?: number
  episodes: TMDBEpisode[]
}

export interface TMDBDetails {
  id: number
  kind: 'movie' | 'tv'
  title: string
  original_title?: string
  year?: number
  date?: string
  release_date?: string
  first_air_date?: string
  overview?: string
  poster_path?: string
  backdrop_path?: string
  rating?: number
  genres?: string[]
  origin_countries?: string[]
  original_language?: string
  runtime?: number
  episode_count?: number
  seasons?: TMDBSeasonSummary[]
}

export interface OrganizePlanItem {
  media?: { remote_id: string; name: string }
  link?: { source_path?: string; output_path?: string; mode?: string; version_group?: string }
  retire?: string[]
  skip?: string
  upload_archive?: { relative?: string }
}

export interface OrganizePlanResponse {
  digest: string
  details?: TMDBDetails
  retire_policy?: string
  items: OrganizePlanItem[]
}

export interface CorrectionPreviewResponse {
  total: number
  already_correct: number
  digest: string
  cloud: boolean
  items: Array<{
    remote_id: string
    name: string
    season: number
    episode: number
    output: string
    skip?: string
  }>
}

export interface UploadConfig {
  enabled: boolean
  local_dir: string
  target_cid: string
  channel: 'auto' | 'open_oauth' | 'cookie'
  scan_interval_seconds: number
  stable_seconds: number
}

export interface UploadSession {
  id: string
  owner_username?: string
  filename: string
  safe_filename?: string
  total_size: number
  received_size: number
  sha256?: string
  target_cid?: string
  channel?: string
  final_path?: string
  status: string
  error?: string
  upload_task_id?: string
  created_at?: string
  updated_at?: string
  expires_at?: string
}

export interface UploadTask {
  id: string
  local_path?: string
  target_cid: string
  filename: string
  size: number
  sha1?: string
  channel: string
  status: string
  remote_id?: string
  pick_code?: string
  rapid?: boolean
  attempts?: number
  error?: string
  created_at: string
  updated_at?: string
  finished_at?: string
}

export interface PanEntry {
  id: string
  parent_id?: string
  name: string
  directory: boolean
  size?: number
  sha1?: string
  pick_code?: string
  updated_at?: string
}

export interface LocalFileEntry {
  name: string
  path: string
  directory: boolean
  size: number
  modified?: string
  symlink?: boolean
}

export interface FilePreviewResponse {
  digest: string
  changes: Array<{ source?: string; target?: string; name?: string; directory?: boolean }>
  affected?: Array<{ remote_id?: string; output_path?: string }>
}

export interface PlaybackDiagnoseResult {
  media_id?: string
  name?: string
  container?: string
  client?: string
  stage?: string
  redirect_ready?: boolean
  cdn_host?: string
  cache?: string
  attempts?: number
  probe_status?: number
  elapsed_ms?: number
  error?: string
  client_playback_verified?: boolean
  events?: PlaybackEvent[]
  [key: string]: unknown
}

export interface PlaybackEvent {
  time?: string
  created_at?: string
  timestamp?: string
  media_id?: string
  media_name?: string
  client?: string
  entry?: string
  stage?: string
  delivery?: string
  mode?: string
  cdn_host?: string
  cache?: string
  attempts?: number
  status?: number
  probe_status?: number
  position_ticks?: number
  play_method?: string
  updates?: number
  elapsed_ms?: number
  user_agent?: string
  error?: string
  detail?: string
  [key: string]: unknown
}

export interface AuditLog {
  id: number
  category: string
  level: string
  message: string
  media_name?: string
  created_at: string
}

export interface RecognitionCacheEntry {
  key: string
  kind: string
  label: string
  hits: number
  bytes?: number
  expires_at?: string
  last_used_at?: string
}

export interface OrganizationOptions {
  mode: 'copy' | 'hardlink' | 'symlink' | 'move'
  movie_version_policy: string
  tv_version_policy: string
  delete_policy: 'output' | 'local' | 'chain'
  retire_policy: 'output' | 'local' | 'chain'
  receive_cleanup_mode: 'disabled' | 'after_days'
  receive_cleanup_days: number
  movie_template: string
  tv_template: string
  episode_regex: string
}

export interface ClassificationRule {
  name: string
  enabled: boolean
  kind: 'movie' | 'tv'
  countries: string[]
  languages: string[]
  genres: number[]
  keyword: string
  target: string
}

export interface ClassificationConfig {
  movie_root: string
  tv_root: string
  rules: ClassificationRule[]
}

export interface DirectorySettings {
  inbox_cid: string
  library_cid: string
  strm_path: string
  pending_path: string
  gateway_url: string
  playback_port?: number
}

export interface JellyfinSettings {
  url: string
  api_key: string
  protocol: 'http' | 'https'
  host: string
  port: number
  base_path: string
}

export interface WeComSettings {
  enabled: boolean
  corp_id: string
  agent_id: string
  secret: string
  token: string
  encoding_aes_key: string
  callback_access_token: string
  callback_base_url: string
  share_enabled: boolean
  share_repeat_policy: 'updates' | 'skip'
  share_check_minutes: number
  menu_enabled: boolean
  menu_organize: boolean
  menu_full_sync: boolean
  menu_incremental_sync: boolean
  allow_users: string[]
  alert_users?: string[]
  alert_pan_auth?: boolean
  alert_playback_fail?: boolean
  alert_organize_fail?: boolean
  notify_ingest_done?: boolean
}

export interface ShareSubscription {
  id: string
  name: string
  share_url: string
  share_code?: string
  tmdb_kind?: string
  tmdb_id?: number
  interval_minutes: number
  enabled: boolean
  last_checked_at?: string
  last_new_count: number
  last_status: string
  last_message?: string
  last_job_id?: string
  created_at: string
  updated_at: string
}

export interface ScheduledJob {
  id: string
  name: string
  description: string
  category: string
  enabled: boolean
  interval_minutes: number
  min_interval: number
  max_interval: number
  running: boolean
  last_run_at?: string
  last_duration_ms: number
  last_status: string
  last_message?: string
  next_run_at?: string
}

export interface IngestWebhookSettings {
  enabled: boolean
  token: string
}

export interface OfflineTask {
  info_hash: string
  name: string
  size: number
  url: string
  status: number
  status_text: string
  percent: number
  peers: number
  rate_download: number
  left_time: number
  file_id?: string
  dir_id?: string
  added_at?: string
  updated_at?: string
}

export interface OfflineListResponse {
  tasks: OfflineTask[]
  total: number
  count: number
  page: number
  page_count: number
  quota: number
  default_cid?: string
}

export interface MissingEpisodeGroup {
  title: string
  tmdb_id: number
  season: number
  have_count: number
  max_episode: number
  missing: number[]
  folder_path?: string
}

export interface DeadSTRMEntry {
  media_id: string
  remote_id: string
  name: string
  strm_path: string
  output_path?: string
  reason: 'cloud_missing' | 'local_missing' | 'invalid_signature'
  reason_text: string
}

export interface DuplicateGroup {
  key: string
  kind: string
  tmdb_id: number
  title: string
  season?: number
  episode?: number
  items: Array<{
    remote_id: string
    output_path: string
    quality?: MediaQuality
    ingested_at?: string
  }>
}

export interface LibraryHealthReport {
  checked_at: string
  total_media: number
  total_links: number
  total_shows: number
  missing_episode_groups: number
  dead_count: number
  duplicate_groups: number
  missing_episodes: MissingEpisodeGroup[]
  dead_entries: DeadSTRMEntry[]
  duplicates: DuplicateGroup[]
}

export interface BackupSnapshot {
  name: string
  size: number
  created_at: string
  trigger: 'manual' | 'scheduled'
}

export interface CMSSettings {
  enabled: boolean
  origins: string[]
  strm_roots: string[]
  cookie: string
  legacy_enabled: boolean
  migration_read_only: boolean
  interval_ms: number
}

export interface CMSStatus {
  enabled?: boolean
  resolver_ready?: boolean
  legacy_enabled?: boolean
  legacy_listen?: string
  read_only_active?: boolean
  restart_required?: boolean
  imported?: number
  mode?: string
  cookie_configured?: boolean
}

export interface CMSScanItem {
  path: string
  name: string
  directory: boolean
  status: string
  pick_code?: string
  extension?: string
  nfo: boolean
  artwork: string[]
}

export interface CMSRecord {
  path: string
  root: string
  pick_code: string
  extension?: string
  status?: string
  imported_at?: string
}

export interface PlaybackSettings {
  public_url: string
  check_link: boolean
  prefetch_next?: boolean
  probe_interval_ms?: number
}

export interface PlaybackHistoryRecord {
  id: number
  media_id: string
  media_name?: string
  client: string
  mode: string
  status?: number
  cdn_host?: string
  cache?: string
  elapsed_ms?: number
  stage?: string
  created_at: string
}

export interface PlaybackStatsReport {
  days: number
  total_redirects: number
  total_starts: number
  failed_links: number
  success_rate: number
  cache_hit_rate: number
  avg_elapsed_ms: number
  clients: Array<{ client: string; count: number }>
  top_media: Array<{ media_id: string; media_name: string; count: number }>
  recent: PlaybackHistoryRecord[]
}

export interface PanRateLimitConfig {
  mutation_interval_ms: number
  download_interval_ms: number
  cooldown_seconds: number
}

export interface PanRateLimitStatus {
  config: PanRateLimitConfig
  in_cooldown: boolean
  cooldown_until?: string
  trigger_count: number
  last_reason?: string
}

export interface ProxySettings {
  enabled: boolean
  url: string
  username: string
  password: string
  tmdb: boolean
  images: boolean
  pan: boolean
  wecom: boolean
  jellyfin: boolean
  bypass_private: boolean
  bypass: string[]
}

export interface LoggingSettings {
  days: number
  max_entries: number
  level: 'debug' | 'info' | 'warning' | 'error'
  max_bytes: number
}

export interface RecognitionSettings {
  enabled: boolean
  ttl_days: number
  max_entries: number
  max_bytes: number
}

export interface ManagedUser {
  username: string
  role: UserRole
  enabled: boolean
  created_at?: string
  updated_at?: string
}

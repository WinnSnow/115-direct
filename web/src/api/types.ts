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
  collection_id?: string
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
  candidates?: TMDBCandidate[]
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
  match_hint?: { title: string; kind?: 'movie' | 'tv'; season?: number; year?: number }
  candidates?: TMDBCandidate[]
  quality?: MediaQuality
  status?: string
  error?: string
  updated_at?: string
}

export type RescrapeSelection = { paths: string[] } | { remote_ids: string[] }
export type RescrapeScope = 'selection' | 'season' | 'title'
export type RescrapeMode = 'refresh' | 'missing_images'

export interface RescrapePreview {
  digest: string
  titles: number
  seasons: number
  files: number
  names: string[]
  can_expand: boolean
  title_files: boolean
  season_files: boolean
}

export interface RescrapeJob {
  id: string
  status: string
  source?: 'scrape' | 'rescrape' | 'auto'
  updated_at?: string
  title?: string
  error?: string
  result?: {
    total?: number
    current?: string
    stage?: string
    jellyfin?: string
    files: number
    nfos: number
    images: number
    unchanged: number
    protected: number
    missing_images: number
    failed_images: number
  }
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
  job_id?: string
  job_source?: string
  error?: string
  error_summary?: string
  suggestion?: string
  retryable?: boolean
  detail_lines?: string[]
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
  reasons?: string[]
}

export interface TMDBSeasonSummary {
  id?: number
  season_number: number
  name?: string
  air_date?: string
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
    episode_end?: number
    output: string
    archive?: string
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

export interface UploadProgress {
  stage: 'queued' | 'checking' | 'transferring' | 'confirming' | 'registering' | 'completed' | 'failed' | 'registration_failed'
  method?: 'rapid' | 'multipart' | 'direct' | 'mixed'
  channel?: string
  uploaded_bytes: number
  total_bytes: number
  bytes_per_second: number
  completed_files: number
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
  upload_progress?: UploadProgress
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
  reason?: string
  retry_after?: number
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
  receive_cleanup_mode: 'disabled' | 'immediate' | 'after_days'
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

export interface WeComExtraApp {
  id: string
  name: string
  mode?: 'push_only' | 'bidirectional' | 'cms_forward'
  enabled: boolean
  corp_id: string
  agent_id?: string
  secret?: string
  forward_url?: string
  disable_menu_sync?: boolean
  callback_enabled?: boolean
  token?: string
  encoding_aes_key?: string
  callback_access_token?: string
  callback_base_url?: string
  share_enabled?: boolean
  share_repeat_policy?: 'updates' | 'skip'
  share_check_minutes?: number
  menu_enabled?: boolean
  menu_organize?: boolean
  menu_full_sync?: boolean
  menu_incremental_sync?: boolean
  allow_users?: string[]
  alert_users?: string[]
  alert_pan_auth?: boolean
  alert_playback_fail?: boolean
  alert_organize_fail?: boolean
  notify_ingest_done?: boolean
  alert_download_fail?: boolean
  notify_qb_download_done?: boolean
  notify_qb_upload_done?: boolean
}

export interface WeComAppInfo {
  id: string
  name: string
  corp_id: string
  agent_id: string
  enabled: boolean
  callback_enabled: boolean
  is_primary: boolean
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
  alert_download_fail?: boolean
  notify_qb_download_done?: boolean
  notify_qb_upload_done?: boolean
  extra_apps?: WeComExtraApp[]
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
  lookback_days?: number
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

export type OfflineStatusFilter = 'active' | 'completed' | 'failed' | 'all'

export interface OfflineTaskCounts {
  all: number
  active: number
  completed: number
  failed: number
}

export interface OfflineListResponse {
  tasks: OfflineTask[]
  total: number
  filtered_total?: number
  count: number
  page: number
  page_count: number
  quota: number
  default_cid?: string
  status?: OfflineStatusFilter
  counts?: OfflineTaskCounts
  truncated?: boolean
}

export type QBTaskStatusFilter = 'downloading' | 'uploading' | 'uploaded' | 'cleaned' | 'failed' | 'all'

export interface QBConfig {
  enabled: boolean
  url: string
  username: string
  password?: string
  has_password?: boolean
  tag: string
  category: string
  remote_download_dir: string
  local_download_dir: string
  auto_upload: boolean
  cleanup_after_hours: number
  fallback_from_115: boolean
  fallback_after_minutes: number
}

export interface QBHealthResult {
  ok: boolean
  version?: string
  tag?: string
  category?: string
  local_dir?: string
  local_dir_ok: boolean
  local_dir_message?: string
  active_torrents: number
  error?: string
}

export interface QBTask {
  hash: string
  title: string
  source?: string
  subscription_id?: string
  tag: string
  category?: string
  remote_path?: string
  local_path?: string
  target_cid?: string
  size_bytes: number
  progress: number
  qb_state?: string
  dlspeed: number
  upspeed: number
  ratio: number
  status: 'downloading' | 'uploading' | 'uploaded' | 'cleaned' | 'failed'
  upload_task_ids?: string[]
  upload_progress?: UploadProgress
  uploaded_files: number
  total_files: number
  error?: string
  completed_at?: string
  uploaded_at?: string
  cleanup_at?: string
  cleaned_at?: string
  created_at: string
  updated_at: string
}

export interface QBTaskCounts {
  all: number
  downloading: number
  uploading: number
  uploaded: number
  cleaned: number
  failed: number
}

export interface QBTaskListResponse {
  tasks: QBTask[]
  counts: QBTaskCounts
  status?: QBTaskStatusFilter
  config?: QBConfig
  sync_error?: string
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

export interface RSSSourceMeta {
  id: string
  name: string
  category: 'anime' | 'general' | 'tv'
  description: string
  supports_search: boolean
  default_enabled: boolean
}

export interface RSSParsedRelease {
  group?: string
  raw_season?: number
  raw_episode?: number
  raw_episode_end?: number
  raw_episode_label?: string
  season?: number
  season_end?: number
  episode?: number
  episode_end?: number
  episode_count?: number
  mapped?: boolean
  has_episode: boolean
  is_batch: boolean
  is_season_pack?: boolean
  is_non_video?: boolean
  episode_label?: string
  detected_year?: number
  quality: MediaQuality
  quality_label?: string
}

export interface RSSCustomFeed {
  id: string
  name: string
  url: string
  enabled: boolean
  default_enabled: boolean
  strip_trackers: boolean
  has_secret_url?: boolean
}

export interface RSSCustomFeedHealth {
  ok: boolean
  id?: string
  name?: string
  url?: string
  count: number
  direct_hash_count: number
  deferred_count: number
  elapsed_ms: number
  sample_titles?: string[]
  error?: string
}

export interface RSSExternalSourcesConfig {
  pansou_enabled: boolean
  pansou_url: string
  pansou_token?: string
  tg_channels: string[]
  custom_feeds?: RSSCustomFeed[]
  ad_block_words: string[]
  cms_enabled?: boolean
  cms_mode?: 'wecom_forward' | 'open_api'
  cms_url?: string
  cms_token?: string
  cms_forward_url?: string
  cms_wecom_corp_id?: string
  cms_wecom_token?: string
  cms_wecom_aes_key?: string
  cms_auto_sync_enabled?: boolean
  cms_jellyfin_url?: string
  cms_jellyfin_api_key?: string
}

export type CMSSyncConfig = Required<Pick<RSSExternalSourcesConfig, Extract<keyof RSSExternalSourcesConfig, `cms_${string}`>>>

export interface CMSSyncTask {
  id: string
  title: string
  source: string
  status: string
  message: string
  file_count: number
  attempts: number
  next_at?: string
  created_at: string
  updated_at: string
}

export interface CMSJellyfinHealth {
  ok: boolean
  url: string
  server_name?: string
  version?: string
  movie_count?: number
  series_count?: number
  episode_count?: number
  latency_ms?: number
  message?: string
  error?: string
}

export interface PanSouHealth {
  ok: boolean
  url: string
  channels_count: number
  plugin_count: number
  error?: string
}

export interface CMSPushHealth {
  ok: boolean
  mode?: string
  url: string
  status_code?: number
  latency_ms?: number
  total_records?: number
  message?: string
  error?: string
}

export interface CMSPushItemResult {
  title: string
  url: string
  ok: boolean
  status?: string
  message?: string
  error?: string
}

export interface CMSPushSummary {
  ok: boolean
  mode?: string
  submitted: number
  failed: number
  results: CMSPushItemResult[]
}

export interface RSSShareCheckStatus {
  info_hash: string
  alive: boolean
  reason?: string
  title?: string
  top_names?: string[]
  child_names?: string[]
  detected_resolution?: number
  children_probed?: boolean
  probed_episodes?: Array<{ season: number; episode: number }>
  probed_episodes_complete?: boolean
  checked_at: string
}

export interface RSSInspectFile {
  path: string
  name: string
  size_bytes?: number
  is_video: boolean
  season?: number
  episode?: number
  episode_end?: number
}

export interface RSSInspectResult {
  info_hash: string
  kind: 'magnet' | 'share115'
  alive?: boolean
  reason?: string
  root_name?: string
  total_files: number
  video_files: number
  total_size_bytes?: number
  episode_summary?: string
  episode_count?: number
  probed_episodes?: Array<{ season: number; episode: number }>
  probed_episodes_complete?: boolean
  detected_resolution?: number
  files: RSSInspectFile[]
  truncated?: boolean
}

export interface RSSSearchItem {
  kind?: 'magnet' | 'share115'
  info_hash: string
  title: string
  subtitle?: string
  indexer?: string
  detail_url?: string
  magnet?: string
  deferred_torrent?: boolean
  is_private_torrent?: boolean
  can_inspect_files?: boolean
  share_url?: string
  share_code?: string
  link?: string
  sources: string[]
  source_names: string[]
  pub_date?: string
  size_bytes?: number
  seeders?: number
  peers?: number
  leechers?: number
  grabs?: number
  download_volume_factor?: number
  upload_volume_factor?: number
  tmdb_hint_kind?: string
  tmdb_hint_id?: number
  parsed: RSSParsedRelease
  year_mismatch?: boolean
  matched: boolean
  filter_reason?: string
  library_status: 'new' | 'in_library' | 'upgrade' | 'seen_hash'
  library_note?: string
  actionable: boolean
}

export interface RSSSeasonDigest {
  season: number
  count: number
  max_episode: number
  episodes: number[]
}

export interface RSSLibrarySummary {
  tmdb_kind: string
  tmdb_id: number
  total_episodes: number
  has_movie?: boolean
  movie_count?: number
  movie_best_quality?: string
  seasons?: RSSSeasonDigest[]
}

export interface RSSSourceStatus {
  id: string
  name: string
  ok: boolean
  count: number
  elapsed_ms: number
  error?: string
}

export interface RSSAutoAlignMapping {
  source_season: number
  target_season: number
  episode_offset: number
  matched_count: number
  total_dated: number
  sample?: string
  method: string
}

export interface RSSSearchResult {
  items: RSSSearchItem[]
  groups: Array<{ name: string; count: number }>
  stats: {
    total: number
    matched: number
    filtered: number
    actionable: number
    in_library: number
    upgrade: number
    seen: number
  }
  source_results: RSSSourceStatus[]
  library_summary?: RSSLibrarySummary
  matched_tmdb?: TMDBCandidate
  tmdb_candidates?: TMDBCandidate[]
  auto_align?: RSSAutoAlignMapping[]
  tmdb_seasons?: number[]
}

export interface RSSEpisodeProgressItem {
  episode: number
  status: 'organized' | 'organizing' | 'downloading' | 'failed' | 'skipped' | 'missing' | 'unaired'
  quality?: string
  title?: string
  error?: string
  offline_percent?: number
  offline_speed?: number
  offline_peers?: number
  offline_status_text?: string
}

export interface RSSSeasonProgress {
  season: number
  total_known: number
  tmdb_episode_count?: number
  unaired_count?: number
  organized_count: number
  organizing_count: number
  downloading_count: number
  failed_count: number
  skipped_count: number
  missing_count: number
  latest_organized: number
  organized_ranges?: string
  active_ranges?: string
  missing_ranges?: string
  episodes?: RSSEpisodeProgressItem[]
}

export interface RSSSubscriptionProgress {
  lifecycle: 'subscribing' | 'incomplete' | 'completed'
  catalog_pending?: boolean
  tmdb_status?: string
  tmdb_ended?: boolean
  tmdb_total_episodes?: number
  tmdb_aired_episodes?: number
  next_episode_text?: string
  poster_url?: string
  total_episodes: number
  organized_episodes: number
  organizing_episodes: number
  downloading_episodes: number
  failed_episodes: number
  missing_episodes: number
  failed_link_count: number
  offline_avg_percent?: number
  offline_total_speed?: number
  latest_episode_label?: string
  latest_organized_label?: string
  organized_summary?: string
  active_summary?: string
  missing_summary?: string
  seasons?: RSSSeasonProgress[]
}

export interface RSSSubscription {
  id: string
  name: string
  query: string
  sources: string[]
  custom_url?: string
  include_keywords: string[]
  exclude_keywords: string[]
  groups: string[]
  min_resolution: number
  exclude_batch: boolean
  include_regex?: string
  exclude_regex?: string
  tmdb_kind?: string
  tmdb_id?: number
  tmdb_title?: string
  source_season?: number
  season?: number
  episode_offset?: number
  skip_in_library: boolean
  allow_upgrade: boolean
  skip_watched_upgrade?: boolean
  auto_organize: boolean
  target_cid?: string
  delivery_target?: '115' | 'both' | 'cms'
  interval_minutes: number
  smart_schedule?: boolean
  enabled: boolean
  last_checked_at?: string
  last_new_count: number
  last_status: string
  last_message?: string
  created_at: string
  updated_at: string
  downloading_count?: number
  organized_count?: number
  tracked_count?: number
  progress?: RSSSubscriptionProgress
  schedule?: RSSSubscriptionSchedule
}

export interface RSSSubscriptionSchedule {
  mode: 'smart_waiting' | 'smart_window' | 'smart_backoff' | 'smart_upgrade' | 'smart_tba' | 'completed' | 'fixed' | 'paused'
  due: boolean
  next_check_at?: string
  next_air_date?: string
  next_air_label?: string
  reason?: string
}

export interface RSSItemRecord {
  id: string
  subscription_id: string
  info_hash: string
  title: string
  magnet: string
  source?: string
  season?: number
  episode?: number
  episode_end?: number
  quality_label?: string
  status: 'skipped' | 'queued' | 'downloading' | 'completed' | 'organizing' | 'organized' | 'failed' | 'qb_handed_off'
  stage_cid?: string
  job_id?: string
  error?: string
  pub_date?: string
  created_at: string
  updated_at: string
  offline_percent?: number
  offline_speed?: number
  offline_peers?: number
  offline_status_text?: string
}

export interface CreatedPan115Share {
  share_code: string
  receive_code: string
  share_url: string
  share_title?: string
  share_duration: number
  file_count?: number
  total_size?: number
  warning?: string
}

export interface RSSCheckSummary {
  subscription?: RSSSubscription
  fetched: number
  matched: number
  submitted: number
  skipped_library: number
  skipped_seen: number
  failed: number
  items?: RSSItemRecord[]
  error?: string
}

export interface RSSOfflineSyncSummary {
  checked: number
  queued_jobs: number
  organized: number
  completed: number
  failed: number
}

export type DiscoverSourceId =
  | 'tmdb_cn_tv'
  | 'tmdb_on_the_air'
  | 'tmdb_trending_tv'
  | 'tmdb_us_tv'
  | 'tmdb_jpkr_tv'
  | 'tmdb_anime'
  | 'tmdb_trending_movie'
  | 'tmdb_now_playing'
  | 'douban_tv'
  | 'douban_tv_hot'
  | 'douban_movie'
  | 'douban_movie_top'

export interface DiscoverMediaItem {
  source: 'tmdb' | 'douban'
  kind: 'tv' | 'movie'
  tmdb_id?: number
  douban_id?: string
  imdb_id?: string
  title: string
  original_title?: string
  year?: number
  date?: string
  rating?: number
  douban_rating?: number
  overview?: string
  subtitle?: string
  episodes_info?: string
  poster_path?: string
  poster_url?: string
  douban_url?: string
  subscribed?: boolean
  subscription_id?: string
  subscription_lifecycle?: 'subscribing' | 'incomplete' | 'completed'
  library_episodes?: number
  library_in_lib?: boolean
}

export interface DiscoverMediaResponse {
  source: string
  query?: string
  page?: number
  has_more?: boolean
  total?: number
  items: DiscoverMediaItem[]
  fallback_message?: string
}

export interface DiscoverEpisodeBrief {
  season_number: number
  episode_number: number
  name?: string
  air_date?: string
  episode_type?: string
}

export interface DiscoverSeasonSummary {
  id: number
  season_number: number
  name: string
  episode_count: number
  air_date?: string
  poster_path?: string
  overview?: string
}

export interface DiscoverExistingSub {
  id: string
  name: string
  season: number
  lifecycle: 'subscribing' | 'incomplete' | 'completed'
  enabled: boolean
}

export interface DiscoverMediaDetail {
  kind: 'tv' | 'movie'
  tmdb_id?: number
  douban_id?: string
  imdb_id?: string
  douban_url?: string
  douban_rating?: number
  title: string
  original_title?: string
  year?: number
  date?: string
  rating?: number
  runtime?: number
  genres?: string[]
  overview?: string
  poster_url?: string
  backdrop_url?: string
  status?: string
  tmdb_ended?: boolean
  in_production?: boolean
  episode_count?: number
  last_episode_to_air?: DiscoverEpisodeBrief | null
  next_episode_to_air?: DiscoverEpisodeBrief | null
  seasons?: DiscoverSeasonSummary[]
  aka?: string[]
  library_by_season?: Record<string, number>
  library_total_episodes?: number
  library_in_lib?: boolean
  existing_subscriptions?: DiscoverExistingSub[]
  suggested_query: string
  suggested_season?: number
  tmdb_resolved: boolean
}

export interface JobContextStageItem {
  id?: string
  name: string
  directory: boolean
  size?: number
}

export interface JobContextFile {
  remote_id?: string
  name: string
  size?: number
  remote_path?: string
  source_path?: string
  output_path?: string
  season?: number
  episode?: number
  published: boolean
}

export interface JobContextRSS {
  subscription_id?: string
  subscription_name?: string
  item_id?: string
  item_title?: string
  season?: number
  episode?: number
}

export interface JobContextDiagnosis {
  category: 'possible_mismatch' | 'missing_episode' | 'pending_conflict' | 'match_ambiguous' | 'error'
  summary: string
  suggested_query?: string
  suggested_kind?: string
  can_delete_library_files: boolean
  unorganized_file_count: number
}

export interface JobContext {
  job: TransferJob
  stage_items: JobContextStageItem[]
  files: JobContextFile[]
  placement_path?: string
  rss?: JobContextRSS
  diagnosis: JobContextDiagnosis
}

export interface DismissJobResult {
  job?: TransferJob
  deleted_cloud_files: number
  deleted_local_strms: number
  deleted_empty_dirs: number
  deleted_inbox_folder: boolean
  updated_rss_item: boolean
}

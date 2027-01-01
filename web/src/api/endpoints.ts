import type { QueueQuery, QueueStats } from '../utils/queuePage'
import { ApiError, apiRequest, rawFetch } from './client'
import type {
  AuditLog,
  BackupSnapshot,
  ClassificationConfig,
  CMSJellyfinHealth,
  CMSPushHealth,
  CMSPushSummary,
  CMSRecord,
  CMSScanItem,
  CMSSettings,
  CMSStatus,
  CMSSyncConfig,
  CMSSyncTask,
  CorrectionPreviewResponse,
  CreatedPan115Share,
  DashboardResponse,
  DeletePreviewResponse,
  DeletionReview,
  DirectorySettings,
  DismissJobResult,
  ExecutionStep,
  FilePreviewResponse,
  IngestWebhookSettings,
  JellyfinSettings,
  JobContext,
  JobPreviewResponse,
  LibraryHealthReport,
  LocalFileEntry,
  LoggingSettings,
  ManagedUser,
  OfflineListResponse,
  OfflineStatusFilter,
  OpenDeviceCodeResponse,
  OpenOAuthStatus,
  OrganizationOptions,
  OrganizationRecord,
  OrganizePlanResponse,
  PanAccountResponse,
  PanEntry,
  PanRateLimitStatus,
  DiscoverMediaDetail,
  DiscoverMediaResponse,
  PanSouHealth,
  PlaybackDiagnoseResult,
  PlaybackEvent,
  PlaybackSettings,
  PlaybackStatsReport,
  ProxySettings,
  QBConfig,
  QBHealthResult,
  QBTask,
  QBTaskListResponse,
  QBTaskStatusFilter,
  RecognitionCacheEntry,
  RecognitionSettings,
  RescrapeJob,
  RescrapeMode,
  RescrapePreview,
  RescrapeScope,
  RescrapeSelection,
  RSSCheckSummary,
  RSSCustomFeedHealth,
  RSSExternalSourcesConfig,
  RSSInspectResult,
  RSSItemRecord,
  RSSOfflineSyncSummary,
  RSSSearchResult,
  RSSShareCheckStatus,
  RSSSourceMeta,
  RSSSubscription,
  ScheduledJob,
  SessionInfo,
  ShareSubscription,
  SyncRecord,
  SyncStatus,
  TMDBCandidate,
  TMDBDetails,
  TMDBSeasonDetails,
  TransferJob,
  UploadConfig,
  UploadSession,
  UploadTask,
  UserRole,
  WeComAppInfo,
  WeComSettings,
} from './types'

const qs = (params: Record<string, string | number | boolean | undefined | null>) => {
  const sp = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== '') sp.set(k, String(v))
  }
  const s = sp.toString()
  return s ? `?${s}` : ''
}

export const authApi = {
  session: () => apiRequest<SessionInfo>('/api/v1/session'),
  login: (username: string, password: string) =>
    apiRequest<SessionInfo>('/api/v1/session/login', { method: 'POST', body: JSON.stringify({ username, password }) }),
  logout: () => apiRequest<{ ok: boolean }>('/api/v1/session/logout', { method: 'POST', body: '{}' }),
  changePassword: (old_password: string, new_password: string) =>
    apiRequest<{ ok: boolean }>('/api/v1/account/password', { method: 'POST', body: JSON.stringify({ old_password, new_password }) }),
  listUsers: () => apiRequest<{ items: ManagedUser[] }>('/api/v1/users'),
  createUser: (username: string, password: string, role: UserRole) =>
    apiRequest<{ ok: boolean }>('/api/v1/users', { method: 'POST', body: JSON.stringify({ username, password, role }) }),
  updateUser: (username: string, payload: { role?: UserRole; enabled?: boolean; password?: string }) =>
    apiRequest<{ ok: boolean }>(`/api/v1/users/${encodeURIComponent(username)}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteUser: (username: string) =>
    apiRequest<{ ok: boolean }>(`/api/v1/users/${encodeURIComponent(username)}`, { method: 'DELETE', body: '{}' }),
}

export const panApi = {
  dashboard: () => apiRequest<DashboardResponse>('/api/v1/dashboard'),
  account: (refresh = false) => apiRequest<PanAccountResponse>(`/api/v1/115/account${refresh ? '?refresh=1' : ''}`),
  check: () => apiRequest<{ ok: boolean }>('/api/v1/115/check', { method: 'POST', body: '{}' }),
  saveCookie: (cookie: string) => apiRequest<{ ok: boolean }>('/api/v1/115/cookie', { method: 'POST', body: JSON.stringify({ cookie }) }),
  startQR: (app = '') =>
    apiRequest<{ id: string; png_data: string }>('/api/v1/115/qr', {
      method: 'POST',
      body: JSON.stringify(app ? { app } : {}),
    }),
  pollQR: (id: string) => apiRequest<{ state: string; cookie?: string }>(`/api/v1/115/qr/${encodeURIComponent(id)}`),
  openOAuthStatus: () => apiRequest<OpenOAuthStatus>('/api/v1/115/open/oauth'),
  saveOpenOAuth: (payload: { client_id: string; access_token: string; refresh_token?: string; expires_at?: number }) =>
    apiRequest<OpenOAuthStatus & { ok: boolean }>('/api/v1/115/open/oauth', { method: 'PUT', body: JSON.stringify(payload) }),
  deleteOpenOAuth: () => apiRequest<{ ok: boolean; authorized: boolean }>('/api/v1/115/open/oauth', { method: 'DELETE', body: '{}' }),
  startOpenOAuthDevice: (client_id: string) =>
    apiRequest<OpenDeviceCodeResponse>('/api/v1/115/open/oauth/device', { method: 'POST', body: JSON.stringify({ client_id }) }),
  exchangeOpenOAuthDevice: (client_id: string, device_code: string) =>
    apiRequest<OpenOAuthStatus & { ok: boolean }>('/api/v1/115/open/oauth/device/token', {
      method: 'POST',
      body: JSON.stringify({ client_id, device_code }),
    }),
  rateLimitStatus: () => apiRequest<PanRateLimitStatus>('/api/v1/115/ratelimit'),
  clearCooldown: () => apiRequest<PanRateLimitStatus>('/api/v1/115/ratelimit/clear', { method: 'POST', body: '{}' }),
}

export const ingestApi = {
  listJobs: () => apiRequest<{ items: TransferJob[] }>('/api/v1/transfers'),
  createJob: (payload: { url: string; code?: string; tmdb_kind?: string; tmdb_id?: number }) =>
    apiRequest<TransferJob>('/api/v1/transfers', { method: 'POST', body: JSON.stringify(payload) }),
  jobPreview: (id: string) => apiRequest<JobPreviewResponse>(`/api/v1/organize/jobs/${encodeURIComponent(id)}/preview`),
  jobContext: (id: string) => apiRequest<JobContext>(`/api/v1/organize/jobs/${encodeURIComponent(id)}/context`),
  confirmJob: (
    id: string,
    kind: string,
    tmdbID: number,
    opts?: { season?: number; episode?: number; episode_end?: number; allow_special?: boolean; allow_multi?: boolean },
  ) =>
    apiRequest<{ ok: boolean; job?: TransferJob }>(`/api/v1/organize/jobs/${encodeURIComponent(id)}/confirm`, {
      method: 'POST',
      body: JSON.stringify({ kind, id: tmdbID, ...(opts || {}) }),
    }),
  dismissJob: (id: string, opts?: { delete_library_files?: boolean; delete_inbox?: boolean; reason?: string }) =>
    apiRequest<{ ok: boolean; result?: DismissJobResult }>(`/api/v1/organize/jobs/${encodeURIComponent(id)}/dismiss`, {
      method: 'POST',
      body: JSON.stringify(opts || {}),
    }),
  retryJob: (id: string) => apiRequest<{ ok: boolean }>(`/api/v1/organize/jobs/${encodeURIComponent(id)}/retry`, { method: 'POST', body: '{}' }),
  organizeReceived: (full: boolean) =>
    apiRequest<{ queued?: number; requeued?: number; skipped?: number; needs_confirmation?: number }>(
      full ? '/api/v1/organize/received/full' : '/api/v1/organize/received',
      { method: 'POST', body: '{}' },
    ),
  cleanupReceived: () =>
    apiRequest<{ enabled?: boolean; days?: number; removed?: number; skipped?: number }>('/api/v1/organize/received/cleanup', {
      method: 'POST',
      body: '{}',
    }),
  reconcileLibrary: () =>
    apiRequest<{ created?: number; moved?: number; skipped?: number }>('/api/v1/organize/library/reconcile', {
      method: 'POST',
      body: '{}',
    }),
  // Uploads
  listUploads: (status = 'all', limit = 200, offset = 0) =>
    apiRequest<{ items: UploadTask[]; counts: Record<'all' | 'active' | 'completed' | 'failed', number> }>(
      `/api/v1/uploads${qs({ status, limit, offset })}`,
    ),
  retryUpload: (id: string) => apiRequest<UploadTask>(`/api/v1/uploads/${encodeURIComponent(id)}/retry`, { method: 'POST', body: '{}' }),
  listUploadSessions: () => apiRequest<{ items: UploadSession[] }>('/api/v1/upload/sessions'),
  getUploadSession: (id: string) => apiRequest<UploadSession>(`/api/v1/upload/sessions/${encodeURIComponent(id)}`),
  createUploadSession: (payload: { filename: string; size: number; target_cid?: string; channel?: string; sha256?: string }) =>
    apiRequest<UploadSession>('/api/v1/upload/sessions', { method: 'POST', body: JSON.stringify(payload) }),
  headUploadSession: (id: string) => rawFetch(`/api/v1/upload/sessions/${encodeURIComponent(id)}`, { method: 'HEAD', headers: { 'Tus-Resumable': '1.0.0' } }),
  patchUploadSession: (id: string, offset: number, chunk: Blob) =>
    rawFetch(`/api/v1/upload/sessions/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      headers: {
        'Tus-Resumable': '1.0.0',
        'Upload-Offset': String(offset),
        'Upload-Chunk-Length': String(chunk.size),
        'Content-Type': 'application/offset+octet-stream',
      },
      body: chunk,
    }),
  completeUploadSession: (id: string) =>
    apiRequest<UploadSession>(`/api/v1/upload/sessions/${encodeURIComponent(id)}/complete`, { method: 'POST', body: '{}' }),
  cancelUploadSession: (id: string) =>
    rawFetch(`/api/v1/upload/sessions/${encodeURIComponent(id)}`, { method: 'DELETE', body: '{}' }),
  getUploadSettings: () => apiRequest<UploadConfig>('/api/v1/upload/settings'),
  putUploadSettings: (cfg: UploadConfig) => apiRequest<UploadConfig>('/api/v1/upload/settings', { method: 'PUT', body: JSON.stringify(cfg) }),
  // Sync
  syncStatus: () => apiRequest<SyncStatus>('/api/v1/sync/status'),
  runSync: (full: boolean) =>
    apiRequest<{ queued: boolean }>(full ? '/api/v1/sync/full' : '/api/v1/sync/incremental', { method: 'POST', body: '{}' }),
  syncRecords: (params: { limit?: number; offset?: number; q?: string; status?: string }) =>
    apiRequest<{ items: SyncRecord[]; total: number }>(`/api/v1/records/sync${qs(params)}`),
}

export const organizeApi = {
  records: (params: { limit?: number; offset?: number; q?: string; status?: string }) =>
    apiRequest<{ items: OrganizationRecord[]; total: number }>(`/api/v1/records/organization${qs(params)}`),
  retryRecord: (id: string, payload?: { kind?: string; id?: number }) =>
    apiRequest<{ ok: boolean; job?: TransferJob }>(`/api/v1/records/organization/${encodeURIComponent(id)}/retry`, {
      method: 'POST',
      body: JSON.stringify(payload || {}),
    }),
  queueLocal: (full: boolean) =>
    apiRequest<{ queued?: number; requeued?: number; skipped?: number }>(
      full ? '/api/v1/organize/local/queue/full' : '/api/v1/organize/local/queue',
      { method: 'POST', body: '{}' },
    ),
  submitLocal: (path: string, kind = '', id = 0) =>
    apiRequest<TransferJob>('/api/v1/organize/local', { method: 'POST', body: JSON.stringify({ path, kind, id }) }),
  scrapeLibrary: () => apiRequest<TransferJob>('/api/v1/organize/library/scrape', { method: 'POST', body: '{}' }),
  scrapeProgress: () => apiRequest<{ items: RescrapeJob[] }>('/api/v1/organize/scrapes'),
  previewRescrape: (selection: RescrapeSelection, scope: RescrapeScope) =>
    apiRequest<RescrapePreview>('/api/v1/organize/rescrape/preview', {
      method: 'POST', body: JSON.stringify({ ...selection, scope }),
    }),
  executeRescrape: (selection: RescrapeSelection, scope: RescrapeScope, mode: RescrapeMode, digest: string) =>
    apiRequest<RescrapeJob>('/api/v1/organize/rescrape/execute', {
      method: 'POST', body: JSON.stringify({ ...selection, scope, mode, digest }),
    }),
  rescrapeStatus: (id: string) =>
    apiRequest<RescrapeJob>(`/api/v1/organize/rescrape/${encodeURIComponent(id)}`),
  previewPlan: (payload: Record<string, unknown>) =>
    apiRequest<OrganizePlanResponse>('/api/v1/organize/preview', { method: 'POST', body: JSON.stringify(payload) }),
  executePlan: (payload: Record<string, unknown>) =>
    apiRequest<TransferJob>('/api/v1/organize/execute', { method: 'POST', body: JSON.stringify(payload) }),
  previewCorrection: (payload: Record<string, unknown>) =>
    apiRequest<CorrectionPreviewResponse>('/api/v1/organize/correction/preview', { method: 'POST', body: JSON.stringify(payload) }),
  executeCorrection: (payload: Record<string, unknown>) =>
    apiRequest<{ ok: boolean; job?: TransferJob }>('/api/v1/organize/correction/execute', { method: 'POST', body: JSON.stringify(payload) }),
  templatePreview: (template: string, values: Record<string, string>) =>
    apiRequest<{ path: string }>('/api/v1/organize/template/preview', { method: 'POST', body: JSON.stringify({ template, values }) }),
  defaults: () => apiRequest<OrganizationOptions>('/api/v1/organize/defaults'),
  classificationDefaults: () => apiRequest<ClassificationConfig>('/api/v1/classification/defaults'),
  classificationPreview: (kind: 'movie' | 'tv', tmdb_id: number, config: ClassificationConfig) =>
    apiRequest<{ title: string; root: string; subcategory: string; rule: string; needs_confirmation: boolean }>('/api/v1/classification/preview', {
      method: 'POST',
      body: JSON.stringify({ kind, tmdb_id, config }),
    }),
  deletePreview: (remoteID: string) =>
    apiRequest<DeletePreviewResponse>(`/api/v1/media/${encodeURIComponent(remoteID)}/delete-preview`),
  deleteMedia: (remoteID: string, digest: string) =>
    apiRequest<{ ok: boolean }>(`/api/v1/media/${encodeURIComponent(remoteID)}/delete`, { method: 'POST', body: JSON.stringify({ digest }) }),
  restoreMedia: (remoteID: string) =>
    apiRequest<{ ok: boolean }>(`/api/v1/media/${encodeURIComponent(remoteID)}/restore`, { method: 'POST', body: '{}' }),
  reviews: (query: QueueQuery) =>
    apiRequest<{ items: DeletionReview[]; stats: QueueStats }>(`/api/v1/deletion-reviews${qs(query)}`),
  executionPage: (query: QueueQuery) =>
    apiRequest<{ items: ExecutionStep[]; stats: QueueStats }>(`/api/v1/executions${qs(query)}`),
  resolveReview: (id: string, status: 'moved' | 'ignored') =>
    apiRequest<{ ok: boolean }>(`/api/v1/deletion-reviews/${encodeURIComponent(id)}`, { method: 'POST', body: JSON.stringify({ status }) }),
  executions: (failedOnly = false) =>
    apiRequest<{ items: ExecutionStep[] }>(`/api/v1/executions${failedOnly ? '?failed_only=1' : ''}`),
  retryExecution: (id: string) =>
    apiRequest<{ ok: boolean }>(`/api/v1/executions/${encodeURIComponent(id)}/retry`, { method: 'POST', body: '{}' }),
  deleteExecution: (id: string) =>
    apiRequest<{ ok: boolean }>(`/api/v1/executions/${encodeURIComponent(id)}`, { method: 'DELETE', body: '{}' }),
  clearExecutions: (ids?: string[]) =>
    apiRequest<{ ok: boolean; cleared: number }>('/api/v1/executions/clear', {
      method: 'POST',
      body: JSON.stringify(ids && ids.length ? { ids } : {}),
    }),
  mediaLinks: () =>
    apiRequest<{
      media: Array<{ id: string; remote_id: string; name: string; strm_path: string; remote_path: string; missing_count: number }>
      links: Array<{ remote_id: string; source_path: string; output_path: string; kind: string; tmdb_id: number; deleted?: string; unavailable?: boolean }>
    }>('/api/v1/media'),
  // TMDB
  tmdbSearch: (q: string, kind?: 'movie' | 'tv' | '') =>
    apiRequest<{ items: TMDBCandidate[]; query?: string; season?: number }>(`/api/v1/tmdb/search${qs({ q, kind: kind || undefined })}`),
  tmdbDetails: (kind: 'movie' | 'tv', id: number) =>
    apiRequest<TMDBDetails>(`/api/v1/tmdb/details${qs({ kind, id })}`),
  tmdbSeason: (id: number, season: number) =>
    apiRequest<TMDBSeasonDetails>(`/api/v1/tmdb/seasons${qs({ id, season })}`),
  tmdbImageURL: (path: string) => `/api/v1/tmdb/image${qs({ path })}`,
  mediaPosterURL: (params: { output_path?: string; kind?: string; tmdb_id?: number; w?: number }) =>
    `/api/v1/media/poster${qs({ output_path: params.output_path, kind: params.kind, tmdb_id: params.tmdb_id || undefined, w: params.w || undefined })}`,
}

export const filesApi = {
  browse115: (cid = '0') => apiRequest<{ cid: string; entries: PanEntry[] }>(`/api/v1/files/115${qs({ cid })}`),
  create115Share: (payload: { file_ids: string[]; duration?: number; receive_code?: string; title?: string }) =>
    apiRequest<CreatedPan115Share>('/api/v1/115/share/create', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  accept115ShareProtocol: () =>
    apiRequest<{ ok: boolean }>('/api/v1/115/share/agree-protocol', {
      method: 'POST',
      body: '{}',
    }),
  browseSTRM: (scope: 'output' | 'pending', path = '') =>
    apiRequest<{ path: string; parent: string; entries: LocalFileEntry[] }>(`/api/v1/files/strm${qs({ scope, path })}`),
  readSTRM: (scope: 'output' | 'pending', path: string) =>
    apiRequest<{ path: string; content: string; size: number; modified?: string }>(`/api/v1/files/strm/content${qs({ scope, path })}`),
  previewOp: (payload: { scope: string; action: string; paths: string[]; target: string }) =>
    apiRequest<FilePreviewResponse>('/api/v1/files/preview', { method: 'POST', body: JSON.stringify(payload) }),
  executeOp: (payload: { scope: string; action: string; paths: string[]; target: string; digest: string }) =>
    apiRequest<{ items: ExecutionStep[] }>('/api/v1/files/execute', { method: 'POST', body: JSON.stringify(payload) }),
}

export const playbackApi = {
  diagnose: (payload: { path: string; user_agent?: string; check_link: boolean }) =>
    apiRequest<PlaybackDiagnoseResult>('/api/v1/playback/diagnose', { method: 'POST', body: JSON.stringify(payload) }),
  events: (media_id = '') => apiRequest<{ items: PlaybackEvent[] }>(`/api/v1/playback/events${qs({ media_id })}`),
  stats: (days = 7) => apiRequest<PlaybackStatsReport>(`/api/v1/playback/stats${qs({ days })}`),
}

export const observabilityApi = {
  logs: (params: { q?: string; level?: string; category?: string; hide_noise?: boolean; limit?: number; offset?: number }) =>
    apiRequest<{ items: AuditLog[]; total: number; offset: number }>(`/api/v1/logs${qs({ ...params, hide_noise: params.hide_noise ? '1' : undefined })}`),
  logsExportURL: (params: { q?: string; level?: string; category?: string; hide_noise?: boolean }) =>
    `/api/v1/logs${qs({ ...params, hide_noise: params.hide_noise ? '1' : undefined, export: 'csv', limit: 5000 })}`,
  transferRecords: (params: { q?: string; status?: string; limit?: number; offset?: number }) =>
    apiRequest<{ items: TransferJob[]; total: number }>(`/api/v1/records/transfers${qs(params)}`),
  cacheEntries: (params: { q?: string; limit?: number; offset?: number }) =>
    apiRequest<{ items: RecognitionCacheEntry[]; total: number; config?: RecognitionSettings }>(`/api/v1/recognition-cache${qs(params)}`),
  deleteCache: (id: string, confirm = false) =>
    apiRequest<{ ok: boolean }>(`/api/v1/recognition-cache/${encodeURIComponent(id)}/delete`, {
      method: 'POST',
      body: JSON.stringify(id === 'all' ? { confirm } : {}),
    }),
}

export const settingsApi = {
  get: <T>(key: string) => apiRequest<T>(`/api/v1/settings/${encodeURIComponent(key)}`),
  put: (key: string, value: unknown) =>
    apiRequest<{ ok: boolean }>(`/api/v1/settings/${encodeURIComponent(key)}`, { method: 'PUT', body: JSON.stringify(value) }),
  getDirectories: () => apiRequest<DirectorySettings>('/api/v1/settings/directories'),
  getOrganization: () => apiRequest<OrganizationOptions>('/api/v1/settings/organization'),
  getClassification: () => apiRequest<ClassificationConfig>('/api/v1/settings/classification'),
  getJellyfin: () => apiRequest<JellyfinSettings>('/api/v1/settings/jellyfin'),
  testJellyfin: () => apiRequest<Record<string, unknown>>('/api/v1/jellyfin/test', { method: 'POST', body: '{}' }),
  getWeCom: () => apiRequest<Partial<WeComSettings>>('/api/v1/settings/wecom'),
  listWeComApps: (signal?: AbortSignal) => apiRequest<{ items: WeComAppInfo[] }>('/api/v1/wecom/apps', { signal }),
  pushWeComMessage: (payload: {
    app_id: string
    touser?: string
    title?: string
    url?: string
    message?: string
    items?: Array<{ title: string; url: string }>
  }) =>
    apiRequest<{ ok: boolean }>('/api/v1/wecom/push', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  revealWeComCallbackURL: (appId?: string) =>
    apiRequest<{ url: string }>('/api/v1/wecom/callback-url', {
      method: 'POST',
      body: JSON.stringify(appId ? { app_id: appId } : {}),
    }),
  syncWeComMenu: (appId?: string) =>
    apiRequest<{ ok: boolean }>('/api/v1/wecom/menu/sync', {
      method: 'POST',
      body: JSON.stringify(appId ? { app_id: appId } : {}),
    }),
  sendWeComTestAlert: (appId?: string) =>
    apiRequest<{ ok: boolean }>('/api/v1/wecom/test-alert', {
      method: 'POST',
      body: JSON.stringify(appId ? { app_id: appId } : {}),
    }),
  getIngestWebhook: () => apiRequest<Partial<IngestWebhookSettings>>('/api/v1/settings/ingest_webhook'),
  getPlayback: () => apiRequest<Partial<PlaybackSettings>>('/api/v1/settings/playback'),
  getProxy: () => apiRequest<Partial<ProxySettings>>('/api/v1/settings/proxy'),
  testProxy: (service: 'tmdb' | 'images' | 'pan' | 'wecom' | 'jellyfin' | 'pan_direct') =>
    apiRequest<{ connected: boolean; status: number; elapsed_ms: number }>('/api/v1/proxy/test', {
      method: 'POST',
      body: JSON.stringify({ service }),
    }),
  getLogging: () => apiRequest<LoggingSettings>('/api/v1/settings/logging'),
  getRecognition: () => apiRequest<RecognitionSettings>('/api/v1/settings/recognition'),
  getSync: () => apiRequest<{ enabled: boolean; interval_minutes: number }>('/api/v1/settings/sync'),
  getTMDB: () => apiRequest<{ token?: string }>('/api/v1/settings/tmdb'),
}

export const cmsApi = {
  getSettings: () => apiRequest<Partial<CMSSettings>>('/api/v1/settings/cms'),
  status: () => apiRequest<CMSStatus>('/api/v1/cms/status'),
  check: () => apiRequest<{ ok: boolean }>('/api/v1/cms/check', { method: 'POST', body: '{}' }),
  parse: (url: string) =>
    apiRequest<{ pick_code: string; extension: string; registered: boolean; network_requests: number }>('/api/v1/cms/parse', {
      method: 'POST',
      body: JSON.stringify({ url }),
    }),
  preview: (root: string, directory = '.', cursor = 0, limit = 100) =>
    apiRequest<{ items: CMSScanItem[]; next_cursor: number; has_more: boolean; directory: string; root: string }>('/api/v1/cms/preview', {
      method: 'POST',
      body: JSON.stringify({ root, directory, cursor, limit }),
    }),
  importSelected: (root: string, paths: string[]) =>
    apiRequest<{ imported: number; failed: Array<{ path: string; error: string }>; files_modified: number }>('/api/v1/cms/import', {
      method: 'POST',
      body: JSON.stringify({ root, paths }),
    }),
  records: (offset = 0) => apiRequest<{ items: CMSRecord[]; total: number; offset: number }>(`/api/v1/cms/records${qs({ offset })}`),
}

export const subscriptionsApi = {
  list: () => apiRequest<{ items: ShareSubscription[] }>('/api/v1/subscriptions'),
  create: (payload: {
    name?: string
    share_url: string
    share_code?: string
    tmdb_kind?: string
    tmdb_id?: number
    interval_minutes: number
    enabled?: boolean
    check_now?: boolean
  }) => apiRequest<{ item: ShareSubscription; job?: TransferJob }>('/api/v1/subscriptions', { method: 'POST', body: JSON.stringify(payload) }),
  update: (
    id: string,
    payload: {
      name?: string
      share_code?: string
      tmdb_kind?: string
      tmdb_id?: number
      interval_minutes?: number
      enabled?: boolean
    },
  ) => apiRequest<{ item: ShareSubscription }>(`/api/v1/subscriptions/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(payload) }),
  delete: (id: string) => apiRequest<{ ok: boolean }>(`/api/v1/subscriptions/${encodeURIComponent(id)}`, { method: 'DELETE', body: '{}' }),
  check: (id: string) =>
    apiRequest<{ item: ShareSubscription; job?: TransferJob; error?: string }>(`/api/v1/subscriptions/${encodeURIComponent(id)}/check`, {
      method: 'POST',
      body: '{}',
    }),
  checkAll: () =>
    apiRequest<{ checked: number; updated: number; skipped: number; failed: number }>('/api/v1/subscriptions/check-all', {
      method: 'POST',
      body: '{}',
    }),
}

export const schedulerApi = {
  list: () => apiRequest<{ items: ScheduledJob[] }>('/api/v1/scheduler/jobs'),
  update: (id: string, payload: { enabled?: boolean; interval_minutes?: number; lookback_days?: number }) =>
    apiRequest<{ item: ScheduledJob }>(`/api/v1/scheduler/jobs/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(payload) }),
  run: (id: string) =>
    apiRequest<{ item: ScheduledJob }>(`/api/v1/scheduler/jobs/${encodeURIComponent(id)}/run`, { method: 'POST', body: '{}' }),
}

export const offlineApi = {
  list: (page = 1, status: OfflineStatusFilter = 'all', refresh = false) =>
    apiRequest<OfflineListResponse>(
      `/api/v1/offline/tasks${qs({ page, status, refresh: refresh ? 1 : undefined })}`,
    ),
  add: (payload: { text?: string; urls?: string[]; target_cid?: string }) =>
    apiRequest<{ ok: boolean; submitted: number; hashes: string[]; target_cid: string }>('/api/v1/offline/tasks', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  delete: (hashes: string[], delete_files = false) =>
    apiRequest<{ ok: boolean }>('/api/v1/offline/tasks', {
      method: 'DELETE',
      body: JSON.stringify({ hashes, delete_files }),
    }),
  clear: (scope: 'completed' | 'failed' | 'all') =>
    apiRequest<{ ok: boolean }>('/api/v1/offline/clear', {
      method: 'POST',
      body: JSON.stringify({ scope }),
    }),
}

export const qbApi = {
  getConfig: (signal?: AbortSignal) => apiRequest<QBConfig>('/api/v1/qb/config', { signal }),
  saveConfig: (payload: QBConfig) =>
    apiRequest<QBConfig>('/api/v1/qb/config', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  testConnection: (draft?: Partial<QBConfig>) =>
    apiRequest<QBHealthResult>('/api/v1/qb/test', {
      method: 'POST',
      body: JSON.stringify(draft || {}),
    }),
  listTasks: (status: QBTaskStatusFilter = 'all', sync = false, limit = 200, offset = 0) =>
    apiRequest<QBTaskListResponse>(`/api/v1/qb/tasks${qs({ status, limit, offset, sync: sync ? 1 : undefined })}`),
  addMagnets: (payload: { text?: string; urls?: string[]; target_cid?: string }) =>
    apiRequest<{ ok: boolean; submitted: number; tasks: QBTask[] }>('/api/v1/qb/tasks', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  uploadTorrent: (file: File, targetCID = '') => {
    const fd = new FormData()
    fd.append('file', file)
    if (targetCID.trim()) fd.append('target_cid', targetCID.trim())
    return apiRequest<{ ok: boolean; submitted: number; tasks: QBTask[] }>('/api/v1/qb/tasks', {
      method: 'POST',
      body: fd,
    })
  },
  sync: () =>
    apiRequest<{ ok: boolean; summary: { checked: number; adopted: number; enqueued: number; uploaded: number; cleaned: number; failed: number } }>(
      '/api/v1/qb/sync',
      { method: 'POST', body: '{}' },
    ),
  retryUpload: (hash: string) =>
    apiRequest<{ ok: boolean; task: QBTask }>(`/api/v1/qb/tasks/${encodeURIComponent(hash)}/retry-upload`, {
      method: 'POST',
      body: '{}',
    }),
  deleteTask: (hash: string, deleteFiles = true, removeRecord = false) =>
    apiRequest<{ ok: boolean }>(
      `/api/v1/qb/tasks/${encodeURIComponent(hash)}${qs({ delete_files: deleteFiles ? 1 : 0, remove_record: removeRecord ? 1 : 0 })}`,
      { method: 'DELETE', body: '{}' },
    ),
}

export const healthApi = {
  audit: () => apiRequest<LibraryHealthReport>('/api/v1/library/health'),
  repairSTRMs: () =>
    apiRequest<{ created?: number; moved?: number; skipped?: number }>('/api/v1/library/health/repair-strms', {
      method: 'POST',
      body: '{}',
    }),
}

export const backupApi = {
  list: () => apiRequest<{ items: BackupSnapshot[]; keep_max: number }>('/api/v1/backup/snapshots'),
  create: () => apiRequest<{ item: BackupSnapshot }>('/api/v1/backup/snapshots', { method: 'POST', body: '{}' }),
  downloadURL: (name: string) => `/api/v1/backup/snapshots/${encodeURIComponent(name)}/download`,
  delete: (name: string) => apiRequest<{ ok: boolean }>(`/api/v1/backup/snapshots/${encodeURIComponent(name)}`, { method: 'DELETE', body: '{}' }),
  exportRulesURL: () => '/api/v1/backup/config-export',
  importRules: (bundle: unknown) =>
    apiRequest<{ ok: boolean; applied: string[] }>('/api/v1/backup/config-import', {
      method: 'POST',
      body: JSON.stringify(bundle),
    }),
}

type DiscoverDetailParams = { kind?: string; id?: number; douban_id?: string; title?: string; year?: number }
const DISCOVER_DETAIL_TTL_MS = 3 * 60 * 1000
const discoverDetailCache = new Map<string, { data: DiscoverMediaDetail; ts: number }>()
const discoverDetailInFlight = new Map<string, Promise<DiscoverMediaDetail>>()

function discoverDetailCacheKey(params: DiscoverDetailParams): string {
  return `${params.kind || ''}|${params.id || 0}|${params.douban_id || ''}|${params.title || ''}|${params.year || 0}`
}

function clearDiscoverDetailCache() {
  discoverDetailCache.clear()
}

function fetchDiscoverDetailCached(params: DiscoverDetailParams, force = false): Promise<DiscoverMediaDetail> {
  const key = discoverDetailCacheKey(params)
  if (!force) {
    const cached = discoverDetailCache.get(key)
    if (cached && Date.now() - cached.ts < DISCOVER_DETAIL_TTL_MS) {
      return Promise.resolve(cached.data)
    }
    const pending = discoverDetailInFlight.get(key)
    if (pending) return pending
  }
  const url = `/api/v1/rss/discover/detail${qs({
    kind: params.kind,
    id: params.id || undefined,
    douban_id: params.douban_id || undefined,
    title: params.title || undefined,
    year: params.year || undefined,
  })}`
  const req = apiRequest<DiscoverMediaDetail>(url)
    .then(data => {
      if (discoverDetailCache.size >= 80) {
        const firstKey = discoverDetailCache.keys().next().value
        if (firstKey !== undefined) discoverDetailCache.delete(firstKey)
      }
      discoverDetailCache.set(key, { data, ts: Date.now() })
      return data
    })
    .finally(() => {
      discoverDetailInFlight.delete(key)
    })
  discoverDetailInFlight.set(key, req)
  return req
}

let mediaSearchEndpointFallbackUntil = 0

export const rssApi = {
  sources: (signal?: AbortSignal) =>
    apiRequest<{ sources: RSSSourceMeta[]; external?: RSSExternalSourcesConfig }>('/api/v1/rss/sources', { signal }),
  searchMedia: async (params: { q: string; kind?: string; page?: number }, signal?: AbortSignal): Promise<DiscoverMediaResponse> => {
    if (Date.now() >= mediaSearchEndpointFallbackUntil) {
      try {
        return await apiRequest<DiscoverMediaResponse>(
          `/api/v1/search/media${qs({ q: params.q, kind: params.kind, page: params.page })}`,
          { signal },
        )
      } catch (err) {
        if (err instanceof ApiError && err.status === 404) {
          mediaSearchEndpointFallbackUntil = Date.now() + 60_000
        } else {
          throw err
        }
      }
    }
    return apiRequest<DiscoverMediaResponse>(
      `/api/v1/rss/discover${qs({ q: params.q, kind: params.kind, page: params.page })}`,
      { signal },
    )
  },
  discover: (params: { source?: string; kind?: string; page?: number }, signal?: AbortSignal) =>
    apiRequest<DiscoverMediaResponse>(
      `/api/v1/rss/discover${qs({ source: params.source, kind: params.kind, page: params.page })}`,
      { signal },
    ),
  discoverDetail: (params: DiscoverDetailParams, opts?: { force?: boolean }) =>
    fetchDiscoverDetailCached(params, Boolean(opts?.force)),
  prefetchDiscoverDetail: (params: DiscoverDetailParams) => {
    const key = discoverDetailCacheKey(params)
    const cached = discoverDetailCache.get(key)
    if ((cached && Date.now() - cached.ts < DISCOVER_DETAIL_TTL_MS) || discoverDetailInFlight.has(key)) {
      return
    }
    void fetchDiscoverDetailCached(params, false).catch(() => {
      // ignore silent hover prefetch errors
    })
  },
  clearDiscoverDetailCache,
  getConfig: () => apiRequest<RSSExternalSourcesConfig>('/api/v1/rss/config'),
  saveCMSSync: (payload: CMSSyncConfig) =>
    apiRequest<RSSExternalSourcesConfig>('/api/v1/rss/cms/config', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  cmsSyncTasks: (offset = 0) =>
    apiRequest<{ items: CMSSyncTask[]; total: number; offset: number }>(`/api/v1/rss/cms/sync${qs({ offset })}`),
  legacyCMSBatches: () =>
    apiRequest<{ items: { hash: string; title: string; file_count: number; created_at: string }[] }>('/api/v1/rss/cms/sync/legacy-qb'),
  repairLegacyCMS: (hash: string, confirm?: string) =>
    apiRequest<{ title: string; file_count: number; message: string; confirm?: string; queued: boolean }>('/api/v1/rss/cms/sync/legacy-qb', {
      method: 'POST',
      body: JSON.stringify({ hash, confirm }),
    }),
  retryCMSSync: (id: string, resend = false) =>
    apiRequest<{ ok: boolean }>(`/api/v1/rss/cms/sync/${encodeURIComponent(id)}/retry`, {
      method: 'POST',
      body: JSON.stringify({ resend }),
    }),
  saveConfig: (payload: RSSExternalSourcesConfig) =>
    apiRequest<RSSExternalSourcesConfig>('/api/v1/rss/config', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  checkPanSou: (url?: string, token?: string) =>
    apiRequest<PanSouHealth>('/api/v1/rss/pansou/check', {
      method: 'POST',
      body: JSON.stringify({ url: url || '', token: token || '' }),
    }),
  checkCustomFeed: (payload: { id?: string; url?: string; strip_trackers?: boolean }) =>
    apiRequest<RSSCustomFeedHealth>('/api/v1/rss/custom-feed/check', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  checkCMS: (payload: {
    mode?: string
    url?: string
    token?: string
    forward_url?: string
    wecom_corp_id?: string
    wecom_token?: string
    wecom_aes_key?: string
  }) =>
    apiRequest<CMSPushHealth>('/api/v1/rss/cms/check', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  checkCMSJellyfin: (payload: { url?: string; api_key?: string }) =>
    apiRequest<CMSJellyfinHealth>('/api/v1/rss/cms/jellyfin/check', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  pushCMS: (items: Array<{ title: string; url: string; kind?: string }>) =>
    apiRequest<CMSPushSummary>('/api/v1/rss/cms/push', {
      method: 'POST',
      body: JSON.stringify({ items }),
    }),
  search: (payload: {
    query?: string
    media_title?: string
    media_aliases?: string[]
    sources?: string[]
    custom_url?: string
    include_keywords?: string[]
    exclude_keywords?: string[]
    groups?: string[]
    min_resolution?: number
    exclude_batch?: boolean
    include_regex?: string
    exclude_regex?: string
    tmdb_kind?: string
    tmdb_id?: number
    expected_year?: number
    imdb_id?: string
    original_title?: string
    strict_year?: boolean
    source_season?: number
    season?: number
    episode_offset?: number
    skip_in_library?: boolean
    allow_upgrade?: boolean
    skip_watched_upgrade?: boolean
    auto_match_tmdb?: boolean
    subscription_id?: string
  }, signal?: AbortSignal) =>
    apiRequest<RSSSearchResult>('/api/v1/rss/search', {
      method: 'POST',
      body: JSON.stringify(payload),
      signal,
    }),
  checkShares: (items: Array<{ info_hash?: string; share_url: string; share_code?: string }>) =>
    apiRequest<{ results: Record<string, RSSShareCheckStatus> }>('/api/v1/rss/check-shares', {
      method: 'POST',
      body: JSON.stringify({ items }),
    }),
  inspectItem: async (payload: {
    kind?: 'magnet' | 'share115'
    info_hash: string
    share_url?: string
    share_code?: string
    season_hint?: number
  }): Promise<RSSInspectResult> => {
    try {
      return await apiRequest<RSSInspectResult>('/api/v1/rss/inspect', {
        method: 'POST',
        body: JSON.stringify(payload),
      })
    } catch (err) {
      // Graceful fallback for 115 shares before backend /api/v1/rss/inspect is deployed
      if (err instanceof ApiError && err.status === 404 && payload.kind === 'share115' && payload.share_url) {
        const res = await apiRequest<{ results: Record<string, RSSShareCheckStatus> }>('/api/v1/rss/check-shares', {
          method: 'POST',
          body: JSON.stringify({
            items: [{ info_hash: payload.info_hash, share_url: payload.share_url, share_code: payload.share_code || '' }],
          }),
        })
        const st = res.results?.[payload.info_hash] || Object.values(res.results || {})[0]
        if (!st) throw err
        const rawNames = (st.child_names && st.child_names.length ? st.child_names : st.top_names) || []
        const videoExtRE = /\.(?:mkv|mp4|avi|ts|m2ts|mov|wmv|flv|webm|iso)$/i
        const files = rawNames.map(name => ({
          path: name,
          name,
          is_video: videoExtRE.test(name),
        }))
        const eps = st.probed_episodes || []
        let summary = ''
        if (eps.length > 0) {
          const s = String(eps[0].season || 1).padStart(2, '0')
          const minE = Math.min(...eps.map(x => x.episode))
          const maxE = Math.max(...eps.map(x => x.episode))
          summary = minE === maxE ? `S${s}E${String(minE).padStart(2, '0')}` : `S${s}E${String(minE).padStart(2, '0')}-E${String(maxE).padStart(2, '0')}`
        }
        return {
          info_hash: payload.info_hash,
          kind: 'share115',
          alive: st.alive,
          reason: st.reason,
          root_name: st.title,
          total_files: files.length,
          video_files: files.filter(f => f.is_video).length || eps.length,
          episode_summary: summary || undefined,
          episode_count: eps.length || undefined,
          probed_episodes: st.probed_episodes,
          probed_episodes_complete: st.probed_episodes_complete,
          detected_resolution: st.detected_resolution,
          files,
        }
      }
      throw err
    }
  },
  offline: (payload: {
    items: Array<{
      kind?: 'magnet' | 'share115'
      info_hash: string
      title: string
      magnet?: string
      share_url?: string
      share_code?: string
      source?: string
      season?: number
      episode?: number
      episode_end?: number
      quality_label?: string
      pub_date?: string
    }>
    tmdb_kind?: string
    tmdb_id?: number
    season?: number
    auto_organize?: boolean
    target_cid?: string
  }) =>
    apiRequest<{ ok: boolean; submitted: number; items: RSSItemRecord[] }>('/api/v1/rss/offline', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  submitQB: (payload: {
    items: Array<{
      kind?: 'magnet' | 'share115'
      info_hash: string
      title: string
      magnet?: string
      share_url?: string
      share_code?: string
      source?: string
      season?: number
      episode?: number
      episode_end?: number
      quality_label?: string
      pub_date?: string
    }>
    tmdb_kind?: string
    tmdb_id?: number
    season?: number
    auto_organize?: boolean
    target_cid?: string
  }) =>
    apiRequest<{ ok: boolean; submitted: number; tasks: QBTask[] }>('/api/v1/rss/qb', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  listSubscriptions: (view: 'local' | 'live' = 'live', signal?: AbortSignal) =>
    apiRequest<{ items: RSSSubscription[]; refresh_needed?: boolean }>(
      '/api/v1/rss/subscriptions' + (view === 'local' ? '?view=local' : ''),
      { signal },
    ),
  createSubscription: (payload: {
    name?: string
    query?: string
    sources?: string[]
    custom_url?: string
    include_keywords?: string[]
    exclude_keywords?: string[]
    groups?: string[]
    min_resolution?: number
    exclude_batch?: boolean
    include_regex?: string
    exclude_regex?: string
    tmdb_kind?: string
    tmdb_id?: number
    tmdb_title?: string
    source_season?: number
    season?: number
    episode_offset?: number
    skip_in_library?: boolean
    allow_upgrade?: boolean
    skip_watched_upgrade?: boolean
    auto_organize?: boolean
    target_cid?: string
    delivery_target?: '115' | 'both' | 'cms'
    interval_minutes: number
    enabled?: boolean
    seed_mode?: 'skip_existing' | 'download_latest' | 'selected' | 'download_all'
    latest_count?: number
    selected_hashes?: string[]
    async_seed?: boolean
  }) =>
    apiRequest<{ item: RSSSubscription; summary?: RSSCheckSummary }>('/api/v1/rss/subscriptions', {
      method: 'POST',
      body: JSON.stringify(payload),
    }).then(res => {
      clearDiscoverDetailCache()
      return res
    }),
  updateSubscription: (
    id: string,
    payload: Partial<RSSSubscription> & {
      sources_set?: boolean
      include_set?: boolean
      exclude_set?: boolean
      groups_set?: boolean
      completed?: boolean
    },
  ) =>
    apiRequest<{ item: RSSSubscription }>(`/api/v1/rss/subscriptions/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }).then(res => {
      clearDiscoverDetailCache()
      return res
    }),
  deleteSubscription: (id: string) =>
    apiRequest<{ ok: boolean }>(`/api/v1/rss/subscriptions/${encodeURIComponent(id)}`, {
      method: 'DELETE',
      body: '{}',
    }).then(res => {
      clearDiscoverDetailCache()
      return res
    }),
  checkSubscription: (id: string) =>
    apiRequest<RSSCheckSummary>(`/api/v1/rss/subscriptions/${encodeURIComponent(id)}/check`, {
      method: 'POST',
      body: '{}',
    }),
  backfillSubscription: (id: string) =>
    apiRequest<RSSCheckSummary>(`/api/v1/rss/subscriptions/${encodeURIComponent(id)}/backfill`, {
      method: 'POST',
      body: '{}',
    }),
  shareSubscription: (id: string, payload?: { duration?: number; receive_code?: string }) =>
    apiRequest<CreatedPan115Share>(`/api/v1/rss/subscriptions/${encodeURIComponent(id)}/share`, {
      method: 'POST',
      body: JSON.stringify(payload || {}),
    }),
  checkAllSubscriptions: () =>
    apiRequest<{ checked: number; updated: number; submitted: number; skipped: number; failed: number }>('/api/v1/rss/subscriptions/check-all', {
      method: 'POST',
      body: '{}',
    }),
  listItems: (id: string, query: QueueQuery, signal?: AbortSignal) =>
    apiRequest<{ items: RSSItemRecord[]; stats: { all: number; failed: number; total: number } }>(`/api/v1/rss/subscriptions/${encodeURIComponent(id)}/items${qs(query)}`, { signal }),
  clearFailedItems: (id: string) =>
    apiRequest<{ ok: boolean; cleared: number }>(`/api/v1/rss/subscriptions/${encodeURIComponent(id)}/items/failed`, {
      method: 'DELETE',
      body: '{}',
    }),
  syncOffline: () =>
    apiRequest<RSSOfflineSyncSummary>('/api/v1/rss/items/sync-offline', {
      method: 'POST',
      body: '{}',
    }),
}

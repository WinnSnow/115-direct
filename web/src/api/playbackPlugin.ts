import { apiRequest } from './client'

export interface ProbeSettings {
  initial_probe_bytes: number
  initial_analyze_seconds: number
  initial_timeout_seconds: number
  extended_probe_bytes: number
  extended_analyze_seconds: number
  extended_timeout_seconds: number
  metadata_max_age_hours: number
  probe_failure_cooldown_seconds: number
}

export interface ProbeToday {
  date: string
  since: string
  time_zone: string
  probes: number
  reuses: number
  refreshes: number
  failures: number
  skipped: number
  hit_rate: number | null
  average_ms: number | null
}

export interface ProbeItem {
  id: string
  title: string
  status: 'cached' | 'expired' | 'pending' | 'cooling' | 'failed' | 'unprobed'
  source?: string
  refreshed_utc?: string
  failed_utc?: string
  initial_reason?: string
  reason?: string
  error_type?: string
  gateway_dns?: string
  gateway_status?: number
  gateway_stage?: string
  cdn_status?: number
  elapsed_ms?: number
  retry_after_seconds: number
}

export interface PlaybackPluginStatus {
  online: boolean
  enabled: boolean
  version: string
  reason?: string
  today?: ProbeToday
  settings?: ProbeSettings
  media?: { total: number; cached: number; failed: number; cooling: number; items: ProbeItem[] }
}

export interface ConnectivityCheck {
  target: string
  ok: boolean
  reason: string
  http_status: number
  elapsed_ms: number
}

export interface ProbeResult {
  ok: boolean
  state: 'refreshed' | 'failed' | 'cleared'
  reason?: string
  gateway_dns?: string
  retry_after_seconds: number
}

export type ProbeFilter = 'all' | 'failed' | 'cooling' | 'cached'
export interface ProbeChecks { jellyfin: ConnectivityCheck; gateways: ConnectivityCheck[] }

const root = '/api/v1/jellyfin/playback-plugin'
export const playbackPluginApi = {
  status: (filter: ProbeFilter, q: string, page: number, size: number, signal: AbortSignal) =>
    apiRequest<PlaybackPluginStatus>(`${root}?` + new URLSearchParams({ filter, q, page: String(page), size: String(size) }), { signal }),
  update: (settings: ProbeSettings) =>
    apiRequest<ProbeSettings>(root + '/settings', { method: 'PUT', body: JSON.stringify(settings) }),
  check: () => apiRequest<ProbeChecks>(root + '/connectivity', { method: 'POST' }),
  manage: (id: string, action: 'probe' | 'clear') =>
    apiRequest<ProbeResult>(`${root}/items/${encodeURIComponent(id)}/${action}`, { method: 'POST' }),
}

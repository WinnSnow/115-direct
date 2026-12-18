import { apiRequest } from './client'

export type SubtitleSettings = {
  auto: boolean
  detect: boolean
  utf8: boolean
  refresh: boolean
  formats: string[]
}

export type SubtitleProgress = {
  running: boolean
  scope: string
  total: number
  done: number
  written: number
  reused: number
  failed: number
  protected: number
  empty: number
  current: string
  message: string
  finished_at?: string
}

export type SubtitleScope = 'all' | 'failed' | 'missing' | 'item'
export type SubtitleStatus = 'pending' | 'failed' | 'protected' | 'synced' | 'empty'
export type SubtitleRecord = {
  remote_id: string
  output: string
  status: SubtitleStatus
  updated_at: string
  reason?: string
  tracks: Array<{
    source_id: string
    source: string
    file?: string
    label?: string
    encoding?: string
    bytes?: number
    state: 'written' | 'reused' | 'retained' | 'failed' | 'protected'
    reason?: string
  }>
}

export type SubtitleView = {
  settings: SubtitleSettings
  summary: Record<SubtitleStatus | 'total' | 'tracks' | 'bytes', number>
  total: number
  progress: SubtitleProgress
  items: SubtitleRecord[]
}

const base = '/api/v1/subtitles'
export const subtitlesApi = {
  list: (q: string, status: string, page: number, size: number) =>
    apiRequest<SubtitleView>(base + '?' + new URLSearchParams({ q, status, page: String(page), size: String(size) })),
  save: (settings: SubtitleSettings) =>
    apiRequest<SubtitleSettings>(base + '/settings', { method: 'PUT', body: JSON.stringify(settings) }),
  sync: (scope: SubtitleScope, remote_id?: string) =>
    apiRequest<SubtitleProgress>(base + '/sync', { method: 'POST', body: JSON.stringify({ scope, remote_id }) }),
  stop: () => apiRequest<SubtitleProgress>(base + '/stop', { method: 'POST', body: '{}' }),
}

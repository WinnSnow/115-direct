import { apiRequest } from './client'

export interface MOVSettings {
  enabled: boolean
  name: string
  base_url?: string
  policy: { autoSwitch: boolean; searchParallelism: number; maxAttempts: number }
}

export interface TVBoxSettings {
  enabled: boolean
  base_url: string
  refresh_hours: number
  mov?: MOVSettings
}

export interface Site {
  id: string
  name: string
  type: string
  feed: string
  enabled: boolean
}

export interface LiveMenu {
  feed_id: string
  feed: string
  selected: string
  lists: { id: string; name: string }[]
}

// List IDs come from the source inspection, not from the display order.
export interface MOVLivePair {
  left_list_id: string
  left_group: string
  right_list_id: string
  right_group: string
}

export interface MOVBatchOptions {
  snapshot: string
  revision: string
  first: string
  cards: { id: string; name: string; group: string; tvg_id?: string }[]
}

export interface MOVFilterChange {
  source_id: string
  kind: 'site' | 'line'
  id: string
  enabled: boolean
}

export interface ClientRequest {
  at: string
  file: string
  method: 'GET' | 'HEAD'
  status: number
}

export interface LineLinks {
  number: number
  provider: string
  config: string
  m3u: string
}

export interface CheckResult {
  status: 'pending' | 'client' | 'pass' | 'limited' | 'failed' | 'uncertain' | 'manual'
  detail: string
  code?: number
  failures?: number
  manual?: string
  at: string
}

export interface MOVVODDecision {
  review_id: string
  approved: boolean
}

// Configuration declarations only; not executable inputs or a playback grant.
export interface MOVType3Input {
  kind: 'class_only' | 'script' | 'json_ref' | 'site_url' | 'url' | 'cloud' | 'library' | 'profile' | 'text' | 'parameters' | 'ambiguous' | 'unknown'
  searchable: boolean
  changeable: boolean
  quick_search?: boolean
  context_id?: string
}

export interface Inspection {
  id: string
  kind: 'line' | 'site'
  name: string
  type?: string
  list: string
  list_id: string
  group?: string
  variant?: string
  enabled: boolean
  checkable: boolean
  result: CheckResult
  mov_vod?: {
    status: 'pending' | 'approved' | 'csp' | 'script' | 'search_off' | 'dependency' | 'ambiguous' | 'endpoint' | 'unverified' | 'unsupported'
    adapter?: string
    host?: string
    review_id?: string
    type3?: MOVType3Input
  }
}

export interface Source {
  id: string
  name: string
  url: string
  enabled: boolean
  kind: string
  feeds: number
  sites: Site[]
  live_menus?: LiveMenu[]
  mov_live_pairs?: MOVLivePair[]
  live_count: number
  lines: number
  excluded_lines: number
  skipped: number
  updated_at: string
  checked_at: string
  last_error: string
  warnings: string[] | null
}

export interface ChannelRule {
  name: string
  group: string
  logo: string
  order: number
  hidden: boolean
}

export interface Channel {
  id: string
  name: string
  group: string
  logo: string
  tvg_id: string
  lines: number
  web: boolean
  headers: boolean
  override: ChannelRule
}

export interface Overview {
  settings: TVBoxSettings
  mov?: {
    revision: string
    warehouses: number
    sites: number
    channels: number
    lines: number
    unsupported: number
    has_epg: boolean
  }
  sources: Source[]
  channels: Channel[]
  jellyfin_channels: number
  feeds: number
  sites: number
  lines: number
  programmes: number
  guide_until?: string
}

type SubscriptionInput = {
  name?: string
  url?: string
  content?: string
  enabled?: boolean
  disabled_sites?: string[]
  disabled_lines?: string[]
  site_reviews?: Record<string, string>
  site_review_contexts?: Record<string, string>
  mov_vod_reviews?: Record<string, MOVVODDecision>
  preferred_live?: { feed_id: string; list_id: string }
  mov_live_pairs?: MOVLivePair[]
}

export type ApplyChange = (label: string, save: (confirmEmpty?: string) => Promise<Overview>) => Promise<boolean>

const base = '/api/v1/tvbox'
const send = (path: string, method: string, data?: unknown, confirmEmpty?: string) =>
  apiRequest<Overview>(base + path, {
    method, body: JSON.stringify(data),
    headers: confirmEmpty ? { 'X-MOV-Confirm-Empty': confirmEmpty } : undefined,
  })

export const tvboxApi = {
  view: () => apiRequest<Overview>(base),
  saveSettings: (data: TVBoxSettings) => send('/settings', 'PUT', data),
  rotate: () => send('/token', 'POST'),
  rotateMOV: () => send('/mov/token', 'POST'),
  batchOptions: () => apiRequest<MOVBatchOptions>(base + '/mov/batch'),
  saveBatch: (data: { snapshot: string; changes: MOVFilterChange[]; first?: string }, confirmEmpty?: string) =>
    send('/mov/batch', 'PUT', data, confirmEmpty),
  links: () => apiRequest<Record<string, string>>(base + '/links'),
  lastRequest: () => apiRequest<ClientRequest | null>(base + '/last-request'),
  inspect: (id: string) => apiRequest<Inspection[]>(base + '/sources/' + id + '/inspection'),
  check: (id: string, ids: string[], signal: AbortSignal) =>
    apiRequest<Record<string, CheckResult>>(base + '/sources/' + id + '/check', {
      method: 'POST', body: JSON.stringify({ ids }), signal,
    }),
  lineLinks: (id: string) => apiRequest<LineLinks[]>(base + '/channels/' + id + '/lines'),
  qr: (file: string) => base + '/qr/' + encodeURIComponent(file),
  save: (id: string, data: SubscriptionInput, confirmEmpty?: string) =>
    id ? send('/sources/' + id, 'PUT', data, confirmEmpty) : send('/sources', 'POST', data),
  remove: (id: string, confirmEmpty?: string) => send('/sources/' + id, 'DELETE', undefined, confirmEmpty),
  refresh: (id: string, confirmEmpty?: string) => send('/sources/' + id + '/refresh', 'POST', undefined, confirmEmpty),
  move: (id: string, delta: number) => send('/sources/' + id + '/move', 'POST', { delta }),
  editChannel: (id: string, data: ChannelRule, confirmEmpty?: string) => send('/channels/' + id, 'PUT', data, confirmEmpty),
}

import { reactive, ref, watch } from 'vue'
import type { RSSSearchResult, RSSShareCheckStatus, TMDBCandidate } from '../api/types'

const LEGACY_STORAGE_KEY = '115direct_rss_search_state_v1'
const STORAGE_KEY = '115direct_rss_search_state_v2'

export interface RSSWorkbenchState {
  query: string
  sources: string[]
  channel_filter: 'all' | 'share115' | 'magnet'
  custom_url: string
  show_custom: boolean
  min_resolution: number
  groups: string[]
  include_text: string
  exclude_text: string
  include_regex: string
  exclude_regex: string
  exclude_batch: boolean
  tmdb_kind: '' | 'tv' | 'movie'
  tmdb_id: number
  tmdb_title: string
  source_season: number
  season: number
  episode_offset: number
  skip_in_library: boolean
  allow_upgrade: boolean
  skip_watched_upgrade: boolean
  auto_organize: boolean
}

function defaultWorkbench(): RSSWorkbenchState {
  return {
    query: '',
    sources: ['pansou', 'tg', 'mikan', 'acgnx', 'nyaa', 'bt4g'],
    channel_filter: 'all',
    custom_url: '',
    show_custom: false,
    min_resolution: 0,
    groups: [],
    include_text: '',
    exclude_text: '',
    include_regex: '',
    exclude_regex: '',
    exclude_batch: true,
    tmdb_kind: '',
    tmdb_id: 0,
    tmdb_title: '',
    source_season: 0,
    season: 0,
    episode_offset: 0,
    skip_in_library: true,
    allow_upgrade: false,
    skip_watched_upgrade: true,
    auto_organize: true,
  }
}

interface PersistedSnapshot {
  subscriptionsMode?: 'rss' | 'share'
  panelMode?: 'subs' | 'discover' | 'search'
  editingSubId?: string
  workbench?: Partial<RSSWorkbenchState>
  lastSearchedQuery?: string
  viewFilter?: 'actionable' | 'matched' | 'all'
  selectedHashes?: string[]
  userUnboundTmdb?: boolean
  tmdbCandidates?: TMDBCandidate[]
  searchResult?: RSSSearchResult | null
  shareCheckMap?: Record<string, RSSShareCheckStatus>
}

function loadPersisted(): PersistedSnapshot | null {
  try {
    window.sessionStorage.removeItem(LEGACY_STORAGE_KEY)
    const raw = window.sessionStorage.getItem(STORAGE_KEY)
    if (!raw) return null
    const parsed = JSON.parse(raw) as PersistedSnapshot
    return parsed && typeof parsed === 'object' ? parsed : null
  } catch {
    return null
  }
}

const restored = typeof window !== 'undefined' ? loadPersisted() : null

export const subscriptionsTabMode = ref<'rss' | 'share'>(
  restored?.subscriptionsMode === 'share' ? 'share' : 'rss',
)

export const rssPanelMode = ref<'subs' | 'discover' | 'search'>(
  restored?.panelMode === 'search' || restored?.panelMode === 'discover' || restored?.panelMode === 'subs'
    ? restored.panelMode
    : 'subs',
)

// True once the user has either navigated inside the panel or restored a previous session.
export const rssPanelInitialized = ref<boolean>(Boolean(restored?.panelMode || restored?.searchResult))

const staleEditingSnapshot = Boolean(restored?.editingSubId)

export const rssEditingSubId = ref<string>('')

const restoredWorkbench: Partial<RSSWorkbenchState> = { ...(restored?.workbench || {}) }
if (staleEditingSnapshot) {
  restoredWorkbench.tmdb_kind = ''
  restoredWorkbench.tmdb_id = 0
  restoredWorkbench.tmdb_title = ''
  restoredWorkbench.source_season = 0
  restoredWorkbench.season = 0
  restoredWorkbench.episode_offset = 0
  restoredWorkbench.groups = []
}

export const rssWorkbench = reactive<RSSWorkbenchState>({
  ...defaultWorkbench(),
  ...restoredWorkbench,
})

export const rssLastSearchedQuery = ref<string>(staleEditingSnapshot ? '' : restored?.lastSearchedQuery || '')
export const rssSearchResult = ref<RSSSearchResult | null>(staleEditingSnapshot ? null : restored?.searchResult || null)
export const rssViewFilter = ref<'actionable' | 'matched' | 'all'>(
  restored?.viewFilter === 'matched' || restored?.viewFilter === 'all' ? restored.viewFilter : 'actionable',
)
export const rssSelectedHashes = ref<string[]>(Array.isArray(restored?.selectedHashes) ? restored.selectedHashes : [])
export const rssTmdbCandidates = ref<TMDBCandidate[]>(
  Array.isArray(restored?.tmdbCandidates) ? restored.tmdbCandidates : [],
)
export const rssUserUnboundTmdb = ref<boolean>(Boolean(restored?.userUnboundTmdb))
export const rssShareCheckMap = ref<Record<string, RSSShareCheckStatus>>(
  restored?.shareCheckMap && typeof restored.shareCheckMap === 'object' ? restored.shareCheckMap : {},
)
export const rssKnownCustomSourceIds = new Set<string>(
  (rssWorkbench.sources || []).filter(id => id.startsWith('rss:')),
)

let persistTimer: number | null = null

export function persistRSSSearchState() {
  if (typeof window === 'undefined') return
  const payload: PersistedSnapshot = {
    subscriptionsMode: subscriptionsTabMode.value,
    panelMode: rssPanelMode.value,
    workbench: { ...rssWorkbench, sources: [...rssWorkbench.sources], groups: [...rssWorkbench.groups] },
    lastSearchedQuery: rssLastSearchedQuery.value,
    viewFilter: rssViewFilter.value,
    selectedHashes: [...rssSelectedHashes.value],
    userUnboundTmdb: rssUserUnboundTmdb.value,
    tmdbCandidates: rssTmdbCandidates.value,
    searchResult: rssSearchResult.value,
    shareCheckMap: rssShareCheckMap.value,
  }
  try {
    window.sessionStorage.setItem(STORAGE_KEY, JSON.stringify(payload))
  } catch {
    // If searchResult is too large for sessionStorage quota, keep full result in memory
    // and still persist lightweight workbench + mode state.
    try {
      window.sessionStorage.setItem(STORAGE_KEY, JSON.stringify({ ...payload, searchResult: null }))
    } catch {
      // ignore storage unavailable
    }
  }
}

function schedulePersist() {
  if (typeof window === 'undefined') return
  if (persistTimer !== null) window.clearTimeout(persistTimer)
  persistTimer = window.setTimeout(() => {
    persistTimer = null
    persistRSSSearchState()
  }, 150)
}

watch(
  [
    subscriptionsTabMode,
    rssPanelMode,
    rssEditingSubId,
    rssLastSearchedQuery,
    rssViewFilter,
    rssSelectedHashes,
    rssUserUnboundTmdb,
    rssTmdbCandidates,
    rssSearchResult,
    rssShareCheckMap,
  ],
  schedulePersist,
  { deep: false },
)

watch(rssWorkbench, schedulePersist, { deep: true })

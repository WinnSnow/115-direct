<script setup lang="ts">
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  Award,
  Check,
  CheckCircle2,
  ChevronDown,
  CloudDownload,
  Copy,
  Download,
  ExternalLink,
  Filter,
  FolderArchive,
  Layers,
  List,
  Lock,
  RefreshCw,
  RotateCcw,
  Rss,
  Search,
  Send,
  Share2,
  ShieldCheck,
  Sparkles,
  X,
  Zap,
} from 'lucide-vue-next'
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, useId, watch } from 'vue'
import { qbApi, rssApi, settingsApi } from '../api/endpoints'
import type {
  DiscoverSeasonSummary,
  RSSInspectResult,
  RSSSearchItem,
  RSSSearchResult,
  RSSShareCheckStatus,
  RSSSourceMeta,
  WeComAppInfo,
} from '../api/types'
import { pushToast, reportError } from '../stores/app'
import { copyToClipboard, formatBytes } from '../utils/format'
import MediaResourceRow from './MediaResourceRow.vue'

const props = withDefaults(
  defineProps<{
    tmdbKind: 'tv' | 'movie'
    tmdbId: number
    title: string
    suggestedQuery?: string
    originalTitle?: string
    aka?: string[]
    year?: number
    imdbId?: string
    seasons?: DiscoverSeasonSummary[]
    selectedSeason?: number
    libraryInLib?: boolean
    libraryTotalEpisodes?: number
    libraryBySeason?: Record<string, number>
    canWrite: boolean
    sources: RSSSourceMeta[]
    cmsEnabled: boolean
    detailLoading?: boolean
  }>(),
  {
    suggestedQuery: '',
    originalTitle: '',
    aka: () => [],
    year: 0,
    imdbId: '',
    seasons: () => [],
    selectedSeason: 0,
    libraryInLib: false,
    libraryTotalEpisodes: 0,
    libraryBySeason: () => ({}),
    detailLoading: false,
  },
)

const emit = defineEmits<{
  (e: 'update:selectedSeason', season: number): void
  (e: 'switch-to-subscribe'): void
  (e: 'open-raw-search', payload: { query: string; kind: 'tv' | 'movie'; tmdbId: number; title: string; season: number }): void
  (e: 'result-count', count: number): void
}>()

let capabilitiesLoadedAt = 0
const selectedSourceIds = ref<string[]>([])
const qbReady = ref(false)
const qbTag = ref('115-direct')
const wecomApps = ref<WeComAppInfo[]>([])

const searchKeyword = ref('')
const searching = ref(false)
const searchErr = ref('')
const searchResult = ref<RSSSearchResult | null>(null)
const shareCheckMap = ref<Record<string, RSSShareCheckStatus>>({})
const checkingShares = ref(false)
const submittingHash = ref('')
const batchBusy = ref<'' | 'offline' | 'qb' | 'cms' | 'wecom'>('')
const copiedHash = ref('')
const openMenuHash = ref('')

// On-demand .torrent / 115 share file-list inspection cache
const inspectMap = reactive<Record<string, RSSInspectResult>>({})
const inspectBusy = reactive<Record<string, boolean>>({})
const inspectErr = reactive<Record<string, string>>({})

// Trays & display modes
type Tray = 'filters' | 'sources'
const tray = defineModel<Tray | ''>('tray', { required: true })
const trayId = useId()
const filterButton = ref<HTMLButtonElement>()
const sourcesButton = ref<HTMLButtonElement>()
const panel = ref<HTMLElement>()
const viewport = ref<HTMLElement>()
const controls = ref<HTMLElement>()
const results = ref<HTMLElement>()
const tvDisplayMode = ref<'grouped' | 'flat'>('grouped')
const expandedEpisodeKeys = ref<Record<string, boolean>>({})
const expandAllEpisodes = ref(false)

type ScopeFilter = 'matched' | 'actionable' | 'all'
type ChannelFilter = 'all' | 'share115' | 'magnet'
type SortField = 'recommended' | 'seeders' | 'size' | 'quality' | 'episode' | 'time'

const scopeFilter = ref<ScopeFilter>('matched')
const channelFilter = ref<ChannelFilter>('all')
const hideYearMismatch = ref(false)
const hideDeadSeeds = ref(false)
const onlyPromoFree = ref(false)
const indexerFilter = ref<string>('')
const minResolution = ref<number>(0)
const packFilter = ref<'all' | 'pack' | 'single'>('all')
// Vue coerces non-empty number inputs to numbers, even without .number.
const epMin = ref<number | ''>('')
const epMax = ref<number | ''>('')
const recencyDays = ref<number>(0)
const groupFilter = ref<string>('')
const sourceFilter = ref<string>('')
const codecFilter = ref<string>('')
const hdrFilter = ref<string>('')
const includeText = ref<string>('')
const excludeText = ref<string>('')
const onlyVerifiedAlive = ref(false)

const sortField = ref<SortField>('recommended')
const sortDir = ref<'desc' | 'asc'>('desc')
const userPickedSort = ref(false)
const selectedHashes = ref<string[]>([])

const activeSeason = computed({
  get: () => (props.tmdbKind === 'tv' ? props.selectedSeason || 0 : 0),
  set: (val: number) => emit('update:selectedSeason', val),
})

const expectedSeasonEpisodes = computed(() => {
  if (props.tmdbKind !== 'tv' || !props.seasons?.length) return 0
  if (activeSeason.value > 0) {
    return props.seasons.find(s => s.season_number === activeSeason.value)?.episode_count || 0
  }
  if (props.seasons.length === 1) return props.seasons[0].episode_count || 0
  return 0
})

const aliasSuggestions = computed(() => {
  const list: string[] = []
  const seen = new Set<string>()
  const push = (raw?: string) => {
    const clean = (raw || '').trim()
    if (!clean || clean.length > 48) return
    const k = clean.toLowerCase()
    if (seen.has(k)) return
    seen.add(k)
    list.push(clean)
  }
  push(props.suggestedQuery)
  push(props.title)
  push(props.originalTitle)
  for (const a of props.aka || []) {
    push(a)
    if (list.length >= 5) break
  }
  return list
})

async function ensureCapabilitiesLoaded() {
  if (Date.now() - capabilitiesLoadedAt < 60_000) return
  const [qbRes, wcRes] = await Promise.all([
    qbApi.getConfig().catch(() => null),
    settingsApi.listWeComApps().catch(() => ({ items: [] as WeComAppInfo[] })),
  ])
  if (qbRes) {
    qbReady.value = Boolean(qbRes.enabled)
    qbTag.value = qbRes.tag || '115-direct'
  }
  wecomApps.value = wcRes.items || []
  capabilitiesLoadedAt = Date.now()
}

const YEAR_TOKEN_RE = /(?:^|[\s.([【（_-])((?:19[5-9]\d|20[0-3]\d))(?=[\s.)\]】）_-]|$)/g
const CAM_NOISE_RE = /\b(?:CAM|HDCAM|TS|HDTS|TC|HDTC|SCR|DVDScr)\b|枪版|抢先版/i

function detectItemYear(item: RSSSearchItem): number {
  if (item.parsed?.detected_year && item.parsed.detected_year > 1900) {
    return item.parsed.detected_year
  }
  const matches: number[] = []
  const cleaned = item.title.replace(/\[[0-9a-fA-F]{8}\]/g, ' ')
  YEAR_TOKEN_RE.lastIndex = 0
  let m: RegExpExecArray | null
  while ((m = YEAR_TOKEN_RE.exec(cleaned)) !== null) {
    const yr = Number(m[1])
    if (yr >= 1950 && yr <= 2035) matches.push(yr)
  }
  if (!matches.length) return 0
  if (props.year && matches.includes(props.year)) return props.year
  return matches[matches.length - 1]
}

function checkYearMismatch(item: RSSSearchItem): { mismatch: boolean; detectedYear: number } {
  const detectedYear = detectItemYear(item)
  if (typeof item.year_mismatch === 'boolean') {
    return { mismatch: item.year_mismatch, detectedYear }
  }
  const targetYear = props.year || 0
  if (!targetYear || targetYear < 1900 || !detectedYear) {
    return { mismatch: false, detectedYear }
  }
  if (props.tmdbKind === 'movie') {
    return { mismatch: detectedYear !== targetYear, detectedYear }
  }
  // Match FilterSpec.yearMismatch for older servers that omit false. Season
  // count says nothing about how many years passed between releases.
  return { mismatch: detectedYear < targetYear - 1, detectedYear }
}

function isPrivatePTItem(item: RSSSearchItem): boolean {
  if (item.is_private_torrent) return true
  if (item.deferred_torrent && !item.magnet) return true
  if (item.indexer) return true
  return (item.sources || []).some(s => {
    const low = s.toLowerCase()
    return low.startsWith('mp:') || low.includes('mteam') || low.includes('pt')
  })
}

function isEd2kItem(item: RSSSearchItem): boolean {
  return Boolean(item.magnet && item.magnet.trim().toLowerCase().startsWith('ed2k://'))
}

function canSendToQB(item: RSSSearchItem): boolean {
  if (!qbReady.value || item.kind === 'share115' || isEd2kItem(item)) return false
  return Boolean(item.info_hash || item.magnet || item.deferred_torrent)
}

function splitKw(text: string): string[] {
  return text
    .split(/[,，\n]+/)
    .map(s => s.trim())
    .filter(Boolean)
}

function applyDefaultSort(res?: RSSSearchResult | null) {
  if (props.tmdbKind === 'movie') {
    sortField.value = 'recommended'
    sortDir.value = 'desc'
    return
  }
  const libTotal = res?.library_summary?.total_episodes ?? props.libraryTotalEpisodes ?? 0
  sortField.value = 'episode'
  sortDir.value = libTotal === 0 ? 'asc' : 'desc'
}

// 1-Click bi-directional sort pill handler
function clickSortPill(field: SortField) {
  userPickedSort.value = true
  if (field === 'recommended') {
    sortField.value = 'recommended'
    sortDir.value = 'desc'
    return
  }
  if (sortField.value === field) {
    sortDir.value = sortDir.value === 'desc' ? 'asc' : 'desc'
  } else {
    sortField.value = field
    // Default first-click direction: ascending for episode (E01->), descending for seeders/size/quality/time!
    sortDir.value = field === 'episode' ? 'asc' : 'desc'
  }
}

let pendingSearch: AbortController | undefined

async function runSearch(overrideKeyword?: string) {
  const q = (overrideKeyword !== undefined ? overrideKeyword : searchKeyword.value).trim() || props.suggestedQuery || props.title
  if (!q || props.detailLoading) return
  if (tray.value === 'sources') tray.value = ''
  if (overrideKeyword !== undefined) searchKeyword.value = q
  pendingSearch?.abort()
  const controller = new AbortController()
  pendingSearch = controller
  searching.value = true
  searchErr.value = ''
  openMenuHash.value = ''
  try {
    if (!selectedSourceIds.value.length) selectDefaultSources()
    await ensureCapabilitiesLoaded()
    if (controller.signal.aborted) return
    const res = await rssApi.search({
      query: q,
      media_title: props.title,
      media_aliases: props.aka.length ? props.aka : undefined,
      sources: selectedSourceIds.value.length ? selectedSourceIds.value : undefined,
      min_resolution: 0,
      exclude_batch: false,
      // The year rule depends on the type even for a Douban-only result.
      tmdb_kind: props.tmdbKind,
      tmdb_id: props.tmdbId > 0 ? props.tmdbId : undefined,
      expected_year: props.year || undefined,
      imdb_id: props.imdbId || undefined,
      original_title: props.originalTitle || undefined,
      season: 0,
      skip_in_library: true,
      allow_upgrade: true,
      skip_watched_upgrade: false,
      auto_match_tmdb: false,
    }, controller.signal)
    if (controller.signal.aborted) return
    searchResult.value = res
    shareCheckMap.value = {}
    selectedHashes.value = []
    expandedEpisodeKeys.value = {}
    if (!userPickedSort.value) {
      applyDefaultSort(res)
    }
    emit('result-count', (res.items || []).filter(i => i.matched).length)
  } catch (err) {
    if (controller.signal.aborted) return
    searchErr.value = err instanceof Error ? err.message : '搜索资源失败'
  } finally {
    if (pendingSearch === controller) {
      pendingSearch = undefined
      searching.value = false
    }
  }
}

const workSignature = computed(() => `${props.tmdbKind}:${props.tmdbId}:${props.title}:${props.year || 0}`)

// A Douban result can acquire its TMDB ID in the same render that finishes
// loading details. Treat those changes as one search, not two independent ones.
watch(
  [workSignature, () => props.detailLoading],
  ([signature, loading], [previous]) => {
    if (signature !== previous) {
      userPickedSort.value = false
      resetFilters()
      applyDefaultSort(null)
      tvDisplayMode.value = 'grouped'
    }
    if (signature !== previous || !searchKeyword.value || searchKeyword.value === props.title) {
      searchKeyword.value = props.suggestedQuery || props.title
    }
    if (!loading) void runSearch()
  },
  { immediate: true },
)

// Note: activeSeason switches instantaneously on the client (0ms, no network re-fetch)
// because runSearch() fetches with season=0 so all literal seasons & TMDB auto-alignments are preserved.

function resetFilters() {
  scopeFilter.value = 'matched'
  channelFilter.value = 'all'
  hideYearMismatch.value = false
  hideDeadSeeds.value = false
  onlyPromoFree.value = false
  indexerFilter.value = ''
  minResolution.value = 0
  packFilter.value = 'all'
  epMin.value = ''
  epMax.value = ''
  recencyDays.value = 0
  groupFilter.value = ''
  sourceFilter.value = ''
  codecFilter.value = ''
  hdrFilter.value = ''
  includeText.value = ''
  excludeText.value = ''
  onlyVerifiedAlive.value = false
}

function toggleSource(id: string) {
  const idx = selectedSourceIds.value.indexOf(id)
  if (idx >= 0) {
    if (selectedSourceIds.value.length <= 1) {
      pushToast('请至少保留一个检索源', 'warn')
      return
    }
    selectedSourceIds.value.splice(idx, 1)
  } else {
    selectedSourceIds.value.push(id)
  }
}

function selectDefaultSources() {
  selectedSourceIds.value = props.sources.filter(s => s.default_enabled).map(s => s.id)
}

interface EnrichedItem {
  raw: RSSSearchItem
  effectiveMatched: boolean
  effectiveReason: string
  yearMismatch: boolean
  detectedYear: number
  isPrivatePT: boolean
  isEd2k: boolean
  score: number
}

function scoreCandidate(item: RSSSearchItem, yearMismatch: boolean): number {
  let s = 0
  if (yearMismatch) s -= 2000
  if (CAM_NOISE_RE.test(item.title)) s -= 900
  if (item.parsed.is_non_video) s -= 1500

  const st = shareCheckMap.value[item.info_hash]
  if (item.kind === 'share115') {
    if (st?.alive === true) s += 460
    else if (st?.alive === false) s -= 3000
    else s += 320
  } else if (!isEd2kItem(item)) {
    s += 180
  } else {
    s += 120
  }

  // Factor in seeders health and PT free promo!
  if (typeof item.seeders === 'number') {
    if (item.seeders === 0) s -= 260
    else s += Math.min(95, Math.round(Math.log2(item.seeders + 1) * 14))
  }
  if (typeof item.download_volume_factor === 'number') {
    if (item.download_volume_factor === 0) s += 35
    else if (item.download_volume_factor <= 0.5) s += 18
  }

  const res = st?.detected_resolution || item.parsed.quality?.resolution || 0
  if (res >= 2160) s += 260
  else if (res >= 1080) s += 170
  else if (res >= 720) s += 80

  const hdr = (item.parsed.quality?.hdr || '').toUpperCase()
  if (hdr.includes('DV') || hdr.includes('DOLBY')) s += 55
  else if (hdr) s += 35

  if (/\b(?:REMUX|BLURAY|BLU-RAY)\b/i.test(item.title)) s += 45
  else if (/\bWEB(?:-?DL|RIP)?\b/i.test(item.title)) s += 25

  if (item.library_status === 'new') s += 30
  else if (item.library_status === 'upgrade') s += 25

  if (item.size_bytes && item.size_bytes > 0) {
    s += Math.min(40, Math.round(item.size_bytes / (1024 * 1024 * 1024)))
  }
  return s
}

const enrichedAll = computed<EnrichedItem[]>(() => {
  const rawList = searchResult.value?.items || []
  if (!rawList.length) return []
  const incKws = splitKw(includeText.value).map(s => s.toLowerCase())
  const excKws = splitKw(excludeText.value).map(s => s.toLowerCase())

  return rawList.map(item => {
    let matched = item.matched
    let reason = item.filter_reason || ''
    const st = shareCheckMap.value[item.info_hash]
    if (item.kind === 'share115' && st && !st.alive) {
      matched = false
      reason = `115 分享已失效：${st.reason || '已过期'}`
    }
    const { mismatch: yearMismatch, detectedYear } = checkYearMismatch(item)
    const effRes = (st?.alive && st.detected_resolution) || item.parsed.quality?.resolution || 0

    // Instant client-side season filter for multi-season TV works (never rewrites S01 into S02!)
    if (matched && props.tmdbKind === 'tv' && activeSeason.value > 0 && (props.seasons?.length || 0) > 1) {
      const wantS = activeSeason.value
      if (item.parsed.is_season_pack) {
        const sStart = item.parsed.raw_season || item.parsed.season || 0
        const sEnd = item.parsed.season_end && item.parsed.season_end >= sStart ? item.parsed.season_end : sStart
        if (sStart > 0 && (wantS < sStart || wantS > sEnd)) {
          matched = false
          reason = sEnd > sStart ? `季范围 S${String(sStart).padStart(2, '0')}-S${String(sEnd).padStart(2, '0')} 与第 ${wantS} 季不符` : `第 ${sStart} 季全集（当前选第 ${wantS} 季）`
        }
      } else if (item.parsed.has_episode) {
        const itemS = item.parsed.season || item.parsed.raw_season || 0
        if (itemS > 0 && itemS !== wantS) {
          matched = false
          reason = `属于第 ${itemS} 季（当前选第 ${wantS} 季）`
        }
      }
    }

    if (matched && minResolution.value > 0 && effRes < minResolution.value) {
      matched = false
      reason = effRes ? `清晰度 ${effRes}P 低于 ${minResolution.value}P` : '未标明清晰度'
    }
    const searchHay = `${item.title} ${item.subtitle || ''}`.toLowerCase()
    if (matched && incKws.length > 0) {
      const miss = incKws.find(k => !searchHay.includes(k))
      if (miss) {
        matched = false
        reason = `缺少关键词：${miss}`
      }
    }
    if (matched && excKws.length > 0) {
      const hit = excKws.find(k => searchHay.includes(k))
      if (hit) {
        matched = false
        reason = `命中排除词：${hit}`
      }
    }

    return {
      raw: item,
      effectiveMatched: matched,
      effectiveReason: reason,
      yearMismatch,
      detectedYear,
      isPrivatePT: isPrivatePTItem(item),
      isEd2k: isEd2kItem(item),
      score: scoreCandidate(item, yearMismatch),
    }
  })
})

const yearMismatchCount = computed(() =>
  enrichedAll.value.filter(e => e.effectiveMatched && e.yearMismatch).length,
)

const deadSeedCount = computed(() =>
  enrichedAll.value.filter(e => e.effectiveMatched && typeof e.raw.seeders === 'number' && e.raw.seeders === 0).length,
)

const promoFreeCount = computed(() =>
  enrichedAll.value.filter(
    e =>
      e.effectiveMatched &&
      typeof e.raw.download_volume_factor === 'number' &&
      e.raw.download_volume_factor < 1,
  ).length,
)

const INDEXER_NAMES: Record<string, string> = {
  audiences: '观众',
  pttime: 'PTTime',
  mteam: '馒头',
  'm-team': '馒头',
  hdsky: 'HDSky',
  chdbits: '彩虹岛',
  ourbits: '我堡',
  pterclub: '猫站',
  springsunday: '春天',
  ssd: '春天',
  frds: '朋友',
}

function friendlyIndexer(raw?: string): string {
  const s = (raw || '').trim()
  if (!s) return ''
  return INDEXER_NAMES[s.toLowerCase()] || s
}

// Dynamic sub-indexer pills (e.g. 观众 (12) | PTTime (8))
const facetIndexers = computed(() => {
  const counts = new Map<string, { raw: string; label: string; count: number }>()
  for (const e of enrichedAll.value) {
    if (!e.effectiveMatched) continue
    const raw = (e.raw.indexer || '').trim()
    if (!raw) continue
    const k = raw.toLowerCase()
    const prev = counts.get(k)
    if (prev) prev.count++
    else counts.set(k, { raw, label: friendlyIndexer(raw), count: 1 })
  }
  return [...counts.values()].sort((a, b) => b.count - a.count)
})

const facetGroups = computed(() => {
  const counts = new Map<string, number>()
  for (const e of enrichedAll.value) {
    if (!e.effectiveMatched) continue
    const g = (e.raw.parsed.group || '').trim()
    if (g) counts.set(g, (counts.get(g) || 0) + 1)
  }
  return [...counts.entries()].sort((a, b) => b[1] - a[1]).slice(0, 12)
})

const facetCodecs = computed(() => {
  const set = new Set<string>()
  for (const e of enrichedAll.value) {
    const c = (e.raw.parsed.quality?.codec || '').trim().toUpperCase()
    if (c) set.add(c)
  }
  return [...set]
})

const facetHdrs = computed(() => {
  const set = new Set<string>()
  for (const e of enrichedAll.value) {
    const h = (e.raw.parsed.quality?.hdr || '').trim().toUpperCase()
    if (h) set.add(h)
  }
  return [...set]
})

function itemPubMs(it: RSSSearchItem): number {
  if (!it.pub_date) return 0
  const ms = Date.parse(it.pub_date)
  return Number.isFinite(ms) ? ms : 0
}

function isPackItem(it: RSSSearchItem): boolean {
  if (it.parsed.is_season_pack || it.parsed.is_batch) return true
  if (it.parsed.episode && it.parsed.episode_end && it.parsed.episode_end > it.parsed.episode) return true
  return false
}

const filteredItems = computed<EnrichedItem[]>(() => {
  const now = Date.now()
  const minEp = epMin.value || null
  const maxEp = epMax.value || null

  return enrichedAll.value.filter(e => {
    const it = e.raw
    if (scopeFilter.value === 'matched' && !e.effectiveMatched) return false
    if (scopeFilter.value === 'actionable') {
      if (!e.effectiveMatched) return false
      if (it.library_status !== 'new' && it.library_status !== 'upgrade') return false
    }
    if (hideYearMismatch.value && e.yearMismatch) return false
    if (hideDeadSeeds.value && typeof it.seeders === 'number' && it.seeders === 0) return false
    if (onlyPromoFree.value) {
      if (typeof it.download_volume_factor !== 'number' || it.download_volume_factor >= 1) return false
    }
    if (indexerFilter.value && (it.indexer || '').toLowerCase() !== indexerFilter.value.toLowerCase()) {
      return false
    }

    const itemKind = it.kind || 'magnet'
    if (channelFilter.value !== 'all' && itemKind !== channelFilter.value) return false

    if (packFilter.value === 'pack' && !isPackItem(it)) return false
    if (packFilter.value === 'single' && isPackItem(it)) return false

    if (minEp !== null || maxEp !== null) {
      if (!it.parsed.has_episode || !it.parsed.episode) return false
      const start = it.parsed.episode
      const end = it.parsed.episode_end && it.parsed.episode_end > start ? it.parsed.episode_end : start
      if (minEp !== null && end < minEp) return false
      if (maxEp !== null && start > maxEp) return false
    }

    if (recencyDays.value > 0) {
      const ms = itemPubMs(it)
      if (!ms || now - ms > recencyDays.value * 86_400_000) return false
    }

    if (groupFilter.value && (it.parsed.group || '').toLowerCase() !== groupFilter.value.toLowerCase()) return false
    if (sourceFilter.value && !(it.sources || []).includes(sourceFilter.value)) return false
    if (codecFilter.value && (it.parsed.quality?.codec || '').toUpperCase() !== codecFilter.value) return false
    if (hdrFilter.value && (it.parsed.quality?.hdr || '').toUpperCase() !== hdrFilter.value) return false
    if (onlyVerifiedAlive.value && (itemKind !== 'share115' || shareCheckMap.value[it.info_hash]?.alive !== true)) {
      return false
    }
    return true
  })
})

function compareEntries(a: EnrichedItem, b: EnrichedItem): number {
  if (a.yearMismatch !== b.yearMismatch) return a.yearMismatch ? 1 : -1
  if (a.effectiveMatched !== b.effectiveMatched) return a.effectiveMatched ? -1 : 1

  const mul = sortDir.value === 'asc' ? -1 : 1
  const field = sortField.value

  if (field === 'recommended') {
    if (b.score !== a.score) return b.score - a.score
    return itemPubMs(b.raw) - itemPubMs(a.raw)
  }

  if (field === 'seeders') {
    const hasA = typeof a.raw.seeders === 'number'
    const hasB = typeof b.raw.seeders === 'number'
    if (hasA !== hasB) return hasA ? -1 : 1
    const sa = a.raw.seeders ?? 0
    const sb = b.raw.seeders ?? 0
    if (sa !== sb) return (sb - sa) * mul
    return b.score - a.score
  }

  if (field === 'size') {
    const sza = inspectMap[a.raw.info_hash]?.total_size_bytes || a.raw.size_bytes || 0
    const szb = inspectMap[b.raw.info_hash]?.total_size_bytes || b.raw.size_bytes || 0
    const hasA = sza > 0
    const hasB = szb > 0
    if (hasA !== hasB) return hasA ? -1 : 1
    if (szb !== sza) return (szb - sza) * mul
    return b.score - a.score
  }

  if (field === 'quality') {
    const ra = a.raw.parsed.quality?.resolution || 0
    const rb = b.raw.parsed.quality?.resolution || 0
    if (rb !== ra) return (rb - ra) * mul
    return b.score - a.score
  }

  if (field === 'episode') {
    if (sortDir.value === 'asc') {
      const sa = a.raw.parsed.season || a.raw.parsed.raw_season || 99
      const sb = b.raw.parsed.season || b.raw.parsed.raw_season || 99
      if (sa !== sb) return sa - sb
      const ea = a.raw.parsed.episode || a.raw.parsed.raw_episode || 9999
      const eb = b.raw.parsed.episode || b.raw.parsed.raw_episode || 9999
      if (ea !== eb) return ea - eb
      return b.score - a.score
    }
    const sa = a.raw.parsed.season || a.raw.parsed.raw_season || 0
    const sb = b.raw.parsed.season || b.raw.parsed.raw_season || 0
    if (sa !== sb) return sb - sa
    const ea = a.raw.parsed.episode_end || a.raw.parsed.episode || a.raw.parsed.raw_episode || 0
    const eb = b.raw.parsed.episode_end || b.raw.parsed.episode || b.raw.parsed.raw_episode || 0
    if (ea !== eb) return eb - ea
    return b.score - a.score
  }

  // time
  const ta = itemPubMs(a.raw)
  const tb = itemPubMs(b.raw)
  const hasA = ta > 0
  const hasB = tb > 0
  if (hasA !== hasB) return hasA ? -1 : 1
  if (tb !== ta) return (tb - ta) * mul
  return b.score - a.score
}

const sortedItems = computed<EnrichedItem[]>(() => {
  const copy = [...filteredItems.value]
  copy.sort(compareEntries)
  return copy
})

// Movie Top Curated Highlights
const movieHighlights = computed<Array<{ tag: string; item: EnrichedItem }>>(() => {
  if (props.tmdbKind !== 'movie' || sortField.value !== 'recommended') return []
  const candidates = sortedItems.value.filter(
    e => e.effectiveMatched && !e.yearMismatch && !CAM_NOISE_RE.test(e.raw.title) && !e.raw.parsed.is_non_video,
  )
  if (!candidates.length) return []
  const picks: Array<{ tag: string; item: EnrichedItem }> = []
  const bestShare = candidates.find(e => e.raw.kind === 'share115')
  const bestOverall = candidates[0]

  if (bestShare) picks.push({ tag: '最佳 115 秒转存', item: bestShare })
  const second = candidates.find(
    e =>
      e.raw.info_hash !== bestShare?.raw.info_hash &&
      ((e.raw.parsed.quality?.resolution || 0) >= 2160 || e.raw.kind !== 'share115'),
  )
  if (!picks.length && bestOverall) {
    picks.push({ tag: '综合首选源', item: bestOverall })
  } else if (second && picks.length < 2) {
    const label = (second.raw.parsed.quality?.resolution || 0) >= 2160 ? '高码 4K 优选' : '高做种备选'
    picks.push({ tag: label, item: second })
  }
  return picks
})

interface EpisodeFoldGroup {
  key: string
  season: number
  episode: number
  label: string
  primary: EnrichedItem
  alternates: EnrichedItem[]
}

const tvGroupedSections = computed(() => {
  if (props.tmdbKind !== 'tv') {
    return { packs: [] as EnrichedItem[], episodes: [] as EpisodeFoldGroup[], others: [] as EnrichedItem[] }
  }
  const packs: EnrichedItem[] = []
  const epBuckets = new Map<string, { season: number; episode: number; label: string; items: EnrichedItem[] }>()
  const others: EnrichedItem[] = []

  for (const entry of sortedItems.value) {
    const p = entry.raw.parsed
    if (isPackItem(entry.raw)) {
      packs.push(entry)
      continue
    }
    const ep = p.episode || p.raw_episode || 0
    if (p.has_episode && ep > 0) {
      const s = p.season || p.raw_season || activeSeason.value || 1
      const key = `S${String(s).padStart(2, '0')}E${String(ep).padStart(3, '0')}`
      const label = p.episode_label || `S${String(s).padStart(2, '0')}E${String(ep).padStart(2, '0')}`
      let bucket = epBuckets.get(key)
      if (!bucket) {
        bucket = { season: s, episode: ep, label, items: [] }
        epBuckets.set(key, bucket)
      }
      bucket.items.push(entry)
    } else {
      others.push(entry)
    }
  }

  const episodes: EpisodeFoldGroup[] = []
  for (const [key, bucket] of epBuckets.entries()) {
    // sortedItems already applied compareEntries, so bucket.items[0] is the top item for the active sort!
    const primary = bucket.items[0]
    episodes.push({
      key,
      season: bucket.season,
      episode: bucket.episode,
      label: bucket.label,
      primary,
      alternates: bucket.items.slice(1),
    })
  }

  episodes.sort((a, b) => {
    if (a.primary.yearMismatch !== b.primary.yearMismatch) return a.primary.yearMismatch ? 1 : -1
    if (sortField.value === 'episode') {
      if (sortDir.value === 'asc') {
        if (a.season !== b.season) return a.season - b.season
        return a.episode - b.episode
      }
      if (a.season !== b.season) return b.season - a.season
      return b.episode - a.episode
    }
    return compareEntries(a.primary, b.primary)
  })

  return { packs, episodes, others }
})

const countsSummary = computed(() => {
  let matched = 0
  let actionable = 0
  let share115 = 0
  let magnet = 0
  for (const e of enrichedAll.value) {
    if (e.effectiveMatched) {
      matched++
      if (e.raw.kind === 'share115') share115++
      else magnet++
      if (e.raw.library_status === 'new' || e.raw.library_status === 'upgrade') actionable++
    }
  }
  return { total: enrichedAll.value.length, matched, actionable, share115, magnet }
})

const share115Total = computed(() =>
  filteredItems.value.filter(({ raw }) => raw.kind === 'share115' && raw.share_url).length,
)

const activeFilterChips = computed(() => {
  const chips: Array<{ key: string; label: string; clear: () => void }> = []
  if (indexerFilter.value) {
    chips.push({
      key: 'idx',
      label: `站点: ${friendlyIndexer(indexerFilter.value)}`,
      clear: () => { indexerFilter.value = '' },
    })
  }
  if (hideDeadSeeds.value) {
    chips.push({ key: 'dead', label: '已隐藏死种 (↑0)', clear: () => { hideDeadSeeds.value = false } })
  }
  if (onlyPromoFree.value) {
    chips.push({ key: 'free', label: '仅看免费/促销', clear: () => { onlyPromoFree.value = false } })
  }
  if (minResolution.value > 0) {
    chips.push({
      key: 'res',
      label: minResolution.value >= 2160 ? '4K / 2160P' : `${minResolution.value}P+`,
      clear: () => { minResolution.value = 0 },
    })
  }
  if (packFilter.value !== 'all') {
    chips.push({
      key: 'pack',
      label: packFilter.value === 'pack' ? '仅全季/合集包' : '仅单集',
      clear: () => { packFilter.value = 'all' },
    })
  }
  if (epMin.value || epMax.value) {
    chips.push({
      key: 'ep',
      label: `集数 ${epMin.value || 1}–${epMax.value || '最新'}`,
      clear: () => { epMin.value = ''; epMax.value = '' },
    })
  }
  if (recencyDays.value > 0) {
    chips.push({
      key: 'days',
      label: recencyDays.value === 1 ? '24h 内' : `${recencyDays.value} 天内`,
      clear: () => { recencyDays.value = 0 },
    })
  }
  if (groupFilter.value) {
    chips.push({ key: 'grp', label: `压制组: ${groupFilter.value}`, clear: () => { groupFilter.value = '' } })
  }
  if (codecFilter.value) {
    chips.push({ key: 'codec', label: `编码: ${codecFilter.value}`, clear: () => { codecFilter.value = '' } })
  }
  if (hdrFilter.value) {
    chips.push({ key: 'hdr', label: `HDR: ${hdrFilter.value}`, clear: () => { hdrFilter.value = '' } })
  }
  if (sourceFilter.value) {
    const sName = searchResult.value?.source_results?.find(s => s.id === sourceFilter.value)?.name || sourceFilter.value
    chips.push({ key: 'src', label: `来源: ${sName}`, clear: () => { sourceFilter.value = '' } })
  }
  if (includeText.value.trim()) {
    chips.push({ key: 'inc', label: `含: ${includeText.value.trim()}`, clear: () => { includeText.value = '' } })
  }
  if (excludeText.value.trim()) {
    chips.push({ key: 'exc', label: `排: ${excludeText.value.trim()}`, clear: () => { excludeText.value = '' } })
  }
  if (onlyVerifiedAlive.value) {
    chips.push({ key: 'alive', label: '仅已验活 115', clear: () => { onlyVerifiedAlive.value = false } })
  }
  return chips
})

function isEpisodeExpanded(key: string): boolean {
  return expandAllEpisodes.value || Boolean(expandedEpisodeKeys.value[key])
}

function toggleEpisodeFold(key: string) {
  if (expandAllEpisodes.value) {
    expandAllEpisodes.value = false
    expandedEpisodeKeys.value = { [key]: false }
    return
  }
  expandedEpisodeKeys.value[key] = !expandedEpisodeKeys.value[key]
}

const selectedSet = computed(() => new Set(selectedHashes.value))

function toggleSelect(hash: string) {
  const idx = selectedHashes.value.indexOf(hash)
  if (idx >= 0) selectedHashes.value.splice(idx, 1)
  else selectedHashes.value.push(hash)
}

function selectAllVisible() {
  const visible = sortedItems.value.filter(e => e.effectiveMatched && !e.yearMismatch).map(e => e.raw.info_hash)
  if (!visible.length) return
  if (visible.every(h => selectedSet.value.has(h))) selectedHashes.value = []
  else selectedHashes.value = visible
}

function itemResourceURL(it: RSSSearchItem): string {
  return (it.kind === 'share115' ? it.share_url : it.magnet) || it.share_url || it.magnet || ''
}

async function copyLink(it: RSSSearchItem) {
  const url = itemResourceURL(it)
  if (!url) {
    pushToast('该条目为 PT 种子源，可直接点「qB 下载」或「原帖」查看', 'info')
    return
  }
  const ok = await copyToClipboard(url)
  if (ok) {
    copiedHash.value = it.info_hash
    pushToast(it.kind === 'share115' ? '已复制 115 分享链接' : '已复制下载链接', 'ok')
    window.setTimeout(() => {
      if (copiedHash.value === it.info_hash) copiedHash.value = ''
    }, 1800)
  } else {
    pushToast('复制失败，请手动复制', 'warn')
  }
}

async function inspectItemFiles(it: RSSSearchItem) {
  const key = it.info_hash
  if (inspectBusy[key]) return
  inspectBusy[key] = true
  inspectErr[key] = ''
  try {
    const res = await rssApi.inspectItem({
      kind: it.kind || 'magnet',
      info_hash: it.info_hash,
      share_url: it.share_url,
      share_code: it.share_code,
      season_hint:
        it.parsed.season_end && it.parsed.season_end > (it.parsed.season || 0)
          ? undefined
          : it.parsed.season || activeSeason.value || undefined,
    })
    inspectMap[key] = res
    if (it.kind === 'share115' && typeof res.alive === 'boolean') {
      shareCheckMap.value = {
        ...shareCheckMap.value,
        [key]: {
          info_hash: key,
          alive: res.alive,
          reason: res.reason,
          detected_resolution: res.detected_resolution,
          probed_episodes: res.probed_episodes,
          probed_episodes_complete: res.probed_episodes_complete,
          checked_at: new Date().toISOString(),
        },
      }
    }
  } catch (err) {
    inspectErr[key] = err instanceof Error ? err.message : '读取种子文件清单失败（待后端启用 /api/v1/rss/inspect）'
  } finally {
    inspectBusy[key] = false
  }
}

async function verifyShareLinks(single?: RSSSearchItem) {
  const raw = single
    ? [single]
    : sortedItems.value
        .map(e => e.raw)
        .filter(i => i.kind === 'share115' && i.share_url)
        .slice(0, 30)
  if (!raw.length) {
    pushToast('当前列表中没有可校验的 115 分享链接', 'info')
    return
  }
  checkingShares.value = true
  try {
    const res = await rssApi.checkShares(
      raw.map(it => ({
        info_hash: it.info_hash,
        share_url: it.share_url!,
        share_code: it.share_code || '',
      })),
    )
    shareCheckMap.value = { ...shareCheckMap.value, ...(res.results || {}) }
    const vals = Object.values(res.results || {})
    const alive = vals.filter(v => v.alive).length
    const dead = vals.length - alive
    pushToast(
      dead > 0 ? `验链完成：有效 ${alive} 条，失效 ${dead} 条` : `验链完成：${alive} 条 115 分享全部有效`,
      dead > 0 ? 'warn' : 'ok',
    )
  } catch (err) {
    reportError(err, '115 分享验链失败')
  } finally {
    checkingShares.value = false
  }
}

async function submitIngest(items: RSSSearchItem[]) {
  if (!items.length) return
  if (items.length === 1) submittingHash.value = items[0].info_hash
  else batchBusy.value = 'offline'
  try {
    const shareCnt = items.filter(t => t.kind === 'share115').length
    const magCnt = items.length - shareCnt
    const res = await rssApi.offline({
      items: items.map(it => ({
        kind: it.kind || 'magnet',
        info_hash: it.info_hash,
        title: it.title,
        magnet: it.magnet || '',
        share_url: it.share_url || '',
        share_code: it.share_code || '',
        source: it.sources[0] || '',
        season: it.parsed.season || activeSeason.value || 0,
        episode: it.parsed.episode || 0,
        episode_end: it.parsed.episode_end || 0,
        quality_label: it.parsed.quality_label || '',
        pub_date: it.pub_date,
      })),
      tmdb_kind: props.tmdbId > 0 ? props.tmdbKind : '',
      tmdb_id: props.tmdbId > 0 ? props.tmdbId : 0,
      season: activeSeason.value,
      auto_organize: true,
    })
    const parts: string[] = []
    if (shareCnt > 0) parts.push(`${shareCnt} 条 115 秒转存`)
    if (magCnt > 0) parts.push(`${magCnt} 条 115 离线`)
    pushToast(`已提交 ${res.submitted} 项（${parts.join(' + ')}），完成后自动刮削入库`, 'ok')
    if (items.length > 1) selectedHashes.value = []
  } catch (err) {
    reportError(err, '提交入库失败')
  } finally {
    submittingHash.value = ''
    batchBusy.value = ''
  }
}

async function submitQB(items: RSSSearchItem[]) {
  const valid = items.filter(canSendToQB)
  if (!valid.length) {
    pushToast('所选资源不支持 qBittorrent 下载（仅支持磁力与 PT 种子）', 'warn')
    return
  }
  if (valid.length === 1) submittingHash.value = valid[0].info_hash
  else batchBusy.value = 'qb'
  try {
    const res = await rssApi.submitQB({
      items: valid.map(it => ({
        kind: it.kind || 'magnet',
        info_hash: it.info_hash,
        title: it.title,
        magnet: it.magnet || '',
        share_url: it.share_url || '',
        share_code: it.share_code || '',
        source: it.sources[0] || '',
        season: it.parsed.season || activeSeason.value || 0,
        episode: it.parsed.episode || 0,
        episode_end: it.parsed.episode_end || 0,
        quality_label: it.parsed.quality_label || '',
        pub_date: it.pub_date,
      })),
      tmdb_kind: props.tmdbId > 0 ? props.tmdbKind : '',
      tmdb_id: props.tmdbId > 0 ? props.tmdbId : 0,
      season: activeSeason.value,
      auto_organize: true,
    })
    pushToast(`已提交 ${res.submitted} 项至 qBittorrent（标签 ${qbTag.value}），下载完自动上传入库`, 'ok')
    if (items.length > 1) selectedHashes.value = []
  } catch (err) {
    reportError(err, '提交 qBittorrent 失败')
  } finally {
    submittingHash.value = ''
    batchBusy.value = ''
  }
}

async function submitCMS(items: RSSSearchItem[]) {
  const payload = items
    .map(it => ({ title: it.title, url: itemResourceURL(it), kind: it.kind || 'magnet' }))
    .filter(x => x.url)
  if (!payload.length) {
    pushToast('所选条目没有可直接推送给 CMS 的链接', 'warn')
    return
  }
  batchBusy.value = 'cms'
  try {
    const res = await rssApi.pushCMS(payload)
    if (res.failed === 0) {
      pushToast(`已推送 ${res.submitted} 条资源至 Cloud Media Sync`, 'ok')
      if (items.length > 1) selectedHashes.value = []
    } else {
      pushToast(`CMS 推送：成功 ${res.submitted} 条，失败 ${res.failed} 条`, res.submitted > 0 ? 'warn' : 'danger')
    }
  } catch (err) {
    reportError(err, '推送至 CMS 失败')
  } finally {
    batchBusy.value = ''
  }
}

async function submitWeCom(items: RSSSearchItem[]) {
  if (!wecomApps.value.length) {
    pushToast('尚未配置可用的企业微信应用', 'warn')
    return
  }
  const extra = wecomApps.value.find(a => !a.is_primary)
  const app = extra || wecomApps.value[0]
  const links = items.map(it => ({ title: it.title, url: itemResourceURL(it) })).filter(x => x.url)
  if (!links.length) {
    pushToast('所选条目没有可推送的直链或分享链接', 'warn')
    return
  }
  batchBusy.value = 'wecom'
  try {
    await settingsApi.pushWeComMessage({ app_id: app.id, items: links })
    pushToast(`已推送 ${links.length} 条链接至「${app.name}」`, 'ok')
    if (items.length > 1) selectedHashes.value = []
  } catch (err) {
    reportError(err, '推送至企业微信失败')
  } finally {
    batchBusy.value = ''
  }
}

function runPrimaryAction(entry: EnrichedItem) {
  if (entry.isPrivatePT && qbReady.value) {
    void submitQB([entry.raw])
    return
  }
  void submitIngest([entry.raw])
}

function selectedRawItems(): RSSSearchItem[] {
  return enrichedAll.value.filter(e => selectedSet.value.has(e.raw.info_hash)).map(e => e.raw)
}

function seasonLibCount(sNum: number): number {
  return props.libraryBySeason?.[String(sNum)] || 0
}

function closeRowMenu() {
  openMenuHash.value = ''
}

// In compact layouts the tray is part of the same native scroll flow as the rows.
// In a wide modal it's docked to the right, outside that scroll flow.
function inlineTray() {
  return panel.value && getComputedStyle(panel.value).position !== 'absolute'
}

async function toggleTray(next: Tray) {
  if (tray.value === next) {
    tray.value = ''
    return
  }
  tray.value = next
  await nextTick()
  panel.value?.focus({ preventScroll: true })
  if (inlineTray()) panel.value?.scrollIntoView({ block: 'start' })
  else if (!pinControls.value) showFirstResult()
}

function closeTray() {
  const trigger = tray.value === 'filters' ? filterButton : sourcesButton
  tray.value = ''
  trigger.value?.focus()
}

function onEscape(event: KeyboardEvent) {
  if (tray.value && !event.isComposing && !event.defaultPrevented) {
    event.stopPropagation()
    closeTray()
  }
}

async function viewResults() {
  tray.value = ''
  await nextTick()
  results.value?.focus({ preventScroll: true })
  showFirstResult()
}

function showFirstResult() {
  const root = viewport.value
  const header = controls.value
  if (!root || !header) return
  root.scrollTop = header.offsetHeight * 2 <= root.clientHeight ? 0 : header.offsetHeight
}

// Keep the first match visible after editing filters without pulling an inline
// form away from the user's cursor. Never hijack wheel or touch events.
watch([activeFilterChips, scopeFilter, channelFilter, hideYearMismatch, activeSeason, searchResult], () => {
  if (inlineTray()) return
  if (panel.value) showFirstResult()
  else if (viewport.value) viewport.value.scrollTop = 0
}, { flush: 'post' })

// A tall season / site list, a short viewport or the batch bar may leave too
// little space to pin controls. Let them scroll away in that case.
const pinControls = ref(false)
let resizeObserver: ResizeObserver | undefined
onMounted(() => {
  window.addEventListener('click', closeRowMenu)
  const root = viewport.value
  const header = controls.value
  if (!root || !header || typeof ResizeObserver === 'undefined') return
  resizeObserver = new ResizeObserver(() => {
    pinControls.value = header.offsetHeight * 2 <= root.clientHeight
    root.style.setProperty('--controls-height', pinControls.value ? header.offsetHeight + 'px' : '0px')
  })
  resizeObserver.observe(root)
  resizeObserver.observe(header)
})
onBeforeUnmount(() => {
  pendingSearch?.abort()
  resizeObserver?.disconnect()
  window.removeEventListener('click', closeRowMenu)
})
</script>

<template>
  <div ref="viewport" class="mre-root" :class="{ 'tray-open': tray }" @keydown.esc="onEscape">
    <div ref="controls" class="mre-controls" :class="{ pinned: pinControls }">
      <!-- Locked work, keyword and source selection -->
      <div class="mre-search-bar">
        <form class="mre-input-group" @submit.prevent="runSearch()">
          <span class="mre-lock-pill" :title="tmdbId > 0 ? `已精确锁定 TMDB #${tmdbId}，结果与入库绝不串片` : '按当前选定词条检索'">
            <Lock :size="11" />
            <span>{{ tmdbId > 0 ? `TMDB #${tmdbId}` : '选定词条' }}</span>
            <strong v-if="year" class="mono">· {{ year }}</strong>
          </span>

          <input
            v-model="searchKeyword"
            class="mre-kw-input"
            placeholder="输入检索词或英文原名切换搜源（TMDB 锁定保持不变）…"
          />

          <button
            v-if="searchKeyword && searchKeyword !== (suggestedQuery || title)"
            type="button"
            class="btn btn-ghost btn-sm btn-icon"
            title="恢复默认片名检索词"
            @click="runSearch(suggestedQuery || title)"
          >
            <RotateCcw :size="13" />
          </button>

          <button type="submit" class="btn btn-primary btn-sm mre-search-btn" :disabled="searching || detailLoading">
            <RefreshCw v-if="searching || detailLoading" :size="13" class="spin" />
            <Search v-else :size="13" />
            <span>{{ searching ? '搜源中…' : '搜源' }}</span>
          </button>
        </form>

        <div class="mre-bar-actions">
          <button
            type="button"
            class="btn btn-sm"
            ref="sourcesButton"
            :class="{ 'mre-btn-active': tray === 'sources' }"
            :aria-expanded="tray === 'sources'"
            :aria-controls="tray === 'sources' ? trayId : undefined"
            @click="toggleTray('sources')"
          >
            <Rss :size="13" />
            <span>检索源</span>
            <span class="mre-cnt-pill num">{{ selectedSourceIds.length || '默认' }}</span>
            <ChevronDown :size="12" :class="{ 'rot-180': tray === 'sources' }" />
          </button>

          <button
            v-if="share115Total > 0"
            type="button"
            class="btn btn-sm"
            :disabled="checkingShares"
            title="批量检测前 30 条 115 分享链接有效性"
            @click="verifyShareLinks()"
          >
            <RefreshCw v-if="checkingShares" :size="13" class="spin" />
            <ShieldCheck v-else :size="13" />
            <span>验链 ({{ share115Total }})</span>
          </button>
        </div>
      </div>

      <!-- Quick alias and season switchers -->
      <div v-if="aliasSuggestions.length > 1 || (tmdbKind === 'tv' && (seasons?.length || 0) > 0)" class="mre-context-strip">
        <div v-if="tmdbKind === 'tv' && (seasons?.length || 0) > 0" class="mre-season-bar">
          <button
            type="button"
            class="mre-season-pill"
            :class="{ active: activeSeason === 0 }"
            @click="activeSeason = 0"
          >
            全部季
          </button>
          <button
            v-for="sd in seasons"
            :key="sd.season_number"
            type="button"
            class="mre-season-pill"
            :class="{ active: activeSeason === sd.season_number }"
            @click="activeSeason = sd.season_number"
          >
            <span>第 {{ sd.season_number }} 季</span>
            <small class="num">{{ sd.episode_count || '?' }}集</small>
            <em v-if="seasonLibCount(sd.season_number) > 0" class="lib-dot num">
              库{{ seasonLibCount(sd.season_number) }}
            </em>
          </button>
        </div>

        <div v-if="aliasSuggestions.length > 1" class="mre-alias-row">
          <span class="mre-alias-lbl">换词：</span>
          <button
            v-for="alias in aliasSuggestions"
            :key="alias"
            type="button"
            class="mre-alias-chip"
            :class="{ active: searchKeyword.trim().toLowerCase() === alias.toLowerCase() }"
            @click="runSearch(alias)"
          >
            {{ alias }}
          </button>
        </div>
      </div>

      <!-- Pinned Toolbar: Scope / Channel / Sub-Indexers / 1-Click Bi-Directional Sort Pills -->
      <div class="mre-toolbar">
        <div class="mre-toolbar-left">
          <div class="mre-seg">
            <button type="button" class="mre-seg-btn" :class="{ active: scopeFilter === 'matched' }" @click="scopeFilter = 'matched'">
              匹配 ({{ countsSummary.matched }})
            </button>
            <button
              v-if="countsSummary.actionable < countsSummary.matched"
              type="button"
              class="mre-seg-btn"
              :class="{ active: scopeFilter === 'actionable' }"
              @click="scopeFilter = 'actionable'"
            >
              仅缺集/新源 ({{ countsSummary.actionable }})
            </button>
            <button type="button" class="mre-seg-btn" :class="{ active: scopeFilter === 'all' }" @click="scopeFilter = 'all'">
              全部 ({{ countsSummary.total }})
            </button>
          </div>

          <div class="mre-seg">
            <button type="button" class="mre-seg-btn" :class="{ active: channelFilter === 'all' }" @click="channelFilter = 'all'">
              全通道
            </button>
            <button type="button" class="mre-seg-btn" :class="{ active: channelFilter === 'share115' }" @click="channelFilter = 'share115'">
              ⚡ 115 ({{ countsSummary.share115 }})
            </button>
            <button type="button" class="mre-seg-btn" :class="{ active: channelFilter === 'magnet' }" @click="channelFilter = 'magnet'">
              🧲 PT/磁力 ({{ countsSummary.magnet }})
            </button>
          </div>

          <!-- Quick Sub-Indexer Pills (e.g. 观众 / PTTime) -->
          <button
            v-for="idx in facetIndexers"
            :key="idx.raw"
            type="button"
            class="mre-quick-chip"
            :class="{ active: indexerFilter.toLowerCase() === idx.raw.toLowerCase() }"
            @click="indexerFilter = indexerFilter.toLowerCase() === idx.raw.toLowerCase() ? '' : idx.raw"
          >
            {{ idx.label }} ({{ idx.count }})
          </button>

          <button
            v-if="promoFreeCount > 0"
            type="button"
            class="mre-quick-chip free"
            :class="{ active: onlyPromoFree }"
            @click="onlyPromoFree = !onlyPromoFree"
          >
            Free促销 ({{ promoFreeCount }})
          </button>

          <button
            v-if="deadSeedCount > 0"
            type="button"
            class="mre-quick-chip"
            :class="{ active: hideDeadSeeds }"
            @click="hideDeadSeeds = !hideDeadSeeds"
          >
            隐藏死种 ({{ deadSeedCount }})
          </button>

          <button
            v-if="yearMismatchCount > 0"
            type="button"
            class="mre-year-guard-btn"
            :class="{ active: hideYearMismatch }"
            @click="hideYearMismatch = !hideYearMismatch"
          >
            <AlertTriangle :size="12" />
            <span>{{ hideYearMismatch ? `已隐错年 (${yearMismatchCount})` : `隐藏错年 (${yearMismatchCount})` }}</span>
          </button>
        </div>

        <div class="mre-toolbar-right">
          <!-- 1-Click Bi-Directional Sort Pills -->
          <div class="mre-sort-pills" role="group" aria-label="排序方式">
            <button
              type="button"
              class="mre-sort-pill"
              :class="{ active: sortField === 'recommended' }"
              @click="clickSortPill('recommended')"
            >
              推荐
            </button>
            <button
              type="button"
              class="mre-sort-pill"
              :class="{ active: sortField === 'seeders' }"
              title="点击切换按做种人数从高到低 / 从低到高排序"
              @click="clickSortPill('seeders')"
            >
              <span>做种</span>
              <ArrowDown v-if="sortField === 'seeders' && sortDir === 'desc'" :size="11" />
              <ArrowUp v-else-if="sortField === 'seeders' && sortDir === 'asc'" :size="11" />
            </button>
            <button
              type="button"
              class="mre-sort-pill"
              :class="{ active: sortField === 'size' }"
              title="点击切换按文件体积从大到小 / 从小到大排序"
              @click="clickSortPill('size')"
            >
              <span>大小</span>
              <ArrowDown v-if="sortField === 'size' && sortDir === 'desc'" :size="11" />
              <ArrowUp v-else-if="sortField === 'size' && sortDir === 'asc'" :size="11" />
            </button>
            <button
              type="button"
              class="mre-sort-pill"
              :class="{ active: sortField === 'quality' }"
              title="按画质清晰度排序"
              @click="clickSortPill('quality')"
            >
              <span>画质</span>
              <ArrowDown v-if="sortField === 'quality' && sortDir === 'desc'" :size="11" />
              <ArrowUp v-else-if="sortField === 'quality' && sortDir === 'asc'" :size="11" />
            </button>
            <button
              v-if="tmdbKind === 'tv'"
              type="button"
              class="mre-sort-pill"
              :class="{ active: sortField === 'episode' }"
              title="按集数正序 / 最新集倒序切换"
              @click="clickSortPill('episode')"
            >
              <span>集数</span>
              <ArrowUp v-if="sortField === 'episode' && sortDir === 'asc'" :size="11" />
              <ArrowDown v-else-if="sortField === 'episode' && sortDir === 'desc'" :size="11" />
            </button>
            <button
              type="button"
              class="mre-sort-pill"
              :class="{ active: sortField === 'time' }"
              title="按发布时间新旧排序"
              @click="clickSortPill('time')"
            >
              <span>时间</span>
              <ArrowDown v-if="sortField === 'time' && sortDir === 'desc'" :size="11" />
              <ArrowUp v-else-if="sortField === 'time' && sortDir === 'asc'" :size="11" />
            </button>
          </div>

          <div v-if="tmdbKind === 'tv'" class="mre-seg">
            <button
              type="button"
              class="mre-seg-btn"
              :class="{ active: tvDisplayMode === 'grouped' }"
              title="按全季包与同集自动折叠展示"
              @click="tvDisplayMode = 'grouped'"
            >
              <Layers :size="12" /> 分组
            </button>
            <button
              type="button"
              class="mre-seg-btn"
              :class="{ active: tvDisplayMode === 'flat' }"
              title="全部条目同表平铺（适合全局按做种数或体积一表通排）"
              @click="tvDisplayMode = 'flat'"
            >
              <List :size="12" /> 平铺
            </button>
          </div>

          <button
            type="button"
            class="btn btn-sm"
            ref="filterButton"
            :class="{ 'mre-btn-active': tray === 'filters' || activeFilterChips.length > 0 }"
            :aria-expanded="tray === 'filters'"
            :aria-controls="tray === 'filters' ? trayId : undefined"
            @click="toggleTray('filters')"
          >
            <Filter :size="13" />
            <span>筛选</span>
            <span v-if="activeFilterChips.length > 0" class="mre-cnt-pill accent num">{{ activeFilterChips.length }}</span>
          </button>
        </div>
      </div>

      <!-- Active Filter Chips Strip -->
      <div v-if="activeFilterChips.length > 0" class="mre-chips-bar">
        <span v-for="chip in activeFilterChips" :key="chip.key" class="mre-active-chip">
          <span :title="chip.label">{{ chip.label }}</span>
          <button type="button" :aria-label="'移除筛选：' + chip.label" @click="chip.clear()"><X :size="11" /></button>
        </span>
        <button type="button" class="mre-clear-link" @click="resetFilters">全部重置</button>
      </div>
    </div>

    <aside
      v-if="tray"
      :id="trayId"
      :key="tray"
      ref="panel"
      class="mre-tray"
      :class="{ 'mre-filter-tray': tray === 'filters' }"
      :aria-label="tray === 'filters' ? '资源筛选' : '聚合检索源'"
      tabindex="-1"
    >
      <div class="mre-tray-head">
        <strong>{{ tray === 'filters' ? '资源筛选' : '聚合检索源' }}</strong>
        <span class="mre-tray-summary" aria-live="polite">
          {{ tray === 'filters' ? '当前 ' + filteredItems.length + ' 条结果' : '已选 ' + selectedSourceIds.length + ' 个源' }}
        </span>
        <button type="button" class="btn btn-ghost btn-icon btn-sm" aria-label="收起面板" @click="closeTray">
          <X :size="14" />
        </button>
      </div>

      <div class="mre-tray-content">
        <div v-if="tray === 'sources'" class="mre-source-pills">
          <button
            v-for="src in sources"
            :key="src.id"
            type="button"
            class="mre-src-pill"
            :class="{ active: selectedSourceIds.includes(src.id) }"
            :aria-pressed="selectedSourceIds.includes(src.id)"
            @click="toggleSource(src.id)"
          >
            <span>{{ src.name }}</span>
            <template v-if="searchResult?.source_results">
              <em
                v-for="sr in searchResult.source_results.filter(x => x.id === src.id)"
                :key="sr.id"
                class="num"
                :class="{ err: !sr.ok }"
              >
                {{ sr.ok ? sr.count : '超时' }}
              </em>
            </template>
          </button>
        </div>
        <div v-else class="mre-filter-grid">
          <div class="mre-f-block">
            <span class="mre-f-lbl">最低画质</span>
            <div class="mre-mini-pills">
              <button
                v-for="r in [{ l: '不限', v: 0 }, { l: '4K', v: 2160 }, { l: '1080P+', v: 1080 }, { l: '720P+', v: 720 }]"
                :key="r.v"
                type="button"
                class="mre-mini-pill"
                :class="{ active: minResolution === r.v }"
                @click="minResolution = r.v"
              >
                {{ r.l }}
              </button>
            </div>
          </div>

          <div v-if="tmdbKind === 'tv'" class="mre-f-block">
            <span class="mre-f-lbl">资源形态与集数区间</span>
            <div class="mre-mini-pills">
              <button type="button" class="mre-mini-pill" :class="{ active: packFilter === 'all' }" @click="packFilter = 'all'">全部</button>
              <button type="button" class="mre-mini-pill" :class="{ active: packFilter === 'pack' }" @click="packFilter = 'pack'">合集/全季包</button>
              <button type="button" class="mre-mini-pill" :class="{ active: packFilter === 'single' }" @click="packFilter = 'single'">仅单集</button>
              <span class="mre-ep-inputs">
                <input v-model="epMin" type="number" inputmode="numeric" min="1" aria-label="起集" placeholder="起集" class="input mre-ep-in num" />
                <span>-</span>
                <input v-model="epMax" type="number" inputmode="numeric" min="1" aria-label="止集" placeholder="止集" class="input mre-ep-in num" />
              </span>
            </div>
          </div>

          <div class="mre-f-block">
            <span class="mre-f-lbl">发布时间</span>
            <div class="mre-mini-pills">
              <button
                v-for="d in [{ l: '不限', v: 0 }, { l: '24h', v: 1 }, { l: '7天', v: 7 }, { l: '30天', v: 30 }, { l: '90天', v: 90 }]"
                :key="d.v"
                type="button"
                class="mre-mini-pill"
                :class="{ active: recencyDays === d.v }"
                @click="recencyDays = d.v"
              >
                {{ d.l }}
              </button>
            </div>
          </div>

          <div v-if="facetCodecs.length || facetHdrs.length" class="mre-f-block">
            <span class="mre-f-lbl">视频规格</span>
            <div class="mre-mini-pills">
              <button
                v-for="c in facetCodecs"
                :key="c"
                type="button"
                class="mre-mini-pill"
                :class="{ active: codecFilter === c }"
                @click="codecFilter = codecFilter === c ? '' : c"
              >
                {{ c }}
              </button>
              <button
                v-for="h in facetHdrs"
                :key="h"
                type="button"
                class="mre-mini-pill"
                :class="{ active: hdrFilter === h }"
                @click="hdrFilter = hdrFilter === h ? '' : h"
              >
                {{ h }}
              </button>
            </div>
          </div>

          <div v-if="facetGroups.length" class="mre-f-block mre-f-wide">
            <span class="mre-f-lbl">压制组 / 发布组</span>
            <div class="mre-mini-pills">
              <button
                v-for="[gName, gCnt] in facetGroups"
                :key="gName"
                type="button"
                class="mre-mini-pill"
                :class="{ active: groupFilter === gName }"
                @click="groupFilter = groupFilter === gName ? '' : gName"
              >
                {{ gName }} ({{ gCnt }})
              </button>
            </div>
          </div>

          <div class="mre-f-block">
            <span class="mre-f-lbl">包含词（同时匹配标题与中文副标题）</span>
            <input v-model="includeText" aria-label="包含词" class="input input-sm" placeholder="如：国语, 双语, 特效" />
          </div>

          <div class="mre-f-block">
            <span class="mre-f-lbl">排除词（逗号分隔）</span>
            <input v-model="excludeText" aria-label="排除词" class="input input-sm" placeholder="如：枪版, 预告, 韩版" />
          </div>
          <div class="mre-filter-checks mre-f-wide">
            <label class="mre-chk">
              <input v-model="onlyVerifiedAlive" type="checkbox" />
              <span>仅已验活 115 分享</span>
            </label>
            <label class="mre-chk">
              <input v-model="hideDeadSeeds" type="checkbox" />
              <span>隐藏做种为 0 的死种</span>
            </label>
            <label class="mre-chk">
              <input v-model="onlyPromoFree" type="checkbox" />
              <span>仅看 PT 免费 / 半价促销</span>
            </label>
          </div>
        </div>
      </div>

      <div v-if="tray === 'filters'" class="mre-filter-foot">
        <button type="button" class="btn btn-ghost btn-sm" @click="resetFilters">清空全部筛选</button>
        <button type="button" class="btn btn-primary btn-sm" @click="viewResults">
          查看 {{ filteredItems.length }} 条结果
        </button>
      </div>
      <div v-else class="mre-filter-foot">
        <button type="button" class="btn btn-ghost btn-sm" @click="selectDefaultSources">恢复默认源</button>
        <button type="button" class="btn btn-primary btn-sm" :disabled="searching || detailLoading" @click="runSearch()">
          <Search :size="13" /> 重新搜源
        </button>
      </div>
    </aside>

    <div ref="results" class="mre-results-body" tabindex="-1" role="region" aria-label="资源结果">
      <div v-if="(searching || detailLoading) && !searchResult" class="mre-empty">
        <RefreshCw :size="22" class="spin" style="color: var(--accent)" />
        <strong>正在为「{{ title }}」聚合全网 115 分享、PT 与磁力源…</strong>
        <span>已锁定作品信息与年份，正在并发检索多站点</span>
      </div>

      <div v-else-if="searchErr" class="mre-empty">
        <AlertTriangle :size="22" style="color: #f59e0b" />
        <strong>搜源遇到网络异常：{{ searchErr }}</strong>
        <div class="mre-empty-actions">
          <button type="button" class="btn btn-primary btn-sm" @click="runSearch()">重试搜源</button>
          <button type="button" class="btn btn-sm" @click="emit('switch-to-subscribe')">先加入订阅追更</button>
        </div>
      </div>

      <div v-else-if="!sortedItems.length" class="mre-empty">
        <Sparkles :size="22" style="color: var(--accent)" />
        <strong>{{ enrichedAll.length > 0 ? '当前筛选条件下暂无命中条目' : '暂未搜到该作品的可用资源' }}</strong>
        <span>
          {{
            enrichedAll.length > 0
              ? `原始共抓回 ${enrichedAll.length} 条结果，可一键放宽过滤或查看全部条目`
              : '若为未上映或待播新剧，可直接切到「订阅追更」，资源一出后台自动秒抓入库'
          }}
        </span>
        <div class="mre-empty-actions">
          <button
            v-if="enrichedAll.length > 0"
            type="button"
            class="btn btn-sm"
            @click="resetFilters(); scopeFilter = 'all'"
          >
            查看全部 {{ enrichedAll.length }} 条原始结果
          </button>
          <button type="button" class="btn btn-primary btn-sm" @click="emit('switch-to-subscribe')">
            切到「订阅追更」自动盯新 →
          </button>
          <button
            type="button"
            class="btn btn-ghost btn-sm"
            @click="emit('open-raw-search', { query: searchKeyword || title, kind: tmdbKind, tmdbId, title, season: activeSeason })"
          >
            去手动搜源调试 →
          </button>
        </div>
      </div>

      <template v-else>
        <!-- MOVIE MODE: Curated Highlights Strip -->
        <div v-if="movieHighlights.length > 0" class="mre-highlights">
          <div v-for="hl in movieHighlights" :key="hl.item.raw.info_hash" class="mre-hl-card">
            <div class="mre-hl-top">
              <span class="mre-hl-crown"><Award :size="12" /> {{ hl.tag }}</span>
              <span v-if="hl.item.raw.indexer" class="mre-hl-idx">{{ friendlyIndexer(hl.item.raw.indexer) }}</span>
              <span v-if="hl.item.raw.size_bytes" class="mono" style="font-size: 12px; font-weight: 700">
                {{ formatBytes(hl.item.raw.size_bytes) }}
              </span>
              <span v-if="typeof hl.item.raw.seeders === 'number'" class="mono" style="font-size: 11.5px; color: #10b981; font-weight: 700">
                ↑{{ hl.item.raw.seeders }}
              </span>
              <a
                v-if="hl.item.raw.detail_url"
                :href="hl.item.raw.detail_url"
                target="_blank"
                rel="noopener noreferrer"
                class="mre-hl-post"
                @click.stop
              >
                原帖 <ExternalLink :size="10" />
              </a>
            </div>
            <div class="mre-hl-title" :title="hl.item.raw.title">{{ hl.item.raw.title }}</div>
            <div v-if="hl.item.raw.subtitle" class="mre-hl-sub" :title="hl.item.raw.subtitle">{{ hl.item.raw.subtitle }}</div>
            <div class="mre-hl-foot">
              <span class="mre-hl-src">
                {{ (hl.item.raw.source_names || hl.item.raw.sources || []).slice(0, 2).join(' · ') }}
                <template v-if="hl.item.raw.parsed.group"> · {{ hl.item.raw.parsed.group }}</template>
              </span>
              <div class="mre-hl-btns">
                <button type="button" class="btn btn-sm btn-ghost" @click="copyLink(hl.item.raw)">
                  <Check v-if="copiedHash === hl.item.raw.info_hash" :size="13" />
                  <Copy v-else :size="13" />
                  复制
                </button>
                <button
                  type="button"
                  class="btn btn-primary btn-sm"
                  :disabled="!canWrite || submittingHash === hl.item.raw.info_hash"
                  @click="runPrimaryAction(hl.item)"
                >
                  <Zap v-if="hl.item.raw.kind === 'share115'" :size="13" />
                  <Download v-else-if="hl.item.isPrivatePT && qbReady" :size="13" />
                  <CloudDownload v-else :size="13" />
                  {{ hl.item.raw.kind === 'share115' ? '一键秒转存' : hl.item.isPrivatePT && qbReady ? 'qB 下载' : '115 离线' }}
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- TV GROUPED MODE -->
        <template v-if="tmdbKind === 'tv' && tvDisplayMode === 'grouped'">
          <section v-if="tvGroupedSections.packs.length > 0" class="mre-group-sec">
            <div class="mre-sec-hdr">
              <FolderArchive :size="14" style="color: var(--accent)" />
              <strong>全季包 / 多集区间包 ({{ tvGroupedSections.packs.length }})</strong>
              <span class="mre-sec-hint">点击行内「看文件」可直接核实包内真实集数（如 1-7 集或全集）</span>
            </div>
            <div class="mre-row-list">
              <MediaResourceRow
                v-for="entry in tvGroupedSections.packs"
                :key="entry.raw.info_hash"
                :item="entry.raw"
                :selected="selectedSet.has(entry.raw.info_hash)"
                :effective-matched="entry.effectiveMatched"
                :effective-reason="entry.effectiveReason"
                :year-mismatch="entry.yearMismatch"
                :detected-year="entry.detectedYear"
                :is-private-p-t="entry.isPrivatePT"
                :is-ed2k="entry.isEd2k"
                :share-status="shareCheckMap[entry.raw.info_hash]"
                :inspect-data="inspectMap[entry.raw.info_hash]"
                :inspect-loading="Boolean(inspectBusy[entry.raw.info_hash])"
                :inspect-error="inspectErr[entry.raw.info_hash]"
                :expected-season-episodes="expectedSeasonEpisodes"
                :can-write="canWrite"
                :qb-ready="qbReady"
                :cms-ready="cmsEnabled"
                :wecom-apps="wecomApps"
                :submitting="submittingHash === entry.raw.info_hash"
                :copied="copiedHash === entry.raw.info_hash"
                :menu-open="openMenuHash === entry.raw.info_hash"
                :can-send-to-q-b="canSendToQB(entry.raw)"
                @toggle-select="toggleSelect(entry.raw.info_hash)"
                @primary-action="runPrimaryAction(entry)"
                @copy-link="copyLink(entry.raw)"
                @toggle-menu="openMenuHash = openMenuHash === entry.raw.info_hash ? '' : entry.raw.info_hash"
                @submit-qb="openMenuHash = ''; submitQB([entry.raw])"
                @submit-cms="openMenuHash = ''; submitCMS([entry.raw])"
                @submit-wecom="openMenuHash = ''; submitWeCom([entry.raw])"
                @verify-share="openMenuHash = ''; verifyShareLinks(entry.raw)"
                @inspect-files="inspectItemFiles(entry.raw)"
                @filter-indexer="idx => { indexerFilter = indexerFilter.toLowerCase() === idx.toLowerCase() ? '' : idx }"
              />
            </div>
          </section>

          <section v-if="tvGroupedSections.episodes.length > 0" class="mre-group-sec">
            <div class="mre-sec-hdr">
              <Layers :size="14" style="color: var(--accent)" />
              <strong>单集聚合（共 {{ tvGroupedSections.episodes.length }} 集）</strong>
              <span class="mre-sec-hint">同集多源自动优选折叠，支持按当前排序规则比选</span>
              <button
                v-if="tvGroupedSections.episodes.some(g => g.alternates.length > 0)"
                type="button"
                class="mre-fold-all-btn"
                @click="expandAllEpisodes = !expandAllEpisodes"
              >
                {{ expandAllEpisodes ? '全部折叠' : '展开全部同集源' }}
              </button>
            </div>

            <div class="mre-row-list">
              <div v-for="grp in tvGroupedSections.episodes" :key="grp.key" class="mre-ep-fold-block">
                <MediaResourceRow
                  :item="grp.primary.raw"
                  :selected="selectedSet.has(grp.primary.raw.info_hash)"
                  :effective-matched="grp.primary.effectiveMatched"
                  :effective-reason="grp.primary.effectiveReason"
                  :year-mismatch="grp.primary.yearMismatch"
                  :detected-year="grp.primary.detectedYear"
                  :is-private-p-t="grp.primary.isPrivatePT"
                  :is-ed2k="grp.primary.isEd2k"
                  :fold-count="grp.alternates.length + 1"
                  :fold-expanded="isEpisodeExpanded(grp.key)"
                  :share-status="shareCheckMap[grp.primary.raw.info_hash]"
                  :inspect-data="inspectMap[grp.primary.raw.info_hash]"
                  :inspect-loading="Boolean(inspectBusy[grp.primary.raw.info_hash])"
                  :inspect-error="inspectErr[grp.primary.raw.info_hash]"
                  :expected-season-episodes="1"
                  :can-write="canWrite"
                  :qb-ready="qbReady"
                  :cms-ready="cmsEnabled"
                  :wecom-apps="wecomApps"
                  :submitting="submittingHash === grp.primary.raw.info_hash"
                  :copied="copiedHash === grp.primary.raw.info_hash"
                  :menu-open="openMenuHash === grp.primary.raw.info_hash"
                  :can-send-to-q-b="canSendToQB(grp.primary.raw)"
                  @toggle-select="toggleSelect(grp.primary.raw.info_hash)"
                  @toggle-fold="toggleEpisodeFold(grp.key)"
                  @primary-action="runPrimaryAction(grp.primary)"
                  @copy-link="copyLink(grp.primary.raw)"
                  @toggle-menu="openMenuHash = openMenuHash === grp.primary.raw.info_hash ? '' : grp.primary.raw.info_hash"
                  @submit-qb="openMenuHash = ''; submitQB([grp.primary.raw])"
                  @submit-cms="openMenuHash = ''; submitCMS([grp.primary.raw])"
                  @submit-wecom="openMenuHash = ''; submitWeCom([grp.primary.raw])"
                  @verify-share="openMenuHash = ''; verifyShareLinks(grp.primary.raw)"
                  @inspect-files="inspectItemFiles(grp.primary.raw)"
                  @filter-indexer="idx => { indexerFilter = indexerFilter.toLowerCase() === idx.toLowerCase() ? '' : idx }"
                />

                <div v-if="grp.alternates.length > 0 && isEpisodeExpanded(grp.key)" class="mre-alt-list">
                  <MediaResourceRow
                    v-for="alt in grp.alternates"
                    :key="alt.raw.info_hash"
                    :item="alt.raw"
                    :selected="selectedSet.has(alt.raw.info_hash)"
                    :effective-matched="alt.effectiveMatched"
                    :effective-reason="alt.effectiveReason"
                    :year-mismatch="alt.yearMismatch"
                    :detected-year="alt.detectedYear"
                    :is-private-p-t="alt.isPrivatePT"
                    :is-ed2k="alt.isEd2k"
                    is-alt-row
                    :share-status="shareCheckMap[alt.raw.info_hash]"
                    :inspect-data="inspectMap[alt.raw.info_hash]"
                    :inspect-loading="Boolean(inspectBusy[alt.raw.info_hash])"
                    :inspect-error="inspectErr[alt.raw.info_hash]"
                    :expected-season-episodes="1"
                    :can-write="canWrite"
                    :qb-ready="qbReady"
                    :cms-ready="cmsEnabled"
                    :wecom-apps="wecomApps"
                    :submitting="submittingHash === alt.raw.info_hash"
                    :copied="copiedHash === alt.raw.info_hash"
                    :menu-open="openMenuHash === alt.raw.info_hash"
                    :can-send-to-q-b="canSendToQB(alt.raw)"
                    @toggle-select="toggleSelect(alt.raw.info_hash)"
                    @primary-action="runPrimaryAction(alt)"
                    @copy-link="copyLink(alt.raw)"
                    @toggle-menu="openMenuHash = openMenuHash === alt.raw.info_hash ? '' : alt.raw.info_hash"
                    @submit-qb="openMenuHash = ''; submitQB([alt.raw])"
                    @submit-cms="openMenuHash = ''; submitCMS([alt.raw])"
                    @submit-wecom="openMenuHash = ''; submitWeCom([alt.raw])"
                    @verify-share="openMenuHash = ''; verifyShareLinks(alt.raw)"
                    @inspect-files="inspectItemFiles(alt.raw)"
                    @filter-indexer="idx => { indexerFilter = indexerFilter.toLowerCase() === idx.toLowerCase() ? '' : idx }"
                  />
                </div>
              </div>
            </div>
          </section>

          <section v-if="tvGroupedSections.others.length > 0" class="mre-group-sec">
            <div class="mre-sec-hdr">
              <strong>其他相关 / 特典 / 未标集号 ({{ tvGroupedSections.others.length }})</strong>
            </div>
            <div class="mre-row-list">
              <MediaResourceRow
                v-for="entry in tvGroupedSections.others"
                :key="entry.raw.info_hash"
                :item="entry.raw"
                :selected="selectedSet.has(entry.raw.info_hash)"
                :effective-matched="entry.effectiveMatched"
                :effective-reason="entry.effectiveReason"
                :year-mismatch="entry.yearMismatch"
                :detected-year="entry.detectedYear"
                :is-private-p-t="entry.isPrivatePT"
                :is-ed2k="entry.isEd2k"
                :share-status="shareCheckMap[entry.raw.info_hash]"
                :inspect-data="inspectMap[entry.raw.info_hash]"
                :inspect-loading="Boolean(inspectBusy[entry.raw.info_hash])"
                :inspect-error="inspectErr[entry.raw.info_hash]"
                :expected-season-episodes="expectedSeasonEpisodes"
                :can-write="canWrite"
                :qb-ready="qbReady"
                :cms-ready="cmsEnabled"
                :wecom-apps="wecomApps"
                :submitting="submittingHash === entry.raw.info_hash"
                :copied="copiedHash === entry.raw.info_hash"
                :menu-open="openMenuHash === entry.raw.info_hash"
                :can-send-to-q-b="canSendToQB(entry.raw)"
                @toggle-select="toggleSelect(entry.raw.info_hash)"
                @primary-action="runPrimaryAction(entry)"
                @copy-link="copyLink(entry.raw)"
                @toggle-menu="openMenuHash = openMenuHash === entry.raw.info_hash ? '' : entry.raw.info_hash"
                @submit-qb="openMenuHash = ''; submitQB([entry.raw])"
                @submit-cms="openMenuHash = ''; submitCMS([entry.raw])"
                @submit-wecom="openMenuHash = ''; submitWeCom([entry.raw])"
                @verify-share="openMenuHash = ''; verifyShareLinks(entry.raw)"
                @inspect-files="inspectItemFiles(entry.raw)"
                @filter-indexer="idx => { indexerFilter = indexerFilter.toLowerCase() === idx.toLowerCase() ? '' : idx }"
              />
            </div>
          </section>
        </template>

        <!-- MOVIE MODE OR TV FLAT MODE -->
        <div v-else class="mre-row-list">
          <MediaResourceRow
            v-for="entry in sortedItems"
            :key="entry.raw.info_hash"
            :item="entry.raw"
            :selected="selectedSet.has(entry.raw.info_hash)"
            :effective-matched="entry.effectiveMatched"
            :effective-reason="entry.effectiveReason"
            :year-mismatch="entry.yearMismatch"
            :detected-year="entry.detectedYear"
            :is-private-p-t="entry.isPrivatePT"
            :is-ed2k="entry.isEd2k"
            :share-status="shareCheckMap[entry.raw.info_hash]"
            :inspect-data="inspectMap[entry.raw.info_hash]"
            :inspect-loading="Boolean(inspectBusy[entry.raw.info_hash])"
            :inspect-error="inspectErr[entry.raw.info_hash]"
            :expected-season-episodes="expectedSeasonEpisodes"
            :can-write="canWrite"
            :qb-ready="qbReady"
            :cms-ready="cmsEnabled"
            :wecom-apps="wecomApps"
            :submitting="submittingHash === entry.raw.info_hash"
            :copied="copiedHash === entry.raw.info_hash"
            :menu-open="openMenuHash === entry.raw.info_hash"
            :can-send-to-q-b="canSendToQB(entry.raw)"
            @toggle-select="toggleSelect(entry.raw.info_hash)"
            @primary-action="runPrimaryAction(entry)"
            @copy-link="copyLink(entry.raw)"
            @toggle-menu="openMenuHash = openMenuHash === entry.raw.info_hash ? '' : entry.raw.info_hash"
            @submit-qb="openMenuHash = ''; submitQB([entry.raw])"
            @submit-cms="openMenuHash = ''; submitCMS([entry.raw])"
            @submit-wecom="openMenuHash = ''; submitWeCom([entry.raw])"
            @verify-share="openMenuHash = ''; verifyShareLinks(entry.raw)"
            @inspect-files="inspectItemFiles(entry.raw)"
            @filter-indexer="idx => { indexerFilter = indexerFilter.toLowerCase() === idx.toLowerCase() ? '' : idx }"
          />
        </div>
      </template>
    </div>
  </div>

  <!-- Pinned Bottom Batch Action Bar -->
  <div v-if="selectedHashes.length > 0" class="mre-batch-bar" @keydown.esc="onEscape">
    <div class="mre-batch-left">
      <CheckCircle2 :size="15" style="color: var(--accent)" />
      <strong>已选 {{ selectedHashes.length }} 项</strong>
      <button type="button" class="mre-clear-link" @click="selectAllVisible">全选当前有效</button>
      <button type="button" class="mre-clear-link" @click="selectedHashes = []">清空</button>
    </div>
    <div class="mre-batch-right">
      <button
        v-if="wecomApps.length"
        type="button"
        class="btn btn-sm"
        :disabled="Boolean(batchBusy)"
        @click="submitWeCom(selectedRawItems())"
      >
        <Send :size="13" /> 推企微
      </button>
      <button
        v-if="cmsEnabled"
        type="button"
        class="btn btn-sm"
        :disabled="Boolean(batchBusy)"
        @click="submitCMS(selectedRawItems())"
      >
        <Share2 :size="13" /> 转存 CMS
      </button>
      <button
        v-if="qbReady"
        type="button"
        class="btn btn-sm"
        :disabled="!canWrite || Boolean(batchBusy)"
        @click="submitQB(selectedRawItems())"
      >
        <Download :size="13" /> 交给 qB
      </button>
      <button
        type="button"
        class="btn btn-primary btn-sm"
        :disabled="!canWrite || Boolean(batchBusy)"
        @click="submitIngest(selectedRawItems())"
      >
        <Zap :size="13" />
        {{ batchBusy === 'offline' ? '提交中…' : `入库所选 (${selectedHashes.length})` }}
      </button>
    </div>
  </div>
</template>

<style scoped>
.mre-root {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior-y: contain;
  scroll-padding-top: var(--controls-height, 0px);
  margin-right: var(--tray-space, 0px);
}

.mre-controls {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding-bottom: 8px;
  background: var(--bg-surface-solid);
}

.mre-controls.pinned {
  position: sticky;
  z-index: 2;
  top: 0;
}

/* In a single column nothing should cover the form or the rows beneath it. */
@media (max-width: 1159px) {
  .mre-root.tray-open { scroll-padding-top: 0; }
  .mre-root.tray-open .mre-controls.pinned { position: static; }
}

.mre-search-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.mre-input-group {
  flex: 1;
  min-width: 260px;
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 3px 5px 3px 8px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset, var(--bg-elevated));
}

.mre-input-group:focus-within {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px var(--accent-soft);
}

.mre-lock-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 8px;
  border-radius: 999px;
  background: rgba(59, 130, 246, 0.14);
  color: var(--accent);
  font-size: 11px;
  font-weight: 700;
  white-space: nowrap;
  flex-shrink: 0;
}

.mre-kw-input {
  flex: 1;
  min-width: 0;
  height: 30px;
  border: 0;
  background: transparent;
  color: var(--text-primary);
  font-size: 13px;
  outline: none;
}

.mre-bar-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.mre-btn-active {
  border-color: var(--accent);
  color: var(--accent);
  background: var(--accent-soft);
}

.mre-cnt-pill {
  padding: 0 5px;
  border-radius: 999px;
  background: rgba(148, 163, 184, 0.2);
  font-size: 11px;
  font-weight: 700;
}

.mre-cnt-pill.accent {
  background: var(--accent);
  color: #fff;
}

.rot-180 {
  transform: rotate(180deg);
}

/* Combined Season + Alias Context Strip (never squashed vertically!) */
.mre-context-strip {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px 14px;
  flex-wrap: wrap;
}

.mre-season-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  min-width: 0;
}

.mre-season-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 11px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
}

.mre-season-pill:hover {
  border-color: var(--accent);
  color: var(--text-primary);
}

.mre-season-pill.active {
  background: var(--accent);
  border-color: var(--accent);
  color: #fff;
}

.mre-season-pill small {
  font-size: 11px;
  opacity: 0.85;
}

.mre-season-pill .lib-dot {
  font-style: normal;
  font-size: 10.5px;
  padding: 0 5px;
  border-radius: 999px;
  background: rgba(16, 185, 129, 0.2);
  color: #10b981;
}

.mre-season-pill.active .lib-dot {
  background: rgba(255, 255, 255, 0.24);
  color: #fff;
}

.mre-alias-row {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: wrap;
  font-size: 11.5px;
}

.mre-alias-lbl {
  color: var(--text-muted);
}

.mre-alias-chip {
  padding: 2px 8px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 11.5px;
  overflow-wrap: anywhere;
  cursor: pointer;
}

.mre-alias-chip.active,
.mre-alias-chip:hover {
  border-color: var(--accent);
  color: var(--accent);
}

.mre-tray {
  padding: 8px 12px 10px;
  margin-bottom: 8px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  display: flex;
  flex-direction: column;
  gap: 9px;
}

.mre-tray-head {
  display: flex;
  align-items: center;
  gap: 8px;
  padding-bottom: 5px;
  border-bottom: 1px dashed var(--border-subtle);
  font-size: 12px;
  color: var(--text-secondary);
}

.mre-tray-summary {
  color: var(--accent);
  margin-right: auto;
}

.mre-tray-content {
  min-width: 0;
  overflow-wrap: anywhere;
}

/* The resources pane is the containing block, not the scrolling list. */
@media (min-width: 1160px) {
  .mre-tray {
    position: absolute;
    inset: 0 0 0 auto;
    width: var(--tray-width);
    margin-bottom: 0;
  }

  .mre-tray-content {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    overscroll-behavior-y: contain;
    padding: 2px;
  }
}

.mre-source-pills {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.mre-src-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 10px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  color: var(--text-secondary);
  font-size: 12px;
  cursor: pointer;
}

.mre-src-pill.active {
  border-color: var(--accent);
  background: rgba(59, 130, 246, 0.12);
  color: var(--accent);
  font-weight: 600;
}

.mre-src-pill em {
  font-style: normal;
  font-size: 10.5px;
  opacity: 0.85;
}

.mre-src-pill em.err {
  color: #ef4444;
}

.mre-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px 10px;
  flex-wrap: wrap;
}

.mre-toolbar-left,
.mre-toolbar-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.mre-seg {
  display: inline-flex;
  align-items: center;
  padding: 2px;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.mre-seg-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px 8px;
  border-radius: 6px;
  border: 0;
  background: transparent;
  color: var(--text-secondary);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}

.mre-seg-btn.active {
  background: var(--bg-surface);
  color: var(--text-primary);
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.12);
}

.mre-quick-chip {
  padding: 4px 9px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
}

.mre-quick-chip:hover {
  border-color: var(--accent);
  color: var(--text-primary);
}

.mre-quick-chip.active {
  background: var(--accent);
  border-color: var(--accent);
  color: #fff;
}

.mre-quick-chip.free {
  border-color: rgba(16, 185, 129, 0.36);
  color: #10b981;
}

.mre-quick-chip.free.active {
  background: #10b981;
  color: #fff;
}

.mre-year-guard-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px 9px;
  border-radius: 999px;
  border: 1px solid rgba(245, 158, 11, 0.4);
  background: rgba(245, 158, 11, 0.12);
  color: #d97706;
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
}

.mre-year-guard-btn.active {
  background: #f59e0b;
  border-color: #f59e0b;
  color: #fff;
}

/* 1-Click Bi-Directional Sort Pills */
.mre-sort-pills {
  display: inline-flex;
  max-width: 100%;
  overflow-x: auto;
  align-items: center;
  padding: 2px;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.mre-sort-pill {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 4px 8px;
  border-radius: 6px;
  border: 0;
  background: transparent;
  color: var(--text-secondary);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}

.mre-sort-pill:hover {
  color: var(--text-primary);
}

.mre-sort-pill.active {
  background: var(--accent);
  color: #fff;
}

.mre-filter-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 340px), 1fr));
  gap: 10px 14px;
}

.mre-f-wide {
  grid-column: 1 / -1;
}

.mre-f-block {
  display: flex;
  flex-direction: column;
  min-width: 0;
  gap: 5px;
}

.mre-f-lbl {
  font-size: 11px;
  font-weight: 600;
  color: var(--text-muted);
}

.mre-mini-pills {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 5px;
}

.mre-mini-pill {
  padding: 3px 8px;
  border-radius: 6px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  color: var(--text-secondary);
  font-size: 11.5px;
  cursor: pointer;
}

.mre-mini-pill.active {
  border-color: var(--accent);
  background: var(--accent);
  color: #fff;
}

.mre-ep-inputs {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 12px;
  color: var(--text-muted);
}

.mre-ep-in {
  width: 62px;
  min-height: 30px;
  padding: 0 6px;
  font-size: 12px;
}

.mre-filter-checks {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 14px;
}

.mre-filter-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  padding-top: 6px;
  border-top: 1px dashed var(--border-subtle);
}

.mre-chk {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--text-secondary);
  cursor: pointer;
}

.mre-chips-bar {
  display: flex;
  align-items: center;
  overflow-x: auto;
  white-space: nowrap;
  gap: 6px;
}

.mre-active-chip {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--accent-soft);
  border: 1px solid var(--accent-border);
  color: var(--accent);
  font-size: 11.5px;
  font-weight: 600;
}

.mre-active-chip > span {
  max-width: min(190px, 45vw);
  white-space: nowrap;
  text-overflow: ellipsis;
  overflow: hidden;
}

.mre-active-chip button {
  border: 0;
  background: transparent;
  color: inherit;
  padding: 0;
  display: inline-flex;
  cursor: pointer;
}

.mre-clear-link {
  border: 0;
  background: transparent;
  color: var(--accent);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

/* Only the parent scrolls. Rows and inline filters share the same wheel path. */
.mre-results-body {
  isolation: isolate;
  padding-right: 2px;
}

.mre-highlights {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 280px), 1fr));
  gap: 10px;
  margin-bottom: 10px;
}

.mre-hl-card {
  padding: 11px 13px;
  border-radius: var(--radius-md);
  border: 1px solid rgba(59, 130, 246, 0.34);
  background: linear-gradient(145deg, rgba(59, 130, 246, 0.09) 0%, rgba(16, 185, 129, 0.05) 100%);
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.mre-hl-top {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.mre-hl-crown {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--accent);
  color: #fff;
  font-size: 11px;
  font-weight: 700;
}

.mre-hl-idx {
  padding: 1px 6px;
  border-radius: 4px;
  background: rgba(99, 102, 241, 0.15);
  color: #6366f1;
  font-size: 11px;
  font-weight: 700;
}

.mre-hl-post {
  margin-left: auto;
  display: inline-flex;
  align-items: center;
  gap: 2px;
  color: var(--accent);
  font-size: 11.5px;
  font-weight: 600;
  text-decoration: none;
}

.mre-hl-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
  line-height: 1.35;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mre-hl-sub {
  font-size: 11.5px;
  color: var(--text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mre-hl-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-top: auto;
  padding-top: 3px;
}

.mre-hl-src {
  font-size: 11.5px;
  color: var(--text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mre-hl-btns {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.mre-group-sec {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-bottom: 12px;
}

.mre-sec-hdr {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 12.5px;
  padding: 2px;
}

.mre-sec-hint {
  font-size: 11.5px;
  color: var(--text-muted);
}

.mre-fold-all-btn {
  margin-left: auto;
  border: 0;
  background: transparent;
  color: var(--accent);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
}

.mre-row-list {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.mre-ep-fold-block {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.mre-alt-list {
  margin-left: 20px;
  padding-left: 10px;
  border-left: 2px solid rgba(59, 130, 246, 0.3);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.mre-empty {
  padding: 38px 16px;
  border-radius: var(--radius-md);
  border: 1px dashed var(--border-subtle);
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 8px;
  color: var(--text-secondary);
  font-size: 12.5px;
}

.mre-empty strong {
  font-size: 14px;
  color: var(--text-primary);
}

.mre-empty-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  justify-content: center;
  gap: 8px;
  margin-top: 6px;
}

.mre-batch-bar {
  margin-right: var(--tray-space, 0px);
  flex-shrink: 0;
  max-height: 35%;
  overflow-y: auto;
  overscroll-behavior-y: contain;
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  padding: 8px 13px;
  border-radius: var(--radius-md);
  border: 1px solid var(--accent-border);
  background: var(--bg-surface-solid, var(--bg-surface));
  box-shadow: 0 -4px 18px rgba(15, 23, 42, 0.14);
}

.mre-batch-left,
.mre-batch-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  font-size: 12.5px;
}

@media (max-width: 640px) {
  .mre-input-group { min-width: min(100%, 260px); }
  .mre-toolbar-left, .mre-toolbar-right { min-width: 0; }
  .mre-seg, .mre-season-bar {
    max-width: 100%;
    flex-wrap: nowrap;
    overflow-x: auto;
  }
  .mre-sort-pill, .mre-seg-btn { padding-inline: 6px; }
  .mre-filter-foot .btn { padding-inline: 8px; }
  .mre-active-chip button { padding: 4px 2px; }
}
</style>

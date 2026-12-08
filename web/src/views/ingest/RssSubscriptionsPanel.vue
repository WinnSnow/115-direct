<script setup lang="ts">
import {
  Check,
  CheckCircle2,
  CloudDownload,
  Compass,
  Copy,
  ExternalLink,
  Film,
  Filter,
  LayoutGrid,
  Link2,
  List,
  Plus,
  RefreshCw,
  RotateCcw,
  Rss,
  Search,
  Send,
  Settings2,
  Share2,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Star,
  Trash2,
  Tv,
  X,
  Zap,
} from 'lucide-vue-next'
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { organizeApi, rssApi, settingsApi } from '../../api/endpoints'
import type {
  CMSPushHealth,
  DiscoverMediaItem,
  DiscoverSourceId,
  PanSouHealth,
  RSSEpisodeProgressItem,
  RSSExternalSourcesConfig,
  RSSItemRecord,
  RSSSearchItem,
  RSSSearchResult,
  RSSShareCheckStatus,
  RSSSourceMeta,
  RSSSubscription,
  TMDBCandidate,
  WeComAppInfo,
} from '../../api/types'
import MediaSubscribeModal from '../../components/MediaSubscribeModal.vue'
import ShareLinkModal, { type ShareLinkTarget } from '../../components/ShareLinkModal.vue'
import StatusBadge from '../../components/StatusBadge.vue'
import { canWrite, pushToast, reportError } from '../../stores/app'
import { copyToClipboard, formatBytes, formatDateTime } from '../../utils/format'

const builtinSources = ref<RSSSourceMeta[]>([])
const subscriptions = ref<RSSSubscription[]>([])
const loadingSubs = ref(false)
const searching = ref(false)
const submittingOffline = ref(false)
const savingSub = ref(false)
const checkingAll = ref(false)
const syncingOffline = ref(false)
const busyId = ref('')

// Editing existing subscription in workbench (empty = creating new)
const editingSubId = ref('')

// Search & Filter workbench state
const workbench = reactive({
  query: '',
  sources: ['pansou', 'tg', 'mikan', 'acgnx', 'nyaa', 'bt4g'] as string[],
  channel_filter: 'all' as 'all' | 'share115' | 'magnet',
  custom_url: '',
  show_custom: false,
  min_resolution: 0,
  groups: [] as string[],
  include_text: '',
  exclude_text: '',
  exclude_batch: true,
  tmdb_kind: '' as '' | 'tv' | 'movie',
  tmdb_id: 0,
  tmdb_title: '',
  source_season: 0,
  season: 0,
  episode_offset: 0,
  skip_in_library: true,
  allow_upgrade: false,
  skip_watched_upgrade: true,
  auto_organize: true,
})

const workbenchWashMode = computed<'none' | 'unwatched' | 'always'>({
  get: () => (!workbench.allow_upgrade ? 'none' : workbench.skip_watched_upgrade ? 'unwatched' : 'always'),
  set: v => {
    workbench.allow_upgrade = v !== 'none'
    workbench.skip_watched_upgrade = v !== 'always'
  },
})

// External sources config (PanSou + public TG channels + CMS Open API push target + custom ad block words)
const showExtConfig = ref(false)
const extSaving = ref(false)
const panSouChecking = ref(false)
const panSouHealth = ref<PanSouHealth | null>(null)
const cmsChecking = ref(false)
const cmsHealth = ref<CMSPushHealth | null>(null)
const cmsEnabledSaved = ref(false)
const pushingCMS = ref(false)
const pushingWeCom = ref(false)
const wecomApps = ref<WeComAppInfo[]>([])
const selectedWeComAppId = ref('')
const extSavedTokens = reactive({
  pansou: false,
  cms: false,
  cmsWeComToken: false,
  cmsWeComAESKey: false,
})
const extForm = reactive({
  pansou_enabled: true,
  pansou_url: 'http://192.168.31.142:7124',
  pansou_token: '',
  tg_channels_text: 'QukanMovie, Lsp115',
  ad_block_text: '',
  cms_enabled: false,
  cms_mode: 'wecom_forward' as 'wecom_forward' | 'open_api',
  cms_url: '',
  cms_token: '',
  cms_forward_url: '',
  cms_wecom_corp_id: '',
  cms_wecom_token: '',
  cms_wecom_aes_key: '',
})

// TMDB inline lookup state
const tmdbLookupBusy = ref(false)
const tmdbCandidates = ref<TMDBCandidate[]>([])
const showTmdbPicker = ref(false)
const userUnboundTmdb = ref(false)
const lastSearchedQuery = ref('')

// Live search result
const searchResult = ref<RSSSearchResult | null>(null)
const viewFilter = ref<'actionable' | 'matched' | 'all'>('actionable')
const selectedHashes = ref<string[]>([])

// Save subscription drawer
const showSaveDrawer = ref(false)
const saveDrawerRef = ref<HTMLElement | null>(null)
const saveForm = reactive({
  name: '',
  interval_minutes: 60,
  delivery_target: '115' as '115' | 'cms',
  seed_mode: 'skip_existing' as 'skip_existing' | 'download_latest' | 'selected' | 'download_all',
  latest_count: 1,
})

// History records for slide-over detail drawer
const historyLoading = ref(false)
const historyItems = ref<RSSItemRecord[]>([])
const historyFilter = ref<'all' | 'active' | 'organized' | 'failed' | 'skipped'>('all')
const shareTarget = ref<ShareLinkTarget | null>(null)
const copiedKey = ref('')
const checkingShares = ref(false)
const shareCheckMap = ref<Record<string, RSSShareCheckStatus>>({})

// Subscription workspace layout state (default to My Subscriptions poster wall)
const panelMode = ref<'subs' | 'discover' | 'search'>('subs')
const subStatusTab = ref<'subscribing' | 'incomplete' | 'completed'>('subscribing')
const subViewMode = ref<'grid' | 'list'>('grid')
const detailSubId = ref('')
const brokenPosters = reactive<Record<string, boolean>>({})

// TMDB + Douban Discovery & Subscribe state
const discoverSource = ref<DiscoverSourceId>('tmdb_cn_tv')
const discoverQuery = ref('')
const discoverKind = ref<'' | 'tv' | 'movie'>('')
const discoverLoading = ref(false)
const discoverLoadingMore = ref(false)
const discoverLoadedOnce = ref(false)
const discoverItems = ref<DiscoverMediaItem[]>([])
const discoverPage = ref(1)
const discoverHasMore = ref(false)
const discoverFallbackMsg = ref('')
const discoverBrokenPosters = reactive<Record<string, boolean>>({})
const subscribeModalTarget = ref<DiscoverMediaItem | null>(null)

const discoverCategories: Array<{ id: DiscoverSourceId; label: string }> = [
  { id: 'tmdb_cn_tv', label: '国产热播' },
  { id: 'tmdb_on_air', label: '正在播出' },
  { id: 'tmdb_trending_tv', label: '本周热剧' },
  { id: 'tmdb_us_tv', label: '欧美热剧' },
  { id: 'tmdb_jpkr_tv', label: '日韩剧集' },
  { id: 'tmdb_anime', label: '热门动漫' },
  { id: 'tmdb_trending_movie', label: '热门电影' },
  { id: 'tmdb_now_playing', label: '院线新片' },
  { id: 'douban_tv', label: '豆瓣热剧' },
  { id: 'douban_tv_hot', label: '豆瓣全球剧' },
  { id: 'douban_movie', label: '豆瓣热影' },
  { id: 'douban_movie_top', label: '豆瓣热门电影' },
]

function discoverItemKey(item: DiscoverMediaItem): string {
  return `${item.source}:${item.kind}:${item.tmdb_id || item.douban_id || item.title}`
}

async function loadDiscover(append = false) {
  const nextPage = append ? discoverPage.value + 1 : 1
  if (append) {
    if (discoverLoadingMore.value || !discoverHasMore.value) return
    discoverLoadingMore.value = true
  } else {
    discoverLoading.value = true
    discoverFallbackMsg.value = ''
  }
  try {
    const res = await rssApi.discover({
      source: discoverSource.value,
      q: discoverQuery.value.trim() || undefined,
      kind: discoverKind.value || undefined,
      page: nextPage,
    })
    const batch = res.items || []
    if (append) {
      const seen = new Set(discoverItems.value.map(discoverItemKey))
      const merged = [...discoverItems.value]
      for (const it of batch) {
        const k = discoverItemKey(it)
        if (!seen.has(k)) {
          seen.add(k)
          merged.push(it)
        }
      }
      discoverItems.value = merged
    } else {
      discoverItems.value = batch
    }
    discoverPage.value = res.page || nextPage
    discoverHasMore.value = Boolean(res.has_more) && batch.length > 0
    discoverFallbackMsg.value = res.fallback_message || ''
    discoverLoadedOnce.value = true
  } catch (err) {
    reportError(err, '加载 TMDB / 豆瓣发现列表失败')
  } finally {
    discoverLoading.value = false
    discoverLoadingMore.value = false
  }
}

function selectDiscoverSource(src: DiscoverSourceId) {
  discoverSource.value = src
  discoverQuery.value = ''
  void loadDiscover(false)
}

function runDiscoverSearch() {
  void loadDiscover(false)
}

function clearDiscoverSearch() {
  discoverQuery.value = ''
  discoverKind.value = ''
  void loadDiscover(false)
}

function loadMoreDiscover() {
  void loadDiscover(true)
}

let prefetchTimer: ReturnType<typeof setTimeout> | null = null

function scheduleDiscoverPrefetch(item: DiscoverMediaItem) {
  cancelDiscoverPrefetch()
  prefetchTimer = setTimeout(() => {
    rssApi.prefetchDiscoverDetail({
      kind: item.kind,
      id: item.tmdb_id,
      douban_id: item.douban_id,
      title: item.title,
      year: item.year,
    })
  }, 150)
}

function cancelDiscoverPrefetch() {
  if (prefetchTimer) {
    clearTimeout(prefetchTimer)
    prefetchTimer = null
  }
}

function openDiscoverDetail(item: DiscoverMediaItem) {
  cancelDiscoverPrefetch()
  subscribeModalTarget.value = item
}

async function onMediaSubscribed(newSub: RSSSubscription) {
  subscribeModalTarget.value = null
  try {
    const listRes = await rssApi.listSubscriptions()
    subscriptions.value = listRes.items || []
  } catch {
    subscriptions.value = [newSub, ...subscriptions.value]
  }
  panelMode.value = 'subs'
  subStatusTab.value = 'subscribing'
  // Refresh discover badges lazily in background
  if (discoverLoadedOnce.value) {
    void loadDiscover()
  }
}

async function onOpenExistingSub(subId: string) {
  subscribeModalTarget.value = null
  panelMode.value = 'subs'
  const found = subscriptions.value.find(s => s.id === subId)
  if (found) {
    subStatusTab.value = subLifecycle(found)
    await openSubDetail(found)
  }
}

async function onOpenManualSearchFromModal(payload: { query: string; kind: 'tv' | 'movie'; tmdbId: number; title: string; season: number }) {
  subscribeModalTarget.value = null
  editingSubId.value = ''
  panelMode.value = 'search'
  workbench.query = payload.query
  workbench.tmdb_kind = payload.tmdbId > 0 ? payload.kind : ''
  workbench.tmdb_id = payload.tmdbId || 0
  workbench.tmdb_title = payload.title
  workbench.season = payload.season || 0
  lastSearchedQuery.value = payload.query
  await runSearch()
}

watch(panelMode, mode => {
  if (mode === 'discover' && !discoverLoadedOnce.value && !discoverLoading.value) {
    void loadDiscover()
  }
})

const detailSub = computed(() => subscriptions.value.find(s => s.id === detailSubId.value) || null)

function subLifecycle(sub: RSSSubscription): 'subscribing' | 'incomplete' | 'completed' {
  if (sub.progress?.lifecycle) return sub.progress.lifecycle
  if (sub.last_status === 'completed') return 'completed'
  if (sub.last_status === 'error' || !sub.enabled) return 'incomplete'
  return 'subscribing'
}

const subscribingSubs = computed(() => subscriptions.value.filter(s => subLifecycle(s) === 'subscribing'))
const incompleteSubs = computed(() => subscriptions.value.filter(s => subLifecycle(s) === 'incomplete'))
const completedSubs = computed(() => subscriptions.value.filter(s => subLifecycle(s) === 'completed'))

const visibleTabSubs = computed(() => {
  if (subStatusTab.value === 'incomplete') return incompleteSubs.value
  if (subStatusTab.value === 'completed') return completedSubs.value
  return subscribingSubs.value
})

const posterGradients = [
  'linear-gradient(155deg, #2563eb 0%, #1d4ed8 46%, #0f172a 100%)',
  'linear-gradient(155deg, #0891b2 0%, #0f766e 48%, #042f2e 100%)',
  'linear-gradient(155deg, #7c3aed 0%, #4338ca 48%, #1e1b4b 100%)',
  'linear-gradient(155deg, #d97706 0%, #b45309 48%, #1c1917 100%)',
]

function posterFallbackBg(id: string): string {
  let h = 0
  for (let i = 0; i < id.length; i++) h = (h * 31 + id.charCodeAt(i)) >>> 0
  return posterGradients[h % posterGradients.length]
}

function subProgressDenom(sub: RSSSubscription): number {
  const p = sub.progress
  if (!p) return 0
  return Math.max(p.tmdb_total_episodes || 0, p.total_episodes || 0)
}

function subStateChip(sub: RSSSubscription): { label: string; cls: string } {
  const lc = subLifecycle(sub)
  const p = sub.progress
  if (lc === 'completed') {
    return { label: '已完成', cls: 'st-pill-done' }
  }
  if (sub.last_status === 'checking') {
    return { label: '首轮搜源中…', cls: 'st-pill-info' }
  }
  if (p && p.downloading_episodes > 0) {
    const pct = p.offline_avg_percent ? ` ${p.offline_avg_percent.toFixed(0)}%` : ''
    return { label: `离线中${pct}`, cls: 'st-pill-warn' }
  }
  if (p && p.organizing_episodes > 0) {
    return { label: `整理中 ${p.organizing_episodes}集`, cls: 'st-pill-info' }
  }
  if (lc === 'incomplete') {
    if (p && p.missing_episodes > 0) {
      return { label: `未完成 · 缺 ${p.missing_episodes} 集`, cls: 'st-pill-warn' }
    }
    if (sub.last_status === 'error') {
      return { label: '未完成 · 异常', cls: 'st-pill-err' }
    }
    if (!sub.enabled) {
      return { label: '未完成 · 已暂停', cls: 'st-pill-muted' }
    }
    return { label: '未完成', cls: 'st-pill-warn' }
  }
  return { label: '订阅中', cls: 'st-pill-info' }
}

function tmdbMetaLine(sub: RSSSubscription): string {
  const p = sub.progress
  if (sub.tmdb_kind === 'movie') {
    return p && p.organized_episodes >= 1 ? '电影 · 已入库' : '电影 · 等待可用资源'
  }
  const parts: string[] = []
  if (p?.tmdb_ended) parts.push('TMDB 已完结')
  else if (p?.tmdb_status) parts.push('TMDB 连载中')
  const denom = subProgressDenom(sub)
  if (denom > 0) {
    parts.push(`${p?.organized_episodes || 0} / ${denom} 集`)
  }
  if (p?.next_episode_text && !p.tmdb_ended) {
    parts.push(`下集 ${p.next_episode_text}`)
  }
  return parts.join(' · ') || '等待首次巡检'
}

async function openSubDetail(sub: RSSSubscription) {
  detailSubId.value = sub.id
  historyFilter.value = 'all'
  await loadSubHistory(sub.id)
}

const drawerHistoryRef = ref<HTMLElement | null>(null)
const clearingFailedItems = ref(false)

function focusFailedHistory() {
  historyFilter.value = 'failed'
  void nextTick(() => {
    drawerHistoryRef.value?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  })
}

async function clearDetailFailedItems() {
  const sub = detailSub.value
  if (!sub) return
  clearingFailedItems.value = true
  try {
    const res = await rssApi.clearFailedItems(sub.id)
    pushToast(`已清理 ${res.cleared} 条失效/失败链接记录`, 'ok')
    await Promise.all([
      loadSubHistory(sub.id),
      rssApi.listSubscriptions().then(r => {
        subscriptions.value = r.items || []
      }),
    ])
  } catch (err) {
    reportError(err, '清理失效记录失败')
  } finally {
    clearingFailedItems.value = false
  }
}

function closeSubDetail() {
  detailSubId.value = ''
}

async function setSubCompleted(sub: RSSSubscription, completed: boolean) {
  busyId.value = sub.id
  try {
    await rssApi.updateSubscription(sub.id, { completed })
    const listRes = await rssApi.listSubscriptions()
    subscriptions.value = listRes.items || []
    pushToast(completed ? `「${sub.name}」已归入已完成订阅` : `「${sub.name}」已移回订阅中`, 'ok')
  } catch (err) {
    reportError(err, completed ? '标记完成失败' : '恢复订阅失败')
  } finally {
    busyId.value = ''
  }
}

async function clearAllCompleted() {
  const list = completedSubs.value
  if (!list.length) return
  if (!window.confirm(`确认清空全部 ${list.length} 项已完成订阅？已入库的本地媒体和 115 云端文件不受影响。`)) return
  for (const s of list) {
    try {
      await rssApi.deleteSubscription(s.id)
    } catch {
      // continue deleting remaining
    }
  }
  if (detailSubId.value && list.some(s => s.id === detailSubId.value)) {
    detailSubId.value = ''
  }
  const listRes = await rssApi.listSubscriptions()
  subscriptions.value = listRes.items || []
  pushToast(`已清理 ${list.length} 项已完成订阅`, 'ok')
}

const filteredHistoryItems = computed(() => {
  const list = historyItems.value
  switch (historyFilter.value) {
    case 'active':
      return list.filter(i => i.status === 'queued' || i.status === 'downloading' || i.status === 'organizing')
    case 'organized':
      return list.filter(i => i.status === 'organized' || i.status === 'completed')
    case 'failed':
      return list.filter(i => i.status === 'failed')
    case 'skipped':
      return list.filter(i => i.status === 'skipped')
    default:
      return list
  }
})

const hasActiveSubs = computed(() =>
  subscriptions.value.some(
    s =>
      s.last_status === 'checking' ||
      ((s.progress?.downloading_episodes || 0) + (s.progress?.organizing_episodes || 0)) > 0,
  ),
)

let pollTimer: number | null = null
async function refreshSubscriptionsSilent() {
  try {
    const res = await rssApi.listSubscriptions()
    subscriptions.value = res.items || []
    const activeDetailId = detailSubId.value
    if (activeDetailId) {
      const hRes = await rssApi.listItems(activeDetailId, 200)
      historyItems.value = hRes.items || []
    }
  } catch {
    // ignore transient poll errors
  }
}

watch(hasActiveSubs, active => {
  if (active && pollTimer === null) {
    pollTimer = window.setInterval(() => {
      void refreshSubscriptionsSilent()
    }, 6000)
  } else if (!active && pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
})

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    if (subscribeModalTarget.value) {
      subscribeModalTarget.value = null
    } else if (detailSubId.value && !shareTarget.value) {
      closeSubDetail()
    }
  }
}

onUnmounted(() => {
  cancelDiscoverPrefetch()
  window.removeEventListener('keydown', onKeydown)
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
})

function formatSpeed(bps?: number): string {
  if (!bps || bps <= 0) return ''
  return `${formatBytes(bps)}/s`
}

function openSubShare(sub: RSSSubscription) {
  shareTarget.value = {
    mode: 'subscription',
    subscriptionId: sub.id,
    title: sub.name,
  }
}

function epCellTitle(season: number, ep: RSSEpisodeProgressItem): string {
  const tag = `S${String(season).padStart(2, '0')}E${String(ep.episode).padStart(2, '0')}`
  const statusMap: Record<RSSEpisodeProgressItem['status'], string> = {
    organized: '已整理入库',
    organizing: '正在刮削整理入库',
    downloading: '115 云离线下载中',
    failed: '候选链接已失效/失败',
    skipped: '历史已跳过（点「补齐缺失」可重抓）',
    missing: '暂未抓取',
    unaired: 'TMDB 尚未播出',
  }
  const parts = [tag, statusMap[ep.status] || ep.status]
  if (ep.status === 'downloading') {
    if (ep.offline_percent && ep.offline_percent > 0) parts.push(`${ep.offline_percent.toFixed(1)}%`)
    if (ep.offline_speed && ep.offline_speed > 0) parts.push(formatSpeed(ep.offline_speed))
  }
  if (ep.quality) parts.push(ep.quality)
  if (ep.error) parts.push(ep.error)
  return parts.join(' · ')
}

function progressPct(part: number, total: number): string {
  if (!total || total <= 0 || !part || part <= 0) return '0%'
  return `${Math.min(100, Math.round((part / total) * 1000) / 10)}%`
}

async function copyResourceLink(key: string, url: string, label: string) {
  if (!url) return
  const ok = await copyToClipboard(url)
  if (ok) {
    copiedKey.value = key
    pushToast(`已复制${label}`, 'ok')
    window.setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = ''
    }, 1800)
  } else {
    pushToast('复制失败，请手动选中链接复制', 'warn')
  }
}

function isShare115URL(value?: string): boolean {
  return Boolean(value && /^https?:\/\//i.test(value))
}

const resolutionOptions = [
  { label: '全部清晰度', value: 0 },
  { label: '4K / 2160p', value: 2160 },
  { label: '1080p+', value: 1080 },
  { label: '720p+', value: 720 },
]

const intervalPresets = [
  { label: '每 30 分钟', value: 30 },
  { label: '每 1 小时', value: 60 },
  { label: '每 3 小时', value: 180 },
  { label: '每 6 小时', value: 360 },
  { label: '每 12 小时', value: 720 },
  { label: '每 24 小时', value: 1440 },
]

function splitKeywords(text: string): string[] {
  return text
    .split(/[,，\n]+/)
    .map(s => s.trim())
    .filter(Boolean)
}

function toggleSource(id: string) {
  const idx = workbench.sources.indexOf(id)
  if (idx >= 0) {
    workbench.sources.splice(idx, 1)
  } else {
    workbench.sources.push(id)
  }
}

function toggleGroup(group: string) {
  const idx = workbench.groups.indexOf(group)
  if (idx >= 0) {
    workbench.groups.splice(idx, 1)
  } else {
    workbench.groups.push(group)
  }
}

// Instant 0ms client-side filter evaluation mirroring backend rules
const evaluatedItems = computed<RSSSearchItem[]>(() => {
  const raw = searchResult.value?.items || []
  if (!raw.length) return []
  const incKws = splitKeywords(workbench.include_text)
  const excKws = splitKeywords(workbench.exclude_text)
  const groups = workbench.groups.map(g => g.toLowerCase())

  return raw.map(item => {
    const titleLower = item.title.toLowerCase()
    let matched = true
    let reason = ''

    const itemKind = item.kind || 'magnet'
    const shareSt = shareCheckMap.value[item.info_hash]
    if (itemKind === 'share115') {
      if (shareSt && !shareSt.alive) {
        matched = false
        reason = `115 链接已失效：${shareSt.reason || '链接已过期'}`
      } else if (!item.matched && item.filter_reason?.startsWith('115 链接已失效')) {
        matched = false
        reason = item.filter_reason
      }
    }
    if (matched && workbench.channel_filter !== 'all' && itemKind !== workbench.channel_filter) {
      matched = false
      reason = workbench.channel_filter === 'share115' ? '仅看 115 秒转存' : '仅看磁力离线'
    }
    const allow115SeasonPack =
      itemKind === 'share115' &&
      Boolean(item.parsed.is_season_pack) &&
      !item.parsed.is_non_video &&
      workbench.tmdb_kind !== 'movie'
    let deferredResProbe = false

    if (matched && workbench.exclude_batch && item.parsed.is_non_video) {
      matched = false
      reason = '已排除非正片音频/OST'
    }
    if (matched && workbench.exclude_batch && item.parsed.is_batch && !allow115SeasonPack) {
      matched = false
      reason = '已排除合集/非正片'
    }
    if (matched && workbench.exclude_batch && workbench.tmdb_kind === 'tv' && workbench.tmdb_id > 0 && !item.parsed.has_episode && !allow115SeasonPack) {
      matched = false
      reason = '未识别有效集号（疑似合集/OST/番外）'
    }
    if (matched && workbench.min_resolution > 0) {
      const probedRes = shareSt?.alive && (shareSt.detected_resolution || 0) > 0 ? shareSt.detected_resolution || 0 : 0
      const titleRes = item.parsed.quality?.resolution || 0
      const res = titleRes || probedRes || 0
      if (res < workbench.min_resolution) {
        if (res === 0 && allow115SeasonPack) {
          deferredResProbe = true
        } else {
          matched = false
          reason = res
            ? !titleRes && probedRes
              ? `115 分享实测清晰度 ${res}P 低于 ${workbench.min_resolution}P`
              : `清晰度 ${res}P 低于 ${workbench.min_resolution}P`
            : `未识别清晰度（要求 ≥ ${workbench.min_resolution}P）`
        }
      }
    }
    if (matched && groups.length > 0) {
      const gLower = (item.parsed.group || '').toLowerCase()
      const hit = groups.some(g => gLower === g || titleLower.includes(g))
      if (!hit) {
        matched = false
        reason = '发布组不匹配'
      }
    }
    if (matched && workbench.source_season > 0 && item.parsed.has_episode && item.parsed.raw_season && item.parsed.raw_season !== workbench.source_season) {
      matched = false
      reason = `源季号 S${String(item.parsed.raw_season).padStart(2, '0')} 与筛选源季 S${String(workbench.source_season).padStart(2, '0')} 不符`
    }
    if (matched && item.parsed.is_season_pack && item.parsed.raw_season) {
      const sStart = item.parsed.raw_season
      const sEnd = Math.max(item.parsed.season_end || sStart, sStart)
      const wantSeason = workbench.source_season > 0 ? workbench.source_season : workbench.season > 0 ? workbench.season : 0
      const wantLabel = workbench.source_season > 0 ? '筛选源季' : '目标季'
      if (wantSeason > 0 && (wantSeason < sStart || wantSeason > sEnd)) {
        matched = false
        reason =
          sEnd > sStart
            ? `季范围 S${String(sStart).padStart(2, '0')}-S${String(sEnd).padStart(2, '0')} 与${wantLabel} S${String(wantSeason).padStart(2, '0')} 不符`
            : `季号 S${String(sStart).padStart(2, '0')} 与${wantLabel} S${String(wantSeason).padStart(2, '0')} 不符`
      }
    }
    if (matched) {
      for (const kw of incKws) {
        if (kw.startsWith('/') && kw.endsWith('/') && kw.length > 2) {
          try {
            if (!new RegExp(kw.slice(1, -1), 'i').test(item.title)) {
              matched = false
              reason = `未匹配包含正则 ${kw}`
              break
            }
          } catch {
            // ignore partial regex while typing
          }
        } else if (!titleLower.includes(kw.toLowerCase())) {
          matched = false
          reason = `缺少包含词：${kw}`
          break
        }
      }
    }
    if (matched) {
      for (const kw of excKws) {
        if (kw.startsWith('/') && kw.endsWith('/') && kw.length > 2) {
          try {
            if (new RegExp(kw.slice(1, -1), 'i').test(item.title)) {
              matched = false
              reason = `命中排除正则 ${kw}`
              break
            }
          } catch {
            // ignore partial regex while typing
          }
        } else if (titleLower.includes(kw.toLowerCase())) {
          matched = false
          reason = `命中排除词：${kw}`
          break
        }
      }
    }

    const libStatus = workbench.skip_in_library
      ? item.library_status
      : item.library_status === 'in_library'
        ? 'new'
        : item.library_status
    const libNote =
      matched && libStatus === 'new' && deferredResProbe
        ? `提交前自动探测 ≥ ${workbench.min_resolution}P`
        : item.library_note
    const actionable = matched && (libStatus === 'new' || libStatus === 'upgrade')

    return {
      ...item,
      matched,
      filter_reason: reason,
      library_status: libStatus,
      library_note: libNote,
      actionable,
    }
  })
})

const visibleItems = computed(() => {
  if (viewFilter.value === 'all') return evaluatedItems.value
  if (viewFilter.value === 'matched') return evaluatedItems.value.filter(i => i.matched)
  return evaluatedItems.value.filter(i => i.actionable)
})

// Friendly status digest when local library already covers all matched RSS items (TV or Movie)
const upToDateInfo = computed(() => {
  if (!searchResult.value?.library_summary) return null
  const lib = searchResult.value.library_summary
  if (lib.tmdb_kind === 'movie' && lib.has_movie) {
    return {
      isMovie: true as const,
      movieCount: lib.movie_count || 1,
      bestQuality: lib.movie_best_quality || '',
    }
  }
  const seasons = lib.seasons || []
  const topSeason = seasons.length ? [...seasons].sort((a, b) => b.max_episode - a.max_episode)[0] : null
  const latestMatched = evaluatedItems.value.find(i => i.matched && i.parsed.has_episode)
  if (!topSeason) return null
  const nextS = String(topSeason.season).padStart(2, '0')
  const nextE = String(topSeason.max_episode + 1).padStart(2, '0')
  const curE = String(topSeason.max_episode).padStart(2, '0')
  return {
    isMovie: false as const,
    seasonNum: topSeason.season,
    haveCount: topSeason.count,
    curLabel: `S${nextS}E${curE}`,
    nextLabel: `S${nextS}E${nextE}`,
    latestRSSLabel: latestMatched
      ? latestMatched.parsed.mapped && latestMatched.parsed.raw_episode_label
        ? `${latestMatched.parsed.raw_episode_label} → ${latestMatched.parsed.episode_label}`
        : latestMatched.parsed.episode_label || latestMatched.title
      : '',
  }
})

const liveStats = computed(() => {
  const list = evaluatedItems.value
  let matched = 0
  let actionable = 0
  let inLib = 0
  let upgrade = 0
  let seen = 0
  for (const it of list) {
    if (it.matched) matched++
    if (it.actionable) actionable++
    if (it.library_status === 'in_library') inLib++
    else if (it.library_status === 'upgrade') upgrade++
    else if (it.library_status === 'seen_hash') seen++
  }
  return { total: list.length, matched, filtered: list.length - matched, actionable, inLib, upgrade, seen }
})

const selectedSet = computed(() => new Set(selectedHashes.value))

// Smart alignment suggestion when RSS multi-season numbering differs from merged TMDB season (e.g. 沧元图 S03E37 -> TMDB S01E106)
const alignSuggestion = computed(() => {
  if (workbench.tmdb_kind !== 'tv' || workbench.tmdb_id <= 0) return null
  const seasons = searchResult.value?.library_summary?.seasons || []
  if (!seasons.length) return null
  const libSeason = [...seasons].sort((a, b) => b.max_episode - a.max_episode)[0]
  if (!libSeason || libSeason.max_episode <= 0) return null
  const candidate =
    evaluatedItems.value.find(i => i.matched && i.parsed.has_episode && !i.parsed.is_batch && (i.parsed.raw_episode || 0) > 0) ||
    evaluatedItems.value.find(i => i.parsed.has_episode && !i.parsed.is_batch && (i.parsed.raw_episode || 0) > 0)
  if (!candidate) return null
  const rawS = candidate.parsed.raw_season || 1
  const rawE = candidate.parsed.raw_episode_end || candidate.parsed.raw_episode || 0
  if (rawE <= 0) return null
  const sameOffset = libSeason.max_episode - rawE
  const nextOffset = libSeason.max_episode + 1 - rawE
  const mismatch = rawS !== libSeason.season || Math.abs(sameOffset) > 3
  return {
    mismatch,
    rawSeason: rawS,
    rawEp: rawE,
    rawLabel: candidate.parsed.raw_episode_label || `S${String(rawS).padStart(2, '0')}E${String(rawE).padStart(2, '0')}`,
    libSeason: libSeason.season,
    libMaxEp: libSeason.max_episode,
    sameOffset,
    nextOffset,
  }
})

async function applyAlign(targetSeason: number, sourceSeason: number, offset: number) {
  workbench.source_season = sourceSeason
  workbench.season = targetSeason
  workbench.episode_offset = offset
  pushToast(`已应用映射：仅抓源 S${String(sourceSeason).padStart(2, '0')} → TMDB S${String(targetSeason).padStart(2, '0')} (偏移 ${offset >= 0 ? '+' : ''}${offset})`, 'ok')
  await runSearch()
}

function toggleSelect(hash: string) {
  const idx = selectedHashes.value.indexOf(hash)
  if (idx >= 0) selectedHashes.value.splice(idx, 1)
  else selectedHashes.value.push(hash)
}

function selectAllActionable() {
  const targets = evaluatedItems.value.filter(i => i.actionable).map(i => i.info_hash)
  if (targets.length && targets.every(h => selectedSet.value.has(h))) {
    selectedHashes.value = []
  } else {
    selectedHashes.value = targets
  }
}

function clearSelection() {
  selectedHashes.value = []
}

async function loadInitial() {
  loadingSubs.value = true
  try {
    const [srcRes, subRes, wecomRes] = await Promise.all([
      rssApi.sources(),
      rssApi.listSubscriptions(),
      settingsApi.listWeComApps().catch(() => ({ items: [] as WeComAppInfo[] })),
    ])
    builtinSources.value = srcRes.sources || []
    subscriptions.value = subRes.items || []
    if (!subscriptions.value.length) {
      panelMode.value = 'discover'
      void loadDiscover()
    } else if (!editingSubId.value) {
      panelMode.value = 'subs'
      if (subscribingSubs.value.length > 0) subStatusTab.value = 'subscribing'
      else if (incompleteSubs.value.length > 0) subStatusTab.value = 'incomplete'
      else if (completedSubs.value.length > 0) subStatusTab.value = 'completed'
    }
    if (srcRes.external) {
      applyExtConfig(srcRes.external)
    }
    wecomApps.value = wecomRes.items || []
    if (!selectedWeComAppId.value && wecomApps.value.length > 0) {
      // Prefer the first extra WeCom app (e.g. CMS WeCom) if configured, otherwise primary.
      const extra = wecomApps.value.find(a => !a.is_primary)
      selectedWeComAppId.value = (extra || wecomApps.value[0]).id
    }
  } catch (err) {
    reportError(err, '加载 RSS 追更配置失败')
  } finally {
    loadingSubs.value = false
  }
}

function applyExtConfig(cfg: RSSExternalSourcesConfig) {
  extForm.pansou_enabled = Boolean(cfg.pansou_enabled)
  extForm.pansou_url = cfg.pansou_url || ''
  extSavedTokens.pansou = Boolean(cfg.pansou_token)
  extForm.pansou_token = ''
  extForm.tg_channels_text = (cfg.tg_channels || []).join(', ')
  extForm.ad_block_text = (cfg.ad_block_words || []).join(', ')
  extForm.cms_enabled = Boolean(cfg.cms_enabled)
  extForm.cms_mode = cfg.cms_mode === 'open_api' ? 'open_api' : cfg.cms_forward_url || cfg.cms_mode === 'wecom_forward' ? 'wecom_forward' : 'open_api'
  extForm.cms_url = cfg.cms_url || ''
  extSavedTokens.cms = Boolean(cfg.cms_token)
  extForm.cms_token = ''
  extForm.cms_forward_url = cfg.cms_forward_url || ''
  extForm.cms_wecom_corp_id = cfg.cms_wecom_corp_id || ''
  extSavedTokens.cmsWeComToken = Boolean(cfg.cms_wecom_token)
  extForm.cms_wecom_token = ''
  extSavedTokens.cmsWeComAESKey = Boolean(cfg.cms_wecom_aes_key)
  extForm.cms_wecom_aes_key = ''
  cmsEnabledSaved.value = Boolean(cfg.cms_enabled && (cfg.cms_forward_url || cfg.cms_url))
}

async function saveExternalConfig() {
  extSaving.value = true
  try {
    const saved = await rssApi.saveConfig({
      pansou_enabled: extForm.pansou_enabled,
      pansou_url: extForm.pansou_url.trim(),
      pansou_token: extForm.pansou_token.trim() || (extSavedTokens.pansou ? '********' : ''),
      tg_channels: splitKeywords(extForm.tg_channels_text),
      ad_block_words: splitKeywords(extForm.ad_block_text),
      cms_enabled: extForm.cms_enabled,
      cms_mode: extForm.cms_mode,
      cms_url: extForm.cms_url.trim(),
      cms_token: extForm.cms_token.trim() || (extSavedTokens.cms ? '********' : ''),
      cms_forward_url: extForm.cms_forward_url.trim(),
      cms_wecom_corp_id: extForm.cms_wecom_corp_id.trim(),
      cms_wecom_token: extForm.cms_wecom_token.trim() || (extSavedTokens.cmsWeComToken ? '********' : ''),
      cms_wecom_aes_key: extForm.cms_wecom_aes_key.trim() || (extSavedTokens.cmsWeComAESKey ? '********' : ''),
    })
    applyExtConfig(saved)
    pushToast(
      `已保存配置（PanSou ${saved.pansou_enabled ? '已启用' : '已关闭'} · TG ${saved.tg_channels.length} 个 · CMS ${saved.cms_enabled ? '已启用' : '未启用'}）`,
      'ok',
    )
  } catch (err) {
    reportError(err, '保存 PanSou / TG / CMS 配置失败')
  } finally {
    extSaving.value = false
  }
}

async function testPanSouConn() {
  panSouChecking.value = true
  try {
    const res = await rssApi.checkPanSou(
      extForm.pansou_url.trim(),
      extForm.pansou_token.trim() || (extSavedTokens.pansou ? '********' : ''),
    )
    panSouHealth.value = res
    if (res.ok) {
      pushToast(`PanSou 连通正常：${res.channels_count} 个频道 + ${res.plugin_count} 个插件`, 'ok')
    } else {
      pushToast(`PanSou 连接失败：${res.error || '未知错误'}`, 'danger')
    }
  } catch (err) {
    reportError(err, '检测 PanSou 连通失败')
  } finally {
    panSouChecking.value = false
  }
}

async function testCMSConn() {
  cmsChecking.value = true
  try {
    const res = await rssApi.checkCMS({
      mode: extForm.cms_mode,
      url: extForm.cms_url.trim(),
      token: extForm.cms_token.trim() || (extSavedTokens.cms ? '********' : ''),
      forward_url: extForm.cms_forward_url.trim(),
      wecom_corp_id: extForm.cms_wecom_corp_id.trim(),
      wecom_token: extForm.cms_wecom_token.trim() || (extSavedTokens.cmsWeComToken ? '********' : ''),
      wecom_aes_key: extForm.cms_wecom_aes_key.trim() || (extSavedTokens.cmsWeComAESKey ? '********' : ''),
    })
    cmsHealth.value = res
    if (res.ok) {
      pushToast(res.message || 'CMS 连通正常', 'ok')
    } else {
      pushToast(`CMS 连接失败：${res.error || '未知错误'}`, 'danger')
    }
  } catch (err) {
    reportError(err, '检测 CMS 连通失败')
  } finally {
    cmsChecking.value = false
  }
}

function itemResourceURL(it: RSSSearchItem): string {
  return (it.kind === 'share115' ? it.share_url : it.magnet) || it.share_url || it.magnet || ''
}

async function pushSelectedToCMS(single?: RSSSearchItem) {
  const targets = single ? [single] : evaluatedItems.value.filter(i => selectedSet.value.has(i.info_hash))
  if (!targets.length) {
    pushToast('请先勾选至少一条要推送到 CMS 的资源', 'warn')
    return
  }
  const payload = targets
    .map(it => ({
      title: it.title,
      url: itemResourceURL(it),
      kind: it.kind || 'magnet',
    }))
    .filter(x => x.url)
  if (!payload.length) {
    pushToast('所选条目缺少有效的 115 分享链接或磁力链接', 'warn')
    return
  }
  pushingCMS.value = true
  try {
    const res = await rssApi.pushCMS(payload)
    if (res.failed === 0) {
      const msg = res.results?.[0]?.message
      pushToast(
        payload.length === 1 && msg ? `CMS：${msg}` : `已提交 ${res.submitted} 条资源至 Cloud Media Sync 转存`,
        'ok',
      )
      if (!single) selectedHashes.value = []
    } else {
      const firstErr = res.results?.find(r => !r.ok)?.error || '部分条目提交失败'
      pushToast(`CMS 提交完成：成功 ${res.submitted} 条，失败 ${res.failed} 条（${firstErr}）`, res.submitted > 0 ? 'warn' : 'danger')
    }
  } catch (err) {
    reportError(err, '推送至 CMS 失败')
  } finally {
    pushingCMS.value = false
  }
}

async function pushSelectedToWeCom(single?: RSSSearchItem) {
  if (!wecomApps.value.length) {
    pushToast('请先在「系统设置 → 企业微信」中启用至少一个企业微信应用', 'warn')
    return
  }
  const appId = selectedWeComAppId.value || wecomApps.value[0].id
  const appName = wecomApps.value.find(a => a.id === appId)?.name || '企业微信'
  const targets = single ? [single] : evaluatedItems.value.filter(i => selectedSet.value.has(i.info_hash))
  if (!targets.length) {
    pushToast('请先勾选至少一条要推送到企业微信的资源', 'warn')
    return
  }
  const items = targets
    .map(it => ({
      title: it.title,
      url: itemResourceURL(it),
    }))
    .filter(x => x.url)
  if (!items.length) {
    pushToast('所选条目缺少可推送链接', 'warn')
    return
  }
  pushingWeCom.value = true
  try {
    await settingsApi.pushWeComMessage({ app_id: appId, items })
    pushToast(`已推送 ${items.length} 条资源链接到「${appName}」`, 'ok')
    if (!single) selectedHashes.value = []
  } catch (err) {
    reportError(err, `推送到「${appName}」失败`)
  } finally {
    pushingWeCom.value = false
  }
}

const share115Count = computed(() =>
  (searchResult.value?.items || []).filter(i => i.kind === 'share115' && i.share_url).length,
)

async function checkSharesValidity() {
  const raw = searchResult.value?.items || []
  const candidates = raw.filter(i => i.kind === 'share115' && i.share_url)
  if (!candidates.length) {
    pushToast('当前结果中没有 115 分享链接', 'info')
    return
  }
  // Prioritize currently matched/actionable items first (backend caps batch check at 30 uncached shares).
  const prioritized = [...candidates].sort((a, b) => Number(b.matched) - Number(a.matched)).slice(0, 30)
  checkingShares.value = true
  try {
    const res = await rssApi.checkShares(
      prioritized.map(it => ({
        info_hash: it.info_hash,
        share_url: it.share_url!,
        share_code: it.share_code || '',
      })),
    )
    const merged = { ...shareCheckMap.value, ...(res.results || {}) }
    shareCheckMap.value = merged
    // Deselect any newly discovered dead shares automatically
    selectedHashes.value = selectedHashes.value.filter(h => merged[h]?.alive !== false)
    const vals = Object.values(res.results || {})
    const alive = vals.filter(v => v.alive).length
    const dead = vals.length - alive
    pushToast(
      dead > 0
        ? `已检测 ${vals.length} 条 115 链接：有效 ${alive} 条，失效 ${dead} 条（已自动排除）`
        : `已检测 ${vals.length} 条 115 链接：全部有效`,
      dead > 0 ? 'warn' : 'ok',
    )
  } catch (err) {
    reportError(err, '检测 115 链接有效性失败')
  } finally {
    checkingShares.value = false
  }
}

async function runSearch() {
  const q = workbench.query.trim()
  if (!q && !workbench.custom_url.trim()) {
    pushToast('请输入剧名/片名关键字，或展开填写自定义 RSS 链接', 'warn')
    return
  }
  // Whenever user switches to a different keyword (outside editing a saved subscription),
  // clear stale TMDB binding, season/offset rules, and group filters from the previous title!
  if (lastSearchedQuery.value && q !== lastSearchedQuery.value && !editingSubId.value) {
    workbench.tmdb_id = 0
    workbench.tmdb_title = ''
    workbench.tmdb_kind = ''
    workbench.source_season = 0
    workbench.season = 0
    workbench.episode_offset = 0
    workbench.groups = []
    saveForm.name = ''
    userUnboundTmdb.value = false
    showTmdbPicker.value = false
  }
  lastSearchedQuery.value = q
  searching.value = true
  try {
    const autoMatch = Boolean(q && workbench.tmdb_id === 0 && !userUnboundTmdb.value)
    const res = await rssApi.search({
      query: q,
      sources: workbench.sources,
      custom_url: workbench.custom_url.trim() || undefined,
      include_keywords: splitKeywords(workbench.include_text),
      exclude_keywords: splitKeywords(workbench.exclude_text),
      groups: workbench.groups,
      min_resolution: workbench.min_resolution,
      exclude_batch: workbench.exclude_batch,
      tmdb_kind: workbench.tmdb_kind,
      tmdb_id: workbench.tmdb_id > 0 ? workbench.tmdb_id : 0,
      source_season: workbench.source_season,
      season: workbench.season,
      episode_offset: workbench.episode_offset,
      skip_in_library: workbench.skip_in_library,
      allow_upgrade: workbench.allow_upgrade,
      skip_watched_upgrade: workbench.skip_watched_upgrade,
      auto_match_tmdb: autoMatch,
      subscription_id: editingSubId.value || undefined,
    })
    if (res.matched_tmdb && workbench.tmdb_id === 0) {
      workbench.tmdb_kind = res.matched_tmdb.kind
      workbench.tmdb_id = res.matched_tmdb.id
      workbench.tmdb_title = res.matched_tmdb.title
    }
    searchResult.value = res
    shareCheckMap.value = {}
    selectedHashes.value = []
    if (!saveForm.name && !editingSubId.value) {
      saveForm.name = buildSuggestedName()
    }
    if (res.items.length === 0) {
      pushToast('未检索到匹配磁力条目，可尝试换简短关键字或勾选 BT4G / YTS 等更多源', 'info')
    }
  } catch (err) {
    reportError(err, 'RSS 聚合搜索失败')
  } finally {
    searching.value = false
  }
}

function buildSuggestedName(): string {
  const base = workbench.tmdb_title || workbench.query.trim() || 'RSS 追更'
  const tags: string[] = []
  if (workbench.season > 0) tags.push(`S${String(workbench.season).padStart(2, '0')}`)
  if (workbench.min_resolution === 2160) tags.push('4K')
  else if (workbench.min_resolution === 1080) tags.push('1080P')
  if (workbench.groups.length === 1) tags.push(workbench.groups[0])
  return tags.length ? `${base} · ${tags.join(' ')}` : base
}

async function lookupTMDB() {
  const q = workbench.query.trim()
  if (!q) {
    pushToast('请先输入剧名或片名再检索 TMDB', 'warn')
    return
  }
  tmdbLookupBusy.value = true
  showTmdbPicker.value = true
  try {
    // When clicking "换一个" while already bound, search across BOTH movies & TV so user can switch type freely!
    const kind = workbench.tmdb_id > 0 ? '' : workbench.tmdb_kind
    const res = await organizeApi.tmdbSearch(q, kind)
    tmdbCandidates.value = (res.items || []).slice(0, 8)
    if (!tmdbCandidates.value.length) {
      pushToast(`未在 TMDB 找到「${q}」的相关记录`, 'info')
    }
  } catch (err) {
    reportError(err, 'TMDB 搜索失败')
  } finally {
    tmdbLookupBusy.value = false
  }
}

async function bindTMDB(cand: TMDBCandidate) {
  workbench.tmdb_kind = cand.kind
  workbench.tmdb_id = cand.id
  workbench.tmdb_title = cand.title
  workbench.source_season = 0
  workbench.season = 0
  workbench.episode_offset = 0
  userUnboundTmdb.value = false
  lastSearchedQuery.value = workbench.query.trim()
  showTmdbPicker.value = false
  if (!editingSubId.value) {
    saveForm.name = buildSuggestedName()
  }
  pushToast(`已绑定 TMDB：${cand.title} (${cand.kind === 'movie' ? '电影' : '剧集'}:${cand.id})`, 'ok')
  if (searchResult.value || workbench.query.trim()) {
    await runSearch()
  }
}

async function clearTMDB() {
  workbench.tmdb_id = 0
  workbench.tmdb_title = ''
  workbench.tmdb_kind = ''
  workbench.source_season = 0
  workbench.season = 0
  workbench.episode_offset = 0
  userUnboundTmdb.value = true
  if (searchResult.value) {
    await runSearch()
  }
}

async function offlineSelected(single?: RSSSearchItem) {
  const targets = single
    ? [single]
    : evaluatedItems.value.filter(i => selectedSet.value.has(i.info_hash))
  if (!targets.length) {
    pushToast('请先勾选至少一条要入库的资源', 'warn')
    return
  }
  submittingOffline.value = true
  try {
    const shareCnt = targets.filter(t => t.kind === 'share115').length
    const magCnt = targets.length - shareCnt
    const res = await rssApi.offline({
      items: targets.map(it => ({
        kind: it.kind || 'magnet',
        info_hash: it.info_hash,
        title: it.title,
        magnet: it.magnet || '',
        share_url: it.share_url || '',
        share_code: it.share_code || '',
        source: it.sources[0] || '',
        season: it.parsed.season || workbench.season || 0,
        episode: it.parsed.episode || 0,
        episode_end: it.parsed.episode_end || 0,
        quality_label: it.parsed.quality_label || '',
        pub_date: it.pub_date,
      })),
      tmdb_kind: workbench.tmdb_id > 0 ? workbench.tmdb_kind : '',
      tmdb_id: workbench.tmdb_id > 0 ? workbench.tmdb_id : 0,
      season: workbench.season,
      auto_organize: workbench.auto_organize,
    })
    const parts: string[] = []
    if (shareCnt > 0) parts.push(`${shareCnt} 条 115 秒转存`)
    if (magCnt > 0) parts.push(`${magCnt} 条 115 离线下载`)
    pushToast(`已提交 ${res.submitted} 条任务（${parts.join(' + ')}），完成后自动刮削入库`, 'ok')
    selectedHashes.value = []
    if (searchResult.value) {
      await runSearch()
    }
  } catch (err) {
    reportError(err, '提交入库任务失败')
  } finally {
    submittingOffline.value = false
  }
}

const distinctActionableEpisodes = computed(() => {
  const seen = new Set<string>()
  let count = 0
  for (const it of evaluatedItems.value) {
    if (!it.actionable) continue
    if (it.parsed.has_episode && it.parsed.season && it.parsed.episode) {
      const end = it.parsed.episode_end && it.parsed.episode_end > it.parsed.episode ? it.parsed.episode_end : it.parsed.episode
      const k = `S${it.parsed.season}E${it.parsed.episode}-${end}`
      if (seen.has(k)) continue
      seen.add(k)
    }
    count++
  }
  return count
})

const isEmptyLibraryShow = computed(() => {
  const lib = searchResult.value?.library_summary
  if (!lib) return false
  if (lib.tmdb_kind === 'movie') return !lib.has_movie
  return (lib.total_episodes || 0) === 0
})

async function openSaveDrawer() {
  if (!workbench.query.trim() && !workbench.custom_url.trim()) {
    pushToast('请先输入关键字或自定义 RSS 地址', 'warn')
    return
  }
  if (!editingSubId.value) {
    saveForm.name = buildSuggestedName()
    if (selectedHashes.value.length > 0) {
      saveForm.seed_mode = 'selected'
    } else if (isEmptyLibraryShow.value && distinctActionableEpisodes.value > 0) {
      saveForm.seed_mode = 'download_all'
    } else {
      saveForm.seed_mode = 'skip_existing'
    }
  }
  showSaveDrawer.value = true
  await nextTick()
  saveDrawerRef.value?.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
}

async function saveSubscription() {
  savingSub.value = true
  try {
    if (editingSubId.value) {
      const res = await rssApi.updateSubscription(editingSubId.value, {
        name: saveForm.name.trim() || buildSuggestedName(),
        query: workbench.query.trim(),
        sources: [...workbench.sources],
        sources_set: true,
        custom_url: workbench.custom_url.trim(),
        include_keywords: splitKeywords(workbench.include_text),
        include_set: true,
        exclude_keywords: splitKeywords(workbench.exclude_text),
        exclude_set: true,
        groups: [...workbench.groups],
        groups_set: true,
        min_resolution: workbench.min_resolution,
        exclude_batch: workbench.exclude_batch,
        tmdb_kind: workbench.tmdb_id > 0 ? workbench.tmdb_kind : '',
        tmdb_id: workbench.tmdb_id > 0 ? workbench.tmdb_id : 0,
        tmdb_title: workbench.tmdb_title,
        source_season: workbench.source_season,
        season: workbench.season,
        episode_offset: workbench.episode_offset,
        skip_in_library: workbench.skip_in_library,
        allow_upgrade: workbench.allow_upgrade,
        skip_watched_upgrade: workbench.skip_watched_upgrade,
        auto_organize: workbench.auto_organize,
        delivery_target: saveForm.delivery_target,
        interval_minutes: saveForm.interval_minutes,
      })
      pushToast(`已更新追更订阅：${res.item.name}`, 'ok')
      editingSubId.value = ''
      showSaveDrawer.value = false
    } else {
      const res = await rssApi.createSubscription({
        name: saveForm.name.trim() || buildSuggestedName(),
        query: workbench.query.trim(),
        sources: [...workbench.sources],
        custom_url: workbench.custom_url.trim() || undefined,
        include_keywords: splitKeywords(workbench.include_text),
        exclude_keywords: splitKeywords(workbench.exclude_text),
        groups: [...workbench.groups],
        min_resolution: workbench.min_resolution,
        exclude_batch: workbench.exclude_batch,
        tmdb_kind: workbench.tmdb_id > 0 ? workbench.tmdb_kind : '',
        tmdb_id: workbench.tmdb_id > 0 ? workbench.tmdb_id : 0,
        tmdb_title: workbench.tmdb_title,
        source_season: workbench.source_season,
        season: workbench.season,
        episode_offset: workbench.episode_offset,
        skip_in_library: workbench.skip_in_library,
        allow_upgrade: workbench.allow_upgrade,
        skip_watched_upgrade: workbench.skip_watched_upgrade,
        auto_organize: workbench.auto_organize,
        delivery_target: saveForm.delivery_target,
        interval_minutes: saveForm.interval_minutes,
        enabled: true,
        seed_mode: saveForm.seed_mode,
        latest_count: saveForm.latest_count,
        selected_hashes: saveForm.seed_mode === 'selected' ? [...selectedHashes.value] : undefined,
      })
      const submitted = res.summary?.submitted || 0
      const failed = res.summary?.failed || 0
      const skipped = res.summary?.skipped_seen || 0
      const targetText = saveForm.delivery_target === 'cms' ? '推送至 CMS' : '提交 115 入库'
      const failNote = failed > 0 ? `（自动排除 ${failed} 条失效链接并兜底）` : ''
      pushToast(
        submitted > 0
          ? `已创建追更订阅「${res.item.name}」：立即${targetText} ${submitted} 项${failNote}，跳过其余 ${skipped} 项`
          : failed > 0
            ? `已创建追更订阅「${res.item.name}」：当前 ${failed} 条候选链接已失效并排除，将自动等待新资源`
            : `已创建追更订阅「${res.item.name}」：已跳过历史 ${skipped} 项，后续新集将自动${targetText}`,
        submitted > 0 || failed === 0 ? 'ok' : 'warn',
      )
      showSaveDrawer.value = false
      selectedHashes.value = []
    }
    const listRes = await rssApi.listSubscriptions()
    subscriptions.value = listRes.items || []
    if (subscriptions.value.length > 0) {
      panelMode.value = 'subs'
      if (subscribingSubs.value.length > 0) subStatusTab.value = 'subscribing'
      else if (incompleteSubs.value.length > 0) subStatusTab.value = 'incomplete'
      else if (completedSubs.value.length > 0) subStatusTab.value = 'completed'
    }
  } catch (err) {
    reportError(err, editingSubId.value ? '更新 RSS 订阅失败' : '创建 RSS 订阅失败')
  } finally {
    savingSub.value = false
  }
}

async function loadSubIntoWorkbench(sub: RSSSubscription) {
  editingSubId.value = sub.id
  detailSubId.value = ''
  panelMode.value = 'search'
  workbench.query = sub.query || ''
  workbench.sources = sub.sources?.length ? [...sub.sources] : []
  workbench.custom_url = sub.custom_url || ''
  workbench.show_custom = Boolean(sub.custom_url)
  workbench.min_resolution = sub.min_resolution || 0
  workbench.groups = sub.groups ? [...sub.groups] : []
  workbench.include_text = (sub.include_keywords || []).join(', ')
  workbench.exclude_text = (sub.exclude_keywords || []).join(', ')
  workbench.exclude_batch = sub.exclude_batch
  workbench.tmdb_kind = (sub.tmdb_kind as 'tv' | 'movie' | '') || ''
  workbench.tmdb_id = sub.tmdb_id || 0
  workbench.tmdb_title = sub.tmdb_title || ''
  workbench.source_season = sub.source_season || 0
  workbench.season = sub.season || 0
  workbench.episode_offset = sub.episode_offset || 0
  workbench.skip_in_library = sub.skip_in_library
  workbench.allow_upgrade = sub.allow_upgrade
  workbench.skip_watched_upgrade = sub.skip_watched_upgrade ?? true
  workbench.auto_organize = sub.auto_organize
  lastSearchedQuery.value = sub.query || ''
  saveForm.name = sub.name
  saveForm.delivery_target = sub.delivery_target === 'cms' ? 'cms' : '115'
  saveForm.interval_minutes = sub.interval_minutes || 60
  showSaveDrawer.value = false
  pushToast(`已载入「${sub.name}」到搜索调试台，修改后可保存更新`, 'info')
  await runSearch()
}

function cancelEditSub() {
  editingSubId.value = ''
  showSaveDrawer.value = false
}

async function toggleSubEnabled(sub: RSSSubscription) {
  busyId.value = sub.id
  try {
    const res = await rssApi.updateSubscription(sub.id, { enabled: !sub.enabled })
    Object.assign(sub, res.item)
    pushToast(sub.enabled ? '已恢复定时追更' : '已暂停该 RSS 订阅', 'ok')
  } catch (err) {
    reportError(err, '切换状态失败')
  } finally {
    busyId.value = ''
  }
}

async function changeSubInterval(sub: RSSSubscription, minutes: number) {
  busyId.value = sub.id
  try {
    const res = await rssApi.updateSubscription(sub.id, { interval_minutes: minutes })
    Object.assign(sub, res.item)
    pushToast('已更新巡检周期', 'ok')
  } catch (err) {
    reportError(err, '更新巡检周期失败')
  } finally {
    busyId.value = ''
  }
}

async function checkOneSub(sub: RSSSubscription) {
  busyId.value = sub.id
  try {
    const res = await rssApi.checkSubscription(sub.id)
    if (res.error) {
      pushToast(`巡检失败：${res.error}`, 'danger')
    } else if (res.submitted > 0) {
      pushToast(`发现 ${res.submitted} 个新资源已提交入库`, 'ok')
    } else {
      pushToast(`「${sub.name}」暂无新增资源`, 'info')
    }
    const listRes = await rssApi.listSubscriptions()
    subscriptions.value = listRes.items || []
    if (detailSubId.value === sub.id) {
      await loadSubHistory(sub.id)
    }
  } catch (err) {
    reportError(err, '巡检订阅失败')
  } finally {
    busyId.value = ''
  }
}

async function backfillSub(sub: RSSSubscription) {
  busyId.value = sub.id
  try {
    const res = await rssApi.backfillSubscription(sub.id)
    if (res.error) {
      pushToast(`补齐缺失失败：${res.error}`, 'danger')
    } else if (res.submitted > 0) {
      pushToast(`已提交 ${res.submitted} 集缺失资源进行入库（完成后自动刮削整理）`, 'ok')
    } else if (res.failed > 0) {
      pushToast(`当前 ${res.failed} 条缺失集链接均已失效并排除，将自动等待新源`, 'warn')
    } else {
      pushToast(`「${sub.name}」暂未检索到可补齐的新可用链接`, 'info')
    }
    const listRes = await rssApi.listSubscriptions()
    subscriptions.value = listRes.items || []
    if (detailSubId.value === sub.id) {
      await loadSubHistory(sub.id)
    }
  } catch (err) {
    reportError(err, '补齐缺失集失败')
  } finally {
    busyId.value = ''
  }
}

async function checkAllSubs() {
  checkingAll.value = true
  try {
    const res = await rssApi.checkAllSubscriptions()
    pushToast(
      `全部巡检完成：已查 ${res.checked} 项，命中 ${res.updated} 项，提交离线 ${res.submitted} 条`,
      res.failed > 0 ? 'warn' : 'ok',
    )
    const listRes = await rssApi.listSubscriptions()
    subscriptions.value = listRes.items || []
  } catch (err) {
    reportError(err, '批量巡检失败')
  } finally {
    checkingAll.value = false
  }
}

async function triggerSyncOffline() {
  syncingOffline.value = true
  try {
    const res = await rssApi.syncOffline()
    pushToast(
      `离线同步完成：检查 ${res.checked} 条，触发自动整理 ${res.queued_jobs} 条，已完成整理 ${res.organized} 条`,
      res.failed > 0 ? 'warn' : 'ok',
    )
    const listRes = await rssApi.listSubscriptions()
    subscriptions.value = listRes.items || []
    const activeId = detailSubId.value
    if (activeId) {
      await loadSubHistory(activeId)
    }
  } catch (err) {
    reportError(err, '同步离线状态失败')
  } finally {
    syncingOffline.value = false
  }
}

async function removeSub(sub: RSSSubscription) {
  if (!window.confirm(`确认删除 RSS 追更订阅「${sub.name}」？已离线的云端文件不受影响。`)) return
  busyId.value = sub.id
  try {
    await rssApi.deleteSubscription(sub.id)
    subscriptions.value = subscriptions.value.filter(i => i.id !== sub.id)
    if (detailSubId.value === sub.id) detailSubId.value = ''
    if (editingSubId.value === sub.id) editingSubId.value = ''
    pushToast('已删除 RSS 追更订阅', 'ok')
  } catch (err) {
    reportError(err, '删除订阅失败')
  } finally {
    busyId.value = ''
  }
}

async function loadSubHistory(subID: string) {
  historyLoading.value = true
  try {
    const res = await rssApi.listItems(subID, 200)
    historyItems.value = res.items || []
  } catch (err) {
    reportError(err, '读取订阅历史记录失败')
  } finally {
    historyLoading.value = false
  }
}

function itemBadge(status: RSSItemRecord['status']): { status: string; label: string } {
  switch (status) {
    case 'organized':
      return { status: 'completed', label: '已整理入库' }
    case 'organizing':
      return { status: 'running', label: '整理中' }
    case 'downloading':
    case 'queued':
      return { status: 'running', label: '115 离线中' }
    case 'completed':
      return { status: 'info', label: '已离线' }
    case 'failed':
      return { status: 'failed', label: '失败' }
    default:
      return { status: 'neutral', label: '跳过历史' }
  }
}

function formatEpisode(season?: number, ep?: number, epEnd?: number): string {
  if (!ep) return ''
  const s = `S${String(season || 1).padStart(2, '0')}`
  const e1 = `E${String(ep).padStart(2, '0')}`
  if (epEnd && epEnd > ep) return `${s}${e1}-E${String(epEnd).padStart(2, '0')}`
  return `${s}${e1}`
}

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
  void loadInitial()
})
</script>

<template>
  <div class="rss-stack">
    <!-- Top Mode Switcher: My Subscriptions | TMDB/Douban Discover & Subscribe | Manual Resource Search -->
    <div class="rss-mode-bar">
      <div class="mode-seg" role="tablist">
        <button
          type="button"
          role="tab"
          class="mode-seg-btn"
          :class="{ active: panelMode === 'subs' }"
          @click="panelMode = 'subs'"
        >
          <Rss :size="14" />
          <span>我的订阅</span>
          <span v-if="subscribingSubs.length + incompleteSubs.length > 0" class="mode-badge num">
            {{ subscribingSubs.length + incompleteSubs.length }}
          </span>
        </button>
        <button
          type="button"
          role="tab"
          class="mode-seg-btn"
          :class="{ active: panelMode === 'discover' }"
          @click="panelMode = 'discover'"
        >
          <Compass :size="14" />
          <span>发现 / 新增追更</span>
        </button>
        <button
          type="button"
          role="tab"
          class="mode-seg-btn"
          :class="{ active: panelMode === 'search' }"
          @click="panelMode = 'search'"
        >
          <Search :size="14" />
          <span>{{ editingSubId ? '调试订阅规则' : '资源直搜' }}</span>
        </button>
      </div>
      <div class="page-actions">
        <template v-if="panelMode === 'subs'">
          <div class="view-seg" role="tablist" aria-label="视图切换">
            <button
              type="button"
              class="view-seg-btn"
              :class="{ active: subViewMode === 'grid' }"
              title="海报卡片墙"
              @click="subViewMode = 'grid'"
            >
              <LayoutGrid :size="13" /> 海报墙
            </button>
            <button
              type="button"
              class="view-seg-btn"
              :class="{ active: subViewMode === 'list' }"
              title="紧凑列表"
              @click="subViewMode = 'list'"
            >
              <List :size="13" /> 列表
            </button>
          </div>
          <button type="button" class="btn btn-sm" :disabled="!canWrite || syncingOffline" @click="triggerSyncOffline">
            <CloudDownload :size="13" :class="{ spin: syncingOffline }" />
            {{ syncingOffline ? '同步中…' : '同步离线' }}
          </button>
          <button
            type="button"
            class="btn btn-sm"
            :disabled="!canWrite || checkingAll || !(subscribingSubs.length + incompleteSubs.length)"
            @click="checkAllSubs"
          >
            <RefreshCw :size="13" :class="{ spin: checkingAll }" />
            {{ checkingAll ? '巡检中…' : '巡检全部' }}
          </button>
          <button type="button" class="btn btn-primary btn-sm" @click="panelMode = 'discover'">
            <Plus :size="13" /> 新增追更
          </button>
        </template>
        <template v-else>
          <button v-if="subscriptions.length" type="button" class="btn btn-sm" @click="panelMode = 'subs'">
            返回我的订阅 ({{ subscriptions.length }})
          </button>
        </template>
      </div>
    </div>

    <!-- TMDB + Douban Discovery & Media-First Subscribe Wall -->
    <section v-if="panelMode === 'discover'" class="card discover-panel">
      <div class="discover-head">
        <div>
          <span class="page-kicker">TMDB &amp; DOUBAN DISCOVERY</span>
          <h2 class="card-title">搜作品详情 · 一键订阅并后台自动搜源</h2>
          <p class="card-desc">
            先从 TMDB 或豆瓣选定作品、季号与画质，一键加入追更后由后台自动去 PanSou / TG / BT 搜源、验活 115 分享并补齐入库；未开播新剧也可提前订阅等更新。
          </p>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-sm" @click="panelMode = 'search'">
            <Search :size="13" /> 手动搜资源 / 配置源
          </button>
        </div>
      </div>

      <form class="discover-search-bar" @submit.prevent="runDiscoverSearch">
        <div class="search-input-wrap">
          <Search :size="16" class="search-icon" />
          <input
            v-model="discoverQuery"
            class="input search-input"
            placeholder="输入剧名/电影名搜 TMDB · 豆瓣，或粘贴豆瓣链接（如 https://movie.douban.com/subject/...）"
          />
        </div>
        <div class="view-seg" role="tablist" aria-label="类型过滤">
          <button type="button" class="view-seg-btn" :class="{ active: discoverKind === '' }" @click="discoverKind = ''; runDiscoverSearch()">全部</button>
          <button type="button" class="view-seg-btn" :class="{ active: discoverKind === 'tv' }" @click="discoverKind = 'tv'; runDiscoverSearch()">剧集</button>
          <button type="button" class="view-seg-btn" :class="{ active: discoverKind === 'movie' }" @click="discoverKind = 'movie'; runDiscoverSearch()">电影</button>
        </div>
        <button type="submit" class="btn btn-primary" :disabled="discoverLoading">
          <RefreshCw v-if="discoverLoading" :size="14" class="spin" />
          <Search v-else :size="14" />
          {{ discoverLoading ? '检索中…' : '查找作品' }}
        </button>
        <button v-if="discoverQuery" type="button" class="btn btn-sm" @click="clearDiscoverSearch">
          <X :size="13" /> 返回榜单
        </button>
      </form>

      <!-- Curated Hot / Trending Categories when browsing without search query -->
      <div v-if="!discoverQuery.trim()" class="discover-cats">
        <button
          v-for="cat in discoverCategories"
          :key="cat.id"
          type="button"
          class="filter-pill"
          :class="{ active: discoverSource === cat.id }"
          @click="selectDiscoverSource(cat.id)"
        >
          {{ cat.label }}
        </button>
      </div>

      <div v-if="discoverFallbackMsg" class="discover-fallback-note">{{ discoverFallbackMsg }}</div>

      <div v-if="discoverLoading && !discoverItems.length" class="empty-state" style="padding: 44px 16px">
        <RefreshCw :size="22" class="spin" />
        <strong>正在加载 TMDB / 豆瓣作品列表…</strong>
      </div>

      <div v-else-if="discoverItems.length" class="discover-body-stack">
        <div class="discover-grid">
          <article
            v-for="item in discoverItems"
            :key="discoverItemKey(item)"
            class="discover-card"
            @mouseenter="scheduleDiscoverPrefetch(item)"
            @mouseleave="cancelDiscoverPrefetch"
            @click="openDiscoverDetail(item)"
          >
            <div class="discover-poster-wrap">
              <img
                v-if="item.poster_url && !discoverBrokenPosters[discoverItemKey(item)]"
                :src="item.poster_url"
                :alt="item.title"
                class="poster-img"
                loading="lazy"
                @error="discoverBrokenPosters[discoverItemKey(item)] = true"
              />
              <div v-else class="poster-fallback" :style="{ background: posterFallbackBg(discoverItemKey(item)) }">
                <span>{{ (item.title || '?').slice(0, 2) }}</span>
              </div>

              <span class="discover-kind-tag">
                {{ item.kind === 'tv' ? '剧集' : '电影' }}<template v-if="item.source === 'douban' && !item.tmdb_id"> · 豆瓣</template>
              </span>

              <span v-if="item.rating || item.douban_rating" class="discover-rating mono">
                <Star :size="10" /> {{ (item.douban_rating || item.rating || 0).toFixed(1) }}
              </span>

              <span
                v-if="item.subscribed"
                class="discover-sub-badge"
                :class="item.subscription_lifecycle === 'completed' ? 'done' : item.subscription_lifecycle === 'incomplete' ? 'warn' : 'ok'"
              >
                {{ item.subscription_lifecycle === 'completed' ? '已完成' : item.subscription_lifecycle === 'incomplete' ? '未完成' : '已订阅' }}
              </span>
              <span v-else-if="item.library_in_lib" class="discover-sub-badge lib">
                {{ item.kind === 'movie' ? '库中已有' : `库内 ${item.library_episodes} 集` }}
              </span>
            </div>

            <div class="discover-info">
              <strong class="discover-title" :title="item.title">{{ item.title }}</strong>
              <div class="discover-sub">
                <span v-if="item.year" class="mono">{{ item.year }}</span>
                <span v-if="item.episodes_info">{{ item.episodes_info }}</span>
                <span v-else-if="item.original_title && item.original_title !== item.title" class="discover-orig-clip">
                  {{ item.original_title }}
                </span>
              </div>
            </div>
          </article>
        </div>

        <div class="discover-more-bar">
          <span class="muted-hint">已展示 {{ discoverItems.length }} 部作品</span>
          <button
            v-if="discoverHasMore"
            type="button"
            class="btn btn-sm discover-more-btn"
            :disabled="discoverLoadingMore"
            @click="loadMoreDiscover"
          >
            <RefreshCw v-if="discoverLoadingMore" :size="13" class="spin" />
            <Plus v-else :size="13" />
            {{ discoverLoadingMore ? '加载中…' : '加载更多（+24）' }}
          </button>
          <span v-else class="muted-hint">已到底部</span>
        </div>
      </div>

      <div v-else-if="!discoverLoading" class="empty-state" style="padding: 40px 16px">
        <Compass :size="24" />
        <strong>未找到匹配的作品</strong>
        <span>可尝试更换关键词、粘贴豆瓣详情页链接，或直接切到「资源直搜」按原始关键字搜索。</span>
        <button type="button" class="btn btn-sm" style="margin-top: 8px" @click="panelMode = 'search'">
          <Search :size="13" /> 去资源直搜
        </button>
      </div>
    </section>

    <!-- Aggregated Search & Real-time Filter Workbench -->
    <section v-if="panelMode === 'search'" class="card rss-workbench">
      <div class="card-header">
        <div>
          <span class="page-kicker">RSS MAGNET AGGREGATOR &amp; AUTO-OFFLINE</span>
          <h2 class="card-title">
            {{ editingSubId ? '正在调试已保存的 RSS 订阅规则' : '关键字聚合搜索 · 一键过滤并追更' }}
          </h2>
          <p class="card-desc">
            输入剧名/番名实时聚合多源 BT 磁力，所见即所得筛选画质、压制组与本地库已有集数，一键保存为 115 自动离线追更并在完成后自动刮削入库。
          </p>
        </div>
        <div class="page-actions">
          <button v-if="editingSubId" type="button" class="btn btn-sm" @click="cancelEditSub">
            <X :size="13" /> 退出编辑
          </button>
          <button type="button" class="btn btn-sm" @click="showExtConfig = !showExtConfig">
            <Settings2 :size="13" /> {{ showExtConfig ? '收起 PanSou / TG / CMS 配置' : 'PanSou / TG / CMS 配置' }}
          </button>
          <button type="button" class="btn btn-sm" @click="workbench.show_custom = !workbench.show_custom">
            <Link2 :size="13" /> {{ workbench.show_custom ? '收起自定义 RSS' : '自定义 RSS 链接' }}
          </button>
        </div>
      </div>

      <!-- Collapsible External Sources Config (PanSou + Public TG Channels + Ad Blocker) -->
      <div v-if="showExtConfig" class="ext-config-panel">
        <div class="ext-config-head">
          <strong>PanSou 盘搜 &amp; TG 公开频道配置（内置互推/机场/成人广告自动过滤）</strong>
          <span v-if="panSouHealth" class="chip" :class="panSouHealth.ok ? 'ok-chip' : 'warn-chip'">
            {{ panSouHealth.ok ? `已连通 · ${panSouHealth.channels_count} 频道 + ${panSouHealth.plugin_count} 插件` : `连接异常：${panSouHealth.error}` }}
          </span>
        </div>
        <div class="form-grid">
          <label class="field">
            <span class="field-label">PanSou 服务地址（115 分享秒转存 + 磁力双通道）</span>
            <div class="input-group">
              <input v-model="extForm.pansou_url" class="input mono" placeholder="http://192.168.31.142:7124" :disabled="!canWrite" />
              <button type="button" class="btn btn-sm" :disabled="panSouChecking" @click="testPanSouConn">
                <RefreshCw v-if="panSouChecking" :size="13" class="spin" />
                {{ panSouChecking ? '测试中…' : '测试连通' }}
              </button>
            </div>
          </label>
          <label class="field">
            <span class="field-label">
              PanSou 鉴权 Token（未开启鉴权可留空）
              <span v-if="extSavedTokens.pansou" class="chip accent" style="margin-left: 6px">已保存</span>
            </span>
            <input
              v-model="extForm.pansou_token"
              type="password"
              class="input mono"
              :placeholder="extSavedTokens.pansou ? '留空保持已保存 Token' : '可选 Bearer Token'"
              :disabled="!canWrite"
            />
          </label>
          <label class="field">
            <span class="field-label">直连公开 TG 频道（逗号分隔，自动跟进 Lsp115 的 telegra.ph）</span>
            <input v-model="extForm.tg_channels_text" class="input mono" placeholder="QukanMovie, Lsp115" :disabled="!canWrite" />
          </label>
          <label class="field">
            <span class="field-label">额外广告屏蔽词（选填，逗号分隔）</span>
            <input v-model="extForm.ad_block_text" class="input" placeholder="已内置过滤互推/机场/@kuai/成人推广" :disabled="!canWrite" />
          </label>
        </div>

        <div class="cms-push-divider">
          <div class="ext-config-head" style="margin-bottom: 8px">
            <strong>Cloud Media Sync (CMS) 一键转存目标（独立 115 账号直连）</strong>
            <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
              <div class="view-seg">
                <button
                  type="button"
                  class="view-seg-btn"
                  :class="{ active: extForm.cms_mode === 'wecom_forward' }"
                  @click="extForm.cms_mode = 'wecom_forward'"
                >
                  企微加密转发（兼容 V2）
                </button>
                <button
                  type="button"
                  class="view-seg-btn"
                  :class="{ active: extForm.cms_mode === 'open_api' }"
                  @click="extForm.cms_mode = 'open_api'"
                >
                  CMS Open API
                </button>
              </div>
              <button type="button" class="btn btn-sm" :disabled="cmsChecking" @click="testCMSConn">
                <RefreshCw v-if="cmsChecking" :size="13" class="spin" />
                {{ cmsChecking ? '测试中…' : '测试连通' }}
              </button>
              <span v-if="cmsHealth" class="chip" :class="cmsHealth.ok ? 'ok-chip' : 'warn-chip'">
                {{ cmsHealth.ok ? cmsHealth.message : `连接异常：${cmsHealth.error}` }}
              </span>
            </div>
          </div>

          <div v-if="extForm.cms_mode === 'wecom_forward'" class="form-grid">
            <label class="field">
              <span class="field-label">CMS 企微转发地址（FORWARD_URL，如 http://cms:9527/api/wx/message?source=wx）</span>
              <input v-model="extForm.cms_forward_url" class="input mono" placeholder="http://qise.vip:9527/api/wx/message?source=wx" :disabled="!canWrite" />
            </label>
            <label class="field">
              <span class="field-label">CMS 企业微信 CorpID（WECOM_CORP_ID）</span>
              <input v-model="extForm.cms_wecom_corp_id" class="input mono" placeholder="wwxxxxxxxxxxxxxxxx" :disabled="!canWrite" />
            </label>
            <label class="field">
              <span class="field-label">
                CMS 企微签名 Token（WECOM_TOKEN）
                <span v-if="extSavedTokens.cmsWeComToken" class="chip accent" style="margin-left: 6px">已保存</span>
              </span>
              <input
                v-model="extForm.cms_wecom_token"
                type="password"
                class="input mono"
                :placeholder="extSavedTokens.cmsWeComToken ? '留空保持已保存 Token' : 'CMS 企微回调 Token'"
                :disabled="!canWrite"
              />
            </label>
            <label class="field">
              <span class="field-label">
                CMS 企微 EncodingAESKey（43 位密钥）
                <span v-if="extSavedTokens.cmsWeComAESKey" class="chip accent" style="margin-left: 6px">已保存</span>
              </span>
              <input
                v-model="extForm.cms_wecom_aes_key"
                type="password"
                class="input mono"
                :placeholder="extSavedTokens.cmsWeComAESKey ? '留空保持已保存密钥' : '43 位 EncodingAESKey'"
                :disabled="!canWrite"
              />
            </label>
          </div>

          <div v-else class="form-grid">
            <label class="field">
              <span class="field-label">CMS 服务地址（调用 /api/cloud/add_share_down_by_token，支持 115 分享与磁力）</span>
              <input v-model="extForm.cms_url" class="input mono" placeholder="http://192.168.31.xxx:9527" :disabled="!canWrite" />
            </label>
            <label class="field">
              <span class="field-label">
                CMS_API_TOKEN（CMS 启动环境变量，默认 cloud_media_sync）
                <span v-if="extSavedTokens.cms" class="chip accent" style="margin-left: 6px">已保存</span>
              </span>
              <input
                v-model="extForm.cms_token"
                type="password"
                class="input mono"
                :placeholder="extSavedTokens.cms ? '留空保持已保存 Token' : 'cloud_media_sync'"
                :disabled="!canWrite"
              />
            </label>
          </div>
        </div>

        <div class="toolbar" style="margin-top: 10px">
          <div style="display: flex; align-items: center; gap: 14px; flex-wrap: wrap">
            <label class="check-inline">
              <input v-model="extForm.pansou_enabled" type="checkbox" :disabled="!canWrite" />
              启用 PanSou 盘搜通道
            </label>
            <label class="check-inline">
              <input v-model="extForm.cms_enabled" type="checkbox" :disabled="!canWrite" />
              启用「一键转存到 CMS」按钮
            </label>
          </div>
          <button type="button" class="btn btn-primary btn-sm" :disabled="!canWrite || extSaving" @click="saveExternalConfig">
            <Check :size="13" /> {{ extSaving ? '保存中…' : '保存全部外部配置' }}
          </button>
        </div>
      </div>

      <!-- Search Bar -->
      <form class="search-bar" @submit.prevent="runSearch">
        <div class="search-input-wrap">
          <Search :size="16" class="search-icon" />
          <input
            v-model="workbench.query"
            class="input search-input"
            placeholder="输入剧名 / 国漫 / 番名关键字，例如：沧元图、凡人修仙传、仙逆…"
          />
        </div>
        <button type="submit" class="btn btn-primary" :disabled="searching">
          <RefreshCw v-if="searching" :size="14" class="spin" />
          <Search v-else :size="14" />
          {{ searching ? '多源聚合中…' : '聚合搜索' }}
        </button>
      </form>

      <!-- Source Selector Pills -->
      <div class="pill-row">
        <span class="row-label">检索源</span>
        <div class="pill-group">
          <button
            v-for="src in builtinSources"
            :key="src.id"
            type="button"
            class="filter-pill"
            :class="{ active: workbench.sources.includes(src.id) }"
            :title="src.description"
            @click="toggleSource(src.id)"
          >
            {{ src.name }}
          </button>
        </div>
      </div>

      <!-- Optional Custom RSS URL -->
      <div v-if="workbench.show_custom" class="custom-rss-row">
        <label class="field full">
          <span class="field-label">自定义 RSS / Atom 地址（支持自建 RSSHub 或任意磁力/种子 RSS）</span>
          <input
            v-model="workbench.custom_url"
            class="input mono"
            placeholder="https://example.com/rss.xml"
          />
        </label>
      </div>

      <!-- TMDB Binding Bar (Direction 2: Library Episode Awareness) -->
      <div class="tmdb-bar">
        <div class="tmdb-left">
          <span class="row-label">TMDB 库去重</span>
          <template v-if="workbench.tmdb_id > 0">
            <span class="chip accent">
              <Tv v-if="workbench.tmdb_kind === 'tv'" :size="12" />
              <Film v-else :size="12" />
              {{ workbench.tmdb_title || `TMDB #${workbench.tmdb_id}` }}
              <span class="mono">({{ workbench.tmdb_kind }}:{{ workbench.tmdb_id }})</span>
            </span>
            <label v-if="workbench.tmdb_kind === 'tv'" class="inline-mini">
              <span>只抓源季</span>
              <input
                v-model.number="workbench.source_season"
                type="number"
                min="0"
                max="50"
                class="input mini-num mono"
                title="只抓取 RSS 标题中标明的第几季（如第3季填 3，0 表示不限）"
                @change="searchResult && runSearch()"
              />
            </label>
            <label v-if="workbench.tmdb_kind === 'tv'" class="inline-mini">
              <span>映射TMDB季</span>
              <input
                v-model.number="workbench.season"
                type="number"
                min="0"
                max="50"
                class="input mini-num mono"
                title="强制归入 TMDB 的第几季（如 TMDB 合并为第1季就填 1，0 表示沿用源季号）"
                @change="searchResult && runSearch()"
              />
            </label>
            <label v-if="workbench.tmdb_kind === 'tv'" class="inline-mini">
              <span>集数偏移</span>
              <input
                v-model.number="workbench.episode_offset"
                type="number"
                min="-500"
                max="2000"
                class="input mini-num mono"
                title="将源集号加上偏移量以对齐 TMDB 连续集号（例如 37+69=106）"
                @change="searchResult && runSearch()"
              />
            </label>
            <button type="button" class="btn btn-sm" :disabled="tmdbLookupBusy" @click="lookupTMDB">
              换一个
            </button>
            <button type="button" class="btn btn-sm btn-icon" title="解除 TMDB 绑定" @click="clearTMDB">
              <X :size="13" />
            </button>
          </template>
          <template v-else>
            <select v-model="workbench.tmdb_kind" class="select mini-select">
              <option value="">自动识别</option>
              <option value="tv">剧集 / 动漫</option>
              <option value="movie">电影</option>
            </select>
            <button type="button" class="btn btn-sm" :disabled="tmdbLookupBusy" @click="lookupTMDB">
              <Sparkles :size="13" /> {{ tmdbLookupBusy ? '匹配中…' : '手动选 TMDB' }}
            </button>
          </template>
        </div>

        <!-- Library Summary Digest if TMDB bound -->
        <div v-if="searchResult?.library_summary" class="lib-digest">
          <template v-if="searchResult.library_summary.tmdb_kind === 'movie'">
            <span class="chip" :class="searchResult.library_summary.has_movie ? 'ok-chip' : ''">
              {{
                searchResult.library_summary.has_movie
                  ? `本地库已有该电影${searchResult.library_summary.movie_best_quality ? ` · ${searchResult.library_summary.movie_best_quality}` : ''}`
                  : '本地库尚未收录该电影'
              }}
            </span>
          </template>
          <template v-else>
            <span class="chip">本地库已收 {{ searchResult.library_summary.total_episodes }} 集</span>
            <span
              v-for="sd in (searchResult.library_summary.seasons || []).slice(0, 4)"
              :key="sd.season"
              class="chip mono"
            >
              S{{ String(sd.season).padStart(2, '0') }}: {{ sd.count }}集 (至E{{ sd.max_episode }})
            </span>
          </template>
        </div>
      </div>

      <!-- Automatic TMDB Air-Date Alignment Banner -->
      <div v-if="searchResult?.auto_align?.length" class="auto-align-banner">
        <div class="align-copy">
          <Sparkles :size="14" style="color: #10b981; flex-shrink: 0" />
          <strong>已通过 TMDB 播出日期自动校准（无需手动算偏移）：</strong>
          <span v-for="m in searchResult.auto_align" :key="`${m.source_season}-${m.target_season}`" class="chip ok-chip mono">
            源S{{ String(m.source_season).padStart(2, '0') }} → TMDB S{{ String(m.target_season).padStart(2, '0') }} ({{ m.episode_offset >= 0 ? '+' : '' }}{{ m.episode_offset }}) · 命中 {{ m.matched_count }}/{{ m.total_dated }} 集
          </span>
          <span v-if="searchResult.auto_align[0]?.sample" class="mono" style="opacity: 0.85">
            例：{{ searchResult.auto_align[0].sample }}
          </span>
        </div>
        <small style="color: var(--text-muted)">
          保留「映射TMDB季 / 集数偏移」为 0 即可持续自动对齐（跨季也有效）；离线入库时 115 云端视频与本地 STRM 将同步规范命名。
        </small>
      </div>

      <!-- Fallback Manual Quick-Align Helper when TMDB air_dates are unavailable -->
      <div v-else-if="alignSuggestion && (alignSuggestion.mismatch || workbench.episode_offset !== 0 || workbench.season > 0)" class="align-bar">
        <div class="align-copy">
          <strong>TMDB 合并季一键对齐：</strong>
          <span>
            RSS 最新 <code class="mono">{{ alignSuggestion.rawLabel }}</code>，本地库最新
            <code class="mono">S{{ String(alignSuggestion.libSeason).padStart(2, '0') }}E{{ String(alignSuggestion.libMaxEp).padStart(2, '0') }}</code>
          </span>
        </div>
        <div class="align-actions">
          <button
            type="button"
            class="btn btn-sm"
            @click="applyAlign(alignSuggestion.libSeason, alignSuggestion.rawSeason, alignSuggestion.sameOffset)"
          >
            对齐为同集 ({{ alignSuggestion.rawLabel }} → S{{ String(alignSuggestion.libSeason).padStart(2, '0') }}E{{ String(alignSuggestion.libMaxEp).padStart(2, '0') }}, 偏移 {{ alignSuggestion.sameOffset >= 0 ? '+' : '' }}{{ alignSuggestion.sameOffset }})
          </button>
          <button
            type="button"
            class="btn btn-sm"
            @click="applyAlign(alignSuggestion.libSeason, alignSuggestion.rawSeason, alignSuggestion.nextOffset)"
          >
            对齐为下一集 (偏移 {{ alignSuggestion.nextOffset >= 0 ? '+' : '' }}{{ alignSuggestion.nextOffset }})
          </button>
        </div>
      </div>

      <!-- TMDB Candidates Picker -->
      <div v-if="showTmdbPicker && tmdbCandidates.length" class="tmdb-picker">
        <div class="tmdb-picker-head">
          <span>选择要绑定的 TMDB 作品（用于自动跳过库中已有集数 &amp; 离线后精准整理）</span>
          <button type="button" class="btn btn-sm btn-icon" @click="showTmdbPicker = false"><X :size="13" /></button>
        </div>
        <div class="tmdb-cand-grid">
          <button
            v-for="cand in tmdbCandidates"
            :key="`${cand.kind}-${cand.id}`"
            type="button"
            class="tmdb-cand"
            @click="bindTMDB(cand)"
          >
            <strong>{{ cand.title }}</strong>
            <small class="mono">{{ cand.kind === 'movie' ? '电影' : '剧集' }} · {{ cand.year || '—' }} · #{{ cand.id }}</small>
          </button>
        </div>
      </div>

      <!-- Real-time Filter Controls -->
      <div class="filter-panel">
        <div class="pill-row">
          <span class="row-label">通道</span>
          <div class="pill-group">
            <button
              type="button"
              class="filter-pill"
              :class="{ active: workbench.channel_filter === 'all' }"
              @click="workbench.channel_filter = 'all'"
            >
              全部通道
            </button>
            <button
              type="button"
              class="filter-pill"
              :class="{ active: workbench.channel_filter === 'share115' }"
              @click="workbench.channel_filter = 'share115'"
            >
              仅 115 秒转存
            </button>
            <button
              type="button"
              class="filter-pill"
              :class="{ active: workbench.channel_filter === 'magnet' }"
              @click="workbench.channel_filter = 'magnet'"
            >
              仅磁力离线
            </button>
          </div>
        </div>

        <div class="pill-row">
          <span class="row-label"><Filter :size="12" /> 清晰度</span>
          <div class="pill-group">
            <button
              v-for="opt in resolutionOptions"
              :key="opt.value"
              type="button"
              class="filter-pill"
              :class="{ active: workbench.min_resolution === opt.value }"
              @click="workbench.min_resolution = opt.value"
            >
              {{ opt.label }}
            </button>
          </div>

          <div class="toggle-group">
            <label class="check-inline">
              <input v-model="workbench.exclude_batch" type="checkbox" />
              排除合集/全集
            </label>
            <label class="check-inline">
              <input v-model="workbench.skip_in_library" type="checkbox" />
              跳过库中已有集
            </label>
            <label class="check-inline" title="按订阅独立决定洗版策略（默认不覆盖；开启后仅在画质严格更高时替换旧版）">
              <span style="white-space: nowrap">洗版策略</span>
              <select
                v-model="workbenchWashMode"
                class="select"
                style="height: 28px; padding: 0 24px 0 8px; font-size: 12px; width: auto"
                @change="searchResult && workbench.tmdb_id > 0 && runSearch()"
              >
                <option value="none">不洗版（默认）</option>
                <option value="unwatched">仅未看高画质洗版</option>
                <option value="always">始终高画质洗版</option>
              </select>
            </label>
          </div>
        </div>

        <!-- Extracted Release Groups -->
        <div v-if="searchResult?.groups?.length" class="pill-row">
          <span class="row-label">压制组</span>
          <div class="pill-group">
            <button
              v-for="g in searchResult.groups"
              :key="g.name"
              type="button"
              class="filter-pill"
              :class="{ active: workbench.groups.includes(g.name) }"
              @click="toggleGroup(g.name)"
            >
              {{ g.name }} <span class="pill-cnt">{{ g.count }}</span>
            </button>
            <button
              v-if="workbench.groups.length"
              type="button"
              class="filter-pill clear"
              @click="workbench.groups = []"
            >
              清空组筛选
            </button>
          </div>
        </div>

        <!-- Keyword Include / Exclude -->
        <div class="kw-grid">
          <label class="field">
            <span class="field-label">必须包含关键词（逗号分隔，支持 /正则/）</span>
            <input
              v-model="workbench.include_text"
              class="input"
              placeholder="例如：4K, HEVC 或 /10Bit|HDR/"
            />
          </label>
          <label class="field">
            <span class="field-label">排除关键词（命中任一即过滤，支持 /正则/）</span>
            <input
              v-model="workbench.exclude_text"
              class="input"
              placeholder="例如：720P, 繁中, BIG5"
            />
          </label>
        </div>
      </div>

      <!-- Source Status Strip -->
      <div v-if="searchResult" class="source-status-bar">
        <span
          v-for="sr in searchResult.source_results"
          :key="sr.id"
          class="src-badge"
          :class="sr.ok ? 'ok' : 'err'"
          :title="sr.error || `${sr.elapsed_ms} ms`"
        >
          {{ sr.name }}: {{ sr.ok ? `${sr.count} 条 (${sr.elapsed_ms}ms)` : `失败 (${sr.error})` }}
        </span>
      </div>

      <!-- Live Search Results Preview -->
      <div v-if="searchResult" class="results-wrap">
        <div class="results-toolbar">
          <div class="stats-pills">
            <span class="chip num">去重总计 {{ liveStats.total }}</span>
            <span class="chip accent num">命中规则 {{ liveStats.matched }}</span>
            <span class="chip ok-chip num">可离线新集 {{ liveStats.actionable }}</span>
            <span v-if="liveStats.inLib > 0" class="chip num">库中已有 {{ liveStats.inLib }}</span>
            <span v-if="liveStats.upgrade > 0" class="chip accent num">可洗版 {{ liveStats.upgrade }}</span>
            <span v-if="liveStats.seen > 0" class="chip num">已记录 {{ liveStats.seen }}</span>
          </div>

          <div class="page-actions">
            <div class="view-seg" role="tablist">
              <button
                type="button"
                class="view-seg-btn"
                :class="{ active: viewFilter === 'actionable' }"
                @click="viewFilter = 'actionable'"
              >
                仅看新集 ({{ liveStats.actionable }})
              </button>
              <button
                type="button"
                class="view-seg-btn"
                :class="{ active: viewFilter === 'matched' }"
                @click="viewFilter = 'matched'"
              >
                全部命中 ({{ liveStats.matched }})
              </button>
              <button
                type="button"
                class="view-seg-btn"
                :class="{ active: viewFilter === 'all' }"
                @click="viewFilter = 'all'"
              >
                全部含过滤 ({{ liveStats.total }})
              </button>
            </div>
            <label v-if="wecomApps.length > 1" class="inline-mini" title="选择点击「推企微」时默认推送到的企业微信应用">
              <span>推企微至</span>
              <select v-model="selectedWeComAppId" class="select mini-select">
                <option v-for="app in wecomApps" :key="app.id" :value="app.id">{{ app.name }}</option>
              </select>
            </label>
            <button
              v-if="share115Count > 0"
              type="button"
              class="btn btn-sm"
              title="批量检测搜索结果中的 115 分享链接是否已过期或取消，并自动排除失效链接"
              :disabled="checkingShares"
              @click="checkSharesValidity"
            >
              <ShieldCheck :size="13" />
              {{ checkingShares ? '检测中…' : `检测 115 链接 (${Math.min(share115Count, 30)})` }}
            </button>
            <button type="button" class="btn btn-sm" :disabled="!liveStats.actionable" @click="selectAllActionable">
              <Check :size="13" /> 全选新集 ({{ liveStats.actionable }})
            </button>
            <button type="button" class="btn btn-primary btn-sm" :disabled="!canWrite" @click="openSaveDrawer">
              <Plus :size="13" /> {{ editingSubId ? '更新此追更订阅' : '一键追更订阅' }}
            </button>
          </div>
        </div>

        <!-- Friendly catch-up guide when local library does not yet have this show -->
        <div v-if="isEmptyLibraryShow && visibleItems.length" class="new-show-guide">
          <Sparkles :size="14" style="color: var(--accent); flex-shrink: 0" />
          <span>
            <strong>媒体库暂未收录此剧：无需手动勾选！</strong>直接点右上角「<strong>一键追更订阅</strong>」并确认保存即可——系统会自动用合集包补齐早期缺失集（如 1-18）+ 单集补齐到最新集，遇到已过期/取消的 115 链接会自动排除并兜底切换至有效分享或磁力离线，今后持续按集号自动追新。
          </span>
        </div>

        <div v-if="visibleItems.length" class="result-list">
          <div
            v-for="item in visibleItems"
            :key="item.info_hash"
            class="result-row"
            :class="{
              dimmed: !item.matched || item.library_status === 'in_library' || item.library_status === 'seen_hash',
              selected: selectedSet.has(item.info_hash),
            }"
          >
            <input
              type="checkbox"
              class="row-check"
              :checked="selectedSet.has(item.info_hash)"
              :disabled="!canWrite"
              @change="toggleSelect(item.info_hash)"
            />
            <div class="result-main">
              <div class="result-title">{{ item.title }}</div>
              <div v-if="item.kind === 'share115' && item.share_url" class="result-share-line">
                <a
                  :href="item.share_url"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="share-link mono"
                  title="在新标签页打开 115 分享链接检查内容"
                >
                  <ExternalLink :size="11" />
                  <span>{{ item.share_url }}</span>
                </a>
                <span v-if="item.share_code" class="chip mono subtle-chip">提取码: {{ item.share_code }}</span>
                <span v-if="shareCheckMap[item.info_hash]?.alive === true" class="chip ok-chip">✓ 有效</span>
              </div>
              <div class="result-tags">
                <span v-if="item.kind === 'share115'" class="chip ok-chip">
                  <Zap :size="11" /> 115 秒转存
                </span>
                <span v-else-if="item.magnet?.toLowerCase().startsWith('ed2k://')" class="chip subtle-chip">电驴离线</span>
                <span v-else class="chip subtle-chip">磁力离线</span>
                <span v-if="item.parsed.mapped && item.parsed.raw_episode_label" class="chip accent mono" title="已自动映射为 TMDB 季集">
                  {{ item.parsed.raw_episode_label }} → {{ item.parsed.episode_label }}
                </span>
                <span v-else-if="item.parsed.episode_label" class="chip accent mono">{{ item.parsed.episode_label }}</span>
                <span v-if="item.parsed.quality_label" class="chip mono">{{ item.parsed.quality_label }}</span>
                <span v-if="item.parsed.group" class="chip">{{ item.parsed.group }}</span>
                <span v-if="item.parsed.is_season_pack" class="chip ok-chip">全季包</span>
                <span v-else-if="item.parsed.is_batch" class="chip warn-chip">合集</span>
                <span v-for="sn in item.source_names" :key="sn" class="chip subtle-chip">{{ sn }}</span>
                <span v-if="item.pub_date" class="pub-time">{{ formatDateTime(item.pub_date) }}</span>
              </div>
            </div>

            <div class="result-right">
              <span
                v-if="!item.matched"
                class="status-tag"
                :class="item.filter_reason?.startsWith('115 链接已失效') ? 'dead' : 'filtered'"
              >{{ item.filter_reason }}</span>
              <span v-else-if="item.library_status === 'upgrade'" class="status-tag upgrade">{{ item.library_note || '可洗版' }}</span>
              <span v-else-if="item.library_status === 'in_library'" class="status-tag inlib">{{ item.library_note || '库中已有' }}</span>
              <span v-else-if="item.library_status === 'seen_hash'" class="status-tag seen">{{ item.library_note || '已处理' }}</span>
              <span v-else class="status-tag ready" :title="item.library_note || ''">
                {{ item.library_note || (item.kind === 'share115' ? '新资源可秒存' : '新集可离线') }}
              </span>

              <button
                v-if="item.kind === 'share115' ? item.share_url : item.magnet"
                type="button"
                class="btn btn-sm"
                :title="item.kind === 'share115' ? '复制 115 分享链接（含提取码）' : item.magnet?.toLowerCase().startsWith('ed2k://') ? '复制电驴链接' : '复制磁力链接'"
                @click="copyResourceLink(item.info_hash, item.kind === 'share115' ? item.share_url! : item.magnet!, item.kind === 'share115' ? ' 115 分享链接' : item.magnet?.toLowerCase().startsWith('ed2k://') ? '电驴链接' : '磁力链接')"
              >
                <Check v-if="copiedKey === item.info_hash" :size="13" />
                <Copy v-else :size="13" />
                {{ copiedKey === item.info_hash ? '已复制' : item.kind === 'share115' ? '复制链接' : item.magnet?.toLowerCase().startsWith('ed2k://') ? '复制电驴' : '复制磁力' }}
              </button>

              <button
                v-if="wecomApps.length > 0 && itemResourceURL(item)"
                type="button"
                class="btn btn-sm"
                :title="`把该链接推送到企业微信（${wecomApps.find(a => a.id === selectedWeComAppId)?.name || wecomApps[0].name}）`"
                :disabled="!canWrite || pushingWeCom"
                @click="pushSelectedToWeCom(item)"
              >
                <Send :size="13" />
                推企微
              </button>

              <button
                v-if="cmsEnabledSaved && itemResourceURL(item)"
                type="button"
                class="btn btn-sm"
                title="直接调用 Cloud Media Sync Open API 提交转存"
                :disabled="!canWrite || pushingCMS"
                @click="pushSelectedToCMS(item)"
              >
                <Share2 :size="13" />
                转存 CMS
              </button>

              <button
                type="button"
                class="btn btn-sm"
                :class="item.kind === 'share115' ? 'btn-primary' : ''"
                :title="item.kind === 'share115' ? '立即 115 分享秒转存并刮削整理' : '立即提交此条到 115 离线下载'"
                :disabled="!canWrite || submittingOffline"
                @click="offlineSelected(item)"
              >
                <Zap v-if="item.kind === 'share115'" :size="13" />
                <CloudDownload v-else :size="13" />
                {{ item.kind === 'share115' ? '秒转存' : '离线' }}
              </button>
            </div>
          </div>
        </div>
        <div v-else-if="viewFilter === 'actionable' && liveStats.matched > 0" class="up-to-date-card">
          <div class="utd-icon"><Check :size="22" /></div>
          <div class="utd-body">
            <strong>
              <template v-if="upToDateInfo && upToDateInfo.isMovie">
                本地库已收录该电影{{ upToDateInfo.bestQuality ? `（当前最高：${upToDateInfo.bestQuality}）` : '' }}，暂无更高画质资源
              </template>
              <template v-else-if="upToDateInfo && !upToDateInfo.isMovie">
                暂无最新集 · 本地库已追平至 {{ upToDateInfo.curLabel }}（等待 {{ upToDateInfo.nextLabel }}）
              </template>
              <template v-else>
                暂无待离线新资源（命中规则的 {{ liveStats.matched }} 条均已入库或已记录）
              </template>
            </strong>
            <p>
              <template v-if="upToDateInfo && upToDateInfo.isMovie">
                已自动隐藏 {{ liveStats.matched }} 条已入库/同画质磁力；如需追踪更高画质洗版（如 4K / DV / 60fps），可勾选上方「允许高画质洗版」。
              </template>
              <template v-else-if="upToDateInfo && !upToDateInfo.isMovie">
                本地库已收录第 {{ upToDateInfo.seasonNum }} 季共 {{ upToDateInfo.haveCount }} 集；
                <template v-if="upToDateInfo.latestRSSLabel">当前 RSS 最新为 <code class="mono">{{ upToDateInfo.latestRSSLabel }}</code>，</template>
                已自动隐藏 {{ liveStats.matched }} 条已入库/历史旧集。
              </template>
              <template v-else>
                后续 RSS 放出新资源时，定时追更会自动离线并整理入库。
              </template>
            </p>
          </div>
          <div class="utd-actions">
            <button type="button" class="btn btn-primary btn-sm" :disabled="!canWrite" @click="openSaveDrawer">
              <Plus :size="13" />
              {{
                upToDateInfo && !upToDateInfo.isMovie
                  ? `保存追更（出 ${upToDateInfo.nextLabel} 自动离线）`
                  : '一键保存为定时追更'
              }}
            </button>
            <button type="button" class="btn btn-sm" @click="viewFilter = 'matched'">
              查看已匹配的 {{ liveStats.matched }} 条
            </button>
          </div>
        </div>
        <div v-else class="empty-state" style="padding: 24px">
          <strong>当前过滤条件下暂无命中条目</strong>
          <span>可以放宽画质/压制组条件，或切换到「全部含过滤」查看被过滤原因。</span>
        </div>

        <!-- Sticky Action Bar -->
        <div class="action-bar">
          <div class="action-left">
            <span v-if="selectedHashes.length">
              已勾选 <strong>{{ selectedHashes.length }}</strong> 条磁力
              <button type="button" class="link-btn" @click="clearSelection">清空</button>
            </span>
            <span v-else class="muted-hint">确认上方过滤规则准确后，可直接一键保存为后台定时追更</span>
          </div>
          <div class="page-actions">
            <button
              v-if="wecomApps.length > 0"
              type="button"
              class="btn"
              :disabled="!canWrite || !selectedHashes.length || pushingWeCom"
              @click="pushSelectedToWeCom()"
            >
              <Send :size="14" />
              {{ pushingWeCom ? '推送中…' : `推送所选到企微 (${selectedHashes.length})` }}
            </button>
            <button
              v-if="cmsEnabledSaved"
              type="button"
              class="btn"
              :disabled="!canWrite || !selectedHashes.length || pushingCMS"
              @click="pushSelectedToCMS()"
            >
              <Share2 :size="14" />
              {{ pushingCMS ? '提交 CMS 中…' : `转存所选到 CMS (${selectedHashes.length})` }}
            </button>
            <button
              type="button"
              class="btn"
              :disabled="!canWrite || !selectedHashes.length || submittingOffline"
              @click="offlineSelected()"
            >
              <CloudDownload :size="14" />
              {{ submittingOffline ? '提交入库中…' : `立即入库所选 (${selectedHashes.length})` }}
            </button>
            <button
              type="button"
              class="btn btn-primary"
              :disabled="!canWrite"
              @click="openSaveDrawer"
            >
              <Plus :size="14" />
              {{ editingSubId ? '保存更新订阅规则' : '一键保存为定时追更订阅' }}
            </button>
          </div>
        </div>
      </div>

      <!-- Inline Save Subscription Drawer -->
      <div v-if="showSaveDrawer" ref="saveDrawerRef" class="save-drawer">
        <div class="save-drawer-head">
          <strong>{{ editingSubId ? '更新聚合追更订阅规则' : '保存当前剧名与过滤规则为定时追更（自动按集号去重，换分享码也能追）' }}</strong>
          <button type="button" class="btn btn-sm btn-icon" @click="showSaveDrawer = false"><X :size="13" /></button>
        </div>

        <div class="form-grid">
          <label class="field">
            <span class="field-label">订阅名称</span>
            <input v-model="saveForm.name" class="input" placeholder="例如：小城良方 · 4K" />
          </label>
          <label class="field">
            <span class="field-label">后台巡检周期</span>
            <select v-model.number="saveForm.interval_minutes" class="select">
              <option v-for="p in intervalPresets" :key="p.value" :value="p.value">{{ p.label }}</option>
            </select>
          </label>
          <label v-if="cmsEnabledSaved || saveForm.delivery_target === 'cms'" class="field full">
            <span class="field-label">追更自动入库目标</span>
            <div class="seed-modes">
              <label class="seed-opt" :class="{ active: saveForm.delivery_target === '115' }">
                <input v-model="saveForm.delivery_target" type="radio" value="115" />
                <span><strong>115-direct 入库</strong><small>自动 115 秒转存 / 磁力离线，刮削重命名并生成 STRM</small></span>
              </label>
              <label class="seed-opt" :class="{ active: saveForm.delivery_target === 'cms' }">
                <input v-model="saveForm.delivery_target" type="radio" value="cms" />
                <span><strong>Cloud Media Sync (CMS) 自动转存</strong><small>发现新集自动加密推送至 CMS 独立 115 账号（按集号去重，不重复发）</small></span>
              </label>
            </div>
          </label>
          <label v-if="!editingSubId" class="field full">
            <span class="field-label">首次添加时对当前搜索结果的处理策略（后续新集会自动追更，且跨分享码按集号去重）</span>
            <div class="seed-modes">
              <label class="seed-opt" :class="{ active: saveForm.seed_mode === 'download_all' }">
                <input v-model="saveForm.seed_mode" type="radio" value="download_all" />
                <span>
                  <strong>全自动补齐全部缺失集（含自动补齐早期合集缺口）{{ isEmptyLibraryShow ? ' · 推荐' : '' }}</strong>
                  <small>无需手动勾选：自动用合集包补齐早期缺集（如 1-18）+ 单集补至最新并按集号去重，今后只追新单集</small>
                </span>
              </label>
              <label class="seed-opt" :class="{ active: saveForm.seed_mode === 'skip_existing' }">
                <input v-model="saveForm.seed_mode" type="radio" value="skip_existing" />
                <span>
                  <strong>仅追今后新集{{ !isEmptyLibraryShow ? ' · 推荐' : '' }}</strong>
                  <small>把当前列表已有集标记为已处理，仅当今后放出更新集号时触发</small>
                </span>
              </label>
              <label class="seed-opt" :class="{ active: saveForm.seed_mode === 'download_latest' }">
                <input v-model="saveForm.seed_mode" type="radio" value="download_latest" />
                <span><strong>仅补齐最新 1 集 + 追新</strong><small>立即提交最新 1 集，其余更早历史集号记为跳过</small></span>
              </label>
              <label
                v-if="selectedHashes.length > 0"
                class="seed-opt"
                :class="{ active: saveForm.seed_mode === 'selected' }"
              >
                <input v-model="saveForm.seed_mode" type="radio" value="selected" />
                <span><strong>仅补齐已勾选的 {{ selectedHashes.length }} 项 + 追新</strong><small>立即提交你勾选的合集/单集，未勾选的历史集记为跳过</small></span>
              </label>
            </div>
          </label>
        </div>

        <div class="toolbar" style="margin-top: 12px">
          <label v-if="saveForm.delivery_target !== 'cms'" class="check-inline">
            <input v-model="workbench.auto_organize" type="checkbox" />
            115 离线完成后自动刮削整理、同步规范重命名 115 云端原文件、生成 STRM 并刷新 Jellyfin
          </label>
          <span v-else class="muted-hint" style="font-size: 12px">
            新集将通过 V2 兼容企微加密转发自动投递到 Cloud Media Sync，后续由 CMS 完成转存与整理。
          </span>
          <div class="page-actions">
            <button type="button" class="btn btn-sm" @click="showSaveDrawer = false">取消</button>
            <button type="button" class="btn btn-primary" :disabled="!canWrite || savingSub" @click="saveSubscription">
              <RefreshCw v-if="savingSub" :size="14" class="spin" />
              <Check v-else :size="14" />
              {{ savingSub ? '保存中…' : editingSubId ? '确认更新订阅' : '确认保存追更订阅' }}
            </button>
          </div>
        </div>
      </div>
    </section>

    <!-- Saved RSS Subscriptions Dashboard (3 Clean Buckets: Subscribing / Incomplete / Completed) -->
    <section v-if="panelMode === 'subs'" class="card card-compact sub-dashboard">
      <div class="sub-tabs-header">
        <div class="sub-status-tabs" role="tablist">
          <button
            type="button"
            role="tab"
            class="sub-status-tab"
            :class="{ active: subStatusTab === 'subscribing' }"
            @click="subStatusTab = 'subscribing'"
          >
            <span>订阅中</span>
            <span class="tab-pill num">{{ subscribingSubs.length }}</span>
          </button>
          <button
            type="button"
            role="tab"
            class="sub-status-tab"
            :class="{ active: subStatusTab === 'incomplete', 'has-alert': incompleteSubs.length > 0 }"
            @click="subStatusTab = 'incomplete'"
          >
            <span>未完成订阅</span>
            <span class="tab-pill num" :class="{ warn: incompleteSubs.length > 0 }">{{ incompleteSubs.length }}</span>
          </button>
          <button
            type="button"
            role="tab"
            class="sub-status-tab"
            :class="{ active: subStatusTab === 'completed' }"
            @click="subStatusTab = 'completed'"
          >
            <span>已完成订阅</span>
            <span class="tab-pill num done">{{ completedSubs.length }}</span>
          </button>
        </div>
        <div v-if="subStatusTab === 'completed' && completedSubs.length > 0" class="page-actions">
          <button type="button" class="btn btn-danger btn-sm" :disabled="!canWrite" @click="clearAllCompleted">
            <Trash2 :size="13" /> 清空已完成 ({{ completedSubs.length }})
          </button>
        </div>
      </div>

      <!-- POSTER CARD WALL VIEW -->
      <div v-if="visibleTabSubs.length && subViewMode === 'grid'" class="poster-grid">
        <article
          v-for="sub in visibleTabSubs"
          :key="sub.id"
          class="poster-card"
          :class="{ paused: !sub.enabled && subLifecycle(sub) !== 'completed', selected: detailSubId === sub.id }"
          @click="openSubDetail(sub)"
        >
          <div class="poster-thumb-wrap">
            <img
              v-if="sub.progress?.poster_url && !brokenPosters[sub.id]"
              :src="sub.progress.poster_url"
              :alt="sub.name"
              class="poster-img"
              loading="lazy"
              @error="brokenPosters[sub.id] = true"
            />
            <div v-else class="poster-fallback" :style="{ background: posterFallbackBg(sub.id) }">
              <span>{{ (sub.name || '?').slice(0, 2) }}</span>
            </div>
            <span v-if="sub.min_resolution" class="poster-corner mono">
              {{ sub.min_resolution >= 2160 ? '4K' : `${sub.min_resolution}P` }}
            </span>
            <span v-if="sub.delivery_target === 'cms'" class="poster-corner-br">CMS</span>
          </div>

          <div class="poster-card-body">
            <div class="poster-card-top">
              <strong class="poster-card-title" :title="sub.name">{{ sub.name }}</strong>
              <span class="st-pill" :class="subStateChip(sub).cls">{{ subStateChip(sub).label }}</span>
            </div>

            <div class="poster-card-sub">{{ tmdbMetaLine(sub) }}</div>

            <!-- Stacked real-time progress bar against TMDB total episodes -->
            <div v-if="sub.progress && subProgressDenom(sub) > 0" class="poster-prog-wrap">
              <div class="progress-bar-track">
                <div
                  class="progress-seg seg-organized"
                  :style="{ width: progressPct(sub.progress.organized_episodes, subProgressDenom(sub)) }"
                />
                <div
                  class="progress-seg seg-organizing"
                  :style="{ width: progressPct(sub.progress.organizing_episodes, subProgressDenom(sub)) }"
                />
                <div
                  class="progress-seg seg-downloading"
                  :style="{ width: progressPct(sub.progress.downloading_episodes, subProgressDenom(sub)) }"
                />
              </div>
              <div class="poster-digest">
                <span v-if="sub.progress.missing_summary && subLifecycle(sub) === 'incomplete'" class="digest-missing" :title="sub.progress.missing_summary">
                  <strong>缺：</strong>{{ sub.progress.missing_summary }}
                </span>
                <span v-else-if="sub.progress.active_summary" class="digest-active">
                  {{ sub.progress.active_summary }}<template v-if="sub.progress.offline_total_speed"> · {{ formatSpeed(sub.progress.offline_total_speed) }}</template>
                </span>
                <span v-else-if="sub.progress.organized_summary" class="digest-ok" :title="sub.progress.organized_summary">
                  {{ sub.progress.organized_summary }}
                </span>
                <span v-else-if="sub.last_message" class="muted-hint">{{ sub.last_message }}</span>
              </div>
            </div>

            <div class="poster-card-actions" @click.stop>
              <button
                v-if="subLifecycle(sub) === 'incomplete' && (sub.progress?.missing_episodes || 0) > 0"
                type="button"
                class="btn btn-primary btn-sm"
                :disabled="!canWrite || busyId === sub.id"
                @click="backfillSub(sub)"
              >
                <CloudDownload :size="12" /> 补齐 ({{ sub.progress?.missing_episodes }})
              </button>
              <button
                v-else-if="subLifecycle(sub) !== 'completed'"
                type="button"
                class="btn btn-sm"
                :disabled="!canWrite || busyId === sub.id"
                @click="checkOneSub(sub)"
              >
                <RefreshCw :size="12" :class="{ spin: busyId === sub.id }" /> 巡检
              </button>
              <button
                v-if="(sub.progress?.organized_episodes || sub.organized_count || 0) > 0 && sub.delivery_target !== 'cms'"
                type="button"
                class="btn btn-sm"
                title="一键生成 115 分享链接"
                :disabled="!canWrite || busyId === sub.id"
                @click="openSubShare(sub)"
              >
                <Share2 :size="12" /> 分享
              </button>
              <button type="button" class="btn btn-ghost btn-sm" @click="openSubDetail(sub)">
                详情
              </button>
              <button
                v-if="subLifecycle(sub) === 'completed'"
                type="button"
                class="btn btn-danger btn-sm btn-icon"
                style="margin-left: auto"
                title="删除此已完成订阅"
                :disabled="!canWrite || busyId === sub.id"
                @click="removeSub(sub)"
              >
                <Trash2 :size="12" />
              </button>
            </div>
          </div>
        </article>
      </div>

      <!-- COMPACT LIST VIEW -->
      <div v-else-if="visibleTabSubs.length && subViewMode === 'list'" class="compact-sub-list">
        <div
          v-for="sub in visibleTabSubs"
          :key="sub.id"
          class="compact-sub-row"
          :class="{ selected: detailSubId === sub.id }"
          @click="openSubDetail(sub)"
        >
          <div class="mini-poster-wrap">
            <img
              v-if="sub.progress?.poster_url && !brokenPosters[sub.id]"
              :src="sub.progress.poster_url"
              :alt="sub.name"
              class="poster-img"
              loading="lazy"
              @error="brokenPosters[sub.id] = true"
            />
            <div v-else class="poster-fallback mini" :style="{ background: posterFallbackBg(sub.id) }">
              <span>{{ (sub.name || '?').slice(0, 1) }}</span>
            </div>
          </div>
          <div class="compact-sub-info">
            <div class="compact-sub-title">
              <strong>{{ sub.name }}</strong>
              <span class="st-pill" :class="subStateChip(sub).cls">{{ subStateChip(sub).label }}</span>
              <span v-if="sub.delivery_target === 'cms'" class="chip ok-chip">CMS</span>
              <span v-if="sub.min_resolution" class="chip mono">{{ sub.min_resolution >= 2160 ? '4K' : `${sub.min_resolution}P` }}</span>
            </div>
            <div class="compact-sub-meta">
              <span>{{ tmdbMetaLine(sub) }}</span>
              <span v-if="sub.progress?.missing_summary && subLifecycle(sub) === 'incomplete'" class="digest-missing">
                · 缺：{{ sub.progress.missing_summary }}
              </span>
            </div>
          </div>
          <div v-if="sub.progress && subProgressDenom(sub) > 0" class="compact-prog">
            <div class="progress-bar-track" style="width: 110px">
              <div class="progress-seg seg-organized" :style="{ width: progressPct(sub.progress.organized_episodes, subProgressDenom(sub)) }" />
              <div class="progress-seg seg-organizing" :style="{ width: progressPct(sub.progress.organizing_episodes, subProgressDenom(sub)) }" />
              <div class="progress-seg seg-downloading" :style="{ width: progressPct(sub.progress.downloading_episodes, subProgressDenom(sub)) }" />
            </div>
            <span class="mono muted-hint" style="font-size: 11px">{{ sub.progress.organized_episodes }}/{{ subProgressDenom(sub) }}</span>
          </div>
          <div class="page-actions" @click.stop>
            <button
              v-if="subLifecycle(sub) === 'incomplete' && (sub.progress?.missing_episodes || 0) > 0"
              type="button"
              class="btn btn-primary btn-sm"
              :disabled="!canWrite || busyId === sub.id"
              @click="backfillSub(sub)"
            >
              <CloudDownload :size="12" /> 补齐
            </button>
            <button
              v-if="subLifecycle(sub) !== 'completed'"
              type="button"
              class="btn btn-sm"
              :disabled="!canWrite || busyId === sub.id"
              @click="checkOneSub(sub)"
            >
              <RefreshCw :size="12" :class="{ spin: busyId === sub.id }" /> 巡检
            </button>
            <button
              v-if="(sub.progress?.organized_episodes || sub.organized_count || 0) > 0 && sub.delivery_target !== 'cms'"
              type="button"
              class="btn btn-sm"
              :disabled="!canWrite || busyId === sub.id"
              @click="openSubShare(sub)"
            >
              <Share2 :size="12" /> 分享
            </button>
            <button type="button" class="btn btn-ghost btn-sm" @click="openSubDetail(sub)">详情</button>
            <button
              type="button"
              class="btn btn-danger btn-sm btn-icon"
              title="删除订阅"
              :disabled="!canWrite || busyId === sub.id"
              @click="removeSub(sub)"
            >
              <Trash2 :size="12" />
            </button>
          </div>
        </div>
      </div>

      <!-- EMPTY STATE PER TAB -->
      <div v-else-if="!loadingSubs" class="empty-state" style="padding: 36px 16px">
        <Rss :size="24" />
        <strong v-if="subStatusTab === 'subscribing'">当前没有进行中的追更订阅</strong>
        <strong v-else-if="subStatusTab === 'incomplete'">太棒了，当前没有缺集或异常的未完成订阅</strong>
        <strong v-else>暂无已完成订阅</strong>
        <span v-if="subStatusTab === 'completed'">剧集在 TMDB 完结且全集入库后，会自动归档到这里（也可以在详情里手动标记完成）。</span>
        <span v-else>点击右上角「新增追更」即可搜索片名并一键开启追更。</span>
        <button v-if="subStatusTab !== 'completed'" type="button" class="btn btn-primary btn-sm" style="margin-top: 8px" @click="panelMode = 'discover'">
          <Plus :size="13" /> 去发现页新增追更
        </button>
      </div>
    </section>

    <!-- Slide-Over Subscription Detail Drawer (Episode Matrix + Controls + Task Logs) -->
    <Teleport to="body">
      <div v-if="detailSub" class="drawer-backdrop" @click.self="closeSubDetail">
        <aside class="sub-detail-drawer" role="dialog" aria-modal="true" :aria-label="detailSub.name">
          <div class="drawer-head">
            <div class="drawer-hero">
              <div class="drawer-poster-wrap">
                <img
                  v-if="detailSub.progress?.poster_url && !brokenPosters[detailSub.id]"
                  :src="detailSub.progress.poster_url"
                  :alt="detailSub.name"
                  class="poster-img"
                  @error="brokenPosters[detailSub.id] = true"
                />
                <div v-else class="poster-fallback" :style="{ background: posterFallbackBg(detailSub.id) }">
                  <span>{{ (detailSub.name || '?').slice(0, 2) }}</span>
                </div>
              </div>
              <div class="drawer-hero-meta">
                <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
                  <strong class="drawer-title">{{ detailSub.name }}</strong>
                  <span class="st-pill" :class="subStateChip(detailSub).cls">{{ subStateChip(detailSub).label }}</span>
                </div>
                <div class="drawer-sub-line">{{ tmdbMetaLine(detailSub) }}</div>
                <div class="drawer-tags">
                  <span v-if="detailSub.delivery_target === 'cms'" class="chip ok-chip">自动投递 CMS</span>
                  <span v-else class="chip subtle-chip">115 秒存/离线入库</span>
                  <span v-if="detailSub.min_resolution" class="chip mono">≥{{ detailSub.min_resolution >= 2160 ? '4K' : `${detailSub.min_resolution}P` }}</span>
                  <span v-if="detailSub.tmdb_id" class="chip mono">{{ detailSub.tmdb_kind || 'tv' }}:{{ detailSub.tmdb_id }}</span>
                  <button
                    v-if="(detailSub.progress?.failed_link_count || 0) > 0"
                    type="button"
                    class="chip dead-chip dead-chip-btn"
                    title="点击查看失效链接详情"
                    @click="focusFailedHistory"
                  >
                    已排除失效 {{ detailSub.progress?.failed_link_count }} 条（点此查看）
                  </button>
                </div>
              </div>
            </div>
            <button type="button" class="btn btn-ghost btn-sm btn-icon" @click="closeSubDetail">
              <X :size="16" />
            </button>
          </div>

          <div class="drawer-body">
            <!-- Quick Action & Schedule Strip -->
            <div class="drawer-ops">
              <button
                v-if="(detailSub.progress?.missing_episodes || 0) > 0"
                type="button"
                class="btn btn-primary btn-sm"
                :disabled="!canWrite || busyId === detailSub.id"
                @click="backfillSub(detailSub)"
              >
                <CloudDownload :size="13" /> 补齐缺失 ({{ detailSub.progress?.missing_episodes }}集)
              </button>
              <button
                type="button"
                class="btn btn-sm"
                :disabled="!canWrite || busyId === detailSub.id"
                @click="checkOneSub(detailSub)"
              >
                <RefreshCw :size="13" :class="{ spin: busyId === detailSub.id }" /> 立即巡检
              </button>
              <button
                v-if="(detailSub.progress?.organized_episodes || detailSub.organized_count || 0) > 0 && detailSub.delivery_target !== 'cms'"
                type="button"
                class="btn btn-sm"
                :disabled="!canWrite || busyId === detailSub.id"
                @click="openSubShare(detailSub)"
              >
                <Share2 :size="13" /> 生成 115 分享
              </button>
              <button type="button" class="btn btn-sm" @click="loadSubIntoWorkbench(detailSub)">
                <SlidersHorizontal :size="13" /> 载入调试
              </button>
              <button
                v-if="subLifecycle(detailSub) !== 'completed'"
                type="button"
                class="btn btn-sm"
                :disabled="!canWrite || busyId === detailSub.id"
                @click="setSubCompleted(detailSub, true)"
              >
                <CheckCircle2 :size="13" /> 标为已完成
              </button>
              <button
                v-else
                type="button"
                class="btn btn-sm"
                :disabled="!canWrite || busyId === detailSub.id"
                @click="setSubCompleted(detailSub, false)"
              >
                <RotateCcw :size="13" /> 移回订阅中
              </button>
              <button
                type="button"
                class="btn btn-danger btn-sm"
                :disabled="!canWrite || busyId === detailSub.id"
                @click="removeSub(detailSub)"
              >
                <Trash2 :size="13" /> 删除
              </button>
            </div>

            <!-- Schedule & Rules Meta -->
            <div class="drawer-schedule-bar">
              <div style="display: flex; align-items: center; gap: 10px; flex-wrap: wrap">
                <label class="inline-mini">
                  <span>巡检周期</span>
                  <select
                    class="select mini-select"
                    :value="detailSub.interval_minutes"
                    :disabled="!canWrite || busyId === detailSub.id"
                    @change="changeSubInterval(detailSub, Number(($event.target as HTMLSelectElement).value))"
                  >
                    <option v-for="p in intervalPresets" :key="p.value" :value="p.value">{{ p.label }}</option>
                  </select>
                </label>
                <label class="inline-mini">
                  <span>定时自动巡检</span>
                  <button
                    type="button"
                    class="switch"
                    :class="{ on: detailSub.enabled }"
                    role="switch"
                    :aria-checked="detailSub.enabled"
                    :disabled="!canWrite || busyId === detailSub.id"
                    @click="toggleSubEnabled(detailSub)"
                  />
                </label>
              </div>
              <div class="muted-hint" style="font-size: 11.5px">
                上次巡检：{{ detailSub.last_checked_at ? formatDateTime(detailSub.last_checked_at) : '尚未巡检' }}
                <template v-if="detailSub.last_message"> · {{ detailSub.last_message }}</template>
              </div>
            </div>

            <!-- Visual Episode Matrix (with Unaired vs Missing separation) -->
            <div v-if="detailSub.progress?.seasons?.length" class="ep-matrix-box">
              <div class="ep-matrix-head">
                <strong>逐集入库状态总览</strong>
                <div class="ep-legend">
                  <span class="leg-item"><i class="leg-dot st-organized" />已入库</span>
                  <span class="leg-item"><i class="leg-dot st-organizing" />整理中</span>
                  <span class="leg-item"><i class="leg-dot st-downloading" />离线中</span>
                  <span class="leg-item"><i class="leg-dot st-failed" />失效</span>
                  <span class="leg-item"><i class="leg-dot st-missing" />缺集</span>
                  <span class="leg-item"><i class="leg-dot st-unaired" />未播出</span>
                </div>
              </div>
              <div v-for="sp in detailSub.progress.seasons" :key="sp.season" class="ep-season-block">
                <div class="ep-season-label">
                  <span class="mono">第 {{ sp.season }} 季</span>
                  <span class="muted-hint">
                    已入库 {{ sp.organized_count }}/{{ sp.tmdb_episode_count || sp.total_known }} 集
                    <template v-if="sp.downloading_count"> · 离线中 {{ sp.downloading_count }}</template>
                    <template v-if="sp.organizing_count"> · 整理中 {{ sp.organizing_count }}</template>
                    <template v-if="sp.missing_count"> · 缺失 {{ sp.missing_count }}（{{ sp.missing_ranges }}）</template>
                    <template v-if="sp.unaired_count"> · 未播 {{ sp.unaired_count }}</template>
                  </span>
                </div>
                <div class="ep-grid">
                  <span
                    v-for="ep in sp.episodes || []"
                    :key="ep.episode"
                    class="ep-cell mono"
                    :class="`st-${ep.status}`"
                    :title="epCellTitle(sp.season, ep)"
                  >
                    E{{ String(ep.episode).padStart(2, '0') }}
                  </span>
                </div>
              </div>
            </div>

            <!-- Filterable Task Records -->
            <div ref="drawerHistoryRef" class="history-filter-bar">
              <span class="history-subhead">抓取与入库明细 ({{ filteredHistoryItems.length }}/{{ historyItems.length }})</span>
              <div style="display: flex; align-items: center; gap: 6px; flex-wrap: wrap">
                <button
                  v-if="historyItems.some(i => i.status === 'failed')"
                  type="button"
                  class="btn btn-sm"
                  :disabled="!canWrite || clearingFailedItems"
                  @click="clearDetailFailedItems"
                >
                  <Trash2 :size="12" /> {{ clearingFailedItems ? '清理中…' : '清理失效记录' }}
                </button>
                <div class="view-seg">
                  <button type="button" class="view-seg-btn" :class="{ active: historyFilter === 'all' }" @click="historyFilter = 'all'">全部</button>
                  <button type="button" class="view-seg-btn" :class="{ active: historyFilter === 'active' }" @click="historyFilter = 'active'">进行中</button>
                  <button type="button" class="view-seg-btn" :class="{ active: historyFilter === 'organized' }" @click="historyFilter = 'organized'">已入库</button>
                  <button type="button" class="view-seg-btn" :class="{ active: historyFilter === 'failed' }" @click="historyFilter = 'failed'">失败</button>
                  <button type="button" class="view-seg-btn" :class="{ active: historyFilter === 'skipped' }" @click="historyFilter = 'skipped'">跳过</button>
                </div>
              </div>
            </div>

            <div v-if="historyLoading" class="history-empty">加载记录中…</div>
            <div v-else-if="filteredHistoryItems.length" class="history-list">
              <div v-for="it in filteredHistoryItems" :key="it.id" class="history-row">
                <StatusBadge :status="itemBadge(it.status).status" :label="itemBadge(it.status).label" />
                <span v-if="formatEpisode(it.season, it.episode, it.episode_end)" class="chip accent mono">
                  {{ formatEpisode(it.season, it.episode, it.episode_end) }}
                </span>
                <span v-if="it.quality_label" class="chip mono">{{ it.quality_label }}</span>
                <span
                  v-if="(it.status === 'downloading' || it.status === 'queued') && (it.offline_percent || it.offline_speed)"
                  class="chip warn-chip mono"
                  :title="it.offline_status_text || '115 云离线实时进度'"
                >
                  {{ (it.offline_percent || 0).toFixed(1) }}%<template v-if="it.offline_speed"> · {{ formatSpeed(it.offline_speed) }}</template>
                </span>
                <span class="history-title" :title="it.title">{{ it.title }}</span>
                <a
                  v-if="isShare115URL(it.magnet)"
                  :href="it.magnet"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="history-link"
                  title="打开 115 分享链接"
                >
                  <ExternalLink :size="12" /> 链接
                </a>
                <button
                  v-if="it.magnet"
                  type="button"
                  class="btn btn-sm btn-icon"
                  :title="isShare115URL(it.magnet) ? '复制 115 分享链接' : it.magnet.toLowerCase().startsWith('ed2k://') ? '复制电驴链接' : '复制磁力链接'"
                  @click="copyResourceLink(`hist-${it.id}`, it.magnet, isShare115URL(it.magnet) ? ' 115 分享链接' : it.magnet.toLowerCase().startsWith('ed2k://') ? '电驴链接' : '磁力链接')"
                >
                  <Check v-if="copiedKey === `hist-${it.id}`" :size="12" />
                  <Copy v-else :size="12" />
                </button>
                <span v-if="it.error" class="history-err">{{ it.error }}</span>
                <span class="history-time">{{ formatDateTime(it.updated_at) }}</span>
              </div>
            </div>
            <div v-else class="history-empty">当前筛选下暂无追踪记录</div>
          </div>
        </aside>
      </div>
    </Teleport>

    <MediaSubscribeModal
      :target="subscribeModalTarget"
      :cms-enabled="cmsEnabledSaved"
      :can-write="canWrite"
      @close="subscribeModalTarget = null"
      @subscribed="onMediaSubscribed"
      @open-existing="onOpenExistingSub"
      @open-manual-search="onOpenManualSearchFromModal"
    />

    <ShareLinkModal :target="shareTarget" @close="shareTarget = null" />
  </div>
</template>

<style scoped>
.rss-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.ext-config-panel {
  margin-bottom: 14px;
  padding: 12px 14px;
  border-radius: var(--radius-md);
  border: 1px solid var(--accent);
  background: var(--bg-elevated);
}

.ext-config-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 10px;
  font-size: 13px;
}

.cms-push-divider {
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px dashed var(--border-subtle);
}

.new-show-guide {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 9px 12px;
  border-bottom: 1px solid var(--border-subtle);
  background: rgba(59, 130, 246, 0.06);
  font-size: 12px;
  line-height: 1.5;
  color: var(--text-secondary);
}

.new-show-guide strong {
  color: var(--text-primary);
}

.search-bar {
  display: flex;
  gap: 10px;
  align-items: center;
  margin-bottom: 12px;
}

.search-input-wrap {
  position: relative;
  flex: 1;
  min-width: 0;
}

.search-icon {
  position: absolute;
  left: 12px;
  top: 50%;
  transform: translateY(-50%);
  color: var(--text-muted);
  pointer-events: none;
}

.search-input {
  width: 100%;
  padding-left: 36px;
  height: 40px;
  font-size: 14px;
}

.pill-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 10px;
  margin-bottom: 10px;
}

.row-label {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
  min-width: 64px;
}

.pill-group {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.filter-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 5px 11px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 12px;
  cursor: pointer;
  transition: all 0.14s ease;
}

.filter-pill:hover {
  border-color: var(--accent);
  color: var(--text-primary);
}

.filter-pill.active {
  background: var(--accent);
  border-color: var(--accent);
  color: #fff;
  font-weight: 600;
}

.filter-pill.clear {
  border-style: dashed;
  color: var(--text-muted);
}

.pill-cnt {
  font-size: 11px;
  opacity: 0.78;
}

.custom-rss-row {
  margin: 8px 0 12px;
}

.tmdb-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  padding: 10px 12px;
  margin-bottom: 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.tmdb-left,
.lib-digest {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.auto-align-banner {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding: 10px 12px;
  margin-bottom: 12px;
  border-radius: var(--radius-md);
  border: 1px solid rgba(16, 185, 129, 0.38);
  background: rgba(16, 185, 129, 0.08);
  font-size: 12px;
}

.align-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px 12px;
  padding: 9px 12px;
  margin-bottom: 12px;
  border-radius: var(--radius-md);
  border: 1px dashed var(--accent);
  background: var(--bg-elevated);
  font-size: 12px;
}

.align-copy {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  color: var(--text-secondary);
}

.align-copy strong {
  color: var(--text-primary);
}

.align-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.mini-select {
  height: 30px;
  font-size: 12px;
  width: 110px;
}

.inline-mini {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  color: var(--text-secondary);
}

.mini-num {
  width: 64px;
  height: 28px;
  font-size: 12px;
  text-align: center;
}

.tmdb-picker {
  margin-bottom: 12px;
  padding: 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--accent);
  background: var(--bg-elevated);
}

.tmdb-picker-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12px;
  color: var(--text-secondary);
  margin-bottom: 8px;
}

.tmdb-cand-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(190px, 1fr));
  gap: 8px;
}

.tmdb-cand {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  padding: 8px 10px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  color: var(--text-primary);
  cursor: pointer;
  text-align: left;
  transition: border-color 0.14s ease, transform 0.14s ease;
}

.tmdb-cand:hover {
  border-color: var(--accent);
  transform: translateY(-1px);
}

.tmdb-cand strong {
  font-size: 13px;
}

.tmdb-cand small {
  font-size: 11px;
  color: var(--text-muted);
}

.filter-panel {
  padding: 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  margin-bottom: 12px;
}

.toggle-group {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
  margin-left: auto;
}

.check-inline {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  cursor: pointer;
  color: var(--text-primary);
}

.kw-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
  margin-top: 8px;
}

.source-status-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 10px;
}

.src-badge {
  font-size: 11px;
  padding: 2px 8px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
}

.src-badge.ok {
  border-color: rgba(16, 185, 129, 0.35);
  color: #10b981;
}

.src-badge.err {
  border-color: rgba(239, 68, 68, 0.35);
  color: #ef4444;
}

.results-wrap {
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  overflow: hidden;
  background: var(--bg-surface);
}

.results-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  padding: 10px 12px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.stats-pills {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.view-seg {
  display: inline-flex;
  align-items: center;
  padding: 2px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  gap: 2px;
}

.view-seg-btn {
  border: none;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  padding: 4px 9px;
  border-radius: calc(var(--radius-sm) - 2px);
  cursor: pointer;
  transition: all 0.14s ease;
}

.view-seg-btn:hover {
  color: var(--text-primary);
}

.view-seg-btn.active {
  background: var(--accent);
  color: #fff;
  font-weight: 600;
}

.up-to-date-card {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 14px;
  padding: 22px 20px;
  background: linear-gradient(135deg, rgba(16, 185, 129, 0.08), rgba(59, 130, 246, 0.05));
}

.utd-icon {
  width: 42px;
  height: 42px;
  border-radius: 999px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: rgba(16, 185, 129, 0.16);
  color: #10b981;
  flex-shrink: 0;
}

.utd-body {
  flex: 1;
  min-width: 220px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.utd-body strong {
  font-size: 14.5px;
  color: var(--text-primary);
}

.utd-body p {
  margin: 0;
  font-size: 12.5px;
  color: var(--text-secondary);
}

.utd-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.ok-chip {
  background: rgba(16, 185, 129, 0.14);
  color: #10b981;
  border-color: rgba(16, 185, 129, 0.28);
}

.warn-chip {
  background: rgba(245, 158, 11, 0.14);
  color: #d97706;
  border-color: rgba(245, 158, 11, 0.28);
}

.subtle-chip {
  opacity: 0.8;
}

.result-list {
  max-height: 440px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
}

.result-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  border-bottom: 1px solid var(--border-subtle);
  transition: background 0.12s ease;
}

.result-row:last-child {
  border-bottom: none;
}

.result-row.selected {
  background: rgba(59, 130, 246, 0.08);
}

.result-row.dimmed {
  opacity: 0.58;
}

.row-check {
  flex-shrink: 0;
  cursor: pointer;
}

.result-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.result-title {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-primary);
  word-break: break-word;
}

.result-share-line {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.share-link {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11.5px;
  color: var(--accent);
  text-decoration: none;
  word-break: break-all;
}

.share-link:hover {
  text-decoration: underline;
}

.history-link {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  font-size: 11.5px;
  color: var(--accent);
  text-decoration: none;
  flex-shrink: 0;
}

.history-link:hover {
  text-decoration: underline;
}

.result-tags {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
}

.pub-time {
  font-size: 11px;
  color: var(--text-muted);
  margin-left: 4px;
}

.result-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.status-tag {
  font-size: 11px;
  padding: 2px 8px;
  border-radius: 999px;
  white-space: nowrap;
}

.status-tag.ready {
  background: rgba(16, 185, 129, 0.14);
  color: #10b981;
}

.status-tag.upgrade {
  background: rgba(245, 158, 11, 0.16);
  color: #d97706;
}

.status-tag.inlib {
  background: rgba(59, 130, 246, 0.14);
  color: #3b82f6;
}

.status-tag.seen,
.status-tag.filtered {
  background: var(--bg-elevated);
  color: var(--text-muted);
}

.status-tag.dead {
  background: rgba(239, 68, 68, 0.14);
  color: #ef4444;
}

.action-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  padding: 10px 12px;
  border-top: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.action-left {
  font-size: 12.5px;
  color: var(--text-secondary);
}

.muted-hint {
  color: var(--text-muted);
}

.link-btn {
  border: none;
  background: none;
  color: var(--accent);
  cursor: pointer;
  margin-left: 6px;
  font-size: 12px;
}

.save-drawer {
  margin-top: 14px;
  padding: 14px;
  border-radius: var(--radius-md);
  border: 1px solid var(--accent);
  background: var(--bg-elevated);
}

.save-drawer-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
  font-size: 14px;
}

.seed-modes {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 8px;
  margin-top: 4px;
}

.seed-opt {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 9px 10px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  cursor: pointer;
}

.seed-opt.active {
  border-color: var(--accent);
}

.seed-opt span {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.seed-opt strong {
  font-size: 12.5px;
}

.seed-opt small {
  font-size: 11px;
  color: var(--text-muted);
}

.sub-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.sub-card {
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  overflow: hidden;
  transition: opacity 0.15s ease, border-color 0.15s ease;
}

.sub-card.paused {
  opacity: 0.65;
}

.sub-card.editing {
  border-color: var(--accent);
}

.sub-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  padding: 13px 15px;
}

.sub-main {
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.sub-title-line,
.sub-rules {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.sub-title-line strong {
  font-size: 14px;
}

.sub-meta {
  font-size: 12px;
  color: var(--text-secondary);
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.sub-controls {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  flex-shrink: 0;
}

.history-drawer {
  border-top: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  padding: 12px 14px;
  max-height: 460px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.dead-chip {
  background: rgba(239, 68, 68, 0.12);
  color: #ef4444;
  border-color: rgba(239, 68, 68, 0.25);
}

.dead-chip-btn {
  cursor: pointer;
}

.dead-chip-btn:hover {
  background: rgba(239, 68, 68, 0.2);
}

.sub-progress-panel {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-top: 2px;
}

.progress-bar-track {
  display: flex;
  height: 6px;
  width: 100%;
  max-width: 520px;
  border-radius: 999px;
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
  overflow: hidden;
}

.progress-seg {
  height: 100%;
  transition: width 0.3s ease;
}

.seg-organized {
  background: #10b981;
}

.seg-organizing {
  background: #3b82f6;
}

.seg-downloading {
  background: #f59e0b;
}

.progress-digest {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--text-secondary);
}

.digest-ok strong {
  color: #10b981;
}

.digest-active strong {
  color: #3b82f6;
}

.digest-missing strong {
  color: #d97706;
}

.digest-latest {
  color: var(--accent);
}

.ep-matrix-box {
  padding: 10px 12px;
  border-radius: var(--radius-md);
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.ep-matrix-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  font-size: 12px;
}

.ep-legend {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  font-size: 11px;
  color: var(--text-secondary);
}

.leg-item {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.leg-dot {
  display: inline-block;
  width: 9px;
  height: 9px;
  border-radius: 3px;
}

.ep-season-block {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.ep-season-label {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  font-size: 11.5px;
  font-weight: 600;
}

.ep-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
}

.ep-cell {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 38px;
  height: 24px;
  padding: 0 6px;
  border-radius: 5px;
  font-size: 11px;
  font-weight: 600;
  border: 1px solid transparent;
  cursor: default;
}

.st-organized {
  background: rgba(16, 185, 129, 0.16);
  color: #10b981;
  border-color: rgba(16, 185, 129, 0.32);
}

.st-organizing {
  background: rgba(59, 130, 246, 0.16);
  color: #3b82f6;
  border-color: rgba(59, 130, 246, 0.35);
}

.st-downloading {
  background: rgba(245, 158, 11, 0.16);
  color: #d97706;
  border-color: rgba(245, 158, 11, 0.35);
}

.st-failed {
  background: rgba(239, 68, 68, 0.14);
  color: #ef4444;
  border-color: rgba(239, 68, 68, 0.32);
}

.st-skipped,
.st-missing {
  background: transparent;
  color: var(--text-muted);
  border-color: var(--border-subtle);
  border-style: dashed;
}

.st-unaired {
  background: rgba(148, 163, 184, 0.08);
  color: var(--text-muted);
  border-color: rgba(148, 163, 184, 0.16);
  opacity: 0.65;
}

/* Top Mode Switcher Bar */
.rss-mode-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
}

.mode-seg {
  display: inline-flex;
  align-items: center;
  padding: 3px;
  border-radius: var(--radius-md);
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
  gap: 3px;
}

.mode-seg-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 14px;
  border: 0;
  border-radius: calc(var(--radius-md) - 3px);
  background: transparent;
  color: var(--text-secondary);
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  transition: background 0.16s ease, color 0.16s ease, box-shadow 0.16s ease;
}

.mode-seg-btn:hover {
  color: var(--text-primary);
}

.mode-seg-btn.active {
  background: var(--bg-surface);
  color: var(--text-primary);
  box-shadow: 0 1px 3px rgba(15, 23, 42, 0.12);
}

.mode-badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 20px;
  height: 18px;
  padding: 0 6px;
  border-radius: 999px;
  background: rgba(59, 130, 246, 0.15);
  color: var(--accent);
  font-size: 11px;
  font-weight: 700;
}

/* 3-Bucket Status Tabs */
.sub-dashboard {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.sub-tabs-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  padding-bottom: 10px;
  border-bottom: 1px solid var(--border-subtle);
}

.sub-status-tabs {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.sub-status-tab {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 7px 13px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.16s ease;
}

.sub-status-tab:hover {
  border-color: var(--accent);
  color: var(--text-primary);
}

.sub-status-tab.active {
  border-color: var(--accent);
  background: rgba(59, 130, 246, 0.12);
  color: var(--accent);
}

.sub-status-tab.has-alert:not(.active) {
  border-color: rgba(245, 158, 11, 0.45);
}

.tab-pill {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 20px;
  height: 18px;
  padding: 0 6px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 700;
  background: rgba(148, 163, 184, 0.18);
  color: var(--text-secondary);
}

.sub-status-tab.active .tab-pill {
  background: var(--accent);
  color: #fff;
}

.tab-pill.warn {
  background: rgba(245, 158, 11, 0.2);
  color: #d97706;
}

.tab-pill.done {
  background: rgba(16, 185, 129, 0.16);
  color: #10b981;
}

/* Status Pills */
.st-pill {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  white-space: nowrap;
  flex-shrink: 0;
  border: 1px solid transparent;
}

.st-pill-info {
  background: rgba(59, 130, 246, 0.14);
  color: #3b82f6;
  border-color: rgba(59, 130, 246, 0.28);
}

.st-pill-done {
  background: rgba(16, 185, 129, 0.15);
  color: #10b981;
  border-color: rgba(16, 185, 129, 0.3);
}

.st-pill-warn {
  background: rgba(245, 158, 11, 0.15);
  color: #d97706;
  border-color: rgba(245, 158, 11, 0.32);
}

.st-pill-err {
  background: rgba(239, 68, 68, 0.14);
  color: #ef4444;
  border-color: rgba(239, 68, 68, 0.3);
}

.st-pill-muted {
  background: rgba(148, 163, 184, 0.14);
  color: var(--text-muted);
  border-color: var(--border-subtle);
}

/* Poster Card Wall */
.poster-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
  gap: 14px;
}

.poster-card {
  display: flex;
  gap: 12px;
  padding: 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  cursor: pointer;
  transition: border-color 0.16s ease, transform 0.16s ease, box-shadow 0.16s ease;
}

.poster-card:hover {
  border-color: var(--accent);
  transform: translateY(-1px);
  box-shadow: 0 8px 20px rgba(15, 23, 42, 0.12);
}

.poster-card.selected {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px rgba(59, 130, 246, 0.2);
}

.poster-card.paused {
  opacity: 0.78;
}

.poster-thumb-wrap {
  position: relative;
  width: 82px;
  height: 120px;
  border-radius: 8px;
  overflow: hidden;
  flex-shrink: 0;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
}

.poster-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.poster-fallback {
  width: 100%;
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  color: rgba(255, 255, 255, 0.92);
  font-size: 20px;
  font-weight: 700;
  letter-spacing: 0.04em;
  user-select: none;
}

.poster-fallback.mini {
  font-size: 13px;
}

.poster-corner {
  position: absolute;
  top: 5px;
  left: 5px;
  padding: 1px 5px;
  border-radius: 4px;
  background: rgba(15, 23, 42, 0.78);
  color: #f8fafc;
  font-size: 10px;
  font-weight: 700;
  backdrop-filter: blur(4px);
}

.poster-corner-br {
  position: absolute;
  right: 5px;
  bottom: 5px;
  padding: 1px 5px;
  border-radius: 4px;
  background: rgba(16, 185, 129, 0.88);
  color: #fff;
  font-size: 10px;
  font-weight: 700;
}

.poster-card-body {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.poster-card-top {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}

.poster-card-title {
  font-size: 14.5px;
  font-weight: 700;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
}

.poster-card-sub {
  font-size: 12px;
  color: var(--text-secondary);
  line-height: 1.4;
}

.poster-prog-wrap {
  display: flex;
  flex-direction: column;
  gap: 5px;
  margin-top: 2px;
}

.poster-digest {
  font-size: 11.5px;
  color: var(--text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.poster-card-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: auto;
  padding-top: 4px;
}

/* Compact List View */
.compact-sub-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.compact-sub-row {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  cursor: pointer;
  transition: border-color 0.15s ease, background 0.15s ease;
}

.compact-sub-row:hover,
.compact-sub-row.selected {
  border-color: var(--accent);
}

.mini-poster-wrap {
  width: 34px;
  height: 48px;
  border-radius: 5px;
  overflow: hidden;
  flex-shrink: 0;
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
}

.compact-sub-info {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.compact-sub-title {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 13.5px;
  color: var(--text-primary);
}

.compact-sub-meta {
  font-size: 12px;
  color: var(--text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.compact-prog {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

/* Slide-Over Detail Drawer */
.drawer-backdrop {
  position: fixed;
  inset: 0;
  z-index: 80;
  display: flex;
  justify-content: flex-end;
  background: rgba(8, 15, 30, 0.52);
  backdrop-filter: blur(6px);
}

.sub-detail-drawer {
  width: min(640px, 100vw);
  height: 100vh;
  display: flex;
  flex-direction: column;
  background: var(--bg-surface-solid, var(--bg-surface));
  border-left: 1px solid var(--border-subtle);
  box-shadow: -12px 0 36px rgba(8, 15, 30, 0.28);
  overflow: hidden;
}

.drawer-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 16px 18px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.drawer-hero {
  display: flex;
  gap: 14px;
  min-width: 0;
  flex: 1;
}

.drawer-poster-wrap {
  width: 68px;
  height: 98px;
  border-radius: 8px;
  overflow: hidden;
  flex-shrink: 0;
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
}

.drawer-hero-meta {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.drawer-title {
  font-size: 16.5px;
  font-weight: 700;
  color: var(--text-primary);
  line-height: 1.3;
}

.drawer-sub-line {
  font-size: 12.5px;
  color: var(--text-secondary);
}

.drawer-tags {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 2px;
}

.drawer-body {
  flex: 1;
  overflow-y: auto;
  padding: 16px 18px 24px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.drawer-ops {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.drawer-schedule-bar {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 12px;
  border-radius: var(--radius-md);
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
}

.history-filter-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
}

.history-subhead {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
}

.history-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.history-row {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  padding: 4px 0;
  border-bottom: 1px dashed var(--border-subtle);
}

.history-row:last-child {
  border-bottom: none;
}

.history-title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-primary);
}

.history-err {
  color: #ef4444;
  font-size: 11px;
}

.history-time {
  color: var(--text-muted);
  font-size: 11px;
  flex-shrink: 0;
}

.history-empty {
  font-size: 12px;
  color: var(--text-muted);
  text-align: center;
  padding: 10px 0;
}

/* TMDB + Douban Discovery Wall */
.discover-panel {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.discover-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
}

.discover-search-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
}

.discover-cats {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.discover-fallback-note {
  padding: 7px 11px;
  border-radius: var(--radius-sm);
  background: rgba(245, 158, 11, 0.1);
  border: 1px solid rgba(245, 158, 11, 0.28);
  color: #d97706;
  font-size: 12px;
}

.discover-body-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.discover-grid {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 14px;
}

@media (min-width: 1520px) {
  .discover-grid {
    grid-template-columns: repeat(8, minmax(0, 1fr));
  }
}

@media (max-width: 1119px) {
  .discover-grid {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
}

@media (max-width: 759px) {
  .discover-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 10px;
  }
}

@media (max-width: 519px) {
  .discover-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px;
  }
}

.discover-more-bar {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 14px;
  padding-top: 6px;
  border-top: 1px dashed var(--border-subtle);
  font-size: 12px;
}

.discover-more-btn {
  min-width: 160px;
  justify-content: center;
}

.discover-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  cursor: pointer;
  border-radius: var(--radius-md);
  transition: transform 0.16s ease;
}

.discover-card:hover {
  transform: translateY(-3px);
}

.discover-card:hover .discover-poster-wrap {
  border-color: var(--accent);
  box-shadow: 0 10px 24px rgba(15, 23, 42, 0.18);
}

.discover-poster-wrap {
  position: relative;
  width: 100%;
  aspect-ratio: 2 / 3;
  border-radius: 10px;
  overflow: hidden;
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
  transition: border-color 0.16s ease, box-shadow 0.16s ease;
}

.discover-kind-tag {
  position: absolute;
  top: 7px;
  left: 7px;
  padding: 2px 6px;
  border-radius: 5px;
  background: rgba(15, 23, 42, 0.76);
  color: #f8fafc;
  font-size: 10px;
  font-weight: 700;
  backdrop-filter: blur(4px);
}

.discover-rating {
  position: absolute;
  top: 7px;
  right: 7px;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 2px 6px;
  border-radius: 5px;
  background: rgba(15, 23, 42, 0.78);
  color: #fbbf24;
  font-size: 10.5px;
  font-weight: 700;
  backdrop-filter: blur(4px);
}

.discover-sub-badge {
  position: absolute;
  left: 7px;
  bottom: 7px;
  padding: 2px 7px;
  border-radius: 999px;
  font-size: 10.5px;
  font-weight: 700;
  color: #fff;
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.28);
}

.discover-sub-badge.ok {
  background: rgba(16, 185, 129, 0.92);
}

.discover-sub-badge.done {
  background: rgba(13, 148, 136, 0.92);
}

.discover-sub-badge.warn {
  background: rgba(217, 119, 6, 0.92);
}

.discover-sub-badge.lib {
  background: rgba(59, 130, 246, 0.9);
}

.discover-info {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 0 2px;
}

.discover-title {
  font-size: 13px;
  font-weight: 700;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.discover-sub {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11.5px;
  color: var(--text-secondary);
  overflow: hidden;
  white-space: nowrap;
}

.discover-orig-clip {
  overflow: hidden;
  text-overflow: ellipsis;
}

@media (max-width: 900px) {
  .kw-grid {
    grid-template-columns: 1fr;
  }
  .poster-grid {
    grid-template-columns: 1fr;
  }
  .compact-sub-row {
    flex-wrap: wrap;
  }
  .compact-prog {
    width: 100%;
  }
  .sub-row,
  .result-row {
    flex-direction: column;
    align-items: flex-start;
  }
  .sub-controls,
  .result-right {
    width: 100%;
    justify-content: flex-start;
    flex-wrap: wrap;
  }
}
</style>

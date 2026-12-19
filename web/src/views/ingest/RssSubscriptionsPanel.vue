<script setup lang="ts">
import {
  Check,
  CheckCircle2,
  ChevronDown,
  CloudDownload,
  Compass,
  Copy,
  Download,
  ExternalLink,
  Film,
  Filter,
  LayoutGrid,
  Link2,
  List,
  MoreHorizontal,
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
  Webhook,
  X,
  Zap,
} from 'lucide-vue-next'
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { organizeApi, qbApi, rssApi, settingsApi } from '../../api/endpoints'
import type {
  CMSJellyfinHealth,
  CMSPushHealth,
  DiscoverMediaItem,
  DiscoverSourceId,
  PanSouHealth,
  RSSCustomFeed,
  RSSCustomFeedHealth,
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
import {
  rssEditingSubId,
  rssKnownCustomSourceIds,
  rssLastSearchedQuery,
  rssPanelInitialized,
  rssPanelMode,
  rssSearchResult,
  rssSelectedHashes,
  rssShareCheckMap,
  rssTmdbCandidates,
  rssUserUnboundTmdb,
  rssViewFilter,
  rssWorkbench,
} from '../../stores/rssSearchState'
import { copyToClipboard, formatBytes, formatDateTime } from '../../utils/format'
import RssSubscriptionDrawer from './RssSubscriptionDrawer.vue'
import RssSubscriptionSources from './RssSubscriptionSources.vue'

const props = withDefaults(defineProps<{
  topMode?: 'rss' | 'share'
  shareCount?: number
  shareCheckingAll?: boolean
}>(), {
  topMode: 'rss',
  shareCount: 0,
  shareCheckingAll: false,
})

const emit = defineEmits<{
  (e: 'update:topMode', val: 'rss' | 'share'): void
  (e: 'open-add-share'): void
  (e: 'check-all-shares'): void
}>()

const builtinSources = ref<RSSSourceMeta[]>([])
const defaultSourceIds = computed(() => builtinSources.value.filter(s => s.default_enabled).map(s => s.id))
const subscriptions = ref<RSSSubscription[]>([])
const loadingSubs = ref(false)
const searching = ref(false)
const submittingOffline = ref(false)
const submittingQB = ref(false)
const qbEnabledSaved = ref(false)
const qbTagSaved = ref('115-direct')
const savingSub = ref(false)
const checkingAll = ref(false)
const syncingOffline = ref(false)
const busyId = ref('')

// Editing existing subscription in workbench (empty = creating new)
const editingSubId = rssEditingSubId

// Search & Filter workbench state (persisted across tab switches & session)
const workbench = rssWorkbench

const workbenchWashMode = computed<'none' | 'unwatched' | 'always'>({
  get: () => (!workbench.allow_upgrade ? 'none' : workbench.skip_watched_upgrade ? 'unwatched' : 'always'),
  set: v => {
    workbench.allow_upgrade = v !== 'none'
    workbench.skip_watched_upgrade = v !== 'always'
  },
})

// External sources config drawer (PanSou + public TG channels + CMS Open API push target + custom ad block words + Webhook slot)
const showExtConfig = ref(false)
const extDrawerTab = ref<'rss' | 'pansou' | 'cms' | 'webhook'>('rss')
const openHeaderMenu = ref<'' | 'maint' | 'add'>('')
const showSourcesTray = ref(false)
const showFilterTray = ref(false)
const showSourceDiagnostics = ref(false)
const openRowMenuHash = ref('')
const subSearchQuery = ref('')

// Temporary 0ms browse-only filters (never persisted into saved subscription rules)
const packFilter = ref<'all' | 'pack' | 'single'>('all')
const epMin = ref<number | string>('')
const epMax = ref<number | string>('')
const recencyDays = ref<number>(0)
const resultSourceFilter = ref<string>('')
const codecFilter = ref<string>('')
const hdrFilter = ref<string>('')
const fpsFilter = ref<string>('')
const audioFilter = ref<string>('')
const onlyVerifiedAlive = ref<boolean>(false)

const recencyOptions = [
  { label: '不限', value: 0 },
  { label: '24 小时', value: 1 },
  { label: '7 天', value: 7 },
  { label: '30 天', value: 30 },
  { label: '90 天', value: 90 },
]

function parseOptNum(v: number | string): number | null {
  if (v === '' || v === null || v === undefined) return null
  const n = Number(v)
  return Number.isFinite(n) && n > 0 ? Math.floor(n) : null
}

function clearBrowseFilters() {
  packFilter.value = 'all'
  epMin.value = ''
  epMax.value = ''
  recencyDays.value = 0
  resultSourceFilter.value = ''
  codecFilter.value = ''
  hdrFilter.value = ''
  fpsFilter.value = ''
  audioFilter.value = ''
  onlyVerifiedAlive.value = false
  seasonFilter.value = 0
}
const extSaving = ref(false)
const panSouChecking = ref(false)
const panSouHealth = ref<PanSouHealth | null>(null)
const cmsChecking = ref(false)
const cmsHealth = ref<CMSPushHealth | null>(null)
const cmsJFChecking = ref(false)
const cmsJFHealth = ref<CMSJellyfinHealth | null>(null)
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
  cmsJFKey: false,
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
  cms_auto_sync_enabled: false,
  cms_jellyfin_url: '',
  cms_jellyfin_api_key: '',
})
interface EditableCustomFeed extends RSSCustomFeed {
  _key: string
  testing?: boolean
  health?: RSSCustomFeedHealth | null
}
let customFeedKeySeq = 1
const extCustomFeeds = ref<EditableCustomFeed[]>([])
const hasSelectedCustomFeed = computed(() => workbench.sources.some(id => id.startsWith('rss:')))

// TMDB inline lookup state
const tmdbLookupBusy = ref(false)
const tmdbCandidates = rssTmdbCandidates
const showTmdbPicker = ref(false)
const userUnboundTmdb = rssUserUnboundTmdb
const lastSearchedQuery = rssLastSearchedQuery

// Live search result (persisted across tab switches & session)
const searchResult = rssSearchResult
const viewFilter = rssViewFilter
const selectedHashes = rssSelectedHashes

// Save subscription drawer
const showSaveDrawer = ref(false)
const saveForm = reactive({
  name: '',
  interval_minutes: 60,
  delivery_target: '115' as '115' | 'both' | 'cms',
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
const shareCheckMap = rssShareCheckMap

// Subscription workspace layout state (preserved across tab switches)
const panelMode = rssPanelMode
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
  emit('update:topMode', 'rss')
  panelMode.value = 'subs'
  subStatusTab.value = 'subscribing'
  // Refresh discover badges lazily in background
  if (discoverLoadedOnce.value) {
    void loadDiscover()
  }
}

async function onOpenExistingSub(subId: string) {
  subscribeModalTarget.value = null
  emit('update:topMode', 'rss')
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
  emit('update:topMode', 'rss')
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
const sourceSubId = ref('')
const sourceSub = computed(() => subscriptions.value.find(s => s.id === sourceSubId.value))
let sourceRevision = 0

function followsDefaultSources(sub: Pick<RSSSubscription, 'sources' | 'custom_url'>) {
  return !sub.sources?.length && !sub.custom_url?.trim()
}

function sourceNames(sub: RSSSubscription) {
  const ids = followsDefaultSources(sub) ? defaultSourceIds.value : sub.sources || []
  const names = ids.map(id => builtinSources.value.find(s => s.id === id)?.name || id)
  if (sub.custom_url?.trim()) names.push('专用 RSS')
  return names
}

function sourceEditorDisabled(sub: RSSSubscription) {
  return !canWrite.value || busyId.value === sub.id || checkingAll.value || savingSub.value ||
    (editingSubId.value === sub.id && searching.value)
}

function openExtDrawer(tab: 'rss' | 'pansou' | 'cms' | 'webhook' = 'rss') {
  openHeaderMenu.value = ''
  extDrawerTab.value = tab
  showExtConfig.value = true
}

function selectTopView(view: 'subs' | 'share' | 'discover' | 'search') {
  openHeaderMenu.value = ''
  if (view === 'share') {
    emit('update:topMode', 'share')
    return
  }
  emit('update:topMode', 'rss')
  panelMode.value = view
}

function toggleHeaderMenu(name: 'maint' | 'add') {
  openHeaderMenu.value = openHeaderMenu.value === name ? '' : name
}

function closeHeaderMenus() {
  openHeaderMenu.value = ''
  openRowMenuHash.value = ''
}

function toggleRowMenu(hash: string) {
  openRowMenuHash.value = openRowMenuHash.value === hash ? '' : hash
}

function handleAddAction(target: 'discover' | 'search' | 'share') {
  openHeaderMenu.value = ''
  if (target === 'share') {
    emit('open-add-share')
    return
  }
  emit('update:topMode', 'rss')
  panelMode.value = target
}

function manageCustomSources() {
  sourceSubId.value = ''
  closeSubDetail()
  openExtDrawer('rss')
}

defineExpose({ openExtDrawer })

function onSourcesSaved(saved: RSSSubscription, check: boolean) {
  sourceSubId.value = ''
  const sub = subscriptions.value.find(s => s.id === saved.id)
  if (!sub) return
  sourceRevision++
  sub.sources = saved.sources
  sub.updated_at = saved.updated_at
  if (editingSubId.value === sub.id) {
    // The existing workbench must not write the previous selection back on its next save.
    workbench.sources = [...saved.sources]
    searchResult.value = null
    clearSelection()
  }
  pushToast(`已更新「${sub.name}」的检索源${check ? '，正在巡检' : ''}`, 'ok')
  if (check) void checkOneSub(sub)
}

function subLifecycle(sub: RSSSubscription): 'subscribing' | 'incomplete' | 'completed' {
  if (sub.progress?.lifecycle) return sub.progress.lifecycle
  if (sub.last_status === 'completed') return 'completed'
  if (sub.last_status === 'error' || !sub.enabled) return 'incomplete'
  return 'subscribing'
}

const subscribingSubs = computed(() => subscriptions.value.filter(s => subLifecycle(s) === 'subscribing'))
const incompleteSubs = computed(() => subscriptions.value.filter(s => subLifecycle(s) === 'incomplete'))
const completedSubs = computed(() => subscriptions.value.filter(s => subLifecycle(s) === 'completed'))
const activeRssCount = computed(() => subscribingSubs.value.length + incompleteSubs.value.length)
const enabledCustomFeedCount = computed(() => extCustomFeeds.value.filter(f => f.enabled).length)

const visibleTabSubs = computed(() => {
  const base =
    subStatusTab.value === 'incomplete'
      ? incompleteSubs.value
      : subStatusTab.value === 'completed'
        ? completedSubs.value
        : subscribingSubs.value
  const q = subSearchQuery.value.trim().toLowerCase()
  if (!q) return base
  return base.filter(s => {
    return (
      (s.name || '').toLowerCase().includes(q) ||
      (s.query || '').toLowerCase().includes(q) ||
      (s.last_message || '').toLowerCase().includes(q) ||
      (s.progress?.missing_summary || '').toLowerCase().includes(q)
    )
  })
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

function scheduleLine(sub: RSSSubscription): string {
  const sc = sub.schedule
  if (!sc) return ''
  if (sc.mode === 'completed' || sc.mode === 'paused') return sc.reason || ''
  let line = sc.reason || ''
  if (sc.next_check_at && !sc.due) {
    line += ` · 下次搜索 ${formatDateTime(sc.next_check_at)}`
  } else if (sc.due) {
    line += ' · 已到期，下个调度周期内搜索'
  }
  return line
}

function scheduleChipCls(sub: RSSSubscription): string {
  switch (sub.schedule?.mode) {
    case 'smart_waiting':
    case 'smart_tba':
      return 'sched-sleep'
    case 'smart_window':
      return 'sched-active'
    case 'smart_backoff':
    case 'smart_upgrade':
      return 'sched-slow'
    default:
      return 'sched-muted'
  }
}

interface SubRuleChip {
  label: string
  cls: string
  title?: string
}

function subWashLabel(sub: RSSSubscription): string {
  if (!sub.allow_upgrade) return '不洗版'
  return sub.skip_watched_upgrade === false ? '始终高画质洗版' : '仅未看高画质洗版'
}

// Compact chips shown on cards/rows when a subscription has non-default filter or wash locks.
function subFilterChips(sub: RSSSubscription): SubRuleChip[] {
  const chips: SubRuleChip[] = []
  const groups = (sub.groups || []).map(g => g.trim()).filter(Boolean)
  if (groups.length) {
    chips.push({
      label: `压制组: ${groups.join(' / ')}`,
      cls: 'rule-chip-warn',
      title: `仅抓取以下压制组：${groups.join('、')}（可在详情 → 载入调试 中清空）`,
    })
  }
  const inc = (sub.include_keywords || []).map(k => k.trim()).filter(Boolean)
  if (inc.length) {
    chips.push({
      label: `含: ${inc.slice(0, 2).join('、')}${inc.length > 2 ? ` +${inc.length - 2}` : ''}`,
      cls: 'rule-chip-accent',
      title: `必须包含关键词：${inc.join('、')}`,
    })
  }
  if (sub.include_regex?.trim()) {
    chips.push({
      label: `含正则`,
      cls: 'rule-chip-accent',
      title: `必须匹配正则：${sub.include_regex.trim()}`,
    })
  }
  const exc = (sub.exclude_keywords || []).map(k => k.trim()).filter(Boolean)
  if (exc.length) {
    chips.push({
      label: `排: ${exc.slice(0, 2).join('、')}${exc.length > 2 ? ` +${exc.length - 2}` : ''}`,
      cls: 'rule-chip-muted',
      title: `排除关键词：${exc.join('、')}`,
    })
  }
  if (sub.exclude_regex?.trim()) {
    chips.push({
      label: `排正则`,
      cls: 'rule-chip-muted',
      title: `排除正则：${sub.exclude_regex.trim()}`,
    })
  }
  if (sub.allow_upgrade) {
    chips.push({
      label: sub.skip_watched_upgrade === false ? '始终洗版' : '未看洗版',
      cls: 'rule-chip-accent',
      title: subWashLabel(sub),
    })
  }
  if ((sub.source_season || 0) > 0 || (sub.season || 0) > 0 || (sub.episode_offset || 0) !== 0) {
    const parts: string[] = []
    if ((sub.source_season || 0) > 0) parts.push(`源S${String(sub.source_season).padStart(2, '0')}`)
    if ((sub.season || 0) > 0) parts.push(`→S${String(sub.season).padStart(2, '0')}`)
    if ((sub.episode_offset || 0) !== 0) parts.push(`${(sub.episode_offset || 0) > 0 ? '+' : ''}${sub.episode_offset}集`)
    chips.push({
      label: parts.join(' '),
      cls: 'rule-chip-muted mono',
      title: '已配置季号筛选或集数偏移',
    })
  }
  return chips
}

function subFilterChipsPreview(sub: RSSSubscription, max = 2): SubRuleChip[] {
  const all = subFilterChips(sub)
  if (all.length <= max) return all
  const extra = all.slice(max)
  return [
    ...all.slice(0, max),
    {
      label: `+${extra.length} 规则`,
      cls: 'rule-chip-muted',
      title: all.map(c => c.title || c.label).join('；'),
    },
  ]
}

async function onDrawerSubUpdated(saved: RSSSubscription, opts?: { check?: boolean }) {
  sourceRevision++
  const sub = subscriptions.value.find(s => s.id === saved.id)
  if (sub) {
    Object.assign(sub, saved)
  }
  if (editingSubId.value === saved.id) {
    workbench.sources = [...(saved.sources || [])]
    searchResult.value = null
    clearSelection()
  }
  if (opts?.check) {
    await checkOneSub(saved)
    return
  }
  try {
    const r = await rssApi.listSubscriptions()
    subscriptions.value = r.items || []
  } catch {
    // keep optimistic local update
  }
}

async function changeSubDeliveryTarget(sub: RSSSubscription, target: '115' | 'both' | 'cms') {
  busyId.value = sub.id
  try {
    const res = await rssApi.updateSubscription(sub.id, { delivery_target: target })
    Object.assign(sub, res.item)
    const label = target === 'both' ? '双端同步（115+CMS）' : target === 'cms' ? '仅 CMS' : '仅 115-direct'
    pushToast(`已将「${sub.name}」入库目标改为：${label}`, 'ok')
  } catch (err) {
    reportError(err, '切换入库目标失败')
  } finally {
    busyId.value = ''
  }
}

async function toggleSmartSchedule(sub: RSSSubscription) {
  busyId.value = sub.id
  try {
    const res = await rssApi.updateSubscription(sub.id, { smart_schedule: !sub.smart_schedule })
    Object.assign(sub, res.item)
    pushToast(sub.smart_schedule ? '已开启 TMDB 播出日智能排期' : '已改为固定周期巡检', 'ok')
    const r = await rssApi.listSubscriptions()
    subscriptions.value = r.items || []
  } catch (err) {
    reportError(err, '切换排期模式失败')
  } finally {
    busyId.value = ''
  }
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
    const revision = sourceRevision
    const res = await rssApi.listSubscriptions()
    if (revision !== sourceRevision) return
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
  if (e.key === 'Escape' && !sourceSub.value) {
    if (openRowMenuHash.value) {
      openRowMenuHash.value = ''
    } else if (openHeaderMenu.value) {
      openHeaderMenu.value = ''
    } else if (showSaveDrawer.value) {
      showSaveDrawer.value = false
    } else if (subscribeModalTarget.value) {
      subscribeModalTarget.value = null
    } else if (showExtConfig.value) {
      showExtConfig.value = false
    } else if (detailSubId.value && !shareTarget.value) {
      closeSubDetail()
    }
  }
}

onUnmounted(() => {
  cancelDiscoverPrefetch()
  window.removeEventListener('keydown', onKeydown)
  window.removeEventListener('click', closeHeaderMenus)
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

const workbenchFollowsDefaults = computed(() => !!editingSubId.value && followsDefaultSources(workbench))

const activeSourceIds = computed(() =>
  workbenchFollowsDefaults.value ? defaultSourceIds.value : workbench.sources,
)

const activeSourceCount = computed(() => {
  const builtin = activeSourceIds.value.filter(id => builtinSources.value.some(s => s.id === id)).length
  return builtin + (workbench.custom_url.trim() ? 1 : 0)
})

const searchSourceSummary = computed(() => {
  const list = searchResult.value?.source_results || []
  const ok = list.filter(sr => sr.ok).length
  const failed = list.length - ok
  return { total: list.length, ok, failed }
})

interface ActiveFilterChip {
  key: string
  label: string
  warn?: boolean
  clear: () => void
}

const activeFilterChips = computed<ActiveFilterChip[]>(() => {
  const chips: ActiveFilterChip[] = []
  if (workbench.groups.length) {
    chips.push({
      key: 'groups',
      label: `压制组: ${workbench.groups.join(' / ')}`,
      warn: true,
      clear: () => { workbench.groups = [] },
    })
  }
  if (workbench.include_text.trim()) {
    chips.push({
      key: 'inc',
      label: `含: ${workbench.include_text.trim()}`,
      clear: () => { workbench.include_text = '' },
    })
  }
  if (workbench.exclude_text.trim()) {
    chips.push({
      key: 'exc',
      label: `排: ${workbench.exclude_text.trim()}`,
      clear: () => { workbench.exclude_text = '' },
    })
  }
  if (workbench.include_regex.trim()) {
    chips.push({
      key: 'inc_rx',
      label: `含正则: ${workbench.include_regex.trim()}`,
      clear: () => { workbench.include_regex = '' },
    })
  }
  if (workbench.exclude_regex.trim()) {
    chips.push({
      key: 'exc_rx',
      label: `排正则: ${workbench.exclude_regex.trim()}`,
      clear: () => { workbench.exclude_regex = '' },
    })
  }
  if (workbenchWashMode.value !== 'none') {
    chips.push({
      key: 'wash',
      label: workbenchWashMode.value === 'always' ? '始终洗版' : '未看洗版',
      clear: () => {
        workbenchWashMode.value = 'none'
        if (searchResult.value && workbench.tmdb_id > 0) void runSearch()
      },
    })
  }
  if (workbench.exclude_batch) {
    chips.push({
      key: 'batch',
      label: '排除合集',
      clear: () => { workbench.exclude_batch = false },
    })
  }
  if (!workbench.skip_in_library) {
    chips.push({
      key: 'skip_lib',
      label: '显示库内已有',
      clear: () => { workbench.skip_in_library = true },
    })
  }
  if (workbench.source_season > 0 || workbench.season > 0 || workbench.episode_offset !== 0) {
    const parts: string[] = []
    if (workbench.source_season > 0) parts.push(`源S${String(workbench.source_season).padStart(2, '0')}`)
    if (workbench.season > 0) parts.push(`→S${String(workbench.season).padStart(2, '0')}`)
    if (workbench.episode_offset !== 0) parts.push(`${workbench.episode_offset > 0 ? '+' : ''}${workbench.episode_offset}集`)
    chips.push({
      key: 'map',
      label: parts.join(' '),
      clear: () => {
        workbench.source_season = 0
        workbench.season = 0
        workbench.episode_offset = 0
        if (searchResult.value) void runSearch()
      },
    })
  }
  if (workbench.custom_url.trim()) {
    chips.push({
      key: 'custom_url',
      label: '临时 RSS',
      clear: () => { workbench.custom_url = '' },
    })
  }
  const minEp = parseOptNum(epMin.value)
  const maxEp = parseOptNum(epMax.value)
  if (minEp !== null || maxEp !== null) {
    chips.push({
      key: 'ep_range',
      label: `集数: ${minEp ?? 1}–${maxEp ?? '最新'}`,
      clear: () => { epMin.value = ''; epMax.value = '' },
    })
  }
  if (recencyDays.value > 0) {
    chips.push({
      key: 'recency',
      label: recencyDays.value === 1 ? '24 小时内' : `${recencyDays.value} 天内`,
      clear: () => { recencyDays.value = 0 },
    })
  }
  if (resultSourceFilter.value) {
    const srName = searchResult.value?.source_results?.find(s => s.id === resultSourceFilter.value)?.name || resultSourceFilter.value
    chips.push({
      key: 'result_src',
      label: `来源: ${srName}`,
      clear: () => { resultSourceFilter.value = '' },
    })
  }
  if (codecFilter.value) {
    chips.push({ key: 'codec', label: `编码: ${codecFilter.value}`, clear: () => { codecFilter.value = '' } })
  }
  if (hdrFilter.value) {
    chips.push({ key: 'hdr', label: `HDR: ${hdrFilter.value}`, clear: () => { hdrFilter.value = '' } })
  }
  if (fpsFilter.value) {
    chips.push({ key: 'fps', label: `帧率: ${fpsFilter.value}`, clear: () => { fpsFilter.value = '' } })
  }
  if (audioFilter.value) {
    chips.push({ key: 'audio', label: `音频: ${audioFilter.value}`, clear: () => { audioFilter.value = '' } })
  }
  if (onlyVerifiedAlive.value) {
    chips.push({ key: 'alive', label: '仅已验链有效', clear: () => { onlyVerifiedAlive.value = false } })
  }
  return chips
})

function resetWorkbenchFilters() {
  workbench.groups = []
  workbench.include_text = ''
  workbench.exclude_text = ''
  workbench.include_regex = ''
  workbench.exclude_regex = ''
  workbench.channel_filter = 'all'
  workbench.min_resolution = 0
  workbench.exclude_batch = false
  workbench.skip_in_library = true
  workbenchWashMode.value = 'none'
  workbench.source_season = 0
  workbench.season = 0
  workbench.episode_offset = 0
  clearBrowseFilters()
}

function toggleSource(id: string) {
  if (workbenchFollowsDefaults.value) workbench.sources = [...defaultSourceIds.value]
  const idx = workbench.sources.indexOf(id)
  if (idx >= 0) {
    if (editingSubId.value && workbench.sources.length === 1 && !workbench.custom_url.trim()) {
      pushToast('请至少保留一个检索源', 'warn')
      return
    }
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
    if (matched && workbench.include_regex.trim()) {
      try {
        if (!new RegExp(workbench.include_regex.trim(), 'i').test(item.title)) {
          matched = false
          reason = `未匹配包含正则 /${workbench.include_regex.trim()}/`
        }
      } catch {
        // ignore partial regex while typing
      }
    }
    if (matched && workbench.exclude_regex.trim()) {
      try {
        if (new RegExp(workbench.exclude_regex.trim(), 'i').test(item.title)) {
          matched = false
          reason = `命中排除正则 /${workbench.exclude_regex.trim()}/`
        }
      } catch {
        // ignore partial regex while typing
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

type ResultSortMode = 'default' | 'season_ep_asc' | 'season_ep_desc' | 'pack_first' | 'quality_desc' | 'time_desc'
const resultSort = ref<ResultSortMode>('default')
const userPickedSort = ref(false)
const seasonFilter = ref<number>(0)

function itemSeasonNumber(item: RSSSearchItem): number {
  if (item.parsed.season && item.parsed.season > 0) return item.parsed.season
  if (item.parsed.raw_season && item.parsed.raw_season > 0) return item.parsed.raw_season
  if (item.parsed.has_episode || item.parsed.is_season_pack) return 1
  return 0
}

function itemEpRange(item: RSSSearchItem): { season: number; start: number; end: number; hasOrder: boolean } {
  const season = itemSeasonNumber(item)
  const isSeasonPack = Boolean(item.parsed.is_season_pack)
  const rawStart = item.parsed.episode || item.parsed.raw_episode || 0
  const start = isSeasonPack && rawStart === 0 ? 0 : rawStart
  const end = item.parsed.episode_end || item.parsed.raw_episode_end || start
  const hasOrder = season > 0 || start > 0 || isSeasonPack
  return { season, start, end, hasOrder }
}

function itemPubMs(item: RSSSearchItem): number {
  if (!item.pub_date) return 0
  const t = Date.parse(item.pub_date)
  return Number.isFinite(t) ? t : 0
}

const availableSeasons = computed<number[]>(() => {
  const set = new Set<number>()
  for (const it of evaluatedItems.value) {
    const s = itemSeasonNumber(it)
    if (s > 0) set.add(s)
  }
  return [...set].sort((a, b) => a - b)
})

function compareBySeasonEpAsc(a: RSSSearchItem, b: RSSSearchItem): number {
  const ra = itemEpRange(a)
  const rb = itemEpRange(b)
  if (ra.hasOrder !== rb.hasOrder) return ra.hasOrder ? -1 : 1
  if (ra.season !== rb.season) return ra.season - rb.season
  if (ra.start !== rb.start) return ra.start - rb.start
  const spanDiff = (rb.end - rb.start) - (ra.end - ra.start)
  if (spanDiff !== 0) return spanDiff
  const resDiff = (b.parsed.quality?.resolution || 0) - (a.parsed.quality?.resolution || 0)
  if (resDiff !== 0) return resDiff
  if ((a.kind === 'share115') !== (b.kind === 'share115')) return a.kind === 'share115' ? -1 : 1
  return itemPubMs(b) - itemPubMs(a)
}

const hasShareChecks = computed(() => Object.keys(shareCheckMap.value).length > 0)

const availableQualityFacets = computed(() => {
  const codecs = new Set<string>()
  const hdrs = new Set<string>()
  const fpsSet = new Set<string>()
  const audios = new Set<string>()
  for (const it of evaluatedItems.value) {
    const q = it.parsed.quality
    if (q?.codec?.trim()) codecs.add(q.codec.trim())
    if (q?.hdr?.trim()) hdrs.add(q.hdr.trim())
    if (q?.fps?.trim()) fpsSet.add(q.fps.trim())
    if (q?.audio?.trim()) audios.add(q.audio.trim())
  }
  return {
    codecs: [...codecs].sort(),
    hdrs: [...hdrs].sort(),
    fpsList: [...fpsSet].sort(),
    audios: [...audios].sort(),
  }
})

const hasAnyQualityFacet = computed(() => {
  const f = availableQualityFacets.value
  return f.codecs.length > 0 || f.hdrs.length > 0 || f.fpsList.length > 0 || f.audios.length > 0
})

const availableResultSources = computed(() =>
  (searchResult.value?.source_results || []).filter(sr => sr.ok && sr.count > 0),
)

const hasActiveBrowseFilter = computed(() =>
  packFilter.value !== 'all' ||
  parseOptNum(epMin.value) !== null ||
  parseOptNum(epMax.value) !== null ||
  recencyDays.value > 0 ||
  Boolean(resultSourceFilter.value) ||
  Boolean(codecFilter.value) ||
  Boolean(hdrFilter.value) ||
  Boolean(fpsFilter.value) ||
  Boolean(audioFilter.value) ||
  onlyVerifiedAlive.value ||
  seasonFilter.value > 0,
)

const visibleItems = computed(() => {
  let list =
    viewFilter.value === 'all'
      ? evaluatedItems.value
      : viewFilter.value === 'matched'
        ? evaluatedItems.value.filter(i => i.matched)
        : evaluatedItems.value.filter(i => i.actionable)
  if (seasonFilter.value > 0) {
    list = list.filter(i => itemSeasonNumber(i) === seasonFilter.value)
  }
  if (packFilter.value === 'pack') {
    list = list.filter(i => {
      const r = itemEpRange(i)
      return Boolean(i.parsed.is_season_pack || i.parsed.is_batch || r.end > r.start)
    })
  } else if (packFilter.value === 'single') {
    list = list.filter(i => {
      const r = itemEpRange(i)
      return Boolean(!i.parsed.is_season_pack && !i.parsed.is_batch && r.end === r.start && r.start > 0)
    })
  }
  const minEp = parseOptNum(epMin.value)
  const maxEp = parseOptNum(epMax.value)
  if (minEp !== null || maxEp !== null) {
    list = list.filter(i => {
      const isSeasonPack = Boolean(i.parsed.is_season_pack)
      const rawStart = i.parsed.episode || i.parsed.raw_episode || 0
      if (isSeasonPack && rawStart === 0) return true
      if (rawStart <= 0) return false
      const end = Math.max(i.parsed.episode_end || i.parsed.raw_episode_end || rawStart, rawStart)
      if (minEp !== null && end < minEp) return false
      if (maxEp !== null && rawStart > maxEp) return false
      return true
    })
  }
  if (recencyDays.value > 0) {
    const cutoff = Date.now() - recencyDays.value * 86400 * 1000
    list = list.filter(i => {
      const ms = itemPubMs(i)
      return ms > 0 && ms >= cutoff
    })
  }
  if (resultSourceFilter.value) {
    list = list.filter(i => (i.sources || []).includes(resultSourceFilter.value))
  }
  if (codecFilter.value) {
    const want = codecFilter.value.toLowerCase()
    list = list.filter(i => (i.parsed.quality?.codec || '').toLowerCase() === want)
  }
  if (hdrFilter.value) {
    const want = hdrFilter.value.toLowerCase()
    list = list.filter(i => (i.parsed.quality?.hdr || '').toLowerCase() === want)
  }
  if (fpsFilter.value) {
    const want = fpsFilter.value.toLowerCase()
    list = list.filter(i => (i.parsed.quality?.fps || '').toLowerCase() === want)
  }
  if (audioFilter.value) {
    const want = audioFilter.value.toLowerCase()
    list = list.filter(i => (i.parsed.quality?.audio || '').toLowerCase() === want)
  }
  if (onlyVerifiedAlive.value) {
    list = list.filter(i => shareCheckMap.value[i.info_hash]?.alive === true)
  }
  const mode = resultSort.value
  if (mode === 'default') return list
  const copy = [...list]
  copy.sort((a, b) => {
    if (mode === 'season_ep_asc') {
      return compareBySeasonEpAsc(a, b)
    }
    if (mode === 'season_ep_desc') {
      const ra = itemEpRange(a)
      const rb = itemEpRange(b)
      if (ra.hasOrder !== rb.hasOrder) return ra.hasOrder ? -1 : 1
      if (ra.season !== rb.season) return rb.season - ra.season
      if (ra.end !== rb.end) return rb.end - ra.end
      if (ra.start !== rb.start) return rb.start - ra.start
      const resDiff = (b.parsed.quality?.resolution || 0) - (a.parsed.quality?.resolution || 0)
      if (resDiff !== 0) return resDiff
      if ((a.kind === 'share115') !== (b.kind === 'share115')) return a.kind === 'share115' ? -1 : 1
      return itemPubMs(b) - itemPubMs(a)
    }
    if (mode === 'pack_first') {
      const ra = itemEpRange(a)
      const rb = itemEpRange(b)
      const rank = (it: RSSSearchItem, r: ReturnType<typeof itemEpRange>) => {
        if (it.parsed.is_season_pack) return 0
        if (it.parsed.is_batch || r.end > r.start) return 1
        if (r.hasOrder) return 2
        return 3
      }
      const rankDiff = rank(a, ra) - rank(b, rb)
      if (rankDiff !== 0) return rankDiff
      const spanDiff = (rb.end - rb.start) - (ra.end - ra.start)
      if (spanDiff !== 0) return spanDiff
      return compareBySeasonEpAsc(a, b)
    }
    if (mode === 'quality_desc') {
      const resDiff = (b.parsed.quality?.resolution || 0) - (a.parsed.quality?.resolution || 0)
      if (resDiff !== 0) return resDiff
      return compareBySeasonEpAsc(a, b)
    }
    // time_desc
    return itemPubMs(b) - itemPubMs(a)
  })
  return copy
})

watch(
  () => searchResult.value,
  res => {
    seasonFilter.value = 0
    if (!res) {
      resultSort.value = 'default'
      userPickedSort.value = false
      clearBrowseFilters()
      return
    }
    if (!userPickedSort.value) {
      const lib = res.library_summary
      const isEmptyTV = Boolean(lib && lib.tmdb_kind !== 'movie' && (lib.total_episodes || 0) === 0)
      resultSort.value = isEmptyTV ? 'season_ep_asc' : 'default'
    }
  },
  { immediate: true },
)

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
    syncWorkbenchCustomSources(builtinSources.value)
    subscriptions.value = subRes.items || []
    if (!rssPanelInitialized.value && !editingSubId.value && !searchResult.value) {
      if (!subscriptions.value.length) {
        panelMode.value = 'discover'
      } else {
        panelMode.value = 'subs'
      }
      rssPanelInitialized.value = true
    } else {
      rssPanelInitialized.value = true
    }
    if (panelMode.value === 'discover') {
      void loadDiscover()
    } else if (panelMode.value === 'subs') {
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

function syncWorkbenchCustomSources(sources: RSSSourceMeta[]) {
  // Existing subscriptions have their own selection, including the empty follow-defaults list.
  if (editingSubId.value) return
  const validIds = new Set(sources.map(s => s.id))
  workbench.sources = workbench.sources.filter(id => !id.startsWith('rss:') || validIds.has(id))
  for (const id of [...rssKnownCustomSourceIds]) {
    if (!validIds.has(id)) rssKnownCustomSourceIds.delete(id)
  }
  for (const s of sources) {
    if (s.id.startsWith('rss:') && !rssKnownCustomSourceIds.has(s.id)) {
      rssKnownCustomSourceIds.add(s.id)
      if (s.default_enabled && !workbench.sources.includes(s.id)) {
        workbench.sources.push(s.id)
      }
    }
  }
}

function addCustomFeedRow() {
  extCustomFeeds.value.push({
    _key: `cf-${customFeedKeySeq++}`,
    id: '',
    name: '',
    url: '',
    enabled: true,
    default_enabled: true,
    strip_trackers: true,
    has_secret_url: false,
    testing: false,
    health: null,
  })
}

function removeCustomFeedRow(key: string) {
  extCustomFeeds.value = extCustomFeeds.value.filter(f => f._key !== key)
}

async function testCustomFeedRow(feed: EditableCustomFeed) {
  feed.testing = true
  try {
    const res = await rssApi.checkCustomFeed({
      id: feed.id || undefined,
      url: feed.url.trim(),
      strip_trackers: feed.strip_trackers,
    })
    feed.health = res
    if (res.ok) {
      pushToast(
        `${feed.name || '自定义 RSS'} 连通正常：解析 ${res.count} 条（直出 Hash ${res.direct_hash_count} · 按需算 Hash ${res.deferred_count}）`,
        'ok',
      )
    } else {
      pushToast(`测试失败：${res.error || '未知错误'}`, 'danger')
    }
  } catch (err) {
    reportError(err, '测试自定义 RSS 源失败')
  } finally {
    feed.testing = false
  }
}

function applyExtConfig(cfg: RSSExternalSourcesConfig) {
  extForm.pansou_enabled = Boolean(cfg.pansou_enabled)
  extForm.pansou_url = cfg.pansou_url || ''
  extSavedTokens.pansou = Boolean(cfg.pansou_token)
  extForm.pansou_token = ''
  extForm.tg_channels_text = (cfg.tg_channels || []).join(', ')
  extForm.ad_block_text = (cfg.ad_block_words || []).join(', ')
  extCustomFeeds.value = (cfg.custom_feeds || []).map(f => ({
    ...f,
    _key: f.id || `cf-${customFeedKeySeq++}`,
    testing: false,
    health: null,
  }))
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
  extForm.cms_auto_sync_enabled = Boolean(cfg.cms_auto_sync_enabled)
  extForm.cms_jellyfin_url = cfg.cms_jellyfin_url || ''
  extSavedTokens.cmsJFKey = Boolean(cfg.cms_jellyfin_api_key)
  extForm.cms_jellyfin_api_key = ''
  cmsEnabledSaved.value = Boolean(cfg.cms_enabled && (cfg.cms_forward_url || cfg.cms_url))
}

async function saveExternalConfig() {
  extSaving.value = true
  try {
    const customFeedsPayload: RSSCustomFeed[] = extCustomFeeds.value
      .filter(f => f.name.trim() || f.url.trim())
      .map(f => ({
        id: f.id,
        name: f.name.trim(),
        url: f.url.trim(),
        enabled: f.enabled,
        default_enabled: f.default_enabled,
        strip_trackers: f.strip_trackers,
      }))
    const saved = await rssApi.saveConfig({
      pansou_enabled: extForm.pansou_enabled,
      pansou_url: extForm.pansou_url.trim(),
      pansou_token: extForm.pansou_token.trim() || (extSavedTokens.pansou ? '********' : ''),
      tg_channels: splitKeywords(extForm.tg_channels_text),
      custom_feeds: customFeedsPayload,
      ad_block_words: splitKeywords(extForm.ad_block_text),
      cms_enabled: extForm.cms_enabled,
      cms_mode: extForm.cms_mode,
      cms_url: extForm.cms_url.trim(),
      cms_token: extForm.cms_token.trim() || (extSavedTokens.cms ? '********' : ''),
      cms_forward_url: extForm.cms_forward_url.trim(),
      cms_wecom_corp_id: extForm.cms_wecom_corp_id.trim(),
      cms_wecom_token: extForm.cms_wecom_token.trim() || (extSavedTokens.cmsWeComToken ? '********' : ''),
      cms_wecom_aes_key: extForm.cms_wecom_aes_key.trim() || (extSavedTokens.cmsWeComAESKey ? '********' : ''),
      cms_auto_sync_enabled: extForm.cms_auto_sync_enabled,
      cms_jellyfin_url: extForm.cms_jellyfin_url.trim(),
      cms_jellyfin_api_key: extForm.cms_jellyfin_api_key.trim() || (extSavedTokens.cmsJFKey ? '********' : ''),
    })
    applyExtConfig(saved)
    const srcRes = await rssApi.sources()
    builtinSources.value = srcRes.sources || []
    syncWorkbenchCustomSources(builtinSources.value)
    const customCnt = (saved.custom_feeds || []).filter(f => f.enabled).length
    pushToast(
      `已保存配置（PanSou ${saved.pansou_enabled ? '已启用' : '已关闭'} · TG ${saved.tg_channels.length} 个 · 常驻 RSS ${customCnt} 个 · CMS ${saved.cms_enabled ? '已启用' : '未启用'}）`,
      'ok',
    )
  } catch (err) {
    reportError(err, '保存外部源与常驻 RSS 配置失败')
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

async function testCMSJellyfinConn() {
  cmsJFChecking.value = true
  try {
    const res = await rssApi.checkCMSJellyfin({
      url: extForm.cms_jellyfin_url.trim(),
      api_key: extForm.cms_jellyfin_api_key.trim() || (extSavedTokens.cmsJFKey ? '********' : ''),
    })
    cmsJFHealth.value = res
    if (res.ok) {
      pushToast(res.message || 'CMS Jellyfin 连通正常', 'ok')
    } else {
      pushToast(`CMS Jellyfin 连接失败：${res.error || '未知错误'}`, 'danger')
    }
  } catch (err) {
    reportError(err, '检测 CMS Jellyfin 连通失败')
  } finally {
    cmsJFChecking.value = false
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

function clearSearchBindingState() {
  workbench.tmdb_id = 0
  workbench.tmdb_title = ''
  workbench.tmdb_kind = ''
  workbench.source_season = 0
  workbench.season = 0
  workbench.episode_offset = 0
  workbench.groups = []
  workbench.include_regex = ''
  workbench.exclude_regex = ''
  saveForm.name = ''
  userUnboundTmdb.value = false
  showTmdbPicker.value = false
  clearBrowseFilters()
}

const editingSubQueryMismatch = computed(() => {
  if (!editingSubId.value) return false
  const q = workbench.query.trim()
  return Boolean(q && lastSearchedQuery.value && q !== lastSearchedQuery.value)
})

async function searchAsNewTitle() {
  cancelEditSub(true)
  await runSearch()
}

async function runSearch() {
  const q = workbench.query.trim()
  if (!q && !workbench.custom_url.trim() && !hasSelectedCustomFeed.value) {
    pushToast('请输入剧名/片名关键字、勾选常驻自定义 RSS 源，或填写自定义 RSS 链接', 'warn')
    return
  }
  // Whenever user switches to a different keyword (outside editing a saved subscription),
  // clear stale TMDB binding, season/offset rules, and group filters from the previous title!
  if (
    !editingSubId.value &&
    q &&
    ((lastSearchedQuery.value && q !== lastSearchedQuery.value) ||
      (!lastSearchedQuery.value && workbench.tmdb_id > 0))
  ) {
    clearSearchBindingState()
  }
  if (!editingSubId.value) {
    lastSearchedQuery.value = q
  }
  searching.value = true
  try {
    const autoMatch = Boolean(q && workbench.tmdb_id === 0 && !userUnboundTmdb.value)
    const res = await rssApi.search({
      query: q,
      sources: workbench.sources,
      custom_url: workbench.custom_url.trim() || undefined,
      include_keywords: splitKeywords(workbench.include_text),
      exclude_keywords: splitKeywords(workbench.exclude_text),
      include_regex: workbench.include_regex.trim() || undefined,
      exclude_regex: workbench.exclude_regex.trim() || undefined,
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
  const selectedFeedNames = builtinSources.value
    .filter(s => s.id.startsWith('rss:') && workbench.sources.includes(s.id))
    .map(s => s.name)
  const base =
    workbench.tmdb_title ||
    workbench.query.trim() ||
    (selectedFeedNames.length ? selectedFeedNames.join(' + ') : 'RSS 追更')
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

function canSendToQB(item: RSSSearchItem): boolean {
  if (!qbEnabledSaved.value) return false
  if (item.kind === 'share115') return false
  const m = (item.magnet || '').trim().toLowerCase()
  if (m.startsWith('ed2k://')) return false
  return Boolean(item.info_hash || m)
}

async function submitSelectedToQB(single?: RSSSearchItem) {
  const rawTargets = single ? [single] : evaluatedItems.value.filter(it => selectedSet.value.has(it.info_hash))
  const targets = rawTargets.filter(canSendToQB)
  if (!targets.length) {
    pushToast('所选条目中没有可交给 qBittorrent 的 PT 种子或磁力链接', 'warn')
    return
  }
  submittingQB.value = true
  try {
    const res = await rssApi.submitQB({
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
    pushToast(
      `已提交 ${res.submitted} 条任务至 qBittorrent（标签 ${qbTagSaved.value}），下完自动上传 115 入库`,
      'ok',
    )
    if (!single) {
      selectedHashes.value = []
    }
  } catch (err) {
    reportError(err, '提交至 qBittorrent 失败')
  } finally {
    submittingQB.value = false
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
  if (!workbench.query.trim() && !workbench.custom_url.trim() && !hasSelectedCustomFeed.value) {
    pushToast('请先输入关键字、勾选常驻自定义 RSS 源或填写自定义 RSS 地址', 'warn')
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
        include_regex: workbench.include_regex.trim(),
        exclude_regex: workbench.exclude_regex.trim(),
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
      cancelEditSub()
    } else {
      const res = await rssApi.createSubscription({
        name: saveForm.name.trim() || buildSuggestedName(),
        query: workbench.query.trim(),
        sources: [...workbench.sources],
        custom_url: workbench.custom_url.trim() || undefined,
        include_keywords: splitKeywords(workbench.include_text),
        exclude_keywords: splitKeywords(workbench.exclude_text),
        include_regex: workbench.include_regex.trim() || undefined,
        exclude_regex: workbench.exclude_regex.trim() || undefined,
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
      const targetText =
        saveForm.delivery_target === 'cms'
          ? '推送至 CMS'
          : saveForm.delivery_target === 'both'
            ? '双端同步（115 入库 + 校验同步 CMS）'
            : '提交 115 入库'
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
  workbench.include_regex = sub.include_regex || ''
  workbench.exclude_regex = sub.exclude_regex || ''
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
  saveForm.delivery_target =
    sub.delivery_target === 'cms' || sub.delivery_target === 'both' ? sub.delivery_target : '115'
  saveForm.interval_minutes = sub.interval_minutes || 60
  showSaveDrawer.value = false
  pushToast(`已载入「${sub.name}」到搜索调试台，修改后可保存更新`, 'info')
  await runSearch()
}

function cancelEditSub(resetBinding = false) {
  if (workbenchFollowsDefaults.value) workbench.sources = [...defaultSourceIds.value]
  const queryChanged = Boolean(
    workbench.query.trim() && lastSearchedQuery.value && workbench.query.trim() !== lastSearchedQuery.value,
  )
  editingSubId.value = ''
  showSaveDrawer.value = false
  if (resetBinding || queryChanged) {
    clearSearchBindingState()
    lastSearchedQuery.value = ''
    searchResult.value = null
    selectedHashes.value = []
    showSourceDiagnostics.value = false
  }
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
  window.addEventListener('click', closeHeaderMenus)
  void loadInitial()
  void qbApi
    .getConfig()
    .then(cfg => {
      qbEnabledSaved.value = Boolean(cfg.enabled && cfg.url)
      qbTagSaved.value = cfg.tag || '115-direct'
    })
    .catch(() => {})
})
</script>

<template>
  <div class="rss-stack">
    <!-- Unified Single-Row Mode & Action Bar (Scheme A) -->
    <div class="rss-mode-bar">
      <div class="sub-seg-bar rss-top-seg" role="tablist">
        <button
          type="button"
          role="tab"
          class="sub-seg-btn"
          :class="{ active: props.topMode === 'rss' && panelMode === 'subs' }"
          @click="selectTopView('subs')"
        >
          <Rss :size="13" />
          <span>我的订阅</span>
          <span v-if="activeRssCount > 0" class="seg-cnt num">{{ activeRssCount }}</span>
        </button>
        <button
          type="button"
          role="tab"
          class="sub-seg-btn"
          :class="{ active: props.topMode === 'share' }"
          @click="selectTopView('share')"
        >
          <Link2 :size="13" />
          <span>115 分享</span>
          <span v-if="props.shareCount > 0" class="seg-cnt num">{{ props.shareCount }}</span>
        </button>
        <button
          type="button"
          role="tab"
          class="sub-seg-btn"
          :class="{ active: props.topMode === 'rss' && panelMode === 'discover' }"
          @click="selectTopView('discover')"
        >
          <Compass :size="13" />
          <span>发现</span>
        </button>
        <button
          type="button"
          role="tab"
          class="sub-seg-btn"
          :class="{ active: props.topMode === 'rss' && panelMode === 'search' }"
          @click="selectTopView('search')"
        >
          <Search :size="13" />
          <span>{{ editingSubId ? '调试规则' : '资源直搜' }}</span>
        </button>
      </div>

      <div class="page-actions rss-top-actions" @click.stop>
        <button type="button" class="btn btn-sm" @click="openExtDrawer('rss')">
          <Settings2 :size="13" />
          <span>外部源</span>
          <span v-if="enabledCustomFeedCount > 0" class="seg-cnt num">{{ enabledCustomFeedCount }}</span>
        </button>

        <div class="hdr-menu-wrap">
          <button type="button" class="btn btn-sm" @click="toggleHeaderMenu('maint')">
            <RefreshCw :size="13" :class="{ spin: checkingAll || syncingOffline || props.shareCheckingAll }" />
            <span>维护</span>
            <ChevronDown :size="13" />
          </button>
          <div v-if="openHeaderMenu === 'maint'" class="hdr-dropdown" role="menu">
            <button
              type="button"
              class="hdr-drop-item"
              role="menuitem"
              :disabled="!canWrite || checkingAll || !activeRssCount"
              @click="openHeaderMenu = ''; checkAllSubs()"
            >
              <RefreshCw :size="14" :class="{ spin: checkingAll }" />
              <span><strong>巡检全部 RSS 订阅</strong><small>核对订阅中与未完成的聚合追更</small></span>
            </button>
            <button
              v-if="props.shareCount > 0"
              type="button"
              class="hdr-drop-item"
              role="menuitem"
              :disabled="!canWrite || props.shareCheckingAll"
              @click="openHeaderMenu = ''; emit('check-all-shares')"
            >
              <Link2 :size="14" />
              <span><strong>巡检全部 115 分享</strong><small>检查固定分享链接是否有新增集数</small></span>
            </button>
            <button
              type="button"
              class="hdr-drop-item"
              role="menuitem"
              :disabled="!canWrite || syncingOffline"
              @click="openHeaderMenu = ''; triggerSyncOffline()"
            >
              <CloudDownload :size="14" :class="{ spin: syncingOffline }" />
              <span><strong>同步离线下载进度</strong><small>拉取最新 115 云离线状态</small></span>
            </button>
            <button
              type="button"
              class="hdr-drop-item"
              role="menuitem"
              @click="openExtDrawer('webhook')"
            >
              <Webhook :size="14" />
              <span><strong>外部 Webhook 接入</strong><small>管理第三方自动投递入口与 Token</small></span>
            </button>
          </div>
        </div>

        <div class="hdr-menu-wrap">
          <button type="button" class="btn btn-primary btn-sm" @click="toggleHeaderMenu('add')">
            <Plus :size="14" />
            <span>新增追更</span>
            <ChevronDown :size="13" />
          </button>
          <div v-if="openHeaderMenu === 'add'" class="hdr-dropdown" role="menu">
            <button type="button" class="hdr-drop-item" role="menuitem" @click="handleAddAction('discover')">
              <Compass :size="14" />
              <span><strong>从 TMDB / 豆瓣发现</strong><small>选定作品与季号，后台自动搜源</small></span>
            </button>
            <button type="button" class="hdr-drop-item" role="menuitem" @click="handleAddAction('search')">
              <Search :size="14" />
              <span><strong>关键字资源直搜</strong><small>按画质与压制组精准建立追更规则</small></span>
            </button>
            <button type="button" class="hdr-drop-item" role="menuitem" @click="handleAddAction('share')">
              <Link2 :size="14" />
              <span><strong>粘贴 115 分享链接</strong><small>监控固定分享文件夹增量更新</small></span>
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- 115 Fixed Share Subscriptions Slot -->
    <slot v-if="props.topMode === 'share'" name="share" />

    <template v-else>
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
    <section v-if="panelMode === 'search'" class="card sw-shell">
      <!-- Compact Editing Banner (only when debugging an existing subscription) -->
      <div v-if="editingSubId" class="sw-editing-bar" :class="{ warn: editingSubQueryMismatch }">
        <span>
          <SlidersHorizontal :size="13" />
          <template v-if="editingSubQueryMismatch">
            当前仍在调试<strong>{{ saveForm.name ? `「${saveForm.name}」` : '旧订阅' }}</strong>，TMDB 不会自动更换。
          </template>
          <template v-else>
            正在调试已保存的订阅规则<strong>{{ saveForm.name ? `「${saveForm.name}」` : '' }}</strong>
          </template>
        </span>
        <div style="display: flex; align-items: center; gap: 6px; flex-shrink: 0">
          <button v-if="editingSubQueryMismatch" type="button" class="btn btn-primary btn-sm" @click="searchAsNewTitle">
            <Search :size="12" /> 按新片搜索
          </button>
          <button type="button" class="btn btn-sm" @click="cancelEditSub(false)">
            <X :size="13" /> 退出编辑
          </button>
        </div>
      </div>

      <!-- Row 1: Single Dominant Search Bar -->
      <form class="sw-search-bar" @submit.prevent="runSearch">
        <div class="search-input-wrap">
          <Search :size="16" class="search-icon" />
          <input
            v-model="workbench.query"
            class="input search-input"
            placeholder="输入剧名 / 国漫 / 番名关键字，例如：沧元图、凡人修仙传、仙逆…"
          />
        </div>
        <button
          type="button"
          class="btn sw-toggle-btn"
          :class="{ active: showSourcesTray }"
          @click="showSourcesTray = !showSourcesTray; if (showSourcesTray) showFilterTray = false"
        >
          <Rss :size="14" />
          <span>检索源</span>
          <span class="sw-count num">{{ activeSourceCount }}/{{ builtinSources.length }}</span>
          <ChevronDown :size="13" class="sw-chevron" :class="{ open: showSourcesTray }" />
        </button>
        <button type="submit" class="btn btn-primary sw-submit-btn" :disabled="searching">
          <RefreshCw v-if="searching" :size="14" class="spin" />
          <Search v-else :size="14" />
          {{ searching ? '搜索中…' : '聚合搜索' }}
        </button>
      </form>

      <!-- Collapsible Sources Tray (includes optional custom RSS URL) -->
      <div v-if="showSourcesTray" class="sw-tray">
        <div class="sw-tray-head">
          <strong>{{ workbenchFollowsDefaults ? '检索源（当前跟随默认，点击可自定义）' : '选择参与聚合搜索的检索源' }}</strong>
          <button type="button" class="btn btn-sm btn-ghost btn-icon" @click="showSourcesTray = false"><X :size="13" /></button>
        </div>
        <div class="pill-group">
          <button
            v-for="src in builtinSources"
            :key="src.id"
            type="button"
            class="filter-pill"
            :class="{ active: activeSourceIds.includes(src.id) }"
            :title="src.description"
            @click="toggleSource(src.id)"
          >
            {{ src.name }}
          </button>
        </div>
        <label class="sw-custom-url">
          <Link2 :size="13" />
          <input
            v-model="workbench.custom_url"
            class="input mono sw-url-input"
            placeholder="可选：临时 RSS / Atom 链接（例如 https://example.com/rss.xml）"
          />
        </label>
      </div>

      <!-- Row 2: Slim Inline Quick-Filter & TMDB Strip -->
      <div class="sw-quick-bar">
        <div class="sw-seg" role="group" aria-label="资源通道">
          <button type="button" class="sw-seg-btn" :class="{ active: workbench.channel_filter === 'all' }" @click="workbench.channel_filter = 'all'">全部</button>
          <button type="button" class="sw-seg-btn" :class="{ active: workbench.channel_filter === 'share115' }" @click="workbench.channel_filter = 'share115'">115 秒存</button>
          <button type="button" class="sw-seg-btn" :class="{ active: workbench.channel_filter === 'magnet' }" @click="workbench.channel_filter = 'magnet'">磁力离线</button>
        </div>

        <div class="sw-seg" role="group" aria-label="最低画质">
          <button
            v-for="opt in resolutionOptions"
            :key="opt.value"
            type="button"
            class="sw-seg-btn"
            :class="{ active: workbench.min_resolution === opt.value }"
            @click="workbench.min_resolution = opt.value"
          >
            {{ opt.value === 0 ? '不限' : opt.value === 2160 ? '4K' : `${opt.value}P+` }}
          </button>
        </div>

        <div class="sw-seg" role="group" aria-label="资源形态">
          <button type="button" class="sw-seg-btn" :class="{ active: packFilter === 'all' }" @click="packFilter = 'all'">全部形态</button>
          <button type="button" class="sw-seg-btn" :class="{ active: packFilter === 'pack' }" @click="packFilter = 'pack'">全季·合集</button>
          <button type="button" class="sw-seg-btn" :class="{ active: packFilter === 'single' }" @click="packFilter = 'single'">仅单集</button>
        </div>

        <!-- Inline TMDB Binding Pill -->
        <div class="sw-tmdb-pill">
          <template v-if="workbench.tmdb_id > 0">
            <Tv v-if="workbench.tmdb_kind === 'tv'" :size="12" />
            <Film v-else :size="12" />
            <span class="sw-tmdb-name" :title="`${workbench.tmdb_kind}:${workbench.tmdb_id}`">
              {{ workbench.tmdb_title || `#${workbench.tmdb_id}` }}
            </span>
            <span v-if="searchResult?.library_summary" class="sw-tmdb-lib">
              <template v-if="searchResult.library_summary.tmdb_kind === 'movie'">
                {{ searchResult.library_summary.has_movie ? '库内已有' : '未收录' }}
              </template>
              <template v-else>库内 {{ searchResult.library_summary.total_episodes }} 集</template>
            </span>
            <button type="button" class="sw-mini-action" :disabled="tmdbLookupBusy" @click="lookupTMDB">换</button>
            <button type="button" class="sw-mini-action" title="解除 TMDB 绑定" @click="clearTMDB"><X :size="12" /></button>
          </template>
          <template v-else>
            <select v-model="workbench.tmdb_kind" class="sw-kind-select" aria-label="媒体类型">
              <option value="">自动</option>
              <option value="tv">剧集</option>
              <option value="movie">电影</option>
            </select>
            <button type="button" class="sw-mini-action accent" :disabled="tmdbLookupBusy" @click="lookupTMDB">
              <Sparkles :size="12" /> {{ tmdbLookupBusy ? '匹配中…' : '绑定 TMDB' }}
            </button>
          </template>
        </div>

        <button
          type="button"
          class="btn btn-sm sw-filter-toggle"
          :class="{ active: showFilterTray || activeFilterChips.length > 0 }"
          @click="showFilterTray = !showFilterTray; if (showFilterTray) showSourcesTray = false"
        >
          <Filter :size="13" />
          <span>筛选规则</span>
          <span v-if="activeFilterChips.length" class="sw-count num">{{ activeFilterChips.length }}</span>
          <ChevronDown :size="13" class="sw-chevron" :class="{ open: showFilterTray }" />
        </button>
      </div>

      <!-- Active Non-Default Filter Summary Chips -->
      <div v-if="activeFilterChips.length && !showFilterTray" class="sw-active-chips">
        <button
          v-for="chip in activeFilterChips"
          :key="chip.key"
          type="button"
          class="sw-active-chip"
          :class="{ warn: chip.warn }"
          :title="`点击移除：${chip.label}`"
          @click="chip.clear()"
        >
          <span>{{ chip.label }}</span>
          <X :size="11" />
        </button>
        <button type="button" class="link-btn" style="font-size: 11.5px" @click="resetWorkbenchFilters">重置</button>
      </div>

      <!-- Collapsible Advanced Filter Tray -->
      <div v-if="showFilterTray" class="sw-tray sw-filter-tray">
        <div class="sw-tray-head">
          <strong>订阅规则与即时筛选（0ms 生效，无需重新搜索）</strong>
          <div style="display: flex; align-items: center; gap: 8px">
            <button v-if="activeFilterChips.length || packFilter !== 'all'" type="button" class="link-btn" style="font-size: 12px" @click="resetWorkbenchFilters">重置全部</button>
            <button type="button" class="btn btn-sm btn-ghost btn-icon" @click="showFilterTray = false"><X :size="13" /></button>
          </div>
        </div>

        <div class="sw-tray-group-label">订阅规则（保存追更订阅时一并生效）</div>

        <div v-if="searchResult?.groups?.length" class="sw-tray-section">
          <span class="sw-tray-label">压制组</span>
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
            <button v-if="workbench.groups.length" type="button" class="filter-pill clear" @click="workbench.groups = []">
              清空
            </button>
          </div>
        </div>

        <div class="kw-grid">
          <label class="field">
            <span class="field-label">必须包含关键词（逗号分隔，支持 /正则/）</span>
            <input v-model="workbench.include_text" class="input" placeholder="例如：4K, HEVC 或 /10Bit|HDR/" />
          </label>
          <label class="field">
            <span class="field-label">排除关键词（命中即过滤，支持 /正则/）</span>
            <input v-model="workbench.exclude_text" class="input" placeholder="例如：720P, 繁中, BIG5" />
          </label>
          <label class="field">
            <span class="field-label">包含正则（可选，同步保存至订阅）</span>
            <input v-model="workbench.include_regex" class="input mono" placeholder="例如：S01E(0[1-9]|1[0-2])" />
          </label>
          <label class="field">
            <span class="field-label">排除正则（可选，同步保存至订阅）</span>
            <input v-model="workbench.exclude_regex" class="input mono" placeholder="例如：\\b(CAM|TS)\\b" />
          </label>
        </div>

        <div class="sw-tray-bottom">
          <div class="sw-tray-toggles">
            <label class="check-inline">
              <input v-model="workbench.exclude_batch" type="checkbox" />
              排除合集/全集
            </label>
            <label class="check-inline">
              <input v-model="workbench.skip_in_library" type="checkbox" />
              跳过库中已有集
            </label>
            <label class="inline-mini" title="按订阅独立决定洗版策略（默认不覆盖；开启后仅在画质严格更高时替换旧版）">
              <span>洗版策略</span>
              <select
                v-model="workbenchWashMode"
                class="select mini-select"
                @change="searchResult && workbench.tmdb_id > 0 && runSearch()"
              >
                <option value="none">不洗版</option>
                <option value="unwatched">仅未看高画质</option>
                <option value="always">始终高画质</option>
              </select>
            </label>
          </div>

          <div v-if="workbench.tmdb_id > 0 && workbench.tmdb_kind === 'tv'" class="sw-map-inputs">
            <label class="inline-mini">
              <span>只抓源季</span>
              <input
                v-model.number="workbench.source_season"
                type="number"
                min="0"
                max="50"
                class="input mini-num mono"
                @change="searchResult && runSearch()"
              />
            </label>
            <label class="inline-mini">
              <span>映射TMDB季</span>
              <input
                v-model.number="workbench.season"
                type="number"
                min="0"
                max="50"
                class="input mini-num mono"
                @change="searchResult && runSearch()"
              />
            </label>
            <label class="inline-mini">
              <span>集数偏移</span>
              <input
                v-model.number="workbench.episode_offset"
                type="number"
                min="-500"
                max="2000"
                class="input mini-num mono"
                @change="searchResult && runSearch()"
              />
            </label>
          </div>
        </div>

        <div class="sw-tray-divider" />
        <div class="sw-tray-group-label">本次浏览筛选（仅过滤当前结果，不影响订阅规则）</div>

        <div class="sw-browse-grid">
          <div class="sw-tray-section">
            <span class="sw-tray-label">集数区间（按覆盖范围匹配）</span>
            <div class="sw-ep-range">
              <span>第</span>
              <input v-model="epMin" type="number" min="1" class="input mini-num mono" placeholder="起" />
              <span>至</span>
              <input v-model="epMax" type="number" min="1" class="input mini-num mono" placeholder="止" />
              <span>集</span>
              <button v-if="epMin !== '' || epMax !== ''" type="button" class="link-btn" style="font-size: 11.5px" @click="epMin = ''; epMax = ''">清空</button>
            </div>
          </div>

          <div class="sw-tray-section">
            <span class="sw-tray-label">发布时间</span>
            <div class="pill-group">
              <button
                v-for="r in recencyOptions"
                :key="r.value"
                type="button"
                class="filter-pill sw-pill-sm"
                :class="{ active: recencyDays === r.value }"
                @click="recencyDays = r.value"
              >
                {{ r.label }}
              </button>
            </div>
          </div>

          <div v-if="availableResultSources.length > 1 || hasShareChecks" class="sw-tray-section sw-browse-wide">
            <div class="sw-tray-toggles">
              <label v-if="availableResultSources.length > 1" class="inline-mini">
                <span>结果来源</span>
                <select v-model="resultSourceFilter" class="select mini-select">
                  <option value="">全部来源</option>
                  <option v-for="sr in availableResultSources" :key="sr.id" :value="sr.id">{{ sr.name }} ({{ sr.count }})</option>
                </select>
              </label>
              <label v-if="hasShareChecks" class="check-inline">
                <input v-model="onlyVerifiedAlive" type="checkbox" />
                仅看已验链有效的 115 链接
              </label>
            </div>
          </div>
        </div>

        <div v-if="hasAnyQualityFacet" class="sw-quality-facets">
          <div v-if="availableQualityFacets.codecs.length" class="sw-facet-row">
            <span class="sw-tray-label">编码</span>
            <div class="pill-group">
              <button
                v-for="c in availableQualityFacets.codecs"
                :key="c"
                type="button"
                class="filter-pill sw-pill-sm mono"
                :class="{ active: codecFilter === c }"
                @click="codecFilter = codecFilter === c ? '' : c"
              >{{ c }}</button>
            </div>
          </div>
          <div v-if="availableQualityFacets.hdrs.length" class="sw-facet-row">
            <span class="sw-tray-label">HDR</span>
            <div class="pill-group">
              <button
                v-for="h in availableQualityFacets.hdrs"
                :key="h"
                type="button"
                class="filter-pill sw-pill-sm mono"
                :class="{ active: hdrFilter === h }"
                @click="hdrFilter = hdrFilter === h ? '' : h"
              >{{ h }}</button>
            </div>
          </div>
          <div v-if="availableQualityFacets.fpsList.length" class="sw-facet-row">
            <span class="sw-tray-label">帧率</span>
            <div class="pill-group">
              <button
                v-for="f in availableQualityFacets.fpsList"
                :key="f"
                type="button"
                class="filter-pill sw-pill-sm mono"
                :class="{ active: fpsFilter === f }"
                @click="fpsFilter = fpsFilter === f ? '' : f"
              >{{ f }}</button>
            </div>
          </div>
          <div v-if="availableQualityFacets.audios.length" class="sw-facet-row">
            <span class="sw-tray-label">音频</span>
            <div class="pill-group">
              <button
                v-for="a in availableQualityFacets.audios"
                :key="a"
                type="button"
                class="filter-pill sw-pill-sm mono"
                :class="{ active: audioFilter === a }"
                @click="audioFilter = audioFilter === a ? '' : a"
              >{{ a }}</button>
            </div>
          </div>
        </div>
      </div>

      <!-- TMDB Candidates Picker -->
      <div v-if="showTmdbPicker && tmdbCandidates.length" class="tmdb-picker">
        <div class="tmdb-picker-head">
          <span>选择要绑定的 TMDB 作品（用于库内去重 &amp; 精准整理）</span>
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

      <!-- Compact Alignment Notice (only when relevant) -->
      <div v-if="searchResult?.auto_align?.length" class="sw-align-strip ok">
        <Sparkles :size="13" />
        <span>已自动校准：</span>
        <span v-for="m in searchResult.auto_align" :key="`${m.source_season}-${m.target_season}`" class="mono">
          源S{{ String(m.source_season).padStart(2, '0') }}→S{{ String(m.target_season).padStart(2, '0') }} ({{ m.episode_offset >= 0 ? '+' : '' }}{{ m.episode_offset }}，{{ m.matched_count }}/{{ m.total_dated }})
        </span>
      </div>
      <div v-else-if="alignSuggestion && (alignSuggestion.mismatch || workbench.episode_offset !== 0 || workbench.season > 0)" class="sw-align-strip warn">
        <span>
          RSS 最新 <code class="mono">{{ alignSuggestion.rawLabel }}</code> · 本地库最新
          <code class="mono">S{{ String(alignSuggestion.libSeason).padStart(2, '0') }}E{{ String(alignSuggestion.libMaxEp).padStart(2, '0') }}</code>
        </span>
        <div class="sw-align-btns">
          <button type="button" class="btn btn-sm" @click="applyAlign(alignSuggestion.libSeason, alignSuggestion.rawSeason, alignSuggestion.sameOffset)">
            同集 ({{ alignSuggestion.sameOffset >= 0 ? '+' : '' }}{{ alignSuggestion.sameOffset }})
          </button>
          <button type="button" class="btn btn-sm" @click="applyAlign(alignSuggestion.libSeason, alignSuggestion.rawSeason, alignSuggestion.nextOffset)">
            下一集 ({{ alignSuggestion.nextOffset >= 0 ? '+' : '' }}{{ alignSuggestion.nextOffset }})
          </button>
        </div>
      </div>

      <!-- Live Search Results -->
      <div v-if="searchResult" class="sw-results">
        <div class="sw-results-bar">
          <div class="sw-results-left">
            <div class="sw-seg" role="tablist">
              <button type="button" class="sw-seg-btn" :class="{ active: viewFilter === 'actionable' }" @click="viewFilter = 'actionable'">
                新集 <span class="num">{{ liveStats.actionable }}</span>
              </button>
              <button type="button" class="sw-seg-btn" :class="{ active: viewFilter === 'matched' }" @click="viewFilter = 'matched'">
                命中 <span class="num">{{ liveStats.matched }}</span>
              </button>
              <button type="button" class="sw-seg-btn" :class="{ active: viewFilter === 'all' }" @click="viewFilter = 'all'">
                全部 <span class="num">{{ liveStats.total }}</span>
              </button>
            </div>
            <select
              v-if="availableSeasons.length > 1"
              v-model.number="seasonFilter"
              class="select mini-select sw-sort-select"
              aria-label="按季筛选"
            >
              <option :value="0">全部季 ({{ availableSeasons.length }})</option>
              <option v-for="s in availableSeasons" :key="s" :value="s">第 {{ s }} 季</option>
            </select>
            <select
              v-model="resultSort"
              class="select mini-select sw-sort-select"
              aria-label="结果排序"
              title="按季集、合集包、画质或发布时间排序（库内 0 集剧集默认按季集升序）"
              @change="userPickedSort = true"
            >
              <option value="default">默认排序</option>
              <option value="season_ep_asc">按季/集升序</option>
              <option value="season_ep_desc">按季/集降序</option>
              <option value="pack_first">全季/合集优先</option>
              <option value="quality_desc">画质最高优先</option>
              <option value="time_desc">最新发布优先</option>
            </select>
            <button
              type="button"
              class="sw-src-summary"
              :class="{ warn: searchSourceSummary.failed > 0 }"
              :title="showSourceDiagnostics ? '收起源耗时详情' : '查看各检索源耗时与错误'"
              @click="showSourceDiagnostics = !showSourceDiagnostics"
            >
              <span>{{ searchSourceSummary.ok }}/{{ searchSourceSummary.total }} 源正常</span>
              <span v-if="searchSourceSummary.failed > 0">· {{ searchSourceSummary.failed }} 失败</span>
              <ChevronDown :size="12" class="sw-chevron" :class="{ open: showSourceDiagnostics }" />
            </button>
            <button
              type="button"
              class="link-btn"
              style="font-size: 12px"
              title="清空本次搜索结果"
              @click="searchResult = null; selectedHashes = []; lastSearchedQuery = ''; showSourceDiagnostics = false; if (!editingSubId) clearSearchBindingState()"
            >
              清空
            </button>
            <span v-if="hasActiveBrowseFilter" class="sw-muted" style="font-size: 11.5px">
              显示 {{ visibleItems.length }} 条
            </span>
          </div>

          <div class="sw-results-right">
            <button
              v-if="share115Count > 0"
              type="button"
              class="btn btn-sm"
              title="批量检测前 30 条 115 分享链接是否有效"
              :disabled="checkingShares"
              @click="checkSharesValidity"
            >
              <ShieldCheck :size="13" />
              {{ checkingShares ? '检测中…' : `验链 (${Math.min(share115Count, 30)})` }}
            </button>
            <button type="button" class="btn btn-sm" :disabled="!liveStats.actionable" @click="selectAllActionable">
              <Check :size="13" /> 全选新集
            </button>
            <button type="button" class="btn btn-primary btn-sm" :disabled="!canWrite" @click="openSaveDrawer">
              <Plus :size="13" /> {{ editingSubId ? '更新订阅规则' : '保存追更订阅' }}
            </button>
          </div>
        </div>

        <!-- Expandable Source Latency / Error Diagnostics -->
        <div v-if="showSourceDiagnostics" class="source-status-bar">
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

        <!-- Slim New-Show Catch-Up Hint -->
        <div v-if="isEmptyLibraryShow && visibleItems.length" class="sw-guide-line">
          <Sparkles :size="13" />
          <span>媒体库尚未收录此剧：无需手动勾选，直接点「<strong>保存追更订阅</strong>」即可自动补齐缺失集并持续追新。</span>
        </div>

        <!-- Clean 2-Line Scannable Result List -->
        <div v-if="visibleItems.length" class="sw-result-list">
          <div
            v-for="(item, idx) in visibleItems"
            :key="item.info_hash"
            class="sw-row"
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

            <div class="sw-row-main">
              <div class="sw-row-title" :title="item.title">{{ item.title }}</div>
              <div class="sw-row-meta">
                <span v-if="item.kind === 'share115'" class="sw-tag ok"><Zap :size="10" /> 115 秒存</span>
                <span v-else-if="item.magnet?.toLowerCase().startsWith('ed2k://')" class="sw-tag">电驴</span>
                <span v-else-if="item.deferred_torrent" class="sw-tag accent" title="提交时本地计算纯 InfoHash，绝不传递 Passkey">
                  <ShieldCheck :size="10" /> PT 纯Hash
                </span>
                <span v-else class="sw-tag">磁力</span>

                <span v-if="item.parsed.mapped && item.parsed.raw_episode_label" class="sw-tag accent mono">
                  {{ item.parsed.raw_episode_label }}→{{ item.parsed.episode_label }}
                </span>
                <span v-else-if="item.parsed.episode_label" class="sw-tag accent mono">{{ item.parsed.episode_label }}</span>
                <span v-if="item.parsed.quality_label" class="sw-tag mono">{{ item.parsed.quality_label }}</span>
                <span v-if="item.parsed.group" class="sw-tag">{{ item.parsed.group }}</span>
                <span v-if="item.parsed.is_season_pack" class="sw-tag ok">全季包</span>
                <span v-else-if="item.parsed.is_batch" class="sw-tag warn">合集</span>

                <a
                  v-if="item.kind === 'share115' && item.share_url"
                  :href="item.share_url"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="sw-inline-link"
                  title="在新标签页打开 115 分享链接"
                >
                  <ExternalLink :size="11" /> 原链
                </a>
                <span v-if="item.kind === 'share115' && item.share_code" class="sw-muted mono">码:{{ item.share_code }}</span>
                <span v-if="shareCheckMap[item.info_hash]?.alive === true" class="sw-ok-text">✓有效</span>
                <span class="sw-muted">{{ (item.source_names || []).join(' / ') }}</span>
                <span v-if="item.pub_date" class="sw-muted">{{ formatDateTime(item.pub_date) }}</span>
              </div>
            </div>

            <div class="sw-row-right">
              <span
                v-if="!item.matched"
                class="status-tag"
                :class="item.filter_reason?.startsWith('115 链接已失效') ? 'dead' : 'filtered'"
                :title="item.filter_reason"
              >{{ item.filter_reason }}</span>
              <span v-else-if="item.library_status === 'upgrade'" class="status-tag upgrade">{{ item.library_note || '可洗版' }}</span>
              <span v-else-if="item.library_status === 'in_library'" class="status-tag inlib">{{ item.library_note || '已有' }}</span>
              <span v-else-if="item.library_status === 'seen_hash'" class="status-tag seen">{{ item.library_note || '已处理' }}</span>
              <span v-else class="status-tag ready">{{ item.library_note || (item.kind === 'share115' ? '可秒存' : '可离线') }}</span>

              <button
                type="button"
                class="btn btn-sm sw-act-btn"
                :class="item.kind === 'share115' && item.matched && item.library_status !== 'in_library' ? 'btn-primary' : ''"
                :disabled="!canWrite || submittingOffline"
                @click="offlineSelected(item)"
              >
                <Zap v-if="item.kind === 'share115'" :size="12" />
                <CloudDownload v-else :size="12" />
                {{ item.kind === 'share115' ? '秒转存' : '离线' }}
              </button>

              <button
                v-if="item.kind === 'share115' ? item.share_url : item.magnet"
                type="button"
                class="btn btn-sm btn-ghost btn-icon"
                :title="item.kind === 'share115' ? '复制 115 分享链接' : item.magnet?.toLowerCase().startsWith('ed2k://') ? '复制电驴链接' : '复制磁力链接'"
                @click="copyResourceLink(item.info_hash, item.kind === 'share115' ? item.share_url! : item.magnet!, item.kind === 'share115' ? ' 115 分享链接' : item.magnet?.toLowerCase().startsWith('ed2k://') ? '电驴链接' : '磁力链接')"
              >
                <Check v-if="copiedKey === item.info_hash" :size="13" />
                <Copy v-else :size="13" />
              </button>

              <div class="sw-more-wrap" @click.stop>
                <button
                  type="button"
                  class="btn btn-sm btn-ghost btn-icon"
                  aria-label="更多操作"
                  title="更多投递方式"
                  @click="toggleRowMenu(item.info_hash)"
                >
                  <MoreHorizontal :size="14" />
                </button>
                <div
                  v-if="openRowMenuHash === item.info_hash"
                  class="sw-row-menu"
                  :class="{ up: idx >= visibleItems.length - 2 && visibleItems.length > 2 }"
                  role="menu"
                >
                  <button
                    v-if="canSendToQB(item)"
                    type="button"
                    class="sw-menu-item"
                    :disabled="!canWrite || submittingQB"
                    @click="openRowMenuHash = ''; submitSelectedToQB(item)"
                  >
                    <Download :size="13" /> qB 下载（{{ qbTagSaved }}）
                  </button>
                  <button
                    v-if="cmsEnabledSaved && itemResourceURL(item)"
                    type="button"
                    class="sw-menu-item"
                    :disabled="!canWrite || pushingCMS"
                    @click="openRowMenuHash = ''; pushSelectedToCMS(item)"
                  >
                    <Share2 :size="13" /> 转存到 CMS
                  </button>
                  <button
                    v-if="wecomApps.length > 0 && itemResourceURL(item)"
                    type="button"
                    class="sw-menu-item"
                    :disabled="!canWrite || pushingWeCom"
                    @click="openRowMenuHash = ''; pushSelectedToWeCom(item)"
                  >
                    <Send :size="13" /> 推企微（{{ wecomApps.find(a => a.id === selectedWeComAppId)?.name || wecomApps[0].name }}）
                  </button>
                  <a
                    v-if="item.kind === 'share115' && item.share_url"
                    :href="item.share_url"
                    target="_blank"
                    rel="noopener noreferrer"
                    class="sw-menu-item"
                    @click="openRowMenuHash = ''"
                  >
                    <ExternalLink :size="13" /> 新标签打开链接
                  </a>
                </div>
              </div>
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
                暂无待入库新资源（命中的 {{ liveStats.matched }} 条均已入库或已记录）
              </template>
            </strong>
            <p>
              <template v-if="upToDateInfo && upToDateInfo.isMovie">
                已隐藏 {{ liveStats.matched }} 条已有资源；可在「筛选规则」中开启高画质洗版。
              </template>
              <template v-else-if="upToDateInfo && !upToDateInfo.isMovie">
                本地库已收录第 {{ upToDateInfo.seasonNum }} 季共 {{ upToDateInfo.haveCount }} 集；
                <template v-if="upToDateInfo.latestRSSLabel">当前最新为 <code class="mono">{{ upToDateInfo.latestRSSLabel }}</code>，</template>
                已自动隐藏旧集。
              </template>
              <template v-else>
                保存为追更订阅后，放出新资源会自动入库。
              </template>
            </p>
          </div>
          <div class="utd-actions">
            <button type="button" class="btn btn-primary btn-sm" :disabled="!canWrite" @click="openSaveDrawer">
              <Plus :size="13" />
              {{ upToDateInfo && !upToDateInfo.isMovie ? `追更（等 ${upToDateInfo.nextLabel}）` : '保存追更订阅' }}
            </button>
            <button type="button" class="btn btn-sm" @click="viewFilter = 'matched'">
              查看命中 ({{ liveStats.matched }})
            </button>
          </div>
        </div>

        <div v-else class="empty-state" style="padding: 28px 16px">
          <strong>当前筛选条件下暂无条目</strong>
          <span>可放宽画质/压制组条件，或切到「全部」查看过滤原因。</span>
        </div>

        <!-- Contextual Sticky Selection Bar (ONLY visible when >=1 item is checked) -->
        <div v-if="selectedHashes.length > 0" class="sw-sel-bar">
          <div class="action-left">
            已勾选 <strong>{{ selectedHashes.length }}</strong> 项
            <button type="button" class="link-btn" style="margin-left: 6px" @click="clearSelection">清空</button>
          </div>
          <div class="page-actions">
            <select v-if="wecomApps.length > 1" v-model="selectedWeComAppId" class="select mini-select" aria-label="选择企业微信应用">
              <option v-for="app in wecomApps" :key="app.id" :value="app.id">{{ app.name }}</option>
            </select>
            <button
              v-if="wecomApps.length > 0"
              type="button"
              class="btn btn-sm"
              :disabled="!canWrite || pushingWeCom"
              @click="pushSelectedToWeCom()"
            >
              <Send :size="13" /> {{ pushingWeCom ? '推送中…' : '推企微' }}
            </button>
            <button
              v-if="cmsEnabledSaved"
              type="button"
              class="btn btn-sm"
              :disabled="!canWrite || pushingCMS"
              @click="pushSelectedToCMS()"
            >
              <Share2 :size="13" /> {{ pushingCMS ? '提交中…' : '转存 CMS' }}
            </button>
            <button
              v-if="qbEnabledSaved"
              type="button"
              class="btn btn-sm"
              :disabled="!canWrite || submittingQB"
              @click="submitSelectedToQB()"
            >
              <Download :size="13" /> {{ submittingQB ? '提交中…' : '交给 qB' }}
            </button>
            <button
              type="button"
              class="btn btn-primary btn-sm"
              :disabled="!canWrite || submittingOffline"
              @click="offlineSelected()"
            >
              <CloudDownload :size="13" /> {{ submittingOffline ? '入库中…' : `入库所选 (${selectedHashes.length})` }}
            </button>
          </div>
        </div>
      </div>

      <!-- Calm Empty State before first search -->
      <div v-else-if="!searching" class="sw-idle-state">
        <Search :size="22" />
        <strong>输入片名开始多源聚合搜索</strong>
        <span>自动聚合 115 分享、磁力与常驻 RSS，结果支持即时过滤画质、压制组与库内去重，确认后一键保存为定时追更。</span>
      </div>

      <!-- Save Subscription Centered Modal (consistent with MediaSubscribeModal) -->
      <Teleport to="body">
        <div v-if="showSaveDrawer" class="modal-backdrop" @click.self="showSaveDrawer = false">
          <div class="modal-panel save-sub-modal" role="dialog" aria-modal="true" :aria-label="editingSubId ? '更新聚合追更订阅规则' : '保存追更订阅'">
            <div class="modal-header">
              <div>
                <h2 class="card-title">{{ editingSubId ? '更新聚合追更订阅规则' : '保存为定时追更订阅' }}</h2>
                <p class="card-desc">自动按集号去重，换分享码或新压制源也能持续追更。</p>
              </div>
              <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭" @click="showSaveDrawer = false">
                <X :size="16" />
              </button>
            </div>

            <div class="modal-body">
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
                <label v-if="cmsEnabledSaved || saveForm.delivery_target !== '115'" class="field full">
                  <span class="field-label">追更自动入库目标</span>
                  <div class="seed-modes delivery-modes">
                    <label class="seed-opt" :class="{ active: saveForm.delivery_target === '115' }">
                      <input v-model="saveForm.delivery_target" type="radio" value="115" />
                      <span><strong>仅 115-direct 入库</strong><small>自动 115 秒转存 / 磁力离线，刮削重命名并生成 STRM，不推 CMS</small></span>
                    </label>
                    <label class="seed-opt" :class="{ active: saveForm.delivery_target === 'both' }">
                      <input v-model="saveForm.delivery_target" type="radio" value="both" />
                      <span><strong>双端同步（115+CMS）</strong><small>先入库 115-direct，再校验 CMS Jellyfin 缺集推送原链或 1 天打包分享</small></span>
                    </label>
                    <label class="seed-opt" :class="{ active: saveForm.delivery_target === 'cms' }">
                      <input v-model="saveForm.delivery_target" type="radio" value="cms" />
                      <span><strong>仅 CMS 自动转存</strong><small>发现新集直接加密推送至 CMS 独立 115 账号（不入库本机）</small></span>
                    </label>
                  </div>
                </label>
                <label v-if="!editingSubId" class="field full">
                  <span class="field-label">首次添加时对当前搜索结果的处理策略</span>
                  <div class="seed-modes">
                    <label class="seed-opt" :class="{ active: saveForm.seed_mode === 'download_all' }">
                      <input v-model="saveForm.seed_mode" type="radio" value="download_all" />
                      <span>
                        <strong>全自动补齐全部缺失集{{ isEmptyLibraryShow ? ' · 推荐' : '' }}</strong>
                        <small>自动用合集包补齐早期缺集（如 1-18）+ 单集补至最新并按集号去重，今后只追新单集</small>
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

              <div style="margin-top: 12px">
                <label v-if="saveForm.delivery_target !== 'cms'" class="check-inline">
                  <input v-model="workbench.auto_organize" type="checkbox" />
                  115 离线完成后自动刮削整理、同步规范重命名 115 云端原文件、生成 STRM 并刷新 Jellyfin
                </label>
                <span v-else class="muted-hint" style="font-size: 12px">
                  新集将通过企微加密转发自动投递到 Cloud Media Sync，后续由 CMS 完成转存与整理。
                </span>
              </div>
            </div>

            <div class="modal-footer">
              <button type="button" class="btn btn-ghost btn-sm" @click="showSaveDrawer = false">取消</button>
              <button type="button" class="btn btn-primary" :disabled="!canWrite || savingSub" @click="saveSubscription">
                <RefreshCw v-if="savingSub" :size="14" class="spin" />
                <Check v-else :size="14" />
                {{ savingSub ? '保存中…' : editingSubId ? '确认更新订阅' : '确认保存追更订阅' }}
              </button>
            </div>
          </div>
        </div>
      </Teleport>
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
            <span>未完成</span>
            <span class="tab-pill num" :class="{ warn: incompleteSubs.length > 0 }">{{ incompleteSubs.length }}</span>
          </button>
          <button
            type="button"
            role="tab"
            class="sub-status-tab"
            :class="{ active: subStatusTab === 'completed' }"
            @click="subStatusTab = 'completed'"
          >
            <span>已完成</span>
            <span class="tab-pill num done">{{ completedSubs.length }}</span>
          </button>
        </div>
        <div class="sub-toolbar-right">
          <div class="sub-inline-search">
            <Search :size="13" class="sub-inline-sicon" />
            <input v-model="subSearchQuery" class="input sub-inline-sinput" placeholder="筛选订阅名…" />
          </div>
          <div class="view-seg" role="tablist" aria-label="视图切换">
            <button
              type="button"
              class="view-seg-btn"
              :class="{ active: subViewMode === 'grid' }"
              title="海报卡片墙"
              @click="subViewMode = 'grid'"
            >
              <LayoutGrid :size="13" /> 海报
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
          <button
            v-if="subStatusTab === 'completed' && completedSubs.length > 0"
            type="button"
            class="btn btn-danger btn-sm"
            :disabled="!canWrite"
            @click="clearAllCompleted"
          >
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
          <div class="poster-cover">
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
              <span v-if="sub.delivery_target === 'both'" class="poster-corner-br dual">115+CMS</span>
              <span v-else-if="sub.delivery_target === 'cms'" class="poster-corner-br">CMS</span>
            </div>
            <button
              type="button"
              class="btn btn-sm source-btn"
              :title="sourceNames(sub).join('、')"
              :disabled="sourceEditorDisabled(sub)"
              @click.stop="sourceSubId = sub.id"
            >
              <Rss :size="12" /> 检索源 <span class="num">{{ followsDefaultSources(sub) ? '默认' : sourceNames(sub).length }}</span>
            </button>
          </div>

          <div class="poster-card-body">
            <div class="poster-card-top">
              <strong class="poster-card-title" :title="sub.name">{{ sub.name }}</strong>
              <span class="st-pill" :class="subStateChip(sub).cls">{{ subStateChip(sub).label }}</span>
            </div>

            <div class="poster-card-sub">{{ tmdbMetaLine(sub) }}</div>
            <div v-if="sub.schedule" class="sched-line" :class="scheduleChipCls(sub)" :title="scheduleLine(sub)">
              {{ scheduleLine(sub) }}
            </div>
            <div v-if="subFilterChipsPreview(sub).length" class="sub-rule-chips">
              <span
                v-for="(rc, idx) in subFilterChipsPreview(sub)"
                :key="idx"
                class="rule-chip"
                :class="rc.cls"
                :title="rc.title"
              >
                {{ rc.label }}
              </span>
            </div>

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
              <span v-if="sub.delivery_target === 'both'" class="chip accent">115+CMS</span>
              <span v-else-if="sub.delivery_target === 'cms'" class="chip ok-chip">CMS</span>
              <span v-if="sub.min_resolution" class="chip mono">{{ sub.min_resolution >= 2160 ? '4K' : `${sub.min_resolution}P` }}</span>
              <span
                v-for="(rc, idx) in subFilterChipsPreview(sub, 3)"
                :key="idx"
                class="rule-chip"
                :class="rc.cls"
                :title="rc.title"
              >
                {{ rc.label }}
              </span>
            </div>
            <div class="compact-sub-meta">
              <span>{{ tmdbMetaLine(sub) }}</span>
              <span v-if="sub.progress?.missing_summary && subLifecycle(sub) === 'incomplete'" class="digest-missing">
                · 缺：{{ sub.progress.missing_summary }}
              </span>
            </div>
            <div v-if="sub.schedule" class="sched-line" :class="scheduleChipCls(sub)" :title="scheduleLine(sub)">
              {{ scheduleLine(sub) }}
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
              type="button"
              class="btn btn-sm source-btn"
              :title="sourceNames(sub).join('、')"
              :disabled="sourceEditorDisabled(sub)"
              @click="sourceSubId = sub.id"
            >
              <Rss :size="12" /> 检索源 <span class="num">{{ followsDefaultSources(sub) ? '默认' : sourceNames(sub).length }}</span>
            </button>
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
        <template v-if="subSearchQuery.trim()">
          <strong>未找到匹配「{{ subSearchQuery.trim() }}」的订阅</strong>
          <span>可以尝试更换关键词或清空筛选条件。</span>
          <button type="button" class="btn btn-sm" style="margin-top: 8px" @click="subSearchQuery = ''">
            <X :size="13" /> 清空筛选
          </button>
        </template>
        <template v-else>
          <strong v-if="subStatusTab === 'subscribing'">当前没有进行中的追更订阅</strong>
          <strong v-else-if="subStatusTab === 'incomplete'">太棒了，当前没有缺集或异常的未完成订阅</strong>
          <strong v-else>暂无已完成订阅</strong>
          <span v-if="subStatusTab === 'completed'">剧集在 TMDB 完结且全集入库后，会自动归档到这里（也可以在详情里手动标记完成）。</span>
          <span v-else>点击右上角「新增追更」即可搜索片名并一键开启追更。</span>
          <button v-if="subStatusTab !== 'completed'" type="button" class="btn btn-primary btn-sm" style="margin-top: 8px" @click="panelMode = 'discover'">
            <Plus :size="13" /> 去发现页新增追更
          </button>
        </template>
      </div>
    </section>
    </template>

    <!-- External Sources / Persistent RSS / CMS / Webhook Slide-Over Drawer -->
    <Teleport to="body">
      <div v-if="showExtConfig" class="drawer-backdrop" @click.self="showExtConfig = false">
        <aside class="sub-detail-drawer ext-drawer" role="dialog" aria-modal="true" aria-label="外部源与接入配置">
          <div class="drawer-head">
            <div>
              <h2 class="card-title" style="display: flex; align-items: center; gap: 8px">
                <Settings2 :size="16" /> 外部源与接入配置
              </h2>
              <p class="card-desc">管理常驻 RSS、PanSou / TG 通道、CMS 转发目标与外部 Webhook。</p>
            </div>
            <button type="button" class="btn btn-ghost btn-sm btn-icon" aria-label="关闭" @click="showExtConfig = false">
              <X :size="16" />
            </button>
          </div>

          <div class="ext-drawer-tabs" role="tablist">
            <button type="button" role="tab" class="ext-drawer-tab" :class="{ active: extDrawerTab === 'rss' }" @click="extDrawerTab = 'rss'">
              常驻 RSS ({{ extCustomFeeds.length }})
            </button>
            <button type="button" role="tab" class="ext-drawer-tab" :class="{ active: extDrawerTab === 'pansou' }" @click="extDrawerTab = 'pansou'">
              PanSou &amp; TG
            </button>
            <button type="button" role="tab" class="ext-drawer-tab" :class="{ active: extDrawerTab === 'cms' }" @click="extDrawerTab = 'cms'">
              CMS 推送
            </button>
            <button type="button" role="tab" class="ext-drawer-tab" :class="{ active: extDrawerTab === 'webhook' }" @click="extDrawerTab = 'webhook'">
              Webhook
            </button>
          </div>

          <div class="drawer-body">
            <!-- Tab 1: Persistent Custom RSS -->
            <template v-if="extDrawerTab === 'rss'">
              <div class="ext-config-head" style="margin-bottom: 4px">
                <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
                  <strong>常驻自定义 RSS 源</strong>
                  <span class="chip ok-chip" title="后端本地解析 .torrent 仅提取纯 infoHash，彻底剥离 passkey 与私有 Tracker，绝不触发 PT 做种/吸血违规">
                    <ShieldCheck :size="12" /> 纯 Hash 安全离线
                  </span>
                </div>
                <button type="button" class="btn btn-primary btn-sm" :disabled="!canWrite" @click="addCustomFeedRow">
                  <Plus :size="13" /> 添加常驻 RSS
                </button>
              </div>

              <div v-if="!extCustomFeeds.length" class="custom-feeds-empty">
                暂无常驻自定义 RSS 源。点击右上角「<strong>+ 添加常驻 RSS</strong>」即可长期保存多条链接（如 PTTime 的 4K/剧集 RSS），保存后会自动出现在检索源栏并可被所有搜索与追更订阅复用。
              </div>

              <div v-else class="custom-feeds-list">
                <div v-for="feed in extCustomFeeds" :key="feed._key" class="custom-feed-card">
                  <div class="custom-feed-top">
                    <input
                      v-model="feed.name"
                      class="input custom-feed-name"
                      placeholder="名称（如：PTTime 4K）"
                      :disabled="!canWrite"
                    />
                    <div class="custom-feed-url-wrap">
                      <input
                        v-model="feed.url"
                        class="input mono"
                        :placeholder="feed.has_secret_url ? '含 Passkey 已脱敏加密保存，留空或保持 ******** 不修改原链接' : 'https://www.pttime.org/torrentrss.php?...（支持 {query} 搜索占位符）'"
                        :disabled="!canWrite"
                      />
                    </div>
                    <button
                      type="button"
                      class="btn btn-sm"
                      :disabled="feed.testing"
                      title="测试抓取并解析 RSS 条目数（不下载 .torrent，不泄露 Passkey）"
                      @click="testCustomFeedRow(feed)"
                    >
                      <RefreshCw v-if="feed.testing" :size="12" class="spin" />
                      <Rss v-else :size="12" />
                      {{ feed.testing ? '测试中…' : '测试' }}
                    </button>
                    <button
                      type="button"
                      class="btn btn-sm btn-ghost"
                      :disabled="!canWrite"
                      title="删除此常驻 RSS 源"
                      @click="removeCustomFeedRow(feed._key)"
                    >
                      <Trash2 :size="13" />
                    </button>
                  </div>
                  <div class="custom-feed-opts">
                    <label class="check-inline">
                      <input v-model="feed.enabled" type="checkbox" :disabled="!canWrite" />
                      启用
                    </label>
                    <label class="check-inline" title="用于新搜索、新订阅和已开启「跟随默认检索源」的订阅。其他订阅可在「我的订阅」中点击「检索源」添加。">
                      <input v-model="feed.default_enabled" type="checkbox" :disabled="!canWrite || !feed.enabled" />
                      默认参与搜索与订阅
                    </label>
                    <label class="check-inline" title="强制剥离私有 Tracker 与 Passkey，仅用纯 infoHash 磁力提交 115 离线秒传">
                      <input v-model="feed.strip_trackers" type="checkbox" :disabled="!canWrite" />
                      剥离 Passkey / Tracker
                    </label>
                    <span v-if="feed.has_secret_url" class="chip accent">Passkey 已加密脱敏</span>
                    <span v-if="feed.health" class="chip" :class="feed.health.ok ? 'ok-chip' : 'warn-chip'">
                      {{
                        feed.health.ok
                          ? `正常 · ${feed.health.count} 条（直出 ${feed.health.direct_hash_count} / 种子按需 ${feed.health.deferred_count} · ${feed.health.elapsed_ms}ms）`
                          : `失败：${feed.health.error}`
                      }}
                    </span>
                  </div>
                </div>
              </div>
            </template>

            <!-- Tab 2: PanSou & TG -->
            <template v-else-if="extDrawerTab === 'pansou'">
              <div class="ext-config-head">
                <strong>PanSou 盘搜 &amp; TG 公开频道</strong>
                <span v-if="panSouHealth" class="chip" :class="panSouHealth.ok ? 'ok-chip' : 'warn-chip'">
                  {{ panSouHealth.ok ? `已连通 · ${panSouHealth.channels_count} 频道 + ${panSouHealth.plugin_count} 插件` : `连接异常：${panSouHealth.error}` }}
                </span>
              </div>
              <label class="check-inline">
                <input v-model="extForm.pansou_enabled" type="checkbox" :disabled="!canWrite" />
                启用 PanSou 盘搜通道（115 分享秒转存 + 磁力双通道）
              </label>
              <label class="field">
                <span class="field-label">PanSou 服务地址</span>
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
            </template>

            <!-- Tab 3: CMS Push -->
            <template v-else-if="extDrawerTab === 'cms'">
              <div class="ext-config-head">
                <strong>Cloud Media Sync (CMS) 转存目标</strong>
                <button type="button" class="btn btn-sm" :disabled="cmsChecking" @click="testCMSConn">
                  <RefreshCw v-if="cmsChecking" :size="13" class="spin" />
                  {{ cmsChecking ? '测试中…' : '测试连通' }}
                </button>
              </div>
              <span v-if="cmsHealth" class="chip" :class="cmsHealth.ok ? 'ok-chip' : 'warn-chip'" style="align-self: flex-start">
                {{ cmsHealth.ok ? cmsHealth.message : `连接异常：${cmsHealth.error}` }}
              </span>
              <label class="check-inline">
                <input v-model="extForm.cms_enabled" type="checkbox" :disabled="!canWrite" />
                启用「一键转存到 CMS」按钮与订阅自动投递
              </label>
              <div class="view-seg" style="align-self: flex-start">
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

              <template v-if="extForm.cms_mode === 'wecom_forward'">
                <label class="field">
                  <span class="field-label">CMS 企微转发地址（FORWARD_URL）</span>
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
              </template>
              <template v-else>
                <label class="field">
                  <span class="field-label">CMS 服务地址（/api/cloud/add_share_down_by_token）</span>
                  <input v-model="extForm.cms_url" class="input mono" placeholder="http://192.168.31.xxx:9527" :disabled="!canWrite" />
                </label>
                <label class="field">
                  <span class="field-label">
                    CMS_API_TOKEN（默认 cloud_media_sync）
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
              </template>

              <div class="cms-push-divider">
                <div class="ext-config-head" style="margin-bottom: 6px">
                  <strong>入库后自动同步缺失内容到 CMS（Jellyfin 校验）</strong>
                  <button type="button" class="btn btn-sm" :disabled="cmsJFChecking" @click="testCMSJellyfinConn">
                    <RefreshCw v-if="cmsJFChecking" :size="13" class="spin" />
                    {{ cmsJFChecking ? '测试中…' : '测试 Jellyfin' }}
                  </button>
                </div>
                <span v-if="cmsJFHealth" class="chip" :class="cmsJFHealth.ok ? 'ok-chip' : 'warn-chip'" style="align-self: flex-start; margin-bottom: 8px">
                  {{ cmsJFHealth.ok ? cmsJFHealth.message : `连接异常：${cmsJFHealth.error}` }}
                </span>
                <label class="check-inline" style="margin-bottom: 8px">
                  <input v-model="extForm.cms_auto_sync_enabled" type="checkbox" :disabled="!canWrite || !extForm.cms_enabled" />
                  非订阅的手动任务（转存/qB/上传）也自动同步给 CMS（订阅本身可在详情抽屉单独选「双端同步」）
                </label>
                <p class="field-help" style="margin-bottom: 10px">
                  115 分享转存直接转发原分享链接（失效时自动兜底）；qB / 磁力 / PT / GM-Team 等无原链来源会将本次新增缺集<strong>一次打包</strong>生成 <strong>1 天有效</strong>的 115 分享链接推给 CMS（24h 内同集不重复推送）。
                </p>
                <label class="field" style="margin-bottom: 10px">
                  <span class="field-label">CMS 目标 Jellyfin 地址</span>
                  <input v-model="extForm.cms_jellyfin_url" class="input mono" placeholder="http://192.168.31.xxx:8096" :disabled="!canWrite" />
                </label>
                <label class="field">
                  <span class="field-label">
                    CMS 目标 Jellyfin API Key
                    <span v-if="extSavedTokens.cmsJFKey" class="chip accent" style="margin-left: 6px">已保存</span>
                  </span>
                  <input
                    v-model="extForm.cms_jellyfin_api_key"
                    type="password"
                    class="input mono"
                    :placeholder="extSavedTokens.cmsJFKey ? '留空保持已保存 API Key' : '在 CMS 的 Jellyfin 控制台创建 API 密钥'"
                    :disabled="!canWrite"
                  />
                </label>
              </div>
            </template>

            <!-- Tab 4: External Webhook Slot -->
            <template v-else>
              <slot name="webhook" />
            </template>
          </div>

          <div v-if="extDrawerTab !== 'webhook'" class="ext-drawer-foot">
            <button type="button" class="btn btn-sm" @click="showExtConfig = false">关闭</button>
            <button type="button" class="btn btn-primary btn-sm" :disabled="!canWrite || extSaving" @click="saveExternalConfig">
              <Check :size="13" /> {{ extSaving ? '保存中…' : '保存全部外部配置' }}
            </button>
          </div>
          <div v-else class="ext-drawer-foot">
            <button type="button" class="btn btn-sm" @click="showExtConfig = false">关闭</button>
          </div>
        </aside>
      </div>
    </Teleport>

    <!-- Redesigned 3-Tab Subscription Detail & Configuration Drawer -->
    <Teleport to="body">
      <RssSubscriptionDrawer
        v-if="detailSub"
        :sub="detailSub"
        :sources="builtinSources"
        :default-source-ids="defaultSourceIds"
        :cms-enabled="cmsEnabledSaved"
        :busy="busyId === detailSub.id"
        :history-items="historyItems"
        :history-loading="historyLoading"
        :clearing-failed-items="clearingFailedItems"
        @close="closeSubDetail"
        @updated="onDrawerSubUpdated"
        @backfill="backfillSub"
        @check="checkOneSub"
        @share="openSubShare"
        @open-sources="s => { sourceSubId = s.id }"
        @manage-rss="manageCustomSources"
        @load-workbench="loadSubIntoWorkbench"
        @set-completed="setSubCompleted"
        @remove="removeSub"
        @clear-failed="clearDetailFailedItems"
        @delivery-change="changeSubDeliveryTarget"
      />
    </Teleport>

    <RssSubscriptionSources
      v-if="sourceSub"
      :key="sourceSub.id"
      :sub="sourceSub"
      :sources="builtinSources"
      :default-ids="defaultSourceIds"
      :can-check="sourceSub.enabled && subLifecycle(sourceSub) !== 'completed' && sourceSub.last_status !== 'checking'"
      @close="sourceSubId = ''"
      @manage="manageCustomSources"
      @saved="onSourcesSaved"
    />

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
/* Redesigned Search Workbench */
.sw-shell {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.sw-editing-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  padding: 8px 12px;
  border-radius: var(--radius-sm);
  background: var(--accent-soft);
  border: 1px solid var(--accent-border);
  font-size: 12.5px;
  color: var(--text-primary);
}

.sw-editing-bar.warn {
  background: var(--status-warn-bg);
  border-color: rgba(245, 158, 11, 0.36);
}

.sw-editing-bar span {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.sw-search-bar {
  display: flex;
  align-items: center;
  gap: 8px;
}

.sw-toggle-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 40px;
  padding: 0 12px;
  white-space: nowrap;
  flex-shrink: 0;
}

.sw-toggle-btn.active {
  border-color: var(--accent-border);
  background: var(--accent-soft);
  color: var(--accent);
}

.sw-submit-btn {
  height: 40px;
  padding: 0 18px;
  white-space: nowrap;
  flex-shrink: 0;
}

.sw-count {
  padding: 1px 6px;
  border-radius: 999px;
  background: var(--status-neutral-bg);
  color: var(--text-secondary);
  font-size: 11px;
  font-weight: 700;
}

.sw-chevron {
  transition: transform 0.16s ease;
}

.sw-chevron.open {
  transform: rotate(180deg);
}

.sw-tray {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px 14px;
  border-radius: var(--radius-md);
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
}

.sw-tray-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  font-size: 12.5px;
  color: var(--text-secondary);
}

.sw-tray-section {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.sw-tray-label {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-muted);
}

.sw-tray-group-label {
  font-size: 11px;
  font-weight: 700;
  color: var(--text-muted);
  letter-spacing: 0.02em;
}

.sw-tray-divider {
  border-top: 1px dashed var(--border-subtle);
  margin: 2px 0;
}

.sw-browse-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px 14px;
}

.sw-browse-wide {
  grid-column: 1 / -1;
}

.sw-ep-range {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 12px;
  color: var(--text-secondary);
}

.sw-pill-sm {
  padding: 3px 9px;
  font-size: 11.5px;
}

.sw-quality-facets {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding-top: 6px;
  border-top: 1px dashed var(--border-subtle);
}

.sw-facet-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

@media (max-width: 720px) {
  .sw-browse-grid {
    grid-template-columns: 1fr;
  }
}

.sw-custom-url {
  display: flex;
  align-items: center;
  gap: 8px;
  padding-top: 8px;
  border-top: 1px dashed var(--border-subtle);
  color: var(--text-muted);
}

.sw-url-input {
  flex: 1;
  min-width: 0;
  height: 32px;
  font-size: 12px;
}

.sw-tray-bottom {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  padding-top: 8px;
  border-top: 1px dashed var(--border-subtle);
}

.sw-tray-toggles,
.sw-map-inputs {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}

.sw-quick-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.sw-seg {
  display: inline-flex;
  align-items: center;
  padding: 3px;
  border-radius: 9px;
  background: var(--status-neutral-bg);
  border: 1px solid var(--border-subtle);
  gap: 2px;
}

.sw-seg-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 10px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  transition: all 0.14s ease;
}

.sw-seg-btn:hover:not(.active) {
  color: var(--text-primary);
}

.sw-seg-btn.active {
  background: var(--bg-elevated);
  color: var(--text-primary);
  box-shadow: 0 1px 3px rgba(15, 23, 42, 0.12);
}

.sw-tmdb-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 10px;
  border-radius: 9px;
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
  font-size: 12px;
  color: var(--text-primary);
  max-width: 100%;
}

.sw-tmdb-name {
  font-weight: 600;
  max-width: 150px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sw-tmdb-lib {
  padding: 1px 6px;
  border-radius: 999px;
  background: var(--accent-soft);
  color: var(--accent);
  font-size: 11px;
  font-weight: 600;
  white-space: nowrap;
}

.sw-kind-select {
  border: 0;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  outline: none;
}

.sw-mini-action {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  border: 0;
  background: transparent;
  padding: 2px 4px;
  border-radius: 5px;
  color: var(--text-secondary);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}

.sw-mini-action:hover:not(:disabled) {
  background: var(--status-neutral-bg);
  color: var(--text-primary);
}

.sw-mini-action.accent {
  color: var(--accent);
}

.sw-filter-toggle {
  margin-left: auto;
  height: 32px;
}

.sw-filter-toggle.active {
  border-color: var(--accent-border);
  background: var(--accent-soft);
  color: var(--accent);
}

.sw-active-chips {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.sw-active-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 24px;
  padding: 0 8px;
  border-radius: 999px;
  border: 1px solid var(--accent-border);
  background: var(--accent-soft);
  color: var(--accent);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
}

.sw-active-chip.warn {
  border-color: rgba(245, 158, 11, 0.36);
  background: var(--status-warn-bg);
  color: var(--status-warn);
}

.sw-align-strip {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  padding: 7px 12px;
  border-radius: var(--radius-sm);
  font-size: 12px;
}

.sw-align-strip.ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
  justify-content: flex-start;
}

.sw-align-strip.warn {
  background: var(--status-warn-bg);
  color: var(--status-warn);
}

.sw-align-btns {
  display: flex;
  align-items: center;
  gap: 6px;
}

.sw-results {
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: var(--bg-elevated);
  overflow: visible;
}

.sw-results-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  padding: 10px 12px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  border-radius: var(--radius-md) var(--radius-md) 0 0;
}

.sw-results-left,
.sw-results-right {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.sw-src-summary {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 9px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--status-ok-bg);
  color: var(--status-ok);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
}

.sw-sort-select {
  height: 30px;
  font-size: 12px;
  padding: 0 24px 0 9px;
  width: auto;
}

.sw-src-summary.warn {
  background: var(--status-warn-bg);
  color: var(--status-warn);
  border-color: rgba(245, 158, 11, 0.34);
}

.sw-guide-line {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 7px 12px;
  border-bottom: 1px solid var(--border-subtle);
  background: rgba(59, 130, 246, 0.05);
  color: var(--text-secondary);
  font-size: 12px;
}

.sw-result-list {
  max-height: 580px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
}

.sw-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  border-bottom: 1px solid var(--border-subtle);
  transition: background 0.12s ease;
}

.sw-row:last-child {
  border-bottom: none;
}

.sw-row:hover {
  background: rgba(148, 163, 184, 0.06);
}

.sw-row.selected {
  background: var(--accent-soft);
}

.sw-row.dimmed {
  opacity: 0.56;
}

.sw-row-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.sw-row-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sw-row-meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 5px;
  font-size: 11px;
}

.sw-tag {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 1px 6px;
  border-radius: 5px;
  background: var(--status-neutral-bg);
  color: var(--text-secondary);
  font-size: 11px;
  font-weight: 600;
}

.sw-tag.accent {
  background: var(--accent-soft);
  color: var(--accent);
}

.sw-tag.ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.sw-tag.warn {
  background: var(--status-warn-bg);
  color: var(--status-warn);
}

.sw-inline-link {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  color: var(--accent);
  font-weight: 600;
  text-decoration: none;
}

.sw-inline-link:hover {
  text-decoration: underline;
}

.sw-muted {
  color: var(--text-muted);
}

.sw-ok-text {
  color: var(--status-ok);
  font-weight: 600;
}

.sw-row-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.sw-act-btn {
  min-width: 68px;
  justify-content: center;
}

.sw-more-wrap {
  position: relative;
}

.sw-row-menu {
  position: absolute;
  top: calc(100% + 4px);
  right: 0;
  z-index: 25;
  min-width: 168px;
  padding: 5px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  box-shadow: var(--shadow-md);
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.sw-row-menu.up {
  top: auto;
  bottom: calc(100% + 4px);
}

.sw-menu-item {
  display: flex;
  align-items: center;
  gap: 7px;
  width: 100%;
  padding: 7px 9px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: var(--text-primary);
  font-size: 12px;
  text-align: left;
  text-decoration: none;
  cursor: pointer;
}

.sw-menu-item:hover:not(:disabled) {
  background: var(--status-neutral-bg);
}

.sw-menu-item:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.sw-sel-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  padding: 10px 14px;
  border-top: 1px solid var(--accent-border);
  background: var(--bg-elevated);
  border-radius: 0 0 var(--radius-md) var(--radius-md);
  box-shadow: 0 -4px 14px rgba(15, 23, 42, 0.08);
}

.sw-idle-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  padding: 40px 16px;
  border-radius: var(--radius-md);
  border: 1px dashed var(--border-subtle);
  color: var(--text-muted);
  text-align: center;
  font-size: 12.5px;
}

.sw-idle-state strong {
  color: var(--text-primary);
  font-size: 14px;
}

@media (max-width: 720px) {
  .sw-search-bar {
    flex-wrap: wrap;
  }
  .sw-toggle-btn,
  .sw-submit-btn {
    flex: 1;
    justify-content: center;
  }
  .sw-filter-toggle {
    margin-left: 0;
  }
  .sw-row {
    flex-direction: column;
    align-items: flex-start;
  }
  .sw-row-title {
    white-space: normal;
  }
  .sw-row-right {
    width: 100%;
    justify-content: flex-end;
    flex-wrap: wrap;
  }
}

.sched-line {
  font-size: 11.5px;
  line-height: 1.45;
  margin-top: 3px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  color: var(--text-muted);
}
.sched-line.sched-active {
  color: var(--accent, #3b82f6);
}
.sched-line.sched-slow {
  color: var(--warn, #d97706);
}
.sched-line.sched-sleep {
  color: var(--text-muted);
}
.drawer-schedule-bar .sched-line {
  white-space: normal;
}
.sub-rule-chips {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
  margin-top: 2px;
}
.rule-chip {
  display: inline-flex;
  align-items: center;
  padding: 1px 7px;
  border-radius: 6px;
  font-size: 11px;
  font-weight: 600;
  line-height: 1.5;
  border: 1px solid transparent;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.rule-chip-warn {
  background: var(--status-warn-bg);
  color: var(--status-warn);
  border-color: rgba(245, 158, 11, 0.36);
}
.rule-chip-accent {
  background: var(--accent-soft);
  color: var(--accent);
  border-color: var(--accent-border);
}
.rule-chip-muted {
  background: var(--status-neutral-bg);
  color: var(--text-secondary);
  border-color: var(--border-subtle);
}
.drawer-rules-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  padding-top: 6px;
  border-top: 1px dashed var(--border-subtle);
}
.drawer-rules-label {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-muted);
  white-space: nowrap;
}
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

.custom-feeds-empty {
  padding: 10px 12px;
  border-radius: 8px;
  border: 1px dashed var(--border-subtle);
  background: var(--bg-subtle, rgba(148, 163, 184, 0.06));
  font-size: 12px;
  line-height: 1.5;
  color: var(--text-secondary);
}

.custom-feeds-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.custom-feed-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 12px;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-subtle, rgba(148, 163, 184, 0.04));
}

.custom-feed-top {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.custom-feed-name {
  width: 170px;
  flex-shrink: 0;
}

.custom-feed-url-wrap {
  flex: 1;
  min-width: 240px;
}

.custom-feed-opts {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  font-size: 12px;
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

.save-sub-modal {
  width: min(740px, calc(100vw - 24px));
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

@media (min-width: 720px) {
  .delivery-modes {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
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

/* Top Mode Switcher Bar (Scheme A: Single Balanced Row) */
.rss-mode-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
}

.rss-top-seg {
  flex-shrink: 0;
}

.rss-top-actions {
  flex-wrap: wrap;
}

.seg-cnt {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 18px;
  height: 17px;
  padding: 0 5px;
  border-radius: 999px;
  background: var(--accent-soft);
  color: var(--accent);
  font-size: 11px;
  font-weight: 700;
}

.hdr-menu-wrap {
  position: relative;
}

.hdr-dropdown {
  position: absolute;
  right: 0;
  top: calc(100% + 6px);
  z-index: 60;
  width: 256px;
  padding: 6px;
  border-radius: 13px;
  border: 1px solid var(--border-strong);
  background: var(--bg-surface-solid, var(--bg-surface));
  box-shadow: var(--shadow-lg);
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.hdr-drop-item {
  width: 100%;
  display: flex;
  align-items: flex-start;
  gap: 9px;
  padding: 9px 10px;
  border: 0;
  border-radius: 9px;
  background: transparent;
  color: var(--text-primary);
  text-align: left;
  cursor: pointer;
}

.hdr-drop-item:hover:not(:disabled) {
  background: var(--accent-soft);
}

.hdr-drop-item:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.hdr-drop-item span {
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.hdr-drop-item strong {
  font-size: 12.5px;
}

.hdr-drop-item small {
  font-size: 11px;
  color: var(--text-muted);
}

.sub-toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.sub-inline-search {
  position: relative;
  width: 172px;
}

.sub-inline-sicon {
  position: absolute;
  left: 10px;
  top: 50%;
  transform: translateY(-50%);
  color: var(--text-muted);
  pointer-events: none;
}

.sub-inline-sinput {
  min-height: 31px;
  height: 31px;
  padding-left: 30px;
  font-size: 12px;
}

/* External Sources Slide-Over Drawer */
.ext-drawer {
  width: min(600px, 100vw);
}

.ext-drawer-tabs {
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 8px 18px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  overflow-x: auto;
}

.ext-drawer-tab {
  height: 30px;
  padding: 0 11px;
  border: 0;
  border-radius: 8px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}

.ext-drawer-tab:hover {
  color: var(--text-primary);
}

.ext-drawer-tab.active {
  background: var(--accent-soft);
  color: var(--accent);
}

.ext-drawer-foot {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  padding: 12px 18px;
  border-top: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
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

.poster-cover {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 8px;
  width: 82px;
  flex: none;
}
.source-btn {
  color: var(--accent);
  border-color: var(--accent-border);
  gap: 4px;
  padding: 0 7px;
}
.poster-cover .source-btn {
  padding: 0 2px;
  gap: 3px;
}
.drawer-sources {
  display: flex;
  align-items: center;
  gap: 10px;
  color: var(--text-secondary);
  font-size: 12px;
  overflow-wrap: anywhere;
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

.poster-corner-br.dual {
  background: rgba(37, 99, 235, 0.92);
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

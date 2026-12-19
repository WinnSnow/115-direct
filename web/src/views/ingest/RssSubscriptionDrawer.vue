<script setup lang="ts">
import {
  Check,
  CheckCircle2,
  ChevronRight,
  CloudDownload,
  Copy,
  ExternalLink,
  Filter,
  MoreHorizontal,
  RefreshCw,
  RotateCcw,
  Rss,
  Share2,
  SlidersHorizontal,
  Trash2,
  X,
} from 'lucide-vue-next'
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { rssApi } from '../../api/endpoints'
import type {
  RSSEpisodeProgressItem,
  RSSItemRecord,
  RSSSourceMeta,
  RSSSubscription,
} from '../../api/types'
import StatusBadge from '../../components/StatusBadge.vue'
import { canWrite, pushToast, reportError } from '../../stores/app'
import { copyToClipboard, formatBytes, formatDateTime } from '../../utils/format'

type DeliveryTarget = '115' | 'both' | 'cms'
type DrawerTab = 'overview' | 'settings' | 'history'
type HistoryFilter = 'all' | 'active' | 'organized' | 'failed' | 'skipped'
type WashMode = 'none' | 'unwatched' | 'always'
type SettingsSection = 'delivery' | 'schedule' | 'sources' | 'filters'

const props = defineProps<{
  sub: RSSSubscription
  sources: RSSSourceMeta[]
  defaultSourceIds: string[]
  cmsEnabled: boolean
  busy: boolean
  historyItems: RSSItemRecord[]
  historyLoading: boolean
  clearingFailedItems: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'updated', sub: RSSSubscription, opts?: { check?: boolean }): void
  (e: 'backfill', sub: RSSSubscription): void
  (e: 'check', sub: RSSSubscription): void
  (e: 'share', sub: RSSSubscription): void
  (e: 'open-sources', sub: RSSSubscription): void
  (e: 'manage-rss'): void
  (e: 'load-workbench', sub: RSSSubscription): void
  (e: 'set-completed', sub: RSSSubscription, completed: boolean): void
  (e: 'remove', sub: RSSSubscription): void
  (e: 'clear-failed'): void
  (e: 'delivery-change', sub: RSSSubscription, target: DeliveryTarget): void
}>()

const activeTab = ref<DrawerTab>('overview')
const historyFilter = ref<HistoryFilter>('all')
const showMoreMenu = ref(false)
const brokenPoster = ref(false)
const copiedKey = ref('')
const saving = ref(false)
const saveError = ref('')
const advancedOpen = ref(false)

const sectionRefs: Record<SettingsSection, HTMLElement | null> = {
  delivery: null,
  schedule: null,
  sources: null,
  filters: null,
}

const intervalChoices = [
  { label: '30 分钟', value: 30 },
  { label: '1 小时', value: 60 },
  { label: '3 小时', value: 180 },
  { label: '6 小时', value: 360 },
  { label: '12 小时', value: 720 },
  { label: '24 小时', value: 1440 },
]

const resolutionChoices = [
  { label: '不限', value: 0 },
  { label: '720P+', value: 720 },
  { label: '1080P+', value: 1080 },
  { label: '4K', value: 2160 },
]

const washChoices: Array<{ value: WashMode; label: string; hint: string }> = [
  { value: 'none', label: '不洗版', hint: '已有剧集不重复覆盖，遵循全局版本策略。' },
  { value: 'unwatched', label: '未看高画质洗版', hint: '仅在 Jellyfin 未观看且出现严格更高画质时自动替换。' },
  { value: 'always', label: '始终高画质洗版', hint: '无论是否观看，出现严格更高画质即自动替换。' },
]

const deliveryChoices: Array<{ value: DeliveryTarget; label: string; short: string; desc: string }> = [
  {
    value: '115',
    label: '仅 115-direct',
    short: '仅 115',
    desc: '秒转存/离线入库本机 115 并整理生成 STRM，不推送 CMS。',
  },
  {
    value: 'both',
    label: '双端同步 (115+CMS)',
    short: '115+CMS',
    desc: '先入库 115，再校验 CMS Jellyfin 缺集推送（快照未就绪自动跳过）。',
  },
  {
    value: 'cms',
    label: '仅投递 CMS',
    short: '仅 CMS',
    desc: '发现新集直接加密推送至 CMS 独立 115 账号，不入库本机。',
  },
]

const posterGradients = [
  'linear-gradient(155deg, #2563eb 0%, #1d4ed8 46%, #0f172a 100%)',
  'linear-gradient(155deg, #0891b2 0%, #0f766e 48%, #042f2e 100%)',
  'linear-gradient(155deg, #7c3aed 0%, #4338ca 48%, #1e1b4b 100%)',
  'linear-gradient(155deg, #d97706 0%, #b45309 48%, #1c1917 100%)',
]

const posterFallbackBg = computed(() => {
  const id = props.sub.id || ''
  let h = 0
  for (let i = 0; i < id.length; i++) h = (h * 31 + id.charCodeAt(i)) >>> 0
  return posterGradients[h % posterGradients.length]
})

function normalizeTarget(v?: string): DeliveryTarget {
  return v === 'cms' || v === 'both' ? v : '115'
}

function splitList(text: string): string[] {
  return text
    .split(/[,，\n]+/)
    .map(s => s.trim())
    .filter(Boolean)
}

function joinList(list?: string[]): string {
  return (list || []).map(s => s.trim()).filter(Boolean).join(', ')
}

function sortedUnique(list: string[]): string[] {
  return [...new Set(list.map(s => s.trim()).filter(Boolean))].sort()
}

interface DraftState {
  name: string
  query: string
  delivery_target: DeliveryTarget
  auto_organize: boolean
  enabled: boolean
  smart_schedule: boolean
  interval_minutes: number
  follow_defaults: boolean
  sources: string[]
  min_resolution: number
  wash_mode: WashMode
  groups_text: string
  include_text: string
  exclude_text: string
  include_regex: string
  exclude_regex: string
  exclude_batch: boolean
  skip_in_library: boolean
  source_season: number
  season: number
  episode_offset: number
}

const draft = reactive<DraftState>({
  name: '',
  query: '',
  delivery_target: '115',
  auto_organize: true,
  enabled: true,
  smart_schedule: false,
  interval_minutes: 60,
  follow_defaults: true,
  sources: [],
  min_resolution: 0,
  wash_mode: 'none',
  groups_text: '',
  include_text: '',
  exclude_text: '',
  include_regex: '',
  exclude_regex: '',
  exclude_batch: false,
  skip_in_library: true,
  source_season: 0,
  season: 0,
  episode_offset: 0,
})

const baseline = ref('')

function makeDraftFromSub(sub: RSSSubscription): DraftState {
  const hasURL = Boolean(sub.custom_url?.trim())
  const originalSources = sub.sources || []
  const follow = !hasURL && !originalSources.length
  const washMode: WashMode = !sub.allow_upgrade
    ? 'none'
    : sub.skip_watched_upgrade === false
      ? 'always'
      : 'unwatched'
  return {
    name: sub.name || '',
    query: sub.query || '',
    delivery_target: normalizeTarget(sub.delivery_target),
    auto_organize: sub.auto_organize !== false,
    enabled: Boolean(sub.enabled),
    smart_schedule: Boolean(sub.smart_schedule),
    interval_minutes: sub.interval_minutes || 60,
    follow_defaults: follow,
    sources: follow ? [...props.defaultSourceIds] : [...originalSources],
    min_resolution: sub.min_resolution || 0,
    wash_mode: washMode,
    groups_text: joinList(sub.groups),
    include_text: joinList(sub.include_keywords),
    exclude_text: joinList(sub.exclude_keywords),
    include_regex: sub.include_regex?.trim() || '',
    exclude_regex: sub.exclude_regex?.trim() || '',
    exclude_batch: Boolean(sub.exclude_batch),
    skip_in_library: sub.skip_in_library !== false,
    source_season: sub.source_season || 0,
    season: sub.season || 0,
    episode_offset: sub.episode_offset || 0,
  }
}

function serializeDraft(d: DraftState): string {
  return JSON.stringify({
    name: d.name.trim(),
    query: d.query.trim(),
    delivery_target: d.delivery_target,
    auto_organize: d.auto_organize,
    enabled: d.enabled,
    smart_schedule: d.smart_schedule,
    interval_minutes: Number(d.interval_minutes) || 60,
    follow_defaults: d.follow_defaults,
    sources: d.follow_defaults ? [] : sortedUnique(d.sources),
    min_resolution: Number(d.min_resolution) || 0,
    wash_mode: d.wash_mode,
    groups: sortedUnique(splitList(d.groups_text)),
    include: sortedUnique(splitList(d.include_text)),
    exclude: sortedUnique(splitList(d.exclude_text)),
    include_regex: d.include_regex.trim(),
    exclude_regex: d.exclude_regex.trim(),
    exclude_batch: d.exclude_batch,
    skip_in_library: d.skip_in_library,
    source_season: Number(d.source_season) || 0,
    season: Number(d.season) || 0,
    episode_offset: Number(d.episode_offset) || 0,
  })
}

function resetDraftFromSub(sub: RSSSubscription) {
  const next = makeDraftFromSub(sub)
  Object.assign(draft, next)
  baseline.value = serializeDraft(next)
  saveError.value = ''
  advancedOpen.value = Boolean(
    next.include_regex ||
    next.exclude_regex ||
    next.exclude_batch ||
    !next.skip_in_library ||
    next.source_season > 0 ||
    next.season > 0 ||
    next.episode_offset !== 0,
  )
}

watch(
  () => props.sub.id,
  () => {
    brokenPoster.value = false
    activeTab.value = 'overview'
    historyFilter.value = 'all'
    showMoreMenu.value = false
    resetDraftFromSub(props.sub)
  },
  { immediate: true },
)

// Keep draft delivery_target & sources aligned if user switched them from the Overview instant controls
// or the RssSubscriptionSources modal while the settings form wasn't dirty.
watch(
  () => [props.sub.delivery_target, props.sub.enabled, props.sub.sources, props.sub.updated_at] as const,
  () => {
    if (!isDirty.value) {
      resetDraftFromSub(props.sub)
    }
  },
)

const isDirty = computed(() => serializeDraft(draft) !== baseline.value)
const hasCustomURL = computed(() => Boolean(props.sub.custom_url?.trim()))
const showDeliveryControls = computed(() => props.cmsEnabled || normalizeTarget(props.sub.delivery_target) !== '115')

const lifecycle = computed<'subscribing' | 'incomplete' | 'completed'>(() => {
  if (props.sub.progress?.lifecycle) return props.sub.progress.lifecycle
  if (props.sub.last_status === 'completed') return 'completed'
  if (props.sub.last_status === 'error' || !props.sub.enabled) return 'incomplete'
  return 'subscribing'
})

const canCheck = computed(() => props.sub.enabled && lifecycle.value !== 'completed' && props.sub.last_status !== 'checking')

const stateChip = computed(() => {
  const p = props.sub.progress
  if (lifecycle.value === 'completed') return { label: '已完成', cls: 'st-pill-done' }
  if (props.sub.last_status === 'checking') return { label: '首轮搜源中…', cls: 'st-pill-info' }
  if (p && p.downloading_episodes > 0) {
    const pct = p.offline_avg_percent ? ` ${p.offline_avg_percent.toFixed(0)}%` : ''
    return { label: `离线中${pct}`, cls: 'st-pill-warn' }
  }
  if (p && p.organizing_episodes > 0) return { label: `整理中 ${p.organizing_episodes}集`, cls: 'st-pill-info' }
  if (lifecycle.value === 'incomplete') {
    if (p && p.missing_episodes > 0) return { label: `未完成 · 缺 ${p.missing_episodes} 集`, cls: 'st-pill-warn' }
    if (props.sub.last_status === 'error') return { label: '未完成 · 异常', cls: 'st-pill-err' }
    if (!props.sub.enabled) return { label: '未完成 · 已暂停', cls: 'st-pill-muted' }
    return { label: '未完成', cls: 'st-pill-warn' }
  }
  return { label: '订阅中', cls: 'st-pill-info' }
})

const progressDenom = computed(() => {
  const p = props.sub.progress
  if (!p) return 0
  return Math.max(p.tmdb_total_episodes || 0, p.total_episodes || 0)
})

const metaLine = computed(() => {
  const p = props.sub.progress
  const parts: string[] = []
  if (props.sub.tmdb_kind === 'movie') {
    parts.push(p && p.organized_episodes >= 1 ? '电影 · 已入库' : '电影 · 等待可用资源')
  } else {
    if (p?.tmdb_ended) parts.push('TMDB 已完结')
    else if (p?.tmdb_status) parts.push('TMDB 连载中')
    if (progressDenom.value > 0) parts.push(`${p?.organized_episodes || 0} / ${progressDenom.value} 集`)
    if (p?.next_episode_text && !p.tmdb_ended) parts.push(`下集 ${p.next_episode_text}`)
  }
  if (props.sub.min_resolution) parts.push(`≥${props.sub.min_resolution >= 2160 ? '4K' : `${props.sub.min_resolution}P`}`)
  if (props.sub.tmdb_id) parts.push(`${props.sub.tmdb_kind || 'tv'}:${props.sub.tmdb_id}`)
  return parts.join(' · ') || '等待首次巡检'
})

const scheduleSummary = computed(() => {
  const iv = intervalChoices.find(c => c.value === props.sub.interval_minutes)?.label || `${props.sub.interval_minutes} 分钟`
  if (!props.sub.enabled) return '已暂停自动巡检'
  if (props.sub.smart_schedule) return `智能排期 · 基础每 ${iv}`
  return `固定每 ${iv} 巡检`
})

const scheduleDetailLine = computed(() => {
  const sc = props.sub.schedule
  if (!sc) return ''
  if (sc.mode === 'completed' || sc.mode === 'paused') return sc.reason || ''
  let line = sc.reason || ''
  if (sc.next_check_at && !sc.due) {
    line += ` · 下次搜索 ${formatDateTime(sc.next_check_at)}`
  } else if (sc.due) {
    line += ' · 已到期，下个周期内搜索'
  }
  return line
})

const scheduleTone = computed(() => {
  switch (props.sub.schedule?.mode) {
    case 'smart_window':
      return 'tone-accent'
    case 'smart_backoff':
    case 'smart_upgrade':
      return 'tone-warn'
    default:
      return 'tone-muted'
  }
})

const followsDefaults = computed(() => !hasCustomURL.value && !(props.sub.sources?.length))
const savedSourceNames = computed(() => {
  const ids = followsDefaults.value ? props.defaultSourceIds : props.sub.sources || []
  const names = ids.map(id => props.sources.find(s => s.id === id)?.name || id)
  if (hasCustomURL.value) names.push('专用 RSS')
  return names
})

const currentDeliveryMeta = computed(() => {
  const target = normalizeTarget(props.sub.delivery_target)
  return deliveryChoices.find(c => c.value === target) || deliveryChoices[0]
})

const filterSummaryTags = computed(() => {
  const tags: Array<{ label: string; warn?: boolean; accent?: boolean }> = []
  if (props.sub.groups?.length) {
    tags.push({ label: `压制组: ${props.sub.groups.join(' / ')}`, warn: true })
  }
  if (props.sub.include_keywords?.length) {
    tags.push({ label: `含: ${props.sub.include_keywords.join('、')}`, accent: true })
  }
  if (props.sub.include_regex?.trim()) {
    tags.push({ label: '含正则', accent: true })
  }
  if (props.sub.exclude_keywords?.length) {
    tags.push({ label: `排: ${props.sub.exclude_keywords.join('、')}` })
  }
  if (props.sub.exclude_regex?.trim()) {
    tags.push({ label: '排正则' })
  }
  if (props.sub.allow_upgrade) {
    tags.push({ label: props.sub.skip_watched_upgrade === false ? '始终洗版' : '未看洗版', accent: true })
  }
  if (props.sub.exclude_batch) {
    tags.push({ label: '排除合集' })
  }
  if ((props.sub.source_season || 0) > 0 || (props.sub.season || 0) > 0 || (props.sub.episode_offset || 0) !== 0) {
    const parts: string[] = []
    if ((props.sub.source_season || 0) > 0) parts.push(`源S${String(props.sub.source_season).padStart(2, '0')}`)
    if ((props.sub.season || 0) > 0) parts.push(`→S${String(props.sub.season).padStart(2, '0')}`)
    if ((props.sub.episode_offset || 0) !== 0) parts.push(`${(props.sub.episode_offset || 0) > 0 ? '+' : ''}${props.sub.episode_offset}集`)
    tags.push({ label: parts.join(' ') })
  }
  return tags
})

const currentWashHint = computed(() => washChoices.find(c => c.value === draft.wash_mode)?.hint || '')

const sourceGroups = computed(() => [
  { name: '常驻 RSS', custom: true, items: props.sources.filter(s => s.id.startsWith('rss:')) },
  { name: '内置检索源', custom: false, items: props.sources.filter(s => !s.id.startsWith('rss:')) },
])

const draftSelectedSources = computed({
  get: () => (draft.follow_defaults ? props.defaultSourceIds : draft.sources),
  set: (ids: string[]) => {
    draft.sources = ids
  },
})

const otherSavedSourceIds = computed(() =>
  (props.sub.sources || []).filter(id => !props.sources.some(s => s.id === id)),
)

const availableDraftSources = computed(() =>
  draftSelectedSources.value.filter(id => props.sources.some(s => s.id === id) || id.startsWith('tg:')),
)

const draftValidationError = computed(() => {
  if (!draft.name.trim()) return '订阅名称不能为空。'
  if (!hasCustomURL.value) {
    if (!availableDraftSources.value.length) return '请至少选择一个可用的检索源。'
    if (!draft.query.trim() && !availableDraftSources.value.some(id => id.startsWith('rss:'))) {
      return '当前订阅没有关键词，请至少保留一个常驻 RSS 源。'
    }
  }
  return ''
})

const canSaveDraft = computed(() =>
  canWrite.value && !saving.value && !props.busy && isDirty.value && !draftValidationError.value,
)

const failedHistoryCount = computed(() => props.historyItems.filter(i => i.status === 'failed').length)

const filteredHistoryItems = computed(() => {
  const list = props.historyItems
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

const recentHistoryItems = computed(() => props.historyItems.slice(0, 3))

const controlsDisabled = computed(() => !canWrite.value || props.busy || saving.value)

function formatSpeed(bps?: number): string {
  if (!bps || bps <= 0) return ''
  return `${formatBytes(bps)}/s`
}

function formatEpisode(season?: number, ep?: number, epEnd?: number): string {
  if (!ep) return ''
  const s = `S${String(season || 1).padStart(2, '0')}`
  const e1 = `E${String(ep).padStart(2, '0')}`
  if (epEnd && epEnd > ep) return `${s}${e1}-E${String(epEnd).padStart(2, '0')}`
  return `${s}${e1}`
}

function itemBadge(status: RSSItemRecord['status']): { status: string; label: string } {
  switch (status) {
    case 'organized':
      return { status: 'completed', label: '已入库' }
    case 'organizing':
      return { status: 'running', label: '整理中' }
    case 'downloading':
    case 'queued':
      return { status: 'running', label: '离线中' }
    case 'completed':
      return { status: 'info', label: '已离线' }
    case 'failed':
      return { status: 'failed', label: '失败' }
    default:
      return { status: 'neutral', label: '跳过' }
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

function isShare115URL(value?: string): boolean {
  return Boolean(value && /^https?:\/\//i.test(value))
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

function jumpToSettings(section: SettingsSection) {
  activeTab.value = 'settings'
  void nextTick(() => {
    sectionRefs[section]?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  })
}

function jumpToHistory(filter: HistoryFilter = 'all') {
  historyFilter.value = filter
  activeTab.value = 'history'
}

function onQuickDeliverySelect(target: DeliveryTarget) {
  if (controlsDisabled.value || normalizeTarget(props.sub.delivery_target) === target) return
  emit('delivery-change', props.sub, target)
}

function handleManageRSS() {
  if (isDirty.value && !window.confirm('放弃当前未保存的配置修改，前往管理常驻 RSS？')) return
  emit('manage-rss')
}

async function saveDraft(checkAfter: boolean) {
  if (!canSaveDraft.value) return
  if (checkAfter && !canCheck.value && !draft.enabled) return
  saving.value = true
  saveError.value = ''
  try {
    const groups = splitList(draft.groups_text)
    const inc = splitList(draft.include_text)
    const exc = splitList(draft.exclude_text)
    const allowUpgrade = draft.wash_mode !== 'none'
    const skipWatched = draft.wash_mode !== 'always'
    const { item } = await rssApi.updateSubscription(props.sub.id, {
      name: draft.name.trim(),
      query: draft.query.trim(),
      delivery_target: draft.delivery_target,
      auto_organize: draft.auto_organize,
      enabled: draft.enabled,
      smart_schedule: props.sub.tmdb_id ? draft.smart_schedule : false,
      interval_minutes: draft.interval_minutes,
      sources: draft.follow_defaults ? [] : draft.sources,
      sources_set: true,
      min_resolution: draft.min_resolution,
      allow_upgrade: allowUpgrade,
      skip_watched_upgrade: skipWatched,
      groups,
      groups_set: true,
      include_keywords: inc,
      include_set: true,
      exclude_keywords: exc,
      exclude_set: true,
      include_regex: draft.include_regex.trim(),
      exclude_regex: draft.exclude_regex.trim(),
      exclude_batch: draft.exclude_batch,
      skip_in_library: draft.skip_in_library,
      source_season: Math.max(0, Number(draft.source_season) || 0),
      season: Math.max(0, Number(draft.season) || 0),
      episode_offset: Number(draft.episode_offset) || 0,
    })
    resetDraftFromSub(item)
    pushToast(`已保存「${item.name}」的订阅配置${checkAfter ? '，正在巡检' : ''}`, 'ok')
    emit('updated', item, { check: checkAfter })
  } catch (err) {
    saveError.value = err instanceof Error ? err.message : '保存订阅配置失败，请重试。'
    reportError(err, '保存订阅配置失败')
  } finally {
    saving.value = false
  }
}

function closeMoreMenu() {
  showMoreMenu.value = false
}

onMounted(() => window.addEventListener('click', closeMoreMenu))
onBeforeUnmount(() => window.removeEventListener('click', closeMoreMenu))
</script>

<template>
  <div class="drawer-backdrop" @click.self="emit('close')">
    <aside class="sub-detail-drawer" role="dialog" aria-modal="true" :aria-label="sub.name">
      <!-- Fixed Clean Hero Header -->
      <header class="sd-head">
        <div class="sd-hero">
          <div class="sd-poster-wrap">
            <img
              v-if="sub.progress?.poster_url && !brokenPoster"
              :src="sub.progress.poster_url"
              :alt="sub.name"
              class="sd-poster-img"
              @error="brokenPoster = true"
            />
            <div v-else class="sd-poster-fallback" :style="{ background: posterFallbackBg }">
              <span>{{ (sub.name || '?').slice(0, 2) }}</span>
            </div>
          </div>
          <div class="sd-hero-meta">
            <div class="sd-title-row">
              <strong class="sd-title">{{ sub.name }}</strong>
              <span class="st-pill" :class="stateChip.cls">{{ stateChip.label }}</span>
            </div>
            <div class="sd-sub-line">{{ metaLine }}</div>
            <div class="sd-ops">
              <button
                v-if="(sub.progress?.missing_episodes || 0) > 0"
                type="button"
                class="btn btn-primary btn-sm"
                :disabled="controlsDisabled"
                @click="emit('backfill', sub)"
              >
                <CloudDownload :size="13" /> 补齐缺失 ({{ sub.progress?.missing_episodes }})
              </button>
              <button
                type="button"
                class="btn btn-sm"
                :class="{ 'btn-primary': !(sub.progress?.missing_episodes || 0) }"
                :disabled="controlsDisabled"
                @click="emit('check', sub)"
              >
                <RefreshCw :size="13" :class="{ spin: busy }" /> 立即巡检
              </button>
              <button
                v-if="(sub.progress?.organized_episodes || sub.organized_count || 0) > 0 && normalizeTarget(sub.delivery_target) !== 'cms'"
                type="button"
                class="btn btn-sm"
                :disabled="controlsDisabled"
                @click="emit('share', sub)"
              >
                <Share2 :size="13" /> 生成分享
              </button>
              <div class="sd-more-wrap" @click.stop>
                <button
                  type="button"
                  class="btn btn-sm btn-ghost btn-icon"
                  aria-label="更多操作"
                  title="更多操作"
                  @click="showMoreMenu = !showMoreMenu"
                >
                  <MoreHorizontal :size="15" />
                </button>
                <div v-if="showMoreMenu" class="sd-more-menu" role="menu">
                  <button
                    type="button"
                    class="sd-menu-item"
                    @click="showMoreMenu = false; emit('load-workbench', sub)"
                  >
                    <SlidersHorizontal :size="13" /> 载入搜索工作台调试
                  </button>
                  <button
                    v-if="lifecycle !== 'completed'"
                    type="button"
                    class="sd-menu-item"
                    :disabled="controlsDisabled"
                    @click="showMoreMenu = false; emit('set-completed', sub, true)"
                  >
                    <CheckCircle2 :size="13" /> 标为已完成
                  </button>
                  <button
                    v-else
                    type="button"
                    class="sd-menu-item"
                    :disabled="controlsDisabled"
                    @click="showMoreMenu = false; emit('set-completed', sub, false)"
                  >
                    <RotateCcw :size="13" /> 移回订阅中
                  </button>
                  <div class="sd-menu-divider" />
                  <button
                    type="button"
                    class="sd-menu-item danger"
                    :disabled="controlsDisabled"
                    @click="showMoreMenu = false; emit('remove', sub)"
                  >
                    <Trash2 :size="13" /> 删除订阅
                  </button>
                </div>
              </div>
            </div>
          </div>
        </div>
        <button type="button" class="btn btn-ghost btn-sm btn-icon sd-close" aria-label="关闭" @click="emit('close')">
          <X :size="16" />
        </button>
      </header>

      <!-- 3 Clean Tabs -->
      <nav class="sd-tabs" role="tablist" aria-label="订阅详情分页">
        <button
          type="button"
          role="tab"
          :aria-selected="activeTab === 'overview'"
          class="sd-tab"
          :class="{ active: activeTab === 'overview' }"
          @click="activeTab = 'overview'"
        >
          概览与剧集
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="activeTab === 'settings'"
          class="sd-tab"
          :class="{ active: activeTab === 'settings' }"
          @click="activeTab = 'settings'"
        >
          订阅配置
          <i v-if="isDirty" class="sd-dot warn" title="有未保存的修改" />
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="activeTab === 'history'"
          class="sd-tab"
          :class="{ active: activeTab === 'history' }"
          @click="activeTab = 'history'"
        >
          抓取记录
          <span v-if="historyItems.length" class="sd-tab-count num">{{ historyItems.length }}</span>
          <i v-if="failedHistoryCount > 0" class="sd-dot err" :title="`${failedHistoryCount} 条失败记录`" />
        </button>
      </nav>

      <!-- Body -->
      <div class="sd-body">
        <!-- TAB 1: Overview & Episodes -->
        <div v-show="activeTab === 'overview'" class="sd-pane">
          <!-- Delivery Target Instant Switcher Card -->
          <section class="sd-card sd-delivery-card">
            <div class="sd-delivery-top">
              <div>
                <div class="sd-card-kicker">入库与同步目标</div>
                <div class="sd-delivery-desc">{{ currentDeliveryMeta.desc }}</div>
              </div>
              <button
                v-if="!showDeliveryControls"
                type="button"
                class="sd-link-btn"
                @click="jumpToSettings('delivery')"
              >
                查看说明 <ChevronRight :size="13" />
              </button>
            </div>
            <div v-if="showDeliveryControls" class="sd-seg-3" role="radiogroup" aria-label="入库目标快速切换">
              <button
                v-for="opt in deliveryChoices"
                :key="opt.value"
                type="button"
                role="radio"
                :aria-checked="normalizeTarget(sub.delivery_target) === opt.value"
                class="sd-seg-btn"
                :class="{ active: normalizeTarget(sub.delivery_target) === opt.value, dual: opt.value === 'both' }"
                :disabled="controlsDisabled"
                @click="onQuickDeliverySelect(opt.value)"
              >
                <Check v-if="normalizeTarget(sub.delivery_target) === opt.value" :size="13" />
                <span>{{ opt.short }}</span>
              </button>
            </div>
            <div v-else class="sd-delivery-single">
              <span class="chip subtle-chip">仅 115-direct 入库</span>
              <span class="sd-muted">启用 CMS 推送后，可在此一键切换「双端 115+CMS」或「仅 CMS」。</span>
            </div>
          </section>

          <!-- Compact Configuration Summary Grid -->
          <section class="sd-summary-grid">
            <button type="button" class="sd-summary-tile" @click="jumpToSettings('schedule')">
              <div class="sd-tile-head">
                <span>巡检与排期</span>
                <span class="sd-tile-action">修改 <ChevronRight :size="12" /></span>
              </div>
              <strong class="sd-tile-main">{{ scheduleSummary }}</strong>
              <span v-if="scheduleDetailLine" class="sd-tile-sub" :class="scheduleTone">{{ scheduleDetailLine }}</span>
            </button>

            <div class="sd-summary-tile sd-tile-static">
              <div class="sd-tile-head">
                <span>检索源</span>
                <button
                  type="button"
                  class="btn btn-sm source-btn sd-src-btn"
                  :disabled="controlsDisabled"
                  @click="emit('open-sources', sub)"
                >
                  <Rss :size="12" /> 编辑检索源
                </button>
              </div>
              <div class="sd-tile-main sd-source-text">
                {{ followsDefaults ? '跟随默认 · ' : '' }}{{ savedSourceNames.join('、') || '未配置' }}
              </div>
              <button type="button" class="sd-link-inline" @click="jumpToSettings('sources')">
                在配置页内联勾选 ›
              </button>
            </div>

            <button type="button" class="sd-summary-tile sd-tile-wide" @click="jumpToSettings('filters')">
              <div class="sd-tile-head">
                <span>画质与过滤规则</span>
                <span class="sd-tile-action">调整规则 <ChevronRight :size="12" /></span>
              </div>
              <div v-if="filterSummaryTags.length" class="sd-chip-wrap">
                <span
                  v-for="(t, i) in filterSummaryTags"
                  :key="i"
                  class="sd-rule-chip"
                  :class="{ warn: t.warn, accent: t.accent }"
                >
                  {{ t.label }}
                </span>
              </div>
              <div v-else class="sd-tile-sub tone-muted">
                不限压制组 · 无额外关键词限制 · 不洗版（点击配置）
              </div>
            </button>
          </section>

          <!-- Quiet Last-Check Strip -->
          <div class="sd-status-strip" :class="{ err: sub.last_status === 'error' }">
            <span>上次巡检：{{ sub.last_checked_at ? formatDateTime(sub.last_checked_at) : '尚未巡检' }}</span>
            <span v-if="sub.last_message">· {{ sub.last_message }}</span>
            <button
              v-if="(sub.progress?.failed_link_count || 0) > 0"
              type="button"
              class="sd-strip-alert"
              @click="jumpToHistory('failed')"
            >
              已排除失效 {{ sub.progress?.failed_link_count }} 条 →
            </button>
          </div>

          <!-- Episode Matrix -->
          <section v-if="sub.progress?.seasons?.length" class="ep-matrix-box">
            <div class="ep-matrix-head">
              <strong>逐集入库状态</strong>
              <div class="ep-legend">
                <span class="leg-item"><i class="leg-dot st-organized" />已入库</span>
                <span class="leg-item"><i class="leg-dot st-organizing" />整理中</span>
                <span class="leg-item"><i class="leg-dot st-downloading" />离线中</span>
                <span class="leg-item"><i class="leg-dot st-failed" />失效</span>
                <span class="leg-item"><i class="leg-dot st-missing" />缺集</span>
                <span class="leg-item"><i class="leg-dot st-unaired" />未播出</span>
              </div>
            </div>
            <div v-for="sp in sub.progress.seasons" :key="sp.season" class="ep-season-block">
              <div class="ep-season-label">
                <span class="mono">第 {{ sp.season }} 季</span>
                <span class="sd-muted">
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
          </section>

          <!-- Recent 3 Activity Teaser -->
          <section class="sd-card">
            <div class="sd-card-head">
              <strong>最近动态</strong>
              <button
                v-if="historyItems.length > 0"
                type="button"
                class="sd-link-btn"
                @click="jumpToHistory('all')"
              >
                查看全部 {{ historyItems.length }} 条 <ChevronRight :size="13" />
              </button>
            </div>
            <div v-if="historyLoading" class="sd-empty-sm">加载记录中…</div>
            <div v-else-if="recentHistoryItems.length" class="sd-hist-list">
              <div v-for="it in recentHistoryItems" :key="it.id" class="sd-hist-row">
                <StatusBadge :status="itemBadge(it.status).status" :label="itemBadge(it.status).label" />
                <span v-if="formatEpisode(it.season, it.episode, it.episode_end)" class="chip accent mono">
                  {{ formatEpisode(it.season, it.episode, it.episode_end) }}
                </span>
                <span class="sd-hist-title" :title="it.title">{{ it.title }}</span>
                <span class="sd-hist-time">{{ formatDateTime(it.updated_at) }}</span>
              </div>
            </div>
            <div v-else class="sd-empty-sm">暂无抓取记录</div>
          </section>
        </div>

        <!-- TAB 2: Unified Subscription Settings -->
        <div v-show="activeTab === 'settings'" class="sd-pane">
          <!-- Section 1: Delivery Target -->
          <section :ref="el => { sectionRefs.delivery = el as HTMLElement | null }" class="sd-card">
            <div class="sd-section-head">
              <strong>1. 入库与同步目标</strong>
              <span class="sd-muted">单独控制本订阅的投递去向，优先级高于全局默认开关</span>
            </div>

            <div v-if="showDeliveryControls" class="sd-target-cards" role="radiogroup" aria-label="入库与同步目标">
              <label
                v-for="opt in deliveryChoices"
                :key="opt.value"
                class="sd-target-card"
                :class="{ active: draft.delivery_target === opt.value, dual: opt.value === 'both' }"
              >
                <input v-model="draft.delivery_target" type="radio" :value="opt.value" :disabled="controlsDisabled" />
                <div class="sd-target-card-top">
                  <strong>{{ opt.label }}</strong>
                  <span class="sd-radio-mark" />
                </div>
                <small>{{ opt.desc }}</small>
              </label>
            </div>
            <div v-else class="sd-inline-note">
              当前尚未启用 CMS 推送，默认仅入库 115-direct。如需「双端同步」或「仅投递 CMS」，请先在「外部源与推送」中配置 CMS。
            </div>

            <div v-if="draft.delivery_target !== 'cms'" class="sd-toggle-row sd-divider-top">
              <div>
                <strong>自动刮削整理与 STRM</strong>
                <small>115 离线完成后自动重命名云端原文件、生成 STRM 并刷新 Jellyfin</small>
              </div>
              <button
                type="button"
                class="switch"
                :class="{ on: draft.auto_organize }"
                role="switch"
                :aria-checked="draft.auto_organize"
                :disabled="controlsDisabled"
                @click="draft.auto_organize = !draft.auto_organize"
              />
            </div>
          </section>

          <!-- Section 2: Schedule & Polling -->
          <section :ref="el => { sectionRefs.schedule = el as HTMLElement | null }" class="sd-card">
            <div class="sd-section-head">
              <strong>2. 巡检与排期</strong>
              <span class="sd-muted">控制后台何时主动搜索新资源</span>
            </div>

            <div class="sd-toggle-row">
              <div>
                <strong>定时自动巡检</strong>
                <small>暂停后不会自动触发搜源，但仍可手动点击「立即巡检」或「补齐缺失」</small>
              </div>
              <button
                type="button"
                class="switch"
                :class="{ on: draft.enabled }"
                role="switch"
                :aria-checked="draft.enabled"
                :disabled="controlsDisabled"
                @click="draft.enabled = !draft.enabled"
              />
            </div>

            <div class="sd-toggle-row sd-divider-top">
              <div>
                <strong>TMDB 播出日智能排期</strong>
                <small>{{ sub.tmdb_id ? '按分集播出日唤醒搜索，未到播出日自动休眠节省请求' : '未绑定 TMDB，仅支持固定周期巡检' }}</small>
              </div>
              <button
                type="button"
                class="switch"
                :class="{ on: draft.smart_schedule && Boolean(sub.tmdb_id) }"
                role="switch"
                :aria-checked="draft.smart_schedule && Boolean(sub.tmdb_id)"
                :disabled="controlsDisabled || !sub.tmdb_id"
                @click="draft.smart_schedule = !draft.smart_schedule"
              />
            </div>

            <div class="sd-field sd-divider-top">
              <span class="sd-field-label">巡检周期</span>
              <div class="sd-pill-group">
                <button
                  v-for="p in intervalChoices"
                  :key="p.value"
                  type="button"
                  class="sd-pill-opt"
                  :class="{ active: draft.interval_minutes === p.value }"
                  :disabled="controlsDisabled"
                  @click="draft.interval_minutes = p.value"
                >
                  {{ p.label }}
                </button>
              </div>
            </div>

            <div v-if="scheduleDetailLine" class="sd-hint-box" :class="scheduleTone">
              {{ scheduleDetailLine }}
            </div>
          </section>

          <!-- Section 3: Sources -->
          <section :ref="el => { sectionRefs.sources = el as HTMLElement | null }" class="sd-card">
            <div class="sd-section-head sd-section-head-row">
              <div>
                <strong>3. 检索源</strong>
                <span class="sd-muted">仅修改当前订阅的搜索来源</span>
              </div>
              <button type="button" class="sd-link-btn" @click="handleManageRSS">
                管理常驻 RSS <ChevronRight :size="13" />
              </button>
            </div>

            <div v-if="!hasCustomURL && draft.query.trim()" class="sd-toggle-row">
              <div>
                <strong>跟随默认检索源</strong>
                <small>开启后每次巡检自动使用最新默认源；关闭后可逐个指定</small>
              </div>
              <button
                type="button"
                class="switch"
                :class="{ on: draft.follow_defaults }"
                role="switch"
                :aria-checked="draft.follow_defaults"
                :disabled="controlsDisabled"
                @click="draft.follow_defaults = !draft.follow_defaults"
              />
            </div>
            <div v-else-if="hasCustomURL" class="sd-inline-note">
              已保留此订阅的专用 RSS 链接，可在下方叠加其他来源。
            </div>

            <div v-for="group in sourceGroups" :key="group.name" class="sd-src-group">
              <div class="sd-field-label">{{ group.name }}</div>
              <div v-if="group.items.length" class="sd-src-grid">
                <label
                  v-for="src in group.items"
                  :key="src.id"
                  class="sd-src-opt"
                  :class="{ checked: draftSelectedSources.includes(src.id), disabled: draft.follow_defaults || controlsDisabled }"
                  :title="src.description"
                >
                  <input
                    v-model="draftSelectedSources"
                    type="checkbox"
                    :value="src.id"
                    :disabled="draft.follow_defaults || controlsDisabled || (!draft.query.trim() && !group.custom && !(sub.sources || []).includes(src.id))"
                  />
                  <span>{{ src.name }}</span>
                </label>
              </div>
              <div v-else class="sd-muted" style="font-size: 12px">尚无启用的常驻 RSS</div>
            </div>

            <div v-if="otherSavedSourceIds.length && !draft.follow_defaults" class="sd-src-group">
              <div class="sd-field-label">其他已保存来源</div>
              <div class="sd-src-grid">
                <label v-for="id in otherSavedSourceIds" :key="id" class="sd-src-opt checked">
                  <input v-model="draftSelectedSources" type="checkbox" :value="id" :disabled="controlsDisabled" />
                  <span>{{ id }}{{ id.startsWith('tg:') ? '' : '（已停用或移除）' }}</span>
                </label>
              </div>
            </div>
          </section>

          <!-- Section 4: Quality, Filters & Season Mapping -->
          <section :ref="el => { sectionRefs.filters = el as HTMLElement | null }" class="sd-card">
            <div class="sd-section-head sd-section-head-row">
              <div>
                <strong>4. 画质、过滤与季集映射</strong>
                <span class="sd-muted">直接在此调整所有筛选规则，无需跳回搜索页</span>
              </div>
              <button type="button" class="sd-link-btn" @click="emit('load-workbench', sub)">
                <SlidersHorizontal :size="12" /> 工作台调试
              </button>
            </div>

            <div class="sd-grid-2">
              <label class="sd-field">
                <span class="sd-field-label">订阅名称</span>
                <input v-model="draft.name" class="input" :disabled="controlsDisabled" placeholder="订阅显示名称" />
              </label>
              <label class="sd-field">
                <span class="sd-field-label">搜索关键词</span>
                <input v-model="draft.query" class="input" :disabled="controlsDisabled" placeholder="例如：沧元图" />
              </label>
            </div>

            <div class="sd-grid-2">
              <div class="sd-field">
                <span class="sd-field-label">最低画质</span>
                <div class="sd-pill-group">
                  <button
                    v-for="r in resolutionChoices"
                    :key="r.value"
                    type="button"
                    class="sd-pill-opt"
                    :class="{ active: draft.min_resolution === r.value }"
                    :disabled="controlsDisabled"
                    @click="draft.min_resolution = r.value"
                  >
                    {{ r.label }}
                  </button>
                </div>
              </div>
              <div class="sd-field">
                <span class="sd-field-label">洗版策略</span>
                <div class="sd-pill-group">
                  <button
                    v-for="w in washChoices"
                    :key="w.value"
                    type="button"
                    class="sd-pill-opt"
                    :class="{ active: draft.wash_mode === w.value }"
                    :disabled="controlsDisabled"
                    @click="draft.wash_mode = w.value"
                  >
                    {{ w.label }}
                  </button>
                </div>
                <span class="sd-field-hint">{{ currentWashHint }}</span>
              </div>
            </div>

            <div class="sd-field">
              <div class="sd-field-label-row">
                <span class="sd-field-label">压制组限制</span>
                <button
                  v-if="draft.groups_text.trim()"
                  type="button"
                  class="sd-link-inline warn"
                  :disabled="controlsDisabled"
                  @click="draft.groups_text = ''"
                >
                  清空限制（匹配所有压制组）
                </button>
              </div>
              <input
                v-model="draft.groups_text"
                class="input"
                :class="{ 'sd-input-warn': draft.groups_text.trim() }"
                :disabled="controlsDisabled"
                placeholder="留空不限压制组；多个用逗号分隔，例如：GM-Team, 幻樱"
              />
            </div>

            <div class="sd-grid-2">
              <label class="sd-field">
                <span class="sd-field-label">必须包含关键词</span>
                <input
                  v-model="draft.include_text"
                  class="input"
                  :disabled="controlsDisabled"
                  placeholder="逗号分隔，留空不限"
                />
              </label>
              <label class="sd-field">
                <span class="sd-field-label">排除关键词</span>
                <input
                  v-model="draft.exclude_text"
                  class="input"
                  :disabled="controlsDisabled"
                  placeholder="逗号分隔，例如：TC, 枪版"
                />
              </label>
            </div>

            <!-- Collapsible Advanced Rules -->
            <div class="sd-advanced">
              <button type="button" class="sd-adv-toggle" @click="advancedOpen = !advancedOpen">
                <Filter :size="13" />
                <span>高级规则（正则 / 合集 / 季号映射 / 集数偏移）</span>
                <ChevronRight :size="14" class="sd-adv-arrow" :class="{ open: advancedOpen }" />
              </button>
              <div v-if="advancedOpen" class="sd-adv-body">
                <div class="sd-grid-2">
                  <label class="sd-field">
                    <span class="sd-field-label">包含正则</span>
                    <input v-model="draft.include_regex" class="input mono" :disabled="controlsDisabled" placeholder="可选" />
                  </label>
                  <label class="sd-field">
                    <span class="sd-field-label">排除正则</span>
                    <input v-model="draft.exclude_regex" class="input mono" :disabled="controlsDisabled" placeholder="可选" />
                  </label>
                </div>

                <div class="sd-toggle-row">
                  <div>
                    <strong>排除合集与非正片</strong>
                    <small>过滤多集打包或 OST/番外，仅抓单集更新</small>
                  </div>
                  <button
                    type="button"
                    class="switch"
                    :class="{ on: draft.exclude_batch }"
                    role="switch"
                    :aria-checked="draft.exclude_batch"
                    :disabled="controlsDisabled"
                    @click="draft.exclude_batch = !draft.exclude_batch"
                  />
                </div>

                <div class="sd-toggle-row sd-divider-top">
                  <div>
                    <strong>跳过库内已有剧集</strong>
                    <small>默认开启；避免重复抓取已经整理入库的集数</small>
                  </div>
                  <button
                    type="button"
                    class="switch"
                    :class="{ on: draft.skip_in_library }"
                    role="switch"
                    :aria-checked="draft.skip_in_library"
                    :disabled="controlsDisabled"
                    @click="draft.skip_in_library = !draft.skip_in_library"
                  />
                </div>

                <div class="sd-grid-3 sd-divider-top" style="padding-top: 10px">
                  <label class="sd-field">
                    <span class="sd-field-label">只抓源季号</span>
                    <input v-model.number="draft.source_season" type="number" min="0" class="input mono" :disabled="controlsDisabled" />
                  </label>
                  <label class="sd-field">
                    <span class="sd-field-label">映射目标季号</span>
                    <input v-model.number="draft.season" type="number" min="0" class="input mono" :disabled="controlsDisabled" />
                  </label>
                  <label class="sd-field">
                    <span class="sd-field-label">集数偏移</span>
                    <input v-model.number="draft.episode_offset" type="number" class="input mono" :disabled="controlsDisabled" />
                  </label>
                </div>
                <div class="sd-field-hint">季号填 0 表示自动识别；偏移用于修正字幕组连续集号与 TMDB 分季不一致的情况。</div>
              </div>
            </div>
          </section>
        </div>

        <!-- TAB 3: Full-Height History -->
        <div v-show="activeTab === 'history'" class="sd-pane">
          <div class="sd-hist-toolbar">
            <div class="sd-pill-group">
              <button type="button" class="sd-pill-opt" :class="{ active: historyFilter === 'all' }" @click="historyFilter = 'all'">全部</button>
              <button type="button" class="sd-pill-opt" :class="{ active: historyFilter === 'active' }" @click="historyFilter = 'active'">进行中</button>
              <button type="button" class="sd-pill-opt" :class="{ active: historyFilter === 'organized' }" @click="historyFilter = 'organized'">已入库</button>
              <button type="button" class="sd-pill-opt" :class="{ active: historyFilter === 'failed' }" @click="historyFilter = 'failed'">
                失败<template v-if="failedHistoryCount"> ({{ failedHistoryCount }})</template>
              </button>
              <button type="button" class="sd-pill-opt" :class="{ active: historyFilter === 'skipped' }" @click="historyFilter = 'skipped'">跳过</button>
            </div>
            <button
              v-if="failedHistoryCount > 0"
              type="button"
              class="btn btn-sm"
              :disabled="!canWrite || clearingFailedItems"
              @click="emit('clear-failed')"
            >
              <Trash2 :size="12" /> {{ clearingFailedItems ? '清理中…' : '清理失效记录' }}
            </button>
          </div>

          <div v-if="historyLoading" class="sd-empty-lg">加载记录中…</div>
          <div v-else-if="filteredHistoryItems.length" class="sd-hist-cards">
            <div v-for="it in filteredHistoryItems" :key="it.id" class="sd-hist-card">
              <div class="sd-hist-card-top">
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
                <span class="sd-hist-time" style="margin-left: auto">{{ formatDateTime(it.updated_at) }}</span>
              </div>
              <div class="sd-hist-card-mid">
                <span class="sd-hist-card-title" :title="it.title">{{ it.title }}</span>
                <div class="sd-hist-card-actions">
                  <a
                    v-if="isShare115URL(it.magnet)"
                    :href="it.magnet"
                    target="_blank"
                    rel="noopener noreferrer"
                    class="sd-link-inline"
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
                </div>
              </div>
              <div v-if="it.error" class="sd-hist-err">{{ it.error }}</div>
            </div>
          </div>
          <div v-else class="sd-empty-lg">当前筛选下暂无追踪记录</div>
        </div>
      </div>

      <!-- Sticky Save Bar (visible only in Settings tab when dirty or showing error) -->
      <footer v-if="activeTab === 'settings' && (isDirty || saveError)" class="sd-save-bar">
        <div class="sd-save-status">
          <span v-if="saveError || draftValidationError" class="sd-save-err">{{ saveError || draftValidationError }}</span>
          <span v-else class="sd-save-dirty"><i class="sd-dot warn" /> 有未保存的配置修改</span>
        </div>
        <div class="sd-save-actions">
          <button type="button" class="btn btn-sm btn-ghost" :disabled="saving" @click="resetDraftFromSub(sub)">重置</button>
          <button
            v-if="draft.enabled && lifecycle !== 'completed'"
            type="button"
            class="btn btn-sm"
            :disabled="!canSaveDraft"
            @click="saveDraft(true)"
          >
            保存并巡检
          </button>
          <button type="button" class="btn btn-primary btn-sm" :disabled="!canSaveDraft" @click="saveDraft(false)">
            <RefreshCw v-if="saving" :size="13" class="spin" />
            <Check v-else :size="13" />
            {{ saving ? '保存中…' : '保存配置' }}
          </button>
        </div>
      </footer>
    </aside>
  </div>
</template>

<style scoped>
.drawer-backdrop {
  position: fixed;
  inset: 0;
  z-index: 60;
  display: flex;
  justify-content: flex-end;
  background: rgba(8, 15, 30, 0.52);
  backdrop-filter: blur(6px);
}

.sub-detail-drawer {
  width: min(680px, 100vw);
  height: 100dvh;
  display: flex;
  flex-direction: column;
  background: var(--bg-surface-solid, var(--bg-surface));
  border-left: 1px solid var(--border-subtle);
  box-shadow: -12px 0 40px rgba(8, 15, 30, 0.28);
  overflow: hidden;
}

/* Header */
.sd-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 16px 20px 14px;
  background: var(--bg-elevated);
  flex-shrink: 0;
}

.sd-hero {
  display: flex;
  gap: 14px;
  min-width: 0;
  flex: 1;
}

.sd-poster-wrap {
  width: 58px;
  height: 84px;
  border-radius: 8px;
  overflow: hidden;
  flex-shrink: 0;
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
}

.sd-poster-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.sd-poster-fallback {
  width: 100%;
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  color: #fff;
  font-weight: 700;
  font-size: 16px;
}

.sd-hero-meta {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.sd-title-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.sd-title {
  font-size: 17px;
  font-weight: 700;
  color: var(--text-primary);
  line-height: 1.25;
}

.sd-sub-line {
  font-size: 12px;
  color: var(--text-secondary);
}

.sd-ops {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 3px;
}

.sd-close {
  flex-shrink: 0;
}

/* More dropdown */
.sd-more-wrap {
  position: relative;
}

.sd-more-menu {
  position: absolute;
  top: calc(100% + 4px);
  left: 0;
  z-index: 20;
  min-width: 176px;
  padding: 5px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  box-shadow: var(--shadow-md);
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.sd-menu-item {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding: 7px 9px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: var(--text-primary);
  font-size: 12.5px;
  text-align: left;
  cursor: pointer;
}

.sd-menu-item:hover:not(:disabled) {
  background: var(--status-neutral-bg);
}

.sd-menu-item.danger {
  color: var(--status-danger);
}

.sd-menu-item.danger:hover:not(:disabled) {
  background: var(--status-danger-bg);
}

.sd-menu-item:disabled {
  opacity: 0.48;
  cursor: not-allowed;
}

.sd-menu-divider {
  height: 1px;
  background: var(--border-subtle);
  margin: 3px 4px;
}

/* Underline Tabs */
.sd-tabs {
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 0 20px;
  background: var(--bg-elevated);
  border-bottom: 1px solid var(--border-subtle);
  flex-shrink: 0;
}

.sd-tab {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 10px 14px;
  border: 0;
  background: transparent;
  color: var(--text-secondary);
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  border-bottom: 2px solid transparent;
  margin-bottom: -1px;
  transition: color 0.15s ease, border-color 0.15s ease;
}

.sd-tab:hover {
  color: var(--text-primary);
}

.sd-tab.active {
  color: var(--accent);
  border-bottom-color: var(--accent);
}

.sd-tab-count {
  padding: 1px 6px;
  border-radius: 999px;
  background: var(--status-neutral-bg);
  color: var(--text-secondary);
  font-size: 11px;
  font-weight: 600;
}

.sd-dot {
  display: inline-block;
  width: 6px;
  height: 6px;
  border-radius: 50%;
}

.sd-dot.warn {
  background: var(--status-warn);
}

.sd-dot.err {
  background: var(--status-danger);
}

/* Body */
.sd-body {
  flex: 1;
  overflow-y: auto;
  padding: 16px 20px 28px;
}

.sd-pane {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

/* Cards */
.sd-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 14px 16px;
  border-radius: var(--radius-md);
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
}

.sd-delivery-card {
  gap: 10px;
}

.sd-delivery-top {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
}

.sd-card-kicker {
  font-size: 12px;
  font-weight: 700;
  color: var(--text-primary);
}

.sd-delivery-desc {
  font-size: 12px;
  color: var(--text-secondary);
  margin-top: 2px;
  line-height: 1.45;
}

.sd-delivery-single {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

/* Instant 3-Way Segmented Switcher */
.sd-seg-3 {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 4px;
  padding: 4px;
  border-radius: var(--radius-sm);
  background: var(--status-neutral-bg);
  border: 1px solid var(--border-subtle);
}

.sd-seg-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  height: 34px;
  padding: 0 10px;
  border: 1px solid transparent;
  border-radius: 7px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.14s ease;
}

.sd-seg-btn:hover:not(:disabled):not(.active) {
  color: var(--text-primary);
  background: rgba(255, 255, 255, 0.35);
}

.sd-seg-btn.active {
  background: var(--bg-elevated);
  color: var(--text-primary);
  border-color: var(--border-subtle);
  box-shadow: 0 1px 4px rgba(15, 23, 42, 0.12);
}

.sd-seg-btn.active.dual {
  color: var(--accent);
  border-color: var(--accent-border);
  background: var(--accent-soft);
}

.sd-seg-btn:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

/* Overview Summary Tiles */
.sd-summary-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}

.sd-summary-tile {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 6px;
  padding: 12px 14px;
  border-radius: var(--radius-md);
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
  text-align: left;
  cursor: pointer;
  font: inherit;
  color: inherit;
  transition: border-color 0.14s ease;
}

button.sd-summary-tile:hover {
  border-color: var(--accent-border);
}

.sd-tile-static {
  cursor: default;
}

.sd-tile-wide {
  grid-column: 1 / -1;
}

.sd-tile-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  width: 100%;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-muted);
}

.sd-tile-action {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  color: var(--accent);
  font-weight: 600;
}

.sd-tile-main {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
  line-height: 1.4;
}

.sd-source-text {
  font-size: 12.5px;
  font-weight: 500;
  color: var(--text-secondary);
  overflow-wrap: anywhere;
}

.sd-tile-sub {
  font-size: 11.5px;
  line-height: 1.4;
}

.sd-src-btn {
  height: 24px;
  padding: 0 8px;
  font-size: 11.5px;
}

.tone-accent {
  color: var(--accent);
}

.tone-warn {
  color: var(--status-warn);
}

.tone-muted {
  color: var(--text-muted);
}

.sd-chip-wrap {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
}

.sd-rule-chip {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: 6px;
  font-size: 11.5px;
  font-weight: 600;
  background: var(--status-neutral-bg);
  color: var(--text-secondary);
  border: 1px solid var(--border-subtle);
}

.sd-rule-chip.accent {
  background: var(--accent-soft);
  color: var(--accent);
  border-color: var(--accent-border);
}

.sd-rule-chip.warn {
  background: var(--status-warn-bg);
  color: var(--status-warn);
  border-color: rgba(245, 158, 11, 0.36);
}

/* Status strip */
.sd-status-strip {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  padding: 8px 12px;
  border-radius: var(--radius-sm);
  background: var(--status-neutral-bg);
  font-size: 11.5px;
  color: var(--text-secondary);
}

.sd-status-strip.err {
  background: var(--status-danger-bg);
  color: var(--status-danger);
}

.sd-strip-alert {
  margin-left: auto;
  border: 0;
  background: transparent;
  padding: 0;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--status-warn);
  cursor: pointer;
}

.sd-card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 13px;
}

.sd-section-head {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.sd-section-head strong {
  font-size: 13.5px;
  color: var(--text-primary);
}

.sd-section-head-row {
  flex-direction: row;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
}

.sd-muted {
  font-size: 11.5px;
  color: var(--text-muted);
}

.sd-link-btn {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  border: 0;
  background: transparent;
  padding: 0;
  color: var(--accent);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}

.sd-link-inline {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  border: 0;
  background: transparent;
  padding: 0;
  color: var(--accent);
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  text-decoration: none;
}

.sd-link-inline.warn {
  color: var(--status-warn);
}

/* Delivery Target Radio Cards (Settings tab) */
.sd-target-cards {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}

.sd-target-card {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding: 11px 12px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  cursor: pointer;
  transition: border-color 0.14s ease, background 0.14s ease;
}

.sd-target-card input {
  position: absolute;
  opacity: 0;
  pointer-events: none;
}

.sd-target-card:hover {
  border-color: var(--border-strong);
}

.sd-target-card.active {
  border-color: var(--accent);
  background: var(--accent-soft);
}

.sd-target-card-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.sd-target-card strong {
  font-size: 12.5px;
  color: var(--text-primary);
}

.sd-target-card small {
  font-size: 11px;
  line-height: 1.45;
  color: var(--text-secondary);
}

.sd-radio-mark {
  width: 14px;
  height: 14px;
  border-radius: 50%;
  border: 1.5px solid var(--border-strong);
  flex-shrink: 0;
}

.sd-target-card.active .sd-radio-mark {
  border-color: var(--accent);
  background: radial-gradient(circle, var(--accent) 42%, transparent 46%);
}

/* Toggle Rows */
.sd-toggle-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
}

.sd-toggle-row > div {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.sd-toggle-row strong {
  font-size: 12.5px;
  color: var(--text-primary);
}

.sd-toggle-row small {
  font-size: 11.5px;
  color: var(--text-muted);
  line-height: 1.4;
}

.sd-divider-top {
  padding-top: 10px;
  border-top: 1px dashed var(--border-subtle);
}

/* Pill Selector Groups */
.sd-pill-group {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 5px;
}

.sd-pill-opt {
  height: 28px;
  padding: 0 11px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.14s ease;
}

.sd-pill-opt:hover:not(:disabled):not(.active) {
  border-color: var(--border-strong);
  color: var(--text-primary);
}

.sd-pill-opt.active {
  background: var(--accent-soft);
  border-color: var(--accent-border);
  color: var(--accent);
}

.sd-pill-opt:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

/* Form Fields */
.sd-grid-2 {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.sd-grid-3 {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}

.sd-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.sd-field-label-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.sd-field-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
}

.sd-field-hint {
  font-size: 11px;
  color: var(--text-muted);
  line-height: 1.4;
}

.sd-input-warn {
  border-color: rgba(245, 158, 11, 0.55);
}

.sd-inline-note {
  padding: 8px 10px;
  border-radius: var(--radius-sm);
  background: var(--status-neutral-bg);
  color: var(--text-secondary);
  font-size: 12px;
  line-height: 1.45;
}

.sd-hint-box {
  padding: 7px 10px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface);
  border: 1px dashed var(--border-subtle);
  font-size: 11.5px;
}

/* Inline Source Grid */
.sd-src-group {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.sd-src-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 6px;
}

.sd-src-opt {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 7px 10px;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  font-size: 12.5px;
  color: var(--text-secondary);
  cursor: pointer;
  overflow-wrap: anywhere;
}

.sd-src-opt.checked {
  border-color: var(--accent-border);
  background: var(--accent-soft);
  color: var(--text-primary);
}

.sd-src-opt.disabled {
  opacity: 0.65;
  cursor: not-allowed;
}

.sd-src-opt input {
  margin: 0;
  width: 15px;
  height: 15px;
  flex-shrink: 0;
  accent-color: var(--accent);
}

/* Collapsible Advanced */
.sd-advanced {
  border-top: 1px dashed var(--border-subtle);
  padding-top: 10px;
}

.sd-adv-toggle {
  display: flex;
  align-items: center;
  gap: 6px;
  width: 100%;
  padding: 6px 8px;
  border: 0;
  border-radius: 8px;
  background: var(--bg-surface);
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.sd-adv-toggle:hover {
  color: var(--text-primary);
}

.sd-adv-arrow {
  margin-left: auto;
  transition: transform 0.16s ease;
}

.sd-adv-arrow.open {
  transform: rotate(90deg);
}

.sd-adv-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 12px 2px 2px;
}

/* Episode Matrix */
.ep-matrix-box {
  padding: 12px 14px;
  border-radius: var(--radius-md);
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.ep-matrix-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  font-size: 13px;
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

/* History */
.sd-hist-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.sd-hist-row {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 12px;
}

.sd-hist-title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-primary);
}

.sd-hist-time {
  font-size: 11px;
  color: var(--text-muted);
  white-space: nowrap;
  flex-shrink: 0;
}

.sd-hist-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
}

.sd-hist-cards {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.sd-hist-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 10px 12px;
  border-radius: var(--radius-sm);
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
}

.sd-hist-card-top {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.sd-hist-card-mid {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.sd-hist-card-title {
  font-size: 12.5px;
  color: var(--text-primary);
  overflow-wrap: anywhere;
  min-width: 0;
}

.sd-hist-card-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.sd-hist-err {
  font-size: 11.5px;
  color: var(--status-danger);
  line-height: 1.4;
}

.sd-empty-sm {
  font-size: 12px;
  color: var(--text-muted);
  text-align: center;
  padding: 8px 0;
}

.sd-empty-lg {
  font-size: 12.5px;
  color: var(--text-muted);
  text-align: center;
  padding: 36px 12px;
  border-radius: var(--radius-md);
  border: 1px dashed var(--border-subtle);
}

/* Sticky Save Bar */
.sd-save-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  padding: 12px 20px;
  border-top: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  box-shadow: 0 -6px 18px rgba(15, 23, 42, 0.08);
  flex-shrink: 0;
}

.sd-save-status {
  font-size: 12px;
  min-width: 0;
}

.sd-save-dirty {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--text-secondary);
  font-weight: 600;
}

.sd-save-err {
  color: var(--status-danger);
  font-weight: 600;
}

.sd-save-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-left: auto;
}

/* Responsive */
@media (max-width: 600px) {
  .sd-head {
    padding: 14px 14px 12px;
  }
  .sd-tabs {
    padding: 0 10px;
  }
  .sd-tab {
    padding: 9px 10px;
    font-size: 12.5px;
  }
  .sd-body {
    padding: 12px 14px 24px;
  }
  .sd-summary-grid,
  .sd-target-cards,
  .sd-grid-2,
  .sd-grid-3,
  .sd-src-grid {
    grid-template-columns: 1fr;
  }
  .sd-save-bar {
    padding: 10px 14px;
  }
}
</style>

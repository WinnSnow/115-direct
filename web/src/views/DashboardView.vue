<script setup lang="ts">
import {
  Activity,
  AlertCircle,
  AlertTriangle,
  ArrowDownToLine,
  ArrowRight,
  Check,
  CheckCheck,
  CheckCircle2,
  ChevronRight,
  Cloud,
  Database,
  Film,
  HeartPulse,
  Link2,
  LoaderCircle,
  Magnet,
  Play,
  RefreshCw,
  Search,
  ShieldAlert,
  SlidersHorizontal,
  Sparkles,
  Terminal,
  Trash2,
  Wifi,
  X,
  Zap,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import {
  backupApi,
  ingestApi,
  offlineApi,
  organizeApi,
  panApi,
  playbackApi,
  settingsApi,
} from '../api/endpoints'
import type {
  AuditLog,
  DashboardLibrarySummary,
  DashboardResponse,
  DashboardWork,
  DeletionReview,
  ExecutionStep,
  PanRateLimitStatus,
  PlaybackDiagnoseResult,
  PlaybackStatsReport,
  TransferJob,
} from '../api/types'
import StatusBadge from '../components/StatusBadge.vue'
import { navigateTo } from '../router'
import {
  appStore,
  canWrite,
  isAdmin,
  pushToast,
  refreshPanAccount,
  reportError,
} from '../stores/app'
import { formatRelative, formatSeasonEpisode, statusLabel } from '../utils/format'
import { formatLogMessage, logCategoryLabel } from '../utils/logFormat'

const quickForm = reactive({
  url: '',
  code: '',
  tmdbKind: '',
  tmdbId: '',
  showAdvanced: false,
})

const jobs = ref<TransferJob[]>([])
const reviews = ref<DeletionReview[]>([])
const failedExecutions = ref<ExecutionStep[]>([])
const logs = ref<AuditLog[]>([])
const recentWorks = ref<DashboardWork[]>([])
const playback7d = ref<PlaybackStatsReport | null>(null)
const rateLimit = ref<PanRateLimitStatus | null>(null)
const librarySummary = reactive<DashboardLibrarySummary>({
  active_total: 0,
  movie_titles: 0,
  movie_files: 0,
  tv_shows: 0,
  tv_episodes: 0,
  other_files: 0,
  unavailable: 0,
})
const strmRootPath = ref('')
const wallFilter = ref<'all' | 'tv' | 'movie'>('all')
const initialLoading = ref(appStore.dashboard === null)

const submitting = ref(false)
const actionBusy = ref('')
const execBusyId = ref('')
const retryingAll = ref(false)
const probingDirect = ref(false)
const clearingCooldown = ref(false)
const liveProbeMs = ref<number | null>(null)

const brokenPosters = reactive<Record<string, boolean>>({})

const diagModal = reactive<{
  work: DashboardWork | null
  busy: boolean
  result: PlaybackDiagnoseResult | null
  error: string
}>({
  work: null,
  busy: false,
  result: null,
  error: '',
})

let pollTimer = 0
let unmounted = false

const activeStatuses = new Set(['queued', 'transferring', 'received', 'matching', 'organizing', 'verifying', 'retry'])
const waitStatuses = new Set(['waiting_match', 'needs_confirmation', 'unrecognized'])

const runningJobs = computed(() => jobs.value.filter(j => activeStatuses.has(j.status)))
const waitingJobs = computed(() => jobs.value.filter(j => waitStatuses.has(j.status)))
const completedJobs = computed(() => jobs.value.filter(j => ['completed', 'cleaned', 'success'].includes(j.status)))
const pendingReviews = computed(() => reviews.value.filter(r => r.status === 'pending'))
const attentionTotal = computed(() => waitingJobs.value.length + appStore.badges.pendingReviews + failedExecutions.value.length)

const isOfflineInput = computed(() => /(?:^|\s)(magnet:\?|ed2k:\/\/)/i.test(quickForm.url.trim()))
const isShareInput = computed(() => {
  const raw = quickForm.url.trim()
  if (!raw || isOfflineInput.value) return false
  if (/https?:\/\/[^\s]*(?:douban\.com\/(?:(?:movie|tv)\/)?subject\/|imdb\.com\/title\/)/i.test(raw)) {
    return false
  }
  return /(?:115\.com|115cdn\.com|anxia\.com)\/s\/|^115:\/\/|^https?:\/\//i.test(raw)
})
const spotlightMode = computed<'offline' | 'share' | 'search'>(() => {
  if (isOfflineInput.value) return 'offline'
  if (isShareInput.value) return 'share'
  return 'search'
})

const inCooldown = computed(() => Boolean(rateLimit.value?.in_cooldown))
const cooldownHint = computed(() => {
  const until = rateLimit.value?.cooldown_until
  if (!until) return '暂时暂停写入请求'
  const remainSec = Math.max(0, Math.round((new Date(until).getTime() - Date.now()) / 1000))
  if (remainSec <= 0) return '即将自动解除'
  const min = Math.floor(remainSec / 60)
  const sec = remainSec % 60
  return min > 0 ? `剩余约 ${min} 分 ${sec} 秒` : `剩余约 ${sec} 秒`
})

const heroBackdropURL = computed(() => {
  const first = recentWorks.value.find(w => !brokenPosters[w.key] && (w.output_path || w.tmdb_id))
  return first ? posterURLFor(first) : ''
})

const heroSummaryLine = computed(() => {
  if (runningJobs.value.length > 0) {
    return `当前有 ${runningJobs.value.length} 个入库任务正在自动处理中`
  }
  if (appStore.sync.running) {
    return '云端目录同步正在进行，完成后将自动更新本地媒体索引'
  }
  if (inCooldown.value) {
    return '115 防风控冷静期生效中，系统已自动减缓云端写入请求'
  }
  if (attentionTotal.value > 0) {
    return `发现 ${attentionTotal.value} 项待处理提醒，建议在右侧诊断区确认或重试`
  }
  if (totalWorks.value > 0) {
    return `有效馆藏 ${librarySummary.movie_titles} 部电影 · ${librarySummary.tv_shows} 部剧集（${librarySummary.tv_episodes} 集），所有自动化链路运行正常`
  }
  return '粘贴 115 分享或磁力链接即可自动转存、识别刮削并生成 302 播放索引'
})

// KPI 1: 115 Storage Ring
const panUsagePct = computed(() => {
  const { totalTB, usedTB, ready } = appStore.pan.account
  if (!ready || totalTB <= 0) return 0
  return Math.min(100, Number(((usedTB / totalTB) * 100).toFixed(1)))
})
const ringRadius = 27
const ringCircum = 2 * Math.PI * ringRadius
const ringOffset = computed(() => ringCircum * (1 - panUsagePct.value / 100))

// KPI 2: Persistent 7-day 302 Playback Stats + Live Probe
const playbackDisplay = computed(() => {
  const rep = playback7d.value
  const avgMs = rep && rep.avg_elapsed_ms > 0 ? Math.round(rep.avg_elapsed_ms) : null
  const ms = liveProbeMs.value ?? avgMs
  const redirects = rep?.total_redirects ?? 0
  const cacheHitRate = rep?.cache_hit_rate ?? 0
  const successRate = rep?.success_rate ?? 0

  let gradeLabel = '待采样'
  let gradeTone: 'ok' | 'info' | 'warn' | 'neutral' = 'neutral'
  if (ms !== null) {
    if (ms <= 220) {
      gradeLabel = '极速'
      gradeTone = 'ok'
    } else if (ms <= 480) {
      gradeLabel = '流畅'
      gradeTone = 'info'
    } else {
      gradeLabel = '偏慢'
      gradeTone = 'warn'
    }
  }
  return { ms, avgMs, redirects, cacheHitRate, successRate, gradeLabel, gradeTone }
})

const sparklineSeries = computed(() => {
  const recent = playback7d.value?.recent || []
  const pts = recent
    .filter(r => r.mode === 'cdn_redirect' && typeof r.elapsed_ms === 'number' && r.elapsed_ms > 0)
    .slice(0, 12)
    .reverse()
    .map(r => r.elapsed_ms as number)
  if (liveProbeMs.value !== null && liveProbeMs.value > 0) {
    pts.push(liveProbeMs.value)
  }
  return pts
})

const sparklinePath = computed(() => {
  const pts = sparklineSeries.value
  if (pts.length < 2) return { line: '', area: '', dots: [] as Array<{ x: number; y: number }> }
  const w = 160
  const h = 30
  const padY = 4
  const min = Math.min(...pts) * 0.85
  const max = Math.max(...pts) * 1.1
  const span = Math.max(20, max - min)
  const stepX = w / (pts.length - 1)
  const coords = pts.map((v, i) => ({
    x: Number((i * stepX).toFixed(1)),
    y: Number((h - padY - ((v - min) / span) * (h - padY * 2)).toFixed(1)),
  }))
  const line = coords.map((c, i) => `${i === 0 ? 'M' : 'L'}${c.x},${c.y}`).join(' ')
  const area = `${line} L${w},${h} L0,${h} Z`
  return { line, area, dots: coords }
})

const latencyBarPct = computed(() => {
  const ms = playbackDisplay.value.ms
  if (ms === null) return 0
  return Math.max(14, Math.min(96, Math.round(100 - (ms - 60) / 8)))
})

// KPI 3: Accurate Active Published Library
const totalWorks = computed(() => librarySummary.movie_titles + librarySummary.tv_shows)
const moviePct = computed(() =>
  librarySummary.active_total > 0 ? (librarySummary.movie_files / librarySummary.active_total) * 100 : 0,
)
const tvPct = computed(() =>
  librarySummary.active_total > 0 ? (librarySummary.tv_episodes / librarySummary.active_total) * 100 : 0,
)
const otherPct = computed(() =>
  librarySummary.active_total > 0 ? Math.max(0, 100 - moviePct.value - tvPct.value) : 0,
)

// Media Wall Filtering
const filteredWorks = computed(() => {
  if (wallFilter.value === 'all') return recentWorks.value
  return recentWorks.value.filter(w => w.kind === wallFilter.value)
})

const posterGradients = [
  'linear-gradient(155deg, #2563eb 0%, #1d4ed8 46%, #0f172a 100%)',
  'linear-gradient(155deg, #0891b2 0%, #0f766e 48%, #042f2e 100%)',
  'linear-gradient(155deg, #7c3aed 0%, #4338ca 48%, #1e1b4b 100%)',
  'linear-gradient(155deg, #d97706 0%, #b45309 48%, #1c1917 100%)',
]

function posterURLFor(work: DashboardWork): string {
  if (!work.output_path && !work.tmdb_id) return ''
  return organizeApi.mediaPosterURL({
    output_path: work.output_path,
    kind: work.kind,
    tmdb_id: work.tmdb_id,
    w: 360,
  })
}

function workQualityBadge(work: DashboardWork): string {
  const q = work.quality
  if (!q) return ''
  const parts: string[] = []
  if (q.resolution) {
    parts.push(q.resolution >= 2160 ? '4K' : `${q.resolution}P`)
  }
  if (q.hdr) {
    parts.push(q.hdr.toUpperCase())
  } else if (q.fps) {
    const clean = q.fps.toLowerCase().endsWith('fps') ? q.fps : `${q.fps}fps`
    parts.push(clean)
  }
  return parts.join(' ')
}

function workSubtitle(work: DashboardWork): string {
  if (work.kind === 'tv') {
    const latest = work.latest_episode ? formatSeasonEpisode(work.latest_season, work.latest_episode) : ''
    if (latest) return `共 ${work.item_count} 集 · 至 ${latest}`
    return `共 ${work.item_count} 集`
  }
  if (work.kind === 'movie') {
    if (work.item_count > 1) return `电影 · ${work.item_count} 个洗版版本`
    const specs = [work.quality?.codec, work.quality?.audio].filter(Boolean).join(' · ')
    return specs ? `电影 · ${specs}` : `入库于 ${formatRelative(work.updated_at)}`
  }
  return `入库于 ${formatRelative(work.updated_at)}`
}

function workCategoryBadge(work: DashboardWork): string {
  if (work.category) return work.category
  if (work.kind === 'movie') return '电影'
  if (work.kind === 'tv') return '剧集'
  return '媒体'
}

function applyDashboard(d: DashboardResponse | null) {
  if (!d) return
  appStore.dashboard = d
  Object.assign(appStore.stats, d.stats || {})
  if (typeof d.cookie_ok === 'boolean') appStore.pan.connected = d.cookie_ok
  if (d.library) Object.assign(librarySummary, d.library)
  recentWorks.value = d.recent_works || []
  playback7d.value = d.playback_7d ?? null
  rateLimit.value = d.rate_limit ?? null
  if (Array.isArray(d.failed_executions)) {
    failedExecutions.value = d.failed_executions
    appStore.badges.failedExecutions = d.failed_executions.length
  }
  if (Array.isArray(d.recent_logs)) {
    logs.value = d.recent_logs
  }
  initialLoading.value = false
}

// Hydrate immediately on frame 0 from appStore cache (populated during session bootstrap)
if (appStore.dashboard) {
  applyDashboard(appStore.dashboard)
}

async function loadData() {
  // Decoupled progressive loading: dashboard payload updates KPIs, posters & logs immediately
  // without waiting for secondary endpoints (jobs / reviews).
  const dashTask = panApi
    .dashboard()
    .then(d => {
      if (!unmounted) applyDashboard(d)
    })
    .catch(() => {
      if (!unmounted) initialLoading.value = false
    })

  const jobsTask = ingestApi
    .listJobs()
    .then(res => {
      if (unmounted) return
      const items = res.items || []
      jobs.value = items
      appStore.badges.activeIngest = items.filter(j => activeStatuses.has(j.status)).length
      appStore.badges.waitingMatch = items.filter(j => waitStatuses.has(j.status)).length
    })
    .catch(() => {})

  const reviewsTask = organizeApi
    .reviews({ status: 'pending', limit: 2, offset: 0 })
    .then(res => {
      if (unmounted) return
      const items = res.items || []
      reviews.value = items
      appStore.badges.pendingReviews = res.stats?.attention ?? items.length
    })
    .catch(() => {})

  await Promise.allSettled([dashTask, jobsTask, reviewsTask])
}

function scheduleNextPoll() {
  window.clearTimeout(pollTimer)
  if (unmounted) return
  const fastMode = runningJobs.value.length > 0 || appStore.sync.running
  const delay = fastMode ? 5_000 : 30_000
  pollTimer = window.setTimeout(async () => {
    if (!document.hidden) {
      await loadData()
    }
    scheduleNextPoll()
  }, delay)
}

function handleVisibilityChange() {
  if (!document.hidden && !unmounted) {
    void loadData().then(scheduleNextPoll)
  }
}

async function submitQuickInput() {
  const raw = quickForm.url.trim()
  if (!raw) {
    navigateTo('search')
    return
  }
  if (spotlightMode.value === 'search') {
    quickForm.url = ''
    navigateTo('search', '', { q: raw })
    return
  }
  submitting.value = true
  try {
    if (isOfflineInput.value) {
      const normalized = raw.replace(/\s+(?=(?:magnet:\?|ed2k:\/\/))/gi, '\n')
      const res = await offlineApi.add({ text: normalized })
      quickForm.url = ''
      pushToast(`已提交 ${res.submitted || 1} 条 115 离线下载任务`, 'ok')
    } else {
      const payload: { url: string; code?: string; tmdb_kind?: string; tmdb_id?: number } = { url: raw }
      if (quickForm.code.trim()) payload.code = quickForm.code.trim()
      if (quickForm.tmdbKind && Number(quickForm.tmdbId) > 0) {
        payload.tmdb_kind = quickForm.tmdbKind
        payload.tmdb_id = Number(quickForm.tmdbId)
      }
      const job = await ingestApi.createJob(payload)
      quickForm.url = ''
      quickForm.code = ''
      quickForm.tmdbId = ''
      pushToast(job.duplicate ? '分享已存在，已复用原任务' : '已加入 115 转存入库队列', 'ok')
    }
    await loadData()
    scheduleNextPoll()
  } catch (err) {
    reportError(err, isOfflineInput.value ? '提交 115 离线下载失败' : '提交转存任务失败')
  } finally {
    submitting.value = false
  }
}

async function clearPanCooldown() {
  clearingCooldown.value = true
  try {
    rateLimit.value = await panApi.clearCooldown()
    pushToast('已手动解除 115 防风控冷静期', 'ok')
  } catch (err) {
    reportError(err, '解除冷静期失败')
  } finally {
    clearingCooldown.value = false
  }
}

async function runQuickAction(kind: 'sync' | 'received' | 'cleanup' | 'backup') {
  if (actionBusy.value) return
  actionBusy.value = kind
  try {
    if (kind === 'sync') {
      await ingestApi.runSync(false)
      pushToast('已触发云端增量同步', 'ok')
    } else if (kind === 'received') {
      const res = await ingestApi.organizeReceived(false)
      pushToast(`接收目录整理已入队 ${res.queued || 0} 项，跳过 ${res.skipped || 0} 项`, 'ok')
    } else if (kind === 'cleanup') {
      const res = await ingestApi.cleanupReceived()
      if (res.enabled === false) {
        pushToast('接收目录到期清理尚未开启，可在“规则与策略”中启用', 'warn')
      } else {
        pushToast(`接收目录清理完成：移至回收站 ${res.removed || 0} 项，跳过 ${res.skipped || 0} 项`, 'ok')
      }
    } else if (kind === 'backup') {
      const res = await backupApi.create()
      pushToast(`数据库热备完成：${res.item?.name || '快照已保存'}`, 'ok')
    }
    await loadData()
    scheduleNextPoll()
  } catch (err) {
    reportError(err)
  } finally {
    actionBusy.value = ''
  }
}

async function probeDirect302() {
  if (!isAdmin.value) {
    await loadData()
    pushToast('已刷新最近 7 日播放响应统计', 'info')
    return
  }
  probingDirect.value = true
  try {
    const res = await settingsApi.testProxy('pan_direct')
    liveProbeMs.value = res.elapsed_ms
    pushToast(`115 直链签名探测通过（${res.elapsed_ms} ms）`, 'ok')
  } catch (err) {
    reportError(err, '115 直链测速失败')
  } finally {
    probingDirect.value = false
  }
}

async function retryExec(step: ExecutionStep) {
  execBusyId.value = step.id
  try {
    await organizeApi.retryExecution(step.id)
    pushToast(`已重试：${step.title || step.id} · ${step.item || step.kind_label || step.kind}`, 'ok')
    await loadData()
  } catch (err) {
    reportError(err, '重试执行步骤失败')
  } finally {
    execBusyId.value = ''
  }
}

async function retryAllExecs() {
  if (!failedExecutions.value.length) return
  retryingAll.value = true
  let ok = 0
  let fail = 0
  try {
    for (const step of failedExecutions.value) {
      try {
        await organizeApi.retryExecution(step.id)
        ok++
      } catch {
        fail++
      }
    }
    pushToast(`批量重试完成：成功 ${ok} 项${fail ? `，仍有 ${fail} 项失败` : ''}`, fail ? 'warn' : 'ok', 4200)
    await loadData()
  } finally {
    retryingAll.value = false
  }
}

async function dismissExec(step: ExecutionStep) {
  execBusyId.value = step.id
  try {
    await organizeApi.deleteExecution(step.id)
    failedExecutions.value = failedExecutions.value.filter(i => i.id !== step.id)
    appStore.badges.failedExecutions = failedExecutions.value.length
    pushToast('已标为已读并清理', 'ok', 2200)
    await loadData()
  } catch (err) {
    reportError(err, '清理记录失败')
  } finally {
    execBusyId.value = ''
  }
}

async function clearAllExecs() {
  if (!failedExecutions.value.length) return
  if (!window.confirm(`确认将全部 ${failedExecutions.value.length} 条异常通知标为已读并清理？仅清理提醒，不会删除任何媒体文件。`)) return
  retryingAll.value = true
  try {
    const res = await organizeApi.clearExecutions()
    failedExecutions.value = []
    appStore.badges.failedExecutions = 0
    pushToast(`已一键已读清理 ${res.cleared} 条异常通知`, 'ok')
    await loadData()
  } catch (err) {
    reportError(err, '批量清理失败')
  } finally {
    retryingAll.value = false
  }
}

async function openQuickDiagnose(work: DashboardWork) {
  diagModal.work = work
  diagModal.result = null
  diagModal.error = ''
  if (!work.output_path) {
    diagModal.error = '该作品暂无本地 STRM 输出路径'
    return
  }
  const root = strmRootPath.value.replace(/\/+$/, '')
  const relPath =
    root && work.output_path.startsWith(root + '/')
      ? work.output_path.slice(root.length + 1)
      : work.output_path.replace(/^\/+/, '')
  diagModal.busy = true
  try {
    diagModal.result = await playbackApi.diagnose({ path: relPath, check_link: true })
  } catch (err) {
    diagModal.error = err instanceof Error ? err.message : String(err)
  } finally {
    diagModal.busy = false
  }
}

onMounted(async () => {
  settingsApi
    .getDirectories()
    .then(dir => {
      if (dir?.strm_path) strmRootPath.value = dir.strm_path
    })
    .catch(() => {})

  await loadData()
  scheduleNextPoll()
  document.addEventListener('visibilitychange', handleVisibilityChange)
})

onBeforeUnmount(() => {
  unmounted = true
  window.clearTimeout(pollTimer)
  document.removeEventListener('visibilitychange', handleVisibilityChange)
})
</script>

<template>
  <div class="dash-stack">
    <!-- Hero Ambient Spotlight & Unified Quick-Submit -->
    <section class="hero-card">
      <div
        v-if="heroBackdropURL"
        class="hero-ambient"
        :style="{ backgroundImage: `url(${heroBackdropURL})` }"
        aria-hidden="true"
      ></div>
      <div class="hero-inner">
        <div class="hero-top">
          <div class="hero-brand-wrap">
            <span class="hero-emblem" aria-hidden="true"><Sparkles :size="18" /></span>
            <div class="hero-copy">
              <h1 class="hero-title">媒体控制中心</h1>
              <p class="hero-subtitle">{{ heroSummaryLine }}</p>
            </div>
          </div>

          <div class="hero-status-row">
            <button
              type="button"
              class="status-pill"
              :class="appStore.pan.connected ? 'ok' : appStore.pan.connected === false ? 'danger' : 'neutral'"
              @click="navigateTo('settings', 'pan')"
            >
              <span class="pulse-dot" :class="{ live: appStore.pan.connected }"></span>
              {{ appStore.pan.connected ? '115 已连接' : appStore.pan.connected === false ? '115 未连接' : '检查中' }}
            </button>

            <button
              v-if="appStore.sync.running"
              type="button"
              class="status-pill info"
              @click="navigateTo('ingest', 'sync')"
            >
              <LoaderCircle :size="12" class="spin" />
              同步中
            </button>

            <button type="button" class="status-pill ghost" @click="appStore.liveLogOpen = true">
              <Terminal :size="12" />
              实时日志
            </button>
          </div>
        </div>

        <form class="spotlight-form" @submit.prevent="submitQuickInput">
          <div class="spotlight-bar" :class="{ offline: spotlightMode === 'offline' }">
            <span class="spotlight-mode" :class="{ offline: spotlightMode === 'offline' }">
              <Magnet v-if="spotlightMode === 'offline'" :size="14" />
              <Link2 v-else-if="spotlightMode === 'share'" :size="14" />
              <Search v-else :size="14" />
              <span>{{ spotlightMode === 'offline' ? '115 离线' : spotlightMode === 'share' ? '分享转存' : '搜片找源' }}</span>
            </span>

            <input
              v-model="quickForm.url"
              type="text"
              class="spotlight-input"
              placeholder="输入片名/剧名聚合找源（如：怒火救援），或粘贴 115 分享 / 磁力链接一键入库…"
              :disabled="(spotlightMode !== 'search' && !canWrite) || submitting"
            />

            <input
              v-if="spotlightMode === 'share'"
              v-model="quickForm.code"
              type="text"
              class="spotlight-code"
              placeholder="提取码"
              maxlength="8"
              :disabled="!canWrite || submitting"
            />

            <button
              v-if="spotlightMode === 'share'"
              type="button"
              class="spotlight-opt-btn"
              :class="{ active: quickForm.showAdvanced }"
              title="手动指定 TMDB ID"
              @click="quickForm.showAdvanced = !quickForm.showAdvanced"
            >
              TMDB
            </button>

            <button
              type="submit"
              class="btn btn-primary spotlight-submit"
              :disabled="(spotlightMode !== 'search' && !canWrite) || submitting"
            >
              <LoaderCircle v-if="submitting" :size="14" class="spin" />
              <Search v-else-if="spotlightMode === 'search'" :size="14" />
              <ArrowDownToLine v-else :size="14" />
              {{ spotlightMode === 'offline' ? '提交离线' : spotlightMode === 'share' ? '转存入库' : '搜片找源' }}
            </button>
          </div>

          <div v-if="quickForm.showAdvanced && spotlightMode === 'share'" class="spotlight-advanced">
            <select v-model="quickForm.tmdbKind" class="select adv-select">
              <option value="">自动识别类型</option>
              <option value="movie">电影 (Movie)</option>
              <option value="tv">剧集 (TV)</option>
            </select>
            <input
              v-model="quickForm.tmdbId"
              type="number"
              class="input adv-id num"
              placeholder="TMDB ID（可选，精确锁定）"
            />
          </div>
        </form>
      </div>
    </section>

    <!-- Conditional 115 Rate-Limit Cooldown Banner -->
    <section v-if="inCooldown" class="cooldown-banner">
      <div class="cooldown-left">
        <span class="cooldown-icon"><ShieldAlert :size="18" /></span>
        <div>
          <strong>115 防风控冷静期生效中（{{ cooldownHint }}）</strong>
          <small>{{ rateLimit?.last_reason || '检测到上游接口频控，已暂停非必要写入以保护账号' }}</small>
        </div>
      </div>
      <button
        type="button"
        class="btn btn-sm"
        :disabled="!isAdmin || clearingCooldown"
        @click="clearPanCooldown"
      >
        <RefreshCw :size="12" :class="{ spin: clearingCooldown }" />
        解除冷静期
      </button>
    </section>

    <!-- Row 1: 4 Sculpted Bento 3D Light-Glass KPI Cards -->
    <section class="bento-grid">
      <!-- KPI 1: 115 Cloud Storage (the single refined ring) -->
      <article class="bento-card tint-blue">
        <div class="bento-head">
          <div class="bento-label">
            <span class="bento-icon blue"><Cloud :size="15" /></span>
            <h2>115 云盘容量</h2>
          </div>
          <button
            type="button"
            class="icon-ghost-btn"
            title="刷新容量"
            :disabled="appStore.pan.loading"
            @click="refreshPanAccount(true)"
          >
            <RefreshCw :size="13" :class="{ spin: appStore.pan.loading }" />
          </button>
        </div>

        <div class="storage-body">
          <div class="storage-copy">
            <div class="hero-metric num">
              <template v-if="appStore.pan.account.ready">
                {{ appStore.pan.account.remainTB.toFixed(1) }}<span class="metric-unit">TB 可用</span>
              </template>
              <template v-else>--</template>
            </div>
            <div class="metric-sub num">
              <template v-if="appStore.pan.account.ready">
                已用 {{ appStore.pan.account.usedTB.toFixed(2) }} / {{ appStore.pan.account.totalTB.toFixed(1) }} TB
              </template>
              <template v-else>{{ appStore.pan.error || '正在读取 115 容量…' }}</template>
            </div>
          </div>

          <div class="ring-box" aria-hidden="true">
            <svg viewBox="0 0 68 68" class="ring-svg">
              <defs>
                <linearGradient id="bentoStorageGrad" x1="0%" y1="0%" x2="100%" y2="100%">
                  <stop offset="0%" stop-color="#3b82f6" />
                  <stop offset="100%" stop-color="#06b6d4" />
                </linearGradient>
              </defs>
              <circle cx="34" cy="34" :r="ringRadius" class="ring-track" />
              <circle
                cx="34"
                cy="34"
                :r="ringRadius"
                class="ring-val"
                :stroke-dasharray="ringCircum"
                :stroke-dashoffset="ringOffset"
                transform="rotate(-90 34 34)"
              />
            </svg>
            <span class="ring-pct num">{{ appStore.pan.account.ready ? `${Math.round(panUsagePct)}%` : '--' }}</span>
          </div>
        </div>

        <div class="bento-foot">
          <span>{{ appStore.pan.account.vip || '115 网盘账号' }}</span>
          <span v-if="appStore.pan.account.expire" class="num">至 {{ appStore.pan.account.expire }}</span>
        </div>
      </article>

      <!-- KPI 2: 302 Direct Playback Response (Persistent 7-day SQLite + Live Probe) -->
      <article class="bento-card tint-cyan clickable" @click="navigateTo('observability', 'playback')">
        <div class="bento-head">
          <div class="bento-label">
            <span class="bento-icon cyan"><Zap :size="15" /></span>
            <h2>302 播放响应</h2>
          </div>
          <button
            type="button"
            class="mini-pill-btn"
            :disabled="probingDirect"
            @click.stop="probeDirect302"
          >
            <Wifi :size="11" :class="{ spin: probingDirect }" />
            {{ probingDirect ? '测速中' : '测速' }}
          </button>
        </div>

        <div class="metric-row">
          <div class="hero-metric num">
            <template v-if="playbackDisplay.ms !== null">
              {{ playbackDisplay.ms }}<span class="metric-unit">ms</span>
            </template>
            <template v-else>--</template>
          </div>
          <span class="grade-pill" :class="playbackDisplay.gradeTone">
            {{ liveProbeMs !== null ? `实测 · ${playbackDisplay.gradeLabel}` : playbackDisplay.gradeLabel }}
          </span>
        </div>

        <div class="spark-wrap">
          <svg v-if="sparklinePath.line" viewBox="0 0 160 30" preserveAspectRatio="none" class="spark-svg">
            <defs>
              <linearGradient id="sparkFillGrad" x1="0%" y1="0%" x2="0%" y2="100%">
                <stop offset="0%" stop-color="#06b6d4" stop-opacity="0.38" />
                <stop offset="100%" stop-color="#06b6d4" stop-opacity="0" />
              </linearGradient>
            </defs>
            <path :d="sparklinePath.area" fill="url(#sparkFillGrad)" />
            <path :d="sparklinePath.line" fill="none" stroke="#06b6d4" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" />
            <circle
              v-if="sparklinePath.dots.length"
              :cx="sparklinePath.dots[sparklinePath.dots.length - 1].x"
              :cy="sparklinePath.dots[sparklinePath.dots.length - 1].y"
              r="3"
              fill="#06b6d4"
            />
          </svg>
          <div v-else class="slim-track">
            <span class="slim-fill cyan" :style="{ width: `${latencyBarPct}%` }"></span>
          </div>
        </div>

        <div class="bento-foot num">
          <span>7日放行 {{ playbackDisplay.redirects }} 次</span>
          <span>
            {{
              playbackDisplay.redirects > 0
                ? `缓存命中 ${playbackDisplay.cacheHitRate.toFixed(0)}%`
                : '点“测速”立即探测'
            }}
          </span>
        </div>
      </article>

      <!-- KPI 3: Accurate Published Media Library -->
      <article class="bento-card tint-violet clickable" @click="navigateTo('library', 'records')">
        <div class="bento-head">
          <div class="bento-label">
            <span class="bento-icon violet"><Film :size="15" /></span>
            <h2>有效馆藏</h2>
          </div>
          <button
            type="button"
            class="icon-ghost-btn"
            title="触发增量同步"
            :disabled="!canWrite || Boolean(actionBusy)"
            @click.stop="runQuickAction('sync')"
          >
            <RefreshCw :size="13" :class="{ spin: actionBusy === 'sync' || appStore.sync.running }" />
          </button>
        </div>

        <div class="metric-row">
          <div class="hero-metric num">
            {{ totalWorks }}<span class="metric-unit">部作品</span>
          </div>
          <span class="soft-chip num">{{ librarySummary.active_total.toLocaleString() }} STRM</span>
        </div>

        <div class="lib-split-copy num">
          <span><i class="dot blue"></i>电影 {{ librarySummary.movie_titles }} 部</span>
          <span><i class="dot cyan"></i>剧集 {{ librarySummary.tv_shows }} 部（{{ librarySummary.tv_episodes }} 集）</span>
        </div>

        <div class="comp-track">
          <span class="comp-seg blue" :style="{ width: `${moviePct}%` }"></span>
          <span class="comp-seg cyan" :style="{ width: `${tvPct}%` }"></span>
          <span v-if="otherPct > 0" class="comp-seg violet" :style="{ width: `${otherPct}%` }"></span>
        </div>

        <div class="bento-foot">
          <span>
            {{
              librarySummary.movie_files > librarySummary.movie_titles
                ? `电影含洗版共 ${librarySummary.movie_files} 版本`
                : '已过滤历史清理与无效记录'
            }}
          </span>
          <span class="num">
            {{ appStore.sync.running ? '同步中…' : appStore.sync.last_run ? formatRelative(appStore.sync.last_run) : '就绪' }}
          </span>
        </div>
      </article>

      <!-- KPI 4: Pipeline Health & Queue -->
      <article
        class="bento-card clickable"
        :class="attentionTotal > 0 ? 'tint-warn' : 'tint-ok'"
        @click="navigateTo(attentionTotal > 0 ? 'library' : 'ingest', attentionTotal > 0 ? 'attention' : 'transfers')"
      >
        <div class="bento-head">
          <div class="bento-label">
            <span class="bento-icon" :class="attentionTotal > 0 ? 'warn' : 'ok'">
              <HeartPulse :size="15" />
            </span>
            <h2>链路健康</h2>
          </div>
          <ChevronRight :size="15" class="muted-arrow" />
        </div>

        <div class="metric-row">
          <div class="hero-metric" :class="attentionTotal > 0 ? 'tone-warn' : 'tone-ok'">
            {{ attentionTotal === 0 ? '运行健康' : `${attentionTotal} 项待办` }}
          </div>
          <span v-if="runningJobs.length > 0" class="grade-pill info num">
            {{ runningJobs.length }} 进行中
          </span>
        </div>

        <div class="health-pills num">
          <span class="mini-stat">已完成 <strong>{{ completedJobs.length }}</strong></span>
          <span class="mini-stat">失败 <strong>{{ failedExecutions.length }}</strong></span>
          <span class="mini-stat">待确认 <strong>{{ waitingJobs.length }}</strong></span>
        </div>

        <div class="bento-foot">
          <span>
            {{
              librarySummary.unavailable > 0
                ? `${librarySummary.unavailable} 个云端文件失效`
                : attentionTotal === 0
                  ? '无阻塞任务或异常步骤'
                  : '点击前往处理队列'
            }}
          </span>
          <span class="num">共 {{ jobs.length }} 任务</span>
        </div>
      </article>
    </section>

    <!-- Slim Single-Row Glowing Pipeline Bar -->
    <section class="pipeline-strip">
      <div class="pipeline-nodes">
        <button
          type="button"
          class="pipe-step"
          :class="{ live: runningJobs.length > 0 }"
          @click="navigateTo('ingest', 'transfers')"
        >
          <span class="pipe-dot" :class="runningJobs.length > 0 ? 'info pulse' : 'ok'"></span>
          <div class="pipe-copy">
            <strong>接收与转存</strong>
            <span class="num">{{ runningJobs.length > 0 ? `${runningJobs.length} 个进行中` : `已完成 ${completedJobs.length}` }}</span>
          </div>
        </button>

        <ChevronRight :size="14" class="pipe-sep" />

        <button
          type="button"
          class="pipe-step"
          :class="{ warn: waitingJobs.length > 0 }"
          @click="navigateTo('library', waitingJobs.length > 0 ? 'attention' : 'records')"
        >
          <span class="pipe-dot" :class="waitingJobs.length > 0 ? 'warn' : 'ok'"></span>
          <div class="pipe-copy">
            <strong>刮削与整理</strong>
            <span class="num">{{ waitingJobs.length > 0 ? `${waitingJobs.length} 项待确认` : `${totalWorks} 部已归档` }}</span>
          </div>
        </button>

        <ChevronRight :size="14" class="pipe-sep" />

        <button
          type="button"
          class="pipe-step"
          :class="{ live: appStore.sync.running }"
          @click="navigateTo('ingest', 'sync')"
        >
          <span class="pipe-dot" :class="appStore.sync.running ? 'info pulse' : 'ok'"></span>
          <div class="pipe-copy">
            <strong>STRM 与同步</strong>
            <span class="num">{{ appStore.sync.running ? '同步运行中' : `${librarySummary.active_total} 个生效` }}</span>
          </div>
        </button>

        <ChevronRight :size="14" class="pipe-sep" />

        <button type="button" class="pipe-step" @click="navigateTo('observability', 'diagnose')">
          <span class="pipe-dot ok"></span>
          <div class="pipe-copy">
            <strong>302 直链播放</strong>
            <span class="num">{{ playbackDisplay.ms !== null ? `均值 ${playbackDisplay.ms} ms` : '网关就绪' }}</span>
          </div>
        </button>
      </div>

      <!-- Compact Live Progress Strip -->
      <div v-if="runningJobs.length > 0 || appStore.sync.running" class="live-drawer">
        <div class="live-drawer-items">
          <span v-if="appStore.sync.running" class="live-chip">
            <LoaderCircle :size="11" class="spin" />
            云端同步中（已扫 {{ appStore.sync.files }}）
          </span>
          <button
            v-for="job in runningJobs.slice(0, 3)"
            :key="job.id"
            type="button"
            class="live-chip"
            @click="navigateTo('ingest', 'transfers')"
          >
            <LoaderCircle :size="11" class="spin" />
            <span>{{ job.title || job.id }}</span>
            <em>{{ statusLabel(job.status) }}</em>
          </button>
        </div>
        <div class="live-shimmer" aria-hidden="true"><span></span></div>
      </div>
    </section>

    <!-- Main Showcase: Centerpiece 3D Cinema Media Wall + Smart Sidebar -->
    <section class="showcase-grid">
      <!-- Left: Apple TV / Infuse Style 3D Media Wall -->
      <article class="wall-card">
        <div class="wall-header">
          <div>
            <h2 class="section-title">近期入库媒体墙</h2>
            <p class="section-sub">点击任意作品海报即可一键验证 302 签名直链起播</p>
          </div>

          <div class="wall-controls">
            <div class="seg-filter" role="tablist" aria-label="媒体筛选">
              <button
                type="button"
                class="seg-btn"
                :class="{ active: wallFilter === 'all' }"
                @click="wallFilter = 'all'"
              >
                全部
              </button>
              <button
                type="button"
                class="seg-btn"
                :class="{ active: wallFilter === 'tv' }"
                @click="wallFilter = 'tv'"
              >
                剧集
              </button>
              <button
                type="button"
                class="seg-btn"
                :class="{ active: wallFilter === 'movie' }"
                @click="wallFilter = 'movie'"
              >
                电影
              </button>
            </div>

            <button type="button" class="btn btn-ghost btn-sm" @click="navigateTo('library', 'records')">
              全部库 <ArrowRight :size="13" />
            </button>
          </div>
        </div>

        <!-- Skeletons on cold initial load -->
        <div v-if="initialLoading && !filteredWorks.length" class="poster-grid" aria-hidden="true">
          <div v-for="n in 8" :key="n" class="poster-skeleton shimmer-box"></div>
        </div>

        <div v-else-if="filteredWorks.length" class="poster-grid">
          <button
            v-for="(work, idx) in filteredWorks"
            :key="work.key"
            type="button"
            class="poster-card"
            @click="openQuickDiagnose(work)"
          >
            <div class="poster-frame" :style="{ background: posterGradients[idx % posterGradients.length] }">
              <img
                v-if="!brokenPosters[work.key] && posterURLFor(work)"
                :src="posterURLFor(work)"
                :alt="work.title"
                class="poster-img"
                loading="eager"
                decoding="async"
                :fetchpriority="idx < 4 ? 'high' : 'auto'"
                @error="brokenPosters[work.key] = true"
              />
              <div v-else class="poster-fallback">
                <span>{{ work.title.slice(0, 1) }}</span>
              </div>

              <div class="poster-top-row">
                <span class="poster-pill">{{ workCategoryBadge(work) }}</span>
                <span v-if="workQualityBadge(work)" class="poster-pill quality">{{ workQualityBadge(work) }}</span>
              </div>

              <div class="poster-hover-play" aria-hidden="true">
                <span class="play-orb"><Play :size="18" fill="currentColor" /></span>
              </div>

              <div class="poster-scrim">
                <div class="poster-title-row">
                  <strong class="poster-title" :title="work.title">{{ work.title }}</strong>
                  <span v-if="work.year" class="poster-year num">{{ work.year }}</span>
                </div>
                <div class="poster-meta">{{ workSubtitle(work) }}</div>
              </div>
            </div>
          </button>
        </div>

        <div v-else class="wall-empty">
          <Film :size="30" />
          <strong>{{ wallFilter === 'all' ? '媒体墙暂无入库作品' : '当前分类暂无近期作品' }}</strong>
          <p>在顶部粘贴 115 分享或磁力链接，完成刮削整理后海报会自动展示在这里。</p>
        </div>
      </article>

      <!-- Right: Smart Collapsible Health + Tactile Quick Ops + Human-Readable Feed -->
      <aside class="side-stack">
        <!-- Smart Collapsible Attention Card -->
        <article v-if="attentionTotal === 0" class="health-pill-card">
          <div class="health-pill-left">
            <span class="health-ok-icon"><CheckCircle2 :size="18" /></span>
            <div>
              <strong>所有自动化链路健康运行</strong>
              <small>无失败步骤、待确认匹配或删除审核</small>
            </div>
          </div>
          <button type="button" class="btn btn-ghost btn-sm" @click="navigateTo('library', 'attention')">
            详情
          </button>
        </article>

        <article v-else class="side-card attention-expanded">
          <div class="side-head">
            <div class="side-head-title">
              <AlertTriangle :size="15" style="color: var(--status-warn)" />
              <h2>异常与待办（{{ attentionTotal }}）</h2>
            </div>
            <div style="display: flex; align-items: center; gap: 6px; flex-wrap: wrap">
              <button
                v-if="failedExecutions.length > 0"
                type="button"
                class="btn btn-sm"
                :disabled="!canWrite || retryingAll"
                @click="clearAllExecs"
              >
                <CheckCheck :size="12" /> 全部已读清理
              </button>
              <button
                v-if="failedExecutions.some(s => s.retryable !== false)"
                type="button"
                class="btn btn-primary btn-sm"
                :disabled="!canWrite || retryingAll"
                @click="retryAllExecs"
              >
                <RefreshCw :size="12" :class="{ spin: retryingAll }" /> 重试
              </button>
            </div>
          </div>

          <div class="attn-list">
            <div v-for="step in failedExecutions.slice(0, 4)" :key="step.id" class="fail-box">
              <div class="fail-box-head">
                <AlertCircle :size="14" style="color: var(--status-danger); flex-shrink: 0" />
                <strong>{{ step.title || step.kind_label || step.kind }}</strong>
                <span class="chip">{{ step.kind_label || step.kind }}</span>
              </div>
              <div class="fail-obj">{{ step.item || step.target_path || step.id }}</div>
              <p class="fail-reason">{{ step.error_summary || step.error }}</p>
              <div class="fail-btns">
                <button
                  type="button"
                  class="btn btn-sm"
                  :class="step.retryable === false ? 'btn-primary' : ''"
                  :disabled="!canWrite || execBusyId === step.id || retryingAll"
                  @click="dismissExec(step)"
                >
                  <Check :size="12" /> 已读清理
                </button>
                <button
                  v-if="step.retryable !== false"
                  type="button"
                  class="btn btn-primary btn-sm"
                  :disabled="!canWrite || execBusyId === step.id || retryingAll"
                  @click="retryExec(step)"
                >
                  <RefreshCw :size="12" :class="{ spin: execBusyId === step.id }" /> 断点重试
                </button>
                <button
                  type="button"
                  class="btn btn-ghost btn-sm"
                  @click="navigateTo('library', 'attention', { exec: step.id })"
                >
                  详情 →
                </button>
              </div>
            </div>

            <button
              v-for="job in waitingJobs.slice(0, 3)"
              :key="job.id"
              type="button"
              class="warn-item"
              @click="navigateTo('ingest', 'transfers', { job: job.id })"
            >
              <AlertTriangle :size="14" />
              <div style="min-width: 0; flex: 1">
                <strong>{{ job.title || job.id }}</strong>
                <small style="overflow-wrap: anywhere">{{ job.error || '待确认 TMDB 匹配候选' }}</small>
              </div>
              <span>处理 →</span>
            </button>

            <button
              v-for="rev in pendingReviews.slice(0, 2)"
              :key="rev.id"
              type="button"
              class="warn-item"
              @click="navigateTo('library', 'attention')"
            >
              <AlertTriangle :size="14" />
              <div>
                <strong>云端缺失删除待审</strong>
                <small>{{ rev.reason }}</small>
              </div>
              <span>审核 →</span>
            </button>

            <button
              v-if="failedExecutions.length > 4"
              type="button"
              class="btn btn-sm"
              style="width: 100%"
              @click="navigateTo('library', 'attention')"
            >
              查看全部 {{ failedExecutions.length }} 条失败步骤
            </button>
          </div>
        </article>

        <!-- Tactile Quick Operations -->
        <article class="side-card">
          <div class="side-head">
            <h2>快捷运维</h2>
            <Sparkles :size="14" style="color: var(--accent)" />
          </div>
          <div class="ops-grid">
            <button
              type="button"
              class="op-tile"
              :disabled="!canWrite || Boolean(actionBusy)"
              @click="runQuickAction('sync')"
            >
              <span class="op-icon blue"><RefreshCw :size="14" :class="{ spin: actionBusy === 'sync' }" /></span>
              <span>增量同步库</span>
            </button>

            <button
              type="button"
              class="op-tile"
              :disabled="!canWrite || Boolean(actionBusy)"
              @click="runQuickAction('received')"
            >
              <span class="op-icon cyan"><Cloud :size="14" /></span>
              <span>整理接收目录</span>
            </button>

            <button
              type="button"
              class="op-tile"
              :disabled="!canWrite || Boolean(actionBusy)"
              @click="runQuickAction('cleanup')"
            >
              <span class="op-icon amber"><Trash2 :size="14" /></span>
              <span>清理到期接收</span>
            </button>

            <button type="button" class="op-tile" @click="navigateTo('observability', 'health')">
              <span class="op-icon ok"><Activity :size="14" /></span>
              <span>媒体库体检</span>
            </button>

            <button
              type="button"
              class="op-tile"
              :disabled="!isAdmin || Boolean(actionBusy)"
              @click="runQuickAction('backup')"
            >
              <span class="op-icon violet"><Database :size="14" /></span>
              <span>热备数据库</span>
            </button>

            <button type="button" class="op-tile" @click="navigateTo('policies', 'version')">
              <span class="op-icon neutral"><SlidersHorizontal :size="14" /></span>
              <span>整理与策略</span>
            </button>
          </div>
        </article>

        <!-- Recent Human-Readable Activity Feed -->
        <article class="side-card">
          <div class="side-head">
            <h2>最近运行动态</h2>
            <button type="button" class="btn btn-ghost btn-sm" @click="appStore.liveLogOpen = true">
              <Terminal :size="12" /> 实时日志
            </button>
          </div>

          <div v-if="initialLoading && !logs.length" class="feed-list" aria-hidden="true">
            <div v-for="n in 5" :key="n" class="log-skeleton shimmer-box"></div>
          </div>

          <div v-else-if="logs.length" class="feed-list">
            <div v-for="log in logs" :key="log.id" class="feed-row">
              <StatusBadge :status="log.level" :label="logCategoryLabel(log.category)" />
              <span class="feed-msg" :title="formatLogMessage(log).summary">{{ formatLogMessage(log).summary }}</span>
              <time class="num">{{ formatRelative(log.created_at) }}</time>
            </div>
          </div>
          <div v-else class="field-help">暂无运行动态</div>
        </article>
      </aside>
    </section>

    <!-- Quick 302 Playback Diagnose Modal -->
    <div v-if="diagModal.work" class="modal-backdrop" @click.self="diagModal.work = null">
      <div class="modal-panel narrow" role="dialog" aria-modal="true" aria-label="302 播放诊断">
        <div class="modal-header">
          <div>
            <h2 class="card-title">
              {{ diagModal.work.title }}
              <span v-if="diagModal.work.year" class="modal-year num">({{ diagModal.work.year }})</span>
            </h2>
            <p class="card-desc">
              {{ workSubtitle(diagModal.work) }}
              <template v-if="workQualityBadge(diagModal.work)"> · {{ workQualityBadge(diagModal.work) }}</template>
            </p>
          </div>
          <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭" @click="diagModal.work = null">
            <X :size="16" />
          </button>
        </div>

        <div class="modal-body">
          <div class="field">
            <span class="field-label">抽检本地 STRM 路径</span>
            <div class="path-box"><span class="mono">{{ diagModal.work.output_path || '-' }}</span></div>
          </div>

          <div v-if="diagModal.busy" class="callout">
            <LoaderCircle :size="16" class="spin" />
            <span>正在验证 STRM 索引与 115 302 签名直链…</span>
          </div>
          <div v-else-if="diagModal.error" class="callout danger">{{ diagModal.error }}</div>
          <div v-else-if="diagModal.result" class="diag-grid mono">
            <div class="diag-cell">
              <span>诊断结果</span>
              <strong :style="{ color: diagModal.result.redirect_ready ? 'var(--status-ok)' : 'var(--status-danger)' }">
                {{ diagModal.result.redirect_ready ? '302 链路可用' : diagModal.result.error || `失败(${diagModal.result.stage || 'unknown'})` }}
              </strong>
            </div>
            <div class="diag-cell">
              <span>耗时 / HTTP</span>
              <strong>{{ diagModal.result.elapsed_ms ?? '-' }} ms{{ diagModal.result.probe_status ? ` · ${diagModal.result.probe_status}` : '' }}</strong>
            </div>
            <div class="diag-cell">
              <span>CDN 节点</span>
              <strong>{{ diagModal.result.cdn_host || '已签发直链' }}</strong>
            </div>
            <div class="diag-cell">
              <span>缓存状态</span>
              <strong>{{ diagModal.result.cache || '-' }}</strong>
            </div>
          </div>
        </div>

        <div class="modal-footer">
          <button
            type="button"
            class="btn"
            @click="diagModal.work = null; navigateTo('observability', 'diagnose')"
          >
            打开诊断中心
          </button>
          <button
            type="button"
            class="btn btn-primary"
            :disabled="diagModal.busy"
            @click="diagModal.work && openQuickDiagnose(diagModal.work)"
          >
            <RefreshCw :size="14" :class="{ spin: diagModal.busy }" /> 重新诊断
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dash-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
}

/* ─── Hero Ambient Spotlight (Sculpted Floating Acrylic Slab) ─── */
.hero-card {
  position: relative;
  overflow: hidden;
  border-radius: 22px;
  border: 1px solid var(--card-border);
  border-top-color: var(--card-border-top);
  border-bottom-color: var(--card-border-bottom);
  background: var(--hero-grad);
  backdrop-filter: var(--glass-blur);
  box-shadow: var(--shadow-md), var(--surface-bevel);
}

.hero-card::before {
  content: '';
  position: absolute;
  top: 0;
  left: 0;
  right: 0;
  height: 3px;
  background: linear-gradient(90deg, #3b82f6 0%, #06b6d4 52%, #8b5cf6 100%);
  opacity: 0.9;
  z-index: 2;
}

.hero-ambient {
  position: absolute;
  inset: -44px;
  background-size: cover;
  background-position: center;
  filter: blur(50px) saturate(1.55);
  opacity: var(--hero-ambient-opacity);
  pointer-events: none;
  transform: scale(1.12);
}

.hero-inner {
  position: relative;
  z-index: 1;
  padding: 21px 22px 19px;
  display: flex;
  flex-direction: column;
  gap: 15px;
}

.hero-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  flex-wrap: wrap;
}

.hero-brand-wrap {
  display: flex;
  align-items: center;
  gap: 13px;
  min-width: 0;
}

.hero-emblem {
  width: 42px;
  height: 42px;
  border-radius: 13px;
  display: grid;
  place-items: center;
  background: linear-gradient(145deg, #60a5fa 0%, #2563eb 52%, #0891b2 100%);
  color: #ffffff;
  flex-shrink: 0;
  box-shadow:
    inset 0 1.5px 0 rgba(255, 255, 255, 0.5),
    inset 0 -2px 0 rgba(15, 23, 42, 0.25),
    0 6px 16px -3px rgba(37, 99, 235, 0.48);
}

.hero-copy {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.hero-title {
  font-size: 20px;
  font-weight: 780;
  letter-spacing: -0.025em;
  color: var(--text-primary);
}

.hero-subtitle {
  font-size: 13px;
  color: var(--text-secondary);
}

.hero-status-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 31px;
  padding: 0 12px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-subtle);
  background: linear-gradient(180deg, var(--bg-elevated) 0%, var(--bg-surface) 100%);
  box-shadow: var(--btn-bevel);
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
  transition: border-color 0.15s ease, transform 0.14s ease, box-shadow 0.15s ease;
}

.status-pill:hover {
  border-color: var(--accent-border);
  transform: translateY(-1.5px);
}

.status-pill:active {
  transform: translateY(1px) scale(0.985);
}

.status-pill.ok {
  color: var(--status-ok);
  background: var(--status-ok-bg);
  border-color: rgba(16, 185, 129, 0.28);
}

.status-pill.info {
  color: var(--status-info);
  background: var(--status-info-bg);
  border-color: rgba(59, 130, 246, 0.28);
}

.status-pill.danger {
  color: var(--status-danger);
  background: var(--status-danger-bg);
  border-color: rgba(239, 68, 68, 0.28);
}

.pulse-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: currentColor;
}

.pulse-dot.live {
  box-shadow: 0 0 0 0 currentColor;
  animation: soft-pulse 2.2s ease-out infinite;
}

@keyframes soft-pulse {
  0% {
    box-shadow: 0 0 0 0 rgba(16, 185, 129, 0.55);
  }
  70% {
    box-shadow: 0 0 0 6px rgba(16, 185, 129, 0);
  }
  100% {
    box-shadow: 0 0 0 0 rgba(16, 185, 129, 0);
  }
}

/* Spotlight Recessed Physical Input Trough */
.spotlight-form {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.spotlight-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 5px 6px 5px 7px;
  border-radius: 16px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  box-shadow: var(--surface-well);
  transition: border-color 0.16s ease, box-shadow 0.16s ease, background 0.16s ease;
}

.spotlight-bar:focus-within {
  background: var(--bg-elevated);
  border-color: var(--border-focus);
  box-shadow:
    inset 0 1px 2px rgba(15, 23, 42, 0.05),
    0 0 0 3px var(--accent-soft);
}

.spotlight-bar.offline:focus-within {
  border-color: #7c3aed;
  box-shadow:
    inset 0 1px 2px rgba(15, 23, 42, 0.05),
    0 0 0 3px rgba(124, 58, 237, 0.18);
}

.spotlight-mode {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 31px;
  padding: 0 11px;
  border-radius: 11px;
  background: linear-gradient(180deg, rgba(59, 130, 246, 0.2) 0%, rgba(59, 130, 246, 0.12) 100%);
  border: 1px solid rgba(59, 130, 246, 0.28);
  box-shadow: var(--spotlight-mode-shadow);
  color: var(--accent);
  font-size: 12px;
  font-weight: 700;
  white-space: nowrap;
  flex-shrink: 0;
}

.spotlight-mode.offline {
  background: linear-gradient(180deg, rgba(139, 92, 246, 0.24) 0%, rgba(124, 58, 237, 0.14) 100%);
  border-color: rgba(139, 92, 246, 0.34);
  color: var(--offline-accent);
}

.spotlight-input {
  flex: 1;
  min-width: 140px;
  height: 34px;
  border: 0;
  background: transparent;
  color: var(--text-primary);
  font-size: 13.5px;
  outline: none;
}

.spotlight-input::placeholder,
.spotlight-code::placeholder {
  color: var(--text-muted);
}

.spotlight-code {
  width: 78px;
  height: 30px;
  padding: 0 9px;
  border-radius: 9px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  box-shadow: inset 0 1px 2px rgba(15, 23, 42, 0.05);
  color: var(--text-primary);
  font-size: 12.5px;
  text-align: center;
  outline: none;
}

.spotlight-code:focus {
  border-color: var(--border-focus);
}

.spotlight-opt-btn {
  height: 30px;
  padding: 0 10px;
  border-radius: 9px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-muted);
  font-size: 11.5px;
  font-weight: 700;
  transition: all 0.15s ease;
}

.spotlight-opt-btn:hover,
.spotlight-opt-btn.active {
  background: var(--bg-elevated);
  color: var(--accent);
  border-color: var(--accent-border);
  box-shadow: var(--btn-bevel);
}

.spotlight-submit {
  min-height: 34px;
  padding: 0 16px;
  border-radius: 11px;
  flex-shrink: 0;
}

.spotlight-advanced {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.adv-select {
  width: 150px;
  min-height: 34px;
}

.adv-id {
  width: 220px;
  min-height: 34px;
}

/* ─── Cooldown Alert Banner ─── */
.cooldown-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  flex-wrap: wrap;
  padding: 13px 16px;
  border-radius: 16px;
  border: 1px solid rgba(245, 158, 11, 0.42);
  background: var(--status-warn-bg);
  backdrop-filter: var(--glass-blur);
  box-shadow: var(--shadow-sm), var(--surface-bevel);
}

.cooldown-left {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}

.cooldown-icon {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  background: linear-gradient(145deg, #f59e0b, #d97706);
  color: #ffffff;
  box-shadow: 0 6px 14px -3px rgba(217, 119, 6, 0.45), inset 0 1px 0 rgba(255, 255, 255, 0.35);
  flex-shrink: 0;
}

.cooldown-left strong {
  display: block;
  font-size: 13.5px;
  color: var(--text-primary);
}

.cooldown-left small {
  display: block;
  font-size: 12px;
  color: var(--text-secondary);
}

/* ─── 4 Sculpted Bento 3D KPI Cards ─── */
.bento-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 15px;
}

.bento-card {
  position: relative;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 11px;
  padding: 17px 18px 16px;
  border-radius: 20px;
  border: 1px solid var(--card-border);
  border-top-color: var(--card-border-top);
  border-bottom-color: var(--card-border-bottom);
  background: linear-gradient(180deg, var(--bg-surface-top) 0%, var(--bg-surface) 100%);
  backdrop-filter: var(--glass-blur);
  box-shadow: var(--shadow-sm), var(--surface-bevel);
  min-width: 0;
  transition: transform 0.22s cubic-bezier(0.22, 1, 0.36, 1), border-color 0.2s ease, box-shadow 0.22s ease;
}

.bento-card::after {
  content: '';
  position: absolute;
  top: 0;
  left: 18px;
  right: 18px;
  height: 2.5px;
  border-radius: 0 0 4px 4px;
  opacity: 0.85;
  pointer-events: none;
}

.bento-card.tint-blue::after { background: linear-gradient(90deg, #3b82f6, #06b6d4); }
.bento-card.tint-cyan::after { background: linear-gradient(90deg, #06b6d4, #34d399); }
.bento-card.tint-violet::after { background: linear-gradient(90deg, #8b5cf6, #3b82f6); }
.bento-card.tint-ok::after { background: linear-gradient(90deg, #10b981, #22d3ee); }
.bento-card.tint-warn::after { background: linear-gradient(90deg, #f59e0b, #ef4444); }

.bento-card::before {
  content: '';
  position: absolute;
  top: -36px;
  right: -36px;
  width: 120px;
  height: 120px;
  border-radius: 50%;
  filter: blur(26px);
  opacity: 0.18;
  pointer-events: none;
  transition: opacity 0.22s ease;
}

.bento-card.tint-blue::before { background: #3b82f6; }
.bento-card.tint-cyan::before { background: #06b6d4; }
.bento-card.tint-violet::before { background: #8b5cf6; }
.bento-card.tint-ok::before { background: #10b981; }
.bento-card.tint-warn::before { background: #f59e0b; }

.bento-card > * {
  position: relative;
  z-index: 1;
}

.bento-card.clickable {
  cursor: pointer;
}

.bento-card.clickable:hover {
  transform: translateY(-4px);
  border-color: var(--accent-border);
  box-shadow: var(--shadow-md), var(--surface-bevel);
}

.bento-card.clickable:hover::before {
  opacity: 0.28;
}

.bento-card.clickable:active {
  transform: translateY(-1px) scale(0.99);
}

.bento-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.bento-label {
  display: flex;
  align-items: center;
  gap: 9px;
  min-width: 0;
}

.bento-label h2 {
  font-size: 13.5px;
  font-weight: 680;
  color: var(--text-secondary);
  white-space: nowrap;
}

/* 3D Glossy App-Style Icon Badges */
.bento-icon {
  width: 32px;
  height: 32px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  flex-shrink: 0;
  color: #ffffff;
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.42);
}

.bento-icon.blue {
  background: linear-gradient(145deg, #60a5fa 0%, #2563eb 100%);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.45), 0 6px 14px -3px rgba(37, 99, 235, 0.46);
}

.bento-icon.cyan {
  background: linear-gradient(145deg, #22d3ee 0%, #0891b2 100%);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.45), 0 6px 14px -3px rgba(8, 145, 178, 0.46);
}

.bento-icon.violet {
  background: linear-gradient(145deg, #a78bfa 0%, #7c3aed 100%);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.45), 0 6px 14px -3px rgba(124, 58, 237, 0.46);
}

.bento-icon.ok {
  background: linear-gradient(145deg, #34d399 0%, #059669 100%);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.45), 0 6px 14px -3px rgba(5, 150, 105, 0.46);
}

.bento-icon.warn {
  background: linear-gradient(145deg, #fbbf24 0%, #d97706 100%);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.45), 0 6px 14px -3px rgba(217, 119, 6, 0.46);
}

.icon-ghost-btn {
  width: 28px;
  height: 28px;
  border-radius: 9px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-muted);
  display: grid;
  place-items: center;
  transition: background 0.15s ease, color 0.15s ease, box-shadow 0.15s ease;
}

.icon-ghost-btn:hover:not(:disabled) {
  background: var(--bg-elevated);
  border-color: var(--border-subtle);
  box-shadow: var(--btn-bevel);
  color: var(--accent);
}

.mini-pill-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 10px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-subtle);
  background: linear-gradient(180deg, var(--bg-elevated) 0%, var(--bg-surface) 100%);
  box-shadow: var(--btn-bevel);
  color: var(--text-secondary);
  font-size: 11.5px;
  font-weight: 600;
  transition: border-color 0.15s ease, color 0.15s ease, transform 0.14s ease;
}

.mini-pill-btn:hover:not(:disabled) {
  border-color: var(--accent-border);
  color: var(--accent);
  transform: translateY(-1px);
}

.muted-arrow {
  color: var(--text-muted);
}

.hero-metric {
  font-size: 26px;
  font-weight: 800;
  letter-spacing: -0.03em;
  line-height: 1.15;
  color: var(--text-primary);
}

.hero-metric.tone-ok {
  font-size: 22px;
  color: var(--status-ok);
}

.hero-metric.tone-warn {
  font-size: 22px;
  color: var(--status-warn);
}

.metric-unit {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-muted);
  margin-left: 4px;
  letter-spacing: 0;
}

.metric-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.metric-sub {
  margin-top: 4px;
  font-size: 12px;
  color: var(--text-muted);
}

.grade-pill {
  padding: 2px 9px;
  border-radius: var(--radius-pill);
  font-size: 11px;
  font-weight: 700;
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.25);
}

.grade-pill.ok { color: var(--status-ok); background: var(--status-ok-bg); }
.grade-pill.info { color: var(--status-info); background: var(--status-info-bg); }
.grade-pill.warn { color: var(--status-warn); background: var(--status-warn-bg); }
.grade-pill.neutral { color: var(--status-neutral); background: var(--status-neutral-bg); }

.soft-chip {
  padding: 2px 8px;
  border-radius: 8px;
  font-size: 11px;
  font-weight: 650;
  background: var(--bg-inset);
  color: var(--text-secondary);
  border: 1px solid var(--border-subtle);
  box-shadow: var(--surface-well);
}

/* KPI 1 Storage Ring */
.storage-body {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.storage-copy {
  min-width: 0;
}

.ring-box {
  position: relative;
  width: 66px;
  height: 66px;
  flex-shrink: 0;
  display: grid;
  place-items: center;
  border-radius: 50%;
  background: var(--bg-inset);
  box-shadow: var(--surface-well);
}

.ring-svg {
  width: 64px;
  height: 64px;
}

.ring-track {
  fill: none;
  stroke: var(--border-subtle);
  stroke-width: 6;
}

.ring-val {
  fill: none;
  stroke: url(#bentoStorageGrad);
  stroke-width: 6;
  stroke-linecap: round;
  filter: drop-shadow(0 2px 4px rgba(37, 99, 235, 0.35));
  transition: stroke-dashoffset 0.55s ease;
}

.ring-pct {
  position: absolute;
  font-size: 12.5px;
  font-weight: 800;
  color: var(--text-primary);
}

/* KPI 2 Sparkline */
.spark-wrap {
  height: 30px;
  display: flex;
  align-items: center;
}

.spark-svg {
  width: 100%;
  height: 30px;
  overflow: visible;
  filter: drop-shadow(0 2px 4px rgba(6, 182, 212, 0.25));
}

.slim-track {
  width: 100%;
  height: 7px;
  border-radius: var(--radius-pill);
  background: var(--bg-inset);
  box-shadow: var(--surface-well);
  overflow: hidden;
}

.slim-fill {
  display: block;
  height: 100%;
  border-radius: var(--radius-pill);
  transition: width 0.45s ease;
}

.slim-fill.cyan {
  background: linear-gradient(90deg, #3b82f6, #06b6d4);
}

/* KPI 3 Library Breakdown */
.lib-split-copy {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  font-size: 12px;
  color: var(--text-secondary);
}

.lib-split-copy span {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  display: inline-block;
  box-shadow: 0 0 6px currentColor;
}

.dot.blue { background: #3b82f6; color: rgba(59, 130, 246, 0.6); }
.dot.cyan { background: #06b6d4; color: rgba(6, 182, 212, 0.6); }

.comp-track {
  height: 7px;
  border-radius: var(--radius-pill);
  background: var(--bg-inset);
  box-shadow: var(--surface-well);
  overflow: hidden;
  display: flex;
  gap: 2px;
  padding: 1px;
}

.comp-seg {
  height: 100%;
  border-radius: var(--radius-pill);
  transition: width 0.4s ease;
}

.comp-seg.blue { background: linear-gradient(90deg, #2563eb, #60a5fa); }
.comp-seg.cyan { background: linear-gradient(90deg, #0891b2, #22d3ee); }
.comp-seg.violet { background: linear-gradient(90deg, #7c3aed, #a78bfa); }

/* KPI 4 Health Mini Pills (Recessed Wells) */
.health-pills {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
}

.mini-stat {
  font-size: 11.5px;
  color: var(--text-muted);
  padding: 4px 9px;
  border-radius: 9px;
  background: var(--bg-inset);
  box-shadow: var(--surface-well);
}

.mini-stat strong {
  color: var(--text-primary);
  font-weight: 750;
  margin-left: 3px;
}

.bento-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-top: 9px;
  border-top: 1px solid var(--border-subtle);
  font-size: 11.5px;
  color: var(--text-muted);
}

/* ─── Slim Single-Row Glowing Pipeline Bar ─── */
.pipeline-strip {
  border-radius: 18px;
  border: 1px solid var(--card-border);
  border-top-color: var(--card-border-top);
  border-bottom-color: var(--card-border-bottom);
  background: linear-gradient(180deg, var(--bg-surface-top) 0%, var(--bg-surface) 100%);
  backdrop-filter: var(--glass-blur);
  box-shadow: var(--shadow-sm), var(--surface-bevel);
  overflow: hidden;
}

.pipeline-nodes {
  display: grid;
  grid-template-columns: 1fr auto 1fr auto 1fr auto 1fr;
  align-items: center;
  gap: 4px;
  padding: 8px 10px;
}

.pipe-step {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px 12px;
  border-radius: 12px;
  border: 1px solid transparent;
  background: transparent;
  text-align: left;
  min-width: 0;
  transition: background 0.16s ease, border-color 0.16s ease, box-shadow 0.16s ease, transform 0.15s ease;
}

.pipe-step:hover {
  background: linear-gradient(180deg, var(--bg-elevated) 0%, var(--bg-surface) 100%);
  border-color: var(--border-subtle);
  box-shadow: var(--btn-bevel);
  transform: translateY(-1px);
}

.pipe-step.live {
  background: var(--status-info-bg);
  border-color: rgba(59, 130, 246, 0.25);
}

.pipe-step.warn {
  background: var(--status-warn-bg);
  border-color: rgba(245, 158, 11, 0.28);
}

.pipe-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  flex-shrink: 0;
}

.pipe-dot.ok {
  background: var(--status-ok);
  box-shadow: 0 0 8px rgba(16, 185, 129, 0.6);
}

.pipe-dot.info {
  background: var(--status-info);
  box-shadow: 0 0 8px rgba(59, 130, 246, 0.65);
}

.pipe-dot.warn {
  background: var(--status-warn);
  box-shadow: 0 0 8px rgba(245, 158, 11, 0.65);
}

.pipe-dot.pulse {
  animation: pipe-glow 1.8s ease-out infinite;
}

@keyframes pipe-glow {
  0% {
    box-shadow: 0 0 0 0 rgba(59, 130, 246, 0.6);
  }
  70% {
    box-shadow: 0 0 0 8px rgba(59, 130, 246, 0);
  }
  100% {
    box-shadow: 0 0 0 0 rgba(59, 130, 246, 0);
  }
}

.pipe-copy {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  flex: 1;
  min-width: 0;
}

.pipe-copy strong {
  font-size: 13px;
  font-weight: 680;
  color: var(--text-primary);
  white-space: nowrap;
}

.pipe-copy span {
  font-size: 12px;
  color: var(--text-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.pipe-sep {
  color: var(--text-muted);
  opacity: 0.5;
  flex-shrink: 0;
}

.live-drawer {
  border-top: 1px solid var(--border-subtle);
  padding: 9px 16px 10px;
  background: var(--bg-inset);
  box-shadow: inset 0 2px 5px rgba(15, 23, 42, 0.05);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.live-drawer-items {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.live-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 11px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--accent-border);
  background: var(--bg-elevated);
  box-shadow: var(--btn-bevel);
  font-size: 12px;
  color: var(--text-primary);
}

.live-chip em {
  font-style: normal;
  font-weight: 700;
  color: var(--accent);
}

.live-shimmer {
  height: 3.5px;
  border-radius: var(--radius-pill);
  background: var(--border-subtle);
  overflow: hidden;
}

.live-shimmer span {
  display: block;
  width: 34%;
  height: 100%;
  border-radius: var(--radius-pill);
  background: var(--accent-grad);
  animation: slide-bar 1.8s ease-in-out infinite;
}

@keyframes slide-bar {
  0% {
    transform: translateX(-110%);
  }
  100% {
    transform: translateX(310%);
  }
}

/* ─── Centerpiece Showcase Layout ─── */
.showcase-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.82fr) minmax(300px, 0.95fr);
  gap: 16px;
  align-items: start;
}

/* ─── Immersive Apple TV / Infuse 3D Media Wall ─── */
.wall-card {
  padding: 20px 22px 24px;
  border-radius: 22px;
  border: 1px solid var(--card-border);
  border-top-color: var(--card-border-top);
  border-bottom-color: var(--card-border-bottom);
  background: linear-gradient(180deg, var(--bg-surface-top) 0%, var(--bg-surface) 100%);
  backdrop-filter: var(--glass-blur);
  box-shadow: var(--shadow-md), var(--surface-bevel);
  min-width: 0;
}

.wall-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 18px;
  flex-wrap: wrap;
}

.section-title {
  font-size: 16.5px;
  font-weight: 780;
  letter-spacing: -0.015em;
  color: var(--text-primary);
}

.section-sub {
  margin-top: 2px;
  font-size: 12.5px;
  color: var(--text-muted);
}

.wall-controls {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

/* Recessed Segmented Filter with Elevated Active Pill */
.seg-filter {
  display: inline-flex;
  padding: 3px;
  border-radius: 12px;
  background: var(--bg-inset);
  border: 1px solid var(--border-subtle);
  box-shadow: var(--surface-well);
}

.seg-btn {
  border: 0;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  padding: 4px 12px;
  border-radius: 9px;
  transition: all 0.16s ease;
}

.seg-btn:hover {
  color: var(--text-primary);
}

.seg-btn.active {
  background: linear-gradient(180deg, var(--bg-elevated) 0%, var(--bg-surface) 100%);
  color: var(--accent);
  box-shadow: var(--btn-bevel);
}

.poster-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
}

/* Shimmer Skeletons */
.shimmer-box {
  background: linear-gradient(
    110deg,
    var(--bg-inset) 25%,
    var(--bg-elevated) 45%,
    var(--bg-inset) 65%
  );
  background-size: 220% 100%;
  animation: skeleton-sweep 1.4s ease-in-out infinite;
}

@keyframes skeleton-sweep {
  0% {
    background-position: 100% 0;
  }
  100% {
    background-position: -100% 0;
  }
}

.poster-skeleton {
  aspect-ratio: 2 / 3;
  border-radius: 16px;
  border: 1px solid var(--border-subtle);
}

.log-skeleton {
  height: 26px;
  border-radius: 8px;
}

/* 3D Perspective Poster Card */
.poster-card {
  display: block;
  padding: 0;
  border: 0;
  background: transparent;
  text-align: left;
  border-radius: 17px;
  transform: perspective(900px) translateY(0) rotateX(0deg) scale(1);
  transition: transform 0.28s cubic-bezier(0.22, 1, 0.36, 1);
  will-change: transform;
}

.poster-card:hover {
  transform: perspective(900px) translateY(-7px) rotateX(2.5deg) scale(1.018);
}

.poster-card:active {
  transform: perspective(900px) translateY(-2px) scale(0.99);
}

.poster-frame {
  position: relative;
  aspect-ratio: 2 / 3;
  border-radius: 17px;
  overflow: hidden;
  box-shadow:
    0 2px 6px rgba(15, 23, 42, 0.16),
    0 12px 26px -8px rgba(15, 23, 42, 0.32),
    inset 0 1px 0 rgba(255, 255, 255, 0.28),
    inset 0 0 0 1px rgba(255, 255, 255, 0.16);
  transition: box-shadow 0.28s ease;
}

/* Specular diagonal glass glare sweep */
.poster-frame::after {
  content: '';
  position: absolute;
  inset: -40%;
  z-index: 3;
  pointer-events: none;
  background: linear-gradient(
    118deg,
    transparent 38%,
    rgba(255, 255, 255, 0.22) 48%,
    rgba(255, 255, 255, 0.05) 54%,
    transparent 62%
  );
  transform: translateX(-65%) translateY(-20%);
  opacity: 0;
  transition: transform 0.55s cubic-bezier(0.22, 1, 0.36, 1), opacity 0.3s ease;
}

.poster-card:hover .poster-frame {
  box-shadow:
    0 6px 14px rgba(15, 23, 42, 0.22),
    0 24px 48px -10px rgba(15, 23, 42, 0.44),
    0 0 0 2px rgba(59, 130, 246, 0.5),
    inset 0 1px 0 rgba(255, 255, 255, 0.42);
}

.poster-card:hover .poster-frame::after {
  opacity: 1;
  transform: translateX(48%) translateY(15%);
}

.poster-img {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
  transition: transform 0.46s cubic-bezier(0.22, 1, 0.36, 1);
}

.poster-card:hover .poster-img {
  transform: scale(1.06);
}

.poster-fallback {
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
  font-size: 56px;
  font-weight: 800;
  color: rgba(255, 255, 255, 0.22);
  user-select: none;
}

.poster-top-row {
  position: absolute;
  top: 9px;
  left: 9px;
  right: 9px;
  z-index: 2;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.poster-pill {
  padding: 3px 8px;
  border-radius: 8px;
  font-size: 10.5px;
  font-weight: 700;
  letter-spacing: 0.01em;
  color: rgba(255, 255, 255, 0.96);
  background: rgba(8, 15, 30, 0.58);
  backdrop-filter: blur(12px);
  border: 1px solid rgba(255, 255, 255, 0.2);
  box-shadow: 0 4px 10px rgba(0, 0, 0, 0.25), inset 0 1px 0 rgba(255, 255, 255, 0.22);
  white-space: nowrap;
}

.poster-pill.quality {
  background: linear-gradient(135deg, rgba(37, 99, 235, 0.84), rgba(6, 182, 212, 0.78));
  border-color: rgba(191, 219, 254, 0.42);
}

.poster-hover-play {
  position: absolute;
  inset: 0;
  z-index: 2;
  display: grid;
  place-items: center;
  opacity: 0;
  transition: opacity 0.22s ease;
  pointer-events: none;
}

.poster-card:hover .poster-hover-play {
  opacity: 1;
}

.play-orb {
  width: 46px;
  height: 46px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  padding-left: 2px;
  background: rgba(255, 255, 255, 0.92);
  color: #0f172a;
  box-shadow:
    0 14px 32px rgba(0, 0, 0, 0.42),
    0 0 0 6px rgba(255, 255, 255, 0.2),
    inset 0 1px 0 #ffffff;
  transform: scale(0.8);
  transition: transform 0.24s cubic-bezier(0.22, 1, 0.36, 1);
}

.poster-card:hover .play-orb {
  transform: scale(1);
}

.poster-scrim {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  z-index: 2;
  padding: 46px 11px 11px;
  background: linear-gradient(
    to top,
    rgba(6, 10, 22, 0.94) 0%,
    rgba(6, 10, 22, 0.68) 54%,
    rgba(6, 10, 22, 0) 100%
  );
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.poster-title-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 6px;
}

.poster-title {
  font-size: 13.5px;
  font-weight: 700;
  color: #ffffff;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  text-shadow: 0 1px 4px rgba(0, 0, 0, 0.55);
}

.poster-year {
  font-size: 11px;
  font-weight: 600;
  color: rgba(255, 255, 255, 0.68);
  flex-shrink: 0;
}

.poster-meta {
  font-size: 11px;
  color: rgba(255, 255, 255, 0.82);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.wall-empty {
  padding: 48px 20px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  text-align: center;
  color: var(--text-muted);
}

.wall-empty strong {
  font-size: 14.5px;
  color: var(--text-primary);
}

.wall-empty p {
  font-size: 12.5px;
  max-width: 340px;
}

/* ─── Right Smart Sidebar ─── */
.side-stack {
  display: flex;
  flex-direction: column;
  gap: 15px;
  min-width: 0;
}

.health-pill-card {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 13px 16px;
  border-radius: 18px;
  border: 1px solid rgba(16, 185, 129, 0.34);
  border-top-color: var(--card-border-top);
  border-bottom-color: rgba(5, 150, 105, 0.32);
  background: linear-gradient(180deg, var(--bg-surface-top) 0%, var(--bg-surface) 100%);
  backdrop-filter: var(--glass-blur);
  box-shadow: var(--shadow-sm), var(--surface-bevel);
}

.health-pill-left {
  display: flex;
  align-items: center;
  gap: 11px;
  min-width: 0;
}

.health-ok-icon {
  width: 34px;
  height: 34px;
  border-radius: 11px;
  display: grid;
  place-items: center;
  background: linear-gradient(145deg, #34d399 0%, #059669 100%);
  color: #ffffff;
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.45), 0 6px 14px -3px rgba(5, 150, 105, 0.46);
  flex-shrink: 0;
}

.health-pill-left strong {
  display: block;
  font-size: 13.5px;
  font-weight: 700;
  color: var(--text-primary);
}

.health-pill-left small {
  display: block;
  font-size: 11.5px;
  color: var(--text-muted);
}

.side-card {
  padding: 16px 18px;
  border-radius: 20px;
  border: 1px solid var(--card-border);
  border-top-color: var(--card-border-top);
  border-bottom-color: var(--card-border-bottom);
  background: linear-gradient(180deg, var(--bg-surface-top) 0%, var(--bg-surface) 100%);
  backdrop-filter: var(--glass-blur);
  box-shadow: var(--shadow-sm), var(--surface-bevel);
  min-width: 0;
}

.side-card.attention-expanded {
  border-color: rgba(245, 158, 11, 0.4);
}

.side-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 12px;
}

.side-head h2 {
  font-size: 14.5px;
  font-weight: 720;
  color: var(--text-primary);
}

.side-head-title {
  display: flex;
  align-items: center;
  gap: 7px;
}

/* Attention Expanded Items */
.attn-list {
  display: flex;
  flex-direction: column;
  gap: 9px;
}

.fail-box {
  padding: 11px 12px;
  border-radius: 12px;
  border: 1px solid rgba(239, 68, 68, 0.28);
  background: var(--bg-elevated);
  box-shadow: var(--btn-bevel);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.fail-box-head {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.fail-box-head strong {
  font-size: 12.5px;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  flex: 1;
}

.fail-obj {
  font-size: 11.5px;
  color: var(--text-muted);
  word-break: break-all;
}

.fail-reason {
  font-size: 12px;
  color: var(--status-danger);
  line-height: 1.45;
  word-break: break-word;
}

.fail-btns {
  display: flex;
  gap: 6px;
  margin-top: 2px;
}

.warn-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  border-radius: 12px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  box-shadow: var(--btn-bevel);
  color: var(--status-warn);
  text-align: left;
  transition: border-color 0.15s ease, transform 0.14s ease;
}

.warn-item:hover {
  border-color: var(--status-warn);
  transform: translateY(-1px);
}

.warn-item > div {
  flex: 1;
  min-width: 0;
}

.warn-item strong {
  display: block;
  font-size: 12.5px;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.warn-item small {
  display: block;
  font-size: 11.5px;
  color: var(--text-muted);
}

.warn-item > span {
  font-size: 11.5px;
  font-weight: 700;
  color: var(--accent);
  white-space: nowrap;
}

/* Tactile Sculpted Quick-Ops Keycaps */
.ops-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 9px;
}

.op-tile {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 10px 11px;
  border-radius: 13px;
  border: 1px solid var(--border-subtle);
  background: linear-gradient(180deg, var(--bg-elevated) 0%, var(--bg-surface) 100%);
  box-shadow: var(--btn-bevel);
  color: var(--text-primary);
  font-size: 12.5px;
  font-weight: 620;
  text-align: left;
  transition: border-color 0.16s ease, transform 0.16s cubic-bezier(0.22, 1, 0.36, 1), box-shadow 0.16s ease;
}

.op-tile:hover:not(:disabled) {
  border-color: var(--accent-border);
  transform: translateY(-2px);
  box-shadow: var(--shadow-sm), var(--surface-bevel);
}

.op-tile:active:not(:disabled) {
  transform: translateY(1px) scale(0.98);
}

.op-icon {
  width: 28px;
  height: 28px;
  border-radius: 9px;
  display: grid;
  place-items: center;
  flex-shrink: 0;
  color: #ffffff;
}

.op-icon.blue {
  background: linear-gradient(145deg, #60a5fa, #2563eb);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.4), 0 4px 10px -2px rgba(37, 99, 235, 0.45);
}

.op-icon.cyan {
  background: linear-gradient(145deg, #22d3ee, #0891b2);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.4), 0 4px 10px -2px rgba(8, 145, 178, 0.45);
}

.op-icon.amber {
  background: linear-gradient(145deg, #fbbf24, #d97706);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.4), 0 4px 10px -2px rgba(217, 119, 6, 0.45);
}

.op-icon.ok {
  background: linear-gradient(145deg, #34d399, #059669);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.4), 0 4px 10px -2px rgba(5, 150, 105, 0.45);
}

.op-icon.violet {
  background: linear-gradient(145deg, #a78bfa, #7c3aed);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.4), 0 4px 10px -2px rgba(124, 58, 237, 0.45);
}

.op-icon.neutral {
  background: linear-gradient(145deg, #94a3b8, #475569);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.38), 0 4px 10px -2px rgba(71, 85, 105, 0.42);
}

/* Human-Readable Activity Feed */
.feed-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.feed-row {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}

.feed-msg {
  color: var(--text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.feed-row time {
  font-size: 11px;
  color: var(--text-muted);
  white-space: nowrap;
}

/* ─── Modal Helpers ─── */
.modal-year {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-muted);
  margin-left: 4px;
}

.path-box {
  padding: 9px 12px;
  border-radius: 10px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  box-shadow: var(--surface-well);
  font-size: 12px;
  color: var(--text-secondary);
  word-break: break-all;
}

.diag-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}

.diag-cell {
  padding: 11px 12px;
  border-radius: 12px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  box-shadow: var(--surface-well);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.diag-cell span {
  font-size: 11px;
  color: var(--text-muted);
  font-family: var(--font-sans);
}

.diag-cell strong {
  font-size: 13px;
  color: var(--text-primary);
  word-break: break-word;
}

/* ─── Responsive Breakpoints ─── */
@media (max-width: 1240px) {
  .bento-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .showcase-grid {
    grid-template-columns: 1fr;
  }

  .poster-grid {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
}

@media (max-width: 860px) {
  .pipeline-nodes {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .pipe-sep {
    display: none;
  }

  .poster-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}

@media (max-width: 600px) {
  .bento-grid {
    grid-template-columns: 1fr;
  }

  .spotlight-bar {
    flex-wrap: wrap;
    padding: 8px;
  }

  .spotlight-input {
    min-width: 100%;
    order: 2;
  }

  .spotlight-submit {
    margin-left: auto;
  }

  .poster-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 12px;
  }

  .diag-grid {
    grid-template-columns: 1fr;
  }
}
</style>

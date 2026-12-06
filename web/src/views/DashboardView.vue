<script setup lang="ts">
import {
  Activity,
  AlertCircle,
  AlertTriangle,
  ArrowDownToLine,
  ArrowRight,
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
  observabilityApi,
  offlineApi,
  organizeApi,
  panApi,
  playbackApi,
  settingsApi,
} from '../api/endpoints'
import type {
  AuditLog,
  DashboardLibrarySummary,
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
const executions = ref<ExecutionStep[]>([])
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
const failedExecutions = computed(() => executions.value.filter(e => e.status !== 'completed' && Boolean(e.error)))
const attentionTotal = computed(() => waitingJobs.value.length + pendingReviews.value.length + failedExecutions.value.length)

const isOfflineInput = computed(() => /(?:^|\s)(magnet:\?|ed2k:\/\/)/i.test(quickForm.url.trim()))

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

// Hero subtle ambient backdrop from the latest work's poster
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

async function loadData() {
  const [dashRes, jobsRes, reviewsRes, execRes, logsRes] = await Promise.allSettled([
    panApi.dashboard(),
    ingestApi.listJobs(),
    organizeApi.reviews(),
    organizeApi.executions(),
    observabilityApi.logs({ hide_noise: true, limit: 6, offset: 0 }),
  ])

  if (dashRes.status === 'fulfilled') {
    const d = dashRes.value
    Object.assign(appStore.stats, d.stats || {})
    if (typeof d.cookie_ok === 'boolean') appStore.pan.connected = d.cookie_ok
    if (d.library) Object.assign(librarySummary, d.library)
    recentWorks.value = d.recent_works || []
    playback7d.value = d.playback_7d ?? null
    rateLimit.value = d.rate_limit ?? null
  }
  if (jobsRes.status === 'fulfilled') {
    const items = jobsRes.value.items || []
    jobs.value = items
    appStore.badges.activeIngest = items.filter(j => activeStatuses.has(j.status)).length
    appStore.badges.waitingMatch = items.filter(j => waitStatuses.has(j.status)).length
  }
  if (reviewsRes.status === 'fulfilled') {
    const items = reviewsRes.value.items || []
    reviews.value = items
    appStore.badges.pendingReviews = items.filter(r => r.status === 'pending').length
  }
  if (execRes.status === 'fulfilled') {
    const items = execRes.value.items || []
    executions.value = items
    appStore.badges.failedExecutions = items.filter(e => e.status !== 'completed' && Boolean(e.error)).length
  }
  if (logsRes.status === 'fulfilled') {
    logs.value = logsRes.value.items || []
  }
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
    pushToast('请输入 115 分享链接，或磁力 / ED2K 链接', 'warn')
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
  const label = step.title ? `${step.title} - ${step.item || step.kind_label || step.kind}` : step.id
  if (!window.confirm(`确定要忽略清理步骤记录“${label}”吗？不会删除任何媒体文件。`)) return
  execBusyId.value = step.id
  try {
    await organizeApi.deleteExecution(step.id)
    pushToast('已清理该执行步骤记录', 'ok')
    await loadData()
  } catch (err) {
    reportError(err, '清理记录失败')
  } finally {
    execBusyId.value = ''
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
  // Load directories once (static config) instead of polling every refresh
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
          <div class="hero-copy">
            <h1 class="hero-title">媒体控制中心</h1>
            <p class="hero-subtitle">{{ heroSummaryLine }}</p>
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
          <div class="spotlight-bar" :class="{ offline: isOfflineInput }">
            <span class="spotlight-mode" :class="{ offline: isOfflineInput }">
              <Magnet v-if="isOfflineInput" :size="14" />
              <Link2 v-else :size="14" />
              <span>{{ isOfflineInput ? '115 离线' : '分享转存' }}</span>
            </span>

            <input
              v-model="quickForm.url"
              type="text"
              class="spotlight-input"
              placeholder="粘贴 115 分享链接，或磁力（magnet:）/ ED2K 链接，一键入库…"
              :disabled="!canWrite || submitting"
            />

            <input
              v-if="!isOfflineInput"
              v-model="quickForm.code"
              type="text"
              class="spotlight-code"
              placeholder="提取码"
              maxlength="8"
              :disabled="!canWrite || submitting"
            />

            <button
              v-if="!isOfflineInput"
              type="button"
              class="spotlight-opt-btn"
              :class="{ active: quickForm.showAdvanced }"
              title="手动指定 TMDB ID"
              @click="quickForm.showAdvanced = !quickForm.showAdvanced"
            >
              TMDB
            </button>

            <button type="submit" class="btn btn-primary spotlight-submit" :disabled="!canWrite || submitting">
              <LoaderCircle v-if="submitting" :size="14" class="spin" />
              <ArrowDownToLine v-else :size="14" />
              {{ isOfflineInput ? '提交离线' : '转存入库' }}
            </button>
          </div>

          <div v-if="quickForm.showAdvanced && !isOfflineInput" class="spotlight-advanced">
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

    <!-- Row 1: 4 Unified Bento Light-Glass KPI Cards -->
    <section class="bento-grid">
      <!-- KPI 1: 115 Cloud Storage (the single refined ring) -->
      <article class="bento-card">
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
              <template v-else>{{ appStore.pan.error || '前往设置登录 115' }}</template>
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
      <article class="bento-card clickable" @click="navigateTo('observability', 'playback')">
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
                <stop offset="0%" stop-color="#06b6d4" stop-opacity="0.34" />
                <stop offset="100%" stop-color="#06b6d4" stop-opacity="0" />
              </linearGradient>
            </defs>
            <path :d="sparklinePath.area" fill="url(#sparkFillGrad)" />
            <path :d="sparklinePath.line" fill="none" stroke="#06b6d4" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
            <circle
              v-if="sparklinePath.dots.length"
              :cx="sparklinePath.dots[sparklinePath.dots.length - 1].x"
              :cy="sparklinePath.dots[sparklinePath.dots.length - 1].y"
              r="2.8"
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
      <article class="bento-card clickable" @click="navigateTo('library', 'records')">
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

      <!-- Compact Live Progress Strip (only shown while tasks or sync are active) -->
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

    <!-- Main Showcase: Centerpiece Immersive Media Wall + Smart Sidebar -->
    <section class="showcase-grid">
      <!-- Left: Apple TV / Infuse Style Media Wall -->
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

        <div v-if="filteredWorks.length" class="poster-grid">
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
                loading="lazy"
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

      <!-- Right: Smart Collapsible Health + Refined Quick Ops + Human-Readable Feed -->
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
            <button
              v-if="failedExecutions.length > 1"
              type="button"
              class="btn btn-primary btn-sm"
              :disabled="!canWrite || retryingAll"
              @click="retryAllExecs"
            >
              <RefreshCw :size="12" :class="{ spin: retryingAll }" /> 全部重试
            </button>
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
                  class="btn btn-primary btn-sm"
                  :disabled="!canWrite || execBusyId === step.id || retryingAll"
                  @click="retryExec(step)"
                >
                  <RefreshCw :size="12" :class="{ spin: execBusyId === step.id }" /> 断点重试
                </button>
                <button
                  type="button"
                  class="btn btn-sm"
                  :disabled="!canWrite || execBusyId === step.id || retryingAll"
                  @click="dismissExec(step)"
                >
                  <Trash2 :size="12" /> 忽略清理
                </button>
              </div>
            </div>

            <button
              v-for="job in waitingJobs.slice(0, 3)"
              :key="job.id"
              type="button"
              class="warn-item"
              @click="navigateTo('ingest', 'transfers')"
            >
              <AlertTriangle :size="14" />
              <div>
                <strong>{{ job.title || job.id }}</strong>
                <small>待确认 TMDB 匹配候选</small>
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

        <!-- Refined Quick Operations -->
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
          <div v-if="logs.length" class="feed-list">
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

/* ─── Hero Ambient Spotlight ─── */
.hero-card {
  position: relative;
  overflow: hidden;
  border-radius: 22px;
  border: 1px solid var(--border-glass);
  background: var(--bg-surface);
  backdrop-filter: var(--glass-blur);
  box-shadow: var(--shadow-sm), inset 0 1px 0 rgba(255, 255, 255, 0.35);
}

:global([data-theme='dark']) .hero-card {
  box-shadow: var(--shadow-sm), inset 0 1px 0 rgba(255, 255, 255, 0.08);
}

.hero-ambient {
  position: absolute;
  inset: -40px;
  background-size: cover;
  background-position: center;
  filter: blur(48px) saturate(1.45);
  opacity: 0.14;
  pointer-events: none;
  transform: scale(1.1);
}

:global([data-theme='dark']) .hero-ambient {
  opacity: 0.22;
}

.hero-inner {
  position: relative;
  z-index: 1;
  padding: 20px 22px 18px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.hero-top {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 14px;
  flex-wrap: wrap;
}

.hero-copy {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.hero-title {
  font-size: 20px;
  font-weight: 750;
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
  height: 30px;
  padding: 0 11px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
  transition: border-color 0.15s ease, transform 0.12s ease;
}

.status-pill:hover {
  border-color: var(--accent-border);
  transform: translateY(-1px);
}

.status-pill.ok {
  color: var(--status-ok);
  background: var(--status-ok-bg);
  border-color: transparent;
}

.status-pill.info {
  color: var(--status-info);
  background: var(--status-info-bg);
  border-color: transparent;
}

.status-pill.danger {
  color: var(--status-danger);
  background: var(--status-danger-bg);
  border-color: transparent;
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

/* Spotlight Unified Input */
.spotlight-form {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.spotlight-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 5px 5px 5px 8px;
  border-radius: 15px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  box-shadow: 0 4px 16px rgba(15, 23, 42, 0.04);
  transition: border-color 0.16s ease, box-shadow 0.16s ease;
}

.spotlight-bar:focus-within {
  border-color: var(--border-focus);
  box-shadow: 0 0 0 3px var(--accent-soft);
}

.spotlight-bar.offline:focus-within {
  border-color: #7c3aed;
  box-shadow: 0 0 0 3px rgba(124, 58, 237, 0.16);
}

.spotlight-mode {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 10px;
  border-radius: 10px;
  background: var(--accent-soft);
  color: var(--accent);
  font-size: 12px;
  font-weight: 700;
  white-space: nowrap;
  flex-shrink: 0;
}

.spotlight-mode.offline {
  background: rgba(124, 58, 237, 0.14);
  color: #7c3aed;
}

:global([data-theme='dark']) .spotlight-mode.offline {
  color: #c4b5fd;
  background: rgba(139, 92, 246, 0.22);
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
  background: var(--bg-inset);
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
  background: var(--accent-soft);
  color: var(--accent);
  border-color: var(--accent-border);
}

.spotlight-submit {
  min-height: 34px;
  padding: 0 15px;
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
  padding: 12px 16px;
  border-radius: 16px;
  border: 1px solid rgba(245, 158, 11, 0.38);
  background: var(--status-warn-bg);
  backdrop-filter: var(--glass-blur);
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
  background: rgba(245, 158, 11, 0.18);
  color: var(--status-warn);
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

/* ─── 4 Bento KPI Cards ─── */
.bento-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
}

.bento-card {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 11px;
  padding: 16px 18px;
  border-radius: 20px;
  border: 1px solid var(--border-glass);
  background: var(--bg-surface);
  backdrop-filter: var(--glass-blur);
  box-shadow: var(--shadow-sm), inset 0 1px 0 rgba(255, 255, 255, 0.35);
  min-width: 0;
  transition: transform 0.18s ease, border-color 0.18s ease, box-shadow 0.18s ease;
}

:global([data-theme='dark']) .bento-card {
  box-shadow: var(--shadow-sm), inset 0 1px 0 rgba(255, 255, 255, 0.06);
}

.bento-card.clickable {
  cursor: pointer;
}

.bento-card.clickable:hover {
  transform: translateY(-2px);
  border-color: var(--accent-border);
  box-shadow: var(--shadow-md);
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
  font-weight: 650;
  color: var(--text-secondary);
  white-space: nowrap;
}

.bento-icon {
  width: 30px;
  height: 30px;
  border-radius: 9px;
  display: grid;
  place-items: center;
  flex-shrink: 0;
}

.bento-icon.blue {
  background: rgba(59, 130, 246, 0.14);
  color: #3b82f6;
}

.bento-icon.cyan {
  background: rgba(6, 182, 212, 0.15);
  color: #0891b2;
}

:global([data-theme='dark']) .bento-icon.cyan {
  color: #22d3ee;
}

.bento-icon.violet {
  background: rgba(139, 92, 246, 0.15);
  color: #7c3aed;
}

:global([data-theme='dark']) .bento-icon.violet {
  color: #a78bfa;
}

.bento-icon.ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.bento-icon.warn {
  background: var(--status-warn-bg);
  color: var(--status-warn);
}

.icon-ghost-btn {
  width: 28px;
  height: 28px;
  border-radius: 8px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-muted);
  display: grid;
  place-items: center;
  transition: background 0.15s ease, color 0.15s ease;
}

.icon-ghost-btn:hover:not(:disabled) {
  background: var(--bg-elevated);
  border-color: var(--border-subtle);
  color: var(--accent);
}

.mini-pill-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 9px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 11.5px;
  font-weight: 600;
  transition: border-color 0.15s ease, color 0.15s ease;
}

.mini-pill-btn:hover:not(:disabled) {
  border-color: var(--accent);
  color: var(--accent);
}

.muted-arrow {
  color: var(--text-muted);
}

.hero-metric {
  font-size: 26px;
  font-weight: 780;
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
  padding: 2px 8px;
  border-radius: var(--radius-pill);
  font-size: 11px;
  font-weight: 700;
}

.grade-pill.ok {
  color: var(--status-ok);
  background: var(--status-ok-bg);
}

.grade-pill.info {
  color: var(--status-info);
  background: var(--status-info-bg);
}

.grade-pill.warn {
  color: var(--status-warn);
  background: var(--status-warn-bg);
}

.grade-pill.neutral {
  color: var(--status-neutral);
  background: var(--status-neutral-bg);
}

.soft-chip {
  padding: 2px 8px;
  border-radius: 7px;
  font-size: 11px;
  font-weight: 650;
  background: var(--bg-inset);
  color: var(--text-secondary);
  border: 1px solid var(--border-subtle);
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
  width: 64px;
  height: 64px;
  flex-shrink: 0;
  display: grid;
  place-items: center;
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
  transition: stroke-dashoffset 0.55s ease;
}

.ring-pct {
  position: absolute;
  font-size: 12.5px;
  font-weight: 750;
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
}

.slim-track {
  width: 100%;
  height: 6px;
  border-radius: var(--radius-pill);
  background: var(--bg-inset);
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
}

.dot.blue {
  background: #3b82f6;
}

.dot.cyan {
  background: #06b6d4;
}

.comp-track {
  height: 6px;
  border-radius: var(--radius-pill);
  background: var(--bg-inset);
  overflow: hidden;
  display: flex;
  gap: 2px;
}

.comp-seg {
  height: 100%;
  transition: width 0.4s ease;
}

.comp-seg.blue {
  background: #3b82f6;
}

.comp-seg.cyan {
  background: #06b6d4;
}

.comp-seg.violet {
  background: #8b5cf6;
}

/* KPI 4 Health Mini Pills */
.health-pills {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.mini-stat {
  font-size: 12px;
  color: var(--text-muted);
  padding: 3px 8px;
  border-radius: 8px;
  background: var(--bg-inset);
}

.mini-stat strong {
  color: var(--text-primary);
  font-weight: 700;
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
  border: 1px solid var(--border-glass);
  background: var(--bg-surface);
  backdrop-filter: var(--glass-blur);
  box-shadow: var(--shadow-sm);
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
  padding: 8px 12px;
  border-radius: 12px;
  border: 1px solid transparent;
  background: transparent;
  text-align: left;
  min-width: 0;
  transition: background 0.15s ease, border-color 0.15s ease;
}

.pipe-step:hover {
  background: var(--bg-elevated);
  border-color: var(--border-subtle);
}

.pipe-step.live {
  background: var(--status-info-bg);
}

.pipe-step.warn {
  background: var(--status-warn-bg);
}

.pipe-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  flex-shrink: 0;
}

.pipe-dot.ok {
  background: var(--status-ok);
}

.pipe-dot.info {
  background: var(--status-info);
}

.pipe-dot.warn {
  background: var(--status-warn);
}

.pipe-dot.pulse {
  animation: pipe-glow 1.8s ease-out infinite;
}

@keyframes pipe-glow {
  0% {
    box-shadow: 0 0 0 0 rgba(59, 130, 246, 0.55);
  }
  70% {
    box-shadow: 0 0 0 7px rgba(59, 130, 246, 0);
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
  font-weight: 650;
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
  opacity: 0.55;
  flex-shrink: 0;
}

.live-drawer {
  border-top: 1px solid var(--border-subtle);
  padding: 9px 16px 10px;
  background: var(--bg-inset);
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
  padding: 4px 10px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--accent-border);
  background: var(--bg-elevated);
  font-size: 12px;
  color: var(--text-primary);
}

.live-chip em {
  font-style: normal;
  font-weight: 700;
  color: var(--accent);
}

.live-shimmer {
  height: 3px;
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

/* ─── Immersive Apple TV / Infuse Media Wall ─── */
.wall-card {
  padding: 20px 22px 22px;
  border-radius: 22px;
  border: 1px solid var(--border-glass);
  background: var(--bg-surface);
  backdrop-filter: var(--glass-blur);
  box-shadow: var(--shadow-sm), inset 0 1px 0 rgba(255, 255, 255, 0.35);
  min-width: 0;
}

:global([data-theme='dark']) .wall-card {
  box-shadow: var(--shadow-sm), inset 0 1px 0 rgba(255, 255, 255, 0.06);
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
  font-weight: 750;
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

.seg-filter {
  display: inline-flex;
  padding: 3px;
  border-radius: 11px;
  background: var(--bg-inset);
  border: 1px solid var(--border-subtle);
}

.seg-btn {
  border: 0;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  padding: 4px 11px;
  border-radius: 8px;
  transition: all 0.15s ease;
}

.seg-btn:hover {
  color: var(--text-primary);
}

.seg-btn.active {
  background: var(--bg-elevated);
  color: var(--accent);
  box-shadow: 0 2px 8px rgba(15, 23, 42, 0.08);
}

.poster-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
}

.poster-card {
  display: block;
  padding: 0;
  border: 0;
  background: transparent;
  text-align: left;
  border-radius: 16px;
  transition: transform 0.24s cubic-bezier(0.22, 1, 0.36, 1), box-shadow 0.24s ease;
}

.poster-card:hover {
  transform: translateY(-5px);
}

.poster-frame {
  position: relative;
  aspect-ratio: 2 / 3;
  border-radius: 16px;
  overflow: hidden;
  box-shadow:
    0 10px 26px rgba(15, 23, 42, 0.14),
    inset 0 0 0 1px rgba(255, 255, 255, 0.18);
  transition: box-shadow 0.24s ease;
}

.poster-card:hover .poster-frame {
  box-shadow:
    0 20px 42px rgba(15, 23, 42, 0.26),
    0 0 0 2px var(--accent-border);
}

.poster-img {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
  transition: transform 0.42s cubic-bezier(0.22, 1, 0.36, 1);
}

.poster-card:hover .poster-img {
  transform: scale(1.055);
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
  background: rgba(8, 15, 30, 0.56);
  backdrop-filter: blur(10px);
  border: 1px solid rgba(255, 255, 255, 0.16);
  white-space: nowrap;
}

.poster-pill.quality {
  background: rgba(37, 99, 235, 0.72);
  border-color: rgba(147, 197, 253, 0.35);
}

.poster-hover-play {
  position: absolute;
  inset: 0;
  z-index: 2;
  display: grid;
  place-items: center;
  opacity: 0;
  transition: opacity 0.2s ease;
  pointer-events: none;
}

.poster-card:hover .poster-hover-play {
  opacity: 1;
}

.play-orb {
  width: 44px;
  height: 44px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  padding-left: 2px;
  background: rgba(255, 255, 255, 0.9);
  color: #0f172a;
  box-shadow: 0 12px 28px rgba(0, 0, 0, 0.35);
  transform: scale(0.84);
  transition: transform 0.22s cubic-bezier(0.22, 1, 0.36, 1);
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
  padding: 44px 11px 11px;
  background: linear-gradient(
    to top,
    rgba(6, 10, 22, 0.92) 0%,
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
  text-shadow: 0 1px 3px rgba(0, 0, 0, 0.45);
}

.poster-year {
  font-size: 11px;
  font-weight: 600;
  color: rgba(255, 255, 255, 0.66);
  flex-shrink: 0;
}

.poster-meta {
  font-size: 11px;
  color: rgba(255, 255, 255, 0.8);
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
  gap: 14px;
  min-width: 0;
}

.health-pill-card {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 13px 16px;
  border-radius: 18px;
  border: 1px solid rgba(16, 185, 129, 0.24);
  background: var(--bg-surface);
  backdrop-filter: var(--glass-blur);
  box-shadow: var(--shadow-sm);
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
  background: var(--status-ok-bg);
  color: var(--status-ok);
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
  border: 1px solid var(--border-glass);
  background: var(--bg-surface);
  backdrop-filter: var(--glass-blur);
  box-shadow: var(--shadow-sm);
  min-width: 0;
}

.side-card.attention-expanded {
  border-color: rgba(245, 158, 11, 0.34);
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
  font-weight: 700;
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
  border: 1px solid rgba(239, 68, 68, 0.25);
  background: var(--bg-elevated);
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
  color: var(--status-warn);
  text-align: left;
  transition: border-color 0.15s ease;
}

.warn-item:hover {
  border-color: var(--status-warn);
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

/* Quick Ops 2x3 Tiles */
.ops-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}

.op-tile {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 10px 11px;
  border-radius: 12px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-primary);
  font-size: 12.5px;
  font-weight: 600;
  text-align: left;
  transition: border-color 0.15s ease, transform 0.14s ease, box-shadow 0.15s ease;
}

.op-tile:hover:not(:disabled) {
  border-color: var(--accent-border);
  transform: translateY(-1px);
  box-shadow: 0 6px 16px rgba(37, 99, 235, 0.08);
}

.op-icon {
  width: 28px;
  height: 28px;
  border-radius: 8px;
  display: grid;
  place-items: center;
  flex-shrink: 0;
}

.op-icon.blue {
  background: rgba(59, 130, 246, 0.14);
  color: #3b82f6;
}

.op-icon.cyan {
  background: rgba(6, 182, 212, 0.15);
  color: #0891b2;
}

:global([data-theme='dark']) .op-icon.cyan {
  color: #22d3ee;
}

.op-icon.amber {
  background: var(--status-warn-bg);
  color: var(--status-warn);
}

.op-icon.ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.op-icon.violet {
  background: rgba(139, 92, 246, 0.15);
  color: #7c3aed;
}

:global([data-theme='dark']) .op-icon.violet {
  color: #a78bfa;
}

.op-icon.neutral {
  background: var(--status-neutral-bg);
  color: var(--status-neutral);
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
    gap: 11px;
  }

  .diag-grid {
    grid-template-columns: 1fr;
  }
}
</style>

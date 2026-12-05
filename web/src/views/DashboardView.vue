<script setup lang="ts">
import {
  AlertCircle,
  AlertTriangle,
  ArrowDownToLine,
  ArrowRight,
  CheckCircle2,
  Cloud,
  Film,
  Gauge,
  HardDrive,
  LoaderCircle,
  Play,
  RefreshCw,
  SlidersHorizontal,
  Sparkles,
  Terminal,
  Trash2,
  WandSparkles,
  Wifi,
  X,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ingestApi, observabilityApi, organizeApi, playbackApi, settingsApi } from '../api/endpoints'
import type {
  AuditLog,
  DeletionReview,
  ExecutionStep,
  OrganizationRecord,
  PlaybackDiagnoseResult,
  PlaybackEvent,
  TransferJob,
} from '../api/types'
import StatusBadge from '../components/StatusBadge.vue'
import { navigateTo } from '../router'
import {
  appStore,
  canWrite,
  isAdmin,
  pushToast,
  refreshGlobalSummary,
  refreshPanAccount,
  reportError,
} from '../stores/app'
import { formatRelative, formatSeasonEpisode, qualityChips } from '../utils/format'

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
const recentRecords = ref<OrganizationRecord[]>([])
const playbackEvents = ref<PlaybackEvent[]>([])
const mediaBreakdown = reactive({ movie: 0, tv: 0, other: 0 })
const strmRootPath = ref('')

const submitting = ref(false)
const actionBusy = ref('')
const execBusyId = ref('')
const retryingAll = ref(false)
const probingDirect = ref(false)
const liveProbeMs = ref<number | null>(null)

// Quick 302 diagnose modal from media shelf
const diagModal = reactive<{
  record: OrganizationRecord | null
  busy: boolean
  result: PlaybackDiagnoseResult | null
  error: string
}>({
  record: null,
  busy: false,
  result: null,
  error: '',
})

let pollTimer = 0

const activeStatuses = new Set(['queued', 'transferring', 'received', 'matching', 'organizing', 'verifying', 'retry'])
const waitStatuses = new Set(['waiting_match', 'needs_confirmation', 'unrecognized'])

const runningJobs = computed(() => jobs.value.filter(j => activeStatuses.has(j.status)))
const waitingJobs = computed(() => jobs.value.filter(j => waitStatuses.has(j.status)))
const completedJobs = computed(() => jobs.value.filter(j => ['completed', 'cleaned', 'success'].includes(j.status)))
const pendingReviews = computed(() => reviews.value.filter(r => r.status === 'pending'))
const failedExecutions = computed(() => executions.value.filter(e => e.status !== 'completed' && Boolean(e.error)))
const attentionTotal = computed(() => waitingJobs.value.length + pendingReviews.value.length + failedExecutions.value.length)

// Gauge 1: 115 Storage 240-deg arc
const panUsagePct = computed(() => {
  const { totalTB, usedTB, ready } = appStore.pan.account
  if (!ready || totalTB <= 0) return 0
  return Math.min(100, Number(((usedTB / totalTB) * 100).toFixed(1)))
})
const storageCircum = 2 * Math.PI * 44
const storageArc = storageCircum * (240 / 360)
const storageDash = computed(() => `${storageArc * (panUsagePct.value / 100)} ${storageCircum}`)

// Gauge 2: 302 Playback 180-deg speedometer from real playback events or live probe
const playbackStats = computed(() => {
  const valid = playbackEvents.value.filter(ev => typeof ev.elapsed_ms === 'number' && ev.elapsed_ms > 0)
  const okCount = playbackEvents.value.filter(ev => !ev.error && (!ev.status || ev.status < 400)).length
  const total = playbackEvents.value.length
  const avgMs = valid.length ? Math.round(valid.slice(0, 30).reduce((s, e) => s + (e.elapsed_ms || 0), 0) / Math.min(30, valid.length)) : null
  const displayMs = liveProbeMs.value ?? avgMs
  const successRate = total > 0 ? Number(((okCount / total) * 100).toFixed(1)) : null
  return { displayMs, successRate, total }
})
const speedHalfCircum = Math.PI * 44
const speedRatio = computed(() => {
  const ms = playbackStats.value.displayMs
  if (ms === null) return 0.12
  return Math.max(0.15, Math.min(0.96, 1 - (ms - 50) / 900))
})
const speedDash = computed(() => `${speedHalfCircum * speedRatio.value} ${speedHalfCircum * 2}`)

// Gauge 3: Pipeline Health 360-deg donut
const healthPct = computed(() => {
  const denom = Math.max(1, appStore.stats.media + jobs.value.length)
  const penalty = failedExecutions.value.length + pendingReviews.value.length + waitingJobs.value.length
  if (penalty === 0) return 100
  return Math.max(60, Number((100 - (penalty / Math.max(20, denom * 0.15)) * 10).toFixed(1)))
})
const ringCircum = 2 * Math.PI * 40
const healthOffset = computed(() => ringCircum * (1 - healthPct.value / 100))

// Gauge 4: Media Library Composition bar
const breakdownTotal = computed(() => mediaBreakdown.movie + mediaBreakdown.tv + mediaBreakdown.other)
const moviePct = computed(() => (breakdownTotal.value ? (mediaBreakdown.movie / breakdownTotal.value) * 100 : 0))
const tvPct = computed(() => (breakdownTotal.value ? (mediaBreakdown.tv / breakdownTotal.value) * 100 : 0))
const otherPct = computed(() => (breakdownTotal.value ? Math.max(0, 100 - moviePct.value - tvPct.value) : 0))

const cardGradients = [
  'linear-gradient(145deg, #2563eb, #1e3a8a 60%, #0f172a)',
  'linear-gradient(145deg, #0891b2, #115e59 60%, #042f2e)',
  'linear-gradient(145deg, #7c3aed, #3730a3 60%, #1e1b4b)',
  'linear-gradient(145deg, #d97706, #78350f 60%, #1c1917)',
]

const brokenPosters = reactive<Record<string, boolean>>({})

function recordDisplayTitle(rec: OrganizationRecord): string {
  if (rec.output_path) {
    const segs = rec.output_path.split('/').filter(Boolean)
    for (let i = segs.length - 2; i >= 0; i--) {
      if (!/^season\s*\d+$/i.test(segs[i])) return segs[i].replace(/\s*\[tmdbid-\d+\]/i, '')
    }
  }
  return rec.name.replace(/\.[^.]+$/, '')
}

function posterURLFor(rec: OrganizationRecord): string {
  if (!rec.output_path && !rec.tmdb_id) return ''
  return organizeApi.mediaPosterURL({
    output_path: rec.output_path,
    kind: rec.kind,
    tmdb_id: rec.tmdb_id,
  })
}

// Deduplicate consecutive episodes of the same show so the Media Wall showcases up to 8 distinct works.
const wallRecords = computed(() => {
  const seen = new Set<string>()
  const out: OrganizationRecord[] = []
  for (const rec of recentRecords.value) {
    const key = rec.tmdb_id ? `${rec.kind || 'media'}:${rec.tmdb_id}` : recordDisplayTitle(rec).toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    out.push(rec)
    if (out.length >= 8) break
  }
  return out
})

async function loadData() {
  const [jobsRes, reviewsRes, execRes, logsRes, recRes, evRes, linksRes, dirRes] = await Promise.allSettled([
    ingestApi.listJobs(),
    organizeApi.reviews(),
    organizeApi.executions(),
    observabilityApi.logs({ limit: 6, offset: 0 }),
    organizeApi.records({ limit: 40, offset: 0 }),
    playbackApi.events(),
    organizeApi.mediaLinks(),
    settingsApi.getDirectories(),
    refreshGlobalSummary(),
  ])
  if (jobsRes.status === 'fulfilled') jobs.value = jobsRes.value.items || []
  if (reviewsRes.status === 'fulfilled') reviews.value = reviewsRes.value.items || []
  if (execRes.status === 'fulfilled') executions.value = execRes.value.items || []
  if (logsRes.status === 'fulfilled') logs.value = logsRes.value.items || []
  if (recRes.status === 'fulfilled') recentRecords.value = recRes.value.items || []
  if (evRes.status === 'fulfilled') playbackEvents.value = evRes.value.items || []
  if (dirRes.status === 'fulfilled' && dirRes.value?.strm_path) strmRootPath.value = dirRes.value.strm_path
  if (linksRes.status === 'fulfilled') {
    const links = linksRes.value.links || []
    let movie = 0
    let tv = 0
    let other = 0
    for (const l of links) {
      if (l.kind === 'movie') movie++
      else if (l.kind === 'tv') tv++
      else other++
    }
    mediaBreakdown.movie = movie
    mediaBreakdown.tv = tv
    mediaBreakdown.other = other
  }
}

async function submitQuickShare() {
  if (!quickForm.url.trim()) {
    pushToast('请输入 115 分享链接', 'warn')
    return
  }
  submitting.value = true
  try {
    const payload: { url: string; code?: string; tmdb_kind?: string; tmdb_id?: number } = {
      url: quickForm.url.trim(),
    }
    if (quickForm.code.trim()) payload.code = quickForm.code.trim()
    if (quickForm.tmdbKind && Number(quickForm.tmdbId) > 0) {
      payload.tmdb_kind = quickForm.tmdbKind
      payload.tmdb_id = Number(quickForm.tmdbId)
    }
    const job = await ingestApi.createJob(payload)
    quickForm.url = ''
    quickForm.code = ''
    quickForm.tmdbId = ''
    pushToast(job.duplicate ? '分享已存在，已复用原任务' : '已加入 115 转存队列', 'ok')
    await loadData()
  } catch (err) {
    reportError(err, '提交转存任务失败')
  } finally {
    submitting.value = false
  }
}

async function runQuickAction(kind: 'sync' | 'received' | 'local' | 'scrape') {
  if (actionBusy.value) return
  actionBusy.value = kind
  try {
    if (kind === 'sync') {
      await ingestApi.runSync(false)
      pushToast('已触发增量同步', 'ok')
    } else if (kind === 'received') {
      const res = await ingestApi.organizeReceived(false)
      pushToast(`接收目录增量整理完成：新排队 ${res.queued || 0}，跳过 ${res.skipped || 0}`, 'ok')
    } else if (kind === 'local') {
      const res = await organizeApi.queueLocal(false)
      pushToast(`待整理目录入队完成：新排队 ${res.queued || 0}，跳过 ${res.skipped || 0}`, 'ok')
    } else {
      await organizeApi.scrapeLibrary()
      pushToast('已提交全库补全刮削任务', 'ok')
    }
    await loadData()
  } catch (err) {
    reportError(err)
  } finally {
    actionBusy.value = ''
  }
}

async function probeDirect302() {
  if (!isAdmin.value) {
    await loadData()
    pushToast('已刷新最近播放事件指标', 'info')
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

async function openQuickDiagnose(rec: OrganizationRecord) {
  diagModal.record = rec
  diagModal.result = null
  diagModal.error = ''
  if (!rec.output_path) {
    diagModal.error = '该记录暂无本地 STRM 输出路径'
    return
  }
  const root = strmRootPath.value.replace(/\/+$/, '')
  const relPath =
    root && rec.output_path.startsWith(root + '/')
      ? rec.output_path.slice(root.length + 1)
      : rec.output_path.replace(/^\/+/, '')
  diagModal.busy = true
  try {
    diagModal.result = await playbackApi.diagnose({ path: relPath, check_link: true })
  } catch (err) {
    diagModal.error = err instanceof Error ? err.message : String(err)
  } finally {
    diagModal.busy = false
  }
}

onMounted(() => {
  void loadData()
  pollTimer = window.setInterval(() => {
    if (!document.hidden) void loadData()
  }, 12_000)
})

onBeforeUnmount(() => window.clearInterval(pollTimer))
</script>

<template>
  <div class="page-stack">
    <!-- Row 1: 4 Real-Data Visual SVG Gauges -->
    <section class="gauge-grid">
      <!-- Gauge 1: 115 Cloud Storage Arc -->
      <article class="card gauge-card">
        <div class="gauge-head">
          <div>
            <span class="page-kicker">STORAGE QUOTA</span>
            <h2 class="gauge-title">115 云盘容量</h2>
          </div>
          <button
            type="button"
            class="btn btn-sm"
            :disabled="appStore.pan.loading"
            @click="refreshPanAccount(true)"
          >
            <RefreshCw :size="12" :class="{ spin: appStore.pan.loading }" /> 刷新
          </button>
        </div>

        <div class="arc-wrap">
          <svg viewBox="0 0 120 104" class="svg-arc">
            <defs>
              <linearGradient id="dashBlueGrad" x1="0%" y1="0%" x2="100%" y2="0%">
                <stop offset="0%" stop-color="#3b82f6" />
                <stop offset="100%" stop-color="#06b6d4" />
              </linearGradient>
            </defs>
            <circle
              cx="60"
              cy="58"
              r="44"
              class="arc-bg"
              :stroke-dasharray="`${storageArc} ${storageCircum}`"
              transform="rotate(150 60 58)"
            />
            <circle
              cx="60"
              cy="58"
              r="44"
              class="arc-val blue"
              :stroke-dasharray="storageDash"
              transform="rotate(150 60 58)"
            />
          </svg>
          <div class="arc-center">
            <strong class="num">{{ appStore.pan.account.ready ? `${panUsagePct}%` : '--' }}</strong>
            <span class="num">
              {{ appStore.pan.account.ready ? `剩 ${appStore.pan.account.remainTB.toFixed(1)} TB` : '未读取' }}
            </span>
          </div>
        </div>

        <div class="gauge-foot num">
          <template v-if="appStore.pan.account.ready">
            <span>已用 {{ appStore.pan.account.usedTB.toFixed(2) }} TB</span>
            <span>共 {{ appStore.pan.account.totalTB.toFixed(1) }} TB</span>
          </template>
          <template v-else>
            <span>{{ appStore.pan.error || '前往设置登录 115' }}</span>
          </template>
        </div>
      </article>

      <!-- Gauge 2: 302 Direct Playback Speedometer -->
      <article class="card gauge-card">
        <div class="gauge-head">
          <div>
            <span class="page-kicker">302 SPEEDOMETER</span>
            <h2 class="gauge-title">直链起播响应</h2>
          </div>
          <button type="button" class="btn btn-sm" :disabled="probingDirect" @click="probeDirect302">
            <Wifi :size="12" :class="{ spin: probingDirect }" /> {{ probingDirect ? '测速中' : '测速' }}
          </button>
        </div>

        <div class="speed-wrap">
          <svg viewBox="0 0 120 74" class="svg-speed">
            <defs>
              <linearGradient id="dashCyanGrad" x1="0%" y1="0%" x2="100%" y2="0%">
                <stop offset="0%" stop-color="#10b981" />
                <stop offset="100%" stop-color="#06b6d4" />
              </linearGradient>
            </defs>
            <circle
              cx="60"
              cy="62"
              r="44"
              class="arc-bg"
              :stroke-dasharray="`${speedHalfCircum} ${speedHalfCircum * 2}`"
              transform="rotate(180 60 62)"
            />
            <circle
              cx="60"
              cy="62"
              r="44"
              class="arc-val cyan"
              :stroke-dasharray="speedDash"
              transform="rotate(180 60 62)"
            />
          </svg>
          <div class="speed-center">
            <strong class="num">
              <template v-if="playbackStats.displayMs !== null">{{ playbackStats.displayMs }}<small>ms</small></template>
              <template v-else>--</template>
            </strong>
            <span>{{ playbackStats.displayMs !== null ? '302 零转码直链' : '点击右上测速或点播' }}</span>
          </div>
        </div>

        <div class="gauge-foot num">
          <span>近期事件 {{ playbackStats.total }} 条</span>
          <span :class="playbackStats.successRate === null || playbackStats.successRate >= 95 ? 'ok-txt' : ''">
            {{ playbackStats.successRate !== null ? `成功率 ${playbackStats.successRate}%` : '等待播控采样' }}
          </span>
        </div>
      </article>

      <!-- Gauge 3: Pipeline Health Donut -->
      <article
        class="card gauge-card clickable"
        @click="navigateTo('library', failedExecutions.length || pendingReviews.length ? 'attention' : 'records')"
      >
        <div class="gauge-head">
          <div>
            <span class="page-kicker">PIPELINE HEALTH</span>
            <h2 class="gauge-title">整理与刮削健康度</h2>
          </div>
          <span class="badge" :class="attentionTotal > 0 ? 'warn' : 'ok'">
            {{ attentionTotal > 0 ? `${attentionTotal} 项待办` : '全部正常' }}
          </span>
        </div>

        <div class="donut-row">
          <div class="donut-wrap">
            <svg viewBox="0 0 100 100" class="donut-svg">
              <circle cx="50" cy="50" r="40" class="arc-bg" />
              <circle
                cx="50"
                cy="50"
                r="40"
                class="arc-val violet"
                :stroke-dasharray="ringCircum"
                :stroke-dashoffset="healthOffset"
                transform="rotate(-90 50 50)"
              />
            </svg>
            <strong class="num">{{ healthPct }}%</strong>
          </div>
          <div class="donut-stats num">
            <div><span>已完成转存</span><strong>{{ completedJobs.length }} / {{ jobs.length }}</strong></div>
            <div><span>失败执行步</span><strong>{{ failedExecutions.length }}</strong></div>
            <div><span>待审 / 待确认</span><strong>{{ pendingReviews.length + waitingJobs.length }}</strong></div>
          </div>
        </div>

        <div class="gauge-foot">
          <span>{{ failedExecutions.length ? '点击直达失败步骤详情' : '点击查看整理记录' }}</span>
          <span>→</span>
        </div>
      </article>

      <!-- Gauge 4: Media Library Composition -->
      <article class="card gauge-card">
        <div class="gauge-head">
          <div>
            <span class="page-kicker">LIBRARY INDEX</span>
            <h2 class="gauge-title">媒体库构成分布</h2>
          </div>
          <button
            type="button"
            class="btn btn-sm"
            :disabled="!canWrite || actionBusy === 'sync' || appStore.sync.running"
            @click="runQuickAction('sync')"
          >
            <RefreshCw :size="12" :class="{ spin: actionBusy === 'sync' || appStore.sync.running }" /> 同步
          </button>
        </div>

        <div class="lib-total">
          <strong class="num">{{ appStore.stats.media.toLocaleString() }}</strong>
          <span>已登记 STRM 媒体</span>
        </div>

        <div class="stack-bar">
          <span :style="{ width: `${moviePct || (breakdownTotal ? 0 : 34)}%`, background: '#3b82f6' }" />
          <span :style="{ width: `${tvPct || (breakdownTotal ? 0 : 52)}%`, background: '#8b5cf6' }" />
          <span :style="{ width: `${otherPct || (breakdownTotal ? 0 : 14)}%`, background: '#06b6d4' }" />
        </div>

        <div class="legend num">
          <span><i style="background: #3b82f6" /> 电影 {{ mediaBreakdown.movie }}</span>
          <span><i style="background: #8b5cf6" /> 剧集 {{ mediaBreakdown.tv }}</span>
          <span v-if="mediaBreakdown.other > 0"><i style="background: #06b6d4" /> 其他 {{ mediaBreakdown.other }}</span>
        </div>

        <div class="gauge-foot">
          <span>同步：{{ appStore.sync.last_run ? formatRelative(appStore.sync.last_run) : '尚未执行' }}</span>
          <span :class="appStore.sync.last_error ? 'danger-txt' : 'ok-txt'">
            {{ appStore.sync.running ? '运行中' : appStore.sync.last_error ? '上次异常' : `${appStore.sync.files} 项` }}
          </span>
        </div>
      </article>
    </section>

    <!-- Row 2: Full-Width 12-Col Split Cockpit -->
    <section class="cockpit-grid">
      <!-- Left Main 8 Cols -->
      <div class="cockpit-main">
        <!-- Quick Share Submit Bar -->
        <form class="card card-compact quick-submit-card" @submit.prevent="submitQuickShare">
          <div class="quick-submit-main">
            <input
              v-model="quickForm.url"
              class="input"
              :disabled="!canWrite"
              placeholder="粘贴 115 分享链接（自动提取访问码），一键投递入库…"
            />
            <button type="button" class="btn btn-sm" @click="quickForm.showAdvanced = !quickForm.showAdvanced">
              {{ quickForm.showAdvanced ? '收起参数' : '提取码 / TMDB' }}
            </button>
            <button type="submit" class="btn btn-primary" :disabled="!canWrite || submitting">
              <LoaderCircle v-if="submitting" :size="14" class="spin" />
              <ArrowDownToLine v-else :size="14" />
              一键转存
            </button>
          </div>
          <div v-if="quickForm.showAdvanced" class="form-grid form-grid-3 quick-submit-extra">
            <label class="field">
              <span class="field-label">提取码（可选）</span>
              <input v-model="quickForm.code" class="input mono" placeholder="如 abcd" />
            </label>
            <label class="field">
              <span class="field-label">显式 TMDB 类型（可选）</span>
              <select v-model="quickForm.tmdbKind" class="select">
                <option value="">自动识别</option>
                <option value="movie">电影 movie</option>
                <option value="tv">电视剧 tv</option>
              </select>
            </label>
            <label class="field">
              <span class="field-label">显式 TMDB ID（可选）</span>
              <input v-model="quickForm.tmdbId" class="input mono" inputmode="numeric" placeholder="如 603" />
            </label>
          </div>
        </form>

        <!-- 4-Node Live Media Pipeline Topology -->
        <article class="card">
          <div class="card-header" style="margin-bottom: 12px">
            <div>
              <h2 class="card-title">自动化媒体链路（点击节点直达）</h2>
            </div>
            <span class="page-kicker">LIVE PIPELINE</span>
          </div>
          <div class="pipe-row">
            <button type="button" class="pipe-node" @click="navigateTo('ingest', 'transfers')">
              <span class="tile-icon blue"><Cloud :size="16" /></span>
              <div>
                <strong>115 分享转存</strong>
                <small class="num">{{ runningJobs.length }} 进行中 · 共 {{ jobs.length }}</small>
              </div>
            </button>
            <ArrowRight :size="14" class="pipe-arrow" />
            <button
              type="button"
              class="pipe-node"
              @click="navigateTo('library', failedExecutions.length ? 'attention' : 'records')"
            >
              <span class="tile-icon violet"><WandSparkles :size="16" /></span>
              <div>
                <strong>TMDB 整理刮削</strong>
                <small class="num">{{ failedExecutions.length }} 失败 · {{ waitingJobs.length }} 待确认</small>
              </div>
            </button>
            <ArrowRight :size="14" class="pipe-arrow" />
            <button type="button" class="pipe-node" @click="navigateTo('library', 'files')">
              <span class="tile-icon cyan"><HardDrive :size="16" /></span>
              <div>
                <strong>STRM 本地库</strong>
                <small class="num">{{ appStore.stats.media.toLocaleString() }} 索引</small>
              </div>
            </button>
            <ArrowRight :size="14" class="pipe-arrow" />
            <button type="button" class="pipe-node" @click="navigateTo('observability', 'playback')">
              <span class="tile-icon emerald"><Play :size="16" /></span>
              <div>
                <strong>302 原画播放</strong>
                <small class="num">{{ playbackStats.displayMs !== null ? `${playbackStats.displayMs}ms 直连` : '零转码网关' }}</small>
              </div>
            </button>
          </div>
        </article>

        <!-- Recent Organized Media Wall -->
        <article class="card">
          <div class="card-header">
            <div>
              <h2 class="card-title">近期入库媒体墙</h2>
              <p class="card-desc">展示最近完成整理的影片与剧集，点击任意卡片即可执行单文件 302 播放诊断</p>
            </div>
            <button type="button" class="btn btn-sm" @click="navigateTo('library', 'records')">
              全部整理记录 →
            </button>
          </div>

          <div v-if="wallRecords.length" class="shelf-grid">
            <button
              v-for="(rec, idx) in wallRecords"
              :key="rec.id"
              type="button"
              class="poster-card"
              @click="openQuickDiagnose(rec)"
            >
              <div class="poster-art" :style="{ background: cardGradients[idx % cardGradients.length] }">
                <img
                  v-if="!brokenPosters[rec.id] && posterURLFor(rec)"
                  :src="posterURLFor(rec)"
                  :alt="recordDisplayTitle(rec)"
                  class="poster-img"
                  loading="lazy"
                  @error="brokenPosters[rec.id] = true"
                />
                <div class="poster-scrim" />
                <div class="poster-tags">
                  <span v-if="formatSeasonEpisode(rec.season, rec.episode, rec.episode_end)" class="poster-tag">
                    {{ formatSeasonEpisode(rec.season, rec.episode, rec.episode_end) }}
                  </span>
                  <span v-for="chip in qualityChips(rec.quality).slice(0, 2)" :key="chip" class="poster-tag">
                    {{ chip }}
                  </span>
                  <span v-if="!qualityChips(rec.quality).length && !formatSeasonEpisode(rec.season, rec.episode, rec.episode_end)" class="poster-tag">
                    {{ rec.kind === 'tv' ? '剧集' : rec.kind === 'movie' ? '电影' : 'STRM' }}
                  </span>
                </div>
                <span class="poster-play"><Play :size="14" /></span>
              </div>
              <div class="poster-meta">
                <strong :title="recordDisplayTitle(rec)">{{ recordDisplayTitle(rec) }}</strong>
                <small>{{ formatRelative(rec.updated_at) }} · {{ rec.tmdb_id ? `TMDB #${rec.tmdb_id}` : '已映射' }}</small>
              </div>
            </button>
          </div>
          <div v-else class="empty-state">
            <Film :size="20" />
            <strong>暂无整理入库记录</strong>
            <span>投递 115 分享链接或点击右侧「整理接收目录」开始自动化入库。</span>
          </div>
        </article>
      </div>

      <!-- Right Side 4 Cols -->
      <div class="cockpit-side">
        <!-- Live Attention & Failure Diagnostics Card -->
        <article class="card">
          <div class="card-header" style="margin-bottom: 12px">
            <div>
              <h2 class="card-title">异常与待办诊断</h2>
              <p class="card-desc">直接显示影片名、失败对象与原因诊断</p>
            </div>
            <button
              v-if="failedExecutions.length && canWrite"
              type="button"
              class="btn btn-primary btn-sm"
              :disabled="retryingAll"
              @click="retryAllExecs"
            >
              <RefreshCw :size="12" :class="{ spin: retryingAll }" /> 全重试
            </button>
          </div>

          <div v-if="attentionTotal > 0" class="alert-list">
            <div v-for="step in failedExecutions.slice(0, 4)" :key="step.id" class="fail-item">
              <div class="fail-top">
                <AlertCircle :size="14" class="fail-ic" />
                <strong>{{ step.title || '执行步骤失败' }}</strong>
                <span class="chip accent">{{ step.kind_label || step.kind }}</span>
              </div>
              <div class="fail-obj">对象：{{ step.item || step.target_path || step.id }}</div>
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
              class="warn-row"
              @click="navigateTo('ingest', 'transfers')"
            >
              <AlertTriangle :size="14" />
              <div>
                <strong>{{ job.title || job.id }}</strong>
                <small>待人工确认 TMDB 候选</small>
              </div>
              <span>处理 →</span>
            </button>

            <button
              v-for="rev in pendingReviews.slice(0, 2)"
              :key="rev.id"
              type="button"
              class="warn-row"
              @click="navigateTo('library', 'attention')"
            >
              <AlertTriangle :size="14" />
              <div>
                <strong>缺失删除待审</strong>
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
              查看全部 {{ failedExecutions.length }} 条失败执行步骤
            </button>
          </div>

          <div v-else class="all-clear">
            <CheckCircle2 :size="22" style="color: var(--status-ok)" />
            <strong>所有自动化链路均健康运行</strong>
            <small>没有失败的执行步骤、待确认匹配或删除审核。</small>
          </div>
        </article>

        <!-- Quick Operations Toolbox -->
        <article class="card">
          <div class="card-header" style="margin-bottom: 12px">
            <div><h2 class="card-title">常用运维操作</h2></div>
            <Gauge :size="15" style="color: var(--accent)" />
          </div>
          <div class="ops-grid">
            <button type="button" class="op-btn" :disabled="!canWrite || Boolean(actionBusy)" @click="runQuickAction('sync')">
              <RefreshCw :size="15" :class="{ spin: actionBusy === 'sync' }" />
              <span>增量同步库</span>
            </button>
            <button type="button" class="op-btn" :disabled="!canWrite || Boolean(actionBusy)" @click="runQuickAction('received')">
              <Cloud :size="15" />
              <span>整理接收目录</span>
            </button>
            <button type="button" class="op-btn" :disabled="!canWrite || Boolean(actionBusy)" @click="runQuickAction('local')">
              <WandSparkles :size="15" />
              <span>整理待整理</span>
            </button>
            <button type="button" class="op-btn" :disabled="!canWrite || Boolean(actionBusy)" @click="runQuickAction('scrape')">
              <Sparkles :size="15" />
              <span>全库补全刮削</span>
            </button>
            <button type="button" class="op-btn" @click="navigateTo('settings', 'system')">
              <Wifi :size="15" />
              <span>网络代理探测</span>
            </button>
            <button type="button" class="op-btn" @click="navigateTo('policies', 'version')">
              <SlidersHorizontal :size="15" />
              <span>整理与分类策略</span>
            </button>
          </div>
        </article>

        <!-- Recent Audit Stream -->
        <article class="card">
          <div class="card-header" style="margin-bottom: 10px">
            <div><h2 class="card-title">最近运行动态</h2></div>
            <button type="button" class="btn btn-ghost btn-sm" @click="appStore.liveLogOpen = true">
              <Terminal :size="13" /> 实时日志
            </button>
          </div>
          <div v-if="logs.length" class="mini-logs">
            <div v-for="log in logs" :key="log.id" class="mini-log-row">
              <StatusBadge :status="log.level" :label="log.category" />
              <span class="mini-log-msg">{{ log.message }}</span>
              <time class="num">{{ formatRelative(log.created_at) }}</time>
            </div>
          </div>
          <div v-else class="field-help">暂无运行动态</div>
        </article>
      </div>
    </section>

    <!-- Quick 302 Playback Diagnose Modal -->
    <div v-if="diagModal.record" class="modal-backdrop" @click.self="diagModal.record = null">
      <div class="modal-panel narrow" role="dialog" aria-modal="true" aria-label="302 播放诊断">
        <div class="modal-header">
          <div>
            <span class="page-kicker">302 PLAYBACK DIAGNOSTICS</span>
            <h2 class="card-title">{{ recordDisplayTitle(diagModal.record) }}</h2>
          </div>
          <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭" @click="diagModal.record = null">
            <X :size="16" />
          </button>
        </div>
        <div class="modal-body">
          <div class="field">
            <span class="field-label">本地 STRM 路径</span>
            <div class="path-box"><span class="mono">{{ diagModal.record.output_path || '-' }}</span></div>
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
          <button type="button" class="btn" @click="diagModal.record = null; navigateTo('observability', 'diagnose')">打开链路诊断中心</button>
          <button type="button" class="btn btn-primary" :disabled="diagModal.busy" @click="openQuickDiagnose(diagModal.record)">
            <RefreshCw :size="14" :class="{ spin: diagModal.busy }" /> 重新诊断
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* 4-Gauge Row */
.gauge-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
}

.gauge-card {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 10px;
}

.gauge-card.clickable {
  cursor: pointer;
  transition: transform 0.16s ease, border-color 0.16s ease;
}

.gauge-card.clickable:hover {
  transform: translateY(-2px);
  border-color: var(--accent-border);
}

.gauge-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}

.gauge-title {
  font-size: 15px;
  font-weight: 700;
  margin-top: 2px;
}

.arc-wrap,
.speed-wrap {
  position: relative;
  display: grid;
  place-items: center;
}

.svg-arc {
  width: 138px;
  height: 112px;
}

.svg-speed {
  width: 150px;
  height: 92px;
}

.arc-bg {
  fill: none;
  stroke: var(--border-subtle);
  stroke-width: 9;
  stroke-linecap: round;
}

.arc-val {
  fill: none;
  stroke-width: 9;
  stroke-linecap: round;
  transition: stroke-dasharray 0.35s ease, stroke-dashoffset 0.35s ease;
}

.arc-val.blue { stroke: url(#dashBlueGrad); }
.arc-val.cyan { stroke: url(#dashCyanGrad); }
.arc-val.violet { stroke: #7c3aed; }

.arc-center {
  position: absolute;
  top: 36%;
  display: flex;
  flex-direction: column;
  align-items: center;
}

.arc-center strong {
  font-size: 22px;
  font-weight: 800;
}

.arc-center span {
  font-size: 11px;
  color: var(--text-muted);
}

.speed-center {
  position: absolute;
  bottom: 8px;
  display: flex;
  flex-direction: column;
  align-items: center;
}

.speed-center strong {
  font-size: 24px;
  font-weight: 800;
  line-height: 1;
}

.speed-center strong small {
  font-size: 12px;
  margin-left: 2px;
  font-weight: 600;
  color: var(--text-muted);
}

.speed-center span {
  font-size: 11px;
  color: var(--text-muted);
  margin-top: 4px;
}

.donut-row {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 6px 0;
}

.donut-wrap {
  position: relative;
  width: 92px;
  height: 92px;
  flex-shrink: 0;
  display: grid;
  place-items: center;
}

.donut-svg {
  width: 100%;
  height: 100%;
}

.donut-wrap strong {
  position: absolute;
  font-size: 16px;
  font-weight: 800;
}

.donut-stats {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12px;
}

.donut-stats div {
  display: flex;
  justify-content: space-between;
  gap: 6px;
}

.donut-stats span {
  color: var(--text-muted);
}

.lib-total {
  display: flex;
  align-items: baseline;
  gap: 8px;
  margin-top: 4px;
}

.lib-total strong {
  font-size: 30px;
  font-weight: 800;
  letter-spacing: -0.02em;
}

.lib-total span {
  font-size: 12px;
  color: var(--text-muted);
}

.stack-bar {
  display: flex;
  height: 10px;
  border-radius: 999px;
  overflow: hidden;
  gap: 2px;
  margin: 4px 0;
}

.stack-bar span {
  display: block;
  height: 100%;
  border-radius: 999px;
}

.legend {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
  font-size: 11.5px;
  color: var(--text-secondary);
}

.legend span {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.legend i {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  display: inline-block;
}

.gauge-foot {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  font-size: 11.5px;
  color: var(--text-muted);
  padding-top: 8px;
  border-top: 1px solid var(--border-subtle);
}

.ok-txt { color: var(--status-ok); font-weight: 600; }
.danger-txt { color: var(--status-danger); font-weight: 600; }

/* Cockpit 12-Col Split */
.cockpit-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.85fr) minmax(320px, 1fr);
  gap: 16px;
  align-items: start;
}

.cockpit-main,
.cockpit-side {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
}

.quick-submit-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.quick-submit-main {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.quick-submit-main > .input {
  flex: 1;
  min-width: 220px;
}

.quick-submit-extra {
  padding-top: 12px;
  border-top: 1px solid var(--border-subtle);
}

/* 4-Node Pipeline */
.pipe-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.pipe-node {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 11px 12px;
  border-radius: 14px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-primary);
  text-align: left;
  transition: transform 0.14s ease, border-color 0.14s ease;
}

.pipe-node:hover {
  transform: translateY(-2px);
  border-color: var(--accent);
}

.pipe-node strong {
  display: block;
  font-size: 12.5px;
}

.pipe-node small {
  display: block;
  font-size: 11px;
  color: var(--text-muted);
  margin-top: 1px;
}

.pipe-arrow {
  color: var(--text-muted);
  flex-shrink: 0;
}

.tile-icon {
  width: 36px;
  height: 36px;
  border-radius: 11px;
  display: grid;
  place-items: center;
  flex-shrink: 0;
}

.tile-icon.blue { background: rgba(37, 99, 235, 0.14); color: #2563eb; }
.tile-icon.violet { background: rgba(124, 58, 237, 0.14); color: #7c3aed; }
.tile-icon.cyan { background: rgba(6, 182, 212, 0.15); color: #0891b2; }
.tile-icon.emerald { background: rgba(16, 185, 129, 0.14); color: #059669; }

:global([data-theme='dark']) .tile-icon.blue { color: #60a5fa; }
:global([data-theme='dark']) .tile-icon.violet { color: #a78bfa; }
:global([data-theme='dark']) .tile-icon.cyan { color: #22d3ee; }
:global([data-theme='dark']) .tile-icon.emerald { color: #34d399; }

/* Media Shelf */
.shelf-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.poster-card {
  padding: 0;
  border-radius: 16px;
  overflow: hidden;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  text-align: left;
  color: var(--text-primary);
  transition: transform 0.16s ease, border-color 0.16s ease;
}

.poster-card:hover {
  transform: translateY(-3px);
  border-color: var(--accent);
}

.poster-art {
  position: relative;
  aspect-ratio: 2 / 3;
  padding: 10px;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  overflow: hidden;
}

.poster-img {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
  object-position: center top;
  transition: transform 0.25s ease;
}

.poster-card:hover .poster-img {
  transform: scale(1.04);
}

.poster-scrim {
  position: absolute;
  inset: 0;
  background: linear-gradient(180deg, rgba(15, 23, 42, 0.35) 0%, rgba(15, 23, 42, 0.04) 45%, rgba(15, 23, 42, 0.55) 100%);
  pointer-events: none;
}

.poster-tags {
  position: relative;
  z-index: 1;
  display: flex;
  gap: 4px;
  flex-wrap: wrap;
}

.poster-tag {
  font-family: var(--font-mono);
  font-size: 10px;
  font-weight: 700;
  color: #ffffff;
  padding: 2px 7px;
  border-radius: 999px;
  background: rgba(0, 0, 0, 0.48);
  backdrop-filter: blur(8px);
}

.poster-play {
  position: relative;
  z-index: 1;
  align-self: flex-end;
  width: 30px;
  height: 30px;
  border-radius: 50%;
  background: rgba(15, 23, 42, 0.52);
  border: 1px solid rgba(255, 255, 255, 0.3);
  backdrop-filter: blur(8px);
  color: #ffffff;
  display: grid;
  place-items: center;
}

.poster-meta {
  padding: 10px 12px;
}

.poster-meta strong {
  display: block;
  font-size: 13px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.poster-meta small {
  display: block;
  font-size: 11px;
  color: var(--text-muted);
  margin-top: 2px;
}

/* Right Side Alerts & Ops */
.alert-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.fail-item {
  padding: 12px;
  border-radius: 14px;
  border: 1px solid rgba(239, 68, 68, 0.28);
  background: var(--status-danger-bg);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.fail-top {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: 13px;
}

.fail-ic {
  color: var(--status-danger);
  flex-shrink: 0;
}

.fail-obj {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-primary);
}

.fail-reason {
  font-size: 12px;
  color: var(--text-secondary);
  line-height: 1.45;
}

.fail-btns {
  display: flex;
  gap: 6px;
  margin-top: 2px;
}

.warn-row {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 10px 12px;
  border-radius: 12px;
  border: 1px solid rgba(245, 158, 11, 0.32);
  background: var(--status-warn-bg);
  color: var(--text-primary);
  text-align: left;
  font-size: 12.5px;
}

.warn-row > svg {
  color: var(--status-warn);
  flex-shrink: 0;
}

.warn-row > div {
  flex: 1;
  min-width: 0;
}

.warn-row strong {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.warn-row small {
  display: block;
  font-size: 11.5px;
  color: var(--text-secondary);
}

.all-clear {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  padding: 24px 12px;
  text-align: center;
}

.all-clear small {
  font-size: 12px;
  color: var(--text-muted);
}

.ops-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 9px;
}

.op-btn {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 11px 12px;
  border-radius: 13px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-primary);
  font-size: 12.5px;
  font-weight: 600;
  transition: border-color 0.14s ease, color 0.14s ease;
}

.op-btn:hover:not(:disabled) {
  border-color: var(--accent);
  color: var(--accent);
}

.mini-logs {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.mini-log-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 9px;
  border-radius: 10px;
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
  font-size: 12px;
}

.mini-log-msg {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mini-log-row time {
  font-size: 11px;
  color: var(--text-muted);
  flex-shrink: 0;
}

.diag-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 8px;
  font-size: 12px;
}

.diag-cell {
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 10px 12px;
  border-radius: 10px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
}

.diag-cell span {
  font-size: 11px;
  color: var(--text-muted);
}

@media (max-width: 1280px) {
  .gauge-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .cockpit-grid {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 760px) {
  .gauge-grid,
  .shelf-grid {
    grid-template-columns: 1fr;
  }
  .pipe-row {
    flex-direction: column;
    align-items: stretch;
  }
  .pipe-arrow {
    display: none;
  }
}
</style>

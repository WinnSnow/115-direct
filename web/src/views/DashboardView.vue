<script setup lang="ts">
import {
  AlertTriangle,
  ArrowDownToLine,
  ArrowRight,
  CheckCircle2,
  Cloud,
  FolderTree,
  HardDrive,
  LoaderCircle,
  RefreshCw,
  Settings,
  SlidersHorizontal,
  Sparkles,
  Terminal,
  Upload,
  WandSparkles,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ingestApi, observabilityApi, organizeApi } from '../api/endpoints'
import type { AuditLog, DeletionReview, ExecutionStep, TransferJob } from '../api/types'
import StatusBadge from '../components/StatusBadge.vue'
import { navigateTo } from '../router'
import { appStore, canWrite, pushToast, refreshGlobalSummary, refreshPanAccount, reportError } from '../stores/app'
import { formatRelative, sourceLabel } from '../utils/format'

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
const submitting = ref(false)
const actionBusy = ref('')
let pollTimer = 0

const activeStatuses = new Set(['queued', 'transferring', 'received', 'matching', 'organizing', 'verifying', 'retry'])
const waitStatuses = new Set(['waiting_match', 'needs_confirmation', 'unrecognized'])

const runningJobs = computed(() => jobs.value.filter(j => activeStatuses.has(j.status)))
const waitingJobs = computed(() => jobs.value.filter(j => waitStatuses.has(j.status)))
const completedJobs = computed(() => jobs.value.filter(j => ['completed', 'cleaned', 'success'].includes(j.status)))
const pendingReviews = computed(() => reviews.value.filter(r => r.status === 'pending'))
const failedExecutions = computed(() => executions.value.filter(e => e.status !== 'completed' && Boolean(e.error)))

const attentionTotal = computed(() => waitingJobs.value.length + pendingReviews.value.length + failedExecutions.value.length)
const panUsagePct = computed(() => {
  const { totalTB, usedTB, ready } = appStore.pan.account
  if (!ready || totalTB <= 0) return 0
  return Math.min(100, Math.round((usedTB / totalTB) * 100))
})

async function loadData() {
  const [jobsRes, reviewsRes, execRes, logsRes] = await Promise.allSettled([
    ingestApi.listJobs(),
    organizeApi.reviews(),
    organizeApi.executions(),
    observabilityApi.logs({ limit: 8, offset: 0 }),
    refreshGlobalSummary(),
  ])
  if (jobsRes.status === 'fulfilled') jobs.value = jobsRes.value.items || []
  if (reviewsRes.status === 'fulfilled') reviews.value = reviewsRes.value.items || []
  if (execRes.status === 'fulfilled') executions.value = execRes.value.items || []
  if (logsRes.status === 'fulfilled') logs.value = logsRes.value.items || []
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

onMounted(() => {
  void loadData()
  pollTimer = window.setInterval(() => {
    if (!document.hidden) void loadData()
  }, 10_000)
})

onBeforeUnmount(() => window.clearInterval(pollTimer))
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div class="page-header-copy">
        <span class="page-kicker">OPERATIONS OVERVIEW</span>
        <h1 class="page-title">工作台总览</h1>
        <p class="page-subtitle">实时掌控 115 网盘配额、转存整理队列、同步状态与人工待办。</p>
      </div>
      <div class="page-actions">
        <button type="button" class="btn" @click="loadData">
          <RefreshCw :size="14" /> 刷新面板
        </button>
        <button type="button" class="btn btn-primary" @click="navigateTo('ingest', 'transfers')">
          <ArrowDownToLine :size="14" /> 转存队列
        </button>
      </div>
    </div>

    <!-- Quick Share Submit Bar -->
    <form class="card quick-submit-card" @submit.prevent="submitQuickShare">
      <div class="quick-submit-main">
        <input
          v-model="quickForm.url"
          class="input"
          :disabled="!canWrite"
          placeholder="粘贴 115 分享链接（支持链接自带提取码），直接投递转存…"
        />
        <button type="button" class="btn btn-sm" @click="quickForm.showAdvanced = !quickForm.showAdvanced">
          {{ quickForm.showAdvanced ? '收起参数' : '提取码 / TMDB' }}
        </button>
        <button type="submit" class="btn btn-primary" :disabled="!canWrite || submitting">
          <LoaderCircle v-if="submitting" :size="14" class="spin" />
          <ArrowDownToLine v-else :size="14" />
          加入转存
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

    <!-- KPI Grid -->
    <div class="kpi-grid">
      <article class="card kpi-card clickable" @click="navigateTo('files')">
        <div class="kpi-head">
          <span>已登记媒体</span>
          <HardDrive :size="16" />
        </div>
        <strong class="kpi-value num">{{ appStore.stats.media.toLocaleString() }}</strong>
        <small>点击浏览本地 STRM 与 115 目录</small>
      </article>

      <article class="card kpi-card clickable" @click="navigateTo('organize', attentionTotal > 0 ? 'records' : 'records')">
        <div class="kpi-head">
          <span>队列与待办</span>
          <AlertTriangle :size="16" :style="{ color: attentionTotal > 0 ? 'var(--status-warn)' : 'var(--accent)' }" />
        </div>
        <strong class="kpi-value num">{{ runningJobs.length }} / {{ attentionTotal }}</strong>
        <small>{{ runningJobs.length }} 处理中 · {{ attentionTotal }} 项待人工处理</small>
      </article>

      <article class="card kpi-card clickable" @click="navigateTo('ingest', 'sync')">
        <div class="kpi-head">
          <span>媒体库同步</span>
          <RefreshCw :size="16" :class="{ spin: appStore.sync.running }" />
        </div>
        <strong class="kpi-value num">{{ appStore.sync.running ? '同步中' : `${appStore.sync.files} 项` }}</strong>
        <small>
          {{ appStore.sync.last_run ? `上次：${formatRelative(appStore.sync.last_run)}` : '尚未执行同步' }}
          <template v-if="appStore.sync.last_error"> · 异常</template>
        </small>
      </article>

      <article class="card kpi-card">
        <div class="kpi-head">
          <span>115 空间占比</span>
          <button
            type="button"
            class="btn btn-ghost btn-sm"
            :disabled="appStore.pan.loading"
            @click="refreshPanAccount(true)"
          >
            <RefreshCw :size="12" :class="{ spin: appStore.pan.loading }" /> 刷新
          </button>
        </div>
        <strong class="kpi-value num">{{ appStore.pan.account.ready ? `${panUsagePct}%` : '未读取' }}</strong>
        <div class="progress-track">
          <div class="progress-fill" :class="{ warn: panUsagePct > 85, danger: panUsagePct > 95 }" :style="{ width: `${panUsagePct}%` }"></div>
        </div>
        <small class="num">
          <template v-if="appStore.pan.account.ready">
            {{ appStore.pan.account.username || `用户 ${appStore.pan.account.userID}` }} · 剩 {{ appStore.pan.account.remainTB.toFixed(2) }} / {{ appStore.pan.account.totalTB.toFixed(2) }} TB
          </template>
          <template v-else>{{ appStore.pan.error || '前往设置登录 115 账号' }}</template>
        </small>
      </article>
    </div>

    <!-- Three-Lane Pipeline Board -->
    <div class="lanes-grid">
      <!-- Lane 1: Active -->
      <section class="card lane-card">
        <div class="card-header">
          <div>
            <h2 class="card-title">正在执行</h2>
            <p class="card-desc">转存、识别、归档与整理中的任务</p>
          </div>
          <span class="badge info num">{{ runningJobs.length }}</span>
        </div>
        <div class="lane-list">
          <button
            v-for="job in runningJobs.slice(0, 6)"
            :key="job.id"
            type="button"
            class="lane-item"
            @click="navigateTo(job.source === 'local' ? 'organize' : 'ingest', job.source === 'local' ? 'records' : 'transfers')"
          >
            <div class="lane-item-top">
              <strong>{{ job.title || job.id }}</strong>
              <StatusBadge :status="job.status" />
            </div>
            <small>{{ sourceLabel(job.source) }} · {{ formatRelative(job.created_at) }}</small>
          </button>
          <div v-if="!runningJobs.length" class="empty-state">
            <strong>当前没有运行中的任务</strong>
            <span>系统空闲，随时可投递新链接</span>
          </div>
        </div>
      </section>

      <!-- Lane 2: Attention Required -->
      <section class="card lane-card">
        <div class="card-header">
          <div>
            <h2 class="card-title">需要人工干预</h2>
            <p class="card-desc">汇总待确认匹配、待审删除与失败步骤</p>
          </div>
          <span class="badge num" :class="attentionTotal > 0 ? 'warn' : 'ok'">{{ attentionTotal }}</span>
        </div>
        <div class="lane-list">
          <button
            v-for="job in waitingJobs.slice(0, 4)"
            :key="job.id"
            type="button"
            class="lane-item"
            @click="navigateTo(job.source === 'local' ? 'organize' : 'ingest', job.source === 'local' ? 'records' : 'transfers')"
          >
            <div class="lane-item-top">
              <strong>{{ job.title || '待识别媒体' }}</strong>
              <StatusBadge status="waiting_match" />
            </div>
            <small>需要确认 TMDB 条目 · {{ formatRelative(job.created_at) }}</small>
          </button>

          <button
            v-for="rev in pendingReviews.slice(0, 3)"
            :key="rev.id"
            type="button"
            class="lane-item"
            @click="navigateTo('organize', 'reviews')"
          >
            <div class="lane-item-top">
              <strong class="mono">{{ rev.remote_id }}</strong>
              <StatusBadge status="pending" label="删除待审" />
            </div>
            <small>{{ rev.reason }}</small>
          </button>

          <button
            v-for="exec in failedExecutions.slice(0, 3)"
            :key="exec.id"
            type="button"
            class="lane-item"
            @click="navigateTo('organize', 'executions')"
          >
            <div class="lane-item-top">
              <strong class="mono">{{ exec.id }}</strong>
              <StatusBadge status="failed" label="步骤失败" />
            </div>
            <small>{{ exec.error }}</small>
          </button>

          <div v-if="!attentionTotal" class="empty-state">
            <CheckCircle2 :size="20" style="color: var(--status-ok)" />
            <strong>暂无阻塞事项</strong>
            <span>匹配、删除审核与执行步骤均正常</span>
          </div>
        </div>
      </section>

      <!-- Lane 3: Recently Completed -->
      <section class="card lane-card">
        <div class="card-header">
          <div>
            <h2 class="card-title">最近完成</h2>
            <p class="card-desc">最新成功入库的转存与整理记录</p>
          </div>
          <button type="button" class="btn btn-ghost btn-sm" @click="navigateTo('organize', 'records')">
            全部 <ArrowRight :size="13" />
          </button>
        </div>
        <div class="lane-list">
          <button
            v-for="job in completedJobs.slice(0, 6)"
            :key="job.id"
            type="button"
            class="lane-item"
            @click="navigateTo('organize', 'records')"
          >
            <div class="lane-item-top">
              <strong>{{ job.title || job.id }}</strong>
              <span class="chip">{{ job.tmdb_kind === 'tv' ? '电视剧' : job.tmdb_kind === 'movie' ? '电影' : sourceLabel(job.source) }}</span>
            </div>
            <small>{{ sourceLabel(job.source) }} · {{ formatRelative(job.updated_at || job.created_at) }}</small>
          </button>
          <div v-if="!completedJobs.length" class="empty-state">
            <strong>暂无已完成任务</strong>
          </div>
        </div>
      </section>
    </div>

    <!-- Bottom Grid: Recent Signals + Quick Ops -->
    <div class="lower-grid">
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">最近系统信号</h2>
            <p class="card-desc">来自审计与运行时日志的最新事件</p>
          </div>
          <button type="button" class="btn btn-ghost btn-sm" @click="navigateTo('observability', 'logs')">
            查看全部日志 <ArrowRight :size="13" />
          </button>
        </div>
        <div class="signal-list">
          <div v-for="log in logs" :key="log.id" class="signal-row">
            <StatusBadge :status="log.level || 'info'" :label="log.category" />
            <span class="signal-text">{{ log.message }}</span>
            <time class="signal-time">{{ formatRelative(log.created_at) }}</time>
          </div>
          <div v-if="!logs.length" class="empty-state"><strong>暂无日志</strong></div>
        </div>
      </section>

      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">常用运维操作</h2>
            <p class="card-desc">一键触发高频扫描、刮削或直达关键配置</p>
          </div>
        </div>
        <div class="ops-grid">
          <button type="button" class="ops-btn" :disabled="!canWrite || Boolean(actionBusy)" @click="runQuickAction('sync')">
            <RefreshCw :size="17" :class="{ spin: actionBusy === 'sync' }" />
            <span>增量同步媒体库</span>
          </button>
          <button type="button" class="ops-btn" :disabled="!canWrite || Boolean(actionBusy)" @click="runQuickAction('received')">
            <Cloud :size="17" />
            <span>整理 115 接收目录</span>
          </button>
          <button type="button" class="ops-btn" :disabled="!canWrite || Boolean(actionBusy)" @click="runQuickAction('local')">
            <WandSparkles :size="17" />
            <span>整理本地待整理</span>
          </button>
          <button type="button" class="ops-btn" :disabled="!canWrite || Boolean(actionBusy)" @click="runQuickAction('scrape')">
            <Sparkles :size="17" />
            <span>全库补全刮削</span>
          </button>
          <button type="button" class="ops-btn" @click="navigateTo('ingest', 'uploads')">
            <Upload :size="17" />
            <span>本地断点上传</span>
          </button>
          <button type="button" class="ops-btn" @click="navigateTo('files')">
            <FolderTree :size="17" />
            <span>目录与直链诊断</span>
          </button>
          <button type="button" class="ops-btn" @click="appStore.liveLogOpen = true">
            <Terminal :size="17" />
            <span>打开实时日志窗</span>
          </button>
          <button type="button" class="ops-btn" @click="navigateTo('policies', 'version')">
            <SlidersHorizontal :size="17" />
            <span>整理与分类策略</span>
          </button>
          <button type="button" class="ops-btn" @click="navigateTo('settings', 'pan')">
            <Settings :size="17" />
            <span>115 与系统设置</span>
          </button>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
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
  padding-top: 10px;
  border-top: 1px dashed var(--border-subtle);
}

.kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
}

.kpi-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.kpi-card.clickable {
  cursor: pointer;
  transition: border-color 0.15s ease, transform 0.15s ease;
}

.kpi-card.clickable:hover {
  border-color: var(--accent-border);
  transform: translateY(-1px);
}

.kpi-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
}

.kpi-value {
  font-size: 26px;
  font-weight: 700;
  letter-spacing: -0.03em;
  color: var(--text-primary);
}

.kpi-card small {
  font-size: 12px;
  color: var(--text-muted);
}

.lanes-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
}

.lane-card {
  display: flex;
  flex-direction: column;
}

.lane-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  flex: 1;
}

.lane-item {
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding: 10px 12px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  text-align: left;
  transition: border-color 0.15s ease, background 0.15s ease;
}

.lane-item:hover {
  border-color: var(--accent-border);
  background: var(--bg-elevated);
}

.lane-item-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.lane-item-top strong {
  font-size: 13px;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lane-item small {
  font-size: 12px;
  color: var(--text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lower-grid {
  display: grid;
  grid-template-columns: 1.35fr 1fr;
  gap: 14px;
}

.signal-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.signal-row {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  align-items: center;
  gap: 10px;
  padding: 8px 0;
  border-bottom: 1px solid var(--border-subtle);
  font-size: 13px;
}

.signal-row:last-child {
  border-bottom: 0;
}

.signal-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-primary);
}

.signal-time {
  font-size: 12px;
  color: var(--text-muted);
  white-space: nowrap;
}

.ops-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}

.ops-btn {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 7px;
  min-height: 76px;
  padding: 10px 8px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  text-align: center;
  transition: border-color 0.15s ease, color 0.15s ease, background 0.15s ease;
}

.ops-btn:hover:not(:disabled) {
  border-color: var(--accent-border);
  background: var(--accent-soft);
  color: var(--accent);
}

@media (max-width: 1120px) {
  .kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .lanes-grid,
  .lower-grid {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 560px) {
  .kpi-grid {
    grid-template-columns: 1fr;
  }
  .ops-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>

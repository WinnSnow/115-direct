<script setup lang="ts">
import {
  ArrowDownToLine,
  ArrowRight,
  Check,
  ChevronDown,
  History,
  LoaderCircle,
  RefreshCw,
  Search,
  Trash2,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { ingestApi, observabilityApi } from '../../api/endpoints'
import type { CloudProjection, OrganizationRecord, TransferJob } from '../../api/types'
import MatchCorrectionModal, { type MatchModalTarget } from '../../components/MatchCorrectionModal.vue'
import PathChain from '../../components/PathChain.vue'
import StatusBadge from '../../components/StatusBadge.vue'
import { navigateTo, route } from '../../router'
import { canWrite, pushToast, refreshGlobalSummary, reportError } from '../../stores/app'
import { formatDateTime, sourceLabel } from '../../utils/format'

interface CloudCacheEntry {
  loading: boolean
  loaded: boolean
  failed?: boolean
  signature: string
  requestSeq: number
  sourcePath: string
  targetPath: string
  items: OrganizationRecord[]
  projection?: CloudProjection
}

const ACTIVE_JOB_STATUSES = new Set([
  'queued',
  'transferring',
  'received',
  'matching',
  'organizing',
  'verifying',
  'retry',
])

const WAITING_MATCH_STATUSES = new Set([
  'waiting_match',
  'needs_confirmation',
  'unrecognized',
])

let cloudRequestSeq = 0

function jobProjectionSignature(job: TransferJob): string {
  return [
    job.status || '',
    job.updated_at || '',
    job.stage_cid || '',
    job.tmdb_kind || '',
    job.tmdb_id || 0,
    job.title || '',
  ].join('|')
}

function isActiveJobStatus(status: string): boolean {
  return ACTIVE_JOB_STATUSES.has(status)
}

function isWaitingMatchStatus(status: string): boolean {
  return WAITING_MATCH_STATUSES.has(status)
}

function sourcePlaceholder(job: TransferJob): string {
  if (cloudCache[job.id]?.loading) return '读取中…'
  if (isActiveJobStatus(job.status)) return '处理中，完成后自动读取'
  if (isWaitingMatchStatus(job.status)) return '待确认 TMDB 后生成'
  return '暂无 115 源路径'
}

function targetPlaceholder(job: TransferJob): string {
  if (cloudCache[job.id]?.loading) return '读取中…'
  if (isActiveJobStatus(job.status)) return '处理中，完成后自动读取'
  if (isWaitingMatchStatus(job.status)) return '待确认 TMDB 后生成'
  return '暂无 115 目标路径'
}

const form = reactive({
  url: '',
  code: '',
  tmdbKind: '',
  tmdbId: '',
  showOptions: false,
})

const jobs = ref<TransferJob[]>([])
const loading = ref(false)
const submitting = ref(false)
const opBusy = ref('')
const search = ref('')
const statusFilter = ref<'all' | 'active' | 'waiting' | 'completed' | 'failed'>('all')
const expandedId = ref<string | null>(null)
const cloudCache = reactive<Record<string, CloudCacheEntry>>({})
const matchTarget = ref<MatchModalTarget | null>(null)
const showArchive = ref(false)
const archiveItems = ref<TransferJob[]>([])
const archiveTotal = ref(0)
const archivePage = ref(1)
const archivePageSize = 30
const archiveLoading = ref(false)
const archiveQuery = ref('')
const archiveStatus = ref('')
const archiveTotalPages = computed(() => Math.max(1, Math.ceil(archiveTotal.value / archivePageSize)))

async function loadArchive() {
  archiveLoading.value = true
  try {
    const res = await observabilityApi.transferRecords({
      q: archiveQuery.value.trim() || undefined,
      status: archiveStatus.value || undefined,
      limit: archivePageSize,
      offset: (archivePage.value - 1) * archivePageSize,
    })
    archiveItems.value = res.items || []
    archiveTotal.value = res.total || 0
  } catch (err) {
    reportError(err, '读取历史转存归档失败')
  } finally {
    archiveLoading.value = false
  }
}

function toggleArchive() {
  showArchive.value = !showArchive.value
  if (showArchive.value && !archiveItems.value.length) void loadArchive()
}
let timer = 0

const transferJobs = computed(() => jobs.value.filter(j => !['local', 'scrape'].includes(j.source)))

const filteredJobs = computed(() => {
  const q = search.value.trim().toLowerCase()
  return transferJobs.value.filter(job => {
    if (statusFilter.value === 'active' && !['queued', 'transferring', 'received', 'matching', 'organizing', 'verifying', 'retry'].includes(job.status)) return false
    if (statusFilter.value === 'waiting' && !['waiting_match', 'needs_confirmation', 'unrecognized'].includes(job.status)) return false
    if (statusFilter.value === 'completed' && !['completed', 'cleaned', 'success'].includes(job.status)) return false
    if (statusFilter.value === 'failed' && job.status !== 'failed') return false
    if (!q) return true
    return `${job.title || ''} ${job.id} ${job.source} ${job.share_url || ''}`.toLowerCase().includes(q)
  })
})

function filterCount(key: typeof statusFilter.value) {
  return transferJobs.value.filter(job => {
    if (key === 'active') return ['queued', 'transferring', 'received', 'matching', 'organizing', 'verifying', 'retry'].includes(job.status)
    if (key === 'waiting') return ['waiting_match', 'needs_confirmation', 'unrecognized'].includes(job.status)
    if (key === 'completed') return ['completed', 'cleaned', 'success'].includes(job.status)
    if (key === 'failed') return job.status === 'failed'
    return true
  }).length
}

async function loadJobs(refreshExpanded = false) {
  loading.value = true
  try {
    const res = await ingestApi.listJobs()
    const nextJobs = res.items || []
    const nextById = new Map(nextJobs.map(job => [job.id, job]))
    for (const id of Object.keys(cloudCache)) {
      const next = nextById.get(id)
      if (!next || cloudCache[id].signature !== jobProjectionSignature(next)) {
        delete cloudCache[id]
      }
    }
    jobs.value = nextJobs
    openJobFromRoute()
    if (expandedId.value) {
      const expanded = nextById.get(expandedId.value)
      if (expanded && !isActiveJobStatus(expanded.status) && !isWaitingMatchStatus(expanded.status)) {
        const cur = cloudCache[expanded.id]
        const sig = jobProjectionSignature(expanded)
        if (refreshExpanded || !cur || cur.signature !== sig) {
          void loadCloudProjection(expanded, refreshExpanded)
        }
      }
    }
    void refreshGlobalSummary()
  } catch (err) {
    reportError(err, '读取转存列表失败')
  } finally {
    loading.value = false
  }
}

async function loadCloudProjection(job: TransferJob, force = false) {
  const sig = jobProjectionSignature(job)
  if (!force && (isActiveJobStatus(job.status) || isWaitingMatchStatus(job.status))) {
    return
  }
  const cur = cloudCache[job.id]
  if (!force && cur && cur.signature === sig) {
    if (cur.loading || (cur.loaded && !cur.failed)) return
  }
  const seq = ++cloudRequestSeq
  cloudCache[job.id] = {
    loading: true,
    loaded: false,
    failed: false,
    signature: sig,
    requestSeq: seq,
    sourcePath: cur?.sourcePath || '',
    targetPath: cur?.targetPath || '',
    items: cur?.items || [],
    projection: cur?.projection,
  }
  try {
    const res = await ingestApi.jobPreview(job.id)
    if (cloudCache[job.id]?.requestSeq !== seq) return
    const items = res.items || []
    cloudCache[job.id] = {
      loading: false,
      loaded: true,
      failed: false,
      signature: sig,
      requestSeq: seq,
      sourcePath: items.find(i => i.cloud_source_path)?.cloud_source_path || '',
      targetPath: items.find(i => i.cloud_target_path)?.cloud_target_path || '',
      items,
      projection: res.projection,
    }
  } catch {
    if (cloudCache[job.id]?.requestSeq !== seq) return
    cloudCache[job.id] = {
      loading: false,
      loaded: true,
      failed: true,
      signature: sig,
      requestSeq: seq,
      sourcePath: '',
      targetPath: '',
      items: [],
      projection: {
        record_count: 0,
        source_count: 0,
        target_count: 0,
        source_ready: false,
        target_ready: false,
        source_reason: '读取 115 路径投影失败，请点击重新读取路径',
        retryable: true,
      },
    }
  }
}

function toggleExpand(job: TransferJob) {
  if (expandedId.value === job.id) {
    expandedId.value = null
    return
  }
  expandedId.value = job.id
  void loadCloudProjection(job, false)
}

function onMatchDone() {
  if (matchTarget.value?.jobId) {
    delete cloudCache[matchTarget.value.jobId]
  }
  void loadJobs(true)
}

async function submitShare() {
  if (!form.url.trim()) {
    pushToast('请粘贴 115 分享链接', 'warn')
    return
  }
  submitting.value = true
  try {
    const payload: { url: string; code?: string; tmdb_kind?: string; tmdb_id?: number } = { url: form.url.trim() }
    if (form.code.trim()) payload.code = form.code.trim()
    if (form.tmdbKind && Number(form.tmdbId) > 0) {
      payload.tmdb_kind = form.tmdbKind
      payload.tmdb_id = Number(form.tmdbId)
    }
    const job = await ingestApi.createJob(payload)
    form.url = ''
    form.code = ''
    form.tmdbId = ''
    pushToast(job.duplicate ? '分享已保存，复用已有任务' : '分享任务已加入转存队列', 'ok')
    await loadJobs()
  } catch (err) {
    reportError(err, '提交转存失败')
  } finally {
    submitting.value = false
  }
}

async function runReceivedOrganize(full: boolean) {
  if (opBusy.value) return
  opBusy.value = full ? 'full' : 'inc'
  try {
    const res = await ingestApi.organizeReceived(full)
    pushToast(
      `${full ? '全量' : '增量'}整理接收目录完成：新排队 ${res.queued || 0}，重排 ${res.requeued || 0}，跳过 ${res.skipped || 0}`,
      'ok',
    )
    await loadJobs()
  } catch (err) {
    reportError(err, '整理接收目录失败')
  } finally {
    opBusy.value = ''
  }
}

async function runCleanupReceived() {
  if (opBusy.value) return
  opBusy.value = 'cleanup'
  try {
    const res = await ingestApi.cleanupReceived()
    if (!res.enabled) {
      pushToast('接收目录自动清理当前处于关闭状态，请先在“整理策略”中开启', 'warn')
    } else {
      pushToast(`到期接收目录清理完成：已清理 ${res.removed || 0} 个，跳过 ${res.skipped || 0} 个`, 'ok')
    }
  } catch (err) {
    reportError(err, '清理接收目录失败')
  } finally {
    opBusy.value = ''
  }
}

async function retryJob(job: TransferJob) {
  try {
    await ingestApi.retryJob(job.id)
    delete cloudCache[job.id]
    pushToast('已提交重新识别 / 重新整理', 'ok')
    await loadJobs()
  } catch (err) {
    reportError(err, '重试任务失败')
  }
}

function openConfirmOrCorrect(job: TransferJob, correction: boolean) {
  matchTarget.value = {
    mode: correction ? 'correction' : 'confirm-job',
    title: job.title || job.id,
    jobId: job.id,
    initialKind: job.tmdb_kind === 'tv' ? 'tv' : 'movie',
    initialTmdbId: job.tmdb_id || 0,
  }
}

function projectionHint(job: TransferJob): string {
  if (['waiting_match', 'needs_confirmation', 'unrecognized'].includes(job.status)) {
    return '任务尚未确认 TMDB 条目，确认后自动生成 115 分类路径。'
  }
  if (['queued', 'transferring', 'received', 'matching', 'organizing', 'verifying', 'retry'].includes(job.status)) {
    return '任务正在处理中，完成后即可查看完整云端路径投影。'
  }
  if (job.status === 'failed') {
    return `任务失败：${job.error || '请查看日志详情'}`
  }
  const cache = cloudCache[job.id]
  if (!cache || cache.loading) return '正在读取 115 路径投影…'
  const p = cache.projection
  if (!p) return '暂无路径投影信息。'
  if (p.source_ready && p.target_ready) return `已关联 ${p.record_count} 条 115 云端归档记录。`
  return [p.source_reason, p.target_reason].filter(Boolean).join('；') || '部分 115 路径暂未就绪。'
}

let lastOpenedRouteJob = ''

function openJobFromRoute() {
  const targetId = route.query?.job
  if (!targetId || targetId === lastOpenedRouteJob) return
  const found = jobs.value.find(j => j.id === targetId)
  if (!found) return
  lastOpenedRouteJob = targetId
  expandedId.value = found.id
  openConfirmOrCorrect(found, ['completed', 'cleaned', 'success'].includes(found.status))
}

watch(
  () => route.query?.job,
  val => {
    if (!val) {
      lastOpenedRouteJob = ''
      return
    }
    openJobFromRoute()
  },
)

onMounted(() => {
  void loadJobs()
  timer = window.setInterval(() => {
    if (!document.hidden) void loadJobs()
  }, 10_000)
})

onBeforeUnmount(() => window.clearInterval(timer))
</script>

<template>
  <div class="page-stack">
    <!-- Submit & Received Maintenance -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">投递 115 分享链接</h2>
          <p class="card-desc">自动建立独立接收目录、到账确认、TMDB 识别归档与本地 STRM 刮削。</p>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-sm" :disabled="!canWrite || Boolean(opBusy)" @click="runReceivedOrganize(false)">
            <RefreshCw :size="13" :class="{ spin: opBusy === 'inc' }" /> 增量整理接收目录
          </button>
          <button type="button" class="btn btn-sm" :disabled="!canWrite || Boolean(opBusy)" @click="runReceivedOrganize(true)">
            <RefreshCw :size="13" :class="{ spin: opBusy === 'full' }" /> 全量整理接收目录
          </button>
          <button type="button" class="btn btn-sm" :disabled="!canWrite || Boolean(opBusy)" @click="runCleanupReceived">
            <Trash2 :size="13" /> 清理到期接收目录
          </button>
        </div>
      </div>

      <form class="submit-stack" @submit.prevent="submitShare">
        <div class="input-group">
          <input
            v-model="form.url"
            class="input"
            aria-label="分享链接"
            :disabled="!canWrite"
            placeholder="https://115.com/s/SHARE_CODE?password=xxxx"
          />
          <button type="button" class="btn" @click="form.showOptions = !form.showOptions">
            {{ form.showOptions ? '收起附加参数' : '提取码 / TMDB' }}
          </button>
          <button type="submit" class="btn btn-primary" :disabled="!canWrite || submitting">
            <LoaderCircle v-if="submitting" :size="14" class="spin" />
            <ArrowDownToLine v-else :size="14" />
            提交任务
          </button>
        </div>

        <div v-if="form.showOptions" class="form-grid form-grid-3">
          <label class="field">
            <span class="field-label">提取码（链接已含时可留空）</span>
            <input v-model="form.code" class="input mono" placeholder="如 abcd" />
          </label>
          <label class="field">
            <span class="field-label">显式媒体类型</span>
            <select v-model="form.tmdbKind" class="select">
              <option value="">自动识别</option>
              <option value="movie">电影</option>
              <option value="tv">电视剧</option>
            </select>
          </label>
          <label class="field">
            <span class="field-label">显式 TMDB ID</span>
            <input v-model="form.tmdbId" class="input mono" inputmode="numeric" placeholder="如 1399" />
          </label>
        </div>
      </form>
    </section>

    <!-- Toolbar -->
    <div class="toolbar">
      <div class="pill-row">
        <button
          v-for="tab in ([
            { k: 'all', l: '全部' },
            { k: 'active', l: '进行中' },
            { k: 'waiting', l: '待确认' },
            { k: 'completed', l: '已完成' },
            { k: 'failed', l: '失败' },
          ] as const)"
          :key="tab.k"
          type="button"
          class="pill"
          :class="{ active: statusFilter === tab.k }"
          @click="statusFilter = tab.k"
        >
          {{ tab.l }} <span class="num">{{ filterCount(tab.k) }}</span>
        </button>
      </div>
      <div class="page-actions">
        <label class="search-box">
          <Search :size="14" />
          <input v-model="search" class="input" placeholder="搜索片名 / 任务 ID / 链接…" />
        </label>
        <button type="button" class="btn btn-sm" :class="{ 'btn-primary': showArchive }" @click="toggleArchive">
          <History :size="13" /> {{ showArchive ? '返回实时队列' : '分页历史归档' }}
        </button>
        <button type="button" class="btn btn-sm" :disabled="loading" @click="showArchive ? loadArchive() : loadJobs(true)">
          <RefreshCw :size="13" :class="{ spin: loading || archiveLoading }" /> 刷新
        </button>
      </div>
    </div>

    <!-- Optional Full Paginated Transfer Archive (merged from old Observability -> 转存台账) -->
    <template v-if="showArchive">
      <section class="card card-compact">
        <div class="toolbar">
          <div class="page-actions" style="flex: 1">
            <label class="search-box" style="max-width: 320px">
              <Search :size="14" />
              <input v-model="archiveQuery" class="input" placeholder="服务端检索历史片名 / ID / 链接…" @keyup.enter="archivePage = 1; loadArchive()" />
            </label>
            <select v-model="archiveStatus" class="select" style="width: 140px" @change="archivePage = 1; loadArchive()">
              <option value="">全部状态</option>
              <option value="completed">已完成</option>
              <option value="waiting_match">待匹配</option>
              <option value="failed">失败</option>
              <option value="cleaned">已清理</option>
            </select>
            <button type="button" class="btn btn-primary btn-sm" :disabled="archiveLoading" @click="archivePage = 1; loadArchive()">
              查询归档
            </button>
          </div>
          <span class="chip num">共 {{ archiveTotal }} 条</span>
        </div>

        <div class="table-wrap" style="margin-top: 10px">
          <table class="data-table">
            <thead>
              <tr>
                <th>任务标题 / ID</th>
                <th>来源</th>
                <th>TMDB</th>
                <th>状态</th>
                <th>更新时间</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="item in archiveItems" :key="item.id">
                <td>
                  <strong>{{ item.title || item.share_url || item.id }}</strong>
                  <div class="field-help mono">{{ item.id }}</div>
                </td>
                <td><span class="chip">{{ sourceLabel(item.source) }}</span></td>
                <td class="mono">{{ item.tmdb_id ? `${item.tmdb_kind}:${item.tmdb_id}` : '-' }}</td>
                <td><StatusBadge :status="item.status" /></td>
                <td class="num">{{ formatDateTime(item.updated_at || item.created_at) }}</td>
              </tr>
            </tbody>
          </table>
          <div v-if="!archiveItems.length && !archiveLoading" class="empty-state"><strong>暂无历史转存记录</strong></div>
        </div>

        <div v-if="archiveTotal > archivePageSize" class="pagination" style="margin-top: 10px">
          <span class="num">第 {{ archivePage }} / {{ archiveTotalPages }} 页</span>
          <div class="pagination-controls">
            <button type="button" class="btn btn-sm" :disabled="archivePage <= 1" @click="archivePage--; loadArchive()">上一页</button>
            <button type="button" class="btn btn-sm" :disabled="archivePage >= archiveTotalPages" @click="archivePage++; loadArchive()">下一页</button>
          </div>
        </div>
      </section>
    </template>

    <!-- Transfer Job List -->
    <div v-else class="job-list">
      <article v-for="job in filteredJobs" :key="job.id" class="card card-compact job-card" :class="{ expanded: expandedId === job.id }">
        <div class="job-row" @click="toggleExpand(job)">
          <div class="job-main">
            <div class="job-title-line">
              <strong>{{ job.title || '等待识别媒体' }}</strong>
              <span class="chip">{{ sourceLabel(job.source) }}</span>
              <span v-if="job.tmdb_kind" class="chip accent">
                {{ job.tmdb_kind === 'tv' ? '电视剧' : '电影' }}
                <template v-if="job.tmdb_id">#{{ job.tmdb_id }}</template>
              </span>
              <span v-if="job.duplicate || job.share_update" class="badge warn">
                {{ job.share_update ? '更新补充' : '重复分享' }}
              </span>
            </div>
            <div class="job-meta">
              <span class="mono">{{ job.id }}</span>
              <span>创建：{{ formatDateTime(job.created_at) }}</span>
              <span v-if="job.error" style="color: var(--status-danger)">{{ job.error }}</span>
            </div>
          </div>

          <div class="job-right" @click.stop>
            <StatusBadge :status="job.status" />
            <button
              v-if="['waiting_match', 'needs_confirmation', 'unrecognized'].includes(job.status)"
              type="button"
              class="btn btn-primary btn-sm"
              :disabled="!canWrite"
              @click="openConfirmOrCorrect(job, false)"
            >
              <Check :size="13" /> 核对与处理
            </button>
            <button
              v-if="['waiting_match', 'needs_confirmation', 'unrecognized', 'failed'].includes(job.status)"
              type="button"
              class="btn btn-sm"
              :disabled="!canWrite"
              @click="retryJob(job)"
            >
              <RefreshCw :size="13" /> 重试
            </button>
            <button type="button" class="btn btn-ghost btn-icon" :aria-label="expandedId === job.id ? '收起' : '展开'" @click="toggleExpand(job)">
              <ChevronDown :size="16" :style="{ transform: expandedId === job.id ? 'rotate(180deg)' : undefined, transition: 'transform 0.15s' }" />
            </button>
          </div>
        </div>

        <div v-if="expandedId === job.id" class="job-detail">
          <div class="pipeline-bar">
            <div class="pipe-node">
              <span class="field-label">115 接收源</span>
              <PathChain
                :value="cloudCache[job.id]?.sourcePath"
                :placeholder="sourcePlaceholder(job)"
                copyable
              />
            </div>
            <ArrowRight :size="16" style="color: var(--accent); flex-shrink: 0" />
            <div class="pipe-node">
              <span class="field-label">115 分类归档库</span>
              <PathChain
                :value="cloudCache[job.id]?.targetPath"
                :placeholder="targetPlaceholder(job)"
                copyable
              />
            </div>
          </div>

          <p class="field-help">{{ projectionHint(job) }}</p>

          <div class="page-actions">
            <button type="button" class="btn btn-sm" @click="loadCloudProjection(job, true)">
              <RefreshCw :size="13" :class="{ spin: cloudCache[job.id]?.loading }" /> 重新读取 115 路径
            </button>
            <button
              type="button"
              class="btn btn-sm"
              :disabled="!canWrite"
              @click="openConfirmOrCorrect(job, ['completed', 'cleaned', 'success'].includes(job.status))"
            >
              <Search :size="13" /> {{ ['completed', 'cleaned', 'success'].includes(job.status) ? '纠错匹配' : '人工选择 TMDB' }}
            </button>
            <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="retryJob(job)">
              <RefreshCw :size="13" /> 重新整理
            </button>
            <button type="button" class="btn btn-ghost btn-sm" @click="navigateTo('observability', 'logs', { q: job.id })">
              查看关联日志
            </button>
          </div>
        </div>
      </article>

      <div v-if="!filteredJobs.length" class="card empty-state">
        <strong>暂无匹配的转存任务</strong>
        <span>在上方粘贴 115 分享链接即可开始自动转存与归档。</span>
      </div>
    </div>

    <MatchCorrectionModal :target="matchTarget" @close="matchTarget = null" @done="onMatchDone" />
  </div>
</template>

<style scoped>
.submit-stack {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.job-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.job-card.expanded {
  border-color: var(--accent-border);
}

.job-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  cursor: pointer;
  flex-wrap: wrap;
}

.job-main {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
  flex: 1;
}

.job-title-line {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
}

.job-title-line strong {
  font-size: 14px;
  color: var(--text-primary);
  overflow-wrap: anywhere;
}

.job-meta {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  font-size: 12px;
  color: var(--text-muted);
}

.job-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.job-detail {
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px dashed var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.pipeline-bar {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.pipe-node {
  flex: 1;
  min-width: 220px;
  display: flex;
  flex-direction: column;
  gap: 5px;
}
</style>

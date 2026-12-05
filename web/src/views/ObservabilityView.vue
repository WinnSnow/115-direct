<script setup lang="ts">
import {
  Activity,
  Clock,
  Database,
  Download,
  Eye,
  FileText,
  History,
  Play,
  Radio,
  RefreshCw,
  Search,
  Terminal,
  Trash2,
  X,
} from 'lucide-vue-next'
import { computed, onMounted, ref, watch } from 'vue'
import { observabilityApi, playbackApi, schedulerApi } from '../api/endpoints'
import type { AuditLog, PlaybackEvent, RecognitionCacheEntry, RecognitionSettings, ScheduledJob, TransferJob } from '../api/types'
import StatusBadge from '../components/StatusBadge.vue'
import { navigateTo, route, type ObservabilityTab } from '../router'
import { appStore, canWrite, isAdmin, pushToast, reportError } from '../stores/app'
import { formatBytes, formatDateTime, sourceLabel } from '../utils/format'
import { formatClientLabel, formatPlaybackDetail, playbackEventMeta } from '../utils/playback'

const activeTab = computed<ObservabilityTab>(() => {
  if (route.sub === 'playback' || route.sub === 'transfers' || route.sub === 'cache' || route.sub === 'scheduler') return route.sub
  return 'logs'
})

// Tab 1: Logs
const logQuery = ref(route.query.q || '')
const logLevel = ref('')
const logCategory = ref(route.query.category || '')
const logPage = ref(1)
const logPageSize = 50
const logs = ref<AuditLog[]>([])
const logsTotal = ref(0)
const logsLoading = ref(false)
const logTotalPages = computed(() => Math.max(1, Math.ceil(logsTotal.value / logPageSize)))

// Tab 2: Playback Events
const events = ref<PlaybackEvent[]>([])
const eventMediaId = ref('')
const eventsLoading = ref(false)
const hideProgressEvents = ref(true)
const visibleEvents = computed(() =>
  hideProgressEvents.value ? events.value.filter(ev => ev.mode !== 'client_progress') : events.value,
)

// Tab 3: Transfer History
const transferQuery = ref('')
const transferStatus = ref('')
const transferPage = ref(1)
const transferPageSize = 25
const transfers = ref<TransferJob[]>([])
const transfersTotal = ref(0)
const transfersLoading = ref(false)
const transferDetail = ref<TransferJob | null>(null)
const transferTotalPages = computed(() => Math.max(1, Math.ceil(transfersTotal.value / transferPageSize)))

// Tab 4: Recognition Cache
const cacheQuery = ref('')
const cachePage = ref(1)
const cachePageSize = 25
const cacheItems = ref<RecognitionCacheEntry[]>([])
const cacheTotal = ref(0)
const cacheConfig = ref<RecognitionSettings | null>(null)
const cacheLoading = ref(false)
const clearCacheDialog = ref(false)
const cacheTotalPages = computed(() => Math.max(1, Math.ceil(cacheTotal.value / cachePageSize)))
const cacheTotalHits = computed(() => cacheItems.value.reduce((acc, item) => acc + (item.hits || 0), 0))

async function loadLogs() {
  logsLoading.value = true
  try {
    const res = await observabilityApi.logs({
      q: logQuery.value.trim() || undefined,
      level: logLevel.value || undefined,
      category: logCategory.value || undefined,
      limit: logPageSize,
      offset: (logPage.value - 1) * logPageSize,
    })
    logs.value = res.items || []
    logsTotal.value = res.total || 0
  } catch (err) {
    reportError(err, '读取运行日志失败')
  } finally {
    logsLoading.value = false
  }
}

async function loadEvents() {
  eventsLoading.value = true
  try {
    const res = await playbackApi.events(eventMediaId.value.trim())
    events.value = res.items || []
  } catch (err) {
    reportError(err, '读取播放事件失败')
  } finally {
    eventsLoading.value = false
  }
}

async function loadTransfers() {
  transfersLoading.value = true
  try {
    const res = await observabilityApi.transferRecords({
      q: transferQuery.value.trim() || undefined,
      status: transferStatus.value || undefined,
      limit: transferPageSize,
      offset: (transferPage.value - 1) * transferPageSize,
    })
    transfers.value = res.items || []
    transfersTotal.value = res.total || 0
  } catch (err) {
    reportError(err, '读取转存台账失败')
  } finally {
    transfersLoading.value = false
  }
}

async function loadCache() {
  cacheLoading.value = true
  try {
    const res = await observabilityApi.cacheEntries({
      q: cacheQuery.value.trim() || undefined,
      limit: cachePageSize,
      offset: (cachePage.value - 1) * cachePageSize,
    })
    cacheItems.value = res.items || []
    cacheTotal.value = res.total || 0
    if (res.config) cacheConfig.value = res.config
  } catch (err) {
    reportError(err, '读取识别缓存失败')
  } finally {
    cacheLoading.value = false
  }
}

async function deleteCacheEntry(entry: RecognitionCacheEntry) {
  try {
    await observabilityApi.deleteCache(entry.key)
    pushToast(`已删除缓存条目：${entry.label}`, 'ok')
    await loadCache()
  } catch (err) {
    reportError(err, '删除缓存失败')
  }
}

async function confirmClearAllCache() {
  try {
    await observabilityApi.deleteCache('all', true)
    clearCacheDialog.value = false
    pushToast('识别缓存已全部清空', 'ok')
    await loadCache()
  } catch (err) {
    reportError(err, '清空缓存失败')
  }
}

function exportLogsCSV() {
  const url = observabilityApi.logsExportURL({
    q: logQuery.value.trim() || undefined,
    level: logLevel.value || undefined,
    category: logCategory.value || undefined,
  })
  window.open(url, '_blank', 'noopener')
}

function switchTab(tab: ObservabilityTab) {
  navigateTo('observability', tab)
}

// Tab 5: Unified Background Scheduler
const schedJobs = ref<ScheduledJob[]>([])
const schedLoading = ref(false)
const schedBusyId = ref('')
const schedIntervals = ref<Record<string, number>>({})

function schedCategoryLabel(cat: string): string {
  const map: Record<string, string> = { sync: '同步', subscription: '追更', health: '体检', organize: '整理' }
  return map[cat] || cat
}

function schedStatusMeta(job: ScheduledJob): { status: string; label: string } {
  if (job.running) return { status: 'running', label: '运行中' }
  if (!job.enabled) return { status: 'neutral', label: '已暂停' }
  if (job.last_status === 'error') return { status: 'failed', label: '上次异常' }
  if (job.last_status === 'ok') return { status: 'completed', label: '运行正常' }
  return { status: 'info', label: '等待调度' }
}

async function loadScheduler() {
  schedLoading.value = true
  try {
    const res = await schedulerApi.list()
    schedJobs.value = res.items || []
    const next: Record<string, number> = {}
    for (const j of schedJobs.value) next[j.id] = j.interval_minutes
    schedIntervals.value = next
  } catch (err) {
    reportError(err, '读取定时调度列表失败')
  } finally {
    schedLoading.value = false
  }
}

async function toggleScheduledJob(job: ScheduledJob) {
  if (!isAdmin.value) return
  schedBusyId.value = job.id
  try {
    const res = await schedulerApi.update(job.id, { enabled: !job.enabled })
    Object.assign(job, res.item)
    pushToast(`${job.name} 已${job.enabled ? '启用' : '暂停'}`, 'ok')
  } catch (err) {
    reportError(err, '切换定时任务失败')
  } finally {
    schedBusyId.value = ''
  }
}

async function saveScheduledInterval(job: ScheduledJob) {
  if (!isAdmin.value) return
  const minutes = Number(schedIntervals.value[job.id]) || job.interval_minutes
  schedBusyId.value = job.id
  try {
    const res = await schedulerApi.update(job.id, { interval_minutes: minutes })
    Object.assign(job, res.item)
    schedIntervals.value[job.id] = res.item.interval_minutes
    pushToast(`${job.name} 调度间隔已更新为每 ${res.item.interval_minutes} 分钟`, 'ok')
  } catch (err) {
    reportError(err, '更新调度间隔失败')
  } finally {
    schedBusyId.value = ''
  }
}

async function triggerScheduledJob(job: ScheduledJob) {
  schedBusyId.value = job.id
  try {
    const res = await schedulerApi.run(job.id)
    Object.assign(job, res.item)
    pushToast(`已触发「${job.name}」立即执行`, 'ok')
    window.setTimeout(() => {
      if (activeTab.value === 'scheduler') void loadScheduler()
    }, 2500)
  } catch (err) {
    reportError(err, '手动触发定时任务失败')
  } finally {
    schedBusyId.value = ''
  }
}

function loadActive() {
  if (activeTab.value === 'logs') void loadLogs()
  else if (activeTab.value === 'playback') void loadEvents()
  else if (activeTab.value === 'transfers') void loadTransfers()
  else if (activeTab.value === 'scheduler') void loadScheduler()
  else void loadCache()
}

watch(activeTab, loadActive)
onMounted(loadActive)
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div class="page-header-copy">
        <span class="page-kicker">OBSERVABILITY & ARCHIVE</span>
        <h1 class="page-title">观测与记录中心</h1>
        <p class="page-subtitle">日志全文检索与导出、播放网关实时事件流、历史转存台账与 TMDB 识别缓存管理。</p>
      </div>
      <div class="tab-bar" role="tablist">
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'logs' }" @click="switchTab('logs')">
          <FileText :size="14" /> 运行日志
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'playback' }" @click="switchTab('playback')">
          <Radio :size="14" /> 播放事件
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'transfers' }" @click="switchTab('transfers')">
          <History :size="14" /> 转存台账
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'cache' }" @click="switchTab('cache')">
          <Database :size="14" /> 识别缓存
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'scheduler' }" @click="switchTab('scheduler')">
          <Clock :size="14" /> 定时调度
        </button>
      </div>
    </div>

    <!-- Tab 1: Logs -->
    <template v-if="activeTab === 'logs'">
      <section class="card card-compact">
        <div class="log-filter-grid">
          <label class="search-box" style="max-width: none">
            <Search :size="14" />
            <input v-model="logQuery" class="input" placeholder="全文检索日志消息…" @keyup.enter="logPage = 1; loadLogs()" />
          </label>
          <select v-model="logLevel" class="select" @change="logPage = 1; loadLogs()">
            <option value="">全部级别</option>
            <option value="error">Error</option>
            <option value="warning">Warning</option>
            <option value="info">Info</option>
            <option value="debug">Debug</option>
          </select>
          <select v-model="logCategory" class="select" @change="logPage = 1; loadLogs()">
            <option value="">全部分类</option>
            <option value="transfer">transfer</option>
            <option value="receive">receive</option>
            <option value="organize">organize</option>
            <option value="recognition">recognition</option>
            <option value="sync">sync</option>
            <option value="upload">upload</option>
            <option value="file">file</option>
            <option value="jellyfin">jellyfin</option>
            <option value="wecom">wecom</option>
            <option value="cms">cms</option>
            <option value="auth">auth</option>
            <option value="settings">settings</option>
            <option value="runtime">runtime</option>
          </select>
          <div class="page-actions">
            <button type="button" class="btn btn-primary btn-sm" :disabled="logsLoading" @click="logPage = 1; loadLogs()">
              <Search :size="13" /> 查询
            </button>
            <button type="button" class="btn btn-sm" @click="exportLogsCSV">
              <Download :size="13" /> 导出 CSV
            </button>
            <button type="button" class="btn btn-sm" @click="appStore.liveLogOpen = true">
              <Terminal :size="13" /> 实时窗
            </button>
          </div>
        </div>
      </section>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th style="width: 155px">时间</th>
              <th style="width: 90px">级别</th>
              <th style="width: 110px">分类</th>
              <th>消息内容</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in logs" :key="item.id">
              <td class="mono num">{{ formatDateTime(item.created_at) }}</td>
              <td><StatusBadge :status="item.level || 'info'" :label="(item.level || 'info').toUpperCase()" /></td>
              <td><span class="chip">{{ item.category }}</span></td>
              <td style="overflow-wrap: anywhere">{{ item.message }}</td>
            </tr>
          </tbody>
        </table>
        <div v-if="!logs.length && !logsLoading" class="empty-state"><strong>暂无符合条件的日志</strong></div>
      </div>

      <div v-if="logsTotal > logPageSize" class="pagination">
        <span class="num">共 {{ logsTotal }} 条 · 第 {{ logPage }} / {{ logTotalPages }} 页</span>
        <div class="pagination-controls">
          <button type="button" class="btn btn-sm" :disabled="logPage <= 1" @click="logPage--; loadLogs()">上一页</button>
          <button type="button" class="btn btn-sm" :disabled="logPage >= logTotalPages" @click="logPage++; loadLogs()">下一页</button>
        </div>
      </div>
    </template>

    <!-- Tab 2: Playback Events -->
    <template v-else-if="activeTab === 'playback'">
      <section class="card card-compact">
        <div class="toolbar">
          <div class="input-group" style="max-width: 420px; width: 100%">
            <input v-model="eventMediaId" class="input mono" placeholder="按 media_id 精确过滤（留空查看全部最近 200 条）" @keyup.enter="loadEvents" />
            <button type="button" class="btn btn-primary btn-sm" :disabled="eventsLoading" @click="loadEvents">
              <Search :size="13" /> 筛选
            </button>
          </div>
          <div class="page-actions">
            <label style="display: inline-flex; align-items: center; gap: 6px; font-size: 12.5px; cursor: pointer">
              <input v-model="hideProgressEvents" type="checkbox" />
              仅看关键节点（隐藏进度心跳）
            </label>
            <button type="button" class="btn btn-sm" :disabled="eventsLoading" @click="loadEvents">
              <RefreshCw :size="13" :class="{ spin: eventsLoading }" /> 刷新
            </button>
          </div>
        </div>
      </section>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>时间（最新在上）</th>
              <th>影片 / 媒体 ID</th>
              <th>客户端</th>
              <th>事件类型</th>
              <th>CDN 节点 / 播放详情</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(ev, idx) in visibleEvents" :key="idx">
              <td class="mono num">{{ formatDateTime(ev.time || ev.created_at || ev.timestamp) }}</td>
              <td>
                <div style="display: flex; flex-direction: column; gap: 2px">
                  <strong style="font-size: 12.5px">{{ ev.media_name || ev.media_id || '-' }}</strong>
                  <button
                    v-if="ev.media_id"
                    type="button"
                    class="btn btn-ghost btn-sm mono"
                    style="padding: 0; height: auto; justify-content: flex-start; font-size: 11px; color: var(--text-muted)"
                    @click="eventMediaId = ev.media_id; loadEvents()"
                  >
                    {{ ev.media_id }}
                  </button>
                </div>
              </td>
              <td><span class="chip">{{ formatClientLabel(ev.client) }}</span></td>
              <td>
                <StatusBadge
                  :status="playbackEventMeta(ev).status"
                  :label="playbackEventMeta(ev).label"
                />
              </td>
              <td style="overflow-wrap: anywhere; font-size: 12px" class="mono">
                <span v-if="ev.error" style="color: var(--status-danger)">{{ ev.error }}</span>
                <span v-else>{{ formatPlaybackDetail(ev) }}</span>
              </td>
            </tr>
          </tbody>
        </table>
        <div v-if="!visibleEvents.length && !eventsLoading" class="empty-state">
          <Activity :size="22" />
          <strong>暂无播放网关事件</strong>
          <span>当 Jellyfin 客户端通过 9096 播放网关播放 115 媒体时，此处会实时记录 302 取链与状态上报。</span>
        </div>
      </div>
    </template>

    <!-- Tab 3: Transfer History -->
    <template v-else-if="activeTab === 'transfers'">
      <section class="card card-compact">
        <div class="toolbar">
          <div class="page-actions" style="flex: 1">
            <label class="search-box">
              <Search :size="14" />
              <input v-model="transferQuery" class="input" placeholder="搜索片名 / 任务 ID / 分享链接…" @keyup.enter="transferPage = 1; loadTransfers()" />
            </label>
            <select v-model="transferStatus" class="select" style="width: 150px" @change="transferPage = 1; loadTransfers()">
              <option value="">全部状态</option>
              <option value="completed">已完成</option>
              <option value="waiting_match">待确认</option>
              <option value="failed">失败</option>
              <option value="queued">排队中</option>
            </select>
            <button type="button" class="btn btn-primary btn-sm" @click="transferPage = 1; loadTransfers()">查询</button>
          </div>
          <button type="button" class="btn btn-sm" :disabled="transfersLoading" @click="loadTransfers">
            <RefreshCw :size="13" :class="{ spin: transfersLoading }" /> 刷新
          </button>
        </div>
      </section>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>媒体标题</th>
              <th>来源</th>
              <th>TMDB</th>
              <th>状态</th>
              <th>创建时间</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="job in transfers" :key="job.id">
              <td>
                <strong>{{ job.title || job.id }}</strong>
                <div class="field-help mono">{{ job.id }}</div>
              </td>
              <td><span class="chip">{{ sourceLabel(job.source) }}</span></td>
              <td class="mono">
                <template v-if="job.tmdb_id">{{ job.tmdb_kind === 'tv' ? 'TV' : 'Movie' }} #{{ job.tmdb_id }}</template>
                <template v-else>-</template>
              </td>
              <td><StatusBadge :status="job.status" /></td>
              <td class="num">{{ formatDateTime(job.created_at) }}</td>
              <td>
                <button type="button" class="btn btn-ghost btn-sm" @click="transferDetail = job">
                  <Eye :size="13" /> 查看记录详情
                </button>
              </td>
            </tr>
          </tbody>
        </table>
        <div v-if="!transfers.length && !transfersLoading" class="empty-state"><strong>暂无历史转存记录</strong></div>
      </div>

      <div v-if="transfersTotal > transferPageSize" class="pagination">
        <span class="num">共 {{ transfersTotal }} 条 · 第 {{ transferPage }} / {{ transferTotalPages }} 页</span>
        <div class="pagination-controls">
          <button type="button" class="btn btn-sm" :disabled="transferPage <= 1" @click="transferPage--; loadTransfers()">上一页</button>
          <button type="button" class="btn btn-sm" :disabled="transferPage >= transferTotalPages" @click="transferPage++; loadTransfers()">下一页</button>
        </div>
      </div>

      <!-- Transfer Detail Modal -->
      <div v-if="transferDetail" class="modal-backdrop" @click.self="transferDetail = null">
        <div class="modal-panel" role="dialog" aria-modal="true" aria-label="记录详情">
          <div class="modal-header">
            <div>
              <span class="page-kicker">TRANSFER ARCHIVE</span>
              <h2 class="card-title">{{ transferDetail.title || transferDetail.id }}</h2>
            </div>
            <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭记录弹窗" @click="transferDetail = null">
              <X :size="16" />
            </button>
          </div>
          <div class="modal-body">
            <dl class="detail-kv">
              <div><dt>任务 ID</dt><dd class="mono">{{ transferDetail.id }}</dd></div>
              <div><dt>状态</dt><dd><StatusBadge :status="transferDetail.status" /></dd></div>
              <div><dt>来源</dt><dd>{{ sourceLabel(transferDetail.source) }}</dd></div>
              <div><dt>分享链接</dt><dd class="mono">{{ transferDetail.share_url || '-' }}</dd></div>
              <div><dt>115 暂存目录 CID</dt><dd class="mono">{{ transferDetail.stage_cid || '-' }}</dd></div>
              <div><dt>TMDB 绑定</dt><dd class="mono">{{ transferDetail.tmdb_id ? `${transferDetail.tmdb_kind} #${transferDetail.tmdb_id}` : '-' }}</dd></div>
              <div><dt>创建时间</dt><dd class="num">{{ formatDateTime(transferDetail.created_at) }}</dd></div>
              <div v-if="transferDetail.error"><dt>错误信息</dt><dd style="color: var(--status-danger)">{{ transferDetail.error }}</dd></div>
            </dl>
          </div>
          <div class="modal-footer">
            <button type="button" class="btn" @click="transferDetail = null">关闭</button>
          </div>
        </div>
      </div>
    </template>

    <!-- Tab 4: Recognition Cache -->
    <template v-else-if="activeTab === 'cache'">
      <section class="card">
        <div class="card-header">
          <div>
            <span class="page-kicker">TMDB RECOGNITION CACHE</span>
            <h2 class="card-title">识别缓存管理</h2>
            <p class="card-desc">
              缓存 TMDB 搜索、详情与季集元数据以减少外网查询。
              <template v-if="cacheConfig">
                当前配置：{{ cacheConfig.enabled ? '已启用' : '已停用' }} · TTL {{ cacheConfig.ttl_days }} 天 · 上限 {{ cacheConfig.max_entries }} 条 / {{ formatBytes(cacheConfig.max_bytes) }}
              </template>
            </p>
          </div>
          <div class="page-actions">
            <span class="badge info num">{{ cacheTotal }} 条缓存 · 本页累计命中 {{ cacheTotalHits }} 次</span>
            <button type="button" class="btn btn-danger btn-sm" :disabled="!isAdmin || cacheTotal === 0" @click="clearCacheDialog = true">
              <Trash2 :size="13" /> 清空缓存
            </button>
          </div>
        </div>

        <div class="toolbar">
          <div class="input-group" style="max-width: 360px; width: 100%">
            <input v-model="cacheQuery" class="input" placeholder="按片名 / 缓存键检索…" @keyup.enter="cachePage = 1; loadCache()" />
            <button type="button" class="btn btn-sm" @click="cachePage = 1; loadCache()"><Search :size="13" /> 搜索</button>
          </div>
          <button type="button" class="btn btn-sm" :disabled="cacheLoading" @click="loadCache">
            <RefreshCw :size="13" :class="{ spin: cacheLoading }" /> 刷新
          </button>
        </div>
      </section>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>条目名称</th>
              <th>类型</th>
              <th>命中次数</th>
              <th>大小</th>
              <th>到期时间</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="entry in cacheItems" :key="entry.key">
              <td>
                <strong>{{ entry.label || entry.key }}</strong>
                <div class="field-help mono">{{ entry.key }}</div>
              </td>
              <td><span class="chip">{{ entry.kind }}</span></td>
              <td class="num">{{ entry.hits }}</td>
              <td class="num">{{ formatBytes(entry.bytes) }}</td>
              <td class="num">{{ formatDateTime(entry.expires_at) }}</td>
              <td>
                <button type="button" class="btn btn-danger btn-sm" :disabled="!isAdmin" @click="deleteCacheEntry(entry)">
                  <Trash2 :size="13" /> 删除
                </button>
              </td>
            </tr>
          </tbody>
        </table>
        <div v-if="!cacheItems.length && !cacheLoading" class="empty-state"><strong>暂无缓存</strong></div>
      </div>

      <div v-if="cacheTotal > cachePageSize" class="pagination">
        <span class="num">共 {{ cacheTotal }} 条 · 第 {{ cachePage }} / {{ cacheTotalPages }} 页</span>
        <div class="pagination-controls">
          <button type="button" class="btn btn-sm" :disabled="cachePage <= 1" @click="cachePage--; loadCache()">上一页</button>
          <button type="button" class="btn btn-sm" :disabled="cachePage >= cacheTotalPages" @click="cachePage++; loadCache()">下一页</button>
        </div>
      </div>

      <div v-if="clearCacheDialog" class="modal-backdrop" @click.self="clearCacheDialog = false">
        <div class="modal-panel narrow" role="dialog" aria-modal="true" aria-label="确认清空缓存">
          <div class="modal-header">
            <div>
              <span class="page-kicker">CLEAR CACHE</span>
              <h2 class="card-title">确认清空全部识别缓存？</h2>
            </div>
            <button type="button" class="btn btn-ghost btn-icon" @click="clearCacheDialog = false"><X :size="16" /></button>
          </div>
          <div class="modal-body">
            <p class="field-help">清空后，后续整理和 TMDB 预览会重新向 TMDB 请求最新元数据，不影响已落盘的媒体与 NFO。</p>
          </div>
          <div class="modal-footer">
            <button type="button" class="btn" @click="clearCacheDialog = false">取消</button>
            <button type="button" class="btn btn-danger-solid" @click="confirmClearAllCache">确认清空</button>
          </div>
        </div>
      </div>
    </template>

    <!-- Tab 5: Unified Background Scheduler -->
    <template v-else-if="activeTab === 'scheduler'">
      <section class="card card-compact">
        <div class="toolbar">
          <div>
            <strong>后台定时任务统一调度面板</strong>
            <p class="field-help" style="margin: 2px 0 0">集中管理增量同步、每日全量对账、分享追更巡检、115 凭证健康检查与目录整理/清理，避免重复调度与频控冲突。</p>
          </div>
          <button type="button" class="btn btn-sm" :disabled="schedLoading" @click="loadScheduler">
            <RefreshCw :size="13" :class="{ spin: schedLoading }" /> 刷新状态
          </button>
        </div>
      </section>

      <div class="sched-grid">
        <article v-for="job in schedJobs" :key="job.id" class="card card-compact sched-card" :class="{ paused: !job.enabled }">
          <div class="sched-head">
            <div class="sched-title">
              <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
                <strong>{{ job.name }}</strong>
                <span class="chip">{{ schedCategoryLabel(job.category) }}</span>
                <StatusBadge :status="schedStatusMeta(job).status" :label="schedStatusMeta(job).label" />
              </div>
              <small>{{ job.description }}</small>
            </div>
            <div class="sched-actions">
              <button
                type="button"
                class="switch"
                :class="{ on: job.enabled }"
                role="switch"
                :aria-checked="job.enabled"
                :title="job.enabled ? '暂停调度' : '启用调度'"
                :disabled="!isAdmin || schedBusyId === job.id"
                @click="toggleScheduledJob(job)"
              />
              <button
                type="button"
                class="btn btn-primary btn-sm"
                :disabled="!canWrite || job.running || schedBusyId === job.id"
                @click="triggerScheduledJob(job)"
              >
                <RefreshCw v-if="job.running" :size="13" class="spin" />
                <Play v-else :size="13" />
                {{ job.running ? '执行中…' : '立即执行' }}
              </button>
            </div>
          </div>

          <div class="sched-meta-row">
            <div class="sched-interval">
              <span class="field-help">执行间隔（分钟）</span>
              <div class="input-group" style="max-width: 175px">
                <input
                  v-model.number="schedIntervals[job.id]"
                  type="number"
                  class="input num"
                  style="height: 30px; font-size: 12px"
                  :min="job.min_interval"
                  :max="job.max_interval"
                  :disabled="!isAdmin"
                />
                <button
                  type="button"
                  class="btn btn-sm"
                  style="height: 30px"
                  :disabled="!isAdmin || schedBusyId === job.id || schedIntervals[job.id] === job.interval_minutes"
                  @click="saveScheduledInterval(job)"
                >
                  保存
                </button>
              </div>
            </div>

            <div class="sched-stat">
              <span>上次执行</span>
              <strong class="num">
                {{ job.last_run_at ? formatDateTime(job.last_run_at) : '尚未运行' }}
                <template v-if="job.last_run_at"> · {{ job.last_duration_ms }} ms</template>
              </strong>
            </div>

            <div class="sched-stat">
              <span>下次调度</span>
              <strong class="num">{{ job.enabled && job.next_run_at ? formatDateTime(job.next_run_at) : '已暂停' }}</strong>
            </div>
          </div>

          <div v-if="job.last_message" class="sched-msg" :class="{ err: job.last_status === 'error' }">
            {{ job.last_message }}
          </div>
        </article>
      </div>
    </template>
  </div>
</template>

<style scoped>
.log-filter-grid {
  display: grid;
  grid-template-columns: minmax(220px, 1.5fr) 130px 150px auto;
  gap: 10px;
  align-items: center;
}

.detail-kv {
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.detail-kv > div {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  padding-bottom: 8px;
  border-bottom: 1px solid var(--border-subtle);
  font-size: 13px;
}

.detail-kv dt {
  color: var(--text-muted);
  flex-shrink: 0;
}

.detail-kv dd {
  margin: 0;
  text-align: right;
  overflow-wrap: anywhere;
}

.sched-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
}

.sched-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
  transition: opacity 0.15s ease;
}

.sched-card.paused {
  opacity: 0.72;
}

.sched-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

.sched-title {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.sched-title strong {
  font-size: 14px;
}

.sched-title small {
  font-size: 12px;
  color: var(--text-muted);
  line-height: 1.45;
}

.sched-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
}

.sched-meta-row {
  display: grid;
  grid-template-columns: auto 1fr 1fr;
  gap: 12px;
  align-items: end;
  padding-top: 10px;
  border-top: 1px solid var(--border-subtle);
}

.sched-interval,
.sched-stat {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.sched-stat span {
  font-size: 11px;
  color: var(--text-muted);
}

.sched-stat strong {
  font-size: 12.5px;
}

.sched-msg {
  padding: 8px 10px;
  border-radius: 8px;
  background: var(--bg-inset);
  font-size: 12px;
  color: var(--text-secondary);
  overflow-wrap: anywhere;
}

.sched-msg.err {
  color: var(--status-danger);
  background: rgba(239, 68, 68, 0.08);
}

@media (max-width: 960px) {
  .sched-grid {
    grid-template-columns: 1fr;
  }
  .sched-meta-row {
    grid-template-columns: 1fr;
  }
  .log-filter-grid {
    grid-template-columns: 1fr 1fr;
  }
  .log-filter-grid > :first-child,
  .log-filter-grid > :last-child {
    grid-column: 1 / -1;
  }
}
</style>

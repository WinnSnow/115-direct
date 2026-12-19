<script setup lang="ts">
import {
  Check,
  CheckCircle2,
  Copy,
  Download,
  DownloadCloud,
  FolderOpen,
  Magnet,
  RefreshCw,
  Search,
  Trash2,
  WandSparkles,
  X,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import { ingestApi, offlineApi, qbApi } from '../../api/endpoints'
import type { OfflineStatusFilter, OfflineTask, OfflineTaskCounts } from '../../api/types'
import StatusBadge from '../../components/StatusBadge.vue'
import { canWrite, openDirectoryPicker, pushToast, reportError } from '../../stores/app'
import { copyToClipboard, formatBytes, formatDateTime } from '../../utils/format'

const tasks = ref<OfflineTask[]>([])
const total = ref(0)
const filteredTotal = ref(0)
const page = ref(1)
const pageCount = ref(1)
const quota = ref(0)
const defaultCID = ref('')
const targetCID = ref('')
const linkText = ref('')
const loading = ref(false)
const submitting = ref(false)
const organizing = ref(false)
const busyHash = ref('')
const copiedHash = ref('')
const searchQuery = ref('')
const qbEnabled = ref(false)
const qbTag = ref('115-direct')
const activeTab = ref<OfflineStatusFilter>('active')
const counts = ref<OfflineTaskCounts>({ all: 0, active: 0, completed: 0, failed: 0 })
const truncated = ref(false)

const visibleTasks = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return tasks.value
  return tasks.value.filter(t =>
    (t.name || '').toLowerCase().includes(q) ||
    (t.info_hash || '').toLowerCase().includes(q),
  )
})

const targetDirLabel = computed(() => {
  const cid = targetCID.value.trim()
  if (!cid || cid === defaultCID.value) return '默认 115 接收目录'
  return `自定义目录 · ${cid}`
})

function shortHash(hash: string): string {
  if (!hash || hash.length <= 12) return hash
  return `${hash.slice(0, 8)}…${hash.slice(-4)}`
}

async function copyHashOrLink(task: OfflineTask) {
  const text = task.url || task.info_hash
  const ok = await copyToClipboard(text)
  if (ok) {
    copiedHash.value = task.info_hash
    pushToast(task.url ? '已复制任务链接' : '已复制 Hash', 'ok')
    window.setTimeout(() => {
      if (copiedHash.value === task.info_hash) copiedHash.value = ''
    }, 1500)
  }
}

async function sendTaskToQB(task: OfflineTask) {
  if (!task.url?.toLowerCase().startsWith('magnet:')) return
  busyHash.value = task.info_hash
  try {
    await qbApi.addMagnets({
      urls: [task.url],
      target_cid: task.dir_id || targetCID.value.trim() || undefined,
    })
    pushToast(`已转交 qBittorrent 下载（标签 ${qbTag.value}）：${task.name}`, 'ok')
  } catch (err) {
    reportError(err, '转交 qBittorrent 失败')
  } finally {
    busyHash.value = ''
  }
}

const emptyTitle = computed(() => {
  if (activeTab.value === 'active') return '暂无进行中的离线下载任务'
  if (activeTab.value === 'completed') return '暂无已完成的离线下载任务'
  if (activeTab.value === 'failed') return '暂无失败的离线下载任务'
  return '暂无 115 离线下载任务'
})

const emptyHint = computed(() => {
  if (activeTab.value === 'active') {
    if (counts.value.completed > 0 || counts.value.failed > 0) {
      return '已完成或失败的历史任务已归入对应分类，点击下方按钮可快速切换查看。'
    }
    return '在上方粘贴磁力或 ED2K 链接，或在聚合追更搜索页点离线即可自动入列。'
  }
  if (activeTab.value === 'completed') {
    return '离线任务完成后会自动归类到这里；点「整理接收目录」可将已完成影片刮削入库。'
  }
  if (activeTab.value === 'failed') {
    return '所有离线任务均运行正常，暂无失败记录。'
  }
  return '在上方粘贴磁力或 ED2K 链接，或在企业微信对话框直接发送磁力链接即可秒离入库。'
})

function statusTone(status: number): string {
  if (status === 2) return 'completed'
  if (status === 1) return 'running'
  if (status === -1) return 'failed'
  return 'info'
}

async function loadTasks(refresh = false) {
  loading.value = true
  try {
    const res = await offlineApi.list(page.value, activeTab.value, refresh)
    tasks.value = res.tasks || []
    total.value = res.total || 0
    filteredTotal.value = res.filtered_total ?? tasks.value.length
    page.value = Math.max(1, res.page || 1)
    pageCount.value = Math.max(1, res.page_count || 1)
    quota.value = res.quota || 0
    defaultCID.value = res.default_cid || ''
    truncated.value = !!res.truncated
    if (res.counts) {
      counts.value = res.counts
    }
    if (!targetCID.value && defaultCID.value) targetCID.value = defaultCID.value
  } catch (err) {
    reportError(err, '获取 115 离线任务失败')
  } finally {
    loading.value = false
  }
}

function selectTab(next: OfflineStatusFilter) {
  if (activeTab.value === next && page.value === 1) return
  activeTab.value = next
  page.value = 1
  void loadTasks(false)
}

async function submitLinks() {
  if (!linkText.value.trim()) {
    pushToast('请粘贴磁力（magnet:）、ED2K 或直链地址（每行一条）', 'warn')
    return
  }
  submitting.value = true
  try {
    const prevCompleted = counts.value.completed
    const res = await offlineApi.add({
      text: linkText.value.trim(),
      target_cid: targetCID.value.trim() || undefined,
    })
    linkText.value = ''
    pushToast(`已提交 ${res.submitted} 条 115 离线下载任务`, 'ok')
    activeTab.value = 'active'
    page.value = 1
    await loadTasks(true)
    if (counts.value.active === 0 && counts.value.completed > prevCompleted) {
      activeTab.value = 'completed'
      await loadTasks(false)
    }
  } catch (err) {
    reportError(err, '提交 115 离线任务失败')
  } finally {
    submitting.value = false
  }
}

async function removeTask(task: OfflineTask, deleteFiles = false) {
  const msg = deleteFiles
    ? `确认删除离线任务「${task.name}」并同时删除已下载的云端文件？`
    : `确认移除离线任务记录「${task.name}」？（保留已下载文件）`
  if (!window.confirm(msg)) return
  busyHash.value = task.info_hash
  try {
    await offlineApi.delete([task.info_hash], deleteFiles)
    pushToast('已移除离线任务', 'ok')
    await loadTasks(true)
  } catch (err) {
    reportError(err, '删除离线任务失败')
  } finally {
    busyHash.value = ''
  }
}

async function clearTasks(scope: 'completed' | 'failed') {
  const label = scope === 'completed' ? '已完成任务记录（不删文件）' : '失败任务记录'
  if (!window.confirm(`确认清理全部${label}？`)) return
  loading.value = true
  try {
    await offlineApi.clear(scope)
    pushToast(`已清理${label}`, 'ok')
    page.value = 1
    await loadTasks(true)
  } catch (err) {
    reportError(err, '清理离线任务失败')
  } finally {
    loading.value = false
  }
}

async function organizeInbox() {
  organizing.value = true
  try {
    const res = await ingestApi.organizeReceived(false)
    pushToast(`已触发接收目录整理：入队 ${res.queued ?? 0}，跳过 ${res.skipped ?? 0}`, 'ok')
  } catch (err) {
    reportError(err, '整理接收目录失败')
  } finally {
    organizing.value = false
  }
}

function pickTargetDir() {
  openDirectoryPicker({
    title: '选择 115 离线下载保存目录',
    source: 'pan',
    onSelect: cid => {
      targetCID.value = cid
    },
  })
}

onMounted(() => {
  void loadTasks(true)
  void qbApi.getConfig().then(cfg => {
    qbEnabled.value = Boolean(cfg.enabled)
    qbTag.value = cfg.tag || '115-direct'
  }).catch(() => { /* optional */ })
})
</script>

<template>
  <div class="offline-stack">
    <!-- Submit Offline Download Card -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">115 离线下载</h2>
          <p class="card-desc">批量粘贴磁力 / ED2K / 直链，每行一条，默认存入接收目录。</p>
        </div>
        <div class="page-actions">
          <span v-if="quota > 0" class="chip accent num">本月剩余 {{ quota }} 次</span>
          <button type="button" class="btn btn-sm" :disabled="!canWrite || organizing" @click="organizeInbox">
            <WandSparkles :size="13" /> {{ organizing ? '整理中…' : '整理接收目录' }}
          </button>
        </div>
      </div>

      <form class="offline-form" @submit.prevent="submitLinks">
        <label class="field">
          <span class="field-label">下载地址（单次最多 30 条）</span>
          <textarea
            v-model="linkText"
            class="textarea mono"
            rows="3"
            placeholder="magnet:?xt=urn:btih:...&#10;ed2k://|file|..."
            :disabled="!canWrite"
          />
        </label>

        <div class="toolbar" style="margin-top: 10px">
          <div class="dir-pill-bar">
            <span class="dir-pill" :class="{ custom: targetCID.trim() && targetCID.trim() !== defaultCID }" :title="targetCID.trim() ? `CID: ${targetCID.trim()}` : '未指定，使用默认接收目录'">
              <FolderOpen :size="13" />
              <span>{{ targetDirLabel }}</span>
              <button
                v-if="targetCID.trim() && targetCID.trim() !== defaultCID"
                type="button"
                class="dir-pill-clear"
                title="恢复默认接收目录"
                @click="targetCID = defaultCID"
              >
                <X :size="12" />
              </button>
            </span>
            <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="pickTargetDir">
              选择目录
            </button>
          </div>

          <button type="submit" class="btn btn-primary" :disabled="!canWrite || submitting">
            <RefreshCw v-if="submitting" :size="14" class="spin" />
            <Magnet v-else :size="14" />
            {{ submitting ? '正在投递…' : '提交离线下载' }}
          </button>
        </div>
      </form>
    </section>

    <!-- Offline Task List with Category Tabs -->
    <section class="card card-compact">
      <div class="offline-tabs-header">
        <div class="offline-header-left">
          <div style="display: flex; align-items: center; gap: 8px">
            <DownloadCloud :size="16" style="color: var(--accent)" />
            <strong>115 离线任务</strong>
          </div>
          <div class="offline-status-tabs" role="tablist" aria-label="离线任务状态分类">
            <button
              type="button"
              role="tab"
              class="offline-status-tab"
              :class="{ active: activeTab === 'active' }"
              :aria-selected="activeTab === 'active'"
              @click="selectTab('active')"
            >
              <span>进行中</span>
              <span class="tab-pill num" :class="{ running: counts.active > 0 }">{{ counts.active }}</span>
            </button>
            <button
              type="button"
              role="tab"
              class="offline-status-tab"
              :class="{ active: activeTab === 'completed' }"
              :aria-selected="activeTab === 'completed'"
              @click="selectTab('completed')"
            >
              <span>已完成</span>
              <span class="tab-pill num done">{{ counts.completed }}</span>
            </button>
            <button
              type="button"
              role="tab"
              class="offline-status-tab"
              :class="{ active: activeTab === 'failed', 'has-danger': counts.failed > 0 }"
              :aria-selected="activeTab === 'failed'"
              @click="selectTab('failed')"
            >
              <span>失败</span>
              <span class="tab-pill num" :class="{ danger: counts.failed > 0 }">{{ counts.failed }}</span>
            </button>
            <button
              type="button"
              role="tab"
              class="offline-status-tab"
              :class="{ active: activeTab === 'all' }"
              :aria-selected="activeTab === 'all'"
              @click="selectTab('all')"
            >
              <span>全部</span>
              <span class="tab-pill num">{{ counts.all }}</span>
            </button>
          </div>
        </div>

        <div class="page-actions">
          <div class="offline-search">
            <Search :size="13" class="offline-search-icon" />
            <input v-model="searchQuery" class="input offline-search-input" placeholder="筛选名称 / Hash…" />
          </div>
          <button
            v-if="counts.completed > 0"
            type="button"
            class="btn btn-sm"
            :disabled="!canWrite || loading"
            @click="clearTasks('completed')"
          >
            清理已完成 ({{ counts.completed }})
          </button>
          <button
            v-if="counts.failed > 0"
            type="button"
            class="btn btn-sm"
            :disabled="!canWrite || loading"
            @click="clearTasks('failed')"
          >
            清理失败 ({{ counts.failed }})
          </button>
          <button type="button" class="btn btn-sm btn-icon" title="刷新列表" :disabled="loading" @click="loadTasks(true)">
            <RefreshCw :size="14" :class="{ spin: loading }" />
          </button>
        </div>
      </div>

      <p v-if="truncated" class="offline-truncated-note">
        当前 115 云端共 {{ total }} 条历史任务，分类统计仅汇总最近 {{ counts.all }} 条记录；可先点「清理已完成」保持列表清爽。
      </p>

      <div v-if="visibleTasks.length" class="offline-list">
        <article v-for="t in visibleTasks" :key="t.info_hash" class="offline-row">
          <div class="offline-main">
            <div class="offline-title-line">
              <strong :title="t.name">{{ t.name || t.info_hash }}</strong>
              <StatusBadge :status="statusTone(t.status)" :label="t.status_text" />
              <span v-if="t.size > 0" class="chip num">{{ formatBytes(t.size) }}</span>
            </div>
            <div class="offline-progress">
              <div class="progress-track">
                <div
                  class="progress-fill"
                  :class="{ danger: t.status === -1, done: t.status === 2 }"
                  :style="{ width: `${Math.max(0, Math.min(100, t.percent || (t.status === 2 ? 100 : 0)))}%` }"
                />
              </div>
              <span class="num mono" style="font-size: 11.5px; color: var(--text-muted); min-width: 48px; text-align: right">
                {{ (t.status === 2 ? 100 : t.percent || 0).toFixed(1) }}%
              </span>
            </div>
            <div class="offline-meta">
              <span class="mono hash-muted" :title="t.info_hash">{{ shortHash(t.info_hash) }}</span>
              <span v-if="t.added_at">· {{ formatDateTime(t.added_at) }}</span>
              <span v-if="t.status === 1 && t.rate_download > 0" class="num">· {{ formatBytes(t.rate_download) }}/s</span>
              <span v-if="t.peers > 0" class="num">· {{ t.peers }} peers</span>
            </div>
          </div>

          <div class="offline-actions">
            <button
              v-if="qbEnabled && t.status !== 2 && t.url?.toLowerCase().startsWith('magnet:')"
              type="button"
              class="btn btn-sm"
              :title="`把该磁力任务转交 qBittorrent 下载（标签 ${qbTag}）`"
              :disabled="!canWrite || busyHash === t.info_hash"
              @click="sendTaskToQB(t)"
            >
              <Download :size="13" /> 转 qB
            </button>
            <button
              type="button"
              class="btn btn-sm btn-ghost btn-icon"
              :title="t.url ? '复制任务链接' : '复制完整 Hash'"
              @click="copyHashOrLink(t)"
            >
              <Check v-if="copiedHash === t.info_hash" :size="13" />
              <Copy v-else :size="13" />
            </button>
            <button
              type="button"
              class="btn btn-danger btn-sm btn-icon"
              title="移除任务记录（保留已下载文件）"
              :disabled="!canWrite || busyHash === t.info_hash"
              @click="removeTask(t, false)"
            >
              <Trash2 :size="13" />
            </button>
          </div>
        </article>
      </div>

      <div v-else-if="!loading && searchQuery.trim() && tasks.length" class="empty-state">
        <Search :size="22" />
        <strong>未找到匹配「{{ searchQuery.trim() }}」的离线任务</strong>
        <button type="button" class="btn btn-sm" @click="searchQuery = ''">清空筛选</button>
      </div>

      <div v-else-if="!loading" class="empty-state">
        <CheckCircle2 v-if="activeTab === 'completed'" :size="24" />
        <DownloadCloud v-else :size="24" />
        <strong>{{ emptyTitle }}</strong>
        <span>{{ emptyHint }}</span>
        <div v-if="activeTab === 'active' && (counts.completed > 0 || counts.failed > 0)" class="empty-quick-actions">
          <button v-if="counts.completed > 0" type="button" class="btn btn-sm" @click="selectTab('completed')">
            查看已完成 ({{ counts.completed }})
          </button>
          <button v-if="counts.failed > 0" type="button" class="btn btn-sm" @click="selectTab('failed')">
            查看失败 ({{ counts.failed }})
          </button>
        </div>
      </div>

      <div v-if="pageCount > 1" class="pagination" style="margin-top: 12px">
        <span class="num">本分类共 {{ filteredTotal }} 项 · 第 {{ page }} / {{ pageCount }} 页</span>
        <div class="pagination-controls">
          <button type="button" class="btn btn-sm" :disabled="page <= 1" @click="page--; loadTasks(false)">上一页</button>
          <button type="button" class="btn btn-sm" :disabled="page >= pageCount" @click="page++; loadTasks(false)">下一页</button>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.offline-stack {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.dir-pill-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.dir-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 11px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 12.5px;
}

.dir-pill.custom {
  border-color: var(--accent-border);
  background: var(--accent-soft);
  color: var(--accent);
}

.dir-pill-clear {
  display: inline-flex;
  align-items: center;
  border: 0;
  background: transparent;
  padding: 0;
  color: inherit;
  cursor: pointer;
}

.offline-search {
  position: relative;
  display: inline-flex;
  align-items: center;
}

.offline-search-icon {
  position: absolute;
  left: 9px;
  color: var(--text-muted);
  pointer-events: none;
}

.offline-search-input {
  height: 30px;
  width: 170px;
  padding-left: 28px;
  font-size: 12px;
}

.hash-muted {
  opacity: 0.72;
}

.offline-tabs-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  padding-bottom: 12px;
  margin-bottom: 12px;
  border-bottom: 1px solid var(--border-subtle);
}

.offline-header-left {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}

.offline-status-tabs {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.offline-status-tab {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 6px 12px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.16s ease;
}

.offline-status-tab:hover {
  border-color: var(--accent);
  color: var(--text-primary);
}

.offline-status-tab.active {
  border-color: var(--accent);
  background: rgba(59, 130, 246, 0.12);
  color: var(--accent);
}

.offline-status-tab.has-danger:not(.active) {
  border-color: rgba(239, 68, 68, 0.4);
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

.offline-status-tab.active .tab-pill {
  background: var(--accent);
  color: #fff;
}

.tab-pill.running {
  background: rgba(59, 130, 246, 0.18);
  color: var(--accent);
}

.tab-pill.done {
  background: rgba(16, 185, 129, 0.16);
  color: #10b981;
}

.tab-pill.danger {
  background: rgba(239, 68, 68, 0.18);
  color: #ef4444;
}

.offline-truncated-note {
  margin: 0 0 10px;
  font-size: 12px;
  color: var(--text-muted);
}

.empty-quick-actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 8px;
  margin-top: 8px;
}

.offline-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.offline-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  padding: 13px 15px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.offline-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.offline-title-line {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.offline-title-line strong {
  font-size: 13.5px;
  overflow-wrap: anywhere;
}

.offline-progress {
  display: flex;
  align-items: center;
  gap: 10px;
}

.offline-progress .progress-track {
  flex: 1;
  height: 6px;
  border-radius: 999px;
  background: var(--bg-inset);
  overflow: hidden;
}

.offline-progress .progress-fill {
  height: 100%;
  background: var(--accent);
  border-radius: 999px;
  transition: width 0.25s ease;
}

.offline-progress .progress-fill.done {
  background: #10b981;
}

.offline-progress .progress-fill.danger {
  background: var(--status-danger);
}

.offline-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 11.5px;
  color: var(--text-muted);
}

.offline-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}
</style>

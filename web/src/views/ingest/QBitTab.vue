<script setup lang="ts">
import {
  CheckCircle2,
  Clock,
  Download,
  FolderOpen,
  HardDrive,
  RefreshCw,
  RotateCcw,
  Save,
  Settings2,
  ShieldCheck,
  Tag,
  Trash2,
  Upload,
  X,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { qbApi } from '../../api/endpoints'
import type { QBConfig, QBHealthResult, QBTask, QBTaskCounts, QBTaskStatusFilter } from '../../api/types'
import ListPager from '../../components/ListPager.vue'
import StatusBadge from '../../components/StatusBadge.vue'
import UploadProgress from '../../components/UploadProgress.vue'
import { canWrite, isAdmin, openDirectoryPicker, pushToast, reportError } from '../../stores/app'
import { navigateTo } from '../../router'
import { formatBytes, formatDateTime, uploadMethodLabel } from '../../utils/format'

const tasks = ref<QBTask[]>([])
const counts = ref<QBTaskCounts>({ all: 0, downloading: 0, uploading: 0, uploaded: 0, cleaned: 0, failed: 0 })
const activeTab = ref<QBTaskStatusFilter>('downloading')
const page = ref(1)
const pageSize = ref(25)
const loading = ref(false)

function goPage(next: number, size: number) {
  page.value = next
  pageSize.value = size
  void loadTasks()
}
const syncing = ref(false)
const submitting = ref(false)
const savingCfg = ref(false)
const testingCfg = ref(false)
const showConfig = ref(false)
const busyHash = ref('')
const linkText = ref('')
const targetCID = ref('')
const torrentFileInput = ref<HTMLInputElement | null>(null)
const healthResult = ref<QBHealthResult | null>(null)

const cfgForm = reactive<QBConfig>({
  enabled: false,
  url: 'http://192.168.31.142:8070',
  username: 'admin',
  password: '',
  has_password: false,
  tag: '115-direct',
  category: '115-direct',
  remote_download_dir: '/downloads',
  local_download_dir: '/mnt/qb-downloads',
  auto_upload: true,
  cleanup_after_hours: 72,
  fallback_from_115: true,
  fallback_after_minutes: 3,
})

const cleanupDaysLabel = computed(() => {
  const h = cfgForm.cleanup_after_hours || 0
  if (h <= 0) return '不自动清理'
  if (h % 24 === 0) return `${h / 24} 天（${h}h）后自动删种+目录`
  return `${h} 小时后自动删种+目录`
})

const emptyTitle = computed(() => {
  switch (activeTab.value) {
    case 'downloading':
      return '暂无 qB 下载中的任务'
    case 'uploading':
      return '暂无正在上传 115 的任务'
    case 'uploaded':
      return '暂无保种待清理的任务'
    case 'cleaned':
      return '暂无已清理的历史任务'
    case 'failed':
      return '暂无失败任务'
    default:
      return '暂无 qBittorrent 协作任务'
  }
})

function applyConfig(c?: QBConfig) {
  if (!c) return
  cfgForm.enabled = !!c.enabled
  cfgForm.url = c.url || 'http://192.168.31.142:8070'
  cfgForm.username = c.username || 'admin'
  cfgForm.password = ''
  cfgForm.has_password = !!c.has_password
  cfgForm.tag = c.tag || '115-direct'
  cfgForm.category = c.category || '115-direct'
  cfgForm.remote_download_dir = c.remote_download_dir || '/downloads'
  cfgForm.local_download_dir = c.local_download_dir || '/mnt/qb-downloads'
  cfgForm.auto_upload = c.auto_upload ?? true
  cfgForm.cleanup_after_hours = c.cleanup_after_hours ?? 72
  cfgForm.fallback_from_115 = c.fallback_from_115 ?? true
  cfgForm.fallback_after_minutes = c.fallback_after_minutes ?? 3
}

function statusMeta(task: QBTask): { tone: string; label: string } {
  const { status, upload_progress: progress } = task
  if (status === 'uploading') {
    if (progress?.stage === 'completed') return { tone: 'completed', label: '已回传 · 待同步' }
    if (progress?.stage === 'registration_failed') return { tone: 'failed', label: '登记失败' }
    if (progress?.stage === 'failed') return { tone: 'failed', label: '上传失败' }
  }
  switch (status) {
    case 'downloading':
      return { tone: 'running', label: 'qB 下载中' }
    case 'uploading':
      return { tone: 'info', label: '上传 115 中' }
    case 'uploaded':
      return { tone: 'completed', label: '已入 115 · 保种中' }
    case 'cleaned':
      return { tone: 'info', label: '已清理本地' }
    case 'failed':
      return { tone: 'failed', label: '处理失败' }
    default:
      return { tone: 'info', label: status }
  }
}

function formatCleanupCountdown(iso?: string): string {
  if (!iso) return ''
  const diffMs = new Date(iso).getTime() - Date.now()
  if (Number.isNaN(diffMs)) return ''
  if (diffMs <= 0) return '即将到期清理'
  const totalMin = Math.floor(diffMs / 60000)
  const days = Math.floor(totalMin / 1440)
  const hours = Math.floor((totalMin % 1440) / 60)
  const mins = totalMin % 60
  if (days > 0) return `约 ${days} 天 ${hours} 小时后清理`
  if (hours > 0) return `约 ${hours} 小时 ${mins} 分钟后清理`
  return `约 ${mins} 分钟后清理`
}

let refreshTimer = 0
let requestId = 0
let polling = false

async function loadTasks(triggerSync = false, background = false): Promise<void> {
  if (background && (loading.value || polling || syncing.value || busyHash.value)) return
  const id = ++requestId
  if (background) polling = true
  else loading.value = true
  try {
    const res = await qbApi.listTasks(activeTab.value, triggerSync, pageSize.value, (page.value - 1) * pageSize.value)
    if (id !== requestId) return
    tasks.value = res.tasks || []
    if (res.counts) counts.value = res.counts
    const last = Math.max(1, Math.ceil(counts.value[activeTab.value] / pageSize.value))
    if (page.value > last) {
      page.value = last
      return loadTasks()
    }
    if (res.config && !background) {
      applyConfig(res.config)
      if (!res.config.enabled && !res.config.url) {
        showConfig.value = true
      }
    }
    if (res.sync_error) {
      pushToast(`同步 qB 失败：${res.sync_error}`, 'warn')
    }
  } catch (err) {
    if (!background && id === requestId) reportError(err, '加载 qBittorrent 任务列表失败')
  } finally {
    if (background) polling = false
    else if (id === requestId) loading.value = false
  }
}

function selectTab(next: QBTaskStatusFilter) {
  if (activeTab.value === next) return
  page.value = 1
  activeTab.value = next
  void loadTasks(false)
}

async function triggerSyncNow() {
  syncing.value = true
  try {
    const res = await qbApi.sync()
    const s = res.summary
    pushToast(
      `同步完成：检查 ${s.checked} · 纳管 ${s.adopted} · 入列上传 ${s.enqueued} · 已传 115 ${s.uploaded} · 到期清理 ${s.cleaned}`,
      s.failed > 0 ? 'warn' : 'ok',
    )
    await loadTasks(false)
  } catch (err) {
    reportError(err, '同步 qBittorrent 状态失败')
  } finally {
    syncing.value = false
  }
}

async function submitMagnets() {
  if (!linkText.value.trim()) {
    pushToast('请粘贴磁力链接或选择 .torrent 种子文件', 'warn')
    return
  }
  submitting.value = true
  try {
    const res = await qbApi.addMagnets({
      text: linkText.value.trim(),
      target_cid: targetCID.value.trim() || undefined,
    })
    linkText.value = ''
    pushToast(`已提交 ${res.submitted} 条任务至 qBittorrent（标签 ${cfgForm.tag}）`, 'ok')
    page.value = 1
    activeTab.value = 'downloading'
    await loadTasks(true)
  } catch (err) {
    reportError(err, '提交 qBittorrent 任务失败')
  } finally {
    submitting.value = false
  }
}

async function onTorrentPicked(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  submitting.value = true
  try {
    const res = await qbApi.uploadTorrent(file, targetCID.value.trim())
    pushToast(`已上传种子至 qBittorrent（标签 ${cfgForm.tag}，共 ${res.submitted} 条）`, 'ok')
    page.value = 1
    activeTab.value = 'downloading'
    await loadTasks(true)
  } catch (err) {
    reportError(err, '上传 .torrent 至 qBittorrent 失败')
  } finally {
    submitting.value = false
    input.value = ''
  }
}

async function retryTaskUpload(t: QBTask) {
  busyHash.value = t.hash
  try {
    await qbApi.retryUpload(t.hash)
    pushToast(`已重新触发「${t.title}」上传至 115`, 'ok')
    await loadTasks(false)
  } catch (err) {
    reportError(err, '重试上传失败')
  } finally {
    busyHash.value = ''
  }
}

async function removeQBTask(t: QBTask, deleteFiles: boolean, removeRecord = false) {
  const msg = removeRecord
    ? `确认移除历史记录「${t.title}」？`
    : deleteFiles
      ? `确认立即从 qBittorrent 删除种子「${t.title}」并同时删除 142 上的下载目录文件？`
      : `确认仅从 qBittorrent 移除种子「${t.title}」？（保留本地文件）`
  if (!window.confirm(msg)) return
  busyHash.value = t.hash
  try {
    await qbApi.deleteTask(t.hash, deleteFiles, removeRecord)
    pushToast(removeRecord ? '已移除记录' : deleteFiles ? '已删除 qB 种子及本地目录文件' : '已移除 qB 种子', 'ok')
    await loadTasks(false)
  } catch (err) {
    reportError(err, '删除 qB 任务失败')
  } finally {
    busyHash.value = ''
  }
}

async function saveConfig() {
  savingCfg.value = true
  try {
    const saved = await qbApi.saveConfig({ ...cfgForm })
    applyConfig(saved)
    pushToast('qBittorrent 配置已加密保存', 'ok')
    await loadTasks(saved.enabled)
  } catch (err) {
    reportError(err, '保存 qBittorrent 配置失败')
  } finally {
    savingCfg.value = false
  }
}

async function testConfig() {
  testingCfg.value = true
  healthResult.value = null
  try {
    const res = await qbApi.testConnection({ ...cfgForm })
    healthResult.value = res
    if (res.ok && res.local_dir_ok) {
      pushToast(`连接成功：qBittorrent ${res.version}，挂载目录可读`, 'ok')
    } else if (res.ok) {
      pushToast(`qB ${res.version} 已连上，但挂载目录异常：${res.local_dir_message}`, 'warn')
    } else {
      pushToast(`连接失败：${res.error || '未知错误'}`, 'warn')
    }
  } catch (err) {
    reportError(err, '测试 qBittorrent 连接失败')
  } finally {
    testingCfg.value = false
  }
}

function pickTargetDir() {
  openDirectoryPicker({
    title: '选择上传至 115 的目标目录',
    source: 'pan',
    onSelect: cid => {
      targetCID.value = cid
    },
  })
}

const targetDirLabel = computed(() => {
  const cid = targetCID.value.trim()
  return cid ? `自定义目录 · ${cid}` : '默认 115 接收目录'
})

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && showConfig.value) showConfig.value = false
}

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
  void loadTasks(true)
  let ticks = 0
  refreshTimer = window.setInterval(() => {
    if (document.hidden) return
    const watchingUpload = activeTab.value === 'uploading' || (activeTab.value === 'all' && counts.value.uploading > 0)
    // Read local snapshots only. Polling must never start a qB sync or cleanup.
    if (watchingUpload || ++ticks % 4 === 0) void loadTasks(false, true)
  }, 2000)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
  window.clearInterval(refreshTimer)
  requestId++
})
</script>

<template>
  <div class="qb-stack">
    <!-- Top Submit & Summary Card -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">qBittorrent 协作下载</h2>
          <p class="card-desc">
            自动打标签 <code class="mono">{{ cfgForm.tag }}</code>，下完经只读 SMB 上传 115 入库，保种到期自动清理。
          </p>
        </div>
        <div class="page-actions">
          <span class="chip" :class="cfgForm.enabled ? 'accent' : ''">
            <Tag :size="12" /> {{ cfgForm.tag }}
          </span>
          <span class="chip num">
            <Clock :size="12" /> {{ cleanupDaysLabel }}
          </span>
          <button type="button" class="btn btn-sm" @click="showConfig = true">
            <Settings2 :size="13" /> 连接配置
          </button>
          <button type="button" class="btn btn-sm" @click="navigateTo('settings', 'qbit')">
            系统设置
          </button>
        </div>
      </div>

      <!-- Submit Magnet or .torrent Form -->
      <form class="qb-form" @submit.prevent="submitMagnets">
        <label class="field">
          <span class="field-label">磁力链接（每行一条）或上传 PT `.torrent` 种子</span>
          <textarea
            v-model="linkText"
            class="textarea mono"
            rows="2"
            placeholder="magnet:?xt=urn:btih:...（PT 资源建议在「追更 → 资源直搜」点「qB 下载」或直接上传 .torrent）"
            :disabled="!canWrite || !cfgForm.enabled"
          />
        </label>

        <div class="toolbar" style="margin-top: 10px">
          <div class="qb-dir-bar">
            <span class="qb-dir-pill" :class="{ custom: targetCID.trim() }" :title="targetCID.trim() ? `CID: ${targetCID.trim()}` : '默认上传至 115 接收目录'">
              <FolderOpen :size="13" />
              <span>{{ targetDirLabel }}</span>
              <button v-if="targetCID.trim()" type="button" class="qb-dir-clear" title="恢复默认接收目录" @click="targetCID = ''">
                <X :size="12" />
              </button>
            </span>
            <button type="button" class="btn btn-sm" :disabled="!canWrite || !cfgForm.enabled" @click="pickTargetDir">
              选择目录
            </button>
          </div>

          <div class="page-actions">
            <input
              ref="torrentFileInput"
              type="file"
              accept=".torrent"
              style="display: none"
              @change="onTorrentPicked"
            />
            <button
              type="button"
              class="btn btn-sm"
              :disabled="!canWrite || !cfgForm.enabled || submitting"
              @click="torrentFileInput?.click()"
            >
              <Upload :size="14" /> 上传 .torrent 种子
            </button>
            <button type="submit" class="btn btn-primary" :disabled="!canWrite || !cfgForm.enabled || submitting">
              <RefreshCw v-if="submitting" :size="14" class="spin" />
              <Download v-else :size="14" />
              {{ submitting ? '正在提交…' : '提交至 qBittorrent' }}
            </button>
          </div>
        </div>
      </form>
    </section>

    <!-- Task List Card with Status Tabs -->
    <section class="card card-compact">
      <div class="qb-tabs-header">
        <div class="qb-header-left">
          <div style="display: flex; align-items: center; gap: 8px">
            <Download :size="16" style="color: var(--accent)" />
            <strong>qBittorrent 协作任务</strong>
          </div>
          <div class="qb-status-tabs" role="tablist">
            <button type="button" role="tab" class="qb-status-tab" :class="{ active: activeTab === 'downloading' }" @click="selectTab('downloading')">
              <span>下载中</span>
              <span class="tab-pill num" :class="{ running: counts.downloading > 0 }">{{ counts.downloading }}</span>
            </button>
            <button type="button" role="tab" class="qb-status-tab" :class="{ active: activeTab === 'uploading' }" @click="selectTab('uploading')">
              <span>上传 115 中</span>
              <span class="tab-pill num" :class="{ running: counts.uploading > 0 }">{{ counts.uploading }}</span>
            </button>
            <button type="button" role="tab" class="qb-status-tab" :class="{ active: activeTab === 'uploaded' }" @click="selectTab('uploaded')">
              <span>保种待清理</span>
              <span class="tab-pill num done">{{ counts.uploaded }}</span>
            </button>
            <button type="button" role="tab" class="qb-status-tab" :class="{ active: activeTab === 'cleaned' }" @click="selectTab('cleaned')">
              <span>已清理</span>
              <span class="tab-pill num">{{ counts.cleaned }}</span>
            </button>
            <button type="button" role="tab" class="qb-status-tab" :class="{ active: activeTab === 'failed', 'has-danger': counts.failed > 0 }" @click="selectTab('failed')">
              <span>失败</span>
              <span class="tab-pill num" :class="{ danger: counts.failed > 0 }">{{ counts.failed }}</span>
            </button>
            <button type="button" role="tab" class="qb-status-tab" :class="{ active: activeTab === 'all' }" @click="selectTab('all')">
              <span>全部</span>
              <span class="tab-pill num">{{ counts.all }}</span>
            </button>
          </div>
        </div>

        <div class="page-actions">
          <button type="button" class="btn btn-sm" :disabled="!cfgForm.enabled || syncing" @click="triggerSyncNow">
            <RefreshCw :size="13" :class="{ spin: syncing }" />
            {{ syncing ? '同步中…' : '立即同步 qB' }}
          </button>
        </div>
      </div>

      <div v-if="tasks.length" class="qb-list">
        <article v-for="t in tasks" :key="t.hash" class="qb-row">
          <div class="qb-main">
            <div class="qb-title-line">
              <strong :title="t.title">{{ t.title || t.hash }}</strong>
              <StatusBadge :status="statusMeta(t).tone" :label="statusMeta(t).label" />
              <span class="chip accent"><Tag :size="11" /> {{ t.tag || '115-direct' }}</span>
              <span v-if="t.size_bytes > 0" class="chip num">{{ formatBytes(t.size_bytes) }}</span>
              <span v-if="t.total_files > 0" class="chip num">115 上传 {{ t.upload_progress?.completed_files ?? t.uploaded_files }}/{{ t.total_files }}</span>
              <span v-if="t.upload_progress?.stage === 'completed'" class="chip accent">{{ uploadMethodLabel(t.upload_progress.method) }}</span>
            </div>

            <template v-if="t.status === 'uploading'">
              <UploadProgress v-if="t.upload_progress" :progress="t.upload_progress" />
              <span v-else class="field-help">等待 115 上传进度</span>
            </template>
            <div v-else class="qb-progress">
              <div class="progress-track">
                <div
                  class="progress-fill"
                  :class="{ done: t.status === 'uploaded' || t.status === 'cleaned', danger: t.status === 'failed' }"
                  :style="{ width: `${Math.max(0, Math.min(100, t.status === 'uploaded' || t.status === 'cleaned' ? 100 : t.progress || 0))}%` }"
                />
              </div>
              <span class="num mono" style="font-size: 11.5px; color: var(--text-muted); min-width: 48px; text-align: right">
                {{ (t.status === 'uploaded' || t.status === 'cleaned' ? 100 : t.progress || 0).toFixed(1) }}%
              </span>
            </div>

            <div class="qb-meta">
              <span class="mono">{{ t.hash }}</span>
              <span v-if="t.qb_state && t.qb_state !== 'uploading'">· qB {{ t.qb_state }}</span>
              <span v-if="t.dlspeed > 0" class="num">· qB 下载 {{ formatBytes(t.dlspeed) }}/s</span>
              <span v-if="t.upspeed > 0" class="num">· qB {{ t.completed_at ? '做种' : '上行' }} {{ formatBytes(t.upspeed) }}/s</span>
              <span v-if="t.ratio > 0" class="num">· 分享率 {{ t.ratio.toFixed(2) }}</span>
              <span v-if="t.status === 'uploaded' && t.cleanup_at" class="cleanup-badge">
                · <Clock :size="11" /> {{ formatCleanupCountdown(t.cleanup_at) }}（{{ formatDateTime(t.cleanup_at) }}）
              </span>
              <span v-if="t.cleaned_at">· 已于 {{ formatDateTime(t.cleaned_at) }} 删除种子及文件</span>
            </div>

            <div v-if="t.error && !(t.status === 'uploading' && t.upload_progress?.stage === 'completed')" class="qb-err-line">{{ t.error }}</div>
          </div>

          <div class="qb-actions">
            <button
              v-if="t.status === 'failed' || (t.status === 'uploading' && (!t.upload_progress || ['failed', 'registration_failed'].includes(t.upload_progress.stage)))"
              type="button"
              class="btn btn-sm"
              title="重新扫描挂载目录并上传至 115"
              :disabled="!canWrite || busyHash === t.hash"
              @click="retryTaskUpload(t)"
            >
              <RotateCcw :size="13" /> 重试上传
            </button>
            <button
              v-if="t.status !== 'cleaned'"
              type="button"
              class="btn btn-danger btn-sm"
              title="立即从 qBittorrent 删除种子及 142 上的下载目录文件"
              :disabled="!canWrite || busyHash === t.hash"
              @click="removeQBTask(t, true, false)"
            >
              <Trash2 :size="13" /> 删种+删文件
            </button>
            <button
              v-else
              type="button"
              class="btn btn-ghost btn-sm btn-icon"
              title="清除此历史记录"
              :disabled="!canWrite || busyHash === t.hash"
              @click="removeQBTask(t, false, true)"
            >
              <Trash2 :size="13" />
            </button>
          </div>
        </article>
      </div>

      <div v-else-if="!loading" class="empty-state">
        <CheckCircle2 v-if="activeTab === 'uploaded' || activeTab === 'cleaned'" :size="24" />
        <Download v-else :size="24" />
        <strong>{{ emptyTitle }}</strong>
        <span>
          在「追更 → 资源直搜」点击「qB 下载」或在此处上传 PT `.torrent` 种子，系统会自动打上 <code class="mono">{{ cfgForm.tag }}</code> 标签并在完成后自动上传 115 入库。
        </span>
      </div>
      <ListPager :page="page" :size="pageSize" :total="counts[activeTab]" :disabled="loading" @change="goPage" />
    </section>

    <!-- qBittorrent Config Modal (unified with UploadsTab modal pattern) -->
    <Teleport to="body">
      <div v-if="showConfig" class="modal-backdrop" @click.self="showConfig = false">
        <div class="modal-panel wide" role="dialog" aria-modal="true" aria-label="qBittorrent 协作下载配置">
          <div class="modal-header">
            <div>
              <h2 class="card-title">qBittorrent 协作下载配置</h2>
              <p class="card-desc">与「系统设置 → qBittorrent」共享同一份加密配置。</p>
            </div>
            <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭" @click="showConfig = false">
              <X :size="16" />
            </button>
          </div>
          <div class="modal-body">
            <div class="qb-cfg-grid">
              <label class="field full check-inline">
                <input v-model="cfgForm.enabled" type="checkbox" :disabled="!isAdmin" />
                <strong>启用 qBittorrent 协作下载（在搜索/离线页显示「qB 下载」按钮并开启自动同步与清理）</strong>
              </label>

              <label class="field">
                <span class="field-label">qB WebUI 地址</span>
                <input v-model="cfgForm.url" class="input mono" placeholder="http://192.168.31.142:8070" :disabled="!isAdmin" />
              </label>

              <label class="field">
                <span class="field-label">WebUI 用户名</span>
                <input v-model="cfgForm.username" class="input mono" placeholder="admin" :disabled="!isAdmin" />
              </label>

              <label class="field">
                <span class="field-label">
                  WebUI 密码
                  <span v-if="cfgForm.has_password" class="chip accent" style="margin-left: 6px">已加密保存</span>
                </span>
                <input
                  v-model="cfgForm.password"
                  type="password"
                  class="input mono"
                  :placeholder="cfgForm.has_password ? '留空保持当前密码' : '输入 qB WebUI 密码'"
                  :disabled="!isAdmin"
                />
              </label>

              <label class="field">
                <span class="field-label">qB 标签（必填）</span>
                <input v-model="cfgForm.tag" class="input mono" placeholder="115-direct" :disabled="!isAdmin" />
              </label>

              <label class="field">
                <span class="field-label">qB 分类</span>
                <input v-model="cfgForm.category" class="input mono" placeholder="115-direct" :disabled="!isAdmin" />
              </label>

              <label class="field">
                <span class="field-label">qB 远程下载根目录（容器内）</span>
                <input v-model="cfgForm.remote_download_dir" class="input mono" placeholder="/downloads" :disabled="!isAdmin" />
              </label>

              <label class="field">
                <span class="field-label">本机 SMB 只读挂载目录</span>
                <input v-model="cfgForm.local_download_dir" class="input mono" placeholder="/mnt/qb-downloads" :disabled="!isAdmin" />
              </label>

              <label class="field">
                <span class="field-label">上传后自动删种及目录（小时，0 = 不删）</span>
                <input v-model.number="cfgForm.cleanup_after_hours" type="number" min="0" max="8760" class="input mono" :disabled="!isAdmin" />
              </label>

              <label class="field">
                <span class="field-label">115 离线 0% 超时转 qB（分钟）</span>
                <input v-model.number="cfgForm.fallback_after_minutes" type="number" min="1" max="120" class="input mono" :disabled="!isAdmin || !cfgForm.fallback_from_115" />
              </label>

              <div class="field full check-group">
                <label class="check-inline">
                  <input v-model="cfgForm.auto_upload" type="checkbox" :disabled="!isAdmin" />
                  <span>下载完成后自动从 SMB 挂载目录秒传/上传至 115 接收目录并触发整理刮削</span>
                </label>
                <label class="check-inline">
                  <input v-model="cfgForm.fallback_from_115" type="checkbox" :disabled="!isAdmin" />
                  <span>PT 种子走 115 离线超时无缓存（0% / 0 B）时，自动取消死任务并转交 qBittorrent</span>
                </label>
              </div>
            </div>

            <div v-if="healthResult" class="health-banner" style="margin-top: 12px" :class="healthResult.ok && healthResult.local_dir_ok ? 'ok' : 'warn'">
              <ShieldCheck :size="15" />
              <span>
                <template v-if="healthResult.ok">
                  qBittorrent <strong>{{ healthResult.version }}</strong> 连接正常（标签 <code class="mono">{{ healthResult.tag }}</code> 当前 {{ healthResult.active_torrents }} 个任务） · {{ healthResult.local_dir_message }}
                </template>
                <template v-else>
                  连接失败：{{ healthResult.error }}
                </template>
              </span>
            </div>
          </div>
          <div class="modal-footer">
            <button type="button" class="btn btn-sm" :disabled="!isAdmin || testingCfg" @click="testConfig">
              <RefreshCw v-if="testingCfg" :size="13" class="spin" />
              <HardDrive v-else :size="13" />
              {{ testingCfg ? '测试中…' : '测试连接与挂载目录' }}
            </button>
            <button type="button" class="btn btn-ghost btn-sm" @click="showConfig = false">关闭</button>
            <button type="button" class="btn btn-primary btn-sm" :disabled="!isAdmin || savingCfg" @click="saveConfig">
              <Save :size="13" /> {{ savingCfg ? '保存中…' : '保存配置' }}
            </button>
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.qb-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.qb-dir-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.qb-dir-pill {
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

.qb-dir-pill.custom {
  border-color: var(--accent-border);
  background: var(--accent-soft);
  color: var(--accent);
}

.qb-dir-clear {
  display: inline-flex;
  align-items: center;
  border: 0;
  background: transparent;
  padding: 0;
  color: inherit;
  cursor: pointer;
}

.qb-config-panel {
  margin-bottom: 16px;
  padding: 14px 16px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
}

.qb-cfg-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 12px;
}

.qb-cfg-grid .field.full {
  grid-column: 1 / -1;
}

.check-group {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.check-inline {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  cursor: pointer;
}

.health-banner {
  margin-top: 12px;
  padding: 9px 12px;
  border-radius: var(--radius-sm);
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12.5px;
}

.health-banner.ok {
  background: rgba(16, 185, 129, 0.12);
  color: #10b981;
}

.health-banner.warn {
  background: rgba(245, 158, 11, 0.14);
  color: #d97706;
}

.qb-tabs-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  padding-bottom: 12px;
  margin-bottom: 12px;
  border-bottom: 1px solid var(--border-subtle);
}

.qb-header-left {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}

.qb-status-tabs {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.qb-status-tab {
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

.qb-status-tab:hover {
  border-color: var(--accent);
  color: var(--text-primary);
}

.qb-status-tab.active {
  border-color: var(--accent);
  background: rgba(59, 130, 246, 0.12);
  color: var(--accent);
}

.qb-status-tab.has-danger:not(.active) {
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

.qb-status-tab.active .tab-pill {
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

.qb-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.qb-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  padding: 13px 15px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.qb-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.qb-title-line {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.qb-title-line strong {
  font-size: 13.5px;
  overflow-wrap: anywhere;
}

.qb-progress {
  display: flex;
  align-items: center;
  gap: 10px;
}

.qb-progress .progress-track {
  flex: 1;
  height: 6px;
  border-radius: 999px;
  background: var(--bg-inset);
  overflow: hidden;
}

.qb-progress .progress-fill {
  height: 100%;
  background: var(--accent);
  border-radius: 999px;
  transition: width 0.25s ease;
}

.qb-progress .progress-fill.done {
  background: #10b981;
}

.qb-progress .progress-fill.danger {
  background: var(--status-danger);
}

.qb-meta {
  overflow-wrap: anywhere;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  font-size: 11.5px;
  color: var(--text-muted);
}

.cleanup-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: #10b981;
  font-weight: 600;
}

.qb-err-line {
  font-size: 12px;
  color: var(--status-danger);
  overflow-wrap: anywhere;
}

.qb-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

@media (max-width: 760px) {
  .qb-row { flex-direction: column; align-items: stretch; }
  .qb-actions { justify-content: flex-end; flex-wrap: wrap; }
  .qb-meta .mono { overflow-wrap: anywhere; min-width: 0; }
}
</style>

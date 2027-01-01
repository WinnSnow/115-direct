<script setup lang="ts">
import { Cloud, FileVideo, Folder, Plus, RefreshCw, Settings, Trash2, Upload, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { ingestApi } from '../../api/endpoints'
import type { UploadConfig, UploadSession, UploadTask } from '../../api/types'
import ListPager from '../../components/ListPager.vue'
import StatusBadge from '../../components/StatusBadge.vue'
import UploadProgress from '../../components/UploadProgress.vue'
import { canWrite, openDirectoryPicker, pushToast, reportError } from '../../stores/app'
import { formatBytes, formatDateTime, uploadMethodLabel } from '../../utils/format'
import SettingsUploadsTab from '../settings/SettingsUploadsTab.vue'

const RESUME_KEY = 'direct-v2-upload-sessions'
const CHUNK_SIZE = 32 * 1024 * 1024

const config = reactive<UploadConfig>({
  enabled: false,
  local_dir: '/media/115-upload',
  target_cid: '',
  channel: 'auto',
  scan_interval_seconds: 30,
  stable_seconds: 30,
})

const overrideTargetCID = ref('')
const overrideChannel = ref<'' | 'auto' | 'open_oauth' | 'cookie'>('')
const taskFilter = ref<'all' | 'active' | 'completed' | 'failed'>('all')
const hideCompleted = ref(false)
const sessions = ref<UploadSession[]>([])
const tasks = ref<UploadTask[]>([])

const overrideDirLabel = computed(() => {
  const cid = overrideTargetCID.value.trim()
  if (cid) return `本次目录 · ${cid}`
  return config.target_cid ? `默认接收目录 · ${config.target_cid}` : '未配置默认目录'
})

const taskCounts = ref({ all: 0, active: 0, completed: 0, failed: 0 })
const page = ref(1)
const pageSize = ref(25)
const status = computed(() => taskFilter.value === 'all' && hideCompleted.value ? 'unfinished' : taskFilter.value)
const total = computed(() => status.value === 'unfinished'
  ? taskCounts.value.all - taskCounts.value.completed : taskCounts.value[status.value])

function goPage(next: number, size: number) {
  page.value = next
  pageSize.value = size
  void loadTasks().catch(err => reportError(err, '读取上传任务失败'))
}

watch(status, () => goPage(1, pageSize.value))
const dragging = ref(false)
const showConfigModal = ref(false)
const fileInput = ref<HTMLInputElement | null>(null)
const activeFiles = new Map<string, Promise<void>>()
let timer = 0

function channelDisplayLabel(ch?: string): string {
  if (ch === 'open_oauth') return '仅 Open OAuth'
  if (ch === 'cookie') return '仅主 Cookie 秒传/上传'
  return '自动（Open OAuth → 主 Cookie 秒传）'
}

function readResumeList(): Array<{ id: string; name: string; size: number; lastModified: number }> {
  try {
    const parsed = JSON.parse(window.localStorage.getItem(RESUME_KEY) || '[]')
    return Array.isArray(parsed) ? parsed : []
  } catch {
    return []
  }
}

function rememberResume(file: File, id: string) {
  const list = readResumeList().filter(i => i.id !== id)
  list.unshift({ id, name: file.name, size: file.size, lastModified: file.lastModified })
  window.localStorage.setItem(RESUME_KEY, JSON.stringify(list.slice(0, 50)))
}

function forgetResume(id: string) {
  const list = readResumeList().filter(i => i.id !== id)
  window.localStorage.setItem(RESUME_KEY, JSON.stringify(list))
}

function mergeSession(session: UploadSession) {
  const idx = sessions.value.findIndex(s => s.id === session.id)
  if (idx >= 0) sessions.value.splice(idx, 1, session)
  else sessions.value.unshift(session)
}

function sessionProgress(session: UploadSession): number {
  if (['queued', 'remote_uploading', 'completed'].includes(session.status)) return 100
  if (!session.total_size) return session.status === 'receiving' ? 0 : 100
  return Math.min(100, Math.round((session.received_size / session.total_size) * 100))
}

function canCancel(session: UploadSession): boolean {
  return ['created', 'receiving', 'ready'].includes(session.status) || (session.status === 'failed' && !session.upload_task_id)
}

let refreshId = 0
let loadingTasks = false

async function loadTasks(): Promise<void> {
  const id = ++refreshId
  loadingTasks = true
  try {
    const response = await ingestApi.listUploads(status.value, pageSize.value, (page.value - 1) * pageSize.value)
    if (id !== refreshId) return
    tasks.value = response.items || []
    if (response.counts) taskCounts.value = response.counts
    const last = Math.max(1, Math.ceil(total.value / pageSize.value))
    if (page.value > last) {
      page.value = last
      return loadTasks()
    }
  } finally {
    if (id === refreshId) loadingTasks = false
  }
}

async function loadAll() {
  const [cfgRes, sesRes] = await Promise.allSettled([
    ingestApi.getUploadSettings(),
    ingestApi.listUploadSessions(),
    loadTasks(),
  ])
  if (cfgRes.status === 'fulfilled') Object.assign(config, cfgRes.value)
  if (sesRes.status === 'fulfilled') sessions.value = sesRes.value.items || []
}

async function createOrResumeSession(file: File): Promise<UploadSession> {
  const match = readResumeList().find(i => i.name === file.name && i.size === file.size && i.lastModified === file.lastModified)
  if (match) {
    try {
      const detail = await ingestApi.getUploadSession(match.id)
      if (['completed', 'queued', 'remote_uploading'].includes(detail.status)) return detail
      if (detail.status === 'failed' && detail.upload_task_id && detail.received_size >= detail.total_size) {
        await ingestApi.retryUpload(detail.upload_task_id)
        detail.status = 'queued'
        mergeSession(detail)
        return detail
      }
      if (['failed', 'cancelled', 'expired'].includes(detail.status)) {
        forgetResume(match.id)
      } else {
        const head = await ingestApi.headUploadSession(match.id)
        detail.received_size = Number(head.headers.get('Upload-Offset') || 0)
        detail.total_size = Number(head.headers.get('Upload-Length') || file.size)
        detail.status = 'receiving'
        mergeSession(detail)
        return detail
      }
    } catch {
      forgetResume(match.id)
    }
  }
  const session = await ingestApi.createUploadSession({
    filename: file.name,
    size: file.size,
    target_cid: overrideTargetCID.value.trim() || config.target_cid,
    channel: overrideChannel.value || config.channel,
  })
  rememberResume(file, session.id)
  mergeSession(session)
  return session
}

async function uploadChunkWithRetry(session: UploadSession, offset: number, chunk: Blob): Promise<number> {
  let lastErr: unknown
  for (let attempt = 0; attempt < 5; attempt++) {
    try {
      const res = await ingestApi.patchUploadSession(session.id, offset, chunk)
      return Number(res.headers.get('Upload-Offset') || offset + chunk.size)
    } catch (err) {
      lastErr = err
      await new Promise(resolve => window.setTimeout(resolve, 2 ** attempt * 400))
      try {
        const head = await ingestApi.headUploadSession(session.id)
        const serverOffset = Number(head.headers.get('Upload-Offset') || 0)
        if (serverOffset !== offset) return serverOffset
      } catch {
        // retry chunk
      }
    }
  }
  throw lastErr instanceof Error ? lastErr : new Error('分片上传失败')
}

async function runUpload(file: File, session: UploadSession) {
  if (['completed', 'queued', 'remote_uploading'].includes(session.status)) return
  if (['ready', 'verifying'].includes(session.status) && session.received_size >= session.total_size) {
    const done = await ingestApi.completeUploadSession(session.id)
    mergeSession(done)
    if (['queued', 'completed', 'remote_uploading'].includes(done.status)) forgetResume(session.id)
    return
  }
  let offset = Math.max(0, session.received_size || 0)
  session.status = 'receiving'
  session.error = ''
  mergeSession({ ...session })
  while (offset < file.size) {
    const chunk = file.slice(offset, Math.min(file.size, offset + CHUNK_SIZE))
    const next = await uploadChunkWithRetry(session, offset, chunk)
    if (next < offset || next > file.size) throw new Error('服务端返回了无效的上传偏移')
    offset = next
    session.received_size = offset
    mergeSession({ ...session })
  }
  const done = await ingestApi.completeUploadSession(session.id)
  mergeSession(done)
  forgetResume(session.id)
}

async function uploadFiles(files: File[]) {
  for (const file of files) {
    const key = `${file.name}:${file.size}:${file.lastModified}`
    if (activeFiles.has(key)) continue
    const job = (async () => {
      try {
        const session = await createOrResumeSession(file)
        await runUpload(file, session)
        pushToast(`${file.name} 已校验并进入 115 上传队列`, 'ok')
      } catch (err) {
        reportError(err, `${file.name} 上传失败`)
      } finally {
        activeFiles.delete(key)
        await loadAll()
      }
    })()
    activeFiles.set(key, job)
    await job
  }
}

function pickFiles() {
  fileInput.value?.click()
}

function onInputChange(e: Event) {
  const input = e.target as HTMLInputElement
  if (input.files?.length) void uploadFiles([...input.files])
  input.value = ''
}

function onDrop(e: DragEvent) {
  dragging.value = false
  if (!config.enabled || !canWrite.value) return
  if (e.dataTransfer?.files?.length) void uploadFiles([...e.dataTransfer.files])
}

async function resumeSession(session: UploadSession) {
  if (session.upload_task_id && session.received_size >= session.total_size) {
    try {
      await ingestApi.retryUpload(session.upload_task_id)
      pushToast(`${session.filename} 已重新排队传到 115`, 'ok')
      await loadAll()
    } catch (err) {
      reportError(err)
    }
    return
  }
  pushToast(`请重新选择本地文件“${session.filename}”以继续断点续传`, 'info', 4000)
  pickFiles()
}

async function cancelSession(session: UploadSession) {
  try {
    await ingestApi.cancelUploadSession(session.id)
    forgetResume(session.id)
    pushToast('上传会话已取消', 'ok')
    await loadAll()
  } catch (err) {
    reportError(err, '取消上传失败')
  }
}

async function retryTask(task: UploadTask) {
  try {
    await ingestApi.retryUpload(task.id)
    pushToast(`已重试上传任务：${task.filename}`, 'ok')
    await loadAll()
  } catch (err) {
    reportError(err, '重试任务失败')
  }
}

function chooseOverrideDir() {
  openDirectoryPicker({
    title: '选择本次上传的 115 目标目录',
    source: 'pan',
    onSelect: cid => {
      overrideTargetCID.value = cid
    },
  })
}

onMounted(() => {
  void loadAll()
  let ticks = 0
  timer = window.setInterval(() => {
    if (document.hidden || loadingTasks) return
    if (++ticks % 4 === 0) void loadAll()
    else if (tasks.value.some(t => t.status === 'uploading' || t.status === 'queued')) {
      void loadTasks().catch(() => { /* Keep the last snapshot until the next poll. */ })
    }
  }, 2000)
})

onBeforeUnmount(() => window.clearInterval(timer))
</script>

<template>
  <div class="page-stack">
    <input ref="fileInput" class="sr-only-input" type="file" multiple @change="onInputChange" />

    <!-- Top Stage: Dropzone + Real Service Config Card -->
    <div class="upload-top-grid">
      <section
        class="card dropzone"
        :class="{ dragging, disabled: !config.enabled || !canWrite }"
        @dragover.prevent="dragging = true"
        @dragleave.prevent="dragging = false"
        @drop.prevent="onDrop"
      >
        <Upload :size="28" style="color: var(--accent)" />
        <h2>拖拽本地视频到此，或选择文件上传</h2>
        <p class="field-help">基于 TUS 1.0 协议与 32 MiB 分片传输，支持网络中断和刷新后断点续传；落盘校验后自动上传至 115 并进入整理队列。</p>

        <div class="override-row">
          <div class="up-dir-bar">
            <span class="up-dir-pill" :class="{ custom: overrideTargetCID.trim() }" :title="overrideTargetCID.trim() || config.target_cid || ''">
              <Cloud :size="13" />
              <span>{{ overrideDirLabel }}</span>
              <button v-if="overrideTargetCID.trim()" type="button" class="up-dir-clear" title="恢复默认目标目录" @click="overrideTargetCID = ''">
                <X :size="12" />
              </button>
            </span>
            <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="chooseOverrideDir">
              选目录
            </button>
          </div>
          <select v-model="overrideChannel" class="select" style="width: 165px">
            <option value="">默认通道（{{ config.channel }}）</option>
            <option value="auto">自动（OAuth → Cookie）</option>
            <option value="open_oauth">仅 Open OAuth</option>
            <option value="cookie">仅 Cookie</option>
          </select>
          <button type="button" class="btn btn-primary" :disabled="!config.enabled || !canWrite" @click="pickFiles">
            <Plus :size="15" /> 选择文件
          </button>
        </div>

        <div v-if="!config.enabled" class="callout warn" style="width: 100%">
          <span>本地上传服务尚未启用，请点击右侧按钮启用并配置 115 目标目录。</span>
          <button type="button" class="btn btn-sm" @click="showConfigModal = true">打开上传监控配置</button>
        </div>
      </section>

      <aside class="card service-status-card">
        <div class="card-header">
          <div>
            <h2 class="card-title">本地监控服务</h2>
          </div>
          <StatusBadge :status="config.enabled ? 'ready' : 'paused'" :label="config.enabled ? '运行中' : '未启用'" />
        </div>
        <dl class="kv-list">
          <div><dt>本地目录</dt><dd class="mono">{{ config.local_dir || '-' }}</dd></div>
          <div><dt>115 目标 CID</dt><dd class="mono">{{ config.target_cid || '未配置' }}</dd></div>
          <div><dt>秒传 / 上传通道</dt><dd>{{ channelDisplayLabel(config.channel) }}</dd></div>
          <div><dt>扫描 / 稳定等待</dt><dd class="num">{{ config.scan_interval_seconds }}s / {{ config.stable_seconds }}s</dd></div>
        </dl>
        <button type="button" class="btn btn-sm" style="margin-top: auto" @click="showConfigModal = true">
          <Settings :size="13" /> 修改上传监控配置
        </button>
      </aside>
    </div>

    <!-- Inline Upload Monitor Settings Modal (formerly Settings -> 上传监控) -->
    <div v-if="showConfigModal" class="modal-backdrop" @click.self="showConfigModal = false; loadAll()">
      <div class="modal-panel wide" role="dialog" aria-modal="true" aria-label="本地上传监控配置">
        <div class="modal-header">
          <div>
            <h2 class="card-title">本地目录自动上传与通道配置</h2>
          </div>
          <button type="button" class="btn btn-ghost btn-icon" @click="showConfigModal = false; loadAll()">
            <X :size="16" />
          </button>
        </div>
        <div class="modal-body">
          <SettingsUploadsTab />
        </div>
      </div>
    </div>

    <!-- Browser Resumable Sessions -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">浏览器断点上传会话</h2>
          <p class="card-desc">追踪浏览器到本服务端的分片接收与哈希校验状态</p>
        </div>
        <div class="page-actions">
          <span class="badge info num">{{ sessions.length }} 个会话</span>
          <button type="button" class="btn btn-sm" @click="loadAll"><RefreshCw :size="13" /> 刷新</button>
        </div>
      </div>

      <div v-if="sessions.length" class="session-list">
        <div v-for="s in sessions" :key="s.id" class="session-row">
          <div class="session-info">
            <FileVideo :size="18" style="color: var(--accent); flex-shrink: 0" />
            <div style="min-width: 0">
              <strong>{{ s.filename }}</strong>
              <small class="num">
                {{ formatBytes(s.received_size) }} / {{ formatBytes(s.total_size) }}
                <template v-if="s.target_cid"> · CID {{ s.target_cid }}</template>
                <template v-if="s.error"> · <span style="color: var(--status-danger)">{{ s.error }}</span></template>
              </small>
            </div>
          </div>
          <div class="session-progress">
            <div class="progress-track"><div class="progress-fill" :style="{ width: `${sessionProgress(s)}%` }"></div></div>
            <span class="num mono">{{ sessionProgress(s) }}%</span>
          </div>
          <div class="page-actions">
            <StatusBadge :status="s.status" />
            <button v-if="['failed', 'paused', 'receiving', 'ready'].includes(s.status)" type="button" class="btn btn-sm" :disabled="!canWrite" @click="resumeSession(s)">
              <RefreshCw :size="13" /> 续传/重试
            </button>
            <button v-if="canCancel(s)" type="button" class="btn btn-danger btn-sm" :disabled="!canWrite" @click="cancelSession(s)">
              <Trash2 :size="13" /> 取消
            </button>
          </div>
        </div>
      </div>
      <div v-else class="empty-state"><strong>暂无浏览器上传会话</strong></div>
    </section>

    <!-- 115 Remote Upload Queue -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">115 后台上传任务队列</h2>
          <p class="card-desc">追踪 qB 回传、目录监控和浏览器落盘后的 115 上传进度（传输中每 2 秒刷新）。</p>
        </div>
        <div class="page-actions">
          <div class="up-filter-seg" role="tablist" aria-label="上传状态筛选">
            <button type="button" role="tab" class="up-seg-btn" :class="{ active: taskFilter === 'all' }" @click="taskFilter = 'all'">
              全部 <span class="num">{{ taskCounts.all }}</span>
            </button>
            <button type="button" role="tab" class="up-seg-btn" :class="{ active: taskFilter === 'active' }" @click="taskFilter = 'active'">
              进行中 <span class="num">{{ taskCounts.active }}</span>
            </button>
            <button type="button" role="tab" class="up-seg-btn" :class="{ active: taskFilter === 'completed' }" @click="taskFilter = 'completed'">
              已完成 <span class="num">{{ taskCounts.completed }}</span>
            </button>
            <button type="button" role="tab" class="up-seg-btn" :class="{ active: taskFilter === 'failed' }" @click="taskFilter = 'failed'">
              失败 <span class="num">{{ taskCounts.failed }}</span>
            </button>
          </div>
          <button
            v-if="taskFilter === 'all' && taskCounts.completed > 0"
            type="button"
            class="btn btn-sm"
            @click="hideCompleted = !hideCompleted"
          >
            {{ hideCompleted ? '显示已完成' : '隐藏已完成' }}
          </button>
        </div>
      </div>

      <div v-if="tasks.length" class="table-wrap">
        <table class="data-table remote-uploads">
          <thead>
            <tr>
              <th>文件名</th>
              <th>大小</th>
              <th>通道 / 方式</th>
              <th>状态</th>
              <th>更新时间</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="t in tasks" :key="t.id">
              <td class="upload-name">
                <strong>{{ t.filename }}</strong>
                <UploadProgress v-if="t.upload_progress && t.status !== 'completed'" :progress="t.upload_progress" />
                <div v-if="t.error" class="field-help" style="color: var(--status-danger)">{{ t.error }}</div>
                <div v-else-if="t.remote_id" class="field-help mono">115 ID: {{ t.remote_id }}</div>
              </td>
              <td class="num">{{ formatBytes(t.size) }}</td>
              <td>
                <span class="chip">{{ t.upload_progress?.channel || t.channel || 'auto' }}</span>
                <span v-if="t.upload_progress?.method || t.rapid" class="chip accent" style="margin-left: 4px">{{ uploadMethodLabel(t.rapid ? 'rapid' : t.upload_progress?.method) }}</span>
              </td>
              <td><StatusBadge :status="t.status" /></td>
              <td class="num task-date">{{ formatDateTime(t.updated_at || t.created_at) }}</td>
              <td>
                <button
                  v-if="t.status !== 'completed' && t.status !== 'uploading'"
                  type="button"
                  class="btn btn-sm"
                  :disabled="!canWrite"
                  @click="retryTask(t)"
                >
                  <RefreshCw :size="13" /> 重试
                </button>
                <span v-else class="field-help no-action">-</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else class="empty-state">
        <Folder :size="20" />
        <strong>{{ taskCounts.all ? '当前筛选下暂无上传任务' : '暂无 115 后台上传任务' }}</strong>
        <button v-if="taskCounts.all" type="button" class="btn btn-sm" @click="taskFilter = 'all'; hideCompleted = false">
          显示全部 ({{ taskCounts.all }})
        </button>
      </div>
      <ListPager :page="page" :size="pageSize" :total="total" @change="goPage" />
    </section>
  </div>
</template>

<style scoped>
.up-dir-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  flex: 1;
  min-width: 190px;
}

.up-dir-pill {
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

.up-dir-pill.custom {
  border-color: var(--accent-border);
  background: var(--accent-soft);
  color: var(--accent);
}

.up-dir-clear {
  display: inline-flex;
  align-items: center;
  border: 0;
  background: transparent;
  padding: 0;
  color: inherit;
  cursor: pointer;
}

.up-filter-seg {
  display: inline-flex;
  align-items: center;
  padding: 3px;
  border-radius: 9px;
  background: var(--status-neutral-bg);
  border: 1px solid var(--border-subtle);
  gap: 2px;
}

.up-seg-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 9px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}

.up-seg-btn.active {
  background: var(--bg-elevated);
  color: var(--text-primary);
  box-shadow: 0 1px 3px rgba(15, 23, 42, 0.12);
}

.upload-name {
  min-width: 250px;
  overflow-wrap: anywhere;
}
.upload-name > strong { display: block; margin-bottom: 6px; }

@media (max-width: 900px) {
  .remote-uploads, .remote-uploads tbody { display: block; }
  .remote-uploads thead, .remote-uploads .no-action { display: none; }
  .remote-uploads tr {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    padding: 12px;
  }
  .remote-uploads tr + tr { border-top: 1px solid var(--border-subtle); }
  .remote-uploads td { display: block; border: 0; padding: 0; }
  .remote-uploads .upload-name { min-width: 0; width: 100%; }
  .remote-uploads .task-date { font-size: 12px; color: var(--text-muted); }
}
.sr-only-input {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
}

.upload-top-grid {
  display: grid;
  grid-template-columns: 1.55fr 1fr;
  gap: 14px;
}

.dropzone {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  text-align: center;
  border-style: dashed;
  border-width: 1.5px;
  border-color: var(--border-strong);
  padding: 24px 20px;
  transition: border-color 0.15s ease, background 0.15s ease;
}

.dropzone.dragging {
  border-color: var(--accent);
  background: var(--accent-soft);
}

.dropzone h2 {
  font-size: 16px;
}

.override-row {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-top: 4px;
}

.service-status-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.kv-list {
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.kv-list > div {
  display: flex;
  justify-content: space-between;
  gap: 10px;
  font-size: 13px;
  border-bottom: 1px solid var(--border-subtle);
  padding-bottom: 6px;
}

.kv-list dt {
  color: var(--text-muted);
}

.kv-list dd {
  margin: 0;
  color: var(--text-primary);
  text-align: right;
  overflow-wrap: anywhere;
}

.session-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.session-row {
  display: grid;
  grid-template-columns: minmax(200px, 1.4fr) minmax(140px, 1fr) auto;
  align-items: center;
  gap: 14px;
  padding: 12px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
}

.session-info {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.session-info strong {
  display: block;
  font-size: 13px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.session-info small {
  display: block;
  font-size: 12px;
  color: var(--text-muted);
}

.session-progress {
  display: flex;
  align-items: center;
  gap: 10px;
}

.session-progress span {
  font-size: 12px;
  min-width: 36px;
  text-align: right;
  color: var(--text-secondary);
}

@media (max-width: 960px) {
  .upload-top-grid {
    grid-template-columns: 1fr;
  }
  .session-row {
    grid-template-columns: 1fr;
  }
}
</style>

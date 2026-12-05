<script setup lang="ts">
import {
  DownloadCloud,
  FolderOpen,
  Magnet,
  RefreshCw,
  Trash2,
  WandSparkles,
} from 'lucide-vue-next'
import { onMounted, ref } from 'vue'
import { ingestApi, offlineApi } from '../../api/endpoints'
import type { OfflineTask } from '../../api/types'
import StatusBadge from '../../components/StatusBadge.vue'
import { canWrite, openDirectoryPicker, pushToast, reportError } from '../../stores/app'
import { formatBytes, formatDateTime } from '../../utils/format'

const tasks = ref<OfflineTask[]>([])
const total = ref(0)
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

function statusTone(status: number): string {
  if (status === 2) return 'completed'
  if (status === 1) return 'running'
  if (status === -1) return 'failed'
  return 'info'
}

async function loadTasks() {
  loading.value = true
  try {
    const res = await offlineApi.list(page.value)
    tasks.value = res.tasks || []
    total.value = res.total || 0
    pageCount.value = Math.max(1, res.page_count || 1)
    quota.value = res.quota || 0
    defaultCID.value = res.default_cid || ''
    if (!targetCID.value && defaultCID.value) targetCID.value = defaultCID.value
  } catch (err) {
    reportError(err, '获取 115 离线任务失败')
  } finally {
    loading.value = false
  }
}

async function submitLinks() {
  if (!linkText.value.trim()) {
    pushToast('请粘贴磁力（magnet:）、ED2K 或直链地址（每行一条）', 'warn')
    return
  }
  submitting.value = true
  try {
    const res = await offlineApi.add({
      text: linkText.value.trim(),
      target_cid: targetCID.value.trim() || undefined,
    })
    linkText.value = ''
    pushToast(`已提交 ${res.submitted} 条 115 离线下载任务`, 'ok')
    page.value = 1
    await loadTasks()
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
    await loadTasks()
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
    await loadTasks()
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
  void loadTasks()
})
</script>

<template>
  <div class="offline-stack">
    <!-- Submit Offline Download Card -->
    <section class="card">
      <div class="card-header">
        <div>
          <span class="page-kicker">115 CLOUD OFFLINE DOWNLOAD</span>
          <h2 class="card-title">投递 115 离线下载（磁力 / ED2K / 直链）</h2>
          <p class="card-desc">支持批量粘贴磁力或电驴链接（每行一条），默认保存到 115 接收目录；手机端企微发磁力也会直达此处。</p>
        </div>
        <div class="page-actions">
          <span v-if="quota > 0" class="chip accent num">本月剩余配额 {{ quota }} 次</span>
          <button type="button" class="btn btn-sm" :disabled="!canWrite || organizing" @click="organizeInbox">
            <WandSparkles :size="13" /> {{ organizing ? '整理中…' : '整理接收目录' }}
          </button>
        </div>
      </div>

      <form class="offline-form" @submit.prevent="submitLinks">
        <label class="field">
          <span class="field-label">下载地址（支持 magnet:?xt=... / ed2k://... / http(s)://...，单次最多 30 条）</span>
          <textarea
            v-model="linkText"
            class="textarea mono"
            rows="3"
            placeholder="magnet:?xt=urn:btih:...&#10;ed2k://|file|..."
            :disabled="!canWrite"
          />
        </label>

        <div class="toolbar" style="margin-top: 10px">
          <div class="input-group" style="max-width: 340px; width: 100%">
            <input
              v-model="targetCID"
              class="input mono"
              placeholder="默认 115 接收目录 CID"
              :disabled="!canWrite"
            />
            <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="pickTargetDir">
              <FolderOpen :size="13" /> 选择目录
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

    <!-- Offline Task List -->
    <section class="card card-compact">
      <div class="toolbar" style="margin-bottom: 12px">
        <div style="display: flex; align-items: center; gap: 8px">
          <DownloadCloud :size="16" style="color: var(--accent)" />
          <strong>115 离线任务列表</strong>
          <span class="chip num">共 {{ total }} 项</span>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-sm" :disabled="!canWrite || loading" @click="clearTasks('completed')">
            清理已完成记录
          </button>
          <button type="button" class="btn btn-sm" :disabled="!canWrite || loading" @click="clearTasks('failed')">
            清理失败记录
          </button>
          <button type="button" class="btn btn-sm btn-icon" title="刷新列表" :disabled="loading" @click="loadTasks">
            <RefreshCw :size="14" :class="{ spin: loading }" />
          </button>
        </div>
      </div>

      <div v-if="tasks.length" class="offline-list">
        <article v-for="t in tasks" :key="t.info_hash" class="offline-row">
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
                  :class="{ danger: t.status === -1 }"
                  :style="{ width: `${Math.max(0, Math.min(100, t.percent || (t.status === 2 ? 100 : 0)))}%` }"
                />
              </div>
              <span class="num mono" style="font-size: 11.5px; color: var(--text-muted); min-width: 48px; text-align: right">
                {{ (t.status === 2 ? 100 : t.percent || 0).toFixed(1) }}%
              </span>
            </div>
            <div class="offline-meta">
              <span class="mono">{{ t.info_hash }}</span>
              <span v-if="t.added_at">· 添加于 {{ formatDateTime(t.added_at) }}</span>
              <span v-if="t.status === 1 && t.rate_download > 0" class="num">· {{ formatBytes(t.rate_download) }}/s</span>
              <span v-if="t.peers > 0" class="num">· {{ t.peers }} peers</span>
            </div>
          </div>

          <div class="offline-actions">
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

      <div v-else-if="!loading" class="empty-state">
        <DownloadCloud :size="24" />
        <strong>暂无 115 离线下载任务</strong>
        <span>在上方粘贴磁力或 ED2K 链接，或在企业微信对话框直接发送磁力链接即可秒离入库。</span>
      </div>

      <div v-if="pageCount > 1" class="pagination" style="margin-top: 12px">
        <span class="num">第 {{ page }} / {{ pageCount }} 页</span>
        <div class="pagination-controls">
          <button type="button" class="btn btn-sm" :disabled="page <= 1" @click="page--; loadTasks()">上一页</button>
          <button type="button" class="btn btn-sm" :disabled="page >= pageCount" @click="page++; loadTasks()">下一页</button>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.offline-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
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

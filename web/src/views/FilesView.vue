<script setup lang="ts">
import {
  Activity,
  ArrowLeft,
  ChevronRight,
  Cloud,
  Copy,
  File,
  FileCode,
  Folder,
  FolderInput,
  FolderPlus,
  HardDrive,
  Inbox,
  Library,
  Pencil,
  Play,
  RefreshCw,
  Search,
  Trash2,
  WandSparkles,
} from 'lucide-vue-next'
import { computed, onMounted, reactive, ref } from 'vue'
import { filesApi, organizeApi, playbackApi, settingsApi } from '../api/endpoints'
import type { DirectorySettings, PlaybackDiagnoseResult } from '../api/types'
import FileOpModal, { type FileOpAction, type FileOpRequest } from '../components/FileOpModal.vue'
import MatchCorrectionModal, { type MatchModalTarget } from '../components/MatchCorrectionModal.vue'
import PathChain from '../components/PathChain.vue'
import StatusBadge from '../components/StatusBadge.vue'
import { canWrite, pushToast, reportError } from '../stores/app'
import { formatBytes, formatDateTime } from '../utils/format'

type StorageView = 'pan' | 'pending' | 'output'

interface DisplayEntry {
  name: string
  path: string
  directory: boolean
  size: number
  updated: string
  symlink?: boolean
}

const view = ref<StorageView>('output')
const dirs = reactive<DirectorySettings>({
  inbox_cid: '',
  library_cid: '',
  strm_path: '/media/115-strm',
  pending_path: '/media/115-pending',
  gateway_url: '',
})

const panCID = ref('0')
const panCrumbs = ref<Array<{ id: string; name: string }>>([{ id: '0', name: '115 网盘根目录' }])
const localPath = ref('')
const entries = ref<DisplayEntry[]>([])
const loading = ref(false)
const filterText = ref('')

const selected = ref<DisplayEntry | null>(null)
const checkedPaths = ref<string[]>([])
const fileOp = ref<FileOpRequest | null>(null)
const matchTarget = ref<MatchModalTarget | null>(null)

// STRM preview + Playback diagnose state
const strmContent = ref('')
const strmLoading = ref(false)
const diagUA = ref('')
const diagCheckCDN = ref(false)
const diagBusy = ref(false)
const diagResult = ref<PlaybackDiagnoseResult | null>(null)
const diagError = ref('')

const uaPresets = [
  { label: '当前浏览器', value: '' },
  { label: 'Infuse', value: 'Infuse-Direct/7.8' },
  { label: 'VidHub', value: 'VidHub/1.6' },
  { label: 'mpv / Jellyfin', value: 'mpv 0.38.0' },
]

const filteredEntries = computed(() => {
  const q = filterText.value.trim().toLowerCase()
  return entries.value.filter(e => !q || e.name.toLowerCase().includes(q))
})

const localBreadcrumbs = computed(() => {
  if (!localPath.value) return []
  const parts = localPath.value.split('/').filter(Boolean)
  return parts.map((name, idx) => ({
    name,
    path: parts.slice(0, idx + 1).join('/'),
  }))
})

const canGoUp = computed(() => (view.value === 'pan' ? panCrumbs.value.length > 1 : Boolean(localPath.value)))

const locationLabel = computed(() => {
  if (view.value === 'pan') {
    const label = panCID.value === '0' ? '115网盘根目录' : panCID.value === dirs.inbox_cid ? '115接收目录' : panCID.value === dirs.library_cid ? '115分类目录' : panCrumbs.value[panCrumbs.value.length - 1]?.name || '115目录'
    return `${label} · CID: ${panCID.value}`
  }
  const base = view.value === 'pending' ? `本地 · 待整理STRM (${dirs.pending_path})` : `本地 · 刮削成品 (${dirs.strm_path})`
  return localPath.value ? `${base} / ${localPath.value}` : base
})

const isSelectedSTRM = computed(() => Boolean(selected.value && !selected.value.directory && selected.value.name.toLowerCase().endsWith('.strm') && view.value !== 'pan'))

async function loadDirectories() {
  try {
    const cfg = await settingsApi.getDirectories()
    Object.assign(dirs, cfg || {})
  } catch {
    // defaults remain valid
  }
}

async function loadEntries() {
  loading.value = true
  selected.value = null
  checkedPaths.value = []
  strmContent.value = ''
  diagResult.value = null
  diagError.value = ''
  try {
    if (view.value === 'pan') {
      const res = await filesApi.browse115(panCID.value)
      entries.value = (res.entries || []).map(item => ({
        name: item.name,
        path: item.id,
        directory: item.directory,
        size: item.size || 0,
        updated: formatDateTime(item.updated_at),
      }))
    } else {
      const res = await filesApi.browseSTRM(view.value, localPath.value)
      localPath.value = res.path || ''
      entries.value = (res.entries || []).map(item => ({
        name: item.name,
        path: item.path,
        directory: item.directory,
        size: item.size || 0,
        updated: formatDateTime(item.modified),
        symlink: item.symlink,
      }))
    }
  } catch (err) {
    entries.value = []
    reportError(err, '读取目录失败')
  } finally {
    loading.value = false
  }
}

function switchView(next: StorageView) {
  view.value = next
  filterText.value = ''
  if (next === 'pan') {
    panCID.value = '0'
    panCrumbs.value = [{ id: '0', name: '115 网盘根目录' }]
  } else {
    localPath.value = ''
  }
  void loadEntries()
}

function jumpPanRoot(cid: string, name: string) {
  view.value = 'pan'
  panCID.value = cid
  panCrumbs.value = cid === '0' ? [{ id: '0', name }] : [{ id: '0', name: '115 网盘根目录' }, { id: cid, name }]
  void loadEntries()
}

function enterFolder(entry: DisplayEntry) {
  if (!entry.directory) return
  if (view.value === 'pan') {
    panCID.value = entry.path
    panCrumbs.value.push({ id: entry.path, name: entry.name })
  } else {
    localPath.value = entry.path
  }
  void loadEntries()
}

function goUp() {
  if (!canGoUp.value) return
  if (view.value === 'pan') {
    panCrumbs.value.pop()
    panCID.value = panCrumbs.value[panCrumbs.value.length - 1]?.id || '0'
  } else {
    const parts = localPath.value.split('/').filter(Boolean)
    parts.pop()
    localPath.value = parts.join('/')
  }
  void loadEntries()
}

function jumpPanCrumb(idx: number) {
  panCrumbs.value = panCrumbs.value.slice(0, idx + 1)
  panCID.value = panCrumbs.value[idx].id
  void loadEntries()
}

function jumpLocalCrumb(path: string) {
  localPath.value = path
  void loadEntries()
}

async function selectEntry(entry: DisplayEntry) {
  selected.value = entry
  strmContent.value = ''
  diagResult.value = null
  diagError.value = ''
  if (!entry.directory && view.value !== 'pan' && entry.name.toLowerCase().endsWith('.strm')) {
    strmLoading.value = true
    try {
      const res = await filesApi.readSTRM(view.value, entry.path)
      strmContent.value = res.content || ''
    } catch (err) {
      reportError(err, '读取 STRM 内容失败')
    } finally {
      strmLoading.value = false
    }
  }
}

function toggleCheck(path: string) {
  if (checkedPaths.value.includes(path)) {
    checkedPaths.value = checkedPaths.value.filter(p => p !== path)
  } else {
    checkedPaths.value = [...checkedPaths.value, path]
  }
}

function startOp(action: FileOpAction) {
  const scope: FileOpRequest['scope'] = view.value === 'pan' ? '115' : view.value
  if (action === 'mkdir') {
    fileOp.value = {
      scope,
      action,
      paths: [view.value === 'pan' ? panCID.value : localPath.value],
      label: locationLabel.value,
    }
    return
  }
  const paths = checkedPaths.value.length ? checkedPaths.value : selected.value ? [selected.value.path] : []
  if (!paths.length) {
    pushToast('请先选择文件或目录', 'warn')
    return
  }
  const label = paths.length > 1 ? `已选 ${paths.length} 项` : selected.value?.name || paths[0]
  fileOp.value = { scope, action, paths, label }
}

async function runDiagnose() {
  if (!selected.value || view.value !== 'output') return
  diagBusy.value = true
  diagResult.value = null
  diagError.value = ''
  try {
    diagResult.value = await playbackApi.diagnose({
      path: selected.value.path,
      user_agent: diagUA.value.trim() || undefined,
      check_link: diagCheckCDN.value,
    })
  } catch (err) {
    diagError.value = err instanceof Error ? err.message : String(err)
  } finally {
    diagBusy.value = false
  }
}

async function triggerOrganizeSelected() {
  if (!selected.value || view.value === 'pan') return
  if (selected.value.directory) {
    try {
      await organizeApi.submitLocal(selected.value.path)
      pushToast(`已提交目录手动整理：${selected.value.name}`, 'ok')
    } catch (err) {
      reportError(err, '提交目录整理失败')
    }
    return
  }
  // Single STRM file: resolve remote_id via /api/v1/media to open fine-grained manual organize modal
  try {
    const ledger = await organizeApi.mediaLinks()
    const rootPrefix = (view.value === 'pending' ? dirs.pending_path : dirs.strm_path).replace(/\/+$/, '')
    const full = `${rootPrefix}/${selected.value.path.replace(/^\/+/, '')}`
    const link = (ledger.links || []).find(l => l.source_path === full || l.output_path === full)
    const media = !link ? (ledger.media || []).find(m => m.strm_path === full) : null
    const remoteId = link?.remote_id || media?.remote_id
    if (!remoteId) {
      pushToast('未在媒体台账中找到该 STRM 的远端关联，请先执行媒体库同步', 'warn')
      return
    }
    matchTarget.value = {
      mode: 'manual-single',
      title: selected.value.name,
      sourceName: selected.value.name,
      remoteIds: [remoteId],
      initialKind: link?.kind === 'tv' ? 'tv' : 'movie',
      initialTmdbId: link?.tmdb_id || 0,
    }
  } catch (err) {
    reportError(err, '读取媒体关联失败')
  }
}

onMounted(async () => {
  await loadDirectories()
  await loadEntries()
})
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div class="page-header-copy">
        <span class="page-kicker">STORAGE & PLAYBACK DIAGNOSTICS</span>
        <h1 class="page-title">目录管理与播放诊断</h1>
        <p class="page-subtitle">在 115 网盘、本地待整理与本地成品三套视图间无缝切换，支持安全文件预览与 STRM 302 单文件直链诊断。</p>
      </div>
      <div class="tab-bar" role="tablist">
        <button type="button" role="tab" class="tab-btn" :class="{ active: view === 'pan' }" @click="switchView('pan')">
          <Cloud :size="14" /> 115 网盘
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: view === 'pending' }" @click="switchView('pending')">
          <Inbox :size="14" /> 本地 · 待整理 STRM
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: view === 'output' }" @click="switchView('output')">
          <HardDrive :size="14" /> 本地 · 刮削成品
        </button>
      </div>
    </div>

    <div class="files-layout">
      <!-- Left Bookmarks & Location Sidebar -->
      <aside class="card card-compact files-aside">
        <span class="page-kicker">QUICK ROOTS</span>
        <template v-if="view === 'pan'">
          <button type="button" class="root-btn" :class="{ active: panCID === '0' }" @click="jumpPanRoot('0', '115 网盘根目录')">
            <Cloud :size="15" /> 网盘根目录 (CID 0)
          </button>
          <button
            type="button"
            class="root-btn"
            :class="{ active: Boolean(dirs.inbox_cid) && panCID === dirs.inbox_cid }"
            :disabled="!dirs.inbox_cid"
            @click="jumpPanRoot(dirs.inbox_cid, '115 接收目录')"
          >
            <Inbox :size="15" /> 接收目录
          </button>
          <button
            type="button"
            class="root-btn"
            :class="{ active: Boolean(dirs.library_cid) && panCID === dirs.library_cid }"
            :disabled="!dirs.library_cid"
            @click="jumpPanRoot(dirs.library_cid, '115 分类目录')"
          >
            <Library :size="15" /> 分类整理目录
          </button>
          <p class="field-help" style="margin-top: 8px">
            安全边界：仅 115 分类目录内支持重命名、移动、复制与关联删除；根目录与接收目录为只读浏览（可新建目录）。
          </p>
        </template>
        <template v-else>
          <button type="button" class="root-btn" :class="{ active: view === 'pending' && !localPath }" @click="switchView('pending')">
            <Inbox :size="15" /> 待整理 STRM 根目录
          </button>
          <button type="button" class="root-btn" :class="{ active: view === 'output' && !localPath }" @click="switchView('output')">
            <HardDrive :size="15" /> 刮削成品根目录
          </button>
          <p class="field-help" style="margin-top: 8px">
            选中成品目录内的 <code class="mono">.strm</code> 文件即可在右侧读取签名内容并执行单文件播放直链诊断。
          </p>
        </template>
      </aside>

      <!-- Center File Browser -->
      <section class="card card-compact files-main">
        <div class="toolbar">
          <div class="location-pill mono" aria-label="当前存储位置">{{ locationLabel }}</div>
          <div class="page-actions">
            <label class="search-box" style="max-width: 220px">
              <Search :size="13" />
              <input v-model="filterText" class="input" placeholder="筛选当前目录…" />
            </label>
            <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="startOp('mkdir')">
              <FolderPlus :size="13" /> 新建目录
            </button>
            <button type="button" class="btn btn-sm" :disabled="loading" @click="loadEntries">
              <RefreshCw :size="13" :class="{ spin: loading }" />
            </button>
          </div>
        </div>

        <!-- Breadcrumb -->
        <div class="crumb-bar">
          <button type="button" class="btn btn-ghost btn-sm" :disabled="!canGoUp" @click="goUp">
            <ArrowLeft :size="13" /> 上一级
          </button>
          <template v-if="view === 'pan'">
            <template v-for="(c, idx) in panCrumbs" :key="c.id + idx">
              <ChevronRight v-if="idx > 0" :size="12" style="color: var(--text-muted)" />
              <button type="button" class="crumb-btn" @click="jumpPanCrumb(idx)">{{ c.name }}</button>
            </template>
          </template>
          <template v-else>
            <button type="button" class="crumb-btn" @click="jumpLocalCrumb('')">
              {{ view === 'pending' ? '待整理根目录' : '成品根目录' }}
            </button>
            <template v-for="c in localBreadcrumbs" :key="c.path">
              <ChevronRight :size="12" style="color: var(--text-muted)" />
              <button type="button" class="crumb-btn" @click="jumpLocalCrumb(c.path)">{{ c.name }}</button>
            </template>
          </template>
        </div>

        <!-- Batch/Selection Action Strip -->
        <div v-if="checkedPaths.length || selected" class="selection-bar">
          <span>
            {{ checkedPaths.length ? `已勾选 ${checkedPaths.length} 项` : `已选：${selected?.name}` }}
          </span>
          <div class="page-actions">
            <button
              v-if="view !== 'pan' && selected"
              type="button"
              class="btn btn-primary btn-sm"
              :disabled="!canWrite"
              @click="triggerOrganizeSelected"
            >
              <WandSparkles :size="13" /> 整理 / 纠错
            </button>
            <button type="button" class="btn btn-sm" :disabled="!canWrite || checkedPaths.length > 1" @click="startOp('rename')">
              <Pencil :size="13" /> 重命名
            </button>
            <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="startOp('move')">
              <FolderInput :size="13" /> 移动
            </button>
            <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="startOp('copy')">
              <Copy :size="13" /> 复制
            </button>
            <button type="button" class="btn btn-danger btn-sm" :disabled="!canWrite" @click="startOp('delete')">
              <Trash2 :size="13" /> 删除
            </button>
          </div>
        </div>

        <!-- Entries List -->
        <div class="table-wrap" style="margin-top: 10px">
          <table class="data-table">
            <thead>
              <tr>
                <th style="width: 34px"></th>
                <th>名称</th>
                <th>大小</th>
                <th>更新时间</th>
                <th style="width: 68px"></th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="item in filteredEntries"
                :key="item.path || item.name"
                :class="{ 'row-active': selected?.path === item.path }"
                style="cursor: pointer"
                @click="selectEntry(item)"
                @dblclick="item.directory && enterFolder(item)"
              >
                <td @click.stop>
                  <input
                    type="checkbox"
                    :checked="checkedPaths.includes(item.path)"
                    :aria-label="`选择 ${item.name}`"
                    @change="toggleCheck(item.path)"
                  />
                </td>
                <td>
                  <div class="file-name-cell">
                    <Folder v-if="item.directory" :size="16" style="color: var(--accent); flex-shrink: 0" />
                    <FileCode v-else-if="item.name.toLowerCase().endsWith('.strm')" :size="16" style="color: var(--status-info); flex-shrink: 0" />
                    <File v-else :size="16" style="color: var(--text-muted); flex-shrink: 0" />
                    <span class="file-name-text">{{ item.name }}</span>
                    <span v-if="item.symlink" class="chip">软链</span>
                  </div>
                </td>
                <td class="num">{{ item.directory ? '-' : formatBytes(item.size) }}</td>
                <td class="num">{{ item.updated }}</td>
                <td @click.stop>
                  <button v-if="item.directory" type="button" class="btn btn-ghost btn-sm" @click="enterFolder(item)">
                    打开 <ChevronRight :size="13" />
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
          <div v-if="!filteredEntries.length && !loading" class="empty-state">
            <strong>当前目录为空或暂不可访问</strong>
          </div>
        </div>
      </section>

      <!-- Right Context Inspector & Playback Diagnostics -->
      <aside class="card card-compact files-inspector">
        <span class="page-kicker">INSPECTOR & DIAGNOSTICS</span>
        <template v-if="selected">
          <h3 class="card-title" style="margin-top: 6px; overflow-wrap: anywhere">{{ selected.name }}</h3>
          <div class="inspector-meta">
            <div><span>类型</span><strong>{{ selected.directory ? '目录' : '文件' }}</strong></div>
            <div><span>大小</span><strong class="num">{{ selected.directory ? '-' : formatBytes(selected.size) }}</strong></div>
            <div><span>标识 / 路径</span><strong class="mono">{{ selected.path }}</strong></div>
            <div><span>更新时间</span><strong class="num">{{ selected.updated }}</strong></div>
          </div>

          <!-- STRM Content Preview -->
          <div v-if="isSelectedSTRM" class="inspector-block">
            <strong>STRM 签名内容</strong>
            <div v-if="strmLoading" class="field-help">正在读取 STRM…</div>
            <PathChain v-else :value="strmContent" placeholder="内容为空" copyable />
          </div>

          <!-- Single-File Direct Playback Diagnostics (for output STRM) -->
          <div v-if="isSelectedSTRM && view === 'output'" class="inspector-block">
            <div style="display: flex; align-items: center; gap: 6px">
              <Activity :size="15" style="color: var(--accent)" />
              <strong>单文件原片直链播放诊断</strong>
            </div>
            <p class="field-help">验证 STRM 签名、媒体台账、115 取链及可选服务器出口 CDN Range 检查。</p>

            <div class="pill-row">
              <button
                v-for="p in uaPresets"
                :key="p.label"
                type="button"
                class="pill"
                :class="{ active: diagUA === p.value }"
                @click="diagUA = p.value"
              >
                {{ p.label }}
              </button>
            </div>

            <label class="field">
              <span class="field-label">模拟客户端 User-Agent（留空使用当前浏览器）</span>
              <input v-model="diagUA" class="input mono" placeholder="默认使用当前浏览器 UA" />
            </label>

            <label class="check-label">
              <input v-model="diagCheckCDN" type="checkbox" />
              检查 CDN 连通性（发送 Range: bytes=0-0 轻量探测）
            </label>

            <button type="button" class="btn btn-primary btn-sm" :disabled="diagBusy" @click="runDiagnose">
              <RefreshCw v-if="diagBusy" :size="13" class="spin" />
              <Play v-else :size="13" />
              {{ diagBusy ? '诊断中…' : '开始诊断' }}
            </button>

            <div v-if="diagError" class="callout danger">{{ diagError }}</div>

            <div v-if="diagResult" class="diag-card">
              <div style="display: flex; align-items: center; justify-content: space-between; gap: 8px">
                <strong>诊断结果</strong>
                <StatusBadge
                  :status="diagResult.ok ? 'completed' : 'failed'"
                  :label="diagResult.ok ? '链路可用' : `失败阶段: ${diagResult.stage || 'unknown'}`"
                />
              </div>
              <div v-if="diagResult.error" class="field-help" style="color: var(--status-danger)">{{ diagResult.error }}</div>
              <dl class="diag-kv">
                <div v-if="diagResult.media_id"><dt>媒体 ID</dt><dd class="mono">{{ diagResult.media_id }}</dd></div>
                <div v-if="diagResult.cache_status"><dt>缓存状态</dt><dd>{{ diagResult.cache_status }}</dd></div>
                <div v-if="diagResult.attempts !== undefined"><dt>取链次数</dt><dd class="num">{{ diagResult.attempts }}</dd></div>
                <div v-if="diagResult.cdn_host"><dt>CDN 主机</dt><dd class="mono">{{ diagResult.cdn_host }}</dd></div>
                <div v-if="diagResult.cdn_status"><dt>CDN HTTP</dt><dd class="num">{{ diagResult.cdn_status }}</dd></div>
                <div v-if="diagResult.elapsed_ms !== undefined"><dt>耗时</dt><dd class="num">{{ diagResult.elapsed_ms }} ms</dd></div>
              </dl>
              <small class="field-help">注：CDN 探测由服务端出口发起，不能替代真实外网播放器解码验收。</small>
            </div>
          </div>
        </template>
        <div v-else class="empty-state">
          <FileCode :size="22" />
          <strong>点击左侧文件或目录查看属性</strong>
          <span>选择成品 STRM 后可直接在此执行 302 直链诊断。</span>
        </div>
      </aside>
    </div>

    <FileOpModal :request="fileOp" @close="fileOp = null" @done="loadEntries" />
    <MatchCorrectionModal :target="matchTarget" @close="matchTarget = null" @done="loadEntries" />
  </div>
</template>

<style scoped>
.files-layout {
  display: grid;
  grid-template-columns: 220px minmax(0, 1fr) 330px;
  gap: 14px;
  align-items: start;
}

.files-aside,
.files-inspector {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.root-btn {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 9px 10px;
  border: 1px solid transparent;
  border-radius: 7px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 13px;
  font-weight: 600;
  text-align: left;
}

.root-btn:hover:not(:disabled) {
  background: var(--bg-elevated);
  color: var(--text-primary);
}

.root-btn.active {
  background: var(--accent-soft);
  border-color: var(--accent-border);
  color: var(--accent);
}

.location-pill {
  padding: 5px 10px;
  border-radius: 6px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  font-size: 12px;
  color: var(--text-secondary);
  overflow-wrap: anywhere;
}

.crumb-bar {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-wrap: wrap;
  margin-top: 10px;
  padding: 6px 0;
  border-top: 1px solid var(--border-subtle);
}

.crumb-btn {
  border: 0;
  background: transparent;
  color: var(--accent);
  font-size: 12px;
  font-weight: 600;
  padding: 2px 4px;
  border-radius: 4px;
}

.crumb-btn:hover {
  background: var(--accent-soft);
}

.selection-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  margin-top: 8px;
  padding: 10px 12px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--accent-border);
  background: var(--accent-soft);
  font-size: 13px;
}

.file-name-cell {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.file-name-text {
  overflow-wrap: anywhere;
  font-weight: 550;
}

.inspector-meta {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 10px 0;
  border-top: 1px solid var(--border-subtle);
  border-bottom: 1px solid var(--border-subtle);
}

.inspector-meta > div {
  display: flex;
  justify-content: space-between;
  gap: 10px;
  font-size: 12px;
}

.inspector-meta span {
  color: var(--text-muted);
  flex-shrink: 0;
}

.inspector-meta strong {
  text-align: right;
  overflow-wrap: anywhere;
}

.inspector-block {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding-top: 6px;
}

.check-label {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 12px;
  color: var(--text-primary);
}

.diag-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
}

.diag-kv {
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: 5px;
  font-size: 12px;
}

.diag-kv > div {
  display: flex;
  justify-content: space-between;
  gap: 8px;
}

.diag-kv dt {
  color: var(--text-muted);
}

.diag-kv dd {
  margin: 0;
  text-align: right;
  overflow-wrap: anywhere;
}

@media (max-width: 1240px) {
  .files-layout {
    grid-template-columns: 200px minmax(0, 1fr);
  }
  .files-inspector {
    grid-column: 1 / -1;
  }
}

@media (max-width: 820px) {
  .files-layout {
    grid-template-columns: 1fr;
  }
}
</style>

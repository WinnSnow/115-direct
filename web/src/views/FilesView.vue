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
  Wifi,
} from 'lucide-vue-next'
import { computed, onMounted, reactive, ref } from 'vue'
import { filesApi, organizeApi, playbackApi, settingsApi } from '../api/endpoints'
import type { DirectorySettings, OrganizationRecord, PlaybackDiagnoseResult } from '../api/types'
import FileOpModal, { type FileOpAction, type FileOpRequest } from '../components/FileOpModal.vue'
import MatchCorrectionModal, { type MatchModalTarget } from '../components/MatchCorrectionModal.vue'
import PathChain from '../components/PathChain.vue'
import StatusBadge from '../components/StatusBadge.vue'
import { navigateTo } from '../router'
import { canWrite, isAdmin, pushToast, reportError } from '../stores/app'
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

// STRM preview + Always-visible Playback Diagnostics state
const strmContent = ref('')
const strmLoading = ref(false)
const diagPath = ref('')
const diagUA = ref('')
const diagCheckCDN = ref(true)
const diagBusy = ref(false)
const diagResult = ref<PlaybackDiagnoseResult | null>(null)
const diagError = ref('')
const recentSTRMs = ref<Array<{ label: string; relPath: string }>>([])
const directProbeBusy = ref(false)
const directProbeInfo = ref('')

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
    const label =
      panCID.value === '0'
        ? '115 网盘根目录'
        : panCID.value === dirs.inbox_cid
          ? '115 接收目录'
          : panCID.value === dirs.library_cid
            ? '115 分类目录'
            : panCrumbs.value[panCrumbs.value.length - 1]?.name || '115 目录'
    return `${label} · CID: ${panCID.value}`
  }
  const base = view.value === 'pending' ? dirs.pending_path : dirs.strm_path
  return localPath.value ? `${base}/${localPath.value}` : base
})

const isSelectedSTRM = computed(() =>
  Boolean(selected.value && !selected.value.directory && selected.value.name.toLowerCase().endsWith('.strm') && view.value !== 'pan'),
)

const diagReady = computed(() => Boolean(diagResult.value?.redirect_ready))

function cacheLabel(c?: string): string {
  if (!c) return '-'
  const map: Record<string, string> = { hit: '命中缓存', fresh: '实时签发', miss: '实时签发', refreshed: '已刷新' }
  return map[c] || c
}

function toRelativeSTRMPath(fullPath: string): string {
  const root = (dirs.strm_path || '').replace(/\/+$/, '')
  if (root && fullPath.startsWith(root + '/')) {
    return fullPath.slice(root.length + 1)
  }
  return fullPath.replace(/^\/+/, '')
}

async function loadDirectories() {
  try {
    const cfg = await settingsApi.getDirectories()
    Object.assign(dirs, cfg || {})
  } catch {
    // defaults remain valid
  }
}

async function loadRecentSTRMs() {
  try {
    const res = await organizeApi.records({ limit: 15, offset: 0 })
    const items = (res.items || []).filter((r: OrganizationRecord) => Boolean(r.output_path && r.output_path.toLowerCase().endsWith('.strm')))
    recentSTRMs.value = items.map(r => {
      const rel = toRelativeSTRMPath(r.output_path || '')
      const base = rel.split('/').pop() || r.name
      return { label: base, relPath: rel }
    })
    if (!diagPath.value && recentSTRMs.value.length > 0) {
      diagPath.value = recentSTRMs.value[0].relPath
    }
  } catch {
    // non-fatal
  }
}

async function loadEntries() {
  loading.value = true
  selected.value = null
  checkedPaths.value = []
  strmContent.value = ''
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

function onRowClick(entry: DisplayEntry) {
  if (entry.directory) {
    enterFolder(entry)
  } else {
    void selectEntry(entry)
  }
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
    if (view.value === 'output') {
      diagPath.value = entry.path
    }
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

async function diagnoseEntryNow(entry: DisplayEntry) {
  await selectEntry(entry)
  if (view.value === 'output' && !entry.directory && entry.name.toLowerCase().endsWith('.strm')) {
    await runDiagnose()
  }
}

function toggleCheck(path: string) {
  if (checkedPaths.value.includes(path)) {
    checkedPaths.value = checkedPaths.value.filter(p => p !== path)
  } else {
    checkedPaths.value = [...checkedPaths.value, path]
  }
}

function startOp(action: FileOpAction, entry?: DisplayEntry) {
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
  if (entry) {
    fileOp.value = { scope, action, paths: [entry.path], label: entry.name }
    return
  }
  const paths = checkedPaths.value.length ? checkedPaths.value : selected.value ? [selected.value.path] : []
  if (!paths.length) {
    pushToast('请先勾选文件或目录', 'warn')
    return
  }
  const label = paths.length > 1 ? `已选 ${paths.length} 项` : selected.value?.name || paths[0]
  fileOp.value = { scope, action, paths, label }
}

async function runDiagnose() {
  const target = diagPath.value.trim()
  if (!target) {
    pushToast('请先选择成品 STRM 文件或在右侧选择近期 STRM', 'warn')
    return
  }
  diagBusy.value = true
  diagResult.value = null
  diagError.value = ''
  const started = performance.now()
  try {
    const res = await playbackApi.diagnose({
      path: target,
      user_agent: diagUA.value.trim() || undefined,
      check_link: diagCheckCDN.value,
    })
    if (res.elapsed_ms === undefined) {
      res.elapsed_ms = Math.round(performance.now() - started)
    }
    diagResult.value = res
  } catch (err) {
    diagError.value = err instanceof Error ? err.message : String(err)
  } finally {
    diagBusy.value = false
  }
}

async function runQuickDirectProbe() {
  directProbeBusy.value = true
  directProbeInfo.value = ''
  try {
    const res = await settingsApi.testProxy('pan_direct')
    directProbeInfo.value = `115 直链签名正常（HTTP ${res.status} · ${res.elapsed_ms} ms）`
    pushToast(directProbeInfo.value, 'ok')
  } catch (err) {
    directProbeInfo.value = err instanceof Error ? err.message : String(err)
    reportError(err, '115 直链快速体检失败')
  } finally {
    directProbeBusy.value = false
  }
}

async function triggerOrganizeItem(entry: DisplayEntry) {
  if (view.value === 'pan') return
  if (entry.directory) {
    try {
      await organizeApi.submitLocal(entry.path)
      pushToast(`已提交目录手动整理：${entry.name}`, 'ok')
    } catch (err) {
      reportError(err, '提交目录整理失败')
    }
    return
  }
  try {
    const ledger = await organizeApi.mediaLinks()
    const rootPrefix = (view.value === 'pending' ? dirs.pending_path : dirs.strm_path).replace(/\/+$/, '')
    const full = `${rootPrefix}/${entry.path.replace(/^\/+/, '')}`
    const link = (ledger.links || []).find(l => l.source_path === full || l.output_path === full)
    const media = !link ? (ledger.media || []).find(m => m.strm_path === full) : null
    const remoteId = link?.remote_id || media?.remote_id
    if (!remoteId) {
      pushToast('未在媒体台账中找到该 STRM 的远端关联，请先执行媒体库同步', 'warn')
      return
    }
    matchTarget.value = {
      mode: 'manual-single',
      title: entry.name,
      sourceName: entry.name,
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
  await Promise.all([loadEntries(), loadRecentSTRMs()])
})
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div class="page-header-copy">
        <span class="page-kicker">STORAGE &amp; PLAYBACK DIAGNOSTICS</span>
        <h1 class="page-title">目录管理与播放诊断</h1>
        <p class="page-subtitle">单击文件夹直接进入，鼠标悬停行尾弹出操作菜单；右侧常驻单文件 302 播放直链诊断。</p>
      </div>
      <div class="tab-bar" role="tablist">
        <button type="button" role="tab" class="tab-btn" :class="{ active: view === 'output' }" @click="switchView('output')">
          <HardDrive :size="14" /> 本地 · 刮削成品
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: view === 'pending' }" @click="switchView('pending')">
          <Inbox :size="14" /> 本地 · 待整理 STRM
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: view === 'pan' }" @click="switchView('pan')">
          <Cloud :size="14" /> 115 网盘
        </button>
      </div>
    </div>

    <!-- Clean 2-Column Layout: Spacious File Explorer + Right 302 Diagnostics Workbench -->
    <div class="files-layout">
      <!-- Left / Main File Explorer -->
      <section class="card card-compact files-main">
        <!-- Quick Pan Root Pills (only in 115 view) + Search & Actions -->
        <div class="toolbar">
          <div class="left-tools">
            <template v-if="view === 'pan'">
              <div class="pill-row">
                <button type="button" class="pill" :class="{ active: panCID === '0' }" @click="jumpPanRoot('0', '115 网盘根目录')">
                  <Cloud :size="12" /> 根目录
                </button>
                <button
                  type="button"
                  class="pill"
                  :class="{ active: Boolean(dirs.inbox_cid) && panCID === dirs.inbox_cid }"
                  :disabled="!dirs.inbox_cid"
                  @click="jumpPanRoot(dirs.inbox_cid, '115 接收目录')"
                >
                  <Inbox :size="12" /> 接收目录
                </button>
                <button
                  type="button"
                  class="pill"
                  :class="{ active: Boolean(dirs.library_cid) && panCID === dirs.library_cid }"
                  :disabled="!dirs.library_cid"
                  @click="jumpPanRoot(dirs.library_cid, '115 分类目录')"
                >
                  <Library :size="12" /> 分类目录
                </button>
              </div>
            </template>
            <div v-else class="location-pill mono" :title="locationLabel">{{ locationLabel }}</div>
          </div>

          <div class="page-actions">
            <label class="search-box" style="max-width: 210px">
              <Search :size="13" />
              <input v-model="filterText" class="input" placeholder="筛选当前目录…" />
            </label>
            <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="startOp('mkdir')">
              <FolderPlus :size="13" /> 新建目录
            </button>
            <button type="button" class="btn btn-sm btn-icon" title="刷新目录" :disabled="loading" @click="loadEntries">
              <RefreshCw :size="14" :class="{ spin: loading }" />
            </button>
          </div>
        </div>

        <!-- Breadcrumb Bar -->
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
              {{ view === 'pending' ? '待整理根目录' : '刮削成品根目录' }}
            </button>
            <template v-for="c in localBreadcrumbs" :key="c.path">
              <ChevronRight :size="12" style="color: var(--text-muted)" />
              <button type="button" class="crumb-btn" @click="jumpLocalCrumb(c.path)">{{ c.name }}</button>
            </template>
          </template>
          <span class="crumb-count num">共 {{ filteredEntries.length }} 项</span>
        </div>

        <!-- Batch Action Strip (only shown when checkboxes are ticked) -->
        <div v-if="checkedPaths.length > 0" class="selection-bar">
          <span>已勾选 <strong>{{ checkedPaths.length }}</strong> 项</span>
          <div class="page-actions">
            <button type="button" class="btn btn-sm" :disabled="!canWrite || checkedPaths.length > 1" @click="startOp('rename')">
              <Pencil :size="13" /> 重命名
            </button>
            <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="startOp('move')">
              <FolderInput :size="13" /> 批量移动
            </button>
            <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="startOp('copy')">
              <Copy :size="13" /> 批量复制
            </button>
            <button type="button" class="btn btn-danger btn-sm" :disabled="!canWrite" @click="startOp('delete')">
              <Trash2 :size="13" /> 批量删除
            </button>
            <button type="button" class="btn btn-ghost btn-sm" @click="checkedPaths = []">取消勾选</button>
          </div>
        </div>

        <!-- Clean Flex File List (Hover-overlaid right actions -> ZERO squeezing or overflow!) -->
        <div class="file-list-box">
          <div class="file-list-head">
            <span class="col-chk"></span>
            <span class="col-name">名称（单击文件夹直接进入）</span>
            <span class="col-size">大小</span>
            <span class="col-time">更新时间</span>
          </div>

          <div v-if="filteredEntries.length" class="file-list-body">
            <div
              v-for="item in filteredEntries"
              :key="item.path || item.name"
              class="file-row"
              :class="{ 'row-active': selected?.path === item.path, 'is-dir': item.directory }"
              @click="onRowClick(item)"
            >
              <div class="col-chk" @click.stop>
                <input
                  type="checkbox"
                  :checked="checkedPaths.includes(item.path)"
                  :aria-label="`选择 ${item.name}`"
                  @change="toggleCheck(item.path)"
                />
              </div>

              <div class="col-name">
                <Folder v-if="item.directory" :size="17" class="ic-dir" />
                <FileCode v-else-if="item.name.toLowerCase().endsWith('.strm')" :size="17" class="ic-strm" />
                <File v-else :size="16" class="ic-file" />
                <span class="file-name-text" :title="item.name">{{ item.name }}</span>
                <span v-if="item.symlink" class="chip">软链</span>
              </div>

              <div class="col-size num">{{ item.directory ? '-' : formatBytes(item.size) }}</div>
              <div class="col-time num">{{ item.updated }}</div>

              <!-- Hover-revealed floating action bar cleanly overlaid on right edge -->
              <div class="row-hover-bar" @click.stop>
                <button
                  v-if="view === 'output' && !item.directory && item.name.toLowerCase().endsWith('.strm')"
                  type="button"
                  class="row-act primary"
                  title="执行 302 播放诊断"
                  @click="diagnoseEntryNow(item)"
                >
                  <Play :size="12" /> 诊断
                </button>
                <button
                  v-if="view !== 'pan'"
                  type="button"
                  class="row-act accent"
                  title="整理 / 纠错"
                  :disabled="!canWrite"
                  @click="triggerOrganizeItem(item)"
                >
                  <WandSparkles :size="12" /> 整理/纠错
                </button>
                <button
                  type="button"
                  class="row-act"
                  title="重命名"
                  :disabled="!canWrite"
                  @click="startOp('rename', item)"
                >
                  <Pencil :size="12" /> 重命名
                </button>
                <button
                  type="button"
                  class="row-act"
                  title="移动"
                  :disabled="!canWrite"
                  @click="startOp('move', item)"
                >
                  <FolderInput :size="12" /> 移动
                </button>
                <button
                  type="button"
                  class="row-act"
                  title="复制"
                  :disabled="!canWrite"
                  @click="startOp('copy', item)"
                >
                  <Copy :size="12" /> 复制
                </button>
                <button
                  type="button"
                  class="row-act danger"
                  title="删除"
                  :disabled="!canWrite"
                  @click="startOp('delete', item)"
                >
                  <Trash2 :size="12" /> 删除
                </button>
              </div>
            </div>
          </div>

          <div v-else-if="!loading" class="empty-state">
            <strong>当前目录为空或暂不可访问</strong>
          </div>
        </div>
      </section>

      <!-- Right Always-Visible 302 Playback Diagnostics & Inspector -->
      <aside class="card card-compact files-inspector">
        <div class="diag-workbench">
          <div class="diag-head">
            <div>
              <span class="page-kicker">302 PLAYBACK DIAGNOSTICS</span>
              <h2 class="card-title" style="margin-top: 2px; display: flex; align-items: center; gap: 6px">
                <Activity :size="16" style="color: var(--accent)" />
                单文件 302 播放诊断
              </h2>
            </div>
            <button
              v-if="isAdmin"
              type="button"
              class="btn btn-sm"
              title="直接抽检媒体库第一条有效影片的 115 直链签名"
              :disabled="directProbeBusy"
              @click="runQuickDirectProbe"
            >
              <Wifi :size="12" :class="{ spin: directProbeBusy }" /> 快速体检
            </button>
          </div>

          <p class="field-help">
            点击左侧任意成品 <code class="mono">.strm</code>，或从下方选择近期 STRM 文件，即可验证签名、115 取链与 CDN Range 206 支持。
          </p>

          <div v-if="directProbeInfo" class="callout ok" style="padding: 9px 11px; font-size: 12px">
            <span>{{ directProbeInfo }}</span>
          </div>

          <label v-if="recentSTRMs.length" class="field">
            <span class="field-label">快速选择近期成品 STRM</span>
            <select
              class="select"
              :value="recentSTRMs.some(r => r.relPath === diagPath) ? diagPath : ''"
              @change="diagPath = ($event.target as HTMLSelectElement).value"
            >
              <option value="" disabled>选择一个近期 STRM 文件…</option>
              <option v-for="r in recentSTRMs" :key="r.relPath" :value="r.relPath">{{ r.label }}</option>
            </select>
          </label>

          <label class="field">
            <span class="field-label">成品 STRM 相对路径</span>
            <input
              v-model="diagPath"
              class="input mono"
              placeholder="例如 电视剧/国漫/沧元图 (2023)/Season 01/xxx.strm"
            />
          </label>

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
            <span class="field-label">模拟客户端 User-Agent（可选）</span>
            <input v-model="diagUA" class="input mono" placeholder="留空默认使用当前浏览器 UA" />
          </label>

          <label class="check-label">
            <input v-model="diagCheckCDN" type="checkbox" />
            同时检查 CDN 连通性（Range: bytes=0-0 轻量探测）
          </label>

          <div class="page-actions">
            <button type="button" class="btn btn-primary btn-sm" style="flex: 1" :disabled="diagBusy || !diagPath.trim()" @click="runDiagnose">
              <RefreshCw v-if="diagBusy" :size="13" class="spin" />
              <Play v-else :size="13" />
              {{ diagBusy ? '正在诊断链路…' : '开始 302 播放诊断' }}
            </button>
            <button type="button" class="btn btn-sm" @click="navigateTo('observability', 'playback')">
              播放事件
            </button>
          </div>

          <div v-if="diagError" class="callout danger">{{ diagError }}</div>

          <div v-if="diagResult" class="diag-card" :class="diagReady ? 'ok' : 'fail'">
            <div style="display: flex; align-items: center; justify-content: space-between; gap: 8px">
              <strong>诊断结果</strong>
              <StatusBadge
                :status="diagReady ? 'completed' : 'failed'"
                :label="diagReady ? '302 链路可用' : `失败阶段: ${diagResult.stage || 'unknown'}`"
              />
            </div>
            <div v-if="diagResult.error" class="field-help" style="color: var(--status-danger)">{{ diagResult.error }}</div>
            <dl class="diag-kv">
              <div v-if="diagResult.name"><dt>影片文件</dt><dd>{{ diagResult.name }}</dd></div>
              <div v-if="diagResult.media_id"><dt>媒体 ID</dt><dd class="mono">{{ diagResult.media_id }}</dd></div>
              <div v-if="diagResult.client"><dt>客户端标识</dt><dd>{{ diagResult.client }}</dd></div>
              <div v-if="diagResult.cache"><dt>直链缓存</dt><dd>{{ cacheLabel(diagResult.cache) }}</dd></div>
              <div v-if="diagResult.attempts !== undefined"><dt>取链次数</dt><dd class="num">{{ diagResult.attempts }}</dd></div>
              <div v-if="diagResult.cdn_host"><dt>CDN 主机</dt><dd class="mono">{{ diagResult.cdn_host }}</dd></div>
              <div v-if="diagResult.probe_status"><dt>CDN Range</dt><dd class="num">HTTP {{ diagResult.probe_status }}{{ diagResult.probe_status === 206 ? ' (支持拖拽)' : '' }}</dd></div>
              <div v-if="diagResult.elapsed_ms !== undefined"><dt>诊断耗时</dt><dd class="num">{{ diagResult.elapsed_ms }} ms</dd></div>
            </dl>
            <small class="field-help">注：CDN 探测由服务端出口发起，实际解码播放仍以客户端为准。</small>
          </div>
        </div>

        <!-- Selected File Metadata & STRM Content Inspector -->
        <div v-if="selected" class="inspector-file-box">
          <span class="page-kicker">SELECTED FILE</span>
          <h3 class="card-title" style="margin-top: 4px; overflow-wrap: anywhere">{{ selected.name }}</h3>
          <div class="inspector-meta">
            <div><span>大小</span><strong class="num">{{ formatBytes(selected.size) }}</strong></div>
            <div><span>路径</span><strong class="mono">{{ selected.path }}</strong></div>
            <div><span>更新时间</span><strong class="num">{{ selected.updated }}</strong></div>
          </div>

          <div v-if="isSelectedSTRM" class="inspector-block">
            <strong>STRM 签名内容</strong>
            <div v-if="strmLoading" class="field-help">正在读取 STRM…</div>
            <PathChain v-else :value="strmContent" placeholder="内容为空" copyable />
          </div>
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
  grid-template-columns: minmax(0, 1fr) 368px;
  gap: 16px;
  align-items: start;
}

.files-main {
  min-width: 0;
}

.files-inspector {
  position: sticky;
  top: calc(var(--topbar-height) + 28px);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.left-tools {
  min-width: 0;
  flex: 1;
}

.location-pill {
  display: inline-block;
  max-width: 100%;
  padding: 5px 10px;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  font-size: 12px;
  color: var(--text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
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
  font-size: 12.5px;
  font-weight: 600;
  padding: 2px 6px;
  border-radius: 6px;
}

.crumb-btn:hover {
  background: var(--accent-soft);
}

.crumb-count {
  margin-left: auto;
  font-size: 12px;
  color: var(--text-muted);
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

/* Clean Flex File List */
.file-list-box {
  margin-top: 10px;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: var(--bg-elevated);
  overflow: hidden;
}

.file-list-head {
  display: grid;
  grid-template-columns: 36px minmax(0, 1fr) 84px 140px;
  align-items: center;
  gap: 10px;
  padding: 10px 14px;
  background: var(--bg-inset);
  border-bottom: 1px solid var(--border-subtle);
  font-size: 12px;
  font-weight: 650;
  color: var(--text-secondary);
}

.file-list-body {
  display: flex;
  flex-direction: column;
}

.file-row {
  position: relative;
  display: grid;
  grid-template-columns: 36px minmax(0, 1fr) 84px 140px;
  align-items: center;
  gap: 10px;
  min-height: 46px;
  padding: 8px 14px;
  border-bottom: 1px solid var(--border-subtle);
  cursor: pointer;
  transition: background 0.12s ease;
}

.file-row:last-child {
  border-bottom: 0;
}

.file-row:hover {
  background: var(--bg-surface);
}

.file-row.row-active {
  background: var(--accent-soft);
}

.col-chk {
  display: flex;
  align-items: center;
  justify-content: center;
}

.col-name {
  display: flex;
  align-items: center;
  gap: 9px;
  min-width: 0;
}

.ic-dir { color: var(--accent); flex-shrink: 0; }
.ic-strm { color: var(--status-info); flex-shrink: 0; }
.ic-file { color: var(--text-muted); flex-shrink: 0; }

.file-name-text {
  font-size: 13.5px;
  font-weight: 550;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.file-row.is-dir:hover .file-name-text {
  color: var(--accent);
}

.col-size,
.col-time {
  font-size: 12px;
  color: var(--text-muted);
  text-align: right;
  white-space: nowrap;
  transition: opacity 0.12s ease;
}

/* Hover-overlaid right-aligned action toolbar (zero layout shift!) */
.row-hover-bar {
  position: absolute;
  right: 12px;
  top: 50%;
  transform: translateY(-50%);
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 6px;
  border-radius: 10px;
  background: var(--bg-surface-solid);
  border: 1px solid var(--border-subtle);
  box-shadow: var(--shadow-sm);
  opacity: 0;
  pointer-events: none;
  transition: opacity 0.14s ease;
  z-index: 3;
}

.file-row:hover .col-size,
.file-row:hover .col-time,
.file-row:focus-within .col-size,
.file-row:focus-within .col-time {
  opacity: 0;
}

.file-row:hover .row-hover-bar,
.file-row:focus-within .row-hover-bar {
  opacity: 1;
  pointer-events: auto;
}

.row-act {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 27px;
  padding: 0 9px;
  border-radius: 7px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
}

.row-act:hover:not(:disabled) {
  border-color: var(--accent);
  color: var(--accent);
}

.row-act.primary {
  border-color: transparent;
  background: var(--accent-grad);
  color: #ffffff;
}

.row-act.primary:hover:not(:disabled) {
  color: #ffffff;
  filter: brightness(1.06);
}

.row-act.accent {
  border-color: var(--accent-border);
  background: var(--accent-soft);
  color: var(--accent);
}

.row-act.danger {
  border-color: rgba(239, 68, 68, 0.32);
  background: var(--status-danger-bg);
  color: var(--status-danger);
}

/* Diagnostics Workbench */
.diag-workbench {
  display: flex;
  flex-direction: column;
  gap: 11px;
}

.diag-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}

.inspector-file-box {
  margin-top: 6px;
  padding-top: 12px;
  border-top: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.inspector-meta {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 8px 0;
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
  gap: 8px;
  padding-top: 4px;
}

.check-label {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 12px;
  color: var(--text-primary);
  cursor: pointer;
}

.diag-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.diag-card.ok {
  border-color: rgba(16, 185, 129, 0.36);
}

.diag-card.fail {
  border-color: rgba(239, 68, 68, 0.36);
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
  flex-shrink: 0;
}

.diag-kv dd {
  margin: 0;
  text-align: right;
  overflow-wrap: anywhere;
}

@media (max-width: 1120px) {
  .files-layout {
    grid-template-columns: 1fr;
  }
  .files-inspector {
    position: static;
  }
}

@media (hover: none), (max-width: 768px) {
  .file-list-head {
    grid-template-columns: 32px minmax(0, 1fr);
  }
  .file-list-head .col-size,
  .file-list-head .col-time {
    display: none;
  }
  .file-row {
    grid-template-columns: 32px minmax(0, 1fr);
    row-gap: 6px;
  }
  .file-row .col-size,
  .file-row .col-time {
    display: none;
  }
  .row-hover-bar {
    position: static;
    transform: none;
    grid-column: 2;
    opacity: 1;
    pointer-events: auto;
    flex-wrap: wrap;
    background: transparent;
    border: 0;
    box-shadow: none;
    padding: 0;
  }
}
</style>

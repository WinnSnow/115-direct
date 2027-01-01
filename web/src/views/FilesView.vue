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
  Radio,
  RefreshCw,
  Search,
  Server,
  Share2,
  ShieldCheck,
  Sparkles,
  Trash2,
  WandSparkles,
  Wifi,
  Wrench,
  X,
} from 'lucide-vue-next'
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { filesApi, ingestApi, organizeApi, panApi, playbackApi, settingsApi } from '../api/endpoints'
import type { DirectorySettings, OrganizationRecord, PlaybackDiagnoseResult, RescrapeSelection } from '../api/types'
import FileOpModal, { type FileOpAction, type FileOpRequest } from '../components/FileOpModal.vue'
import ListPager from '../components/ListPager.vue'
import { useDirectoryPage } from '../utils/directory'
import MatchCorrectionModal, { type MatchModalTarget } from '../components/MatchCorrectionModal.vue'
import PathChain from '../components/PathChain.vue'
import RescrapeModal from '../components/RescrapeModal.vue'
import ShareLinkModal, { type ShareLinkTarget } from '../components/ShareLinkModal.vue'
import StatusBadge from '../components/StatusBadge.vue'
import { navigateTo, route } from '../router'
import { canWrite, isAdmin, pushToast, reportError } from '../stores/app'
import { formatBytes, formatDateTime } from '../utils/format'
import { formatClientLabel, formatPlaybackDetail, playbackEventMeta } from '../utils/playback'

type FilesTab = 'output' | 'pending' | 'pan' | 'diagnose'
type BrowserScope = 'output' | 'pending' | 'pan'
type ProbeService = 'pan_direct' | 'pan' | 'tmdb' | 'images' | 'jellyfin' | 'wecom'

const props = withDefaults(defineProps<{ mode?: 'browser' | 'diagnose' }>(), { mode: 'browser' })

interface DisplayEntry {
  name: string
  path: string
  directory: boolean
  size: number
  updated: string
  symlink?: boolean
}

const shareTarget = ref<ShareLinkTarget | null>(null)

function openPanShare(items: DisplayEntry[]) {
  const ids = items.map(i => i.path).filter(Boolean)
  if (!ids.length) {
    pushToast('请先选择 115 云端文件或目录', 'warn')
    return
  }
  shareTarget.value = {
    mode: 'files',
    fileIds: ids,
    title: items.length === 1 ? items[0].name : `${items[0].name} 等 ${items.length} 项`,
  }
}

function openCheckedPanShare() {
  const selected = entries.value.filter(e => checkedPaths.value.includes(e.path))
  openPanShare(selected)
}

function initialScope(): BrowserScope {
  const s = route.query.scope
  if (s === 'pending' || s === 'pan') return s
  return 'output'
}

const browserScope = ref<BrowserScope>(initialScope())
const activeTab = computed<FilesTab>(() => (props.mode === 'diagnose' ? 'diagnose' : browserScope.value))

watch(
  () => route.query.scope,
  next => {
    if (next === 'output' || next === 'pending' || next === 'pan') {
      switchScope(next)
    }
  },
)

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
const { page, size, filterText, filtered: filteredEntries, rows, change, reset } = useDirectoryPage(entries)
const listTop = ref<HTMLElement | null>(null)

function changePage(next: number, limit: number) {
  change(next, limit)
  if (listTop.value && listTop.value.getBoundingClientRect().top < 0) listTop.value.scrollIntoView()
}

watch([activeTab, localPath, panCID], reset)
watch(filterText, () => { checkedPaths.value = [] })

const checkedPaths = ref<string[]>([])
const rescrape = ref<RescrapeSelection | null>(null)
let browseVersion = 0

function canRescrape(entry: DisplayEntry) {
  if (activeTab.value !== 'output') return false
  return entry.directory ? entry.path.split('/').length >= 3 : /\.strm$/i.test(entry.name)
}

const canRescrapeHere = computed(() =>
  activeTab.value === 'output' && localPath.value && !loading.value &&
  (localPath.value.split('/').length >= 3 || entries.value.some(e =>
    e.directory ? /^Season \d{1,2}$/i.test(e.name) : /(?:\.strm|^(tvshow|movie|season)\.nfo)$/i.test(e.name),
  )),
)
const rescrapePaths = computed(() => entries.value.filter(e => checkedPaths.value.includes(e.path) && canRescrape(e)).map(e => e.path))

function openRescrape(paths: string[]) {
  if (!canWrite.value || activeTab.value !== 'output' || loading.value || !paths.length) return
  modalEntry.value = null
  rescrape.value = { paths: [...paths] }
}

const fileOp = ref<FileOpRequest | null>(null)
const matchTarget = ref<MatchModalTarget | null>(null)

// File Inspector & Quick 302 Diagnose Modal (when clicking a file in directory view)
const modalEntry = ref<DisplayEntry | null>(null)
const modalSTRM = ref('')
const modalSTRMLoading = ref(false)
const modalDiagBusy = ref(false)
const modalDiagResult = ref<PlaybackDiagnoseResult | null>(null)
const modalDiagError = ref('')
const modalCheckCDN = ref(true)
const modalUA = ref('')

// Full-Width Diagnostics Center state (Tab 4)
const diagPath = ref('')
const diagUA = ref('')
const diagCheckCDN = ref(true)
const diagBusy = ref(false)
const diagResult = ref<PlaybackDiagnoseResult | null>(null)
const diagError = ref('')
const diagSTRMContent = ref('')
const recentSTRMs = ref<Array<{ label: string; relPath: string }>>([])
const diagFileKeyEvents = computed(() =>
  (diagResult.value?.events || []).filter(ev => ev.mode !== 'client_progress').slice(0, 4),
)

const probeServices: Array<{ id: ProbeService; label: string; desc: string }> = [
  { id: 'pan_direct', label: '115 CDN 直链签名', desc: '抽检媒体库 302 签发耗时' },
  { id: 'pan', label: '115 网盘接口', desc: '按代理策略访问 webapi.115.com' },
  { id: 'tmdb', label: 'TMDB API v4', desc: '元数据识别与检索接口' },
  { id: 'images', label: 'TMDB 海报节点', desc: 'image.tmdb.org 图片下载' },
  { id: 'jellyfin', label: 'Jellyfin / Emby', desc: '媒体服务器健康连通' },
  { id: 'wecom', label: '企业微信 API', desc: '消息推送与自定义菜单接口' },
]

const testingAllProbes = ref(false)
const coreChecks = reactive<{
  pan: { busy: boolean; ok: boolean | null; detail: string }
  jellyfin: { busy: boolean; ok: boolean | null; detail: string }
  reconcile: { busy: boolean; ok: boolean | null; detail: string }
}>({
  pan: { busy: false, ok: null, detail: '校验 115 Cookie / OAuth 凭证是否有效' },
  jellyfin: { busy: false, ok: null, detail: '校验 Jellyfin / Emby 地址与 API Key' },
  reconcile: { busy: false, ok: null, detail: '核对成品库 STRM 与媒体台账一致性' },
})
const probeBusy = reactive<Record<ProbeService, boolean>>({
  pan_direct: false,
  pan: false,
  tmdb: false,
  images: false,
  jellyfin: false,
  wecom: false,
})
const probeResults = reactive<Record<ProbeService, { ok: boolean; status?: number; ms?: number; error?: string } | null>>({
  pan_direct: null,
  pan: null,
  tmdb: null,
  images: null,
  jellyfin: null,
  wecom: null,
})

const uaPresets = [
  { label: '当前浏览器', value: '' },
  { label: 'Infuse', value: 'Infuse-Direct/7.8' },
  { label: 'VidHub', value: 'VidHub/1.6' },
  { label: 'mpv / Jellyfin', value: 'mpv 0.38.0' },
]

const localBreadcrumbs = computed(() => {
  if (!localPath.value) return []
  const parts = localPath.value.split('/').filter(Boolean)
  return parts.map((name, idx) => ({
    name,
    path: parts.slice(0, idx + 1).join('/'),
  }))
})

const canGoUp = computed(() => (activeTab.value === 'pan' ? panCrumbs.value.length > 1 : Boolean(localPath.value)))

const locationLabel = computed(() => {
  if (activeTab.value === 'pan') {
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
  const base = activeTab.value === 'pending' ? dirs.pending_path : dirs.strm_path
  return localPath.value ? `${base}/${localPath.value}` : base
})

const isModalSTRM = computed(() =>
  Boolean(modalEntry.value && !modalEntry.value.directory && modalEntry.value.name.toLowerCase().endsWith('.strm') && activeTab.value !== 'pan'),
)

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
    const res = await organizeApi.records({ limit: 20, offset: 0 })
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
  if (activeTab.value === 'diagnose') return
  const version = ++browseVersion
  loading.value = true
  checkedPaths.value = []
  try {
    if (activeTab.value === 'pan') {
      const res = await filesApi.browse115(panCID.value)
      if (version !== browseVersion) return
      entries.value = (res.entries || []).map(item => ({
        name: item.name,
        path: item.id,
        directory: item.directory,
        size: item.size || 0,
        updated: formatDateTime(item.updated_at),
      }))
    } else {
      const res = await filesApi.browseSTRM(activeTab.value, localPath.value)
      if (version !== browseVersion) return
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
    if (version !== browseVersion) return
    entries.value = []
    reportError(err, '读取目录失败')
  } finally {
    if (version === browseVersion) loading.value = false
  }
}

function switchScope(next: BrowserScope) {
  if (next === browserScope.value) return
  filterText.value = ''
  if (next === 'pan') {
    panCID.value = '0'
    panCrumbs.value = [{ id: '0', name: '115 网盘根目录' }]
  } else {
    localPath.value = ''
  }
  browserScope.value = next
}

watch(activeTab, next => {
  entries.value = []
  rescrape.value = null
  if (next === 'diagnose') {
    void loadRecentSTRMs()
  } else {
    void loadEntries()
  }
})

function jumpPanRoot(cid: string, name: string) {
  panCID.value = cid
  panCrumbs.value = cid === '0' ? [{ id: '0', name }] : [{ id: '0', name: '115 网盘根目录' }, { id: cid, name }]
  entries.value = []
  void loadEntries()
}

function enterFolder(entry: DisplayEntry) {
  if (!entry.directory) return
  if (activeTab.value === 'pan') {
    panCID.value = entry.path
    panCrumbs.value.push({ id: entry.path, name: entry.name })
  } else {
    localPath.value = entry.path
  }
  entries.value = []
  void loadEntries()
}

function onRowClick(entry: DisplayEntry) {
  if (entry.directory) {
    enterFolder(entry)
  } else {
    void openFileModal(entry, false)
  }
}

function goUp() {
  if (!canGoUp.value) return
  if (activeTab.value === 'pan') {
    panCrumbs.value.pop()
    panCID.value = panCrumbs.value[panCrumbs.value.length - 1]?.id || '0'
  } else {
    const parts = localPath.value.split('/').filter(Boolean)
    parts.pop()
    localPath.value = parts.join('/')
  }
  entries.value = []
  void loadEntries()
}

function jumpPanCrumb(idx: number) {
  panCrumbs.value = panCrumbs.value.slice(0, idx + 1)
  panCID.value = panCrumbs.value[idx].id
  entries.value = []
  void loadEntries()
}

function jumpLocalCrumb(path: string) {
  localPath.value = path
  entries.value = []
  void loadEntries()
}

async function openFileModal(entry: DisplayEntry, autoDiagnose: boolean) {
  modalEntry.value = entry
  modalSTRM.value = ''
  modalDiagResult.value = null
  modalDiagError.value = ''
  if (!entry.directory && activeTab.value !== 'pan' && activeTab.value !== 'diagnose' && entry.name.toLowerCase().endsWith('.strm')) {
    modalSTRMLoading.value = true
    try {
      const res = await filesApi.readSTRM(activeTab.value, entry.path)
      modalSTRM.value = res.content || ''
    } catch (err) {
      reportError(err, '读取 STRM 内容失败')
    } finally {
      modalSTRMLoading.value = false
    }
    if (autoDiagnose && activeTab.value === 'output') {
      await runModalDiagnose()
    }
  }
}

async function runModalDiagnose() {
  if (!modalEntry.value || activeTab.value !== 'output') return
  modalDiagBusy.value = true
  modalDiagResult.value = null
  modalDiagError.value = ''
  const started = performance.now()
  try {
    const res = await playbackApi.diagnose({
      path: modalEntry.value.path,
      user_agent: modalUA.value.trim() || undefined,
      check_link: modalCheckCDN.value,
    })
    if (res.elapsed_ms === undefined) res.elapsed_ms = Math.round(performance.now() - started)
    modalDiagResult.value = res
  } catch (err) {
    modalDiagError.value = err instanceof Error ? err.message : String(err)
  } finally {
    modalDiagBusy.value = false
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
  if (activeTab.value === 'diagnose') return
  const scope: FileOpRequest['scope'] = activeTab.value === 'pan' ? '115' : activeTab.value
  if (action === 'mkdir') {
    fileOp.value = {
      scope,
      action,
      paths: [activeTab.value === 'pan' ? panCID.value : localPath.value],
      label: locationLabel.value,
    }
    return
  }
  if (entry) {
    fileOp.value = { scope, action, paths: [entry.path], label: entry.name }
    return
  }
  if (!checkedPaths.value.length) {
    pushToast('请先勾选文件或目录', 'warn')
    return
  }
  const label = checkedPaths.value.length > 1 ? `已选 ${checkedPaths.value.length} 项` : checkedPaths.value[0]
  fileOp.value = { scope, action, paths: [...checkedPaths.value], label }
}

async function triggerOrganizeItem(entry: DisplayEntry) {
  if (activeTab.value === 'pan' || activeTab.value === 'diagnose') return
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
    const rootPrefix = (activeTab.value === 'pending' ? dirs.pending_path : dirs.strm_path).replace(/\/+$/, '')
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
      initialKind: link?.kind === 'tv' || link?.kind === 'movie' ? link.kind : undefined,
      initialTmdbId: link?.tmdb_id || 0,
    }
  } catch (err) {
    reportError(err, '读取媒体关联失败')
  }
}

// Diagnostics Center actions
async function runCenterDiagnose() {
  const target = diagPath.value.trim()
  if (!target) {
    pushToast('请先选择一个成品 STRM 文件', 'warn')
    return
  }
  diagBusy.value = true
  diagResult.value = null
  diagError.value = ''
  diagSTRMContent.value = ''
  const started = performance.now()
  try {
    const [diagRes, strmRes] = await Promise.allSettled([
      playbackApi.diagnose({
        path: target,
        user_agent: diagUA.value.trim() || undefined,
        check_link: diagCheckCDN.value,
      }),
      filesApi.readSTRM('output', target),
    ])
    if (strmRes.status === 'fulfilled') diagSTRMContent.value = strmRes.value.content || ''
    if (diagRes.status === 'fulfilled') {
      const res = diagRes.value
      if (res.elapsed_ms === undefined) res.elapsed_ms = Math.round(performance.now() - started)
      diagResult.value = res
    } else {
      throw diagRes.reason
    }
  } catch (err) {
    diagError.value = err instanceof Error ? err.message : String(err)
  } finally {
    diagBusy.value = false
  }
}

async function testOneProbe(service: ProbeService) {
  probeBusy[service] = true
  try {
    const res = await settingsApi.testProxy(service)
    probeResults[service] = { ok: res.connected, status: res.status, ms: res.elapsed_ms }
  } catch (err) {
    probeResults[service] = { ok: false, error: err instanceof Error ? err.message : String(err) }
  } finally {
    probeBusy[service] = false
  }
}

async function runCorePanCheck() {
  coreChecks.pan.busy = true
  try {
    const res = await panApi.check()
    coreChecks.pan.ok = Boolean(res.ok)
    coreChecks.pan.detail = res.ok ? '115 登录凭证有效，接口鉴权正常' : '115 凭证已失效，请前往系统设置重新扫码或刷新'
  } catch (err) {
    coreChecks.pan.ok = false
    coreChecks.pan.detail = err instanceof Error ? err.message : String(err)
  } finally {
    coreChecks.pan.busy = false
  }
}

async function runCoreJellyfinCheck() {
  coreChecks.jellyfin.busy = true
  try {
    const res = await settingsApi.testJellyfin()
    const name = String(res.server_name || res.ServerName || res.name || 'Jellyfin')
    const ver = String(res.version || res.Version || '')
    coreChecks.jellyfin.ok = true
    coreChecks.jellyfin.detail = ver ? `已连接 ${name} (${ver})` : `已连接 ${name}，API 鉴权通过`
  } catch (err) {
    coreChecks.jellyfin.ok = false
    coreChecks.jellyfin.detail = err instanceof Error ? err.message : String(err)
  } finally {
    coreChecks.jellyfin.busy = false
  }
}

async function runCoreReconcile() {
  if (!canWrite.value) return
  coreChecks.reconcile.busy = true
  try {
    const res = await ingestApi.reconcileLibrary()
    coreChecks.reconcile.ok = true
    coreChecks.reconcile.detail = `核对完成：新增 ${res.created ?? 0}，修正 ${res.moved ?? 0}，跳过 ${res.skipped ?? 0}`
    pushToast('媒体库一致性核对已完成', 'ok')
  } catch (err) {
    coreChecks.reconcile.ok = false
    coreChecks.reconcile.detail = err instanceof Error ? err.message : String(err)
  } finally {
    coreChecks.reconcile.busy = false
  }
}

async function testAllProbes() {
  if (!isAdmin.value) return
  testingAllProbes.value = true
  try {
    await Promise.allSettled(probeServices.map(s => testOneProbe(s.id)))
    pushToast('全链路 6 项上游服务连通性探测已完成', 'ok')
  } finally {
    testingAllProbes.value = false
  }
}

onMounted(async () => {
  await loadDirectories()
  if (activeTab.value === 'diagnose') {
    await loadRecentSTRMs()
  } else {
    await Promise.all([loadEntries(), loadRecentSTRMs()])
  }
})
</script>

<template>
  <div class="page-stack">
    <!-- ========================================================== -->
    <!-- MODE 1: FULL-WIDTH SPACIOUS DIRECTORY EXPLORER             -->
    <!-- ========================================================== -->
    <section v-if="activeTab !== 'diagnose'" class="card card-compact">
      <div class="toolbar" style="margin-bottom: 10px">
        <div class="tab-bar" role="tablist">
          <button type="button" role="tab" class="tab-btn" :class="{ active: browserScope === 'output' }" @click="switchScope('output')">
            <HardDrive :size="14" /> 本地 · 刮削成品
          </button>
          <button type="button" role="tab" class="tab-btn" :class="{ active: browserScope === 'pending' }" @click="switchScope('pending')">
            <Inbox :size="14" /> 本地 · 待整理
          </button>
          <button type="button" role="tab" class="tab-btn" :class="{ active: browserScope === 'pan' }" @click="switchScope('pan')">
            <Cloud :size="14" /> 115 网盘
          </button>
        </div>

        <div class="page-actions">
          <label class="search-box" style="max-width: 240px">
            <Search :size="13" />
            <input v-model="filterText" class="input" placeholder="筛选当前目录…" />
          </label>
          <button v-if="canRescrapeHere && !checkedPaths.length" type="button" class="btn btn-sm"
            :disabled="!canWrite" title="重新刮削当前作品或季目录" @click="openRescrape([localPath])">
            <Sparkles :size="14" /> 重新刮削当前目录
          </button>
          <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="startOp('mkdir')">
            <FolderPlus :size="13" /> 新建目录
          </button>
          <button type="button" class="btn btn-sm btn-icon" title="刷新目录" :disabled="loading" @click="loadEntries">
            <RefreshCw :size="14" :class="{ spin: loading }" />
          </button>
        </div>
      </div>

      <div class="toolbar">
        <div class="left-tools">
          <template v-if="activeTab === 'pan'">
            <div class="pill-row">
              <button type="button" class="pill" :class="{ active: panCID === '0' }" @click="jumpPanRoot('0', '115 网盘根目录')">
                <Cloud :size="12" /> 网盘根目录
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
      </div>

      <!-- Breadcrumb Bar -->
      <div ref="listTop" class="crumb-bar">
        <button type="button" class="btn btn-ghost btn-sm" :disabled="!canGoUp" @click="goUp">
          <ArrowLeft :size="13" /> 上一级
        </button>
        <template v-if="activeTab === 'pan'">
          <template v-for="(c, idx) in panCrumbs" :key="c.id + idx">
            <ChevronRight v-if="idx > 0" :size="12" style="color: var(--text-muted)" />
            <button type="button" class="crumb-btn" @click="jumpPanCrumb(idx)">{{ c.name }}</button>
          </template>
        </template>
        <template v-else>
          <button type="button" class="crumb-btn" @click="jumpLocalCrumb('')">
            {{ activeTab === 'pending' ? '待整理根目录' : '刮削成品根目录' }}
          </button>
          <template v-for="c in localBreadcrumbs" :key="c.path">
            <ChevronRight :size="12" style="color: var(--text-muted)" />
            <button type="button" class="crumb-btn" @click="jumpLocalCrumb(c.path)">{{ c.name }}</button>
          </template>
        </template>
        <span class="crumb-count num">{{ filterText.trim() ? '匹配 ' + filteredEntries.length + ' / ' : '' }}共 {{ entries.length }} 项</span>
      </div>

      <ListPager :page="page" :size="size" :total="filteredEntries.length" :disabled="loading" @change="changePage" />

      <!-- Batch Action Strip (only when checkboxes are checked) -->
      <div v-if="checkedPaths.length > 0" class="selection-bar">
        <span>已勾选 <strong>{{ checkedPaths.length }}</strong> 项<span v-if="checkedPaths.some(path => !rows.some(row => row.path === path))">（含其他页）</span></span>
        <div class="page-actions">
          <button v-if="activeTab === 'output' && rescrapePaths.length" type="button" class="btn btn-primary btn-sm"
            :disabled="!canWrite || loading" @click="openRescrape(rescrapePaths)">
            <Sparkles :size="13" /> 重新刮削所选（{{ rescrapePaths.length }}）
          </button>
          <button
            v-if="activeTab === 'pan'"
            type="button"
            class="btn btn-primary btn-sm"
            :disabled="!canWrite"
            @click="openCheckedPanShare"
          >
            <Share2 :size="13" /> 生成 115 分享链接
          </button>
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

      <!-- Full-Width Clean File Explorer List -->
      <div class="file-list-box">
        <div class="file-list-head">
          <span class="col-chk"></span>
          <span class="col-name">名称（单击文件夹直接进入 · 单击文件查看详情与 302 诊断）</span>
          <span class="col-size">大小</span>
          <span class="col-time">更新时间</span>
        </div>

        <div v-if="rows.length" class="file-list-body">
          <div
            v-for="item in rows"
            :key="item.path || item.name"
            class="file-row"
            :class="{ 'is-dir': item.directory }"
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

            <!-- Hover-revealed right-aligned floating action bar -->
            <div class="row-hover-bar" @click.stop>
              <button v-if="canRescrape(item)" type="button" class="row-act accent"
                title="从 TMDB 重新刮削资料与图片" :disabled="!canWrite || loading" @click="openRescrape([item.path])">
                <Sparkles :size="12" /> 重新刮削
              </button>
              <button
                v-if="activeTab === 'output' && !item.directory && item.name.toLowerCase().endsWith('.strm')"
                type="button"
                class="row-act primary"
                title="执行 302 播放诊断"
                @click="openFileModal(item, true)"
              >
                <Play :size="12" /> 302 诊断
              </button>
              <button
                v-if="activeTab === 'pan'"
                type="button"
                class="row-act primary"
                title="一键生成 115 分享链接"
                :disabled="!canWrite"
                @click="openPanShare([item])"
              >
                <Share2 :size="12" /> 生成分享
              </button>
              <button
                v-if="activeTab !== 'pan'"
                type="button"
                class="row-act accent"
                title="整理 / 纠错"
                :disabled="!canWrite"
                @click="triggerOrganizeItem(item)"
              >
                <WandSparkles :size="12" /> 整理/纠错
              </button>
              <button type="button" class="row-act" title="重命名" :disabled="!canWrite" @click="startOp('rename', item)">
                <Pencil :size="12" /> 重命名
              </button>
              <button type="button" class="row-act" title="移动" :disabled="!canWrite" @click="startOp('move', item)">
                <FolderInput :size="12" /> 移动
              </button>
              <button type="button" class="row-act" title="复制" :disabled="!canWrite" @click="startOp('copy', item)">
                <Copy :size="12" /> 复制
              </button>
              <button type="button" class="row-act danger" title="删除" :disabled="!canWrite" @click="startOp('delete', item)">
                <Trash2 :size="12" /> 删除
              </button>
            </div>
          </div>
        </div>

        <div v-else-if="!loading" class="empty-state">
          <strong>{{ filterText.trim() ? '当前目录没有匹配项' : '当前目录为空或暂不可访问' }}</strong>
        </div>
      </div>

      <ListPager :page="page" :size="size" :total="filteredEntries.length" :disabled="loading" @change="changePage" />

      <p v-if="activeTab === 'pan'" class="field-help" style="margin-top: 10px">
        安全边界：仅 115 分类目录内支持重命名、移动、复制与关联删除；根目录与接收目录仅支持浏览与新建目录。
      </p>
    </section>

    <!-- ========================================================== -->
    <!-- TAB 4: FULL-WIDTH DIAGNOSTICS CENTER (CORE + 6-PROBES + 302 + LOG) -->
    <!-- ========================================================== -->
    <template v-else>
      <!-- 0. Core System Health Self-Check Strip -->
      <section class="core-check-grid">
        <article class="card card-compact core-check-card">
          <div class="core-check-top">
            <div class="core-check-icon blue"><ShieldCheck :size="17" /></div>
            <div class="core-check-copy">
              <strong>115 账号凭证校验</strong>
              <small>{{ coreChecks.pan.detail }}</small>
            </div>
          </div>
          <div class="core-check-foot">
            <StatusBadge
              v-if="coreChecks.pan.ok !== null"
              :status="coreChecks.pan.ok ? 'completed' : 'failed'"
              :label="coreChecks.pan.ok ? '凭证有效' : '凭证异常'"
            />
            <span v-else class="field-help">待检测</span>
            <button type="button" class="btn btn-sm" :disabled="coreChecks.pan.busy" @click="runCorePanCheck">
              <RefreshCw v-if="coreChecks.pan.busy" :size="12" class="spin" />
              {{ coreChecks.pan.busy ? '校验中…' : '立即校验' }}
            </button>
          </div>
        </article>

        <article class="card card-compact core-check-card">
          <div class="core-check-top">
            <div class="core-check-icon violet"><Server :size="17" /></div>
            <div class="core-check-copy">
              <strong>Jellyfin / Emby API 验证</strong>
              <small>{{ coreChecks.jellyfin.detail }}</small>
            </div>
          </div>
          <div class="core-check-foot">
            <StatusBadge
              v-if="coreChecks.jellyfin.ok !== null"
              :status="coreChecks.jellyfin.ok ? 'completed' : 'failed'"
              :label="coreChecks.jellyfin.ok ? '连接正常' : '连接失败'"
            />
            <span v-else class="field-help">待验证</span>
            <button type="button" class="btn btn-sm" :disabled="coreChecks.jellyfin.busy" @click="runCoreJellyfinCheck">
              <RefreshCw v-if="coreChecks.jellyfin.busy" :size="12" class="spin" />
              {{ coreChecks.jellyfin.busy ? '验证中…' : '测试接口' }}
            </button>
          </div>
        </article>

        <article class="card card-compact core-check-card">
          <div class="core-check-top">
            <div class="core-check-icon emerald"><Wrench :size="17" /></div>
            <div class="core-check-copy">
              <strong>成品库与台账一致性核对</strong>
              <small>{{ coreChecks.reconcile.detail }}</small>
            </div>
          </div>
          <div class="core-check-foot">
            <StatusBadge
              v-if="coreChecks.reconcile.ok !== null"
              :status="coreChecks.reconcile.ok ? 'completed' : 'failed'"
              :label="coreChecks.reconcile.ok ? '核对完成' : '核对失败'"
            />
            <span v-else class="field-help">按需执行</span>
            <button type="button" class="btn btn-sm" :disabled="!canWrite || coreChecks.reconcile.busy" @click="runCoreReconcile">
              <RefreshCw v-if="coreChecks.reconcile.busy" :size="12" class="spin" />
              {{ coreChecks.reconcile.busy ? '核对中…' : '开始核对' }}
            </button>
          </div>
        </article>
      </section>

      <!-- 1. Full-Link 6-Service Upstream Probe Matrix -->
      <section class="card">
        <div class="card-header">
          <div>
            <span class="page-kicker">UPSTREAM CONNECTIVITY MATRIX</span>
            <h2 class="card-title">全链路 6 项上游服务连通与延迟测速</h2>
            <p class="card-desc">一键检测 115 直链签名、115 网盘、TMDB API、TMDB 海报节点、Jellyfin 与企业微信的连通状态与延迟。</p>
          </div>
          <div class="page-actions">
            <button type="button" class="btn btn-sm" @click="navigateTo('settings', 'system')">配置代理</button>
            <button type="button" class="btn btn-primary btn-sm" :disabled="!isAdmin || testingAllProbes" @click="testAllProbes">
              <Wifi :size="14" :class="{ spin: testingAllProbes }" /> {{ testingAllProbes ? '正在探测全部…' : '一键探测全部 6 项' }}
            </button>
          </div>
        </div>

        <div class="probe-grid">
          <article v-for="svc in probeServices" :key="svc.id" class="probe-card">
            <div class="probe-top">
              <div>
                <strong>{{ svc.label }}</strong>
                <small>{{ svc.desc }}</small>
              </div>
              <button
                type="button"
                class="btn btn-sm"
                :disabled="!isAdmin || probeBusy[svc.id]"
                @click="testOneProbe(svc.id)"
              >
                {{ probeBusy[svc.id] ? '探测中…' : '测试' }}
              </button>
            </div>
            <div class="probe-res">
              <template v-if="probeResults[svc.id]">
                <StatusBadge
                  :status="probeResults[svc.id]?.ok ? 'completed' : 'failed'"
                  :label="probeResults[svc.id]?.ok ? `HTTP ${probeResults[svc.id]?.status}` : '不可达'"
                />
                <span v-if="probeResults[svc.id]?.ms !== undefined" class="num mono probe-ms">
                  {{ probeResults[svc.id]?.ms }} ms
                </span>
                <span v-else class="probe-err">{{ probeResults[svc.id]?.error }}</span>
              </template>
              <span v-else class="field-help">{{ isAdmin ? '点击右侧测试连通' : '仅管理员可执行探测' }}</span>
            </div>
          </article>
        </div>
      </section>

      <!-- 2. Spacious 2-Col Single-File 302 Playback Diagnostic Workbench -->
      <section class="card">
        <div class="card-header">
          <div>
            <span class="page-kicker">SINGLE-FILE 302 PLAYBACK DIAGNOSTICS</span>
            <h2 class="card-title">单文件 302 原画直链播放诊断</h2>
            <p class="card-desc">选择任意成品 STRM，完整校验签名、媒体台账、115 直链签发与 CDN Range 206 拖拽支持。</p>
          </div>
          <div class="page-actions">
            <button type="button" class="btn btn-sm" @click="navigateTo('observability', 'playback')">查看全站播放记录 →</button>
          </div>
        </div>

        <div class="diag-split">
          <!-- Left Form -->
          <div class="diag-form-col">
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
              <input v-model="diagPath" class="input mono" placeholder="例如 电视剧/国漫/沧元图 (2023)/Season 01/xxx.strm" />
            </label>

            <div class="field">
              <span class="field-label">模拟播放器 User-Agent</span>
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
              <input v-model="diagUA" class="input mono" style="margin-top: 4px" placeholder="留空默认使用当前浏览器 UA" />
            </div>

            <label class="check-label">
              <input v-model="diagCheckCDN" type="checkbox" />
              同时发送 <code class="mono">Range: bytes=0-0</code> 探测 115 CDN 节点连通与拖拽支持
            </label>

            <div class="page-actions">
              <button type="button" class="btn btn-primary" :disabled="diagBusy || !diagPath.trim()" @click="runCenterDiagnose">
                <RefreshCw v-if="diagBusy" :size="14" class="spin" />
                <Play v-else :size="14" />
                {{ diagBusy ? '正在诊断 302 链路…' : '开始单文件 302 诊断' }}
              </button>
            </div>
          </div>

          <!-- Right Result & STRM Preview -->
          <div class="diag-result-col">
            <div v-if="diagError" class="callout danger">{{ diagError }}</div>

            <div v-if="diagResult" class="diag-result-box" :class="diagResult.redirect_ready ? 'ok' : 'fail'">
              <div class="toolbar" style="margin-bottom: 10px">
                <strong>302 诊断报告</strong>
                <StatusBadge
                  :status="diagResult.redirect_ready ? 'completed' : 'failed'"
                  :label="diagResult.redirect_ready ? '302 链路可用' : `失败阶段: ${diagResult.stage || 'unknown'}`"
                />
              </div>
              <div v-if="diagResult.error" class="callout danger" style="margin-bottom: 10px">{{ diagResult.error }}</div>
              <div class="diag-metrics-grid">
                <div class="diag-metric"><span>影片文件</span><strong>{{ diagResult.name || '-' }}</strong></div>
                <div class="diag-metric"><span>媒体 ID</span><strong class="mono">{{ diagResult.media_id || '-' }}</strong></div>
                <div class="diag-metric"><span>CDN 主机</span><strong class="mono">{{ diagResult.cdn_host || '-' }}</strong></div>
                <div class="diag-metric">
                  <span>CDN Range 状态</span>
                  <strong class="num">
                    {{ diagResult.probe_status ? `HTTP ${diagResult.probe_status}${diagResult.probe_status === 206 ? ' · 支持拖拽' : ''}` : '未探测' }}
                  </strong>
                </div>
                <div class="diag-metric"><span>直链缓存 / 次数</span><strong>{{ cacheLabel(diagResult.cache) }} · {{ diagResult.attempts ?? 1 }} 次</strong></div>
                <div class="diag-metric"><span>客户端 / 总耗时</span><strong class="num">{{ diagResult.client || 'Browser' }} · {{ diagResult.elapsed_ms ?? '-' }} ms</strong></div>
              </div>
              <div v-if="diagSTRMContent" style="margin-top: 12px">
                <span class="field-label" style="display: block; margin-bottom: 5px">STRM 签名内容</span>
                <PathChain :value="diagSTRMContent" copyable />
              </div>
              <div v-if="diagFileKeyEvents.length" class="diag-file-events">
                <span class="field-label">该文件近期播放核验</span>
                <div v-for="(ev, idx) in diagFileKeyEvents" :key="idx" class="diag-file-ev-row">
                  <StatusBadge :status="playbackEventMeta(ev).status" :label="playbackEventMeta(ev).label" />
                  <span class="chip">{{ formatClientLabel(ev.client) }}</span>
                  <span class="mono field-help" style="flex: 1">{{ formatPlaybackDetail(ev) }}</span>
                  <span class="num field-help">{{ formatDateTime(ev.time || ev.created_at) }}</span>
                </div>
              </div>
            </div>

            <div v-else class="diag-placeholder">
              <Radio :size="24" style="color: var(--accent)" />
              <strong>选择任意 STRM 并点击「开始单文件 302 诊断」</strong>
              <span>结果将展示 CDN 节点、HTTP 206 Range 支持、直链缓存命中与 STRM 签名内容。</span>
            </div>
          </div>
        </div>
      </section>
    </template>

    <!-- File Detail & Quick 302 Diagnose Modal (triggered by clicking a file in directory view) -->
    <div v-if="modalEntry" class="modal-backdrop" @click.self="modalEntry = null">
      <div class="modal-panel" role="dialog" aria-modal="true" aria-label="文件属性与 302 诊断">
        <div class="modal-header">
          <div>
            <span class="page-kicker">FILE INSPECTOR &amp; 302 DIAGNOSTICS</span>
            <h2 class="card-title" style="overflow-wrap: anywhere">{{ modalEntry.name }}</h2>
          </div>
          <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭" @click="modalEntry = null">
            <X :size="16" />
          </button>
        </div>
        <div class="modal-body">
          <div class="diag-metrics-grid">
            <div class="diag-metric"><span>大小</span><strong class="num">{{ formatBytes(modalEntry.size) }}</strong></div>
            <div class="diag-metric"><span>更新时间</span><strong class="num">{{ modalEntry.updated }}</strong></div>
            <div class="diag-metric" style="grid-column: 1 / -1"><span>路径 / 标识</span><strong class="mono">{{ modalEntry.path }}</strong></div>
          </div>

          <div v-if="isModalSTRM" class="field">
            <span class="field-label">STRM 签名内容</span>
            <div v-if="modalSTRMLoading" class="field-help">正在读取 STRM…</div>
            <PathChain v-else :value="modalSTRM" placeholder="内容为空" copyable />
          </div>

          <div v-if="isModalSTRM && activeTab === 'output'" class="modal-diag-section">
            <div class="toolbar">
              <strong style="display: inline-flex; align-items: center; gap: 6px">
                <Activity :size="15" style="color: var(--accent)" /> 单文件 302 播放诊断
              </strong>
              <label class="check-label">
                <input v-model="modalCheckCDN" type="checkbox" /> 探测 CDN Range (206)
              </label>
            </div>

            <div class="pill-row">
              <button
                v-for="p in uaPresets"
                :key="p.label"
                type="button"
                class="pill"
                :class="{ active: modalUA === p.value }"
                @click="modalUA = p.value"
              >
                {{ p.label }}
              </button>
            </div>

            <div v-if="modalDiagError" class="callout danger">{{ modalDiagError }}</div>

            <div v-if="modalDiagResult" class="diag-result-box" :class="modalDiagResult.redirect_ready ? 'ok' : 'fail'">
              <div class="toolbar" style="margin-bottom: 8px">
                <strong>诊断结果</strong>
                <StatusBadge
                  :status="modalDiagResult.redirect_ready ? 'completed' : 'failed'"
                  :label="modalDiagResult.redirect_ready ? '302 链路可用' : `失败阶段: ${modalDiagResult.stage || 'unknown'}`"
                />
              </div>
              <div v-if="modalDiagResult.error" class="field-help" style="color: var(--status-danger); margin-bottom: 6px">
                {{ modalDiagResult.error }}
              </div>
              <div class="diag-metrics-grid">
                <div class="diag-metric"><span>CDN 主机</span><strong class="mono">{{ modalDiagResult.cdn_host || '-' }}</strong></div>
                <div class="diag-metric">
                  <span>CDN 状态</span>
                  <strong class="num">{{ modalDiagResult.probe_status ? `HTTP ${modalDiagResult.probe_status}` : '未探测' }}</strong>
                </div>
                <div class="diag-metric"><span>直链缓存</span><strong>{{ cacheLabel(modalDiagResult.cache) }}</strong></div>
                <div class="diag-metric"><span>总耗时</span><strong class="num">{{ modalDiagResult.elapsed_ms ?? '-' }} ms</strong></div>
              </div>
            </div>
          </div>
        </div>
        <div class="modal-footer">
          <button v-if="isModalSTRM && activeTab === 'output'" type="button" class="btn"
            :disabled="!canWrite || loading" @click="openRescrape([modalEntry.path])">
            <Sparkles :size="14" /> 重新刮削
          </button>
          <button
            v-if="activeTab === 'pan' && modalEntry"
            type="button"
            class="btn btn-primary"
            :disabled="!canWrite"
            @click="openPanShare([modalEntry]); modalEntry = null"
          >
            <Share2 :size="14" /> 生成 115 分享链接
          </button>
          <button
            v-if="activeTab !== 'pan'"
            type="button"
            class="btn"
            :disabled="!canWrite"
            @click="triggerOrganizeItem(modalEntry); modalEntry = null"
          >
            <WandSparkles :size="14" /> 整理 / 纠错
          </button>
          <button
            v-if="isModalSTRM && activeTab === 'output'"
            type="button"
            class="btn btn-primary"
            :disabled="modalDiagBusy"
            @click="runModalDiagnose"
          >
            <RefreshCw v-if="modalDiagBusy" :size="14" class="spin" />
            <Play v-else :size="14" />
            {{ modalDiagBusy ? '诊断中…' : modalDiagResult ? '重新诊断' : '开始 302 诊断' }}
          </button>
          <button type="button" class="btn" @click="modalEntry = null">关闭</button>
        </div>
      </div>
    </div>

    <FileOpModal :request="fileOp" @close="fileOp = null" @done="loadEntries" />
    <RescrapeModal v-if="rescrape" :selection="rescrape" @close="rescrape = null" @done="loadEntries" />
    <MatchCorrectionModal :target="matchTarget" @close="matchTarget = null" @done="loadEntries" />
    <ShareLinkModal :target="shareTarget" @close="shareTarget = null" />
  </div>
</template>

<style scoped>
.left-tools {
  min-width: 0;
  flex: 1;
}

.location-pill {
  display: inline-block;
  max-width: 100%;
  padding: 5px 11px;
  border-radius: 9px;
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

/* Full-Width Spacious File List */
.crumb-bar { scroll-margin-top: 90px; }

.file-list-box {
  margin-top: 10px;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: var(--bg-elevated);
  overflow: hidden;
}

.file-list-head {
  display: grid;
  grid-template-columns: 38px minmax(0, 1fr) 100px 160px;
  align-items: center;
  gap: 12px;
  padding: 10px 16px;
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
  grid-template-columns: 38px minmax(0, 1fr) 100px 160px;
  align-items: center;
  gap: 12px;
  min-height: 48px;
  padding: 8px 16px;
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

.col-chk {
  display: flex;
  align-items: center;
  justify-content: center;
}

.col-name {
  display: flex;
  align-items: center;
  gap: 10px;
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
  font-size: 12.5px;
  color: var(--text-muted);
  text-align: right;
  white-space: nowrap;
  transition: opacity 0.12s ease;
}

.row-hover-bar {
  position: absolute;
  right: 14px;
  top: 50%;
  transform: translateY(-50%);
  display: inline-flex;
  align-items: center;
  gap: 6px;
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
  height: 28px;
  padding: 0 9px;
  border-radius: 8px;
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

/* Full-Width Diagnostics Center */
.core-check-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}

.core-check-card {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 12px;
}

.core-check-top {
  display: flex;
  align-items: flex-start;
  gap: 10px;
}

.core-check-icon {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.core-check-icon.blue {
  background: rgba(59, 130, 246, 0.14);
  color: #2563eb;
}

.core-check-icon.violet {
  background: rgba(139, 92, 246, 0.14);
  color: #7c3aed;
}

.core-check-icon.emerald {
  background: rgba(16, 185, 129, 0.14);
  color: #059669;
}

.core-check-copy {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.core-check-copy strong {
  font-size: 13.5px;
}

.core-check-copy small {
  font-size: 12px;
  color: var(--text-muted);
  line-height: 1.45;
  overflow-wrap: anywhere;
}

.core-check-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-top: 8px;
  border-top: 1px solid var(--border-subtle);
}

.probe-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}

.probe-card {
  padding: 14px 15px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.probe-top {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
}

.probe-top strong {
  display: block;
  font-size: 13.5px;
}

.probe-top small {
  display: block;
  font-size: 11.5px;
  color: var(--text-muted);
  margin-top: 2px;
}

.probe-res {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  min-height: 24px;
}

.probe-ms {
  font-size: 12.5px;
  font-weight: 700;
  color: var(--accent);
}

.probe-err {
  font-size: 11.5px;
  color: var(--status-danger);
  word-break: break-all;
}

.diag-split {
  display: grid;
  grid-template-columns: 1fr 1.15fr;
  gap: 18px;
  align-items: start;
}

.diag-form-col,
.diag-result-col {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
}

.diag-result-box {
  padding: 15px 16px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.diag-result-box.ok {
  border-color: rgba(16, 185, 129, 0.36);
}

.diag-result-box.fail {
  border-color: rgba(239, 68, 68, 0.36);
}

.diag-metrics-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}

.diag-metric {
  padding: 9px 11px;
  border-radius: 10px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.diag-metric span {
  font-size: 11px;
  color: var(--text-muted);
}

.diag-metric strong {
  font-size: 12.5px;
  overflow-wrap: anywhere;
}

.diag-placeholder {
  min-height: 220px;
  border-radius: var(--radius-md);
  border: 1px dashed var(--border-strong);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 24px;
  text-align: center;
  color: var(--text-muted);
  font-size: 12.5px;
}

.diag-placeholder strong {
  color: var(--text-primary);
  font-size: 14px;
}

.check-label {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 12.5px;
  color: var(--text-primary);
  cursor: pointer;
}

.diag-file-events {
  margin-top: 12px;
  padding-top: 10px;
  border-top: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.diag-file-ev-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  padding: 6px 9px;
  border-radius: 8px;
  background: var(--bg-inset);
  font-size: 12px;
}

.modal-diag-section {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding-top: 10px;
  border-top: 1px solid var(--border-subtle);
}

@media (max-width: 1024px) {
  .core-check-grid {
    grid-template-columns: 1fr;
  }
  .probe-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .diag-split {
    grid-template-columns: 1fr;
  }
}

@media (hover: none), (max-width: 768px) {
  .probe-grid,
  .diag-metrics-grid {
    grid-template-columns: 1fr;
  }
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

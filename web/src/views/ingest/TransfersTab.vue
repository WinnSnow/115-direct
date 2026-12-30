<script setup lang="ts">
import {
  AlertTriangle,
  ArrowDownToLine,
  ArrowRight,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clock,
  Columns2,
  Copy,
  Film,
  FolderArchive,
  History,
  Layers,
  Link2,
  ListFilter,
  LoaderCircle,
  PanelRight,
  RefreshCw,
  Rss,
  Search,
  ShieldAlert,
  ShieldCheck,
  Terminal,
  Trash2,
  Tv,
  X,
  XCircle,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import {
  filesApi,
  ingestApi,
  observabilityApi,
  rssApi,
  settingsApi,
  subscriptionsApi,
} from '../../api/endpoints'
import type {
  AuditLog,
  CloudProjection,
  OrganizationOptions,
  OrganizationRecord,
  RSSShareCheckStatus,
  TransferJob,
} from '../../api/types'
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

interface JobLogsEntry {
  loading: boolean
  loaded: boolean
  signature: string
  items: AuditLog[]
}

interface ParsedShareLink {
  url: string
  shareCode: string
  password: string
}

interface ProbeEntry {
  url: string
  shareCode: string
  password: string
  status: RSSShareCheckStatus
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

const COMPLETED_STATUSES = new Set(['completed', 'cleaned', 'success'])

const LAYOUT_STORAGE_KEY = '115direct.transfers.layout'
const GROUP_STORAGE_KEY = '115direct.transfers.groupByWork'

let cloudRequestSeq = 0

function readStoredLayout(): 'split' | 'drawer' {
  try {
    const v = window.localStorage.getItem(LAYOUT_STORAGE_KEY)
    if (v === 'drawer' || v === 'split') return v
  } catch {
    // ignore storage restrictions
  }
  return 'split'
}

function readStoredGroup(): boolean {
  try {
    return window.localStorage.getItem(GROUP_STORAGE_KEY) === '1'
  } catch {
    return false
  }
}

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

function isCompletedJobStatus(status: string): boolean {
  return COMPLETED_STATUSES.has(status)
}

function isTodayDate(raw?: string): boolean {
  if (!raw) return false
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return false
  const now = new Date()
  return (
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate()
  )
}

function sourcePlaceholder(job: TransferJob): string {
  if (cloudCache[job.id]?.loading) return '读取中…'
  if (isActiveJobStatus(job.status)) return '处理中，完成后自动读取'
  if (isWaitingMatchStatus(job.status)) return '待确认 TMDB 后生成'
  return '暂无 115 源路径（可能已清理）'
}

function targetPlaceholder(job: TransferJob): string {
  if (cloudCache[job.id]?.loading) return '读取中…'
  if (isActiveJobStatus(job.status)) return '处理中，完成后自动读取'
  if (isWaitingMatchStatus(job.status)) return '待确认 TMDB 后生成'
  return '暂无 115 目标路径'
}

// Submit workbench state
const form = reactive({
  rawText: '',
  code: '',
  tmdbKind: '',
  tmdbId: '',
  alsoSubscribe: false,
  showOptions: false,
})

const probing = ref(false)
const probeEntries = ref<ProbeEntry[]>([])
const submitting = ref(false)
const opBusy = ref('')

// Live receive directory status
const inboxCount = ref<number | null>(null)
const inboxLoading = ref(false)
const orgPolicy = ref<OrganizationOptions | null>(null)

// Jobs & Filters
const jobs = ref<TransferJob[]>([])
const loading = ref(false)
const search = ref('')
const statusFilter = ref<'all' | 'active' | 'waiting' | 'completed' | 'failed'>('all')
const layoutMode = ref<'split' | 'drawer'>(readStoredLayout())
const groupByWork = ref<boolean>(readStoredGroup())
const expandedGroups = reactive<Record<string, boolean>>({})
const selectedJobId = ref<string>('')
const drawerOpen = ref(false)
const failedPosters = reactive<Record<string, boolean>>({})
const cloudCache = reactive<Record<string, CloudCacheEntry>>({})
const jobLogsCache = reactive<Record<string, JobLogsEntry>>({})
const matchTarget = ref<MatchModalTarget | null>(null)

// Paginated History Archive
const showArchive = ref(false)
const archiveItems = ref<TransferJob[]>([])
const archiveTotal = ref(0)
const archivePage = ref(1)
const archivePageSize = 30
const archiveLoading = ref(false)
const archiveQuery = ref('')
const archiveStatus = ref('')
const archiveTotalPages = computed(() => Math.max(1, Math.ceil(archiveTotal.value / archivePageSize)))

let timer = 0

watch(layoutMode, val => {
  try {
    window.localStorage.setItem(LAYOUT_STORAGE_KEY, val)
  } catch {
    // ignore
  }
  if (val === 'split') {
    drawerOpen.value = false
    if (selectedJob.value) void loadCloudProjection(selectedJob.value, false)
  }
})

watch(groupByWork, val => {
  try {
    window.localStorage.setItem(GROUP_STORAGE_KEY, val ? '1' : '0')
  } catch {
    // ignore
  }
})

// Real-time 115 share link & access code extraction from arbitrary pasted messages
const parsedLinks = computed<ParsedShareLink[]>(() => {
  const text = form.rawText || ''
  if (!text.trim()) return []
  const matches: ParsedShareLink[] = []
  const re =
    /https?:\/\/(?:115\.com|115cdn\.com|anxia\.com|115vod\.com)\/s\/([a-zA-Z0-9]+)(?:\?[^\s\u4e00-\u9fa5"'<>]*)?/gi
  const globalPwd =
    text.match(/(?:提取码|访问码|密码|password)[：:\s=]*([a-zA-Z0-9]{4})\b/i)?.[1] || ''
  const seen = new Set<string>()
  let m: RegExpExecArray | null
  while ((m = re.exec(text)) !== null) {
    const rawUrl = m[0].replace(/[),.;，。；！!]+$/, '')
    const shareCode = m[1]
    const key = shareCode.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    const urlPwd = rawUrl.match(/password=([a-zA-Z0-9]{4})/i)?.[1] || ''
    const password = urlPwd || form.code.trim() || globalPwd
    matches.push({ url: rawUrl, shareCode, password })
  }
  return matches
})

watch(
  () => form.rawText,
  () => {
    probeEntries.value = []
  },
)

const transferJobs = computed(() => jobs.value.filter(j => !['local', 'scrape', 'rescrape'].includes(j.source)))

const collectionTitles = computed(() => new Map(
  transferJobs.value.filter(j => j.status === 'split').map(j => [j.id, j.title || j.id]),
))

function showCollection(id: string) {
  statusFilter.value = 'all'
  search.value = id
  drawerOpen.value = false
}

const counts = computed(() => {
  const list = transferJobs.value
  let active = 0
  let waiting = 0
  let completed = 0
  let failed = 0
  let todayCompleted = 0
  for (const j of list) {
    if (isActiveJobStatus(j.status)) active++
    else if (isWaitingMatchStatus(j.status)) waiting++
    else if (isCompletedJobStatus(j.status)) {
      completed++
      if (isTodayDate(j.updated_at || j.created_at)) todayCompleted++
    } else if (j.status === 'failed') failed++
  }
  return {
    all: list.length,
    active,
    waiting,
    completed,
    failed,
    todayCompleted,
  }
})

const filteredJobs = computed(() => {
  const q = search.value.trim().toLowerCase()
  return transferJobs.value.filter(job => {
    if (statusFilter.value === 'active' && !isActiveJobStatus(job.status)) return false
    if (statusFilter.value === 'waiting' && !isWaitingMatchStatus(job.status)) return false
    if (statusFilter.value === 'completed' && !isCompletedJobStatus(job.status)) return false
    if (statusFilter.value === 'failed' && job.status !== 'failed') return false
    if (!q) return true
    const collection = job.collection_id ? collectionTitles.value.get(job.collection_id) : ''
    return `${job.title || ''} ${job.id} ${job.collection_id || ''} ${collection || ''} ${job.source} ${job.share_url || ''} ${job.error || ''}`
      .toLowerCase()
      .includes(q)
  })
})

interface GroupedJobs {
  key: string
  lead: TransferJob
  items: TransferJob[]
}

const displayGroups = computed<GroupedJobs[]>(() => {
  if (!groupByWork.value) {
    return filteredJobs.value.map(j => ({ key: j.id, lead: j, items: [j] }))
  }
  const map = new Map<string, TransferJob[]>()
  for (const job of filteredJobs.value) {
    const key =
      job.tmdb_id && job.tmdb_kind
        ? `${job.tmdb_kind}:${job.tmdb_id}`
        : (job.title || '').trim() || job.id
    const arr = map.get(key) || []
    arr.push(job)
    map.set(key, arr)
  }
  return Array.from(map.entries()).map(([key, items]) => ({
    key,
    lead: items[0],
    items,
  }))
})

const selectedJob = computed<TransferJob | null>(() => {
  if (selectedJobId.value) {
    const exact = transferJobs.value.find(j => j.id === selectedJobId.value)
    if (exact) return exact
  }
  return filteredJobs.value[0] || transferJobs.value[0] || null
})

watch(
  selectedJob,
  job => {
    if (job && layoutMode.value === 'split') {
      void loadCloudProjection(job, false)
      void loadJobLogs(job, false)
    }
  },
  { immediate: true },
)

const receivePolicyLabel = computed(() => {
  const o = orgPolicy.value
  if (!o) return '配置清理策略 →'
  if (o.receive_cleanup_mode === 'immediate') return '策略：整理完即删 →'
  if (o.receive_cleanup_mode === 'after_days') return `策略：${o.receive_cleanup_days || 7} 天后清理 →`
  return '策略：自动清理关闭 →'
})

const pipelineSteps = ['接收', '识别', '归档', 'STRM']

function jobPipelineStage(job: TransferJob): {
  stage: number
  failed?: boolean
  waiting?: boolean
} {
  if (isCompletedJobStatus(job.status)) return { stage: 5 }
  if (job.status === 'dismissed') return { stage: 2, failed: true }
  if (job.status === 'failed') {
    if (!job.stage_cid) return { stage: 1, failed: true }
    if (!job.tmdb_id) return { stage: 2, failed: true }
    return { stage: 3, failed: true }
  }
  if (isWaitingMatchStatus(job.status)) return { stage: 2, waiting: true }
  if (job.status === 'queued' || job.status === 'transferring') return { stage: 1 }
  if (job.status === 'received' || job.status === 'matching' || job.status === 'retry') return { stage: 2 }
  if (job.status === 'organizing') return { stage: 3 }
  if (job.status === 'verifying') return { stage: 4 }
  return { stage: 1 }
}

function stepStatus(job: TransferJob, idx: number): 'done' | 'active' | 'warn' | 'fail' | 'idle' {
  const stepNum = idx + 1
  const info = jobPipelineStage(job)
  if (info.stage >= 5) return 'done'
  if (info.failed && stepNum === info.stage) return 'fail'
  if (info.waiting && stepNum === info.stage) return 'warn'
  if (stepNum < info.stage) return 'done'
  if (stepNum === info.stage) return 'active'
  return 'idle'
}

function posterUrl(job: TransferJob): string {
  if (!job.tmdb_id || !job.tmdb_kind || failedPosters[job.id]) return ''
  return `/api/v1/media/poster?kind=${job.tmdb_kind}&tmdb_id=${job.tmdb_id}&w=180`
}

function posterGradient(job: TransferJob): string {
  if (job.status === 'failed') return 'linear-gradient(145deg, #475569 0%, #1e293b 100%)'
  if (isWaitingMatchStatus(job.status)) return 'linear-gradient(145deg, #b45309 0%, #451a03 100%)'
  if (job.tmdb_kind === 'movie') return 'linear-gradient(145deg, #7c3aed 0%, #1e1b4b 100%)'
  if (job.tmdb_kind === 'tv') return 'linear-gradient(145deg, #2563eb 0%, #0f172a 100%)'
  return 'linear-gradient(145deg, #0e7490 0%, #0f172a 100%)'
}

function formatRecordMeta(rec: OrganizationRecord): string {
  const parts: string[] = []
  if (rec.kind === 'tv' && rec.season && rec.episode) {
    const ep =
      rec.episode_end && rec.episode_end > rec.episode
        ? `S${String(rec.season).padStart(2, '0')}E${String(rec.episode).padStart(2, '0')}-E${String(rec.episode_end).padStart(2, '0')}`
        : `S${String(rec.season).padStart(2, '0')}E${String(rec.episode).padStart(2, '0')}`
    parts.push(ep)
  }
  if (rec.quality?.resolution) {
    parts.push(rec.quality.resolution >= 2160 ? '4K' : `${rec.quality.resolution}P`)
  }
  if (rec.quality?.hdr) parts.push(rec.quality.hdr)
  if (rec.quality?.audio) parts.push(rec.quality.audio)
  else if (rec.quality?.codec) parts.push(rec.quality.codec)
  return parts.join(' · ')
}

interface FormattedJobLog {
  id: number
  tag: string
  tone: 'ok' | 'info' | 'warn' | 'danger' | 'neutral'
  headline: string
  badges: string[]
  sourceName?: string
  targetDir?: string
  time: string
  raw: string
}

function stripExt(name: string): string {
  return name.replace(/\.(strm|mkv|mp4|avi|mov|ts|m2ts|iso)$/i, '')
}

function splitPathParts(p: string): { dir: string; base: string } {
  const clean = p.trim().replace(/\\/g, '/')
  const idx = clean.lastIndexOf('/')
  if (idx < 0) return { dir: '', base: clean }
  return { dir: clean.slice(0, idx), base: clean.slice(idx + 1) }
}

function compactMediaDir(dir: string): string {
  return dir
    .replace(/^\/mnt\/[^/]+\/(?:115-strm|115-pending|strm)\//i, '')
    .replace(/^\/(?:strm|pending)\//i, '')
}

function modeLabel(mode: string): string {
  const m = mode.trim().toLowerCase()
  if (m === 'hardlink') return '硬链接'
  if (m === 'symlink') return '软链接'
  if (m === 'copy') return '复制'
  if (m === 'move') return '移动'
  return mode.trim()
}

function categoryLabel(cat: string): string {
  switch (cat) {
    case 'organize':
      return '整理'
    case 'transfer':
      return '转存'
    case 'receive':
      return '接收'
    case 'subscription':
      return '追更'
    case 'upload':
      return '上传'
    default:
      return cat || '日志'
  }
}

function formatJobLog(lg: AuditLog): FormattedJobLog {
  const raw = (lg.message || '').trim()
  const time = formatDateTime(lg.created_at)
  const levelTone: FormattedJobLog['tone'] =
    lg.level === 'error' ? 'danger' : lg.level === 'warning' || lg.level === 'warn' ? 'warn' : 'info'

  // Pattern 1: "任务 organize:<job>:<cid> 文件 <fid>: <src> -> <dst>；方式 <mode>，版本组 <group>"
  const orgMatch = raw.match(
    /^任务\s+organize:[^\s]+\s+文件\s+[^\s:]+:\s*(.+?)\s*->\s*(.+?)(?:[；;]\s*方式\s*([^，,；;\s]+))?(?:[，,；;]\s*版本组\s*([^\s]+))?\s*$/,
  )
  if (orgMatch) {
    const src = splitPathParts(orgMatch[1])
    const dst = splitPathParts(orgMatch[2])
    const mode = orgMatch[3] ? modeLabel(orgMatch[3]) : ''
    const vGroup = orgMatch[4] || ''
    const badges: string[] = []
    const tvMatch = vGroup.match(/^tv:\d+:(\d+):(\d+)(?:-(\d+))?/i)
    if (tvMatch) {
      const s = tvMatch[1].padStart(2, '0')
      const e1 = tvMatch[2].padStart(2, '0')
      const e2 = tvMatch[3] && Number(tvMatch[3]) > Number(tvMatch[2]) ? `-E${tvMatch[3].padStart(2, '0')}` : ''
      badges.push(`S${s}E${e1}${e2}`)
    } else if (vGroup.startsWith('movie:')) {
      badges.push('电影')
    }
    if (mode) badges.push(mode)

    const dstTitle = stripExt(dst.base)
    const srcTitle = stripExt(src.base)
    return {
      id: lg.id,
      tag: 'STRM 归档',
      tone: lg.level === 'error' ? 'danger' : 'ok',
      headline: dstTitle || dst.base,
      badges,
      sourceName: srcTitle && srcTitle !== dstTitle ? srcTitle : undefined,
      targetDir: compactMediaDir(dst.dir),
      time,
      raw,
    }
  }

  // Pattern 2: "企业微信分享接收任务 <id> · 更新=false · 文件清单=3 · 本次新增或变更=0"
  const recvMatch = raw.match(
    /^(.*?)分享接收任务\s+\S+\s*·\s*更新=(true|false)\s*·\s*文件清单=(\d+)\s*·\s*本次新增或变更=(\d+)/,
  )
  if (recvMatch) {
    const srcLabel = (recvMatch[1] || '').trim() || '115'
    const isUpdate = recvMatch[2] === 'true'
    const totalFiles = Number(recvMatch[3])
    const changed = Number(recvMatch[4])
    const badges: string[] = [`共 ${totalFiles} 文件`]
    if (isUpdate) badges.push('增量更新')
    if (changed > 0) badges.push(`新增 ${changed}`)
    return {
      id: lg.id,
      tag: '分享接收',
      tone: 'info',
      headline: `${srcLabel}分享链接已接收并完成清单校验`,
      badges,
      time,
      raw,
    }
  }

  // Pattern 3: "RSS 离线完成，已自动入队整理：<title> (任务 <id>)"
  const rssMatch = raw.match(/^RSS\s*离线完成[，,]已自动入队整理[：:]\s*(.+?)(?:\s*\(任务\s+[^)]+\))?$/)
  if (rssMatch) {
    return {
      id: lg.id,
      tag: '离线入队',
      tone: 'info',
      headline: rssMatch[1].trim(),
      badges: ['自动整理'],
      time,
      raw,
    }
  }

  // Fallback: clean category tag + trimmed message
  return {
    id: lg.id,
    tag: categoryLabel(lg.category),
    tone: levelTone,
    headline: raw.replace(/^\[[^\]]+\]\s*/, ''),
    badges: [],
    time,
    raw,
  }
}

function selectJob(job: TransferJob, forceDrawer = false) {
  selectedJobId.value = job.id
  void loadCloudProjection(job, false)
  void loadJobLogs(job, false)
  if (layoutMode.value === 'drawer' || forceDrawer || window.innerWidth <= 1040) {
    drawerOpen.value = true
  }
}

function copyShareUrl(url?: string) {
  if (!url) return
  void navigator.clipboard?.writeText(url)
  pushToast('已复制分享链接到剪贴板', 'ok')
}

async function loadJobLogs(job: TransferJob, force = false) {
  const sig = jobProjectionSignature(job)
  const cur = jobLogsCache[job.id]
  if (!force && cur && cur.signature === sig && (cur.loading || cur.loaded)) return
  jobLogsCache[job.id] = {
    loading: true,
    loaded: false,
    signature: sig,
    items: cur?.items || [],
  }
  try {
    const res = await observabilityApi.logs({ q: job.id, limit: 8 })
    jobLogsCache[job.id] = {
      loading: false,
      loaded: true,
      signature: sig,
      items: res.items || [],
    }
  } catch {
    jobLogsCache[job.id] = {
      loading: false,
      loaded: true,
      signature: sig,
      items: cur?.items || [],
    }
  }
}

async function loadInboxMeta() {
  inboxLoading.value = true
  try {
    const [orgRes, dirRes] = await Promise.allSettled([
      settingsApi.getOrganization(),
      settingsApi.getDirectories(),
    ])
    if (orgRes.status === 'fulfilled') {
      orgPolicy.value = orgRes.value
    }
    if (dirRes.status === 'fulfilled' && dirRes.value?.inbox_cid) {
      try {
        const listRes = await filesApi.browse115(dirRes.value.inbox_cid)
        inboxCount.value = Array.isArray(listRes.entries) ? listRes.entries.length : 0
      } catch {
        // Keep previous count if 115 temporarily rate-limits
      }
    }
  } finally {
    inboxLoading.value = false
  }
}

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

function setArchiveView(next: boolean) {
  showArchive.value = next
  if (next && !archiveItems.value.length) void loadArchive()
}

async function loadJobs(refreshSelected = false) {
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
    for (const id of Object.keys(jobLogsCache)) {
      const next = nextById.get(id)
      if (!next || jobLogsCache[id].signature !== jobProjectionSignature(next)) {
        delete jobLogsCache[id]
      }
    }
    jobs.value = nextJobs
    openJobFromRoute()
    const activeSel = selectedJob.value
    if (activeSel && (layoutMode.value === 'split' || drawerOpen.value)) {
      const nextSel = nextById.get(activeSel.id)
      if (nextSel && !isActiveJobStatus(nextSel.status) && !isWaitingMatchStatus(nextSel.status)) {
        const cur = cloudCache[nextSel.id]
        const sig = jobProjectionSignature(nextSel)
        if (refreshSelected || !cur || cur.signature !== sig) {
          void loadCloudProjection(nextSel, refreshSelected)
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
        source_reason: '读取 115 路径投影失败，请点击刷新路径重试',
        retryable: true,
      },
    }
  }
}

function onMatchDone() {
  if (matchTarget.value?.jobId) {
    delete cloudCache[matchTarget.value.jobId]
  }
  void loadJobs(true)
  void loadInboxMeta()
}

async function probeShares() {
  const links = parsedLinks.value
  if (!links.length) {
    pushToast('请先粘贴包含 115 分享链接的文本', 'warn')
    return
  }
  probing.value = true
  probeEntries.value = []
  try {
    const res = await rssApi.checkShares(
      links.map(l => ({
        share_url: l.url,
        share_code: l.password || undefined,
      })),
    )
    const map = res.results || {}
    const out: ProbeEntry[] = []
    for (const l of links) {
      const found =
        Object.values(map).find(st =>
          (st.info_hash || '').toLowerCase().includes(l.shareCode.toLowerCase()),
        ) ||
        map[`share115:${l.shareCode.toLowerCase()}`] ||
        map[l.shareCode.toLowerCase()]
      if (found) {
        out.push({ url: l.url, shareCode: l.shareCode, password: l.password, status: found })
      } else {
        out.push({
          url: l.url,
          shareCode: l.shareCode,
          password: l.password,
          status: {
            info_hash: l.shareCode,
            alive: false,
            reason: '未返回探测状态，请确认链接格式或提取码',
            checked_at: new Date().toISOString(),
          },
        })
      }
    }
    probeEntries.value = out
    const aliveCount = out.filter(e => e.status.alive).length
    if (aliveCount === out.length) {
      pushToast(`探测完成：${aliveCount} 条分享链接均有效`, 'ok')
    } else if (aliveCount > 0) {
      pushToast(`探测完成：${aliveCount} 条有效，${out.length - aliveCount} 条已失效`, 'warn')
    } else {
      pushToast('探测结果：当前分享链接均已失效或需要正确提取码', 'warn')
    }
  } catch (err) {
    reportError(err, '探测分享链接失败')
  } finally {
    probing.value = false
  }
}

async function submitShare() {
  const links = parsedLinks.value
  const fallbackRaw = form.rawText.trim()
  if (!links.length && !fallbackRaw) {
    pushToast('请粘贴 115 分享链接', 'warn')
    return
  }

  // If user probed first, skip links confirmed dead unless all are dead
  const deadCodes = new Set(
    probeEntries.value.filter(p => !p.status.alive).map(p => p.shareCode.toLowerCase()),
  )
  const queue: ParsedShareLink[] = links.length
    ? links.filter(l => !deadCodes.has(l.shareCode.toLowerCase()))
    : [{ url: fallbackRaw, shareCode: '', password: form.code.trim() }]

  if (!queue.length) {
    pushToast('所有已探测链接均已失效，已取消提交', 'warn')
    return
  }

  const probeTitleMap = new Map(
    probeEntries.value.map(p => [p.shareCode.toLowerCase(), p.status.title || '']),
  )

  submitting.value = true
  let created = 0
  let duplicated = 0
  let failed = 0
  let subCreated = 0
  let lastCreatedJob: TransferJob | null = null

  try {
    for (const item of queue) {
      try {
        const payload: { url: string; code?: string; tmdb_kind?: string; tmdb_id?: number } = {
          url: item.url,
        }
        const pwd = item.password || form.code.trim()
        if (pwd) payload.code = pwd
        if (queue.length === 1 && form.tmdbKind && Number(form.tmdbId) > 0) {
          payload.tmdb_kind = form.tmdbKind
          payload.tmdb_id = Number(form.tmdbId)
        }
        const job = await ingestApi.createJob(payload)
        lastCreatedJob = job
        if (job.duplicate) duplicated++
        else created++

        if (form.alsoSubscribe) {
          try {
            await subscriptionsApi.create({
              name: probeTitleMap.get(item.shareCode.toLowerCase()) || job.title || undefined,
              share_url: item.url,
              share_code: pwd || undefined,
              tmdb_kind: payload.tmdb_kind || job.tmdb_kind || undefined,
              tmdb_id: payload.tmdb_id || job.tmdb_id || undefined,
              interval_minutes: 60,
              enabled: true,
              check_now: false,
            })
            subCreated++
          } catch {
            // Duplicate subscription is harmless
          }
        }
      } catch {
        failed++
      }
    }

    if (created > 0 || duplicated > 0) {
      form.rawText = ''
      form.code = ''
      form.tmdbId = ''
      probeEntries.value = []
      if (lastCreatedJob) selectedJobId.value = lastCreatedJob.id
      const parts: string[] = []
      if (created > 0) parts.push(`新加入 ${created} 条转存`)
      if (duplicated > 0) parts.push(`复用已有 ${duplicated} 条`)
      if (subCreated > 0) parts.push(`同步新建 ${subCreated} 条分享追更`)
      if (failed > 0) parts.push(`${failed} 条提交失败`)
      pushToast(parts.join('，'), failed > 0 ? 'warn' : 'ok')
      await loadJobs(true)
      void loadInboxMeta()
    } else {
      pushToast('提交转存失败，请检查分享链接及提取码是否正确', 'danger')
    }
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
    void loadInboxMeta()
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
      pushToast('接收目录自动清理当前处于关闭状态，请先在「115 与目录」中开启', 'warn')
    } else {
      pushToast(`到期接收目录清理完成：已清理 ${res.removed || 0} 项，跳过 ${res.skipped || 0} 项`, 'ok')
      void loadInboxMeta()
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
    await loadJobs(true)
  } catch (err) {
    reportError(err, '重试任务失败')
  }
}

function openConfirmOrCorrect(job: TransferJob, correction: boolean) {
  matchTarget.value = {
    mode: correction ? 'correction' : 'confirm-job',
    title: job.title || job.id,
    jobId: job.id,
    initialKind: job.tmdb_kind === 'tv' || job.tmdb_kind === 'movie' ? job.tmdb_kind : undefined,
    initialTmdbId: job.tmdb_id || 0,
    initialCandidates: job.candidates,
  }
}

function projectionHint(job: TransferJob): string {
  if (isWaitingMatchStatus(job.status)) {
    return '任务尚未确认 TMDB 条目，确认后自动生成 115 分类路径与本地 STRM。'
  }
  if (isActiveJobStatus(job.status)) {
    return '任务正在后台处理中，完成后自动更新云端路径与文件明细。'
  }
  if (job.status === 'failed') {
    return `任务失败：${job.error || '请查看关联日志排查'}`
  }
  if (job.status === 'dismissed') {
    return `任务已废弃：${job.error || '已清理误归档副本'}`
  }
  const cache = cloudCache[job.id]
  if (!cache || cache.loading) return '正在读取 115 路径投影与文件清单…'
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
  selectedJobId.value = found.id
  openConfirmOrCorrect(found, isCompletedJobStatus(found.status))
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
  void loadInboxMeta()
  timer = window.setInterval(() => {
    if (!document.hidden && !showArchive.value) void loadJobs()
  }, 10_000)
})

onBeforeUnmount(() => window.clearInterval(timer))
</script>

<template>
  <div class="page-stack">
    <!-- PART 1: Two-Column Top Workbench (Left Smart Dropzone + Right KPI & Receive Pod) -->
    <div class="tw-top-grid">
      <!-- Left: Smart Multi-Link Dropzone -->
      <section class="card tw-submit-card">
        <div class="tw-card-head">
          <div>
            <h2 class="card-title">投递 115 分享链接</h2>
            <p class="card-desc">直接粘贴整段企微 / TG 分享口令，或一次粘贴多条链接批量投递，自动识别提取码并按集增量补齐。</p>
          </div>
        </div>

        <form class="tw-submit-form" @submit.prevent="submitShare">
          <div class="tw-dropzone" :class="{ hasLinks: parsedLinks.length > 0 }">
            <textarea
              v-model="form.rawText"
              class="tw-textarea"
              rows="3"
              aria-label="115 分享链接或口令"
              :disabled="!canWrite"
              placeholder="粘贴 115 分享链接或整段分享口令（支持一次粘贴多条，自动提取分享码与 4 位访问码）&#10;例如：https://115.com/s/SHARE_CODE?password=xxxx"
            />
            <div class="tw-parse-bar">
              <template v-if="parsedLinks.length > 0">
                <span class="tw-parse-ok">
                  <Link2 :size="12" /> 已识别 <strong>{{ parsedLinks.length }}</strong> 条 115 分享
                </span>
                <span v-for="lk in parsedLinks.slice(0, 4)" :key="lk.shareCode" class="tw-code-chip mono">
                  {{ lk.shareCode }}
                  <em v-if="lk.password">码:{{ lk.password }}</em>
                </span>
                <span v-if="parsedLinks.length > 4" class="tw-code-chip">+{{ parsedLinks.length - 4 }}</span>
              </template>
              <span v-else class="tw-parse-hint">粘贴后自动解析分享码与提取码，支持提交前探测是否有效</span>
            </div>
          </div>

          <!-- Real Pre-Check Probe Cards -->
          <div v-if="probeEntries.length" class="tw-probe-list">
            <div
              v-for="pe in probeEntries"
              :key="pe.shareCode"
              class="tw-probe-card"
              :class="pe.status.alive ? 'is-ok' : 'is-dead'"
            >
              <div class="tw-probe-head">
                <span class="tw-probe-badge" :class="pe.status.alive ? 'ok' : 'dead'">
                  <ShieldCheck v-if="pe.status.alive" :size="13" />
                  <ShieldAlert v-else :size="13" />
                  {{ pe.status.alive ? '链接有效' : '链接失效' }}
                </span>
                <strong>{{ pe.status.title || pe.shareCode }}</strong>
                <span v-if="pe.status.detected_resolution" class="chip accent mono">
                  {{ pe.status.detected_resolution >= 2160 ? '4K' : `${pe.status.detected_resolution}P` }}
                </span>
                <span v-if="pe.status.probed_episodes?.length" class="chip mono">
                  识别 {{ pe.status.probed_episodes.length }} 集
                </span>
                <button type="button" class="tw-probe-close" @click="probeEntries = []"><X :size="13" /></button>
              </div>
              <div v-if="!pe.status.alive && pe.status.reason" class="tw-probe-reason">
                {{ pe.status.reason }}（提交时将自动跳过失效项）
              </div>
              <div
                v-else-if="pe.status.child_names?.length || pe.status.top_names?.length"
                class="tw-probe-file mono"
              >
                {{ (pe.status.child_names?.length ? pe.status.child_names : pe.status.top_names || []).slice(0, 2).join(' · ') }}
              </div>
            </div>
          </div>

          <!-- Action Footer -->
          <div class="tw-submit-foot">
            <div class="tw-submit-opts">
              <label class="tw-check-pill" :class="{ active: form.alsoSubscribe }">
                <input v-model="form.alsoSubscribe" type="checkbox" :disabled="!canWrite" />
                <Rss :size="12" /> 同时加为 115 分享追更
              </label>
              <button type="button" class="btn btn-sm btn-ghost" @click="form.showOptions = !form.showOptions">
                {{ form.showOptions ? '收起附加参数' : '提取码 / TMDB' }}
                <ChevronDown :size="13" :style="{ transform: form.showOptions ? 'rotate(180deg)' : undefined }" />
              </button>
            </div>

            <div class="tw-submit-btns">
              <button
                type="button"
                class="btn"
                :disabled="!canWrite || probing || !parsedLinks.length"
                @click="probeShares"
              >
                <LoaderCircle v-if="probing" :size="14" class="spin" />
                <Search v-else :size="14" />
                {{ probing ? '探测中…' : '提交前探测' }}
              </button>
              <button
                type="submit"
                class="btn btn-primary"
                :disabled="!canWrite || submitting || (!parsedLinks.length && !form.rawText.trim())"
              >
                <LoaderCircle v-if="submitting" :size="14" class="spin" />
                <ArrowDownToLine v-else :size="14" />
                {{ parsedLinks.length > 1 ? `批量投递 (${parsedLinks.length})` : '立即转存' }}
              </button>
            </div>
          </div>

          <div v-if="form.showOptions" class="form-grid form-grid-3 tw-adv-row">
            <label class="field">
              <span class="field-label">手动提取码（链接已含时可留空）</span>
              <input v-model="form.code" class="input mono" placeholder="如 abcd" />
            </label>
            <label class="field">
              <span class="field-label">显式媒体类型（单条生效）</span>
              <select v-model="form.tmdbKind" class="select">
                <option value="">自动识别</option>
                <option value="movie">电影</option>
                <option value="tv">电视剧</option>
              </select>
            </label>
            <label class="field">
              <span class="field-label">显式 TMDB ID（单条生效）</span>
              <input v-model="form.tmdbId" class="input mono" inputmode="numeric" placeholder="如 153312" />
            </label>
          </div>
        </form>
      </section>

      <!-- Right: 2x2 KPI Pod + Live 115 Receive Directory Pod -->
      <section class="card tw-status-card">
        <div class="tw-kpi-grid">
          <button
            type="button"
            class="tw-kpi tone-ok"
            :class="{ active: statusFilter === 'completed' }"
            @click="showArchive = false; statusFilter = statusFilter === 'completed' ? 'all' : 'completed'"
          >
            <span class="tw-kpi-label">今日已完成</span>
            <strong class="tw-kpi-val num">{{ counts.todayCompleted }}</strong>
            <span class="tw-kpi-sub">近期已完成 {{ counts.completed }}</span>
          </button>
          <button
            type="button"
            class="tw-kpi tone-info"
            :class="{ active: statusFilter === 'active' }"
            @click="showArchive = false; statusFilter = statusFilter === 'active' ? 'all' : 'active'"
          >
            <span class="tw-kpi-label">
              <i v-if="counts.active > 0" class="tw-pulse-dot" /> 进行中
            </span>
            <strong class="tw-kpi-val num">{{ counts.active }}</strong>
            <span class="tw-kpi-sub">自动轮询 10s</span>
          </button>
          <button
            type="button"
            class="tw-kpi tone-warn"
            :class="{ active: statusFilter === 'waiting' }"
            @click="showArchive = false; statusFilter = statusFilter === 'waiting' ? 'all' : 'waiting'"
          >
            <span class="tw-kpi-label">待人工确认</span>
            <strong class="tw-kpi-val num">{{ counts.waiting }}</strong>
            <span class="tw-kpi-sub">{{ counts.waiting > 0 ? '点击快速定位' : '全部已识别' }}</span>
          </button>
          <button
            type="button"
            class="tw-kpi tone-danger"
            :class="{ active: statusFilter === 'failed' }"
            @click="showArchive = false; statusFilter = statusFilter === 'failed' ? 'all' : 'failed'"
          >
            <span class="tw-kpi-label">失败 / 失效</span>
            <strong class="tw-kpi-val num">{{ counts.failed }}</strong>
            <span class="tw-kpi-sub">空目录自动清理</span>
          </button>
        </div>

        <div class="tw-inbox-box">
          <div class="tw-inbox-head">
            <div class="tw-inbox-title">
              <FolderArchive :size="14" />
              <span>115 接收目录</span>
              <strong v-if="inboxCount !== null" class="num">{{ inboxCount }} 项</strong>
              <span v-else-if="inboxLoading" class="tw-inbox-loading">读取中…</span>
            </div>
            <button type="button" class="tw-policy-link" @click="navigateTo('settings', 'pan')">
              {{ receivePolicyLabel }}
            </button>
          </div>
          <div class="tw-inbox-actions">
            <button
              type="button"
              class="btn btn-sm"
              :disabled="!canWrite || Boolean(opBusy)"
              @click="runReceivedOrganize(false)"
            >
              <RefreshCw :size="12" :class="{ spin: opBusy === 'inc' }" /> 增量整理
            </button>
            <button
              type="button"
              class="btn btn-sm"
              :disabled="!canWrite || Boolean(opBusy)"
              @click="runReceivedOrganize(true)"
            >
              <RefreshCw :size="12" :class="{ spin: opBusy === 'full' }" /> 全量核对
            </button>
            <button
              type="button"
              class="btn btn-sm"
              :disabled="!canWrite || Boolean(opBusy)"
              @click="runCleanupReceived"
            >
              <Trash2 :size="12" /> 清理到期
            </button>
          </div>
        </div>
      </section>
    </div>

    <!-- Pending Attention Strip -->
    <div v-if="!showArchive && (counts.waiting > 0 || counts.failed > 0) && statusFilter === 'all'" class="tw-attention-bar">
      <div class="tw-attention-copy">
        <AlertTriangle :size="15" />
        <span>
          当前有
          <strong v-if="counts.waiting > 0">{{ counts.waiting }} 条任务待确认 TMDB</strong>
          <template v-if="counts.waiting > 0 && counts.failed > 0">、</template>
          <strong v-if="counts.failed > 0">{{ counts.failed }} 条失败记录</strong>，建议优先核对处理。
        </span>
      </div>
      <div class="tw-attention-btns">
        <button v-if="counts.waiting > 0" type="button" class="btn btn-sm" @click="statusFilter = 'waiting'">
          只看待确认 ({{ counts.waiting }})
        </button>
        <button v-if="counts.failed > 0" type="button" class="btn btn-sm btn-ghost" @click="statusFilter = 'failed'">
          查看失败 ({{ counts.failed }})
        </button>
      </div>
    </div>

    <!-- Unified Toolbar -->
    <div class="tw-toolbar">
      <div v-if="!showArchive" class="pill-row">
        <button
          v-for="tab in ([
            { k: 'all', l: '全部', c: counts.all },
            { k: 'active', l: '进行中', c: counts.active },
            { k: 'waiting', l: '待确认', c: counts.waiting },
            { k: 'completed', l: '已完成', c: counts.completed },
            { k: 'failed', l: '失败', c: counts.failed },
          ] as const)"
          :key="tab.k"
          type="button"
          class="pill"
          :class="{ active: statusFilter === tab.k }"
          @click="statusFilter = tab.k"
        >
          {{ tab.l }} <span class="num">{{ tab.c }}</span>
        </button>
      </div>
      <div v-else class="tw-archive-filters">
        <label class="search-box tw-search">
          <Search :size="14" />
          <input
            v-model="archiveQuery"
            class="input"
            placeholder="检索历史片名 / 任务 ID / 链接…"
            @keyup.enter="archivePage = 1; loadArchive()"
          />
        </label>
        <select
          v-model="archiveStatus"
          class="select"
          style="width: 130px"
          @change="archivePage = 1; loadArchive()"
        >
          <option value="">全部状态</option>
          <option value="completed">已完成</option>
          <option value="waiting_match">待匹配</option>
          <option value="failed">失败</option>
          <option value="dismissed">已废弃</option>
          <option value="cleaned">已清理</option>
        </select>
        <button type="button" class="btn btn-primary btn-sm" :disabled="archiveLoading" @click="archivePage = 1; loadArchive()">
          查询
        </button>
        <span class="chip num">共 {{ archiveTotal }} 条</span>
      </div>

      <div class="tw-toolbar-right">
        <label v-if="!showArchive" class="search-box tw-search">
          <Search :size="14" />
          <input v-model="search" class="input" placeholder="搜索片名 / 任务 ID / 链接…" />
        </label>

        <button
          v-if="!showArchive"
          type="button"
          class="btn btn-sm"
          :class="{ 'btn-primary': groupByWork }"
          title="同作品多集转存合并展示"
          @click="groupByWork = !groupByWork"
        >
          <Layers :size="13" /> {{ groupByWork ? '已折叠同作品' : '按作品折叠' }}
        </button>

        <div v-if="!showArchive" class="tw-seg-mini tw-desktop-only" title="切换详情浏览布局">
          <button type="button" :class="{ active: layoutMode === 'split' }" @click="layoutMode = 'split'">
            <Columns2 :size="12" /> 分栏
          </button>
          <button type="button" :class="{ active: layoutMode === 'drawer' }" @click="layoutMode = 'drawer'">
            <PanelRight :size="12" /> 抽屉
          </button>
        </div>

        <div class="tw-seg-mini">
          <button type="button" :class="{ active: !showArchive }" @click="setArchiveView(false)">
            <ListFilter :size="12" /> 实时队列
          </button>
          <button type="button" :class="{ active: showArchive }" @click="setArchiveView(true)">
            <History :size="12" /> 历史归档
          </button>
        </div>

        <button
          type="button"
          class="btn btn-sm"
          :disabled="loading || archiveLoading"
          @click="showArchive ? loadArchive() : (loadJobs(true), loadInboxMeta())"
        >
          <RefreshCw :size="13" :class="{ spin: loading || archiveLoading }" />
        </button>
      </div>
    </div>

    <!-- Mode 1: Paginated Full Transfer History Archive -->
    <section v-if="showArchive" class="card card-compact">
      <div class="table-wrap">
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
        <div v-if="!archiveItems.length && !archiveLoading" class="empty-state">
          <strong>暂无历史转存记录</strong>
        </div>
      </div>

      <div v-if="archiveTotal > archivePageSize" class="pagination" style="margin-top: 10px">
        <span class="num">第 {{ archivePage }} / {{ archiveTotalPages }} 页</span>
        <div class="pagination-controls">
          <button type="button" class="btn btn-sm" :disabled="archivePage <= 1" @click="archivePage--; loadArchive()">
            上一页
          </button>
          <button
            type="button"
            class="btn btn-sm"
            :disabled="archivePage >= archiveTotalPages"
            @click="archivePage++; loadArchive()"
          >
            下一页
          </button>
        </div>
      </div>
    </section>

    <!-- Mode 2: Live Transfer Workbench (Split Master-Detail or Full Poster Feed + Slide Drawer) -->
    <div v-else class="tw-main-area" :class="{ 'is-split': layoutMode === 'split' }">
      <!-- Job Feed -->
      <div class="tw-feed-pane" :class="{ 'card card-compact': layoutMode === 'split' }">
        <div v-if="layoutMode === 'split'" class="tw-pane-head">
          <div class="tw-pane-head-left">
            <strong>转存任务队列</strong>
            <span class="chip num">{{ filteredJobs.length }} 条</span>
            <span v-if="groupByWork && displayGroups.length !== filteredJobs.length" class="tw-pane-sub">
              · 已合并为 {{ displayGroups.length }} 部作品
            </span>
          </div>
          <span class="tw-pane-sub">点击左侧任务，右侧实时核对路径与日志</span>
        </div>

        <div class="tw-feed">
        <template v-for="grp in displayGroups" :key="grp.key">
          <!-- Collapsed Work Group Card -->
          <article v-if="groupByWork && grp.items.length > 1" class="card card-compact tw-group-card">
            <div class="tw-job-inner" @click="expandedGroups[grp.key] = !expandedGroups[grp.key]">
              <div class="tw-poster" :style="{ background: posterGradient(grp.lead) }">
                <img
                  v-if="posterUrl(grp.lead)"
                  :src="posterUrl(grp.lead)"
                  :alt="grp.lead.title || ''"
                  @error="failedPosters[grp.lead.id] = true"
                />
                <span v-else class="tw-poster-fallback">
                  <Tv v-if="grp.lead.tmdb_kind === 'tv'" :size="18" />
                  <Film v-else :size="18" />
                </span>
                <span class="tw-poster-badge num">{{ grp.items.length }}</span>
              </div>

              <div class="tw-job-body">
                <div class="tw-title-row">
                  <strong>{{ grp.lead.title || '未命名作品' }}</strong>
                  <span class="chip accent">合并 {{ grp.items.length }} 条任务</span>
                  <span class="chip">{{ sourceLabel(grp.lead.source) }}</span>
                  <span v-if="grp.lead.tmdb_id" class="chip mono">#{{ grp.lead.tmdb_id }}</span>
                </div>
                <div class="tw-job-sub">
                  <span>最近更新：{{ formatDateTime(grp.lead.updated_at || grp.lead.created_at) }}</span>
                  <span>· 点击展开查看全部批次</span>
                </div>
              </div>

              <div class="tw-job-right">
                <StatusBadge :status="grp.lead.status" />
                <ChevronDown
                  :size="16"
                  class="tw-chev"
                  :style="{ transform: expandedGroups[grp.key] ? 'rotate(180deg)' : undefined }"
                />
              </div>
            </div>

            <div v-if="expandedGroups[grp.key]" class="tw-group-children">
              <div
                v-for="subItem in grp.items"
                :key="subItem.id"
                class="tw-group-child-row"
                :class="{ selected: selectedJob?.id === subItem.id }"
                @click="selectJob(subItem)"
              >
                <div class="tw-child-main">
                  <span class="tw-child-title">{{ subItem.title || subItem.id }}</span>
                  <span class="tw-child-id mono">{{ subItem.id }}</span>
                </div>
                <span class="tw-child-time num">{{ formatDateTime(subItem.created_at) }}</span>
                <StatusBadge :status="subItem.status" />
              </div>
            </div>
          </article>

          <!-- Standard Rich Poster Job Card -->
          <article
            v-else
            class="card card-compact tw-job-card"
            :class="{
              selected: layoutMode === 'split' && selectedJob?.id === grp.lead.id,
              'is-waiting': isWaitingMatchStatus(grp.lead.status),
              'is-failed': grp.lead.status === 'failed',
            }"
            @click="selectJob(grp.lead)"
          >
            <div class="tw-job-inner">
              <!-- Poster Thumbnail -->
              <div class="tw-poster" :style="{ background: posterGradient(grp.lead) }">
                <img
                  v-if="posterUrl(grp.lead)"
                  :src="posterUrl(grp.lead)"
                  :alt="grp.lead.title || ''"
                  @error="failedPosters[grp.lead.id] = true"
                />
                <span v-else class="tw-poster-fallback">
                  <Tv v-if="grp.lead.tmdb_kind === 'tv'" :size="18" />
                  <Film v-else :size="18" />
                </span>
                <span v-if="grp.lead.tmdb_kind" class="tw-poster-badge">
                  {{ grp.lead.tmdb_kind === 'tv' ? '剧' : '影' }}
                </span>
              </div>

              <!-- Body + 4-Step Pipeline -->
              <div class="tw-job-body">
                <div class="tw-title-row">
                  <strong>{{ grp.lead.title || '等待识别媒体' }}</strong>
                  <span class="chip">{{ sourceLabel(grp.lead.source) }}</span>
                  <span v-if="grp.lead.tmdb_kind && grp.lead.tmdb_id" class="chip accent mono">
                    {{ grp.lead.tmdb_kind === 'tv' ? '剧' : '影' }} #{{ grp.lead.tmdb_id }}
                  </span>
                  <span v-if="grp.lead.duplicate || grp.lead.share_update" class="badge warn">
                    {{ grp.lead.share_update ? '更新补充' : '重复分享' }}
                  </span>
                </div>

                <div class="tw-job-sub">
                  <span class="mono">{{ grp.lead.id }}</span>
                  <span v-if="grp.lead.collection_id">· {{ collectionTitles.get(grp.lead.collection_id) || grp.lead.collection_id }}</span>
                  <span class="num">· {{ formatDateTime(grp.lead.created_at) }}</span>
                </div>

                <!-- 4-Step Micro Pipeline Track -->
                <div v-if="grp.lead.status === 'split'" class="tw-job-sub">已按电影拆分，请逐部查看识别和归档结果。</div>
                <div v-else class="tw-pipeline">
                  <template v-for="(label, idx) in pipelineSteps" :key="label">
                    <span class="tw-step" :class="'st-' + stepStatus(grp.lead, idx)">
                      <Check v-if="stepStatus(grp.lead, idx) === 'done'" :size="10" />
                      <LoaderCircle v-else-if="stepStatus(grp.lead, idx) === 'active'" :size="10" class="spin" />
                      <AlertTriangle v-else-if="stepStatus(grp.lead, idx) === 'warn'" :size="10" />
                      <XCircle v-else-if="stepStatus(grp.lead, idx) === 'fail'" :size="10" />
                      <i v-else class="tw-step-dot" />
                      {{ label }}
                    </span>
                    <span
                      v-if="idx < pipelineSteps.length - 1"
                      class="tw-step-line"
                      :class="{ filled: stepStatus(grp.lead, idx) === 'done' }"
                    />
                  </template>
                  <span v-if="grp.lead.error" class="tw-inline-err">{{ grp.lead.error }}</span>
                </div>
              </div>

              <!-- Right Action Cluster -->
              <div class="tw-job-right" @click.stop>
                <StatusBadge :status="grp.lead.status" />
                <button
                  v-if="isWaitingMatchStatus(grp.lead.status)"
                  type="button"
                  class="btn btn-primary btn-sm"
                  :disabled="!canWrite"
                  @click="openConfirmOrCorrect(grp.lead, false)"
                >
                  <Check :size="12" /> 核对处理
                </button>
                <button
                  v-else-if="grp.lead.status === 'failed'"
                  type="button"
                  class="btn btn-sm"
                  :disabled="!canWrite"
                  @click="retryJob(grp.lead)"
                >
                  <RefreshCw :size="12" /> 重试
                </button>
                <button
                  type="button"
                  class="btn btn-ghost btn-icon"
                  title="查看路径与文件明细"
                  @click="selectJob(grp.lead)"
                >
                  <ChevronRight :size="16" />
                </button>
              </div>
            </div>
          </article>
        </template>

        <div v-if="!displayGroups.length" class="card empty-state">
          <strong>暂无匹配的转存任务</strong>
          <span>在上方粘贴 115 分享链接即可开始自动转存与归档。</span>
        </div>
        </div>
      </div>

      <!-- Equal-Height Right Inspector Panel (Split Layout on Desktop) -->
      <aside v-if="layoutMode === 'split' && selectedJob" class="card tw-inspector">
        <div class="tw-ins-top">
          <div class="tw-ins-hero">
            <div class="tw-ins-poster" :style="{ background: posterGradient(selectedJob) }">
              <img
                v-if="posterUrl(selectedJob)"
                :src="posterUrl(selectedJob)"
                :alt="selectedJob.title || ''"
                @error="failedPosters[selectedJob.id] = true"
              />
              <span v-else class="tw-poster-fallback">
                <Tv v-if="selectedJob.tmdb_kind === 'tv'" :size="24" />
                <Film v-else :size="24" />
              </span>
            </div>
            <div class="tw-ins-head-copy">
              <div class="tw-ins-kicker">
                <StatusBadge :status="selectedJob.status" />
                <span class="chip">{{ sourceLabel(selectedJob.source) }}</span>
                <span v-if="selectedJob.tmdb_id" class="chip accent mono">
                  {{ selectedJob.tmdb_kind === 'tv' ? 'TV' : 'MOVIE' }} #{{ selectedJob.tmdb_id }}
                </span>
              </div>
              <h3 class="tw-ins-title">{{ selectedJob.title || '等待识别媒体' }}</h3>
              <div class="tw-ins-meta mono">
                <span>ID: {{ selectedJob.id }}</span>
                <span><Clock :size="11" /> {{ formatDateTime(selectedJob.updated_at || selectedJob.created_at) }}</span>
              </div>
              <div v-if="selectedJob.share_url" class="tw-share-pill">
                <Link2 :size="11" />
                <span class="mono">{{ selectedJob.share_url }}</span>
                <button type="button" class="tw-share-copy" title="复制原分享链接" @click="copyShareUrl(selectedJob.share_url)">
                  <Copy :size="11" />
                </button>
              </div>
            </div>
          </div>

          <!-- 4-Step Pipeline Summary Bar inside Inspector -->
          <div class="tw-ins-pipeline">
            <template v-for="(label, idx) in pipelineSteps" :key="label">
              <span class="tw-step" :class="'st-' + stepStatus(selectedJob, idx)">
                <Check v-if="stepStatus(selectedJob, idx) === 'done'" :size="10" />
                <LoaderCircle v-else-if="stepStatus(selectedJob, idx) === 'active'" :size="10" class="spin" />
                <AlertTriangle v-else-if="stepStatus(selectedJob, idx) === 'warn'" :size="10" />
                <XCircle v-else-if="stepStatus(selectedJob, idx) === 'fail'" :size="10" />
                <i v-else class="tw-step-dot" />
                {{ label }}
              </span>
              <span
                v-if="idx < pipelineSteps.length - 1"
                class="tw-step-line tw-step-line-grow"
                :class="{ filled: stepStatus(selectedJob, idx) === 'done' }"
              />
            </template>
          </div>
        </div>

        <div class="tw-ins-scroll">
          <div class="tw-ins-section">
            <span class="tw-sec-label">115 云端归档路径对照</span>
            <div class="tw-path-box">
              <div class="tw-path-block">
                <span class="tw-path-tag src">115 接收源</span>
                <PathChain
                  :value="cloudCache[selectedJob.id]?.sourcePath"
                  :placeholder="sourcePlaceholder(selectedJob)"
                  copyable
                />
              </div>
              <div class="tw-path-arrow"><ArrowRight :size="13" /></div>
              <div class="tw-path-block">
                <span class="tw-path-tag dst">115 整理库</span>
                <PathChain
                  :value="cloudCache[selectedJob.id]?.targetPath"
                  :placeholder="targetPlaceholder(selectedJob)"
                  copyable
                />
              </div>
            </div>
            <p class="field-help">{{ projectionHint(selectedJob) }}</p>
          </div>

          <div class="tw-ins-section">
            <div class="tw-sec-head">
              <span class="tw-sec-label">关联视频与整理记录</span>
              <span class="tw-sec-count num">{{ cloudCache[selectedJob.id]?.items?.length || 0 }} 条</span>
            </div>
            <div v-if="cloudCache[selectedJob.id]?.loading" class="tw-empty-mini">
              <LoaderCircle :size="13" class="spin" /> 正在读取 115 归档明细…
            </div>
            <div v-else-if="cloudCache[selectedJob.id]?.items?.length" class="tw-file-list">
              <div v-for="rec in cloudCache[selectedJob.id].items.slice(0, 12)" :key="rec.id" class="tw-file-row">
                <div class="tw-file-main">
                  <strong class="tw-file-name">{{ rec.name }}</strong>
                  <span v-if="formatRecordMeta(rec)" class="tw-file-meta num">{{ formatRecordMeta(rec) }}</span>
                </div>
                <span class="tw-strm-pill" :class="{ ready: Boolean(rec.output_path) }">
                  <CheckCircle2 v-if="rec.output_path" :size="12" />
                  <LoaderCircle v-else :size="12" />
                  {{ rec.output_path ? 'STRM 就绪' : rec.status || '待整理' }}
                </span>
              </div>
              <div v-if="cloudCache[selectedJob.id].items.length > 12" class="tw-more-hint">
                还有 {{ cloudCache[selectedJob.id].items.length - 12 }} 条文件记录，可点击下方「完整日志」查阅全部
              </div>
            </div>
            <div v-else class="tw-empty-mini">
              {{ selectedJob.error || '暂无文件明细，可点击下方「刷新路径」同步最新状态。' }}
            </div>
          </div>

          <!-- Live Associated Execution Logs -->
          <div class="tw-ins-section">
            <div class="tw-sec-head">
              <span class="tw-sec-label"><Terminal :size="11" /> 任务执行实况日志</span>
              <span class="tw-sec-count num">最近 {{ jobLogsCache[selectedJob.id]?.items?.length || 0 }} 条</span>
            </div>
            <div v-if="jobLogsCache[selectedJob.id]?.loading" class="tw-empty-mini">
              <LoaderCircle :size="13" class="spin" /> 正在加载任务关联日志…
            </div>
            <div v-else-if="jobLogsCache[selectedJob.id]?.items?.length" class="tw-log-list">
              <div
                v-for="item in jobLogsCache[selectedJob.id].items.map(formatJobLog)"
                :key="item.id"
                class="tw-log-row"
                :title="item.raw"
              >
                <div class="tw-log-top">
                  <span class="tw-log-tag" :class="'tone-' + item.tone">{{ item.tag }}</span>
                  <strong class="tw-log-headline">{{ item.headline }}</strong>
                  <span v-for="b in item.badges" :key="b" class="tw-log-badge mono">{{ b }}</span>
                </div>
                <div v-if="item.sourceName" class="tw-log-detail">
                  <span class="tw-log-k">源</span>
                  <span class="tw-log-v mono">{{ item.sourceName }}</span>
                </div>
                <div class="tw-log-foot">
                  <span v-if="item.targetDir" class="tw-log-dir">{{ item.targetDir }}</span>
                  <span class="tw-log-time num">{{ item.time }}</span>
                </div>
              </div>
            </div>
            <div v-else class="tw-empty-mini">暂无该任务的近期执行日志。</div>
          </div>
        </div>

        <div class="tw-ins-actions">
          <button type="button" class="btn btn-sm" @click="loadCloudProjection(selectedJob, true); loadJobLogs(selectedJob, true)">
            <RefreshCw :size="12" :class="{ spin: cloudCache[selectedJob.id]?.loading || jobLogsCache[selectedJob.id]?.loading }" /> 刷新
          </button>
          <button v-if="selectedJob.status === 'split'" type="button" class="btn btn-sm" @click="showCollection(selectedJob.id)">
            <Layers :size="12" /> 查看合集影片
          </button>
          <button
            v-else
            type="button"
            class="btn btn-sm"
            :disabled="!canWrite"
            @click="openConfirmOrCorrect(selectedJob, isCompletedJobStatus(selectedJob.status))"
          >
            <Search :size="12" /> {{ isCompletedJobStatus(selectedJob.status) ? '纠错匹配' : '人工选 TMDB' }}
          </button>
          <button v-if="selectedJob.status !== 'split'" type="button" class="btn btn-sm" :disabled="!canWrite" @click="retryJob(selectedJob)">
            <RefreshCw :size="12" /> 重新整理
          </button>
          <button
            type="button"
            class="btn btn-sm btn-ghost"
            style="margin-left: auto"
            @click="navigateTo('observability', 'logs', { q: selectedJob.id })"
          >
            完整日志 →
          </button>
        </div>
      </aside>
    </div>

    <!-- Slide-Out Right Detail Drawer (Drawer Layout or Mobile/Tablet) -->
    <div v-if="drawerOpen && selectedJob" class="drawer-backdrop" @click="drawerOpen = false">
      <aside class="drawer-panel tw-drawer" @click.stop>
        <div class="tw-drawer-head">
          <strong>转存任务详情</strong>
          <button type="button" class="btn btn-ghost btn-icon" @click="drawerOpen = false">
            <X :size="16" />
          </button>
        </div>

        <div class="tw-drawer-body">
          <div class="tw-ins-hero">
            <div class="tw-ins-poster" :style="{ background: posterGradient(selectedJob) }">
              <img
                v-if="posterUrl(selectedJob)"
                :src="posterUrl(selectedJob)"
                :alt="selectedJob.title || ''"
                @error="failedPosters[selectedJob.id] = true"
              />
              <span v-else class="tw-poster-fallback">
                <Tv v-if="selectedJob.tmdb_kind === 'tv'" :size="24" />
                <Film v-else :size="24" />
              </span>
            </div>
            <div class="tw-ins-head-copy">
              <div class="tw-ins-kicker">
                <StatusBadge :status="selectedJob.status" />
                <span class="chip">{{ sourceLabel(selectedJob.source) }}</span>
                <span v-if="selectedJob.tmdb_id" class="chip accent mono">
                  {{ selectedJob.tmdb_kind === 'tv' ? 'TV' : 'MOVIE' }} #{{ selectedJob.tmdb_id }}
                </span>
              </div>
              <h3 class="tw-ins-title">{{ selectedJob.title || '等待识别媒体' }}</h3>
              <div class="tw-ins-meta mono">
                <span>ID: {{ selectedJob.id }}</span>
                <span><Clock :size="11" /> {{ formatDateTime(selectedJob.updated_at || selectedJob.created_at) }}</span>
              </div>
            </div>
          </div>

          <div class="tw-ins-section">
            <span class="tw-sec-label">115 云端归档路径对照</span>
            <div class="tw-path-box">
              <div class="tw-path-block">
                <span class="tw-path-tag src">115 接收源</span>
                <PathChain
                  :value="cloudCache[selectedJob.id]?.sourcePath"
                  :placeholder="sourcePlaceholder(selectedJob)"
                  copyable
                />
              </div>
              <div class="tw-path-arrow"><ArrowRight :size="13" /></div>
              <div class="tw-path-block">
                <span class="tw-path-tag dst">115 整理库</span>
                <PathChain
                  :value="cloudCache[selectedJob.id]?.targetPath"
                  :placeholder="targetPlaceholder(selectedJob)"
                  copyable
                />
              </div>
            </div>
            <p class="field-help">{{ projectionHint(selectedJob) }}</p>
          </div>

          <div class="tw-ins-section">
            <div class="tw-sec-head">
              <span class="tw-sec-label">关联视频与整理记录</span>
              <span class="tw-sec-count num">{{ cloudCache[selectedJob.id]?.items?.length || 0 }} 条</span>
            </div>
            <div v-if="cloudCache[selectedJob.id]?.loading" class="tw-empty-mini">
              <LoaderCircle :size="13" class="spin" /> 正在读取 115 归档明细…
            </div>
            <div v-else-if="cloudCache[selectedJob.id]?.items?.length" class="tw-file-list">
              <div v-for="rec in cloudCache[selectedJob.id].items" :key="rec.id" class="tw-file-row">
                <div class="tw-file-main">
                  <strong class="tw-file-name">{{ rec.name }}</strong>
                  <span v-if="formatRecordMeta(rec)" class="tw-file-meta num">{{ formatRecordMeta(rec) }}</span>
                </div>
                <span class="tw-strm-pill" :class="{ ready: Boolean(rec.output_path) }">
                  <CheckCircle2 v-if="rec.output_path" :size="12" />
                  <LoaderCircle v-else :size="12" />
                  {{ rec.output_path ? 'STRM 就绪' : rec.status || '待整理' }}
                </span>
              </div>
            </div>
            <div v-else class="tw-empty-mini">
              {{ selectedJob.error || '暂无文件明细' }}
            </div>
          </div>

          <div class="tw-ins-section">
            <div class="tw-sec-head">
              <span class="tw-sec-label"><Terminal :size="11" /> 任务执行实况日志</span>
              <span class="tw-sec-count num">最近 {{ jobLogsCache[selectedJob.id]?.items?.length || 0 }} 条</span>
            </div>
            <div v-if="jobLogsCache[selectedJob.id]?.loading" class="tw-empty-mini">
              <LoaderCircle :size="13" class="spin" /> 正在加载任务关联日志…
            </div>
            <div v-else-if="jobLogsCache[selectedJob.id]?.items?.length" class="tw-log-list">
              <div
                v-for="item in jobLogsCache[selectedJob.id].items.map(formatJobLog)"
                :key="item.id"
                class="tw-log-row"
                :title="item.raw"
              >
                <div class="tw-log-top">
                  <span class="tw-log-tag" :class="'tone-' + item.tone">{{ item.tag }}</span>
                  <strong class="tw-log-headline">{{ item.headline }}</strong>
                  <span v-for="b in item.badges" :key="b" class="tw-log-badge mono">{{ b }}</span>
                </div>
                <div v-if="item.sourceName" class="tw-log-detail">
                  <span class="tw-log-k">源</span>
                  <span class="tw-log-v mono">{{ item.sourceName }}</span>
                </div>
                <div class="tw-log-foot">
                  <span v-if="item.targetDir" class="tw-log-dir">{{ item.targetDir }}</span>
                  <span class="tw-log-time num">{{ item.time }}</span>
                </div>
              </div>
            </div>
            <div v-else class="tw-empty-mini">暂无该任务的近期执行日志。</div>
          </div>
        </div>

        <div class="tw-drawer-foot">
          <button type="button" class="btn btn-sm" @click="loadCloudProjection(selectedJob, true)">
            <RefreshCw :size="12" :class="{ spin: cloudCache[selectedJob.id]?.loading }" /> 刷新路径
          </button>
          <button v-if="selectedJob.status === 'split'" type="button" class="btn btn-sm" @click="showCollection(selectedJob.id)">
            <Layers :size="12" /> 查看合集影片
          </button>
          <button
            v-else
            type="button"
            class="btn btn-sm"
            :disabled="!canWrite"
            @click="openConfirmOrCorrect(selectedJob, isCompletedJobStatus(selectedJob.status))"
          >
            <Search :size="12" /> {{ isCompletedJobStatus(selectedJob.status) ? '纠错匹配' : '人工选 TMDB' }}
          </button>
          <button v-if="selectedJob.status !== 'split'" type="button" class="btn btn-sm btn-primary" :disabled="!canWrite" @click="retryJob(selectedJob)">
            <RefreshCw :size="12" /> 重新整理
          </button>
          <button
            type="button"
            class="btn btn-sm btn-ghost"
            @click="drawerOpen = false; navigateTo('observability', 'logs', { q: selectedJob.id })"
          >
            查看日志
          </button>
        </div>
      </aside>
    </div>

    <MatchCorrectionModal :target="matchTarget" @close="matchTarget = null" @done="onMatchDone" />
  </div>
</template>

<style scoped>
/* Two-Column Top Workbench */
.tw-top-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.75fr) minmax(300px, 1fr);
  gap: 16px;
  align-items: stretch;
}

.tw-submit-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.tw-card-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.tw-submit-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
  flex: 1;
}

.tw-dropzone {
  border-radius: 14px;
  border: 1.5px dashed var(--border-strong);
  background: var(--bg-inset);
  box-shadow: var(--surface-well);
  padding: 10px 12px 8px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  transition: border-color 0.15s ease;
}

.tw-dropzone.hasLinks {
  border-style: solid;
  border-color: var(--accent-border);
}

.tw-textarea {
  width: 100%;
  border: 0;
  outline: none;
  resize: vertical;
  min-height: 66px;
  background: transparent;
  color: var(--text-primary);
  font: inherit;
  font-size: 13px;
  line-height: 1.55;
}

.tw-parse-bar {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  padding-top: 6px;
  border-top: 1px solid var(--border-subtle);
  font-size: 11.5px;
}

.tw-parse-ok {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--status-ok);
  font-weight: 600;
}

.tw-parse-hint {
  color: var(--text-muted);
}

.tw-code-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 7px;
  border-radius: 6px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  font-size: 11px;
  color: var(--text-primary);
}

.tw-code-chip em {
  font-style: normal;
  color: var(--accent);
  font-weight: 700;
}

/* Probe Result Cards */
.tw-probe-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.tw-probe-card {
  padding: 9px 12px;
  border-radius: 12px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.tw-probe-card.is-ok {
  border: 1px solid rgba(16, 185, 129, 0.35);
  background: var(--status-ok-bg);
}

.tw-probe-card.is-dead {
  border: 1px solid rgba(239, 68, 68, 0.35);
  background: var(--status-danger-bg);
}

.tw-probe-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  font-size: 13px;
}

.tw-probe-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11.5px;
  font-weight: 700;
}

.tw-probe-badge.ok {
  color: var(--status-ok);
}

.tw-probe-badge.dead {
  color: var(--status-danger);
}

.tw-probe-close {
  margin-left: auto;
  border: 0;
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
}

.tw-probe-reason {
  font-size: 12px;
  color: var(--status-danger);
}

.tw-probe-file {
  font-size: 11px;
  color: var(--text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tw-submit-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  margin-top: auto;
}

.tw-submit-opts,
.tw-submit-btns {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.tw-check-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 10px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
  cursor: pointer;
  user-select: none;
}

.tw-check-pill input {
  margin: 0;
}

.tw-check-pill.active {
  border-color: var(--accent-border);
  background: var(--accent-soft);
  color: var(--accent);
}

.tw-adv-row {
  padding-top: 8px;
  border-top: 1px dashed var(--border-subtle);
}

/* Right Status & Receive Pod */
.tw-status-card {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 12px;
}

.tw-kpi-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 9px;
}

.tw-kpi {
  text-align: left;
  padding: 10px 12px;
  border-radius: 13px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  display: flex;
  flex-direction: column;
  gap: 2px;
  cursor: pointer;
  transition: transform 0.12s ease, border-color 0.15s ease;
}

.tw-kpi:hover {
  transform: translateY(-1px);
  border-color: var(--accent-border);
}

.tw-kpi.active {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px var(--accent-soft);
}

.tw-kpi-label {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-muted);
}

.tw-kpi-val {
  font-size: 22px;
  font-weight: 800;
  line-height: 1.15;
  color: var(--text-primary);
}

.tw-kpi.tone-ok .tw-kpi-val { color: var(--status-ok); }
.tw-kpi.tone-info .tw-kpi-val { color: var(--status-info); }
.tw-kpi.tone-warn .tw-kpi-val { color: var(--status-warn); }
.tw-kpi.tone-danger .tw-kpi-val { color: var(--status-danger); }

.tw-kpi-sub {
  font-size: 11px;
  color: var(--text-muted);
}

.tw-pulse-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--status-info);
  box-shadow: 0 0 0 3px var(--status-info-bg);
}

.tw-inbox-box {
  padding: 10px 12px;
  border-radius: 13px;
  background: var(--bg-inset);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 9px;
}

.tw-inbox-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.tw-inbox-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  font-weight: 700;
  color: var(--text-primary);
}

.tw-inbox-loading {
  font-size: 11px;
  font-weight: 500;
  color: var(--text-muted);
}

.tw-policy-link {
  border: 0;
  background: transparent;
  color: var(--accent);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  padding: 0;
}

.tw-inbox-actions {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 6px;
}

.tw-inbox-actions .btn {
  justify-content: center;
  padding-left: 6px;
  padding-right: 6px;
}

/* Attention Strip */
.tw-attention-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  padding: 9px 14px;
  border-radius: 13px;
  border: 1px solid rgba(245, 158, 11, 0.35);
  background: var(--status-warn-bg);
  font-size: 12.5px;
  color: var(--text-primary);
}

.tw-attention-copy {
  display: flex;
  align-items: center;
  gap: 8px;
}

.tw-attention-copy svg {
  color: var(--status-warn);
  flex-shrink: 0;
}

.tw-attention-btns {
  display: flex;
  gap: 6px;
}

/* Unified Toolbar */
.tw-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.tw-toolbar-right,
.tw-archive-filters {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.tw-search {
  width: 220px;
}

.tw-seg-mini {
  display: inline-flex;
  padding: 3px;
  border-radius: 10px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
}

.tw-seg-mini button {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: 0;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  padding: 5px 9px;
  border-radius: 7px;
  cursor: pointer;
}

.tw-seg-mini button.active {
  background: var(--bg-elevated);
  color: var(--accent);
  box-shadow: var(--btn-bevel);
}

/* Main Content Area */
.tw-main-area {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
  align-items: start;
}

.tw-main-area.is-split {
  grid-template-columns: minmax(0, 1.28fr) minmax(380px, 1fr);
  align-items: stretch;
}

.tw-feed-pane {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.tw-main-area.is-split .tw-feed-pane {
  height: clamp(560px, calc(100vh - 210px), 780px);
  padding: 0;
  overflow: hidden;
}

.tw-pane-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  padding: 11px 14px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  flex-shrink: 0;
}

.tw-pane-head-left {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 13px;
}

.tw-pane-sub {
  font-size: 11.5px;
  color: var(--text-muted);
}

.tw-feed {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-width: 0;
}

.tw-main-area.is-split .tw-feed {
  flex: 1;
  overflow-y: auto;
  padding: 12px;
  gap: 9px;
}

.tw-main-area.is-split .tw-feed::-webkit-scrollbar,
.tw-ins-scroll::-webkit-scrollbar {
  width: 6px;
}

.tw-main-area.is-split .tw-feed::-webkit-scrollbar-thumb,
.tw-ins-scroll::-webkit-scrollbar-thumb {
  border-radius: 999px;
  background: var(--border-strong);
}

/* Poster Job Cards */
.tw-job-card,
.tw-group-card {
  cursor: pointer;
  transition: transform 0.14s ease, border-color 0.15s ease, box-shadow 0.15s ease;
}

.tw-job-card:hover,
.tw-group-card:hover {
  border-color: var(--accent-border);
  transform: translateY(-1px);
}

.tw-job-card.selected {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px var(--accent-soft), var(--shadow-sm);
}

.tw-job-card.is-waiting {
  border-left: 3px solid var(--status-warn);
}

.tw-job-card.is-failed {
  border-left: 3px solid var(--status-danger);
}

.tw-job-inner {
  display: flex;
  align-items: center;
  gap: 13px;
}

.tw-poster {
  position: relative;
  width: 44px;
  height: 64px;
  border-radius: 9px;
  overflow: hidden;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  box-shadow: 0 4px 12px rgba(15, 23, 42, 0.2);
}

.tw-poster img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.tw-poster-fallback {
  color: rgba(255, 255, 255, 0.88);
}

.tw-poster-badge {
  position: absolute;
  right: 3px;
  bottom: 3px;
  padding: 1px 5px;
  border-radius: 5px;
  background: rgba(15, 23, 42, 0.78);
  color: #fff;
  font-size: 10px;
  font-weight: 700;
}

.tw-job-body {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.tw-title-row {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
}

.tw-title-row strong {
  font-size: 14px;
  font-weight: 700;
  color: var(--text-primary);
  overflow-wrap: anywhere;
}

.tw-job-sub {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: 11.5px;
  color: var(--text-muted);
}

/* 4-Step Pipeline Track */
.tw-pipeline {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: wrap;
  margin-top: 2px;
}

.tw-step {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  font-size: 11px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 999px;
}

.tw-step.st-done {
  color: var(--status-ok);
  background: var(--status-ok-bg);
}

.tw-step.st-active {
  color: var(--status-info);
  background: var(--status-info-bg);
}

.tw-step.st-warn {
  color: var(--status-warn);
  background: var(--status-warn-bg);
}

.tw-step.st-fail {
  color: var(--status-danger);
  background: var(--status-danger-bg);
}

.tw-step.st-idle {
  color: var(--text-muted);
  background: var(--status-neutral-bg);
}

.tw-step-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: currentColor;
  opacity: 0.55;
}

.tw-step-line {
  width: 12px;
  height: 2px;
  border-radius: 2px;
  background: var(--border-subtle);
}

.tw-step-line.filled {
  background: var(--status-ok);
  opacity: 0.65;
}

.tw-inline-err {
  font-size: 11.5px;
  color: var(--status-danger);
  margin-left: 4px;
}

.tw-job-right {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-shrink: 0;
}

.tw-chev {
  color: var(--text-muted);
  transition: transform 0.15s ease;
}

.tw-group-children {
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px dashed var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.tw-group-child-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 7px 10px;
  border-radius: 9px;
  background: var(--bg-inset);
  font-size: 12px;
}

.tw-group-child-row.selected {
  outline: 1.5px solid var(--accent);
}

.tw-child-main {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  flex: 1;
}

.tw-child-title {
  font-weight: 600;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tw-child-id {
  font-size: 11px;
  color: var(--text-muted);
}

.tw-child-time {
  font-size: 11px;
  color: var(--text-muted);
  flex-shrink: 0;
}

/* Equal-Height Right Inspector & Slide Drawer */
.tw-inspector {
  height: clamp(560px, calc(100vh - 210px), 780px);
  padding: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.tw-ins-top {
  padding: 15px 16px 12px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: 11px;
  flex-shrink: 0;
}

.tw-ins-scroll {
  flex: 1;
  overflow-y: auto;
  padding: 14px 16px;
  display: flex;
  flex-direction: column;
  gap: 15px;
}

.tw-ins-pipeline {
  display: flex;
  align-items: center;
  gap: 6px;
}

.tw-step-line-grow {
  flex: 1;
  min-width: 10px;
}

.tw-share-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  max-width: 100%;
  padding: 3px 8px;
  border-radius: 7px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  font-size: 11px;
  color: var(--text-secondary);
}

.tw-share-pill span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tw-share-copy {
  border: 0;
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
  padding: 0 2px;
  flex-shrink: 0;
}

.tw-share-copy:hover {
  color: var(--accent);
}

.tw-log-list {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.tw-log-row {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 8px 10px;
  border-radius: 10px;
  background: var(--bg-inset);
  border: 1px solid var(--border-subtle);
}

.tw-log-top {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.tw-log-tag {
  flex-shrink: 0;
  font-size: 10.5px;
  font-weight: 700;
  padding: 1px 6px;
  border-radius: 6px;
  background: var(--status-info-bg);
  color: var(--status-info);
}

.tw-log-tag.tone-ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.tw-log-tag.tone-warn {
  background: var(--status-warn-bg);
  color: var(--status-warn);
}

.tw-log-tag.tone-danger {
  background: var(--status-danger-bg);
  color: var(--status-danger);
}

.tw-log-tag.tone-neutral {
  background: var(--status-neutral-bg);
  color: var(--text-secondary);
}

.tw-log-headline {
  font-size: 12.5px;
  font-weight: 700;
  color: var(--text-primary);
  line-height: 1.35;
  overflow-wrap: anywhere;
}

.tw-log-badge {
  font-size: 10.5px;
  font-weight: 600;
  padding: 1px 5px;
  border-radius: 5px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  color: var(--text-secondary);
}

.tw-log-detail {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  color: var(--text-secondary);
  min-width: 0;
}

.tw-log-k {
  flex-shrink: 0;
  font-size: 10px;
  font-weight: 700;
  padding: 0 4px;
  border-radius: 4px;
  background: var(--status-neutral-bg);
  color: var(--text-muted);
}

.tw-log-v {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tw-log-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 10.5px;
  color: var(--text-muted);
}

.tw-log-dir {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
}

.tw-log-time {
  flex-shrink: 0;
  margin-left: auto;
}

.tw-ins-hero {
  display: flex;
  gap: 14px;
  align-items: flex-start;
}

.tw-ins-poster {
  width: 68px;
  height: 98px;
  border-radius: 11px;
  overflow: hidden;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  box-shadow: var(--shadow-sm);
}

.tw-ins-poster img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.tw-ins-head-copy {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.tw-ins-kicker {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.tw-ins-title {
  margin: 0;
  font-size: 16px;
  font-weight: 800;
  color: var(--text-primary);
  overflow-wrap: anywhere;
}

.tw-ins-meta {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
  font-size: 11px;
  color: var(--text-muted);
}

.tw-ins-meta span {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.tw-ins-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.tw-sec-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.tw-sec-label {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  font-weight: 700;
  color: var(--text-muted);
  text-transform: uppercase;
  letter-spacing: 0.04em;
}

.tw-sec-count {
  font-size: 11.5px;
  color: var(--text-muted);
}

.tw-path-box {
  padding: 10px 12px;
  border-radius: 12px;
  background: var(--bg-inset);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.tw-path-block {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.tw-path-tag {
  align-self: flex-start;
  font-size: 10.5px;
  font-weight: 700;
  padding: 2px 6px;
  border-radius: 6px;
}

.tw-path-tag.src {
  background: var(--status-neutral-bg);
  color: var(--text-secondary);
}

.tw-path-tag.dst {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.tw-path-arrow {
  display: flex;
  justify-content: center;
  color: var(--accent);
  opacity: 0.7;
}

.tw-file-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-height: 260px;
  overflow-y: auto;
}

.tw-file-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 10px;
  border-radius: 10px;
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
}

.tw-file-main {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.tw-file-name {
  font-size: 12px;
  color: var(--text-primary);
  overflow-wrap: anywhere;
}

.tw-file-meta {
  font-size: 11px;
  color: var(--text-muted);
}

.tw-strm-pill {
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11px;
  font-weight: 700;
  padding: 3px 8px;
  border-radius: 999px;
  background: var(--status-info-bg);
  color: var(--status-info);
}

.tw-strm-pill.ready {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.tw-empty-mini {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 11px 12px;
  border-radius: 10px;
  background: var(--bg-inset);
  font-size: 12px;
  color: var(--text-muted);
}

.tw-more-hint {
  text-align: center;
  font-size: 11px;
  color: var(--text-muted);
  padding: 4px 0;
}

.tw-ins-actions {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
  padding: 11px 16px;
  border-top: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  flex-shrink: 0;
}

/* Slide Drawer */
.tw-drawer {
  width: min(540px, 100%);
}

.tw-drawer-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 18px;
  border-bottom: 1px solid var(--border-subtle);
  font-size: 15px;
}

.tw-drawer-body {
  flex: 1;
  overflow-y: auto;
  padding: 18px;
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.tw-drawer-foot {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  flex-wrap: wrap;
  padding: 14px 18px;
  border-top: 1px solid var(--border-subtle);
  background: var(--bg-inset);
}

@media (max-width: 1040px) {
  .tw-top-grid,
  .tw-main-area.is-split {
    grid-template-columns: 1fr;
  }
  .tw-main-area.is-split .tw-feed-pane {
    height: auto;
    overflow: visible;
    background: transparent;
    border: 0;
    box-shadow: none;
  }
  .tw-main-area.is-split .tw-feed {
    padding: 0;
    overflow: visible;
  }
  .tw-pane-head,
  .tw-inspector,
  .tw-desktop-only {
    display: none;
  }
}

@media (max-width: 680px) {
  .tw-job-inner {
    flex-wrap: wrap;
  }
  .tw-job-right {
    width: 100%;
    justify-content: flex-end;
  }
  .tw-search {
    width: 100%;
  }
}
</style>

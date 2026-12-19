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
  Copy,
  Download,
  Film,
  FolderArchive,
  History,
  Layers,
  Link2,
  ListFilter,
  LoaderCircle,
  Magnet,
  RefreshCw,
  Rss,
  Search,
  ShieldCheck,
  Sparkles,
  Trash2,
  Tv,
  Upload,
  X,
  XCircle,
} from 'lucide-vue-next'
import { computed, reactive, ref } from 'vue'
import StatusBadge from '../../components/StatusBadge.vue'
import { pushToast } from '../../stores/app'

export type TransfersLayoutMode = 'a' | 'b'

const props = defineProps<{
  layout: TransfersLayoutMode
  mode: 'light' | 'dark'
}>()

const emit = defineEmits<{
  (e: 'update:layout', val: TransfersLayoutMode): void
}>()

interface DemoFile {
  name: string
  size: string
  strmReady: boolean
  quality?: string
}

interface DemoJob {
  id: string
  title: string
  originalTitle?: string
  year?: number
  source: 'wecom' | 'rss' | 'web'
  tmdbKind?: 'tv' | 'movie'
  tmdbId?: number
  status: 'transferring' | 'organizing' | 'waiting_match' | 'completed' | 'failed'
  quality?: string
  episodeSummary?: string
  createdAt: string
  updatedAt: string
  shareUrl: string
  shareUpdate?: boolean
  duplicate?: boolean
  error?: string
  sourcePath: string
  targetPath: string
  stepStage: 1 | 2 | 3 | 4 // 1=接收, 2=识别, 3=归档, 4=STRM
  stepFailed?: boolean
  stepWaiting?: boolean
  videoCount: number
  totalSize: string
  files: DemoFile[]
  posterGrad: string
  groupKey: string
}

const samplePresets = [
  {
    label: '单条剧集分享',
    text: 'https://115cdn.com/s/sw3tk89p2qa?password=k9m2',
  },
  {
    label: '整段企微/TG口令',
    text: '【4K HDR 杜比视界】塔尔萨之王 第四季 全10集\n链接：https://115.com/s/sw8tulsa4k9?password=a8k2\n提取码：a8k2（内封简繁双语字幕）',
  },
  {
    label: '3 条批量投递',
    text: '1. 怒之杀 2160p REMUX https://115.com/s/sw9mutiny4k?password=7x2p\n2. 鲸口脱险 4K DV https://115cdn.com/s/sw2whale88?password=c3n9\n3. 沧元图 S03E39 https://115.com/s/sw5cang39?password=m6q1',
  },
]

const rawInput = ref(
  '【4K HDR】塔尔萨之王 第四季 S04E10 更新\nhttps://115.com/s/sw8tulsa4k9?password=a8k2',
)
const showAdvanced = ref(false)
const alsoSubscribe = ref(false)
const explicitKind = ref('')
const explicitTmdbId = ref('')
const probing = ref(false)
const submitting = ref(false)
const opBusy = ref('')
const probeResult = ref<null | {
  valid: boolean
  title: string
  kind: 'tv' | 'movie'
  tmdbId: number
  videoCount: number
  totalSize: string
  inLibraryCount: number
  deltaCount: number
  sampleName: string
}>(null)

const statusFilter = ref<'all' | 'active' | 'waiting' | 'completed' | 'failed'>('all')
const searchQuery = ref('')
const groupByWork = ref(false)
const viewScope = ref<'live' | 'archive'>('live')
const expandedGroups = reactive<Record<string, boolean>>({})
const selectedJobId = ref<string>('job-tulsa-s04e09')
const drawerOpen = ref(false)
const failedPosters = reactive<Record<string, boolean>>({})

const jobs = ref<DemoJob[]>([
  {
    id: 'job-tulsa-s04e09',
    title: '塔尔萨之王',
    originalTitle: 'Tulsa King',
    year: 2022,
    source: 'wecom',
    tmdbKind: 'tv',
    tmdbId: 153312,
    status: 'organizing',
    quality: '2160P WEB-DL ATMOS',
    episodeSummary: 'Season 04 · 第 9 集',
    createdAt: '2026-12-14 11:36',
    updatedAt: '2026-12-14 11:37',
    shareUrl: 'https://115.com/s/sw8tulsa4k9?password=a8k2',
    shareUpdate: true,
    sourcePath: '接收目录 / Season 04 [接收中-gHPRsHuP] / Tulsa.King.S04E09.2160p.AMZN.mkv',
    targetPath: '整理目录 / 电视剧 / 欧美剧 / 塔尔萨之王 (2022) / Season 04 / 塔尔萨之王 - S04E09 - 第 9 集.mkv',
    stepStage: 3,
    videoCount: 1,
    totalSize: '4.45 GB',
    files: [
      {
        name: '塔尔萨之王 - S04E09 - 第 9 集.mkv',
        size: '4.45 GB',
        strmReady: false,
        quality: '2160P Atmos',
      },
    ],
    posterGrad: 'linear-gradient(145deg, #1e3a8a 0%, #0f172a 100%)',
    groupKey: 'tv:153312',
  },
  {
    id: 'job-unknown-01',
    title: '神秘动作大片.2026.2160p.HDR10.H265',
    source: 'wecom',
    status: 'waiting_match',
    quality: '2160P HDR10',
    episodeSummary: '待人工确认 TMDB 条目',
    createdAt: '2026-12-14 11:18',
    updatedAt: '2026-12-14 11:19',
    shareUrl: 'https://115.com/s/sw4myster91',
    sourcePath: '接收目录 / 神秘动作大片.2026.2160p [接收中-mY2k8P1q]',
    targetPath: '',
    stepStage: 2,
    stepWaiting: true,
    videoCount: 1,
    totalSize: '18.6 GB',
    files: [
      {
        name: 'Action.2026.2160p.WEB-DL.HDR10.H265.mkv',
        size: '18.6 GB',
        strmReady: false,
        quality: '2160P HDR10',
      },
    ],
    posterGrad: 'linear-gradient(145deg, #b45309 0%, #451a03 100%)',
    groupKey: 'job-unknown-01',
  },
  {
    id: 'job-cang-e107',
    title: '沧元图',
    originalTitle: 'The Demon Hunter',
    year: 2023,
    source: 'rss',
    tmdbKind: 'tv',
    tmdbId: 229192,
    status: 'completed',
    quality: '4K HEVC 10Bit',
    episodeSummary: '第 107 集（GM-Team）',
    createdAt: '2026-12-14 09:24',
    updatedAt: '2026-12-14 09:24',
    shareUrl: 'rss:gm-team:e107',
    sourcePath: '接收目录 / [接收中-rss-18d9dc096676] 沧元图 第3季 38集',
    targetPath: '整理目录 / 电视剧 / 国漫 / 沧元图 (2023) / Season 01 / 沧元图 - S01E107 - 第 107 集.mkv',
    stepStage: 4,
    videoCount: 1,
    totalSize: '1.82 GB',
    files: [
      {
        name: '沧元图 - S01E107 - 第 107 集.mkv',
        size: '1.82 GB',
        strmReady: true,
        quality: '4K 10Bit',
      },
    ],
    posterGrad: 'linear-gradient(145deg, #0e7490 0%, #172554 100%)',
    groupKey: 'tv:229192',
  },
  {
    id: 'job-mutiny-remux',
    title: '怒之杀',
    originalTitle: 'Mutiny',
    year: 2026,
    source: 'wecom',
    tmdbKind: 'movie',
    tmdbId: 1236153,
    status: 'completed',
    quality: 'UHD REMUX TrueHD 7.1',
    episodeSummary: '多版本共存 · 原盘中字',
    createdAt: '2026-12-14 00:16',
    updatedAt: '2026-12-14 00:17',
    shareUrl: 'https://115.com/s/sw9mutiny4k',
    sourcePath: '接收目录 / Mutiny.2026.UHD.BluRay.REMUX [接收中-jlqc_mVz]',
    targetPath: '整理目录 / 电影 / 欧美电影 / 怒之杀 (2026) / 怒之杀 (2026) - UHD BLURAY REMUX TRUEHD ATMOS / 怒之杀 (2026).mkv',
    stepStage: 4,
    videoCount: 1,
    totalSize: '61.4 GB',
    files: [
      {
        name: 'Mutiny.2026.UHD.BluRay.REMUX.TrueHD.7.1.Atmos.mkv',
        size: '61.4 GB',
        strmReady: true,
        quality: 'UHD REMUX',
      },
    ],
    posterGrad: 'linear-gradient(145deg, #7f1d1d 0%, #1f2937 100%)',
    groupKey: 'movie:1236153',
  },
  {
    id: 'job-xiaocheng-e29',
    title: '小城良方',
    originalTitle: 'Small Town Remedy',
    year: 2026,
    source: 'rss',
    tmdbKind: 'tv',
    tmdbId: 285625,
    status: 'completed',
    quality: '2160P IQ WEB-DL',
    episodeSummary: 'Season 01 · 第 29 集（大结局）',
    createdAt: '2026-12-13 15:13',
    updatedAt: '2026-12-13 15:14',
    shareUrl: 'rss:pansou:xclf-29',
    sourcePath: '接收目录 / [接收中-rss-7aa8b972290c] 小城良方 S01E29',
    targetPath: '整理目录 / 电视剧 / 国产剧 / 小城良方 (2026) / Season 01 / 小城良方 - S01E29.mkv',
    stepStage: 4,
    videoCount: 1,
    totalSize: '2.94 GB',
    files: [
      {
        name: '小城良方 - S01E29 - 大家前途一片铮亮.mkv',
        size: '2.94 GB',
        strmReady: true,
        quality: '2160P WEB-DL',
      },
    ],
    posterGrad: 'linear-gradient(145deg, #047857 0%, #064e3b 100%)',
    groupKey: 'tv:285625',
  },
  {
    id: 'job-xiaocheng-e28',
    title: '小城良方',
    originalTitle: 'Small Town Remedy',
    year: 2026,
    source: 'rss',
    tmdbKind: 'tv',
    tmdbId: 285625,
    status: 'completed',
    quality: '2160P IQ WEB-DL',
    episodeSummary: 'Season 01 · 第 28 集',
    createdAt: '2026-12-13 15:13',
    updatedAt: '2026-12-13 15:13',
    shareUrl: 'rss:pansou:xclf-28',
    sourcePath: '接收目录 / [接收中-rss-db79ae80dde7] 小城良方 S01E28',
    targetPath: '整理目录 / 电视剧 / 国产剧 / 小城良方 (2026) / Season 01 / 小城良方 - S01E28.mkv',
    stepStage: 4,
    videoCount: 1,
    totalSize: '2.88 GB',
    files: [
      {
        name: '小城良方 - S01E28 - 艾三爱米四.mkv',
        size: '2.88 GB',
        strmReady: true,
        quality: '2160P WEB-DL',
      },
    ],
    posterGrad: 'linear-gradient(145deg, #047857 0%, #064e3b 100%)',
    groupKey: 'tv:285625',
  },
  {
    id: 'job-xiaocheng-e27',
    title: '小城良方',
    originalTitle: 'Small Town Remedy',
    year: 2026,
    source: 'rss',
    tmdbKind: 'tv',
    tmdbId: 285625,
    status: 'completed',
    quality: '2160P IQ WEB-DL',
    episodeSummary: 'Season 01 · 第 27 集',
    createdAt: '2026-12-13 15:13',
    updatedAt: '2026-12-13 15:13',
    shareUrl: 'rss:pansou:xclf-27',
    sourcePath: '接收目录 / [接收中-rss-6eadb44d5dcf] 小城良方 S01E27',
    targetPath: '整理目录 / 电视剧 / 国产剧 / 小城良方 (2026) / Season 01 / 小城良方 - S01E27.mkv',
    stepStage: 4,
    videoCount: 1,
    totalSize: '2.91 GB',
    files: [
      {
        name: '小城良方 - S01E27 - 脑袋里面装抱歉.mkv',
        size: '2.91 GB',
        strmReady: true,
        quality: '2160P WEB-DL',
      },
    ],
    posterGrad: 'linear-gradient(145deg, #047857 0%, #064e3b 100%)',
    groupKey: 'tv:285625',
  },
  {
    id: 'job-expired-01',
    title: '黑帮领地 S01 全10集 4K',
    source: 'web',
    tmdbKind: 'tv',
    tmdbId: 247718,
    status: 'failed',
    quality: '2160P',
    episodeSummary: '分享链接已过期，已自动清理空目录',
    createdAt: '2026-12-13 21:05',
    updatedAt: '2026-12-13 21:05',
    shareUrl: 'https://115.com/s/sw0expired1',
    error: 'share receive: 分享链接已取消或过期',
    sourcePath: '',
    targetPath: '',
    stepStage: 1,
    stepFailed: true,
    videoCount: 0,
    totalSize: '-',
    files: [],
    posterGrad: 'linear-gradient(145deg, #475569 0%, #0f172a 100%)',
    groupKey: 'tv:247718',
  },
])

// Real-time parser for 115 share links & passwords inside arbitrary pasted text
const parsedLinks = computed(() => {
  const text = rawInput.value || ''
  const matches: Array<{ url: string; shareCode: string; password: string }> = []
  const re = /https?:\/\/(?:115\.com|115cdn\.com|anxia\.com)\/s\/([a-zA-Z0-9]+)(?:\?[^\s\u4e00-\u9fa5]*)?/gi
  const globalPwd = text.match(/(?:提取码|访问码|密码|password)[：:\s=]*([a-zA-Z0-9]{4})\b/i)?.[1] || ''
  let m: RegExpExecArray | null
  const seen = new Set<string>()
  while ((m = re.exec(text)) !== null) {
    const fullUrl = m[0]
    const shareCode = m[1]
    if (seen.has(shareCode.toLowerCase())) continue
    seen.add(shareCode.toLowerCase())
    const urlPwd = fullUrl.match(/password=([a-zA-Z0-9]{4})/i)?.[1] || globalPwd
    matches.push({ url: fullUrl, shareCode, password: urlPwd })
  }
  return matches
})

const counts = computed(() => {
  const list = jobs.value
  return {
    all: list.length,
    active: list.filter(j => j.status === 'transferring' || j.status === 'organizing').length,
    waiting: list.filter(j => j.status === 'waiting_match').length,
    completed: list.filter(j => j.status === 'completed').length,
    failed: list.filter(j => j.status === 'failed').length,
    today: list.filter(j => j.createdAt.startsWith('2026-12-14')).length,
  }
})

const filteredJobs = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return jobs.value.filter(j => {
    if (statusFilter.value === 'active' && !['transferring', 'organizing'].includes(j.status)) return false
    if (statusFilter.value === 'waiting' && j.status !== 'waiting_match') return false
    if (statusFilter.value === 'completed' && j.status !== 'completed') return false
    if (statusFilter.value === 'failed' && j.status !== 'failed') return false
    if (!q) return true
    return `${j.title} ${j.originalTitle || ''} ${j.id} ${j.shareUrl} ${j.episodeSummary || ''}`.toLowerCase().includes(q)
  })
})

interface GroupedItem {
  key: string
  lead: DemoJob
  items: DemoJob[]
}

const displayGroups = computed<GroupedItem[]>(() => {
  if (!groupByWork.value) {
    return filteredJobs.value.map(j => ({ key: j.id, lead: j, items: [j] }))
  }
  const map = new Map<string, DemoJob[]>()
  for (const j of filteredJobs.value) {
    const arr = map.get(j.groupKey) || []
    arr.push(j)
    map.set(j.groupKey, arr)
  }
  return Array.from(map.entries()).map(([key, items]) => ({
    key,
    lead: items[0],
    items,
  }))
})

const selectedJob = computed(() => {
  return jobs.value.find(j => j.id === selectedJobId.value) || filteredJobs.value[0] || jobs.value[0] || null
})

function posterUrl(job: DemoJob): string {
  if (!job.tmdbId || !job.tmdbKind || failedPosters[job.id]) return ''
  return `/api/v1/media/poster?kind=${job.tmdbKind}&tmdb_id=${job.tmdbId}&w=180`
}

function sourceText(src: DemoJob['source']): string {
  if (src === 'wecom') return '企微投递'
  if (src === 'rss') return '聚合追更'
  return 'Web 投递'
}

function selectJob(job: DemoJob) {
  selectedJobId.value = job.id
  if (props.layout === 'a') {
    drawerOpen.value = true
  }
}

function applyPreset(text: string) {
  rawInput.value = text
  probeResult.value = null
}

function runProbe() {
  if (!parsedLinks.value.length) {
    pushToast('请先粘贴包含 115 分享链接的文本', 'warn')
    return
  }
  probing.value = true
  probeResult.value = null
  window.setTimeout(() => {
    probing.value = false
    probeResult.value = {
      valid: true,
      title: '塔尔萨之王 (2022) · Season 04',
      kind: 'tv',
      tmdbId: 153312,
      videoCount: 10,
      totalSize: '44.8 GB',
      inLibraryCount: 9,
      deltaCount: 1,
      sampleName: 'Tulsa.King.S04E10.2160p.AMZN.WEB-DL.DDP5.1.Atmos.H.265-FLUX.mkv',
    }
    pushToast('探测完成：链接有效，将增量转存 1 集新内容', 'ok')
  }, 550)
}

function submitDemo() {
  if (!parsedLinks.value.length) {
    pushToast('未识别到有效的 115 分享链接', 'warn')
    return
  }
  submitting.value = true
  window.setTimeout(() => {
    submitting.value = false
    const count = parsedLinks.value.length
    const first = parsedLinks.value[0]
    const newId = `job-demo-${Date.now().toString(36).slice(-5)}`
    const newJob: DemoJob = {
      id: newId,
      title: probeResult.value ? '塔尔萨之王' : `新投递分享 (${first.shareCode})`,
      originalTitle: probeResult.value ? 'Tulsa King' : undefined,
      year: probeResult.value ? 2022 : undefined,
      source: 'web',
      tmdbKind: 'tv',
      tmdbId: probeResult.value ? 153312 : undefined,
      status: 'transferring',
      quality: '2160P WEB-DL ATMOS',
      episodeSummary: count > 1 ? `批量投递 ${count} 条链接中的第 1 条` : 'Season 04 · 第 10 集（演示实时进度）',
      createdAt: '2026-12-14 11:42',
      updatedAt: '2026-12-14 11:42',
      shareUrl: first.url,
      shareUpdate: true,
      sourcePath: `接收目录 / [接收中-${newId.slice(-6)}]`,
      targetPath: '整理目录 / 电视剧 / 欧美剧 / 塔尔萨之王 (2022) / Season 04 / 塔尔萨之王 - S04E10.mkv',
      stepStage: 1,
      videoCount: 1,
      totalSize: '4.52 GB',
      files: [
        {
          name: '塔尔萨之王 - S04E10 - 离职面谈.mkv',
          size: '4.52 GB',
          strmReady: false,
          quality: '2160P Atmos',
        },
      ],
      posterGrad: 'linear-gradient(145deg, #2563eb 0%, #0f172a 100%)',
      groupKey: 'tv:153312',
    }
    jobs.value.unshift(newJob)
    selectedJobId.value = newId
    probeResult.value = null
    pushToast(
      `演示提交成功：已加入 ${count} 条分享任务${alsoSubscribe.value ? '，并同步建立 115 分享追更' : ''}`,
      'ok',
    )
    // Animate through the 4 pipeline stages so the user can watch the progress track live
    window.setTimeout(() => {
      newJob.stepStage = 2
      newJob.status = 'organizing'
    }, 1200)
    window.setTimeout(() => {
      newJob.stepStage = 3
    }, 2400)
    window.setTimeout(() => {
      newJob.stepStage = 4
      newJob.status = 'completed'
      newJob.files[0].strmReady = true
    }, 3600)
  }, 450)
}

function runMaint(kind: 'inc' | 'full' | 'cleanup') {
  opBusy.value = kind
  window.setTimeout(() => {
    opBusy.value = ''
    if (kind === 'inc') pushToast('演示：增量整理接收目录完成（新排队 0，跳过 38）', 'ok')
    else if (kind === 'full') pushToast('演示：全量核对接收目录完成（全部归档健康）', 'ok')
    else pushToast('演示：到期清理完成（当前 38 项均未到 7 天期限）', 'ok')
  }, 600)
}

function copyText(text: string) {
  if (!text) return
  void navigator.clipboard?.writeText(text)
  pushToast('已复制路径到剪贴板', 'ok')
}

const pipelineSteps = ['接收', '识别', '归档', 'STRM']

function stepStatus(job: DemoJob, idx: number): 'done' | 'active' | 'warn' | 'fail' | 'idle' {
  const stepNum = idx + 1
  if (job.stepFailed && stepNum === job.stepStage) return 'fail'
  if (job.stepWaiting && stepNum === job.stepStage) return 'warn'
  if (job.status === 'completed') return 'done'
  if (stepNum < job.stepStage) return 'done'
  if (stepNum === job.stepStage) return 'active'
  return 'idle'
}
</script>

<template>
  <div class="dt-canvas" :data-theme="props.mode">
    <div class="dt-shell">
      <!-- Authentic Module Hero Header (exact match to live IngestView) -->
      <section class="module-hero tone-blue">
        <div class="module-hero-row">
          <div class="module-hero-brand">
            <span class="module-emblem blue" aria-hidden="true"><ArrowDownToLine :size="18" /></span>
            <div class="module-hero-copy">
              <h1 class="module-hero-title">入库与追更</h1>
              <p class="module-hero-sub">统一管理 115 分享转存、连载追更订阅、115 离线下载、qBittorrent 协作下载、本地上传及媒体库同步。</p>
            </div>
          </div>
          <div class="tab-bar" role="tablist">
            <button type="button" class="tab-btn active">
              <ArrowDownToLine :size="14" /> 分享转存
              <span v-if="counts.active > 0" class="tab-count num">{{ counts.active }}</span>
            </button>
            <button type="button" class="tab-btn" @click="pushToast('此为 /demo 分享转存 UI 预览页', 'info')">
              <Rss :size="14" /> 追更订阅
            </button>
            <button type="button" class="tab-btn" @click="pushToast('此为 /demo 分享转存 UI 预览页', 'info')">
              <Magnet :size="14" /> 离线下载
            </button>
            <button type="button" class="tab-btn" @click="pushToast('此为 /demo 分享转存 UI 预览页', 'info')">
              <Download :size="14" /> qB 下载
            </button>
            <button type="button" class="tab-btn" @click="pushToast('此为 /demo 分享转存 UI 预览页', 'info')">
              <Upload :size="14" /> 本地上传
            </button>
            <button type="button" class="tab-btn" @click="pushToast('此为 /demo 分享转存 UI 预览页', 'info')">
              <RefreshCw :size="14" /> 媒体同步
            </button>
          </div>
        </div>
      </section>

      <!-- Inline Comparison Banner so the user can switch Scheme A / B effortlessly -->
      <div class="dt-preview-banner">
        <div class="dt-preview-banner-left">
          <Sparkles :size="15" class="dt-spark" />
          <span>
            <strong>分享转存工作台 · 交互原型预览</strong>（可点击下方示例快捷填入、探测、提交体验动态进度，或对比两种桌面布局）
          </span>
        </div>
        <div class="dt-layout-pills">
          <button
            type="button"
            class="dt-lpill"
            :class="{ active: props.layout === 'a' }"
            @click="emit('update:layout', 'a')"
          >
            方案 A · 海报卡片 + 右侧抽屉
          </button>
          <button
            type="button"
            class="dt-lpill"
            :class="{ active: props.layout === 'b' }"
            @click="emit('update:layout', 'b')"
          >
            方案 B · 宽屏左右主从分栏
          </button>
        </div>
      </div>

      <!-- PART 1: Two-Column Top Workbench (Left 65% Smart Dropzone + Right 35% Status & Receive Pod) -->
      <div class="dt-top-grid">
        <!-- Left: Smart Multi-Link Dropzone -->
        <section class="card dt-submit-card">
          <div class="dt-card-top">
            <div>
              <h2 class="card-title">投递 115 分享链接</h2>
              <p class="card-desc">直接粘贴整段 TG / 企微分享口令，或一次粘贴多条链接批量投递，自动识别提取码与增量补集。</p>
            </div>
            <div class="dt-preset-row">
              <span class="dt-preset-label">快捷试填：</span>
              <button
                v-for="p in samplePresets"
                :key="p.label"
                type="button"
                class="dt-preset-btn"
                @click="applyPreset(p.text)"
              >
                {{ p.label }}
              </button>
            </div>
          </div>

          <div class="dt-dropzone" :class="{ hasLinks: parsedLinks.length > 0 }">
            <textarea
              v-model="rawInput"
              class="dt-textarea"
              rows="3"
              placeholder="粘贴 115 分享链接或完整分享口令（支持一次粘贴多条，每行一条）&#10;例如：https://115.com/s/SHARE_CODE?password=xxxx"
            />
            <!-- Live Parsed Pills -->
            <div class="dt-parse-bar">
              <template v-if="parsedLinks.length > 0">
                <span class="dt-parse-ok">
                  <Link2 :size="12" /> 已识别 <strong>{{ parsedLinks.length }}</strong> 条 115 分享
                </span>
                <span v-for="lk in parsedLinks.slice(0, 3)" :key="lk.shareCode" class="dt-code-chip mono">
                  {{ lk.shareCode }}
                  <em v-if="lk.password">码:{{ lk.password }}</em>
                </span>
                <span v-if="parsedLinks.length > 3" class="dt-code-chip">+{{ parsedLinks.length - 3 }}</span>
              </template>
              <span v-else class="dt-parse-hint">粘贴后自动提取分享码与 4 位访问码</span>
            </div>
          </div>

          <!-- Pre-check Probe Result Card -->
          <div v-if="probeResult" class="dt-probe-card">
            <div class="dt-probe-head">
              <span class="dt-probe-badge ok"><ShieldCheck :size="13" /> 链接有效 · 探测通过</span>
              <strong>{{ probeResult.title }}</strong>
              <span class="chip accent">TMDB #{{ probeResult.tmdbId }}</span>
              <button type="button" class="dt-probe-close" @click="probeResult = null"><X :size="13" /></button>
            </div>
            <div class="dt-probe-meta">
              <span>共 <strong>{{ probeResult.videoCount }}</strong> 个视频（{{ probeResult.totalSize }}）</span>
              <span>· 库内已有 <strong>{{ probeResult.inLibraryCount }}</strong> 集</span>
              <span class="dt-probe-delta">· 本次增量转存 <strong>{{ probeResult.deltaCount }}</strong> 集新内容</span>
            </div>
            <div class="dt-probe-file mono">{{ probeResult.sampleName }}</div>
          </div>

          <!-- Action Footer -->
          <div class="dt-submit-foot">
            <div class="dt-submit-opts">
              <label class="dt-check-pill" :class="{ active: alsoSubscribe }">
                <input v-model="alsoSubscribe" type="checkbox" />
                <Rss :size="12" /> 同时加为 115 分享追更
              </label>
              <button type="button" class="btn btn-sm btn-ghost" @click="showAdvanced = !showAdvanced">
                {{ showAdvanced ? '收起 TMDB / 提取码' : '显式 TMDB / 提取码' }}
                <ChevronDown :size="13" :style="{ transform: showAdvanced ? 'rotate(180deg)' : undefined }" />
              </button>
            </div>

            <div class="dt-submit-btns">
              <button type="button" class="btn" :disabled="probing || !parsedLinks.length" @click="runProbe">
                <LoaderCircle v-if="probing" :size="14" class="spin" />
                <Search v-else :size="14" />
                {{ probing ? '探测中…' : '提交前探测' }}
              </button>
              <button type="button" class="btn btn-primary" :disabled="submitting || !parsedLinks.length" @click="submitDemo">
                <LoaderCircle v-if="submitting" :size="14" class="spin" />
                <ArrowDownToLine v-else :size="14" />
                {{ parsedLinks.length > 1 ? `批量投递 (${parsedLinks.length})` : '立即转存' }}
              </button>
            </div>
          </div>

          <div v-if="showAdvanced" class="form-grid form-grid-3 dt-adv-row">
            <label class="field">
              <span class="field-label">手动提取码（留空自动解析）</span>
              <input class="input mono" placeholder="如 a8k2" />
            </label>
            <label class="field">
              <span class="field-label">显式媒体类型</span>
              <select v-model="explicitKind" class="select">
                <option value="">自动识别</option>
                <option value="movie">电影</option>
                <option value="tv">电视剧</option>
              </select>
            </label>
            <label class="field">
              <span class="field-label">显式 TMDB ID</span>
              <input v-model="explicitTmdbId" class="input mono" placeholder="如 153312" />
            </label>
          </div>
        </section>

        <!-- Right: Status KPI Pod + Receive Directory Maintenance -->
        <section class="card dt-status-card">
          <div class="dt-kpi-grid">
            <button
              type="button"
              class="dt-kpi tone-ok"
              :class="{ active: statusFilter === 'completed' }"
              @click="statusFilter = statusFilter === 'completed' ? 'all' : 'completed'"
            >
              <span class="dt-kpi-label">今日入库</span>
              <strong class="dt-kpi-val num">{{ counts.today }}</strong>
              <span class="dt-kpi-sub">累计已完成 {{ counts.completed }}</span>
            </button>
            <button
              type="button"
              class="dt-kpi tone-info"
              :class="{ active: statusFilter === 'active' }"
              @click="statusFilter = statusFilter === 'active' ? 'all' : 'active'"
            >
              <span class="dt-kpi-label"><i class="dt-pulse-dot" /> 进行中</span>
              <strong class="dt-kpi-val num">{{ counts.active }}</strong>
              <span class="dt-kpi-sub">实时轮询 10s</span>
            </button>
            <button
              type="button"
              class="dt-kpi tone-warn"
              :class="{ active: statusFilter === 'waiting' }"
              @click="statusFilter = statusFilter === 'waiting' ? 'all' : 'waiting'"
            >
              <span class="dt-kpi-label">待人工确认</span>
              <strong class="dt-kpi-val num">{{ counts.waiting }}</strong>
              <span class="dt-kpi-sub">{{ counts.waiting > 0 ? '点击快速处理' : '全部已识别' }}</span>
            </button>
            <button
              type="button"
              class="dt-kpi tone-danger"
              :class="{ active: statusFilter === 'failed' }"
              @click="statusFilter = statusFilter === 'failed' ? 'all' : 'failed'"
            >
              <span class="dt-kpi-label">失败 / 失效</span>
              <strong class="dt-kpi-val num">{{ counts.failed }}</strong>
              <span class="dt-kpi-sub">空目录自动清理</span>
            </button>
          </div>

          <div class="dt-inbox-box">
            <div class="dt-inbox-head">
              <div class="dt-inbox-title">
                <FolderArchive :size="14" />
                <span>115 接收目录</span>
                <strong class="num">38 项</strong>
              </div>
              <button
                type="button"
                class="dt-policy-link"
                @click="pushToast('正式页点击直达：系统设置 → 115 与目录 → 接收目录清理策略', 'info')"
              >
                策略：7 天后清理 →
              </button>
            </div>
            <div class="dt-inbox-actions">
              <button type="button" class="btn btn-sm" :disabled="Boolean(opBusy)" @click="runMaint('inc')">
                <RefreshCw :size="12" :class="{ spin: opBusy === 'inc' }" /> 增量整理
              </button>
              <button type="button" class="btn btn-sm" :disabled="Boolean(opBusy)" @click="runMaint('full')">
                <RefreshCw :size="12" :class="{ spin: opBusy === 'full' }" /> 全量核对
              </button>
              <button type="button" class="btn btn-sm" :disabled="Boolean(opBusy)" @click="runMaint('cleanup')">
                <Trash2 :size="12" /> 清理到期
              </button>
            </div>
          </div>
        </section>
      </div>

      <!-- Attention Strip when Waiting or Failed exist -->
      <div v-if="(counts.waiting > 0 || counts.failed > 0) && statusFilter === 'all'" class="dt-attention-bar">
        <div class="dt-attention-copy">
          <AlertTriangle :size="15" />
          <span>
            当前有
            <strong v-if="counts.waiting > 0">{{ counts.waiting }} 条任务待确认 TMDB</strong>
            <template v-if="counts.waiting > 0 && counts.failed > 0">、</template>
            <strong v-if="counts.failed > 0">{{ counts.failed }} 条失败记录</strong>，建议优先处理。
          </span>
        </div>
        <div class="dt-attention-btns">
          <button v-if="counts.waiting > 0" type="button" class="btn btn-sm" @click="statusFilter = 'waiting'">
            只看待确认 ({{ counts.waiting }})
          </button>
          <button v-if="counts.failed > 0" type="button" class="btn btn-sm btn-ghost" @click="statusFilter = 'failed'">
            查看失败 ({{ counts.failed }})
          </button>
        </div>
      </div>

      <!-- Unified Filter & View Toolbar -->
      <div class="dt-toolbar">
        <div class="pill-row">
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

        <div class="dt-toolbar-right">
          <label class="search-box dt-search">
            <Search :size="14" />
            <input v-model="searchQuery" class="input" placeholder="搜索片名 / 集数 / 任务 ID…" />
          </label>
          <button
            type="button"
            class="btn btn-sm"
            :class="{ 'btn-primary': groupByWork }"
            title="同作品多集转存记录合并展示，减少刷屏"
            @click="groupByWork = !groupByWork"
          >
            <Layers :size="13" /> {{ groupByWork ? '已按作品折叠' : '按作品折叠' }}
          </button>
          <div class="dt-seg-mini">
            <button type="button" :class="{ active: viewScope === 'live' }" @click="viewScope = 'live'">
              <ListFilter :size="12" /> 实时队列
            </button>
            <button type="button" :class="{ active: viewScope === 'archive' }" @click="viewScope = 'archive'">
              <History :size="12" /> 历史归档
            </button>
          </div>
        </div>
      </div>

      <!-- PART 2: MAIN CONTENT — SCHEME A (Full Poster Cards + Slide Drawer) vs SCHEME B (Master-Detail Split) -->
      <div class="dt-main-area" :class="{ 'is-split': props.layout === 'b' }">
        <!-- Job Feed -->
        <div class="dt-feed">
          <template v-for="grp in displayGroups" :key="grp.key">
            <!-- Collapsed Multi-Episode Work Group Card -->
            <article v-if="groupByWork && grp.items.length > 1" class="card card-compact dt-group-card">
              <div class="dt-job-card-inner" @click="expandedGroups[grp.key] = !expandedGroups[grp.key]">
                <div class="dt-poster" :style="{ background: grp.lead.posterGrad }">
                  <img
                    v-if="posterUrl(grp.lead)"
                    :src="posterUrl(grp.lead)"
                    :alt="grp.lead.title"
                    @error="failedPosters[grp.lead.id] = true"
                  />
                  <span v-else class="dt-poster-fallback">
                    <Tv v-if="grp.lead.tmdbKind === 'tv'" :size="18" />
                    <Film v-else :size="18" />
                  </span>
                  <span class="dt-poster-count num">{{ grp.items.length }}</span>
                </div>

                <div class="dt-job-body">
                  <div class="dt-job-title-row">
                    <strong>{{ grp.lead.title }}</strong>
                    <span class="chip accent">合并 {{ grp.items.length }} 条任务</span>
                    <span v-if="grp.lead.quality" class="chip mono">{{ grp.lead.quality }}</span>
                  </div>
                  <div class="dt-job-sub">
                    <span>最新：{{ grp.lead.episodeSummary }}</span>
                    <span>· 最近更新 {{ grp.lead.updatedAt }}</span>
                  </div>
                </div>

                <div class="dt-job-right">
                  <StatusBadge :status="grp.lead.status" />
                  <ChevronDown
                    :size="16"
                    class="dt-chev"
                    :style="{ transform: expandedGroups[grp.key] ? 'rotate(180deg)' : undefined }"
                  />
                </div>
              </div>

              <div v-if="expandedGroups[grp.key]" class="dt-group-children">
                <div
                  v-for="subItem in grp.items"
                  :key="subItem.id"
                  class="dt-group-child-row"
                  :class="{ selected: selectedJob?.id === subItem.id }"
                  @click="selectJob(subItem)"
                >
                  <span class="dt-child-ep">{{ subItem.episodeSummary }}</span>
                  <span class="dt-child-meta num">{{ subItem.totalSize }} · {{ subItem.createdAt }}</span>
                  <StatusBadge :status="subItem.status" />
                </div>
              </div>
            </article>

            <!-- Standard Rich Poster Job Card -->
            <article
              v-else
              class="card card-compact dt-job-card"
              :class="{
                selected: props.layout === 'b' && selectedJob?.id === grp.lead.id,
                'is-waiting': grp.lead.status === 'waiting_match',
                'is-failed': grp.lead.status === 'failed',
              }"
              @click="selectJob(grp.lead)"
            >
              <div class="dt-job-card-inner">
                <!-- Poster Thumbnail -->
                <div class="dt-poster" :style="{ background: grp.lead.posterGrad }">
                  <img
                    v-if="posterUrl(grp.lead)"
                    :src="posterUrl(grp.lead)"
                    :alt="grp.lead.title"
                    @error="failedPosters[grp.lead.id] = true"
                  />
                  <span v-else class="dt-poster-fallback">
                    <Tv v-if="grp.lead.tmdbKind === 'tv'" :size="18" />
                    <Film v-else :size="18" />
                  </span>
                  <span v-if="grp.lead.tmdbKind" class="dt-poster-kind">
                    {{ grp.lead.tmdbKind === 'tv' ? '剧' : '影' }}
                  </span>
                </div>

                <!-- Main Info + 4-Step Pipeline -->
                <div class="dt-job-body">
                  <div class="dt-job-title-row">
                    <strong>{{ grp.lead.title }}</strong>
                    <span v-if="grp.lead.year" class="dt-year num">{{ grp.lead.year }}</span>
                    <span class="chip">{{ sourceText(grp.lead.source) }}</span>
                    <span v-if="grp.lead.quality" class="chip dt-q-chip">{{ grp.lead.quality }}</span>
                    <span v-if="grp.lead.shareUpdate" class="badge warn">增量更新</span>
                  </div>

                  <div class="dt-job-sub">
                    <span v-if="grp.lead.episodeSummary">{{ grp.lead.episodeSummary }}</span>
                    <span v-if="grp.lead.videoCount > 0" class="num">· {{ grp.lead.videoCount }} 个视频 ({{ grp.lead.totalSize }})</span>
                    <span class="num">· {{ grp.lead.createdAt }}</span>
                  </div>

                  <!-- 4-Step Micro Pipeline Track -->
                  <div class="dt-pipeline">
                    <template v-for="(label, idx) in pipelineSteps" :key="label">
                      <span class="dt-step" :class="'st-' + stepStatus(grp.lead, idx)">
                        <Check v-if="stepStatus(grp.lead, idx) === 'done'" :size="10" />
                        <LoaderCircle v-else-if="stepStatus(grp.lead, idx) === 'active'" :size="10" class="spin" />
                        <AlertTriangle v-else-if="stepStatus(grp.lead, idx) === 'warn'" :size="10" />
                        <XCircle v-else-if="stepStatus(grp.lead, idx) === 'fail'" :size="10" />
                        <i v-else class="dt-step-dot" />
                        {{ label }}
                      </span>
                      <span
                        v-if="idx < pipelineSteps.length - 1"
                        class="dt-step-line"
                        :class="{ filled: stepStatus(grp.lead, idx) === 'done' }"
                      />
                    </template>
                    <span v-if="grp.lead.error" class="dt-inline-err">{{ grp.lead.error }}</span>
                  </div>
                </div>

                <!-- Right Action Cluster -->
                <div class="dt-job-right" @click.stop>
                  <StatusBadge :status="grp.lead.status" />
                  <button
                    v-if="grp.lead.status === 'waiting_match'"
                    type="button"
                    class="btn btn-primary btn-sm"
                    @click="pushToast('正式页将打开「人工选择 TMDB / 废弃错链」核对弹窗', 'info')"
                  >
                    去确认
                  </button>
                  <button
                    v-else-if="grp.lead.status === 'failed'"
                    type="button"
                    class="btn btn-sm"
                    @click="pushToast('演示：已重新提交该任务', 'ok')"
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
            <strong>没有匹配当前筛选条件的转存任务</strong>
            <span>切换状态筛选或在上方粘贴新的 115 分享链接。</span>
          </div>
        </div>

        <!-- SCHEME B: Sticky Live Inspector Panel on the Right -->
        <aside v-if="props.layout === 'b' && selectedJob" class="card dt-inspector">
          <div class="dt-ins-hero">
            <div class="dt-ins-poster" :style="{ background: selectedJob.posterGrad }">
              <img
                v-if="posterUrl(selectedJob)"
                :src="posterUrl(selectedJob)"
                :alt="selectedJob.title"
                @error="failedPosters[selectedJob.id] = true"
              />
              <span v-else class="dt-poster-fallback">
                <Tv v-if="selectedJob.tmdbKind === 'tv'" :size="24" />
                <Film v-else :size="24" />
              </span>
            </div>
            <div class="dt-ins-head-copy">
              <div class="dt-ins-kicker">
                <StatusBadge :status="selectedJob.status" />
                <span class="chip">{{ sourceText(selectedJob.source) }}</span>
                <span v-if="selectedJob.tmdbId" class="chip accent mono">TMDB #{{ selectedJob.tmdbId }}</span>
              </div>
              <h3 class="dt-ins-title">{{ selectedJob.title }}</h3>
              <p class="dt-ins-sub">
                {{ selectedJob.episodeSummary || selectedJob.originalTitle || '分享转存任务详情' }}
              </p>
              <div class="dt-ins-meta mono">
                <span>ID: {{ selectedJob.id }}</span>
                <span><Clock :size="11" /> {{ selectedJob.updatedAt }}</span>
              </div>
            </div>
          </div>

          <div class="dt-ins-section">
            <span class="dt-sec-label">115 云端归档路径对照</span>
            <div class="dt-path-card">
              <div class="dt-path-row">
                <span class="dt-path-tag src">接收源</span>
                <span class="dt-path-val">{{ selectedJob.sourcePath || '空目录已自动清理' }}</span>
                <button
                  v-if="selectedJob.sourcePath"
                  type="button"
                  class="dt-copy-btn"
                  @click="copyText(selectedJob.sourcePath)"
                >
                  <Copy :size="12" />
                </button>
              </div>
              <div class="dt-path-arrow"><ArrowRight :size="13" /></div>
              <div class="dt-path-row">
                <span class="dt-path-tag dst">整理库</span>
                <span class="dt-path-val">{{ selectedJob.targetPath || '待确认 TMDB 后生成规范路径' }}</span>
                <button
                  v-if="selectedJob.targetPath"
                  type="button"
                  class="dt-copy-btn"
                  @click="copyText(selectedJob.targetPath)"
                >
                  <Copy :size="12" />
                </button>
              </div>
            </div>
          </div>

          <div class="dt-ins-section">
            <div class="dt-sec-head">
              <span class="dt-sec-label">包含文件明细</span>
              <span class="dt-sec-count num">{{ selectedJob.files.length }} 个视频 · {{ selectedJob.totalSize }}</span>
            </div>
            <div v-if="selectedJob.files.length" class="dt-file-list">
              <div v-for="f in selectedJob.files" :key="f.name" class="dt-file-row">
                <div class="dt-file-main">
                  <strong class="dt-file-name">{{ f.name }}</strong>
                  <span class="dt-file-meta num">{{ f.size }} <template v-if="f.quality">· {{ f.quality }}</template></span>
                </div>
                <span class="dt-strm-pill" :class="{ ready: f.strmReady }">
                  <CheckCircle2 v-if="f.strmReady" :size="12" />
                  <LoaderCircle v-else :size="12" class="spin" />
                  {{ f.strmReady ? 'STRM 就绪' : '处理中' }}
                </span>
              </div>
            </div>
            <div v-else class="dt-empty-mini">
              {{ selectedJob.error || '暂无视频文件明细' }}
            </div>
          </div>

          <div class="dt-ins-actions">
            <button type="button" class="btn btn-sm" @click="pushToast('演示：已重新读取 115 云端路径', 'ok')">
              <RefreshCw :size="12" /> 刷新路径
            </button>
            <button type="button" class="btn btn-sm" @click="pushToast('演示：打开 TMDB 纠错与手动匹配弹窗', 'info')">
              <Search :size="12" /> {{ selectedJob.status === 'completed' ? '纠错匹配' : '人工选 TMDB' }}
            </button>
            <button type="button" class="btn btn-sm" @click="pushToast('演示：已重新入队整理', 'ok')">
              <RefreshCw :size="12" /> 重新整理
            </button>
            <button type="button" class="btn btn-sm btn-ghost" @click="pushToast('演示：跳转日志筛选该任务 ID', 'info')">
              查看日志
            </button>
          </div>
        </aside>
      </div>

      <!-- SCHEME A: Slide-Out Right Detail Drawer -->
      <div v-if="props.layout === 'a' && drawerOpen && selectedJob" class="drawer-backdrop" @click="drawerOpen = false">
        <aside class="drawer-panel dt-drawer" @click.stop>
          <div class="dt-drawer-head">
            <strong>转存任务详情</strong>
            <button type="button" class="btn btn-ghost btn-icon" @click="drawerOpen = false"><X :size="16" /></button>
          </div>
          <div class="dt-drawer-body">
            <div class="dt-ins-hero">
              <div class="dt-ins-poster" :style="{ background: selectedJob.posterGrad }">
                <img
                  v-if="posterUrl(selectedJob)"
                  :src="posterUrl(selectedJob)"
                  :alt="selectedJob.title"
                  @error="failedPosters[selectedJob.id] = true"
                />
                <span v-else class="dt-poster-fallback">
                  <Tv v-if="selectedJob.tmdbKind === 'tv'" :size="24" />
                  <Film v-else :size="24" />
                </span>
              </div>
              <div class="dt-ins-head-copy">
                <div class="dt-ins-kicker">
                  <StatusBadge :status="selectedJob.status" />
                  <span class="chip">{{ sourceText(selectedJob.source) }}</span>
                  <span v-if="selectedJob.tmdbId" class="chip accent mono">TMDB #{{ selectedJob.tmdbId }}</span>
                </div>
                <h3 class="dt-ins-title">{{ selectedJob.title }}</h3>
                <p class="dt-ins-sub">{{ selectedJob.episodeSummary || selectedJob.originalTitle }}</p>
                <div class="dt-ins-meta mono">
                  <span>{{ selectedJob.id }}</span>
                  <span>{{ selectedJob.updatedAt }}</span>
                </div>
              </div>
            </div>

            <div class="dt-ins-section">
              <span class="dt-sec-label">115 云端归档路径对照</span>
              <div class="dt-path-card">
                <div class="dt-path-row">
                  <span class="dt-path-tag src">接收源</span>
                  <span class="dt-path-val">{{ selectedJob.sourcePath || '空目录已自动清理' }}</span>
                  <button
                    v-if="selectedJob.sourcePath"
                    type="button"
                    class="dt-copy-btn"
                    @click="copyText(selectedJob.sourcePath)"
                  >
                    <Copy :size="12" />
                  </button>
                </div>
                <div class="dt-path-arrow"><ArrowRight :size="13" /></div>
                <div class="dt-path-row">
                  <span class="dt-path-tag dst">整理库</span>
                  <span class="dt-path-val">{{ selectedJob.targetPath || '待确认 TMDB 后生成规范路径' }}</span>
                  <button
                    v-if="selectedJob.targetPath"
                    type="button"
                    class="dt-copy-btn"
                    @click="copyText(selectedJob.targetPath)"
                  >
                    <Copy :size="12" />
                  </button>
                </div>
              </div>
            </div>

            <div class="dt-ins-section">
              <div class="dt-sec-head">
                <span class="dt-sec-label">包含文件明细</span>
                <span class="dt-sec-count num">{{ selectedJob.files.length }} 个视频 · {{ selectedJob.totalSize }}</span>
              </div>
              <div v-if="selectedJob.files.length" class="dt-file-list">
                <div v-for="f in selectedJob.files" :key="f.name" class="dt-file-row">
                  <div class="dt-file-main">
                    <strong class="dt-file-name">{{ f.name }}</strong>
                    <span class="dt-file-meta num">{{ f.size }} <template v-if="f.quality">· {{ f.quality }}</template></span>
                  </div>
                  <span class="dt-strm-pill" :class="{ ready: f.strmReady }">
                    <CheckCircle2 v-if="f.strmReady" :size="12" />
                    <LoaderCircle v-else :size="12" class="spin" />
                    {{ f.strmReady ? 'STRM 就绪' : '处理中' }}
                  </span>
                </div>
              </div>
              <div v-else class="dt-empty-mini">{{ selectedJob.error || '暂无视频文件明细' }}</div>
            </div>
          </div>
          <div class="dt-drawer-foot">
            <button type="button" class="btn btn-sm" @click="pushToast('演示：已重新读取 115 云端路径', 'ok')">
              <RefreshCw :size="12" /> 刷新路径
            </button>
            <button type="button" class="btn btn-sm" @click="pushToast('演示：打开 TMDB 纠错与手动匹配弹窗', 'info')">
              <Search :size="12" /> {{ selectedJob.status === 'completed' ? '纠错匹配' : '人工选 TMDB' }}
            </button>
            <button type="button" class="btn btn-sm btn-primary" @click="pushToast('演示：已重新入队整理', 'ok')">
              <RefreshCw :size="12" /> 重新整理
            </button>
          </div>
        </aside>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dt-canvas {
  min-height: 100vh;
  background: var(--bg-mesh);
  color: var(--text-primary);
  padding: 74px 24px 48px;
}

.dt-shell {
  max-width: 1380px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

/* Comparison Banner */
.dt-preview-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  padding: 10px 14px;
  border-radius: 14px;
  border: 1px solid var(--accent-border);
  background: var(--accent-soft);
  font-size: 12.5px;
}

.dt-preview-banner-left {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--text-primary);
}

.dt-spark {
  color: var(--accent);
  flex-shrink: 0;
}

.dt-layout-pills {
  display: inline-flex;
  gap: 4px;
  padding: 3px;
  border-radius: 10px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
}

.dt-lpill {
  border: 0;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  padding: 6px 12px;
  border-radius: 8px;
  cursor: pointer;
  transition: all 0.15s ease;
}

.dt-lpill.active {
  background: var(--accent-grad);
  color: #fff;
  box-shadow: 0 4px 12px -3px rgba(37, 99, 235, 0.45);
}

/* Part 1: Two-Column Top Workbench */
.dt-top-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.75fr) minmax(300px, 1fr);
  gap: 16px;
  align-items: stretch;
}

.dt-submit-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.dt-card-top {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.dt-preset-row {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: wrap;
}

.dt-preset-label {
  font-size: 11.5px;
  color: var(--text-muted);
}

.dt-preset-btn {
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  color: var(--text-secondary);
  font-size: 11px;
  font-weight: 600;
  padding: 3px 8px;
  border-radius: 999px;
  cursor: pointer;
}

.dt-preset-btn:hover {
  border-color: var(--accent-border);
  color: var(--accent);
}

.dt-dropzone {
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

.dt-dropzone.hasLinks {
  border-style: solid;
  border-color: var(--accent-border);
}

.dt-textarea {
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

.dt-parse-bar {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  padding-top: 6px;
  border-top: 1px solid var(--border-subtle);
  font-size: 11.5px;
}

.dt-parse-ok {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--status-ok);
  font-weight: 600;
}

.dt-parse-hint {
  color: var(--text-muted);
}

.dt-code-chip {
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

.dt-code-chip em {
  font-style: normal;
  color: var(--accent);
  font-weight: 700;
}

.dt-probe-card {
  padding: 10px 12px;
  border-radius: 12px;
  border: 1px solid rgba(16, 185, 129, 0.35);
  background: var(--status-ok-bg);
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.dt-probe-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  font-size: 13px;
}

.dt-probe-badge.ok {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11.5px;
  font-weight: 700;
  color: var(--status-ok);
}

.dt-probe-close {
  margin-left: auto;
  border: 0;
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
}

.dt-probe-meta {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  font-size: 12px;
  color: var(--text-secondary);
}

.dt-probe-delta {
  color: var(--status-ok);
}

.dt-probe-file {
  font-size: 11px;
  color: var(--text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dt-submit-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  margin-top: auto;
}

.dt-submit-opts,
.dt-submit-btns {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.dt-check-pill {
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

.dt-check-pill input {
  margin: 0;
}

.dt-check-pill.active {
  border-color: var(--accent-border);
  background: var(--accent-soft);
  color: var(--accent);
}

.dt-adv-row {
  padding-top: 8px;
  border-top: 1px dashed var(--border-subtle);
}

/* Right Status & Receive Pod */
.dt-status-card {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 12px;
}

.dt-kpi-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 9px;
}

.dt-kpi {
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

.dt-kpi:hover {
  transform: translateY(-1px);
  border-color: var(--accent-border);
}

.dt-kpi.active {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px var(--accent-soft);
}

.dt-kpi-label {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-muted);
}

.dt-kpi-val {
  font-size: 22px;
  font-weight: 800;
  line-height: 1.15;
  color: var(--text-primary);
}

.dt-kpi.tone-ok .dt-kpi-val { color: var(--status-ok); }
.dt-kpi.tone-info .dt-kpi-val { color: var(--status-info); }
.dt-kpi.tone-warn .dt-kpi-val { color: var(--status-warn); }
.dt-kpi.tone-danger .dt-kpi-val { color: var(--status-danger); }

.dt-kpi-sub {
  font-size: 11px;
  color: var(--text-muted);
}

.dt-pulse-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--status-info);
  box-shadow: 0 0 0 3px var(--status-info-bg);
}

.dt-inbox-box {
  padding: 10px 12px;
  border-radius: 13px;
  background: var(--bg-inset);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 9px;
}

.dt-inbox-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.dt-inbox-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  font-weight: 700;
  color: var(--text-primary);
}

.dt-policy-link {
  border: 0;
  background: transparent;
  color: var(--accent);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  padding: 0;
}

.dt-inbox-actions {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 6px;
}

.dt-inbox-actions .btn {
  justify-content: center;
  padding-left: 6px;
  padding-right: 6px;
}

/* Attention Strip */
.dt-attention-bar {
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

.dt-attention-copy {
  display: flex;
  align-items: center;
  gap: 8px;
}

.dt-attention-copy svg {
  color: var(--status-warn);
  flex-shrink: 0;
}

.dt-attention-btns {
  display: flex;
  gap: 6px;
}

/* Unified Toolbar */
.dt-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.dt-toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.dt-search {
  width: 230px;
}

.dt-seg-mini {
  display: inline-flex;
  padding: 3px;
  border-radius: 10px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
}

.dt-seg-mini button {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: 0;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  padding: 5px 10px;
  border-radius: 7px;
  cursor: pointer;
}

.dt-seg-mini button.active {
  background: var(--bg-elevated);
  color: var(--accent);
  box-shadow: var(--btn-bevel);
}

/* Main Area: Scheme A (Single Rich Feed) vs Scheme B (Split Master-Detail) */
.dt-main-area {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
  align-items: start;
}

.dt-main-area.is-split {
  grid-template-columns: minmax(0, 1.32fr) minmax(360px, 1fr);
}

.dt-feed {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-width: 0;
}

/* Poster Job Cards */
.dt-job-card,
.dt-group-card {
  cursor: pointer;
  transition: transform 0.14s ease, border-color 0.15s ease, box-shadow 0.15s ease;
}

.dt-job-card:hover,
.dt-group-card:hover {
  border-color: var(--accent-border);
  transform: translateY(-1px);
}

.dt-job-card.selected {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px var(--accent-soft), var(--shadow-sm);
}

.dt-job-card.is-waiting {
  border-left: 3px solid var(--status-warn);
}

.dt-job-card.is-failed {
  border-left: 3px solid var(--status-danger);
}

.dt-job-card-inner {
  display: flex;
  align-items: center;
  gap: 14px;
}

.dt-poster {
  position: relative;
  width: 46px;
  height: 66px;
  border-radius: 9px;
  overflow: hidden;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  box-shadow: 0 4px 12px rgba(15, 23, 42, 0.2);
}

.dt-poster img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.dt-poster-fallback {
  color: rgba(255, 255, 255, 0.88);
}

.dt-poster-kind,
.dt-poster-count {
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

.dt-job-body {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.dt-job-title-row {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
}

.dt-job-title-row strong {
  font-size: 14.5px;
  font-weight: 700;
  color: var(--text-primary);
}

.dt-year {
  font-size: 12px;
  color: var(--text-muted);
}

.dt-q-chip {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 10.5px;
  background: var(--accent-soft);
  color: var(--accent);
  border-color: var(--accent-border);
}

.dt-job-sub {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: 12px;
  color: var(--text-secondary);
}

/* 4-Step Pipeline Track */
.dt-pipeline {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: wrap;
  margin-top: 2px;
}

.dt-step {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  font-size: 11px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 999px;
}

.dt-step.st-done {
  color: var(--status-ok);
  background: var(--status-ok-bg);
}

.dt-step.st-active {
  color: var(--status-info);
  background: var(--status-info-bg);
}

.dt-step.st-warn {
  color: var(--status-warn);
  background: var(--status-warn-bg);
}

.dt-step.st-fail {
  color: var(--status-danger);
  background: var(--status-danger-bg);
}

.dt-step.st-idle {
  color: var(--text-muted);
  background: var(--status-neutral-bg);
}

.dt-step-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: currentColor;
  opacity: 0.55;
}

.dt-step-line {
  width: 14px;
  height: 2px;
  border-radius: 2px;
  background: var(--border-subtle);
}

.dt-step-line.filled {
  background: var(--status-ok);
  opacity: 0.65;
}

.dt-inline-err {
  font-size: 11.5px;
  color: var(--status-danger);
  margin-left: 4px;
}

.dt-job-right {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-shrink: 0;
}

.dt-chev {
  color: var(--text-muted);
  transition: transform 0.15s ease;
}

.dt-group-children {
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px dashed var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.dt-group-child-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 7px 10px;
  border-radius: 9px;
  background: var(--bg-inset);
  font-size: 12.5px;
}

.dt-group-child-row.selected {
  outline: 1.5px solid var(--accent);
}

.dt-child-ep {
  font-weight: 600;
  color: var(--text-primary);
}

.dt-child-meta {
  margin-left: auto;
  font-size: 11.5px;
  color: var(--text-muted);
}

/* Inspector Panel (Scheme B) & Drawer (Scheme A) */
.dt-inspector {
  position: sticky;
  top: 72px;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.dt-ins-hero {
  display: flex;
  gap: 14px;
  align-items: flex-start;
}

.dt-ins-poster {
  width: 72px;
  height: 104px;
  border-radius: 12px;
  overflow: hidden;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  box-shadow: var(--shadow-sm);
}

.dt-ins-poster img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.dt-ins-head-copy {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.dt-ins-kicker {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.dt-ins-title {
  margin: 0;
  font-size: 17px;
  font-weight: 800;
  color: var(--text-primary);
}

.dt-ins-sub {
  margin: 0;
  font-size: 12.5px;
  color: var(--text-secondary);
}

.dt-ins-meta {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
  font-size: 11px;
  color: var(--text-muted);
}

.dt-ins-meta span {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.dt-ins-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.dt-sec-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.dt-sec-label {
  font-size: 11.5px;
  font-weight: 700;
  color: var(--text-muted);
  text-transform: uppercase;
  letter-spacing: 0.04em;
}

.dt-sec-count {
  font-size: 11.5px;
  color: var(--text-muted);
}

.dt-path-card {
  padding: 10px 12px;
  border-radius: 12px;
  background: var(--bg-inset);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.dt-path-row {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  font-size: 12px;
}

.dt-path-tag {
  flex-shrink: 0;
  font-size: 10.5px;
  font-weight: 700;
  padding: 2px 6px;
  border-radius: 6px;
}

.dt-path-tag.src {
  background: var(--status-neutral-bg);
  color: var(--text-secondary);
}

.dt-path-tag.dst {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.dt-path-val {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
  line-height: 1.45;
  color: var(--text-primary);
}

.dt-copy-btn {
  border: 0;
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
  padding: 2px;
}

.dt-copy-btn:hover {
  color: var(--accent);
}

.dt-path-arrow {
  display: flex;
  justify-content: center;
  color: var(--accent);
  opacity: 0.7;
}

.dt-file-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.dt-file-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 9px 11px;
  border-radius: 10px;
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
}

.dt-file-main {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.dt-file-name {
  font-size: 12.5px;
  color: var(--text-primary);
  overflow-wrap: anywhere;
}

.dt-file-meta {
  font-size: 11px;
  color: var(--text-muted);
}

.dt-strm-pill {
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

.dt-strm-pill.ready {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.dt-empty-mini {
  padding: 12px;
  border-radius: 10px;
  background: var(--bg-inset);
  font-size: 12px;
  color: var(--text-muted);
}

.dt-ins-actions {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
  padding-top: 8px;
  border-top: 1px dashed var(--border-subtle);
}

/* Scheme A Slide Drawer */
.dt-drawer {
  width: min(520px, 100%);
}

.dt-drawer-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 18px;
  border-bottom: 1px solid var(--border-subtle);
  font-size: 15px;
}

.dt-drawer-body {
  flex: 1;
  overflow-y: auto;
  padding: 18px;
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.dt-drawer-foot {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  padding: 14px 18px;
  border-top: 1px solid var(--border-subtle);
  background: var(--bg-inset);
}

@media (max-width: 1040px) {
  .dt-top-grid,
  .dt-main-area.is-split {
    grid-template-columns: 1fr;
  }
  .dt-inspector {
    position: static;
  }
}

@media (max-width: 680px) {
  .dt-canvas {
    padding: 70px 12px 32px;
  }
  .dt-job-card-inner {
    flex-wrap: wrap;
  }
  .dt-job-right {
    width: 100%;
    justify-content: flex-end;
  }
  .dt-search {
    width: 100%;
  }
}
</style>

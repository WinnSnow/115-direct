<script setup lang="ts">
import {
  ArrowDownToLine,
  ArrowLeft,
  Check,
  CheckCircle2,
  ChevronDown,
  CloudDownload,
  Compass,
  Copy,
  Download,
  Film,
  LayoutGrid,
  Link2,
  List,
  Magnet,
  MoreHorizontal,
  Plus,
  RefreshCw,
  Rss,
  Search,
  Settings2,
  Share2,
  ShieldCheck,
  Sparkles,
  Star,
  Trash2,
  Tv,
  Upload,
  Webhook,
  X,
  Zap,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { pushToast } from '../../stores/app'

export type SubsLayoutMode = 'a' | 'b'

const props = defineProps<{
  layout: SubsLayoutMode
  mode: 'light' | 'dark'
}>()

const emit = defineEmits<{
  (e: 'update:layout', val: SubsLayoutMode): void
}>()

type AView = 'subs' | 'share' | 'discover' | 'search'
type BView = 'subs' | 'discover' | 'search'
type Lifecycle = 'subscribing' | 'incomplete' | 'completed'
type SourceKind = 'rss' | 'share115'

interface EpisodeCell {
  ep: number
  status: 'organized' | 'organizing' | 'downloading' | 'failed' | 'missing' | 'unaired'
}

interface DemoSub {
  id: string
  name: string
  kind: 'tv' | 'movie'
  sourceKind: SourceKind
  lifecycle: Lifecycle
  quality: string
  delivery: '115' | 'cms'
  tmdbId?: number
  statusLabel: string
  statusTone: 'info' | 'warn' | 'err' | 'done' | 'muted'
  metaLine: string
  scheduleLine: string
  scheduleTone: 'active' | 'slow' | 'sleep'
  organized: number
  organizing: number
  downloading: number
  missing: number
  total: number
  digest: string
  digestTone: 'ok' | 'active' | 'missing' | 'muted'
  smartSchedule: boolean
  enabled: boolean
  sourcesLabel: string
  shareUrl?: string
  intervalLabel: string
  lastChecked: string
  posterGrad: string
  episodes?: EpisodeCell[]
}

interface DiscoverCard {
  id: string
  title: string
  kind: 'tv' | 'movie'
  year: number
  rating: number
  info: string
  badge?: string
  badgeTone?: 'ok' | 'warn' | 'lib'
  grad: string
}

interface SearchHit {
  id: string
  title: string
  channel: 'share115' | 'magnet' | 'pt'
  epLabel: string
  quality: string
  group: string
  source: string
  state: 'ready' | 'upgrade' | 'inlib'
  stateLabel: string
}

const aView = ref<AView>('subs')
const bView = ref<BView>('subs')
const statusTab = ref<Lifecycle>('subscribing')
const viewMode = ref<'grid' | 'list'>('grid')
const keyword = ref('')
const sourceFilter = ref<'all' | SourceKind>('all')
const busyId = ref('')
const checkingAll = ref(false)
const syncingOffline = ref(false)

// Menus & drawers
const openMenu = ref<'' | 'maint' | 'add'>('')
const showExtDrawer = ref(false)
const extTab = ref<'rss' | 'pansou' | 'cms' | 'webhook'>('rss')
const showShareModal = ref(false)
const detailSubId = ref('')
const webhookEnabled = ref(true)
const webhookToken = ref('9f2a8c1e74d0b63e5210a94c8f7e6b2d')

const discoverCat = ref('cn_tv')
const discoverQuery = ref('')
const discoverKind = ref<'' | 'tv' | 'movie'>('')

const searchQuery = ref('凡人修仙传')
const searchChannel = ref<'all' | 'share115' | 'magnet'>('all')
const searchMinRes = ref(2160)

const shareForm = reactive({
  url: '',
  name: '',
  interval: '每 6 小时',
  tmdbId: '',
  checkNow: true,
})

const customFeeds = ref([
  { id: 'f1', name: 'PTTime 4K 剧集', url: 'https://www.pttime.org/torrentrss.php?passkey=••••••••', enabled: true, def: true },
  { id: 'f2', name: 'Mikan 国漫直连', url: 'https://mikanani.me/RSS/Bangumi?bangumiId=3141', enabled: true, def: true },
])

const subs = ref<DemoSub[]>([
  {
    id: 's1',
    name: '凡人修仙传',
    kind: 'tv',
    sourceKind: 'rss',
    lifecycle: 'subscribing',
    quality: '4K',
    delivery: '115',
    tmdbId: 106449,
    statusLabel: '离线中 68%',
    statusTone: 'warn',
    metaLine: 'TMDB 连载中 · 126 / 156 集 · 下集 周六',
    scheduleLine: '播出窗口高频唤醒 · 下次搜索 10:30',
    scheduleTone: 'active',
    organized: 126,
    organizing: 1,
    downloading: 1,
    missing: 0,
    total: 156,
    digest: 'E127 离线中 · 18.4 MB/s',
    digestTone: 'active',
    smartSchedule: true,
    enabled: true,
    sourcesLabel: '跟随默认 · PanSou、TG、PTTime',
    intervalLabel: '每 1 小时',
    lastChecked: '3 分钟前',
    posterGrad: 'linear-gradient(155deg, #2563eb 0%, #1d4ed8 46%, #0f172a 100%)',
    episodes: Array.from({ length: 16 }, (_, i) => ({
      ep: 118 + i,
      status: i < 9 ? 'organized' : i === 9 ? 'organizing' : i === 10 ? 'downloading' : 'unaired',
    })),
  },
  {
    id: 's2',
    name: '塔尔萨之王 第四季',
    kind: 'tv',
    sourceKind: 'rss',
    lifecycle: 'subscribing',
    quality: '4K',
    delivery: '115',
    tmdbId: 153312,
    statusLabel: '订阅中',
    statusTone: 'info',
    metaLine: 'TMDB 连载中 · 9 / 10 集 · 下集 周日',
    scheduleLine: '等待播出日唤醒 · 下次搜索 明日 08:00',
    scheduleTone: 'sleep',
    organized: 9,
    organizing: 0,
    downloading: 0,
    missing: 0,
    total: 10,
    digest: 'S04E01–E09 已全部入库',
    digestTone: 'ok',
    smartSchedule: true,
    enabled: true,
    sourcesLabel: '跟随默认 · PanSou、PTTime',
    intervalLabel: '每 1 小时',
    lastChecked: '28 分钟前',
    posterGrad: 'linear-gradient(155deg, #7c3aed 0%, #4338ca 48%, #1e1b4b 100%)',
    episodes: Array.from({ length: 10 }, (_, i) => ({
      ep: i + 1,
      status: i < 9 ? 'organized' : 'unaired',
    })),
  },
  {
    id: 's3',
    name: '小城良方',
    kind: 'tv',
    sourceKind: 'rss',
    lifecycle: 'subscribing',
    quality: '1080P',
    delivery: 'cms',
    tmdbId: 249812,
    statusLabel: '整理中 2集',
    statusTone: 'info',
    metaLine: 'TMDB 连载中 · 14 / 36 集 · 下集 今晚',
    scheduleLine: '已到期，下个调度周期内搜索',
    scheduleTone: 'active',
    organized: 14,
    organizing: 2,
    downloading: 0,
    missing: 0,
    total: 36,
    digest: '自动推送至 CMS 独立账号',
    digestTone: 'active',
    smartSchedule: true,
    enabled: true,
    sourcesLabel: '自定义 · TG、PanSou',
    intervalLabel: '每 30 分钟',
    lastChecked: '刚刚',
    posterGrad: 'linear-gradient(155deg, #0891b2 0%, #0f766e 48%, #042f2e 100%)',
  },
  {
    id: 's4',
    name: '沧元图 第三季',
    kind: 'tv',
    sourceKind: 'share115',
    lifecycle: 'subscribing',
    quality: '4K',
    delivery: '115',
    tmdbId: 218304,
    statusLabel: '发现更新',
    statusTone: 'done',
    metaLine: '115 固定分享 · 上次新增 2 集',
    scheduleLine: '每 6 小时比对文件指纹',
    scheduleTone: 'sleep',
    organized: 39,
    organizing: 0,
    downloading: 0,
    missing: 0,
    total: 0,
    digest: '上次巡检发现 S03E38–E39 并已入队',
    digestTone: 'ok',
    smartSchedule: false,
    enabled: true,
    sourcesLabel: '115 固定分享目录',
    shareUrl: 'https://115.com/s/sw5cang39?password=m6q1',
    intervalLabel: '每 6 小时',
    lastChecked: '14 分钟前',
    posterGrad: 'linear-gradient(155deg, #0284c7 0%, #0369a1 50%, #0c4a6e 100%)',
  },
  {
    id: 's5',
    name: '仙逆',
    kind: 'tv',
    sourceKind: 'rss',
    lifecycle: 'incomplete',
    quality: '4K',
    delivery: '115',
    tmdbId: 230198,
    statusLabel: '未完成 · 缺 3 集',
    statusTone: 'warn',
    metaLine: 'TMDB 连载中 · 71 / 74 集',
    scheduleLine: '低频退避重搜 · 下次搜索 12:10',
    scheduleTone: 'slow',
    organized: 71,
    organizing: 0,
    downloading: 0,
    missing: 3,
    total: 74,
    digest: 'E42, E58, E74 候选链接已失效',
    digestTone: 'missing',
    smartSchedule: true,
    enabled: true,
    sourcesLabel: '跟随默认 · PanSou、TG、PTTime',
    intervalLabel: '每 1 小时',
    lastChecked: '1 小时前',
    posterGrad: 'linear-gradient(155deg, #d97706 0%, #b45309 48%, #1c1917 100%)',
    episodes: Array.from({ length: 12 }, (_, i) => ({
      ep: 63 + i,
      status: i === 11 ? 'failed' : i === 9 ? 'missing' : 'organized',
    })),
  },
  {
    id: 's6',
    name: '遮天 4K 臻彩',
    kind: 'tv',
    sourceKind: 'share115',
    lifecycle: 'incomplete',
    quality: '4K',
    delivery: '115',
    tmdbId: 223190,
    statusLabel: '检查异常',
    statusTone: 'err',
    metaLine: '115 固定分享 · 提取码可能变更',
    scheduleLine: '已连续失败 2 次，等待重新核对',
    scheduleTone: 'slow',
    organized: 0,
    organizing: 0,
    downloading: 0,
    missing: 0,
    total: 0,
    digest: '分享链接访问返回已失效',
    digestTone: 'missing',
    smartSchedule: false,
    enabled: true,
    sourcesLabel: '115 固定分享目录',
    shareUrl: 'https://115.com/s/sw7zhetian4k?password=k4p9',
    intervalLabel: '每 3 小时',
    lastChecked: '2 小时前',
    posterGrad: 'linear-gradient(155deg, #dc2626 0%, #991b1b 52%, #1f2937 100%)',
  },
  {
    id: 's7',
    name: '繁花',
    kind: 'tv',
    sourceKind: 'rss',
    lifecycle: 'completed',
    quality: '4K',
    delivery: '115',
    tmdbId: 138472,
    statusLabel: '已完成',
    statusTone: 'done',
    metaLine: 'TMDB 已完结 · 30 / 30 集',
    scheduleLine: '全集已入库，已停止巡检',
    scheduleTone: 'sleep',
    organized: 30,
    organizing: 0,
    downloading: 0,
    missing: 0,
    total: 30,
    digest: 'S01E01–E30 4K HDR 完整归档',
    digestTone: 'ok',
    smartSchedule: true,
    enabled: false,
    sourcesLabel: '跟随默认',
    intervalLabel: '已完结',
    lastChecked: '3 天前',
    posterGrad: 'linear-gradient(155deg, #059669 0%, #047857 52%, #064e3b 100%)',
  },
  {
    id: 's8',
    name: '庆余年 第二季',
    kind: 'tv',
    sourceKind: 'share115',
    lifecycle: 'completed',
    quality: '4K',
    delivery: '115',
    tmdbId: 96370,
    statusLabel: '已完成',
    statusTone: 'done',
    metaLine: '115 固定分享 · 已归档',
    scheduleLine: '全季同步完成，已暂停检查',
    scheduleTone: 'sleep',
    organized: 36,
    organizing: 0,
    downloading: 0,
    missing: 0,
    total: 0,
    digest: '36 集已全部转存整理',
    digestTone: 'ok',
    smartSchedule: false,
    enabled: false,
    sourcesLabel: '115 固定分享目录',
    shareUrl: 'https://115.com/s/sw9joylife2?password=b3n7',
    intervalLabel: '已暂停',
    lastChecked: '1 周前',
    posterGrad: 'linear-gradient(155deg, #4f46e5 0%, #3730a3 52%, #1e1b4b 100%)',
  },
])

const discoverCats = [
  { id: 'cn_tv', label: '国产热播' },
  { id: 'on_air', label: '正在播出' },
  { id: 'trending_tv', label: '本周热剧' },
  { id: 'us_tv', label: '欧美热剧' },
  { id: 'jpkr', label: '日韩剧集' },
  { id: 'anime', label: '热门动漫' },
  { id: 'movie', label: '热门电影' },
  { id: 'douban', label: '豆瓣热剧' },
]

const discoverItems: DiscoverCard[] = [
  { id: 'd1', title: '凡人修仙传', kind: 'tv', year: 2020, rating: 9.1, info: '更新至 127 集', badge: '已订阅', badgeTone: 'ok', grad: 'linear-gradient(155deg,#2563eb,#0f172a)' },
  { id: 'd2', title: '剑来', kind: 'tv', year: 2024, rating: 8.8, info: '连载中 · 26 集', badge: '库内 12 集', badgeTone: 'lib', grad: 'linear-gradient(155deg,#0891b2,#082f49)' },
  { id: 'd3', title: '人生切割术 S2', kind: 'tv', year: 2025, rating: 9.0, info: '10 集 · 4K HDR', grad: 'linear-gradient(155deg,#334155,#0f172a)' },
  { id: 'd4', title: '仙逆', kind: 'tv', year: 2023, rating: 8.6, info: '更新至 74 集', badge: '未完成', badgeTone: 'warn', grad: 'linear-gradient(155deg,#d97706,#1c1917)' },
  { id: 'd5', title: '沙丘 2', kind: 'movie', year: 2024, rating: 8.5, info: '杜比视界 4K', grad: 'linear-gradient(155deg,#b45309,#292524)' },
  { id: 'd6', title: '白莲花度假村 S3', kind: 'tv', year: 2025, rating: 8.3, info: '8 集 · 完结', grad: 'linear-gradient(155deg,#0d9488,#042f2e)' },
  { id: 'd7', title: '牧神记', kind: 'tv', year: 2024, rating: 8.4, info: '连载中 · 52 集', grad: 'linear-gradient(155deg,#7c3aed,#1e1b4b)' },
  { id: 'd8', title: '黑镜 第七季', kind: 'tv', year: 2025, rating: 8.2, info: '6 集 · Netflix', grad: 'linear-gradient(155deg,#475569,#020617)' },
]

const searchHits: SearchHit[] = [
  { id: 'h1', title: '凡人修仙传 S01E128 2160p WEB-DL H265 10bit HDR 60fps', channel: 'share115', epLabel: 'S01E128', quality: '4K HDR', group: 'HDSky', source: 'PanSou', state: 'ready', stateLabel: '新资源可秒存' },
  { id: 'h2', title: '凡人修仙传 第128集 4K 臻彩视界 [简中内封]', channel: 'pt', epLabel: 'S01E128', quality: '4K DV', group: 'PTTime', source: 'PTTime 4K', state: 'ready', stateLabel: '纯 Hash 可离线' },
  { id: 'h3', title: '凡人修仙传 S01E127 2160p HEVC AAC', channel: 'magnet', epLabel: 'S01E127', quality: '4K', group: 'Lsp115', source: 'TG 频道', state: 'upgrade', stateLabel: '可洗版 (原1080P)' },
  { id: 'h4', title: '凡人修仙传 S01E126 1080p WEB-DL', channel: 'share115', epLabel: 'S01E126', quality: '1080P', group: 'Qukan', source: 'PanSou', state: 'inlib', stateLabel: '库中已有' },
]

const rssSubs = computed(() => subs.value.filter(s => s.sourceKind === 'rss'))
const shareSubs = computed(() => subs.value.filter(s => s.sourceKind === 'share115'))
const activeRssCount = computed(() => rssSubs.value.filter(s => s.lifecycle !== 'completed').length)

const scopedSubsForTabs = computed(() => {
  if (props.layout === 'a') return rssSubs.value
  if (sourceFilter.value === 'all') return subs.value
  return subs.value.filter(s => s.sourceKind === sourceFilter.value)
})

const tabCounts = computed(() => ({
  subscribing: scopedSubsForTabs.value.filter(s => s.lifecycle === 'subscribing').length,
  incomplete: scopedSubsForTabs.value.filter(s => s.lifecycle === 'incomplete').length,
  completed: scopedSubsForTabs.value.filter(s => s.lifecycle === 'completed').length,
}))

const visibleSubs = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  return scopedSubsForTabs.value.filter(s => {
    if (s.lifecycle !== statusTab.value) return false
    if (!q) return true
    return s.name.toLowerCase().includes(q) || s.digest.toLowerCase().includes(q)
  })
})

const visibleShareSubs = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  return shareSubs.value.filter(s => !q || s.name.toLowerCase().includes(q) || (s.shareUrl || '').toLowerCase().includes(q))
})

const visibleSearchHits = computed(() => {
  return searchHits.filter(h => {
    if (searchChannel.value === 'share115' && h.channel !== 'share115') return false
    if (searchChannel.value === 'magnet' && h.channel === 'share115') return false
    return true
  })
})

const filteredDiscover = computed(() => {
  const q = discoverQuery.value.trim().toLowerCase()
  return discoverItems.filter(it => {
    if (discoverKind.value && it.kind !== discoverKind.value) return false
    if (q && !it.title.toLowerCase().includes(q)) return false
    return true
  })
})

const detailSub = computed(() => subs.value.find(s => s.id === detailSubId.value) || null)
const enabledFeedCount = computed(() => customFeeds.value.filter(f => f.enabled).length)

function pct(n: number, d: number): string {
  if (!d) return '0%'
  return `${Math.min(100, Math.round((n / d) * 1000) / 10)}%`
}

function toggleMenu(name: 'maint' | 'add') {
  openMenu.value = openMenu.value === name ? '' : name
}

function closeMenus() {
  openMenu.value = ''
}

function goAddAction(target: 'discover' | 'search' | 'share') {
  openMenu.value = ''
  if (target === 'share') {
    showShareModal.value = true
    return
  }
  if (props.layout === 'a') aView.value = target
  else bView.value = target
}

function runBatchCheck() {
  openMenu.value = ''
  checkingAll.value = true
  window.setTimeout(() => {
    checkingAll.value = false
    pushToast('演示：全部启用订阅巡检完成（发现 1 条更新）', 'ok')
  }, 600)
}

function runSyncOffline() {
  openMenu.value = ''
  syncingOffline.value = true
  window.setTimeout(() => {
    syncingOffline.value = false
    pushToast('演示：已同步 115 离线下载进度', 'ok')
  }, 550)
}

function checkOne(sub: DemoSub) {
  busyId.value = sub.id
  window.setTimeout(() => {
    busyId.value = ''
    pushToast(`演示：已完成「${sub.name}」即时巡检`, 'ok')
  }, 500)
}

function copyText(text: string, label: string) {
  void navigator.clipboard?.writeText(text)
  pushToast(`已复制${label}`, 'ok')
}

function submitShareSub() {
  if (!shareForm.url.trim()) {
    pushToast('请粘贴 115 分享链接', 'warn')
    return
  }
  const id = `s-${Date.now()}`
  subs.value.unshift({
    id,
    name: shareForm.name.trim() || '新添加的 115 分享剧集',
    kind: 'tv',
    sourceKind: 'share115',
    lifecycle: 'subscribing',
    quality: '4K',
    delivery: '115',
    tmdbId: shareForm.tmdbId ? Number(shareForm.tmdbId) : undefined,
    statusLabel: '待首次检查',
    statusTone: 'muted',
    metaLine: `115 固定分享 · ${shareForm.interval}`,
    scheduleLine: shareForm.checkNow ? '已加入即时首检队列' : `每周期比对文件指纹`,
    scheduleTone: 'active',
    organized: 0,
    organizing: 0,
    downloading: 0,
    missing: 0,
    total: 0,
    digest: shareForm.url.trim(),
    digestTone: 'muted',
    smartSchedule: false,
    enabled: true,
    sourcesLabel: '115 固定分享目录',
    shareUrl: shareForm.url.trim(),
    intervalLabel: shareForm.interval,
    lastChecked: '刚刚添加',
    posterGrad: 'linear-gradient(155deg, #2563eb 0%, #0891b2 55%, #0f172a 100%)',
  })
  shareForm.url = ''
  shareForm.name = ''
  shareForm.tmdbId = ''
  showShareModal.value = false
  statusTab.value = 'subscribing'
  if (props.layout === 'a') aView.value = 'share'
  else bView.value = 'subs'
  pushToast('演示：已新增 115 固定分享追更订阅', 'ok')
}

function removeSub(sub: DemoSub) {
  subs.value = subs.value.filter(s => s.id !== sub.id)
  if (detailSubId.value === sub.id) detailSubId.value = ''
  pushToast(`演示：已移除「${sub.name}」`, 'ok')
}

function clearCompleted() {
  const before = subs.value.length
  subs.value = subs.value.filter(s => s.lifecycle !== 'completed' || (props.layout === 'a' && s.sourceKind !== 'rss'))
  pushToast(`演示：已清空 ${before - subs.value.length} 项已完成订阅`, 'ok')
}

function onDocKey(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    openMenu.value = ''
    showShareModal.value = false
    showExtDrawer.value = false
    detailSubId.value = ''
  }
}

onMounted(() => {
  window.addEventListener('click', closeMenus)
  window.addEventListener('keydown', onDocKey)
})
onBeforeUnmount(() => {
  window.removeEventListener('click', closeMenus)
  window.removeEventListener('keydown', onDocKey)
})
</script>

<template>
  <div class="ds-canvas" :data-theme="props.mode">
    <div class="ds-shell">
      <!-- Authentic Module Hero (shortened subtitle so 6 tabs stay comfortably on one row) -->
      <section class="module-hero tone-blue ds-hero">
        <div class="module-hero-row ds-hero-row">
          <div class="module-hero-brand">
            <span class="module-emblem blue" aria-hidden="true"><ArrowDownToLine :size="18" /></span>
            <div class="module-hero-copy">
              <h1 class="module-hero-title">入库与追更</h1>
              <p class="module-hero-sub">统一管理转存、追更、离线、qB、上传与媒体同步。</p>
            </div>
          </div>
          <div class="tab-bar" role="tablist">
            <button type="button" class="tab-btn" @click="pushToast('此为 /demo 追更订阅重构预览', 'info')">
              <ArrowDownToLine :size="14" /> 分享转存
              <span class="tab-count num">2</span>
            </button>
            <button type="button" class="tab-btn active">
              <Rss :size="14" /> 追更订阅
            </button>
            <button type="button" class="tab-btn" @click="pushToast('此为 /demo 追更订阅重构预览', 'info')">
              <Magnet :size="14" /> 离线下载
            </button>
            <button type="button" class="tab-btn" @click="pushToast('此为 /demo 追更订阅重构预览', 'info')">
              <Download :size="14" /> qB 下载
            </button>
            <button type="button" class="tab-btn" @click="pushToast('此为 /demo 追更订阅重构预览', 'info')">
              <Upload :size="14" /> 本地上传
            </button>
            <button type="button" class="tab-btn" @click="pushToast('此为 /demo 追更订阅重构预览', 'info')">
              <RefreshCw :size="14" /> 媒体同步
            </button>
          </div>
        </div>
      </section>

      <!-- Lightweight Demo Comparison Strip -->
      <div class="ds-compare-strip">
        <div class="ds-compare-copy">
          <Sparkles :size="14" class="ds-accent" />
          <span v-if="props.layout === 'a'">
            <strong>方案 A · 双层平衡栏：</strong>
            4 层压成 <strong>2 层</strong>——原第 2/3 层合并为左右填实单行，低频「外部源 / Webhook」移入右侧抽屉，卡片内右侧补齐筛选与视图切换。
          </span>
          <span v-else>
            <strong>方案 B · 单行统一混排：</strong>
            4 层压成 <strong>1 层</strong>——砍掉外置模式栏，RSS 与 115 固定分享统一混排，发现 / 直搜 / 添加分享全部收敛到 <code class="mono">+ 新增 ▾</code>。
          </span>
        </div>
        <div class="ds-compare-pills">
          <button type="button" class="ds-cpill" :class="{ active: props.layout === 'a' }" @click="emit('update:layout', 'a')">
            方案 A · 2 层平衡
          </button>
          <button type="button" class="ds-cpill" :class="{ active: props.layout === 'b' }" @click="emit('update:layout', 'b')">
            方案 B · 1 层混排
          </button>
        </div>
      </div>

      <!-- ================================================================ -->
      <!-- SCHEME A: Balanced 2-Layer Workbench                             -->
      <!-- ================================================================ -->
      <template v-if="props.layout === 'a'">
        <!-- Unified Single Mode + Action Bar (replaces old Layer 2 + Layer 3) -->
        <div class="ds-a-bar">
          <div class="sub-seg-bar ds-a-seg" role="tablist">
            <button type="button" class="sub-seg-btn" :class="{ active: aView === 'subs' }" @click="aView = 'subs'">
              <Rss :size="13" /> 我的订阅
              <span class="ds-seg-cnt num">{{ activeRssCount }}</span>
            </button>
            <button type="button" class="sub-seg-btn" :class="{ active: aView === 'share' }" @click="aView = 'share'">
              <Link2 :size="13" /> 115 分享
              <span class="ds-seg-cnt num">{{ shareSubs.length }}</span>
            </button>
            <button type="button" class="sub-seg-btn" :class="{ active: aView === 'discover' }" @click="aView = 'discover'">
              <Compass :size="13" /> 发现
            </button>
            <button type="button" class="sub-seg-btn" :class="{ active: aView === 'search' }" @click="aView = 'search'">
              <Search :size="13" /> 资源直搜
            </button>
          </div>

          <div class="ds-bar-actions" @click.stop>
            <button type="button" class="btn btn-sm" @click="showExtDrawer = true; extTab = 'rss'">
              <Settings2 :size="13" />
              <span>外部源</span>
              <span class="ds-mini-badge num">{{ enabledFeedCount }}</span>
            </button>

            <div class="ds-menu-wrap">
              <button type="button" class="btn btn-sm" @click="toggleMenu('maint')">
                <RefreshCw :size="13" :class="{ spin: checkingAll || syncingOffline }" />
                <span>维护</span>
                <ChevronDown :size="13" />
              </button>
              <div v-if="openMenu === 'maint'" class="ds-dropdown">
                <button type="button" class="ds-drop-item" @click="runBatchCheck">
                  <RefreshCw :size="14" />
                  <span><strong>巡检全部启用订阅</strong><small>立即核对 RSS 与 115 分享更新</small></span>
                </button>
                <button type="button" class="ds-drop-item" @click="runSyncOffline">
                  <CloudDownload :size="14" />
                  <span><strong>同步离线下载进度</strong><small>拉取最新 115 云离线状态</small></span>
                </button>
                <button type="button" class="ds-drop-item" @click="openMenu = ''; showExtDrawer = true; extTab = 'webhook'">
                  <Webhook :size="14" />
                  <span><strong>外部 Webhook 接入</strong><small>管理第三方自动投递入口</small></span>
                </button>
              </div>
            </div>

            <div class="ds-menu-wrap">
              <button type="button" class="btn btn-primary btn-sm" @click="toggleMenu('add')">
                <Plus :size="14" />
                <span>新增追更</span>
                <ChevronDown :size="13" />
              </button>
              <div v-if="openMenu === 'add'" class="ds-dropdown">
                <button type="button" class="ds-drop-item" @click="goAddAction('discover')">
                  <Compass :size="14" />
                  <span><strong>从 TMDB / 豆瓣发现</strong><small>选定剧集与季号自动搜源</small></span>
                </button>
                <button type="button" class="ds-drop-item" @click="goAddAction('search')">
                  <Search :size="14" />
                  <span><strong>关键字资源直搜</strong><small>按画质与压制组精准建规则</small></span>
                </button>
                <button type="button" class="ds-drop-item" @click="goAddAction('share')">
                  <Link2 :size="14" />
                  <span><strong>粘贴 115 分享链接</strong><small>监控固定分享文件夹增量更新</small></span>
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- Scheme A: RSS Subscriptions Card -->
        <section v-if="aView === 'subs'" class="card card-compact ds-main-card">
          <div class="ds-card-toolbar">
            <div class="ds-status-tabs" role="tablist">
              <button type="button" class="ds-stab" :class="{ active: statusTab === 'subscribing' }" @click="statusTab = 'subscribing'">
                订阅中 <span class="ds-scnt num">{{ tabCounts.subscribing }}</span>
              </button>
              <button type="button" class="ds-stab" :class="{ active: statusTab === 'incomplete', warn: tabCounts.incomplete > 0 }" @click="statusTab = 'incomplete'">
                未完成 <span class="ds-scnt num" :class="{ warn: tabCounts.incomplete > 0 }">{{ tabCounts.incomplete }}</span>
              </button>
              <button type="button" class="ds-stab" :class="{ active: statusTab === 'completed' }" @click="statusTab = 'completed'">
                已完成 <span class="ds-scnt num done">{{ tabCounts.completed }}</span>
              </button>
            </div>

            <div class="ds-toolbar-right">
              <div class="ds-inline-search">
                <Search :size="13" class="ds-sicon" />
                <input v-model="keyword" class="input ds-sinput" placeholder="筛选订阅名…" />
              </div>
              <div class="ds-view-seg">
                <button type="button" class="ds-vbtn" :class="{ active: viewMode === 'grid' }" title="海报墙" @click="viewMode = 'grid'">
                  <LayoutGrid :size="13" /> 海报
                </button>
                <button type="button" class="ds-vbtn" :class="{ active: viewMode === 'list' }" title="列表" @click="viewMode = 'list'">
                  <List :size="13" /> 列表
                </button>
              </div>
              <button v-if="statusTab === 'completed' && tabCounts.completed > 0" type="button" class="btn btn-danger btn-sm" @click="clearCompleted">
                <Trash2 :size="13" /> 清空
              </button>
            </div>
          </div>

          <div v-if="visibleSubs.length && viewMode === 'grid'" class="ds-poster-grid">
            <article v-for="sub in visibleSubs" :key="sub.id" class="ds-pcard" @click="detailSubId = sub.id">
              <div class="ds-pthumb" :style="{ background: sub.posterGrad }">
                <span>{{ sub.name.slice(0, 2) }}</span>
                <em class="ds-qtag mono">{{ sub.quality }}</em>
                <em v-if="sub.delivery === 'cms'" class="ds-cmstag">CMS</em>
              </div>
              <div class="ds-pbody">
                <div class="ds-ptop">
                  <strong>{{ sub.name }}</strong>
                  <span class="ds-pill" :class="`t-${sub.statusTone}`">{{ sub.statusLabel }}</span>
                </div>
                <div class="ds-pmeta">{{ sub.metaLine }}</div>
                <div class="ds-psched" :class="`sc-${sub.scheduleTone}`">{{ sub.scheduleLine }}</div>
                <div v-if="sub.total > 0" class="ds-prog">
                  <div class="ds-ptrack">
                    <span class="seg-ok" :style="{ width: pct(sub.organized, sub.total) }" />
                    <span class="seg-org" :style="{ width: pct(sub.organizing, sub.total) }" />
                    <span class="seg-dl" :style="{ width: pct(sub.downloading, sub.total) }" />
                  </div>
                  <span class="ds-pdigest" :class="`d-${sub.digestTone}`">{{ sub.digest }}</span>
                </div>
                <div class="ds-pactions" @click.stop>
                  <button v-if="sub.missing > 0" type="button" class="btn btn-primary btn-sm" @click="checkOne(sub)">
                    <CloudDownload :size="12" /> 补齐 ({{ sub.missing }})
                  </button>
                  <button v-else-if="sub.lifecycle !== 'completed'" type="button" class="btn btn-sm" @click="checkOne(sub)">
                    <RefreshCw :size="12" :class="{ spin: busyId === sub.id }" /> 巡检
                  </button>
                  <button type="button" class="btn btn-sm" @click="pushToast(`演示：为「${sub.name}」生成 115 分享`, 'info')">
                    <Share2 :size="12" /> 分享
                  </button>
                  <button type="button" class="btn btn-ghost btn-sm" @click="detailSubId = sub.id">详情</button>
                </div>
              </div>
            </article>
          </div>

          <div v-else-if="visibleSubs.length && viewMode === 'list'" class="ds-list-wrap">
            <div v-for="sub in visibleSubs" :key="sub.id" class="ds-lrow" @click="detailSubId = sub.id">
              <div class="ds-lthumb" :style="{ background: sub.posterGrad }">{{ sub.name.slice(0, 1) }}</div>
              <div class="ds-lmain">
                <div class="ds-ltitle">
                  <strong>{{ sub.name }}</strong>
                  <span class="ds-pill" :class="`t-${sub.statusTone}`">{{ sub.statusLabel }}</span>
                  <span class="chip mono">{{ sub.quality }}</span>
                </div>
                <div class="ds-lmeta">{{ sub.metaLine }} · {{ sub.scheduleLine }}</div>
              </div>
              <div v-if="sub.total > 0" class="ds-lprog">
                <div class="ds-ptrack" style="width: 100px">
                  <span class="seg-ok" :style="{ width: pct(sub.organized, sub.total) }" />
                  <span class="seg-org" :style="{ width: pct(sub.organizing, sub.total) }" />
                  <span class="seg-dl" :style="{ width: pct(sub.downloading, sub.total) }" />
                </div>
                <span class="mono">{{ sub.organized }}/{{ sub.total }}</span>
              </div>
              <div class="ds-lops" @click.stop>
                <button type="button" class="btn btn-sm" @click="checkOne(sub)">
                  <RefreshCw :size="12" :class="{ spin: busyId === sub.id }" /> 巡检
                </button>
                <button type="button" class="btn btn-ghost btn-sm" @click="detailSubId = sub.id">详情</button>
              </div>
            </div>
          </div>

          <div v-else class="empty-state">
            <Rss :size="22" />
            <strong>暂无符合条件的订阅</strong>
          </div>
        </section>

        <!-- Scheme A: 115 Fixed Share Subscriptions Card -->
        <section v-else-if="aView === 'share'" class="card card-compact ds-main-card">
          <div class="ds-card-toolbar">
            <div class="ds-inline-title">
              <Link2 :size="15" class="ds-accent" />
              <strong>115 固定分享追更</strong>
              <span class="chip num">共 {{ visibleShareSubs.length }} 项</span>
            </div>
            <div class="ds-toolbar-right">
              <div class="ds-inline-search">
                <Search :size="13" class="ds-sicon" />
                <input v-model="keyword" class="input ds-sinput" placeholder="筛选分享名称 / 链接…" />
              </div>
              <button type="button" class="btn btn-sm" @click="showExtDrawer = true; extTab = 'webhook'">
                <Webhook :size="13" /> Webhook
              </button>
              <button type="button" class="btn btn-sm" @click="runBatchCheck">
                <RefreshCw :size="13" /> 巡检分享
              </button>
              <button type="button" class="btn btn-primary btn-sm" @click="showShareModal = true">
                <Plus :size="13" /> 添加分享
              </button>
            </div>
          </div>

          <div class="ds-share-list">
            <article v-for="sub in visibleShareSubs" :key="sub.id" class="ds-share-row" @click="detailSubId = sub.id">
              <div class="ds-lthumb" :style="{ background: sub.posterGrad }"><Link2 :size="14" /></div>
              <div class="ds-lmain">
                <div class="ds-ltitle">
                  <strong>{{ sub.name }}</strong>
                  <span class="ds-pill" :class="`t-${sub.statusTone}`">{{ sub.statusLabel }}</span>
                  <span v-if="sub.tmdbId" class="chip mono">tv:{{ sub.tmdbId }}</span>
                </div>
                <div class="ds-lmeta mono">{{ sub.shareUrl }}</div>
                <div class="ds-lmeta">{{ sub.intervalLabel }} · 上次检查：{{ sub.lastChecked }} · {{ sub.digest }}</div>
              </div>
              <div class="ds-lops" @click.stop>
                <button type="button" class="btn btn-sm" @click="checkOne(sub)">
                  <RefreshCw :size="12" :class="{ spin: busyId === sub.id }" /> 检查
                </button>
                <button type="button" class="btn btn-danger btn-sm btn-icon" title="删除" @click="removeSub(sub)">
                  <Trash2 :size="13" />
                </button>
              </div>
            </article>
          </div>
        </section>

        <!-- Scheme A: Discover -->
        <section v-else-if="aView === 'discover'" class="card card-compact ds-main-card">
          <div class="ds-discover-bar">
            <div class="ds-search-box">
              <Search :size="15" class="ds-sicon" />
              <input v-model="discoverQuery" class="input ds-sinput lg" placeholder="搜 TMDB / 豆瓣剧名，或粘贴豆瓣链接…" />
            </div>
            <div class="ds-view-seg">
              <button type="button" class="ds-vbtn" :class="{ active: discoverKind === '' }" @click="discoverKind = ''">全部</button>
              <button type="button" class="ds-vbtn" :class="{ active: discoverKind === 'tv' }" @click="discoverKind = 'tv'">剧集</button>
              <button type="button" class="ds-vbtn" :class="{ active: discoverKind === 'movie' }" @click="discoverKind = 'movie'">电影</button>
            </div>
            <button type="button" class="btn btn-primary btn-sm" @click="pushToast('演示：已刷新榜单/搜索结果', 'info')">
              <Search :size="13" /> 查找
            </button>
          </div>
          <div class="ds-cat-row">
            <button v-for="c in discoverCats" :key="c.id" type="button" class="ds-cat-pill" :class="{ active: discoverCat === c.id }" @click="discoverCat = c.id">
              {{ c.label }}
            </button>
          </div>
          <div class="ds-disc-grid">
            <article v-for="it in filteredDiscover" :key="it.id" class="ds-dcard" @click="pushToast(`演示：打开「${it.title}」详情并订阅`, 'info')">
              <div class="ds-dposter" :style="{ background: it.grad }">
                <span class="ds-dkind">{{ it.kind === 'tv' ? '剧集' : '电影' }}</span>
                <span class="ds-drate mono"><Star :size="10" /> {{ it.rating.toFixed(1) }}</span>
                <span v-if="it.badge" class="ds-dbadge" :class="`b-${it.badgeTone}`">{{ it.badge }}</span>
                <span class="ds-dtext">{{ it.title.slice(0, 2) }}</span>
              </div>
              <strong class="ds-dtitle">{{ it.title }}</strong>
              <span class="ds-dsub"><em class="mono">{{ it.year }}</em> · {{ it.info }}</span>
            </article>
          </div>
        </section>

        <!-- Scheme A: Resource Search -->
        <section v-else class="card card-compact ds-main-card">
          <div class="ds-discover-bar">
            <div class="ds-search-box">
              <Search :size="15" class="ds-sicon" />
              <input v-model="searchQuery" class="input ds-sinput lg" placeholder="输入剧名/番名关键字聚合搜索 115 分享与磁力…" />
            </div>
            <button type="button" class="btn btn-primary btn-sm" @click="pushToast('演示：已并发检索 PanSou / TG / PTTime', 'ok')">
              <Search :size="13" /> 聚合搜索
            </button>
          </div>
          <div class="ds-filter-strip">
            <div class="ds-view-seg">
              <button type="button" class="ds-vbtn" :class="{ active: searchChannel === 'all' }" @click="searchChannel = 'all'">全部通道</button>
              <button type="button" class="ds-vbtn" :class="{ active: searchChannel === 'share115' }" @click="searchChannel = 'share115'">仅 115 秒存</button>
              <button type="button" class="ds-vbtn" :class="{ active: searchChannel === 'magnet' }" @click="searchChannel = 'magnet'">仅磁力/PT</button>
            </div>
            <div class="ds-view-seg">
              <button type="button" class="ds-vbtn" :class="{ active: searchMinRes === 0 }" @click="searchMinRes = 0">全部清晰度</button>
              <button type="button" class="ds-vbtn" :class="{ active: searchMinRes === 2160 }" @click="searchMinRes = 2160">4K</button>
              <button type="button" class="ds-vbtn" :class="{ active: searchMinRes === 1080 }" @click="searchMinRes = 1080">1080P+</button>
            </div>
            <button type="button" class="btn btn-sm" style="margin-left: auto" @click="pushToast('演示：已按当前过滤规则保存为定时追更', 'ok')">
              <Plus :size="13" /> 保存为订阅规则
            </button>
          </div>
          <div class="ds-hit-list">
            <div v-for="h in visibleSearchHits" :key="h.id" class="ds-hit-row">
              <div class="ds-hit-main">
                <strong>{{ h.title }}</strong>
                <div class="ds-hit-tags">
                  <span v-if="h.channel === 'share115'" class="ds-mini-tag ok"><Zap :size="10" /> 115 秒存</span>
                  <span v-else-if="h.channel === 'pt'" class="ds-mini-tag accent"><ShieldCheck :size="10" /> PT 纯 Hash</span>
                  <span v-else class="ds-mini-tag">磁力离线</span>
                  <span class="chip mono">{{ h.epLabel }}</span>
                  <span class="chip mono">{{ h.quality }}</span>
                  <span class="chip">{{ h.group }}</span>
                  <span class="chip">{{ h.source }}</span>
                </div>
              </div>
              <div class="ds-hit-ops">
                <span class="ds-pill" :class="h.state === 'ready' ? 't-done' : h.state === 'upgrade' ? 't-info' : 't-muted'">{{ h.stateLabel }}</span>
                <button type="button" class="btn btn-sm" :class="{ 'btn-primary': h.channel === 'share115' }" @click="pushToast(`演示：已提交「${h.epLabel}」`, 'ok')">
                  {{ h.channel === 'share115' ? '秒转存' : '离线' }}
                </button>
              </div>
            </div>
          </div>
        </section>
      </template>

      <!-- ================================================================ -->
      <!-- SCHEME B: Ultra-Clean Single-Row Unified Workspace               -->
      <!-- ================================================================ -->
      <template v-else>
        <!-- ZERO extra mode bar above the card! -->
        <section class="card card-compact ds-main-card ds-b-card">
          <!-- B: Unified Subscription List View -->
          <template v-if="bView === 'subs'">
            <div class="ds-b-toolbar">
              <div class="ds-status-tabs" role="tablist">
                <button type="button" class="ds-stab" :class="{ active: statusTab === 'subscribing' }" @click="statusTab = 'subscribing'">
                  订阅中 <span class="ds-scnt num">{{ tabCounts.subscribing }}</span>
                </button>
                <button type="button" class="ds-stab" :class="{ active: statusTab === 'incomplete', warn: tabCounts.incomplete > 0 }" @click="statusTab = 'incomplete'">
                  未完成 <span class="ds-scnt num" :class="{ warn: tabCounts.incomplete > 0 }">{{ tabCounts.incomplete }}</span>
                </button>
                <button type="button" class="ds-stab" :class="{ active: statusTab === 'completed' }" @click="statusTab = 'completed'">
                  已完成 <span class="ds-scnt num done">{{ tabCounts.completed }}</span>
                </button>
              </div>

              <div class="ds-toolbar-right ds-b-right" @click.stop>
                <!-- Source Type Filter (replaces the entire old Layer 2 bar!) -->
                <div class="ds-view-seg" title="来源类型筛选">
                  <button type="button" class="ds-vbtn" :class="{ active: sourceFilter === 'all' }" @click="sourceFilter = 'all'">全部</button>
                  <button type="button" class="ds-vbtn" :class="{ active: sourceFilter === 'rss' }" @click="sourceFilter = 'rss'">RSS</button>
                  <button type="button" class="ds-vbtn" :class="{ active: sourceFilter === 'share115' }" @click="sourceFilter = 'share115'">115分享</button>
                </div>

                <div class="ds-inline-search ds-b-search">
                  <Search :size="13" class="ds-sicon" />
                  <input v-model="keyword" class="input ds-sinput" placeholder="搜剧名…" />
                </div>

                <div class="ds-view-seg">
                  <button type="button" class="ds-vbtn" :class="{ active: viewMode === 'grid' }" title="海报墙" @click="viewMode = 'grid'">
                    <LayoutGrid :size="13" />
                  </button>
                  <button type="button" class="ds-vbtn" :class="{ active: viewMode === 'list' }" title="列表" @click="viewMode = 'list'">
                    <List :size="13" />
                  </button>
                </div>

                <button type="button" class="btn btn-sm btn-icon" title="常驻 RSS / 外部源 / Webhook 配置" @click="showExtDrawer = true; extTab = 'rss'">
                  <Settings2 :size="14" />
                </button>

                <div class="ds-menu-wrap">
                  <button type="button" class="btn btn-sm btn-icon" title="更多操作" @click="toggleMenu('maint')">
                    <MoreHorizontal :size="15" />
                  </button>
                  <div v-if="openMenu === 'maint'" class="ds-dropdown">
                    <button type="button" class="ds-drop-item" @click="runBatchCheck">
                      <RefreshCw :size="14" />
                      <span><strong>巡检全部启用订阅</strong><small>RSS 聚合与 115 分享一并检查</small></span>
                    </button>
                    <button type="button" class="ds-drop-item" @click="runSyncOffline">
                      <CloudDownload :size="14" />
                      <span><strong>同步离线下载进度</strong><small>刷新 115 云离线状态</small></span>
                    </button>
                    <button type="button" class="ds-drop-item" @click="openMenu = ''; showExtDrawer = true; extTab = 'webhook'">
                      <Webhook :size="14" />
                      <span><strong>外部 Webhook 接入</strong><small>管理第三方自动投递</small></span>
                    </button>
                    <button v-if="statusTab === 'completed' && tabCounts.completed > 0" type="button" class="ds-drop-item danger" @click="openMenu = ''; clearCompleted()">
                      <Trash2 :size="14" />
                      <span><strong>清空已完成订阅</strong><small>仅移除订阅记录，不影响已入库文件</small></span>
                    </button>
                  </div>
                </div>

                <div class="ds-menu-wrap">
                  <button type="button" class="btn btn-primary btn-sm" @click="toggleMenu('add')">
                    <Plus :size="14" />
                    <span>新增</span>
                    <ChevronDown :size="13" />
                  </button>
                  <div v-if="openMenu === 'add'" class="ds-dropdown">
                    <button type="button" class="ds-drop-item" @click="goAddAction('discover')">
                      <Compass :size="14" />
                      <span><strong>从 TMDB / 豆瓣发现</strong><small>选定剧集与季号自动搜源</small></span>
                    </button>
                    <button type="button" class="ds-drop-item" @click="goAddAction('search')">
                      <Search :size="14" />
                      <span><strong>关键字资源直搜</strong><small>聚合 115 秒存 / 磁力 / PT 建规则</small></span>
                    </button>
                    <button type="button" class="ds-drop-item" @click="goAddAction('share')">
                      <Link2 :size="14" />
                      <span><strong>粘贴 115 分享链接</strong><small>监控固定分享文件夹增量更新</small></span>
                    </button>
                  </div>
                </div>
              </div>
            </div>

            <!-- Unified Mixed Poster Wall (RSS + 115 Fixed Share side by side!) -->
            <div v-if="visibleSubs.length && viewMode === 'grid'" class="ds-poster-grid">
              <article
                v-for="sub in visibleSubs"
                :key="sub.id"
                class="ds-pcard"
                :class="{ 'is-share': sub.sourceKind === 'share115' }"
                @click="detailSubId = sub.id"
              >
                <div class="ds-pthumb" :style="{ background: sub.posterGrad }">
                  <span>{{ sub.name.slice(0, 2) }}</span>
                  <em class="ds-qtag mono">{{ sub.quality }}</em>
                  <em class="ds-srctag" :class="sub.sourceKind">
                    {{ sub.sourceKind === 'share115' ? '115分享' : sub.delivery === 'cms' ? 'CMS' : 'RSS' }}
                  </em>
                </div>
                <div class="ds-pbody">
                  <div class="ds-ptop">
                    <strong>{{ sub.name }}</strong>
                    <span class="ds-pill" :class="`t-${sub.statusTone}`">{{ sub.statusLabel }}</span>
                  </div>
                  <div class="ds-pmeta">{{ sub.metaLine }}</div>
                  <div class="ds-psched" :class="`sc-${sub.scheduleTone}`">{{ sub.scheduleLine }}</div>
                  <div v-if="sub.total > 0" class="ds-prog">
                    <div class="ds-ptrack">
                      <span class="seg-ok" :style="{ width: pct(sub.organized, sub.total) }" />
                      <span class="seg-org" :style="{ width: pct(sub.organizing, sub.total) }" />
                      <span class="seg-dl" :style="{ width: pct(sub.downloading, sub.total) }" />
                    </div>
                    <span class="ds-pdigest" :class="`d-${sub.digestTone}`">{{ sub.digest }}</span>
                  </div>
                  <div v-else class="ds-share-digest">
                    <Link2 :size="11" />
                    <span class="mono">{{ sub.digest }}</span>
                  </div>
                  <div class="ds-pactions" @click.stop>
                    <button v-if="sub.missing > 0" type="button" class="btn btn-primary btn-sm" @click="checkOne(sub)">
                      <CloudDownload :size="12" /> 补齐 ({{ sub.missing }})
                    </button>
                    <button v-else-if="sub.lifecycle !== 'completed'" type="button" class="btn btn-sm" @click="checkOne(sub)">
                      <RefreshCw :size="12" :class="{ spin: busyId === sub.id }" /> {{ sub.sourceKind === 'share115' ? '检查' : '巡检' }}
                    </button>
                    <button v-if="sub.sourceKind === 'rss'" type="button" class="btn btn-sm" @click="pushToast(`演示：为「${sub.name}」生成 115 分享`, 'info')">
                      <Share2 :size="12" /> 分享
                    </button>
                    <button v-else-if="sub.shareUrl" type="button" class="btn btn-sm" @click="copyText(sub.shareUrl, ' 115 分享链接')">
                      <Copy :size="12" /> 复制链接
                    </button>
                    <button type="button" class="btn btn-ghost btn-sm" @click="detailSubId = sub.id">详情</button>
                  </div>
                </div>
              </article>
            </div>

            <div v-else-if="visibleSubs.length && viewMode === 'list'" class="ds-list-wrap">
              <div v-for="sub in visibleSubs" :key="sub.id" class="ds-lrow" @click="detailSubId = sub.id">
                <div class="ds-lthumb" :style="{ background: sub.posterGrad }">{{ sub.name.slice(0, 1) }}</div>
                <div class="ds-lmain">
                  <div class="ds-ltitle">
                    <strong>{{ sub.name }}</strong>
                    <span class="ds-mini-tag" :class="sub.sourceKind === 'share115' ? 'accent' : ''">
                      {{ sub.sourceKind === 'share115' ? '115 固定分享' : 'RSS 聚合' }}
                    </span>
                    <span class="ds-pill" :class="`t-${sub.statusTone}`">{{ sub.statusLabel }}</span>
                  </div>
                  <div class="ds-lmeta">{{ sub.metaLine }} · {{ sub.digest }}</div>
                </div>
                <div class="ds-lops" @click.stop>
                  <button type="button" class="btn btn-sm" @click="checkOne(sub)">
                    <RefreshCw :size="12" :class="{ spin: busyId === sub.id }" /> 巡检
                  </button>
                  <button type="button" class="btn btn-ghost btn-sm" @click="detailSubId = sub.id">详情</button>
                </div>
              </div>
            </div>

            <div v-else class="empty-state">
              <Rss :size="22" />
              <strong>暂无符合条件的订阅</strong>
            </div>
          </template>

          <!-- B: Focused Secondary Sub-View Header (Discover / Search) -->
          <template v-else-if="bView === 'discover'">
            <div class="ds-subview-head">
              <button type="button" class="btn btn-sm" @click="bView = 'subs'">
                <ArrowLeft :size="14" /> 返回我的订阅
              </button>
              <strong>发现 TMDB / 豆瓣作品</strong>
              <button type="button" class="btn btn-sm" style="margin-left: auto" @click="bView = 'search'">
                <Search :size="13" /> 切换资源直搜
              </button>
            </div>
            <div class="ds-discover-bar">
              <div class="ds-search-box">
                <Search :size="15" class="ds-sicon" />
                <input v-model="discoverQuery" class="input ds-sinput lg" placeholder="搜剧名/电影名，或粘贴豆瓣链接…" />
              </div>
              <div class="ds-view-seg">
                <button type="button" class="ds-vbtn" :class="{ active: discoverKind === '' }" @click="discoverKind = ''">全部</button>
                <button type="button" class="ds-vbtn" :class="{ active: discoverKind === 'tv' }" @click="discoverKind = 'tv'">剧集</button>
                <button type="button" class="ds-vbtn" :class="{ active: discoverKind === 'movie' }" @click="discoverKind = 'movie'">电影</button>
              </div>
              <button type="button" class="btn btn-primary btn-sm" @click="pushToast('演示：已检索作品', 'info')">查找</button>
            </div>
            <div class="ds-cat-row">
              <button v-for="c in discoverCats" :key="c.id" type="button" class="ds-cat-pill" :class="{ active: discoverCat === c.id }" @click="discoverCat = c.id">
                {{ c.label }}
              </button>
            </div>
            <div class="ds-disc-grid">
              <article v-for="it in filteredDiscover" :key="it.id" class="ds-dcard" @click="pushToast(`演示：打开「${it.title}」详情并订阅`, 'info')">
                <div class="ds-dposter" :style="{ background: it.grad }">
                  <span class="ds-dkind">{{ it.kind === 'tv' ? '剧集' : '电影' }}</span>
                  <span class="ds-drate mono"><Star :size="10" /> {{ it.rating.toFixed(1) }}</span>
                  <span v-if="it.badge" class="ds-dbadge" :class="`b-${it.badgeTone}`">{{ it.badge }}</span>
                  <span class="ds-dtext">{{ it.title.slice(0, 2) }}</span>
                </div>
                <strong class="ds-dtitle">{{ it.title }}</strong>
                <span class="ds-dsub"><em class="mono">{{ it.year }}</em> · {{ it.info }}</span>
              </article>
            </div>
          </template>

          <template v-else>
            <div class="ds-subview-head">
              <button type="button" class="btn btn-sm" @click="bView = 'subs'">
                <ArrowLeft :size="14" /> 返回我的订阅
              </button>
              <strong>关键字资源直搜</strong>
              <button type="button" class="btn btn-sm" style="margin-left: auto" @click="bView = 'discover'">
                <Compass :size="13" /> 切换发现榜单
              </button>
            </div>
            <div class="ds-discover-bar">
              <div class="ds-search-box">
                <Search :size="15" class="ds-sicon" />
                <input v-model="searchQuery" class="input ds-sinput lg" placeholder="输入剧名/番名聚合搜索…" />
              </div>
              <button type="button" class="btn btn-primary btn-sm" @click="pushToast('演示：已聚合搜索多源资源', 'ok')">
                <Search :size="13" /> 搜索
              </button>
            </div>
            <div class="ds-hit-list">
              <div v-for="h in visibleSearchHits" :key="h.id" class="ds-hit-row">
                <div class="ds-hit-main">
                  <strong>{{ h.title }}</strong>
                  <div class="ds-hit-tags">
                    <span v-if="h.channel === 'share115'" class="ds-mini-tag ok"><Zap :size="10" /> 115 秒存</span>
                    <span v-else-if="h.channel === 'pt'" class="ds-mini-tag accent"><ShieldCheck :size="10" /> PT 纯 Hash</span>
                    <span v-else class="ds-mini-tag">磁力离线</span>
                    <span class="chip mono">{{ h.epLabel }}</span>
                    <span class="chip mono">{{ h.quality }}</span>
                    <span class="chip">{{ h.source }}</span>
                  </div>
                </div>
                <div class="ds-hit-ops">
                  <span class="ds-pill" :class="h.state === 'ready' ? 't-done' : h.state === 'upgrade' ? 't-info' : 't-muted'">{{ h.stateLabel }}</span>
                  <button type="button" class="btn btn-sm" :class="{ 'btn-primary': h.channel === 'share115' }" @click="pushToast(`演示：提交「${h.epLabel}」`, 'ok')">
                    {{ h.channel === 'share115' ? '秒转存' : '离线' }}
                  </button>
                </div>
              </div>
            </div>
          </template>
        </section>
      </template>

      <!-- Subscription Detail Slide-Over Drawer (shared across both schemes) -->
      <div v-if="detailSub" class="ds-backdrop" @click.self="detailSubId = ''">
        <aside class="ds-drawer" role="dialog" aria-modal="true">
          <div class="ds-drawer-head">
            <div class="ds-dh-hero">
              <div class="ds-dh-poster" :style="{ background: detailSub.posterGrad }">{{ detailSub.name.slice(0, 2) }}</div>
              <div>
                <div class="ds-ltitle">
                  <strong>{{ detailSub.name }}</strong>
                  <span class="ds-pill" :class="`t-${detailSub.statusTone}`">{{ detailSub.statusLabel }}</span>
                </div>
                <div class="ds-lmeta" style="margin-top: 4px">{{ detailSub.metaLine }}</div>
                <div class="ds-hit-tags" style="margin-top: 6px">
                  <span class="chip">{{ detailSub.sourceKind === 'share115' ? '115 固定分享' : 'RSS 聚合追更' }}</span>
                  <span class="chip mono">{{ detailSub.quality }}</span>
                  <span v-if="detailSub.tmdbId" class="chip mono">{{ detailSub.kind }}:{{ detailSub.tmdbId }}</span>
                </div>
              </div>
            </div>
            <button type="button" class="btn btn-ghost btn-icon" @click="detailSubId = ''"><X :size="16" /></button>
          </div>

          <div class="ds-drawer-body">
            <div class="ds-pactions">
              <button type="button" class="btn btn-primary btn-sm" @click="checkOne(detailSub)">
                <RefreshCw :size="13" :class="{ spin: busyId === detailSub.id }" /> 立即巡检
              </button>
              <button v-if="detailSub.shareUrl" type="button" class="btn btn-sm" @click="copyText(detailSub.shareUrl, ' 115 分享链接')">
                <Copy :size="13" /> 复制分享链接
              </button>
              <button type="button" class="btn btn-sm" @click="pushToast('演示：打开检索源选择弹窗', 'info')">
                <Rss :size="13" /> 编辑检索源
              </button>
              <button type="button" class="btn btn-danger btn-sm" style="margin-left: auto" @click="removeSub(detailSub)">
                <Trash2 :size="13" /> 删除
              </button>
            </div>

            <div class="ds-info-box">
              <div><span class="muted">检索源：</span>{{ detailSub.sourcesLabel }}</div>
              <div><span class="muted">排期策略：</span>{{ detailSub.scheduleLine }}（{{ detailSub.intervalLabel }}）</div>
              <div v-if="detailSub.shareUrl" class="mono"><span class="muted">分享地址：</span>{{ detailSub.shareUrl }}</div>
              <div><span class="muted">上次检查：</span>{{ detailSub.lastChecked }} · {{ detailSub.digest }}</div>
            </div>

            <div v-if="detailSub.episodes?.length" class="ds-info-box">
              <div class="ds-ep-head">
                <strong>逐集入库状态</strong>
                <div class="ds-ep-leg">
                  <span><i class="dot ok" />已入库</span>
                  <span><i class="dot org" />整理中</span>
                  <span><i class="dot dl" />离线中</span>
                  <span><i class="dot fail" />失效</span>
                  <span><i class="dot miss" />缺集</span>
                  <span><i class="dot un" />未播</span>
                </div>
              </div>
              <div class="ds-ep-grid">
                <span v-for="ep in detailSub.episodes" :key="ep.ep" class="ds-ep-cell mono" :class="`ep-${ep.status}`">
                  E{{ String(ep.ep).padStart(2, '0') }}
                </span>
              </div>
            </div>
          </div>
        </aside>
      </div>

      <!-- External Sources / RSS / Webhook Slide-Over Drawer -->
      <div v-if="showExtDrawer" class="ds-backdrop" @click.self="showExtDrawer = false">
        <aside class="ds-drawer" role="dialog" aria-modal="true">
          <div class="ds-drawer-head">
            <div>
              <h2 class="card-title" style="display: flex; align-items: center; gap: 8px">
                <Settings2 :size="16" /> 外部源与接入配置
              </h2>
              <p class="card-desc">低频配置收拢在抽屉内，不再内联撑高主页面。</p>
            </div>
            <button type="button" class="btn btn-ghost btn-icon" @click="showExtDrawer = false"><X :size="16" /></button>
          </div>
          <div class="ds-drawer-tabs">
            <button type="button" class="ds-dtab" :class="{ active: extTab === 'rss' }" @click="extTab = 'rss'">常驻 RSS ({{ customFeeds.length }})</button>
            <button type="button" class="ds-dtab" :class="{ active: extTab === 'pansou' }" @click="extTab = 'pansou'">PanSou & TG</button>
            <button type="button" class="ds-dtab" :class="{ active: extTab === 'cms' }" @click="extTab = 'cms'">CMS 推送</button>
            <button type="button" class="ds-dtab" :class="{ active: extTab === 'webhook' }" @click="extTab = 'webhook'">Webhook</button>
          </div>
          <div class="ds-drawer-body">
            <template v-if="extTab === 'rss'">
              <div v-for="f in customFeeds" :key="f.id" class="ds-feed-item">
                <div class="ds-ltitle">
                  <strong>{{ f.name }}</strong>
                  <span class="ds-mini-tag ok"><ShieldCheck :size="10" /> 纯 Hash 安全离线</span>
                </div>
                <div class="ds-lmeta mono">{{ f.url }}</div>
                <div class="ds-pactions">
                  <label class="ds-chk"><input v-model="f.enabled" type="checkbox" /> 启用</label>
                  <label class="ds-chk"><input v-model="f.def" type="checkbox" /> 默认参与订阅</label>
                  <button type="button" class="btn btn-sm" style="margin-left: auto" @click="pushToast(`演示：「${f.name}」测试正常 · 24 条`, 'ok')">测试</button>
                </div>
              </div>
              <button type="button" class="btn btn-sm" @click="pushToast('演示：新增常驻 RSS 条目', 'info')">
                <Plus :size="13" /> 添加常驻 RSS
              </button>
            </template>
            <template v-else-if="extTab === 'pansou'">
              <label class="field"><span class="field-label">PanSou 地址</span><input class="input mono" value="http://192.168.31.142:7124" /></label>
              <label class="field"><span class="field-label">直连公开 TG 频道</span><input class="input mono" value="QukanMovie, Lsp115" /></label>
              <label class="field"><span class="field-label">额外广告屏蔽词</span><input class="input" placeholder="已内置过滤互推/机场/成人推广" /></label>
            </template>
            <template v-else-if="extTab === 'cms'">
              <label class="field"><span class="field-label">CMS 转发地址</span><input class="input mono" placeholder="http://cms:9527/api/wx/message?source=wx" /></label>
              <label class="field"><span class="field-label">CorpID</span><input class="input mono" placeholder="wwxxxxxxxxxxxxxxxx" /></label>
            </template>
            <template v-else>
              <div class="ds-info-box">
                <div style="display: flex; justify-content: space-between; align-items: center">
                  <strong>启用外部 Webhook 投递接口</strong>
                  <button type="button" class="switch" :class="{ on: webhookEnabled }" @click="webhookEnabled = !webhookEnabled" />
                </div>
                <small class="mono muted">POST /api/v1/ingest/webhook</small>
              </div>
              <label class="field">
                <span class="field-label">X-Webhook-Token</span>
                <div class="input-group">
                  <input v-model="webhookToken" class="input mono" />
                  <button type="button" class="btn btn-sm" @click="copyText(webhookToken, ' Token')"><Copy :size="13" /></button>
                </div>
              </label>
            </template>
          </div>
          <div class="ds-drawer-foot">
            <button type="button" class="btn btn-sm" @click="showExtDrawer = false">关闭</button>
            <button type="button" class="btn btn-primary btn-sm" @click="showExtDrawer = false; pushToast('演示：配置已保存', 'ok')">
              <Check :size="13" /> 保存配置
            </button>
          </div>
        </aside>
      </div>

      <!-- Add 115 Fixed Share Modal -->
      <div v-if="showShareModal" class="ds-backdrop center" @click.self="showShareModal = false">
        <div class="ds-modal" role="dialog" aria-modal="true">
          <div class="ds-drawer-head">
            <div>
              <h2 class="card-title"><Link2 :size="15" /> 添加 115 固定分享追更</h2>
              <p class="card-desc">监控长期更新的 115 分享文件夹，发现新集自动增量转存。</p>
            </div>
            <button type="button" class="btn btn-ghost btn-icon" @click="showShareModal = false"><X :size="16" /></button>
          </div>
          <form class="ds-drawer-body" @submit.prevent="submitShareSub">
            <label class="field">
              <span class="field-label">115 分享链接或完整口令</span>
              <input v-model="shareForm.url" class="input" placeholder="https://115.com/s/xxxx?password=abcd" />
            </label>
            <div class="form-grid">
              <label class="field">
                <span class="field-label">订阅名称（选填）</span>
                <input v-model="shareForm.name" class="input" placeholder="留空自动读取分享标题" />
              </label>
              <label class="field">
                <span class="field-label">巡检周期</span>
                <select v-model="shareForm.interval" class="select">
                  <option>每 1 小时</option>
                  <option>每 3 小时</option>
                  <option>每 6 小时</option>
                  <option>每 12 小时</option>
                  <option>每 24 小时</option>
                </select>
              </label>
            </div>
            <label class="field">
              <span class="field-label">TMDB ID（可选，防重名误识别）</span>
              <input v-model="shareForm.tmdbId" class="input mono" placeholder="如：218304" />
            </label>
            <label class="ds-chk"><input v-model="shareForm.checkNow" type="checkbox" /> 添加后立即检查并转存当前集数</label>
            <div class="ds-drawer-foot" style="padding: 12px 0 0; border-top: 1px solid var(--border-subtle)">
              <button type="button" class="btn btn-sm" @click="showShareModal = false">取消</button>
              <button type="submit" class="btn btn-primary btn-sm"><Plus :size="13" /> 加入追更</button>
            </div>
          </form>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.ds-canvas {
  min-height: 100vh;
  background: var(--bg-mesh);
  color: var(--text-primary);
  padding: 74px 24px 56px;
}

.ds-shell {
  max-width: 1380px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.ds-hero {
  padding: 15px 20px;
}

.ds-hero-row {
  flex-wrap: nowrap;
}

.ds-compare-strip {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  padding: 9px 14px;
  border-radius: 13px;
  border: 1px solid var(--accent-border);
  background: var(--accent-soft);
  font-size: 12.5px;
}

.ds-compare-copy {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--text-primary);
}

.ds-accent {
  color: var(--accent);
  flex-shrink: 0;
}

.ds-compare-pills {
  display: inline-flex;
  gap: 4px;
  padding: 3px;
  border-radius: 10px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
}

.ds-cpill {
  border: 0;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  padding: 5px 11px;
  border-radius: 7px;
  cursor: pointer;
  white-space: nowrap;
}

.ds-cpill.active {
  background: var(--accent-grad);
  color: #fff;
}

/* Scheme A: Unified single balanced mode + actions bar */
.ds-a-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.ds-a-seg {
  flex-shrink: 0;
}

.ds-seg-cnt {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 18px;
  height: 17px;
  padding: 0 5px;
  border-radius: 999px;
  background: var(--accent-soft);
  color: var(--accent);
  font-size: 11px;
  font-weight: 700;
}

.ds-bar-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.ds-mini-badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 17px;
  height: 16px;
  padding: 0 5px;
  border-radius: 999px;
  background: var(--accent-soft);
  color: var(--accent);
  font-size: 10.5px;
  font-weight: 700;
}

.ds-menu-wrap {
  position: relative;
}

.ds-dropdown {
  position: absolute;
  right: 0;
  top: calc(100% + 6px);
  z-index: 60;
  width: 248px;
  padding: 6px;
  border-radius: 13px;
  border: 1px solid var(--border-strong);
  background: var(--bg-surface-solid);
  box-shadow: var(--shadow-lg);
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.ds-drop-item {
  width: 100%;
  display: flex;
  align-items: flex-start;
  gap: 9px;
  padding: 9px 10px;
  border: 0;
  border-radius: 9px;
  background: transparent;
  color: var(--text-primary);
  text-align: left;
  cursor: pointer;
}

.ds-drop-item:hover {
  background: var(--accent-soft);
}

.ds-drop-item.danger {
  color: var(--status-danger);
}

.ds-drop-item.danger:hover {
  background: var(--status-danger-bg);
}

.ds-drop-item span {
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.ds-drop-item strong {
  font-size: 12.5px;
}

.ds-drop-item small {
  font-size: 11px;
  color: var(--text-muted);
}

/* Main Card Toolbars */
.ds-main-card {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.ds-card-toolbar,
.ds-b-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  padding-bottom: 12px;
  border-bottom: 1px solid var(--border-subtle);
}

.ds-status-tabs {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.ds-stab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 12px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}

.ds-stab.active {
  border-color: var(--accent);
  background: var(--accent-soft);
  color: var(--accent);
}

.ds-stab.warn:not(.active) {
  border-color: rgba(245, 158, 11, 0.45);
}

.ds-scnt {
  min-width: 19px;
  height: 17px;
  padding: 0 5px;
  border-radius: 999px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 11px;
  background: rgba(148, 163, 184, 0.18);
}

.ds-stab.active .ds-scnt {
  background: var(--accent);
  color: #fff;
}

.ds-scnt.warn {
  background: var(--status-warn-bg);
  color: var(--status-warn);
}

.ds-scnt.done {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.ds-toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.ds-inline-title {
  display: flex;
  align-items: center;
  gap: 8px;
}

.ds-inline-search {
  position: relative;
  width: 172px;
}

.ds-b-search {
  width: 146px;
}

.ds-search-box {
  position: relative;
  flex: 1;
  min-width: 220px;
}

.ds-sicon {
  position: absolute;
  left: 10px;
  top: 50%;
  transform: translateY(-50%);
  color: var(--text-muted);
  pointer-events: none;
}

.ds-sinput {
  min-height: 31px;
  height: 31px;
  padding-left: 30px;
  font-size: 12px;
}

.ds-sinput.lg {
  min-height: 36px;
  height: 36px;
  font-size: 13px;
}

.ds-view-seg {
  display: inline-flex;
  align-items: center;
  padding: 2px;
  border-radius: 9px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  gap: 2px;
}

.ds-vbtn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 9px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}

.ds-vbtn.active {
  background: var(--bg-elevated);
  color: var(--text-primary);
  box-shadow: 0 1px 3px rgba(15, 23, 42, 0.14);
}

/* Poster Cards */
.ds-poster-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(330px, 1fr));
  gap: 13px;
}

.ds-pcard {
  display: flex;
  gap: 12px;
  padding: 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  cursor: pointer;
  transition: border-color 0.15s ease, transform 0.15s ease, box-shadow 0.15s ease;
}

.ds-pcard:hover {
  border-color: var(--accent-border);
  transform: translateY(-1px);
  box-shadow: var(--shadow-sm);
}

.ds-pcard.is-share {
  border-style: dashed;
}

.ds-pthumb {
  position: relative;
  width: 78px;
  height: 112px;
  border-radius: 9px;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  color: rgba(255, 255, 255, 0.92);
  font-size: 18px;
  font-weight: 700;
}

.ds-qtag {
  position: absolute;
  top: 5px;
  left: 5px;
  font-style: normal;
  font-size: 10px;
  font-weight: 700;
  padding: 1px 5px;
  border-radius: 4px;
  background: rgba(15, 23, 42, 0.78);
  color: #f8fafc;
}

.ds-cmstag,
.ds-srctag {
  position: absolute;
  right: 5px;
  bottom: 5px;
  font-style: normal;
  font-size: 9.5px;
  font-weight: 700;
  padding: 1px 5px;
  border-radius: 4px;
  background: rgba(15, 23, 42, 0.74);
  color: #e2e8f0;
}

.ds-cmstag,
.ds-srctag.share115 {
  background: rgba(16, 185, 129, 0.9);
  color: #fff;
}

.ds-pbody {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.ds-ptop {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}

.ds-ptop strong {
  font-size: 14px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.ds-pmeta {
  font-size: 12px;
  color: var(--text-secondary);
}

.ds-psched {
  font-size: 11.5px;
  color: var(--text-muted);
}

.ds-psched.sc-active {
  color: var(--accent);
}

.ds-psched.sc-slow {
  color: var(--status-warn);
}

.ds-prog {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin-top: 2px;
}

.ds-ptrack {
  display: flex;
  height: 6px;
  width: 100%;
  border-radius: 999px;
  background: var(--bg-inset);
  overflow: hidden;
}

.seg-ok { background: #10b981; }
.seg-org { background: #3b82f6; }
.seg-dl { background: #f59e0b; }

.ds-pdigest {
  font-size: 11.5px;
  color: var(--text-secondary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.ds-pdigest.d-missing { color: var(--status-warn); }
.ds-pdigest.d-active { color: var(--accent); }
.ds-pdigest.d-ok { color: var(--status-ok); }

.ds-share-digest {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  color: var(--text-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.ds-pactions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  margin-top: auto;
  padding-top: 4px;
}

/* Status Pills */
.ds-pill {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  white-space: nowrap;
  flex-shrink: 0;
}

.t-info { background: var(--status-info-bg); color: var(--status-info); }
.t-warn { background: var(--status-warn-bg); color: var(--status-warn); }
.t-err { background: var(--status-danger-bg); color: var(--status-danger); }
.t-done { background: var(--status-ok-bg); color: var(--status-ok); }
.t-muted { background: var(--status-neutral-bg); color: var(--status-neutral); }

/* Compact List & Share Rows */
.ds-list-wrap,
.ds-share-list,
.ds-hit-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.ds-lrow,
.ds-share-row,
.ds-hit-row {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  cursor: pointer;
}

.ds-hit-row {
  cursor: default;
  justify-content: space-between;
  flex-wrap: wrap;
}

.ds-lrow:hover,
.ds-share-row:hover {
  border-color: var(--accent-border);
}

.ds-lthumb {
  width: 36px;
  height: 48px;
  border-radius: 7px;
  flex-shrink: 0;
  display: grid;
  place-items: center;
  color: #fff;
  font-weight: 700;
}

.ds-lmain,
.ds-hit-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.ds-ltitle {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
}

.ds-lmeta {
  font-size: 12px;
  color: var(--text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ds-lprog {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 11.5px;
  color: var(--text-muted);
}

.ds-lops,
.ds-hit-ops {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-shrink: 0;
}

/* Discover & Search */
.ds-subview-head {
  display: flex;
  align-items: center;
  gap: 10px;
  padding-bottom: 10px;
  border-bottom: 1px solid var(--border-subtle);
}

.ds-discover-bar,
.ds-filter-strip {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.ds-cat-row {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}

.ds-cat-pill {
  height: 28px;
  padding: 0 11px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.ds-cat-pill.active {
  background: var(--accent-grad);
  border-color: transparent;
  color: #fff;
}

.ds-disc-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(140px, 1fr));
  gap: 12px;
}

.ds-dcard {
  display: flex;
  flex-direction: column;
  gap: 5px;
  cursor: pointer;
}

.ds-dposter {
  position: relative;
  aspect-ratio: 2 / 3;
  border-radius: 10px;
  display: grid;
  place-items: center;
  color: rgba(255, 255, 255, 0.9);
  font-size: 22px;
  font-weight: 700;
  overflow: hidden;
  border: 1px solid var(--border-subtle);
}

.ds-dkind,
.ds-drate,
.ds-dbadge {
  position: absolute;
  font-size: 10px;
  font-weight: 700;
  padding: 2px 6px;
  border-radius: 5px;
}

.ds-dkind { top: 6px; left: 6px; background: rgba(15, 23, 42, 0.78); color: #fff; }
.ds-drate { top: 6px; right: 6px; display: inline-flex; align-items: center; gap: 3px; background: rgba(15, 23, 42, 0.78); color: #fbbf24; }
.ds-dbadge { left: 6px; bottom: 6px; border-radius: 999px; color: #fff; }
.b-ok { background: rgba(16, 185, 129, 0.92); }
.b-warn { background: rgba(217, 119, 6, 0.92); }
.b-lib { background: rgba(37, 99, 235, 0.92); }

.ds-dtitle { font-size: 13px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.ds-dsub { font-size: 11.5px; color: var(--text-secondary); }
.ds-dsub em { font-style: normal; }

.ds-hit-tags {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: wrap;
}

.ds-mini-tag {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 2px 7px;
  border-radius: 6px;
  font-size: 11px;
  font-weight: 600;
  background: var(--status-neutral-bg);
  color: var(--status-neutral);
}

.ds-mini-tag.ok { background: var(--status-ok-bg); color: var(--status-ok); }
.ds-mini-tag.accent { background: var(--accent-soft); color: var(--accent); }

/* Drawers & Modal */
.ds-backdrop {
  position: fixed;
  inset: 0;
  z-index: 220;
  display: flex;
  justify-content: flex-end;
  background: rgba(8, 15, 30, 0.52);
  backdrop-filter: blur(6px);
}

.ds-backdrop.center {
  justify-content: center;
  align-items: center;
  padding: 16px;
}

.ds-drawer {
  width: min(560px, 100vw);
  height: 100vh;
  display: flex;
  flex-direction: column;
  background: var(--bg-surface-solid);
  border-left: 1px solid var(--border-subtle);
  box-shadow: var(--shadow-lg);
}

.ds-modal {
  width: min(520px, 100%);
  border-radius: 18px;
  background: var(--bg-surface-solid);
  border: 1px solid var(--border-subtle);
  box-shadow: var(--shadow-lg);
  overflow: hidden;
}

.ds-drawer-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 16px 18px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.ds-dh-hero {
  display: flex;
  gap: 12px;
  min-width: 0;
}

.ds-dh-poster {
  width: 58px;
  height: 82px;
  border-radius: 8px;
  flex-shrink: 0;
  display: grid;
  place-items: center;
  color: #fff;
  font-size: 18px;
  font-weight: 700;
}

.ds-drawer-tabs {
  display: flex;
  gap: 4px;
  padding: 8px 18px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  overflow-x: auto;
}

.ds-dtab {
  height: 30px;
  padding: 0 11px;
  border: 0;
  border-radius: 8px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}

.ds-dtab.active {
  background: var(--accent-soft);
  color: var(--accent);
}

.ds-drawer-body {
  flex: 1;
  overflow-y: auto;
  padding: 16px 18px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.ds-drawer-foot {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  padding: 12px 18px;
  border-top: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.ds-info-box,
.ds-feed-item {
  display: flex;
  flex-direction: column;
  gap: 7px;
  padding: 12px;
  border-radius: 12px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  font-size: 12.5px;
}

.muted { color: var(--text-muted); }

.ds-chk {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  cursor: pointer;
}

.ds-ep-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.ds-ep-leg {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  font-size: 11px;
  color: var(--text-secondary);
}

.ds-ep-leg span {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.dot {
  width: 8px;
  height: 8px;
  border-radius: 2px;
  display: inline-block;
}
.dot.ok { background: #10b981; }
.dot.org { background: #3b82f6; }
.dot.dl { background: #f59e0b; }
.dot.fail { background: #ef4444; }
.dot.miss { border: 1px dashed var(--text-muted); }
.dot.un { background: rgba(148, 163, 184, 0.35); }

.ds-ep-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
}

.ds-ep-cell {
  min-width: 38px;
  height: 24px;
  padding: 0 6px;
  border-radius: 5px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 11px;
  font-weight: 600;
  border: 1px solid transparent;
}

.ep-organized { background: rgba(16, 185, 129, 0.16); color: #10b981; border-color: rgba(16, 185, 129, 0.3); }
.ep-organizing { background: rgba(59, 130, 246, 0.16); color: #3b82f6; border-color: rgba(59, 130, 246, 0.32); }
.ep-downloading { background: rgba(245, 158, 11, 0.16); color: #d97706; border-color: rgba(245, 158, 11, 0.32); }
.ep-failed { background: rgba(239, 68, 68, 0.15); color: #ef4444; border-color: rgba(239, 68, 68, 0.3); }
.ep-missing { color: var(--text-muted); border-color: var(--border-subtle); border-style: dashed; }
.ep-unaired { background: rgba(148, 163, 184, 0.1); color: var(--text-muted); opacity: 0.7; }

@media (max-width: 1100px) {
  .ds-hero-row {
    flex-wrap: wrap;
  }
}

@media (max-width: 760px) {
  .ds-canvas {
    padding: 96px 12px 36px;
  }
  .ds-poster-grid {
    grid-template-columns: 1fr;
  }
  .ds-inline-search,
  .ds-b-search {
    width: 100%;
  }
}
</style>

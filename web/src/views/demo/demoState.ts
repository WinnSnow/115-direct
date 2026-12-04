import { reactive } from 'vue'

export type DemoSection = 'dashboard' | 'ingest' | 'organize' | 'files' | 'observability' | 'policies' | 'settings'

export interface DemoMediaItem {
  id: string
  title: string
  year: string
  category: string
  tmdbId: number
  specs: string[]
  status: string
  ok: boolean
  time: string
  strmPath: string
  cloudPath: string
  grad: string
  cdnMs: number
}

export interface DemoJob {
  id: string
  title: string
  source: string
  status: 'completed' | 'organizing' | 'waiting_match'
  progress: number
  detail: string
  time: string
}

export interface DemoExecution {
  id: string
  title: string
  kindLabel: string
  item: string
  status: 'planned' | 'completed'
  reason: string
  rawError: string
  targetPath: string
  sourceUrl: string
  time: string
}

export interface DemoToast {
  id: number
  tone: 'ok' | 'info' | 'warn'
  text: string
}

let seq = 100

export function createDemoState() {
  const state = reactive({
    section: 'dashboard' as DemoSection,
    ingestTab: 'transfers' as 'transfers' | 'uploads' | 'sync',
    organizeTab: 'records' as 'records' | 'reviews' | 'executions',
    filesScope: 'output' as '115' | 'pending' | 'output',
    obsTab: 'logs' as 'logs' | 'playback' | 'cache',
    policyTab: 'version' as 'version' | 'templates' | 'classification',
    settingsTab: 'pan' as 'pan' | 'directories' | 'jellyfin' | 'wecom' | 'cms' | 'proxy' | 'users',

    // Interactive gauges & telemetry
    panUsedTB: 42.8,
    panTotalTB: 115.0,
    gatewayMs: 184,
    cdnHitPct: 98.4,
    tmdbHitPct: 94.2,
    syncRunning: false,
    syncLastRun: '3 分钟前',
    syncTotalFiles: 1247,

    // Inputs & modals
    shareInput: '',
    commandOpen: false,
    commandQuery: '',
    drawerMedia: null as DemoMediaItem | null,
    diagnoseBusy: false,
    diagnoseResult: null as null | { ok: boolean; cdnHost: string; status: number; range: boolean; ms: number; path: string },
    logQuery: '',
    logLevel: 'all',

    // Policy sandbox
    templateText: '{{title}} ({{year}})/Season {{season}}/{{title}} - {{season_episode}} - {{videoFormat}}{{fileExt}}',
    classKind: 'tv' as 'movie' | 'tv',
    classSample: '沧元图 (2023) · 国漫 · CN',
    classResult: '电视剧 / 国漫 / 沧元图 (2023) [tmdbid-229192]',

    // Upload demo
    uploadProgress: 68,
    uploadPaused: false,

    // Proxy probes
    probes: [
      { id: '115', name: '115 CDN 直链', ms: 18, ok: true, busy: false },
      { id: 'tmdb', name: 'TMDB API v4', ms: 42, ok: true, busy: false },
      { id: 'images', name: 'TMDB 图片节点', ms: 64, ok: true, busy: false },
      { id: 'jellyfin', name: 'Jellyfin / Emby', ms: 3, ok: true, busy: false },
      { id: 'wecom', name: '企业微信 API', ms: 51, ok: true, busy: false },
      { id: 'pan', name: '115 网盘接口', ms: 29, ok: true, busy: false },
    ],

    // Settings toggles
    settings: {
      autoSync: true,
      syncInterval: 10,
      checkLink: true,
      wecomEnabled: true,
      cmsEnabled: true,
      cmsReadOnly: false,
      proxyEnabled: true,
      proxyImages: true,
      mode: 'copy',
    },

    mediaItems: [
      {
        id: 'm1',
        title: '沙丘 2',
        year: '2024',
        category: '电影 / 欧美电影',
        tmdbId: 693134,
        specs: ['2160P', 'Dolby Vision', 'Atmos'],
        status: '302 就绪',
        ok: true,
        time: '2 分钟前',
        strmPath: '/mnt/zspace/115-strm/电影/欧美电影/沙丘 2 (2024) [tmdbid-693134]/沙丘 2 - 2160P DV Atmos.strm',
        cloudPath: '/媒体库/电影/欧美电影/沙丘 2 (2024)/Dune.Part.Two.2024.2160p.DV.mkv',
        grad: 'linear-gradient(145deg,#b45309,#451a03 60%,#1c1917)',
        cdnMs: 142,
      },
      {
        id: 'm2',
        title: '沧元图',
        year: '2023',
        category: '电视剧 / 国漫 · S01E73',
        tmdbId: 229192,
        specs: ['2160P', '60FPS', 'HEVC'],
        status: '追更同步',
        ok: true,
        time: '14 分钟前',
        strmPath: '/mnt/zspace/115-strm/电视剧/国漫/沧元图 (2023) [tmdbid-229192]/Season 01/沧元图 - S01E73.strm',
        cloudPath: '/媒体库/电视剧/国漫/沧元图 (2023)/S01E73.2160p.60fps.mkv',
        grad: 'linear-gradient(145deg,#2563eb,#1e3a8a 60%,#0f172a)',
        cdnMs: 168,
      },
      {
        id: 'm3',
        title: '三体',
        year: '2023',
        category: '电视剧 / 国产剧 · 全 30 集',
        tmdbId: 205121,
        specs: ['4K', 'HDR10', 'AAC'],
        status: '302 就绪',
        ok: true,
        time: '38 分钟前',
        strmPath: '/mnt/zspace/115-strm/电视剧/国产剧/三体 (2023) [tmdbid-205121]/Season 01/三体 - S01E01.strm',
        cloudPath: '/媒体库/电视剧/国产剧/三体 (2023)/Three-Body.S01E01.4K.HDR.mkv',
        grad: 'linear-gradient(145deg,#0891b2,#115e59 60%,#042f2e)',
        cdnMs: 196,
      },
      {
        id: 'm4',
        title: '奥本海默',
        year: '2023',
        category: '电影 / 欧美电影',
        tmdbId: 872585,
        specs: ['REMUX', 'HDR10+', 'DTS-HD'],
        status: '洗版保留',
        ok: true,
        time: '1 小时前',
        strmPath: '/mnt/zspace/115-strm/电影/欧美电影/奥本海默 (2023) [tmdbid-872585]/奥本海默 - REMUX.strm',
        cloudPath: '/媒体库/电影/欧美电影/奥本海默 (2023)/Oppenheimer.2023.UHD.REMUX.mkv',
        grad: 'linear-gradient(145deg,#c2410c,#7c2d12 60%,#1c1917)',
        cdnMs: 155,
      },
    ] as DemoMediaItem[],

    jobs: [
      { id: 'TR-9041', title: '沙丘 2 (2024) 2160P DV', source: '企业微信', status: 'completed', progress: 100, detail: '已转存并生成 STRM，Jellyfin 已刷新', time: '2 分钟前' },
      { id: 'TR-9040', title: '沧元图 S01E73 60FPS', source: '网页提交', status: 'completed', progress: 100, detail: '检测到分享更新，自动增量补齐第 73 集', time: '14 分钟前' },
      { id: 'TR-9039', title: '阿凡达：水之道 (2022) 4K HDR', source: '接收目录', status: 'organizing', progress: 76, detail: 'TMDB 匹配完成，正在写入 STRM 与 NFO', time: '处理中' },
      { id: 'TR-9038', title: '未知剧集包.S01.2160P', source: '企业微信', status: 'waiting_match', progress: 45, detail: '存在 3 个同名 TMDB 候选，等待确认', time: '28 分钟前' },
    ] as DemoJob[],

    executions: [
      {
        id: 'image:4374ebb5',
        title: '沧元图 (2023)',
        kindLabel: '图片刮削',
        item: '主海报 (poster.jpg)',
        status: 'planned',
        reason: '访问 TMDB 图片服务器（image.tmdb.org）时连接被重置，建议启用 TMDB 图片代理后重试',
        rawError: 'Get "https://image.tmdb.org/t/p/w780/m7aoxGa7NWw2abNIoWL8NxYzpO8.jpg": read: connection reset by peer',
        targetPath: '/mnt/zspace/115-strm/电视剧/国漫/沧元图 (2023)/poster.jpg',
        sourceUrl: 'https://image.tmdb.org/t/p/w780/m7aoxGa7NWw2abNIoWL8NxYzpO8.jpg',
        time: '10-03 14:39',
      },
      {
        id: 'image:e8f34a70',
        title: '沧元图 (2023)',
        kindLabel: '图片刮削',
        item: '背景剧照 (fanart.jpg)',
        status: 'planned',
        reason: '访问 TMDB 图片服务器（image.tmdb.org）时连接被重置，建议启用 TMDB 图片代理后重试',
        rawError: 'Get "https://image.tmdb.org/t/p/w780/7LzHgJ0OZJeG3eljeISJ09BdaaF.jpg": read: connection reset by peer',
        targetPath: '/mnt/zspace/115-strm/电视剧/国漫/沧元图 (2023)/fanart.jpg',
        sourceUrl: 'https://image.tmdb.org/t/p/w780/7LzHgJ0OZJeG3eljeISJ09BdaaF.jpg',
        time: '10-03 14:39',
      },
      {
        id: 'image:424ea9af',
        title: '沧元图 (2023)',
        kindLabel: '图片刮削',
        item: 'Season 01 季海报 (poster.jpg)',
        status: 'planned',
        reason: '访问 TMDB 图片服务器（image.tmdb.org）时连接中途断开（EOF），不影响正片 STRM 播放',
        rawError: 'Get "https://image.tmdb.org/t/p/w780/5CnVpRxOLWIFXMFvyxoiyaJPoU3.jpg": EOF',
        targetPath: '/mnt/zspace/115-strm/电视剧/国漫/沧元图 (2023)/Season 01/poster.jpg',
        sourceUrl: 'https://image.tmdb.org/t/p/w780/5CnVpRxOLWIFXMFvyxoiyaJPoU3.jpg',
        time: '10-03 14:40',
      },
    ] as DemoExecution[],

    logs: [
      { id: 1, level: 'info', category: 'playback', msg: '302 重定向成功：沙丘 2 (2024) → 115cdn-vip-sz.115.com (142ms, Range 206)', time: '04:42:18' },
      { id: 2, level: 'info', category: 'organize', msg: '整理入库完成：沧元图 - S01E73 · 已通知 Jellyfin 刷新媒体库', time: '04:30:07' },
      { id: 3, level: 'warn', category: 'tmdb', msg: '图片下载重试等待：沧元图 (2023)/poster.jpg（连接被重置）', time: '10-03 14:39' },
      { id: 4, level: 'info', category: 'sync', msg: '增量同步完成：扫描 1,247 项，新增 1 项，失效 0 项', time: '04:20:01' },
      { id: 5, level: 'info', category: 'wecom', msg: '收到企业微信分享指令并自动入队（TR-9041）', time: '04:15:44' },
    ],

    cacheEntries: [
      { key: 'tv:229192', title: '沧元图 (2023)', kind: '剧集详情 + 73 集', hits: 148, ttl: '剩余 26 天' },
      { key: 'movie:693134', title: '沙丘 2 (2024)', kind: '电影元数据', hits: 32, ttl: '剩余 29 天' },
      { key: 'tv:205121', title: '三体 (2023)', kind: '剧集详情 + 30 集', hits: 89, ttl: '剩余 21 天' },
    ],

    toasts: [] as DemoToast[],
  })

  function toast(text: string, tone: DemoToast['tone'] = 'ok') {
    const id = ++seq
    state.toasts.push({ id, tone, text })
    if (state.toasts.length > 3) state.toasts.shift()
    window.setTimeout(() => {
      const idx = state.toasts.findIndex(t => t.id === id)
      if (idx >= 0) state.toasts.splice(idx, 1)
    }, 3000)
  }

  function submitShare(raw?: string) {
    const text = (raw ?? state.shareInput).trim()
    const id = `TR-${9042 + state.jobs.length}`
    const title = text ? `分享投递 · ${text.slice(0, 28)}` : `星际穿越 (2014) 4K REMUX`
    state.jobs.unshift({
      id,
      title,
      source: '网页投递',
      status: 'organizing',
      progress: 35,
      detail: '已通过 115 秒传验证，正在进行 TMDB 识别与整理…',
      time: '刚刚',
    })
    state.shareInput = ''
    toast(`已投递转存任务 ${id}（演示模式实时模拟进度）`, 'ok')
    window.setTimeout(() => {
      const job = state.jobs.find(j => j.id === id)
      if (job && job.status === 'organizing') {
        job.progress = 100
        job.status = 'completed'
        job.detail = '已写入 STRM 索引并通知 Jellyfin 刷新'
        job.time = '刚刚完成'
        state.syncTotalFiles += 1
        toast(`任务 ${id} 已完成入库并就绪 302 直链`, 'ok')
      }
    }, 2200)
  }

  function triggerSync() {
    if (state.syncRunning) return
    state.syncRunning = true
    toast('已启动 115 媒体库增量同步…', 'info')
    window.setTimeout(() => {
      state.syncRunning = false
      state.syncLastRun = '刚刚'
      state.logs.unshift({
        id: ++seq,
        level: 'info',
        category: 'sync',
        msg: `增量同步完成：已校验 ${state.syncTotalFiles} 项，所有 STRM 映射健康`,
        time: '刚刚',
      })
      toast('增量同步已完成（0 项异常）', 'ok')
    }, 1500)
  }

  function retryExecution(id: string) {
    const item = state.executions.find(e => e.id === id)
    if (!item || item.status === 'completed') return
    item.status = 'completed'
    item.reason = ''
    item.time = '刚刚已修复'
    toast(`已成功重试：${item.title} · ${item.item}`, 'ok')
  }

  function retryAllExecutions() {
    let n = 0
    for (const item of state.executions) {
      if (item.status !== 'completed') {
        item.status = 'completed'
        item.reason = ''
        item.time = '刚刚已修复'
        n++
      }
    }
    if (n > 0) toast(`已批量重试并恢复全部 ${n} 项失败步骤`, 'ok')
  }

  function dismissExecution(id: string) {
    const idx = state.executions.findIndex(e => e.id === id)
    if (idx >= 0) {
      const [removed] = state.executions.splice(idx, 1)
      toast(`已清理步骤记录：${removed.title} · ${removed.item}`, 'info')
    }
  }

  function confirmWaitingJob(id: string) {
    const job = state.jobs.find(j => j.id === id)
    if (!job) return
    job.status = 'completed'
    job.progress = 100
    job.title = '漫长的季节 (2023) · 全 12 集'
    job.detail = '已确认 TMDB #223542 并完成整理入库'
    job.time = '刚刚'
    toast('已确认 TMDB 匹配并完成整理入库', 'ok')
  }

  function runDiagnose(media: DemoMediaItem) {
    state.drawerMedia = media
    state.diagnoseBusy = true
    state.diagnoseResult = null
    window.setTimeout(() => {
      state.diagnoseBusy = false
      const ms = Math.max(95, media.cdnMs + Math.round((Math.random() - 0.5) * 30))
      state.gatewayMs = ms
      state.diagnoseResult = {
        ok: true,
        cdnHost: '115cdn-vip-gz02.115.com',
        status: 206,
        range: true,
        ms,
        path: media.strmPath,
      }
      toast(`${media.title} 302 播放诊断通过（${ms} ms）`, 'ok')
    }, 650)
  }

  function probeSpeedTest(probeId?: string) {
    const list = probeId ? state.probes.filter(p => p.id === probeId) : state.probes
    for (const p of list) p.busy = true
    window.setTimeout(() => {
      for (const p of list) {
        p.busy = false
        p.ms = Math.max(2, p.ms + Math.round((Math.random() - 0.5) * 14))
        p.ok = true
      }
      state.gatewayMs = Math.max(110, 160 + Math.round(Math.random() * 35))
      toast(probeId ? '单服务连通探测完成' : '6 项上游服务连通探测完成（全部可达）', 'ok')
    }, 600)
  }

  function refreshQuota() {
    state.panUsedTB = Number((42.5 + Math.random() * 0.6).toFixed(1))
    toast('已刷新 115 账号与云端容量数据', 'ok')
  }

  return {
    state,
    toast,
    submitShare,
    triggerSync,
    retryExecution,
    retryAllExecutions,
    dismissExecution,
    confirmWaitingJob,
    runDiagnose,
    probeSpeedTest,
    refreshQuota,
  }
}

export type DemoController = ReturnType<typeof createDemoState>

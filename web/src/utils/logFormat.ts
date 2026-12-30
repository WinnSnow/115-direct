import type { AuditLog } from '../api/types'

const CATEGORY_LABELS: Record<string, string> = {
  transfer: '转存',
  receive: '接收',
  organize: '整理',
  library: '归档',
  recognition: '识别',
  scrape: '刮削',
  playback: '播放',
  sync: '同步',
  upload: '上传',
  file: '文件',
  jellyfin: 'Jellyfin',
  wecom: '企微',
  subscription: '追更',
  scheduler: '调度',
  cms: '兼容',
  auth: '登录',
  settings: '设置',
  runtime: '系统',
}

const LEVEL_LABELS: Record<string, string> = {
  error: '错误',
  warning: '警告',
  warn: '警告',
  info: '正常',
  debug: '调试',
}

const CLIENT_LABELS: Record<string, string> = {
  unknown: '未知客户端',
  vidhub: 'VidHub',
  infuse: 'Infuse',
  senplayer: 'SenPlayer',
  frameport: 'FramePort',
  jellyfin: 'Jellyfin',
  emby: 'Emby',
  curl: '探测脚本',
}

const MODE_LABELS: Record<string, string> = {
  cdn_redirect: '302 直链跳转',
  proxy: '代理转发',
  authorization_failed: '鉴权未通过',
  link_failed: '直链获取失败',
  link_backoff: '直链暂缓重试',
  media_not_found: '媒体不存在',
}

const STAGE_LABELS: Record<string, string> = {
  redirect_ready: '直链已就绪',
  link_resolve: '获取直链',
  link_backoff: '等待重试',
  cdn_probe: '直链连通性检查',
  backend_origin_mismatch: '请求来源校验未通过',
  backend_signature_invalid: '签名校验未通过',
  login_required: '缺少登录凭证',
  token_rejected: '播放令牌无效',
  playback_forbidden: '无播放权限',
}

const ORGANIZE_MODE_LABELS: Record<string, string> = {
  hardlink: '硬链接',
  symlink: '软链接',
  copy: '复制',
  move: '移动',
}

export function logCategoryLabel(category?: string): string {
  const key = (category || '').toLowerCase().trim()
  return CATEGORY_LABELS[key] || category || '系统'
}

export function logLevelLabel(level?: string): string {
  const key = (level || 'info').toLowerCase().trim()
  return LEVEL_LABELS[key] || level || '正常'
}

function parseKV(raw: string): Record<string, string> {
  const out: Record<string, string> = {}
  const re = /(\w+)=([^\s]+)/g
  let m: RegExpExecArray | null
  while ((m = re.exec(raw)) !== null) {
    out[m[1]] = m[2]
  }
  return out
}

function formatClient(raw?: string): string {
  if (!raw) return '未知客户端'
  return CLIENT_LABELS[raw.toLowerCase()] || raw
}

function formatMediaDisplay(log: AuditLog, idFallback?: string): string {
  if (log.media_name) return `《${log.media_name}》`
  if (idFallback) return `媒体(${idFallback.slice(0, 8)})`
  return '媒体文件'
}

function formatMs(raw?: string): string {
  if (!raw) return ''
  const n = Number(raw)
  if (!Number.isFinite(n)) return ''
  return `${Math.round(n)}ms`
}

export interface FormattedLog {
  summary: string
  detail?: string
  raw: string
  translated: boolean
}

export function formatLogMessage(log: AuditLog): FormattedLog {
  const raw = (log.message || '').trim()
  if (!raw) return { summary: '-', raw, translated: false }

  // 1. playback events (cdn_redirect / authorization_failed / proxy / link_failed / media_not_found)
  const playbackModeMatch = raw.match(/^(cdn_redirect|authorization_failed|link_failed|link_backoff|proxy|media_not_found)\s+/)
  if (playbackModeMatch) {
    const modeKey = playbackModeMatch[1]
    const kv = parseKV(raw)
    const media = formatMediaDisplay(log, kv.media)
    const client = formatClient(raw.match(/ client=(.*?) status=/)?.[1] || kv.client)
    const reason = raw.match(/ (?:首次失败|原因)：.+$/)?.[0].trim()
    const detail = [kv.cdn && `115 CDN 节点：${kv.cdn}`, reason].filter(Boolean).join(' · ') || undefined
    const status = kv.status || ''
    if (modeKey === 'cdn_redirect') {
      const ok = status === '302' || status === '200'
      const summary = ok
        ? `直链播放放行：${media}（客户端：${client}，HTTP ${status || '302'}）`
        : `直链播放异常：${media}（客户端：${client}，HTTP ${status}）`
      return { summary, detail, raw, translated: true }
    }
    if (modeKey === 'authorization_failed') {
      const reason = STAGE_LABELS[kv.stage] || kv.stage || '鉴权未通过'
      return {
        summary: `拒绝直链访问：${media}（${reason}，HTTP ${status || '403'}）`,
        detail: client !== '未知客户端' ? `客户端：${client}` : undefined,
        raw,
        translated: true,
      }
    }
    const modeText = MODE_LABELS[modeKey] || modeKey
    const stageText = STAGE_LABELS[kv.stage] || kv.stage || ''
    const extras = [client !== '未知客户端' ? `客户端：${client}` : '', stageText, status ? `HTTP ${status}` : ''].filter(Boolean).join('，')
    return {
      summary: `${modeText}：${media}${extras ? `（${extras}）` : ''}`,
      detail,
      raw,
      translated: true,
    }
  }

  // 2. runtime media delivery
  if (raw.startsWith('media delivery ')) {
    const kv = parseKV(raw)
    const media = formatMediaDisplay(log, kv.media)
    const client = formatClient(kv.client)
    const mode = MODE_LABELS[kv.mode] || kv.mode || '媒体投递'
    const cacheText = kv.cache === 'hit' ? '命中缓存' : kv.cache === 'miss' ? '实时获取' : ''
    const isProbe = kv.backend_probe === 'true'
    const status = kv.status || ''
    if (kv.mode === 'authorization_failed') {
      const reason = STAGE_LABELS[kv.stage] || kv.stage || '访问被拒'
      return {
        summary: `拒绝直链访问：${media}（${reason}，HTTP ${status || '403'}）`,
        detail: `客户端：${client}`,
        raw,
        translated: true,
      }
    }
    const prefix = isProbe ? '媒体探测' : '播放直链'
    const extras = [client !== '未知客户端' ? client : '', cacheText, status ? `HTTP ${status}` : ''].filter(Boolean).join(' · ')
    return {
      summary: `${prefix}（${mode}）：${media}${extras ? `（${extras}）` : ''}`,
      detail: kv.cdn_host ? `CDN 节点：${kv.cdn_host}` : undefined,
      raw,
      translated: true,
    }
  }

  // 3. runtime gateway request
  if (raw.startsWith('gateway request ')) {
    const kv = parseKV(raw)
    const path = kv.path || ''
    const client = formatClient(kv.client)
    const ms = formatMs(kv.elapsed_ms)
    const status = kv.status || ''
    const meta = [client !== '未知客户端' ? client : '', ms, status ? `HTTP ${status}` : ''].filter(Boolean).join(' · ')
    if (path.startsWith('/direct/')) {
      const media = formatMediaDisplay(log, kv.media)
      const cacheText = kv.cache === 'hit' ? '命中缓存' : kv.cache === 'miss' ? '实时拉取' : ''
      const fullMeta = [cacheText, meta].filter(Boolean).join(' · ')
      return {
        summary: `网关直链请求：${media}${fullMeta ? `（${fullMeta}）` : ''}`,
        raw,
        translated: true,
      }
    }
    if (path === '/Sessions/Playing/Progress') {
      return { summary: `播放器上报播放进度（${meta || '正常'}）`, raw, translated: true }
    }
    if (path === '/Sessions/Playing/Stopped') {
      return { summary: `播放器结束播放（${meta || '正常'}）`, raw, translated: true }
    }
    if (path === '/Sessions/Playing') {
      return { summary: `播放器开始播放（${meta || '正常'}）`, raw, translated: true }
    }
    if (path.includes('/PlaybackInfo')) {
      return { summary: `请求媒体播放信息 PlaybackInfo（${meta || '正常'}）`, raw, translated: true }
    }
    return {
      summary: `网关转发 ${kv.method || ''} ${path || '/'}（${meta || '完成'}）`,
      raw,
      translated: true,
    }
  }

  // 4. Service started
  if (raw.startsWith('115 Direct started')) {
    const kv = parseKV(raw)
    return {
      summary: `服务启动成功（管理台 ${kv.admin || ':9527'}，播放网关 ${kv.gateway || ':9096'}）`,
      raw,
      translated: true,
    }
  }

  // 5. Jellyfin proxy error
  if (raw.startsWith('Jellyfin proxy error=')) {
    const errText = raw.slice('Jellyfin proxy error='.length).trim()
    if (errText === 'context canceled') {
      return {
        summary: '播放器主动取消了请求连接（切集或退出播放时的正常中断）',
        raw,
        translated: true,
      }
    }
    return {
      summary: `Jellyfin 代理转发失败：${errText}`,
      raw,
      translated: true,
    }
  }

  // 6. WeCom raw receive line
  const wecomMatch = raw.match(/^企业微信消息已接收：类型=(\S*)\s+事件=(\S*)\s+按钮=(\S*)/)
  if (wecomMatch) {
    const [, msgType, ev, btn] = wecomMatch
    if (btn) return { summary: `收到企业微信交互按钮点击（${btn}）`, raw, translated: true }
    if (ev) return { summary: `收到企业微信事件通知（${ev}）`, raw, translated: true }
    const typeMap: Record<string, string> = { text: '文本', image: '图片', link: '链接', event: '事件' }
    return { summary: `收到企业微信${typeMap[msgType] || msgType || ''}消息`, raw, translated: true }
  }

  // 7. Organize task line with long file paths
  const orgMatch = raw.match(/^任务\s+organize:([^:\s]+):[^\s]+\s+文件\s+[^\s]+:\s+.+?\s+->\s+(.+?)；方式\s+(\w+)/)
  if (orgMatch) {
    const [, jobId, outputPath, mode] = orgMatch
    const fileName = outputPath.split('/').pop()?.replace(/\.strm$/i, '') || outputPath
    return {
      summary: `已完成入库整理：《${fileName}》（${ORGANIZE_MODE_LABELS[mode] || mode}）`,
      detail: `任务 ${jobId} · ${outputPath}`,
      raw,
      translated: true,
    }
  }

  // 8. Sync start / complete English tokens
  const syncStart = raw.match(/^开始(full|incremental)同步\s*·\s*目录CID\s*(\S+)\s*·\s*触发(\S+)/)
  if (syncStart) {
    const modeLabel = syncStart[1] === 'full' ? '全量' : '增量'
    const triggerMap: Record<string, string> = { manual: '手动触发', scheduled: '定时触发' }
    return {
      summary: `开始${modeLabel}同步 115 整理目录（${triggerMap[syncStart[3]] || syncStart[3]}）`,
      raw,
      translated: true,
    }
  }
  const syncDone = raw.match(/^(full|incremental)同步(\w+)\s*·\s*扫描(\d+)个视频\s*·\s*新增(\d+)条映射\s*·\s*源不可用(\d+)条/)
  if (syncDone) {
    const modeLabel = syncDone[1] === 'full' ? '全量' : '增量'
    const stateLabel = syncDone[2] === 'completed' ? '完成' : syncDone[2] === 'failed' ? '失败' : syncDone[2]
    return {
      summary: `${modeLabel}同步${stateLabel}：扫描 ${syncDone[3]} 个视频，新增 ${syncDone[4]} 条，不可用 ${syncDone[5]} 条`,
      raw,
      translated: true,
    }
  }

  // 9. Transfer created/update line
  const transferMatch = raw.match(/^企业微信分享接收任务\s+(\S+)\s*·\s*更新=(true|false)\s*·\s*文件清单=(\d+)\s*·\s*本次新增或变更=(\d+)/)
  if (transferMatch) {
    const [, jobId, isUpdate, total, delta] = transferMatch
    return {
      summary: isUpdate === 'true'
        ? `收到企微追更分享（任务 ${jobId}）：共 ${total} 个文件，增量新增/变更 ${delta} 个`
        : `收到企微分享转存（任务 ${jobId}）：共 ${total} 个文件`,
      raw,
      translated: true,
    }
  }

  // 10. Organize skip line
  if (raw.endsWith(': 现有版本优先') || raw.endsWith(': SHA1 与现有版本相同')) {
    const idx = raw.lastIndexOf(': ')
    const fname = raw.slice(0, idx).replace(/\.[^.]+$/, '')
    const reason = raw.slice(idx + 2)
    return {
      summary: `跳过重复剧集：${fname}（${reason}）`,
      raw,
      translated: true,
    }
  }

  return { summary: raw, raw, translated: false }
}

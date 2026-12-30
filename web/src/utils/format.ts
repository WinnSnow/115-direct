import type { MediaQuality } from '../api/types'

export type BadgeTone = 'ok' | 'info' | 'warn' | 'danger' | 'neutral'

export function uploadMethodLabel(method?: string): string {
  if (method === 'rapid') return '秒传'
  if (method === 'multipart') return '分片上传'
  if (method === 'mixed') return '多种方式'
  return '普通上传'
}

export function formatBytes(value?: number): string {
  if (!value || !Number.isFinite(value) || value <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const idx = Math.min(units.length - 1, Math.floor(Math.log(value) / Math.log(1024)))
  return `${(value / 1024 ** idx).toFixed(idx ? 1 : 0)} ${units[idx]}`
}

export function formatDateTime(value?: string): string {
  if (!value) return '-'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return new Intl.DateTimeFormat('zh-CN', {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  }).format(date)
}

export function formatRelative(value?: string): string {
  if (!value) return '-'
  const ts = new Date(value).getTime()
  if (Number.isNaN(ts)) return value
  const diffSec = Math.max(0, Math.round((Date.now() - ts) / 1000))
  if (diffSec < 60) return `${diffSec} 秒前`
  const diffMin = Math.round(diffSec / 60)
  if (diffMin < 60) return `${diffMin} 分钟前`
  const diffHr = Math.round(diffMin / 60)
  if (diffHr < 24) return `${diffHr} 小时前`
  return `${Math.round(diffHr / 24)} 天前`
}

const STATUS_LABELS: Record<string, string> = {
  completed: '已完成',
  cleaned: '已完成',
  success: '成功',
  queued: '排队中',
  transferring: '转存中',
  received: '已接收',
  split: '已拆分',
  matching: '识别中',
  organizing: '整理中',
  verifying: '校验中',
  running: '运行中',
  retry: '等待重试',
  waiting_match: '待确认',
  needs_confirmation: '待确认',
  unrecognized: '未识别',
  skipped: '已跳过',
  failed: '失败',
  pending: '待审核',
  moved: '已移出',
  ignored: '已忽略',
  confirmed: '已确认',
  restored: '已恢复',
  created: '等待上传',
  receiving: '接收分片中',
  ready: '就绪',
  remote_uploading: '上传至 115',
  uploading: '上传中',
  paused: '已暂停',
  cancelled: '已取消',
  dismissed: '已废弃',
  expired: '已过期',
  planned: '已计划',
  mapped: '已映射',
  written: '已写入',
  local_deleted: '已删本地',
}

export function statusLabel(status?: string): string {
  if (!status) return '未知'
  return STATUS_LABELS[status] || status
}

export function statusTone(status?: string): BadgeTone {
  if (!status) return 'neutral'
  if (['completed', 'cleaned', 'success', 'confirmed', 'restored', 'ready'].includes(status)) return 'ok'
  if (['failed', 'cancelled', 'expired', 'error'].includes(status)) return 'danger'
  if (['waiting_match', 'needs_confirmation', 'unrecognized', 'pending', 'skipped', 'paused', 'warning', 'warn'].includes(status)) return 'warn'
  if (['queued', 'transferring', 'received', 'matching', 'organizing', 'verifying', 'running', 'retry', 'receiving', 'remote_uploading', 'uploading', 'info'].includes(status)) return 'info'
  return 'neutral'
}

export function roleLabel(role?: string): string {
  if (role === 'admin') return '管理员'
  if (role === 'operator') return '操作员'
  return '只读用户'
}

export function sourceLabel(source?: string): string {
  const map: Record<string, string> = {
    web: '网页提交',
    wecom: '企业微信',
    rss: '自动追更',
    inbox: '接收目录',
    collection: '合集影片',
    local: '本地目录',
    manual: '手动整理',
    upload: '本地上传',
    scrape: '全库刮削',
    rescrape: '重新刮削',
    organization: '媒体整理',
  }
  return (source && map[source]) || source || '系统'
}

export function qualityChips(q?: MediaQuality): string[] {
  if (!q) return []
  return [
    q.resolution ? `${q.resolution}P` : '',
    q.fps ? `${q.fps}FPS` : '',
    q.hdr || '',
    q.codec || '',
    q.audio || '',
  ].filter(Boolean)
}

export function formatSeasonEpisode(season?: number, episode?: number, episodeEnd?: number): string {
  if (!episode || episode <= 0) return ''
  const s = `S${String(season ?? 0).padStart(2, '0')}`
  const e = `E${String(episode).padStart(2, '0')}`
  if (episodeEnd && episodeEnd > episode) {
    return `${s}${e}-E${String(episodeEnd).padStart(2, '0')}`
  }
  return `${s}${e}`
}

export async function copyToClipboard(text: string): Promise<boolean> {
  if (!text) return false
  try {
    if (window.isSecureContext && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // Fallback below for LAN HTTP or restricted clipboard permissions
  }
  try {
    const ta = document.createElement('textarea')
    ta.value = text
    ta.setAttribute('readonly', '')
    ta.style.position = 'fixed'
    ta.style.top = '-9999px'
    ta.style.left = '-9999px'
    document.body.appendChild(ta)
    ta.focus()
    ta.select()
    const ok = document.execCommand('copy')
    document.body.removeChild(ta)
    return ok
  } catch {
    return false
  }
}

export function generateHexToken(bytes = 32): string {
  const arr = new Uint8Array(bytes)
  window.crypto.getRandomValues(arr)
  return Array.from(arr, b => b.toString(16).padStart(2, '0')).join('')
}

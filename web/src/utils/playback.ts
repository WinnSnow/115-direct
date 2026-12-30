import type { PlaybackEvent } from '../api/types'

export function formatClientLabel(raw?: string): string {
  const value = (raw || '').trim()
  if (!value || value === 'unknown') return '未知播放器'
  const lower = value.toLowerCase()
  const aliases: Record<string, string> = {
    browser: '浏览器',
    backend_probe: 'Jellyfin 媒体探测',
    infuse: 'Infuse',
    vidhub: 'VidHub',
    senplayer: 'SenPlayer',
    fileball: 'Fileball',
    mpv: 'mpv',
    vlc: 'VLC',
    potplayer: 'PotPlayer',
    jellyfinmediaplayer: 'Jellyfin Media Player',
    'jellyfin android': 'Jellyfin Android',
    jellyfin: 'Jellyfin 客户端',
  }
  return aliases[lower] || value
}

export function formatPositionTicks(ticks?: number): string {
  if (!ticks || ticks <= 0) return ''
  const totalSec = Math.floor(ticks / 10_000_000)
  const hrs = Math.floor(totalSec / 3600)
  const mins = Math.floor((totalSec % 3600) / 60)
  const secs = totalSec % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  return hrs > 0 ? `${pad(hrs)}:${pad(mins)}:${pad(secs)}` : `${pad(mins)}:${pad(secs)}`
}

export function playbackEventMeta(ev: PlaybackEvent): { label: string; status: string } {
  const mode = String(ev.mode || ev.delivery || ev.stage || '')
  switch (mode) {
    case 'cdn_redirect':
      return { label: '302 直链放行', status: 'completed' }
    case 'client_started':
      return { label: '播放器开播', status: 'info' }
    case 'client_progress':
      return { label: '播放进度', status: 'info' }
    case 'client_stopped':
      return { label: '播放结束', status: 'neutral' }
    case 'authorization_failed':
      return { label: '鉴权失败', status: 'failed' }
    case 'media_not_found':
      return { label: '媒体不存在', status: 'failed' }
    case 'link_backoff':
      return { label: '直链暂缓重试', status: 'warn' }
    case 'link_failed':
      return { label: '直链签发失败', status: 'failed' }
    case 'segmented_playback_blocked':
      return { label: '拦截转码切片', status: 'warn' }
    default:
      if (ev.error) return { label: mode || '异常', status: 'failed' }
      if (ev.status && ev.status >= 400) return { label: mode || '异常', status: 'warn' }
      return { label: mode || '事件', status: 'info' }
  }
}

export function formatPlaybackDetail(ev: PlaybackEvent): string {
  if (ev.error) return ev.error
  const parts: string[] = []
  if (ev.reason) parts.push(ev.reason)
  if (ev.retry_after) parts.push(`${ev.retry_after} 秒后重试`)
  if (ev.cdn_host) {
    parts.push(ev.cdn_host)
    if (ev.status) parts.push(`HTTP ${ev.status}`)
    if (ev.cache === 'hit') parts.push('命中缓存')
    else if (ev.cache === 'miss' || ev.cache === 'fresh') parts.push('实时签发')
  }
  const pos = formatPositionTicks(ev.position_ticks)
  if (pos) parts.push(`进度 ${pos}`)
  if (ev.updates && ev.updates > 1) parts.push(`合并 ${ev.updates} 次心跳`)
  if (ev.play_method) {
    const pm = ev.play_method === 'DirectPlay' ? '原画直播' : ev.play_method === 'DirectStream' ? '直通流' : ev.play_method
    parts.push(pm)
  }
  if (!parts.length && ev.detail) parts.push(ev.detail)
  return parts.join(' · ') || '-'
}

import type { RSSSubscription } from '../api/types'

export function subLifecycle(sub: RSSSubscription): 'subscribing' | 'incomplete' | 'completed' {
  if (sub.progress?.lifecycle) return sub.progress.lifecycle
  if (sub.last_status === 'completed') return 'completed'
  if (sub.last_status === 'error' || !sub.enabled) return 'incomplete'
  return 'subscribing'
}

export function subProgressDenom(sub: RSSSubscription): number {
  const p = sub.progress
  if (!p) return 0
  return Math.max(p.tmdb_total_episodes || 0, p.total_episodes || 0)
}

export function subStateChip(sub: RSSSubscription): { label: string; cls: string } {
  const lc = subLifecycle(sub)
  const p = sub.progress
  if (lc === 'completed') {
    return { label: '已完成', cls: 'st-pill-done' }
  }
  if (sub.last_status === 'checking') {
    return { label: '首轮搜源中…', cls: 'st-pill-info' }
  }
  if (lc === 'incomplete') {
    if (p && p.missing_episodes > 0) {
      return { label: `未完成 · 缺 ${p.missing_episodes} 集`, cls: 'st-pill-warn' }
    }
    if (sub.last_status === 'error') {
      return { label: '未完成 · 异常', cls: 'st-pill-err' }
    }
    if (p?.failed_episodes) return { label: '未完成 · 抓取失败', cls: 'st-pill-err' }
    if (!sub.enabled) {
      return { label: '未完成 · 已暂停', cls: 'st-pill-muted' }
    }
    return { label: '未完成', cls: 'st-pill-warn' }
  }
  if (p && p.downloading_episodes > 0) {
    const pct = p.offline_avg_percent ? ` ${p.offline_avg_percent.toFixed(0)}%` : ''
    return { label: `离线中${pct}`, cls: 'st-pill-warn' }
  }
  if (p && p.organizing_episodes > 0) {
    return { label: `整理中 ${p.organizing_episodes}集`, cls: 'st-pill-info' }
  }
  if (sub.tmdb_kind === 'tv' && p?.tmdb_status && !p.tmdb_ended && p.total_episodes > 0 && p.organized_episodes === p.total_episodes) {
    return { label: '订阅中 · 已追平', cls: 'st-pill-info' }
  }
  return { label: '订阅中', cls: 'st-pill-info' }
}

export function tmdbMetaLine(sub: RSSSubscription): string {
  const p = sub.progress
  if (p?.catalog_pending) return '季集信息待核对'
  if (sub.tmdb_kind === 'movie') {
    return p && p.organized_episodes >= 1 ? '电影 · 已入库' : '电影 · 等待可用资源'
  }
  const parts: string[] = []
  if (p?.tmdb_ended) parts.push('TMDB 已完结')
  else if (p?.tmdb_status) parts.push('TMDB 连载中')
  const denom = subProgressDenom(sub)
  if (denom > 0) {
    parts.push(`${p?.organized_episodes || 0} / ${denom} 集`)
  }
  if (p?.next_episode_text && !p.tmdb_ended) {
    parts.push(`下集 ${p.next_episode_text}`)
  }
  return parts.join(' · ') || '等待首次巡检'
}

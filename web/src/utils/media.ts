import type { DiscoverMediaItem } from '../api/types'

export function mediaItemKey(item: DiscoverMediaItem): string {
  if (item.tmdb_id) return item.kind + ':tmdb:' + item.tmdb_id
  if (item.douban_id) return item.kind + ':douban:' + item.douban_id
  if (item.imdb_id) return item.kind + ':imdb:' + item.imdb_id
  // Items without a provider ID can still be distinct remakes.
  return [item.kind, item.title, item.year || 0].join(':')
}

export function mergeMediaPage(previous: DiscoverMediaItem[], batch: DiscoverMediaItem[]): DiscoverMediaItem[] {
  const seen = new Set(previous.map(mediaItemKey))
  const merged = [...previous]
  for (const item of batch) {
    const key = mediaItemKey(item)
    if (seen.has(key)) continue
    seen.add(key)
    merged.push(item)
  }
  return merged
}

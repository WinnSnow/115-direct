import { onScopeDispose, ref } from 'vue'
import type { DiscoverMediaItem, DiscoverMediaResponse } from '../api/types'
import { mergeMediaPage } from '../utils/media'

// Each view owns its request. A route/filter change cancels the previous page,
// including an in-flight "load more", without discarding a page on append errors.
export function useMediaList(fetchPage: (page: number, signal: AbortSignal) => Promise<DiscoverMediaResponse>) {
  const items = ref<DiscoverMediaItem[]>([])
  const loading = ref(false)
  const failed = ref(false)
  const page = ref(0)
  const hasMore = ref(false)
  const fallback = ref('')
  let pending: AbortController | undefined

  function reset() {
    pending?.abort()
    items.value = []
    loading.value = false
    failed.value = false
    page.value = 0
    hasMore.value = false
    fallback.value = ''
  }

  async function load(append = false) {
    if (append && (loading.value || !hasMore.value)) return
    if (!append) reset()
    const controller = new AbortController()
    pending = controller
    const next = page.value + 1
    loading.value = true
    failed.value = false
    try {
      const result = await fetchPage(next, controller.signal)
      if (controller.signal.aborted) return
      const batch = result.items || []
      items.value = mergeMediaPage(items.value, batch)
      page.value = result.page || next
      hasMore.value = Boolean(result.has_more && batch.length)
      fallback.value = result.fallback_message || ''
    } catch {
      if (!controller.signal.aborted) failed.value = true
    } finally {
      if (pending === controller) {
        pending = undefined
        loading.value = false
      }
    }
  }

  onScopeDispose(() => pending?.abort())
  return { items, loading, failed, page, hasMore, fallback, load, reset }
}

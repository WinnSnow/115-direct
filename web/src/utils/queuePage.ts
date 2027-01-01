import { computed, ref, shallowRef } from 'vue'
import { reportError } from '../stores/app'

export type QueueQuery = { status: string; limit: number; offset: number; focus?: string }
export type QueueStats = { all: number; attention: number; failed: number; offset: number }

export function useQueuePage<T>(
  request: (query: QueueQuery) => Promise<{ items: T[]; stats: QueueStats }>,
  initial: 'attention' | 'pending',
  error: string,
) {
  const items = shallowRef<T[]>([])
  const stats = ref<QueueStats>({ all: 0, attention: 0, failed: 0, offset: 0 })
  const filter = ref<string>(initial)
  const loading = ref(false)
  const page = ref(1)
  const size = ref(25)
  const total = computed(() => filter.value === 'all' ? stats.value.all : stats.value.attention)
  let requestId = 0

  async function change(next: number, limit: number, status = filter.value, focus?: string): Promise<void> {
    const id = ++requestId
    loading.value = true
    try {
      const res = await request({ status, limit, offset: (next - 1) * limit, focus })
      if (id !== requestId) return
      const last = Math.max(1, Math.ceil((status === 'all' ? res.stats.all : res.stats.attention) / limit))
      const current = 1 + Math.floor(res.stats.offset / limit)
      if (current > last) return change(last, limit, status)
      items.value = res.items
      filter.value = status
      stats.value = res.stats
      page.value = current
      size.value = limit
    } catch (err) {
      if (id === requestId) reportError(err, error)
    } finally {
      if (id === requestId) loading.value = false
    }
  }

  const load = () => change(page.value, size.value)
  const select = (status: string) => change(1, size.value, status)
  return { items, stats, filter, loading, page, size, total, change, select, load }
}

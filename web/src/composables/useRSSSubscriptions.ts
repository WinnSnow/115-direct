import { computed, onUnmounted, ref, watch } from 'vue'
import { rssApi } from '../api/endpoints'
import type { RSSSubscription } from '../api/types'
import { appStore } from '../stores/app'

// Only for the first frame on a quick return. Never persist subscription
// data in browser storage or carry it over to another login.
let recent: { at: number; items: RSSSubscription[] } | undefined
let session = 0
watch(appStore.session, () => {
  recent = undefined
  session++
}, { flush: 'sync' })

export function useRSSSubscriptions() {
  const owner = session
  const subscriptions = ref<RSSSubscription[]>(recent && Date.now() - recent.at < 45_000 ? recent.items : [])
  const listReady = ref(false)
  const listError = ref('')
  const loadingSubs = computed(() => !listReady.value && !listError.value && !subscriptions.value.length)
  let request: AbortController | undefined
  let disposed = false

  function invalidateList() {
    request?.abort()
    request = undefined
    if (!disposed && owner === session) recent = undefined
  }

  // A write supersedes any earlier read. Polls skip rather than interrupt a
  // live refresh, which can take longer than the six-second polling period.
  async function loadSubscriptions(mode: 'local' | 'refresh' | 'poll' = 'local'): Promise<boolean> {
    if (disposed || owner !== session || (mode === 'poll' && request)) return false
    request?.abort()
    const current = new AbortController()
    request = current
    if (mode === 'local') listError.value = ''
    try {
      const res = await rssApi.listSubscriptions(mode === 'local' ? 'local' : 'live', current.signal)
      if (current.signal.aborted || owner !== session) return false
      subscriptions.value = res.items || []
      recent = { items: subscriptions.value, at: Date.now() }
      listReady.value = true
      listError.value = ''
      if (mode === 'local' && res.refresh_needed) {
        request = undefined
        void loadSubscriptions('refresh')
      }
      return true
    } catch {
      if (!current.signal.aborted && owner === session) {
        listError.value = listReady.value || subscriptions.value.length ? '刷新失败，已保留上次的追更进度' : '读取追更列表失败'
      }
      return false
    } finally {
      if (request === current) request = undefined
    }
  }

  onUnmounted(() => {
    disposed = true
    request?.abort()
  })
  return { subscriptions, listReady, loadingSubs, listError, invalidateList, loadSubscriptions }
}

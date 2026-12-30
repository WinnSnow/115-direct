<script setup lang="ts">
import { ChevronDown, RefreshCw, Sparkles } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { organizeApi } from '../api/endpoints'
import type { RescrapeJob } from '../api/types'
import { route } from '../router'
import { formatDateTime } from '../utils/format'
import ScrapeMeter from './ScrapeMeter.vue'

const jobs = ref<RescrapeJob[]>([])
const latest = computed(() => jobs.value[0])
const active = (j: RescrapeJob) => ['queued', 'organizing', 'retry'].includes(j.status)
const running = computed(() => Boolean(latest.value && active(latest.value)))
const inLibrary = computed(() => route.section === 'library')
const expanded = ref(false)
const error = ref(false)
const loading = ref(false)
let timer = 0
let disposed = false
let again = false

function summary(j: RescrapeJob) {
  const name = j.source === 'auto' ? '自动刮削' : j.source === 'scrape' ? '全库补全' : '重新刮削'
  const status = j.status === 'completed' ? '已完成' : j.status === 'failed' ? '失败' :
    j.status === 'organizing' ? '进行中' : active(j) ? '已排队' : '已结束'
  return name + ' · ' + status
}

async function refresh() {
  window.clearTimeout(timer)
  if (disposed || document.hidden) return
  if (loading.value) { again = true; return }
  loading.value = true
  try {
    const data = await organizeApi.scrapeProgress()
    if (disposed) return
    jobs.value = data.items || []
    error.value = false
  } catch {
    error.value = true
  } finally {
    loading.value = false
    if (!disposed && !document.hidden) {
      if (again || error.value || running.value || inLibrary.value) {
        timer = window.setTimeout(refresh, again ? 0 : error.value ? 5000 : running.value ? 1000 : 15000)
      }
      again = false
    }
  }
}
watch(inLibrary, () => { expanded.value = false; void refresh() })
onMounted(() => {
  window.addEventListener('scrape-changed', refresh)
  document.addEventListener('visibilitychange', refresh)
  void refresh()
})
onBeforeUnmount(() => {
  disposed = true
  window.clearTimeout(timer)
  window.removeEventListener('scrape-changed', refresh)
  document.removeEventListener('visibilitychange', refresh)
})
</script>

<template>
  <section v-if="inLibrary || running" class="card scrape-panel" :class="{ live: running }" aria-label="刮削进度">
    <div class="head">
      <button type="button" class="toggle" :aria-expanded="expanded" @click="expanded = !expanded">
        <Sparkles :size="15" />
        <strong>刮削进度</strong>
        <span v-if="error" class="failure">进度暂时不可用，正在重试</span>
        <span v-else-if="latest" :class="{ failure: latest.status === 'failed' }">
          {{ running ? '' : '最近：' }}{{ summary(latest) }}
          <template v-if="!running && latest.result"> · {{ latest.result.files }} 个文件</template>
          <template v-if="!running"> · {{ formatDateTime(latest.updated_at) }}</template>
        </span>
        <span v-else>{{ loading ? '查询中…' : '暂无刮削任务' }}</span>
        <ChevronDown :size="15" :class="{ flipped: expanded }" />
      </button>
      <button class="btn btn-ghost btn-icon" type="button" aria-label="刷新刮削进度" :disabled="loading" @click="refresh">
        <RefreshCw :size="14" />
      </button>
    </div>
    <ScrapeMeter v-if="running && !error" :job="latest" />
    <div v-if="expanded" class="recent">
      <div v-for="j in jobs" :key="j.id || j.source" class="entry">
        <strong>{{ summary(j) }}</strong> · {{ formatDateTime(j.updated_at) }}
        <div v-if="j.result" class="num">
          处理 {{ j.result.files }}<template v-if="j.result.total"> / {{ j.result.total }}</template> 个文件
          <template v-if="j.source === 'rescrape'"> · NFO {{ j.result.nfos }} · 图片 {{ j.result.images }} · 未变 {{ j.result.unchanged }} · 保护 {{ j.result.protected }} · 下载失败 {{ j.result.failed_images }}</template>
          <template v-if="j.result.missing_images"> · 缺图 {{ j.result.missing_images }}</template>
          <div v-if="j.result.jellyfin" class="field-help">{{ j.result.jellyfin }}</div>
          <div v-if="j.result.current" class="field-help">{{ j.result.current }}</div>
        </div>
        <div v-else-if="j.title">{{ j.title }}</div>
        <div v-if="j.error" class="failure">{{ j.error }}</div>
      </div>
      <div class="field-help">保留最近的手动和全库任务。自动入库只显示当前刮削进度，完成记录见「刮削」日志。</div>
    </div>
  </section>
</template>

<style scoped>
.scrape-panel { margin-bottom: 12px; padding: 6px 14px; font-size: 13px; }
.scrape-panel.live { position: sticky; top: calc(var(--topbar-height) + 24px); z-index: 20; padding-bottom: 12px; border-color: var(--accent-border); }
.head, .toggle { display: flex; gap: 8px; align-items: center; }
.toggle { flex: 1; cursor: pointer; border: 0; padding: 6px 0; background: none; color: var(--text-secondary); font: inherit; text-align: left; }
.toggle svg, .toggle strong { color: var(--accent); flex: none; }
.toggle span { flex: 1; }
.flipped { transform: rotate(180deg); }
.recent { max-height: 36vh; overflow: auto; padding-bottom: 6px; }
.entry { border-top: 1px solid var(--border-subtle); padding: 9px 0; line-height: 1.65; overflow-wrap: anywhere; }
.failure { color: var(--status-danger); }
@media (max-width: 500px) {
  .scrape-panel { font-size: 12px; padding-inline: 10px; }
  .toggle { gap: 5px; }
}
</style>

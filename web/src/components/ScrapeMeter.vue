<script setup lang="ts">
import { computed } from 'vue'
import type { RescrapeJob } from '../api/types'

const props = defineProps<{ job: RescrapeJob; total?: number }>()
const result = computed(() => props.job.result)
const total = computed(() => result.value?.total || props.total || 0)
const done = computed(() => result.value?.files || 0)
const percent = computed(() => total.value ? Math.min(100, Math.floor(100 * done.value / total.value)) : 0)
</script>

<template>
  <div class="scrape-meter">
    <div class="meter-head">
      <strong>{{ job.status === 'organizing' ? result?.stage || '准备刮削' : '等待执行' }}</strong>
      <b v-if="total" class="num">{{ done }} / {{ total }} 个文件 · {{ percent }}%</b>
    </div>
    <progress aria-label="已处理文件" :max="total || 1" :value="total ? done : undefined" />
    <div v-if="result?.current" class="current" :title="result.current">{{ result.current }}</div>
    <div v-if="result && job.source === 'rescrape'" class="field-help num">
      已写入 {{ result.nfos }} 份 NFO · {{ result.images }} 张图片
      <span v-if="result.failed_images"> · 下载失败 {{ result.failed_images }}</span>
    </div>
  </div>
</template>

<style scoped>
.scrape-meter { display: grid; gap: 6px; min-width: 0; font-size: 13px; }
.meter-head { display: flex; justify-content: space-between; gap: 4px 10px; flex-wrap: wrap; color: var(--accent); }
progress { appearance: none; border: 0; display: block; width: 100%; height: 7px; overflow: hidden; border-radius: 8px; background: var(--bg-inset); accent-color: var(--accent); }
progress::-webkit-progress-bar { background: var(--bg-inset); }
progress::-webkit-progress-value { background: var(--accent-grad); border-radius: 8px; transition: width .25s; }
progress::-moz-progress-bar { background: var(--accent); }
.current { color: var(--text-secondary); overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
</style>

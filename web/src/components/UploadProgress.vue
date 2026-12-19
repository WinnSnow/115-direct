<script setup lang="ts">
import { computed } from 'vue'
import type { UploadProgress } from '../api/types'

const props = defineProps<{ progress: UploadProgress }>()
const stage = computed(() => props.progress.stage)
const label = computed(() => {
  switch (stage.value) {
    case 'queued': return '等待上传至 115'
    case 'checking': return '正在检查 115 秒传'
    case 'transferring': return props.progress.method === 'multipart' ? '115 分片上传' : '115 上传'
    case 'confirming': return '等待 115 确认'
    case 'registering': return '已上传，正在登记'
    case 'registration_failed': return '已上传，本地登记失败'
    case 'failed': return '115 上传失败'
    case 'completed': return '已上传至 115'
  }
})
const percent = computed(() => {
  const { total_bytes: total, uploaded_bytes: sent } = props.progress
  if (total <= 0) return stage.value === 'completed' ? 100 : 0
  if (sent >= total) return 100
  return Math.max(0, Math.min(99.9, sent * 100 / total))
})
const hasProgress = computed(() => stage.value === 'transferring' || stage.value === 'confirming' || props.progress.uploaded_bytes > 0)
const eta = computed(() => {
  const { total_bytes, uploaded_bytes, bytes_per_second } = props.progress
  if (stage.value !== 'transferring' || !bytes_per_second || uploaded_bytes >= total_bytes) return ''
  const seconds = Math.ceil((total_bytes - uploaded_bytes) / bytes_per_second)
  if (seconds >= 3600) return Math.floor(seconds / 3600) + ' 小时 ' + Math.floor(seconds % 3600 / 60) + ' 分'
  if (seconds >= 60) return Math.floor(seconds / 60) + ' 分 ' + (seconds % 60) + ' 秒'
  return seconds + ' 秒'
})

function size(bytes: number): string {
  if (bytes < 1024) return bytes + ' B'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  const n = Math.min(units.length - 1, Math.floor(Math.log(bytes) / Math.log(1024)))
  return (bytes / 1024 ** n).toFixed(n >= 3 ? 2 : 1) + ' ' + units[n]
}
</script>

<template>
  <div class="upload-meter num" :class="{ failed: stage === 'failed' || stage === 'registration_failed' }">
    <div class="meter-header">
      <strong>{{ label }}</strong>
      <span v-if="stage === 'transferring'" class="meter-speed" title="最近 5 秒上传到 115 的平均速度">{{ size(progress.bytes_per_second) }}/s</span>
      <span v-if="hasProgress" class="meter-percent">{{ percent.toFixed(1) }}%</span>
    </div>
    <template v-if="hasProgress">
      <div class="progress-track" role="progressbar" aria-label="上传至 115" :aria-valuenow="Number(percent.toFixed(1))" aria-valuemin="0" aria-valuemax="100">
        <div class="progress-fill" :style="{ width: percent + '%' }" />
      </div>
      <div class="meter-details">
        <span>{{ size(progress.uploaded_bytes) }} / {{ size(progress.total_bytes) }}</span>
        <span v-if="eta">预计剩余 {{ eta }}</span>
      </div>
    </template>
  </div>
</template>

<style scoped>
.upload-meter {
  display: grid;
  gap: 6px;
  margin: 4px 0;
  font-size: 12px;
  color: var(--text-secondary);
  font-variant-numeric: tabular-nums;
}
.meter-header, .meter-details {
  display: flex;
  align-items: center;
  gap: 4px 10px;
  flex-wrap: wrap;
}
.meter-header strong { font-size: 12px; color: var(--text-primary); }
.meter-speed, .meter-percent { font-weight: 650; color: var(--accent); }
.meter-percent { margin-left: auto; }
.meter-details { justify-content: space-between; color: var(--text-muted); }
.failed strong { color: var(--status-danger); }
.failed .progress-fill { background: var(--status-danger); }
</style>

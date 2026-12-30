<script setup lang="ts">
import { ref } from 'vue'
import { rssApi } from '../api/endpoints'
import { reportError } from '../stores/app'
import { formatDateTime } from '../utils/format'

const props = defineProps<{ disabled: boolean }>()
const emit = defineEmits<{ (event: 'queued'): void }>()
const batches = ref<Awaited<ReturnType<typeof rssApi.legacyCMSBatches>>['items']>()
const preview = ref<Awaited<ReturnType<typeof rssApi.repairLegacyCMS>>>()
const selected = ref('')
const busy = ref(false)

async function open(event: Event) {
  if (!(event.target as HTMLDetailsElement).open || busy.value || batches.value) return
  busy.value = true
  try {
    batches.value = (await rssApi.legacyCMSBatches()).items
  } catch (err) {
    reportError(err, '读取历史 qB 任务失败')
  } finally {
    busy.value = false
  }
}

async function check(send = false) {
  if (props.disabled || busy.value || !selected.value) return
  const token = send ? preview.value?.confirm : undefined
  if (send && (!token || !window.confirm(`确认将「${preview.value?.title}」的缺失文件分享给已配置的 CMS 转存？`))) return
  preview.value = undefined
  busy.value = true
  try {
    preview.value = await rssApi.repairLegacyCMS(selected.value, token)
    if (preview.value.queued) emit('queued')
  } catch (err) {
    reportError(err, '历史任务核对失败')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <details class="repair" @toggle="open">
    <summary>补发历史 qB 任务</summary>
    <p class="field-help">仅列出旧版已上传的手动任务。先核对目标 Jellyfin，确认后才会创建 115 分享。已入库或 24 小时内已提交的集数会跳过。</p>
    <p v-if="disabled" class="field-help">需要管理员写入权限并已开启手动任务自动同步。</p>
    <p v-else-if="!batches?.length" class="field-help">{{ busy ? '正在读取…' : '暂无可核对的旧版 qB 任务。' }}</p>
    <div v-else class="row">
      <select v-model="selected" class="select" aria-label="历史 qB 任务" :disabled="busy" @change="preview = undefined">
        <option value="">选择要核对的任务</option>
        <option v-for="b in batches" :key="b.hash" :value="b.hash">{{ formatDateTime(b.created_at) }} · {{ b.file_count }} 个文件 · {{ b.title }}</option>
      </select>
      <button class="btn btn-sm" type="button" :disabled="!selected || busy" @click="check()">{{ busy ? '处理中…' : '核对缺集' }}</button>
    </div>
    <div v-if="preview" class="row" role="status">
      <span>{{ preview.title }} · {{ preview.message }}</span>
      <button v-if="preview.confirm" class="btn btn-sm btn-primary" type="button" :disabled="busy || disabled" @click="check(true)">确认补发</button>
    </div>
  </details>
</template>

<style scoped>
.repair { padding: 12px 14px; margin: 10px 0 14px; border: 1px solid var(--border-subtle); border-radius: var(--radius-md); font-size: 13px; }
summary { cursor: pointer; font-weight: 600; color: var(--accent); }
.row { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-top: 10px; }
.row span { overflow-wrap: anywhere; }
.select { flex: 1 1 200px; min-width: 0; max-width: 100%; }
</style>

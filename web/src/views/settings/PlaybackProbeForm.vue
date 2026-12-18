<script setup lang="ts">
import { Check, X } from 'lucide-vue-next'
import { computed, reactive, ref } from 'vue'
import { playbackPluginApi, type ProbeSettings } from '../../api/playbackPlugin'
import { canWrite, pushToast, reportError } from '../../stores/app'

const props = defineProps<{ settings: ProbeSettings; disabled: boolean }>()
const emit = defineEmits<{ close: []; saved: [settings: ProbeSettings] }>()
// Keep an independent draft while status and cooldown data refresh.
const draft = reactive({ ...props.settings })
const saving = ref(false)
const fields: { key: keyof ProbeSettings; label: string; min: number; max: number; unit: string }[] = [
  { key: 'initial_probe_bytes', label: '小采样大小', min: 32768, max: 100000000, unit: '字节' },
  { key: 'initial_analyze_seconds', label: '小采样分析时长', min: 1, max: 30, unit: '秒' },
  { key: 'initial_timeout_seconds', label: '小采样执行超时', min: 1, max: 89, unit: '秒' },
  { key: 'extended_probe_bytes', label: '扩大采样大小', min: 32768, max: 100000000, unit: '字节' },
  { key: 'extended_analyze_seconds', label: '扩大采样分析时长', min: 1, max: 30, unit: '秒' },
  { key: 'extended_timeout_seconds', label: '扩大采样执行超时', min: 1, max: 89, unit: '秒' },
  { key: 'metadata_max_age_hours', label: '媒体信息有效期', min: 1, max: 168, unit: '小时' },
  { key: 'probe_failure_cooldown_seconds', label: '失败冷却时间', min: 0, max: 3600, unit: '秒' },
]
const validation = computed(() => {
  for (const field of fields) {
    const n = draft[field.key]
    if (!Number.isInteger(n) || n < field.min || n > field.max) {
      return `${field.label}需填写 ${field.min} 至 ${field.max} 之间的整数`
    }
  }
  if (draft.extended_probe_bytes < draft.initial_probe_bytes) return '扩大采样大小应大于或等于小采样大小'
  if (draft.extended_analyze_seconds < draft.initial_analyze_seconds) return '扩大采样分析时长应大于或等于小采样分析时长'
  if (draft.initial_timeout_seconds + draft.extended_timeout_seconds > 90) return '两档执行超时总和最多 90 秒'
  return ''
})

async function save() {
  if (saving.value || props.disabled || !canWrite.value || validation.value) return
  saving.value = true
  try {
    const result = await playbackPluginApi.update(draft)
    pushToast('探测参数已保存，下一轮探测使用新设置', 'ok')
    emit('saved', result)
  } catch (err) {
    reportError(err, '保存探测参数失败')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <form class="card probe-form" @submit.prevent="save">
    <header class="card-header">
      <div>
        <h3 class="card-title">探测参数</h3>
        <p class="card-desc">保存至 Jellyfin 插件配置，无需重启。1 MB 等于 1,000,000 字节。</p>
      </div>
      <button class="btn btn-sm" type="button" :disabled="saving" aria-label="关闭参数设置" @click="emit('close')"><X :size="15" /></button>
    </header>
    <div class="tuning-grid">
      <label v-for="f in fields" :key="f.key" class="field">
        <span class="field-label">{{ f.label }}（{{ f.unit }}）</span>
        <input v-model.number="draft[f.key]" :name="f.key" :aria-label="f.label" class="input num" type="number"
          required :min="f.min" :max="f.max" step="1" :disabled="saving || !canWrite" />
      </label>
    </div>
    <div class="tuning-footer">
      <span v-if="validation" role="alert" class="invalid">{{ validation }}</span>
      <span v-else>有效期 1–168 小时，冷却 0–3600 秒。填 0 关闭冷却。</span>
      <div class="page-actions">
        <button class="btn btn-sm" type="button" :disabled="saving" @click="emit('close')">取消</button>
        <button class="btn btn-primary btn-sm" type="submit" :disabled="saving || disabled || !canWrite || !!validation">
          <Check :size="15" />{{ saving ? '保存中…' : '保存并生效' }}
        </button>
      </div>
    </div>
  </form>
</template>

<style scoped>
.tuning-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 14px; }
.tuning-footer { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; margin-top: 18px; color: var(--text-secondary); font-size: 13px; }
.invalid { color: var(--status-danger); }
@container (max-width: 650px) {
  .tuning-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .tuning-grid .field:nth-child(2) { grid-area: 2/1; }
  .tuning-grid .field:nth-child(3) { grid-area: 3/1; }
  .tuning-grid .field:nth-child(4) { grid-area: 1/2; }
  .tuning-grid .field:nth-child(5) { grid-area: 2/2; }
  .tuning-grid .field:nth-child(6) { grid-area: 3/2; }
  .tuning-grid .field-label { font-size: 12px; }
}
</style>

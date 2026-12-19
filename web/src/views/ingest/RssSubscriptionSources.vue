<script setup lang="ts">
import { Rss, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { rssApi } from '../../api/endpoints'
import type { RSSSourceMeta, RSSSubscription } from '../../api/types'
import { canWrite } from '../../stores/app'

const props = defineProps<{
  sub: RSSSubscription
  sources: RSSSourceMeta[]
  defaultIds: string[]
  canCheck: boolean
}>()
const emit = defineEmits<{
  close: []
  manage: []
  saved: [sub: RSSSubscription, check: boolean]
}>()

const dialog = ref<HTMLDialogElement>()
onMounted(() => dialog.value?.showModal())
onBeforeUnmount(() => dialog.value?.close())

// Keep the draft independent of both the search workbench and background progress refreshes.
const original = props.sub.sources || []
const hasURL = !!props.sub.custom_url?.trim()
// Search resolves an empty list to the current defaults only when there is no standalone URL.
const follow = ref(!hasURL && !original.length)
const manual = ref([...(follow.value ? props.defaultIds : original)])
const selected = computed({
  get: () => follow.value ? props.defaultIds : manual.value,
  set: (ids: string[]) => { manual.value = ids },
})
const saving = ref(false)
const error = ref('')
const groups = computed(() => [
  { name: '常驻 RSS', custom: true, items: props.sources.filter(s => s.id.startsWith('rss:')) },
  { name: '内置检索源', custom: false, items: props.sources.filter(s => !s.id.startsWith('rss:')) },
])
const otherIds = computed(() => original.filter(id => !props.sources.some(s => s.id === id)))
const available = computed(() => selected.value.filter(id =>
  props.sources.some(s => s.id === id) || id.startsWith('tg:'),
))
const invalid = computed(() => {
  if (hasURL) return ''
  if (!available.value.length) return '请至少选择一个可用的检索源。'
  if (!props.sub.query && !available.value.some(id => id.startsWith('rss:'))) {
    return '此订阅没有关键词，请至少保留一个常驻 RSS 源。'
  }
  return ''
})
const changed = computed(() => {
  const ids = follow.value ? [] : manual.value
  return ids.length !== original.length || ids.some(id => !original.includes(id))
})
const canSave = computed(() => canWrite.value && !saving.value && !invalid.value && changed.value)

function manage() {
  if (changed.value && !window.confirm('放弃本次未保存的选择，前往管理常驻 RSS？')) return
  emit('manage')
}

async function save(check: boolean) {
  if (!canSave.value || (check && !props.canCheck)) return
  saving.value = true
  error.value = ''
  try {
    const { item } = await rssApi.updateSubscription(props.sub.id, {
      sources: follow.value ? [] : manual.value,
      sources_set: true,
    })
    emit('saved', item, check)
  } catch (err) {
    error.value = err instanceof Error ? err.message : '检索源保存失败，请重试。'
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <dialog
    ref="dialog"
    class="source-dialog"
    aria-labelledby="source-dialog-title"
    @click.self="!saving && emit('close')"
    @keydown.esc.stop
    @cancel.prevent="!saving && emit('close')"
  >
    <form class="modal-panel" @submit.prevent="save(false)">
      <div class="modal-header">
        <div>
          <h2 id="source-dialog-title" class="card-title"><Rss :size="16" /> 订阅检索源</h2>
          <p class="card-desc">{{ sub.name }}</p>
        </div>
        <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭" :disabled="saving" @click="emit('close')">
          <X :size="17" />
        </button>
      </div>
      <div class="modal-body">
        <label v-if="!hasURL && sub.query" :class="{ chosen: follow }">
          <input v-model="follow" type="checkbox" :disabled="saving" />
          <span>
            <strong>跟随默认检索源</strong>
            <small>每次巡检使用最新的默认源。关闭后可单独勾选。</small>
          </span>
        </label>
        <p v-else-if="hasURL" class="hint">已保留此订阅的专用 RSS 链接，可在下方添加其他来源。</p>

        <section v-for="group in groups" :key="group.name">
          <div class="source-heading">
            <strong>{{ group.name }}</strong>
            <button v-if="group.custom" type="button" class="btn btn-ghost btn-sm" :disabled="saving" @click="manage">
              管理常驻 RSS
            </button>
          </div>
          <p v-if="!group.items.length" class="hint">尚无启用的常驻 RSS，点击「管理常驻 RSS」添加。</p>
          <div class="source-grid">
            <label v-for="src in group.items" :key="src.id" :class="{ chosen: selected.includes(src.id) }" :title="src.description">
              <input v-model="selected" type="checkbox" :value="src.id" :disabled="follow || saving || (!sub.query && !group.custom && !original.includes(src.id))" />
              <span>{{ src.name }}</span>
            </label>
          </div>
        </section>

        <section v-if="otherIds.length && !follow">
          <strong>其他已保存来源</strong>
          <div class="source-grid">
            <label v-for="id in otherIds" :key="id">
              <input v-model="selected" type="checkbox" :value="id" :disabled="saving" />
              <span>{{ id }}{{ id.startsWith('tg:') ? '' : '（已停用或移除）' }}</span>
            </label>
          </div>
        </section>
        <p v-if="error || invalid" class="error" role="alert">{{ error || invalid }}</p>
        <p v-else class="hint">
          已选 {{ available.length + Number(hasURL) }} 个源，仅修改此订阅。<template v-if="canCheck">巡检会自动提交新资源。</template>
        </p>
      </div>
      <div class="modal-footer">
        <button type="button" class="btn btn-ghost" :disabled="saving" @click="emit('close')">取消</button>
        <button v-if="canCheck" type="button" class="btn" :disabled="!canSave" @click="save(true)">保存并巡检</button>
        <button type="submit" class="btn btn-primary" :disabled="!canSave">{{ saving ? '保存中…' : '保存检索源' }}</button>
      </div>
    </form>
  </dialog>
</template>

<style scoped>
.source-dialog {
  width: min(560px, calc(100% - 24px));
  max-width: none;
  max-height: none;
  padding: 0;
  border: 0;
  border-radius: var(--radius-lg);
  background: transparent;
  color: var(--text-primary);
  box-shadow: var(--shadow-lg);
}
.source-dialog::backdrop {
  background: rgba(8, 15, 30, 0.56);
  backdrop-filter: blur(6px);
}
.modal-panel { max-height: calc(100dvh - 32px); }
.modal-header { overflow-wrap: anywhere; }
.modal-header .btn { flex-shrink: 0; }
.card-title, .source-heading, label {
  display: flex;
  align-items: center;
  gap: 8px;
}
.card-title svg, input { color: var(--accent); }
.source-heading { justify-content: space-between; }
.source-heading .btn { color: var(--accent); }
.source-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  margin-top: 6px;
}
label {
  padding: 9px 11px;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-sm);
  background: var(--bg-elevated);
  font-size: 13px;
  overflow-wrap: anywhere;
  cursor: pointer;
}
.chosen {
  border-color: var(--accent-border);
  background: var(--accent-soft);
}
label:has(input:disabled) { cursor: not-allowed; }
input { margin: 0; width: 16px; height: 16px; flex: none; accent-color: var(--accent); }
small, .hint, .error { display: block; color: var(--text-secondary); font-size: 12px; }
.error { color: var(--status-danger); }
@media (max-width: 480px) {
  .modal-header, .modal-body, .modal-footer { padding: 12px; }
  .modal-footer .btn { padding: 0 9px; }
  label { padding: 9px 7px; gap: 6px; }
}
</style>

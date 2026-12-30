<script setup lang="ts">
import { ChevronLeft, ChevronRight, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { tvboxApi, type ApplyChange, type Inspection, type MOVBatchOptions, type MOVFilterChange, type Overview } from '../../api/tvbox'

const props = defineProps<{ data: Overview; locked: boolean; change: ApplyChange }>()
const emit = defineEmits<{ close: [] }>()
const sources = props.data.sources.filter(s => s.enabled)
const options = shallowRef<MOVBatchOptions>()
const source = ref(sources[0]?.id || '')
const kind = ref<'site' | 'line'>('site')
const query = ref('')
const page = ref(1)
const size = 30
const first = ref('')
const channel = ref('')
const cardPage = ref(1)
const cardSize = 50
const rows = shallowRef<Inspection[]>([])
const changes = ref(new Map<string, MOVFilterChange>())
const loading = ref(true)
const error = ref('')
const stale = ref(false)
let seq = 0

const matches = computed(() => {
  const text = query.value.trim().toLowerCase()
  return rows.value.filter(row => row.kind === kind.value && (!text ||
    [row.name, row.list, row.group, row.variant].join(' ').toLowerCase().includes(text)))
})
const cardMatches = computed(() => {
  const text = channel.value.trim().toLowerCase()
  const all = options.value?.cards || []
  return text ? all.filter(c => [c.group, c.name, c.tvg_id].join(' ').toLowerCase().includes(text)) : all
})
// Do not create thousands of native option nodes when the dialog opens.
// Keep the current choice visible when paging or changing the search term.
const cardPages = computed(() => Math.max(1, Math.ceil(cardMatches.value.length / cardSize)))
const cards = computed(() => {
  const list = cardMatches.value.slice((cardPage.value - 1) * cardSize, cardPage.value * cardSize)
  if (first.value && !list.some(c => c.id === first.value)) {
    const current = options.value?.cards.find(c => c.id === first.value)
    if (current) list.unshift(current)
  }
  return list
})
const paged = computed(() => matches.value.slice((page.value - 1) * size, page.value * size))
const pages = computed(() => Math.max(1, Math.ceil(matches.value.length / size)))
const count = computed(() => [...changes.value.values()].filter(c => c.kind === 'site').length)
const moved = computed(() => options.value && options.value.first !== first.value)
const busy = computed(() => props.locked || stale.value || loading.value)
const rowKey = (item: Inspection) => [source.value, item.kind, item.id].join(':')
function toggle(row: Inspection) {
  const key = rowKey(row)
  if (!changes.value.delete(key)) {
    changes.value.set(key, { source_id: source.value, id: row.id, kind: row.kind, enabled: !row.enabled })
  }
}

async function load() {
  const request = ++seq
  loading.value = true
  rows.value = []
  error.value = ''
  try {
    if (!options.value) {
      const data = await tvboxApi.batchOptions()
      if (request !== seq) return
      if (data.revision !== props.data.mov?.revision) { stale.value = true; return }
      options.value = data
      first.value = data.first
    }
    if (!source.value) return
    const list = await tvboxApi.inspect(source.value)
    if (request === seq) rows.value = list
  } catch (err) {
    if (request === seq) error.value = err instanceof Error ? err.message : '读取订阅失败'
  } finally { if (request === seq) loading.value = false }
}
watch([source, kind], () => { query.value = '' })
watch([source, kind, query], () => { page.value = 1 })
watch(channel, () => { cardPage.value = 1 })
watch(source, load)
onMounted(load)
onBeforeUnmount(() => { seq++ })
function close() { if (!props.locked) emit('close') }

async function submit() {
  const data = options.value
  if (!data || busy.value || error.value || (!moved.value && !changes.value.size) || changes.value.size > 256) return
  const body = { snapshot: data.snapshot, changes: [...changes.value.values()], first: moved.value ? first.value : undefined }
  const ok = await props.change('联动调整已保存，请在设备上刷新原订阅', revision => tvboxApi.saveBatch(body, revision))
  if (ok) emit('close')
  else stale.value = true
}
</script>

<template>
  <Teleport to="body">
    <div class="modal-backdrop" @keydown.esc="close" @click.self="close">
      <section role="dialog" aria-modal="true" aria-label="联动调整" class="modal-panel batch">
        <div class="modal-header">
          <div>
            <h2 class="card-title">联动调整</h2>
            <p class="card-desc">站点和线路沿用通用筛选，会影响原有导出。频道置顶只影响 MOV。</p>
          </div>
          <button class="btn btn-icon btn-ghost" aria-label="关闭" :disabled="locked" @click="close"><X :size="16" /></button>
        </div>
        <div v-if="stale" class="empty-state">本次未确认保存，请关闭后刷新页面，核对最新内容再调整。</div>
        <div v-else-if="error" class="empty-state">{{ error }}<button class="btn" @click="load">重试</button></div>
        <div v-else class="modal-body">
          <div class="tools">
            <select v-model="source" class="select" aria-label="联动订阅" :disabled="busy">
              <option v-for="(s, i) in sources" :key="s.id" :value="s.id">{{ i + 1 }} · {{ s.name }}</option>
            </select>
            <select v-model="kind" class="select" aria-label="筛选类别" :disabled="busy">
              <option value="site">点播站点</option><option value="line">直播线路</option>
            </select>
          </div>
          <input v-model="query" class="input" type="search" aria-label="查找站点或线路" placeholder="按站点、频道或分组查找" :disabled="busy" />
          <div class="hint field-help">
            <span>勾选保留 · 匹配 {{ matches.length }} 项</span>
            <div class="pages">
              <button class="btn btn-icon" aria-label="上一页" :disabled="busy || page <= 1" @click="page--"><ChevronLeft :size="14" /></button>
              {{ page }} / {{ pages }}
              <button class="btn btn-icon" aria-label="下一页" :disabled="busy || page >= pages" @click="page++"><ChevronRight :size="14" /></button>
            </div>
          </div>
          <div class="choices">
            <p v-if="loading" class="field-help">读取中…</p>
            <p v-else-if="!paged.length" class="field-help">没有匹配项</p>
            <label v-for="row in paged" :key="rowKey(row)" :class="{ changed: changes.has(rowKey(row)) }">
              <input type="checkbox" :checked="changes.get(rowKey(row))?.enabled ?? row.enabled" :disabled="busy" @change="toggle(row)" />
              <span>{{ row.name }}<small class="field-help">{{ [row.list, row.group, row.variant].filter(Boolean).join(' · ') }}</small></span>
              <small v-if="changes.has(rowKey(row))">{{ row.enabled ? '待排除' : '待恢复' }}</small>
            </label>
          </div>
          <div class="field">
            <div class="hint">
              <label for="mov-first" class="field-label">MOV 频道置顶</label>
              <div v-if="cardPages > 1" class="pages field-help">
                <button class="btn btn-icon" aria-label="上一页置顶频道" :disabled="busy || cardPage <= 1" @click="cardPage--"><ChevronLeft :size="14" /></button>
                {{ cardPage }} / {{ cardPages }}
                <button class="btn btn-icon" aria-label="下一页置顶频道" :disabled="busy || cardPage >= cardPages" @click="cardPage++"><ChevronRight :size="14" /></button>
              </div>
            </div>
            <div class="tools">
              <input v-model="channel" class="input" type="search" aria-label="查找置顶频道" placeholder="搜索台名或分组" :disabled="busy" />
              <select id="mov-first" v-model="first" class="select" :disabled="busy">
                <option value="">按原频道顺序</option>
                <option v-for="c in cards" :key="c.id" :value="c.id">{{ c.name }} · {{ c.group }}{{ c.tvg_id ? ' · ' + c.tvg_id : '' }}</option>
              </select>
            </div>
            <span v-if="channel && !cardMatches.length" class="field-help">没有匹配的频道，保留当前选择</span>
          </div>
        </div>
        <div class="modal-footer">
          <span class="field-help" role="status">
            <template v-if="changes.size > 256">一次最多调整 256 项</template>
            <template v-else>站点 {{ count }} · 线路 {{ changes.size - count }}{{ moved ? ' · 置顶已改' : '' }}</template>
          </span>
          <button class="btn" :disabled="locked" @click="close">取消</button>
          <button class="btn btn-primary" :disabled="busy || !!error || (!moved && !changes.size) || changes.size > 256" @click="submit">一次保存</button>
        </div>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.batch { width: min(680px, 100%); }
.tools { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 8px; }
.tools > * { width: 100%; min-width: 0; }
.modal-body > * { flex-shrink: 0; }
.hint, .pages { display: flex; align-items: center; gap: 8px; justify-content: space-between; flex-wrap: wrap; }
.choices { height: min(31vh, 280px); overflow: auto; overscroll-behavior: contain; border: 1px solid var(--border-subtle); border-radius: var(--radius-sm); }
.choices label { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: 10px; padding: 8px 12px; font-size: 13px; overflow-wrap: anywhere; }
.choices label + label { border-top: 1px solid var(--border-subtle); }
.choices .field-help { display: block; }
.choices p { padding: 12px; }
.changed { background: var(--bg-inset); color: var(--accent); }
.choices input { accent-color: var(--accent); }
.modal-footer { flex-wrap: wrap; }
.modal-footer span { margin-right: auto; }
@media (max-width: 520px) {
  .tools { grid-template-columns: minmax(0, 1fr); }
  .modal-header, .modal-body, .modal-footer { padding: 12px; }
  .modal-footer span { width: 100%; }
}
</style>

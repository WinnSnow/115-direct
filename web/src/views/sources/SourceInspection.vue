<script setup lang="ts">
import { ChevronLeft, ChevronRight, Search, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { tvboxApi, type ApplyChange, type Inspection, type MOVType3Input, type MOVVODDecision, type Source } from '../../api/tvbox'
import { pushToast, reportError } from '../../stores/app'
import { copyToClipboard, formatDateTime } from '../../utils/format'

const props = defineProps<{
  source: Source; kind: Inspection['kind']; published: boolean; movEnabled: boolean; locked: boolean; change: ApplyChange
}>()
const emit = defineEmits<{ close: [] }>()
const sites = props.kind === 'site'
const rows = ref<Inspection[]>([])
const list = ref('')
const query = ref('')
const status = ref('')
const loading = ref(true)
const error = ref('')
const progress = ref('')
const running = ref(false)
const busy = computed(() => props.locked || running.value)
const excluded = ref(new Set<string>())
const reviews = ref<Record<string, string>>({})
const decisions = ref<Record<string, MOVVODDecision>>({})
const fallback = ref('')
const page = ref(1)
const size = 100
const reviewTexts: Record<string, string> = {
  pass: '已验证播放', home: '首页异常', search: '搜索异常', details: '详情或选集异常', play: '播放异常', login: '需登录或配置',
}
let controller: AbortController | undefined
const lists = computed(() => [...new Map(rows.value.map(item => [item.list_id, item.list])).entries()])
const scoped = computed(() => rows.value.filter(item => !list.value || list.value === item.list_id))
const vodLabels = {
  pending: '待审核', approved: '已核准', csp: '依赖 CSP', script: '依赖脚本',
  search_off: '未明确开启搜索', dependency: '需要额外配置', ambiguous: '站点标识有歧义',
  endpoint: '接口不匹配', unverified: '需复核原始接口', unsupported: '待适配',
}
const type3Kinds: Record<MOVType3Input['kind'], string> = {
  class_only: '仅类名', script: '脚本入口', json_ref: 'JSON 引用', site_url: '站点首页',
  url: '扩展网址', cloud: '云盘配置', library: '媒体库配置', profile: '配置标识',
  text: '文本参数', parameters: '扩展参数', ambiguous: '标识歧义', unknown: '其他声明',
}
function matchesType3(item: Inspection, key: string) {
  const input = item.mov_vod?.type3
  if (!input) return false
  if (key === 'search') return input.searchable
  if (key === 'both') return input.searchable && input.changeable
  if (key === 'quick_off') return input.searchable && input.quick_search === false
  return input.kind === key
}
const type3Stats = computed(() => {
  const counts = new Map<string, number>()
  const add = (key: string) => counts.set(key, (counts.get(key) || 0) + 1)
  for (const { mov_vod } of scoped.value) {
    const input = mov_vod?.type3
    if (!input) continue
    add(input.kind)
    if (input.searchable) add('search')
    if (input.searchable && input.changeable) add('both')
    if (input.searchable && input.quick_search === false) add('quick_off')
  }
  return Object.entries({ search: '允许搜索', both: '允许搜索和换源', quick_off: '可搜，关闭快搜', ...type3Kinds })
    .filter(([key]) => counts.has(key))
    .map(([key, label]) => ({ key, label, count: counts.get(key) }))
})
const vodStats = computed(() => {
  const counts = new Map<string, number>()
  for (const { mov_vod } of scoped.value) {
    if (mov_vod) counts.set(mov_vod.status, (counts.get(mov_vod.status) || 0) + 1)
  }
  return Object.entries(vodLabels).filter(([key]) => counts.has(key))
    .map(([key, label]) => ({ key, label, count: counts.get(key) }))
})
const repeated = (item: Inspection) => item.result.status === 'failed' && (item.result.failures || 0) >= 2
const passed = (item: Inspection) => item.result.status === 'pass' || (reviews.value[item.id] ?? item.result.manual) === 'pass'
const isProblem = (item: Inspection) => ['failed', 'limited', 'uncertain'].includes(item.result.status)
const filtered = computed(() => scoped.value.filter(item => {
  if (![item.name, item.list, item.group, item.variant].join(' ').toLowerCase().includes(query.value.trim().toLowerCase())) return false
  if (status.value.startsWith('vod:')) return item.mov_vod?.status === status.value.slice(4)
  if (status.value.startsWith('type3:')) return matchesType3(item, status.value.slice(6))
  switch (status.value) {
    case 'excluded': return excluded.value.has(item.id)
    case 'repeat': return repeated(item)
    case 'pass': return passed(item)
    case 'issues': return isProblem(item)
    case 'manual': return !!(reviews.value[item.id] ?? item.result.manual)
    default: return !status.value || status.value === item.result.status
  }
}))
const selectable = computed(() => filtered.value.filter(item => item.checkable))
const pages = computed(() => Math.max(1, Math.ceil(filtered.value.length / size)))
const slice = computed(() => filtered.value.slice((page.value - 1) * size, page.value * size))
const failures = computed(() => filtered.value.filter(repeated))
watch([list, query, status], () => { page.value = 1 })
watch(list, () => {
  if (status.value.startsWith('vod:') && !vodStats.value.some(v => 'vod:' + v.key === status.value)) status.value = ''
  if (status.value.startsWith('type3:') && !type3Stats.value.some(v => 'type3:' + v.key === status.value)) status.value = ''
})
watch(pages, n => { page.value = Math.min(n, page.value) })

async function load() {
  loading.value = true
  error.value = ''
  try {
    rows.value = (await tvboxApi.inspect(props.source.id)).filter(item => item.kind === props.kind)
    excluded.value = new Set(rows.value.filter(item => !item.enabled).map(item => item.id))
    if (!sites) list.value = lists.value[0]?.[0] || ''
  } catch (err) { error.value = err instanceof Error ? err.message : '读取失败' }
  finally { loading.value = false }
}
function select(items: Inspection[], on: boolean) {
  for (const item of items) on ? excluded.value.delete(item.id) : excluded.value.add(item.id)
}
async function check(items: Inspection[]) {
  if (!items.length || busy.value) return
  const targets = items.map(item => item.id)
  const abort = new AbortController()
  controller = abort
  running.value = true
  progress.value = '正在检测 0 / ' + targets.length
  try {
    for (let i = 0; i < targets.length; i += 6) {
      const result = await tvboxApi.check(props.source.id, targets.slice(i, i + 6), abort.signal)
      for (const item of items.slice(i, i + 6)) item.result = result[item.id]
      progress.value = '正在检测 ' + Math.min(targets.length, i + 6) + ' / ' + targets.length
    }
    progress.value = '已检测 ' + targets.length + ' 项，分发范围未自动修改'
  } catch (err) {
    progress.value = abort.signal.aborted ? '已停止，保留已完成的批次' : '检测中断，已完成的批次仍保留'
    if (!abort.signal.aborted) reportError(err)
  } finally {
    running.value = false
    controller = undefined
  }
}
function close() {
  if (!props.locked) { controller?.abort(); emit('close') }
}
async function copySite(item: Inspection) {
  try {
    const base = (await tvboxApi.links())['config.json']
    if (!base) return pushToast('请先开启分发并保存站点', 'warn')
    const url = base + '&site=' + item.id
    if (await copyToClipboard(url)) pushToast('已复制该站专用配置，请在播放器验证', 'ok')
    else fallback.value = url
  } catch (err) { reportError(err) }
}
function decide(item: Inspection) {
  const review = item.mov_vod
  if (!props.movEnabled || !review?.review_id || review.adapter !== 'cms.vod.json.v1' || !review.host || busy.value) return
  if (decisions.value[item.id]) {
    delete decisions.value[item.id]
    return
  }
  const approved = review.status === 'pending'
  if (approved && !confirm('核准 MOV 点播？请先核实该站支持标准 JSON 搜索、详情及同源 HTTPS MP4 直连。'
    + '\n接口域名：' + review.host + '\n启用的站点会收到设备直发的搜索词。核准不代表已验证播放，保存站点后生效。')) return
  decisions.value[item.id] = { review_id: review.review_id, approved }
}
async function save() {
  // A review-only save must not undo another administrator's exclusions.
  const selectionChanged = sites && rows.value.some(item => excluded.value.has(item.id) !== !item.enabled)
  const contexts: Record<string, string> = {}
  if (sites) {
    for (const item of rows.value) {
      const stamp = item.mov_vod?.type3?.context_id
      if (stamp && reviews.value[item.id] !== undefined) contexts[item.id] = stamp
    }
  }
  const payload = sites ? {
    disabled_sites: selectionChanged ? [...excluded.value] : undefined,
    site_reviews: reviews.value,
    site_review_contexts: Object.keys(contexts).length ? contexts : undefined,
    mov_vod_reviews: props.movEnabled && Object.keys(decisions.value).length ? decisions.value : undefined,
  } : { disabled_lines: [...excluded.value] }
  if (await props.change('筛选已保存，请在客户端刷新订阅', revision => tvboxApi.save(props.source.id, payload, revision))) emit('close')
}
onMounted(load)
onBeforeUnmount(() => controller?.abort())
</script>

<template>
  <Teleport to="body">
    <div class="modal-backdrop" @click.self="close" @keydown.esc="close">
      <section class="modal-panel wide" role="dialog" aria-modal="true" :aria-label="sites ? '选择点播站点' : '直播检测与筛选'">
        <div class="modal-header">
          <div>
            <h2 class="card-title">{{ source.name }} · {{ sites ? '点播站点' : '直播检测与筛选' }}</h2>
            <p class="card-desc">{{ sites ? '勾选要保留的站点。Type 3 需在客户端测试，目录返回正常不等于资源可播放。' : '取消勾选仅排除这张列表中的该条线路，不影响其他来源的同名频道。' }}</p>
          </div>
          <button class="btn btn-icon btn-ghost" aria-label="关闭" @click="close"><X :size="16" /></button>
        </div>
        <div v-if="loading" class="empty-state">正在读取…</div>
        <div v-else-if="error" class="empty-state">{{ error }}<button class="btn" @click="load">重试</button></div>
        <div v-else class="modal-body">
          <div class="controls">
            <select v-if="lists.length > 1" v-model="list" class="select" aria-label="选择列表" :disabled="running">
              <option value="">全部列表</option>
              <option v-for="[id, name] in lists" :key="id" :value="id">{{ name }}</option>
            </select>
            <label class="search-box"><Search :size="14" /><input v-model="query" class="input" type="search" :placeholder="sites ? '搜索站点或仓库' : '搜索频道或分组'" :disabled="running" /></label>
            <select v-model="status" class="select" aria-label="检测状态" :disabled="running">
              <option value="">全部状态</option><option value="pass">检测通过</option>
              <option value="issues">需复测</option><option value="repeat">重复失败</option>
              <option value="limited">访问受限</option><option value="uncertain">结果不确定</option>
              <option value="client">需客户端验证</option><option value="pending">尚未检测</option>
              <option v-if="sites" value="manual">人工记录</option><option value="excluded">已排除</option>
              <optgroup v-if="sites && movEnabled && vodStats.length" label="MOV 点播">
                <option v-for="v in vodStats" :key="v.key" :value="'vod:' + v.key">{{ v.label }}（{{ v.count }}）</option>
              </optgroup>
              <optgroup v-if="sites && movEnabled && type3Stats.length" label="Type 3 声明（非实测）">
                <option v-for="v in type3Stats" :key="v.key" :value="'type3:' + v.key">{{ v.label }}（{{ v.count }}）</option>
              </optgroup>
            </select>
          </div>
          <div v-if="scoped.some(item => item.checkable)" class="checks">
            <p class="field-help">{{ sites ? '仅检查公开的 Type 0 / 1 目录，不加载插件。' : '点击检测时服务器只读取清单和少量媒体头，不转发视频。通过不保证能解码。' }}同一入口连续两次返回相同的 404、410 或 660 才归为重复失败。403、超时单独标注。</p>
            <div class="controls">
              <button v-if="running" class="btn btn-sm" @click="controller?.abort()">停止检测</button>
              <button v-else class="btn btn-sm" :disabled="busy || !selectable.length" @click="check(selectable)">检测当前 {{ selectable.length }} 项</button>
              <button class="btn btn-sm" :disabled="busy || !selectable.some(isProblem)" @click="check(selectable.filter(isProblem))">复测异常</button>
              <span aria-live="polite" class="field-help">{{ progress }}</span>
            </div>
          </div>
          <div class="controls">
            <span class="field-help">匹配 {{ filtered.length }} 项 · 通过 {{ filtered.filter(passed).length }} · 重复失败 {{ failures.length }}</span>
            <button class="btn btn-sm" :disabled="busy" @click="select(filtered, true)">全选当前</button>
            <button class="btn btn-sm" :disabled="busy" @click="select(filtered, false)">取消当前</button>
            <button v-if="failures.length" class="btn btn-sm" :disabled="busy" @click="select(failures, false)">排除重复失败</button>
          </div>
          <input v-if="fallback" class="input mono" :value="fallback" readonly aria-label="手动复制单站地址" @focus="($event.target as HTMLInputElement).select()" />
          <div v-if="!slice.length" class="empty-state">没有匹配项</div>
          <div v-for="item in slice" :key="item.id" class="choice" :class="{ 'site-choice': sites }">
            <label>
              <input type="checkbox" :checked="!excluded.has(item.id)" :disabled="busy" @change="select([item], excluded.has(item.id))" />
              <span>{{ item.name }}
                <small class="field-help">{{ item.list }} · {{ sites ? 'Type ' + item.type : item.group }}{{ item.variant ? ' · ' + item.variant : '' }}<template v-if="movEnabled && item.mov_vod"> · MOV {{ vodLabels[item.mov_vod.status] || '待适配' }}</template></small>
                <small v-if="movEnabled && item.mov_vod?.type3" class="field-help">
                  {{ type3Kinds[item.mov_vod.type3.kind] || '其他声明' }} · 声明：{{ item.mov_vod.type3.searchable ? (item.mov_vod.type3.changeable ? '允许搜索和换源' : '仅允许搜索') : '未允许搜索' }}
                  <template v-if="item.mov_vod.type3.searchable && item.mov_vod.type3.quick_search === false"> · 关闭快搜</template>
                </small>
              </span>
            </label>
            <div class="outcome" :class="{ good: passed(item), warn: isProblem(item) }">
              {{ reviews[item.id] !== undefined ? reviewTexts[reviews[item.id]] || '待重新验证' : item.result.detail }}
              <span v-if="repeated(item)"> · 连续 {{ item.result.failures }} 次</span>
              <small v-if="!['client','pending'].includes(item.result.status) && reviews[item.id] === undefined" class="field-help">{{ formatDateTime(item.result.at) }}</small>
            </div>
            <div class="controls actions">
              <button v-if="item.checkable" class="btn btn-sm" :disabled="busy" @click="check([item])">单测</button>
              <template v-if="sites">
                <select class="select" :aria-label="item.name + ' 实测结果'" :disabled="busy || item.mov_vod?.type3?.kind === 'ambiguous'" :value="reviews[item.id] ?? item.result.manual ?? ''" @change="reviews[item.id] = ($event.target as HTMLSelectElement).value">
                  <option value="">记录实测</option><option v-for="(label, key) in reviewTexts" :key="key" :value="key">{{ label }}</option>
                </select>
                <button v-if="published && item.enabled" class="btn btn-sm" @click="copySite(item)">复制单站</button>
              </template>
            </div>
            <div v-if="movEnabled && item.mov_vod?.review_id && item.mov_vod.adapter === 'cms.vod.json.v1'" class="controls vod-review">
              <span class="field-help">MOV 点播 · {{ item.mov_vod.host }} · HTTPS JSON</span>
              <button class="btn btn-sm" :disabled="busy" @click="decide(item)">
                {{ decisions[item.id] ? '放弃本次修改' : item.mov_vod.status === 'approved' ? '撤销核准' : '核准 MOV 点播' }}
              </button>
              <span v-if="decisions[item.id]" class="field-help" role="status">{{ decisions[item.id].approved ? '核准' : '撤销' }}待保存</span>
              <span v-if="!source.enabled || excluded.has(item.id)" class="field-help">停用中，核准不会启用站点</span>
            </div>
          </div>
        </div>
        <div class="modal-footer">
          <span class="field-help">已选 {{ rows.length - excluded.size }} / {{ rows.length }}</span>
          <template v-if="pages > 1">
            <button aria-label="上一页" class="btn btn-icon" :disabled="page === 1" @click="page--"><ChevronLeft :size="14" /></button>
            {{ page }} / {{ pages }}
            <button aria-label="下一页" class="btn btn-icon" :disabled="page === pages" @click="page++"><ChevronRight :size="14" /></button>
          </template>
          <button class="btn" :disabled="locked" @click="close">取消</button>
          <button class="btn btn-primary" :disabled="busy || loading || !!error" @click="save">{{ sites ? '保存站点' : '保存筛选' }}</button>
        </div>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.modal-body { gap: 10px; }
.modal-body > * { flex-shrink: 0; }
.controls { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; min-width: 0; }
.controls .select { max-width: 100%; width: min(186px, 100%); }
.search-box { flex: 1 1 180px; min-width: 0; }
.checks { background: var(--bg-inset); border-radius: var(--radius-sm); padding: 10px 12px; }
.checks .controls { margin-top: 8px; }
.choice { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) auto; gap: 10px; align-items: center; border-top: 1px solid var(--border-subtle); padding-top: 9px; font-size: 13px; overflow-wrap: anywhere; }
.choice label { display: flex; align-items: center; gap: 8px; }
.choice small { display: block; }
.choice input { accent-color: var(--accent); }
.vod-review { grid-column: 1 / -1; padding-left: 22px; }
.actions .select { width: min(128px, 100%); font-size: 12px; }
.outcome { font-size: 12px; color: var(--text-secondary); }
.outcome.warn { color: var(--status-warn); }
.outcome.good { color: var(--status-ok); }
.modal-footer .field-help { margin-right: auto; }
@media (max-width: 740px) {
  .choice { grid-template-columns: minmax(0, 1fr) auto; gap: 5px; }
  .site-choice { grid-template-columns: minmax(0, 1fr); }
  .actions { justify-content: flex-start; }
  .choice:not(.site-choice) .actions { grid-column: 2; grid-row: 1 / 3; }
  .outcome { padding-left: 22px; }
  .modal-header, .modal-footer, .modal-body { padding: 12px; }
  .modal-footer { font-size: 12px; }
}
</style>

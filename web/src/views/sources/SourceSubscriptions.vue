<script setup lang="ts">
import { ArrowDown, ArrowUp, ChevronRight, FileUp, ListVideo, Pencil, Plus, RefreshCw, Trash2, X } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import { tvboxApi, type ApplyChange, type LiveMenu, type Overview, type Source } from '../../api/tvbox'
import StatusBadge from '../../components/StatusBadge.vue'
import MOVBatchDialog from './MOVBatchDialog.vue'
import SourceInspection from './SourceInspection.vue'
import { navigateTo } from '../../router'
import { pushToast } from '../../stores/app'
import { formatDateTime } from '../../utils/format'

const props = defineProps<{ data: Overview; locked: boolean; change: ApplyChange }>()
const editor = ref<{ id: string; name: string; input: string }>()
const inspection = ref<{ item: Source; kind: 'line' | 'site' }>()
const working = ref('')
const batch = ref(false)
const types: Record<string, string> = { depot: '多仓', config: '单仓', txt: 'TXT 直播', m3u: 'M3U 直播', json: 'JSON 直播' }
const activeFeeds = computed(() => props.data.sources.filter(s => s.enabled))
const defaultID = computed(() => activeFeeds.value.find(s => s.sites.some(site => site.enabled))?.id)
function origin(url: string) {
  if (!url) return '本地导入'
  try { return new URL(url).host } catch { return '远程订阅' }
}
function open(item?: Source) {
  editor.value = { id: item?.id || '', name: item?.name || '', input: item?.url || '' }
}
async function fromFile(e: Event) {
  const field = e.target as HTMLInputElement
  const file = field.files?.[0]
  if (!file || !editor.value) return
  field.value = ''
  if (file.size > 1500 * 1024) return pushToast('文件超过 1.5 MiB，请改用订阅地址', 'warn')
  editor.value.input = await file.text()
  editor.value.name ||= file.name.replace(/\.[^.]+$/, '')
}
async function submit() {
  const record = editor.value
  if (!record || props.locked) return
  const input = record.input.trim()
  if (!record.id && !input) return pushToast('请输入订阅地址或内容', 'warn')
  const remote = /^https?:\/\/\S+$/i.test(input)
  const original = props.data.sources.find(item => item.id === record.id)
  const replacing = !!(original && input && input !== original.url)
  if (original && replacing) {
    const disabled = original.sites.filter(site => !site.enabled).length
    const message = '替换「' + original.name + '」的来源？原有的 ' + disabled + ' 个停用站点、' + original.excluded_lines
      + ' 条线路排除规则、首选列表、检测记录及 MOV 直播关联和点播核准将重置。新内容导入成功后暂停该订阅，请复核筛选再启用。'
    if (!confirm(message)) return
  }
  const payload = { name: record.name, url: remote ? input : '', content: remote ? '' : input, enabled: replacing ? false : undefined }
  const result = replacing ? '来源已替换，复核筛选后请重新启用' : record.id ? '订阅已保存' : '已识别并添加订阅'
  if (await props.change(result, revision => tvboxApi.save(record.id, payload, revision))) {
    editor.value = undefined
  }
}
async function preferLive(item: Source, menu: LiveMenu, event: Event) {
  const select = event.target as HTMLSelectElement
  const preferred_live = { feed_id: menu.feed_id, list_id: select.value }
  if (!await props.change('已调整直播顺序，请在客户端刷新订阅', () => tvboxApi.save(item.id, { preferred_live }))) {
    select.value = menu.selected
  }
}
function remove(item: Source) {
  if (confirm('从本服务移除「' + item.name + '」及其频道？上游订阅不会被删除。')) {
    void props.change('订阅已移除', revision => tvboxApi.remove(item.id, revision))
  }
}
async function refresh(item: Source) {
  working.value = item.id
  try { await props.change('已更新「' + item.name + '」', revision => tvboxApi.refresh(item.id, revision)) }
  finally { working.value = '' }
}
async function refreshAll() {
  for (const item of activeFeeds.value) await refresh(item)
}
</script>

<template>
  <section class="card">
    <div class="card-header">
      <div>
        <h2 class="card-title">我的订阅</h2>
        <p class="card-desc">已启用 {{ activeFeeds.length }} 份订阅 · {{ data.sites }} 个站点 · {{ data.lines }} 条直播线路</p>
      </div>
      <div class="page-actions">
        <button v-if="data.settings.enabled && data.mov && activeFeeds.length" class="btn" :disabled="locked" @click="batch = true">联动调整</button>
        <button v-if="activeFeeds.length > 1" class="btn" :disabled="locked" @click="refreshAll"><RefreshCw :size="14" />全部更新</button>
        <button class="btn btn-primary" :disabled="locked" @click="open()"><Plus :size="15" />添加订阅</button>
      </div>
    </div>

    <div v-if="!data.sources.length" class="empty-state">
      <ListVideo :size="32" />
      <strong>粘贴一个链接，自动识别影视源</strong>
      <span>支持 TVBox 单仓、多仓和 M3U、TXT、JSON 直播列表。</span>
    </div>
    <article v-for="(item, index) in data.sources" :key="item.id" class="source-item" :class="{ muted: !item.enabled }">
      <div class="source-head">
        <div class="title-row">
          <h3>{{ item.name }}</h3>
          <span class="chip">{{ types[item.kind] || item.kind }}{{ item.kind === 'depot' ? ' · ' + item.feeds : '' }}</span>
          <span v-if="defaultID === item.id" class="chip accent">默认点播</span>
          <StatusBadge :tone="!item.enabled ? 'neutral' : item.last_error ? 'warn' : 'ok'"
            :label="!item.enabled ? '未启用' : item.last_error ? '使用上次结果' : '已导入'" />
        </div>
        <button class="switch" :class="{ on: item.enabled }" role="switch" :aria-checked="item.enabled" :aria-label="'启用 ' + item.name"
          :disabled="locked" @click="change('已更新订阅状态', revision => tvboxApi.save(item.id, { enabled: !item.enabled }, revision))"></button>
      </div>
      <p class="field-help source-hint">{{ origin(item.url) }} · 更新于 {{ formatDateTime(item.updated_at) }}</p>
      <label v-for="menu in item.live_menus" :key="menu.feed_id" class="live-first">
        <span>首选直播列表{{ item.kind === 'depot' ? ' · ' + menu.feed : '' }}</span>
        <select class="select" :value="menu.selected" :disabled="locked" @change="preferLive(item, menu, $event)">
          <option value="">跟随上游顺序</option>
          <option v-for="list in menu.lists" :key="list.id" :value="list.id">{{ list.name }}</option>
        </select>
      </label>
      <p v-if="item.live_menus?.length" class="field-help">首选列表排在最前，保留其他线路。更改后请在客户端刷新订阅，已记住的直播源可手动切换。</p>
      <div class="source-bottom">
        <div class="stats">
          <button v-if="item.sites.length" class="btn btn-sm" @click="inspection = { item, kind: 'site' }">
            站点 {{ item.sites.filter(site => site.enabled).length }}/{{ item.sites.length }} <ChevronRight :size="13" />
          </button>
          <button v-if="item.lines" class="btn btn-sm" @click="inspection = { item, kind: 'line' }">
            直播检测与筛选 <ChevronRight :size="13" />
          </button>
          <span>{{ item.live_count }} 份直播列表</span><span>{{ item.lines }} 条原始线路</span>
          <span v-if="item.excluded_lines">已排除 {{ item.excluded_lines }} 条</span>
          <span v-if="item.skipped">跳过 {{ item.skipped }} 条无效记录</span>
        </div>
        <div class="page-actions">
          <template v-if="data.sources.length > 1">
            <button class="btn btn-icon btn-ghost" title="上移" aria-label="上移" :disabled="locked || index === 0"
              @click="change('排序已更新', () => tvboxApi.move(item.id, -1))"><ArrowUp :size="15" /></button>
            <button class="btn btn-icon btn-ghost" title="下移" aria-label="下移" :disabled="locked || index === data.sources.length - 1"
              @click="change('排序已更新', () => tvboxApi.move(item.id, 1))"><ArrowDown :size="15" /></button>
          </template>
          <button class="btn btn-sm" :disabled="locked" @click="refresh(item)">
            <RefreshCw :size="13" :class="{ spin: working === item.id }" />{{ working === item.id ? '更新中' : '更新' }}
          </button>
          <button class="btn btn-sm" :disabled="locked" @click="open(item)"><Pencil :size="13" />编辑</button>
          <button class="btn btn-icon btn-ghost" :disabled="locked" title="移除" :aria-label="'移除 ' + item.name" @click="remove(item)"><Trash2 :size="15" /></button>
        </div>
      </div>
      <p v-if="item.last_error" class="callout danger">{{ formatDateTime(item.checked_at) }} · {{ item.last_error }}。继续使用上次的订阅。</p>
      <p v-for="note in item.warnings" :key="note" class="field-help note">{{ note }}</p>
    </article>
    <div v-if="activeFeeds.length && data.settings.enabled" class="source-bottom foot">
      <span class="field-help">单仓默认分发首个可用点播仓，多仓按订阅顺序列出。各仓保留各自的扩展和规则。</span>
      <button class="btn btn-sm" @click="navigateTo('sources', 'clients')">获取订阅地址<ChevronRight :size="14" /></button>
    </div>
  </section>

  <MOVBatchDialog v-if="batch" :data="data" :locked="locked" :change="change" @close="batch = false" />
  <Teleport to="body">
    <div v-if="editor" class="modal-backdrop" @click.self="!locked && (editor = undefined)" @keydown.esc="!locked && (editor = undefined)">
      <form class="modal-panel narrow" role="dialog" aria-modal="true" aria-label="订阅信息" @submit.prevent="submit">
        <div class="modal-header">
          <h2 class="card-title">{{ editor.id ? '编辑订阅' : '添加订阅' }}</h2>
          <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭" :disabled="locked" @click="editor = undefined"><X :size="16" /></button>
        </div>
        <div class="modal-body">
          <label class="field">
            <span class="field-label">订阅名称（可选）</span>
            <input v-model.trim="editor.name" class="input" placeholder="留空时从地址或文件名识别" maxlength="52" :disabled="locked" />
          </label>
          <label class="field">
            <span class="field-label">订阅地址或内容</span>
            <textarea v-model="editor.input" rows="4" class="textarea" :disabled="locked" spellcheck="false" :required="!editor.id"
              :placeholder="editor.id ? '如需替换，可粘贴新链接或内容；留空保留原订阅' : '粘贴 HTTP(S) 地址，或直接粘贴 JSON、M3U、TXT 内容'"></textarea>
          </label>
          <p class="field-help">导航网页请先选择安卓分组中的具体接口。内容相同的镜像只需启用一份。</p>
          <div class="page-actions">
            <button type="button" class="btn btn-sm" :disabled="locked" @click="($refs.file as HTMLInputElement).click()"><FileUp :size="14" />导入文件</button>
            <input ref="file" type="file" hidden accept=".json,.m3u,.m3u8,.txt" @change="fromFile" />
            <small class="field-help">读取配置和直播列表，不执行插件。</small>
          </div>
          <p v-if="locked" class="field-help">正在识别订阅、提取频道和节目表，可能需要几十秒…</p>
        </div>
        <div class="modal-footer">
          <button type="button" class="btn" :disabled="locked" @click="editor = undefined">取消</button>
          <button type="submit" class="btn btn-primary" :disabled="locked">
            <RefreshCw v-if="locked" class="spin" :size="14" />{{ editor.id ? '保存订阅' : '识别并添加' }}
          </button>
        </div>
      </form>
    </div>

  </Teleport>
  <SourceInspection v-if="inspection" :source="inspection.item" :kind="inspection.kind"
    :published="data.settings.enabled && inspection.item.enabled" :mov-enabled="!!data.settings.mov?.enabled"
    :locked="locked" :change="change" @close="inspection = undefined" />
</template>

<style scoped>
.source-item { padding: 16px 0; border-top: 1px solid var(--border-subtle); }
.source-item:last-child { padding-bottom: 0; }
.source-head, .source-bottom, .stats, .title-row { display: flex; align-items: center; gap: 10px; min-width: 0; }
.source-head, .source-bottom { justify-content: space-between; }
.source-bottom, .stats, .title-row { flex-wrap: wrap; }
.source-bottom { margin-top: 12px; }
.title-row h3 { font-size: 15px; overflow-wrap: anywhere; }
.muted .title-row h3 { color: var(--text-muted); }
.stats { color: var(--text-secondary); font-size: 12px; }
.note { color: var(--status-warn); margin-top: 6px; }
.source-hint { margin-top: 4px; overflow-wrap: anywhere; }
.live-first { display: flex; gap: 8px 12px; flex-wrap: wrap; align-items: center; font-size: 13px; margin: 12px 0 4px; overflow-wrap: anywhere; }
.live-first .select { width: min(100%, 240px); }
.foot { margin-top: 0; padding-top: 14px; border-top: 1px solid var(--border-subtle); }
</style>

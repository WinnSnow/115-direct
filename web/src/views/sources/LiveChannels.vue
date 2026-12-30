<script setup lang="ts">
import { ChevronLeft, ChevronRight, Pencil, Search, X } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { tvboxApi, type ApplyChange, type Channel, type ChannelRule, type LineLinks, type Overview } from '../../api/tvbox'
import { pushToast, reportError } from '../../stores/app'
import { copyToClipboard, formatDateTime } from '../../utils/format'

const props = defineProps<{ data: Overview; locked: boolean; change: ApplyChange }>()
const group = ref('')
const query = ref('')
const page = ref(1)
const pageSize = 20
const editing = ref<{ item: Channel; draft: ChannelRule }>()
const testing = ref<{ name: string; links: LineLinks[]; fallback: string }>()
async function showLines(item: Channel) {
  try {
    testing.value = { name: item.name, links: await tvboxApi.lineLinks(item.id), fallback: '' }
  } catch (err) { reportError(err) }
}
async function copyLine(link: string) {
  if (await copyToClipboard(link)) pushToast('单线测试地址已复制', 'ok')
  else if (testing.value) testing.value.fallback = link
}
const groups = computed(() => [...new Set(props.data.channels.map(ch => ch.group))])
const visible = computed(() => props.data.channels.filter(ch => !ch.override.hidden))
const filtered = computed(() => props.data.channels.filter(ch =>
  (!group.value || group.value === ch.group) && [ch.name, ch.group, ch.tvg_id].join(' ').toLowerCase().includes(query.value.trim().toLowerCase())))
const pages = computed(() => Math.max(1, Math.ceil(filtered.value.length / pageSize)))
const slice = computed(() => filtered.value.slice((page.value - 1) * pageSize, page.value * pageSize))
const expired = computed(() => props.data.guide_until && Date.parse(props.data.guide_until) < Date.now())
watch([group, query], () => { page.value = 1 })
watch(groups, () => {
  if (!groups.value.includes(group.value)) group.value = ''
  page.value = Math.min(page.value, pages.value)
})

async function save() {
  const row = editing.value
  if (row && await props.change('直播频道已更新', revision => tvboxApi.editChannel(row.item.id, row.draft, revision))) editing.value = undefined
}
function toggle(item: Channel) {
  const hidden = !item.override.hidden
  void props.change(hidden ? '已从直播清单隐藏' : '已恢复直播频道',
    revision => tvboxApi.editChannel(item.id, { ...item.override, hidden }, revision))
}
</script>

<template>
  <section class="card">
    <div class="card-header">
      <div>
        <h2 class="card-title">直播频道</h2>
        <p class="card-desc">已选 {{ visible.length }} 个名称 · {{ data.lines }} 条线路 · Jellyfin 去重后 {{ data.jellyfin_channels }} 个条目</p>
      </div>
      <span v-if="data.programmes" class="chip" :class="{ expired }">
        节目表{{ expired ? '已过期' : '' }} · {{ data.guide_until ? formatDateTime(data.guide_until) + ' 截止' : data.programmes + ' 条' }}
      </span>
    </div>
    <p class="field-help">同名频道合并，保留不同线路。此处修改只影响生成的直播清单，不改写原仓。列表可解析不代表每条线路都能播放。</p>
    <div v-if="!data.channels.length" class="empty-state"><strong>还没有直播频道</strong>添加带直播的影视订阅，或直接导入 M3U、TXT、JSON 列表。</div>
    <template v-else>
      <div class="toolbar filters">
        <label class="search-box"><Search :size="15" /><input v-model="query" type="search" class="input" placeholder="搜索频道、分组或节目表 ID" /></label>
        <select v-model="group" class="select" aria-label="频道分组">
          <option value="">全部分组</option>
          <option v-for="name in groups" :key="name" :value="name">{{ name }}</option>
        </select>
      </div>
      <div v-if="!slice.length" class="empty-state">没有匹配的频道</div>
      <div v-for="item in slice" :key="item.id" class="channel" :class="{ hidden: item.override.hidden }">
        <div>
          <strong>{{ item.name }}</strong>
          <div class="field-help">{{ item.group }}<span v-if="item.tvg_id"> · {{ item.tvg_id }}</span></div>
        </div>
        <div class="chips">
          <button v-if="data.settings.enabled && !item.override.hidden" class="btn btn-sm" :aria-label="'测试 ' + item.name + ' 的线路'" @click="showLines(item)">{{ item.lines }} 条线路 · 测试</button>
          <span v-else class="chip">{{ item.lines }} 条线路</span>
          <span v-if="item.headers" class="chip">含请求头</span>
          <span v-if="!item.web" class="chip">非 HTTP</span>
        </div>
        <div class="page-actions">
          <button class="btn btn-icon btn-ghost" :aria-label="'编辑 ' + item.name" :disabled="locked" @click="editing = { item, draft: { ...item.override } }"><Pencil :size="14" /></button>
          <button class="switch" :class="{ on: !item.override.hidden }" role="switch" :aria-checked="!item.override.hidden"
            :aria-label="'分发 ' + item.name" :disabled="locked" @click="toggle(item)"></button>
        </div>
      </div>
      <div class="pagination">
        <span>共 {{ filtered.length }} 个条目</span>
        <div class="pagination-controls">
          <button class="btn btn-icon" aria-label="上一页" :disabled="page <= 1" @click="page--"><ChevronLeft :size="15" /></button>
          <span>{{ page }} / {{ pages }}</span>
          <button class="btn btn-icon" aria-label="下一页" :disabled="page >= pages" @click="page++"><ChevronRight :size="15" /></button>
        </div>
      </div>
    </template>
  </section>

  <Teleport to="body">
    <div v-if="testing" class="modal-backdrop" @click.self="testing = undefined" @keydown.esc="testing = undefined">
      <section class="modal-panel narrow" role="dialog" aria-modal="true" aria-label="单线测试">
        <div class="modal-header">
          <h2 class="card-title">单线测试 · {{ testing.name }}</h2>
          <button class="btn btn-icon btn-ghost" aria-label="关闭" @click="testing = undefined"><X :size="16" /></button>
        </div>
        <div class="modal-body">
          <p class="field-help">将单线配置粘贴到 TVBox 配置入口，保留默认点播，只显示所选直播线路。也可直接把 M3U 填到直播入口。播放由客户端直连，服务器不检测视频。</p>
          <div v-for="line in testing.links" :key="line.number" class="test-line">
            <strong>线路 {{ line.number }} · {{ line.provider }}</strong>
            <div class="page-actions">
              <button class="btn btn-sm" @click="copyLine(line.config)">复制单线配置</button>
              <button class="btn btn-sm" @click="copyLine(line.m3u)">复制 M3U</button>
            </div>
          </div>
          <input v-if="testing.fallback" class="input mono" readonly aria-label="手动复制单线地址" :value="testing.fallback" @focus="($event.target as HTMLInputElement).select()" />
          <p class="field-help">测试链接含只读令牌。上游地址变更或隐藏频道后需重新复制。</p>
        </div>
      </section>
    </div>
    <div v-if="editing" class="modal-backdrop" @click.self="editing = undefined" @keydown.esc="editing = undefined">
      <form class="modal-panel narrow" role="dialog" aria-modal="true" aria-label="编辑频道" @submit.prevent="save">
        <div class="modal-header">
          <h2 class="card-title">编辑频道 · {{ editing.item.name }}</h2>
          <button type="button" class="btn btn-icon btn-ghost" aria-label="关闭" @click="editing = undefined"><X :size="16" /></button>
        </div>
        <div class="modal-body">
          <label class="field"><span class="field-label">频道名称</span><input v-model.trim="editing.draft.name" class="input" :placeholder="editing.item.name" /></label>
          <label class="field"><span class="field-label">频道分组</span><input v-model.trim="editing.draft.group" class="input" :placeholder="editing.item.group" /></label>
          <label class="field"><span class="field-label">台标地址</span><input v-model.trim="editing.draft.logo" type="url" class="input" :placeholder="editing.item.logo || 'https://'" /></label>
          <label class="field"><span class="field-label">优先顺序</span><input v-model.number="editing.draft.order" type="number" min="0" max="99999" class="input" required /></label>
          <span class="field-help">留空恢复上游配置。排序 0 跟随源顺序，正数置顶，数字越小越靠前。</span>
        </div>
        <div class="modal-footer">
          <button type="button" class="btn" @click="editing = undefined">取消</button>
          <button type="submit" class="btn btn-primary" :disabled="locked">保存频道</button>
        </div>
      </form>
    </div>
  </Teleport>
</template>

<style scoped>
.test-line { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; padding: 10px 0; border-top: 1px solid var(--border-subtle); font-size: 13px; overflow-wrap: anywhere; }
.filters { margin: 14px 0; }
.filters .select { width: min(200px, 100%); }
.channel { display: grid; grid-template-columns: minmax(0, 1fr) auto auto; gap: 12px; align-items: center; padding: 10px 0; border-top: 1px solid var(--border-subtle); font-size: 13px; }
.channel > div:first-child { overflow-wrap: anywhere; }
.hidden strong { color: var(--text-muted); text-decoration: line-through; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.expired { color: var(--status-warn); white-space: normal; }
@media (max-width: 640px) {
  .filters .select, .search-box { flex-basis: 100%; min-width: 0; max-width: none; }
  .channel { grid-template-columns: minmax(0, 1fr) auto; gap: 5px; }
  .chips { grid-column: 1; }
  .channel .page-actions { grid-column: 2; grid-row: 1 / 3; }
}
</style>

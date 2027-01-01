<script setup lang="ts">
import { ArrowLeft, Check, ChevronRight, Cloud, File, Folder, HardDrive, RefreshCw, X } from 'lucide-vue-next'
import { computed, reactive, ref, toRef, watch } from 'vue'
import ListPager from './ListPager.vue'
import { useDirectoryPage } from '../utils/directory'
import { filesApi } from '../api/endpoints'
import { appStore, closeDirectoryPicker, reportError } from '../stores/app'

interface PickerEntry {
  name: string
  path: string
  directory: boolean
}

const state = reactive({
  loading: false,
  cid: '0',
  crumbs: [{ id: '0', name: '115 根目录' }] as Array<{ id: string; name: string }>,
  localPath: '',
  entries: [] as PickerEntry[],
})

const { page, size, filterText, filtered, rows, change, reset } = useDirectoryPage(toRef(state, 'entries'))
const list = ref<HTMLElement | null>(null)
watch([page, filterText], () => list.value?.scrollTo(0, 0))
watch([() => state.cid, () => state.localPath], reset)
let loadID = 0
const picker = computed(() => appStore.directoryPicker)
const folderCount = computed(() => state.entries.filter(e => e.directory).length)
const canGoUp = computed(() => (picker.value.source === 'pan' ? state.crumbs.length > 1 : Boolean(state.localPath)))
const currentDisplay = computed(() => {
  if (picker.value.source === 'pan') {
    return `${state.crumbs.map(c => c.name).join(' / ')}（CID: ${state.cid}）`
  }
  const root = picker.value.rootLabel || (picker.value.localScope === 'pending' ? '待整理根目录' : 'STRM 根目录')
  return state.localPath ? `${root}/${state.localPath}` : root
})

async function load() {
  const id = ++loadID
  state.loading = true
  try {
    if (picker.value.source === 'pan') {
      const res = await filesApi.browse115(state.cid)
      if (id !== loadID) return
      state.entries = (res.entries || []).map(item => ({ name: item.name, path: item.id, directory: item.directory }))
    } else {
      const res = await filesApi.browseSTRM(picker.value.localScope, state.localPath)
      if (id !== loadID) return
      state.localPath = res.path || ''
      state.entries = (res.entries || []).map(item => ({ name: item.name, path: item.path, directory: item.directory }))
    }
  } catch (err) {
    if (id !== loadID) return
    state.entries = []
    reportError(err, '读取目录失败')
  } finally {
    if (id === loadID) state.loading = false
  }
}

watch(
  () => picker.value.open,
  open => {
    loadID++
    if (!open) return
    reset()
    state.cid = '0'
    state.crumbs = [{ id: '0', name: '115 根目录' }]
    state.localPath = ''
    state.entries = []
    void load()
  },
)

function enter(entry: PickerEntry) {
  if (!entry.directory) return
  if (picker.value.source === 'pan') {
    state.cid = entry.path
    state.crumbs.push({ id: entry.path, name: entry.name })
  } else {
    state.localPath = entry.path
  }
  void load()
}

function goUp() {
  if (!canGoUp.value) return
  if (picker.value.source === 'pan') {
    state.crumbs.pop()
    state.cid = state.crumbs[state.crumbs.length - 1]?.id || '0'
  } else {
    const parts = state.localPath.split('/').filter(Boolean)
    parts.pop()
    state.localPath = parts.join('/')
  }
  void load()
}

function confirmSelection() {
  const cb = picker.value.onSelect
  if (!cb) return
  if (picker.value.source === 'pan') {
    cb(state.cid)
  } else {
    const root = picker.value.rootLabel.replace(/\/+$/, '')
    const rel = state.localPath.replace(/^\/+/, '')
    cb(rel && root ? `${root}/${rel}` : rel || root)
  }
  closeDirectoryPicker()
}
</script>

<template>
  <div v-if="picker.open" class="modal-backdrop" @click.self="closeDirectoryPicker">
    <div class="modal-panel" role="dialog" aria-modal="true" :aria-label="picker.title">
      <div class="modal-header">
        <div>
          <span class="page-kicker">{{ picker.source === 'pan' ? '115 DIRECTORY PICKER' : 'LOCAL DIRECTORY PICKER' }}</span>
          <h2 class="card-title">{{ picker.title }}</h2>
        </div>
        <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭目录选择器" @click="closeDirectoryPicker">
          <X :size="16" />
        </button>
      </div>
      <div class="modal-body">
        <div class="callout">
          <Cloud v-if="picker.source === 'pan'" :size="16" />
          <HardDrive v-else :size="16" />
          <span class="mono" style="overflow-wrap: anywhere">{{ currentDisplay }}</span>
        </div>
        <div class="toolbar">
          <button type="button" class="btn btn-sm" :disabled="!canGoUp || state.loading" @click="goUp">
            <ArrowLeft :size="14" /> 返回上一级
          </button>
          <span class="field-help">{{ state.loading ? '读取中…' : `共 ${folderCount} 个子目录` }}</span>
          <button type="button" class="btn btn-sm" :disabled="state.loading" @click="load">
            <RefreshCw :size="14" :class="{ spin: state.loading }" /> 刷新
          </button>
        </div>
        <input v-model="filterText" class="input" placeholder="筛选当前目录…" aria-label="筛选可选目录" />
        <div ref="list" class="picker-list">
          <button
            v-for="item in rows"
            :key="item.path || item.name"
            type="button"
            class="picker-row"
            :class="{ disabled: !item.directory }"
            :disabled="!item.directory || state.loading"
            @click="enter(item)"
          >
            <span class="picker-name">
              <Folder v-if="item.directory" :size="16" />
              <File v-else :size="16" />
              <span>{{ item.name }}</span>
            </span>
            <span class="picker-meta">{{ item.directory ? '进入目录' : '文件' }}</span>
            <ChevronRight v-if="item.directory" :size="14" />
          </button>
          <div v-if="!rows.length && !state.loading" class="empty-state">
            <strong>{{ filterText.trim() ? '没有匹配项' : '当前目录为空' }}</strong>
            <span>仍可直接点击下方按钮选择此目录。</span>
          </div>
        </div>
        <ListPager :page="page" :size="size" :total="filtered.length" :disabled="state.loading" @change="change" />
      </div>
      <div class="modal-footer">
        <button type="button" class="btn" @click="closeDirectoryPicker">取消</button>
        <button type="button" class="btn btn-primary" :disabled="state.loading" @click="confirmSelection">
          <Check :size="15" /> 选择当前目录
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.picker-list {
  max-height: 360px;
  overflow-y: auto;
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: var(--bg-inset);
}

.picker-row {
  width: 100%;
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto 16px;
  align-items: center;
  gap: 10px;
  padding: 11px 14px;
  border: 0;
  border-bottom: 1px solid var(--border-subtle);
  background: transparent;
  color: var(--text-primary);
  text-align: left;
}

.picker-row:last-child {
  border-bottom: 0;
}

.picker-row:hover:not(:disabled) {
  background: var(--bg-elevated);
  color: var(--accent);
}

.picker-row.disabled {
  color: var(--text-muted);
}

.picker-name {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.picker-name span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.picker-meta {
  font-size: 12px;
  color: var(--text-muted);
}
</style>

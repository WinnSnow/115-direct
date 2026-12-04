<script setup lang="ts">
import { Pause, Play, RefreshCw, Terminal, X } from 'lucide-vue-next'
import { onBeforeUnmount, ref, watch } from 'vue'
import { observabilityApi } from '../api/endpoints'
import type { AuditLog } from '../api/types'
import { appStore } from '../stores/app'
import { formatDateTime } from '../utils/format'
import StatusBadge from './StatusBadge.vue'

const category = ref('')
const level = ref('')
const paused = ref(false)
const loading = ref(false)
const items = ref<AuditLog[]>([])
let timer = 0

async function load() {
  if (!appStore.session.authenticated) return
  loading.value = true
  try {
    const res = await observabilityApi.logs({
      category: category.value || undefined,
      level: level.value || undefined,
      limit: 60,
      offset: 0,
    })
    items.value = res.items || []
  } catch {
    // ignore transient poll errors
  } finally {
    loading.value = false
  }
}

function startPolling() {
  window.clearInterval(timer)
  timer = window.setInterval(() => {
    if (appStore.liveLogOpen && !paused.value && !document.hidden) {
      void load()
    }
  }, 3000)
}

watch(
  () => appStore.liveLogOpen,
  open => {
    if (open) {
      void load()
      startPolling()
    } else {
      window.clearInterval(timer)
    }
  },
)

watch([category, level], () => {
  if (appStore.liveLogOpen) void load()
})

onBeforeUnmount(() => window.clearInterval(timer))
</script>

<template>
  <div v-if="appStore.liveLogOpen" class="drawer-backdrop" @click.self="appStore.liveLogOpen = false">
    <aside class="drawer-panel" role="dialog" aria-modal="true" aria-label="实时日志窗口">
      <div class="modal-header">
        <div>
          <span class="page-kicker">LIVE STREAM</span>
          <h2 class="card-title" style="display: flex; align-items: center; gap: 8px">
            <Terminal :size="16" /> 实时运行日志
          </h2>
        </div>
        <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭实时日志窗口" @click="appStore.liveLogOpen = false">
          <X :size="16" />
        </button>
      </div>
      <div class="live-toolbar">
        <select v-model="category" class="select" aria-label="窗口日志分类">
          <option value="">全部分类</option>
          <option value="transfer">转存 transfer</option>
          <option value="receive">接收 receive</option>
          <option value="organize">整理 organize</option>
          <option value="recognition">识别 recognition</option>
          <option value="sync">同步 sync</option>
          <option value="upload">上传 upload</option>
          <option value="file">文件 file</option>
          <option value="jellyfin">Jellyfin</option>
          <option value="wecom">企业微信</option>
          <option value="cms">CMS 兼容</option>
          <option value="auth">鉴权 auth</option>
          <option value="settings">设置 settings</option>
          <option value="runtime">运行时 runtime</option>
        </select>
        <select v-model="level" class="select" aria-label="窗口日志级别">
          <option value="">全部级别</option>
          <option value="error">Error</option>
          <option value="warning">Warning</option>
          <option value="info">Info</option>
          <option value="debug">Debug</option>
        </select>
        <button
          type="button"
          class="btn btn-sm"
          :aria-label="paused ? '恢复日志更新' : '暂停日志更新'"
          @click="paused = !paused"
        >
          <Play v-if="paused" :size="13" />
          <Pause v-else :size="13" />
          {{ paused ? '已暂停' : '暂停' }}
        </button>
        <button type="button" class="btn btn-sm" :disabled="loading" @click="load">
          <RefreshCw :size="13" :class="{ spin: loading }" />
        </button>
      </div>
      <div class="live-stream">
        <div v-for="log in items" :key="log.id" class="live-row">
          <div class="live-meta">
            <StatusBadge :status="log.level || 'info'" :label="(log.level || 'info').toUpperCase()" />
            <span class="chip">{{ log.category }}</span>
            <time class="mono num">{{ formatDateTime(log.created_at) }}</time>
          </div>
          <p class="live-msg">{{ log.message }}</p>
        </div>
        <div v-if="!items.length" class="empty-state">
          <strong>暂无匹配的日志</strong>
        </div>
      </div>
    </aside>
  </div>
</template>

<style scoped>
.live-toolbar {
  display: grid;
  grid-template-columns: 1fr 120px auto auto;
  gap: 8px;
  padding: 12px 16px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-inset);
}

.live-stream {
  flex: 1;
  overflow-y: auto;
  padding: 12px 16px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.live-row {
  padding: 10px 12px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.live-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.live-meta time {
  margin-left: auto;
  font-size: 11px;
  color: var(--text-muted);
}

.live-msg {
  font-size: 13px;
  line-height: 1.5;
  color: var(--text-primary);
  overflow-wrap: anywhere;
}

@media (max-width: 600px) {
  .live-toolbar {
    grid-template-columns: 1fr 1fr;
  }
}
</style>

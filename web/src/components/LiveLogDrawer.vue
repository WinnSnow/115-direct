<script setup lang="ts">
import { Code2, Pause, Play, RefreshCw, Terminal, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { observabilityApi } from '../api/endpoints'
import type { AuditLog } from '../api/types'
import { appStore } from '../stores/app'
import { formatDateTime } from '../utils/format'
import { formatLogMessage, logCategoryLabel, logLevelLabel } from '../utils/logFormat'
import StatusBadge from './StatusBadge.vue'

const category = ref('')
const level = ref('')
const hideNoise = ref(true)
const paused = ref(false)
const loading = ref(false)
const items = ref<AuditLog[]>([])
const showRawMap = reactive<Record<number, boolean>>({})
let timer = 0

const formattedItems = computed(() =>
  items.value.map(log => ({
    log,
    view: formatLogMessage(log),
  })),
)

function toggleRaw(id: number) {
  showRawMap[id] = !showRawMap[id]
}

async function load() {
  if (!appStore.session.authenticated) return
  loading.value = true
  try {
    const res = await observabilityApi.logs({
      category: category.value || undefined,
      level: level.value || undefined,
      hide_noise: hideNoise.value && category.value !== 'runtime',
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

watch([category, level, hideNoise], () => {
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
          <option value="transfer">转存</option>
          <option value="receive">接收</option>
          <option value="organize">整理</option>
          <option value="library">归档</option>
          <option value="recognition">识别</option>
          <option value="scrape">刮削</option>
          <option value="playback">播放</option>
          <option value="sync">同步</option>
          <option value="upload">上传</option>
          <option value="file">文件</option>
          <option value="jellyfin">Jellyfin</option>
          <option value="wecom">企业微信</option>
          <option value="subscription">追更订阅</option>
          <option value="scheduler">定时调度</option>
          <option value="cms">CMS 兼容</option>
          <option value="auth">登录鉴权</option>
          <option value="settings">系统设置</option>
          <option value="runtime">底层系统</option>
        </select>
        <select v-model="level" class="select" aria-label="窗口日志级别">
          <option value="">全部级别</option>
          <option value="error">错误</option>
          <option value="warning">警告</option>
          <option value="info">正常</option>
          <option value="debug">调试</option>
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
        <label class="live-noise-toggle">
          <input v-model="hideNoise" type="checkbox" :disabled="category === 'runtime'" />
          <span>隐藏底层网关心跳请求（仅看关键业务与报错）</span>
        </label>
      </div>
      <div class="live-stream">
        <div v-for="{ log, view } in formattedItems" :key="log.id" class="live-row">
          <div class="live-meta">
            <StatusBadge :status="log.level || 'info'" :label="logLevelLabel(log.level)" />
            <span class="chip">{{ logCategoryLabel(log.category) }}</span>
            <button
              v-if="view.translated"
              type="button"
              class="raw-toggle-btn"
              :title="showRawMap[log.id] ? '收起原始技术日志' : '查看原始技术日志'"
              @click="toggleRaw(log.id)"
            >
              <Code2 :size="11" /> {{ showRawMap[log.id] ? '收起原文' : '原文' }}
            </button>
            <time class="mono num">{{ formatDateTime(log.created_at) }}</time>
          </div>
          <p class="live-msg">{{ view.summary }}</p>
          <p v-if="view.detail" class="live-detail">{{ view.detail }}</p>
          <pre v-if="showRawMap[log.id]" class="live-raw mono">{{ view.raw }}</pre>
        </div>
        <div v-if="!formattedItems.length" class="empty-state">
          <strong>暂无匹配的日志</strong>
        </div>
      </div>
    </aside>
  </div>
</template>

<style scoped>
.live-toolbar {
  display: grid;
  grid-template-columns: 1fr 110px auto auto;
  gap: 8px;
  padding: 12px 16px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-inset);
}

.live-noise-toggle {
  grid-column: 1 / -1;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--text-secondary);
  cursor: pointer;
  user-select: none;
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
  gap: 5px;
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

.raw-toggle-btn {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 1px 6px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: transparent;
  color: var(--text-muted);
  font-size: 11px;
  cursor: pointer;
}

.raw-toggle-btn:hover {
  color: var(--text-primary);
  border-color: var(--border-strong);
}

.live-msg {
  font-size: 13px;
  line-height: 1.5;
  color: var(--text-primary);
  overflow-wrap: anywhere;
}

.live-detail {
  font-size: 11.5px;
  color: var(--text-muted);
  overflow-wrap: anywhere;
}

.live-raw {
  margin: 2px 0 0;
  padding: 8px 10px;
  border-radius: 6px;
  background: var(--bg-surface);
  border: 1px dashed var(--border-subtle);
  font-size: 11px;
  line-height: 1.45;
  color: var(--text-secondary);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

@media (max-width: 600px) {
  .live-toolbar {
    grid-template-columns: 1fr 1fr;
  }
}
</style>

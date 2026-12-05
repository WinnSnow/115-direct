<script setup lang="ts">
import {
  Activity,
  Download,
  FileText,
  Radio,
  RefreshCw,
  Search,
  Stethoscope,
  Terminal,
} from 'lucide-vue-next'
import { computed, onMounted, ref, watch } from 'vue'
import { observabilityApi, playbackApi } from '../api/endpoints'
import type { AuditLog, PlaybackEvent } from '../api/types'
import StatusBadge from '../components/StatusBadge.vue'
import { navigateTo, route, type ObservabilityTab } from '../router'
import { appStore, reportError } from '../stores/app'
import { formatDateTime } from '../utils/format'
import { formatClientLabel, formatPlaybackDetail, playbackEventMeta } from '../utils/playback'
import FilesView from './FilesView.vue'
import LibraryHealthTab from './observability/LibraryHealthTab.vue'

const activeTab = computed<ObservabilityTab>(() => {
  if (route.sub === 'health' || route.sub === 'playback' || route.sub === 'logs') return route.sub
  return 'diagnose'
})

// Tab 2: Playback Events
const events = ref<PlaybackEvent[]>([])
const eventMediaId = ref('')
const eventsLoading = ref(false)
const hideProgressEvents = ref(true)
const visibleEvents = computed(() =>
  hideProgressEvents.value ? events.value.filter(ev => ev.mode !== 'client_progress') : events.value,
)

// Tab 3: Logs
const logQuery = ref(route.query.q || '')
const logLevel = ref('')
const logCategory = ref(route.query.category || '')
const logPage = ref(1)
const logPageSize = 50
const logs = ref<AuditLog[]>([])
const logsTotal = ref(0)
const logsLoading = ref(false)
const logTotalPages = computed(() => Math.max(1, Math.ceil(logsTotal.value / logPageSize)))

function switchTab(tab: ObservabilityTab) {
  navigateTo('observability', tab)
}

async function loadEvents() {
  eventsLoading.value = true
  try {
    const res = await playbackApi.events(eventMediaId.value.trim())
    events.value = res.items || []
  } catch (err) {
    reportError(err, '读取播放事件失败')
  } finally {
    eventsLoading.value = false
  }
}

async function loadLogs() {
  logsLoading.value = true
  try {
    const res = await observabilityApi.logs({
      q: logQuery.value.trim() || undefined,
      level: logLevel.value || undefined,
      category: logCategory.value || undefined,
      limit: logPageSize,
      offset: (logPage.value - 1) * logPageSize,
    })
    logs.value = res.items || []
    logsTotal.value = res.total || 0
  } catch (err) {
    reportError(err, '读取运行日志失败')
  } finally {
    logsLoading.value = false
  }
}

function exportLogsCSV() {
  const url = observabilityApi.logsExportURL({
    q: logQuery.value.trim() || undefined,
    level: logLevel.value || undefined,
    category: logCategory.value || undefined,
  })
  window.open(url, '_blank', 'noopener')
}

function loadActive() {
  if (activeTab.value === 'playback') void loadEvents()
  else if (activeTab.value === 'logs') void loadLogs()
}

watch(
  () => route.query.q,
  q => {
    if (q !== undefined && q !== logQuery.value) {
      logQuery.value = q
      logPage.value = 1
      if (activeTab.value === 'logs') void loadLogs()
    }
  },
)

watch(activeTab, loadActive)
onMounted(loadActive)
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div class="page-header-copy">
        <span class="page-kicker">DIAGNOSTICS &amp; OBSERVABILITY</span>
        <h1 class="page-title">诊断与观测</h1>
        <p class="page-subtitle">一站式全链路体检与单文件 302 播放诊断、实时播放事件流与审计日志检索导出。</p>
      </div>
      <div class="tab-bar" role="tablist">
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'diagnose' }" @click="switchTab('diagnose')">
          <Activity :size="14" /> 链路诊断
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'health' }" @click="switchTab('health')">
          <Stethoscope :size="14" /> 媒体库体检
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'playback' }" @click="switchTab('playback')">
          <Radio :size="14" /> 播放事件
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'logs' }" @click="switchTab('logs')">
          <FileText :size="14" /> 运行日志
        </button>
      </div>
    </div>

    <!-- Tab 1: Full-Width Diagnostics Center -->
    <FilesView v-if="activeTab === 'diagnose'" mode="diagnose" />

    <!-- Tab 2: Media Library Health Audit -->
    <LibraryHealthTab v-else-if="activeTab === 'health'" />

    <!-- Tab 3: Playback Events -->
    <template v-else-if="activeTab === 'playback'">
      <section class="card card-compact">
        <div class="toolbar">
          <div class="input-group" style="max-width: 420px; width: 100%">
            <input v-model="eventMediaId" class="input mono" placeholder="按 media_id 精确过滤（留空查看全部最近 200 条）" @keyup.enter="loadEvents" />
            <button type="button" class="btn btn-primary btn-sm" :disabled="eventsLoading" @click="loadEvents">
              <Search :size="13" /> 筛选
            </button>
          </div>
          <div class="page-actions">
            <label style="display: inline-flex; align-items: center; gap: 6px; font-size: 12.5px; cursor: pointer">
              <input v-model="hideProgressEvents" type="checkbox" />
              仅看关键节点（隐藏进度心跳）
            </label>
            <button type="button" class="btn btn-sm" :disabled="eventsLoading" @click="loadEvents">
              <RefreshCw :size="13" :class="{ spin: eventsLoading }" /> 刷新
            </button>
          </div>
        </div>
      </section>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>时间（最新在上）</th>
              <th>影片 / 媒体 ID</th>
              <th>客户端</th>
              <th>事件类型</th>
              <th>CDN 节点 / 播放详情</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(ev, idx) in visibleEvents" :key="idx">
              <td class="mono num">{{ formatDateTime(ev.time || ev.created_at || ev.timestamp) }}</td>
              <td>
                <div style="display: flex; flex-direction: column; gap: 2px">
                  <strong style="font-size: 12.5px">{{ ev.media_name || ev.media_id || '-' }}</strong>
                  <button
                    v-if="ev.media_id"
                    type="button"
                    class="btn btn-ghost btn-sm mono"
                    style="padding: 0; height: auto; justify-content: flex-start; font-size: 11px; color: var(--text-muted)"
                    @click="eventMediaId = ev.media_id; loadEvents()"
                  >
                    {{ ev.media_id }}
                  </button>
                </div>
              </td>
              <td><span class="chip">{{ formatClientLabel(ev.client) }}</span></td>
              <td>
                <StatusBadge :status="playbackEventMeta(ev).status" :label="playbackEventMeta(ev).label" />
              </td>
              <td style="overflow-wrap: anywhere; font-size: 12px" class="mono">
                <span v-if="ev.error" style="color: var(--status-danger)">{{ ev.error }}</span>
                <span v-else>{{ formatPlaybackDetail(ev) }}</span>
              </td>
            </tr>
          </tbody>
        </table>
        <div v-if="!visibleEvents.length && !eventsLoading" class="empty-state">
          <Activity :size="22" />
          <strong>暂无播放网关事件</strong>
          <span>当 FramePort / Infuse / Jellyfin 通过 9096 播放网关点播 115 媒体时，此处会实时记录 302 放行与开播状态。</span>
        </div>
      </div>
    </template>

    <!-- Tab 3: Logs -->
    <template v-else>
      <section class="card card-compact">
        <div class="log-filter-grid">
          <label class="search-box" style="max-width: none">
            <Search :size="14" />
            <input v-model="logQuery" class="input" placeholder="全文检索日志消息…" @keyup.enter="logPage = 1; loadLogs()" />
          </label>
          <select v-model="logLevel" class="select" @change="logPage = 1; loadLogs()">
            <option value="">全部级别</option>
            <option value="error">Error</option>
            <option value="warning">Warning</option>
            <option value="info">Info</option>
            <option value="debug">Debug</option>
          </select>
          <select v-model="logCategory" class="select" @change="logPage = 1; loadLogs()">
            <option value="">全部分类</option>
            <option value="transfer">transfer</option>
            <option value="subscription">subscription</option>
            <option value="scheduler">scheduler</option>
            <option value="receive">receive</option>
            <option value="organize">organize</option>
            <option value="recognition">recognition</option>
            <option value="playback">playback</option>
            <option value="sync">sync</option>
            <option value="upload">upload</option>
            <option value="file">file</option>
            <option value="jellyfin">jellyfin</option>
            <option value="wecom">wecom</option>
            <option value="cms">cms</option>
            <option value="auth">auth</option>
            <option value="settings">settings</option>
            <option value="runtime">runtime</option>
          </select>
          <div class="page-actions">
            <button type="button" class="btn btn-primary btn-sm" :disabled="logsLoading" @click="logPage = 1; loadLogs()">
              <Search :size="13" /> 查询
            </button>
            <button type="button" class="btn btn-sm" @click="exportLogsCSV">
              <Download :size="13" /> 导出 CSV
            </button>
            <button type="button" class="btn btn-sm" @click="appStore.liveLogOpen = true">
              <Terminal :size="13" /> 实时窗
            </button>
          </div>
        </div>
      </section>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th style="width: 155px">时间</th>
              <th style="width: 82px">级别</th>
              <th style="width: 110px">分类</th>
              <th>消息内容</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in logs" :key="item.id">
              <td class="mono num">{{ formatDateTime(item.created_at) }}</td>
              <td><StatusBadge :status="item.level || 'info'" :label="(item.level || 'info').toUpperCase()" /></td>
              <td><span class="chip">{{ item.category }}</span></td>
              <td style="overflow-wrap: anywhere">{{ item.message }}</td>
            </tr>
          </tbody>
        </table>
        <div v-if="!logs.length && !logsLoading" class="empty-state"><strong>暂无符合条件的日志</strong></div>
      </div>

      <div v-if="logsTotal > logPageSize" class="pagination">
        <span class="num">共 {{ logsTotal }} 条 · 第 {{ logPage }} / {{ logTotalPages }} 页</span>
        <div class="pagination-controls">
          <button type="button" class="btn btn-sm" :disabled="logPage <= 1" @click="logPage--; loadLogs()">上一页</button>
          <button type="button" class="btn btn-sm" :disabled="logPage >= logTotalPages" @click="logPage++; loadLogs()">下一页</button>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.log-filter-grid {
  display: grid;
  grid-template-columns: minmax(220px, 1.5fr) 130px 150px auto;
  gap: 10px;
  align-items: center;
}

@media (max-width: 960px) {
  .log-filter-grid {
    grid-template-columns: 1fr 1fr;
  }
  .log-filter-grid > :first-child,
  .log-filter-grid > :last-child {
    grid-column: 1 / -1;
  }
}
</style>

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
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { observabilityApi, playbackApi } from '../api/endpoints'
import type { AuditLog, PlaybackEvent, PlaybackStatsReport } from '../api/types'
import StatusBadge from '../components/StatusBadge.vue'
import { navigateTo, route, type ObservabilityTab } from '../router'
import { appStore, reportError } from '../stores/app'
import { formatDateTime } from '../utils/format'
import { formatLogMessage, logCategoryLabel, logLevelLabel } from '../utils/logFormat'
import { formatClientLabel, formatPlaybackDetail, playbackEventMeta } from '../utils/playback'
import FilesView from './FilesView.vue'
import LibraryHealthTab from './observability/LibraryHealthTab.vue'

const activeTab = computed<ObservabilityTab>(() => {
  if (route.sub === 'health' || route.sub === 'playback' || route.sub === 'logs') return route.sub
  return 'diagnose'
})

// Tab 3: Playback Events & Persistent Stats
const events = ref<PlaybackEvent[]>([])
const eventMediaId = ref('')
const eventsLoading = ref(false)
const hideProgressEvents = ref(true)
const playbackView = ref<'stats' | 'live'>('stats')
const statsDays = ref<7 | 30>(7)
const statsReport = ref<PlaybackStatsReport | null>(null)
const statsLoading = ref(false)
const visibleEvents = computed(() =>
  hideProgressEvents.value ? events.value.filter(ev => ev.mode !== 'client_progress') : events.value,
)

async function loadStats() {
  statsLoading.value = true
  try {
    statsReport.value = await playbackApi.stats(statsDays.value)
  } catch (err) {
    reportError(err, '读取持久化播放统计失败')
  } finally {
    statsLoading.value = false
  }
}

// Tab 3: Logs
const logQuery = ref(route.query.q || '')
const logLevel = ref('')
const logCategory = ref(route.query.category || '')
const logHideNoise = ref(true)
const logShowRaw = reactive<Record<number, boolean>>({})
const logPage = ref(1)
const logPageSize = 50
const logs = ref<AuditLog[]>([])
const logsTotal = ref(0)
const logsLoading = ref(false)
const logTotalPages = computed(() => Math.max(1, Math.ceil(logsTotal.value / logPageSize)))
const formattedLogs = computed(() => logs.value.map(item => ({ item, view: formatLogMessage(item) })))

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
      hide_noise: logHideNoise.value && logCategory.value !== 'runtime',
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
    hide_noise: logHideNoise.value && logCategory.value !== 'runtime',
  })
  window.open(url, '_blank', 'noopener')
}

function loadActive() {
  if (activeTab.value === 'playback') {
    void loadStats()
    void loadEvents()
  } else if (activeTab.value === 'logs') {
    void loadLogs()
  }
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
    <section class="module-hero tone-emerald">
      <div class="module-hero-row">
        <div class="module-hero-brand">
          <span class="module-emblem emerald" aria-hidden="true"><Activity :size="18" /></span>
          <div class="module-hero-copy">
            <h1 class="module-hero-title">诊断与观测</h1>
            <p class="module-hero-sub">全链路体检与单文件 302 播放诊断、实时播放事件分析与人类可读运行日志检索导出。</p>
          </div>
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
    </section>

    <!-- Tab 1: Full-Width Diagnostics Center -->
    <FilesView v-if="activeTab === 'diagnose'" mode="diagnose" />

    <!-- Tab 2: Media Library Health Audit -->
    <LibraryHealthTab v-else-if="activeTab === 'health'" />

    <!-- Tab 3: Playback Events & Persistent Stats -->
    <template v-else-if="activeTab === 'playback'">
      <section class="card card-compact">
        <div class="toolbar">
          <div class="pill-row">
            <button type="button" class="pill" :class="{ active: playbackView === 'stats' }" @click="playbackView = 'stats'; loadStats()">
              持久化观影统计与历史（重启不丢）
            </button>
            <button type="button" class="pill" :class="{ active: playbackView === 'live' }" @click="playbackView = 'live'; loadEvents()">
              内存实时事件流（含进度心跳）
            </button>
          </div>
          <div class="page-actions">
            <template v-if="playbackView === 'stats'">
              <button type="button" class="btn btn-sm" :class="{ 'btn-primary': statsDays === 7 }" @click="statsDays = 7; loadStats()">近 7 天</button>
              <button type="button" class="btn btn-sm" :class="{ 'btn-primary': statsDays === 30 }" @click="statsDays = 30; loadStats()">近 30 天</button>
              <button type="button" class="btn btn-sm" :disabled="statsLoading" @click="loadStats">
                <RefreshCw :size="13" :class="{ spin: statsLoading }" /> 刷新
              </button>
            </template>
            <template v-else>
              <label style="display: inline-flex; align-items: center; gap: 6px; font-size: 12.5px; cursor: pointer">
                <input v-model="hideProgressEvents" type="checkbox" />
                仅看关键节点（隐藏进度心跳）
              </label>
              <button type="button" class="btn btn-sm" :disabled="eventsLoading" @click="loadEvents">
                <RefreshCw :size="13" :class="{ spin: eventsLoading }" /> 刷新
              </button>
            </template>
          </div>
        </div>
      </section>

      <!-- Persistent SQLite Stats & History View -->
      <template v-if="playbackView === 'stats'">
        <section v-if="statsReport" class="stats-kpi-grid">
          <article class="card card-compact stats-kpi">
            <span>近 {{ statsReport.days }} 天 302 放行</span>
            <strong class="num">{{ statsReport.total_redirects }}</strong>
            <small>确认开播 {{ statsReport.total_starts }} 次 · 异常 {{ statsReport.failed_links }} 次</small>
          </article>
          <article class="card card-compact stats-kpi">
            <span>302 成功率</span>
            <strong class="num" style="color: var(--status-ok)">{{ statsReport.success_rate.toFixed(1) }}%</strong>
            <small>直链放行占总取链比例</small>
          </article>
          <article class="card card-compact stats-kpi">
            <span>直链缓存命中率</span>
            <strong class="num" style="color: var(--accent)">{{ statsReport.cache_hit_rate.toFixed(1) }}%</strong>
            <small>含追剧预签下一集缓存命中</small>
          </article>
          <article class="card card-compact stats-kpi">
            <span>平均取链耗时</span>
            <strong class="num">{{ statsReport.avg_elapsed_ms }} ms</strong>
            <small>仅统计 115 直链签发往返耗时</small>
          </article>
        </section>

        <section v-if="statsReport && (statsReport.clients.length || statsReport.top_media.length)" class="card card-compact">
          <div class="stats-pills-wrap">
            <div v-if="statsReport.clients.length" class="stats-pill-group">
              <span class="field-label">客户端分布</span>
              <div class="pill-row">
                <span v-for="c in statsReport.clients" :key="c.client" class="chip accent">
                  {{ formatClientLabel(c.client) }} · {{ c.count }} 次
                </span>
              </div>
            </div>
            <div v-if="statsReport.top_media.length" class="stats-pill-group">
              <span class="field-label">近期热门点播</span>
              <div class="pill-row">
                <span v-for="m in statsReport.top_media.slice(0, 6)" :key="m.media_id" class="chip">
                  {{ m.media_name || m.media_id }} · {{ m.count }} 次
                </span>
              </div>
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
                <th>CDN 节点 / 详情</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="rec in statsReport?.recent || []" :key="rec.id">
                <td class="mono num">{{ formatDateTime(rec.created_at) }}</td>
                <td>
                  <div style="display: flex; flex-direction: column; gap: 2px">
                    <strong style="font-size: 12.5px">{{ rec.media_name || rec.media_id || '-' }}</strong>
                    <span v-if="rec.media_id" class="field-help mono" style="font-size: 11px">{{ rec.media_id }}</span>
                  </div>
                </td>
                <td><span class="chip">{{ formatClientLabel(rec.client) }}</span></td>
                <td><StatusBadge :status="playbackEventMeta(rec).status" :label="playbackEventMeta(rec).label" /></td>
                <td class="mono" style="font-size: 12px; overflow-wrap: anywhere">
                  {{ formatPlaybackDetail(rec) }}
                  <span v-if="rec.elapsed_ms" class="chip num" style="margin-left: 6px">{{ rec.elapsed_ms }} ms</span>
                </td>
              </tr>
            </tbody>
          </table>
          <div v-if="!statsReport?.recent?.length && !statsLoading" class="empty-state">
            <Activity :size="22" />
            <strong>近 {{ statsDays }} 天暂无持久化播放记录</strong>
            <span>点播任意影片后，关键 302 放行、开播与停止记录将自动落库保存（容器重启不丢）。</span>
          </div>
        </div>
      </template>

      <!-- Live In-Memory Stream View -->
      <template v-else>
        <section class="card card-compact">
          <div class="input-group" style="max-width: 420px; width: 100%">
            <input v-model="eventMediaId" class="input mono" placeholder="按 media_id 精确过滤（留空查看全部最近 200 条）" @keyup.enter="loadEvents" />
            <button type="button" class="btn btn-primary btn-sm" :disabled="eventsLoading" @click="loadEvents">
              <Search :size="13" /> 筛选
            </button>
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
            <strong>暂无内存实时播放事件</strong>
            <span>当 FramePort / Infuse / Jellyfin 通过 9096 播放网关点播 115 媒体时，此处会实时记录 302 放行与开播状态。</span>
          </div>
        </div>
      </template>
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
            <option value="error">错误</option>
            <option value="warning">警告</option>
            <option value="info">正常</option>
            <option value="debug">调试</option>
          </select>
          <select v-model="logCategory" class="select" @change="logPage = 1; loadLogs()">
            <option value="">全部分类</option>
            <option value="transfer">转存</option>
            <option value="subscription">追更订阅</option>
            <option value="scheduler">定时调度</option>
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
            <option value="cms">CMS 兼容</option>
            <option value="auth">登录鉴权</option>
            <option value="settings">系统设置</option>
            <option value="runtime">底层系统</option>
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
          <label class="log-noise-toggle">
            <input v-model="logHideNoise" type="checkbox" :disabled="logCategory === 'runtime'" @change="logPage = 1; loadLogs()" />
            <span>隐藏底层网关心跳请求（仅看关键业务与报错）</span>
          </label>
        </div>
      </section>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th style="width: 155px">时间</th>
              <th style="width: 82px">级别</th>
              <th style="width: 96px">分类</th>
              <th>消息内容</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="{ item, view } in formattedLogs" :key="item.id">
              <td class="mono num">{{ formatDateTime(item.created_at) }}</td>
              <td><StatusBadge :status="item.level || 'info'" :label="logLevelLabel(item.level)" /></td>
              <td><span class="chip">{{ logCategoryLabel(item.category) }}</span></td>
              <td style="overflow-wrap: anywhere">
                <div class="log-msg-cell">
                  <span>{{ view.summary }}</span>
                  <button
                    v-if="view.translated"
                    type="button"
                    class="log-raw-btn"
                    @click="logShowRaw[item.id] = !logShowRaw[item.id]"
                  >
                    {{ logShowRaw[item.id] ? '收起原文' : '原文' }}
                  </button>
                </div>
                <div v-if="view.detail" class="field-help">{{ view.detail }}</div>
                <pre v-if="logShowRaw[item.id]" class="log-raw-pre mono">{{ view.raw }}</pre>
              </td>
            </tr>
          </tbody>
        </table>
        <div v-if="!formattedLogs.length && !logsLoading" class="empty-state"><strong>暂无符合条件的日志</strong></div>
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
.stats-kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.stats-kpi {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.stats-kpi span {
  font-size: 12px;
  color: var(--text-muted);
}

.stats-kpi strong {
  font-size: 24px;
  line-height: 1.1;
}

.stats-kpi small {
  font-size: 11.5px;
  color: var(--text-secondary);
}

.stats-pills-wrap {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.stats-pill-group {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.log-filter-grid {
  display: grid;
  grid-template-columns: minmax(220px, 1.5fr) 130px 150px auto;
  gap: 10px;
  align-items: center;
}

.log-noise-toggle {
  grid-column: 1 / -1;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--text-secondary);
  cursor: pointer;
}

.log-msg-cell {
  display: flex;
  align-items: baseline;
  gap: 8px;
  flex-wrap: wrap;
}

.log-raw-btn {
  padding: 1px 6px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: transparent;
  color: var(--text-muted);
  font-size: 11px;
  cursor: pointer;
  flex-shrink: 0;
}

.log-raw-btn:hover {
  color: var(--text-primary);
  border-color: var(--border-strong);
}

.log-raw-pre {
  margin: 6px 0 0;
  padding: 8px 10px;
  border-radius: 6px;
  background: var(--bg-inset);
  border: 1px dashed var(--border-subtle);
  font-size: 11px;
  line-height: 1.45;
  color: var(--text-secondary);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

@media (max-width: 960px) {
  .stats-kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .log-filter-grid {
    grid-template-columns: 1fr 1fr;
  }
  .log-filter-grid > :first-child,
  .log-filter-grid > :last-child {
    grid-column: 1 / -1;
  }
}
</style>

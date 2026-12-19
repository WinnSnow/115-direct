<script setup lang="ts">
import { AlertTriangle, Check, FolderSync, Play, RefreshCw, Settings, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { ingestApi, settingsApi } from '../../api/endpoints'
import type { SyncRecord, SyncStatus } from '../../api/types'
import StatusBadge from '../../components/StatusBadge.vue'
import { navigateTo } from '../../router'
import { appStore, canWrite, pushToast, refreshGlobalSummary, reportError } from '../../stores/app'
import { formatDateTime, formatRelative } from '../../utils/format'

const status = ref<SyncStatus>({ running: false, files: 0, created: 0, unavailable: 0 })
const syncCfg = ref({ enabled: true, interval_minutes: 5 })
const records = ref<SyncRecord[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 20
const loading = ref(false)
const actionBusy = ref('')
const fullSyncDialog = ref(false)
let timer = 0

const totalPages = computed(() => Math.max(1, Math.ceil(total.value / pageSize)))

async function loadAll() {
  loading.value = true
  try {
    const [stRes, cfgRes, recRes] = await Promise.allSettled([
      ingestApi.syncStatus(),
      settingsApi.getSync(),
      ingestApi.syncRecords({ limit: pageSize, offset: (page.value - 1) * pageSize }),
    ])
    if (stRes.status === 'fulfilled') {
      status.value = stRes.value
      Object.assign(appStore.sync, stRes.value)
    }
    if (cfgRes.status === 'fulfilled') syncCfg.value = cfgRes.value
    if (recRes.status === 'fulfilled') {
      records.value = recRes.value.items || []
      total.value = recRes.value.total || 0
    }
  } finally {
    loading.value = false
  }
}

async function triggerSync(full: boolean) {
  actionBusy.value = full ? 'full' : 'inc'
  fullSyncDialog.value = false
  try {
    await ingestApi.runSync(full)
    pushToast(full ? '已启动全量校准同步' : '已启动增量同步', 'ok')
    await Promise.all([loadAll(), refreshGlobalSummary()])
  } catch (err) {
    reportError(err, '触发同步失败')
  } finally {
    actionBusy.value = ''
  }
}

async function triggerReconcile() {
  actionBusy.value = 'reconcile'
  try {
    const res = await ingestApi.reconcileLibrary()
    pushToast(`媒体库对账完成：新建分类 ${res.created || 0}，调整 ${res.moved || 0}，跳过 ${res.skipped || 0}`, 'ok')
    await loadAll()
  } catch (err) {
    reportError(err, '媒体库对账失败')
  } finally {
    actionBusy.value = ''
  }
}

function goPage(next: number) {
  page.value = Math.min(totalPages.value, Math.max(1, next))
  void loadAll()
}

onMounted(() => {
  void loadAll()
  timer = window.setInterval(() => {
    if (!document.hidden) void loadAll()
  }, 5000)
})

onBeforeUnmount(() => window.clearInterval(timer))
</script>

<template>
  <div class="page-stack">
    <!-- Sync Controller Card -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">115 整理目录 → 本地 STRM 同步</h2>
          <p class="card-desc">
            增量仅扫描新增/变更；全量核对源缺失（仅入待审，绝不自动删除云端文件）。
          </p>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-primary" :disabled="!canWrite || status.running || Boolean(actionBusy)" @click="triggerSync(false)">
            <Play :size="14" /> 增量同步
          </button>
          <button type="button" class="btn" :disabled="!canWrite || status.running || Boolean(actionBusy)" @click="fullSyncDialog = true">
            <RefreshCw :size="14" :class="{ spin: status.running && status.mode === 'full' }" /> 全量同步
          </button>
          <button type="button" class="btn" :disabled="!canWrite || Boolean(actionBusy)" @click="triggerReconcile">
            <FolderSync :size="14" /> 115 分类目录对账
          </button>
        </div>
      </div>

      <div class="sync-metrics">
        <div class="metric-tile">
          <span>当前状态</span>
          <div><StatusBadge :status="status.running ? 'running' : status.last_error ? 'failed' : 'completed'" :label="status.running ? '同步运行中' : status.last_error ? '上次异常' : '空闲就绪'" /></div>
        </div>
        <div class="metric-tile">
          <span>扫描视频数</span>
          <strong class="num">{{ status.files }}</strong>
        </div>
        <div class="metric-tile">
          <span>新增映射</span>
          <strong class="num" style="color: var(--accent)">{{ status.created }}</strong>
        </div>
        <div class="metric-tile">
          <span>源不可用</span>
          <strong class="num" :style="{ color: status.unavailable > 0 ? 'var(--status-warn)' : undefined }">{{ status.unavailable }}</strong>
          <button v-if="status.unavailable > 0" type="button" class="btn btn-ghost btn-sm" style="align-self: flex-start; padding-left: 0" @click="navigateTo('library', 'attention')">
            去待审处理 ›
          </button>
        </div>
        <div class="metric-tile">
          <span>定时计划</span>
          <strong>{{ syncCfg.enabled ? `每 ${syncCfg.interval_minutes} 分钟` : '已关闭' }}</strong>
          <button type="button" class="btn btn-ghost btn-sm" style="align-self: flex-start; padding-left: 0" @click="navigateTo('policies', 'scheduler')">
            <Settings :size="12" /> 在定时调度中调整
          </button>
        </div>
      </div>

      <div v-if="status.last_error" class="callout danger" style="margin-top: 12px">
        <AlertTriangle :size="16" />
        <span>最近错误：{{ status.last_error }}</span>
      </div>
    </section>

    <!-- Sync History Table -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">同步执行历史</h2>
          <p class="card-desc">
            最近同步：{{ status.last_run ? `${formatDateTime(status.last_run)}（${formatRelative(status.last_run)}）` : '暂无记录' }}
          </p>
        </div>
        <button type="button" class="btn btn-sm" :disabled="loading" @click="loadAll">
          <RefreshCw :size="13" :class="{ spin: loading }" /> 刷新记录
        </button>
      </div>

      <div v-if="records.length" class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>状态</th>
              <th>模式</th>
              <th>开始时间</th>
              <th>扫描 / 新增 / 不可用</th>
              <th>触发方式</th>
              <th>记录 ID</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="rec in records" :key="rec.id">
              <td>
                <StatusBadge :status="rec.status" />
                <div v-if="rec.error" class="field-help" style="color: var(--status-danger)">{{ rec.error }}</div>
              </td>
              <td><span class="chip">{{ rec.mode === 'full' ? '全量校准' : '增量同步' }}</span></td>
              <td class="num">{{ formatDateTime(rec.started_at) }}</td>
              <td class="num">{{ rec.files }} / {{ rec.created }} / {{ rec.unavailable }}</td>
              <td>{{ rec.trigger === 'manual' ? '手动' : rec.trigger === 'schedule' ? '定时' : rec.trigger }}</td>
              <td class="mono" style="opacity: 0.72" :title="rec.id">{{ rec.id.length > 14 ? `${rec.id.slice(0, 12)}…` : rec.id }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else class="empty-state"><strong>暂无同步历史记录</strong></div>

      <div v-if="total > pageSize" class="pagination">
        <span class="num">共 {{ total }} 条 · 第 {{ page }} / {{ totalPages }} 页</span>
        <div class="pagination-controls">
          <button type="button" class="btn btn-sm" :disabled="page <= 1" @click="goPage(page - 1)">上一页</button>
          <button type="button" class="btn btn-sm" :disabled="page >= totalPages" @click="goPage(page + 1)">下一页</button>
        </div>
      </div>
    </section>

    <!-- Full Sync Confirmation Dialog -->
    <div v-if="fullSyncDialog" class="modal-backdrop" @click.self="fullSyncDialog = false">
      <div class="modal-panel narrow" role="dialog" aria-modal="true" aria-label="确认全量同步">
        <div class="modal-header">
          <div>
            <h2 class="card-title">确认执行全量同步？</h2>
          </div>
          <button type="button" class="btn btn-ghost btn-icon" @click="fullSyncDialog = false"><X :size="16" /></button>
        </div>
        <div class="modal-body">
          <p class="field-help">
            全量同步会递归遍历整个 115 整理目录并核对全部缺失计数。大型片库耗时较长且会增加 115 接口调用；缺失条目只会标记不可用或进入“删除待审”队列，不会自动删除 115 云端文件。
          </p>
        </div>
        <div class="modal-footer">
          <button type="button" class="btn" @click="fullSyncDialog = false">取消</button>
          <button type="button" class="btn btn-primary" @click="triggerSync(true)">
            <Check :size="14" /> 确认全量同步
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.sync-metrics {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 10px;
}

.metric-tile {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 12px 14px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
}

.metric-tile > span {
  font-size: 12px;
  color: var(--text-muted);
}

.metric-tile > strong {
  font-size: 20px;
  font-weight: 700;
}

@media (max-width: 960px) {
  .sync-metrics {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>

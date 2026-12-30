<script setup lang="ts">
import { Play, RefreshCw } from 'lucide-vue-next'
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { schedulerApi } from '../../api/endpoints'
import type { ScheduledJob } from '../../api/types'
import StatusBadge from '../../components/StatusBadge.vue'
import { canWrite, isAdmin, pushToast, reportError } from '../../stores/app'
import { formatDateTime } from '../../utils/format'

const schedJobs = ref<ScheduledJob[]>([])
const schedLoading = ref(false)
const schedBusyId = ref('')
const schedIntervals = ref<Record<string, number>>({})
const schedDays = ref<Record<string, number>>({})
let timer = 0
let disposed = false

function pollRunning() {
  window.clearTimeout(timer)
  if (!disposed && schedJobs.value.some(j => j.running)) {
    timer = window.setTimeout(() => void loadScheduler(), 3000)
  }
}

function changed(job: ScheduledJob) {
  return schedIntervals.value[job.id] !== job.interval_minutes ||
    (job.lookback_days !== undefined && schedDays.value[job.id] !== job.lookback_days)
}

function schedCategoryLabel(cat: string): string {
  const map: Record<string, string> = { sync: '同步', subscription: '追更', health: '体检', organize: '整理' }
  return map[cat] || cat
}

function schedStatusMeta(job: ScheduledJob): { status: string; label: string } {
  if (job.running) return { status: 'running', label: '运行中' }
  if (!job.enabled) return { status: 'neutral', label: '已暂停' }
  if (job.last_status === 'error') return { status: 'failed', label: '上次异常' }
  if (job.last_status === 'ok') return { status: 'completed', label: '运行正常' }
  return { status: 'info', label: '等待调度' }
}

async function loadScheduler() {
  if (schedLoading.value || schedBusyId.value) { pollRunning(); return }
  schedLoading.value = true
  try {
    const res = await schedulerApi.list()
    if (disposed || schedBusyId.value) return
    for (const job of res.items || []) {
      const current = schedJobs.value.find(j => j.id === job.id)
      if (current && changed(current)) continue
      schedIntervals.value[job.id] = job.interval_minutes
      if (job.lookback_days !== undefined) schedDays.value[job.id] = job.lookback_days
    }
    schedJobs.value = res.items || []
  } catch (err) {
    reportError(err, '读取定时调度列表失败')
  } finally {
    schedLoading.value = false
    pollRunning()
  }
}

async function toggleScheduledJob(job: ScheduledJob) {
  if (!isAdmin.value) return
  schedBusyId.value = job.id
  try {
    const res = await schedulerApi.update(job.id, { enabled: !job.enabled })
    Object.assign(job, res.item)
    pushToast(`${job.name} 已${job.enabled ? '启用' : '暂停'}`, 'ok')
  } catch (err) {
    reportError(err, '切换定时任务失败')
  } finally {
    schedBusyId.value = ''
  }
}

async function saveScheduledInterval(job: ScheduledJob) {
  if (!isAdmin.value) return
  const minutes = Number(schedIntervals.value[job.id])
  const days = job.lookback_days === undefined ? undefined : Number(schedDays.value[job.id])
  if (!Number.isInteger(minutes) || minutes < job.min_interval || minutes > job.max_interval) {
    pushToast(`执行间隔须为 ${job.min_interval} 至 ${job.max_interval} 分钟`)
    return
  }
  if (days !== undefined && (!Number.isInteger(days) || days < 1 || days > 365)) {
    pushToast('检查范围须为 1 至 365 天')
    return
  }
  schedBusyId.value = job.id
  try {
    const res = await schedulerApi.update(job.id, { interval_minutes: minutes, lookback_days: days })
    Object.assign(job, res.item)
    schedIntervals.value[job.id] = res.item.interval_minutes
    if (res.item.lookback_days !== undefined) schedDays.value[job.id] = res.item.lookback_days
    pushToast(`${job.name} 调度设置已保存`, 'ok')
  } catch (err) {
    reportError(err, '更新调度间隔失败')
  } finally {
    schedBusyId.value = ''
  }
}

async function triggerScheduledJob(job: ScheduledJob) {
  schedBusyId.value = job.id
  try {
    const res = await schedulerApi.run(job.id)
    Object.assign(job, res.item)
    pushToast(`已触发「${job.name}」立即执行`, 'ok')
    pollRunning()
  } catch (err) {
    reportError(err, '手动触发定时任务失败')
  } finally {
    schedBusyId.value = ''
  }
}

onMounted(() => {
  void loadScheduler()
})
onBeforeUnmount(() => {
  disposed = true
  window.clearTimeout(timer)
})
</script>

<template>
  <div class="page-stack">
    <section class="card card-compact">
      <div class="toolbar">
        <div>
          <strong>后台定时任务统一调度面板</strong>
          <p class="field-help" style="margin: 2px 0 0">管理同步、追更、TMDB 元数据补全和维护任务。保存设置后生效，暂停期间仍可手动执行。</p>
        </div>
        <button type="button" class="btn btn-sm" :disabled="schedLoading" @click="loadScheduler">
          <RefreshCw :size="13" :class="{ spin: schedLoading }" /> 刷新状态
        </button>
      </div>
    </section>

    <div class="sched-grid">
      <article v-for="job in schedJobs" :key="job.id" class="card card-compact sched-card" :class="{ paused: !job.enabled }">
        <div class="sched-head">
          <div class="sched-title">
            <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
              <strong>{{ job.name }}</strong>
              <span class="chip">{{ schedCategoryLabel(job.category) }}</span>
              <StatusBadge :status="schedStatusMeta(job).status" :label="schedStatusMeta(job).label" />
            </div>
            <small>{{ job.description }}</small>
          </div>
          <div class="sched-actions">
            <button
              type="button"
              class="switch"
              :class="{ on: job.enabled }"
              role="switch"
              :aria-checked="job.enabled"
              :title="job.enabled ? '暂停调度' : '启用调度'"
              :disabled="!isAdmin || schedBusyId === job.id"
              @click="toggleScheduledJob(job)"
            />
            <button
              type="button"
              class="btn btn-primary btn-sm"
              :disabled="!canWrite || job.running || schedBusyId === job.id || changed(job)"
              :title="changed(job) ? '请先保存调度设置' : undefined"
              @click="triggerScheduledJob(job)"
            >
              <RefreshCw v-if="job.running" :size="13" class="spin" />
              <Play v-else :size="13" />
              {{ job.running ? '执行中…' : '立即执行' }}
            </button>
          </div>
        </div>

        <div class="sched-meta-row" :class="{ windowed: job.lookback_days !== undefined }">
          <label v-if="job.lookback_days !== undefined" class="sched-interval">
            <span class="field-help">检查最近播出（天）</span>
            <input v-model.number="schedDays[job.id]" type="number" min="1" max="365" step="1"
              class="input num" style="height: 30px; font-size: 12px; max-width: 125px" :disabled="!isAdmin" />
          </label>
          <div class="sched-interval">
            <span class="field-help">执行间隔（分钟）</span>
            <div class="input-group" style="max-width: 175px">
              <input
                v-model.number="schedIntervals[job.id]"
                :aria-label="job.name + '执行间隔（分钟）'"
                type="number"
                class="input num"
                style="height: 30px; font-size: 12px"
                :min="job.min_interval"
                :max="job.max_interval"
                :disabled="!isAdmin"
              />
              <button
                type="button"
                class="btn btn-sm"
                style="height: 30px"
                :disabled="!isAdmin || schedBusyId === job.id || !changed(job)"
                @click="saveScheduledInterval(job)"
              >
                保存
              </button>
            </div>
          </div>

          <div class="sched-stat">
            <span>上次执行</span>
            <strong class="num">
              {{ job.last_run_at ? formatDateTime(job.last_run_at) : '尚未运行' }}
              <template v-if="job.last_run_at"> · {{ job.last_duration_ms }} ms</template>
            </strong>
          </div>

          <div class="sched-stat">
            <span>下次调度</span>
            <strong class="num">{{ job.enabled && job.next_run_at ? formatDateTime(job.next_run_at) : '已暂停' }}</strong>
          </div>
        </div>

        <div v-if="job.last_message" class="sched-msg" :class="{ err: job.last_status === 'error' }">
          {{ job.last_message }}
        </div>
      </article>
    </div>
  </div>
</template>

<style scoped>
.sched-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
}

.sched-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
  transition: opacity 0.15s ease;
}

.sched-card.paused {
  opacity: 0.72;
}

.sched-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

.sched-title {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.sched-title strong {
  font-size: 14px;
}

.sched-title small {
  font-size: 12px;
  color: var(--text-muted);
  line-height: 1.45;
}

.sched-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
}

.sched-meta-row {
  display: grid;
  grid-template-columns: auto 1fr 1fr;
  gap: 12px;
  align-items: end;
  padding-top: 10px;
  border-top: 1px solid var(--border-subtle);
}

.sched-meta-row.windowed {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}
.sched-interval,
.sched-stat {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.sched-stat span {
  font-size: 11px;
  color: var(--text-muted);
}

.sched-stat strong {
  font-size: 12.5px;
}

.sched-msg {
  padding: 8px 10px;
  border-radius: 8px;
  background: var(--bg-inset);
  font-size: 12px;
  color: var(--text-secondary);
  overflow-wrap: anywhere;
}

.sched-msg.err {
  color: var(--status-danger);
  background: rgba(239, 68, 68, 0.08);
}

@media (max-width: 960px) {
  .sched-grid {
    grid-template-columns: 1fr;
  }
  .sched-meta-row {
    grid-template-columns: 1fr;
  }
}
@media (max-width: 480px) {
  .sched-head { flex-wrap: wrap; }
  .sched-meta-row.windowed { grid-template-columns: 1fr; }
}
</style>

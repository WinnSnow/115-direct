<script setup lang="ts">
import { Play, RefreshCw } from 'lucide-vue-next'
import { onMounted, ref } from 'vue'
import { schedulerApi } from '../../api/endpoints'
import type { ScheduledJob } from '../../api/types'
import StatusBadge from '../../components/StatusBadge.vue'
import { canWrite, isAdmin, pushToast, reportError } from '../../stores/app'
import { formatDateTime } from '../../utils/format'

const schedJobs = ref<ScheduledJob[]>([])
const schedLoading = ref(false)
const schedBusyId = ref('')
const schedIntervals = ref<Record<string, number>>({})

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
  schedLoading.value = true
  try {
    const res = await schedulerApi.list()
    schedJobs.value = res.items || []
    const next: Record<string, number> = {}
    for (const j of schedJobs.value) next[j.id] = j.interval_minutes
    schedIntervals.value = next
  } catch (err) {
    reportError(err, '读取定时调度列表失败')
  } finally {
    schedLoading.value = false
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
  const minutes = Number(schedIntervals.value[job.id]) || job.interval_minutes
  schedBusyId.value = job.id
  try {
    const res = await schedulerApi.update(job.id, { interval_minutes: minutes })
    Object.assign(job, res.item)
    schedIntervals.value[job.id] = res.item.interval_minutes
    pushToast(`${job.name} 调度间隔已更新为每 ${res.item.interval_minutes} 分钟`, 'ok')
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
    window.setTimeout(() => {
      void loadScheduler()
    }, 2500)
  } catch (err) {
    reportError(err, '手动触发定时任务失败')
  } finally {
    schedBusyId.value = ''
  }
}

onMounted(() => {
  void loadScheduler()
})
</script>

<template>
  <div class="page-stack">
    <section class="card card-compact">
      <div class="toolbar">
        <div>
          <strong>后台定时任务统一调度面板</strong>
          <p class="field-help" style="margin: 2px 0 0">集中管理增量同步、每日全量对账、分享追更巡检、115 凭证健康检查与目录整理/清理，单一数据源零冲突。</p>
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
              :disabled="!canWrite || job.running || schedBusyId === job.id"
              @click="triggerScheduledJob(job)"
            >
              <RefreshCw v-if="job.running" :size="13" class="spin" />
              <Play v-else :size="13" />
              {{ job.running ? '执行中…' : '立即执行' }}
            </button>
          </div>
        </div>

        <div class="sched-meta-row">
          <div class="sched-interval">
            <span class="field-help">执行间隔（分钟）</span>
            <div class="input-group" style="max-width: 175px">
              <input
                v-model.number="schedIntervals[job.id]"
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
                :disabled="!isAdmin || schedBusyId === job.id || schedIntervals[job.id] === job.interval_minutes"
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
</style>

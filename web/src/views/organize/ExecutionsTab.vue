<script setup lang="ts">
import {
  AlertCircle,
  Check,
  CheckCheck,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  ExternalLink,
  Film,
  FolderOpen,
  Info,
  RefreshCw,
} from 'lucide-vue-next'
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { organizeApi } from '../../api/endpoints'
import type { ExecutionStep } from '../../api/types'
import StatusBadge from '../../components/StatusBadge.vue'
import { route } from '../../router'
import { canWrite, pushToast, refreshGlobalSummary, reportError } from '../../stores/app'
import { formatDateTime } from '../../utils/format'

const items = ref<ExecutionStep[]>([])
const loading = ref(false)
const busyId = ref('')
const retryingAll = ref(false)
const clearingAll = ref(false)
const filter = ref<'attention' | 'all'>('attention')
const expandedIds = ref<string[]>([])
const focusedId = ref('')

const attentionItems = computed(() => items.value.filter(i => i.status !== 'completed' || Boolean(i.error)))
const retryableAttentionItems = computed(() => attentionItems.value.filter(i => i.status !== 'completed' && i.retryable !== false))
const filtered = computed(() => (filter.value === 'attention' ? attentionItems.value : items.value))

function isHttpUrl(v?: string) {
  return Boolean(v && /^https?:\/\//i.test(v))
}

function focusStepFromRoute() {
  const target = route.query?.exec
  if (!target) return
  focusedId.value = target
  if (!expandedIds.value.includes(target)) {
    expandedIds.value.push(target)
  }
  const hit = items.value.find(i => i.id === target)
  if (hit && hit.status === 'completed' && !hit.error) {
    filter.value = 'all'
  }
  void nextTick(() => {
    const el = document.querySelector(`[data-exec-id="${CSS.escape(target)}"]`)
    if (el) el.scrollIntoView({ behavior: 'smooth', block: 'center' })
  })
}

watch(
  () => route.query?.exec,
  () => focusStepFromRoute(),
)

function isExpanded(id: string) {
  return expandedIds.value.includes(id)
}

function toggleExpand(id: string) {
  const idx = expandedIds.value.indexOf(id)
  if (idx >= 0) expandedIds.value.splice(idx, 1)
  else expandedIds.value.push(id)
}

async function load() {
  loading.value = true
  try {
    const res = await organizeApi.executions()
    items.value = res.items || []
    focusStepFromRoute()
    void refreshGlobalSummary()
  } catch (err) {
    reportError(err, '读取执行步骤失败')
  } finally {
    loading.value = false
  }
}

async function retry(step: ExecutionStep) {
  busyId.value = step.id
  try {
    await organizeApi.retryExecution(step.id)
    pushToast(`已重试：${step.title || step.id} · ${step.item || step.kind_label || step.kind}`, 'ok')
    await load()
  } catch (err) {
    reportError(err, '重试执行步骤失败')
  } finally {
    busyId.value = ''
  }
}

async function retryAllAttention() {
  const targets = retryableAttentionItems.value
  if (!targets.length) return
  retryingAll.value = true
  let okCount = 0
  let failCount = 0
  try {
    for (const step of targets) {
      try {
        await organizeApi.retryExecution(step.id)
        okCount++
      } catch {
        failCount++
      }
    }
    pushToast(
      `批量重试完成：成功 ${okCount} 项${failCount ? `，仍有 ${failCount} 项失败（可展开查看原因）` : ''}`,
      failCount ? 'warn' : 'ok',
      4500,
    )
    await load()
  } finally {
    retryingAll.value = false
  }
}

async function dismissStep(step: ExecutionStep) {
  busyId.value = step.id
  try {
    await organizeApi.deleteExecution(step.id)
    items.value = items.value.filter(i => i.id !== step.id)
    pushToast('已标为已读并清理', 'ok', 2200)
    void refreshGlobalSummary()
  } catch (err) {
    reportError(err, '清理记录失败')
  } finally {
    busyId.value = ''
  }
}

async function clearAllAttention() {
  if (!attentionItems.value.length) return
  if (!window.confirm(`确认将全部 ${attentionItems.value.length} 条异常通知标为已读并清理？仅清理通知记录，不会删除任何媒体文件。`)) return
  clearingAll.value = true
  try {
    const res = await organizeApi.clearExecutions()
    pushToast(`已一键已读清理 ${res.cleared} 条异常通知`, 'ok')
    await load()
  } catch (err) {
    reportError(err, '批量清理失败')
  } finally {
    clearingAll.value = false
  }
}

onMounted(() => void load())
</script>

<template>
  <div class="page-stack">
    <div class="toolbar">
      <div class="pill-row">
        <button type="button" class="pill" :class="{ active: filter === 'attention' }" @click="filter = 'attention'">
          未完成 / 失败 <span class="num">{{ attentionItems.length }}</span>
        </button>
        <button type="button" class="pill" :class="{ active: filter === 'all' }" @click="filter = 'all'">
          全部执行步 <span class="num">{{ items.length }}</span>
        </button>
      </div>
      <div class="page-actions">
        <button
          v-if="attentionItems.length > 0"
          type="button"
          class="btn btn-sm"
          :disabled="!canWrite || clearingAll || retryingAll"
          @click="clearAllAttention"
        >
          <CheckCheck :size="13" />
          {{ clearingAll ? '清理中…' : `全部已读清理（${attentionItems.length}）` }}
        </button>
        <button
          v-if="retryableAttentionItems.length > 0"
          type="button"
          class="btn btn-primary btn-sm"
          :disabled="!canWrite || retryingAll || clearingAll"
          @click="retryAllAttention"
        >
          <RefreshCw :size="13" :class="{ spin: retryingAll }" />
          {{ retryingAll ? '批量重试中…' : `一键重试可恢复项（${retryableAttentionItems.length}）` }}
        </button>
        <button type="button" class="btn btn-sm" :disabled="loading" @click="load">
          <RefreshCw :size="13" :class="{ spin: loading }" /> 刷新
        </button>
      </div>
    </div>

    <div v-if="filtered.length" class="exec-list">
      <article
        v-for="step in filtered"
        :key="step.id"
        :data-exec-id="step.id"
        class="card card-compact exec-card"
        :class="{ failed: step.status !== 'completed' && Boolean(step.error), focused: focusedId === step.id }"
      >
        <div class="exec-head">
          <div class="exec-identity">
            <div class="exec-title-row">
              <Film :size="15" class="exec-icon" />
              <strong class="exec-media-title">{{ step.title || '未关联具体影片' }}</strong>
              <span class="chip accent">{{ step.kind_label || step.kind }}</span>
              <span v-if="step.job_source" class="chip">{{ step.job_source }}</span>
              <StatusBadge :status="step.status" />
            </div>
            <div class="exec-artifact-row">
              <span class="exec-label">异常对象：</span>
              <strong>{{ step.item || step.target_path || step.id }}</strong>
              <span class="exec-time num">更新于 {{ formatDateTime(step.updated_at) }}</span>
            </div>
          </div>

          <div class="page-actions">
            <button
              v-if="step.status !== 'completed'"
              type="button"
              class="btn btn-sm"
              :class="step.retryable === false ? 'btn-primary' : ''"
              :disabled="!canWrite || busyId === step.id || retryingAll || clearingAll"
              @click="dismissStep(step)"
            >
              <Check :size="13" /> 已读清理
            </button>
            <button
              v-if="step.status !== 'completed'"
              type="button"
              class="btn btn-sm"
              :class="step.retryable === false ? 'btn-ghost' : 'btn-primary'"
              :disabled="!canWrite || busyId === step.id || retryingAll || clearingAll"
              @click="retry(step)"
            >
              <RefreshCw :size="13" :class="{ spin: busyId === step.id }" />
              {{ step.retryable === false ? '仍要重试' : '断点重试' }}
            </button>
            <button type="button" class="btn btn-ghost btn-sm" @click="toggleExpand(step.id)">
              <ChevronUp v-if="isExpanded(step.id)" :size="14" />
              <ChevronDown v-else :size="14" />
              {{ isExpanded(step.id) ? '收起详情' : '错误详情' }}
            </button>
          </div>
        </div>

        <div v-if="step.error_summary || step.error" class="exec-reason-box">
          <AlertCircle :size="15" />
          <div class="exec-reason-copy">
            <strong>原因诊断：{{ step.error_summary || step.error }}</strong>
            <div v-if="step.suggestion" class="exec-suggestion">
              <Info :size="12" style="flex-shrink: 0" />
              <span>{{ step.suggestion }}</span>
            </div>
            <code v-if="step.error && step.error_summary && step.error !== step.error_summary" class="exec-raw-err mono">
              原始报错：{{ step.error }}
            </code>
          </div>
        </div>

        <div v-if="isExpanded(step.id)" class="exec-tech-box">
          <div v-if="step.job_id || step.job_source" class="tech-row">
            <span>来源任务</span>
            <code class="mono">{{ [step.job_source, step.job_id].filter(Boolean).join(' · ') }}</code>
          </div>
          <div v-if="step.source" class="tech-row">
            <span>原始链接 / 来源</span>
            <a
              v-if="isHttpUrl(step.source)"
              :href="step.source"
              target="_blank"
              rel="noopener noreferrer"
              class="tech-link mono"
            >
              {{ step.source }} <ExternalLink :size="11" />
            </a>
            <code v-else class="mono">{{ step.source }}</code>
          </div>
          <div v-if="step.target_path" class="tech-row">
            <span><FolderOpen :size="13" /> 目标对象</span>
            <code class="mono">{{ step.target_path }}</code>
          </div>
          <div v-if="step.detail_lines?.length" class="tech-row">
            <span>关联明细</span>
            <div class="tech-lines">
              <code v-for="(line, idx) in step.detail_lines" :key="idx" class="mono">{{ line }}</code>
            </div>
          </div>
          <div v-if="step.error" class="tech-row">
            <span>底层错误</span>
            <code class="mono">{{ step.error }}</code>
          </div>
          <div class="tech-row">
            <span>步骤 ID</span>
            <code class="mono">{{ step.id }}</code>
          </div>
        </div>
      </article>
    </div>

    <div v-else class="card empty-state">
      <CheckCircle2 :size="22" style="color: var(--status-ok)" />
      <strong>{{ filter === 'attention' ? '所有持久化执行步骤均已完成' : '暂无执行步骤记录' }}</strong>
      <span>文件写入、旧版清理、目录移动与元数据刮削的断点记录会在此追踪。</span>
    </div>
  </div>
</template>

<style scoped>
.exec-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.exec-card {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.exec-card.failed {
  border-color: rgba(248, 113, 113, 0.35);
}

.exec-card.focused {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px rgba(59, 130, 246, 0.25);
}

.exec-suggestion {
  display: inline-flex;
  align-items: flex-start;
  gap: 5px;
  font-size: 12px;
  color: var(--text-secondary);
  line-height: 1.45;
  margin-top: 2px;
}

.tech-link {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--accent);
  text-decoration: none;
  word-break: break-all;
}

.tech-link:hover {
  text-decoration: underline;
}

.tech-lines {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.exec-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 14px;
  flex-wrap: wrap;
}

.exec-identity {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
  flex: 1;
}

.exec-title-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.exec-icon {
  color: var(--accent);
  flex-shrink: 0;
}

.exec-media-title {
  font-size: 15px;
  font-weight: 650;
  color: var(--text-primary);
}

.exec-artifact-row {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: 13px;
  color: var(--text-secondary);
}

.exec-label {
  color: var(--text-muted);
}

.exec-time {
  margin-left: 8px;
  font-size: 12px;
  color: var(--text-muted);
}

.exec-reason-box {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 10px 13px;
  border-radius: var(--radius-sm);
  border: 1px solid rgba(248, 113, 113, 0.28);
  background: var(--status-danger-bg);
  color: var(--text-primary);
  font-size: 13px;
}

.exec-reason-box > svg {
  color: var(--status-danger);
  flex-shrink: 0;
  margin-top: 2px;
}

.exec-reason-copy {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.exec-raw-err {
  font-size: 11.5px;
  color: var(--text-secondary);
  word-break: break-all;
}

.exec-tech-box {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 10px 12px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  font-size: 12px;
}

.tech-row {
  display: grid;
  grid-template-columns: 90px minmax(0, 1fr);
  gap: 10px;
  align-items: baseline;
}

.tech-row > span {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--text-muted);
}

.tech-row > code {
  color: var(--text-primary);
  word-break: break-all;
}
</style>

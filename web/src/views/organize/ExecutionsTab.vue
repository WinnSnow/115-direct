<script setup lang="ts">
import { CheckCircle2, RefreshCw } from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import { organizeApi } from '../../api/endpoints'
import type { ExecutionStep } from '../../api/types'
import StatusBadge from '../../components/StatusBadge.vue'
import { canWrite, pushToast, refreshGlobalSummary, reportError } from '../../stores/app'
import { formatDateTime } from '../../utils/format'

const items = ref<ExecutionStep[]>([])
const loading = ref(false)
const retryingId = ref('')
const filter = ref<'attention' | 'all'>('attention')

const attentionItems = computed(() => items.value.filter(i => i.status !== 'completed' || Boolean(i.error)))
const filtered = computed(() => (filter.value === 'attention' ? attentionItems.value : items.value))

async function load() {
  loading.value = true
  try {
    const res = await organizeApi.executions()
    items.value = res.items || []
    void refreshGlobalSummary()
  } catch (err) {
    reportError(err, '读取执行步骤失败')
  } finally {
    loading.value = false
  }
}

async function retry(step: ExecutionStep) {
  retryingId.value = step.id
  try {
    await organizeApi.retryExecution(step.id)
    pushToast(`已从断点重试执行步骤：${step.id}`, 'ok')
    await load()
  } catch (err) {
    reportError(err, '重试执行步骤失败')
  } finally {
    retryingId.value = ''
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
      <button type="button" class="btn btn-sm" :disabled="loading" @click="load">
        <RefreshCw :size="13" :class="{ spin: loading }" /> 刷新
      </button>
    </div>

    <div v-if="filtered.length" class="table-wrap">
      <table class="data-table">
        <thead>
          <tr>
            <th>执行 ID</th>
            <th>类型</th>
            <th>当前阶段</th>
            <th>错误信息</th>
            <th>更新时间</th>
            <th>操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="step in filtered" :key="step.id">
            <td class="mono">{{ step.id }}</td>
            <td><span class="chip">{{ step.kind }}</span></td>
            <td><StatusBadge :status="step.status" /></td>
            <td>
              <span v-if="step.error" style="color: var(--status-danger)">{{ step.error }}</span>
              <span v-else class="field-help">-</span>
            </td>
            <td class="num">{{ formatDateTime(step.updated_at) }}</td>
            <td>
              <button
                v-if="step.status !== 'completed'"
                type="button"
                class="btn btn-primary btn-sm"
                :disabled="!canWrite || retryingId === step.id"
                @click="retry(step)"
              >
                <RefreshCw :size="13" :class="{ spin: retryingId === step.id }" /> 断点重试
              </button>
              <span v-else class="field-help">已完成</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <div v-else class="card empty-state">
      <CheckCircle2 :size="22" style="color: var(--status-ok)" />
      <strong>{{ filter === 'attention' ? '所有持久化执行步骤均已完成' : '暂无执行步骤记录' }}</strong>
      <span>文件写入、旧版清理、目录移动与元数据刮削的断点记录会在此追踪。</span>
    </div>
  </div>
</template>

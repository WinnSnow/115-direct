<script setup lang="ts">
import { AlertTriangle, Check, EyeOff, FolderOutput, RefreshCw, ShieldCheck, Trash2 } from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import { organizeApi } from '../../api/endpoints'
import type { DeletionReview } from '../../api/types'
import DeletePreviewModal, { type DeletePreviewEntry } from '../../components/DeletePreviewModal.vue'
import StatusBadge from '../../components/StatusBadge.vue'
import { canWrite, pushToast, refreshGlobalSummary, reportError } from '../../stores/app'
import { formatDateTime } from '../../utils/format'

const reviews = ref<DeletionReview[]>([])
const loading = ref(false)
const filter = ref<'pending' | 'all'>('pending')
const deleteItems = ref<DeletePreviewEntry[]>([])
const deleteOpen = ref(false)

const filtered = computed(() =>
  filter.value === 'pending' ? reviews.value.filter(r => r.status === 'pending') : reviews.value,
)

async function load() {
  loading.value = true
  try {
    const res = await organizeApi.reviews()
    reviews.value = res.items || []
    void refreshGlobalSummary()
  } catch (err) {
    reportError(err, '读取删除待审队列失败')
  } finally {
    loading.value = false
  }
}

async function resolve(item: DeletionReview, status: 'moved' | 'ignored') {
  try {
    await organizeApi.resolveReview(item.id, status)
    pushToast(status === 'moved' ? '已标记为外部移出' : '已忽略并保留原关联', 'ok')
    await load()
  } catch (err) {
    reportError(err, '更新审核状态失败')
  }
}

async function previewDelete(item: DeletionReview) {
  try {
    const preview = await organizeApi.deletePreview(item.remote_id)
    deleteItems.value = [{ ...preview, title: item.remote_id }]
    deleteOpen.value = true
  } catch (err) {
    reportError(err, '生成删除预览失败')
  }
}

onMounted(() => void load())
</script>

<template>
  <div class="page-stack">
    <div class="callout warn">
      <AlertTriangle :size="16" />
      <span>
        <strong>安全保护原则</strong>：当 115 云端源文件缺失，或成品目录在 Jellyfin/外部被移走删除时，系统仅标记不可用并进入此队列，<strong>永远不会自动删除云端或本地文件</strong>。
      </span>
    </div>

    <div class="toolbar">
      <div class="pill-row">
        <button type="button" class="pill" :class="{ active: filter === 'pending' }" @click="filter = 'pending'">
          仅看待审核 <span class="num">{{ reviews.filter(r => r.status === 'pending').length }}</span>
        </button>
        <button type="button" class="pill" :class="{ active: filter === 'all' }" @click="filter = 'all'">
          全部记录 <span class="num">{{ reviews.length }}</span>
        </button>
      </div>
      <button type="button" class="btn btn-sm" :disabled="loading" @click="load">
        <RefreshCw :size="13" :class="{ spin: loading }" /> 刷新队列
      </button>
    </div>

    <div v-if="filtered.length" class="review-list">
      <article v-for="item in filtered" :key="item.id" class="card card-compact review-card">
        <div class="review-main">
          <div class="review-head">
            <strong class="mono">{{ item.remote_id }}</strong>
            <StatusBadge :status="item.status" />
            <span class="chip mono">{{ item.id }}</span>
          </div>
          <p class="review-reason">{{ item.reason }}</p>
          <small class="field-help num">记录时间：{{ formatDateTime(item.updated_at) }}</small>
        </div>

        <div v-if="item.status === 'pending'" class="page-actions">
          <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="resolve(item, 'ignored')">
            <EyeOff :size="13" /> 忽略并保留
          </button>
          <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="resolve(item, 'moved')">
            <FolderOutput :size="13" /> 标记已移出
          </button>
          <button type="button" class="btn btn-danger btn-sm" :disabled="!canWrite" @click="previewDelete(item)">
            <Trash2 :size="13" /> 明确删除预览
          </button>
        </div>
        <span v-else class="field-help" style="display: inline-flex; align-items: center; gap: 5px">
          <Check :size="14" /> 已处理
        </span>
      </article>
    </div>

    <div v-else class="card empty-state">
      <ShieldCheck :size="24" style="color: var(--status-ok)" />
      <strong>暂无待确认删除项</strong>
      <span>所有云端与本地媒体关联状态一致。</span>
    </div>

    <DeletePreviewModal :open="deleteOpen" :items="deleteItems" @close="deleteOpen = false" @deleted="load" />
  </div>
</template>

<style scoped>
.review-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.review-card {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  flex-wrap: wrap;
}

.review-main {
  display: flex;
  flex-direction: column;
  gap: 6px;
  flex: 1;
  min-width: 240px;
}

.review-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.review-reason {
  font-size: 13px;
  color: var(--text-primary);
}
</style>

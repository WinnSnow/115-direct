<script setup lang="ts">
import { AlertTriangle, Trash2, X } from 'lucide-vue-next'
import { ref } from 'vue'
import { organizeApi } from '../api/endpoints'
import type { DeletePreviewResponse } from '../api/types'
import { pushToast, reportError } from '../stores/app'

export interface DeletePreviewEntry extends DeletePreviewResponse {
  title: string
}

const props = defineProps<{
  open: boolean
  items: DeletePreviewEntry[]
}>()

const emit = defineEmits<{
  close: []
  deleted: []
}>()

const busy = ref(false)

async function confirmDelete() {
  if (!props.items.length || busy.value) return
  busy.value = true
  try {
    for (const item of props.items) {
      await organizeApi.deleteMedia(item.remote_id, item.digest)
    }
    pushToast(`已安全删除 ${props.items.length} 条媒体记录`, 'ok')
    emit('deleted')
    emit('close')
  } catch (err) {
    reportError(err, '执行删除失败')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="open" class="modal-backdrop" @click.self="!busy && emit('close')">
    <div class="modal-panel" role="dialog" aria-modal="true" aria-label="确认删除媒体记录">
      <div class="modal-header">
        <div>
          <span class="page-kicker">SAFE DELETE PREVIEW</span>
          <h2 class="card-title">确认删除媒体记录（{{ items.length }} 项）</h2>
        </div>
        <button type="button" class="btn btn-ghost btn-icon" :disabled="busy" aria-label="关闭" @click="emit('close')">
          <X :size="16" />
        </button>
      </div>
      <div class="modal-body">
        <div class="callout warn">
          <AlertTriangle :size="16" />
          <span>以下为服务端基于当前删除策略生成的联动预览，共享海报/NFO 与 115 接收原件均受引用保护。</span>
        </div>
        <div class="del-list">
          <article v-for="item in items" :key="item.remote_id" class="del-item">
            <div class="del-head">
              <strong>{{ item.title }}</strong>
              <span v-if="item.policy" class="chip">策略：{{ item.policy }}</span>
            </div>
            <div class="field-help mono">成品：{{ item.output || '无本地成品' }}</div>
            <div v-if="item.source" class="field-help mono">待整理源：{{ item.source }}</div>
            <div v-if="item.cloud" class="field-help mono">115 分类文件：{{ item.cloud }}</div>
            <div v-if="item.retained?.length" class="field-help" style="color: var(--status-warn)">
              保留保护：{{ item.retained.join('；') }}
            </div>
            <div v-if="item.assets?.length" class="field-help">关联元数据：{{ item.assets.join('；') }}</div>
          </article>
        </div>
      </div>
      <div class="modal-footer">
        <button type="button" class="btn" :disabled="busy" @click="emit('close')">取消</button>
        <button type="button" class="btn btn-danger-solid" :disabled="busy" @click="confirmDelete">
          <Trash2 :size="14" /> {{ busy ? '删除中…' : '确认删除' }}
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.del-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 360px;
  overflow-y: auto;
}

.del-item {
  padding: 11px 13px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.del-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
</style>

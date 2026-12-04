<script setup lang="ts">
import { ArrowRight, Check, RefreshCw, X } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { filesApi } from '../api/endpoints'
import type { FilePreviewResponse } from '../api/types'
import { pushToast, reportError } from '../stores/app'

export type FileOpAction = 'mkdir' | 'rename' | 'move' | 'copy' | 'delete'

export interface FileOpRequest {
  scope: '115' | 'output' | 'pending'
  action: FileOpAction
  paths: string[]
  label: string
}

const props = defineProps<{
  request: FileOpRequest | null
}>()

const emit = defineEmits<{
  close: []
  done: []
}>()

const targetInput = ref('')
const preview = ref<FilePreviewResponse | null>(null)
const busy = ref(false)

const actionLabel = computed(() => {
  const map: Record<FileOpAction, string> = {
    mkdir: '新建目录',
    rename: '重命名',
    move: '移动到',
    copy: '复制到',
    delete: '删除',
  }
  return props.request ? map[props.request.action] : ''
})

watch(
  () => props.request,
  () => {
    targetInput.value = ''
    preview.value = null
  },
)

watch(targetInput, () => {
  preview.value = null
})

function buildPathsAndTarget() {
  const req = props.request!
  if (req.scope !== '115' && req.action === 'mkdir') {
    const base = req.paths[0] ? `${req.paths[0].replace(/\/+$/, '')}/${targetInput.value.trim()}` : targetInput.value.trim()
    return { paths: [base], target: '' }
  }
  return { paths: req.paths, target: targetInput.value.trim() }
}

async function runPreview() {
  if (!props.request) return
  if (props.request.action !== 'delete' && !targetInput.value.trim()) {
    pushToast('请填写目标名称或路径', 'warn')
    return
  }
  busy.value = true
  try {
    const { paths, target } = buildPathsAndTarget()
    preview.value = await filesApi.previewOp({
      scope: props.request.scope,
      action: props.request.action,
      paths,
      target,
    })
  } catch (err) {
    preview.value = null
    reportError(err, '生成操作预览失败')
  } finally {
    busy.value = false
  }
}

async function runExecute() {
  if (!props.request || !preview.value) return
  busy.value = true
  try {
    const { paths, target } = buildPathsAndTarget()
    await filesApi.executeOp({
      scope: props.request.scope,
      action: props.request.action,
      paths,
      target,
      digest: preview.value.digest,
    })
    pushToast(`${actionLabel.value}操作已完成`, 'ok')
    emit('done')
    emit('close')
  } catch (err) {
    reportError(err, '执行文件操作失败')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="request" class="modal-backdrop" @click.self="!busy && emit('close')">
    <div class="modal-panel" role="dialog" aria-modal="true" :aria-label="actionLabel">
      <div class="modal-header">
        <div>
          <span class="page-kicker">SAFE FILE OPERATION</span>
          <h2 class="card-title">{{ actionLabel }}</h2>
          <p class="card-desc">
            操作范围：{{ request.scope === '115' ? '115 网盘' : request.scope === 'pending' ? '本地·待整理 STRM' : '本地·刮削成品' }} · 对象：{{ request.label }}
          </p>
        </div>
        <button type="button" class="btn btn-ghost btn-icon" :disabled="busy" @click="emit('close')">
          <X :size="16" />
        </button>
      </div>
      <div class="modal-body">
        <p class="field-help">
          {{
            request.scope === '115'
              ? '115 变更操作限定在分类目录内（新建目录除外），且会先生成范围预览摘要再确认执行。'
              : '本地文件操作仅允许影响系统管理的关联对象，未关联用户文件受保护。'
          }}
        </p>

        <label v-if="request.action !== 'delete'" class="field">
          <span class="field-label">
            {{
              request.action === 'mkdir'
                ? '新目录名称'
                : request.action === 'rename'
                  ? '新名称'
                  : request.scope === '115'
                    ? '目标目录 CID'
                    : '目标相对目录路径'
            }}
          </span>
          <input
            v-model="targetInput"
            class="input mono"
            :placeholder="request.action === 'mkdir' ? '例如：动画电影' : request.scope === '115' ? '输入目标目录 CID' : '例如：电影/华语电影'"
            @keyup.enter="runPreview"
          />
        </label>

        <div v-if="preview" class="preview-box">
          <strong>变更预览（共 {{ preview.changes?.length || 0 }} 项）</strong>
          <div v-for="(c, idx) in preview.changes || []" :key="idx" class="preview-line mono">
            <span>{{ c.source || '-' }}</span>
            <ArrowRight :size="13" style="color: var(--accent); flex-shrink: 0" />
            <span>{{ c.target || c.name || '删除' }}</span>
          </div>
          <div v-if="preview.affected?.length" class="field-help">
            受影响关联记录：{{ preview.affected.length }} 条（将同步维护媒体台账与播放 ID）
          </div>
        </div>
      </div>
      <div class="modal-footer">
        <button type="button" class="btn" :disabled="busy" @click="emit('close')">取消</button>
        <button v-if="!preview" type="button" class="btn btn-primary" :disabled="busy" @click="runPreview">
          <RefreshCw :size="14" :class="{ spin: busy }" /> 预览范围
        </button>
        <button
          v-else
          type="button"
          class="btn"
          :class="request.action === 'delete' ? 'btn-danger-solid' : 'btn-primary'"
          :disabled="busy"
          @click="runExecute"
        >
          <Check :size="14" /> 确认执行
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.preview-box {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--accent-border);
  background: var(--bg-inset);
}

.preview-line {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  flex-wrap: wrap;
}
</style>

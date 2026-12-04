<script setup lang="ts">
import { Check, Copy } from 'lucide-vue-next'
import { ref } from 'vue'
import { copyToClipboard } from '../utils/format'
import { pushToast } from '../stores/app'

const props = defineProps<{
  value?: string
  placeholder?: string
  copyable?: boolean
}>()

const copied = ref(false)

async function handleCopy() {
  if (!props.value) return
  if (await copyToClipboard(props.value)) {
    copied.value = true
    pushToast('路径已复制到剪贴板', 'info', 1800)
    window.setTimeout(() => (copied.value = false), 1500)
  }
}
</script>

<template>
  <span class="path-box" :title="value || placeholder">
    <span>{{ value || placeholder || '-' }}</span>
    <button
      v-if="copyable && value"
      type="button"
      class="path-copy-btn"
      title="复制"
      @click.stop="handleCopy"
    >
      <Check v-if="copied" :size="12" />
      <Copy v-else :size="12" />
    </button>
  </span>
</template>

<style scoped>
.path-copy-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--text-muted);
  flex-shrink: 0;
}
.path-copy-btn:hover {
  background: var(--bg-elevated);
  color: var(--accent);
}
</style>

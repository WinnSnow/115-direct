<script setup lang="ts">
import { AlertCircle, AlertTriangle, CheckCircle2, Info, X } from 'lucide-vue-next'
import { appStore, dismissToast } from '../stores/app'
</script>

<template>
  <div class="toast-stack" aria-live="polite" role="status">
    <TransitionGroup name="toast-fade">
      <div v-for="item in appStore.toasts" :key="item.id" class="toast-item" :class="item.tone">
        <CheckCircle2 v-if="item.tone === 'ok'" :size="16" />
        <AlertCircle v-else-if="item.tone === 'danger'" :size="16" />
        <AlertTriangle v-else-if="item.tone === 'warn'" :size="16" />
        <Info v-else :size="16" />
        <span class="toast-msg">{{ item.message }}</span>
        <button type="button" class="toast-close" aria-label="关闭通知" @click="dismissToast(item.id)">
          <X :size="14" />
        </button>
      </div>
    </TransitionGroup>
  </div>
</template>

<style scoped>
.toast-stack {
  position: fixed;
  z-index: 120;
  right: 20px;
  bottom: 20px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-width: min(420px, calc(100vw - 24px));
  pointer-events: none;
}

.toast-item {
  pointer-events: auto;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 11px 15px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-glass);
  background: var(--bg-surface-solid);
  backdrop-filter: var(--glass-blur);
  color: var(--text-primary);
  box-shadow: var(--shadow-md);
  font-size: 13px;
  font-weight: 550;
}

.toast-item.ok {
  border-color: var(--accent-border);
}
.toast-item.ok > svg { color: var(--status-ok); flex-shrink: 0; }

.toast-item.danger {
  border-color: rgba(248, 113, 113, 0.45);
}
.toast-item.danger > svg { color: var(--status-danger); flex-shrink: 0; }

.toast-item.warn {
  border-color: rgba(245, 158, 11, 0.45);
}
.toast-item.warn > svg { color: var(--status-warn); flex-shrink: 0; }

.toast-item.info > svg { color: var(--status-info); flex-shrink: 0; }

.toast-msg {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}

.toast-close {
  border: 0;
  background: transparent;
  color: var(--text-muted);
  display: inline-flex;
  padding: 2px;
  border-radius: 4px;
}

.toast-close:hover {
  color: var(--text-primary);
  background: var(--bg-elevated);
}

.toast-fade-enter-active,
.toast-fade-leave-active {
  transition: opacity 0.2s ease, transform 0.2s ease;
}
.toast-fade-enter-from,
.toast-fade-leave-to {
  opacity: 0;
  transform: translateY(8px);
}

@media (max-width: 768px) {
  .toast-stack {
    left: 12px;
    right: 12px;
    bottom: 74px;
    max-width: none;
  }
}
</style>

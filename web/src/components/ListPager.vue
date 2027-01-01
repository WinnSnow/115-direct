<script setup lang="ts">
import { computed } from 'vue'
import { ChevronsLeft, ChevronsRight } from 'lucide-vue-next'

const props = defineProps<{ total: number; page: number; size: number; disabled?: boolean }>()
const emit = defineEmits<{ change: [page: number, size: number] }>()
const pages = computed(() => Math.max(1, Math.ceil(props.total / props.size)))

function jump(e: Event) {
  const input = e.target as HTMLInputElement
  const n = input.valueAsNumber
  const next = Number.isInteger(n) ? Math.min(pages.value, Math.max(1, n)) : props.page
  input.value = String(next)
  if (next !== props.page) emit('change', next, props.size)
}
</script>

<template>
  <nav v-if="total > 25" class="pagination list-pager" aria-label="分页">
    <span class="num">{{ (page - 1) * size + 1 }}–{{ Math.min(total, page * size) }} / 共 {{ total }} 项</span>
    <label>每页
      <select class="select" :value="size" :disabled="disabled" @change="emit('change', 1, Number(($event.target as HTMLSelectElement).value))">
        <option v-for="n in [25, 50, 100]" :key="n" :value="n">{{ n }}</option>
      </select>
    </label>
    <div class="pagination-controls">
      <button type="button" class="btn btn-sm btn-icon" aria-label="首页" :disabled="disabled || page <= 1" @click="emit('change', 1, size)"><ChevronsLeft :size="15" /></button>
      <button type="button" class="btn btn-sm" :disabled="disabled || page <= 1" @click="emit('change', page - 1, size)">上一页</button>
      <label class="num">
        <input class="input" type="number" min="1" :max="pages" :value="page" :disabled="disabled"
          aria-label="跳转页码" @change="jump" @keydown.enter.prevent="($event.target as HTMLInputElement).blur()" /> / {{ pages }} 页
      </label>
      <button type="button" class="btn btn-sm" :disabled="disabled || page >= pages" @click="emit('change', page + 1, size)">下一页</button>
      <button type="button" class="btn btn-sm btn-icon" aria-label="末页" :disabled="disabled || page >= pages" @click="emit('change', pages, size)"><ChevronsRight :size="15" /></button>
    </div>
  </nav>
</template>

<style scoped>
.list-pager { gap: 8px; }
label, .pagination-controls { display: flex; align-items: center; gap: 5px; white-space: nowrap; }
.pagination-controls { margin-left: auto; flex-wrap: wrap; justify-content: center; }
.select, .input { width: 66px; min-height: 30px; padding: 3px 6px; font-size: 12px; }
.input { width: 50px; text-align: center; appearance: textfield; }
.input::-webkit-inner-spin-button { appearance: none; }
@media (max-width: 540px) {
  .pagination-controls { width: 100%; gap: 4px; }
  .btn { padding-inline: 6px; }
}
</style>

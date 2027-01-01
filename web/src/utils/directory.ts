import { computed, ref, watch, type Ref } from 'vue'

const collator = new Intl.Collator('zh-CN', { numeric: true, sensitivity: 'base' })

// Sort and search the complete directory before slicing. Filenames are
// not necessarily zero-padded (S01E99 must precede S01E100).
export function useDirectoryPage<T extends { name: string; directory: boolean }>(entries: Ref<T[]>) {
  const page = ref(1)
  const size = ref(50)
  const filterText = ref('')
  const sorted = computed(() => [...entries.value].sort((a, b) =>
    Number(b.directory) - Number(a.directory) || collator.compare(a.name, b.name),
  ))
  const filtered = computed(() => {
    const q = filterText.value.trim().toLowerCase()
    return q ? sorted.value.filter(e => e.name.toLowerCase().includes(q)) : sorted.value
  })
  const rows = computed(() => filtered.value.slice((page.value - 1) * size.value, page.value * size.value))

  function change(next: number, limit: number) {
    size.value = limit
    page.value = Math.max(1, Math.min(next, Math.ceil(filtered.value.length / limit)))
  }
  function reset() {
    filterText.value = ''
    page.value = 1
  }
  watch(filterText, () => { page.value = 1 })
  watch(() => filtered.value.length, () => change(page.value, size.value))
  return { page, size, filterText, filtered, rows, change, reset }
}

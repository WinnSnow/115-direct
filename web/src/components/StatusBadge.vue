<script setup lang="ts">
import { computed } from 'vue'
import { statusLabel, statusTone, type BadgeTone } from '../utils/format'

const props = defineProps<{
  status?: string
  label?: string
  tone?: BadgeTone
}>()

const resolvedTone = computed<BadgeTone>(() => props.tone || statusTone(props.status))
const resolvedLabel = computed(() => props.label || statusLabel(props.status))
</script>

<template>
  <span class="badge" :class="resolvedTone">
    <span class="badge-dot" aria-hidden="true"></span>
    {{ resolvedLabel }}
  </span>
</template>

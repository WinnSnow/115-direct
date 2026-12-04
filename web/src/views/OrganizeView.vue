<script setup lang="ts">
import { Layers, ShieldAlert, WandSparkles } from 'lucide-vue-next'
import { computed } from 'vue'
import { navigateTo, route, type OrganizeTab } from '../router'
import { appStore } from '../stores/app'
import DeletionReviewsTab from './organize/DeletionReviewsTab.vue'
import ExecutionsTab from './organize/ExecutionsTab.vue'
import OrganizeRecordsTab from './organize/OrganizeRecordsTab.vue'

const activeTab = computed<OrganizeTab>(() => {
  if (route.sub === 'reviews' || route.sub === 'executions') return route.sub
  return 'records'
})

function switchTab(tab: OrganizeTab) {
  navigateTo('organize', tab)
}
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div class="page-header-copy">
        <span class="page-kicker">MEDIA ORGANIZATION</span>
        <h1 class="page-title">媒体整理与安全审核</h1>
        <p class="page-subtitle">精细化 TMDB 识别、季集纠错、删除保护审核与持久化执行步断点重试。</p>
      </div>
      <div class="tab-bar" role="tablist">
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'records' }" @click="switchTab('records')">
          <WandSparkles :size="14" /> 整理记录
          <span v-if="appStore.badges.waitingMatch > 0" class="tab-count num">{{ appStore.badges.waitingMatch }}</span>
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'reviews' }" @click="switchTab('reviews')">
          <ShieldAlert :size="14" /> 删除待审
          <span v-if="appStore.badges.pendingReviews > 0" class="tab-count num">{{ appStore.badges.pendingReviews }}</span>
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'executions' }" @click="switchTab('executions')">
          <Layers :size="14" /> 执行步骤
          <span v-if="appStore.badges.failedExecutions > 0" class="tab-count num">{{ appStore.badges.failedExecutions }}</span>
        </button>
      </div>
    </div>

    <OrganizeRecordsTab v-if="activeTab === 'records'" />
    <DeletionReviewsTab v-else-if="activeTab === 'reviews'" />
    <ExecutionsTab v-else />
  </div>
</template>

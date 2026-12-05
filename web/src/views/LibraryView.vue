<script setup lang="ts">
import { AlertTriangle, FolderTree, Layers, ShieldAlert, WandSparkles } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import { navigateTo, route, type LibraryTab } from '../router'
import { appStore } from '../stores/app'
import FilesView from './FilesView.vue'
import DeletionReviewsTab from './organize/DeletionReviewsTab.vue'
import ExecutionsTab from './organize/ExecutionsTab.vue'
import OrganizeRecordsTab from './organize/OrganizeRecordsTab.vue'

const activeTab = computed<LibraryTab>(() => {
  if (route.sub === 'files' || route.sub === 'attention') return route.sub
  return 'records'
})

const attentionPanel = ref<'executions' | 'reviews'>(
  appStore.badges.failedExecutions === 0 && appStore.badges.pendingReviews > 0 ? 'reviews' : 'executions',
)

const totalAttention = computed(
  () => appStore.badges.waitingMatch + appStore.badges.failedExecutions + appStore.badges.pendingReviews,
)

function switchTab(tab: LibraryTab) {
  navigateTo('library', tab)
}
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div class="page-header-copy">
        <span class="page-kicker">MEDIA LIBRARY &amp; ORGANIZATION</span>
        <h1 class="page-title">媒体库与整理</h1>
        <p class="page-subtitle">一站式查看入库整理记录、全宽管理成品/待整理/115 目录，并集中清零异常重试与删除审核。</p>
      </div>
      <div class="tab-bar" role="tablist">
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'records' }" @click="switchTab('records')">
          <WandSparkles :size="14" /> 整理记录
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'files' }" @click="switchTab('files')">
          <FolderTree :size="14" /> 目录文件
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'attention' }" @click="switchTab('attention')">
          <ShieldAlert :size="14" /> 待办与审核
          <span v-if="totalAttention > 0" class="tab-count num">{{ totalAttention }}</span>
        </button>
      </div>
    </div>

    <OrganizeRecordsTab v-if="activeTab === 'records'" />

    <FilesView v-else-if="activeTab === 'files'" mode="browser" />

    <!-- Unified Attention & Audit Workspace -->
    <div v-else class="page-stack">
      <div v-if="appStore.badges.waitingMatch > 0" class="callout warn" style="justify-content: space-between; align-items: center">
        <span style="display: inline-flex; align-items: center; gap: 8px">
          <AlertTriangle :size="16" />
          当前有 <strong>{{ appStore.badges.waitingMatch }}</strong> 个转存任务存在 TMDB 歧义，等待手工确认匹配（也可在企业微信直接回复编号确认）。
        </span>
        <button type="button" class="btn btn-primary btn-sm" @click="navigateTo('ingest', 'transfers')">
          前往确认匹配 →
        </button>
      </div>

      <div class="toolbar">
        <div class="pill-row">
          <button
            type="button"
            class="pill"
            :class="{ active: attentionPanel === 'executions' }"
            @click="attentionPanel = 'executions'"
          >
            <Layers :size="13" /> 执行步骤重试
            <span v-if="appStore.badges.failedExecutions > 0" class="num">({{ appStore.badges.failedExecutions }})</span>
          </button>
          <button
            type="button"
            class="pill"
            :class="{ active: attentionPanel === 'reviews' }"
            @click="attentionPanel = 'reviews'"
          >
            <ShieldAlert :size="13" /> 删除保护待审
            <span v-if="appStore.badges.pendingReviews > 0" class="num">({{ appStore.badges.pendingReviews }})</span>
          </button>
        </div>
      </div>

      <ExecutionsTab v-if="attentionPanel === 'executions'" />
      <DeletionReviewsTab v-else />
    </div>
  </div>
</template>

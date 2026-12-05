<script setup lang="ts">
import { ArrowDownToLine, Magnet, RefreshCw, Rss, Upload } from 'lucide-vue-next'
import { computed } from 'vue'
import { navigateTo, route, type IngestTab } from '../router'
import { appStore } from '../stores/app'
import OfflineTab from './ingest/OfflineTab.vue'
import SubscriptionsTab from './ingest/SubscriptionsTab.vue'
import SyncTab from './ingest/SyncTab.vue'
import TransfersTab from './ingest/TransfersTab.vue'
import UploadsTab from './ingest/UploadsTab.vue'

const activeTab = computed<IngestTab>(() => {
  if (route.sub === 'subscriptions' || route.sub === 'offline' || route.sub === 'uploads' || route.sub === 'sync') return route.sub
  return 'transfers'
})

function switchTab(tab: IngestTab) {
  navigateTo('ingest', tab)
}
</script>

<template>
  <div class="page-stack">
    <div class="page-header">
      <div class="page-header-copy">
        <span class="page-kicker">INGEST & SUBSCRIPTIONS</span>
        <h1 class="page-title">入库与追更</h1>
        <p class="page-subtitle">统一管理 115 分享转存与历史归档、连载追更订阅、磁力/ED2K 离线下载、本地断点上传监控与媒体库手动同步。</p>
      </div>
      <div class="tab-bar" role="tablist">
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'transfers' }" @click="switchTab('transfers')">
          <ArrowDownToLine :size="14" /> 分享转存
          <span v-if="appStore.badges.activeIngest > 0" class="tab-count num">{{ appStore.badges.activeIngest }}</span>
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'subscriptions' }" @click="switchTab('subscriptions')">
          <Rss :size="14" /> 追更订阅
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'offline' }" @click="switchTab('offline')">
          <Magnet :size="14" /> 离线下载
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'uploads' }" @click="switchTab('uploads')">
          <Upload :size="14" /> 本地上传
        </button>
        <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'sync' }" @click="switchTab('sync')">
          <RefreshCw :size="14" :class="{ spin: appStore.sync.running }" /> 媒体同步
        </button>
      </div>
    </div>

    <TransfersTab v-if="activeTab === 'transfers'" />
    <SubscriptionsTab v-else-if="activeTab === 'subscriptions'" />
    <OfflineTab v-else-if="activeTab === 'offline'" />
    <UploadsTab v-else-if="activeTab === 'uploads'" />
    <SyncTab v-else />
  </div>
</template>

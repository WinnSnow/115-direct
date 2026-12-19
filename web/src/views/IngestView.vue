<script setup lang="ts">
import { ArrowDownToLine, Download, Magnet, RefreshCw, Rss, Upload } from 'lucide-vue-next'
import { computed } from 'vue'
import { navigateTo, route, type IngestTab } from '../router'
import { appStore } from '../stores/app'
import OfflineTab from './ingest/OfflineTab.vue'
import QBitTab from './ingest/QBitTab.vue'
import SubscriptionsTab from './ingest/SubscriptionsTab.vue'
import SyncTab from './ingest/SyncTab.vue'
import TransfersTab from './ingest/TransfersTab.vue'
import UploadsTab from './ingest/UploadsTab.vue'

const activeTab = computed<IngestTab>(() => {
  if (
    route.sub === 'subscriptions' ||
    route.sub === 'offline' ||
    route.sub === 'qbit' ||
    route.sub === 'uploads' ||
    route.sub === 'sync'
  ) {
    return route.sub
  }
  return 'transfers'
})

function switchTab(tab: IngestTab) {
  navigateTo('ingest', tab)
}
</script>

<template>
  <div class="page-stack">
    <section class="module-hero tone-blue">
      <div class="module-hero-row ingest-hero-row">
        <div class="module-hero-brand">
          <span class="module-emblem blue" aria-hidden="true"><ArrowDownToLine :size="18" /></span>
          <div class="module-hero-copy">
            <h1 class="module-hero-title">入库与追更</h1>
          </div>
        </div>
        <div class="tab-bar" role="tablist">
          <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'transfers' }" title="分享转存" @click="switchTab('transfers')">
            <ArrowDownToLine :size="14" /> 转存
            <span v-if="appStore.badges.activeIngest > 0" class="tab-count num">{{ appStore.badges.activeIngest }}</span>
          </button>
          <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'subscriptions' }" title="追更订阅" @click="switchTab('subscriptions')">
            <Rss :size="14" /> 追更
          </button>
          <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'offline' }" title="离线下载" @click="switchTab('offline')">
            <Magnet :size="14" /> 离线
          </button>
          <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'qbit' }" title="qB 下载" @click="switchTab('qbit')">
            <Download :size="14" /> qB
          </button>
          <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'uploads' }" title="本地上传" @click="switchTab('uploads')">
            <Upload :size="14" /> 上传
          </button>
          <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'sync' }" title="媒体同步" @click="switchTab('sync')">
            <RefreshCw :size="14" :class="{ spin: appStore.sync.running }" /> 同步
          </button>
        </div>
      </div>
    </section>

    <TransfersTab v-if="activeTab === 'transfers'" />
    <SubscriptionsTab v-else-if="activeTab === 'subscriptions'" />
    <OfflineTab v-else-if="activeTab === 'offline'" />
    <QBitTab v-else-if="activeTab === 'qbit'" />
    <UploadsTab v-else-if="activeTab === 'uploads'" />
    <SyncTab v-else />
  </div>
</template>

<style scoped>
.ingest-hero-row {
  flex-wrap: nowrap;
}

.ingest-hero-row .tab-bar {
  flex-shrink: 0;
}

@media (max-width: 1120px) {
  .ingest-hero-row {
    flex-wrap: wrap;
  }
}
</style>

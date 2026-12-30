<script setup lang="ts">
import { Cloud, LoaderCircle } from 'lucide-vue-next'
import { defineAsyncComponent, onBeforeUnmount, onMounted } from 'vue'
import AppShell from './components/AppShell.vue'
import ChangePasswordModal from './components/ChangePasswordModal.vue'
import CommandPaletteModal from './components/CommandPaletteModal.vue'
import DirectoryPickerModal from './components/DirectoryPickerModal.vue'
import LiveLogDrawer from './components/LiveLogDrawer.vue'
import ToastStack from './components/ToastStack.vue'
import { route } from './router'
import { appStore, refreshGlobalSummary, restoreSession } from './stores/app'
import DashboardView from './views/DashboardView.vue'
import DesignDemoView from './views/DesignDemoView.vue'
import DiscoverView from './views/DiscoverView.vue'
import IngestView from './views/IngestView.vue'
import LibraryView from './views/LibraryView.vue'
import LoginView from './views/LoginView.vue'
import ObservabilityView from './views/ObservabilityView.vue'
import PoliciesView from './views/PoliciesView.vue'
import SearchView from './views/SearchView.vue'
import SettingsView from './views/SettingsView.vue'

const SourcesView = defineAsyncComponent(() => import('./views/SourcesView.vue'))
let pollTimer = 0

onMounted(() => {
  void restoreSession()
  pollTimer = window.setInterval(() => {
    if (appStore.session.authenticated && !document.hidden) {
      void refreshGlobalSummary()
    }
  }, 15_000)
})

onBeforeUnmount(() => {
  window.clearInterval(pollTimer)
})
</script>

<template>
  <DesignDemoView v-if="route.section === 'demo'" />

  <div v-else-if="!appStore.initialized" class="boot-screen">
    <div class="boot-card">
      <span class="boot-mark"><Cloud :size="22" /></span>
      <LoaderCircle :size="20" class="spin" />
      <span>正在连接 115 Direct 控制台…</span>
    </div>
  </div>

  <LoginView v-else-if="!appStore.session.authenticated" />

  <AppShell v-else>
    <DashboardView v-if="route.section === 'dashboard'" />
    <DiscoverView v-else-if="route.section === 'discover'" />
    <SearchView v-else-if="route.section === 'search'" />
    <IngestView v-else-if="route.section === 'ingest'" />
    <LibraryView v-else-if="route.section === 'library'" />
    <SourcesView v-else-if="route.section === 'sources'" />
    <PoliciesView v-else-if="route.section === 'policies'" />
    <ObservabilityView v-else-if="route.section === 'observability'" />
    <SettingsView v-else-if="route.section === 'settings'" />
  </AppShell>

  <ToastStack />
  <DirectoryPickerModal />
  <ChangePasswordModal />
  <LiveLogDrawer />
  <CommandPaletteModal />
</template>

<style scoped>
.boot-screen {
  min-height: 100vh;
  display: grid;
  place-items: center;
  background: var(--bg-canvas);
  color: var(--text-secondary);
}

.boot-card {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 16px 22px;
  border-radius: var(--radius-lg);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  font-size: 13px;
  font-weight: 600;
}

.boot-mark {
  width: 34px;
  height: 34px;
  border-radius: 9px;
  display: grid;
  place-items: center;
  background: var(--accent);
  color: var(--text-inverse);
}
</style>

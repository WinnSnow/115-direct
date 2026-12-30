<script setup lang="ts">
import {
  Archive,
  Activity,
  Cloud,
  Download,
  Film,
  FolderTree,
  GitMerge,
  Globe,
  KeyRound,
  MessageSquare,
  Send,
  Settings,
  Tv,
  Users,
} from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { navigateTo, route, type SettingsTab } from '../router'
import { appStore, isAdmin } from '../stores/app'
import SettingsAdvancedTab from './settings/SettingsAdvancedTab.vue'
import SettingsBackupTab from './settings/SettingsBackupTab.vue'
import SettingsCMSTab from './settings/SettingsCMSTab.vue'
import SettingsCMSSyncTab from './settings/SettingsCMSSyncTab.vue'
import SettingsDirectoriesTab from './settings/SettingsDirectoriesTab.vue'
import SettingsJellyfinTab from './settings/SettingsJellyfinTab.vue'
import SettingsPlaybackPlugin from './settings/SettingsPlaybackPlugin.vue'
import SettingsPanTab from './settings/SettingsPanTab.vue'
import SettingsQBTab from './settings/SettingsQBTab.vue'
import SettingsTMDBTab from './settings/SettingsTMDBTab.vue'
import SettingsUsersTab from './settings/SettingsUsersTab.vue'
import SettingsWeComTab from './settings/SettingsWeComTab.vue'

interface SettingsNavItem {
  id: SettingsTab
  label: string
  adminOnly?: boolean
}

const navItems: SettingsNavItem[] = [
  { id: 'pan', label: '115 与目录' },
  { id: 'qbit', label: 'qB 下载器' },
  { id: 'cms-sync', label: 'CMS 自动同步', adminOnly: true },
  { id: 'jellyfin', label: 'Jellyfin 与 302' },
  { id: 'tmdb', label: 'TMDB 与缓存' },
  { id: 'wecom', label: '企业微信与告警' },
  { id: 'system', label: '网络与系统' },
  { id: 'users', label: '用户与权限', adminOnly: true },
]

const visibleNavItems = computed(() => navItems.filter(item => !item.adminOnly || isAdmin.value))

const activeTab = computed<SettingsTab>(() => {
  const valid = visibleNavItems.value.map(i => i.id)
  return valid.includes(route.sub as SettingsTab) ? (route.sub as SettingsTab) : 'pan'
})
const showProbes = computed(() => isAdmin.value && route.query.panel === 'probes')

const panSub = ref<'account' | 'directories'>(route.query.panel === 'directories' ? 'directories' : 'account')
const systemSub = ref<'network' | 'backup' | 'cms'>(
  route.query.panel === 'cms' ? 'cms' : route.query.panel === 'backup' ? 'backup' : 'network',
)

watch(
  () => [route.sub, route.query.panel] as const,
  ([sub, panel]) => {
    if (sub === 'pan' && panel === 'directories') panSub.value = 'directories'
    else if (sub === 'pan' && panel === 'account') panSub.value = 'account'
    if (sub === 'system' && (panel === 'cms' || panel === 'backup' || panel === 'network')) {
      systemSub.value = panel
    }
  },
)

function iconFor(id: SettingsTab) {
  const map = {
    pan: Cloud,
    qbit: Download,
    'cms-sync': Send,
    jellyfin: Tv,
    tmdb: Film,
    wecom: MessageSquare,
    system: Globe,
    users: Users,
  }
  return map[id]
}
</script>

<template>
  <div class="page-stack">
    <section class="module-hero tone-slate">
      <div class="module-hero-row">
        <div class="module-hero-brand">
          <span class="module-emblem slate" aria-hidden="true"><Settings :size="18" /></span>
          <div class="module-hero-copy">
            <h1 class="module-hero-title">系统设置与集成中心</h1>
            <p class="module-hero-sub">统一管理 115 账号与目录、qB 下载器、CMS 自动同步、Jellyfin 302、TMDB 缓存、企业微信告警、网络备份与用户权限。</p>
          </div>
        </div>
      </div>

      <div class="tab-bar settings-tab-bar" role="tablist" aria-label="设置分类">
        <button
          v-for="item in visibleNavItems"
          :key="item.id"
          type="button"
          role="tab"
          class="tab-btn"
          :class="{ active: activeTab === item.id }"
          @click="navigateTo('settings', item.id)"
        >
          <component :is="iconFor(item.id)" :size="14" />
          <span>{{ item.label }}</span>
          <span
            v-if="item.id === 'pan' && appStore.pan.connected !== null"
            class="tab-live-dot"
            :class="appStore.pan.connected ? 'ok' : 'danger'"
            :title="appStore.pan.connected ? '115 已连接' : '115 未连接'"
          ></span>
        </button>
      </div>
    </section>

    <!-- 1. 115 Account & Directories -->
    <div v-if="activeTab === 'pan'" class="settings-panel-stack">
      <div class="toolbar">
        <div class="sub-seg-bar" role="tablist" aria-label="115 与目录分组">
          <button
            type="button"
            role="tab"
            class="sub-seg-btn"
            :class="{ active: panSub === 'account' }"
            @click="panSub = 'account'"
          >
            <KeyRound :size="13" /> 115 账号、OAuth 与防风控
          </button>
          <button
            type="button"
            role="tab"
            class="sub-seg-btn"
            :class="{ active: panSub === 'directories' }"
            @click="panSub = 'directories'"
          >
            <FolderTree :size="13" /> 云端目录与本地挂载路径
          </button>
        </div>
      </div>
      <SettingsPanTab v-if="panSub === 'account'" />
      <SettingsDirectoriesTab v-else />
    </div>

    <!-- 2. qBittorrent Downloader -->
    <SettingsQBTab v-else-if="activeTab === 'qbit'" />

    <SettingsCMSSyncTab v-else-if="activeTab === 'cms-sync'" />

    <!-- 3. Jellyfin & 302 -->
    <div v-else-if="activeTab === 'jellyfin'" class="settings-panel-stack">
      <div v-if="isAdmin" class="toolbar">
        <div class="sub-seg-bar" role="group" aria-label="Jellyfin 设置分组">
          <button type="button" class="sub-seg-btn" :class="{ active: !showProbes }" :aria-pressed="!showProbes"
            @click="navigateTo('settings', 'jellyfin')">
            <Tv :size="14" /> 连接与 302
          </button>
          <button type="button" class="sub-seg-btn" :class="{ active: showProbes }" :aria-pressed="showProbes"
            @click="navigateTo('settings', 'jellyfin', { panel: 'probes' })">
            <Activity :size="14" /> 播放探测
          </button>
        </div>
      </div>
      <SettingsPlaybackPlugin v-if="showProbes" />
      <SettingsJellyfinTab v-else />
    </div>

    <!-- 3. TMDB & Cache -->
    <SettingsTMDBTab v-else-if="activeTab === 'tmdb'" />

    <!-- 4. WeCom & Alerts -->
    <SettingsWeComTab v-else-if="activeTab === 'wecom'" />

    <!-- 5. Network, Backup & CMS Migration -->
    <div v-else-if="activeTab === 'system'" class="settings-panel-stack">
      <div class="toolbar">
        <div class="sub-seg-bar" role="tablist" aria-label="网络与系统分组">
          <button
            type="button"
            role="tab"
            class="sub-seg-btn"
            :class="{ active: systemSub === 'network' }"
            @click="systemSub = 'network'"
          >
            <Globe :size="13" /> 出站代理与日志留存
          </button>
          <button
            type="button"
            role="tab"
            class="sub-seg-btn"
            :class="{ active: systemSub === 'backup' }"
            @click="systemSub = 'backup'"
          >
            <Archive :size="13" /> 数据备份与快照
          </button>
          <button
            type="button"
            role="tab"
            class="sub-seg-btn"
            :class="{ active: systemSub === 'cms' }"
            @click="systemSub = 'cms'"
          >
            <GitMerge :size="13" /> CMS 兼容与无损迁移
          </button>
        </div>
      </div>
      <SettingsAdvancedTab v-if="systemSub === 'network'" />
      <SettingsBackupTab v-else-if="systemSub === 'backup'" />
      <SettingsCMSTab v-else />
    </div>

    <!-- 6. Users & RBAC -->
    <SettingsUsersTab v-else />
  </div>
</template>

<style scoped>
.settings-tab-bar {
  align-self: flex-start;
}

@media (max-width: 580px) {
  .settings-tab-bar .tab-btn { padding: 0 8px; gap: 5px; font-size: 12px; }
}

.settings-panel-stack {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.tab-live-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
}

.tab-live-dot.ok {
  background: var(--status-ok);
  box-shadow: 0 0 6px rgba(16, 185, 129, 0.7);
}

.tab-live-dot.danger {
  background: var(--status-danger);
  box-shadow: 0 0 6px rgba(239, 68, 68, 0.7);
}

.tab-btn.active .tab-live-dot.ok {
  background: #6ee7b7;
  box-shadow: 0 0 6px rgba(110, 231, 183, 0.9);
}

.tab-btn.active .tab-live-dot.danger {
  background: #fca5a5;
}
</style>

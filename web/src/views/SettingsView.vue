<script setup lang="ts">
import {
  Cloud,
  Film,
  FolderCog,
  GitMerge,
  Globe,
  MessageSquare,
  Tv,
  Upload,
  Users,
} from 'lucide-vue-next'
import { computed } from 'vue'
import { navigateTo, route, type SettingsTab } from '../router'
import { isAdmin } from '../stores/app'
import SettingsAdvancedTab from './settings/SettingsAdvancedTab.vue'
import SettingsCMSTab from './settings/SettingsCMSTab.vue'
import SettingsDirectoriesTab from './settings/SettingsDirectoriesTab.vue'
import SettingsJellyfinTab from './settings/SettingsJellyfinTab.vue'
import SettingsPanTab from './settings/SettingsPanTab.vue'
import SettingsTMDBTab from './settings/SettingsTMDBTab.vue'
import SettingsUploadsTab from './settings/SettingsUploadsTab.vue'
import SettingsUsersTab from './settings/SettingsUsersTab.vue'
import SettingsWeComTab from './settings/SettingsWeComTab.vue'

interface SettingsNavItem {
  id: SettingsTab
  label: string
  hint: string
  adminOnly?: boolean
}

const navItems: SettingsNavItem[] = [
  { id: 'pan', label: '115 账号与 OAuth', hint: 'Cookie、扫码与开放平台' },
  { id: 'directories', label: '目录与定时同步', hint: '115 CID 与本地路径' },
  { id: 'jellyfin', label: 'Jellyfin 与播放', hint: '媒体服务器与 302 代理' },
  { id: 'tmdb', label: 'TMDB 与缓存', hint: '识别凭据与本地缓存' },
  { id: 'wecom', label: '企业微信', hint: '安全回调、通知与菜单' },
  { id: 'uploads', label: '上传监控', hint: '本地监控目录与通道' },
  { id: 'cms', label: 'CMS 兼容与迁移', hint: '无损继承旧 STRM' },
  { id: 'advanced', label: '代理与日志', hint: '网络分流、探测与留存' },
  { id: 'users', label: '用户与权限', hint: 'RBAC 角色管理', adminOnly: true },
]

const visibleNavItems = computed(() => navItems.filter(item => !item.adminOnly || isAdmin.value))

const activeTab = computed<SettingsTab>(() => {
  const valid = visibleNavItems.value.map(i => i.id)
  return valid.includes(route.sub as SettingsTab) ? (route.sub as SettingsTab) : 'pan'
})

function iconFor(id: SettingsTab) {
  const map = {
    pan: Cloud,
    directories: FolderCog,
    jellyfin: Tv,
    tmdb: Film,
    wecom: MessageSquare,
    uploads: Upload,
    cms: GitMerge,
    advanced: Globe,
    users: Users,
  }
  return map[id]
}
</script>

<template>
  <div class="page-stack">
    <header class="page-header">
      <div class="page-header-copy">
        <span class="page-kicker">SYSTEM SETTINGS</span>
        <h1 class="page-title">系统设置与集成中心</h1>
        <p class="page-subtitle">统一管理 115 凭据、目录挂载、媒体服务器、企业微信、CMS 无损迁移与权限体系。</p>
      </div>
    </header>

    <div class="settings-layout">
      <!-- Secondary Settings Sidebar -->
      <aside class="settings-nav card card-compact" aria-label="设置分类">
        <button
          v-for="item in visibleNavItems"
          :key="item.id"
          type="button"
          class="settings-nav-item"
          :class="{ active: activeTab === item.id }"
          @click="navigateTo('settings', item.id)"
        >
          <component :is="iconFor(item.id)" :size="16" class="settings-nav-icon" />
          <div class="settings-nav-copy">
            <strong>{{ item.label }}</strong>
            <span>{{ item.hint }}</span>
          </div>
        </button>
      </aside>

      <!-- Active Settings Panel -->
      <div class="settings-body">
        <SettingsPanTab v-if="activeTab === 'pan'" />
        <SettingsDirectoriesTab v-else-if="activeTab === 'directories'" />
        <SettingsJellyfinTab v-else-if="activeTab === 'jellyfin'" />
        <SettingsTMDBTab v-else-if="activeTab === 'tmdb'" />
        <SettingsWeComTab v-else-if="activeTab === 'wecom'" />
        <SettingsUploadsTab v-else-if="activeTab === 'uploads'" />
        <SettingsCMSTab v-else-if="activeTab === 'cms'" />
        <SettingsAdvancedTab v-else-if="activeTab === 'advanced'" />
        <SettingsUsersTab v-else-if="activeTab === 'users'" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.settings-layout {
  display: grid;
  grid-template-columns: 248px minmax(0, 1fr);
  gap: 18px;
  align-items: start;
}

.settings-nav {
  position: sticky;
  top: calc(var(--topbar-height) + 28px);
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 10px;
}

.settings-nav-item {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  border: 0;
  border-radius: 12px;
  background: transparent;
  color: var(--text-secondary);
  text-align: left;
  transition: background 0.14s ease, color 0.14s ease, box-shadow 0.14s ease;
}

.settings-nav-item:hover {
  background: var(--bg-elevated);
  color: var(--text-primary);
}

.settings-nav-item.active {
  background: var(--accent-grad);
  color: #ffffff;
  box-shadow: 0 8px 18px rgba(37, 99, 235, 0.24);
}

.settings-nav-item.active .settings-nav-copy span {
  color: rgba(255, 255, 255, 0.8);
}

.settings-nav-icon {
  flex-shrink: 0;
}

.settings-nav-copy {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
}

.settings-nav-copy strong {
  font-size: 13px;
  font-weight: 600;
  color: inherit;
}

.settings-nav-copy span {
  font-size: 11px;
  color: var(--text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.settings-body {
  min-width: 0;
}

@media (max-width: 960px) {
  .settings-layout {
    grid-template-columns: 1fr;
  }

  .settings-nav {
    position: static;
    flex-direction: row;
    overflow-x: auto;
    padding: 8px;
  }

  .settings-nav-item {
    width: auto;
    flex-shrink: 0;
    padding: 8px 12px;
  }

  .settings-nav-copy span {
    display: none;
  }
}
</style>

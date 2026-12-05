<script setup lang="ts">
import {
  Archive,
  Cloud,
  Film,
  GitMerge,
  Globe,
  MessageSquare,
  Tv,
  Users,
} from 'lucide-vue-next'
import { computed, ref } from 'vue'
import { navigateTo, route, type SettingsTab } from '../router'
import { isAdmin } from '../stores/app'
import SettingsAdvancedTab from './settings/SettingsAdvancedTab.vue'
import SettingsBackupTab from './settings/SettingsBackupTab.vue'
import SettingsCMSTab from './settings/SettingsCMSTab.vue'
import SettingsDirectoriesTab from './settings/SettingsDirectoriesTab.vue'
import SettingsJellyfinTab from './settings/SettingsJellyfinTab.vue'
import SettingsPanTab from './settings/SettingsPanTab.vue'
import SettingsTMDBTab from './settings/SettingsTMDBTab.vue'
import SettingsUsersTab from './settings/SettingsUsersTab.vue'
import SettingsWeComTab from './settings/SettingsWeComTab.vue'

interface SettingsNavItem {
  id: SettingsTab
  label: string
  hint: string
  adminOnly?: boolean
}

const navItems: SettingsNavItem[] = [
  { id: 'pan', label: '115 与目录', hint: '账号、OAuth 与目录挂载' },
  { id: 'jellyfin', label: 'Jellyfin 与 302', hint: '媒体服务器与 302 参数' },
  { id: 'tmdb', label: 'TMDB 与缓存', hint: '识别凭据、配额与缓存清理' },
  { id: 'wecom', label: '企业微信与告警', hint: '安全回调、菜单与告警推送' },
  { id: 'system', label: '网络与系统', hint: '代理、日志、备份与 CMS 迁移' },
  { id: 'users', label: '用户与权限', hint: 'RBAC 角色管理', adminOnly: true },
]

const visibleNavItems = computed(() => navItems.filter(item => !item.adminOnly || isAdmin.value))

const activeTab = computed<SettingsTab>(() => {
  const valid = visibleNavItems.value.map(i => i.id)
  return valid.includes(route.sub as SettingsTab) ? (route.sub as SettingsTab) : 'pan'
})

const systemSub = ref<'network' | 'backup' | 'cms'>('network')

function iconFor(id: SettingsTab) {
  const map = {
    pan: Cloud,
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
    <header class="page-header">
      <div class="page-header-copy">
        <span class="page-kicker">SYSTEM SETTINGS</span>
        <h1 class="page-title">系统设置与集成中心</h1>
        <p class="page-subtitle">精简为 6 大底层配置分组，覆盖 115 凭据与目录、Jellyfin 302、TMDB 缓存、企微告警、网络/CMS 与权限管理。</p>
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
        <!-- 1. 115 Account + Directories unified -->
        <div v-if="activeTab === 'pan'" class="settings-group-stack">
          <SettingsPanTab />
          <SettingsDirectoriesTab />
        </div>

        <!-- 2. Jellyfin & 302 -->
        <SettingsJellyfinTab v-else-if="activeTab === 'jellyfin'" />

        <!-- 3. TMDB & Cache -->
        <SettingsTMDBTab v-else-if="activeTab === 'tmdb'" />

        <!-- 4. WeCom & Alerts -->
        <SettingsWeComTab v-else-if="activeTab === 'wecom'" />

        <!-- 5. Network, Backup, Logging & CMS Migration -->
        <div v-else-if="activeTab === 'system'" class="settings-group-stack">
          <div class="pill-row">
            <button type="button" class="pill" :class="{ active: systemSub === 'network' }" @click="systemSub = 'network'">
              <Globe :size="13" /> 出站代理与日志留存
            </button>
            <button type="button" class="pill" :class="{ active: systemSub === 'backup' }" @click="systemSub = 'backup'">
              <Archive :size="13" /> 数据备份与快照
            </button>
            <button type="button" class="pill" :class="{ active: systemSub === 'cms' }" @click="systemSub = 'cms'">
              <GitMerge :size="13" /> CMS 兼容与无损迁移
            </button>
          </div>
          <SettingsAdvancedTab v-if="systemSub === 'network'" />
          <SettingsBackupTab v-else-if="systemSub === 'backup'" />
          <SettingsCMSTab v-else />
        </div>

        <!-- 6. Users & RBAC -->
        <SettingsUsersTab v-else />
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
  top: calc(var(--topbar-height) + 16px);
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 10px;
}

.settings-nav-item {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 10px 11px;
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  background: transparent;
  text-align: left;
  transition: background 0.14s ease, border-color 0.14s ease;
}

.settings-nav-item:hover {
  background: var(--bg-inset);
}

.settings-nav-item.active {
  background: var(--accent-soft);
  border-color: var(--accent-border);
}

.settings-nav-icon {
  margin-top: 2px;
  color: var(--text-muted);
  flex-shrink: 0;
}

.settings-nav-item.active .settings-nav-icon {
  color: var(--accent);
}

.settings-nav-copy {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.settings-nav-copy strong {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
}

.settings-nav-item.active .settings-nav-copy strong {
  color: var(--accent);
}

.settings-nav-copy span {
  font-size: 11px;
  color: var(--text-muted);
  line-height: 1.35;
}

.settings-body,
.settings-group-stack {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 16px;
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
    flex-shrink: 0;
    align-items: center;
  }

  .settings-nav-copy span {
    display: none;
  }
}
</style>

<script setup lang="ts">
import {
  Activity,
  AlertTriangle,
  ArrowDownToLine,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Cloud,
  FolderTree,
  KeyRound,
  LayoutDashboard,
  LogOut,
  Menu,
  Moon,
  RefreshCw,
  Search,
  Settings,
  ShieldAlert,
  SlidersHorizontal,
  Sun,
  Terminal,
  WandSparkles,
  X,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { navigateTo, route, type RouteSection } from '../router'
import { appStore, signOut, toggleSidebar, toggleTheme } from '../stores/app'
import { roleLabel } from '../utils/format'

interface NavItem {
  id: RouteSection
  label: string
  shortLabel: string
  group: string
  badge?: () => number
  badgeTone?: 'info' | 'warn' | 'danger'
}

const navGroups: Array<{ title: string; items: NavItem[] }> = [
  {
    title: '总览',
    items: [{ id: 'dashboard', label: '工作台总览', shortLabel: '总览', group: '总览' }],
  },
  {
    title: '媒体链路',
    items: [
      {
        id: 'ingest',
        label: '转存与同步',
        shortLabel: '转存',
        group: '媒体链路',
        badge: () => appStore.badges.activeIngest,
        badgeTone: 'info',
      },
      {
        id: 'organize',
        label: '媒体整理',
        shortLabel: '整理',
        group: '媒体链路',
        badge: () => appStore.badges.waitingMatch + appStore.badges.pendingReviews + appStore.badges.failedExecutions,
        badgeTone: 'warn',
      },
    ],
  },
  {
    title: '存储与观测',
    items: [
      { id: 'files', label: '目录与诊断', shortLabel: '目录', group: '存储与观测' },
      { id: 'observability', label: '观测与记录', shortLabel: '观测', group: '存储与观测' },
    ],
  },
  {
    title: '规则与系统',
    items: [
      { id: 'policies', label: '整理策略', shortLabel: '策略', group: '规则与系统' },
      { id: 'settings', label: '系统设置', shortLabel: '设置', group: '规则与系统' },
    ],
  },
]

const mobileTabIds: RouteSection[] = ['dashboard', 'ingest', 'organize', 'files']
const mobileDrawerOpen = ref(false)
const userMenuOpen = ref(false)

const panStatus = computed(() => {
  if (appStore.pan.connected === true) return { label: '115 已连接', tone: 'ok' }
  if (appStore.pan.connected === false) return { label: '115 异常', tone: 'danger' }
  return { label: '115 检查中', tone: 'neutral' }
})

const userInitials = computed(() => (appStore.session.username || 'AD').slice(0, 2).toUpperCase())

function iconFor(id: RouteSection) {
  const map = {
    dashboard: LayoutDashboard,
    ingest: ArrowDownToLine,
    organize: WandSparkles,
    files: FolderTree,
    observability: Activity,
    policies: SlidersHorizontal,
    settings: Settings,
    demo: LayoutDashboard,
  }
  return map[id]
}

function go(section: RouteSection, sub = '') {
  mobileDrawerOpen.value = false
  userMenuOpen.value = false
  navigateTo(section, sub)
}

function onGlobalKeydown(e: KeyboardEvent) {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    appStore.commandOpen = !appStore.commandOpen
  } else if (e.key === 'Escape') {
    userMenuOpen.value = false
    if (appStore.commandOpen) appStore.commandOpen = false
    else if (appStore.liveLogOpen) appStore.liveLogOpen = false
    else if (mobileDrawerOpen.value) mobileDrawerOpen.value = false
  }
}

function closeMenus() {
  userMenuOpen.value = false
}

onMounted(() => {
  window.addEventListener('keydown', onGlobalKeydown)
  window.addEventListener('click', closeMenus)
})
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onGlobalKeydown)
  window.removeEventListener('click', closeMenus)
})
</script>

<template>
  <div class="app-shell" :class="{ collapsed: appStore.sidebarCollapsed }">
    <!-- Desktop Sidebar -->
    <aside class="app-sidebar" aria-label="主导航">
      <div class="sidebar-brand" @click="go('dashboard')">
        <span class="brand-mark"><Cloud :size="18" /></span>
        <div v-if="!appStore.sidebarCollapsed" class="brand-copy">
          <strong>115 Direct</strong>
          <span>Media Ops Console</span>
        </div>
      </div>

      <nav class="sidebar-nav">
        <div v-for="group in navGroups" :key="group.title" class="nav-group">
          <div v-if="!appStore.sidebarCollapsed" class="nav-group-label">{{ group.title }}</div>
          <button
            v-for="item in group.items"
            :key="item.id"
            type="button"
            class="nav-item"
            :class="{ active: route.section === item.id }"
            :title="appStore.sidebarCollapsed ? item.label : undefined"
            @click="go(item.id)"
          >
            <component :is="iconFor(item.id)" :size="17" />
            <span v-if="!appStore.sidebarCollapsed" class="nav-label">{{ item.label }}</span>
            <span
              v-if="!appStore.sidebarCollapsed && item.badge && item.badge() > 0"
              class="nav-badge num"
              :class="item.badgeTone || 'info'"
            >
              {{ item.badge() }}
            </span>
          </button>
        </div>
      </nav>

      <div class="sidebar-footer">
        <button type="button" class="collapse-btn" :title="appStore.sidebarCollapsed ? '展开侧边栏' : '折叠侧边栏'" @click="toggleSidebar">
          <ChevronRight v-if="appStore.sidebarCollapsed" :size="16" />
          <ChevronLeft v-else :size="16" />
          <span v-if="!appStore.sidebarCollapsed">收起导航</span>
        </button>
      </div>
    </aside>

    <!-- Mobile Drawer -->
    <div v-if="mobileDrawerOpen" class="mobile-drawer-backdrop" @click.self="mobileDrawerOpen = false">
      <aside class="mobile-drawer" aria-label="移动端导航">
        <div class="mobile-drawer-head">
          <div class="sidebar-brand" @click="go('dashboard')">
            <span class="brand-mark"><Cloud :size="18" /></span>
            <div class="brand-copy">
              <strong>115 Direct</strong>
              <span>Media Ops Console</span>
            </div>
          </div>
          <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭菜单" @click="mobileDrawerOpen = false">
            <X :size="17" />
          </button>
        </div>
        <nav class="sidebar-nav">
          <div v-for="group in navGroups" :key="group.title" class="nav-group">
            <div class="nav-group-label">{{ group.title }}</div>
            <button
              v-for="item in group.items"
              :key="item.id"
              type="button"
              class="nav-item"
              :class="{ active: route.section === item.id }"
              @click="go(item.id)"
            >
              <component :is="iconFor(item.id)" :size="17" />
              <span class="nav-label">{{ item.label }}</span>
              <span v-if="item.badge && item.badge() > 0" class="nav-badge num" :class="item.badgeTone || 'info'">
                {{ item.badge() }}
              </span>
            </button>
          </div>
        </nav>
      </aside>
    </div>

    <!-- Main Column -->
    <div class="app-main-col">
      <header class="app-topbar">
        <div class="topbar-left">
          <button type="button" class="btn btn-ghost btn-icon mobile-menu-btn" aria-label="导航" @click="mobileDrawerOpen = true">
            <Menu :size="18" />
          </button>
          <button type="button" class="command-trigger" @click="appStore.commandOpen = true">
            <Search :size="15" />
            <span>搜索页面或粘贴 115 分享链接…</span>
            <kbd>⌘K</kbd>
          </button>
        </div>

        <div class="topbar-right">
          <button type="button" class="status-pill" :class="panStatus.tone" @click="go('settings', 'pan')">
            <span class="badge-dot"></span>
            <span class="pill-text">{{ panStatus.label }}</span>
          </button>

          <button
            type="button"
            class="status-pill"
            :class="appStore.sync.running ? 'info' : 'neutral'"
            title="查看媒体同步状态"
            @click="go('ingest', 'sync')"
          >
            <RefreshCw :size="13" :class="{ spin: appStore.sync.running }" />
            <span class="pill-text">{{ appStore.sync.running ? '同步中' : '同步空闲' }}</span>
          </button>

          <button
            type="button"
            class="btn btn-ghost btn-icon"
            title="打开实时日志窗口"
            aria-label="打开实时日志窗口"
            @click="appStore.liveLogOpen = true"
          >
            <Terminal :size="17" />
          </button>

          <button
            type="button"
            class="btn btn-ghost btn-icon"
            :title="appStore.theme === 'dark' ? '切换浅色主题' : '切换深色主题'"
            :aria-label="appStore.theme === 'dark' ? '切换浅色主题' : '切换深色主题'"
            @click="toggleTheme"
          >
            <Sun v-if="appStore.theme === 'dark'" :size="17" />
            <Moon v-else :size="17" />
          </button>

          <div class="user-menu-wrap" @click.stop>
            <button
              type="button"
              class="user-trigger"
              aria-haspopup="menu"
              :aria-expanded="userMenuOpen"
              @click="userMenuOpen = !userMenuOpen"
            >
              <span class="user-avatar">{{ userInitials }}</span>
              <span class="user-name">{{ appStore.session.username || 'admin' }}</span>
              <ChevronDown :size="14" />
            </button>
            <div v-if="userMenuOpen" class="user-dropdown" role="menu">
              <div class="user-dropdown-head">
                <strong>{{ appStore.session.username || 'admin' }}</strong>
                <span class="chip accent">{{ roleLabel(appStore.session.role) }}</span>
              </div>
              <button
                type="button"
                class="dropdown-item"
                role="menuitem"
                @click="userMenuOpen = false; appStore.passwordModalOpen = true"
              >
                <KeyRound :size="15" /> 修改登录密码
              </button>
              <button type="button" class="dropdown-item danger" role="menuitem" @click="userMenuOpen = false; signOut()">
                <LogOut :size="15" /> 退出登录
              </button>
            </div>
          </div>
        </div>
      </header>

      <!-- Global Condition Banners -->
      <div class="banner-region">
        <div v-if="appStore.badges.migrationReadOnly" class="global-banner warn">
          <ShieldAlert :size="16" />
          <span>当前处于 <strong>CMS 迁移只读模式</strong>：转存、整理、同步与文件修改已暂停。可在 CMS 设置关闭并重启后恢复。</span>
          <button type="button" class="btn btn-sm" @click="go('settings', 'cms')">查看 CMS 设置</button>
        </div>
        <div v-else-if="appStore.session.role === 'viewer'" class="global-banner info">
          <AlertTriangle :size="16" />
          <span>当前账号为 <strong>只读角色（Viewer）</strong>，仅可浏览数据与日志，无法执行写入或配置修改。</span>
        </div>
        <div v-if="appStore.badges.pendingReviews > 0" class="global-banner warn">
          <AlertTriangle :size="16" />
          <span>有 <strong>{{ appStore.badges.pendingReviews }}</strong> 条云端或本地缺失记录等待安全删除确认，系统未自动删除任何文件。</span>
          <button type="button" class="btn btn-sm" @click="go('organize', 'reviews')">前往审核</button>
        </div>
      </div>

      <main class="app-content">
        <slot />
      </main>
    </div>

    <!-- Mobile Bottom Bar -->
    <nav class="mobile-bottom-nav" aria-label="快捷导航">
      <button
        v-for="id in mobileTabIds"
        :key="id"
        type="button"
        class="mobile-tab"
        :class="{ active: route.section === id }"
        @click="go(id)"
      >
        <component :is="iconFor(id)" :size="18" />
        <span>{{ id === 'dashboard' ? '总览' : id === 'ingest' ? '转存' : id === 'organize' ? '整理' : '目录' }}</span>
      </button>
    </nav>
  </div>
</template>

<style scoped>
.app-shell {
  min-height: 100vh;
  display: flex;
  background: var(--bg-canvas);
}

.app-sidebar {
  position: sticky;
  top: 0;
  height: 100vh;
  width: var(--sidebar-width);
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  background: var(--bg-sidebar);
  border-right: 1px solid var(--border-subtle);
  transition: width 0.2s ease;
  z-index: 30;
}

.app-shell.collapsed .app-sidebar {
  width: var(--sidebar-collapsed);
}

.sidebar-brand {
  height: var(--topbar-height);
  display: flex;
  align-items: center;
  gap: 11px;
  padding: 0 16px;
  border-bottom: 1px solid var(--border-subtle);
  cursor: pointer;
}

.app-shell.collapsed .sidebar-brand {
  justify-content: center;
  padding: 0;
}

.brand-mark {
  width: 34px;
  height: 34px;
  border-radius: 9px;
  display: grid;
  place-items: center;
  background: var(--accent);
  color: var(--text-inverse);
  flex-shrink: 0;
}

.brand-copy {
  display: flex;
  flex-direction: column;
  line-height: 1.2;
  min-width: 0;
}

.brand-copy strong {
  font-size: 15px;
  font-weight: 700;
  letter-spacing: -0.02em;
}

.brand-copy span {
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  color: var(--accent);
}

.sidebar-nav {
  flex: 1;
  overflow-y: auto;
  padding: 14px 10px;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.nav-group {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.nav-group-label {
  padding: 0 10px 4px;
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  color: var(--text-muted);
}

.nav-item {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 10px;
  min-height: 38px;
  padding: 0 11px;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 13px;
  font-weight: 600;
  text-align: left;
  transition: background 0.14s ease, color 0.14s ease;
}

.app-shell.collapsed .app-sidebar .nav-item {
  justify-content: center;
  padding: 0;
}

.nav-item:hover {
  background: var(--bg-elevated);
  color: var(--text-primary);
}

.nav-item.active {
  background: var(--accent-soft);
  border-color: var(--accent-border);
  color: var(--accent);
}

.nav-label {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.nav-badge {
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  font-size: 11px;
  font-weight: 700;
}

.nav-badge.info {
  background: var(--status-info-bg);
  color: var(--status-info);
}

.nav-badge.warn {
  background: var(--status-warn-bg);
  color: var(--status-warn);
}

.nav-badge.danger {
  background: var(--status-danger-bg);
  color: var(--status-danger);
}

.sidebar-footer {
  padding: 10px;
  border-top: 1px solid var(--border-subtle);
}

.collapse-btn {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-height: 34px;
  border: 1px solid var(--border-subtle);
  border-radius: 7px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
}

.collapse-btn:hover {
  background: var(--bg-elevated);
  color: var(--text-primary);
}

/* Main Column */
.app-main-col {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}

.app-topbar {
  position: sticky;
  top: 0;
  z-index: 25;
  height: var(--topbar-height);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 0 24px;
  background: var(--bg-glass);
  border-bottom: 1px solid var(--border-subtle);
  backdrop-filter: blur(14px);
}

.topbar-left,
.topbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.mobile-menu-btn {
  display: none;
}

.command-trigger {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  height: 36px;
  min-width: 260px;
  max-width: 380px;
  padding: 0 12px;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  color: var(--text-muted);
  font-size: 13px;
  text-align: left;
}

.command-trigger:hover {
  border-color: var(--border-strong);
  color: var(--text-secondary);
}

.command-trigger span {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.command-trigger kbd {
  padding: 1px 6px;
  border-radius: 4px;
  border: 1px solid var(--border-strong);
  background: var(--bg-elevated);
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--text-secondary);
}

.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 11px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
}

.status-pill.ok { color: var(--status-ok); border-color: var(--accent-border); }
.status-pill.danger { color: var(--status-danger); border-color: rgba(248, 113, 113, 0.35); }
.status-pill.info { color: var(--status-info); border-color: rgba(96, 165, 250, 0.35); }
.status-pill.neutral { color: var(--text-secondary); }

.user-menu-wrap {
  position: relative;
}

.user-trigger {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 34px;
  padding: 0 10px 0 4px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  color: var(--text-primary);
  font-size: 13px;
  font-weight: 600;
}

.user-trigger:hover {
  border-color: var(--border-strong);
}

.user-avatar {
  width: 26px;
  height: 26px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  background: var(--accent);
  color: var(--text-inverse);
  font-size: 11px;
  font-weight: 800;
}

.user-dropdown {
  position: absolute;
  right: 0;
  top: calc(100% + 6px);
  width: 210px;
  padding: 6px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-strong);
  background: var(--bg-surface);
  box-shadow: var(--shadow-md);
  display: flex;
  flex-direction: column;
  gap: 2px;
  z-index: 60;
}

.user-dropdown-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 10px;
  border-bottom: 1px solid var(--border-subtle);
  margin-bottom: 4px;
  font-size: 13px;
}

.dropdown-item {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--text-primary);
  font-size: 13px;
  text-align: left;
}

.dropdown-item:hover {
  background: var(--bg-elevated);
}

.dropdown-item.danger {
  color: var(--status-danger);
}

/* Banners */
.banner-region {
  display: flex;
  flex-direction: column;
}

.global-banner {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px 24px;
  font-size: 13px;
  border-bottom: 1px solid var(--border-subtle);
  flex-wrap: wrap;
}

.global-banner > span {
  flex: 1;
  min-width: 200px;
}

.global-banner.warn {
  background: var(--status-warn-bg);
  color: var(--text-primary);
}

.global-banner.warn > svg {
  color: var(--status-warn);
  flex-shrink: 0;
}

.global-banner.info {
  background: var(--status-info-bg);
  color: var(--text-primary);
}

.global-banner.info > svg {
  color: var(--status-info);
  flex-shrink: 0;
}

/* Content */
.app-content {
  width: 100%;
  max-width: 1460px;
  margin: 0 auto;
  padding: 22px 24px 48px;
  min-width: 0;
}

/* Mobile Drawer & Bottom Nav */
.mobile-drawer-backdrop {
  position: fixed;
  inset: 0;
  z-index: 80;
  background: rgba(3, 7, 15, 0.65);
  display: flex;
}

.mobile-drawer {
  width: min(280px, 84vw);
  height: 100%;
  background: var(--bg-sidebar);
  border-right: 1px solid var(--border-strong);
  display: flex;
  flex-direction: column;
}

.mobile-drawer-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding-right: 10px;
  border-bottom: 1px solid var(--border-subtle);
}

.mobile-drawer-head .sidebar-brand {
  border-bottom: 0;
}

.mobile-bottom-nav {
  display: none;
}

@media (max-width: 1024px) {
  .command-trigger {
    min-width: 0;
    width: auto;
  }
  .command-trigger span,
  .command-trigger kbd {
    display: none;
  }
  .pill-text {
    display: none;
  }
  .status-pill {
    padding: 0 9px;
  }
}

@media (max-width: 768px) {
  .app-sidebar {
    display: none;
  }
  .mobile-menu-btn {
    display: inline-flex;
  }
  .app-topbar {
    padding: 0 12px;
  }
  .user-name {
    display: none;
  }
  .global-banner {
    padding: 9px 14px;
  }
  .app-content {
    padding: 16px 12px 84px;
  }
  .mobile-bottom-nav {
    position: fixed;
    left: 0;
    right: 0;
    bottom: 0;
    z-index: 40;
    height: 60px;
    display: grid;
    grid-template-columns: repeat(4, 1fr);
    background: var(--bg-sidebar);
    border-top: 1px solid var(--border-subtle);
  }
  .mobile-tab {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 3px;
    border: 0;
    background: transparent;
    color: var(--text-muted);
    font-size: 11px;
    font-weight: 600;
  }
  .mobile-tab.active {
    color: var(--accent);
  }
}
</style>

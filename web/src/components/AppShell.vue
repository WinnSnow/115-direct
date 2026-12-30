<script setup lang="ts">
import {
  Activity,
  AlertCircle,
  AlertTriangle,
  ArrowDownToLine,
  Bell,
  Check,
  CheckCheck,
  CheckCircle2,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Cloud,
  Compass,
  FolderTree,
  KeyRound,
  LayoutDashboard,
  LogOut,
  Menu,
  Moon,
  RadioTower,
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
import { organizeApi } from '../api/endpoints'
import type { ExecutionStep } from '../api/types'
import { navigateTo, route, type RouteSection } from '../router'
import { appStore, canWrite, isAdmin, pushToast, refreshGlobalSummary, reportError, signOut, toggleSidebar, toggleTheme } from '../stores/app'
import { formatDateTime, roleLabel } from '../utils/format'
import ScrapeProgress from './ScrapeProgress.vue'

const release = import.meta.env.VITE_RELEASE || 'Media NAS'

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
    items: [{ id: 'dashboard', label: '仪表盘总览', shortLabel: '总览', group: '总览' }],
  },
  {
    title: '媒体链路',
    items: [
      { id: 'discover', label: '发现', shortLabel: '发现', group: '媒体链路' },
      {
        id: 'search',
        label: '搜片与找源',
        shortLabel: '搜片',
        group: '媒体链路',
      },
      {
        id: 'ingest',
        label: '入库与追更',
        shortLabel: '入库',
        group: '媒体链路',
        badge: () => appStore.badges.activeIngest,
        badgeTone: 'info',
      },
      {
        id: 'library',
        label: '媒体库与整理',
        shortLabel: '媒体库',
        group: '媒体链路',
        badge: () => appStore.badges.waitingMatch + appStore.badges.pendingReviews + appStore.badges.failedExecutions,
        badgeTone: 'warn',
      },
      { id: 'sources', label: '影视源', shortLabel: '影视源', group: '媒体链路' },
    ],
  },
  {
    title: '策略与运维',
    items: [
      { id: 'policies', label: '规则与策略', shortLabel: '规则', group: '策略与运维' },
      { id: 'observability', label: '诊断与观测', shortLabel: '诊断', group: '策略与运维' },
      { id: 'settings', label: '系统设置', shortLabel: '设置', group: '策略与运维' },
    ],
  },
]

const visibleNavGroups = computed(() => navGroups.map(group => ({
  ...group, items: group.items.filter(item => item.id !== 'sources' || isAdmin.value),
})))
const mobileTabIds: RouteSection[] = ['dashboard', 'discover', 'search', 'ingest', 'library', 'observability']
const mobileTabs = navGroups.flatMap(group => group.items).filter(item => mobileTabIds.includes(item.id))
const mobileDrawerOpen = ref(false)
const userMenuOpen = ref(false)

const panStatus = computed(() => {
  if (appStore.pan.connected === true) return { label: '115 已连接', tone: 'ok' }
  if (appStore.pan.connected === false) return { label: '115 异常', tone: 'danger' }
  return { label: '115 检查中', tone: 'neutral' }
})

const panUsagePct = computed(() => {
  const { totalTB, usedTB, ready } = appStore.pan.account
  if (!ready || totalTB <= 0) return 0
  return Math.min(100, Math.round((usedTB / totalTB) * 100))
})

const totalAlerts = computed(
  () => appStore.badges.failedExecutions + appStore.badges.pendingReviews + appStore.badges.waitingMatch,
)

const userInitials = computed(() => (appStore.session.username || 'AD').slice(0, 2).toUpperCase())

function iconFor(id: RouteSection) {
  const map = {
    dashboard: LayoutDashboard,
    discover: Compass,
    search: Search,
    ingest: ArrowDownToLine,
    library: FolderTree,
    sources: RadioTower,
    policies: SlidersHorizontal,
    observability: Activity,
    settings: Settings,
    demo: LayoutDashboard,
  }
  return map[id]
}

const alertsOpen = ref(false)
const alertsLoading = ref(false)
const alertsBusyId = ref('')
const alertsClearingAll = ref(false)
const alertExecutions = ref<ExecutionStep[]>([])

function go(section: RouteSection, sub = '', query?: Record<string, string>) {
  mobileDrawerOpen.value = false
  userMenuOpen.value = false
  alertsOpen.value = false
  navigateTo(section, sub, query)
}

async function loadAlertItems() {
  alertsLoading.value = true
  try {
    const res = await organizeApi.executions(true)
    alertExecutions.value = res.items || []
    appStore.badges.failedExecutions = alertExecutions.value.length
  } catch {
    alertExecutions.value = appStore.dashboard?.failed_executions || []
  } finally {
    alertsLoading.value = false
  }
}

function toggleAlertsMenu() {
  userMenuOpen.value = false
  alertsOpen.value = !alertsOpen.value
  if (alertsOpen.value) {
    alertExecutions.value = appStore.dashboard?.failed_executions || alertExecutions.value
    void loadAlertItems()
  }
}

function inspectAlertStep(step: ExecutionStep) {
  go('library', 'attention', { exec: step.id })
}

async function markAlertRead(step: ExecutionStep) {
  alertsBusyId.value = step.id
  try {
    await organizeApi.deleteExecution(step.id)
    alertExecutions.value = alertExecutions.value.filter(i => i.id !== step.id)
    appStore.badges.failedExecutions = alertExecutions.value.length
    void refreshGlobalSummary()
    pushToast('已标为已读并清理', 'ok', 2200)
  } catch (err) {
    reportError(err, '清理通知失败')
  } finally {
    alertsBusyId.value = ''
  }
}

async function clearAllAlertSteps() {
  if (!alertExecutions.value.length) return
  alertsClearingAll.value = true
  try {
    const res = await organizeApi.clearExecutions()
    alertExecutions.value = []
    appStore.badges.failedExecutions = 0
    void refreshGlobalSummary()
    pushToast(`已一键已读清理 ${res.cleared} 条异常通知`, 'ok')
  } catch (err) {
    reportError(err, '批量清理通知失败')
  } finally {
    alertsClearingAll.value = false
  }
}

function onGlobalKeydown(e: KeyboardEvent) {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    appStore.commandOpen = !appStore.commandOpen
  } else if (e.key === 'Escape') {
    userMenuOpen.value = false
    alertsOpen.value = false
    if (appStore.commandOpen) appStore.commandOpen = false
    else if (appStore.liveLogOpen) appStore.liveLogOpen = false
    else if (mobileDrawerOpen.value) mobileDrawerOpen.value = false
  }
}

function closeMenus() {
  userMenuOpen.value = false
  alertsOpen.value = false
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
  <div class="frost-shell" :class="{ collapsed: appStore.sidebarCollapsed }">
    <!-- Floating Detached Desktop Sidebar -->
    <aside class="frost-sidebar" aria-label="主导航">
      <div class="sidebar-brand" @click="go('dashboard')">
        <span class="brand-mark"><Cloud :size="18" /></span>
        <div v-if="!appStore.sidebarCollapsed" class="brand-copy">
          <strong>115 Direct</strong>
          <span>{{ release }}</span>
        </div>
      </div>

      <nav class="sidebar-nav">
        <div v-for="group in visibleNavGroups" :key="group.title" class="nav-group">
          <div v-if="!appStore.sidebarCollapsed" class="nav-group-label">{{ group.title }}</div>
          <button
            v-for="item in group.items"
            :key="item.id"
            type="button"
            class="nav-item"
            :class="{ active: route.section === item.id }"
            :aria-current="route.section === item.id ? 'page' : undefined"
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

      <!-- Bottom Live 115 Quota Mini Card -->
      <button
        v-if="!appStore.sidebarCollapsed"
        type="button"
        class="sidebar-quota"
        @click="go('settings', 'pan')"
      >
        <div class="quota-top">
          <strong>{{ appStore.pan.account.ready ? appStore.pan.account.vip : '115 云盘' }}</strong>
          <span class="num">{{ appStore.pan.account.ready ? `${panUsagePct}%` : '--' }}</span>
        </div>
        <div class="progress-track">
          <div
            class="progress-fill"
            :class="{ warn: panUsagePct > 85, danger: panUsagePct > 95 }"
            :style="{ width: `${panUsagePct}%` }"
          />
        </div>
        <small class="num">
          <template v-if="appStore.pan.account.ready">
            已用 {{ appStore.pan.account.usedTB.toFixed(1) }} TB · 剩 {{ appStore.pan.account.remainTB.toFixed(1) }} TB
          </template>
          <template v-else>{{ appStore.pan.error || '点击登录 115 账号' }}</template>
        </small>
      </button>

      <div class="sidebar-footer">
        <button
          type="button"
          class="collapse-btn"
          :title="appStore.sidebarCollapsed ? '展开侧边栏' : '折叠侧边栏'"
          @click="toggleSidebar"
        >
          <ChevronRight v-if="appStore.sidebarCollapsed" :size="16" />
          <ChevronLeft v-else :size="16" />
          <span v-if="!appStore.sidebarCollapsed">收起侧栏</span>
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
              <span>{{ release }}</span>
            </div>
          </div>
          <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭菜单" @click="mobileDrawerOpen = false">
            <X :size="17" />
          </button>
        </div>
        <nav class="sidebar-nav">
          <div v-for="group in visibleNavGroups" :key="group.title" class="nav-group">
            <div class="nav-group-label">{{ group.title }}</div>
            <button
              v-for="item in group.items"
              :key="item.id"
              type="button"
              class="nav-item"
              :class="{ active: route.section === item.id }"
              :aria-current="route.section === item.id ? 'page' : undefined"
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

    <!-- Full-Width Main Column -->
    <div class="frost-main-col">
      <header class="frost-topbar">
        <div class="topbar-left">
          <button type="button" class="btn btn-ghost btn-icon mobile-menu-btn" aria-label="导航" @click="mobileDrawerOpen = true">
            <Menu :size="18" />
          </button>
          <button type="button" class="command-trigger" aria-label="搜片与快捷命令" @click="appStore.commandOpen = true">
            <Search :size="15" />
            <span>搜影视作品、跳页面，或粘贴 115 链接…</span>
            <kbd>⌘K</kbd>
          </button>
        </div>

        <div class="topbar-right">
          <button type="button" class="status-pill" :class="panStatus.tone" :aria-label="panStatus.label" @click="go('settings', 'pan')">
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

          <div class="bell-menu-wrap" @click.stop>
            <button
              type="button"
              class="circle-icon-btn"
              title="消息通知与异常待办"
              aria-label="消息通知与异常待办"
              aria-haspopup="menu"
              :aria-expanded="alertsOpen"
              @click="toggleAlertsMenu"
            >
              <Bell :size="16" />
              <span v-if="totalAlerts > 0" class="bell-count num">{{ totalAlerts }}</span>
            </button>

            <div v-if="alertsOpen" class="alerts-popover" role="menu">
              <div class="alerts-pop-head">
                <div class="alerts-pop-title">
                  <strong>异常与通知中心</strong>
                  <span v-if="totalAlerts > 0" class="chip danger num">{{ totalAlerts }}</span>
                </div>
                <div class="alerts-pop-actions">
                  <button
                    v-if="alertExecutions.length > 0"
                    type="button"
                    class="btn btn-sm"
                    :disabled="!canWrite || alertsClearingAll"
                    @click="clearAllAlertSteps"
                  >
                    <CheckCheck :size="13" />
                    {{ alertsClearingAll ? '清理中…' : '全部已读清理' }}
                  </button>
                  <button type="button" class="btn btn-ghost btn-sm btn-icon" @click="alertsOpen = false">
                    <X :size="14" />
                  </button>
                </div>
              </div>

              <div class="alerts-pop-body">
                <button
                  v-if="appStore.badges.waitingMatch > 0"
                  type="button"
                  class="alert-summary-row warn"
                  @click="go('ingest', 'transfers')"
                >
                  <AlertTriangle :size="14" />
                  <span><strong>{{ appStore.badges.waitingMatch }}</strong> 个任务等待确认 TMDB 匹配</span>
                  <em>处理 →</em>
                </button>
                <button
                  v-if="appStore.badges.pendingReviews > 0"
                  type="button"
                  class="alert-summary-row warn"
                  @click="go('library', 'attention')"
                >
                  <ShieldAlert :size="14" />
                  <span><strong>{{ appStore.badges.pendingReviews }}</strong> 条缺失文件等待安全删除审核</span>
                  <em>审核 →</em>
                </button>

                <div v-if="alertsLoading && !alertExecutions.length" class="alerts-empty">
                  <RefreshCw :size="15" class="spin" />
                  <span>加载异常详情中…</span>
                </div>

                <div v-else-if="alertExecutions.length" class="alerts-list">
                  <div
                    v-for="step in alertExecutions"
                    :key="step.id"
                    class="alert-row"
                    @click="inspectAlertStep(step)"
                  >
                    <AlertCircle :size="15" class="alert-row-ico" />
                    <div class="alert-row-main">
                      <div class="alert-row-top">
                        <strong :title="step.title || step.item || step.id">
                          {{ step.title || step.kind_label || step.kind }}
                        </strong>
                        <span class="chip">{{ step.kind_label || step.kind }}</span>
                      </div>
                      <div v-if="step.item" class="alert-row-obj" :title="step.item">{{ step.item }}</div>
                      <div class="alert-row-msg">{{ step.error_summary || step.error }}</div>
                      <div class="alert-row-foot">
                        <span>{{ formatDateTime(step.updated_at) }}</span>
                        <span class="alert-row-link">点击查看完整错误详情 →</span>
                      </div>
                    </div>
                    <button
                      type="button"
                      class="btn btn-ghost btn-sm alert-read-btn"
                      title="标为已读并清理此通知"
                      :disabled="!canWrite || alertsBusyId === step.id || alertsClearingAll"
                      @click.stop="markAlertRead(step)"
                    >
                      <Check :size="13" /> 已读
                    </button>
                  </div>
                </div>

                <div v-else-if="totalAlerts === 0" class="alerts-empty ok">
                  <CheckCircle2 :size="18" />
                  <strong>当前没有未处理的异常通知</strong>
                  <span>所有转存、追更与整理链路均运行正常</span>
                </div>
              </div>

              <div class="alerts-pop-foot">
                <button type="button" class="btn btn-ghost btn-sm" style="width: 100%" @click="go('library', 'attention')">
                  前往「待办与审核」查看全部记录 →
                </button>
              </div>
            </div>
          </div>

          <button
            type="button"
            class="circle-icon-btn"
            title="打开实时日志窗口"
            aria-label="打开实时日志窗口"
            @click="appStore.liveLogOpen = true"
          >
            <Terminal :size="16" />
          </button>

          <button
            type="button"
            class="circle-icon-btn"
            :title="appStore.theme === 'dark' ? '切换浅色主题' : '切换深色主题'"
            :aria-label="appStore.theme === 'dark' ? '切换浅色主题' : '切换深色主题'"
            @click="toggleTheme"
          >
            <Sun v-if="appStore.theme === 'dark'" :size="16" />
            <Moon v-else :size="16" />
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
      <div v-if="appStore.badges.migrationReadOnly || appStore.session.role === 'viewer' || appStore.badges.pendingReviews > 0" class="banner-region">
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
          <button type="button" class="btn btn-sm" @click="go('library', 'attention')">前往审核</button>
        </div>
      </div>

      <main class="frost-content">
        <ScrapeProgress />
        <slot />
      </main>
    </div>

    <!-- Mobile Bottom Bar -->
    <nav class="mobile-bottom-nav" aria-label="快捷导航">
      <button
        v-for="item in mobileTabs"
        :key="item.id"
        type="button"
        class="mobile-tab"
        :class="{ active: route.section === item.id }"
        :aria-current="route.section === item.id ? 'page' : undefined"
        @click="go(item.id)"
      >
        <component :is="iconFor(item.id)" :size="18" />
        <span>{{ item.shortLabel }}</span>
      </button>
    </nav>
  </div>
</template>

<style scoped>
.frost-shell {
  width: 100%;
  min-height: 100vh;
  display: flex;
  gap: 16px;
  padding: 14px 16px 24px;
}

/* Detached Floating Sidebar */
.frost-sidebar {
  position: sticky;
  top: 14px;
  height: calc(100vh - 28px);
  width: var(--sidebar-width);
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 14px 11px;
  border-radius: var(--radius-lg);
  border: 1px solid var(--card-border);
  border-top-color: var(--card-border-top);
  border-bottom-color: var(--card-border-bottom);
  background: linear-gradient(180deg, var(--bg-surface-top) 0%, var(--bg-sidebar) 100%);
  backdrop-filter: var(--glass-blur);
  box-shadow: var(--shadow-md), var(--surface-bevel);
  transition: width 0.2s ease;
  z-index: 30;
}

.frost-shell.collapsed .frost-sidebar {
  width: var(--sidebar-collapsed);
  padding: 14px 8px;
}

.sidebar-brand {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 4px 6px 10px;
  border-bottom: 1px solid var(--border-subtle);
  cursor: pointer;
}

.frost-shell.collapsed .sidebar-brand {
  justify-content: center;
  padding: 4px 0 10px;
}

.brand-mark {
  width: 36px;
  height: 36px;
  border-radius: 11px;
  display: grid;
  place-items: center;
  background: var(--accent-grad);
  color: #ffffff;
  box-shadow: var(--btn-primary-shadow);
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
  font-weight: 750;
  letter-spacing: -0.02em;
}

.brand-copy span {
  font-size: 11px;
  color: var(--text-muted);
}

.sidebar-nav {
  flex: 1;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.nav-group {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.nav-group-label {
  padding: 0 10px 3px;
  font-size: 10.5px;
  font-weight: 750;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  color: var(--text-muted);
}

.nav-item {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 10px;
  min-height: 40px;
  padding: 0 12px;
  border: 0;
  border-radius: 12px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 13px;
  font-weight: 600;
  text-align: left;
  transition: background 0.14s ease, color 0.14s ease, box-shadow 0.14s ease;
}

.frost-shell.collapsed .frost-sidebar .nav-item {
  justify-content: center;
  padding: 0;
}

.nav-item:hover {
  background: var(--bg-elevated);
  color: var(--text-primary);
}

.nav-item.active {
  background: var(--accent-grad);
  color: #ffffff;
  box-shadow: var(--btn-primary-shadow);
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

.nav-badge.info { background: var(--status-info-bg); color: var(--status-info); }
.nav-badge.warn { background: var(--status-warn-bg); color: var(--status-warn); }
.nav-badge.danger { background: var(--status-danger-bg); color: var(--status-danger); }

.nav-item.active .nav-badge {
  background: rgba(255, 255, 255, 0.24);
  color: #ffffff;
}

/* Sidebar Mini 115 Quota Widget */
.sidebar-quota {
  width: 100%;
  padding: 12px 13px;
  border-radius: 14px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  box-shadow: var(--surface-well);
  display: flex;
  flex-direction: column;
  gap: 7px;
  text-align: left;
}

.sidebar-quota:hover {
  border-color: var(--accent);
}

.quota-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12.5px;
  color: var(--text-primary);
}

.sidebar-quota small {
  font-size: 11px;
  color: var(--text-muted);
}

.sidebar-footer {
  padding-top: 6px;
  border-top: 1px solid var(--border-subtle);
}

.collapse-btn {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  min-height: 34px;
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
}

.collapse-btn:hover {
  border-color: var(--accent);
  color: var(--accent);
}

/* Main Column */
.frost-main-col {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.frost-topbar {
  position: sticky;
  top: 14px;
  z-index: 25;
  height: var(--topbar-height);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 0 14px;
  border-radius: 18px;
  border: 1px solid var(--card-border);
  border-top-color: var(--card-border-top);
  border-bottom-color: var(--card-border-bottom);
  background: linear-gradient(180deg, var(--bg-surface-top) 0%, var(--bg-glass) 100%);
  backdrop-filter: var(--glass-blur);
  box-shadow: var(--shadow-sm), var(--surface-bevel);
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
  min-width: 280px;
  max-width: 420px;
  padding: 0 12px;
  border-radius: 11px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  box-shadow: var(--surface-well);
  color: var(--text-muted);
  font-size: 13px;
  text-align: left;
}

.command-trigger:hover {
  border-color: var(--accent);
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
  border-radius: 5px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--text-secondary);
}

.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 33px;
  padding: 0 12px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
}

.status-pill.ok { color: var(--status-ok); }
.status-pill.danger { color: var(--status-danger); border-color: rgba(239, 68, 68, 0.35); }
.status-pill.info { color: var(--status-info); border-color: var(--accent-border); }
.status-pill.neutral { color: var(--text-secondary); }

.circle-icon-btn {
  position: relative;
  width: 34px;
  height: 34px;
  border-radius: 50%;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  display: grid;
  place-items: center;
}

.circle-icon-btn:hover {
  border-color: var(--accent);
  color: var(--accent);
}

.bell-count {
  position: absolute;
  top: -3px;
  right: -3px;
  min-width: 17px;
  height: 17px;
  padding: 0 4px;
  border-radius: 999px;
  background: var(--status-danger);
  color: #ffffff;
  font-size: 10px;
  font-weight: 700;
  display: grid;
  place-items: center;
}

.bell-menu-wrap {
  position: relative;
}

.alerts-popover {
  position: absolute;
  right: 0;
  top: calc(100% + 8px);
  width: min(440px, calc(100vw - 24px));
  max-height: min(560px, calc(100vh - 96px));
  display: flex;
  flex-direction: column;
  border-radius: var(--radius-lg);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface-solid, var(--bg-surface));
  box-shadow: 0 20px 50px rgba(8, 15, 30, 0.34);
  z-index: 95;
  overflow: hidden;
}

.alerts-pop-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 12px 14px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.alerts-pop-title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13.5px;
}

.alerts-pop-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.alerts-pop-body {
  flex: 1;
  overflow-y: auto;
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.alert-summary-row {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding: 9px 11px;
  border-radius: var(--radius-md);
  border: 1px solid rgba(245, 158, 11, 0.32);
  background: rgba(245, 158, 11, 0.1);
  color: var(--text-primary);
  font-size: 12.5px;
  text-align: left;
  cursor: pointer;
}

.alert-summary-row em {
  margin-left: auto;
  font-style: normal;
  font-weight: 600;
  color: var(--accent);
}

.alerts-list {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.alert-row {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  padding: 10px 11px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  cursor: pointer;
  transition: border-color 0.15s ease, background 0.15s ease;
}

.alert-row:hover {
  border-color: var(--accent);
}

.alert-row-ico {
  color: var(--status-danger);
  flex-shrink: 0;
  margin-top: 2px;
}

.alert-row-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.alert-row-top {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: 12.5px;
  color: var(--text-primary);
}

.alert-row-top strong {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 210px;
}

.alert-row-obj {
  font-size: 11.5px;
  color: var(--text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.alert-row-msg {
  font-size: 12px;
  color: var(--status-danger);
  line-height: 1.4;
}

.alert-row-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 11px;
  color: var(--text-muted);
  margin-top: 2px;
}

.alert-row-link {
  color: var(--accent);
  font-weight: 600;
}

.alert-read-btn {
  flex-shrink: 0;
  white-space: nowrap;
}

.alerts-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  padding: 28px 14px;
  text-align: center;
  color: var(--text-muted);
  font-size: 12.5px;
}

.alerts-empty.ok svg {
  color: var(--status-ok);
}

.alerts-empty strong {
  color: var(--text-primary);
  font-size: 13px;
}

.alerts-pop-foot {
  padding: 8px 12px;
  border-top: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.user-menu-wrap {
  position: relative;
}

.user-trigger {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 35px;
  padding: 0 11px 0 4px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-primary);
  font-size: 13px;
  font-weight: 600;
}

.user-trigger:hover {
  border-color: var(--accent);
}

.user-avatar {
  width: 27px;
  height: 27px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  background: var(--accent-grad);
  color: #ffffff;
  font-size: 11px;
  font-weight: 800;
}

.user-dropdown {
  position: absolute;
  right: 0;
  top: calc(100% + 8px);
  width: 214px;
  padding: 6px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-glass);
  background: var(--bg-surface-solid);
  box-shadow: var(--shadow-lg);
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
  border-radius: 8px;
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
  gap: 8px;
}

.global-banner {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 11px 16px;
  font-size: 13px;
  border-radius: 14px;
  border: 1px solid var(--border-subtle);
  backdrop-filter: var(--glass-blur);
  flex-wrap: wrap;
}

.global-banner > span {
  flex: 1;
  min-width: 200px;
}

.global-banner.warn {
  background: var(--status-warn-bg);
  border-color: rgba(245, 158, 11, 0.34);
  color: var(--text-primary);
}

.global-banner.warn > svg {
  color: var(--status-warn);
  flex-shrink: 0;
}

.global-banner.info {
  background: var(--status-info-bg);
  border-color: var(--accent-border);
  color: var(--text-primary);
}

.global-banner.info > svg {
  color: var(--status-info);
  flex-shrink: 0;
}

/* Full-Width Content */
.frost-content {
  width: 100%;
  min-width: 0;
  padding-bottom: 24px;
}

/* Mobile Drawer & Bottom Nav */
.mobile-drawer-backdrop {
  position: fixed;
  inset: 0;
  z-index: 80;
  background: rgba(8, 15, 30, 0.54);
  backdrop-filter: blur(4px);
  display: flex;
}

.mobile-drawer {
  width: min(286px, 84vw);
  height: 100%;
  padding: 14px 12px;
  background: var(--bg-surface-solid);
  border-right: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.mobile-drawer-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  border-bottom: 1px solid var(--border-subtle);
  padding-bottom: 8px;
}

.mobile-drawer-head .sidebar-brand {
  border-bottom: 0;
  padding: 0;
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
}

@media (max-width: 820px) {
  .frost-shell {
    padding: 10px 10px 76px;
  }

  .frost-sidebar {
    display: none;
  }

  .mobile-menu-btn {
    display: inline-flex;
  }

  .frost-topbar {
    top: 10px;
  }

  .user-name {
    display: none;
  }

  .mobile-bottom-nav {
    position: fixed;
    left: 10px;
    right: 10px;
    bottom: 10px;
    z-index: 40;
    height: 58px;
    display: grid;
    grid-auto-flow: column;
    grid-auto-columns: minmax(0, 1fr);
    border-radius: 18px;
    border: 1px solid var(--border-glass);
    background: var(--bg-glass);
    backdrop-filter: var(--glass-blur);
    box-shadow: var(--shadow-md);
    padding: 4px;
  }

  .mobile-tab {
    display: flex;
    min-width: 0;
    padding: 0;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 2px;
    border: 0;
    border-radius: 12px;
    background: transparent;
    color: var(--text-secondary);
    font-size: 11px;
    font-weight: 600;
  }

  .mobile-tab.active {
    background: var(--accent-soft);
    color: var(--accent);
  }
}

@media (max-width: 420px) {
  .frost-topbar {
    gap: 4px;
    padding: 0 7px;
  }

  .topbar-left,
  .topbar-right {
    gap: 4px;
  }

  .command-trigger,
  .status-pill {
    justify-content: center;
    width: 32px;
    height: 32px;
    padding: 0;
  }

  .user-trigger {
    padding: 0 5px;
    gap: 3px;
  }
}

@media (max-width: 360px) {
  .topbar-left,
  .topbar-right {
    gap: 2px;
  }

  .user-trigger > svg {
    display: none;
  }
}
</style>

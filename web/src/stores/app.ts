import { computed, reactive } from 'vue'
import { configureApiClient } from '../api/client'
import { authApi, cmsApi, ingestApi, organizeApi, panApi } from '../api/endpoints'
import type { DashboardResponse, DashboardStats, PanAccountState, SyncStatus, UserRole } from '../api/types'

export interface ToastItem {
  id: number
  tone: 'ok' | 'danger' | 'warn' | 'info'
  message: string
}

export interface DirectoryPickerRequest {
  open: boolean
  title: string
  source: 'pan' | 'local'
  localScope: 'pending' | 'output'
  rootLabel: string
  onSelect: ((value: string) => void) | null
}

function emptyAccount(): PanAccountState {
  return { userID: 0, username: '', vip: '', expire: '', usedTB: 0, totalTB: 0, remainTB: 0, ready: false, updated: '' }
}

const savedTheme = (window.localStorage.getItem('direct-frost-theme') as 'dark' | 'light' | null) || 'light'

export const appStore = reactive({
  initialized: false,
  session: {
    authenticated: false,
    username: '',
    role: 'viewer' as UserRole,
    csrf: '',
  },
  theme: savedTheme as 'dark' | 'light',
  sidebarCollapsed: window.localStorage.getItem('direct-v2-sidebar-collapsed') === '1',
  stats: { media: 0, jobs: 0, pending: 0, failed: 0 } as DashboardStats,
  dashboard: null as DashboardResponse | null,
  pan: {
    connected: null as boolean | null,
    loading: false,
    error: '',
    account: emptyAccount(),
    lastLoadedAt: 0,
  },
  sync: {
    running: false,
    mode: '',
    files: 0,
    created: 0,
    unavailable: 0,
    last_run: '',
    last_error: '',
  } as SyncStatus,
  badges: {
    activeIngest: 0,
    waitingMatch: 0,
    pendingReviews: 0,
    failedExecutions: 0,
    migrationReadOnly: false,
    cmsRestartRequired: false,
  },
  toasts: [] as ToastItem[],
  liveLogOpen: false,
  commandOpen: false,
  passwordModalOpen: false,
  directoryPicker: {
    open: false,
    title: '',
    source: 'pan',
    localScope: 'output',
    rootLabel: '',
    onSelect: null,
  } as DirectoryPickerRequest,
})

let toastSeq = 0
let accountPromise: Promise<void> | null = null

export const isAdmin = computed(() => appStore.session.role === 'admin')
export const canWrite = computed(() => appStore.session.role !== 'viewer' && !appStore.badges.migrationReadOnly)

export function applyTheme(mode: 'dark' | 'light') {
  appStore.theme = mode
  document.documentElement.setAttribute('data-theme', mode)
  const meta = document.querySelector('meta[name="theme-color"]')
  if (meta) meta.setAttribute('content', mode === 'dark' ? '#080f1e' : '#edf4ff')
  window.localStorage.setItem('direct-frost-theme', mode)
}

export function toggleTheme() {
  applyTheme(appStore.theme === 'dark' ? 'light' : 'dark')
}

export function toggleSidebar() {
  appStore.sidebarCollapsed = !appStore.sidebarCollapsed
  window.localStorage.setItem('direct-v2-sidebar-collapsed', appStore.sidebarCollapsed ? '1' : '0')
}

export function pushToast(message: string, tone: ToastItem['tone'] = 'ok', duration = 3200) {
  const id = ++toastSeq
  appStore.toasts.push({ id, tone, message })
  if (appStore.toasts.length > 4) appStore.toasts.shift()
  window.setTimeout(() => dismissToast(id), duration)
}

export function dismissToast(id: number) {
  const index = appStore.toasts.findIndex(item => item.id === id)
  if (index >= 0) appStore.toasts.splice(index, 1)
}

export function reportError(err: unknown, fallback = '操作失败') {
  const msg = err instanceof Error ? err.message : String(err || fallback)
  pushToast(msg || fallback, 'danger', 5000)
}

export function openDirectoryPicker(options: {
  title: string
  source: 'pan' | 'local'
  localScope?: 'pending' | 'output'
  rootLabel?: string
  onSelect: (value: string) => void
}) {
  appStore.directoryPicker.title = options.title
  appStore.directoryPicker.source = options.source
  appStore.directoryPicker.localScope = options.localScope || 'output'
  appStore.directoryPicker.rootLabel = options.rootLabel || ''
  appStore.directoryPicker.onSelect = options.onSelect
  appStore.directoryPicker.open = true
}

export function closeDirectoryPicker() {
  appStore.directoryPicker.open = false
  appStore.directoryPicker.onSelect = null
}

configureApiClient({
  getCSRF: () => appStore.session.csrf,
  onUnauthorized: () => {
    appStore.session.authenticated = false
    appStore.session.csrf = ''
  },
  onMigrationReadOnly: () => {
    appStore.badges.migrationReadOnly = true
  },
})

export async function refreshPanAccount(force = false) {
  if (!appStore.session.authenticated) return
  if (!force && appStore.pan.lastLoadedAt && Date.now() - appStore.pan.lastLoadedAt < 60_000) return
  if (accountPromise) return accountPromise
  appStore.pan.loading = true
  accountPromise = (async () => {
    try {
      const value = await panApi.account(force)
      const tb = 1024 ** 4
      appStore.pan.account = {
        userID: value.user_id || 0,
        username: value.username || '',
        vip: value.vip ? `VIP ${value.vip_level || ''}`.trim() : '普通用户',
        expire: value.vip_expire ? new Date(value.vip_expire * 1000).toLocaleDateString('zh-CN') : '',
        usedTB: (value.space_used || 0) / tb,
        totalTB: (value.space_total || 0) / tb,
        remainTB: (value.space_remain ?? Math.max(0, (value.space_total || 0) - (value.space_used || 0))) / tb,
        ready: true,
        updated: value.updated_at || new Date().toISOString(),
      }
      appStore.pan.error = ''
      appStore.pan.connected = true
    } catch (err) {
      appStore.pan.error = err instanceof Error ? err.message : String(err)
    } finally {
      appStore.pan.loading = false
      appStore.pan.lastLoadedAt = Date.now()
    }
  })()
  try {
    await accountPromise
  } finally {
    accountPromise = null
  }
}

export async function refreshGlobalSummary() {
  if (!appStore.session.authenticated) return
  const [dashRes, syncRes, reviewsRes, jobsRes, cmsRes] = await Promise.allSettled([
    panApi.dashboard(),
    ingestApi.syncStatus(),
    organizeApi.reviews({ status: 'pending', limit: 1, offset: 0 }),
    ingestApi.listJobs(),
    cmsApi.status(),
  ])
  if (dashRes.status === 'fulfilled') {
    appStore.dashboard = dashRes.value
    Object.assign(appStore.stats, dashRes.value.stats || {})
    if (typeof dashRes.value.cookie_ok === 'boolean') appStore.pan.connected = dashRes.value.cookie_ok
    if (Array.isArray(dashRes.value.failed_executions)) {
      appStore.badges.failedExecutions = dashRes.value.failed_executions.length
    }
  }
  if (syncRes.status === 'fulfilled') {
    Object.assign(appStore.sync, syncRes.value)
  }
  if (reviewsRes.status === 'fulfilled') {
    appStore.badges.pendingReviews = reviewsRes.value.stats?.attention ?? 0
  }
  if (jobsRes.status === 'fulfilled') {
    const items = jobsRes.value.items || []
    appStore.badges.activeIngest = items.filter(j =>
      ['queued', 'transferring', 'received', 'matching', 'organizing', 'verifying', 'retry'].includes(j.status),
    ).length
    appStore.badges.waitingMatch = items.filter(j =>
      ['waiting_match', 'needs_confirmation', 'unrecognized'].includes(j.status),
    ).length
  }
  if (cmsRes.status === 'fulfilled') {
    appStore.badges.migrationReadOnly = cmsRes.value.read_only_active === true
    appStore.badges.cmsRestartRequired = cmsRes.value.restart_required === true
  }
}

export async function restoreSession() {
  applyTheme(appStore.theme)
  try {
    const info = await authApi.session()
    appStore.session.authenticated = Boolean(info.authenticated)
    appStore.session.csrf = info.csrf || ''
    appStore.session.username = info.username || ''
    appStore.session.role = info.role || 'admin'
    if (appStore.session.authenticated) {
      // Do not block initial shell/dashboard render on external 115 account fetch.
      void refreshPanAccount(false)
      await refreshGlobalSummary()
    }
  } catch {
    appStore.session.authenticated = false
  } finally {
    appStore.initialized = true
  }
}

export async function signIn(username: string, password: string) {
  const info = await authApi.login(username, password)
  appStore.session.authenticated = true
  appStore.session.csrf = info.csrf || ''
  appStore.session.username = info.username || username
  appStore.session.role = info.role || 'admin'
  await Promise.allSettled([refreshGlobalSummary(), refreshPanAccount(true)])
}

export async function signOut() {
  try {
    await authApi.logout()
  } catch {
    // ignore expired session on logout
  }
  appStore.session.authenticated = false
  appStore.session.csrf = ''
  appStore.session.username = ''
  appStore.session.role = 'viewer'
  appStore.dashboard = null
  appStore.pan.connected = null
  appStore.pan.account = emptyAccount()
  appStore.pan.error = ''
  appStore.pan.lastLoadedAt = 0
}

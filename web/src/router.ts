import { reactive } from 'vue'

export type RouteSection = 'dashboard' | 'ingest' | 'organize' | 'files' | 'observability' | 'policies' | 'settings' | 'demo'
export type IngestTab = 'transfers' | 'subscriptions' | 'uploads' | 'sync'
export type OrganizeTab = 'records' | 'reviews' | 'executions'
export type ObservabilityTab = 'logs' | 'playback' | 'transfers' | 'cache' | 'scheduler'
export type PoliciesTab = 'version' | 'templates' | 'classification'
export type SettingsTab = 'pan' | 'directories' | 'jellyfin' | 'tmdb' | 'wecom' | 'uploads' | 'cms' | 'advanced' | 'users'

export interface RouteState {
  section: RouteSection
  sub: string
  query: Record<string, string>
}

const VALID_TABS: Record<RouteSection, string[]> = {
  dashboard: [''],
  ingest: ['transfers', 'subscriptions', 'uploads', 'sync'],
  organize: ['records', 'reviews', 'executions'],
  files: ['output', 'pending', 'pan', 'diagnose'],
  observability: ['logs', 'playback', 'transfers', 'cache', 'scheduler'],
  policies: ['version', 'templates', 'classification'],
  settings: ['pan', 'directories', 'jellyfin', 'tmdb', 'wecom', 'uploads', 'cms', 'advanced', 'users'],
  demo: ['frost', 'obsidian', 'linear'],
}

function parseLocation(): RouteState {
  const path = window.location.pathname.replace(/\/+$/, '') || '/'
  const parts = path.split('/').filter(Boolean)
  const sp = new URLSearchParams(window.location.search)
  const query: Record<string, string> = {}
  sp.forEach((v, k) => {
    query[k] = v
  })

  if (parts.length === 0 || parts[0] === 'prototype-b' || parts[0] === 'dashboard') {
    return { section: 'dashboard', sub: '', query }
  }
  const head = parts[0] as RouteSection
  if (head in VALID_TABS) {
    const allowed = VALID_TABS[head]
    const sub = parts[1] && allowed.includes(parts[1]) ? parts[1] : allowed[0]
    return { section: head, sub, query }
  }
  return { section: 'dashboard', sub: '', query }
}

export const route = reactive<RouteState>(parseLocation())

export function buildPath(section: RouteSection, sub = '', query?: Record<string, string | undefined>): string {
  const allowed = VALID_TABS[section]
  const resolvedSub = sub && allowed.includes(sub) ? sub : allowed[0]
  let pathname = section === 'dashboard' ? '/' : resolvedSub ? `/${section}/${resolvedSub}` : `/${section}`
  if (query) {
    const sp = new URLSearchParams()
    for (const [k, v] of Object.entries(query)) {
      if (v) sp.set(k, v)
    }
    const qs = sp.toString()
    if (qs) pathname += `?${qs}`
  }
  return pathname
}

export function navigateTo(section: RouteSection, sub = '', query?: Record<string, string | undefined>) {
  const allowed = VALID_TABS[section]
  const resolvedSub = sub && allowed.includes(sub) ? sub : allowed[0]
  const nextQuery: Record<string, string> = {}
  if (query) {
    for (const [k, v] of Object.entries(query)) {
      if (v) nextQuery[k] = v
    }
  }
  route.section = section
  route.sub = resolvedSub
  route.query = nextQuery
  const url = buildPath(section, resolvedSub, query)
  if (window.location.pathname + window.location.search !== url) {
    window.history.pushState({ section, sub: resolvedSub }, '', url)
  }
  window.scrollTo({ top: 0, behavior: 'smooth' })
}

window.addEventListener('popstate', () => {
  const next = parseLocation()
  route.section = next.section
  route.sub = next.sub
  route.query = next.query
})

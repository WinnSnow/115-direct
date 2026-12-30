import { reactive } from 'vue'

export type RouteSection = 'dashboard' | 'discover' | 'search' | 'ingest' | 'library' | 'sources' | 'policies' | 'observability' | 'settings' | 'demo'
export type IngestTab = 'transfers' | 'subscriptions' | 'offline' | 'qbit' | 'uploads' | 'sync'
export type LibraryTab = 'records' | 'files' | 'attention'
export type PoliciesTab = 'version' | 'templates' | 'classification' | 'subtitles' | 'scheduler'
export type ObservabilityTab = 'diagnose' | 'health' | 'playback' | 'logs'
export type SettingsTab = 'pan' | 'qbit' | 'cms-sync' | 'jellyfin' | 'tmdb' | 'wecom' | 'system' | 'users'

export interface RouteState {
  section: RouteSection
  sub: string
  query: Record<string, string>
}

const VALID_TABS: Record<RouteSection, string[]> = {
  dashboard: [''],
  discover: [''],
  search: [''],
  ingest: ['transfers', 'subscriptions', 'offline', 'qbit', 'uploads', 'sync'],
  library: ['records', 'files', 'attention'],
  sources: ['', 'live', 'clients', 'settings'],
  policies: ['version', 'templates', 'classification', 'subtitles', 'scheduler'],
  observability: ['diagnose', 'health', 'playback', 'logs'],
  settings: ['pan', 'qbit', 'cms-sync', 'jellyfin', 'tmdb', 'wecom', 'system', 'users'],
  demo: ['subscriptions', 'transfers', 'frost', 'obsidian', 'linear'],
}

// Keep bookmarks working when a panel moves to a different section.
function resolveAlias(rawSection: string, rawSub: string, query: Record<string, string>): RouteState {
  const q = { ...query }
  const oldDiscovery = rawSection === 'ingest' && (rawSub === 'discover' || (rawSub === 'subscriptions' && q.mode === 'discover'))
  if (rawSection === 'discover' || oldDiscovery) {
    delete q.mode
    // Resolve old keyword bookmarks before mounting the chart view.
    return { section: q.q?.trim() ? 'search' : 'discover', sub: '', query: q }
  }
  if (rawSection === 'organize') {
    if (rawSub === 'reviews' || rawSub === 'executions') {
      return { section: 'library', sub: 'attention', query: q }
    }
    return { section: 'library', sub: 'records', query: q }
  }
  if (rawSection === 'files') {
    if (rawSub === 'diagnose') {
      return { section: 'observability', sub: 'diagnose', query: q }
    }
    if (rawSub === 'output' || rawSub === 'pending' || rawSub === 'pan') {
      q.scope = rawSub
    }
    return { section: 'library', sub: 'files', query: q }
  }
  if (rawSection === 'observability') {
    if (rawSub === 'scheduler') return { section: 'policies', sub: 'scheduler', query: q }
    if (rawSub === 'cache') return { section: 'settings', sub: 'tmdb', query: q }
    if (rawSub === 'transfers') return { section: 'ingest', sub: 'transfers', query: q }
  }
  if (rawSection === 'settings') {
    if (rawSub === 'directories') {
      q.panel = q.panel || 'directories'
      return { section: 'settings', sub: 'pan', query: q }
    }
    if (rawSub === 'uploads') return { section: 'ingest', sub: 'uploads', query: q }
    if (rawSub === 'cms') {
      q.panel = q.panel || 'cms'
      return { section: 'settings', sub: 'system', query: q }
    }
    if (rawSub === 'advanced') return { section: 'settings', sub: 'system', query: q }
  }
  if (rawSection in VALID_TABS) {
    const section = rawSection as RouteSection
    const allowed = VALID_TABS[section]
    const sub = rawSub && allowed.includes(rawSub) ? rawSub : allowed[0]
    return { section, sub, query: q }
  }
  return { section: 'dashboard', sub: '', query: q }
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
  const resolved = resolveAlias(parts[0], parts[1] || '', query)
  if (resolved.section === 'search' && parts[0] !== 'search') {
    window.history.replaceState(window.history.state, '', buildPath('search', '', resolved.query))
  }
  return resolved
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

export function navigateTo(section: RouteSection | string, sub = '', query?: Record<string, string | undefined>) {
  const cleanQuery: Record<string, string> = {}
  if (query) {
    for (const [k, v] of Object.entries(query)) {
      if (v) cleanQuery[k] = v
    }
  }
  const resolved = resolveAlias(section, sub, cleanQuery)
  route.section = resolved.section
  route.sub = resolved.sub
  route.query = resolved.query
  const url = buildPath(resolved.section, resolved.sub, resolved.query)
  if (window.location.pathname + window.location.search !== url) {
    window.history.pushState({ section: resolved.section, sub: resolved.sub }, '', url)
  }
  window.scrollTo({ top: 0, behavior: 'smooth' })
}

// Discard a one-shot navigation intent without adding a second history entry.
export function clearRouteQuery() {
  route.query = {}
  window.history.replaceState(window.history.state, '', buildPath(route.section, route.sub))
}

window.addEventListener('popstate', () => {
  const next = parseLocation()
  route.section = next.section
  route.sub = next.sub
  route.query = next.query
})

<script setup lang="ts">
import {
  ArrowDownToLine,
  ArrowLeft,
  ArrowRight,
  Compass,
  Film,
  History,
  Magnet,
  RefreshCw,
  Search,
  Sparkles,
  Tv,
  Wrench,
  X,
} from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { ingestApi, offlineApi, rssApi } from '../api/endpoints'
import type { DiscoverMediaItem, RSSSubscription } from '../api/types'
import MediaPosterGrid from '../components/MediaPosterGrid.vue'
import { useMediaList } from '../composables/useMediaList'
import { navigateTo, route } from '../router'
import { canWrite, pushToast, refreshGlobalSummary, reportError } from '../stores/app'

const HISTORY_KEY = 'direct115.media_search.history.v1'

type Kind = '' | 'movie' | 'tv'

const inputEl = ref<HTMLInputElement>()
const searchInput = ref('')
const activeQuery = computed(() => (route.query.q || '').trim())
const kindFilter = computed<Kind>(() => {
  const kind = route.query.kind
  return kind === 'movie' || kind === 'tv' ? kind : ''
})
// Filtering the search results should not switch the chart we return to.
const chartKindOnEntry = route.query.source ? kindFilter.value : ''
const cardSort = ref<'relevance' | 'year_desc' | 'year_asc' | 'rating_desc'>('relevance')
const { items: results, loading, failed, page, hasMore, fallback, load, reset } = useMediaList((page, signal) =>
  rssApi.searchMedia({ q: activeQuery.value, kind: kindFilter.value || undefined, page }, signal),
)

const quickSubmitting = ref(false)

// Recent search history
const recentQueries = ref<string[]>(readHistory())

function readHistory(): string[] {
  try {
    const raw = localStorage.getItem(HISTORY_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    if (Array.isArray(parsed)) return parsed.filter(x => typeof x === 'string' && x.trim()).slice(0, 10)
  } catch {
    // ignore
  }
  return []
}

function saveHistory(q: string) {
  const clean = q.trim()
  if (!clean || clean.length > 60 || isShareLink(clean) || isOfflineLink(clean)) return
  const next = [clean, ...recentQueries.value.filter(x => x.toLowerCase() !== clean.toLowerCase())].slice(0, 10)
  recentQueries.value = next
  try {
    localStorage.setItem(HISTORY_KEY, JSON.stringify(next))
  } catch {
    // ignore
  }
}

function removeHistoryItem(q: string) {
  recentQueries.value = recentQueries.value.filter(x => x !== q)
  try {
    localStorage.setItem(HISTORY_KEY, JSON.stringify(recentQueries.value))
  } catch {
    // ignore
  }
}

function clearHistory() {
  recentQueries.value = []
  try {
    localStorage.removeItem(HISTORY_KEY)
  } catch {
    // ignore
  }
}

function isShareLink(val: string): boolean {
  return /https?:\/\/[^\s]*(?:115\.com|115cdn\.com|anxia\.com)\/s\//i.test(val.trim())
}

function isOfflineLink(val: string): boolean {
  return /(?:^|\s)(?:magnet:\?|ed2k:\/\/)/i.test(val.trim())
}

const detectedLinkKind = computed<'' | 'share' | 'offline'>(() => {
  const raw = searchInput.value.trim()
  if (!raw) return ''
  if (isShareLink(raw)) return 'share'
  if (isOfflineLink(raw)) return 'offline'
  return ''
})

async function submitDirectLink() {
  const raw = searchInput.value.trim()
  if (!raw || !canWrite.value || quickSubmitting.value) return
  quickSubmitting.value = true
  try {
    if (isShareLink(raw)) {
      const job = await ingestApi.createJob({ url: raw })
      pushToast(job.duplicate ? '该分享任务已存在，已复用原任务' : '已加入 115 分享转存队列', 'ok')
      searchInput.value = ''
      void refreshGlobalSummary()
      navigateTo('ingest', 'transfers')
      return
    }
    if (isOfflineLink(raw)) {
      const normalized = raw.replace(/\s+(?=(?:magnet:\?|ed2k:\/\/))/gi, '\n')
      const res = await offlineApi.add({ text: normalized })
      pushToast(`已提交 ${res.submitted || 1} 条 115 离线下载任务`, 'ok')
      searchInput.value = ''
      navigateTo('ingest', 'offline')
    }
  } catch (err) {
    reportError(err, '投递链接失败')
  } finally {
    quickSubmitting.value = false
  }
}

// The URL is the only trigger for a new search, including dashboard, ⌘K,
// discovery and back/forward navigation. An empty route does no catalog I/O.
watch([activeQuery, kindFilter], ([q]) => {
  searchInput.value = q
  if (!q || isShareLink(q) || isOfflineLink(q)) {
    reset()
    cardSort.value = 'relevance'
    return
  }
  saveHistory(q)
  void load()
}, { immediate: true })

function onSubmitSearch() {
  if (detectedLinkKind.value) {
    void submitDirectLink()
    return
  }
  const q = searchInput.value.trim()
  if (!q) return
  if (q === activeQuery.value) {
    if (!loading.value) void load()
    return
  }
  navigateTo('search', '', { q, kind: kindFilter.value || undefined, source: route.query.source })
}

function selectKind(kind: Kind) {
  if (kind !== kindFilter.value) {
    navigateTo('search', '', { q: activeQuery.value, kind: kind || undefined, source: route.query.source })
  }
}

function clearQuery() {
  searchInput.value = ''
  navigateTo('search')
  inputEl.value?.focus()
}

function openDiscovery() {
  const source = route.query.source
  navigateTo('discover', '', { source, kind: source ? chartKindOnEntry : undefined })
}

function fillExample(q: string) {
  searchInput.value = q
  inputEl.value?.focus()
}

function pickHistory(q: string) {
  searchInput.value = q
  onSubmitSearch()
}

function goRawManualSearch(q?: string) {
  const kw = (q ?? (searchInput.value.trim() || activeQuery.value)).trim()
  navigateTo('ingest', 'subscriptions', {
    mode: 'raw',
    q: kw || undefined,
  })
}

const displayedResults = computed(() => {
  const list = [...results.value]
  if (cardSort.value === 'year_desc') {
    list.sort((a, b) => (b.year || 0) - (a.year || 0))
  } else if (cardSort.value === 'year_asc') {
    list.sort((a, b) => (a.year || 9999) - (b.year || 9999))
  } else if (cardSort.value === 'rating_desc') {
    const ra = (x: DiscoverMediaItem) => x.rating || x.douban_rating || 0
    list.sort((a, b) => ra(b) - ra(a))
  }
  return list
})

const movieCount = computed(() => results.value.filter(i => i.kind === 'movie').length)
const tvCount = computed(() => results.value.filter(i => i.kind === 'tv').length)

// Detect same-title multi-version disambiguation (e.g. 怒火救援 1987 / 2004 / 2026)
const multiYearHint = computed(() => {
  if (results.value.length < 2) return ''
  const years = [...new Set(results.value.map(i => i.year).filter((y): y is number => Boolean(y && y > 1900)))]
  if (years.length >= 2) {
    const sorted = years.sort((a, b) => b - a).slice(0, 5)
    return `找到多个年份的作品（${sorted.join(' / ')}），请选择对应版本再找资源或追更。`
  }
  return ''
})

function onWorkSubscribed(target: DiscoverMediaItem, sub: RSSSubscription) {
  target.subscribed = true
  target.subscription_id = sub.id
}
</script>

<template>
  <div class="page-stack search-hub">
    <section class="module-hero tone-blue">
      <div class="module-hero-row">
        <div class="module-hero-brand">
          <span class="module-emblem blue" aria-hidden="true"><Search :size="19" /></span>
          <div class="module-hero-copy">
            <h1 class="module-hero-title">搜片与找源</h1>
            <p class="module-hero-sub">选定作品和年份，再查找 115 分享、PT 种子和磁力链接，或开启追更。</p>
          </div>
        </div>
        <div class="page-actions">
          <button v-if="route.query.source" type="button" class="btn btn-sm" @click="openDiscovery">
            <ArrowLeft :size="13" /> 返回榜单
          </button>
          <button v-if="!activeQuery || failed" type="button" class="btn btn-sm" @click="goRawManualSearch()">
            <Wrench :size="13" /> 手动搜源
          </button>
        </div>
      </div>

      <form class="sh-bar" role="search" @submit.prevent="onSubmitSearch">
        <Search :size="17" class="sh-bar-ico" />
        <input
          ref="inputEl"
          v-model="searchInput"
          type="text"
          class="sh-input"
          aria-label="搜索影视作品"
          placeholder="片名、豆瓣或 IMDb"
          title="支持片名加年份、豆瓣链接、IMDb 或 TMDB 编号"
          autofocus
          @input="!searchInput && activeQuery && clearQuery()"
        />
        <button
          v-if="searchInput"
          type="button"
          class="btn btn-ghost btn-sm btn-icon"
          aria-label="清空输入"
          @click="clearQuery"
        >
          <X :size="15" />
        </button>
        <button
          type="submit"
          class="btn btn-primary sh-submit"
          :disabled="!searchInput.trim() || quickSubmitting || (loading && searchInput.trim() === activeQuery) || (!!detectedLinkKind && !canWrite)"
        >
          <RefreshCw v-if="loading || quickSubmitting" :size="14" class="spin" />
          <Search v-else :size="14" />
          <span>{{ detectedLinkKind === 'share' ? '立即转存' : detectedLinkKind === 'offline' ? '提交离线' : '搜作品' }}</span>
        </button>
      </form>

      <!-- Smart Direct Link Callout if user pasted a 115 share or magnet -->
      <div v-if="detectedLinkKind" class="sh-direct-callout">
        <ArrowDownToLine v-if="detectedLinkKind === 'share'" :size="15" />
        <Magnet v-else :size="15" />
        <span>
          检测到{{ detectedLinkKind === 'share' ? ' 115 分享链接' : '磁力 / ED2K 离线链接' }}，无需搜词条即可直接入库
        </span>
        <button
          type="button"
          class="btn btn-primary btn-sm"
          :disabled="!canWrite || quickSubmitting"
          @click="submitDirectLink"
        >
          {{ detectedLinkKind === 'share' ? '一键转存入库' : '一键 115 离线' }}
        </button>
      </div>

      <!-- Recent Searches Strip -->
      <div v-else-if="recentQueries.length > 0 && !activeQuery" class="sh-history-row">
        <span class="sh-hist-lbl"><History :size="12" /> 最近搜过：</span>
        <div class="sh-hist-chips">
          <span v-for="q in recentQueries" :key="q" class="sh-hist-chip">
            <button type="button" class="sh-hist-txt" :title="q" @click="pickHistory(q)">{{ q }}</button>
            <button type="button" class="sh-hist-del" aria-label="移除记录" @click="removeHistoryItem(q)">
              <X :size="10" />
            </button>
          </span>
        </div>
        <button type="button" class="sh-clear-btn" @click="clearHistory">清空</button>
      </div>
    </section>

    <section v-if="!activeQuery && !detectedLinkKind" class="card sh-start">
      <div class="sh-examples">
        <h2 class="card-title"><Sparkles :size="15" /> 搜索示例</h2>
        <div class="pill-row">
          <button type="button" class="pill" @click="fillExample('怒火救援 2004')">片名 + 年份 · 怒火救援 2004</button>
          <button type="button" class="pill" @click="fillExample('tt0328107')">IMDb · tt0328107</button>
          <button type="button" class="pill" @click="fillExample('tmdb:movie:9509')">TMDB · tmdb:movie:9509</button>
        </div>
        <p class="card-desc">也可以直接粘贴 115 分享、磁力或 ED2K 链接，提交转存或离线下载。</p>
      </div>
      <button type="button" class="btn sh-discover-link" @click="openDiscovery">
        <Compass :size="15" /> 浏览发现榜单 <ArrowRight :size="13" />
      </button>
    </section>

    <section v-else-if="activeQuery && !detectedLinkKind" class="card sh-results-card" :aria-busy="loading">
      <div class="sh-toolbar">
        <div class="sh-toolbar-left">
          <div class="sub-seg-bar" role="group" aria-label="筛选作品类型">
            <button
              type="button"
              class="sub-seg-btn"
              :class="{ active: kindFilter === '' }"
              :aria-pressed="kindFilter === ''"
              @click="selectKind('')"
            >
              全部<template v-if="!kindFilter && results.length"> ({{ results.length }})</template>
            </button>
            <button
              type="button"
              class="sub-seg-btn"
              :class="{ active: kindFilter === 'movie' }"
              :aria-pressed="kindFilter === 'movie'"
              @click="selectKind('movie')"
            >
              <Film :size="12" /> 电影<template v-if="kindFilter !== 'tv' && results.length"> ({{ movieCount }})</template>
            </button>
            <button
              type="button"
              class="sub-seg-btn"
              :class="{ active: kindFilter === 'tv' }"
              :aria-pressed="kindFilter === 'tv'"
              @click="selectKind('tv')"
            >
              <Tv :size="12" /> 剧集<template v-if="kindFilter !== 'movie' && results.length"> ({{ tvCount }})</template>
            </button>
          </div>

          <select v-model="cardSort" class="select sh-sort-select" aria-label="作品排序">
            <option value="relevance">综合相关度</option>
            <option value="year_desc">年份从新到旧</option>
            <option value="year_asc">年份从旧到新</option>
            <option value="rating_desc">评分从高到低</option>
          </select>
        </div>

        <button v-if="results.length" type="button" class="sh-raw-escape" @click="goRawManualSearch(activeQuery)">
          <span>按「{{ activeQuery }}」</span>手动搜源
          <ArrowRight :size="13" />
        </button>
      </div>

      <div v-if="multiYearHint" class="sh-disambig-banner">
        <Sparkles :size="14" />
        <span>{{ multiYearHint }}</span>
      </div>

      <div v-if="fallback" class="sh-disambig-banner warn">
        <span>{{ fallback }}</span>
      </div>

      <div v-if="loading && !results.length" class="empty-state" role="status">
        <RefreshCw :size="22" class="spin" />
        <strong>正在联合检索 TMDB 与豆瓣词条…</strong>
      </div>
      <div v-else-if="!failed && !results.length" class="empty-state">
        <Search :size="24" />
        <strong>未找到与「{{ activeQuery }}」匹配的作品</strong>
        <span>试试其他片名或年份，网盘合集等没有词条的内容可以手动搜源。</span>
        <div class="page-actions">
          <button type="button" class="btn btn-primary btn-sm" @click="goRawManualSearch(activeQuery)">
            <Search :size="13" /> 按原词搜源
          </button>
          <button type="button" class="btn btn-sm" @click="clearQuery">重新搜索</button>
        </div>
      </div>

      <MediaPosterGrid
        v-if="results.length"
        :items="displayedResults"
        show-overview
        initial-tab="resources"
        @subscribed="onWorkSubscribed"
      />

      <div v-if="failed" class="empty-state" role="alert">
        <strong>{{ results.length ? '下一页加载失败' : '搜索作品失败' }}</strong>
        <button type="button" class="btn btn-sm" @click="load(page > 0)"><RefreshCw :size="13" /> 重新加载</button>
      </div>
      <div v-else-if="hasMore" class="sh-more-row">
        <button
          type="button"
          class="btn btn-sm"
          :disabled="loading"
          @click="load(true)"
        >
          <RefreshCw v-if="loading" :size="13" class="spin" />
          <span>{{ loading ? '加载中…' : '加载更多匹配词条' }}</span>
        </button>
      </div>
    </section>
  </div>
</template>

<style scoped>
.sh-bar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 5px 6px 5px 14px;
  border-radius: 14px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset, var(--bg-elevated));
  transition: border-color 0.16s ease, box-shadow 0.16s ease;
}

.sh-bar:focus-within {
  border-color: var(--accent);
  box-shadow: 0 0 0 3px var(--accent-soft);
}

.sh-bar-ico {
  color: var(--text-muted);
  flex-shrink: 0;
}

.sh-input {
  flex: 1;
  min-width: 0;
  height: 36px;
  border: 0;
  background: transparent;
  color: var(--text-primary);
  font-size: 14px;
  outline: none;
}

.sh-submit {
  height: 36px;
  padding: 0 18px;
  border-radius: 10px;
  flex-shrink: 0;
}

.sh-direct-callout {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px 12px;
  border-radius: var(--radius-md);
  background: var(--accent-soft);
  border: 1px solid var(--accent-border);
  color: var(--accent);
  font-size: 12.5px;
  font-weight: 600;
}

.sh-direct-callout span {
  flex: 1;
}

.sh-history-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  font-size: 12px;
}

.sh-hist-lbl {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--text-muted);
}

.sh-hist-chips {
  display: flex;
  min-width: 0;
  max-width: 100%;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.sh-hist-chip {
  display: inline-flex;
  align-items: center;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  overflow: hidden;
}

.sh-hist-txt {
  padding: 3px 8px 3px 10px;
  border: 0;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  cursor: pointer;
}

.sh-hist-txt:hover {
  color: var(--accent);
}

.sh-hist-del {
  padding: 3px 7px 3px 3px;
  border: 0;
  background: transparent;
  color: var(--text-muted);
  display: inline-flex;
  cursor: pointer;
}

.sh-clear-btn {
  border: 0;
  background: transparent;
  color: var(--text-muted);
  font-size: 11.5px;
  cursor: pointer;
}

/* Results Card */
.sh-results-card {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 16px 18px;
}

.sh-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.sh-toolbar-left {
  display: flex;
  align-items: center;
  min-width: 0;
  gap: 8px;
  flex-wrap: wrap;
}

.sh-sort-select {
  width: auto;
  min-height: 36px;
  font-size: 12.5px;
  padding: 0 28px 0 10px;
}

.sh-raw-escape {
  display: inline-flex;
  white-space: nowrap;
  align-items: center;
  gap: 5px;
  padding: 6px 11px;
  border-radius: 999px;
  border: 1px dashed var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.sh-raw-escape:hover {
  border-color: var(--accent);
  color: var(--accent);
}

.sh-disambig-banner {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  border-radius: var(--radius-sm);
  background: rgba(59, 130, 246, 0.09);
  border: 1px solid rgba(59, 130, 246, 0.24);
  color: var(--accent);
  font-size: 12.5px;
  font-weight: 600;
}

.sh-disambig-banner.warn {
  background: rgba(245, 158, 11, 0.1);
  border-color: rgba(245, 158, 11, 0.28);
  color: #d97706;
}

.sh-more-row {
  display: flex;
  justify-content: center;
  padding-top: 6px;
}

.sh-start {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 18px;
  flex-wrap: wrap;
}

.sh-examples {
  display: grid;
  gap: 12px;
  min-width: 0;
}

.sh-examples .card-title {
  display: flex;
  align-items: center;
  gap: 7px;
}

.sh-examples .card-title svg,
.sh-discover-link {
  color: var(--accent);
}

.sh-hist-chip,
.sh-raw-escape {
  max-width: 100%;
}

.sh-hist-txt,
.sh-raw-escape span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sh-raw-escape svg,
.sh-disambig-banner svg,
.sh-hist-del {
  flex-shrink: 0;
}

.sh-results-card .empty-state {
  overflow-wrap: anywhere;
}

@media (max-width: 980px) {
  .module-hero-sub { display: none; }
}

@media (max-width: 640px) {
  .module-hero, .sh-results-card { padding: 14px; }
  .module-hero-row, .module-hero-brand { gap: 8px; }
  .module-emblem { width: 34px; height: 34px; }
  .page-actions .btn { padding: 0 8px; }
  .sh-bar { gap: 5px; padding-left: 10px; }
  .sh-submit { padding: 0 10px; }
  .sh-toolbar-left { display: contents; }
  .sh-toolbar .sub-seg-bar { width: 100%; }
  .sh-toolbar .sub-seg-btn { flex: 1; justify-content: center; gap: 4px; padding: 0 5px; }
  .sh-raw-escape span { display: none; }
  .sh-direct-callout { flex-wrap: wrap; }
  .sh-direct-callout span { min-width: 150px; }
}
</style>

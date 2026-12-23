<script setup lang="ts">
import { ArrowRight, Compass, Film, Plus, RefreshCw, Rss, Search, Tv, Wrench } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { rssApi } from '../api/endpoints'
import type { DiscoverMediaItem, DiscoverSourceId } from '../api/types'
import MediaPosterGrid from '../components/MediaPosterGrid.vue'
import { useMediaList } from '../composables/useMediaList'
import { navigateTo, route } from '../router'
import { rssPanelMode, subscriptionsTabMode } from '../stores/rssSearchState'

type Kind = DiscoverMediaItem['kind']
const kinds = [
  { id: '', label: '全部', icon: null },
  { id: 'tv', label: '剧集', icon: Tv },
  { id: 'movie', label: '电影', icon: Film },
] as const

const providers = [
  { id: 'tmdb', label: 'TMDB' },
  { id: 'douban', label: '豆瓣' },
]
const categories: Array<{ id: DiscoverSourceId; label: string; kind: Kind }> = [
  { id: 'tmdb_cn_tv', label: '国产热播', kind: 'tv' },
  { id: 'tmdb_on_the_air', label: '正在播出', kind: 'tv' },
  { id: 'tmdb_trending_tv', label: '本周热剧', kind: 'tv' },
  { id: 'tmdb_us_tv', label: '欧美热剧', kind: 'tv' },
  { id: 'tmdb_jpkr_tv', label: '日韩剧集', kind: 'tv' },
  { id: 'tmdb_anime', label: '热门动漫', kind: 'tv' },
  { id: 'tmdb_trending_movie', label: '热门电影', kind: 'movie' },
  { id: 'tmdb_now_playing', label: '院线新片', kind: 'movie' },
  { id: 'douban_tv', label: '国产热剧', kind: 'tv' },
  { id: 'douban_tv_hot', label: '全球热剧', kind: 'tv' },
  { id: 'douban_movie', label: '院线热映', kind: 'movie' },
  { id: 'douban_movie_top', label: '热门电影', kind: 'movie' },
]

const kind = computed<Kind | ''>(() => {
  const value = route.query.kind
  return value === 'movie' || value === 'tv' ? value : ''
})
const input = ref('')
const groups = computed(() => providers.map(provider => ({
  ...provider,
  categories: categories.filter(cat => cat.id.startsWith(provider.id) && (!kind.value || cat.kind === kind.value)),
})))

// Each chart contains only one kind. Stay with the same provider when switching
// from a series chart to movies, instead of requesting a contradictory filter.
function sourceFor(source: string, filter: Kind | ''): DiscoverSourceId {
  const available = categories.filter(cat => !filter || cat.kind === filter)
  const id = source === 'tmdb_on_air' ? 'tmdb_on_the_air' : source
  const provider = id.startsWith('douban_') ? 'douban_' : 'tmdb_'
  return (available.find(cat => cat.id === id) || available.find(cat => cat.id.startsWith(provider)) || available[0]).id
}

const activeSource = computed(() => sourceFor(route.query.source || '', kind.value))
const { items, loading, failed, page, hasMore, fallback, load } = useMediaList((page, signal) =>
  rssApi.discover({ source: activeSource.value, kind: kind.value || undefined, page }, signal),
)

// Changing the filter without changing the chart does not need another fetch.
watch(activeSource, () => void load(), { immediate: true })

function browse(source: DiscoverSourceId, filter: Kind | '') {
  navigateTo('discover', '', {
    source: source === categories[0].id ? undefined : source,
    kind: filter || undefined,
  })
}

function selectKind(filter: Kind | '') {
  browse(sourceFor(activeSource.value, filter), filter)
}

function submitSearch() {
  const q = input.value.trim()
  if (!q) return
  navigateTo('search', '', { q, kind: kind.value || undefined, source: activeSource.value })
}

function openSubscriptionPanel(mode: 'subs' | 'search') {
  subscriptionsTabMode.value = 'rss'
  rssPanelMode.value = mode
  navigateTo('ingest', 'subscriptions')
}

function openManualSearch() {
  const q = input.value.trim()
  if (q) navigateTo('ingest', 'subscriptions', { mode: 'raw', q })
  else openSubscriptionPanel('search')
}
</script>

<template>
  <div class="page-stack discover-page">
    <section class="module-hero tone-blue">
      <div class="module-hero-row">
        <div class="module-hero-brand">
          <span class="module-emblem blue" aria-hidden="true"><Compass :size="20" /></span>
          <div class="module-hero-copy">
            <h1 class="module-hero-title">发现</h1>
            <p class="module-hero-sub">浏览 TMDB 和豆瓣榜单，选好作品就能找资源或追更。</p>
          </div>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-sm" @click="openSubscriptionPanel('subs')"><Rss :size="13" /> 我的订阅</button>
          <button type="button" class="btn btn-sm" @click="openManualSearch"><Wrench :size="13" /> 手动搜源</button>
        </div>
      </div>
      <div class="module-hero-row discover-tools">
        <div class="sub-seg-bar" role="group" aria-label="作品类型">
          <button
            v-for="option in kinds"
            :key="option.id"
            type="button"
            class="sub-seg-btn"
            :class="{ active: kind === option.id }"
            :aria-pressed="kind === option.id"
            @click="selectKind(option.id)"
          >
            <component :is="option.icon" v-if="option.icon" :size="13" />
            {{ option.label }}
          </button>
        </div>
        <form class="discover-search" role="search" @submit.prevent="submitSearch">
          <label class="search-box">
            <Search :size="15" />
            <input
              v-model="input"
              type="search"
              class="input"
              aria-label="搜索影视作品"
              placeholder="片名、豆瓣或 IMDb"
              title="支持片名加年份、豆瓣链接、IMDb 或 TMDB 编号"
            />
          </label>
          <button type="submit" class="btn btn-primary" :disabled="!input.trim()">
            去搜片 <ArrowRight :size="13" />
          </button>
        </form>
      </div>
    </section>

    <section class="card discover-panel" :aria-busy="loading">
      <div class="discover-charts">
        <div v-for="group in groups" :key="group.id" class="chart-row" role="group" :aria-label="group.label + ' 榜单'">
          <strong>{{ group.label }}</strong>
          <div class="pill-row">
            <button
              v-for="cat in group.categories"
              :key="cat.id"
              type="button"
              class="pill"
              :class="{ active: activeSource === cat.id }"
              :aria-pressed="activeSource === cat.id"
              @click="browse(cat.id, kind)"
            >
              {{ cat.label }}
            </button>
          </div>
        </div>
      </div>

      <div v-if="fallback" class="callout warn" role="status">{{ fallback }}</div>
      <div v-if="loading && !items.length" class="empty-state" role="status">
        <RefreshCw :size="22" class="spin" />
        <strong>正在加载榜单…</strong>
      </div>
      <div v-else-if="!failed && !items.length" class="empty-state">
        <Compass :size="24" />
        <strong>这个榜单暂无作品</strong>
        <span>可以切换其他榜单，或稍后再试。</span>
      </div>

      <MediaPosterGrid :items="items" @subscribed="openSubscriptionPanel('subs')" />

      <div v-if="failed" class="empty-state" role="alert">
        <strong>{{ items.length ? '下一页加载失败' : '榜单加载失败' }}</strong>
        <button type="button" class="btn btn-sm" @click="load(page > 0)">
          <RefreshCw :size="13" /> 重新加载
        </button>
      </div>
      <div v-else-if="items.length" class="discover-more">
        <span aria-live="polite">已展示 {{ items.length }} 部作品</span>
        <button v-if="hasMore" type="button" class="btn btn-sm" :disabled="loading" @click="load(true)">
          <RefreshCw v-if="loading" :size="13" class="spin" />
          <Plus v-else :size="13" />
          {{ loading ? '加载中…' : '加载更多' }}
        </button>
      </div>
    </section>
  </div>
</template>

<style scoped>
.discover-search {
  display: flex;
  flex: 1;
  align-items: stretch;
  min-width: 0;
  max-width: 520px;
  gap: 8px;
}

.discover-search .search-box {
  min-width: 0;
  max-width: none;
}

.discover-panel,
.discover-charts {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.discover-charts {
  container-type: inline-size;
  gap: 10px;
}

.chart-row {
  display: grid;
  grid-template-columns: 48px minmax(0, 1fr);
  gap: 8px;
}

.chart-row strong {
  line-height: 32px;
  font-size: 12px;
  color: var(--text-secondary);
}

.discover-more {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
  flex-wrap: wrap;
  color: var(--text-muted);
  font-size: 12px;
}

@container (max-width: 710px) {
  .pill-row { display: grid; grid-template-columns: repeat(8, minmax(0, 1fr)); }
  .pill { padding: 0; justify-content: center; }
}

@container (max-width: 570px) {
  .pill-row { grid-template-columns: repeat(4, minmax(0, 1fr)); }
}

@media (max-width: 980px) {
  .module-hero-sub { display: none; }
}

@media (max-width: 640px) {
  .module-hero { padding: 14px; gap: 12px; }
  .module-hero-row, .module-hero-brand { gap: 8px; }
  .module-emblem { width: 34px; height: 34px; }
  .page-actions .btn { padding: 0 8px; }
  .discover-tools { flex-direction: column-reverse; align-items: stretch; }
  .discover-search { max-width: none; }
  .sub-seg-btn { flex: 1; justify-content: center; }
  .discover-charts { gap: 8px; }
  .chart-row { grid-template-columns: 38px minmax(0, 1fr); gap: 5px; }
  .chart-row strong { font-size: 11px; }
  .pill-row { gap: 5px; }
  .pill { font-size: 11.5px; }
}

@media (max-width: 360px) {
  .page-actions .btn { padding: 0 6px; gap: 4px; }
  .pill { font-size: 11px; }
}
</style>

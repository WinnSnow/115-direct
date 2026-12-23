<script setup lang="ts">
import { Check, Rss, Search, Star } from 'lucide-vue-next'
import { onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { rssApi } from '../api/endpoints'
import type { DiscoverMediaItem, RSSSubscription } from '../api/types'
import { navigateTo } from '../router'
import { appStore, canWrite } from '../stores/app'
import { mediaItemKey } from '../utils/media'
import MediaSubscribeModal from './MediaSubscribeModal.vue'

type WorkTab = 'resources' | 'subscribe' | ''

const props = defineProps<{
  items: DiscoverMediaItem[]
  showOverview?: boolean
  initialTab?: WorkTab
}>()

const emit = defineEmits<{
  (e: 'subscribed', item: DiscoverMediaItem, sub: RSSSubscription): void
}>()

const brokenPosters = reactive(new Set<string>())
const modalTarget = ref<DiscoverMediaItem | null>(null)
const modalTab = ref<WorkTab>('')

const posterGradients = [
  'linear-gradient(155deg, #2563eb 0%, #1d4ed8 46%, #0f172a 100%)',
  'linear-gradient(155deg, #0891b2 0%, #0f766e 48%, #042f2e 100%)',
  'linear-gradient(155deg, #7c3aed 0%, #4338ca 48%, #1e1b4b 100%)',
  'linear-gradient(155deg, #d97706 0%, #b45309 48%, #1c1917 100%)',
]

function posterBg(key: string): string {
  let h = 0
  for (let i = 0; i < key.length; i++) h = (h * 31 + key.charCodeAt(i)) >>> 0
  return posterGradients[h % posterGradients.length]
}

let prefetchTimer: ReturnType<typeof setTimeout> | null = null

function onCardEnter(item: DiscoverMediaItem) {
  if (prefetchTimer) clearTimeout(prefetchTimer)
  prefetchTimer = setTimeout(() => {
    rssApi.prefetchDiscoverDetail({
      kind: item.kind,
      id: item.tmdb_id,
      douban_id: item.douban_id,
      title: item.title,
      year: item.year,
    })
  }, 140)
}

function onCardLeave() {
  if (prefetchTimer) {
    clearTimeout(prefetchTimer)
    prefetchTimer = null
  }
}

function openWorkModal(item: DiscoverMediaItem, tab: WorkTab = props.initialTab || '') {
  onCardLeave()
  modalTab.value = tab
  modalTarget.value = item
}

function onWorkSubscribed(sub: RSSSubscription) {
  if (modalTarget.value) emit('subscribed', modalTarget.value, sub)
  modalTarget.value = null
}

function onOpenExistingSub(subId: string) {
  modalTarget.value = null
  navigateTo('ingest', 'subscriptions', { sub_id: subId })
}

function onOpenManualFromModal(payload: { query: string; kind: 'tv' | 'movie'; tmdbId: number; title: string; season: number }) {
  modalTarget.value = null
  navigateTo('ingest', 'subscriptions', {
    mode: 'raw',
    q: payload.query,
    tmdb_kind: payload.tmdbId > 0 ? payload.kind : undefined,
    tmdb_id: payload.tmdbId > 0 ? String(payload.tmdbId) : undefined,
    tmdb_title: payload.tmdbId > 0 ? payload.title : undefined,
    season: payload.season > 0 ? String(payload.season) : undefined,
  })
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && !appStore.commandOpen && !appStore.directoryPicker.open) {
    modalTarget.value = null
  }
}

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
})

onBeforeUnmount(() => {
  onCardLeave()
  window.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <div v-if="items.length" class="sh-poster-grid">
    <article
      v-for="item in items"
      :key="mediaItemKey(item)"
      class="sh-work-card"
      @mouseenter="onCardEnter(item)"
      @mouseleave="onCardLeave"
      @click="openWorkModal(item)"
    >
      <button
        type="button"
        class="sh-poster-wrap"
        :aria-label="[item.title, item.year, '查看详情'].filter(Boolean).join(' ')"
        aria-haspopup="dialog"
      >
        <img
          v-if="item.poster_url && !brokenPosters.has(item.poster_url)"
          :src="item.poster_url"
          :alt="item.title"
          class="sh-poster-img"
          loading="lazy"
          @error="brokenPosters.add(item.poster_url)"
        />
        <span v-else class="sh-poster-fallback" :style="{ background: posterBg(mediaItemKey(item)) }">
          <strong>{{ item.title.slice(0, 4) }}</strong>
        </span>

        <span class="sh-card-tl">
          <span v-if="item.year" class="sh-year-pill mono">{{ item.year }}</span>
          <span class="sh-kind-pill" :class="item.kind">{{ item.kind === 'movie' ? '电影' : '剧集' }}</span>
        </span>
        <span v-if="item.rating || item.douban_rating" class="sh-card-tr">
          <span class="sh-rate-pill num">
            <Star :size="10" /> {{ (item.rating || item.douban_rating || 0).toFixed(1) }}
          </span>
        </span>
        <span v-if="item.subscribed || item.library_in_lib" class="sh-card-bl">
          <span v-if="item.subscribed" class="sh-state-pill sub" :class="item.subscription_lifecycle">
            {{ item.subscription_lifecycle === 'completed' ? '已完成' : item.subscription_lifecycle === 'incomplete' ? '未完成' : '已订阅' }}
          </span>
          <span v-if="item.library_in_lib" class="sh-state-pill lib">
            {{ item.kind === 'movie' || !item.library_episodes ? '库内已有' : '库内 ' + item.library_episodes + ' 集' }}
          </span>
        </span>
      </button>

      <div class="sh-card-body">
        <strong class="sh-card-title" :title="item.title">{{ item.title }}</strong>
        <div class="sh-card-sub">
          <template v-if="item.episodes_info && !showOverview">{{ item.episodes_info }}</template>
          <template v-else-if="item.original_title && item.original_title !== item.title">{{ item.original_title }}</template>
          <template v-else>{{ item.episodes_info || (item.kind === 'movie' ? '电影' : '剧集 / 番剧') }}</template>
        </div>
        <p v-if="showOverview && item.overview" class="sh-card-desc">{{ item.overview }}</p>
        <div class="sh-card-actions" @click.stop>
          <button type="button" class="sh-act-primary" @click="openWorkModal(item, 'resources')">
            <Search :size="12" /> 找资源
          </button>
          <button
            type="button"
            class="sh-act-secondary"
            :class="{ done: item.subscribed }"
            @click="item.subscribed && item.subscription_id ? onOpenExistingSub(item.subscription_id) : openWorkModal(item, 'subscribe')"
          >
            <Check v-if="item.subscribed" :size="12" />
            <Rss v-else :size="12" />
            {{ item.subscribed ? '已订' : '追更' }}
          </button>
        </div>
      </div>
    </article>
  </div>

  <MediaSubscribeModal
    :target="modalTarget"
    :can-write="canWrite"
    :initial-tab="modalTab"
    @close="modalTarget = null"
    @subscribed="onWorkSubscribed"
    @open-existing="onOpenExistingSub"
    @open-manual-search="onOpenManualFromModal"
  />
</template>

<style scoped>
.sh-poster-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(172px, 1fr));
  gap: 14px;
}

.sh-work-card {
  container-type: inline-size;
  min-width: 0;
  display: flex;
  flex-direction: column;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  overflow: hidden;
  cursor: pointer;
  transition: transform 0.16s ease, border-color 0.16s ease, box-shadow 0.16s ease;
}

.sh-work-card:hover {
  transform: translateY(-2px);
  border-color: var(--accent);
  box-shadow: 0 10px 26px rgba(15, 23, 42, 0.16);
}

.sh-poster-wrap {
  width: 100%;
  border: 0;
  padding: 0;
  flex-shrink: 0;
  position: relative;
  aspect-ratio: 2 / 3;
  background: var(--bg-elevated);
  overflow: hidden;
}

.sh-poster-wrap:focus-visible {
  outline-offset: -3px;
}

.sh-poster-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.sh-poster-fallback {
  width: 100%;
  height: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  color: #fff;
  padding: 12px;
  text-align: center;
}

.sh-card-tl {
  position: absolute;
  top: 8px;
  left: 8px;
  display: flex;
  align-items: center;
  gap: 5px;
}

.sh-year-pill {
  padding: 2px 7px;
  border-radius: 6px;
  background: rgba(15, 23, 42, 0.86);
  backdrop-filter: blur(6px);
  color: #f8fafc;
  font-size: 12px;
  font-weight: 800;
  border: 1px solid rgba(255, 255, 255, 0.18);
}

.sh-kind-pill {
  padding: 2px 6px;
  border-radius: 6px;
  font-size: 10.5px;
  font-weight: 700;
  color: #fff;
  background: rgba(37, 99, 235, 0.85);
}

.sh-kind-pill.movie {
  background: rgba(124, 58, 237, 0.85);
}

.sh-card-tr {
  position: absolute;
  top: 8px;
  right: 8px;
}

.sh-rate-pill {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 2px 6px;
  border-radius: 6px;
  background: rgba(15, 23, 42, 0.82);
  color: #fbbf24;
  font-size: 11px;
  font-weight: 700;
}

.sh-card-bl {
  position: absolute;
  bottom: 8px;
  left: 8px;
  right: 8px;
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.sh-state-pill {
  padding: 2px 7px;
  border-radius: 999px;
  font-size: 10.5px;
  font-weight: 700;
  color: #fff;
}

.sh-state-pill.sub {
  background: rgba(37, 99, 235, 0.9);
}

.sh-state-pill.incomplete {
  background: rgba(180, 83, 9, 0.95);
}

.sh-state-pill.completed,
.sh-state-pill.lib {
  background: rgba(5, 150, 105, 0.9);
}

.sh-card-body {
  flex: 1;
  padding: 10px 11px 11px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.sh-card-title {
  font-size: 13.5px;
  font-weight: 700;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sh-card-sub {
  font-size: 11.5px;
  color: var(--text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sh-card-desc {
  margin: 2px 0 4px;
  font-size: 11.5px;
  line-height: 1.45;
  color: var(--text-secondary);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.sh-card-actions {
  white-space: nowrap;
  margin-top: auto;
  padding-top: 6px;
  display: grid;
  grid-template-columns: 1fr auto;
  gap: 6px;
}

.sh-act-primary {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  height: 28px;
  padding: 0 10px;
  border-radius: 7px;
  border: 1px solid var(--accent-border);
  background: var(--accent-soft);
  color: var(--accent);
  font-size: 12px;
  font-weight: 700;
  cursor: pointer;
}

.sh-act-primary:hover {
  background: var(--accent);
  color: #fff;
}

.sh-act-secondary {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  height: 28px;
  padding: 0 9px;
  border-radius: 7px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
}

.sh-act-secondary:hover {
  border-color: var(--accent);
  color: var(--text-primary);
}

.sh-act-secondary.done {
  border-color: rgba(16, 185, 129, 0.35);
  background: rgba(16, 185, 129, 0.12);
  color: var(--status-ok);
}

@media (max-width: 550px) {
  .sh-poster-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px;
  }
}

@container (max-width: 165px) {
  .sh-card-body { padding: 8px; }
  .sh-card-actions { gap: 4px; }
  .sh-act-primary, .sh-act-secondary { padding: 0 6px; gap: 3px; }
  .sh-card-tl { top: 5px; left: 5px; gap: 3px; }
  .sh-card-tr { top: 5px; right: 5px; }
  .sh-year-pill, .sh-kind-pill, .sh-rate-pill { padding: 2px 4px; }
}

@container (max-width: 142px) {
  .sh-card-tl { flex-direction: column; align-items: flex-start; }
  .sh-card-actions svg { display: none; }
}
</style>

<script setup lang="ts">
import {
  Check,
  ChevronDown,
  ChevronUp,
  ExternalLink,
  Film,
  Plus,
  RefreshCw,
  Search,
  Sparkles,
  Star,
  Tv,
  X,
} from 'lucide-vue-next'
import { computed, reactive, ref, watch } from 'vue'
import { rssApi } from '../api/endpoints'
import type { DiscoverMediaDetail, DiscoverMediaItem, RSSSearchResult, RSSSubscription } from '../api/types'
import { pushToast, reportError } from '../stores/app'

const props = defineProps<{
  target: DiscoverMediaItem | null
  cmsEnabled: boolean
  canWrite: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'subscribed', sub: RSSSubscription): void
  (e: 'open-existing', subId: string): void
  (e: 'open-manual-search', payload: { query: string; kind: 'tv' | 'movie'; tmdbId: number; title: string; season: number }): void
}>()

const loading = ref(false)
const detail = ref<DiscoverMediaDetail | null>(null)
const loadErr = ref('')
const submitting = ref(false)
const showAdvanced = ref(false)
const previewBusy = ref(false)
const previewResult = ref<RSSSearchResult | null>(null)
const brokenPoster = ref(false)

const STORAGE_TARGET_KEY = 'direct115.sub.delivery_target'
const STORAGE_RES_KEY = 'direct115.sub.min_resolution'

function readSavedTarget(): '115' | 'both' | 'cms' {
  try {
    const v = localStorage.getItem(STORAGE_TARGET_KEY)
    if ((v === 'cms' || v === 'both') && props.cmsEnabled) return v
  } catch {
    // ignore storage failures
  }
  return '115'
}

function readSavedRes(): number {
  try {
    const v = Number(localStorage.getItem(STORAGE_RES_KEY) || '0')
    if (v === 2160 || v === 1080 || v === 720 || v === 0) return v
  } catch {
    // ignore
  }
  return 0
}

const form = reactive({
  season: 0,
  min_resolution: readSavedRes(),
  delivery_target: readSavedTarget() as '115' | 'both' | 'cms',
  seed_mode: 'download_all' as 'download_all' | 'skip_existing' | 'download_latest',
  query: '',
  interval_minutes: 60,
  wash_mode: 'none' as 'none' | 'unwatched' | 'always',
  include_text: '',
  exclude_text: '',
})

const washChoices: Array<{ value: 'none' | 'unwatched' | 'always'; label: string; hint: string }> = [
  { value: 'none', label: '不洗版（默认）', hint: '已有资源不覆盖，遵循全局版本策略（电影多版本共存 / 剧集同集跳过）' },
  { value: 'unwatched', label: '未看高画质洗版', hint: '仅当 Jellyfin 未观看且出现严格更高画质时自动替换旧版' },
  { value: 'always', label: '始终高画质洗版', hint: '无论是否观看，出现严格更高画质即自动替换旧版（同画质不重复覆盖）' },
]

const currentWashHint = computed(() => washChoices.find(c => c.value === form.wash_mode)?.hint || '')

const resolutionChoices = [
  { label: '画质不限', value: 0 },
  { label: '1080P+', value: 1080 },
  { label: '4K / 2160P', value: 2160 },
]

const intervalChoices = [
  { label: '每 30 分钟', value: 30 },
  { label: '每 1 小时', value: 60 },
  { label: '每 3 小时', value: 180 },
  { label: '每 6 小时', value: 360 },
  { label: '每 12 小时', value: 720 },
  { label: '每 24 小时', value: 1440 },
]

const posterURL = computed(() => {
  if (brokenPoster.value) return ''
  return detail.value?.poster_url || props.target?.poster_url || ''
})

const displayTitle = computed(() => detail.value?.title || props.target?.title || '')
const displayKind = computed<'tv' | 'movie'>(() => detail.value?.kind || props.target?.kind || 'tv')

const tmdbStatusLabel = computed(() => {
  const d = detail.value
  if (!d) return ''
  if (d.kind === 'movie') {
    return d.date ? `上映日期 ${d.date}` : '电影'
  }
  if (d.tmdb_ended) {
    return d.episode_count ? `TMDB 已完结 · 共 ${d.episode_count} 集` : 'TMDB 已完结'
  }
  if (d.last_episode_to_air && d.last_episode_to_air.episode_number > 0) {
    const s = String(d.last_episode_to_air.season_number || 1).padStart(2, '0')
    const e = String(d.last_episode_to_air.episode_number).padStart(2, '0')
    let txt = `连载中 · 已播至 S${s}E${e}`
    if (d.next_episode_to_air?.air_date) {
      txt += ` · 下集 ${d.next_episode_to_air.air_date}`
    }
    return txt
  }
  if (d.next_episode_to_air?.air_date) {
    return `即将开播 · 首播 ${d.next_episode_to_air.air_date}`
  }
  if (d.status) return d.status
  return d.episode_count ? `共 ${d.episode_count} 集` : '剧集'
})

function seasonLibCount(seasonNum: number): number {
  const map = detail.value?.library_by_season
  if (!map) return 0
  return map[String(seasonNum)] || 0
}

function seasonExistingSub(seasonNum: number) {
  const subs = detail.value?.existing_subscriptions || []
  if (!subs.length) return null
  if (displayKind.value === 'movie') return subs[0]
  return subs.find(s => s.season === seasonNum || s.season === 0) || null
}

const currentExistingSub = computed(() => {
  const subs = detail.value?.existing_subscriptions || []
  if (!subs.length) return null
  if (displayKind.value === 'movie') return subs[0]
  return subs.find(s => s.season === form.season || (form.season === 0 && s.season === 0)) || null
})

function pickSmartSeedMode() {
  const d = detail.value
  if (!d) {
    form.seed_mode = 'download_all'
    return
  }
  if (d.kind === 'movie') {
    form.seed_mode = d.library_in_lib ? 'skip_existing' : 'download_all'
    return
  }
  // For TV: if selected season is missing episodes or empty in library -> auto backfill all!
  const libCnt = form.season > 0 ? seasonLibCount(form.season) : d.library_total_episodes || 0
  const seasonMeta = (d.seasons || []).find(s => s.season_number === form.season)
  const expected = seasonMeta?.episode_count || d.episode_count || 0
  if (libCnt === 0) {
    form.seed_mode = 'download_all'
  } else if (expected > 0 && libCnt >= expected) {
    form.seed_mode = 'skip_existing'
  } else {
    form.seed_mode = 'download_all'
  }
}

let loadSeq = 0

watch(
  () => props.target,
  async item => {
    const seq = ++loadSeq
    detail.value = null
    loadErr.value = ''
    previewResult.value = null
    showAdvanced.value = false
    brokenPoster.value = false
    if (!item) {
      loading.value = false
      return
    }

    form.min_resolution = readSavedRes()
    form.delivery_target = readSavedTarget()
    form.query = item.title
    form.season = 0
    form.include_text = ''
    form.exclude_text = ''
    form.wash_mode = 'none'
    form.interval_minutes = 60
    form.seed_mode = item.kind === 'movie' && item.library_in_lib ? 'skip_existing' : 'download_all'

    loading.value = true
    try {
      const res = await rssApi.discoverDetail({
        kind: item.kind,
        id: item.tmdb_id,
        douban_id: item.douban_id,
        title: item.title,
        year: item.year,
      })
      if (seq !== loadSeq) return
      detail.value = res
      form.query = res.suggested_query || res.title || item.title
      if (res.kind === 'tv') {
        const seasons = res.seasons || []
        if (seasons.length > 1) {
          form.season = res.suggested_season || seasons[seasons.length - 1].season_number
        } else if (seasons.length === 1) {
          form.season = seasons[0].season_number
        } else {
          form.season = 0
        }
      } else {
        form.season = 0
      }
      pickSmartSeedMode()
    } catch (err) {
      if (seq !== loadSeq) return
      loadErr.value = err instanceof Error ? err.message : '加载作品详情失败'
    } finally {
      if (seq === loadSeq) {
        loading.value = false
      }
    }
  },
  { immediate: true },
)

watch(
  () => form.season,
  () => {
    previewResult.value = null
    pickSmartSeedMode()
  },
)

function splitKw(text: string): string[] {
  return text
    .split(/[,，\n]+/)
    .map(s => s.trim())
    .filter(Boolean)
}

async function runQuickPreview() {
  const q = form.query.trim() || displayTitle.value
  if (!q) return
  previewBusy.value = true
  try {
    const d = detail.value
    previewResult.value = await rssApi.search({
      query: q,
      min_resolution: form.min_resolution,
      exclude_batch: true,
      include_keywords: splitKw(form.include_text),
      exclude_keywords: splitKw(form.exclude_text),
      tmdb_kind: d?.tmdb_resolved ? d.kind : undefined,
      tmdb_id: d?.tmdb_resolved ? d.tmdb_id : undefined,
      season: d?.kind === 'tv' ? form.season : 0,
      skip_in_library: true,
      allow_upgrade: form.wash_mode !== 'none',
      skip_watched_upgrade: form.wash_mode !== 'always',
    })
  } catch (err) {
    reportError(err, '试搜可用资源失败')
  } finally {
    previewBusy.value = false
  }
}

const previewShareCount = computed(() => (previewResult.value?.items || []).filter(i => i.matched && i.kind === 'share115').length)
const previewMagnetCount = computed(() => (previewResult.value?.items || []).filter(i => i.matched && i.kind !== 'share115').length)

async function submitSubscribe() {
  const d = detail.value
  const item = props.target
  if (!item) return
  const query = form.query.trim() || d?.title || item.title
  if (!query) {
    pushToast('缺少搜索关键字', 'warn')
    return
  }

  submitting.value = true
  try {
    try {
      localStorage.setItem(STORAGE_TARGET_KEY, form.delivery_target)
      localStorage.setItem(STORAGE_RES_KEY, String(form.min_resolution))
    } catch {
      // ignore
    }

    const parts = [d?.title || item.title]
    if (displayKind.value === 'tv' && form.season > 0 && (d?.seasons?.length || 0) > 1) {
      parts.push(`S${String(form.season).padStart(2, '0')}`)
    }
    if (form.min_resolution >= 2160) parts.push('4K')
    else if (form.min_resolution >= 1080) parts.push('1080P')

    const res = await rssApi.createSubscription({
      name: parts.join(' · '),
      query,
      include_keywords: splitKw(form.include_text),
      exclude_keywords: splitKw(form.exclude_text),
      min_resolution: form.min_resolution,
      exclude_batch: true,
      tmdb_kind: d?.tmdb_resolved ? d.kind : item.tmdb_id ? item.kind : '',
      tmdb_id: d?.tmdb_resolved ? d.tmdb_id : item.tmdb_id || 0,
      tmdb_title: d?.title || item.title,
      season: displayKind.value === 'tv' ? form.season : 0,
      skip_in_library: true,
      allow_upgrade: form.wash_mode !== 'none',
      skip_watched_upgrade: form.wash_mode !== 'always',
      auto_organize: true,
      delivery_target: props.cmsEnabled ? form.delivery_target : '115',
      interval_minutes: form.interval_minutes,
      enabled: true,
      seed_mode: form.seed_mode,
      latest_count: 1,
      async_seed: true,
    })

    pushToast(`已添加「${res.item.name}」，后台已开始首轮全网搜源与补齐`, 'ok')
    emit('subscribed', res.item)
  } catch (err) {
    reportError(err, '新增订阅失败')
  } finally {
    submitting.value = false
  }
}

function openManualSearch() {
  const d = detail.value
  const item = props.target
  if (!item) return
  emit('open-manual-search', {
    query: form.query.trim() || d?.title || item.title,
    kind: displayKind.value,
    tmdbId: d?.tmdb_resolved ? d.tmdb_id || 0 : item.tmdb_id || 0,
    title: d?.title || item.title,
    season: displayKind.value === 'tv' ? form.season : 0,
  })
}
</script>

<template>
  <Teleport to="body">
    <div v-if="target" class="modal-backdrop" @click.self="emit('close')">
      <div class="modal-panel media-sub-modal" role="dialog" aria-modal="true" :aria-label="displayTitle">
        <!-- Hero Banner with Optional Backdrop -->
        <div
          class="msm-hero"
          :style="detail?.backdrop_url ? { backgroundImage: `linear-gradient(180deg, rgba(15,23,42,0.58) 0%, rgba(15,23,42,0.88) 100%), url(${detail.backdrop_url})` } : {}"
          :class="{ 'has-backdrop': Boolean(detail?.backdrop_url) }"
        >
          <button type="button" class="btn btn-ghost btn-sm btn-icon msm-close" @click="emit('close')">
            <X :size="16" />
          </button>

          <div class="msm-hero-inner">
            <div class="msm-poster-box">
              <img
                v-if="posterURL"
                :src="posterURL"
                :alt="displayTitle"
                class="msm-poster-img"
                @error="brokenPoster = true"
              />
              <div v-else class="msm-poster-fallback">
                <span>{{ (displayTitle || '?').slice(0, 2) }}</span>
              </div>
            </div>

            <div class="msm-meta">
              <div class="msm-title-row">
                <strong class="msm-title">{{ displayTitle }}</strong>
                <span v-if="detail?.year || target.year" class="msm-year mono">{{ detail?.year || target.year }}</span>
              </div>
              <div v-if="detail?.original_title && detail.original_title !== displayTitle" class="msm-orig">
                {{ detail.original_title }}
              </div>

              <div class="msm-badges">
                <span class="msm-pill">
                  <Tv v-if="displayKind === 'tv'" :size="11" />
                  <Film v-else :size="11" />
                  {{ displayKind === 'tv' ? '剧集' : '电影' }}
                </span>
                <span v-if="detail?.rating || target.rating" class="msm-pill rating">
                  <Star :size="11" /> TMDB {{ (detail?.rating || target.rating || 0).toFixed(1) }}
                </span>
                <a
                  v-if="detail?.douban_url || target.douban_url"
                  :href="detail?.douban_url || target.douban_url"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="msm-pill douban"
                >
                  豆瓣{{ detail?.douban_rating || target.douban_rating ? ` ${(detail?.douban_rating || target.douban_rating || 0).toFixed(1)}` : '' }}
                  <ExternalLink :size="10" />
                </a>
                <span v-if="tmdbStatusLabel" class="msm-pill status">{{ tmdbStatusLabel }}</span>
                <span v-else-if="target.episodes_info" class="msm-pill status">{{ target.episodes_info }}</span>
                <span v-if="detail?.library_in_lib || target.library_in_lib" class="msm-pill lib">
                  {{
                    displayKind === 'movie'
                      ? '本地库已有'
                      : `本地库已有 ${detail?.library_total_episodes ?? target.library_episodes ?? 0} 集`
                  }}
                </span>
              </div>

              <div v-if="detail?.genres?.length" class="msm-genres">
                {{ detail.genres.slice(0, 5).join(' · ') }}
                <template v-if="detail.tmdb_resolved"> · TMDB #{{ detail.tmdb_id }}</template>
              </div>
            </div>
          </div>
        </div>

        <!-- Body (progressive render: options are immediately interactive while TMDB/Douban seasons sync) -->
        <div class="msm-body">
          <div v-if="loading" class="msm-sync-strip">
            <RefreshCw :size="13" class="spin" />
            <span>正在同步 TMDB 分季与本地库状态…（下方偏好可直接先选）</span>
          </div>
          <div v-else-if="loadErr" class="msm-warn-banner">
            {{ loadErr }}（仍可按片名直接创建订阅）
          </div>
          <div v-else-if="detail && !detail.tmdb_resolved" class="msm-warn-banner">
            暂未自动匹配到 TMDB 条目（可能是超新待播剧），将按片名「{{ form.query }}」直接开启全网追更，后续可随时绑定 TMDB。
          </div>

          <p v-if="detail?.overview || target.overview" class="msm-overview">
            {{ detail?.overview || target.overview }}
          </p>

          <!-- Season Picker (TV shows) -->
          <div v-if="displayKind === 'tv' && (detail?.seasons?.length || 0) > 0" class="msm-section">
              <div class="msm-sec-label">选择订阅季</div>
              <div class="msm-season-grid">
                <button
                  v-for="sd in detail?.seasons || []"
                  :key="sd.season_number"
                  type="button"
                  class="msm-season-card"
                  :class="{ active: form.season === sd.season_number, subscribed: Boolean(seasonExistingSub(sd.season_number)) }"
                  @click="form.season = sd.season_number"
                >
                  <div class="msm-season-top">
                    <strong>第 {{ sd.season_number }} 季</strong>
                    <span v-if="seasonExistingSub(sd.season_number)" class="msm-mini-tag done">已订阅</span>
                  </div>
                  <div class="msm-season-sub">
                    <span>{{ sd.episode_count || '?' }} 集</span>
                    <span v-if="seasonLibCount(sd.season_number) > 0" class="lib-txt">· 库内 {{ seasonLibCount(sd.season_number) }}</span>
                  </div>
                </button>
                <button
                  v-if="(detail?.seasons?.length || 0) > 1"
                  type="button"
                  class="msm-season-card"
                  :class="{ active: form.season === 0 }"
                  @click="form.season = 0"
                >
                  <div class="msm-season-top"><strong>全部季</strong></div>
                  <div class="msm-season-sub">不限季号追更</div>
                </button>
              </div>
            </div>

            <!-- Quality & Delivery Target -->
            <div class="msm-prefs-grid">
              <div class="msm-section">
                <div class="msm-sec-label">清晰度偏好</div>
                <div class="pill-group">
                  <button
                    v-for="opt in resolutionChoices"
                    :key="opt.value"
                    type="button"
                    class="filter-pill"
                    :class="{ active: form.min_resolution === opt.value }"
                    @click="form.min_resolution = opt.value"
                  >
                    {{ opt.label }}
                  </button>
                </div>
              </div>

              <div v-if="cmsEnabled" class="msm-section">
                <div class="msm-sec-label">自动入库目标</div>
                <div class="pill-group">
                  <button
                    type="button"
                    class="filter-pill"
                    :class="{ active: form.delivery_target === '115' }"
                    @click="form.delivery_target = '115'"
                  >
                    仅 115-direct
                  </button>
                  <button
                    type="button"
                    class="filter-pill"
                    :class="{ active: form.delivery_target === 'both' }"
                    @click="form.delivery_target = 'both'"
                  >
                    双端同步 (115+CMS)
                  </button>
                  <button
                    type="button"
                    class="filter-pill"
                    :class="{ active: form.delivery_target === 'cms' }"
                    @click="form.delivery_target = 'cms'"
                  >
                    仅 CMS
                  </button>
                </div>
              </div>
            </div>

            <!-- Per-Subscription Wash / Upgrade Policy (Movies & TV, default: no overwrite) -->
            <div class="msm-section">
              <div class="msm-sec-label">洗版策略（默认不覆盖）</div>
              <div class="pill-group">
                <button
                  v-for="opt in washChoices"
                  :key="opt.value"
                  type="button"
                  class="filter-pill"
                  :class="{ active: form.wash_mode === opt.value }"
                  @click="form.wash_mode = opt.value"
                >
                  {{ opt.label }}
                </button>
              </div>
              <div class="muted-hint" style="font-size: 12px; margin-top: 6px">{{ currentWashHint }}</div>
            </div>

            <!-- Initial Catch-up Strategy -->
            <div class="msm-section">
              <div class="msm-sec-label">首次搜源策略（保存后立即在后台自动搜索并补齐）</div>
              <div class="msm-strategy-row">
                <label class="msm-strategy-opt" :class="{ active: form.seed_mode === 'download_all' }">
                  <input v-model="form.seed_mode" type="radio" value="download_all" />
                  <span>
                    <strong>全自动补齐缺失集 + 追新</strong>
                    <small>自动拉取缺失集（含 115 分享/ed2k/磁力兜底），今后有新集自动追</small>
                  </span>
                </label>
                <label class="msm-strategy-opt" :class="{ active: form.seed_mode === 'skip_existing' }">
                  <input v-model="form.seed_mode" type="radio" value="skip_existing" />
                  <span>
                    <strong>仅追今后新集</strong>
                    <small>忽略当前已有资源，仅在后续更新新集时自动入库</small>
                  </span>
                </label>
                <label class="msm-strategy-opt" :class="{ active: form.seed_mode === 'download_latest' }">
                  <input v-model="form.seed_mode" type="radio" value="download_latest" />
                  <span>
                    <strong>仅补最新 1 集 + 追新</strong>
                    <small>立刻抓最新一集，更早集数保持跳过</small>
                  </span>
                </label>
              </div>
            </div>

            <!-- Optional Resource Preview Result -->
            <div v-if="previewResult" class="msm-preview-box">
              <div class="msm-preview-head">
                <Sparkles :size="13" style="color: var(--accent)" />
                <strong>
                  当前全网命中 {{ previewResult.stats.matched }} 条匹配资源
                  <template v-if="previewResult.stats.matched > 0">
                    （115 分享 {{ previewShareCount }} 条 · 磁力/ed2k {{ previewMagnetCount }} 条）
                  </template>
                </strong>
                <button type="button" class="btn btn-ghost btn-sm" style="margin-left: auto" @click="openManualSearch">
                  去资源直搜查看全部
                </button>
              </div>
              <div v-if="previewResult.stats.matched === 0" class="muted-hint" style="font-size: 12px">
                暂未搜到完全匹配当前清晰度条件的资源——可直接先保存订阅，新资源发布后后台将自动巡检抓回。
              </div>
            </div>

            <!-- Collapsible Advanced Options -->
            <div class="msm-adv-wrap">
              <button type="button" class="msm-adv-toggle" @click="showAdvanced = !showAdvanced">
                <span>高级规则（搜索词 / 巡检周期 / 包含排除词）</span>
                <ChevronUp v-if="showAdvanced" :size="14" />
                <ChevronDown v-else :size="14" />
              </button>
              <div v-if="showAdvanced" class="msm-adv-grid">
                <label class="field">
                  <span class="field-label">全网搜索关键词（默认 TMDB 中文名）</span>
                  <input v-model="form.query" class="input" placeholder="例如：小城良方" />
                </label>
                <label class="field">
                  <span class="field-label">后台自动巡检周期</span>
                  <select v-model.number="form.interval_minutes" class="select">
                    <option v-for="p in intervalChoices" :key="p.value" :value="p.value">{{ p.label }}</option>
                  </select>
                </label>
                <label class="field">
                  <span class="field-label">必须包含关键词（逗号分隔，可选）</span>
                  <input v-model="form.include_text" class="input" placeholder="例如：HDR, 简繁" />
                </label>
                <label class="field">
                  <span class="field-label">排除关键词（逗号分隔，可选）</span>
                  <input v-model="form.exclude_text" class="input" placeholder="例如：抢先, 枪版, 预告" />
                </label>
              </div>
            </div>
        </div>

        <!-- Footer -->
        <div class="modal-footer msm-foot">
          <div class="msm-foot-left">
            <button
              type="button"
              class="btn btn-sm"
              :disabled="previewBusy"
              title="可选：订阅前先快速看一眼当前网上有多少可抓资源"
              @click="runQuickPreview"
            >
              <RefreshCw v-if="previewBusy" :size="13" class="spin" />
              <Search v-else :size="13" />
              {{ previewBusy ? '试搜中…' : '试搜可用资源' }}
            </button>
            <button type="button" class="btn btn-ghost btn-sm" @click="openManualSearch">
              去资源直搜
            </button>
          </div>
          <div class="msm-foot-right">
            <button type="button" class="btn btn-sm" @click="emit('close')">取消</button>
            <button
              v-if="currentExistingSub"
              type="button"
              class="btn btn-primary btn-sm"
              @click="emit('open-existing', currentExistingSub.id)"
            >
              <Check :size="14" /> 已订阅 · 查看追更详情
            </button>
            <button
              v-else
              type="button"
              class="btn btn-primary btn-sm"
              :disabled="!canWrite || loading || submitting"
              @click="submitSubscribe"
            >
              <RefreshCw v-if="submitting || loading" :size="14" class="spin" />
              <Plus v-else :size="14" />
              {{ submitting ? '提交中…' : loading ? '同步详情中…' : '确认订阅并后台搜源' }}
            </button>
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.media-sub-modal {
  width: min(680px, 95vw);
  max-height: 90vh;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  padding: 0;
  border-radius: var(--radius-lg);
  background: var(--bg-surface-solid, var(--bg-surface));
  border: 1px solid var(--border-subtle);
  box-shadow: 0 24px 60px rgba(8, 15, 30, 0.42);
}

.msm-hero {
  position: relative;
  flex-shrink: 0;
  padding: 18px 20px;
  background: var(--bg-elevated);
  background-size: cover;
  background-position: center 25%;
  border-bottom: 1px solid var(--border-subtle);
}

.msm-hero.has-backdrop {
  color: #f8fafc;
}

.msm-close {
  position: absolute;
  top: 12px;
  right: 12px;
  z-index: 2;
}

.msm-hero.has-backdrop .msm-close {
  color: #f8fafc;
  background: rgba(15, 23, 42, 0.45);
}

.msm-hero-inner {
  display: flex;
  gap: 16px;
  align-items: flex-start;
  padding-right: 28px;
}

.msm-poster-box {
  width: 90px;
  height: 132px;
  border-radius: 8px;
  overflow: hidden;
  flex-shrink: 0;
  border: 1px solid rgba(148, 163, 184, 0.35);
  background: var(--bg-surface);
  box-shadow: 0 8px 20px rgba(0, 0, 0, 0.25);
}

.msm-poster-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.msm-poster-fallback {
  width: 100%;
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  background: linear-gradient(155deg, #2563eb 0%, #0f172a 100%);
  color: #fff;
  font-size: 22px;
  font-weight: 700;
}

.msm-meta {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.msm-title-row {
  display: flex;
  align-items: baseline;
  gap: 8px;
  flex-wrap: wrap;
}

.msm-title {
  font-size: 18px;
  font-weight: 700;
  line-height: 1.25;
}

.msm-year {
  font-size: 13px;
  opacity: 0.78;
}

.msm-orig {
  font-size: 12px;
  opacity: 0.78;
}

.msm-badges {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.msm-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  background: rgba(148, 163, 184, 0.18);
  color: inherit;
  text-decoration: none;
}

.msm-pill.rating {
  background: rgba(245, 158, 11, 0.22);
  color: #f59e0b;
}

.msm-pill.douban {
  background: rgba(16, 185, 129, 0.22);
  color: #10b981;
}

.msm-pill.status {
  background: rgba(59, 130, 246, 0.22);
  color: #60a5fa;
}

.msm-pill.lib {
  background: rgba(16, 185, 129, 0.22);
  color: #34d399;
}

.msm-hero:not(.has-backdrop) .msm-pill.status {
  color: #2563eb;
}

.msm-hero:not(.has-backdrop) .msm-pill.lib {
  color: #059669;
}

.msm-genres {
  font-size: 11.5px;
  opacity: 0.8;
}

.msm-body {
  flex: 1;
  overflow-y: auto;
  padding: 16px 20px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.msm-sync-strip {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 11px;
  border-radius: var(--radius-sm);
  background: rgba(59, 130, 246, 0.1);
  border: 1px solid rgba(59, 130, 246, 0.24);
  font-size: 12px;
  color: var(--accent);
}

.msm-warn-banner {
  padding: 8px 12px;
  border-radius: var(--radius-sm);
  background: rgba(245, 158, 11, 0.12);
  border: 1px solid rgba(245, 158, 11, 0.3);
  color: #d97706;
  font-size: 12px;
}

.msm-overview {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--text-secondary);
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.msm-section {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.msm-sec-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
}

.pill-group {
  display: flex;
  flex-wrap: wrap;
  gap: 7px;
}

.filter-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 6px 12px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  user-select: none;
  transition: background 0.15s ease, color 0.15s ease, border-color 0.15s ease, box-shadow 0.15s ease;
}

.filter-pill:hover {
  border-color: var(--accent);
  color: var(--text-primary);
}

.filter-pill.active {
  background: var(--accent);
  border-color: var(--accent);
  color: #fff;
  box-shadow: 0 2px 8px rgba(59, 130, 246, 0.28);
}

.check-inline {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 12px;
  color: var(--text-secondary);
  cursor: pointer;
}

.muted-hint {
  color: var(--text-muted);
}

.msm-season-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.msm-season-card {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 108px;
  padding: 8px 11px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-primary);
  text-align: left;
  cursor: pointer;
  transition: border-color 0.15s ease, background 0.15s ease;
}

.msm-season-card:hover {
  border-color: var(--accent);
}

.msm-season-card.active {
  border-color: var(--accent);
  background: rgba(59, 130, 246, 0.12);
}

.msm-season-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  font-size: 12.5px;
}

.msm-season-sub {
  font-size: 11px;
  color: var(--text-secondary);
}

.lib-txt {
  color: #10b981;
  font-weight: 600;
}

.msm-mini-tag {
  padding: 1px 5px;
  border-radius: 999px;
  font-size: 10px;
  font-weight: 700;
}

.msm-mini-tag.done {
  background: rgba(16, 185, 129, 0.18);
  color: #10b981;
}

.msm-prefs-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 12px;
}

.msm-strategy-row {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.msm-strategy-opt {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  padding: 8px 11px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  cursor: pointer;
  transition: border-color 0.15s ease, background 0.15s ease;
}

.msm-strategy-opt.active {
  border-color: var(--accent);
  background: rgba(59, 130, 246, 0.08);
}

.msm-strategy-opt input {
  margin-top: 3px;
}

.msm-strategy-opt span {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.msm-strategy-opt strong {
  font-size: 12.5px;
  color: var(--text-primary);
}

.msm-strategy-opt small {
  font-size: 11.5px;
  color: var(--text-secondary);
}

.msm-preview-box {
  padding: 10px 12px;
  border-radius: var(--radius-md);
  border: 1px solid rgba(59, 130, 246, 0.3);
  background: rgba(59, 130, 246, 0.06);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.msm-preview-head {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: 12.5px;
}

.msm-adv-wrap {
  border-top: 1px dashed var(--border-subtle);
  padding-top: 10px;
}

.msm-adv-toggle {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  padding: 4px 0;
  border: 0;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.msm-adv-toggle:hover {
  color: var(--text-primary);
}

.msm-adv-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
  margin-top: 10px;
}

.msm-foot {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  padding: 12px 18px;
  border-top: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.msm-foot-left,
.msm-foot-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

@media (max-width: 640px) {
  .msm-hero-inner {
    flex-direction: column;
  }
  .msm-poster-box {
    width: 72px;
    height: 104px;
  }
  .msm-adv-grid {
    grid-template-columns: 1fr;
  }
}
</style>

<script setup lang="ts">
import { AlertTriangle, Check, ExternalLink, FileVideo, Film, FolderOpen, ImageOff, RefreshCw, Search, Trash2, Tv, X } from 'lucide-vue-next'
import { computed, reactive, ref, watch } from 'vue'
import { ingestApi, organizeApi } from '../api/endpoints'
import type {
  CorrectionPreviewResponse,
  JobContext,
  OrganizePlanResponse,
  TMDBCandidate,
  TMDBDetails,
  TMDBSeasonDetails,
  TMDBSeasonSummary,
} from '../api/types'
import { pushToast, reportError } from '../stores/app'
import { formatBytes, formatSeasonEpisode, sourceLabel } from '../utils/format'

export interface MatchModalTarget {
  mode: 'confirm-job' | 'correction' | 'manual-single' | 'batch-records'
  title: string
  jobId?: string
  recordId?: string
  remoteIds?: string[]
  batchItems?: Array<{ recordId: string; sourceName: string; initialSeason?: number }>
  initialCandidates?: TMDBCandidate[]
  initialKind?: 'movie' | 'tv'
  initialTmdbId?: number
  initialSeason?: number
  initialEpisode?: number
  sourceName?: string
}

const props = defineProps<{
  target: MatchModalTarget | null
}>()

const emit = defineEmits<{
  close: []
  done: []
}>()

const kind = ref<'movie' | 'tv' | ''>('')
const tmdbIdInput = ref('')
const query = ref('')
const candidates = ref<TMDBCandidate[]>([])
const searching = ref(false)
const searchMessage = ref('')
const searchError = ref('')
let searchSeq = 0

const details = ref<TMDBDetails | null>(null)
const detailsLoading = ref(false)
const detailsError = ref('')
const posterFailed = ref(false)
const backdropFailed = ref(false)
let detailsSeq = 0

const seasonDetails = ref<TMDBSeasonDetails | null>(null)
const seasonLoading = ref(false)
const stillFailed = ref(false)
const seasonError = ref('')
let seasonSeq = 0

// Manual single-file organize params
const manual = reactive({
  season: '',
  episode: '',
  offset: 0,
  target: '',
  mode: '',
  allowSpecial: false,
  allowMulti: false,
})
const manualPlan = ref<OrganizePlanResponse | null>(null)
const manualPreviewBusy = ref(false)
let manualSeq = 0

// Correction params
const isBatch = computed(() => props.target?.mode === 'batch-records')
const isCorrection = computed(() => isBatch.value || props.target?.mode === 'correction')
const correctionScope = ref<'work' | 'season' | 'file'>('work')
const correctionSeason = ref(1)
const correctionPreview = ref<CorrectionPreviewResponse | null>(null)
const correctionBusy = ref(false)
const correctionError = ref('')
let correctionSeq = 0

const submitting = ref(false)

const selectedSeason = computed(() => manual.season === '' ? undefined :
  details.value?.seasons?.find(s => s.season_number === Number(manual.season)))

function seasonLabel(s: TMDBSeasonSummary) {
  const name = s.season_number === 0 ? '特别篇 (Season 00)' : `第 ${s.season_number} 季`
  const subtitle = s.name && s.name.replace(/\s/g, '') !== name.replace(/\s/g, '') ? s.name : ''
  return [name, subtitle, s.air_date?.slice(0, 4), s.episode_count ? `${s.episode_count} 集` : ''].filter(Boolean).join(' · ')
}

// Job real-file context & safe dismiss state
const jobCtx = ref<JobContext | null>(null)
const jobCtxLoading = ref(false)
let jobCtxSeq = 0
const showDismissConfirm = ref(false)
const dismissDeleteLibrary = ref(true)
const dismissDeleteInbox = ref(true)
const dismissing = ref(false)

const selectedEpisodeObj = computed(() => {
  const epNum = Number(manual.episode)
  if (!seasonDetails.value || !Number.isInteger(epNum) || epNum <= 0) return null
  return (seasonDetails.value.episodes || []).find(item => item.episode_number === epNum) || null
})

const modalTitle = computed(() => {
  if (!props.target) return ''
  if (props.target.mode === 'manual-single') return '单文件精细媒体整理'
  if (props.target.mode === 'batch-records') return `批量纠错匹配（${props.target.batchItems?.length || 0} 条）`
  if (props.target.mode === 'correction') return '媒体整理纠错'
  return '确认 TMDB 媒体匹配'
})

const canSubmit = computed(() => {
  if (!props.target || !details.value || detailsLoading.value || submitting.value) return false
  if (isCorrection.value) return Boolean(correctionPreview.value?.digest) && !correctionBusy.value
  if (props.target.mode === 'manual-single') return Boolean(manualPlan.value) && !manualPreviewBusy.value
  return true
})

function parseSeasonEpisodeFromText(text?: string): { season?: number; episode?: number } {
  if (!text) return {}
  const m = text.match(/(?:S|Season[ ._-]*)(\d{1,2})[\s._-]*(?:E|Episode[ ._-]*)(\d{1,3})/i)
  if (m) return { season: Number(m[1]), episode: Number(m[2]) }
  const season = text.match(/(?:^|[^a-z0-9])(?:Season[ ._-]*|S)(\d{1,2})(?![a-z0-9])|第\s*(\d{1,2})\s*季/i)
  if (season) return { season: Number(season[1] ?? season[2]) }
  return {}
}

function sourceSeason(t: MatchModalTarget, parsed?: number) {
  if (t.mode !== 'batch-records') return t.initialSeason ?? parsed
  const seasons = t.batchItems?.map(i => i.initialSeason ?? parseSeasonEpisodeFromText(i.sourceName).season) ?? []
  // Keep mixed selections in auto mode. Never spread the first row's S/E
  // or TMDB's first season across a whole batch.
  return seasons.every(s => s === seasons[0]) ? seasons[0] : undefined
}

function resetState(t: MatchModalTarget | null) {
  searchSeq++
  detailsSeq++
  seasonSeq++
  manualSeq++
  correctionSeq++
  jobCtxSeq++
  candidates.value = []
  searching.value = false
  searchMessage.value = ''
  searchError.value = ''
  detailsLoading.value = false
  detailsError.value = ''
  seasonLoading.value = false
  seasonError.value = ''
  details.value = null
  seasonDetails.value = null
  posterFailed.value = false
  backdropFailed.value = false
  stillFailed.value = false
  manualPlan.value = null
  manualPreviewBusy.value = false
  correctionBusy.value = false
  correctionPreview.value = null
  correctionError.value = ''
  jobCtx.value = null
  jobCtxLoading.value = false
  showDismissConfirm.value = false
  dismissDeleteLibrary.value = true
  dismissDeleteInbox.value = true
  dismissing.value = false
  if (!t) return

  const parsed = parseSeasonEpisodeFromText(t.sourceName || t.title)
  const initS = sourceSeason(t, parsed.season)
  const initE = t.initialEpisode && t.initialEpisode > 0 ? t.initialEpisode : parsed.episode
  kind.value = t.initialKind || (initS !== undefined || parsed.season !== undefined ? 'tv' : '')
  tmdbIdInput.value = t.initialTmdbId && t.initialTmdbId > 0 ? String(t.initialTmdbId) : ''
  query.value = t.title || ''
  candidates.value = (Array.isArray(t.initialCandidates) ? t.initialCandidates : []).filter(c => !kind.value || c.kind === kind.value)
  manual.season = t.mode !== 'correction' && initS !== undefined ? String(initS) : ''
  manual.episode = !isCorrection.value && initE !== undefined ? String(initE) : ''
  manual.offset = 0
  manual.target = ''
  manual.mode = ''
  manual.allowSpecial = false
  manual.allowMulti = false

  correctionScope.value = t.recordId && !t.jobId ? 'file' : 'work'
  correctionSeason.value = initS ?? 1

  if (t.jobId) {
    void loadJobContext(t.jobId)
  }

  if (t.initialTmdbId && t.initialTmdbId > 0 && kind.value) {
    void loadDetailsById()
  } else if (query.value.trim()) {
    void searchCandidates(true)
  }
}

async function loadJobContext(jobId: string) {
  const seq = ++jobCtxSeq
  jobCtxLoading.value = true
  try {
    const res = await ingestApi.jobContext(jobId)
    if (seq !== jobCtxSeq) return
    jobCtx.value = res
    dismissDeleteLibrary.value = Boolean(res.diagnosis?.can_delete_library_files)
    // Auto-prefill season/episode from RSS context if filenames lack SxxExx
    if (props.target?.mode === 'confirm-job' && res.rss && res.job.tmdb_kind === 'tv') {
      if (manual.season === '' && res.rss.season && res.rss.season > 0) {
        manual.season = String(res.rss.season)
      }
      if (manual.episode === '' && res.rss.episode && res.rss.episode > 0) {
        manual.episode = String(res.rss.episode)
      }
    }
  } catch {
    if (seq === jobCtxSeq) jobCtx.value = null
  } finally {
    if (seq === jobCtxSeq) jobCtxLoading.value = false
  }
}

function searchByActualFile() {
  const diag = jobCtx.value?.diagnosis
  if (!diag?.suggested_query) return
  clearSearch()
  if (diag.suggested_kind === 'movie' || diag.suggested_kind === 'tv') {
    kind.value = diag.suggested_kind
  }
  query.value = diag.suggested_query
  void searchCandidates()
}

async function confirmDismissJob() {
  const jobId = props.target?.jobId
  if (!jobId || dismissing.value) return
  dismissing.value = true
  try {
    const res = await ingestApi.dismissJob(jobId, {
      delete_library_files: dismissDeleteLibrary.value,
      delete_inbox: dismissDeleteInbox.value,
      reason:
        jobCtx.value?.diagnosis?.category === 'possible_mismatch'
          ? '疑似错链资源，已人工废弃并清理'
          : '已人工废弃',
    })
    const r = res.result
    const parts: string[] = ['已废弃该任务']
    if (r && r.deleted_cloud_files > 0) parts.push(`清理 115 误归档 ${r.deleted_cloud_files} 个文件`)
    if (r && r.deleted_empty_dirs > 0) parts.push(`移除空季目录 ${r.deleted_empty_dirs} 个`)
    if (r && r.deleted_inbox_folder) parts.push('已删除接收目录原件')
    pushToast(parts.join('，'), 'ok')
    emit('done')
    emit('close')
  } catch (err) {
    reportError(err, '废弃任务失败')
  } finally {
    dismissing.value = false
  }
}

watch(() => props.target, resetState, { immediate: true })

watch([kind, tmdbIdInput], () => {
  detailsSeq++
  detailsLoading.value = false
  detailsError.value = ''
  details.value = null
  seasonDetails.value = null
  manualPlan.value = null
  manualPreviewBusy.value = false
  correctionPreview.value = null
  correctionBusy.value = false
  correctionError.value = ''
  manualSeq++
  correctionSeq++
}, { flush: 'sync' })

watch(
  [() => manual.season, () => manual.episode, () => manual.offset, () => manual.target, () => manual.mode, () => manual.allowSpecial, () => manual.allowMulti],
  () => {
    manualPlan.value = null
    manualPreviewBusy.value = false
    manualSeq++
  },
)

watch([details, () => manual.season], () => {
  seasonSeq++
  seasonDetails.value = null
  seasonError.value = ''
  seasonLoading.value = false
  const n = Number(manual.season)
  if (details.value?.kind === 'tv' && manual.season !== '' && Number.isInteger(n) && n >= 0 && n <= 99) {
    void loadSeason(details.value.id, n)
  }
})

watch([details, correctionScope, correctionSeason, () => manual.season, () => manual.allowSpecial, () => manual.allowMulti], () => {
  if (isCorrection.value && details.value) void loadCorrectionPreview()
})

function clearSearch() {
  searchSeq++
  searching.value = false
  searchMessage.value = ''
  searchError.value = ''
  candidates.value = []
  tmdbIdInput.value = ''
}

function changeKind() {
  clearSearch()
  if (query.value.trim()) void searchCandidates()
}

async function searchCandidates(initial = false) {
  const q = query.value.trim()
  if (!q) return
  const seq = ++searchSeq
  // Editing the query or kind clears these. A second click on the same
  // search must not discard a known candidate if TMDB goes offline.
  const saved = candidates.value
  const fallback = initial ? '显示任务保存的候选。' : '保留上次查询的候选。'
  searchMessage.value = ''
  searchError.value = ''
  searching.value = true
  try {
    const res = await organizeApi.tmdbSearch(q, kind.value)
    if (seq !== searchSeq) return
    query.value = res.query || q
    if (res.season && (!initial || (!isBatch.value && manual.season === ''))) {
      manual.season = String(res.season)
    }
    const items = res.items || []
    if (!items.length) {
      searchMessage.value = saved.length ? '本次搜索没有新结果，' + fallback :
        `未找到「${query.value}」的${kind.value === 'movie' ? '电影' : kind.value === 'tv' ? '剧集' : ''}候选。请核对片名或切换媒体类型。`
      return
    }
    // Search results contain no ranking. Keep the original task's explanation
    // attached to the same TV/movie ID, not to its position in the list.
    candidates.value = items.map(item => {
      const previous = saved.find(c => c.kind === item.kind && c.id === item.id)
      return previous?.reasons?.length ? { ...item, score: previous.score, reasons: previous.reasons } : item
    })
    // Open the season picker for a sole exact series without submitting it.
    const only = items[0]
    if (items.length === 1 && only.kind === 'tv' && !tmdbIdInput.value &&
        [only.title, only.original_title].some(title => title?.toLowerCase() === query.value.toLowerCase())) {
      void selectCandidate(only)
    }
  } catch (err) {
    if (seq === searchSeq) {
      searchError.value = `TMDB 搜索失败：${err instanceof Error ? err.message : String(err)}${saved.length ? '。' + fallback : ''}`
    }
  } finally {
    if (seq === searchSeq) searching.value = false
  }
}

async function selectCandidate(c: TMDBCandidate) {
  searchSeq++
  searching.value = false
  kind.value = c.kind === 'tv' ? 'tv' : 'movie'
  tmdbIdInput.value = String(c.id)
  await loadDetailsById()
}

async function loadDetailsById() {
  const id = Number(tmdbIdInput.value)
  if (!Number.isInteger(id) || id <= 0) {
    reportError('请输入有效的 TMDB ID')
    return
  }
  const expectedKind = kind.value
  if (!expectedKind) {
    detailsError.value = '按 ID 查询时，请先选择电影或电视剧。'
    return
  }
  const seq = ++detailsSeq
  detailsLoading.value = true
  detailsError.value = ''
  details.value = null
  posterFailed.value = false
  backdropFailed.value = false
  try {
    const data = await organizeApi.tmdbDetails(expectedKind, id)
    if (seq !== detailsSeq) return
    if (data.kind !== expectedKind || data.id !== id) throw new Error('条目与所选类型或 ID 不符')
    if (data.kind === 'movie' && correctionScope.value === 'season') correctionScope.value = 'work'
    details.value = data
  } catch (err) {
    if (seq === detailsSeq) detailsError.value = `读取 TMDB 详情失败：${err instanceof Error ? err.message : String(err)}`
  } finally {
    if (seq === detailsSeq) detailsLoading.value = false
  }
}

async function loadSeason(tmdbId: number, seasonNum: number) {
  const seq = ++seasonSeq
  seasonLoading.value = true
  seasonError.value = ''
  stillFailed.value = false
  try {
    const data = await organizeApi.tmdbSeason(tmdbId, seasonNum)
    if (seq === seasonSeq) seasonDetails.value = data
  } catch (err) {
    if (seq === seasonSeq) seasonError.value = `读取第 ${seasonNum} 季失败：${err instanceof Error ? err.message : String(err)}`
  } finally {
    if (seq === seasonSeq) seasonLoading.value = false
  }
}

function onSeasonPickerChange(event: Event) {
  const val = (event.target as HTMLSelectElement).value
  manual.season = val
  manual.episode = ''
}

function onEpisodePickerChange(event: Event) {
  manual.episode = (event.target as HTMLSelectElement).value
}

function buildCorrectionPayload() {
  const t = props.target!
  const tv = details.value!.kind === 'tv'
  return {
    ...(isBatch.value ? { record_ids: t.batchItems!.map(i => i.recordId) } :
      t.recordId && (correctionScope.value === 'file' || !t.jobId) ? { record_id: t.recordId } : { job_id: t.jobId }),
    kind: details.value!.kind,
    tmdb_id: details.value!.id,
    scope: isBatch.value ? 'records' : correctionScope.value,
    ...(!isBatch.value && correctionScope.value === 'season' ? { season: Number(correctionSeason.value) } : {}),
    ...(tv && manual.season !== '' ? { override_season: Number(manual.season) } : {}),
    ...(tv && manual.allowSpecial ? { allow_special: true } : {}),
    ...(tv && manual.allowMulti ? { allow_multi: true } : {}),
  }
}

async function loadCorrectionPreview() {
  if (!isCorrection.value || !details.value) return
  const seq = ++correctionSeq
  correctionBusy.value = true
  correctionError.value = ''
  correctionPreview.value = null
  try {
    const res = await organizeApi.previewCorrection(buildCorrectionPayload())
    if (seq === correctionSeq) correctionPreview.value = res
  } catch (err) {
    if (seq === correctionSeq) correctionError.value = err instanceof Error ? err.message : String(err)
  } finally {
    if (seq === correctionSeq) correctionBusy.value = false
  }
}

function buildManualPayload() {
  const t = props.target!
  const payload: Record<string, unknown> = {
    ids: t.remoteIds || [],
    kind: details.value!.kind,
    tmdb_id: details.value!.id,
    target: manual.target.trim(),
    mode: manual.mode,
    offset: Number(manual.offset) || 0,
    allow_special: manual.allowSpecial,
    allow_multi: manual.allowMulti,
    manual: true,
  }
  if (details.value!.kind === 'tv') {
    if (manual.season !== '') payload.season = Number(manual.season)
    if (manual.episode !== '') payload.episode = Number(manual.episode)
  }
  return payload
}

async function previewManualPlan() {
  if (!props.target || !details.value) return
  const seq = ++manualSeq
  manualPreviewBusy.value = true
  manualPlan.value = null
  try {
    const res = await organizeApi.previewPlan(buildManualPayload())
    if (seq === manualSeq) manualPlan.value = res
  } catch (err) {
    if (seq === manualSeq) reportError(err, '生成整理预览失败')
  } finally {
    if (seq === manualSeq) manualPreviewBusy.value = false
  }
}

async function submit() {
  if (!props.target || !details.value || !canSubmit.value) return
  submitting.value = true
  try {
    const t = props.target
    if (t.mode === 'manual-single' && manualPlan.value) {
      await organizeApi.executePlan({ ...buildManualPayload(), digest: manualPlan.value.digest })
      pushToast('单文件手动整理任务已提交', 'ok')
    } else if (isCorrection.value && correctionPreview.value) {
      const { digest, total } = correctionPreview.value
      await organizeApi.executeCorrection({ ...buildCorrectionPayload(), digest })
      pushToast(`已提交 ${total} 个文件的纠错整理`, 'ok')
    } else if (t.jobId) {
      const opts: { season?: number; episode?: number; allow_special?: boolean; allow_multi?: boolean } = {}
      if (details.value.kind === 'tv') {
        if (manual.season !== '') opts.season = Number(manual.season)
        if (manual.episode !== '') opts.episode = Number(manual.episode)
        if (manual.allowSpecial) opts.allow_special = true
        if (manual.allowMulti) opts.allow_multi = true
      }
      await ingestApi.confirmJob(t.jobId, details.value.kind, details.value.id, opts)
      pushToast('已确认 TMDB 匹配并继续整理', 'ok')
    } else if (t.recordId) {
      await organizeApi.retryRecord(t.recordId, { kind: details.value.kind, id: details.value.id })
      pushToast('已按新 TMDB 条目重新整理', 'ok')
    }
    emit('done')
    emit('close')
  } catch (err) {
    reportError(err, '提交匹配失败')
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div v-if="target" class="modal-backdrop" @click.self="emit('close')">
    <div class="modal-panel wide" role="dialog" aria-modal="true" :aria-label="modalTitle">
      <div class="modal-header">
        <div>
          <span class="page-kicker">TMDB WORKBENCH</span>
          <h2 class="card-title">{{ modalTitle }}</h2>
          <p class="card-desc mono" style="overflow-wrap: anywhere">{{ isBatch ? target.title : target.sourceName || target.title }}</p>
        </div>
        <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭媒体整理弹窗" @click="emit('close')">
          <X :size="16" />
        </button>
      </div>

      <div class="modal-body">
        <!-- Step 0: Actual Job Resource Context & Diagnosis (eliminates guesswork!) -->
        <div v-if="target.jobId" class="job-ctx-box" :class="jobCtx?.diagnosis?.category === 'possible_mismatch' ? 'is-mismatch' : ''">
          <div class="job-ctx-head">
            <div class="job-ctx-title-row">
              <AlertTriangle
                v-if="jobCtx?.diagnosis?.category === 'possible_mismatch' || jobCtx?.diagnosis?.category === 'error'"
                :size="15"
                style="color: var(--status-danger); flex-shrink: 0"
              />
              <FolderOpen v-else :size="15" style="color: var(--accent); flex-shrink: 0" />
              <strong>实际接收资源核对</strong>
              <span v-if="jobCtx?.rss?.subscription_name" class="chip accent">
                追更：{{ jobCtx.rss.subscription_name }}
              </span>
              <span v-else-if="jobCtx?.job?.source" class="chip">{{ sourceLabel(jobCtx.job.source) }}</span>
              <a
                v-if="jobCtx?.job?.share_url"
                :href="jobCtx.job.share_url"
                target="_blank"
                rel="noopener noreferrer"
                class="job-ctx-link"
              >
                原分享链接 <ExternalLink :size="11" />
              </a>
            </div>
            <button
              v-if="jobCtx?.diagnosis?.suggested_query && jobCtx.diagnosis.suggested_query !== query"
              type="button"
              class="btn btn-sm"
              @click="searchByActualFile"
            >
              <Search :size="12" /> 按实际文件名搜 TMDB（{{ jobCtx.diagnosis.suggested_query }}）
            </button>
          </div>

          <div v-if="jobCtxLoading && !jobCtx" class="field-help">正在读取实际接收的文件列表与云端位置…</div>
          <template v-else-if="jobCtx">
            <p class="job-ctx-summary" :class="jobCtx.diagnosis.category === 'possible_mismatch' ? 'danger' : ''">
              {{ jobCtx.diagnosis.summary }}
            </p>

            <div v-if="jobCtx.rss?.item_title" class="job-ctx-meta-line">
              <span class="job-ctx-k">原帖子标题</span>
              <span class="job-ctx-v">{{ jobCtx.rss.item_title }}</span>
            </div>

            <div v-if="jobCtx.stage_items.length" class="job-ctx-meta-line">
              <span class="job-ctx-k">实际接收目录</span>
              <span class="job-ctx-v mono">
                <template v-for="(si, idx) in jobCtx.stage_items" :key="si.id || idx">
                  {{ idx > 0 ? '；' : '' }}{{ si.name }}<template v-if="si.size"> ({{ formatBytes(si.size) }})</template>
                </template>
              </span>
            </div>

            <div v-if="jobCtx.files.length" class="job-ctx-files">
              <div v-for="(f, idx) in jobCtx.files.slice(0, 6)" :key="f.remote_id || idx" class="job-ctx-file-row">
                <FileVideo :size="13" style="flex-shrink: 0; color: var(--accent)" />
                <div class="job-ctx-file-main">
                  <div class="mono job-ctx-file-name">{{ f.name }}</div>
                  <div v-if="f.remote_path" class="field-help mono" style="overflow-wrap: anywhere">
                    当前 115 位置：{{ f.remote_path }}
                  </div>
                </div>
                <span v-if="f.size" class="chip mono">{{ formatBytes(f.size) }}</span>
                <span class="badge" :class="f.published ? 'ok' : 'warn'">{{ f.published ? '已入库' : '未入库' }}</span>
              </div>
              <div v-if="jobCtx.files.length > 6" class="field-help">其余 {{ jobCtx.files.length - 6 }} 个文件已折叠</div>
            </div>
          </template>
        </div>

        <!-- Step 1: Search or Direct TMDB ID -->
        <div class="match-query-grid">
          <label class="field">
            <span class="field-label">媒体类型</span>
            <select v-model="kind" class="select" aria-label="媒体类型" @change="changeKind">
              <option value="">全部类型</option>
              <option value="movie">电影</option>
              <option value="tv">电视剧</option>
            </select>
          </label>
          <label class="field">
            <span class="field-label">TMDB ID</span>
            <div class="input-group">
              <input
                v-model="tmdbIdInput"
                class="input mono"
                inputmode="numeric"
                aria-label="TMDB ID"
                placeholder="例如 603"
                @keyup.enter="loadDetailsById"
              />
              <button type="button" class="btn btn-primary" :disabled="detailsLoading" @click="loadDetailsById">
                <RefreshCw v-if="detailsLoading" :size="14" class="spin" />
                <Search v-else :size="14" />
                读取详情
              </button>
            </div>
          </label>
        </div>

        <div class="input-group">
          <input
            v-model="query"
            class="input"
            aria-label="关键词"
            placeholder="或按中文/外文片名搜索 TMDB 候选…"
            @input="clearSearch"
            @keyup.enter="searchCandidates()"
          />
          <button type="button" class="btn" :disabled="searching || !query.trim()" @click="searchCandidates()">
            <Search :size="14" /> {{ searching ? '搜索中…' : '查询候选' }}
          </button>
        </div>

        <div v-if="searchError" class="callout danger" role="alert">{{ searchError }}</div>
        <div v-else-if="searchMessage" class="field-help" role="status">{{ searchMessage }}</div>
        <div v-if="candidates.length" class="candidate-grid">
          <button
            v-for="item in candidates.slice(0, 8)"
            :key="`${item.kind}-${item.id}`"
            type="button"
            class="candidate-card"
            :class="{ selected: details?.id === item.id && details?.kind === item.kind }"
            @click="selectCandidate(item)"
          >
            <img
              v-if="item.poster_path"
              class="candidate-thumb"
              :src="organizeApi.tmdbImageURL(item.poster_path)"
              :alt="item.title"
            />
            <div v-else class="candidate-thumb placeholder">
              <Tv v-if="item.kind === 'tv'" :size="16" />
              <Film v-else :size="16" />
            </div>
            <div class="candidate-copy">
              <strong>{{ item.title }}</strong>
              <small>{{ item.year || '年份未知' }} · #{{ item.id }} · {{ item.kind === 'tv' ? '电视剧' : '电影' }}</small>
              <small v-if="item.reasons?.length" :title="item.reasons.join('；')">原任务评分 {{ item.score }} · {{ item.reasons[1] || item.reasons[0] }}</small>
              <p v-if="item.overview">{{ item.overview }}</p>
            </div>
          </button>
        </div>

        <div v-if="detailsError" class="callout danger" role="alert">{{ detailsError }}</div>
        <!-- Step 2: Rich TMDB Metadata Card -->
        <div v-if="details" class="meta-card" :class="{ 'batch-meta': isBatch }">
          <div class="meta-poster">
            <img
              v-if="details.poster_path && !posterFailed"
              :src="organizeApi.tmdbImageURL(details.poster_path)"
              :alt="`${details.title}海报`"
              @error="posterFailed = true"
            />
            <div v-else class="meta-poster-fallback">
              <ImageOff :size="20" />
              <span>{{ details.poster_path ? '图片加载失败' : '暂无图片' }}</span>
            </div>
          </div>
          <div class="meta-body">
            <div class="meta-title-row">
              <h3>{{ details.title }} <span v-if="details.year">({{ details.year }})</span></h3>
              <span class="chip accent">{{ details.kind === 'tv' ? '电视剧' : '电影' }} #{{ details.id }}</span>
              <span v-if="details.rating" class="chip">评分 {{ details.rating.toFixed(1) }}</span>
              <span v-if="details.runtime" class="chip">{{ details.runtime }} 分钟</span>
            </div>
            <div class="meta-sub">
              <span v-if="details.original_title">原名：{{ details.original_title }}</span>
              <span v-if="details.date || details.release_date || details.first_air_date">
                首播/上映：{{ details.date || details.release_date || details.first_air_date }}
              </span>
              <span v-if="details.origin_countries?.length">地区：{{ details.origin_countries.join('/') }}</span>
              <span v-if="details.genres?.length">类型：{{ details.genres.join(' · ') }}</span>
            </div>
            <p v-if="details.overview" class="meta-overview">{{ details.overview }}</p>

            <details v-if="details.backdrop_path" class="backdrop-details">
              <summary>查看背景图预览</summary>
              <img
                v-if="!backdropFailed"
                class="backdrop-img"
                :src="organizeApi.tmdbImageURL(details.backdrop_path)"
                :alt="`${details.title}背景图`"
                @error="backdropFailed = true"
              />
              <span v-else class="field-help">背景图加载失败</span>
            </details>
          </div>
        </div>

        <div v-if="seasonError && details?.kind === 'tv'" class="callout danger" role="alert">
          {{ seasonError }}
          <button type="button" class="btn btn-sm" @click="loadSeason(details.id, Number(manual.season))">重新读取季信息</button>
        </div>

        <!-- Step 3A-Job: Optional Season / Episode Override for confirm-job TV mode -->
        <div v-if="target.mode === 'confirm-job' && details && details.kind === 'tv'" class="sub-panel">
          <div class="sub-panel-head">
            <strong>指定季 / 集（可选，文件名缺少 SxxExx 时必填）</strong>
            <span class="field-help">若文件名自带标准 S01E01 可留空；若报错「季集不明确」，在此直接指定即可入库</span>
          </div>
          <div class="form-grid">
            <label v-if="details.seasons?.length" class="field">
              <span class="field-label">选择季</span>
              <select :value="manual.season" class="select" aria-label="选择季" @change="onSeasonPickerChange">
                <option value="">自动识别</option>
                <option v-for="s in details.seasons" :key="s.season_number" :value="String(s.season_number)">
                  {{ seasonLabel(s) }}
                </option>
              </select>
            </label>
            <label v-if="seasonDetails?.episodes?.length" class="field">
              <span class="field-label">选择集 {{ seasonLoading ? '(加载中…)' : '' }}</span>
              <select :value="manual.episode" class="select" aria-label="选择集" @change="onEpisodePickerChange">
                <option value="">自动识别 / 多集留空</option>
                <option v-for="ep in seasonDetails.episodes" :key="ep.episode_number" :value="String(ep.episode_number)">
                  第 {{ ep.episode_number }} 集{{ ep.name ? ` · ${ep.name}` : '' }}
                </option>
              </select>
            </label>
            <label class="field">
              <span class="field-label">季号（手填覆盖）</span>
              <input v-model="manual.season" class="input mono" type="number" min="0" max="99" placeholder="留空自动" />
            </label>
            <label class="field">
              <span class="field-label">集号（手填覆盖）</span>
              <input v-model="manual.episode" class="input mono" type="number" min="1" max="9999" placeholder="留空自动" />
            </label>
          </div>
          <div v-if="selectedEpisodeObj" class="episode-preview">
            <img
              v-if="selectedEpisodeObj.still_path && !stillFailed"
              class="episode-still"
              :src="organizeApi.tmdbImageURL(selectedEpisodeObj.still_path)"
              :alt="`${selectedEpisodeObj.name}剧照`"
              @error="stillFailed = true"
            />
            <div>
              <strong>第 {{ selectedEpisodeObj.episode_number }} 集 · {{ selectedEpisodeObj.name || '未命名' }}</strong>
              <small v-if="selectedEpisodeObj.air_date">首播：{{ selectedEpisodeObj.air_date }}</small>
              <p v-if="selectedEpisodeObj.overview">{{ selectedEpisodeObj.overview }}</p>
            </div>
          </div>
          <div class="check-inline-row">
            <label class="check-label">
              <input v-model="manual.allowSpecial" type="checkbox" />
              确认归入特别篇（Season 00）
            </label>
            <label class="check-label">
              <input v-model="manual.allowMulti" type="checkbox" />
              确认多集合集范围文件
            </label>
          </div>
        </div>

        <!-- Step 3A: Manual Single File Season/Episode & Plan Preview -->
        <div v-if="target.mode === 'manual-single' && details" class="sub-panel">
          <div class="sub-panel-head">
            <strong>整理参数与路径预览</strong>
            <span class="field-help">任一参数改动会清空旧预览，重新预览后方可确认整理</span>
          </div>

          <div v-if="details.kind === 'tv'" class="form-grid">
            <label v-if="details.seasons?.length" class="field">
              <span class="field-label">选择季</span>
              <select :value="manual.season" class="select" aria-label="选择季" @change="onSeasonPickerChange">
                <option value="">自动识别</option>
                <option v-for="s in details.seasons" :key="s.season_number" :value="String(s.season_number)">
                  {{ seasonLabel(s) }}
                </option>
              </select>
            </label>
            <label v-if="seasonDetails?.episodes?.length" class="field">
              <span class="field-label">选择集 {{ seasonLoading ? '(加载中…)' : '' }}</span>
              <select :value="manual.episode" class="select" aria-label="选择集" @change="onEpisodePickerChange">
                <option value="">保留自动/多集范围</option>
                <option v-for="ep in seasonDetails.episodes" :key="ep.episode_number" :value="String(ep.episode_number)">
                  第 {{ ep.episode_number }} 集{{ ep.name ? ` · ${ep.name}` : '' }}
                </option>
              </select>
            </label>
            <label class="field">
              <span class="field-label">季号（手填覆盖）</span>
              <input v-model="manual.season" class="input mono" type="number" min="0" max="99" aria-label="季号" />
            </label>
            <label class="field">
              <span class="field-label">集号（手填覆盖，多集留空）</span>
              <input v-model="manual.episode" class="input mono" type="number" min="1" max="9999" aria-label="集号" />
            </label>
          </div>

          <div v-if="selectedEpisodeObj" class="episode-preview">
            <img
              v-if="selectedEpisodeObj.still_path && !stillFailed"
              class="episode-still"
              :src="organizeApi.tmdbImageURL(selectedEpisodeObj.still_path)"
              :alt="`${selectedEpisodeObj.name}剧照`"
              @error="stillFailed = true"
            />
            <div>
              <strong>第 {{ selectedEpisodeObj.episode_number }} 集 · {{ selectedEpisodeObj.name || '未命名' }}</strong>
              <small v-if="selectedEpisodeObj.air_date">首播：{{ selectedEpisodeObj.air_date }}</small>
              <p v-if="selectedEpisodeObj.overview">{{ selectedEpisodeObj.overview }}</p>
            </div>
          </div>

          <div class="form-grid">
            <label class="field">
              <span class="field-label">目标二级子目录（留空按分类规则）</span>
              <input v-model="manual.target" class="input" placeholder="例如 欧美剧 或 动画电影" />
            </label>
            <label class="field">
              <span class="field-label">整理方式（留空沿用全局策略）</span>
              <select v-model="manual.mode" class="select">
                <option value="">沿用全局默认</option>
                <option value="copy">复制</option>
                <option value="hardlink">硬链接</option>
                <option value="symlink">软链接</option>
                <option value="move">移动</option>
              </select>
            </label>
            <label v-if="details.kind === 'tv'" class="field">
              <span class="field-label">集号偏移（批量/纠偏用）</span>
              <input v-model.number="manual.offset" class="input mono" type="number" />
            </label>
          </div>

          <div v-if="details.kind === 'tv'" class="check-inline-row">
            <label class="check-label">
              <input v-model="manual.allowSpecial" type="checkbox" aria-label="确认特别篇" />
              确认归入特别篇（Season 00）
            </label>
            <label class="check-label">
              <input v-model="manual.allowMulti" type="checkbox" aria-label="确认多集范围" />
              确认多集合集范围文件
            </label>
          </div>

          <div class="toolbar">
            <button type="button" class="btn btn-primary btn-sm" :disabled="manualPreviewBusy" @click="previewManualPlan">
              <RefreshCw v-if="manualPreviewBusy" :size="13" class="spin" />
              {{ manualPreviewBusy ? '生成预览中…' : '预览整理路径' }}
            </button>
            <span v-if="manualPlan" class="badge ok">已生成计划摘要，可确认执行</span>
          </div>

          <div v-if="manualPlan" class="plan-list">
            <div v-for="(item, idx) in manualPlan.items" :key="idx" class="plan-item">
              <div class="plan-item-head">
                <strong>{{ item.media?.name || `文件 #${idx + 1}` }}</strong>
                <span v-if="item.skip" class="badge warn">{{ item.skip }}</span>
                <span v-else class="badge ok">写入成品</span>
              </div>
              <div v-if="item.upload_archive?.relative" class="field-help mono">
                115 整理目录：{{ item.upload_archive.relative }} → {{ item.link?.source_path }}
              </div>
              <div class="field-help mono">目标路径：{{ item.link?.output_path || '-' }}</div>
              <div v-if="item.retire?.length" class="field-help" style="color: var(--status-warn)">
                将按淘汰策略清理旧版：{{ item.retire.join('；') }}
              </div>
            </div>
          </div>
        </div>

        <!-- Step 3B: Correction Scope Preview -->
        <div v-if="isCorrection && details" class="sub-panel">
          <div v-if="isBatch" class="sub-panel-head">
            <strong>仅纠错已选的 {{ target.batchItems?.length }} 个文件</strong>
            <span v-if="details.kind === 'tv'" class="field-help">TMDB 按整部剧返回候选。选择目标季后，逐个保留原集号。</span>
          </div>
          <div class="form-grid">
            <label v-if="!isBatch" class="field">
              <span class="field-label">纠错范围</span>
              <select v-model="correctionScope" class="select" :disabled="submitting">
                <option value="work">整部作品（含已跳过文件）</option>
                <option v-if="details.kind === 'tv'" value="season">指定整季</option>
                <option v-if="target.recordId" value="file">仅当前文件</option>
              </select>
            </label>
            <label v-if="!isBatch && correctionScope === 'season'" class="field">
              <span class="field-label">原季号（筛选文件）</span>
              <input v-model.number="correctionSeason" class="input mono" type="number" min="0" max="99" />
            </label>
            <label v-if="details.kind === 'tv'" class="field">
              <span class="field-label">目标季（保留各自集号）</span>
              <select v-if="details.seasons?.length" v-model="manual.season" class="select" aria-label="目标季" :disabled="submitting">
                <option value="">自动识别，保留每个文件的季号</option>
                <option v-if="manual.season !== '' && !selectedSeason" :value="manual.season" disabled>第 {{ manual.season }} 季（TMDB 未收录）</option>
                <option v-for="s in details.seasons" :key="s.season_number" :value="String(s.season_number)">
                  {{ seasonLabel(s) }}
                </option>
              </select>
              <input v-else v-model="manual.season" class="input mono" aria-label="目标季" type="number" min="0" max="99" placeholder="留空自动识别" />
            </label>
          </div>
          <div v-if="details.kind === 'tv'" class="check-inline-row">
            <label class="check-label">
              <input v-model="manual.allowSpecial" type="checkbox" />
              确认归入特别篇（Season 00）
            </label>
            <label class="check-label">
              <input v-model="manual.allowMulti" type="checkbox" />
              确认多集合集范围文件
            </label>
          </div>
          <div class="toolbar">
            <button type="button" class="btn btn-sm" :disabled="correctionBusy" @click="loadCorrectionPreview">
              <RefreshCw :size="13" :class="{ spin: correctionBusy }" /> {{ correctionBusy ? '正在预览…' : '刷新纠错预览' }}
            </button>
            <span v-if="correctionPreview" class="field-help">
              共 {{ correctionPreview.total }} 个文件，其中 {{ correctionPreview.already_correct }} 个已匹配正确
              {{ correctionPreview.cloud ? '（同步校正 115 分类目录）' : '' }}
            </span>
          </div>
          <div v-if="correctionError" class="callout danger" role="alert">{{ correctionError }}</div>
          <div v-if="correctionPreview?.items?.length" class="plan-list">
            <div v-for="item in correctionPreview.items" :key="item.remote_id" class="plan-item">
              <div class="plan-item-head">
                <strong class="correction-name">{{ item.name }}</strong>
                <span class="badge" :class="item.skip ? 'neutral' : 'info'">{{ item.skip || '重新整理' }}</span>
              </div>
              <strong v-if="details.kind === 'tv'">
                {{ formatSeasonEpisode(item.season, item.episode, item.episode_end) }}
                <template v-if="item.season === seasonDetails?.season_number">
                  {{ seasonDetails.episodes?.find(e => e.episode_number === item.episode)?.name }}
                </template>
              </strong>
              <div v-if="item.archive" class="field-help mono">115 归档：{{ item.archive }}</div>
              <div class="field-help mono">成品：{{ item.output }}</div>
            </div>
          </div>
        </div>
      </div>

      <!-- Inline Safe Dismiss Confirmation Bar -->
      <div v-if="showDismissConfirm && target.jobId" class="dismiss-bar">
        <div class="dismiss-bar-checks">
          <strong>确认废弃此任务？</strong>
          <label class="check-label">
            <input v-model="dismissDeleteLibrary" type="checkbox" />
            同步清理 115 误归档文件与本地待整理残留（仅删未入库脏文件，不影响已入库剧集）
          </label>
          <label class="check-label">
            <input v-model="dismissDeleteInbox" type="checkbox" />
            同时删除 115 接收目录（Inbox）中的原件
          </label>
        </div>
        <div class="dismiss-bar-actions">
          <button type="button" class="btn btn-sm" :disabled="dismissing" @click="showDismissConfirm = false">取消</button>
          <button type="button" class="btn btn-danger btn-sm" :disabled="dismissing" @click="confirmDismissJob">
            <Trash2 :size="13" /> {{ dismissing ? '清理中…' : '确认废弃并清理' }}
          </button>
        </div>
      </div>

      <div class="modal-footer mcm-footer">
        <div class="mcm-footer-left">
          <button
            v-if="target.jobId && target.mode === 'confirm-job'"
            type="button"
            class="btn btn-danger btn-sm"
            :disabled="submitting || dismissing"
            @click="showDismissConfirm = !showDismissConfirm"
          >
            <Trash2 :size="14" /> 错链 / 废弃此任务
          </button>
        </div>
        <div class="mcm-footer-right">
          <button type="button" class="btn" :disabled="submitting || dismissing" @click="emit('close')">取消</button>
          <button type="button" class="btn btn-primary" :disabled="!canSubmit || dismissing" @click="submit">
            <Check :size="15" /> {{ submitting ? '提交中…' : target.mode === 'manual-single' ? '确认整理' : '确认并提交' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.match-query-grid {
  display: grid;
  grid-template-columns: 150px minmax(0, 1fr);
  gap: 12px;
}

.candidate-grid {
  /* A scrollable grid can otherwise shrink to zero once details appear. */
  flex-shrink: 0;
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  max-height: 220px;
  overflow-y: auto;
}

.candidate-card:only-child {
  grid-column: 1 / -1;
}

.candidate-card {
  display: grid;
  grid-template-columns: 44px minmax(0, 1fr);
  gap: 10px;
  padding: 8px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  text-align: left;
}

.candidate-card:hover,
.candidate-card.selected {
  border-color: var(--accent);
  background: var(--accent-soft);
}

.candidate-thumb {
  width: 44px;
  height: 64px;
  border-radius: 4px;
  object-fit: cover;
  background: var(--bg-elevated);
}

.candidate-thumb.placeholder {
  display: grid;
  place-items: center;
  color: var(--text-muted);
}

.candidate-copy {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.candidate-copy strong {
  font-size: 13px;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.candidate-copy small {
  font-size: 11px;
  color: var(--text-secondary);
}

.candidate-copy p {
  font-size: 11px;
  color: var(--text-muted);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.meta-card {
  display: grid;
  grid-template-columns: 104px minmax(0, 1fr);
  gap: 14px;
  padding: 14px;
  border-radius: var(--radius-md);
  border: 1px solid var(--accent-border);
  background: var(--bg-inset);
}

.meta-poster img,
.meta-poster-fallback {
  width: 104px;
  height: 152px;
  border-radius: 6px;
  object-fit: cover;
  border: 1px solid var(--border-subtle);
}

.meta-poster-fallback {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  background: var(--bg-elevated);
  color: var(--text-muted);
  font-size: 11px;
  text-align: center;
}

.meta-body {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
}

.meta-title-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.meta-title-row h3 {
  font-size: 16px;
  font-weight: 650;
}

.meta-sub {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 14px;
  font-size: 12px;
  color: var(--text-secondary);
}

.meta-overview {
  font-size: 13px;
  color: var(--text-secondary);
  line-height: 1.55;
}

.batch-meta .meta-overview {
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 3;
  overflow: hidden;
}

.backdrop-details summary {
  font-size: 12px;
  color: var(--accent);
  cursor: pointer;
}

.backdrop-img {
  margin-top: 8px;
  width: 100%;
  max-height: 200px;
  object-fit: cover;
  border-radius: 6px;
}

.sub-panel {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 14px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
}

.sub-panel-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.episode-preview {
  display: grid;
  grid-template-columns: 120px minmax(0, 1fr);
  gap: 12px;
  padding: 10px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
}

.episode-still {
  width: 120px;
  height: 68px;
  object-fit: cover;
  border-radius: 5px;
}

.episode-preview strong {
  display: block;
  font-size: 13px;
}

.episode-preview small {
  font-size: 11px;
  color: var(--text-muted);
}

.episode-preview p {
  margin-top: 4px;
  font-size: 12px;
  color: var(--text-secondary);
}

.check-inline-row {
  display: flex;
  gap: 18px;
  flex-wrap: wrap;
}

.check-label {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 13px;
  color: var(--text-primary);
}

.plan-list {
  max-height: 220px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.plan-item {
  padding: 10px 12px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  display: flex;
  flex-direction: column;
  gap: 4px;
  overflow-wrap: anywhere;
}

.correction-name { min-width: 0; }

.plan-item-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.job-ctx-box {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px 14px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
}

.job-ctx-box.is-mismatch {
  border-color: rgba(239, 68, 68, 0.45);
  background: rgba(239, 68, 68, 0.06);
}

.job-ctx-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.job-ctx-title-row {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
  font-size: 13px;
}

.job-ctx-link {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  font-size: 12px;
  color: var(--accent);
  text-decoration: none;
}

.job-ctx-link:hover {
  text-decoration: underline;
}

.job-ctx-summary {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.55;
  color: var(--text-secondary);
}

.job-ctx-summary.danger {
  color: var(--status-danger);
  font-weight: 500;
}

.job-ctx-meta-line {
  display: flex;
  align-items: baseline;
  gap: 8px;
  font-size: 12px;
}

.job-ctx-k {
  flex-shrink: 0;
  color: var(--text-muted);
  font-weight: 600;
}

.job-ctx-v {
  color: var(--text-primary);
  overflow-wrap: anywhere;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.job-ctx-files {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-top: 2px;
}

.job-ctx-file-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 10px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
}

.job-ctx-file-main {
  min-width: 0;
  flex: 1;
}

.job-ctx-file-name {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-primary);
  overflow-wrap: anywhere;
}

.dismiss-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  padding: 12px 18px;
  border-top: 1px solid rgba(239, 68, 68, 0.35);
  background: rgba(239, 68, 68, 0.08);
}

.dismiss-bar-checks {
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12.5px;
}

.dismiss-bar-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.mcm-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.mcm-footer-left,
.mcm-footer-right {
  display: flex;
  align-items: center;
  gap: 8px;
}

@media (max-width: 720px) {
  .match-query-grid,
  .candidate-grid,
  .episode-preview {
    grid-template-columns: minmax(0, 1fr);
  }

  .meta-card {
    grid-template-columns: 56px minmax(0, 1fr);
    gap: 10px;
    padding: 10px;
  }

  .meta-poster img,
  .meta-poster-fallback {
    width: 56px;
    height: 84px;
  }

  .batch-meta .meta-overview {
    display: none;
  }
}
</style>

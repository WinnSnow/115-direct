<script setup lang="ts">
import {
  ArrowRight,
  Eye,
  RefreshCw,
  RotateCcw,
  Search,
  Share2,
  Sparkles,
  Trash2,
  WandSparkles,
  X,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { organizeApi } from '../../api/endpoints'
import type { OrganizationRecord, RescrapeSelection } from '../../api/types'
import DeletePreviewModal, { type DeletePreviewEntry } from '../../components/DeletePreviewModal.vue'
import MatchCorrectionModal, { type MatchModalTarget } from '../../components/MatchCorrectionModal.vue'
import PathChain from '../../components/PathChain.vue'
import RescrapeModal from '../../components/RescrapeModal.vue'
import ShareLinkModal, { type ShareLinkTarget } from '../../components/ShareLinkModal.vue'
import StatusBadge from '../../components/StatusBadge.vue'
import { route } from '../../router'
import { canWrite, pushToast, refreshGlobalSummary, reportError } from '../../stores/app'
import { formatDateTime, formatSeasonEpisode, qualityChips } from '../../utils/format'

const records = ref<OrganizationRecord[]>([])
const total = ref(0)
const loading = ref(false)
const opBusy = ref('')
const statusFilter = ref(route.query.status || '')
const search = ref(route.query.q || '')
const page = ref(1)
const pageSize = ref(25)

const selectedIds = ref<string[]>([])
const inspected = ref<OrganizationRecord | null>(null)
const matchTarget = ref<MatchModalTarget | null>(null)
const deleteItems = ref<DeletePreviewEntry[]>([])
const deleteOpen = ref(false)
const shareTarget = ref<ShareLinkTarget | null>(null)
const rescrape = ref<RescrapeSelection | null>(null)
let searchTimer = 0

function openRecordShare(rows: OrganizationRecord[]) {
  const valid = rows.filter(r => r.remote_id)
  if (!valid.length) {
    pushToast('所选记录缺少 115 云端文件标识，无法生成分享链接', 'warn')
    return
  }
  shareTarget.value = {
    mode: 'files',
    fileIds: valid.map(r => r.remote_id),
    title: valid.length === 1 ? recordDisplayTitle(valid[0]) : `${recordDisplayTitle(valid[0])} 等 ${valid.length} 项`,
  }
}

const totalPages = computed(() => Math.max(1, Math.ceil(total.value / pageSize.value)))
const allPageSelected = computed(() => records.value.length > 0 && records.value.every(r => selectedIds.value.includes(r.id)))
const selectedRecords = computed(() => records.value.filter(r => selectedIds.value.includes(r.id)))
const selectedOutputs = computed(() => selectedRecords.value.filter(hasOutput))

function hasOutput(r: OrganizationRecord) {
  return Boolean(r.remote_id && r.tmdb_id && r.output_path && /\.strm$/i.test(r.output_path) &&
    ['success', 'completed', 'cleaned'].includes(r.status || ''))
}

function openRescrape(rows: OrganizationRecord[]) {
  if (!canWrite.value || !rows.length || opBusy.value) return
  inspected.value = null
  rescrape.value = { remote_ids: [...new Set(rows.map(r => r.remote_id))] }
}

async function loadRecords() {
  loading.value = true
  try {
    const res = await organizeApi.records({
      status: statusFilter.value || undefined,
      q: search.value.trim() || undefined,
      limit: pageSize.value,
      offset: (page.value - 1) * pageSize.value,
    })
    records.value = res.items || []
    total.value = res.total || 0
    if (inspected.value) {
      inspected.value = records.value.find(r => r.id === inspected.value?.id) || inspected.value
    }
    void refreshGlobalSummary()
  } catch (err) {
    reportError(err, '读取媒体整理记录失败')
  } finally {
    loading.value = false
  }
}

watch(statusFilter, () => {
  page.value = 1
  selectedIds.value = []
  void loadRecords()
})

watch(search, () => {
  window.clearTimeout(searchTimer)
  searchTimer = window.setTimeout(() => {
    page.value = 1
    void loadRecords()
  }, 300)
})

function toggleSelectAll() {
  if (allPageSelected.value) {
    selectedIds.value = []
  } else {
    selectedIds.value = records.value.map(r => r.id)
  }
}

function toggleSelect(id: string) {
  if (selectedIds.value.includes(id)) {
    selectedIds.value = selectedIds.value.filter(i => i !== id)
  } else {
    selectedIds.value = [...selectedIds.value, id]
  }
}

function recordDisplayTitle(r: OrganizationRecord): string {
  const base = (r.name || '未命名媒体').replace(/\.[^.]+$/, '')
  const se = formatSeasonEpisode(r.season, r.episode, r.episode_end)
  return se ? `${base} · ${se}` : base
}

async function runQueueLocal(full: boolean) {
  if (opBusy.value) return
  opBusy.value = full ? 'full' : 'inc'
  try {
    const res = await organizeApi.queueLocal(full)
    pushToast(
      `${full ? '全量' : '增量'}媒体整理已提交：新排队 ${res.queued || 0}，重排 ${res.requeued || 0}，跳过 ${res.skipped || 0}`,
      'ok',
    )
    await loadRecords()
  } catch (err) {
    reportError(err, '触发本地媒体整理失败')
  } finally {
    opBusy.value = ''
  }
}

async function runScrapeLibrary() {
  if (opBusy.value) return
  opBusy.value = 'scrape'
  try {
    await organizeApi.scrapeLibrary()
    window.dispatchEvent(new Event('scrape-changed'))
    pushToast('全库补全刮削任务已排队', 'ok')
    await loadRecords()
  } catch (err) {
    reportError(err, '启动全库刮削失败')
  } finally {
    opBusy.value = ''
  }
}

async function retrySingle(r: OrganizationRecord) {
  try {
    await organizeApi.retryRecord(r.id)
    pushToast(`已提交重新整理：${r.name}`, 'ok')
    await loadRecords()
  } catch (err) {
    reportError(err, '重新整理失败')
  }
}

async function restoreSingle(r: OrganizationRecord) {
  if (!r.remote_id) return
  try {
    await organizeApi.restoreMedia(r.remote_id)
    pushToast(`已恢复媒体关联：${r.name}`, 'ok')
    await loadRecords()
  } catch (err) {
    reportError(err, '恢复关联失败')
  }
}

async function batchRetry() {
  if (!selectedRecords.value.length) return
  opBusy.value = 'batch-retry'
  try {
    for (const r of selectedRecords.value) {
      await organizeApi.retryRecord(r.id)
    }
    pushToast(`已批量提交 ${selectedRecords.value.length} 条重新整理`, 'ok')
    selectedIds.value = []
    await loadRecords()
  } catch (err) {
    reportError(err, '批量重整失败')
  } finally {
    opBusy.value = ''
  }
}

function recordMatch(r: OrganizationRecord) {
  return {
    title: r.match_hint?.title || r.name,
    sourceName: r.name,
    recordId: r.id,
    initialKind: r.kind === 'tv' || r.kind === 'movie' ? r.kind : r.match_hint?.kind,
    initialTmdbId: r.tmdb_id || 0,
    // Unrecognized links use 0/0 as a placeholder, not Season 00.
    initialSeason: r.episode || r.season ? r.season : r.match_hint?.season,
    initialEpisode: r.episode,
    initialCandidates: r.candidates,
  } satisfies Omit<MatchModalTarget, 'mode'>
}

function openManualSingle(r: OrganizationRecord) {
  if (!r.remote_id) {
    openCorrection(r)
    return
  }
  matchTarget.value = {
    mode: 'manual-single',
    ...recordMatch(r),
    remoteIds: [r.remote_id],
  }
}

function openCorrection(r: OrganizationRecord) {
  matchTarget.value = {
    mode: 'correction',
    ...recordMatch(r),
    jobId: r.task_id || undefined,
  }
}

function openBatchCorrection() {
  if (!selectedRecords.value.length) return
  const batchItems = selectedRecords.value.map(recordMatch)
  const first = batchItems[0]
  matchTarget.value = {
    mode: 'batch-records',
    title: first.title,
    sourceName: first.sourceName,
    batchItems,
    initialKind: first.initialKind,
    initialCandidates: first.initialCandidates,
    initialTmdbId: batchItems.every(i => i.initialTmdbId === first.initialTmdbId && i.initialKind === first.initialKind) ? first.initialTmdbId : 0,
  }
}

function onMatchDone() {
  selectedIds.value = []
  void loadRecords()
}

async function openDeletePreview(rows: OrganizationRecord[]) {
  const valid = rows.filter(r => r.remote_id)
  if (!valid.length) {
    pushToast('所选记录没有可删除的远端媒体标识', 'warn')
    return
  }
  opBusy.value = 'delete-preview'
  try {
    const list: DeletePreviewEntry[] = []
    for (const r of valid) {
      const preview = await organizeApi.deletePreview(r.remote_id)
      list.push({ ...preview, title: recordDisplayTitle(r) })
    }
    deleteItems.value = list
    deleteOpen.value = true
  } catch (err) {
    reportError(err, '生成删除预览失败')
  } finally {
    opBusy.value = ''
  }
}

function goPage(next: number) {
  page.value = Math.min(totalPages.value, Math.max(1, next))
  selectedIds.value = []
  void loadRecords()
}

function onPageSizeChange(e: Event) {
  pageSize.value = Number((e.target as HTMLSelectElement).value) || 25
  page.value = 1
  void loadRecords()
}

onMounted(() => void loadRecords())
onBeforeUnmount(() => window.clearTimeout(searchTimer))
</script>

<template>
  <div class="page-stack">
    <!-- Top Ops Banner -->
    <section class="card">
      <div class="card-header" style="margin-bottom: 0">
        <div>
          <h2 class="card-title">本地媒体整理记录</h2>
          <p class="card-desc">
            展示每条文件的 TMDB 识别、命名、落位与版本组状态。点击行可滑出右侧详情抽屉查看完整路径与恢复操作。
          </p>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-sm" :disabled="!canWrite || Boolean(opBusy)" @click="runQueueLocal(false)">
            <RefreshCw :size="13" :class="{ spin: opBusy === 'inc' }" /> 增量整理待整理
          </button>
          <button type="button" class="btn btn-sm" :disabled="!canWrite || Boolean(opBusy)" @click="runQueueLocal(true)">
            <RefreshCw :size="13" :class="{ spin: opBusy === 'full' }" /> 全量重整本地库
          </button>
          <button type="button" class="btn btn-sm" :disabled="!canWrite || Boolean(opBusy)" @click="runScrapeLibrary">
            <Sparkles :size="13" :class="{ spin: opBusy === 'scrape' }" /> 全库补全刮削
          </button>
          <button type="button" class="btn btn-primary btn-sm" :disabled="loading" @click="loadRecords">
            <RefreshCw :size="13" :class="{ spin: loading }" /> 刷新
          </button>
        </div>
      </div>
    </section>

    <!-- Filters + Search -->
    <div class="toolbar">
      <div class="pill-row">
        <button
          v-for="f in [
            { k: '', l: '全部' },
            { k: 'success', l: '成功' },
            { k: 'unrecognized', l: '未识别' },
            { k: 'needs_confirmation', l: '待确认' },
            { k: 'skipped', l: '已跳过' },
            { k: 'failed', l: '失败' },
          ]"
          :key="f.k"
          type="button"
          class="pill"
          :class="{ active: statusFilter === f.k }"
          @click="statusFilter = f.k"
        >
          {{ f.l }}
        </button>
      </div>
      <label class="search-box">
        <Search :size="14" />
        <input v-model="search" class="input" placeholder="按片名 / 路径 / 任务 ID / Remote ID 搜索…" />
      </label>
    </div>

    <!-- Batch Action Bar -->
    <div v-if="selectedIds.length" class="card card-compact batch-bar">
      <span>已选 <strong>{{ selectedIds.length }}</strong> 条记录</span>
      <div class="page-actions">
        <button type="button" class="btn btn-primary btn-sm" :disabled="!canWrite" @click="openRecordShare(selectedRecords)">
          <Share2 :size="13" /> 批量生成 115 分享
        </button>
        <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="openBatchCorrection">
          <Search :size="13" /> 批量纠错 TMDB
        </button>
        <button v-if="selectedOutputs.length" type="button" class="btn btn-sm" :disabled="!canWrite || Boolean(opBusy)"
          @click="openRescrape(selectedOutputs)">
          <Sparkles :size="13" /> 批量重新刮削（{{ selectedOutputs.length }}）
        </button>
        <button type="button" class="btn btn-sm" :disabled="!canWrite || opBusy === 'batch-retry'" @click="batchRetry">
          <RefreshCw :size="13" :class="{ spin: opBusy === 'batch-retry' }" /> 批量重新整理
        </button>
        <button type="button" class="btn btn-danger btn-sm" :disabled="!canWrite || Boolean(opBusy)" @click="openDeletePreview(selectedRecords)">
          <Trash2 :size="13" /> 批量删除预览
        </button>
        <button type="button" class="btn btn-ghost btn-sm" @click="selectedIds = []">清除选择</button>
      </div>
    </div>

    <!-- Records Table -->
    <div class="table-wrap">
      <table class="data-table record-table">
        <thead>
          <tr>
            <th style="width: 36px">
              <input type="checkbox" :checked="allPageSelected" aria-label="全选当前页" @change="toggleSelectAll" />
            </th>
            <th>媒体条目与质量</th>
            <th>TMDB 匹配 / 方式</th>
            <th>状态与时间</th>
            <th>操作</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="r in records"
            :key="r.id"
            :class="{ 'row-active': inspected?.id === r.id }"
            style="cursor: pointer"
            @click="inspected = r"
          >
            <td @click.stop>
              <input
                type="checkbox"
                :checked="selectedIds.includes(r.id)"
                :aria-label="`选择 ${r.name}`"
                @change="toggleSelect(r.id)"
              />
            </td>
            <td>
              <div class="rec-title">
                <strong>{{ r.name }}</strong>
                <div class="chip-row">
                  <span v-if="formatSeasonEpisode(r.season, r.episode, r.episode_end)" class="chip accent">
                    {{ formatSeasonEpisode(r.season, r.episode, r.episode_end) }}
                  </span>
                  <span v-for="q in qualityChips(r.quality)" :key="q" class="chip">{{ q }}</span>
                </div>
                <div v-if="r.output_path" class="field-help mono rec-path-preview" :title="r.output_path">
                  → {{ r.output_path }}
                </div>
              </div>
            </td>
            <td>
              <div class="rec-meta">
                <span>
                  {{ r.kind === 'tv' ? '电视剧' : r.kind === 'movie' ? '电影' : '未识别类型' }}
                  <template v-if="r.tmdb_id"> · <span class="mono">#{{ r.tmdb_id }}</span></template>
                </span>
                <small v-if="r.mode" class="field-help">整理方式：{{ r.mode }}</small>
              </div>
            </td>
            <td>
              <div class="rec-meta">
                <StatusBadge :status="r.status || 'unknown'" />
                <small class="field-help num">{{ formatDateTime(r.updated_at) }}</small>
                <small v-if="r.error" class="field-help" style="color: var(--status-danger)">{{ r.error }}</small>
              </div>
            </td>
            <td @click.stop>
              <div class="page-actions">
                <button type="button" class="btn btn-ghost btn-sm" title="查看链路详情" @click="inspected = r">
                  <Eye :size="13" /> 详情
                </button>
                <button
                  v-if="['unrecognized', 'waiting_match', 'needs_confirmation', 'failed', 'skipped'].includes(r.status || '')"
                  type="button"
                  class="btn btn-primary btn-sm"
                  :disabled="!canWrite"
                  @click="openManualSingle(r)"
                >
                  <WandSparkles :size="13" /> 手动识别
                </button>
                <button
                  v-else
                  type="button"
                  class="btn btn-sm"
                  :disabled="!canWrite"
                  @click="openCorrection(r)"
                >
                  <Search :size="13" /> 纠错
                </button>
                <button
                  v-if="r.remote_id"
                  type="button"
                  class="btn btn-sm"
                  title="一键生成 115 分享链接"
                  :disabled="!canWrite"
                  @click="openRecordShare([r])"
                >
                  <Share2 :size="13" /> 分享
                </button>
                <button v-if="hasOutput(r)" type="button" class="btn btn-sm" title="重新刮削 NFO 和图片，不重新整理"
                  :disabled="!canWrite || Boolean(opBusy)" @click="openRescrape([r])">
                  <Sparkles :size="13" /> 重新刮削
                </button>
                <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="retrySingle(r)">
                  <RefreshCw :size="13" /> 重整
                </button>
                <button type="button" class="btn btn-danger btn-sm" aria-label="删除预览" :disabled="!canWrite || !r.remote_id" @click="openDeletePreview([r])">
                  <Trash2 :size="13" />
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
      <div v-if="!records.length && !loading" class="empty-state">
        <strong>当前筛选条件下没有整理记录</strong>
        <span>你可以点击上方“增量整理待整理”扫描新增待整理文件。</span>
      </div>
    </div>

    <!-- Pagination -->
    <div v-if="total > 0" class="pagination">
      <span class="num">共 {{ total }} 条 · 第 {{ page }} / {{ totalPages }} 页</span>
      <div class="pagination-controls">
        <label style="display: inline-flex; align-items: center; gap: 6px">
          每页
          <select :value="pageSize" class="select" style="width: 74px; min-height: 30px; padding: 2px 6px" @change="onPageSizeChange">
            <option :value="25">25</option>
            <option :value="50">50</option>
            <option :value="100">100</option>
          </select>
        </label>
        <button type="button" class="btn btn-sm" :disabled="page <= 1" @click="goPage(page - 1)">上一页</button>
        <button type="button" class="btn btn-sm" :disabled="page >= totalPages" @click="goPage(page + 1)">下一页</button>
      </div>
    </div>

    <!-- Right Inspector Drawer -->
    <div v-if="inspected" class="drawer-backdrop" @click.self="inspected = null">
      <aside class="drawer-panel" role="dialog" aria-modal="true" aria-label="媒体整理详情">
        <div class="modal-header">
          <div style="min-width: 0">
            <span class="page-kicker">ORGANIZATION CHAIN</span>
            <h2 class="card-title" style="overflow-wrap: anywhere">{{ inspected.name }}</h2>
          </div>
          <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭详情抽屉" @click="inspected = null">
            <X :size="16" />
          </button>
        </div>

        <div class="modal-body">
          <div class="page-actions">
            <StatusBadge :status="inspected.status" />
            <span v-if="inspected.kind" class="chip accent">{{ inspected.kind === 'tv' ? '电视剧' : '电影' }}</span>
            <span v-if="inspected.tmdb_id" class="chip mono">TMDB #{{ inspected.tmdb_id }}</span>
            <span v-if="inspected.mode" class="chip">方式：{{ inspected.mode }}</span>
            <span v-for="q in qualityChips(inspected.quality)" :key="q" class="chip">{{ q }}</span>
          </div>

          <div v-if="inspected.error" class="callout danger">{{ inspected.error }}</div>

          <div class="chain-steps">
            <div class="chain-step">
              <span class="field-label">01 本地源文件（待整理 STRM）</span>
              <PathChain :value="inspected.source_path" placeholder="尚未生成源路径" copyable />
            </div>
            <div style="display: flex; justify-content: center; color: var(--accent)"><ArrowRight :size="15" style="transform: rotate(90deg)" /></div>
            <div class="chain-step">
              <span class="field-label">02 成品输出路径（Jellyfin 扫描）</span>
              <PathChain :value="inspected.output_path" placeholder="尚未生成成品路径" copyable />
            </div>
          </div>

          <dl class="detail-kv">
            <div><dt>记录 ID</dt><dd class="mono">{{ inspected.id }}</dd></div>
            <div><dt>任务 ID</dt><dd class="mono">{{ inspected.task_id || '-' }}</dd></div>
            <div><dt>115 Remote ID</dt><dd class="mono">{{ inspected.remote_id || '-' }}</dd></div>
            <div><dt>播放 File ID</dt><dd class="mono">{{ inspected.file_id || '-' }}</dd></div>
            <div><dt>版本组</dt><dd class="mono">{{ inspected.version_group || '-' }}</dd></div>
            <div><dt>更新时间</dt><dd class="num">{{ formatDateTime(inspected.updated_at) }}</dd></div>
          </dl>
        </div>

        <div class="modal-footer">
          <button v-if="hasOutput(inspected)" type="button" class="btn btn-sm" :disabled="!canWrite || Boolean(opBusy)"
            @click="openRescrape([inspected])">
            <Sparkles :size="13" /> 重新刮削
          </button>
          <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="openManualSingle(inspected)">
            <WandSparkles :size="13" /> 单文件精细整理
          </button>
          <button type="button" class="btn btn-sm" :disabled="!canWrite" @click="openCorrection(inspected)">
            <Search :size="13" /> 作品/季纠错
          </button>
          <button
            v-if="inspected.remote_id"
            type="button"
            class="btn btn-primary btn-sm"
            :disabled="!canWrite"
            @click="openRecordShare([inspected])"
          >
            <Share2 :size="13" /> 生成 115 分享
          </button>
          <button
            v-if="inspected.remote_id"
            type="button"
            class="btn btn-sm"
            :disabled="!canWrite"
            title="若该关联此前被标记删除，可恢复为有效关联"
            @click="restoreSingle(inspected)"
          >
            <RotateCcw :size="13" /> 恢复关联
          </button>
          <button type="button" class="btn btn-danger btn-sm" :disabled="!canWrite || !inspected.remote_id" @click="openDeletePreview([inspected])">
            <Trash2 :size="13" /> 删除预览
          </button>
        </div>
      </aside>
    </div>

    <MatchCorrectionModal :target="matchTarget" @close="matchTarget = null" @done="onMatchDone" />
    <RescrapeModal v-if="rescrape" :selection="rescrape" @close="rescrape = null" @done="selectedIds = []" />
    <DeletePreviewModal :open="deleteOpen" :items="deleteItems" @close="deleteOpen = false" @deleted="selectedIds = []; inspected = null; loadRecords()" />
    <ShareLinkModal :target="shareTarget" @close="shareTarget = null" />
  </div>
</template>

<style scoped>
.batch-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  border-color: var(--accent-border);
  background: var(--accent-soft);
  flex-wrap: wrap;
}

.rec-title {
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
  max-width: 460px;
}

.rec-title strong {
  overflow-wrap: anywhere;
  color: var(--text-primary);
}

.chip-row {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.rec-path-preview {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rec-meta {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.chain-steps {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.chain-step {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
}

.detail-kv {
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.detail-kv > div {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  padding-bottom: 8px;
  border-bottom: 1px solid var(--border-subtle);
  font-size: 13px;
}

.detail-kv dt {
  color: var(--text-muted);
  flex-shrink: 0;
}

.detail-kv dd {
  margin: 0;
  text-align: right;
  overflow-wrap: anywhere;
}

/* Keep per-record actions within reach on touch screens. */
@media (max-width: 768px) {
  .record-table, .record-table thead, .record-table tbody { display: block; }
  .record-table tr {
    display: grid;
    grid-template-columns: 36px minmax(0, 1fr) minmax(0, 1fr);
    align-items: start;
  }
  .record-table th:nth-child(n+3) { display: none; }
  .record-table th:nth-child(2), .record-table td:nth-child(2) { grid-column: 2 / -1; }
  .record-table tbody tr { padding: 12px 12px 12px 0; gap: 10px 0; }
  .record-table tbody tr + tr { border-top: 1px solid var(--border-subtle); }
  .record-table td { min-width: 0; border: 0; padding: 0; overflow-wrap: anywhere; }
  .record-table td:first-child { text-align: center; }
  .record-table td:nth-child(3) { grid-column: 2; }
  .record-table td:last-child { grid-column: 1 / -1; padding-left: 12px; }
  .record-table .page-actions { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .record-table .btn { min-width: 0; padding: 0 4px; min-height: 34px; }
}
</style>

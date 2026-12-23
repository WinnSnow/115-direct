<script setup lang="ts">
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  Check,
  ChevronDown,
  ChevronRight,
  ChevronUp,
  Copy,
  Download,
  ExternalLink,
  FileVideo,
  FolderOpen,
  MoreHorizontal,
  RefreshCw,
  Send,
  Share2,
  ShieldCheck,
} from 'lucide-vue-next'
import { computed, ref } from 'vue'
import type { RSSInspectResult, RSSSearchItem, RSSShareCheckStatus, WeComAppInfo } from '../api/types'
import { formatBytes, formatDateTime } from '../utils/format'

const props = withDefaults(
  defineProps<{
    item: RSSSearchItem
    selected: boolean
    effectiveMatched: boolean
    effectiveReason?: string
    yearMismatch: boolean
    detectedYear: number
    isPrivatePT: boolean
    isEd2k: boolean
    isAltRow?: boolean
    foldCount?: number
    foldExpanded?: boolean
    shareStatus?: RSSShareCheckStatus
    inspectData?: RSSInspectResult | null
    inspectLoading?: boolean
    inspectError?: string
    expectedSeasonEpisodes?: number
    canWrite: boolean
    qbReady: boolean
    cmsReady: boolean
    wecomApps: WeComAppInfo[]
    submitting: boolean
    copied: boolean
    menuOpen: boolean
    canSendToQB: boolean
  }>(),
  {
    effectiveReason: '',
    isAltRow: false,
    foldCount: 0,
    foldExpanded: false,
    shareStatus: undefined,
    inspectData: null,
    inspectLoading: false,
    inspectError: '',
    expectedSeasonEpisodes: 0,
  },
)

const emit = defineEmits<{
  (e: 'toggle-select'): void
  (e: 'toggle-fold'): void
  (e: 'primary-action'): void
  (e: 'copy-link'): void
  (e: 'toggle-menu'): void
  (e: 'submit-qb'): void
  (e: 'submit-cms'): void
  (e: 'submit-wecom'): void
  (e: 'verify-share'): void
  (e: 'inspect-files'): void
  (e: 'filter-indexer', indexer: string): void
}>()

const filesOpen = ref(false)
const showAllFiles = ref(false)

const INDEXER_LABELS: Record<string, string> = {
  audiences: '观众',
  pttime: 'PTTime',
  mteam: '馒头',
  'm-team': '馒头',
  hdsky: 'HDSky',
  chdbits: '彩虹岛',
  ourbits: '我堡',
  pterclub: '猫站',
  springsunday: '春天',
  ssd: '春天',
  frds: '朋友',
  hdhome: '家园',
  lemonhd: '柠檬',
  btschool: '学校',
  hares: '白兔',
  piggo: '猪猪',
  ubits: 'UBits',
  audiences_me: '观众',
}

const displayIndexer = computed(() => {
  const raw = (props.item.indexer || '').trim()
  if (!raw) return ''
  const mapped = INDEXER_LABELS[raw.toLowerCase()]
  return mapped || raw
})

const sourceSummary = computed(() => {
  const names = props.item.source_names?.length ? props.item.source_names : props.item.sources || []
  if (displayIndexer.value) {
    // Filter out generic Jackett wrapper label if sub-indexer is already shown as a dedicated badge
    const rest = names.filter(n => !/jackett/i.test(n))
    return rest.join(' / ')
  }
  return names.join(' / ')
})

const promoInfo = computed<{ label: string; cls: string } | null>(() => {
  const dl = props.item.download_volume_factor
  const ul = props.item.upload_volume_factor ?? 1
  if (dl === undefined || dl === null) return null
  if (dl === 0 && ul >= 2) return { label: '2X Free', cls: 'promo-free' }
  if (dl === 0) return { label: 'Free', cls: 'promo-free' }
  if (dl > 0 && dl <= 0.3) return { label: '30%', cls: 'promo-half' }
  if (dl > 0 && dl <= 0.5) return { label: '50%', cls: 'promo-half' }
  if (dl === 1 && ul >= 2) return { label: '2X上传', cls: 'promo-up' }
  return null
})

const qualityBadgeText = computed(() => {
  const res =
    (props.shareStatus?.alive && props.shareStatus.detected_resolution) ||
    props.inspectData?.detected_resolution ||
    props.item.parsed.quality?.resolution ||
    0
  if (res >= 2160) return '4K'
  if (res >= 1080) return '1080P'
  if (res >= 720) return '720P'
  if (res > 0) return `${res}P`
  return '未知'
})

const qualityTone = computed(() => {
  if (qualityBadgeText.value === '4K') return 'q-4k'
  if (qualityBadgeText.value === '1080P') return 'q-1080'
  return 'q-720'
})

const hdrText = computed(() => {
  const hdr = (props.item.parsed.quality?.hdr || '').toUpperCase()
  if (!hdr) return ''
  if (hdr.includes('DV') || hdr.includes('DOLBY')) return 'DV'
  if (hdr.includes('HDR10+')) return 'HDR10+'
  if (hdr.includes('HDR')) return 'HDR'
  return hdr
})

// Episode badge: upgrades automatically once inspected or when subtitle provides exact episode count!
const episodeBadge = computed<{ text: string; cls: string; title?: string } | null>(() => {
  const ins = props.inspectData
  if (ins && (ins.episode_summary || ins.episode_count)) {
    const cnt = ins.episode_count || 0
    const exp = props.expectedSeasonEpisodes || 0
    if (exp > 0 && cnt > 0) {
      if (cnt >= exp) {
        return {
          text: `✓ ${ins.episode_summary || `全${cnt}集`}`,
          cls: 'ep-verified-ok',
          title: `已实测包内视频：共 ${cnt} 集，当季全集齐全`,
        }
      }
      return {
        text: `实测 ${ins.episode_summary || `${cnt}集`} (${cnt}/${exp}集)`,
        cls: 'ep-verified-partial',
        title: `已实测包内仅含 ${cnt} 集（TMDB 当季共 ${exp} 集，尚未完结或非全集）`,
      }
    }
    return {
      text: `✓ ${ins.episode_summary || `${cnt}集`}`,
      cls: 'ep-verified-ok',
      title: `已实测包内共 ${cnt} 集视频文件`,
    }
  }

  const p = props.item.parsed
  if (p.is_season_pack) {
    const s = p.season || p.raw_season
    const sEnd = p.season_end || s
    const cntSuffix = p.episode_count && p.episode_count > 0 ? `·${p.episode_count}集` : ''
    if (s && sEnd && sEnd > s) {
      return { text: `S${String(s).padStart(2, '0')}-S${String(sEnd).padStart(2, '0')} 全季${cntSuffix}`, cls: 'pack' }
    }
    if (s) {
      return { text: `S${String(s).padStart(2, '0')} 全季${cntSuffix}`, cls: 'pack' }
    }
    return { text: `全季合集${cntSuffix}`, cls: 'pack' }
  }
  if (p.episode_label) return { text: p.episode_label, cls: '' }
  if (p.is_batch) return { text: '多集合集', cls: 'pack' }
  return null
})

// Original post URL (strictly avoids masked download proxy URLs)
const postURL = computed(() => {
  if (props.item.detail_url && /^https?:\/\//i.test(props.item.detail_url)) {
    return props.item.detail_url
  }
  const lnk = (props.item.link || '').trim()
  if (!lnk || !/^https?:\/\//i.test(lnk)) return ''
  if (/\/dl\/|\.torrent\b|download\.php|\*{4,}/i.test(lnk)) return ''
  return lnk
})

const canInspect = computed(() => {
  if (props.item.can_inspect_files !== undefined) return props.item.can_inspect_files
  if (props.item.kind === 'share115' && props.item.share_url) return true
  if (props.item.deferred_torrent || props.isPrivatePT || props.item.indexer) return true
  return false
})

const hasSeeders = computed(() => typeof props.item.seeders === 'number' && props.item.seeders >= 0)

const leechersCount = computed<number | null>(() => {
  if (typeof props.item.leechers === 'number' && props.item.leechers >= 0) {
    return props.item.leechers
  }
  if (typeof props.item.peers === 'number' && typeof props.item.seeders === 'number') {
    return Math.max(0, props.item.peers - props.item.seeders)
  }
  return null
})

const seederTone = computed(() => {
  const n = props.item.seeders ?? -1
  if (n <= 0) return 'sd-dead'
  if (n >= 20) return 'sd-hot'
  if (n >= 5) return 'sd-ok'
  return 'sd-low'
})

const effectiveSize = computed(() => props.inspectData?.total_size_bytes || props.item.size_bytes || 0)

const displayedFiles = computed(() => {
  const all = props.inspectData?.files || []
  if (showAllFiles.value) return all
  const vids = all.filter(f => f.is_video)
  return vids.length > 0 ? vids : all
})

const completenessVerdict = computed<{ text: string; cls: string } | null>(() => {
  const ins = props.inspectData
  if (!ins) return null
  const cnt = ins.episode_count || 0
  const exp = props.expectedSeasonEpisodes || 0
  if (cnt <= 0) return null
  if (exp > 0) {
    if (cnt >= exp) {
      return { text: `全季齐全（实测 ${cnt} / ${exp} 集）`, cls: 'verdict-ok' }
    }
    return { text: `非完整全季 · 实测含 ${cnt} 集（TMDB 共 ${exp} 集，缺 ${exp - cnt} 集）`, cls: 'verdict-warn' }
  }
  return { text: `实测共识别 ${cnt} 集正片视频`, cls: 'verdict-ok' }
})

function onToggleFiles() {
  filesOpen.value = !filesOpen.value
  if (filesOpen.value && !props.inspectData && !props.inspectLoading) {
    emit('inspect-files')
  }
}
</script>

<template>
  <div class="mrr-wrap" :class="{ 'is-alt': isAltRow }">
    <div
      class="mrr-row"
      :class="{
        selected,
        mismatch: yearMismatch,
        filtered: !effectiveMatched,
        'files-expanded': filesOpen,
      }"
    >
      <!-- Zone 1: Fixed Left Channel & Spec Anchor -->
      <div class="mrr-col-anchor">
        <input type="checkbox" :checked="selected" @change="emit('toggle-select')" />
        <span
          class="mrr-ch-pill"
          :class="item.kind === 'share115' ? 'ch-115' : isPrivatePT ? 'ch-pt' : isEd2k ? 'ch-ed2k' : 'ch-mag'"
        >
          {{ item.kind === 'share115' ? '115秒存' : isPrivatePT ? 'PT种子' : isEd2k ? '电驴' : '磁力' }}
        </span>
        <span class="mrr-q-pill" :class="qualityTone">
          {{ qualityBadgeText }}
          <em v-if="hdrText">{{ hdrText }}</em>
        </span>
      </div>

      <!-- Zone 2: Title + Chinese Subtitle + Non-Disruptive Inline Triggers -->
      <div class="mrr-col-main">
        <div class="mrr-title-line">
          <span
            v-if="episodeBadge"
            class="mrr-ep-badge mono"
            :class="episodeBadge.cls"
            :title="episodeBadge.title"
          >
            {{ episodeBadge.text }}
          </span>
          <span class="mrr-title" :title="item.title">{{ item.title }}</span>
          <span v-if="promoInfo" class="mrr-promo-pill" :class="promoInfo.cls">{{ promoInfo.label }}</span>
          <span v-if="yearMismatch" class="mrr-year-warn">年份不符 · {{ detectedYear }}</span>
        </div>

        <!-- Optional Chinese Subtitle / Feed Description Line -->
        <div v-if="item.subtitle" class="mrr-subtitle" :title="item.subtitle">
          {{ item.subtitle }}
        </div>

        <div class="mrr-meta-line">
          <button
            v-if="foldCount > 1"
            type="button"
            class="mrr-alt-toggle"
            @click.stop="emit('toggle-fold')"
          >
            <ChevronDown v-if="foldExpanded" :size="11" />
            <ChevronRight v-else :size="11" />
            <span>共 {{ foldCount }} 个同集源</span>
          </button>

          <button
            v-if="displayIndexer"
            type="button"
            class="mrr-idx-pill"
            :title="`点击仅筛选 ${displayIndexer} 站点结果`"
            @click.stop="emit('filter-indexer', item.indexer || displayIndexer)"
          >
            {{ displayIndexer }}
          </button>

          <span v-if="item.parsed.group" class="mrr-grp-tag">{{ item.parsed.group }}</span>
          <span v-if="sourceSummary" class="mrr-meta-txt">{{ sourceSummary }}</span>
          <span v-if="item.pub_date" class="mrr-meta-txt">{{ formatDateTime(item.pub_date) }}</span>

          <!-- Inline Non-Disruptive File List Trigger -->
          <button
            v-if="canInspect"
            type="button"
            class="mrr-inline-btn"
            :class="{ active: filesOpen }"
            @click.stop="onToggleFiles"
          >
            <FolderOpen :size="11" />
            <span>{{ filesOpen ? '收起文件' : inspectData ? `文件 (${inspectData.video_files || inspectData.total_files})` : '看文件' }}</span>
            <ChevronUp v-if="filesOpen" :size="10" />
            <ChevronDown v-else :size="10" />
          </button>

          <!-- Direct PT / Source Post Link (New Tab) -->
          <a
            v-if="postURL"
            :href="postURL"
            target="_blank"
            rel="noopener noreferrer"
            class="mrr-post-link"
            title="在新标签页打开原帖详情页（不中断当前选源）"
            @click.stop
          >
            <span>{{ displayIndexer || isPrivatePT ? '原帖' : '原链' }}</span>
            <ExternalLink :size="10" />
          </a>

          <span v-if="!effectiveMatched && effectiveReason" class="mrr-filter-note">
            {{ effectiveReason }}
          </span>
        </div>
      </div>

      <!-- Zone 3: Right-Aligned Tabular Metrics Column (Size + Seeders/Share Status) -->
      <div class="mrr-col-metrics mono">
        <div class="mrr-metric-size">
          {{ effectiveSize > 0 ? formatBytes(effectiveSize) : '—' }}
        </div>
        <div class="mrr-metric-sub">
          <template v-if="item.kind === 'share115'">
            <span v-if="shareStatus" :class="shareStatus.alive ? 'st-ok' : 'st-dead'">
              {{ shareStatus.alive ? '✓ 有效' : '✕ 失效' }}
            </span>
            <span v-else-if="item.share_code" class="st-muted">码:{{ item.share_code }}</span>
            <span v-else class="st-muted">115直享</span>
          </template>
          <template v-else-if="hasSeeders">
            <span class="mrr-seeders" :class="seederTone" :title="`当前做种人数：${item.seeders}`">
              <ArrowUp :size="10" />{{ item.seeders }}
            </span>
            <span v-if="leechersCount !== null" class="mrr-leechers" :title="`当前下载人数：${leechersCount}`">
              <ArrowDown :size="10" />{{ leechersCount }}
            </span>
          </template>
          <span v-else class="st-muted">{{ isPrivatePT ? 'PT源' : 'P2P源' }}</span>
        </div>
      </div>

      <!-- Zone 4: Status & Smart Primary CTA -->
      <div class="mrr-col-actions" @click.stop>
        <span v-if="item.library_status === 'in_library'" class="mrr-lib-tag ok">库内已有</span>
        <span v-else-if="item.library_status === 'upgrade'" class="mrr-lib-tag up">可升级</span>
        <span v-else-if="item.library_status === 'seen_hash'" class="mrr-lib-tag seen">
          {{ item.library_note || '已处理' }}
        </span>

        <button
          type="button"
          class="btn btn-sm mrr-act-btn"
          :class="{ 'btn-primary': !isAltRow }"
          :disabled="!canWrite || submitting"
          @click="emit('primary-action')"
        >
          {{ item.kind === 'share115' ? '秒转存' : isPrivatePT && qbReady ? 'qB 下载' : '离线' }}
        </button>

        <button type="button" class="btn btn-ghost btn-sm btn-icon" title="复制链接" @click="emit('copy-link')">
          <Check v-if="copied" :size="13" />
          <Copy v-else :size="13" />
        </button>

        <div class="mrr-more-wrap">
          <button
            type="button"
            class="btn btn-ghost btn-sm btn-icon"
            aria-label="更多操作"
            @click.stop="emit('toggle-menu')"
          >
            <MoreHorizontal :size="14" />
          </button>
          <div v-if="menuOpen" class="mrr-row-menu">
            <button v-if="canSendToQB" type="button" @click="emit('submit-qb')">
              <Download :size="13" /> 交给 qBittorrent 下载
            </button>
            <button v-if="cmsReady" type="button" @click="emit('submit-cms')">
              <Share2 :size="13" /> 推送至 CMS 转存
            </button>
            <button v-if="wecomApps.length" type="button" @click="emit('submit-wecom')">
              <Send :size="13" /> 推送到企业微信
            </button>
            <button v-if="item.kind === 'share115'" type="button" @click="emit('verify-share')">
              <ShieldCheck :size="13" /> 检测此 115 链接有效性
            </button>
            <a
              v-if="postURL"
              :href="postURL"
              target="_blank"
              rel="noopener noreferrer"
              class="mrr-menu-link"
              @click="emit('toggle-menu')"
            >
              <ExternalLink :size="13" /> 新标签打开原帖详情
            </a>
          </div>
        </div>
      </div>
    </div>

    <!-- Non-Disruptive Inline File List Accordion Panel -->
    <div v-if="filesOpen" class="mrr-files-drawer">
      <div v-if="inspectLoading" class="mrr-files-status">
        <RefreshCw :size="13" class="spin" />
        <span>正在读取种子/分享文件头（仅几 KB 元数据，不消耗下载流量）…</span>
      </div>

      <div v-else-if="inspectError" class="mrr-files-status warn">
        <AlertTriangle :size="13" />
        <span>{{ inspectError }}</span>
        <button type="button" class="mrr-retry-btn" @click="emit('inspect-files')">重试</button>
      </div>

      <template v-else-if="inspectData">
        <div class="mrr-files-head">
          <div class="mrr-files-summary">
            <FileVideo :size="13" style="color: var(--accent)" />
            <strong v-if="inspectData.episode_summary" class="mono">{{ inspectData.episode_summary }}</strong>
            <span v-if="completenessVerdict" class="mrr-verdict-pill" :class="completenessVerdict.cls">
              {{ completenessVerdict.text }}
            </span>
            <span v-else class="mrr-files-cnt">
              视频 {{ inspectData.video_files }} 个 / 共 {{ inspectData.total_files }} 个文件
            </span>
          </div>

          <div class="mrr-files-ctrl">
            <button
              v-if="inspectData.total_files > inspectData.video_files && inspectData.video_files > 0"
              type="button"
              class="mrr-toggle-all"
              @click="showAllFiles = !showAllFiles"
            >
              {{ showAllFiles ? `仅看视频 (${inspectData.video_files})` : `显示附件/字幕 (${inspectData.total_files})` }}
            </button>
            <button type="button" class="mrr-toggle-all" @click="filesOpen = false">收起 ▴</button>
          </div>
        </div>

        <div v-if="displayedFiles.length > 0" class="mrr-files-list">
          <div v-for="(f, idx) in displayedFiles" :key="idx" class="mrr-file-item" :class="{ muted: !f.is_video }">
            <span v-if="f.episode" class="mrr-file-ep mono">
              E{{ String(f.episode).padStart(2, '0') }}<template v-if="f.episode_end && f.episode_end > f.episode">-{{ String(f.episode_end).padStart(2, '0') }}</template>
            </span>
            <span class="mrr-file-name" :title="f.path || f.name">{{ f.name || f.path }}</span>
            <span v-if="f.size_bytes" class="mrr-file-sz mono">{{ formatBytes(f.size_bytes) }}</span>
          </div>
          <div v-if="inspectData.truncated" class="mrr-files-more">仅展示前 {{ displayedFiles.length }} 个文件…</div>
        </div>
        <div v-else class="mrr-files-status">未读取到文件明细（{{ inspectData.reason || '目录为空' }}）</div>
      </template>
    </div>
  </div>
</template>

<style scoped>
.mrr-wrap {
  display: flex;
  flex-direction: column;
}

.mrr-row {
  display: grid;
  grid-template-columns: 158px minmax(0, 1fr) 98px auto;
  align-items: center;
  gap: 10px;
  padding: 8px 11px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  transition: border-color 0.14s ease, background 0.14s ease;
}

.mrr-wrap.is-alt .mrr-row {
  padding: 6px 10px;
  background: var(--bg-elevated);
}

.mrr-row:hover {
  border-color: var(--border-strong, rgba(59, 130, 246, 0.38));
  background: var(--bg-elevated);
}

.mrr-row.selected {
  border-color: var(--accent);
  background: rgba(59, 130, 246, 0.06);
}

.mrr-row.files-expanded {
  border-bottom-left-radius: 0;
  border-bottom-right-radius: 0;
  border-color: var(--accent);
}

.mrr-row.mismatch {
  border-color: rgba(245, 158, 11, 0.35);
  background: rgba(245, 158, 11, 0.04);
}

.mrr-row.filtered {
  opacity: 0.62;
}

.mrr-col-anchor {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.mrr-ch-pill {
  padding: 2px 6px;
  border-radius: 5px;
  font-size: 11px;
  font-weight: 700;
  white-space: nowrap;
}

.mrr-ch-pill.ch-115 {
  background: rgba(16, 185, 129, 0.15);
  color: #10b981;
}

.mrr-ch-pill.ch-pt {
  background: rgba(99, 102, 241, 0.16);
  color: #6366f1;
}

.mrr-ch-pill.ch-mag {
  background: rgba(139, 92, 246, 0.15);
  color: #8b5cf6;
}

.mrr-ch-pill.ch-ed2k {
  background: rgba(14, 165, 233, 0.15);
  color: #0ea5e9;
}

.mrr-q-pill {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 2px 6px;
  border-radius: 5px;
  font-size: 11px;
  font-weight: 700;
  white-space: nowrap;
}

.mrr-q-pill em {
  font-style: normal;
  font-size: 10px;
}

.mrr-q-pill.q-4k {
  background: rgba(245, 158, 11, 0.18);
  color: #d97706;
}

.mrr-q-pill.q-1080 {
  background: rgba(59, 130, 246, 0.15);
  color: #2563eb;
}

.mrr-q-pill.q-720 {
  background: rgba(148, 163, 184, 0.16);
  color: var(--text-secondary);
}

/* Zone 2 */
.mrr-col-main {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2.5px;
}

.mrr-title-line {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.mrr-ep-badge {
  padding: 1px 6px;
  border-radius: 5px;
  background: rgba(59, 130, 246, 0.14);
  color: var(--accent);
  font-size: 11px;
  font-weight: 700;
  flex-shrink: 0;
}

.mrr-ep-badge.pack {
  background: rgba(16, 185, 129, 0.15);
  color: #059669;
}

.mrr-ep-badge.ep-verified-ok {
  background: rgba(16, 185, 129, 0.22);
  color: #059669;
  border: 1px solid rgba(16, 185, 129, 0.36);
}

.mrr-ep-badge.ep-verified-partial {
  background: rgba(245, 158, 11, 0.2);
  color: #d97706;
  border: 1px solid rgba(245, 158, 11, 0.36);
}

.mrr-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mrr-promo-pill {
  padding: 1px 6px;
  border-radius: 4px;
  font-size: 10.5px;
  font-weight: 800;
  flex-shrink: 0;
}

.mrr-promo-pill.promo-free {
  background: rgba(16, 185, 129, 0.2);
  color: #10b981;
}

.mrr-promo-pill.promo-half {
  background: rgba(245, 158, 11, 0.2);
  color: #d97706;
}

.mrr-promo-pill.promo-up {
  background: rgba(59, 130, 246, 0.18);
  color: var(--accent);
}

.mrr-year-warn {
  padding: 1px 6px;
  border-radius: 999px;
  background: rgba(245, 158, 11, 0.2);
  color: #d97706;
  font-size: 10.5px;
  font-weight: 700;
  flex-shrink: 0;
}

.mrr-subtitle {
  font-size: 11.5px;
  color: var(--text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mrr-meta-line {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 11px;
  color: var(--text-muted);
}

.mrr-alt-toggle {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 1px 7px;
  border-radius: 999px;
  border: 1px solid rgba(59, 130, 246, 0.35);
  background: rgba(59, 130, 246, 0.1);
  color: var(--accent);
  font-size: 11px;
  font-weight: 700;
  cursor: pointer;
}

.mrr-idx-pill {
  padding: 1px 6px;
  border-radius: 4px;
  border: 1px solid rgba(99, 102, 241, 0.32);
  background: rgba(99, 102, 241, 0.1);
  color: #6366f1;
  font-size: 10.5px;
  font-weight: 700;
  cursor: pointer;
}

.mrr-idx-pill:hover {
  background: #6366f1;
  color: #fff;
}

.mrr-grp-tag {
  padding: 0 5px;
  border-radius: 4px;
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
  color: var(--text-secondary);
  font-size: 10.5px;
  font-weight: 600;
}

.mrr-inline-btn {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 1px 7px;
  border-radius: 5px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 11px;
  font-weight: 600;
  cursor: pointer;
}

.mrr-inline-btn:hover,
.mrr-inline-btn.active {
  border-color: var(--accent);
  color: var(--accent);
  background: var(--accent-soft);
}

.mrr-post-link {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 1px 6px;
  border-radius: 5px;
  color: var(--accent);
  font-weight: 600;
  text-decoration: none;
}

.mrr-post-link:hover {
  background: var(--accent-soft);
}

.mrr-filter-note {
  color: #d97706;
}

/* Zone 3: Tabular Metrics */
.mrr-col-metrics {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  justify-content: center;
  gap: 2px;
  text-align: right;
  white-space: nowrap;
}

.mrr-metric-size {
  font-size: 12px;
  font-weight: 700;
  color: var(--text-primary);
}

.mrr-metric-sub {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
}

.mrr-seeders {
  display: inline-flex;
  align-items: center;
  gap: 1px;
  font-weight: 700;
}

.mrr-seeders.sd-hot {
  color: #10b981;
}

.mrr-seeders.sd-ok {
  color: #3b82f6;
}

.mrr-seeders.sd-low {
  color: #f59e0b;
}

.mrr-seeders.sd-dead {
  color: #ef4444;
}

.mrr-leechers {
  display: inline-flex;
  align-items: center;
  gap: 1px;
  color: var(--text-muted);
}

.st-ok {
  color: #10b981;
  font-weight: 700;
}

.st-dead {
  color: #ef4444;
  font-weight: 700;
}

.st-muted {
  color: var(--text-muted);
}

/* Zone 4: Actions */
.mrr-col-actions {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-shrink: 0;
}

.mrr-lib-tag {
  padding: 2px 7px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 700;
  white-space: nowrap;
}

.mrr-lib-tag.ok {
  background: rgba(16, 185, 129, 0.15);
  color: #10b981;
}

.mrr-lib-tag.up {
  background: rgba(59, 130, 246, 0.15);
  color: var(--accent);
}

.mrr-lib-tag.seen {
  background: rgba(148, 163, 184, 0.16);
  color: var(--text-muted);
}

.mrr-act-btn {
  min-width: 64px;
}

.mrr-more-wrap {
  position: relative;
}

.mrr-row-menu {
  position: absolute;
  right: 0;
  top: calc(100% + 4px);
  z-index: 35;
  min-width: 184px;
  padding: 5px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface-solid, var(--bg-surface));
  box-shadow: 0 12px 28px rgba(0, 0, 0, 0.26);
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.mrr-row-menu button,
.mrr-menu-link {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding: 7px 10px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--text-primary);
  font-size: 12px;
  text-align: left;
  text-decoration: none;
  cursor: pointer;
}

.mrr-row-menu button:hover,
.mrr-menu-link:hover {
  background: var(--bg-elevated);
}

/* Inline Expandable File Inspector Panel */
.mrr-files-drawer {
  padding: 9px 12px;
  border: 1px solid var(--accent);
  border-top: 0;
  border-bottom-left-radius: var(--radius-sm);
  border-bottom-right-radius: var(--radius-sm);
  background: var(--bg-elevated);
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.mrr-files-status {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 12px;
  color: var(--text-secondary);
}

.mrr-files-status.warn {
  color: #d97706;
}

.mrr-retry-btn {
  margin-left: auto;
  border: 0;
  background: transparent;
  color: var(--accent);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.mrr-files-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.mrr-files-summary {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
  font-size: 12px;
}

.mrr-verdict-pill {
  padding: 1px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 700;
}

.mrr-verdict-pill.verdict-ok {
  background: rgba(16, 185, 129, 0.18);
  color: #059669;
}

.mrr-verdict-pill.verdict-warn {
  background: rgba(245, 158, 11, 0.2);
  color: #d97706;
}

.mrr-files-cnt {
  font-size: 11.5px;
  color: var(--text-muted);
}

.mrr-files-ctrl {
  display: flex;
  align-items: center;
  gap: 10px;
}

.mrr-toggle-all {
  border: 0;
  background: transparent;
  color: var(--accent);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
}

.mrr-files-list {
  max-height: 196px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding-right: 4px;
}

.mrr-file-item {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  align-items: center;
  gap: 8px;
  padding: 4px 8px;
  border-radius: 5px;
  background: var(--bg-surface);
  font-size: 11.5px;
}

.mrr-file-item.muted {
  opacity: 0.68;
}

.mrr-file-ep {
  padding: 0 5px;
  border-radius: 4px;
  background: rgba(59, 130, 246, 0.13);
  color: var(--accent);
  font-size: 10.5px;
  font-weight: 700;
}

.mrr-file-name {
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mrr-file-sz {
  color: var(--text-secondary);
  font-size: 11px;
}

.mrr-files-more {
  font-size: 11px;
  color: var(--text-muted);
  text-align: center;
  padding-top: 2px;
}

@media (max-width: 780px) {
  .mrr-row {
    grid-template-columns: 1fr;
    gap: 6px;
  }
  .mrr-col-metrics {
    flex-direction: row;
    justify-content: flex-start;
    gap: 10px;
  }
  .mrr-col-actions {
    justify-content: flex-end;
  }
}
</style>

<script setup lang="ts">
import {
  AlertTriangle,
  CheckCircle2,
  Copy,
  FileWarning,
  RefreshCw,
  Stethoscope,
  Tv,
  Wrench,
} from 'lucide-vue-next'
import { onMounted, ref } from 'vue'
import { healthApi } from '../../api/endpoints'
import type { LibraryHealthReport } from '../../api/types'
import StatusBadge from '../../components/StatusBadge.vue'
import { navigateTo } from '../../router'
import { canWrite, pushToast, reportError } from '../../stores/app'
import { formatDateTime, qualityChips } from '../../utils/format'

const report = ref<LibraryHealthReport | null>(null)
const loading = ref(false)
const repairing = ref(false)
const activeSub = ref<'missing' | 'dead' | 'duplicates'>('missing')

async function runAudit() {
  loading.value = true
  try {
    report.value = await healthApi.audit()
    if (report.value.dead_count > 0 && report.value.missing_episode_groups === 0) {
      activeSub.value = 'dead'
    } else if (report.value.duplicate_groups > 0 && report.value.missing_episode_groups === 0 && report.value.dead_count === 0) {
      activeSub.value = 'duplicates'
    }
  } catch (err) {
    reportError(err, '执行媒体库健康体检失败')
  } finally {
    loading.value = false
  }
}

async function repairSTRMs() {
  repairing.value = true
  try {
    const res = await healthApi.repairSTRMs()
    pushToast(`STRM 一致性修复完成：新建 ${res.created ?? 0}，修正 ${res.moved ?? 0}，跳过 ${res.skipped ?? 0}`, 'ok')
    await runAudit()
  } catch (err) {
    reportError(err, '修复缺失 STRM 失败')
  } finally {
    repairing.value = false
  }
}

function formatEpisodeNum(ep: number): string {
  return `E${String(ep).padStart(2, '0')}`
}

onMounted(() => {
  void runAudit()
})
</script>

<template>
  <div class="health-stack">
    <!-- Header Action Card -->
    <section class="card card-compact">
      <div class="toolbar">
        <div>
          <strong style="display: inline-flex; align-items: center; gap: 7px">
            <Stethoscope :size="16" style="color: var(--accent)" /> 媒体库健康体检中心
          </strong>
          <p class="field-help" style="margin: 3px 0 0">
            本地 + 台账毫秒级扫描（零 115 API 消耗、零风控风险），一键排查连载剧缺集、死链/损坏 STRM 与重复版本。
            <template v-if="report?.checked_at"> · 上次扫描 {{ formatDateTime(report.checked_at) }}</template>
          </p>
        </div>
        <div class="page-actions">
          <button
            v-if="report && report.dead_count > 0"
            type="button"
            class="btn btn-sm"
            :disabled="!canWrite || repairing"
            @click="repairSTRMs"
          >
            <Wrench :size="13" /> {{ repairing ? '修复中…' : '一键重建缺失 STRM' }}
          </button>
          <button type="button" class="btn btn-primary btn-sm" :disabled="loading" @click="runAudit">
            <RefreshCw :size="13" :class="{ spin: loading }" /> {{ loading ? '体检扫描中…' : '重新全面体检' }}
          </button>
        </div>
      </div>
    </section>

    <!-- 4 KPI Summary Strip -->
    <section v-if="report" class="kpi-grid">
      <article class="card card-compact kpi-tile">
        <span>媒体库规模</span>
        <strong class="num">{{ report.total_media }}</strong>
        <small>{{ report.total_shows }} 部剧集 · {{ report.total_links }} 条关联</small>
      </article>
      <article class="card card-compact kpi-tile" :class="{ warn: report.missing_episode_groups > 0 }" @click="activeSub = 'missing'">
        <span>缺集剧季</span>
        <strong class="num">{{ report.missing_episode_groups }}</strong>
        <small>{{ report.missing_episode_groups ? '存在跳集断档，点击核查' : '全部剧季集数连续完整' }}</small>
      </article>
      <article class="card card-compact kpi-tile" :class="{ danger: report.dead_count > 0 }" @click="activeSub = 'dead'">
        <span>死链 / 损坏 STRM</span>
        <strong class="num">{{ report.dead_count }}</strong>
        <small>{{ report.dead_count ? '本地缺失、失联或签名异常' : '全部 STRM 文件完整有效' }}</small>
      </article>
      <article class="card card-compact kpi-tile" :class="{ warn: report.duplicate_groups > 0 }" @click="activeSub = 'duplicates'">
        <span>重复版本组</span>
        <strong class="num">{{ report.duplicate_groups }}</strong>
        <small>{{ report.duplicate_groups ? '同片存在多文件版本' : '无重复多版本冗余' }}</small>
      </article>
    </section>

    <!-- Sub-Tab Switcher -->
    <div v-if="report" class="pill-row">
      <button type="button" class="pill" :class="{ active: activeSub === 'missing' }" @click="activeSub = 'missing'">
        <Tv :size="13" /> 缺集检测 ({{ report.missing_episode_groups }})
      </button>
      <button type="button" class="pill" :class="{ active: activeSub === 'dead' }" @click="activeSub = 'dead'">
        <FileWarning :size="13" /> 死链与异常 STRM ({{ report.dead_count }})
      </button>
      <button type="button" class="pill" :class="{ active: activeSub === 'duplicates' }" @click="activeSub = 'duplicates'">
        <Copy :size="13" /> 重复版本 ({{ report.duplicate_groups }})
      </button>
    </div>

    <!-- Panel 1: Missing Episodes -->
    <section v-if="report && activeSub === 'missing'" class="card card-compact">
      <div v-if="report.missing_episodes.length" class="audit-list">
        <article v-for="g in report.missing_episodes" :key="`${g.tmdb_id}-${g.season}`" class="audit-row">
          <div class="audit-main">
            <div class="audit-title">
              <strong>{{ g.title }}</strong>
              <span class="chip accent">第 {{ g.season }} 季</span>
              <span class="chip num">已入库 {{ g.have_count }} / 最高至 E{{ String(g.max_episode).padStart(2, '0') }}</span>
              <span class="chip mono">TMDB #{{ g.tmdb_id }}</span>
            </div>
            <div class="missing-chips">
              <span class="field-help">缺失集数：</span>
              <span v-for="ep in g.missing.slice(0, 20)" :key="ep" class="miss-chip mono">{{ formatEpisodeNum(ep) }}</span>
              <span v-if="g.missing.length > 20" class="field-help">…共缺 {{ g.missing.length }} 集</span>
            </div>
          </div>
          <div class="page-actions">
            <button type="button" class="btn btn-sm" @click="navigateTo('ingest', 'subscriptions')">追更补齐</button>
            <button type="button" class="btn btn-sm" @click="navigateTo('library', 'records')">查看记录</button>
          </div>
        </article>
      </div>
      <div v-else class="empty-state">
        <CheckCircle2 :size="24" style="color: var(--status-ok)" />
        <strong>太棒了！当前所有剧集均无缺集断档</strong>
      </div>
    </section>

    <!-- Panel 2: Dead / Broken STRMs -->
    <section v-if="report && activeSub === 'dead'" class="card card-compact">
      <div v-if="report.dead_entries.length" class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>媒体文件</th>
              <th>异常原因</th>
              <th>本地 STRM 路径</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in report.dead_entries" :key="item.media_id + item.remote_id">
              <td>
                <strong>{{ item.name }}</strong>
                <div class="field-help mono">{{ item.media_id }}</div>
              </td>
              <td>
                <StatusBadge
                  :status="item.reason === 'cloud_missing' ? 'warn' : 'failed'"
                  :label="item.reason_text"
                />
              </td>
              <td class="mono" style="font-size: 12px; overflow-wrap: anywhere">{{ item.output_path || item.strm_path || '-' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else class="empty-state">
        <CheckCircle2 :size="24" style="color: var(--status-ok)" />
        <strong>全部 STRM 文件与签名校验通过，零死链</strong>
      </div>
    </section>

    <!-- Panel 3: Duplicate Versions -->
    <section v-if="report && activeSub === 'duplicates'" class="card card-compact">
      <div v-if="report.duplicates.length" class="audit-list">
        <article v-for="g in report.duplicates" :key="g.key" class="audit-row dup-col">
          <div class="toolbar" style="width: 100%">
            <div class="audit-title">
              <AlertTriangle :size="15" style="color: var(--status-warn)" />
              <strong>{{ g.title }}</strong>
              <span v-if="g.season" class="chip accent">S{{ String(g.season).padStart(2, '0') }}E{{ String(g.episode || 0).padStart(2, '0') }}</span>
              <span class="chip">{{ g.items.length }} 个重复版本</span>
            </div>
            <button type="button" class="btn btn-sm" @click="navigateTo('library', 'records')">前往整理记录清理 →</button>
          </div>
          <div class="dup-items">
            <div v-for="it in g.items" :key="it.remote_id" class="dup-item-row">
              <span class="mono" style="flex: 1; overflow-wrap: anywhere">{{ it.output_path }}</span>
              <span v-for="q in qualityChips(it.quality).slice(0, 3)" :key="q" class="chip">{{ q }}</span>
            </div>
          </div>
        </article>
      </div>
      <div v-else class="empty-state">
        <CheckCircle2 :size="24" style="color: var(--status-ok)" />
        <strong>媒体库干净整洁，未发现重复多版本</strong>
      </div>
    </section>
  </div>
</template>

<style scoped>
.health-stack {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.kpi-tile {
  display: flex;
  flex-direction: column;
  gap: 4px;
  cursor: pointer;
}

.kpi-tile span {
  font-size: 12px;
  color: var(--text-muted);
}

.kpi-tile strong {
  font-size: 26px;
  line-height: 1.1;
}

.kpi-tile small {
  font-size: 11.5px;
  color: var(--text-secondary);
}

.kpi-tile.warn strong {
  color: var(--status-warn);
}

.kpi-tile.danger strong {
  color: var(--status-danger);
}

.audit-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.audit-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  padding: 12px 14px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.audit-row.dup-col {
  flex-direction: column;
  align-items: stretch;
  gap: 10px;
}

.audit-main {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
  flex: 1;
}

.audit-title {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.missing-chips {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 5px;
}

.miss-chip {
  padding: 2px 7px;
  border-radius: 6px;
  background: rgba(239, 68, 68, 0.12);
  color: var(--status-danger);
  font-size: 11.5px;
  font-weight: 600;
}

.dup-items {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.dup-item-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  padding: 7px 10px;
  border-radius: 8px;
  background: var(--bg-inset);
  font-size: 12px;
}

@media (max-width: 960px) {
  .kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .audit-row {
    flex-direction: column;
    align-items: flex-start;
  }
}
</style>

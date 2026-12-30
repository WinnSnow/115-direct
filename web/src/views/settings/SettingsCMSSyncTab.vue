<script setup lang="ts">
import { History, RefreshCw, Save, SlidersHorizontal } from 'lucide-vue-next'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { rssApi } from '../../api/endpoints'
import type { CMSSyncTask, RSSExternalSourcesConfig } from '../../api/types'
import CMSPushFields from '../../components/CMSPushFields.vue'
import CMSLegacyRepair from '../../components/CMSLegacyRepair.vue'
import StatusBadge from '../../components/StatusBadge.vue'
import { useCMSForm } from '../../composables/useCMSForm'
import { navigateTo, route } from '../../router'
import { canWrite, isAdmin, pushToast, reportError } from '../../stores/app'
import { formatDateTime, type BadgeTone } from '../../utils/format'

const cms = useCMSForm()
const saved = ref<RSSExternalSourcesConfig>()
const loading = ref(false)
const saving = ref(false)
const history = computed(() => route.query.panel === 'history')
const writable = computed(() => isAdmin.value && canWrite.value && Boolean(saved.value) && !saving.value && !loading.value)
const autoEnabled = computed(() => saved.value?.cms_enabled && saved.value.cms_auto_sync_enabled)
const currentStatus = computed(() => {
  const c = saved.value
  if (!c) return loading.value ? '正在读取' : '状态未知'
  if (!c.cms_enabled) return 'CMS 推送已关闭'
  if (!autoEnabled.value) return '手动任务自动同步已关闭'
  const wecom = c.cms_mode === 'wecom_forward' || (!c.cms_mode && c.cms_forward_url)
  const ready = wecom ? c.cms_forward_url && c.cms_wecom_corp_id && c.cms_wecom_token && c.cms_wecom_aes_key : c.cms_url && c.cms_token
  if (!ready || !c.cms_jellyfin_url || !c.cms_jellyfin_api_key) return '已开启 · 连接配置不完整'
  return '手动任务自动同步已开启'
})

function apply(c: RSSExternalSourcesConfig) {
  saved.value = c
  cms.apply(c)
}

async function load() {
  loading.value = true
  try {
    apply(await rssApi.getConfig())
  } catch (err) {
    reportError(err, '读取 CMS 同步配置失败')
  } finally {
    loading.value = false
  }
}

async function save() {
  if (!writable.value) return
  saving.value = true
  try {
    apply(await rssApi.saveCMSSync(cms.payload()))
    pushToast('已保存 CMS 同步设置', 'ok')
  } catch (err) {
    reportError(err, '保存 CMS 同步设置失败')
  } finally {
    saving.value = false
  }
}

const labels: Record<string, [string, BadgeTone]> = {
  collecting: ['等待整批入库', 'neutral'], queued: ['待核对', 'neutral'],
  snapshot: ['等待分享快照', 'info'], retrying: ['等待重试', 'warn'],
  sending: ['发送中', 'info'], submitted: ['已发送', 'info'],
  verifying: ['核验中', 'info'], transferred: ['CMS 已转存', 'info'],
  indexed: ['Jellyfin 已入库', 'ok'], skipped: ['已跳过', 'neutral'],
  failed: ['失败', 'danger'], unconfirmed: ['结果待确认', 'warn'], stopped: ['已停止', 'neutral'],
}
const sources: Record<string, string> = { qb: 'qB 下载', qb_repair: '历史 qB 补发', rss: '离线下载', local: '本地上传', web: '分享转存', wecom: '分享转存' }
const rows = ref<CMSSyncTask[]>([])
const offset = ref(0)
const total = ref(0)
const refreshing = ref(false)
const failedLoad = ref(false)
const busy = ref('')

async function refresh(at = offset.value, silent = false) {
  if (refreshing.value) return
  refreshing.value = true
  try {
    const data = await rssApi.cmsSyncTasks(at)
    rows.value = data.items || []
    total.value = data.total
    offset.value = data.offset
    failedLoad.value = false
  } catch (err) {
    failedLoad.value = true
    if (!silent) reportError(err, '读取同步记录失败')
  } finally {
    refreshing.value = false
  }
}

async function retry(row: CMSSyncTask, resend = false) {
  if (!writable.value || busy.value) return
  const verifyOnly = row.status === 'unconfirmed' && !resend
  if (!verifyOnly && !window.confirm(`确认重新核对「${row.title}」？\n若目标 Jellyfin 仍有缺失，将向原 CMS 再次发送 115 分享链接。已转存但未入库的文件可能重复。`)) return
  busy.value = row.id
  try {
    await rssApi.retryCMSSync(row.id, resend)
    pushToast(verifyOnly ? '已安排重新核验，不重复发送' : '已安排重试，将先核对目标媒体库', 'ok')
    await refresh(0)
  } catch (err) {
    reportError(err, '处理同步任务失败')
  } finally {
    busy.value = ''
  }
}

let timer: number | undefined
watch(history, active => {
  window.clearInterval(timer)
  if (active) {
    void refresh(0)
    timer = window.setInterval(() => {
      if (!document.hidden && !busy.value && !offset.value) void refresh(0, true)
    }, 10000)
  }
}, { immediate: true })
onMounted(load)
onUnmounted(() => window.clearInterval(timer))
</script>

<template>
  <section class="card cms-sync">
    <header class="card-header">
      <div>
        <div class="title">
          <h2 class="card-title">CMS 自动同步</h2>
          <StatusBadge :label="currentStatus" :tone="currentStatus.includes('不完整') ? 'warn' : autoEnabled ? 'ok' : 'neutral'" />
        </div>
        <p class="card-desc">发送 115 分享链接，由对方 CMS 账号转存。这里与「追更 → 外部源 → CMS 推送」共用配置。</p>
      </div>
      <div class="sub-seg-bar" role="group" aria-label="CMS 同步分组">
        <button type="button" class="sub-seg-btn" :class="{ active: !history }" :aria-pressed="!history" @click="navigateTo('settings', 'cms-sync')">
          <SlidersHorizontal :size="13" /> 同步设置
        </button>
        <button type="button" class="sub-seg-btn" :class="{ active: history }" :aria-pressed="history" @click="navigateTo('settings', 'cms-sync', { panel: 'history' })">
          <History :size="13" /> 同步记录
        </button>
      </div>
    </header>

    <template v-if="!history">
      <div v-if="!saved" class="field-help">
        {{ loading ? '正在读取设置…' : '读取失败，未修改设置。' }}
        <button v-if="!loading" type="button" class="btn btn-sm" @click="load">重新读取</button>
      </div>
      <template v-else>
        <CMSPushFields :cms="cms" :disabled="!writable" />
        <div class="actions">
          <span class="field-help">顶部状态以已保存的设置为准。测试连接不会发送分享。</span>
          <button type="button" class="btn btn-primary" :disabled="!writable" @click="save">
            <Save :size="14" /> {{ saving ? '保存中…' : '保存 CMS 同步设置' }}
          </button>
        </div>
      </template>
    </template>

    <template v-else>
      <div class="history-head">
        <p class="field-help">记录升级后的自动同步与手动补发。已发送不代表已转存，只有目标 Jellyfin 实际收录才显示已入库。</p>
        <button type="button" class="btn btn-sm" :disabled="refreshing" @click="refresh()">
          <RefreshCw :size="13" :class="{ spin: refreshing }" /> 刷新
        </button>
      </div>
      <CMSLegacyRepair :disabled="!writable || !autoEnabled" @queued="refresh(0)" />
      <p v-if="failedLoad" class="field-help" role="alert">刷新失败，记录可能不是最新的。</p>
      <p v-else-if="!rows.length" class="empty">{{ refreshing ? '正在读取…' : '暂无同步记录。新任务整理入库后，可在这里查看进度和重试。' }}</p>
      <article v-for="row in rows" :key="row.id" class="task">
        <div class="task-main">
          <div class="title">
            <strong>{{ row.title }}</strong>
            <StatusBadge :label="labels[row.status]?.[0] || row.status" :tone="labels[row.status]?.[1] || 'neutral'" />
          </div>
          <p>{{ row.message }}</p>
          <div class="task-meta">
            <span>{{ sources[row.source] || row.source }}</span>
            <span v-if="row.file_count">{{ row.file_count }} 个文件</span>
            <span>更新于 {{ formatDateTime(row.updated_at) }}</span>
            <span v-if="row.next_at">下次检查 {{ formatDateTime(row.next_at) }}</span>
          </div>
        </div>
        <div v-if="row.status === 'failed' || row.status === 'unconfirmed'" class="page-actions">
          <button type="button" class="btn btn-sm" :disabled="!writable || !!busy" @click="retry(row)">
            {{ row.status === 'failed' ? '重试' : '仅重新核验' }}
          </button>
          <button v-if="row.status === 'unconfirmed'" type="button" class="btn btn-sm" :disabled="!writable || !!busy" @click="retry(row, true)">核对后补发</button>
        </div>
      </article>
      <div v-if="total > 20" class="actions">
        <span class="field-help">{{ offset + 1 }}–{{ offset + rows.length }} / {{ total }}</span>
        <button type="button" class="btn btn-sm" :disabled="refreshing || offset === 0" @click="refresh(offset - 20)">上一页</button>
        <button type="button" class="btn btn-sm" :disabled="refreshing || offset + rows.length >= total" @click="refresh(offset + 20)">下一页</button>
      </div>
    </template>
  </section>
</template>

<style scoped>
.cms-sync { min-width: 0; }
.title, .actions, .task, .task-meta, .history-head { display: flex; align-items: center; flex-wrap: wrap; gap: 8px 12px; }
.actions { justify-content: flex-end; margin-top: 16px; }
.actions .field-help { margin-right: auto; }
.history-head, .task { justify-content: space-between; }
.task { border-top: 1px solid var(--border-subtle); padding: 14px 0; }
.task-main { min-width: 0; flex: 1 1 320px; overflow-wrap: anywhere; font-size: 13px; }
.task p { color: var(--text-secondary); font-size: 12.5px; margin: 6px 0; }
.task-meta, .empty { font-size: 12px; color: var(--text-muted); }
.empty { text-align: center; padding: 28px 12px; }
</style>

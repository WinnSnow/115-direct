<script setup lang="ts">
import { Check, Copy, Link2, Plus, RefreshCw, Rss, Search, Sparkles, Trash2, Webhook, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { settingsApi, subscriptionsApi } from '../../api/endpoints'
import type { ShareSubscription } from '../../api/types'
import StatusBadge from '../../components/StatusBadge.vue'
import { canWrite, isAdmin, pushToast, reportError } from '../../stores/app'
import { subscriptionsTabMode } from '../../stores/rssSearchState'
import { copyToClipboard, formatDateTime, generateHexToken } from '../../utils/format'
import RssSubscriptionsPanel from './RssSubscriptionsPanel.vue'

const mode = subscriptionsTabMode
const rssPanelRef = ref<{ openExtDrawer: (tab?: 'rss' | 'pansou' | 'cms' | 'webhook') => void } | null>(null)

const items = ref<ShareSubscription[]>([])
const shareFilterQuery = ref('')
const showAddShareModal = ref(false)
const loading = ref(false)
const submitting = ref(false)
const checkingAll = ref(false)
const busyId = ref('')

const filteredShareItems = computed(() => {
  const q = shareFilterQuery.value.trim().toLowerCase()
  if (!q) return items.value
  return items.value.filter(sub =>
    (sub.name || '').toLowerCase().includes(q) ||
    (sub.share_url || '').toLowerCase().includes(q) ||
    (sub.last_message || '').toLowerCase().includes(q),
  )
})

const form = reactive({
  name: '',
  share_url: '',
  share_code: '',
  tmdb_kind: '',
  tmdb_id: '',
  interval_minutes: 360,
  check_now: true,
})

const intervalPresets = [
  { label: '每 1 小时', value: 60 },
  { label: '每 3 小时', value: 180 },
  { label: '每 6 小时', value: 360 },
  { label: '每 12 小时', value: 720 },
  { label: '每 24 小时', value: 1440 },
]

// External Webhook Ingest Settings (admin)
const webhook = reactive({
  enabled: false,
  token: '',
})
const webhookSaved = ref(false)
const webhookSaving = ref(false)

const webhookURL = computed(() => `${window.location.origin}/api/v1/ingest/webhook`)

function subBadge(status: string): { status: string; label: string } {
  switch (status) {
    case 'updated':
      return { status: 'completed', label: '发现更新' }
    case 'up_to_date':
      return { status: 'info', label: '已是最新' }
    case 'error':
      return { status: 'failed', label: '检查异常' }
    default:
      return { status: 'neutral', label: '待首次检查' }
  }
}

async function loadAll() {
  loading.value = true
  try {
    const res = await subscriptionsApi.list()
    items.value = res.items || []
    if (isAdmin.value) {
      try {
        const wh = await settingsApi.getIngestWebhook()
        webhook.enabled = Boolean(wh.enabled)
        webhookSaved.value = Boolean(wh.token)
        webhook.token = ''
      } catch {
        // optional
      }
    }
  } catch (err) {
    reportError(err, '读取追更订阅列表失败')
  } finally {
    loading.value = false
  }
}

async function createSub() {
  if (!form.share_url.trim()) {
    pushToast('请粘贴 115 分享链接或完整分享口令', 'warn')
    return
  }
  submitting.value = true
  try {
    const res = await subscriptionsApi.create({
      name: form.name.trim(),
      share_url: form.share_url.trim(),
      share_code: form.share_code.trim(),
      tmdb_kind: form.tmdb_kind || undefined,
      tmdb_id: form.tmdb_id ? Number(form.tmdb_id) : undefined,
      interval_minutes: form.interval_minutes,
      enabled: true,
      check_now: form.check_now,
    })
    pushToast(`已添加追更订阅：${res.item.name || res.item.share_url}`, 'ok')
    form.name = ''
    form.share_url = ''
    form.share_code = ''
    form.tmdb_kind = ''
    form.tmdb_id = ''
    showAddShareModal.value = false
    mode.value = 'share'
    await loadAll()
  } catch (err) {
    reportError(err, '添加追更订阅失败')
  } finally {
    submitting.value = false
  }
}

async function toggleEnabled(sub: ShareSubscription) {
  busyId.value = sub.id
  try {
    const res = await subscriptionsApi.update(sub.id, { enabled: !sub.enabled })
    Object.assign(sub, res.item)
    pushToast(sub.enabled ? '已恢复定时追更' : '已暂停该追更订阅', 'ok')
  } catch (err) {
    reportError(err, '切换订阅状态失败')
  } finally {
    busyId.value = ''
  }
}

async function updateInterval(sub: ShareSubscription, minutes: number) {
  busyId.value = sub.id
  try {
    const res = await subscriptionsApi.update(sub.id, { interval_minutes: minutes })
    Object.assign(sub, res.item)
    pushToast('已更新检查频率', 'ok')
  } catch (err) {
    reportError(err, '更新检查频率失败')
  } finally {
    busyId.value = ''
  }
}

async function checkOne(sub: ShareSubscription) {
  busyId.value = sub.id
  try {
    const res = await subscriptionsApi.check(sub.id)
    if (res.item) Object.assign(sub, res.item)
    if (res.error) {
      pushToast(`检查失败：${res.error}`, 'danger')
    } else if (res.job && !res.job.duplicate) {
      pushToast(`发现新集并已加入转存队列：${sub.name || sub.share_url}`, 'ok')
    } else {
      pushToast(`${sub.name || '该分享'} 暂无新增视频`, 'info')
    }
  } catch (err) {
    reportError(err, '检查追更失败')
  } finally {
    busyId.value = ''
  }
}

async function checkAllNow() {
  checkingAll.value = true
  try {
    const res = await subscriptionsApi.checkAll()
    pushToast(`全部巡检完成：已查 ${res.checked} 项，发现更新 ${res.updated} 项，失败 ${res.failed} 项`, res.failed > 0 ? 'warn' : 'ok')
    await loadAll()
  } catch (err) {
    reportError(err, '批量检查追更失败')
  } finally {
    checkingAll.value = false
  }
}

async function removeSub(sub: ShareSubscription) {
  if (!window.confirm(`确认删除追更订阅「${sub.name || sub.share_url}」？已入库影片不受影响。`)) return
  busyId.value = sub.id
  try {
    await subscriptionsApi.delete(sub.id)
    items.value = items.value.filter(i => i.id !== sub.id)
    pushToast('已删除追更订阅', 'ok')
  } catch (err) {
    reportError(err, '删除订阅失败')
  } finally {
    busyId.value = ''
  }
}

function generateWebhookToken() {
  webhook.token = generateHexToken(40)
  pushToast('已生成 40 位随机 Webhook Token，请保存生效', 'info')
}

async function saveWebhook() {
  webhookSaving.value = true
  try {
    await settingsApi.put('ingest_webhook', {
      enabled: webhook.enabled,
      token: webhook.token.trim() || (webhookSaved.value ? '********' : ''),
    })
    pushToast('外部源 Webhook 投递配置已保存', 'ok')
    webhookSaved.value = Boolean(webhook.token.trim() || webhookSaved.value)
  } catch (err) {
    reportError(err, '保存 Webhook 配置失败')
  } finally {
    webhookSaving.value = false
  }
}

async function copyExample() {
  const tok = webhook.token.trim() || '<你的WebhookToken>'
  const snippet = `curl -X POST "${webhookURL.value}" -H "Content-Type: application/json" -H "X-Webhook-Token: ${tok}" -d '{"url":"https://115.com/s/xxxx?password=abcd","name":"示例剧集","subscribe":true}'`
  const ok = await copyToClipboard(snippet)
  pushToast(ok ? '已复制 Webhook 调用示例' : '复制失败', ok ? 'ok' : 'warn')
}

function openAddShareModal() {
  showAddShareModal.value = true
}

function openWebhookDrawer() {
  rssPanelRef.value?.openExtDrawer('webhook')
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && showAddShareModal.value) {
    showAddShareModal.value = false
  }
}

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
  void loadAll()
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <div class="sub-stack">
    <RssSubscriptionsPanel
      ref="rssPanelRef"
      :top-mode="mode"
      :share-count="items.length"
      :share-checking-all="checkingAll"
      @update:top-mode="mode = $event"
      @open-add-share="openAddShareModal"
      @check-all-shares="checkAllNow"
    >
      <template #share>
        <section class="card card-compact share-card">
          <div class="share-toolbar">
            <div class="share-title-group">
              <Link2 :size="16" style="color: var(--accent)" />
              <strong>115 固定分享追更</strong>
              <span class="chip num">共 {{ filteredShareItems.length }} 项</span>
            </div>
            <div class="share-toolbar-right">
              <div class="share-search">
                <Search :size="13" class="share-search-icon" />
                <input v-model="shareFilterQuery" class="input share-search-input" placeholder="筛选名称或链接…" />
              </div>
              <button type="button" class="btn btn-sm" @click="openWebhookDrawer">
                <Webhook :size="13" /> Webhook
              </button>
              <button type="button" class="btn btn-sm" :disabled="!canWrite || checkingAll || !items.length" @click="checkAllNow">
                <RefreshCw :size="13" :class="{ spin: checkingAll }" />
                {{ checkingAll ? '巡检中…' : '巡检全部' }}
              </button>
              <button type="button" class="btn btn-primary btn-sm" :disabled="!canWrite" @click="openAddShareModal">
                <Plus :size="13" /> 添加分享
              </button>
              <button type="button" class="btn btn-sm btn-icon" title="刷新列表" :disabled="loading" @click="loadAll">
                <RefreshCw :size="14" :class="{ spin: loading }" />
              </button>
            </div>
          </div>

          <div v-if="filteredShareItems.length" class="sub-list">
            <article v-for="sub in filteredShareItems" :key="sub.id" class="sub-row" :class="{ paused: !sub.enabled }">
              <div class="sub-main">
                <div class="sub-title-line">
                  <strong>{{ sub.name || '未命名分享订阅' }}</strong>
                  <StatusBadge :status="subBadge(sub.last_status).status" :label="subBadge(sub.last_status).label" />
                  <span v-if="sub.tmdb_id" class="chip mono">{{ sub.tmdb_kind || 'auto' }}:{{ sub.tmdb_id }}</span>
                  <span v-if="sub.last_new_count > 0" class="chip accent">上次新增 {{ sub.last_new_count }} 集</span>
                </div>
                <div class="sub-url mono">{{ sub.share_url }}</div>
                <div class="sub-meta">
                  <span>上次检查：{{ sub.last_checked_at ? formatDateTime(sub.last_checked_at) : '尚未检查' }}</span>
                  <span v-if="sub.last_message">· {{ sub.last_message }}</span>
                </div>
              </div>

              <div class="sub-controls">
                <select
                  class="select"
                  style="width: 112px; height: 32px; font-size: 12px"
                  :value="sub.interval_minutes"
                  :disabled="!canWrite || busyId === sub.id"
                  @change="updateInterval(sub, Number(($event.target as HTMLSelectElement).value))"
                >
                  <option v-for="p in intervalPresets" :key="p.value" :value="p.value">{{ p.label }}</option>
                </select>

                <button
                  type="button"
                  class="switch"
                  :class="{ on: sub.enabled }"
                  role="switch"
                  :aria-checked="sub.enabled"
                  :title="sub.enabled ? '暂停追更' : '启用追更'"
                  :disabled="!canWrite || busyId === sub.id"
                  @click="toggleEnabled(sub)"
                />

                <button
                  type="button"
                  class="btn btn-sm"
                  :disabled="!canWrite || busyId === sub.id"
                  @click="checkOne(sub)"
                >
                  <RefreshCw :size="13" :class="{ spin: busyId === sub.id }" /> 立即检查
                </button>

                <button
                  type="button"
                  class="btn btn-danger btn-sm btn-icon"
                  title="删除订阅"
                  :disabled="!canWrite || busyId === sub.id"
                  @click="removeSub(sub)"
                >
                  <Trash2 :size="13" />
                </button>
              </div>
            </article>
          </div>

          <div v-else-if="!loading" class="empty-state" style="padding: 36px 16px">
            <Rss :size="24" />
            <template v-if="shareFilterQuery.trim()">
              <strong>未找到匹配「{{ shareFilterQuery.trim() }}」的分享订阅</strong>
              <button type="button" class="btn btn-sm" style="margin-top: 8px" @click="shareFilterQuery = ''">
                <X :size="13" /> 清空筛选
              </button>
            </template>
            <template v-else>
              <strong>暂无 115 分享追更订阅</strong>
              <span>适用于连载剧集 / 国漫的长期 115 分享文件夹；系统定时对比文件指纹并仅增量转存新增集数。</span>
              <button type="button" class="btn btn-primary btn-sm" style="margin-top: 8px" :disabled="!canWrite" @click="openAddShareModal">
                <Plus :size="13" /> 添加 115 分享
              </button>
            </template>
          </div>
        </section>
      </template>

      <template #webhook>
        <div class="webhook-drawer-panel">
          <div class="card-header" style="margin-bottom: 10px">
            <div>
              <strong style="font-size: 14px">通用外部源 Webhook 投递入口</strong>
              <p class="card-desc">用于对接自建 TG 频道转发、RSS 脚本或盘搜桥接服务；收到 115 分享链接后自动转存并可选加入追更。</p>
            </div>
            <button type="button" class="btn btn-sm" @click="copyExample">
              <Copy :size="13" /> 复制示例
            </button>
          </div>

          <div class="switch-row" style="margin-bottom: 12px">
            <div class="switch-copy">
              <strong>启用外部 Webhook 投递接口</strong>
              <small class="mono">POST {{ webhookURL }}</small>
            </div>
            <button
              type="button"
              class="switch"
              :class="{ on: webhook.enabled }"
              role="switch"
              :aria-checked="webhook.enabled"
              :disabled="!isAdmin"
              @click="webhook.enabled = !webhook.enabled"
            />
          </div>

          <div class="field">
            <span class="field-label">
              Webhook 鉴权 Token（请求头 <code class="mono">X-Webhook-Token</code>）
              <span v-if="webhookSaved" class="chip accent" style="margin-left: 6px">已保存</span>
            </span>
            <div class="input-group">
              <input
                v-model="webhook.token"
                class="input mono"
                :placeholder="webhookSaved ? '留空保持已保存 Token，或点击右侧重新生成' : '至少 16 位随机密钥'"
                :disabled="!isAdmin"
              />
              <button type="button" class="btn btn-sm" :disabled="!isAdmin" @click="generateWebhookToken">
                <Sparkles :size="13" /> 随机生成
              </button>
              <button type="button" class="btn btn-primary btn-sm" :disabled="!isAdmin || webhookSaving" @click="saveWebhook">
                <Check :size="13" /> {{ webhookSaving ? '保存中…' : '保存' }}
              </button>
            </div>
          </div>
        </div>
      </template>
    </RssSubscriptionsPanel>

    <!-- Add 115 Share Subscription Modal -->
    <Teleport to="body">
      <div v-if="showAddShareModal" class="modal-backdrop" @click.self="showAddShareModal = false">
        <div class="modal-panel share-add-modal" role="dialog" aria-modal="true" aria-label="新增 115 分享追更订阅">
          <div class="modal-header">
            <div>
              <h2 class="card-title">新增 115 分享追更订阅</h2>
              <p class="card-desc">监控长期更新的 115 分享文件夹，仅增量转存新增集数并自动刮削、推企微。</p>
            </div>
            <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭" @click="showAddShareModal = false">
              <X :size="16" />
            </button>
          </div>
          <form class="modal-body" @submit.prevent="createSub">
            <div class="form-grid">
              <label class="field full">
                <span class="field-label">115 分享链接或完整分享口令</span>
                <input
                  v-model="form.share_url"
                  class="input"
                  placeholder="例如 https://115.com/s/swxxxx?password=abcd（自动识别访问码）"
                  :disabled="!canWrite"
                />
              </label>
              <label class="field">
                <span class="field-label">订阅名称（选填）</span>
                <input v-model="form.name" class="input" placeholder="留空自动从分享标题读取" :disabled="!canWrite" />
              </label>
              <label class="field">
                <span class="field-label">提取码（链接已含时可留空）</span>
                <input v-model="form.share_code" class="input mono" placeholder="4 位提取码" :disabled="!canWrite" />
              </label>
              <label class="field">
                <span class="field-label">巡检周期</span>
                <select v-model.number="form.interval_minutes" class="select" :disabled="!canWrite">
                  <option v-for="p in intervalPresets" :key="p.value" :value="p.value">{{ p.label }}</option>
                </select>
              </label>
              <label class="field">
                <span class="field-label">指定 TMDB 类型 / ID（可选）</span>
                <div class="input-group">
                  <select v-model="form.tmdb_kind" class="select" style="max-width: 110px" :disabled="!canWrite">
                    <option value="">自动</option>
                    <option value="tv">剧集</option>
                    <option value="movie">电影</option>
                  </select>
                  <input v-model="form.tmdb_id" class="input mono" placeholder="TMDB ID" :disabled="!canWrite" />
                </div>
              </label>
            </div>
            <label class="check-inline" style="margin-top: 12px">
              <input v-model="form.check_now" type="checkbox" :disabled="!canWrite" />
              添加后立即检查并转存当前集数
            </label>
            <div class="modal-footer" style="padding: 14px 0 0; margin-top: 12px; border-top: 1px solid var(--border-subtle)">
              <button type="button" class="btn btn-sm" @click="showAddShareModal = false">取消</button>
              <button type="submit" class="btn btn-primary btn-sm" :disabled="!canWrite || submitting">
                <RefreshCw v-if="submitting" :size="14" class="spin" />
                <Plus v-else :size="14" />
                {{ submitting ? '添加中…' : '加入追更订阅' }}
              </button>
            </div>
          </form>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.sub-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.share-card {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.share-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  padding-bottom: 12px;
  border-bottom: 1px solid var(--border-subtle);
}

.share-title-group {
  display: flex;
  align-items: center;
  gap: 8px;
}

.share-toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.share-search {
  position: relative;
  width: 180px;
}

.share-search-icon {
  position: absolute;
  left: 10px;
  top: 50%;
  transform: translateY(-50%);
  color: var(--text-muted);
  pointer-events: none;
}

.share-search-input {
  min-height: 31px;
  height: 31px;
  padding-left: 30px;
  font-size: 12px;
}

.webhook-drawer-panel {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.share-add-modal {
  width: min(620px, calc(100vw - 24px));
}

.check-inline {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 13px;
  cursor: pointer;
}

.sub-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.sub-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 13px 15px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  transition: opacity 0.15s ease, border-color 0.15s ease;
}

.sub-row.paused {
  opacity: 0.65;
}

.sub-main {
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.sub-title-line {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.sub-title-line strong {
  font-size: 14px;
}

.sub-url {
  font-size: 12px;
  color: var(--text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sub-meta {
  font-size: 12px;
  color: var(--text-secondary);
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.sub-controls {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
}

@media (max-width: 900px) {
  .sub-row {
    flex-direction: column;
    align-items: flex-start;
  }
  .sub-controls {
    width: 100%;
    flex-wrap: wrap;
  }
}
</style>

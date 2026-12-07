<script setup lang="ts">
import { Check, Copy, Link2, Plus, RefreshCw, Rss, Sparkles, Trash2, Webhook } from 'lucide-vue-next'
import { computed, onMounted, reactive, ref } from 'vue'
import { settingsApi, subscriptionsApi } from '../../api/endpoints'
import type { ShareSubscription } from '../../api/types'
import StatusBadge from '../../components/StatusBadge.vue'
import { canWrite, isAdmin, pushToast, reportError } from '../../stores/app'
import { copyToClipboard, formatDateTime, generateHexToken } from '../../utils/format'
import RssSubscriptionsPanel from './RssSubscriptionsPanel.vue'

const mode = ref<'rss' | 'share'>('rss')

const items = ref<ShareSubscription[]>([])
const loading = ref(false)
const submitting = ref(false)
const checkingAll = ref(false)
const busyId = ref('')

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
const showWebhookCard = ref(false)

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

onMounted(() => {
  void loadAll()
})
</script>

<template>
  <div class="sub-stack">
    <!-- Mode Switcher: RSS Magnet Search & Chase vs Fixed 115 Share Chase -->
    <div class="sub-mode-bar" role="tablist">
      <button
        type="button"
        role="tab"
        class="sub-mode-btn"
        :class="{ active: mode === 'rss' }"
        @click="mode = 'rss'"
      >
        <Rss :size="14" />
        <span>聚合搜索与追更</span>
        <span class="chip accent" style="font-size: 11px; padding: 1px 6px">115秒存 + 磁力离线</span>
      </button>
      <button
        type="button"
        role="tab"
        class="sub-mode-btn"
        :class="{ active: mode === 'share' }"
        @click="mode = 'share'"
      >
        <Link2 :size="14" />
        <span>115 固定分享追更</span>
        <span v-if="items.length" class="chip num" style="font-size: 11px; padding: 1px 6px">{{ items.length }}</span>
      </button>
    </div>

    <RssSubscriptionsPanel v-if="mode === 'rss'" />

    <template v-else>
    <!-- Add Subscription Card -->
    <section class="card">
      <div class="card-header">
        <div>
          <span class="page-kicker">SHARE UPDATE SUBSCRIPTIONS</span>
          <h2 class="card-title">新增 115 分享追更订阅</h2>
          <p class="card-desc">适用于连载剧集 / 国漫的长期 115 分享文件夹；系统定时对比文件指纹，仅增量转存新增集数并自动刮削、推企微。</p>
        </div>
        <button type="button" class="btn btn-sm" @click="showWebhookCard = !showWebhookCard">
          <Webhook :size="14" /> {{ showWebhookCard ? '收起外部 Webhook 入口' : '外部源 Webhook 接入' }}
        </button>
      </div>

      <form class="sub-form" @submit.prevent="createSub">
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
            <span class="field-label">订阅名称（选填，留空自动从分享标题读取）</span>
            <input v-model="form.name" class="input" placeholder="例如 沧元图 持续更新" :disabled="!canWrite" />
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
            <span class="field-label">指定 TMDB 类型 / ID（可选，防重名误识别）</span>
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

        <div class="toolbar" style="margin-top: 12px">
          <label class="check-inline">
            <input v-model="form.check_now" type="checkbox" :disabled="!canWrite" />
            添加后立即检查并转存当前集数
          </label>
          <button type="submit" class="btn btn-primary" :disabled="!canWrite || submitting">
            <RefreshCw v-if="submitting" :size="14" class="spin" />
            <Plus v-else :size="14" />
            {{ submitting ? '添加中…' : '加入追更订阅' }}
          </button>
        </div>
      </form>
    </section>

    <!-- Pluggable External Webhook Ingest Card (Optional) -->
    <section v-if="showWebhookCard" class="card">
      <div class="card-header">
        <div>
          <span class="page-kicker">EXTERNAL SOURCE BRIDGE</span>
          <h3 class="card-title">通用外部源 Webhook 投递入口</h3>
          <p class="card-desc">用于对接你自建的 TG 频道转发、RSS 抓取脚本或盘搜桥接服务；收到 115 分享链接后自动转存并可选加入追更。</p>
        </div>
        <button type="button" class="btn btn-sm" @click="copyExample">
          <Copy :size="13" /> 复制 curl 示例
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
    </section>

    <!-- Active Subscriptions Table -->
    <section class="card card-compact">
      <div class="toolbar" style="margin-bottom: 12px">
        <div style="display: flex; align-items: center; gap: 8px">
          <Rss :size="16" style="color: var(--accent)" />
          <strong>追更订阅列表</strong>
          <span class="chip num">共 {{ items.length }} 项</span>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-primary btn-sm" :disabled="!canWrite || checkingAll || !items.length" @click="checkAllNow">
            <RefreshCw :size="13" :class="{ spin: checkingAll }" />
            {{ checkingAll ? '巡检全部中…' : '立即巡检全部启用订阅' }}
          </button>
          <button type="button" class="btn btn-sm btn-icon" title="刷新列表" :disabled="loading" @click="loadAll">
            <RefreshCw :size="14" :class="{ spin: loading }" />
          </button>
        </div>
      </div>

      <div v-if="items.length" class="sub-list">
        <article v-for="sub in items" :key="sub.id" class="sub-row" :class="{ paused: !sub.enabled }">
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

      <div v-else-if="!loading" class="empty-state">
        <Rss :size="24" />
        <strong>暂无 115 分享追更订阅</strong>
        <span>在上方粘贴连载剧集或动漫的 115 分享链接，系统将在后台定时核对新集并自动增量转存。</span>
      </div>
    </section>
    </template>
  </div>
</template>

<style scoped>
.sub-mode-bar {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  align-self: flex-start;
  flex-wrap: wrap;
}

.sub-mode-btn {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 8px 14px;
  border-radius: var(--radius-sm);
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-secondary);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.14s ease;
}

.sub-mode-btn:hover {
  color: var(--text-primary);
}

.sub-mode-btn.active {
  background: var(--bg-surface);
  border-color: var(--border-subtle);
  color: var(--text-primary);
  font-weight: 600;
  box-shadow: var(--shadow-sm, 0 2px 6px rgba(0, 0, 0, 0.06));
}
.sub-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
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

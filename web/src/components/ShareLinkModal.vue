<script setup lang="ts">
import { AlertTriangle, Check, Copy, ExternalLink, RefreshCw, Send, Share2, X } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { filesApi, rssApi, settingsApi } from '../api/endpoints'
import type { CreatedPan115Share, WeComAppInfo } from '../api/types'
import { pushToast, reportError } from '../stores/app'
import { copyToClipboard, formatBytes } from '../utils/format'

export interface ShareLinkTarget {
  mode: 'subscription' | 'files'
  title: string
  subscriptionId?: string
  fileIds?: string[]
}

const props = defineProps<{
  target: ShareLinkTarget | null
}>()

const emit = defineEmits<{
  close: []
}>()

const duration = ref<number>(7)
const receiveCode = ref('')
const creating = ref(false)
const agreeing = ref(false)
const createError = ref('')
const result = ref<CreatedPan115Share | null>(null)
const copiedType = ref<'' | 'url' | 'text'>('')
const wecomApps = ref<WeComAppInfo[]>([])
const selectedWeComId = ref('')
const pushingWeCom = ref(false)
const pushingCMS = ref(false)
const cmsEnabled = ref(false)

const durationOptions = [
  { label: '1 天', value: 1 },
  { label: '3 天', value: 3 },
  { label: '7 天', value: 7 },
  { label: '15 天', value: 15 },
  { label: '永久', value: -1 },
]

const needsAgreement = computed(
  () => createError.value.includes('4100001') || createError.value.includes('同意') || createError.value.includes('分享协议'),
)

const durationLabel = computed(() => {
  const d = result.value?.share_duration
  if (d === -1) return '永久有效'
  if (d && d > 0) return `${d} 天有效`
  return '默认有效期'
})

const shareCaption = computed(() => {
  if (!result.value) return ''
  const title = result.value.share_title || props.target?.title || '115 网盘分享'
  return `《${title}》\n${result.value.share_url}`
})

async function loadPushChannels() {
  try {
    const [wcRes, rssRes] = await Promise.all([
      settingsApi.listWeComApps().catch(() => ({ items: [] })),
      rssApi.getConfig().catch(() => null),
    ])
    wecomApps.value = (wcRes.items || []).filter(a => a.enabled)
    if (wecomApps.value.length && !selectedWeComId.value) {
      selectedWeComId.value = wecomApps.value[0].id
    }
    cmsEnabled.value = Boolean(rssRes?.cms_enabled)
  } catch {
    // non-fatal
  }
}

watch(
  () => props.target,
  next => {
    result.value = null
    createError.value = ''
    copiedType.value = ''
    receiveCode.value = ''
    duration.value = 7
    if (next) {
      void loadPushChannels()
    }
  },
  { immediate: true },
)

async function generateShare() {
  if (!props.target || creating.value) return
  const code = receiveCode.value.trim()
  if (code && !/^[A-Za-z0-9]{4}$/.test(code)) {
    pushToast('自定义提取码须为 4 位英文字母或数字', 'warn')
    return
  }
  creating.value = true
  createError.value = ''
  try {
    let created: CreatedPan115Share
    if (props.target.mode === 'subscription' && props.target.subscriptionId) {
      created = await rssApi.shareSubscription(props.target.subscriptionId, {
        duration: duration.value,
        receive_code: code || undefined,
      })
    } else {
      created = await filesApi.create115Share({
        file_ids: props.target.fileIds || [],
        duration: duration.value,
        receive_code: code || undefined,
        title: props.target.title,
      })
    }
    result.value = created
    const copied = await copyToClipboard(created.share_url)
    pushToast(
      copied ? '已生成 115 分享链接并自动复制到剪贴板' : '已生成 115 分享链接',
      created.warning ? 'warn' : 'ok',
    )
  } catch (err) {
    createError.value = err instanceof Error ? err.message : '生成 115 分享链接失败'
    reportError(err, '生成 115 分享链接失败')
  } finally {
    creating.value = false
  }
}

async function acceptProtocolAndGenerate() {
  if (agreeing.value || creating.value) return
  agreeing.value = true
  try {
    await filesApi.accept115ShareProtocol()
    createError.value = ''
    pushToast('已同意《115生活用户分享服务协议》，正在生成分享链接…', 'ok')
    await generateShare()
  } catch (err) {
    createError.value = err instanceof Error ? err.message : '同意 115 分享协议失败'
    reportError(err, '同意 115 分享协议失败')
  } finally {
    agreeing.value = false
  }
}

async function copyLink(kind: 'url' | 'text') {
  if (!result.value) return
  const text = kind === 'url' ? result.value.share_url : shareCaption.value
  const ok = await copyToClipboard(text)
  if (ok) {
    copiedType.value = kind
    pushToast(kind === 'url' ? '已复制 115 分享链接' : '已复制含标题分享文案', 'ok')
    window.setTimeout(() => {
      if (copiedType.value === kind) copiedType.value = ''
    }, 1800)
  } else {
    pushToast('复制失败，请手动选中复制', 'warn')
  }
}

async function pushToWeCom() {
  if (!result.value || !wecomApps.value.length) return
  const appId = selectedWeComId.value || wecomApps.value[0].id
  const appName = wecomApps.value.find(a => a.id === appId)?.name || '企业微信'
  pushingWeCom.value = true
  try {
    await settingsApi.pushWeComMessage({
      app_id: appId,
      items: [{ title: result.value.share_title || props.target?.title || '115 分享', url: result.value.share_url }],
    })
    pushToast(`已将分享链接推送到「${appName}」`, 'ok')
  } catch (err) {
    reportError(err, `推送到「${appName}」失败`)
  } finally {
    pushingWeCom.value = false
  }
}

async function pushToCMS() {
  if (!result.value) return
  pushingCMS.value = true
  try {
    const res = await rssApi.pushCMS([
      {
        title: result.value.share_title || props.target?.title || '115 分享',
        url: result.value.share_url,
        kind: 'share115',
      },
    ])
    if (res.submitted > 0) {
      pushToast('已将分享链接推送至 Cloud Media Sync', 'ok')
    } else {
      pushToast(res.results?.[0]?.error || '推送 CMS 失败', 'warn')
    }
  } catch (err) {
    reportError(err, '推送至 CMS 失败')
  } finally {
    pushingCMS.value = false
  }
}
</script>

<template>
  <Teleport to="body">
    <div v-if="target" class="modal-backdrop" @click.self="emit('close')">
      <div class="modal-panel share-modal" role="dialog" aria-modal="true" aria-label="生成 115 分享链接">
        <div class="modal-header">
          <div style="display: flex; align-items: center; gap: 8px; min-width: 0">
            <Share2 :size="16" style="color: var(--accent); flex-shrink: 0" />
            <strong class="modal-title-clip">一键生成 115 分享链接</strong>
          </div>
          <button type="button" class="btn btn-ghost btn-sm btn-icon" @click="emit('close')">
            <X :size="15" />
          </button>
        </div>

        <div class="modal-body share-modal-body">
          <div class="share-target-box">
            <span class="field-label">分享对象</span>
            <strong class="share-target-name">{{ target.title }}</strong>
            <span v-if="target.mode === 'files' && target.fileIds?.length" class="muted-hint">
              共 {{ target.fileIds.length }} 项 115 云端资源
            </span>
          </div>

          <div class="share-opt-row">
            <span class="field-label">有效期</span>
            <div class="pill-group">
              <button
                v-for="opt in durationOptions"
                :key="opt.value"
                type="button"
                class="filter-pill"
                :class="{ active: duration === opt.value }"
                :disabled="creating"
                @click="duration = opt.value"
              >
                {{ opt.label }}
              </button>
            </div>
          </div>

          <label class="field">
            <span class="field-label">自定义提取码（可选，4 位字母或数字，留空由 115 自动生成）</span>
            <input
              v-model="receiveCode"
              class="input mono"
              maxlength="4"
              placeholder="留空随机生成，例如 2026"
              :disabled="creating"
              @keyup.enter="generateShare"
            />
          </label>

          <div v-if="createError" class="share-err-card" :class="{ agree: needsAgreement }">
            <div class="share-err-head">
              <AlertTriangle :size="15" style="flex-shrink: 0" />
              <strong>{{ needsAgreement ? '首次分享需先同意《115生活用户分享服务协议》' : '生成 115 分享链接失败' }}</strong>
            </div>
            <p v-if="needsAgreement" class="share-err-text">
              您的 115 账号尚未确认
              <a
                href="https://cdnres.115.com/site/static/plug/public_share/protocol_share.html"
                target="_blank"
                rel="noopener noreferrer"
                class="proto-link"
              >
                《115生活用户分享服务协议》
              </a>
              （无需额外登录网页版，点击下方按钮即可直接完成确认并生成分享链接）。
            </p>
            <p v-else class="share-err-text">{{ createError }}</p>
            <div v-if="needsAgreement" class="share-err-actions">
              <button
                type="button"
                class="btn btn-primary btn-sm"
                :disabled="agreeing || creating"
                @click="acceptProtocolAndGenerate"
              >
                <RefreshCw v-if="agreeing" :size="13" class="spin" />
                <Check v-else :size="13" />
                {{ agreeing ? '提交确认中…' : '我已阅读并同意协议，立即生成分享链接' }}
              </button>
              <a
                href="https://cdnres.115.com/site/static/plug/public_share/protocol_share.html"
                target="_blank"
                rel="noopener noreferrer"
                class="btn btn-sm"
              >
                <ExternalLink :size="13" /> 查看协议全文
              </a>
            </div>
          </div>

          <div v-if="result" class="share-result-card">
            <div class="share-result-meta">
              <span class="chip ok-chip">✓ 分享已生成</span>
              <span class="chip mono">{{ durationLabel }}</span>
              <span v-if="result.receive_code" class="chip accent mono">提取码: {{ result.receive_code }}</span>
              <span v-if="result.file_count" class="chip subtle-chip">
                {{ target.mode === 'subscription' ? `整剧目录 · 共 ${result.file_count} 个视频` : `${result.file_count} 个文件` }}
              </span>
              <span v-if="result.total_size" class="chip subtle-chip mono">{{ formatBytes(result.total_size) }}</span>
            </div>

            <a :href="result.share_url" target="_blank" rel="noopener noreferrer" class="share-url-box mono">
              <ExternalLink :size="13" style="flex-shrink: 0" />
              <span>{{ result.share_url }}</span>
            </a>

            <div v-if="result.warning" class="share-warn-note">{{ result.warning }}</div>

            <div class="share-result-actions">
              <button type="button" class="btn btn-primary btn-sm" @click="copyLink('url')">
                <Check v-if="copiedType === 'url'" :size="13" />
                <Copy v-else :size="13" />
                {{ copiedType === 'url' ? '已复制链接' : '复制链接' }}
              </button>
              <button type="button" class="btn btn-sm" @click="copyLink('text')">
                <Check v-if="copiedType === 'text'" :size="13" />
                <Copy v-else :size="13" />
                {{ copiedType === 'text' ? '已复制文案' : '复制分享文案' }}
              </button>
              <template v-if="wecomApps.length">
                <select v-if="wecomApps.length > 1" v-model="selectedWeComId" class="select mini-select">
                  <option v-for="app in wecomApps" :key="app.id" :value="app.id">{{ app.name }}</option>
                </select>
                <button type="button" class="btn btn-sm" :disabled="pushingWeCom" @click="pushToWeCom">
                  <Send :size="13" /> {{ pushingWeCom ? '推送中…' : '推企微' }}
                </button>
              </template>
              <button v-if="cmsEnabled" type="button" class="btn btn-sm" :disabled="pushingCMS" @click="pushToCMS">
                <Share2 :size="13" /> {{ pushingCMS ? '转存中…' : '推 CMS' }}
              </button>
            </div>
          </div>
        </div>

        <div class="modal-footer">
          <button type="button" class="btn btn-sm" @click="emit('close')">关闭</button>
          <button type="button" class="btn btn-primary btn-sm" :disabled="creating" @click="generateShare">
            <RefreshCw v-if="creating" :size="13" class="spin" />
            <Share2 v-else :size="13" />
            {{ creating ? '生成中…' : result ? '重新生成分享链接' : '立即生成 115 分享链接' }}
          </button>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.share-modal {
  width: min(560px, 94vw);
  background: var(--bg-surface-solid, var(--bg-surface));
  border: 1px solid var(--card-border, var(--border-subtle));
  border-radius: var(--radius-lg);
  box-shadow: 0 24px 64px rgba(8, 15, 30, 0.45);
}

.share-err-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px 14px;
  border-radius: var(--radius-md);
  border: 1px solid rgba(239, 68, 68, 0.35);
  background: rgba(239, 68, 68, 0.08);
  color: var(--text-primary);
}

.share-err-card.agree {
  border-color: rgba(245, 158, 11, 0.42);
  background: rgba(245, 158, 11, 0.1);
}

.share-err-head {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 13px;
  color: var(--status-danger);
}

.share-err-card.agree .share-err-head {
  color: #d97706;
}

.share-err-text {
  margin: 0;
  font-size: 12px;
  line-height: 1.55;
  color: var(--text-secondary);
}

.share-err-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 2px;
}

.proto-link {
  color: var(--accent);
  font-weight: 600;
  text-decoration: underline;
}

.modal-title-clip {
  font-size: 14.5px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.share-modal-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.share-target-box {
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 10px 12px;
  border-radius: var(--radius-md);
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
}

.share-target-name {
  font-size: 13.5px;
  color: var(--text-primary);
  word-break: break-all;
}

.share-opt-row {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.pill-group {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.filter-pill {
  padding: 5px 12px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-surface);
  color: var(--text-secondary);
  font-size: 12px;
  cursor: pointer;
}

.filter-pill.active {
  border-color: var(--accent);
  background: var(--accent-soft, rgba(59, 130, 246, 0.14));
  color: var(--accent);
  font-weight: 600;
}

.share-result-card {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px;
  border-radius: var(--radius-md);
  border: 1px solid rgba(16, 185, 129, 0.35);
  background: rgba(16, 185, 129, 0.06);
}

.share-result-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
}

.share-url-box {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 8px 10px;
  border-radius: var(--radius-sm);
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  color: var(--accent);
  font-size: 12px;
  text-decoration: none;
  word-break: break-all;
}

.share-url-box:hover {
  text-decoration: underline;
}

.share-warn-note {
  font-size: 11.5px;
  color: #d97706;
}

.share-result-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.mini-select {
  height: 28px;
  font-size: 12px;
  padding: 0 8px;
  width: auto;
}

.muted-hint {
  font-size: 11.5px;
  color: var(--text-muted);
}

.ok-chip {
  background: rgba(16, 185, 129, 0.14);
  color: #10b981;
}

.subtle-chip {
  background: var(--bg-elevated);
  color: var(--text-secondary);
}
</style>

<script setup lang="ts">
import {
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Cloud,
  Copy,
  ExternalLink,
  KeyRound,
  QrCode,
  RefreshCw,
  ShieldAlert,
  Trash2,
  Wifi,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { panApi, settingsApi } from '../../api/endpoints'
import type { OpenDeviceCodeResponse, OpenOAuthStatus, PanRateLimitStatus } from '../../api/types'
import StatusBadge from '../../components/StatusBadge.vue'
import { appStore, isAdmin, pushToast, refreshPanAccount, reportError } from '../../stores/app'
import { copyToClipboard, formatDateTime } from '../../utils/format'

const cookieInput = ref('')
const savingCookie = ref(false)
const testingPan = ref(false)

// 115 Rate Limit & Risk-Control Gate
const rateStatus = ref<PanRateLimitStatus | null>(null)
const rateForm = reactive({
  mutation_interval_ms: 1000,
  download_interval_ms: 250,
  cooldown_seconds: 120,
})
const savingRate = ref(false)
const clearingCooldown = ref(false)

async function loadRateLimit() {
  try {
    const res = await panApi.rateLimitStatus()
    rateStatus.value = res
    if (res?.config) {
      rateForm.mutation_interval_ms = res.config.mutation_interval_ms || 1000
      rateForm.download_interval_ms = res.config.download_interval_ms ?? 250
      rateForm.cooldown_seconds = res.config.cooldown_seconds || 120
    }
  } catch {
    // non-fatal
  }
}

async function saveRateLimit() {
  savingRate.value = true
  try {
    await settingsApi.put('pan_ratelimit', {
      mutation_interval_ms: Number(rateForm.mutation_interval_ms) || 1000,
      download_interval_ms: Number(rateForm.download_interval_ms) || 0,
      cooldown_seconds: Number(rateForm.cooldown_seconds) || 120,
    })
    pushToast('115 防风控限速参数已保存并生效', 'ok')
    await loadRateLimit()
  } catch (err) {
    reportError(err, '保存防风控参数失败')
  } finally {
    savingRate.value = false
  }
}

async function clearCooldown() {
  clearingCooldown.value = true
  try {
    rateStatus.value = await panApi.clearCooldown()
    pushToast('已手动解除 115 冷静期', 'ok')
  } catch (err) {
    reportError(err, '解除冷静期失败')
  } finally {
    clearingCooldown.value = false
  }
}

// QR Login
const qrApp = ref<'tv' | 'alipaymini' | 'wechatmini' | 'qandroid' | 'android' | 'ios' | 'web'>('tv')
const qrAppOptions = [
  { value: 'tv', label: '115 电视端（推荐 · 不易与手机互踢）' },
  { value: 'alipaymini', label: '支付宝小程序端（独立槽位）' },
  { value: 'wechatmini', label: '微信小程序端（独立槽位）' },
  { value: 'qandroid', label: '115 安卓管理端（默认兼容）' },
  { value: 'android', label: 'Android 手机端' },
  { value: 'ios', label: 'iOS 手机端' },
  { value: 'web', label: '网页端' },
] as const
const qrSession = reactive({
  id: '',
  pngData: '',
  state: '',
  loading: false,
})
let qrTimer: number | null = null

// Open OAuth (optional advanced upload channel, collapsed by default unless authorized)
const oauthExpanded = ref(false)
const oauth = reactive<OpenOAuthStatus>({
  authorized: false,
  client_id: '',
  expires_at: 0,
})
const oauthLoading = ref(false)
const oauthForm = reactive({
  client_id: '',
  access_token: '',
  refresh_token: '',
})
const oauthSaving = ref(false)
const oauthDeleting = ref(false)
const deviceFlow = reactive<{
  busy: boolean
  exchanging: boolean
  clientId: string
  data: OpenDeviceCodeResponse | null
}>({
  busy: false,
  exchanging: false,
  clientId: '',
  data: null,
})

const spacePercent = computed(() => {
  const total = appStore.pan.account.totalTB
  if (!total || total <= 0) return 0
  return Math.min(100, Math.max(0, (appStore.pan.account.usedTB / total) * 100))
})

const oauthExpireText = computed(() => {
  if (!oauth.expires_at) return '未设置过期时间'
  return new Date(oauth.expires_at * 1000).toLocaleString('zh-CN')
})

function clearQRTimer() {
  if (qrTimer !== null) {
    window.clearInterval(qrTimer)
    qrTimer = null
  }
}

async function refreshAccountNow() {
  await refreshPanAccount(true)
  if (appStore.pan.error) pushToast(appStore.pan.error, 'warn')
  else pushToast('已刷新 115 账号与空间信息', 'ok')
}

async function testConnection() {
  testingPan.value = true
  try {
    await panApi.check()
    appStore.pan.connected = true
    pushToast('115 Cookie 连接检测通过', 'ok')
    await refreshPanAccount(true)
  } catch (err) {
    appStore.pan.connected = false
    reportError(err, '115 连接检测失败')
  } finally {
    testingPan.value = false
  }
}

async function submitCookie() {
  const raw = cookieInput.value.trim()
  if (!raw) {
    pushToast('请粘贴完整的 115 Cookie', 'warn')
    return
  }
  savingCookie.value = true
  try {
    await panApi.saveCookie(raw)
    cookieInput.value = ''
    appStore.pan.connected = true
    pushToast('115 Cookie 已校验并保存', 'ok')
    await refreshPanAccount(true)
  } catch (err) {
    reportError(err, '保存 115 Cookie 失败')
  } finally {
    savingCookie.value = false
  }
}

async function startQR() {
  clearQRTimer()
  qrSession.loading = true
  qrSession.state = 'loading'
  try {
    const res = await panApi.startQR(qrApp.value)
    qrSession.id = res.id
    qrSession.pngData = res.png_data
    qrSession.state = 'waiting'
    qrTimer = window.setInterval(pollQR, 2000)
  } catch (err) {
    qrSession.state = ''
    reportError(err, '获取 115 登录二维码失败')
  } finally {
    qrSession.loading = false
  }
}

async function pollQR() {
  if (!qrSession.id) return
  try {
    const res = await panApi.pollQR(qrSession.id)
    qrSession.state = res.state
    if (res.state === 'confirmed') {
      clearQRTimer()
      appStore.pan.connected = true
      pushToast('115 扫码登录成功，凭据已自动写入', 'ok')
      await refreshPanAccount(true)
    } else if (res.state === 'expired' || res.state === 'canceled' || res.state === 'failed') {
      clearQRTimer()
      pushToast('二维码已失效或取消，请重新获取', 'warn')
    }
  } catch (err) {
    clearQRTimer()
    reportError(err, '轮询扫码状态失败')
  }
}

async function loadOpenOAuth() {
  if (!isAdmin.value) return
  oauthLoading.value = true
  try {
    const res = await panApi.openOAuthStatus()
    oauth.authorized = Boolean(res.authorized)
    if (oauth.authorized) oauthExpanded.value = true
    oauth.client_id = res.client_id || ''
    oauth.expires_at = res.expires_at || 0
    if (oauth.client_id && !oauthForm.client_id) oauthForm.client_id = oauth.client_id
    if (oauth.client_id && !deviceFlow.clientId) deviceFlow.clientId = oauth.client_id
  } catch (err) {
    reportError(err, '读取 115 Open OAuth 状态失败')
  } finally {
    oauthLoading.value = false
  }
}

async function saveManualOAuth() {
  if (!oauthForm.client_id.trim() || !oauthForm.access_token.trim()) {
    pushToast('请填写 Client ID 与 Access Token', 'warn')
    return
  }
  oauthSaving.value = true
  try {
    const res = await panApi.saveOpenOAuth({
      client_id: oauthForm.client_id.trim(),
      access_token: oauthForm.access_token.trim(),
      refresh_token: oauthForm.refresh_token.trim() || undefined,
    })
    oauth.authorized = Boolean(res.authorized)
    if (oauth.authorized) oauthExpanded.value = true
    oauth.client_id = res.client_id || ''
    oauth.expires_at = res.expires_at || 0
    oauthForm.access_token = ''
    oauthForm.refresh_token = ''
    pushToast('115 Open OAuth 凭据已保存', 'ok')
  } catch (err) {
    reportError(err, '保存 Open OAuth 凭据失败')
  } finally {
    oauthSaving.value = false
  }
}

async function clearOpenOAuth() {
  if (!window.confirm('确定要清除已保存的 115 Open OAuth 凭据吗？上传通道将回退至 Cookie（如已配置）。')) return
  oauthDeleting.value = true
  try {
    await panApi.deleteOpenOAuth()
    oauth.authorized = false
    oauth.client_id = ''
    oauth.expires_at = 0
    deviceFlow.data = null
    pushToast('已清除 115 Open OAuth 凭据', 'ok')
  } catch (err) {
    reportError(err, '清除 Open OAuth 凭据失败')
  } finally {
    oauthDeleting.value = false
  }
}

async function startDeviceFlow() {
  const cid = deviceFlow.clientId.trim() || oauthForm.client_id.trim()
  if (!cid) {
    pushToast('请先输入 115 开放平台应用 Client ID', 'warn')
    return
  }
  deviceFlow.clientId = cid
  deviceFlow.busy = true
  try {
    deviceFlow.data = await panApi.startOpenOAuthDevice(cid)
    pushToast('已获取设备授权码，请前往 115 完成授权后点击换取令牌', 'info', 4500)
  } catch (err) {
    reportError(err, '申请设备授权码失败')
  } finally {
    deviceFlow.busy = false
  }
}

async function exchangeDeviceToken() {
  if (!deviceFlow.data?.device_code || !deviceFlow.clientId.trim()) return
  deviceFlow.exchanging = true
  try {
    const res = await panApi.exchangeOpenOAuthDevice(deviceFlow.clientId.trim(), deviceFlow.data.device_code)
    oauth.authorized = Boolean(res.authorized)
    if (oauth.authorized) oauthExpanded.value = true
    oauth.client_id = res.client_id || ''
    oauth.expires_at = res.expires_at || 0
    deviceFlow.data = null
    pushToast('115 Open OAuth 设备码授权成功', 'ok')
  } catch (err) {
    reportError(err, '换取令牌失败，请确认已在 115 页面点击允许授权')
  } finally {
    deviceFlow.exchanging = false
  }
}

async function copyCode(text: string) {
  if (await copyToClipboard(text)) pushToast('已复制到剪贴板', 'ok')
}

onMounted(() => {
  void refreshPanAccount(false)
  void loadOpenOAuth()
  void loadRateLimit()
})

onBeforeUnmount(() => {
  clearQRTimer()
})
</script>

<template>
  <div class="settings-stack">
    <!-- 115 Primary Account Status Card -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">主 115 账号与 Cookie 状态</h2>
          <p class="card-desc">全站核心凭据：同时用于 302 播放直链、分享转存、目录同步、离线下载，以及默认的本地文件秒传上传。</p>
        </div>
        <div class="page-actions">
          <StatusBadge
            :tone="appStore.pan.connected === true ? 'ok' : appStore.pan.connected === false ? 'danger' : 'neutral'"
            :label="appStore.pan.connected === true ? 'Cookie 正常' : appStore.pan.connected === false ? '未连接或失效' : '检查中'"
          />
          <button type="button" class="btn btn-sm" :disabled="appStore.pan.loading" @click="refreshAccountNow">
            <RefreshCw :size="14" :class="{ spin: appStore.pan.loading }" /> 刷新资料
          </button>
          <button type="button" class="btn btn-sm btn-primary" :disabled="testingPan" @click="testConnection">
            <Wifi :size="14" /> {{ testingPan ? '测试中…' : '测试连接' }}
          </button>
        </div>
      </div>

      <div class="cap-row">
        <span class="chip accent">302 直链播放</span>
        <span class="chip accent">分享转存 / 离线</span>
        <span class="chip accent">目录同步与整理</span>
        <span class="chip" :class="{ accent: !oauth.authorized }">
          {{ oauth.authorized ? '秒传上传（Open OAuth 优先，Cookie 兜底）' : '本地秒传上传（当前直接走主 Cookie）' }}
        </span>
      </div>

      <div v-if="appStore.pan.account.ready" class="account-overview">
        <div class="account-stat">
          <span>用户名 / UID</span>
          <strong>{{ appStore.pan.account.username || '-' }}</strong>
          <small class="mono">UID: {{ appStore.pan.account.userID || '-' }}</small>
        </div>
        <div class="account-stat">
          <span>会员状态</span>
          <strong>{{ appStore.pan.account.vip }}</strong>
          <small>{{ appStore.pan.account.expire ? `到期：${appStore.pan.account.expire}` : '长期或普通账号' }}</small>
        </div>
        <div class="account-stat account-space">
          <div class="space-head">
            <span>云端容量</span>
            <strong class="num">
              {{ appStore.pan.account.usedTB.toFixed(2) }} / {{ appStore.pan.account.totalTB.toFixed(2) }} TB
            </strong>
          </div>
          <div class="progress-track">
            <div
              class="progress-fill"
              :class="spacePercent > 92 ? 'danger' : spacePercent > 80 ? 'warn' : ''"
              :style="{ width: `${spacePercent}%` }"
            />
          </div>
          <small class="num">剩余 {{ appStore.pan.account.remainTB.toFixed(2) }} TB（已用 {{ spacePercent.toFixed(1) }}%）</small>
        </div>
      </div>
      <div v-else class="callout">
        <Cloud :size="16" />
        <span>{{ appStore.pan.error || '尚未获取到有效的 115 账号资料，请在下方导入 Cookie 或扫码登录。' }}</span>
      </div>
    </section>

    <!-- Primary 115 Cookie: Manual Import OR QR Login (two ways to obtain the SAME primary Cookie) -->
    <div class="pan-auth-grid">
      <section class="card">
        <div class="card-header">
          <div>
            <h3 class="card-title">方式一：手动导入主 115 Cookie</h3>
            <p class="card-desc">与右侧扫码写入的是同一份主 Cookie；保存前自动校验，无效值不会覆盖当前会话。</p>
          </div>
        </div>
        <div class="field">
          <label class="field-label" for="pan-cookie-input">完整 Cookie 字符串（含 UID、CID、SEID 等字段）</label>
          <textarea
            id="pan-cookie-input"
            v-model="cookieInput"
            class="textarea mono"
            rows="4"
            placeholder="UID=...; CID=...; SEID=...; KID=..."
            :disabled="!isAdmin || appStore.badges.migrationReadOnly"
          />
        </div>
        <div class="toolbar" style="margin-top: 12px">
          <span class="field-help">凭据使用本地加密存储，前端不回显明文。</span>
          <button
            type="button"
            class="btn btn-primary"
            :disabled="!isAdmin || appStore.badges.migrationReadOnly || savingCookie"
            @click="submitCookie"
          >
            <CheckCircle2 :size="15" /> {{ savingCookie ? '校验保存中…' : '校验并保存 Cookie' }}
          </button>
        </div>
      </section>

      <section class="card">
        <div class="card-header">
          <div>
            <h3 class="card-title">方式二：115 手机扫码获取主 Cookie（推荐）</h3>
            <p class="card-desc">免 F12 抠取，扫码自动写入主 Cookie；建议选择平时不用的终端槽位，避免与日常 App 互踢。</p>
          </div>
          <button
            type="button"
            class="btn btn-sm btn-primary"
            :disabled="!isAdmin || appStore.badges.migrationReadOnly || qrSession.loading"
            @click="startQR"
          >
            <QrCode :size="14" /> {{ qrSession.pngData ? '刷新二维码' : '获取二维码' }}
          </button>
        </div>

        <div class="field" style="margin-bottom: 12px">
          <label class="field-label" for="pan-qr-app">登录终端槽位</label>
          <select
            id="pan-qr-app"
            v-model="qrApp"
            class="select"
            :disabled="!isAdmin || appStore.badges.migrationReadOnly || qrSession.loading"
          >
            <option v-for="opt in qrAppOptions" :key="opt.value" :value="opt.value">
              {{ opt.label }}
            </option>
          </select>
        </div>

        <div class="qr-box">
          <img
            v-if="qrSession.pngData"
            :src="qrSession.pngData.startsWith('data:') ? qrSession.pngData : `data:image/png;base64,${qrSession.pngData}`"
            alt="115 登录二维码"
            class="qr-image"
          />
          <div v-else class="qr-placeholder">
            <QrCode :size="36" />
            <span>点击右上角“获取二维码”</span>
          </div>
          <div class="qr-status">
            <StatusBadge
              v-if="qrSession.state"
              :tone="qrSession.state === 'confirmed' ? 'ok' : qrSession.state === 'expired' || qrSession.state === 'canceled' ? 'danger' : 'info'"
              :label="
                qrSession.state === 'confirmed'
                  ? '登录成功'
                  : qrSession.state === 'scanned'
                    ? '已扫码，请在手机确认'
                    : qrSession.state === 'waiting'
                      ? '等待手机扫码…'
                      : qrSession.state === 'expired'
                        ? '二维码已过期'
                        : qrSession.state
              "
            />
            <span v-else class="field-help">开启 CMS 迁移只读模式时为防止触发风控，扫码登录将被阻止。</span>
          </div>
        </div>
      </section>
    </div>

    <!-- Optional Advanced: 115 Open OAuth Section (Collapsed by default when unauthorized) -->
    <section class="card">
      <div class="card-header" :style="{ marginBottom: oauthExpanded ? '14px' : '0' }">
        <div>
          <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap">
            <h3 class="card-title">115 开放平台 Open OAuth</h3>
            <span class="chip">可选 · 进阶上传通道</span>
          </div>
          <p class="card-desc">
            仅用于本地上传与秒传的官方接口优先通道（不参与 302 播放与转存）；未配置时自动使用上方主 Cookie 完成秒传与上传，可不填。
          </p>
        </div>
        <div class="page-actions">
          <StatusBadge
            :tone="!isAdmin ? 'neutral' : oauth.authorized ? 'ok' : 'neutral'"
            :label="!isAdmin ? '仅管理员可见' : oauthLoading ? '读取中' : oauth.authorized ? '已授权（优先）' : '未配置（用主 Cookie）'"
          />
          <button
            v-if="oauth.authorized"
            type="button"
            class="btn btn-sm btn-danger"
            :disabled="!isAdmin || appStore.badges.migrationReadOnly || oauthDeleting"
            @click="clearOpenOAuth"
          >
            <Trash2 :size="14" /> {{ oauthDeleting ? '清除中…' : '清除授权' }}
          </button>
          <button type="button" class="btn btn-sm" @click="oauthExpanded = !oauthExpanded">
            <ChevronUp v-if="oauthExpanded" :size="14" />
            <ChevronDown v-else :size="14" />
            {{ oauthExpanded ? '收起' : '展开配置' }}
          </button>
        </div>
      </div>

      <template v-if="oauthExpanded">
        <div v-if="oauth.authorized" class="callout ok" style="margin-bottom: 14px">
        <KeyRound :size="16" />
        <span>
          当前已绑定开放平台应用 <strong class="mono">{{ oauth.client_id }}</strong>（令牌过期时间：{{ oauthExpireText }}）。
        </span>
      </div>

      <div class="oauth-grid">
        <!-- Device code flow -->
        <div class="oauth-pane">
          <div class="pane-title">方式一：设备码授权向导（推荐）</div>
          <div class="field">
            <label class="field-label" for="oauth-device-cid">开放平台 Client ID</label>
            <div class="input-group">
              <input
                id="oauth-device-cid"
                v-model="deviceFlow.clientId"
                type="text"
                class="input mono"
                placeholder="输入 115 开放平台应用的 client_id"
                :disabled="!isAdmin || appStore.badges.migrationReadOnly"
              />
              <button
                type="button"
                class="btn"
                :disabled="!isAdmin || appStore.badges.migrationReadOnly || deviceFlow.busy"
                @click="startDeviceFlow"
              >
                {{ deviceFlow.busy ? '申请中…' : '申请设备码' }}
              </button>
            </div>
          </div>

          <div v-if="deviceFlow.data" class="device-card">
            <div class="device-row">
              <span class="field-label">授权验证码（User Code）</span>
              <div class="device-code-wrap">
                <strong class="mono device-code">{{ deviceFlow.data.user_code || deviceFlow.data.device_code }}</strong>
                <button
                  type="button"
                  class="btn btn-sm btn-ghost"
                  @click="copyCode(deviceFlow.data.user_code || deviceFlow.data.device_code)"
                >
                  <Copy :size="13" /> 复制
                </button>
              </div>
            </div>
            <div v-if="deviceFlow.data.verification_uri" class="device-row">
              <span class="field-label">授权确认地址</span>
              <a :href="deviceFlow.data.verification_uri" target="_blank" rel="noopener noreferrer" class="verify-link mono">
                {{ deviceFlow.data.verification_uri }} <ExternalLink :size="13" />
              </a>
            </div>
            <div class="toolbar">
              <span class="field-help">有效期约 {{ deviceFlow.data.expires_in || 300 }} 秒；在页面同意授权后点击右侧按钮。</span>
              <button
                type="button"
                class="btn btn-primary btn-sm"
                :disabled="deviceFlow.exchanging"
                @click="exchangeDeviceToken"
              >
                {{ deviceFlow.exchanging ? '换取中…' : '我已完成授权，换取令牌' }}
              </button>
            </div>
          </div>
        </div>

        <!-- Manual token form -->
        <div class="oauth-pane">
          <div class="pane-title">方式二：手动保存令牌</div>
          <div class="form-grid" style="grid-template-columns: 1fr">
            <div class="field">
              <label class="field-label" for="oauth-manual-cid">Client ID</label>
              <input
                id="oauth-manual-cid"
                v-model="oauthForm.client_id"
                type="text"
                class="input mono"
                placeholder="开放平台 client_id"
                :disabled="!isAdmin || appStore.badges.migrationReadOnly"
              />
            </div>
            <div class="field">
              <label class="field-label" for="oauth-manual-access">Access Token</label>
              <input
                id="oauth-manual-access"
                v-model="oauthForm.access_token"
                type="password"
                class="input mono"
                placeholder="粘贴 access_token"
                :disabled="!isAdmin || appStore.badges.migrationReadOnly"
              />
            </div>
            <div class="field">
              <label class="field-label" for="oauth-manual-refresh">Refresh Token（可选）</label>
              <input
                id="oauth-manual-refresh"
                v-model="oauthForm.refresh_token"
                type="password"
                class="input mono"
                placeholder="可选，用于自动刷新 access_token"
                :disabled="!isAdmin || appStore.badges.migrationReadOnly"
              />
            </div>
          </div>
          <div class="toolbar" style="margin-top: 12px; justify-content: flex-end">
            <button
              type="button"
              class="btn btn-primary"
              :disabled="!isAdmin || appStore.badges.migrationReadOnly || oauthSaving"
              @click="saveManualOAuth"
            >
              {{ oauthSaving ? '保存中…' : '保存 OAuth 凭据' }}
            </button>
          </div>
        </div>
      </div>

        <div v-if="!isAdmin" class="callout warn" style="margin-top: 14px">
          <ShieldAlert :size="16" />
          <span>仅管理员可修改 115 Cookie、扫码登录或 Open OAuth 凭据。</span>
        </div>
      </template>
    </section>

    <!-- 115 Anti-Risk-Control Rate Limit Gate -->
    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title">115 防风控限速闸门与频控退避</h3>
          <p class="card-desc">控制 115 写操作与直链签发节拍；一旦遇到频控/风控信号自动进入冷静退避并推送企业微信告警。</p>
        </div>
        <div class="page-actions">
          <StatusBadge
            :status="rateStatus?.in_cooldown ? 'failed' : 'completed'"
            :label="rateStatus?.in_cooldown ? '冷静保护中' : '运行正常'"
          />
          <button
            v-if="rateStatus?.in_cooldown"
            type="button"
            class="btn btn-sm"
            :disabled="!isAdmin || clearingCooldown"
            @click="clearCooldown"
          >
            {{ clearingCooldown ? '解除中…' : '手动解除冷静期' }}
          </button>
        </div>
      </div>

      <div v-if="rateStatus?.in_cooldown" class="callout danger" style="margin-bottom: 12px">
        <span>冷静期持续至 {{ formatDateTime(rateStatus.cooldown_until) }}（触发原因：{{ rateStatus.last_reason || '115 频控' }}）</span>
      </div>

      <div class="form-grid form-grid-3">
        <label class="field">
          <span class="field-label">写操作最小间隔（ms，200~10000）</span>
          <input v-model.number="rateForm.mutation_interval_ms" type="number" min="200" max="10000" step="100" class="input num" :disabled="!isAdmin" />
          <span class="field-help">转存、移动、重命名、离线的串行保护间隔</span>
        </label>
        <label class="field">
          <span class="field-label">302 取链最小间隔（ms，0~5000）</span>
          <input v-model.number="rateForm.download_interval_ms" type="number" min="0" max="5000" step="50" class="input num" :disabled="!isAdmin" />
          <span class="field-help">防止并发请求瞬间打爆 115 直链接口</span>
        </label>
        <label class="field">
          <span class="field-label">触发风控自动冷静时间（秒，15~900）</span>
          <input v-model.number="rateForm.cooldown_seconds" type="number" min="15" max="900" step="15" class="input num" :disabled="!isAdmin" />
          <span class="field-help">历史触发次数：{{ rateStatus?.trigger_count ?? 0 }} 次</span>
        </label>
      </div>

      <div class="toolbar" style="margin-top: 14px; justify-content: flex-end">
        <button type="button" class="btn btn-primary btn-sm" :disabled="!isAdmin || savingRate" @click="saveRateLimit">
          {{ savingRate ? '保存中…' : '保存防风控参数' }}
        </button>
      </div>
    </section>
  </div>
</template>

<style scoped>
.settings-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.cap-row {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
  margin-bottom: 14px;
}

.account-overview {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
}

.account-stat {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding: 13px 15px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
}

.account-stat > span {
  font-size: 12px;
  color: var(--text-muted);
}

.account-stat > strong {
  font-size: 15px;
  color: var(--text-primary);
}

.account-stat > small {
  font-size: 12px;
  color: var(--text-secondary);
}

.space-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 12px;
  color: var(--text-muted);
}

.space-head strong {
  color: var(--text-primary);
  font-size: 13px;
}

.pan-auth-grid,
.oauth-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
}

.qr-box {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  padding: 16px;
  border-radius: var(--radius-md);
  border: 1px dashed var(--border-strong);
  background: var(--bg-inset);
}

.qr-image {
  width: 172px;
  height: 172px;
  border-radius: 10px;
  background: #ffffff;
  padding: 8px;
  object-fit: contain;
}

.qr-placeholder {
  width: 172px;
  height: 172px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: var(--text-muted);
  font-size: 12px;
}

.qr-status {
  text-align: center;
}

.oauth-pane {
  padding: 15px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.pane-title {
  font-size: 13px;
  font-weight: 650;
  color: var(--text-primary);
}

.device-card {
  padding: 12px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--accent-border);
  background: var(--accent-soft);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.device-row {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.device-code-wrap {
  display: flex;
  align-items: center;
  gap: 10px;
}

.device-code {
  font-size: 18px;
  letter-spacing: 0.08em;
  color: var(--accent);
}

.verify-link {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--accent);
  font-size: 12px;
  word-break: break-all;
}

@media (max-width: 900px) {
  .account-overview,
  .pan-auth-grid,
  .oauth-grid {
    grid-template-columns: 1fr;
  }
}
</style>

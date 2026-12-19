<script setup lang="ts">
import {
  BellRing,
  Check,
  Copy,
  Eye,
  EyeOff,
  Lock,
  MenuSquare,
  Plus,
  RefreshCw,
  ShieldAlert,
  Sparkles,
  Trash2,
  Wifi,
} from 'lucide-vue-next'
import { onMounted, reactive, ref, watch } from 'vue'
import { rssApi, settingsApi } from '../../api/endpoints'
import type { WeComExtraApp, WeComSettings } from '../../api/types'
import { appStore, isAdmin, pushToast, reportError } from '../../stores/app'
import { copyToClipboard, generateHexToken } from '../../utils/format'

const form = reactive<WeComSettings>({
  enabled: false,
  corp_id: '',
  agent_id: '',
  secret: '',
  token: '',
  encoding_aes_key: '',
  callback_access_token: '',
  callback_base_url: '',
  share_enabled: true,
  share_repeat_policy: 'updates',
  share_check_minutes: 30,
  menu_enabled: true,
  menu_organize: true,
  menu_full_sync: true,
  menu_incremental_sync: true,
  allow_users: [],
  alert_users: [],
  alert_pan_auth: true,
  alert_playback_fail: true,
  alert_organize_fail: true,
  notify_ingest_done: true,
  alert_download_fail: true,
  notify_qb_download_done: false,
  notify_qb_upload_done: false,
})

const allowUsersText = ref('')
const alertUsersText = ref('')
const testingAlert = ref(false)
const savedSecrets = reactive({
  secret: false,
  token: false,
  encoding_aes_key: false,
  callback_access_token: false,
})

const loading = ref(false)
const saving = ref(false)
const revealing = ref(false)
const revealedURL = ref('')
const syncingMenu = ref(false)
const testingProxy = ref(false)

interface ExtraAppDraft {
  id: string
  name: string
  mode: 'cms_forward' | 'push_only' | 'bidirectional'
  enabled: boolean
  corp_id: string
  agent_id: string
  secret: string
  forward_url: string
  disable_menu_sync: boolean
  callback_enabled: boolean
  token: string
  encoding_aes_key: string
  callback_access_token: string
  callback_base_url: string
  share_enabled: boolean
  share_repeat_policy: 'updates' | 'skip'
  share_check_minutes: number
  menu_enabled: boolean
  menu_organize: boolean
  menu_full_sync: boolean
  menu_incremental_sync: boolean
  allow_users_text: string
  alert_users_text: string
  alert_pan_auth: boolean
  alert_playback_fail: boolean
  alert_organize_fail: boolean
  notify_ingest_done: boolean
  alert_download_fail: boolean
  notify_qb_download_done: boolean
  notify_qb_upload_done: boolean
  savedSecrets: {
    secret: boolean
    token: boolean
    encoding_aes_key: boolean
    callback_access_token: boolean
  }
  revealedURL: string
  revealing: boolean
  testing: boolean
  cmsStatusText: string
  cmsStatusOk: boolean | null
  syncingMenu: boolean
  showOptionalPush: boolean
}

const extraApps = ref<ExtraAppDraft[]>([])

function splitUsers(raw: string): string[] {
  return raw
    .split(/[\r\n,\s]+/)
    .map(s => s.trim())
    .filter(Boolean)
}

function inferExtraMode(raw: WeComExtraApp): 'cms_forward' | 'push_only' | 'bidirectional' {
  if (raw.mode === 'cms_forward' || raw.mode === 'push_only' || raw.mode === 'bidirectional') {
    return raw.mode
  }
  if (raw.forward_url) return 'cms_forward'
  if (raw.callback_enabled) return 'bidirectional'
  return 'push_only'
}

function addExtraApp(mode: 'cms_forward' | 'push_only' = 'cms_forward') {
  const shortId = mode === 'cms_forward' && !extraApps.value.some(a => a.id === 'cms_wecom') ? 'cms_wecom' : `app-${generateHexToken(4)}`
  const defaultName =
    mode === 'cms_forward'
      ? 'Cloud Media Sync'
      : extraApps.value.length === 0
        ? '扩展企业微信'
        : `扩展应用 ${extraApps.value.length + 1}`
  extraApps.value.push({
    id: shortId,
    name: defaultName,
    mode,
    enabled: true,
    corp_id: '',
    agent_id: '',
    secret: '',
    forward_url: '',
    disable_menu_sync: true,
    callback_enabled: false,
    token: '',
    encoding_aes_key: '',
    callback_access_token: '',
    callback_base_url: '',
    share_enabled: true,
    share_repeat_policy: 'updates',
    share_check_minutes: 30,
    menu_enabled: false,
    menu_organize: true,
    menu_full_sync: false,
    menu_incremental_sync: true,
    allow_users_text: '',
    alert_users_text: '',
    alert_pan_auth: false,
    alert_playback_fail: false,
    alert_organize_fail: false,
    notify_ingest_done: false,
    alert_download_fail: false,
    notify_qb_download_done: false,
    notify_qb_upload_done: false,
    savedSecrets: {
      secret: false,
      token: false,
      encoding_aes_key: false,
      callback_access_token: false,
    },
    revealedURL: '',
    revealing: false,
    testing: false,
    cmsStatusText: '',
    cmsStatusOk: null,
    syncingMenu: false,
    showOptionalPush: false,
  })
}

function setExtraMode(app: ExtraAppDraft, mode: 'cms_forward' | 'push_only' | 'bidirectional') {
  app.mode = mode
  if (mode === 'cms_forward') {
    app.disable_menu_sync = true
    app.callback_enabled = false
    app.menu_enabled = false
  } else if (mode === 'push_only') {
    app.disable_menu_sync = true
    app.callback_enabled = false
    app.menu_enabled = false
  } else {
    app.callback_enabled = true
  }
}

async function testExtraCMS(app: ExtraAppDraft) {
  app.testing = true
  try {
    const res = await rssApi.checkCMS({
      mode: 'wecom_forward',
      forward_url: app.forward_url.trim(),
      wecom_corp_id: app.corp_id.trim(),
      wecom_token: app.token.trim() || (app.savedSecrets.token ? '********' : ''),
      wecom_aes_key: app.encoding_aes_key.trim() || (app.savedSecrets.encoding_aes_key ? '********' : ''),
    })
    app.cmsStatusOk = res.ok
    app.cmsStatusText = res.ok ? res.message || 'CMS 连通正常' : res.error || '连接失败'
    pushToast(res.ok ? app.cmsStatusText : `CMS 连接失败：${app.cmsStatusText}`, res.ok ? 'ok' : 'danger')
  } catch (err) {
    app.cmsStatusOk = false
    reportError(err, '测试 CMS 企微转发连通失败')
  } finally {
    app.testing = false
  }
}

function removeExtraApp(index: number) {
  const target = extraApps.value[index]
  if (!target) return
  if (!window.confirm(`确认删除扩展企业微信应用「${target.name || target.id}」？点击底部“保存企业微信设置”后生效。`)) return
  extraApps.value.splice(index, 1)
}

function generateExtraCallbackToken(app: ExtraAppDraft) {
  app.callback_access_token = generateHexToken(32)
  app.revealedURL = ''
  pushToast(`已为「${app.name || app.id}」生成 64 位随机回调访问令牌，请保存设置使其生效`, 'info')
}

async function toggleRevealExtraCallbackURL(app: ExtraAppDraft) {
  if (app.revealedURL) {
    app.revealedURL = ''
    return
  }
  app.revealing = true
  try {
    const res = await settingsApi.revealWeComCallbackURL(app.id)
    app.revealedURL = res.url
  } catch (err) {
    reportError(err, '获取已保存回调地址失败（请先保存配置）')
  } finally {
    app.revealing = false
  }
}

async function copyExtraCallbackURL(app: ExtraAppDraft) {
  if (!app.revealedURL) return
  if (await copyToClipboard(app.revealedURL)) pushToast('回调完整地址已复制', 'ok')
}

async function sendExtraTestAlert(app: ExtraAppDraft) {
  app.testing = true
  try {
    await settingsApi.sendWeComTestAlert(app.id)
    pushToast(`已通过「${app.name || app.id}」发送测试消息，请留意手机通知`, 'ok')
  } catch (err) {
    reportError(err, `通过「${app.name || app.id}」发送测试消息失败（修改配置请先保存）`)
  } finally {
    app.testing = false
  }
}

async function syncExtraMenu(app: ExtraAppDraft) {
  app.syncingMenu = true
  try {
    await settingsApi.syncWeComMenu(app.id)
    pushToast(`应用「${app.name || app.id}」菜单已同步`, 'ok')
  } catch (err) {
    reportError(err, '同步该企业微信应用菜单失败')
  } finally {
    app.syncingMenu = false
  }
}

// Auto-hide revealed callback URL whenever base URL or access token is edited
watch(
  () => [form.callback_base_url, form.callback_access_token],
  () => {
    if (revealedURL.value) revealedURL.value = ''
  },
)

async function load() {
  loading.value = true
  try {
    const res = await settingsApi.getWeCom()
    form.enabled = Boolean(res.enabled)
    form.corp_id = res.corp_id || ''
    form.agent_id = res.agent_id || ''
    form.callback_base_url = res.callback_base_url || ''
    form.share_enabled = res.share_enabled ?? true
    form.share_repeat_policy = res.share_repeat_policy === 'skip' ? 'skip' : 'updates'
    form.share_check_minutes = res.share_check_minutes || 30
    form.menu_enabled = res.menu_enabled ?? true
    form.menu_organize = res.menu_organize ?? true
    form.menu_full_sync = res.menu_full_sync ?? true
    form.menu_incremental_sync = res.menu_incremental_sync ?? true
    form.allow_users = Array.isArray(res.allow_users) ? res.allow_users : []
    allowUsersText.value = form.allow_users.join('\n')
    form.alert_users = Array.isArray(res.alert_users) ? res.alert_users : []
    alertUsersText.value = form.alert_users.join('\n')
    form.alert_pan_auth = res.alert_pan_auth ?? true
    form.alert_playback_fail = res.alert_playback_fail ?? true
    form.alert_organize_fail = res.alert_organize_fail ?? true
    form.notify_ingest_done = res.notify_ingest_done ?? true
    form.alert_download_fail = res.alert_download_fail ?? form.alert_organize_fail
    form.notify_qb_download_done = res.notify_qb_download_done ?? false
    form.notify_qb_upload_done = res.notify_qb_upload_done ?? false

    savedSecrets.secret = Boolean(res.secret)
    savedSecrets.token = Boolean(res.token)
    savedSecrets.encoding_aes_key = Boolean(res.encoding_aes_key)
    savedSecrets.callback_access_token = Boolean(res.callback_access_token)
    form.secret = ''
    form.token = ''
    form.encoding_aes_key = ''
    form.callback_access_token = ''
    revealedURL.value = ''

    const list = Array.isArray(res.extra_apps) ? res.extra_apps : []
    extraApps.value = list.map((raw: WeComExtraApp) => {
      const mode = inferExtraMode(raw)
      return {
        id: raw.id || `app-${generateHexToken(4)}`,
        name: raw.name || raw.id || '扩展应用',
        mode,
        enabled: Boolean(raw.enabled),
        corp_id: raw.corp_id || '',
        agent_id: raw.agent_id || '',
        secret: '',
        forward_url: raw.forward_url || '',
        disable_menu_sync: mode === 'cms_forward' || mode === 'push_only' ? true : (raw.disable_menu_sync ?? true),
        callback_enabled: mode === 'bidirectional' ? Boolean(raw.callback_enabled) : false,
        token: '',
        encoding_aes_key: '',
        callback_access_token: '',
        callback_base_url: raw.callback_base_url || '',
        share_enabled: raw.share_enabled ?? true,
        share_repeat_policy: raw.share_repeat_policy === 'skip' ? 'skip' : 'updates',
        share_check_minutes: raw.share_check_minutes || 30,
        menu_enabled: mode === 'bidirectional' && !(raw.disable_menu_sync ?? true) ? Boolean(raw.menu_enabled) : false,
        menu_organize: raw.menu_organize ?? true,
        menu_full_sync: raw.menu_full_sync ?? false,
        menu_incremental_sync: raw.menu_incremental_sync ?? true,
        allow_users_text: Array.isArray(raw.allow_users) ? raw.allow_users.join('\n') : '',
        alert_users_text: Array.isArray(raw.alert_users) ? raw.alert_users.join('\n') : '',
        alert_pan_auth: Boolean(raw.alert_pan_auth),
        alert_playback_fail: Boolean(raw.alert_playback_fail),
        alert_organize_fail: Boolean(raw.alert_organize_fail),
        notify_ingest_done: Boolean(raw.notify_ingest_done),
        alert_download_fail: Boolean(raw.alert_download_fail),
        notify_qb_download_done: Boolean(raw.notify_qb_download_done),
        notify_qb_upload_done: Boolean(raw.notify_qb_upload_done),
        savedSecrets: {
          secret: Boolean(raw.secret),
          token: Boolean(raw.token),
          encoding_aes_key: Boolean(raw.encoding_aes_key),
          callback_access_token: Boolean(raw.callback_access_token),
        },
        revealedURL: '',
        revealing: false,
        testing: false,
        cmsStatusText: '',
        cmsStatusOk: null,
        syncingMenu: false,
        showOptionalPush: Boolean(raw.agent_id || raw.secret),
      }
    })
  } catch (err) {
    reportError(err, '读取企业微信配置失败')
  } finally {
    loading.value = false
  }
}

function generateCallbackToken() {
  form.callback_access_token = generateHexToken(32)
  pushToast('已生成 64 位随机回调访问令牌，请保存设置使其生效', 'info')
}

async function save() {
  saving.value = true
  try {
    const allow = allowUsersText.value
      .split(/[\r\n,\s]+/)
      .map(s => s.trim())
      .filter(Boolean)
    const alertUsers = alertUsersText.value
      .split(/[\r\n,\s]+/)
      .map(s => s.trim())
      .filter(Boolean)
    const extraPayload: WeComExtraApp[] = extraApps.value.map(app => {
      const lockMenu = app.mode === 'cms_forward' || app.mode === 'push_only' || app.disable_menu_sync
      return {
        id: app.id.trim(),
        name: app.name.trim() || app.id.trim(),
        mode: app.mode,
        enabled: app.enabled,
        corp_id: app.corp_id.trim(),
        agent_id: app.agent_id.trim(),
        secret: app.secret.trim() || (app.savedSecrets.secret ? '********' : ''),
        forward_url: app.forward_url.trim(),
        disable_menu_sync: lockMenu,
        callback_enabled: app.mode === 'bidirectional' ? app.callback_enabled : false,
        token: app.token.trim() || (app.savedSecrets.token ? '********' : ''),
        encoding_aes_key: app.encoding_aes_key.trim() || (app.savedSecrets.encoding_aes_key ? '********' : ''),
        callback_access_token: app.callback_access_token.trim() || (app.savedSecrets.callback_access_token ? '********' : ''),
        callback_base_url: app.callback_base_url.trim(),
        share_enabled: app.share_enabled,
        share_repeat_policy: app.share_repeat_policy,
        share_check_minutes: Math.max(1, Number(app.share_check_minutes) || 30),
        menu_enabled: lockMenu ? false : app.menu_enabled,
        menu_organize: app.menu_organize,
        menu_full_sync: app.menu_full_sync,
        menu_incremental_sync: app.menu_incremental_sync,
        allow_users: splitUsers(app.allow_users_text),
        alert_users: splitUsers(app.alert_users_text),
        alert_pan_auth: app.alert_pan_auth,
        alert_playback_fail: app.alert_playback_fail,
        alert_organize_fail: app.alert_organize_fail,
        notify_ingest_done: app.notify_ingest_done,
        alert_download_fail: app.alert_download_fail,
        notify_qb_download_done: app.notify_qb_download_done,
        notify_qb_upload_done: app.notify_qb_upload_done,
      }
    })
    await settingsApi.put('wecom', {
      enabled: form.enabled,
      corp_id: form.corp_id.trim(),
      agent_id: form.agent_id.trim(),
      secret: form.secret.trim() || (savedSecrets.secret ? '********' : ''),
      token: form.token.trim() || (savedSecrets.token ? '********' : ''),
      encoding_aes_key: form.encoding_aes_key.trim() || (savedSecrets.encoding_aes_key ? '********' : ''),
      callback_access_token: form.callback_access_token.trim() || (savedSecrets.callback_access_token ? '********' : ''),
      callback_base_url: form.callback_base_url.trim(),
      share_enabled: form.share_enabled,
      share_repeat_policy: form.share_repeat_policy,
      share_check_minutes: Math.max(1, Number(form.share_check_minutes) || 30),
      menu_enabled: form.menu_enabled,
      menu_organize: form.menu_organize,
      menu_full_sync: form.menu_full_sync,
      menu_incremental_sync: form.menu_incremental_sync,
      allow_users: allow,
      alert_users: alertUsers,
      alert_pan_auth: form.alert_pan_auth,
      alert_playback_fail: form.alert_playback_fail,
      alert_organize_fail: form.alert_organize_fail,
      notify_ingest_done: form.notify_ingest_done,
      alert_download_fail: form.alert_download_fail,
      notify_qb_download_done: form.notify_qb_download_done,
      notify_qb_upload_done: form.notify_qb_upload_done,
      extra_apps: extraPayload,
    })
    pushToast('企业微信配置已保存', 'ok')
    await load()
  } catch (err) {
    reportError(err, '保存企业微信配置失败')
  } finally {
    saving.value = false
  }
}

async function toggleRevealCallbackURL() {
  if (revealedURL.value) {
    revealedURL.value = ''
    return
  }
  revealing.value = true
  try {
    const res = await settingsApi.revealWeComCallbackURL()
    revealedURL.value = res.url
  } catch (err) {
    reportError(err, '获取已保存回调地址失败（请先保存配置）')
  } finally {
    revealing.value = false
  }
}

async function copyCallbackURL() {
  if (!revealedURL.value) return
  if (await copyToClipboard(revealedURL.value)) pushToast('回调完整地址已复制', 'ok')
}

async function syncMenu() {
  syncingMenu.value = true
  try {
    await settingsApi.syncWeComMenu()
    pushToast('企业微信应用菜单已同步', 'ok')
  } catch (err) {
    reportError(err, '同步企业微信应用菜单失败')
  } finally {
    syncingMenu.value = false
  }
}

async function sendTestAlert() {
  testingAlert.value = true
  try {
    await settingsApi.sendWeComTestAlert()
    pushToast('测试告警已发送到企业微信，请留意手机通知', 'ok')
  } catch (err) {
    reportError(err, '发送企业微信测试告警失败')
  } finally {
    testingAlert.value = false
  }
}

async function testWeComProxy() {
  testingProxy.value = true
  try {
    const res = await settingsApi.testProxy('wecom')
    pushToast(
      res.connected
        ? `企业微信 API 连通正常（HTTP ${res.status}，${res.elapsed_ms} ms）`
        : `企业微信 API 探测失败（HTTP ${res.status}）`,
      res.connected ? 'ok' : 'danger',
    )
  } catch (err) {
    reportError(err, '测试企业微信连通失败')
  } finally {
    testingProxy.value = false
  }
}

onMounted(() => {
  void load()
})
</script>

<template>
  <div class="settings-stack">
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">企业微信应用与安全回调</h2>
          <p class="card-desc">支持在企业微信中直接发送 115 分享链接触发自动转存、回复数字确认 TMDB 候选、接收整理完成推送。</p>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-sm" :disabled="loading" @click="load">
            <RefreshCw :size="14" :class="{ spin: loading }" /> 重新加载
          </button>
          <button type="button" class="btn btn-sm" :disabled="!isAdmin || testingProxy" @click="testWeComProxy">
            <Wifi :size="14" /> {{ testingProxy ? '测试中…' : '测试连通' }}
          </button>
        </div>
      </div>

      <div class="switch-row" style="margin-bottom: 14px">
        <div class="switch-copy">
          <strong>启用企业微信集成</strong>
          <small>开启后响应企业微信回调并发送入库、失败与待确认通知。</small>
        </div>
        <button
          type="button"
          class="switch"
          :class="{ on: form.enabled }"
          role="switch"
          :aria-checked="form.enabled"
          :disabled="!isAdmin"
          @click="form.enabled = !form.enabled"
        />
      </div>

      <div class="form-grid">
        <div class="field">
          <label class="field-label" for="wc-corp">企业 ID（CorpID）</label>
          <input id="wc-corp" v-model="form.corp_id" type="text" class="input mono" :disabled="!isAdmin" />
        </div>
        <div class="field">
          <label class="field-label" for="wc-agent">应用 AgentID</label>
          <input id="wc-agent" v-model="form.agent_id" type="text" class="input mono" :disabled="!isAdmin" />
        </div>
        <div class="field">
          <label class="field-label" for="wc-secret">
            应用 Secret
            <span v-if="savedSecrets.secret" class="chip accent" style="margin-left: 6px">已保存</span>
          </label>
          <input
            id="wc-secret"
            v-model="form.secret"
            type="password"
            class="input mono"
            :placeholder="savedSecrets.secret ? '留空保持已保存 Secret' : '粘贴应用 Secret'"
            :disabled="!isAdmin"
          />
        </div>
        <div class="field">
          <label class="field-label" for="wc-token">
            回调 Token
            <span v-if="savedSecrets.token" class="chip accent" style="margin-left: 6px">已保存</span>
          </label>
          <input
            id="wc-token"
            v-model="form.token"
            type="password"
            class="input mono"
            :placeholder="savedSecrets.token ? '留空保持已保存 Token' : '企业微信接收消息配置的 Token'"
            :disabled="!isAdmin"
          />
        </div>
        <div class="field">
          <label class="field-label" for="wc-aes">
            EncodingAESKey
            <span v-if="savedSecrets.encoding_aes_key" class="chip accent" style="margin-left: 6px">已保存</span>
          </label>
          <input
            id="wc-aes"
            v-model="form.encoding_aes_key"
            type="password"
            class="input mono"
            :placeholder="savedSecrets.encoding_aes_key ? '留空保持已保存密钥' : '43 位 EncodingAESKey'"
            :disabled="!isAdmin"
          />
        </div>
        <div class="field">
          <label class="field-label" for="wc-allow">允许触发指令的成员账号（每行或空格分隔）</label>
          <textarea
            id="wc-allow"
            v-model="allowUsersText"
            class="textarea mono"
            rows="2"
            placeholder="留空表示允许应用可见范围内的所有成员"
            :disabled="!isAdmin"
          />
        </div>

        <div class="field">
          <label class="field-label" for="wc-base-url">公网回调基础地址（Callback Base URL）</label>
          <input
            id="wc-base-url"
            v-model="form.callback_base_url"
            type="url"
            class="input mono"
            placeholder="https://media.example.com"
            :disabled="!isAdmin"
          />
        </div>
        <div class="field">
          <label class="field-label" for="wc-access-token">
            回调路径保护令牌（Callback Access Token）
            <span v-if="savedSecrets.callback_access_token" class="chip accent" style="margin-left: 6px">已保存</span>
          </label>
          <div class="input-group">
            <input
              id="wc-access-token"
              v-model="form.callback_access_token"
              type="password"
              class="input mono"
              :placeholder="savedSecrets.callback_access_token ? '留空保持已保存令牌' : '点击右侧生成 64 位随机十六进制令牌'"
              :disabled="!isAdmin"
            />
            <button type="button" class="btn" :disabled="!isAdmin" @click="generateCallbackToken">
              <Sparkles :size="14" /> 随机生成
            </button>
          </div>
        </div>
      </div>

      <!-- Reveal Saved Callback URL -->
      <div class="callback-box" style="margin-top: 14px">
        <div class="toolbar">
          <div>
            <strong style="font-size: 13px">完整回调 URL（需先保存后查看）</strong>
            <div class="field-help">修改基础地址或访问令牌后会自动隐藏，避免复制未保存的旧地址。</div>
          </div>
          <div class="page-actions">
            <button
              type="button"
              class="btn btn-sm"
              :disabled="!isAdmin || revealing"
              @click="toggleRevealCallbackURL"
            >
              <EyeOff v-if="revealedURL" :size="14" />
              <Eye v-else :size="14" />
              {{ revealedURL ? '隐藏回调地址' : revealing ? '读取中…' : '显示完整回调地址' }}
            </button>
            <button v-if="revealedURL" type="button" class="btn btn-sm btn-primary" @click="copyCallbackURL">
              <Copy :size="14" /> 复制地址
            </button>
          </div>
        </div>
        <div v-if="revealedURL" class="revealed-url mono">{{ revealedURL }}</div>
      </div>
    </section>

    <!-- Share Handling & App Menu -->
    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title">分享消息处理与应用自定义菜单</h3>
          <p class="card-desc">控制企业微信收到 115 分享链接的重复策略，以及一键同步应用底部快捷菜单。</p>
        </div>
        <button
          type="button"
          class="btn btn-sm"
          :disabled="!isAdmin || appStore.badges.migrationReadOnly || syncingMenu"
          @click="syncMenu"
        >
          <MenuSquare :size="14" /> {{ syncingMenu ? '同步中…' : '同步企业微信菜单' }}
        </button>
      </div>

      <div class="form-grid">
        <div class="switch-row">
          <div class="switch-copy">
            <strong>接收 115 分享消息自动转存</strong>
            <small>识别对话中的 115 分享链接与访问码并自动入队。</small>
          </div>
          <button
            type="button"
            class="switch"
            :class="{ on: form.share_enabled }"
            role="switch"
            :aria-checked="form.share_enabled"
            :disabled="!isAdmin"
            @click="form.share_enabled = !form.share_enabled"
          />
        </div>

        <div class="field">
          <label class="field-label" for="wc-repeat">重复分享链接策略</label>
          <select id="wc-repeat" v-model="form.share_repeat_policy" class="select" :disabled="!isAdmin">
            <option value="updates">检测分享增量更新（推荐，适合追更剧集）</option>
            <option value="skip">跳过重复分享链接</option>
          </select>
        </div>

        <div class="field">
          <label class="field-label" for="wc-check-min">追更分享复查间隔（分钟）</label>
          <input
            id="wc-check-min"
            v-model.number="form.share_check_minutes"
            type="number"
            min="1"
            max="1440"
            class="input num"
            :disabled="!isAdmin"
          />
        </div>

        <div class="switch-row">
          <div class="switch-copy">
            <strong>启用主应用底部自定义菜单（仅作用于主应用 115-direct）</strong>
            <small>保存配置后点击右上角“同步企业微信菜单”推送至主应用；不会影响下方 CMS 或扩展企业微信应用的原有菜单。</small>
          </div>
          <button
            type="button"
            class="switch"
            :class="{ on: form.menu_enabled }"
            role="switch"
            :aria-checked="form.menu_enabled"
            :disabled="!isAdmin"
            @click="form.menu_enabled = !form.menu_enabled"
          />
        </div>
      </div>

      <div v-if="form.menu_enabled" class="menu-checks">
        <label class="check-tile">
          <input v-model="form.menu_organize" type="checkbox" :disabled="!isAdmin" />
          <span>手动整理接收目录</span>
        </label>
        <label class="check-tile">
          <input v-model="form.menu_incremental_sync" type="checkbox" :disabled="!isAdmin" />
          <span>增量同步媒体库</span>
        </label>
        <label class="check-tile">
          <input v-model="form.menu_full_sync" type="checkbox" :disabled="!isAdmin" />
          <span>全量同步媒体库</span>
        </label>
      </div>
    </section>

    <!-- Proactive Alerts & Interactive WeCom Commands -->
    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title">主动告警推送与企微互动指令</h3>
          <p class="card-desc">默认提醒追更提交、转交和入库结果。需要查看 qB 下载与回传进度时，可单独开启完成通知。</p>
        </div>
        <button type="button" class="btn btn-sm" :disabled="!isAdmin || testingAlert" @click="sendTestAlert">
          <BellRing :size="14" /> {{ testingAlert ? '发送中…' : '发送测试告警' }}
        </button>
      </div>

      <div class="form-grid" style="margin-bottom: 14px">
        <div class="field full">
          <label class="field-label" for="wc-alert-users">主动告警接收人 UserID（每行或逗号分隔；留空默认发给上方白名单，全空则发 @all）</label>
          <textarea
            id="wc-alert-users"
            v-model="alertUsersText"
            class="textarea mono"
            rows="2"
            placeholder="例如 ZhangSan"
            :disabled="!isAdmin"
          />
        </div>
      </div>

      <div class="alert-checks">
        <label class="check-tile">
          <input v-model="form.alert_pan_auth" type="checkbox" :disabled="!isAdmin" />
          <span>115 登录异常与限流保护（同类告警间隔 30 分钟）</span>
        </label>
        <label class="check-tile">
          <input v-model="form.alert_playback_fail" type="checkbox" :disabled="!isAdmin" />
          <span>302 播放直链连续 3 次签发失败告警</span>
        </label>
        <label class="check-tile">
          <input v-model="form.alert_organize_fail" type="checkbox" :disabled="!isAdmin" />
          <span>媒体整理失败与 TMDB 匹配待确认</span>
        </label>
        <label class="check-tile">
          <input v-model="form.notify_ingest_done" type="checkbox" :disabled="!isAdmin" />
          <span>追更提交、转交 qB 和媒体入库完成</span>
        </label>
        <label class="check-tile">
          <input v-model="form.alert_download_fail" type="checkbox" :disabled="!isAdmin" />
          <span>115 离线、qB 下载及上传失败</span>
        </label>
        <label class="check-tile">
          <input v-model="form.notify_qb_download_done" type="checkbox" :disabled="!isAdmin" />
          <span>qB 下载完成（默认关闭）</span>
        </label>
        <label class="check-tile">
          <input v-model="form.notify_qb_upload_done" type="checkbox" :disabled="!isAdmin" />
          <span>qB 已回传 115（默认关闭）</span>
        </label>
      </div>

      <div class="cmd-tips">
        <strong>企微对话框内置指令速查：</strong>
        <span><code class="mono">magnet:/ed2k://</code> 直接提交 115 离线下载</span>
        <span><code class="mono">/状态</code> 查 115 凭证、媒体库与 302 概览</span>
        <span><code class="mono">/追更</code> 查分享追更订阅状态</span>
        <span><code class="mono">1</code>~<code class="mono">5</code> 或 <code class="mono">确认 1</code> 确认候选，有多项待匹配时按消息中的任务编号回复</span>
        <span><code class="mono">/帮助</code> 查看全部指令</span>
      </div>
    </section>

    <!-- Multi-WeCom Extra Applications (Independent CorpID supported, with CMS Menu Protection) -->
    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title">扩展企业微信应用（支持跨企业不同 CorpID · 自动保护 CMS 原有菜单）</h3>
          <p class="card-desc">
            统一管理接入的外部企业微信应用（如 Cloud Media Sync 企微转发、独立通知企微）。CMS 转发与纯推送应用**强制锁定禁止同步自定义菜单**，绝不会覆盖 CMS 已有的底部菜单。
          </p>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-sm" :disabled="!isAdmin" @click="addExtraApp('cms_forward')">
            <Plus :size="14" /> 添加 CMS 转发应用
          </button>
          <button type="button" class="btn btn-sm" :disabled="!isAdmin" @click="addExtraApp('push_only')">
            <Plus :size="14" /> 添加推送/回调应用
          </button>
        </div>
      </div>

      <div v-if="extraApps.length" class="extra-apps-list">
        <article v-for="(app, idx) in extraApps" :key="app.id" class="extra-app-card">
          <div class="extra-app-head">
            <div class="extra-app-title">
              <strong>{{ app.name || app.id }}</strong>
              <span class="chip mono">{{ app.id }}</span>
              <span v-if="app.mode === 'cms_forward'" class="chip ok-chip">CMS 加密转发（兼容 V2）</span>
              <span v-else-if="app.mode === 'bidirectional'" class="chip accent">独立双向回调</span>
              <span v-else class="chip">纯推送通道</span>
              <span v-if="app.mode !== 'bidirectional' || app.disable_menu_sync" class="chip warn-chip" title="后端与前端均已锁定禁止向此应用推送或删除自定义菜单">
                <Lock :size="11" /> 已禁同步菜单（保护原有菜单）
              </span>
            </div>
            <div class="page-actions">
              <button
                v-if="app.mode === 'cms_forward'"
                type="button"
                class="btn btn-sm"
                :disabled="!isAdmin || app.testing"
                @click="testExtraCMS(app)"
              >
                <Wifi :size="13" /> {{ app.testing ? '检测中…' : '测试 CMS 连通' }}
              </button>
              <button
                v-else
                type="button"
                class="btn btn-sm"
                :disabled="!isAdmin || app.testing"
                @click="sendExtraTestAlert(app)"
              >
                <BellRing :size="13" /> {{ app.testing ? '发送中…' : '发送测试消息' }}
              </button>
              <button
                type="button"
                class="switch"
                :class="{ on: app.enabled }"
                role="switch"
                :aria-checked="app.enabled"
                :title="app.enabled ? '停用该应用' : '启用该应用'"
                :disabled="!isAdmin"
                @click="app.enabled = !app.enabled"
              />
              <button
                type="button"
                class="btn btn-danger btn-sm btn-icon"
                title="删除该扩展应用"
                :disabled="!isAdmin"
                @click="removeExtraApp(idx)"
              >
                <Trash2 :size="13" />
              </button>
            </div>
          </div>

          <div class="extra-mode-bar">
            <span class="field-label" style="margin: 0">接入模式：</span>
            <button
              type="button"
              class="btn btn-sm"
              :class="app.mode === 'cms_forward' ? 'btn-primary' : ''"
              :disabled="!isAdmin"
              @click="setExtraMode(app, 'cms_forward')"
            >
              CMS 企微加密转发（禁菜单）
            </button>
            <button
              type="button"
              class="btn btn-sm"
              :class="app.mode === 'push_only' ? 'btn-primary' : ''"
              :disabled="!isAdmin"
              @click="setExtraMode(app, 'push_only')"
            >
              纯推送通道（禁菜单）
            </button>
            <button
              type="button"
              class="btn btn-sm"
              :class="app.mode === 'bidirectional' ? 'btn-primary' : ''"
              :disabled="!isAdmin"
              @click="setExtraMode(app, 'bidirectional')"
            >
              独立双向回调
            </button>
            <span v-if="app.cmsStatusText" class="chip" :class="app.cmsStatusOk ? 'ok-chip' : 'warn-chip'">
              {{ app.cmsStatusText }}
            </span>
          </div>

          <!-- CMS Encrypted Forward Mode (V2 Compatible, Menu Sync Permanently Locked Off) -->
          <template v-if="app.mode === 'cms_forward'">
            <div class="cms-lock-note">
              <Lock :size="13" />
              <span>
                此应用通过企微 AES-256-CBC 加密报文将 115 链接直接投递到 CMS 接收接口（与「聚合搜索与追更」中的 CMS 配置自动双向同步）。<strong>自定义菜单同步已永久锁定禁用</strong>，绝不修改 CMS 现有的企微菜单。
              </span>
            </div>

            <div class="form-grid">
              <div class="field">
                <label class="field-label">应用备注名称</label>
                <input v-model="app.name" type="text" class="input" placeholder="Cloud Media Sync" :disabled="!isAdmin" />
              </div>
              <div class="field">
                <label class="field-label">CMS 企业微信 CorpID（WECOM_CORP_ID）</label>
                <input v-model="app.corp_id" type="text" class="input mono" placeholder="wwxxxxxxxxxxxxxxxx" :disabled="!isAdmin" />
              </div>
              <div class="field full">
                <label class="field-label">CMS 企微转发地址（FORWARD_URL）</label>
                <input v-model="app.forward_url" type="url" class="input mono" placeholder="http://qise.vip:9527/api/wx/message?source=wx" :disabled="!isAdmin" />
              </div>
              <div class="field">
                <label class="field-label">
                  CMS 企微签名 Token（WECOM_TOKEN）
                  <span v-if="app.savedSecrets.token" class="chip accent" style="margin-left: 6px">已保存</span>
                </label>
                <input
                  v-model="app.token"
                  type="password"
                  class="input mono"
                  :placeholder="app.savedSecrets.token ? '留空保持已保存 Token' : '粘贴 CMS 企微回调 Token'"
                  :disabled="!isAdmin"
                />
              </div>
              <div class="field">
                <label class="field-label">
                  CMS 企微 EncodingAESKey（43 位）
                  <span v-if="app.savedSecrets.encoding_aes_key" class="chip accent" style="margin-left: 6px">已保存</span>
                </label>
                <input
                  v-model="app.encoding_aes_key"
                  type="password"
                  class="input mono"
                  :placeholder="app.savedSecrets.encoding_aes_key ? '留空保持已保存密钥' : '粘贴 43 位 EncodingAESKey'"
                  :disabled="!isAdmin"
                />
              </div>
            </div>

            <div style="margin-top: 10px">
              <button type="button" class="btn btn-sm" @click="app.showOptionalPush = !app.showOptionalPush">
                {{ app.showOptionalPush ? '收起可选手机推送凭证（AgentID / Secret）' : '可选：同时填 AgentID / Secret 以支持“推企微”到手机' }}
              </button>
              <div v-if="app.showOptionalPush" class="form-grid" style="margin-top: 10px">
                <div class="field">
                  <label class="field-label">应用 AgentID（选填，不填不影响一键转存 CMS）</label>
                  <input v-model="app.agent_id" type="text" class="input mono" placeholder="选填" :disabled="!isAdmin" />
                </div>
                <div class="field">
                  <label class="field-label">
                    应用 Secret（选填）
                    <span v-if="app.savedSecrets.secret" class="chip accent" style="margin-left: 6px">已保存</span>
                  </label>
                  <input
                    v-model="app.secret"
                    type="password"
                    class="input mono"
                    :placeholder="app.savedSecrets.secret ? '留空保持已保存 Secret' : '选填'"
                    :disabled="!isAdmin"
                  />
                </div>
                <div class="field full">
                  <label class="field-label">手机消息接收人 UserID（选填，留空发 @all）</label>
                  <input v-model="app.alert_users_text" type="text" class="input mono" placeholder="留空发给 @all" :disabled="!isAdmin" />
                </div>
              </div>
            </div>
          </template>

          <!-- Standard Push-Only or Bidirectional Mode -->
          <template v-else>
            <div class="form-grid">
              <div class="field">
                <label class="field-label">应用备注名称</label>
                <input v-model="app.name" type="text" class="input" placeholder="例如 家庭通知企微" :disabled="!isAdmin" />
              </div>
              <div class="field">
                <label class="field-label">独立企业 ID（CorpID）</label>
                <input v-model="app.corp_id" type="text" class="input mono" placeholder="wwxxxxxxxxxxxxxxxx" :disabled="!isAdmin" />
              </div>
              <div class="field">
                <label class="field-label">应用 AgentID</label>
                <input v-model="app.agent_id" type="text" class="input mono" placeholder="1000002" :disabled="!isAdmin" />
              </div>
              <div class="field">
                <label class="field-label">
                  应用 Secret
                  <span v-if="app.savedSecrets.secret" class="chip accent" style="margin-left: 6px">已保存</span>
                </label>
                <input
                  v-model="app.secret"
                  type="password"
                  class="input mono"
                  :placeholder="app.savedSecrets.secret ? '留空保持已保存 Secret' : '粘贴该应用 Secret'"
                  :disabled="!isAdmin"
                />
              </div>
              <div class="field full">
                <label class="field-label">推送接收成员 UserID（每行或逗号分隔；留空默认发给 @all）</label>
                <input
                  v-model="app.alert_users_text"
                  type="text"
                  class="input mono"
                  placeholder="例如 ZhangSan（留空发给应用可见范围全员 @all）"
                  :disabled="!isAdmin"
                />
              </div>
            </div>

            <div class="extra-sub-label">自动推送订阅（默认全部关闭，仅在搜索页手动点击「推企微」；按需勾选自动转发）：</div>
            <div class="alert-checks" style="margin-bottom: 12px">
              <label class="check-tile">
                <input v-model="app.notify_ingest_done" type="checkbox" :disabled="!isAdmin" />
                <span>追更提交、转交 qB 和媒体入库完成</span>
              </label>
              <label class="check-tile">
                <input v-model="app.alert_download_fail" type="checkbox" :disabled="!isAdmin" />
                <span>115 离线、qB 下载及上传失败</span>
              </label>
              <label class="check-tile">
                <input v-model="app.notify_qb_download_done" type="checkbox" :disabled="!isAdmin" />
                <span>qB 下载完成（默认关闭）</span>
              </label>
              <label class="check-tile">
                <input v-model="app.notify_qb_upload_done" type="checkbox" :disabled="!isAdmin" />
                <span>qB 已回传 115（默认关闭）</span>
              </label>
              <label class="check-tile">
                <input v-model="app.alert_organize_fail" type="checkbox" :disabled="!isAdmin" />
                <span>媒体整理失败与待确认告警</span>
              </label>
              <label class="check-tile">
                <input v-model="app.alert_pan_auth" type="checkbox" :disabled="!isAdmin" />
                <span>115 登录异常与限流保护</span>
              </label>
              <label class="check-tile">
                <input v-model="app.alert_playback_fail" type="checkbox" :disabled="!isAdmin" />
                <span>302 播放失败告警</span>
              </label>
            </div>

            <div v-if="app.mode === 'bidirectional'" class="extra-cb-box">
              <div class="switch-row" style="margin-bottom: 10px">
                <div class="switch-copy">
                  <strong>保护原有自定义菜单（禁止向该应用同步菜单）</strong>
                  <small>建议保持开启，防止误操作覆盖该企业微信应用已配置的底部菜单。</small>
                </div>
                <button
                  type="button"
                  class="switch"
                  :class="{ on: app.disable_menu_sync }"
                  role="switch"
                  :aria-checked="app.disable_menu_sync"
                  :disabled="!isAdmin"
                  @click="app.disable_menu_sync = !app.disable_menu_sync"
                />
              </div>

              <div class="form-grid">
                <div class="field">
                  <label class="field-label">
                    回调 Token
                    <span v-if="app.savedSecrets.token" class="chip accent" style="margin-left: 6px">已保存</span>
                  </label>
                  <input
                    v-model="app.token"
                    type="password"
                    class="input mono"
                    :placeholder="app.savedSecrets.token ? '留空保持已保存 Token' : '接收消息配置 Token'"
                    :disabled="!isAdmin"
                  />
                </div>
                <div class="field">
                  <label class="field-label">
                    EncodingAESKey
                    <span v-if="app.savedSecrets.encoding_aes_key" class="chip accent" style="margin-left: 6px">已保存</span>
                  </label>
                  <input
                    v-model="app.encoding_aes_key"
                    type="password"
                    class="input mono"
                    :placeholder="app.savedSecrets.encoding_aes_key ? '留空保持已保存密钥' : '43 位 EncodingAESKey'"
                    :disabled="!isAdmin"
                  />
                </div>
                <div class="field">
                  <label class="field-label">公网回调基础地址（留空则沿用主应用地址）</label>
                  <input
                    v-model="app.callback_base_url"
                    type="url"
                    class="input mono"
                    placeholder="留空沿用主应用公网地址"
                    :disabled="!isAdmin"
                  />
                </div>
                <div class="field">
                  <label class="field-label">
                    回调路径保护令牌
                    <span v-if="app.savedSecrets.callback_access_token" class="chip accent" style="margin-left: 6px">已保存</span>
                  </label>
                  <div class="input-group">
                    <input
                      v-model="app.callback_access_token"
                      type="password"
                      class="input mono"
                      :placeholder="app.savedSecrets.callback_access_token ? '留空保持已保存令牌' : '点击右侧生成 64 位随机令牌'"
                      :disabled="!isAdmin"
                    />
                    <button type="button" class="btn btn-sm" :disabled="!isAdmin" @click="generateExtraCallbackToken(app)">
                      <Sparkles :size="13" /> 随机生成
                    </button>
                  </div>
                </div>
                <div class="field full">
                  <label class="field-label">允许触发指令的成员白名单（每行或空格分隔，留空不限）</label>
                  <input v-model="app.allow_users_text" type="text" class="input mono" placeholder="留空表示允许应用可见范围全部成员" :disabled="!isAdmin" />
                </div>
              </div>

              <div class="callback-box" style="margin-top: 10px">
                <div class="toolbar">
                  <strong style="font-size: 12.5px">独立回调地址（保存后可查看：/callbacks/wecom/{{ app.id }}）</strong>
                  <div class="page-actions">
                    <button type="button" class="btn btn-sm" :disabled="!isAdmin || app.revealing" @click="toggleRevealExtraCallbackURL(app)">
                      <EyeOff v-if="app.revealedURL" :size="13" />
                      <Eye v-else :size="13" />
                      {{ app.revealedURL ? '隐藏' : app.revealing ? '读取中…' : '显示回调地址' }}
                    </button>
                    <button v-if="app.revealedURL" type="button" class="btn btn-sm btn-primary" @click="copyExtraCallbackURL(app)">
                      <Copy :size="13" /> 复制
                    </button>
                    <button
                      v-if="!app.disable_menu_sync"
                      type="button"
                      class="btn btn-sm"
                      :disabled="!isAdmin || app.syncingMenu"
                      @click="syncExtraMenu(app)"
                    >
                      <MenuSquare :size="13" /> {{ app.syncingMenu ? '同步中…' : '同步菜单' }}
                    </button>
                  </div>
                </div>
                <div v-if="app.revealedURL" class="revealed-url mono">{{ app.revealedURL }}</div>
              </div>
            </div>
          </template>
        </article>
      </div>
      <div v-else class="empty-extra">
        尚未添加扩展企业微信应用。点击右上角按钮可接入 Cloud Media Sync 企微转发或其他独立企业微信应用。
      </div>

      <div class="toolbar" style="margin-top: 16px; justify-content: flex-end">
        <button type="button" class="btn btn-primary" :disabled="!isAdmin || saving" @click="save">
          <Check :size="15" /> {{ saving ? '保存中…' : '保存全部企业微信设置' }}
        </button>
      </div>
    </section>

    <div v-if="!isAdmin" class="callout warn">
      <ShieldAlert :size="16" />
      <span>仅管理员可查看回调地址、保存配置或同步企业微信菜单。</span>
    </div>
  </div>
</template>

<style scoped>
.settings-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.callback-box {
  padding: 13px 15px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.revealed-url {
  padding: 9px 11px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--accent-border);
  background: var(--accent-soft);
  color: var(--text-primary);
  font-size: 12px;
  word-break: break-all;
}

.menu-checks {
  margin-top: 12px;
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}

.alert-checks {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}

.cmd-tips {
  margin-top: 14px;
  padding: 11px 13px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  display: flex;
  flex-wrap: wrap;
  gap: 8px 14px;
  font-size: 12px;
  color: var(--text-secondary);
}

.cmd-tips strong {
  color: var(--text-primary);
}

.check-tile {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 12px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
}

.extra-apps-list {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.extra-app-card {
  padding: 14px 16px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.extra-app-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  margin-bottom: 12px;
  padding-bottom: 10px;
  border-bottom: 1px solid var(--border-subtle);
}

.extra-app-title {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  font-size: 14px;
}

.extra-sub-label {
  margin: 12px 0 8px;
  font-size: 12px;
  color: var(--text-secondary);
}

.extra-mode-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 12px;
}

.cms-lock-note {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  margin-bottom: 12px;
  padding: 10px 12px;
  border-radius: var(--radius-sm);
  border: 1px solid rgba(245, 158, 11, 0.35);
  background: rgba(245, 158, 11, 0.08);
  color: var(--text-primary);
  font-size: 12.5px;
  line-height: 1.5;
}

.ok-chip {
  background: rgba(16, 185, 129, 0.14);
  color: #10b981;
  border-color: rgba(16, 185, 129, 0.28);
}

.warn-chip {
  background: rgba(245, 158, 11, 0.14);
  color: #d97706;
  border-color: rgba(245, 158, 11, 0.28);
}

.extra-cb-box {
  padding: 12px;
  border-radius: var(--radius-sm);
  border: 1px dashed var(--border-subtle);
  background: var(--bg-surface);
}

.empty-extra {
  padding: 16px;
  border-radius: var(--radius-sm);
  border: 1px dashed var(--border-subtle);
  text-align: center;
  font-size: 13px;
  color: var(--text-muted);
}

@media (max-width: 768px) {
  .menu-checks,
  .alert-checks {
    grid-template-columns: 1fr;
  }
}
</style>

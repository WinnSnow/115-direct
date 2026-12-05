<script setup lang="ts">
import {
  BellRing,
  Check,
  Copy,
  Eye,
  EyeOff,
  MenuSquare,
  RefreshCw,
  ShieldAlert,
  Sparkles,
  Wifi,
} from 'lucide-vue-next'
import { onMounted, reactive, ref, watch } from 'vue'
import { settingsApi } from '../../api/endpoints'
import type { WeComSettings } from '../../api/types'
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

    savedSecrets.secret = Boolean(res.secret)
    savedSecrets.token = Boolean(res.token)
    savedSecrets.encoding_aes_key = Boolean(res.encoding_aes_key)
    savedSecrets.callback_access_token = Boolean(res.callback_access_token)
    form.secret = ''
    form.token = ''
    form.encoding_aes_key = ''
    form.callback_access_token = ''
    revealedURL.value = ''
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
            <strong>启用应用底部自定义菜单</strong>
            <small>保存配置后点击右上角“同步企业微信菜单”推送至客户端。</small>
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
          <p class="card-desc">异常事件自动防刷屏冷却推送到企业微信；手机端可直接发指令查状态或回复编号确认 TMDB 歧义匹配。</p>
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
          <span>115 账号凭证失效 / 掉线告警（30 分钟防刷屏冷却）</span>
        </label>
        <label class="check-tile">
          <input v-model="form.alert_playback_fail" type="checkbox" :disabled="!isAdmin" />
          <span>302 播放直链连续 3 次签发失败告警</span>
        </label>
        <label class="check-tile">
          <input v-model="form.alert_organize_fail" type="checkbox" :disabled="!isAdmin" />
          <span>媒体整理失败 &amp; TMDB 歧义待确认推送（带 1~5 候选编号）</span>
        </label>
        <label class="check-tile">
          <input v-model="form.notify_ingest_done" type="checkbox" :disabled="!isAdmin" />
          <span>追更新集发现与网页端新片入库完成通知</span>
        </label>
      </div>

      <div class="cmd-tips">
        <strong>企微对话框内置指令速查：</strong>
        <span><code class="mono">magnet:/ed2k://</code> 直接提交 115 离线下载</span>
        <span><code class="mono">/状态</code> 查 115 凭证、媒体库与 302 概览</span>
        <span><code class="mono">/追更</code> 查分享追更订阅状态</span>
        <span><code class="mono">1</code>~<code class="mono">5</code> 或 <code class="mono">确认 1</code> 直接确认最新待匹配影片的 TMDB 候选</span>
        <span><code class="mono">/帮助</code> 查看全部指令</span>
      </div>

      <div class="toolbar" style="margin-top: 16px; justify-content: flex-end">
        <button type="button" class="btn btn-primary" :disabled="!isAdmin || saving" @click="save">
          <Check :size="15" /> {{ saving ? '保存中…' : '保存企业微信设置' }}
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

@media (max-width: 768px) {
  .menu-checks,
  .alert-checks {
    grid-template-columns: 1fr;
  }
}
</style>

<script setup lang="ts">
import { Check, KeyRound, ListVideo, MonitorPlay, RadioTower, RefreshCw, Settings, Tv } from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import { ApiError } from '../api/client'
import { tvboxApi, type ApplyChange, type Overview, type TVBoxSettings } from '../api/tvbox'
import StatusBadge from '../components/StatusBadge.vue'
import { navigateTo, route } from '../router'
import { canWrite, isAdmin, pushToast, reportError } from '../stores/app'
import ClientLinks from './sources/ClientLinks.vue'
import LiveChannels from './sources/LiveChannels.vue'
import SourceSubscriptions from './sources/SourceSubscriptions.vue'

const tabs = [
  { id: '', name: '订阅管理', icon: ListVideo },
  { id: 'live', name: '电视直播', icon: Tv },
  { id: 'clients', name: '客户端接入', icon: MonitorPlay },
  { id: 'settings', name: '服务设置', icon: Settings },
]
const data = ref<Overview>()
const draft = ref<TVBoxSettings>()
const error = ref('')
const busy = ref(false)
const locked = computed(() => !canWrite.value || busy.value)
const enabledSources = computed(() => data.value?.sources.filter(item => item.enabled) || [])

function settingsForm(settings: TVBoxSettings) {
  const form = { ...settings }
  if (settings.mov) {
    form.mov = { ...settings.mov, policy: { ...settings.mov.policy } }
  }
  if (!settings.enabled) {
    try {
      const u = new URL(form.base_url || 'http://127.0.0.1:9096')
      if (['localhost', '127.0.0.1', '[::1]'].includes(u.hostname)) {
        u.hostname = window.location.hostname
        form.base_url = u.toString().replace(/\/$/, '')
      }
    } catch { /* Leave invalid deployment defaults visible for correction. */ }
  }
  return form
}

async function load() {
  if (!isAdmin.value) return
  error.value = ''
  try {
    data.value = await tvboxApi.view()
    draft.value = settingsForm(data.value.settings)
  } catch (err) {
    error.value = err instanceof Error ? err.message : '读取影视源失败'
  }
}

const change: ApplyChange = async (label, save) => {
  if (locked.value) return false
  busy.value = true
  const revision = data.value?.mov?.revision
  try {
    const updated = await save().catch(err => {
      if (!(err instanceof ApiError) || err.code !== 'mov_confirm_empty' || !revision) throw err
      if (confirm(err.message)) return save(revision)
    })
    if (!updated) return false
    data.value = updated
    pushToast(label, 'ok')
    return true
  } catch (err) {
    if (err instanceof ApiError && err.code === 'mov_confirm_empty') {
      pushToast('MOV 目录已变化，请核对最新内容后再操作', 'warn')
    } else reportError(err)
    // The source may now have a last-error record even when the old snapshot is still served.
    try { data.value = await tvboxApi.view() } catch { /* retain the last view */ }
    return false
  } finally { busy.value = false }
}

async function saveSettings() {
  if (!draft.value) return
  const opts = { ...draft.value }
  if (await change('影视源设置已保存', () => tvboxApi.saveSettings(opts))) {
    draft.value = settingsForm(data.value!.settings)
    if (opts.enabled && (enabledSources.value.length || opts.mov?.enabled)) navigateTo('sources', 'clients')
  }
}

function rotate() {
  if (confirm('重置后，TVBox、通用直播和 Jellyfin 直播的旧订阅链接将立即失效。MOV 统一订阅不受影响。确定重置吗？')) {
    void change('令牌已重置，请重新复制客户端地址', tvboxApi.rotate)
  }
}
function rotateMOV() {
  if (confirm('只重置 MOV 令牌？原 MOV 链接会立即失效，手机和平板需要粘贴新链接。其他订阅不受影响。')) {
    void change('MOV 令牌已重置，请在「客户端接入」复制新链接', tvboxApi.rotateMOV)
  }
}
onMounted(load)
</script>

<template>
  <div v-if="!isAdmin" class="empty-state">仅管理员可管理影视源</div>
  <div v-else class="page-stack">
    <section class="module-hero tone-indigo">
      <div class="module-hero-row">
        <div class="module-hero-brand">
          <span class="module-emblem indigo"><RadioTower :size="20" /></span>
          <div class="module-hero-copy">
            <h1 class="module-hero-title">影视源</h1>
            <p class="module-hero-sub">统一管理 TVBox 订阅和电视直播。只分发配置与清单，播放由客户端直接访问上游。</p>
          </div>
        </div>
        <div v-if="data" class="page-actions">
          <RefreshCw v-if="busy" class="spin" :size="15" />
          <StatusBadge :tone="data.settings.enabled ? 'ok' : 'neutral'" :label="data.settings.enabled ? '分发已开启' : '分发已关闭'" />
        </div>
      </div>
      <div class="tab-bar" role="tablist" aria-label="影视源分类">
        <button v-for="tab in tabs" :key="tab.id" type="button" role="tab" class="tab-btn" :class="{ active: route.sub === tab.id }"
          :aria-selected="route.sub === tab.id" @click="navigateTo('sources', tab.id)">
          <component :is="tab.icon" :size="14" />{{ tab.name }}
        </button>
      </div>
    </section>

    <section v-if="error" class="card empty-state">{{ error }}<button class="btn" @click="load">重试</button></section>
    <div v-else-if="!data || !draft" class="empty-state"><RefreshCw :size="18" class="spin" /> 正在读取订阅…</div>
    <template v-else>
      <div v-if="!data.settings.enabled && route.sub !== 'settings'" class="callout setup">
        <span>可先导入并检查订阅，再开启分发。关闭时不对客户端提供任何订阅。</span>
        <button class="btn btn-sm" @click="navigateTo('sources', 'settings')">设置访问地址</button>
      </div>
      <SourceSubscriptions v-if="!route.sub" :data="data" :locked="locked" :change="change" />
      <LiveChannels v-else-if="route.sub === 'live'" :data="data" :locked="locked" :change="change" />
      <ClientLinks v-else-if="route.sub === 'clients'" :data="data" />
      <template v-else>
        <form class="card" @submit.prevent="saveSettings">
          <div class="card-header">
            <div>
              <h2 class="card-title">订阅分发</h2>
              <p class="card-desc">与 Jellyfin 共用播放网关端口，独立鉴权。无需配置 115 或 Jellyfin。</p>
            </div>
          </div>
          <div class="form-grid">
            <div class="switch-row full">
              <div class="switch-copy">
                <strong>启用影视源服务</strong>
                <small>关闭后停止分发和自动更新，保留已保存的订阅。</small>
              </div>
              <button type="button" class="switch" :class="{ on: draft.enabled }" role="switch" :aria-checked="draft.enabled"
                aria-label="启用影视源服务" :disabled="locked" @click="draft.enabled = !draft.enabled"></button>
            </div>
            <label class="field">
              <span class="field-label">客户端可访问的网关地址</span>
              <input v-model.trim="draft.base_url" class="input" type="url" placeholder="http://服务器地址:9096" :required="draft.enabled" :disabled="locked" />
              <span class="field-help">填电视能访问的根地址，使用 Docker 时填写宿主机映射端口，不要加 /tvbox。</span>
            </label>
            <label class="field">
              <span class="field-label">自动更新间隔（小时）</span>
              <input v-model.number="draft.refresh_hours" class="input" type="number" step="1" min="0" max="720" required :disabled="locked" />
              <span class="field-help">0 表示仅手动更新。更新失败时继续分发上次成功的配置。</span>
            </label>
            <div v-if="draft.mov" class="switch-row full">
              <div class="switch-copy">
                <strong>启用 MOV 统一订阅</strong>
                <small>手机和平板只需绑定一次，刷新即可同步站点和频道。需同时开启影视源服务。</small>
              </div>
              <button type="button" class="switch" :class="{ on: draft.mov.enabled }" role="switch" :aria-checked="draft.mov.enabled"
                aria-label="启用 MOV 统一订阅" :disabled="locked" @click="draft.mov.enabled = !draft.mov.enabled"></button>
            </div>
            <template v-if="draft.mov?.enabled">
              <label class="field">
                <span class="field-label">MOV 资源站名称</span>
                <input v-model.trim="draft.mov.name" class="input" placeholder="家庭资源站" maxlength="64" :disabled="locked" />
                <span class="field-help">显示在 MOV 中。改名、排序或筛选不会更换订阅链接。</span>
              </label>
              <label class="field">
                <span class="field-label">MOV 专用 HTTPS 网关</span>
                <input v-model.trim="draft.mov.base_url" class="input" type="url" placeholder="https://网关主机:端口" maxlength="512"
                  :required="draft.enabled && !/^https:\/\//i.test(draft.base_url)" :disabled="locked" />
                <span class="field-help">已使用可信 HTTPS 根地址时可留空。这里的地址只用于 MOV，不会自动配置证书。</span>
              </label>
              <details class="full mov-policy">
                <summary>高级策略</summary>
                <div class="form-grid">
                  <div class="switch-row full">
                    <div class="switch-copy">
                      <strong>允许自动换源</strong>
                      <small>由客户端按同频道或同片同集判断，仅在可用候选之间切换。</small>
                    </div>
                    <button type="button" class="switch" :class="{ on: draft.mov.policy.autoSwitch }" role="switch"
                      :aria-checked="draft.mov.policy.autoSwitch" aria-label="允许自动换源" :disabled="locked"
                      @click="draft.mov.policy.autoSwitch = !draft.mov.policy.autoSwitch"></button>
                  </div>
                  <label class="field">
                    <span class="field-label">并发搜索站点数（1–4）</span>
                    <input v-model.number="draft.mov.policy.searchParallelism" class="input" type="number" step="1" min="1" max="4" required :disabled="locked" />
                  </label>
                  <label class="field">
                    <span class="field-label">播放候选上限（1–3，含首条）</span>
                    <input v-model.number="draft.mov.policy.maxAttempts" class="input" type="number" step="1" min="1" max="3" required :disabled="locked" />
                  </label>
                </div>
              </details>
            </template>
          </div>
          <div class="save-row"><button type="submit" class="btn btn-primary" :disabled="locked"><Check :size="15" />保存设置</button></div>
        </form>
        <section class="card">
          <div class="card-header token">
            <div><h2 class="card-title">订阅令牌</h2><p class="card-desc">用于 TVBox、通用直播和 Jellyfin 直播。重置不影响 MOV，已下载的上游地址仍可能有效。</p></div>
            <button class="btn btn-danger" :disabled="locked || !data.settings.enabled" @click="rotate"><KeyRound :size="15" />重置令牌</button>
          </div>
          <div v-if="data.settings.mov?.enabled" class="card-header token">
            <div><h2 class="card-title">MOV 独立令牌</h2><p class="card-desc">仅用于 MOV 清单和可用的节目表。停用再开启不会更换令牌。</p></div>
            <button class="btn btn-danger" :disabled="locked || !data.settings.enabled" @click="rotateMOV"><KeyRound :size="15" />重置 MOV 令牌</button>
          </div>
        </section>
      </template>
    </template>
  </div>
</template>

<style scoped>
.tab-bar { align-self: flex-start; }
.setup { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 10px; }
.full { grid-column: 1 / -1; }
.save-row { display: flex; justify-content: flex-end; margin-top: 18px; }
.token { align-items: center; margin-bottom: 0; flex-wrap: wrap; }
.token + .token { margin-top: 16px; padding-top: 16px; border-top: 1px solid var(--border-subtle); }
.mov-policy summary { cursor: pointer; color: var(--text-secondary); font-size: 13px; }
.mov-policy[open] summary { margin-bottom: 14px; }
@media (max-width: 550px) {
  .tab-bar { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); width: 100%; }
  .tab-btn { justify-content: center; padding: 0 6px; }
}
</style>

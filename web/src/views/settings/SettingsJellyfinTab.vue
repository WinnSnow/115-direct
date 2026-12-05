<script setup lang="ts">
import { Check, ChevronDown, PlayCircle, RefreshCw, ShieldAlert, Wifi } from 'lucide-vue-next'
import { computed, onMounted, reactive, ref } from 'vue'
import { settingsApi } from '../../api/endpoints'
import type { DirectorySettings, JellyfinSettings, PlaybackSettings } from '../../api/types'
import { isAdmin, pushToast, reportError } from '../../stores/app'

const jf = reactive<JellyfinSettings>({
  url: '',
  api_key: '',
  protocol: 'http',
  host: '',
  port: 8096,
  base_path: '',
})
const hasSavedApiKey = ref(false)
const clearApiKey = ref(false)

const playback = reactive<PlaybackSettings>({
  public_url: '',
  check_link: false,
  prefetch_next: true,
  probe_interval_ms: 800,
})

const dirCache = reactive<DirectorySettings>({
  inbox_cid: '',
  library_cid: '',
  strm_path: '',
  pending_path: '',
  gateway_url: '',
  playback_port: 8097,
})

const loading = ref(false)
const savingJF = ref(false)
const testingJF = ref(false)
const testResult = ref<string>('')
const savingPlayback = ref(false)
const savingGateway = ref(false)

const previewJellyfinURL = computed(() => {
  if (jf.url.trim()) return jf.url.trim()
  if (!jf.host.trim()) return '未填写主机地址'
  const base = jf.base_path.trim() ? `/${jf.base_path.trim().replace(/^\/+|\/+$/g, '')}` : ''
  const portPart = jf.port ? `:${jf.port}` : ''
  return `${jf.protocol || 'http'}://${jf.host.trim()}${portPart}${base}`
})

async function load() {
  loading.value = true
  try {
    const [jRes, pRes, dRes] = await Promise.all([
      settingsApi.getJellyfin(),
      settingsApi.getPlayback(),
      settingsApi.getDirectories(),
    ])
    if (jRes) {
      jf.url = jRes.url || ''
      jf.protocol = (jRes.protocol as 'http' | 'https') || 'http'
      jf.host = jRes.host || ''
      jf.port = jRes.port || 8096
      jf.base_path = jRes.base_path || ''
      hasSavedApiKey.value = jRes.api_key === '********' || Boolean(jRes.api_key)
      jf.api_key = ''
      clearApiKey.value = false
    }
    if (pRes) {
      playback.public_url = pRes.public_url || ''
      playback.check_link = Boolean(pRes.check_link)
      playback.prefetch_next = pRes.prefetch_next ?? true
      playback.probe_interval_ms = pRes.probe_interval_ms ?? 800
    }
    if (dRes) Object.assign(dirCache, dRes)
  } catch (err) {
    reportError(err, '读取 Jellyfin 与播放设置失败')
  } finally {
    loading.value = false
  }
}

async function saveJellyfin() {
  savingJF.value = true
  try {
    const payload: Record<string, unknown> = {
      url: jf.url.trim(),
      protocol: jf.protocol,
      host: jf.host.trim(),
      port: Number(jf.port) || 0,
      base_path: jf.base_path.trim(),
      api_key: clearApiKey.value ? null : jf.api_key.trim() || '********',
    }
    await settingsApi.put('jellyfin', payload)
    pushToast('Jellyfin 连接配置已保存', 'ok')
    await load()
  } catch (err) {
    reportError(err, '保存 Jellyfin 配置失败')
  } finally {
    savingJF.value = false
  }
}

async function testJellyfin() {
  testingJF.value = true
  testResult.value = ''
  try {
    const res = await settingsApi.testJellyfin()
    const serverName = String(res.ServerName || res.server_name || 'Jellyfin')
    const version = String(res.Version || res.version || '')
    testResult.value = `连接成功：${serverName}${version ? ` (${version})` : ''}`
    pushToast(testResult.value, 'ok')
  } catch (err) {
    testResult.value = err instanceof Error ? err.message : String(err)
    reportError(err, 'Jellyfin 连通性测试失败')
  } finally {
    testingJF.value = false
  }
}

async function savePlayback() {
  savingPlayback.value = true
  try {
    await settingsApi.put('playback', {
      public_url: playback.public_url.trim(),
      check_link: playback.check_link,
      prefetch_next: playback.prefetch_next ?? true,
      probe_interval_ms: Math.max(0, Math.min(10000, Number(playback.probe_interval_ms) || 0)),
    })
    pushToast('302 播放与反代设置已保存', 'ok')
  } catch (err) {
    reportError(err, '保存播放设置失败')
  } finally {
    savingPlayback.value = false
  }
}

async function saveGatewayURL() {
  savingGateway.value = true
  try {
    await settingsApi.put('directories', {
      inbox_cid: dirCache.inbox_cid,
      library_cid: dirCache.library_cid,
      strm_path: dirCache.strm_path,
      pending_path: dirCache.pending_path,
      gateway_url: dirCache.gateway_url.trim(),
    })
    pushToast('STRM 内部网关地址已更新', 'ok')
  } catch (err) {
    reportError(err, '保存 STRM 网关地址失败')
  } finally {
    savingGateway.value = false
  }
}

onMounted(() => {
  void load()
})
</script>

<template>
  <div class="settings-stack">
    <!-- Jellyfin Connection -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">Jellyfin / Emby 服务连接</h2>
          <p class="card-desc">用于整理完成后自动通知媒体库刷新，以及 302 播放代理反代上游服务。</p>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-sm" :disabled="loading" @click="load">
            <RefreshCw :size="14" :class="{ spin: loading }" /> 重新加载
          </button>
          <button type="button" class="btn btn-sm" :disabled="testingJF" @click="testJellyfin">
            <Wifi :size="14" /> {{ testingJF ? '测试中…' : '测试连接' }}
          </button>
        </div>
      </div>

      <div class="form-grid form-grid-3">
        <div class="field">
          <label class="field-label" for="jf-proto">协议</label>
          <select id="jf-proto" v-model="jf.protocol" class="select" :disabled="!isAdmin">
            <option value="http">http</option>
            <option value="https">https</option>
          </select>
        </div>
        <div class="field">
          <label class="field-label" for="jf-host">主机地址（Host / IP）</label>
          <input
            id="jf-host"
            v-model="jf.host"
            type="text"
            class="input mono"
            placeholder="例如 127.0.0.1 或 jellyfin"
            :disabled="!isAdmin"
          />
        </div>
        <div class="field">
          <label class="field-label" for="jf-port">端口</label>
          <input
            id="jf-port"
            v-model.number="jf.port"
            type="number"
            min="1"
            max="65535"
            class="input num"
            :disabled="!isAdmin"
          />
        </div>
        <div class="field">
          <label class="field-label" for="jf-base">子路径 Base Path（可选）</label>
          <input
            id="jf-base"
            v-model="jf.base_path"
            type="text"
            class="input mono"
            placeholder="例如 /jellyfin（无则留空）"
            :disabled="!isAdmin"
          />
        </div>
        <div class="field" style="grid-column: span 2">
          <label class="field-label" for="jf-url">完整地址覆盖（可选，填写后优先于上方拆字段）</label>
          <input
            id="jf-url"
            v-model="jf.url"
            type="url"
            class="input mono"
            placeholder="http://127.0.0.1:8096"
            :disabled="!isAdmin"
          />
        </div>
        <div class="field full">
          <label class="field-label" for="jf-key">
            API Key
            <span v-if="hasSavedApiKey && !clearApiKey" class="chip accent" style="margin-left: 6px">已保存</span>
          </label>
          <div class="input-group">
            <input
              id="jf-key"
              v-model="jf.api_key"
              type="password"
              class="input mono"
              :placeholder="hasSavedApiKey ? '留空保持已保存的 API Key' : '粘贴 Jellyfin 控制台生成的 API Key'"
              :disabled="!isAdmin || clearApiKey"
            />
            <button
              v-if="hasSavedApiKey"
              type="button"
              class="btn btn-sm"
              :class="clearApiKey ? 'btn-danger' : ''"
              :disabled="!isAdmin"
              @click="clearApiKey = !clearApiKey"
            >
              {{ clearApiKey ? '将清除旧 Key' : '清除已保存 Key' }}
            </button>
          </div>
          <span class="field-help">最终解析地址预览：<code class="mono">{{ previewJellyfinURL }}</code></span>
        </div>
      </div>

      <div v-if="testResult" class="callout" style="margin-top: 12px">
        <span>{{ testResult }}</span>
      </div>

      <div class="toolbar" style="margin-top: 16px; justify-content: flex-end">
        <button type="button" class="btn btn-primary" :disabled="!isAdmin || savingJF" @click="saveJellyfin">
          <Check :size="15" /> {{ savingJF ? '保存中…' : '保存 Jellyfin 设置' }}
        </button>
      </div>
    </section>

    <!-- 302 Playback & Public URL -->
    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title">302 直链播放设置</h3>
          <p class="card-desc">配置播放器客户端访问 302 代理时使用的外部地址以及直链预检策略。</p>
        </div>
      </div>

      <div class="form-grid" style="grid-template-columns: 1fr">
        <div class="field">
          <label class="field-label" for="pb-public-url">播放代理公网 / 局域网访问地址（Public URL）</label>
          <input
            id="pb-public-url"
            v-model="playback.public_url"
            type="url"
            class="input mono"
            placeholder="例如 https://play.example.com 或 http://192.168.1.10:8097（留空则自动沿用请求 Host）"
            :disabled="!isAdmin"
          />
          <span class="field-help">当服务位于 Nginx / Caddy 反向代理之后时建议填写，确保客户端 302 跳转地址与协议准确。</span>
        </div>

        <div class="switch-row">
          <div class="switch-copy">
            <strong>追剧自动预签下一集直链（Next-Episode Prefetch）</strong>
            <small>当 FramePort / Infuse 开播剧集当前集时，后台按同一客户端 UA 静默预签下一集 115 直链进缓存，连播切集零等待。</small>
          </div>
          <button
            type="button"
            class="switch"
            :class="{ on: playback.prefetch_next }"
            role="switch"
            :aria-checked="playback.prefetch_next"
            :disabled="!isAdmin"
            @click="playback.prefetch_next = !playback.prefetch_next"
          />
        </div>

        <div class="field">
          <label class="field-label" for="pb-probe-interval">Jellyfin 批量扫描（ffprobe）温和限速间隔（毫秒，0 = 不限速）</label>
          <input
            id="pb-probe-interval"
            v-model.number="playback.probe_interval_ms"
            type="number"
            min="0"
            max="10000"
            step="100"
            class="input num"
            style="max-width: 220px"
            :disabled="!isAdmin"
          />
          <span class="field-help">新入库大批 STRM 时对 Jellyfin 后台 ffprobe 探测限流（建议 600~1200 ms），防止并发扫库触发 115 频控；不影响正常看片。</span>
        </div>

        <div class="switch-row">
          <div class="switch-copy">
            <strong>播放前启用 CDN 链接预检（Check Link）</strong>
            <small>开启后会在重定向前主动验证 115 CDN 链接可用性，略微增加首帧耗时但可提前发现失效缓存。</small>
          </div>
          <button
            type="button"
            class="switch"
            :class="{ on: playback.check_link }"
            role="switch"
            :aria-checked="playback.check_link"
            :disabled="!isAdmin"
            @click="playback.check_link = !playback.check_link"
          />
        </div>
      </div>

      <div class="toolbar" style="margin-top: 16px; justify-content: flex-end">
        <button type="button" class="btn btn-primary" :disabled="!isAdmin || savingPlayback" @click="savePlayback">
          <PlayCircle :size="15" /> {{ savingPlayback ? '保存中…' : '保存播放设置' }}
        </button>
      </div>
    </section>

    <!-- Collapsible Advanced STRM Internal Gateway URL -->
    <details class="card advanced-details">
      <summary class="details-summary">
        <div>
          <strong>高级：自定义写入 STRM 的内部网关地址（Gateway URL）</strong>
          <small>仅当 Jellyfin 与 115-direct 不在同一宿主或容器网络命名空间时才需要修改。</small>
        </div>
        <ChevronDown :size="16" class="chevron" />
      </summary>
      <div class="details-body">
        <div class="field">
          <label class="field-label" for="dir-gateway-url">STRM 内部网关地址</label>
          <input
            id="dir-gateway-url"
            v-model="dirCache.gateway_url"
            type="url"
            class="input mono"
            :placeholder="`http://127.0.0.1:${dirCache.playback_port || 8097}`"
            :disabled="!isAdmin"
          />
          <span class="field-help">此地址会被直接写入新生成的 `.strm` 文件中，供 Jellyfin 读取元数据并交由 302 代理转发。</span>
        </div>
        <div class="toolbar" style="justify-content: flex-end">
          <button type="button" class="btn btn-primary btn-sm" :disabled="!isAdmin || savingGateway" @click="saveGatewayURL">
            <Check :size="14" /> {{ savingGateway ? '保存中…' : '保存内部网关地址' }}
          </button>
        </div>
      </div>
    </details>

    <div v-if="!isAdmin" class="callout warn">
      <ShieldAlert :size="16" />
      <span>仅管理员可修改 Jellyfin 与 302 播放设置。</span>
    </div>
  </div>
</template>

<style scoped>
.settings-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.advanced-details {
  padding: 0;
  overflow: hidden;
}

.details-summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 16px 20px;
  cursor: pointer;
  list-style: none;
}

.details-summary::-webkit-details-marker {
  display: none;
}

.details-summary strong {
  display: block;
  font-size: 14px;
  color: var(--text-primary);
}

.details-summary small {
  display: block;
  margin-top: 2px;
  font-size: 12px;
  color: var(--text-muted);
}

.advanced-details[open] .chevron {
  transform: rotate(180deg);
}

.chevron {
  transition: transform 0.16s ease;
  color: var(--text-secondary);
  flex-shrink: 0;
}

.details-body {
  padding: 0 20px 18px;
  border-top: 1px solid var(--border-subtle);
  padding-top: 14px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
</style>

<script setup lang="ts">
import { Check, RefreshCw, ShieldAlert, Wifi } from 'lucide-vue-next'
import { onMounted, reactive, ref } from 'vue'
import { settingsApi } from '../../api/endpoints'
import type { LoggingSettings, ProxySettings } from '../../api/types'
import StatusBadge from '../../components/StatusBadge.vue'
import { isAdmin, pushToast, reportError } from '../../stores/app'

type ProbeService = 'tmdb' | 'images' | 'pan' | 'wecom' | 'jellyfin' | 'pan_direct'

const probeServices: Array<{ id: ProbeService; label: string; desc: string }> = [
  { id: 'tmdb', label: 'TMDB API', desc: '元数据识别接口' },
  { id: 'images', label: 'TMDB 图片', desc: '海报与背景图 CDN' },
  { id: 'pan', label: '115 网盘（走代理策略）', desc: '按代理配置路由' },
  { id: 'pan_direct', label: '115 网盘（强制直连）', desc: '对比直连网络延迟' },
  { id: 'wecom', label: '企业微信 API', desc: '消息推送与菜单同步' },
  { id: 'jellyfin', label: 'Jellyfin / Emby', desc: '媒体服务器连接' },
]

const proxy = reactive<ProxySettings>({
  enabled: false,
  url: '',
  username: '',
  password: '',
  tmdb: true,
  images: true,
  pan: false,
  wecom: false,
  jellyfin: false,
  bypass_private: true,
  bypass: [],
})
const bypassText = ref('')
const hasSavedPassword = ref(false)
const clearPassword = ref(false)

const logging = reactive<LoggingSettings>({
  days: 14,
  max_entries: 10000,
  level: 'info',
  max_bytes: 52428800,
})
const logMaxMB = ref(50)

const loading = ref(false)
const savingProxy = ref(false)
const savingLog = ref(false)
const testingAll = ref(false)
const probeBusy = reactive<Record<ProbeService, boolean>>({
  tmdb: false,
  images: false,
  pan: false,
  wecom: false,
  jellyfin: false,
  pan_direct: false,
})
const probeResults = reactive<Record<ProbeService, { ok: boolean; status?: number; ms?: number; error?: string } | null>>({
  tmdb: null,
  images: null,
  pan: null,
  wecom: null,
  jellyfin: null,
  pan_direct: null,
})

async function load() {
  loading.value = true
  try {
    const [pRes, lRes] = await Promise.all([settingsApi.getProxy(), settingsApi.getLogging()])
    if (pRes) {
      proxy.enabled = Boolean(pRes.enabled)
      proxy.url = pRes.url || ''
      proxy.username = pRes.username || ''
      proxy.tmdb = pRes.tmdb ?? true
      proxy.images = pRes.images ?? true
      proxy.pan = pRes.pan ?? false
      proxy.wecom = pRes.wecom ?? false
      proxy.jellyfin = pRes.jellyfin ?? false
      proxy.bypass_private = pRes.bypass_private ?? true
      proxy.bypass = Array.isArray(pRes.bypass) ? pRes.bypass : []
      bypassText.value = proxy.bypass.join('\n')
      hasSavedPassword.value = Boolean(pRes.password)
      proxy.password = ''
      clearPassword.value = false
    }
    if (lRes) {
      logging.days = lRes.days || 14
      logging.max_entries = lRes.max_entries || 10000
      logging.level = lRes.level || 'info'
      logging.max_bytes = lRes.max_bytes || 52428800
      logMaxMB.value = Math.max(1, Math.round(logging.max_bytes / (1024 * 1024)))
    }
  } catch (err) {
    reportError(err, '读取网络代理与日志配置失败')
  } finally {
    loading.value = false
  }
}

async function saveProxy() {
  savingProxy.value = true
  try {
    const bypass = bypassText.value
      .split(/[\r\n,]+/)
      .map(s => s.trim())
      .filter(Boolean)
    await settingsApi.put('proxy', {
      enabled: proxy.enabled,
      url: proxy.url.trim(),
      username: proxy.username.trim(),
      password: clearPassword.value ? null : proxy.password.trim() || (hasSavedPassword.value ? '********' : ''),
      tmdb: proxy.tmdb,
      images: proxy.images,
      pan: proxy.pan,
      wecom: proxy.wecom,
      jellyfin: proxy.jellyfin,
      bypass_private: proxy.bypass_private,
      bypass,
    })
    pushToast('网络代理配置已保存并即时热更新', 'ok')
    await load()
  } catch (err) {
    reportError(err, '保存网络代理配置失败')
  } finally {
    savingProxy.value = false
  }
}

async function testOne(service: ProbeService) {
  probeBusy[service] = true
  try {
    const res = await settingsApi.testProxy(service)
    probeResults[service] = { ok: res.connected, status: res.status, ms: res.elapsed_ms }
  } catch (err) {
    probeResults[service] = { ok: false, error: err instanceof Error ? err.message : String(err) }
  } finally {
    probeBusy[service] = false
  }
}

async function testAllServices() {
  testingAll.value = true
  try {
    await Promise.allSettled(probeServices.map(s => testOne(s.id)))
    pushToast('6 项网络服务连通性与延迟探测已完成', 'info')
  } finally {
    testingAll.value = false
  }
}

async function saveLogging() {
  savingLog.value = true
  try {
    await settingsApi.put('logging', {
      days: Math.max(1, Number(logging.days) || 14),
      max_entries: Math.max(100, Number(logging.max_entries) || 10000),
      level: logging.level,
      max_bytes: Math.max(1, Number(logMaxMB.value) || 50) * 1024 * 1024,
    })
    pushToast('日志保留与等级配置已保存', 'ok')
    await load()
  } catch (err) {
    reportError(err, '保存日志配置失败')
  } finally {
    savingLog.value = false
  }
}

onMounted(() => {
  void load()
})
</script>

<template>
  <div class="settings-stack">
    <!-- Proxy Config -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">网络代理与分流配置</h2>
          <p class="card-desc">支持 HTTP / HTTPS / SOCKS5 代理并按服务粒度勾选生效范围，保存后立即在所有连接池生效。</p>
        </div>
        <button type="button" class="btn btn-sm" :disabled="loading" @click="load">
          <RefreshCw :size="14" :class="{ spin: loading }" /> 重新加载
        </button>
      </div>

      <div class="switch-row" style="margin-bottom: 14px">
        <div class="switch-copy">
          <strong>启用全局出站代理</strong>
          <small>仅对下方勾选的服务生效，其余请求保持直连。</small>
        </div>
        <button
          type="button"
          class="switch"
          :class="{ on: proxy.enabled }"
          role="switch"
          :aria-checked="proxy.enabled"
          :disabled="!isAdmin"
          @click="proxy.enabled = !proxy.enabled"
        />
      </div>

      <div class="form-grid">
        <div class="field full">
          <label class="field-label" for="px-url">代理服务器地址</label>
          <input
            id="px-url"
            v-model="proxy.url"
            type="text"
            class="input mono"
            placeholder="例如 http://127.0.0.1:7890 或 socks5://127.0.0.1:7891"
            :disabled="!isAdmin"
          />
        </div>
        <div class="field">
          <label class="field-label" for="px-user">代理认证用户名（可选）</label>
          <input id="px-user" v-model="proxy.username" type="text" class="input mono" :disabled="!isAdmin" />
        </div>
        <div class="field">
          <label class="field-label" for="px-pass">
            代理认证密码（可选）
            <span v-if="hasSavedPassword && !clearPassword" class="chip accent" style="margin-left: 6px">已保存</span>
          </label>
          <div class="input-group">
            <input
              id="px-pass"
              v-model="proxy.password"
              type="password"
              class="input mono"
              :placeholder="hasSavedPassword ? '留空保持已保存密码' : '无认证留空'"
              :disabled="!isAdmin || clearPassword"
            />
            <button
              v-if="hasSavedPassword"
              type="button"
              class="btn btn-sm"
              :class="clearPassword ? 'btn-danger' : ''"
              :disabled="!isAdmin"
              @click="clearPassword = !clearPassword"
            >
              {{ clearPassword ? '将清除密码' : '清除密码' }}
            </button>
          </div>
        </div>
      </div>

      <div class="field" style="margin-top: 14px">
        <span class="field-label">按服务选择走代理的范围</span>
        <div class="scope-grid">
          <label class="check-tile">
            <input v-model="proxy.tmdb" type="checkbox" :disabled="!isAdmin" />
            <span>TMDB API</span>
          </label>
          <label class="check-tile">
            <input v-model="proxy.images" type="checkbox" :disabled="!isAdmin" />
            <span>TMDB 图片</span>
          </label>
          <label class="check-tile">
            <input v-model="proxy.pan" type="checkbox" :disabled="!isAdmin" />
            <span>115 网盘接口</span>
          </label>
          <label class="check-tile">
            <input v-model="proxy.wecom" type="checkbox" :disabled="!isAdmin" />
            <span>企业微信 API</span>
          </label>
          <label class="check-tile">
            <input v-model="proxy.jellyfin" type="checkbox" :disabled="!isAdmin" />
            <span>Jellyfin / Emby</span>
          </label>
        </div>
      </div>

      <div class="switch-row" style="margin-top: 14px">
        <div class="switch-copy">
          <strong>自动绕过内网与私有网段（IPv4 &amp; IPv6 私有/回环地址）</strong>
          <small>防止发往局域网 Jellyfin 或本机回环地址的流量被错误送入代理。</small>
        </div>
        <button
          type="button"
          class="switch"
          :class="{ on: proxy.bypass_private }"
          role="switch"
          :aria-checked="proxy.bypass_private"
          :disabled="!isAdmin"
          @click="proxy.bypass_private = !proxy.bypass_private"
        />
      </div>

      <div class="field" style="margin-top: 14px">
        <label class="field-label" for="px-bypass">自定义直连绕过名单（每行或逗号分隔域名 / IP / CIDR）</label>
        <textarea
          id="px-bypass"
          v-model="bypassText"
          class="textarea mono"
          rows="3"
          placeholder="*.local&#10;192.168.0.0/16&#10;jellyfin.internal"
          :disabled="!isAdmin"
        />
      </div>

      <div class="toolbar" style="margin-top: 16px; justify-content: flex-end">
        <button type="button" class="btn btn-primary" :disabled="!isAdmin || savingProxy" @click="saveProxy">
          <Check :size="15" /> {{ savingProxy ? '保存中…' : '保存网络代理设置' }}
        </button>
      </div>
    </section>

    <!-- 6-Service Connectivity Probe Bar -->
    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title">服务连通性与延迟实时探测</h3>
          <p class="card-desc">一键验证已保存代理策略下 6 个核心上游服务的连通状态与往返耗时（请先保存代理设置再测）。</p>
        </div>
        <button type="button" class="btn btn-sm btn-primary" :disabled="!isAdmin || testingAll" @click="testAllServices">
          <Wifi :size="14" /> {{ testingAll ? '探测中…' : '全部探测' }}
        </button>
      </div>

      <div class="probe-grid">
        <div v-for="svc in probeServices" :key="svc.id" class="probe-card">
          <div class="probe-top">
            <div>
              <strong>{{ svc.label }}</strong>
              <small>{{ svc.desc }}</small>
            </div>
            <button
              type="button"
              class="btn btn-sm"
              :disabled="!isAdmin || probeBusy[svc.id]"
              @click="testOne(svc.id)"
            >
              {{ probeBusy[svc.id] ? '探测中…' : '测试' }}
            </button>
          </div>
          <div class="probe-res">
            <template v-if="probeResults[svc.id]">
              <StatusBadge
                :tone="probeResults[svc.id]?.ok ? 'ok' : 'danger'"
                :label="probeResults[svc.id]?.ok ? `HTTP ${probeResults[svc.id]?.status}` : '不可达'"
              />
              <span v-if="probeResults[svc.id]?.ms !== undefined" class="num mono">
                {{ probeResults[svc.id]?.ms }} ms
              </span>
              <span v-else class="probe-err">{{ probeResults[svc.id]?.error }}</span>
            </template>
            <span v-else class="field-help">尚未探测</span>
          </div>
        </div>
      </div>
    </section>

    <!-- Logging Settings -->
    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title">审计日志留存与级别</h3>
          <p class="card-desc">控制运行日志写入级别以及 SQLite 审计日志的自动滚动清理上限。</p>
        </div>
      </div>

      <div class="form-grid">
        <div class="field">
          <label class="field-label" for="log-level">日志记录级别</label>
          <select id="log-level" v-model="logging.level" class="select" :disabled="!isAdmin">
            <option value="debug">debug（最详细，排障推荐）</option>
            <option value="info">info（常规运行，默认）</option>
            <option value="warning">warning（仅警告与错误）</option>
            <option value="error">error（仅错误）</option>
          </select>
        </div>
        <div class="field">
          <label class="field-label" for="log-days">最大保留天数</label>
          <input
            id="log-days"
            v-model.number="logging.days"
            type="number"
            min="1"
            max="365"
            class="input num"
            :disabled="!isAdmin"
          />
        </div>
        <div class="field">
          <label class="field-label" for="log-entries">最大保留条数</label>
          <input
            id="log-entries"
            v-model.number="logging.max_entries"
            type="number"
            min="100"
            max="500000"
            class="input num"
            :disabled="!isAdmin"
          />
        </div>
        <div class="field">
          <label class="field-label" for="log-mb">日志体积上限（MB）</label>
          <input
            id="log-mb"
            v-model.number="logMaxMB"
            type="number"
            min="1"
            max="2048"
            class="input num"
            :disabled="!isAdmin"
          />
        </div>
      </div>

      <div class="toolbar" style="margin-top: 16px; justify-content: flex-end">
        <button type="button" class="btn btn-primary" :disabled="!isAdmin || savingLog" @click="saveLogging">
          <Check :size="15" /> {{ savingLog ? '保存中…' : '保存日志配置' }}
        </button>
      </div>
    </section>

    <div v-if="!isAdmin" class="callout warn">
      <ShieldAlert :size="16" />
      <span>仅管理员可修改网络代理、发起服务探测及调整日志保留策略。</span>
    </div>
  </div>
</template>

<style scoped>
.settings-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.scope-grid {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 8px;
}

.check-tile {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 9px 11px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.probe-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}

.probe-card {
  padding: 13px 14px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.probe-top {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}

.probe-top strong {
  display: block;
  font-size: 13px;
  color: var(--text-primary);
}

.probe-top small {
  display: block;
  font-size: 11px;
  color: var(--text-muted);
  margin-top: 2px;
}

.probe-res {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  min-height: 24px;
  font-size: 12px;
}

.probe-err {
  color: var(--status-danger);
  font-size: 11px;
  word-break: break-all;
}

@media (max-width: 1024px) {
  .scope-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .probe-grid {
    grid-template-columns: 1fr;
  }
}
</style>

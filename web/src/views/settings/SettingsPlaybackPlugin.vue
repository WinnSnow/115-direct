<script setup lang="ts">
import {
  Activity, AlertCircle, ArrowRightLeft, CheckCircle2, ChevronLeft, ChevronRight,
  CircleGauge, Clock3, Database, Eraser, RefreshCw, RotateCw, Search, SlidersHorizontal, Timer, X,
} from 'lucide-vue-next'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import {
  playbackPluginApi, type PlaybackPluginStatus, type ProbeChecks, type ProbeFilter, type ProbeItem,
} from '../../api/playbackPlugin'
import { canWrite, pushToast, reportError } from '../../stores/app'
import PlaybackProbeForm from './PlaybackProbeForm.vue'

const reasons: Record<string, string> = {
  not_configured: '请先在「连接与 302」保存 Jellyfin 地址和 API Key',
  plugin_missing: 'Jellyfin 尚未安装 115 Direct Playback 插件',
  plugin_inactive: '插件未加载，请检查 Jellyfin 插件状态',
  upgrade_required: '当前版本缺少管理接口，请升级至 0.2.0.0 或更高版本',
  not_found: '未找到管理接口，请核对 Jellyfin 地址和插件版本',
  access_denied: '访问被拒绝，请检查 API Key 和管理权限',
  invalid_response: '收到的响应与插件接口不匹配',
  invalid_health: '响应与 115 Direct 健康检查不匹配',
  http_error: '服务返回异常状态', connection_failed: '连接失败，请检查网络和端口', tls_failure: 'TLS 证书校验失败',
  timeout: '请求超时', caller_cancelled: '调用方取消', encoder_cancelled: '编码器取消',
  dns_failure: '域名解析失败', no_streams_or_format: '没有获取到媒体流和封装信息',
  missing_streams: '缺少媒体流', missing_duration: '缺少有效时长', missing_video: '缺少视频轨道',
  missing_video_codec: '视频编码未知', missing_video_dimensions: '视频尺寸缺失', missing_audio: '缺少音轨',
  missing_audio_codec: '音频编码未知', invalid_input: '媒体输入异常', invalid_probe_json: '探测结果解析失败',
  io_error: '媒体读写异常', process_error: '进程启动异常', encoder_error: '编码器异常', incomplete: '媒体信息不完整',
  provider_error: 'Jellyfin 获取媒体来源失败', missing_source: '没有返回可用的媒体来源',
  invalid_media_signature: '媒体签名无效', backend_signature_invalid: '后台探测签名无效',
  backend_origin_mismatch: '来源与 Jellyfin 地址不匹配', backend_origin_unavailable: '查询 Jellyfin 地址失败',
  playback_forbidden: '没有播放权限', login_required: '需要登录', token_rejected: '登录凭据无效',
  user_authorization_unavailable: '查询播放权限失败', service_unavailable: '网关服务暂时不可用',
  media_lookup: '媒体台账中未找到文件', link_resolve: '获取 115 直链失败', link_backoff: '直链暂缓重试', cdn_probe: '直链检测失败',
  redirect_ready: '已返回直链',
}
function describe(code?: string, dns?: string) {
  const text = code ? reasons[code] || code.replace(/^http_/, 'HTTP ') : '未取得状态'
  if (!dns) return text
  if (dns === 'resolved' || dns === 'ip_literal') return text + (dns === 'resolved' ? '，网关域名可解析' : '，网关使用 IP')
  if (dns === 'timeout') return '网关 DNS 查询超时'
  return `网关域名解析异常（${dns}）· ${text}`
}

const status = ref<PlaybackPluginStatus>()
const today = computed(() => status.value?.today)
const media = computed(() => status.value?.media)
const checks = ref<ProbeChecks>()
const error = ref('')
const checking = ref(false)
const loading = ref(false)
const editing = ref(false)
const active = ref('')
const query = ref('')
const appliedQuery = ref('')
const filter = ref<ProbeFilter>('all')
const page = ref(1)
const size = 15
const pages = computed(() => Math.max(1, Math.ceil((media.value?.total || 0) / size)))
const now = ref(Date.now())
const lastUpdate = ref(0)
const writable = computed(() => canWrite.value && !!status.value?.enabled && !error.value)
const filters = computed(() => [
  { id: 'all', title: '全部记录' }, { id: 'failed', title: '探测失败', count: media.value?.failed },
  { id: 'cooling', title: '冷却中', count: media.value?.cooling }, { id: 'cached', title: '缓存记录', count: media.value?.cached },
] as const)

const metrics = computed(() => {
  const t = today.value
  if (!t) return []
  return [
    { icon: Activity, label: '今日探测', value: t.probes.toLocaleString(), detail: `两档均失败 ${t.failures} 轮` },
    { icon: Database, label: '信息复用', value: t.reuses.toLocaleString(), detail: `刷新请求 ${t.refreshes} 次` },
    { icon: CircleGauge, label: '缓存命中率', value: t.hit_rate == null ? '—' : t.hit_rate + '%', detail: `冷却跳过 ${t.skipped} 次` },
    { icon: Timer, label: '平均探测耗时', value: t.average_ms == null ? '—' : t.average_ms.toLocaleString() + ' ms', detail: '单次 ffprobe 执行' },
  ]
})

function time(utc?: string) {
  if (!utc) return '—'
  return new Date(utc).toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false })
}
function remaining(row: ProbeItem, at = now.value) {
  return Math.max(0, row.retry_after_seconds - Math.max(0, Math.floor((at - lastUpdate.value) / 1000)))
}
function state(row: ProbeItem) {
  if (row.failed_utc) return remaining(row) > 0 ? `冷却 ${remaining(row)} 秒` : '可重试'
  return { expired: '已过期', pending: '待重探', unprobed: '未探测', cached: '已记录', failed: '探测失败', cooling: '冷却中' }[row.status]
}

let request: AbortController | undefined
let timer: ReturnType<typeof setInterval>
let disposed = false
async function load(silent = false) {
  if (disposed || (silent && (loading.value || active.value))) return
  request?.abort()
  const controller = new AbortController()
  request = controller
  loading.value = true
  try {
    const data = await playbackPluginApi.status(filter.value, appliedQuery.value, page.value, size, controller.signal)
    if (controller.signal.aborted) return
    status.value = data
    error.value = ''
    now.value = lastUpdate.value = Date.now()
    if (data.media && page.value > pages.value) {
      page.value = pages.value
      await load()
    }
  } catch (err) {
    if (!controller.signal.aborted) error.value = err instanceof Error ? err.message : '读取插件状态失败'
  } finally {
    if (request === controller) loading.value = false
  }
}

function select(next: ProbeFilter, n = 1) {
  page.value = n
  filter.value = next
  appliedQuery.value = query.value.trim()
  void load()
}

async function testConnection() {
  checking.value = true
  try {
    checks.value = await playbackPluginApi.check()
  } catch (err) {
    checks.value = undefined
    reportError(err, '双向检测失败')
  } finally {
    checking.value = false
  }
}

async function manage(row: ProbeItem, action: 'probe' | 'clear') {
  if (!row.id || active.value || !writable.value) return
  if (action === 'clear' && !window.confirm(`清除「${row.title}」的探测缓存？下次播放将重新探测，影片文件和观看进度会保留。`)) return
  active.value = row.id + action
  try {
    const result = await playbackPluginApi.manage(row.id, action)
    if (result.ok) {
      pushToast(action === 'probe' ? '重新探测成功' : '已清除缓存，下次播放将重新探测', 'ok')
    } else pushToast(`探测失败 · ${describe(result.reason, result.gateway_dns)}`, 'danger', 6000)
  } catch (err) {
    reportError(err, '操作失败')
  } finally {
    active.value = ''
    await load()
  }
}

function visible() {
  if (!document.hidden) void load(true)
}
onMounted(() => {
  void load()
  let ticks = 0
  timer = setInterval(() => {
    if (document.hidden) return
    const previous = now.value
    now.value = Date.now()
    if (++ticks % 15 === 0 || media.value?.items.some(item => remaining(item, previous) > 0 && !remaining(item))) void load(true)
  }, 1000)
  document.addEventListener('visibilitychange', visible)
})
onUnmounted(() => {
  disposed = true
  request?.abort()
  clearInterval(timer)
  document.removeEventListener('visibilitychange', visible)
})
</script>

<template>
  <div class="probe-stack">
    <section class="card">
      <header class="card-header">
        <div>
          <div class="headline">
            <h2 class="card-title">115 Direct Playback</h2>
            <span class="version" v-if="status?.version">v{{ status.version }}</span>
            <span class="state" :class="!status && !error ? '' : status?.online && !error ? 'good' : 'bad'" role="status">
              <i />{{ error ? '状态未知' : !status ? '连接中' : status.online ? '在线' : '离线' }}
            </span>
          </div>
          <p class="card-desc" v-if="today">
            {{ today.date }} · {{ today.time_zone }} · {{ new Date(lastUpdate).toLocaleTimeString('zh-CN', { hour12: false }) }} 更新
          </p>
        </div>
        <div class="tools">
          <button class="btn btn-sm" :disabled="loading" @click="load()"><RefreshCw :size="14" :class="{ spin: loading }" /> 刷新</button>
          <button class="btn btn-sm" :disabled="checking" @click="testConnection">
            <ArrowRightLeft :size="15" /> {{ checking ? '检测中…' : '双向检测' }}
          </button>
          <button v-if="status?.online" class="btn btn-primary btn-sm" :aria-expanded="editing" :disabled="!writable" @click="editing = !editing">
            <SlidersHorizontal :size="14" /> 探测参数
          </button>
        </div>
      </header>

      <p v-if="error || (status && !status.online) || (status && !status.enabled)" class="notice" role="alert">
        <AlertCircle :size="16" />{{ error ? '状态刷新失败，当前数据可能已过期。' + error : !status?.online ? describe(status?.reason) : '插件在线，探测优化已在 Jellyfin 配置中关闭。' }}
      </p>

      <div v-if="checks" class="connections" aria-live="polite">
        <button type="button" class="dismiss" aria-label="关闭检测结果" @click="checks = undefined"><X :size="15" /></button>
        <div v-for="(c, i) in [checks.jellyfin, ...checks.gateways]" :key="i" class="direction">
          <component :is="c.ok ? CheckCircle2 : AlertCircle" :class="c.ok ? 'good-text' : 'bad-text'" :size="16" />
          <strong>{{ i === 0 ? '网关 → Jellyfin' : 'Jellyfin → 网关' }}</strong>
          <code v-if="c.target">{{ c.target }}</code>
          <span :class="c.ok ? 'good-text' : 'bad-text'">{{ c.ok ? '正常' : describe(c.reason) }}</span>
          <small v-if="c.http_status">HTTP {{ c.http_status }}</small><small>{{ c.elapsed_ms }} ms</small>
        </div>
        <div v-if="!checks.gateways.length" class="direction">正向连接未建立，暂未执行 Jellyfin → 网关检测。</div>
      </div>

      <div v-if="today" class="metrics">
        <div v-for="metric in metrics" :key="metric.label" class="metric">
          <div><component :is="metric.icon" :size="16" />{{ metric.label }}</div>
          <strong class="num">{{ metric.value }}</strong>
          <small>{{ metric.detail }}</small>
        </div>
      </div>
      <details v-if="today" class="definition">
        <summary>统计口径与当前参数</summary>
        <p>从 {{ time(today.since) }} 开始记录，按 Jellyfin 本地日期归零。每档 ffprobe 单独计次，平均耗时包含失败探测。</p>
        <p>缓存命中率 = 复用次数 ÷（复用次数 + 刷新请求数）。同一请求的两档探测只算一次刷新，冷却跳过另计。</p>
        <p v-if="status?.settings">采样 {{ status.settings.initial_probe_bytes / 1e6 }} / {{ status.settings.extended_probe_bytes / 1e6 }} MB · 有效期 {{ status.settings.metadata_max_age_hours }} 小时 · 冷却 {{ status.settings.probe_failure_cooldown_seconds }} 秒</p>
      </details>
    </section>

    <PlaybackProbeForm v-if="editing && status?.settings" :settings="status.settings" :disabled="!writable"
      @close="editing = false" @saved="editing = false; load()" />

    <section v-if="media" class="card">
      <header class="card-header">
        <div>
          <h3 class="card-title">媒体探测记录</h3>
          <p class="card-desc">失败条目优先显示。冷却期间可手动重新探测。</p>
        </div>
        <form class="lookup" @submit.prevent="select(filter)">
          <input type="search" class="input" placeholder="片名、条目 ID 或来源" aria-label="搜索探测记录" maxlength="128" v-model="query"
            @search="!query && select(filter)" />
          <button type="submit" class="btn btn-sm" aria-label="搜索"><Search :size="15" /></button>
        </form>
      </header>

      <div class="filters" role="group" aria-label="记录筛选">
        <button v-for="tab in filters" :key="tab.id" :aria-pressed="filter === tab.id" @click="select(tab.id)">
          {{ tab.title }} <b v-if="'count' in tab">{{ tab.count }}</b>
        </button>
      </div>
      <div v-if="!media.items.length" class="empty">
        <CheckCircle2 :size="24" v-if="!appliedQuery && (filter === 'failed' || filter === 'cooling')" />
        <span>{{ appliedQuery ? '没有匹配记录，可输入完整 Jellyfin 条目 ID 查询' : filter === 'failed' ? '当前没有探测失败的媒体' : filter === 'cooling' ? '当前没有冷却中的媒体' : '暂无探测记录' }}</span>
      </div>
      <div v-else class="records">
        <div class="labels"><span>媒体 / 条目 ID</span><span>当前状态</span><span>探测详情</span><span>操作</span></div>
        <article v-for="row in media.items" :key="row.id || row.source" class="record">
          <div class="title">
            <strong>{{ row.title }}</strong>
            <code v-if="row.id" :title="row.id">{{ row.id }}</code>
            <code v-else>来源 {{ row.source }}</code>
          </div>
          <div class="result">
            <span class="state" :class="row.failed_utc ? (remaining(row) ? 'waiting' : 'bad') : row.status === 'cached' ? 'good' : ''">
              <Clock3 v-if="remaining(row)" :size="13" /><i v-else />{{ state(row) }}
            </span>
          </div>
          <div class="info">
            <template v-if="row.failed_utc">
              <strong class="bad-text">{{ describe(row.reason, row.gateway_dns) }}</strong>
              <span v-if="row.gateway_status">
                网关 HTTP {{ row.gateway_status }}<template v-if="row.gateway_stage"> · {{ describe(row.gateway_stage) }}</template>
                <template v-if="row.cdn_status"> · CDN HTTP {{ row.cdn_status }}</template>
              </span>
              <small>{{ time(row.failed_utc) }} · {{ row.elapsed_ms ?? '—' }} ms</small>
              <details>
                <summary>{{ row.initial_reason ? '两档详情' : '失败详情' }}</summary>
                <p v-if="row.initial_reason">小采样 · {{ describe(row.initial_reason) }}</p>
                <p v-if="row.initial_reason">扩大采样 · {{ describe(row.reason) }}</p>
                <p v-if="row.gateway_status === 302">网关已返回重定向，后续媒体读取结果由 ffprobe 判断。</p>
                <p v-if="row.error_type">{{ row.error_type }}</p>
                <p>来源 {{ row.source }}</p>
              </details>
            </template>
            <span v-else-if="row.status === 'pending'">下次播放将重新探测</span>
            <span v-else-if="row.status === 'unprobed'">暂无验证记录</span>
            <span v-else>验证于 {{ time(row.refreshed_utc) }}</span>
          </div>
          <div class="tools" v-if="row.id">
            <button class="btn btn-sm" :disabled="!writable || !!active" @click="manage(row, 'probe')">
              <RotateCw :size="13" :class="{ spin: active === row.id + 'probe' }" />{{ active === row.id + 'probe' ? '探测中…' : '重新探测' }}
            </button>
            <button class="btn btn-sm" :disabled="!writable || !!active || row.status === 'pending' || row.status === 'unprobed'" @click="manage(row, 'clear')">
              <Eraser :size="13" /> 清缓存
            </button>
          </div>
          <small v-else>暂未关联条目</small>
        </article>
      </div>
      <footer class="paging">
        <span>共 {{ media.total }} 条 · 每 15 秒刷新</span>
        <div class="tools">
          <button class="btn btn-sm" aria-label="上一页" :disabled="page <= 1 || loading" @click="select(filter, page - 1)"><ChevronLeft :size="15" /></button>
          <span>{{ page }} / {{ pages }}</span>
          <button class="btn btn-sm" aria-label="下一页" :disabled="page >= pages || loading" @click="select(filter, page + 1)"><ChevronRight :size="15" /></button>
        </div>
      </footer>
    </section>
  </div>
</template>

<style scoped>
.probe-stack { display: grid; gap: 14px; grid-template-columns: minmax(0, 1fr); container-type: inline-size; }
.headline, .tools, .filters, .paging, .state, .direction, .lookup, .metric > div, .notice {
  display: flex; align-items: center; flex-wrap: wrap; gap: 8px;
}
.headline { gap: 10px; }
.version, .metric small, .record small, .paging, .direction small {
  color: var(--text-muted); font-size: 12px;
}
.version { font-family: var(--font-mono, monospace); }
.state { display: inline-flex; flex-wrap: nowrap; width: fit-content; padding: 4px 9px; border-radius: 20px; white-space: nowrap; font-size: 12px; font-weight: 600; gap: 6px; background: var(--status-neutral-bg); color: var(--status-neutral); font-variant-numeric: tabular-nums; }
.state i { width: 6px; height: 6px; background: currentColor; border-radius: 50%; }
.state.good { background: var(--status-ok-bg); }
.state.good, .good-text { color: var(--status-ok); }
.state.bad, .notice { background: var(--status-danger-bg); }
.state.bad, .bad-text, .notice { color: var(--status-danger); }
.state.waiting { background: var(--status-warn-bg); color: var(--status-warn); }
.notice { padding: 10px 12px; border-radius: var(--radius-sm); font-size: 13px; }
.connections { position: relative; padding: 12px 36px 12px 14px; margin: 12px 0; background: var(--bg-inset); border-radius: var(--radius-sm); }
.direction { color: var(--text-secondary); font-size: 13px; gap: 6px 12px; }
.direction + .direction { margin-top: 9px; }
.dismiss { position: absolute; top: 8px; right: 8px; color: var(--text-muted); cursor: pointer; display: grid; place-items: center; border: 0; background: transparent; width: 26px; height: 26px; border-radius: 7px; }
.dismiss:hover { background: var(--bg-elevated); }
.metrics { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; margin-top: 14px; }
.metric { padding: 14px 16px; border-radius: var(--radius-md); border: 1px solid var(--border-subtle); background: var(--bg-elevated); }
.metric > div { color: var(--text-secondary); font-size: 13px; }
.metric svg { color: var(--accent); }
.metric > strong { display: block; font-size: clamp(20px, 2.1vw, 28px); margin: 5px 0 1px; letter-spacing: -.03em; overflow-wrap: anywhere; }
.definition { color: var(--text-secondary); font-size: 12px; margin-top: 14px; }
summary { color: var(--accent); cursor: pointer; font-weight: 500; }
details p { margin-top: 5px; line-height: 1.6; }
.lookup { flex-wrap: nowrap; width: min(100%, 300px); }
.lookup .input { min-width: 0; height: 33px; }
.filters { gap: 6px; margin-bottom: 14px; }
.filters button { display: inline-flex; align-items: center; gap: 6px; padding: 7px 10px; cursor: pointer; border: 1px solid transparent; border-radius: var(--radius-sm); font-size: 13px; color: var(--text-secondary); background: transparent; }
.filters button b { font-size: 12px; font-weight: 600; font-variant-numeric: tabular-nums; }
.filters button:hover { background: var(--bg-inset); }
.filters button[aria-pressed="true"] { color: var(--accent); font-weight: 600; background: var(--accent-soft); border-color: var(--accent-border); }
.records { --columns: minmax(0, 1.25fr) 106px minmax(0, 1fr) 202px; }
.record, .labels { display: grid; grid-template-columns: var(--columns); align-items: center; gap: 14px; padding: 14px 12px; font-size: 13px; }
.labels { background: var(--bg-inset); color: var(--text-secondary); font-size: 12px; padding-block: 9px; border-radius: var(--radius-sm); }
.labels :last-child { text-align: right; }
.record { border-bottom: 1px solid var(--border-subtle); }
.record .tools { justify-content: flex-end; }
.info, .title { display: grid; gap: 4px; min-width: 0; overflow-wrap: anywhere; line-height: 1.5; }
.title strong { font-size: 14px; }
code { overflow-wrap: anywhere; font-size: 12px; color: var(--text-muted); }
.title code { cursor: text; user-select: all; }
.info { font-size: 12px; color: var(--text-secondary); }
.info strong { font-weight: 550; }
.paging { margin-top: 14px; justify-content: space-between; }
.paging .btn { padding: 0 7px; }
.empty { display: flex; flex-direction: column; align-items: center; gap: 10px; padding: 36px 10px; font-size: 13px; text-align: center; color: var(--text-muted); background: var(--bg-inset); border-radius: var(--radius-sm); }
.empty svg { color: var(--status-ok); }
@container (max-width: 850px) {
  .labels { display: none; }
  .record { grid-template-columns: minmax(0, 1fr) auto; padding-inline: 0; gap: 10px; }
  .result { justify-self: end; }
  .record .tools { grid-area: 2/2; }
  .metrics { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
@container (max-width: 555px) {
  .metrics { gap: 8px; }
  .metric { padding: 12px 10px; }
  .lookup { width: 100%; }
  .record .tools, .info { grid-column: 1 / -1; }
  .record .tools { grid-row: auto; justify-content: flex-start; }
  .record .tools .btn { flex: 1; }
  .filters { gap: 4px; }
  .filters button { padding: 6px; font-size: 12px; gap: 4px; }
  .tools { gap: 6px; }
  .tools .btn { padding: 0 8px; }
  .title code { font-size: 11px; }
  .metric > div { font-size: 12px; gap: 5px; }
}
</style>

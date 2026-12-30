<script setup lang="ts">
import { Copy, Eye, EyeOff, QrCode, RefreshCw, X } from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import { tvboxApi, type ClientRequest, type Overview } from '../../api/tvbox'
import { navigateTo } from '../../router'
import { pushToast, reportError } from '../../stores/app'
import { copyToClipboard, formatDateTime } from '../../utils/format'

const props = defineProps<{ data: Overview }>()
const formats = [
  { file: 'manifest.json', name: 'MOV 统一订阅', hint: '在 MOV「资源站」粘贴这一个链接。之后刷新即可同步筛选和排序；节目表可用时由客户端单独读取。' },
  { file: 'config.json', name: 'TVBox 单仓', hint: '推荐 XMBOX / MXBOX 先试这个地址，客户端自行加载站点、直播列表和扩展。' },
  { file: 'depot.json', name: 'TVBox 多仓', hint: '适用于支持多仓切换的客户端，保留每个仓的独立配置。' },
  { file: 'live.m3u', name: '通用直播 M3U', hint: '多线路频道列表，供 IPTV 播放器或 XMBOX 直播入口使用。' },
  { file: 'live.json', name: 'TVBox 直播配置 JSON', hint: '用于直播配置入口，内嵌频道分组和线路，同时提供 M3U 列表地址。' },
  { file: 'channels.json', name: '直播分组 JSON', hint: '独立的频道分组数组，供 TVBox 配置内的 lives[].url 引用。' },
  { file: 'live.txt', name: '电视直播 TXT', hint: '传统 #genre# 分组，按频道列出多条线路。' },
  { file: 'jellyfin.m3u', name: 'Jellyfin 直播', hint: '添加到 M3U 调谐器。每台选一条 HTTP(S) 线路，Jellyfin 可能自行转发或转码。' },
  { file: 'epg.xml', name: 'XMLTV 节目表', hint: '添加到电视节目指南。节目日期和可用性取决于上游。' },
]
const links = ref<Record<string, string>>({})
const last = ref<ClientRequest | null>(null)
const checking = ref(false)
async function refreshLast() {
  checking.value = true
  try { last.value = await tvboxApi.lastRequest() }
  catch (err) { reportError(err) }
  finally { checking.value = false }
}
const loading = ref(true)
const error = ref('')
const shown = ref('')
const qr = ref<(typeof formats)[number]>()
const available = computed(() => formats.filter(f => links.value[f.file]))
async function load() {
  loading.value = true
  error.value = ''
  try { links.value = await tvboxApi.links() }
  catch (err) { error.value = err instanceof Error ? err.message : '获取订阅地址失败' }
  finally { loading.value = false }
}
async function copy(file: string) {
  if (await copyToClipboard(links.value[file])) pushToast('已复制完整订阅地址', 'ok')
  else {
    shown.value = file
    pushToast('请选择已显示的完整地址并手动复制', 'warn')
  }
}
onMounted(() => {
  void load()
  if (props.data.settings.enabled) void refreshLast()
})
</script>

<template>
  <section class="card">
    <div class="card-header">
      <div>
        <h2 class="card-title">客户端订阅地址</h2>
        <p class="card-desc">复制或扫码导入，地址中含只读令牌。客户端直接连接站点、解析接口和视频源。</p>
      </div>
      <button class="btn btn-sm" @click="navigateTo('sources', 'settings')">服务设置</button>
    </div>
    <div v-if="data.settings.enabled" class="last-request">
      <div>
        <strong>最近订阅请求</strong>
        <span v-if="last" class="chip">HTTP {{ last.status }}</span>
        <span v-if="last" class="field-help">{{ last.method }} {{ last.file }} · {{ formatDateTime(last.at) }}</span>
        <span v-else class="field-help">{{ checking ? '正在查询…' : '本次启动以来暂无请求' }}</span>
        <p class="field-help">仅显示本次启动后的最近一次配置或清单请求，不记录设备地址、令牌或播放历史。</p>
      </div>
      <button class="btn btn-sm" :disabled="checking" @click="refreshLast"><RefreshCw :class="{ spin: checking }" :size="14" />刷新</button>
    </div>
    <div v-if="loading" class="empty-state">正在读取订阅地址…</div>
    <div v-else-if="error" class="empty-state">{{ error }}<button class="btn" @click="load">重试</button></div>
    <div v-else-if="!available.length" class="empty-state">
      <strong>{{ props.data.settings.enabled ? '还没有可分发的订阅' : '分发尚未开启' }}</strong>
      <button v-if="data.settings.enabled" class="btn" @click="navigateTo('sources')">添加订阅</button>
    </div>
    <article v-for="item in available" :key="item.file" class="link-row">
      <div class="intro">
        <strong>{{ item.name }}</strong>
        <span v-if="item.file === 'manifest.json'" class="mov-title">{{ data.settings.mov?.name }}</span>
        <span v-if="item.file === 'manifest.json'" class="chip accent">MOV Android</span>
        <span v-if="item.file === 'config.json'" class="chip accent">XMBOX</span>
        <span v-if="item.file === 'epg.xml' && data.guide_until && Date.parse(data.guide_until) < Date.now()" class="chip">上游数据已过期</span>
      </div>
      <p class="field-help">{{ item.hint }}</p>
      <div v-if="item.file === 'manifest.json' && data.mov" class="mov-stats">
        <span>已发布 {{ data.mov.warehouses }} 仓 · {{ data.mov.sites }} 站 · {{ data.mov.channels }} 频道 · {{ data.mov.lines }} 条线路</span>
        <span class="mono">版本 {{ data.mov.revision }}</span>
        <p v-if="data.mov.unsupported" class="field-help">{{ data.mov.unsupported }} 个站点待适配。发布数量不代表本机可搜索或可播放数量。</p>
        <p v-else-if="!data.mov.sites && !data.mov.channels" class="field-help">当前为空目录。添加订阅后，在同一链接刷新即可。</p>
      </div>
      <div class="url-row">
        <input class="input mono" readonly :aria-label="item.name + '地址'"
          :value="shown === item.file ? links[item.file] : links[item.file].split('?')[0] + '?token=••••••••'" @focus="($event.target as HTMLInputElement).select()" />
        <div class="page-actions">
          <button class="btn btn-icon" :aria-label="(shown === item.file ? '隐藏' : '显示') + item.name + '地址'"
            @click="shown = shown === item.file ? '' : item.file"><component :is="shown === item.file ? EyeOff : Eye" :size="15" /></button>
          <button class="btn" @click="copy(item.file)"><Copy :size="14" />复制</button>
          <button class="btn" @click="qr = item"><QrCode :size="15" />二维码</button>
        </div>
      </div>
    </article>
  </section>
  <Teleport to="body">
    <div v-if="qr" class="modal-backdrop" @click.self="qr = undefined" @keydown.esc="qr = undefined">
      <section class="modal-panel narrow" role="dialog" aria-modal="true" aria-label="订阅二维码">
        <div class="modal-header">
          <h2 class="card-title">{{ qr.name }} · 订阅二维码</h2>
          <button class="btn btn-icon btn-ghost" aria-label="关闭" @click="qr = undefined"><X :size="16" /></button>
        </div>
        <div class="modal-body">
          <img class="qr" :src="tvboxApi.qr(qr.file)" alt="订阅二维码" />
          <p class="field-help">由本机生成，扫码设备需能访问播放网关。二维码含订阅令牌。</p>
        </div>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.last-request { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 10px; margin: 0 0 16px; font-size: 13px; }
.last-request span { margin-left: 8px; }
.link-row { border-top: 1px solid var(--border-subtle); padding: 16px 0; }
.link-row:last-child { padding-bottom: 0; }
.intro, .url-row { display: flex; align-items: center; gap: 10px; }
.intro { margin-bottom: 3px; font-size: 14px; flex-wrap: wrap; }
.url-row { margin-top: 9px; flex-wrap: wrap; }
.url-row .input { flex: 1 1 280px; min-width: 0; font-size: 12px; }
.mov-stats { display: flex; flex-wrap: wrap; gap: 4px 14px; margin-top: 7px; font-size: 12px; overflow-wrap: anywhere; }
.mov-stats .mono { color: var(--text-secondary); }
.mov-title { color: var(--text-secondary); overflow-wrap: anywhere; }
.mov-stats p { flex-basis: 100%; }
.qr { margin: 0 auto; width: min(100%, 320px); height: auto; }
</style>

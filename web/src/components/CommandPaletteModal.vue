<script setup lang="ts">
import { ArrowDownToLine, ArrowRight, Command, Film, Magnet, Search, X } from 'lucide-vue-next'
import { computed, nextTick, ref, watch } from 'vue'
import { ingestApi, offlineApi } from '../api/endpoints'
import { navigateTo, type RouteSection } from '../router'
import { appStore, canWrite, isAdmin, pushToast, refreshGlobalSummary, reportError } from '../stores/app'

interface CommandEntry {
  id: string
  label: string
  desc: string
  section: RouteSection
  sub?: string
  adminOnly?: boolean
}

const entries: CommandEntry[] = [
  { id: 'dash', label: '仪表盘总览', desc: '真实海报媒体墙、115 容量、302 测速与异常待办', section: 'dashboard' },
  { id: 'discover', label: '发现', desc: '浏览 TMDB 与豆瓣的热门电影、剧集和动漫榜单', section: 'discover' },
  { id: 'search', label: '搜片与聚合找源', desc: '先选准确年份词条，一键聚合 115 秒转存、PT 与磁力或开启追更', section: 'search' },
  { id: 'transfers', label: '入库与追更：分享转存与历史台账', desc: '提交 115 分享链接、筛选历史转存与接收目录整理', section: 'ingest', sub: 'transfers' },
  { id: 'subs', label: '入库与追更：115 分享追更订阅', desc: '连载剧集定时增量追更与外部 Webhook 入口', section: 'ingest', sub: 'subscriptions' },
  { id: 'offline', label: '入库与追更：115 离线下载', desc: '提交磁力 / ED2K / 直链离线任务并整理入库', section: 'ingest', sub: 'offline' },
  { id: 'uploads', label: '入库与追更：本地上传与监控', desc: '32MiB 分片续传、本地监控配置与 115 上传队列', section: 'ingest', sub: 'uploads' },
  { id: 'sync', label: '入库与追更：媒体库同步', desc: '手动增量/全量同步与同步历史记录', section: 'ingest', sub: 'sync' },
  { id: 'lib-records', label: '媒体库与整理：整理记录', desc: '已入库记录检索、精细 TMDB 季集纠错与刮削', section: 'library', sub: 'records' },
  { id: 'lib-files', label: '媒体库与整理：目录文件管理', desc: '成品 STRM / 待整理 / 115 网盘全宽浏览与快捷 302 诊断', section: 'library', sub: 'files' },
  { id: 'lib-attention', label: '媒体库与整理：待办与审核', desc: '集中处理 TMDB 待匹配、失败执行步重试与删除保护待审', section: 'library', sub: 'attention' },
  { id: 'tvbox', label: '影视源', desc: 'TVBox / XMBOX 单仓与多仓订阅、直播频道、M3U、XMLTV 和客户端接入', section: 'sources', adminOnly: true },
  { id: 'policies-v', label: '规则与策略：版本与清理', desc: '本地写入方式、多版本洗版与删除保护矩阵', section: 'policies', sub: 'version' },
  { id: 'policies-t', label: '规则与策略：命名模板预览', desc: '电影/剧集模板与季集正则实时渲染沙盒', section: 'policies', sub: 'templates' },
  { id: 'policies-c', label: '规则与策略：二级分类规则', desc: '优先级分类规则与 TMDB 分类测试沙盒', section: 'policies', sub: 'classification' },
  { id: 'policies-s', label: '规则与策略：定时任务调度', desc: '统一管理 TMDB 元数据定时补全、同步、追更、凭证巡检与清理', section: 'policies', sub: 'scheduler' },
  { id: 'obs-diag', label: '诊断与观测：链路诊断中心', desc: '核心系统自检、6 项上游测速与单文件 302 播放诊断', section: 'observability', sub: 'diagnose' },
  { id: 'obs-health', label: '诊断与观测：媒体库健康体检', desc: '扫描剧集缺集、死链 STRM 与重复版本', section: 'observability', sub: 'health' },
  { id: 'obs-play', label: '诊断与观测：302 播放事件', desc: '实时查看各客户端 302 直链放行与开播状态', section: 'observability', sub: 'playback' },
  { id: 'obs-logs', label: '诊断与观测：运行日志与导出', desc: '分级筛选、全文检索与日志 CSV 导出', section: 'observability', sub: 'logs' },
  { id: 'set-pan', label: '系统设置：115 与目录', desc: '扫码/Cookie、Open OAuth 与 115 CID / 本地路径', section: 'settings', sub: 'pan' },
  { id: 'set-cms-sync', label: '系统设置：CMS 自动同步', desc: '搜索后转存、qB 下载与上传自动推送、Jellyfin 缺集核对、同步记录与补发', section: 'settings', sub: 'cms-sync', adminOnly: true },
  { id: 'set-jf', label: '系统设置：Jellyfin 与 302', desc: '媒体服务器地址、公网地址与 CDN Range 预检', section: 'settings', sub: 'jellyfin' },
  { id: 'set-tmdb', label: '系统设置：TMDB 与识别缓存', desc: 'Read Access Token、缓存配额及缓存条目检索清理', section: 'settings', sub: 'tmdb' },
  { id: 'set-wecom', label: '系统设置：企业微信与告警', desc: '回调配置、应用菜单、主动告警开关与手机端交互指令', section: 'settings', sub: 'wecom' },
  { id: 'set-sys', label: '系统设置：网络与系统', desc: '出站代理分流、日志留存与 CMS 兼容无损迁移', section: 'settings', sub: 'system' },
  { id: 'set-users', label: '系统设置：用户与权限', desc: '管理 admin / operator / viewer 角色账号', section: 'settings', sub: 'users', adminOnly: true },
]

const inputRef = ref<HTMLInputElement | null>(null)
const query = ref('')
const busy = ref(false)

const isShareLink = computed(() => /https?:\/\/[^\s]*(115\.com|115cdn\.com|anxia\.com)\/s\//i.test(query.value.trim()))
const isOfflineLink = computed(() => /(?:^|\s)(magnet:\?|ed2k:\/\/)/i.test(query.value.trim()))
const canSearchMedia = computed(() => Boolean(query.value.trim()) && !isShareLink.value && !isOfflineLink.value)

const filtered = computed(() => {
  const q = query.value.trim().toLowerCase()
  return entries.filter(item => {
    if (item.adminOnly && !isAdmin.value) return false
    if (!q) return true
    return `${item.label} ${item.desc} ${item.section} ${item.sub || ''}`.toLowerCase().includes(q)
  })
})

watch(
  () => appStore.commandOpen,
  open => {
    if (open) {
      query.value = ''
      void nextTick(() => inputRef.value?.focus())
    }
  },
)

function go(item: CommandEntry) {
  appStore.commandOpen = false
  navigateTo(item.section, item.sub || '')
}

function goMediaSearch() {
  const q = query.value.trim()
  if (!q) return
  appStore.commandOpen = false
  navigateTo('search', '', { q })
}

async function quickSubmitOffline() {
  if (!isOfflineLink.value || !canWrite.value || busy.value) return
  busy.value = true
  try {
    const normalized = query.value.trim().replace(/\s+(?=(?:magnet:\?|ed2k:\/\/))/gi, '\n')
    const res = await offlineApi.add({ text: normalized })
    pushToast(`已提交 ${res.submitted || 1} 条 115 离线下载任务`, 'ok')
    appStore.commandOpen = false
    navigateTo('ingest', 'offline')
  } catch (err) {
    reportError(err, '提交离线任务失败')
  } finally {
    busy.value = false
  }
}

function handleEnter() {
  if (isShareLink.value) {
    void quickSubmitShare()
    return
  }
  if (isOfflineLink.value) {
    void quickSubmitOffline()
    return
  }
  if (canSearchMedia.value) {
    goMediaSearch()
    return
  }
  if (filtered.value[0]) {
    go(filtered.value[0])
  }
}

async function quickSubmitShare() {
  if (!isShareLink.value || !canWrite.value || busy.value) return
  busy.value = true
  try {
    const job = await ingestApi.createJob({ url: query.value.trim() })
    pushToast(job.duplicate ? '该分享已存在，已复用原任务' : '分享任务已加入转存队列', 'ok')
    appStore.commandOpen = false
    navigateTo('ingest', 'transfers')
    void refreshGlobalSummary()
  } catch (err) {
    reportError(err, '提交转存任务失败')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="appStore.commandOpen" class="modal-backdrop" @click.self="appStore.commandOpen = false">
    <div class="modal-panel command-panel" role="dialog" aria-modal="true" aria-label="快捷命令与转存">
      <div class="command-input-wrap">
        <Search :size="17" />
        <input
          ref="inputRef"
          v-model="query"
          class="command-input"
          placeholder="输入片名回车找资源/追更，搜设置项，或粘贴 115 分享 / 磁力链接投递…"
          @keyup.enter="handleEnter"
        />
        <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭命令面板" @click="appStore.commandOpen = false">
          <X :size="15" />
        </button>
      </div>
      <div class="command-list">
        <button
          v-if="isShareLink"
          type="button"
          class="command-item share-action"
          :disabled="!canWrite || busy"
          @click="quickSubmitShare"
        >
          <ArrowDownToLine :size="16" />
          <div>
            <strong>立即提交 115 分享转存任务</strong>
            <small class="mono">{{ query.trim() }}</small>
          </div>
          <span class="chip accent">{{ busy ? '提交中…' : 'Enter 投递' }}</span>
        </button>
        <button
          v-else-if="isOfflineLink"
          type="button"
          class="command-item share-action"
          :disabled="!canWrite || busy"
          @click="quickSubmitOffline"
        >
          <Magnet :size="16" />
          <div>
            <strong>立即提交 115 离线下载任务</strong>
            <small class="mono">{{ query.trim() }}</small>
          </div>
          <span class="chip accent">{{ busy ? '提交中…' : 'Enter 离线' }}</span>
        </button>
        <button
          v-else-if="canSearchMedia"
          type="button"
          class="command-item share-action"
          @click="goMediaSearch"
        >
          <Film :size="16" />
          <div>
            <strong>搜影视作品「{{ query.trim() }}」</strong>
            <small>先选准确年份版本 → 聚合 115 秒转存 / PT / 磁力或一键追更</small>
          </div>
          <span class="chip accent">Enter 搜片</span>
        </button>
        <button v-for="item in filtered" :key="item.id" type="button" class="command-item" @click="go(item)">
          <Command :size="15" />
          <div>
            <strong>{{ item.label }}</strong>
            <small>{{ item.desc }}</small>
          </div>
          <ArrowRight :size="14" />
        </button>
        <div v-if="!filtered.length && !isShareLink" class="empty-state">
          <strong>未找到匹配入口</strong>
          <span>可直接粘贴 115 分享链接快速创建转存任务</span>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.command-panel {
  width: min(620px, 100%);
  align-self: flex-start;
  margin-top: min(10vh, 80px);
}

.command-input-wrap {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 16px;
  border-bottom: 1px solid var(--border-subtle);
  color: var(--text-muted);
}

.command-input {
  flex: 1;
  border: 0;
  background: transparent;
  color: var(--text-primary);
  font-size: 14px;
  outline: none;
}

.command-list {
  max-height: 400px;
  overflow-y: auto;
  padding: 8px;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.command-item {
  width: 100%;
  display: grid;
  grid-template-columns: 20px minmax(0, 1fr) auto;
  align-items: center;
  gap: 12px;
  padding: 10px 12px;
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-secondary);
  text-align: left;
}

.command-item:hover {
  background: var(--bg-elevated);
  border-color: var(--border-subtle);
  color: var(--text-primary);
}

.command-item.share-action {
  background: var(--accent-soft);
  border-color: var(--accent-border);
  color: var(--accent);
}

.command-item > div {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.command-item strong {
  font-size: 13px;
  color: var(--text-primary);
}

.command-item small {
  font-size: 12px;
  color: var(--text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>

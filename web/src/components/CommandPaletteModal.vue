<script setup lang="ts">
import { ArrowDownToLine, ArrowRight, Command, Search, X } from 'lucide-vue-next'
import { computed, nextTick, ref, watch } from 'vue'
import { ingestApi } from '../api/endpoints'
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
  { id: 'dash', label: '工作台总览', desc: '全局状态、115 容量与待处理队列', section: 'dashboard' },
  { id: 'transfers', label: '分享转存队列', desc: '提交 115 分享链接、接收目录整理', section: 'ingest', sub: 'transfers' },
  { id: 'uploads', label: '本地上传（断点续传）', desc: '浏览器 32MiB 分片上传与 115 队列', section: 'ingest', sub: 'uploads' },
  { id: 'sync', label: '媒体库同步', desc: '增量同步、全量校准与同步历史', section: 'ingest', sub: 'sync' },
  { id: 'organize', label: '媒体整理记录', desc: '本地整理链路、精细 TMDB 纠错与刮削', section: 'organize', sub: 'records' },
  { id: 'reviews', label: '删除待审队列', desc: '云端/外部源缺失的人工安全确认', section: 'organize', sub: 'reviews' },
  { id: 'executions', label: '执行步骤监控', desc: '持久化文件操作断点重试', section: 'organize', sub: 'executions' },
  { id: 'files', label: '目录管理与播放诊断', desc: '115 / 待整理 / 成品三视图与单文件 302 诊断', section: 'files' },
  { id: 'logs', label: '运行日志与 CSV 导出', desc: '分级筛选、全文检索与日志导出', section: 'observability', sub: 'logs' },
  { id: 'playback', label: '播放事件流', desc: '最近 200 条 302 直链与转码拦截事件', section: 'observability', sub: 'playback' },
  { id: 'history', label: '转存历史台账', desc: '服务端分页查询历史转存记录', section: 'observability', sub: 'transfers' },
  { id: 'cache', label: 'TMDB 识别缓存', desc: '查看命中率、单条删除与清空缓存', section: 'observability', sub: 'cache' },
  { id: 'policies-v', label: '整理策略：版本与清理', desc: '复制/硬链/软链、多版本与淘汰策略', section: 'policies', sub: 'version' },
  { id: 'policies-t', label: '整理策略：命名模板预览', desc: '电影/剧集模板与季集正则实时渲染', section: 'policies', sub: 'templates' },
  { id: 'policies-c', label: '整理策略：二级分类规则', desc: '优先级规则与 TMDB 分类测试沙盒', section: 'policies', sub: 'classification' },
  { id: 'set-pan', label: '系统设置：115 登录与 Open OAuth', desc: '扫码、Cookie 与开放平台设备码授权', section: 'settings', sub: 'pan' },
  { id: 'set-dir', label: '系统设置：目录与同步', desc: '待整理、STRM、115 CID 与定时同步', section: 'settings', sub: 'directories' },
  { id: 'set-jf', label: '系统设置：Jellyfin 与播放链路', desc: '服务器地址、公网地址与 CDN 预检', section: 'settings', sub: 'jellyfin' },
  { id: 'set-tmdb', label: '系统设置：TMDB 与识别缓存', desc: 'Read Access Token 与缓存配额', section: 'settings', sub: 'tmdb' },
  { id: 'set-wecom', label: '系统设置：企业微信机器人', desc: '回调 Token 生成、完整回调地址与菜单同步', section: 'settings', sub: 'wecom' },
  { id: 'set-up', label: '系统设置：本地上传监控', desc: '上传目录、115 目标 CID 与通道策略', section: 'settings', sub: 'uploads' },
  { id: 'set-cms', label: '系统设置：CMS 兼容与继承', desc: '旧 STRM 解析预览与分批只读继承', section: 'settings', sub: 'cms' },
  { id: 'set-adv', label: '系统设置：网络代理与日志策略', desc: '分服务代理测试（含 115 直链）与日志配额', section: 'settings', sub: 'advanced' },
  { id: 'set-users', label: '系统设置：用户与权限', desc: '管理 admin / operator / viewer 账号', section: 'settings', sub: 'users', adminOnly: true },
]

const inputRef = ref<HTMLInputElement | null>(null)
const query = ref('')
const busy = ref(false)

const isShareLink = computed(() => /https?:\/\/[^\s]*(115\.com|115cdn\.com|anxia\.com)\/s\//i.test(query.value.trim()))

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
          placeholder="搜索页面 / 设置项，或直接粘贴 115 分享链接回车投递…"
          @keyup.enter="isShareLink ? quickSubmitShare() : filtered[0] && go(filtered[0])"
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

<script setup lang="ts">
import {
  AlertCircle,
  ArrowDownToLine,
  Check,
  CheckCircle2,
  Cloud,
  Database,
  FileCode2,
  Film,
  Folder,
  HardDrive,
  Pause,
  Play,
  RefreshCw,
  Search,
  Sparkles,
  Trash2,
  Upload,
  Wifi,
  X,
} from 'lucide-vue-next'
import { computed } from 'vue'
import type { DemoController } from './demoState'

const props = defineProps<{
  ctrl: DemoController
}>()

const s = computed(() => props.ctrl.state)
const failedExecCount = computed(() => s.value.executions.filter(e => e.status !== 'completed').length)

const renderedTemplate = computed(() => {
  return s.value.templateText
    .replaceAll('{{title}}', '沧元图')
    .replaceAll('{{year}}', '2023')
    .replaceAll('{{season}}', '01')
    .replaceAll('{{season_episode}}', 'S01E73')
    .replaceAll('{{videoFormat}}', '2160P')
    .replaceAll('{{fileExt}}', '.strm')
})

const filteredLogs = computed(() =>
  s.value.logs.filter(item => {
    if (s.value.logLevel !== 'all' && item.level !== s.value.logLevel) return false
    if (s.value.logQuery.trim() && !`${item.msg} ${item.category}`.toLowerCase().includes(s.value.logQuery.toLowerCase())) {
      return false
    }
    return true
  }),
)

const filteredCommands = computed(() => {
  const all = [
    { label: '工作台总览（仪表盘）', section: 'dashboard' as const, hint: '容量、302 延迟与全局状态' },
    { label: '转存与同步队列', section: 'ingest' as const, hint: '投递 115 分享、32MiB 上传与同步' },
    { label: '媒体整理与执行步骤', section: 'organize' as const, hint: '查看《沧元图》失败海报诊断与重试' },
    { label: '目录浏览与 302 诊断', section: 'files' as const, hint: '三视图浏览与单文件直链测速' },
    { label: '观测日志与识别缓存', section: 'observability' as const, hint: '日志检索、播放事件流、缓存管理' },
    { label: '整理策略与模板沙盒', section: 'policies' as const, hint: '命名模板渲染与二级分类测试' },
    { label: '系统设置中心', section: 'settings' as const, hint: '115/OAuth、企业微信、CMS、代理探测' },
  ]
  const q = s.value.commandQuery.trim().toLowerCase()
  if (!q) return all
  return all.filter(i => `${i.label} ${i.hint}`.toLowerCase().includes(q))
})

function insertVar(token: string) {
  s.value.templateText += token
  props.ctrl.toast(`已插入模板变量 ${token}`, 'info')
}

function testClassification() {
  if (s.value.classKind === 'movie') {
    s.value.classSample = '沙丘 2 (2024) · 美国 · 科幻/冒险'
    s.value.classResult = '电影 / 欧美电影 / 沙丘 2 (2024) [tmdbid-693134]'
  } else {
    s.value.classSample = '沧元图 (2023) · 中国 · 动画/奇幻'
    s.value.classResult = '电视剧 / 国漫 / 沧元图 (2023) [tmdbid-229192]'
  }
  props.ctrl.toast('已完成分类规则沙盒推演', 'ok')
}

function stepUpload() {
  if (s.value.uploadProgress >= 100) {
    s.value.uploadProgress = 12
    props.ctrl.toast('已新建演示大文件分片上传任务（32MiB 分片）', 'info')
  } else {
    s.value.uploadProgress = Math.min(100, s.value.uploadProgress + 16)
    props.ctrl.toast(
      s.value.uploadProgress === 100 ? '分片上传并校验完成，已推送 115 秒传队列！' : `分片上传推进至 ${s.value.uploadProgress}%`,
      'ok',
    )
  }
}

function deleteCache(key: string) {
  const idx = s.value.cacheEntries.findIndex(c => c.key === key)
  if (idx >= 0) {
    s.value.cacheEntries.splice(idx, 1)
    props.ctrl.toast(`已移除缓存条目 ${key}`, 'info')
  }
}
</script>

<template>
  <!-- 1. INGEST: TRANSFERS / UPLOADS / SYNC -->
  <div v-if="s.section === 'ingest'" class="dm-stack">
    <div class="dm-head">
      <div>
        <span class="dm-kicker">INGEST &amp; SYNC</span>
        <h2>转存、分片上传与媒体库同步</h2>
      </div>
      <div class="dm-tabs">
        <button type="button" :class="{ active: s.ingestTab === 'transfers' }" @click="s.ingestTab = 'transfers'">
          分享转存 ({{ s.jobs.length }})
        </button>
        <button type="button" :class="{ active: s.ingestTab === 'uploads' }" @click="s.ingestTab = 'uploads'">
          断点续传上传
        </button>
        <button type="button" :class="{ active: s.ingestTab === 'sync' }" @click="s.ingestTab = 'sync'">
          媒体同步
        </button>
      </div>
    </div>

    <template v-if="s.ingestTab === 'transfers'">
      <form class="dm-card dm-inline-form" @submit.prevent="ctrl.submitShare()">
        <input v-model="s.shareInput" class="dm-input" placeholder="输入任意名称或 115 分享链接，点击右侧体验实时入队…" />
        <button type="submit" class="dm-btn primary"><ArrowDownToLine :size="14" /> 投递转存任务</button>
        <button type="button" class="dm-btn" @click="ctrl.toast('已触发 115 接收目录增量扫描（跳过 12 项）', 'info')">
          整理接收目录
        </button>
      </form>

      <div class="dm-list">
        <article v-for="job in s.jobs" :key="job.id" class="dm-card dm-row-card">
          <div class="dm-row-main">
            <div class="dm-row-top">
              <code class="mono dm-muted">{{ job.id }}</code>
              <strong>{{ job.title }}</strong>
              <span class="dm-chip">{{ job.source }}</span>
              <span class="dm-badge" :class="job.status === 'completed' ? 'ok' : job.status === 'waiting_match' ? 'warn' : 'info'">
                {{ job.status === 'completed' ? '已完成' : job.status === 'waiting_match' ? '待确认 TMDB' : `处理中 ${job.progress}%` }}
              </span>
            </div>
            <p class="dm-sub">{{ job.detail }}</p>
            <div class="dm-bar"><div class="dm-bar-fill" :style="{ width: `${job.progress}%` }"></div></div>
          </div>
          <div class="dm-row-actions">
            <button
              v-if="job.status === 'waiting_match'"
              type="button"
              class="dm-btn primary sm"
              @click="ctrl.confirmWaitingJob(job.id)"
            >
              <Check :size="13" /> 一键确认匹配
            </button>
            <span v-else class="dm-muted" style="font-size: 12px">{{ job.time }}</span>
          </div>
        </article>
      </div>
    </template>

    <template v-else-if="s.ingestTab === 'uploads'">
      <article class="dm-card">
        <div class="dm-card-head">
          <div>
            <strong>网页 32MiB 分片断点续传演示</strong>
            <p class="dm-sub">支持大文件秒传预校验、Open OAuth / Cookie 通道自动切换与暂停恢复</p>
          </div>
          <div class="dm-actions">
            <button type="button" class="dm-btn sm" @click="s.uploadPaused = !s.uploadPaused">
              <Play v-if="s.uploadPaused" :size="13" />
              <Pause v-else :size="13" />
              {{ s.uploadPaused ? '继续上传' : '暂停分片' }}
            </button>
            <button type="button" class="dm-btn primary sm" @click="stepUpload">
              <Upload :size="13" /> 模拟推进下一分片
            </button>
          </div>
        </div>
        <div class="dm-upload-item">
          <div class="dm-row-top">
            <strong>Oppenheimer.2023.2160p.REMUX.mkv (64.2 GB)</strong>
            <span class="dm-chip">Open OAuth</span>
            <span class="dm-badge" :class="s.uploadProgress === 100 ? 'ok' : 'info'">
              {{ s.uploadProgress === 100 ? '秒传命中已完成' : s.uploadPaused ? '已暂停' : `上传中 ${s.uploadProgress}%` }}
            </span>
          </div>
          <div class="dm-bar" style="margin-top: 10px"><div class="dm-bar-fill" :style="{ width: `${s.uploadProgress}%` }"></div></div>
        </div>
      </article>
    </template>

    <template v-else>
      <article class="dm-card">
        <div class="dm-card-head">
          <div>
            <strong>115 分类媒体库同步状态</strong>
            <p class="dm-sub">上次同步：{{ s.syncLastRun }} · 当前已映射 {{ s.syncTotalFiles.toLocaleString() }} 个本地 STRM 索引</p>
          </div>
          <div class="dm-actions">
            <button type="button" class="dm-btn primary" :disabled="s.syncRunning" @click="ctrl.triggerSync()">
              <RefreshCw :size="14" :class="{ spin: s.syncRunning }" /> {{ s.syncRunning ? '增量同步中…' : '立即增量同步' }}
            </button>
            <button type="button" class="dm-btn" @click="ctrl.triggerSync()">全量校准同步</button>
          </div>
        </div>
      </article>
    </template>
  </div>

  <!-- 2. ORGANIZE: RECORDS / REVIEWS / EXECUTIONS -->
  <div v-else-if="s.section === 'organize'" class="dm-stack">
    <div class="dm-head">
      <div>
        <span class="dm-kicker">MEDIA ORGANIZATION</span>
        <h2>媒体整理与失败步骤诊断</h2>
      </div>
      <div class="dm-tabs">
        <button type="button" :class="{ active: s.organizeTab === 'records' }" @click="s.organizeTab = 'records'">
          整理记录 ({{ s.mediaItems.length }})
        </button>
        <button type="button" :class="{ active: s.organizeTab === 'executions' }" @click="s.organizeTab = 'executions'">
          执行步骤（{{ failedExecCount }} 失败）
        </button>
        <button type="button" :class="{ active: s.organizeTab === 'reviews' }" @click="s.organizeTab = 'reviews'">
          删除待审 (0)
        </button>
      </div>
    </div>

    <template v-if="s.organizeTab === 'records'">
      <div class="dm-list">
        <article v-for="m in s.mediaItems" :key="m.id" class="dm-card dm-row-card">
          <div class="dm-row-main">
            <div class="dm-row-top">
              <Film :size="15" class="dm-accent-ic" />
              <strong>{{ m.title }} ({{ m.year }})</strong>
              <span class="dm-chip">{{ m.category }}</span>
              <span v-for="sp in m.specs" :key="sp" class="dm-chip accent">{{ sp }}</span>
            </div>
            <code class="mono dm-path">{{ m.strmPath }}</code>
          </div>
          <div class="dm-row-actions">
            <button type="button" class="dm-btn sm" @click="ctrl.runDiagnose(m)">
              <Play :size="13" /> 302 诊断
            </button>
            <button type="button" class="dm-btn sm" @click="ctrl.toast(`已打开《${m.title}》TMDB 精细纠错预览`, 'info')">
              匹配纠错
            </button>
          </div>
        </article>
      </div>
    </template>

    <template v-else-if="s.organizeTab === 'executions'">
      <div class="dm-toolbar">
        <span class="dm-sub">每条步骤清晰标注「哪部影片」「失败对象」「中文原因」，可直接点击测试重试或清理：</span>
        <button
          v-if="failedExecCount > 0"
          type="button"
          class="dm-btn primary sm"
          @click="ctrl.retryAllExecutions()"
        >
          <RefreshCw :size="13" /> 一键重试全部失败（{{ failedExecCount }}）
        </button>
      </div>

      <div v-if="s.executions.length" class="dm-list">
        <article
          v-for="ex in s.executions"
          :key="ex.id"
          class="dm-card dm-exec-card"
          :class="{ failed: ex.status !== 'completed' }"
        >
          <div class="dm-row-top">
            <Film :size="15" class="dm-accent-ic" />
            <strong>{{ ex.title }}</strong>
            <span class="dm-chip accent">{{ ex.kindLabel }}</span>
            <span class="dm-badge" :class="ex.status === 'completed' ? 'ok' : 'danger'">
              {{ ex.status === 'completed' ? '已完成' : '失败待重试' }}
            </span>
            <span style="margin-left: auto" class="dm-muted">{{ ex.time }}</span>
          </div>
          <div class="dm-sub">
            失败/操作对象：<strong>{{ ex.item }}</strong> · <code class="mono">{{ ex.targetPath }}</code>
          </div>
          <div v-if="ex.reason" class="dm-err-box">
            <AlertCircle :size="15" />
            <div>
              <strong>原因诊断：{{ ex.reason }}</strong>
              <div class="mono" style="font-size: 11px; opacity: 0.78; margin-top: 3px">{{ ex.rawError }}</div>
            </div>
          </div>
          <div v-if="ex.status !== 'completed'" class="dm-actions" style="justify-content: flex-end">
            <button type="button" class="dm-btn primary sm" @click="ctrl.retryExecution(ex.id)">
              <RefreshCw :size="13" /> 断点重试
            </button>
            <button type="button" class="dm-btn danger sm" @click="ctrl.dismissExecution(ex.id)">
              <Trash2 :size="13" /> 忽略清理
            </button>
          </div>
        </article>
      </div>
      <div v-else class="dm-card dm-empty">
        <CheckCircle2 :size="24" style="color: var(--d-ok, #10b981)" />
        <strong>所有执行步骤均已清空或恢复正常</strong>
      </div>
    </template>

    <template v-else>
      <div class="dm-card dm-empty">
        <CheckCircle2 :size="24" style="color: var(--d-ok, #10b981)" />
        <strong>暂无删除待审核项</strong>
        <span class="dm-sub">云端或本地外部源缺失时不会自动删除，会先在此等待你的安全确认。</span>
      </div>
    </template>
  </div>

  <!-- 3. FILES & 302 DIAGNOSE -->
  <div v-else-if="s.section === 'files'" class="dm-stack">
    <div class="dm-head">
      <div>
        <span class="dm-kicker">DIRECTORIES &amp; 302 DIAGNOSTICS</span>
        <h2>三视图目录浏览与单文件直链诊断</h2>
      </div>
      <div class="dm-tabs">
        <button type="button" :class="{ active: s.filesScope === 'output' }" @click="s.filesScope = 'output'">成品 STRM 库</button>
        <button type="button" :class="{ active: s.filesScope === 'pending' }" @click="s.filesScope = 'pending'">待整理目录</button>
        <button type="button" :class="{ active: s.filesScope === '115' }" @click="s.filesScope = '115'">115 云端目录</button>
      </div>
    </div>

    <div class="dm-list">
      <article v-for="m in s.mediaItems" :key="m.id" class="dm-card dm-row-card">
        <div class="dm-row-main">
          <div class="dm-row-top">
            <Folder v-if="s.filesScope === '115'" :size="15" class="dm-accent-ic" />
            <FileCode2 v-else :size="15" class="dm-accent-ic" />
            <strong>{{ m.title }} ({{ m.year }})</strong>
            <span class="dm-chip">{{ s.filesScope === '115' ? '115 原片' : '.strm 索引' }}</span>
          </div>
          <code class="mono dm-path">{{ s.filesScope === '115' ? m.cloudPath : m.strmPath }}</code>
        </div>
        <div class="dm-row-actions">
          <button type="button" class="dm-btn primary sm" @click="ctrl.runDiagnose(m)">
            <Play :size="13" /> 测试 302 播放
          </button>
        </div>
      </article>
    </div>
  </div>

  <!-- 4. OBSERVABILITY -->
  <div v-else-if="s.section === 'observability'" class="dm-stack">
    <div class="dm-head">
      <div>
        <span class="dm-kicker">OBSERVABILITY &amp; CACHE</span>
        <h2>运行日志、播放事件与识别缓存</h2>
      </div>
      <div class="dm-tabs">
        <button type="button" :class="{ active: s.obsTab === 'logs' }" @click="s.obsTab = 'logs'">运行日志</button>
        <button type="button" :class="{ active: s.obsTab === 'playback' }" @click="s.obsTab = 'playback'">302 播放事件</button>
        <button type="button" :class="{ active: s.obsTab === 'cache' }" @click="s.obsTab = 'cache'">TMDB 缓存 ({{ s.cacheEntries.length }})</button>
      </div>
    </div>

    <template v-if="s.obsTab === 'logs'">
      <div class="dm-toolbar">
        <input v-model="s.logQuery" class="dm-input" style="max-width: 280px" placeholder="检索日志关键字…" />
        <div class="dm-actions">
          <button type="button" class="dm-btn sm" :class="{ primary: s.logLevel === 'all' }" @click="s.logLevel = 'all'">全部</button>
          <button type="button" class="dm-btn sm" :class="{ primary: s.logLevel === 'warn' }" @click="s.logLevel = 'warn'">仅警告</button>
          <button type="button" class="dm-btn sm" @click="ctrl.toast('已导出最近 5,000 条日志 CSV（演示）', 'ok')">导出 CSV</button>
        </div>
      </div>
      <div class="dm-card dm-list" style="gap: 8px">
        <div v-for="l in filteredLogs" :key="l.id" class="dm-log-row">
          <span class="dm-badge" :class="l.level === 'warn' ? 'warn' : 'info'">{{ l.category }}</span>
          <span style="flex: 1">{{ l.msg }}</span>
          <code class="mono dm-muted">{{ l.time }}</code>
        </div>
      </div>
    </template>

    <template v-else-if="s.obsTab === 'playback'">
      <div class="dm-list">
        <article v-for="m in s.mediaItems" :key="m.id" class="dm-card dm-row-card">
          <div class="dm-row-main">
            <div class="dm-row-top">
              <strong>{{ m.title }}</strong>
              <span class="dm-badge ok">302 Direct · HTTP 206</span>
              <code class="mono dm-muted">{{ m.cdnMs }} ms</code>
            </div>
            <span class="dm-sub">115cdn-vip-sz.115.com · Infuse / Jellyfin 原画直通（零转码）</span>
          </div>
          <button type="button" class="dm-btn sm" @click="ctrl.runDiagnose(m)">重新测速</button>
        </article>
      </div>
    </template>

    <template v-else>
      <div class="dm-list">
        <article v-for="c in s.cacheEntries" :key="c.key" class="dm-card dm-row-card">
          <div class="dm-row-main">
            <div class="dm-row-top">
              <Database :size="14" class="dm-accent-ic" />
              <strong>{{ c.title }}</strong>
              <code class="mono dm-chip">{{ c.key }}</code>
              <span class="dm-chip accent">命中 {{ c.hits }} 次</span>
            </div>
            <span class="dm-sub">{{ c.kind }} · {{ c.ttl }}</span>
          </div>
          <button type="button" class="dm-btn danger sm" @click="deleteCache(c.key)">
            <Trash2 :size="13" /> 清除缓存
          </button>
        </article>
      </div>
    </template>
  </div>

  <!-- 5. POLICIES -->
  <div v-else-if="s.section === 'policies'" class="dm-stack">
    <div class="dm-head">
      <div>
        <span class="dm-kicker">ORGANIZATION POLICIES</span>
        <h2>洗版策略、命名模板与分类沙盒</h2>
      </div>
      <div class="dm-tabs">
        <button type="button" :class="{ active: s.policyTab === 'version' }" @click="s.policyTab = 'version'">版本策略</button>
        <button type="button" :class="{ active: s.policyTab === 'templates' }" @click="s.policyTab = 'templates'">命名模板预览</button>
        <button type="button" :class="{ active: s.policyTab === 'classification' }" @click="s.policyTab = 'classification'">二级分类沙盒</button>
      </div>
    </div>

    <article v-if="s.policyTab === 'version'" class="dm-card">
      <div class="dm-card-head">
        <strong>整理写入模式</strong>
        <button type="button" class="dm-btn primary sm" @click="ctrl.toast('整理与版本策略已保存（演示）', 'ok')">保存策略</button>
      </div>
      <div class="dm-actions">
        <button
          v-for="m in ['copy', 'hardlink', 'symlink', 'move']"
          :key="m"
          type="button"
          class="dm-btn"
          :class="{ primary: s.settings.mode === m }"
          @click="s.settings.mode = m; ctrl.toast(`已切换写入模式为 ${m}`, 'info')"
        >
          {{ m === 'copy' ? '复制 (copy)' : m === 'hardlink' ? '硬链接 (hardlink)' : m === 'symlink' ? '软链接 (symlink)' : '移动 (move)' }}
        </button>
      </div>
    </article>

    <article v-else-if="s.policyTab === 'templates'" class="dm-card dm-stack" style="gap: 12px">
      <div class="dm-actions">
        <button
          v-for="tk in ['{{title}}', '{{year}}', '{{season}}', '{{season_episode}}', '{{videoFormat}}', '{{fileExt}}']"
          :key="tk"
          type="button"
          class="dm-btn sm mono"
          @click="insertVar(tk)"
        >
          + {{ tk }}
        </button>
      </div>
      <input v-model="s.templateText" class="dm-input mono" />
      <div class="dm-preview-box">
        <span class="dm-kicker">实时渲染输出路径</span>
        <code class="mono">{{ renderedTemplate }}</code>
      </div>
    </article>

    <article v-else class="dm-card dm-stack" style="gap: 12px">
      <div class="dm-actions">
        <button type="button" class="dm-btn sm" :class="{ primary: s.classKind === 'tv' }" @click="s.classKind = 'tv'; testClassification()">
          测试剧集（沧元图）
        </button>
        <button type="button" class="dm-btn sm" :class="{ primary: s.classKind === 'movie' }" @click="s.classKind = 'movie'; testClassification()">
          测试电影（沙丘 2）
        </button>
      </div>
      <div class="dm-preview-box">
        <span class="dm-sub">输入样本：{{ s.classSample }}</span>
        <strong class="mono" style="margin-top: 4px">命中目录 → {{ s.classResult }}</strong>
      </div>
    </article>
  </div>

  <!-- 6. SETTINGS -->
  <div v-else-if="s.section === 'settings'" class="dm-stack">
    <div class="dm-head">
      <div>
        <span class="dm-kicker">SYSTEM SETTINGS</span>
        <h2>系统设置与集成中心</h2>
      </div>
      <div class="dm-tabs">
        <button type="button" :class="{ active: s.settingsTab === 'pan' }" @click="s.settingsTab = 'pan'">115 &amp; OAuth</button>
        <button type="button" :class="{ active: s.settingsTab === 'proxy' }" @click="s.settingsTab = 'proxy'">网络代理探测</button>
        <button type="button" :class="{ active: s.settingsTab === 'cms' }" @click="s.settingsTab = 'cms'">CMS 迁移</button>
        <button type="button" :class="{ active: s.settingsTab === 'wecom' }" @click="s.settingsTab = 'wecom'">企业微信</button>
      </div>
    </div>

    <article v-if="s.settingsTab === 'proxy'" class="dm-card dm-stack" style="gap: 14px">
      <div class="dm-card-head">
        <div>
          <strong>6 项上游服务连通与延迟探测</strong>
          <p class="dm-sub">点击单个或全部按钮实时体验网络测速反馈</p>
        </div>
        <button type="button" class="dm-btn primary sm" @click="ctrl.probeSpeedTest()">
          <Wifi :size="13" /> 探测全部 6 项服务
        </button>
      </div>
      <div class="dm-probe-grid">
        <div v-for="p in s.probes" :key="p.id" class="dm-probe-tile">
          <div>
            <strong>{{ p.name }}</strong>
            <div class="dm-sub mono">{{ p.busy ? '探测中…' : `HTTP 200 · ${p.ms} ms` }}</div>
          </div>
          <button type="button" class="dm-btn sm" :disabled="p.busy" @click="ctrl.probeSpeedTest(p.id)">测试</button>
        </div>
      </div>
    </article>

    <article v-else class="dm-card dm-stack" style="gap: 12px">
      <div class="dm-switch-item" @click="s.settings.autoSync = !s.settings.autoSync; ctrl.toast('已切换自动增量同步开关', 'info')">
        <div><strong>定时增量同步（每 10 分钟）</strong><div class="dm-sub">后台自动同步 115 媒体库变更至本地 STRM</div></div>
        <span class="dm-toggle" :class="{ on: s.settings.autoSync }" />
      </div>
      <div class="dm-switch-item" @click="s.settings.proxyImages = !s.settings.proxyImages; ctrl.toast('已切换 TMDB 图片代理开关', 'info')">
        <div><strong>TMDB 图片走代理（修复海报下载 EOF）</strong><div class="dm-sub">开启后可稳定下载 image.tmdb.org 海报与剧照</div></div>
        <span class="dm-toggle" :class="{ on: s.settings.proxyImages }" />
      </div>
      <div class="dm-switch-item" @click="s.settings.cmsReadOnly = !s.settings.cmsReadOnly; ctrl.toast('已切换 CMS 迁移只读开关（演示）', 'warn')">
        <div><strong>CMS 迁移只读保护模式</strong><div class="dm-sub">迁移期间拦截所有写入，仅保留播放与只读继承</div></div>
        <span class="dm-toggle" :class="{ on: s.settings.cmsReadOnly }" />
      </div>
      <div style="display: flex; justify-content: flex-end">
        <button type="button" class="dm-btn primary" @click="ctrl.toast('演示设置已保存生效', 'ok')">
          <Check :size="14" /> 保存配置
        </button>
      </div>
    </article>
  </div>

  <!-- INTERACTIVE 302 DIAGNOSE & MEDIA DETAIL DRAWER -->
  <div v-if="s.drawerMedia" class="dm-overlay" @click.self="s.drawerMedia = null">
    <div class="dm-drawer">
      <div class="dm-card-head">
        <div>
          <span class="dm-kicker">MEDIA INSPECTOR &amp; 302 PROBE</span>
          <h3>{{ s.drawerMedia.title }} ({{ s.drawerMedia.year }})</h3>
        </div>
        <button type="button" class="dm-btn sm" @click="s.drawerMedia = null"><X :size="14" /></button>
      </div>

      <div class="dm-preview-box">
        <span class="dm-kicker">本地 STRM 路径</span>
        <code class="mono">{{ s.drawerMedia.strmPath }}</code>
        <span class="dm-kicker" style="margin-top: 8px">115 云端原片</span>
        <code class="mono">{{ s.drawerMedia.cloudPath }}</code>
      </div>

      <div class="dm-preview-box">
        <div class="dm-card-head" style="margin-bottom: 6px">
          <strong>单文件 302 播放直链诊断</strong>
          <button type="button" class="dm-btn primary sm" :disabled="s.diagnoseBusy" @click="ctrl.runDiagnose(s.drawerMedia)">
            <RefreshCw :size="13" :class="{ spin: s.diagnoseBusy }" /> 重新诊断
          </button>
        </div>
        <div v-if="s.diagnoseBusy" class="dm-sub">正在签名 115 直链并探测 CDN Range 支持…</div>
        <div v-else-if="s.diagnoseResult" class="dm-diag-grid mono">
          <div><span>状态</span><strong style="color: var(--d-ok, #10b981)">HTTP 206 OK</strong></div>
          <div><span>CDN 节点</span><strong>{{ s.diagnoseResult.cdnHost }}</strong></div>
          <div><span>起播耗时</span><strong>{{ s.diagnoseResult.ms }} ms</strong></div>
          <div><span>断点拖拽</span><strong>Range 支持</strong></div>
        </div>
      </div>
    </div>
  </div>

  <!-- INTERACTIVE COMMAND PALETTE (⌘K) -->
  <div v-if="s.commandOpen" class="dm-overlay" @click.self="s.commandOpen = false">
    <div class="dm-cmd-modal">
      <div class="dm-cmd-top">
        <Search :size="16" />
        <input
          v-model="s.commandQuery"
          class="dm-cmd-input"
          placeholder="搜索页面，或直接粘贴 115 分享链接回车投递…"
          autofocus
          @keyup.enter="
            s.commandQuery.includes('115')
              ? (ctrl.submitShare(s.commandQuery), (s.commandQuery = ''), (s.commandOpen = false))
              : filteredCommands[0] && ((s.section = filteredCommands[0].section), (s.commandOpen = false))
          "
        />
        <button type="button" class="dm-btn sm" @click="s.commandOpen = false">ESC</button>
      </div>
      <div class="dm-cmd-list">
        <button
          v-for="item in filteredCommands"
          :key="item.section"
          type="button"
          class="dm-cmd-row"
          @click="s.section = item.section; s.commandOpen = false; s.commandQuery = ''"
        >
          <strong>{{ item.label }}</strong>
          <small>{{ item.hint }}</small>
        </button>
      </div>
    </div>
  </div>

  <!-- INTERACTIVE TOAST STACK -->
  <div class="dm-toasts">
    <div v-for="t in s.toasts" :key="t.id" class="dm-toast" :class="t.tone">
      <Sparkles :size="14" />
      <span>{{ t.text }}</span>
    </div>
  </div>
</template>

<style scoped>
.dm-stack { display: flex; flex-direction: column; gap: 16px; }
.dm-head { display: flex; align-items: flex-end; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
.dm-head h2 { font-size: 21px; font-weight: 700; margin-top: 2px; }
.dm-kicker { font-size: 10.5px; font-weight: 750; letter-spacing: 0.12em; color: var(--d-accent); display: block; }
.dm-sub { font-size: 12.5px; color: var(--d-sub); }
.dm-muted { color: var(--d-muted); }
.dm-accent-ic { color: var(--d-accent); flex-shrink: 0; }

.dm-tabs {
  display: inline-flex; gap: 4px; padding: 4px; border-radius: var(--d-radius-sm, 10px);
  border: 1px solid var(--d-border); background: var(--d-surface);
}
.dm-tabs button {
  height: 32px; padding: 0 12px; border: 0; border-radius: calc(var(--d-radius-sm, 10px) - 3px);
  background: transparent; color: var(--d-sub); font-size: 12.5px; font-weight: 600;
}
.dm-tabs button.active { background: var(--d-accent); color: var(--d-on-accent, #fff); }

.dm-card {
  border-radius: var(--d-radius, 16px);
  border: 1px solid var(--d-border);
  background: var(--d-surface);
  backdrop-filter: var(--d-blur, none);
  box-shadow: var(--d-shadow, none);
  padding: 16px 18px;
}

.dm-card-head { display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; }
.dm-inline-form { display: flex; gap: 10px; flex-wrap: wrap; }
.dm-input {
  flex: 1; min-width: 220px; height: 38px; padding: 0 12px;
  border-radius: var(--d-radius-sm, 10px); border: 1px solid var(--d-border);
  background: var(--d-elev); color: var(--d-text); font-size: 13px;
}
.dm-btn {
  display: inline-flex; align-items: center; gap: 6px; height: 36px; padding: 0 13px;
  border-radius: var(--d-radius-sm, 10px); border: 1px solid var(--d-border);
  background: var(--d-elev); color: var(--d-text); font-size: 12.5px; font-weight: 600; white-space: nowrap;
}
.dm-btn.sm { height: 30px; padding: 0 10px; font-size: 12px; }
.dm-btn.primary { border-color: transparent; background: var(--d-accent-grad, var(--d-accent)); color: var(--d-on-accent, #fff); }
.dm-btn.danger { color: #f87171; border-color: rgba(248, 113, 113, 0.35); background: rgba(248, 113, 113, 0.12); }

.dm-toolbar { display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; }
.dm-actions { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.dm-list { display: flex; flex-direction: column; gap: 10px; }
.dm-row-card { display: flex; align-items: center; justify-content: space-between; gap: 14px; flex-wrap: wrap; }
.dm-row-main { flex: 1; min-width: 240px; display: flex; flex-direction: column; gap: 6px; }
.dm-row-top { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; font-size: 13.5px; }
.dm-row-actions { display: flex; align-items: center; gap: 8px; }
.dm-path { font-size: 11.5px; color: var(--d-muted); word-break: break-all; }

.dm-chip {
  font-size: 11px; font-weight: 600; padding: 2px 8px; border-radius: 6px;
  background: var(--d-elev); border: 1px solid var(--d-border); color: var(--d-sub);
}
.dm-chip.accent { color: var(--d-accent); border-color: var(--d-accent-border, var(--d-border)); background: var(--d-accent-soft); }

.dm-badge { font-size: 11.5px; font-weight: 650; padding: 2px 9px; border-radius: 999px; }
.dm-badge.ok { background: rgba(16, 185, 129, 0.14); color: #10b981; }
.dm-badge.info { background: rgba(59, 130, 246, 0.14); color: #3b82f6; }
.dm-badge.warn { background: rgba(245, 158, 11, 0.16); color: #f59e0b; }
.dm-badge.danger { background: rgba(248, 113, 113, 0.16); color: #f87171; }

.dm-bar { height: 6px; border-radius: 999px; background: var(--d-elev); overflow: hidden; }
.dm-bar-fill { height: 100%; background: var(--d-accent-grad, var(--d-accent)); transition: width 0.35s ease; }

.dm-exec-card { display: flex; flex-direction: column; gap: 10px; }
.dm-exec-card.failed { border-color: rgba(248, 113, 113, 0.38); }
.dm-err-box {
  display: flex; align-items: flex-start; gap: 9px; padding: 10px 12px; border-radius: 10px;
  background: rgba(248, 113, 113, 0.12); border: 1px solid rgba(248, 113, 113, 0.28); font-size: 12.5px;
}
.dm-err-box svg { color: #f87171; flex-shrink: 0; margin-top: 2px; }

.dm-log-row {
  display: flex; align-items: center; gap: 10px; padding: 9px 10px;
  border-radius: 9px; background: var(--d-elev); font-size: 12.5px;
}

.dm-preview-box {
  padding: 12px 14px; border-radius: 11px; background: var(--d-elev);
  border: 1px solid var(--d-border); display: flex; flex-direction: column; gap: 5px; font-size: 12.5px;
}
.dm-preview-box code { word-break: break-all; }

.dm-probe-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; }
.dm-probe-tile {
  display: flex; align-items: center; justify-content: space-between; gap: 8px;
  padding: 12px; border-radius: 11px; background: var(--d-elev); border: 1px solid var(--d-border); font-size: 13px;
}

.dm-switch-item {
  display: flex; align-items: center; justify-content: space-between; gap: 12px;
  padding: 12px 14px; border-radius: 11px; background: var(--d-elev); border: 1px solid var(--d-border); cursor: pointer;
}
.dm-toggle {
  width: 40px; height: 22px; border-radius: 999px; background: rgba(148, 163, 184, 0.35);
  position: relative; flex-shrink: 0; transition: background 0.18s ease;
}
.dm-toggle::after {
  content: ''; position: absolute; top: 3px; left: 3px; width: 16px; height: 16px;
  border-radius: 50%; background: #fff; transition: transform 0.18s ease;
}
.dm-toggle.on { background: var(--d-accent); }
.dm-toggle.on::after { transform: translateX(18px); }

.dm-empty { display: flex; flex-direction: column; align-items: center; gap: 8px; padding: 38px 20px; text-align: center; }

/* Overlay / Drawer / Command */
.dm-overlay {
  position: fixed; inset: 0; z-index: 260; background: rgba(2, 6, 23, 0.62); backdrop-filter: blur(5px);
  display: grid; place-items: center; padding: 20px;
}
.dm-drawer, .dm-cmd-modal {
  width: min(560px, 100%); border-radius: 18px; border: 1px solid var(--d-border);
  background: var(--d-surface-solid, var(--d-surface)); color: var(--d-text);
  padding: 18px 20px; display: flex; flex-direction: column; gap: 14px; box-shadow: 0 28px 80px rgba(0, 0, 0, 0.48);
}
.dm-diag-grid { display: grid; grid-template-columns: repeat(2, 1fr); gap: 8px; font-size: 12px; }
.dm-diag-grid div { display: flex; flex-direction: column; gap: 2px; padding: 8px; border-radius: 8px; background: var(--d-surface); }
.dm-diag-grid span { font-size: 10.5px; color: var(--d-muted); }

.dm-cmd-top { display: flex; align-items: center; gap: 10px; border-bottom: 1px solid var(--d-border); padding-bottom: 10px; }
.dm-cmd-input { flex: 1; border: 0; background: transparent; color: var(--d-text); font-size: 14px; outline: none; }
.dm-cmd-list { display: flex; flex-direction: column; gap: 4px; }
.dm-cmd-row {
  display: flex; align-items: center; justify-content: space-between; gap: 10px;
  padding: 10px 12px; border-radius: 10px; border: 0; background: transparent; color: var(--d-text); text-align: left;
}
.dm-cmd-row:hover { background: var(--d-elev); }
.dm-cmd-row small { color: var(--d-muted); font-size: 12px; }

.dm-toasts {
  position: fixed; right: 20px; bottom: 20px; z-index: 280;
  display: flex; flex-direction: column; gap: 8px; pointer-events: none;
}
.dm-toast {
  display: inline-flex; align-items: center; gap: 8px; padding: 10px 14px; border-radius: 12px;
  background: rgba(15, 23, 42, 0.92); color: #f8fafc; border: 1px solid rgba(255, 255, 255, 0.16);
  box-shadow: 0 12px 30px rgba(0, 0, 0, 0.35); font-size: 12.5px; font-weight: 600;
}
.dm-toast.ok svg { color: #34d399; }
.dm-toast.info svg { color: #38bdf8; }
.dm-toast.warn svg { color: #fbbf24; }

@media (max-width: 820px) {
  .dm-probe-grid { grid-template-columns: 1fr; }
}
</style>

<script setup lang="ts">
import { Check, ChevronLeft, ChevronRight, FolderSync, RefreshCw, RotateCcw, Search, ShieldCheck, Square, Subtitles } from 'lucide-vue-next'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { subtitlesApi, type SubtitleScope, type SubtitleSettings, type SubtitleStatus, type SubtitleView } from '../../api/subtitles'
import StatusBadge from '../../components/StatusBadge.vue'
import { canWrite, isAdmin, pushToast, reportError } from '../../stores/app'
import { formatBytes, formatDateTime, type BadgeTone } from '../../utils/format'

const data = ref<SubtitleView>()
const opts = ref<SubtitleSettings>()
const busy = ref(false)
const loading = ref(false)
const query = ref('')
const filter = ref('all')
const page = ref(1)
const pageSize = 15
const pageCount = computed(() => Math.max(1, Math.ceil((data.value?.total || 0) / pageSize)))
const job = computed(() => data.value?.progress)
const writeLocked = computed(() => busy.value || !canWrite.value || job.value?.running)
const dirty = computed(() => JSON.stringify(opts.value) !== JSON.stringify(data.value?.settings))
const states: Record<SubtitleStatus, { title: string; tone: BadgeTone }> = {
  synced: { title: '已同步', tone: 'ok' }, pending: { title: '待检查', tone: 'neutral' },
  failed: { title: '失败', tone: 'danger' }, protected: { title: '保留本地', tone: 'warn' },
  empty: { title: '未匹配', tone: 'neutral' },
}
const options = [
  ['auto', '自动同步', '入库整理或 115 目录同步后，在后台查找外挂字幕。'],
  ['detect', '识别语言', '根据字幕内容区分简体、繁体和双语。关闭后按文件名判断。'],
  ['utf8', '转换为 UTF-8', '下载时转换 GB18030、Big5 和 UTF-16，保留 ASS 样式。'],
  ['refresh', '主动刷新 Jellyfin', '只刷新有新字幕的条目。已启用实时监控时可关闭。'],
] as const
const trackLabels = { written: '已写入', reused: '已复用', retained: '保留已下载', failed: '同步失败', protected: '已保护' }
let poll: ReturnType<typeof setTimeout> | undefined
let searchTimer: ReturnType<typeof setTimeout> | undefined
let generation = 0
let disposed = false
async function load(manual = false) {
  if (!isAdmin.value || disposed) return
  const version = ++generation
  if (manual) loading.value = true
  clearTimeout(poll)
  try {
    const res = await subtitlesApi.list(query.value.trim(), filter.value, page.value, pageSize)
    if (disposed || version !== generation) return
    if (!opts.value || !dirty.value) opts.value = { ...res.settings, formats: [...res.settings.formats] }
    data.value = res
    if (page.value > pageCount.value) {
      page.value = pageCount.value
      void load()
    }
  } catch (err) {
    if (manual || !data.value) reportError(err, '读取字幕同步记录失败')
  } finally {
    if (!disposed && version === generation) {
      loading.value = false
      if (data.value) poll = setTimeout(() => void load(), job.value?.running ? 1700 : 20000)
    }
  }
}
async function save() {
  if (!opts.value || !opts.value.formats.length || writeLocked.value) return
  busy.value = true
  try {
    const result = await subtitlesApi.save(opts.value)
    if (data.value) data.value.settings = result
    pushToast('字幕策略已保存', 'ok')
  } catch (err) { reportError(err, '保存字幕策略失败') }
  finally { busy.value = false }
}
async function sync(scope: SubtitleScope | 'stop', id?: string) {
  if (busy.value || !canWrite.value || !data.value) return
  busy.value = true
  try {
    data.value.progress = scope === 'stop' ? await subtitlesApi.stop() : await subtitlesApi.sync(scope, id)
    pushToast(scope === 'stop' ? '正在停止，已下载的字幕会保留' : '已开始字幕同步', 'info')
    await load()
  } catch (err) { reportError(err, '字幕任务提交失败') }
  finally { busy.value = false }
}
function go(n: number) { page.value = n; void load(true) }
watch([query, filter], () => {
  clearTimeout(searchTimer)
  searchTimer = setTimeout(() => go(1), 250)
})
onMounted(() => void load(true))
onUnmounted(() => { disposed = true; clearTimeout(poll); clearTimeout(searchTimer) })
</script>

<template>
  <div v-if="!isAdmin" class="empty-state">仅管理员可管理外挂字幕</div>
  <template v-else-if="data && opts">
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title"><Subtitles :size="16" /> 外挂字幕同步</h2>
          <p class="card-desc">视频保持 STRM 直连，字幕保存到同一目录。仅同步与当前视频版本匹配的文件。</p>
        </div>
        <div class="actions">
          <button v-if="job?.running" class="btn" :disabled="busy || !canWrite" @click="sync('stop')"><Square :size="13" /> 停止任务</button>
          <template v-else>
            <button v-if="data.summary.failed" class="btn" :disabled="writeLocked || dirty" @click="sync('failed')"><RotateCcw :size="14" /> 重试失败项</button>
            <button class="btn" :disabled="writeLocked || dirty" @click="sync('missing')">补全缺失</button>
            <button class="btn btn-primary" :disabled="writeLocked || dirty" @click="sync('all')"><FolderSync :size="15" /> 扫描全库</button>
          </template>
        </div>
      </div>
      <div class="sub-content">
        <div class="metrics">
          <button type="button" :class="{ picked: filter === 'all' }" @click="filter = 'all'"><span>STRM 成品</span><b>{{ data.summary.total }}</b></button>
          <button v-for="(state, key) in states" :key="key" type="button" :class="{ picked: filter === key }" @click="filter = key"><span>{{ state.title }}</span><b>{{ data.summary[key] }}</b></button>
        </div>
        <div class="summary"><span>本地同步字幕 <strong>{{ data.summary.tracks }}</strong> 份 · {{ formatBytes(data.summary.bytes) }}</span><span>全库扫描会检查所有版本匹配和云端更新。补全缺失会跳过本地完整的已同步条目。</span></div>
        <div v-if="job && (job.running || job.finished_at)" class="progress-box" aria-live="polite">
          <div class="summary"><strong>{{ job.running ? '正在同步' : '上次任务 · ' + formatDateTime(job.finished_at) }}　{{ job.done }} / {{ job.total }}</strong>
            <span>新增或更新 {{ job.written }} 份 · 复用 {{ job.reused }} 份 · 保留 {{ job.protected }} 份 · 未匹配 {{ job.empty }} 项 · 失败 {{ job.failed }} 项</span>
          </div>
          <progress v-if="job.running" :value="job.done" :max="job.total || 1" />
          <div v-if="job.current" class="note">{{ job.current }}</div>
          <div v-if="job.message" class="note">{{ job.message }}</div>
        </div>
      </div>
    </section>

    <section class="card">
      <div class="card-header">
        <div><h2 class="card-title">同步策略</h2><p class="card-desc"><ShieldCheck :size="14" /> 手动添加或修改过的字幕始终保留。换版或删除时只清理未改动的自动字幕。</p></div>
        <button class="btn btn-primary" :disabled="writeLocked || !dirty || !opts.formats.length" @click="save"><Check :size="14" /> 保存策略</button>
      </div>
      <div class="sub-content">
        <div class="options">
          <div v-for="[key,title,desc] in options" :key="key" class="option">
            <div><strong>{{ title }}</strong><p class="card-desc">{{ desc }}</p></div>
            <button role="switch" type="button" class="switch" :aria-label="title" :aria-checked="opts[key]" :class="{ on: opts[key] }" :disabled="writeLocked" @click="opts[key] = !opts[key]" />
          </div>
        </div>
        <div class="formats">
          <strong>同步格式</strong>
          <label v-for="f in ['srt','ass','ssa','vtt']" :key="f"><input v-model="opts.formats" type="checkbox" :value="f" :disabled="writeLocked" />{{ f.toUpperCase() }}</label>
          <span v-if="!opts.formats.length" class="note">至少选择一种格式</span>
          <span v-else-if="dirty" class="note">请先保存策略再同步</span>
          <small v-else>单份上限 8 MiB · 取消格式会停止后续同步，保留已下载文件</small>
        </div>
      </div>
    </section>

    <section class="card">
      <div class="card-header">
        <div><h2 class="card-title">同步记录</h2><p class="card-desc">每个视频显示最近一次检查结果，展开可查看字幕来源。</p></div>
        <div class="actions">
          <label class="search"><Search :size="14" /><input v-model="query" class="input" type="search" placeholder="搜索片名、季集或字幕" aria-label="搜索字幕" maxlength="150" /></label>
          <select v-model="filter" class="input" aria-label="字幕状态"><option value="all">全部状态</option><option v-for="(state,key) in states" :key="key" :value="key">{{ state.title }}</option></select>
          <button class="btn" aria-label="刷新列表" title="刷新列表" @click="load(true)"><RefreshCw :size="14" :class="{ spin: loading }" /></button>
        </div>
      </div>
      <div class="sub-content records">
        <div v-if="!data.items.length" class="empty-state">{{ query || filter !== 'all' ? '暂无符合筛选条件的视频' : '尚无可同步的 STRM 成品' }}</div>
        <div v-for="item in data.items" :key="item.remote_id" class="record">
          <details>
            <summary>
              <span class="name">{{ item.output.split('/').pop() }}</span>
              <span v-for="t in item.tracks" :key="t.source_id" class="chip">{{ t.label || '字幕' }} · {{ t.source.split('.').pop()?.toUpperCase() }}</span>
              <div v-if="item.reason" class="note">{{ item.reason }}</div>
            </summary>
            <small>{{ item.output }}</small>
            <div v-for="t in item.tracks" :key="t.source_id" class="track">
              <strong>{{ t.file || t.source }}</strong>
              <small>115 · {{ t.source }}</small>
              <small>{{ trackLabels[t.state] }}　{{ t.encoding }}　{{ t.bytes ? formatBytes(t.bytes) : '' }}　{{ t.reason }}</small>
            </div>
          </details>
          <div class="record-status">
            <StatusBadge :label="states[item.status].title" :tone="states[item.status].tone" />
            <small v-if="item.status !== 'pending'">{{ formatDateTime(item.updated_at) }}</small>
          </div>
          <button class="btn btn-sm" :disabled="writeLocked || dirty" @click="sync('item', item.remote_id)">{{ item.status === 'failed' ? '重试' : '同步' }}</button>
        </div>
        <div class="summary">
          <span>共 {{ data.total }} 项 · 第 {{ page }} / {{ pageCount }} 页</span>
          <div class="actions">
            <button class="btn btn-sm" :disabled="page <= 1" aria-label="上一页" @click="go(page-1)"><ChevronLeft :size="15" /></button>
            <button class="btn btn-sm" :disabled="page >= pageCount" aria-label="下一页" @click="go(page+1)"><ChevronRight :size="15" /></button>
          </div>
        </div>
      </div>
    </section>
  </template>
  <div v-else class="card empty-state"><span v-if="loading">正在加载字幕管理…</span><button v-else class="btn" @click="load(true)">重新加载</button></div>
</template>

<style scoped>
.sub-content { padding: 16px 20px; display: grid; gap: 14px; font-size: 13px; }
.actions, .formats, .formats label, .card-title, .summary { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.metrics { display: grid; grid-template-columns: repeat(6, minmax(0, 1fr)); gap: 10px; }
.metrics button { display: grid; gap: 6px; color: var(--text-secondary); border: 1px solid var(--border-subtle); border-radius: 12px; text-align: left; background: var(--bg-elevated); padding: 14px; cursor: pointer; font-size: 12px; }
.metrics button.picked, .metrics button:hover { color: var(--accent); background: var(--accent-soft); border-color: var(--accent-border); }
.metrics b { font-size: 22px; font-variant-numeric: tabular-nums; }
.summary { justify-content: space-between; color: var(--text-secondary); font-size: 12px; line-height: 1.65; }
.progress-box, .track { padding: 12px; background: var(--bg-inset); border-radius: 10px; overflow-wrap: anywhere; }
.progress-box progress { width: 100%; height: 7px; accent-color: var(--accent); }
.options { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 18px 30px; }
.option { display: flex; gap: 15px; align-items: center; justify-content: space-between; }
.option .switch { flex-shrink: 0; }
.formats { padding-top: 14px; border-top: 1px solid var(--border-subtle); gap: 10px 16px; }
.formats input { accent-color: var(--accent); }
small, .note { color: var(--text-muted); font-size: 12px; line-height: 1.55; }
.note { margin-top: 4px; }
.search { display: flex; align-items: center; position: relative; }
.search svg { position: absolute; left: 9px; color: var(--text-muted); }
.search input { padding-left: 28px; width: 220px; }
.actions select { width: auto; }
.records { gap: 0; padding-top: 0; }
.record { display: grid; grid-template-columns: minmax(0,1fr) auto auto; gap: 14px; align-items: center; padding: 13px 0; border-bottom: 1px solid var(--border-subtle); }
.record details { min-width: 0; overflow-wrap: anywhere; color: var(--text-secondary); }
.record summary { cursor: pointer; line-height: 1.6; }
.name { font-weight: 600; color: var(--text-primary); }
.record .chip { margin-left: 7px; }
.record-status { display: grid; gap: 4px; justify-items: end; min-width: 82px; }
.track { display: grid; gap: 4px; margin: 8px 0; }
.records .summary { padding-top: 14px; }
@media(max-width: 950px) {
  .metrics { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .options { grid-template-columns: minmax(0, 1fr); }
}
@media(max-width: 640px) {
  .sub-content { padding: 12px; }
  .metrics { gap: 6px; }
  .metrics button { padding: 10px; }
  .metrics b { font-size: 19px; }
  .actions { max-width: 100%; }
  .search, .search input { width: 100%; }
  .record { grid-template-columns: minmax(0,1fr) auto; gap: 8px; }
  .record details { grid-column: 1/-1; }
  .record-status { display: flex; gap: 10px; align-items: center; }
}
</style>

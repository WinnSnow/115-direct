<script setup lang="ts">
import { CheckCircle2, Images, RefreshCw, Sparkles, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { organizeApi } from '../api/endpoints'
import type { RescrapeJob, RescrapeMode, RescrapePreview, RescrapeScope, RescrapeSelection } from '../api/types'
import { canWrite, pushToast } from '../stores/app'
import ScrapeMeter from './ScrapeMeter.vue'

const props = defineProps<{ selection: RescrapeSelection }>()
const emit = defineEmits<{ close: []; done: [] }>()
const scopes = [
  { id: 'selection', label: '仅此集' },
  { id: 'season', label: '本季' },
  { id: 'title', label: '整部剧' },
] as const
const scope = ref<RescrapeScope>('selection')
const mode = ref<RescrapeMode>('refresh')
const preview = ref<RescrapePreview | null>(null)
const canExpand = ref(false)
const panel = ref<HTMLElement | null>(null)
const loading = ref(false)
const submitting = ref(false)
const job = ref<RescrapeJob | null>(null)
const error = ref('')
const running = computed(() => job.value && !['completed', 'failed'].includes(job.value.status))
const result = computed(() => job.value?.result)
let generation = 0
let timer = 0
const trigger = document.activeElement

async function loadPreview(next: RescrapeScope) {
  if (submitting.value || job.value) return
  const current = ++generation
  scope.value = next
  preview.value = null
  error.value = ''
  loading.value = true
  try {
    const data = await organizeApi.previewRescrape(props.selection, next)
    if (current !== generation) return
    preview.value = data
    canExpand.value = data.can_expand
  } catch (err) {
    if (current === generation) error.value = err instanceof Error ? err.message : '读取刮削范围失败'
  } finally {
    if (current === generation) loading.value = false
  }
}

async function poll() {
  if (!job.value || !running.value || loading.value) return
  const current = generation
  loading.value = true
  error.value = ''
  try {
    const latest = await organizeApi.rescrapeStatus(job.value.id)
    if (current !== generation) return
    job.value = latest
    if (running.value) {
      timer = window.setTimeout(poll, 1000)
    } else {
      window.dispatchEvent(new Event('scrape-changed'))
      emit('done')
    }
  } catch (err) {
    if (current === generation) error.value = err instanceof Error ? err.message : '暂时读不到任务状态'
  } finally {
    if (current === generation) loading.value = false
  }
}

async function submit() {
  if (!canWrite.value || !preview.value || loading.value || submitting.value || job.value) return
  const current = generation
  submitting.value = true
  error.value = ''
  try {
    const data = await organizeApi.executeRescrape(props.selection, scope.value, mode.value, preview.value.digest)
    window.dispatchEvent(new Event('scrape-changed'))
    if (current !== generation) return
    job.value = data
    if (running.value) timer = window.setTimeout(poll, 450)
    else emit('done')
  } catch (err) {
    if (current !== generation) return
    preview.value = null
    error.value = err instanceof Error ? err.message : '提交重新刮削失败'
  } finally {
    submitting.value = false
  }
}

function close() {
  if (submitting.value) return
  if (running.value) {
    window.dispatchEvent(new Event('scrape-changed'))
    pushToast('后台刮削中，可在页面顶部查看进度', 'ok')
  }
  emit('close')
}

onMounted(() => {
  panel.value?.focus({ preventScroll: true })
  void loadPreview('selection')
})
onBeforeUnmount(() => {
  generation++
  window.clearTimeout(timer)
  if (trigger instanceof HTMLElement && trigger.isConnected) trigger.focus({ preventScroll: true })
})
</script>

<template>
  <Teleport to="body">
    <div class="modal-backdrop" @click.self="close" @keydown.esc.stop="close">
      <section ref="panel" class="modal-panel rescrape" tabindex="-1" role="dialog" aria-modal="true" aria-label="重新刮削">
        <div class="modal-header">
          <div>
            <h2 class="card-title"><Sparkles :size="17" /> 重新刮削</h2>
            <p class="card-desc">沿用当前匹配，跳过本地缓存，重新从 TMDB 获取资料。</p>
          </div>
          <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭重新刮削" :disabled="submitting" @click="close">
            <X :size="16" />
          </button>
        </div>
        <div class="modal-body">
          <div v-if="canExpand && !job" class="tab-bar" role="group" aria-label="刮削范围">
            <button
              v-for="opt in scopes" :key="opt.id" type="button" class="tab-btn" :class="{ active: scope === opt.id }"
              :aria-pressed="scope === opt.id" :disabled="submitting" @click="scope !== opt.id && loadPreview(opt.id)"
            >{{ opt.label }}</button>
          </div>
          <div v-if="loading && !job" class="progress" role="status"><RefreshCw :size="16" class="spin" /> 正在核对本地成品…</div>
          <div v-if="preview" class="scope-box">
            <div class="count num">
              范围：{{ preview.titles }} 部<span v-if="preview.seasons"> · {{ preview.seasons }} 季</span> · {{ preview.files }} 个文件
            </div>
            <ul>
              <li v-for="(name, index) in preview.names" :key="index" :title="name">{{ name }}</li>
              <li v-if="preview.files > preview.names.length">另有 {{ preview.files - preview.names.length }} 个文件</li>
            </ul>
            <div class="field-help">
              {{ preview.title_files ? (preview.season_files ? '含剧集及各季的公共资料' : '含作品公共资料') : preview.season_files ? '含所选季的公共资料，不改剧集根目录' : '仅处理所选单集，不改剧集及季的公共资料' }}
            </div>
          </div>
          <template v-if="preview && !job">
            <fieldset class="modes" :disabled="submitting">
              <legend class="field-label">刮削方式</legend>
              <label :class="{ chosen: mode === 'refresh' }">
                <input v-model="mode" type="radio" name="rescrape-mode" value="refresh" />
                <span><strong>更新 NFO 和图片</strong><small>刷新系统生成的资料，补齐缺失的图片。保留手工修改的文件。</small></span>
              </label>
              <label :class="{ chosen: mode === 'missing_images' }">
                <input v-model="mode" type="radio" name="rescrape-mode" value="missing_images" />
                <span><strong>只补缺图</strong><small>仅下载缺少的图片，保留全部 NFO 和已有图片。</small></span>
              </label>
            </fieldset>
            <div class="field-help">有更新时只通知 Jellyfin 刷新对应条目。不改动 STRM、115 网盘，不推送 CMS。</div>
          </template>
          <div v-if="job" class="job-result" aria-live="polite">
            <ScrapeMeter v-if="running" :job="job" :total="preview?.files" />
            <strong v-else-if="job.status === 'failed'" class="error">刮削失败：{{ job.error }}</strong>
            <strong v-else class="progress"><CheckCircle2 :size="17" /> {{ result?.failed_images || result?.missing_images ? '已处理，仍有图片未取得' : '重新刮削完成' }}</strong>
            <template v-if="result && !running">
              <div class="num">处理 {{ result.files }} 个文件 · 更新 {{ result.nfos }} 份 NFO · 写入 {{ result.images }} 张图片</div>
              <div v-if="result.jellyfin" class="field-help">{{ result.jellyfin }}</div>
              <div class="field-help">未变化 {{ result.unchanged }} · 受保护 {{ result.protected }} · 缺图 {{ result.missing_images }} · 下载失败 {{ result.failed_images }}</div>
              <div v-if="result.missing_images" class="field-help">TMDB 本次未返回部分图片地址，可稍后再选「只补缺图」。</div>
              <div v-if="result.failed_images" class="field-help">下载失败的图片已保留原文件，详情见「刮削」日志。</div>
              <div v-if="result.protected" class="field-help">已跳过手工修改或非系统管理的文件。</div>
            </template>
            <small v-if="running" class="field-help">关闭窗口后任务继续运行，可在页面顶部查看进度。</small>
          </div>
          <div v-if="error" class="error" role="alert">{{ error }}</div>
        </div>
        <div class="modal-footer">
          <button type="button" class="btn" :disabled="submitting" @click="close">{{ running ? '后台继续' : job ? '关闭' : '取消' }}</button>
          <button v-if="error" type="button" class="btn" :disabled="loading || !canWrite" @click="job ? poll() : loadPreview(scope)">
            {{ job ? '重新查询' : '重新预览' }}
          </button>
          <button v-else-if="!job" type="button" class="btn btn-primary" :disabled="!canWrite || loading || submitting || !preview?.digest" @click="submit">
            <RefreshCw v-if="submitting" :size="14" class="spin" />
            <Images v-else :size="14" />
            {{ submitting ? '提交中…' : mode === 'refresh' ? '确认重新刮削' : '确认只补缺图' }}
          </button>
        </div>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.rescrape { width: min(550px, 100%); max-height: calc(100dvh - 36px); outline: none; }
.rescrape .modal-header > div { min-width: 0; }
.rescrape .modal-header button { flex: none; }
.rescrape .modal-body > * { flex-shrink: 0; }
.card-title, .progress { display: flex; align-items: center; gap: 8px; }
.card-title svg, .progress { color: var(--accent); }
.tab-bar { align-self: flex-start; }
.scope-box { padding: 12px 14px; border-radius: var(--radius-md); background: var(--bg-inset); }
.count { font-size: 13px; font-weight: 650; }
ul { margin: 7px 0; padding: 0; list-style: none; }
li { font-size: 12.5px; line-height: 1.7; white-space: nowrap; text-overflow: ellipsis; overflow: hidden; color: var(--text-secondary); }
.modes { display: grid; gap: 8px; padding: 0; border: 0; min-width: 0; margin: 0; }
.modes legend { margin-bottom: 7px; }
.modes label { display: flex; gap: 10px; align-items: flex-start; border-radius: var(--radius-md); border: 1px solid var(--border-subtle); padding: 11px 12px; cursor: pointer; }
.modes label.chosen { border-color: var(--accent-border); background: var(--accent-soft); }
.modes input { flex-shrink: 0; margin-top: 3px; accent-color: var(--accent); }
.modes strong { font-size: 13px; }
.modes small { display: block; margin-top: 4px; color: var(--text-secondary); line-height: 1.5; }
.job-result { display: grid; gap: 9px; font-size: 13px; }
.error { color: var(--status-danger); font-size: 13px; overflow-wrap: anywhere; }
@media (max-width: 440px) {
  .rescrape .modal-header, .rescrape .modal-body, .rescrape .modal-footer { padding: 12px 14px; }
  .tab-btn { padding: 0 10px; }
}
</style>

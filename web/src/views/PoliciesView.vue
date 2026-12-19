<script setup lang="ts">
import {
  ArrowDown,
  ArrowUp,
  Check,
  Clock,
  Code2,
  FolderKanban,
  Play,
  Plus,
  RotateCcw,
  SlidersHorizontal,
  Subtitles,
  Trash2,
} from 'lucide-vue-next'
import { computed, onMounted, reactive, ref } from 'vue'
import { ingestApi, organizeApi, settingsApi } from '../api/endpoints'
import type { ClassificationConfig, ClassificationRule, OrganizationOptions } from '../api/types'
import { navigateTo, route, type PoliciesTab } from '../router'
import { isAdmin, pushToast, reportError } from '../stores/app'
import SchedulerTab from './policies/SchedulerTab.vue'
import SubtitlesTab from './policies/SubtitlesTab.vue'

const activeTab = computed<PoliciesTab>(() => {
  if (route.sub === 'templates' || route.sub === 'classification' || route.sub === 'scheduler' || route.sub === 'subtitles') return route.sub
  return 'version'
})

const options = reactive<OrganizationOptions>({
  mode: 'copy',
  movie_version_policy: 'coexist',
  tv_version_policy: 'keep',
  delete_policy: 'output',
  retire_policy: 'output',
  receive_cleanup_mode: 'disabled',
  receive_cleanup_days: 7,
  movie_template: '',
  tv_template: '',
  episode_regex: '',
})

const cleanupPreset = ref<'disabled' | 'immediate' | '3' | '7' | '10' | 'custom'>('disabled')
const savingOptions = ref(false)
const cleanupBusy = ref(false)

// Template Preview
const previewKind = ref<'movie' | 'tv'>('tv')
const sampleValues = reactive({
  title: '春花焰',
  year: '2024',
  season: '01',
  episode: '32',
  season_episode: 'S01E32',
  part: '',
  videoFormat: '2160P',
  fileExt: '.strm',
})
const templatePreviewOutput = ref('')
const templatePreviewError = ref('')
const templateVars = ['{{title}}', '{{year}}', '{{season}}', '{{season_episode}}', '{{episode}}', '{{part}}', '{{videoFormat}}', '{{fileExt}}']

// Classification
const classification = reactive<ClassificationConfig>({
  movie_root: '电影',
  tv_root: '电视剧',
  rules: [],
})
const savingClass = ref(false)
const classPreviewKind = ref<'movie' | 'tv'>('movie')
const classPreviewId = ref('')
const classPreviewResult = ref<{ title: string; root: string; subcategory: string; rule: string; needs_confirmation: boolean } | null>(null)
const classPreviewBusy = ref(false)

async function loadAll() {
  const [optRes, clsRes] = await Promise.allSettled([
    settingsApi.getOrganization(),
    settingsApi.getClassification(),
  ])
  if (optRes.status === 'fulfilled' && optRes.value) {
    Object.assign(options, optRes.value)
    cleanupPreset.value =
      options.receive_cleanup_mode === 'disabled'
        ? 'disabled'
        : options.receive_cleanup_mode === 'immediate'
          ? 'immediate'
          : [3, 7, 10].includes(options.receive_cleanup_days)
            ? (String(options.receive_cleanup_days) as '3' | '7' | '10')
            : 'custom'
  }
  if (clsRes.status === 'fulfilled' && clsRes.value) {
    classification.movie_root = clsRes.value.movie_root || '电影'
    classification.tv_root = clsRes.value.tv_root || '电视剧'
    classification.rules = (clsRes.value.rules || []).map(r => ({
      ...r,
      countries: Array.isArray(r.countries) ? r.countries : [],
      languages: Array.isArray(r.languages) ? r.languages : [],
      genres: Array.isArray(r.genres) ? r.genres : [],
    }))
  }
}

async function saveOptions() {
  savingOptions.value = true
  try {
    options.receive_cleanup_mode =
      cleanupPreset.value === 'disabled'
        ? 'disabled'
        : cleanupPreset.value === 'immediate'
          ? 'immediate'
          : 'after_days'
    if (cleanupPreset.value === '3' || cleanupPreset.value === '7' || cleanupPreset.value === '10') {
      options.receive_cleanup_days = Number(cleanupPreset.value)
    } else if (options.receive_cleanup_days < 1) {
      options.receive_cleanup_days = 7
    }
    await settingsApi.put('organization', { ...options })
    pushToast('整理策略与命名模板已保存', 'ok')
  } catch (err) {
    reportError(err, '保存整理策略失败')
  } finally {
    savingOptions.value = false
  }
}

async function restoreDefaultTemplates() {
  try {
    const def = await organizeApi.defaults()
    options.movie_template = def.movie_template
    options.tv_template = def.tv_template
    options.episode_regex = def.episode_regex
    pushToast('已载入默认命名模板与季集正则（点击保存生效）', 'info')
  } catch (err) {
    reportError(err, '读取默认模板失败')
  }
}

function insertTemplateVar(token: string) {
  if (previewKind.value === 'movie') options.movie_template += token
  else options.tv_template += token
}

async function runTemplatePreview() {
  templatePreviewError.value = ''
  templatePreviewOutput.value = ''
  const tpl = previewKind.value === 'movie' ? options.movie_template : options.tv_template
  try {
    const res = await organizeApi.templatePreview(tpl, { ...sampleValues })
    templatePreviewOutput.value = res.path
  } catch (err) {
    templatePreviewError.value = err instanceof Error ? err.message : String(err)
  }
}

async function runCleanupNow() {
  cleanupBusy.value = true
  try {
    const res = await ingestApi.cleanupReceived()
    if (!res.enabled) {
      pushToast('接收目录清理未开启，请先启用并保存策略', 'warn')
    } else {
      pushToast(`清理完成：删除 ${res.removed || 0} 个到期接收目录，跳过 ${res.skipped || 0} 个`, 'ok')
    }
  } catch (err) {
    reportError(err, '清理到期目录失败')
  } finally {
    cleanupBusy.value = false
  }
}

// Classification helpers
function addRule() {
  classification.rules.push({
    name: `自定义规则 ${classification.rules.length + 1}`,
    enabled: true,
    kind: 'movie',
    countries: [],
    languages: [],
    genres: [],
    keyword: '',
    target: '其他',
  })
}

function moveRule(index: number, delta: number) {
  const next = index + delta
  if (next < 0 || next >= classification.rules.length) return
  const item = classification.rules.splice(index, 1)[0]
  classification.rules.splice(next, 0, item)
}

function removeRule(index: number) {
  classification.rules.splice(index, 1)
}

function parseCSVStrings(text: string): string[] {
  return text
    .split(/[\s,，]+/)
    .map(s => s.trim())
    .filter(Boolean)
}

function parseCSVNumbers(text: string): number[] {
  return parseCSVStrings(text)
    .map(Number)
    .filter(n => Number.isInteger(n) && n > 0)
}

function updateCountries(rule: ClassificationRule, e: Event) {
  rule.countries = parseCSVStrings((e.target as HTMLInputElement).value).map(s => s.toUpperCase())
}

function updateLanguages(rule: ClassificationRule, e: Event) {
  rule.languages = parseCSVStrings((e.target as HTMLInputElement).value).map(s => s.toLowerCase())
}

function updateGenres(rule: ClassificationRule, e: Event) {
  rule.genres = parseCSVNumbers((e.target as HTMLInputElement).value)
}

async function restoreDefaultClassification() {
  try {
    const def = await organizeApi.classificationDefaults()
    classification.movie_root = def.movie_root
    classification.tv_root = def.tv_root
    classification.rules = (def.rules || []).map(r => ({
      ...r,
      countries: Array.isArray(r.countries) ? r.countries : [],
      languages: Array.isArray(r.languages) ? r.languages : [],
      genres: Array.isArray(r.genres) ? r.genres : [],
    }))
    pushToast('已载入默认分类规则（点击保存分类策略生效）', 'info')
  } catch (err) {
    reportError(err, '载入默认分类失败')
  }
}

async function saveClassification() {
  savingClass.value = true
  try {
    await settingsApi.put('classification', {
      movie_root: classification.movie_root.trim(),
      tv_root: classification.tv_root.trim(),
      rules: classification.rules,
    })
    pushToast('分类策略已保存', 'ok')
  } catch (err) {
    reportError(err, '保存分类策略失败')
  } finally {
    savingClass.value = false
  }
}

async function runClassificationPreview() {
  const id = Number(classPreviewId.value)
  if (!Number.isInteger(id) || id <= 0) {
    pushToast('请输入有效的 TMDB ID', 'warn')
    return
  }
  classPreviewBusy.value = true
  try {
    classPreviewResult.value = await organizeApi.classificationPreview(classPreviewKind.value, id, {
      movie_root: classification.movie_root,
      tv_root: classification.tv_root,
      rules: classification.rules,
    })
  } catch (err) {
    classPreviewResult.value = null
    reportError(err, '分类预览失败')
  } finally {
    classPreviewBusy.value = false
  }
}

function switchTab(tab: PoliciesTab) {
  navigateTo('policies', tab)
}

onMounted(() => void loadAll())
</script>

<template>
  <div class="page-stack">
    <section class="module-hero tone-violet">
      <div class="module-hero-row">
        <div class="module-hero-brand">
          <span class="module-emblem violet" aria-hidden="true"><SlidersHorizontal :size="18" /></span>
          <div class="module-hero-copy">
            <h1 class="module-hero-title">规则与策略</h1>
            <p class="module-hero-sub">设置版本与清理规则、命名模板、分类、外挂字幕和定时任务。</p>
          </div>
        </div>
        <div class="tab-bar" role="tablist">
          <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'version' }" @click="switchTab('version')">
            <SlidersHorizontal :size="14" /> 版本与清理
          </button>
          <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'templates' }" @click="switchTab('templates')">
            <Code2 :size="14" /> 命名模板
          </button>
          <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'classification' }" @click="switchTab('classification')">
            <FolderKanban :size="14" /> 二级分类
          </button>
          <button v-if="isAdmin" type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'subtitles' }" @click="switchTab('subtitles')">
            <Subtitles :size="14" /> 字幕管理
          </button>
          <button type="button" role="tab" class="tab-btn" :class="{ active: activeTab === 'scheduler' }" @click="switchTab('scheduler')">
            <Clock :size="14" /> 定时调度
          </button>
        </div>
      </div>
    </section>

    <!-- Tab 1: Version, Mode & Cleanup -->
    <template v-if="activeTab === 'version'">
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">本地整理方式</h2>
            <p class="card-desc">控制从待整理 STRM 目录生成到 Jellyfin 成品目录的文件落位方式</p>
          </div>
          <button type="button" class="btn btn-primary" :disabled="!isAdmin || savingOptions" @click="saveOptions">
            <Check :size="14" /> {{ savingOptions ? '保存中…' : '保存策略' }}
          </button>
        </div>

        <div class="mode-cards">
          <button
            v-for="m in ([
              { k: 'copy', t: '复制（推荐默认）', d: '最稳定，Jellyfin 只需只读挂载成品目录，不依赖跨卷或软链路径。' },
              { k: 'hardlink', t: '硬链接', d: '同文件系统零额外空间，成品与待整理互不破坏。' },
              { k: 'symlink', t: '软链接', d: '指向待整理目录；需在 Jellyfin 容器以相同路径额外只读挂载待整理目录。' },
              { k: 'move', t: '移动', d: '验证成品写入成功后移除待整理源 STRM，保持目录精简。' },
            ] as const)"
            :key="m.k"
            type="button"
            class="mode-card"
            :class="{ active: options.mode === m.k }"
            :disabled="!isAdmin"
            @click="options.mode = m.k"
          >
            <strong>{{ m.t }}</strong>
            <small>{{ m.d }}</small>
          </button>
        </div>
      </section>

      <div class="two-col">
        <section class="card">
          <div class="card-header">
            <div>
              <h2 class="card-title">版本冲突与删除联动</h2>
              <p class="card-desc">默认全局策略（电影默认多版本共存、剧集默认同集跳过）；单条追更订阅可在订阅时独立开启洗版策略</p>
            </div>
          </div>
          <div class="form-grid">
            <label class="field">
              <span class="field-label">电影版本策略</span>
              <select v-model="options.movie_version_policy" class="select" aria-label="电影版本策略" :disabled="!isAdmin">
                <option value="coexist">多版本共存</option>
                <option value="quality">清晰度优先</option>
                <option value="keep">存在则跳过</option>
                <option value="overwrite">覆盖旧版</option>
                <option value="newest">首次入库时间优先</option>
              </select>
            </label>
            <label class="field">
              <span class="field-label">电视剧版本策略</span>
              <select v-model="options.tv_version_policy" class="select" aria-label="电视剧版本策略" :disabled="!isAdmin">
                <option value="keep">存在同集则跳过</option>
                <option value="coexist">多版本共存</option>
                <option value="quality">清晰度优先</option>
                <option value="overwrite">覆盖旧版</option>
                <option value="newest">首次入库时间优先</option>
              </select>
            </label>
            <label class="field">
              <span class="field-label">明确删除策略</span>
              <select v-model="options.delete_policy" class="select" :disabled="!isAdmin">
                <option value="output">output · 仅删除成品及元数据</option>
                <option value="local">local · 删除成品 + 本地待整理源</option>
                <option value="chain">chain · 删除完整链路（含 115 分类副本）</option>
              </select>
            </label>
            <label class="field">
              <span class="field-label">版本淘汰策略</span>
              <select v-model="options.retire_policy" class="select" :disabled="!isAdmin">
                <option value="output">output · 仅淘汰成品</option>
                <option value="local">local · 淘汰成品 + 本地源</option>
                <option value="chain">chain · 淘汰完整链路</option>
              </select>
            </label>
          </div>
        </section>

        <section class="card">
          <div class="card-header">
            <div>
              <h2 class="card-title">策略影响对照表</h2>
              <p class="card-desc">115 接收原件始终保留，不参与删除或淘汰</p>
            </div>
          </div>
          <div class="table-wrap">
            <table class="data-table">
              <thead>
                <tr>
                  <th>策略</th>
                  <th>成品 &amp; 元数据</th>
                  <th>待整理 STRM</th>
                  <th>115 分类副本</th>
                  <th>115 接收原件</th>
                </tr>
              </thead>
              <tbody>
                <tr>
                  <td class="mono">output</td>
                  <td><span class="badge danger">删除</span></td>
                  <td><span class="badge ok">保留</span></td>
                  <td><span class="badge ok">保留</span></td>
                  <td><span class="badge ok">保留</span></td>
                </tr>
                <tr>
                  <td class="mono">local</td>
                  <td><span class="badge danger">删除</span></td>
                  <td><span class="badge warn">无引用时删</span></td>
                  <td><span class="badge ok">保留</span></td>
                  <td><span class="badge ok">保留</span></td>
                </tr>
                <tr>
                  <td class="mono">chain</td>
                  <td><span class="badge danger">删除</span></td>
                  <td><span class="badge warn">无引用时删</span></td>
                  <td><span class="badge danger">按 ID 删除</span></td>
                  <td><span class="badge ok">保留</span></td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </div>

      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">115 接收目录到期清理</h2>
            <p class="card-desc">仅清理已完成整理且在 115 整理目录存在已验证副本的接收暂存目录与上传原件；选「整理完成立即删除」可避免 115 占用双倍空间。</p>
          </div>
          <button type="button" class="btn btn-sm" :disabled="!isAdmin || cleanupBusy" @click="runCleanupNow">
            <Trash2 :size="13" /> {{ cleanupBusy ? '清理中…' : '立即清理到期目录' }}
          </button>
        </div>
        <div class="form-grid">
          <label class="field">
            <span class="field-label">自动清理计划</span>
            <select v-model="cleanupPreset" class="select" :disabled="!isAdmin">
              <option value="disabled">关闭自动清理</option>
              <option value="immediate">整理完成立即删除（仅保留整理目录 1 份）</option>
              <option value="3">完成后 3 天自动清理</option>
              <option value="7">完成后 7 天自动清理</option>
              <option value="10">完成后 10 天自动清理</option>
              <option value="custom">自定义保留天数</option>
            </select>
          </label>
          <label v-if="cleanupPreset === 'custom'" class="field">
            <span class="field-label">自定义保留天数（1–3650）</span>
            <input v-model.number="options.receive_cleanup_days" class="input mono" type="number" min="1" max="3650" :disabled="!isAdmin" />
          </label>
        </div>
      </section>
    </template>

    <!-- Tab 2: Naming Templates & Live Preview -->
    <template v-else-if="activeTab === 'templates'">
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">命名模板与季集正则</h2>
            <p class="card-desc">支持受限变量与 <code class="mono">{% if 变量 %}...{% endif %}</code> 条件块；点击下方变量芯片可快速插入。</p>
          </div>
          <div class="page-actions">
            <button type="button" class="btn btn-sm" :disabled="!isAdmin" @click="restoreDefaultTemplates">
              <RotateCcw :size="13" /> 恢复默认模板
            </button>
            <button type="button" class="btn btn-primary btn-sm" :disabled="!isAdmin || savingOptions" @click="saveOptions">
              <Check :size="13" /> 保存模板
            </button>
          </div>
        </div>

        <div class="pill-row" style="margin-bottom: 14px">
          <span class="field-label" style="margin-right: 4px">插入变量到当前预览类型（{{ previewKind === 'movie' ? '电影' : '电视剧' }}）：</span>
          <button v-for="v in templateVars" :key="v" type="button" class="pill mono" :disabled="!isAdmin" @click="insertTemplateVar(v)">
            {{ v }}
          </button>
        </div>

        <div class="form-grid">
          <label class="field full">
            <span class="field-label">电影命名模板</span>
            <textarea v-model="options.movie_template" class="textarea mono" rows="2" :disabled="!isAdmin"></textarea>
          </label>
          <label class="field full">
            <span class="field-label">电视剧命名模板</span>
            <textarea v-model="options.tv_template" class="textarea mono" rows="2" :disabled="!isAdmin"></textarea>
          </label>
          <label class="field full">
            <span class="field-label">季集提取正则表达式（RE2 语法，含季与集两个捕获组）</span>
            <input v-model="options.episode_regex" class="input mono" :disabled="!isAdmin" placeholder="S(\d+)E(\d+)" />
          </label>
        </div>
      </section>

      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">命名预览沙盒</h2>
            <p class="card-desc">实时调用后端模板引擎检查渲染路径，确认无语法错误后再保存</p>
          </div>
          <div class="page-actions">
            <select v-model="previewKind" class="select" style="width: 120px">
              <option value="tv">预览电视剧</option>
              <option value="movie">预览电影</option>
            </select>
            <button type="button" class="btn btn-primary btn-sm" @click="runTemplatePreview">
              <Play :size="13" /> 预览渲染
            </button>
          </div>
        </div>

        <div class="form-grid form-grid-3">
          <label class="field"><span class="field-label">title</span><input v-model="sampleValues.title" class="input" /></label>
          <label class="field"><span class="field-label">year</span><input v-model="sampleValues.year" class="input mono" /></label>
          <label class="field"><span class="field-label">videoFormat</span><input v-model="sampleValues.videoFormat" class="input mono" /></label>
          <label class="field"><span class="field-label">season</span><input v-model="sampleValues.season" class="input mono" /></label>
          <label class="field"><span class="field-label">episode</span><input v-model="sampleValues.episode" class="input mono" /></label>
          <label class="field"><span class="field-label">season_episode</span><input v-model="sampleValues.season_episode" class="input mono" /></label>
        </div>

        <div v-if="templatePreviewOutput" class="callout ok" style="margin-top: 14px">
          <div>
            <strong style="display: block">渲染结果路径：</strong>
            <code class="mono" style="overflow-wrap: anywhere">{{ templatePreviewOutput }}</code>
          </div>
        </div>
        <div v-if="templatePreviewError" class="callout danger" style="margin-top: 14px">{{ templatePreviewError }}</div>
      </section>
    </template>

    <!-- Tab 3: Classification Rules -->
    <template v-else-if="activeTab === 'classification'">
      <div class="class-layout">
        <aside class="card class-sidebar">
          <h2 class="card-title">一级根目录</h2>
          <label class="field">
            <span class="field-label">电影一级目录</span>
            <input v-model="classification.movie_root" class="input" aria-label="电影一级目录" :disabled="!isAdmin" />
          </label>
          <label class="field">
            <span class="field-label">电视剧一级目录</span>
            <input v-model="classification.tv_root" class="input" aria-label="电视剧一级目录" :disabled="!isAdmin" />
          </label>

          <div class="sandbox-box">
            <strong>分类测试沙盒</strong>
            <p class="field-help">选择电影或电视剧并输入 TMDB ID，验证当前规则顺序将命中的二级目录。</p>
            <select v-model="classPreviewKind" class="select">
              <option value="movie">电影 movie</option>
              <option value="tv">电视剧 tv</option>
            </select>
            <div class="input-group">
              <input v-model="classPreviewId" class="input mono" type="number" min="1" aria-label="分类预览TMDB ID" placeholder="TMDB ID 如 603" @keyup.enter="runClassificationPreview" />
              <button type="button" class="btn btn-primary btn-sm" :disabled="classPreviewBusy" @click="runClassificationPreview">
                预览分类
              </button>
            </div>
            <div v-if="classPreviewResult" class="callout" :class="classPreviewResult.needs_confirmation ? 'warn' : 'ok'">
              <div>
                <strong>{{ classPreviewResult.title }}</strong>
                <div class="mono" style="margin-top: 3px">
                  {{ classPreviewResult.root }}/{{ classPreviewResult.subcategory || '未匹配（需人工确认）' }}
                </div>
                <small>命中规则：{{ classPreviewResult.rule }}</small>
              </div>
            </div>
          </div>

          <div class="field-help">
            常用 TMDB 类型 ID：<code class="mono">16</code> 动画 · <code class="mono">99</code> 纪录片 · <code class="mono">10764</code> 真人秀 · <code class="mono">10767</code> 脱口秀
          </div>
        </aside>

        <section class="card">
          <div class="card-header">
            <div>
              <h2 class="card-title">二级分类规则（自上而下按优先级匹配）</h2>
              <p class="card-desc">国家代码用两位大写如 <code class="mono">CN, HK, TW</code>，语言如 <code class="mono">zh, ja, en</code>，类型 ID 用逗号分隔。</p>
            </div>
            <div class="page-actions">
              <button type="button" class="btn btn-sm" :disabled="!isAdmin" @click="restoreDefaultClassification">
                <RotateCcw :size="13" /> 恢复默认
              </button>
              <button type="button" class="btn btn-sm" :disabled="!isAdmin" @click="addRule">
                <Plus :size="13" /> 添加规则
              </button>
              <button type="button" class="btn btn-primary btn-sm" :disabled="!isAdmin || savingClass" @click="saveClassification">
                <Check :size="13" /> {{ savingClass ? '保存中…' : '保存分类策略' }}
              </button>
            </div>
          </div>

          <div class="rules-list">
            <article
              v-for="(rule, idx) in classification.rules"
              :key="idx"
              class="rule-card"
              :class="{ matched: classPreviewResult && classPreviewResult.rule === rule.name, disabled: !rule.enabled }"
            >
              <div class="rule-head">
                <span class="chip num">#{{ idx + 1 }}</span>
                <input v-model="rule.name" class="input" style="max-width: 180px" placeholder="规则名称" :disabled="!isAdmin" />
                <select v-model="rule.kind" class="select" style="width: 105px" :disabled="!isAdmin">
                  <option value="movie">电影</option>
                  <option value="tv">电视剧</option>
                </select>
                <input v-model="rule.target" class="input" style="max-width: 160px" placeholder="目标二级目录" :disabled="!isAdmin" />
                <label style="display: inline-flex; align-items: center; gap: 5px; font-size: 12px; margin-left: auto">
                  <input v-model="rule.enabled" type="checkbox" :disabled="!isAdmin" /> 启用
                </label>
                <button type="button" class="btn btn-ghost btn-icon" :disabled="!isAdmin || idx === 0" title="上移" @click="moveRule(idx, -1)">
                  <ArrowUp :size="14" />
                </button>
                <button type="button" class="btn btn-ghost btn-icon" :disabled="!isAdmin || idx === classification.rules.length - 1" title="下移" @click="moveRule(idx, 1)">
                  <ArrowDown :size="14" />
                </button>
                <button type="button" class="btn btn-ghost btn-icon" :disabled="!isAdmin" title="删除" @click="removeRule(idx)">
                  <Trash2 :size="14" style="color: var(--status-danger)" />
                </button>
              </div>
              <div class="rule-criteria">
                <label class="field">
                  <span class="field-label">国家代码</span>
                  <input :value="rule.countries.join(', ')" class="input mono" placeholder="如 CN, HK, TW" :disabled="!isAdmin" @change="updateCountries(rule, $event)" />
                </label>
                <label class="field">
                  <span class="field-label">原始语言</span>
                  <input :value="rule.languages.join(', ')" class="input mono" placeholder="如 zh, yue" :disabled="!isAdmin" @change="updateLanguages(rule, $event)" />
                </label>
                <label class="field">
                  <span class="field-label">类型 ID</span>
                  <input :value="rule.genres.join(', ')" class="input mono" placeholder="如 16, 99" :disabled="!isAdmin" @change="updateGenres(rule, $event)" />
                </label>
                <label class="field">
                  <span class="field-label">标题关键词</span>
                  <input v-model="rule.keyword" class="input" placeholder="可选" :disabled="!isAdmin" />
                </label>
              </div>
            </article>
            <div v-if="!classification.rules.length" class="empty-state"><strong>暂无分类规则，请点击添加</strong></div>
          </div>
        </section>
      </div>
    </template>

    <SubtitlesTab v-else-if="activeTab === 'subtitles'" />
    <SchedulerTab v-else />
  </div>
</template>

<style scoped>
@media (max-width: 760px) {
  .tab-bar { display: flex; flex-wrap: wrap; width: 100%; }
  .tab-btn { flex: 1 1 90px; justify-content: center; padding-inline: 5px; gap: 4px; }
}

.mode-cards {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}

.mode-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 14px 15px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  text-align: left;
  transition: border-color 0.15s ease, background 0.15s ease, box-shadow 0.15s ease, transform 0.12s ease;
}

.mode-card:hover:not(:disabled) {
  border-color: var(--accent);
  transform: translateY(-1px);
}

.mode-card.active {
  border-color: var(--accent);
  background: var(--accent-soft);
  box-shadow: 0 6px 18px rgba(37, 99, 235, 0.14);
}

.mode-card strong {
  font-size: 13px;
  color: var(--text-primary);
}

.mode-card small {
  font-size: 12px;
  color: var(--text-secondary);
  line-height: 1.5;
}

.two-col {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 14px;
}

.class-layout {
  display: grid;
  grid-template-columns: 310px minmax(0, 1fr);
  gap: 14px;
  align-items: start;
}

.class-sidebar {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.sandbox-box {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
}

.rules-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.rule-card {
  padding: 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.rule-card.matched {
  border-color: var(--accent);
  background: var(--accent-soft);
}

.rule-card.disabled {
  opacity: 0.62;
}

.rule-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.rule-criteria {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}

@media (max-width: 1080px) {
  .mode-cards {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .two-col,
  .class-layout {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 720px) {
  .mode-cards,
  .rule-criteria {
    grid-template-columns: 1fr;
  }
}
</style>

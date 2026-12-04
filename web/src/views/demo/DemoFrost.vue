<script setup lang="ts">
import {
  Activity,
  AlertCircle,
  ArrowDownToLine,
  ArrowRight,
  Bell,
  CheckCircle2,
  Cloud,
  Eye,
  EyeOff,
  Film,
  FolderTree,
  Gauge,
  HardDrive,
  LayoutDashboard,
  Lock,
  LogOut,
  MessageSquare,
  Play,
  RefreshCw,
  Search,
  Settings,
  SlidersHorizontal,
  Sparkles,
  WandSparkles,
  Wifi,
} from 'lucide-vue-next'
import { computed, ref } from 'vue'
import DemoModuleViews from './DemoModuleViews.vue'
import { createDemoState, type DemoSection } from './demoState'

const props = defineProps<{
  view: 'login' | 'console'
  mode: 'dark' | 'light'
}>()

const emit = defineEmits<{
  (e: 'switch-view', v: 'login' | 'console'): void
}>()

const ctrl = createDemoState()
const s = ctrl.state

const showPass = ref(false)
const demoUser = ref('admin')
const demoPass = ref('••••••••••••')
const remember = ref(true)

const usedPct = computed(() => Number(((s.panUsedTB / s.panTotalTB) * 100).toFixed(1)))
const remainTB = computed(() => (s.panTotalTB - s.panUsedTB).toFixed(1))
const failedExecs = computed(() => s.executions.filter(e => e.status !== 'completed'))
const waitingJobs = computed(() => s.jobs.filter(j => j.status === 'waiting_match').length)
const activeJobs = computed(() => s.jobs.filter(j => j.status === 'organizing').length)
const healthPct = computed(() => (failedExecs.value.length === 0 ? 100 : Math.max(92, Number((100 - failedExecs.value.length * 0.6).toFixed(1)))))

// SVG Arc math (240 deg gauge for storage, 180 deg speedometer for 302 latency, 360 deg ring for health)
const storageCircum = 2 * Math.PI * 44
const storageArc = storageCircum * (240 / 360)
const storageDash = computed(() => `${storageArc * (usedPct.value / 100)} ${storageCircum}`)

const speedHalfCircum = Math.PI * 44
const speedScore = computed(() => Math.max(0.15, Math.min(0.96, 1 - (s.gatewayMs - 60) / 480)))
const speedDash = computed(() => `${speedHalfCircum * speedScore.value} ${speedHalfCircum * 2}`)

const ringCircum = 2 * Math.PI * 40
const healthOffset = computed(() => ringCircum * (1 - healthPct.value / 100))

const features = [
  { icon: Cloud, tone: 'blue', title: '115 秒传与转存', desc: '分享投递与 32MiB 分片续传' },
  { icon: WandSparkles, tone: 'violet', title: 'TMDB 精细刮削', desc: '二级分类、洗版与失败精确诊断' },
  { icon: Play, tone: 'cyan', title: 'Jellyfin 302 直链', desc: '4K DV 原画零转码与单文件测速' },
  { icon: MessageSquare, tone: 'emerald', title: '企微远程遥控', desc: '发链接自动入库与自定义菜单' },
]

const navItems: Array<{ id: DemoSection; label: string; icon: unknown; badge?: () => number }> = [
  { id: 'dashboard', label: '仪表盘总览', icon: LayoutDashboard },
  { id: 'ingest', label: '转存与同步', icon: ArrowDownToLine, badge: () => activeJobs.value + waitingJobs.value },
  { id: 'organize', label: '媒体整理', icon: WandSparkles, badge: () => failedExecs.value.length },
  { id: 'files', label: '目录与诊断', icon: FolderTree },
  { id: 'observability', label: '观测与记录', icon: Activity },
  { id: 'policies', label: '整理策略', icon: SlidersHorizontal },
  { id: 'settings', label: '系统设置', icon: Settings },
]

function handleLogin() {
  ctrl.toast(`欢迎回来，${demoUser.value || 'admin'}`, 'ok')
  emit('switch-view', 'console')
}
</script>

<template>
  <div class="fr-root" :class="props.mode">
    <div class="fr-mesh"></div>

    <!-- FULL-WIDTH BALANCED LOGIN VIEW -->
    <div v-if="props.view === 'login'" class="fr-login">
      <div class="fr-glass-window">
        <div class="fr-window-bar">
          <span class="win-dots"><i /><i /><i /></span>
          <span class="win-title">115 Direct · Private Media NAS Cockpit</span>
          <span class="win-pill"><Sparkles :size="11" /> 302 在线 · {{ s.gatewayMs }}ms</span>
        </div>

        <div class="fr-window-body">
          <!-- Left Expansive NAS Telemetry & Feature Welcome Stage -->
          <div class="fr-welcome-pane">
            <div class="fr-logo-row">
              <span class="fr-app-icon"><Cloud :size="24" /></span>
              <div>
                <strong>115 Direct</strong>
                <span>私家云端影院 · 零转码直链与自动化整理中枢</span>
              </div>
            </div>

            <!-- Live Mini Telemetry Strip -->
            <div class="fr-login-metrics">
              <div class="fr-lm-item">
                <span>已索引媒体</span>
                <strong class="num">{{ s.syncTotalFiles.toLocaleString() }}</strong>
              </div>
              <div class="fr-lm-item">
                <span>115 剩余容量</span>
                <strong class="num">{{ remainTB }} TB</strong>
              </div>
              <div class="fr-lm-item">
                <span>302 起播延迟</span>
                <strong class="num">{{ s.gatewayMs }} ms</strong>
              </div>
            </div>

            <div class="fr-feature-grid">
              <div v-for="f in features" :key="f.title" class="fr-feature-tile">
                <span class="fr-tile-icon" :class="f.tone"><component :is="f.icon" :size="18" /></span>
                <div>
                  <strong>{{ f.title }}</strong>
                  <small>{{ f.desc }}</small>
                </div>
              </div>
            </div>

            <div class="fr-welcome-foot">
              <span>节点：<strong>direct-smoke</strong> · HTTPS/CSRF 保护</span>
              <span>点击右侧「立即登录」直接体验完整工作台 →</span>
            </div>
          </div>

          <!-- Right Clean Frosted Sign-in Pane -->
          <form class="fr-form-pane" @submit.prevent="handleLogin">
            <div>
              <span class="fr-kicker">CONSOLE SIGN IN</span>
              <h2>欢迎回到管理台</h2>
              <p>输入账号密码，或直接点击登录预览仪表盘</p>
            </div>

            <label class="fr-field">
              <span>用户名</span>
              <input v-model="demoUser" class="fr-input" placeholder="admin" />
            </label>

            <label class="fr-field">
              <span>密码</span>
              <div class="fr-pass-wrap">
                <input v-model="demoPass" class="fr-input" :type="showPass ? 'text' : 'password'" />
                <button type="button" class="fr-eye" @click="showPass = !showPass">
                  <EyeOff v-if="showPass" :size="15" />
                  <Eye v-else :size="15" />
                </button>
              </div>
            </label>

            <label class="fr-check">
              <input v-model="remember" type="checkbox" />
              <span>记住当前用户名（HttpOnly 会话）</span>
            </label>

            <button type="submit" class="fr-submit">
              <Lock :size="15" /> 立即登录并进入仪表盘
            </button>
          </form>
        </div>
      </div>
    </div>

    <!-- EDGE-TO-EDGE FULL-WIDTH CONSOLE VIEW -->
    <div v-else class="fr-console">
      <!-- Floating Detached Left Sidebar (anchored cleanly near left edge) -->
      <aside class="fr-sidebar">
        <div class="fr-side-head" @click="s.section = 'dashboard'">
          <span class="fr-app-icon sm"><Cloud :size="16" /></span>
          <div>
            <strong>115 Direct</strong>
            <span>NAS Frost v2</span>
          </div>
        </div>

        <nav class="fr-nav">
          <button
            v-for="item in navItems"
            :key="item.id"
            type="button"
            class="fr-nav-item"
            :class="{ active: s.section === item.id }"
            @click="s.section = item.id"
          >
            <component :is="item.icon" :size="16" />
            <span>{{ item.label }}</span>
            <em v-if="item.badge && item.badge() > 0">{{ item.badge() }}</em>
          </button>
        </nav>

        <div class="fr-storage-card">
          <div class="fr-storage-top">
            <strong>115 VIP 8</strong>
            <span class="num">{{ usedPct }}%</span>
          </div>
          <div class="fr-track"><div class="fr-fill" :style="{ width: `${usedPct}%` }"></div></div>
          <small class="num">已用 {{ s.panUsedTB }} TB · 剩 {{ remainTB }} TB</small>
        </div>
      </aside>

      <!-- Full-Width Main Workspace -->
      <div class="fr-main">
        <header class="fr-topbar">
          <button type="button" class="fr-search" @click="s.commandOpen = true">
            <Search :size="15" />
            <span>搜索页面、影片或粘贴 115 分享链接…</span>
            <kbd>⌘K</kbd>
          </button>
          <div class="fr-top-right">
            <button type="button" class="fr-capsule ok" @click="s.section = 'settings'; s.settingsTab = 'pan'">
              <i /> 115 已连接
            </button>
            <button type="button" class="fr-capsule" @click="ctrl.triggerSync()">
              <RefreshCw :size="12" :class="{ spin: s.syncRunning }" />
              {{ s.syncRunning ? '同步中…' : '同步空闲' }}
            </button>
            <button
              type="button"
              class="fr-circle-btn"
              title="查看失败提醒"
              @click="s.section = 'organize'; s.organizeTab = 'executions'"
            >
              <Bell :size="15" />
              <span v-if="failedExecs.length" class="fr-bell-dot">{{ failedExecs.length }}</span>
            </button>
            <button type="button" class="fr-user-chip" title="返回登录页预览" @click="emit('switch-view', 'login')">
              <em>AD</em>
              <span>admin</span>
              <LogOut :size="13" style="opacity: 0.65" />
            </button>
          </div>
        </header>

        <!-- DASHBOARD GAUGE COCKPIT -->
        <div v-if="s.section === 'dashboard'" class="fr-body">
          <!-- Row 1: 4 Interactive Visual Gauges -->
          <div class="fr-gauge-grid">
            <!-- Gauge 1: 115 Storage Arc Gauge -->
            <article class="fr-glass-card fr-gauge-card">
              <div class="fr-gauge-head">
                <div>
                  <span class="fr-kicker">STORAGE QUOTA</span>
                  <h3>115 云盘容量</h3>
                </div>
                <button type="button" class="fr-mini-action" title="刷新空间" @click="ctrl.refreshQuota()">
                  <RefreshCw :size="13" />
                </button>
              </div>
              <div class="fr-arc-wrap">
                <svg viewBox="0 0 120 104" class="fr-svg-arc">
                  <defs>
                    <linearGradient id="frBlueGrad" x1="0%" y1="0%" x2="100%" y2="0%">
                      <stop offset="0%" stop-color="#3b82f6" />
                      <stop offset="100%" stop-color="#06b6d4" />
                    </linearGradient>
                  </defs>
                  <circle
                    cx="60"
                    cy="58"
                    r="44"
                    class="arc-bg"
                    :stroke-dasharray="`${storageArc} ${storageCircum}`"
                    transform="rotate(150 60 58)"
                  />
                  <circle
                    cx="60"
                    cy="58"
                    r="44"
                    class="arc-val blue"
                    :stroke-dasharray="storageDash"
                    transform="rotate(150 60 58)"
                  />
                </svg>
                <div class="fr-arc-center">
                  <strong class="num">{{ usedPct }}%</strong>
                  <span>剩余 {{ remainTB }} TB</span>
                </div>
              </div>
              <div class="fr-gauge-foot num">
                <span>已用 {{ s.panUsedTB }} TB</span>
                <span>总额 {{ s.panTotalTB }} TB</span>
              </div>
            </article>

            <!-- Gauge 2: 302 Latency Speedometer -->
            <article class="fr-glass-card fr-gauge-card">
              <div class="fr-gauge-head">
                <div>
                  <span class="fr-kicker">302 SPEEDOMETER</span>
                  <h3>直链起播响应</h3>
                </div>
                <button type="button" class="fr-mini-action" @click="ctrl.probeSpeedTest('115')">
                  <Wifi :size="13" /> 测速
                </button>
              </div>
              <div class="fr-speed-wrap">
                <svg viewBox="0 0 120 74" class="fr-svg-speed">
                  <defs>
                    <linearGradient id="frCyanGrad" x1="0%" y1="0%" x2="100%" y2="0%">
                      <stop offset="0%" stop-color="#10b981" />
                      <stop offset="100%" stop-color="#06b6d4" />
                    </linearGradient>
                  </defs>
                  <circle
                    cx="60"
                    cy="62"
                    r="44"
                    class="arc-bg"
                    :stroke-dasharray="`${speedHalfCircum} ${speedHalfCircum * 2}`"
                    transform="rotate(180 60 62)"
                  />
                  <circle
                    cx="60"
                    cy="62"
                    r="44"
                    class="arc-val cyan"
                    :stroke-dasharray="speedDash"
                    transform="rotate(180 60 62)"
                  />
                </svg>
                <div class="fr-speed-center">
                  <strong class="num">{{ s.gatewayMs }}<small>ms</small></strong>
                  <span>极速直连 · 零转码</span>
                </div>
              </div>
              <div class="fr-gauge-foot num">
                <span>CDN 命中 {{ s.cdnHitPct }}%</span>
                <span class="ok-txt">HTTP 206 正常</span>
              </div>
            </article>

            <!-- Gauge 3: Health & Organize Success Ring -->
            <article
              class="fr-glass-card fr-gauge-card clickable"
              @click="s.section = 'organize'; s.organizeTab = failedExecs.length ? 'executions' : 'records'"
            >
              <div class="fr-gauge-head">
                <div>
                  <span class="fr-kicker">PIPELINE HEALTH</span>
                  <h3>整理与刮削健康度</h3>
                </div>
                <span class="fr-mini-pill" :class="failedExecs.length ? 'warn' : 'ok'">
                  {{ failedExecs.length ? `${failedExecs.length} 项待处理` : '全部正常' }}
                </span>
              </div>
              <div class="fr-ring-row">
                <div class="fr-donut-wrap">
                  <svg viewBox="0 0 100 100" class="fr-donut-svg">
                    <circle cx="50" cy="50" r="40" class="arc-bg" />
                    <circle
                      cx="50"
                      cy="50"
                      r="40"
                      class="arc-val violet"
                      :stroke-dasharray="ringCircum"
                      :stroke-dashoffset="healthOffset"
                      transform="rotate(-90 50 50)"
                    />
                  </svg>
                  <strong class="num">{{ healthPct }}%</strong>
                </div>
                <div class="fr-ring-stats">
                  <div><span>转存成功率</span><strong class="num">100%</strong></div>
                  <div><span>TMDB 缓存命中</span><strong class="num">{{ s.tmdbHitPct }}%</strong></div>
                  <div><span>待人工处理</span><strong class="num">{{ failedExecs.length + waitingJobs }} 项</strong></div>
                </div>
              </div>
              <div class="fr-gauge-foot">
                <span>点击卡片直达失败步骤诊断</span>
                <span>→</span>
              </div>
            </article>

            <!-- Gauge 4: Media Library Composition -->
            <article class="fr-glass-card fr-gauge-card">
              <div class="fr-gauge-head">
                <div>
                  <span class="fr-kicker">LIBRARY INDEX</span>
                  <h3>媒体库构成分布</h3>
                </div>
                <button type="button" class="fr-mini-action" @click="ctrl.triggerSync()">
                  <RefreshCw :size="13" :class="{ spin: s.syncRunning }" /> 同步
                </button>
              </div>
              <div class="fr-lib-total">
                <strong class="num">{{ s.syncTotalFiles.toLocaleString() }}</strong>
                <span>个本地 STRM 播放索引</span>
              </div>
              <div class="fr-stack-bar">
                <span style="width: 33%; background: #3b82f6" title="电影 412" />
                <span style="width: 51%; background: #8b5cf6" title="电视剧 638" />
                <span style="width: 16%; background: #06b6d4" title="国漫/纪录片 197" />
              </div>
              <div class="fr-legend num">
                <span><i style="background: #3b82f6" /> 电影 412</span>
                <span><i style="background: #8b5cf6" /> 剧集 638</span>
                <span><i style="background: #06b6d4" /> 国漫 197</span>
              </div>
              <div class="fr-gauge-foot">
                <span>上次同步：{{ s.syncLastRun }}</span>
                <span class="ok-txt">Jellyfin 已联动</span>
              </div>
            </article>
          </div>

          <!-- Row 2: 12-Col Full-Width Cockpit (8 Cols Left + 4 Cols Right) -->
          <div class="fr-split-grid">
            <div class="fr-col-main">
              <!-- Quick Paste & Submit Bar -->
              <form class="fr-glass-card fr-paste-bar" @submit.prevent="ctrl.submitShare()">
                <input
                  v-model="s.shareInput"
                  placeholder="粘贴 115 分享链接（支持直接点右侧测试实时入队与进度推演）…"
                />
                <button type="submit" class="fr-pill-cta"><ArrowDownToLine :size="14" /> 一键转存</button>
              </form>

              <!-- Interactive 4-Step Pipeline Topology -->
              <article class="fr-glass-card">
                <div class="fr-sec-head" style="margin-bottom: 12px">
                  <div>
                    <h3>自动化媒体链路（点击任意节点直达对应模块）</h3>
                  </div>
                  <span class="fr-kicker">LIVE PIPELINE</span>
                </div>
                <div class="fr-pipe-row">
                  <button type="button" class="fr-pipe-node" @click="s.section = 'ingest'; s.ingestTab = 'transfers'">
                    <span class="fr-tile-icon blue"><Cloud :size="16" /></span>
                    <div><strong>115 分享转存</strong><small>{{ s.jobs.length }} 条记录</small></div>
                  </button>
                  <ArrowRight :size="14" class="fr-arrow" />
                  <button type="button" class="fr-pipe-node" @click="s.section = 'organize'; s.organizeTab = 'records'">
                    <span class="fr-tile-icon violet"><WandSparkles :size="16" /></span>
                    <div><strong>TMDB 整理刮削</strong><small>{{ failedExecs.length }} 项待重试</small></div>
                  </button>
                  <ArrowRight :size="14" class="fr-arrow" />
                  <button type="button" class="fr-pipe-node" @click="s.section = 'files'">
                    <span class="fr-tile-icon cyan"><HardDrive :size="16" /></span>
                    <div><strong>STRM 本地库</strong><small>{{ s.syncTotalFiles }} 索引</small></div>
                  </button>
                  <ArrowRight :size="14" class="fr-arrow" />
                  <button type="button" class="fr-pipe-node" @click="ctrl.runDiagnose(s.mediaItems[0])">
                    <span class="fr-tile-icon emerald"><Play :size="16" /></span>
                    <div><strong>302 原画播放</strong><small>{{ s.gatewayMs }}ms 直连</small></div>
                  </button>
                </div>
              </article>

              <!-- Interactive Media Poster Wall -->
              <article class="fr-glass-card">
                <div class="fr-sec-head">
                  <div>
                    <h3>近期入库媒体墙</h3>
                    <p>点击任意影片卡片即可预览 STRM 路径并现场执行 302 播放诊断</p>
                  </div>
                  <button type="button" class="fr-soft-btn" @click="s.section = 'organize'; s.organizeTab = 'records'">
                    全部整理记录 →
                  </button>
                </div>

                <div class="fr-shelf">
                  <button
                    v-for="m in s.mediaItems"
                    :key="m.id"
                    type="button"
                    class="fr-poster"
                    @click="ctrl.runDiagnose(m)"
                  >
                    <div class="fr-poster-art" :style="{ background: m.grad }">
                      <span class="fr-poster-tag">{{ m.specs.slice(0, 2).join(' · ') }}</span>
                      <span class="fr-poster-play"><Play :size="15" /></span>
                    </div>
                    <div class="fr-poster-meta">
                      <strong>{{ m.title }}</strong>
                      <small>{{ m.year }} · {{ m.status }}</small>
                    </div>
                  </button>
                </div>
              </article>
            </div>

            <!-- Right 4 Cols: Attention Alerts + Quick Ops -->
            <div class="fr-col-side">
              <!-- Live Failure Diagnostic Card -->
              <article class="fr-glass-card fr-alert-card">
                <div class="fr-sec-head" style="margin-bottom: 10px">
                  <div>
                    <h3>异常与待处理诊断</h3>
                    <p>明确显示影片名、失败对象与原因</p>
                  </div>
                  <button
                    v-if="failedExecs.length"
                    type="button"
                    class="fr-soft-btn"
                    @click="ctrl.retryAllExecutions()"
                  >
                    一键全重试
                  </button>
                </div>

                <div v-if="failedExecs.length" class="fr-fail-list">
                  <div v-for="ex in failedExecs" :key="ex.id" class="fr-fail-item">
                    <div class="fr-fail-top">
                      <AlertCircle :size="14" style="color: #f87171; flex-shrink: 0" />
                      <strong>{{ ex.title }}</strong>
                      <span>{{ ex.item }}</span>
                    </div>
                    <p>{{ ex.reason }}</p>
                    <div class="fr-fail-btns">
                      <button type="button" class="fr-mini-cta" @click="ctrl.retryExecution(ex.id)">断点重试</button>
                      <button type="button" class="fr-mini-ghost" @click="ctrl.dismissExecution(ex.id)">忽略清理</button>
                    </div>
                  </div>
                </div>
                <div v-else class="fr-all-clear">
                  <CheckCircle2 :size="20" style="color: #10b981" />
                  <strong>当前所有步骤均健康完成</strong>
                  <small>没有待重试的失败项或删除审核</small>
                </div>
              </article>

              <!-- Quick Ops Action Grid -->
              <article class="fr-glass-card">
                <div class="fr-sec-head" style="margin-bottom: 12px">
                  <div><h3>常用运维操作</h3></div>
                  <Gauge :size="15" style="color: var(--f-accent)" />
                </div>
                <div class="fr-ops-grid">
                  <button type="button" class="fr-op-btn" @click="ctrl.triggerSync()">
                    <RefreshCw :size="15" :class="{ spin: s.syncRunning }" />
                    <span>增量同步库</span>
                  </button>
                  <button type="button" class="fr-op-btn" @click="ctrl.toast('已扫描 115 接收目录：队列已就绪', 'ok')">
                    <Cloud :size="15" />
                    <span>整理接收目录</span>
                  </button>
                  <button type="button" class="fr-op-btn" @click="ctrl.probeSpeedTest()">
                    <Wifi :size="15" />
                    <span>6 服务连通测速</span>
                  </button>
                  <button type="button" class="fr-op-btn" @click="s.section = 'policies'; s.policyTab = 'templates'">
                    <Film :size="15" />
                    <span>命名模板沙盒</span>
                  </button>
                </div>
              </article>
            </div>
          </div>
        </div>

        <!-- ALL 6 OTHER INTERACTIVE MODULES -->
        <DemoModuleViews v-else :ctrl="ctrl" />
      </div>
    </div>

    <!-- Global Overlays (Drawer / ⌘K / Toasts) also active on Dashboard -->
    <DemoModuleViews v-if="s.section === 'dashboard'" :ctrl="ctrl" />
  </div>
</template>

<style scoped>
.fr-root {
  --f-text: #0f172a;
  --f-sub: #475569;
  --f-muted: #64748b;
  --f-glass: rgba(255, 255, 255, 0.74);
  --f-glass-strong: rgba(255, 255, 255, 0.88);
  --f-border: rgba(255, 255, 255, 0.82);
  --f-stroke: rgba(15, 23, 42, 0.08);
  --f-accent: #2563eb;
  --f-accent2: #06b6d4;
  --f-shadow: 0 18px 46px rgba(37, 99, 235, 0.1);

  /* Shared module theme tokens */
  --d-text: var(--f-text);
  --d-sub: var(--f-sub);
  --d-muted: var(--f-muted);
  --d-surface: var(--f-glass);
  --d-surface-solid: #f8fbff;
  --d-elev: var(--f-glass-strong);
  --d-border: var(--f-stroke);
  --d-accent: var(--f-accent);
  --d-accent-grad: linear-gradient(135deg, #2563eb, #06b6d4);
  --d-accent-soft: rgba(37, 99, 235, 0.12);
  --d-on-accent: #ffffff;
  --d-radius: 20px;
  --d-radius-sm: 12px;
  --d-blur: blur(22px);
  --d-shadow: var(--f-shadow);

  min-height: 100vh;
  position: relative;
  color: var(--f-text);
  font-family: var(--font-sans);
  overflow-x: hidden;
}

.fr-root.dark {
  --f-text: #f8fafc;
  --f-sub: #cbd5e1;
  --f-muted: #94a3b8;
  --f-glass: rgba(15, 23, 42, 0.64);
  --f-glass-strong: rgba(18, 28, 50, 0.82);
  --f-border: rgba(255, 255, 255, 0.12);
  --f-stroke: rgba(255, 255, 255, 0.1);
  --f-accent: #3b82f6;
  --f-accent2: #22d3ee;
  --f-shadow: 0 22px 58px rgba(0, 0, 0, 0.44);

  --d-surface-solid: #0f172a;
}

.fr-mesh {
  position: fixed;
  inset: 0;
  z-index: 0;
  background:
    radial-gradient(circle at 8% 12%, rgba(59, 130, 246, 0.24), transparent 42%),
    radial-gradient(circle at 92% 14%, rgba(6, 182, 212, 0.24), transparent 40%),
    radial-gradient(circle at 82% 88%, rgba(139, 92, 246, 0.2), transparent 45%),
    radial-gradient(circle at 14% 90%, rgba(16, 185, 129, 0.16), transparent 42%),
    #edf4ff;
}

.fr-root.dark .fr-mesh {
  background:
    radial-gradient(circle at 10% 14%, rgba(37, 99, 235, 0.34), transparent 44%),
    radial-gradient(circle at 88% 16%, rgba(6, 182, 212, 0.26), transparent 42%),
    radial-gradient(circle at 78% 88%, rgba(124, 58, 237, 0.26), transparent 46%),
    #080f1e;
}

.fr-kicker {
  font-size: 10px;
  font-weight: 800;
  letter-spacing: 0.12em;
  color: var(--f-accent);
  display: block;
}

.ok-txt { color: #10b981; font-weight: 600; }

/* FULL-WIDTH BALANCED LOGIN */
.fr-login {
  position: relative;
  z-index: 1;
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: 76px 24px 28px;
}

.fr-glass-window {
  width: min(1160px, 100%);
  border-radius: 26px;
  border: 1px solid var(--f-border);
  background: var(--f-glass);
  backdrop-filter: blur(26px);
  box-shadow: var(--f-shadow);
  overflow: hidden;
}

.fr-window-bar {
  height: 46px;
  padding: 0 20px;
  border-bottom: 1px solid var(--f-stroke);
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.win-dots { display: flex; gap: 7px; }
.win-dots i { width: 10px; height: 10px; border-radius: 50%; display: block; }
.win-dots i:nth-child(1) { background: #fb7185; }
.win-dots i:nth-child(2) { background: #fbbf24; }
.win-dots i:nth-child(3) { background: #34d399; }
.win-title { font-size: 12.5px; font-weight: 600; color: var(--f-sub); }
.win-pill {
  display: inline-flex; align-items: center; gap: 5px; font-size: 11px; font-weight: 700;
  padding: 3px 10px; border-radius: 999px; background: rgba(37, 99, 235, 0.14); color: var(--f-accent);
}

.fr-window-body {
  display: grid;
  grid-template-columns: 1.32fr 1fr;
}

.fr-welcome-pane {
  padding: 38px 36px;
  border-right: 1px solid var(--f-stroke);
  display: flex;
  flex-direction: column;
  gap: 22px;
}

.fr-logo-row { display: flex; align-items: center; gap: 14px; }
.fr-app-icon {
  width: 50px; height: 50px; border-radius: 15px; display: grid; place-items: center;
  background: linear-gradient(135deg, var(--f-accent), var(--f-accent2));
  color: #ffffff; box-shadow: 0 12px 26px rgba(37, 99, 235, 0.28); flex-shrink: 0;
}
.fr-app-icon.sm { width: 34px; height: 34px; border-radius: 10px; }
.fr-logo-row strong { display: block; font-size: 22px; font-weight: 750; letter-spacing: -0.02em; }
.fr-logo-row span { font-size: 13px; color: var(--f-sub); }

.fr-login-metrics {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 10px;
}

.fr-lm-item {
  padding: 12px 14px;
  border-radius: 14px;
  border: 1px solid var(--f-stroke);
  background: var(--f-glass-strong);
}
.fr-lm-item span { display: block; font-size: 11.5px; color: var(--f-muted); }
.fr-lm-item strong { display: block; font-size: 20px; font-weight: 750; margin-top: 3px; }

.fr-feature-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 12px;
}

.fr-feature-tile {
  padding: 14px;
  border-radius: 16px;
  border: 1px solid var(--f-stroke);
  background: var(--f-glass-strong);
  display: flex;
  align-items: flex-start;
  gap: 12px;
}
.fr-feature-tile strong { display: block; font-size: 13.5px; }
.fr-feature-tile small { display: block; font-size: 12px; color: var(--f-muted); margin-top: 2px; line-height: 1.4; }

.fr-tile-icon {
  width: 38px; height: 38px; border-radius: 11px; display: grid; place-items: center; flex-shrink: 0;
}
.fr-tile-icon.blue { background: rgba(37, 99, 235, 0.14); color: #2563eb; }
.fr-tile-icon.violet { background: rgba(124, 58, 237, 0.14); color: #7c3aed; }
.fr-tile-icon.cyan { background: rgba(6, 182, 212, 0.15); color: #0891b2; }
.fr-tile-icon.emerald { background: rgba(16, 185, 129, 0.14); color: #059669; }
.fr-root.dark .fr-tile-icon.blue { color: #60a5fa; }
.fr-root.dark .fr-tile-icon.violet { color: #a78bfa; }
.fr-root.dark .fr-tile-icon.cyan { color: #22d3ee; }
.fr-root.dark .fr-tile-icon.emerald { color: #34d399; }

.fr-welcome-foot {
  margin-top: auto;
  display: flex;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  font-size: 12px;
  color: var(--f-muted);
}

.fr-form-pane {
  padding: 40px 38px;
  background: var(--f-glass-strong);
  display: flex;
  flex-direction: column;
  gap: 16px;
  justify-content: center;
}

.fr-form-pane h2 { font-size: 24px; font-weight: 750; margin-top: 3px; }
.fr-form-pane p { font-size: 13px; color: var(--f-sub); margin-top: 3px; }

.fr-field { display: flex; flex-direction: column; gap: 6px; }
.fr-field span { font-size: 12px; font-weight: 600; color: var(--f-sub); }
.fr-input {
  width: 100%; height: 44px; padding: 0 14px; border-radius: 12px;
  border: 1px solid var(--f-stroke); background: var(--f-glass); color: var(--f-text); font-size: 14px;
}
.fr-input:focus { outline: none; border-color: var(--f-accent); box-shadow: 0 0 0 3px rgba(37, 99, 235, 0.16); }
.fr-pass-wrap { position: relative; }
.fr-pass-wrap .fr-input { padding-right: 40px; }
.fr-eye {
  position: absolute; right: 8px; top: 50%; transform: translateY(-50%);
  width: 30px; height: 30px; border: 0; background: transparent; color: var(--f-muted); display: grid; place-items: center;
}
.fr-check { display: inline-flex; align-items: center; gap: 8px; font-size: 12.5px; color: var(--f-sub); cursor: pointer; }
.fr-submit {
  height: 46px; border: 0; border-radius: 13px;
  background: linear-gradient(135deg, var(--f-accent), var(--f-accent2));
  color: #ffffff; font-size: 14px; font-weight: 700;
  display: inline-flex; align-items: center; justify-content: center; gap: 8px;
  box-shadow: 0 12px 26px rgba(37, 99, 235, 0.28);
}

/* EDGE-TO-EDGE FULL-WIDTH CONSOLE (NO SIDE GAPS!) */
.fr-console {
  position: relative;
  z-index: 1;
  width: 100%;
  min-height: 100vh;
  display: flex;
  gap: 16px;
  padding: 68px 16px 20px;
}

.fr-sidebar {
  position: sticky;
  top: 68px;
  width: 236px;
  flex-shrink: 0;
  height: calc(100vh - 88px);
  border-radius: 20px;
  border: 1px solid var(--f-border);
  background: var(--f-glass);
  backdrop-filter: blur(22px);
  box-shadow: var(--f-shadow);
  padding: 16px 12px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.fr-side-head { display: flex; align-items: center; gap: 10px; padding: 4px 6px; cursor: pointer; }
.fr-side-head strong { display: block; font-size: 15px; }
.fr-side-head span { font-size: 11px; color: var(--f-muted); }

.fr-nav { display: flex; flex-direction: column; gap: 4px; flex: 1; overflow-y: auto; }
.fr-nav-item {
  display: flex; align-items: center; gap: 10px; height: 40px; padding: 0 12px;
  border: 0; border-radius: 12px; background: transparent; color: var(--f-sub);
  font-size: 13px; font-weight: 600; text-align: left; transition: background 0.14s ease;
}
.fr-nav-item:hover { background: var(--f-glass-strong); color: var(--f-text); }
.fr-nav-item span { flex: 1; }
.fr-nav-item em {
  font-style: normal; font-size: 11px; padding: 1px 7px; border-radius: 999px;
  background: rgba(245, 158, 11, 0.18); color: #f59e0b; font-weight: 700;
}
.fr-nav-item.active {
  background: linear-gradient(135deg, var(--f-accent), var(--f-accent2));
  color: #ffffff;
  box-shadow: 0 8px 20px rgba(37, 99, 235, 0.25);
}
.fr-nav-item.active em { background: rgba(255, 255, 255, 0.24); color: #ffffff; }

.fr-storage-card {
  padding: 13px; border-radius: 14px; border: 1px solid var(--f-stroke); background: var(--f-glass-strong);
  display: flex; flex-direction: column; gap: 7px;
}
.fr-storage-top { display: flex; justify-content: space-between; font-size: 12.5px; }
.fr-storage-card small { font-size: 11px; color: var(--f-muted); }
.fr-track { height: 7px; border-radius: 999px; background: var(--f-stroke); overflow: hidden; }
.fr-fill { height: 100%; border-radius: 999px; background: linear-gradient(90deg, var(--f-accent), var(--f-accent2)); }

.fr-main { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 16px; }
.fr-topbar {
  height: 56px; padding: 0 14px; border-radius: 18px; border: 1px solid var(--f-border);
  background: var(--f-glass); backdrop-filter: blur(22px);
  display: flex; align-items: center; justify-content: space-between; gap: 12px;
}
.fr-search {
  display: flex; align-items: center; gap: 9px; height: 36px; width: min(400px, 100%);
  padding: 0 12px; border-radius: 11px; background: var(--f-glass-strong); border: 1px solid var(--f-stroke);
  color: var(--f-muted); font-size: 12.5px; text-align: left;
}
.fr-search span { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fr-search kbd { font-family: var(--font-mono); font-size: 10.5px; padding: 1px 6px; border-radius: 5px; background: var(--f-stroke); }

.fr-top-right { display: flex; align-items: center; gap: 8px; }
.fr-capsule {
  display: inline-flex; align-items: center; gap: 6px; height: 32px; padding: 0 12px;
  border-radius: 999px; background: var(--f-glass-strong); border: 1px solid var(--f-stroke);
  font-size: 12px; font-weight: 600; color: var(--f-sub);
}
.fr-capsule.ok { color: #10b981; }
.fr-capsule.ok i { width: 7px; height: 7px; border-radius: 50%; background: #10b981; }
.fr-circle-btn {
  position: relative; width: 34px; height: 34px; border-radius: 50%; background: var(--f-glass-strong);
  border: 1px solid var(--f-stroke); display: grid; place-items: center; color: var(--f-sub);
}
.fr-bell-dot {
  position: absolute; top: -3px; right: -3px; min-width: 17px; height: 17px; padding: 0 4px;
  border-radius: 999px; background: #ef4444; color: #fff; font-size: 10px; font-weight: 700; display: grid; place-items: center;
}
.fr-user-chip {
  display: inline-flex; align-items: center; gap: 7px; padding: 3px 11px 3px 4px;
  border-radius: 999px; background: var(--f-glass-strong); border: 1px solid var(--f-stroke);
  font-size: 12.5px; font-weight: 600; color: var(--f-text);
}
.fr-user-chip em {
  font-style: normal; width: 26px; height: 26px; border-radius: 50%; display: grid; place-items: center;
  background: linear-gradient(135deg, var(--f-accent), var(--f-accent2)); color: #fff; font-size: 10.5px; font-weight: 800;
}

.fr-body { display: flex; flex-direction: column; gap: 16px; }

/* 4-GAUGE COCKPIT */
.fr-gauge-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
}

.fr-glass-card {
  border-radius: 20px;
  border: 1px solid var(--f-border);
  background: var(--f-glass);
  backdrop-filter: blur(22px);
  box-shadow: var(--f-shadow);
  padding: 18px 20px;
}

.fr-gauge-card {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 10px;
}
.fr-gauge-card.clickable { cursor: pointer; transition: transform 0.16s ease; }
.fr-gauge-card.clickable:hover { transform: translateY(-2px); }

.fr-gauge-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 8px; }
.fr-gauge-head h3 { font-size: 15px; font-weight: 700; margin-top: 2px; }
.fr-mini-action {
  display: inline-flex; align-items: center; gap: 4px; height: 28px; padding: 0 9px;
  border-radius: 9px; border: 1px solid var(--f-stroke); background: var(--f-glass-strong);
  color: var(--f-sub); font-size: 11.5px; font-weight: 600;
}
.fr-mini-pill { font-size: 11px; font-weight: 700; padding: 3px 8px; border-radius: 999px; }
.fr-mini-pill.warn { background: rgba(245, 158, 11, 0.16); color: #f59e0b; }
.fr-mini-pill.ok { background: rgba(16, 185, 129, 0.14); color: #10b981; }

.fr-arc-wrap, .fr-speed-wrap { position: relative; display: grid; place-items: center; }
.fr-svg-arc { width: 138px; height: 114px; }
.fr-svg-speed { width: 152px; height: 94px; }
.arc-bg { fill: none; stroke: var(--f-stroke); stroke-width: 9; stroke-linecap: round; }
.arc-val { fill: none; stroke-width: 9; stroke-linecap: round; transition: stroke-dasharray 0.35s ease, stroke-dashoffset 0.35s ease; }
.arc-val.blue { stroke: url(#frBlueGrad); }
.arc-val.cyan { stroke: url(#frCyanGrad); }
.arc-val.violet { stroke: #7c3aed; }

.fr-arc-center {
  position: absolute; top: 38%; display: flex; flex-direction: column; align-items: center;
}
.fr-arc-center strong { font-size: 22px; font-weight: 800; }
.fr-arc-center span { font-size: 11px; color: var(--f-muted); }

.fr-speed-center {
  position: absolute; bottom: 8px; display: flex; flex-direction: column; align-items: center;
}
.fr-speed-center strong { font-size: 24px; font-weight: 800; line-height: 1; }
.fr-speed-center strong small { font-size: 12px; margin-left: 2px; font-weight: 600; color: var(--f-muted); }
.fr-speed-center span { font-size: 11px; color: var(--f-muted); margin-top: 4px; }

.fr-ring-row { display: flex; align-items: center; gap: 14px; padding: 6px 0; }
.fr-donut-wrap { position: relative; width: 92px; height: 92px; flex-shrink: 0; display: grid; place-items: center; }
.fr-donut-svg { width: 100%; height: 100%; }
.fr-donut-wrap strong { position: absolute; font-size: 16px; font-weight: 800; }
.fr-ring-stats { flex: 1; display: flex; flex-direction: column; gap: 6px; font-size: 12px; }
.fr-ring-stats div { display: flex; justify-content: space-between; }
.fr-ring-stats span { color: var(--f-muted); }

.fr-lib-total { display: flex; align-items: baseline; gap: 8px; margin-top: 6px; }
.fr-lib-total strong { font-size: 30px; font-weight: 800; letter-spacing: -0.02em; }
.fr-lib-total span { font-size: 12px; color: var(--f-muted); }
.fr-stack-bar { display: flex; height: 10px; border-radius: 999px; overflow: hidden; gap: 2px; margin: 6px 0; }
.fr-stack-bar span { display: block; height: 100%; border-radius: 999px; }
.fr-legend { display: flex; gap: 10px; flex-wrap: wrap; font-size: 11.5px; color: var(--f-sub); }
.fr-legend span { display: inline-flex; align-items: center; gap: 5px; }
.fr-legend i { width: 8px; height: 8px; border-radius: 50%; display: inline-block; }

.fr-gauge-foot {
  display: flex; justify-content: space-between; font-size: 11.5px; color: var(--f-muted);
  padding-top: 8px; border-top: 1px solid var(--f-stroke);
}

/* 12-COL SPLIT BODY */
.fr-split-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.85fr) minmax(300px, 1fr);
  gap: 16px;
  align-items: start;
}

.fr-col-main, .fr-col-side { display: flex; flex-direction: column; gap: 16px; min-width: 0; }

.fr-paste-bar { display: flex; gap: 10px; padding: 12px; }
.fr-paste-bar input {
  flex: 1; height: 42px; padding: 0 14px; border-radius: 13px;
  border: 1px solid var(--f-stroke); background: var(--f-glass-strong); color: var(--f-text); font-size: 13.5px;
}
.fr-pill-cta {
  height: 42px; padding: 0 18px; border: 0; border-radius: 13px;
  background: linear-gradient(135deg, var(--f-accent), var(--f-accent2));
  color: #fff; font-size: 13px; font-weight: 700; display: inline-flex; align-items: center; gap: 6px; white-space: nowrap;
}

.fr-pipe-row { display: flex; align-items: center; gap: 8px; }
.fr-pipe-node {
  flex: 1; display: flex; align-items: center; gap: 10px; padding: 11px; border-radius: 14px;
  border: 1px solid var(--f-stroke); background: var(--f-glass-strong); text-align: left; color: var(--f-text);
  transition: transform 0.14s ease, border-color 0.14s ease;
}
.fr-pipe-node:hover { transform: translateY(-2px); border-color: var(--f-accent); }
.fr-pipe-node strong { display: block; font-size: 12.5px; }
.fr-pipe-node small { display: block; font-size: 11px; color: var(--f-muted); margin-top: 1px; }
.fr-arrow { color: var(--f-muted); flex-shrink: 0; }

.fr-sec-head { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin-bottom: 14px; }
.fr-sec-head h3 { font-size: 15.5px; font-weight: 700; }
.fr-sec-head p { font-size: 12px; color: var(--f-muted); margin-top: 2px; }
.fr-soft-btn {
  padding: 6px 12px; border-radius: 10px; border: 1px solid var(--f-stroke);
  background: var(--f-glass-strong); color: var(--f-accent); font-size: 12px; font-weight: 650; white-space: nowrap;
}

.fr-shelf { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; }
.fr-poster {
  padding: 0; border-radius: 16px; overflow: hidden; border: 1px solid var(--f-stroke);
  background: var(--f-glass-strong); text-align: left; color: var(--f-text); transition: transform 0.16s ease;
}
.fr-poster:hover { transform: translateY(-3px); border-color: var(--f-accent); }
.fr-poster-art {
  height: 118px; padding: 11px; display: flex; flex-direction: column; justify-content: space-between; align-items: flex-start;
}
.fr-poster-tag {
  font-family: var(--font-mono); font-size: 10px; font-weight: 700; color: #fff;
  padding: 3px 8px; border-radius: 999px; background: rgba(0, 0, 0, 0.36); backdrop-filter: blur(8px);
}
.fr-poster-play {
  align-self: flex-end; width: 32px; height: 32px; border-radius: 50%;
  background: rgba(255, 255, 255, 0.25); backdrop-filter: blur(8px); color: #fff; display: grid; place-items: center;
}
.fr-poster-meta { padding: 11px 12px; }
.fr-poster-meta strong { display: block; font-size: 13.5px; }
.fr-poster-meta small { font-size: 11.5px; color: var(--f-muted); }

/* Right Column Alert & Ops */
.fr-fail-list { display: flex; flex-direction: column; gap: 10px; }
.fr-fail-item {
  padding: 12px; border-radius: 14px; border: 1px solid rgba(248, 113, 113, 0.28);
  background: rgba(248, 113, 113, 0.08); display: flex; flex-direction: column; gap: 6px;
}
.fr-fail-top { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; font-size: 13px; }
.fr-fail-top span { font-size: 11.5px; color: var(--f-sub); }
.fr-fail-item p { font-size: 11.5px; color: var(--f-sub); line-height: 1.45; }
.fr-fail-btns { display: flex; gap: 6px; margin-top: 2px; }
.fr-mini-cta {
  padding: 4px 10px; border: 0; border-radius: 8px; background: var(--f-accent); color: #fff; font-size: 11.5px; font-weight: 600;
}
.fr-mini-ghost {
  padding: 4px 10px; border: 1px solid var(--f-stroke); border-radius: 8px;
  background: var(--f-glass-strong); color: var(--f-sub); font-size: 11.5px; font-weight: 600;
}

.fr-all-clear {
  display: flex; flex-direction: column; align-items: center; gap: 6px; padding: 24px 12px; text-align: center;
}
.fr-all-clear small { font-size: 12px; color: var(--f-muted); }

.fr-ops-grid { display: grid; grid-template-columns: repeat(2, 1fr); gap: 9px; }
.fr-op-btn {
  display: flex; align-items: center; gap: 8px; padding: 11px 12px; border-radius: 13px;
  border: 1px solid var(--f-stroke); background: var(--f-glass-strong); color: var(--f-text);
  font-size: 12.5px; font-weight: 600;
}
.fr-op-btn:hover { border-color: var(--f-accent); color: var(--f-accent); }

@media (max-width: 1260px) {
  .fr-gauge-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .fr-split-grid { grid-template-columns: 1fr; }
}

@media (max-width: 900px) {
  .fr-window-body { grid-template-columns: 1fr; }
  .fr-welcome-pane { border-right: 0; border-bottom: 1px solid var(--f-stroke); }
  .fr-sidebar { display: none; }
  .fr-shelf { grid-template-columns: repeat(2, 1fr); }
  .fr-pipe-row { flex-direction: column; align-items: stretch; }
  .fr-arrow { display: none; }
}
</style>

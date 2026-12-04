<script setup lang="ts">
import {
  Activity,
  ArrowDownToLine,
  ArrowRight,
  CheckCircle2,
  Clapperboard,
  Cloud,
  Eye,
  EyeOff,
  Film,
  FolderTree,
  HardDrive,
  LayoutDashboard,
  Lock,
  Play,
  RefreshCw,
  Search,
  Settings,
  SlidersHorizontal,
  Sparkles,
  Terminal,
  WandSparkles,
} from 'lucide-vue-next'
import { computed, ref } from 'vue'

const props = defineProps<{
  view: 'login' | 'console'
  mode: 'dark' | 'light'
}>()

const showPass = ref(false)
const demoUser = ref('admin')
const demoPass = ref('••••••••••••')
const shareInput = ref('')
const activeNav = ref('dashboard')

const usedPct = 37.2
const ringCircumference = 2 * Math.PI * 46
const ringOffset = computed(() => ringCircumference * (1 - usedPct / 100))

const posters = [
  { title: '沙丘 2', year: '2024', spec: '4K · DV · Atmos', badge: '已入库', grad: 'linear-gradient(145deg,#78350f,#451a03 55%,#1c1917)' },
  { title: '沧元图', year: '2023', spec: '2160P · 60FPS', badge: '追更 S01E73', grad: 'linear-gradient(145deg,#1e3a5f,#0f172a 55%,#090d16)' },
  { title: '星际穿越', year: '2014', spec: 'REMUX · HDR10', badge: '302 直链', grad: 'linear-gradient(145deg,#3f3f46,#18181b 55%,#09090b)' },
]

const mediaQueue = [
  { name: '沙丘 2 (2024)', sub: '电影 / 欧美电影 · tmdbid-693134', specs: ['2160P', 'Dolby Vision', 'Atmos'], status: '已完成', ok: true, time: '2 分钟前' },
  { name: '沧元图 · S01E73', sub: '电视剧 / 国漫 · tmdbid-229192', specs: ['2160P', '60FPS', 'HEVC'], status: '直链就绪', ok: true, time: '14 分钟前' },
  { name: '阿凡达：水之道 (2022)', sub: '接收目录 · 自动识别中', specs: ['4K', 'HDR10', 'TrueHD'], status: '整理中 82%', ok: false, time: '正在处理' },
]
</script>

<template>
  <div class="obs-root" :class="props.mode">
    <!-- LOGIN PREVIEW -->
    <div v-if="props.view === 'login'" class="obs-login">
      <!-- Left Cinema Stage -->
      <section class="obs-stage">
        <div class="obs-spotlight"></div>
        <div class="obs-letterbox-grid"></div>

        <div class="obs-stage-inner">
          <div class="obs-stage-top">
            <span class="obs-badge-gold"><Sparkles :size="12" /> PRIVATE CINEMA ENGINE · V2</span>
            <span class="obs-live-dot"><i /> 302 GATEWAY ONLINE · 14ms</span>
          </div>

          <div class="obs-hero-copy">
            <h1>
              把 115 云端原盘<br />
              <span>优雅接入私人影院</span>
            </h1>
            <p>
              从分享链接投递、TMDB 精细刮削、多版本洗版，到 Jellyfin / Emby 零转码 302 原画直链播放，一站式全自动掌控。
            </p>
          </div>

          <!-- Glowing Pipeline Strip -->
          <div class="obs-pipeline">
            <div class="pipe-node active">
              <Cloud :size="16" />
              <div>
                <strong>115 云端转存</strong>
                <span>秒传与分片入库</span>
              </div>
            </div>
            <ArrowRight :size="14" class="pipe-arrow" />
            <div class="pipe-node">
              <WandSparkles :size="16" />
              <div>
                <strong>TMDB 整理</strong>
                <span>精准识别与分类</span>
              </div>
            </div>
            <ArrowRight :size="14" class="pipe-arrow" />
            <div class="pipe-node">
              <Play :size="16" />
              <div>
                <strong>302 原盘直链</strong>
                <span>4K DV 零转码</span>
              </div>
            </div>
          </div>

          <!-- Artistic Poster Strip -->
          <div class="obs-poster-strip">
            <div v-for="p in posters" :key="p.title" class="obs-poster-card" :style="{ background: p.grad }">
              <div class="poster-top">
                <span class="poster-spec">{{ p.spec }}</span>
                <Clapperboard :size="14" />
              </div>
              <div class="poster-bottom">
                <strong>{{ p.title }}</strong>
                <small>{{ p.year }} · {{ p.badge }}</small>
              </div>
            </div>
          </div>
        </div>
      </section>

      <!-- Right Glass Form -->
      <section class="obs-auth-col">
        <form class="obs-auth-box" @submit.prevent>
          <div class="obs-brand">
            <span class="obs-logo"><Film :size="20" /></span>
            <div>
              <strong>115 Direct</strong>
              <span>CINEMA OPS CONSOLE</span>
            </div>
          </div>

          <div class="obs-auth-head">
            <h2>欢迎回到放映中枢</h2>
            <p>输入管理员或操作员凭据进入控制台</p>
          </div>

          <label class="obs-field">
            <span>账号</span>
            <input v-model="demoUser" class="obs-input" placeholder="admin" />
          </label>

          <label class="obs-field">
            <span>密码</span>
            <div class="obs-pass-wrap">
              <input v-model="demoPass" class="obs-input" :type="showPass ? 'text' : 'password'" />
              <button type="button" class="obs-eye" @click="showPass = !showPass">
                <EyeOff v-if="showPass" :size="15" />
                <Eye v-else :size="15" />
              </button>
            </div>
          </label>

          <button type="submit" class="obs-submit">
            <Lock :size="15" />
            进入影院控制台
          </button>

          <div class="obs-auth-foot">
            <span>AES-GCM 本地凭据加密</span>
            <span>·</span>
            <span>RBAC 角色隔离</span>
          </div>
        </form>
      </section>
    </div>

    <!-- CONSOLE PREVIEW -->
    <div v-else class="obs-console">
      <aside class="obs-sidebar">
        <div class="obs-side-brand">
          <span class="obs-logo small"><Film :size="16" /></span>
          <div>
            <strong>115 Direct</strong>
            <span>CINEMA OPS</span>
          </div>
        </div>
        <nav class="obs-nav">
          <button
            v-for="item in [
              { id: 'dashboard', label: '影院总览', icon: LayoutDashboard },
              { id: 'ingest', label: '转存与同步', icon: ArrowDownToLine, badge: '2' },
              { id: 'organize', label: '媒体整理', icon: WandSparkles },
              { id: 'files', label: '目录与诊断', icon: FolderTree },
              { id: 'obs', label: '播放观测', icon: Activity },
              { id: 'policy', label: '洗版策略', icon: SlidersHorizontal },
              { id: 'settings', label: '系统设置', icon: Settings },
            ]"
            :key="item.id"
            type="button"
            class="obs-nav-btn"
            :class="{ active: activeNav === item.id }"
            @click="activeNav = item.id"
          >
            <component :is="item.icon" :size="16" />
            <span>{{ item.label }}</span>
            <em v-if="item.badge">{{ item.badge }}</em>
          </button>
        </nav>
        <div class="obs-side-vip">
          <span class="vip-chip">115 VIP 8</span>
          <strong>剩余 72.2 TB</strong>
          <small>302 直链签名正常</small>
        </div>
      </aside>

      <div class="obs-main">
        <header class="obs-topbar">
          <div class="obs-search">
            <Search :size="14" />
            <span>搜索影片、执行记录或粘贴 115 分享链接…</span>
            <kbd>⌘K</kbd>
          </div>
          <div class="obs-top-right">
            <span class="obs-pill ok"><i /> 115 已连接</span>
            <span class="obs-pill"><RefreshCw :size="12" /> 同步空闲</span>
            <span class="obs-icon-btn"><Terminal :size="15" /></span>
            <span class="obs-avatar">AD</span>
          </div>
        </header>

        <div class="obs-content">
          <!-- Hero Command Bar -->
          <div class="obs-hero-bar">
            <div class="obs-hero-bar-text">
              <span class="obs-kicker">CINEMA COMMAND DECK</span>
              <h2>工作台总览</h2>
            </div>
            <div class="obs-quick-input">
              <input v-model="shareInput" placeholder="粘贴 115 分享链接（自动识别提取码与 TMDB）…" />
              <button type="button" class="obs-gold-btn"><ArrowDownToLine :size="14" /> 立即转存</button>
            </div>
          </div>

          <!-- Top Metrics + Radial Storage Gauge -->
          <div class="obs-grid-top">
            <div class="obs-metric-stack">
              <div class="obs-kpi-row">
                <article class="obs-card kpi">
                  <span>已入库影片 / 剧集</span>
                  <strong class="num">1,247</strong>
                  <small class="gold-text"><CheckCircle2 :size="12" /> 100% 302 直链可播</small>
                </article>
                <article class="obs-card kpi">
                  <span>今日转存与刮削</span>
                  <strong class="num">50</strong>
                  <small>0 项阻塞 · 全部完成</small>
                </article>
                <article class="obs-card kpi">
                  <span>平均起播响应</span>
                  <strong class="num">184 ms</strong>
                  <small>CDN 命中率 98.4%</small>
                </article>
              </div>

              <!-- 4-stage live pipeline telemetry -->
              <article class="obs-card obs-telemetry">
                <div class="obs-card-head">
                  <strong>媒体自动化链路实时状态</strong>
                  <span class="obs-kicker">ALL SYSTEMS NOMINAL</span>
                </div>
                <div class="obs-flow">
                  <div class="flow-step"><Cloud :size="15" /><div><b>115 接收</b><small>2 个活跃</small></div></div>
                  <div class="flow-line"></div>
                  <div class="flow-step"><WandSparkles :size="15" /><div><b>TMDB 识别</b><small>缓存命中 94%</small></div></div>
                  <div class="flow-line"></div>
                  <div class="flow-step"><HardDrive :size="15" /><div><b>STRM 落盘</b><small>1,247 索引</small></div></div>
                  <div class="flow-line"></div>
                  <div class="flow-step gold"><Play :size="15" /><div><b>Jellyfin 302</b><small>原画零转码</small></div></div>
                </div>
              </article>
            </div>

            <!-- SVG Circular Gauge Card -->
            <article class="obs-card obs-ring-card">
              <div class="obs-card-head">
                <strong>115 云端容量</strong>
                <span class="vip-chip">VIP 8</span>
              </div>
              <div class="obs-ring-wrap">
                <svg viewBox="0 0 120 120" class="obs-ring-svg">
                  <defs>
                    <linearGradient id="obsGoldGrad" x1="0%" y1="0%" x2="100%" y2="100%">
                      <stop offset="0%" stop-color="#fbbf24" />
                      <stop offset="100%" stop-color="#d97706" />
                    </linearGradient>
                  </defs>
                  <circle cx="60" cy="60" r="46" class="ring-bg" />
                  <circle
                    cx="60"
                    cy="60"
                    r="46"
                    class="ring-val"
                    :stroke-dasharray="ringCircumference"
                    :stroke-dashoffset="ringOffset"
                  />
                </svg>
                <div class="ring-center">
                  <strong class="num">{{ usedPct }}%</strong>
                  <span>已用 42.8 TB</span>
                </div>
              </div>
              <div class="obs-ring-foot">
                <span>总容量 115.0 TB</span>
                <strong class="gold-text">剩 72.2 TB</strong>
              </div>
            </article>
          </div>

          <!-- Recent Cinema Organizing Cards -->
          <article class="obs-card">
            <div class="obs-card-head">
              <div>
                <strong>近期媒体入库与规格标签</strong>
                <p>以蓝光原盘规格徽章呈现整理结果，异常项自动高亮原因</p>
              </div>
              <button type="button" class="obs-ghost-btn">查看全部整理记录 →</button>
            </div>
            <div class="obs-media-list">
              <div v-for="item in mediaQueue" :key="item.name" class="obs-media-row">
                <div class="obs-media-thumb"><Clapperboard :size="17" /></div>
                <div class="obs-media-info">
                  <strong>{{ item.name }}</strong>
                  <small>{{ item.sub }}</small>
                </div>
                <div class="obs-spec-row">
                  <span v-for="sp in item.specs" :key="sp" class="obs-spec-tag">{{ sp }}</span>
                </div>
                <span class="obs-status-tag" :class="item.ok ? 'ok' : 'gold'">{{ item.status }}</span>
                <span class="obs-time">{{ item.time }}</span>
              </div>
            </div>
          </article>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.obs-root {
  --o-bg: #07080d;
  --o-surface: #0e1018;
  --o-elevated: #151824;
  --o-border: rgba(255, 255, 255, 0.08);
  --o-border-gold: rgba(245, 158, 11, 0.34);
  --o-text: #f8fafc;
  --o-sub: #9ca3af;
  --o-muted: #6b7280;
  --o-gold: #f59e0b;
  --o-gold-hi: #fbbf24;
  --o-gold-soft: rgba(245, 158, 11, 0.14);
  --o-ok: #34d399;
  min-height: 100vh;
  background: var(--o-bg);
  color: var(--o-text);
  font-family: var(--font-sans);
}

.obs-root.light {
  --o-bg: #f8f5ef;
  --o-surface: #ffffff;
  --o-elevated: #f3ede2;
  --o-border: rgba(120, 88, 40, 0.14);
  --o-border-gold: rgba(180, 83, 9, 0.34);
  --o-text: #1c160e;
  --o-sub: #5c4f3d;
  --o-muted: #8a7a64;
  --o-gold: #b45309;
  --o-gold-hi: #d97706;
  --o-gold-soft: rgba(217, 119, 6, 0.12);
  --o-ok: #059669;
}

/* LOGIN */
.obs-login {
  min-height: 100vh;
  display: grid;
  grid-template-columns: 1.32fr 1fr;
}

.obs-stage {
  position: relative;
  overflow: hidden;
  padding: 88px 56px 48px;
  display: flex;
  flex-direction: column;
  justify-content: center;
  border-right: 1px solid var(--o-border);
  background: radial-gradient(circle at 18% 15%, rgba(245, 158, 11, 0.18), transparent 46%),
    radial-gradient(circle at 82% 85%, rgba(217, 119, 6, 0.12), transparent 45%),
    var(--o-bg);
}

.obs-letterbox-grid {
  position: absolute;
  inset: 0;
  background-image: linear-gradient(var(--o-border) 1px, transparent 1px),
    linear-gradient(90deg, var(--o-border) 1px, transparent 1px);
  background-size: 56px 56px;
  mask-image: radial-gradient(circle at 35% 40%, #000 18%, transparent 72%);
  pointer-events: none;
}

.obs-stage-inner {
  position: relative;
  z-index: 2;
  max-width: 640px;
  display: flex;
  flex-direction: column;
  gap: 28px;
}

.obs-stage-top {
  display: flex;
  align-items: center;
  gap: 14px;
  flex-wrap: wrap;
}

.obs-badge-gold {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 11px;
  border-radius: 999px;
  border: 1px solid var(--o-border-gold);
  background: var(--o-gold-soft);
  color: var(--o-gold-hi);
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.08em;
}

.obs-live-dot {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 11px;
  font-family: var(--font-mono);
  color: var(--o-sub);
}

.obs-live-dot i {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--o-ok);
  box-shadow: 0 0 10px var(--o-ok);
}

.obs-hero-copy h1 {
  font-size: clamp(30px, 3.6vw, 44px);
  font-weight: 750;
  line-height: 1.18;
  letter-spacing: -0.03em;
}

.obs-hero-copy h1 span {
  background: linear-gradient(90deg, #fbbf24, #f59e0b, #fde68a);
  -webkit-background-clip: text;
  background-clip: text;
  color: transparent;
}

.obs-root.light .obs-hero-copy h1 span {
  background: linear-gradient(90deg, #b45309, #d97706);
  -webkit-background-clip: text;
  background-clip: text;
  color: transparent;
}

.obs-hero-copy p {
  margin-top: 14px;
  font-size: 14.5px;
  line-height: 1.7;
  color: var(--o-sub);
  max-width: 520px;
}

.obs-pipeline {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.pipe-node {
  flex: 1;
  min-width: 145px;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 14px;
  border-radius: 12px;
  border: 1px solid var(--o-border);
  background: var(--o-surface);
}

.pipe-node.active {
  border-color: var(--o-border-gold);
  box-shadow: inset 0 1px 0 rgba(251, 191, 36, 0.25);
}

.pipe-node svg {
  color: var(--o-gold-hi);
  flex-shrink: 0;
}

.pipe-node strong {
  display: block;
  font-size: 12.5px;
}

.pipe-node span {
  display: block;
  font-size: 11px;
  color: var(--o-muted);
}

.pipe-arrow {
  color: var(--o-gold);
  opacity: 0.7;
}

.obs-poster-strip {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 12px;
}

.obs-poster-card {
  height: 124px;
  padding: 13px;
  border-radius: 14px;
  border: 1px solid rgba(255, 255, 255, 0.14);
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  color: #f8fafc;
  box-shadow: 0 14px 32px rgba(0, 0, 0, 0.28);
}

.poster-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  color: #fde68a;
}

.poster-spec {
  font-size: 10px;
  font-family: var(--font-mono);
  font-weight: 700;
  padding: 2px 7px;
  border-radius: 5px;
  background: rgba(0, 0, 0, 0.42);
  border: 1px solid rgba(251, 191, 36, 0.35);
}

.poster-bottom strong {
  display: block;
  font-size: 15px;
}

.poster-bottom small {
  font-size: 11px;
  color: rgba(248, 250, 252, 0.75);
}

.obs-auth-col {
  display: grid;
  place-items: center;
  padding: 88px 36px 40px;
  background: var(--o-surface);
}

.obs-auth-box {
  width: min(390px, 100%);
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.obs-brand {
  display: flex;
  align-items: center;
  gap: 12px;
}

.obs-logo {
  width: 42px;
  height: 42px;
  border-radius: 12px;
  display: grid;
  place-items: center;
  background: linear-gradient(135deg, #fbbf24, #d97706);
  color: #1c1202;
  box-shadow: 0 8px 24px rgba(245, 158, 11, 0.32);
}

.obs-logo.small {
  width: 34px;
  height: 34px;
  border-radius: 10px;
}

.obs-brand strong {
  display: block;
  font-size: 18px;
  letter-spacing: -0.02em;
}

.obs-brand span {
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.14em;
  color: var(--o-gold-hi);
}

.obs-auth-head h2 {
  font-size: 24px;
  font-weight: 700;
  letter-spacing: -0.02em;
}

.obs-auth-head p {
  margin-top: 5px;
  font-size: 13px;
  color: var(--o-sub);
}

.obs-field {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.obs-field span {
  font-size: 12px;
  font-weight: 600;
  color: var(--o-sub);
}

.obs-input {
  width: 100%;
  height: 44px;
  padding: 0 14px;
  border-radius: 10px;
  border: 1px solid var(--o-border);
  background: var(--o-bg);
  color: var(--o-text);
  font-size: 14px;
  transition: border-color 0.16s ease, box-shadow 0.16s ease;
}

.obs-input:focus {
  outline: none;
  border-color: var(--o-gold);
  box-shadow: 0 0 0 3px var(--o-gold-soft);
}

.obs-pass-wrap {
  position: relative;
}

.obs-pass-wrap .obs-input {
  padding-right: 42px;
}

.obs-eye {
  position: absolute;
  right: 8px;
  top: 50%;
  transform: translateY(-50%);
  width: 30px;
  height: 30px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: var(--o-muted);
  display: grid;
  place-items: center;
}

.obs-submit {
  height: 46px;
  border: 0;
  border-radius: 10px;
  background: linear-gradient(135deg, #fbbf24, #d97706);
  color: #1c1202;
  font-size: 14px;
  font-weight: 700;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  box-shadow: 0 10px 26px rgba(245, 158, 11, 0.28);
}

.obs-auth-foot {
  display: flex;
  justify-content: center;
  gap: 10px;
  font-size: 11.5px;
  color: var(--o-muted);
  padding-top: 8px;
  border-top: 1px solid var(--o-border);
}

/* CONSOLE */
.obs-console {
  min-height: 100vh;
  display: flex;
  padding-top: 56px;
}

.obs-sidebar {
  width: 242px;
  flex-shrink: 0;
  background: var(--o-surface);
  border-right: 1px solid var(--o-border);
  padding: 18px 12px;
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.obs-side-brand {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 4px 8px;
}

.obs-side-brand strong { display: block; font-size: 15px; }
.obs-side-brand span { font-size: 9.5px; letter-spacing: 0.14em; color: var(--o-gold-hi); font-weight: 700; }

.obs-nav {
  display: flex;
  flex-direction: column;
  gap: 4px;
  flex: 1;
}

.obs-nav-btn {
  display: flex;
  align-items: center;
  gap: 10px;
  height: 40px;
  padding: 0 12px;
  border-radius: 10px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--o-sub);
  font-size: 13px;
  font-weight: 600;
  text-align: left;
}

.obs-nav-btn span { flex: 1; }
.obs-nav-btn em {
  font-style: normal;
  font-size: 11px;
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--o-gold-soft);
  color: var(--o-gold-hi);
}

.obs-nav-btn.active {
  background: var(--o-gold-soft);
  border-color: var(--o-border-gold);
  color: var(--o-gold-hi);
  box-shadow: inset 0 1px 0 rgba(251, 191, 36, 0.2);
}

.obs-side-vip {
  padding: 14px;
  border-radius: 12px;
  border: 1px solid var(--o-border-gold);
  background: linear-gradient(150deg, var(--o-gold-soft), transparent);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.vip-chip {
  width: fit-content;
  font-size: 10px;
  font-weight: 800;
  letter-spacing: 0.06em;
  padding: 2px 7px;
  border-radius: 5px;
  background: linear-gradient(135deg, #fbbf24, #d97706);
  color: #1c1202;
}

.obs-side-vip strong { font-size: 15px; margin-top: 4px; }
.obs-side-vip small { font-size: 11.5px; color: var(--o-sub); }

.obs-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}

.obs-topbar {
  height: 58px;
  padding: 0 24px;
  border-bottom: 1px solid var(--o-border);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.obs-search {
  display: flex;
  align-items: center;
  gap: 9px;
  height: 36px;
  width: min(360px, 100%);
  padding: 0 12px;
  border-radius: 9px;
  border: 1px solid var(--o-border);
  background: var(--o-surface);
  color: var(--o-muted);
  font-size: 12.5px;
}

.obs-search span { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.obs-search kbd {
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--o-elevated);
  border: 1px solid var(--o-border);
  font-family: var(--font-mono);
  font-size: 11px;
}

.obs-top-right { display: flex; align-items: center; gap: 8px; }
.obs-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 11px;
  border-radius: 999px;
  border: 1px solid var(--o-border);
  background: var(--o-surface);
  font-size: 12px;
  color: var(--o-sub);
}
.obs-pill.ok { color: var(--o-ok); border-color: rgba(52, 211, 153, 0.35); }
.obs-pill.ok i { width: 6px; height: 6px; border-radius: 50%; background: var(--o-ok); }
.obs-icon-btn {
  width: 32px; height: 32px; border-radius: 8px; border: 1px solid var(--o-border);
  display: grid; place-items: center; color: var(--o-sub);
}
.obs-avatar {
  width: 30px; height: 30px; border-radius: 50%; display: grid; place-items: center;
  background: linear-gradient(135deg, #fbbf24, #d97706); color: #1c1202; font-size: 11px; font-weight: 800;
}

.obs-content {
  padding: 22px 26px 40px;
  display: flex;
  flex-direction: column;
  gap: 18px;
  max-width: 1320px;
  width: 100%;
  margin: 0 auto;
}

.obs-hero-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
}

.obs-kicker {
  font-size: 10.5px;
  font-weight: 750;
  letter-spacing: 0.14em;
  color: var(--o-gold-hi);
}

.obs-hero-bar h2 { font-size: 24px; font-weight: 700; margin-top: 2px; }

.obs-quick-input {
  display: flex;
  gap: 8px;
  width: min(520px, 100%);
}

.obs-quick-input input {
  flex: 1;
  height: 40px;
  padding: 0 13px;
  border-radius: 10px;
  border: 1px solid var(--o-border);
  background: var(--o-surface);
  color: var(--o-text);
  font-size: 13px;
}

.obs-gold-btn {
  height: 40px;
  padding: 0 16px;
  border: 0;
  border-radius: 10px;
  background: linear-gradient(135deg, #fbbf24, #d97706);
  color: #1c1202;
  font-size: 13px;
  font-weight: 700;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  white-space: nowrap;
}

.obs-grid-top {
  display: grid;
  grid-template-columns: 1.9fr 1fr;
  gap: 16px;
}

.obs-metric-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.obs-kpi-row {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 14px;
}

.obs-card {
  background: var(--o-surface);
  border: 1px solid var(--o-border);
  border-radius: 16px;
  padding: 18px 20px;
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.05);
}

.obs-card.kpi {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.obs-card.kpi span { font-size: 12px; color: var(--o-sub); }
.obs-card.kpi strong { font-size: 28px; font-weight: 750; letter-spacing: -0.02em; }
.obs-card.kpi small { font-size: 12px; color: var(--o-muted); display: inline-flex; align-items: center; gap: 4px; }
.gold-text { color: var(--o-gold-hi) !important; }

.obs-card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 14px;
}

.obs-card-head strong { font-size: 14.5px; }
.obs-card-head p { font-size: 12px; color: var(--o-muted); margin-top: 2px; }

.obs-flow {
  display: flex;
  align-items: center;
  gap: 8px;
}

.flow-step {
  flex: 1;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 11px 12px;
  border-radius: 11px;
  border: 1px solid var(--o-border);
  background: var(--o-elevated);
}

.flow-step.gold {
  border-color: var(--o-border-gold);
  background: var(--o-gold-soft);
}

.flow-step svg { color: var(--o-gold-hi); flex-shrink: 0; }
.flow-step b { display: block; font-size: 12.5px; }
.flow-step small { font-size: 11px; color: var(--o-muted); }

.flow-line {
  width: 18px;
  height: 2px;
  background: linear-gradient(90deg, var(--o-border), var(--o-gold));
  flex-shrink: 0;
}

.obs-ring-card {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
}

.obs-ring-wrap {
  position: relative;
  width: 148px;
  height: 148px;
  margin: 4px auto;
}

.obs-ring-svg {
  width: 100%;
  height: 100%;
  transform: rotate(-90deg);
}

.ring-bg {
  fill: none;
  stroke: var(--o-elevated);
  stroke-width: 9;
}

.ring-val {
  fill: none;
  stroke: url(#obsGoldGrad);
  stroke-width: 9;
  stroke-linecap: round;
}

.ring-center {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
}

.ring-center strong { font-size: 24px; }
.ring-center span { font-size: 11px; color: var(--o-muted); }

.obs-ring-foot {
  display: flex;
  justify-content: space-between;
  font-size: 12px;
  color: var(--o-sub);
  padding-top: 10px;
  border-top: 1px solid var(--o-border);
}

.obs-ghost-btn {
  border: 1px solid var(--o-border);
  background: transparent;
  color: var(--o-sub);
  border-radius: 8px;
  padding: 6px 12px;
  font-size: 12px;
}

.obs-media-list { display: flex; flex-direction: column; gap: 8px; }
.obs-media-row {
  display: grid;
  grid-template-columns: 38px minmax(0, 1.3fr) auto auto auto;
  align-items: center;
  gap: 14px;
  padding: 11px 13px;
  border-radius: 12px;
  border: 1px solid var(--o-border);
  background: var(--o-elevated);
}

.obs-media-thumb {
  width: 38px; height: 38px; border-radius: 9px;
  background: var(--o-gold-soft); border: 1px solid var(--o-border-gold);
  color: var(--o-gold-hi); display: grid; place-items: center;
}

.obs-media-info strong { display: block; font-size: 13.5px; }
.obs-media-info small { font-size: 11.5px; color: var(--o-muted); }

.obs-spec-row { display: flex; gap: 5px; flex-wrap: wrap; }
.obs-spec-tag {
  font-family: var(--font-mono);
  font-size: 10.5px;
  font-weight: 700;
  padding: 2px 7px;
  border-radius: 5px;
  border: 1px solid var(--o-border-gold);
  color: var(--o-gold-hi);
  background: var(--o-gold-soft);
}

.obs-status-tag {
  font-size: 11.5px;
  font-weight: 600;
  padding: 3px 9px;
  border-radius: 999px;
}
.obs-status-tag.ok { background: rgba(52, 211, 153, 0.14); color: var(--o-ok); }
.obs-status-tag.gold { background: var(--o-gold-soft); color: var(--o-gold-hi); }
.obs-time { font-size: 12px; color: var(--o-muted); }

@media (max-width: 980px) {
  .obs-login, .obs-grid-top { grid-template-columns: 1fr; }
  .obs-sidebar { display: none; }
  .obs-kpi-row, .obs-poster-strip { grid-template-columns: 1fr; }
  .obs-flow { flex-direction: column; align-items: stretch; }
  .flow-line { display: none; }
  .obs-media-row { grid-template-columns: 38px 1fr; }
}
</style>

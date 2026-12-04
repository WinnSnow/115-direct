<script setup lang="ts">
import {
  Activity,
  ArrowDownToLine,
  ArrowUpRight,
  ChevronRight,
  Cpu,
  Eye,
  EyeOff,
  FolderTree,
  LayoutDashboard,
  Radio,
  RefreshCw,
  Search,
  Settings,
  ShieldCheck,
  SlidersHorizontal,
  Terminal,
  WandSparkles,
  Zap,
} from 'lucide-vue-next'
import { ref } from 'vue'

const props = defineProps<{
  view: 'login' | 'console'
  mode: 'dark' | 'light'
}>()

const showPass = ref(false)
const demoUser = ref('admin')
const demoPass = ref('••••••••••••')
const activeNav = ref('dashboard')

const probes = [
  { name: '115 CDN Direct', ms: '18ms', ok: true },
  { name: 'TMDB API v4', ms: '42ms', ok: true },
  { name: 'Jellyfin Proxy', ms: '3ms', ok: true },
  { name: 'WeCom Callback', ms: '64ms', ok: true },
]

const events = [
  { id: 'TR-9041', title: '沙丘 2 (2024)', meta: '2160P · DV · HEVC', stage: '302 READY', latency: '142ms', time: '04:28:12' },
  { id: 'TR-9040', title: '沧元图 S01E73', meta: '2160P · 60FPS · AAC', stage: 'ORGANIZED', latency: '210ms', time: '04:19:04' },
  { id: 'EX-0003', title: '沧元图 (2023) · poster.jpg', meta: 'image.tmdb.org · EOF', stage: 'RETRYABLE', latency: 'timeout', time: '10-03 14:39' },
]
</script>

<template>
  <div class="lin-root" :class="props.mode">
    <!-- LOGIN PREVIEW -->
    <div v-if="props.view === 'login'" class="lin-login">
      <div class="lin-aurora"></div>
      <div class="lin-dots"></div>

      <div class="lin-login-stack">
        <!-- Top Precision Telemetry Strip -->
        <div class="lin-probe-strip">
          <span><i class="dot ok" /> ADMIN :9527</span>
          <span><i class="dot info" /> 302 GATEWAY :9096</span>
          <span><Zap :size="12" /> ZERO-TRANSCODE</span>
        </div>

        <!-- Razor-Sharp Frosted Card -->
        <form class="lin-card" @submit.prevent>
          <div class="lin-card-head">
            <div class="lin-mark"><Cpu :size="18" /></div>
            <div>
              <h1>115 Direct</h1>
              <p>Authenticate to access media pipeline &amp; 302 edge gateway</p>
            </div>
          </div>

          <div class="lin-fields">
            <label class="lin-field">
              <span>USERNAME</span>
              <input v-model="demoUser" class="lin-input mono" />
            </label>

            <label class="lin-field">
              <span>PASSWORD</span>
              <div class="lin-pass-wrap">
                <input v-model="demoPass" class="lin-input mono" :type="showPass ? 'text' : 'password'" />
                <button type="button" class="lin-eye" @click="showPass = !showPass">
                  <EyeOff v-if="showPass" :size="14" />
                  <Eye v-else :size="14" />
                </button>
              </div>
            </label>
          </div>

          <button type="submit" class="lin-submit">
            <span>Sign in to Console</span>
            <ArrowUpRight :size="15" />
          </button>

          <div class="lin-card-foot mono">
            <span><ShieldCheck :size="13" /> CSRF + HttpOnly Session</span>
            <kbd>↵ Enter</kbd>
          </div>
        </form>
      </div>
    </div>

    <!-- CONSOLE PREVIEW -->
    <div v-else class="lin-console">
      <aside class="lin-sidebar">
        <div class="lin-side-top">
          <span class="lin-mark sm"><Cpu :size="14" /></span>
          <strong>115-direct</strong>
          <span class="lin-ver mono">v2.0</span>
        </div>

        <nav class="lin-nav">
          <div class="lin-nav-group">CORE</div>
          <button
            v-for="item in [
              { id: 'dashboard', label: 'Overview', icon: LayoutDashboard },
              { id: 'ingest', label: 'Transfers & Sync', icon: ArrowDownToLine, count: '2' },
              { id: 'organize', label: 'Media Organize', icon: WandSparkles, count: '3' },
              { id: 'files', label: 'Directories & 302', icon: FolderTree },
            ]"
            :key="item.id"
            type="button"
            class="lin-nav-item"
            :class="{ active: activeNav === item.id }"
            @click="activeNav = item.id"
          >
            <component :is="item.icon" :size="15" />
            <span>{{ item.label }}</span>
            <code v-if="item.count">{{ item.count }}</code>
          </button>

          <div class="lin-nav-group" style="margin-top: 12px">SYSTEM</div>
          <button
            v-for="item in [
              { id: 'obs', label: 'Observability', icon: Activity },
              { id: 'policy', label: 'Policies', icon: SlidersHorizontal },
              { id: 'settings', label: 'Settings', icon: Settings },
            ]"
            :key="item.id"
            type="button"
            class="lin-nav-item"
            :class="{ active: activeNav === item.id }"
            @click="activeNav = item.id"
          >
            <component :is="item.icon" :size="15" />
            <span>{{ item.label }}</span>
          </button>
        </nav>

        <div class="lin-side-status mono">
          <span><i class="dot ok" /> pan.115.com</span>
          <span>42.8 / 115 TB</span>
        </div>
      </aside>

      <div class="lin-main">
        <header class="lin-topbar">
          <div class="lin-crumb">
            <span>115 Direct</span>
            <ChevronRight :size="13" />
            <strong>Overview</strong>
          </div>
          <div class="lin-top-actions">
            <div class="lin-cmd"><Search :size="13" /><span>Command or paste 115 link…</span><kbd>⌘K</kbd></div>
            <span class="lin-mini-btn"><Terminal :size="14" /></span>
            <span class="lin-mini-btn"><RefreshCw :size="14" /></span>
          </div>
        </header>

        <div class="lin-bento-wrap">
          <!-- Asymmetric Bento Grid -->
          <div class="lin-bento">
            <!-- Big Sparkline + Throughput Card -->
            <article class="lin-box span-8">
              <div class="lin-box-head">
                <div>
                  <span class="lin-micro mono">302 STREAMING &amp; PIPELINE TELEMETRY</span>
                  <h2>1,247 Media Indexed</h2>
                </div>
                <span class="lin-chip-blue mono"><Radio :size="12" /> LIVE · 0 ERRORS</span>
              </div>
              <svg viewBox="0 0 560 92" class="lin-spark" preserveAspectRatio="none">
                <defs>
                  <linearGradient id="linArea" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stop-color="#38bdf8" stop-opacity="0.28" />
                    <stop offset="100%" stop-color="#818cf8" stop-opacity="0" />
                  </linearGradient>
                  <linearGradient id="linStroke" x1="0" y1="0" x2="1" y2="0">
                    <stop offset="0%" stop-color="#38bdf8" />
                    <stop offset="100%" stop-color="#818cf8" />
                  </linearGradient>
                </defs>
                <path d="M0,74 C55,68 95,40 150,48 C210,56 260,22 325,30 C390,38 440,14 500,24 L560,16 L560,92 L0,92 Z" fill="url(#linArea)" />
                <path d="M0,74 C55,68 95,40 150,48 C210,56 260,22 325,30 C390,38 440,14 500,24 L560,16" fill="none" stroke="url(#linStroke)" stroke-width="2.2" />
              </svg>
              <div class="lin-stat-strip mono">
                <div><span>TRANSFERS</span><strong>50 / 50</strong></div>
                <div><span>TMDB CACHE HIT</span><strong>94.2%</strong></div>
                <div><span>P95 302 REDIRECT</span><strong>168 ms</strong></div>
                <div><span>STORAGE FREE</span><strong>72.2 TB</strong></div>
              </div>
            </article>

            <!-- Latency Probe Matrix -->
            <article class="lin-box span-4">
              <div class="lin-box-head">
                <span class="lin-micro mono">UPSTREAM PROBES</span>
                <span class="mono" style="font-size: 11px; color: var(--l-cyan)">4/4 UP</span>
              </div>
              <div class="lin-probes">
                <div v-for="p in probes" :key="p.name" class="lin-probe-row">
                  <span><i class="dot ok" /> {{ p.name }}</span>
                  <code class="mono">{{ p.ms }}</code>
                </div>
              </div>
              <div class="lin-storage-bar">
                <div class="lin-bar-head mono"><span>115 QUOTA</span><span>37.2%</span></div>
                <div class="lin-track"><div class="lin-fill" style="width: 37.2%"></div></div>
              </div>
            </article>

            <!-- Compact High-Density Stream Table -->
            <article class="lin-box span-12">
              <div class="lin-box-head">
                <span class="lin-micro mono">RECENT PIPELINE &amp; EXECUTION EVENTS</span>
                <span class="mono" style="font-size: 11px; color: var(--l-muted)">Click row for diagnostics →</span>
              </div>
              <div class="lin-table">
                <div v-for="ev in events" :key="ev.id" class="lin-tr">
                  <code class="mono lin-id">{{ ev.id }}</code>
                  <strong>{{ ev.title }}</strong>
                  <span class="mono lin-meta">{{ ev.meta }}</span>
                  <span class="lin-tag mono" :class="ev.stage === 'RETRYABLE' ? 'warn' : 'ok'">{{ ev.stage }}</span>
                  <code class="mono lin-lat">{{ ev.latency }}</code>
                  <code class="mono lin-time">{{ ev.time }}</code>
                </div>
              </div>
            </article>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.lin-root {
  --l-bg: #09090b;
  --l-surface: #111115;
  --l-elev: #18181e;
  --l-border: rgba(255, 255, 255, 0.09);
  --l-text: #fafafa;
  --l-sub: #a1a1aa;
  --l-muted: #71717a;
  --l-cyan: #38bdf8;
  --l-indigo: #818cf8;
  --l-ok: #34d399;
  --l-warn: #f59e0b;
  min-height: 100vh;
  background: var(--l-bg);
  color: var(--l-text);
  font-family: var(--font-sans);
}

.lin-root.light {
  --l-bg: #fafafa;
  --l-surface: #ffffff;
  --l-elev: #f4f4f5;
  --l-border: #e4e4e7;
  --l-text: #09090b;
  --l-sub: #52525b;
  --l-muted: #71717a;
  --l-cyan: #0284c7;
  --l-indigo: #4f46e5;
  --l-ok: #059669;
  --l-warn: #d97706;
}

.dot {
  display: inline-block;
  width: 6px;
  height: 6px;
  border-radius: 50%;
}
.dot.ok { background: var(--l-ok); box-shadow: 0 0 8px var(--l-ok); }
.dot.info { background: var(--l-cyan); box-shadow: 0 0 8px var(--l-cyan); }

/* LOGIN */
.lin-login {
  min-height: 100vh;
  position: relative;
  overflow: hidden;
  display: grid;
  place-items: center;
  padding: 88px 20px 40px;
}

.lin-aurora {
  position: absolute;
  top: -180px;
  left: 50%;
  transform: translateX(-50%);
  width: 820px;
  height: 460px;
  background: radial-gradient(ellipse at 35% 45%, rgba(56, 189, 248, 0.25), transparent 60%),
    radial-gradient(ellipse at 65% 40%, rgba(129, 140, 248, 0.28), transparent 60%);
  filter: blur(42px);
  pointer-events: none;
}

.lin-dots {
  position: absolute;
  inset: 0;
  background-image: radial-gradient(var(--l-border) 1px, transparent 1px);
  background-size: 24px 24px;
  mask-image: radial-gradient(circle at 50% 35%, #000 15%, transparent 72%);
  pointer-events: none;
}

.lin-login-stack {
  position: relative;
  z-index: 2;
  width: min(430px, 100%);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.lin-probe-strip {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 14px;
  border-radius: 10px;
  border: 1px solid var(--l-border);
  background: var(--l-surface);
  font-family: var(--font-mono);
  font-size: 10.5px;
  color: var(--l-sub);
}

.lin-probe-strip span {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.lin-card {
  padding: 28px;
  border-radius: 14px;
  border: 1px solid var(--l-border);
  background: color-mix(in srgb, var(--l-surface) 90%, transparent);
  backdrop-filter: blur(18px);
  box-shadow: 0 24px 70px rgba(0, 0, 0, 0.35), inset 0 1px 0 rgba(255, 255, 255, 0.08);
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.lin-card-head {
  display: flex;
  align-items: center;
  gap: 13px;
}

.lin-mark {
  width: 40px;
  height: 40px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  background: linear-gradient(135deg, var(--l-cyan), var(--l-indigo));
  color: #ffffff;
  flex-shrink: 0;
}

.lin-mark.sm { width: 26px; height: 26px; border-radius: 7px; }

.lin-card-head h1 { font-size: 20px; font-weight: 700; letter-spacing: -0.02em; }
.lin-card-head p { font-size: 12.5px; color: var(--l-sub); margin-top: 2px; }

.lin-fields { display: flex; flex-direction: column; gap: 14px; }
.lin-field { display: flex; flex-direction: column; gap: 6px; }
.lin-field span {
  font-family: var(--font-mono);
  font-size: 10.5px;
  font-weight: 700;
  letter-spacing: 0.08em;
  color: var(--l-muted);
}

.lin-input {
  width: 100%;
  height: 41px;
  padding: 0 12px;
  border-radius: 8px;
  border: 1px solid var(--l-border);
  background: var(--l-bg);
  color: var(--l-text);
  font-size: 13.5px;
}

.lin-input:focus {
  outline: none;
  border-color: var(--l-cyan);
  box-shadow: 0 0 0 3px rgba(56, 189, 248, 0.16);
}

.lin-pass-wrap { position: relative; }
.lin-pass-wrap .lin-input { padding-right: 38px; }
.lin-eye {
  position: absolute; right: 6px; top: 50%; transform: translateY(-50%);
  width: 28px; height: 28px; border: 0; background: transparent; color: var(--l-muted);
  display: grid; place-items: center;
}

.lin-submit {
  height: 42px;
  border: 0;
  border-radius: 8px;
  background: linear-gradient(135deg, var(--l-cyan), var(--l-indigo));
  color: #ffffff;
  font-size: 13.5px;
  font-weight: 650;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
}

.lin-card-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 11px;
  color: var(--l-muted);
  padding-top: 10px;
  border-top: 1px solid var(--l-border);
}
.lin-card-foot span { display: inline-flex; align-items: center; gap: 5px; }
.lin-card-foot kbd {
  padding: 2px 6px;
  border-radius: 4px;
  border: 1px solid var(--l-border);
  background: var(--l-elev);
}

/* CONSOLE */
.lin-console {
  min-height: 100vh;
  display: flex;
  padding-top: 56px;
}

.lin-sidebar {
  width: 222px;
  flex-shrink: 0;
  border-right: 1px solid var(--l-border);
  background: var(--l-surface);
  padding: 16px 10px;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.lin-side-top {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 0 8px;
}
.lin-side-top strong { font-size: 14px; flex: 1; }
.lin-ver {
  font-size: 10px;
  padding: 1px 6px;
  border-radius: 4px;
  border: 1px solid var(--l-border);
  color: var(--l-muted);
}

.lin-nav { display: flex; flex-direction: column; gap: 2px; flex: 1; }
.lin-nav-group {
  font-family: var(--font-mono);
  font-size: 10px;
  color: var(--l-muted);
  letter-spacing: 0.1em;
  padding: 4px 10px;
}

.lin-nav-item {
  position: relative;
  display: flex;
  align-items: center;
  gap: 9px;
  height: 34px;
  padding: 0 10px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--l-sub);
  font-size: 12.5px;
  font-weight: 550;
  text-align: left;
}
.lin-nav-item span { flex: 1; }
.lin-nav-item code {
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--l-cyan);
}
.lin-nav-item.active {
  background: var(--l-elev);
  color: var(--l-text);
}
.lin-nav-item.active::before {
  content: '';
  position: absolute;
  left: 0;
  top: 7px;
  bottom: 7px;
  width: 2.5px;
  border-radius: 2px;
  background: linear-gradient(180deg, var(--l-cyan), var(--l-indigo));
}

.lin-side-status {
  padding: 10px;
  border-radius: 8px;
  border: 1px solid var(--l-border);
  background: var(--l-bg);
  font-size: 11px;
  color: var(--l-sub);
  display: flex;
  justify-content: space-between;
}
.lin-side-status span { display: inline-flex; align-items: center; gap: 6px; }

.lin-main { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.lin-topbar {
  height: 52px;
  padding: 0 22px;
  border-bottom: 1px solid var(--l-border);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.lin-crumb { display: flex; align-items: center; gap: 6px; font-size: 13px; color: var(--l-muted); }
.lin-crumb strong { color: var(--l-text); font-weight: 600; }

.lin-top-actions { display: flex; align-items: center; gap: 8px; }
.lin-cmd {
  display: flex; align-items: center; gap: 8px; height: 32px; padding: 0 10px;
  border-radius: 7px; border: 1px solid var(--l-border); background: var(--l-surface);
  color: var(--l-muted); font-size: 12px;
}
.lin-cmd kbd {
  font-family: var(--font-mono); font-size: 10px; padding: 1px 5px;
  border-radius: 4px; background: var(--l-elev); border: 1px solid var(--l-border);
}
.lin-mini-btn {
  width: 32px; height: 32px; border-radius: 7px; border: 1px solid var(--l-border);
  display: grid; place-items: center; color: var(--l-sub);
}

.lin-bento-wrap {
  padding: 20px 22px 40px;
  max-width: 1320px;
  width: 100%;
  margin: 0 auto;
}

.lin-bento {
  display: grid;
  grid-template-columns: repeat(12, minmax(0, 1fr));
  gap: 14px;
}

.span-8 { grid-column: span 8; }
.span-4 { grid-column: span 4; }
.span-12 { grid-column: span 12; }

.lin-box {
  background: var(--l-surface);
  border: 1px solid var(--l-border);
  border-radius: 12px;
  padding: 18px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.lin-box-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
}

.lin-micro { font-size: 10.5px; letter-spacing: 0.08em; color: var(--l-muted); }
.lin-box h2 { font-size: 24px; font-weight: 700; letter-spacing: -0.02em; margin-top: 3px; }

.lin-chip-blue {
  display: inline-flex; align-items: center; gap: 5px;
  padding: 3px 9px; border-radius: 999px; font-size: 11px;
  color: var(--l-cyan); background: rgba(56, 189, 248, 0.12); border: 1px solid rgba(56, 189, 248, 0.28);
}

.lin-spark { width: 100%; height: 92px; }

.lin-stat-strip {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 10px;
  padding-top: 12px;
  border-top: 1px solid var(--l-border);
}
.lin-stat-strip span { display: block; font-size: 10px; color: var(--l-muted); }
.lin-stat-strip strong { display: block; font-size: 15px; margin-top: 2px; }

.lin-probes { display: flex; flex-direction: column; gap: 8px; }
.lin-probe-row {
  display: flex; align-items: center; justify-content: space-between;
  padding: 8px 10px; border-radius: 7px; background: var(--l-bg); border: 1px solid var(--l-border);
  font-size: 12.5px;
}
.lin-probe-row span { display: inline-flex; align-items: center; gap: 8px; }
.lin-probe-row code { font-size: 11.5px; color: var(--l-cyan); }

.lin-storage-bar { margin-top: auto; display: flex; flex-direction: column; gap: 6px; }
.lin-bar-head { display: flex; justify-content: space-between; font-size: 11px; color: var(--l-sub); }
.lin-track { height: 6px; border-radius: 999px; background: var(--l-elev); overflow: hidden; }
.lin-fill { height: 100%; background: linear-gradient(90deg, var(--l-cyan), var(--l-indigo)); border-radius: 999px; }

.lin-table { display: flex; flex-direction: column; }
.lin-tr {
  display: grid;
  grid-template-columns: 90px minmax(0, 1.3fr) minmax(0, 1fr) 110px 80px 95px;
  align-items: center;
  gap: 12px;
  padding: 11px 6px;
  border-top: 1px solid var(--l-border);
  font-size: 12.5px;
}
.lin-id { color: var(--l-muted); font-size: 11.5px; }
.lin-meta { color: var(--l-sub); font-size: 11.5px; }
.lin-lat { color: var(--l-cyan); font-size: 11.5px; text-align: right; }
.lin-time { color: var(--l-muted); font-size: 11.5px; text-align: right; }
.lin-tag {
  width: fit-content; font-size: 10.5px; font-weight: 700;
  padding: 2px 7px; border-radius: 5px;
}
.lin-tag.ok { background: rgba(52, 211, 153, 0.13); color: var(--l-ok); }
.lin-tag.warn { background: rgba(245, 158, 11, 0.15); color: var(--l-warn); }

@media (max-width: 980px) {
  .lin-sidebar { display: none; }
  .span-8, .span-4 { grid-column: span 12; }
  .lin-stat-strip { grid-template-columns: repeat(2, 1fr); }
  .lin-tr { grid-template-columns: 1fr auto; }
  .lin-id, .lin-meta, .lin-lat, .lin-time { display: none; }
}
</style>

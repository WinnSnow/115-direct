<script setup lang="ts">
import {
  Activity,
  ArrowDownToLine,
  Bell,
  Cloud,
  Eye,
  EyeOff,
  Film,
  FolderTree,
  HardDrive,
  LayoutDashboard,
  Lock,
  MessageSquare,
  Play,
  RefreshCw,
  Search,
  Settings,
  SlidersHorizontal,
  Sparkles,
  WandSparkles,
} from 'lucide-vue-next'
import { ref } from 'vue'

const props = defineProps<{
  view: 'login' | 'console'
  mode: 'dark' | 'light'
}>()

const showPass = ref(false)
const demoUser = ref('admin')
const demoPass = ref('••••••••••••')
const remember = ref(true)
const activeNav = ref('dashboard')

const features = [
  { icon: Cloud, tone: 'blue', title: '115 秒传与转存', desc: '分享投递与 32MiB 分片续传' },
  { icon: WandSparkles, tone: 'violet', title: 'TMDB 精细刮削', desc: '二级分类与洗版策略预览' },
  { icon: Play, tone: 'cyan', title: 'Jellyfin 302 直链', desc: '原画零转码与单文件诊断' },
  { icon: MessageSquare, tone: 'emerald', title: '企微远程遥控', desc: '手机发链接直接追更入库' },
]

const shelf = [
  { title: '沙丘 2', sub: '2024 · 电影', tag: '4K DV', grad: 'linear-gradient(155deg,#2563eb,#06b6d4)' },
  { title: '沧元图', sub: '2023 · 国漫 S01', tag: '60FPS', grad: 'linear-gradient(155deg,#7c3aed,#2563eb)' },
  { title: '三体', sub: '2023 · 电视剧', tag: 'HDR10', grad: 'linear-gradient(155deg,#0891b2,#10b981)' },
  { title: '奥本海默', sub: '2023 · 电影', tag: 'REMUX', grad: 'linear-gradient(155deg,#d97706,#ea580c)' },
]
</script>

<template>
  <div class="fr-root" :class="props.mode">
    <div class="fr-mesh"></div>

    <!-- LOGIN PREVIEW -->
    <div v-if="props.view === 'login'" class="fr-login">
      <div class="fr-glass-window">
        <div class="fr-window-bar">
          <span class="win-dots"><i /><i /><i /></span>
          <span class="win-title">115 Direct · Private Media NAS</span>
          <span class="win-pill"><Sparkles :size="11" /> v2.0</span>
        </div>

        <div class="fr-window-body">
          <!-- Left Welcome & Feature Tiles -->
          <div class="fr-welcome-pane">
            <div class="fr-logo-row">
              <span class="fr-app-icon"><Cloud :size="22" /></span>
              <div>
                <strong>115 Direct</strong>
                <span>轻盈高效的私人影音直链桌面</span>
              </div>
            </div>

            <div class="fr-feature-grid">
              <div v-for="f in features" :key="f.title" class="fr-feature-tile">
                <span class="fr-tile-icon" :class="f.tone"><component :is="f.icon" :size="17" /></span>
                <div>
                  <strong>{{ f.title }}</strong>
                  <small>{{ f.desc }}</small>
                </div>
              </div>
            </div>

            <div class="fr-welcome-foot">
              <span>当前节点：<strong>direct-smoke</strong></span>
              <span>网关 302 正常</span>
            </div>
          </div>

          <!-- Right Clean Rounded Login Form -->
          <form class="fr-form-pane" @submit.prevent>
            <div>
              <h2>登录控制台</h2>
              <p>使用管理员或操作员账号继续</p>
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
              <span>记住当前用户名</span>
            </label>

            <button type="submit" class="fr-submit">
              <Lock :size="15" /> 立即登录
            </button>
          </form>
        </div>
      </div>
    </div>

    <!-- CONSOLE PREVIEW -->
    <div v-else class="fr-console">
      <!-- Floating Detached macOS/fnOS Sidebar -->
      <aside class="fr-sidebar">
        <div class="fr-side-head">
          <span class="fr-app-icon sm"><Cloud :size="16" /></span>
          <div>
            <strong>115 Direct</strong>
            <span>Media NAS</span>
          </div>
        </div>

        <nav class="fr-nav">
          <button
            v-for="item in [
              { id: 'dashboard', label: '工作台总览', icon: LayoutDashboard },
              { id: 'ingest', label: '转存与同步', icon: ArrowDownToLine, badge: '2' },
              { id: 'organize', label: '媒体整理', icon: WandSparkles },
              { id: 'files', label: '目录与诊断', icon: FolderTree },
              { id: 'obs', label: '观测与记录', icon: Activity },
              { id: 'policy', label: '整理策略', icon: SlidersHorizontal },
              { id: 'settings', label: '系统设置', icon: Settings },
            ]"
            :key="item.id"
            type="button"
            class="fr-nav-item"
            :class="{ active: activeNav === item.id }"
            @click="activeNav = item.id"
          >
            <component :is="item.icon" :size="16" />
            <span>{{ item.label }}</span>
            <em v-if="item.badge">{{ item.badge }}</em>
          </button>
        </nav>

        <div class="fr-storage-card">
          <div class="fr-storage-top">
            <strong>115 云盘空间</strong>
            <span>37%</span>
          </div>
          <div class="fr-track"><div class="fr-fill" style="width: 37%"></div></div>
          <small>已用 42.8 TB · 剩余 72.2 TB</small>
        </div>
      </aside>

      <div class="fr-main">
        <header class="fr-topbar">
          <div class="fr-search"><Search :size="15" /><span>搜索媒体、目录或粘贴 115 分享链接…</span><kbd>⌘K</kbd></div>
          <div class="fr-top-right">
            <span class="fr-capsule ok"><i /> 115 在线</span>
            <span class="fr-capsule"><RefreshCw :size="12" /> 同步空闲</span>
            <span class="fr-circle-btn"><Bell :size="15" /></span>
            <span class="fr-user-chip"><em>AD</em> admin</span>
          </div>
        </header>

        <div class="fr-body">
          <!-- Colorful Frosted KPI Row -->
          <div class="fr-kpi-grid">
            <article class="fr-glass-card kpi">
              <span class="fr-tile-icon blue"><Film :size="18" /></span>
              <div>
                <small>媒体库总数</small>
                <strong class="num">1,247</strong>
              </div>
            </article>
            <article class="fr-glass-card kpi">
              <span class="fr-tile-icon emerald"><ArrowDownToLine :size="18" /></span>
              <div>
                <small>已完成转存</small>
                <strong class="num">50</strong>
              </div>
            </article>
            <article class="fr-glass-card kpi">
              <span class="fr-tile-icon cyan"><Play :size="18" /></span>
              <div>
                <small>302 直链延迟</small>
                <strong class="num">184 ms</strong>
              </div>
            </article>
            <article class="fr-glass-card kpi">
              <span class="fr-tile-icon violet"><HardDrive :size="18" /></span>
              <div>
                <small>可用云盘空间</small>
                <strong class="num">72.2 TB</strong>
              </div>
            </article>
          </div>

          <!-- Quick Paste Banner -->
          <div class="fr-glass-card fr-paste-bar">
            <input placeholder="粘贴 115 分享链接，自动转存、TMDB 识别并刷新 Jellyfin 媒体库…" />
            <button type="button" class="fr-pill-cta"><ArrowDownToLine :size="14" /> 一键转存</button>
          </div>

          <!-- Media Poster Shelf -->
          <div class="fr-glass-card">
            <div class="fr-sec-head">
              <div>
                <h3>最近入库媒体墙</h3>
                <p>现代 NAS 影音桌面视觉，点击卡片即可纠错或发起 302 播放诊断</p>
              </div>
              <button type="button" class="fr-soft-btn">进入媒体整理 →</button>
            </div>

            <div class="fr-shelf">
              <div v-for="m in shelf" :key="m.title" class="fr-poster">
                <div class="fr-poster-art" :style="{ background: m.grad }">
                  <span class="fr-poster-tag">{{ m.tag }}</span>
                  <span class="fr-poster-play"><Play :size="16" /></span>
                </div>
                <div class="fr-poster-meta">
                  <strong>{{ m.title }}</strong>
                  <small>{{ m.sub }}</small>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.fr-root {
  --f-text: #0f172a;
  --f-sub: #475569;
  --f-muted: #64748b;
  --f-glass: rgba(255, 255, 255, 0.72);
  --f-glass-strong: rgba(255, 255, 255, 0.86);
  --f-border: rgba(255, 255, 255, 0.72);
  --f-stroke: rgba(15, 23, 42, 0.08);
  --f-accent: #2563eb;
  --f-accent2: #06b6d4;
  --f-shadow: 0 20px 50px rgba(37, 99, 235, 0.11);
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
  --f-glass-strong: rgba(15, 23, 42, 0.8);
  --f-border: rgba(255, 255, 255, 0.12);
  --f-stroke: rgba(255, 255, 255, 0.1);
  --f-accent: #3b82f6;
  --f-accent2: #22d3ee;
  --f-shadow: 0 24px 64px rgba(0, 0, 0, 0.44);
}

.fr-mesh {
  position: fixed;
  inset: 0;
  z-index: 0;
  background:
    radial-gradient(circle at 12% 18%, rgba(59, 130, 246, 0.25), transparent 45%),
    radial-gradient(circle at 86% 15%, rgba(6, 182, 212, 0.24), transparent 44%),
    radial-gradient(circle at 75% 86%, rgba(139, 92, 246, 0.2), transparent 48%),
    radial-gradient(circle at 20% 85%, rgba(16, 185, 129, 0.18), transparent 45%),
    #eef4ff;
}

.fr-root.dark .fr-mesh {
  background:
    radial-gradient(circle at 14% 18%, rgba(37, 99, 235, 0.34), transparent 45%),
    radial-gradient(circle at 84% 18%, rgba(6, 182, 212, 0.26), transparent 42%),
    radial-gradient(circle at 72% 84%, rgba(124, 58, 237, 0.26), transparent 48%),
    #080f1e;
}

/* LOGIN */
.fr-login {
  position: relative;
  z-index: 1;
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: 82px 20px 36px;
}

.fr-glass-window {
  width: min(920px, 100%);
  border-radius: 24px;
  border: 1px solid var(--f-border);
  background: var(--f-glass);
  backdrop-filter: blur(26px);
  box-shadow: var(--f-shadow);
  overflow: hidden;
}

.fr-window-bar {
  height: 44px;
  padding: 0 18px;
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
.win-title { font-size: 12px; font-weight: 600; color: var(--f-sub); }
.win-pill {
  display: inline-flex; align-items: center; gap: 4px; font-size: 11px; font-weight: 700;
  padding: 2px 8px; border-radius: 999px; background: rgba(37, 99, 235, 0.14); color: var(--f-accent);
}

.fr-window-body {
  display: grid;
  grid-template-columns: 1.15fr 1fr;
}

.fr-welcome-pane {
  padding: 32px;
  border-right: 1px solid var(--f-stroke);
  display: flex;
  flex-direction: column;
  gap: 22px;
}

.fr-logo-row { display: flex; align-items: center; gap: 13px; }
.fr-app-icon {
  width: 46px; height: 46px; border-radius: 14px; display: grid; place-items: center;
  background: linear-gradient(135deg, var(--f-accent), var(--f-accent2));
  color: #ffffff; box-shadow: 0 10px 24px rgba(37, 99, 235, 0.28);
}
.fr-app-icon.sm { width: 34px; height: 34px; border-radius: 10px; }
.fr-logo-row strong { display: block; font-size: 19px; font-weight: 750; }
.fr-logo-row span { font-size: 12.5px; color: var(--f-sub); }

.fr-feature-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 10px;
}

.fr-feature-tile {
  padding: 13px;
  border-radius: 16px;
  border: 1px solid var(--f-stroke);
  background: var(--f-glass-strong);
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.fr-feature-tile strong { display: block; font-size: 13px; }
.fr-feature-tile small { display: block; font-size: 11.5px; color: var(--f-muted); margin-top: 2px; }

.fr-tile-icon {
  width: 36px; height: 36px; border-radius: 11px; display: grid; place-items: center; flex-shrink: 0;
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
  font-size: 12px;
  color: var(--f-muted);
}

.fr-form-pane {
  padding: 36px 32px;
  background: var(--f-glass-strong);
  display: flex;
  flex-direction: column;
  gap: 16px;
  justify-content: center;
}

.fr-form-pane h2 { font-size: 22px; font-weight: 700; }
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

/* CONSOLE */
.fr-console {
  position: relative;
  z-index: 1;
  min-height: 100vh;
  display: flex;
  gap: 16px;
  padding: 72px 18px 24px;
  max-width: 1440px;
  margin: 0 auto;
}

.fr-sidebar {
  width: 244px;
  flex-shrink: 0;
  border-radius: 20px;
  border: 1px solid var(--f-border);
  background: var(--f-glass);
  backdrop-filter: blur(22px);
  box-shadow: var(--f-shadow);
  padding: 16px 12px;
  display: flex;
  flex-direction: column;
  gap: 16px;
  align-self: flex-start;
  min-height: calc(100vh - 96px);
}

.fr-side-head { display: flex; align-items: center; gap: 10px; padding: 4px 6px; }
.fr-side-head strong { display: block; font-size: 15px; }
.fr-side-head span { font-size: 11px; color: var(--f-muted); }

.fr-nav { display: flex; flex-direction: column; gap: 4px; flex: 1; }
.fr-nav-item {
  display: flex; align-items: center; gap: 10px; height: 40px; padding: 0 12px;
  border: 0; border-radius: 12px; background: transparent; color: var(--f-sub);
  font-size: 13px; font-weight: 600; text-align: left;
}
.fr-nav-item span { flex: 1; }
.fr-nav-item em {
  font-style: normal; font-size: 11px; padding: 1px 7px; border-radius: 999px;
  background: rgba(37, 99, 235, 0.14); color: var(--f-accent);
}
.fr-nav-item.active {
  background: linear-gradient(135deg, var(--f-accent), var(--f-accent2));
  color: #ffffff;
  box-shadow: 0 8px 20px rgba(37, 99, 235, 0.25);
}
.fr-nav-item.active em { background: rgba(255, 255, 255, 0.24); color: #ffffff; }

.fr-storage-card {
  padding: 13px;
  border-radius: 14px;
  border: 1px solid var(--f-stroke);
  background: var(--f-glass-strong);
  display: flex;
  flex-direction: column;
  gap: 7px;
}
.fr-storage-top { display: flex; justify-content: space-between; font-size: 12.5px; }
.fr-storage-card small { font-size: 11px; color: var(--f-muted); }
.fr-track { height: 7px; border-radius: 999px; background: var(--f-stroke); overflow: hidden; }
.fr-fill { height: 100%; border-radius: 999px; background: linear-gradient(90deg, var(--f-accent), var(--f-accent2)); }

.fr-main { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 16px; }
.fr-topbar {
  height: 58px;
  padding: 0 16px;
  border-radius: 18px;
  border: 1px solid var(--f-border);
  background: var(--f-glass);
  backdrop-filter: blur(22px);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.fr-search {
  display: flex; align-items: center; gap: 9px; height: 36px; width: min(360px, 100%);
  padding: 0 12px; border-radius: 11px; background: var(--f-glass-strong); border: 1px solid var(--f-stroke);
  color: var(--f-muted); font-size: 12.5px;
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
  width: 34px; height: 34px; border-radius: 50%; background: var(--f-glass-strong);
  border: 1px solid var(--f-stroke); display: grid; place-items: center; color: var(--f-sub);
}
.fr-user-chip {
  display: inline-flex; align-items: center; gap: 7px; padding: 3px 11px 3px 4px;
  border-radius: 999px; background: var(--f-glass-strong); border: 1px solid var(--f-stroke);
  font-size: 12.5px; font-weight: 600;
}
.fr-user-chip em {
  font-style: normal; width: 26px; height: 26px; border-radius: 50%; display: grid; place-items: center;
  background: linear-gradient(135deg, var(--f-accent), var(--f-accent2)); color: #fff; font-size: 10.5px; font-weight: 800;
}

.fr-body { display: flex; flex-direction: column; gap: 16px; }
.fr-kpi-grid { display: grid; grid-template-columns: repeat(4, 1fr); gap: 14px; }

.fr-glass-card {
  border-radius: 20px;
  border: 1px solid var(--f-border);
  background: var(--f-glass);
  backdrop-filter: blur(22px);
  box-shadow: var(--f-shadow);
  padding: 18px 20px;
}

.fr-glass-card.kpi {
  display: flex;
  align-items: center;
  gap: 14px;
}
.fr-glass-card.kpi small { display: block; font-size: 12px; color: var(--f-muted); }
.fr-glass-card.kpi strong { display: block; font-size: 24px; font-weight: 750; margin-top: 2px; }

.fr-paste-bar {
  display: flex;
  gap: 10px;
  padding: 12px;
}
.fr-paste-bar input {
  flex: 1; height: 42px; padding: 0 14px; border-radius: 13px;
  border: 1px solid var(--f-stroke); background: var(--f-glass-strong); color: var(--f-text); font-size: 13.5px;
}
.fr-pill-cta {
  height: 42px; padding: 0 18px; border: 0; border-radius: 13px;
  background: linear-gradient(135deg, var(--f-accent), var(--f-accent2));
  color: #fff; font-size: 13px; font-weight: 700; display: inline-flex; align-items: center; gap: 6px; white-space: nowrap;
}

.fr-sec-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 16px; }
.fr-sec-head h3 { font-size: 16px; font-weight: 700; }
.fr-sec-head p { font-size: 12.5px; color: var(--f-muted); margin-top: 2px; }
.fr-soft-btn {
  padding: 7px 14px; border-radius: 10px; border: 1px solid var(--f-stroke);
  background: var(--f-glass-strong); color: var(--f-accent); font-size: 12.5px; font-weight: 600;
}

.fr-shelf { display: grid; grid-template-columns: repeat(4, 1fr); gap: 14px; }
.fr-poster {
  border-radius: 16px; overflow: hidden; border: 1px solid var(--f-stroke); background: var(--f-glass-strong);
}
.fr-poster-art {
  height: 128px; padding: 12px; display: flex; flex-direction: column; justify-content: space-between;
  align-items: flex-start; position: relative;
}
.fr-poster-tag {
  font-family: var(--font-mono); font-size: 10.5px; font-weight: 700; color: #fff;
  padding: 3px 8px; border-radius: 999px; background: rgba(0, 0, 0, 0.34); backdrop-filter: blur(8px);
}
.fr-poster-play {
  align-self: flex-end; width: 34px; height: 34px; border-radius: 50%;
  background: rgba(255, 255, 255, 0.25); backdrop-filter: blur(8px); color: #fff;
  display: grid; place-items: center;
}
.fr-poster-meta { padding: 12px 14px; }
.fr-poster-meta strong { display: block; font-size: 14px; }
.fr-poster-meta small { font-size: 11.5px; color: var(--f-muted); }

@media (max-width: 980px) {
  .fr-window-body { grid-template-columns: 1fr; }
  .fr-welcome-pane { border-right: 0; border-bottom: 1px solid var(--f-stroke); }
  .fr-sidebar { display: none; }
  .fr-kpi-grid, .fr-shelf { grid-template-columns: repeat(2, 1fr); }
}
</style>

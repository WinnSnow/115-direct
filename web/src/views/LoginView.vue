<script setup lang="ts">
import {
  Cloud,
  Eye,
  EyeOff,
  LoaderCircle,
  Lock,
  MessageSquare,
  Moon,
  Play,
  ShieldCheck,
  Sparkles,
  Sun,
  WandSparkles,
} from 'lucide-vue-next'
import { reactive, ref } from 'vue'
import { appStore, pushToast, signIn, toggleTheme } from '../stores/app'

const REMEMBER_KEY = 'direct-frost-remember-user'
const savedUser = window.localStorage.getItem(REMEMBER_KEY)

const form = reactive({
  username: savedUser || 'admin',
  password: '',
  remember: Boolean(savedUser ?? true),
})
const showPass = ref(false)
const busy = ref(false)
const errMsg = ref('')

const features = [
  { icon: Cloud, tone: 'blue', title: '115 秒传与转存', desc: '分享链接投递、自动追更与 32MiB 分片断点续传' },
  { icon: WandSparkles, tone: 'violet', title: 'TMDB 精细刮削', desc: '二级分类策略、多版本洗版与步骤级失败诊断' },
  { icon: Play, tone: 'cyan', title: 'Jellyfin 302 直链', desc: '4K DV / Atmos 原画零转码与单文件链路测速' },
  { icon: MessageSquare, tone: 'emerald', title: '企微远程遥控', desc: '手机发链接自动入库、候选确认与菜单同步' },
]

async function handleSubmit() {
  if (!form.username.trim() || !form.password) {
    errMsg.value = '请输入用户名和密码'
    return
  }
  busy.value = true
  errMsg.value = ''
  try {
    const uname = form.username.trim()
    await signIn(uname, form.password)
    if (form.remember) window.localStorage.setItem(REMEMBER_KEY, uname)
    else window.localStorage.removeItem(REMEMBER_KEY)
    form.password = ''
    pushToast('欢迎回来，登录成功', 'ok')
  } catch (err) {
    errMsg.value = err instanceof Error ? err.message : String(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="frost-login">
    <div class="frost-window">
      <div class="frost-win-bar">
        <span class="win-dots"><i /><i /><i /></span>
        <span class="win-title">115 Direct · Private Media NAS Cockpit</span>
        <button type="button" class="win-theme-btn" @click="toggleTheme">
          <Sun v-if="appStore.theme === 'dark'" :size="13" />
          <Moon v-else :size="13" />
          <span>{{ appStore.theme === 'dark' ? '浅色' : '深色' }}</span>
        </button>
      </div>

      <div class="frost-win-body">
        <!-- Left Welcome & Capability Overview -->
        <section class="frost-welcome">
          <div class="frost-brand-row">
            <span class="frost-app-icon"><Cloud :size="24" /></span>
            <div>
              <strong>115 Direct</strong>
              <span>私家云端影院 · 零转码直链与自动化整理中枢</span>
            </div>
          </div>

          <div class="frost-highlights">
            <div class="hl-item">
              <span>直链播放模式</span>
              <strong>302 零转码</strong>
            </div>
            <div class="hl-item">
              <span>凭据存储安全</span>
              <strong>AES-GCM</strong>
            </div>
            <div class="hl-item">
              <span>权限隔离体系</span>
              <strong>RBAC 三级</strong>
            </div>
          </div>

          <div class="frost-feature-grid">
            <div v-for="f in features" :key="f.title" class="frost-feature-tile">
              <span class="tile-icon" :class="f.tone">
                <component :is="f.icon" :size="18" />
              </span>
              <div>
                <strong>{{ f.title }}</strong>
                <small>{{ f.desc }}</small>
              </div>
            </div>
          </div>

          <div class="frost-welcome-foot">
            <span class="foot-pill"><ShieldCheck :size="13" /> HttpOnly Session + CSRF 保护</span>
            <span class="foot-pill"><Sparkles :size="13" /> NAS Frost v3</span>
          </div>
        </section>

        <!-- Right Frosted Login Form -->
        <form class="frost-form" @submit.prevent="handleSubmit">
          <div>
            <span class="page-kicker">CONSOLE SIGN IN</span>
            <h1>欢迎回到管理台</h1>
            <p class="form-sub">使用管理员、操作员或只读账号登录控制台</p>
          </div>

          <label class="field">
            <span class="field-label">用户名</span>
            <input
              v-model="form.username"
              class="input frost-input"
              autocomplete="username"
              placeholder="admin"
              required
            />
          </label>

          <label class="field">
            <span class="field-label">密码</span>
            <div class="pass-wrap">
              <input
                v-model="form.password"
                class="input frost-input"
                :type="showPass ? 'text' : 'password'"
                autocomplete="current-password"
                placeholder="请输入登录密码"
                autofocus
                required
              />
              <button
                type="button"
                class="pass-eye"
                :aria-label="showPass ? '隐藏密码' : '显示密码'"
                @click="showPass = !showPass"
              >
                <EyeOff v-if="showPass" :size="15" />
                <Eye v-else :size="15" />
              </button>
            </div>
          </label>

          <label class="remember-row">
            <input v-model="form.remember" type="checkbox" />
            <span>记住当前用户名</span>
          </label>

          <div v-if="errMsg" class="callout danger" role="alert">{{ errMsg }}</div>

          <button type="submit" class="btn btn-primary frost-submit" :disabled="busy">
            <LoaderCircle v-if="busy" :size="16" class="spin" />
            <Lock v-else :size="15" />
            {{ busy ? '正在验证凭据…' : '立即登录控制台' }}
          </button>
        </form>
      </div>
    </div>
  </div>
</template>

<style scoped>
.frost-login {
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: 28px 24px;
}

.frost-window {
  width: min(1140px, 100%);
  border-radius: 26px;
  border: 1px solid var(--border-glass);
  background: var(--bg-surface);
  backdrop-filter: var(--glass-blur);
  box-shadow: var(--shadow-lg);
  overflow: hidden;
}

.frost-win-bar {
  height: 46px;
  padding: 0 20px;
  border-bottom: 1px solid var(--border-subtle);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.win-dots {
  display: flex;
  gap: 7px;
}

.win-dots i {
  width: 10px;
  height: 10px;
  border-radius: 50%;
  display: block;
}

.win-dots i:nth-child(1) { background: #fb7185; }
.win-dots i:nth-child(2) { background: #fbbf24; }
.win-dots i:nth-child(3) { background: #34d399; }

.win-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-secondary);
}

.win-theme-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 10px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 11.5px;
  font-weight: 600;
}

.win-theme-btn:hover {
  border-color: var(--accent);
  color: var(--accent);
}

.frost-win-body {
  display: grid;
  grid-template-columns: 1.3fr 1fr;
}

.frost-welcome {
  padding: 38px 36px;
  border-right: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 22px;
}

.frost-brand-row {
  display: flex;
  align-items: center;
  gap: 14px;
}

.frost-app-icon {
  width: 50px;
  height: 50px;
  border-radius: 15px;
  display: grid;
  place-items: center;
  background: var(--accent-grad);
  color: #ffffff;
  box-shadow: 0 12px 26px rgba(37, 99, 235, 0.28);
  flex-shrink: 0;
}

.frost-brand-row strong {
  display: block;
  font-size: 22px;
  font-weight: 750;
  letter-spacing: -0.02em;
}

.frost-brand-row span {
  font-size: 13px;
  color: var(--text-secondary);
}

.frost-highlights {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 10px;
}

.hl-item {
  padding: 12px 14px;
  border-radius: 14px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.hl-item span {
  display: block;
  font-size: 11.5px;
  color: var(--text-muted);
}

.hl-item strong {
  display: block;
  font-size: 16px;
  font-weight: 750;
  margin-top: 3px;
  color: var(--text-primary);
}

.frost-feature-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 12px;
}

.frost-feature-tile {
  padding: 14px;
  border-radius: 16px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
  display: flex;
  align-items: flex-start;
  gap: 12px;
}

.frost-feature-tile strong {
  display: block;
  font-size: 13.5px;
}

.frost-feature-tile small {
  display: block;
  font-size: 12px;
  color: var(--text-muted);
  margin-top: 2px;
  line-height: 1.45;
}

.tile-icon {
  width: 38px;
  height: 38px;
  border-radius: 11px;
  display: grid;
  place-items: center;
  flex-shrink: 0;
  color: #ffffff;
}

.tile-icon.blue {
  background: linear-gradient(145deg, #60a5fa, #2563eb);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.42), 0 6px 14px -3px rgba(37, 99, 235, 0.45);
}
.tile-icon.violet {
  background: linear-gradient(145deg, #a78bfa, #7c3aed);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.42), 0 6px 14px -3px rgba(124, 58, 237, 0.45);
}
.tile-icon.cyan {
  background: linear-gradient(145deg, #22d3ee, #0891b2);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.42), 0 6px 14px -3px rgba(8, 145, 178, 0.45);
}
.tile-icon.emerald {
  background: linear-gradient(145deg, #34d399, #059669);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.42), 0 6px 14px -3px rgba(5, 150, 105, 0.45);
}

.frost-welcome-foot {
  margin-top: auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.foot-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  color: var(--text-muted);
}

.frost-form {
  padding: 40px 38px;
  background: var(--bg-elevated);
  display: flex;
  flex-direction: column;
  gap: 16px;
  justify-content: center;
}

.frost-form h1 {
  font-size: 24px;
  font-weight: 750;
  margin-top: 4px;
}

.form-sub {
  font-size: 13px;
  color: var(--text-secondary);
  margin-top: 4px;
}

.frost-input {
  min-height: 44px;
  border-radius: 12px;
  font-size: 14px;
}

.pass-wrap {
  position: relative;
}

.pass-wrap .frost-input {
  padding-right: 42px;
}

.pass-eye {
  position: absolute;
  right: 8px;
  top: 50%;
  transform: translateY(-50%);
  width: 30px;
  height: 30px;
  border: 0;
  border-radius: 8px;
  background: transparent;
  color: var(--text-muted);
  display: grid;
  place-items: center;
}

.pass-eye:hover {
  color: var(--text-primary);
}

.remember-row {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 12.5px;
  color: var(--text-secondary);
  cursor: pointer;
}

.frost-submit {
  width: 100%;
  min-height: 46px;
  border-radius: 13px;
  font-size: 14px;
  margin-top: 4px;
}

@media (max-width: 900px) {
  .frost-win-body {
    grid-template-columns: 1fr;
  }

  .frost-welcome {
    border-right: 0;
    border-bottom: 1px solid var(--border-subtle);
    padding: 24px 22px;
  }

  .frost-form {
    padding: 26px 22px;
  }

  .frost-feature-grid,
  .frost-highlights {
    grid-template-columns: 1fr;
  }
}
</style>

<script setup lang="ts">
import { Cloud, LoaderCircle, Lock, Moon, Sun } from 'lucide-vue-next'
import { reactive, ref } from 'vue'
import { appStore, pushToast, signIn, toggleTheme } from '../stores/app'

const form = reactive({ username: 'admin', password: '' })
const busy = ref(false)
const errMsg = ref('')

async function handleSubmit() {
  if (!form.username.trim() || !form.password) {
    errMsg.value = '请输入用户名和密码'
    return
  }
  busy.value = true
  errMsg.value = ''
  try {
    await signIn(form.username.trim(), form.password)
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
  <div class="login-shell">
    <button type="button" class="btn btn-ghost btn-icon login-theme" title="切换主题" @click="toggleTheme">
      <Sun v-if="appStore.theme === 'dark'" :size="18" />
      <Moon v-else :size="18" />
    </button>

    <form class="login-card" @submit.prevent="handleSubmit">
      <div class="login-brand">
        <span class="login-mark"><Cloud :size="22" /></span>
        <div>
          <strong>115 Direct</strong>
          <span>MEDIA OPS CONSOLE</span>
        </div>
      </div>

      <div class="login-heading">
        <h1>管理台登录</h1>
        <p>115 分享转存、TMDB 整理、STRM 同步与 Jellyfin 原片直链网关</p>
      </div>

      <label class="field">
        <span class="field-label">用户名</span>
        <input v-model="form.username" class="input" autocomplete="username" placeholder="admin" required />
      </label>

      <label class="field">
        <span class="field-label">密码</span>
        <input v-model="form.password" class="input" type="password" autocomplete="current-password" autofocus required />
      </label>

      <div v-if="errMsg" class="callout danger" role="alert">{{ errMsg }}</div>

      <button type="submit" class="btn btn-primary login-btn" :disabled="busy">
        <LoaderCircle v-if="busy" :size="16" class="spin" />
        <Lock v-else :size="15" />
        {{ busy ? '正在验证…' : '登录管理台' }}
      </button>
    </form>
  </div>
</template>

<style scoped>
.login-shell {
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: 20px;
  position: relative;
  background:
    radial-gradient(circle at 75% -10%, var(--accent-soft), transparent 45%),
    var(--bg-canvas);
}

.login-theme {
  position: fixed;
  top: 16px;
  right: 16px;
}

.login-card {
  width: min(410px, 100%);
  padding: 30px;
  border-radius: 16px;
  border: 1px solid var(--border-strong);
  background: var(--bg-surface);
  box-shadow: var(--shadow-lg);
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.login-brand {
  display: flex;
  align-items: center;
  gap: 12px;
}

.login-mark {
  width: 40px;
  height: 40px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  background: var(--accent);
  color: var(--text-inverse);
}

.login-brand strong {
  display: block;
  font-size: 17px;
  font-weight: 700;
}

.login-brand span {
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.12em;
  color: var(--accent);
}

.login-heading h1 {
  font-size: 22px;
  font-weight: 650;
}

.login-heading p {
  margin-top: 4px;
  font-size: 13px;
  color: var(--text-secondary);
}

.login-btn {
  width: 100%;
  min-height: 42px;
  margin-top: 4px;
}
</style>

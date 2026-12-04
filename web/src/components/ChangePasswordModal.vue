<script setup lang="ts">
import { Check, KeyRound, X } from 'lucide-vue-next'
import { reactive, ref } from 'vue'
import { authApi } from '../api/endpoints'
import { appStore, pushToast, reportError, signOut } from '../stores/app'

const form = reactive({
  oldPassword: '',
  newPassword: '',
  confirmPassword: '',
})
const busy = ref(false)

function close() {
  if (busy.value) return
  appStore.passwordModalOpen = false
  form.oldPassword = ''
  form.newPassword = ''
  form.confirmPassword = ''
}

async function submit() {
  if (!form.oldPassword || !form.newPassword) {
    reportError('请填写原密码和新密码')
    return
  }
  if (form.newPassword.length < 8) {
    reportError('新密码至少需要 8 个字符')
    return
  }
  if (form.newPassword !== form.confirmPassword) {
    reportError('两次输入的新密码不一致')
    return
  }
  busy.value = true
  try {
    await authApi.changePassword(form.oldPassword, form.newPassword)
    pushToast('密码修改成功，请使用新密码重新登录', 'ok', 4000)
    appStore.passwordModalOpen = false
    form.oldPassword = ''
    form.newPassword = ''
    form.confirmPassword = ''
    await signOut()
  } catch (err) {
    reportError(err, '修改密码失败')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="appStore.passwordModalOpen" class="modal-backdrop" @click.self="close">
    <form class="modal-panel narrow" role="dialog" aria-modal="true" aria-label="修改登录密码" @submit.prevent="submit">
      <div class="modal-header">
        <div>
          <span class="page-kicker">ACCOUNT SECURITY</span>
          <h2 class="card-title">修改登录密码</h2>
        </div>
        <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭" @click="close">
          <X :size="16" />
        </button>
      </div>
      <div class="modal-body">
        <p class="field-help">修改密码后，当前账号的所有既有登录会话都将立即失效，需要使用新密码重新登录。</p>
        <label class="field">
          <span class="field-label">当前密码</span>
          <input v-model="form.oldPassword" class="input" type="password" autocomplete="current-password" required />
        </label>
        <label class="field">
          <span class="field-label">新密码（至少 8 位）</span>
          <input v-model="form.newPassword" class="input" type="password" autocomplete="new-password" minlength="8" required />
        </label>
        <label class="field">
          <span class="field-label">确认新密码</span>
          <input v-model="form.confirmPassword" class="input" type="password" autocomplete="new-password" minlength="8" required />
        </label>
      </div>
      <div class="modal-footer">
        <button type="button" class="btn" :disabled="busy" @click="close">取消</button>
        <button type="submit" class="btn btn-primary" :disabled="busy">
          <KeyRound v-if="!busy" :size="14" />
          <Check v-else :size="14" />
          {{ busy ? '提交中…' : '确认修改' }}
        </button>
      </div>
    </form>
  </div>
</template>

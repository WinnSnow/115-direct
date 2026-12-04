<script setup lang="ts">
import { KeyRound, Plus, RefreshCw, ShieldAlert, Trash2, X } from 'lucide-vue-next'
import { onMounted, reactive, ref } from 'vue'
import { authApi } from '../../api/endpoints'
import type { ManagedUser, UserRole } from '../../api/types'
import StatusBadge from '../../components/StatusBadge.vue'
import { appStore, isAdmin, pushToast, reportError } from '../../stores/app'
import { formatDateTime, roleLabel } from '../../utils/format'

const users = ref<ManagedUser[]>([])
const loading = ref(false)
const busyUser = ref('')

const createForm = reactive({
  username: '',
  password: '',
  role: 'operator' as UserRole,
})
const creating = ref(false)

const resetTarget = ref('')
const resetPassword = ref('')
const resetting = ref(false)

async function load() {
  if (!isAdmin.value) return
  loading.value = true
  try {
    const res = await authApi.listUsers()
    users.value = res.items || []
  } catch (err) {
    reportError(err, '读取用户列表失败')
  } finally {
    loading.value = false
  }
}

async function createUser() {
  if (!createForm.username.trim() || createForm.password.length < 8) {
    pushToast('请填写用户名且密码至少 8 位字符', 'warn')
    return
  }
  creating.value = true
  try {
    await authApi.createUser(createForm.username.trim(), createForm.password, createForm.role)
    createForm.username = ''
    createForm.password = ''
    createForm.role = 'operator'
    pushToast('新账号已创建', 'ok')
    await load()
  } catch (err) {
    reportError(err, '创建用户失败')
  } finally {
    creating.value = false
  }
}

async function changeRole(user: ManagedUser, role: UserRole) {
  busyUser.value = user.username
  try {
    await authApi.updateUser(user.username, { role, enabled: user.enabled })
    user.role = role
    pushToast(`已将 ${user.username} 角色更新为 ${roleLabel(role)}`, 'ok')
  } catch (err) {
    reportError(err, '修改角色失败')
    await load()
  } finally {
    busyUser.value = ''
  }
}

async function toggleEnabled(user: ManagedUser) {
  busyUser.value = user.username
  const next = !user.enabled
  try {
    await authApi.updateUser(user.username, { role: user.role, enabled: next })
    user.enabled = next
    pushToast(`已${next ? '启用' : '停用'}账号 ${user.username}`, 'ok')
  } catch (err) {
    reportError(err, '切换账号状态失败')
    await load()
  } finally {
    busyUser.value = ''
  }
}

function openReset(username: string) {
  resetTarget.value = username
  resetPassword.value = ''
}

async function submitReset() {
  if (!resetTarget.value || resetPassword.value.length < 8) {
    pushToast('新密码至少需要 8 位字符', 'warn')
    return
  }
  resetting.value = true
  try {
    await authApi.updateUser(resetTarget.value, { password: resetPassword.value })
    pushToast(`已重置 ${resetTarget.value} 的登录密码`, 'ok')
    resetTarget.value = ''
    resetPassword.value = ''
  } catch (err) {
    reportError(err, '重置密码失败')
  } finally {
    resetting.value = false
  }
}

async function removeUser(user: ManagedUser) {
  if (!window.confirm(`确定要永久删除账号“${user.username}”吗？`)) return
  busyUser.value = user.username
  try {
    await authApi.deleteUser(user.username)
    pushToast(`已删除账号 ${user.username}`, 'ok')
    await load()
  } catch (err) {
    reportError(err, '删除用户失败')
  } finally {
    busyUser.value = ''
  }
}

onMounted(() => {
  void load()
})
</script>

<template>
  <div class="settings-stack">
    <div v-if="!isAdmin" class="callout warn">
      <ShieldAlert :size="16" />
      <span>账号与 RBAC 角色管理仅限 <strong>管理员（Admin）</strong> 访问。</span>
    </div>

    <template v-else>
      <!-- Create User -->
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">新增控制台账号</h2>
            <p class="card-desc">
              角色权限分级：<strong>管理员</strong>（全权含系统设置）、<strong>操作员</strong>（转存/整理/同步/文件操作）、<strong>只读用户</strong>（仅浏览与观测）。
            </p>
          </div>
        </div>

        <form class="form-grid form-grid-3" @submit.prevent="createUser">
          <div class="field">
            <label class="field-label" for="new-u-name">用户名</label>
            <input
              id="new-u-name"
              v-model="createForm.username"
              type="text"
              class="input"
              placeholder="例如 ops_alice"
              required
            />
          </div>
          <div class="field">
            <label class="field-label" for="new-u-pass">初始密码（8~72 字节）</label>
            <input
              id="new-u-pass"
              v-model="createForm.password"
              type="password"
              class="input"
              placeholder="至少 8 位字符"
              required
              minlength="8"
            />
          </div>
          <div class="field">
            <label class="field-label" for="new-u-role">角色</label>
            <div class="input-group">
              <select id="new-u-role" v-model="createForm.role" class="select">
                <option value="operator">操作员（Operator）</option>
                <option value="viewer">只读用户（Viewer）</option>
                <option value="admin">管理员（Admin）</option>
              </select>
              <button type="submit" class="btn btn-primary" :disabled="creating">
                <Plus :size="15" /> {{ creating ? '创建中…' : '创建账号' }}
              </button>
            </div>
          </div>
        </form>
      </section>

      <!-- User List -->
      <section class="card">
        <div class="card-header">
          <div>
            <h3 class="card-title">已有账号列表（{{ users.length }}）</h3>
            <p class="card-desc">系统至少保留一个启用状态的管理员，禁止删除当前登录账号。</p>
          </div>
          <button type="button" class="btn btn-sm" :disabled="loading" @click="load">
            <RefreshCw :size="14" :class="{ spin: loading }" /> 刷新
          </button>
        </div>

        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>用户名</th>
                <th>角色</th>
                <th>状态</th>
                <th>更新时间</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="u in users" :key="u.username">
                <td>
                  <strong>{{ u.username }}</strong>
                  <span v-if="u.username === appStore.session.username" class="chip accent" style="margin-left: 6px">当前账号</span>
                </td>
                <td>
                  <select
                    class="select"
                    style="min-height: 32px; width: 150px"
                    :value="u.role"
                    :disabled="busyUser === u.username"
                    @change="changeRole(u, ($event.target as HTMLSelectElement).value as UserRole)"
                  >
                    <option value="admin">管理员 (admin)</option>
                    <option value="operator">操作员 (operator)</option>
                    <option value="viewer">只读用户 (viewer)</option>
                  </select>
                </td>
                <td>
                  <div class="inline-state">
                    <button
                      type="button"
                      class="switch"
                      :class="{ on: u.enabled }"
                      role="switch"
                      :aria-checked="u.enabled"
                      :disabled="busyUser === u.username"
                      @click="toggleEnabled(u)"
                    />
                    <StatusBadge :tone="u.enabled ? 'ok' : 'neutral'" :label="u.enabled ? '启用' : '已停用'" />
                  </div>
                </td>
                <td class="num">{{ formatDateTime(u.updated_at || u.created_at) }}</td>
                <td>
                  <div class="page-actions">
                    <button
                      type="button"
                      class="btn btn-sm"
                      :disabled="busyUser === u.username"
                      @click="openReset(u.username)"
                    >
                      <KeyRound :size="13" /> 重置密码
                    </button>
                    <button
                      type="button"
                      class="btn btn-sm btn-danger"
                      :disabled="busyUser === u.username || u.username === appStore.session.username"
                      @click="removeUser(u)"
                    >
                      <Trash2 :size="13" /> 删除
                    </button>
                  </div>
                </td>
              </tr>
              <tr v-if="!users.length">
                <td colspan="5">
                  <div class="empty-state">
                    <strong>暂无账号数据</strong>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <!-- Reset Password Modal -->
      <div v-if="resetTarget" class="modal-backdrop" @click.self="resetTarget = ''">
        <div class="modal-panel narrow" role="dialog" aria-modal="true" aria-label="重置用户密码">
          <div class="modal-header">
            <div>
              <span class="page-kicker">RESET PASSWORD</span>
              <h2 class="card-title">重置 {{ resetTarget }} 的密码</h2>
            </div>
            <button type="button" class="btn btn-ghost btn-icon" aria-label="关闭" @click="resetTarget = ''">
              <X :size="16" />
            </button>
          </div>
          <form @submit.prevent="submitReset">
            <div class="modal-body">
              <div class="field">
                <label class="field-label" for="reset-pass-input">新密码（8~72 字节）</label>
                <input
                  id="reset-pass-input"
                  v-model="resetPassword"
                  type="password"
                  class="input"
                  placeholder="输入新的登录密码"
                  required
                  minlength="8"
                  autofocus
                />
              </div>
            </div>
            <div class="modal-footer">
              <button type="button" class="btn" @click="resetTarget = ''">取消</button>
              <button type="submit" class="btn btn-primary" :disabled="resetting">
                {{ resetting ? '提交中…' : '确认重置' }}
              </button>
            </div>
          </form>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.settings-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.inline-state {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}
</style>

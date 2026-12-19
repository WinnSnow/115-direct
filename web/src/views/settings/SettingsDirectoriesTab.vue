<script setup lang="ts">
import { Check, Clock, FolderOpen, RefreshCw, ShieldAlert, Trash2 } from 'lucide-vue-next'
import { onMounted, reactive, ref } from 'vue'
import { ingestApi, settingsApi } from '../../api/endpoints'
import type { DirectorySettings, OrganizationOptions } from '../../api/types'
import { navigateTo } from '../../router'
import { isAdmin, openDirectoryPicker, pushToast, reportError } from '../../stores/app'

const dirs = reactive<DirectorySettings>({
  inbox_cid: '',
  library_cid: '',
  strm_path: '',
  pending_path: '',
  gateway_url: '',
  playback_port: 8097,
})

const loading = ref(false)
const savingDirs = ref(false)
const savingCleanup = ref(false)
const cleanupBusy = ref(false)
const orgOptions = ref<OrganizationOptions | null>(null)
const cleanupPreset = ref<'disabled' | 'immediate' | '3' | '7' | '10' | 'custom'>('disabled')
const cleanupDays = ref(7)

async function load() {
  loading.value = true
  try {
    const [d, org] = await Promise.all([
      settingsApi.getDirectories(),
      settingsApi.getOrganization().catch(() => null),
    ])
    if (d) Object.assign(dirs, d)
    if (org) {
      orgOptions.value = { ...org }
      cleanupDays.value = org.receive_cleanup_days || 7
      cleanupPreset.value =
        org.receive_cleanup_mode === 'disabled'
          ? 'disabled'
          : org.receive_cleanup_mode === 'immediate'
            ? 'immediate'
            : [3, 7, 10].includes(org.receive_cleanup_days)
              ? (String(org.receive_cleanup_days) as '3' | '7' | '10')
              : 'custom'
    }
  } catch (err) {
    reportError(err, '读取目录配置失败')
  } finally {
    loading.value = false
  }
}

async function saveCleanupPolicy() {
  savingCleanup.value = true
  try {
    const base = orgOptions.value || (await settingsApi.getOrganization())
    const mode: OrganizationOptions['receive_cleanup_mode'] =
      cleanupPreset.value === 'disabled'
        ? 'disabled'
        : cleanupPreset.value === 'immediate'
          ? 'immediate'
          : 'after_days'
    let days = cleanupDays.value
    if (cleanupPreset.value === '3' || cleanupPreset.value === '7' || cleanupPreset.value === '10') {
      days = Number(cleanupPreset.value)
    } else if (!days || days < 1) {
      days = 7
    }
    const next: OrganizationOptions = {
      ...base,
      receive_cleanup_mode: mode,
      receive_cleanup_days: days,
    }
    await settingsApi.put('organization', next)
    orgOptions.value = next
    cleanupDays.value = days
    pushToast('115 接收目录清理策略已保存', 'ok')
  } catch (err) {
    reportError(err, '保存接收目录清理策略失败')
  } finally {
    savingCleanup.value = false
  }
}

async function runCleanupNow() {
  cleanupBusy.value = true
  try {
    const res = await ingestApi.cleanupReceived()
    if (!res.enabled) {
      pushToast('接收目录自动清理未开启，请先选择策略并保存', 'warn')
    } else {
      pushToast(`清理完成：删除 ${res.removed || 0} 项到期接收原件，跳过 ${res.skipped || 0} 项`, 'ok')
    }
  } catch (err) {
    reportError(err, '清理接收目录失败')
  } finally {
    cleanupBusy.value = false
  }
}

async function saveDirectories() {
  savingDirs.value = true
  try {
    await settingsApi.put('directories', {
      inbox_cid: dirs.inbox_cid.trim(),
      library_cid: dirs.library_cid.trim(),
      strm_path: dirs.strm_path.trim(),
      pending_path: dirs.pending_path.trim(),
      gateway_url: dirs.gateway_url.trim(),
    })
    pushToast('目录与 115 CID 配置已保存', 'ok')
    await load()
  } catch (err) {
    reportError(err, '保存目录配置失败')
  } finally {
    savingDirs.value = false
  }
}

function pickPanCID(field: 'inbox_cid' | 'library_cid', title: string) {
  openDirectoryPicker({
    title,
    source: 'pan',
    onSelect: cid => {
      dirs[field] = cid
    },
  })
}

function pickLocalDir(field: 'pending_path' | 'strm_path', scope: 'pending' | 'output', title: string) {
  openDirectoryPicker({
    title,
    source: 'local',
    localScope: scope,
    rootLabel: dirs[field] || '',
    onSelect: selected => {
      if (selected) dirs[field] = selected
    },
  })
}

onMounted(() => {
  void load()
})
</script>

<template>
  <div class="settings-stack">
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">115 云端目录与本地路径</h2>
          <p class="card-desc">115 接收目录与分类媒体库目录必须分别配置为不同 CID；本地目录可手动输入宿主机挂载路径或从当前根下浏览选择。</p>
        </div>
        <button type="button" class="btn btn-sm" :disabled="loading" @click="load">
          <RefreshCw :size="14" :class="{ spin: loading }" /> 重新加载
        </button>
      </div>

      <div class="form-grid">
        <div class="field">
          <label class="field-label" for="dir-inbox-cid">115 接收目录 CID（Inbox）</label>
          <div class="input-group">
            <input
              id="dir-inbox-cid"
              v-model="dirs.inbox_cid"
              type="text"
              class="input mono"
              placeholder="例如 2938471928374"
              :disabled="!isAdmin"
            />
            <button
              type="button"
              class="btn"
              :disabled="!isAdmin"
              @click="pickPanCID('inbox_cid', '选择 115 接收目录（Inbox）')"
            >
              <FolderOpen :size="15" /> 选择 115 目录
            </button>
          </div>
          <span class="field-help">分享转存落地暂存的目录，识别完成后会移动或整理至媒体库目录。</span>
        </div>

        <div class="field">
          <label class="field-label" for="dir-library-cid">115 分类媒体库 CID（Library）</label>
          <div class="input-group">
            <input
              id="dir-library-cid"
              v-model="dirs.library_cid"
              type="text"
              class="input mono"
              placeholder="例如 2938471928399"
              :disabled="!isAdmin"
            />
            <button
              type="button"
              class="btn"
              :disabled="!isAdmin"
              @click="pickPanCID('library_cid', '选择 115 分类媒体库目录（Library）')"
            >
              <FolderOpen :size="15" /> 选择 115 目录
            </button>
          </div>
          <span class="field-help">增量同步、全量同步与整理落地的目标 115 媒体库根目录。</span>
        </div>

        <div class="field">
          <label class="field-label" for="dir-pending-path">本地待整理根目录（Pending STRM）</label>
          <div class="input-group">
            <input
              id="dir-pending-path"
              v-model="dirs.pending_path"
              type="text"
              class="input mono"
              placeholder="/media/pending"
              :disabled="!isAdmin"
            />
            <button
              type="button"
              class="btn"
              :disabled="!isAdmin"
              @click="pickLocalDir('pending_path', 'pending', '浏览本地待整理目录')"
            >
              <FolderOpen :size="15" /> 浏览子目录
            </button>
          </div>
          <span class="field-help">同步下来的未分类 STRM 与手动放入的本地待整理源目录。</span>
        </div>

        <div class="field">
          <label class="field-label" for="dir-strm-path">本地成品 STRM 根目录（Output STRM）</label>
          <div class="input-group">
            <input
              id="dir-strm-path"
              v-model="dirs.strm_path"
              type="text"
              class="input mono"
              placeholder="/media/strm"
              :disabled="!isAdmin"
            />
            <button
              type="button"
              class="btn"
              :disabled="!isAdmin"
              @click="pickLocalDir('strm_path', 'output', '浏览成品 STRM 目录')"
            >
              <FolderOpen :size="15" /> 浏览子目录
            </button>
          </div>
          <span class="field-help">供 Jellyfin / Emby 挂载扫描的规范化媒体库输出目录；已有媒体关联时变更根目录会被保护拦截。</span>
        </div>

        <div class="field full">
          <label class="field-label">302 播放代理监听端口（只读）</label>
          <div class="callout">
            <span class="mono">当前播放代理端口：<strong>{{ dirs.playback_port || 8097 }}</strong></span>
            <span>（由环境变量 <code>GATEWAY_LISTEN</code> 决定；修改播放外部入口请前往“Jellyfin 与播放”设置页。）</span>
          </div>
        </div>
      </div>

      <div class="toolbar" style="margin-top: 16px; justify-content: space-between; gap: 10px">
        <button type="button" class="btn btn-sm" @click="navigateTo('policies', 'scheduler')">
          <Clock :size="14" /> 定时同步与后台调度请在「规则与策略 → 定时调度」调整 →
        </button>
        <button type="button" class="btn btn-primary" :disabled="!isAdmin || savingDirs" @click="saveDirectories">
          <Check :size="15" /> {{ savingDirs ? '保存中…' : '保存目录设置' }}
        </button>
      </div>
    </section>

    <!-- 115 Inbox Retention & Auto Cleanup Policy -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">115 接收目录保留与自动清理</h2>
          <p class="card-desc">
            分享转存、115 离线与 qB 上传文件落地到「接收目录」并在「整理目录」生成规范成品后，按此处策略清理接收目录中的原件（只删已确认归档的项，防止 115 留双副本占空间）。
          </p>
        </div>
        <button type="button" class="btn btn-sm" :disabled="!isAdmin || cleanupBusy" @click="runCleanupNow">
          <Trash2 :size="13" /> {{ cleanupBusy ? '清理中…' : '立即清理到期项' }}
        </button>
      </div>

      <div class="form-grid">
        <label class="field">
          <span class="field-label">接收目录自动清理策略</span>
          <select v-model="cleanupPreset" class="select" :disabled="!isAdmin || loading">
            <option value="immediate">整理完成立即删除（推荐，仅保留整理目录 1 份）</option>
            <option value="3">整理完成后保留 3 天自动删除</option>
            <option value="7">整理完成后保留 7 天自动删除</option>
            <option value="10">整理完成后保留 10 天自动删除</option>
            <option value="custom">自定义保留天数</option>
            <option value="disabled">关闭自动清理（永久保留接收原件）</option>
          </select>
        </label>

        <label v-if="cleanupPreset === 'custom'" class="field">
          <span class="field-label">自定义保留天数（1–3650 天）</span>
          <input v-model.number="cleanupDays" class="input mono" type="number" min="1" max="3650" :disabled="!isAdmin || loading" />
        </label>
      </div>

      <div class="toolbar" style="margin-top: 14px; justify-content: flex-end">
        <button type="button" class="btn btn-primary btn-sm" :disabled="!isAdmin || savingCleanup" @click="saveCleanupPolicy">
          <Check :size="14" /> {{ savingCleanup ? '保存中…' : '保存清理策略' }}
        </button>
      </div>
    </section>

    <div v-if="!isAdmin" class="callout warn">
      <ShieldAlert :size="16" />
      <span>仅管理员可修改 115 目录与本地路径配置。</span>
    </div>
  </div>
</template>

<style scoped>
.settings-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
</style>

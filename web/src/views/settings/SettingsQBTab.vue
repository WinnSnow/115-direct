<script setup lang="ts">
import { ArrowUpRight, HardDrive, RefreshCw, Save, ShieldCheck } from 'lucide-vue-next'
import { onMounted, reactive, ref } from 'vue'
import { qbApi } from '../../api/endpoints'
import type { QBConfig, QBHealthResult } from '../../api/types'
import { navigateTo } from '../../router'
import { isAdmin, pushToast, reportError } from '../../stores/app'

const loading = ref(false)
const saving = ref(false)
const testing = ref(false)
const healthResult = ref<QBHealthResult | null>(null)

const form = reactive<QBConfig>({
  enabled: false,
  url: 'http://192.168.31.142:8070',
  username: 'admin',
  password: '',
  has_password: false,
  tag: '115-direct',
  category: '115-direct',
  remote_download_dir: '/downloads',
  local_download_dir: '/mnt/qb-downloads',
  auto_upload: true,
  cleanup_after_hours: 72,
  fallback_from_115: true,
  fallback_after_minutes: 3,
})

function applyConfig(c: QBConfig) {
  form.enabled = !!c.enabled
  form.url = c.url || 'http://192.168.31.142:8070'
  form.username = c.username || 'admin'
  form.password = ''
  form.has_password = !!c.has_password
  form.tag = c.tag || '115-direct'
  form.category = c.category || '115-direct'
  form.remote_download_dir = c.remote_download_dir || '/downloads'
  form.local_download_dir = c.local_download_dir || '/mnt/qb-downloads'
  form.auto_upload = c.auto_upload ?? true
  form.cleanup_after_hours = c.cleanup_after_hours ?? 72
  form.fallback_from_115 = c.fallback_from_115 ?? true
  form.fallback_after_minutes = c.fallback_after_minutes ?? 3
}

async function load() {
  loading.value = true
  try {
    const cfg = await qbApi.getConfig()
    applyConfig(cfg)
  } catch (err) {
    reportError(err, '加载 qBittorrent 配置失败')
  } finally {
    loading.value = false
  }
}

async function save() {
  saving.value = true
  try {
    const saved = await qbApi.saveConfig({ ...form })
    applyConfig(saved)
    pushToast('qBittorrent 配置已加密保存', 'ok')
  } catch (err) {
    reportError(err, '保存 qBittorrent 配置失败')
  } finally {
    saving.value = false
  }
}

async function testConn() {
  testing.value = true
  healthResult.value = null
  try {
    const res = await qbApi.testConnection({ ...form })
    healthResult.value = res
    if (res.ok && res.local_dir_ok) {
      pushToast(`连接成功：qBittorrent ${res.version}，挂载目录可读`, 'ok')
    } else if (res.ok) {
      pushToast(`qB ${res.version} 已连通，但挂载目录异常：${res.local_dir_message}`, 'warn')
    } else {
      pushToast(`连接失败：${res.error || '未知错误'}`, 'warn')
    }
  } catch (err) {
    reportError(err, '测试 qBittorrent 连接失败')
  } finally {
    testing.value = false
  }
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
          <span class="page-kicker">QBITTORRENT DOWNLOADER</span>
          <h2 class="card-title">qBittorrent 协作下载与自动清理配置</h2>
          <p class="card-desc">
            对接局域网 qBittorrent 处理 115 无缓存的 PT 种子：提交时自动打上专属标签，下载完成后经只读 SMB 挂载目录自动秒传/上传 115 入库，保种满设定小时数后自动删种及下载目录文件。
          </p>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-sm" @click="navigateTo('ingest', 'qbit')">
            前往 qB 任务列表 <ArrowUpRight :size="13" />
          </button>
        </div>
      </div>

      <div class="switch-row" style="margin-bottom: 14px">
        <div>
          <strong>启用 qBittorrent 协作下载</strong>
          <p class="field-hint">开启后，在「追更订阅 → 资源直搜」会显示「qB 下载」按钮，且定时任务每分钟同步一次进度与到期清理。</p>
        </div>
        <button
          type="button"
          class="switch"
          role="switch"
          :aria-checked="form.enabled"
          :disabled="!isAdmin || loading"
          @click="form.enabled = !form.enabled"
        />
      </div>

      <div class="form-grid">
        <label class="field">
          <span class="field-label">qBittorrent WebUI 地址</span>
          <input
            v-model="form.url"
            class="input mono"
            placeholder="http://192.168.31.142:8070"
            :disabled="!isAdmin || loading"
          />
        </label>

        <label class="field">
          <span class="field-label">WebUI 用户名</span>
          <input v-model="form.username" class="input mono" placeholder="admin" :disabled="!isAdmin || loading" />
        </label>

        <label class="field">
          <span class="field-label">
            WebUI 密码
            <span v-if="form.has_password" class="chip accent" style="margin-left: 6px">已加密保存</span>
          </span>
          <input
            v-model="form.password"
            type="password"
            class="input mono"
            :placeholder="form.has_password ? '留空保持当前密码' : '输入 qBittorrent WebUI 密码'"
            :disabled="!isAdmin || loading"
          />
        </label>

        <label class="field">
          <span class="field-label">qB 标签（115-direct 提交的任务统一打此标签）</span>
          <input v-model="form.tag" class="input mono" placeholder="115-direct" :disabled="!isAdmin || loading" />
        </label>

        <label class="field">
          <span class="field-label">qB 分类</span>
          <input v-model="form.category" class="input mono" placeholder="115-direct" :disabled="!isAdmin || loading" />
        </label>

        <label class="field">
          <span class="field-label">qB 远程下载根目录（qB 容器内路径）</span>
          <input
            v-model="form.remote_download_dir"
            class="input mono"
            placeholder="/downloads"
            :disabled="!isAdmin || loading"
          />
        </label>

        <label class="field">
          <span class="field-label">本机 SMB 只读挂载目录（115-direct 容器内路径）</span>
          <input
            v-model="form.local_download_dir"
            class="input mono"
            placeholder="/mnt/qb-downloads"
            :disabled="!isAdmin || loading"
          />
        </label>

        <label class="field">
          <span class="field-label">上传 115 后自动删除种子及目录文件（小时，72 = 3 天，0 = 不自动删）</span>
          <input
            v-model.number="form.cleanup_after_hours"
            type="number"
            min="0"
            max="8760"
            class="input mono"
            :disabled="!isAdmin || loading"
          />
        </label>

        <label class="field">
          <span class="field-label">115 离线无缓存（0% / 0 B）超时自动转 qB（分钟）</span>
          <input
            v-model.number="form.fallback_after_minutes"
            type="number"
            min="1"
            max="120"
            class="input mono"
            :disabled="!isAdmin || loading || !form.fallback_from_115"
          />
        </label>
      </div>

      <div class="check-list" style="margin-top: 14px">
        <label class="check-item">
          <input v-model="form.auto_upload" type="checkbox" :disabled="!isAdmin || loading" />
          <span>qB 下载完成后，自动扫描 SMB 挂载目录并优先秒传/上传至 115 接收目录，自动触发整理刮削与刷新 Jellyfin</span>
        </label>
        <label class="check-item">
          <input v-model="form.fallback_from_115" type="checkbox" :disabled="!isAdmin || loading" />
          <span>PT 种子走 115 纯 Hash 离线若持续 0% 超时，自动取消 115 空任务并将原版种子转交 qBittorrent 下载</span>
        </label>
      </div>

      <div v-if="healthResult" class="health-box" :class="healthResult.ok && healthResult.local_dir_ok ? 'ok' : 'warn'">
        <ShieldCheck :size="15" />
        <span>
          <template v-if="healthResult.ok">
            qBittorrent <strong>{{ healthResult.version }}</strong> 连接正常（标签 <code class="mono">{{ healthResult.tag }}</code> 当前 {{ healthResult.active_torrents }} 个任务） · {{ healthResult.local_dir_message }}
          </template>
          <template v-else>
            连接失败：{{ healthResult.error }}
          </template>
        </span>
      </div>

      <div class="toolbar" style="margin-top: 16px; justify-content: flex-end; gap: 10px">
        <button type="button" class="btn" :disabled="!isAdmin || testing" @click="testConn">
          <RefreshCw v-if="testing" :size="14" class="spin" />
          <HardDrive v-else :size="14" />
          {{ testing ? '测试中…' : '测试连接与挂载目录' }}
        </button>
        <button type="button" class="btn btn-primary" :disabled="!isAdmin || saving" @click="save">
          <Save :size="14" /> {{ saving ? '保存中…' : '保存配置' }}
        </button>
      </div>
    </section>
  </div>
</template>

<style scoped>
.settings-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.field-hint {
  margin: 4px 0 0;
  font-size: 12px;
  color: var(--text-muted);
}

.check-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.check-item {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  cursor: pointer;
}

.health-box {
  margin-top: 14px;
  padding: 10px 13px;
  border-radius: var(--radius-sm);
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12.5px;
}

.health-box.ok {
  background: rgba(16, 185, 129, 0.12);
  color: #10b981;
}

.health-box.warn {
  background: rgba(245, 158, 11, 0.14);
  color: #d97706;
}
</style>

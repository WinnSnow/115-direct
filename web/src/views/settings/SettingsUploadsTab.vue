<script setup lang="ts">
import { Check, FolderOpen, RefreshCw, ShieldAlert, Upload } from 'lucide-vue-next'
import { onMounted, reactive, ref } from 'vue'
import { ingestApi } from '../../api/endpoints'
import type { UploadConfig } from '../../api/types'
import { navigateTo } from '../../router'
import { appStore, isAdmin, openDirectoryPicker, pushToast, reportError } from '../../stores/app'

const form = reactive<UploadConfig>({
  enabled: false,
  local_dir: '',
  target_cid: '',
  channel: 'auto',
  scan_interval_seconds: 15,
  stable_seconds: 5,
})

const loading = ref(false)
const saving = ref(false)

async function load() {
  loading.value = true
  try {
    const res = await ingestApi.getUploadSettings()
    if (res) Object.assign(form, res)
  } catch (err) {
    reportError(err, '读取本地上传与目录监控配置失败')
  } finally {
    loading.value = false
  }
}

async function save() {
  saving.value = true
  try {
    const res = await ingestApi.putUploadSettings({
      enabled: form.enabled,
      local_dir: form.local_dir.trim(),
      target_cid: form.target_cid.trim(),
      channel: form.channel,
      scan_interval_seconds: Math.max(3, Number(form.scan_interval_seconds) || 15),
      stable_seconds: Math.max(1, Number(form.stable_seconds) || 5),
    })
    if (res) Object.assign(form, res)
    pushToast('上传通道与监控目录配置已保存并即时生效', 'ok')
  } catch (err) {
    reportError(err, '保存上传监控配置失败')
  } finally {
    saving.value = false
  }
}

function pickTargetCID() {
  openDirectoryPicker({
    title: '选择 115 默认上传目标目录',
    source: 'pan',
    onSelect: cid => {
      form.target_cid = cid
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
          <h2 class="card-title">本地目录自动上传与默认通道</h2>
          <p class="card-desc">监控本地目录新增文件并自动上传至 115（先尝试秒传，未命中则分片上传）；保存后无需重启即可热更新扫描器。</p>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-sm" @click="navigateTo('ingest', 'uploads')">
            <Upload :size="14" /> 前往上传工作台
          </button>
          <button type="button" class="btn btn-sm" :disabled="loading" @click="load">
            <RefreshCw :size="14" :class="{ spin: loading }" /> 重新加载
          </button>
        </div>
      </div>

      <div class="switch-row" style="margin-bottom: 14px">
        <div class="switch-copy">
          <strong>启用本地目录自动监控上传</strong>
          <small>仅监控独立上传目录；禁止填写系统数据目录、根目录或系统敏感路径。</small>
        </div>
        <button
          type="button"
          class="switch"
          :class="{ on: form.enabled }"
          role="switch"
          :aria-checked="form.enabled"
          :disabled="!isAdmin || appStore.badges.migrationReadOnly"
          @click="form.enabled = !form.enabled"
        />
      </div>

      <div class="form-grid">
        <div class="field">
          <label class="field-label" for="up-local-dir">本地监控目录（宿主机 / 容器绝对路径）</label>
          <input
            id="up-local-dir"
            v-model="form.local_dir"
            type="text"
            class="input mono"
            placeholder="例如 /media/upload_watch"
            :disabled="!isAdmin || appStore.badges.migrationReadOnly"
          />
          <span class="field-help">放入该目录的稳定媒体文件会被自动排队上传，同时作为网页分片上传的临时汇总存储区。</span>
        </div>

        <div class="field">
          <label class="field-label" for="up-target-cid">默认 115 上传目标目录 CID</label>
          <div class="input-group">
            <input
              id="up-target-cid"
              v-model="form.target_cid"
              type="text"
              class="input mono"
              placeholder="留空则默认上传至 115 接收目录（Inbox CID）"
              :disabled="!isAdmin || appStore.badges.migrationReadOnly"
            />
            <button
              type="button"
              class="btn"
              :disabled="!isAdmin || appStore.badges.migrationReadOnly"
              @click="pickTargetCID"
            >
              <FolderOpen :size="15" /> 选择 115 目录
            </button>
          </div>
          <span class="field-help">点击按钮可直接浏览 115 网盘目录树选择目标 CID。</span>
        </div>

        <div class="field">
          <label class="field-label" for="up-channel">默认上传通道</label>
          <select
            id="up-channel"
            v-model="form.channel"
            class="select"
            :disabled="!isAdmin || appStore.badges.migrationReadOnly"
          >
            <option value="auto">自动选择（优先 Open OAuth，未授权自动回退 Cookie）</option>
            <option value="open_oauth">仅使用 115 Open OAuth 开放平台通道</option>
            <option value="cookie">仅使用 115 Cookie 通道</option>
          </select>
        </div>

        <div class="field">
          <label class="field-label" for="up-scan-sec">轮询扫描间隔（秒）</label>
          <input
            id="up-scan-sec"
            v-model.number="form.scan_interval_seconds"
            type="number"
            min="3"
            max="3600"
            class="input num"
            :disabled="!isAdmin || appStore.badges.migrationReadOnly"
          />
          <span class="field-help">配合文件系统事件监听兜底扫描，默认 15 秒。</span>
        </div>

        <div class="field">
          <label class="field-label" for="up-stable-sec">文件写入静默判定时间（秒）</label>
          <input
            id="up-stable-sec"
            v-model.number="form.stable_seconds"
            type="number"
            min="1"
            max="600"
            class="input num"
            :disabled="!isAdmin || appStore.badges.migrationReadOnly"
          />
          <span class="field-help">文件大小与修改时间连续稳定达到该时长后才开始哈希与上传，防止传入半成品。</span>
        </div>
      </div>

      <div class="toolbar" style="margin-top: 16px; justify-content: flex-end">
        <button
          type="button"
          class="btn btn-primary"
          :disabled="!isAdmin || appStore.badges.migrationReadOnly || saving"
          @click="save"
        >
          <Check :size="15" /> {{ saving ? '保存中…' : '保存上传监控配置' }}
        </button>
      </div>
    </section>

    <div v-if="!isAdmin" class="callout warn">
      <ShieldAlert :size="16" />
      <span>仅管理员可修改本地上传目录和默认上传通道配置。</span>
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

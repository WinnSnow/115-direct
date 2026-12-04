<script setup lang="ts">
import { Check, FolderOpen, RefreshCw, ShieldAlert } from 'lucide-vue-next'
import { onMounted, reactive, ref } from 'vue'
import { settingsApi } from '../../api/endpoints'
import type { DirectorySettings } from '../../api/types'
import { isAdmin, openDirectoryPicker, pushToast, reportError } from '../../stores/app'

const dirs = reactive<DirectorySettings>({
  inbox_cid: '',
  library_cid: '',
  strm_path: '',
  pending_path: '',
  gateway_url: '',
  playback_port: 8097,
})

const syncCfg = reactive({
  enabled: true,
  interval_minutes: 5,
})

const loading = ref(false)
const savingDirs = ref(false)
const savingSync = ref(false)

async function load() {
  loading.value = true
  try {
    const [d, s] = await Promise.all([settingsApi.getDirectories(), settingsApi.getSync()])
    if (d) Object.assign(dirs, d)
    if (s) {
      syncCfg.enabled = Boolean(s.enabled)
      syncCfg.interval_minutes = s.interval_minutes || 5
    }
  } catch (err) {
    reportError(err, '读取目录与同步配置失败')
  } finally {
    loading.value = false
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

async function saveSync() {
  savingSync.value = true
  try {
    await settingsApi.put('sync', {
      enabled: syncCfg.enabled,
      interval_minutes: Math.max(1, Math.min(1440, Number(syncCfg.interval_minutes) || 5)),
    })
    pushToast('定时自动同步配置已保存', 'ok')
  } catch (err) {
    reportError(err, '保存自动同步配置失败')
  } finally {
    savingSync.value = false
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

      <div class="toolbar" style="margin-top: 16px; justify-content: flex-end">
        <button type="button" class="btn btn-primary" :disabled="!isAdmin || savingDirs" @click="saveDirectories">
          <Check :size="15" /> {{ savingDirs ? '保存中…' : '保存目录设置' }}
        </button>
      </div>
    </section>

    <!-- Automatic Sync Schedule -->
    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title">自动增量同步计划</h3>
          <p class="card-desc">后台周期性扫描 115 媒体库变化并更新本地 STRM 映射。</p>
        </div>
      </div>

      <div class="switch-row" style="margin-bottom: 14px">
        <div class="switch-copy">
          <strong>启用后台定时增量同步</strong>
          <small>关闭后仅在你手动点击同步或企业微信菜单触发时执行扫描。</small>
        </div>
        <button
          type="button"
          class="switch"
          :class="{ on: syncCfg.enabled }"
          role="switch"
          :aria-checked="syncCfg.enabled"
          :disabled="!isAdmin"
          @click="syncCfg.enabled = !syncCfg.enabled"
        />
      </div>

      <div class="form-grid">
        <div class="field">
          <label class="field-label" for="sync-interval">同步间隔（分钟，1 ~ 1440）</label>
          <input
            id="sync-interval"
            v-model.number="syncCfg.interval_minutes"
            type="number"
            min="1"
            max="1440"
            class="input num"
            :disabled="!isAdmin || !syncCfg.enabled"
          />
          <span class="field-help">建议设置为 5~30 分钟，兼顾实时性与 115 接口频控安全。</span>
        </div>
      </div>

      <div class="toolbar" style="margin-top: 16px; justify-content: flex-end">
        <button type="button" class="btn btn-primary" :disabled="!isAdmin || savingSync" @click="saveSync">
          <Check :size="15" /> {{ savingSync ? '保存中…' : '保存自动同步设置' }}
        </button>
      </div>
    </section>

    <div v-if="!isAdmin" class="callout warn">
      <ShieldAlert :size="16" />
      <span>仅管理员可修改目录路径与自动同步计划。</span>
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

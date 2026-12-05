<script setup lang="ts">
import {
  Archive,
  Clock,
  Download,
  FileJson,
  Plus,
  RefreshCw,
  ShieldAlert,
  Trash2,
  Upload,
} from 'lucide-vue-next'
import { onMounted, ref } from 'vue'
import { backupApi } from '../../api/endpoints'
import type { BackupSnapshot } from '../../api/types'
import StatusBadge from '../../components/StatusBadge.vue'
import { navigateTo } from '../../router'
import { isAdmin, pushToast, reportError } from '../../stores/app'
import { formatBytes, formatDateTime } from '../../utils/format'

const snapshots = ref<BackupSnapshot[]>([])
const keepMax = ref(7)
const loading = ref(false)
const creating = ref(false)
const importing = ref(false)
const importInput = ref<HTMLInputElement | null>(null)

async function loadSnapshots() {
  if (!isAdmin.value) return
  loading.value = true
  try {
    const res = await backupApi.list()
    snapshots.value = res.items || []
    keepMax.value = res.keep_max || 7
  } catch (err) {
    reportError(err, '读取快照备份列表失败')
  } finally {
    loading.value = false
  }
}

async function createNow() {
  creating.value = true
  try {
    const res = await backupApi.create()
    pushToast(`已创建完整热备快照：${res.item.name}`, 'ok')
    await loadSnapshots()
  } catch (err) {
    reportError(err, '创建快照失败')
  } finally {
    creating.value = false
  }
}

async function removeSnapshot(snap: BackupSnapshot) {
  if (!window.confirm(`确认删除备份快照「${snap.name}」？`)) return
  try {
    await backupApi.delete(snap.name)
    snapshots.value = snapshots.value.filter(s => s.name !== snap.name)
    pushToast('已删除快照', 'ok')
  } catch (err) {
    reportError(err, '删除快照失败')
  }
}

function downloadSnapshot(name: string) {
  window.open(backupApi.downloadURL(name), '_blank', 'noopener')
}

function exportRules() {
  window.open(backupApi.exportRulesURL(), '_blank', 'noopener')
}

function triggerImportFile() {
  importInput.value?.click()
}

async function onImportSelected(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  importing.value = true
  try {
    const text = await file.text()
    const parsed = JSON.parse(text)
    const res = await backupApi.importRules(parsed)
    pushToast(`已导入 ${res.applied.length} 项策略规则配置：${res.applied.join(', ')}`, 'ok')
  } catch (err) {
    reportError(err, '导入规则 JSON 失败')
  } finally {
    importing.value = false
  }
}

onMounted(() => {
  void loadSnapshots()
})
</script>

<template>
  <div class="backup-stack">
    <!-- Full SQLite + MasterKey Snapshot Card -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">完整数据库与密钥热备快照</h2>
          <p class="card-desc">
            使用 SQLite <code class="mono">VACUUM INTO</code> 在线热备数据库台账并打包 <code class="mono">master.key</code>（默认自动滚动保留最近 {{ keepMax }} 份），换机或重装容器解压至 <code class="mono">/data</code> 即可无损还原。
          </p>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-sm" @click="navigateTo('policies', 'scheduler')">
            <Clock :size="13" /> 定时备份计划
          </button>
          <button type="button" class="btn btn-primary btn-sm" :disabled="!isAdmin || creating" @click="createNow">
            <RefreshCw v-if="creating" :size="13" class="spin" />
            <Plus v-else :size="13" />
            {{ creating ? '正在热备打包…' : '立即创建快照' }}
          </button>
        </div>
      </div>

      <div v-if="!isAdmin" class="callout warn">
        <ShieldAlert :size="16" />
        <span>完整备份快照包含加密主密钥，仅管理员可创建、下载或删除。</span>
      </div>

      <template v-else>
        <div v-if="snapshots.length" class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>快照文件</th>
                <th>触发方式</th>
                <th>大小</th>
                <th>创建时间</th>
                <th style="text-align: right">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="snap in snapshots" :key="snap.name">
                <td class="mono" style="font-size: 12.5px">
                  <Archive :size="14" style="vertical-align: -2px; margin-right: 6px; color: var(--accent)" />
                  {{ snap.name }}
                </td>
                <td>
                  <StatusBadge
                    :status="snap.trigger === 'scheduled' ? 'info' : 'completed'"
                    :label="snap.trigger === 'scheduled' ? '定时自动' : '手动创建'"
                  />
                </td>
                <td class="num">{{ formatBytes(snap.size) }}</td>
                <td class="num">{{ formatDateTime(snap.created_at) }}</td>
                <td style="text-align: right">
                  <div class="page-actions" style="justify-content: flex-end">
                    <button type="button" class="btn btn-sm" @click="downloadSnapshot(snap.name)">
                      <Download :size="13" /> 下载
                    </button>
                    <button type="button" class="btn btn-danger btn-sm btn-icon" title="删除" @click="removeSnapshot(snap)">
                      <Trash2 :size="13" />
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else-if="!loading" class="empty-state">
          <Archive :size="22" />
          <strong>暂无本地快照</strong>
          <span>点击右上角「立即创建快照」即可生成第一份一致性备份，后台每日也会自动滚动热备。</span>
        </div>
      </template>
    </section>

    <!-- Portable Non-Secret Rules JSON Export / Import -->
    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title" style="display: inline-flex; align-items: center; gap: 7px">
            <FileJson :size="16" style="color: var(--accent)" /> 策略与规则配置导出 / 导入（不含账号密钥）
          </h3>
          <p class="card-desc">一键导出或导入整理策略、命名模板、二级分类、302 播放选项、缓存与定时调度规则 JSON，安全脱敏、方便跨实例复用。</p>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-sm" :disabled="!isAdmin" @click="exportRules">
            <Download :size="13" /> 导出规则 JSON
          </button>
          <button type="button" class="btn btn-primary btn-sm" :disabled="!isAdmin || importing" @click="triggerImportFile">
            <Upload :size="13" /> {{ importing ? '导入中…' : '导入规则 JSON' }}
          </button>
          <input ref="importInput" type="file" accept="application/json,.json" style="display: none" @change="onImportSelected" />
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.backup-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
</style>

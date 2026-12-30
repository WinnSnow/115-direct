<script setup lang="ts">
import {
  ArrowLeft,
  Check,
  CheckSquare,
  Folder,
  Import,
  RefreshCw,
  Search,
  ShieldAlert,
  Wifi,
} from 'lucide-vue-next'
import { computed, onMounted, reactive, ref } from 'vue'
import { cmsApi, settingsApi } from '../../api/endpoints'
import type { CMSRecord, CMSScanItem, CMSSettings, CMSStatus } from '../../api/types'
import StatusBadge from '../../components/StatusBadge.vue'
import { navigateTo } from '../../router'
import { isAdmin, pushToast, refreshGlobalSummary, reportError } from '../../stores/app'
import { formatDateTime } from '../../utils/format'

const status = reactive<CMSStatus>({})
const cfg = reactive<CMSSettings>({
  enabled: false,
  origins: [],
  strm_roots: [],
  cookie: '',
  legacy_enabled: false,
  migration_read_only: false,
  interval_ms: 200,
})
const originsText = ref('')
const rootsText = ref('')
const hasSavedCookie = ref(false)
const clearCookie = ref(false)

const loading = ref(false)
const saving = ref(false)
const checking = ref(false)

// Parse tester
const parseURL = ref('')
const parsing = ref(false)
const parseResult = ref<{ pick_code: string; extension: string; registered: boolean; network_requests: number } | null>(null)

// Directory scanner & selective import
const scanRoot = ref('')
const scanDir = ref('.')
const scanCursor = ref(0)
const scanHasMore = ref(false)
const scanNextCursor = ref(0)
const scanning = ref(false)
const scanItems = ref<CMSScanItem[]>([])
const selectedPaths = ref<string[]>([])
const importing = ref(false)

// Inherited records
const records = ref<CMSRecord[]>([])
const recordsTotal = ref(0)
const recordsOffset = ref(0)
const recordsLoading = ref(false)

const savedRoots = computed(() =>
  rootsText.value
    .split(/\r?\n/)
    .map(s => s.trim())
    .filter(Boolean),
)

const readyItems = computed(() => scanItems.value.filter(item => item.status === 'ready'))
const allReadySelected = computed(
  () => readyItems.value.length > 0 && readyItems.value.every(item => selectedPaths.value.includes(item.path)),
)

async function loadAll() {
  loading.value = true
  try {
    const [stRes, cfgRes] = await Promise.all([cmsApi.status(), cmsApi.getSettings()])
    Object.assign(status, stRes || {})
    if (cfgRes) {
      cfg.enabled = Boolean(cfgRes.enabled)
      cfg.origins = Array.isArray(cfgRes.origins) ? cfgRes.origins : []
      cfg.strm_roots = Array.isArray(cfgRes.strm_roots) ? cfgRes.strm_roots : []
      cfg.legacy_enabled = Boolean(cfgRes.legacy_enabled)
      cfg.migration_read_only = Boolean(cfgRes.migration_read_only)
      cfg.interval_ms = cfgRes.interval_ms || 200
      originsText.value = cfg.origins.join('\n')
      rootsText.value = cfg.strm_roots.join('\n')
      hasSavedCookie.value = Boolean(cfgRes.cookie) || Boolean(stRes?.cookie_configured)
      cfg.cookie = ''
      clearCookie.value = false
      if (!scanRoot.value && cfg.strm_roots.length > 0) {
        scanRoot.value = cfg.strm_roots[0]
      }
    }
    await loadRecords(0)
  } catch (err) {
    reportError(err, '读取 CMS 兼容迁移配置失败')
  } finally {
    loading.value = false
  }
}

async function saveConfig() {
  saving.value = true
  try {
    const origins = originsText.value
      .split(/\r?\n/)
      .map(s => s.trim())
      .filter(Boolean)
    const roots = rootsText.value
      .split(/\r?\n/)
      .map(s => s.trim())
      .filter(Boolean)

    await settingsApi.put('cms', {
      enabled: cfg.enabled,
      origins,
      strm_roots: roots,
      cookie: clearCookie.value ? null : cfg.cookie.trim() || (hasSavedCookie.value ? '********' : ''),
      legacy_enabled: cfg.legacy_enabled,
      migration_read_only: cfg.migration_read_only,
      interval_ms: Math.max(0, Number(cfg.interval_ms) || 200),
    })
    pushToast('CMS 兼容与迁移设置已保存', 'ok')
    await Promise.all([loadAll(), refreshGlobalSummary()])
  } catch (err) {
    reportError(err, '保存 CMS 设置失败')
  } finally {
    saving.value = false
  }
}

async function checkCMSCookie() {
  checking.value = true
  try {
    await cmsApi.check()
    pushToast('复用 Cookie 只读校验通过（未触发任何登录接口）', 'ok')
  } catch (err) {
    reportError(err, 'CMS Cookie 只读校验失败')
  } finally {
    checking.value = false
  }
}

async function runParse() {
  const url = parseURL.value.trim()
  if (!url) {
    pushToast('请输入需要测试解析的旧 CMS STRM 地址', 'warn')
    return
  }
  parsing.value = true
  parseResult.value = null
  try {
    parseResult.value = await cmsApi.parse(url)
    pushToast('旧 STRM 地址解析成功（零网络请求）', 'ok')
  } catch (err) {
    reportError(err, '解析失败')
  } finally {
    parsing.value = false
  }
}

async function runScan(dir = scanDir.value, cursor = 0) {
  if (!scanRoot.value) {
    pushToast('请先在上方配置并保存至少一个 STRM 继承根目录', 'warn')
    return
  }
  scanning.value = true
  selectedPaths.value = []
  try {
    const res = await cmsApi.preview(scanRoot.value, dir || '.', cursor, 100)
    scanDir.value = res.directory || '.'
    scanItems.value = res.items || []
    scanCursor.value = cursor
    scanNextCursor.value = res.next_cursor || 0
    scanHasMore.value = Boolean(res.has_more)
  } catch (err) {
    reportError(err, '扫描目录失败')
  } finally {
    scanning.value = false
  }
}

function goUpDir() {
  if (!scanDir.value || scanDir.value === '.') return
  const parts = scanDir.value.split('/').filter(Boolean)
  parts.pop()
  void runScan(parts.length ? parts.join('/') : '.', 0)
}

function toggleSelectAllReady() {
  if (allReadySelected.value) {
    selectedPaths.value = []
  } else {
    selectedPaths.value = readyItems.value.map(i => i.path)
  }
}

function toggleItem(path: string) {
  const idx = selectedPaths.value.indexOf(path)
  if (idx >= 0) selectedPaths.value.splice(idx, 1)
  else selectedPaths.value.push(path)
}

async function importSelected() {
  if (!scanRoot.value || selectedPaths.value.length === 0) {
    pushToast('请先勾选至少一条状态为“可继承”的 STRM 条目', 'warn')
    return
  }
  importing.value = true
  try {
    const res = await cmsApi.importSelected(scanRoot.value, [...selectedPaths.value])
    pushToast(
      `只读继承完成：成功 ${res.imported} 条，失败 ${res.failed?.length || 0} 条（修改文件数：${res.files_modified}）`,
      res.failed?.length ? 'warn' : 'ok',
      4500,
    )
    selectedPaths.value = []
    await Promise.all([loadRecords(0), refreshGlobalSummary()])
    const st = await cmsApi.status()
    Object.assign(status, st || {})
  } catch (err) {
    reportError(err, '批量继承 STRM 失败')
  } finally {
    importing.value = false
  }
}

async function loadRecords(offset = 0) {
  recordsLoading.value = true
  try {
    const res = await cmsApi.records(offset)
    records.value = res.items || []
    recordsTotal.value = res.total || 0
    recordsOffset.value = res.offset || 0
  } catch (err) {
    reportError(err, '读取已继承 CMS 记录失败')
  } finally {
    recordsLoading.value = false
  }
}

function scanStatusTone(st: string) {
  if (st === 'ready') return 'ok'
  if (st === 'directory') return 'info'
  if (st === 'unrecognized' || st === 'symlink_skipped') return 'warn'
  return 'neutral'
}

function scanStatusLabel(st: string) {
  const map: Record<string, string> = {
    ready: '可继承',
    directory: '子目录',
    unrecognized: '未匹配源',
    symlink_skipped: '跳过软链',
    skipped: '非 STRM',
  }
  return map[st] || st
}

onMounted(() => {
  void loadAll()
})
</script>

<template>
  <div class="settings-stack">
    <!-- Status Overview -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">CMS 兼容与无损迁移总览</h2>
          <p class="card-desc">在不改写原有 STRM 文件与刮削元数据的前提下，兼容旧版 CMS 302 播放链接并逐步继承媒体记录。</p>
        </div>
        <div class="page-actions">
          <button v-if="isAdmin" type="button" class="btn btn-sm" @click="navigateTo('settings', 'cms-sync')">
            CMS 自动同步与记录
          </button>
          <button type="button" class="btn btn-sm" :disabled="loading" @click="loadAll">
            <RefreshCw :size="14" :class="{ spin: loading }" /> 刷新状态
          </button>
          <button type="button" class="btn btn-sm" :disabled="!isAdmin || checking" @click="checkCMSCookie">
            <Wifi :size="14" /> {{ checking ? '校验中…' : '只读校验复用 Cookie' }}
          </button>
        </div>
      </div>

      <div class="cms-status-grid">
        <div class="cms-stat">
          <span>解析桥接状态</span>
          <StatusBadge
            :tone="status.resolver_ready ? 'ok' : 'neutral'"
            :label="status.resolver_ready ? '解析器就绪' : '未激活'"
          />
        </div>
        <div class="cms-stat">
          <span>已继承 STRM 记录</span>
          <strong class="num">{{ status.imported ?? 0 }}</strong>
        </div>
        <div class="cms-stat">
          <span>独立复用 Cookie</span>
          <StatusBadge
            :tone="status.cookie_configured ? 'ok' : 'neutral'"
            :label="status.cookie_configured ? '已配置' : '未配置'"
          />
        </div>
        <div class="cms-stat">
          <span>迁移只读保护</span>
          <StatusBadge
            :tone="status.read_only_active ? 'warn' : 'ok'"
            :label="status.read_only_active ? '只读保护中' : '正常写入'"
          />
        </div>
        <div class="cms-stat">
          <span>旧口兼容监听</span>
          <strong class="mono" style="font-size: 13px">
            {{ status.legacy_enabled ? status.legacy_listen || '已开启' : '未开启' }}
          </strong>
        </div>
      </div>

      <div v-if="status.restart_required" class="callout warn" style="margin-top: 12px">
        <ShieldAlert :size="16" />
        <span>迁移只读开关已更改，<strong>需要重启 115-direct 服务进程</strong> 后生效。</span>
      </div>
    </section>

    <!-- CMS Config Form -->
    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title">CMS 兼容参数配置</h3>
          <p class="card-desc">每行填写一个旧 CMS 播放源 Origin 或本地挂载的 STRM 根目录。</p>
        </div>
      </div>

      <div class="form-grid" style="margin-bottom: 14px">
        <div class="switch-row">
          <div class="switch-copy">
            <strong>启用 CMS 播放兼容解析</strong>
            <small>允许当前网关直接接管匹配的旧 CMS STRM 播放请求。</small>
          </div>
          <button
            type="button"
            class="switch"
            :class="{ on: cfg.enabled }"
            role="switch"
            :aria-checked="cfg.enabled"
            :disabled="!isAdmin"
            @click="cfg.enabled = !cfg.enabled"
          />
        </div>

        <div class="switch-row">
          <div class="switch-copy">
            <strong>启用迁移期全局只读模式（需重启）</strong>
            <small>开启并重启后，拦截所有整理、转存、上传、同步及文件改动请求，仅保留播放与只读继承。</small>
          </div>
          <button
            type="button"
            class="switch"
            :class="{ on: cfg.migration_read_only }"
            role="switch"
            :aria-checked="cfg.migration_read_only"
            :disabled="!isAdmin"
            @click="cfg.migration_read_only = !cfg.migration_read_only"
          />
        </div>

        <div class="switch-row">
          <div class="switch-copy">
            <strong>启用旧端口兼容服务（Legacy Listen）</strong>
            <small>在 <code>CMS_LEGACY_ADDR</code>（默认仅 <code>127.0.0.1:9528</code>）监听旧路径代理。</small>
          </div>
          <button
            type="button"
            class="switch"
            :class="{ on: cfg.legacy_enabled }"
            role="switch"
            :aria-checked="cfg.legacy_enabled"
            :disabled="!isAdmin"
            @click="cfg.legacy_enabled = !cfg.legacy_enabled"
          />
        </div>

        <div class="field">
          <label class="field-label" for="cms-interval">最小直链请求间隔（毫秒）</label>
          <input
            id="cms-interval"
            v-model.number="cfg.interval_ms"
            type="number"
            min="0"
            max="10000"
            class="input num"
            :disabled="!isAdmin"
          />
        </div>
      </div>

      <div class="form-grid">
        <div class="field">
          <label class="field-label" for="cms-origins">旧 CMS 播放源 Origin 列表（每行一个）</label>
          <textarea
            id="cms-origins"
            v-model="originsText"
            class="textarea mono"
            rows="4"
            placeholder="http://192.168.1.10:9527&#10;https://cms.example.com"
            :disabled="!isAdmin"
          />
        </div>

        <div class="field">
          <label class="field-label" for="cms-roots">允许只读继承的 STRM 根目录（每行一个绝对路径）</label>
          <textarea
            id="cms-roots"
            v-model="rootsText"
            class="textarea mono"
            rows="4"
            placeholder="/media/old-cms-strm&#10;/media/emby-strm"
            :disabled="!isAdmin"
          />
        </div>

        <div class="field full">
          <label class="field-label" for="cms-cookie">
            CMS 独立复用 115 Cookie（可选）
            <span v-if="hasSavedCookie && !clearCookie" class="chip accent" style="margin-left: 6px">已保存</span>
          </label>
          <div class="input-group">
            <input
              id="cms-cookie"
              v-model="cfg.cookie"
              type="password"
              class="input mono"
              :placeholder="hasSavedCookie ? '留空保持已保存的复用 Cookie' : '可选；填写后 CMS 直链解析仅使用该独立 Cookie'"
              :disabled="!isAdmin || clearCookie"
            />
            <button
              v-if="hasSavedCookie"
              type="button"
              class="btn btn-sm"
              :class="clearCookie ? 'btn-danger' : ''"
              :disabled="!isAdmin"
              @click="clearCookie = !clearCookie"
            >
              {{ clearCookie ? '将清除旧 Cookie' : '清除已保存 Cookie' }}
            </button>
          </div>
        </div>
      </div>

      <div class="toolbar" style="margin-top: 16px; justify-content: flex-end">
        <button type="button" class="btn btn-primary" :disabled="!isAdmin || saving" @click="saveConfig">
          <Check :size="15" /> {{ saving ? '保存中…' : '保存 CMS 设置' }}
        </button>
      </div>
    </section>

    <!-- Single STRM URL Parse Tester -->
    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title">单条旧 STRM 地址离线解析测试</h3>
          <p class="card-desc">在本地纯离线校验旧 STRM 链接是否匹配已配置的 Origin 并提取 115 PickCode，不发送任何外网请求。</p>
        </div>
      </div>
      <div class="input-group">
        <input
          v-model="parseURL"
          type="text"
          class="input mono"
          placeholder="粘贴旧 .strm 文件内的一行 URL，例如 http://192.168.1.10:9527/d/..."
          :disabled="!isAdmin"
          @keyup.enter="runParse"
        />
        <button type="button" class="btn btn-primary" :disabled="!isAdmin || parsing" @click="runParse">
          <Search :size="15" /> {{ parsing ? '解析中…' : '测试解析' }}
        </button>
      </div>
      <div v-if="parseResult" class="callout ok" style="margin-top: 12px">
        <span>
          匹配成功：PickCode <strong class="mono">{{ parseResult.pick_code }}</strong> · 扩展名
          <strong class="mono">{{ parseResult.extension || '-' }}</strong> ·
          {{ parseResult.registered ? '已在继承记录库中' : '尚未继承' }}（外网请求数：{{ parseResult.network_requests }}）
        </span>
      </div>
    </section>

    <!-- Interactive Directory Scanner & Selective Inheritance -->
    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title">分批目录扫描与只读继承工作台</h3>
          <p class="card-desc">单层目录流式读取（每批 100 项，不递归全盘扫库，不改写任何本地 STRM/NFO/海报文件）。</p>
        </div>
      </div>

      <div class="toolbar" style="margin-bottom: 12px">
        <div class="scan-controls">
          <select v-model="scanRoot" class="select" style="min-width: 240px" :disabled="!isAdmin">
            <option value="" disabled>选择已保存的继承根目录</option>
            <option v-for="r in savedRoots" :key="r" :value="r">{{ r }}</option>
          </select>
          <button type="button" class="btn" :disabled="!isAdmin || scanning || !scanRoot" @click="runScan('.', 0)">
            <Search :size="14" /> {{ scanning ? '扫描中…' : '扫描根目录' }}
          </button>
          <button
            v-if="scanDir && scanDir !== '.'"
            type="button"
            class="btn btn-sm"
            :disabled="scanning"
            @click="goUpDir"
          >
            <ArrowLeft :size="14" /> 上一级
          </button>
        </div>

        <div class="page-actions">
          <button
            v-if="readyItems.length > 0"
            type="button"
            class="btn btn-sm"
            :disabled="!isAdmin"
            @click="toggleSelectAllReady"
          >
            <CheckSquare :size="14" /> {{ allReadySelected ? '取消全选' : `全选可继承（${readyItems.length}）` }}
          </button>
          <button
            type="button"
            class="btn btn-sm btn-primary"
            :disabled="!isAdmin || importing || selectedPaths.length === 0"
            @click="importSelected"
          >
            <Import :size="14" /> {{ importing ? '继承中…' : `只读继承已选（${selectedPaths.length}）` }}
          </button>
        </div>
      </div>

      <div v-if="scanRoot" class="field-help mono" style="margin-bottom: 10px">
        当前目录：{{ scanRoot }}/{{ scanDir }}（游标 {{ scanCursor }}）
      </div>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th style="width: 38px"></th>
              <th>名称</th>
              <th>状态</th>
              <th>PickCode</th>
              <th>伴随元数据</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in scanItems" :key="item.path">
              <td>
                <input
                  v-if="item.status === 'ready'"
                  type="checkbox"
                  :checked="selectedPaths.includes(item.path)"
                  :disabled="!isAdmin"
                  @change="toggleItem(item.path)"
                />
              </td>
              <td>
                <div class="name-cell">
                  <Folder v-if="item.directory" :size="15" style="color: var(--accent)" />
                  <span class="mono">{{ item.name }}</span>
                </div>
              </td>
              <td>
                <StatusBadge :tone="scanStatusTone(item.status)" :label="scanStatusLabel(item.status)" />
              </td>
              <td class="mono">{{ item.pick_code || '-' }}</td>
              <td>
                <div class="pill-row">
                  <span v-if="item.nfo" class="chip accent">NFO</span>
                  <span v-for="art in item.artwork || []" :key="art" class="chip">{{ art }}</span>
                  <span v-if="!item.nfo && !(item.artwork && item.artwork.length)" class="field-help">-</span>
                </div>
              </td>
              <td>
                <button
                  v-if="item.directory"
                  type="button"
                  class="btn btn-sm btn-ghost"
                  :disabled="scanning"
                  @click="runScan(item.path, 0)"
                >
                  进入目录
                </button>
              </td>
            </tr>
            <tr v-if="!scanItems.length">
              <td colspan="6">
                <div class="empty-state">
                  <strong>尚未扫描目录或当前目录为空</strong>
                  <span>在上方选择已保存的 STRM 根目录并点击“扫描根目录”。</span>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-if="scanHasMore || scanCursor > 0" class="pagination">
        <span>当前显示游标自 {{ scanCursor }} 起的条目</span>
        <div class="pagination-controls">
          <button type="button" class="btn btn-sm" :disabled="scanning || scanCursor === 0" @click="runScan(scanDir, 0)">
            回到首批
          </button>
          <button
            type="button"
            class="btn btn-sm btn-primary"
            :disabled="scanning || !scanHasMore"
            @click="runScan(scanDir, scanNextCursor)"
          >
            加载下一批
          </button>
        </div>
      </div>
    </section>

    <!-- Inherited Records -->
    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title">已继承的旧 CMS 媒体记录（共 {{ recordsTotal }} 条）</h3>
          <p class="card-desc">仅展示本地路径与 115 PickCode 映射，不泄露原始链接查询参数。</p>
        </div>
        <button type="button" class="btn btn-sm" :disabled="recordsLoading" @click="loadRecords(recordsOffset)">
          <RefreshCw :size="14" :class="{ spin: recordsLoading }" /> 刷新记录
        </button>
      </div>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>本地 STRM 路径</th>
              <th>PickCode</th>
              <th>扩展名</th>
              <th>继承时间</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="rec in records" :key="rec.path">
              <td class="mono" style="word-break: break-all">{{ rec.path }}</td>
              <td class="mono">{{ rec.pick_code }}</td>
              <td class="mono">{{ rec.extension || '-' }}</td>
              <td class="num">{{ formatDateTime(rec.imported_at) }}</td>
            </tr>
            <tr v-if="!records.length">
              <td colspan="4">
                <div class="empty-state">
                  <strong>暂无已继承记录</strong>
                  <span>通过上方扫描工作台勾选 STRM 文件执行只读继承后将在此显示。</span>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-if="recordsTotal > 100" class="pagination">
        <span>第 {{ recordsOffset + 1 }} ~ {{ Math.min(recordsTotal, recordsOffset + records.length) }} / {{ recordsTotal }} 条</span>
        <div class="pagination-controls">
          <button
            type="button"
            class="btn btn-sm"
            :disabled="recordsLoading || recordsOffset === 0"
            @click="loadRecords(Math.max(0, recordsOffset - 100))"
          >
            上一页
          </button>
          <button
            type="button"
            class="btn btn-sm"
            :disabled="recordsLoading || recordsOffset + 100 >= recordsTotal"
            @click="loadRecords(recordsOffset + 100)"
          >
            下一页
          </button>
        </div>
      </div>
    </section>

    <div v-if="!isAdmin" class="callout warn">
      <ShieldAlert :size="16" />
      <span>仅管理员可执行 CMS 配置修改、Cookie 校验与目录扫描继承。</span>
    </div>
  </div>
</template>

<style scoped>
.settings-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.cms-status-grid {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 12px;
}

.cms-stat {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 12px 14px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border-subtle);
  background: var(--bg-inset);
}

.cms-stat > span {
  font-size: 12px;
  color: var(--text-muted);
}

.cms-stat > strong {
  font-size: 18px;
  color: var(--text-primary);
}

.scan-controls {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.name-cell {
  display: inline-flex;
  align-items: center;
  gap: 7px;
}

@media (max-width: 1024px) {
  .cms-status-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>

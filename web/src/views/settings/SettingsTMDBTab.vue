<script setup lang="ts">
import { Check, Database, RefreshCw, Search, ShieldAlert, Trash2, Wifi, X } from 'lucide-vue-next'
import { computed, onMounted, reactive, ref } from 'vue'
import { observabilityApi, settingsApi } from '../../api/endpoints'
import type { RecognitionCacheEntry, RecognitionSettings } from '../../api/types'
import { isAdmin, pushToast, reportError } from '../../stores/app'
import { formatBytes, formatDateTime } from '../../utils/format'

const tmdbToken = ref('')
const hasSavedToken = ref(false)
const clearToken = ref(false)
const savingTMDB = ref(false)
const testingTMDB = ref(false)
const tmdbTestNote = ref('')

const rec = reactive<RecognitionSettings>({
  enabled: true,
  ttl_days: 30,
  max_entries: 5000,
  max_bytes: 67108864,
})
const maxMB = ref(64)
const savingRec = ref(false)
const loading = ref(false)

// Embedded Recognition Cache Explorer (consolidated from old Observability -> 识别缓存)
const cacheItems = ref<RecognitionCacheEntry[]>([])
const cacheTotal = ref(0)
const cacheQuery = ref('')
const cachePage = ref(1)
const cachePageSize = 30
const cacheLoading = ref(false)
const clearCacheDialog = ref(false)
const cacheTotalPages = computed(() => Math.max(1, Math.ceil(cacheTotal.value / cachePageSize)))

async function loadCache() {
  cacheLoading.value = true
  try {
    const res = await observabilityApi.cacheEntries({
      q: cacheQuery.value.trim() || undefined,
      limit: cachePageSize,
      offset: (cachePage.value - 1) * cachePageSize,
    })
    cacheItems.value = res.items || []
    cacheTotal.value = res.total || 0
  } catch (err) {
    reportError(err, '读取识别缓存条目失败')
  } finally {
    cacheLoading.value = false
  }
}

async function deleteCacheEntry(entry: RecognitionCacheEntry) {
  try {
    await observabilityApi.deleteCache(entry.key)
    pushToast(`已删除缓存：${entry.label || entry.key}`, 'ok')
    await loadCache()
  } catch (err) {
    reportError(err, '删除缓存条目失败')
  }
}

async function confirmClearAllCache() {
  try {
    await observabilityApi.deleteCache('all', true)
    clearCacheDialog.value = false
    pushToast('已清空全部 TMDB 识别缓存', 'ok')
    cachePage.value = 1
    await loadCache()
  } catch (err) {
    reportError(err, '清空缓存失败')
  }
}

async function load() {
  loading.value = true
  try {
    const [tRes, rRes] = await Promise.all([settingsApi.getTMDB(), settingsApi.getRecognition()])
    hasSavedToken.value = tRes?.token === '********' || Boolean(tRes?.token)
    tmdbToken.value = ''
    clearToken.value = false
    if (rRes) {
      rec.enabled = Boolean(rRes.enabled)
      rec.ttl_days = rRes.ttl_days || 30
      rec.max_entries = rRes.max_entries || 5000
      rec.max_bytes = rRes.max_bytes || 67108864
      maxMB.value = Math.max(1, Math.round(rec.max_bytes / (1024 * 1024)))
    }
  } catch (err) {
    reportError(err, '读取 TMDB 与识别缓存设置失败')
  } finally {
    loading.value = false
  }
}

async function saveTMDB() {
  savingTMDB.value = true
  try {
    await settingsApi.put('tmdb', {
      token: clearToken.value ? null : tmdbToken.value.trim() || '********',
    })
    pushToast('TMDB Read Access Token 已保存', 'ok')
    await load()
  } catch (err) {
    reportError(err, '保存 TMDB 凭据失败')
  } finally {
    savingTMDB.value = false
  }
}

async function testTMDB() {
  testingTMDB.value = true
  tmdbTestNote.value = ''
  try {
    const res = await settingsApi.testProxy('tmdb')
    tmdbTestNote.value = res.connected
      ? `TMDB 连通正常：HTTP ${res.status}，耗时 ${res.elapsed_ms} ms`
      : `TMDB 连接失败：HTTP ${res.status}（${res.elapsed_ms} ms）`
    pushToast(tmdbTestNote.value, res.connected ? 'ok' : 'danger')
  } catch (err) {
    tmdbTestNote.value = err instanceof Error ? err.message : String(err)
    reportError(err, 'TMDB 连通性测试失败')
  } finally {
    testingTMDB.value = false
  }
}

async function saveRecognition() {
  savingRec.value = true
  try {
    await settingsApi.put('recognition', {
      enabled: rec.enabled,
      ttl_days: Math.max(1, Number(rec.ttl_days) || 30),
      max_entries: Math.max(100, Number(rec.max_entries) || 5000),
      max_bytes: Math.max(1, Number(maxMB.value) || 64) * 1024 * 1024,
    })
    pushToast('TMDB 识别缓存策略已保存', 'ok')
    await load()
  } catch (err) {
    reportError(err, '保存识别缓存配置失败')
  } finally {
    savingRec.value = false
  }
}

onMounted(() => {
  void load()
  void loadCache()
})
</script>

<template>
  <div class="settings-stack">
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">TMDB API 凭据</h2>
          <p class="card-desc">用于影视标题识别、剧集分季检索、二级分类判定及海报/剧照元数据读取。</p>
        </div>
        <div class="page-actions">
          <button type="button" class="btn btn-sm" :disabled="loading" @click="load">
            <RefreshCw :size="14" :class="{ spin: loading }" /> 重新加载
          </button>
          <button type="button" class="btn btn-sm" :disabled="!isAdmin || testingTMDB" @click="testTMDB">
            <Wifi :size="14" /> {{ testingTMDB ? '探测中…' : '测试 TMDB 连通' }}
          </button>
        </div>
      </div>

      <div class="field">
        <label class="field-label" for="tmdb-token">
          API Read Access Token（v4 Bearer Token）
          <span v-if="hasSavedToken && !clearToken" class="chip accent" style="margin-left: 6px">已保存</span>
        </label>
        <div class="input-group">
          <input
            id="tmdb-token"
            v-model="tmdbToken"
            type="password"
            class="input mono"
            :placeholder="hasSavedToken ? '留空保持已保存 Token' : '粘贴以 eyJ... 开头的 TMDB Read Access Token'"
            :disabled="!isAdmin || clearToken"
          />
          <button
            v-if="hasSavedToken"
            type="button"
            class="btn btn-sm"
            :class="clearToken ? 'btn-danger' : ''"
            :disabled="!isAdmin"
            @click="clearToken = !clearToken"
          >
            {{ clearToken ? '将清除旧 Token' : '清除已保存 Token' }}
          </button>
        </div>
        <span class="field-help">如网络环境需要通过代理访问 TMDB，请在“代理与日志”页面勾选 TMDB 走代理。</span>
      </div>

      <div v-if="tmdbTestNote" class="callout" style="margin-top: 12px">
        <span>{{ tmdbTestNote }}</span>
      </div>

      <div class="toolbar" style="margin-top: 16px; justify-content: flex-end">
        <button type="button" class="btn btn-primary" :disabled="!isAdmin || savingTMDB" @click="saveTMDB">
          <Check :size="15" /> {{ savingTMDB ? '保存中…' : '保存 TMDB 凭据' }}
        </button>
      </div>
    </section>

    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title">识别元数据缓存策略</h3>
          <p class="card-desc">控制本地 SQLite 识别缓存的保留周期与容量上限，减少重复请求 TMDB API。</p>
        </div>
      </div>

      <div class="switch-row" style="margin-bottom: 14px">
        <div class="switch-copy">
          <strong>启用本地识别结果缓存</strong>
          <small>命中缓存时可直接复用作品详情与季集列表，加速批量整理。</small>
        </div>
        <button
          type="button"
          class="switch"
          :class="{ on: rec.enabled }"
          role="switch"
          :aria-checked="rec.enabled"
          :disabled="!isAdmin"
          @click="rec.enabled = !rec.enabled"
        />
      </div>

      <div class="form-grid form-grid-3">
        <div class="field">
          <label class="field-label" for="rec-ttl">缓存有效期（天）</label>
          <input
            id="rec-ttl"
            v-model.number="rec.ttl_days"
            type="number"
            min="1"
            max="365"
            class="input num"
            :disabled="!isAdmin || !rec.enabled"
          />
        </div>
        <div class="field">
          <label class="field-label" for="rec-entries">最大条目数</label>
          <input
            id="rec-entries"
            v-model.number="rec.max_entries"
            type="number"
            min="100"
            max="200000"
            class="input num"
            :disabled="!isAdmin || !rec.enabled"
          />
        </div>
        <div class="field">
          <label class="field-label" for="rec-mb">最大占用空间（MB）</label>
          <input
            id="rec-mb"
            v-model.number="maxMB"
            type="number"
            min="1"
            max="2048"
            class="input num"
            :disabled="!isAdmin || !rec.enabled"
          />
        </div>
      </div>

      <div class="toolbar" style="margin-top: 16px; justify-content: flex-end">
        <button type="button" class="btn btn-primary" :disabled="!isAdmin || savingRec" @click="saveRecognition">
          <Check :size="15" /> {{ savingRec ? '保存中…' : '保存缓存策略' }}
        </button>
      </div>
    </section>

    <!-- Embedded Recognition Cache Entries Table -->
    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title" style="display: inline-flex; align-items: center; gap: 6px">
            <Database :size="15" /> 已缓存识别条目（共 {{ cacheTotal }} 条）
          </h3>
          <p class="card-desc">检索、单条删除或一键清空本地 TMDB 作品/季集缓存，改完策略可直接在同屏清理生效。</p>
        </div>
        <div class="page-actions">
          <label class="search-box" style="max-width: 240px">
            <Search :size="13" />
            <input v-model="cacheQuery" class="input" placeholder="搜索片名或缓存键…" @keyup.enter="cachePage = 1; loadCache()" />
          </label>
          <button type="button" class="btn btn-sm" :disabled="cacheLoading" @click="loadCache">
            <RefreshCw :size="13" :class="{ spin: cacheLoading }" /> 刷新
          </button>
          <button type="button" class="btn btn-danger btn-sm" :disabled="!isAdmin || !cacheTotal" @click="clearCacheDialog = true">
            <Trash2 :size="13" /> 清空全部
          </button>
        </div>
      </div>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>条目名称</th>
              <th>类型</th>
              <th>命中</th>
              <th>大小</th>
              <th>到期时间</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="entry in cacheItems" :key="entry.key">
              <td>
                <strong>{{ entry.label || entry.key }}</strong>
                <div class="field-help mono">{{ entry.key }}</div>
              </td>
              <td><span class="chip">{{ entry.kind }}</span></td>
              <td class="num">{{ entry.hits }}</td>
              <td class="num">{{ formatBytes(entry.bytes) }}</td>
              <td class="num">{{ formatDateTime(entry.expires_at) }}</td>
              <td>
                <button type="button" class="btn btn-danger btn-sm" :disabled="!isAdmin" @click="deleteCacheEntry(entry)">
                  <Trash2 :size="13" /> 删除
                </button>
              </td>
            </tr>
          </tbody>
        </table>
        <div v-if="!cacheItems.length && !cacheLoading" class="empty-state"><strong>暂无识别缓存</strong></div>
      </div>

      <div v-if="cacheTotal > cachePageSize" class="pagination" style="margin-top: 10px">
        <span class="num">第 {{ cachePage }} / {{ cacheTotalPages }} 页</span>
        <div class="pagination-controls">
          <button type="button" class="btn btn-sm" :disabled="cachePage <= 1" @click="cachePage--; loadCache()">上一页</button>
          <button type="button" class="btn btn-sm" :disabled="cachePage >= cacheTotalPages" @click="cachePage++; loadCache()">下一页</button>
        </div>
      </div>

      <div v-if="clearCacheDialog" class="modal-backdrop" @click.self="clearCacheDialog = false">
        <div class="modal-panel narrow" role="dialog" aria-modal="true" aria-label="确认清空缓存">
          <div class="modal-header">
            <div>
              <span class="page-kicker">CLEAR CACHE</span>
              <h2 class="card-title">确认清空全部识别缓存？</h2>
            </div>
            <button type="button" class="btn btn-ghost btn-icon" @click="clearCacheDialog = false"><X :size="16" /></button>
          </div>
          <div class="modal-body">
            <p class="field-help">清空后，后续整理和 TMDB 预览会重新向 TMDB 请求最新元数据，不影响已落盘的媒体与 NFO。</p>
          </div>
          <div class="modal-footer">
            <button type="button" class="btn" @click="clearCacheDialog = false">取消</button>
            <button type="button" class="btn btn-danger-solid" @click="confirmClearAllCache">确认清空</button>
          </div>
        </div>
      </div>
    </section>

    <div v-if="!isAdmin" class="callout warn">
      <ShieldAlert :size="16" />
      <span>仅管理员可修改 TMDB 凭据与识别缓存参数。</span>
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

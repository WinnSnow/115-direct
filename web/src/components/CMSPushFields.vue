<script setup lang="ts">
import { RefreshCw } from 'lucide-vue-next'
import { ref, watch } from 'vue'
import { rssApi } from '../api/endpoints'
import type { CMSJellyfinHealth, CMSPushHealth } from '../api/types'
import type { useCMSForm } from '../composables/useCMSForm'
import { reportError } from '../stores/app'

const props = defineProps<{
  cms: ReturnType<typeof useCMSForm>
  disabled: boolean
  compact?: boolean
}>()
const { form, saved, payload } = props.cms
const checking = ref(false)
const testingJF = ref(false)
const health = ref<CMSPushHealth>()
const jfHealth = ref<CMSJellyfinHealth>()
watch(form, () => { health.value = jfHealth.value = undefined })

async function checkCMS() {
  checking.value = true
  try {
    const p = payload()
    health.value = await rssApi.checkCMS({
      mode: p.cms_mode, url: p.cms_url, token: p.cms_token,
      forward_url: p.cms_forward_url, wecom_corp_id: p.cms_wecom_corp_id,
      wecom_token: p.cms_wecom_token, wecom_aes_key: p.cms_wecom_aes_key,
    })
  } catch (err) {
    reportError(err, '测试 CMS 连接失败')
  } finally {
    checking.value = false
  }
}

async function checkJellyfin() {
  testingJF.value = true
  try {
    const p = payload()
    jfHealth.value = await rssApi.checkCMSJellyfin({ url: p.cms_jellyfin_url, api_key: p.cms_jellyfin_api_key })
  } catch (err) {
    reportError(err, '测试目标 Jellyfin 失败')
  } finally {
    testingJF.value = false
  }
}
</script>

<template>
  <div class="cms-fields" :class="{ compact }">
    <div class="switch-row">
      <div class="switch-copy">
        <strong>启用 CMS 推送</strong>
        <small>允许一键转存到 CMS 和订阅投递。订阅的「仅 115 / 双端同步 / 仅 CMS」在每条订阅中选择。</small>
      </div>
      <button type="button" class="switch" role="switch" aria-label="启用 CMS 推送" :class="{ on: form.cms_enabled }"
        :aria-checked="form.cms_enabled" :disabled="disabled" @click="form.cms_enabled = !form.cms_enabled" />
    </div>
    <div class="switch-row">
      <div class="switch-copy">
        <strong>手动任务入库后自动同步</strong>
        <small>包括搜索后提交的转存、qB 下载、离线下载和本地上传。只搜索不发送，开启后不补发历史文件。</small>
      </div>
      <button type="button" class="switch" role="switch" aria-label="手动任务入库后自动同步"
        :class="{ on: form.cms_enabled && form.cms_auto_sync_enabled }"
        :aria-checked="form.cms_enabled && form.cms_auto_sync_enabled" :disabled="disabled || !form.cms_enabled"
        @click="form.cms_auto_sync_enabled = !form.cms_auto_sync_enabled" />
    </div>
    <p class="field-help">
      入库后先核对目标 Jellyfin。有效的 115 原分享会整条转发；没有有效原链时，只把缺失文件打包成 1 天有效的分享，由 CMS 自行转存。qB 会等整批整理完成再按作品发送。
    </p>

    <div class="cms-section">
      <strong>CMS 接收端</strong>
      <div class="sub-seg-bar" role="group" aria-label="推送方式">
        <button type="button" class="sub-seg-btn" :class="{ active: form.cms_mode === 'wecom_forward' }"
          :aria-pressed="form.cms_mode === 'wecom_forward'" :disabled="disabled" @click="form.cms_mode = 'wecom_forward'">企微加密转发</button>
        <button type="button" class="sub-seg-btn" :class="{ active: form.cms_mode === 'open_api' }"
          :aria-pressed="form.cms_mode === 'open_api'" :disabled="disabled" @click="form.cms_mode = 'open_api'">Open API</button>
      </div>
      <button type="button" class="btn btn-sm test" :disabled="disabled || checking" @click="checkCMS">
        <RefreshCw :size="13" :class="{ spin: checking }" /> {{ checking ? '测试中…' : '测试 CMS' }}
      </button>
    </div>
    <p v-if="health" role="status" class="field-help" :class="health.ok ? 'ok' : 'error'">
      {{ health.ok ? health.message : health.error }}
    </p>
    <div v-if="form.cms_mode === 'wecom_forward'" class="form-grid">
      <label class="field">
        <span class="field-label">CMS 企微转发地址</span>
        <input v-model="form.cms_forward_url" class="input mono" placeholder="http://cms:9527/api/wx/message?source=wx" :disabled="disabled" />
      </label>
      <label class="field">
        <span class="field-label">企业微信 CorpID</span>
        <input v-model="form.cms_wecom_corp_id" class="input mono" placeholder="WECOM_CORP_ID" :disabled="disabled" />
      </label>
      <label class="field">
        <span class="field-label">企微签名 Token <span v-if="saved.wecomToken" class="chip accent">已保存</span></span>
        <input v-model="form.cms_wecom_token" type="password" autocomplete="new-password" class="input mono"
          :placeholder="saved.wecomToken ? '留空保留原 Token' : 'WECOM_TOKEN'" :disabled="disabled" />
      </label>
      <label class="field">
        <span class="field-label">企微 EncodingAESKey <span v-if="saved.aes" class="chip accent">已保存</span></span>
        <input v-model="form.cms_wecom_aes_key" type="password" autocomplete="new-password" class="input mono"
          :placeholder="saved.aes ? '留空保留原密钥' : '43 位 EncodingAESKey'" :disabled="disabled" />
      </label>
    </div>
    <div v-else class="form-grid">
      <label class="field">
        <span class="field-label">CMS 服务地址</span>
        <input v-model="form.cms_url" class="input mono" placeholder="http://cms:9527" :disabled="disabled" />
      </label>
      <label class="field">
        <span class="field-label">CMS API Token <span v-if="saved.token" class="chip accent">已保存</span></span>
        <input v-model="form.cms_token" type="password" autocomplete="new-password" class="input mono"
          :placeholder="saved.token ? '留空保留原 Token' : 'CMS_API_TOKEN'" :disabled="disabled" />
      </label>
    </div>

    <div class="cms-section">
      <strong>目标 Jellyfin</strong>
      <span class="field-help">用于核对缺集和确认入库</span>
      <button type="button" class="btn btn-sm test" :disabled="disabled || testingJF" @click="checkJellyfin">
        <RefreshCw :size="13" :class="{ spin: testingJF }" /> {{ testingJF ? '测试中…' : '测试 Jellyfin' }}
      </button>
    </div>
    <p v-if="jfHealth" role="status" class="field-help" :class="jfHealth.ok ? 'ok' : 'error'">
      {{ jfHealth.ok ? jfHealth.message : jfHealth.error }}
    </p>
    <div class="form-grid">
      <label class="field">
        <span class="field-label">CMS 目标 Jellyfin 地址</span>
        <input v-model="form.cms_jellyfin_url" class="input mono" placeholder="http://jellyfin:8096" :disabled="disabled" />
      </label>
      <label class="field">
        <span class="field-label">Jellyfin API Key <span v-if="saved.jellyfin" class="chip accent">已保存</span></span>
        <input v-model="form.cms_jellyfin_api_key" type="password" autocomplete="new-password" class="input mono"
          :placeholder="saved.jellyfin ? '留空保留原 API Key' : '在目标 Jellyfin 控制台创建 API Key'" :disabled="disabled" />
      </label>
    </div>
  </div>
</template>

<style scoped>
.cms-fields { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; min-width: 0; }
.cms-section { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 14px; border-top: 1px solid var(--border-subtle); padding-top: 14px; font-size: 14px; }
.test { margin-left: auto; }
.switch-copy small { line-height: 1.55; }
.field-help { margin: 0; overflow-wrap: anywhere; }
.ok { color: var(--status-ok); }
.error { color: var(--status-danger); }
.compact .form-grid { grid-template-columns: minmax(0, 1fr); gap: 10px; }
.compact .switch-row { padding: 10px; }
@media (max-width: 580px) {
  .cms-section .sub-seg-bar { order: 1; width: 100%; }
  .cms-section .field-help { order: 1; flex-basis: 100%; }
  .switch-row { padding: 10px 12px; }
}
</style>

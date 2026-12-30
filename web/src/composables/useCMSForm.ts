import { reactive } from 'vue'
import type { CMSSyncConfig, RSSExternalSourcesConfig } from '../api/types'

// One form and one mask/merge rule for Settings and the RSS sources drawer.
export function useCMSForm() {
  const form = reactive<CMSSyncConfig>({
    cms_enabled: false,
    cms_auto_sync_enabled: false,
    cms_mode: 'wecom_forward',
    cms_url: '',
    cms_token: '',
    cms_forward_url: '',
    cms_wecom_corp_id: '',
    cms_wecom_token: '',
    cms_wecom_aes_key: '',
    cms_jellyfin_url: '',
    cms_jellyfin_api_key: '',
  })
  const saved = reactive({ token: false, wecomToken: false, aes: false, jellyfin: false })

  function apply(cfg: RSSExternalSourcesConfig) {
    form.cms_enabled = Boolean(cfg.cms_enabled)
    form.cms_auto_sync_enabled = Boolean(cfg.cms_auto_sync_enabled)
    form.cms_mode = cfg.cms_mode || (cfg.cms_url && !cfg.cms_forward_url ? 'open_api' : 'wecom_forward')
    form.cms_url = cfg.cms_url || ''
    form.cms_forward_url = cfg.cms_forward_url || ''
    form.cms_wecom_corp_id = cfg.cms_wecom_corp_id || ''
    form.cms_jellyfin_url = cfg.cms_jellyfin_url || ''
    saved.token = Boolean(cfg.cms_token)
    saved.wecomToken = Boolean(cfg.cms_wecom_token)
    saved.aes = Boolean(cfg.cms_wecom_aes_key)
    saved.jellyfin = Boolean(cfg.cms_jellyfin_api_key)
    form.cms_token = form.cms_wecom_token = form.cms_wecom_aes_key = form.cms_jellyfin_api_key = ''
  }

  function secret(input: string, stored: boolean) {
    return input.trim() || (stored ? '********' : '')
  }

  function payload(): CMSSyncConfig {
    return {
      ...form,
      cms_url: form.cms_url.trim(),
      cms_token: secret(form.cms_token, saved.token),
      cms_forward_url: form.cms_forward_url.trim(),
      cms_wecom_corp_id: form.cms_wecom_corp_id.trim(),
      cms_wecom_token: secret(form.cms_wecom_token, saved.wecomToken),
      cms_wecom_aes_key: secret(form.cms_wecom_aes_key, saved.aes),
      cms_jellyfin_url: form.cms_jellyfin_url.trim(),
      cms_jellyfin_api_key: secret(form.cms_jellyfin_api_key, saved.jellyfin),
    }
  }

  return { form, saved, apply, payload }
}

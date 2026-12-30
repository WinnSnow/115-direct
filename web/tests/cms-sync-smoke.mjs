import assert from 'node:assert/strict'
import { mkdir } from 'node:fs/promises'

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || 'playwright')
const base = process.env.BASE_URL || 'http://127.0.0.1:5173'
const out = process.env.SCREENSHOT_DIR
if (out) await mkdir(out, { recursive: true })
const browser = await chromium.launch({
  headless: true, executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH, args: ['--no-sandbox'],
})
try {
  for (const width of [1440, 390, 768]) {
    const page = await browser.newPage({ viewport: { width, height: 970 }, reducedMotion: 'reduce' })
    page.setDefaultTimeout(8000)
    const errors = [], writes = []
    page.on('pageerror', e => errors.push(e.message))
    await page.addInitScript(dark => localStorage.setItem('direct-frost-theme', dark ? 'dark' : 'light'), width === 390)
    let cfg = {
      cms_enabled: true, cms_auto_sync_enabled: true, cms_mode: 'wecom_forward',
      cms_forward_url: 'http://cms.example.test:9527/api/wx/message?source=wx',
      cms_wecom_corp_id: 'wwexample', cms_wecom_token: '********', cms_wecom_aes_key: '********',
      cms_jellyfin_url: 'http://jf.example.test:8096', cms_jellyfin_api_key: '********',
      custom_feeds: [], tg_channels: ['channel'], ad_block_words: [], pansou_enabled: false,
    }
    const tasks = ['snapshot', 'submitted', 'transferred', 'indexed', 'failed', 'unconfirmed'].map((status, i) => ({
      id: 'sync-' + i, source: 'qb', title: '示例剧集 S01E0' + (i + 1), status, file_count: 1, attempts: 0,
      message: ['正在生成 115 文件快照', '等待转存回执', '目标媒体库尚未收录', '已确认目标媒体库收录', '快照未就绪', '核验超时'][i],
      updated_at: '2026-12-23T05:59:41Z',
    }))
    // Never let this smoke test contact real APIs, create shares or change settings.
    await page.route('**/*', async route => {
      const req = route.request(), u = new URL(req.url()), p = u.pathname
      if (u.origin !== new URL(base).origin) return route.abort()
      if (req.method() === 'GET' && (req.isNavigationRequest() || p.startsWith('/assets/')) && !p.startsWith('/api/')) return route.continue()
      if (!p.startsWith('/api/v1/')) return route.abort()
      let json = { items: [] }
      if (req.method() !== 'GET') writes.push({ p, payload: req.postDataJSON(), csrf: req.headers()['x-csrf-token'] })
      if (p === '/api/v1/session') json = { authenticated: true, role: 'admin', csrf: 'fixture' }
      if (p === '/api/v1/dashboard') json = { stats: {}, cookie_ok: true }
      if (p === '/api/v1/rss/sources') json = { sources: [], external: cfg }
      if (p === '/api/v1/rss/config') json = cfg
      if (p === '/api/v1/rss/cms/config') json = cfg = { ...cfg, ...req.postDataJSON() }
      if (p === '/api/v1/rss/cms/check') json = { ok: true, message: 'CMS 测试通过' }
      if (p === '/api/v1/rss/cms/jellyfin/check') json = { ok: true, message: 'Jellyfin 测试通过' }
      if (p === '/api/v1/rss/cms/sync') json = { items: tasks, total: tasks.length, offset: 0 }
      if (p === '/api/v1/rss/cms/sync/legacy-qb') {
        json = { items: [{ hash: 'old-qb', title: '历史剧集 S01 4K WEB-DL '.repeat(5), file_count: 7, created_at: '2026-12-23T04:00:00Z' }] }
        if (req.method() === 'POST') {
          json = req.postDataJSON().confirm
            ? { title: '历史剧集 S01E01-E06', file_count: 6, message: '补发已排队', queued: true }
            : { title: '历史剧集 S01E01-E06', file_count: 6, message: '可补发 6 个文件', confirm: 'checked', queued: false }
        }
      }
      if (p.endsWith('/retry')) json = { ok: true }
      await route.fulfill({ json })
    })
    const button = name => page.getByRole('button', { name, exact: true })
    const toggle = name => page.getByRole('switch', { name, exact: true })
    const auto = toggle('手动任务入库后自动同步')
    async function layout(phase) {
      const size = await page.evaluate(() => [document.documentElement.scrollWidth, innerWidth])
      assert.equal(size[0], size[1], phase + ': horizontal overflow at ' + width)
      if (out) await page.screenshot({ path: out + '/cms-sync-' + phase + '-' + width + '.png', fullPage: true })
    }

    await page.goto(base + '/settings/pan')
    await page.getByRole('tab', { name: 'CMS 自动同步', exact: true }).click()
    await page.getByText('手动任务自动同步已开启', { exact: true }).waitFor()
    assert.equal(new URL(page.url()).pathname, '/settings/cms-sync')
    assert.equal(await auto.getAttribute('aria-checked'), 'true')
    assert.deepEqual(await page.locator('.cms-fields input[type=password]').evaluateAll(xs => xs.map(x => x.value)), ['', '', ''])
    await layout('config')
    assert.equal(writes.length, 0)
    await button('测试 CMS').click()
    await page.getByText('CMS 测试通过', { exact: true }).waitFor()
    await button('测试 Jellyfin').click()
    await page.getByText('Jellyfin 测试通过', { exact: true }).waitFor()
    await toggle('启用 CMS 推送').click()
    assert.ok(await auto.isDisabled())
    await toggle('启用 CMS 推送').click()
    await button('Open API').click()
    await page.getByText('CMS 服务地址', { exact: true }).waitFor()
    await button('企微加密转发').click()
    await auto.click()
    await button('保存 CMS 同步设置').click()
    await page.getByText('手动任务自动同步已关闭', { exact: true }).waitFor()
    const save = writes.at(-1)
    assert.equal(save.p, '/api/v1/rss/cms/config')
    assert.equal(save.payload.cms_enabled, true)
    assert.equal(save.payload.cms_auto_sync_enabled, false)
    assert.equal(save.payload.cms_wecom_token, '********')
    assert.equal(save.payload.cms_wecom_aes_key, '********')
    assert.equal(save.payload.cms_jellyfin_api_key, '********')
    assert.ok(Object.keys(save.payload).every(k => k.startsWith('cms_')))
    await auto.click()
    await button('保存 CMS 同步设置').click()
    await page.getByText('手动任务自动同步已开启', { exact: true }).waitFor()
    await button('同步记录').click()
    await button('重试').waitFor()
    for (const label of ['已发送', 'CMS 已转存', 'Jellyfin 已入库']) await page.getByText(label, { exact: true }).waitFor()
    await layout('history')
    const count = writes.length
    page.once('dialog', d => d.dismiss())
    await button('核对后补发').click()
    assert.equal(writes.length, count)
    page.once('dialog', d => d.accept())
    await button('重试').click()
    await page.getByText(/已安排重试/).waitFor()
    assert.equal(writes.at(-1).p, '/api/v1/rss/cms/sync/sync-4/retry')
    await button('仅重新核验').click()
    await page.getByText(/已安排重新核验/).waitFor()
    assert.equal(writes.at(-1).payload.resend, false)
    page.once('dialog', d => d.accept())
    await Promise.all([page.waitForResponse(res => res.url().endsWith('/sync-5/retry')), button('核对后补发').click()])
    assert.equal(writes.at(-1).payload.resend, true)
    await page.getByText('补发历史 qB 任务', { exact: true }).click()
    await page.getByLabel('历史 qB 任务').selectOption('old-qb')
    await button('核对缺集').click()
    await button('确认补发').waitFor()
    assert.deepEqual(writes.at(-1).payload, { hash: 'old-qb' })
    await layout('preview')
    const before = writes.length
    page.once('dialog', d => d.dismiss())
    await button('确认补发').click()
    assert.equal(writes.length, before)
    page.once('dialog', d => d.accept())
    await button('确认补发').click()
    await page.getByText(/补发已排队/).waitFor()
    assert.deepEqual(writes.at(-1).payload, { hash: 'old-qb', confirm: 'checked' })
    assert.ok(writes.every(x => x.csrf === 'fixture'))
    assert.ok(!writes.some(x => x.p.endsWith('/cms/push') || x.p.includes('/115/share/')))
    await page.goto(base + '/settings/cms')
    await page.getByRole('heading', { name: 'CMS 兼容与无损迁移总览' }).waitFor()
    await button('CMS 自动同步与记录').click()
    await auto.waitFor()
    await page.goto(base + '/ingest/subscriptions')
    await page.getByRole('button', { name: /外部源/ }).first().click()
    await page.getByRole('tab', { name: 'CMS 推送' }).click()
    await auto.waitFor()
    assert.equal(await auto.getAttribute('aria-checked'), 'true')
    await layout('drawer')
    await button('同步记录与重试').click()
    await button('重试').waitFor()
    assert.deepEqual(errors, [])
    await page.close()
    console.log('CMS sync settings, masks, retries, and both legacy entries passed at width', width)
  }
} finally {
  await browser.close()
}

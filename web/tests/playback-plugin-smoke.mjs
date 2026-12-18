import assert from 'node:assert/strict'
import { mkdir } from 'node:fs/promises'

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || 'playwright')
const base = process.env.BASE_URL || 'http://127.0.0.1:29527'
const output = process.env.SCREENSHOT_DIR || '/tmp/115-direct-plugin-screenshots'
await mkdir(output, { recursive: true })
const browser = await chromium.launch({ executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH, headless: true, args: ['--no-sandbox'] })
const root = '/api/v1/jellyfin/playback-plugin'
const url = base + '/settings/jellyfin?panel=probes'
const now = new Date().toISOString()
try {
  for (const width of [1440, 390]) {
    const page = await browser.newPage({ viewport: { width, height: 1040 } })
    page.setDefaultTimeout(12000)
    const errors = [], writes = []
    let admin = true, offline = false
    const settings = { initial_probe_bytes: 5000000, initial_analyze_seconds: 5, initial_timeout_seconds: 12,
      extended_probe_bytes: 20000000, extended_analyze_seconds: 10, extended_timeout_seconds: 20,
      metadata_max_age_hours: 24, probe_failure_cooldown_seconds: 60 }
    const items = [
      { id: 'a'.repeat(32), title: '春日来信 · S01E03 第三集', status: 'cooling', failed_utc: now, reason: 'no_streams_or_format', initial_reason: 'no_streams_or_format', gateway_dns: 'TryAgain', retry_after_seconds: 48, source: 'A01740001402', elapsed_ms: 89.2, error_type: 'FfmpegException' },
      { id: 'b'.repeat(32), title: '群山之间 (2026) 2160p', status: 'failed', failed_utc: now, reason: 'no_streams_or_format', initial_reason: 'missing_duration', gateway_status: 403, gateway_stage: 'backend_origin_mismatch', retry_after_seconds: 0, elapsed_ms: 114 },
      { id: 'c'.repeat(32), title: '踏浪而行 · S02E01 归来', status: 'cached', refreshed_utc: now, retry_after_seconds: 0 },
    ]
    page.on('pageerror', e => errors.push(e.message))
    await page.route('**/api/v1/**', async route => {
      const req = route.request()
      const { pathname, searchParams } = new URL(req.url())
      let json = { items: [] }
      if (pathname === '/api/v1/session') json = { authenticated: true, role: admin ? 'admin' : 'viewer', csrf: 'fixture' }
      if (pathname === root) {
        assert.ok(admin)
        const rows = items.filter(row => ({ failed: row.failed_utc, cached: row.status === 'cached', cooling: row.status === 'cooling', all: true })[searchParams.get('filter')] && row.title.includes(searchParams.get('q')))
        json = offline ? { online: false, version: '0.1.1.0', reason: 'upgrade_required' } : {
          online: true, enabled: true, version: '0.2.0.0', settings,
          today: { date: now.slice(0, 10), since: now, time_zone: 'Asia/Shanghai', probes: 28, reuses: 187, refreshes: 23, skipped: 68, failures: 4, hit_rate: 89.05, average_ms: 716.35 },
          media: { items: rows, total: rows.length, failed: items.filter(x => x.failed_utc).length, cooling: items.filter(x => x.status === 'cooling').length, cached: items.filter(x => x.status === 'cached').length },
        }
      } else if (pathname.startsWith(root+'/')) {
        assert.equal(req.headers()['x-csrf-token'], 'fixture')
        writes.push(pathname)
        if (pathname.endsWith('/connectivity')) {
          json = { jellyfin: { target: 'http://jellyfin:8096', ok: true, http_status: 200, elapsed_ms: 8 },
            gateways: [{ target: 'http://direct:9096', ok: false, reason: 'dns_failure', elapsed_ms: 39 }] }
        } else if (pathname.endsWith('/settings')) {
          assert.equal(req.method(), 'PUT')
          Object.assign(settings, req.postDataJSON())
          json = settings
        } else {
          const clear = pathname.endsWith('/clear')
          const idx = items.findIndex(it => pathname.includes(it.id))
          assert.ok(idx >= 0)
          items[idx] = { id: items[idx].id, title: items[idx].title, status: clear ? 'pending' : 'cached', retry_after_seconds: 0, refreshed_utc: clear ? null : now }
          json = { ok: true, state: clear ? 'cleared' : 'refreshed' }
        }
      }
      await route.fulfill({ json })
    })
    await page.goto(url)
    const panel = page.locator('.probe-stack')
    const records = panel.getByRole('article')
    await panel.getByText('89.05%').waitFor()
    await panel.getByText(/网关域名解析异常/).waitFor()
    await panel.getByText(/网关 HTTP 403 · 来源与 Jellyfin 地址不匹配/).waitFor()
    const cooldown = records.getByText(/冷却 \d+ 秒/)
    const countdown = await cooldown.innerText()
    await page.waitForFunction(prev => !document.body.innerText.includes(prev), countdown)
    await panel.getByText('双向检测').click()
    await panel.getByText('域名解析失败', { exact: true }).waitFor()
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1))
    await page.screenshot({ path: `${output}/probe-${width}.png`, fullPage: true })
    await panel.getByRole('button', { name: /^冷却中/ }).click()
    await records.nth(1).waitFor({ state: 'detached' })
    await records.getByText('重新探测').click()
    await panel.getByText('当前没有冷却中的媒体').waitFor()
    await panel.getByText('全部记录').click()
    const search = panel.getByLabel('搜索探测记录')
    await search.fill('踏浪')
    await search.press('Enter')
    await records.nth(1).waitFor({ state: 'detached' })
    page.once('dialog', dialog => dialog.dismiss())
    await records.getByText('清缓存').click()
    assert.equal(writes.length,2)
    page.once('dialog', dialog => dialog.accept())
    await records.getByText('清缓存').click()
    await panel.getByText('下次播放将重新探测').waitFor()
    await panel.getByText('探测参数', { exact: true }).click()
    await panel.getByLabel('小采样大小').fill('25000000')
    await panel.getByText('扩大采样大小应大于或等于小采样大小').waitFor()
    assert.ok(await panel.getByText('保存并生效').isDisabled())
    await panel.getByLabel('小采样大小').fill('4000000')
    await panel.getByLabel('媒体信息有效期').fill('48')
    await panel.getByRole('button', { name: '刷新', exact: true }).click()
    await page.screenshot({ path: `${output}/probe-form-${width}.png`, fullPage: true })
    await panel.getByText('保存并生效').click()
    await panel.getByText('保存并生效').waitFor({ state: 'hidden' })
    assert.equal(settings.initial_probe_bytes,4000000)
    assert.equal(settings.metadata_max_age_hours,48)
    offline = true
    await panel.getByRole('button', { name: '刷新', exact: true }).click()
    await panel.getByText(/当前版本缺少管理接口/).waitFor()
    assert.equal(await records.count(),0)
    admin = false
    await page.reload()
    await page.getByText('Jellyfin / Emby 服务连接').waitFor()
    assert.equal(await panel.count(),0)
    assert.deepEqual(errors,[])
    console.log('PASS', width, 'status, filtering, countdown, probe, clear/cancel, settings, connectivity, old plugin, permissions')
    await page.close()
  }
} finally {
  await browser.close()
}

import assert from 'node:assert/strict'
import { mkdir } from 'node:fs/promises'

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || 'playwright')
const base = process.env.BASE_URL || 'http://127.0.0.1:29527'
const output = process.env.SCREENSHOT_DIR || '/tmp/115-direct-rss-screenshots'
await mkdir(output, { recursive: true })
const browser = await chromium.launch({
  executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH,
  headless: true,
  args: ['--no-sandbox'],
})
const sources = [
  ['pansou', 'PanSou 盘搜'], ['tg', 'TG 公开频道'], ['mikan', '蜜柑计划 Mikan'],
  ['acgnx', 'AcgnX 末日动漫'], ['nyaa', 'Nyaa'], ['bt4g', 'BT4G 全网磁力'],
  ['dmhy', '动漫花园 DMHY'], ['comicat', '漫猫 Comicat'], ['eztv', 'EZTV 美剧'], ['yts', 'YTS 电影'],
  ['rss:jackett', 'Jackett 全站搜索'],
].map(([id, name], i) => ({ id, name, default_enabled: i < 6 || id.startsWith('rss:') }))
const original = sources.slice(0, 6).map(s => s.id)
const sub = {
  id: 'rss-1', name: '塔尔萨之王 · 4K', query: '塔尔萨之王', sources: original, enabled: true,
  min_resolution: 2160, interval_minutes: 60, smart_schedule: true, tmdb_kind: 'tv', tmdb_id: 153312,
  progress: { lifecycle: 'subscribing', organized_episodes: 38, total_episodes: 39, organized_summary: 'S04 E01-E09' },
  schedule: { mode: 'smart_window', reason: '播映窗口积极追新（S04 E10）· 每 1 小时巡检' },
}
const path = '/api/v1/rss/subscriptions'
try {
  for (const viewport of [{ width: 1440, height: 960 }, { width: 390, height: 844 }]) {
    const page = await browser.newPage({ viewport })
    page.setDefaultTimeout(7000)
    const errors = [], writes = []
    let current = { ...sub }, failNext = false, role = 'admin'
    page.on('pageerror', e => errors.push(e.message))
    await page.route('**/api/v1/**', async route => {
      const req = route.request()
      const url = new URL(req.url()).pathname
      let json = { items: [] }
      if (url === '/api/v1/session') json = { authenticated: true, role, csrf: 'fixture' }
      if (url === '/api/v1/rss/sources') json = { sources }
      if (url === path) json = { items: [current] }
      if (req.method() !== 'GET') {
        const data = req.postDataJSON()
        writes.push([req.method(), url, data])
        if (req.method() === 'PUT' && url === path + '/rss-1') {
          if (failNext) {
            failNext = false
            return route.fulfill({ status: 400, json: { error: { message: '保存失败，请重试' } } })
          }
          current = { ...current, sources: data.sources }
          json = { item: current }
        } else if (url === path + '/rss-1/check') json = { submitted: 0 }
      }
      await route.fulfill({ json })
    })
    await page.goto(base + '/ingest/subscriptions')
    const card = page.locator('.poster-card')
    const open = card.getByRole('button', { name: /检索源/ })
    const modal = page.getByRole('dialog', { name: '订阅检索源' })
    const jackett = modal.getByLabel('Jackett 全站搜索')
    const follow = modal.getByLabel(/跟随默认检索源/)
    const save = modal.getByRole('button', { name: '保存检索源' })
    await open.waitFor()
    await open.evaluate(el => el.scrollIntoView({ block: 'center' }))
    await page.screenshot({ path: output + '/sources-' + viewport.width + '.png' })
    await open.click()
    assert.equal(await jackett.isChecked(), false)
    assert.equal(await modal.getByRole('checkbox', { checked: true }).count(), 6)
    await jackett.check()
    await page.screenshot({ path: output + '/picker-' + viewport.width + '.png' })
    await page.keyboard.press('Escape')
    await modal.waitFor({ state: 'hidden' })
    assert.deepEqual(writes, [])
    await open.click()
    assert.equal(await jackett.isChecked(), false)
    const checked = await modal.getByRole('checkbox', { checked: true }).all()
    for (const box of checked.reverse()) await box.uncheck()
    assert.ok(await save.isDisabled())
    await modal.getByRole('button', { name: '取消' }).click()
    await open.click()
    await jackett.check()
    failNext = true
    await save.click()
    await modal.getByText('保存失败，请重试').waitFor()
    assert.ok(await jackett.isChecked())
    await save.click()
    await modal.waitFor({ state: 'hidden' })
    const update = ['PUT', path + '/rss-1', { sources: [...original, 'rss:jackett'], sources_set: true }]
    assert.deepEqual(writes, [update, update])
    await page.reload()
    await card.getByText('详情', { exact: true }).click()
    const drawer = page.locator('.sub-detail-drawer')
    await drawer.locator('.sd-source-text').filter({ hasText: 'Jackett 全站搜索' }).waitFor()
    await drawer.getByText('编辑检索源').click()
    assert.ok(await jackett.isChecked())
    await page.keyboard.press('Escape')
    await modal.waitFor({ state: 'hidden' })
    assert.ok(await drawer.isVisible())
    await page.keyboard.press('Escape')
    await page.getByText('列表', { exact: true }).click()
    await page.locator('.compact-sub-row .source-btn').click()
    await follow.check()
    assert.ok(await jackett.isChecked() && await jackett.isDisabled())
    await modal.getByRole('button', { name: '保存并巡检' }).click()
    await page.getByText(/暂无新增资源/).waitFor()
    assert.deepEqual(writes.slice(2), [
      ['PUT', path + '/rss-1', { sources: [], sources_set: true }],
      ['POST', path + '/rss-1/check', {}],
    ])
    await page.reload()
    await open.click()
    assert.ok(await follow.isChecked() && await jackett.isChecked())
    await modal.getByText('管理常驻 RSS').click()
    await page.getByRole('button', { name: '添加常驻 RSS' }).waitFor()
    current = { ...sub, custom_url: 'https://example.invalid/?passkey=hidden', sources: [], enabled: false }
    await page.reload()
    await open.click()
    assert.equal(await follow.count(), 0)
    assert.equal(await modal.getByText('保存并巡检').count(), 0)
    assert.doesNotMatch(await modal.innerText(), /passkey/)
    await jackett.check()
    await save.click()
    await modal.waitFor({ state: 'hidden' })
    assert.deepEqual(writes.at(-1), ['PUT', path + '/rss-1', { sources: ['rss:jackett'], sources_set: true }])
    role = 'viewer'
    await page.reload()
    await open.waitFor()
    assert.ok(await open.isDisabled())
    assert.deepEqual(errors, [])
    console.log('RSS source selection passed at width', viewport.width)
    await page.close()
  }
} finally {
  await browser.close()
}

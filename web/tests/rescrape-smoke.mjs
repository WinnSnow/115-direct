// TestRescrapeBrowserIsolated supplies an authenticated, throwaway HTTP server.
// Real Vue client, handlers, queue and filesystem. TMDB and Jellyfin are simulated.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { mkdir } from 'node:fs/promises'

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || 'playwright')
const { base, key, password } = JSON.parse(readFileSync(0, 'utf8'))
assert.match(base, /^http:\/\/127\.0\.0\.1:\d+$/)
const out = process.env.SCREENSHOT_DIR
if (out) await mkdir(out, { recursive: true })
const browser = await chromium.launch({
  headless: true, executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH,
  args: process.getuid?.() === 0 ? ['--no-sandbox'] : [],
})
try {
  const ctx = await browser.newContext({
    baseURL: base, extraHTTPHeaders: { 'X-Local-Test': key }, locale: 'zh-CN',
    viewport: { width: 1440, height: 960 }, reducedMotion: 'reduce',
  })
  const login = async username => {
    const res = await ctx.request.post('/api/v1/session/login', { data: { username, password } })
    assert.equal(res.status(), 200)
  }
  await login('admin')
  const page = await ctx.newPage()
  page.setDefaultTimeout(10000)
  const errors = [], executions = [], writes = []
  page.on('pageerror', e => errors.push(e.message))
  let delay = false, release, failStatus = false
  await page.route('**/*', async route => {
    const req = route.request(), url = new URL(req.url())
    if (url.origin !== base) return route.abort()
    if (failStatus && req.method() === 'GET' && url.pathname.includes('/rescrape/')) {
      failStatus = false
      return route.fulfill({ status: 503, json: { error: { message: '状态暂不可用' } } })
    }
    if (req.method() === 'POST') {
      writes.push(url.pathname)
      if (url.pathname.endsWith('/rescrape/execute')) {
        assert.ok(req.headers()['x-csrf-token'])
        executions.push(req.postDataJSON())
      }
      if (delay && url.pathname.endsWith('/rescrape/preview') && req.postDataJSON().scope === 'season') {
        await new Promise(resolve => { release = resolve })
      }
    }
    return route.continue()
  })
  const btn = name => page.getByRole('button', { name, exact: true })
  const dialog = page.getByRole('dialog', { name: '重新刮削', exact: true })
  const waitPreview = async files => {
    await dialog.locator('.count').filter({ hasText: files + ' 个文件' }).waitFor()
    await dialog.getByText('更新 NFO 和图片', { exact: true }).waitFor()
  }
  const shot = async (name, width) => {
    await page.setViewportSize({ width, height: width < 500 ? 815 : 960 })
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
    if (await dialog.count()) {
      const overflow = await dialog.evaluate(d => [d, ...d.querySelectorAll('.modal-body,.scope-box,.modes,.modal-footer,.tab-bar')].map(n => n.scrollWidth - n.clientWidth))
      assert.ok(Math.max(...overflow) < 2, name + ' overflow at ' + width + ': ' + overflow)
    }
    if (out) await page.screenshot({ path: out + '/' + name + '-' + width + '.png', animations: 'disabled' })
  }
  const enter = name => page.locator('.file-name-text').filter({ hasText: name }).first().click()
  const first = '明日乐园 - S01E01 - 第 1 集.strm'
  const dir = '电视剧/国产剧/明日乐园 (2026)/Season 01'
  try {
    await page.goto('/library/files')
    await enter('电视剧')
    await enter('国产剧')
    const titleRow = page.locator('.file-row').filter({ hasText: '明日乐园 (2026)' })
    await titleRow.hover()
    await titleRow.getByRole('button', { name: '重新刮削', exact: true }).click()
    await waitPreview(5)
    await dialog.getByText('含剧集及各季的公共资料').waitFor()
    await page.keyboard.press('Escape')
    await dialog.waitFor({ state: 'detached' })
    assert.equal(executions.length, 0)
    await enter('明日乐园 (2026)')
    await enter('Season 01')
    await btn('重新刮削当前目录').waitFor()
    await page.mouse.move(5, 5)
    await shot('directory', 390)
    await shot('directory', 1440)
    await btn('重新刮削当前目录').click()
    await waitPreview(5)
    await dialog.getByText('只补缺图', { exact: true }).click()
    for (const w of [1440, 390, 320]) await shot('season', w)
    await btn('确认只补缺图').click()
    await dialog.getByText('重新刮削完成', { exact: true }).waitFor()
    await dialog.getByText(/更新 0 份 NFO · 写入 6 张图片/).waitFor()
    await dialog.getByText('已通知 Jellyfin 刷新 6 个条目').waitFor()
    assert.equal(executions.length, 1)
    assert.deepEqual(executions[0].paths, [dir])
    assert.equal(executions[0].mode, 'missing_images')
    assert.ok(executions[0].digest)
    await shot('result', 390)
    await btn('关闭').click()
    await page.locator('.file-name-text').filter({ hasText: 'poster.jpg' }).waitFor()
    assert.equal(await page.locator('.file-name-text').filter({ hasText: '-thumb.jpg' }).count(), 5)
    await enter(first)
    await page.getByRole('dialog').getByRole('button', { name: '重新刮削', exact: true }).click()
    await waitPreview(1)
    await shot('episode', 390)
    delay = true
    const sent = page.waitForRequest(r => r.url().endsWith('/rescrape/preview') && r.postDataJSON().scope === 'season')
    await btn('本季').click()
    await sent
    assert.ok(await btn('确认重新刮削').isDisabled())
    await btn('整部剧').click()
    await waitPreview(5)
    const late = page.waitForResponse(r => r.url().endsWith('/rescrape/preview') && r.request().postDataJSON().scope === 'season')
    release()
    await (await late).finished()
    await dialog.getByText('含剧集及各季的公共资料').waitFor()
    assert.equal(await btn('整部剧').getAttribute('aria-pressed'), 'true')
    delay = false
    await btn('仅此集').click()
    await waitPreview(1)
    await btn('确认重新刮削').click()
    await dialog.getByText(/更新 1 份 NFO · 写入 0 张图片/).waitFor()
    await btn('关闭').click()
    assert.equal(executions[1].scope, 'selection')
    assert.deepEqual(executions[1].paths, [dir + '/' + first])
    await page.getByLabel('选择 ' + first, { exact: true }).check()
    await btn('重新刮削所选（1）').click()
    await waitPreview(1)
    await btn('取消').click()
    await page.getByRole('tab', { name: '本地 · 待整理', exact: true }).click()
    await page.getByText('当前目录为空或暂不可访问', { exact: true }).waitFor()
    // The global progress toggle also contains the most recent task name.
    const explorer = page.locator('section').filter({ has: page.getByRole('tab', { name: '本地 · 待整理', exact: true }) })
    assert.equal(await explorer.getByRole('button', { name: /重新刮削/ }).count(), 0)
    await page.goto('/library/records')
    await btn('重新刮削').first().waitFor()
    await shot('records', 1440)
    await page.locator('.record-table').evaluate(el => el.scrollIntoView({ block: 'start' }))
    for (const width of [320, 390]) {
      await shot('records', width)
      const bounds = await btn('重新刮削').first().boundingBox()
      assert.ok(bounds && bounds.x >= 0 && bounds.x + bounds.width <= width, 'record action off screen')
      assert.equal(await page.locator('.record-table').evaluate(t => t.scrollWidth > t.parentElement.clientWidth + 1), false)
    }
    await page.locator('.rec-title').first().click()
    await page.locator('.modal-footer').getByRole('button', { name: '重新刮削', exact: true }).click()
    await waitPreview(1)
    await btn('取消').click()
    await page.setViewportSize({ width: 1440, height: 960 })
    await btn('重新刮削').first().click()
    await waitPreview(1)
    await btn('本季').click()
    await waitPreview(5)
    await shot('scope', 1440)
    await shot('scope', 390)
    await btn('取消').click()
    await page.getByLabel('全选当前页', { exact: true }).check()
    await btn('批量重新刮削（5）').click()
    await waitPreview(5)
    failStatus = true
    await btn('确认重新刮削').click()
    await dialog.getByText('状态暂不可用').waitFor()
    await btn('重新查询').click()
    await dialog.getByText(/更新 4 份 NFO · 写入 0 张图片/).waitFor()
    await btn('关闭').click()
    assert.equal(executions.length, 3)
    assert.equal(new Set(executions[2].remote_ids).size, 5)
    assert.ok(writes.every(p => p === '/api/v1/organize/rescrape/preview' || p === '/api/v1/organize/rescrape/execute'), writes.join(','))
    await login('viewer')
    await page.goto('/library/records')
    await btn('重新刮削').first().waitFor()
    assert.ok(await btn('重新刮削').first().isDisabled())
    assert.deepEqual(errors, [])
    console.log('Rescrape: confirmed season 6/6 without NFO, single episode, multi-record queue, scope races, read-only and desktop/mobile passed')
  } catch (e) {
    if (out) await page.screenshot({ path: out + '/failed.png', animations: 'disabled' })
    console.error('Page errors:', errors)
    throw e
  }
} finally {
  await browser.close()
}

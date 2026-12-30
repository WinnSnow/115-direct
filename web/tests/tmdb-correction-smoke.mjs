// Run via TestTMDBCorrectionBrowserIsolated. All requests stay on its temporary server.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { mkdir } from 'node:fs/promises'

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || 'playwright')
const { base, password, key } = JSON.parse(readFileSync(0, 'utf8'))
assert.match(base, /^http:\/\/127\.0\.0\.1:\d+$/)
const out = process.env.SCREENSHOT_DIR
if (out) await mkdir(out, { recursive: true })
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH,
  args: process.getuid?.() === 0 ? ['--no-sandbox'] : [],
})
try {
  const ctx = await browser.newContext({
    baseURL: base, extraHTTPHeaders: { 'X-Season-Test': key }, locale: 'zh-CN',
    viewport: { width: 1440, height: 960 }, reducedMotion: 'reduce',
  })
  assert.equal((await ctx.request.post('/api/v1/session/login', { data: { username: 'admin', password } })).status(), 200)
  const page = await ctx.newPage()
  const errors = [], submitted = [], searches = []
  let failSearch = false, delayPreview = false, release
  page.setDefaultTimeout(12000)
  page.on('pageerror', e => errors.push(e.message))
  await page.route('**/*', async route => {
    const r = route.request(), url = new URL(r.url())
    if (url.origin !== base) return route.abort()
    if (url.pathname.endsWith('/tmdb/search')) {
      searches.push([url.searchParams.get('q'), url.searchParams.get('kind')])
      if (failSearch) return route.fulfill({ status: 502, json: { error: { message: '测试离线' } } })
    }
    if (url.pathname.endsWith('/correction/preview') && delayPreview && r.postDataJSON().override_season === 3) {
      await new Promise(done => { release = done })
    }
    if (url.pathname.endsWith('/correction/execute')) submitted.push(r.postDataJSON())
    await route.continue()
  })
  const btn = name => page.getByRole('button', { name, exact: true })
  const field = name => page.getByLabel(name, { exact: true })
  const dialog = page.getByRole('dialog')
  const title = dialog.getByRole('heading', { name: '人生一串 (2018)' })
  const keyword = field('关键词')
  const preview = dialog.locator('.plan-item')
  const waitPreview = () => page.waitForFunction(() =>
    document.querySelectorAll('[role="dialog"] .plan-item').length === 8 &&
    [...document.querySelectorAll('[role="dialog"] button')].some(b => b.textContent.includes('确认并提交') && !b.disabled))
  const shot = async (name, width) => {
    await page.setViewportSize({ width, height: 960 })
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
    const overflow = await dialog.evaluate(el => [el, ...el.querySelectorAll('.modal-body,.candidate-grid,.plan-list,.match-query-grid,.sub-panel,.form-grid')].map(n => n.scrollWidth - n.clientWidth))
    assert.ok(Math.max(...overflow) < 2, name + ' overflow at ' + width + ': ' + overflow)
    assert.ok(await dialog.locator('.candidate-grid').evaluate(el => el.clientHeight >= 64), 'candidates collapsed after preview')
    if (out) await page.screenshot({ path: out + '/' + name + '-' + width + '.png', animations: 'disabled' })
  }
  await page.goto('/library/records')
  await btn('手动识别').first().waitFor()
  await btn('手动识别').first().click()
  await title.waitFor()
  assert.deepEqual(searches[0], ['人生一串', 'tv'])
  assert.equal(await field('媒体类型').inputValue(), 'tv')
  assert.equal(await keyword.inputValue(), '人生一串')
  assert.equal(await field('季号').inputValue(), '4', 'placeholder 0/0 is not Season 00')
  assert.equal(await field('集号').inputValue(), '8')
  await dialog.locator('.episode-preview strong').filter({ hasText: '第 8 集 · 第四季测试集 8' }).waitFor()
  await dialog.locator('.candidate-card').getByText(/原任务评分 75/).waitFor()
  await keyword.fill('没有这个候选')
  await btn('查询候选').click()
  await dialog.getByText(/未找到「没有这个候选」/).waitFor()
  assert.equal(await title.count(), 0, 'stale details on empty result')
  await keyword.fill('人生一串 第四季')
  await keyword.press('Enter')
  await title.waitFor()
  assert.equal(await keyword.inputValue(), '人生一串')
  assert.equal(await field('选择季').inputValue(), '4')
  await btn('取消').click()
  failSearch = true
  await field('全选当前页').check()
  await btn('批量纠错 TMDB').click()
  await dialog.getByText(/测试离线.*显示任务保存的候选/).waitFor()
  await btn('查询候选').click()
  await dialog.getByText(/测试离线.*保留上次查询的候选/).waitFor()
  await dialog.locator('.candidate-card').click()
  await title.waitFor()
  await waitPreview()
  assert.equal(await field('目标季').inputValue(), '4')
  await btn('取消').click()
  failSearch = false
  await btn('批量纠错 TMDB').click()
  await title.waitFor()
  await waitPreview()
  assert.deepEqual(searches.at(-1), ['人生一串', 'tv'])
  assert.equal(await dialog.locator('.candidate-card').count(), 1, 'series-level match')
  assert.equal(await field('目标季').inputValue(), '4')
  assert.match(await field('目标季').locator('option:checked').innerText(), /第 4 季 · 2026 · 8 集/)
  assert.equal(await field('选择集').count(), 0, 'no common episode for a batch')
  const lines = await preview.allTextContents()
  for (let i = 1; i <= 8; i++) {
    assert.ok(lines.some(s => s.includes('S04E0' + i + '.2026') && s.includes('Season 04/人生一串 - S04E0' + i)), 'retained episode ' + i)
  }
  for (const width of [1440, 390, 320]) await shot('batch', width)
  await page.setViewportSize({ width: 390, height: 900 })
  await field('目标季').scrollIntoViewIfNeeded()
  await shot('seasons', 390)
  delayPreview = true
  const stale = page.waitForRequest(r => r.url().endsWith('/correction/preview') && r.postDataJSON().override_season === 3)
  await field('目标季').selectOption('3')
  await stale
  assert.equal(await btn('确认并提交').isDisabled(), true, 'season change invalidates preview')
  await field('目标季').selectOption('4')
  await waitPreview()
  const staleResponse = page.waitForResponse(r => r.url().endsWith('/correction/preview') && r.request().postDataJSON().override_season === 3)
  release()
  await (await staleResponse).finished()
  await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
  assert.ok((await preview.allTextContents()).every(line => line.includes('Season 04/')), 'late season overwrote preview')
  await btn('确认并提交').click()
  await dialog.waitFor({ state: 'hidden' })
  assert.equal(submitted.length, 1)
  const req = submitted[0]
  assert.ok(req.scope === 'records' && req.kind === 'tv' && req.tmdb_id === 81139 && req.override_season === 4 && req.digest)
  assert.equal(new Set(req.record_ids).size, 8)
  assert.equal(req.episode, undefined)
  assert.deepEqual(errors, [])
  console.log('TMDB single/batch, saved fallback, empty results, mobile and stale preview passed')
} finally {
  await browser.close()
}

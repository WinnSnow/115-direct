import assert from 'node:assert/strict'

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || 'playwright')
const base = process.env.BASE_URL || 'http://127.0.0.1:29527'
const browser = await chromium.launch({
  executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH,
  headless: true, args: ['--no-sandbox'],
})

const path = '/api/v1/rss/subscriptions'
const progress = {
  lifecycle: 'subscribing', tmdb_status: 'Returning Series', tmdb_total_episodes: 121,
  total_episodes: 109, organized_episodes: 109, failed_link_count: 5, missing_episodes: 0,
  organized_summary: 'S01 E01-E109', next_episode_text: 'S01E110 · 2027-01-01',
}
const show = {
  id: 'one', name: '沧元图 · GM-Team', query: '沧元图', enabled: true, tmdb_kind: 'tv', tmdb_id: 229192,
  sources: ['tg'], interval_minutes: 60, smart_schedule: true, progress,
  schedule: { mode: 'smart_waiting', reason: '按排期休眠 · 等 S01E110 播映（2027-01-01 00:00）' },
}
const gap = {
  ...show, id: 'two', name: '确实缺集',
  progress: { ...progress, lifecycle: 'incomplete', organized_episodes: 108, missing_episodes: 1, missing_summary: 'S01 E56' },
}

// Block an endpoint deterministically instead of assuming CI completes a render in N ms.
function gate() {
  let release
  const wait = new Promise(resolve => { release = resolve })
  return { wait, release }
}

async function exercise(width) {
  const page = await browser.newPage({ viewport: { width, height: 920 } })
  page.setDefaultTimeout(15000)
  const errors = [], reads = [], writes = [], integrations = [], searches = []
  const live = gate(), history = gate()
  let local = gate(), sources = gate(), pending = true, fail = false, username = 'first', expire = false
  page.on('pageerror', err => errors.push(err.message))
  await page.route('**/api/v1/**', async route => {
    const req = route.request()
    const url = new URL(req.url())
    let json = { items: [] }
    let status = 200
    if (url.pathname === '/api/v1/session' || url.pathname === '/api/v1/session/login') {
      json = { authenticated: true, username, role: 'admin', csrf: username }
    } else if (url.pathname === '/api/v1/rss/search' && req.method() === 'POST') {
      searches.push(req.postDataJSON())
    } else if (req.method() !== 'GET') {
      writes.push(url.pathname)
    } else if (url.pathname === '/api/v1/rss/sources') {
      await sources.wait
      json = { sources: [{ id: 'tg', name: 'TG 频道', default_enabled: true }] }
    } else if (['/api/v1/wecom/apps', '/api/v1/qb/config'].includes(url.pathname)) {
      integrations.push(url.pathname)
    } else if (url.pathname === path) {
      const view = url.searchParams.get('view') || 'live'
      reads.push(view)
      if (view === 'local') {
        await local.wait
        if (expire) status = 401
        else if (fail) status = 503
        else if (username === 'second') json = { items: [gap] }
        else json = { items: [pending ? { ...show, progress: { lifecycle: 'subscribing', catalog_pending: true } } : show, gap], refresh_needed: pending }
      } else {
        await live.wait
        json = { items: [show, gap] }
      }
    } else if (url.pathname.endsWith('/one/items')) {
      await history.wait
      json = { items: [{ id: 'stale', title: '旧抽屉记录', status: 'failed' }] }
    } else if (url.pathname.endsWith('/two/items')) {
      json = { items: [{ id: 'current', title: '本抽屉记录', status: 'qb_handed_off' }] }
    }
    await route.fulfill({ json, status })
  })
  const dashboard = page.locator('.sub-dashboard')
  const card = dashboard.locator('.poster-card').filter({ hasText: '沧元图' })
  const drawer = page.locator('.sub-detail-drawer')
  const incomplete = dashboard.locator('.sub-status-tab').filter({ hasText: '未完成' })
  const active = dashboard.locator('.sub-status-tab').filter({ hasText: '订阅中' })
  const leave = () => page.getByRole('tab', { name: '转存', exact: true }).click()
  const enter = () => page.getByRole('tab', { name: '追更', exact: true }).click()
  try {
    // Deep link waits for the local list, not sources, WeCom, qB or the live refresh.
    await page.goto(base + '/ingest/subscriptions?sub_id=one')
    await dashboard.getByText(/正在读取追更进度/).waitFor()
    assert.equal(await dashboard.getByText(/没有进行中/).count(), 0)
    local.release()
    await drawer.locator('.sd-title').filter({ hasText: '沧元图' }).waitFor()
    assert.match(await drawer.locator('.sd-head').innerText(), /季集信息待核对/)
    assert.ok(await drawer.getByText('编辑检索源').isDisabled())
    assert.equal(await drawer.getByRole('button', { name: /补齐缺失/ }).count(), 0)
    assert.equal(new URL(page.url()).search, '')
    await page.keyboard.press('Escape')
    await incomplete.click()
    await dashboard.getByText(/48 小时/).waitFor()
    await dashboard.getByText('确实缺集').click()
    await drawer.getByText('已转交 qB').first().waitFor()
    history.release()
    sources.release()
    live.release()
    await drawer.locator('.sd-source-text').filter({ hasText: 'TG 频道' }).waitFor()
    await drawer.getByText('本抽屉记录', { exact: true }).first().waitFor()
    assert.equal(await drawer.getByText('旧抽屉记录').count(), 0)
    await page.keyboard.press('Escape')
    await dashboard.getByText(/未完成 · 缺 1 集/).waitFor()
    assert.equal(await card.count(), 0)
    await active.click()
    await card.getByText(/订阅中 · 已追平/).waitFor()
    assert.match(await card.innerText(), /109 \/ 121 集 · 下集 S01E110/)
    assert.deepEqual(reads, ['local', 'live'])
    assert.ok(await card.evaluate(el => el.getBoundingClientRect().right <= innerWidth && el.scrollWidth <= el.clientWidth + 1))
    assert.equal(await page.evaluate(() => [localStorage, sessionStorage].some(s => JSON.stringify(s).includes('GM-Team'))), false)
    assert.deepEqual(integrations, [])

    // A quick return is immediate even while the next local read is stalled.
    await leave()
    pending = false
    local = gate()
    fail = true
    await enter()
    await card.getByText(/已追平/).waitFor()
    local.release()
    await dashboard.getByText(/保留上次/).waitFor()
    assert.ok(await card.isVisible())
    fail = false
    await dashboard.getByRole('button', { name: '重试' }).click()
    await dashboard.getByRole('alert').waitFor({ state: 'hidden' })
    assert.deepEqual(reads, ['local', 'live', 'local', 'local'])

    // End the old session. The next account must not see its in-memory cards.
    await leave()
    expire = true
    await enter()
    const login = page.getByRole('textbox', { name: '用户名', exact: true })
    await login.waitFor()
    expire = false
    username = 'second'
    local = gate()
    await login.fill(username)
    await page.locator('input[type=password]').fill('fixture')
    await page.locator('button[type=submit]').click()
    await dashboard.getByText(/正在读取追更进度/).waitFor()
    assert.equal(await card.count(), 0)
    local.release()
    await dashboard.getByText('确实缺集').waitFor()
    assert.equal(await card.count(), 0)

    // Conversely, a raw-search deep link needs its source selection, not the subscription list.
    local = gate()
    sources = gate()
    await page.goto(base + '/ingest/subscriptions?mode=raw&q=Test&tmdb_kind=tv&tmdb_id=42&season=1')
    await page.locator('.rss-mode-bar').waitFor()
    assert.equal(searches.length, 0)
    const searched = page.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/rss/search')
    const loaded = page.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/wecom/apps')
    sources.release()
    await Promise.all([searched, loaded])
    assert.equal(searches.length, 1)
    assert.equal(searches[0].query, 'Test')
    assert.equal(searches[0].tmdb_id, 42)
    assert.equal(searches[0].season, 1)
    assert.equal(new URL(page.url()).search, '')
    local.release()
    assert.deepEqual(errors, [])
    assert.deepEqual(writes, [])
    console.log('RSS progress, slow refresh, deep link, errors and login isolation passed at width', width)
  } finally {
    for (const g of [local, sources, live, history]) g.release()
    await page.close()
  }
}

try {
  for (const width of [1440, 390]) await exercise(width)
} finally {
  await browser.close()
}

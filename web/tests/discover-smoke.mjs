import assert from 'node:assert/strict'

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || 'playwright')
const base = process.env.BASE_URL || 'http://127.0.0.1:29527'
const browser = await chromium.launch({
  executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH,
  headless: true,
  args: ['--no-sandbox'],
})
const tv = { source: 'tmdb', kind: 'tv', tmdb_id: 21, title: '小城良方', year: 2026, episodes_info: '全 29 集' }
const movies = [2026, 2004, 1987].map(year => ({ source: 'tmdb', title: '怒火救援', kind: 'movie', year }))
const subscriptions = '/api/v1/rss/subscriptions'
const discover = '/api/v1/rss/discover'
const search = '/api/v1/search/media'
const sources = '/api/v1/rss/sources'
const resources = '/api/v1/rss/search'

try {
  for (const viewport of [{ width: 1440, height: 960 }, { width: 375, height: 812 }]) {
    const mobile = viewport.width < 820
    const page = await browser.newPage({ viewport, reducedMotion: 'reduce' })
    page.setDefaultTimeout(15000)
    const errors = [], calls = [], subs = []
    let failNextPage = true, failNextSearch = true
    let finishSlowSearch
    page.on('pageerror', error => errors.push(error.message))
    await page.addInitScript(dark => {
      localStorage.setItem('direct-frost-theme', dark ? 'dark' : 'light')
      localStorage.setItem('direct115.sub.delivery_target', 'both')
      sessionStorage.setItem('115direct_rss_search_state_v2', JSON.stringify({ panelMode: 'discover' }))
    }, mobile)
    // Only fetch SPA documents and assets. Even when pointed at an installed
    // build, no subscription, config or resource request can reach a real API.
    await page.route('**/*', route => {
      const req = route.request()
      const url = new URL(req.url())
      if (url.origin === new URL(base).origin && req.method() === 'GET' &&
          !url.pathname.startsWith('/api/') && (req.isNavigationRequest() || url.pathname.startsWith('/assets/'))) {
        return route.continue()
      }
      return route.abort()
    })
    await page.route('**/api/v1/**', async route => {
      const req = route.request()
      const { pathname, searchParams } = new URL(req.url())
      const params = Object.fromEntries(searchParams)
      const body = req.postDataJSON()
      calls.push({ pathname, params, body })
      let json = { items: [] }
      if (pathname === '/api/v1/session') json = { authenticated: true, role: 'admin', csrf: 'fixture' }
      if (pathname === sources) json = {
        sources: [{ id: 'mikan', name: '蜜柑', default_enabled: true }],
        external: { cms_enabled: true, cms_url: 'https://cms.invalid/' },
      }
      if (pathname === subscriptions) {
        if (req.method() === 'POST') {
          const item = { ...body, id: 'rss-1' }
          subs.push(item)
          json = { item }
        } else json = { items: subs }
      }
      if (pathname === discover) {
        if (params.page === '2' && failNextPage) {
          failNextPage = false
          return route.fulfill({ status: 502, json: { error: { message: '榜单暂时不可用' } } })
        }
        const next = { ...tv, title: '第二部', tmdb_id: 22, library_in_lib: true, library_episodes: 7 }
        const series = subs.length ? { ...tv, subscribed: true, subscription_id: subs[0].id } : tv
        json = {
          items: params.source.includes('movie') ? movies : params.page === '2' ? [series, next, next] : [series],
          has_more: params.page === '1',
          fallback_message: params.source === 'douban_tv' ? '已切换至 TMDB 热播榜' : '',
        }
      }
      if (pathname === discover + '/detail') json = { ...tv, tmdb_resolved: true, suggested_query: tv.title }
      if (pathname === search) {
        if (params.q === '慢请求') await new Promise(resolve => { finishSlowSearch = resolve })
        if (params.q === '重试' && failNextSearch) {
          failNextSearch = false
          return route.fulfill({ status: 502, json: { error: { message: '搜索暂时不可用' } } })
        }
        if (params.q === tv.title) {
          // Douban-only hits acquire their TMDB id when the modal resolves details.
          json = { items: [{ ...tv, source: 'douban', douban_id: '1234567', tmdb_id: undefined }] }
        } else if (params.q === '分页') {
          json = params.page === '1' ? { items: movies.slice(0, 2), has_more: true } : { items: movies.slice(1) }
        } else json = { items: params.kind === 'tv' ? [] : movies }
      }
      await route.fulfill({ json })
    })

    const button = name => page.getByRole('button', { name, exact: true })
    const cards = page.locator('.sh-work-card')
    const count = path => calls.filter(call => call.pathname === path).length
    const last = path => calls.filter(call => call.pathname === path).at(-1)
    const chart = () => last(discover).params
    const counts = () => [discover, search, sources, resources].map(count)
    const screenshot = async name => {
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), viewport.width)
      if (process.env.SCREENSHOT_DIR) {
        await page.screenshot({ path: process.env.SCREENSHOT_DIR + '/' + name + '-' + viewport.width + '.png', animations: 'disabled' })
      }
    }
    await page.goto(base + '/discover')
    await cards.first().waitFor()
    assert.equal(chart().source, 'tmdb_cn_tv')
    assert.deepEqual(counts(), [1, 0, 0, 0])
    assert.equal(calls.some(call => call.pathname === subscriptions), false)
    assert.equal(await page.locator('.discover-charts .pill').count(), 12)
    await screenshot('charts')
    if (mobile) {
      const tabs = page.locator('.mobile-tab')
      assert.deepEqual((await tabs.allTextContents()).slice(1, 3), ['发现', '搜片'])
      assert.equal(await tabs.evaluateAll(nodes => new Set(nodes.map(n => n.offsetTop)).size), 1)
      await button('导航').click()
    }
    const nav = page.locator(mobile ? '.mobile-drawer' : '.frost-sidebar')
    assert.deepEqual((await nav.locator('.nav-label').allTextContents()).slice(1, 3), ['发现', '搜片与找源'])
    assert.equal(await nav.locator('[aria-current="page"]').innerText(), '发现')
    if (mobile) await button('关闭菜单').click()

    await button('加载更多').click()
    await button('重新加载').click()
    await cards.nth(1).getByText('库内 7 集').waitFor()
    assert.equal(await cards.count(), 2)
    assert.equal(chart().page, '2')
    await button('正在播出').click()
    await button('加载更多').waitFor()
    assert.equal(chart().source, 'tmdb_on_the_air')
    await button('国产热剧').click()
    await page.getByText('已切换至 TMDB 热播榜').waitFor()
    await button('电影').click()
    await cards.nth(2).waitFor()
    assert.equal(chart().source, 'douban_movie')
    assert.equal(chart().kind, 'movie')
    const chartsLoaded = count(discover)
    const input = page.getByLabel('搜索影视作品')
    await input.fill('怒火救援 2026')
    await button('全部').click()
    await button('电影').click()
    assert.equal(await input.inputValue(), '怒火救援 2026')
    assert.deepEqual(counts(), [chartsLoaded, 0, 0, 0])
    await input.press('Enter')
    await page.locator('.search-hub').waitFor()
    await cards.nth(2).waitFor()
    assert.equal(new URL(page.url()).pathname, '/search')
    assert.deepEqual(last(search).params, { q: '怒火救援 2026', kind: 'movie', page: '1' })
    assert.deepEqual(counts(), [chartsLoaded, 1, 0, 0])
    assert.deepEqual(await cards.locator('.sh-year-pill').allTextContents(), ['2026', '2004', '1987'])
    await screenshot('results')
    await page.locator('.sh-toolbar .sub-seg-btn').filter({ hasText: '剧集' }).click()
    await button('按原词搜源').waitFor()
    await button('返回榜单').click()
    await page.locator('.chart-row .active').filter({ hasText: '院线热映' }).waitFor()
    await cards.nth(2).waitFor()
    assert.equal(chart().source, 'douban_movie')
    assert.equal(chart().kind, 'movie')
    assert.deepEqual(counts(), [chartsLoaded + 1, 2, 0, 0])
    await button('全部').click()
    await button('国产热播').click()
    await cards.first().getByText('全 29 集').waitFor()

    const modal = page.getByRole('dialog', { name: tv.title })
    await cards.first().locator('.sh-poster-wrap').press('Enter')
    await modal.getByRole('tab', { name: /订阅追更/, selected: true }).waitFor()
    await modal.locator('.filter-pill.active').filter({ hasText: '双端同步 (115+CMS)' }).waitFor()
    assert.equal(count(sources), 1)
    assert.equal(count(resources), 0)
    await page.keyboard.press('Escape')
    await modal.waitFor({ state: 'hidden' })
    await cards.first().getByText('找资源').click()
    await modal.getByText('暂未搜到该作品的可用资源').waitFor()
    const request = last(resources).body
    assert.equal(request.tmdb_id, tv.tmdb_id)
    assert.equal(request.expected_year, tv.year)
    assert.deepEqual(request.sources, ['mikan'])
    assert.equal(count(sources), 1)
    assert.equal(count(resources), 1)
    await button('关闭窗口').click()
    await cards.first().getByText('追更').click()
    await button('确认订阅并后台搜源').click()
    await page.locator('.poster-card').first().waitFor()
    assert.equal(subs[0].tmdb_id, tv.tmdb_id)
    assert.equal(subs[0].delivery_target, 'both')
    assert.equal(await page.locator('.rss-top-seg').getByText('发现').count(), 0)
    await button('新增追更').click()
    await page.getByText('从 TMDB / 豆瓣发现').click()
    await page.waitForURL(base + '/discover')
    await cards.first().getByText('已订', { exact: true }).click()
    await page.locator('.sub-detail-drawer').waitFor()
    await page.goBack()
    await page.locator('.discover-page').waitFor()
    await button('手动搜源').click()
    await page.locator('.sw-search-bar').waitFor()
    await page.goBack()
    await page.locator('.discover-page').waitFor()

    await cards.first().waitFor()
    const beforeEmpty = counts()
    await page.locator(mobile ? '.mobile-tab' : '.frost-sidebar .nav-item').filter({ hasText: '搜片' }).click()
    await page.locator('.sh-start').waitFor()
    await screenshot('empty-search')
    assert.equal(await cards.count(), 0)
    assert.deepEqual(counts(), beforeEmpty)
    await button('IMDb · tt0328107').click()
    assert.equal(await input.inputValue(), 'tt0328107')
    await input.fill(tv.title)
    assert.deepEqual(counts(), beforeEmpty)
    await input.press('Enter')
    await cards.first().getByText(tv.title, { exact: true }).last().waitFor()
    assert.equal(count(search), beforeEmpty[1] + 1)
    assert.equal(count(discover), beforeEmpty[0])
    assert.equal(count(sources), beforeEmpty[2])
    assert.equal(count(resources), beforeEmpty[3])
    await cards.first().locator('.sh-poster-wrap').click()
    await modal.getByRole('tab', { name: /找资源/, selected: true }).waitFor()
    await modal.getByText('暂未搜到该作品的可用资源').waitFor()
    assert.equal(count(sources), beforeEmpty[2] + 1)
    assert.equal(count(resources), beforeEmpty[3] + 1)
    assert.equal(last(resources).body.tmdb_id, tv.tmdb_id)
    await modal.getByRole('tab', { name: /订阅追更/ }).click()
    await modal.getByRole('tab', { name: /找资源/ }).click()
    await button('关闭窗口').click()
    assert.equal(count(resources), beforeEmpty[3] + 1)
    const beforeClear = counts()
    await button('清空输入').click()
    await page.locator('.sh-start').waitFor()
    assert.deepEqual(counts(), beforeClear)
    await button(tv.title).click()
    await cards.first().waitFor()
    assert.equal(count(search), beforeClear[1] + 1)
    await input.press('Control+a')
    await input.press('Backspace')
    await page.locator('.sh-start').waitFor()
    assert.equal(count(discover), beforeEmpty[0])
    assert.equal(new URL(page.url()).search, '')
    await button('浏览发现榜单').click()
    await page.locator('.discover-charts').waitFor()
    await cards.first().waitFor()
    const beforeCommand = counts()
    await page.keyboard.press('Control+k')
    await page.locator('.command-input').fill('怒火救援')
    await page.locator('.command-input').press('Enter')
    await page.locator('.sh-sort-select').selectOption('year_asc')
    await cards.nth(2).waitFor()
    assert.deepEqual(await cards.locator('.sh-year-pill').allTextContents(), ['1987', '2004', '2026'])
    assert.equal(count(search), beforeCommand[1] + 1)
    assert.equal(count(discover), beforeCommand[0])
    await page.locator('.sh-toolbar .sub-seg-btn').filter({ hasText: '电影' }).click()
    await cards.nth(2).waitFor()
    assert.equal(count(search), beforeCommand[1] + 2)
    assert.equal(last(search).params.kind, 'movie')
    await page.locator('.sh-toolbar .sub-seg-btn').filter({ hasText: '剧集' }).click()
    await button('按原词搜源').waitFor()
    assert.equal(count(search), beforeCommand[1] + 3)
    await page.goBack()
    await cards.nth(2).waitFor()
    assert.equal(count(search), beforeCommand[1] + 4)
    const submit = async q => { await input.fill(q); await input.press('Enter') }
    await submit('重试')
    await button('重新加载').click()
    await cards.nth(2).waitFor()
    await submit('分页')
    await button('加载更多匹配词条').click()
    await cards.nth(2).waitFor()
    assert.equal(await cards.count(), 3)
    assert.equal(last(search).params.page, '2')
    const slow = r => new URL(r.url()).searchParams.get('q') === '慢请求'
    const pending = page.waitForRequest(slow)
    const aborted = page.waitForEvent('requestfailed', slow)
    await submit('慢请求')
    await pending
    await submit(tv.title)
    await aborted
    finishSlowSearch()
    await cards.first().getByText(tv.title, { exact: true }).last().waitFor()
    assert.equal(await cards.count(), 1)
    assert.equal(count(discover), beforeCommand[0])
    await page.keyboard.press('Control+k')
    await page.locator('.command-item').getByText('发现', { exact: true }).click()
    await page.waitForURL(base + '/discover')
    await page.goto(base + '/ingest/subscriptions?mode=discover&source=tmdb_anime')
    await page.locator('.chart-row .active').filter({ hasText: '热门动漫' }).waitFor()
    await cards.first().waitFor()
    for (const path of ['/discover?q=tt0328107', '/ingest/subscriptions?mode=discover&q=tt0328107']) {
      const beforeBookmark = counts()
      await page.goto(base + path)
      await page.waitForURL(base + '/search?q=tt0328107')
      await cards.nth(2).waitFor()
      assert.equal(count(discover), beforeBookmark[0])
      assert.equal(count(search), beforeBookmark[1] + 1)
      assert.equal(count(sources), beforeBookmark[2])
      assert.equal(count(resources), beforeBookmark[3])
    }
    subs.length = 0
    await page.goto(base + '/ingest/subscriptions')
    await button('去发现页新增追更').click()
    await cards.first().waitFor()
    assert.deepEqual(errors, [])
    console.log('Discovery, search isolation, single resource lookup and subscriptions passed at width', viewport.width)
    await page.close()
  }
} finally {
  await browser.close()
}

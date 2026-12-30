import assert from 'node:assert/strict'

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || 'playwright')
const base = process.env.BASE_URL || 'http://127.0.0.1:29527'
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH,
  args: ['--no-sandbox'],
})

const work = {
  source: 'tmdb', kind: 'tv', tmdb_id: 21, title: '小城良方', year: 2026, rating: 8.1,
  original_title: 'Small Town Remedy', overview: '小城良方 第一季 · 资源筛选与集数范围测试',
}
const sources = Array.from({ length: 14 }, (_, i) => ({
  id: 'rss:' + i, name: '检索站点 ' + (i + 1), default_enabled: i < 5,
}))
function makeItems(kind) {
  return Array.from({ length: 48 }, (_, i) => {
    const episode = i + 1
    const resolution = i % 2 ? 1080 : 2160
    const group = 'Team-' + (i % 11)
    const ep = kind === 'tv' ? 'S01E' + String(episode).padStart(2, '0') : ''
    return {
      kind: 'magnet', info_hash: episode.toString(16).padStart(40, '0'),
      title: ['Small Town Remedy', ep, '2026', resolution + 'p', 'WEB-DL H.265', group].join(' '),
      subtitle: '小城良方 | 国语中字', sources: ['rss:1'], source_names: ['测试源'],
      matched: true, actionable: i % 6 !== 0, library_status: i % 6 ? 'new' : 'in_library',
      indexer: i % 3 ? 'Audiences' : 'PTTime', seeders: i, leechers: i % 8,
      size_bytes: 2 ** 30 + i * 1024, is_private_torrent: true, can_inspect_files: true,
      download_volume_factor: i % 3 ? 1 : 0, pub_date: new Date().toISOString(),
      parsed: {
        has_episode: Boolean(ep), episode: ep ? episode : 0, season: ep ? 1 : 0, episode_label: ep, group,
        quality: { resolution, codec: i % 2 ? 'H264' : 'H265', hdr: i % 3 ? '' : 'HDR10' },
      },
    }
  })
}

async function fixture(viewport, kind, options = {}) {
  const page = await browser.newPage({ viewport, reducedMotion: 'reduce', serviceWorkers: 'block' })
  page.setDefaultTimeout(15000)
  const errors = [], requests = []
  const media = options.media || { ...work, kind }
  const items = options.items || makeItems(kind)
  page.on('pageerror', e => errors.push(e.message))
  await page.addInitScript(theme => localStorage.setItem('direct-frost-theme', theme), viewport.width < 900 ? 'dark' : 'light')
  await page.route('**/*', async route => {
    const req = route.request()
    const { pathname, origin } = new URL(req.url())
    if (origin !== new URL(base).origin) return route.abort()
    if (!pathname.startsWith('/api/')) {
      return req.method() === 'GET' && (req.isNavigationRequest() || pathname.startsWith('/assets/')) ? route.continue() : route.abort()
    }
    let json = { items: [] }
    if (pathname === '/api/v1/session') json = { authenticated: true, role: 'admin', csrf: 'fixture' }
    if (pathname === '/api/v1/rss/sources') json = { sources }
    if (pathname === '/api/v1/search/media') json = { items: [media] }
    if (pathname === '/api/v1/rss/discover/detail') {
      json = {
        ...media, tmdb_resolved: Boolean(media.tmdb_id), suggested_query: media.title,
        seasons: options.seasons || (kind === 'tv' ? [{ season_number: 1, episode_count: 48 }] : []),
      }
    }
    if (pathname === '/api/v1/rss/search') {
      requests.push(req.postDataJSON())
      json = { items, source_results: [], groups: [] }
    }
    return route.fulfill({ json })
  })
  await page.goto(base + '/search?q=' + encodeURIComponent(media.title))
  await page.getByRole('button', { name: '找资源', exact: true }).click()
  const modal = page.getByRole('dialog', { name: media.title })
  await modal.locator('.mrr-row').first().waitFor({ state: 'attached' })
  const shot = async name => {
    if (process.env.SCREENSHOT_DIR) {
      await page.screenshot({ path: process.env.SCREENSHOT_DIR + '/' + name + '-' + viewport.width + '.png', animations: 'disabled' })
    }
  }
  return { page, errors, requests, modal, shot }
}

async function verify(viewport, kind) {
  const { page, modal, requests, errors, shot } = await fixture(viewport, kind)
  const wide = viewport.width >= 1160
  const button = name => modal.getByRole('button', { name, exact: typeof name === 'string' })
  const scroller = modal.locator('.mre-root')
  const rows = modal.locator('.mrr-row')
  const panel = modal.getByRole('complementary', { name: '资源筛选' })
  const trigger = button(/^筛选/)
  const panelContent = modal.locator('.mre-tray-content')
  const scrolled = async locator => locator.evaluate(el => el.scrollTop)
  const visibleResultsHeight = () => scroller.evaluate(el => {
    const controls = el.querySelector('.mre-controls')
    return el.clientHeight - (getComputedStyle(controls).position === 'sticky' ? controls.offsetHeight : 0)
  })
  const firstRowVisible = () => rows.first().evaluate(el => {
    const r = el.getBoundingClientRect()
    return el.contains(document.elementFromPoint(r.left + 20, r.top + 18))
  })
  const noOverflow = async () => {
    const overflow = await modal.evaluate(el => Array.from(el.querySelectorAll(
      '.msm-resources-pane, .mre-root, .mre-tray, .mre-tray-content, .mre-results-body',
    )).filter(x => x.scrollWidth > x.clientWidth + 1).map(x => x.className))
    assert.deepEqual(overflow, [])
  }
  const original = await modal.boundingBox()
  const waitForOriginalWidth = () =>
    page.waitForFunction(width => document.querySelector('.media-work-modal')?.getBoundingClientRect().width === width, original.width)
  const before = await visibleResultsHeight()
  const backgroundScroll = await page.evaluate(() => window.scrollY)
  await button('筛选').click()
  await panel.waitFor()
  if (wide) {
    // The tray is attached before the dialog finishes widening. Measure both
    // edges in the same frame, even when screenshots are disabled.
    await page.waitForFunction(() => {
      const main = document.querySelector('.media-work-modal .mre-root')
      const side = main?.querySelector('.mre-filter-tray')
      return side && side.getBoundingClientRect().left >= main.getBoundingClientRect().right
    })
  }
  await shot('filters')
  await noOverflow()
  assert.equal(await trigger.getAttribute('aria-expanded'), 'true')
  assert.ok((await visibleResultsHeight()) >= before - 45)
  if (wide) {
    assert.ok(await firstRowVisible())
    await panelContent.hover()
    await page.mouse.wheel(0, 250)
    await page.waitForFunction(() => document.querySelector('.mre-tray-content').scrollTop > 0)
    assert.equal(await scrolled(scroller), 0)
  } else {
    assert.equal(await panelContent.evaluate(el => el.clientHeight), await panelContent.evaluate(el => el.scrollHeight))
    assert.equal(await visibleResultsHeight(), await scroller.evaluate(el => el.clientHeight))
    assert.ok((await panel.boundingBox()).y < (await scroller.boundingBox()).y + (await scroller.boundingBox()).height)
  }

  // Filters update in place and can be combined without a new upstream search.
  await button('4K').click()
  await button('查看 24 条结果').waitFor({ state: 'attached' })
  assert.equal(await rows.count(), 24)
  if (kind === 'tv') {
    await panel.getByLabel('起集').fill('3')
    await panel.getByLabel('止集').fill('9')
    await button('查看 4 条结果').waitFor({ state: 'attached' })
    assert.deepEqual(await modal.locator('.mrr-ep-badge').allTextContents(), ['S01E03', 'S01E05', 'S01E07', 'S01E09'])
    await panel.getByLabel('止集').clear()
    await panel.getByLabel('起集').clear()
  }
  await panel.getByLabel('包含词').fill('国语')
  await panel.getByLabel('排除词').fill('预告')
  await button('查看 24 条结果').waitFor({ state: 'attached' })
  assert.ok(await panel.getByLabel('排除词').evaluate(el => {
    const r = el.getBoundingClientRect()
    return document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2) === el
  }), 'the filter footer must not obscure the focused input')
  await shot('filtered')
  await noOverflow()
  assert.equal(requests.length, 1)

  // The list remains usable with the tray open. Mobile has one continuous scroll
  // path from the controls through the filters to the rows.
  const listBox = await scroller.boundingBox()
  await page.mouse.move(listBox.x + 25, listBox.y + listBox.height - 30)
  const beforeWheel = await scrolled(scroller)
  const panelTop = (await panel.boundingBox()).y
  await page.mouse.wheel(0, 450)
  await page.waitForFunction(y => document.querySelector('.mre-root').scrollTop > y + 50, beforeWheel)
  if (wide) assert.equal((await panel.boundingBox()).y, panelTop)
  else assert.ok((await panel.boundingBox()).y < panelTop)
  assert.equal(await page.evaluate(() => window.scrollY), backgroundScroll)
  await rows.nth(7).getByRole('checkbox').check()
  await modal.getByText('已选 1 项').waitFor()
  await rows.nth(7).getByRole('checkbox').uncheck()
  assert.ok(await panel.isVisible())
  await button('查看 24 条结果').click()
  await panel.waitFor({ state: 'detached' })
  await waitForOriginalWidth()
  assert.equal(await rows.count(), 24)
  assert.equal(await trigger.getAttribute('aria-expanded'), 'false')
  assert.ok(await firstRowVisible())

  await trigger.click()
  await panel.getByLabel('包含词').fill('NOT_A_MATCH')
  await button('查看 0 条结果').waitFor({ state: 'attached' })
  await button('清空全部筛选').click()
  await button('查看 48 条结果').waitFor({ state: 'attached' })
  await page.keyboard.press('Escape')
  await panel.waitFor({ state: 'detached' })
  assert.ok(await modal.isVisible())
  assert.equal(await trigger.evaluate(el => document.activeElement === el), true)

  await trigger.click()
  await button('1080P+').click()
  await button(/^检索源/).click()
  assert.equal(await panel.count(), 0)
  assert.equal(await modal.locator('.mre-tray').count(), 1)
  await button('检索站点 7').click()
  assert.equal(requests.length, 1)
  await button('重新搜源').click()
  await modal.locator('.mre-tray').waitFor({ state: 'detached' })
  await modal.getByRole('button', { name: '搜源', exact: true }).waitFor()
  assert.equal(requests.length, 2)
  assert.ok(requests[1].sources.includes('rss:6'))
  await trigger.click()
  await modal.getByRole('tab', { name: /订阅追更/ }).click()
  await waitForOriginalWidth()
  await modal.getByRole('tab', { name: /找资源/ }).click()
  assert.equal(await panel.count(), 0)
  await button('移除筛选：1080P+').click()
  assert.equal(requests.length, 2)
  await page.keyboard.press('Escape')
  await modal.waitFor({ state: 'hidden' })
  assert.deepEqual(errors, [])
  await page.close()
  console.log(kind, viewport.width, 'filters, wheel scrolling, sources and tab switch passed')
}

async function verifySeasonYears(viewport) {
  const media = {
    source: 'tmdb', kind: 'tv', tmdb_id: 64840, title: '信号', year: 2016,
    original_title: '시그널', imdb_id: 'tt5332206', aka: ['Signal', '信號'],
  }
  const seasons = [{ season_number: 1, episode_count: 16 }, { season_number: 2, episode_count: 8 }]
  // An older server omits false. Both wire formats must keep a late season selectable.
  const items = [
    ['S01E01', 2016, false], ['S02E01', 2026, false], ['S02E02', 2026], ['S02E03', 2014],
  ].map(([label, year, mismatch], i) => ({
    kind: 'magnet', info_hash: String(i + 1).repeat(40), title: `Signal.${year}.${label}.1080p`,
    sources: ['rss:1'], source_names: ['测试源'], matched: true, actionable: true, library_status: 'new',
    year_mismatch: mismatch,
    parsed: {
      season: Number(label.slice(1, 3)), episode: Number(label.slice(4)), episode_label: label,
      has_episode: true, detected_year: year, quality: { resolution: 1080 },
    },
  }))
  for (const [i, title] of ['谷雨 (2026) 第5-6集 · 展开灭口的信号', '心动的信号 第二季', '识骨寻踪 · 信号中断'].entries()) {
    items.push({
      ...items[0], title, info_hash: '115:unrelated' + i, kind: 'share115', share_url: 'https://fixture.invalid/' + i,
      matched: false, actionable: false, filter_reason: '片名与所选作品不符',
      parsed: { season: 2, episode: i + 4, has_episode: true, quality: {} },
    })
  }
  const { page, modal, requests, errors, shot } = await fixture(viewport, 'tv', { media, items, seasons })
  const rows = modal.locator('.mrr-row')
  assert.equal(await rows.count(), 3)
  assert.equal(await modal.getByRole('button', { name: /^验链/ }).count(), 0)
  assert.equal(await rows.filter({ hasText: /谷雨|心动的信号|识骨寻踪/ }).count(), 0)
  await modal.getByRole('button', { name: '全部 (7)', exact: true }).click()
  assert.equal(await rows.filter({ hasText: /谷雨|心动的信号|识骨寻踪/ }).count(), 3)
  assert.equal(await modal.getByText('片名与所选作品不符', { exact: true }).count(), 3)
  await modal.getByRole('button', { name: '匹配 (3)', exact: true }).click()
  assert.deepEqual(await modal.locator('.mrr-year-warn').allTextContents(), ['年份不符 · 2014'])
  await rows.first().getByRole('checkbox').check()
  await modal.getByRole('button', { name: '全选当前有效' }).click()
  assert.deepEqual(await modal.locator('.mrr-row.selected .mrr-ep-badge').allTextContents(), ['S02E01', 'S02E02'])
  await modal.getByRole('button', { name: '清空', exact: true }).click()
  await modal.getByRole('button', { name: '隐藏错年 (1)' }).click()
  assert.deepEqual(await rows.locator('.mrr-ep-badge').allTextContents(), ['S02E01', 'S02E02'])
  await shot('signal-season-two')
  await modal.getByRole('button', { name: /第 1 季/ }).click()
  assert.deepEqual(await rows.locator('.mrr-ep-badge').allTextContents(), ['S01E01'])
  await modal.getByRole('button', { name: '全部季' }).click()
  assert.equal(await rows.count(), 3)
  assert.equal(requests.length, 1)
  assert.equal(requests[0].expected_year, 2016)
  assert.equal(requests[0].tmdb_id, media.tmdb_id)
  assert.equal(requests[0].media_title, media.title)
  assert.equal(requests[0].original_title, media.original_title)
  assert.deepEqual(requests[0].media_aliases, media.aka)
  await Promise.all([
    page.waitForResponse(r => r.url().endsWith('/api/v1/rss/search') && r.request().postDataJSON().query === 'Signal'),
    modal.getByRole('button', { name: 'Signal', exact: true }).click(),
  ])
  assert.equal(requests.at(-1).media_title, media.title)
  assert.equal(requests.at(-1).tmdb_id, media.tmdb_id)
  assert.deepEqual(errors, [])
  await page.close()
  console.log('work identity, raw results, long-gap season, year filtering and batch selection passed', viewport.width)
}

async function verifyMovieYearsWithoutTmdbId() {
  const media = { source: 'douban', kind: 'movie', douban_id: '100226', title: '怒火救援', year: 2026 }
  const items = makeItems('movie').slice(0, 2)
  items[0].title = 'Man.on.Fire.2026.1080p'
  items[1].title = 'Man.on.Fire.2004.2160p'
  const { page, modal, requests, errors } = await fixture({ width: 1280, height: 720 }, 'movie', { media, items })
  assert.equal(requests[0].tmdb_id, undefined)
  assert.equal(requests[0].tmdb_kind, 'movie')
  assert.equal(requests[0].expected_year, 2026)
  assert.deepEqual(await modal.locator('.mrr-year-warn').allTextContents(), ['年份不符 · 2004'])
  assert.deepEqual(errors, [])
  await page.close()
  console.log('movie year guard without TMDB ID passed')
}

try {
  await verifySeasonYears({ width: 1366, height: 768 })
  await verifySeasonYears({ width: 390, height: 844 })
  await verifyMovieYearsWithoutTmdbId()
  await verify({ width: 1366, height: 768 }, 'tv')
  await verify({ width: 390, height: 844 }, 'tv')
  await verify({ width: 1280, height: 720 }, 'movie')
} finally {
  await browser.close()
}

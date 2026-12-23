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

async function fixture(viewport, kind) {
  const page = await browser.newPage({ viewport, reducedMotion: 'reduce', serviceWorkers: 'block' })
  page.setDefaultTimeout(15000)
  const errors = [], requests = []
  const media = { ...work, kind }
  const items = makeItems(kind)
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
        ...media, tmdb_resolved: true, suggested_query: media.title,
        seasons: kind === 'tv' ? [{ season_number: 1, episode_count: 48 }] : [],
      }
    }
    if (pathname === '/api/v1/rss/search') {
      requests.push(req.postDataJSON())
      json = { items, source_results: [], groups: [] }
    }
    return route.fulfill({ json })
  })
  await page.goto(base + '/search?q=' + encodeURIComponent(work.title))
  await page.getByRole('button', { name: '找资源', exact: true }).click()
  const modal = page.getByRole('dialog', { name: work.title })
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
  await shot('filters')
  await noOverflow()
  assert.equal(await trigger.getAttribute('aria-expanded'), 'true')
  assert.ok((await visibleResultsHeight()) >= before - 45)
  if (wide) {
    const side = await panel.boundingBox()
    const main = await scroller.boundingBox()
    assert.ok(side.x >= main.x + main.width)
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

try {
  await verify({ width: 1366, height: 768 }, 'tv')
  await verify({ width: 390, height: 844 }, 'tv')
  await verify({ width: 1280, height: 720 }, 'movie')
} finally {
  await browser.close()
}

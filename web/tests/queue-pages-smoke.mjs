import assert from 'node:assert/strict'

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || 'playwright')
const base = process.env.BASE_URL || 'http://127.0.0.1:29527'
const browser = await chromium.launch({
  headless: true, executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH, args: ['--no-sandbox'],
})

try {
  for (const width of [1440, 390]) {
    const page = await browser.newPage({ viewport: { width, height: 900 } })
    page.setDefaultTimeout(7000)
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    await page.route('**/api/v1/**', async route => {
      const url = new URL(route.request().url())
      const limit = Number(url.searchParams.get('limit') || 25)
      const offset = Number(url.searchParams.get('offset') || 0)
      const stats = { all: 530, attention: 0, failed: 0, offset }
      const rows = Array.from({ length: Math.max(0, Math.min(limit, stats.all - offset)) }, (_, i) => {
        const id = 'item-' + (offset + i + 1)
        return { id, remote_id: id, hash: id, filename: id, title: id, name: id, status: 'completed', size_bytes: 1 }
      })
      let json = { items: [] }
      switch (url.pathname) {
        case '/api/v1/session':
          json = { authenticated: true, role: 'admin', csrf: 'test' }
          break
        case '/api/v1/executions':
        case '/api/v1/deletion-reviews':
          json = { items: url.searchParams.get('status') === 'all' ? rows : [], stats }
          break
        case '/api/v1/records/organization':
          json = { items: rows, total: stats.all }
          break
        case '/api/v1/qb/tasks':
          json = { tasks: rows.map(r => ({ ...r, status: 'downloading' })), counts: { all: stats.all, downloading: stats.all } }
          break
        case '/api/v1/uploads':
          json = { items: rows, counts: { all: stats.all, completed: stats.all, active: 0, failed: 0 } }
          break
      }
      await route.fulfill({ json })
    })
    async function check(selector) {
      const rows = page.locator(selector)
      await rows.nth(24).waitFor()
      await page.locator('.list-pager').getByRole('button', { name: '末页' }).click()
      await rows.filter({ hasText: 'item-530' }).first().waitFor()
      assert.equal(await rows.count(), 5)
    }
    await page.goto(base + '/library/attention')
    await page.getByRole('button', { name: /全部执行步.*530/ }).click()
    await check('.exec-card')
    await page.getByRole('tab', { name: /删除保护待审/ }).click()
    await page.getByRole('button', { name: /全部记录.*530/ }).click()
    await check('.review-card')
    await page.goto(base + '/library/records')
    await check('.record-table tbody tr')
    await page.goto(base + '/ingest/qbit')
    await check('.qb-row')
    await page.goto(base + '/ingest/uploads')
    await check('.remote-uploads tbody tr')
    assert.deepEqual(errors, [])
    console.log('Queue paging OK: all five lists reached item 530 at width', width)
    await page.close()
  }
} finally {
  await browser.close()
}

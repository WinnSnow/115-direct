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
    let count = 121
    page.on('pageerror', e => errors.push(e.message))
    await page.route('**/api/v1/**', async route => {
      const url = new URL(route.request().url())
      let json = { items: [] }
      if (url.pathname === '/api/v1/session') json = { authenticated: true, role: 'admin', csrf: 'test' }
      if (['/api/v1/files/strm', '/api/v1/files/115'].includes(url.pathname)) {
        const path = url.searchParams.get('path') || ''
        const entries = Array.from({ length: count }, (_, i) => {
          const name = '沧元图.S01E' + String(i + 1).padStart(2, '0') + '.strm'
          return { name, path: name, id: name, directory: false }
        }).sort((a, b) => a.name.localeCompare(b.name))
        json = { path, entries }
      }
      await route.fulfill({ json })
    })
    await page.goto(base + '/library/files')
    const names = page.locator('.file-name-text')
    const pager = page.locator('.list-pager').first()
    const nav = label => pager.getByRole('button', { name: label, exact: true }).click()
    await names.first().waitFor()
    assert.equal(await names.count(), 50)
    await page.locator('.file-row input').first().check()
    await nav('下一页')
    assert.match(await names.last().innerText(), /E100\.strm/)
    assert.match(await page.locator('.selection-bar').innerText(), /含其他页/)
    await nav('末页')
    assert.equal(await names.count(), 21)
    assert.match(await names.last().innerText(), /E121\.strm/)
    assert(await pager.getByRole('button', { name: '下一页' }).isDisabled())
    const jump = pager.getByLabel('跳转页码')
    await jump.fill('1')
    await jump.press('Enter')
    assert(await page.locator('.file-row input').first().isChecked())
    await pager.locator('select').selectOption('100')
    assert.equal(await names.count(), 100)
    const filter = page.getByPlaceholder('筛选当前目录…')
    await filter.fill('e120')
    assert.equal(await names.count(), 1)
    assert.match(await names.first().innerText(), /E120\.strm/)
    assert.equal(await page.locator('.selection-bar').count(), 0)
    await filter.fill('')
    await nav('下一页')
    count = 90
    await page.getByTitle('刷新目录').click()
    await names.nth(89).waitFor()
    assert.equal(await jump.inputValue(), '1')
    assert.equal(await pager.evaluate(n => n.scrollWidth <= n.clientWidth + 1), true)
    count = 121
    for (const name of ['本地 · 待整理', '115 网盘']) {
      await page.getByRole('tab', { name, exact: true }).click()
      await names.nth(99).waitFor()
      await nav('下一页')
      assert.match(await names.first().innerText(), /E101\.strm/)
    }
    assert.deepEqual(errors, [])
    await page.close()
  }
  console.log('Directory paging OK: desktop + mobile, E99–121, filter, selection, refresh, all scopes')
} finally {
  await browser.close()
}

import assert from 'node:assert/strict'
import { mkdir } from 'node:fs/promises'
const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || 'playwright')
const host = process.env.BASE_URL || 'http://127.0.0.1:29527'
const output = process.env.SCREENSHOT_DIR
if (output) await mkdir(output, { recursive: true })
const browser = await chromium.launch({ executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH, headless: true, args: ['--no-sandbox','--disable-dev-shm-usage'] })
try {
  for (const width of [1440, 390]) {
    const page = await browser.newPage({ viewport: { width, height: 1024 } })
    page.setDefaultTimeout(12000)
    const errors = [], actions = []
    const settings = { auto: true, detect: true, utf8: true, refresh: false, formats: ['srt','ass','ssa','vtt'] }
    const progress = { running: false, written: 1, done: 1, total: 1, reused: 0, empty: 0, failed: 0, protected: 0 }
    const items = ['synced', 'empty', 'failed', 'protected'].map((status, i) => ({
      status, output: '电视剧/演示剧场/Season 01/演示剧场 - S01E0' + (i+1) + ' - 第 ' + (i+1) + ' 集.strm',
      remote_id: String(i+1), updated_at: new Date().toISOString(),
      tracks: i ? [] : [{ label: '简英', state: 'written', file: '演示剧场 - S01E01 - 第 1 集.简英.zh.ass', source: 'DemoShow.S01E01.2160p.Web-DL.ASS', source_id: '1', bytes: 34211, encoding:'UTF-8' }],
      reason: ['', '没有与当前版本同名的所选格式字幕', '字幕大小或 SHA1 不符，保留本地文件', '保留已有或手动修改的字幕'][i],
    }))
    page.on('pageerror', e => errors.push(e.message))
    await page.route('**/api/v1/**', async route => {
      const req = route.request()
      const { pathname, searchParams } = new URL(req.url())
      let json = { items: [] }
      if (pathname === '/api/v1/session') json = { authenticated: true, role: 'admin', csrf:'fixture' }
      if (pathname === '/api/v1/subtitles') {
        const visible = items.filter(x => x.output.includes(searchParams.get('q')) && ['all',x.status].includes(searchParams.get('status')))
        json = { settings, progress, items: visible, total:visible.length, summary: { total: 4, synced: 1, tracks: 1, bytes:34211, failed:1, pending:0, protected:1, empty:1 } }
      } else if (pathname.startsWith('/api/v1/subtitles/')) {
        assert.equal(req.headers()['x-csrf-token'], 'fixture')
        const body = req.postDataJSON()
        actions.push(body)
        if (pathname.endsWith('/settings')) {
          Object.assign(settings, body)
          json = settings
        } else {
          progress.running = pathname.endsWith('/sync')
          json = progress
        }
      }
      await route.fulfill({ json })
    })
    await page.goto(host+'/policies/subtitles')
    await page.getByText('外挂字幕同步', { exact: true }).waitFor()
    await page.locator('.record summary').first().click()
    await page.getByText(/115 · DemoShow/).waitFor()
    if (output) await page.screenshot({ path:output+'/sub-'+width+'.png', fullPage:true })
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth+1), true)
    await page.getByRole('switch',{ name: '主动刷新 Jellyfin' }).click()
    const button = name => page.getByRole('button', {name, exact:true})
    await button('保存策略').click()
    await button('补全缺失').click()
    await button('停止任务').click()
    await page.getByRole('searchbox').fill('S01E03')
    await page.waitForFunction(() => document.querySelectorAll('.record').length===1)
    await button('重试').click()
    await button('停止任务').click()
    assert.equal(actions[0].refresh, true)
    assert.equal(actions[1].scope, 'missing')
    assert.deepEqual(actions[3], { scope:'item',remote_id:'3' })
    assert.deepEqual(errors,[])
    console.log('subtitles', width, 'passed')
    await page.close()
  }
} finally { await browser.close() }

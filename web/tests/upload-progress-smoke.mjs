import assert from 'node:assert/strict'
import { mkdir } from 'node:fs/promises'

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || 'playwright')
const base = process.env.BASE_URL || 'http://127.0.0.1:29527'
const output = process.env.SCREENSHOT_DIR || '/tmp/115-direct-upload-screenshots'
await mkdir(output, { recursive: true })
const browser = await chromium.launch({
  executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH,
  headless: true,
  args: ['--no-sandbox'],
})
const MiB = 1024 ** 2
const total = 4500 * MiB
const filename = 'Tulsa.King.S04E10.2160p.WEB.H265-CAKES.mkv'
const today = new Date().toISOString()
try {
  for (const width of [1440, 390]) {
    const page = await browser.newPage({ viewport: { width, height: 960 } })
    page.setDefaultTimeout(11000)
    const errors = [], writes = [], syncs = []
    let sent = 1800 * MiB
    let speed = 5.5 * MiB
    let stage = 'transferring'
    let uploadRequests = 0
    let taskRequests = 0
    page.on('pageerror', e => errors.push(e.message))
    await page.route('**/api/v1/**', async route => {
      const req = route.request()
      const url = new URL(req.url())
      if (req.method() !== 'GET') writes.push(url.pathname)
      const progress = { stage, method: 'multipart', channel: 'cookie', uploaded_bytes: sent, total_bytes: total, bytes_per_second: speed, completed_files: stage === 'completed' ? 1 : 0 }
      let json = { items: [] }
      if (url.pathname === '/api/v1/session') json = { authenticated: true, role: 'admin', csrf: 'fixture' }
      if (url.pathname === '/api/v1/qb/tasks') {
        taskRequests++
        if (url.searchParams.get('sync') === '1') syncs.push(url.pathname)
        const status = url.searchParams.get('status')
        const item = {
          title: '塔尔萨之王 · S04E10 · 4K', hash: '0123456789abcdef0123456789abcdef01234567',
          size_bytes: total, total_files: 1, uploaded_files: 0, status: 'uploading', tag: '115-direct',
          upspeed: 2 * MiB, dlspeed: 0, qb_state: 'uploading', progress: 100, completed_at: today,
          created_at: today, updated_at: today, upload_progress: progress,
        }
        json = {
          tasks: ['all', 'uploading'].includes(status) ? [item] : [],
          counts: { all: 1, downloading: 0, uploading: 1, uploaded: 0, failed: 0, cleaned: 0 },
          config: { enabled: true, url: 'http://example.invalid', username: 'fixture', tag: '115-direct', cleanup_after_hours: 72 },
        }
      }
      if (url.pathname === '/api/v1/uploads') {
        uploadRequests++
        json = { items: [
          { id: 'transfer', filename, size: total, status: 'uploading', channel: 'auto', created_at: today, upload_progress: progress },
          { id: 'rapid', filename: 'Movie.2026.1080p.mkv', size: 800 * MiB, status: 'completed', channel: 'cookie', rapid: true, created_at: today,
            upload_progress: { ...progress, stage: 'completed', method: 'rapid', total_bytes: 800 * MiB, uploaded_bytes: 800 * MiB, bytes_per_second: 0, completed_files: 1 } },
        ] }
      }
      if (url.pathname === '/api/v1/upload/settings') json = { enabled: true, target_cid: '1', channel: 'auto', local_dir: '/media/115-upload' }
      await route.fulfill({ json })
    })
    const meter = page.locator('.upload-meter')
    async function checkMeter(where) {
      await meter.getByText('115 分片上传').waitFor()
      assert.equal(await meter.count(), 1)
      assert.equal(await meter.locator('.meter-speed').innerText(), '5.5 MiB/s')
      assert.equal(await meter.getByRole('progressbar').getAttribute('aria-valuenow'), '40')
      assert.match(await meter.innerText(), /1.76 GiB \/ 4.39 GiB/)
      assert.match(await meter.innerText(), /预计剩余/)
      const box = await meter.boundingBox()
      assert.ok(box && box.x >= 0 && box.x + box.width <= width && box.width > 200, where + ': ' + JSON.stringify(box))
      const section = where === 'qb' ? page.locator('.qb-row') : page.locator('.remote-uploads')
      await section.evaluate(el => el.scrollIntoView({ block: 'center' }))
      await section.screenshot({ path: output + '/upload-' + where + '-' + width + '.png' })
    }
    await page.goto(base + '/ingest/qbit')
    await page.getByRole('tab', { name: /上传 115 中.*1/ }).click()
    await checkMeter('qb')
    assert.match(await page.locator('.qb-meta').innerText(), /qB 做种 2.0 MB\/s/)
    assert.doesNotMatch(await page.locator('.qb-row').innerText(), /100.0%/)
    assert.equal(await page.locator('.qb-row').getByRole('button', { name: '重试上传' }).count(), 0)
    const before = taskRequests
    sent = total / 2
    speed = 0
    await meter.getByText('50.0%').waitFor()
    assert.ok(taskRequests > before)
    assert.equal(await meter.locator('.meter-speed').innerText(), '0 B/s')
    assert.doesNotMatch(await meter.innerText(), /预计剩余/)
    assert.equal(syncs.length, 1)
    stage = 'confirming'
    sent = total
    await meter.getByText('等待 115 确认').waitFor()
    assert.equal(await meter.locator('.meter-speed').count(), 0)
    stage = 'registration_failed'
    await meter.getByText('已上传，本地登记失败').waitFor()
    assert.equal(await page.locator('.qb-row').getByRole('button', { name: '重试上传' }).count(), 1)
    stage = 'completed'
    await page.locator('.qb-row').getByText('已回传 · 待同步').waitFor()
    assert.equal(await page.locator('.qb-row').getByRole('button', { name: '重试上传' }).count(), 0)
    stage = 'transferring'
    sent = 1800 * MiB
    speed = 5.5 * MiB
    await page.getByTitle('本地上传', { exact: true }).click()
    await checkMeter('local')
    const after = taskRequests
    assert.equal(await page.locator('.remote-uploads').getByText('秒传', { exact: true }).count(), 1)
    sent = total / 2
    await meter.getByText('50.0%').waitFor()
    assert.ok(uploadRequests >= 2)
    assert.equal(taskRequests, after)
    assert.deepEqual(writes, [])
    assert.deepEqual(errors, [])
    console.log('Both upload views, polling, speed, ETA, stages and retry controls passed', width)
    await page.close()
  }
} finally {
  await browser.close()
}

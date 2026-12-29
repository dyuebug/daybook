// node tools/page-lifecycle-smoke.cjs artifacts/<独立构建目录>/daybook.exe
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const { mkdtempSync } = require('node:fs')
const path = require('node:path')
const assert = require('node:assert/strict')
const { start, client } = require('./habit-home-smoke.cjs')

async function navigation(page) {
  const result = await page.evaluate(async () => {
    const { navigate, currentPage } = await import('/app/navigation.js')
    const { s } = await import('/shared/state.js')
    const original = window.fetch
    const initial = s.instance
    let reads = 0, info = 0, unpaired = false, oldSignal
    const entered = Promise.withResolvers(), release = Promise.withResolvers()
    const timeout = setTimeout(() => entered.reject(Error('聚焦刷新未触发')), 5000)
    window.addEventListener('daybook:unpair', () => { unpaired = true }, { once: true })
    window.fetch = async (url, options) => {
      if (url === '/api/info') {
        info++
        oldSignal = options.signal
        entered.resolve()
        await release.promise
        return Response.json({ instance: 'obsolete', today: '1900-01-01' })
      }
      if (url.startsWith('/api/list?')) reads++
      return original(url, options)
    }
    try {
      window.dispatchEvent(new Event('focus'))
      window.dispatchEvent(new Event('focus'))
      await entered.promise
      await navigate('water')
      await navigate('home')
      const input = document.querySelector('#quick-title')
      input.value = '新页面草稿'
      release.resolve()
      await new Promise(resolve => setTimeout(resolve, 0))
      const stale = s.instance !== initial || s.today === '1900-01-01' || !input.isConnected
      reads = 0
      const notify = instance => window.dispatchEvent(new CustomEvent('daybook:health-change', { detail: { instance } }))
      notify('other')
      await Promise.resolve()
      const foreignReads = reads
      notify(initial)
      notify(initial)
      await Promise.resolve()
      const deadline = performance.now() + 5000
      while (currentPage().view.busy) {
        if (performance.now() > deadline) throw Error('通知刷新超时')
        await new Promise(resolve => setTimeout(resolve, 10))
      }
      const draft = document.querySelector('#quick-title').value
      return { info, reads, foreignReads, cancelled: oldSignal?.aborted, stale, unpaired, draft }
    } finally {
      clearTimeout(timeout)
      window.fetch = original
    }
  })
  assert.deepEqual(result, {
    info: 1, reads: 1, foreignReads: 0, cancelled: true, stale: false, unpaired: false, draft: '新页面草稿',
  })
}

async function receipts(page, api) {
  const { today } = await api('info')
  const tasks = async title => (await api('list?kind=task&day=' + today)).filter(row => row.title === title).length
  async function submit(title, message) {
    const input = page.locator('#quick-title')
    await input.fill(title)
    await input.press('Enter')
    await page.locator('#toast.visible').filter({ hasText: message }).waitFor()
  }
  await page.route('**/api/list?**', route => route.abort(), { times: 1 })
  await submit('刷新故障', '待办已添加，列表刷新失败')
  assert.equal(await tasks('刷新故障'), 1)
  await page.route('**/api/save', async route => {
    const response = await route.fetch()
    assert.equal(response.ok(), true)
    await route.abort()
  }, { times: 1 })
  await submit('回执丢失', '写入结果未知')
  assert.equal(await tasks('回执丢失'), 1)
  await page.route('**/api/save', route => route.fulfill({
    status: 409, json: { code: 'VERSION_CONFLICT', error: '版本已改变' },
  }), { times: 1 })
  await submit('明确拒绝', '版本已改变')
  assert.equal(await tasks('明确拒绝'), 0)
}

async function main() {
  const root = path.resolve(__dirname, '..')
  const exe = path.resolve(process.argv[2])
  const dir = mkdtempSync(path.join(root, 'artifacts', 'page-lifecycle-'))
  const app = spawn(exe, ['-dev', '-port', '0', '-data', dir], { cwd: root, windowsHide: true })
  let browser
  try {
    const url = await start(app)
    browser = await chromium.launch({ channel: 'msedge', headless: true })
    const page = await browser.newPage({ serviceWorkers: 'block' })
    page.setDefaultTimeout(8000)
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    await page.goto(url + '/#home')
    await page.locator('#quick-title').waitFor()
    await navigation(page)
    await receipts(page, client(url))
    assert.deepEqual(errors, [])
    console.log('通过切页、草稿、通知合并及写入回读检查')
  } finally {
    try { await browser?.close() } finally { app.kill() }
  }
}

main().catch(err => { console.error(err); process.exitCode = 1 })

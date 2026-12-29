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
  await page.route('**/api/save', route => route.fulfill({ status: 200, json: {} }), { times: 1 })
  await submit('缺少回执', '写入结果未知')
  assert.equal(await tasks('缺少回执'), 0)
  assert.equal(await page.locator('#quick-title').inputValue(), '缺少回执')
}

async function pendingEditor(page, api) {
  const { today } = await api('info')
  const title = '保存中切页'
  const release = Promise.withResolvers()
  await page.route('**/api/save', async route => {
    const response = await route.fetch()
    await release.promise
    await route.fulfill({ response })
  }, { times: 1 })
  try {
    await page.locator('#quick [data-act="new:task"]').click()
    await page.locator('#editor [name=title]').fill(title)
    const started = page.waitForRequest('**/api/save')
    await page.locator('#editor .primary').click()
    await started
    await page.evaluate(() => { location.hash = 'water' })
    await page.locator('#side .selected[data-act="go:water"]').waitFor()
    release.resolve()
    await page.locator('#toast.visible').filter({ hasText: '已保存待办' }).waitFor()
    assert.equal((await api('list?kind=task&day=' + today)).filter(row => row.title === title).length, 1)
    assert.equal(await page.locator('#editor').isVisible(), false, '保存成功应关闭原编辑器')
    await page.goBack()
    await page.locator('#quick-title').waitFor()
  } finally {
    release.resolve()
  }
}

async function pendingQuick(page, api) {
  const { today } = await api('info')
  const input = page.locator('#quick-title'), title = '刷新前的在途待办'
  const release = Promise.withResolvers()
  let saves = 0
  const hold = async route => {
    saves++
    const response = await route.fetch()
    await release.promise
    await route.fulfill({ response })
  }
  await page.route('**/api/save', hold)
  try {
    await input.fill(title)
    const started = page.waitForRequest('**/api/save')
    await input.press('Enter')
    await started
    await page.evaluate(async () => {
      const { s } = await import('/shared/state.js')
      const { currentPage } = await import('/app/navigation.js')
      window.dispatchEvent(new CustomEvent('daybook:health-change', { detail: { instance: s.instance } }))
      await Promise.resolve()
      const deadline = performance.now() + 5000
      while (currentPage().view.busy) {
        if (performance.now() > deadline) throw Error('在途通知刷新超时')
        await new Promise(resolve => setTimeout(resolve, 10))
      }
    })
    await input.press('Enter')
    release.resolve()
    await page.locator('#toast.visible').filter({ hasText: '待办已添加' }).waitFor()
    const tasks = (await api('list?kind=task&day=' + today)).filter(row => row.title === title)
    assert.equal(tasks.length, 1, '后台刷新后不得重复提交在途待办')
    assert.equal(saves, 1)
    assert.equal(await input.inputValue(), '')
  } finally {
    release.resolve()
    await page.unroute('**/api/save', hold)
  }
}

async function staleHome(page, api) {
  const { today } = await api('info')
  const input = page.locator('#quick-title')
  const title = '日期切换失败后的待办'
  await input.fill(title)
  await page.route('**/api/list?**', route => route.abort(), { times: 1 })
  await page.locator('.hero [data-act="next"]').click()
  await page.locator('#toast.visible').waitFor()
  assert.equal(await input.inputValue(), title)
  const saving = page.waitForRequest('**/api/save')
  await input.press('Enter')
  const savedDay = (await saving).postDataJSON().date
  await page.locator('#toast.visible').filter({ hasText: '待办已添加' }).waitFor()
  const count = (await api('list?kind=task&day=' + today)).filter(row => row.title === title && row.date === today).length

  // 等旧按钮恢复，表明动态导入、数据读取和打开弹窗的逻辑都已返回。
  const release = Promise.withResolvers()
  await page.route('**/pages/countdown/page.js', async route => {
    await release.promise
    await route.continue()
  }, { times: 1 })
  const button = await page.locator('.panel-count [data-act="new:count"]').first().elementHandle()
  try {
    const entering = page.waitForRequest('**/pages/countdown/page.js')
    await button.click()
    await entering
    await page.locator('#side [data-act="go:water"]').click()
    await page.locator('#side .selected[data-act="go:water"]').waitFor()
  } finally {
    release.resolve()
  }
  await page.waitForFunction(el => !el.disabled, button)
  assert.deepEqual({ savedDay, count, leaked: await page.locator('#modal').isVisible() },
    { savedDay: today, count: 1, leaked: false })
  await page.goBack()
  await input.waitFor()
  await page.locator('.panel-count [data-act="new:count"]').first().click()
  await page.locator('#modal[open]').waitFor()
  await page.keyboard.press('Escape')
  await page.locator('#modal[open]').waitFor({ state: 'detached' })
}

async function pendingDay(page) {
  const input = page.locator('#quick-title'), title = '切日中不提交'
  const release = Promise.withResolvers()
  const writes = []
  const track = request => {
    if (request.method() === 'POST' && /\/api\/(save|health)$/.test(request.url())) writes.push(request.url())
  }
  await input.fill(title)
  await page.route('**/api/list?**', async route => {
    await release.promise
    await route.continue()
  }, { times: 1 })
  page.on('request', track)
  try {
    const entering = page.waitForRequest('**/api/list?**')
    await page.locator('.hero [data-act="next"]').click()
    await entering
    await input.press('Enter')
    await page.locator('#toast.visible').filter({ hasText: '页面正在切换' }).waitFor()
    await page.locator('.metric.water [data-act="drink"]').click()
    const returning = page.waitForResponse('**/api/list?**')
    await page.locator('.hero [data-act="prev"]').click()
    await returning
    await page.waitForFunction(async () => !(await import('/app/navigation.js')).currentPage().view.busy)
    assert.deepEqual(writes, [])
    assert.equal(await input.inputValue(), title)
  } finally {
    release.resolve()
    page.off('request', track)
  }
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
    await staleHome(page, client(url))
    await navigation(page)
    await pendingEditor(page, client(url))
    await receipts(page, client(url))
    await pendingQuick(page, client(url))
    await pendingDay(page)
    assert.deepEqual(errors, [])
    console.log('通过切页、草稿、通知合并及写入回读检查')
  } finally {
    try { await browser?.close() } finally { app.kill() }
  }
}

main().catch(err => { console.error(err); process.exitCode = 1 })

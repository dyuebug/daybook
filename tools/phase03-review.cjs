// 只接受 artifacts 子目录中的单程序，或同一批次的后端与分离前端。
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { start, client } = require('./habit-home-smoke.cjs')
const root = fs.realpathSync(path.join(__dirname, '../artifacts'))
const dev = process.argv.includes('--dev')
const bins = process.argv
  .slice(2)
  .filter((s) => s !== '--dev')
  .map((f) => fs.realpathSync(f))
assert.ok(
  [1, 2].includes(bins.length) &&
    bins.every(
      (f) => f.startsWith(root + path.sep) && path.dirname(f) === path.dirname(bins[0]) && path.dirname(f) !== root,
    ),
)
const dir = fs.mkdtempSync(path.join(root, 'review-history-'))
const children = []
async function service(file, args) {
  const proc = spawn(file, ['-port', '0', ...args], { cwd: dir, windowsHide: true })
  children.push(proc)
  return start(proc)
}
async function main() {
  let browser
  try {
    let url = await service(bins[0], ['-data', dir])
    if (bins.length === 2)
      url = await service(bins[1], [
        '-dir',
        dev ? path.resolve(__dirname, '../frontend') : path.join(path.dirname(bins[1]), 'frontend'),
        '-api-port',
        new URL(url).port,
      ])
    const api = client(url)
    const { today, instance } = await api('info')
    for (let i = 0; i < 102; i++) await api('health', { action: 'drink', instance, date: today, amount: i + 100 })
    const evidence = path.join(root, 'phase-review', 'phase-03')
    fs.mkdirSync(evidence, { recursive: true })
    const shots = fs.mkdtempSync(path.join(evidence, bins.length === 1 ? 'history-single-' : 'history-split-'))
    console.log('截图', shots)
    browser = await chromium.launch({ channel: 'msedge' })
    const context = await browser.newContext({ serviceWorkers: 'block', viewport: { width: 1366, height: 768 } })
    const p = await context.newPage()
    p.setDefaultTimeout(6000)
    const errors = []
    p.on('pageerror', (e) => errors.push(e.message))
    let lists = 0
    p.on('request', (r) => {
      if (r.url().includes('/api/list?')) lists++
    })
    const shot = (name) => p.screenshot({ path: path.join(shots, name + '.png'), animations: 'disabled' })
    const click = (selector) => p.locator(selector).first().click()
    const frame = () =>
      p.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))))
    const select = async (key) => {
      await click('#side [data-act="go:' + key + '"]')
      await p.locator('#side [data-act="go:' + key + '"][aria-current=page]').waitFor()
      await p.locator('.listing').waitFor()
    }
    const cold = performance.now()
    await p.goto(url + '/#water')
    await p.locator('.row.water').first().waitFor()
    console.log('coldMs', Math.round(performance.now() - cold))
    const elapsed = []
    const reads = []
    const startCount = lists
    for (let i = 0; i < 40; i++) {
      const t = performance.now()
      await select(i % 2 ? 'water' : 'weight')
      elapsed.push(performance.now() - t)
      const start = performance.now()
      const result = await api('list?kind=water&day=' + today)
      assert.ok(result.length >= 50)
      reads.push(performance.now() - start)
    }
    const stats = (xs) => {
      xs.sort((a, b) => a - b)
      return [0.5, 0.95].map((q) => +xs[Math.ceil(q * xs.length) - 1].toFixed(2))
    }
    console.log('40 switches and API P50/P95 ms', stats(elapsed), stats(reads), lists - startCount)
    assert.equal(lists - startCount, 40)
    const nodes = () => p.locator('#side button').count()
    const count = await nodes()
    for (let i = 0; i < 12; i++) {
      await click('#side [data-custom]')
      await p.keyboard.press('Escape')
      await p.locator('#nav-editor').waitFor({ state: 'detached' })
    }
    assert.equal(await nodes(), count)
    // 反向操作单独触发，避免“恢复默认”掩盖失效的编辑按钮。
    await click('#side [data-custom]')
    const change = async (key, action) => {
      const control = p.locator(`#nav-editor [data-key="${key}"] [data-change="${action}"]`)
      assert.ok(await control.isEnabled())
      await control.press('Enter')
    }
    const pins = () => p.locator('#nav-editor [data-key] [data-change=pin][title=取消固定]').evaluateAll(
      buttons => buttons.map(button => button.closest('[data-key]').dataset.key),
    )
    const baseline = await pins()
    await change('water', 'pin')
    assert.deepEqual(await pins(), [...baseline, 'water'])
    await change('water', 'up')
    assert.deepEqual(await pins(), [...baseline.slice(0, -1), 'water', baseline.at(-1)])
    await change('water', 'down')
    assert.deepEqual(await pins(), [...baseline, 'water'])
    await change('water', 'pin')
    assert.deepEqual(await pins(), baseline)
    await change('weight', 'hide')
    assert.equal(await p.getAttribute('#nav-editor [data-key=weight]', 'data-hidden'), 'true')
    await change('weight', 'hide')
    assert.equal(await p.getAttribute('#nav-editor [data-key=weight]', 'data-hidden'), 'false')
    await click('#nav-editor [data-change=save]')
    await p.locator('#nav-editor').waitFor({ state: 'detached' })
    const saved = await p.evaluate(() => JSON.parse(localStorage.getItem('daybook.navigation.v1')))
    assert.deepEqual(saved.pins, baseline)
    assert.deepEqual(saved.hidden, [])
    console.log('keyboard pin, unpin, up, down, hide, show OK')
    await click('.listing [data-act=more]')
    const page = () => p.locator('.pager [aria-current]').innerText()
    await p.waitForFunction(() => document.querySelector('.pager [aria-current]')?.innerText.includes('2'))
    const id = () => p.locator('.row.water .rowbody').first().getAttribute('data-act')
    const first = await id()
    await p.evaluate(() => scrollTo(0, 850))
    await frame()
    const top = await p.evaluate(() => scrollY)
    assert.ok(top > 700)
    await shot('before-back')
    await select('weight')
    await p.goBack()
    await p.locator('.row.water').first().waitFor()
    await frame()
    await shot('after-back')
    const state = [await page(), await id(), await p.evaluate(() => scrollY)]
    console.log('back', first, top, state)
    if (first !== state[1] || Math.abs(state[2] - top) > 2) errors.push('back lost page or position')
    await p.goForward()
    await p.locator('#side [data-act="go:weight"][aria-current=page]').waitFor()
    await p.goBack()
    await p.locator('.row.water').first().waitFor()
    await frame()
    if (first !== (await id()) || Math.abs((await p.evaluate(() => scrollY)) - top) > 2)
      errors.push('forward/back lost context')
    await select('weight')
    await select('water')
    assert.match(await page(), /1/)
    assert.equal(await p.evaluate(() => scrollY), 0)

    // 提醒在途时打开详情，旧请求不能从背后再打开公共弹窗。
    const release = Promise.withResolvers()
    const started = p.waitForRequest('**/api/list?*')
    await p.route(
      '**/api/list?*',
      async (route) => {
        await release.promise
        await route.continue()
      },
      { times: 1 },
    )
    try {
      await click('#top [data-act=alerts]')
      await started
      await click('[data-act^="detail:"]')
      await p.locator('#db-detail textarea').waitFor()
    } finally {
      release.resolve()
    }
    await p.waitForFunction(async () => !(await import('/app/navigation.js')).currentPage().alerts.busy)
    await frame()
    await shot('late-alert')
    if (await p.locator('#modal[open]').count()) {
      errors.push('late reminder covered drawer')
      await p.keyboard.press('Escape')
    }
    await p.keyboard.press('Escape')
    await p.locator('#db-detail').waitFor({ state: 'detached' })
    // 逐页核对真实记录，避免只确认分页指示器。
    const ids = () => p.locator('.row.water .rowbody').evaluateAll((els) => els.map((el) => el.dataset.act))
    const seen = await ids()
    assert.equal(seen.length, 50)
    for (const [number, size] of [
      [2, 50],
      [3, 2],
    ]) {
      await click('.listing [data-act=more]')
      await p.waitForFunction(
        (n) => document.querySelector('.pager [aria-current]')?.innerText.includes(n),
        String(number),
      )
      const items = await ids()
      assert.equal(items.length, size)
      seen.push(...items)
    }
    assert.equal(new Set(seen).size, 102)
    const key = await p.locator('[data-act^="detail:"]').first().getAttribute('data-act')
    const target = '[data-act="' + key + '"]'
    const idNumber = Number(key.split(':')[1])
    const peer = await p.context().newPage()
    peer.setDefaultTimeout(6000)
    peer.on('pageerror', (e) => errors.push(e.message))
    const note = '#db-detail textarea'
    const submit = '#db-detail .primary'
    await peer.goto(url + '/#water')
    for (const number of [2, 3]) {
      await peer.click('.listing [data-act=more]')
      await peer.waitForFunction(
        (n) => document.querySelector('.pager [aria-current]')?.innerText.includes(n),
        String(number),
      )
    }
    for (const [tab, body] of [
      [p, '甲\n🔍 <&>'],
      [peer, '保留乙'],
    ]) {
      await tab.click(target)
      await tab.fill(note, body)
    }
    await p.click(submit)
    await p.locator('#toast[data-kind=success]').waitFor()
    const conflict = peer.waitForResponse((r) => r.url().endsWith('/api/health') && r.status() === 409)
    await peer.click(submit)
    await conflict
    await peer.waitForSelector('#db-detail output[role=alert]')
    assert.equal(await peer.inputValue(note), '保留乙')
    assert.equal((await api('health?' + new URLSearchParams({ instance, id: idNumber }))).items[0].body, '甲\n🔍 <&>')
    await peer.screenshot({ path: path.join(shots, 'conflict.png') })
    await peer.close()
    console.log('102 unique rows, two tabs 409 OK')
    const title = '边界 ABC中文🧾'.repeat(7)
    // 普通支出走旧接口，不接受健康测试客户端自动补入的请求号。
    const money = await api('save', { kind: 'expense', title, date: today, amount: 12345678.91, requestId: undefined })
    await p.goto(url + '/#expense')
    await p.locator('.row.expense').first().waitFor()
    assert.ok(
      (await api('list?kind=expense&day=' + today)).some(
        (r) => r.id === money.id && r.title === title && r.amount === 12345678.91,
      ),
    )
    for (const width of [1366, 360]) {
      await p.setViewportSize({ width, height: 800 })
      await frame()
      await shot('amount-' + width)
      assert.ok(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), '金额溢出 ' + width)
    }
    console.log('mixed long title + large decimal OK')
    console.log('issues', errors)
    assert.deepEqual(errors, [])
  } finally {
    await browser?.close()
    for (const proc of children.reverse()) if (proc.pid && proc.exitCode === null) proc.kill()
  }
}
main().catch((e) => {
  console.error(e)
  process.exitCode = 1
})

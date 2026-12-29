// node tools/design-smoke.cjs <artifacts 下的单程序或后端> [分离前端] [--before|--dev]
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { start, client } = require('./habit-home-smoke.cjs')
const root = path.resolve(__dirname, '..')
const artifacts = fs.realpathSync(path.join(root, 'artifacts'))
const args = process.argv.slice(2)
const before = args.includes('--before')
const dev = args.includes('--dev')
const bins = args.filter((x) => !x.startsWith('--')).map((x) => fs.realpathSync(x))
assert.ok(
  [1, 2].includes(bins.length) &&
    bins.every((x) => x.startsWith(artifacts + path.sep) && path.dirname(x) !== artifacts),
)
const dir = fs.mkdtempSync(path.join(artifacts, 'design-db-'))
const shots = fs.mkdtempSync(
  path.join(
    artifacts,
    before ? 'design-before-' : dev ? 'design-dev-' : bins.length === 2 ? 'design-split-' : 'design-single-',
  ),
)
const children = []
console.log(path.basename(shots))
async function launch(file, options) {
  const p = spawn(file, ['-port', '0', ...options], { cwd: dev ? root : dir, windowsHide: true })
  children.push(p)
  return start(p)
}
async function run() {
  let browser
  try {
    let url = await launch(bins[0], ['-data', dir, ...(dev ? ['-dev'] : [])])
    if (bins.length === 2)
      url = await launch(bins[1], [
        '-dir',
        path.join(path.dirname(bins[1]), 'frontend'),
        '-api-port',
        new URL(url).port,
      ])
    const api = client(url)
    const { today, instance } = await api('info')
    for (const title of ['整理本周读书笔记', '确认周末的骑行路线', '准备下周项目回顾 · 汇总进度和需要协调的时间']) {
      const response = await fetch(url + '/api/save', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-Daybook': '1', Origin: url },
        body: JSON.stringify({ date: today, kind: 'task', title }),
      })
      assert.ok(response.ok)
    }
    for (const amount of [250, 300, 200]) await api('health', { action: 'drink', instance, date: today, amount })
    browser = await chromium.launch({ channel: 'msedge', headless: true })
    const ctx = await browser.newContext({
      viewport: { width: 1366, height: 850 },
      hasTouch: true,
      serviceWorkers: 'block',
      colorScheme: 'light',
    })
    const page = await ctx.newPage()
    const errors = [],
      overflow = []
    page.on('pageerror', (e) => errors.push(e.message))
    page.setDefaultTimeout(7000)
    const open = async (hash, sel) => {
      await page.goto(url + '/#' + hash)
      await page.locator(sel).first().waitFor()
    }
    const snap = async (name) => {
      await page.waitForTimeout(110)
      const extra = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)
      if (extra > 1) overflow.push([name, extra])
      await page.screenshot({ path: path.join(shots, name + '.png'), animations: 'disabled' })
    }
    const widths = [375, 768, 1366, 1920, 320, 360, 390, 480, 1024, 1440]
    for (const [route, selector] of [
      ['home', '#quick'],
      ['water', '.listing .row'],
      ['weight', '.listing .empty'],
      ['settings', '#goal'],
    ]) {
      await open(route, selector)
      for (const width of widths) {
        await page.setViewportSize({
          width,
          height: width < 600 ? 812 : width <= 1024 ? 1024 : width >= 1900 ? 1080 : 850,
        })
        await snap(route + '-' + width)
        if (width === 375 || width === 1366) {
          await page.emulateMedia({ colorScheme: 'dark' })
          await snap(route + '-' + width + '-dark')
          await page.emulateMedia({ colorScheme: 'light' })
        }
      }
    }
    await page.setViewportSize({ width: 1366, height: 850 })
    await open('home', '#quick')
    await page.click('#quick [data-act="new:task"]')
    await page.locator('#editor').waitFor()
    await snap('editor')
    await page.emulateMedia({ colorScheme: 'dark' })
    await snap('editor-dark')
    await page.keyboard.press('Escape')
    await page.locator('#editor').waitFor({ state: 'hidden' })
    for (const [route, sel] of [
      ['task', 'body.tk-page'],
      ['health', '#health-page .hp-content:not([aria-busy])'],
      ['stats', '.totals'],
      ['ledger', '.ledger-totals'],
      ['note', '.memo'],
      ['assistant', '#assistant .wx-content'],
    ]) {
      await open(route, sel)
      await page.waitForTimeout(300)
      await snap(route + '-dark')
      await page.emulateMedia({ colorScheme: 'light' })
      await snap(route + '-light')
      await page.emulateMedia({ colorScheme: 'dark' })
    }
    console.log('overflow', overflow, 'errors', errors)
    if (!before) {
      assert.deepEqual(errors, [])
      assert.deepEqual(overflow, [])
      await verify({ page, ctx, url, open, snap, api, today })
      assert.deepEqual(errors, [])
      assert.deepEqual(overflow, [])
    }
  } finally {
    await browser?.close()
    for (const child of children.reverse()) if (child.pid && child.exitCode === null) child.kill()
  }
}
run().catch((e) => {
  console.error(e)
  process.exitCode = 1
})

async function verify({ page, ctx, url, open, snap, api, today }) {
  const choose = (value) => page.locator('.pref-options [value=' + value + '] + span').tap()
  const state = (attrs) =>
    page.waitForFunction(
      (attrs) => Object.entries(attrs).every(([k, v]) => document.documentElement.dataset[k] === v),
      attrs,
    )
  await open('home', '#quick')
  assert.equal(await page.locator('.metric-info progress').getAttribute('value'), '750')
  await page.emulateMedia({ colorScheme: 'light', reducedMotion: 'no-preference' })
  await open('settings', '#appearance')
  const goal = page.locator('#goal input')
  await goal.fill('2345')
  await choose('dark')
  await state({ theme: 'dark' })
  await page.keyboard.press('ArrowLeft')
  await state({ theme: 'light' })
  assert.ok(await page.locator('[value=light] + span').evaluate((el) => getComputedStyle(el).outlineWidth !== '0px'))
  await choose('system')
  await page.emulateMedia({ colorScheme: 'dark' })
  await state({ theme: 'dark' })
  await page.emulateMedia({ colorScheme: 'light' })
  await state({ theme: 'light' })
  let minimum = Infinity
  for (const mode of ['light', 'dark']) {
    await choose(mode)
    for (const accent of ['pine', 'blue', 'iris', 'rose']) {
      await choose(accent)
      await state({ theme: mode, accent })
      const contrast = await page.evaluate(() => {
        const style = getComputedStyle(document.documentElement)
        const lum = (name) =>
          style
            .getPropertyValue('--' + name)
            .trim()
            .slice(1)
            .match(/../g)
            .reduce((sum, v, i) => {
              const n = parseInt(v, 16) / 255
              return sum + [0.2126, 0.7152, 0.0722][i] * (n <= 0.04045 ? n / 12.92 : ((n + 0.055) / 1.055) ** 2.4)
            }, 0)
        const ratio = (a, b) => (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05)
        return Math.min(
          ratio(lum('on-accent'), lum('green')),
          ...['paper', 'canvas'].flatMap((bg) =>
            ['ink', 'sub', 'muted', 'green', 'success', 'warning', 'danger', 'info'].map((fg) =>
              ratio(lum(fg), lum(bg)),
            ),
          ),
        )
      })
      assert.ok(contrast >= 4.5, [mode, accent, contrast].join(' '))
      minimum = Math.min(contrast, minimum)
    }
  }
  console.log('minimum contrast', minimum)
  await choose('compact')
  await page.selectOption('#pref-font', 'large')
  await page.locator('#appearance [role=switch]').check()
  const expected = { theme: 'dark', density: 'compact', font: 'large', accent: 'rose', motion: 'reduce' }
  await state(expected)
  assert.equal(await goal.inputValue(), '2345')
  assert.equal(await page.evaluate(() => getComputedStyle(document.documentElement).fontSize), '17px')
  await snap('preferences')
  await page.evaluate(() => (document.documentElement.style.zoom = 2))
  await snap('zoom')
  await page.reload()
  await page.locator('#appearance').waitFor()
  await state(expected)
  const other = await ctx.newPage()
  await other.addInitScript(() => {
    window.addEventListener(
      'daybook:appearance',
      () => {
        window.firstTheme = [document.documentElement.dataset.theme, document.body === null]
      },
      { once: true },
    )
  })
  await other.goto(url + '/#settings')
  await other.locator('#appearance').waitFor()
  assert.deepEqual(await other.evaluate(() => window.firstTheme), ['dark', true])
  assert.ok(await other.isChecked('[name=mode][value=dark]'))
  await other.click('[value=blue] + span')
  await state({ accent: 'blue' })
  await other.close()
  await page.emulateMedia({ reducedMotion: 'reduce', forcedColors: 'active' })
  await page.locator('#appearance [role=switch]').uncheck()
  await page.getByText('系统已启用').waitFor()
  await snap('forced-colors')
  await page.emulateMedia({ reducedMotion: 'no-preference', forcedColors: 'none' })
  await state({ motion: 'normal' })
  await page.setViewportSize({ width: 375, height: 812 })
  await snap('compact-375')
  const gate = Promise.withResolvers()
  await page.route(
    '**/api/list?*',
    async (r) => {
      await gate.promise
      await r.fulfill({ status: 503, json: { error: '暂不可用' } })
    },
    { times: 1 },
  )
  try {
    await open('water', '.ds-skeleton')
    await snap('skeleton')
  } finally {
    gate.resolve()
  }
  await page.locator('.ds-error').waitFor()
  await snap('unavailable')
  await page.click('[data-act=retry-panel]')
  await page.locator('.listing .row').first().waitFor()
  assert.equal(await page.locator('.listing .row').count(), 3)
  await page.locator('.listing [data-act="new:water"]').first().tap()
  await page.fill('#editor [name=amount]', '323')
  const body = '中文饮水记录 <测试> ＆ ' + '长备注'.repeat(50)
  await page.fill('#editor [name=body]', body)
  let posts = 0
  page.on('request', (req) => {
    if (req.method() === 'POST' && req.url().endsWith('/api/save')) posts++
  })
  await page.route('**/api/list?*', (r) => r.fulfill({ status: 503, json: { error: '暂不可用' } }), { times: 1 })
  await page.click('#editor .primary')
  await page.locator('#toast[data-kind=warning]').filter({ hasText: '已保存喝水，列表刷新失败' }).waitFor()
  assert.equal(await page.locator('.listing .row').count(), 3)
  await snap('saved-refresh-failed')
  await page.click('[data-act=retry-panel]')
  await page.locator('#editor').waitFor({ state: 'hidden' })
  await page.locator('.listing .row').nth(3).waitFor()
  const rows = await api('list?kind=water&day=' + today)
  assert.equal(rows.filter((row) => row.amount === 323 && row.body === body).length, 1)
  assert.equal(posts, 1)
  await snap('water-saved')
  await open('home', '#quick')
  const title = '中文长标题 <b> & ' + '整理每周计划'.repeat(16)
  await page.fill('#quick-title', title)
  await page.press('#quick-title', 'Enter')
  await page.getByText(title, { exact: true }).first().waitFor()
  assert.equal((await api('list?kind=task&day=' + today)).filter((row) => row.title === title).length, 1)
  await snap('long-title')
  await open('weight', '.listing .empty')
  await page.evaluate(() => localStorage.setItem('daybook.appearance.v1', '{'))
  await page.reload()
  await state({ theme: 'light', density: 'comfortable', font: 'normal', accent: 'pine' })
  await page.addInitScript(() => {
    const save = Storage.prototype.setItem
    Storage.prototype.setItem = function (key, value) {
      if (key === 'daybook.appearance.v1') throw new DOMException('quota', 'QuotaExceededError')
      return save.call(this, key, value)
    }
  })
  await page.reload()
  await open('settings', '#appearance')
  await choose('dark')
  await state({ theme: 'dark' })
  await page.getByText('无法保存，仅本次有效').waitFor()
  console.log('interactions and readback OK')
}

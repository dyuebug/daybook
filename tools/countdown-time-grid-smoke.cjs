// node tools/countdown-time-grid-smoke.cjs <独立后端或单程序> [独立前端]
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const fs = require('node:fs')
const path = require('node:path')
const assert = require('node:assert/strict')
const root = path.resolve(__dirname, '..')
const base = path.join(root, 'artifacts')
fs.mkdirSync(base, { recursive: true })
const dir = fs.mkdtempSync(path.join(base, 'time-grid-'))
const servers = []

async function serve(exe, args) {
  const child = spawn(path.resolve(exe), ['-port', '0', ...args], { windowsHide: true, cwd: root })
  servers.push(child)
  let timer
  try {
    return await new Promise((resolve, reject) => {
      timer = setTimeout(() => reject(new Error('启动超时')), 15000)
      child.on('error', reject)
      child.once('close', (code) => reject(new Error('服务退出 ' + code)))
      let log = ''
      child.stderr.on('data', (chunk) => {
        log += chunk
        const match = log.match(/http:\/\/127\.0\.0\.1:\d+(?=[/\s])/)
        if (match) resolve(match[0])
      })
    })
  } finally {
    clearTimeout(timer)
  }
}

async function smoke(browser, url) {
  const page = await browser.newPage({
    viewport: { width: 1366, height: 900 },
    timezoneId: 'Asia/Shanghai',
    hasTouch: true,
    colorScheme: 'light',
    reducedMotion: 'reduce',
  })
  page.setDefaultTimeout(5500)
  const errors = []
  page.on('pageerror', (err) => errors.push(err.message))
  const headers = { 'X-Daybook': '1' }
  const el = (selector) => page.locator(selector)
  const grid = el('#modal[open] details.cd-time-grid')
  const cells = grid.locator('.cd-time-cells')
  const tiles = cells.locator(':scope > i')
  const close = () => el('#modal [data-act=close]').first().click()
  async function create(title, startDate, date, extra = {}) {
    const response = await page.request.post(url + '/api/countdowns/save', {
      headers,
      data: { title, startDate, date, ...extra },
    })
    assert.equal(response.status(), 200, await response.text())
  }
  async function detail(name) {
    await el('.cd-card').filter({ hasText: name }).locator('.cd-open').click()
    await el('#modal[open] .cd-facts').waitFor()
  }
  async function expand(name, unit, count) {
    await detail(name)
    assert.equal(await grid.getAttribute('open'), null)
    assert.equal(await tiles.count(), 0)
    await grid.locator('summary').click()
    await tiles.first().waitFor()
    assert.equal(await cells.getAttribute('data-unit'), unit)
    const n = await tiles.count()
    assert.ok(n > 0 && n <= 366)
    if (count) assert.equal(n, count)
    assert.equal(await cells.locator('i[data-state=today]').count(), 1)
  }
  async function annual(elapsed, percent) {
    await cells.locator('i:nth-child(' + (elapsed + 1) + ')[data-state=today]').waitFor()
    const states = await tiles.evaluateAll((items) => items.map((i) => i.dataset.state))
    assert.deepEqual(states, [
      ...Array(elapsed).fill('past'),
      'today',
      ...Array(365 - elapsed).fill('future'),
    ])
    const text = (await grid.innerText()).replace(/\s+/g, '')
    for (const value of ['366', String(elapsed), String(366 - elapsed), percent + '%'])
      assert.ok(text.includes(value), text)
  }
  async function capture(name) {
    await grid.scrollIntoViewIfNeeded()
    const overflow = await page.evaluate(() =>
      [...document.querySelectorAll('html,dialog[open],.cd-dialog,.cd-time-grid,.cd-time-cells')]
        .filter((e) => e.scrollWidth > e.clientWidth + 1)
        .map((e) => [e.className, e.clientWidth, e.scrollWidth]),
    )
    assert.deepEqual(overflow, [], name)
    await page.screenshot({ path: path.join(dir, name + '.png') })
  }
  try {
    await page.clock.install({ time: new Date('2024-02-29T23:59:00+08:00') })
    await page.clock.pauseAt(new Date('2024-02-29T23:59:01+08:00'))
    await create('年度计划', '2024-01-01', '2025-01-01', {
      pinned: true,
      showProgress: false,
      includeStartDay: true,
      counting: { mode: 'workday' },
    })
    await create('考试备考', '2024-01-01', '2025-03-01', { showProgress: true })
    await create('长期目标', '2018-01-01', '2028-01-01')
    await create('超长周期', '1900-01-01', '9998-12-31')
    await create('无起点', '', '2024-03-01')
    await page.goto(url + '/#count')
    await el('.cd-featured .cd-feature').filter({ hasText: '年度计划' }).waitFor()
    assert.equal(await el('.cd-time-grid,.cd-time-cells,.cd-progress').count(), 0)
    await detail('无起点')
    assert.equal(await grid.count(), 0)
    await close()
    await expand('年度计划', 'day', 366)
    await annual(59, 16.1)
    await capture('desktop-year')
    await page.setViewportSize({ width: 390, height: 844 })
    await capture('phone-year')
    await page.clock.fastForward(60000)
    await annual(60, 16.4)
    await grid.locator('summary').click()
    await tiles.first().waitFor({ state: 'detached' })
    await close()
    console.log('detail-only grid, lazy rendering, leap day and local midnight passed')

    await expand('考试备考', 'week', 61)
    const bar = el('#modal[open] .cd-progress progress')
    await bar.waitFor({ state: 'hidden' })
    await capture('phone-week')
    await grid.locator('summary').press('Enter')
    await bar.waitFor()
    await close()
    await page.setViewportSize({ width: 320, height: 740 })
    await el('[data-cd=tools]').click()
    await el('[data-cd=theme]').click()
    await el('.cd-dark').waitFor()
    await expand('年度计划', 'day', 366)
    await capture('dark-year-320')
    await close()
    await expand('长期目标', 'month', 120)
    await capture('dark-month-320')
    await close()
    await expand('超长周期', 'month')
    await capture('dark-range-320')
    await close()
    await el('#modal .cd-time-cells').waitFor({ state: 'detached' })
    await detail('无起点')
    await el('[data-cd=edit]').click()
    const form = el('#cd-editor')
    await form.locator('summary').click()
    const start = form.locator('[name=startDate]')
    assert.equal(await form.locator('[name=showProgress]').isChecked(), false)
    await start.fill('2024-03-01')
    await form.locator('.primary').click()
    await form.locator('output').filter({ hasText: '早于' }).waitFor()
    await start.fill('2024-02-01')
    await form.locator('.primary').click()
    await form.waitFor({ state: 'hidden' })
    await page.reload()
    await detail('无起点')
    await grid.locator('summary').press('Space')
    await cells.waitFor()
    assert.equal(await tiles.count(), 29)
    assert.equal(await cells.locator('i[data-state=past]').count(), 29)
    assert.equal(await el('#modal .cd-progress').count(), 0)
    await close()
    await page.goto(url + '/#home')
    await el('.panel-count').getByText('年度计划').click()
    await grid.locator('summary').click()
    await annual(60, 16.4)
    await page.clock.fastForward(86400000)
    await annual(61, 16.7)
    await close()
    console.log('start-only editor, keyboard, cleanup and home midnight passed')
    assert.deepEqual(errors, [])
    console.log('weekly and monthly aggregation, bounded DOM, desktop and mobile layouts passed')
  } catch (err) {
    await page.screenshot({ path: path.join(dir, 'failure.png'), fullPage: true })
    console.log((await el('body').innerText()).slice(-1000))
    throw err
  }
}

async function main() {
  console.log(dir)
  const backend = await serve(process.argv[2] || path.join(root, 'daybook.exe'), ['-data', dir])
  const url = process.argv[3] ? await serve(process.argv[3], ['-api-port', new URL(backend).port]) : backend
  const browser = await chromium.launch({ channel: 'msedge', headless: true })
  try {
    await smoke(browser, url)
  } finally {
    await browser.close()
  }
}
main()
  .catch((e) => {
    console.error(e)
    process.exitCode = 1
  })
  .finally(() => servers.forEach((child) => child.kill()))

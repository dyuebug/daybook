// node tools/countdown-milestones-smoke.cjs <独立后端或单程序> [独立前端]
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const fs = require('node:fs')
const path = require('node:path')
const assert = require('node:assert/strict')
const root = path.resolve(__dirname, '..')
const base = path.join(root, 'artifacts')
fs.mkdirSync(base, { recursive: true })
const dir = fs.mkdtempSync(path.join(base, 'milestones-'))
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
  const title = '第一次旅行'
  const el = (s) => page.locator(s)
  const act = (key) => el('[data-cd="' + key + '"]').click()
  const open = async () => {
    await el('.cd-card').filter({ hasText: title }).locator('.cd-open').click()
    await el('#modal[open] .cd-facts').waitFor()
  }
  const close = () => el('#modal [data-act=close]').first().click()
  const form = el('#cd-milestones')
  const field = (name) => form.locator('[name="' + name + '"]')
  const alerts = el('.cd-alerts button')
  const special = el('#modal[open] .cd-special')
  const reached = special.locator('.cd-reached')
  const upcoming = special.locator('.cd-upcoming')
  const expectText = async (area, ...facts) => {
    await area.waitFor()
    const text = (await area.innerText()).replace(/\s+/g, '')
    for (const fact of facts) assert.ok(text.includes(fact), '缺少 ' + fact + '，实际为 ' + text)
  }
  const read = async () => {
    const res = await page.request.get(url + '/api/countdowns', { headers })
    assert.equal(res.status(), 200)
    const { events, milestonesEnabled } = await res.json()
    assert.equal(events.length, 1, '里程碑不能生成额外事件')
    assert.equal(events[0].date, '2025-01-01')
    assert.equal(events[0].remind, false)
    return { enabled: milestonesEnabled, config: events[0].milestones }
  }
  const setGlobal = async (enabled) => {
    await act('tools')
    await act('milestone-settings')
    const settings = el('#cd-milestone-settings')
    const toggle = settings.locator('[name=enabled]')
    assert.equal(await toggle.isChecked(), !enabled)
    await toggle.setChecked(enabled)
    await settings.locator('.primary').click()
    await settings.waitFor({ state: 'hidden' })
    assert.equal((await read()).enabled, enabled)
  }
  const capture = async (name) => {
    const overflow = await page.evaluate(() =>
      [
        ...document.querySelectorAll(
          'html,dialog[open],.cd-dialog,.cd-special,.cd-reached,.cd-upcoming,#cd-milestones',
        ),
      ]
        .filter((e) => e.scrollWidth > e.clientWidth + 1)
        .map((e) => [e.id || e.className, e.scrollWidth, e.clientWidth]),
    )
    assert.deepEqual(overflow, [], name)
    await page.screenshot({ path: path.join(dir, name + '.png') })
  }
  try {
    // 此刻 UTC 仍在上一年，确认按浏览器本地日历计算。
    await page.clock.install({ time: new Date('2026-01-01T00:30:00+08:00') })
    await page.clock.pauseAt(new Date('2026-01-01T00:30:01+08:00'))
    const res = await page.request.post(url + '/api/countdowns/save', {
      headers,
      data: { title, date: '2025-01-01', eventType: 'travel', repeatType: 'none', includeStartDay: true },
    })
    assert.equal(res.status(), 200)
    assert.equal((await read()).enabled, true)
    await page.goto(url + '/#count')
    await open()
    await expectText(reached, '已满365天', '第1周年', '2026-01-01', '今天')
    await expectText(upcoming, '已满500天', '2026-05-16', '135天')
    await capture('merged')
    await page.setViewportSize({ width: 390, height: 844 })
    await capture('phone')
    await act('milestones')
    await expectText(form.locator('.cd-example'), '2025-04-11')
    await capture('phone-editor')
    await page.setViewportSize({ width: 1366, height: 900 })
    assert.ok(await field('enabled').isChecked())
    assert.ok(await field('annual').isChecked())
    assert.equal(await field('mode').inputValue(), 'elapsed')
    assert.equal(await field('remind').isChecked(), false)
    const selected = await field('days').evaluateAll((items) =>
      items
        .filter((item) => item.checked)
        .map((item) => Number(item.value))
        .sort((a, b) => a - b),
    )
    assert.deepEqual(selected, [100, 200, 365, 500, 520, 1000, 1314, 2000, 5000, 10000])
    console.log('default choices, elapsed days and merged anniversary passed')
    await field('mode').selectOption('ordinal')
    await expectText(form.locator('.cd-example'), '2025-04-10')
    await field('annual').uncheck()
    await act('choose-days')
    await form.locator('.primary').click()
    await expectText(form.locator('output'), '至少选择')
    await act('choose-days')
    await form.locator('[name=days][value="520"]').uncheck()
    await field('custom').fill('1.5')
    await form.locator('.primary').click()
    await expectText(form.locator('output'), '整数')
    await field('custom').fill('366, 368，366 100')
    await field('remind').check()
    await field('time').fill('00:31')
    await form.locator('.primary').click()
    await expectText(reached, '第366天', '2026-01-01')
    assert.doesNotMatch(await reached.innerText(), /周年/)
    await expectText(upcoming, '第368天', '2026-01-03', '2天')
    const { config } = await read()
    assert.equal(config.mode, 'ordinal')
    assert.equal(config.annual, false)
    assert.equal(config.remind, true)
    assert.equal(config.time, '00:31')
    assert.deepEqual(
      config.days.slice().sort((a, b) => a - b),
      [100, 200, 365, 366, 368, 500, 1000, 1314, 2000, 5000, 10000],
    )
    await close()
    await page.reload()
    await expectText(alerts, title, '00:31', '第366天')
    await expectText(el('.cd-marks'), '今日提醒')
    await page.clock.fastForward(60000)
    await expectText(alerts, '提醒时间已到')
    await setGlobal(false)
    await alerts.waitFor({ state: 'hidden' })
    assert.doesNotMatch(await el('.cd-marks').innerText(), /今日提醒/)
    await page.reload()
    await open()
    assert.equal(await special.count(), 0)
    assert.equal(await alerts.count(), 0)
    await close()
    await setGlobal(true)
    assert.deepEqual((await read()).config, config)
    await expectText(alerts, '第366天')
    await open()
    await act('milestones')
    await field('enabled').uncheck()
    await form.locator('.primary').click()
    await expectText(el('#modal[open] [data-cd=milestones]'), '已关闭')
    assert.equal(await special.count(), 0)
    assert.equal(await alerts.count(), 0)
    await act('milestones')
    await field('enabled').check()
    await form.locator('.primary').click()
    await expectText(reached, '第366天')
    await close()
    assert.deepEqual((await read()).config, config)
    await act('tools')
    await el('#cd-menu [data-act=alerts]').click()
    await expectText(el('#modal[open]'), title, '第366天')
    await close()
    console.log('custom ordinal days, independent reminder, reload, global pause and resume passed')
    await page.setViewportSize({ width: 320, height: 740 })
    await act('tools')
    await act('theme')
    await el('.cd-dark').waitFor()
    await open()
    await expectText(upcoming, '第368天', '2026-01-03')
    await capture('dark-detail-320')
    await act('milestones')
    await form.waitFor()
    await capture('dark-editor-320')
    await field('remind').scrollIntoViewIfNeeded()
    await form.locator('.primary').scrollIntoViewIfNeeded()
    await capture('dark-reminder-320')
    await close()
    if (await special.isVisible()) await close()
    await open()
    await page.clock.fastForward(24 * 3600000)
    await alerts.waitFor({ state: 'hidden' })
    await expectText(upcoming, '第368天', '2026-01-03', '1天')
    assert.deepEqual(errors, [])
    console.log('320px dark layout, midnight and retained detail passed')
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

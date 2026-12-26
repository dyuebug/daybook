// node tools/countdown-workdays-smoke.cjs <独立后端或单程序> [独立前端]
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const fs = require('node:fs')
const path = require('node:path')
const assert = require('node:assert/strict')
const root = path.resolve(__dirname, '..')
const base = path.join(root, 'artifacts')
fs.mkdirSync(base, { recursive: true })
const dir = fs.mkdtempSync(path.join(base, 'workdays-'))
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
  const title = '作品集交稿'
  const weekend = '周末出发'
  const el = (s) => page.locator(s)
  const act = (key) => el('[data-cd="' + key + '"]').click()
  const tool = async (key) => {
    await act('tools')
    await act(key)
  }
  const card = (name) => el('.cd-card').filter({ hasText: name })
  const form = el('#cd-editor')
  const mode = form.locator('[name=countMode]')
  const calendar = el('#cd-work-calendar')
  const save = async (area) => {
    await area.locator('.primary').click()
    await area.waitFor({ state: 'hidden' })
  }
  const create = async (name, date) => {
    await el('#top [data-act="new:count"]').click()
    await form.locator('[name=title]').fill(name)
    await form.locator('[name=date]').fill(date)
    await form.locator('summary').first().click()
    assert.equal(await mode.inputValue(), 'natural')
  }
  const close = () => el('#modal [data-act=close]').first().click()
  const detail = async (days, workdays) => {
    await card(title).locator('.cd-open').click()
    const comparison = el('#modal[open] .cd-comparison')
    await comparison.waitFor()
    const text = (await comparison.innerText()).replace(/\s+/g, '')
    assert.match(text, new RegExp('(?:^|\\D)' + days + '个自然日'))
    assert.match(text, new RegExp('(?:^|\\D)' + workdays + '个工作日'))
  }
  const edit = async (from, to) => {
    await act('edit')
    await form.locator('summary').first().click()
    assert.equal(await mode.inputValue(), from)
    await mode.selectOption(to)
  }
  const verify = async (name, count, unit = '工作日') => {
    const area = card(name).locator('.cd-number')
    await area
      .locator('.cd-unit')
      .filter({ hasText: new RegExp('^' + unit + '$') })
      .waitFor()
    await area
      .locator('strong')
      .filter({ hasText: new RegExp('^' + count + '$') })
      .waitFor()
    assert.equal(await area.locator('.cd-unit').innerText(), unit)
    assert.doesNotMatch(await area.locator('.cd-state').innerText(), /今天/)
  }
  const selectWeek = async (area, days) => {
    for (let i = 1; i <= 7; i++) {
      await area.locator('[name=weekdays][value="' + i + '"]').setChecked(days.includes(i))
    }
  }
  const add = async (type, date) => {
    await calendar.locator('[name=exceptionType]').selectOption(type)
    await calendar.locator('[name=exceptionDate]').fill(date)
    await act('add-exception')
    await calendar.locator('[data-cd="remove-exception:' + date + '"]').waitFor()
  }
  const read = async () => {
    const res = await page.request.get(url + '/api/countdowns', { headers })
    assert.equal(res.status(), 200)
    const { events, workCalendar } = await res.json()
    const event = events.find((e) => e.title === title)
    assert.equal(event.date, '2026-01-12')
    return { workCalendar, counting: event.counting }
  }
  const capture = async (name) => {
    const overflow = await page.evaluate(() =>
      [
        ...document.querySelectorAll(
          'html,dialog[open],.cd-dialog,.cd-comparison,.cd-open,.cd-feature,.cd-number,#cd-work-calendar,#cd-editor',
        ),
      ]
        .filter((e) => e.scrollWidth > e.clientWidth + 1)
        .map((e) => [e.id || e.className, e.scrollWidth, e.clientWidth]),
    )
    assert.deepEqual(overflow, [], name)
    await page.screenshot({ path: path.join(dir, name + '.png') })
  }
  try {
    // 周五，浏览器所在时区先于 UTC 进入 1 月 2 日。到下下周一共 10 个自然日。
    await page.clock.install({ time: new Date('2026-01-02T00:30:00+08:00') })
    await page.clock.pauseAt(new Date('2026-01-02T00:30:01+08:00'))
    await page.goto(url + '/#count')
    await el('.empty [data-act="new:count"]').waitFor()
    await create(title, '2026-01-12')
    await save(form)
    await verify(title, 10, '天')
    const initial = await read()
    assert.equal(initial.counting?.mode ?? 'natural', 'natural')
    assert.deepEqual(initial.workCalendar, { weekdays: [1, 2, 3, 4, 5], restDays: [], workDays: [] })
    await detail(10, 6)
    await edit('natural', 'workday')
    await save(form)
    await verify(title, 6)
    assert.equal((await read()).counting.mode, 'workday')
    await detail(10, 6)
    await capture('detail')
    await page.setViewportSize({ width: 390, height: 844 })
    await capture('phone-detail')
    await close()
    await create(weekend, '2026-01-04')
    await mode.selectOption('workday')
    await save(form)
    await verify(weekend, 0)
    await capture('phone-cards')
    console.log('natural default, workday display, weekend zero and detail comparison passed')

    await tool('work-calendar')
    const weekdays = [1, 2, 4, 5]
    await selectWeek(calendar, weekdays)
    const restDays = ['2026-01-05', '2026-01-06']
    const workDays = ['2026-01-04']
    for (const day of restDays) await add('restDays', day)
    await add('workDays', workDays[0])
    await calendar.locator('[name=exceptionDate]').fill(restDays[0])
    await act('add-exception')
    await calendar.locator('output').filter({ hasText: '该日期已设置' }).waitFor()
    await calendar.locator('[name=exceptionDate]').fill('')
    await act('remove-exception:' + workDays[0])
    await add('workDays', workDays[0])
    await capture('phone-calendar')
    await save(calendar)
    await page.reload()
    await verify(weekend, 1)
    await verify(title, 4)
    assert.deepEqual((await read()).workCalendar, { weekdays, restDays, workDays })
    await detail(10, 4)
    await edit('workday', 'custom')
    await selectWeek(form, [])
    await form.locator('.primary').click()
    await form.locator('output').filter({ hasText: '至少选择' }).waitFor()
    await selectWeek(form, [1, 2])
    await form.locator('.cd-work-preview b').filter({ hasText: '2 个工作日' }).waitFor()
    await form.locator('[name=countMode]').scrollIntoViewIfNeeded()
    await capture('phone-custom')
    await save(form)
    await page.reload()
    await verify(title, 2)
    await verify(weekend, 1)
    const saved = await read()
    assert.equal(saved.counting.mode, 'custom')
    assert.deepEqual(saved.counting.weekdays, [1, 2])
    assert.deepEqual(saved.workCalendar, { weekdays, restDays, workDays })
    await page.goto(url + '/#home')
    const homeRow = el('.panel-count .row.count').filter({ hasText: title })
    await homeRow.getByText('还有 2 个工作日').waitFor()
    await homeRow.locator('.rowbody').click()
    await el('#modal[open] .cd-comparison').filter({ hasText: '2 个工作日' }).waitFor()
    await close()
    await page.goto(url + '/#count')
    await verify(title, 2)
    console.log('shared weekdays, special days, per-event weekdays and reload passed')

    await page.setViewportSize({ width: 320, height: 740 })
    await tool('theme')
    await el('.cd-dark').waitFor()
    await detail(10, 2)
    await capture('dark-detail-320')
    await close()
    await tool('work-calendar')
    await calendar.waitFor()
    await capture('dark-calendar-320')
    await act('remove-exception:' + workDays[0])
    await close()
    await verify(weekend, 1)
    await tool('work-calendar')
    await selectWeek(calendar, [])
    await calendar.locator('.primary').click()
    await calendar.locator('output').filter({ hasText: '至少选择' }).waitFor()
    await selectWeek(calendar, weekdays)
    for (const day of [...restDays, ...workDays]) await act('remove-exception:' + day)
    await save(calendar)
    await verify(title, 3)
    await verify(weekend, 0)
    assert.deepEqual((await read()).workCalendar, { weekdays, restDays: [], workDays: [] })
    await detail(10, 3)
    await edit('custom', 'natural')
    await save(form)
    await page.reload()
    await verify(title, 10, '天')
    await verify(weekend, 0)
    assert.equal((await read()).counting?.mode ?? 'natural', 'natural')
    await detail(10, 5)
    await page.clock.fastForward(72 * 3600000)
    await el('#modal[open] .cd-comparison').filter({ hasText: '7 个自然日 · 4 个工作日' }).waitFor()
    await close()
    await verify(title, 7, '天')
    assert.deepEqual(errors, [])
    console.log('320px dark layout, exception removal and natural mode restoration passed')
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

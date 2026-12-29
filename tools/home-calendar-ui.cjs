// node tools/home-calendar-ui.cjs ui-before|ui-after artifacts/<独立批次>
// node tools/home-calendar-ui.cjs scratch artifacts/<独立批次> --dev
const assert = require('node:assert/strict')
const path = require('node:path')
const fs = require('node:fs')
const [stage, dir] = process.argv.slice(2)
const dev = process.argv.includes('--dev')
assert.ok((dev ? stage === 'scratch' : ['ui-before', 'ui-after'].includes(stage)) && dir)
const programs = dev ? ['daybook-backend.exe', 'daybook-frontend.exe'] : ['daybook.exe']
process.argv.splice(2, 2, ...programs.map(name => path.join(dir, name)))
const review = require('./review04-fixture.cjs')
const folder = path.join(__dirname, '../artifacts/phase-review/phase-05', stage)
fs.mkdirSync(folder, { recursive: true })

review(async ({ p, api, url, browser, instance }) => {
  const { today: day } = await api('info')
  const date = n => new Date(Date.parse(day) + n * 86400000).toISOString().slice(0, 10)
  const { defaultCalendarId: calendarId, version } = await api('calendar/preferences')
  const post = (name, data) => api('calendar/' + name, { instance, ...data })
  const timezone = 'Asia/Shanghai'
  await post('preferences', { version, defaultCalendarId: calendarId, timezone,
    workStart: '09:00', workEnd: '18:00', defaultMinutes: 60, workWeek: 31 })
  const event = (title, extra) => post('events/create', {
    calendarId, title, busy: true, timezone, startDate: day, endDate: day,
    startTime: '10:00', endTime: '10:45', ...extra,
  })
  const title = '产品设计复盘 · ' + '确认桌面与移动端的长标题、交互反馈和细节表现'.repeat(4)
  await event('夜间值班交接', { startDate: date(-1), startTime: '23:15', endTime: '10:30' })
  const { id } = await event(title, { endTime: '11:30',
    description: '逐项核对时间轴、详情与跨天日程。'.repeat(12) })
  await event('项目周会', { startTime: '10:05', endTime: '10:40' })
  await event('夜间阅读', { startTime: '23:30', endDate: date(1), endTime: '01:20' })
  await api('tasks', { instance, title: '反馈定稿', dueDate: day, dueTime: '17:45' })
  const context = await browser.newContext({ hasTouch: true, serviceWorkers: 'block' })
  const touch = await context.newPage()
  touch.setDefaultTimeout(7000)
  const errors = []
  touch.on('pageerror', e => errors.push(e.message))
  for (const [width, height, colorScheme] of [
    [390, 844, 'light'], [844, 390, 'dark'], [768, 1024, 'dark'],
    [1366, 768, 'light'], [1440, 900, 'dark'], [1920, 1080, 'light'],
  ]) {
    const page = width < 1000 ? touch : p
    const name = 'cal-' + width + 'x' + height + '-' + colorScheme
    const shot = role => page.screenshot({ animations: 'disabled', path: path.join(folder, name + '-' + role + '.png') })
    await page.setViewportSize({ width, height })
    await page.emulateMedia({ colorScheme })
    await page.goto(url + '/#home')
    const timeline = page.locator('.home-timeline')
    const entry = timeline.locator('a[href="#calendar/day/' + day + '/event/' + instance + '/' + id + '/single"]')
    await entry.waitFor()
    await page.waitForLoadState('networkidle')
    await entry.evaluate(el => el.scrollIntoView({ block: 'center', behavior: 'instant' }))
    const top = () => entry.evaluate(el => Math.round(el.getBoundingClientRect().top))
    const before = await top()
    await shot('home')
    assert.equal(await timeline.locator('.ht-entry').count(), 5)
    assert.ok(await timeline.evaluate(el => el.scrollWidth <= el.clientWidth + 1))
    if (stage !== 'ui-before') {
      assert.match(await timeline.innerText(), /从上日延续[\s\S]*延续至次日[\s\S]*截止与全天事项/)
    }
    await (page === touch ? entry.tap() : entry.click())
    const detail = page.locator('#cw-editor[open] .cwe-detail')
    await detail.locator('strong').waitFor()
    assert.equal(await detail.locator('strong').innerText(), title)
    await shot('detail')
    const dialog = await page.locator('#cw-editor').evaluate(el => [el.clientWidth, el.scrollWidth, el.clientHeight, el.scrollHeight])
    assert.equal(dialog[0], dialog[1])
    const edit = page.locator('#cw-editor [data-editor=edit]')
    await edit.scrollIntoViewIfNeeded()
    assert.ok(await edit.evaluate(el => {
      const r = el.getBoundingClientRect()
      return el.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2))
    }), '长详情仍可到达编辑入口')
    if (dialog[3] > dialog[2]) await shot('detail-end')
    await page.keyboard.press('Escape')
    await detail.waitFor({ state: 'hidden' })
    const grid = page.locator('[data-cw-clock]')
    await grid.waitFor()
    const selected = grid.locator('.cv-block').filter({ hasText: title })
    await selected.waitFor()
    const visible = await selected.evaluate(el => {
      const r = el.getBoundingClientRect()
      return el.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2))
    })
    if (width === 844) await shot('closed')
    if (stage !== 'ui-before') {
      assert.ok(visible, name + ' 关闭详情后应看见原日程')
      assert.ok(await selected.evaluate(el => el === document.activeElement), name + ' 焦点回到原日程')
    }
    await grid.evaluate(el => {
      el.scrollTop = el.querySelector('.cv-hours').offsetHeight * 9.5 / 24
    })
    await shot('day')
    const slots = await grid.locator('.cv-block').evaluateAll(els => els.map(el => {
      const { left, right } = el.getBoundingClientRect()
      return { left, right }
    }).sort((a, b) => a.left - b.left))
    assert.equal(slots.length, 4)
    const maxWidth = Math.max(...slots.map(slot => slot.right - slot.left))
    const morning = slots.filter(slot => slot.right - slot.left < maxWidth - 1)
    assert.equal(morning.length, 3)
    assert.ok(morning[1].left >= morning[0].right - 1 && morning[2].left >= morning[1].right - 1)
    const meeting = grid.locator('.cv-block').filter({ hasText: '项目周会' })
    await (page === touch ? meeting.tap() : meeting.click())
    await detail.locator('strong').waitFor()
    assert.equal(await detail.locator('strong').innerText(), '项目周会')
    await page.keyboard.press('Escape')
    await detail.waitFor({ state: 'hidden' })
    await page.goBack()
    await entry.waitFor()
    await page.waitForLoadState('networkidle')
    if (stage !== 'ui-before') await page.waitForSelector('.home-timeline .ht-entry:focus')
    console.log(name, { dialog, visible, before, returned: await top() })
    if (width === 844) await shot('returned')
    if (stage !== 'ui-before') {
      assert.ok(Math.abs(before - await top()) <= 2, name + ' 返回位置')
      assert.ok(await entry.evaluate(el => document.activeElement === el), name + ' 返回焦点')
    }
  }
  assert.deepEqual(errors, [])
  await context.close()
})

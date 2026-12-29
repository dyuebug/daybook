// node tools/home-timeline-smoke.cjs artifacts/<本次批次>/daybook.exe
// 分离版依次传同一批次的后端、前端 exe，默认读取其同级 frontend。
const assert = require('node:assert/strict')
const review = require('./review04-fixture.cjs')

review(async ({ p, api, url, instance }) => {
  const { today: day } = await api('info')
  const { defaultCalendarId: calendarId, version } = await api('calendar/preferences')
  const post = (path, data) => api('calendar/' + path, { instance, ...data })
  await post('preferences', { version, defaultCalendarId: calendarId, timezone: 'UTC',
    workStart: '09:00', workEnd: '18:00', defaultMinutes: 60, workWeek: 31 })
  const { id: hiddenId } = await post('calendars/create', { name: '未启用日历', color: '#437248' })
  const event = (title, extra) => post('events/create', {
    calendarId, title, busy: true, timezone: 'UTC', startDate: day, endDate: day,
    startTime: '10:00', endTime: '10:45', ...extra,
  })
  const title = '阅读计划 <试验> & 日程'
  const { id } = await event(title, { description: '仅在原件详情读取' })
  const { id: recurring } = await event('每日回顾', {
    startTime: '20:00', endTime: '20:30', rule: { frequency: 'daily', count: 2 },
  })
  const { id: hidden } = await event('不可显示', { calendarId: hiddenId })
  await api('tasks', { instance, title: '待办截止', dueDate: day, dueTime: '17:45' })

  await p.clock.install({ time: new Date() })
  await p.addInitScript(({ instance, hiddenId }) => {
    localStorage.setItem('daybook.calendar.v2.' + instance, JSON.stringify({
      hidden: [hiddenId], layers: ['event', 'task', 'focus', 'knowledge'],
    }))
  }, { instance, hiddenId })
  const ranges = [], details = []
  let failKB = true, offline = false
  p.on('request', req => {
    const u = new URL(req.url())
    if (u.pathname === '/api/calendar/events/detail') details.push(u.searchParams)
    if (u.pathname === '/api/calendar/range') ranges.push(u.searchParams)
  })
  // 只在测试中断开第一次包含知识库的联合查询，其余请求全部访问实际服务。
  await p.route('**/api/calendar/range?*', route => {
    if (offline) return route.abort('failed')
    const sources = new URL(route.request().url()).searchParams.get('sources').split(',')
    if (!failKB || !sources.includes('knowledge')) return route.continue()
    failKB = false
    return route.abort('failed')
  })
  const timeline = p.locator('.home-timeline')
  const warning = timeline.locator('.ht-warning')
  await p.goto(url + '/#home')
  await warning.waitFor()
  assert.match(await warning.innerText(), /知识库图层暂不可用/)
  assert.ok((await timeline.innerText()).includes(title))
  assert.match(await timeline.innerText(), /待办截止[\s\S]*截止/)
  assert.doesNotMatch(await timeline.innerText(), /不可显示|仅在原件详情读取/)
  assert.equal(ranges.length, 2)
  assert.equal(ranges[0].get('calendarIds'), calendarId)
  assert.equal(ranges[0].get('from'), day)
  assert.equal(ranges[1].get('sources'), 'event,task,focus')
  await warning.locator('[data-home-refresh="timeline"]').click()
  await timeline.locator('.ht-entry').first().waitFor()
  await warning.waitFor({ state: 'hidden' })
  assert.equal(ranges.length, 3)
  assert.ok(ranges[2].get('sources').split(',').includes('knowledge'))
  assert.ok(ranges.every(q => q.get('instance') === instance && !q.has('showAmounts')))
  console.log('PASS 首页时间轴真实投影、隐藏日历、知识库故障降级与单卡恢复')

  const link = (eventId, occurrence, owner = instance) =>
    '#calendar/day/' + day + '/event/' + owner + '/' + eventId + '/' + occurrence
  for (const [eventId, occurrence, text, width] of [[id, 'single', title, 1366], [recurring, day, '每日回顾', 375]]) {
    await p.setViewportSize({ width, height: 820 })
    const entry = timeline.locator('a[href="' + link(eventId, occurrence) + '"]')
    await entry.waitFor()
    assert.ok(await timeline.evaluate(el => el.scrollWidth <= el.clientWidth + 1))
    await entry.click()
    const detail = p.locator('#cw-editor[open] .cwe-detail')
    await detail.locator('strong').waitFor()
    assert.equal(await detail.locator('strong').innerText(), text)
    if (occurrence === 'single') assert.match(await detail.innerText(), /仅在原件详情读取/)
    assert.equal(details.at(-1).get('id'), eventId)
    assert.equal(details.at(-1).get('occurrenceId'), occurrence)
    assert.equal(new URL(p.url()).hash, '#calendar/day/' + day)
    await p.keyboard.press('Escape')
    await detail.waitFor({ state: 'hidden' })
    await p.goBack()
    await timeline.waitFor()
  }
  assert.equal(details.length, 2)
  console.log('PASS 桌面单次、手机视口重复日程直达原件，Esc 和返回首页')

  const other = (instance[0] === '0' ? '1' : '0') + instance.slice(1)
  for (const bad of [link(hidden, 'single'), link(id, 'single', other)]) {
    await p.goto(url + '/'+ bad)
    await p.waitForSelector('.cw-stage[aria-busy=false] [data-cw-scroll]')
    assert.equal(await p.locator('#cw-editor[open]').count(), 0)
    assert.equal(details.length, 2)
    await p.goBack()
    await timeline.waitFor()
  }
  console.log('PASS 隐藏与异实例深链接均未读取详情')

  offline = true
  const card = p.locator('[data-home-card=timeline]')
  await card.locator('.section-title [data-home-refresh=timeline]').click()
  const retry = card.locator('.home-content [data-home-refresh=timeline]')
  await retry.waitFor()
  assert.equal(await timeline.count(), 0)
  await p.clock.fastForward(31000)
  assert.equal(await timeline.count(), 0, '时钟刷新不应覆盖错误并重新显示旧投影')
  assert.ok(await retry.isVisible())
  offline = false
  await retry.click()
  await timeline.waitFor()
  assert.ok((await timeline.innerText()).includes(title))
  console.log('PASS 时间轴读取失败后定时重绘不会覆盖重试入口，再次读取成功')
})

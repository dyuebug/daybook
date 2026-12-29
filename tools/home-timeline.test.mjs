import test from 'node:test'
import assert from 'node:assert/strict'
import { loadTimeline, renderTimeline } from '../frontend/pages/home/timeline.js'
import { knowledgeScope } from '../frontend/shared/api.js'
import { routeFor, visibleEvent } from '../frontend/pages/calendar/range.js'

const day = '2028-02-29', instance = 'a'.repeat(32), context = { day, instance }
const now = day + 'T12:34:00+08:00'
const event = (id, hour) => ({
  key: 'event:' + id + ':single', source: 'event', sourceId: String(id), calendarId: 'main', timeKind: 'planned', title: '日程' + id,
  occurrenceId: 'single', capabilities: { view: true },
  start: day + 'T' + hour + ':00:00+08:00', end: day + 'T' + hour + ':30:00+08:00',
})
function fixture(t, items, { prefs, patch, scopeOK = false } = {}) {
  const calls = []
  const storage = globalThis.localStorage
  globalThis.localStorage = { getItem: key => key === 'daybook.calendar.v2.' + instance && JSON.stringify(prefs ?? {}) }
  t.after(() => { globalThis.localStorage = storage })
  t.mock.method(globalThis, 'fetch', async (path, options) => {
    const { pathname, searchParams: query } = new URL(path, 'https://localhost')
    calls.push({ pathname, query, options })
    if (pathname === '/api/knowledge/scope') {
      return scopeOK ? Response.json({ userId: 'u', instanceId: 'k' }, { headers: { 'X-KB-Instance': 'k' } })
        : Response.json({ error: 'unavailable' }, { status: 503 })
    }
    if (pathname === '/api/calendar/calendars') return Response.json({ instance, calendars: [{ id: 'main' }, { id: 'other' }] })
    const layers = Object.fromEntries(query.get('sources').split(',').map(name => [name, 'ok']))
    return Response.json({ instance, items, now, zone: 'Asia/Shanghai', layers, complete: true, ...patch })
  })
  return calls
}

test('时间轴复用单日投影，按键去重，跨日裁切，保留独立截止和实际专注', async t => {
  const block = { ...event(1, 15), source: 'task', sourceId: '9', key: 'task:9:block', title: '甲 <a>' }
  const deadline = { source: 'task', sourceId: '9', key: 'task:9:deadline', title: '甲 <a>', allDay: true,
    timeKind: 'deadline', clock: '17:00', startDate: day, timezone: 'UTC' }
  const actual = { ...event(2, 11), source: 'focus', key: 'focus:1:1', timeKind: 'actual', focus: { taskTitle: '写作' } }
  const overnight = { ...event(3, 10), start: '2028-02-28T21:00:00+08:00' }
  const boundary = { ...overnight, key: 'event:4', end: day + 'T00:00:00+08:00', title: '午夜结束' }
  const calls = fixture(t, [deadline, block, block, actual, overnight, boundary])
  const data = await loadTimeline(context)
  assert.equal(calls.length, 1)
  assert.equal(calls[0].pathname, '/api/calendar/range')
  assert.equal(calls[0].options.method, 'GET')
  assert.equal(calls[0].query.get('from'), day)
  assert.equal(calls[0].query.get('until'), '2028-03-01')
  assert.equal(calls[0].query.get('instance'), instance)
  assert.equal(data.timed.length, 3)
  const html = renderTimeline(data)
  assert.match(html, /00:00/)
  assert.match(html, /日程 · 从上日延续/)
  assert.match(html, /计划执行[\s\S]*截止与全天事项[\s\S]*截止 · UTC/)
  assert.match(html, /实际专注[\s\S]*12:34 现在[\s\S]*下一项 · <\/b>计划执行/)
  assert.match(html, /截止 · UTC/)
  assert.match(html, /#calendar\/day\/2028-02-29\/task\/9/)
  assert.match(html, /甲 &lt;a&gt;/)
  assert.doesNotMatch(html, /午夜结束|甲 <a>/)
})

test('时间轴仅标注实际跨日的区段，恰好午夜结束不提示延续，空分区不展示', async t => {
  fixture(t, [
    { ...event(1, 15), end: '2028-03-01T00:00:00+08:00' },
    { ...event(2, 16), end: '2028-03-01T00:01:00+08:00' },
    { ...event(3, 17), start: '2028-02-28T16:00:00+08:00', end: '2028-03-02T09:00:00+08:00' },
  ])
  const html = renderTimeline(await loadTimeline(context))
  assert.match(html, /日程1<\/span><small>[^<]*(?:<b>下一项 · <\/b>)?日程<\/small>/)
  assert.match(html, /日程2<\/span><small>日程 · 延续至次日/)
  assert.match(html, /日程3<\/span><small>日程 · 跨日延续/)
  assert.doesNotMatch(html, /ht-marks/)
})

test('仅查所选来源，隐藏日历不加载，财务不可用可单独重试且不请求金额', async t => {
  const calls = fixture(t, [event(1, 11), { ...event(2, 12), calendarId: 'other' }], {
    prefs: { hidden: ['other'], layers: ['finance', 'invalid'] },
    patch: { layers: { event: 'ok', financeSummary: 'unavailable' }, complete: false },
  })
  const html = renderTimeline(await loadTimeline(context))
  assert.equal(calls.length, 2)
  assert.equal(calls[1].query.get('calendarIds'), 'main')
  assert.equal(calls[1].query.get('sources'), 'event,financeSummary')
  assert.equal(calls[1].query.has('showAmounts'), false)
  assert.match(html, /账本图层暂不可用/)
  assert.match(html, /data-home-refresh="timeline"/)
  assert.match(html, /日程1/)
  assert.doesNotMatch(html, /日程2/)
})

test('知识库不可用时仅加载其他图层，业务实例异常与取消均不回退', async t => {
  const calls = fixture(t, [event(1, 13)], { prefs: { layers: ['knowledge'] } })
  const html = renderTimeline(await loadTimeline(context))
  assert.match(html, /知识库图层暂不可用/)
  assert.match(html, /日程1/)
  assert.equal(calls[1].query.get('sources'), 'event')
  await assert.rejects(loadTimeline({ ...context, instance: 'wrong' }), { code: 'INSTANCE_CONFLICT' })
  const controller = new AbortController()
  controller.abort()
  await assert.rejects(loadTimeline({ ...context, signal: controller.signal }), { name: 'AbortError' })
  assert.equal(calls.length, 3)
})

test('大量投影仍显示下一项，非当日不出现现在标记', async t => {
  fixture(t, [...Array.from({ length: 1000 }, (_, i) => event(i, 10)), event('next', 13)])
  const data = await loadTimeline(context)
  const html = renderTimeline(data)
  assert.match(html, /日程next/)
  assert.match(html, /另有 996 项/)
  assert.doesNotMatch(renderTimeline({ ...data, now: '2028-03-01T12:34:00+08:00' }), /现在|下一项/)
})

test('知识库开启时带范围头且丢弃错配文档', async t => {
  const item = { key: 'knowledge:d', source: 'knowledge', title: '不应可见', allDay: true,
    startDate: day, timeKind: 'business', knowledge: { instanceId: 'old' } }
  const calls = fixture(t, [item], { prefs: { layers: ['knowledge'] }, scopeOK: true })
  const html = renderTimeline(await loadTimeline(context))
  assert.equal(calls[1].options.headers['X-KB-Instance'], knowledgeScope().instanceId)
  assert.match(html, /知识库图层暂不可用/)
  assert.doesNotMatch(html, /不应可见/)
})

test('首页路由打开所选可见日程和改期实例，不按 URL 直接加载详情', async t => {
  const single = event(12, 14)
  const moved = { ...event(13, 15), occurrenceId: '2028-02-23', key: 'event:13:2028-02-23' }
  fixture(t, [single, moved])
  const html = renderTimeline(await loadTimeline(context))
  const model = { instance, hidden: [], itemsByKey: new Map([[single.key, single], [moved.key, moved]]) }
  for (const item of [single, moved]) {
    const path = 'calendar/day/' + day + '/event/' + instance + '/' + item.sourceId + '/' + item.occurrenceId
    assert.ok(html.includes('href="#' + path + '"'))
    const route = routeFor(path, {}, day)
    assert.equal(route.mode, 'day')
    assert.equal(route.day, day)
    assert.equal(visibleEvent(model, route.eventRef), item)
    assert.equal(visibleEvent({ ...model, instance: 'b'.repeat(32) }, route.eventRef), undefined)
    assert.equal(visibleEvent({ ...model, hidden: ['main'] }, route.eventRef), undefined)
    assert.equal(visibleEvent({ ...model, itemsByKey: new Map() }, route.eventRef), undefined)
    assert.equal(visibleEvent({ ...model, itemsByKey: new Map([[item.key, { ...item, capabilities: {} }]]) }, route.eventRef), undefined)
  }
  for (const tail of ['0/single', '1/single/', '1/2027-02-29', '1/%2F', '9223372036854775808/single', '01/single']) {
    assert.equal(routeFor('calendar/day/' + day + '/event/' + instance + '/' + tail, {}, day).eventRef, undefined)
  }
})

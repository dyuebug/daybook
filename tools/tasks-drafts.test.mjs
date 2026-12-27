import assert from 'node:assert/strict'
import test from 'node:test'
import { createDrafts } from '../frontend/pages/tasks/drafts.js'
import { createStore } from '../frontend/pages/tasks/store.js'

const item = (id = 1, version = 1) => ({ id, version, title: '原题', body: '', priority: 0 })
const failure = status => Object.assign(new Error('保存失败'), { status })

function fixture(t) {
  const store = new Map(), clock = new Map(), calls = [], events = [], sessions = []
  const browser = new EventTarget()
  globalThis.document = new EventTarget()
  globalThis.addEventListener = browser.addEventListener.bind(browser)
  globalThis.removeEventListener = browser.removeEventListener.bind(browser)
  globalThis.sessionStorage = {
    getItem: key => store.get(key),
    setItem: (key, value) => store.set(key, value),
    removeItem: key => store.delete(key),
  }
  t.mock.method(globalThis, 'setTimeout', (fn, ms) => { clock.set(fn, ms); return fn })
  t.mock.method(globalThis, 'clearTimeout', fn => clock.delete(fn))
  function start(instance = 'one') {
    const manager = createDrafts({
      instance,
      change: (id, task, state) => events.push({ id, task, state }),
      save: (id, patch) => new Promise((resolve, reject) => calls.push({ id, patch, resolve, reject })),
    })
    sessions.push(manager)
    return manager
  }
  t.after(() => {
    sessions.forEach(manager => manager.destroy())
    for (const key of ['document', 'sessionStorage', 'addEventListener', 'removeEventListener']) delete globalThis[key]
  })
  const tick = () => new Promise(resolve => setImmediate(resolve))
  async function fire(ms) {
    const jobs = [...clock.keys()].filter(fn => clock.get(fn) === ms)
    assert.ok(jobs.length, '缺少定时任务 ' + ms)
    for (const fn of jobs) { clock.delete(fn); fn() }
    await tick()
  }
  return { start, fire, tick, browser, store, clock, calls, events }
}

test('重复任务连续编辑时每次在途保存都保留未来范围，撤回全部输入不发送空范围', async t => {
  const { start, tick, calls } = fixture(t)
  const d = start()
  d.sync(item())
  d.edit(1,{title:'第一批',repeatScope:'future'})
  const pending = d.flush(1)
  await tick()
  d.edit(1,{body:'第二批',repeatScope:'future'})
  calls[0].resolve({...item(1,2),title:'第一批'})
  await tick()
  assert.deepEqual(calls.map(c => c.patch.repeatScope),['future','future'])
  calls[1].resolve({...item(1,3),title:'第一批',body:'第二批'})
  await pending
  d.edit(1,{title:'新标题',repeatScope:'future'})
  d.edit(1,{title:'第一批',repeatScope:'future'})
  assert.equal(d.pending(),false)
})

test('永久删除尚未加载的任务只清理对应草稿，刷新后不再出现', t => {
  const { start } = fixture(t)
  const first = start()
  for (const id of [1,2]) {
    first.sync(item(id))
    first.edit(id,{ title:'未保存' })
  }
  first.destroy()
  const second = start()
  assert.deepEqual(second.missing(),[1,2])
  second.forget(1)
  assert.deepEqual(start().missing(),[2])
})

test('同一范围的并发刷新共用读取，连续输入不重复查询或回退草稿', async t => {
  const controller = new AbortController()
  t.after(() => controller.abort())
  const store = createStore(() => {}, controller.signal)
  const payload = { items:[item()], lists:[], tags:[], instance:'refresh', today:'2026-12-26', nowUnix:1 }
  let reads = 0
  t.mock.method(globalThis,'fetch',async () => {
    reads++
    return {ok:true, status:200, json:async () => payload}
  })
  await store.refresh()
  const reading = store.refresh()
  assert.equal(store.refresh(),reading)
  for (let i=1; i<=6; i++) store.model.drafts.edit(1,{body:'输入'+i})
  await reading
  assert.equal(reads,2)
  assert.equal(store.model.items.get(1).body,'输入6')
})

test('载入最新期间暂停重试、联网重放和离开提交，读取失败后仍可手动保存', async t => {
  const { start, fire, calls, clock, tick, browser } = fixture(t)
  const d = start()
  d.sync(item())
  d.edit(1, { body:'保留草稿' })
  await fire(500)
  calls[0].reject(failure(0))
  await tick()
  assert.equal(clock.size, 1)
  const resume = d.pause(1)
  assert.equal(clock.size, 0)
  browser.dispatchEvent(new Event('online'))
  await assert.rejects(d.flushAll(), /正在载入/)
  await tick()
  assert.equal(calls.length, 1)
  assert.ok(d.pending())
  resume()
  const saved = d.retry(1)
  await tick()
  assert.deepEqual(calls[1].patch,calls[0].patch)
  calls[1].resolve({ ...item(1,2),body:'保留草稿' })
  await saved
  assert.equal(d.pending(),false)
})

test('防抖及任务隔离，同一任务只发送最新增量并按版本串行写入', async t => {
  const { start, fire, calls, events, tick, clock } = fixture(t)
  const d = start()
  d.sync(item())
  d.sync(item(2))
  assert.equal(events.length, 0)
  d.edit(1, { title: '一' })
  d.edit(1, { title: '一号', id: 2, version: 7 })
  d.edit(2, { body: '二号' })
  assert.equal(clock.size, 2)
  await fire(500)
  assert.deepEqual(calls.map(c => [c.id, c.patch.version]), [[1, 1], [2, 1]])
  assert.equal(calls[0].patch.title, '一号')
  const p = d.flush(1)
  assert.equal(p, d.flush(1))
  d.edit(1, { title: '原题', body: '新输入' })
  calls[1].resolve({ ...item(2, 2), body: '二号' })
  calls[0].resolve({ ...item(1, 2), title: '一号' })
  await tick()
  assert.equal(calls.length, 3)
  assert.deepEqual(calls[2].patch, { title: '原题', body: '新输入', version: 2, requestId: calls[2].patch.requestId })
  assert.doesNotMatch(events.at(-1).task.title, /一号/)
  calls[2].resolve({ ...item(1, 3), body: '新输入' })
  assert.equal((await p).version, 3)
  assert.equal(d.sync(item()).body, '新输入')
  assert.equal(d.state(2).status, 'saved')
  assert.equal(d.pending(), false)
})

test('防抖窗口内改回原值不产生写入，也不遗留未提交提示', async t => {
  const { start, calls, store, clock } = fixture(t)
  const d = start()
  d.sync(item())
  d.edit(1, { title: '临时', priority: 3 })
  d.edit(1, { title: '原题' })
  assert.equal(d.pending(), true)
  d.edit(1, { priority: 0 })
  assert.equal(d.pending(), false)
  await d.flushAll()
  assert.equal(clock.size, 0)
  assert.equal(calls.length, 0)
  assert.equal(store.size, 0)
})

test('网络错误限次重试，重放原请求后再提交后续输入', async t => {
  const { start, fire, calls, clock, tick, browser } = fixture(t)
  const d = start()
  d.sync(item())
  d.edit(1, { body: '第一笔' })
  for (const delay of [500, 1000, 2000]) {
    await fire(delay)
    assert.deepEqual(calls.at(-1).patch, calls[0].patch)
    calls.at(-1).reject(new TypeError('断网'))
    await tick()
  }
  assert.equal(clock.size, 0)
  browser.dispatchEvent(new Event('online'))
  await tick()
  assert.deepEqual(calls[3].patch, calls[0].patch)
  d.edit(1, { priority: 3 })
  calls[3].resolve({ ...item(1, 2), body: '第一笔' })
  await tick()
  assert.equal(calls[4].patch.version, 2)
  assert.equal(calls[4].patch.priority, 3)
  assert.notEqual(calls[4].patch.requestId, calls[0].patch.requestId)
  calls[4].resolve({ ...item(1, 3), priority: 3, body: '第一笔' })
  await d.flushAll()
  assert.equal(d.pending(), false)
})

test('校验与配对失效保留输入，不自动重试被拒绝的提交', async t => {
  const { start, fire, calls, clock, tick, events } = fixture(t)
  const d = start()
  d.sync(item())
  d.edit(1, { title: '' })
  await fire(500)
  calls[0].reject(failure(400))
  await tick()
  assert.equal(events.at(-1).task.title, '')
  assert.equal(clock.size, 0)
  d.edit(1, { title: '新标题' })
  await fire(500)
  calls[1].reject(new Error('PAIR'))
  await tick()
  assert.equal(clock.size, 0)
  assert.match(d.state(1).message, /配对/)
  const p = d.retry(1)
  await tick()
  assert.equal(calls[2].patch.title, '新标题')
  calls[2].resolve({ ...item(1, 2), title: '新标题' })
  await p
  assert.equal(d.pending(), false)
})

test('版本冲突后禁止自动覆盖，跨重载保留草稿直到用户明确放弃', async t => {
  const { start, fire, calls, tick, store, clock } = fixture(t)
  let d = start()
  d.sync(item())
  d.edit(1, { body: '草稿' })
  await fire(500)
  calls[0].reject(failure(409))
  await tick()
  assert.equal(d.state(1).status, 'conflict')
  d.edit(1, { title: '补充' })
  await assert.rejects(d.retry(1), { status: 409 })
  d.destroy()
  assert.equal(start('two').sync(item()).body, '')
  d = start()
  const latest = { ...item(1, 2), body: '远端' }
  assert.deepEqual(d.sync(latest), { ...latest, body: '草稿', title: '补充' })
  assert.equal(clock.size, 0)
  await assert.rejects(d.flushAll(), { status: 409 })
  assert.equal(calls.length, 1)
  assert.deepEqual(d.discard(latest), latest)
  assert.equal(d.pending(), false)
  assert.equal(store.size, 0)
})

test('重载时恢复未确认写入，旧会话的迟到响应不能清除新会话的草稿', async t => {
  const { start, fire, calls, tick, store, events } = fixture(t)
  const first = start()
  first.sync(item())
  first.edit(1, { title: '草稿' })
  await fire(500)
  first.destroy()
  const next = start()
  assert.equal(next.sync(item()).title, '草稿')
  next.edit(1, { title: '重开后又改' })
  const v2 = { ...item(1, 2), title: '草稿' }
  calls[0].resolve(v2)
  await tick()
  assert.equal(events.at(-1).task.title, '重开后又改')
  assert.equal(store.size, 1)
  await fire(500)
  assert.deepEqual(calls[1].patch, calls[0].patch)
  calls[1].resolve(v2)
  await tick()
  assert.equal(calls[2].patch.title, '重开后又改')
  calls[2].resolve({ ...item(1, 3), title: '重开后又改' })
  await next.flushAll()
  assert.equal(store.size, 0)
})

test('在途请求期间列表刷新带来新版本时，后续输入不可自动覆盖远端', async t => {
  const { start, fire, calls, tick } = fixture(t)
  const d = start()
  d.sync(item())
  d.edit(1, { body: '本地' })
  await fire(500)
  d.edit(1, { body: '修改后' })
  d.sync({ ...item(1, 3), body: '别处更新' })
  calls[0].resolve({ ...item(1, 2), body: '本地' })
  await tick()
  assert.equal(calls.length, 1)
  assert.equal(d.state(1).status, 'conflict')
  assert.equal(d.sync(item(1, 3)).body, '修改后')
})

test('未提交时拦截离开，进入后台主动保存，禁用浏览器缓存时仍能写入', async t => {
  const { start, calls, browser, tick } = fixture(t)
  sessionStorage.setItem = () => { throw new Error('已禁用存储') }
  const d = start()
  d.sync(item())
  d.edit(1, { body: '保留输入' })
  assert.match(d.state(1).message, /无法暂存/)
  const leave = () => browser.dispatchEvent(new Event('beforeunload', { cancelable: true }))
  assert.equal(leave(), false)
  document.hidden = true
  document.dispatchEvent(new Event('visibilitychange'))
  await tick()
  calls[0].resolve({ ...item(1, 2), body: '保留输入' })
  await d.flushAll()
  assert.equal(leave(), true)
})

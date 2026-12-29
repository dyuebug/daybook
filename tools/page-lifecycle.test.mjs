import test from 'node:test'
import assert from 'node:assert/strict'
import { readScope, writeOnce } from '../frontend/shared/async.js'
import { api, knowledgeScope } from '../frontend/shared/api.js'
import { publishChange, subscribeChange } from '../frontend/shared/changes.js'

test('旧读取即使忽略取消，迟到的成功和错误也不能提交', async () => {
  for (const fail of [false, true]) {
    const scope = readScope(), delay = Promise.withResolvers()
    let ticket
    const old = scope.run(ctx => { ticket = ctx; return delay.promise })
    const next = scope.run(({ version }) => version)
    assert.equal(ticket.current(), false)
    assert.equal(ticket.signal.aborted, true)
    assert.equal(await next, ticket.version + 1)
    if (fail) delay.reject(Error('旧失败'))
    else delay.resolve('旧成功')
    assert.equal(await old, undefined)
    await assert.rejects(scope.run(async ctx => { ticket = ctx; throw Error('当前失败') }), /当前失败/)
    assert.equal(ticket.signal.aborted, true)
    assert.equal(scope.busy, false)
  }
})

test('仅合并在途同键读取，切换资源和主动取消均终止旧读取', async () => {
  const scope = readScope(), delay = Promise.withResolvers()
  let calls = 0
  const read = () => { calls++; return delay.promise }
  const first = scope.run(read, 'a')
  assert.equal(scope.run(read, 'a'), first)
  const second = scope.run(read, 'b')
  assert.equal(calls, 2)
  assert.equal(scope.busy, true)
  scope.cancel()
  delay.resolve(7)
  assert.deepEqual(await Promise.all([first, second]), [undefined, undefined])
  assert.equal(await scope.run(read, 'b'), 7)
  assert.equal(await scope.run(read, 'b'), 7)
  assert.equal(calls, 4)
})

test('取消后迟到的 401 不触发解绑，当前 401 保留配对处理', async t => {
  const scope = readScope(), delay = Promise.withResolvers()
  const original = globalThis.dispatchEvent
  let unpairs = 0
  globalThis.dispatchEvent = event => { if (event.type === 'daybook:unpair') unpairs++ }
  t.after(() => { globalThis.dispatchEvent = original })
  t.mock.method(globalThis, 'fetch', () => delay.promise)
  const read = ({ signal }) => api('info', null, undefined, signal)
  const old = scope.run(read)
  scope.cancel()
  delay.resolve({ status: 401 })
  await old
  assert.equal(unpairs, 0)
  await assert.rejects(scope.run(read), /PAIR/)
  assert.equal(unpairs, 1)
})

test('读取响应体时取消，迟到的知识库响应不能绑定实例或用户', async t => {
  const controller = new AbortController(), entered = Promise.withResolvers(), data = Promise.withResolvers()
  const instanceId = 'cancelled'
  t.mock.method(globalThis, 'fetch', async () => ({
    ok: true, status: 200, headers: new Headers({ 'X-KB-Instance': instanceId }),
    json() { entered.resolve(); return data.promise },
  }))
  const before = knowledgeScope()
  const read = api('knowledge/books', null, undefined, controller.signal)
  await entered.promise
  controller.abort()
  data.resolve({ instanceId, userId: 'test' })
  await assert.rejects(read, { name: 'AbortError' })
  assert.equal(knowledgeScope(), before)
})

test('普通写入只发一次，保留明确拒绝，丢失回执时提示核对', async () => {
  const conflict = Object.assign(Error('冲突'), { code: 'VERSION_CONFLICT', status: 409 })
  for (const failure of [conflict, Error('PAIR')]) {
    await assert.rejects(writeOnce(() => Promise.reject(failure)), err => err === failure)
  }
  for (const failure of [new TypeError(), new SyntaxError(), new DOMException('', 'AbortError'),
    new DOMException('', 'TimeoutError'), { status: 408 }, { status: 503 }]) {
    let calls = 0
    await assert.rejects(writeOnce(() => { calls++; throw failure }), { code: 'WRITE_UNKNOWN' })
    assert.equal(calls, 1)
  }
  assert.equal(await writeOnce(() => Promise.resolve(1)), 1)
})

test('业务事件按类型、实例、资源和日期过滤，兼容旧事件并合并刷新', async t => {
  globalThis.window = new EventTarget()
  t.after(() => { delete globalThis.window })
  let calls = 0
  const event = 'daybook:health-change', detail = { instance: 'a', id: 5, date: '2026-12-29' }
  const off = subscribeChange(event, detail, () => calls++)
  publishChange('daybook:other', detail)
  for (const patch of [{ instance: 'b' }, { id: 2 }, { date: '2026-12-28' }])
    publishChange(event, { ...detail, ...patch })
  await Promise.resolve()
  assert.equal(calls, 0)
  publishChange(event, detail)
  publishChange(event, detail)
  await Promise.resolve()
  assert.equal(calls, 1)
  window.dispatchEvent(new CustomEvent(event, { detail }))
  await Promise.resolve()
  assert.equal(calls, 2)
  off()
  publishChange(event, detail)
  await Promise.resolve()
  assert.equal(calls, 2)
})

test('切换实例或销毁组件后，已排队刷新也失效', async t => {
  globalThis.window = new EventTarget()
  t.after(() => { delete globalThis.window })
  let calls = 0, instance = 'a'
  const owner = new AbortController(), event = 'daybook:health-change'
  subscribeChange(event, { instance: () => instance, signal: owner.signal }, () => calls++)
  publishChange(event, { instance })
  instance = 'b'
  await Promise.resolve()
  assert.equal(calls, 0)
  publishChange(event, { instance })
  instance = 'c'
  publishChange(event, { instance })
  await Promise.resolve()
  assert.equal(calls, 1)
  calls = 0
  publishChange(event, { instance })
  owner.abort()
  await Promise.resolve()
  publishChange(event, { instance })
  await Promise.resolve()
  assert.equal(calls, 0)
})

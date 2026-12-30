import test from 'node:test'
import assert from 'node:assert/strict'
import { bindDrag, homeLayout, normalizeLayout, presetLayout } from '../frontend/pages/home/layout.js'

const ids = ['priorities', 'timeline', 'tasks', 'habits', 'focus', 'health', 'water', 'finance',
  'countdown', 'notes', 'documents', 'notifications', 'sync', 'quick', 'links']
const cards = ids.map((id) => ({ id, title: '标题', size: id === 'tasks' ? 'wide' : 'normal' }))
const visible = (layout) => layout.filter((item) => !item.hidden).map((item) => item.id)

test('原生鼠标拖动开始后的 pointercancel 仍允许放下，取消触控不得移动', () => {
  const list = { setPointerCapture() {}, hasPointerCapture: () => true }
  const moves = []
  const target = (id) => {
    const row = { dataset: { id }, classList: { add() {}, remove() {} } }
    return { closest: () => row }
  }
  const start = { target: target('tasks'), dataTransfer: { setData() {} } }
  const end = { target: target('timeline'), preventDefault() {} }
  bindDrag(list, (...args) => moves.push(args))
  list.ondragstart(start)
  list.onpointercancel({ pointerType: 'mouse', isPrimary: true })
  list.ondragover(end)
  list.ondrop(end)
  list.ondragend()
  assert.deepEqual(moves, [['tasks', 'timeline']])
  list.onpointerdown({ ...start, pointerType: 'touch', isPrimary: true })
  list.onpointercancel({ pointerType: 'touch', isPrimary: true })
  list.ondrop(end)
  assert.deepEqual(moves, [['tasks', 'timeline']])
})

test('桌面默认顺序与尺寸取自注册表，手机任务、日程、快捷、习惯和健康优先', () => {
  const desktop = homeLayout(cards, '', false)
  assert.deepEqual(visible(desktop), ids)
  assert.equal(desktop[2].size, 'wide')
  const mobile = homeLayout(cards, '', true)
  assert.deepEqual(visible(mobile).slice(0, 5), ['tasks', 'timeline', 'quick', 'habits', 'health'])
  assert.equal(mobile[0].size, 'normal')
})

test('预设保留所有隐藏项供恢复，不生成越权卡片，重复归一化幂等', () => {
  const partial = cards.filter(({ id }) => !['documents', 'finance'].includes(id))
  for (const mobile of [true, false]) {
    for (const mode of ['default', 'work', 'life', 'minimal']) {
      const layout = presetLayout(partial, mobile, mode)
      assert.equal(layout.length, partial.length)
      assert.deepEqual(layout, normalizeLayout(partial, mobile, JSON.parse(JSON.stringify(layout))))
      assert.ok(layout.every((item) => partial.some(({ id }) => id === item.id)))
      assert.ok(visible(layout).length)
      if (mode === 'minimal') assert.deepEqual(visible(layout), ['tasks', 'timeline', 'quick', 'habits'])
      if (mode === 'work') {
        assert.ok(!visible(layout).includes('health'))
        assert.ok(visible(layout).includes('links'))
      }
      if (mode === 'life') assert.ok(!visible(layout).includes('focus'))
    }
    assert.deepEqual(presetLayout(partial, mobile, 'constructor'), normalizeLayout(partial, mobile))
    assert.deepEqual(visible(presetLayout([{ id: 'water' }], mobile, 'minimal')), ['water'])
  }
})

test('损坏偏好去重，过滤未知 ID 与注入属性，拒绝全隐藏，新增项保留可用', () => {
  const bad = [null, { id: '__proto__' }, { id: '<img>' }, { id: 'quick', hidden: 'true', size: '<svg>', data: 'x' },
    { id: 'quick' }, { id: 'tasks', hidden: true }]
  const list = normalizeLayout(cards, false, bad)
  assert.deepEqual(list[0], { id: 'quick', hidden: false, size: 'normal' })
  assert.deepEqual(list[1], { id: 'tasks', hidden: true, size: 'wide' })
  assert.equal(list.length, cards.length)
  assert.equal(new Set(list.map((item) => item.id)).size, cards.length)
  assert.deepEqual(visible(normalizeLayout(cards, false, ids.map((id) => ({ id, hidden: true })))), ids)
  assert.deepEqual(normalizeLayout([], true, bad), [])
})

test('按实例和屏幕读取，损坏 JSON 和禁止访问本地存储均可回退', (t) => {
  const original = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  t.after(() => {
    if (original) Object.defineProperty(globalThis, 'localStorage', original)
    else delete globalThis.localStorage
  })
  const saved = new Map([
    ['daybook.home.v1.desktop.a', JSON.stringify(presetLayout(cards, false, 'minimal'))],
    ['daybook.home.v1.mobile.b', '{'],
  ])
  Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: {
    getItem(key) {
      if (key.endsWith('.blocked')) throw new Error('拒绝访问')
      return saved.get(key) ?? null
    },
  } })
  assert.deepEqual(visible(homeLayout(cards, 'a', false)), ['tasks', 'timeline', 'quick', 'habits'])
  assert.deepEqual(visible(homeLayout(cards, 'b', false)), ids)
  assert.deepEqual(visible(homeLayout(cards, 'blocked', false)), ids)
  for (const instance of ['a', 'b']) assert.deepEqual(homeLayout(cards, instance, true), homeLayout(cards, '', true))
})

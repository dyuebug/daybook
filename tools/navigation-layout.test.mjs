import test from 'node:test'
import assert from 'node:assert/strict'
import { meta } from '../frontend/shared/state.js'
import { groups, normalize, sections, slots } from '../frontend/app/nav-layout.js'

const keys = [...Object.keys(meta), 'task/inbox', 'calendar/classic', 'ledger/accounts']
const visible = (layout, local, editing) => sections(layout, local, editing).flatMap(([, , items]) => items)

test('默认七组覆盖注册表和三个真实子入口，固定后从原组移出', () => {
  const layout = normalize()
  assert.deepEqual(groups.flatMap(([, , items]) => items).sort(), [...keys].sort())
  assert.equal(sections(layout, true).length, 7)
  assert.deepEqual(visible(layout, true).sort(), [...keys].sort())
  assert.deepEqual(layout.pins, ['home', 'task/inbox', 'calendar', 'task'])
  assert.deepEqual(slots(layout, true), ['home', 'task', 'calendar'])
  const pinned = normalize({ pins: ['water', 'stats', 'water'], hidden: ['stats'] })
  assert.deepEqual(pinned.pins, ['water'])
  assert.deepEqual(visible(pinned, true).sort(), keys.filter((k) => k !== 'stats').sort())
  assert.deepEqual(visible(pinned, true, true).sort(), [...keys].sort())
})

test('非法、重复及旧版偏好只保留白名单入口，次序归一化可重复执行', () => {
  const invalid = ['constructor', '__proto__', '<img>', 1, null, {}, 'unknown']
  const layout = normalize({
    icons: 'false',
    order: [...invalid, 'knowledge', 'knowledge', 'note'],
    pins: [...invalid, 'task'],
    folded: [...invalid, 'work', 'work'],
    mobile: [...invalid, 'focus', 'focus'],
    hidden: 'health',
  })
  assert.equal(layout.icons, null)
  assert.deepEqual(layout.order.slice(0, 2), ['knowledge', 'note'])
  assert.deepEqual(layout.order.slice().sort(), [...keys].sort())
  assert.deepEqual(layout.pins, ['task'])
  assert.deepEqual(layout.folded, ['work'])
  assert.deepEqual(slots(layout, true), ['focus', 'home', 'task'])
  assert.deepEqual(normalize(JSON.parse(JSON.stringify(layout))), layout)
})

test('共享视图过滤已固定的本机助手，保留本机偏好且保证三个可用槽位', () => {
  for (const hidden of [keys, keys.slice(2), ['home', 'task'], []]) {
    const layout = normalize({ hidden, pins: ['assistant'], mobile: ['assistant', 'task', 'calendar'] })
    const local = slots(layout, true)
    const paired = slots(layout, false)
    assert.equal(new Set(paired).size, 3)
    assert.ok(paired.every((k) => visible(layout, false).includes(k)))
    assert.ok(!visible(layout, false, true).includes('assistant'))
    assert.ok(!paired.includes('assistant'))
    assert.deepEqual(slots(layout, true), local)
    if (!hidden.length) assert.equal(local[0], 'assistant')
  }
})

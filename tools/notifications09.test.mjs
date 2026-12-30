import test from 'node:test'
import assert from 'node:assert/strict'
import { groupNotifications } from '../frontend/pages/notifications/groups.js'

test('同一事项同时刻按渠道合并，保留原始状态、顺序及每条操作标识', () => {
  const first = { module:'task', taskId:2, at:123, id:'a', channel:'local', state:'sent', title:'同名' }
  const second = { ...first, id:'b', channel:'qq', state:'unknown' }
  const other = { ...first, id:'c', taskId:3 }
  const later = { ...first, id:'d', at:124 }
  assert.deepEqual(groupNotifications([first,other,second,later]), [[first,second],[other],[later]])
})

test('不同日程实例、无时刻或无原件记录不合并', () => {
  const first = { module:'calendar', eventId:1, originalKey:'2026-12-30', at:123, id:'a' }
  const items = [first, {...first,id:'b',originalKey:'2026-12-31'}, {...first,id:'c',at:0},
    {...first,id:'d',at:0}, {id:'e',at:123}, {id:'f',at:123}]
  assert.deepEqual(groupNotifications(items), items.map(i => [i]))
})

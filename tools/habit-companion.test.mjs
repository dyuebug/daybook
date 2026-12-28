import test from 'node:test'
import assert from 'node:assert/strict'
import { habitCompanion } from '../frontend/pages/tasks/habit-companion.js'

const today = '2026-01-01'

test('陪伴人物仅跟随已确认摘要，不把无计划或四舍五入的百分比当作全部完成', () => {
  for (const [state, home] of [
    ['rest', { planned:0, remaining:0 }],
    ['welcome', { planned:2, done:0, remaining:2 }],
    ['cheer', { planned:2, done:1, remaining:1, rate:100 }],
    ['complete', { planned:2, done:2, remaining:0 }],
  ]) {
    const svg = habitCompanion({today, date:today, home})
    assert.ok(svg.includes('data-pose="' + state + '"'))
    assert.match(svg, /aria-hidden="true"/)
  }
})

test('历史日不触发今日庆祝，勋章使用独立姿态', () => {
  const data = {today, date:'2025-12-31', home:{ planned:1, done:1, remaining:0 }}
  assert.match(habitCompanion(data), /data-pose="history"/)
  assert.match(habitCompanion({award:true}), /data-pose="award"/)
})

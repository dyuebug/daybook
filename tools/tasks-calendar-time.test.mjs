import assert from 'node:assert/strict'
import test from 'node:test'
import { advance, period, slot, dropSchedule, firstDay, lastDay } from '../frontend/pages/tasks/calendar-time.js'
import { atMinute } from '../frontend/pages/tasks/calendar-gestures.js'

test('周一开始补齐六周，闰日和跨年按自然日计算', () => {
  const days = period('month','2024-02-29')
  assert.deepEqual([days.length,days[0],days.at(-1)],[42,'2024-01-29','2024-03-10'])
  assert.equal(days.filter(day=>day==='2024-02-29').length,1)
  assert.deepEqual(period('week','2025-01-01'),period('agenda','2024-12-30'))
  assert.deepEqual(period('day','2025-01-01'),['2025-01-01'])
})

test('翻页限制月末和任务模块允许的日期范围', () => {
  assert.equal(advance('month','2024-01-31',1),'2024-02-29')
  assert.equal(advance('month','2025-03-31',-1),'2025-02-28')
  assert.equal(advance('month','2025-01-31',-1),'2024-12-31')
  for (const mode of ['month','week','day','agenda']) {
    assert.equal(advance(mode,firstDay,-1),firstDay)
    assert.equal(advance(mode,lastDay,1),lastDay)
  }
})

test('时间轴以十五分钟吸附，时长边缘可到次日零点，拒绝倒序和空区间', () => {
  const axis = {getBoundingClientRect:()=>({top:-120,height:1440})}
  assert.equal(atMinute(axis,-200),0)
  assert.equal(atMinute(axis,490),600)
  assert.equal(atMinute(axis,490,true),615)
  assert.equal(atMinute(axis,1320),1425)
  assert.equal(atMinute(axis,1320,true),1440)
  const task={startDate:'2024-12-31',startTime:'22:30',dueDate:'2025-01-01',dueTime:'01:00'}
  for (const value of [null,1349,1350]) assert.equal(dropSchedule(task,task.startDate,value,true),undefined)
  assert.deepEqual(dropSchedule(task,task.startDate,1440,true),slot(task.startDate,1350,90))
  assert.deepEqual(dropSchedule(task,'2024-02-29',1410,false),slot('2024-02-29',1410,150))
})

test('拖动混合精度时间块保留原时长，全天任务按估时转成时段', () => {
  const task = {startDate:'2028-02-29',startTime:'23:00',dueDate:'2028-03-01',dueTime:''}
  const day = '2028-03-10'
  assert.deepEqual(dropSchedule(task,day,540,false),slot(day,540,25*60))
  const morning = {...task,startTime:'',dueTime:'10:00'}
  assert.deepEqual(dropSchedule(morning,day,540,false),slot(day,540,34*60))
  assert.deepEqual(dropSchedule({...morning,startDate:morning.dueDate},day,540,false),slot(day,540,10*60))
  assert.deepEqual(dropSchedule({...task,startTime:'',estimateMinutes:30},day,540,false),slot(day,540,30))
})

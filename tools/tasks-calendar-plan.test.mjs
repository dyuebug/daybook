import assert from 'node:assert/strict'
import test from 'node:test'
import { proposal } from '../frontend/pages/tasks/calendar-plan.js'
import { dropSchedule } from '../frontend/pages/tasks/calendar-time.js'

test('空白日期默认全天，时间列点击带入一小时并允许跨午夜', () => {
  assert.deepEqual(proposal({date:'2032-02-29'}),{
    startDate:'2032-02-29',startTime:'',dueDate:'2032-02-29',dueTime:'',allDay:true,
  })
  assert.deepEqual(proposal({date:'2032-02-29',time:'23:30'}),{
    startDate:'2032-02-29',startTime:'23:30',dueDate:'2032-03-01',dueTime:'00:30',allDay:false,
  })
})

test('拖动跨年任务的第二天时保留跨度和原时刻', () => {
  const task = {startDate:'2030-12-31',startTime:'23:45',dueDate:'2031-01-01',dueTime:'01:00'}
  const change = dropSchedule(task,'2032-03-01',null,false,'2031-01-01')
  assert.deepEqual(proposal({task,...change}),{
    startDate:'2032-02-29',startTime:'23:45',dueDate:'2032-03-01',dueTime:'01:00',allDay:false,
  })
})

test('仅截止时刻的任务换日后保留单端点，拖动到具体时段时使用原估时', () => {
  const task = {startDate:'',startTime:'',dueDate:'2032-02-29',dueTime:'11:10',estimateMinutes:45}
  assert.deepEqual(proposal({task,date:'2032-03-01'}),{
    startDate:'',startTime:'',dueDate:'2032-03-01',dueTime:'11:10',allDay:false,
  })
  assert.deepEqual(proposal({task,...dropSchedule(task,'2032-12-31',1425,false)}),{
    startDate:'2032-12-31',startTime:'23:45',dueDate:'2033-01-01',dueTime:'00:30',allDay:false,
  })
})

test('没有日期的待排期任务以选定日期或个人时区今天为默认值', () => {
  const task = {startDate:'',dueDate:'',startTime:'',dueTime:''}
  assert.equal(proposal({task},'2032-03-01').dueDate,'2032-03-01')
  assert.equal(proposal({task,date:'2032-02-29'},'2032-03-01').dueDate,'2032-02-29')
})

test('越界排期不把端点写成空值，最大允许日期内的排期仍可保存', () => {
  const task = {startDate:'2028-02-01',dueDate:'2030-02-01',startTime:'',dueTime:''}
  assert.equal(proposal({task,date:'9998-01-01'}),undefined)
  assert.equal(proposal({task,date:'1899-12-31'}),undefined)
  assert.equal(proposal({date:'9998-12-31',time:'23:45'}),undefined)
  assert.equal(proposal({date:'9998-12-31',time:'22:45'}).dueTime,'23:45')
})

import assert from 'node:assert/strict'
import test from 'node:test'
import { blockDay, blockDrop, blockFromWall, blockText } from '../frontend/pages/tasks/time-block.js'
import { renderCalendar } from '../frontend/pages/tasks/calendar-grid.js'
import { period } from '../frontend/pages/tasks/calendar-time.js'

const today = '2028-02-29'
const task = Object.freeze({id:8,title:'准备答辩',dueDate:today,dueTime:'23:30',estimateMinutes:45,status:'todo'})
const utc = iso => Date.parse(iso+'Z')/1000
const render = (mode,items,blocks) => renderCalendar({mode,items,blocks,days:period(mode,today),date:today,today,now:'12:00'})

test('按估时拖入执行区间，移动续段和调整结束时刻都保留截止时间',()=>{
  const first = blockDrop(task,{day:today,at:1425},'UTC')
  assert.deepEqual(first,{startAt:utc('2028-02-29T23:45'),endAt:utc('2028-03-01T00:30'),timezone:'UTC'})
  const t = Object.freeze({...task,timeBlock:Object.freeze(first)})
  const moved = blockDrop(t,{sourceDay:'2028-03-01',day:'2028-03-02',at:75},'UTC')
  assert.equal(moved.startAt,utc('2028-03-01T01:15'))
  assert.equal(moved.endAt-moved.startAt,45*60)
  const resized = blockDrop(t,{day:today,at:1440,resize:true},'UTC')
  assert.deepEqual(resized,{...first,endAt:utc('2028-03-01T00:00')})
  assert.throws(()=>blockDrop(t,{day:today,at:1425,resize:true},'UTC'),/晚于/)
  assert.throws(()=>blockDrop(t,{day:today,at:0},'Local'),/时区/)
  assert.equal(t.dueTime,'23:30')
})

test('跨年时按显示时区定位，设备缺失原时区数据时标明 UTC',()=>{
  const block = blockFromWall({startDate:'2028-01-01',startTime:'00:15',endDate:'2028-01-01',endTime:'01:00',timezone:'Asia/Shanghai'})
  assert.equal(blockDay(block,'UTC'),'2027-12-31')
  assert.equal(blockDay(block,'Asia/Shanghai'),'2028-01-01')
  assert.match(blockText(block,'UTC'),/2027-12-31 16:15 – 17:00 · UTC/)
  assert.match(blockText({...block,timezone:'Unknown/Unsupported'}),/· UTC/)
})

test('拒绝不存在的时间，回拨时间可指定第几次，拖动保留第二次的偏移',()=>{
  const zone = 'America/New_York'
  const wall = {startDate:'2028-11-05',startTime:'01:30',endDate:'2028-11-05',endTime:'01:45',timezone:zone}
  assert.throws(()=>blockFromWall({...wall,startDate:'2028-03-12',startTime:'02:30'}),/没有这个时间/)
  assert.throws(()=>blockFromWall({...wall,startOffset:3600}),/偏移/)
  assert.throws(()=>blockFromWall({...wall,startOffset:-18000}),/晚于/)
  const fold = blockFromWall({...wall,startOffset:-18000,endOffset:-18000})
  assert.equal(fold.startAt,utc('2028-11-05T06:30'))
  const moved = blockDrop({...task,timeBlock:fold},{day:wall.startDate,at:75},zone)
  assert.equal(moved.startAt,utc('2028-11-05T06:15'))
  const resized = blockDrop({...task,timeBlock:fold},{day:wall.startDate,at:110,resize:true},zone)
  assert.equal(resized.endAt,utc('2028-11-05T06:50'))
})

test('同一任务的截止占位与执行区间分开展示，不计自冲突，按执行区间独立合计',()=>{
  const planned = {...task,execution:true,blockStart:today+'T23:30:00Z',blockEnd:'2028-03-01T00:00:00Z'}
  const html = render('week',[task],[planned])
  assert.equal(html.match(/data-cal-key="8"/g).length,1)
  assert.equal(html.match(/data-cal-key="b8"/g).length,1)
  assert.match(html,/23:30 截止/)
  assert.match(html,/23:30–24:00/)
  assert.match(render('day',[task],[planned]),/计划执行 30 分钟/)
  assert.doesNotMatch(html,/时间冲突/)
  const cross = render('week',[],[{...planned,blockEnd:'2028-03-01T00:15:00Z'}])
  assert.equal(cross.match(/data-cal-key="b8"/g).length,2)
  assert.equal(cross.match(/data-cal-resize/g).length,1)
  const done = render('day',[],[{...planned,status:'done'}])
  assert.match(done,/已完成/)
  assert.doesNotMatch(done,/data-cal-(drag|plan|resize)/)
})

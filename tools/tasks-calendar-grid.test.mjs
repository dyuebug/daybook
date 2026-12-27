import assert from 'node:assert/strict'
import test from 'node:test'
import { calendarKey, renderCalendar, spans } from '../frontend/pages/tasks/calendar-grid.js'
import { period } from '../frontend/pages/tasks/calendar-time.js'

const today = '2028-02-29'
const block = (id,startTime,dueTime) => ({
  id,startTime,dueTime,startDate:today,dueDate:today,title:'安排 '+id,priority:1,listId:1,status:'todo',
})
const render = (mode,items,date = today) => renderCalendar({
  mode,days:period(mode,date),date,today,now:'12:00',items,lists:[{id:1,name:'我的 <清单>',color:'#559944'}],
})

test('自然日包含全天任务的两端，无日期、回收站、归档不出现在日历',()=>{
  const all = {...block(1,'',''),startDate:'2027-12-31',dueDate:'2028-01-01'}
  assert.deepEqual(spans(all,'2027-12-31'),{allDay:true})
  assert.deepEqual(spans(all,'2028-01-01'),{allDay:true})
  assert.equal(spans(all,'2028-01-02'),null)
  const items = [all,{id:2},{...all,id:3,archivedAt:123},{...all,id:4,deletedAt:234}]
  const html = render('agenda',items,'2027-12-30')
  assert.equal(html.match(/data-cal-key="1"/g).length,2)
  assert.doesNotMatch(html,/data-cal-key="[234]"/)
})

test('闰日跨月的时间块按钟面切分，午夜结束不再出现在次日',()=>{
  const task = {...block(1,'22:15','01:00'),dueDate:'2028-03-01'}
  assert.deepEqual(spans(task,today),{allDay:false,start:1335,end:1440})
  assert.deepEqual(spans(task,task.dueDate),{allDay:false,start:0,end:60})
  const week = render('week',[task])
  assert.equal(week.match(/data-cal-key="1"/g).length,2)
  assert.equal(week.match(/data-cal-resize/g).length,1)
  assert.equal(week.match(/data-cal-time=/g).length,7)
  assert.match(week,/22:15–24:00 · 跨天/)
  assert.match(week,/续 · 00:00–01:00/)
  task.dueTime = '00:00'
  assert.equal(spans(task,task.dueDate),null)
  assert.equal(render('week',[task]).match(/data-cal-key="1"/g).length,1)
})

test('单时刻使用估时或一小时占位，截断在当日，任务输入保持不变',()=>{
  const deadline = Object.freeze({dueDate:today,dueTime:'23:50'})
  assert.deepEqual(spans(deadline,today),{allDay:false,start:1430,end:1440})
  assert.deepEqual(spans({startDate:today,startTime:'08:00'},today),{allDay:false,start:480,end:540})
  assert.deepEqual(spans({...block(1,'15:30','15:30'),estimateMinutes:12},today),
    {allDay:false,start:930,end:942})
  assert.equal(spans(deadline,'2028-03-01'),null)
})

test('同日同时填写两端日期时，未指定的起止时刻分别覆盖到日初和日末',()=>{
  const morning = block(1,'','10:30'), afternoon = block(2,'15:00','')
  assert.deepEqual(spans(morning,today),{allDay:false,start:0,end:630})
  assert.deepEqual(spans(afternoon,today),{allDay:false,start:900,end:1440})
  assert.deepEqual(spans(block(3,'','00:00'),today),{allDay:false,start:0,end:60})
  const html = render('day',[morning,afternoon,block(4,'07:00','07:30'),block(5,'22:00','23:00')])
  assert.match(html,/00:00–10:30/)
  assert.match(html,/15:00–24:00/)
  assert.match(html,/已排 19 小时 30 分/)
  assert.match(html,/4 项时间冲突/)
})

test('冲突时间段分栏，重叠只计一次，独立任务回到全宽',()=>{
  const items = [block(1,'09:00','10:30'),block(2,'09:30','10:00'),block(3,'10:00','11:00'),
    block(4,'11:00','11:15'),{...block(5,'13:30','16:20'),status:'done'}]
  const html = render('day',items)
  assert.match(html,/已排 2 小时 15 分/)
  assert.match(html,/3 项时间冲突/)
  assert.equal(html.match(/width:50%/g).length,3)
  assert.match(html,/data-cal-key="4"[^>]*width:100%/)
  assert.match(html,/class="tc-now" style="top:50%"/)
  assert.match(html,/tc-done/)
  assert.doesNotMatch(render('day',items,'2028-03-01'),/tc-now/)
})

test('短任务因最小显示高度分列，不误报重叠',()=>{
  const html = render('day',[block(1,'12:01','12:02'),block(2,'12:02','12:04')])
  assert.doesNotMatch(html,/时间冲突/)
  assert.match(html,/已排 3 分钟/)
  assert.equal(html.match(/width:50%/g).length,2)
})

test('月历补齐六周，更多计数按可见项数变化，完成项让位给未完成项',()=>{
  const items = Array.from({length:6},(_,i)=>block(i+1,'09:00','10:00'))
  items[0].status = 'done'
  const html = render('month',items)
  assert.equal(html.match(/data-cal-day=/g).length,42)
  assert.equal(html.match(/data-cal-key=/g).length,3)
  assert.doesNotMatch(html,/data-cal-key="1"/)
  assert.match(html,/data-cal-day="2028-01-31"/)
  assert.match(html,/data-cal-day="2028-03-12"/)
  assert.match(html,/data-cal-more="2028-02-29"/)
  assert.match(html,/tc-count1">\+5</)
  assert.match(html,/tc-count3">\+3</)
  assert.equal(html.match(/aria-current="date"/g).length,1)
})

test('重复预览使用虚拟键、无拖拽写入入口，正文和清单名转义',()=>{
  const preview = {...block(0,'09:00','10:00'),preview:true,sourceId:9,ordinal:3,title:'" <img src=x>'}
  assert.equal(calendarKey(preview),'p9-3')
  for (const mode of ['day','week','agenda','month']) {
    const html = render(mode,[preview])
    assert.match(html,/data-cal-key="p9-3"/)
    assert.match(html,/重复预览/)
    assert.doesNotMatch(html,/data-cal-(drag|resize|plan)|<img|<清单>/)
  }
  assert.match(render('agenda',[preview]),/我的 &lt;清单&gt;/)
})

import assert from 'node:assert/strict'
import test from 'node:test'
import { routeFor, indexItems } from '../frontend/pages/calendar/range.js'
import { canDrag, proposal, taskProposal } from '../frontend/pages/calendar/gesture-time.js'

const day = '2028-02-29'
const next = '2028-03-01'
const task = Object.freeze({id:17,dueDate:'2028-03-06',dueTime:'14:30',estimateMinutes:45})
const item = Object.freeze({source:'task',occurrenceId:'block',key:'task:17:block',timeKind:'planned',status:'pending',
  capabilities:{edit:true,move:true,resize:true},timezone:'UTC',allDay:false,
  start:day+'T23:45:00+08:00',end:next+'T00:30:00+08:00'})

test('只允许拖动可写的真实任务执行块',()=>{
  for (const edge of [undefined,'end']) {
    assert.equal(canDrag(item,'Asia/Shanghai',edge),true)
    for (const changes of [{status:'done'},{source:'finance'},{occurrenceId:'preview:2'},{timeKind:'target'},
      {occurrenceId:'deadline'},{allDay:true},{capabilities:{edit:true}},{capabilities:{move:true,resize:true}}]) {
      assert.equal(canDrag({...item,...changes},'UTC',edge),false)
    }
  }
  assert.equal(canDrag(item,'Local'),false)
})

test('拖入按估时和吸附计算跨月执行，截止独立；未指定时区只预览',()=>{
  const at={day,minute:1439}
  const {preview,options}=taskProposal(task,at,'Asia/Shanghai',60)
  assert.deepEqual(preview,{start:day+'T23:45',end:next+'T00:30'})
  assert.equal(options.timeBlock.startAt,Date.parse(item.start)/1000)
  assert.equal(options.timeBlock.endAt,Date.parse(item.end)/1000)
  assert.equal(options.task,task)
  assert.equal(taskProposal(task,at,'Local',60).options.timeBlock,undefined)
  assert.equal(taskProposal({},at,'UTC',30).preview.end,next+'T00:15')
  assert.equal(taskProposal({estimateMinutes:2880},at,'UTC',30).preview.end,next+'T23:45')
  assert.throws(()=>taskProposal(task,{day:'2028-03-12',minute:135},'America/New_York',60),/跳过/)
})

test('跨日续段只对应一条记录，移动和缩放保留原计划时区',()=>{
  const {byDay,itemsByKey}=indexItems([day,next],[item,item])
  assert.deepEqual([itemsByKey.size,byDay.get(day).length,byDay.get(next).length],[1,1,1])
  const from={day:next,minute:10}
  const moved=proposal({item,from},{day:next,minute:40},'Asia/Shanghai')
  assert.deepEqual(moved.preview,{start:next+'T00:15',end:next+'T01:00'})
  assert.equal(moved.options.change.startTime,'16:15')
  assert.equal(moved.options.change.timezone,'UTC')
  const resized=proposal({item,from,edge:'end'},{day:next,minute:60},'Asia/Shanghai')
  assert.deepEqual(resized.preview,{start:day+'T23:45',end:next+'T01:00'})
})

test('任务定位仅接受有效日期与正整数安全 ID',()=>{
  const link='calendar/day/'+day+'/task/'
  assert.deepEqual(routeFor(link+'17',{},next),{mode:'day',day,taskId:17})
  for (const v of ['-1','0','01','9007199254740992','1/other','<a>'])
    assert.equal(routeFor(link+v,{},next).taskId,undefined)
  assert.equal(routeFor('calendar/day/2027-02-29/task/17',{},next).taskId,undefined)
})

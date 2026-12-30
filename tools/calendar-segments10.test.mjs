import assert from 'node:assert/strict'
import test from 'node:test'
import { blockCommand, blockDrop, changedBlock, selectBlock, taskBlocks } from '../frontend/pages/tasks/time-block.js'
import { calendarKey, renderCalendar } from '../frontend/pages/tasks/calendar-grid.js'
import { editableTasks, indexItems, locateTaskBlock, routeFor } from '../frontend/pages/calendar/range.js'
import { proposal } from '../frontend/pages/calendar/gesture-time.js'

const day='2028-02-29', next='2028-03-01'
const at=(date,time)=>Date.parse(date+'T'+time+'Z')/1000
const first={startAt:at(day,'23:00'),endAt:at(day,'23:45'),timezone:'UTC'}
const second={startAt:at(day,'23:30'),endAt:at(next,'00:30'),timezone:'UTC'}
const task={id:21,version:8,title:'分段执行',dueDate:next,blockId:7,timeBlock:first,
  timeBlocks:[{blockId:7,...first},{blockId:17,...second}]}

test('分段命令只带目标 ID，新增及旧请求无额外字段，单删后不跳往另一段',()=>{
  const chosen=selectBlock(task,17)
  assert.equal(chosen.timeBlock.startAt,second.startAt)
  assert.equal(selectBlock(task,27),undefined)
  assert.equal(selectBlock(task,7).blockId,7)
  assert.equal(task.timeBlock,first)
  assert.equal(taskBlocks({timeBlock:first}).length,1)
  const wall={startDate:day,startTime:'23:30',endDate:next,endTime:'00:30',timezone:'UTC'}
  const update=blockCommand(chosen,false,'set',wall)
  assert.deepEqual(update,{action:'set',blockId:17,timeBlock:second})
  assert.equal(changedBlock(task,update).blockId,17)
  const create=blockCommand(task,true,'set',wall)
  assert.deepEqual(create,{action:'add',timeBlock:second})
  assert.equal(changedBlock(task,create).blockId,17)
  assert.deepEqual(blockCommand({},false,'set',wall),{action:'set',timeBlock:second})
  const remove=blockCommand(chosen,false,'clear')
  assert.deepEqual(remove,{action:'clear',blockId:17})
  assert.equal(changedBlock(task,remove),null)
  assert.equal(blockDrop(chosen,{day:next,at:60,resize:true},'UTC').startAt,second.startAt)
})

test('待办日历同任务重叠执行段有独立键与手柄，续段保持同键，按并集合计',()=>{
  const blocks=task.timeBlocks.map(b=>({...task,execution:true,primaryBlock:b.blockId===7,blockId:b.blockId,
    timeBlock:b,blockStart:new Date(b.startAt*1000).toISOString(),blockEnd:new Date(b.endAt*1000).toISOString()}))
  assert.deepEqual(blocks.map(calendarKey),['b21','b21-17'])
  const render=(mode,days)=>renderCalendar({mode,days,date:day,today:day,items:[],blocks})
  const week=render('week',[day,next])
  assert.equal(week.match(/data-cal-key="b21-17"/g).length,2)
  assert.equal(week.match(/data-cal-resize/g).length,2)
  assert.match(week,/续 · 00:00–00:30/)
  assert.match(week,/width:50%/)
  assert.match(render('day',[day]),/计划执行 1 小时/)
})

const item={source:'task',sourceId:'21',timeKind:'planned',version:8,occurrenceId:'block',
  status:'pending',timezone:'UTC',capabilities:{edit:true,move:true,resize:true}}
const rows=task.timeBlocks.map(b=>({...item,blockId:b.blockId,key:'task:21:block'+(b.blockId===7?'':':17'),
  start:new Date(b.startAt*1000).toISOString(),end:new Date(b.endAt*1000).toISOString()}))

test('全局跨日分段定位、拖动与调整时长始终保留目标块，过期分段不误选首段',()=>{
  const link='calendar/day/'+day+'/task/21/block/'
  assert.deepEqual(routeFor(link+'17',{},next),{mode:'day',day,taskId:21,blockId:17})
  for (const id of ['0','01','-1','9007199254740992','17/extra'])
    assert.equal(routeFor(link+id,{},next).taskId,undefined)
  const {itemsByKey,byDay}=indexItems([day,next],rows)
  assert.equal(itemsByKey.size,2)
  assert.equal(byDay.get(day).length,2)
  assert.equal(byDay.get(next).length,1)
  assert.equal(locateTaskBlock(rows,21,27),undefined)
  assert.equal(locateTaskBlock(rows,22,17),undefined)
  const selected=locateTaskBlock(itemsByKey.values(),21,17)
  assert.equal(selected,rows[1])
  for (const edge of [undefined,'end']) {
    const change=proposal({item:selected,from:{day:next,minute:10},edge},{day:next,minute:60},'UTC')
    assert.equal(change.options.item.blockId,17)
    assert.equal(change.preview.end,edge?next+'T01:00':next+'T01:15')
  }
})

test('多选仅收集有编辑权限的真实未完成任务，排除重复预览并按原件去重',()=>{
  const other={...item,sourceId:'22',timeKind:'deadline'}
  const ignored=[{timeKind:'preview'},{status:'done'},{source:'event'},{capabilities:{}},{version:0}].map(
    (values,i)=>({...item,sourceId:String(100+i),...values}))
  assert.deepEqual(editableTasks([...rows,{...item,timeKind:'deadline'},other,...ignored]),[rows[0],other])
  assert.deepEqual(editableTasks(),[])
})

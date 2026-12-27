import test from 'node:test'
import assert from 'node:assert/strict'
import { quadrant, suggest, movePatch } from '../frontend/pages/tasks/matrix.js'
import { creationFailure } from '../frontend/pages/tasks/matrix-dialog.js'

const rules = {important:[2,3],urgentDays:1,includeDone:false,includeUndated:true,listId:0,tagId:0}
const today = '2036-02-29'
const classify = (task,r=rules) => quadrant(task,r,today)

test('新建任务重放遇到校验失败允许修正输入，结果不明或已冲突时保护原请求',()=>{
  for (const retrying of [false,true]) {
    assert.equal(creationFailure(400,retrying),'edit')
    for (const status of [undefined,408,500,503]) assert.equal(creationFailure(status,retrying),'retry')
  }
  for (const status of [404,409]) assert.equal(creationFailure(status,true),'verify')
})

test('四象限按中高优先级和截止日独占分类，未设截止仍可有开始日',()=>{
  const tasks = [0,1,2,3].map(priority=>({priority,status:'todo'}))
  const group = extra=>tasks.map(t=>classify({...t,...extra}))
  assert.deepEqual(group({dueDate:today,dueTime:'23:59'}),['3','3','1','1'])
  assert.deepEqual(group({dueDate:'2036-02-28'}),['3','3','1','1'])
  assert.deepEqual(group({dueDate:'2036-03-01'}),['4','4','2','2'])
  assert.deepEqual(group({startDate:'2036-02-28'}),['4','4','2','2'])
  assert.deepEqual(group({}),['4','4','2','2'])
  assert.deepEqual(group({archivedAt:1}),[null,null,null,null])
  assert.deepEqual(group({deletedAt:1}),[null,null,null,null])
  assert.deepEqual(group({status:'done'}),[null,null,null,null])
})

test('自定义紧急范围按个人时区自然日，清单标签和完成条件同时生效',()=>{
  const r = {...rules,important:[0,1],urgentDays:3,listId:3,tagId:4,includeDone:true,includeUndated:false}
  const task = {status:'done',listId:3,tagIds:[1,4],priority:0}
  const group = extra=>classify({...task,...extra},r)
  assert.equal(group({}),null)
  assert.equal(group({startDate:today}),'2')
  assert.equal(group({dueDate:'2036-02-28'}),'2')
  assert.equal(group({dueDate:'2036-03-02'}),'1')
  assert.equal(group({dueDate:'2036-03-03'}),'2')
  assert.equal(group({dueDate:today,listId:1}),null)
  assert.equal(group({dueDate:today,tagIds:[1]}),null)
})

test('移动建议保留满足条件的属性，修改仅影响当前重复实例，保留时刻',()=>{
  const task = {priority:3,status:'doing',dueDate:'2036-04-19',dueTime:'08:35',repeating:true,remind:true}
  const proposal = suggest(task,'1',rules,today)
  assert.deepEqual(proposal,{priority:3,dueDate:today})
  assert.deepEqual(movePatch(task,{...proposal,dueTime:task.dueTime}),{dueDate:today,repeatScope:'one'})
  assert.deepEqual(movePatch(task,{dueTime:''}),{dueTime:'',remind:false,repeatScope:'one'})
  assert.equal(movePatch(task,{priority:task.priority}),null)
  assert.equal(task.dueDate,'2036-04-19')
})

test('各目标象限的建议都能按同一规则回算，兼容自定义重要等级与无日期限制',()=>{
  const r = {...rules,important:[0,3],includeUndated:false,urgentDays:2}
  for (const priority of [0,1,2,3]) {
    for (const dueDate of ['',today,'2036-03-01','2036-03-02']) {
      const t = {priority,dueDate,status:'todo',overdue:true}
      for (const target of ['1','2','3','4']) {
        assert.equal(classify({...t,...suggest(t,target,r,today)},r),target)
      }
    }
  }
  assert.equal(suggest({},'1',{...rules,important:[]},today),null)
  assert.equal(suggest({},'4',{...rules,important:[0,1,2,3]},today),null)
  assert.equal(suggest({startDate:'2036-03-01'},'1',r,today).dueDate,'2036-03-01')
})

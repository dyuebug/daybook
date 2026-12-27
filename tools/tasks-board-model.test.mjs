import assert from 'node:assert/strict'
import test from 'node:test'
import { columnsFor, reordered, columnPatch } from '../frontend/pages/tasks/board-model.js'

const model = {today:'2032-02-29',sections:[{listId:2,id:10,name:'设计'},{listId:3,id:11,name:'研发'}]}
const rules = {important:[2,3],urgentDays:1,includeUndated:true,includeDone:false}
const layout = {rules,orders:{status:[3,2,1],matrix:[1,3,2]}}
const tasks = [1,2,3,4].map(id=>Object.freeze({id,version:id+1,sortOrder:0,status:'todo',priority:1,
  listId:id===4 ? 3 : 2,sectionId:id===1 ? 10 : 0}))
const ids = cols=>cols.map(c=>c.tasks.map(t=>t.id))

test('各列引用原任务，排序按模式独立，分组不混入其他清单',()=>{
  const cols = mode=>columnsFor(mode,tasks,layout,model,2)
  assert.deepEqual(ids(cols('status')),[[3,2,1,4],[],[]])
  assert.equal(cols('status')[0].tasks[0],tasks[2])
  assert.deepEqual(ids(cols('priority')),[[],[],[1,2,3,4],[]])
  assert.deepEqual(ids(cols('section')),[[2,3],[1]])
  assert.deepEqual(ids(cols('matrix')),[[],[],[],[1,3,2,4]])
  assert.deepEqual(columnPatch('section','0'),{sectionId:0})
  assert.deepEqual(columnPatch('priority','0'),{priority:0})
  assert.deepEqual(columnPatch('status','doing'),{status:'doing'})
})

test('插入前后位置与版本一致，不提交未变化或失效的排序',()=>{
  const before = reordered(tasks,4,1,false)
  assert.deepEqual(before.map(t=>t.id),[4,1,2,3])
  assert.deepEqual(before[0],{id:4,version:5})
  assert.deepEqual(reordered(tasks,2,4,true).map(t=>t.id),[1,3,4,2])
  assert.equal(reordered(tasks,2,3,false),undefined)
  assert.equal(reordered(tasks,3,2,true),undefined)
  assert.equal(reordered(tasks,4,99,true),undefined)
  assert.deepEqual(tasks.map(t=>t.id),[1,2,3,4])
})

import assert from 'node:assert/strict'
import test from 'node:test'
import { boardCard } from '../frontend/pages/tasks/board-grid.js'

const model = {
  today:'2032-02-29',
  tags:new Map([[1,'<工作>'],[2,'生活'],[3,'安排']]),
  tagColors:new Map([[1,'#6394ae'],[2,'red" onclick="void(0)']]),
}
const item = {
  id:12,title:'<项目> & "校对"',priority:2,dueDate:'2032-02-29',dueTime:'12:20',
  body:'整理图片与说明文字'.repeat(40),status:'doing',childDone:1,childCount:3,
  tagIds:[1,2,3],estimateMinutes:35,alertCount:2,repeating:true,
}

test('看板使用统一摘要，标题、标签与高亮内容安全显示',()=>{
  const html = boardCard(Object.freeze(item),{...model,matchText:'项目'})
  assert.match(html,/&lt;<mark>项目<\/mark>&gt; &amp; &quot;校对&quot;/)
  assert.match(html,/#&lt;工作&gt;/)
  assert.match(html,/#生活/)
  assert.match(html,/\+1</)
  assert.doesNotMatch(html,/onclick|<项目>|<工作>/)
  assert.ok(!html.includes(item.body))
  for (const text of ['中优先级','今天 12:20','1/3','35 分','有提醒','重复任务']) assert.ok(html.includes(text),text)
})
test('已完成任务弱化截止状态，单端开始日期与无日期分开处理',()=>{
  const done = boardCard({...item,status:'done',overdue:true},model)
  assert.match(done,/aria-checked="true"/)
  assert.doesNotMatch(done,/逾期/)
  assert.match(boardCard({...item,overdue:true},model),/逾期 今天 12:20/)
  const start = {title:'出发',startDate:'2032-03-01',startTime:'11:00',priority:0}
  assert.match(boardCard(start,model),/开始 明天 11:00/)
  const plain = boardCard({title:'标题',priority:0},model)
  assert.doesNotMatch(plain,/undefined|有提醒|重复任务|开始 |今天|截止/)
  assert.match(plain,/无优先级/)
})
test('卡片提供查看、完成、菜单以及触摸移动手柄',()=>{
  const html = boardCard(item,model)
  for (const action of ['open','check','menu']) assert.ok(html.includes('data-tb-act="'+action+'"'))
  assert.match(html,/class="tb-handle"/)
  assert.match(html,/role="checkbox"/)
})

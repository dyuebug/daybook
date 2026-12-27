import assert from 'node:assert/strict'
import test from 'node:test'
import { predicate, views, groupsFor, ordering, highlight, countsFor } from '../frontend/pages/tasks/query.js'
import { createStore } from '../frontend/pages/tasks/store.js'

const base = {id:1,title:'一',body:'',status:'todo',priority:0,startDate:'',dueDate:'',listId:1,tagIds:[],sectionId:0}
const model = () => {
  const m = {today:'2028-02-29',lists:[],sections:[],tagList:[],filters:[],zone:'Asia/Shanghai',
    tags:new Map([[5,'专注']]),names:new Map([[1,'我的收集箱']]),criteria:{}}
  m.views = views(m)
  return m
}
const match = (m,key) => m.views.find(v => v[0] === key)[3]

test('闰日和跨月：开始和截止均包含，七天只在首个相交日出现一次', () => {
  const m = model()
  const long = {...base,startDate:'2028-02-25',dueDate:'2028-03-20'}
  const first = {...base,id:2,startDate:m.today}
  const last = {...base,id:3,dueDate:'2028-03-06'}
  const beyond = {...base,id:4,dueDate:'2028-03-07'}
  const late = {...base,id:5,dueDate:'2028-02-28',overdue:true}
  const tasks = [long,first,last,beyond,late,base]
  assert.deepEqual(tasks.filter(match(m,'tomorrow')),[long])
  const week = tasks.filter(match(m,'week'))
  assert.deepEqual(week,[long,first,last])
  m.view = 'week'
  assert.deepEqual(groupsFor(m,week).map(g => [g.key,g.items.length]),[[m.today,2],[last.dueDate,1]])
  m.view = 'today'
  assert.deepEqual(groupsFor(m,tasks.filter(match(m,'today'))).map(g => g.items),[[late],[long,first]])
  assert.deepEqual(tasks.filter(match(m,'undated')),[base])
})

test('无日期、未指定时刻与缺少历史时间始终排末，显式完成日优先', () => {
  const m = model()
  const a = {...base,id:2,dueDate:m.today,dueTime:'10:30',createdAt:1}
  const b = {...a,id:3,dueTime:'',createdAt:2}
  for (const direction of ['asc','desc']) {
    assert.deepEqual([base,b,a].sort(ordering({sort:'due',direction})),[a,b,base])
    assert.equal([base,b,a].sort(ordering({sort:'created',direction})).at(-1),base)
  }
  m.view = 'done'
  const completed = {...a,completedAt:10,completedDate:'1970-01-02'}
  const ordered = [base,completed].sort(ordering(m))
  assert.deepEqual(groupsFor(m,ordered).map(g => g.name),['1970-01-02','完成时间未知'])
})

test('组合筛选按 AND 计算，包含起止边界，失效标签不扩大范围', () => {
  const m = model()
  const item = {...base,startDate:m.today,dueDate:'2028-03-01',childCount:2,tagIds:[5,6],body:'工作 ABC'}
  const c = {listId:'1',tagId:'5',priority:'0',dated:'1',children:'1',status:'todo',overdue:'0',
    startFrom:m.today,startTo:m.today,dueFrom:'2028-03-01',dueTo:'2028-03-01'}
  for (const q of ['一','abc','专注','收集箱']) assert.ok(predicate({...c,q},m)(item))
  for (const patch of [{tagId:'7'},{listId:'2'},{priority:'1'},{overdue:'1'},{children:'0'},{dated:'0'},{startTo:'2028-02-28'},{dueFrom:'2028-03-02'}]) {
    assert.equal(predicate({...c,...patch},m)(item),false)
  }
  assert.equal(predicate({includeDone:'0'},m)({...item,status:'done'}),false)
  assert.equal(highlight('<a>AbC&ABC','abc'),'&lt;a&gt;<mark>AbC</mark>&amp;<mark>ABC</mark>')
  assert.match(highlight('甲'.repeat(250)+'细节','细节',true),/<mark>细节<\/mark>/)
})

test('搜索与高亮共用原文偏移，摘要不会切开扩展字符', () => {
  const m = model()
  const item = {...base,title:'İstanbul标记'}
  assert.ok(predicate({q:'İSTANBUL'},m)(item))
  assert.equal(highlight(item.title,'标记'),'İstanbul<mark>标记</mark>')
  assert.equal(highlight(item.title,'İ'),'<mark>İ</mark>stanbul标记')
  assert.equal(highlight('Kelvin','k'),'<mark>K</mark>elvin')
  const pair = '𠮷'
  const head = '甲'.repeat(99)
  for (const term of ['', '没有']) {
    assert.equal(highlight(head+pair+'乙',term,true),head+pair)
  }
  const tail = '甲'.repeat(25)
  assert.equal(highlight('乙'+pair+tail+'标记','标记',true),'…'+pair+tail+'<mark>标记</mark>')
})

test('标题、描述、清单和标签搜索与 SQLite 使用相同的单码点小写', () => {
  const m = model()
  m.names.set(2,'École')
  m.tags.set(6,'İstanbul')
  const tasks = [{title:'École'}, {title:'描述',body:'İstanbul ΟΣ'}, {title:'清单',listId:2}, {title:'标签',tagIds:[6]}]
  for (const [q,want] of Object.entries({'école':['École','清单'],ecole:[],istanbul:['描述','标签'],'οσ':['描述']})) {
    assert.deepEqual(tasks.filter(predicate({q},m)).map(t => t.title),want)
  }
  assert.equal(highlight('ΟΣ','οσ'),'<mark>ΟΣ</mark>')
})

test('标题按码点及连续 ASCII 数字排序，平局按 ID，升降序与 SQLite 分页一致', () => {
  const titles = ['任务10','任务02','任务2','任务9007199254740993','任务9007199254740992','𠮷','Ａ','École','école','İstanbul','istanbul']
  const want = ['İstanbul','istanbul','École','école','任务02','任务2','任务10','任务9007199254740992','任务9007199254740993','Ａ','𠮷']
  for (const direction of ['asc','desc']) {
    const tasks = titles.map((title,id) => ({title,id}))
    assert.deepEqual(tasks.sort(ordering({sort:'title',direction})).map(t => t.title),want)
    want.reverse()
  }
})

test('父子单独计数，已完成任务退出高优先级视图，保存的筛选器按原条件统计', () => {
  const m = model()
  m.filters = [{id:1,name:'全部',criteria:{}}]
  m.views = views(m)
  const parent = {...base,priority:3,tagIds:[5]}
  const child = {...parent,id:2,parentId:1}
  const done = {...parent,id:3,status:'done'}
  const counts = countsFor([parent,child,done],m)
  for (const key of ['high','undated','all','inbox','tag:5']) assert.equal(counts.get(key),2)
  assert.equal(counts.get('done'),1)
  assert.equal(counts.get('filter:1'),3)
})

test('仅日期任务跨自然日后逾期，定时任务在到期分钟结束后逾期', t => {
  const controller = new AbortController()
  t.after(() => controller.abort())
  const store = createStore(()=>{},controller.signal)
  store.model.today = '2028-02-29'
  const task = {...base,dueDate:store.model.today}
  assert.equal(store.tick(task).overdue,false)
  store.model.today = '2028-03-01'
  assert.equal(store.tick(task).overdue,true)
  t.mock.method(Date,'now',()=>159000)
  const timed = {...task,dueTime:'08:00',dueUnix:100}
  assert.equal(store.tick(timed).dueNow,true)
  Date.now.mock.mockImplementation(()=>160000)
  assert.equal(store.tick(timed).overdue,true)
  assert.equal(store.tick({...timed,status:'done'}).overdue,false)
  assert.equal(store.tick({...timed,dueUnix:null}).overdue,false)
})

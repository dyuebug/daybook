import { test } from 'node:test'
import assert from 'node:assert/strict'
import { s } from '../frontend/shared/state.js'
import { defaultList, saveList, listMemory } from '../frontend/shared/preferences.js'
import { fields } from '../frontend/pages/palette/capture-fields.js'

const instance = 'test-local'
const enabled = value => ({value,enabled:true})
const choices = {
  accounts:[{id:2,name:'现金'}], categories:[{id:3,name:'午餐',direction:'expense'}], today:'2026-01-01', clock:'15:00',
}
const render = async (kind,text,items,scope,read,local=true) => {
  s.local = local
  return (await fields(kind,text,instance,async path => {
    if (path.startsWith('preferences?')) {
      assert.equal(path,'preferences?scope='+scope)
      return read ? read() : {instance,items}
    }
    if (path==='info') return {today:'2026-01-01',habitToday:'2026-01-01'}
    if (path==='tasks?limit=1') return {today:'2026-01-01',lists:[{id:1,name:'收集箱'}]}
    if (path==='calendar/preferences') return {timezone:'Local',workStart:'09:00',workEnd:'18:00',defaultMinutes:30}
    if (path==='calendar/calendars') return {calendars:[{id:'a',name:'工作'}]}
    if (path==='finance/choices') return choices
    assert.fail('unexpected request '+path)
  })).html
}
test('默认清单沿用设置中心和数据实例，禁用不丢失 ID，删除不影响其他实例', () => {
  const values = new Map()
  globalThis.localStorage = {
    getItem:key=>values.get(key) ?? null, setItem:(key,v)=>values.set(key,v), removeItem:key=>values.delete(key),
  }
  const lists = [{id:1},{id:2}]
  saveList(instance,2)
  saveList('second',2)
  assert.equal(values.get('daybook.defaultList.'+instance),'2')
  assert.equal(defaultList(instance,lists),2)
  saveList(instance,2,false)
  assert.deepEqual(listMemory(instance),{value:'2',enabled:false})
  assert.equal(defaultList(instance,lists),1)
  saveList(instance,2,true)
  assert.equal(defaultList(instance,[{id:2,archivedAt:100}]),1)
  saveList(instance,null)
  assert.equal(listMemory(instance),null)
  assert.equal(defaultList('second',lists),2)
  delete globalThis.localStorage
})
test('容量只在本机未指定值时预填，明确指令优先，偏好失效降级，实例变化拦截', async () => {
  const items = {drink:enabled('330')}
  assert.match(await render('water','',items,'water'),/name="amount" type="number" value="330"/)
  let reads = 0
  const read = () => { reads++; return {instance,items} }
  assert.match(await render('water','450',items,'water',read),/value="450"/)
  assert.match(await render('water','无效',items,'water',read),/value=""/)
  assert.match(await render('water','',items,'water',read,false),/value=""/)
  assert.equal(reads,0)
  assert.match(await render('water','',items,'water',()=>{ throw Error('offline') }),/value=""/)
  assert.match(await render('water','',{drink:{value:'330',enabled:false}},'water'),/value=""/)
  await assert.rejects(render('water','',items,'water',()=>({instance:'other',items})),/目录已切换/)
})
test('账户必须仍出现在可用选项中，不预填财务分类', async () => {
  const html = await render('expense','25 午餐',{account:enabled('2')},'ledger')
  assert.match(html,/value="2" selected>现金/)
  assert.doesNotMatch(html,/value="3" selected/)
  assert.doesNotMatch(await render('expense','25 午餐',{account:enabled('10')},'ledger'),/value="2" selected/)
})
test('工作时间与会议时长仅填定时字段，禁止无提示跨日或截断', async () => {
  const html = await render('event','周会',{meeting:enabled('45'),work:enabled('08:30-17:00')},'event')
  assert.match(html,/name="allDay" checked/)
  assert.match(html,/name="startTime" type="time" value="08:30"/)
  assert.match(html,/name="endTime" type="time" value="09:15"/)
  assert.match(await render('event','周会',{meeting:enabled('1440')},'event'),/超出工作时间/)
  assert.match(await render('event','周会',{work:enabled('10:00-15:00')},'event'),/value="10:30"/)
  assert.match(await render('event','周会',{},'event'),/name="startTime" type="time" value=""/)
})
test('项目简称仅展开显式前缀，保留未匹配标题，动态内容转义', async () => {
  const items = {'project:XY':enabled('项目<甲>')}
  assert.match(await render('task','#XY 规划',items,'task'),/value="\[项目&lt;甲&gt;\] 规划"/)
  assert.match(await render('task','#Y 规划',items,'task'),/value="#Y 规划"/)
  assert.match(await render('task','#XY '+'a'.repeat(116),items,'task'),/value="#XY a{116}"/)
})

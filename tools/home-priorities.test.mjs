import test from 'node:test'
import assert from 'node:assert/strict'
import {
  loadFocus, renderFocus, loadPriorities, renderPriorities, savePriority,
} from '../frontend/pages/home/priorities.js'

const scope = {instance:'A', day:'2028-02-29'}
const reply = (data, status = 200) => new Response(JSON.stringify(data), {status})
const idle = {instance:'A', version:0, settings:{work:35}, active:null, now:1000}
function saved(t, raw) {
  const before = globalThis.localStorage
  t.after(() => { if (before) globalThis.localStorage = before; else delete globalThis.localStorage })
  globalThis.localStorage = {getItem:key => key === 'daybook.home.priorities.v1.A.2028-02-29' ? raw : null}
}

test('首页重点按实例、日期隔离，去重并优先复用可见投影，隐藏已归档标题', async t => {
  saved(t, '[1,2,2,"3",0,null,3,-1,4]')
  const paths = []
  t.mock.method(globalThis, 'fetch', async path => {
    paths.push(path)
    if (path.includes('/2?')) return reply({id:2, version:7, status:'done', title:'已完成', dueDate:'2028-03-01'})
    if (path.includes('/3?')) return reply({error:'归档旧标题'}, 404)
    return reply({error:'读取失败'}, 503)
  })
  const rows = [{id:1,kind:'task',date:scope.day,taskVersion:4,title:'<img src=x onerror="attack">'}]
  const snapshot = await loadPriorities({...scope, rows})
  assert.deepEqual(paths, ['/api/tasks/2?instance=A','/api/tasks/3?instance=A','/api/tasks/4?instance=A'])
  assert.deepEqual(snapshot.selected.map(t => t.id), [1,2,3,4])
  assert.equal(snapshot.selected[0].version,4)
  const html = renderPriorities(snapshot)
  assert.doesNotMatch(html, /<img|归档旧标题/)
  assert.match(html, /&lt;img/)
  assert.match(html, /2028-03-01/)
  assert.match(html, /任务已归档或删除/)
  assert.match(html, /data-home-refresh="priorities"/)
  assert.equal((html.match(/data-priority="complete"/g) || []).length,1)
  assert.equal((await loadPriorities({...scope, day:'2028-03-01'})).selected.length,0)
  assert.equal((await loadPriorities({...scope, instance:'B'})).selected.length,0)
  assert.equal(paths.length,3)
})

test('损坏的布局引用不执行任务查询，错误实例和取消不回填卡片', async t => {
  saved(t, '{bad')
  assert.deepEqual((await loadPriorities(scope)).selected,[])
  globalThis.localStorage.getItem = () => '[2]'
  t.mock.method(globalThis, 'fetch', async () => reply({error:'实例已切换'},409))
  await assert.rejects(loadPriorities(scope),{status:409})
  const ctl = new AbortController()
  ctl.abort()
  await assert.rejects(loadPriorities({...scope, signal:ctl.signal}), {name:'AbortError'})
})

test('手动刷新重点忽略过期的当日投影，只重读已选原件', async t => {
  saved(t,'[1]')
  const rows = [1,2].map(id => ({kind:'task',id,date:scope.day,taskVersion:1,title:'旧标题'}))
  const fetch = t.mock.method(globalThis, 'fetch', async path => {
    assert.equal(path, '/api/tasks/1?instance=A')
    return reply({id:1,version:2,title:'另一个标签保存的标题',status:'todo'})
  })
  const fresh = await loadPriorities({...scope, rows, manual:true})
  assert.equal(fetch.mock.calls.length,1)
  assert.equal(fresh.selected[0].version,2)
  assert.match(renderPriorities(fresh),/另一个标签保存的标题/)
})

test('只读专注严格使用 peek，识别空闲、到期和暂停，不结算，不泄漏备注', async t => {
  let data = idle
  t.mock.method(globalThis, 'fetch', async (path, opts) => {
    assert.equal(path, '/api/tasks/focus?peek=1&instance=A')
    assert.equal(opts.method,'GET')
    return reply(data)
  })
  assert.match(renderFocus(await loadFocus(scope)), /35 分钟/)
  data = {...idle, active:{id:1,mode:'pomodoro',state:'running',title:'<标题>',planned:60,
    resumedAt:940,targetAt:1000,elapsed:0,note:'不应显示'}}
  const html = renderFocus(await loadFocus(scope))
  assert.match(html, /等待结算/)
  assert.match(html, /&lt;标题&gt;/)
  assert.doesNotMatch(html, /<标题>|不应显示|data-priority="start"/)
  data.active = {...data.active, state:'paused', targetAt:0, elapsed:30}
  assert.match(renderFocus(await loadFocus(scope)), /00:30.*已暂停/)
  data = {...idle, instance:'B'}
  await assert.rejects(loadFocus(scope), {status:409})
  data = {...idle, active:undefined}
  await assert.rejects(loadFocus(scope), /专注状态不完整/)
})

test('重点完成、改期和开始专注丢回执后原样同号重试，拒绝不符回执', async t => {
  const requests = []
  let response
  t.mock.method(globalThis, 'fetch', async (path, opts) => {
    requests.push([path,JSON.parse(opts.body)])
    if (!response) throw new TypeError('network')
    return reply(response)
  })
  const payload = {instance:'A',version:4,status:'done'}
  await assert.rejects(savePriority('tasks/1',payload), {code:'WRITE_UNKNOWN'})
  response = {id:1,version:5,status:'todo'}
  await assert.rejects(savePriority('tasks/1',payload), {code:'WRITE_UNKNOWN'})
  response.status = 'done'
  await savePriority('tasks/1',payload)
  assert.deepEqual(requests[0],requests[1])
  assert.deepEqual(requests[1],requests[2])
  assert.match(requests[0][1].requestId,/^[a-f0-9]{32}$/)
  const date = {instance:'A',version:5,dueDate:'2028-03-01'}
  response = {id:1,version:6,dueDate:'2028-03-02'}
  await assert.rejects(savePriority('tasks/1',date), {code:'WRITE_UNKNOWN'})
  response.dueDate = date.dueDate
  await savePriority('tasks/1',date)
  assert.deepEqual(requests[3],requests[4])
  assert.notEqual(requests[3][1].requestId,requests[0][1].requestId)
  const start = {instance:'A',version:0,action:'start',mode:'pomodoro',taskId:1}
  response = {...idle, version:1,active:{mode:'pomodoro',taskId:2}}
  await assert.rejects(savePriority('tasks/focus',start), {code:'WRITE_UNKNOWN'})
  response.active.taskId = 1
  await savePriority('tasks/focus',start)
  assert.deepEqual(requests[5],requests[6])
})

test('版本冲突不自动覆盖或重试', async t => {
  const fetch = t.mock.method(globalThis,'fetch', async () => reply({error:'其他窗口已修改'},409))
  await assert.rejects(savePriority('tasks/3',{instance:'A',version:2,status:'done'}), {status:409})
  assert.equal(fetch.mock.calls.length,1)
})

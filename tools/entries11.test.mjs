import test from 'node:test'
import assert from 'node:assert/strict'
import { commands, creates, selection } from '../frontend/pages/palette/model.js'
import { groups, entry } from '../frontend/app/nav-layout.js'
import { checkLinkResult, homeLinks, searchLinks } from '../frontend/pages/links/entries.js'

const instance = 'scope-1'
const item = {ref:{kind:'project',id:'mix_A-1',instance}, title:'中文 <行程> & 预算', start:'2026-12-23', end:'2027-01-02'}
const search = {instance,from:item.start,to:item.end,q:'中文 & % + ?'}

test('统一入口与原待办收集箱并存，导航、创建和搜索命令不重复',()=>{
  const keys = groups.flatMap(([, ,keys])=>keys)
  assert.notEqual(entry('task/inbox')[0],entry('inbox')[0])
  for (const [kind,page] of Object.entries({goal:'goals',project:'projects',tag:'tags',inbox:'inbox'})) {
    assert.deepEqual(keys.filter(key=>key===page),[page])
    assert.ok(creates[kind])
    for (const local of [false,true]) {
      assert.deepEqual(selection(kind,local,true),[kind])
      for (const id of ['go:'+page,'create:'+kind]) assert.equal(commands(local).filter(cmd=>cmd.id===id).length,1)
    }
  }
})

test('搜索保持中文、特殊字符、日期和分页，无额外敏感权限',async t=>{
  const ctrl = new AbortController()
  t.mock.method(globalThis,'fetch',async (path,{method,headers,signal})=>{
    assert.equal(method,'GET')
    assert.equal(headers['X-Daybook-Instance'],instance)
    assert.equal(signal,ctrl.signal)
    const url = new URL(path,'http://localhost')
    assert.equal(url.pathname,'/api/links')
    assert.deepEqual(Object.fromEntries(url.searchParams),{
      kind:'project',q:search.q,from:search.from,to:search.to,offset:'8',limit:'8',
    })
    return Response.json({instance,total:9,items:[item]})
  })
  const {items,more} = await searchLinks(search,'project',8,8,ctrl.signal)
  assert.equal(more,false)
  assert.equal(items[0].title,item.title)
  assert.equal(items[0].route,'projects/'+item.ref.id)
  assert.equal(items[0].sourceId,item.ref.id)
  ctrl.abort()
  await assert.rejects(searchLinks(search,'project',8,8,ctrl.signal),{name:'AbortError'})
})

test('定位前按类型、实例和原件 ID 回查，拒绝过期或错误身份',async t=>{
  const found = {instance,source:'project',sourceId:item.ref.id,route:'无效地址'}
  let result = {instance,item}
  t.mock.method(globalThis,'fetch',async path=>{
    assert.equal(path,'/api/links?kind=project&id='+item.ref.id)
    return Response.json(result)
  })
  assert.equal(await checkLinkResult(found),'projects/'+item.ref.id)
  for (const delta of [{instance:'old'},{id:'new'},{kind:'goal'}]) {
    result = {instance,item:{ref:{...item.ref,...delta}}}
    await assert.rejects(checkLinkResult(found),/找不到原件/)
  }
  result = {instance:'old',item}
  await assert.rejects(checkLinkResult(found),/找不到原件/)
})

test('首页转义标题，拒绝跨实例和非法链接',async t=>{
  let current = item
  t.mock.method(globalThis,'fetch',async path=>{
    assert.equal(path,'/api/links?offset=0&limit=4')
    return Response.json({instance,total:1,items:[current]})
  })
  const html = await homeLinks({instance})
  assert.match(html,/中文 &lt;行程&gt; &amp; 预算/)
  assert.match(html,/href="#projects\/mix_A-1"/)
  for (const delta of [{instance:'old'},{id:'x" bad'},{kind:'document'}]) {
    current = {ref:{...item.ref,...delta}}
    await assert.rejects(homeLinks({instance}),/内容范围已变化/)
  }
})

// node tools/locate06-smoke.cjs artifacts/<隔离批次>/daybook.exe
// 分离部署传入同批次后端和前端程序，开发时可追加 --dev。
const assert = require('node:assert/strict')
const path = require('node:path')
const fs = require('node:fs')
const review = require('./review04-fixture.cjs')

review(async ({p,api,url,instance}) => {
  const root = path.resolve(__dirname,'../artifacts/phase-review/phase-06')
  fs.mkdirSync(root,{recursive:true})
  const folder = fs.mkdtempSync(path.join(root,'original-'))
  console.log('隔离原件截图',folder)
  const {today} = await api('info')
  const title = '原件定位 <同名> & 100%'
  const task = await api('tasks',{instance,title,dueDate:today})
  const note = body => api('save',{kind:'note',date:today,title,body,requestId:undefined})
  const a = await note('同名第一条')
  const b = await note('同名第二条')
  const countdown = await api('countdowns/save',{date:today,title,body:'倒数日正文',
    repeatType:'monthly',requestId:undefined})
  const {defaultCalendarId:calendarId} = await api('calendar/preferences')
  const event = await api('calendar/events/create',{instance,calendarId,title,timezone:'Asia/Shanghai',
    startDate:today,endDate:today,startTime:'10:00',endTime:'10:30',busy:true,
    rule:{frequency:'daily',count:2},description:'重复原件的说明'})
  const scope = await api('knowledge/scope')
  const knowledge = async (route, data) => {
    const r = await p.request.post(url+'/api/knowledge/'+route, {
      headers:{'X-Daybook':'1','X-KB-Instance':scope.instanceId,Origin:url}, data,
    })
    assert.equal(r.status(),200,route)
    return r.json()
  }
  const book = await knowledge('books/save',{name:'定位检验'})
  const doc = await knowledge('documents/create',{bookId:book.id,title,body:'知识库原件正文'})
  const ann = await knowledge('notes/save',{body:title+' 快速笔记原件'})
  const {categories,settings} = await api('finance/state')
  const privacy = value => api('finance/settings',{...settings,privacy:value,requestId:undefined})
  if (settings.privacy) await privacy(false)
  const tx = await api('finance/save',{type:'expense',date:today,time:'11:15',title,
    merchant:'测试商户',amount:'21.23',accountId:settings.defaultAccountId,
    categoryId:categories.find(c=>c.enabled && c.direction==='expense').id,
    includeInStats:true,note:'流水原件备注'})

  const failures = []
  let checks = 0
  p.on('request', r => {
    if (!r.url().endsWith('/api/discover')) return
    const body = r.postDataJSON()
    if (!body.sourceId) return
    checks++
    if (r.headers()['x-daybook-instance'] !== instance || body.instance !== instance) failures.push('实例头')
    if (['document','annotation'].includes(body.source) &&
        (r.headers()['x-kb-instance'] !== scope.instanceId || body.userId !== scope.userId)) failures.push('知识库范围')
    if (body.source === 'finance' && !body.financeEnabled) failures.push('财务授权')
    if (body.title || body.summary || body.q || body.detail) failures.push('重核请求包含非定位数据')
  })
  const palette = p.locator('#palette[open]')
  const error = p.locator('#palette-error')
  const home = async () => {
    await p.goto(url+'/#home')
    await p.waitForSelector('#quick-title')
    await p.evaluate(()=>document.activeElement.blur())
  }
  const search = async (source,row) => {
    await p.keyboard.press('Control+k')
    await palette.waitFor()
    await palette.locator('[data-mode=search]').click()
    await p.selectOption('#palette-source', source)
    await p.fill('#palette-query','原件定位')
    const result = palette.locator('[data-result][data-source="'+source+'"][data-id="'+row.id+'"]').first()
    await result.waitFor()
    return result
  }
  const detail = (source,row) => palette.locator('[data-original="'+source+'"][data-id="'+row.id+'"]')
  const close = async () => {
    if (await palette.locator('[data-original]').count()) {
      await p.keyboard.press('Escape')
      await p.waitForSelector('#palette-query')
      assert.equal(await p.inputValue('#palette-query'),'原件定位')
    }
    await p.keyboard.press('Escape')
    await palette.waitFor({state:'hidden'})
  }
  await home()
  // 旧工作区持有的结果不得携带 ID 去读另一业务实例，知识范围变化同理。
  const stale = await p.evaluate(async ({instance,scope,noteId,docId}) => {
    const {openResult} = await import('/pages/palette/locate.js')
    const options = {signal:new AbortController().signal}
    const messages = []
    for (const item of [
      {source:'note',instance:'old-'+instance,sourceId:noteId},
      {source:'document',instance,knowledgeInstance:'old-'+scope.instanceId,userId:scope.userId,sourceId:docId},
    ]) {
      try { await openResult(item,options) }
      catch (e) { if (e.invalidate) messages.push(e.message) }
    }
    return messages
  },{instance,scope,noteId:String(b.id),docId:doc.id})
  assert.match(stale[0],/数据实例/)
  assert.match(stale[1],/知识库访问范围/)
  assert.equal(checks,0)
  const delayed = await search('note',a)
  let release, intercepted, finished
  const pending = new Promise(resolve=>{ intercepted=resolve })
  const gate = new Promise(resolve=>{ release=resolve })
  const done = new Promise(resolve=>{ finished=resolve })
  await p.route('**/api/discover',async r=>{
    const response = await r.fetch()
    intercepted()
    await gate
    try { await r.fulfill({response}) }
    finally { finished() }
  },{times:1})
  await delayed.click()
  await pending
  await p.fill('#palette-query','切换关键词后不可见旧正文')
  release()
  await done
  await palette.locator('.pl-status').filter({hasText:'没有匹配'}).waitFor()
  assert.equal(await palette.locator('[data-original]').count(),0)
  await close()
  console.log('PASS 跨实例和旧知识库范围在请求前拒绝，迟到原件不覆盖新关键词')
  const first = await search('note',b)
  assert.equal(await palette.locator('[data-result][data-source=note]').count(),2)
  const newer = '更新正文 <img alt="文本">\n'+ '正文'.repeat(430)
  await api('save',{kind:'note',id:b.id,title,date:today,body:newer,version:b.version,requestId:undefined})
  await first.click()
  assert.equal(await detail('note',b).locator('p').textContent(),newer)
  assert.equal(await detail('note',b).locator('img').count(),0)
  await p.setViewportSize({width:390,height:844})
  await p.emulateMedia({colorScheme:'dark'})
  await p.screenshot({path:path.join(folder,'note.png'),animations:'disabled'})
  const view = palette.locator('.pl-detail')
  assert.ok(await view.evaluate(el => el === document.activeElement && el.scrollWidth <= el.clientWidth+1))
  await view.evaluate(el=>el.scrollTo(0,el.scrollHeight))
  assert.ok(await view.evaluate(el=>el.scrollTop>0))
  assert.ok(await palette.locator('[data-dismiss]').evaluate(el=>{
    const r = el.getBoundingClientRect()
    return el.contains(document.elementFromPoint(r.x+r.width/2,r.y+r.height/2))
  }))
  await close()
  await p.setViewportSize({width:1366,height:850})
  await p.emulateMedia({colorScheme:'light'})
  const removed = await search('note',a)
  await api('delete',{id:a.id,version:a.version,requestId:undefined})
  await removed.click()
  await error.filter({hasText:'删除'}).waitFor()
  assert.equal(await detail('note',a).count(),0)
  await close()
  console.log('PASS 同名原件按 ID 定位、重读完整正文、转义与删除后反馈')

  const failed = await search('countdown',countdown)
  await p.route('**/api/discover',r=>r.abort(),{times:1})
  await failed.click()
  await error.filter({hasText:'连接'}).waitFor()
  await failed.click()
  await detail('countdown',countdown).filter({hasText:'倒数日正文'}).waitFor()
  assert.match(await detail('countdown',countdown).innerText(),/每月/)
  await close()
  await (await search('finance',tx)).click()
  const money = await detail('finance',tx).innerText()
  for (const text of ['流水原件备注','21.23','测试商户']) assert.ok(money.includes(text))
  await p.screenshot({path:path.join(folder,'finance.png'),animations:'disabled'})
  await close()
  const denied = await search('finance',tx)
  await privacy(true)
  await denied.click()
  await error.filter({hasText:'隐私'}).waitFor()
  assert.equal(await detail('finance',tx).count(),0)
  assert.equal(await palette.locator('[data-source=finance][data-result]').count(),0)
  await close()
  console.log('PASS 倒数日断网重试、流水按 ID 读取、隐私开启后清除财务结果')

  const linked = await search('task',task)
  const updated = await api('tasks/'+task.id,{instance,version:task.version,title:'原件定位 · 最新待办'})
  await linked.click()
  await p.waitForFunction(text=>document.querySelector('#task-detail [name=title]')?.value===text,updated.title)
  await home()
  const blocked = await search('event',event)
  const hide = ids => p.evaluate(([id,hidden]) =>
    localStorage.setItem('daybook.calendar.v2.'+id,JSON.stringify({hidden})), [instance,ids])
  await hide([calendarId])
  await blocked.click()
  await error.filter({hasText:'隐藏'}).waitFor()
  assert.equal(await p.locator('#cw-editor[open]').count(),0)
  await close()
  await hide([])
  await p.setViewportSize({width:390,height:844})
  await (await search('event',event)).click()
  const opened = p.locator('#cw-editor[open] .cwe-detail')
  await opened.filter({hasText:'重复原件的说明'}).waitFor()
  await p.keyboard.press('Escape')
  await home()
  console.log('PASS 待办原详情、隐藏日历拦截及重复日程原件')

  await (await search('document',doc)).click()
  await p.locator('.kb-reader .kb-body').filter({hasText:'知识库原件正文'}).first().waitFor()
  assert.equal(new URL(p.url()).hash,'#knowledge/'+book.id+'/'+doc.id)
  await home()
  await p.keyboard.press('Control+k')
  await palette.locator('[data-command=recent]').click()
  await palette.locator('[data-source=document][data-id="'+doc.id+'"]').waitFor()
  await p.keyboard.press('ArrowDown')
  await p.keyboard.press('Enter')
  await p.locator('.kb-reader .kb-body').filter({hasText:'知识库原件正文'}).first().waitFor()
  assert.equal(new URL(p.url()).hash,'#knowledge/'+book.id+'/'+doc.id)
  await home()
  await (await search('annotation',ann)).click()
  await p.locator('.kb-note-card[data-id="'+ann.id+'"]').filter({hasText:'快速笔记原件'}).waitFor()
  assert.equal(new URL(p.url()).hash,'#knowledge/notes/'+ann.id)
  await home()
  const lost = await search('annotation',ann)
  await knowledge('notes/delete',{id:ann.id,revision:ann.revision})
  await lost.click()
  await error.filter({hasText:'删除'}).waitFor()
  assert.equal(await palette.locator('[data-source=annotation][data-result]').count(),0)
  await close()
  assert.deepEqual(failures,[])
  assert.ok(checks>=13)
  console.log('PASS 文档和笔记直达指定对象，原件定位请求核对',checks)
})

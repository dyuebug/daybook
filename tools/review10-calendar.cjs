// node tools/review10-calendar.cjs artifacts/<同批目录>/daybook.exe [--before]
// 开发资源验证可改传同批后端和前端程序并添加 --dev。
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const before = process.argv.includes('--before')
if (before) process.argv.splice(process.argv.indexOf('--before'),1)
const dir = path.resolve(__dirname,'../artifacts/phase-review/phase-10',before?'ui-before':'ui-after')
fs.mkdirSync(dir,{recursive:true})

require('./review04-fixture.cjs')(async ({api,url,instance,browser})=>{
  const day='2028-02-29', timezone='Asia/Shanghai'
  const prefs=await api('calendar/preferences')
  await api('calendar/preferences',{instance,version:prefs.version,defaultCalendarId:prefs.defaultCalendarId,
    timezone,workStart:'09:00',workEnd:'18:00',workWeek:31,defaultMinutes:60})
  const midnight=Date.parse(day+'T00:00:00+08:00')/1000
  const create=(title,body='')=>api('tasks',{instance,title,body,dueDate:day,dueTime:'18:00'})
  const block=(t,start,end)=>api('tasks/'+t.id+'/time-block',{instance,version:t.version,
    action:t.timeBlocks?.length?'add':'set',timeBlock:{startAt:midnight+start*60,endAt:midnight+end*60,timezone}})
  const first=await create('准备下一轮设计评审会议 · '+'核对移动端、仪表盘和打印布局需求'.repeat(5),'要点与补充说明\n'.repeat(26))
  let task=await block(first,-30,90)
  task=await block(task,540,660)
  task=await block(task,810,855)
  await block(await create('客户回访与邮件确认'),550,620)
  await block(await create('同步排程'),570,610)
  for (let i=1;i<=12;i++) await create('清单任务 '+i)
  const selected=task.timeBlocks.find(b=>b.startAt===midnight+540*60)
  const key='task:'+task.id+':block:'+selected.blockId
  const p=await browser.newPage({hasTouch:true,serviceWorkers:'block'})
  p.setDefaultTimeout(7000)
  const errors=[]
  p.on('pageerror',e=>errors.push(e.message))
  const el=sel=>p.locator(sel)
  const snap=async name=>{
    await p.screenshot({path:path.join(dir,'calendar-'+name+'.png'),animations:'disabled'})
    const overflow=await p.evaluate(()=>[...document.querySelectorAll('html,#cw,.cw-bar,.cw-detail,dialog[open]')]
      .filter(el=>el.clientWidth && el.scrollWidth>el.clientWidth+1).map(el=>el.className||el.id||el.tagName))
    assert.deepEqual(overflow,[],name)
  }
  const card=el('.cv-column [data-cw-open="'+key+'"]')
  const active=el('#cw-task .ct-period[aria-current] [data-ct-block]')
  const inDialog=async selector=>{
    const inside=await el(selector).evaluate(e=>{
      const box=e.getBoundingClientRect(), dialog=e.closest('dialog').getBoundingClientRect()
      return box.top>=dialog.top && box.bottom<=dialog.bottom && box.width>0
    })
    assert.ok(inside,selector+' 应位于弹窗可见范围内')
  }
  const mode=async(width,height,colorScheme)=>{
    await p.setViewportSize({width,height})
    await p.emulateMedia({colorScheme})
    await el('html[data-theme='+colorScheme+']').waitFor()
  }
  // 仅模拟知识图层不可用，任务和日程仍使用真实响应。
  if (!before) await p.route('**/api/calendar/range?*',async route=>{
    const response=await route.fetch()
    const data=await response.json()
    data.complete=false
    data.layers.knowledge='unavailable'
    await route.fulfill({response,json:data})
  },{times:1})
  await p.goto(url+'/#calendar/day/'+day)
  await el('.cw-stage[aria-busy=false] [data-cw-scroll]').waitFor()
  if (!before) {
    const retry=el('[data-cw=retry]:visible')
    await retry.waitFor()
    assert.ok(await card.isVisible())
    await retry.click()
    await retry.waitFor({state:'hidden'})
    await el('.cw-stage[aria-busy=false] [data-cw-scroll]').waitFor()
    await card.waitFor()
    console.log('图层不可用时任务仍可见，重新读取后恢复')
  }
  for (const [w,h,theme] of [[1366,768,'light'],[1440,900,'dark'],[1920,1080,'light'],
      [768,1024,'light'],[390,844,'dark'],[844,390,'light']]) {
    await mode(w,h,theme)
    await el('.cv-clock').evaluate(el=>el.scrollTop=9*64)
    const boxes=await el('.cv-column .cv-block').evaluateAll(nodes=>nodes.map(n=>n.getBoundingClientRect().toJSON()))
    assert.equal(boxes.length,5)
    for (const [i,a] of boxes.entries()) for (const b of boxes.slice(i+1))
      assert.ok(Math.min(a.bottom,b.bottom)<=Math.max(a.top,b.top)+1 ||
        Math.min(a.right,b.right)<=Math.max(a.left,b.left)+1,'重叠时段应当分栏')
    await snap('day-'+w)
    if (w===390) {
      await el('.cv-clock').evaluate(el=>el.scrollTop=0)
      await snap('cross-midnight')
      const cross=el('.cv-column [data-cw-open="task:'+task.id+':block"]')
      assert.match(await cross.getAttribute('aria-label'),/延续，00:00–01:30/)
      if (!before) assert.equal(await cross.locator('.cv-when').innerText(),'‹ 00:00–01:30')
      await el('.cv-clock').evaluate(el=>el.scrollTop=9*64)
    }
    if (w!==390 && w!==1366 && w!==844) continue
    if (w===390) await card.tap()
    else await card.click()
    await active.waitFor()
    assert.equal(await active.getAttribute('data-ct-block'),String(selected.blockId))
    if (!before) {
      assert.ok(await active.evaluate(el=>el===document.activeElement))
      assert.ok(await el('#cw-task .ct-body').evaluate(el=>el.scrollHeight<=el.clientHeight+1))
      await inDialog('#cw-task [data-ct=close]')
      await inDialog('#cw-task .ct-period[aria-current] [data-ct-block]')
    }
    await snap('task-'+w)
    if (!before) {
      await p.keyboard.press('Tab')
      assert.ok(await el('#cw-task .ct-period:last-of-type button').evaluate(el=>el===document.activeElement))
    }
    await p.keyboard.press('Escape')
    await el('#cw-task').waitFor({state:'hidden'})
    assert.ok(await card.evaluate(el=>el===document.activeElement))
  }
  await p.route('**/api/tasks/'+task.id+'?*',route=>route.fulfill({status:503,json:{error:'暂时无法读取任务'}}),{times:1})
  await card.press('Enter')
  await el('#cw-task button:has-text("重新读取")').click()
  await el('#cw-task .ct-period').first().waitFor()
  if (!before) assert.equal(await active.getAttribute('data-ct-block'),String(selected.blockId))
  await snap('retry')
  await p.keyboard.press('Escape')
  const batch=el('[data-cw=batch]')
  if (!await batch.isVisible()) await el('[data-cw=right]').tap()
  await batch.tap()
  const picks=el('[data-ct-pick]')
  await picks.first().waitFor()
  assert.equal(await picks.count(),15)
  await el('#cw-source [data-source-action=date]').tap()
  await el('#cw-source output').getByText('请先选择任务。').waitFor()
  await snap('batch-error')
  if (!before) {
    await inDialog('#cw-source output')
    assert.ok(await picks.first().evaluate(el=>el===document.activeElement))
    await p.keyboard.press('Space')
    assert.equal(await el('#cw-source output').innerText(),'')
    const read=()=>api('tasks/'+picked+'?instance='+instance)
    const picked=await picks.first().inputValue()
    const original=await read()
    const requests=[]
    p.on('request',r=>{
      if (r.method()==='POST' && r.url().endsWith('/tasks/batch')) requests.push(r.postDataJSON())
    })
    await p.route('**/api/tasks/batch',async route=>{
      const result=await route.fetch()
      assert.equal(result.ok(),true)
      await route.abort()
    },{times:1})
    await el('[data-ct-priority]').selectOption('3')
    p.once('dialog',d=>d.accept())
    await el('#cw-source [data-source-action=priority]').tap()
    await el('#cw-source [data-source-action=retry]').waitFor()
    await inDialog('#cw-source [data-source-action=retry]')
    const written=await read()
    assert.equal(written.priority,3)
    assert.equal(written.version,original.version+1)
    await el('#cw-source [data-source-action=retry]').tap()
    await el('#cw-source [data-source-action=undo]').waitFor()
    assert.equal(requests.length,2)
    assert.ok(requests[0].requestId)
    assert.deepEqual(requests[0],requests[1])
    assert.equal((await read()).version,written.version)
    await el('#cw-source [data-source-action=undo]').tap()
    await el('#cw-source p').filter({hasText:'已撤销'}).waitFor()
    assert.equal((await read()).priority,original.priority)
  }
  await p.keyboard.press('Escape')
  await el('#cw-source').waitFor({state:'hidden'})
  assert.deepEqual(errors,[])
  console.log('日历专项完成',dir)
})

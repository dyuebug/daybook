// node tools/calendar-segments10.cjs artifacts/<同批目录>/daybook.exe
// 或依次传入同批 daybook-backend.exe 和 daybook-frontend.exe。复用临时库、独立端口和浏览器上下文。
const assert=require('node:assert/strict')
const path=require('node:path')
const fs=require('node:fs')

require('./review04-fixture.cjs')(async ({p,api,url,instance})=>{
  const day='2028-02-29', next='2028-03-01'
  const dir=path.join(__dirname,'../artifacts/phase-review/phase-10')
  fs.mkdirSync(dir,{recursive:true})
  const shots=fs.mkdtempSync(path.join(dir,'calendar-segments-'))
  const snap=name=>p.screenshot({path:path.join(shots,name+'.png'),animations:'disabled'})
  const el=sel=>p.locator(sel)
  const task=(title)=>api('tasks',{instance,title,dueDate:day,dueTime:'18:00'})
  const info=await api('calendar/preferences')
  await api('calendar/preferences',{instance,version:info.version,defaultCalendarId:info.defaultCalendarId,
    timezone:'Asia/Shanghai',workStart:'09:00',workEnd:'18:00',workWeek:31,defaultMinutes:60})
  const a=await task('分段计划 <准备>'), b=await task('核对交付')
  const read=id=>api('tasks/'+id+'?instance='+instance)
  const startAt=Date.parse(day+'T09:00:00+08:00')/1000
  const saved=await api('tasks/'+a.id+'/time-block',{action:'set',instance,version:a.version,
    timeBlock:{startAt,endAt:startAt+3600,timezone:'Asia/Shanghai'}})
  const first=saved.timeBlocks[0]
  const writes=[]
  p.on('request',r=>{
    if (r.method()==='POST' && r.url().endsWith('/time-block')) writes.push(r.postDataJSON())
  })
  const ready=()=>el('.cw-stage[aria-busy=false] [data-cw-scroll]').waitFor()
  const main=el('.cv-column [data-cw-open="task:'+a.id+':block"]')
  const field=key=>el('#task-time-block [name="'+key+'"]')
  const close=async()=>{
    await el('#task-time-block').waitFor({state:'hidden'})
    await ready()
    await main.waitFor()
  }
  const move=async (card,delta)=>{
    const rect=await card.boundingBox()
    const x=rect.x+rect.width/2, y=rect.y+rect.height/2
    await p.mouse.move(x,y)
    await p.mouse.down()
    await p.mouse.move(x,y+delta,{steps:10})
    await el('.cv-preview').first().waitFor()
    await p.mouse.up()
    await close()
  }
  const choose=async()=>{
    const trigger=el('[data-cw="batch"]')
    if (!await trigger.isVisible()) await el('[data-cw="right"]').click()
    await trigger.click()
    const picks=el('#cw-source [data-ct-pick]')
    await picks.first().waitFor()
    assert.equal(await picks.count(),2)
    for (const pick of await picks.all()) await pick.check()
  }
  const apply=async action=>{
    p.once('dialog',dialog=>dialog.accept())
    await el('#cw-source [data-source-action="'+action+'"]').click()
    await el('#cw-source .ct-actions').waitFor()
  }
  try {
    await p.setViewportSize({width:1440,height:900})
    await p.goto(url+'/#calendar/day/'+day)
    await ready()
    await main.click()
    await el('[data-ct="add-block"]').click()
    await field('startTime').fill('10:30')
    await field('endTime').fill('11:30')
    await el('#task-time-block [type=submit]').click()
    await close()
    const after=await read(a.id)
    assert.deepEqual(after.timeBlocks[0],first)
    assert.equal(after.timeBlocks.length,2)
    const second=after.timeBlocks[1]
    const key='task:'+a.id+':block:'+second.blockId
    const card=el('.cv-column [data-cw-open="'+key+'"]')
    await card.waitFor()
    await move(card,64)
    const moved=(await read(a.id)).timeBlocks[1]
    assert.equal(moved.startAt,second.startAt+3600)
    await move(card.locator('[data-cv-resize=end]'),32)
    const resized=await read(a.id)
    assert.deepEqual(resized.timeBlocks[0],first)
    assert.equal(resized.timeBlocks[1].endAt,moved.endAt+1800)
    assert.equal(resized.dueDate,day)
    assert.equal(resized.dueTime,'18:00')
    assert.match(await el('.cw-totals').innerText(),/待办 2 项 · 执行 2 段/)
    await snap('drag')
    await choose()
    await el('[data-ct-priority]').selectOption('3')
    await snap('batch')
    await apply('priority')
    for (const t of [a,b]) assert.equal((await read(t.id)).priority,3)
    await el('#cw-source [data-source-action=undo]').click()
    await el('#cw-source p').filter({hasText:'已撤销'}).waitFor()
    for (const t of [a,b]) assert.equal((await read(t.id)).priority,t.priority)
    await el('#cw-source .ct-actions [data-source-action=close]').click()
    await ready()
    await choose()
    await el('[data-ct-date]').fill(next)
    await apply('date')
    for (const t of [a,b]) assert.equal((await read(t.id)).dueDate,next)
    assert.deepEqual((await read(a.id)).timeBlocks,resized.timeBlocks)
    await el('#cw-source .ct-actions [data-source-action=close]').click()
    await ready()
    await p.goto(url+'/#task')
    await el('#task-calendar-switch').click()
    await el('.tc-nav input[type=date]').fill(day)
    await el('[data-tc-mode=day]').click()
    const event=el('[data-cal-key="b'+a.id+'-'+second.blockId+'"]').first()
    await event.hover()
    await event.locator('[data-cal-plan]').click()
    assert.equal(await field('startTime').inputValue(),'11:30')
    await field('endTime').fill('13:15')
    await el('#task-time-block [type=submit]').click()
    await el('#task-time-block').waitFor({state:'hidden'})
    const amended=await read(a.id)
    assert.deepEqual(amended.timeBlocks[0],first)
    assert.equal(amended.timeBlocks[1].endAt,resized.timeBlocks[1].endAt+900)
    await event.locator('[data-cal-open]').click()
    await el('[data-segment="'+second.blockId+'"][data-locate]').click()
    await ready()
    await p.setViewportSize({width:390,height:844})
    const current=el('#cw-task .ct-period[aria-current=true] [data-ct=plan]')
    await current.waitFor()
    assert.equal(await current.getAttribute('data-ct-block'),String(second.blockId))
    await snap('mobile')
    await current.click()
    assert.equal(await field('startTime').inputValue(),'11:30')
    p.once('dialog',dialog=>dialog.accept())
    await el('[data-tb=clear]').click()
    await close()
    assert.deepEqual((await read(a.id)).timeBlocks,[first])
    assert.deepEqual(writes.map(v=>[v.action,v.blockId]),[
      ['add',undefined],['set',second.blockId],['set',second.blockId],['set',second.blockId],['clear',second.blockId]])
    console.log('日历分段、批量改期、优先级与撤销、手机深链接及单删通过',shots)
  } catch (e) {
    await snap('failure')
    console.error(shots,p.url(),await el('dialog[open]').allInnerTexts())
    throw e
  }
})

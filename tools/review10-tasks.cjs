// node tools/review10-tasks.cjs [--before] <隔离单程序，或分离后端与前端>
const fs = require('node:fs')
const path = require('node:path')
const assert = require('node:assert/strict')
const before = process.argv.includes('--before')
if (before) process.argv.splice(process.argv.indexOf('--before'),1)
const dir = path.resolve(__dirname,'../artifacts/phase-review/phase-10',before?'ui-before':'ui-after')
fs.mkdirSync(dir,{recursive:true})

require('./review04-fixture.cjs')(async ({p,api,url,instance,list,browser})=>{
  const el = q=>p.locator(q)
  const size = async (width,height,colorScheme='light')=>{
    await p.setViewportSize({width,height})
    await p.emulateMedia({colorScheme,reducedMotion:'reduce'})
  }
  const shot = async name=>{
    await p.screenshot({path:path.join(dir,'tasks-'+name+'.png'),animations:'disabled'})
    const overflow = await p.evaluate(()=>[document.documentElement,...document.querySelectorAll(
      'dialog[open],.tk-detail-scroll,.tk-execution,#task-structure [data-body]')].filter(e=>e.scrollWidth>e.clientWidth+1)
      .map(e=>[e.id||e.className,e.scrollWidth-e.clientWidth]))
    console.log(name,overflow)
    if (!before) assert.deepEqual(overflow,[])
  }
  const visit = async()=>{await p.goto(url+'/#task');await el('#task-template-library').waitFor({state:'attached'})}
  const dlg = el('#task-structure')
  const close = async()=>{await p.keyboard.press('Escape');await dlg.waitFor({state:'hidden'})}
  await size(1366,768)
  await visit()
  await el('#task-template-library').click()
  await dlg.getByText(/尚无模板/).waitFor()
  await shot('empty')
  await close()
  for(let i=0;i<201;i++) await api('tasks',{instance,title:'验收计划 '+i,priority:1})
  const title = '核对全阶段交付与验收清单 · '+ '跨日执行与回归记录'.repeat(10)
  const t = await api('tasks',{instance,title,body:'请与团队核对流程，保留原件。'.repeat(35),estimateMinutes:135,listId:list.id})
  const peer = await api('tasks',{instance,title:'等待确认 · '+'测'.repeat(35)+'AB'.repeat(33)})
  let task = t
  for(let i=0;i<3;i++) task = await api('tasks/'+t.id+'/time-block',{instance,version:task.version,action:'add',
    timeBlock:{startAt:1835479800+i*86400,endAt:1835483400+i*86400,timezone:'Asia/Shanghai'}})
  await api('tasks/'+t.id+'/relations',{instance,version:task.version,direction:'before',action:'add',peerId:peer.id,peerVersion:peer.version})
  const {today} = await api('tasks')
  for(let i=0;i<8;i++) await api('tasks/templates',{instance,action:'saveTask',sourceId:t.id,version:task.version+1,name:title+i,baseDate:today})
  const open = async()=>{
    await p.reload()
    await el('.tk-row[data-id="'+t.id+'"] .tk-open').click()
    await el('#task-relations[data-blocked=true]').waitFor()
    await el('.tk-execution').getByText(/剩余估时/).waitFor()
  }
  const templates = async()=>{
    await el('#task-templates').click()
    await dlg.locator('[data-kind=apply]').waitFor({state:'attached'})
  }
  for(const [w,h,theme] of [[1440,900,'light'],[1920,1080,'dark'],[1024,720,'light'],[768,1024,'dark'],[844,390,'light'],[390,844,'dark']]){
    await size(w,h,theme)
    await open()
    await shot('title-'+w)
    await el('.tk-execution').scrollIntoViewIfNeeded()
    await shot('segments-'+w)
    await el('#task-relations').click()
    await dlg.locator('[data-remove]').waitFor()
    await shot('relation-'+w)
    await close()
    await templates()
    await shot('templates-'+w)
    await close()
  }
  await size(844,390,'dark')
  await open()
  let release
  const hold = new Promise(resolve=>{release=resolve})
  await p.route('**/api/tasks/templates?*',async r=>{await hold;await r.continue()},{times:1})
  await el('#task-templates').click()
  await dlg.getByText('读取中…').waitFor()
  await shot('loading')
  release()
  const save = dlg.locator('[data-kind=saveTask]')
  const input = save.locator('[name=name]')
  await input.fill('本周回顾提纲')
  await p.route('**/api/tasks/templates',r=>r.fulfill({status:400,json:{error:'名称不可用'}}),{times:1})
  await save.locator('.primary').click()
  await dlg.locator('output:not(:empty)').waitFor()
  await p.waitForFunction(()=>!document.querySelector('#task-structure [data-body]').inert)
  const visible = await dlg.locator('output').evaluate(e=>{
    const a=e.getBoundingClientRect(),b=e.closest('dialog').getBoundingClientRect()
    return a.top>=b.top && a.bottom<=b.bottom
  })
  console.log('错误反馈在可视区内',visible)
  await shot('error')
  if(!before) assert.ok(visible)
  assert.equal(await input.inputValue(),'本周回顾提纲')
  p.once('dialog',d=>d.dismiss())
  await p.keyboard.press('Escape')
  assert.equal(await input.inputValue(),'本周回顾提纲')
  await input.press('Enter')
  await dlg.waitFor({state:'hidden'})
  assert.equal((await api('tasks/templates?instance='+instance)).items.length,9)
  console.log('已验证输入保留和保存回读')
  await size(1366,768)
  await api('tasks/templates',{instance,action:'saveList',sourceId:list.id,name:'季度清单',baseDate:today})
  await templates()
  const apply = dlg.locator('[data-kind=apply]')
  const select = apply.locator('select[name=templateId]')
  const custom = apply.locator('input[name=name]')
  await custom.fill('我的清单名称')
  await select.selectOption({index:1})
  await select.selectOption({index:0})
  console.log('切回清单模板后的名称',await custom.inputValue())
  if (!before) assert.equal(await custom.inputValue(),'我的清单名称')
  p.once('dialog',d=>d.accept())
  await close()
  await p.route('**/api/tasks/templates?*',route=>route.abort(),{times:1})
  await el('#task-templates').click()
  await dlg.locator('output').filter({hasText:/连接|网络/}).waitFor()
  await shot('read-error')
  if(!before) {
    await dlg.getByRole('button',{name:'重新读取'}).click()
    await custom.waitFor()
    assert.equal(await custom.inputValue(),'季度清单')
    await select.selectOption({index:2})
    assert.ok((await dlg.locator('[data-reference]').innerText()).includes(title))
    await dlg.locator('[data-dismiss]').focus()
    await p.keyboard.press('Tab')
    assert.equal(await input.evaluate(e=>document.activeElement===e),true)
  }
  await close()
  if (!before) {
    // 与已有模板同名、同基准日、同任务数。服务已保存，第一次响应丢失。
    await size(640,320,'dark')
    await templates()
    await input.fill('本周回顾提纲')
    const writes = []
    p.on('request',r=>{
      if(r.method()==='POST' && r.url().endsWith('/tasks/templates')) writes.push(r.postDataJSON())
    })
    await p.route('**/api/tasks/templates',async r=>{
      assert.ok((await r.fetch()).ok())
      await r.abort()
    },{times:1})
    await input.press('Enter')
    const retry = dlg.locator('[data-retry]')
    await retry.waitFor()
    assert.ok(await retry.evaluate(e=>{
      const r=e.getBoundingClientRect(),d=e.closest('dialog').getBoundingClientRect()
      return e===document.activeElement && r.top>=d.top && r.bottom<=d.bottom
    }))
    await p.keyboard.press('Enter')
    await dlg.waitFor({state:'hidden'})
    assert.equal(writes.length,2)
    assert.ok(writes[0].requestId)
    assert.deepEqual(writes[0],writes[1])
    const library=async()=> (await api('tasks/templates?instance='+instance)).items
    const items=await library()
    assert.equal(items.length,11)
    const same=items.filter(x=>x.name==='本周回顾提纲')
    assert.equal(same.length,2)
    await size(320,640,'dark')
    await templates()
    for(const item of same) {
      await select.selectOption(String(item.id))
      assert.ok((await select.locator('option:checked').innerText()).includes('#'+item.id))
      assert.ok((await dlg.locator('[data-reference]').innerText()).includes('#'+item.id))
    }
    let prompt
    p.once('dialog',d=>{prompt=d.message();return d.dismiss()})
    await dlg.locator('[data-delete]').tap()
    assert.ok(prompt.includes('#'+same[1].id))
    assert.equal((await library()).length,11)
    assert.equal(await dlg.evaluate(e=>e.scrollWidth-e.clientWidth),0)
    await close()
    assert.equal(await p.evaluate(()=>document.activeElement.id),'task-templates')
    console.log('窄屏原请求重试、同名模板辨认、取消删除和 Esc 返回通过')
    await size(1366,768)
  }
  await el('#task-close').click()
  await el('[data-view="list:'+list.id+'"]').click()
  for(const view of ['board','matrix']) {
    await el('[data-layout='+view+']').click()
    await el('.tb-card[data-id="'+t.id+'"] [data-tb-act=open]').click()
    assert.equal(await el('#task-detail [name=title]').inputValue(),title)
    await el('.tk-execution').scrollIntoViewIfNeeded()
    await shot(view)
    await el('#task-close').click()
  }
  await el('[data-layout=list]').click()
  await p.goto(url+'/#home')
  await el('[data-priority=pick]').click()
  await el('#hp-picker input[type=search]').fill('全阶段交付')
  await el('#hp-picker .hp-list input[value="'+t.id+'"]').check()
  await el('#hp-picker [type=submit]').click()
  const checkDetail = async()=>{
    await el('#task-detail .tk-execution').getByText(/计划合计 180 分钟/).waitFor()
    assert.equal(await el('#task-detail [name=title]').inputValue(),title)
    assert.equal(await el('[data-locate][data-segment]').count(),2)
  }
  const priority = el('[data-priority-id="'+t.id+'"] [data-priority=open]')
  await priority.waitFor()
  await shot('home')
  await priority.click()
  await checkDetail()
  await p.goBack()
  await priority.waitFor()
  await p.keyboard.press('Control+k')
  await el('#palette-source').selectOption('task')
  await el('#palette-query').fill('全阶段交付')
  await el('#palette [data-result]').first().waitFor()
  await shot('search')
  await el('#palette [data-result]').first().click()
  await checkDetail()
  const latest = await api('tasks/'+t.id)
  const timed = await api('tasks/'+t.id,{instance,version:latest.version,dueDate:'2034-05-01',dueTime:'10:00'})
  await api('tasks/'+t.id+'/alerts',{action:'add',instance,version:timed.version,kind:'relative',minutes:5})
  await p.goto(url+'/#notifications')
  const row = el('.nc article').filter({hasText:'全阶段交付'})
  await row.waitFor()
  await shot('notifications')
  await row.locator('[data-notice=open]').click()
  await checkDetail()
  // 以固定物理尺寸模拟缩放后的 CSS 视口，不替代浏览器原生缩放验收。
  if (!before) for(const scale of [1.25,1.5,2]) {
    const viewport={width:Math.round(1366/scale),height:Math.round(768/scale)}
    const page=await browser.newPage({viewport,deviceScaleFactor:scale})
    try {
      page.setDefaultTimeout(7000)
      for(const [route,ready] of [['task','#task-template-library'],['calendar/day/'+today,'.cw-stage[aria-busy=false]'],['focus','.tf-work']]) {
        await page.goto(url+'/#'+route)
        if(route==='task') {
          await page.locator(ready).waitFor({state:'attached'})
          if(!await page.locator(ready).isVisible()) await page.locator('#task-nav-toggle').click()
        }
        await page.locator(ready).waitFor()
        if(route==='task') {
          await page.locator(ready).click()
          await page.locator('#task-structure [data-reference]').waitFor()
        }
        assert.deepEqual(await page.evaluate(()=>[...document.querySelectorAll('html,dialog[open],#task-structure [data-body],.cw-bar,.tf-panel')]
          .filter(e=>e.clientWidth && e.scrollWidth>e.clientWidth+1).map(e=>e.id||e.className)),[],route+' '+scale)
        if(route==='task') {
          await page.keyboard.press('Escape')
          await page.locator('#task-structure').waitFor({state:'hidden'})
          await page.waitForFunction(()=>!history.state?.taskFilter)
          if(await page.locator('#task-nav-close').isVisible()) await page.locator('#task-nav-close').click()
          await page.waitForFunction(()=>!history.state?.taskLayer)
        }
      }
      console.log('等效缩放视口',scale,viewport)
    } finally { await page.close() }
  }
  console.log('通过看板、四象限、首页、全局搜索、通知打开同一任务与三段计划')
},true)

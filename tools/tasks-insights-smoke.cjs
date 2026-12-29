const assert = require('node:assert/strict')

// 仅由 smoke.cjs 在临时库执行。以写入前后的差值校验，允许复用整站测试已有的业务记录。
module.exports = async function insights(browser,url,shots) {
  const ctx = await browser.newContext({viewport:{width:1366,height:850},hasTouch:true})
  const p = await ctx.newPage()
  const errors = [], extra = [], reads = []
  p.on('pageerror',err=>errors.push(err.message))
  p.on('request',req=>{
    const path = new URL(req.url()).pathname
    if (path==='/api/tasks/insights') reads.push(new URL(req.url()).searchParams)
    if (['/api/tasks','/api/tasks/links'].includes(path)) extra.push(path)
  })
  p.setDefaultTimeout(6500)
  async function api(suffix,data) {
    const res = await ctx.request.fetch(url+'/api/tasks'+suffix,{method:data?'POST':'GET',data,headers:{Origin:url,'X-Daybook':'1'}})
    assert.equal(res.status(),200,(await res.text()).slice(0,150))
    return res.json()
  }
  const ready = ()=>p.waitForSelector('.ir:not([aria-busy]) .ir-report:not([hidden]) .ir-tiles')
  const tab = async key=>{
    await p.click('.ir-tabs [data-tab='+key+']')
    await ready()
  }
  const capture = async name=>{
    if (shots) await p.screenshot({path:shots+'/'+name+'.png'})
  }
  try {
    const {instance,today,data:before} = await api('/insights?range=today')
    const yesterday = new Date(Date.parse(today)-86400000).toISOString().slice(0,10)
    const pending = await api('',{instance,title:'复盘逾期 <2026>',priority:3,dueDate:yesterday})
    const done = await api('',{instance,title:'复盘完成 & 核对',status:'done',dueDate:today})
    const h = await api('/habits',{instance,action:'create',requestId:'report-create',
      habit:{name:'复盘打卡',startDate:today,goal:{kind:'daily',target:1}}})
    await api('/habits',{instance,action:'set',requestId:'report-set',id:h.id,date:today,
      version:h.items.find(a=>a.id===h.id).version,amount:1,note:'复盘验收'})
    const state = await api('/focus')
    const started = await api('/focus',{instance,version:state.version,action:'start',requestId:'report-start',mode:'countup',taskId:pending.id})
    await p.waitForTimeout(1250)
    await api('/focus',{instance,version:started.version,id:started.active.id,action:'finish',requestId:'report-finish',note:'复盘专注'})
    const {data:after} = await api('/insights?range=today')
    assert.equal(after.tasks.today,before.tasks.today+1)
    assert.equal(after.tasks.overdue,before.tasks.overdue+1)
    assert.equal(after.habits.todayDone,before.habits.todayDone+1)
    assert.ok(after.focus.seconds>before.focus.seconds)
    await p.goto(url+'/#insights')
    await ready()
    await capture('overview')
    assert.equal(await p.innerText('[data-drill=today] strong'),after.tasks.today+' 项')
    await p.click('[data-drill=overdue]')
    await p.waitForSelector('.ir-drill [data-task="'+pending.id+'"]')
    await p.keyboard.press('Escape')
    await ready()
    const select = '.ir-picker select'
    // 主动取消延迟的明细，不应留下虚假的网络错误或错误分类的重试入口。
    let resume
    const pause = new Promise(resolve=>{ resume=resolve })
    await p.route('**/api/tasks/insights?section=taskRows*',async route=>{
      await pause
      await route.continue().catch(()=>{})
    },{times:1})
    await p.click('[data-drill=pending]')
    await p.click('[data-return]')
    resume()
    await ready()
    assert.equal(await p.isVisible('.ir-status'),false)
    assert.equal(reads.some(q=>q.get('section')==='focusRows'),false)
    // 模拟下钻期间数据目录切换，Esc 不能把旧库内容重新暴露出来。
    await p.route('**/api/tasks/insights?section=taskRows*',route=>route.fulfill({status:409,json:{error:'数据已切换'}}),{times:1})
    await p.click('[data-drill=pending]')
    await p.waitForSelector('[data-retry]')
    await p.press('[data-retry]','Escape')
    assert.equal(await p.locator('.ir-report .ir-tile,.ir-results').count(),0)
    await Promise.all([p.waitForEvent('load'),p.click('[data-retry]')])
    await ready()
    const beforeTab = reads.length
    await tab('overview')
    await tab('overview')
    assert.equal(reads.length,beforeTab)
    for (const [key,period] of [['focus','today'],['habits','today'],['focus','week']]) {
      await p.selectOption(select,'lastMonth')
      await ready()
      await p.click('.ir-group [data-tab='+key+'][data-range='+period+']')
      await ready()
      assert.equal(await p.inputValue(select),period)
      assert.equal(reads.at(-1).get('range'),period)
      await tab('overview')
    }
    for (const range of ['yesterday','week','lastWeek','thirty','month','lastMonth','today','seven']) {
      await p.selectOption(select,range)
      await ready()
      const check = await api('/insights?range='+range)
      assert.ok((await p.innerText('.ir-caption')).includes(check.from))
      assert.equal(await p.innerText('.ir-tile[data-drill=completed] strong'),check.data.tasks.completed+' 项')
    }
    let release
    const unblock = new Promise(resolve=>{ release=resolve })
    await p.route('**/api/tasks/insights?*range=yesterday*',async route=>{
      const res = await route.fetch()
      await unblock
      await route.fulfill({response:res}).catch(()=>{})
    },{times:1})
    await p.selectOption(select,'yesterday')
    await p.selectOption(select,'today')
    release()
    await ready()
    assert.ok((await p.innerText('.ir-caption')).includes(today))
    await p.selectOption(select,'custom')
    const beforeInvalid = reads.length
    await p.fill('.ir-custom [name=from]','2000-01-01')
    await p.fill('.ir-custom [name=to]','2021-01-01')
    await p.click('.ir-custom button')
    await p.waitForSelector('.ir-status:visible')
    assert.equal(reads.length,beforeInvalid)
    assert.ok(await p.isVisible('.ir-report .ir-tiles'))
    assert.equal(await p.inputValue('.ir-custom [name=from]'),'2000-01-01')
    await p.fill('.ir-custom [name=from]',today)
    await p.fill('.ir-custom [name=to]',yesterday)
    await p.click('.ir-custom button')
    await p.waitForSelector('.ir-status:visible')
    await p.fill('.ir-custom [name=from]',yesterday)
    await p.fill('.ir-custom [name=to]',today)
    await p.click('.ir-custom button')
    await ready()
    await p.route('**/api/tasks/insights?*',route=>route.abort(),{times:1})
    await p.click('.ir-tabs [data-tab=tasks]')
    await p.click('[data-retry]')
    await ready()
    await p.reload()
    await ready()
    assert.equal(await p.inputValue(select),'custom')
    assert.equal(await p.inputValue('.ir-custom [name=from]'),yesterday)
    await p.waitForSelector('.ir-tabs [data-tab=tasks][aria-pressed=true]')
    await p.press('.ir-graph input','Home')
    assert.ok((await p.innerText('.ir-reading')).includes(yesterday))
    await p.press('.ir-graph input','End')
    await p.tap('[data-step="-1"]')
    assert.ok((await p.innerText('.ir-reading')).includes(yesterday))
    await p.tap('[data-step="1"]')
    await p.click('.ir-reading [data-drill=completed]')
    await p.waitForSelector('.ir-drill [data-task="'+done.id+'"]')
    await p.click('[data-return]')
    await p.click('[data-drill=list][data-id="'+pending.listId+'"]')
    await p.waitForSelector('.ir-drill [data-task="'+pending.id+'"]')
    await p.click('[data-return]')
    await p.click('[data-drill=priority][data-id="3"]')
    await p.waitForSelector('.ir-drill [data-task="'+pending.id+'"]')
    await p.click('[data-return]')
    await p.selectOption(select,'seven')
    await ready()
    for (const section of ['tasks','overview','focus','habits']) {
      await tab(section)
      for (const width of [320,360,390,412,480,768,1024,1366,1920]) {
        await p.setViewportSize({width,height:820})
        const backgrounds = []
        for (const colorScheme of ['light','dark']) {
          await p.emulateMedia({colorScheme,reducedMotion:'reduce'})
          await p.locator('html[data-theme='+colorScheme+']').waitFor()
          const check = await p.evaluate(()=>({
            overflow:[document.documentElement,...document.querySelectorAll('#tasks,.ir,.ir-report,.ir-group,.ir-bars,.ir-tiles,.ir-tools')].filter(e=>e.scrollWidth>e.clientWidth+1).map(e=>e.className),
            background:getComputedStyle(document.querySelector('#tasks')).backgroundColor,
          }))
          assert.deepEqual(check.overflow,[],[section,width,colorScheme,check.overflow].join(' '))
          backgrounds.push(check.background)
          if (width===320 && colorScheme==='dark' || width===1366 && colorScheme==='light') await capture(section+width)
        }
        assert.notEqual(...backgrounds)
      }
    }
    assert.deepEqual(extra,[])
    await p.setViewportSize({width:360,height:760})
    await verifyHeatRefresh(p,api,instance,today,ready)
    await p.selectOption(select,'seven')
    await ready()
    await p.tap('[data-heat="'+today+'"]')
    await p.tap('.ir-day [data-act="go:habit/'+h.id+'/'+today+'"]')
    await p.waitForSelector('#th-details .th-record[data-th-day="'+today+'"]')
    await p.goto(url+'/#insights')
    await ready()
    await tab('focus')
    await p.tap('[data-hour="0"]')
    assert.match(await p.innerText('.ir-hour-note'),/^0 时/)
    await p.selectOption('.ir-hour-read select','12')
    assert.match(await p.innerText('.ir-hour-note'),/^12 时/)
    await p.tap('.ir-history [data-task="'+pending.id+'"]')
    await p.waitForSelector('#task-focus')
    assert.equal(await p.inputValue('.tk-detail-title [name=title]'),pending.title)
    await api('/batch',{instance,requestId:'report-archive',action:'archive',items:[{id:done.id,version:done.version}]})
    await p.goto(url+'/#stats')
    await p.click('#view [data-act="go:insights"]')
    await ready()
    await tab('tasks')
    await p.click('.ir-report [data-task="'+done.id+'"][data-archived=true]')
    await p.waitForSelector('#task-detail:visible')
    assert.ok((await p.innerText('#task-detail')).includes(done.title))
    assert.deepEqual(errors,[])
    console.log('Insights passed: SQLite deltas, ranges, cancellation, conflict, retry, reload, heatmap swap, archive, 4 sections x 9 widths x 2 themes')
  } finally { await ctx.close() }
}

// 互换同一周的两条真实打卡，热力图颜色、连续记录和达成率都不变，明细必须更新。
async function verifyHeatRefresh(p,api,instance,today,ready) {
  const monday = Date.parse(today)-((new Date(today).getUTCDay()+6)%7+7)*86400000
  const days = [0,2].map(i=>new Date(monday+i*86400000).toISOString().slice(0,10))
  const pair = []
  let seq=0
  const write = body=>api('/habits',{instance,requestId:'audit-report-'+(++seq),...body})
  for (const name of ['entry-A','entry-B']) {
    const result = await write({action:'create',habit:{name,startDate:days[0],goal:{kind:'daily',target:1}}})
    pair.push(result.items.find(t=>t.id===result.id))
  }
  const change = async (i,j,action)=>{
    const {id,version}=pair[i]
    const result=await write({action,id,version,date:days[j],...(action==='set'?{amount:1}:{})})
    pair[i]=result.items.find(t=>t.id===id)
  }
  await change(0,0,'set')
  await change(1,1,'set')
  await p.selectOption('.ir-picker select','lastWeek')
  await ready()
  const crossMonth = days[0].slice(0,7)!==new Date(monday+6*86400000).toISOString().slice(0,7)
  if (crossMonth) await p.click('[data-month="-1"]')
  await p.click('[data-heat="'+days[0]+'"]')
  const dayLink=i=>'.ir-day [data-act="go:habit/'+pair[i].id+'/'+days[0]+'"]'
  await p.waitForSelector(dayLink(0))
  await change(0,0,'cancel')
  await change(1,1,'cancel')
  await change(0,1,'set')
  await change(1,0,'set')
  await p.click('[data-refresh]')
  await ready()
  assert.equal(await p.locator(dayLink(0)).count(),0)
  await p.waitForSelector(dayLink(1))
}

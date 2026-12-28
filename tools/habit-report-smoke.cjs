// node tools/habit-report-smoke.cjs <单程序 exe>
// 仅连接本次启动的随机端口，所有数据通过 Go API 写入独立临时库。
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const {spawn} = require('node:child_process')
const {chromium} = require('playwright')
const root = path.resolve(__dirname,'..')
const habits='tasks/habits', reports='tasks/habit-report', awards='tasks/awards'
const shift=(day,n)=>{
  const d=new Date(day+'T00:00Z')
  d.setUTCDate(d.getUTCDate()+n)
  return d.toISOString().slice(0,10)
}

function start(app) {
  return new Promise((resolve,reject)=>{
    let output=''
    const timer=setTimeout(()=>reject(Error('启动超时')),15000)
    app.once('error',err=>{clearTimeout(timer); reject(err)})
    app.once('close',code=>{clearTimeout(timer); reject(Error('启动失败 '+code+' '+output))})
    app.stderr.setEncoding('utf8')
    app.stderr.on('data',buf=>{
      output+=buf
      const match=output.match(/http:\/\/127\.0\.0\.1:\d+(?=[/\s])/)
      if (match) {clearTimeout(timer); resolve(match[0])}
    })
  })
}

function client(url) {
  let seq=0
  return async (route,body)=>{
    const res=await fetch(url+'/api/'+route,{
      method:body?'POST':'GET',redirect:'error',
      headers:{'X-Daybook':'1',Origin:url,'Content-Type':'application/json'},
      body:body && JSON.stringify({requestId:'report-test-'+(++seq),...body}),
    })
    if (!res.ok) throw Error(route+' '+res.status+' '+(await res.text()).slice(0,160))
    return res.json()
  }
}

async function seed(api) {
  const {instance,habitToday:today}=await api('info')
  assert.equal((await api(habits)).items.length,0,'只允许在空库进行测试')
  const inbox=()=>api(awards+'?'+new URLSearchParams({instance}))
  const report=params=>api(reports+'?'+new URLSearchParams({instance,...params}))
  assert.equal((await inbox()).unread,0)
  const y=Number(today.slice(0,4))
  const from=(y-2)+'-12-30', to=shift(from,4)
  const create=async (name,category,icon,color,recordType,target,unit,startDate)=>{
    const step=unit==='mL'?250:unit==='分钟'?10:1
    const habit={name,category,icon,color,startDate,step,goal:{kind:'daily',recordType,target,unit}}
    const res=await api(habits,{instance,action:'create',detailId:0,habit})
    return res.items.find(h=>h.id===res.id)
  }
  const write=async (h,action,fields)=>{
    const res=await api(habits,{instance,action,detailId:0,id:h.id,version:h.version,...fields})
    h.version=res.items.find(item=>item.id===h.id).version
  }
  const water=await create('每日饮水','健康','glass-water','#328bd9','quantity',2000,'mL',shift(today,-365))
  const read=await create('阅读半小时','成长','book-open','#c57530','duration',30,'分钟',shift(today,-9))
  const run=await create('晨间慢跑','运动','dumbbell','#16906b','duration',20,'分钟',from)
  const yoga=await create('睡前拉伸','运动','moon','#9b63c8','boolean',1,'次',shift(today,-24))
  const quit=await create('坚持无烟','健康','heart-pulse','#cd5275','quit',0,'支',shift(today,-24))
  await write(water,'link',{metric:'water',mode:'sum',validFrom:water.startDate})
  for(let i=0;i<5;i++) await write(run,'check',{date:shift(from,i),amount:20})
  // 饮水联动提供全年点位，另四项控制部分达标、缺口、明确零和未完成。
  for(let i=365;i>=0;i--) {
    const date=shift(today,-i)
    if(i<31 || i%4===0) await api('health',{instance,action:'drink',date,amount:i?1250+(i*7%5)*250:1500})
    if(i<31 && i%5!==2) await write(run,'check',{date,amount:i%4===1?10:20})
    if(i<10 && i!==5) await write(read,'check',{date,amount:30})
    if(i<25 && i%3!==0) await write(yoga,'check',{date,amount:1})
    if(i<25 && i!==12) await write(quit,'confirm',{date})
  }
  const daily=await report({range:'today'})
  assert.deepEqual([daily.summary.planned,daily.summary.done,daily.summary.rate,daily.summary.completion],[5,3,60,75])
  const cross=await report({range:'custom',id:run.id,from,to})
  assert.deepEqual([cross.summary.done,cross.summary.planned,cross.days.length],[5,5,5])
  assert.ok(cross.days.every(day=>day.state==='done'))
  console.log('Real API seed, cross-year days, 60% success and 75% completion passed')
  return {today,from,to,instance,read,water,yoga,run,report,inbox,write}
}

const overflows=[]
async function shot(page,dir,name) {
  await page.evaluate(async()=>{
    await document.fonts.ready
    await new Promise(done=>requestAnimationFrame(()=>requestAnimationFrame(done)))
  })
  await page.screenshot({path:path.join(dir,name+'.png'),animations:'disabled'})
  const bad=await page.evaluate(()=>
    [...document.querySelectorAll('html,#habit-report,.hr-content,.hr-panel,[data-award],[data-hr-item]')]
      .filter(el=>el.offsetWidth && el.scrollWidth>el.clientWidth+1)
      .map(el=>[el.className,el.scrollWidth,el.clientWidth]))
  if (bad.length) overflows.push({name,bad})
}

async function layouts(page,dir,name) {
  for (const [width,height] of [[360,800],[412,915],[1366,900],[390,844]]) {
    await page.setViewportSize({width,height})
    await page.evaluate(()=>window.scrollTo(0,0))
    await shot(page,dir,name+'-'+width)
  }
  const background=()=>page.locator('.hr-panel:not(.hr-awards-top)').first().evaluate(el=>getComputedStyle(el).backgroundColor)
  const light=await background()
  await page.emulateMedia({colorScheme:'dark'})
  await shot(page,dir,name+'-dark-390')
  assert.notEqual(await background(),light,name+' 未切换至深色背景')
  await page.emulateMedia({colorScheme:'light'})
}

async function main() {
  const base=path.join(root,'artifacts')
  fs.mkdirSync(base,{recursive:true})
  const dir=fs.mkdtempSync(path.join(base,'habit-report-'))
  console.log('Habit report artifacts:',dir)
  const exe=path.resolve(process.argv[2] || 'daybook.exe')
  const app=spawn(exe,['-dev','-data',dir,'-port','0'],{cwd:root,windowsHide:true})
  let browser,page
  const errors=[]
  try {
    const url=await start(app)
    const api=client(url)
    browser=await chromium.launch({channel:'msedge',headless:true})
    const context=await browser.newContext({hasTouch:true,viewport:{width:390,height:844},colorScheme:'light'})
    context.setDefaultTimeout(8000)
    await context.route('**/*',route=>{
      const origin=new URL(route.request().url()).origin
      if (origin===url) return route.continue()
      errors.push('Unexpected network request to '+origin)
      return route.abort()
    })
    page=await context.newPage()
    page.on('pageerror',err=>errors.push(err.message))
    await page.goto(url+'/#habit-stats')
    await page.getByText('这段时间没有安排习惯').waitFor()
    assert.equal(await page.locator('.hr-summary .hr-ring b').innerText(),'—')
    for (const [key,message] of [['streak','还没有习惯'],['awards','获得 0 枚勋章'],['habit-notices','今天没有待完成的习惯']]) {
      await page.locator('.hr-nav a[href="#'+key+'"]').click()
      await page.locator('.hr-content:not([aria-busy])').getByText(message).first().waitFor()
    }
    await page.goto('about:blank')
    console.log('Empty summaries, streak, awards and notices passed')
    const data=await seed(api)
    await interactions(page,url,api,data,dir)
    assert.deepEqual(errors,[])
    assert.deepEqual(overflows,[],'页面横向溢出 '+JSON.stringify(overflows))
    assert.equal((await api('info')).habitToday,data.today,'测试跨越午夜，请重新运行')
    console.log('Habit report smoke passed')
  } catch(err) {
    console.error(errors)
    await page?.screenshot({path:path.join(dir,'failure.png')}).catch(()=>{})
    throw err
  } finally {
    try {await browser?.close()} finally {app.kill()}
  }
}

main().catch(err=>{console.error(err);process.exitCode=1})

async function interactions(page,url,api,data,dir) {
  const {today,from,to,instance,read,water,yoga,run,report,inbox,write}=data
  const date=shift(today,-5)
  const day=()=>api(habits+'?view=day&id='+read.id+'&date='+date)
  const medals=async()=>{
    const all=(await inbox()).awards
    assert.equal(new Set(all.map(a=>a.habitId+':'+a.code)).size,all.length,'同一习惯重复发放勋章')
    return Object.fromEntries(all.filter(a=>a.habitId===read.id).map(a=>[a.code,a]))
  }
  async function checkStreak(closed) {
    const {streak}=await report({view:'streak',range:'year',id:read.id})
    assert.deepEqual([streak.current,streak.longest,streak.total],closed?[10,10,10]:[5,5,9])
    const m=await medals()
    assert.equal(m.first.date,shift(today,-9))
    assert.equal(m.streak_3.date,shift(today,-7))
    assert.equal(m.streak_7?.date,closed?shift(today,-3):undefined)
    assert.equal(m.total_10?.date,closed?today:undefined)
    return m
  }
  await checkStreak(false)
  const fill={instance,action:'check',amount:30,date,id:read.id,version:read.version,detailId:0,requestId:'gap-fill'}
  await api(habits,fill)
  await api(habits,fill)
  const corrected=await day()
  assert.equal(corrected.events.length,1)
  read.version=corrected.items[0].version
  const earned=await checkStreak(true)
  const eventId=corrected.events[0].id
  console.log('Missing day, historical correction, replay and earned dates passed')

  const ready=()=>page.locator('#habit-report .hr-content:not([aria-busy])').waitFor()
  const badge=page.locator('.hr-nav [data-hr-badge]')
  const nav=key=>page.locator('.hr-nav a[href="#'+key+'"]')
  const action=key=>page.locator('[data-hr="'+key+'"]')
  const range=page.locator('[data-hr-range]')
  const filter=page.locator('[data-hr-filter]')
  const period=key=>page.locator('[data-period="'+key+'"]')
  const months=page.locator('[data-month]')
  const stats=page.locator('[data-hr-item]')
  async function request(path,doAction,method='GET') {
    const [response]=await Promise.all([
      page.waitForResponse(r=>new URL(r.url()).pathname==='/api/'+path && r.request().method()===method &&
        !new URL(r.url()).searchParams.has('compact')),
      doAction(),
    ])
    assert.ok(response.ok(),path+' '+response.status())
    const result=await response.json()
    assert.equal(result.instance,instance)
    await ready()
    return result
  }
  const change=fn=>request(reports,fn)
  const open=key=>request(awards,()=>nav(key).click())
  const count=async expected=>{
    if (expected) await badge.filter({hasText:new RegExp('^'+expected+'$')}).waitFor()
    else await badge.waitFor({state:'hidden'})
  }
  const initial=await inbox()
  assert.deepEqual(initial.pending.map(p=>p.habitId).sort(),[water.id,yoga.id].sort())
  assert.ok(initial.unread>2)
  await page.goto(url+'/#habit')
  await count(initial.unread)
  await shot(page,dir,'badge-390')
  const origin=await page.evaluate(()=>performance.timeOrigin)
  const first=await change(()=>nav('habit-stats').click())
  await page.route('**/api/tasks/habit-report?**',route=>route.abort('failed'),{times:1})
  await range.selectOption('year')
  await action('retry').waitFor()
  assert.equal(await range.inputValue(),first.range)
  assert.equal((await change(()=>action('retry').click())).range,'year')
  assert.equal(await range.inputValue(),'year')
  const keys=['today','yesterday','week','lastWeek','month','lastMonth','year','lastYear']
  for (const key of keys) {
    const data=key==='today' && first.range===key?first:await change(()=>range.selectOption(key))
    assert.equal(data.range,key)
    assert.equal(await range.inputValue(),key)
    assert.equal(await stats.count(),data.items.length)
    assert.equal(await page.locator('.hr-category').count(),data.categories.length)
    assert.equal(await page.locator('.hr-summary .hr-ring b').innerText(),data.summary.completion+'%')
    assert.equal(await page.locator('.hr-totals b').last().innerText(),data.summary.rate+'%')
    assert.equal(await page.locator('[data-bar]').count(),data.days.length)
    if (key==='today') {
      assert.equal(data.summary.completion,75)
      const method=page.locator('.hr-summary .hr-method')
      await method.locator('summary').click()
      assert.match(await method.innerText(),/不超过上限.*为 0 也要确认，未记录不算达标/)
      await method.locator('summary').click()
      assert.equal(await page.locator('.hr-item .hr-name strong svg').count(),3)
      await page.locator('[data-hr-item="'+water.id+'"]').filter({hasText:'75%'}).waitFor()
    }
    if (key==='month') {
      await layouts(page,dir,'stats')
      const metric=page.locator('[data-hr-metric]')
      const chart=page.locator('.hr-health')
      const select=code=>request('health',()=>metric.selectOption(code))
      await metric.waitFor()
      if (await metric.inputValue()==='weight') await select('water')
      const empty=await select('weight')
      assert.deepEqual([empty.metric,empty.from,empty.to,empty.summary.count],['weight',data.from,data.to,0])
      await chart.locator('.hp-quiet').waitFor()
      const drink=await select('water')
      assert.deepEqual([drink.metric,drink.from,drink.to,drink.summary.latest],['water',data.from,data.to,1500])
      await chart.locator('[data-point]').first().waitFor()
      assert.equal(await chart.locator('[data-point]').count(),drink.summary.days)
      await chart.evaluate(el=>el.scrollIntoView({block:'center'}))
      await shot(page,dir,'trend-390')
    }
  }
  await range.selectOption('custom')
  const form=page.locator('#hr-custom')
  await form.locator('[name=from]').fill(from)
  await form.locator('[name=to]').fill(to)
  const custom=await change(()=>form.locator('button[type=submit]').click())
  assert.deepEqual([custom.from,custom.to,custom.days.length],[from,to,5])
  assert.equal(custom.items.find(h=>h.id===run.id).done,5)
  await shot(page,dir,'cross-year-390')
  console.log('Summary, category and habit rows, eight presets and custom dates passed')

  const calendar=await change(()=>nav('streak').click())
  const annual=calendar.range==='year'?calendar:await change(()=>period('year').click())
  assert.equal(await months.count(),12)
  assert.equal(await page.locator('.hr-year [data-hr-day]').count(),annual.days.length)
  await layouts(page,dir,'streak')
  // 加高视口保留 390px 排版，避免整段截图被固定底栏遮挡。
  await page.setViewportSize({width:390,height:1600})
  await page.locator('.hr-year').screenshot({path:path.join(dir,'year-grid-390.png'),animations:'disabled'})
  await page.setViewportSize({width:390,height:844})
  const last=await change(()=>action('prev').click())
  assert.equal(last.from,(Number(today.slice(0,4))-1)+'-01-01')
  assert.equal(await months.count(),12)
  await page.route('**/api/tasks/habit-report?**',route=>route.abort('failed'),{times:1})
  await filter.selectOption('h:'+run.id)
  await action('retry').waitFor()
  assert.equal(await filter.inputValue(),'all')
  await change(()=>action('retry').click())
  assert.equal(await filter.inputValue(),'h:'+run.id)
  await page.locator('[data-hr-day="'+to+'"][data-state=done]').waitFor()
  await change(()=>filter.selectOption('all'))
  const current=await change(()=>action('next').click())
  assert.equal(current.from,today.slice(0,4)+'-01-01')
  const month=await change(()=>page.locator('[data-month="'+today.slice(0,7)+'-01"]').click())
  assert.equal(month.range,'month')
  const week=await change(()=>period('week').click())
  assert.equal(week.days.length,7)
  assert.ok(week.days.some(d=>d.date===today))
  await change(()=>action('prev').click())
  await change(()=>action('today').click())
  const single=await change(()=>filter.selectOption('h:'+read.id))
  assert.deepEqual(single.items.map(h=>h.id),[read.id])
  for(const key of ['current','longest','total']) {
    assert.equal(single.streak[key],10)
    await page.locator('[data-streak='+key+']').filter({hasText:'10'}).waitFor()
  }
  await page.locator('[data-hr-day="'+today+'"]').click()
  await page.locator('.hr-day-text a[href="#habit/'+read.id+'/'+today+'"]').waitFor()
  await shot(page,dir,'week-390')
  const category=await change(()=>filter.selectOption('c:运动'))
  assert.deepEqual(category.items.map(h=>h.id).sort(),[run.id,yoga.id].sort())
  const all=await change(()=>filter.selectOption('all'))
  assert.equal(all.items.length,5)
  console.log('Annual calendar, previous and next, monthly drill-down, week and filters passed')

  const cards=await open('awards')
  const list=page.locator('[data-award]')
  assert.equal(await list.count(),cards.awards.length)
  const card=page.locator('[data-award="'+earned.streak_7.id+'"]')
  assert.ok((await card.innerText()).includes(earned.streak_7.name))
  assert.ok((await card.innerText()).includes(earned.streak_7.condition))
  assert.ok((await card.locator('time').innerText()).includes(earned.streak_7.date))
  await layouts(page,dir,'awards')
  const notices=await open('habit-notices')
  assert.equal(notices.unread,initial.unread)
  await layouts(page,dir,'notices')
  async function mark(button,expected) {
    const saved=await request(awards,()=>button.click(),'POST')
    assert.equal(saved.unread,expected)
    await count(expected)
    assert.equal((await inbox()).unread,expected)
  }
  const sent=[]
  page.on('request',r=>{
    if (r.url()===url+'/api/'+awards && r.method()==='POST') sent.push(r.postDataJSON())
  })
  await page.route(url+'/api/'+awards,async route=>{
    const saved=await route.fetch()
    assert.ok(saved.ok())
    await route.abort('failed')
  },{times:1})
  await page.locator('[data-read-award="'+earned.streak_7.id+'"]').click()
  await action('retry').waitFor()
  assert.equal((await inbox()).unread,initial.unread-1)
  await mark(action('retry'),initial.unread-1)
  assert.equal(sent.length,2)
  assert.deepEqual(sent[0],sent[1])
  assert.equal((await medals()).streak_7.read,true)
  await mark(page.locator('[data-read-habit="'+water.id+'"]'),initial.unread-2)
  assert.equal((await inbox()).pending.find(p=>p.habitId===water.id).read,true)
  const unread=page.locator('[data-hr-unread]')
  await unread.check()
  assert.equal(await page.locator('.hr-notice').count(),initial.unread-2)
  await mark(action('readAll'),0)
  assert.equal(await page.locator('.hr-notice').count(),0)
  await unread.uncheck()
  assert.equal(await page.locator('.hr-notice[data-unread=false]').count(),initial.pending.length+initial.awards.length)
  assert.equal(await page.evaluate(()=>performance.timeOrigin),origin,'站内切换不应整页重载')
  await request(awards,()=>page.reload())
  await count(0)
  console.log('Award list, unread badge, individual and bulk read across reload passed')

  // 修改导致断签，撤销后重新补录，不能写出第二份勋章或重复未读。
  await write(read,'editEvent',{eventId,date,amount:15})
  await checkStreak(false)
  assert.equal((await day()).items[0].day.completion,0.5)
  await write(read,'revokeEvent',{eventId,date})
  await checkStreak(false)
  assert.equal((await day()).events.length,0)
  await write(read,'check',{date,amount:30})
  const restored=await checkStreak(true)
  for(const key of ['streak_7','total_10']) {
    assert.equal(restored[key].id,earned[key].id)
    assert.equal(restored[key].read,true)
  }
  assert.equal((await inbox()).unread,0)
  await open('awards')
  assert.equal(await card.count(),1)
  console.log('Edited and revoked check-ins, broken streak, re-earned IDs and no duplicate notification passed')
}

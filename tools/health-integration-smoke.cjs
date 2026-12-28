// node tools/health-integration-smoke.cjs <单程序 exe>
// 只连接自己启动的本机服务。所有原始记录来自临时库中的真实同源写入。
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { spawn } = require('node:child_process')
const { chromium } = require('playwright')
const root = path.resolve(__dirname,'..')
const habits = 'tasks/habits'
const shift = (day,n) => {
  const d = new Date(day+'T00:00Z')
  d.setUTCDate(d.getUTCDate()+n)
  return d.toISOString().slice(0,10)
}

function start(app) {
  return new Promise((resolve,reject)=>{
    let output = ''
    const timer = setTimeout(()=>reject(Error('启动超时')),15000)
    app.once('error',err=>{ clearTimeout(timer); reject(err) })
    app.once('close',code=>{ clearTimeout(timer); reject(Error('启动失败 '+code+' '+output)) })
    app.stderr.setEncoding('utf8')
    app.stderr.on('data',buf=>{
      output += buf
      const match = output.match(/http:\/\/127\.0\.0\.1:\d+(?=[/\s])/)
      if (match) { clearTimeout(timer); resolve(match[0]) }
    })
  })
}

function client(url) {
  let seq = 0
  return async (route,body,status=200)=>{
    const result = await fetch(url+'/api/'+route,{
      method:body?'POST':'GET', redirect:'error',
      headers:{'X-Daybook':'1',Origin:url,'Content-Type':'application/json'},
      body:body && JSON.stringify(route==='save'?body:{requestId:'integration-'+(++seq),...body}),
    })
    if (result.status!==status) throw Error(route+' '+result.status+' '+(await result.text()).slice(0,160))
    return result.json()
  }
}

async function seed(api) {
  const {instance,habitToday:today} = await api('info')
  const yesterday=shift(today,-1), startDate=shift(today,-45)
  assert.equal((await api(habits)).items.length,0,'只允许在新建的空库运行')
  const templates = [
    ['water','每日饮水','quantity',2000,'mL',250,'glass-water','#3188db'],
    ['sport','晨间运动','duration',20,'分钟',20,'dumbbell','#189b73'],
    ['weight','每日称重','boolean',1,'次',1,'target','#bd5984'],
    ['bloodPressure','测量血压','boolean',1,'次',1,'heart-pulse','#e97849'],
    ['sleep','规律睡眠','duration',480,'分钟',30,'moon','#8965cc'],
    ['steps','步行','quantity',6000,'步',1000,'footprints','#df8731'],
  ]
  const ids = {}
  for (const [metric,name,recordType,target,unit,step,icon,color] of templates) {
    const habit={name,startDate,step,icon,color,category:'健康',goal:{kind:'daily',recordType,target,unit}}
    const out = await api(habits,{instance,action:'create',detailId:0,habit})
    const id = ids[metric]=out.id
    if (metric==='weight') continue // 留给浏览器配置
    const version = out.items.find(h=>h.id===id).version
    await api(habits,{instance,action:'link',id,version,metric,mode:recordType==='boolean'?'exists':'sum',validFrom:startDate})
  }
  const legacy=[]
  for (const row of [
    {kind:'sport',title:'骑行',amount:35,distance:8,kcal:195,tag:'户外'},
    {kind:'water',title:'喝水',amount:1750},
    {kind:'weight',title:'称重',amount:63.5},
    {kind:'med',title:'用药记录',tag:'一片',done:true},
  ]) {
    const saved=await api('save',{...row,body:'旧版记录',date:yesterday,time:'08:00'})
    const modern=(await api('health?id='+saved.id)).items[0]
    for(const key of ['id','date','time','title','body','tag','done','amount','kcal','distance'])
      assert.equal(modern[key],saved[key],row.kind+' '+key)
    legacy.push(modern)
  }
  for(let i=2;i<=30;i++) {
    const date=shift(today,-i)
    await api('health',{instance,action:'drink',date,amount:1400+(i*7%11)*100})
  }
  for (const [metric,amount,secondary] of [['steps',6500],['bloodPressure',118,78]]) {
    await api('health',{instance,action:'create',metric,amount,secondary,date:yesterday,time:'12:30'})
  }
  await api('health',{instance,action:'drink',date:today,amount:1500})
  await api('health',{instance,action:'create',metric:'bloodPressure',amount:120,date:today,time:'00:00'},400)
  console.log('Legacy records, 30-day history and incomplete blood pressure rejection verified')
  return {instance,today,yesterday,startDate,legacy,ids}
}

const overflows=[]
async function layout(page,dir,name) {
  await page.evaluate(async()=>{
    await document.fonts.ready
    await new Promise(done=>requestAnimationFrame(()=>requestAnimationFrame(done)))
  })
  await page.screenshot({path:path.join(dir,name+'.png'),animations:'disabled'})
  const overflow=await page.evaluate(()=>
    [...document.querySelectorAll('html,#health-page,.hp-content,.hp-chart,#hp-dialog,#th-dialog,#th-details')]
      .filter(el=>el.offsetWidth && el.scrollWidth>el.clientWidth+1)
      .map(el=>[el.id,el.className,el.scrollWidth,el.clientWidth]))
  if (overflow.length) overflows.push({name,overflow})
}

async function main() {
  const artifacts=path.join(root,'artifacts')
  fs.mkdirSync(artifacts,{recursive:true})
  const dir=fs.mkdtempSync(path.join(artifacts,'health-integration-'))
  console.log('Health integration artifacts:',dir)
  const exe=path.resolve(process.argv[2] || 'daybook.exe')
  const app=spawn(exe,['-dev','-data',dir,'-port','0'],{cwd:root,windowsHide:true})
  let browser,context
  const errors=[]
  try {
    const url=await start(app)
    const api=client(url)
    const data=await seed(api)
    browser=await chromium.launch({channel:'msedge',headless:true})
    context=await browser.newContext({hasTouch:true,viewport:{width:390,height:844},colorScheme:'light'})
    context.setDefaultTimeout(8000)
    context.on('page',p=>{
      p.on('pageerror',err=>errors.push(err.message))
      p.on('dialog',d=>d.accept())
    })
    await context.route('**/*',route=>{
      const target=new URL(route.request().url())
      if (target.origin===url) return route.continue()
      errors.push('Unexpected network request to '+target.origin)
      return route.abort()
    })
    await interactions(context,url,api,data,dir)
    assert.deepEqual(errors,[])
    assert.deepEqual(overflows,[],'页面横向溢出 '+JSON.stringify(overflows))
    assert.equal((await api('info')).habitToday,data.today,'测试跨越午夜，请重新运行')
    console.log('Health integration passed')
  } catch(err) {
    console.error(errors)
    for (const [index,page] of (context?.pages()||[]).entries()) {
      await page.screenshot({path:path.join(dir,'failure-'+index+'.png')}).catch(()=>{})
    }
    throw err
  } finally {
    try { await browser?.close() } finally { app.kill() }
  }
}

main().catch(err=>{console.error(err);process.exitCode=1})

async function interactions(context,url,api,{today,yesterday,instance,startDate,ids,legacy},dir) {
  const home=await context.newPage()
  const health=await context.newPage()
  const day=(metric,date=today)=>api(habits+'?view=day&id='+ids[metric]+'&date='+date)
  const summary=(metric,from=today,to=today)=>api('health?view=summary&metric='+metric+'&from='+from+'&to='+to)
  const row=(metric)=>home.locator('[data-th-id="'+ids[metric]+'"]')
  const entry=id=>health.locator('[data-hp-id="'+id+'"]')
  const hp=key=>health.locator('[data-hp="'+key+'"]')
  const dialog=health.locator('#hp-dialog[open]')
  const habitForm=home.locator('#th-dialog[open]')
  const waitHome=()=>home.locator('.th-grid:not([aria-busy])').waitFor()
  const ready=()=>health.locator('#health-page .hp-content:not([aria-busy])').waitFor()
  const waitMetric=metric=>health.waitForResponse(r=>{
    const u=new URL(r.url())
    return u.pathname==='/api/health' && u.searchParams.get('view')==='summary' &&
      u.searchParams.get('metric')===metric && r.ok()
  })
  async function select(metric) {
    const [res]=await Promise.all([waitMetric(metric),health.locator('[data-hp-metric="'+metric+'"]').first().click()])
    await ready()
    return res.json()
  }
  async function write(page,button,action,endpoint='health') {
    const [res]=await Promise.all([
      page.waitForResponse(r=>r.url()===url+'/api/'+endpoint && r.request().method()==='POST'),
      button.click(),
    ])
    const payload=res.request().postDataJSON()
    assert.equal(payload.action,action)
    assert.ok(payload.requestId && payload.instance===instance)
    assert.ok(res.ok(),action+' rejected '+res.status()+' '+(await res.text()).slice(0,150))
    if (page===health) {
      await dialog.waitFor({state:'hidden'})
      await ready()
    } else {
      await habitForm.waitFor({state:'hidden'})
      await waitHome()
    }
    return res.json()
  }
  async function fill(form,values) {
    await form.waitFor()
    for (const [name,value] of Object.entries(values))
      await form.locator('[name="'+name+'"]').fill(String(value))
  }
  async function save(values,id) {
    await (id ? entry(id).locator('[data-hp=edit]') : hp('add')).click()
    await fill(dialog,values)
    return write(health,dialog.locator('.primary'),id?'update':'create')
  }
  async function assertHabit(metric,amount,done,date=today) {
    const result=await day(metric,date)
    const d=result.items[0].day
    assert.deepEqual([d.amount,d.done,result.events.length],[amount,done,0],metric+' '+date)
    if (date===today) {
      await row(metric).locator('.hh-amount').filter({hasText:amount+' / '+d.goal.target}).waitFor()
      await row(metric).locator('progress[value="'+Math.min(amount,d.goal.target)+'"]').waitFor()
      await waitHome()
    }
  }
  async function configure(metric,validFrom,action) {
    await row(metric).locator('[data-th=manage]').click()
    const panel=home.locator('#th-details')
    await panel.locator('[data-th=links]').click()
    await habitForm.waitFor()
    if (action==='link') {
      await habitForm.locator('[name=metric]').selectOption(metric)
      assert.equal(await habitForm.locator('[name=mode]').inputValue(),'exists')
    }
    await fill(habitForm,{validFrom})
    await layout(home,dir,action+'-390')
    await write(home,habitForm.locator('.primary'),action,habits)
    await panel.locator('[data-th=back]').click()
    await panel.waitFor({state:'hidden'})
    await waitHome()
  }

  await home.goto(url+'/#habit')
  await waitHome()
  await configure('weight',startDate,'link')
  assert.equal((await day('weight')).link.mode,'exists')
  await assertHabit('weight',1,true,yesterday)
  await assertHabit('steps',6500,true,yesterday)
  await configure('steps',today,'unlink')
  assert.equal((await day('steps')).link,undefined)
  await assertHabit('steps',6500,true,yesterday)
  console.log('Linked historical weight and unlinked steps without losing earlier records')
  await health.goto(url+'/#health')
  await ready()
  await health.locator('.hp-chart').waitFor()
  const origin=p=>p.evaluate(()=>performance.timeOrigin)
  const firstLoad=await Promise.all([origin(home),origin(health)])
  await assertHabit('water',1500,false)
  // 模拟后端已经记录饮水，但第一次响应丢失。只允许同号原包重放。
  const writes=[]
  health.on('request',r=>{
    if (r.url()===url+'/api/health' && r.method()==='POST') writes.push(r.postDataJSON())
  })
  await health.route(url+'/api/health',async route=>{
    const saved=await route.fetch()
    assert.ok(saved.ok())
    await route.abort('failed')
  },{times:1})
  await hp('drink').click()
  await hp('retry').waitFor()
  assert.equal((await summary('water')).summary.latest,1750)
  const repeated=await write(health,hp('retry'),'drink')
  assert.equal(repeated.replayed,true)
  assert.equal(writes.length,2)
  assert.deepEqual(writes[0],writes[1])
  await assertHabit('water',1750,false)
  const cup=await write(home,row('water').locator('[data-th=check]'),'drink')
  await entry(cup.id).waitFor()
  await assertHabit('water',2000,true)
  await health.locator('.hp-habits a').filter({hasText:'已达标'}).waitFor()
  const total=await summary('water',yesterday)
  assert.deepEqual([total.summary.latest,total.summary.change,total.summary.average,total.summary.days,total.summary.count],
    [2000,250,1875,2,4])
  assert.equal(total.overview.water.amount,2000)
  assert.equal(total.overview.water.count,3)
  const moved=await save({amount:200,date:yesterday,time:'17:00'},cup.id)
  assert.deepEqual(moved.affectedDates,[today,yesterday])
  await assertHabit('water',1750,false)
  await assertHabit('water',1950,false,yesterday)
  const edited=await save({amount:250,date:today,time:'00:00'},cup.id)
  assert.equal(edited.id,cup.id)
  await assertHabit('water',1750,false,yesterday)
  await assertHabit('water',2000,true)
  const deleted=await write(health,entry(cup.id).locator('[data-hp=delete]'),'delete')
  assert.equal(deleted.id,cup.id)
  await entry(cup.id).waitFor({state:'hidden'})
  await assertHabit('water',1750,false)
  const restored=await write(health,hp('undo'),'restore')
  assert.equal(restored.id,cup.id)
  await entry(cup.id).waitFor()
  await assertHabit('water',2000,true)
  assert.equal((await summary('water')).items.length,3)
  console.log('Two tabs, linked 250 mL, lost response, cross-day edit, delete and restore passed')

  await select('sport')
  const sport=await save({amount:20,distance:2.5,kcal:105,body:'晨间慢跑'})
  await assertHabit('sport',20,true)
  const exercise=await summary('sport')
  assert.deepEqual([exercise.overview.sport.amount,exercise.overview.distance.amount,exercise.overview.kcal.amount],[20,2.5,105])
  assert.equal(exercise.items[0].id,sport.id)
  assert.equal((await summary('distance')).items[0].id,sport.id)
  await select('weight')
  const first=await save({amount:62,time:'00:00'})
  await assertHabit('weight',1,true)
  const second=await save({amount:63,time:'00:00'})
  assert.notEqual(first.id,second.id)
  await assertHabit('weight',1,true)
  const weight=await summary('weight')
  assert.deepEqual([weight.summary.count,weight.summary.days,weight.summary.latest,weight.summary.average,
    weight.summary.change,weight.summary.points[0].amount],[2,1,63,62.5,1,62.5])
  await write(health,entry(second.id).locator('[data-hp=delete]'),'delete')
  await assertHabit('weight',1,true)
  await write(health,entry(first.id).locator('[data-hp=delete]'),'delete')
  await assertHabit('weight',0,false)
  await write(health,hp('undo'),'restore')
  await assertHabit('weight',1,true)
  await select('bloodPressure')
  await assertHabit('bloodPressure',0,false)
  await row('bloodPressure').locator('[data-th=check]').click()
  await fill(habitForm,{amount:122,secondary:80})
  await layout(home,dir,'pressure-form-390')
  const pair=await write(home,habitForm.locator('.primary'),'create')
  await entry(pair.id).waitFor()
  await assertHabit('bloodPressure',1,true)
  const {summary:bp}=await summary('bloodPressure',yesterday)
  assert.deepEqual([bp.latest,bp.latestSecondary,bp.change,bp.changeSecondary,bp.average,bp.averageSecondary],
    [122,80,4,2,120,79])
  await layout(health,dir,'blood-pressure-390')
  console.log('Sport source, multiple weigh-ins and paired blood pressure passed')
  await select('sleep')
  const night=await save({date:shift(today,-2),time:'22:30',endDate:yesterday,endTime:'06:30'})
  await entry(night.id).evaluate(el=>el.scrollIntoView({block:'center'}))
  await layout(health,dir,'sleep-390')
  assert.equal(night.item.date,yesterday)
  assert.equal(night.item.amount,(Date.parse(night.item.endAt)-Date.parse(night.item.measuredAt))/60000)
  await assertHabit('sleep',night.item.amount,night.item.amount>=480,yesterday)
  await assertHabit('sleep',0,false,shift(today,-2))
  const changed=await save({endTime:'05:30'},night.id)
  assert.equal(changed.item.amount,night.item.amount-60)
  await assertHabit('sleep',changed.item.amount,changed.item.amount>=480,yesterday)
  await select('steps')
  await save({amount:7500})
  assert.equal((await summary('steps')).overview.steps.amount,7500)
  await assertHabit('steps',0,false)
  await assertHabit('steps',6500,true,yesterday)
  console.log('Overnight sleep, history correction and no linkage after cut-off passed')

  await select('weight')
  await hp('goal').click()
  await dialog.locator('[name=trend]').selectOption('range')
  await fill(dialog,{minimum:58,maximum:65})
  await write(health,dialog.locator('.primary'),'metric')
  const goal=(await summary('weight')).metrics.find(m=>m.code==='weight')
  assert.deepEqual([goal.trend,goal.minimum,goal.maximum],['range',58,65])
  assert.match(await health.locator('.hp-target').innerText(),/58.*65/)
  await select('water')
  await hp('goal').click()
  await fill(dialog,{minimum:2200})
  await write(health,dialog.locator('.primary'),'metric')
  const habitsAfterGoal=await api(habits+'?view=home')
  assert.equal(habitsAfterGoal.home.health.waterGoal,2200)
  assert.equal(habitsAfterGoal.items.find(h=>h.id===ids.water).day.goal.target,2000)
  await assertHabit('water',2000,true)
  async function range(span,from,to) {
    await health.locator('[data-span="'+span+'"]').click()
    if (span==='custom') {
      const form=health.locator('#hp-range')
      await fill(form,{from,to})
      await form.locator('button[type=submit]').click()
    }
    await health.locator('.hp-history').filter({hasText:from+' 至 '+to}).waitFor()
    await ready()
  }
  await health.locator('[data-span=custom]').click()
  for (const [key,from] of [['week',shift(today,-((new Date(today+'T12:00Z').getUTCDay()+6)%7))],['month',today.slice(0,7)+'-01']]) {
    await hp(key).click()
    await ready()
    const period=(await summary('water',from)).summary
    assert.equal(await health.locator('#hp-range [name=from]').inputValue(),from)
    const shown=Number((await health.locator('[data-stat=average]').innerText()).replaceAll(',',''))
    assert.ok(Math.abs(shown-period.average)<0.001)
  }
  await range('30',shift(today,-29),today)
  assert.equal(await health.locator('.hp-chart [data-point]').count(),30)
  await layout(health,dir,'trend-30-390')
  await range('custom',yesterday,today)
  assert.equal(await health.locator('.hp-chart [data-point]').count(),2)
  assert.equal(await health.locator('[data-hp-id]').count(),4)
  for (const [key,expected] of [['latest',2000],['change',250],['average',1875]]) {
    const text=await health.locator('[data-stat='+key+']').innerText()
    assert.equal(Number(text.replaceAll(',','')),expected)
  }
  await range('custom',yesterday,yesterday)
  assert.equal(await health.locator('[data-hp-id]').count(),1)
  const waterCard=health.locator('[data-hp-metric=water]')
  assert.match((await waterCard.innerText()).replaceAll(',',''),/2000/)
  await health.locator('.hp-chart [data-point]').first().click()
  assert.match(await health.locator('.hp-point-info').innerText(),new RegExp(yesterday))
  await range('7',shift(today,-6),today)
  assert.equal(await health.locator('.hp-chart [data-point]').count(),7)
  await health.evaluate(()=>window.scrollTo(0,0))
  for (const [width,height] of [[320,720],[360,800],[390,844],[412,915],[1366,900]]) {
    await health.setViewportSize({width,height})
    await layout(health,dir,'health-'+width)
  }
  await health.setViewportSize({width:390,height:844})
  const background=()=>health.locator('.hp-analysis').evaluate(el=>getComputedStyle(el).backgroundColor)
  const light=await background()
  await health.emulateMedia({colorScheme:'dark'})
  await layout(health,dir,'dark-390')
  assert.notEqual(await background(),light,'深色模式下健康分析卡片背景没有变化')
  await health.emulateMedia({colorScheme:'light'})
  await health.locator('.hp-history').scrollIntoViewIfNeeded()
  await layout(health,dir,'history-390')
  console.log('Range, trend, average, goals and 5 layouts passed')

  const more = health.locator('.hp-more')
  if (!await more.evaluate(el=>el.open)) await more.locator('summary').click()
  await hp('custom').click()
  await fill(dialog,{name:'静坐时长',unit:'分钟'})
  await dialog.locator('[name=aggregation]').selectOption('sum')
  await dialog.locator('[name=trend]').selectOption('higher')
  await fill(dialog,{minimum:30})
  await write(health,dialog.locator('.primary'),'metric')
  const custom=writes.at(-1).definition.code
  assert.ok(custom)
  await health.locator('.hp-history .hp-quiet').waitFor()
  const sitting=await save({amount:15})
  await hp('goal').click()
  await dialog.locator('[name=hide]').check()
  await write(health,dialog.locator('.primary'),'metric')
  const personal=await summary(custom)
  assert.equal(personal.items[0].id,sitting.id)
  assert.equal(personal.summary.latest,15)
  assert.ok(personal.metrics.find(m=>m.code===custom && m.hidden && m.minimum===30))
  assert.equal(await health.locator('.hp-card[data-hp-metric="'+custom+'"]').count(),0)
  await health.locator('.hp-links [data-hp-metric="'+custom+'"]').waitFor()

  await select('med')
  await hp('add').click()
  await fill(dialog,{title:'临时测试药品',tag:'一片',time:'23:59'})
  await dialog.locator('[name=remind]').check()
  assert.equal(await dialog.locator('[name=done]').isChecked(),false)
  const med=await write(health,dialog.locator('.primary'),'create')
  const pending=(await summary('med')).items[0]
  assert.ok(pending.remind && !pending.done)
  await entry(med.id).locator('[data-hp=edit]').click()
  await dialog.locator('[name=done]').check()
  assert.equal(await dialog.locator('[name=remind]').isChecked(),false)
  await write(health,dialog.locator('.primary'),'update')
  const taken=await summary('med')
  assert.ok(taken.items[0].done && !taken.items[0].remind)
  assert.equal(taken.overview.med.amount,1)
  await health.locator('.hp-history a[href="#med"]').click()
  const older=health.locator('.listing')
  await older.getByText('临时测试药品',{exact:false}).first().waitFor()
  await older.locator('.hp-legacy[href="#health/med"]').click()
  await ready()
  await entry(med.id).waitFor()
  assert.deepEqual(await Promise.all([origin(home),origin(health)]),firstLoad,'联动和区间查询不能整页重载')
  for (const old of legacy) {
    const fresh=(await api('health?id='+old.id)).items[0]
    assert.deepEqual(fresh,old)
    const rows=await api('list?kind='+old.kind+'&day='+old.date)
    assert.ok(rows.find(r=>r.id===old.id),'旧入口丢失记录 '+old.kind)
  }
  console.log('Custom hidden goal, medicine reminder, old route and legacy ID preservation passed')

  // 补录跨页后，列表应按页读取，图表统计仍覆盖所选日期全部原件。
  for (let i=0;i<51;i++) {
    await api('health',{instance,action:'create',date:yesterday,time:'09:00',metric:'heartRate',amount:60+i})
  }
  if (!await more.evaluate(el=>el.open)) await more.locator('summary').click()
  await select('heartRate')
  const countRows=()=>health.locator('[data-hp-id]').count()
  assert.equal(await countRows(),50)
  await hp('next').click()
  await ready()
  assert.equal(await countRows(),1)
  assert.equal(await health.locator('[data-stat=average]').innerText(),'85')
  await hp('prev').click()
  await ready()
  assert.equal(await countRows(),50)
  await health.locator('[data-span=custom]').click()
  await health.locator('[data-span="7"]').click()
  await ready()
  await health.locator('#hp-range').waitFor({state:'hidden'})

  // 编辑期间另一客户端先保存，旧版本必须被拒绝，不能自动覆盖。
  const item=(await summary('heartRate',yesterday)).items[0]
  await entry(item.id).locator('[data-hp=edit]').click()
  await fill(dialog,{amount:88})
  await api('health',{instance,action:'update',id:item.id,version:item.version,metric:'heartRate',amount:81})
  const before=writes.length
  const [conflict]=await Promise.all([health.waitForResponse(r=>r.url()===url+'/api/health' && r.status()===409),
    dialog.locator('.primary').click()])
  assert.equal(conflict.request().postDataJSON().version,item.version)
  await dialog.locator('.primary:disabled').waitFor()
  await dialog.locator('.hp-footer [data-hp=close]').click()
  await ready()
  assert.equal((await api('health?id='+item.id)).items[0].amount,81)
  assert.equal(writes.length,before+1)
  await select('water')
  await health.route('**/api/health?view=summary*',route=>route.abort('failed'),{times:1})
  await hp('drink').click()
  await hp('retry').waitFor()
  assert.match(await health.locator('.hp-status').innerText(),/已保存/)
  await hp('retry').click()
  await ready()
  assert.equal(writes.length,before+2)
  assert.equal((await summary('water')).overview.water.amount,2250)
  await assertHabit('water',2250,true)
  // 任一标签都可能取得同步锁。监听整个上下文并核对服务端，不能依赖某一页先刷新。
  const outbox=health.locator('#health-page .hh-outbox')
  async function reconnect(action) {
    const [res]=await Promise.all([
      context.waitForEvent('response',{predicate:r=>r.url()===url+'/api/health' && r.request().method()==='POST'}),
      context.setOffline(false),
    ])
    const body=res.request().postDataJSON()
    assert.equal(body.action,action)
    assert.ok(body.requestId && body.instance===instance)
    assert.equal(res.status(),200)
    await outbox.waitFor({state:'hidden'})
    return res.json()
  }
  await context.setOffline(true)
  await health.locator('.hp-status').filter({hasText:'网络已断开'}).waitFor()
  await health.waitForTimeout(600) // 避开上次快捷打卡的防连点窗口
  await hp('drink').click()
  await outbox.filter({hasText:'+250'}).waitFor()
  assert.equal(writes.length,before+2)
  assert.equal((await summary('water')).overview.water.amount,2250)
  const synced=await reconnect('drink')
  await entry(synced.id).waitFor()
  await assertHabit('water',2500,true)
  assert.equal((await summary('water')).overview.water.amount,2500)

  await select('sport')
  await context.setOffline(true)
  await hp('add').click()
  await fill(dialog,{amount:15,distance:1.5,kcal:85,body:'离线慢跑'})
  await dialog.locator('.primary').click()
  await dialog.waitFor({state:'hidden'})
  await outbox.filter({hasText:'新增'}).waitFor()
  assert.equal((await summary('sport')).overview.sport.amount,20)
  const workout=await reconnect('create')
  await entry(workout.id).waitFor()
  const result=await summary('sport')
  assert.equal(result.items.length,2)
  assert.equal(result.items.find(r=>r.id===workout.id).body,'离线慢跑')
  assert.deepEqual([result.overview.sport.amount,result.overview.distance.amount,result.overview.kcal.amount],[35,4,190])
  await assertHabit('sport',35,true)

  // 离线编辑不能在恢复后以新版本重试，放弃冲突也不得修改另一客户端的值。
  const original=result.items.find(r=>r.id===workout.id)
  await context.setOffline(true)
  await entry(original.id).locator('[data-hp=edit]').click()
  await fill(dialog,{amount:16})
  await dialog.locator('.primary').click()
  await dialog.waitFor({state:'hidden'})
  await outbox.filter({hasText:'修改'}).waitFor()
  await api('health',{instance,action:'update',metric:'sport',id:original.id,version:original.version,amount:17})
  const [stale]=await Promise.all([
    context.waitForEvent('response',{predicate:r=>r.url()===url+'/api/health' && r.status()===409}),
    context.setOffline(false),
  ])
  const packet=stale.request().postDataJSON()
  assert.deepEqual([packet.action,packet.id,packet.version,packet.amount],['update',original.id,original.version,16])
  await outbox.filter({hasText:'版本冲突'}).waitFor()
  await outbox.locator('[data-discard]').click()
  await outbox.waitFor({state:'hidden'})
  assert.equal((await api('health?id='+original.id)).items[0].amount,17)
  await assertHabit('sport',37,true)
  console.log('Pagination, conflict without overwrite, GET-only recovery, offline drink, workout sync and stale edit passed')

  await ready()
  const removed=await write(health,entry(original.id).locator('[data-hp=delete]'),'delete')
  await entry(original.id).waitFor({state:'hidden'})
  await assertHabit('sport',20,true)
  await ready()
  await context.setOffline(true)
  await hp('undo').click()
  await outbox.filter({hasText:'恢复'}).waitFor()
  await assertHabit('sport',20,true)
  const undo=await reconnect('restore')
  assert.equal(undo.id,removed.id)
  await entry(original.id).waitFor()
  await assertHabit('sport',37,true)
  await ready()
  await context.setOffline(true)
  await entry(original.id).locator('[data-hp=delete]').click()
  await outbox.filter({hasText:'删除'}).waitFor()
  await assertHabit('sport',37,true)
  const drop=await reconnect('delete')
  assert.equal(drop.id,original.id)
  await entry(original.id).waitFor({state:'hidden'})
  await assertHabit('sport',20,true)
  assert.equal((await summary('sport')).overview.sport.amount,20)
  console.log('Offline restore and delete preserved measurement ID and linked totals')
}

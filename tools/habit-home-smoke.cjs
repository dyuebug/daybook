// node tools/habit-home-smoke.cjs <单程序 exe> [--shots]
// 用 -dev 读取当前工作区页面。只向本次启动的随机端口写测试记录。
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const root = path.resolve(__dirname, '..')
const artifacts = path.join(root, 'artifacts')
const shotsOnly = process.argv.includes('--shots')
const exe = path.resolve(process.argv.slice(2).find(v => !v.startsWith('--')) || 'daybook.exe')
const habits = 'tasks/habits'
const shift = (day, n) => {
  const d = new Date(day+'T00:00:00Z')
  d.setUTCDate(d.getUTCDate()+n)
  return d.toISOString().slice(0,10)
}

function start(app) {
  return new Promise((resolve,reject) => {
    let output = ''
    const timer = setTimeout(() => reject(Error('启动超时')),15000)
    app.once('error',err => { clearTimeout(timer); reject(err) })
    app.once('close',code => { clearTimeout(timer); reject(Error('启动失败 '+code+' '+output)) })
    app.stderr.setEncoding('utf8')
    app.stderr.on('data',buf => {
      output += buf
      const match = output.match(/http:\/\/127\.0\.0\.1:\d+(?=[/\s])/)
      if (match) { clearTimeout(timer); resolve(match[0]) }
    })
  })
}

function client(url) {
  let seq = 0
  return async (route,body) => {
    const res = await fetch(url+'/api/'+route,{
      method:body?'POST':'GET', headers:{'X-Daybook':'1',Origin:url,'Content-Type':'application/json'},
      body:body ? JSON.stringify({requestId:'home-test-'+(++seq),...body}) : undefined,
    })
    if (!res.ok) throw Error(route+' '+res.status+' '+(await res.text()).slice(0,160))
    return res.json()
  }
}

async function seed(api) {
  const {instance,habitToday:today} = await api('info')
  const startDate = shift(today,-168)
  const definitions = [
    ['每天喝水','glass-water','#3188db','健康','quantity',2000,'mL',250],
    ['每日阅读','book-open','#ed8545','学习','quantity',30,'页',10],
    ['坚持运动','dumbbell','#189b73','运动','duration',30,'分钟',10],
    ['早点睡觉','moon','#8965cc','作息','boolean',1,'次',1],
    ['远离香烟','heart-pulse','#cc5577','健康','quit',0,'支',1],
  ]
  const list = []
  for (const [name,icon,color,category,recordType,target,unit,step] of definitions) {
    const habit = {name,icon,color,category,startDate,step,goal:{kind:'daily',target,recordType,unit}}
    const out = await api(habits,{instance,detailId:0,action:'create',habit})
    list.push(out.items.find(h => h.id===out.id))
  }
  const [water,reading] = list
  await api(habits,{instance,detailId:0,id:water.id,version:water.version,action:'link',metric:'water',mode:'sum',validFrom:startDate})
  // 各习惯独立串行写入，固定输入使布局和撤销结果可复查。浏览器不拦截或替换读取数据。
  await Promise.all(list.map(async (habit,i) => {
    let {id,version} = habit
    let seed = 1337+i*97
    const next = () => (seed = seed*16807%2147483647)/2147483647
    for (let n=168; n>=0; n--) {
      const date = shift(today,-n)
      const coverage = [0.87,0.75,0.62,0.67,0.91][i]
      if (n>1 && next() > coverage-(n>90?0.18:0)) continue
      let amount = [250*(2+Math.floor(next()*8)),5*(1+Math.floor(next()*9)),10*(1+Math.floor(next()*5)),1,next()<0.87?0:1][i]
      if (n>0 && n<=[7,4,3,1,12][i]) amount = habit.goal.target
      if (n===0) amount = [1750,20,35,null,0][i]
      if (amount===null) continue
      if (i===0) {
        await api('health',{instance,action:'drink',date,amount})
      } else {
        const out = await api(habits,{instance,detailId:0,id,version,date,amount,action:amount?'check':'confirm'})
        version = out.items.find(h => h.id===id).version
      }
    }
  }))
  const end = new Date()
  end.setSeconds(0,0)
  if (end.getHours()>=8) end.setHours(7,15)
  const iso = d => d.toISOString().replace('.000Z','Z')
  for (const [metric,amount] of [['steps',6842],['weight',62.5],['sport',35]]) {
    await api('health',{instance,action:'create',metric,amount,measuredAt:iso(end)})
  }
  await api('health',{instance,action:'create',metric:'sleep',measuredAt:iso(new Date(end-445*60000)),endAt:iso(end)})
  const data = await api(habits)
  assert.equal(data.today,today,'测试跨越午夜，请重新启动测试')
  assert.equal(data.items.filter(h => h.day.done).length,2)
  assert.equal(data.items.find(h=>h.id===water.id).day.amount,1750)
  return {water:water.id,reading:reading.id,binary:list[3].id,quit:list[4].id,today,instance}
}

async function layout(page,name,dir) {
  await page.evaluate(async () => {
    await document.fonts.ready
    await new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done)))
  })
  const overflows = await page.evaluate(() =>
    [...document.querySelectorAll('html,#tasks,.th-habits,.th-list,.hh-hero,.hh-health,[data-th-id],#th-details,#th-dialog')]
      .filter(el=>el.offsetWidth && el.scrollWidth>el.clientWidth+1)
      .map(el=>[el.id,el.className,el.scrollWidth,el.clientWidth]))
  await page.screenshot({path:path.join(dir,name+'.png'),animations:'disabled'})
  assert.deepEqual(overflows,[],name+' 出现水平溢出 '+JSON.stringify(overflows))
}

async function interactions(page,api,{water,reading,binary,quit,today,instance},dir) {
  const row = id => page.locator('[data-th-id="'+id+'"]')
  const action = (id,key) => row(id).locator('[data-th="'+key+'"]').first()
  const cell = (id,date) => row(id).locator('[data-heat-date="'+date+'"]')
  const status = page.locator('.th-status')
  const panel = page.locator('#th-details')
  const ready = () => page.locator('.th-grid:not([aria-busy])').waitFor()
  const snapshot = () => api(habits+'?view=home')
  const waterRecords = async () => (await api('health?metric=water&from='+today+'&to='+today)).items
  const summary = async (done,amount) => {
    await page.waitForFunction(rate => document.querySelector('.hh-hero')?.innerText.replace(/\s/g,'').includes(rate+'%'),done*20)
    await ready()
    const greeting = (await page.locator('.hh-hero').innerText()).replace(/\s/g,'')
    assert.ok(greeting.includes('已完成'+done+'项') && greeting.includes('还剩'+(5-done)+'项'), greeting)
    assert.ok((await page.locator('.hh-health').innerText()).replace(/\s/g,'').includes(amount+'mL'))
    const {home} = await snapshot()
    assert.deepEqual([home.done,home.planned,home.remaining,home.rate,home.health.water],[done,5,5-done,done*20,amount])
    assert.equal(home.cards[water].days.find(d=>d.date===today).amount,amount)
  }
  const checkReading = async (date,amount,count) => {
    const result = await api(habits+'?view=day&id='+reading+'&date='+date)
    assert.equal(result.items[0].day.amount,amount)
    assert.equal(result.events.length,count)
  }
  const {home} = await snapshot()
  assert.deepEqual([home.health.steps,home.health.weight,home.health.sleep],[6842,62.5,445])
  assert.equal(home.cards[reading].days.length,24*7)
  await summary(2,1750)
  const filter = name => page.locator('[data-filter="'+name+'"]').tap()
  await filter('pending')
  assert.equal(await page.locator('[data-th-id]').count(),3)
  await filter('done')
  assert.equal(await page.locator('[data-th-id]').count(),2)
  await filter('all')
  await page.selectOption('#hh-category',':学习')
  assert.equal(await page.locator('[data-th-id]').count(),1)
  await page.selectOption('#hh-category','')
  await cell(reading,today).waitFor()
  const dates = await row(reading).locator('[data-heat-date]').evaluateAll(nodes => nodes.map(n => n.dataset.heatDate))
  assert.ok(dates.length>=12*7 && dates.length<=24*7)
  assert.equal(new Set(dates).size,dates.length)
  const sunday = page.locator('#hh-sunday')
  await page.locator('.hh-key summary').click()
  await sunday.check()
  await cell(reading,today).scrollIntoViewIfNeeded()
  assert.equal(await cell(reading,today).evaluate(el=>[...el.parentElement.children].indexOf(el)%7),new Date(today+'T00:00Z').getUTCDay())
  await sunday.uncheck()
  await page.locator('.hh-key summary').click()
  await page.locator('.hh-hero').scrollIntoViewIfNeeded()
  const firstReading = await row(reading).elementHandle()
  const startTime = await page.evaluate(()=>performance.timeOrigin)
  const original = await waterRecords()
  assert.deepEqual(original.map(i=>i.amount),[1750])
  const healthBefore = await page.locator('.hh-health').innerText()
  const waterBefore = await cell(water,today).getAttribute('aria-label')
  const waterWrites=[]
  const trackDrink=r=>{
    if (r.method()==='POST' && r.url().endsWith('/api/health')) waterWrites.push(r.postDataJSON())
  }
  page.on('request',trackDrink)
  await action(water,'check').tap()
  await action(water,'check').evaluate(button=>button.click())
  await summary(3,2000)
  assert.ok(await firstReading.evaluate(el=>el.isConnected),'写入饮水不能替换阅读卡片')
  assert.notEqual(await page.locator('.hh-health').innerText(),healthBefore)
  assert.notEqual(await cell(water,today).getAttribute('aria-label'),waterBefore)
  const afterWater = await waterRecords()
  page.off('request',trackDrink)
  assert.equal(waterWrites.length,1,'连续点击不能重复提交')
  assert.deepEqual(afterWater.map(i=>i.amount).sort((a,b)=>a-b),[250,1750])
  await page.locator('#task-toast').waitFor({state:'hidden'})
  await layout(page,'water-added-390',dir)

  // 模拟后端已成功写入但响应丢失，重试必须沿用原包，不能多记一笔。
  const writes = []
  page.on('request',r => {
    if (r.method()==='POST' && r.url().endsWith('/api/'+habits)) writes.push(r.postDataJSON())
  })
  await page.route('**/api/'+habits,async route => {
    const real = await route.fetch()
    assert.ok(real.ok())
    await route.abort('failed')
  },{times:1})
  const before = await cell(reading,today).getAttribute('aria-label')
  await action(reading,'check').tap()
  const retry = status.locator('[data-th=retry]')
  await retry.waitFor()
  assert.equal(await cell(reading,today).getAttribute('aria-label'),before)
  await checkReading(today,30,2)
  await retry.tap()
  await summary(4,2000)
  assert.equal(writes.length,2)
  assert.deepEqual(writes[0],writes[1])
  assert.notEqual(await cell(reading,today).getAttribute('aria-label'),before)
  await checkReading(today,30,2)
  await action(reading,'undo').tap()
  await summary(3,2000)
  await checkReading(today,20,1)
  assert.equal(await cell(reading,today).getAttribute('aria-label'),before)

  // 从热力图方格进入昨天，修改后核对目标日期，不允许意外改动今天。
  const yesterday = shift(today,-1)
  await cell(reading,yesterday).tap()
  await panel.waitFor()
  await ready()
  assert.equal(await page.locator('#th-date').inputValue(),yesterday)
  await page.locator('#task-toast').waitFor({state:'hidden'})
  await layout(page,'history-390',dir)
  await panel.locator('[data-th=entry]').first().tap()
  await page.fill('#th-dialog [name=amount]','18')
  await page.click('#th-dialog .primary')
  await page.locator('#th-dialog').waitFor({state:'hidden'})
  await ready()
  await checkReading(yesterday,18,2)
  await checkReading(today,20,1)
  await panel.locator('[data-th=back]').tap()
  await panel.waitFor({state:'hidden'})
  await ready()
  assert.equal(await page.locator('#th-date').inputValue(),today)
  await summary(3,2000)
  assert.equal(await page.evaluate(()=>document.activeElement.dataset.heatDate),yesterday)

  // 关联习惯先选中刚刚增加的一杯，保留原有的健康记录。
  const openWater = page.waitForResponse(r=>r.url().includes('/api/health?') && r.url().includes('metric=water'))
  await action(water,'undo').tap()
  await page.locator('#th-dialog[open] .th-measure').waitFor()
  const fresh = await (await openWater).json()
  assert.match(fresh.clock,/^\d{2}:\d{2}$/)
  assert.equal(await page.inputValue('#th-dialog [name=time]'),fresh.clock)
  await layout(page,'health-390',dir)
  const cup = afterWater.find(i=>i.amount===250)
  await page.locator('[data-measure=delete][data-record-id="'+cup.id+'"]').tap()
  await ready()
  if (await panel.isVisible()) await panel.locator('[data-th=back]').tap()
  await summary(2,1750)
  assert.deepEqual(await waterRecords(),original)
  assert.equal(await page.evaluate(()=>performance.timeOrigin),startTime,'打卡和历史编辑不应整页重载')

  // 键盘打开指定日，编辑一笔后撤销，之前的数量应恢复。
  const slot = cell(reading,today)
  await slot.focus()
  await slot.press('ArrowLeft')
  const weekAgo = shift(today,-7)
  assert.equal(await page.evaluate(()=>document.activeElement.dataset.heatDate),weekAgo)
  await page.keyboard.press('Enter')
  await panel.waitFor()
  await ready()
  assert.equal(await page.locator('#th-date').inputValue(),weekAgo)
  await panel.locator('[data-th=back]').tap()
  await panel.waitFor({state:'hidden'})
  await ready()
  await cell(reading,yesterday).tap()
  await panel.waitFor()
  await panel.locator('[data-th=editEvent]').last().tap()
  await page.fill('#th-dialog [name=amount]','21')
  await page.click('#th-dialog .primary')
  await page.locator('#th-dialog').waitFor({state:'hidden'})
  await ready()
  await checkReading(yesterday,21,2)
  await panel.locator('[data-th=revokeEvent]').last().tap()
  await ready()
  await checkReading(yesterday,30,1)
  await panel.locator('[data-th=back]').tap()
  await panel.waitFor({state:'hidden'})
  await ready()

  // 有效零与未打卡不同，布尔习惯再次点击不得累加。
  await action(quit,'undo').tap()
  await summary(1,1750)
  await action(quit,'confirm').tap()
  await summary(2,1750)
  assert.match(await row(quit).innerText(),/已确认 0/)
  await action(quit,'review').tap()
  const amount = page.locator('#th-dialog [name=amount]')
  assert.equal(await amount.inputValue(),'0')
  await page.selectOption('#th-dialog [name=action]','check')
  assert.equal(await amount.inputValue(),'1')
  assert.ok(Number(await amount.getAttribute('min'))>0)
  await page.selectOption('#th-dialog [name=action]','set')
  assert.equal(await amount.inputValue(),'0')
  await page.fill('#th-dialog [name=note]','今天没有吸烟')
  await page.click('#th-dialog .primary')
  await page.locator('#th-dialog').waitFor({state:'hidden'})
  await summary(2,1750)
  const quitResult = await api(habits+'?view=day&id='+quit+'&date='+today)
  const quitDay = quitResult.items[0].day
  assert.deepEqual([quitDay.amount,quitDay.done,quitDay.note],[0,true,'今天没有吸烟'])
  assert.deepEqual(quitResult.events.map(e=>e.action),['confirm'])
  await action(quit,'undo').tap()
  await summary(1,1750)
  await action(quit,'confirm').tap()
  await summary(2,1750)
  await action(binary,'check').tap()
  await summary(3,1750)
  await action(binary,'review').tap()
  await page.click('#th-dialog .primary')
  await page.locator('#th-dialog').waitFor({state:'hidden'})
  assert.equal((await api(habits+'?view=day&id='+binary)).events.length,1)
  await action(binary,'undo').tap()
  await summary(2,1750)

  // 另一端先写，原页面请求必须冲突，刷新后只显示另一端的记录。
  const target = (await snapshot()).items.find(h=>h.id===reading)
  await api(habits,{instance,id:reading,action:'check',date:today,version:target.version,amount:2})
  const count = writes.length
  const response = page.waitForResponse(r=>r.url().endsWith('/api/'+habits) && r.request().method()==='POST')
  await action(reading,'check').tap()
  assert.equal((await response).status(),409)
  await retry.waitFor()
  assert.equal(await cell(reading,today).getAttribute('aria-label'),before)
  await retry.tap()
  await ready()
  assert.equal(writes.length,count+1)
  await checkReading(today,22,2)
  assert.match(await cell(reading,today).getAttribute('aria-label'),/22页/)
  await action(reading,'undo').tap()
  await ready()
  await checkReading(today,20,1)

  // 若健康原件已经提交，仅重读首页，不能再次写入。
  let posts = 0
  page.on('request',r=>{ if (r.method()==='POST' && r.url().endsWith('/api/health')) posts++ })
  await page.route('**/api/tasks/habits?*',route=>route.abort(),{times:1})
  await action(water,'check').tap()
  await retry.waitFor()
  assert.match(await status.innerText(),/已保存/)
  await retry.tap()
  await summary(3,2000)
  assert.equal(posts,1)
  await action(water,'undo').tap()
  const latest = (await waterRecords()).find(i=>i.amount===250)
  await page.locator('#th-dialog[open] [data-measure=delete][data-record-id="'+latest.id+'"]').tap()
  await ready()
  await summary(2,1750)
  assert.deepEqual(await waterRecords(),original)
  await page.context().setOffline(true)
  try {
    await page.waitForFunction(()=>!navigator.onLine)
    if (!await status.isVisible()) await action(reading,'check').tap()
    await status.waitFor()
    await ready()
    await page.locator('#task-toast').waitFor({state:'hidden'})
    await layout(page,'offline-390',dir)
    await checkReading(today,20,1)
    assert.equal(await cell(reading,today).getAttribute('aria-label'),before)
  } finally {
    await page.context().setOffline(false)
  }
  await status.waitFor({state:'hidden'})
  await ready()
  await page.click('#th-add')
  await page.fill('#th-dialog [name=name]','睡前拉伸')
  await page.fill('#th-dialog [name=startDate]',shift(today,-21))
  await page.selectOption('#th-dialog [name=recordType]','duration')
  await page.selectOption('#th-dialog [name=kind]','weekly')
  await page.fill('#th-dialog [name=target]','75')
  await layout(page,'add-390',dir)
  await page.click('#th-dialog .primary')
  await page.locator('#th-dialog').waitFor({state:'hidden'})
  await ready()
  const added = (await snapshot()).items.find(h=>h.name==='睡前拉伸')
  assert.ok(added)
  await row(added.id).scrollIntoViewIfNeeded()
  await cell(added.id,today).waitFor()
  await layout(page,'new-390',dir)
  await action(added.id,'manage').tap()
  await panel.waitFor()
  assert.match(await panel.locator('.th-metrics').innerText(),/0 \/ 75分钟/)
  await panel.locator('[data-th=pause]').tap()
  await panel.locator('[data-th=resume]').waitFor()
  await ready()
  assert.equal((await snapshot()).items.find(h=>h.id===added.id).paused,true)
  await panel.locator('[data-th=resume]').tap()
  await panel.locator('[data-th=pause]').waitFor()
  await ready()
  assert.equal((await snapshot()).items.find(h=>h.id===added.id).paused,false)
  // 下周起才允许小数。编辑表单采用新目标，当前周仍使用兼容的整数步长。
  await panel.locator('[data-th=edit]').tap()
  await page.selectOption('#th-dialog [name=kind]','daily')
  await page.fill('#th-dialog [name=step]','0.5')
  await page.click('#th-dialog .primary')
  await page.locator('#th-dialog').waitFor({state:'hidden'})
  await ready()
  await panel.locator('[data-th=entry]').tap()
  assert.equal(await amount.inputValue(),'1')
  await page.locator('#th-dialog [data-th=close]').first().tap()
  await panel.locator('[data-th=back]').tap()
  await panel.waitFor({state:'hidden'})
  assert.match(await action(added.id,'check').innerText(),/1 分钟/)
  await action(added.id,'check').tap()
  await ready()
  const revised = (await snapshot()).items.find(h=>h.id===added.id)
  assert.deepEqual([revised.step,revised.day.step,revised.day.amount],[0.5,1,1])
  // 选取上周同月的相邻两天，整周达标不能把没有贡献的日期标为达标。
  const monday = shift(today,-7-(new Date(today+'T00:00:00Z').getUTCDay()+6)%7)
  const logged = monday.slice(0,7)===shift(monday,1).slice(0,7) ? monday : shift(monday,1)
  const blank = shift(logged,1)
  await api(habits,{instance,action:'check',id:added.id,version:revised.version,date:logged,amount:75})
  await cell(added.id,logged).tap()
  await panel.waitFor()
  await ready()
  assert.match(await panel.locator('.th-metrics').innerText(),/75 \/ 75分钟/)
  const calendarLabel = date => panel.locator('.th-days [data-th-day="'+date+'"]').getAttribute('aria-label')
  assert.equal(await calendarLabel(blank),blank+' 未记录')
  assert.equal(await calendarLabel(logged),logged+' 本周贡献 75分钟')
  await panel.locator('[data-th=back]').tap()
  await panel.waitFor({state:'hidden'})
  await page.click('#th-add')
  await page.selectOption('#th-dialog [name=preset]','0')
  await page.fill('#th-dialog [name=name]','按星期喝水')
  await page.fill('#th-dialog [name=startDate]',shift(today,-15))
  await page.selectOption('#th-dialog [name=kind]','weekdays')
  await page.click('#th-dialog .primary')
  await page.locator('#th-dialog').waitFor({state:'hidden'})
  const scheduled=(await snapshot()).items.find(h=>h.name==='按星期喝水')
  assert.deepEqual([scheduled.goal.target,scheduled.step,scheduled.goal.unit],[2000,250,'mL'])
  for (let i=1;i<=7;i++) {
    const date=shift(today,-i)
    const weekend=[0,6].includes(new Date(date+'T00:00Z').getUTCDay())
    assert.equal(await cell(scheduled.id,date).getAttribute('data-cell'),weekend?'non_plan':'unrecorded')
    assert.equal(await cell(scheduled.id,date).getAttribute('aria-label'),date+(weekend?' 休息':' 未记录'))
  }
  console.log('PASS 模板保存、指定星期计划与休息日热力图')
  console.log('Keyboard, event edit, zero goal, boolean, conflict, saved response recovery and management passed')
  console.log('Linked water, summary, heat map, lost response retry, undo, history and offline passed')
}

async function main() {
  fs.mkdirSync(artifacts,{recursive:true})
  const dir = fs.mkdtempSync(path.join(artifacts,'habit-home-'))
  console.log('Habit home artifacts:',dir)
  const app = spawn(exe,['-dev','-data',dir,'-port','0'],{cwd:root,windowsHide:true})
  let browser, page
  const errors = []
  try {
    const url = await start(app)
    const api = client(url)
    browser = await chromium.launch({channel:'msedge',headless:true})
    page = await browser.newPage({hasTouch:true,viewport:{width:390,height:844},colorScheme:'light'})
    page.setDefaultTimeout(8000)
    page.on('pageerror',err => errors.push(err.message))
    page.on('dialog',d=>d.accept())
    let release
    const gate = new Promise(resolve=>{ release = resolve })
    await page.route('**/api/'+habits+'?*',async route=>{ await gate; await route.continue() },{times:1})
    try {
      await page.goto(url+'/#habit',{waitUntil:'domcontentloaded'})
      await page.locator('.th-grid[aria-busy=true]').waitFor({state:'attached'})
      await page.locator('.th-status').waitFor()
      assert.equal(await page.locator('.hh-empty:visible').count(),0)
      await layout(page,'loading-390',dir)
    } finally {
      release()
    }
    await page.locator('.hh-empty').waitFor()
    assert.equal(await page.locator('[data-th-id]').count(),0)
    await layout(page,'empty-390',dir)
    await page.click('#th-add')
    const preset=page.locator('#th-dialog [name=preset]')
    const values=()=>page.locator('#th-dialog form').evaluate(form=>
      ['category','name','recordType','target','step','unit','direction'].map(k=>form.elements[k].value))
    assert.equal(await preset.locator('option').count(),12)
    for (let i=0;i<11;i++) {
      await preset.selectOption(String(i))
      assert.ok(await page.locator('#th-dialog form').evaluate(form=>form.checkValidity()))
      assert.equal((await values()).slice(0,2).join(' · '),await preset.locator('option:checked').innerText())
    }
    assert.deepEqual(await values(),['戒除坏习惯','戒烟','quit','0','1','支','quit'])
    await preset.selectOption('0')
    assert.deepEqual(await values(),['健康','每天喝水','quantity','2000','250','mL','build'])
    await page.setViewportSize({width:320,height:568})
    await layout(page,'template-320',dir)
    await page.setViewportSize({width:390,height:844})
    await preset.selectOption('')
    assert.deepEqual(await values(),['','','boolean','1','1','次','build'])
    await page.locator('#th-dialog [data-th=close]').first().click()
    await page.locator('#th-dialog').waitFor({state:'hidden'})
    assert.equal((await api(habits)).items.length,0)
    console.log('PASS 模板预填、切换自定义和取消不创建记录')
    const ids = await seed(api)
    await page.reload()
    await page.locator('[data-th-id="'+ids.water+'"]').waitFor()
    await page.locator('.hh-hero').waitFor()
    await page.locator('.hh-health').waitFor()
    await page.locator('[data-heat-date="'+ids.today+'"]').first().waitFor()
    console.log('Initial page',await page.evaluate(()=>({
      cards:document.querySelectorAll('.hh-card').length, cells:document.querySelectorAll('[data-heat-date]').length,
      nodes:document.querySelectorAll('.th-habits *').length,
      reads:performance.getEntriesByType('resource').filter(r=>r.name.includes('/api/tasks/habits?')).map(r=>[r.decodedBodySize,Math.round(r.duration)]),
    })))
    for (const [width,height] of [[320,720],[360,800],[390,844],[412,915],[1366,900]]) {
      await page.setViewportSize({width,height})
      await layout(page,'home-'+width,dir)
    }
    await page.setViewportSize({width:390,height:844})
    await page.emulateMedia({colorScheme:'dark'})
    await layout(page,'dark-390',dir)
    await page.emulateMedia({colorScheme:'light'})
    if (!shotsOnly) await interactions(page,api,ids,dir)
    assert.deepEqual(errors,[])
    console.log(shotsOnly?'Habit home screenshots passed':'Habit home smoke passed')
  } catch (err) {
    console.error(errors)
    await page?.screenshot({path:path.join(dir,'failure.png')}).catch(()=>{})
    throw err
  } finally {
    try { await browser?.close() } finally { app.kill() }
  }
}

if (require.main === module) main().catch(err=>{ console.error(err); process.exitCode = 1 })
module.exports = { start, client, seed }

// node tools/habit-export-smoke.cjs <单程序 exe> <备份工具 exe>
// 仅使用本次创建的合成数据。下载、备份和恢复均在独立临时目录。
const fs=require('node:fs')
const path=require('node:path')
const assert=require('node:assert/strict')
const {once}=require('node:events')
const {spawn,execFileSync}=require('node:child_process')
const {chromium}=require('playwright')
const {start,client}=require('./habit-home-smoke.cjs')
const root=path.resolve(__dirname,'..')
const [exe,backup]=process.argv.slice(2).map(f=>path.resolve(f))
fs.mkdirSync(path.join(root,'artifacts'),{recursive:true})
const dir=fs.mkdtempSync(path.join(root,'artifacts','habit-export-'))
const source=path.join(dir,'source'), restored=path.join(dir,'restored')
const invoke=(action,...args)=>console.log(execFileSync(backup,[action,'-backup',path.join(dir,'snapshot'),...args],
  {encoding:'utf8',windowsHide:true,timeout:20000}).trim())

async function serve(folder,run) {
  const app=spawn(exe,['-data',folder,'-port','0'],{cwd:root,windowsHide:true})
  const closed=once(app,'close')
  try {
    const url=await start(app)
    return await run(client(url),url)
  } finally {
    app.kill()
    await closed
  }
}

async function seed(api) {
  const {instance,habitToday:today}=await api('info')
  const {moodMetric}=await api('health')
  assert.equal((await api('tasks/habits')).items.length,0)
  const day=new Date(today+'T00:00Z')
  const ago=n=>new Date(day-n*86400000).toISOString().slice(0,10)
  const habit={name:'每日阅读',category:'成长',icon:'book-open',color:'#c57530',step:10,startDate:ago(15),
    goal:{kind:'daily',recordType:'duration',target:30,unit:'分钟'}}
  let out=await api('tasks/habits',{instance,action:'create',habit,detailId:0})
  const id=out.id
  for (const n of [8,5,4,3,2,1,0]) {
    const date=ago(n),version=out.items.find(h=>h.id===id).version
    out=await api('tasks/habits',{instance,id,action:'check',date,amount:n===0?20:30,version,detailId:0,note:'阅读备注'})
    await api('health',{instance,action:'drink',date,amount:250})
    await api('health',{instance,action:'create',metric:moodMetric,date,time:'00:00',amount:3+n%3,body:'=2+3'})
  }
  await api('health',{instance,action:'create',metric:moodMetric,date:today,time:'00:00',amount:5,body:'心情备注'})
  return {instance,today,moodMetric,from:ago(10),yesterday:ago(1)}
}

async function capture(api,{instance,today,moodMetric,from}) {
  const window='from='+from+'&to='+today
  const read=route=>api(route+'&instance='+instance)
  const data={}
  for (const range of ['week','month']) data[range]=await read('tasks/habit-report?range='+range)
  data.calendar=await read('tasks/habit-report?view=streak&range=year')
  data.awards=await api('tasks/awards?instance='+instance)
  data.trend=await read('health?view=trends&metric=water&'+window)
  data.export=await read('tasks/habit-export?range=custom&'+window+'&events=1&notes=1&metric='+moodMetric)
  assert.equal(data.export.export.events.length,7)
  assert.equal(data.trend.mood.count,8)
  assert.equal(data.trend.mood.latest,5)
  assert.equal(data.trend.mood.points.at(-1).amount,4)
  assert.equal(data.trend.summary.count,7)
  assert.ok(data.awards.awards.length)
  assert.doesNotMatch(JSON.stringify(data.trend),/心情备注|阅读备注|=2\+3/)
  return data
}

async function browserCheck(url,{instance,moodMetric,yesterday,from,today},before) {
  const browser=await chromium.launch({channel:'msedge',headless:true})
  const errors=[]
  try {
    const context=await browser.newContext({hasTouch:true,viewport:{width:390,height:844},colorScheme:'light'})
    const page=await context.newPage()
    page.setDefaultTimeout(9000)
    context.on('page',tab=>tab.on('pageerror',e=>errors.push(e.message)))
    page.on('pageerror',e=>errors.push(e.message))
    const privateReads=new Set()
    page.on('response',r=>{
      const u=new URL(r.url())
      const key=u.pathname==='/api/health'?u.searchParams.get('view'):u.pathname.split('/').at(-1)
      if (!['habit-export','habit-report','trends','awards'].includes(key)) return
      if (!r.headers()['cache-control']?.includes('no-store')) errors.push(key+' 缺少 no-store')
      privateReads.add(key)
    })
    await context.route('**/*',r=>{
      if (new URL(r.request().url()).origin===url) return r.continue()
      errors.push('外部访问')
      return r.abort()
    })
    const find=selector=>page.locator(selector)
    const ready=()=>find('.hr-content:not([aria-busy]) .hr-mood .hp-chart').waitFor()
    await page.goto(url+'/#habit-stats')
    await ready()
    const click=async selector=>{await find(selector).click(); await ready()}
    assert.equal(await find('.hr-weekdays b').count(),7)
    assert.equal(await find('.hr-mood [data-stat=latest]').innerText(),'5')
    assert.equal(await find('.hr-health [data-stat=latest]').innerText(),'250')
    await click('[data-hr=prev]')
    assert.ok((await find('.hr-hero').innerText()).includes(before.week.previous.from))
    assert.equal(await find('[data-hr-range]').inputValue(),'history')
    await click('[data-hr=next]')
    await click('[data-report=month]')
    assert.ok((await find('.hr-compare').innerText()).includes(before.month.previous.from))
    await click('[data-hr=prev]')
    assert.ok((await find('.hr-hero').innerText()).includes(before.month.previous.from))
    await find('[data-hr-range]').selectOption('month')
    await ready()
    assert.equal(await find('[data-hr-range]').inputValue(),'month')
    assert.ok((await find('.hr-hero').innerText()).includes(before.month.from))
    await click('[data-report=week]')
    const open=()=>find('[data-hr=export]').click()
    const preview=find('[data-preview]')
    const select=(name,value)=>find('#hr-export [name='+name+']').selectOption(value)
    const prepare=async()=>{
      await preview.click()
      await find('#hr-export button:has-text("确认下载")').waitFor()
    }
    async function save() {
      const [file]=await Promise.all([page.waitForEvent('download'),preview.click()])
      const target=path.join(dir,file.suggestedFilename())
      await file.saveAs(target)
      const text=fs.readFileSync(target,'utf8')
      assert.ok(!text.includes(instance))
      return text
    }
    await open()
    await select('format','JSON')
    await prepare()
    await page.context().setOffline(true)
    await find('.hr-status').filter({hasText:'离线'}).waitFor()
    await page.context().setOffline(false)
    await find('#hr-export').waitFor({state:'hidden'})
    await ready()
    await open()
    await select('format','JSON')
    await prepare()
    const json=JSON.parse(await save())
    assert.equal(json.events,undefined)
    assert.equal(json.measurements,undefined)
    assert.equal(json.summary.completion,before.week.summary.completion)
    await open()
    await find('#hr-export [name=events]').check()
    await select('metric',moodMetric)
    await prepare()
    await find('#hr-export [name=notes]').check()
    assert.equal(await preview.innerText(),'预览报告')
    await prepare()
    for (const [width,height] of [[360,800],[390,844],[412,915]]) {
      await page.setViewportSize({width,height})
      await page.emulateMedia({colorScheme:width===390?'dark':'light'})
      await page.evaluate(()=>window.scrollTo(0,0))
      await page.screenshot({path:path.join(dir,'export-'+width+'.png'),animations:'disabled'})
      assert.deepEqual(await page.evaluate(()=>[...document.querySelectorAll('html,.hr-panel,#hr-export,.hr-weekdays,.hr-tools')]
        .filter(el=>el.scrollWidth>el.clientWidth+1).map(el=>el.className)),[])
    }
    const csv=await save()
    assert.ok(csv.includes("'=2+3") && csv.includes('阅读备注') && csv.includes('心情备注'))
    const origin=await page.evaluate(()=>performance.timeOrigin)
    await find('[data-hr-range]').selectOption('custom')
    await find('#hr-custom [name=from]').fill(from)
    await find('#hr-custom [name=to]').fill(today)
    await click('#hr-custom button')
    const dot=find('.hr-mood [data-point][title^="'+yesterday+'"]')
    assert.match(await dot.getAttribute('title'),/· 4 分/)
    await open()
    await select('metric',moodMetric)
    await prepare()
    const health=await context.newPage()
    health.setDefaultTimeout(9000)
    await health.goto(url+'/#health/'+moodMetric)
    const history=await client(url)('health?metric='+moodMetric+'&from='+yesterday)
    const row=health.locator('[data-hp-id="'+history.items[0].id+'"]')
    await row.locator('[data-hp=edit]').click()
    const form=health.locator('#hp-dialog[open]')
    await form.locator('label:has([name=amount][value="1"])').click()
    await form.locator('.primary').click()
    await form.waitFor({state:'hidden'})
    await find('#hr-export').waitFor({state:'hidden'})
    await find('.hr-mood [data-point][title^="'+yesterday+'"][title*="· 1 分"]').waitFor()
    await ready()
    const current=await client(url)('health?view=summary&metric='+moodMetric+'&from='+from+'&to='+today)
    const format=new Intl.NumberFormat('zh-CN',{maximumFractionDigits:3})
    assert.equal(await find('.hr-mood [data-stat=average]').innerText(),format.format(current.summary.average))
    assert.notEqual(current.summary.average,before.trend.mood.average)
    assert.equal(await page.evaluate(()=>performance.timeOrigin),origin)
    await find('.hr-mood').screenshot({path:path.join(dir,'mood.png')})
    await open()
    await select('metric',moodMetric)
    await select('format','JSON')
    await prepare()
    const updated=JSON.parse(await save())
    assert.equal(updated.measurements.find(m=>m.date===yesterday).amount,1)
    assert.ok(updated.measurements.every(m=>!('note' in m)))
    assert.equal(privateReads.size,4)
    console.log('Two-tab historical mood edit, preview invalidation, no-store and exported correction passed')
    assert.deepEqual(errors,[])
    console.log('Week/month navigation, mood, JSON, CSV, mobile layouts passed')
  } finally {
    await browser.close()
  }
}

async function main() {
  console.log(dir)
  let config
  const before=await serve(source,async(api,url)=>{
    config=await seed(api)
    const data=await capture(api,config)
    await browserCheck(url,config,data)
    return capture(api,config)
  })
  invoke('create','-data',source)
  invoke('verify')
  invoke('restore','-data',restored)
  await serve(restored,async api=>{
    assert.deepEqual(await capture(api,config),before)
    const {today,instance}=config
    await api('health',{action:'drink',instance,date:today,amount:250,requestId:'restored-write-1'})
    assert.equal((await api('health?view=trends&metric=water')).summary.latest,500)
  })
  await serve(restored,async api=>assert.equal((await api('health?view=trends&metric=water')).summary.latest,500))
  invoke('verify')
  console.log('Restored report, calendar, awards, trends and original entries equal. New write persisted after restart.')
}
main().catch(err=>{console.error(err);process.exitCode=1})

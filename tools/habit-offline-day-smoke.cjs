// node tools/habit-offline-day-smoke.cjs <单程序 exe>。模拟昨晚离线，今天恢复网络。
const {chromium}=require('playwright')
const {spawn}=require('node:child_process')
const assert=require('node:assert/strict')
const fs=require('node:fs')
const path=require('node:path')
const {start,client}=require('./habit-home-smoke.cjs')
const root=path.resolve(__dirname,'..')

async function run() {
  fs.mkdirSync(path.join(root,'artifacts'),{recursive:true})
  const dir=fs.mkdtempSync(path.join(root,'artifacts','habit-offline-day-'))
  console.log('测试目录',dir)
  const app=spawn(path.resolve(process.argv[2]),['-dev','-port','0','-data',dir],{cwd:root,windowsHide:true})
  let browser
  try {
    const url=await start(app), api=client(url), habits='tasks/habits'
    const {instance,habitToday:today}=await api('info')
    const yesterday=new Date(Date.parse(today)-86400000).toISOString().slice(0,10)
    const created=await api(habits,{action:'create',instance,habit:{name:'夜跑',startDate:yesterday,step:20,
      goal:{kind:'daily',recordType:'quantity',unit:'分钟',target:20}}})
    const {id}=created
    await api(habits,{action:'link',instance,id,version:created.items.find(h=>h.id===id).version,
      metric:'sport',mode:'sum',validFrom:yesterday})
    const day=async date=>(await api(habits+'?view=day&id='+id+'&date='+date)).items[0].day.amount
    const history=async date=>(await api('health?view=summary&metric=sport&from='+date+'&to='+date)).items
    browser=await chromium.launch({channel:'msedge',headless:true})
    const context=await browser.newContext({viewport:{width:390,height:844},hasTouch:true})
    const page=await context.newPage()
    page.setDefaultTimeout(10000)
    const check=page.locator('[data-th-id="'+id+'"] [data-th="check"]')
    const queue=()=>page.evaluate(async instance=>(await import('/shared/habit-db.js')).pendingRecords(instance),instance)
    const pending=page.locator('.hh-outbox').filter({hasText:'夜跑'})
    await page.goto(url+'/#habit')
    await page.waitForFunction(()=>document.querySelector('[data-offline-shell=true]') && navigator.serviceWorker.controller)
    // 只回拨浏览器时钟与快照日期。快捷操作、版本号来自真实首页，服务端时钟和响应不变。
    const dayEnd=await page.evaluate(async ({instance,yesterday})=>{
      const {readCards,saveCards}=await import('/shared/habit-db.js')
      const cache=await readCards(instance)
      cache.date=yesterday
      cache.dayEnd-=86400
      cache.cards[0].body.date=yesterday
      await saveCards(cache)
      return cache.dayEnd
    },{instance,yesterday})
    await context.setOffline(true)
    await page.reload()
    await page.locator('.hh-offline').waitFor()
    const at=dayEnd*1000-3550
    await page.evaluate(at=>{ Date.now=()=>at },at)
    await check.tap()
    await pending.waitFor()
    const [{body}]=await queue()
    assert.equal(body.date,yesterday)
    await page.reload()
    await pending.waitFor()
    assert.deepEqual((await queue())[0].body,body)
    await check.tap()
    await page.locator('.hh-offline [role="status"]').filter({hasText:'已跨日'}).waitFor()
    assert.deepEqual((await queue()).map(r=>r.body),[body])
    const ack=page.waitForResponse(r=>r.url()===url+'/api/health' && r.request().method()==='POST')
    await context.setOffline(false)
    const res=await ack
    assert.equal(res.status(),200,await res.text())
    assert.deepEqual(res.request().postDataJSON(),body)
    assert.equal(Date.parse(body.measuredAt),Math.floor(at/1000)*1000)
    const receipt=await res.json()
    assert.equal(receipt.item.date,yesterday)
    assert.equal(Date.parse(receipt.item.measuredAt),Date.parse(body.measuredAt))
    await pending.waitFor({state:'hidden'})
    assert.deepEqual(await queue(),[])
    assert.equal(await day(yesterday),20)
    assert.equal(await day(today),0)
    assert.equal((await history(yesterday)).length,1)
    console.log('PASS 断网刷新、跨日自动补传，运动仅记入昨日 20 分钟')

    const deletion={instance,action:'delete',requestId:'remove-sport',id:receipt.id,version:receipt.version}
    const removed=await api('health',deletion)
    const restore={instance,action:'restore',id:receipt.id,requestId:'restore-sport',version:removed.version}
    const restored=await api('health',restore)
    assert.equal(await day(yesterday),20)
    await api('health',{...deletion,requestId:'remove-again',version:restored.version})
    for (const packet of [body,deletion,restore]) {
      const replay=await api('health',packet)
      assert.equal(replay.replayed,true)
      assert.equal(replay.id,receipt.id)
      assert.equal(replay.item,undefined)
    }
    assert.equal(await day(yesterday),0)
    assert.deepEqual(await history(yesterday),[])
    console.log('PASS 删除、恢复、再次删除后重放旧创建、删除和恢复请求，原件与进度均未复活')

    await page.reload()
    await check.waitFor()
    await context.setOffline(true)
    await page.waitForFunction(()=>!navigator.onLine)
    const before=Math.floor(Date.now()/1000)*1000
    await check.tap()
    await pending.waitFor()
    const [row]=await queue()
    assert.ok(Date.parse(row.body.measuredAt)>=before)
    await context.setOffline(false)
    await pending.waitFor({state:'hidden'})
    assert.equal(await day(today),20)
    assert.equal((await history(today)).length,1)
    console.log('PASS 首页断网后直接点击，操作时间固定，联网后只计一笔')
  } finally {
    await browser?.close()
    app.kill()
  }
}

run().catch(e=>{ console.error(e); process.exitCode=1 })

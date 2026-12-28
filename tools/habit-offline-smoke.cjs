// node tools/habit-offline-smoke.cjs <单程序 exe> [--dev]。临时数据、随机端口、独立 Edge 上下文。
const {chromium}=require('playwright')
const assert=require('node:assert/strict')
const path=require('node:path')
const fs=require('node:fs')
const {spawn}=require('node:child_process')
const {start}=require('./habit-home-smoke.cjs')
const root=path.resolve(__dirname,'..')
fs.mkdirSync(path.join(root,'artifacts'),{recursive:true})
const dir=fs.mkdtempSync(path.join(root,'artifacts','habit-offline-'))
console.log('测试目录',dir)

async function run() {
  const app=spawn(path.resolve(process.argv[2]),['-port','0','-data',dir,...(process.argv.includes('--dev')?['-dev']:[])],
    {cwd:root,windowsHide:true})
  let browser,page,second
  try {
    const url=await start(app)
    let n=0
    async function api(route,body,status=200) {
      const res=await fetch(url+'/api/'+route,{headers:{'X-Daybook':'1',Origin:url,'Content-Type':'application/json'},
        method:body?'POST':'GET',body:body?JSON.stringify({requestId:'seed-'+(++n),...body}):undefined})
      const data=await res.json()
      assert.equal(res.status,status,route+' '+JSON.stringify(data.error))
      return data
    }
    const {instance,habitToday:date}=await api('info')
    const habits='tasks/habits'
    const create=async(name,unit,target,step,metric)=>{
      const out=await api(habits,{action:'create',instance,habit:{name,startDate:date,step,goal:{kind:'daily',recordType:'quantity',unit,target}}})
      if (metric) await api(habits,{action:'link',instance,id:out.id,version:out.items.find(h=>h.id===out.id).version,
        metric,mode:'sum',validFrom:date})
      return out.id
    }
    const water=await create('每天喝水','mL',2000,250,'water')
    const history=async()=>api('health?view=summary&metric=water&from='+date+'&to='+date)
    const habit=async id=>(await api(habits+'?view=day&id='+id+'&date='+date)).items[0]
    async function verify(total,count) {
      const health=await history(), item=await habit(water)
      assert.equal(health.overview.water.amount,total)
      assert.equal(health.items.length,count)
      assert.equal(item.day.amount,total)
      assert.equal(item.day.completion,Math.min(1,total/2000))
      console.log('Go API',total+' mL',count+' 笔',item.day.completion*100+'%')
    }
    browser=await chromium.launch({channel:'msedge',headless:true})
    const context=await browser.newContext({viewport:{width:390,height:844},hasTouch:true})
    page=await context.newPage()
    page.setDefaultTimeout(10000)
    const errors=[],writes=[]
    page.on('pageerror',e=>{ errors.push(e.message); console.error(e.message) })
    page.on('request',r=>{ if (r.method()==='POST') writes.push(r.postDataJSON()) })
    const row=id=>page.locator('[data-th-id="'+id+'"]')
    const hit=id=>row(id).locator('[data-th=check]').tap()
    const ready=()=>page.locator('.th-grid:not([aria-busy]) .hh-amount').first().waitFor()
    const queue=()=>page.evaluate(()=>new Promise((resolve,reject)=>{
      const req=indexedDB.open('daybook-habit')
      req.onsuccess=()=>{
        const db=req.result
        const read=db.transaction('outbox').objectStore('outbox').getAll()
        read.onsuccess=()=>{ db.close(); resolve(read.result) }
        read.onerror=()=>reject(read.error)
      }
      req.onerror=()=>reject(req.error)
    }))
    const waitCard=(id,amount)=>row(id).locator('.hh-amount').filter({hasText:amount+' /'}).waitFor()
    const shot=async name=>{
      assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth))
      await page.screenshot({path:path.join(dir,name+'.png')})
    }
    await page.goto(url+'/#habit')
    await ready()
    await page.waitForFunction(()=>document.querySelector('[data-offline-shell=true]') && navigator.serviceWorker.controller)
    await hit(water)
    await waitCard(water,250)
    await ready()
    await verify(250,1)
    await context.setOffline(true)
    await page.waitForFunction(()=>!navigator.onLine)
    await page.waitForTimeout(600) // 避开快捷打卡的 550 ms 防连点窗口
    await hit(water)
    await page.locator('.hh-outbox').filter({hasText:'+250'}).waitFor()
    const before=await queue()
    assert.equal(before.length,1)
    const packet=before[0].body
    assert.equal(packet.amount,250)
    assert.ok(packet.requestId && packet.requestId!==writes[0].requestId)
    await verify(250,1)
    await shot('offline')
    const nav=await page.reload({waitUntil:'domcontentloaded'})
    assert.equal(nav.fromServiceWorker(),true)
    await page.locator('.hh-offline .hh-outbox').filter({hasText:'+250'}).waitFor()
    assert.deepEqual(await queue(),before)
    assert.equal(writes.length,1)
    await shot('reload')
    console.log('断网刷新保留原包',packet.requestId)
    const ack=page.waitForResponse(r=>r.url()===url+'/api/health' && r.request().method()==='POST')
    await context.setOffline(false)
    const response=await ack
    assert.equal(response.status(),200)
    assert.deepEqual(response.request().postDataJSON(),packet)
    const receipt=await response.json()
    await waitCard(water,500)
    await ready()
    assert.equal((await queue()).length,0)
    await verify(500,2)
    await shot('synced')
    const replay=await api('health',packet)
    assert.equal(replay.replayed,true)
    assert.equal(replay.id,receipt.id)
    await verify(500,2)
    assert.deepEqual(writes,[writes[0],packet])
    console.log('PASS 同号重放',replay.replayed,'原件 ID',replay.id)

    const reading=await create('晚间阅读','页',30,10)
    const sport=await create('晨间运动','分钟',20,20,'sport')
    await page.reload()
    await ready()
    await context.setOffline(true)
    await page.waitForFunction(()=>!navigator.onLine)
    await hit(reading)
    const panel=page.locator('.hh-outbox')
    await panel.filter({hasText:'晚间阅读'}).waitFor()
    await page.reload()
    await page.locator('.hh-offline').waitFor()
    await hit(reading)
    await panel.filter({hasText:'2 笔'}).waitFor()
    await hit(sport)
    await panel.filter({hasText:'3 笔'}).waitFor()
    const batch=await queue()
    assert.equal(batch[1].body.version,batch[0].body.version+1)
    assert.equal(new Set(batch.map(r=>r.body.requestId)).size,3)
    await context.setOffline(false)
    await waitCard(reading,20)
    await ready()
    assert.deepEqual(writes.slice(-3),batch.map(r=>r.body))
    assert.equal((await habit(reading)).day.amount,20)
    assert.equal((await habit(sport)).day.amount,20)
    assert.equal((await api('health?view=summary&metric=sport&from='+date+'&to='+date)).overview.sport.amount,20)
    assert.deepEqual(await queue(),[])
    console.log('PASS 刷新后继续离线累加阅读 10+10 页及关联运动 20 分钟')

    await context.setOffline(true)
    await page.waitForFunction(()=>!navigator.onLine)
    await hit(reading)
    await panel.filter({hasText:'1 笔'}).waitFor()
    await page.waitForTimeout(600)
    await hit(reading)
    await panel.filter({hasText:'2 笔'}).waitFor()
    await hit(sport)
    await panel.filter({hasText:'3 笔'}).waitFor()
    const index=writes.length
    await api(habits,{instance,action:'check',date,id:reading,version:(await habit(reading)).version,amount:3})
    await context.setOffline(false)
    await panel.filter({hasText:'版本冲突'}).waitFor()
    await panel.filter({hasText:'前一笔未成功'}).waitFor()
    assert.deepEqual((await queue()).map(r=>r.state),['conflict','blocked'])
    assert.equal((await habit(sport)).day.amount,40)
    await page.reload()
    await ready()
    await shot('conflict')
    page.on('dialog',d=>d.accept())
    await panel.locator('[data-discard]').first().click()
    await panel.filter({hasText:'1 笔'}).waitFor()
    await panel.locator('[data-discard]').click()
    await panel.waitFor({state:'hidden'})
    assert.equal(writes.length,index+2)
    assert.equal((await habit(reading)).day.amount,23)
    console.log('PASS 外部 +3 触发冲突，未覆盖，后续依赖阻塞，运动独立成功')

    // 服务端已提交但响应未到达，刷新后自动重放，不能多记一次。
    await page.route('**/api/health',async route=>{
      const real=await route.fetch()
      assert.ok(real.ok())
      await route.abort('failed')
    },{times:1})
    await hit(water)
    await panel.filter({hasText:'+250'}).waitFor()
    const lost=(await queue())[0].body
    await verify(750,3)
    const replayAck=page.waitForResponse(r=>r.url()===url+'/api/health' && r.request().method()==='POST')
    await page.reload()
    assert.equal((await (await replayAck).json()).replayed,true)
    await waitCard(water,750)
    await panel.waitFor({state:'hidden'})
    await ready()
    assert.deepEqual(writes.slice(-2),[lost,lost])
    assert.deepEqual(await queue(),[])
    await verify(750,3)
    console.log('PASS 丢响应后刷新自动重发同一原包，仅新增一笔')

    // 网络指示仍在线，原件已经写入，但回执不完整。等待退避自动恢复，不点击重试。
    await page.route('**/api/health',async route=>{
      const real=await route.fetch()
      assert.ok(real.ok())
      await route.fulfill({json:{}})
    },{times:1})
    await ready()
    await hit(water)
    await panel.filter({hasText:'+250'}).waitFor()
    const incomplete=(await queue())[0].body
    await waitCard(water,1000)
    assert.deepEqual(writes.slice(-2),[incomplete,incomplete])
    assert.deepEqual(await queue(),[])
    await verify(1000,4)
    console.log('PASS 不完整回执未清队，自动退避后原号核对成功')

    await ready()
    await page.route('**/api/health',route=>route.fulfill({status:401,json:{}}),{times:1})
    await hit(water)
    await panel.filter({hasText:'同步已暂停'}).waitFor()
    assert.equal(await page.evaluate(()=>localStorage.getItem('habit.instance')),null)
    const denied=(await queue())[0].body
    await verify(1000,4)
    await page.reload()
    await waitCard(water,1250)
    assert.deepEqual(writes.slice(-2),[denied,denied])
    await verify(1250,5)
    console.log('PASS 模拟 401 后暂停，重新获取会话后原号自动恢复')

    await ready()
    await page.waitForTimeout(600)
    const count=writes.length
    await page.evaluate(()=>{
      const original=IDBDatabase.prototype.transaction
      IDBDatabase.prototype.transaction=function(name,mode,...rest) {
        if (name==='outbox' && mode==='readwrite') throw new DOMException('存储空间不足','QuotaExceededError')
        return original.call(this,name,mode,...rest)
      }
    })
    await hit(water)
    await page.locator('.th-status').filter({hasText:'记录未保存'}).waitFor()
    assert.equal(writes.length,count)
    assert.deepEqual(await queue(),[])
    await verify(1250,5)
    console.log('PASS 模拟 IndexedDB 写入失败，没有发起 POST 或显示成功')

    // 同一前端转向另一套临时服务。新实例看不到原队列，也不能收到原实例的请求。
    await page.reload()
    await ready()
    await context.setOffline(true)
    await page.waitForFunction(()=>!navigator.onLine)
    await hit(water)
    await panel.filter({hasText:'+250'}).waitFor()
    const owned=await queue()
    await page.reload()
    await page.locator('.hh-offline').waitFor()
    second=spawn(path.resolve(process.argv[2]),['-data',path.join(dir,'second'),'-port','0'],{cwd:root,windowsHide:true})
    const other=await start(second)
    const swap=async route=>{
      const req=route.request()
      const res=await route.fetch({url:req.url().replace(url,other),headers:{...req.headers(),origin:other}})
      return route.fulfill({response:res})
    }
    await page.route('**/api/**',swap)
    await context.setOffline(false)
    await page.locator('.th-grid:not([aria-busy])').waitFor()
    const otherID=await page.evaluate(()=>localStorage.getItem('habit.instance'))
    assert.ok(otherID && otherID!==instance)
    assert.deepEqual(await queue(),owned)
    assert.equal(writes.length,count)
    assert.equal(await panel.isVisible(),false)
    await page.unroute('**/api/**',swap)
    await page.reload()
    await waitCard(water,1500)
    assert.deepEqual(writes.slice(count),[owned[0].body])
    assert.deepEqual(await queue(),[])
    await verify(1500,6)
    console.log('PASS 两个真实 Go 实例隔离，切回原服务后恢复')
    assert.deepEqual(errors,[])
  } catch(e) {
    if (page) {
      console.error(await page.locator('body').innerText().catch(()=>''),await page.evaluate(()=>document.querySelector('[data-offline-shell]')?.dataset.offlineShell))
      await page.screenshot({path:path.join(dir,'failed.png')}).catch(()=>{})
    }
    throw e
  } finally {
    await browser?.close()
    second?.kill()
    app.kill()
  }
}
run().catch(e=>{console.error(e);process.exitCode=1})

// node tools/habit-upgrade-smoke.cjs <exe> [旧版 frontend 目录] [--bad-manifest]
// 只在新临时目录切换静态文件。单程序用 -dev，数据库和浏览器上下文均独立。
const {chromium}=require('playwright')
const assert=require('node:assert/strict')
const path=require('node:path')
const fs=require('node:fs')
const {spawn}=require('node:child_process')
const {once}=require('node:events')
const {start,client}=require('./habit-home-smoke.cjs')
const root=path.resolve(__dirname,'..')
const current=path.join(root,'frontend')
const artifacts=path.join(root,'artifacts')
fs.mkdirSync(artifacts,{recursive:true})
const dir=fs.mkdtempSync(path.join(artifacts,'habit-upgrade-'))
console.log('测试目录',dir)
const files=path.join(dir,'frontend')
const worker=path.join(files,'habit-sw.js')
const version=source=>source.match(/const version = prefix \+ '(\d+)'/)[1]
const latest=version(fs.readFileSync(path.join(current,'habit-sw.js'),'utf8'))

async function update(page) {
  return page.evaluate(async()=>{
    const registration=await navigator.serviceWorker.ready
    const change=new Promise((resolve,reject)=>{
      const timer=setTimeout(()=>reject(Error('等待 worker 更新超时')),20000)
      registration.addEventListener('updatefound',()=>{
        const next=registration.installing
        next.addEventListener('statechange',()=>{
          if (['activated','redundant'].includes(next.state)) {
            clearTimeout(timer)
            resolve(next.state)
          }
        })
      },{once:true})
    })
    await registration.update()
    return change
  })
}

async function run() {
  const baseline=process.argv.slice(3).find(arg=>arg!=='--bad-manifest')
  fs.cpSync(baseline || current,files,{recursive:true})
  if (!baseline) {
    const source=fs.readFileSync(worker,'utf8')
    fs.writeFileSync(worker,source.replace("prefix + '"+latest+"'","prefix + '"+(+latest-1)+"'"))
  }
  const previous=version(fs.readFileSync(worker,'utf8'))
  assert.notEqual(previous,latest)
  let browser,page,app
  function launch(port='0') {
    app=spawn(path.resolve(process.argv[2]),['-dev','-port',port,'-data',path.join(dir,'data')],
      {cwd:dir,windowsHide:true})
    return start(app)
  }
  try {
    const url=await launch()
    const api=client(url)
    const {instance,habitToday:date}=await api('info')
    const route='tasks/habits'
    const {items,id}=await api(route,{instance,action:'create',habit:{name:'喝水',startDate:date,step:250,
      goal:{kind:'daily',recordType:'quantity',unit:'mL',target:2000}}})
    await api(route,{instance,action:'link',id,version:items.find(h=>h.id===id).version,metric:'water',mode:'sum',validFrom:date})
    const verify=async count=>{
      const data=await api('health?view=summary&metric=water&from='+date+'&to='+date)
      assert.equal(data.items.length,count)
      assert.equal(data.overview.water.amount,250*count)
      assert.equal((await api(route+'?view=day&id='+id+'&date='+date)).items[0].day.amount,250*count)
    }
    browser=await chromium.launchPersistentContext('',{channel:'msedge',headless:true,
      viewport:{width:360,height:800},hasTouch:true,isMobile:true})
    const ctx=browser
    page=ctx.pages()[0] || await ctx.newPage()
    page.setDefaultTimeout(15000)
    const errors=[]
    page.on('pageerror',e=>errors.push(e.message))
    page.on('requestfailed',r=>{if (r.resourceType()==='script') console.error(r.url(),r.failure())})
    page.on('response',r=>{if (r.status()>=400 && r.request().resourceType()==='script') console.error(r.status(),r.url())})
    const queue=()=>page.evaluate(()=>new Promise((resolve,reject)=>{
      const req=indexedDB.open('daybook-habit')
      req.onerror=()=>reject(req.error)
      req.onsuccess=()=>{
        const db=req.result,read=db.transaction('outbox').objectStore('outbox').getAll()
        db.close()
        read.onsuccess=()=>resolve(read.result)
        read.onerror=()=>reject(read.error)
      }
    }))
    const cachesForPage=()=>page.evaluate(()=>caches.keys())
    const shot=name=>page.screenshot({path:path.join(dir,name+'.png')})
    await page.goto(url+'/#habit')
    await page.waitForFunction(()=>document.querySelector('[data-offline-shell=true]') && navigator.serviceWorker.controller)
    assert.deepEqual(await cachesForPage(),['daybook-habit-shell-'+previous])
    const check=page.locator('[data-th-id="'+id+'"] [data-th=check]')
    await check.tap()
    await page.locator('.hh-amount').filter({hasText:'250 /'}).waitFor()
    await verify(1)
    await ctx.setOffline(true)
    await page.waitForFunction(()=>!navigator.onLine)
    await page.waitForTimeout(600)
    await check.tap()
    await page.locator('.hh-outbox').filter({hasText:'+250'}).waitFor()
    const rows=await queue()
    assert.equal(rows.length,1)
    const packet=rows[0].body
    assert.ok(packet.requestId)
    // 升级期间只恢复静态资源网络。阻断写入，保留上版产生的真实待同步包。
    await page.route('**/api/health',route=>route.abort())
    await page.evaluate(()=>caches.open('unrelated-test').then(()=>true))
    const offline=async name=>{
      await ctx.setOffline(true)
      // 模拟断网不一定覆盖 worker 内部的网络请求，故同时关闭临时服务。
      const stopped=once(app,'close')
      app.kill()
      await stopped
      assert.equal((await page.reload({waitUntil:'domcontentloaded'})).fromServiceWorker(),true)
      await page.locator('.hh-offline .hh-outbox').filter({hasText:'+250'}).waitFor()
      assert.deepEqual(await queue(),rows)
      await shot(name)
      assert.equal(await launch(new URL(url).port),url)
      await verify(1)
    }
    fs.cpSync(current,files,{recursive:true})
    fs.renameSync(path.join(files,'habit-512.png'),path.join(dir,'withheld.png'))
    await ctx.setOffline(false)
    assert.equal(await update(page),'redundant')
    assert.deepEqual((await cachesForPage()).sort(),['daybook-habit-shell-'+previous,'unrelated-test'])
    await offline('failed-upgrade')
    console.log('PASS 缺少安装资源，旧版本离线可用，待同步包不变')
    fs.copyFileSync(path.join(current,'habit-512.png'),path.join(files,'habit-512.png'))
    if (process.argv.includes('--bad-manifest')) {
      const manifest=path.join(files,'habit.webmanifest')
      fs.writeFileSync(manifest,'<html>not found</html>')
      await ctx.setOffline(false)
      assert.equal((await fetch(url+'/habit.webmanifest')).status,200)
      assert.equal(await update(page),'redundant')
      assert.deepEqual((await cachesForPage()).sort(),['daybook-habit-shell-'+previous,'unrelated-test'])
      await offline('invalid-manifest')
      console.log('PASS 清单返回 200 HTML，旧版本离线可用，待同步包不变')
      fs.copyFileSync(path.join(current,'habit.webmanifest'),manifest)
    }
    await ctx.setOffline(false)
    assert.equal(await update(page),'activated')
    assert.deepEqual((await cachesForPage()).sort(),['daybook-habit-shell-'+latest,'unrelated-test'])
    const styles=await page.evaluate(async version=>{
      const cache=await caches.open('daybook-habit-shell-'+version)
      return (await cache.keys()).map(r=>new URL(r.url).pathname)
    },latest)
    assert.ok(styles.includes('/pages/calendar/task-panel.css'))
    assert.ok(styles.includes('/pages/tasks/time-block.css'))
    await offline('upgraded')
    console.log('PASS v'+previous+' → v'+latest+' 升级后离线刷新，队列原包及其他缓存保留')
    await page.unroute('**/api/health')
    const sent=page.waitForResponse(r=>r.url()===url+'/api/health' && r.request().method()==='POST')
    await ctx.setOffline(false)
    const response=await sent
    assert.deepEqual(response.request().postDataJSON(),packet)
    assert.equal(response.status(),200)
    await page.locator('.hh-amount').filter({hasText:'500 /'}).waitFor()
    assert.deepEqual(await queue(),[])
    await verify(2)
    const replay=await api('health',packet)
    assert.equal(replay.replayed,true)
    assert.equal(replay.id,(await response.json()).id)
    await verify(2)
    console.log('PASS 联网同步及同号重放，健康和习惯仍为 500 mL')
    await page.reload()
    await page.locator('[data-habit-look]').waitFor()
    const dev=await ctx.newCDPSession(page)
    const manifest=await dev.send('Page.getAppManifest')
    assert.deepEqual(manifest.errors,[])
    assert.deepEqual((await dev.send('Page.getInstallabilityErrors')).installabilityErrors,[])
    const spec=JSON.parse(manifest.data)
    assert.equal(spec.start_url,'/#habit')
    assert.equal(spec.display,'standalone')
    assert.ok(spec.icons.some(icon=>icon.purpose==='maskable' && icon.sizes==='512x512'))
    await dev.detach()
    await page.locator('[data-habit-look]').tap()
    await page.locator('#habit-look [data-install]').tap()
    const dialog=page.locator('#habit-install')
    await dialog.getByText(/离线资源已就绪/).waitFor()
    await dialog.locator('img').evaluate(img=>img.decode())
    await page.waitForTimeout(350) // 等待触摸反馈淡出
    await shot('install')
    await page.goBack()
    await dialog.waitFor({state:'detached'})
    await page.locator('#habit-look[open]').waitFor()
    await page.goBack()
    await page.locator('#habit-look').waitFor({state:'detached'})
    assert.equal(page.url(),url+'/#habit')
    assert.deepEqual(errors,[])
    console.log('PASS 安装条件、清单、独立启动配置、引导和返回')
  } catch (err) {
    await page?.screenshot({path:path.join(dir,'failure.png')}).catch(()=>{})
    throw err
  } finally {
    try { await browser?.close() } finally { app.kill() }
  }
}
run().catch(e=>{ console.error(e); process.exitCode=1 })

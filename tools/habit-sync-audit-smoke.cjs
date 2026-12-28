// node tools/habit-sync-audit-smoke.cjs <exe> [--dev]
// 隔离测试计时器与同步队列的交接，所有业务响应均由临时服务生成。
const {chromium}=require('playwright')
const assert=require('node:assert/strict')
const fs=require('node:fs')
const path=require('node:path')
const {spawn}=require('node:child_process')
const {start,client}=require('./habit-home-smoke.cjs')
const root=path.resolve(__dirname,'..')
const route='tasks/habits'

async function run() {
  fs.mkdirSync(path.join(root,'artifacts'),{recursive:true})
  const dir=fs.mkdtempSync(path.join(root,'artifacts','habit-sync-audit-'))
  console.log('测试目录',dir)
  const app=spawn(path.resolve(process.argv[2]),['-port','0','-data',dir,...(process.argv.includes('--dev')?['-dev']:[])],
    {cwd:root,windowsHide:true})
  let browser
  try {
    const url=await start(app), api=client(url)
    const {instance,habitToday:date}=await api('info')
    const {id}=await api(route,{instance,action:'create',habit:{name:'冥想',startDate:date,step:1,
      goal:{kind:'daily',recordType:'duration',unit:'秒',target:120}}})
    const day=()=>api(route+'?view=day&id='+id+'&date='+date)
    browser=await chromium.launch({channel:'msedge',headless:true})
    const ctx=await browser.newContext({viewport:{width:390,height:844},hasTouch:true})
    const page=await ctx.newPage(), errors=[], writes=[]
    page.setDefaultTimeout(10000)
    page.on('pageerror',e=>errors.push(e.message))
    page.on('request',r=>{ if (r.method()==='POST') writes.push(r.postDataJSON()) })
    const queue=()=>page.evaluate(async key=>(await import('/shared/habit-db.js')).pendingRecords(key),instance)
    const draft=()=>page.evaluate(key=>JSON.parse(localStorage.getItem('daybook.habit.timer.'+key)),instance)
    const timer=action=>page.locator('[data-timer='+action+']').tap()
    const status=page.locator('.ha-tools [data-habit-sync]')
    const panel=key=>page.locator('#habit-sync-panel [data-hs='+key+']')
    const begin=async()=>{
      await page.locator('[data-th-id="'+id+'"] [data-th=timer]').tap()
      await page.locator('.hh-timer time').filter({hasText:/00:0[1-9]/}).waitFor()
      await timer('stop')
      await page.locator('[data-timer=save]').waitFor()
    }
    const remote=async()=>api(route,{instance,action:'check',id,version:(await day()).items[0].version,date,amount:7})
    const resolve=async key=>{
      await status.filter({hasText:'待核对 1'}).tap()
      await panel('compare').tap()
      await panel('add').waitFor()
      page.once('dialog',dialog=>dialog.accept())
      await panel(key).tap()
      await status.filter({hasText:'已同步'}).waitFor()
      await panel('close').tap()
      assert.deepEqual(await queue(),[])
      assert.equal(await draft(),null)
    }
    await page.goto(url+'/#habit')
    await begin()
    await remote()
    const stale=page.waitForResponse(r=>r.url()===url+'/api/'+route && r.status()===409)
    await timer('save')
    await stale
    await page.waitForFunction(()=>!document.querySelector('.hh-timer') || document.querySelector('.hh-timer-error'))
    const [conflict]=await queue()
    assert.equal(conflict?.state,'conflict',JSON.stringify({error:await page.locator('.hh-timer-error').allTextContents(),
      mode:(await draft())?.mode,queue:(await queue()).length}))
    assert.deepEqual(conflict.body,writes[0])
    assert.equal((await day()).items[0].day.amount,7)
    await resolve('add')
    assert.notEqual(writes[1].requestId,conflict.body.requestId)
    assert.equal(writes[1].amount,conflict.body.amount)
    await api(route,writes[1])
    const original=await day()
    assert.equal(original.items[0].day.amount,7+conflict.body.amount)
    assert.equal(original.events.length,2)
    console.log('PASS 在线计时遇版本冲突可核对后另记，同号重放只计一次')

    // 网络请求尚未抵达服务端就刷新。再次加载时只允许队列持有原操作。
    await begin()
    await remote()
    let unblock, paused=false
    const hold=new Promise(resolve=>{ unblock=resolve })
    const endpoint='**/api/tasks/habits'
    const pause=async request=>{
      if (paused || request.request().method()!=='POST') return request.continue()
      paused=true
      // 刷新页面会取消这个挂起的请求，恢复后不可再次 abort。
      await hold
    }
    await page.route(endpoint,pause)
    const attempted=page.waitForRequest(r=>r.method()==='POST' && r.url()===url+'/api/'+route)
    await timer('save')
    const pending=(await attempted).postDataJSON()
    assert.deepEqual((await queue())[0].body,pending)
    await page.reload({waitUntil:'domcontentloaded'})
    unblock()
    await page.unroute(endpoint,pause)
    await resolve('keep')
    assert.deepEqual(writes.slice(-2),[pending,pending])
    assert.equal(writes.length,4)
    assert.equal((await day()).items[0].day.amount,original.items[0].day.amount+7)
    assert.equal(await page.locator('.hh-timer').count(),0)
    assert.deepEqual(errors,[])
    console.log('PASS 计时入队后中断重载，原号重试并保留服务端，不复活草稿')

    const create={instance,action:'create',metric:'weight',date,time:'00:00',amount:70,requestId:'original-weight'}
    const record=await api('health',create)
    const edit={instance,action:'update',metric:'weight',id:record.id,version:record.version,amount:71,requestId:'edit-weight'}
    await ctx.setOffline(true)
    await status.filter({hasText:'离线'}).waitFor()
    await page.evaluate(async body=>{
      const {writeRecord}=await import('/shared/habit-data.js')
      await writeRecord('health',body,'修改体重记录')
    },edit)
    assert.deepEqual((await queue())[0].body,edit)
    const remove={instance,action:'delete',id:record.id,version:record.version,requestId:'delete-weight'}
    await api('health',remove)
    await ctx.setOffline(false)
    await status.filter({hasText:'待核对 1'}).tap()
    await panel('compare').tap()
    await panel('keep').waitFor()
    assert.equal(await panel('add').count(),0)
    const attempts=writes.length
    page.once('dialog',dialog=>dialog.accept())
    await panel('keep').tap()
    await status.filter({hasText:'已同步'}).waitFor()
    assert.equal(writes.length,attempts)
    assert.deepEqual(await queue(),[])
    assert.equal((await api('health',create)).replayed,true)
    assert.equal((await api('health',remove)).replayed,true)
    assert.equal((await api('health?metric=weight&from='+date+'&to='+date)).items.length,0)
    assert.deepEqual(errors,[])
    console.log('PASS 离线修改期间删除健康原件，核对未覆盖，重放创建与删除不复活')
  } finally {
    await browser?.close()
    app.kill()
  }
}
run().catch(e=>{console.error(e); process.exitCode=1})

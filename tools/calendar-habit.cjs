const assert=require('node:assert/strict')
const path=require('node:path')

// 通过 calendar-workspace-smoke.cjs --habit 启动临时服务和隔离浏览器。
module.exports=async function habitFlow(browser,url,shots) {
  const errors=[],writes=[]
  const route='tasks/habits'
  let page
  async function api(endpoint,data) {
    const res=await page.request.fetch(url+'/api/'+endpoint,{
      method:data?'POST':'GET',data,headers:{'X-Daybook':'1',Origin:url}
    })
    assert.equal(res.status(),200,endpoint+' '+(await res.text()).slice(0,150))
    return res.json()
  }
  const el=selector=>page.locator(selector)
  const dialog=()=>el('#cw-habit[open]')
  const action=name=>dialog().locator('[data-ch="'+name+'"]')
  const snap=name=>page.screenshot({path:path.join(shots,'habit-'+name+'.png'),animations:'disabled'})
  const sent=()=>page.waitForResponse(r=>r.url()===url+'/api/'+route && r.request().method()==='POST')
  async function open(width,height,timezoneId) {
    page=await browser.newPage({viewport:{width,height},hasTouch:width<500,timezoneId})
    page.setDefaultTimeout(9000)
    page.on('pageerror',e=>errors.push(e.message))
    page.on('request',r=>{
      if (r.method()==='POST' && r.url().endsWith('/api/'+route)) writes.push(r.postDataJSON())
    })
  }
  await open(1440,900,'America/New_York')
  try {
    const {instance,habitToday:day,habitTimezone}=await api('info')
    const next=new Date(Date.parse(day+'T00:00Z')+86400000).toISOString().slice(0,10)
    const name='睡前阅读 · 中文书籍'
    const {id}=await api(route,{action:'create',instance,requestId:'calendar-habit-seed',
      habit:{name,startDate:day,step:10,goal:{kind:'daily',recordType:'quantity',unit:'页',target:20}}})
    const key=date=>'habit:'+id+':'+date
    const card=date=>el('.cv-belt [data-cw-open="'+key(date)+'"]')
    const go=date=>page.goto(url+'/#calendar/day/'+date)
    const detail=()=>api(route+'?view=day&instance='+instance+'&id='+id+'&date='+day)
    const verify=async count=>{
      const {items,events}=await detail()
      assert.equal(items[0].day.amount,10*count)
      assert.equal(events.length,count)
      const range=await api('calendar/range?from='+day+'&until='+next+'&sources=habit&zone=Pacific/Honolulu')
      assert.deepEqual(range.items.map(i=>i.key),[key(day)])
      const [item]=range.items
      assert.equal(item.timezone,habitTimezone)
      assert.equal(item.habit.day.goal.target,20)
      assert.equal(item.habit.day.daily,10*count)
      assert.equal(item.status,count===2?'done':'pending')
      return items[0].version
    }
    const version=await verify(0)
    await go(day)
    await card(day).waitFor()
    assert.ok((await card(day).innerText()).includes(name))
    assert.equal(await card(day).getAttribute('data-cv-move'),null)
    await card(day).click()
    await action('check').waitFor()
    assert.match(await dialog().innerText(),/20/)
    await snap('desktop')
    const [first]=await Promise.all([sent(),action('check').click()])
    assert.equal(first.status(),200)
    await dialog().waitFor({state:'hidden'})
    assert.equal(writes.length,1)
    assert.equal(writes[0].version,version)
    assert.ok(writes[0].requestId && writes[0].instance===instance && writes[0].date===day)
    const revised=await verify(1)
    await card(day).click()
    await dialog().locator('.ch-events li').waitFor()
    await snap('event')
    await action('detail').click()
    await el('#th-date').waitFor()
    assert.equal(await el('#th-date').inputValue(),day)
    assert.ok(page.url().endsWith('#habit/'+id+'/'+day),page.url())
    await go(next)
    await card(next).click()
    await action('detail').waitFor()
    assert.equal(await action('check').count(),0)
    await page.close()

    const zone=['Pacific/Kiritimati','Pacific/Honolulu'].find(timeZone=>
      new Intl.DateTimeFormat('sv-SE',{timeZone}).format(new Date())!==day)
    await open(360,800,zone)
    await go(day)
    await card(day).tap()
    await action('check').waitFor()
    await page.context().setOffline(true)
    await page.waitForFunction(()=>!navigator.onLine)
    await action('check').tap()
    await dialog().locator('.ch-pending').filter({hasText:'待同步'}).waitFor()
    assert.equal(writes.length,1)
    const queue=()=>page.evaluate(()=>new Promise((resolve,reject)=>{
      const req=indexedDB.open('daybook-habit')
      req.onerror=()=>reject(req.error)
      req.onsuccess=()=>{
        const db=req.result
        const read=db.transaction('outbox').objectStore('outbox').getAll()
        read.onsuccess=()=>{db.close();resolve(read.result)}
        read.onerror=()=>reject(read.error)
      }
    }))
    const rows=await queue()
    assert.equal(rows.length,1)
    const packet=rows[0].body
    assert.equal(packet.version,revised)
    assert.ok(packet.requestId && packet.requestId!==writes[0].requestId)
    assert.ok(packet.date===day && packet.id===id && packet.instance===instance)
    assert.ok(await dialog().evaluate(d=>d.scrollWidth<=d.clientWidth+1 && d.getBoundingClientRect().right<=innerWidth))
    await snap('pending-mobile')
    const [second]=await Promise.all([sent(),page.context().setOffline(false)])
    assert.equal(second.status(),200)
    assert.deepEqual(writes,[writes[0],packet])
    await dialog().locator('.ch-pending').waitFor({state:'hidden'})
    assert.deepEqual(await queue(),[])
    await verify(2)
    await page.reload()
    await el('.cv-belt .cv-done[data-cw-open="'+key(day)+'"]').waitFor()
    await card(day).tap()
    await dialog().locator('.ch-events li').nth(1).waitFor()
    await snap('done-mobile')
    assert.deepEqual(errors,[])
    console.log('Calendar habit PASS 个人日期、快捷打卡、事件与跳转、未来日、断网原包同步和完成回读',shots)
  } catch(e) {
    if (!page.isClosed()) {
      await snap('failure')
      console.error(page.url(),errors,await el('dialog[open]').allInnerTexts())
    }
    throw e
  }
}

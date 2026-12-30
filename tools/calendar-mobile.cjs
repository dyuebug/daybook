const assert=require('node:assert/strict')
const path=require('node:path')
module.exports=async function mobile(browser,url,shots) {
  const p=await browser.newPage({viewport:{width:360,height:800},isMobile:true,hasTouch:true,timezoneId:'America/Los_Angeles'})
  p.setDefaultTimeout(8000)
  const issues=[],requests=[]
  p.on('console',m=>{if(m.type()==='error') issues.push(m.text())})
  p.on('pageerror',e=>issues.push(e.message))
  p.on('request',r=>requests.push(new URL(r.url()).pathname))
  const el=q=>p.locator(q), tap=q=>el(q).tap()
  const ready=()=>el('.cw-stage[aria-busy=false] [data-cw-scroll]').waitFor()
  const day='2028-12-31'
  const api=async (endpoint,data)=>{
    const res=await p.request.fetch(url+'/api/'+endpoint,{method:data?'POST':'GET',headers:{'X-Daybook':'1',Origin:url},data})
    assert.equal(res.status(),200)
    return res.json()
  }
  const snap=async name=>{
    await p.screenshot({path:path.join(shots,name+'.png'),animations:'disabled'})
    assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1 &&
      [...document.querySelectorAll('#cw dialog[open]')].every(d=>d.scrollWidth<=d.clientWidth+1 && d.getBoundingClientRect().bottom<=innerHeight+1)),name)
  }
  const title='NativePrivate-'+ '跨年日程'.repeat(24)
  try {
    const {instance}=await api('info')
    const {defaultCalendarId:calendarId}=await api('calendar/preferences')
    const {id}=await api('calendar/events/create',{instance,calendarId,title,requestId:'mobile-annual',
      startDate:day,endDate:'2029-01-02',allDay:true,busy:true})
    await api('save',{kind:'task',title:'原记录检索测试',date:day})
    await p.goto(url+'/#calendar/day/'+day)
    await ready()
    for (let i=0;i<3;i++){
      await tap('#bottom [data-act="go:home"]')
      await el('#cw').waitFor({state:'detached'})
      assert.equal(await el('#cw-source,#cw-editor').count(),0)
      await tap('#bottom [data-act="go:calendar"]')
      await ready()
    }
    assert.equal(await el('#cw-source').count(),1)
    await tap('.cw-bar [data-cw=left]')
    await tap('[data-cw=search]')
    const input=el('.cw-search [name=keyword]')
    await input.fill('跨年日程')
    await input.press('Control+k')
    assert.equal(await el('#find').count(),0,'日历弹窗内全局搜索不得抢焦点')
    const before=requests.length
    await tap('.cw-search [type=submit]')
    await el('[data-hit]').waitFor()
    assert.equal(requests.slice(before).filter(k=>k==='/api/calendar/search').length,1)
    await snap('portrait-search')
    await p.setViewportSize({width:800,height:360})
    await snap('landscape-search')
    await tap('[data-hit]')
    await tap('[data-editor=edit]')
    const field=el('#cw-editor [name=title]')
    await field.fill(title+'已调整')
    await snap('landscape-editor')
    p.once('dialog',dialog=>dialog.dismiss())
    await tap('#cw-editor [data-editor=close] >> nth=0')
    assert.equal(await field.inputValue(),title+'已调整')
    await p.setViewportSize({width:390,height:844})
    await tap('#cw-editor [type=submit]')
    await el('#cw-editor').waitFor({state:'hidden'})
    await ready()
    assert.equal(requests.filter(k=>k==='/api/calendar/events/update').length,1)
    await p.reload()
    await ready()
    assert.equal((await api('calendar/events/detail?id='+id)).title,title+'已调整')
    const {feed}=await api('settings')
    const res=await p.request.get(url+'/calendar/'+feed+'.ics')
    assert.equal(res.status(),200)
    const text=await res.text()
    assert.match(text,/BEGIN:VCALENDAR/)
    assert.doesNotMatch(text,/NativePrivate/)
    await p.keyboard.press('Control+k')
    await tap('#palette [data-command="legacy"]')
    await el('#find [name=q]').fill('原记录检索测试')
    await el('#find [name=q]').press('Enter')
    await el('.listing .rowbody').filter({hasText:'原记录检索测试'}).first().waitFor()
    await snap('record-search')
    assert.deepEqual(issues,[])
    console.log('Calendar mobile PASS',shots)
  } catch(e) {
    await p.screenshot({path:path.join(shots,'failure.png')})
    console.error(issues,await el('body').innerText().then(t=>t.slice(-160)))
    throw e
  } finally {await p.close()}
}

const assert = require('node:assert/strict')
const fs = require('node:fs')
const os = require('node:os')
const path = require('node:path')
const { spawn } = require('node:child_process')
const { chromium } = require('playwright')

const sizes = [[1920,1080],[1440,900],[1366,768],[1024,768],[768,1024],[390,844],[360,800]]
const day = '2028-02-29'
const dir = fs.mkdtempSync(path.join(os.tmpdir(),'daybook-calendar-'))
const shots = process.argv.find(a=>a.startsWith('--shots='))?.slice(8) || path.join(dir,'shots')
const servers = []
function start(file,args) {
  const child = spawn(path.resolve(file),['-port','0',...args],{windowsHide:true})
  servers.push(child)
  return new Promise((resolve,reject)=>{
    const timer = setTimeout(()=>reject(Error('启动超时')),15000)
    let log = ''
    child.once('error',reject)
    child.once('exit',code=>{clearTimeout(timer); reject(Error('意外退出 '+code))})
    child.stderr.on('data',chunk=>{
      log += chunk
      const base = log.match(/http:\/\/127\.0\.0\.1:\d+(?=\s)/)
      if (base) { clearTimeout(timer); resolve(base[0]) }
    })
  })
}

async function check(browser,url) {
  const p = await browser.newPage({viewport:{width:1440,height:900}})
  p.setDefaultTimeout(6000)
  const errors = [], requests = []
  p.on('pageerror',e=>errors.push(e.message))
  p.on('request',req=>{ if (req.url().includes('/api/calendar/')) requests.push(new URL(req.url())) })
  const api = async (endpoint,data) => {
    const res = await p.request.fetch(url+'/api/'+endpoint,{method:data?'POST':'GET',headers:{'X-Daybook':'1',Origin:url},data})
    assert.equal(res.status(),200,endpoint+' '+(await res.text()).slice(0,130))
    return res.json()
  }
  const {instance} = await api('info')
  const {defaultCalendarId:calendarId,version} = await api('calendar/preferences')
  let seq = 0
  const post = (name,data)=>api('calendar/'+name,{instance,requestId:'workspace-'+(++seq),...data})
  await post('preferences',{version,defaultCalendarId:calendarId,timezone:'Asia/Shanghai',workStart:'09:00',workEnd:'18:00',defaultMinutes:60,workWeek:31})
  const {id:work} = await post('calendars/create',{name:'协作与学习',color:'#9b5a35'})
  const event = (title,extra)=>post('events/create',{title,calendarId,busy:true,startDate:day,endDate:day,...extra})
  const long = '讨论季度安排 <工作> 与「中文」'+'会议纪要'.repeat(36)
  await event('跨月出行',{allDay:true,startDate:'2028-02-28',endDate:'2028-03-03'})
  await event('读书分享',{allDay:true,startDate:'2028-02-18',endDate:'2028-02-19'})
  await event(long,{calendarId:work,timezone:'Asia/Shanghai',startTime:'09:30',endTime:'11:30'})
  await event('项目进度同步',{timezone:'Asia/Shanghai',startTime:'10:30',endTime:'12:00'})
  await event('午后散步',{timezone:'Asia/Shanghai',startTime:'14:00',endTime:'14:45'})
  await event('发布准备',{calendarId:work,timezone:'Asia/Shanghai',startDate:'2028-03-01',endDate:'2028-03-01',startTime:'11:00',endTime:'12:00'})
  await api('save',{kind:'task',date:day,title:'核对报名信息',time:'15:30',body:'编辑时读取'})
  await api('save',{kind:'water',date:day,title:'喝水',amount:250})
  const el = selector=>p.locator(selector)
  const cmd = key=>el((key==='left'||key==='right'?'.cw-bar ':'')+'[data-cw="'+key+'"]')
  const ready = async ()=> {
    await el('.cw-stage[aria-busy=false] [data-cw-scroll]').waitFor()
    assert.equal(await el('#cw').count(),1)
  }
  const mode = async name=>{
    await el('[data-cw-view]').selectOption(name)
    await ready()
    assert.equal(await el('[data-cw-view]').inputValue(),name)
    assert.ok(p.url().includes('#calendar/'+name+'/'))
  }
  const snap = name=>p.screenshot({path:path.join(shots,name+'.png'),animations:'disabled'})
  const open = async side=>{
    if (await cmd(side).getAttribute('aria-expanded')!=='true') await cmd(side).click()
    await el(side==='left'?'.cw-left':'.cw-detail').waitFor()
  }
  async function closeOverlay(){
    if (await el('.cw-mask').isVisible()) await p.keyboard.press('Escape')
    await el('.cw-mask').waitFor({state:'hidden'})
  }
  try {
    await p.goto(url+'/#calendar/month/'+day)
    await ready()
    assert.ok(!requests.some(r=>/health|finance/.test(r.searchParams.get('sources'))))
    assert.equal(await el('.cv-cell').count(),42)
    assert.match(await el('.cw-items').innerText(),/核对报名信息/)
    const taskRead=p.waitForResponse(r=>/\/api\/tasks\/\d+\?instance=/.test(r.url()))
    await el('.cw-items [data-cw-open^="task:"]').click()
    const task=await (await taskRead).json()
    await el('#cw-task .ct-body').waitFor()
    assert.match(await el('#cw-task').innerText(),/编辑时读取/)
    assert.equal(task.title,'核对报名信息')
    const writeTask=p.waitForRequest(r=>r.url().endsWith('/api/tasks/'+task.id) && r.method()==='POST')
    await el('#cw-task [data-ct=toggle]').click()
    const change=(await writeTask).postDataJSON()
    assert.ok(change.instance===instance && change.version===task.version && change.requestId)
    await el('.cw-items .cv-done').waitFor()
    assert.equal((await api('calendar/day?date='+day+'&sources=task')).rows[0].done,true)
    await el('[data-cw-layer="health"]').check()
    await ready()
    await el('.cw-items [data-cw-open^="health:"]').waitFor()
    await el('[data-cw-layer="health"]').uncheck()
    assert.equal(await el('[data-cw-open^="health:"]').count(),0)
    await ready()
    await el('[data-cw-calendar="'+work+'"]').uncheck()
    await ready()
    await el('[data-cw-layer="task"]').uncheck()
    await ready()
    await mode('3day')
    await p.reload()
    await ready()
    assert.equal(await el('[data-cw-view]').inputValue(),'3day')
    assert.ok(!await el('[data-cw-calendar="'+work+'"]').isChecked())
    assert.ok(!await el('[data-cw-layer="task"]').isChecked())
    assert.ok(!(await el('#cw').innerText()).includes('讨论季度安排'))
    await el('[data-cw-calendar="'+work+'"]').check()
    await ready()
    await el('[data-cw-layer="task"]').check()
    await ready()
    await mode('month')
    await cmd('left').click()
    assert.ok(await el('.cw-left').isHidden())
    await cmd('left').click()
    await cmd('right').click()
    assert.ok(await el('.cw-detail').isHidden())
    await cmd('right').click()
    await el('[data-cw="manage"]').click()
    await el('[data-editor="create"]').click()
    await el('#cw-editor [name=name]').fill('个人成长')
    await el('#cw-editor [type=submit]').click()
    await el('.cw-choice').filter({hasText:'个人成长'}).waitFor()
    await el('#toast.visible').waitFor({state:'hidden'})

    for (const [width,height] of sizes) {
      await p.setViewportSize({width,height})
      for (const view of ['month','week','3day','4day','day','agenda','year']) {
        const before = requests.length
        await mode(view)
        if (view==='year') {
          assert.deepEqual(requests.slice(before).map(r=>r.pathname),['/api/calendar/density'])
          assert.equal(await el('.cv-month-title').count(),12)
          assert.equal(await el('.cv-year-grid button').count(),366)
        }
        const geometry = await p.evaluate(()=>{
          const get = s=>document.querySelector(s)
          const r = get('.cw-stage').getBoundingClientRect()
          const b = get('#bottom').getBoundingClientRect()
          const scroller = get('[data-cw-scroll]')
          const top = get('.cw-bar')
          const center = document.elementFromPoint(r.x+r.width/2,r.y+r.height/2)
          return [document.documentElement.scrollWidth<=innerWidth,document.documentElement.scrollHeight<=innerHeight+1,
            r.width>=300, r.height>350, r.bottom <= (b.height?b.top:innerHeight), top.scrollWidth<=top.clientWidth+1,
            !!center.closest('.cw-stage'), scroller.hasAttribute('data-cw-clock') || scroller.scrollWidth<=scroller.clientWidth+1]
        })
        assert.ok(geometry.every(Boolean),width+' '+view+' '+geometry)
        if (view==='week' && width>=1024) {
          const fits=await el('[data-cw-clock]').evaluate(el=>el.scrollWidth<=el.clientWidth+1)
          assert.ok(fits,width+' 周视图应完整显示七天')
        }
        await snap(width+'x'+height+'-'+view)
        if (['week','3day','4day','day'].includes(view)) {
          const scroll = await el('[data-cw-clock]').evaluate(el=>{
            const y=el.querySelector('.cv-head').getBoundingClientRect().top
            el.scrollTop=el.scrollHeight
            return [el.scrollTop,el.querySelector('.cv-head').getBoundingClientRect().top-y]
          })
          assert.ok(scroll[0]>500 && Math.abs(scroll[1])<1)
        }
      }
      await el('.cv-year-grid [data-cw-date="'+day+'"]').click()
      await ready()
      assert.equal(await el('[data-cw-view]').inputValue(),'day')
      await mode('month')
      await el('.cv-date[data-cw-day="'+day+'"]').click()
      await ready()
      await el('.cw-detail').waitFor()
      if (width < 1400) {
        assert.equal(await el('.cw-detail').getAttribute('aria-modal'),'true')
        assert.ok(await el('.cw-detail').evaluate(el=>el.contains(document.activeElement)))
      }
      assert.ok((await el('.cw-items').innerText()).includes(long))
      await snap(width+'x'+height+'-details')
      await el('.fortune').scrollIntoViewIfNeeded()
      await closeOverlay()
      await open('left')
      await snap(width+'x'+height+'-layers')
      await cmd('forward').click()
      await el('[data-cw-pick="2028-03-15"]').click()
      await ready()
      assert.ok(p.url().endsWith('2028-03-15'))
      await el('[data-act=jump]').click()
      await p.fill('#jump [name=date]',day)
      await p.click('#jump .primary')
      await ready()
      assert.ok(p.url().endsWith(day))
      console.log('布局通过',width,height)
    }
    await mode('agenda')
    await cmd('prev').click()
    await ready()
    assert.ok(p.url().endsWith('2028-02-01'))
    await cmd('next').click()
    await ready()
    assert.ok(p.url().endsWith(day))
    await mode('day')
    await el('[data-cw-time="13:00"]').click()
    await p.fill('#cw-editor [name=title]','午餐预约')
    await snap('phone-editor')
    p.once('dialog',d=>d.dismiss())
    await p.evaluate(()=>{location.hash='home'})
    await p.waitForURL('**/#calendar/day/'+day)
    assert.equal(await p.inputValue('#cw-editor [name=title]'),'午餐预约')
    // 在服务端已提交后丢弃第一次响应，必须按同号、同内容重试。
    const attempts = []
    await p.route('**/api/calendar/events/create',async route=>{
      attempts.push(route.request().postDataJSON())
      const response = await route.fetch()
      assert.equal(response.status(),200)
      if (attempts.length === 1) return route.abort()
      assert.equal((await response.json()).replayed,true)
      await route.fulfill({response})
    },{times:2})
    await el('#cw-editor [type=submit]').click()
    await el('.cwe-preview').filter({hasText:'跨月出行'}).waitFor()
    await el('[data-editor=proceed]').click()
    await el('[data-editor=retry]').click()
    await el('.cv-block').filter({hasText:'午餐预约'}).waitFor()
    assert.equal(attempts.length,2)
    assert.deepEqual(attempts[0],attempts[1])
    const afterRetry = await api('calendar/range?from='+day+'&until=2028-03-01')
    assert.equal(afterRetry.items.filter(i=>i.title==='午餐预约').length,1)
    await el('.cv-block').filter({hasText:'午餐预约'}).click()
    await el('[data-editor=edit]').click()
    await p.fill('#cw-editor [name=title]','午餐改约')
    await el('#cw-editor [type=submit]').click()
    await el('[data-editor=proceed]').click()
    await el('.cv-block').filter({hasText:'午餐改约'}).waitFor()
    const read = await api('calendar/range?from='+day+'&until=2028-03-01')
    assert.equal(read.items.filter(i=>i.title==='午餐改约').length,1)
    const lunch = read.items.find(i=>i.title==='午餐改约')
    await el('.cv-block').filter({hasText:'午餐改约'}).click()
    await el('[data-editor=edit]').click()
    await p.fill('#cw-editor [name=title]','保留我的输入')
    await post('events/update',{calendarId,id:lunch.sourceId,version:lunch.version,scope:'one',
      title:'其他设备更新',timezone:'Asia/Shanghai',startDate:day,endDate:day,startTime:'13:00',endTime:'14:00'})
    const conflict = p.waitForResponse(r=>r.url().endsWith('/calendar/preview'))
    await el('#cw-editor [type=submit]').click()
    assert.equal((await conflict).status(),409)
    await el('#cw-editor output').filter({hasText:'请保留输入'}).waitFor()
    assert.equal(await p.inputValue('#cw-editor [name=title]'),'保留我的输入')
    p.once('dialog',d=>d.accept())
    await p.keyboard.press('Escape')
    await el('#cw-editor').waitFor({state:'hidden'})
    await p.route('**/api/calendar/range?*',route=>route.abort(),{times:1})
    await cmd('next').click()
    await el('.cw-stage [role=alert] [data-cw=retry]').click()
    await ready()
    await cmd('prev').click()
    await ready()
    await el('.cv-block').filter({hasText:'其他设备更新'}).waitFor()

    await mode('month')
    let release,started
    const wait=new Promise(resolve=>{release=resolve})
    const intercepted=new Promise(resolve=>{started=resolve})
    await p.route('**/api/calendar/range?*',async route=>{
      const response=await route.fetch()
      started()
      await wait
      await route.fulfill({response}).catch(()=>{})
    },{times:1})
    await cmd('next').click()
    await intercepted
    await cmd('next').click()
    await ready()
    release()
    await el('.cv-selected [data-cw-day="2028-04-29"]').waitFor()
    await p.goBack()
    await ready()
    await el('.cv-selected [data-cw-day="2028-03-29"]').waitFor()
    await cmd('today').click()
    await ready()
    await el('.cv-selected [aria-current=date]').waitFor()
    for(let i=0;i<3;i++) {
      await el('#bottom [data-act="go:home"]').click()
      await el('#cw').waitFor({state:'detached'})
      assert.equal(await el('.cw-page,#cw-editor').count(),0)
      await el('#bottom [data-act="go:calendar"]').click()
      await ready()
      assert.equal(await el('#cw-editor').count(),1)
    }
    const count=requests.length
    await cmd('next').click()
    await ready()
    assert.equal(requests.slice(count).filter(r=>r.pathname.endsWith('/range')).length,1)
    await p.goto(url+'/#calendar/agenda/2031-05-25')
    await el('.cv-empty').waitFor()
    await el('#bottom [data-act="go:home"]').click()
    await el('#cw').waitFor({state:'detached'})
    await el('#bottom [data-act="go:calendar"]').click()
    await el('.cv-empty').waitFor()
    assert.ok(p.url().endsWith('#calendar/agenda/2031-05-25'))
    await p.goto(url+'/#calendar/month/2027-02-29')
    await ready()
    assert.ok(!p.url().endsWith('2027-02-29'))
    await p.goto(url+'/#calendar/classic')
    await el('.grid .now').waitFor()
    assert.deepEqual(errors,[])
    console.log('Calendar Workspace PASS',shots)
  } catch(e) {
    await snap('failure')
    console.error(p.url(),errors)
    throw e
  }
}

async function main(){
  fs.mkdirSync(shots,{recursive:true})
  console.log('临时目录',dir)
  const api=await start(process.argv[2],['-data',path.join(dir,'data')])
  const url=process.argv[3] && !process.argv[3].startsWith('--') ?
    await start(process.argv[3],['-api-port',new URL(api).port]) : api
  const browser=await chromium.launch({channel:'msedge',headless:true})
  try {
    if (process.argv.includes('--mobile')) await require('./calendar-mobile.cjs')(browser,url,shots)
    else if (process.argv.includes('--ai')) await require('./calendar-ai-smoke.cjs')(browser,url,shots)
    else if (process.argv.includes('--planning')) await require('./calendar-planning.cjs')(browser,url,shots)
    else if (process.argv.includes('--exchange')) await require('./calendar-exchange.cjs')(browser,url,shots)
    else if (process.argv.includes('--reminders')) await require('./calendar-reminders.cjs')(browser,url,shots)
    else if (process.argv.includes('--knowledge')) await require('./calendar-knowledge.cjs')(browser,url,shots)
    else if (process.argv.includes('--note')) await require('./calendar-note.cjs')(browser,url,shots)
    else if (process.argv.includes('--finance')) await require('./calendar-finance.cjs')(browser,url,shots)
    else if (process.argv.includes('--count')) await require('./calendar-count.cjs')(browser,url,shots)
    else if (process.argv.includes('--health')) await require('./calendar-health.cjs')(browser,url,shots)
    else if (process.argv.includes('--focus')) await require('./calendar-focus.cjs')(browser,url,shots)
    else if (process.argv.includes('--habit')) await require('./calendar-habit.cjs')(browser,url,shots)
    else if (process.argv.includes('--tasks')) await require('./calendar-tasks.cjs')(browser,url,shots)
    else if (process.argv.includes('--interactions')) await require('./calendar-interactions.cjs')(browser,url,shots)
    else await check(browser,url)
  } finally {await browser.close()}
}
main().catch(e=>{console.error(e);process.exitCode=1}).finally(()=>servers.forEach(p=>p.kill()))

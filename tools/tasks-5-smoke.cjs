const assert = require('node:assert/strict')

// 真实 HTTP 和 SQLite，模拟浏览器拒绝授权。
module.exports = async function taskSchedules(browser,url) {
  const page = await browser.newPage({viewport:{width:1366,height:880},hasTouch:true})
  page.setDefaultTimeout(6500)
  const errors = []
  page.on('pageerror',e => errors.push(e.message))
  page.on('dialog',d => d.accept())
  await page.addInitScript(() => {
    window.asks = 0
    window.Notification = class {
      static permission = 'default'
      static async requestPermission() { window.asks++; return this.permission = 'denied' }
    }
  })
  const api = async (suffix,data) => {
    const res = await page.request.fetch(url+'/api/tasks'+suffix,{method:data?'POST':'GET',data,headers:{Origin:url,'X-Daybook':'1'}})
    const body = await res.json()
    assert.equal(res.status(),200,JSON.stringify(body))
    return body
  }
  const row = id => '.tk-row[data-id="'+id+'"]'
  const sheet = page.locator('#task-schedule-dialog')
  const center = page.locator('#task-notices')
  const submit = async () => {
    await sheet.locator('.primary').click()
    await sheet.waitFor({state:'hidden'})
  }
  async function open(id) { await page.click(row(id)+' .tk-open') }
  try {
    const {instance,today,now} = await api('?limit=1')
    const name = '五期月末测试'
    const task = await api('',{title:name,dueDate:'2032-01-31',dueTime:'09:15',instance})
    const path = '/'+task.id
    await page.goto(url+'/#task')
    await open(task.id)
    await page.click('#task-repeat')
    // 同一帧关闭、重开，旧的异步 close 不应清空新请求。
    await sheet.evaluate(el => {
      el.close()
      document.querySelector('#task-repeat').click()
    })
    await sheet.locator('[name=unit]').waitFor()
    await page.setViewportSize({width:390,height:740})
    await page.waitForFunction(() => history.state?.taskFilter && history.state.taskLayer==='detail')
    await page.goBack()
    await sheet.waitFor({state:'hidden'})
    await page.waitForSelector('#task-detail:not([hidden])')
    await page.goBack()
    await page.waitForSelector('#task-detail',{state:'hidden'})
    await page.setViewportSize({width:1366,height:880})
    await open(task.id)
    await page.click('#task-repeat')
    await sheet.locator('[name=unit]').selectOption('month')
    await sheet.locator('[name=end]').selectOption('count')
    await sheet.locator('[name=count]').fill('3')
    await submit()
    const plan = await api(path+'/repeat')
    assert.equal(plan.instance,instance)
    assert.equal(plan.rule.monthDay,31)
    await page.click('#task-alerts')
    await sheet.locator('[name=minutes]').selectOption('15')
    await submit()
    await page.click('#task-alerts')
    await sheet.locator('[name=minutes]').selectOption('fixed')
    await sheet.locator('[name=date]').fill('2032-01-01')
    await sheet.locator('[name=time]').fill('09:00')
    await submit()
    assert.equal((await api(path+'/alerts')).items.length,2)
    await page.reload()
    await open(task.id)
    await page.selectOption('#task-repeat-scope','future')
    const saved = page.waitForResponse(r => r.url().endsWith('/api/tasks'+path) && r.request().method()==='POST')
    await page.fill('#task-detail [name=title]',name+'已改')
    const response = await saved
    assert.equal(response.request().postDataJSON().repeatScope,'future')
    assert.equal(response.status(),200)
    await page.click('#task-detail .tk-check')
    const nextTask = async () => (await api('?q='+encodeURIComponent(name)+'&includeDone=0')).items
    await page.waitForSelector('#task-undo')
    const first = await nextTask()
    assert.equal(first.length,1)
    assert.equal(first[0].dueDate,'2032-02-29')
    assert.equal(first[0].title,name+'已改')
    await page.waitForSelector(row(first[0].id))
    const reminders = (await api('/'+first[0].id+'/alerts')).items
    assert.deepEqual(reminders.map(a=>a.time),['09:00'])
    assert.equal(reminders[0].kind,'relative')
    await page.click('#task-undo')
    await page.waitForSelector(row(task.id))
    assert.deepEqual((await nextTask()).map(t=>t.id),[task.id])
    await page.click(row(task.id)+' .tk-check')
    await page.waitForSelector('#task-undo')
    const next = (await nextTask())[0]
    assert.equal((await api(path)).status,'done')
    assert.equal((await api(path)).dueDate,'2032-01-31')
    await open(next.id)
    await page.click('#task-repeat')
    await sheet.locator('[data-plan=stop]').click()
    await sheet.waitFor({state:'hidden'})
    assert.equal((await api('/'+next.id+'/repeat')).active,false)
    const due = await api('',{title:'站内提醒测试',instance,dueDate:today,dueTime:now})
    for (const minutes of [0,5,10]) {
      const t = await api('/'+due.id)
      await api('/'+due.id+'/alerts',{action:'add',instance,requestId:'browser5-'+due.id+'-'+minutes,version:t.version,kind:'relative',minutes})
    }
    await page.setViewportSize({width:320,height:640})
    await page.waitForFunction(() => history.state?.taskLayer==='detail')
    await page.reload()
    await page.click('#task-nav-toggle')
    await page.click('#task-inbox-alerts')
    assert.equal(await page.evaluate(()=>window.asks),0)
    await page.click('#task-permission')
    assert.equal(await page.evaluate(()=>window.asks),1)
    assert.equal(await page.isDisabled('#task-permission'),true)
    await page.goBack()
    await center.waitFor({state:'hidden'})
    await page.click('#task-inbox-alerts')
    assert.equal(await page.evaluate(()=>window.asks),1)
    assert.equal(await center.evaluate(el=>el.scrollWidth<=el.clientWidth+1),true)
    const deadline = Date.now()+30000
    let sent = []
    do {
      sent = (await api('/alerts?unread=1')).items.filter(a=>a.taskId===due.id)
      if (sent.length===3) break
      await new Promise(resolve=>setTimeout(resolve,600))
    } while (Date.now()<deadline)
    assert.equal(sent.length,3)
    await page.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')))
    const item = i => center.locator('[data-alert="'+sent[i].id+'"]')
    await item(0).locator('[data-notice=read]').click()
    await item(0).getByText(/已读/).waitFor()
    await item(1).locator('[data-notice=snooze]').click()
    await item(1).getByText(/已延后/).waitFor()
    await item(2).locator('[data-notice=dismiss]').click()
    await item(2).waitFor({state:'detached'})
    await item(0).waitFor()
    const latest = await api('/'+due.id)
    const edited = await api('/'+due.id,{title:'另一窗口已改名',version:latest.version,instance,requestId:'other-tab-'+due.id})
    await item(0).locator('[data-notice=open]').click()
    await page.waitForSelector('#task-detail [name=title]')
    assert.equal(await page.inputValue('#task-detail [name=title]'),edited.title)
    await page.waitForFunction(() => history.state?.taskLayer==='detail' && !history.state.taskFilter)
    await page.goBack()
    await page.waitForSelector('#task-detail',{state:'hidden'})
    assert.equal(new URL(page.url()).hash,'#task')
    await page.route('**/api/tasks/alerts',route => route.abort())
    await page.click('#task-nav-toggle')
    await page.click('#task-inbox-alerts')
    await center.locator('[data-retry]').waitFor()
    assert.equal(await center.locator('[data-notice]').count(),0)
    await page.unroute('**/api/tasks/alerts')
    await page.route('**/api/tasks/alerts',route => route.fulfill({json:{
      instance:'other-db',items:[{...sent[0],title:'其他实例'}],
    }}))
    await center.locator('[data-retry]').click()
    await center.getByText(/数据已切换/).waitFor()
    assert.equal(await page.isVisible('#task-arrival'),false)
    assert.equal(await center.locator('[data-notice]').count(),0)
    await page.unroute('**/api/tasks/alerts')
    await center.locator('[data-retry]').click()
    await item(0).getByText(edited.title).waitFor()
    await page.reload()
    const actual = (await api('/'+due.id+'/alerts')).items
    assert.equal(actual.filter(a=>a.snoozed && a.state==='pending').length,1)
    assert.equal(actual.filter(a=>a.dismissed).length,1)
    assert.equal(actual.filter(a=>a.read && !a.dismissed).length,1)
    // 本例设置了当前分钟截止的待办。完成后再交给复盘测试，避免采样中途自然逾期。
    const current = await api('/'+due.id)
    await api('/'+due.id,{instance,version:current.version,status:'done',requestId:'finish-alert-'+due.id})
    assert.equal((await api('/'+due.id)).status,'done')
    assert.deepEqual(errors,[])
    console.log('Task 5 passed: month-end, history, scope, multiple alerts, undo, stop, denial, resume, read, snooze, dismiss, open')
  } catch (err) {
    console.error('Task 5 diagnostic',page.url(),await page.evaluate(()=>[history.state,document.body.innerText.slice(0,400)]),errors,await page.locator('#task-schedule-dialog[open], #task-notices[open], #task-notice, .tk-save-error:not([hidden]), #task-toast').allTextContents())
    throw err
  } finally { await page.close() }
}

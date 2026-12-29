const assert = require('node:assert/strict')

// 仅供整站 smoke 启动的合成数据库使用。习惯和关联任务通过真实接口写入。
module.exports = async function habitSmoke(browser,url) {
  const p = await browser.newPage({viewport:{width:1366,height:840},hasTouch:true})
  p.setDefaultTimeout(6000)
  const errors = [], submitted = []
  p.on('pageerror',e=>errors.push(e.message))
  p.on('dialog',d=>d.accept())
  p.on('request',r=>{
    if (r.method()==='POST' && r.url().endsWith('/api/tasks/habits')) submitted.push(r.postDataJSON())
  })
  const send = async (suffix,data)=>{
    const res = await p.request.fetch(url+'/api/tasks'+suffix,{method:data?'POST':'GET',data,headers:{'X-Daybook':'1',Origin:url}})
    assert.ok(res.ok(),(await res.text()).slice(0,160))
    return res.json()
  }
  const act = name=>'[data-th="'+name+'"]'
  const field = name=>'#th-dialog [name="'+name+'"]'
  const fill = (name,value)=>p.fill(field(name),String(value))
  const choose = (name,value)=>p.selectOption(field(name),String(value))
  const save = async ()=>{
    await p.click('#th-dialog .primary')
    await p.waitForSelector('#th-dialog',{state:'hidden'})
  }
  const details = p.locator('#th-details')
  const control = name=>details.locator(act(name))
  const layout = async label=>{
    for (const width of [320,360,390,412,480,768,1024,1366,1920]) {
      await p.setViewportSize({width,height:740})
      const backgrounds = new Set()
      for (const colorScheme of ['dark','light']) {
        await p.emulateMedia({colorScheme})
        await p.locator('html[data-theme='+colorScheme+']').waitFor()
        // 跟随系统由 matchMedia 的 change 事件更新，等待页面切换后再采样背景。
        await p.locator('body[data-habit-mode="'+colorScheme+'"]').waitFor()
        backgrounds.add(await p.locator('#tasks').evaluate(el=>getComputedStyle(el).backgroundColor))
        const bad = await p.evaluate(()=>[...document.querySelectorAll('html,#tasks,.th-habits,.th-list,#th-details,#th-dialog,.th-days,.th-week')]
          .filter(e=>e.offsetWidth && e.scrollWidth>e.clientWidth+1).map(e=>[e.id,e.className,e.scrollWidth,e.clientWidth]))
        assert.deepEqual(bad,[],label+width+' '+JSON.stringify(bad))
      }
      assert.equal(backgrounds.size,2,label+' '+width+'px 主题背景未切换')
    }
  }
  try {
    const {instance,today} = await send('?limit=1')
    const task = await send('',{instance,title:'阅读打卡关联资料'})
    const second = await send('/habits',{instance,requestId:'habit-review-second',action:'create',
      habit:{name:'第二个习惯',startDate:today,goal:{kind:'daily',target:1}}})
    await p.goto(url+'/#habit')
    await p.click('#th-add')
    await fill('name','每日阅读 · 专项回归')
    await choose('kind','quantity')
    await fill('target','8.5')
    await fill('unit','页')
    await fill('startDate',(+today.slice(0,4)-1)+'-01-01')
    await choose('taskId',task.id)
    await p.click(act('alarm'))
    await fill('time','12:30')
    await layout('form')
    await save()
    const created = (await send('/habits')).items.find(h=>h.taskId===task.id)
    assert.equal(created.reminders[0].time,'12:30')
    assert.equal(created.goal.target,8.5)
    const row = p.locator('[data-th-id="'+created.id+'"]')
    const record = async ()=>(await send('/habits')).items.find(h=>h.id===created.id)
    await layout('list')
    // 已提交后中断响应，重放原请求不能重复记账。
    await p.route('**/api/tasks/habits',async route=>{
      if (route.request().method()!=='POST') return route.continue()
      const result = await route.fetch()
      assert.ok(result.ok())
      await route.abort()
    },{times:1})
    await row.locator(act('check')).dblclick()
    await p.click(act('retry'))
    await row.locator('progress[value="1"]').waitFor()
    assert.deepEqual(submitted.at(-2),submitted.at(-1))
    assert.equal((await record()).day.amount,1)
    await row.locator(act('entry')).click()
    await fill('amount','8.5')
    await choose('action','check')
    assert.equal(await p.inputValue(field('amount')),'8.5')
    await choose('action','set')
    assert.equal(await p.inputValue(field('amount')),'8.5')
    await fill('note','读到第二章')
    await save()
    // 模拟点击详情后网络变慢，窗口重新激活不得以列表刷新抢占详情请求。
    let release
    const gate = new Promise(resolve=>{ release = resolve })
    await p.route('**/api/tasks/habits?*',async route=>{ await gate; await route.continue() },{times:1})
    await row.locator(act('open')).click()
    const active = p.waitForResponse(r=>r.url().endsWith('/api/info'))
    await p.evaluate(()=>window.dispatchEvent(new Event('focus')))
    await active
    release()
    await details.waitFor()
    await layout('detail')
    await control('entry').click()
    await layout('entry')
    await choose('action','check')
    await fill('amount','1.125')
    await save()
    assert.equal((await record()).day.amount,9.625)
    assert.equal((await record()).day.note,'读到第二章')
    // 外部修改选中习惯 A，当前页打卡另一习惯 B 后 A 的摘要和历史必须一致。
    await send('/habits',{instance,requestId:'habit-review-other',action:'set',id:created.id,
      date:today,version:(await record()).version,amount:9.625,note:'外部更新的备注'})
    await p.click('[data-th-id="'+second.id+'"] '+act('check'))
    await details.locator('.th-record').filter({hasText:'外部更新的备注'}).waitFor()
    await p.waitForSelector('.th-grid:not([aria-busy])')
    await control('cancel').click()
    await row.locator('progress[value="0"]').waitFor()
    assert.equal((await record()).day.amount,0)
    await control('prev-month').click()
    await p.waitForFunction(day=>document.querySelector('#th-date').value!==day,today)
    const prior = await p.inputValue('#th-date')
    await control('check').click()
    await row.locator('progress[value="1"]').waitFor()
    assert.equal((await send('/habits?id='+created.id)).history[0].date,prior)
    await control('archive').click()
    await details.waitFor({state:'hidden'})
    assert.equal((await record()).archived,true)
    await p.click('#th-archive')
    await row.locator(act('open')).click()
    await control('restore').click()
    await details.waitFor({state:'hidden'})
    await p.reload()
    await row.locator(act('open')).click()
    await details.locator('.th-record').waitFor()
    await control('edit').click()
    await fill('name','阅读与笔记 · 专项回归')
    await choose('kind','weekdays')
    await fill('target','1')
    await save()
    await details.locator('h2').filter({hasText:'阅读与笔记'}).waitFor()
    assert.deepEqual((await record()).goal.weekdays,[1,2,3,4,5])
    assert.equal((await send('/habits?id='+created.id)).history[0].goal.unit,'页')
    await p.setViewportSize({width:320,height:716})
    await control('edit').tap()
    await p.goBack()
    await p.locator('#th-dialog').waitFor({state:'hidden'})
    await control('delete').tap()
    await details.waitFor({state:'hidden'})
    assert.equal(await record(),undefined)
    assert.equal((await send('/'+task.id)).id,task.id)
    const other = (await send('/habits')).items.find(h=>h.id===second.id)
    await send('/habits',{instance,requestId:'habit-review-delete',action:'delete',id:other.id,version:other.version})
    assert.deepEqual(errors,[])
    console.log('Task 7 habits passed: linked task, quantity, retry, cancel, backfill, archive, restore, history, edit, delete, mobile back, 9 widths x 2 themes')
  } catch(err) {
    console.error('Habit smoke',errors,await p.evaluate(()=>[location.hash,document.querySelector('.th-status')?.textContent,document.querySelector('#th-dialog[open]')?.innerText]))
    throw err
  } finally { await p.close() }
}

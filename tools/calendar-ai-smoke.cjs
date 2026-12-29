const assert=require('node:assert/strict')
const http=require('node:http')
const sourceTest=require('./calendar-source.cjs')

// 由 calendar-workspace-smoke.cjs --ai 在随机端口、临时数据库运行。只连接本进程的模型替身。
module.exports=async function calendarAI(browser,url,shots) {
  const calls=[]
  let intent,hold
  const model=http.createServer(async(req,res)=>{
    let raw=''
    for await (const chunk of req) raw+=chunk
    calls.push(JSON.parse(raw).messages)
    const content=typeof intent==='string'?intent:JSON.stringify(intent)
    if (hold) await hold()
    res.end(JSON.stringify({message:{role:'assistant',content},done:true}))
  })
  await new Promise(resolve=>model.listen(0,'127.0.0.1',resolve))
  try {
    await sourceTest(browser,url,shots,'ai',async({p,el,api,instance,calendar,ready,snap,mobile})=>{
      const prefs=await api('calendar/preferences')
      const zone='Asia/Shanghai'
      const dates=new Intl.DateTimeFormat('sv-SE',{timeZone:zone})
      const future=n=>dates.format(new Date(Date.now()+86400000*n))
      const day=future(4),until=future(5)
      await api('calendar/preferences',{instance,requestId:'p9-prefs',version:prefs.version,timezone:zone,
        defaultCalendarId:prefs.defaultCalendarId,workStart:'09:00',workEnd:'18:00',workWeek:127,defaultMinutes:60})
      const configure=name=>api('assistant',{action:'model-service',provider:'ollama',
        baseUrl:'http://127.0.0.1:'+model.address().port,model:name})
      const items=async()=> (await api('calendar/range?from='+day+'&until='+future(14)+'&zone='+zone+'&sources=event')).items
      const tasks=async()=> (await api('tasks?limit=100')).items
      const dialog=el('#cw-source')
      const btn=k=>dialog.locator('fieldset [data-source-action="'+k+'"]')
      const field=k=>dialog.locator('[name="'+k+'"]')
      const text=dialog.locator('[data-ai-text]')
      const row=dialog.locator('[data-ai-row]')
      const open=async()=>{
        if (!await el('[data-cw=ai]').isVisible()) await el('.cw-bar [data-cw=left]').click()
        await el('[data-cw=ai]').click()
        await el('#cw-source[open]').waitFor()
      }
      const close=async(discard=false)=>{
        if (discard) p.once('dialog',d=>d.accept())
        await p.keyboard.press('Escape')
        await dialog.waitFor({state:'hidden'})
        await ready()
      }
      const check=async label=>{
        assert.ok(await dialog.evaluate(d=>d.scrollWidth<=d.clientWidth+1 && d.getBoundingClientRect().bottom<=innerHeight+1))
        await snap(label)
      }
      const checkAction=async(name,label)=>{
        await btn(name).scrollIntoViewIfNeeded()
        await btn(name).click({trial:true})
        await check(label)
      }
      const posted=async(action,status=200,endpoint='preview')=>{
        const [r]=await Promise.all([p.waitForResponse(r=>r.url().endsWith('/api/calendar/ai/'+endpoint)),action()])
        assert.equal(r.status(),status,(await r.text()).slice(0,200))
        return r.json()
      }
      const send=async(prompt,result,status=200)=>{
        intent=result
        const n=calls.length
        await text.fill(prompt)
        const answer=await posted(()=>text.press('Control+Enter'),status)
        assert.equal(calls.length,n+1)
        assert.deepEqual(calls[n].map(m=>m.role),['system','user'])
        assert.equal(calls[n][1].content,prompt)
        if (status===200) await dialog.locator('.cw-ai-result').waitFor()
        return answer
      }
      const save=async()=>{
        const result=await posted(()=>btn('save').click(),200,'confirm')
        await dialog.getByText('已保存 1 项').waitFor()
        await close()
        return result.ids[0]
      }
      await calendar(day)
      await open()
      await btn('close').click()
      await el('.cv-column [data-cw-time="14:00"]').click()
      await el('#cw-editor [name=title]').fill('手工安排私密事项')
      await el('#cw-editor [type=submit]').click()
      await el('#cw-editor').waitFor({state:'hidden'})
      await ready()
      assert.equal((await items()).length,1)
      assert.equal(calls.length,0)
      await configure('calendar-smoke')
      await open()
      await text.waitFor()
      assert.match(await dialog.innerText(),/calendar-smoke/)
      assert.match(await dialog.innerText(),/只发送本次输入/)
      assert.equal(calls.length,0)
      await check('privacy')
      await send('格式错误','invalid-json',422)
      assert.equal(await text.inputValue(),'格式错误')
      await send(day+'下午两点开例会，每周重复两次',{kind:'event',title:'例会',date:day,time:'14:00',
        frequency:'weekly',count:2})
      assert.ok(await row.isDisabled())
      assert.equal(await btn('save').count(),0)
      assert.equal((await items()).length,1)
      await check('conflict')
      await dialog.locator('summary').click()
      await field('time').fill('16:00')
      await field('title').fill('例会 <校对>')
      assert.ok(await dialog.locator('.cw-ai-result').isHidden())
      const edited=await posted(()=>btn('revise').click())
      assert.equal(edited.intent.time,'16:00')
      assert.equal(calls.length,2)
      await row.waitFor()
      assert.ok(!await row.isChecked() && await btn('save').isDisabled())
      await row.check()
      await check('repeat')
      // 已落库但首个回执丢失，重试同一份确认，核对真实实例数。
      let first
      await p.route('**/api/calendar/ai/confirm',async r=>{
        first=r.request().postDataJSON()
        const response=await r.fetch()
        assert.equal(response.status(),200,(await response.text()).slice(0,120))
        await r.abort()
      },{times:1})
      await btn('save').click()
      const replay=await posted(()=>dialog.locator('[data-source-action=retry]').click(),200,'confirm')
      assert.equal(replay.replayed,true)
      assert.deepEqual(first,{instance,token:edited.token,confirmed:true,selected:[edited.rows[0].id]})
      await dialog.getByText('已保存 1 项').waitFor()
      await close()
      assert.equal((await items()).filter(i=>i.title==='例会 <校对>').length,2)
      await open()
      const queries=[
        ['查询下午两点起一小时的日程',{kind:'agenda',date:day,after:'14:00',duration:60}],['空闲时间',{kind:'free',date:day}],
        ['检查下午两点起一小时的冲突',{kind:'conflicts',date:day,after:'14:00',duration:60}],['周复盘',{kind:'review',date:day}],
        ['今日安排',{kind:'today'}],['明日安排',{kind:'tomorrow'}],
      ]
      for (const [input,result] of queries) {
        const data=await send(input,result)
        assert.equal(data.intent.kind,result.kind)
        assert.equal(await btn('save').count(),0)
        if (result.duration) {
          const n=calls.length
          assert.match(await dialog.innerText(),/手工安排私密事项/)
          await dialog.locator('summary').click()
          assert.equal(await field('duration').inputValue(),'60')
          await field('after').fill('16:00')
          const revised=await posted(()=>btn('revise').click())
          assert.equal(revised.intent.duration,60)
          assert.match(revised.lines.join(' '),/例会 <校对>/)
          assert.equal(calls.length,n)
        }
        if (result.kind==='free') await check('free')
        await btn('back').click()
      }
      await close(true)
      await mobile()
      await open()
      const title='准备报告'
      await send('新增待办'+title,{kind:'task',title})
      assert.equal((await tasks()).length,0)
      await dialog.locator('summary').click()
      await field('dueDate').fill(until)
      await field('duration').fill('45')
      await field('priority').selectOption('3')
      await checkAction('revise','task')
      await posted(()=>btn('revise').click())
      await row.check()
      await save()
      const task=(await tasks()).find(t=>t.title===title)
      assert.deepEqual([task.priority,task.estimateMinutes,task.dueDate],[3,45,until])
      assert.ok(!task.timeBlock)
      const other=await api('tasks',{instance,requestId:'task-other',title:'次要任务',body:'不出站的正文',priority:1})
      await open()
      await send('安排上午的待办',{kind:'schedule',date:day,until:day,after:'09:00',before:'12:00'})
      assert.equal(await row.count(),2)
      const beforeEdit=calls.length
      await dialog.locator('summary').click()
      assert.equal(await field('habitMinutes').inputValue(),'10')
      await field('habitMinutes').fill('20')
      const plan=await posted(()=>btn('revise').click())
      assert.equal(plan.intent.habitMinutes,20)
      assert.equal(calls.length,beforeEdit)
      assert.equal(await row.count(),2)
      assert.equal(await dialog.locator('[data-ai-row]:checked').count(),0)
      await dialog.locator('.cw-ai-row').filter({hasText:title}).locator('input').check()
      await checkAction('save','schedule')
      await save()
      const read=id=>api('tasks/'+id+'?instance='+instance)
      const applied=await read(task.id)
      assert.equal(applied.dueDate,until)
      assert.equal(applied.timeBlock.endAt-applied.timeBlock.startAt,2700)
      assert.ok(!(await read(other.id)).timeBlock)
      assert.doesNotMatch(JSON.stringify(calls),/手工安排私密事项|不出站的正文|次要任务|例会 <校对>/)
      await open()
      await send('添加日程取消测试',{kind:'event',title:'取消测试',date:day,time:'17:00',duration:30})
      await row.check()
      await configure('calendar-smoke-new')
      await posted(()=>btn('save').click(),409,'confirm')
      assert.equal((await items()).length,3)
      await btn('back').click()
      await btn('reload').click()
      await dialog.getByText(/calendar-smoke-new/).waitFor()
      assert.equal(await text.inputValue(),'添加日程取消测试')
      await close(true)
      await open()
      let entered,release
      const started=new Promise(resolve=>{entered=resolve})
      const paused=new Promise(resolve=>{release=resolve})
      hold=()=>{entered();return paused}
      await text.fill('添加日程取消测试')
      await btn('parse').click()
      await started
      p.once('dialog',d=>d.dismiss())
      await p.keyboard.press('Escape')
      assert.equal(await text.inputValue(),'添加日程取消测试')
      await close(true)
      await open()
      hold=null
      release()
      await text.waitFor()
      assert.equal(await text.inputValue(),'')
      await send('手机查日程',{kind:'agenda',date:day})
      await check('agenda')
      await close()
      assert.equal((await items()).length,3)
    })
  } finally {
    model.closeAllConnections()
    model.close()
  }
}

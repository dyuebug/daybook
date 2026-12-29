const assert = require('node:assert/strict')

module.exports = (...args) => require('./calendar-source.cjs')(...args, 'reminders',
  async ({p,api,instance,calendar,el,ready,snap,mobile}) => {
    const day='2090-04-16'
    const {defaultCalendarId:calendarId}=await api('calendar/preferences')
    const settings=await api('settings')
    // 仅在没有任何通知渠道的临时测试库中设置。事件在远期，不触发外发或连接测试。
    assert.deepEqual(settings.channels,{})
    const {id}=await api('calendar/events/create',{instance,calendarId,requestId:'reminder-test',
      title:'项目回顾与下一阶段安排',allDay:true,startDate:day,endDate:'2090-04-17',
      rule:{frequency:'daily',count:2}})
    const read=()=>api('calendar/reminders?occurrenceId='+day+'&id='+id)
    const open=async()=>{
      await el('.cv-belt [data-cw-open^="event:"]').filter({hasText:'项目回顾'}).click()
      await el('[data-editor=reminders]').click()
    }
    const button=key=>el('#cw-source [data-source-action="'+key+'"]')
    const save=async()=>{
      const result=p.waitForResponse(r=>r.url().endsWith('/api/calendar/reminders')&&r.request().method()==='POST')
      await button('save').click()
      assert.equal((await result).status(),200)
      await el('#cw-source[open]').waitFor({state:'hidden'})
      await ready()
    }
    await calendar(day)
    await open()
    await el('#cw-source a[href="#settings"]').waitFor()
    await button('close').click()
    await api('settings',{action:'connect',kind:'email',config:{host:'localhost',port:465,
      username:'test',password:'test',from:'test@example.invalid',to:'test@example.invalid'}})
    try {
      await open()
      await button('add').click()
      await button('add').click()
      await el('.cw-rule [name=value]').last().fill('1')
      await el('.cw-rule [name=clock]').last().fill('08:15')
      await snap('edit')
      await save()
      const saved=await read()
      assert.equal(saved.rules.length,2)
      assert.equal(saved.rules[1].clock,'08:15')
      assert.match(saved.times[1],/^2090-04-15 08:15/)
      await el('.cv-belt [data-cw-open^="event:"]').filter({hasText:'项目回顾'}).click()
      await el('[data-editor=edit]').click()
      await el('[data-editor=one]').click()
      await el('#cw-editor [name=startDate]').fill('2090-04-19')
      await el('#cw-editor [name=endDate]').fill('2090-04-19')
      await el('#cw-editor button[type=submit]').click()
      await el('.cwe-preview').filter({hasText:'2090-04-18 08:15'}).waitFor()
      assert.deepEqual((await read()).times,saved.times)
      await snap('reschedule')
      await el('[data-editor=proceed]').click()
      await el('#cw-editor[open]').waitFor({state:'hidden'})
      await ready()
      assert.match((await read()).times[1],/^2090-04-18 08:15/)
      await calendar('2090-04-19')
      await mobile()
      await p.reload()
      await ready()
      await open()
      await el('.cw-rule').last().waitFor()
      assert.equal(await el('.cw-rule [name=clock]').last().inputValue(),'08:15')
      assert.ok(await el('#cw-source').evaluate(d=>d.scrollWidth<=d.clientWidth+1))
      await snap('mobile')
      await button('remove-1').click()
      await button('remove-2').click()
      await save()
      assert.deepEqual((await read()).rules,[])
    } finally {await api('settings',{action:'disconnect',kind:'email'})}
  })

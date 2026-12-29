const assert=require('node:assert/strict')
const fs=require('node:fs/promises')
module.exports=(...args)=>require('./calendar-source.cjs')(...args,'exchange',async({p,api,calendar,el,ready,snap,mobile})=>{
  const file={name:'会议.ics',mimeType:'text/calendar',buffer:Buffer.from([
    'BEGIN:VCALENDAR','VERSION:2.0','BEGIN:VEVENT','UID:browser-ics',
    'SUMMARY:例会 <工作>','LOCATION:私人会议室','DESCRIPTION:会议说明',
    'DTSTART;VALUE=DATE:20280229','RRULE:FREQ=DAILY;COUNT=3','EXDATE;VALUE=DATE:20280301','END:VEVENT',
    'BEGIN:VEVENT','UID:unsupported','SUMMARY:未知规则','DTSTART;VALUE=DATE:20280229','RRULE:FREQ=DAILY;BYSETPOS=2',
    'END:VEVENT','END:VCALENDAR','',
  ].join('\r\n'))}
  const action=k=>el('#cw-source [data-source-action="'+k+'"]').click()
  const open=async()=>{
    const button=el('[data-cw=exchange]')
    if (!await button.isVisible()) await el('.cw-bar [data-cw=left]').click()
    await button.click()
    await el('[data-ics-file]').waitFor()
  }
  const preview=async()=>{
    await el('[data-ics-file]').setInputFiles(file)
    await action('preview')
    await el('[data-ics-row]').first().waitFor()
    assert.equal(await el('[data-ics-row]').count(),2)
    assert.match(await el('#cw-source').innerText(),/不支持.*未知规则/)
  }
  const range=async()=>(await api('calendar/range?from=2028-02-29&until=2028-03-03&zone=UTC')).items.filter(i=>i.title==='例会 <工作>')
  await calendar('2028-02-29')
  await open()
  await preview()
  await snap('preview')
  await p.keyboard.press('Escape')
  assert.equal((await range()).length,0)
  await open()
  await preview()
  const calls=[]
  p.on('request',r=>{if (r.url().endsWith('/ics/confirm')) calls.push(r.postDataJSON())})
  await p.route('**/api/calendar/ics/confirm',async route=>{
    const res=await route.fetch()
    assert.equal(res.status(),200)
    await route.abort('failed')
  },{times:1})
  await action('confirm')
  await action('retry')
  await el('#cw-source').waitFor({state:'hidden'})
  await ready()
  assert.equal(calls.length,2)
  assert.deepEqual(calls[0],calls[1])
  assert.deepEqual((await range()).map(i=>i.occurrenceId),['2028-02-29','2028-03-02'])
  await p.reload()
  await ready()
  await el('.cv-belt [data-cw-open^="event:"]').waitFor()
  await mobile()
  await open()
  await preview()
  assert.match(await el('#cw-source').innerText(),/已存在/)
  assert.equal(await el('[data-source-action=confirm]').count(),0)
  await snap('duplicate')
  await action('back')
  await snap('options')
  for (const include of [false,true]) {
    await el('[data-ics-location]').setChecked(include)
    const download=p.waitForEvent('download')
    await action('export')
    const text=await fs.readFile(await (await download).path(),'utf8')
    assert.equal(text.includes('私人会议室'),include)
    assert.ok(!text.includes('会议说明')&&!text.includes('未知规则'))
    assert.match(text,/UID:browser-ics\r\n/)
    assert.match(text,/EXDATE;VALUE=DATE:20280301/)
  }
})

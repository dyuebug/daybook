// node tools/habit-legacy-smoke.cjs <v7 单程序> <当前单程序>，需 sqlite3 命令。
// 源库由旧程序在本轮空目录创建。仅在停服后用只读连接核对原件。
const {chromium}=require('playwright')
const {spawn,execFileSync}=require('node:child_process')
const {once}=require('node:events')
const fs=require('node:fs')
const path=require('node:path')
const assert=require('node:assert/strict')
const {start,client}=require('./habit-home-smoke.cjs')
const root=path.resolve(__dirname,'..')
const artifacts=path.join(root,'artifacts')
fs.mkdirSync(artifacts,{recursive:true})
const dir=fs.mkdtempSync(path.join(artifacts,'habit-legacy-'))
console.log(dir)
const [legacy,current]=process.argv.slice(2).map(p=>path.resolve(p))
const query=sql=>JSON.parse(execFileSync('sqlite3',['-readonly','-json',path.join(dir,'daybook.db'),sql],
  {encoding:'utf8',windowsHide:true}).trim() || '[]')
const rows=()=>query('SELECT * FROM records ORDER BY id')
async function serve(exe,check) {
  const app=spawn(exe,['-port','0','-data',dir],{cwd:root,windowsHide:true})
  const stopped=once(app,'close')
  try {
    const url=await start(app)
    await check(client(url),url)
  } finally { app.kill(); await stopped }
}

async function run() {
  let instance,date,habit
  const health=[
    {kind:'water',title:'喝水',amount:265.5},
    {kind:'weight',title:'体重',amount:62.5},
    {kind:'weight',title:'体重',amount:63.1},
    {kind:'sport',title:'晨间骑行',amount:27,distance:5.2,kcal:210},
    {kind:'med',title:'旧用药',tag:'半片'},
  ]
  await serve(legacy,async(api,url)=>{
    const data=await api('tasks/habits')
    instance=data.instance
    date=data.today
    const save=async(route,body)=>{
      const res=await fetch(url+'/api/'+route,{method:'POST',headers:{Origin:url,'X-Daybook':'1',
        'Content-Type':'application/json'},body:JSON.stringify(body)})
      if (!res.ok) throw Error(route+' '+res.status+' '+await res.text())
      return res.json()
    }
    habit=await save('save',{kind:'habit',date,title:'升级前阅读'})
    await save('check',{id:habit.id,done:true,date})
    for (const [i,row] of health.entries()) {
      const record=await save('save',{...row,date,time:'00:0'+i})
      row.id=record.id
    }
  })
  assert.deepEqual(query('SELECT max(version) AS v FROM task_migrations'),[{v:7}])
  const before=rows()
  assert.equal(before.length,6)
  const entries=query('SELECT * FROM habit_entries')
  assert.equal(entries.length,1)
  console.log('PASS 旧版 API 生成 v7 原件和旧打卡')
  for (const pass of [1,2]) {
    await serve(current,async(api,url)=>{
      const day=await api('tasks/habits?view=day&id='+habit.id+'&date='+date)
      assert.equal(day.instance,instance)
      assert.equal(day.items[0].day.done,true)
      assert.deepEqual(day.events.map(e=>e.action),['legacy_daily'])
      for (const metric of new Set(health.map(r=>r.kind))) {
        const result=await api('health?view=summary&metric='+metric+'&from='+date+'&to='+date)
        assert.deepEqual(result.items.map(r=>r.id).sort(),health.filter(r=>r.kind===metric).map(r=>r.id).sort())
      }
      if (pass!==2) return
      const browser=await chromium.launch({channel:'msedge',headless:true})
      try {
        // 强制设备与服务端属于不同的自然日，日期和打卡归属仍以服务为准。
        const timezoneId=['Pacific/Kiritimati','Pacific/Honolulu'].find(timeZone=>
          new Intl.DateTimeFormat('sv-SE',{timeZone}).format(new Date())!==date)
        const page=await browser.newPage({viewport:{width:360,height:800},hasTouch:true,timezoneId})
        assert.notEqual(await page.evaluate(()=>new Date().toLocaleDateString('sv-SE')),date)
        page.setDefaultTimeout(8000)
        const errors=[]
        page.on('pageerror',e=>errors.push(e.message))
        await page.goto(url+'/#habit')
        const card=page.locator('[data-th-id="'+habit.id+'"]')
        await card.getByText('升级前阅读').waitFor()
        assert.equal(await page.inputValue('#th-date'),date)
        assert.match(await card.locator('[data-heat-date="'+date+'"]').getAttribute('aria-label'),/已达标/)
        for (const metric of new Set(health.map(r=>r.kind))) {
          await page.goto(url+'/#health/'+metric)
          for (const row of health.filter(r=>r.kind===metric)) {
            const item=page.locator('[data-hp-id="'+row.id+'"]')
            await item.waitFor()
            assert.ok((await item.innerText()).includes(date))
            assert.ok((await item.innerText()).includes(row.amount ? String(row.amount) : row.title))
          }
          await page.screenshot({path:path.join(dir,metric+'.png')})
        }
        assert.deepEqual(errors,[])
      } finally { await browser.close() }
    })
    assert.deepEqual(rows(),before)
    assert.deepEqual(query('SELECT * FROM habit_entries'),entries)
    assert.deepEqual(query('SELECT max(version) AS v FROM task_migrations'),[{v:10}])
    assert.deepEqual(query('SELECT count(*) AS n FROM task_time_blocks'),[{n:0}])
    assert.deepEqual(query('SELECT count(*) AS n FROM health_details'),[{n:5}])
    assert.deepEqual(query('SELECT count(*) AS n FROM habit_events'),[{n:1}])
    assert.deepEqual(query('PRAGMA integrity_check'),[{integrity_check:'ok'}])
    assert.deepEqual(query('PRAGMA foreign_key_check'),[])
    console.log('PASS v10 启动',pass,'原件、日汇总、事件、关联明细和完整性核对一致')
  }
  console.log('PASS 旧习惯热图与四种健康历史均可见')
}
run().catch(err=>{ console.error(err); process.exitCode=1 })

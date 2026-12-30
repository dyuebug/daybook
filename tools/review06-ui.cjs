// node tools/review06-ui.cjs before|after artifacts/<批次>/daybook.exe
// 基线只记录度量。after 复验交互、横屏操作区、长内容和定位稳定性。
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const stage = process.argv.splice(2,1)[0]
assert.ok(['before','after','dev'].includes(stage))
const folder = path.resolve(__dirname,'../artifacts/phase-review/phase-06/ui-'+stage)
fs.mkdirSync(folder,{recursive:true})
const shots = {}
const issues = []
const check = (value,name) => {if (!value) issues.push(name)}
require('./review04-fixture.cjs')(async ({p,url,instance,api})=>{
  const {today} = await api('info')
  const q = p.locator('#palette-query'), panel = p.locator('#palette')
  const source = p.locator('#palette-source')
  const key = '设计评审'
  const mode = name => panel.locator('[data-mode='+name+']').click()
  const settle = () => p.waitForFunction(()=>document.querySelector('#palette .pl-status') &&
    !document.querySelector('#palette [aria-busy=true]') && !document.querySelector('#palette .pl-status').textContent.includes('正在搜索'))
  const errors = []
  p.on('console',m=>{if(m.type()==='error' && !m.text().includes('Failed to load resource')) errors.push(m.text())})
  async function size(width,height,mode='light',density='comfortable',font='normal') {
    await p.setViewportSize({width,height})
    await p.evaluate(opts=>window.daybookAppearance.set(opts),{mode,density,font})
  }
  async function shot(name,save=true) {
    await p.waitForFunction(()=>[...document.querySelectorAll('#palette svg')].every(el=>!el.clientWidth||el.getBBox().width>0))
    const m = shots[name] = await p.evaluate(()=>{
      const box = s=>document.querySelector('#palette '+s)?.getBoundingClientRect()
      const dlg = document.querySelector('#palette')
      const list = document.querySelector('#pl-list')
      const pane = document.querySelector('#palette [data-capture]')
      const action = box('[type=submit]')
      const b = dlg?.getBoundingClientRect()
      return {width:innerWidth,height:innerHeight,theme:document.documentElement.dataset.theme,
        inputTop:box('#palette-query')?.top, row:box('[data-result]')?.height,
        panelBottom:b?.bottom,actionBottom:action?.bottom,
        actionVisible:!action||action.bottom<=b.bottom+1 && action.top>=b.top,
        overflow:Math.max(...[document.documentElement,dlg,list,pane,...document.querySelectorAll('#palette .pl-group,#palette .qc-form,#palette .pl-filters')]
          .filter(Boolean).map(el=>el.scrollWidth-el.clientWidth))}
    })
    check(m.overflow<=1 && !(m.panelBottom>m.height),name+' 溢出')
    if (save) await p.screenshot({path:path.join(folder,name+'.png'),animations:'disabled'})
    return m
  }
  async function close() {
    await p.keyboard.press('Escape')
    await panel.waitFor({state:'detached'})
  }
  async function create(kind) {
    await p.keyboard.press('Alt+Shift+a')
    await panel.locator('[data-create='+kind+']').tap()
    await panel.locator('[data-qc-fields]:enabled').waitFor()
  }
  await p.goto(url+'/#home')
  await p.waitForSelector('#quick-title')
  await size(1366,768)
  await p.locator('#top [data-act=search]').tap()
  await q.fill(key)
  await settle()
  await shot('empty-1366')
  await close()
  await api('save',{kind:'note',title:key+'纪要',body:'待确认的排期与验收范围。\n'+'跨模块记录，查阅后返回。\n'.repeat(45),date:today,requestId:undefined})
  for (let i=0;i<21;i++) await api('tasks',{instance,title:key+' · '+(i===20?'移动端与桌面端体验对照及上线检查清单ABC'.repeat(5):'第 '+(i+1)+' 轮'),
    body:i===20?'长内容与团队反馈。'.repeat(35):'核对原型与反馈，整理下一步安排。',dueDate:today})
  await p.reload()
  await p.waitForSelector('#quick-title')
  await p.keyboard.press('Control+k')
  await q.waitFor()
  await shot('entry-1366')
  await q.press('Tab')
  check(await source.evaluate(el=>el===document.activeElement),'Tab 到来源')
  await q.fill(key)
  await settle()
  for(const [width,height] of [[360,800],[390,844],[430,932],[768,1024],[844,390],[1024,768],[1280,800],[1366,768],[1440,900],[1920,1080]]) {
    await size(width,height,width===390||width===1440||height===390?'dark':'light')
    await shot('results-'+width)
  }
  for(const width of [1400,1399,1151,1150,981,980,801,800,741,740,621,620,581,580,320]) {
    await size(width,720,'dark','compact','large')
    await shot('compact-'+width,[320,980].includes(width))
  }
  await size(390,844,'dark')
  const top = (await q.boundingBox()).y
  await source.selectOption('task')
  await settle()
  await q.fill('查无此条')
  await settle()
  const empty = await shot('empty-390')
  check(Math.abs(top-empty.inputTop)<2,'空态搜索框跳动 '+(empty.inputTop-top))
  await q.fill(key)
  await settle()
  await mode('search')
  check(await q.inputValue()===key && await source.inputValue()==='task','重复点选当前页签清空条件')
  await mode('commands')
  await q.fill('主题')
  await mode('search')
  check(await q.inputValue()===key && await source.inputValue()==='task','切回搜索丢失条件')
  await source.selectOption('note')
  let release
  const stall = new Promise(resolve=>{release=resolve})
  await p.route('**/api/discover',async route=>{ await stall; await route.abort().catch(()=>{}) },{times:1})
  const waiting = p.waitForRequest('**/api/discover')
  await q.fill(key+'纪要')
  await waiting
  await shot('loading-390')
  release()
  await panel.locator('[data-page=retry]').waitFor()
  await shot('error-390')
  await panel.locator('[data-page=retry]').tap()
  await settle()
  await q.focus()
  await q.press('ArrowDown')
  await q.press('Enter')
  await panel.locator('[data-original=note]').waitFor()
  await shot('original-390')
  await p.keyboard.press('Escape')
  await q.waitFor()
  await close()
  await size(1366,768)
  await p.keyboard.press('Control+k')
  await p.route('**/api/discover',r=>r.request().postDataJSON().source==='note'?r.abort():r.continue())
  await q.fill(key)
  await settle()
  await shot('partial-1366')
  if (stage!=='before') {
    await panel.locator('.pl-problem').click()
    assert.equal(await panel.locator('[data-page=retry]').evaluate(el=>el===document.activeElement),true)
  }
  await p.unroute('**/api/discover')
  await panel.locator('[data-page=retry]').click()
  await settle()
  assert.equal(await panel.locator('[data-result][data-source=note]').count(),1)
  await mode('commands')
  await q.press('ArrowDown')
  await shot('commands-1366')
  await mode('create')
  await shot('create-1366')
  await close()
  for (const kind of ['task','note','water','health','habit','expense','income','knowledge','countdown','focus','event']) {
    await size(390,844,'dark')
    await create(kind)
    if (kind==='event') await panel.locator('[name=allDay]').uncheck()
    await shot(kind+'-390')
    await size(844,390)
    const m = await shot(kind+'-844')
    check(m.actionVisible,kind+' 横屏保存被裁切')
    if (kind==='event') {
      const zone = panel.locator('[name=timezone]')
      await zone.focus()
      check(await zone.evaluate(el=>{
        const box = el.getBoundingClientRect()
        return box.bottom <= el.form.querySelector('.qc-actions').getBoundingClientRect().top &&
          document.elementFromPoint(box.left+box.width/2,box.top+box.height/2)===el
      }),'末尾字段被操作栏覆盖')
      await shot('timed-844')
    }
    await panel.locator('[type=submit]').scrollIntoViewIfNeeded()
    if (kind==='event') p.once('dialog',d=>d.accept())
    await close()
  }
  await size(1366,768)
  for(let i=0;i<12;i++) {
    await p.keyboard.press('Control+k')
    await q.waitFor()
    await close()
  }
  check(await panel.count()===0,'重复开关残留面板')
  await p.keyboard.press('Control+k')
  await source.selectOption('task')
  await p.route('**/api/discover',route=>route.fulfill({status:401,json:{}}),{times:1})
  await q.fill(key)
  await panel.waitFor({state:'detached'})
  const feedback = await p.locator('#toast').innerText()
  console.log('401', feedback)
  check(feedback.includes('配对'),'失效配对提示')
  assert.deepEqual(errors,[])
  fs.writeFileSync(path.join(folder,'measurements.json'),JSON.stringify({shots,issues},null,2))
  console.log(stage,Object.keys(shots).length,'场景',issues)
  if (stage!=='before') assert.deepEqual(issues,[])
},true)

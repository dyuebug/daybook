// node tools/home-ui-review.cjs ui-before|ui-after|scratch artifacts/<独立批次>
const assert = require('node:assert/strict')
const path = require('node:path')
const fs = require('node:fs')
const [stage, dir] = process.argv.slice(2)
assert.ok(['ui-before','ui-after','scratch'].includes(stage) && dir)
const check = stage !== 'ui-before'
const bins = stage === 'scratch' ? ['daybook-backend.exe','daybook-frontend.exe'] : ['daybook.exe']
process.argv.splice(2,2,...bins.map(file => path.join(dir,file)))
if (stage === 'scratch') process.argv.push('--dev')
const review = require('./review04-fixture.cjs')
const folder = path.resolve(__dirname,'../artifacts/phase-review/phase-05',stage)
fs.mkdirSync(folder,{recursive:true})

review(async ({ p, api, instance, url, browser }) => {
  const {today} = await api('info')
  const results = { browser:browser.version(), today, shots:[] }
  const card = id => p.locator('[data-home-card="'+id+'"]')
  const input = p.locator('#quick-title')
  const ready = async () => {
    await input.waitFor()
    await p.waitForFunction(() => [...document.querySelectorAll('.home-content')].every(c =>
      !c.innerText.includes('读取中') && !c.hasAttribute('aria-busy')))
  }
  let label
  async function open(width,height,colorScheme,page='home') {
    label = width+'x'+height+'-'+colorScheme
    await p.setViewportSize({width,height})
    await p.emulateMedia({colorScheme})
    if (p.url().startsWith(url)) await p.goto('about:blank')
    await p.goto(url+'/#'+page)
    if (page==='home') await ready()
    else await p.waitForLoadState('networkidle')
    await p.evaluate(async () => { await document.fonts.ready; window.scrollTo(0,0) })
  }
  async function shot(name) {
    const file = name+'-'+label
    await p.screenshot({path:path.join(folder,file+'.png'),animations:'disabled'})
    const data = await p.evaluate(() => {
      const rect = el => el.getBoundingClientRect()
      const panel = document.querySelector('[data-home-card=tasks]')
      const buttons = panel ? [...panel.querySelectorAll('.section-title button')].map(rect) : []
      const hit = [...document.querySelectorAll('.home-grid :is(.tick,.plain,.mini),#quick button,.home-head button,.home-actions button')]
      const clipped = [...document.querySelectorAll('html,#view,.home-content,[data-home-card],#quick')]
        .filter(el => el.scrollWidth > el.clientWidth+1).map(el => el.id || el.className || el.tagName)
      const boxes = [...document.querySelectorAll('[data-home-card]')].map(rect)
      const overlap = boxes.some((a,i)=>boxes.slice(i+1).some(b=>a.right>b.left && a.left<b.right &&
        a.top<b.bottom && a.bottom>b.top))
      return { hash:location.hash, clipped, overlap, gap:buttons.length>1 ? buttons[1].left-buttons[0].right:null,
        minimum:hit.length ? Math.min(...hit.map(el=>Math.min(rect(el).width,rect(el).height))):null,
        focus:document.activeElement.id, scroll:scrollY }
    })
    results.shots.push({file,...data})
    fs.writeFileSync(path.join(folder,'home.json'),JSON.stringify(results,null,2))
    if (check && data.gap!==null) {
      assert.deepEqual(data.clipped,[],file)
      assert.equal(data.overlap,false,file)
      assert.ok(data.gap>=0,file)
      assert.ok(data.minimum>=44,file+' 命中范围 '+data.minimum)
      assert.ok(await p.locator('.date-jump').first().evaluate(el=>el.offsetHeight<=45),file+' 日期换行')
    }
  }
  await open(1366,768,'light')
  await shot('empty')
  await open(390,844,'dark')
  await shot('empty')
  const task = (title,dueTime) => api('tasks',{instance,title,dueDate:today,dueTime})
  const first = await task('整理周会决议，确认下一轮排期','09:15')
  await task('归档本月读书笔记','16:30')
  await task('给阳台的薄荷浇水','')
  await api('tasks/habits',{instance,action:'create',habit:{name:'阅读',icon:'book-open',color:'#3188db',
    startDate:today,step:5,goal:{kind:'daily',target:30,recordType:'quantity',unit:'页'}}})
  const {defaultCalendarId:calendarId} = await api('calendar/preferences')
  await api('calendar/events/create',{instance,calendarId,title:'设计评审',busy:true,timezone:'Asia/Shanghai',
    startDate:today,endDate:today,startTime:'10:00',endTime:'10:45'})
  await p.evaluate(([key,id])=>localStorage.setItem(key,JSON.stringify([id])),
    ['daybook.home.priorities.v1.'+instance+'.'+today,first.id])
  const sizes = [[390,844,'light'],[768,1024,'dark'],[844,390,'light'],[1024,720,'light'],
    [1366,768,'light'],[1440,900,'dark'],[1920,1080,'light'],[320,568,'dark']]
  for (const size of sizes) {
    await open(...size)
    await shot('home')
    if (check && size[0]>760) {
      const space = await p.evaluate(()=>{
        const rect = id=>document.querySelector('[data-home-card='+id+']').getBoundingClientRect()
        return ['priorities','focus'].map((id,i)=>rect(['tasks','timeline'][i]).top-rect(id).bottom)
      })
      assert.ok(space.every(v=>v>=15 && v<=17),label+' 首组卡片间距 '+space)
    }
    await card('quick').scrollIntoViewIfNeeded()
    await card('quick').evaluate(el=>el.scrollIntoView({block:'center'}))
    await shot('quick')
    await p.evaluate(()=>window.scrollTo(0,document.body.scrollHeight))
    await shot('bottom')
    const sync = p.locator('[data-home-sync]')
    assert.ok(await sync.evaluate(el=>{
      const r=el.getBoundingClientRect()
      return el.contains(document.elementFromPoint(r.x+r.width/2,r.y+r.height/2))
    }),label)
  }
  // 独立的非触控上下文覆盖鼠标、Tab 以及 1366×768 在 200% 时的等效布局。
  const mouse = await browser.newPage({viewport:{width:1366,height:768}, serviceWorkers:'block'})
  mouse.setDefaultTimeout(7000)
  const errors = []
  mouse.on('pageerror',e=>errors.push(e.message))
  await mouse.goto(url+'/#home')
  await mouse.waitForLoadState('networkidle')
  const capture = name => mouse.screenshot({path:path.join(folder,'mouse-'+name+'.png'),animations:'disabled'})
  const box = mouse.locator('#quick-title')
  const tick = mouse.locator('[data-home-card=tasks] .tick').first()
  await box.focus()
  await mouse.keyboard.press('Tab')
  assert.ok(await mouse.locator('#quick .plain:focus').count())
  await mouse.keyboard.press('Tab')
  assert.ok(await tick.evaluate(el=>el===document.activeElement))
  await mouse.keyboard.press('Enter')
  const done = mouse.locator('[data-home-card=tasks] .tick.on')
  await done.waitFor()
  await mouse.waitForLoadState('networkidle')
  await capture('checked')
  await done.click()
  await done.waitFor({state:'detached'})
  await mouse.setViewportSize({width:683,height:384})
  await mouse.waitForSelector('.home-grid > [data-home-card=tasks]:first-child')
  await mouse.evaluate(()=>{document.documentElement.dataset.font='large'})
  await mouse.waitForLoadState('networkidle')
  await capture('large-font')
  assert.ok(await mouse.evaluate(()=>document.documentElement.scrollWidth<=innerWidth))
  await mouse.close()
  assert.deepEqual(errors,[])
  await open(390,844,'dark')
  await card('quick').locator('[data-act=home-task]').tap()
  assert.ok(await input.evaluate(el=>el===document.activeElement))
  const text = '临时记录，保存失败时保留'
  await p.route('**/api/save',r=>r.abort(),{times:1})
  await input.fill(text)
  await input.press('Enter')
  await p.locator('#toast').filter({hasText:'写入结果未知'}).waitFor()
  assert.equal(await input.inputValue(),text)
  await shot('save-error')
  await input.press('Enter')
  await card('tasks').getByText(text,{exact:true}).waitFor()
  assert.equal((await api('list?view=home&day='+today)).filter(r=>r.title===text).length,1)
  await shot('saved')
  let release
  const gate = new Promise(resolve=>{release=resolve})
  await p.route('**/api/knowledge/home',async r=>{await gate; await r.abort()},{times:1})
  await p.reload()
  const docs = card('documents')
  await docs.locator('[aria-busy=true]').waitFor()
  await docs.evaluate(el=>el.scrollIntoView({block:'center'}))
  await shot('loading')
  release()
  await docs.locator('.home-content button').waitFor()
  await shot('partial')
  await docs.locator('.home-content button').tap()
  await ready()
  await shot('recovered')
  await task('准备季度总结和跨部门交接材料'.repeat(8),'08:00')
  for(let i=1;i<=120;i++) await task('校对归档资料 · '+i,'')
  for (const size of [sizes[0],sizes[1],sizes[2],sizes[4],sizes[7]]) {
    await open(...size)
    await card('tasks').evaluate(el=>el.scrollIntoView({block:'center'}))
    await shot('large')
    const more = card('tasks').locator('[data-home-more]')
    await more.focus()
    await p.keyboard.press('Enter')
    assert.ok(await card('tasks').locator('.row').count()>=25)
    if (check) assert.equal(await card('tasks').locator('.rowbody').nth(5).evaluate(el=>el===document.activeElement),true)
    await shot('expanded')
  }
  for(const page of ['task','habit','water','note','focus','knowledge','ledger','stats','settings/appearance']) {
    for(const size of [sizes[4],[390,844,'dark']]) {
      await open(...size,page)
      assert.equal(new URL(p.url()).hash.split('/')[0],'#'+page.split('/')[0])
      await shot('related-'+page.replace('/','-'))
    }
  }
  console.log(folder,results.shots.length+2,'screenshots')
},true)

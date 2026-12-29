const assert = require('node:assert/strict')
const review = require('./review04-fixture.cjs')

review(async ({p,api,url,visit,section,shot,browser}) => {
  const search = p.locator('.sc-search input')
  let unexpected = 0
  p.on('console',msg => {
    if (msg.type() === 'error' && !msg.text().includes('Failed to load resource')) unexpected++
  })
  console.log('browser', browser.version())
  await visit('index')
  const keys = await p.locator('.sc-menu nav a').evaluateAll(els=>els.map(el=>el.hash.split('/')[1]))
  assert.equal(keys.length,11)
  await api('tasks/lists',{name:'工作记录 Weekly <b>😀</b>'.repeat(3)})
  const sizes = [[360,800],[390,844],[430,932],[768,1024],[1024,768],[1280,800],[1366,768],
    [1440,900],[1920,1080],[844,390],...[1400,1399,1151,1150,981,980,801,800,741,740,621,620].map(w=>[w,800])]
  const overflow = []
  for (const [width,height] of sizes) {
    await p.setViewportSize({width,height})
    await p.evaluate(dark=>window.daybookAppearance.set({mode:dark?'dark':'light',density:dark?'compact':'comfortable',
      font:dark?'large':'normal'}),width%2===1 || width===390 || width===1440)
    for (const key of keys) {
      await visit(key)
      if (key==='preferences') {
        await p.waitForSelector('#task-list:enabled')
        await p.selectOption('#task-list',{index:2})
      }
      if (key==='overview') await p.waitForFunction(()=> !document.querySelector('.sc-content').innerText.includes('读取中'))
      if (key==='general') await p.waitForFunction(()=> !document.querySelector('[data-zones]').innerText.includes('读取'))
      const problem = await p.evaluate(() => {
        const bad = [...document.querySelectorAll('.sc :is(button,a,select,section,input)')]
          .filter(el=>el.getBoundingClientRect().right>innerWidth+1 && el.offsetWidth>1)
        if (document.documentElement.scrollWidth>innerWidth+1 || bad.length) return bad.map(el=>el.id||el.className).join(',') || 'document'
      })
      if (problem) overflow.push([width,key,problem])
      if ([390,1366,1440].includes(width) && ['general','overview','preferences','privacy','notifications'].includes(key))
        await shot(key+'-'+width)
    }
  }
  console.log('layouts',sizes.length*keys.length,overflow)
  assert.deepEqual(overflow,[])
  await p.setViewportSize({width:1366,height:768})
  await visit('index')
  await search.fill('无此项 <b>🔎')
  await p.waitForSelector('.sc-results [role=status]')
  await search.fill('日期 格式')
  await search.evaluate(el=>el.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',isComposing:true,bubbles:true})))
  assert.ok(p.url().endsWith('#settings'))
  await search.press('ArrowDown')
  await p.keyboard.press('Enter')
  await p.waitForSelector('#date:focus')
  await p.goBack()
  await p.waitForSelector(section('index'))
  await p.goForward()
  await p.waitForSelector(section('general'))
  await p.route('**/api/system/status',r=>r.fulfill({status:503,json:{error:'fixture'}}),{times:1})
  await visit('overview')
  await p.waitForSelector('[data-status=jobs]:has-text("暂不可用")')
  await shot('offline')
  await p.click('[data-sc=refresh]')
  await p.waitForSelector('[data-status=jobs]:has-text("无连续失败")')
  await p.setViewportSize({width:390,height:844})
  await p.tap('.sc-heading a')
  await p.tap('.sc-menu a[href="#settings/notifications"]')
  await p.tap('[data-act="connect:qq"]')
  await p.waitForSelector('#connection')
  await p.waitForTimeout(300)
  await shot('qq-mobile')
  await p.keyboard.press('Escape')
  await p.waitForSelector('#modal',{state:'hidden'})
  assert.equal(unexpected,0)
  console.log('PASS 搜索、IME 事件、键盘历史、触屏、服务降级、恢复、控制台')
}, true)

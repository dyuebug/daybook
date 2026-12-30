// node tools/review10-focus.cjs <隔离单程序或后端与前端> [--before|--after]
const assert = require('node:assert/strict')
const path = require('node:path')
const phase = ['--before','--after'].includes(process.argv.at(-1)) ? process.argv.pop().slice(2) : ''

require('./review04-fixture.cjs')(async ({p,api,url,dir,instance})=>{
  const output = phase ? path.join(__dirname,'../artifacts/phase-review/phase-10/ui-'+phase) : dir
  const button = key=>p.locator('[data-tf="'+key+'"]:visible')
  const visible = async el=>el.evaluate(node=>{
    const {top,bottom,left,right} = node.getBoundingClientRect()
    const area = node.closest('.te-content').getBoundingClientRect()
    return top>=area.top-1 && bottom<=area.bottom+1 && left>=area.left-1 && right<=area.right+1
  })
  const visit = async (width,height,colorScheme)=>{
    await p.setViewportSize({width,height})
    await p.emulateMedia({colorScheme})
    if (p.url()===url+'/#focus') await p.reload()
    else await p.goto(url+'/#focus')
    await p.locator('html[data-theme='+colorScheme+'] .tf-panel .tf-work').waitFor()
  }
  const shot = async name=>{
    const {width,height} = p.viewportSize()
    await p.screenshot({path:path.join(output,'focus-'+name+'-'+width+'x'+height+'.png'),animations:'disabled'})
    const spills = await p.evaluate(()=>[...document.querySelectorAll('html,.te-content,.tf-panel,.tf-panel article,.tf-work,.tf-switch,.tf-log,.tf-stats,.tf-settings,.tf-note,.tf-distribution,.tf-gaps')]
      .filter(el=>el.clientWidth && el.scrollWidth>el.clientWidth+1).map(el=>el.className))
    assert.deepEqual(spills,[],name)
  }
  await visit(390,844,'light')
  await p.getByText('暂无专注记录').waitFor()
  await shot('empty')
  const route = '**/api/tasks/focus?*'
  let release
  const gate = new Promise(resolve=>{ release = resolve })
  await p.route(route,async request=>{ await gate; await request.abort() },{times:1})
  await p.reload()
  await p.getByText('正在读取专注记录…').waitFor()
  await shot('loading')
  release()
  await button('retry').waitFor()
  await shot('error')
  await button('retry').tap()
  await p.getByText('暂无专注记录').waitFor()
  const a = await api('tasks',{instance,title:('筹备团队沟通会 · '+'核对中文说明与关键决策并同步材料'.repeat(10)).slice(0,120),estimateMinutes:25})
  const b = await api('tasks',{instance,title:'演示文档 <修订>',estimateMinutes:40})
  await visit(1366,768,'light')
  await p.selectOption('#tf-task',String(a.id))
  await p.click('[data-tf-mode=countup]')
  await button('start').click()
  await p.waitForFunction(()=>document.querySelector('#tf-clock').textContent!=='00:00')
  await button('pause').click()
  await button('resume').waitFor()
  await p.locator('.tf-switch summary').click()
  await p.selectOption('#tf-target',String(b.id))
  await p.waitForTimeout(350)
  await shot('switch')
  assert.ok(await visible(button('switch')),'切换按钮完整可见')
  await button('switch').click()
  await p.waitForFunction(()=>document.querySelector('#tf-title').textContent.includes('演示文档'))
  await p.waitForFunction(()=>document.querySelector('#tf-clock').textContent!=='00:00')
  await button('pause').click()
  await button('resume').waitFor()
  const state = await api('tasks/focus?instance='+encodeURIComponent(instance))
  assert.equal(state.active.taskId,b.id)
  assert.equal(state.records.length,1)
  assert.equal(state.records[0].taskId,a.id)
  for (const [width,height,theme] of [[390,844,'dark'],[667,375,'dark'],[844,390,'light'],[768,1024,'light'],[1024,768,'dark'],[1366,768,'light'],[1440,900,'dark'],[1920,1080,'light']]) {
    await visit(width,height,theme)
    await p.locator('.tf-log article').waitFor()
    await shot(theme)
    if (phase!=='before') {
      assert.ok(await visible(button('resume')),'首屏继续按钮完整可见')
      assert.ok(await visible(button('end')),'首屏结束按钮完整可见')
    }
  }
  await visit(390,844,'dark')
  await button('edit').tap()
  await p.fill('#tf-note','核对完毕')
  await shot('editing')
  await p.press('#tf-note','Enter')
  await p.locator('.tf-log article p').filter({hasText:'核对完毕'}).waitFor()
  if (phase!=='before') assert.equal(await p.evaluate(()=>document.activeElement.dataset.tf),'edit')
  assert.equal((await api('tasks/focus?instance='+encodeURIComponent(instance))).records[0].note,'核对完毕')
  await button('settings').tap()
  await shot('settings')
  await p.keyboard.press('Escape')
  await button('resume').waitFor()
  assert.equal(await p.evaluate(()=>document.activeElement.dataset.tf),'settings')
  console.log('专注布局、切换和备注通过',output)
},true)

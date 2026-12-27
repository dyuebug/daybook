const assert = require('node:assert/strict')

// 在 smoke.cjs 的临时数据库中运行。触控事件经过浏览器滚动和手势识别。
module.exports = async function taskGestures(browser,url) {
  const page = await browser.newPage({hasTouch:true,isMobile:true,viewport:{width:390,height:780}})
  page.setDefaultTimeout(6000)
  const errors = [], prompts = [], writes = []
  page.on('pageerror',error => errors.push(error.message))
  page.on('dialog',dialog => { prompts.push(dialog.message()); return dialog.dismiss() })
  const api = async (suffix,data) => {
    const response = await page.request.fetch(url+'/api/tasks'+suffix,{
      method:data ? 'POST':'GET', headers:{'X-Daybook':'1',Origin:url}, data,
    })
    assert.ok(response.ok(),suffix+' '+response.status()+' '+(await response.text()).slice(0,160))
    return response.json()
  }
  try {
    for (let i=0;i<13;i++) await api('',{title:'手势滚动 '+i})
    const parent = await api('',{title:'手势与父子联动'})
    const a = await api('',{title:'未完成的子任务',parentId:parent.id})
    const b = await api('',{title:'已经完成的子任务',parentId:parent.id})
    const done = await api('/'+b.id,{version:b.version,status:'done'})
    page.on('request',r => {
      if (r.method()==='POST' && r.url().includes('/api/tasks')) writes.push(r.postDataJSON())
    })
    await page.goto(url+'/#task')
    const row = page.locator('.tk-row[data-id="'+parent.id+'"]')
    const body = row.locator('.tk-open')
    await row.getByText('1/2').waitFor()
    const cdp = await page.context().newCDPSession(page)
    const swipe = async (dx,dy=0) => {
      const box = await body.boundingBox()
      const x = box.x+box.width/2, y = box.y+box.height/2
      const touch = (type,i) => cdp.send('Input.dispatchTouchEvent',{
        type,touchPoints:i==null ? [] : [{x:x+dx*i/6,y:y+dy*i/6}],
      })
      await touch('touchStart',0)
      for (let i=1;i<=6;i++) await touch('touchMove',i)
      // 在终点停住再抬手，避免浏览器将下一次触摸当成制止惯性滚动。
      await page.waitForTimeout(175)
      await touch('touchEnd')
    }
    const settings = async () => {
      await page.tap('#task-nav-toggle')
      await page.tap('.tk-swipes summary')
    }
    const left = '[data-swipe=left]', right = '[data-swipe=right]'
    await swipe(-94)
    assert.equal(await page.isVisible('#task-menu'),false)
    assert.equal(await page.isVisible('#task-detail'),false)
    await settings()
    assert.equal(await page.inputValue(left),'off')
    assert.equal(await page.inputValue(right),'off')
    await page.selectOption(left,'menu')
    await page.selectOption(right,'detail')
    await page.tap('#task-nav-close')
    await page.reload()
    await body.waitFor()
    await swipe(94)
    await page.waitForSelector('#task-detail:not([hidden])')
    await page.tap('#task-close')
    await row.locator('.tk-check').tap()
    assert.match(prompts.at(-1),/未完成的子任务/)
    await swipe(-94)
    await page.waitForSelector('[data-action=complete-family]')
    assert.equal(writes.length,0)
    await page.tap('[data-action=complete-family]')
    await page.waitForSelector('#task-undo')
    assert.equal(writes.length,1)
    assert.equal(writes[0].action,'complete')
    assert.deepEqual(writes[0].items.map(t => t.id),[parent.id,a.id])
    assert.equal((await api('/'+parent.id)).status,'done')
    assert.equal((await api('/'+a.id)).status,'done')
    await page.tap('#task-undo')
    await row.getByText('1/2').waitFor()
    assert.equal((await api('/'+parent.id)).status,'todo')
    assert.equal((await api('/'+a.id)).status,'todo')
    assert.equal((await api('/'+b.id)).version,done.version)
    await settings()
    await page.selectOption(right,'select')
    await page.tap('#task-nav-close')
    await swipe(94)
    await page.waitForSelector('#task-batch:not([hidden])')
    await page.tap('#task-cancel')
    await swipe(6,-110)
    await page.waitForFunction(() => document.querySelector('.tk-scroll').scrollTop>30)
    assert.equal(await page.isVisible('#task-batch'),false)
    assert.equal(await page.isVisible('#task-menu'),false)
    assert.equal(writes.length,2)
    assert.deepEqual(errors,[])
    await cdp.detach()
  } finally { await page.close() }
}

// 本轮截图使用独立产物和临时库。模拟微信连接与故障，拒绝外部请求和未声明的动作。
const fs = require('node:fs')
const path = require('node:path')
const assert = require('node:assert/strict')
const before = process.argv.includes('--before')
process.argv = process.argv.filter(arg => arg !== '--before')
const run = require('./review04-fixture.cjs')
const folder = path.join(__dirname, '../artifacts/phase-review/phase-08', before ? 'ui-before' :
  process.argv.slice(2).filter(arg => arg.endsWith('.exe')).length === 2 ? 'ui-split' : 'ui-after')
fs.mkdirSync(folder, { recursive:true })

run(async ({p, api, url, visit}) => {
  const base = await api('assistant?view=wechat')
  assert.equal(base.wechat.bound, false)
  const at = 1798608000
  const msg = { at, state:'waiting_confirmation', planId:'plan-01234567', expiresAt:at + 1800 }
  const policy = { enabled:true, mode:'balanced', grants:{drink:true,habit:true,note:true,calendar:true},
    mask:true, sessionMinutes:30, retentionDays:7, quiet:true, quietStart:'22:00', quietEnd:'07:00' }
  const wx = { ...base.wechat, bound:true, identity:'微信 · 0123abcd', online:true, status:'connected',
    canNotify:true, notify:false, messageState:'ok', messageAt:at, policy, pending:[msg], history:[msg] }
  const root = p.locator('#settings-wechat')
  const form = root.locator('#wechat-policy')
  const captured = [], unexpected = []
  let scenario = 'empty', release, model = '日序测试模型', saves = 0, polling
  await p.route(/^https?:/, async route => {
    const req = route.request(), u = new URL(req.url())
    if (u.origin !== url) { unexpected.push('外部请求'); return route.abort() }
    if (u.pathname !== '/api/assistant') return route.continue()
    if (req.method() === 'POST') {
      const data = req.postDataJSON()
      if (data.action !== 'policy') { unexpected.push(data.action); return route.abort() }
      saves++
      if (scenario === 'conflict') return route.fulfill({status:409,json:{error:'授权版本已变化，请核对后重试。'}})
      wx.policy = data.policy
      wx.revision = 'updated-' + saves
      wx.pending = []
      return route.fulfill({json:{...base,action:'policy',wechat:wx,model}})
    }
    if (u.searchParams.get('view') !== 'wechat' || scenario === 'empty') return route.continue()
    if (scenario === 'loading') await new Promise(resolve => { release = resolve })
    if (polling) await new Promise(resolve => { const start = polling; polling = null; start(resolve) })
    if (scenario === 'error') return route.abort()
    return route.fulfill({json:{...base,wechat:wx,model}})
  })
  async function snap(name, target, block = 'center') {
    if (target) await target.evaluate((el,b) => el.scrollIntoView({block:b}),block)
    await p.evaluate(() => document.fonts.ready)
    await p.waitForTimeout(230)
    const metrics = await p.evaluate(() => {
      const area = document.querySelector('#settings-wechat') || document.querySelector('#view')
      const excess = Math.max(area.scrollWidth - area.clientWidth,document.documentElement.scrollWidth-innerWidth)
      const active = document.activeElement
      return {excess, theme:document.documentElement.dataset.theme, focus:active.id || active.name || active.tagName,
        overflow:[...area.querySelectorAll('button, a, label, summary, p, strong, small')].filter(el =>
          el.offsetWidth && el.scrollWidth > el.clientWidth+2 && el.clientWidth > 0).map(el => el.tagName + '.' + el.className).slice(0,6)}
    })
    captured.push({name,...p.viewportSize(),...metrics})
    await p.screenshot({path:path.join(folder,name+'.png'),animations:'disabled'})
    if (metrics.excess > 1 || metrics.overflow.length) console.log(name,metrics)
    if (!before) assert.ok(metrics.excess <= 1,name)
  }
  async function size(width,height,colorScheme) {
    await p.setViewportSize({width,height})
    await p.emulateMedia({colorScheme})
  }
  await size(390,844,'light')
  await visit('wechat')
  await root.locator('[data-connection=login]').waitFor()
  await snap('empty')
  scenario = 'loading'
  await p.reload()
  await root.getByText(/正在(读取连接|刷新)状态/).waitFor()
  await snap('loading')
  scenario = 'error'
  release()
  const refresh = root.locator('[data-connection=refresh]')
  await refresh.waitFor()
  await snap('error')
  scenario = 'normal'
  await refresh.tap()
  await form.waitFor()
  for (const [w,h,mode] of [[390,844,'light'],[844,390,'dark'],[768,1024,'dark'],[1024,680,'light'],
    [1366,768,'light'],[1440,900,'dark'],[1920,1080,'light']]) {
    await size(w,h,mode)
    await snap('overview-'+w, p.locator('.sc-heading'),'start')
    await snap('policy-'+w, form.locator('.wechat-grants'))
    await snap('save-'+w, form.locator('[type=submit]'))
  }
  await size(390,844,'dark')
  await p.evaluate(() => window.daybookAppearance.set({font:'large'}))
  await size(320,640,'dark')
  await snap('narrow-large',form.locator('.wechat-grants'))
  await p.evaluate(() => window.daybookAppearance.set({font:'normal'}))
  await size(390,844,'dark')
  const minutes = form.locator('[name=sessionMinutes]')
  const save = form.locator('[type=submit]')
  await minutes.fill('60')
  await snap('draft', form.locator('[name=drink]'))
  if (!before) {
    await form.locator('[data-review]').tap()
    assert.ok(await save.evaluate(el => el === document.activeElement))
    assert.equal(saves,0)
  }
  scenario = 'conflict'
  p.once('dialog',d => d.accept())
  await save.tap()
  await form.locator('[role=alert]').waitFor()
  await snap('conflict')
  const color = () => form.locator('output').evaluate(el => getComputedStyle(el).color)
  const errorColor = await color()
  if (!before) assert.ok(await form.locator('output').evaluate(el => document.activeElement === el))
  assert.equal(await minutes.inputValue(),'60')
  scenario = 'normal'
  p.once('dialog',d => d.accept())
  await save.click()
  await form.getByText('授权设置已保存。').waitFor()
  await snap('saved')
  console.log('颜色和焦点',errorColor,await color(),captured.find(row => row.name === 'conflict').focus)
  if (!before) {
    assert.notEqual(await color(),errorColor)
    assert.ok(await form.locator('output[data-saved]').isVisible())
  }
  assert.equal(saves,2)
  await p.reload()
  await form.waitFor()
  assert.equal(await minutes.inputValue(),'60')
  model = '本地指令规划与复杂事务长中文模型名称'.repeat(4) + 'ModelName'.repeat(8)
  wx.history = Array.from({length:100},(_,i) => ({...msg,planId:'plan-'+String(i).padStart(8,'0'),
    state:i % 8 ? 'succeeded':'failed',at:at-i*100,error:i % 8 ? '' : '模拟错误：投递暂时中断，请核对本机记录。'.repeat(4)}))
  wx.history[1].state = 'unknown'
  wx.history[1].error = '处理曾中断，请核对业务记录。'
  await refresh.click()
  const details = root.locator('[data-log=history]')
  await details.locator('summary').tap()
  assert.equal(await details.locator('li').count(),100)
  await snap('history',details,'start')
  await details.getByText('结果待核对 · 00000001',{exact:true}).waitFor()
  await snap('long',root,'start')
  if (!before) {
    const modelLink = root.locator('[data-log=model] summary')
    await modelLink.tap()
    await root.getByText(model,{exact:true}).waitFor()
    await modelLink.tap()
  }
  await size(844,390,'light')
  await snap('landscape',details.locator('li').last())
  await size(1366,768,'light')
  await visit('general')
  const search = p.locator('.sc-search input')
  await search.fill('免打扰')
  await snap('search')
  await search.press('Enter')
  await form.waitFor()
  await snap('located')
  const located = await p.evaluate(() => document.activeElement.id)
  await form.locator('[name=quietStart]').fill('')
  await form.locator('[name=quiet]').uncheck()
  const hiddenTime = await form.locator('[name=quietStart]').inputValue()
  console.log('搜索落点与隐藏时间',located,JSON.stringify(hiddenTime))
  await form.locator('[name=quiet]').check()
  if (before) await form.locator('[name=quietStart]').fill('22:00')
  if (!before) {
    assert.equal(located,'wechat-session')
    assert.equal(hiddenTime,'22:00')
    assert.ok(await save.isDisabled())
    await search.fill('执行历史')
    await search.press('Enter')
    assert.equal(await p.evaluate(() => document.activeElement.id),'wechat-pending')
    await p.keyboard.press('Tab')
    await p.keyboard.press('Enter')
    assert.ok(await root.locator('[data-log=errors]').evaluate(el => el.open))
  }
  // 使用真实 10 秒轮询周期，延迟响应后分别将焦点移到面板外和历史摘要。
  for (const target of [search, details.locator('summary')]) {
    await refresh.focus()
    const resume = await new Promise((resolve,reject) => {
      const timeout = setTimeout(() => reject(Error('未收到后台刷新')),16000)
      polling = done => { clearTimeout(timeout); resolve(done) }
    })
    await target.focus()
    wx.messageAt += 60
    wx.messageState = target === search ? 'failed' : 'running'
    resume()
    await root.getByText(target === search ? /处理或回复失败/ : /最近消息.*处理中/).waitFor()
    const retained = await target.evaluate(el => document.activeElement === el)
    console.log('轮询后焦点保留',target === search ? 'search':'summary',retained)
    if (!before) assert.ok(retained)
  }
  await visit('notifications')
  await snap('qq',p.locator('#settings-qq-chat h2'))
  await p.goto(url+'/#assistant')
  await p.locator('[data-tab=connect]').click()
  await snap('connect')
  await size(390,844,'dark')
  await snap('connect-mobile')
  await p.locator('[data-tab=help]').click()
  await snap('guide',p.locator('.wx-welcome'))
  await snap('help',p.locator('.wx-commands'))
  await p.locator('[data-tab=workspace]').click()
  const input = p.getByLabel('工作区消息')
  await input.fill('新建任务 核对微信助手长标题的待确认计划'.repeat(3))
  await input.press('Control+Enter')
  await p.getByText('确认执行',{exact:true}).first().waitFor()
  await snap('workspace')
  await size(844,390,'light')
  await p.waitForTimeout(350)
  await snap('workspace-landscape',p.getByText('确认执行',{exact:true}).first())
  await p.locator('[data-aw=cancel]').tap()
  await p.locator('article[data-state=cancelled]').waitFor()
  await p.locator('[data-aw=check]').tap()
  await p.locator('article[data-state=cancelled] [data-aw=check]:enabled').waitFor()
  await snap('workspace-cancelled',p.locator('[data-aw=check]'))
  assert.deepEqual(unexpected,[])
  fs.writeFileSync(path.join(folder,'metrics.json'), JSON.stringify(captured,null,2))
  console.log(folder,captured.length)
},true)

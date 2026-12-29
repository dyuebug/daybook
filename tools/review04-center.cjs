const assert = require('node:assert/strict')
const review = require('./review04-fixture.cjs')

review(async ({p,api,url,visit,instance}) => {
  let accept = false, asks = 0
  p.on('dialog', dialog => { asks++; return accept ? dialog.accept() : dialog.dismiss() })
  const failures = []
  const probe = async (name, fn) => {
    try {
      await fn()
      console.log('PASS',name)
    } catch (err) {
      console.error('FAIL',name,err.message.slice(0,240))
      failures.push(name)
    }
  }
  const search = p.locator('.sc-search input')
  const focus = () => p.evaluate(() => document.activeElement.id)
  const samples = [], requests = {}
  p.on('request', r => {
    const key = new URL(r.url()).pathname
    if (key.startsWith('/api/')) requests[key] = (requests[key] || 0) + 1
  })
  const overview = async () => {
    const t = performance.now()
    await visit('overview')
    await p.waitForFunction(() => document.querySelectorAll('[data-status]').length === 9 &&
      ![...document.querySelectorAll('[data-status]')].some(el => /读取中|暂不可用/.test(el.innerText)))
    return Math.round(performance.now()-t)
  }
  console.log('cold ms',await overview())
  for (let i=0; i<20; i++) {
    await visit('general')
    await p.waitForFunction(() => !document.querySelector('[data-zones]').innerText.includes('读取'))
    samples.push(await overview())
  }
  console.log('warm ms',samples.sort((a,b)=>a-b).join(','),requests)
  assert.equal(requests['/api/system/status'],21)
  if (process.argv.includes('--timings')) return
  await probe('常用入口、外观重载与授权说明',async () => {
    for (const [id,key] of [['theme','appearance'],['pref','preferences'],['device','devices']]) {
      await visit('overview')
      await p.click('#quick-'+id)
      await p.waitForSelector('.sc[data-section='+key+']')
    }
    assert.match(await p.innerText('#sharing'),/重启/)
    await visit('appearance')
    for (const v of ['light','dark','system','iris','compact']) await p.click('#appearance [value='+v+'] + span')
    await p.selectOption('#pref-font','large')
    const reduce = p.locator('#appearance [name=reduce]')
    await reduce.focus()
    await p.keyboard.press('Space')
    await p.reload()
    await p.waitForSelector('#appearance')
    for (const v of ['system','iris','compact']) assert.ok(await p.isChecked('#appearance [value='+v+']'))
    assert.equal(await p.inputValue('#pref-font'),'large')
    assert.ok(await reduce.isChecked())
    await visit('privacy')
    assert.match(await p.innerText('.sc-content'),/发送输入和所选上下文/)
    assert.match(await p.innerText('.sc-content'),/已绑定身份/)
  })
  await probe('五个偏好入口往返',async () => {
    await visit('preferences')
    for (const [name,selector] of Object.entries({
      habit:'.te-content:not([hidden]) > :visible', health:'.hp-content:not([aria-busy]) > :visible',
      count:'.cd-tabs', finance:'[data-act="data:settings"]', knowledge:'.kb-shelf',
    })) {
      await p.click('#pref-'+name)
      await p.waitForSelector(selector)
      await p.goBack()
      await p.waitForSelector('.sc[data-section=preferences]')
    }
  })
  await probe('助手首屏加载期间保留标签点击',async () => {
    let release
    const gate = new Promise(resolve => { release = resolve })
    let gets = 0
    await p.route('**/api/assistant', async r => {
      gets++
      await gate
      await r.continue()
    })
    try {
      await p.goto(url+'/#assistant')
      await p.click('#assistant[aria-busy] [data-tab=agent]')
    } finally { release() }
    await p.waitForSelector('#assistant:not([aria-busy])')
    await p.unroute('**/api/assistant')
    assert.ok(await p.isVisible('#wx-chat'))
    assert.equal(gets,1)
  })
  await probe('渠道摘要无法识别',async () => {
    await p.route('**/api/settings?view=summary',r=>r.fulfill({json:{channels:[]}}),{times:1})
    await visit('overview')
    await p.waitForFunction(()=> !document.querySelector('[data-status=channels]').innerText.includes('读取'))
    assert.equal(await p.innerText('[data-status=channels]'),'暂不可用')
  })
  await probe('通知载入异常与重试', async () => {
    await p.route('**/api/settings?view=channels',r=>r.fulfill({json:{channels:[]}}),{times:1})
    await p.goto(url+'/#settings/notifications')
    await p.click('[data-act=retry-panel]')
    await p.waitForSelector('#settings-channels')
  })
  await probe('清单跨页定位', async () => {
    await p.route('**/api/tasks?limit=1',async r => {
      await new Promise(resolve => setTimeout(resolve,250))
      await r.continue()
    },{times:1})
    await search.fill('默认清单')
    await search.press('Enter')
    await p.waitForSelector('#task-list:enabled')
    assert.equal(await focus(),'task-list')
  })
  await probe('时区返回缺字段',async () => {
    await p.route('**/api/tasks?limit=1',r => r.fulfill({json:{instance}}),{times:1})
    await visit('general')
    await p.waitForFunction(() => !document.querySelector('[data-zones]').innerText.includes('读取'))
    assert.match(await p.innerText('[data-zones]'),/任务时区 暂不可用/)
  })
  await visit('index')
  await p.fill('#goal input','3241')
  const host = '#connection [name=host]'
  await p.click('[data-act="connect:email"]')
  await p.fill(host,'localhost')
  await probe('双草稿离开只确认一次',async () => {
    const previous = asks
    await p.evaluate(() => { location.hash = 'settings/data' })
    await p.waitForFunction(() => location.hash === '#settings')
    assert.equal(asks,previous+1)
    assert.equal(await p.inputValue(host),'localhost')
    assert.equal(await p.inputValue('#goal input'),'3241')
  })
  for (const action of ['Escape','取消','关闭']) {
    if (!await p.isVisible(host)) {
      await p.click('[data-act="connect:email"]')
      await p.fill(host,'localhost')
    }
    await probe('连接草稿'+action,async () => {
      const previous = asks
      if (action==='Escape') await p.keyboard.press('Escape')
      else await p.getByRole('button',{name:action,exact:true}).filter({visible:true}).last().click()
      assert.equal(asks,previous+1)
      assert.ok(await p.isVisible(host))
      assert.equal(await p.inputValue(host),'localhost')
    })
  }
  accept=true
  if (await p.isVisible(host)) await p.keyboard.press('Escape')
  await p.waitForSelector('#modal',{state:'hidden'})
  await p.fill('#goal input','2234')
  await visit('notifications')
  await p.click('[data-act="qq-setup"]')
  await p.fill('#qq-assistant [name=appId]','4321')
  await p.fill('#qq-assistant [name=secret]','local-fixture')
  await p.click('#qq-assistant .primary')
  await p.waitForSelector('#modal',{state:'hidden'})
  await p.click('[data-act="connect:qq"]')
  await probe('内置私聊',async () => {
    assert.deepEqual(await p.locator('#connection [name=target] option').evaluateAll(els=>els.map(el=>el.value)),['c2c'])
  })
  await p.click('[data-act="qq-mode:custom"]')
  assert.deepEqual(await p.locator('#connection [name=target] option').evaluateAll(els=>els.map(el=>el.value)),['group','c2c'])
  await p.fill('#connection [name=appId]','1234')
  accept=false
  await probe('QQ 模式切换保护',async () => {
    await p.click('[data-act="qq-mode:assistant"]')
    assert.ok(await p.isVisible('#connection [name=appId]'))
    assert.equal(await p.inputValue('#connection [name=appId]'),'1234')
  })
  accept=true
  await p.keyboard.press('Escape')
  await p.waitForSelector('#modal',{state:'hidden'})
  await p.route('**/api/info',async route => {
    const reply = await route.fetch()
    await route.fulfill({ response:reply, json:{ ...await reply.json(), local:false } })
  })
  await p.reload()
  await visit('index')
  await probe('共享搜索不含受限描述', async () => {
    for (const word of ['外部渠道','占用','证书配置密钥']) {
      await search.fill(word)
      assert.equal(await p.locator('.sc-results a').count(),0)
    }
  })
  assert.deepEqual(failures,[])
})

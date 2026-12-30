// node tools/review06-locate.cjs artifacts/<批次>/daybook.exe
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const review = require('./review04-fixture.cjs')

review(async ({ p, api, url }) => {
  const root = path.resolve(__dirname, '../artifacts/phase-review/phase-06')
  fs.mkdirSync(root,{recursive:true})
  const folder = fs.mkdtempSync(path.join(root,'recheck-'))
  console.log('隔离截图', folder)
  const { today } = await api('info')
  const title = '定位复核 · 会议纪要' + '混合中文 Daybook 工作进展 '.repeat(4)
  const body = '第一行\n' + '项目进度与验收情况，保留长段落和多行记录。'.repeat(42)
  for (let i=0; i<11; i++) {
    await api('save', {kind:'note',date:today,title,body:body+i,requestId:undefined})
  }
  await p.setViewportSize({ width:844, height:390 })
  await p.goto(url + '/#home')
  await p.waitForSelector('#quick-title')
  await p.keyboard.press('Control+k')
  await p.selectOption('#palette-source','note')
  await p.fill('#palette-query','定位复核')
  const panel = p.locator('#palette')
  const error = panel.locator('#palette-error')
  const item = panel.locator('[data-result]').last()
  const detail = panel.locator('[data-original=note]')
  await panel.locator('[data-page=next]').click()
  await panel.locator('.pl-pages').filter({hasText:'第 2 页'}).waitFor()
  const id = await item.getAttribute('data-id')
  const shot = name => p.screenshot({path:path.join(folder,name+'.png'),animations:'disabled'})
  await p.route('**/api/discover',r=>r.abort(),{times:1})
  await item.click()
  await error.filter({hasText:'连接'}).waitFor()
  await item.click()
  await detail.waitFor()
  await shot('landscape')
  assert.equal(await detail.getAttribute('data-id'),id)
  assert.ok(await detail.evaluate(el=>el.scrollWidth <= el.clientWidth + 1))
  await p.keyboard.press('Escape')
  await item.waitFor()
  await shot('return')
  assert.equal(await item.getAttribute('data-id'),id)
  assert.equal(await item.evaluate(el=>el===document.activeElement),true)
  const stale = await error.textContent()
  console.log('重试成功并返回后遗留错误', Boolean(stale))

  await p.route('**/api/discover',r=>r.fulfill({status:200,json:{items:null}}),{times:1})
  await item.click()
  await error.filter({hasText:/响应|删除/}).waitFor()
  console.log('异常响应提示',await error.textContent())
  await error.filter({hasText:'响应'}).waitFor()
  assert.equal(await item.getAttribute('data-id'),id)
  assert.equal(await detail.count(),0)

  // 服务器已完成读取，但浏览器迟迟收不到回执。超时后仍能打开同一条原件。
  let release
  const gate = new Promise(resolve=>{release=resolve})
  let checks = 0
  p.on('request', req=>{
    if (req.url().endsWith('/api/discover') && req.postDataJSON()?.sourceId) checks++
  })
  await p.route('**/api/discover',async r=>{
    const response = await r.fetch()
    await gate
    await r.fulfill({response})
  }, {times:1})
  try {
    await item.dblclick()
    await error.filter({hasText:'超时'}).waitFor({timeout:12000})
    assert.equal(checks,1)
    assert.equal(await item.getAttribute('aria-busy'),null)
    assert.equal(await detail.count(),0)
    await item.click()
    await detail.waitFor()
    assert.equal(checks,2)
  } finally {
    release()
  }
  await panel.locator('[data-return]').click()
  await item.waitFor()
  assert.equal(await item.getAttribute('data-id'),id)
  assert.equal(await error.textContent(),'')
  assert.equal(stale,'')
  console.log('PASS 横屏长文、原件重试、焦点与分页恢复、复核超时解锁、双击只发一次')

  // 配对失效同时清空知识库身份，普通原件应得到配对提示，不能误报为知识库错误。
  await p.route('**/api/discover',r=>r.fulfill({status:401,json:{error:'已断开'}}),{times:1})
  await item.click()
  await panel.waitFor({state:'hidden'})
  assert.equal(await detail.count(),0)
  const message = await p.locator('#toast').innerText()
  console.log('原件复核 401 后提示',message)
  assert.match(message,/配对/)
  console.log('PASS 原件复核 401 关闭面板并明确配对失效')
})

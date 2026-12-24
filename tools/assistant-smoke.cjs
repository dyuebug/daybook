const assert = require('node:assert/strict')

// 使用主烟测的独立数据库。扫码只检查入口，不触发线上登录。
module.exports = async function assistantSmoke(page, snap) {
  const tab = async (id) => {
    await page.click('[data-tab="' + id + '"]')
    await ready()
  }
  const ready = () => page.waitForSelector('#assistant:not([aria-busy]) .wx-page > :first-child')
  const send = async (text) => {
    await page.fill('#wx-chat textarea', text)
    await page.click('#wx-chat button')
    await ready()
  }
  await page.setViewportSize({ width: 1212, height: 768 })
  await page.click('#side [data-act="go:assistant"]')
  await ready()
  assert.equal(await page.locator('#assistant nav button').count(), 7)
  assert.match(await page.innerText('.wx-state'), /未连接/)
  assert.ok((await page.locator('.wx-commands th').first().boundingBox()).width < 170)
  await snap('assistant-help')
  for (const width of [320, 390]) {
    await page.setViewportSize({ width, height: 780 })
    await snap('assistant-help-' + width)
  }
  await tab('connect')
  await page.waitForSelector('[data-wx=login]')
  await tab('docs')
  await page.setInputFiles('#wx-import [type=file]', {
    name: '学习提纲.md',
    mimeType: 'text/markdown',
    buffer: Buffer.from('贝叶斯公式与条件概率'),
  })
  await page.click('#wx-import button')
  await page.click('[data-wx=document]')
  await page.waitForSelector('.wx-body:text("贝叶斯公式")')
  await tab('agent')
  await page.selectOption('#wx-config select', '学习')
  await page.click('#wx-config button')
  await ready()
  await send('条件概率')
  assert.match(await page.innerText('#wx-current'), /学习提纲.md/)
  await send('明天下午三点半提醒我复习概率论')
  assert.match(await page.innerText('#wx-current'), /15:30/)
  await snap('assistant-chat')
  await page.click('[data-wx=new]')
  await ready()
  await page.reload()
  await ready()
  await tab('sessions')
  await page.click('[data-wx=session]')
  await page.locator('.wx-message').filter({ hasText: '复习概率论' }).first().waitFor()
  await tab('logs')
  await page.fill('#wx-search', '贝叶斯')
  assert.equal(await page.locator('#wx-logs .wx-message').count(), 1)
  await tab('tasks')
  const task = page.locator('[data-wx=done]').filter({ hasText: '复习概率论' })
  await task.click()
  await ready()
  assert.match(await task.innerText(), /撤销完成/)
  await page.fill('#wx-task [name=title]', '整理错题集')
  await page.click('#wx-task button')
  await ready()
  await page.setViewportSize({ width: 1212, height: 768 })
  await page.click('#assistant a[href="#home"]')
  await page.waitForSelector('#view :text("整理错题集")')
  await require('./agent-smoke.cjs')(page, snap)
}

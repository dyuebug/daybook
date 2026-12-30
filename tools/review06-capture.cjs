// 快速新增审查。复用隔离库，参数同 capture06-smoke.cjs。
const assert = require('node:assert/strict')
const path = require('node:path')

require('./review04-fixture.cjs')(async ({ p, api, url, dir, instance }) => {
  const { habitToday } = await api('info')
  const palette = p.locator('#palette')
  const form = palette.locator('.qc-form')
  const query = p.locator('#palette-query')
  const field = name => form.locator('[name="' + name + '"]')
  const submit = form.locator('[type=submit]')
  const status = form.locator('output')
  const back = form.locator('[data-qc-back]')
  const failures = []
  const check = (ok, label) => {
    console.log(ok ? 'PASS' : 'FAIL', label)
    if (!ok) failures.push(label)
  }
  let allow = false, confirmations = 0
  p.on('dialog', dialog => {
    confirmations++
    return allow ? dialog.accept() : dialog.dismiss()
  })
  const close = async () => {
    allow = true
    await p.keyboard.press('Escape')
    await palette.waitFor({ state:'detached' })
    allow = false
  }
  async function open(kind) {
    await p.keyboard.press('Alt+Shift+a')
    await palette.locator('[data-command="create:' + kind + '"]').click()
    await form.locator('[data-qc-fields]:enabled').waitFor()
  }
  await p.goto(url + '/#home')
  await p.waitForSelector('#quick-title')
  await p.keyboard.press('Control+k')
  const command = '/n 保留快捷语法中的中文草稿'
  await query.fill(command)
  await query.press('Enter')
  await field('body').waitFor()
  check(await p.evaluate(() => !window.dispatchEvent(new Event('beforeunload', { cancelable:true }))),
    '预填草稿触发离页保护')
  await p.keyboard.press('Escape')
  check(confirmations === 1 && await form.isVisible(), 'Esc 可以取消放弃快捷语法草稿')
  if (await form.isVisible()) {
    const previous = confirmations
    await back.click()
    assert.equal(await query.inputValue(), command)
    assert.equal(confirmations, previous, '返回保留原语法，不应多问一次')
    await query.press('Enter')
    await field('body').fill('新增的多行内容\n第二行')
    await back.click()
    assert.equal(await field('body').inputValue(), '新增的多行内容\n第二行')
    assert.equal(confirmations, previous+1)
    await close()
  }

  await open('water')
  await field('amount').fill('300')
  await field('date').fill('2099-12-31')
  check(await field('date').evaluate(el => el.validity.rangeOverflow), '未来饮水日期不能进入待同步队列')
  await field('date').fill(habitToday)
  await field('amount').fill('1000001')
  check(await field('amount').evaluate(el => el.validity.rangeOverflow), '过量饮水输入不能进入待同步队列')
  await p.context().setOffline(true)
  const queue = () => p.evaluate(async id => (await import('/shared/habit-db.js')).pendingRecords(id), instance)
  await submit.click()
  if (await field('amount').isVisible() && await field('amount').isEnabled()) {
    assert.deepEqual(await queue(), [])
    await field('amount').fill('315')
    await submit.click()
  }
  await palette.waitFor({state:'detached'})
  const queued = await queue()
  assert.equal(queued.length, 1)
  check(queued[0].body.amount === 315, '仅有效饮水量进入离线队列')
  const ack = p.waitForResponse(r => r.url() === url+'/api/health' && r.request().method() === 'POST')
  await p.context().setOffline(false)
  const response = await ack
  assert.equal(response.request().postDataJSON().requestId, queued[0].body.requestId)
  if (queued[0].body.amount === 315) {
    assert.equal(response.status(), 200)
    await p.waitForFunction(async id => !(await (await import('/shared/habit-db.js')).pendingRecords(id)).length, instance)
    assert.equal((await api('health?metric=water&from='+habitToday)).items.filter(x => x.amount === 315).length, 1)
    console.log('PASS 离线记录恢复联网后复用原请求号、清空待同步队列、服务只保存一次')
  } else {
    console.log('旧行为，超界饮水离线入队后，恢复网络时服务器拒绝', response.status())
  }

  await p.setViewportSize({ width:844, height:390 })
  await open('event')
  await field('allDay').uncheck()
  await field('startTime').fill('20:00')
  await field('endTime').fill('19:00')
  await field('timezone').fill('Asia/Shanghai')
  await field('title').fill('错误时间')
  await field('title').press('Enter')
  await status.filter({hasText:'结束时间'}).waitFor()
  await p.screenshot({ path:path.join(dir, 'review-event.png'), animations:'disabled' })
  const visible = () => status.evaluate(el => {
    const rect = el.getBoundingClientRect()
    return el.contains(document.elementFromPoint(rect.left+rect.width/2, rect.top+rect.height/2))
  })
  check(await visible(), '横屏按回车后能看到时间校验提示')
  const separated = () => form.evaluate(el => {
    const scroll = el.querySelector('.qc-scroll')
    const error = el.querySelector('output').getBoundingClientRect()
    const save = el.querySelector('[type=submit]')
    const action = save.getBoundingClientRect()
    return !!scroll && scroll.clientHeight > 0 && scroll.getBoundingClientRect().bottom <= error.top &&
      error.bottom <= action.top && save.contains(document.elementFromPoint(action.left+action.width/2, action.top+action.height/2))
  })
  check(await separated(), '横屏字段、提示与提交操作互不遮挡')
  await field('timezone').scrollIntoViewIfNeeded()
  check(await visible() && await separated(), '滚动到最后一栏仍能看见错误和操作')
  await close()

  await open('task')
  const name = '保存时请勿关闭'
  await field('title').fill(name)
  let finish
  const gate = new Promise(resolve => { finish = resolve })
  let count = 0
  await p.route('**/api/tasks', async route => {
    count++
    await gate
    await route.continue()
  })
  try {
    await field('title').press('Enter')
    await status.filter({hasText:'正在提交'}).waitFor()
    check(await visible(), '横屏能看到提交中反馈')
    await p.keyboard.press('Escape')
    assert.ok(await form.isVisible())
    assert.ok(await submit.isDisabled() && await back.isDisabled())
    await form.evaluate(el => el.requestSubmit())
  } finally {
    finish()
  }
  await palette.waitFor({ state:'detached' })
  assert.equal(count, 1)
  assert.equal((await api('tasks?limit=20')).items.filter(x => x.title === name).length, 1)
  console.log('PASS 处理中拦截 Esc、返回和二次提交，服务端只保存一次',dir)

  await open('task')
  const malformed = '任务回执需要核对'
  await field('title').fill(malformed)
  let request
  await p.route('**/api/tasks', async route => {
    request = route.request().postDataJSON()
    const original = await route.fetch()
    assert.equal(original.status(), 200)
    await route.fulfill({ status:200, json:{ ...await original.json(), id:-1 } })
  }, { times:1 })
  await submit.click()
  await p.waitForFunction(() => !document.querySelector('#palette') ||
    document.querySelector('.qc-form output')?.textContent.includes('结果未知'))
  check(await form.isVisible(), '不把无效任务编号当作保存成功')
  if (await form.isVisible()) {
    assert.equal(await field('title').inputValue(), malformed)
    assert.ok(await field('title').isDisabled())
    const retry = p.waitForRequest(r => r.url() === url+'/api/tasks' && r.method() === 'POST')
    await submit.click()
    assert.deepEqual((await retry).postDataJSON(), request)
    await palette.waitFor({ state:'detached' })
  }
  assert.equal((await api('tasks?limit=20')).items.filter(x => x.title === malformed).length, 1)
  assert.deepEqual(failures, [])
})

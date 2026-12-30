// node tools/agent07-smoke.cjs <artifacts 下的单程序，或同批后端及分离前端>
// 临时实例、本机规则。只拦截本次浏览器的故障场景，实际写入及回查走真实接口。
const assert = require('node:assert/strict')
const path = require('node:path')
const fs = require('node:fs')
const http = require('node:http')

require('./review04-fixture.cjs')(async ({ p, api, url, instance }) => {
  const base = path.resolve(__dirname, '../artifacts/phase-review/phase-07')
  fs.mkdirSync(base, { recursive: true })
  const dir = fs.mkdtempSync(path.join(base, 'workspace-shots-'))
  console.log('截图', dir)
  async function shot(name, width, height) {
    await p.setViewportSize({ width, height })
    await p.screenshot({ path: path.join(dir, name + '.png'), animations: 'disabled' })
    assert.ok(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth &&
      document.documentElement.scrollHeight <= innerHeight + 2 &&
      [...document.querySelectorAll('.aw, .aw-chat, .aw-result, .aw form')].every(el => el.scrollWidth <= el.clientWidth + 1)), name)
  }
  const input = p.locator('.aw textarea')
  const last = p.locator('.aw article').last()
  const button = key => p.locator('[data-aw=' + key + ']')
  const idle = () => p.waitForSelector('.aw[aria-busy=false]')
  const send = async (text, state) => {
    await input.fill(text)
    await input.press('Control+Enter')
    await idle()
    assert.equal(await last.getAttribute('data-state'), state)
  }
  const tasks = async () => (await api('tasks?limit=20')).items
  const endpoint = url + '/api/agent'
  const open = async () => {
    await p.goto(url + '/#assistant')
    await p.waitForSelector('#assistant:not([aria-busy]) .wx-commands')
    await p.click('[data-tab=workspace]')
    await idle()
    assert.equal(await p.inputValue('.aw form select'), 'local')
  }

  await open()
  await p.waitForSelector('.aw-empty')
  await shot('empty', 1366, 768)
  await p.click('.aw summary')
  await p.waitForSelector('.aw li:has-text("finance.confirm")')
  await p.keyboard.press('Escape')
  assert.equal(await p.locator('.aw details').getAttribute('open'), null)
  await button('example').first().click()
  assert.equal(await input.inputValue(), '查看任务')
  await send('查看任务', 'succeeded')
  assert.match(await last.innerText(), /查看任务/)
  const firstConversation = await p.inputValue('.aw-history')
  await button('new').click()
  await send('新建任务 测试草稿', 'waiting_confirmation')
  assert.equal((await tasks()).length, 0)
  await button('edit').click()
  assert.equal(await input.inputValue(), '新建任务 测试草稿')
  const title = '复核 <b>任务</b> 与中文字符'
  await send('新建任务 ' + title, 'waiting_confirmation')
  assert.equal(await p.locator('.aw article').count(), 1)
  assert.equal(await p.locator('.aw-user b').count(), 0)
  assert.ok((await last.innerText()).includes(title))
  await shot('review', 1366, 768)
  await shot('tablet', 768, 1024)
  await shot('portrait', 390, 844)
  await shot('landscape', 844, 390)
  assert.equal((await tasks()).length, 0)

  let confirmation
  await p.route(endpoint, async r => {
    confirmation = r.request().postDataJSON()
    const response = await r.fetch()
    assert.equal(response.status(), 200)
    await r.abort('failed')
  }, { times: 1 })
  await button('confirm').click()
  await button('lookup').waitFor()
  assert.equal(confirmation.action, 'confirm')
  assert.equal(confirmation.version, 2)
  assert.equal(confirmation.instance, instance)
  assert.equal((await tasks()).filter(t => t.title === title).length, 1)
  await button('lookup').click()
  await idle()
  assert.equal(await last.getAttribute('data-state'), 'succeeded')
  assert.match(await last.locator('.aw-receipt').innerText(), /已完成/)
  assert.equal((await api('agent', confirmation)).id, await last.getAttribute('data-plan'))
  assert.equal((await tasks()).filter(t => t.title === title).length, 1)
  await p.emulateMedia({ colorScheme: 'dark' })
  await shot('receipt-dark', 390, 844)
  await p.selectOption('.aw-history', firstConversation)
  assert.match(await last.innerText(), /查看任务/)
  await send('饮水', 'waiting_input')
  await send('300', 'waiting_confirmation')
  await last.locator('[data-aw=cancel]').click()
  await idle()
  assert.equal(await last.getAttribute('data-state'), 'cancelled')
  await p.reload()
  await open()
  await p.waitForSelector('.aw [data-state=cancelled]')
  assert.ok(await p.locator('.aw-history option').count() >= 3)
  await button('new').click()
  await send('备忘录 ' + '长中文内容'.repeat(20) + '；饮水 250', 'waiting_confirmation')
  assert.equal(await last.locator('li').count(), 2)
  await shot('long', 390, 844)

  // 其他标签页已取消，旧计划不可再确认。
  const history = await api('agent')
  const { id, version, conversationId } = history.plans[0]
  await api('agent', { instance, action: 'cancel', planId: id, version, conversationId })
  await button('confirm').click()
  await p.waitForSelector('.aw-notice[role=alert]')
  await p.click('[data-wx=refresh]')
  await idle()
  assert.equal(await last.getAttribute('data-state'), 'cancelled')

  // 发出前延迟，停止后保留原文和请求编号，原号重试。
  let release, original
  const gate = new Promise(resolve => { release = resolve })
  await p.route(endpoint, async r => {
    original = r.request().postDataJSON()
    await gate
    await r.abort().catch(() => {})
  }, { times: 1 })
  const delayed = p.waitForRequest(endpoint)
  await input.fill('查询日历')
  await p.click('.aw button[type=submit]')
  await delayed
  await button('stop').click()
  release()
  await button('retry').waitFor()
  assert.equal(await input.inputValue(), '查询日历')
  const retried = p.waitForRequest(endpoint)
  await button('retry').click()
  assert.deepEqual((await retried).postDataJSON(), original)
  await idle()
  assert.equal(await last.getAttribute('data-state'), 'succeeded')
  await input.fill('不要丢失的草稿')
  await p.click('[data-wx=refresh]')
  await idle()
  p.once('dialog', d => d.dismiss())
  await p.click('[data-tab=agent]')
  assert.equal(await input.inputValue(), '不要丢失的草稿')
  await input.fill('')

  const calls = []
  const model = http.createServer(async (req, res) => {
    let raw = ''
    for await (const chunk of req) raw += chunk
    calls.push(JSON.parse(raw))
    const content = JSON.stringify({ steps: [{ tool: 'task.create', args: { title: '整理文档' } }] })
    res.end(JSON.stringify({ done: true, message: { role: 'assistant', content } }))
  })
  await new Promise((resolve, reject) => model.once('error', reject).listen(0, '127.0.0.1', resolve))
  try {
    const configure = name => api('assistant', {
      action: 'model-service', provider: 'ollama', baseUrl: 'http://127.0.0.1:' + model.address().port, model: name,
    })
    await configure('isolated-model')
    const cfg = await api('assistant/models')
    await p.click('[data-wx=refresh]')
    await idle()
    await p.selectOption('.aw form select', cfg.defaultId)
    await send('查看任务', 'succeeded')
    assert.equal(calls.length, 0)
    await send('昨天午餐花了28元', 'failed')
    assert.equal(calls.length, 0, '选择模型不能替代记账模型授权')
    const post = p.waitForRequest(endpoint)
    await send('请在我的待办里加上整理文档', 'waiting_confirmation')
    const message = (await post).postDataJSON()
    assert.equal(message.modelId, cfg.defaultId)
    assert.equal(message.modelRevision, cfg.revision)
    assert.equal(calls.length, 1)
    assert.ok(JSON.stringify(calls[0]).includes('加上整理文档'))
    assert.ok(!JSON.stringify(calls[0]).includes('复核'))
    assert.equal((await tasks()).length, 1)
    await configure('replacement-model')
    await send('试试旧模型设置', 'failed')
    assert.equal(calls.length, 1)
    await p.click('[data-wx=refresh]')
    await idle()
    assert.equal(await p.inputValue('.aw form select'), 'local')
    await send('查看任务', 'succeeded')
    assert.equal(calls.length, 1)
  } finally {
    model.closeAllConnections()
    model.close()
  }
  await p.click('[data-tab=agent]')
  await p.waitForSelector('#wx-chat')
  await p.click('[data-tab=connect]')
  await p.waitForSelector('[data-wx=login]')
  console.log('智能工作区历史、修改、取消、丢响应回查、同号重试、版本冲突和旧入口通过')
}, true)

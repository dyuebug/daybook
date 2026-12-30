const assert = require('node:assert/strict')
const http = require('node:http')
const { send, confirmChat } = require('./draft-smoke.cjs')

// 由主烟测调用，模型、数据库及应用端口均为隔离的本地测试资源。
module.exports = async function agentSmoke(page, snap) {
  const taskText = '帮我添加待办，明天上午九点整理学习计划'
  const noteBody = '\n  今天学会了间隔复习。\n\n为什么需要复盘？\n不要熬夜，先保证睡眠。  \n'
  const noteText = '记一下：' + noteBody
  const ledgerText = '2024-02-29 在街角的小店买了一本书籍，花了38.50元'
  const inputs = []
  const failures = []
  const model = http.createServer(async (request, response) => {
    try {
      assert.equal(request.url, '/v1/chat/completions')
      let raw = ''
      for await (const chunk of request) raw += chunk
      const { messages, model: name } = JSON.parse(raw)
      assert.equal(name, 'agent-smoke')
      assert.equal(messages.length, 2)
      assert.match(messages[0].content, /当前服务器本地时间/)
      const text = messages[1].content
      inputs.push(text)
      let action
      if (text === taskText)
        action = { action: 'task', title: '整理学习计划', date: '明天', time: '09:00' }
      else if (text === noteText)
        action = { action: 'note', title: '间隔复习笔记', body: '模型改写后的内容，应使用用户原文覆盖。' }
      else if (text === ledgerText)
        action = { action: 'expense', title: '书籍', date: '2024-02-29', amount: 38.5, tag: '购物' }
      else if (text === '帮我创建一个待办')
        action = { action: 'clarify', reply: '请补充具体的待办事项。' }
      else throw new Error('Unexpected model input')
      response.writeHead(200, { 'Content-Type': 'application/json' })
      response.end(JSON.stringify({ choices: [{ message: { content: JSON.stringify(action) } }] }))
    } catch (error) {
      failures.push(error.message)
      response.writeHead(500, { 'Content-Type': 'application/json' })
      response.end(JSON.stringify({ error: 'mock validation failed' }))
    }
  })
  await new Promise((resolve, reject) => {
    model.once('error', reject)
    model.listen(0, '127.0.0.1', resolve)
  })
  const base = new URL(page.url()).origin
  const api = async (body) => {
    const response = await page.request.post(base + '/api/assistant', {
      headers: { 'X-Daybook': '1', Origin: base },
      data: body,
    })
    assert.ok(response.ok(), await response.text())
    return response.json()
  }
  const ready = () => page.waitForSelector('#assistant:not([aria-busy]) #wx-chat')
  try {
    await api({
      action: 'model-service',
      provider: 'openai',
      baseUrl: 'http://127.0.0.1:' + model.address().port + '/v1',
      model: 'agent-smoke',
      apiKey: '',
      clearAPIKey: true,
    })
    await page.click('#side [data-act="go:assistant"]')
    await page.click('#assistant [data-tab="agent"]')
    await ready()
    await send(page, taskText)
    assert.match(await page.innerText('#wx-current'), /已添加待办 #[0-9]+「整理学习计划」/)
    await send(page, noteText)
    assert.match(await page.innerText('#wx-current'), /已记入「间隔复习笔记」/)
    const headers = { 'X-Daybook': '1', Origin: base }
    const stateResponse = await page.request.get(base + '/api/finance/state', { headers })
    assert.ok(stateResponse.ok(), await stateResponse.text())
    const { settings } = await stateResponse.json()
    const setFinanceModel = async allowModel => {
      const saved = await page.request.post(base + '/api/finance/settings', { headers, data: { ...settings, allowModel } })
      assert.ok(saved.ok(), await saved.text())
    }
    assert.equal(settings.allowModel, false)
    await confirmChat(page, '前天早餐12元', '12.00', true)
    assert.deepEqual(inputs, [taskText, noteText])
    await setFinanceModel(true)
    try {
      const book = await confirmChat(page, ledgerText, '38.50')
      assert.equal(book.date, '2024-02-29')
      assert.equal(book.type, 'expense')
      assert.match(book.title, /书籍/)
    } finally {
      await setFinanceModel(settings.allowModel)
    }
    const taxi = await confirmChat(page, '2024-02-29 下班打车32元', '32.00')
    assert.equal(taxi.type, 'expense')
    assert.match(taxi.title, /打车/)
    const income = await confirmChat(page, '2024-02-29 收到稿费500元', '500.00')
    assert.equal(income.type, 'income')
    assert.match(income.title, /稿费/)
    await send(page, '帮我创建一个待办')
    assert.match(await page.innerText('#wx-current'), /请补充具体的待办事项/)
    const result = await page.request.get(base + '/api/assistant', {
      headers: { 'X-Daybook': '1', Origin: base },
    })
    assert.ok(result.ok(), await result.text())
    const state = await result.json()
    const tasks = state.tasks.filter((task) => task.title === '整理学习计划')
    assert.equal(tasks.length, 1)
    assert.equal(tasks[0].time, '09:00')
    assert.equal(tasks[0].remind, true)
    const tomorrow = new Date()
    tomorrow.setDate(tomorrow.getDate() + 1)
    const date = [tomorrow.getFullYear(), String(tomorrow.getMonth() + 1).padStart(2, '0'), String(tomorrow.getDate()).padStart(2, '0')].join('-')
    assert.equal(tasks[0].date, date)
    const doc = state.docs.find((doc) => doc.title === '间隔复习笔记')
    assert.ok(doc)
    const detail = await api({ action: 'document', id: doc.id })
    assert.equal(detail.document.body, noteBody)
    assert.equal(detail.document.tag, '助手文档')
    await page.reload()
    await page.click('#assistant [data-tab="agent"]')
    await ready()
    assert.match(await page.innerText('#wx-current'), /间隔复习笔记/)
    await snap('assistant-natural-language')
    await page.click('#assistant [data-tab="tasks"]')
    await page.locator('[data-wx="done"]').filter({ hasText: '整理学习计划' }).waitFor()
    await page.click('#assistant a[href="#home"]')
    await page.click('#side [data-act="go:note"]')
    // 等待切入备忘录，避免命中首页时间轴与最近备忘录中的同名记录。
    await page.locator('.memo-list .note-card').getByText('间隔复习笔记', { exact: true }).click()
    assert.equal(await page.inputValue('#writer textarea'), noteBody)
    await snap('assistant-natural-language-note')
    await page.keyboard.press('Escape')
    assert.deepEqual(inputs, [taskText, noteText, ledgerText, '帮我创建一个待办'])
    assert.deepEqual(failures, [])
    console.log('Agent smoke passed: natural-language task, reminder fields, note body, ledger categories, clarification, reload, notebook')
  } finally {
    try {
      await api({ action: 'model-service-clear' })
    } finally {
      await new Promise((resolve) => model.close(resolve))
    }
  }
}

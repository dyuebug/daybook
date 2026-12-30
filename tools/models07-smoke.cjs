// node tools/models07-smoke.cjs <隔离单程序> 或 <同批后端> <同批前端> [--dev]
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const http = require('node:http')
const check = require('./review04-fixture.cjs')

check(async ({ p, api, instance, visit }) => {
  const calls = []
  const mock = http.createServer(async (req, res) => {
    let text = ''
    for await (const chunk of req) text += chunk
    const body = JSON.parse(text)
    calls.push(body.messages)
    res.end(JSON.stringify({ done: true, message: { content: '{"daybook":true}' }, prompt_eval_count: 4, eval_count: 3 }))
  })
  try {
    await new Promise(resolve => mock.listen(0, '127.0.0.1', resolve))
    const output = path.resolve(__dirname, '../artifacts/phase-review/phase-07')
    fs.mkdirSync(output, { recursive: true })
    const dir = fs.mkdtempSync(path.join(output, 'models-ui-'))
    const endpoint = 'assistant/models'
    const save = async (model, revision) => api(endpoint, {
      action: 'save', instance, revision, requestId: undefined,
      model: {
        provider: 'ollama', model, name: '合成模型 ' + model,
        baseUrl: 'http://127.0.0.1:' + mock.address().port, timeoutSeconds: 10,
        maxTokens: 128, contextLimit: 4096, stream: false,
      },
    })
    const first = (await save('alpha', 0)).defaultId
    const second = (await save('beta', 1)).models[1].id
    await visit('ai')
    const panel = p.locator('#assistant-models')
    const action = (key, box = panel) => box.locator('[data-am=' + key + ']').click()
    const editor = panel.locator('#model-routes')
    const select = name => editor.locator('[name=' + name + ']')
    await action('assign')
    await select('agent').selectOption(second)
    await select('agentFallback').selectOption(second)
    await action('routes')
    await editor.getByText(/不同的主模型/).waitFor()
    await select('agentFallback').selectOption(first)
    assert.equal(await editor.locator('output').textContent(), '')
    const protect = p.waitForEvent('dialog')
    await p.evaluate(() => { location.hash = 'home' })
    const dialog = await protect
    assert.match(dialog.message(), /未保存/)
    await dialog.dismiss()
    assert.equal(await select('agent').inputValue(), second)
    await p.setViewportSize({ width: 390, height: 844 })
    await p.emulateMedia({ colorScheme: 'dark' })
    await editor.scrollIntoViewIfNeeded()
    assert.equal(await editor.evaluate(el => el.scrollWidth <= el.clientWidth + 1), true)
    await p.screenshot({ path: path.join(dir, 'routes.png'), animations: 'disabled' })
    await action('routes')
    await panel.getByText('已保存', { exact: true }).waitFor()
    await p.reload()
    await action('assign')
    assert.equal(await select('agent').inputValue(), second)
    assert.equal(await select('agentFallback').inputValue(), first)
    await action('close', editor)
    assert.equal(calls.length, 0)
    const row = panel.locator(`.am-model[data-id="${second}"]`)
    await action('probe', row)
    await row.getByText(/JSON 符合预期/).waitFor()
    assert.deepEqual(calls, [[{ role: 'user', content: '请只返回 JSON 对象 {"daybook":true}' }]])
    await action('refresh')
    await row.getByText(/7 Token/).waitFor()
    const state = await api(endpoint)
    assert.equal(state.usage[second].probe.totalTokens, 7)
    await p.setViewportSize({ width: 1366, height: 768 })
    await p.emulateMedia({ colorScheme: 'light' })
    await p.reload()
    await row.getByText(/7 Token/).waitFor()
    await row.scrollIntoViewIfNeeded()
    await p.screenshot({ path: path.join(dir, 'usage.png'), animations: 'disabled' })
    assert.equal(calls.length, 1)
    console.log('通过场景分配、未保存保护、窄屏深色布局、能力探测、统计持久化。截图', dir)
  } finally {
    mock.close()
    mock.closeAllConnections()
  }
})

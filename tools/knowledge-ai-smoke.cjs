// node tools/knowledge-ai-smoke.cjs [--split]。使用临时构建、隔离库和回环模型，窄屏为桌面模拟。
const { chromium } = require('playwright')
const { execFileSync, spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const http = require('node:http')
const path = require('node:path')

const root = path.resolve(__dirname, '..')
const artifacts = path.join(root, 'artifacts')
fs.mkdirSync(artifacts, { recursive: true })
const dir = fs.mkdtempSync(path.join(artifacts, 'knowledge-ai-'))
const split = process.argv.includes('--split')
const children = []
const failures = []
const key = 'mock-only-knowledge-key'
const reply = '<b data-unsafe>模拟回答</b>'
let browser,
  page,
  calls = 0
let pending, cancelled, finishStream

const model = http.createServer(async (req, res) => {
  try {
    calls++
    let raw = ''
    for await (const chunk of req) raw += chunk
    const body = JSON.parse(raw)
    assert.equal(body.messages.length, 1)
    const streaming = body.messages[0].content === '分段验证'
    if (!streaming) assert.equal(body.messages[0].content, 'OK')
    if (body.model === 'ollama-smoke') {
      assert.equal(req.url, '/api/chat')
      assert.equal(body.stream, false)
      assert.equal(req.headers.authorization, undefined)
      res.writeHead(200, { 'Content-Type': 'application/json' })
      return res.end(JSON.stringify({ message: { content: reply }, done: true }))
    }
    assert.equal(req.url, '/v1/chat/completions')
    assert.equal(body.model, 'chat-smoke')
    assert.equal(body.stream, true)
    assert.equal(req.headers.authorization, 'Bearer ' + key)
    res.writeHead(200, { 'Content-Type': 'text/event-stream' })
    res.write('data: ' + JSON.stringify({ choices: [{ delta: { content: reply } }] }) + '\n\n')
    if (streaming) {
      // 首段必须先到达浏览器。若代理缓冲了整个响应，超时后主动终止。
      await new Promise((resolve, reject) => {
        const timer = setTimeout(() => reject(new Error('首段未及时到达浏览器')), 5000)
        finishStream = () => {
          clearTimeout(timer)
          resolve()
        }
      })
    }
    if (pending) {
      res.once('close', cancelled)
      pending()
      pending = undefined
      return
    }
    res.write('data: {"choices":[{"delta":{},"finish_reason":"stop"}]}\n\n')
    res.end('data: {"choices":[],"usage":{"prompt_tokens":2,"completion_tokens":3}}\n\ndata: [DONE]\n\n')
  } catch (error) {
    failures.push(error.message)
    if (!res.headersSent) res.writeHead(500)
    res.end()
  }
})

async function start(name, pkg, args) {
  const file = path.join(dir, name + (process.platform === 'win32' ? '.exe' : ''))
  execFileSync('go', ['build', '-o', file, pkg], { cwd: root, windowsHide: true })
  const child = spawn(file, ['-port', '0', ...args], { cwd: dir, windowsHide: true })
  children.push(child)
  let timer
  try {
    return await new Promise((resolve, reject) => {
      timer = setTimeout(() => reject(new Error('临时服务启动超时')), 10000)
      child.once('error', reject)
      child.once('exit', (code) => reject(new Error('临时服务退出 ' + code)))
      let log = ''
      child.stderr.setEncoding('utf8')
      child.stderr.on('data', (part) => {
        log += part
        const match = log.match(/http:\/\/127\.0\.0\.1:\d+(?=[/\s])/)
        if (match) resolve(match[0])
      })
    })
  } finally {
    clearTimeout(timer)
  }
}

const control = (action, box = page) => box.locator('[data-ai=' + action + ']')
const row = (name) => page.locator('.kb-ai li[data-model]').filter({ hasText: name })
const field = (name) => page.locator('.kb-ai-form [name=' + name + ']')
const snapshot = (name) => page.screenshot({ path: path.join(dir, name + '.png') })

async function settings(action) {
  const [response] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/api/knowledge/ai/settings')),
    action(),
  ])
  const raw = await response.text()
  assert.ok(!raw.includes(key), '设置接口泄露了测试密钥')
  assert.equal(response.status(), 200, raw)
  return JSON.parse(raw)
}

async function save(name, provider, baseUrl, id) {
  await control('new').click()
  await field('provider').selectOption(provider)
  await field('name').fill(name)
  await field('baseUrl').fill(baseUrl)
  await field('model').fill(id)
  await field('stream').setChecked(provider === 'openai')
  if (provider === 'openai') await field('apiKey').fill(key)
  const data = await settings(() => page.locator('.kb-ai-form button[type=submit]').click())
  await row(name).waitFor()
  return data.models.find((entry) => entry.model === id)
}

async function verifyCancellation() {
  // 在模型端收到请求后才取消，并检查 Go 是否也断开上游连接。
  const started = new Promise((resolve) => (pending = resolve))
  const stopped = new Promise((resolve) => (cancelled = resolve))
  let timer
  const deadline = new Promise((_, reject) => {
    timer = setTimeout(() => reject(new Error('取消未到达本机模拟服务')), 6000)
  })
  try {
    const item = row('兼容服务')
    await control('test', item).click()
    await Promise.race([started, deadline])
    await control('cancel', item).click()
    await Promise.race([stopped, deadline])
    await control('cancel', item).waitFor({ state: 'hidden' })
    await item.locator('output').filter({ hasText: '已取消' }).waitFor()
  } finally {
    clearTimeout(timer)
  }
}

async function verifyRemoteNotice() {
  // 远程地址只检查告知与拒绝。即使确认逻辑失效，请求也不能离开浏览器。
  await page.route('**/api/knowledge/ai/test', (route) => {
    failures.push('未经确认即发出远程测试请求')
    return route.abort()
  })
  const remote = await save('远程确认', 'openai', 'https://model.invalid/v1', 'remote-smoke')
  assert.equal(remote.local, false)
  let message = ''
  page.once('dialog', (dialog) => {
    message = dialog.message()
    return dialog.dismiss()
  })
  await control('test', row('远程确认')).click()
  assert.match(message, /model\.invalid.*OK.*文档/)
}

async function verifyStream(id, revision) {
  await page.exposeFunction('receivedFirstEvent', () => finishStream())
  const stream = await page.evaluate(
    async (data) => {
      const response = await fetch('/api/knowledge/ai/generate', {
        method: 'POST',
        headers: { 'X-Daybook': '1', 'Content-Type': 'application/json' },
        body: JSON.stringify(data),
      })
      const reader = response.body.getReader()
      const decoder = new TextDecoder()
      let body = ''
      let notified = false
      for (;;) {
        const { done, value } = await reader.read()
        if (done) break
        body += decoder.decode(value, { stream: true })
        if (!notified && body.includes('\n\n')) {
          notified = true
          await window.receivedFirstEvent()
        }
      }
      return { type: response.headers.get('Content-Type'), body: body + decoder.decode() }
    },
    { id, revision, prompt: '分段验证' },
  )
  assert.match(stream.type, /^text\/event-stream/)
  const events = stream.body.trim().split('\n\n')
  assert.deepEqual(
    events.map((event) => event.split('\n')[0]),
    ['event: delta', 'event: done'],
  )
  assert.equal(JSON.parse(events[0].split('data: ')[1]).text, reply)
  assert.equal(JSON.parse(events[1].split('data: ')[1]).usage.totalTokens, 5)
}

async function checkLayout(selector) {
  const overflow = await page.evaluate((selector) => {
    const items = [document.documentElement, ...document.querySelectorAll(selector)]
    return items.filter((el) => el.scrollWidth > el.clientWidth + 1).map((el) => el.className)
  }, selector)
  assert.deepEqual(overflow, [])
}

async function main() {
  console.log('AI 设置隔离测试目录', dir)
  let origin = await start('daybook', split ? './cmd/backend' : '.', ['-data', dir])
  if (split)
    origin = await start('frontend', './cmd/frontend', [
      '-api-port',
      new URL(origin).port,
      '-dir',
      path.join(root, 'frontend'),
    ])
  await new Promise((resolve, reject) => {
    model.once('error', reject)
    model.listen(0, '127.0.0.1', resolve)
  })
  const base = 'http://127.0.0.1:' + model.address().port
  browser = await chromium.launch(process.platform === 'win32' ? { channel: 'msedge' } : {})
  page = await browser.newPage({ viewport: { width: 1366, height: 900 } })
  page.setDefaultTimeout(8000)
  page.on('pageerror', (error) => failures.push(error.message))
  await page.route(/^https?:\/\//, (route) => {
    if (new URL(route.request().url()).origin === origin) return route.continue()
    failures.push('浏览器尝试直接连接其他服务')
    return route.abort()
  })
  await page.goto(origin + '/#knowledge')
  const initial = await settings(() => page.locator('[data-kb=ai]:visible').first().click())
  assert.equal(initial.enabled, false)
  assert.deepEqual(initial.models, [])
  const first = await save('兼容服务', 'openai', base + '/v1', 'chat-smoke')
  assert.ok(first.local && first.apiKeySet)
  assert.equal(await control('test', row('兼容服务')).isEnabled(), false)
  const second = await save('本机服务', 'ollama', base, 'ollama-smoke')
  assert.ok(second.local && !second.apiKeySet)
  assert.equal((await settings(() => control('enable').click())).enabled, true)
  await settings(() => control('default', row('本机服务')).click())
  const state = await settings(() => page.reload())
  assert.equal(state.defaultId, second.id)
  assert.equal(state.enabled, true)
  assert.equal(calls, 0, '保存、切换或刷新意外触发了模型调用')
  for (const name of ['兼容服务', '本机服务']) {
    const item = row(name)
    await control('test', item).click()
    await item.locator('output').filter({ hasText: reply }).waitFor()
    assert.equal(await page.locator('[data-unsafe]').count(), 0)
  }
  assert.equal(calls, 2)
  assert.match(await row('兼容服务').locator('output').innerText(), /输入 2.*输出 3/)
  await verifyStream(first.id, state.revision)
  await checkLayout('.kb-ai, .kb-ai li')
  await snapshot('desktop')
  await verifyCancellation()
  await page.setViewportSize({ width: 320, height: 720 })
  await page.waitForFunction(() => document.getElementById('side').getBoundingClientRect().right <= 0)
  await checkLayout('.kb-ai, .kb-ai li')
  await snapshot('narrow')
  await control('edit', row('兼容服务')).click()
  assert.equal(await field('apiKey').inputValue(), '')
  assert.equal(await field('apiKey').getAttribute('type'), 'password')
  assert.ok(
    !(await page.evaluate(() => JSON.stringify([localStorage, sessionStorage, document.body.innerHTML]))).includes(key),
  )
  await checkLayout('dialog[open], .kb-ai-form')
  await snapshot('narrow-edit')
  await page.goBack()
  await page.locator('.kb-ai-form').waitFor({ state: 'hidden' })
  await control('edit', row('兼容服务')).click()
  await field('temperature').fill('0')
  const edited = await settings(() => page.locator('.kb-ai-form button[type=submit]').click())
  const saved = edited.models.find((m) => m.id === first.id)
  assert.equal(saved.temperature, 0)
  assert.equal(saved.apiKeySet, true)
  await control('edit', row('兼容服务')).click()
  await field('baseUrl').fill(base + '/v2')
  await page.locator('.kb-ai-form button[type=submit]').click()
  await page.locator('.kb-ai-form output').filter({ hasText: '清除原密钥' }).waitFor()
  await field('clearApiKey').check()
  const cleared = await settings(() => page.locator('.kb-ai-form button[type=submit]').click())
  assert.equal(cleared.models.find((m) => m.id === first.id).apiKeySet, false)
  assert.equal((await settings(() => control('enable').click())).enabled, false)
  const assistant = await page.request.post(origin + '/api/assistant', {
    headers: { 'X-Daybook': '1', Origin: origin },
    data: { action: 'model-service', provider: 'openai', baseUrl: base + '/v1', model: 'assistant-smoke', apiKey: key },
  })
  assert.equal(assistant.status(), 200)
  assert.ok((await settings(() => page.reload())).assistant.apiKeySet)
  page.once('dialog', (dialog) => dialog.accept())
  const copied = await settings(() => control('import').click())
  assert.ok(copied.models.find((m) => m.model === 'assistant-smoke').apiKeySet)
  assert.equal(copied.enabled, false)
  await settings(() => control('enable').click())
  await verifyRemoteNotice()
  page.once('dialog', (dialog) => dialog.accept())
  const removed = await settings(() => control('delete', row('本机服务')).click())
  assert.ok(!removed.models.some((m) => m.id === second.id))
  assert.equal(removed.enabled, false)
  assert.equal(calls, 4)
  assert.deepEqual(failures, [])
  console.log('AI 设置桌面及 320px 模拟通过，含脱敏、默认模型、普通与流式连接、取消及不可信输出。')
}

function stop() {
  while (children.length) children.pop().kill()
}
process.once('exit', stop)
main()
  .catch(async (error) => {
    console.error(error, failures)
    process.exitCode = 1
    if (page) await snapshot('failed').catch(() => {})
  })
  .finally(async () => {
    stop()
    model.close()
    model.closeAllConnections()
    await browser?.close()
  })

// node tools/assistant-models-smoke.cjs [--split]。程序、数据库和模拟模型均为本次测试独享。
const { chromium } = require('playwright')
const { execFileSync, spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const http = require('node:http')
const path = require('node:path')

const root = path.resolve(__dirname, '..')
const artifacts = path.join(root, 'artifacts')
fs.mkdirSync(artifacts, { recursive: true })
const dir = fs.mkdtempSync(path.join(artifacts, 'assistant-models-'))
const children = [],
  failures = [],
  calls = []
const key = 'test-only-private-key'
const reply = '<b data-untrusted>已连接</b>'
const endpoint = '/api/assistant/models'
let page, browser, origin, started, stopped

async function start(name, pkg, args) {
  const exe = path.join(dir, name + (process.platform === 'win32' ? '.exe' : ''))
  execFileSync('go', ['build', '-o', exe, pkg], { cwd: root, windowsHide: true })
  const child = spawn(exe, ['-port', '0', ...args], { cwd: dir, windowsHide: true })
  children.push(child)
  let timer
  try {
    return await new Promise((resolve, reject) => {
      let log = ''
      timer = setTimeout(() => reject(new Error(name + ' 启动超时')), 10000)
      child.once('error', reject)
      child.once('exit', (code) => reject(new Error(name + ' 退出 ' + code)))
      child.stderr.on('data', (chunk) => {
        log += chunk
        const match = log.match(/http:\/\/127\.0\.0\.1:\d+(?=[/\s])/)
        if (match) resolve(match[0])
      })
    })
  } finally {
    clearTimeout(timer)
  }
}

const mock = http.createServer(async (req, res) => {
  try {
    calls.push(req.url)
    if (req.url.startsWith('/v1/')) assert.equal(req.headers.authorization, 'Bearer ' + key)
    else assert.equal(req.headers.authorization, undefined)
    if (req.url === '/v1/models')
      return res.end(JSON.stringify({ data: [{ id: 'chat-small' }, { id: 'chat-large' }] }))
    let raw = ''
    for await (const chunk of req) raw += chunk
    const body = JSON.parse(raw)
    assert.deepEqual(
      body.messages.map((m) => m.content),
      ['OK'],
    )
    if (req.url === '/api/chat') {
      if (body.model === 'unavailable') {
        res.writeHead(503)
        return res.end('upstream-private-detail')
      }
      assert.equal(body.model, 'local-chat')
      return res.end(JSON.stringify({ message: { content: reply }, done: true }))
    }
    assert.equal(req.url, '/v1/chat/completions')
    assert.equal(body.model, 'chat-large')
    assert.equal(body.temperature, 0)
    if (started) {
      res.once('close', stopped)
      started()
      started = undefined
      return
    }
    res.end(
      JSON.stringify({
        choices: [{ message: { content: reply } }],
        usage: { prompt_tokens: 2, completion_tokens: 3 },
      }),
    )
  } catch (err) {
    failures.push(err.message)
    res.writeHead(500)
    res.end()
  }
})

const panel = () => page.locator('#assistant-models')
const form = () => page.locator('#model-service')
const row = (id) => panel().locator('.am-model[data-id="' + id + '"]')
const field = (name) => form().locator('[name=' + name + ']')
const click = (action, box = panel()) => box.locator('[data-am=' + action + ']').click()
const headers = () => ({ 'X-Daybook': '1', Origin: origin })
const state = async () => (await page.request.get(origin + endpoint, { headers: headers() })).json()

async function request(action, status = 200) {
  const [res] = await Promise.all([page.waitForResponse((r) => r.url().endsWith(endpoint)), action()])
  const raw = await res.text()
  assert.ok(!raw.includes(key) && !raw.includes('upstream-private-detail'), '敏感信息出现在响应中')
  assert.equal(res.status(), status, raw)
  return JSON.parse(raw)
}

async function snapshot(name) {
  const overflow = await page.evaluate(() =>
    [document.documentElement, ...document.querySelectorAll('#assistant-models, .am-model, #model-service')]
      .filter((el) => el.scrollWidth > el.clientWidth + 1)
      .map((el) => el.id || el.className),
  )
  assert.deepEqual(overflow, [])
  const options = { path: path.join(dir, name + '.png'), animations: 'disabled' }
  if (name === 'narrow-edit') {
    await form().evaluate((el) => el.scrollIntoView({ block: 'start' }))
    return page.screenshot(options)
  }
  await panel().screenshot(options)
}

async function cancel(item) {
  const ready = new Promise((resolve) => (started = resolve))
  const closed = new Promise((resolve) => (stopped = resolve))
  let timer
  try {
    const deadline = new Promise((_, reject) => {
      timer = setTimeout(() => reject(new Error('取消没有传递到模拟服务')), 6000)
    })
    await click('test', item)
    await Promise.race([ready, deadline])
    await click('cancel')
    await Promise.race([closed, deadline])
    await item.locator('output').filter({ hasText: '已取消' }).waitFor()
  } finally {
    clearTimeout(timer)
  }
}

async function main() {
  console.log('助手模型服务隔离目录', dir)
  const split = process.argv.includes('--split')
  origin = await start('daybook', split ? './cmd/backend' : '.', ['-data', dir])
  if (split)
    origin = await start('frontend', './cmd/frontend', [
      '-api-port',
      new URL(origin).port,
      '-dir',
      path.join(root, 'frontend'),
    ])
  await new Promise((resolve, reject) => {
    mock.once('error', reject)
    mock.listen(0, '127.0.0.1', resolve)
  })
  const base = 'http://127.0.0.1:' + mock.address().port
  browser = await chromium.launch(process.platform === 'win32' ? { channel: 'msedge' } : {})
  page = await browser.newPage({ viewport: { width: 1440, height: 940 }, colorScheme: 'light' })
  page.setDefaultTimeout(6000)
  page.on('pageerror', (e) => failures.push(e.message))
  await page.route(/^https?:\/\//, (route) => {
    const req = route.request()
    if (new URL(req.url()).origin === origin && !req.postData()?.includes('model.invalid')) return route.continue()
    failures.push('未经允许访问外部模型')
    return route.abort()
  })
  const old = await page.request.post(origin + '/api/assistant', {
    headers: headers(),
    data: { action: 'model-service', provider: 'openai', baseUrl: base + '/v1', model: 'chat-small', apiKey: key },
  })
  assert.equal(old.status(), 200)
  const initial = await request(() => page.goto(origin + '/#settings'))
  const first = initial.defaultId
  assert.ok(initial.enabled && initial.models[0].apiKeySet)
  await row(first).waitFor()
  await snapshot('legacy')
  await click('edit', row(first))
  assert.equal(await field('model').inputValue(), 'chat-small')
  assert.equal(await field('apiKey').inputValue(), '')
  assert.equal(await field('apiKey').getAttribute('type'), 'password')
  await field('name').fill('日程助手')
  assert.deepEqual(calls, [])
  await request(() => click('list', form()))
  await page.locator('#model-choice').selectOption('chat-large')
  assert.equal(await field('model').inputValue(), 'chat-large')
  await form().locator('details summary').first().click()
  await field('temperature').fill('0')
  await field('maxTokens').fill('720')
  await request(() => click('test', form()))
  await form()
    .getByText(/连接成功/)
    .first()
    .waitFor()
  assert.equal((await state()).models[0].model, 'chat-small')
  assert.equal(await page.locator('[data-untrusted]').count(), 0)
  const save = () => request(() => form().locator('button[type=submit]').click())
  const edited = await save()
  assert.ok(edited.models[0].apiKeySet && edited.models[0].model === 'chat-large')
  await form().waitFor({ state: 'hidden' })
  await cancel(row(first))
  await click('new')
  await field('provider').selectOption('ollama')
  await field('name').fill('本地学习')
  await field('baseUrl').fill(base)
  await field('model').fill('unavailable')
  const failed = await request(() => click('test', form()), 502)
  await form().getByText(failed.error).first().waitFor()
  await field('model').fill('local-chat')
  await request(() => click('test', form()))
  const added = await save()
  const second = added.models.find((m) => m.model === 'local-chat').id
  assert.equal(added.defaultId, first)
  await request(() => click('default', row(second)))
  assert.equal((await request(() => page.reload())).defaultId, second)
  await row(second).waitFor()
  await snapshot('desktop')
  const palette = () => panel().evaluate((el) => [getComputedStyle(el).backgroundColor, getComputedStyle(el).color])
  const light = await palette()
  await page.emulateMedia({ colorScheme: 'dark' })
  await snapshot('dark')
  assert.notDeepEqual(await palette(), light)
  await page.emulateMedia({ colorScheme: 'light' })
  await click('edit', row(first))
  await form().locator('details summary').first().click()
  assert.equal(await field('temperature').inputValue(), '0')
  assert.equal(await field('maxTokens').inputValue(), '720')
  await snapshot('edit')
  await page.setViewportSize({ width: 320, height: 720 })
  await page.waitForFunction(() => document.getElementById('side').getBoundingClientRect().right <= 0)
  await snapshot('narrow-edit')
  assert.ok(
    !(await page.evaluate(() => JSON.stringify([localStorage, sessionStorage, document.body.innerHTML]))).includes(
      key,
    ),
  )
  await field('baseUrl').fill('https://model.invalid/v1')
  await field('clearApiKey').check()
  let warning = ''
  page.once('dialog', (d) => {
    warning = d.message()
    return d.dismiss()
  })
  await click('test', form())
  assert.match(warning, /model\.invalid/)
  await click('close', form())
  await snapshot('narrow')
  assert.equal((await request(() => click('enable'))).enabled, false)
  assert.equal((await request(() => click('enable'))).enabled, true)
  let impact
  page.once('dialog', (d) => {
    impact = d.message()
    return d.dismiss()
  })
  await click('delete', row(second))
  assert.match(impact, /关闭/)
  assert.equal((await state()).defaultId, second)
  page.once('dialog', (d) => d.accept())
  const removed = await request(() => click('delete', row(second)))
  assert.ok(!removed.enabled && removed.defaultId === first)
  page.once('dialog', (d) => d.accept())
  assert.deepEqual((await request(() => click('delete', row(first)))).models, [])
  await request(() => page.reload())
  await form().waitFor()
  await field('name').fill('首个服务')
  await field('baseUrl').fill(base)
  await field('model').fill('local-chat')
  const fresh = await save()
  assert.ok(fresh.enabled && fresh.defaultId === fresh.models[0].id)
  assert.deepEqual(calls, ['/v1/models', '/v1/chat/completions', '/v1/chat/completions', '/api/chat', '/api/chat'])
  assert.deepEqual(failures, [])
  console.log('通过助手服务配置、密钥保护、请求取消、默认模型和多视口布局检查。')
}

function stop() {
  while (children.length) children.pop().kill()
}
process.once('exit', stop)
main()
  .catch(async (error) => {
    console.error(error, failures)
    process.exitCode = 1
    if (page) await page.screenshot({ path: path.join(dir, 'failed.png') }).catch(() => {})
  })
  .finally(async () => {
    stop()
    mock.close()
    mock.closeAllConnections()
    await browser?.close()
  })

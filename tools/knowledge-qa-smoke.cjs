// node tools/knowledge-qa-smoke.cjs [--split]。独立临时库、回环模型和桌面 Edge 触摸模拟。
const { chromium } = require('playwright')
const { execFileSync, spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const http = require('node:http')
const path = require('node:path')

const root = path.resolve(__dirname, '..')
const artifacts = path.join(root, 'artifacts')
fs.mkdirSync(artifacts, { recursive: true })
const dir = fs.mkdtempSync(path.join(artifacts, 'knowledge-qa-'))
const split = process.argv.includes('--split')
const children = []
const failures = []
const calls = []
const target = '梧桐计划'
const question = '梧桐计划的交付日期是什么时候？'
const evidence = '梧桐计划的交付日期是五月十六日。'
const protectedText = '隐藏材料：旧交付日期是元旦'
let origin, browser, page, book, doc, settings, sessionID, answer, mode, cancelled

// 不接受测试回环服务以外的模型。检查真实发送给模型的正文及指令边界。
const model = http.createServer(async (req, res) => {
  try {
    let raw = ''
    req.setEncoding('utf8')
    for await (const part of req) raw += part
    const request = JSON.parse(raw)
    assert.equal(req.url, '/v1/chat/completions')
    assert.equal(request.messages[0].role, 'system')
    assert.equal(request.messages.at(-1).role, 'user')
    assert.ok(!request.messages[0].content.includes(evidence))
    assert.ok(!raw.includes(protectedText))
    const context = JSON.parse(request.messages.at(-1).content)
    assert.ok(Array.isArray(context.evidence))
    assert.ok(!raw.includes(doc.id) && !raw.includes(book.id))
    for (const source of context.evidence) {
      assert.ok(!source.bookName && !source.documentId && !source.bookId)
      assert.equal(typeof source.text, 'string')
    }
    calls.push(request)
    if (mode === 'error') {
      res.writeHead(503)
      return res.end('不应显示的上游响应')
    }
    if (!request.stream) {
      res.writeHead(200, { 'Content-Type': 'application/json' })
      return res.end(
        JSON.stringify({
          choices: [{ message: { content: answer }, finish_reason: 'stop' }],
        }),
      )
    }
    res.writeHead(200, { 'Content-Type': 'text/event-stream' })
    const send = (content) => res.write('data: ' + JSON.stringify({ choices: [{ delta: { content } }] }) + '\n\n')
    send(answer.slice(0, 4))
    if (mode === 'wait')
      return res.once('close', () => {
        cancelled = true
      })
    send(answer.slice(4))
    res.end('data: {"choices":[{"delta":{},"finish_reason":"stop"}]}\n\ndata: [DONE]\n\n')
  } catch (e) {
    failures.push(e.message)
    if (!res.headersSent) res.writeHead(500)
    res.end()
  }
})

async function start(name, pkg, args) {
  const file = path.join(dir, name + (process.platform === 'win32' ? '.exe' : ''))
  execFileSync('go', ['build', '-o', file, pkg], {
    cwd: root,
    windowsHide: true,
  })
  const child = spawn(file, ['-port', '0', ...args], {
    cwd: dir,
    windowsHide: true,
  })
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

const qa = (key) => page.locator('[data-qa="' + key + '"]')
const visible = (key) => page.locator('[data-qa="' + key + '"]:visible')
const sessions = () => api('ai/sessions')
const session = () => api('ai/session?id=' + sessionID)
const docURL = () => origin + '/#knowledge/' + book.id + '/' + doc.id
async function snapshot(name) {
  const overflow = await page
    .locator('.kb-qa')
    .evaluate((el) =>
      [el, document.documentElement]
        .filter((item) => item.scrollWidth > item.clientWidth + 1)
        .map((item) => item.className),
    )
  assert.deepEqual(overflow, [], name + ' 页面不应横向溢出')
  await page.screenshot({ path: path.join(dir, name + '.png') })
}

const waitPost = (path) =>
  page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/api/knowledge/' + path))

async function api(path, data) {
  const response = await page.request.fetch(origin + '/api/knowledge/' + path, {
    method: data ? 'POST' : 'GET',
    headers: { 'X-Daybook': '1', Origin: origin },
    data,
  })
  assert.equal(response.status(), 200, await response.text())
  return response.json()
}

async function seed() {
  const initial = await api('ai/settings')
  assert.equal(initial.enabled, false)
  const defaults = {
    provider: 'openai',
    baseUrl: 'http://127.0.0.1:' + model.address().port + '/v1',
    stream: true,
    temperature: 0.2,
    timeoutSeconds: 20,
    contextLimit: 8192,
    maxTokens: 1000,
  }
  const add = (revision, name, model) =>
    api('ai/settings', {
      action: 'save',
      revision,
      model: { ...defaults, name, model },
    })
  const local = await add(initial.revision, '本地问答', 'qa-stream')
  const saved = await add(local.revision, '模拟远程', 'mock-cloud')
  settings = await api('ai/settings', {
    revision: saved.revision,
    action: 'enable',
    enabled: true,
  })
  book = await api('books/save', { name: '产品手册' })
  const secret = await api('books/save', { name: '归档项目' })
  const title = '项目进度'
  const body = '例行工作周报。\n\n'.repeat(56) + '## 交付节点\n\n' + evidence + '\n\n负责人是小林。'
  doc = await api('documents/create', { bookId: book.id, title, body })
  await api('documents/create', {
    bookId: secret.id,
    title,
    body: target + protectedText,
  })
  assert.ok(settings.enabled)
  await page.goto(origin + '/#knowledge')
  await page.locator('[data-kb=qa]').first().click()
  await qa('model').locator('option').first().waitFor({ state: 'attached' })
  assert.equal(await qa('mode').inputValue(), 'strict')
  assert.equal(await qa('scope').inputValue(), 'all')
  await setPolicy(secret.id, 'deny')
  assert.equal(calls.length, 0)
  assert.deepEqual(await sessions(), [])
}

async function setPolicy(id, value, grant) {
  await qa('policy').click()
  const fields = page.locator('.qa-dialog select')
  await fields.first().selectOption(id)
  await fields.last().selectOption(value)
  if (grant) await page.locator('.qa-grants input[value="' + grant + '"]').check()
  const [policy] = await Promise.all([waitPost('ai/policy'), qa('apply-policy').click()])
  assert.equal(policy.status(), 200)
  const row = (await api('ai/policies')).find((b) => b.bookId === id)
  assert.equal(row.mode, value)
  if (grant) assert.deepEqual(row.modelIds, [grant])
  await qa('apply-policy').waitFor({ state: 'hidden' })
}

async function history(enabled) {
  if ((await qa('history').isChecked()) === enabled) return
  if (!(await qa('history').isVisible())) await visible('sessions').first().click()
  await qa('history').setChecked(enabled)
}

async function ask(q, output, expected) {
  answer = output
  const n = calls.length
  await qa('question').fill(q)
  const [response] = await Promise.all([waitPost('ai/ask'), qa('send').click()])
  assert.ok(response.ok(), '问答请求失败 ' + response.status())
  await qa('answer')
    .last()
    .filter({ hasText: expected || output })
    .waitFor()
  await qa('stop').waitFor({ state: 'hidden' })
  assert.equal(calls.length, n + 1)
  return calls.at(-1)
}

async function questions() {
  await history(true)
  const request = await ask(question, '交付日期是五月十六日。[1]', '五月十六日')
  assert.ok(request.messages.at(-1).content.includes(evidence))
  const list = await sessions()
  assert.equal(list.length, 1)
  sessionID = list[0].id
  const data = await session()
  assert.equal(data.messages.length, 1)
  const first = data.messages[0]
  assert.equal(first.question, question)
  assert.equal(first.scope.kind, 'all')
  assert.equal(first.mode, 'strict')
  assert.ok(first.sources.length)
  assert.ok(first.sources.every((s) => s.documentId === doc.id && s.bookId === book.id && s.revision === doc.revision))
  await visible('citation').first().waitFor()
  await snapshot('desktop')
  await page.evaluate(() =>
    Object.defineProperty(navigator, 'clipboard', {
      value: {
        writeText: async (text) => {
          document.body.dataset.copied = text
        },
      },
    }),
  )
  await visible('copy').last().click()
  assert.match(await page.locator('body').getAttribute('data-copied'), /五月十六日/)
  const follow = await ask('那负责人呢？', '负责人是小林。[1]', '小林')
  assert.ok(JSON.stringify(follow).includes('小林'))
  const prompt = JSON.parse(follow.messages.at(-1).content)
  assert.ok(prompt.previousQuestions.includes(question))
  assert.ok(!JSON.stringify(prompt).includes(first.answer))
  assert.equal((await session()).messages.length, 2)
  await visible('citation').first().click()
  await page.waitForURL(docURL())
  await page.waitForFunction(() => document.querySelector('.kb-preview')?.scrollTop > 100)
  await page.goBack()
  await qa('answer').filter({ hasText: '小林' }).waitFor()
  await qa('answer').filter({ hasText: '五月十六日' }).waitFor()
}

async function regenerateAndSave() {
  assert.equal(await qa('scope').inputValue(), 'all')
  answer = '梧桐计划由小林负责。[1]'
  await Promise.all([waitPost('ai/ask'), visible('retry').last().click()])
  await qa('answer').last().filter({ hasText: '由小林负责' }).waitFor()
  assert.deepEqual(JSON.parse(calls.at(-1).messages.at(-1).content).previousQuestions, [question])
  await qa('stop').waitFor({ state: 'hidden' })
  await visible('save').last().click()
  await qa('save-book').selectOption(book.id)
  await qa('save-title').fill('交付信息')
  assert.equal(await qa('save-links').isChecked(), false)
  const [created] = await Promise.all([waitPost('documents/create'), qa('confirm-save').click()])
  assert.equal(created.status(), 200)
  const result = await created.json()
  assert.equal(result.title, '交付信息')
  assert.equal(result.bookId, book.id)
  assert.match(result.body, /由小林负责/)
  assert.equal(result.body, answer)
  assert.equal((await api('document?id=' + doc.id)).body, doc.body)
}

async function reopen() {
  await page.goto(origin + '/#knowledge/qa')
  await qa('model').locator('option').first().waitFor({ state: 'attached' })
  if (!(await visible('session').first().isVisible())) await qa('sessions').first().click()
  await visible('session').first().click()
  await qa('answer').first().waitFor()
}

async function manage() {
  await reopen()
  page.once('dialog', (dialog) => dialog.accept('产品交付咨询'))
  await Promise.all([waitPost('ai/session'), visible('rename').first().click()])
  assert.equal((await session()).name, '产品交付咨询')
  await visible('new').first().click()
  await qa('answer').first().waitFor({ state: 'hidden' })
  await history(false)
  const n = calls.length
  await qa('question').fill('ZXQ984718_LUNAR')
  await qa('send').click()
  await qa('answer').filter({ hasText: '当前知识库中没有找到足够的相关资料。' }).waitFor()
  assert.equal(calls.length, n)
  await qa('mode').selectOption('mixed')
  await ask(question, '【知识库】\n交付日期为五月十六日。[1]\n【通用知识】\n建议预留验收时间。', '预留验收时间')
  assert.equal((await sessions()).length, 1)
  await qa('mode').selectOption('strict')
  await ask(question, '交付日期为五月十六日。[1] <img data-untrusted> [999]', '无效引用')
  assert.equal(await qa('answer').last().locator('[data-untrusted]').count(), 0)
  assert.equal(await qa('answer').last().locator('[data-qa=citation]').count(), 1)
  await qa('answer').last().locator('[data-qa=citation]').click()
  await page.waitForURL(docURL())
  await page.locator('.kb-body').getByText(evidence).waitFor()
  await page.goBack()
  await qa('answer').last().filter({ hasText: '无效引用' }).waitFor()
  assert.equal(await qa('history').isChecked(), false)
  assert.ok(!JSON.stringify(await page.evaluate(() => window.history.state)).includes(question))
  assert.equal((await sessions()).length, 1)
}

async function interrupt() {
  mode = 'wait'
  answer = '正在生成回答。[1]'
  await qa('question').fill(question)
  await qa('send').click()
  await qa('answer').last().filter({ hasText: '正在生成' }).waitFor()
  await qa('stop').click()
  for (let i = 0; !cancelled && i < 50; i++) await new Promise((resolve) => setTimeout(resolve, 50))
  assert.ok(cancelled, '停止请求没有传递到上游模型')
  mode = 'error'
  await qa('question').fill(question)
  const [res] = await Promise.all([waitPost('ai/ask'), qa('send').click()])
  assert.equal(res.status(), 502)
  await qa('notice')
    .filter({ hasText: /不可用|失败/ })
    .waitFor()
  assert.ok(!(await page.locator('.kb-qa').innerText()).includes('不应显示的上游响应'))
  mode = ''
}

async function narrow() {
  await page.setViewportSize({ width: 320, height: 720 })
  await page.waitForFunction(() => document.getElementById('side').getBoundingClientRect().right <= 0)
  await qa('sessions').first().tap()
  await visible('session').first().waitFor()
  await snapshot('narrow-sessions')
  await visible('session').first().tap()
  await qa('answer').last().filter({ hasText: '由小林负责' }).waitFor()
  await snapshot('narrow')
  await visible('sources').last().tap()
  await visible('source').first().waitFor()
  await snapshot('narrow-sources')
  await page.goBack()
  await visible('source').first().waitFor({ state: 'hidden' })
  await page.setViewportSize({ width: 1366, height: 900 })
  page.once('dialog', (d) => d.accept())
  await Promise.all([waitPost('ai/session'), visible('delete').first().click()])
  assert.deepEqual(await sessions(), [])
}

async function remote() {
  const n = calls.length
  await qa('new').click()
  await history(false)
  const cloud = settings.models.find((m) => m.model === 'mock-cloud')
  assert.equal(cloud.local, false)
  await qa('model').selectOption(cloud.id)
  await qa('scope').selectOption('all')
  await qa('mode').selectOption('strict')
  await qa('question').fill(question)
  await qa('send').click()
  await qa('answer').last().filter({ hasText: '当前知识库中没有找到足够的相关资料。' }).waitFor()
  assert.equal(calls.length, n, '无获准资料时禁止访问远程模型')
  await setPolicy(book.id, 'selected', cloud.id)
  await qa('question').fill(question)
  await qa('send').click()
  const box = page.locator('.qa-dialog')
  await qa('send-remote').waitFor()
  assert.ok((await box.innerText()).includes(evidence))
  assert.ok(!(await box.innerText()).includes(protectedText))
  await box.locator('[data-kb=cancel]').click()
  await qa('notice').filter({ hasText: '已取消发送' }).waitFor()
  assert.equal(calls.length, n)
  await qa('send').click()
  await qa('send-remote').waitFor()
  const shown = await box.locator('.qa-snippet > div').allTextContents()
  assert.ok(shown.includes(evidence))
  await snapshot('remote-confirm')
  answer = '预计五月十六日交付。[1]'
  assert.equal(calls.length, n)
  await Promise.all([waitPost('ai/ask'), qa('send-remote').click()])
  await qa('answer').last().filter({ hasText: '预计五月十六日交付' }).waitFor()
  await qa('stop').waitFor({ state: 'hidden' })
  assert.equal(calls.length, n + 1)
  assert.equal(calls.at(-1).model, cloud.model)
  const sent = JSON.parse(calls.at(-1).messages.at(-1).content)
  assert.deepEqual(
    sent.evidence.map((item) => item.text),
    shown,
  )
  assert.equal(sent.question, question)
  assert.deepEqual(await sessions(), [])
}

async function sidePanel() {
  await page.goto(docURL())
  await page.locator('[data-editor=edit]').first().click()
  await page.locator('.kb-source').press('Control+End')
  await page.locator('[data-kb=ask]').first().click()
  await qa('model').locator('option').first().waitFor({ state: 'attached' })
  await qa('scope').selectOption('document')
  await ask(question, '交付日期是五月十六日。[1]', '五月十六日')
  await snapshot('document-panel')
  await visible('save').last().click()
  await qa('save-title').fill('附来源的交付信息')
  await qa('save-links').check()
  const [withLinks] = await Promise.all([waitPost('documents/create'), qa('confirm-save').click()])
  const linked = await withLinks.json()
  assert.ok(linked.body.includes('[[id:' + doc.id + '#交付节点|项目进度]]'))
  assert.ok(linked.body.includes('· r' + doc.revision))
  page.once('dialog', (d) => d.dismiss())
  await visible('insert').last().click()
  assert.equal(await page.locator('.kb-source').inputValue(), doc.body)
  page.once('dialog', (d) => d.accept())
  const [saved] = await Promise.all([waitPost('documents/save'), visible('insert').last().click()])
  const changed = await saved.json()
  assert.ok(changed.body.startsWith(doc.body))
  assert.match(changed.body.slice(doc.body.length), /五月十六日/)
  await page.locator('.kb-source').focus()
  await Promise.all([waitPost('documents/save'), page.keyboard.press('Control+z')])
  assert.equal((await api('document?id=' + doc.id)).body, doc.body)
}

// 两个库均允许本地检索，同名文档的内容互相冲突。选择范围后只应发送、引用和保存所选库的资料。
async function scopedWorkflow() {
  const chosen = await api('books/save', { name: '验收手册' })
  const other = await api('books/save', { name: '候选手册' })
  const title = '发布窗口'
  const text = '银杏项目的上线时间是六月七日。'
  const excluded = '银杏项目的上线时间是十二月九日。'
  const body = '前期准备已完成。\n\n'.repeat(56) + '## 上线安排\n\n' + text
  const source = await api('documents/create', { bookId: chosen.id, title, body })
  await api('documents/create', { bookId: other.id, title, body: excluded })
  await page.goto(origin + '/#knowledge/qa')
  await qa('model').selectOption(settings.models.find((m) => m.model === 'qa-stream').id)
  await history(true)
  await qa('scope').selectOption('books')
  await page.locator('.qa-dialog input[value="' + chosen.id + '"]').check()
  await qa('apply-scope').click()
  const reply = '银杏项目将于六月七日上线。[1]'
  const [plan, sent, request] = await Promise.all([
    waitPost('ai/retrieve'),
    waitPost('ai/ask'),
    ask('银杏项目的上线时间是什么时候？', reply, '六月七日'),
  ])
  for (const response of [plan, sent]) {
    assert.deepEqual(response.request().postDataJSON().scope, { kind: 'books', bookIds: [chosen.id] })
  }
  const { sources } = await plan.json()
  assert.ok(sources.length && sources.every((s) => s.bookId === chosen.id && s.documentId === source.id))
  assert.equal(sources[0].section, '上线安排')
  assert.equal(sources[0].revision, source.revision)
  const prompt = request.messages.at(-1).content
  assert.ok(prompt.includes(text) && !prompt.includes(excluded))
  await visible('citation').first().click()
  await page.waitForURL(origin + '/#knowledge/' + chosen.id + '/' + source.id)
  await page.waitForFunction((expected) => {
    const preview = document.querySelector('.kb-preview')
    const paragraph = Array.from(preview?.querySelectorAll('p') || []).find((p) => p.textContent === expected)
    if (!paragraph || preview.scrollTop <= 0) return false
    const rect = paragraph.getBoundingClientRect()
    const bounds = preview.getBoundingClientRect()
    return rect.top >= bounds.top && rect.bottom <= bounds.bottom
  }, text)
  await page.goBack()
  await qa('answer').filter({ hasText: '六月七日' }).waitFor()
  await visible('save').last().click()
  await qa('save-book').selectOption(chosen.id)
  await qa('save-title').fill('上线结论')
  await qa('save-links').check()
  const [created] = await Promise.all([waitPost('documents/create'), qa('confirm-save').click()])
  assert.equal(created.status(), 200)
  const saved = await api('document?id=' + (await created.json()).id)
  assert.equal(saved.bookId, chosen.id)
  assert.equal(saved.title, '上线结论')
  assert.ok(saved.body.startsWith(reply))
  assert.ok(saved.body.includes('[[id:' + source.id + '#上线安排|发布窗口]] · r' + source.revision))
  assert.equal((await api('document?id=' + source.id)).body, body)
}

async function main() {
  console.log('知识问答隔离测试目录', dir)
  origin = await start('daybook', split ? './cmd/backend' : '.', ['-data', dir])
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
  browser = await chromium.launch(process.platform === 'win32' ? { channel: 'msedge' } : {})
  page = await browser.newPage({
    viewport: { width: 1366, height: 900 },
    hasTouch: true,
  })
  page.setDefaultTimeout(8000)
  page.on('pageerror', (error) => failures.push(error.stack || error.message))
  await page.route(/^https?:\/\//, (route) => {
    if (new URL(route.request().url()).origin === origin) return route.continue()
    failures.push('浏览器尝试直接连接其他服务')
    return route.abort()
  })
  for (const test of [seed, questions, regenerateAndSave, manage, interrupt, narrow, remote, sidePanel, scopedWorkflow]) {
    await test()
    console.log(test.name, '通过')
  }
  assert.deepEqual(failures, [])
  console.log('AI 知识问答隔离测试通过', split ? '分离部署' : '单程序', calls.length, '次本地模拟生成')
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
    model.close()
    model.closeAllConnections()
    await browser?.close()
  })

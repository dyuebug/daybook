// node tools/knowledge-ai-editor-smoke.cjs [--split]。独立临时库、回环模型和桌面 Edge 触摸模拟。
const { chromium } = require('playwright')
const { execFileSync, spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const http = require('node:http')
const path = require('node:path')

const root = path.resolve(__dirname, '..')
const artifacts = path.join(root, 'artifacts')
fs.mkdirSync(artifacts, { recursive: true })
const dir = fs.mkdtempSync(path.join(artifacts, 'knowledge-ai-editor-'))
const split = process.argv.includes('--split')
const children = []
const failures = []
const calls = []
const piece = '请大家把评审意见发我，周五之前，方便我把意见都整理出来。'
const before = '保密前缀😀\n\n'
const after = '\n\n保密后缀 [说明](#保密前缀)\n\n~~~js\nfoo()\n~~~'
const original = before + piece + after
let origin, browser, page, doc, models, answer, mode, cancelled

const model = http.createServer(async (req, res) => {
  try {
    let raw = ''
    req.setEncoding('utf8')
    for await (const chunk of req) raw += chunk
    const body = JSON.parse(raw)
    assert.equal(req.url, '/v1/chat/completions')
    assert.equal(body.messages.length, 1)
    assert.equal(body.stream, body.model === 'writer-stream')
    calls.push(body.messages[0].content)
    if (!body.stream) {
      res.writeHead(200, { 'Content-Type': 'application/json' })
      return res.end(JSON.stringify({ choices: [{ message: { content: answer }, finish_reason: 'stop' }] }))
    }
    res.writeHead(200, { 'Content-Type': 'text/event-stream' })
    const send = (content) => res.write('data: ' + JSON.stringify({ choices: [{ delta: { content } }] }) + '\n\n')
    send(answer.slice(0, 2))
    if (mode === 'wait')
      return res.once('close', () => {
        cancelled = true
      })
    if (mode === 'broken') return res.end()
    send(answer.slice(2))
    res.end('data: {"choices":[{"delta":{},"finish_reason":"stop"}]}\n\ndata: [DONE]\n\n')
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

const editor = (key) => page.locator('[data-editor="' + key + '"]:visible').first()
const writer = () => page.locator('.kb-writer')
const ai = (key) => writer().locator('[data-ai="' + key + '"]')
const source = () => page.locator('.kb-source')
const snapshot = (name) => page.screenshot({ path: path.join(dir, name + '.png') })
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

const stored = () => api('document?id=' + doc.id)
const metadata = () => api('ai/document?id=' + doc.id)

async function seed() {
  let { revision } = await api('ai/settings')
  for (const stream of [true, false]) {
    const result = await api('ai/settings', {
      action: 'save',
      revision,
      model: {
        provider: 'openai',
        name: stream ? '写作助手' : '快速回复',
        model: stream ? 'writer-stream' : 'writer-json',
        baseUrl: 'http://127.0.0.1:' + model.address().port + '/v1',
        stream,
        temperature: 0.3,
        timeoutSeconds: 20,
        contextLimit: 8192,
        maxTokens: 1000,
      },
    })
    revision = result.revision
  }
  // 本机地址搭配 cloud 模型名也触发远程确认，避免测试因确认回归而访问外网。
  const remote = await api('ai/settings', {
    action: 'save',
    revision,
    model: {
      provider: 'openai',
      name: '远程测试',
      model: 'writer-cloud',
      baseUrl: 'http://127.0.0.1:' + model.address().port + '/v1',
      stream: false,
      temperature: 0.3,
      timeoutSeconds: 20,
      contextLimit: 8192,
      maxTokens: 1000,
    },
  })
  revision = remote.revision
  models = (await api('ai/settings', { action: 'enable', enabled: true, revision })).models
  const book = await api('books/save', { name: '写作工作区' })
  doc = await api('documents/create', { bookId: book.id, title: '需求评审', body: original })
  await api('documents/create', { bookId: book.id, title: '无关文档', body: '其他文档私有内容' })
  await page.goto(origin + '/#knowledge/' + book.id + '/' + doc.id)
  await editor('edit').click()
  await page.evaluate(() =>
    Object.defineProperty(navigator, 'clipboard', {
      value: {
        writeText: async (text) => {
          document.body.dataset.copied = text
        },
      },
    }),
  )
  assert.equal(calls.length, 0)
}

async function open(selected = true, action) {
  await source().focus()
  await source().evaluate(
    (el, [start, end]) => el.setSelectionRange(start, end),
    [before.length, before.length + (selected ? piece.length : 0)],
  )
  if (action) await page.locator('.kb-selection-ai').selectOption(action)
  else await editor('ai').click()
  await ai('model').locator('option').first().waitFor({ state: 'attached' })
  assert.equal(await ai('scope').inputValue(), selected ? 'selection' : 'full')
  if (action) assert.equal(await ai('action').inputValue(), action)
}

async function generate(action, text, stream = true) {
  await ai('model').selectOption(models[stream ? 0 : 1].id)
  await ai('action').selectOption(action)
  answer = text
  const count = calls.length
  await ai('generate').click()
  await ai('result').filter({ hasText: text }).waitFor()
  await ai('stop').waitFor({ state: 'hidden' })
  assert.equal(calls.length, count + 1)
  assert.ok(!calls.at(-1).includes('其他文档私有内容'))
  assert.equal(await source().inputValue(), original)
}

async function applyAndUndo(key, expected) {
  const [applied] = await Promise.all([waitPost('documents/save'), ai(key).click()])
  assert.equal(applied.status(), 200)
  assert.equal((await applied.json()).body, expected)
  assert.equal((await stored()).body, expected)
  assert.equal(await source().inputValue(), expected)
  await source().focus()
  const [undone] = await Promise.all([waitPost('documents/save'), page.keyboard.press('Control+z')])
  assert.equal(undone.status(), 200)
  assert.equal((await undone.json()).body, original)
  assert.equal((await stored()).body, original)
  assert.equal(await source().inputValue(), original)
}

async function editing() {
  await open(true, 'rewrite')
  const text = '**已校对** <b data-unsafe>原样展示</b>'
  await generate('polish', text)
  assert.ok(calls.at(-1).includes(piece))
  assert.doesNotMatch(calls.at(-1), /保密前缀|保密后缀|需求评审/)
  assert.equal(await writer().locator('[data-unsafe]').count(), 0)
  await ai('copy').click()
  assert.equal(await page.locator('body').getAttribute('data-copied'), text)
  await ai('diff').click()
  await ai('changes').filter({ hasText: piece }).waitFor()
  assert.equal(await writer().locator('[data-unsafe]').count(), 0)
  await snapshot('escaped-output')
  await applyAndUndo('replace', before + text + after)
  assert.equal((await api('version?id=' + doc.id + '&revision=' + doc.revision)).body, original)
  await open(false)
  await generate('summarize', '简短总结', false)
  assert.match(calls.at(-1), /保密前缀[\s\S]*保密后缀/)
  await applyAndUndo('insert', before + '简短总结' + piece + after)
  await open()
  const revised = '请于周五前将评审意见发给我，以便统一整理。'
  await generate('rewrite', revised)
  await ai('diff').click()
  await ai('changes').filter({ hasText: revised }).waitFor()
  await snapshot('desktop-diff')
  await applyAndUndo('below', before + piece + '\n\n' + revised + after)
  await open(false)
  await generate('summarize', '- **计划**\n- 复核')
  await applyAndUndo('append', original + '\n\n- **计划**\n- 复核')
  await open()
  await generate('rewrite', '兼容回退')
  await page.evaluate(() => Object.defineProperty(document, 'execCommand', { configurable: true, value: undefined }))
  try {
    await applyAndUndo('replace', before + '兼容回退' + after)
  } finally {
    await page.evaluate(() => {
      delete document.execCommand
    })
  }
  await open(false)
  await generate('title', '# 技术方案评审')
  const [saved] = await Promise.all([waitPost('documents/save'), ai('use-title').click()])
  assert.equal((await saved.json()).title, '技术方案评审')
  assert.equal((await stored()).body, original)
  await page.locator('.kb-doc-title').focus()
  await Promise.all([waitPost('documents/save'), page.keyboard.press('Control+z')])
  assert.equal((await stored()).title, doc.title)
  await source().focus()
  await source().press('Control+a')
  await editor('ai').click()
  await generate('shorten', '删去链接和代码的版本')
  let warning
  page.once('dialog', dialog => {
    warning = dialog.message()
    return dialog.dismiss()
  })
  await ai('replace').click()
  await ai('generate').waitFor()
  await page.waitForFunction(() => !document.querySelector('.kb-writer [data-ai=controls]').disabled)
  assert.match(warning, /附件引用/)
  assert.equal(await source().inputValue(), original)
  assert.equal((await stored()).body, original)
  await ai('close').click()
  await writer().waitFor({ state: 'hidden' })
}

async function summary() {
  await open(false)
  await generate('summary', '文档摘要测试')
  assert.equal((await metadata()).summary, null)
  await Promise.all([waitPost('ai/summary'), ai('save-summary').click()])
  const saved = (await metadata()).summary
  assert.equal(saved.content, '文档摘要测试')
  assert.equal(saved.revision, (await stored()).revision)
  assert.ok(saved.generatedAt)
  assert.match(saved.model, /writer-stream|写作助手/)
  assert.equal((await stored()).body, original)
  await ai('close').click()
  const n = calls.length
  await source().focus()
  await source().press('Control+End')
  await Promise.all([waitPost('documents/save'), page.keyboard.insertText('修订')])
  await open(false)
  await ai('summary').filter({ hasText: '过期' }).waitFor()
  assert.equal(calls.length, n)
  await ai('close').click()
  await source().focus()
  await Promise.all([waitPost('documents/save'), page.keyboard.press('Control+z')])
  assert.equal((await stored()).body, original)
}

async function draftAndDisabled() {
  const draft = '## 待整理的标题\n' + original
  await source().fill(draft)
  await source().press('Control+a')
  await page.locator('.kb-selection-ai').selectOption('summarize')
  await ai('model').locator('option').first().waitFor({ state: 'attached' })
  await ai('action').selectOption('outline')
  assert.equal(await source().inputValue(), draft)
  assert.equal(await ai('scope').inputValue(), 'selection')
  answer = '整理后的大纲'
  await ai('generate').click()
  await ai('result').filter({ hasText: answer }).waitFor()
  assert.ok(calls.at(-1).endsWith(draft))
  assert.equal((await stored()).body, draft)
  await ai('close').click()
  await writer().waitFor({ state: 'hidden' })
  await Promise.all([waitPost('documents/save'), source().fill(original)])
  const n = calls.length
  const { revision } = await api('ai/settings')
  const off = await api('ai/settings', { action: 'enable', revision, enabled: false })
  await editor('read').click()
  await editor('ai').click()
  await ai('settings').waitFor()
  assert.equal(await ai('generate').isVisible(), false)
  assert.equal(calls.length, n)
  await ai('close').click()
  await writer().waitFor({ state: 'hidden' })
  await api('ai/settings', { action: 'enable', revision: off.revision, enabled: true })
  await editor('edit').click()
}

async function tags() {
  const old = await api('tags/save', { name: '保留原始标签' })
  await api('tags/set', { id: doc.id, tagId: old.id, enabled: true })
  const existing = await api('tags/save', { name: 'Go' })
  const assigned = async () => (await api('tags?documentId=' + doc.id)).filter((t) => t.assigned)
  await open(false)
  await generate('tags', '["go","评审","GO"]')
  assert.doesNotMatch(calls.at(-1), /保留原始标签/)
  assert.deepEqual(
    (await assigned()).map((t) => t.id),
    [old.id],
  )
  await ai('all-tags').click()
  const fields = ai('candidates').getByRole('textbox')
  assert.equal(await fields.count(), 2)
  assert.equal(await fields.first().inputValue(), 'Go')
  assert.equal(await fields.last().inputValue(), '评审')
  await fields.last().fill('技术评审')
  assert.equal((await assigned()).length, 1)
  await Promise.all([waitPost('ai/tags'), ai('accept-tags').click()])
  const result = await assigned()
  assert.deepEqual(result.map((t) => t.name).sort(), ['Go', '技术评审', '保留原始标签'].sort())
  assert.equal(result.find((t) => t.name === 'Go').id, existing.id)
  await ai('close').click()
}

async function templates() {
  await open()
  await ai('action').selectOption('custom')
  await ai('instruction').fill('保留已有术语并整理为三条')
  assert.equal(await ai('template').locator('optgroup[label="系统预设"] option').count(), 6)
  await ai('template-name').fill('术语整理')
  await Promise.all([waitPost('ai/template'), ai('save-template').click()])
  const list = (await metadata()).templates
  assert.equal(list.length, 1)
  assert.equal(list[0].name, '术语整理')
  await ai('close').click()
  await open()
  await ai('action').selectOption('custom')
  await ai('template').selectOption({ label: '术语整理' })
  assert.equal(await ai('instruction').inputValue(), list[0].content)
  await ai('instruction').fill('按术语表排序')
  await Promise.all([waitPost('ai/template'), ai('save-template').click()])
  assert.deepEqual((await metadata()).templates, [{ ...list[0], content: '按术语表排序' }])
  await generate('custom', '排序完成')
  assert.match(calls.at(-1), /按术语表排序/)
  await ai('discard').click()
  page.once('dialog', (d) => d.accept())
  await Promise.all([waitPost('ai/template'), ai('delete-template').click()])
  assert.deepEqual((await metadata()).templates, [])
  await ai('close').click()
}

async function interruption() {
  await open()
  await ai('action').selectOption('polish')
  await ai('model').selectOption(models[0].id)
  mode = 'wait'
  answer = '半截结果'
  await ai('generate').click()
  await ai('result').filter({ hasText: '半截' }).waitFor()
  assert.ok(!(await ai('replace').isVisible()) || (await ai('replace').isDisabled()))
  await ai('stop').click()
  for (let i = 0; !cancelled && i < 50; i++) await new Promise((resolve) => setTimeout(resolve, 50))
  assert.ok(cancelled, '取消未传至模拟模型')
  await ai('stop').waitFor({ state: 'hidden' })
  mode = 'broken'
  await Promise.all([waitPost('ai/generate'), ai('generate').click()])
  await ai('stop').waitFor({ state: 'hidden' })
  assert.ok(!(await ai('replace').isVisible()) || (await ai('replace').isDisabled()))
  assert.equal(await source().inputValue(), original)
  assert.equal((await stored()).body, original)
  mode = 'wait'
  cancelled = false
  answer = '返回时停止'
  await ai('generate').click()
  await ai('result').filter({ hasText: '返回' }).waitFor()
  await page.goBack()
  await writer().waitFor({ state: 'hidden' })
  for (let i = 0; !cancelled && i < 50; i++) await new Promise(resolve => setTimeout(resolve, 50))
  assert.ok(cancelled, '返回关闭面板未取消模型')
  mode = ''
}

async function narrow() {
  await page.setViewportSize({ width: 320, height: 720 })
  await page.waitForFunction(() => document.getElementById('side').getBoundingClientRect().right <= 0)
  await open()
  await snapshot('narrow-settings')
  await generate('translate', 'Please send me your review comments before Friday so I can consolidate them.')
  const overflow = await writer().evaluate((el) =>
    [document.documentElement, el, el.closest('dialog')]
      .filter(Boolean)
      .filter((item) => item.scrollWidth > item.clientWidth + 1)
      .map((item) => item.className),
  )
  assert.deepEqual(overflow, [])
  await snapshot('narrow')
  await page.evaluate(() => document.body.classList.add('kb-dark'))
  await snapshot('narrow-dark')
  await page.evaluate(() => document.body.classList.remove('kb-dark'))
  await ai('discard').tap()
  assert.equal(await source().inputValue(), original)
  if (await writer().isVisible()) await ai('close').tap()
  await page.setViewportSize({ width: 1366, height: 900 })
}

async function stale() {
  await open()
  await generate('rewrite', '不应覆盖')
  const { id, revision, title } = await stored()
  await api('documents/save', { id, revision, title, body: '另一端的修改' })
  await ai('replace').click()
  await ai('notice')
    .filter({ hasText: /变化|变更|修改|更新|冲突/ })
    .waitFor()
  assert.equal(await source().inputValue(), original)
  assert.equal((await stored()).body, '另一端的修改')
}

async function remoteConsent() {
  const n = calls.length
  await open()
  assert.equal(models[2].local, false)
  await ai('model').selectOption(models[2].id)
  let message
  page.once('dialog', (dialog) => {
    message = dialog.message()
    return dialog.dismiss()
  })
  await ai('generate').click()
  assert.match(message, /选区.*远程.*writer-cloud/)
  await ai('close').click()
  await writer().waitFor({ state: 'hidden' })
  assert.equal(calls.length, n)
}

async function createAndLimit() {
  await open(false)
  await generate('summarize', '总结第一版')
  await generate('summarize', '总结第二版')
  page.once('dialog', (d) => d.accept('自动整理'))
  const [created] = await Promise.all([waitPost('documents/create'), ai('new').click()])
  assert.equal(created.status(), 200, await created.text())
  const data = await created.json()
  assert.notEqual(data.id, doc.id)
  assert.equal(data.body, '总结第二版')
  assert.equal(data.title, '自动整理')
  assert.equal((await stored()).body, original)
  await page.waitForURL('**/#knowledge/' + doc.bookId + '/' + data.id)
  await editor('edit').click()
  const n = calls.length
  await Promise.all([waitPost('documents/save'), source().fill(original.repeat(100))])
  await open(false)
  await ai('budget').filter({ hasText: '不会截断' }).waitFor()
  assert.ok(await ai('generate').isDisabled())
  assert.equal(calls.length, n)
  await ai('close').click()
  await writer().waitFor({ state: 'hidden' })
  await open()
  assert.ok(await ai('generate').isEnabled())
  await ai('close').click()
  await writer().waitFor({ state: 'hidden' })
  await page.goto(origin + '/#knowledge/' + doc.bookId + '/' + doc.id)
  await editor('edit').click()
}

async function main() {
  console.log('文档助手隔离测试目录', dir)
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
  page = await browser.newPage({ viewport: { width: 1366, height: 900 }, hasTouch: true })
  page.setDefaultTimeout(8000)
  page.on('pageerror', (error) => failures.push(error.message))
  await page.route(/^https?:\/\//, (route) => {
    if (new URL(route.request().url()).origin === origin) return route.continue()
    failures.push('浏览器尝试直接连接其他服务')
    return route.abort()
  })
  for (const test of [
    seed,
    editing,
    draftAndDisabled,
    summary,
    tags,
    templates,
    interruption,
    narrow,
    createAndLimit,
    remoteConsent,
    stale,
  ]) {
    await test()
    console.log(test.name, '通过')
  }
  assert.deepEqual(failures, [])
  console.log('AI 文档助手隔离测试通过', split ? '分离部署' : '单程序', calls.length, '次本地模拟生成')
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

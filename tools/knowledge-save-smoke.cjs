// node tools/knowledge-save-smoke.cjs [daybook.exe]。只启动独立数据目录的测试进程。
const { chromium } = require('playwright')
const { spawn, execFileSync } = require('node:child_process')
const { once } = require('node:events')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { recoveryTests } = require('./knowledge-recovery-smoke.cjs')

const root = path.resolve(__dirname, '..')
const artifacts = path.join(root, 'artifacts')
fs.mkdirSync(artifacts, { recursive: true })
const dir = fs.mkdtempSync(path.join(artifacts, 'knowledge-save-'))
const binary = process.argv[2] ? path.resolve(process.argv[2]) : path.join(dir, 'daybook.exe')
const headers = { 'X-Daybook': '1' }
const failures = []
let server, browser, origin

async function start(port = '0') {
  server = spawn(binary, ['-port', port, '-data', dir], { cwd: dir, windowsHide: true })
  let timer
  try {
    return await new Promise((resolve, reject) => {
      timer = setTimeout(() => reject(new Error('测试服务启动超时')), 10000)
      server.once('error', reject)
      server.once('exit', (code) => reject(new Error('测试服务退出 ' + code)))
      let output = ''
      server.stderr.setEncoding('utf8')
      server.stderr.on('data', (part) => {
        output += part
        const match = output.match(/http:\/\/127\.0\.0\.1:\d+(?=[/\s])/)
        if (match) resolve(match[0])
      })
    })
  } finally {
    clearTimeout(timer)
  }
}

async function stop() {
  if (!server?.pid || server.exitCode !== null || server.signalCode !== null) return
  const exit = once(server, 'exit')
  server.kill()
  await exit
}

const endpoint = (name) => origin + '/api/knowledge/' + name
const saveUrl = () => endpoint('documents/save')
const action = (page, name) => page.locator('[data-editor="' + name + '"]:visible').first()
const state = (page, text) => page.locator('.kb-save-state').filter({ hasText: text }).waitFor()
const source = (page) => page.locator('.kb-source')
const stored = (page, id) => api(page, 'document?id=' + id)
async function api(page, name, data) {
  const result = data
    ? await page.request.post(endpoint(name), { headers, data })
    : await page.request.get(endpoint(name), { headers })
  assert.equal(result.status(), 200, name)
  return result.json()
}

async function edit(page, doc) {
  page.setDefaultTimeout(8000)
  page.on('pageerror', (e) => failures.push(e.message))
  await page.goto(origin + '/#knowledge/' + doc.bookId + '/' + doc.id)
  await action(page, 'edit').click()
  await source(page).waitFor()
}

async function saved(page, doc, text) {
  await state(page, /已保存.*\d{1,2}:\d{2}/)
  assert.equal((await stored(page, doc.id)).body, text)
}

// 用新的只读事务检查实际落盘内容，避免把页面上的提示当成写入结果。
async function checkDraft(page, doc, ...bodies) {
  await page.waitForFunction(
    ({ id, bodies }) =>
      new Promise((resolve, reject) => {
        const open = indexedDB.open('daybook-knowledge')
        open.onerror = () => reject(open.error)
        open.onsuccess = () => {
          const db = open.result
          const rows = db.transaction('drafts').objectStore('drafts').getAll()
          db.close()
          rows.onerror = () => reject(rows.error)
          rows.onsuccess = () => {
            const values = rows.result.filter((row) => row.docId === id).map((row) => row.body)
            resolve(values.length === bodies.length && bodies.every((body) => values.includes(body)))
          }
        }
      }),
    { id: doc.id, bodies },
    { polling: 80 },
  )
}

async function debounce(page, doc) {
  const requests = []
  const record = (req) => {
    if (req.url() === saveUrl()) requests.push(req.postDataJSON())
  }
  page.on('request', record)
  const field = source(page)
  await field.fill('第一次输入')
  await state(page, '未保存')
  await page.waitForTimeout(650)
  await field.fill('第二次')
  await field.fill('最后一次')
  await page.waitForTimeout(1100)
  assert.equal(requests.length, 0, '每次输入都应重置计时器')
  await saved(page, doc, '最后一次')
  await field.fill('撤回这次修改')
  await field.fill('最后一次')
  await page.keyboard.press('Control+s')
  await page.waitForTimeout(1800)
  await checkDraft(page, doc)
  assert.deepEqual(
    requests.map((r) => r.body),
    ['最后一次'],
  )
  await field.fill('正在输入')
  await field.evaluate((el) => {
    el.dispatchEvent(new CompositionEvent('compositionstart', { bubbles: true }))
    el.value = '正在输入pin'
    el.dispatchEvent(new InputEvent('input', { bubbles: true, isComposing: true }))
  })
  await page.waitForTimeout(1800)
  assert.equal(requests.length, 1, '不应保存未完成的拼音')
  await field.evaluate((el) => {
    el.value = '正在输入拼音'
    el.dispatchEvent(new CompositionEvent('compositionend', { bubbles: true }))
  })
  await saved(page, doc, '正在输入拼音')
  assert.equal(requests.length, 2)
  page.off('request', record)
  await checkDraft(page, doc)
  console.log('连续输入防抖、撤回无变化、中文组词通过')
}

// 真实后端已提交，浏览器暂时收不到回包。两次分别控制，检查第一次返回不能清掉第二次草稿。
async function delayed(page, doc, other) {
  const releases = []
  const responses = []
  const requests = []
  const gates = [0, 1].map((i) => new Promise((resolve) => (releases[i] = resolve)))
  const record = (req) => {
    if (req.url() === saveUrl()) requests.push(req.postDataJSON())
  }
  page.on('request', record)
  await page.route(
    saveUrl(),
    async (route) => {
      const response = await route.fetch()
      const index = responses.push(response.status()) - 1
      await gates[index]
      await route.fulfill({ response })
    },
    { times: 2 },
  )
  try {
    const first = '第一次保存'
    const next = '保存期间新增的正文'
    const url = page.url()
    await source(page).fill(first)
    await page.keyboard.press('Control+s')
    await state(page, '保存中')
    await source(page).fill(next)
    await page.keyboard.press('Control+s')
    await page.keyboard.press('Control+s')
    await page.locator('[data-kb=select][data-id="' + other.id + '"]').click()
    await page.waitForURL(url)
    await checkDraft(page, doc, next)
    assert.equal(await source(page).inputValue(), next)
    assert.equal(requests.length, 1)
    const second = page.waitForRequest(saveUrl())
    releases[0]()
    await second
    await state(page, '保存中')
    await checkDraft(page, doc, next)
    assert.equal(requests[1].revision, requests[0].revision + 1)
    releases[1]()
    await saved(page, doc, next)
    await checkDraft(page, doc)
    assert.deepEqual(responses, [200, 200])
    assert.deepEqual(
      requests.map((r) => r.body),
      [first, next],
    )
    assert.equal((await stored(page, other.id)).body, other.body)
  } finally {
    releases.forEach((release) => release())
    page.off('request', record)
  }
  console.log('保存中切换文档保护、串行保存、草稿清理通过')
}

async function unavailable(page, doc) {
  const baseline = await stored(page, doc.id)
  await page.context().setOffline(true)
  await source(page).fill('离线编辑')
  await state(page, '保存失败')
  await action(page, 'retry').waitFor()
  await source(page).fill('离线继续编辑')
  await checkDraft(page, doc, '离线继续编辑')
  await page.context().setOffline(false)
  await page.keyboard.press('Control+s')
  await saved(page, doc, '离线继续编辑')
  await checkDraft(page, doc)

  await stop()
  await source(page).fill('服务重启期间')
  await page.keyboard.press('Control+s')
  await state(page, '保存失败')
  await checkDraft(page, doc, '服务重启期间')
  assert.equal(await start(new URL(origin).port), origin)
  const current = await stored(page, doc.id)
  assert.ok(current.instanceId && current.userId)
  assert.equal(current.instanceId, baseline.instanceId)
  assert.equal(current.userId, baseline.userId)
  assert.equal(current.body, '离线继续编辑')
  await action(page, 'retry').click()
  await saved(page, doc, '服务重启期间')
  await checkDraft(page, doc)
  console.log('断网继续编辑、服务器同端口重启、重试通过')
}

async function lostResponse(page, doc) {
  const text = '服务端已提交但回包丢失'
  let writes = 0
  const count = (request) => {
    if (request.url() === saveUrl()) writes++
  }
  page.on('request', count)
  await page.route(
    saveUrl(),
    async (route) => {
      const response = await route.fetch()
      assert.equal(response.status(), 200)
      await route.abort()
    },
    { times: 1 },
  )
  await source(page).fill(text)
  await page.keyboard.press('Control+s')
  await state(page, '保存失败')
  await checkDraft(page, doc, text)
  const committed = await stored(page, doc.id)
  assert.equal(committed.body, text)
  await action(page, 'retry').click()
  await saved(page, doc, text)
  await checkDraft(page, doc)
  assert.equal((await stored(page, doc.id)).revision, committed.revision)
  assert.equal(writes, 1)
  page.off('request', count)
  console.log('提交后回包丢失、重试回读且不重复写入通过')
}

async function reconnectConflict(page, doc) {
  await edit(page, doc)
  const local = '联网开始编辑，断网后继续输入'
  const remote = '断网期间另一端提交'
  const initial = await stored(page, doc.id)
  const peer = await browser.newPage()
  try {
    await source(page).fill('联网开始编辑')
    await page.context().setOffline(true)
    await source(page).fill(local)
    await state(page, '保存失败')
    await checkDraft(page, doc, local)
    await api(peer, 'documents/save', { id: doc.id, title: doc.title, revision: initial.revision, body: remote })
    // 重连先回读版本。发生冲突时不应发送覆盖请求。
    const writes = []
    const record = (request) => {
      if (request.url() === saveUrl()) writes.push(request.method())
    }
    page.on('request', record)
    await page.context().setOffline(false)
    await page.locator('.kb-warning').filter({ hasText: '版本冲突' }).waitFor()
    await page.locator('.kb-connection').waitFor({ state: 'hidden' })
    page.off('request', record)
    assert.deepEqual(writes, [])
    await checkDraft(page, doc, local)
    const [copy] = await Promise.all([page.waitForResponse(endpoint('documents/create')), action(page, 'copy').click()])
    assert.equal(copy.status(), 200)
    const created = await copy.json()
    await page.waitForURL('**/#knowledge/' + created.bookId + '/' + created.id)
    assert.notEqual(created.id, doc.id)
    assert.equal((await stored(page, created.id)).body, local)
    assert.equal((await stored(page, doc.id)).body, remote)
    await checkDraft(page, doc)
    console.log('断网续写、重连版本冲突、另存副本及原文回读通过')
  } finally {
    await page.context().setOffline(false)
    await peer.close()
  }
}

async function tabs(page, doc) {
  const peer = await page.context().newPage()
  await edit(peer, doc)
  const original = '保留在原文档的修改'
  const local = '另一个标签页的本地正文'
  await source(page).fill(original)
  await source(peer).fill(local)
  await checkDraft(peer, doc, original, local)
  await page.keyboard.press('Control+s')
  await saved(page, doc, original)
  await checkDraft(peer, doc, local)
  const [response] = await Promise.all([peer.waitForResponse(saveUrl()), peer.keyboard.press('Control+s')])
  assert.equal(response.status(), 409)
  assert.equal((await response.json()).code, 'REVISION_CONFLICT')
  await peer.locator('.kb-warning').filter({ hasText: '版本冲突' }).waitFor()
  await action(peer, 'latest').waitFor()
  await peer.waitForTimeout(1800)
  assert.equal(await source(peer).inputValue(), local)
  await checkDraft(peer, doc, local)
  await peer.screenshot({ path: path.join(dir, 'tabs-conflict.png') })
  const [copy] = await Promise.all([peer.waitForResponse(endpoint('documents/create')), action(peer, 'copy').click()])
  assert.equal(copy.status(), 200)
  const created = await copy.json()
  assert.notEqual(created.id, doc.id)
  await peer.waitForURL('**/#knowledge/' + created.bookId + '/' + created.id)
  assert.equal((await stored(peer, created.id)).body, local)
  assert.equal((await stored(peer, doc.id)).body, original)
  await checkDraft(peer, doc)
  await peer.close()
  console.log('双标签页草稿隔离、版本冲突、保存副本通过')
}

async function mobile(doc) {
  // 桌面 Edge 的触摸和后台事件模拟，不代表 Android 真机验证。
  const page = await browser.newPage({ viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true })
  await edit(page, doc)
  await page.context().setOffline(true)
  await source(page).fill('切入后台时的输入')
  await page.evaluate(() => {
    Object.defineProperty(document, 'hidden', { configurable: true, value: true })
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'hidden' })
    document.dispatchEvent(new Event('visibilitychange'))
    window.dispatchEvent(new PageTransitionEvent('pagehide', { persisted: true }))
  })
  await checkDraft(page, doc, '切入后台时的输入')
  await page.evaluate(() => {
    delete document.hidden
    delete document.visibilityState
    window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }))
    document.dispatchEvent(new Event('visibilitychange'))
  })
  assert.equal(await source(page).inputValue(), '切入后台时的输入')
  await page.context().setOffline(false)
  await page.keyboard.press('Control+s')
  await saved(page, doc, '切入后台时的输入')
  await checkDraft(page, doc)
  await page.close()
  console.log('360px 触摸浏览器离线切后台事件模拟通过')
}

async function missingStore(doc) {
  const page = await browser.newPage()
  await page.addInitScript(() => {
    Object.defineProperty(window, 'indexedDB', {
      get() {
        throw new DOMException('浏览器存储受限', 'SecurityError')
      },
    })
  })
  await edit(page, doc)
  await source(page).fill('本地不可用时仍可写入服务端')
  await page
    .locator('.kb-storage-error')
    .filter({ hasText: /草稿|本地/ })
    .waitFor()
  await page.screenshot({ path: path.join(dir, 'storage-error.png') })
  await page.keyboard.press('Control+s')
  await saved(page, doc, '本地不可用时仍可写入服务端')
  await page.close()
  console.log('禁用 IndexedDB 后告警及服务端保存通过')
}

async function main() {
  console.log('知识库保存测试目录', dir)
  if (!process.argv[2]) execFileSync('go', ['build', '-o', binary, '.'], { cwd: root, windowsHide: true })
  origin = await start()
  browser = await chromium.launch(process.platform === 'win32' ? { channel: 'msedge' } : {})
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 } })
  const page = await context.newPage()
  const book = await api(page, 'books/save', { name: '自动保存验收' })
  const create = (title) => api(page, 'documents/create', { bookId: book.id, title, body: '初始正文' })
  const doc = await create('编辑目标')
  const other = await create('切换目标')
  await edit(page, doc)
  await debounce(page, doc)
  await delayed(page, doc, other)
  await unavailable(page, doc)
  await lostResponse(page, doc)
  await tabs(page, doc)
  await reconnectConflict(page, await create('断网冲突'))
  const history = await create('历史与草稿')
  await edit(page, history)
  await recoveryTests(page, history, { api, checkDraft, dir })
  await context.close()
  await mobile(other)
  await missingStore(other)
  assert.deepEqual(failures, [])
}

process.once('exit', () => {
  if (server && !server.killed) server.kill()
})
main()
  .catch(async (error) => {
    console.error(error, failures)
    process.exitCode = 1
    for (const [i, page] of (browser?.contexts().flatMap((context) => context.pages()) || []).entries()) {
      await page.screenshot({ path: path.join(dir, 'failed-' + i + '.png') }).catch(() => {})
    }
  })
  .finally(async () => {
    await stop()
    await browser?.close()
  })

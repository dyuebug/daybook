// 在仓库里运行 node tools/knowledge-smoke.cjs，使用本次构建和隔离的 SQLite 数据。
const { chromium } = require('playwright')
const { spawn, execFileSync } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { editorSmoke } = require('./knowledge-editor-smoke.cjs')
const { viewerSmoke } = require('./knowledge-viewer-smoke.cjs')
const { uploadSmoke } = require('./knowledge-upload-smoke.cjs')
const { discoverySmoke } = require('./knowledge-discovery-smoke.cjs')
const { journalSmoke } = require('./knowledge-journal-smoke.cjs')
const { backupSmoke } = require('./knowledge-backup-smoke.cjs')
const { importSmoke } = require('./knowledge-import-smoke.cjs')
const { portableSmoke } = require('./knowledge-portable-smoke.cjs')
const { recycleSmoke } = require('./knowledge-recycle-smoke.cjs')

const root = path.resolve(__dirname, '..')
const artifacts = path.join(root, 'artifacts')
fs.mkdirSync(artifacts, { recursive: true })
const dir = fs.mkdtempSync(path.join(artifacts, 'knowledge-'))
const binary = path.join(dir, process.platform === 'win32' ? 'daybook.exe' : 'daybook')
const failures = []
const servers = []
let browser

function stopServers() {
  while (servers.length) servers.pop().kill()
}

async function start(file, args) {
  const server = spawn(path.resolve(file), ['-port', '0', ...args], { cwd: dir, windowsHide: true })
  servers.push(server)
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

const button = (page, action) => page.locator('[data-kb="' + action + '"]:visible').first()
const node = (page, title) => page.locator('.kb-node').filter({ hasText: title })
const waitWrite = (page, action) =>
  page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/api/knowledge/' + action))

async function submit(page, action, field, value, endpoint) {
  const scope = (await page.locator('.kb-menu').isVisible()) ? page.locator('.kb-menu') : page
  await button(scope, action).click()
  const input = page.locator('form input[name="' + field + '"]:visible')
  await input.fill(value)
  const [response] = await Promise.all([
    waitWrite(page, endpoint),
    page.locator('form button[type=submit]:visible').click(),
  ])
  assert.equal(response.status(), 200, action)
  await input.waitFor({ state: 'hidden' })
  return response.json()
}

async function snapshot(page, name) {
  await page.waitForFunction(() => document.querySelector('[data-kb=theme] svg')?.getBBox().width > 0)
  await page.screenshot({ path: path.join(dir, name + '.png') })
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), name + ' 页面横向溢出')
}

async function manageBooks(page) {
  const book = await submit(page, 'new-book', 'name', '笔记', 'books/save')
  await page.locator('.kb-intro').waitFor()
  await button(page, 'shelf').click()
  await submit(page, 'edit-book', 'name', '学习手册', 'books/save')
  await page.locator('.kb-shelf-entry').filter({ hasText: '学习手册' }).waitFor()
  await button(page, 'delete-book').click()
  await button(page, 'cancel').click()
  await button(page, 'delete-book').click()
  await page.locator('dialog .kb-danger').click()
  await page.locator('.kb-shelf-blank').waitFor()
  await button(page, 'deleted').click()
  await button(page, 'restore-book').click()
  await page.locator('.kb-shelf-blank').waitFor()
  await button(page, 'shelf').click()
  await button(page, 'open-book').waitFor()
  const archive = await submit(page, 'new-book', 'name', '资料归档', 'books/save')
  const folder = await submit(page, 'new-folder', 'title', '项目归档', 'folders/create')
  await node(page, '项目归档').click({ button: 'right' })
  const sub = await submit(page, 'new-folder', 'title', '环境配置', 'folders/create')
  await node(page, '环境配置').waitFor()
  await node(page, '项目归档').dragTo(node(page, '环境配置'))
  await page.locator('#toast.visible').filter({ hasText: '不能将目录移入' }).waitFor()
  await page.locator('.kb[aria-busy=false]').waitFor()
  assert.equal(await node(page, '环境配置').getAttribute('aria-level'), '2')
  await button(page, 'shelf').click()
  const restored = page.locator('.kb-shelf-entry').filter({ hasText: '学习手册' })
  await restored.waitFor()
  await page.locator('#toast.visible').waitFor({ state: 'hidden' })
  await snapshot(page, 'desktop-shelf')
  await restored.click()
  return { book, archive, folder, sub }
}

async function conflict(page, origin, doc) {
  const endpoint = origin + '/api/knowledge/'
  const headers = { 'X-Daybook': '1' }
  const current = await (await page.request.get(endpoint + 'document?id=' + doc.id, { headers })).json()
  const body =
    '开始前，先核对本机环境和项目依赖。\n\n1. 检查 Go 版本。\n2. 启动本地服务，确认页面可以打开。\n3. 运行测试并记录结果。\n\n说明中保留原始标记，例如 <main>。'
  const saved = await page.request.post(endpoint + 'documents/save', {
    headers,
    data: { id: doc.id, revision: current.revision, title: current.title, body },
  })
  assert.equal(saved.status(), 200)
  await node(page, '开发环境').click({ button: 'right' })
  await button(page, 'rename').click()
  await page.locator('dialog [name=title]').fill('冲突标题')
  const [conflicted] = await Promise.all([
    waitWrite(page, 'nodes/rename'),
    page.locator('dialog button[type=submit]').click(),
  ])
  assert.equal(conflicted.status(), 409)
  assert.equal((await conflicted.json()).code, 'REVISION_CONFLICT')
  assert.deepEqual(failures.splice(0), ['409 ' + endpoint + 'nodes/rename'])
  await page.locator('.kb-body ol').waitFor()
  assert.deepEqual(await page.locator('.kb-body ol li').allTextContents(), [
    '检查 Go 版本。',
    '启动本地服务，确认页面可以打开。',
    '运行测试并记录结果。',
  ])
  assert.match(await page.locator('.kb-body').textContent(), /说明中保留原始标记，例如 <main>。/)
  assert.equal(await page.locator('.kb-body main').count(), 0)
  assert.equal(await page.locator('.kb-title h2').textContent(), '开发环境')
}

async function desktop(page, origin) {
  await page.goto(origin)
  await page.locator('#side [data-act="go:knowledge"]').click()
  await button(page, 'new-book').waitFor()
  await snapshot(page, 'desktop-empty')
  const { book, archive, folder: target, sub } = await manageBooks(page)
  const folder = await submit(page, 'new-folder', 'title', '语言笔记', 'folders/create')
  const doc = await submit(page, 'new-doc', 'title', '安装指南', 'documents/create')
  await node(page, '安装指南').click({ button: 'right' })
  const renamed = await submit(page, 'rename', 'title', '开发环境', 'nodes/rename')
  assert.equal(renamed.id, doc.id)
  const item = node(page, '开发环境')
  const parent = node(page, '语言笔记')
  await item.waitFor()
  const [sorted] = await Promise.all([
    page.waitForResponse((r) => /\/api\/knowledge\/nodes\/(move|reorder)$/.test(r.url())),
    item.dragTo(parent, { targetPosition: { x: 55, y: 3 } }),
  ])
  assert.equal(sorted.status(), 200)
  const tree = await page.request.get(origin + '/api/knowledge/tree?bookId=' + book.id, {
    headers: { 'X-Daybook': '1' },
  })
  assert.deepEqual(
    (await tree.json()).nodes.map((item) => item.id),
    [doc.id, folder.id],
  )
  await page.locator('.kb-node').first().filter({ hasText: '开发环境' }).waitFor()
  const [moved] = await Promise.all([waitWrite(page, 'nodes/move'), item.dragTo(parent)])
  assert.equal((await moved.json()).parentId, folder.id)
  await item.waitFor()
  await submit(page, 'new-doc', 'title', '首页索引', 'documents/create')
  await node(page, '首页索引').waitFor()
  const toggle = parent.locator('[data-kb=select]')
  if (!(await item.isVisible())) await toggle.click()
  await item.waitFor()
  await page.reload()
  await item.waitFor()
  await toggle.click()
  await item.waitFor({ state: 'hidden' })
  await page.reload()
  await parent.waitFor()
  assert.equal(await item.isVisible(), false)
  await toggle.click()
  await item.locator('[data-kb=select]').click()
  await page.locator('.kb-reader').filter({ hasText: '开发环境' }).waitFor()
  await button(page, 'left').click()
  await button(page, 'right').click()
  assert.equal(await page.locator('.kb-nav').isVisible(), false)
  assert.equal(await page.locator('.kb-outline').isVisible(), false)
  await button(page, 'right').click()
  await button(page, 'locate').click()
  await item.waitFor()
  await conflict(page, origin, doc)
  await page.context().setOffline(true)
  await button(page, 'refresh').click()
  await page.locator('.kb-cached .kb-body ol').waitFor()
  await page.locator('.kb-cached [data-editor=ai]').click()
  await page.locator('#toast.visible').filter({ hasText: '请联网' }).waitFor()
  assert.equal(await page.locator('.kb-writer').count(), 0)
  await page.context().setOffline(false)
  // 已读文档断网时使用缓存。显式服务错误仍应显示重试入口。
  const endpoint = origin + '/api/knowledge/document?id=' + doc.id
  await page.route(endpoint, route => route.fulfill({ status: 503, json: { error: '服务暂不可用' } }), { times: 1 })
  await button(page, 'refresh').click()
  await page.locator('.kb-status[role=alert]').waitFor()
  assert.deepEqual(failures.splice(0), ['503 ' + endpoint])
  await page.locator('.kb-status [data-kb=refresh]').click()
  await page.locator('.kb-body').waitFor()
  await page.locator('#toast.visible').waitFor({ state: 'hidden' })
  await snapshot(page, 'desktop-light')
  const color = () => page.locator('.kb').evaluate((el) => getComputedStyle(el).getPropertyValue('--kb-bg'))
  const light = await color()
  await button(page, 'theme').click()
  assert.notEqual(await color(), light)
  const ink = (selector) =>
    page
      .locator(selector)
      .first()
      .evaluate((el) => getComputedStyle(el).color)
  assert.equal(await ink('#side button:not(.selected)'), await ink('.kb-reader'))
  assert.equal(await ink('.kb-node[aria-current] button'), await ink('.kb-node[aria-current]'))
  await snapshot(page, 'desktop-dark')
  const url = page.url()
  await page.locator('#side [data-act="go:home"]').click()
  await page.locator('#quick').waitFor()
  assert.equal(await page.locator('body.kb-page,body.kb-dark,.kb').count(), 0)
  return { url, archive, target, doc, sub, book }
}

async function mobile(page, { url, archive, target, doc, sub, book }) {
  await page.goto(url)
  await page.locator('.kb-reader').filter({ hasText: '开发环境' }).waitFor()
  await page.locator('.kb-body').waitFor()
  await snapshot(page, 'mobile-reader')
  await button(page, 'drawer').tap()
  const item = node(page, '开发环境')
  await item.waitFor()
  await snapshot(page, 'mobile-drawer')
  const { x, y, width, height } = await item.boundingBox()
  const session = await page.context().newCDPSession(page)
  const touch = (type, touchPoints) => session.send('Input.dispatchTouchEvent', { type, touchPoints })
  await touch('touchStart', [{ x: x + width / 2, y: y + height / 2 }])
  await button(page, 'move').waitFor()
  await touch('touchEnd', [])
  await session.detach()
  await snapshot(page, 'mobile-longpress')
  await page.goBack()
  await button(page, 'move').waitFor({ state: 'hidden' })
  await item.waitFor()
  await page.goBack()
  await page.locator('.kb-tree').waitFor({ state: 'hidden' })
  await page.locator('.kb-reader').filter({ hasText: '开发环境' }).waitFor()
  await button(page, 'drawer').tap()
  await item.locator('[data-kb=more]').tap()
  await button(page, 'move').tap()
  await page.locator('dialog [name=bookId]').selectOption(archive.id)
  await page.locator('dialog [data-folder="' + target.id + '"]').tap()
  await page.locator('dialog [data-folder="' + sub.id + '"]').tap()
  const confirm = page.locator('dialog button[type=submit]:enabled')
  await confirm.waitFor()
  await snapshot(page, 'mobile-move')
  const [response] = await Promise.all([waitWrite(page, 'nodes/move'), confirm.tap()])
  assert.equal(response.status(), 200)
  assert.equal((await response.json()).parentId, sub.id)
  await page.waitForURL('**/#knowledge/' + archive.id + '/' + doc.id)
  await page.locator('.kb-crumbs').filter({ hasText: '项目归档' }).waitFor()
  await page.locator('.kb-body').waitFor()
  await button(page, 'drawer').tap()
  await item.waitFor()
  assert.equal(await item.getAttribute('aria-current'), 'page')
  await page.goBack()
  await page.locator('.kb-tree').waitFor({ state: 'hidden' })
  await page.goBack()
  await page.waitForURL('**/#knowledge/' + book.id)
  await page.locator('.kb-intro').waitFor()
  await page.goto(url)
  await page.waitForURL('**/#knowledge/' + archive.id + '/' + doc.id)
  await page.locator('.kb-body').waitFor()
  await button(page, 'theme').tap()
  await page.locator('#toast.visible').waitFor({ state: 'hidden' })
  await snapshot(page, 'mobile-dark')
  for (const width of [390, 430, 768, 1024]) {
    await page.setViewportSize({ width, height: 860 })
    await snapshot(page, 'reader-' + width)
    assert.equal(await page.locator('.kb-nav').isVisible(), false)
    assert.equal(await page.locator('.kb-outline').isVisible(), false)
    await button(page, 'drawer').waitFor()
    const reader = page.locator('.kb-reader')
    assert.ok(await reader.evaluate((el) => el.scrollWidth <= el.clientWidth))
  }
  await page.setViewportSize({ width: 360, height: 740 })
  await button(page, 'shelf').tap()
  await button(page, 'open-book').waitFor()
  await snapshot(page, 'mobile-shelf')
}

async function managerSmoke(page, mobile, line) {
  const [zip] = await Promise.all([page.waitForEvent('download'), page.locator('[data-editor=export]').click()])
  assert.equal(zip.suggestedFilename(), '附件浏览.zip')
  await button(page, 'shelf').click()
  await button(page, 'attachments').click()
  const panel = page.locator('.kb-manager')
  const rows = panel.locator('li')
  await rows.first().waitFor()
  assert.equal(await panel.locator('.kb-totals strong').count(), 5)
  await panel.locator('[type=search]').fill('说明')
  await panel.getByText('搜索', { exact: true }).click()
  await rows.filter({ hasText: '说明 [一].txt' }).first().waitFor()
  await panel.locator('[name=sort]').selectOption('largest')
  await panel.locator('[name=type]').selectOption('txt')
  await rows.first().waitFor()
  assert.ok((await rows.allTextContents()).every((s) => s.includes('说明 [一].txt')))
  assert.equal(await panel.locator('[data-manage=batch]').isDisabled(), true)
  const label = mobile ? 'mobile' : 'desktop'
  await snapshot(page, 'manager-' + label)
  await rows.first().locator('[data-manage=refs]').click()
  const dialog = page.locator('.kb-file-dialog')
  await dialog.getByText('当前正文 · 第 ' + line + ' 行').waitFor()
  await snapshot(page, 'references-' + label)
  await dialog.locator('[data-kb=cancel]').click()
  await panel.locator('[name=type]').selectOption('eligible')
  await panel.getByText('暂无符合条件的附件').waitFor()
  // 仅调整本脚本刚创建的隔离库，不修改真实服务的保护期。
  const { DatabaseSync } = require('node:sqlite')
  const db = new DatabaseSync(path.join(dir, 'daybook.db'))
  const ids = []
  try {
    for (let i = 1; i <= 2; i++) {
      const response = await page.request.post(new URL('/api/knowledge/attachments/upload', page.url()).href, {
        headers: { 'X-Daybook': '1' },
        multipart: { file: { name: '清理' + i + '.txt', mimeType: 'text/plain', buffer: Buffer.from('test') } },
      })
      assert.equal(response.status(), 200)
      const { id } = await response.json()
      ids.push(id)
      db.prepare('UPDATE kb_attachments SET updated_at=1 WHERE id=?').run(id)
    }
  } finally {
    db.close()
  }
  await panel.locator('[type=search]').fill('清理')
  await panel.getByText('搜索', { exact: true }).click()
  await rows.nth(1).waitFor()
  await rows.first().locator('[data-manage=delete]').click()
  await dialog.locator('[data-kb=cancel]').click()
  await dialog.waitFor({ state: 'hidden' })
  await panel.locator('[data-all]').check()
  await panel.locator('[data-manage=batch]').click()
  assert.equal(await dialog.locator('li').count(), 2)
  await snapshot(page, 'cleanup-' + label)
  const [removed] = await Promise.all([waitWrite(page, 'attachments/delete'), dialog.locator('[data-confirm]').click()])
  assert.deepEqual(await removed.json(), { deleted: 2 })
  await panel.getByText('暂无符合条件的附件').waitFor()
  for (const id of ids) assert.ok(!fs.existsSync(path.join(dir, 'assets', id + '.txt')))
}

async function main() {
  console.log('知识库测试目录', dir)
  const [service, ui] = process.argv.slice(2).filter((arg) => arg !== '--acceptance')
  if (!service) execFileSync('go', ['build', '-o', binary, '.'], { cwd: root, windowsHide: true })
  let origin = await start(service || binary, ['-data', dir])
  if (ui) {
    origin = await start(ui, ['-api-port', new URL(origin).port, '-dir', path.join(root, 'frontend')])
  }
  browser = await chromium.launch(process.platform === 'win32' ? { channel: 'msedge' } : {})
  if (process.argv.includes('--acceptance')) {
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
    page.setDefaultTimeout(10000)
    page.on('pageerror', (e) => failures.push(e.message))
    await require('./knowledge-acceptance.cjs')(page, { origin, submit, node })
    assert.deepEqual(failures, [])
    return
  }
  const contexts = [
    { viewport: { width: 1440, height: 900 }, colorScheme: 'light' },
    { viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true },
  ]
  let url
  for (const options of contexts) {
    async function checkedPage() {
      const page = await browser.newPage(options)
      page.setDefaultTimeout(8000)
      page.on('pageerror', (e) => failures.push(e.message))
      page.on('response', (r) => {
        if (r.status() >= 400) failures.push(r.status() + ' ' + r.url())
      })
      return page
    }
    let page = await checkedPage()
    try {
      if (options.isMobile) await mobile(page, url)
      else url = await desktop(page, origin)
      await uploadSmoke(page, { origin, bookId: url.book.id, mobile: options.isMobile })
      await editorSmoke(page, { origin, bookId: url.book.id, mobile: options.isMobile, snapshot, failures, waitWrite })
      const line = await viewerSmoke(page, origin, snapshot)
      await managerSmoke(page, options.isMobile, line)
      await discoverySmoke(page, { origin, bookId: url.book.id, mobile: options.isMobile, snapshot, waitWrite })
      await journalSmoke(page, { origin, bookId: url.book.id, mobile: options.isMobile, snapshot, waitWrite })
      const migration = { origin, bookId: url.book.id, mobile: options.isMobile, snapshot, waitWrite }
      await portableSmoke(page, migration)
      await importSmoke(page, migration)
      await recycleSmoke(page, migration)
      const backupDir = fs.mkdtempSync(path.join(dir, 'restore-'))
      let isolated = await start(service || binary, ['-data', backupDir])
      if (ui)
        isolated = await start(ui, [
          '-api-port',
          new URL(isolated).port,
          '-dir',
          path.join(root, 'frontend'),
        ])
      await page.close()
      page = await checkedPage()
      await backupSmoke(page, { origin: isolated, mobile: options.isMobile, snapshot, waitWrite })
      assert.deepEqual(failures, [])
      await page.close()
    } catch (error) {
      await page.screenshot({ path: path.join(dir, 'failed.png') }).catch(() => {})
      console.error(failures)
      throw error
    }
  }
  console.log(
    '知识库目录、编辑器、附件、搜索、笔记、双链、导入导出、回收站及备份恢复的桌面与 360px 触摸浏览器模拟测试通过',
  )
}
process.once('exit', stopServers)
main()
  .catch((e) => {
    console.error(e)
    process.exitCode = 1
  })
  .finally(async () => {
    stopServers()
    await browser?.close()
  })

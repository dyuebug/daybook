// node tools/knowledge-graph-smoke.cjs [--split]，真实 Go 服务和临时数据库。
const { chromium } = require('playwright')
const { execFileSync, spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')

const root = path.resolve(__dirname, '..')
const artifacts = path.join(root, 'artifacts')
fs.mkdirSync(artifacts, { recursive: true })
const dir = fs.mkdtempSync(path.join(artifacts, 'knowledge-graph-'))
const split = process.argv.includes('--split')
const children = []
const failures = []

let origin, browser, page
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

async function api(path, data) {
  const response = await page.request.fetch(origin + '/api/knowledge/' + path, {
    method: data ? 'POST' : 'GET',
    headers: { 'X-Daybook': '1', Origin: origin },
    data,
  })
  assert.equal(response.status(), 200, await response.text())
  return response.json()
}

async function main() {
  console.log('图谱和统计隔离测试目录', dir)
  origin = await start('daybook', split ? './cmd/backend' : '.', ['-data', dir])
  if (split)
    origin = await start('frontend', './cmd/frontend', [
      '-api-port',
      new URL(origin).port,
      '-dir',
      path.join(root, 'frontend'),
    ])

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

  const $ = (s) => page.locator(s)
  const g = (k) => $('[data-g=' + k + ']')
  const part = (k) => $('.kb-stats nav [data-part=' + k + ']')
  const op = (k) => $('[data-op=' + k + ']')
  const submit = async () => {
    await $('dialog [type=submit]').click()
    await $('.kb > dialog').waitFor({ state: 'hidden' })
  }
  const shot = async (name) => {
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, name)
    await page.screenshot({ path: path.join(dir, name + '.png'), animations: 'disabled' })
  }
  const book = await api('books/save', { name: '开发资料' })
  const folder = await api('folders/create', { bookId: book.id, title: '实践' })
  const create = (title, body, parentId = '') => api('documents/create', { bookId: book.id, title, body, parentId })
  const a = await create('基础知识', '## 环境', folder.id)
  const b = await create('使用指南', '[[id:' + a.id + '|基础]]\n\n[[旧目标|待修复]]')
  const c = await create('独立文档', '')
  const tag = await api('tags/save', { name: '编程', color: '#146e53' })
  await api('tags/set', { id: b.id, tagId: tag.id, enabled: true })
  const stats = []
  page.on('request', (req) => {
    const u = new URL(req.url())
    if (u.pathname.endsWith('/knowledge/stats')) stats.push(u.searchParams.get('part'))
  })
  await page.goto(origin + '/#knowledge')
  await $('[data-kb=graph]').click()
  await $('.kb-graph nav button').first().waitFor()
  assert.equal(await g('depth').isVisible(), true)
  await g('global').click()
  const node = (d) => $('.kb-graph nav [data-node="' + d.id + '"]')
  await node(tag).waitFor()
  assert.equal(await g('depth').isVisible(), false)
  await node(a).click()
  assert.match(await $('.kb-graph article').innerText(), /反向引用/)
  await g('dynamic').uncheck()
  await g('fit').click()
  await shot('desktop-graph')
  await g('tag').selectOption(tag.id)
  await node(a).waitFor({ state: 'detached' })
  await node(b).waitFor()
  await g('folder').click()
  await $('dialog select[name=parentId]').selectOption(folder.id)
  await submit()
  await node(a).waitFor()
  assert.equal(await node(b).count(), 0)
  await g('global').click()
  await node(b).waitFor()
  await g('search').fill('使用')
  await g('search').press('Enter')
  assert.equal(await $('.kb-graph nav button').count(), 1)
  await $('canvas.kb-graph-canvas').dblclick()
  await page.waitForURL('**/#knowledge/' + book.id + '/' + b.id)
  await $('[data-kb=graph-here]').click()
  await node(a).waitFor()
  assert.match(await $('.kb-graph article').innerText(), /使用指南/)
  await $('.kb-graph [data-kb=stats]').click()
  await $('.kb-s-totals').waitFor()
  assert.deepEqual(stats, ['overview'])
  assert.equal(await $('.kb-s-totals b').first().innerText(), '3')
  await shot('desktop-stats')
  await part('trend').click()
  await $('.kb-s-trend').waitFor()
  assert.equal(await $('.kb-s-trend time').count(), 30)
  await part('calendar').click()
  await $('.kb-s-calendar').waitFor()
  await part('broken').click()
  await op('repair').click()
  await $('.kb-rel-results button').filter({ hasText: a.title }).click()
  await submit()
  const read = (d) => api('document?id=' + d.id)
  assert.equal((await read(b)).body, '[[id:' + a.id + '|基础]]\n\n[[id:' + a.id + '|待修复]]')
  await part('blank').click()
  await op('link').click()
  await $('.kb-rel-results button').filter({ hasText: b.title }).click()
  await submit()
  assert.ok((await read(c)).body.includes(b.id))
  await part('unreferenced').click()
  await op('incoming').click()
  await $('.kb-rel-results button').filter({ hasText: a.title }).click()
  await submit()
  assert.ok((await read(a)).body.includes(c.id))
  await part('recent').click()
  const row = $('.kb-stats li').filter({ hasText: c.title })
  await row.locator('[data-op=move]').click()
  await $('dialog select[name=parentId]').selectOption(folder.id)
  await submit()
  assert.equal((await read(c)).parentId, folder.id)
  await row.locator('[data-op=tags]').click()
  await $('[data-tag=set]').click()
  await $('[data-tag=set]').filter({ hasText: '已添加' }).waitFor()
  await $('dialog footer [data-kb=cancel]').click()
  await part('books').click()
  await op('archive').click()
  await submit()
  await part('archived').click()
  await op('archive').waitFor()
  assert.equal(await op('archive').innerText(), '取消归档')
  await op('archive').click()
  await submit()
  await page.setViewportSize({ width: 320, height: 720 })
  await $('.kb-s-mobile select').selectOption('overview')
  await $('.kb-s-totals').waitFor()
  await $('#top [data-kb=theme]').click()
  await shot('mobile-stats')
  await $('.kb-s-mobile [data-kb=graph]').click()
  await node(b).waitFor()
  for (const width of [768, 430, 412, 390, 360, 320]) {
    await page.setViewportSize({ width, height: 720 })
    assert.equal(
      await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
      true,
      '页面宽度 ' + width,
    )
    assert.equal(
      await $('.kb-g-actions label').evaluateAll((labels) =>
        labels.every((l) => l.clientWidth >= l.scrollWidth && l.clientHeight <= 48),
      ),
      true,
      '筛选控件 ' + width,
    )
  }
  await shot('mobile-graph-top')
  await node(b).tap()
  await g('center').click()
  await shot('mobile-graph')
  await g('open').tap()
  await page.waitForURL('**/#knowledge/' + book.id + '/' + b.id)
  assert.deepEqual(failures, [])
  console.log('图谱、统计、整理、320px 触控模拟通过', split ? '分离部署' : '单程序')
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
    await browser?.close()
  })

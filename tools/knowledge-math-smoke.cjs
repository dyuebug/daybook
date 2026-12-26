// node tools/knowledge-math-smoke.cjs [--split]，真实 Go 服务和临时数据库。
const { chromium } = require('playwright')
const { execFileSync, spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')

const root = path.resolve(__dirname, '..')
const artifacts = path.join(root, 'artifacts')
fs.mkdirSync(artifacts, { recursive: true })
const dir = fs.mkdtempSync(path.join(artifacts, 'knowledge-math-'))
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
  console.log('知识库公式与图表隔离测试目录', dir)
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

  const requests = []
  page.on('request', (request) => requests.push(request.url()))
  const book = await api('books/save', { name: '测试' })
  const diagrams = [
    'flowchart TD\nA[开始] --> B[成功]',
    'sequenceDiagram\nA->>B: 你好',
    'stateDiagram-v2\n[*] --> Active',
    'classDiagram\nAnimal <|-- Dog',
    'gantt\ntitle 计划\ndateFormat YYYY-MM-DD\n开始 :a1, 2026-01-01, 2d',
    'mindmap\n  root((中心))\n    知识',
  ]
  const invalid = [
    'flowchart TD\nA -->',
    'flowchart TD\nA-->B\nclick A "javascript:alert(1)"',
    '%%{init: {"securityLevel":"loose"}}%%\nflowchart TD\nA --> B',
  ]
  const fence = String.fromCharCode(96).repeat(3)
  const body = [
    '# 计算',
    '面积 $a^2 + b^2$，金额 $12 和 $34',
    '$$\n\\frac{1}{2}\n$$',
    '$$x=2$$',
    '$\\unknownmacro{x}$',
    '\\$ignored$',
    String.fromCharCode(96) + '$literal$' + String.fromCharCode(96),
    ...diagrams.concat(invalid).map((src) => fence + 'mermaid\n' + src + '\n' + fence),
  ].join('\n\n')
  const doc = await api('documents/create', {
    bookId: book.id,
    title: '数学和图表',
    body,
  })
  await page.goto(origin + '/#knowledge')
  await page.locator('[data-kb=qa]').first().waitFor()
  const heavy = /\/vendor\/(?:katex|mermaid)\.|\/diagram-worker\.js/
  assert.ok(!requests.some((url) => heavy.test(url)))
  const targets = await page.evaluate(async () => {
    const { chapterTargets } = await import('/pages/knowledge/markdown.js')
    return chapterTargets('# 面积 $x^2$\n## 面积 $x^2$')
  })
  assert.deepEqual(targets, [
    { level: 1, text: '面积 $x^2$', anchor: '面积-x2' },
    { level: 2, text: '面积 $x^2$', anchor: '面积-x2-1' },
  ])
  assert.ok(!requests.some((url) => heavy.test(url)))
  await page.goto(origin + '/#knowledge/' + book.id + '/' + doc.id)
  const content = page.locator('.kb-preview .kb-body').first()
  const images = content.locator('.kb-diagram img')
  await content.locator('.kb-math-error').waitFor()
  assert.equal(await content.locator('.kb-math').count(), 4)
  assert.equal(await content.locator('.katex').count(), 3)
  assert.equal(await content.locator('.kb-math-error').textContent(), '$\\unknownmacro{x}$')
  await page.waitForFunction(() => !document.querySelector('.kb-code-strip button:disabled:not([title])'))
  assert.equal(await images.count(), diagrams.length, await content.innerText())
  assert.equal(await content.locator('pre:visible').count(), invalid.length)
  assert.equal(await content.locator('.kb-diagram svg').count(), 0)
  const toggle = content.getByRole('button', { name: '查看源码' }).first()
  await toggle.click()
  assert.equal(await content.locator('pre').first().textContent(), diagrams[0])
  await content.getByRole('button', { name: '查看图表' }).click()
  const src = await images.first().getAttribute('src')
  await page.evaluate(() => document.body.classList.toggle('kb-dark'))
  await page.waitForFunction((src) => document.querySelector('.kb-diagram img').src !== src, src)
  await images.first().scrollIntoViewIfNeeded()
  await page.screenshot({ path: path.join(dir, 'desktop.png'), animations: 'disabled' })
  await page.locator('[data-editor=split]').click()
  const updated = '$x$ 和 $y$' + '\n\n' + fence + 'mermaid\n' + diagrams[0] + '\n' + fence
  await page.locator('.kb-source').fill(updated)
  await page.waitForFunction(() => document.querySelectorAll('.kb-preview .katex').length === 2)
  await images.first().waitFor()
  assert.equal(await page.locator('.kb-source').inputValue(), updated)
  await page.locator('[data-editor=read]').click()
  await page.setViewportSize({ width: 320, height: 720 })
  await images.first().waitFor()
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), 320)
  await page.screenshot({ path: path.join(dir, 'mobile.png'), animations: 'disabled' })
  assert.ok(
    await images.first().evaluate((image) => {
      const rect = image.getBoundingClientRect()
      return document.elementFromPoint(rect.left + rect.width / 2, rect.top + rect.height / 2) === image
    }),
  )
  assert.deepEqual(failures, [])
  console.log('公式、六类图表、危险指令与错误回退、源码切换、深色重绘、分屏及 320px 通过')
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

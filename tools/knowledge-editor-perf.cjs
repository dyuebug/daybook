// node tools/knowledge-editor-perf.cjs [前端目录]。只使用本次启动的临时服务。
const { chromium } = require('playwright')
const { execFileSync, spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')

const root = path.resolve(__dirname, '..')
const artifacts = path.join(root, 'artifacts')
fs.mkdirSync(artifacts, { recursive: true })
const dir = fs.mkdtempSync(path.join(artifacts, 'knowledge-editor-perf-'))
const site = path.resolve(process.argv.slice(2).find((arg) => !arg.startsWith('--')) || path.join(root, 'frontend'))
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
const stats = []
const round = (n) => Math.round(n * 10) / 10
const median = (arr) => round([...arr].sort((a, b) => a - b)[Math.floor(arr.length / 2)])
const repeat = (n, fn) => Array.from({ length: n }, (_, i) => fn(i)).join('\n\n')
async function fixtures() {
  const book = await api('books/save', { name: '隔离性能测试' })
  const create = (title, body) => api('documents/create', { bookId: book.id, title, body })
  const target = await create('链接目标', '实际内容')
  const data = await page.evaluate(() => {
    const c = document.createElement('canvas')
    c.width = 240
    c.height = 80
    c.getContext('2d').fillRect(0, 0, 90, 60)
    return c.toDataURL().split(',')[1]
  })
  const res = await page.request.post(origin + '/api/knowledge/attachments/upload', {
    headers: { 'X-Daybook': '1' },
    multipart: { file: { name: '图片.png', mimeType: 'image/png', buffer: Buffer.from(data, 'base64') } },
  })
  assert.equal(res.status(), 200)
  const img = await res.json()
  const docs = []
  for (const n of [200, 10000, 50000, 100000]) {
    const para = '今日整理技术资料重点内容'.repeat(20).slice(0, 200)
    docs.push(
      await create(
        n + '字',
        repeat(n / 200, (i) => '## 章节 ' + i + '\n\n' + para),
      ),
    )
  }
  docs.push(
    await create(
      '代码200',
      repeat(
        200,
        (i) => '\x60\x60\x60js\nfunction calc' + i + '(total) {\n  return total * 2 + ' + i + '\n}\n\x60\x60\x60',
      ),
    ),
  )
  docs.push(
    await create(
      '表格120',
      repeat(
        120,
        (i) =>
          '| 序号 | 数据 | 结果 |\n| --- | --- | --- |\n' +
          Array.from({ length: 8 }, (_, j) => '| ' + i + ' | ' + j + ' | 测试 |').join('\n'),
      ),
    ),
  )
  docs.push(
    await create(
      '图片100',
      repeat(100, (i) => '![图' + i + '](' + img.path + ')'),
    ),
  )
  docs.push(
    await create(
      'Mermaid12',
      repeat(12, (i) => '\x60\x60\x60mermaid\nflowchart LR\nA[输入' + i + '] --> B[完成]\n\x60\x60\x60'),
    ),
  )
  docs.push(
    await create(
      '内链400',
      repeat(400, (i) => '[[id:' + target.id + '|链接' + i + ']]'),
    ),
  )
  return docs
}

async function sample(doc) {
  const name = doc.title
  await page.evaluate(
    (id) => {
      performance.clearResourceTimings()
      window.started = performance.now()
      location.hash = '#knowledge/' + id
    },
    doc.bookId + '/' + doc.id,
  )
  await page.waitForFunction((name) => {
    if (document.querySelector('.kb-doc-title')?.value !== name || !document.querySelector('.kb-body')?.children.length)
      return false
    if (name === 'Mermaid12') return document.querySelectorAll('.kb-diagram img').length === 12
    if (name === '代码200')
      return document.querySelectorAll('.kb-code').length === 200 && !!document.querySelector('code span')
    if (name === '图片100')
      return (
        document.querySelectorAll('.kb-photo').length === 100 &&
        document.querySelector('.kb-photo img')?.naturalWidth > 0
      )
    if (name === '内链400') return document.querySelectorAll('.kb-wiki').length === 400
    if (name === '表格120') return document.querySelectorAll('.kb-body table').length === 120
    return document.querySelectorAll('.kb-toc button').length === parseInt(name) / 200
  }, name)
  const row = await page.evaluate(() => {
    const body = document.querySelector('.kb-body')
    return {
      name: document.querySelector('.kb-doc-title').value,
      open: Math.round(performance.now() - window.started),
      nodes: body.querySelectorAll('*').length,
      heapMiB: Math.round(performance.memory.usedJSHeapSize / 1048576),
    }
  })
  await page.locator('[data-editor=split]').click()
  const source = page.locator('.kb-source')
  const response = page.waitForResponse((r) => r.url().endsWith('/knowledge/documents/save'))
  const result = await source.evaluate(async (el) => {
    const body = document.querySelector('.kb-body')
    el.focus()
    const input = []
    function append(text, composing = false) {
      const t = performance.now()
      el.setRangeText(text, el.value.length, el.value.length, 'end')
      el.dispatchEvent(
        new InputEvent('input', { bubbles: true, data: text, inputType: 'insertText', isComposing: composing }),
      )
      input.push(performance.now() - t)
      if (el.selectionStart !== el.value.length || el.selectionEnd !== el.value.length) throw Error('光标变化')
    }
    const original = body.textContent
    el.dispatchEvent(new CompositionEvent('compositionstart', { bubbles: true }))
    append('\n\n组词', true)
    await new Promise((r) => setTimeout(r, 250))
    if (body.textContent !== original) throw Error('组词中预览更新')
    el.dispatchEvent(new CompositionEvent('compositionend', { bubbles: true, data: '组词' }))
    const delay = [],
      mutations = []
    for (let i = 0; i < 3; i++) {
      let touched = 0
      const watch = new MutationObserver((rows) => {
        for (const r of rows) touched += r.removedNodes.length
      })
      watch.observe(body, { childList: true })
      for (let j = 0; j < 4; j++) append('文')
      const end = performance.now()
      await new Promise((resolve, reject) => {
        function rendered() {
          if (performance.now() - end > 10000) return reject(Error('预览未刷新'))
          if (!body.lastElementChild?.textContent.endsWith('文'.repeat(4 * (i + 1))))
            return requestAnimationFrame(rendered)
          if (el.selectionStart !== el.value.length || document.activeElement !== el)
            return reject(Error('预览导致失焦'))
          body.getBoundingClientRect()
          delay.push(performance.now() - end)
          mutations.push(touched)
          watch.disconnect()
          resolve()
        }
        requestAnimationFrame(rendered)
      })
      window.lastInput = end
    }
    return { input, delay, mutations }
  })
  const saved = await response
  assert.equal(saved.status(), 200)
  assert.equal(saved.request().postDataJSON().auto, true)
  await page.waitForFunction(() => document.querySelector('.kb-save-state').dataset.state === 'saved')
  const timings = await page.evaluate(() => {
    const requests = performance.getEntriesByType('resource')
    const save = requests.find((x) => x.name.endsWith('/knowledge/documents/save'))
    return {
      save: save?.duration,
      autosave: performance.now() - window.lastInput,
      images: requests.filter((x) => x.name.includes('/attachments/file?')).length,
    }
  })
  const copy = await api('document?id=' + doc.id)
  assert.equal(copy.body, doc.body + '\n\n组词' + '文'.repeat(12))
  assert.equal(copy.revision, doc.revision + 1)
  assert.equal(await source.inputValue(), copy.body)
  if (name === 'Mermaid12') await page.waitForFunction(() => document.querySelectorAll('.kb-diagram img').length === 12)
  Object.assign(row, {
    input: median(result.input),
    maxInput: round(Math.max(...result.input)),
    split: median(result.delay),
    replaced: median(result.mutations),
    save: round(timings.save),
    autosave: round(timings.autosave),
    images: timings.images,
  })
  stats.push(row)
  console.log(JSON.stringify(row))
  await page.evaluate(() => (location.hash = '#knowledge'))
  await page.locator('.kb-shelf').waitFor()
  await page.waitForFunction(() => !document.querySelector('.kb-body') && !window.previewURLs.size, null, {
    timeout: 5000,
  })
}

async function verifyRendering() {
  const result = await page.evaluate(async () => {
    const { renderMarkdown } = await import('/pages/knowledge/markdown.js')
    const original = '相同段落\n\n相同段落\n\n相同段落'
    const attachment = '![图](assets/' + 'a'.repeat(32) + '.png)\n\n'
    const cases = [
      [original, '相同段落\n\n中部修改\n\n相同段落', true],
      ['段落\n\n结尾', '修改段落\n\n结尾', true],
      ['> 引用\n\n下文', '> 修改引用\n\n下文'],
      ['- 项目\n  - 文字', '- 项目\n  - 新文字'],
      ['# 章节\n\n下文', '# 新章节\n\n下文'],
      ['文本', '文本 &amp; 引用'],
      ['文本', '<script>alert(1)</script>'],
      ['文本', '[[id:42|名称]]'],
      ['文本', ''],
      ['小节', '小节\n\n新段落'],
      ['[文档][ref]\n\n[ref]: #A', '[文档][ref]\n\n[ref]: #B'],
      [attachment + '旧说明', attachment + '新说明'],
      ...['```js\nlet a = 1\n```', '| 列 |\n| --- |\n| 内容 |', '[[id:42|名称]]'].map((prefix) => [
        prefix + '\n\n原文',
        prefix + '\n\n更新',
        true,
      ]),
    ]
    let reused = 0
    for (const [old, next, expectReuse = false] of cases) {
      const actual = document.createElement('div')
      const expected = document.createElement('div')
      const preview = {}
      renderMarkdown(actual, old, true, preview)
      const changed = renderMarkdown(actual, next, true, preview)
      renderMarkdown(expected, next, true)
      if (!actual.isEqualNode(expected) || actual.querySelector('script')) throw Error('预览结果不一致 ' + next)
      if ('html' in preview && (changed === null) !== expectReuse) throw Error('预览更新策略错误 ' + next)
      if (changed === null) reused++
    }
    return { cases: cases.length, reused, remainingURLs: window.previewURLs.size }
  })
  console.log('预览一致性检查', result)
  return result
}
async function main() {
  console.log('文档性能临时目录', dir)
  const backend = await start('backend', './cmd/backend', ['-data', dir])
  origin = await start('frontend', './cmd/frontend', ['-api-port', new URL(backend).port, '-dir', site])
  browser = await chromium.launch({
    channel: process.platform === 'win32' ? 'msedge' : undefined,
    args: ['--enable-precise-memory-info'],
  })
  page = await browser.newPage({ viewport: { width: 1440, height: 930 }, reducedMotion: 'reduce' })
  await page.addInitScript(() => {
    window.previewURLs = new Set()
    const create = URL.createObjectURL.bind(URL)
    const revoke = URL.revokeObjectURL.bind(URL)
    URL.createObjectURL = (blob) => {
      const url = create(blob)
      window.previewURLs.add(url)
      return url
    }
    URL.revokeObjectURL = (url) => {
      window.previewURLs.delete(url)
      revoke(url)
    }
  })
  page.on('pageerror', (err) => failures.push(err.message))
  await page.route(/^https?:/, (route) =>
    new URL(route.request().url()).origin === origin ? route.continue() : route.abort(),
  )
  const docs = await fixtures()
  await page.goto(origin + '/#knowledge')
  await page.locator('.kb-shelf').waitFor()
  for (const doc of docs) await sample(doc)
  const preview = await verifyRendering()
  assert.deepEqual(failures, [])
  fs.writeFileSync(
    path.join(dir, 'metrics.json'),
    JSON.stringify({ browser: browser.version(), site, stats, preview }, null, 2),
  )
}
function stop() {
  while (children.length) children.pop().kill()
}
process.once('exit', stop)
main()
  .catch(async (error) => {
    console.error(error, failures)
    process.exitCode = 1
    if (page && !page.isClosed()) await page.screenshot({ path: path.join(dir, 'failed.png') }).catch(() => {})
  })
  .finally(async () => {
    stop()
    await browser?.close()
  })

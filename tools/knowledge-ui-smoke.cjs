// node tools/knowledge-ui-smoke.cjs [前端目录] [--baseline]。只使用本次启动的临时服务。
const { chromium } = require('playwright')
const { execFileSync, spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')

const root = path.resolve(__dirname, '..')
const artifacts = path.join(root, 'artifacts')
fs.mkdirSync(artifacts, { recursive: true })
const dir = fs.mkdtempSync(path.join(artifacts, 'knowledge-ui-'))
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

const baseline = process.argv.includes('--baseline')
const reports = {}
async function seed() {
  const book = await api('books/save', {
    name: '设计与工程',
    description: '产品设计、交互模式和工程实践',
    color: '#256452',
  })
  await api('books/save', { name: '阅读札记', description: '书摘与随想', color: '#425f83' })
  const folder = await api('folders/create', { bookId: book.id, title: '体验研究' })
  const make = (title, body, parentId = folder.id) =>
    api('documents/create', { bookId: book.id, title, body, parentId })
  const png = await page.evaluate(() => {
    const c = document.createElement('canvas')
    c.width = 880
    c.height = 320
    const ctx = c.getContext('2d')
    ctx.fillStyle = '#e8efe7'
    ctx.fillRect(0, 0, c.width, c.height)
    ctx.fillStyle = '#173d34'
    ctx.font = 'bold 32px sans-serif'
    ctx.fillText('阅读路径', 48, 68)
    for (const [i, name] of ['发现', '阅读', '关联', '回顾'].entries()) {
      ctx.fillStyle = '#618273'
      ctx.fillRect(80 + 200 * i, 159, 200, 2)
      ctx.fillStyle = '#246651'
      ctx.beginPath()
      ctx.arc(90 + 200 * i, 160, 15, 0, Math.PI * 2)
      ctx.fill()
      ctx.font = '24px sans-serif'
      ctx.fillText(name, 65 + 200 * i, 222)
    }
    return c.toDataURL().split(',')[1]
  })
  const upload = await page.request.post(origin + '/api/knowledge/attachments/upload', {
    headers: { 'X-Daybook': '1' },
    multipart: { file: { name: '阅读路径.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64') } },
  })
  assert.equal(upload.status(), 200)
  const asset = await upload.json()
  const other = await make('信息架构与导航', '从常用操作开始。')
  await make('界面组件设计规范与常见交互状态的处理方式', '控件与反馈。', '')
  const doc = await make(
    '为长文设计阅读体验',
    [
      '阅读时，我们会在通读和查找之间切换。稳定的行宽和清晰的章节层级，可以让读者随时找回位置。',
      '## 一、规划阅读路径',
      '在目录中找到主题，借助右侧大纲跳到章节。相关资料见 [[id:' + other.id + '|信息架构与导航]]。',
      '> 好的阅读界面，应当让读者把注意力留给内容。',
      '### 段落的节奏',
      '正文使用适合中文的行距，English 和数字 2026 穿插其中。',
      '## 二、整理笔记',
      '- [x] 标注重点\n- [ ] 检查引用',
      '![阅读路径](' + asset.path + ')',
      '## 三、技术示例',
      '```js\nconst title = "阅读路径"\n```',
      '| 项目 | 内容 |\n| --- | --- |\n| 排版 | 段落 |',
    ].join('\n\n'),
  )
  for (const name of ['阅读', '设计']) {
    const label = await api('tags/save', { name, color: name === '设计' ? '#23644a' : '#916a23' })
    await api('tags/set', { id: doc.id, tagId: label.id, enabled: true })
  }
  await api('notes/save', { body: '把零散的阅读记录整理成专题索引。\n\n- [ ] 补充参考资料' })
  const removed = await make('待整理的旧稿', '保留原文')
  await api('nodes/delete', { id: removed.id, revision: removed.revision })
  return { book, doc, folder }
}

// 只延迟本轮请求，不让取消测试触及真实的写入/发布边界。
async function cancelTransfer(url, start, stop, status, message) {
  let release
  const blocked = new Promise((resolve) => (release = resolve))
  await page.route(
    url,
    async (route) => {
      await blocked
      await route.abort().catch(() => {})
    },
    { times: 1 },
  )
  try {
    await Promise.all([page.waitForRequest(url), page.locator(start).click()])
    await page.locator(stop).click()
    await page.locator(status).filter({ hasText: message }).first().waitFor()
    assert.ok(await page.locator(start === '[data-import=apply]' ? '[data-import=preview]' : start).isEnabled())
  } finally {
    release()
  }
}

async function inspect({ book, doc, folder }, mobile, dark) {
  const prefix = (mobile ? 'phone' : 'pc') + '-' + (dark ? 'dark' : 'light')
  const $ = (s) => page.locator(s).first()
  const goto = async (path, selector) => {
    await page.goto(origin + '/#knowledge' + path)
    await $(selector).waitFor()
  }
  const shot = async (name, selector) => {
    if (selector) await $(selector).waitFor()
    await page.evaluate(
      () => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))),
    )
    const key = prefix + '-' + name
    const record = await page.evaluate(() => {
      const root = document.querySelector('.kb dialog[open]') || document.querySelector('.kb')
      const visible = (e) => e.getClientRects().length && getComputedStyle(e).visibility !== 'hidden'
      const label = (e) =>
        e.getAttribute('aria-label') || e.getAttribute('aria-labelledby') || e.title || e.labels?.length
      const controls = [...root.querySelectorAll('button, input,textarea,select')].filter(visible)
      const missing = controls
        .filter((e) => !label(e) && !(e.tagName === 'BUTTON' && e.textContent.trim()))
        .map((e) => e.outerHTML.slice(0, 120))
      const small = controls.filter((e) => e.tagName === 'BUTTON' && (e.offsetWidth < 36 || e.offsetHeight < 36)).length
      return {
        overflow: Math.max(0, document.documentElement.scrollWidth - innerWidth),
        missing,
        small,
        dark: document.body.classList.contains('kb-dark'),
      }
    })
    reports[key] = record
    if (record.overflow || record.dark !== dark || record.missing.length) console.log(key, record)
    await page.screenshot({ path: path.join(dir, key + '.png'), animations: 'disabled' })
  }
  const close = async () => {
    await page.keyboard.press('Escape')
    await $('.kb dialog').waitFor({ state: 'hidden' })
  }
  await goto('/' + book.id + '/' + doc.id, '.kb-paper h2')
  await $('.kb-personal button').waitFor()
  await $('.kb-preview').evaluate((el) => (el.scrollTop = 0))
  await shot('read')
  if (mobile) await $('[data-kb=drawer]').click()
  await shot('tree', '.kb-tree [aria-current=page]')
  if (mobile && !baseline) {
    await $('.kb-nav [data-kb=book-switch]').focus()
    await page.keyboard.press('Shift+Tab')
    assert.ok(await $('.kb-nav').evaluate((nav) => nav.contains(document.activeElement)), '目录焦点离开抽屉')
    await page.keyboard.press('Tab')
    assert.ok(await $('.kb-nav [data-kb=book-switch]').evaluate((el) => el === document.activeElement))
  }
  if (mobile) {
    await page.keyboard.press('Escape')
    await $('.kb-nav').waitFor({ state: 'hidden' })
  }
  await $('.kb-photo img').click()
  await shot('photo', '.kb-gallery img')
  await close()
  await $('[data-editor=edit]').click()
  await shot('edit', '.kb-source')
  const source = $('.kb-source')
  await source.evaluate((el) => {
    el.focus()
    el.setSelectionRange(2, 12)
  })
  await $('[data-editor=tools]').click()
  await shot('settings', '.kb-edit-tools')
  if (!baseline) {
    await $('.kb-edit-tools [name=readFont]').selectOption('18')
    await $('.kb-edit-tools [data-defaults]').click()
    await $('.kb-edit-tools [data-kb=cancel]').click()
    await $('.kb dialog').waitFor({ state: 'hidden' })
    await page.waitForFunction(() => {
      const el = document.querySelector('.kb-source')
      return el.selectionStart === 2 && el.selectionEnd === 12
    })
  } else await close()
  await $('[data-editor=read]').click()
  await goto('', '.kb-shelf')
  await page.mouse.move(0, 0)
  await shot('home')
  if (!baseline) {
    await $('.kb-data-nav [data-kb=offline] svg').waitFor()
    await $('[data-home=record]').focus()
    await page.keyboard.press('Tab')
    assert.ok(
      await $('[data-home=new]').evaluate((el) => {
        const style = getComputedStyle(el)
        return (
          el.matches(':focus-visible') &&
          style.outlineStyle !== 'none' &&
          parseFloat(style.outlineWidth) >= 2 &&
          style.outlineColor !== style.backgroundColor
        )
      }),
      '新建文档应有键盘焦点提示',
    )
    if (mobile)
      for (const width of [320, 390, 412, 430, 360]) {
        await page.setViewportSize({ width, height: 800 })
        await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => resolve())))
        const fit = await $('.kb-shelf li').evaluate((row) => {
          const entry = row.querySelector('.kb-shelf-entry').getBoundingClientRect()
          const actions = row.querySelector('.kb-shelf-actions').getBoundingClientRect()
          return (
            actions.top >= entry.bottom - 1 &&
            actions.right <= innerWidth &&
            document.documentElement.scrollWidth <= innerWidth
          )
        })
        assert.ok(fit, '书架操作挤压书名 ' + width)
      }
  }
  await $('[data-kb=new-book]').click()
  await shot('create', 'dialog input[name=name]')
  if (!baseline) assert.ok(await $('dialog input[name=name]').evaluate((el) => el === document.activeElement))
  await close()
  if (!baseline) assert.ok(await $('[data-kb=new-book]').evaluate((el) => el === document.activeElement))
  await $('[data-home=tags]').click()
  await shot('tags', '.kb-tag-row')
  await close()
  await $('#top [data-kb=search]').click()
  await $('[data-search=query]').fill('阅读')
  await shot('search', '#kb-results button')
  await close()
  for (const [route, selector] of Object.entries({
    notes: '.kb-notes-feed .kb-body',
    attachments: '.kb-manager .kb-result li',
    recycle: '.kb-recycle .kb-bin-search',
    backups: '.kb-backups [data-backup=create]',
    qa: '.kb-qa [data-qa=question]',
    graph: '.kb-graph nav button',
    ai: '.kb-ai [data-ai]',
  })) {
    await goto('/' + route, selector)
    if (route === 'backups' && !baseline) {
      if (prefix === 'pc-light') {
        await cancelTransfer(
          '**/knowledge/backups/create',
          '[data-backup=create]',
          '[data-backup=stop]',
          '.kb-backups output',
          '已停止请求',
        )
        await cancelTransfer(
          '**/knowledge/integrity*',
          '[data-backup=integrity]',
          '[data-backup=stop-check]',
          '.kb-integrity output',
          '已取消检查',
        )
      }
      await $('.kb-integrity [name=checksum]').check()
      await $('[data-backup=integrity]').click()
      await $('.kb-integrity output').filter({ hasText: '检查结束' }).waitFor()
      assert.match(await $('.kb-integrity output').innerText(), /0 个错误/)
      const [download] = await Promise.all([page.waitForEvent('download'), $('[data-backup=report]').click()])
      const report = JSON.parse(fs.readFileSync(await download.path(), 'utf8'))
      assert.equal(report.checksum, true)
      assert.equal(report.errors, 0)
      assert.ok(report.documents > 0 && report.attachments > 0)
    }
    await shot(route)
  }
  if (!baseline && prefix === 'pc-light') {
    await goto('/import', '[data-import=files]')
    await $('[data-import=files]').setInputFiles({
      name: '示例.md',
      mimeType: 'text/markdown',
      buffer: Buffer.from('示例正文'),
    })
    await cancelTransfer(
      '**/knowledge/import/preview',
      '[data-import=preview]',
      '[data-import=cancel]',
      '.kb-import output',
      '已取消预览',
    )
    await $('[data-import=preview]').click()
    await $('[data-import=apply]').waitFor()
    page.once('dialog', (dialog) => dialog.accept())
    await cancelTransfer(
      '**/knowledge/import/apply',
      '[data-import=apply]',
      '[data-import=cancel]',
      '.kb-import output',
      '核对导入结果',
    )
    await goto('/export', '[data-portable=save]:enabled')
    await cancelTransfer(
      '**/knowledge/portable?*',
      '[data-portable=save]',
      '[data-portable=cancel]',
      '.kb-portable output',
      '已取消导出',
    )
  }
  console.log(prefix, '16 个页面已检查')
}
async function main() {
  console.log('界面检查目录', dir)
  const backend = await start('backend', './cmd/backend', ['-data', dir])
  origin = await start('frontend', './cmd/frontend', ['-api-port', new URL(backend).port, '-dir', site])
  browser = await chromium.launch(process.platform === 'win32' ? { channel: 'msedge' } : {})
  if (process.argv.includes('--scale')) {
    page = await browser.newPage({ viewport: { width: 1440, height: 930 } })
    return await require('./knowledge-tree-perf.cjs').measureTree({ page, origin, dir, api })
  }
  if (process.argv.includes('--workspace')) {
    page = await browser.newPage({ viewport: { width: 1366, height: 900 }, hasTouch: false })
    return await require('./knowledge-workspace-smoke.cjs').workspaceSmoke({ page, origin, dir, api })
  }
  page = await browser.newPage()
  const fixture = await seed()
  await page.close()
  for (const mobile of [false, true])
    for (const dark of [false, true]) {
      page = await browser.newPage({
        viewport: mobile ? { width: 360, height: 800 } : { width: 1440, height: 930 },
        hasTouch: mobile,
        colorScheme: dark ? 'dark' : 'light',
        reducedMotion: 'reduce',
      })
      page.setDefaultTimeout(5000)
      page.on('pageerror', (e) => failures.push(e.message))
      await page.route(/^https?:/, (route) =>
        new URL(route.request().url()).origin === origin ? route.continue() : route.abort(),
      )
      await inspect(fixture, mobile, dark)
      await page.close()
    }
  fs.writeFileSync(path.join(dir, 'checks.json'), JSON.stringify(reports, null, 2))
  assert.equal(Object.keys(reports).length, 64)
  assert.deepEqual(failures, [])
  if (!baseline)
    for (const [key, r] of Object.entries(reports)) {
      assert.equal(r.overflow, 0, key)
      assert.equal(r.dark, key.includes('-dark-'), key)
      assert.deepEqual(r.missing, [], key)
    }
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

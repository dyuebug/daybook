// node tools/knowledge-mobile-smoke.cjs [单程序] 或 [后端] [前端]。桌面 Edge 触摸模拟，不代表 Android 真机。
const { chromium } = require('playwright')
const { spawn, execFileSync } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')

const root = path.resolve(__dirname, '..')
const artifacts = path.join(root, 'artifacts')
fs.mkdirSync(artifacts, { recursive: true })
const dir = fs.mkdtempSync(path.join(artifacts, 'knowledge-mobile-'))
const servers = []
const small = { width: 360, height: 740 }
let origin, browser

async function start(file, args) {
  const server = spawn(path.resolve(file), ['-port', '0', ...args], { cwd: dir, windowsHide: true })
  servers.push(server)
  let timer
  try {
    return await new Promise((resolve, reject) => {
      timer = setTimeout(() => reject(new Error('临时服务启动超时')), 10000)
      server.once('error', reject)
      server.once('exit', (code) => reject(new Error('临时服务退出 ' + code)))
      let output = ''
      server.stderr.setEncoding('utf8')
      server.stderr.on('data', (chunk) => {
        output += chunk
        const address = output.match(/http:\/\/127\.0\.0\.1:\d+(?=[/\s])/)
        if (address) resolve(address[0])
      })
    })
  } finally {
    clearTimeout(timer)
  }
}

function stop() {
  while (servers.length) servers.pop().kill()
}

async function api(page, endpoint, data) {
  const url = origin + '/api/knowledge/' + endpoint
  const headers = { 'X-Daybook': '1' }
  const result = data ? await page.request.post(url, { headers, data }) : await page.request.get(url, { headers })
  assert.equal(result.status(), 200, endpoint)
  return result.json()
}

const kb = (page, key) => page.locator('[data-kb="' + key + '"]:visible').first()
const editor = (page, key) => page.locator('[data-editor="' + key + '"]:visible').first()
const hidden = (locator) => locator.waitFor({ state: 'hidden' })
const snapshot = (page, name) => page.screenshot({ path: path.join(dir, name + '.png') })
const posted = (page, action) =>
  page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/api/knowledge/' + action))

const code = 'const longValue = "' + 'abcdef'.repeat(80) + '"'
const cells = Array.from({ length: 16 }, (_, i) => '第' + (i + 1) + '列').join('|')
const readingBody = [
  '# 阅读开头',
  '[长链接' + 'a'.repeat(480) + '](https://example.invalid/)',
  '~~~js\n' + code + '\n~~~',
  '|' + cells + '|\n|' + '---|'.repeat(16) + '\n|' + cells + '|',
  '## 长文档',
  '一段供移动端阅读、滚动及恢复阅读位置的测试文字。\n\n'.repeat(150),
  '## 阅读结尾',
  '最后一段',
].join('\n\n')

async function fixture(page, name) {
  const book = await api(page, 'books/save', { name: name + ' · 移动端测试' })
  const folder = await api(page, 'folders/create', { bookId: book.id, title: '测试文件夹' })
  const doc = await api(page, 'documents/create', {
    bookId: book.id,
    parentId: folder.id,
    title: '用于移动端单栏阅读与编辑的长标题'.repeat(4),
    body: readingBody,
  })
  // 提供一个真实的上级历史项，用来检查浮层关闭后是否能继续离开文档。
  await page.goto(origin + '/#knowledge/' + book.id)
  await page.locator('.kb-intro').waitFor()
  await page.evaluate((id) => {
    location.hash += '/' + id
  }, doc.id)
  await page.locator('.kb-reader[data-mode=read] .kb-body h1').waitFor()
  return doc
}

async function resize(page, width, height) {
  await page.setViewportSize({ width, height })
  await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))))
  const layout = await page.evaluate(() => {
    const fits = (el) => el.scrollWidth <= el.clientWidth + 1
    const widths = ['#top', '.kb-reader', '.kb-preview', '.kb-editor-bar', '.kb-body']
    return {
      width: innerWidth,
      pageWidth: document.documentElement.scrollWidth,
      overflow: widths.filter((selector) => !fits(document.querySelector(selector))),
    }
  })
  assert.equal(layout.width, width, '布局视口意外变宽')
  assert.ok(layout.pageWidth <= width + 1, JSON.stringify(layout))
  assert.deepEqual(layout.overflow, [], width + '×' + height + ' 出现非预期的横向溢出')
}

async function reading(page, doc) {
  await page.evaluate(() => {
    // 记录页面传给剪贴板的内容，避免改写用户的系统剪贴板。
    Object.defineProperty(navigator, 'clipboard', {
      value: {
        writeText: async (text) => {
          document.body.dataset.copied = text
        },
      },
    })
  })
  await page.locator('.kb-code-strip button').tap()
  assert.equal((await page.locator('body').getAttribute('data-copied')).trimEnd(), code)
  for (const [width, height] of [
    [320, 568],
    [360, 740],
    [390, 844],
    [412, 915],
    [430, 932],
    [768, 1024],
    [844, 390],
    [1024, 768],
  ]) {
    await resize(page, width, height)
    assert.equal(await page.locator('.kb-nav:visible,.kb-outline:visible').count(), 0, '触摸设备应使用单栏 ' + width)
    await kb(page, 'drawer').waitFor()
    for (const selector of ['.kb-table-scroll', '.kb-body pre']) {
      assert.ok(
        await page.locator(selector).evaluate((el) => {
          el.scrollLeft = 50
          return el.scrollLeft > 0 && ['auto', 'scroll'].includes(getComputedStyle(el).overflowX)
        }),
        selector + ' 未独立滚动',
      )
    }
    await snapshot(page, 'read-' + width + 'x' + height)
  }
  await resize(page, small.width, small.height)
  assert.equal(await page.locator('#top h1').textContent(), doc.title)
  await kb(page, 'mobile-more').tap()
  await page.locator('dialog[open]').waitFor()
  await page.goBack()
  await hidden(page.locator('dialog[open]'))
  const before = await page.locator('.kb').evaluate((el) => getComputedStyle(el).getPropertyValue('--kb-bg'))
  await kb(page, 'theme').tap()
  assert.notEqual(await page.locator('.kb').evaluate((el) => getComputedStyle(el).getPropertyValue('--kb-bg')), before)
  await snapshot(page, 'read-dark')
  await editor(page, 'outline').tap()
  const [position] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/recent/visit') && r.request().postDataJSON()?.position > 0.8),
    page.locator('.kb-section-list button').last().tap(),
  ])
  assert.equal(position.status(), 200)
  await page.reload()
  await page.waitForFunction(() => {
    const el = document.querySelector('.kb-preview')
    return el && el.scrollTop > 1000 && el.scrollTop / (el.scrollHeight - el.clientHeight) > 0.8
  })
}

async function back(page, doc) {
  const url = page.url()
  await kb(page, 'drawer').tap()
  const node = page.locator('.kb-node[data-id="' + doc.id + '"]')
  await node.waitFor()
  const { x, y, width, height } = await node.boundingBox()
  const session = await page.context().newCDPSession(page)
  const touch = (type, touchPoints) => session.send('Input.dispatchTouchEvent', { type, touchPoints })
  try {
    await touch('touchStart', [{ x: x + width / 2, y: y + height / 2 }])
    await kb(page, 'move').waitFor()
    await touch('touchEnd', [])
    await snapshot(page, 'longpress')
  } finally {
    await session.detach()
  }
  await page.goBack()
  await hidden(page.locator('dialog[open]'))
  await node.waitFor()
  await page.goBack()
  await hidden(page.locator('.kb-tree'))
  assert.equal(page.url(), url)
  await editor(page, 'fullscreen').tap()
  await page.locator('.kb-full').waitFor()
  await editor(page, 'outline').tap()
  await page.locator('.kb-section-list').waitFor()
  await page.goBack()
  await hidden(page.locator('.kb-section-list'))
  assert.ok(await page.locator('.kb-full').isVisible())
  await page.goBack()
  await hidden(page.locator('.kb-full'))
  assert.equal(page.url(), url, '返回时应先退出全屏')
  await editor(page, 'edit').tap()
  await page.locator('.kb-source').waitFor()
  await page.goBack()
  await page.locator('.kb-reader[data-mode=read]').waitFor()
  assert.equal(page.url(), url, '编辑返回阅读不应离开文档')
  await page.goBack()
  await page.waitForURL('**/#knowledge/' + doc.bookId)
  await page.locator('.kb-intro').waitFor()
}

async function editing(page, doc) {
  const source = page.locator('.kb-source')
  await editor(page, 'edit').tap()
  await source.focus()
  const saves = []
  page.on('request', (req) => {
    if (req.url().endsWith('/documents/save')) saves.push(req.postDataJSON().body)
  })
  await source.evaluate((el) => {
    el.dataset.first = 'yes'
    el.dispatchEvent(new CompositionEvent('compositionstart', { bubbles: true }))
    for (const text of ['zh', 'zhong', '中文']) {
      el.value = text
      el.dispatchEvent(new InputEvent('input', { data: text, isComposing: true, bubbles: true }))
    }
    el.dispatchEvent(new KeyboardEvent('keydown', { key: 's', ctrlKey: true, isComposing: true, bubbles: true }))
  })
  await page.waitForTimeout(1700)
  assert.deepEqual(saves, [], '输入法组词期间发起了保存')
  await source.evaluate((el) => {
    el.dispatchEvent(new CompositionEvent('compositionend', { data: el.value, bubbles: true }))
    el.setSelectionRange(0, 2)
  })
  await page.locator('.kb-format [data-format=bold]').tap()
  assert.equal(await source.inputValue(), '**中文**')
  const paste = '\n大段文字粘贴，校验键盘收起和旋转后光标位置。'.repeat(2500)
  // 合成纯文本粘贴事件及其默认插入动作，不读写外部剪贴板。
  await source.evaluate((el, text) => {
    el.focus()
    el.setSelectionRange(el.value.length, el.value.length)
    const clipboardData = new DataTransfer()
    clipboardData.setData('text/plain', text)
    if (!el.dispatchEvent(new ClipboardEvent('paste', { clipboardData, bubbles: true, cancelable: true }))) {
      throw new Error('普通文本粘贴被拦截')
    }
    el.setRangeText(text, el.selectionStart, el.selectionEnd, 'end')
    el.dispatchEvent(new InputEvent('input', { inputType: 'insertFromPaste', data: text, bubbles: true }))
  }, paste)
  for (const word of ['继续', '输入', '最后一段']) await page.keyboard.insertText(word)
  const text = '**中文**' + paste + '继续输入最后一段'
  for (const [width, height] of [
    [844, 390],
    [320, 568],
    [360, 740],
  ]) {
    await resize(page, width, height)
    assert.equal(await source.getAttribute('data-first'), 'yes')
    assert.equal(await source.inputValue(), text)
    assert.equal(await page.locator('#bottom').isVisible(), false, '编辑时应隐藏底部导航')
    assert.ok(
      (await page.locator('.kb-format').evaluate((bar) => {
        bar.scrollLeft = bar.scrollWidth
        return bar.scrollLeft > 0
      })) || width > 430,
    )
    await snapshot(page, 'edit-' + width)
  }
  await page.locator('.kb-save-state').filter({ hasText: '已保存' }).waitFor()
  assert.equal(saves.at(-1), text)
  assert.equal((await api(page, 'document?id=' + doc.id)).body, text)
  assert.ok(await source.evaluate((el) => el.selectionStart === el.value.length && el.selectionEnd === el.value.length))
}

async function keyboard(page, doc, fallback) {
  const source = page.locator('.kb-source')
  await editor(page, 'edit').tap()
  await source.focus()
  // 高度断点会触发字号与内边距过渡，在相同的稳定布局下比较键盘前后尺寸。
  const settledBox = async () => {
    await page.waitForFunction(() =>
      document.getAnimations().every((animation) =>
        animation.playState !== 'running' || animation.effect?.getTiming().iterations === Infinity,
      ),
    )
    return source.boundingBox()
  }
  const initial = await settledBox()
  await source.evaluate((el) => el.setSelectionRange(el.value.length, el.value.length))
  for (const height of fallback ? [420, 740] : [380, 210, 740]) {
    if (fallback) await resize(page, 360, height)
    else {
      await source.evaluate((el, height) => {
        el.scrollTop = 0
        Object.defineProperty(visualViewport, 'height', { configurable: true, value: height })
        visualViewport.dispatchEvent(new Event('resize'))
      }, height)
    }
    await page.waitForFunction(
      ({ height, fallback }) => {
        const el = document.querySelector('.kb-source')
        const bar = document.querySelector('.kb-format')
        const fits = (node) => {
          const rect = node.getBoundingClientRect()
          return rect.height > 30 && rect.bottom <= height + 1 && rect.top >= -1
        }
        const keyboard = !!document.querySelector('.kb-keyboard')
        return (
          (fallback || keyboard === height < 740) &&
          fits(el) &&
          fits(bar) &&
          el.selectionEnd === el.value.length &&
          el.scrollHeight - el.clientHeight - el.scrollTop < 5
        )
      },
      { height, fallback },
    )
    await snapshot(page, (fallback ? 'fallback-' : 'keyboard-') + height)
  }
  assert.ok(Math.abs((await settledBox()).height - initial.height) < 2, '键盘收起后没有恢复初始尺寸')
  assert.equal(await source.inputValue(), doc.body)
}

async function photo(page, doc) {
  const source = page.locator('.kb-source')
  await editor(page, 'edit').tap()
  await source.fill('文字前后')
  await source.evaluate((el) => el.setSelectionRange(3, 3))
  const png = await page.evaluate(() => {
    const canvas = document.createElement('canvas')
    canvas.width = canvas.height = 48
    return canvas.toDataURL().split(',')[1]
  })
  const [picker] = await Promise.all([page.waitForEvent('filechooser'), page.locator('[data-upload=image]').tap()])
  const [upload] = await Promise.all([
    posted(page, 'attachments/upload'),
    picker.setFiles([{ name: '测试.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64') }]),
  ])
  assert.equal(upload.status(), 200)
  const text = '文字前\n![测试.png](' + (await upload.json()).path + ')\n后'
  await page.waitForFunction((text) => document.querySelector('.kb-source').value === text, text)
  assert.equal(await source.evaluate((el) => el.selectionEnd), text.length - 1)
  await page.locator('.kb-save-state').filter({ hasText: '已保存' }).waitFor()
  assert.equal((await api(page, 'document?id=' + doc.id)).body, text)
  await editor(page, 'read').tap()
  await page.locator('.kb-photo img').tap()
  await page.locator('.kb-gallery img:visible').waitFor()
  await page.goBack()
  await hidden(page.locator('.kb-gallery'))
  await page.locator('.kb-reader[data-mode=read] .kb-photo img').waitFor()
  assert.ok(page.url().endsWith('/' + doc.id))
}

async function directory(page, doc) {
  const node = page.locator('.kb-node[data-id="' + doc.id + '"]')
  await kb(page, 'drawer').tap()
  await node.locator('[data-kb=more]').tap()
  const [favorite] = await Promise.all([posted(page, 'favorites/set'), kb(page, 'favorite-node').tap()])
  assert.equal(favorite.status(), 200)
  assert.equal(favorite.request().postDataJSON().id, doc.id)
  await hidden(page.locator('dialog[open]'))
  if (!(await node.isVisible())) await kb(page, 'drawer').tap()
  await node.locator('[data-kb=more]').tap()
  await kb(page, 'copy-node').tap()
  await page.locator('dialog input[name=title]').fill('目录内的文档副本')
  const [copied] = await Promise.all([posted(page, 'nodes/copy'), page.locator('dialog button[type=submit]').tap()])
  assert.equal(copied.status(), 200)
  await hidden(page.locator('dialog[open]'))
  if (!(await node.isVisible())) await kb(page, 'drawer').tap()
  const copy = page.locator('.kb-node').filter({ hasText: '目录内的文档副本' })
  await copy.waitFor()
  const copyId = await copy.getAttribute('data-id')
  assert.notEqual(copyId, doc.id)
  const saved = await api(page, 'document?id=' + copyId)
  assert.equal(saved.body, doc.body)
  assert.equal(saved.parentId, doc.parentId)
}

async function main() {
  console.log('移动专项测试目录', dir)
  const binary = process.argv[2] || path.join(dir, process.platform === 'win32' ? 'daybook.exe' : 'daybook')
  if (!process.argv[2]) execFileSync('go', ['build', '-o', binary, '.'], { cwd: root, windowsHide: true })
  origin = await start(binary, ['-data', dir])
  if (process.argv[3])
    origin = await start(process.argv[3], ['-api-port', new URL(origin).port, '-dir', path.join(root, 'frontend')])
  browser = await chromium.launch(process.platform === 'win32' ? { channel: 'msedge' } : {})
  const failures = []
  for (const test of [
    reading,
    back,
    editing,
    keyboard,
    async function fallback(page, doc) {
      await keyboard(page, doc, true)
    },
    photo,
    directory,
  ]) {
    const page = await browser.newPage({ viewport: small, isMobile: true, hasTouch: true, colorScheme: 'light' })
    page.setDefaultTimeout(8000)
    page.on('pageerror', (error) => failures.push(test.name + ' ' + error.message))
    page.on('response', (r) => {
      if (r.status() >= 400) failures.push(test.name + ' ' + r.status() + ' ' + r.url())
    })
    try {
      if (test.name === 'fallback')
        await page.addInitScript(() => Object.defineProperty(window, 'visualViewport', { value: undefined }))
      await test(page, await fixture(page, test.name))
      console.log(test.name, '通过')
    } catch (error) {
      failures.push(test.name + ' ' + error.stack)
      await snapshot(page, 'failed-' + test.name).catch(() => {})
    } finally {
      await page.close()
    }
  }
  assert.deepEqual(failures, [])
  console.log('桌面浏览器触摸模拟通过，Android 浏览器及 WebView 真机仍需验证')
}
process.once('exit', stop)
main()
  .catch((e) => {
    console.error(e)
    process.exitCode = 1
  })
  .finally(async () => {
    stop()
    await browser?.close()
  })

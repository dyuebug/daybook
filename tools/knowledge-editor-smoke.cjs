// 由 knowledge-smoke.cjs 调用，复用隔离数据库和本地服务。浏览器模拟不能替代 Android 真机输入法测试。
const assert = require('node:assert/strict')
const action = (page, name) => page.locator('[data-editor="' + name + '"]:visible').first()
const headers = { 'X-Daybook': '1' }
const code = 'const note = "日序"'
const markdown = [
  '# 准备',
  '检查 **配置**，然后[转到结尾](#结尾)。',
  '~~~js\n' + code + '\n~~~',
  '| 名称 | 类型 | 验收状态 | 记录日期 | 复核结果 |\n| --- | --- | --- | --- | --- |\n| 日序 | 笔记 | 已归档 | 2026-12-25 | 已完成检查 |',
  '- [x] 已准备\n- [ ] 再检查',
  '## 步骤',
  '逐条检查。\n\n'.repeat(22),
  '## 步骤',
  '[网站](https://example.invalid/) [不安全](javascript:alert)',
  '![远程](https://example.invalid/image.png)',
  '![本地图](/landscape.svg)',
  '<script>不可执行</script><img src=x onerror="不可执行"><iframe src="about:blank"></iframe>',
  '# 结尾',
  '验收完成。\n\n'.repeat(20),
].join('\n\n')

async function shortcuts(page, source) {
  await source.fill('正文')
  await page.keyboard.press('Control+a')
  await page.keyboard.press('Control+b')
  assert.equal(await source.inputValue(), '**正文**')
  await page.keyboard.press('Control+z')
  assert.equal(await source.inputValue(), '正文')
  await page.keyboard.press('Control+y')
  assert.equal(await source.inputValue(), '**正文**')
  for (const [key, pattern] of [
    ['i', /^([*_])正文\1$/],
    ['k', /^\[正文\]\(.*\)$/],
  ]) {
    await source.fill('正文')
    await page.keyboard.press('Control+a')
    await page.keyboard.press('Control+' + key)
    assert.match(await source.inputValue(), pattern)
    assert.equal(await page.locator('dialog[open]').count(), 0)
  }
  await source.fill('甲\n乙')
  await page.keyboard.press('Control+a')
  await page.keyboard.press('Tab')
  assert.match(await source.inputValue(), /^[ \t]+甲\n[ \t]+乙$/)
  await page.keyboard.press('Shift+Tab')
  assert.equal(await source.inputValue(), '甲\n乙')
}

async function renderChecks(page) {
  const body = page.locator('.kb-body')
  await body.locator('strong').filter({ hasText: '配置' }).waitFor()
  assert.equal(await body.locator('table tbody tr').count(), 1)
  assert.equal(await body.locator('input[type=checkbox]:disabled').count(), 2)
  assert.equal(await body.locator('script,iframe,[onerror],a[href^="javascript:" i]').count(), 0)
  assert.equal(await body.locator('img').count(), 1)
  assert.equal(await body.locator('img').getAttribute('src'), new URL(page.url()).origin + '/landscape.svg')
  assert.equal(await body.locator('a[href="https://example.invalid/"]').count(), 1)
  assert.ok(await body.locator('pre code span').count())
  const ids = await body.locator('h1,h2').evaluateAll((nodes) => nodes.map((n) => n.id))
  assert.ok(ids.every(Boolean))
  assert.equal(new Set(ids).size, 4)
  // 只接收测试页的复制结果，避免覆盖用户系统剪贴板。
  await page.evaluate(() => {
    Object.defineProperty(navigator, 'clipboard', {
      value: {
        writeText: async (text) => {
          document.body.dataset.copied = text
        },
      },
    })
  })
  await body.locator('button').filter({ hasText: '复制' }).first().click()
  assert.equal((await page.locator('body').getAttribute('data-copied')).trimEnd(), code)
}

async function reading(page, snapshot) {
  const preview = page.locator('.kb-preview')
  const outline = page.locator('.kb-outline button')
  await outline.last().waitFor()
  assert.equal(await outline.count(), 4)
  const url = page.url()
  await page.locator('.kb-body a').filter({ hasText: '转到结尾' }).click()
  await page.waitForFunction(() => document.querySelector('.kb-preview').scrollTop > 500)
  assert.equal(page.url(), url)
  await page.locator('.kb-outline button[aria-current]').filter({ hasText: '结尾' }).waitFor()
  await outline.first().click()
  await page.waitForFunction(() => document.querySelector('.kb-preview').scrollTop < 350)
  const width = (await preview.boundingBox()).width
  await action(page, 'fullscreen').click()
  assert.ok((await preview.boundingBox()).width > width)
  await snapshot(page, 'editor-fullscreen')
  await page.keyboard.press('Escape')
  assert.equal((await preview.boundingBox()).width, width)
  await preview.evaluate((el) => {
    el.scrollTop = el.scrollHeight - el.clientHeight
  })
  await page.locator('.kb-outline button[aria-current]').filter({ hasText: '结尾' }).waitFor()
  await page.reload()
  await page.waitForFunction(() => document.querySelector('.kb-preview')?.scrollTop > 500)
}

async function saveAfterComposition(page, source, waitWrite) {
  const save = action(page, 'save')
  assert.ok(await save.isDisabled())
  await source.focus()
  await source.evaluate((el) => {
    el.dispatchEvent(new CompositionEvent('compositionstart', { bubbles: true }))
    el.value = '组词确认'
    el.dispatchEvent(new InputEvent('input', { bubbles: true, isComposing: true }))
  })
  assert.ok(await save.isDisabled())
  await source.evaluate((el) => el.dispatchEvent(new CompositionEvent('compositionend', { bubbles: true })))
  assert.ok(await save.isEnabled())
  const [response] = await Promise.all([waitWrite(page, 'documents/save'), save.tap()])
  assert.equal(response.status(), 200)
  assert.equal((await response.json()).body, '组词确认')
  await page.locator('.kb-save-state').filter({ hasText: '已保存' }).waitFor()
}

async function touchEditing(page, source, snapshot) {
  assert.equal(await action(page, 'split').isVisible(), false)
  assert.equal(await action(page, 'outline').isVisible(), false)
  assert.equal(await page.locator('.kb-preview').isVisible(), false)
  await source.fill('中文输入')
  await source.evaluate((el) => {
    el.dataset.original = 'yes'
    el.setSelectionRange(0, 2)
    el.dispatchEvent(new CompositionEvent('compositionstart', { bubbles: true }))
    el.dispatchEvent(new InputEvent('input', { isComposing: true, bubbles: true }))
    el.dispatchEvent(new KeyboardEvent('keydown', { key: 'b', ctrlKey: true, bubbles: true, isComposing: true }))
  })
  assert.equal(await source.inputValue(), '中文输入')
  await source.evaluate((el) => el.dispatchEvent(new CompositionEvent('compositionend', { bubbles: true })))
  await page.locator('.kb-format [data-format=bold]').tap()
  assert.equal(await source.inputValue(), '**中文**输入')
  await snapshot(page, 'editor-mobile')
  for (const [width, height] of [
    [740, 360],
    [360, 420],
    [360, 740],
  ]) {
    await page.setViewportSize({ width, height })
    await snapshot(page, 'editor-touch-' + width + '-' + height)
    assert.equal(await source.getAttribute('data-original'), 'yes')
    assert.equal(await source.inputValue(), '**中文**输入')
    const box = await source.boundingBox()
    assert.ok(box.height > 40 && box.y + box.height <= height + 1)
    assert.ok(await page.locator('[data-kb=drawer]').isVisible())
  }
  // 只模拟 visualViewport 的尺寸变化，Edge 没有实际唤起 Android 键盘。
  await source.fill('测试中文长文末尾的光标\n'.repeat(80) + '最后一行')
  await source.evaluate((el) => {
    el.focus()
    el.setSelectionRange(el.value.length, el.value.length)
  })
  for (const height of [360, 192]) {
    await source.evaluate((el, h) => {
      el.scrollTop = 0
      Object.defineProperty(visualViewport, 'height', { configurable: true, value: h })
      visualViewport.dispatchEvent(new Event('resize'))
    }, height)
    await page.waitForFunction((height) => {
      const el = document.querySelector('.kb-source')
      return el.getBoundingClientRect().bottom <= height + 1 && el.scrollHeight - el.clientHeight - el.scrollTop < 4
    }, height)
    assert.ok(await source.evaluate((el) => el.selectionEnd === el.value.length && el.clientHeight > 40))
    await snapshot(page, 'editor-viewport-' + height)
  }
  await page.evaluate(() => {
    delete visualViewport.height
    visualViewport.dispatchEvent(new Event('resize'))
  })
  await page.locator('.kb-keyboard').waitFor({ state: 'detached' })
}

async function protectDraft(page, url, saved, { waitWrite, failures }) {
  const source = page.locator('.kb-source')
  await action(page, 'edit').click()
  await source.fill('未保存的本地修改')
  const leave = (dialog) => dialog.dismiss()
  page.on('dialog', leave)
  await page.locator('#side [data-act="go:home"]').click()
  await page.waitForURL('**/#knowledge/' + saved.bookId + '/' + saved.id)
  page.off('dialog', leave)
  assert.equal(await source.inputValue(), '未保存的本地修改')
  const remote = { id: saved.id, revision: saved.revision, title: saved.title, body: '另一端更新后的正文' }
  const update = await page.request.post(url + 'documents/save', { headers, data: remote })
  assert.equal(update.status(), 200)
  const [conflict] = await Promise.all([waitWrite(page, 'documents/save'), action(page, 'save').click()])
  assert.equal(conflict.status(), 409)
  await page.locator('.kb-warning').filter({ hasText: '版本冲突' }).waitFor()
  assert.equal((await conflict.json()).code, 'REVISION_CONFLICT')
  assert.deepEqual(failures.splice(0), ['409 ' + url + 'documents/save'])
  const stored = await page.request.get(url + 'document?id=' + saved.id, { headers })
  assert.equal((await stored.json()).body, remote.body)
  assert.equal(await source.inputValue(), '未保存的本地修改')
}

async function saveChecks(page, origin, bookId, waitWrite) {
  const endpoint = origin + '/api/knowledge/documents/'
  const body = '第一行\r\n第二行\r\n'
  const doc = await (
    await page.request.post(endpoint + 'create', {
      headers,
      data: { title: '历史文档', bookId, body },
    })
  ).json()
  await page.goto(origin + '/#knowledge/' + bookId + '/' + doc.id)
  await action(page, 'edit').click()
  const source = page.locator('.kb-source')
  const title = page.locator('.kb-doc-title')
  await title.fill('仅修改标题')
  await page.route(
    endpoint + 'save',
    async (route) => {
      await source.fill('新一行\n仍在输入')
      await route.continue()
    },
    { times: 1 },
  )
  const [first] = await Promise.all([waitWrite(page, 'documents/save'), action(page, 'save').click()])
  assert.equal((await first.json()).body, body)
  await page.locator('.kb-save-state').filter({ hasText: '未保存' }).waitFor()
  assert.equal(await source.inputValue(), '新一行\n仍在输入')
  await page.route(endpoint + 'save', (route) => route.abort(), { times: 1 })
  await action(page, 'save').click()
  await page.locator('.kb-warning').filter({ hasText: '连接失败' }).waitFor()
  assert.equal(await source.inputValue(), '新一行\n仍在输入')
  const [second] = await Promise.all([waitWrite(page, 'documents/save'), action(page, 'save').click()])
  assert.equal((await second.json()).body, '新一行\r\n仍在输入')
  await page.locator('.kb-save-state').filter({ hasText: '已保存' }).waitFor()
  await page.locator('#side [data-act="go:home"]').click()
  await page.locator('#quick').waitFor()
  await page.keyboard.press('Control+k')
  await page.locator('#modal[open]').waitFor()
  await page.keyboard.press('Escape')
  await page.locator('#modal[open]').waitFor({ state: 'hidden' })
}

async function editorSmoke(page, options) {
  const { origin, bookId, mobile, snapshot, waitWrite } = options
  const url = origin + '/api/knowledge/'
  if (!mobile) await saveChecks(page, origin, bookId, waitWrite)
  const created = await page.request.post(url + 'documents/create', {
    headers,
    data: { bookId, title: '新文档', body: '已有正文' },
  })
  assert.equal(created.status(), 200)
  const doc = await created.json()
  const external = []
  await page.route(/^https?:\/\//, (route) => {
    const request = route.request().url()
    if (new URL(request).origin === origin) return route.continue()
    external.push(request)
    return route.abort()
  })
  await page.goto(origin + '/#knowledge/' + bookId + '/' + doc.id)
  await page.locator('.kb-body').filter({ hasText: '已有正文' }).waitFor()
  if (mobile) await page.locator('[data-kb=theme]').tap()
  await action(page, 'edit').click()
  const source = page.locator('.kb-source')
  assert.equal(await source.inputValue(), '已有正文')
  if (mobile) await saveAfterComposition(page, source, waitWrite)
  const title = mobile ? '手机记录' : '本地环境验收'
  await page.locator('.kb-doc-title').fill(title)
  if (mobile) await touchEditing(page, source, snapshot)
  else await shortcuts(page, source)
  await source.fill(markdown)
  if (!mobile) {
    await action(page, 'split').click()
    await source.evaluate((el) => {
      el.focus()
      el.dataset.original = 'yes'
      el.setSelectionRange(2, 4)
      el.scrollTop = 0
    })
    await page.keyboard.press('Control+b')
    await page.locator('.kb-body h1 strong').waitFor()
    assert.equal(await source.getAttribute('data-original'), 'yes')
    assert.ok(await source.evaluate((el) => document.activeElement === el && el.selectionEnd < 12))
    await snapshot(page, 'editor-split')
    await page.keyboard.press('Control+z')
    assert.equal(await source.inputValue(), markdown)
  }
  await action(page, 'preview').click()
  await page.locator('.kb-body strong').filter({ hasText: '配置' }).waitFor()
  assert.equal(await source.isVisible(), false)
  await snapshot(page, mobile ? 'editor-preview-mobile' : 'editor-preview')
  await action(page, 'edit').click()
  assert.equal(await source.inputValue(), markdown)
  await source.focus()
  const [response] = await Promise.all([
    waitWrite(page, 'documents/save'),
    mobile ? action(page, 'save').tap() : page.keyboard.press('Control+s'),
  ])
  assert.equal(response.status(), 200)
  const saved = await response.json()
  assert.equal(saved.title, title)
  assert.equal(saved.body, markdown)
  assert.ok(saved.revision > doc.revision)
  const stored = await page.request.get(url + 'document?id=' + doc.id, { headers })
  assert.equal((await stored.json()).body, markdown)
  await action(page, 'read').click()
  await page.locator('.kb-title h2').filter({ hasText: title }).waitFor()
  await renderChecks(page)
  await snapshot(page, mobile ? 'editor-reader-mobile' : 'editor-reader')
  if (!mobile) {
    await page.locator('.kb-node[aria-current]').filter({ hasText: title }).waitFor()
    await reading(page, snapshot)
    await protectDraft(page, url, saved, options)
  } else {
    assert.ok(
      await page.locator('.kb-table-scroll').evaluate((el) => {
        el.scrollLeft = 64
        return el.scrollLeft > 0 && el.closest('.kb-preview').scrollLeft === 0
      }),
    )
    const img = page.locator('.kb-body img')
    await img.scrollIntoViewIfNeeded()
    await page.waitForFunction(() => document.querySelector('.kb-body img')?.naturalWidth > 0)
    assert.ok((await img.boundingBox()).width <= 360)
    await action(page, 'outline').tap()
    await page.locator('.kb-section-list button').last().tap()
    await page.waitForFunction(() => document.querySelector('.kb-preview').scrollTop > 500)
    await action(page, 'outline').tap()
    await page.keyboard.press('Escape')
    await page.locator('.kb dialog[open]').waitFor({ state: 'hidden' })
  }
  assert.deepEqual(external, [])
}

module.exports = { editorSmoke }

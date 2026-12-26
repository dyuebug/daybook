// 由 knowledge-smoke.cjs --acceptance 启动空库，使用同源请求复读服务端结果。
const assert = require('node:assert/strict')

module.exports = async function acceptance(page, { origin, submit, node }) {
  const base = origin + '/api/knowledge/'
  const headers = { 'X-Daybook': '1' }
  async function api(path, data) {
    const res = data
      ? await page.request.post(base + path, { data, headers })
      : await page.request.get(base + path, { headers })
    assert.equal(res.status(), 200, path)
    return res.json()
  }

  await page.goto(origin + '/#knowledge')
  const book = await submit(page, 'new-book', 'name', '验收手册', 'books/save')
  await page.locator('.kb-intro').waitFor()
  const folder = await submit(page, 'new-folder', 'title', '发布检查', 'folders/create')
  await node(page, folder.title).click({ button: 'right' })
  const doc = await submit(page, 'new-doc', 'title', '中文配图', 'documents/create')
  assert.equal(doc.parentId, folder.id)
  await page.locator('[data-editor=edit]').click()
  const source = page.locator('.kb-source')
  const text = '## 安装\n\n保留 **原始正文** 与链接。'
  await source.fill(text)
  await source.press('Control+End')
  const png = Buffer.from(
    await page.evaluate(() => {
      const canvas = document.createElement('canvas')
      canvas.width = canvas.height = 3
      return canvas.toDataURL().split(',')[1]
    }),
    'base64',
  )
  const save = page.waitForResponse(
    (r) => r.url() === base + 'documents/save' && r.request().postDataJSON().body.includes('assets/'),
  )
  await page.locator('[data-picker=image]').setInputFiles({ name: '安装图.png', mimeType: 'image/png', buffer: png })
  await page.waitForFunction(() => document.querySelector('.kb-source').value.includes('assets/'))
  const body = await source.inputValue()
  assert.ok(body.startsWith(text))
  const [, id] = body.match(/!\[安装图\.png\]\(assets\/(\w+)\.png\)/)
  const response = await save
  assert.equal(response.status(), 200)
  assert.equal(response.request().postDataJSON().auto, true)
  await page.locator('[data-editor=read]').click()
  await page.locator('[data-personal=tags]').click()
  await page.locator('[data-tag=query]').fill('待发布')
  await page.locator('[data-tag=create]').click()
  await page.locator('.kb-tag-row [aria-pressed=true]').waitFor()
  await page.locator('.kb-discovery footer [data-kb=cancel]').click()
  await page.reload()
  await page.locator('.kb-body strong').filter({ hasText: '原始正文' }).waitFor()
  await page.locator('[data-kb=shelf]').first().click()
  await page.locator('.kb-shelf-entry').filter({ hasText: book.name }).click()
  await node(page, doc.title).locator('[data-kb=select]').click()
  await page.waitForFunction(() => document.querySelector('.kb-photo img')?.naturalWidth === 3)
  await page.locator('[data-personal=tag]').filter({ hasText: '待发布' }).waitFor()
  const current = await api('document?id=' + doc.id)
  assert.equal(current.body, body)
  assert.equal(current.parentId, folder.id)
  const image = await page.request.get(base + 'attachments/file?id=' + id, { headers })
  assert.equal(image.status(), 200)
  assert.deepEqual(await image.body(), png)
  console.log('流程一通过，自动保存、标签、刷新、目录重开、图片与原文一致')

  await page.locator('[data-kb=cache]:visible').first().click()
  await page.locator('.kb-local-dialog [name=images]').check()
  await page.locator('[data-local=pin]').click()
  await page.locator('.kb-local-dialog').waitFor({ state: 'hidden' })
  let sync
  await page.context().setOffline(true)
  try {
    await page.locator('[data-kb=refresh]:visible').first().click()
    await page.waitForFunction(() => document.querySelector('.kb-cached .kb-photo img')?.naturalWidth === 3)
    await page.locator('.kb-cached .kb-body strong').filter({ hasText: '原始正文' }).waitFor()
    await page.locator('[data-editor=edit]').click()
    await page.locator('.kb-source').fill(body + '\n离线待处理')
    await page.locator('.kb-save-state').filter({ hasText: '保存失败' }).waitFor()
    page.once('dialog', (dialog) => dialog.accept())
    await page.locator('[data-kb=offline]:visible').first().click()
    await page.locator('[data-local=inspect]').waitFor()
    page.once('dialog', (dialog) => dialog.accept())
    await page.locator('[data-local=clear]').click()
    await page.locator('[data-local=clear]').waitFor({ state: 'detached' })
    await page.locator('[data-local=inspect]').click()
    await page.locator('.kb-local-dialog pre').filter({ hasText: '离线待处理' }).waitFor()
    await page.keyboard.press('Escape')
    await page.locator('.kb-local-dialog').waitFor({ state: 'hidden' })
    sync = page.waitForResponse(base + 'documents/save')
  } finally {
    await page.context().setOffline(false)
  }
  assert.equal((await sync).status(), 200)
  assert.equal((await api('document?id=' + doc.id)).body, body + '\n离线待处理')
  await page.locator('[data-local=inspect]').waitFor({ state: 'detached' })
  console.log('离线图片及正文、清空阅读缓存后保留草稿、无冲突自动同步通过')

  const bookId = book.id
  const index = await api('documents/create', { bookId, title: '索引' })
  const target = await api('documents/create', { bookId, title: '操作手册', body: '[[索引]]' })
  await api('documents/save', {
    id: index.id,
    revision: index.revision,
    title: index.title,
    body: '[[id:' + target.id + '|手册]]',
  })
  const refs = (id) => api('links?id=' + id)
  const change = ({ id, revision }) => ({ id, revision })
  async function linked(title, path) {
    const a = await refs(index.id)
    const b = await refs(target.id)
    for (const [panel, other] of [
      [a, target],
      [b, index],
    ]) {
      assert.deepEqual(
        panel.outgoing.map((r) => r.id),
        [other.id],
      )
      assert.deepEqual(
        panel.incoming.map((r) => r.id),
        [other.id],
      )
      assert.equal(panel.outgoing[0].broken, false)
    }
    assert.equal(a.outgoing[0].title, title)
    assert.equal(a.outgoing[0].path, path)
  }
  await linked(target.title, '')
  const renamed = await api('nodes/rename', { ...change(target), title: '新手册' })
  await linked(renamed.title, '')
  const moved = await api('nodes/move', { ...change(renamed), bookId, parentId: folder.id })
  await linked(renamed.title, folder.title)
  const deleted = await api('nodes/delete', change(moved))
  const hidden = await refs(index.id)
  assert.equal(hidden.outgoing[0].broken, true)
  assert.equal(hidden.incoming.length, 0)
  await api('nodes/restore', change(deleted))
  await linked(renamed.title, folder.title)
  const report = await api('integrity?checksum=1')
  assert.equal(report.checksum, true)
  assert.equal(report.documents, 3)
  assert.equal(report.attachments, 1)
  assert.deepEqual([report.errors, report.warnings], [0, 0], JSON.stringify(report.items))
  console.log('流程二通过，双链改名、移动、删除、恢复及 SHA-256 检查通过')
}

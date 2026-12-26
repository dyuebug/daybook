const assert = require('node:assert/strict')

// 由 knowledge-smoke 提供隔离服务。两个终端场景使用不同名称，同一库内可重复运行。
async function importSmoke(page, { origin, bookId, mobile, snapshot, waitWrite }) {
  const prefix = mobile ? '手机' : 'PC'
  const title = prefix + '导入记录'
  const name = title + '.md'
  const other = prefix + '导入参考'
  const get = (q) => page.locator('.kb-import ' + q)
  const file = (name, content) => ({ name, mimeType: 'text/plain', buffer: Buffer.from(content) })
  const preview = async () => {
    const [response] = await Promise.all([waitWrite(page, 'import/preview'), get('[data-import=preview]').click()])
    assert.equal(response.status(), 200)
    await get('[data-import=apply]').waitFor()
    return response.json()
  }
  const apply = async () => {
    page.once('dialog', (d) => d.accept())
    const [response] = await Promise.all([waitWrite(page, 'import/apply'), get('[data-import=apply]').click()])
    assert.equal(response.status(), 200)
    await get('[data-import=done]').waitFor()
    return response.json()
  }
  await page.goto(origin + '/#knowledge')
  await page.locator('[data-kb=import]').click()
  await get('[name=bookId]').selectOption(bookId)
  await get('[name=parentId]:enabled').waitFor()
  await get('[data-import=files]').setInputFiles([
    file(name, '[参考](' + other + '.txt)\n\n首版'),
    file(other + '.txt', '片段'),
  ])
  const initial = await preview()
  assert.equal(initial.documents, 2)
  await snapshot(page, 'import-preview-' + prefix)
  const result = await apply()
  const id = result.items[0].target
  const read = async () => {
    const response = await page.request.get(origin + '/api/knowledge/document?id=' + id, {
      headers: { 'X-Daybook': '1' },
    })
    assert.equal(response.status(), 200)
    return response.json()
  }
  assert.ok((await read()).body.includes('[[id:' + result.items[1].target + '|参考]]'))
  await get('[data-import=files]').setInputFiles(file(name, '更新后的内容'))
  await get('[name=strategy]').selectOption('overwrite')
  const match = await preview()
  assert.equal(match.overwrite, 1)
  await snapshot(page, 'import-overwrite-' + prefix)
  page.once('dialog', (d) => d.dismiss())
  await get('[data-import=apply]').click()
  assert.ok((await read()).body.includes('首版'))
  const updated = await apply()
  assert.equal(updated.items[0].target, id)
  assert.equal((await read()).body, '更新后的内容')
  await get('[data-import=done]').click()
  await page.waitForURL('**/#knowledge/' + bookId)
}
module.exports = { importSmoke }

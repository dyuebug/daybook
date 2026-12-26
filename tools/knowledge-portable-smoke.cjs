const assert = require('node:assert/strict')
const fs = require('node:fs')

// 复用已有的隔离库。只读目录和下载文件，不改写文档或影响后续回收站与恢复测试。
async function portableSmoke(page, { origin, bookId, mobile, snapshot }) {
  const view = mobile ? 'mobile' : 'desktop'
  const response = await page.request.get(
    origin + '/api/knowledge/portable/tree?bookId=' + encodeURIComponent(bookId),
    {
      headers: { 'X-Daybook': '1' },
    },
  )
  assert.equal(response.status(), 200)
  const nodes = await response.json()
  const docs = nodes.filter((n) => n.kind === 'document')
  assert.ok(docs.length >= 2 && nodes.some((n) => n.kind === 'folder'))
  assert.ok(nodes.every((n) => !Object.hasOwn(n, 'body')))
  const doc = docs.find((n) => /^[\u4e00-\u9fff]+$/.test(n.title)) || docs[0]
  const panel = page.locator('.kb-portable')
  const find = (name) => panel.locator('[name=' + name + ']')
  const submit = panel.locator('[data-portable=save]')
  const save = async (expectedName, raw = false) => {
    const [file] = await Promise.all([page.waitForEvent('download'), submit.click()])
    if (expectedName) assert.equal(file.suggestedFilename(), expectedName)
    const data = fs.readFileSync(await file.path())
    if (raw) assert.ok(data.toString('utf8').startsWith('# '))
    else {
      assert.equal(data.subarray(0, 2).toString(), 'PK')
      assert.ok(data.includes(Buffer.from('manifest.json')))
    }
    await panel.locator('output').filter({ hasText: '已生成文件' }).waitFor()
  }

  await page.goto(origin + '/#knowledge/export/' + doc.id)
  await panel.locator('[data-portable=save]:enabled').waitFor()
  assert.equal(await find('scope').inputValue(), 'markdown')
  assert.equal(await find('target').inputValue(), doc.id)
  await snapshot(page, 'markdown-' + view)
  await save(null, true)
  await find('scope').selectOption('single')
  await find('meta').uncheck()
  await save()
  await find('scope').selectOption('folder')
  await save()
  await find('scope').selectOption('selected')
  await find('keyword').fill(doc.title)
  await panel.locator('[data-select=visible]').click()
  await find('keyword').fill('')
  if ((await panel.locator('li input:checked').count()) < 2)
    await panel.locator('li input:not(:checked)').first().check()
  await find('personal').check()
  assert.ok((await panel.locator('li input:checked').count()) >= 2)
  await snapshot(page, 'portable-selected-' + view)
  await save('所选文档.zip')
  await panel.locator('[data-select=none]').click()
  assert.ok(await submit.isDisabled())
  await find('scope').selectOption('book')
  await save()
  await find('scope').selectOption('all')
  await save('全部知识库.zip')
  await panel.locator('[data-kb=shelf]').click()
  await page.locator('[data-kb=export]').first().click()
  await panel.waitFor()
}
module.exports = { portableSmoke }

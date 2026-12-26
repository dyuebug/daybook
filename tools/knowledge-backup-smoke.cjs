const assert = require('node:assert/strict')
const fs = require('node:fs')

// 调用方对每个设备分配独立临时数据目录，恢复不会改变其他测试的实例代号。
async function backupSmoke(page, { origin, mobile, snapshot, waitWrite }) {
  const label = mobile ? '手机' : '桌面'
  const url = origin + '/api/knowledge/'
  const get = (s) => page.locator(s)
  const click = (key) =>
    get('[data-backup="' + key + '"]')
      .first()
      .click()
  const headers = { 'X-Daybook': '1' }
  const create = async (name) => {
    const r = await page.request.post(url + 'books/save', { headers, data: { name } })
    assert.equal(r.status(), 200)
    return r.json()
  }
  const book = await create('备份样例')
  const upload = await page.request.post(url + 'attachments/upload', {
    headers,
    multipart: { file: { name: '附件.txt', mimeType: 'text/plain', buffer: Buffer.from('附件内容') } },
  })
  assert.equal(upload.status(), 200)
  const original = await page.request.post(url + 'documents/create', {
    headers,
    data: { bookId: book.id, title: '原始文档', body: '[附件](' + (await upload.json()).path + ')' },
  })
  assert.equal(original.status(), 200)
  const doc = await original.json()
  await page.goto(origin + '/#knowledge')
  await get('[data-kb=backups]').click()
  await get('.kb-backups [name=note]').fill(label + '迁移测试')
  await click('create')
  await get('.kb-backups li')
    .filter({ hasText: label + '迁移测试' })
    .waitFor()
  await get('[name=keep]').fill('3')
  await click('policy')
  await get('.kb-backups output').filter({ hasText: '计划已保存' }).waitFor()
  assert.ok((await get('[name=keep]').boundingBox()).width >= 68)
  await snapshot(page, 'backup-policy-' + label)
  await get('.kb-backups h2').scrollIntoViewIfNeeded()
  await snapshot(page, 'backup-' + label)
  const [download] = await Promise.all([page.waitForEvent('download'), click('download')])
  const buffer = fs.readFileSync(await download.path())
  assert.equal(buffer.subarray(0, 2).toString(), 'PK')
  await click('preview')
  await get('.kb-bk-preview input').waitFor()
  assert.equal(await get('[data-backup=restore]').isDisabled(), true)
  await get('.kb-bk-preview [data-kb=cancel]').first().click()
  await get('.kb-bk-preview').waitFor({ state: 'detached' })
  await create('恢复后应消失')
  await page.evaluate(async (scope) => {
    const { draftStore } = await import('/pages/knowledge/drafts.js')
    for (const instanceId of [scope.instanceId, 'other']) {
      const store = draftStore({ ...scope, instanceId }, (message) => {
        throw new Error(message)
      })
      await store.put({ title: '未同步', body: '仅浏览器保存', revision: scope.revision })
    }
  }, doc)
  await get('.kb-backups [type=file]').setInputFiles({ name: '备份.zip', mimeType: 'application/zip', buffer })
  const [drafts] = await Promise.all([page.waitForEvent('download'), click('drafts')])
  const rows = JSON.parse(fs.readFileSync(await drafts.path(), 'utf8'))
  assert.equal(rows.length, 1)
  assert.equal(rows[0].instanceId, doc.instanceId)
  await get('.kb-bk-preview input').fill('恢复知识库')
  assert.equal(
    await get('.kb-bk-preview tbody tr')
      .first()
      .innerText()
      .then((s) => s.replace(/\s/g, '')),
    '知识库21',
  )
  await snapshot(page, 'restore-' + label)
  const [applied] = await Promise.all([waitWrite(page, 'backups/restore'), click('restore')])
  assert.equal(applied.status(), 200)
  await get('.kb-backups output').filter({ hasText: '知识库已恢复' }).waitFor()
  await get('.kb-backups li').filter({ hasText: '恢复前自动保护' }).waitFor()
  assert.equal(
    await page.evaluate(async (scope) => {
      const { instanceDrafts } = await import('/pages/knowledge/drafts.js')
      return (await instanceDrafts(scope)).length
    }, doc),
    1,
  )
  const list = await page.request.get(url + 'books', { headers })
  assert.equal((await list.json()).length, 1)
  const stale = await page.request.post(url + 'books/save', {
    headers: { ...headers, 'X-KB-Instance': doc.instanceId },
    data: { name: '不应写入' },
  })
  assert.equal(stale.status(), 409)
  page.once('dialog', (d) => d.accept())
  await get('.kb-backups li')
    .filter({ hasText: label + '迁移测试' })
    .locator('[data-backup=delete]')
    .click()
  await get('.kb-backups output').filter({ hasText: '已删除' }).waitFor()
  assert.equal(await get('.kb-backups li').count(), 1)
  await page.goto(origin + '/#knowledge/' + book.id + '/' + doc.id)
  // 元数据就绪后卡片会用原始文件名替换 Markdown 链接文字。
  const card = get('.kb-body .kb-asset').filter({ hasText: '附件.txt' })
  const [file] = await Promise.all([page.waitForEvent('download'), card.locator('[data-file=download]').click()])
  assert.equal(fs.readFileSync(await file.path(), 'utf8'), '附件内容')
  await get('[data-editor=edit]').click()
  await get('.kb-source').fill('恢复后的编辑')
  await get('.kb-source').press('Control+s')
  await get('.kb-save-state').filter({ hasText: '已保存' }).waitFor()
}
module.exports = { backupSmoke }

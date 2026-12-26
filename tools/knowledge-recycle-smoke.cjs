const assert = require('node:assert/strict')

// 由 knowledge-smoke 启动隔离数据库。只恢复和删除本流程创建的项目，不清空其他用例的回收站。
async function recycleSmoke(page, { origin, mobile, snapshot }) {
  const prefix = (mobile ? '手机' : '电脑') + '回收验收'
  const el = (s) => page.locator(s)
  const button = (page, action) => page.locator('[data-kb="' + action + '"]:visible').first()
  const headers = { 'X-Daybook': '1' }
  const state = await page.request.get(origin + '/api/knowledge/books', { headers })
  const instance = state.headers()['x-kb-instance']
  if (instance) headers['X-KB-Instance'] = instance
  const post = async (name, data) => {
    const res = await page.request.post(origin + '/api/knowledge/' + name, { headers, data })
    assert.equal(res.status(), 200, name)
    return res.json()
  }
  const b = await post('books/save', { name: prefix + '资料库' })
  const other = await post('books/save', { name: prefix + '目标库' })
  const folder = await post('folders/create', { bookId: b.id, title: prefix + '项目目录' })
  const d = await post('documents/create', {
    bookId: b.id,
    parentId: folder.id,
    title: prefix + '阅读笔记',
    body: '独立恢复正文 <img src="zz"> 中文示例',
  })
  const bdoc = await post('documents/create', {
    bookId: b.id,
    parentId: folder.id,
    title: prefix + '随目录删除',
    body: '共享内容',
  })
  const n = await post('notes/save', { body: prefix + '临时想法' })
  await post('notes/delete', { id: n.id, revision: n.revision })
  await post('nodes/delete', { id: d.id, revision: d.revision })
  await post('nodes/delete', { id: folder.id, revision: folder.revision })
  await post('books/delete', { id: b.id, revision: b.revision })
  await page.goto(origin + '/#knowledge')

  await el('[data-kb=recycle]').first().click()

  const item = (title) => el('.kb-recycle li').filter({ hasText: title })
  const row = (title) => item(prefix + title)
  await row('临时想法').waitFor()
  await el('.kb-recycle .kb-bin-path').waitFor({ state: 'hidden' })
  await snapshot(page, 'recycle-' + prefix)
  await el('.kb-recycle li')
    .filter({ has: el('strong').getByText(prefix + '资料库', { exact: true }) })
    .locator('[data-bin=view]')
    .click()
  await el('[data-bin=up]').waitFor()
  await el('[data-bin=up]').click()
  await row('临时想法').waitFor()
  await row('临时想法').locator('[data-bin=view]').click()
  await el('.kb-bin-preview pre')
    .getByText(prefix + '临时想法')
    .waitFor()
  await button(page, 'cancel').click()
  await el('.kb-recycle input[type=search]').fill('独立恢复正文')
  await row('临时想法').waitFor({ state: 'detached' })
  await row('阅读笔记').locator('[data-bin=view]').click()
  await el('.kb-bin-preview pre').getByText('独立恢复正文').waitFor()
  assert.equal(await el('.kb-bin-preview img').count(), 0)
  await button(page, 'cancel').click()
  await row('阅读笔记').locator('[data-bin=choose]').click()
  await el('dialog [name=bookId]').selectOption(other.id)
  await el('dialog [type=submit]:enabled').waitFor()
  await snapshot(page, 'restore-' + prefix)
  await el('dialog [type=submit]').click()
  await row('阅读笔记').waitFor({ state: 'detached' })
  await el('.kb-recycle input[type=search]').fill('')
  await row('临时想法').waitFor()
  for (const title of ['临时想法', '项目目录', '资料库']) {
    await el('.kb-recycle li')
      .filter({ has: el('strong').getByText(prefix + title, { exact: true }) })
      .locator('input')
      .check()
  }
  await el('.kb-bin-bulk [data-bin=restore]').click()
  await el('dialog [type=submit]').click()
  await el('.kb dialog').waitFor({ state: 'hidden' })
  await el('.kb-recycle [role=status]').filter({ hasText: '正在读取' }).waitFor({ state: 'hidden' })
  await el('.kb-recycle li').filter({ hasText: prefix }).first().waitFor({ state: 'detached' })
  const restored = await page.request.get(origin + '/api/knowledge/document?id=' + d.id, { headers })
  assert.equal((await restored.json()).bookId, other.id)
  const sibling = await page.request.get(origin + '/api/knowledge/document?id=' + bdoc.id, { headers })
  assert.equal((await sibling.json()).parentId, folder.id)
  const n2 = await post('notes/save', { body: prefix + '打算删除' })
  await post('notes/delete', { id: n2.id, revision: n2.revision })
  await button(page, 'refresh').click()
  await row('打算删除').locator('[data-bin=purge]').click()
  await el('dialog [name=confirm]').fill('永久删除')
  await snapshot(page, 'purge-' + prefix)
  page.once('dialog', (d) => d.dismiss())
  await el('dialog [type=submit]').click()
  await button(page, 'cancel').click()
  await el('.kb dialog').waitFor({ state: 'hidden' })
  await row('打算删除').waitFor()
  await row('打算删除').locator('[data-bin=purge]').click()
  await el('dialog [name=confirm]').fill('永久删除')
  page.once('dialog', (d) => d.accept())
  await el('dialog [type=submit]').click()
  await el('.kb dialog').waitFor({ state: 'hidden' })
  await el('.kb-recycle [role=status]').filter({ hasText: '正在读取' }).waitFor({ state: 'hidden' })
  await el('.kb-recycle li').filter({ hasText: prefix }).first().waitFor({ state: 'detached' })
}
module.exports = { recycleSmoke }

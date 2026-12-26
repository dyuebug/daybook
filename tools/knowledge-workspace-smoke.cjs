// node tools/knowledge-workspace-smoke.cjs，复用知识库 UI 测试的临时服务、数据库及错误检查。
const assert = require('node:assert/strict')
const path = require('node:path')

if (require.main === module) {
  process.argv.push('--workspace')
  require('./knowledge-ui-smoke.cjs')
}

async function workspaceSmoke({ page, origin, dir, api }) {
  const failures = []
  page.setDefaultTimeout(8000)
  page.on('pageerror', (e) => failures.push(e.message))
  await page.route(/^https?:/, (route) => {
    if (new URL(route.request().url()).origin === origin) return route.continue()
    failures.push('浏览器尝试直接连接其他服务')
    return route.abort()
  })
  const $ = (s) => page.locator(s)

  const book = await api('books/save', { name: '设计与开发' })
  await api('books/save', { name: '备选库' })
  const folder = await api('folders/create', { bookId: book.id, title: '编码规范' })
  const empty = await api('folders/create', { bookId: book.id, title: '空目录' })
  const doc = await api('documents/create', {
    bookId: book.id,
    parentId: folder.id,
    title: '排版规范',
    body: '## 排版\n\n文字显示\n\n## 间距\n\n文字间距。',
  })
  await api('favorites/set', { id: doc.id, kind: 'document', enabled: true })
  const url = origin + '/#knowledge/' + book.id + '/' + doc.id
  const key = (k) => $('[data-kb=' + k + ']').first()
  const row = (n) => $('.kb-node[data-id="' + n.id + '"]')
  const select = (n) => row(n).locator('[data-kb=select]')
  const size = async (s) => Math.round((await $('.kb-' + s).boundingBox()).width)
  const close = async () => {
    await page.keyboard.press('Escape')
    await $('.kb > dialog').waitFor({ state: 'hidden' })
  }
  await page.goto(url)
  await $('.kb-body').waitFor()
  await page.screenshot({ path: path.join(dir, 'desktop.png') })

  await select(folder).focus()
  await page.keyboard.press('ArrowRight')
  assert.equal(await select(doc).evaluate((el) => el === document.activeElement), true)
  await page.keyboard.press('ArrowLeft')
  assert.equal(await select(folder).evaluate((el) => el === document.activeElement), true)
  await page.keyboard.press('End')
  assert.equal(await select(empty).evaluate((el) => el === document.activeElement), true)
  await page.keyboard.press('ArrowRight')
  await $('.kb-empty-branch').waitFor()
  await page.keyboard.press('F2')
  assert.equal(await $('dialog [name=title]').inputValue(), '空目录')
  await close()
  await select(doc).focus()
  await page.keyboard.press('Shift+F10')
  await $('dialog [data-kb=rename]').waitFor()
  await page.keyboard.press('End')
  assert.equal(await $('dialog [data-kb=delete-node]').evaluate((el) => el === document.activeElement), true)
  await close()
  console.log('tree ok')
  const left = $('[data-resize=left]'),
    right = $('[data-resize=right]')
  const before = await size('nav')
  await left.press('ArrowRight')
  assert.equal(await size('nav'), before + 12)
  const pos = await right.boundingBox()
  const rBefore = await size('outline')
  await page.mouse.move(pos.x + 5, pos.y + 80)
  await page.mouse.down()
  await page.mouse.move(pos.x - 18, pos.y + 80)
  await page.mouse.up()
  const rAfter = await size('outline')
  assert.ok(rAfter > rBefore)
  await page.reload()
  await $('.kb-body').waitFor()
  assert.equal(await size('nav'), before + 12)
  assert.equal(await size('outline'), rAfter)
  await page.setViewportSize({ width: 1010, height: 800 })
  await $('.kb-outline').waitFor({ state: 'hidden' })

  assert.ok((await size('reader')) >= 529)
  assert.equal(await $('.kb-outline').isVisible(), false)
  await key('right').click()
  assert.equal(await $('.kb-outline').isVisible(), true)
  assert.equal(await $('.kb-nav').isVisible(), false)
  await page.setViewportSize({ width: 1366, height: 900 })
  await $('.kb-nav').waitFor()
  await page.screenshot({ path: path.join(dir, 'wide.png') })
  console.log('resize ok')
  for (const k of ['book-switch', 'nav-favorites', 'nav-recent']) {
    await key(k).click()
    await $('.kb-nav-list [data-nav-row]').first().waitFor()
    await close()
  }
  await key('nav-tags').click()
  await $('.kb-tag-panel').waitFor()
  await close()
  console.log('nav ok')
  // 删除同级目录后立刻编辑。挂起保存响应，验证撤销不能刷新尚未保存的文档。
  await row(empty).locator('[data-kb=more]').click()
  await $('dialog [data-kb=delete-node]').click()
  await $('dialog [type=submit]').click()
  const undo = $('.kb-undo-delete [data-kb=undo-delete]')
  await undo.waitFor()
  await $('[data-editor=edit]').click()
  const source = $('.kb-source')
  const changed = '保留保存中的输入'
  let release
  const gate = new Promise((resolve) => (release = resolve))
  await page.route(
    '**/api/knowledge/documents/save',
    async (route) => {
      await gate
      await route.continue()
    },
    { times: 1 },
  )
  try {
    await source.fill(changed)
    await source.press('Control+s')
    await $('[data-state=saving]').waitFor()
    await undo.click()
    await $('#toast.visible').filter({ hasText: '请先保存当前文档' }).waitFor()
    assert.equal(await source.inputValue(), changed)
    assert.equal(await row(empty).count(), 0)
  } finally {
    release()
  }
  await $('[data-state=saved]').waitFor()
  await undo.click()
  await row(empty).waitFor()
  assert.equal((await api('document?id=' + doc.id)).body, changed)
  console.log('save during undo ok')
  await row(doc).click({ button: 'right' })
  await $('dialog [data-kb=delete-node]').click()
  await $('dialog [type=submit]').click()
  await $('.kb-undo-delete [data-kb=undo-delete]').click()
  await row(doc).waitFor()
  console.log('undo ok')
  await page.setViewportSize({ width: 320, height: 680 })
  await key('drawer').click()
  await $('.kb-nav').waitFor()
  await page.screenshot({ path: path.join(dir, 'drawer.png') })
  assert.equal(await $('.kb-nav').evaluate((el) => el.scrollWidth <= el.clientWidth), true)
  await row(empty).locator('[data-kb=more]').click()
  await $('dialog [data-kb=delete-node]').click()
  await $('dialog [type=submit]').click()
  await $('.kb-undo-delete [data-kb=undo-delete]').click()
  await $('.kb-nav').waitFor({ state: 'hidden' })
  await row(empty).waitFor({ state: 'attached' })
  await key('drawer').click()
  await row(empty).waitFor()
  await page.setViewportSize({ width: 721, height: 326 })
  await page.screenshot({ path: path.join(dir, 'landscape.png') })
  assert.ok(await $('.kb-tree').evaluate((el) => el.clientHeight > 100))
  assert.deepEqual(failures, [])
  console.log('mobile ok')
}

module.exports = { workspaceSmoke }

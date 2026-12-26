const assert = require('node:assert/strict')

// 使用当前测试服务的真实数据。延迟一次真实响应，验证旧请求不会重绘新结果。
async function discoverySmoke(page, { origin, bookId, mobile, snapshot, waitWrite }) {
  const label = mobile ? 'mobile' : 'desktop'
  const title = '检索验收 ' + label
  const term = 'Go知识库_' + label
  const names = ['技术' + label, '阅读' + label]
  const get = (selector) => page.locator(selector)
  const panel = get('.kb-discovery')
  const search = get('[data-search=query]')
  const results = get('[data-result]')
  const tags = get('.kb-tag-row')
  const close = async () => {
    await panel.locator('footer [data-kb=cancel]').click()
    await panel.waitFor({ state: 'hidden' })
  }
  const create = async (record) => {
    await get(record ? '[data-home=record]' : '[data-home=new]').click()
    await get('dialog [name=bookId]').selectOption(bookId)
    await get('dialog [name=title]').fill(record ? title : '另一个文档 ' + label)
    if (record) await get('dialog textarea').fill('段落内容\n\n'.repeat(80) + term + ' <img src=x onerror=alert(1)>')
    const [response] = await Promise.all([
      waitWrite(page, 'documents/create'),
      get('dialog button[type=submit]').click(),
    ])
    const item = await response.json()
    await page.waitForURL('**/#knowledge/' + bookId + '/' + item.id)
    await get('[data-personal=pin]').click()
    await get('[data-personal=pin][aria-pressed=true]').waitFor()
    return item.id
  }
  await page.goto(origin + '/#knowledge')
  const keyword = '分页验收_' + label
  for (let index = 0; index < 21; index++) {
    const response = await page.request.post(origin + '/api/knowledge/documents/create', {
      headers: { 'X-Daybook': '1' },
      data: { bookId, title: keyword + ' ' + index },
    })
    assert.equal(response.status(), 200)
  }
  const id = await create(true)
  await get('[data-personal=favorite]').click()
  await get('[data-personal=favorite][aria-pressed=true]').waitFor()
  await get('[data-personal=tags]').click()
  for (const name of names) {
    await get('[data-tag=query]').fill(name)
    await get('[data-tag=create]').click()
    await tags.filter({ hasText: name }).locator('[aria-pressed=true]').waitFor()
  }
  await tags.filter({ hasText: names[0] }).locator('[data-tag=set]').click()
  await tags.filter({ hasText: names[0] }).locator('[aria-pressed=false]').waitFor()
  await get('[data-tag=query]').fill(names[0].toUpperCase())
  await get('[data-tag=query]').press('Enter')
  await tags.filter({ hasText: names[0] }).locator('[aria-pressed=true]').waitFor()
  await close()
  await get('[data-kb=shelf]').first().click()
  const second = await create(false)
  await get('[data-kb=shelf]').first().click()
  const star = get('[data-home=book-favorite][data-id="' + bookId + '"]')
  if ((await star.getAttribute('aria-pressed')) !== 'true') await star.click()
  await get('[data-home=book-favorite][aria-pressed=true]').first().waitFor()
  await get('[data-list=favorites]').click()
  await get('[data-home=open][data-id="' + id + '"]').waitFor()
  await get('[data-home=open][data-id="' + bookId + '"]').waitFor()
  await get('[data-list=pinned]').click()
  const ids = () => get('[data-home=open]').evaluateAll((els) => els.map((el) => el.dataset.id))
  await Promise.all([waitWrite(page, 'pins/reorder'), get('[data-home=up][data-id="' + second + '"]').click()])
  await page.waitForFunction(
    ([a, b]) => {
      const rows = [...document.querySelectorAll('[data-home=open]')].map((el) => el.dataset.id)
      return rows.includes(b) && rows.indexOf(b) < rows.indexOf(a)
    },
    [id, second],
  )
  assert.deepEqual((await ids()).slice(-2), [second, id])
  await get('[data-list=recent]').click()
  await get('#toast.visible').waitFor({ state: 'hidden' })
  await snapshot(page, 'home-' + label)
  if (mobile) await get('[data-kb=search]').tap()
  else await page.keyboard.press('Control+k')
  await search.waitFor()
  await search.fill(keyword)
  await results.nth(19).waitFor()
  assert.equal(await results.count(), 20)
  await get('[data-search=more]').click()
  await results.nth(20).waitFor()
  assert.equal(new Set(await results.locator('strong').allTextContents()).size, 21)
  await search.focus()
  await search.press('ArrowDown')
  assert.equal(await results.nth(1).getAttribute('aria-selected'), 'true')
  await search.press('ArrowUp')
  let release
  const hold = new Promise((resolve) => {
    release = resolve
  })
  const old = '**/api/knowledge/search?q=older*'
  await page.route(
    old,
    async (route) => {
      const response = await route.fetch()
      await hold
      await route.fulfill({ response })
    },
    { times: 1 },
  )
  await Promise.all([page.waitForRequest(old), search.fill('older')])
  await search.fill(term)
  await results.filter({ hasText: title }).waitFor()
  const finished = page.waitForResponse(old)
  release()
  await finished
  await get('#kb-results mark').first().waitFor()
  assert.equal(await results.count(), 1)
  assert.equal(await results.locator('img').count(), 0)
  await get('[data-search=filters]').click()
  await get('.kb-search-options [name=scope]').selectOption('body')
  await get('.kb-search-options [name=bookId]').selectOption(bookId)
  await get('.kb-search-options [name=sort]').selectOption('recent')
  for (const name of names) await get('.kb-filter-tags label').filter({ hasText: name }).locator('input').check()
  await results.filter({ hasText: title }).waitFor()
  await snapshot(page, 'search-' + label)
  if (mobile) await results.first().tap()
  else await search.press('Enter')
  await page.waitForURL('**/#knowledge/' + bookId + '/' + id)
  await page.waitForFunction(() => document.querySelector('.kb-preview')?.scrollTop > 100)
  await page.waitForResponse((r) => r.url().endsWith('/recent/visit') && r.request().postDataJSON()?.position > 0)
  await get('[data-kb=search]').click()
  await get('[data-search=recent]').filter({ hasText: term }).waitFor()
  await get('[data-search=forget]').click()
  await get('[data-search=rebuild]').click()
  await panel.getByText('索引已重建').waitFor()
  await get('[data-search=clear]').click()
  if (mobile) await page.goBack()
  else await search.press('Escape')
  await panel.waitFor({ state: 'hidden' })
  await get('[data-kb=shelf]').first().click()
  const scope = await (await page.request.get(origin + '/api/knowledge/scope', { headers: { 'X-Daybook': '1' } })).json()
  const progress = ['daybook.kb.progress', scope.instanceId, scope.userId, id].join('.')
  await page.evaluate(key => localStorage.removeItem(key), progress)
  await get('[data-home=open][data-id="' + id + '"]').click()
  await page.waitForFunction(() => document.querySelector('.kb-preview')?.scrollTop > 100)
  await get('[data-kb=shelf]').first().click()
  await get('[data-home=tags]').click()
  await tags.filter({ hasText: names[0] }).locator('[data-tag=edit]').click()
  await get('[data-tag=name]').fill('重命名' + label)
  await get('[data-tag=new-color]').fill('#ff8800')
  await get('[data-tag=confirm]').click()
  await tags
    .filter({ hasText: '重命名' + label })
    .locator('[data-tag=merge]')
    .click()
  await get('[data-tag=target]').selectOption({ label: names[1] })
  await get('[data-tag=confirm]').click()
  await tags.filter({ hasText: names[1] }).waitFor()
  await snapshot(page, 'tags-' + label)
  await tags.filter({ hasText: names[1] }).locator('[data-tag=view]').click()
  await results.filter({ hasText: title }).waitFor()
  await get('dialog [data-kb=cancel]').click()
  await panel.waitFor({ state: 'hidden' })
  await get('[data-home=tags]').click()
  await tags.filter({ hasText: names[1] }).locator('[data-tag=delete]').click()
  await get('[data-tag=confirm]').click()
  await get('.kb-tag-change').waitFor({ state: 'hidden' })
  await close()
  await get('[data-list=recent]').click()
  await page.evaluate(key => {
    if (!localStorage.getItem(key)) throw new Error('没有恢复本机进度')
    localStorage.setItem('daybook.kb.progress.other.user.example', 'keep')
  }, progress)
  page.once('dialog', (dialog) => dialog.accept())
  await get('[data-home=clear]').click()
  await get('.kb-home-list p').waitFor()
  assert.equal(await page.evaluate(key => localStorage.getItem(key), progress), null)
  assert.equal(await page.evaluate(() => localStorage.getItem('daybook.kb.progress.other.user.example')), 'keep')
  await get('[data-list=edited]').click()
  const [reopened] = await Promise.all([
    waitWrite(page, 'recent/visit'),
    get('[data-home=open][data-id="' + id + '"]').click(),
  ])
  assert.equal((await reopened.json()).position, 0)
  await page.waitForFunction(() => document.querySelector('.kb-preview')?.scrollTop === 0)
}
module.exports = { discoverySmoke }

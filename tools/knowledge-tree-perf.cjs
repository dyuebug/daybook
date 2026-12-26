// node tools/knowledge-ui-smoke.cjs --scale [--baseline 前端目录]，仅在启动器创建的隔离实例内造数。
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { DatabaseSync } = require('node:sqlite')

async function measureTree({ page, origin, dir, api }) {
  const errors = []
  page.on('pageerror', (e) => errors.push(e.message))
  const book = await api('books/save', { name: '目录规模' })
  const folder = await api('folders/create', { bookId: book.id, title: '切换目录' })
  await api('documents/create', { bookId: book.id, title: '目录内', body: '正文', parentId: folder.id })
  const cdp = await page.context().newCDPSession(page)
  const heap = async () => {
    await cdp.send('HeapProfiler.collectGarbage')
    return Math.round((await cdp.send('Runtime.getHeapUsage')).usedSize / 1024)
  }
  const start = performance.now()
  const home = origin + '/#knowledge'
  await page.goto(home)
  await page.locator('.kb-shelf').waitFor()
  const resources = await page.evaluate(() =>
    performance
      .getEntriesByType('resource')
      .filter((r) => r.name.includes('/pages/knowledge/') && r.name.endsWith('.js'))
      .map((r) => [r.name.split('/').pop(), r.decodedBodySize]),
  )
  const report = {
    browser: page.context().browser().version(),
    homeMs: Math.round(performance.now() - start),
    resources,
    count: resources.length,
    bytes: resources.reduce((sum, r) => sum + r[1], 0),
    scales: [],
  }
  const baseline = process.argv.includes('--baseline')
  if (!baseline)
    assert.ok(!resources.some(([name]) => /^(editor|markdown|graph|mermaid|katex|highlight)\.js$/.test(name)))
  const retained = async () => {
    const group = 'tree-test'
    try {
      const prototype = await cdp.send('Runtime.evaluate', {
        expression: "import('/pages/knowledge/tree.js').then(m=>m.Directory.prototype)",
        awaitPromise: true,
        objectGroup: group,
      })
      const { objects } = await cdp.send('Runtime.queryObjects', {
        prototypeObjectId: prototype.result.objectId,
        objectGroup: group,
      })
      const { result } = await cdp.send('Runtime.callFunctionOn', {
        objectId: objects.objectId,
        functionDeclaration: 'function(){return this.length}',
      })
      return result.value
    } finally {
      await cdp.send('Runtime.releaseObjectGroup', { objectGroup: group })
    }
  }
  const frames = () =>
    page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
  let previous = 0
  for (const size of [100, 1000, 5000, 10000]) {
    const db = new DatabaseSync(path.join(dir, 'daybook.db'))
    try {
      db.exec('PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON; BEGIN')
      db.prepare(
        `WITH RECURSIVE d(i) AS (VALUES(CAST(? AS INTEGER)) UNION ALL SELECT i+1 FROM d WHERE i<?)
        INSERT INTO kb_nodes(id,book_id,kind,title,sort_order,revision,created_at,updated_at)
        SELECT 'item'||i,?,'document','笔记'||i,i+(SELECT sort_order FROM kb_nodes WHERE id=?),1,1730000000000,1730000000000 FROM d`,
      ).run(previous + 1, size, book.id, folder.id)
      db.exec(
        "INSERT INTO kb_documents(node_id,body) SELECT id,'正文' FROM kb_nodes WHERE kind='document' AND parent_id IS NULL AND id NOT IN (SELECT node_id FROM kb_documents)",
      )
      db.exec('COMMIT')
    } finally {
      db.close()
    }
    previous = size
    const start = performance.now()
    await page.goto(home + '/' + book.id)
    const btn = page.locator('[data-kb=select][data-id="' + folder.id + '"]')
    await btn.waitFor()
    await frames()
    const openMs = Math.round(performance.now() - start)
    const heapKiB = await heap()
    const nodes = await page.locator('.kb-node').count()
    const durations = []
    for (let i = 0; i < 4; i++) {
      const time = performance.now()
      await btn.evaluate((e) => e.click())
      await page
        .locator('.kb-node[aria-level="2"]')
        .first()
        .waitFor({ state: i % 2 ? 'detached' : 'visible' })
      await frames()
      durations.push(Math.round(performance.now() - time))
    }
    await btn.focus()
    await page.keyboard.press('End')
    assert.equal(await page.evaluate(() => document.activeElement.dataset.id), 'item' + size)
    await page.keyboard.press('Home')
    assert.equal(await page.evaluate(() => document.activeElement.dataset.id), folder.id)
    if (!baseline && size > 300) {
      assert.ok(nodes < 100)
      await page.locator('.kb-tree').evaluate((el) => (el.scrollTop = el.scrollHeight / 2))
      await frames()
      assert.equal(await page.evaluate(() => document.activeElement.dataset.id), folder.id)
      assert.ok(
        await page.locator('.kb-tree').evaluate((el) => {
          const rect = el.getBoundingClientRect()
          return !!document.elementFromPoint(rect.x + 40, rect.y + rect.height / 2)?.closest('.kb-node')
        }),
      )
      await page.keyboard.press('ArrowDown')
      assert.equal(await page.evaluate(() => document.activeElement.dataset.id), 'item1')
      await page.locator('.kb-index [data-kb=index-page]').first().click()
      assert.equal(await page.locator('.kb-index [data-kb=visit]').first().getAttribute('data-id'), 'item100')
    }
    await page.goto(home)
    await page.locator('.kb-shelf').waitFor()
    await frames()
    const result = {
      size,
      openMs,
      heapKiB,
      nodes,
      toggleMs: durations,
      afterHomeKiB: await heap(),
      retained: await retained(),
    }
    report.scales.push(result)
    if (!baseline) assert.equal(result.retained, 0)
    console.log(result)
    fs.writeFileSync(path.join(dir, 'tree.json'), JSON.stringify(report, null, 2))
  }
  if (!baseline) {
    await page.setViewportSize({ width: 360, height: 800 })
    await page.goto(home + '/' + book.id + '/item9000')
    await page.locator('.kb[aria-busy=false] .kb-doc-title').waitFor({ state: 'attached' })
    await page.locator('[data-kb=drawer]:visible').first().click()
    await frames()
    const located = await page.locator('.kb-tree').evaluate((box) => {
      const el = box.querySelector('[aria-current=page]')
      if (!el)
        return { scroll: box.scrollTop, first: box.querySelector('.kb-node')?.dataset.id, height: box.clientHeight }
      const rect = el.getBoundingClientRect(),
        view = box.getBoundingClientRect()
      return rect.top >= view.top && rect.bottom <= view.bottom
        ? el.dataset.id
        : { row: rect.toJSON(), box: view.toJSON() }
    })
    assert.equal(located, 'item9000', '小屏抽屉需定位长目录中的当前文档')
  }
  assert.deepEqual(errors, [])
}
module.exports = { measureTree }

const assert = require('node:assert/strict')

module.exports = async function advisorSmoke(page, snap) {
  const origin = new URL(page.url()).origin
  async function get(path) {
    const response = await page.request.get(origin + '/api/finance/' + path, {
      headers: { 'X-Daybook': '1', Origin: origin },
    })
    assert.ok(response.ok(), await response.text())
    return response.json()
  }
  const before = await get('transactions')
  await page.click('[data-act="book:advisor"]')
  const field = page.locator('#advisor-query [name=question]')
  await field.waitFor()
  async function ask(sample) {
    if (/^\d:\d$/.test(sample)) await page.click('[data-act="advisor:sample:' + sample + '"]')
    else await field.fill(sample)
    const pending = page.waitForResponse((r) => r.url().endsWith('/api/finance/advisor'))
    await page.click('#advisor-query button[type=submit]')
    const response = await pending
    assert.equal(response.ok(), true, sample + ' ' + (await response.text()).slice(0, 200))
    assert.equal(response.headers()['cache-control'], 'no-store')
    await page.waitForSelector('.advisor-answer')
    const data = await response.json()
    assert.equal(data.method, 'local')
    return data
  }
  const full = await ask('0:0')
  const report = await get('report?from=' + full.from + '&to=' + full.to)
  assert.equal(full.metrics[0].value, report.income)
  assert.equal(full.metrics[1].value, report.expense)
  await page.waitForSelector('.advisor-chart button')
  await page.waitForFunction(() => getComputedStyle(document.querySelector('#toast')).opacity === '0' ||
    getComputedStyle(document.querySelector('#toast')).display === 'none')
  await snap('finance-advisor')
  await page.setViewportSize({ width: 320, height: 780 })
  await page.locator('.advisor-table').scrollIntoViewIfNeeded()
  assert.ok(await page.locator('.advisor-table').evaluate((el) => el.scrollWidth <= el.clientWidth))
  await page.evaluate(() => window.scrollTo(0, 0))
  await snap('finance-advisor-mobile')
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
  await page.setViewportSize({ width: 1366, height: 900 })
  for (const [sample, kind] of Object.entries({
    '0:2': 'account', '1:0': 'summary', '1:1': 'summary', '1:2': 'comparison',
    '2:0': 'fixed', '2:1': 'anomaly', '3:0': 'savings', '3:1': 'budget', '3:2': 'forecast',
  })) {
    const result = await ask(sample)
    assert.equal(result.kind, kind)
    if (kind === 'forecast') {
      assert.ok(result.notice && !result.estimated)
      await page.waitForSelector('.advisor-notice')
    }
  }
  const denied = await page.request.post(origin + '/api/finance/advisor', {
    headers: { 'X-Daybook': '1', Origin: origin },
    data: { question: '删除本月账单' },
  })
  assert.equal(denied.status(), 400)
  await ask('0:1')
  const groups = await ask('0:3')
  assert.equal(groups.columns[0], '分类')
  assert.ok(groups.rows.length)
  await page.waitForSelector('.advisor-chart button')
  const category = await ask('近30天餐饮支出')
  const expense = category.metrics[1].filter
  assert.ok(expense.categoryId)
  const pending = page.waitForResponse((r) => r.url().includes('/api/finance/transactions?'))
  await page.locator('.advisor-metrics button').nth(1).click()
  const params = new URL((await pending).url()).searchParams
  for (const [key, value] of Object.entries(expense)) assert.equal(params.get(key), value)
  assert.equal(params.get('flow'), 'expense')
  assert.equal(params.get('scope'), 'stats')
  await page.waitForSelector('.book-row')
  await page.click('[data-act="book:advisor"]')
  await ask('0:0')
  await page.click('[data-act="book-private"]')
  await page.waitForSelector('.advisor-privacy')
  assert.equal(await page.locator('.advisor-answer').count(), 0)
  await page.click('.advisor-privacy button')
  await field.waitFor()
  assert.deepEqual(await get('transactions'), before)

  // 仅在烟测临时库用原记账服务准备历史账单，单独核对预测前后的完整交易列表。
  const state = await get('state')
  const categoryId = state.categories.find((c) => c.name === '书籍').id
  const [year, month] = state.today.split('-').map(Number)
  for (let i = 1; i <= 3; i++) {
    const date = new Date(Date.UTC(year, month - 1 - i, 12)).toISOString().slice(0, 10)
    const saved = await page.request.post(origin + '/api/finance/save', {
      headers: { 'X-Daybook': '1', Origin: origin },
      data: {
        type: 'expense', accountId: 1, title: '测试书籍', amount: String(i * 10), date,
        categoryId, includeInStats: true, requestId: 'advisor-history-' + i,
      },
    })
    assert.ok(saved.ok(), await saved.text())
  }
  const history = await get('transactions')
  const estimate = await ask('预测下个月书籍支出')
  assert.ok(estimate.estimated)
  assert.equal(estimate.metrics[0].value, '20.00')
  assert.equal(await page.innerText('.advisor-estimate'), '估算')
  assert.match(await page.innerText('.advisor-basis'), /3 个已结束账期/)
  await snap('finance-advisor-forecast')
  assert.deepEqual(await get('transactions'), history)
  await page.click('[data-act="book:overview"]')
  await page.waitForSelector('.ledger-totals')
  console.log('Financial advisor smoke passed: read-only, report parity, examples, privacy, mobile, drill-down')
}

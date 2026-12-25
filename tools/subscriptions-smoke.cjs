const assert = require('node:assert/strict')

// 仅在主烟测的临时账本中运行。使用账本日期，兼容月末和跨年。
module.exports = async function subscriptionsSmoke(page, snap) {
  const origin = new URL(page.url()).origin
  const headers = { 'X-Daybook': '1', Origin: origin }
  async function finance(path, data) {
    const url = origin + '/api/finance/' + path
    const response = data ? await page.request.post(url, { headers, data }) : await page.request.get(url, { headers })
    assert.ok(response.ok(), path + ' ' + (await response.text()).slice(0, 200))
    return response.json()
  }
  const { today, accounts, categories } = await finance('state')
  const accountId = accounts.find((a) => a.name === '银行卡').id
  const category = (name) => categories.find((c) => c.name === name && c.direction === 'expense').id
  const day = (offset) => new Date(Date.parse(today) + offset * 86400000).toISOString().slice(0, 10)
  const report = () => finance('report?from=' + today + '&to=' + today)
  const before = await report()
  const click = (act) => page.locator('[data-act="' + act + '"]:visible').first().click()
  const field = (name) => page.locator('dialog[open] [name="' + name + '"]')
  const savePlan = (name, unit, amount, label, next, autoRenew, mode = 'remind') =>
    finance('subscriptions/save', {
      name, unit, interval: 1, start: day(-10), next, time: '00:00', mode,
      subscription: { status: 'active', autoRenew, remindDays: 3, version: 0 },
      transaction: { type: 'expense', accountId, categoryId: category(label), amount },
    })
  await savePlan('云服务器', 'quarter', '90', '网络服务', day(7), true, 'auto')
  await savePlan('家庭宽带', 'year', '600', '宽带', day(2), false)

  const name = 'AI 工具会员'
  const card = (label) => page.locator('.subscriptions-card').filter({ hasText: label })
  await click('book:subscriptions')
  await card('云服务器').getByText(/自动记账/).waitFor()
  await card('家庭宽带').getByText(/到期不续费/).waitFor()
  await click('subscriptions:new')
  await field('name').fill(name)
  await field('amount').fill('20')
  await field('unit').selectOption('month')
  await field('accountId').selectOption(String(accountId))
  await field('categoryId').selectOption(String(category('会员订阅')))
  await field('start').fill(day(-10))
  await field('next').fill(day(1))
  await field('remindDays').fill('3')
  await field('autoRenew').uncheck()
  assert.ok(await field('mode').isDisabled())
  await field('autoRenew').check()
  assert.ok(await field('mode').isEnabled())
  assert.equal(await field('mode').inputValue(), 'remind')
  await field('note').fill('工作与学习')
  await page.click('#subscriptions-editor .primary')
  await card(name).getByText('工作与学习').waitFor()

  const stats = await finance('subscriptions')
  assert.equal(stats.activeCount, 3)
  assert.equal(stats.monthly, '100.00')
  assert.equal(stats.yearly, '1200.00')
  assert.equal(stats.monthPaid, '0.00')
  assert.equal(stats.yearPaid, '0.00')
  const expected = (day(7).slice(0, 7) === today.slice(0, 7) ? 90 : 0) +
    (day(1).slice(0, 7) === today.slice(0, 7) ? 20 : 0)
  assert.equal(stats.upcoming, expected.toFixed(2))
  assert.equal(stats.monthDue, stats.upcoming)
  assert.deepEqual(stats.categories.map((c) => c.percent).sort((a, b) => a - b), [20, 30, 50])
  assert.equal(stats.items.find((x) => x.plan.name === '家庭宽带').soon, true)
  assert.equal(stats.items.find((x) => x.plan.name === '云服务器').soon, false)
  assert.ok((await finance('state')).alerts.some((a) => a.includes('家庭宽带') && a.includes(day(2))))
  assert.equal((await report()).expense, before.expense)

  assert.match(await page.locator('.subscriptions-summary').innerText(), /3 项/)
  assert.equal(await page.locator('.sub-category').count(), 3)
  await page.locator('#toast.visible').waitFor({ state: 'hidden' })
  await snap('finance-subscriptions')
  await page.setViewportSize({ width: 320, height: 780 })
  await page.evaluate(() => window.scrollTo(0, 0))
  await snap('finance-subscriptions-mobile')
  await page.setViewportSize({ width: 1366, height: 900 })

  const id = stats.items.find((x) => x.plan.name === name).plan.id
  await click('subscriptions:pause:' + id)
  await card(name).getByText('已暂停').waitFor()
  assert.equal((await finance('subscriptions')).monthly, '80.00')
  await click('subscriptions:resume:' + id)
  await card(name).getByText('有效').waitFor()
  await click('subscriptions:history:' + id)
  await page.locator('.subscriptions-history').getByText('尚无执行记录').waitFor()
  await page.click('dialog[open] [data-act="close"]')
  await click('subscriptions:edit:' + id)
  await field('note').fill('仅工作使用')
  await page.click('#subscriptions-editor .primary')
  await card(name).getByText('仅工作使用').waitFor()
  await click('subscriptions:cancel:' + id)
  await card(name).getByText('已取消').waitFor()
  await page.reload()
  await card(name).getByText('已取消').waitFor()
  await click('book-private')
  await page.waitForSelector('.subscriptions-private')
  assert.equal(await page.locator('.subscriptions-card, .subscriptions-summary').count(), 0)
  await page.click('.subscriptions-private button')
  await card(name).getByText('已取消').waitFor()

  await page.click('.book-more summary')
  await click('book:schedules')
  await page.locator('section [data-act="book:subscriptions"]').first().waitFor()
  assert.equal(await page.locator('.book section').filter({ hasText: '云服务器' }).count(), 0)
  await page.click('section [data-act="book:subscriptions"]')
  await page.waitForSelector('.subscriptions-head')
  // 利用现有调度器处理本期，验证真实账单和导入预览。仅在独立临时账本上运行。
  const due = await savePlan('域名续费核对', 'year', '37.89', '网络服务', today, true)
  const deadline = Date.now() + 35000
  while (!(await finance('subscriptions')).runs.some((r) => r.scheduleId === due.id && r.status === 'pending')) {
    assert.ok(Date.now() < deadline, '未收到到期待确认付款')
    await new Promise((resolve) => setTimeout(resolve, 500))
  }
  await page.reload()
  await click('subscriptions:pay:' + due.id + ':' + today)
  await page.click('#subscriptions-pay .primary')
  await page.waitForSelector('#subscriptions-pay', { state: 'hidden' })
  const paid = await finance('subscriptions')
  assert.equal(paid.monthPaid, '37.89')
  assert.equal(paid.runs.find((r) => r.scheduleId === due.id).status, 'paid')
  await page.click('.book-more summary')
  await click('book:data')
  await click('data:import')
  const csv = ['日期,时间,类型,金额,事项,账户,分类', today + ',12:34,支出,37.89,域名续费核对,银行卡,网络服务'].join('\n')
  await field('file').setInputFiles({ name: '付款.csv', mimeType: 'text/csv', buffer: Buffer.from(csv) })
  await page.click('#data-import .primary')
  const override = page.locator('[data-separate="2"]')
  await override.waitFor()
  assert.ok(await page.locator('#data-import-map .primary').isDisabled())
  await override.check()
  assert.match(await page.locator('[data-import-summary]').innerText(), /可导入 1 条/)
  assert.ok(await page.locator('#data-import-map .primary').isEnabled())
  await override.uncheck()
  assert.ok(await page.locator('#data-import-map .primary').isDisabled())
  await page.click('dialog[open] [data-act="close"]')
  assert.equal((await finance('subscriptions')).monthPaid, '37.89')
  await click('book:overview')
  await page.waitForSelector('.ledger-totals')
  console.log('Subscriptions smoke passed: lifecycle, costs, split, forecast, alerts, privacy, mobile, scheduler, confirmation, import conflict')
}

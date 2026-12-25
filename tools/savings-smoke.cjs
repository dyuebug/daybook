const assert = require('node:assert/strict')

// 只在主烟测的临时账本创建专用账户，其他场景的余额不参与目标分配。
module.exports = async function savingsSmoke(page, snap) {
  const origin = new URL(page.url()).origin
  const headers = { 'X-Daybook': '1', Origin: origin }
  async function finance(path, data, status = 200) {
    const url = origin + '/api/finance/' + path
    const response = data ? await page.request.post(url, { headers, data }) : await page.request.get(url, { headers })
    assert.equal(response.status(), status, path + ' ' + (await response.text()).slice(0, 200))
    return response.json()
  }
  const { today } = await finance('state')
  const day = (delta) => new Date(Date.parse(today) + delta * 86400000).toISOString().slice(0, 10)
  const start = day(-30)
  const due = day(90)
  for (const [name, kind, openingBalance] of [['日常卡', 'bank', '5000'], ['储蓄专户', 'saving', '1200']]) {
    await finance('account/save', { name, kind, openingBalance, openingDate: start, includeInAssets: true })
  }
  const report = () => finance('report?from=' + start + '&to=' + today)
  const before = await report()
  const source = before.accounts.find((a) => a.name === '日常卡').id
  const account = before.accounts.find((a) => a.name === '储蓄专户').id
  const click = (act) => page.locator('[data-act="' + act + '"]:visible').first().click()
  const field = (name) => page.locator('dialog[open] [name="' + name + '"]')
  const submit = async (action) => {
    const pending = page.waitForResponse((r) => r.url().endsWith('/api/finance/savings/' + action))
    await page.click('dialog[open] .primary')
    const response = await pending
    assert.ok(response.ok(), await response.text())
    await page.locator('dialog').waitFor({ state: 'hidden' })
    return response.json()
  }
  async function checkBalances(goal, second) {
    const history = await finance('savings/history?id=' + goal.id)
    assert.deepEqual(history.map((x) => [x.kind, x.balance]), [
      ['deposit', '500.00'], ['deposit', '800.00'], ['withdraw', '700.00'], ['transfer', '1000.00'],
    ])
    assert.equal(history[3].fromAccountId, source)
    const after = await report()
    for (const key of ['income', 'expense', 'assets', 'net', 'liabilities']) {
      assert.equal(after[key], before[key], '储蓄不改变 ' + key)
    }
    assert.equal(after.accounts.find((a) => a.id === source).balance, '4700.00')
    assert.equal(after.accounts.find((a) => a.id === account).balance, '1500.00')
    assert.equal(after.items.length, before.items.length + 1)
    const transfer = after.items.find((t) => t.id === history[3].transactionId)
    assert.equal(transfer.type, 'transfer')
    assert.equal(transfer.includeInStats, false)
    assert.equal(transfer.includeInBudget, false)
    const state = await finance('savings')
    const fund = state.funds.find((f) => f.accountId === account)
    assert.equal(fund.available, '0.00')
    assert.equal(fund.reserved, '1500.00')
    const denied = await finance('savings/move', {
      id: second.id, version: state.goals.find((g) => g.id === second.id).version,
      kind: 'deposit', amount: '0.01', accountId: account,
      date: today, requestId: 'smoke-saving-duplicate',
    }, 400)
    assert.match(denied.error, /余额不足|已分配/)
    assert.deepEqual(await finance('savings'), state)
  }

  const card = (name) => page.locator('.savings-card').filter({ hasText: name })
  async function create(name, target, initial, date, icon) {
    await click('savings:new')
    await field('name').fill(name)
    await page.click('#savings-editor input[value="' + icon + '"]')
    await field('target').fill(target)
    await field('start').fill(date)
    await field('due').fill(due)
    await field('accountId').selectOption(String(account))
    await field('initial').fill(initial)
    const goal = await submit('save')
    await card(name).waitFor()
    assert.equal(goal.icon, icon)
    assert.equal(goal.accountId, account)
    assert.equal(goal.days, 90)
    return goal
  }

  await click('book:savings')
  const goal = await create('海岛旅行', '1000', '0', start, 'mountain')
  async function move(kind, amount, date) {
    await click('savings:' + kind + ':' + goal.id)
    await field('amount').fill(amount)
    await field('date').fill(date)
    if (kind === 'transfer') await field('fromAccountId').selectOption(String(source))
    const updated = await submit('move')
    await card(goal.name).locator('progress[value="' + updated.percent + '"]').waitFor()
    return updated
  }
  const first = await move('deposit', '500', start)
  assert.equal(first.percent, 50)
  assert.equal(first.remaining, '500.00')
  assert.equal(first.daily, '5.50')
  assert.equal(first.estimatedDate, day(30))
  await move('deposit', '300', day(-15))
  await move('withdraw', '100', day(-5))
  const complete = await move('transfer', '300', today)
  assert.equal(complete.completed, true)
  await page.locator('#toast.visible').filter({ hasText: '海岛旅行」储蓄目标已完成' }).waitFor()
  const second = await create('家庭应急金', '3000', '500', today, 'leaf')
  assert.equal(second.saved, '500.00')
  await click('savings:edit:' + second.id)
  assert.ok(await field('accountId').isDisabled())
  await field('note').fill('每月发薪后存一笔')
  await submit('save')
  await card(second.name).getByText('每月发薪后存一笔').waitFor()
  await page.locator('#toast.visible').waitFor({ state: 'hidden' })
  await snap('finance-savings')
  await click('savings:history:' + goal.id)
  await page.waitForSelector('dialog[open] .savings-chart polyline')
  assert.equal(await page.locator('dialog[open] .savings-history article').count(), 4)
  await snap('finance-savings-history')
  await page.click('dialog[open] [data-act="close"]')
  await page.setViewportSize({ width: 320, height: 780 })
  await page.evaluate(() => window.scrollTo(0, 0))
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
  await snap('finance-savings-mobile')
  await page.setViewportSize({ width: 1366, height: 900 })
  await click('savings:pause:' + second.id)
  await card(second.name).getByText('已暂停').waitFor()
  assert.equal(await card(second.name).getByText('存入', { exact: true }).count(), 0)
  await click('savings:resume:' + second.id)
  await card(second.name).getByText('存入', { exact: true }).waitFor()
  await click('savings:archive:' + goal.id)
  await card(goal.name).getByText('已归档').waitFor()
  await page.reload()
  await card(goal.name).getByText('已归档').waitFor()
  await checkBalances(goal, second)
  await click('savings:restore:' + goal.id)
  await card(goal.name).locator('.savings-status').filter({ hasText: '已完成' }).waitFor()
  await click('book-private')
  await page.waitForSelector('.savings-private')
  assert.equal(await page.locator('.savings-card, .savings-summary').count(), 0)
  await page.click('.savings-private button')
  await card(second.name).waitFor()
  await click('book:accounts')
  await page.locator('.ledger-account').filter({ hasText: '储蓄专户' }).getByText(/储蓄已分配/).waitFor()
  await click('book:advisor')
  await click('advisor:sample:3:3')
  await page.click('#advisor-query button[type=submit]')
  await page.locator('.advisor-answer').getByText('家庭应急金', { exact: true }).first().waitFor()
  await page.click('.advisor-answer [data-act="book:savings"]')
  await card(second.name).waitFor()
  await click('book:overview')
  await page.waitForSelector('.ledger-totals')
  await page.locator('.ledger-list .rowbody').filter({ hasText: '储蓄转入 · 海岛旅行' }).first().click()
  await page.locator('dialog[open]').getByText(/此转账关联储蓄历史/).waitFor()
  assert.equal(await page.locator('dialog[open] [data-act^="entries:edit"]').count(), 0)
  await page.click('dialog[open] [data-act="close"]')
  console.log('Savings smoke passed: allocation, transfer, totals, pace, completion, history, archive, privacy, mobile')
}

const assert = require('node:assert/strict')

// 使用主烟测的临时数据库和真实页面，本机指令不依赖模型或外部渠道。
module.exports = async function ledgerSmoke(page, snap) {
  const click = (act) =>
    page
      .locator('[data-act="' + act + '"]')
      .first()
      .click()
  const field = (name, value) => page.fill('#editor [name="' + name + '"]', value)
  const save = async () => {
    await page.click('#editor .primary')
    await page.locator('dialog').waitFor({ state: 'hidden' })
  }
  const expectBalance = (value) =>
    page.waitForFunction(
      (expected) => document.querySelector('.ledger-totals strong')?.textContent === expected,
      value,
      { timeout: 3500 },
    )
  await page.setViewportSize({ width: 1366, height: 900 })
  await click('go:ledger')
  await expectBalance('¥0.00')
  await click('jump')
  await page.fill('#jump [name=date]', '2024-02-29')
  await page.click('#jump .primary')
  await expectBalance('¥429.50')
  assert.match(await page.innerText('.ledger-list'), /书籍/)
  assert.match(await page.innerText('.ledger-list'), /兼职/)
  for (const category of ['购物', '交通']) {
    assert.ok((await page.innerText('.ledger-breakdown')).includes(category), category)
  }
  assert.equal(await page.locator('.ledger-list .row').count(), 3)
  await click('today')
  await expectBalance('¥0.00')
  await click('ledger-chat')
  for (const text of ['午饭花了25元', '/income 8000 #工资 月薪', '/expense 4.20 #交通 地铁', '/ledger']) {
    await page.fill('#wx-chat textarea', text)
    await page.click('#wx-chat button')
    await page.waitForSelector('#assistant:not([aria-busy]) #wx-chat')
  }
  assert.match(await page.innerText('#wx-current'), /结余 ¥7970\.80/)
  await page.goBack()
  await expectBalance('¥7,970.80')
  await page.click('#top [data-act="new:expense"]')
  await field('title', '鲜花')
  await field('amount', '39.99')
  await field('tag', '生活:花草')
  await page.click('#editor .trade-options summary')
  await field('body', '窗台上的郁金香')
  await save()
  await expectBalance('¥7,930.81')
  await page.reload()
  await expectBalance('¥7,930.81')
  await snap('ledger')
  await page.locator('.ledger-breakdown .fa-key').filter({ hasText: '生活:花草' }).click()
  await page.waitForSelector('.ledger-filter')
  assert.equal(await page.locator('.ledger-list .row').count(), 1)
  await page.getByText('鲜花', { exact: true }).click()
  assert.equal(await page.inputValue('#editor [name=tag]'), '生活:花草')
  assert.equal(await page.inputValue('#editor [name=body]'), '窗台上的郁金香')
  await field('amount', '40')
  await save()
  await page.waitForSelector('.book-row strong:text("40.00")')
  await click('entries:reset')
  await page.waitForSelector('.ledger-filter', { state: 'detached' })
  await click('entries:type:income')
  await page.waitForSelector('.ledger-list .row.expense', { state: 'detached' })
  await page.waitForSelector('.ledger-list .row.income')
  assert.equal(await page.locator('.ledger-list .row').count(), 1)
  await click('entries:type:')
  await page.waitForSelector('.ledger-list .row.expense')
  await click('book:overview')
  await expectBalance('¥7,930.80')
  await click('book-prev')
  await expectBalance('¥0.00')
  await click('today')
  await expectBalance('¥7,930.80')
  await page.locator('#toast.visible').waitFor({ state: 'hidden' })
  for (const width of [390, 320]) {
    await page.setViewportSize({ width, height: 780 })
    await page.waitForFunction(
      () =>
        document.documentElement.scrollWidth <= window.innerWidth &&
        document.querySelector('#side').getBoundingClientRect().right <= 0,
    )
    await snap('ledger-' + width)
  }
  await page.getByText('鲜花', { exact: true }).click()
  await click('trade:delete')
  await expectBalance('¥7,970.80')
  await page.click('#top [data-act="new:income"]')
  await field('title', '奖金')
  await field('amount', '0.01')
  await save()
  await expectBalance('¥7,970.81')
  await page.setViewportSize({ width: 1366, height: 900 })
  await click('go:home')
  await page.waitForSelector('.panel-ledger')
  assert.match(await page.innerText('.panel-ledger'), /支出 ¥29\.20 · 收入 ¥8,000\.01/)
  await click('go:stats')
  await click('chart:income')
  await page.waitForSelector('h2:text("收入趋势 · 元")')
  await click('go:calendar')
  await page.waitForSelector('.agenda .row.income')
  await page.locator('.agenda .row.income .rowbody').filter({ hasText: '奖金' }).click()
  assert.equal(await page.inputValue('dialog[open] #editor [name=amount]'), '0.01')
  await page.click('dialog[open] .section-title [data-act="close"]')
  await page.locator('dialog').waitFor({ state: 'hidden' })
  console.log('Ledger smoke passed: chat, month, filters, income, expense, edit, delete, reload, mobile')
  await require('./finance-smoke.cjs')(page, snap)
}

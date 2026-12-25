const assert = require('node:assert/strict')

// 读取主烟测中的隔离账本，避免把聊天回复误当作实际入账结果。
async function finance(page, path) {
  const origin = new URL(page.url()).origin
  const response = await page.request.get(origin + '/api/finance/' + path, {
    headers: { 'X-Daybook': '1', Origin: origin },
  })
  assert.ok(response.ok(), await response.text())
  return response.json()
}

async function send(page, text) {
  await page.fill('#wx-chat textarea', text)
  await page.click('#wx-chat button')
  await page.waitForSelector('#assistant:not([aria-busy]) #wx-chat')
  return page.locator('#wx-current .wx-message').last().innerText()
}

async function confirmChat(page, text, amount, cancel = false) {
  const before = await finance(page, 'transactions')
  assert.match(await send(page, text), /确认记账/)
  assert.deepEqual(await finance(page, 'transactions'), before)
  const reply = await send(page, cancel ? '取消记账' : '确认记账')
  const after = await finance(page, 'transactions')
  if (cancel) {
    assert.match(reply, /取消/)
    assert.deepEqual(after, before)
    return
  }
  assert.equal(after.total, before.total + 1, reply)
  const added = after.items.filter((row) => !before.items.some((old) => old.id === row.id))
  assert.equal(added.length, 1)
  assert.equal(added[0].amount, amount)
  return added[0]
}

function verifyPreview({ items, method }, { today, accounts, categories, settings }) {
  const yesterday = new Date(today)
  yesterday.setUTCDate(yesterday.getUTCDate() - 1)
  const prior = yesterday.toISOString().slice(0, 10)
  const name = (list, id) => list.find((item) => item.id === id)?.name
  assert.equal(method, 'local')
  assert.equal(items.length, 4)
  const tx = items.map((item) => item.transaction)
  assert.deepEqual(tx.map((row) => row.date), [prior, prior, prior, today])
  assert.deepEqual(tx.map((row) => row.type), ['expense', 'expense', 'expense', 'income'])
  assert.deepEqual(tx.map((row) => row.amount), ['12.00', '25.00', '30.00', '8000.00'])
  assert.deepEqual(tx.map((row) => name(accounts, row.accountId)), [
    '微信零钱', '支付宝', name(accounts, settings.defaultAccountId), '银行卡',
  ])
  assert.deepEqual(tx.map((row) => name(categories, row.categoryId)), ['早餐', '午餐', '打车', '工资'])
  assert.ok(items[2].inferred.includes('accountId'))
  assert.ok(!items[0].inferred.includes('accountId'))
  for (const { transaction, inferred } of items) {
    assert.match(transaction.time, /^([01]\d|2[0-3]):[0-5]\d$/)
    assert.ok(inferred.includes('time'))
  }
}

async function draftSmoke(page, snap) {
  const before = await finance(page, 'transactions')
  const state = await finance(page, 'state')
  const open = () => page.click('[data-act="draft:open"]')
  const close = async () => {
    await page.click('dialog[open] .section-title [data-act="close"]')
    await page.locator('dialog').waitFor({ state: 'hidden' })
  }
  const preview = async (text) => {
    await open()
    await page.fill('#draft-input textarea', text)
    const [parsed] = await Promise.all([
      page.waitForResponse((r) => r.url().endsWith('/api/finance/parse')),
      page.click('#draft-input .primary'),
    ])
    assert.ok(parsed.ok(), await parsed.text())
    await page.waitForSelector('#draft-preview')
    return parsed.json()
  }
  const rows = page.locator('#draft-preview .draft-row')
  const single = await preview('上周五微信买早餐12元')
  const friday = new Date(state.today)
  friday.setUTCDate(friday.getUTCDate() - ((friday.getUTCDay() + 6) % 7) - 3)
  assert.equal(single.items[0].transaction.date, friday.toISOString().slice(0, 10))
  assert.equal(await rows.count(), 1)
  await close()
  assert.deepEqual(await finance(page, 'transactions'), before)
  await open()
  await page.click('#draft-input .line')
  await page.waitForSelector('#editor[data-trade] [name=amount]')
  await close()
  const result = await preview('昨天早上微信买早餐12元，中午支付宝吃饭25元，\n晚上打车花了30元，今天银行卡收到工资8000元。')
  verifyPreview(result, state)
  assert.equal(await rows.count(), 4)
  assert.match(await rows.nth(2).innerText(), /推断.*账户/)
  assert.deepEqual(await finance(page, 'transactions'), before)
  await snap('ledger-drafts')
  await page.setViewportSize({ width: 320, height: 780 })
  await rows.first().locator('.draft-edit').click()
  const field = (name) => rows.first().locator('[name=' + name + ']')
  await field('amount').fill('12.50')
  await field('time').fill('08:12')
  await field('merchant').fill('巷口面馆')
  await field('tags').fill('工作日，通勤')
  await field('note').fill('加蛋')
  await snap('ledger-drafts-mobile')
  assert.ok(await page.locator('dialog[open]').evaluate((el) => el.scrollWidth <= el.clientWidth))
  await rows.first().locator('.draft-edit').click()
  await rows.nth(1).locator('.draft-delete').click()
  assert.equal(await rows.count(), 3)
  assert.deepEqual(await finance(page, 'transactions'), before)
  await page.click('#draft-preview .primary')
  await page.locator('dialog').waitFor({ state: 'hidden' })
  const after = await finance(page, 'transactions')
  const added = after.items.filter((row) => !before.items.some((old) => old.id === row.id))
  assert.equal(after.total, before.total + 3)
  assert.deepEqual(added.map((row) => row.amount).sort(), ['12.50', '30.00', '8000.00'])
  const breakfast = added.find((row) => row.amount === '12.50')
  assert.equal(breakfast.time, '08:12')
  assert.equal(breakfast.merchant, '巷口面馆')
  assert.deepEqual(breakfast.tags, ['工作日', '通勤'])
  assert.equal(breakfast.note, '加蛋')
  await page.setViewportSize({ width: 1366, height: 900 })
  console.log('AI draft smoke passed: local preview, cancel, manual editor, four transactions, edit, remove, confirm')
}

module.exports = { send, confirmChat, draftSmoke }

const assert = require('node:assert/strict')

module.exports = (...args) => require('./calendar-source.cjs')(...args, 'finance',
  async ({ p, api, calendar, el, layer, ready, snap, mobile }) => {
    const { today, categories, settings } = await api('finance/state')
    const accountId = settings.defaultAccountId
    const category = direction => categories.find(c => c.enabled && c.direction === direction).id
    const day = n => new Date(Date.parse(today) + n * 86400000).toISOString().slice(0, 10)
    const due = day(3)
    for (const [type, amount] of [['income', '952.31'], ['expense', '187.63'], ['borrow', '80.00'], ['lend', '63.00']]) {
      const loan = type === 'borrow' || type === 'lend'
      await api('finance/save', {
        date: today, time: '08:30', title: '私密交易' + type, requestId: 'cal-finance-' + type,
        type, amount, accountId, includeInStats: true,
        ...(loan ? { party: '私密对象', dueDate: due } : { categoryId: category(type) }),
      })
    }
    const plan = {
      name: '私密周期', unit: 'month', interval: 1, time: '08:00', start: due, mode: 'auto',
      transaction: { type: 'expense', accountId, categoryId: category('expense'), amount: '35.79', includeInStats: true },
    }
    await api('finance/schedule/save', plan)
    await api('finance/subscriptions/save', {
      ...plan, name: '私密订阅', next: due, mode: 'remind',
      transaction: { ...plan.transaction, amount: '23.46' },
      subscription: { status: 'active', autoRenew: true, remindDays: 1, version: 0 },
    })
    await api('finance/savings/save', {
      name: '私密目标', target: '841.66', start: today, due, requestId: 'cal-finance-goal',
    })

    const snapshot = async () => {
      const { accounts, schedules, runs, loans } = await api('finance/state')
      return { accounts, schedules, runs, loans, transactions: await api('finance/transactions') }
    }
    const before = await snapshot()
    const range = 'calendar/range?from=' + today + '&until=' + day(4) + '&sources=financeSummary'
    const { items } = await api(range)
    const kinds = ['collect', 'daily', 'goal', 'repay', 'schedule', 'subscription']
    assert.deepEqual(items.map(i => i.finance.kind).sort(), kinds)
    assert.doesNotMatch(JSON.stringify(items), /私密|"(income|expense|amount)":/)
    for (const i of items) {
      const actual = i.finance.kind === 'daily'
      assert.equal(i.startDate, actual ? today : due)
      assert.equal(i.timeKind, actual ? 'business' : 'planned')
      assert.ok(i.allDay && !i.capabilities.move && !i.capabilities.edit)
    }
    const shown = (await api(range + '&showAmounts=1')).items.map(i => i.finance)
    const daily = shown.find(i => i.kind === 'daily')
    assert.equal(daily.count, 2)
    assert.equal(daily.income, '952.31')
    assert.equal(daily.expense, '187.63')
    assert.deepEqual(Object.fromEntries(shown.filter(i => i.kind !== 'daily').map(i => [i.kind, i.amount])), {
      schedule: '35.79', subscription: '23.46', repay: '80.00', collect: '63.00', goal: '841.66',
    })
    const writes = [], queries = []
    p.on('request', request => {
      const u = new URL(request.url())
      if (u.pathname.startsWith('/api/finance/') && request.method() !== 'GET') writes.push(u.pathname)
      if (u.pathname === '/api/calendar/range') queries.push(u.searchParams)
    })
    const card = kind => el('.cw-items [data-cw-open^="financeSummary:' + kind + ':"]')
    const amounts = el('[data-cw-amounts]')
    const hidden = /私密|952\.31|187\.63|35\.79|23\.46|841\.66/
    await calendar(today)
    assert.equal(await el('[data-cw-layer=finance]').isChecked(), false)
    assert.equal(await el('[data-cw-open^="financeSummary:"]').count(), 0)
    assert.ok(queries.length && queries.every(q => !q.get('sources')?.includes('finance')))
    await layer('finance')
    await card('daily').waitFor()
    assert.equal(await amounts.isChecked(), false)
    assert.equal(queries.at(-1).has('showAmounts'), false)
    assert.doesNotMatch(await el('body').innerHTML(), hidden)
    await card('daily').click()
    assert.match(await el('#cw-source').innerText(), /实际/)
    assert.doesNotMatch(await el('#cw-source').innerText(), hidden)
    await snap('hidden')
    await p.keyboard.press('Escape')
    await amounts.check()
    await ready()
    await card('daily').filter({ hasText: /952\.31.*187\.63/ }).waitFor()
    assert.equal(queries.at(-1).get('showAmounts'), '1')
    assert.ok(await card('daily').locator('.cv-when').evaluate(e=>e.scrollWidth<=e.clientWidth+1))
    await snap('actual')
    await calendar(due)
    for (const kind of kinds.filter(k => k !== 'daily')) {
      await card(kind).filter({ hasText: '计划' }).waitFor()
      assert.equal(await card(kind).count(), 1)
    }
    await card('subscription').click()
    assert.match(await el('#cw-source').innerText(), /计划.*23\.46/)
    await snap('planned')
    await p.keyboard.press('Escape')
    await layer('finance', false)
    await layer('finance')
    await card('subscription').waitFor()
    assert.equal(await amounts.isChecked(), false)
    assert.doesNotMatch(await el('body').innerHTML(), hidden)
    await mobile()
    await el('.cw-bar [data-cw=right]').click()
    await card('schedule').click()
    assert.match(await el('#cw-source').innerText(), /计划/)
    assert.doesNotMatch(await el('#cw-source').innerText(), hidden)
    await snap('mobile')
    assert.deepEqual(writes, [])
    assert.deepEqual(await snapshot(), before)
    await el('#cw-source a[href="#ledger"]').click()
    await el('.book').waitFor()
    await calendar(today)
    await el('.cw-bar [data-cw=right]').click()
    await card('daily').click()
    const read = p.waitForRequest(r=>new URL(r.url()).pathname==='/api/finance/transactions')
    await el('#cw-source a[href^="#ledger/transactions/"]').click()
    const params = new URL((await read).url()).searchParams
    assert.equal(params.get('from'), today)
    assert.equal(params.get('to'), today)
    await el('.book-row').first().waitFor()
    assert.deepEqual(writes, [])
  })

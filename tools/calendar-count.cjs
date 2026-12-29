const assert = require('node:assert/strict')

module.exports = (...args) => require('./calendar-source.cjs')(...args, 'count',
  async ({ p, api, calendar, el, layer, snap, mobile }) => {
    const day = '2026-02-17'
    const lunar = await api('countdowns/save', {
      title: '回家过年', date: '2025-01-29', repeatType: 'lunar', body: '私密备注',
    })
    const annual = await api('countdowns/save', {
      title: '书店周年', date: '2025-02-17', eventType: 'anniversary', repeatType: 'yearly',
      milestones: { enabled: true, days: [360, 365], annual: true, mode: 'elapsed' },
    })
    const key = e => 'count:' + e.id + ':' + day
    const card = (area, e) => el(area + ' [data-cw-open="' + key(e) + '"]')
    const checkRange = async () => {
      const { items } = await api('calendar/range?from=2026-02-01&until=2026-03-01&sources=count')
      assert.deepEqual(items.map(i => i.key).sort(), [key(lunar), key(annual)].sort())
      assert.doesNotMatch(JSON.stringify(items), /私密备注/)
      for (const i of items) {
        assert.ok(i.allDay && i.recurring && i.timeKind === 'target' && !i.capabilities.move)
      }
      assert.equal(items.find(i => i.key === key(annual)).countdown.milestone, '已满 365 天 · 第 1 周年')
      assert.equal(items.find(i => i.key === key(lunar)).countdown.repeatType, 'lunar')
      assert.equal((await api('calendar/density?year=2026&sources=count')).days[day], 2)
    }
    const checkCards = async area => {
      for (const e of [lunar, annual]) {
        const item = card(area, e)
        await item.waitFor()
        assert.equal(await item.count(), 1)
        assert.equal(await item.getAttribute('data-cv-move'), null)
      }
    }
    await checkRange()
    await calendar(day, 'month')
    await checkCards('.cv-month')
    await snap('month')
    await calendar(day)
    await checkCards('.cv-belt')
    await checkCards('.cw-items')
    assert.match(await card('.cw-items', annual).innerText(), /365 天.*第 1 周年/)
    await layer('count', false)
    assert.equal(await el('[data-cw-open^="count:"]').count(), 0)
    await layer('count')
    await checkCards('.cv-belt')
    await snap('all-day')

    await card('.cv-belt', lunar).click()
    await el('#modal[open] .cd-facts').getByText('私密备注').waitFor()
    await el('#modal [data-cd=edit]').click()
    assert.equal(await el('#cd-editor [name=date]').inputValue(), lunar.date)
    assert.equal(await el('#cd-editor [name=repeatType]').inputValue(), 'lunar')
    await el('#cd-editor [name=title]').fill('回家过春节')
    const saved = p.waitForResponse(r => r.url().endsWith('/api/countdowns/save') && r.request().method() === 'POST')
    await el('#cd-editor .primary').click()
    assert.equal((await saved).status(), 200)
    await card('.cv-belt', lunar).getByText('回家过春节').waitFor()
    const { events } = await api('countdowns')
    assert.equal(events.length, 2)
    const updated = events.find(e => e.id === lunar.id)
    assert.equal(updated.date, lunar.date)
    assert.equal(updated.title, '回家过春节')
    assert.equal(updated.repeatType, 'lunar')
    assert.equal(updated.body, '私密备注')
    await checkRange()

    await mobile()
    await checkCards('.cv-belt')
    await card('.cv-belt', annual).click()
    await el('#modal[open] .cd-facts').waitFor()
    assert.match(await el('#modal').innerText(), /书店周年/)
    await snap('detail')
  })

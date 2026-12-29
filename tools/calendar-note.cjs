const assert = require('node:assert/strict')

module.exports = (...args) => require('./calendar-source.cjs')(...args, 'note',
  async ({ p, api, instance, calendar, el, ready, snap, mobile }) => {
    const date = '2028-02-29'
    const next = '2028-03-01'
    const { defaultCalendarId: calendarId } = await api('calendar/preferences')
    await api('calendar/events/create', {
      instance, calendarId, requestId: 'calendar-note-event', title: '春季读书会',
      allDay: true, startDate: date, endDate: next, busy: true,
    })
    const field = k => el('#writer [name="' + k + '"]')
    const notes = el('.cw-items [data-cw-open^="note:"]')
    const linked = el('#cw-source [data-source-action^="note-"]')
    const unlink = el('#cw-source [data-source-action^="unlink-"]')
    const detail = async id => {
      const r = await api('notes/detail?id=' + id + '&instance=' + encodeURIComponent(instance))
      assert.equal(r.instance, instance)
      return r.note
    }
    const autosave = async (name, value) => {
      const saved = p.waitForResponse('**/api/save')
      await field(name).fill(value)
      const res = await saved
      assert.equal(res.status(), 200)
      await el('.writer-status').filter({ hasText: '已保存' }).waitFor()
      return res.json()
    }
    const done = async () => {
      await el('#writer [data-act=close]').click()
      await el('#writer').waitFor({ state: 'hidden' })
      await ready()
    }
    const relations = async () => {
      if (!await el('#cw-source[open]').isVisible()) {
        await el('.cv-belt [data-cw-open^="event:"]').click()
        await el('[data-editor=relations]').click()
      }
      await el('#cw-source [data-source-action=newNote]').waitFor()
    }
    const title = '读书会讨论要点'
    const body = '第一行\n第二行 · 只在写作器中读取的正文🌱'
    await calendar(date)
    await relations()
    await el('#cw-source [data-source-action=newNote]').click()
    assert.equal(await field('date').inputValue(), date)
    const created = await autosave('title', title)
    const updated = await autosave('body', body)
    assert.equal(updated.id, created.id)
    assert.equal(updated.version, created.version + 1)
    assert.equal((await detail(created.id)).body, body)
    await snap('autosaved')
    await done()
    await notes.filter({ hasText: title }).waitFor({ state: 'attached' })
    await p.reload()
    await ready()
    assert.equal(await notes.count(), 1)
    const { items } = await api('calendar/range?from=' + date + '&until=' + next + '&sources=note')
    const rows = items.filter(i => i.source === 'note')
    assert.equal(rows.length, 1)
    assert.equal(rows[0].sourceId, String(created.id))
    assert.equal(rows[0].startDate, date)
    assert.equal(rows[0].version, updated.version)
    assert.doesNotMatch(JSON.stringify(rows), /只在写作器中读取的正文/)
    await relations()
    await linked.waitFor()
    assert.equal(await linked.count(), 1)
    await snap('linked')
    await linked.click()
    assert.equal(await field('body').inputValue(), body)
    await done()
    await relations()
    const accept = d => d.accept()
    p.once('dialog', accept)
    await unlink.click()
    await unlink.waitFor({ state: 'hidden' })
    p.off('dialog', accept)
    await p.reload()
    await ready()
    await relations()
    assert.equal(await linked.count(), 0)
    assert.equal(await unlink.count(), 0)
    assert.equal((await detail(created.id)).body, body)
    // 原件再次关联，模拟服务已提交但首个响应丢失。第二次必须使用原请求号。
    await el('[data-source-action=existing]').click()
    const route='**/api/calendar/relations/link'
    const sent=[]
    p.on('request',r=>{
      if (r.url().endsWith('/api/calendar/relations/link')) sent.push(r.postDataJSON())
    })
    await p.route(route,async r=>{await r.fetch();await r.abort()},{times:1})
    await el('#cw-source button').filter({hasText:title}).click()
    const replay=p.waitForResponse(route)
    await el('[data-source-action=retry]').click()
    assert.equal((await (await replay).json()).replayed,true)
    assert.equal(sent.length,2)
    assert.deepEqual(sent[1],sent[0])
    await el('#cw-source').waitFor({state:'hidden'})
    await ready()
    await relations()
    await linked.waitFor()
    assert.equal(await linked.count(),1)
    await p.keyboard.press('Escape')

    // 同一记录被另一个会话先保存，旧版本不能覆盖新正文，草稿仍可复制。
    await notes.filter({ hasText: title }).click()
    assert.equal(await field('body').inputValue(), body)
    const foreign = await api('save', { ...await detail(created.id), body: '来自另一台设备的正文' })
    const draft = '需要保留的本地更改'
    const conflict = p.waitForResponse('**/api/save')
    await field('body').fill(draft)
    assert.equal((await conflict).status(), 409)
    await el('#writer .writer-error').waitFor()
    await el('#writer [data-act=close]').click()
    assert.equal(await field('body').inputValue(), draft)
    assert.equal((await detail(created.id)).body, foreign.body)
    await snap('conflict')
    p.once('dialog', accept)
    await el('#writer [data-act=abandon]').click()
    await el('#writer').waitFor({ state: 'hidden' })
    await ready()

    await mobile()
    await calendar(next)
    await el('.cw-bar [data-cw=right]').click()
    await el('[data-cw=note]').click()
    assert.equal(await field('date').inputValue(), next)
    const phone = await autosave('title', '手机随记')
    assert.notEqual(phone.id, created.id)
    assert.equal((await detail(phone.id)).date, next)
    await snap('mobile')
    await done()
    await p.reload()
    await ready()
    await el('.cw-bar [data-cw=right]').click()
    await notes.filter({ hasText: '手机随记' }).click()
    assert.equal(await field('title').inputValue(), '手机随记')
    assert.equal(await field('date').inputValue(), next)
    await done()
  })

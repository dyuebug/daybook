const assert = require('node:assert/strict')

// 复用 smoke 的隔离服务。单独开页，避免预期的 401、409 影响其他业务断言。
module.exports = async function taskSmoke(browser, url) {
  for (const touch of [false, true]) {
    const widths = touch ? [390, 320, 360, 412, 480] : [1366, 768, 1024, 1920]
    const page = await browser.newPage({ hasTouch: touch, isMobile: touch, viewport: { width: widths[0], height: 820 } })
    page.setDefaultTimeout(5000)
    const title = '待办回归' + widths[0]
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    page.on('dialog', d => d.type() === 'confirm' && d.message().includes('尚未添加') ? d.dismiss() : d.accept())
    const add = page.locator('#quick [data-act="new:task"]')
    const form = page.locator('#editor')
    const field = name => form.locator('[name="' + name + '"]')
    const submit = () => form.locator('.primary').click()
    const row = page.locator('.row.task').filter({ hasText: title })
    const api = async (path, data) => {
      const r = await page.request.fetch(url + '/api/' + path, {
        method: data ? 'POST' : 'GET', headers: { 'X-Daybook': '1', Origin: url }, data,
      })
      assert.ok(r.ok(), path + ' ' + r.status())
      return r.json()
    }
    try {
      // 首页仍使用记录编辑器，继续覆盖旧协议和编辑失败时的输入保护。
      await page.goto(url + '/#home')
      await add.click()
      const today = await field('date').inputValue()
      await field('title').fill(title)
      await field('date').fill('')
      await field('tag').selectOption('中优先级')
      let saves = 0, settings = 0
      page.on('request', r => {
        if (r.url().endsWith('/api/save')) saves++
        if (r.url().endsWith('/api/settings')) settings++
      })
      await field('time').fill('10:30')
      await submit()
      await form.getByText('请先选择任务日期').waitFor()
      await field('time').fill('')
      await field('date').fill('2028-02-29')
      await field('remind').check()
      await submit()
      await form.getByText('请为提醒选择时间').waitFor()
      assert.deepEqual([saves, settings], [0, 0])
      await field('date').fill(today)
      await field('remind').uncheck()
      await page.route('**/api/save', route => route.abort(), { times: 1 })
      await submit()
      await form.locator('output').filter({ hasNotText: '请为提醒' }).waitFor()
      assert.equal(await field('title').inputValue(), title)
      await page.route('**/api/save', route => route.fulfill({ status: 401, json: {} }), { times: 1 })
      await submit()
      await form.getByText(/配对已失效/).waitFor()
      assert.equal(await field('title').inputValue(), title)
      await submit()
      await row.waitFor()
      assert.equal(saves, 3)
      await page.reload()
      await row.locator('.rowbody').click()
      assert.equal(await field('date').inputValue(), today)
      assert.equal(await field('tag').inputValue(), '中优先级')
      await field('body').fill('编辑并刷新')
      await submit()
      await form.waitFor({ state: 'hidden' })
      await page.reload()
      await row.locator('.rowbody').click()
      assert.equal(await field('body').inputValue(), '编辑并刷新')
      const id = Number((await row.locator('.tick').getAttribute('data-act')).split(':')[1])
      await field('body').fill('保留冲突草稿')
      await api('check', { id, done: true })
      const conflict = page.waitForResponse(r => r.url().endsWith('/api/save') && r.status() === 409)
      await submit()
      await conflict
      await form.getByText(/已被修改/).waitFor()
      assert.equal(await field('body').inputValue(), '保留冲突草稿')
      await page.reload()
      await row.locator('.tick.on').click()
      await row.locator('.tick:not(.on)').waitFor()
      await row.locator('.tick').click()
      await row.locator('.tick.on').waitFor()
      await row.locator('.rowbody').click()
      assert.equal(await field('body').inputValue(), '编辑并刷新')
      await form.locator('.danger').click()
      await row.waitFor({ state: 'detached' })
      await page.reload()
      await add.waitFor()
      assert.equal(await row.count(), 0)
      const old = await api('save', { kind: 'task', title: '旧标签' + title, tag: '历史分类', date: today })
      await page.reload()
      await row.locator('.rowbody').click()
      await field('body').fill('保留分类')
      let release
      const held = new Promise(resolve => { release = resolve })
      await page.route('**/api/save', async route => { await held; await route.continue() }, { times: 1 })
      const sent = page.waitForRequest('**/api/save')
      await submit()
      await sent
      await page.keyboard.press('Escape')
      await add.click()
      await field('title').fill('下一条草稿')
      const pendingSave = page.waitForResponse('**/api/save')
      release()
      await pendingSave
      await row.getByText(/历史分类/).waitFor()
      const savedOld = await api('tasks/' + old.id)
      assert.equal(savedOld.body, '保留分类')
      assert.equal(savedOld.tagIds.length, 1)
      assert.equal(await field('title').inputValue(), '下一条草稿')
      await api('delete', { id: old.id })
      await page.keyboard.press('Escape')
      await page.locator('#quick input').waitFor()
      assert.equal(await page.evaluate(() => getComputedStyle(document.documentElement).backgroundColor), 'rgb(245, 247, 243)')
      const quick = page.locator('#quick input')
      const pending = new Promise(resolve => { release = resolve })
      await page.route('**/api/save', async route => { await pending; await route.continue() }, { times: 1 })
      const saving = page.waitForRequest('**/api/save')
      await quick.fill('快速新增' + title)
      await quick.press('Enter')
      await saving
      await quick.fill('下一条快速输入')
      release()
      await page.locator('.panel-task .row.task').getByText('快速新增' + title, { exact: true }).waitFor()
      assert.equal(await quick.inputValue(), '下一条快速输入')
      await workspace(page, api, widths, touch, title)
      assert.deepEqual(errors, [])
    } finally {
      await page.close()
    }
  }
  console.log('Task smoke passed: legacy editor, quick capture, autosave, retries, conflicts, reload, switch, copy, undo, trash, restore')
}

async function workspace(page, api, widths, touch, title) {
  const root = page.locator('#tasks')
  const quick = name => page.locator('#task-quick [name=' + name + ']')
  const detail = name => page.locator('#task-detail [name=' + name + ']')
  const row = id => page.locator('.tk-row[data-id="' + id + '"]')
  const read = id => api('tasks/' + id)
  const saved = status => page.locator('#task-save-state[data-status=' + status + ']').waitFor({ timeout: 12000 })
  const open = async id => {
    await row(id).locator('.tk-open').click()
    await detail('title').waitFor()
  }
  const close = async () => {
    await page.locator('#task-close').click()
    await detail('title').waitFor({ state: 'hidden' })
  }
  const selectView = async key => {
    if (touch) await page.locator('#task-nav-toggle').click()
    await page.locator('#task-nav [data-view="' + key + '"]').click()
  }
  // 先监听再触发，避免捕获到切换页面产生的 GET。
  const posted = async (suffix, action, expected = 200) => {
    const [r] = await Promise.all([
      page.waitForResponse(r => r.request().method() === 'POST' && r.url().endsWith('/api/tasks' + suffix)),
      action(),
    ])
    assert.equal(r.status(), expected, suffix + ' ' + (await r.text()).slice(0, 180))
    return r.json()
  }
  const menu = async (id, action) => {
    if (!touch) await row(id).hover()
    await row(id).locator('.tk-more').click()
    return posted('/' + id + '/' + action, () => page.locator('#task-menu [data-action=' + action + ']').click())
  }
  const showQuick = async () => {
    if (touch) await page.locator('#task-add').tap()
    await quick('title').waitFor()
  }
  const hideQuick = async () => {
    if (touch) {
      await page.keyboard.press('Escape')
      await quick('title').waitFor({ state: 'hidden' })
    }
  }

  const { today } = await api('tasks')
  const tomorrow = new Date(Date.parse(today) + 86400000).toISOString().slice(0, 10)
  await page.goto(new URL('/#task', page.url()).href)
  await root.waitFor()
  if (touch) await page.locator('#task-nav-toggle').click()
  await page.locator('#task-new-list').click()
  const listName = page.locator('#task-list-create input')
  await listName.fill('清单' + title)
  const list = await posted('/lists', () => listName.press('Enter'))
  await page.getByRole('heading', {name:list.name, exact:true}).waitFor()
  for (const [key, date, listId] of [['today', today, 1], ['tomorrow', tomorrow, 1], ['list:' + list.id, '', list.id]]) {
    await selectView(key)
    await showQuick()
    assert.equal(await quick('dueDate').inputValue(), date)
    assert.equal(await quick('listId').inputValue(), String(listId))
    await hideQuick()
  }
  await selectView('all')
  await showQuick()
  const first = '任务甲' + title + '很长的待办标题'.repeat(11)
  const second = '任务乙' + title
  let creates = 0
  page.on('request', r => {
    if (r.method() === 'POST' && r.url().endsWith('/api/tasks')) creates++
  })
  await quick('title').fill(first)
  await quick('title').dispatchEvent('compositionstart')
  await quick('title').press('Enter')
  await quick('title').dispatchEvent('compositionend')
  assert.equal(await quick('title').inputValue(), first)
  assert.equal(creates, 0, '中文输入法候选阶段不应提交')
  // 服务端已写入、浏览器却收不到响应。重试必须使用原请求号，不能生成第二条。
  let writtenId
  await page.route('**/api/tasks', async route => {
    const response = await route.fetch()
    writtenId = (await response.json()).id
    await route.abort()
  }, { times: 1 })
  await Promise.all([page.waitForEvent('requestfailed', r => r.url().endsWith('/api/tasks')), quick('title').press('Enter')])
  assert.equal(await quick('title').inputValue(), first)
  if (!touch) {
    await page.reload()
    await page.waitForFunction(value => document.querySelector('#task-quick [name=title]')?.value === value, first)
  }
  const a = await posted('', () => page.locator('#task-quick button[type=submit]').click())
  assert.equal(a.id, writtenId)
  assert.equal(a.title, first)
  assert.equal(a.dueDate, '')
  assert.equal(creates, 2)
  await page.waitForFunction(() => document.querySelector('#task-quick [name=title]')?.value === '')
  await quick('title').fill(second)
  await quick('dueDate').fill('2028-02-29')
  await quick('priority').selectOption('2')
  await quick('listId').selectOption(String(list.id))
  const b = await posted('', () => quick('title').press('Enter'))
  assert.equal(b.dueDate, '2028-02-29')
  assert.equal(b.priority, 2)
  assert.equal(b.listId, list.id)
  await hideQuick()
  await page.reload()
  await row(a.id).waitFor()
  await row(b.id).waitFor()
  assert.equal((await api('tasks?scope=active&limit=200')).items.filter(t => t.title === first).length, 1)

  await open(a.id)
  await checkLayout(page, widths)
  const revised = '已修改' + title
  await detail('title').fill(revised)
  await detail('body').fill('任务甲备注')
  await detail('priority').selectOption('3')
  await detail('status').selectOption('doing')
  await detail('listId').selectOption(String(list.id))
  await detail('estimateMinutes').fill('45')
  await detail('startDate').fill('2028-02-28')
  await detail('dueDate').fill('2028-02-29')
  await detail('allDay').uncheck()
  await detail('startTime').fill('22:30')
  await detail('dueTime').fill('08:15')
  await saved('saved')
  const expected = { title: revised, body: '任务甲备注', priority: 3, status: 'doing', listId: list.id, estimateMinutes: 45,
    startDate: '2028-02-28', startTime: '22:30', dueDate: '2028-02-29', dueTime: '08:15', allDay: false }
  const stored = await read(a.id)
  for (const key in expected) assert.equal(stored[key], expected[key], key)
  if (touch) {
    await page.locator('#task-detail .tk-more').tap()
    await page.locator('#task-menu').waitFor()
    await page.goBack()
    await page.locator('#task-menu').waitFor({state:'hidden'})
    assert.ok(await detail('title').isVisible())
    await page.goBack()
    await detail('title').waitFor({ state: 'hidden' })
    assert.ok(page.url().endsWith('#task'))
  } else await close()
  await page.reload()
  await open(a.id)
  assert.equal(await detail('body').inputValue(), expected.body)
  assert.equal(await detail('title').inputValue(), revised)
  assert.equal(await detail('dueTime').inputValue(), expected.dueTime)
  assert.equal(await detail('priority').inputValue(), '3')
  await detail('estimateMinutes').selectText()
  await page.keyboard.press('-')
  await page.locator('#task-estimate-error').waitFor()
  await detail('body').focus()
  assert.equal(await detail('estimateMinutes').inputValue(),'45')
  await detail('startTime').fill('')
  await detail('dueTime').fill('')
  await saved('saved')
  const allDay = await read(a.id)
  assert.equal(allDay.estimateMinutes,45)
  assert.ok(allDay.allDay && await detail('allDay').isChecked())
  assert.ok(await detail('remind').isDisabled())

  // 让甲的保存响应延迟至乙打开之后，分别检查界面和数据库。
  let release
  const gate = new Promise(resolve => { release = resolve })
  const endpoint = '**/api/tasks/' + a.id
  let continuing
  const delayed = route => {
    if (route.request().method() !== 'POST') return route.continue()
    continuing = gate.then(() => route.continue())
    return continuing
  }
  await page.route(endpoint, delayed)
  try {
    await Promise.all([
      page.waitForRequest(r => r.method() === 'POST' && r.url().endsWith('/api/tasks/' + a.id)),
      detail('body').fill('仅甲可见'),
    ])
    if (touch) await close()
    await open(b.id)
    await detail('body').fill('仅乙可见')
  } finally {
    release()
    await continuing
    await page.unroute(endpoint, delayed)
  }
  await saved('saved')
  assert.equal(await detail('body').inputValue(), '仅乙可见')
  assert.equal((await read(a.id)).body, '仅甲可见')
  assert.equal((await read(b.id)).body, '仅乙可见')

  const offline = '**/api/tasks/' + b.id
  const attempts = []
  await page.route(offline, route => {
    attempts.push(route.request().postDataJSON().requestId)
    return route.abort()
  })
  await detail('body').fill('断网草稿')
  await saved('error')
  assert.equal(await detail('body').inputValue(), '断网草稿')
  if (!touch) {
    await page.getByText('未能保存，请检查网络后重试', { exact: false }).first().waitFor({ timeout: 10000 })
    assert.equal(attempts.length, 3)
    assert.ok(attempts[0] && attempts.every(id => id === attempts[0]))
  }
  await page.unroute(offline)
  await page.locator('#task-retry').click()
  await saved('saved')
  assert.equal((await read(b.id)).body, '断网草稿')
  await close()

  const done = await posted('/' + b.id, () => row(b.id).locator('.tk-check').click())
  assert.equal(done.status, 'done')
  assert.ok(done.completedAt)
  const reversal = await posted('/batch', () => page.locator('#task-undo').click())
  const undone = reversal.items.find(t => t.id === b.id)
  assert.equal(undone.version, done.version + 1)
  assert.equal(undone.status, 'todo')
  assert.equal(undone.completedAt, null)
  const copy = await menu(b.id, 'copy')
  assert.notEqual(copy.id, b.id)
  assert.equal(copy.body, '断网草稿')
  if (await detail('title').isVisible()) await close()
  await row(copy.id).waitFor()
  const deleted = await menu(copy.id, 'delete')
  assert.ok(deleted.deletedAt)
  await row(copy.id).waitFor({ state: 'hidden' })
  assert.ok((await api('tasks?scope=trash')).items.some(t => t.id === copy.id))
  await selectView('trash')
  await posted('/' + copy.id + '/restore', () => row(copy.id).locator('.tk-restore').click())
  await selectView('all')
  await row(copy.id).waitFor()
  assert.equal((await read(copy.id)).body, copy.body)

  // 模拟另一个已授权页面写入新版本，待当前页面确认后才接受远端内容。
  await open(a.id)
  const current = await read(a.id)
  const otherEdit = () => api('tasks/' + a.id, { version: current.version, body: '另一端已保存' })
  if (touch) await otherEdit()
  else {
    // 开始刷新之后用户聚焦旧文本。刷新带来的新版本不能替旧文本获得写入权限。
    await page.route('**/api/tasks?*', async route => {
      await detail('body').focus()
      await otherEdit()
      await route.continue()
    }, { times:1 })
    await Promise.all([
      page.waitForResponse('**/api/tasks?*'),
      page.locator('#side [data-act="go:task"]').click(),
    ])
    await row(a.id).getByText('仅甲可见', {exact:true}).waitFor()
  }
  await posted('/' + a.id, () => detail('body').fill('本页尚未保存'), 409)
  await saved('conflict')
  assert.equal(await detail('body').inputValue(), '本页尚未保存')
  assert.equal((await read(a.id)).body, '另一端已保存')
  await page.locator('#task-discard').click()
  await page.waitForFunction(() => document.querySelector('#task-detail [name=body]')?.value === '另一端已保存')
  if (!touch) {
    // 离开时等待慢保存，期间输入新任务并在确认对话框取消离开。
    await page.route(endpoint, async route => {
      await quick('title').fill('离开等待期间新增的草稿')
      await route.continue()
    }, {times:1})
    await detail('body').fill('等待离开时自动保存')
    await Promise.all([
      page.waitForEvent('dialog', d => d.message().includes('尚未添加')),
      page.locator('#side [data-act="go:home"]').click(),
    ])
    await page.waitForURL('**/#task')
    assert.equal(await quick('title').inputValue(),'离开等待期间新增的草稿')
    await quick('title').press('Escape')
  }
  await close()
  await open(copy.id)
  const remote = await read(copy.id)
  await api('tasks/' + copy.id + '/delete', {version:remote.version})
  await posted('/' + copy.id, () => detail('body').fill('远端已删除的本地修改'), 404)
  await saved('error')
  assert.equal(await detail('body').inputValue(), '远端已删除的本地修改')
  if (!touch) {
    await page.reload()
    await page.locator('#task-notice [data-view=trash]').click()
    await row(copy.id).getByText('本地草稿').waitFor()
    await posted('/' + copy.id + '/restore', () => row(copy.id).locator('.tk-restore').click())
    await selectView('all')
    await page.locator('#task-notice [data-review]').click()
    await saved('conflict')
    assert.equal(await detail('body').inputValue(),'远端已删除的本地修改')
    assert.equal((await read(copy.id)).body,copy.body)
    const restored = await read(copy.id)
    await api('tasks/' + copy.id + '/delete',{version:restored.version})
  }
  await page.locator('#task-discard').click()
  await row(copy.id).waitFor({state:'hidden'})
  await detail('title').waitFor({state:'hidden'})
  if (touch) {
    await open(a.id)
    await page.reload()
    await row(a.id).waitFor()
    await page.waitForFunction(() => !history.state?.taskLayer && !history.state?.taskMenu)
  }
  await page.goto(new URL('/#home', page.url()).href)
  await page.locator('#quick input').waitFor()
  // checkLayout 最后停在系统深色。离开待办只清理局部样式，首页仍应跟随系统。
  assert.equal(await page.locator('body.tk-page').count(), 0)
  assert.equal(await page.evaluate(() => getComputedStyle(document.documentElement).backgroundColor), 'rgb(20, 28, 27)')
  await page.emulateMedia({ colorScheme: 'light' })
  await page.locator('html[data-theme=light]').waitFor()
  assert.equal(await page.evaluate(() => getComputedStyle(document.documentElement).backgroundColor), 'rgb(245, 247, 243)')
}

async function checkLayout(page, widths) {
  const colors = []
  for (const colorScheme of ['light', 'dark']) {
    await page.emulateMedia({ colorScheme })
    // matchMedia 的 change 事件在随后的渲染周期投递，按应用后的主题采样。
    await page.locator('html[data-theme=' + colorScheme + ']').waitFor()
    for (const width of widths) {
      await page.setViewportSize({ width, height: width === 320 ? 640 : 820 })
      if (width <= 740) {
        await page.waitForFunction(() => {
          const detail = document.querySelector('#task-detail').getBoundingClientRect()
          return Math.abs(detail.height - visualViewport.height) <= 1
        })
      }
      const layout = await page.locator('#task-detail').evaluate(d => {
        const rect = d.getBoundingClientRect()
        const list = document.querySelector('.tk-list')
        const root = document.querySelector('#tasks')
        return {
          overflow: [document.documentElement.scrollWidth - innerWidth, d.scrollWidth - d.clientWidth,
            list.scrollWidth - list.clientWidth, rect.right - innerWidth, -rect.left, rect.bottom - innerHeight, -rect.top],
          colors: [root, list].map(el => getComputedStyle(el).backgroundColor),
          targets: [...d.querySelectorAll('.tk-hit,[name=estimateMinutes]')].map(el => Math.min(el.offsetWidth,el.offsetHeight)),
        }
      })
      assert.ok(layout.overflow.every(v => v <= 1), width + '/' + colorScheme + ' overflow ' + layout.overflow)
      if (width <= 980) {
        assert.equal(layout.targets.length,3)
        assert.ok(layout.targets.every(v => v >= 44),width + ' 触控区域 ' + layout.targets)
      }
      if (width === widths[0]) colors.push(layout.colors)
    }
  }
  assert.notEqual(colors[0][0], colors[1][0])
  assert.notEqual(colors[0][1], colors[1][1])
  console.log('Task layout passed', widths, colors)
  await page.setViewportSize({ width: widths[0], height: 820 })
}

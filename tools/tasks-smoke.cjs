const assert = require('node:assert/strict')

// 复用 smoke 的隔离服务。单独开页，避免预期的 401、409 影响其他业务断言。
module.exports = async function taskSmoke(browser, url) {
  for (const touch of [false, true]) {
    const widths = touch ? [390, 320, 360, 412, 480, 768] : [1366, 1024, 1920]
    const page = await browser.newPage({ hasTouch: touch, isMobile: touch, viewport: { width: widths[0], height: 820 } })
    page.setDefaultTimeout(5000)
    const title = '待办回归' + widths[0]
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    page.on('dialog', d => d.accept())
    const add = page.locator('#view [data-act="new:task"]').first()
    const form = page.locator('#editor')
    const field = name => form.locator('[name="' + name + '"]')
    const submit = () => form.locator('.primary').click()
    const row = page.locator('.row.task').filter({ hasText: title })
    const api = async (path, data) => {
      const r = await page.request.post(url + '/api/' + path, { headers: { 'X-Daybook': '1', Origin: url }, data })
      assert.equal(r.status(), 200)
      return r.json()
    }
    try {
      await page.goto(url + '/#task')
      await add.click()
      await field('title').fill(title)
      await field('date').fill('')
      await field('tag').selectOption('中优先级')
      for (const colorScheme of ['light', 'dark']) {
        await page.emulateMedia({ colorScheme })
        for (const width of widths) {
          await page.setViewportSize({ width, height: width === 320 ? 640 : 820 })
          const layout = await page.locator('dialog[open]').evaluate(d => {
            const r = d.getBoundingClientRect()
            return [document.documentElement.scrollWidth - innerWidth, d.scrollWidth - d.clientWidth,
              r.right - innerWidth, -r.left, r.bottom - innerHeight, -r.top]
          })
          assert.ok(layout.every(v => v <= 1), width + '/' + colorScheme + ' overflow ' + layout)
        }
        const colors = await form.evaluate(f => [f.closest('dialog'), document.querySelector('.listing')].map(el => getComputedStyle(el).backgroundColor))
        const expected = colorScheme === 'dark' ? 'rgb(29, 40, 38)' : 'rgb(255, 255, 253)'
        assert.deepEqual(colors, [expected, expected])
        console.log('Task editor and list', colorScheme, widths, colors)
      }
      await page.setViewportSize({ width: widths[0], height: 820 })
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
      await field('date').fill('')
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
      assert.equal(await field('date').inputValue(), '')
      assert.equal(await field('tag').inputValue(), '中优先级')
      await field('body').fill('编辑并刷新')
      await submit()
      await row.getByText(/编辑并刷新/).waitFor()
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
      const old = await api('save', { kind: 'task', title: '旧标签' + title, tag: '历史分类' })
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
      release()
      await row.getByText(/历史分类.*保留分类/).waitFor()
      assert.equal(await field('title').inputValue(), '下一条草稿')
      await api('delete', { id: old.id })
      await page.keyboard.press('Escape')
      await page.goto(url + '/#home')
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
      await page.getByText('快速新增' + title, { exact: true }).waitFor()
      assert.equal(await quick.inputValue(), '下一条快速输入')
      assert.deepEqual(errors, [])
    } finally {
      await page.close()
    }
  }
  console.log('Task smoke passed: validation, retries, conflicts, reload, soft delete, stale responses, legacy tags')
}

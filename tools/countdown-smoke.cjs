// node tools/countdown-smoke.cjs <独立后端或单程序> [独立前端]
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const fs = require('node:fs')
const path = require('node:path')
const assert = require('node:assert/strict')
const root = path.resolve(__dirname, '..')
const base = path.join(root, 'artifacts')
fs.mkdirSync(base, { recursive: true })
const dir = fs.mkdtempSync(path.join(base, 'countdown-'))
const servers = []
async function serve(exe, args) {
  const child = spawn(path.resolve(exe), ['-port', '0', ...args], { windowsHide: true, cwd: root })
  servers.push(child)
  let timer
  try {
    return await new Promise((resolve, reject) => {
      timer = setTimeout(() => reject(new Error('启动超时')), 15000)
      child.on('error', reject)
      child.once('close', (code) => reject(new Error('服务退出 ' + code)))
      let log = ''
      child.stderr.on('data', (chunk) => {
        log += chunk
        const match = log.match(/http:\/\/127\.0\.0\.1:\d+(?=[/\s])/)
        if (match) resolve(match[0])
      })
    })
  } finally {
    clearTimeout(timer)
  }
}
async function smoke(browser, url) {
  const page = await browser.newPage({
    viewport: { width: 1366, height: 900 },
    timezoneId: 'America/Los_Angeles',
  })
  page.setDefaultTimeout(5500)
  const errors = []
  page.on('pageerror', (err) => {
    errors.push(err.message)
    console.error(err)
  })
  page.on('dialog', (d) => d.accept())
  const el = (s) => page.locator(s)
  const act = (key) => el('[data-cd="' + key + '"]').click()
  const tool = async (key) => {
    await act('tools')
    await act(key)
    await el('[data-cd=calc]').waitFor({ state: 'hidden' })
  }
  const edit = (name) => el('#modal [name="' + name + '"]')
  const close = () => el('#modal [data-act=close]').first().click()
  const find = (title) => el('.cd-card').filter({ hasText: title })
  const detail = el('.cd-dialog .cd-feature')
  const verifyMilestone = async (area, days, ...facts) => {
    assert.equal(await area.locator('.cd-number strong').innerText(), String(days))
    const text = (await area.innerText()).replace(/\s+/g, '')
    for (const fact of facts) assert.ok(text.includes(fact), `缺少 ${fact}，实际为 ${text}`)
  }
  const save = async () => {
    await el('#modal .primary').click()
    await el('dialog').waitFor({ state: 'hidden' })
  }
  const open = async (title, day) => {
    await el('#top [data-act="new:count"]').click()
    await edit('title').fill(title)
    await edit('date').fill(day)
  }
  const post = async (body) => {
    const result = await page.request.post(url + '/api/countdowns/save', {
      headers: { 'X-Daybook': '1' },
      data: body,
    })
    assert.equal(result.status(), 200)
  }
  const check = async (label) => {
    const layout = await page.evaluate(() => [
      document.documentElement.scrollWidth - innerWidth,
      ...Array.from(
        document.querySelectorAll(
          'dialog[open],.cd-open,.cd-feature,.cd-tools,.cd-dialog,.cd-number,.cd-milestone',
        ),
      ).map((e) => e.scrollWidth - e.clientWidth),
    ])
    assert.ok(Math.max(...layout) <= 1, label + ' overflow ' + layout)
  }
  const snap = async (name) => page.screenshot({ path: path.join(dir, name + '.png'), fullPage: true })
  try {
    const start = new Date('2026-12-31T18:00:00Z')
    await page.clock.install({ time: start })
    await page.clock.pauseAt(new Date('2026-12-31T18:00:01Z'))
    await page.goto(url + '/#count')
    await el('.empty [data-act="new:count"]').waitFor()
    await open('新年出发', '2027-01-01')
    await edit('eventType').selectOption('travel')
    await edit('categoryId').selectOption({ label: '生活' })
    await edit('pinned').check()
    await el('#modal summary').click()
    await edit('remind').check()
    await edit('lead').selectOption('1')
    await edit('time').fill('10:01')
    await edit('body').fill('行李 <b>清单</b> & 车票')
    await edit('showProgress').check()
    await edit('startDate').fill('2027-01-01')
    await el('#modal .primary').click()
    await el('output').filter({ hasText: '早于' }).waitFor()
    await edit('startDate').fill('2026-01-01')
    await page.route('**/api/countdowns/save', (route) => route.abort(), { times: 1 })
    await el('#modal .primary').click()
    await el('output').filter({ hasText: '网络连接失败' }).waitFor()
    assert.equal(await edit('title').inputValue(), '新年出发')
    await save()
    await find('新年出发').waitFor()
    assert.equal(await el('[name=q]').isVisible(), false)
    assert.equal(await el('[data-cd=calc]').isVisible(), false)
    await el('.cd-feature .cd-progress').filter({ hasText: '99.7%' }).waitFor()
    await el('.cd-alerts')
      .getByText(/今日提醒/)
      .waitFor()
    await page.clock.fastForward(60000)
    await el('.cd-alerts')
      .getByText(/提醒时间已到/)
      .waitFor()
    assert.equal(await el('.cd-alerts button').count(), 1)
    await el('.cd-feature').click()
    await el('.cd-facts').getByText('行李 <b>清单</b> & 车票').waitFor()
    await act('pin')
    await find('新年出发').locator('[title=置顶]').waitFor({ state: 'hidden' })
    await find('新年出发').locator('.cd-open').click()
    await act('pin')
    await find('新年出发').locator('[title=置顶]').waitFor()
    console.log('created, reminders, progress, pin/unpin')
    await tool('manage')
    await edit('category').fill('读书会')
    await el('#cd-category .primary').click()
    await el('.cd-category').filter({ hasText: '读书会' }).locator('[title=上移]').click()
    await el('#cd-category output').getByText('分类顺序已更新').waitFor()
    await el('.cd-category').filter({ hasText: '读书会' }).locator('[title=修改]').click()
    await edit('category').fill('读书日')
    await edit('color').fill('#876543')
    await el('#cd-category .primary').click()
    await el('.cd-category').filter({ hasText: '读书日' }).waitFor()
    await close()
    await open('书店周年', '2024-02-29')
    await edit('eventType').selectOption('anniversary')
    assert.equal(await el('.cd-date-label').innerText(), '纪念起始日期')
    await edit('categoryId').selectOption({ label: '读书日' })
    await el('#modal summary').click()
    assert.equal(await edit('repeatType').inputValue(), 'yearly')
    await edit('background').selectOption('image')
    const buffer = await page.screenshot({ clip: { x: 0, y: 0, width: 180, height: 130 } })
    await edit('file').setInputFiles({ name: 'photo.png', mimeType: 'image/png', buffer })
    await save()
    await find('书店周年').locator('img[src^="blob:"]').waitFor()
    let downloads = 0
    const countImage = (request) => {
      if (request.url().includes('/api/countdowns/image?')) downloads++
    }
    page.on('request', countImage)
    for (const sort of ['name', 'smart']) {
      await el('[name=sort]').selectOption(sort)
      await find('书店周年').locator('img[src^="blob:"]').waitFor()
    }
    page.off('request', countImage)
    assert.equal(downloads, 0, '排序不应重新下载已加载的缩略图')
    const anniversary = ['累计1036天', '2年10个月2天', '第3周年']
    await verifyMilestone(find('书店周年'), 59, ...anniversary, '2027-02-28')
    await find('书店周年').locator('.cd-open').click()
    await verifyMilestone(detail, 59, ...anniversary, '2027年2月28日')
    await act('copy')
    await edit('title').fill('小书店')
    await save()
    await find('小书店').locator('img[src^="blob:"]').waitFor()
    await find('小书店').locator('.cd-more button').click()
    await act('edit')
    await edit('title').fill('书店副本')
    await save()
    await find('书店副本').waitFor()
    await el('.cd-tabs').getByText('读书日').click()
    assert.equal(await el('.cd-card').count(), 2)
    await tool('manage')
    await el('.cd-category').filter({ hasText: '读书日' }).locator('[title=删除]').click()
    await el('#cd-category output').getByText('已删除分类').waitFor()
    await close()
    await find('书店副本')
      .getByText(/未分类/)
      .waitFor()
    await find('书店副本').locator('.cd-open').click()
    await act('archive')
    await find('书店副本').waitFor({ state: 'hidden' })
    await act('search')
    await el('[name=status]').selectOption('archived')
    await find('书店副本').locator('.cd-open').click()
    await act('archive')
    await find('书店副本').waitFor({ state: 'hidden' })
    await act('clear')
    await el('[name=q]').waitFor({ state: 'hidden' })
    await find('书店副本').locator('.cd-open').click()
    await act('delete')
    await find('书店副本').waitFor({ state: 'hidden' })
    await act('search')
    await el('[name=q]').fill('车票')
    assert.equal(await el('.cd-card').count(), 1)
    await el('[name=eventType]').selectOption('exam')
    await el('.empty').filter({ hasText: '没有找到相关事件' }).waitFor()
    await act('clear')
    await el('[name=q]').waitFor({ state: 'hidden' })
    assert.equal(await el('.cd-card').count(), 2)
    await tool('calc')
    await edit('mode').selectOption('ordinal')
    await act('100')
    await el('#cd-calc .primary').click()
    assert.equal(await edit('date').inputValue(), '2027-04-09')
    await close()
    console.log('categories, images, copy/edit, archive, delete, filters, calculator')
    await post({ title: '第一次远足', date: '2023-12-01', background: 'soft', icon: '🥾', color: '#95501c' })
    await post({ title: '周末看展', date: '2027-01-17', background: 'solid', icon: '🎨', color: '#75538e' })
    await post({
      title: '回家过年',
      date: '2025-01-29',
      repeatType: 'lunar',
      background: 'soft',
      icon: '🧧',
      color: '#b44031',
    })
    await post({ title: '今天的约定', date: '2026-12-31', background: 'soft', icon: '🌿' })
    await page.reload()
    await find('今天的约定').waitFor()
    await snap('desktop')
    await el('[name=sort]').selectOption('manual')
    await find('第一次远足').locator('[title=上移]').click()
    await page.waitForFunction(() => document.querySelectorAll('.cd-name b')[1]?.textContent === '第一次远足')
    await act('view')
    await page.reload()
    await el('.cd-list').waitFor()
    assert.equal(await el('[name=sort]').inputValue(), 'manual')
    await el('[name=sort]').selectOption('smart')
    await act('view')
    await open('元旦生日', '2000-01-01')
    await edit('eventType').selectOption('birthday')
    assert.equal(await el('.cd-date-label').innerText(), '出生日期')
    await save()
    const birthday = find('元旦生日')
    await birthday.waitFor()
    await verifyMilestone(birthday, 1, '26周岁', '累计9861天', '2027-01-01')
    await birthday.locator('.cd-open').click()
    await verifyMilestone(detail, 1, '26周岁', '累计9861天', '2027年1月1日')
    await page.clock.fastForward(14 * 3600000)
    await el('.cd-dialog .cd-number').filter({ hasText: '就是今天' }).waitFor()
    await verifyMilestone(detail, 0, '27周岁', '累计9862天', '2027年1月1日')
    await close()
    await verifyMilestone(birthday, 0, '27周岁', '累计9862天', '2027-01-01')
    assert.equal(await el('.cd-alerts button').count(), 0)
    await page.clock.fastForward(24 * 3600000)
    assert.equal(await el('dialog[open]').count(), 0)
    await verifyMilestone(birthday, 364, '27周岁', '累计9863天', '2028-01-01')
    console.log('birthday, anniversary and midnight rollover passed')
    await page.goto(url + '/#calendar/classic')
    await el('[data-act=jump]').first().click()
    await edit('date').fill('2027-02-28')
    await el('#jump .primary').click()
    await el('.agenda').getByText('书店周年').waitFor()
    await el('.chosen i.count').waitFor()
    await page.goto(url + '/#home')
    await el('.panel-count').getByText('新年出发').click()
    await el('.cd-facts').waitFor()
    await close()
    await page.route(
      '**/api/countdowns',
      (route) => route.fulfill({ status: 404, json: { error: '接口不存在' } }),
      { times: 2 },
    )
    await page.reload()
    await el('.panel-count').getByText('新年出发').waitFor()
    await page.goto(url + '/#count')
    await el('.empty')
      .getByText(/更新并重启/)
      .waitFor()
    await page.route('**/api/countdowns', (route) => route.abort(), { times: 1 })
    await act('retry')
    await el('.empty').getByText('加载失败，请检查连接').waitFor()
    await act('retry')
    await find('新年出发').waitFor()
    console.log('manual order, persistence, midnight, overview, retry')
    await post({ title: '很长的标题🌿'.repeat(15), date: '9998-12-31', pinned: true })
    await post({ title: '不重复的纪念日', date: '2026-01-03', eventType: 'anniversary', repeatType: 'none' })
    await post({
      title: '含起点的生日',
      date: '2000-01-03',
      eventType: 'birthday',
      repeatType: 'yearly',
      includeStartDay: true,
    })
    await post({ title: '纪念起始日', date: '2027-01-02', eventType: 'anniversary', repeatType: 'yearly' })
    for (const eventType of ['birthday', 'anniversary']) {
      await post({ title: '未来-' + eventType, date: '2027-02-01', eventType, repeatType: 'yearly' })
    }
    await page.reload()
    for (const eventType of ['birthday', 'anniversary']) {
      const future = find('未来-' + eventType)
      await verifyMilestone(future, 30, '2027-02-01')
      assert.doesNotMatch(await future.innerText(), /累计|周岁|周年/)
    }
    await find('很长的标题').waitFor()
    await verifyMilestone(
      find('不重复的纪念日'),
      364,
      '累计',
      '0年11个月30天',
      '距第1周年还有1天',
      '2027-01-03',
    )
    await verifyMilestone(
      find('含起点的生日'),
      2,
      '含起始日',
      '实际相隔1天',
      '26周岁',
      '累计9861天',
      '2027-01-03',
    )
    await verifyMilestone(find('纪念起始日'), 0, '累计0天', '0年0个月0天', '距第1周年还有365天', '2028-01-02')
    console.log('future origins, non-repeating, inclusive and first-day milestones passed')
    await tool('theme')
    await el('.cd-dark').waitFor()
    await page.clock.fastForward(300)
    await page.waitForTimeout(270)
    await check('dark')
    await snap('dark')
    await tool('theme')
    await el('.cd-dark').waitFor({ state: 'hidden' })
    const mobile = await browser.newPage({
      isMobile: true,
      hasTouch: true,
      viewport: { width: 390, height: 844 },
      timezoneId: 'America/Los_Angeles',
    })
    mobile.setDefaultTimeout(4500)
    mobile.on('pageerror', (e) => errors.push(e.message))
    await mobile.clock.install({ time: start })
    await mobile.goto(url + '/#count')
    await mobile.locator('.cd-card').first().waitFor()
    await mobile.locator('.cd-feature .cd-number').filter({ hasText: '明天' }).waitFor()
    await mobile.evaluate(() => document.fonts.ready.then(() => true))
    await mobile.waitForTimeout(300)
    for (const width of [320, 360, 390, 412, 768, 1440]) {
      await mobile.setViewportSize({ width, height: width < 500 ? 740 : 960 })
      const layout = async (label) => {
        const bad = await mobile.evaluate(() =>
          Array.from(
            document.querySelectorAll(
              'html,dialog[open],.cd-dialog,.cd-open,.cd-feature,.cd-tools,.cd-number,.cd-facts,.cd-card,.cd-milestone',
            ),
          )
            .filter((e) => e.scrollWidth - e.clientWidth > 1)
            .map((e) => e.className + ':' + e.scrollWidth + '/' + e.clientWidth),
        )
        if (bad.length) {
          await mobile.screenshot({ path: path.join(dir, 'mobile-error.png') })
          console.log(
            await mobile.evaluate(() =>
              [...document.querySelectorAll('dialog[open] *')]
                .filter((e) => e.getBoundingClientRect().right > innerWidth - 15)
                .map((e) => [e.className, e.getBoundingClientRect().right]),
            ),
          )
        }
        assert.deepEqual(bad, [], label + ' ' + width + ' ' + bad)
        const clipped = await mobile.evaluate(() =>
          [...document.querySelectorAll('.cd-card .cd-number strong, .cd-feature .cd-number strong')]
            .filter((n) => {
              const box = n.getBoundingClientRect()
              const card = n.closest('.cd-card, .cd-feature').getBoundingClientRect()
              return (
                box.left < card.left - 1 || box.right > card.right + 1 || n.scrollWidth > n.clientWidth + 1
              )
            })
            .map((n) => n.textContent),
        )
        assert.deepEqual(clipped, [], label + ' clipped digits at width ' + width)
      }
      await layout('cards')
      if (width === 320) {
        const birthdayCard = mobile.locator('.cd-card').filter({ hasText: '元旦生日' })
        await verifyMilestone(birthdayCard, 1, '26周岁', '累计9861天', '2027-01-01')
        await mobile.locator('.cd-card').filter({ hasText: '书店周年' }).locator('.cd-open').tap()
        await layout('anniversary detail')
        await verifyMilestone(mobile.locator('.cd-dialog .cd-feature'), 59, ...anniversary, '2027年2月28日')
        await mobile.locator('#modal [data-act=close]').first().tap()
      }
      if (width === 390) {
        const columns = await mobile.evaluate(() => {
          const cards = [...document.querySelectorAll('.cd-card')]
          return cards.filter((card) => card.offsetTop === cards[0].offsetTop).length
        })
        assert.equal(columns, 2, '390px phone should have two cards per row')
      }
      await mobile.evaluate(() => window.scrollTo({ top: 0, behavior: 'instant' }))
      await mobile.screenshot({ path: path.join(dir, 'width-' + width + '.png') })
      const reachable = await mobile
        .locator('.cd-card')
        .last()
        .evaluate((card) => {
          window.scrollTo({ top: document.documentElement.scrollHeight, behavior: 'instant' })
          const { left, width, bottom } = card.getBoundingClientRect()
          const hit = document.elementFromPoint(left + width / 2, bottom - 5)
          window.scrollTo({ top: 0, behavior: 'instant' })
          return card.contains(hit)
        })
      assert.ok(reachable, 'last card obstructed at width ' + width)
      await mobile.locator('[data-cd=view]').tap()
      await layout('list')
      await mobile.locator('.cd-card').filter({ hasText: '很长的标题' }).locator('.cd-open').tap()
      await layout('detail')
      await mobile.locator('[data-cd=edit]').tap()
      await mobile.locator('summary').tap()
      await layout('editor')
      await mobile.locator('#modal [data-act=close]').first().tap()
      await mobile.locator('[data-cd=view]').tap()
    }
    await mobile.close()
    await check('desktop')
    assert.deepEqual(errors, [])
    console.log('6 sizes, touch, two-column cards, long numbers, menus, desktop and dark passed')
  } catch (err) {
    await snap('failure')
    console.log((await el('body').innerText()).slice(-750))
    throw err
  }
}
// 使用独立页面和时钟，覆盖从概览打开无时间格子的详情，以及多次切换路由。
async function lifecycle(browser, url) {
  const page = await browser.newPage({ timezoneId: 'Asia/Shanghai' })
  page.setDefaultTimeout(6000)
  const errors = []
  const requests = []
  page.on('pageerror', (e) => errors.push(e.message))
  let unreadPolls = 0
  page.on('request', (r) => {
    const { pathname, search } = new URL(r.url())
    if (r.method() === 'GET' && pathname === '/api/tasks/alerts' && search === '?unread=1') {
      unreadPolls++
    } else requests.push(pathname)
  })
  const el = (selector) => page.locator(selector)
  const go = async (name, ready) => {
    await page.goto(url + '/#' + name)
    await el(ready).first().waitFor()
  }
  const header = '#top [data-act="new:count"]'
  const form = el('#cd-editor')
  const field = (name) => form.locator('[name=' + name + ']')
  const title = '跨年回填测试'
  const row = el('.cd-card').filter({ hasText: title })
  const data = { title, date: '2027-01-01', pinned: true, remind: true, time: '09:18', reminderDays: 12 }
  const result = await page.request.post(url + '/api/countdowns/save', {
    headers: { 'X-Daybook': '1' },
    data,
  })
  assert.equal(result.status(), 200)
  await page.clock.install({ time: new Date('2026-12-31T23:59:55+08:00') })
  await page.clock.pauseAt(new Date('2026-12-31T23:59:59+08:00'))
  await go('home', '.panel-count')
  await el('.panel-count').getByText(title).click()
  const number = el('#modal .cd-number strong')
  assert.equal(await number.innerText(), '1')
  assert.equal(await el('#modal .cd-time-grid').count(), 0)
  await page.clock.fastForward(2000)
  assert.equal(await number.innerText(), '0')
  await page.keyboard.press('Escape')
  // 只观察之后注册的长定时器和带 AbortSignal 的全局监听，排除全站常驻刷新。
  await page.evaluate(() => {
    const pending = new Set()
    const signals = []
    const schedule = window.setTimeout.bind(window)
    const cancel = window.clearTimeout.bind(window)
    window.setTimeout = (fn, delay, ...args) => {
      const id = schedule(fn, delay, ...args)
      if (delay >= 60000) pending.add(id)
      return id
    }
    window.clearTimeout = (id) => {
      pending.delete(id)
      cancel(id)
    }
    for (const target of [window, document]) {
      const add = target.addEventListener.bind(target)
      target.addEventListener = (type, fn, options) => {
        if (options?.signal) signals.push(options.signal)
        add(type, fn, options)
      }
    }
    window.countResources = () => [pending.size, signals.filter((s) => !s.aborted).length]
  })
  const resources = () => page.evaluate(() => window.countResources())
  let active
  for (let i = 0; i < 3; i++) {
    await go('count', '.cd-card')
    const current = await resources()
    assert.equal(current[0], 1)
    assert.ok(current[1] > 0)
    if (active) assert.deepEqual(current, active)
    active = current
    await go('home', '.panel-count')
    assert.deepEqual(await resources(), [0, 0])
  }
  await go('count', '.cd-card')
  requests.length = 0
  unreadPolls = 0
  await page.clock.fastForward(125000)
  // fastForward 对每个到期计时器只触发一次，包括全局未读提醒轮询。
  assert.ok(unreadPolls <= 1, '全局未读提醒轮询重复绑定')
  assert.deepEqual(
    requests.filter((s) => s.startsWith('/api/') && !s.endsWith('/image')),
    [],
  )
  const refreshed = page.waitForResponse(url + '/api/countdowns')
  await page.evaluate(() => {
    for (let i = 0; i < 3; i++) window.dispatchEvent(new Event('focus'))
  })
  await refreshed
  assert.equal(requests.filter((s) => s === '/api/info').length, 1)
  assert.equal(requests.filter((s) => s === '/api/countdowns').length, 1)
  console.log('midnight without grid, 3 mount cycles, idle and focus requests passed', active)
  await row.locator('.cd-open').click()
  await el('[data-cd=edit]').click()
  await form.locator('summary').click()
  assert.equal(await field('lead').inputValue(), 'custom')
  assert.equal(await field('time').inputValue(), data.time)
  assert.equal(await field('reminderDays').inputValue(), '12')
  await field('reminderDays').fill('5000')
  await field('remind').uncheck()
  await form.locator('.primary').click()
  await el('dialog').waitFor({ state: 'hidden' })
  await row.locator('[title*="提前"]').waitFor({ state: 'detached' })
  await row.locator('.cd-open').click()
  await el('[data-cd=edit]').click()
  assert.equal(await field('remind').isChecked(), false)
  assert.equal(await field('reminderDays').inputValue(), '12')
  await page.keyboard.press('Escape')
  await el(header).click()
  await field('title').fill('慢保存测试')
  let release
  const pending = new Promise((resolve) => {
    release = resolve
  })
  await page.route(
    '**/api/countdowns/save',
    async (route) => {
      await pending
      await route.continue()
    },
    { times: 1 },
  )
  await form.locator('.primary').click()
  await page.keyboard.press('Escape')
  await el(header).click()
  await field('title').fill('第二份草稿')
  release()
  await el('.cd-card').filter({ hasText: '慢保存测试' }).waitFor()
  assert.ok(await form.isVisible())
  assert.equal(await field('title').inputValue(), '第二份草稿')
  await page.keyboard.press('Escape')
  await page.route(
    '**/api/countdowns',
    (route) =>
      route.fulfill({
        status: 502,
        contentType: 'text/html',
        body: 'Bad Gateway',
      }),
    { times: 1 },
  )
  await page.reload()
  await el('[data-cd=retry]').waitFor()
  assert.match(await el('#toast').innerText(), /检查网络/)
  for (const selector of [header, '[data-cd=search]', '[data-cd=manage]', '[data-cd=work-calendar]'])
    assert.ok(await el(selector).isDisabled())
  await el('[data-cd=retry]').click()
  await row.waitFor()
  assert.ok(await el(header).isEnabled())
  assert.deepEqual(errors, [])
  await page.close()
  console.log('hidden reminder input, delayed save, 502 recovery and entry guards passed')
}
async function main() {
  console.log(dir)
  const backend = await serve(process.argv[2] || path.join(root, 'daybook.exe'), ['-data', dir])
  const url = process.argv[3] ? await serve(process.argv[3], ['-api-port', new URL(backend).port]) : backend
  const browser = await chromium.launch({ channel: 'msedge', headless: true })
  try {
    await smoke(browser, url)
    await lifecycle(browser, url)
  } finally {
    await browser.close()
  }
}
main()
  .catch((e) => {
    console.error(e)
    process.exitCode = 1
  })
  .finally(() => servers.forEach((c) => c.kill()))

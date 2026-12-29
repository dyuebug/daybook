// 只接受 artifacts 子目录中的单程序，或同一批次的后端与分离前端。
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { start, client } = require('./habit-home-smoke.cjs')
const root = fs.realpathSync(path.join(__dirname, '../artifacts'))
const bins = process.argv.slice(2).map((f) => fs.realpathSync(f))
assert.ok(
  [1, 2].includes(bins.length) &&
    bins.every(
      (f) => f.startsWith(root + path.sep) && path.dirname(f) === path.dirname(bins[0]) && path.dirname(f) !== root,
    ),
)
const dir = fs.mkdtempSync(path.join(root, 'routing-'))
const children = []
async function service(file, args) {
  const proc = spawn(file, ['-port', '0', ...args], { cwd: dir, windowsHide: true })
  children.push(proc)
  return start(proc)
}
async function main() {
  let browser
  try {
    let url = await service(bins[0], ['-data', dir])
    if (bins.length === 2)
      url = await service(bins[1], [
        '-dir',
        path.join(path.dirname(bins[1]), 'frontend'),
        '-api-port',
        new URL(url).port,
      ])
    const api = client(url)
    const { today } = await api('info')
    browser = await chromium.launch({ channel: 'msedge' })
    const p = await browser.newPage({ serviceWorkers: 'block', viewport: { width: 1366, height: 768 } })
    const errors = []
    p.on('pageerror', (e) => errors.push(e.message))
    p.setDefaultTimeout(6000)
    const ready = async (key, selector) => {
      await p.waitForFunction(
        async ([key, selector]) => {
          const { s } = await import('/shared/state.js')
          const { currentPage } = await import('/app/navigation.js')
          return (
            s.page === key &&
            !currentPage().view.busy &&
            document.querySelector('#top h1') &&
            document.querySelector(selector)
          )
        },
        [key, selector],
      )
      await p.locator(selector).first().waitFor()
    }
    const goto = async (route, key, selector) => {
      await p.goto(url + '/#' + route)
      await ready(key, selector)
    }
    const home = '#quick-title'
    const list = '#view .listing'
    const settings = '#goal input'
    const keys = {
      home,
      calendar: '#cw',
      stats: '#view [data-act="go:insights"]',
      task: '#tasks:not(.te-page)',
      ...Object.fromEntries(['focus', 'habit', 'insights'].map((k) => [k, '#tasks .te-content:not([hidden])'])),
      ...Object.fromEntries(
        ['habit-stats', 'streak', 'awards', 'habit-notices'].map((k) => [
          k,
          '#habit-report .hr-content:not([aria-busy])',
        ]),
      ),
      health: '#health-page .hp-content:not([aria-busy])',
      ...Object.fromEntries(['water', 'med', 'weight', 'sport', 'expense', 'income', 'search'].map((k) => [k, list])),
      count: '#view.countdown [data-cd]',
      note: '.memo',
      knowledge: '.kb-shelf-blank',
      ledger: '.book-nav',
      assistant: '#assistant',
      settings,
    }
    await goto('home', 'home', home)
    assert.deepEqual(
      (await p.evaluate(async () => Object.keys((await import('/shared/state.js')).meta))).sort(),
      Object.keys(keys).sort(),
    )

    // 地址切换不应触发保存，返回时应保留同实例、同日期的未提交标题。
    await p.fill(home, '跨页未提交')
    await goto('water', 'water', list)
    await p.goBack()
    await ready('home', home)
    assert.equal(await p.inputValue(home), '跨页未提交')
    await p.goForward()
    await ready('water', list)
    await p.goBack()
    await ready('home', home)
    await p.fill(home, '')
    assert.equal((await api('list?kind=task&day=' + today)).length, 0)
    const release = Promise.withResolvers()
    await p.route(
      '**/api/save',
      async (route) => {
        const response = await route.fetch()
        await release.promise
        await route.fulfill({ response })
      },
      { times: 1 },
    )
    try {
      const started = p.waitForRequest('**/api/save')
      await p.fill(home, '已确认的跨页提交')
      await p.press(home, 'Enter')
      await started
      await goto('water', 'water', list)
    } finally {
      release.resolve()
    }
    await p.locator('#toast[data-kind=success]').waitFor()
    await p.goBack()
    await ready('home', home)
    assert.equal(await p.inputValue(home), '')
    assert.equal((await api('list?kind=task&day=' + today)).length, 1)
    console.log('PASS history and quick drafts')

    await goto('settings', 'settings', settings)
    await p.fill(settings, '2390')
    const rejectLeave = async (hash, input, value) => {
      const dialog = p.waitForEvent('dialog')
      const navigation = p.evaluate(() => {
        location.hash = 'water'
      })
      const warning = await dialog
      assert.equal(warning.type(), 'confirm')
      await warning.dismiss()
      await navigation
      await p.waitForURL('**/#' + hash)
      assert.equal(await p.inputValue(input), value)
    }
    await rejectLeave('settings', settings, '2390')
    assert.notEqual((await api('info')).goal, 2390)
    await p.fill(settings, String((await api('info')).goal))
    const model = '#model-service [name=name]'
    await p.fill(model, '模型未提交')
    await rejectLeave('settings', model, '模型未提交')
    await p.click('[data-am=close]')
    console.log('PASS settings leave refusal and unchanged storage')

    let reads = 0
    const track = (r) => {
      if (r.url().includes('/api/list?')) reads++
    }
    p.on('request', track)
    for (let i = 0; i < 30; i++) {
      const route = i % 2 ? 'weight' : 'water'
      await goto(route, route, list)
    }
    p.off('request', track)
    assert.equal(reads, 30)
    const gate = Promise.withResolvers()
    await p.route(
      '**/api/list?*',
      async (route) => {
        await gate.promise
        await route.continue()
      },
      { times: 1 },
    )
    try {
      const started = p.waitForRequest('**/api/list?*')
      await p.evaluate(() => {
        location.hash = 'water'
      })
      await started
      await goto('settings', 'settings', settings)
    } finally {
      gate.resolve()
    }
    await p.locator('#model-service').waitFor()
    assert.equal(await p.locator(list).count(), 0)
    console.log('PASS 30 transitions, 30 list reads and delayed read cancellation')
    for (const [key, selector] of Object.entries(keys)) {
      console.log('route', key)
      await goto(key, key, selector)
      await p.reload()
      await ready(key, selector)
    }
    console.log('PASS all top-level routes and reload')
    await goto('invalid-key', 'home', home)
    await goto('insights/2030-01-10/2030-01-02', 'home', home)
    await goto('calendar/classic', 'calendar', '.grid')
    await goto('calendar/week/2030-05-16', 'calendar', '#cw')
    await p.reload()
    await ready('calendar', '#cw')
    assert.equal(new URL(p.url()).hash, '#calendar/week/2030-05-16')
    await p.goBack()
    await ready('calendar', '.grid')
    await p.goForward()
    await ready('calendar', '#cw')
    assert.equal(new URL(p.url()).hash, '#calendar/week/2030-05-16')
    await goto('health/water/' + today, 'health', keys.health)
    await goto('ledger/transactions/' + today, 'ledger', keys.ledger)
    await goto('task/inbox', 'task', '#tasks [data-view=inbox][aria-current=page]')
    await p.reload()
    await ready('task', '#tasks [data-view=inbox][aria-current=page]')
    const title = '#task-quick [name=title]'
    await p.fill(title, '收集箱未添加')
    await rejectLeave('task/inbox', title, '收集箱未添加')
    await p.fill(title, '')
    const inbox = await p.locator('#tasks').elementHandle()
    await p.evaluate(() => {
      location.hash = 'task'
    })
    await p.waitForFunction((el) => !el.isConnected, inbox)
    await ready('task', keys.task)
    // 使用同一轮两个目标覆盖等待离页的窗口，确保最终地址与页面相符。
    await p.evaluate(async () => {
      const { navigate } = await import('/app/navigation.js')
      history.replaceState(null, '', '#water')
      const first = navigate('water')
      history.replaceState(null, '', '#weight')
      await Promise.all([first, navigate('weight')])
    })
    await ready('weight', list)
    assert.equal(new URL(p.url()).hash, '#weight')
    console.log('PASS invalid fallback, calendar, health, ledger, inbox and simultaneous leave')
    await goto('knowledge', 'knowledge', keys.knowledge)
    const create = async (action, field, value, path) => {
      await p
        .locator('[data-kb="' + action + '"]:visible')
        .first()
        .click()
      await p.fill('form input[name=' + field + ']:visible', value)
      const response = p.waitForResponse('**/api/knowledge/' + path)
      await p.locator('form button[type=submit]:visible').click()
      const res = await response
      assert.ok(res.ok())
      return res.json()
    }
    const book = await create('new-book', 'name', '路由验证', 'books/save')
    await p.locator('.kb-intro').waitFor()
    const doc = await create('new-doc', 'title', '独立文档定位', 'documents/create')
    const hash = 'knowledge/' + book.id + '/' + doc.id
    const heading = '.kb-title h2'
    await p.waitForURL('**/#' + hash)
    await p.locator(heading).waitFor()
    await p.reload()
    await ready('knowledge', heading)
    assert.equal(await p.textContent(heading), '独立文档定位')
    await goto('home', 'home', home)
    await p.goBack()
    await ready('knowledge', heading)
    assert.equal(await p.textContent(heading), '独立文档定位')
    assert.equal(new URL(p.url()).hash, '#' + hash)
    assert.deepEqual(errors, [])
    console.log('PASS knowledge document reload and back, page errors 0')
  } finally {
    await browser?.close()
    for (const proc of children.reverse()) if (proc.pid && proc.exitCode === null) proc.kill()
  }
}
main().catch((e) => {
  console.error(e)
  process.exitCode = 1
})

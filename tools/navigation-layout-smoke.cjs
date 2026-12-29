// 只接受 artifacts 子目录中的单程序，或同一批次的后端与分离前端。
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { start } = require('./habit-home-smoke.cjs')
const root = fs.realpathSync(path.join(__dirname, '../artifacts'))
const bins = process.argv.slice(2).map((f) => fs.realpathSync(f))
assert.ok(
  [1, 2].includes(bins.length) &&
    bins.every(
      (f) => f.startsWith(root + path.sep) && path.dirname(f) === path.dirname(bins[0]) && path.dirname(f) !== root,
    ),
)
const dir = fs.mkdtempSync(path.join(root, 'nav-layout-'))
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
    browser = await chromium.launch({ channel: 'msedge' })
    const p = await browser.newPage({ serviceWorkers: 'block', viewport: { width: 1366, height: 768 } })
    const errors = []
    p.on('pageerror', (e) => errors.push(e.message))
    p.setDefaultTimeout(6000)
    console.log('导航测试目录', dir)
    const click = (selector) => p.locator(selector).click()
    const link = (key) => '#side [data-act="go:' + key + '"]'
    const selected = (key) => p.locator(link(key) + '[aria-current=page]').waitFor({ state: 'attached' })
    const shot = async (name) => {
      await p.evaluate(() =>
        Promise.all(
          document
            .getAnimations()
            .filter((a) => a.playState === 'running' && a.effect?.getTiming().iterations !== Infinity)
            .map((a) => a.finished.catch(() => {})),
        ),
      )
      await p.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))))
      await p.screenshot({ path: path.join(dir, name + '.png') })
    }
    const menu = '#bottom [data-act=menu]'
    const change = (key, action) => click('[data-key="' + key + '"] [data-change=' + action + ']')
    const verifyMobile = async (keys) =>
      assert.deepEqual(
        await p.locator('#bottom [data-act]').evaluateAll((all) => all.map((el) => el.dataset.act)),
        keys,
      )
    const prefs = () => p.evaluate(() => JSON.parse(localStorage.getItem('daybook.navigation.v1')))
    const fit = async () =>
      assert.ok(
        await p.evaluate(() =>
          [
            document.documentElement,
            document.querySelector('#nav-editor .nav-scroll'),
            document.querySelector('#side nav'),
          ].every((el) => !el || el.scrollWidth <= el.clientWidth + 1),
        ),
      )
    await p.goto(url + '/#home')
    await selected('home')
    await p.locator('#quick-title').waitFor()
    const routes = await p.locator('#side [data-act^="go:"]').evaluateAll((all) => all.map((x) => x.dataset.act))
    assert.equal(new Set(routes).size, 28)
    assert.equal(routes.length, 28)
    await shot('desktop')
    await click(link('task/inbox'))
    await p.waitForSelector('#tasks [data-view=inbox][aria-current=page]')
    const old = await p.locator('#tasks').elementHandle()
    await click('#task-views [data-view=all]')
    await selected('task')
    assert.equal(new URL(p.url()).hash, '#task')
    await click('#task-views [data-view=inbox]')
    await selected('task/inbox')
    assert.equal(new URL(p.url()).hash, '#task/inbox')
    await p.setViewportSize({ width: 375, height: 760 })
    for (const [view, route] of [['all', 'task'], ['inbox', 'task/inbox']]) {
      await click('#task-nav-toggle')
      await click('#task-views [data-view=' + view + ']')
      await p.waitForFunction((key) => !history.state?.taskLayer && location.hash === '#' + key, route)
      await selected(route)
      assert.ok(await old.evaluate((el) => el.isConnected))
    }
    await p.setViewportSize({ width: 1366, height: 768 })
    assert.ok(await old.evaluate((el) => el.isConnected))
    await click('#task-calendar-switch')
    await p.locator('#tk-calendar-body:not([aria-busy]) > *').first().waitFor()
    await p.reload()
    await selected('task/inbox')
    await p.locator('#tk-calendar-body:not([aria-busy]) > *').first().waitFor()
    assert.equal(new URL(p.url()).hash, '#task/inbox')
    await click('#task-calendar-list')
    await click(link('home'))
    await selected('home')
    const fold = p.locator('[data-fold=life]')
    await fold.focus()
    await p.keyboard.press('Enter')
    await p.locator(link('health')).waitFor({ state: 'hidden' })
    await click('[data-rail]')
    await p.locator(link('health')).waitFor()
    assert.equal(await p.locator('#side').evaluate((el) => el.offsetWidth), 68)
    await shot('rail')
    await p.reload()
    await selected('home')
    assert.equal(await p.locator('#side').evaluate((el) => el.offsetWidth), 68)
    await click('[data-rail]')
    assert.equal(await fold.getAttribute('aria-expanded'), 'false')
    await fold.click()
    // 显式选择展开时，高密度页面也需要给完整侧栏留出空间。
    for (const width of [1024, 1366]) {
      await p.setViewportSize({ width, height: 768 })
      for (const [route, selector] of [
        ['task', '#task-views'],
        ['calendar', '#cw'],
        ['knowledge', '.kb-shelf-blank'],
        ['ledger', '.book-nav'],
        ['home', '#quick-title'],
      ]) {
        await click(link(route))
        await selected(route)
        await p.locator(selector).first().waitFor()
        await fit()
        const layout = await p.evaluate(() => ({
          side: document.querySelector('#side').offsetWidth,
          overflow: ['#top', 'main', '#view'].filter((key) => {
            const el = document.querySelector(key)
            return el.scrollWidth > el.clientWidth + 1
          }),
        }))
        assert.ok(layout.side > 68, route + ' 展开侧栏 ' + width)
        assert.deepEqual(layout.overflow, [], route + ' 页面宽度 ' + width)
      }
    }
    console.log('PASS expanded workspaces at 1024 and 1366')
    await click('[data-custom]')
    await change('water', 'pin')
    await change('water', 'up')
    await change('weight', 'hide')
    await p.selectOption('[data-slot="0"]', 'water')
    await p.selectOption('[data-slot="1"]', 'calendar')
    await fit()
    await shot('custom')
    await click('[data-change=save]')
    await p.locator('#nav-editor').waitFor({ state: 'detached' })
    assert.deepEqual((await prefs()).pins, ['home', 'task/inbox', 'calendar', 'water', 'task'])
    await p.reload()
    await selected('home')
    assert.equal(await p.locator(link('weight')).count(), 0)
    assert.equal(await p.locator('#nav-pins [data-act="go:water"]').count(), 1)
    await p.goto(url + '/#weight')
    await p.locator('.listing [data-act="new:weight"]').first().waitFor()
    await click('[data-custom]')
    await click('[data-change=reset]')
    await p.keyboard.press('Escape')
    assert.deepEqual((await prefs()).hidden, ['weight'])
    console.log('PASS rail, groups, pins, reorder, hidden deep link, cancel, reload')
    await p.setViewportSize({ width: 320, height: 700 })
    await verifyMobile(['go:water', 'go:calendar', 'new:choose', 'go:task', 'menu'])
    await click('#bottom .nav-add')
    await p.locator('.chooser').waitFor()
    await p.keyboard.press('Escape')
    await p.locator('#modal[open]').waitFor({ state: 'detached' })
    await click(menu)
    await p.locator('#side[aria-modal=true]').waitFor()
    assert.equal(await p.locator('main[inert],#bottom[inert]').count(), 2)
    await fit()
    await shot('mobile')
    await p.goBack()
    await p.locator('body.open').waitFor({ state: 'hidden' })
    assert.equal(await p.evaluate(() => document.activeElement.dataset.act), 'menu')
    await p.goForward()
    await p.locator('#side[aria-modal=true]').waitFor()
    await click('[data-custom]')
    await fit()
    await shot('mobile-settings')
    await click('[data-change=reset]')
    await click('[data-change=save]')
    await click('#side .brand')
    await selected('home')
    await p.locator('#quick-title').waitFor()
    await verifyMobile(['go:home', 'go:task', 'new:choose', 'go:calendar', 'menu'])
    await p.locator('#quick-title').focus()
    await p.evaluate(() => {
      Object.defineProperty(visualViewport, 'height', { value: innerHeight - 260, configurable: true })
      visualViewport.dispatchEvent(new Event('resize'))
    })
    assert.ok(await p.locator('#bottom').isHidden())
    await p.evaluate(() => {
      delete visualViewport.height
      visualViewport.dispatchEvent(new Event('resize'))
    })
    assert.ok(await p.locator('#bottom').isVisible())
    assert.deepEqual((await prefs()).hidden, [])
    assert.equal(await p.locator('main[inert],#bottom[inert]').count(), 0)
    await p.goBack()
    await p.locator('.listing [data-act="new:weight"]').first().waitFor()
    assert.equal(await p.locator('body.open').count(), 0)
    await click(menu)
    await p.reload()
    await p.locator('.listing').waitFor()
    await p.locator('body.open').waitFor({ state: 'hidden' })
    await p.waitForFunction(() => !history.state?.daybookMenu)
    await click(menu)
    await p.keyboard.press('Escape')
    await p.locator('body.open').waitFor({ state: 'hidden' })
    console.log('PASS mobile actions, menu, inert, focus, back, forward, reset')
    await p.evaluate(() =>
      localStorage.setItem(
        'daybook.navigation.v1',
        JSON.stringify({
          pins: ['__proto__', 'invalid'],
          hidden: ['home', 'task', 'calendar'],
          mobile: ['task', 'task', 'bad'],
          order: null,
        }),
      ),
    )
    await p.reload()
    await selected('weight')
    assert.equal(await p.locator('#bottom button').count(), 5)
    await p.route('**/api/info', async (route) => {
      const response = await route.fetch()
      await route.fulfill({ response, json: { ...(await response.json()), local: false } })
    })
    await p.goto(url + '/#assistant')
    await p.reload()
    await p.locator('#quick-title').waitFor()
    assert.equal(await p.locator(link('assistant')).count(), 0)
    await click(menu)
    await click('[data-custom]')
    assert.equal(await p.locator('[data-key=assistant]').count(), 0)
    await p.keyboard.press('Escape')
    await p.locator('#nav-editor').waitFor({ state: 'detached' })
    await p.evaluate(() => {
      const set = Storage.prototype.setItem
      Storage.prototype.setItem = function (key, value) {
        if (key === 'daybook.navigation.v1') throw new DOMException('禁止存储', 'SecurityError')
        return set.call(this, key, value)
      }
    })
    await click('[data-custom]')
    await click('[data-change=save]')
    await p.locator('#toast[data-kind=warning]').filter({ hasText: '仅本次有效' }).waitFor()
    console.log('PASS damaged settings, storage refusal and paired interface filtering')
    assert.deepEqual(errors, [])
  } finally {
    await browser?.close()
    for (const proc of children.reverse()) if (proc.pid && proc.exitCode === null) proc.kill()
  }
}
main().catch((e) => {
  console.error(e)
  process.exitCode = 1
})

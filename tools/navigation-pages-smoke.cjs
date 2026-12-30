// node tools/navigation-pages-smoke.cjs <artifacts 子目录中的单程序或后端> [同批分离前端]
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { start, client } = require('./habit-home-smoke.cjs')

const root = fs.realpathSync(path.join(__dirname, '../artifacts'))
const bins = process.argv.slice(2).map((file) => fs.realpathSync(file))
assert.ok(
  [1, 2].includes(bins.length) &&
    bins.every(
      (file) =>
        file.startsWith(root + path.sep) && path.dirname(file) === path.dirname(bins[0]) && path.dirname(file) !== root,
    ),
)
const dir = fs.mkdtempSync(path.join(root, 'navigation-pages-'))
const children = []
const title = '导航测试 · 核对本周计划'

// 用内容节点确认对应工作区已呈现。先访问日历再返回首页，避免把启动页误计为导航成功。
const pages = {
  calendar: '#cw .cw-body',
  'calendar/classic': '.grid .now',
  home: '#quick-title',
  projects: '[data-links-page=projects]',
  goals: '[data-links-page=goals]',
  tags: '[data-links-page=tags]',
  inbox: '[data-links-page=inbox]',
  notifications: '.nc [data-section=inbox]',
  stats: '.totals',
  insights: '.te-content:not([hidden]) > :visible',
  task: '#tasks:not(.te-page) .tk-list',
  'task/inbox': '#tasks #task-heading:text-is("收集箱")',
  focus: '.te-content:not([hidden]) > :visible',
  habit: '.te-content:not([hidden]) > :visible',
  'habit-stats': '.hr-content:not([aria-busy]) > :visible',
  streak: '.hr-content:not([aria-busy]) > :visible',
  awards: '.hr-content:not([aria-busy]) > :visible',
  'habit-notices': '.hr-content:not([aria-busy]) > :visible',
  health: '.hp-content:not([aria-busy]) > :visible',
  med: '.listing [data-act="new:med"]',
  water: '.listing [data-act="new:water"]',
  weight: '.listing [data-act="new:weight"]',
  sport: '.listing [data-act="new:sport"]',
  count: '.cd-tabs',
  note: '.memo-list',
  knowledge: '.kb-shelf',
  ledger: '.book-nav',
  'ledger/accounts': '[data-act="accounts:new"]',
  expense: '.listing [data-act="new:expense"]',
  income: '.listing [data-act="new:income"]',
  settings: '.sc:is([data-section=index],[data-section=overview]) .sc-search',
  search: '.listing[aria-label="搜索结果"]',
  assistant: '#assistant:not([aria-busy]) .wx-page > :first-child',
}

async function launch(file, args) {
  const proc = spawn(file, ['-port', '0', ...args], { cwd: dir, windowsHide: true })
  children.push(proc)
  return start(proc)
}

async function traverse(browser, url, width, height, colorScheme) {
  const mobile = width <= 980
  const page = await browser.newPage({
    viewport: { width, height },
    colorScheme,
    serviceWorkers: 'block',
    hasTouch: mobile,
  })
  page.setDefaultTimeout(6500)
  const errors = []
  page.on('pageerror', (err) => errors.push(err.message))
  page.on('response', (res) => {
    if (res.status() >= 400) errors.push([res.status(), new URL(res.url()).pathname])
  })
  const activate = async (selector) => {
    const control = page.locator(selector)
    if (mobile) await control.tap()
    else await control.click()
  }
  const shot = async (name) =>
    page.screenshot({ path: path.join(dir, width + '-' + name.replaceAll('/', '-') + '.png'), animations: 'disabled' })
  let current = 'home'
  try {
    await page.goto(url + '/#home')
    await page.locator('#quick-title').waitFor()
    const keys = await page.evaluate(async () => Object.keys((await import('/shared/state.js')).meta))
    const entries = Object.keys(pages)
    const missing = await page.evaluate(async () => {
      const sprite = await fetch('/icons.svg')
      const svg = new DOMParser().parseFromString(await sprite.text(), 'image/svg+xml')
      return [...document.querySelectorAll('#side use,#bottom use')]
        .map((use) => use.getAttribute('href').split('#')[1])
        .filter((id) => !svg.getElementById(id))
    })
    assert.deepEqual(missing, [], '导航图标缺失')
    assert.deepEqual(keys.sort(), entries.filter((key) => !key.includes('/')).sort(), '页面注册表变化时需同步补充验收')
    assert.deepEqual(
      await page
        .locator('#side [data-act^="go:"]')
        .evaluateAll((buttons) => buttons.map((el) => el.dataset.act.slice(3)).sort()),
      entries.sort(),
      '默认分组不应漏掉入口、重复或出现未登记的导航',
    )
    for (const [key, selector] of Object.entries(pages)) {
      current = key
      if (mobile) {
        await activate('#bottom [data-act=menu]')
        await page.locator('body.open #side').waitFor()
      }
      const target = '#side [data-act="go:' + key + '"]'
      assert.equal(await page.locator(target).count(), 1, '入口应存在且唯一')
      await activate(target)
      await page.locator('body:not(.open)').waitFor()
      await page.locator(target + '[aria-current=page]').waitFor({ state: 'attached' })
      assert.equal(await page.locator('#side [aria-current=page]').count(), 1)
      await page
        .locator('#view ' + selector)
        .first()
        .waitFor()
      const hash = new URL(page.url()).hash
      if (key === 'task/inbox') {
        await page.locator('#tasks [data-view=inbox][aria-current=page]').waitFor({ state: 'attached' })
        await page.locator('#tasks .tk-title').filter({ hasText: title }).first().waitFor()
      }
      if (key.includes('/')) {
        const title = await page.locator(target).getAttribute('aria-label')
        assert.equal(await page.locator('#top h1').textContent(), title)
        assert.equal(await page.title(), title + ' · 日序')
      }
      assert.equal(key.includes('/') ? hash : hash.split('/')[0], '#' + key)
      assert.equal(await page.evaluate(async () => (await import('/shared/state.js')).s.page), key.split('/')[0])
      if (mobile && !['assistant', 'knowledge'].includes(key)) {
        const highlighted = page.locator('#bottom [aria-current=page]')
        assert.equal(await highlighted.count(), 1)
        assert.equal(
          await highlighted.getAttribute('data-act'),
          ['home', 'task', 'calendar'].includes(key) ? 'go:' + key : 'menu',
        )
      }
      assert.equal(await page.locator('main[inert], #bottom[inert], #side[aria-modal=true]').count(), 0)
      if (key === 'search') {
        await activate('.listing [data-act=search]')
        await page.fill('#find input', title)
        await activate('#find .primary')
        await page.locator('.listing .row').filter({ hasText: title }).waitFor()
        assert.equal(await page.locator('.listing .row').count(), 1)
      }
      await shot(key)
      const extra = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)
      assert.ok(extra <= 1, '整页横向溢出 ' + extra + 'px')
      // 图标和文案可按断点分别隐藏，但不可同时隐藏，光有 aria-label 仍会出现空白按钮。
      const blank = await page
        .locator('#top button:visible, #bottom button:visible')
        .evaluateAll((buttons) =>
          buttons
            .filter(
              (button) =>
                !button.innerText.trim() &&
                ![...button.querySelectorAll('svg,img')].some(
                  (icon) => icon.getBoundingClientRect().width > 0 && getComputedStyle(icon).visibility === 'visible',
                ),
            )
            .map((button) => button.getAttribute('aria-label') || button.dataset.act || button.className),
        )
      assert.deepEqual(blank, [], '可见按钮应有图标或文案')
      assert.deepEqual(errors, [])
    }
    // 助手保留自己的全屏工作区及“返回日序”入口。
    await activate('#assistant a[href="#home"]')
    await page.locator('#quick-title').waitFor()
    assert.deepEqual(errors, [])
    console.log('PASS', width, colorScheme, keys.length, '个顶层页、3 条子路由、搜索结果和助手返回')
  } catch (err) {
    await shot('failed-' + current).catch(() => {})
    throw new Error(width + 'px ' + current + ' ' + err.message, { cause: err })
  } finally {
    await page.close()
  }
}

async function main() {
  console.log('测试目录', dir)
  let browser
  try {
    let url = await launch(bins[0], ['-data', dir])
    if (bins.length === 2)
      url = await launch(bins[1], [
        '-dir',
        path.join(path.dirname(bins[1]), 'frontend'),
        '-api-port',
        new URL(url).port,
      ])
    const { today } = await client(url)('info')
    const response = await fetch(url + '/api/save', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Daybook': '1', Origin: url },
      body: JSON.stringify({ title, date: today, kind: 'task' }),
    })
    assert.ok(response.ok)
    assert.equal((await response.json()).title, title)
    browser = await chromium.launch({ channel: 'msedge' })
    await traverse(browser, url, 1366, 768, 'light')
    await traverse(browser, url, 375, 812, 'dark')
    await traverse(browser, url, 768, 1024, 'light')
    await traverse(browser, url, 320, 568, 'light')
  } finally {
    await browser?.close()
    for (const proc of children.reverse()) if (proc.pid && proc.exitCode === null) proc.kill()
  }
}

main().catch((err) => {
  console.error(err)
  process.exitCode = 1
})

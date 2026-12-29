// node tools/legacy-theme-smoke.cjs artifacts/<独立目录>/daybook.exe
const { chromium } = require('playwright')
const { start } = require('./habit-home-smoke.cjs')
const fs = require('node:fs'),
  path = require('node:path'),
  assert = require('node:assert/strict')
const base = fs.realpathSync(path.resolve(__dirname, '../artifacts'))
const binary = fs.realpathSync(process.argv[2])
const relative = path.relative(base, binary)
assert.ok(
  relative && !relative.startsWith('..') && !path.isAbsolute(relative) && path.dirname(relative) !== '.',
  '只允许运行 artifacts 独立子目录中的测试程序',
)
const data = fs.mkdtempSync(path.join(base, 'legacy-theme-'))
const app = require('node:child_process').spawn(binary, ['-data', data, '-port', '0'], { windowsHide: true, cwd: data })
;(async () => {
  let b
  try {
    const url = await start(app)
    b = await chromium.launch({ channel: 'msedge' })
    const ctx = await b.newContext({
      viewport: { width: 1366, height: 768 },
      colorScheme: 'light',
      serviceWorkers: 'block',
    })
    const p = await ctx.newPage(),
      q = await ctx.newPage(),
      errs = []
    p.on('pageerror', (e) => {
      console.error(e)
      errs.push(e.message)
    })
    p.setDefaultTimeout(6000)
    q.setDefaultTimeout(6000)
    const go = async (hash, sel) => {
      await p.goto(url + '/#' + hash)
      await p.locator(sel).first().waitFor()
    }
    const set = async (mode, accent = 'iris') =>
      p.evaluate((pref) => window.daybookAppearance.set(pref), { mode, accent })
    const sample = async (sel = 'body', token = '--green') =>
      p
        .locator(sel)
        .first()
        .evaluate(
          (x, token) => [getComputedStyle(x).colorScheme, getComputedStyle(x).getPropertyValue(token).trim()],
          token,
        )
    const expect = async (scheme, key, sel, token) => {
      const expected = await p.evaluate(
        (key) =>
          getComputedStyle(document.documentElement)
            .getPropertyValue('--accent-' + key)
            .trim(),
        key,
      )
      assert.deepEqual(await sample(sel, token), [scheme, expected])
    }
    await go('task', '#tasks')
    await p.emulateMedia({ colorScheme: 'dark' })
    await p.waitForSelector('html[data-theme=dark]')
    await p.emulateMedia({ colorScheme: 'light' })
    await p.waitForSelector('html[data-theme=light]')
    await set('dark')
    await expect('dark', 'night', '#tasks')
    assert.equal((await sample('#tasks', '--tk-red'))[1], '#ff9e96')
    await p.emulateMedia({ colorScheme: 'dark' })
    await set('light')
    await expect('light', 'day', '#tasks')
    assert.notEqual((await sample('#tasks', '--tk-red'))[1], '#ff9e96')
    await go('settings', '#assistant-models')
    await expect('light', 'day', '#assistant-models')
    await set('dark')
    await expect('dark', 'night', '#assistant-models')
    console.log('tasks + models OK')
    await go('knowledge', '[data-kb=theme]')
    await expect('dark', 'night', '.kb', '--kb-accent')
    await set('light')
    await expect('light', 'day', '.kb', '--kb-accent')
    await p.locator('[data-kb=theme]').click()
    await expect('dark', 'night', '.kb', '--kb-accent')
    assert.equal(await p.evaluate(() => document.activeElement.dataset.kb), 'theme')
    await p.reload()
    await p.locator('[data-kb=theme]').waitFor()
    await expect('dark', 'night', '.kb', '--kb-accent')
    await p.locator('[data-kb=theme]').click()
    await set('dark')
    await expect('light', 'day', '.kb', '--kb-accent')
    await q.goto(url + '/#home')
    await q.evaluate(() => localStorage.removeItem('daybook.kb.dark'))
    await p.waitForSelector('body.kb-dark')
    await expect('dark', 'night', '.kb', '--kb-accent')
    console.log('knowledge OK')
    await go('count', '[data-cd=tools]')
    await expect('dark', 'night', '.countdown')
    await p.locator('[data-cd=tools]').click()
    await p.locator('[data-cd=theme]').click()
    await expect('light', 'day', '.countdown')
    await p.reload()
    await p.locator('[data-cd=tools]').waitFor()
    await expect('light', 'day', '.countdown')
    await q.evaluate(() => localStorage.removeItem('daybook.countdown.theme'))
    await p.waitForSelector('body.cd-dark')
    await set('light')
    await expect('light', 'day', '.countdown')
    console.log('countdown OK')
    await go('health', '.ha-tools [data-habit-look]')
    await expect('light', 'day')
    await set('dark')
    await expect('dark', 'night')
    await p.locator('.ha-tools [data-habit-look]').click()
    await p.locator('[data-choice=palette][value=lilac]').click()
    assert.deepEqual(await sample(), ['dark', '#cea7ff'])
    await p.locator('[data-choice=mode][value=light]').click()
    assert.deepEqual(await sample(), ['light', '#7041a4'])
    await p.locator('[data-choice=mode][value=system]').click()
    assert.deepEqual(await sample(), ['dark', '#cea7ff'])
    await p.locator('[data-follow-accent]').click()
    assert.equal(await p.locator('[data-follow-accent]').getAttribute('aria-pressed'), 'true')
    assert.equal(await p.locator('[data-choice=palette][aria-pressed=true]').count(), 0)
    await expect('dark', 'night')
    await q.evaluate(() => window.daybookAppearance.set({ mode: 'light', accent: 'blue' }))
    await p.waitForSelector('body[data-habit-mode=light][data-habit-palette=blue]')
    assert.equal(
      await p.evaluate(() => JSON.parse(localStorage.getItem('daybook.habits.appearance')).palette),
      undefined,
    )
    await expect('light', 'day')
    await p.keyboard.press('Escape')
    await p.locator('#habit-look').waitFor({ state: 'detached' })
    await go('home', '#quick-title')
    await set('dark')
    assert.equal(await p.locator('body.kb-dark,body.cd-dark,body.habit-shell,body[data-habit-mode]').count(), 0)
    assert.deepEqual(errs, [])
    console.log('habit override + restore + cross-tab + cleanup OK')
    await p.evaluate(() => window.daybookAppearance.set({ font: 'large', reduce: true }))
    for (const width of [320, 375, 768]) {
      await p.setViewportSize({ width, height: 812 })
      await p.reload()
      await p.locator('#quick-title').waitFor()
      await p.keyboard.press('Tab')
      assert.equal(await p.evaluate(() => document.activeElement.matches('#top .mobile')), true, '收起侧栏后 Tab 应聚焦可见菜单')
      const fit = await p.evaluate(() => {
        const buttons = [...document.querySelectorAll('#top > button')].filter((x) => x.offsetWidth)
        return document.documentElement.scrollWidth <= innerWidth && buttons.length > 0 &&
          buttons.every((x) => x.offsetWidth >= 44 && x.offsetHeight >= 44)
      })
      assert.ok(fit, width + 'px 主按钮触控区或页面宽度异常')
      await p.keyboard.press('Enter')
      await p.locator('#side .brand').waitFor()
      await p.locator('#side .brand').focus()
      assert.equal(await p.evaluate(() => document.activeElement.matches('#side .brand')), true)
    }
    console.log('collapsed navigation + targets OK')
    assert.ok(await p.evaluate(() => history.state?.daybookMenu && document.body.classList.contains('open')))
    await p.setViewportSize({ width: 1366, height: 768 })
    // 转桌面时菜单异步退出临时历史项。先核对返回和背景解锁，再开始独立的重载导航。
    await p.waitForFunction(() => !history.state?.daybookMenu && !document.body.classList.contains('open') &&
      !document.querySelector('main[inert],#bottom[inert]'))
    await p.reload()
    await p.locator('#quick-title').waitFor()
    const checkContrast = async (selector, bg, min = 4.5) => {
      const ratio = await p.locator(selector).first().evaluate((el, bg) => {
        const luminance = (color) => {
          const values = color.match(/[\d.]+/g).map((s) => Number(s) / (color.startsWith('color(srgb') ? 1 : 255))
          const [r, g, b] = values.map((v) => v <= .04045 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4)
          return .2126 * r + .7152 * g + .0722 * b + .05
        }
        const style = getComputedStyle(el)
        const foreground = luminance(bg === 'border' ? style.borderTopColor : style.color)
        let surface = el
        while (getComputedStyle(surface).backgroundColor === 'rgba(0, 0, 0, 0)') surface = surface.parentElement
        for (let node = el; node; node = node.parentElement) {
          if (getComputedStyle(node).opacity !== '1') throw Error('透明度影响实际文字对比度')
        }
        const background = luminance(getComputedStyle(surface).backgroundColor)
        return Math.max(foreground, background) / Math.min(foreground, background)
      }, bg)
      assert.ok(ratio >= min, selector + ' 对比度 ' + ratio + ' 应至少为 ' + min)
    }
    for (const mode of ['light', 'dark']) {
      await set(mode)
      await checkContrast('#quick', 'border', 3)
      await go('calendar/classic', '.grid .now b')
      await checkContrast('.grid .now b')
      await checkContrast('.grid .out:not(.weekend) b')
      await go('calendar', '#cw .cw-mini [aria-current=date]')
      await checkContrast('#cw .cw-mini [aria-current=date]')
      await checkContrast('#cw .cw-mini .cw-muted')
      await checkContrast('#cw .cv-cell.cv-out .cv-date b')
      await go('home', '#quick-title')
    }
    assert.deepEqual(errs, [])
    console.log('light + dark calendar and input contrast OK')
  } finally {
    await b?.close()
    app.kill()
  }
})().catch((e) => {
  console.error(e)
  process.exitCode = 1
})

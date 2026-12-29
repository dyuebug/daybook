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
const evidence = path.join(root, 'phase-review', 'phase-03')
fs.mkdirSync(evidence, { recursive: true })
const dir = fs.mkdtempSync(path.join(evidence, 'layout-'))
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
    const context = await browser.newContext({ serviceWorkers: 'block', viewport: { width: 1366, height: 768 } })
    const p = await context.newPage()
    const errors = []
    console.log('布局审查目录', dir)
    const verify = (condition, label) => {
      if (!condition) errors.push(label)
      console.log(condition ? 'PASS' : 'FAIL', label)
    }
    const monitor = (page) => {
      page.setDefaultTimeout(6000)
      page.on('pageerror', (e) => errors.push(e.message))
      page.on('console', (m) => { if (m.type() === 'error') errors.push(m.text().slice(0, 100)) })
    }
    monitor(p)
    const capture = (name, page = p) => page.screenshot({ path: path.join(dir, name + '.png'), animations: 'disabled' })
    const size = async (width, height) => {
      await p.setViewportSize({ width, height })
      await p.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))))
    }
    const key = 'daybook.navigation.v1'
    const go = (name) => '#side [data-act="go:' + name + '"]'
    const menu = '#bottom [data-act=menu]'
    const first = '#bottom button:first-child'
    const closeMenu = async () => {
      await p.keyboard.press('Escape')
      await p.waitForFunction(() => !history.state?.daybookMenu && !document.body.classList.contains('open'))
    }
    await p.goto(url + '/#home')
    await p.locator('#quick-title').waitFor()
    const peer = await p.context().newPage()
    monitor(peer)
    await peer.goto(url + '/#home')
    await peer.locator('#quick-title').waitFor()
    await p.locator(go('water')).focus()
    await p.keyboard.press('Enter')
    await p.locator('.listing').waitFor()
    verify(await p.evaluate(() => document.activeElement !== document.body), '键盘切换后保留焦点')
    await p.click('[data-custom]')
    await p.selectOption('[data-slot="0"]', 'water')
    await p.click('[data-key="count"] [data-change=hide]')
    await p.click('[data-change=save]')
    await p.waitForSelector('#nav-editor', { state: 'detached' })
    await peer.click('[data-fold=life]')
    verify(await p.evaluate((k) => JSON.parse(localStorage.getItem(k)).hidden.includes('count'), key), '另一标签折叠分组不覆盖已保存偏好')
    await p.click('[data-custom]')
    await peer.click('[data-fold=life]')
    await p.waitForSelector('[data-fold=life][aria-expanded=true]')
    let warned = false
    p.once('dialog', async (dialog) => {
      warned = dialog.type() === 'confirm'
      await dialog.dismiss()
    })
    await p.click('[data-change=save]')
    verify(warned && await p.locator('#nav-editor[open]').isVisible(), '并发编辑拒绝覆盖后保留草稿')
    await p.keyboard.press('Escape')
    await p.waitForSelector('#nav-editor', { state: 'detached' })
    await p.goto(url + '/#knowledge')
    await p.waitForSelector('.kb-shelf')
    await size(800, 900)
    await p.click(menu)
    await p.click('[data-custom]')
    await p.selectOption('[data-slot="0"]', 'weight')
    await p.click('[data-change=save]')
    await p.waitForSelector('#nav-editor', { state: 'detached' })
    await closeMenu()
    await p.locator('#bottom [data-kb=mobile-home]').waitFor()
    await size(801, 900)
    await capture('knowledge-801')
    verify((await p.getAttribute(first, 'data-act')) === 'go:weight', '知识库跨 800/801 断点还原最新底栏')
    await p.goto(url + '/#home')
    await p.locator('#quick-title').waitFor()
    await p.reload()
    await p.locator('#quick-title').waitFor()
    verify((await p.getAttribute(first, 'data-act')) === 'go:weight', '刷新保持自定义底栏')
    for (const [w, h] of [
      [360, 800], [390, 844], [430, 932], [768, 1024], [1024, 768], [1280, 800],
      [1366, 768], [1440, 900], [1920, 1080], [844, 390], [320, 568],
      ...[1400, 1399, 1151, 1150, 981, 980, 801, 800, 741, 740, 621, 620].map((width) => [width, 810]),
    ]) {
      const theme = w % 3 === 0 ? 'dark' : 'light'
      await p.emulateMedia({ colorScheme: theme })
      await size(w, h)
      const small = w <= 980
      const name = w + 'x' + h + '-' + theme
      await capture(name)
      if (small) await p.click(menu)
      await p.waitForSelector('#side [data-custom]')
      const issue = await p.evaluate((small) => {
        const overflow = ['html', '#side nav', '#side', '#top', '#bottom'].filter((s) => {
          const el = document.querySelector(s)
          return el.scrollWidth > el.clientWidth + 1
        })
        if (small) for (const el of document.querySelectorAll('#side button, #bottom button')) {
          if (el.offsetWidth && (el.offsetWidth < 44 || el.offsetHeight < 44))
            overflow.push(el.dataset.act || el.className)
        }
        return overflow
      }, small)
      verify(!issue.length, name + ' 视口和导航 ' + issue.join(','))
      await p.click('#side [data-custom]')
      await p.locator('#nav-editor[open]').waitFor()
      if ([320, 390, 844, 1366].includes(w)) await capture('editor-' + name)
      verify(await p.evaluate(() => ['#nav-editor', '.nav-scroll', '.nav-actions'].every((s) => {
        const el = document.querySelector(s)
        return el.scrollWidth <= el.clientWidth + 1 && el.getBoundingClientRect().bottom <= innerHeight + 1
      })), name + ' 编辑器未溢出')
      await p.keyboard.press('Escape')
      await p.waitForSelector('#nav-editor', { state: 'detached' })
      if (small) await closeMenu()
    }
    await peer.close()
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

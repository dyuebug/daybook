// node tools/countdown-layout-audit.cjs <独立后端或单程序> [独立前端]
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const fs = require('node:fs')
const path = require('node:path')
const assert = require('node:assert/strict')
const root = path.resolve(__dirname, '..')
const base = path.join(root, 'artifacts')
fs.mkdirSync(base, { recursive: true })
const dir = fs.mkdtempSync(path.join(base, 'layout-audit-'))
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
// 计算 CSS 前景色与有效底色的对比度，纯白图片覆盖是最亮背景。
async function contrast(page, selector, background, image = false) {
  const ratio = await page.evaluate(
    ({ selector, background, image }) => {
      const ctx = document.createElement('canvas').getContext('2d')
      const card = document.querySelector(background)
      const text = getComputedStyle(selector ? card.querySelector(selector) : card)
      const luminance = () => {
        const rgb = [...ctx.getImageData(0, 0, 1, 1).data]
          .slice(0, 3)
          .map((c) => c / 255)
          .map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
        return rgb[0] * 0.2126 + rgb[1] * 0.7152 + rgb[2] * 0.0722
      }
      const paint = (color, opacity = 1) => {
        ctx.fillStyle = color
        ctx.globalAlpha = +opacity
        ctx.fillRect(0, 0, 1, 1)
        return luminance()
      }
      let bg = paint(getComputedStyle(card).backgroundColor)
      if (image) bg = paint('#fff', getComputedStyle(card.querySelector('img')).opacity)
      const fg = paint(text.color, text.opacity)
      return (Math.max(fg, bg) + 0.05) / (Math.min(fg, bg) + 0.05)
    },
    { selector, background, image },
  )
  console.log(background, selector, ratio.toFixed(2))
  assert.ok(ratio >= 4.5, selector + ' 对比度过低')
}
async function checkTheme(page) {
  const card = '.cd-featured .cd-feature'
  await contrast(page, 'strong', card)
  await page.locator(card).evaluate((el) => {
    el.className = 'cd-feature cd-landscape'
    el.querySelector('.cd-number').className = 'cd-number now'
  })
  await contrast(page, 'strong', card)
  await contrast(page, '.cd-state', card)
  await page.locator(card).evaluate((el) => {
    el.className = 'cd-feature cd-image'
    const img = document.createElement('img')
    img.className = 'cd-image'
    el.append(img)
  })
  await contrast(page, '.cd-meta span', card, true)
  await page.reload()
  await page.locator(card).waitFor()
}
async function checkHover(browser, url) {
  const desktop = await browser.newPage({ reducedMotion: 'reduce' })
  await desktop.goto(url + '/#count')
  await desktop.locator('.cd-card').first().waitFor()
  for (const key of ['tools', 'theme', 'tools', 'calc'])
    await desktop.locator('[data-cd="' + key + '"]').click()
  await desktop.locator('#cd-calc [name=mode]').selectOption('ordinal')
  const button = desktop.locator('#cd-calc .cd-presets .soft').first()
  await button.hover()
  await contrast(desktop, '', '#cd-calc .cd-presets .soft')
  await desktop.close()
}
// 仅在独立测试库写入样本。通过覆盖 visualViewport 的只读值模拟键盘，无法替代真机。
async function smoke(browser, url) {
  const page = await browser.newPage({
    viewport: { width: 360, height: 740 },
    hasTouch: true,
    isMobile: true,
    reducedMotion: 'reduce',
  })
  const issues = []
  const errors = []
  page.on('pageerror', (e) => errors.push(e.message))
  const el = (selector) => page.locator(selector)
  const click = (name) => el('[data-cd="' + name + '"]').tap()
  const close = () => el('#modal [data-act=close]').first().tap()
  const snap = (name) => page.screenshot({ path: path.join(dir, name + '.png') })
  const viewport = (width, height) => page.setViewportSize({ width, height })
  const layout = async (label) => {
    const bad = await page.evaluate(() => {
      const selectors =
        'html,.cd-feature,.cd-card,.cd-open,.cd-value,.cd-number,.cd-working,.cd-comparison,.cd-next,dialog[open],.cd-dialog,.cd-actions,.cd-facts,.cd-special,.cd-work-preview,.cd-pair,.cd-dialog .actions'
      return [...document.querySelectorAll(selectors)]
        .filter((e) => e.scrollWidth > e.clientWidth + 1 && e.clientWidth)
        .map((e) => [e.className || e.tagName, e.scrollWidth - e.clientWidth])
    })
    if (bad.length) issues.push([label, bad])
  }
  const position = async (label) => {
    const result = await page.evaluate(() => {
      const button = document.querySelector('#cd-editor .primary')
      const rect = button.getBoundingClientRect()
      const field = document.activeElement.getBoundingClientRect()
      const actions = button.closest('.actions').getBoundingClientRect()
      const top = visualViewport.offsetTop
      const bottom = top + visualViewport.height
      return {
        top,
        bottom,
        save: rect.bottom,
        focus: [field.top, field.bottom],
        actions: actions.top,
        reachable:
          rect.top >= top &&
          rect.bottom <= bottom &&
          document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2) === button,
        visible: field.top >= top && field.bottom <= actions.top + 1,
      }
    })
    console.log(label, result)
    if (!result.reachable || !result.visible) issues.push([label, result])
  }
  const key = async (height, top) => {
    await page.evaluate(
      ({ height, top }) => {
        for (const [name, value] of Object.entries({ height, offsetTop: top })) {
          if (height == null) delete visualViewport[name]
          else Object.defineProperty(visualViewport, name, { value, configurable: true })
        }
        visualViewport.dispatchEvent(new Event('resize'))
        visualViewport.dispatchEvent(new Event('scroll'))
      },
      { height, top },
    )
    await page.waitForTimeout(140)
  }
  page.setDefaultTimeout(6000)
  const save = async (data) => {
    const r = await page.request.post(url + '/api/countdowns/save', {
      headers: { 'X-Daybook': '1' },
      data,
    })
    assert.equal(r.status(), 200, await r.text())
  }
  await save({
    title: '长期计划',
    date: '9998-12-31',
    pinned: true,
    color: '#ffffff',
    counting: { mode: 'workday' },
  })
  await save({
    title: '长标题'.repeat(35),
    date: '1900-01-01',
    eventType: 'anniversary',
    repeatType: 'yearly',
    includeStartDay: true,
    remind: true,
    time: '10:00',
    color: '#ffffff',
    background: 'solid',
  })
  await save({
    title: '生日',
    date: '2000-02-29',
    eventType: 'birthday',
    repeatType: 'yearly',
    background: 'soft',
  })
  await page.goto(url + '/#count')
  await el('.cd-featured .cd-feature').waitFor()
  await checkTheme(page)
  await el('.cd-sort select').selectOption('manual')
  await el('[data-cd^="up:"]').first().waitFor()
  await click('tools')
  await click('theme')
  await el('body.cd-dark').waitFor()
  await checkTheme(page)
  for (const width of [320, 360, 390, 412, 540, 560, 768, 1024, 1366]) {
    await viewport(width, width < 550 ? 740 : 900)
    await layout('cards ' + width)
    if ([320, 1366].includes(width)) await snap('cards-' + width)
    await click('view')
    await page.waitForTimeout(160)
    await layout('list ' + width)
    if ([320, 1366].includes(width)) await snap('list-' + width)
    await click('view')
    await el('.cd-featured .cd-feature').tap()
    await layout('details ' + width)
    if (width === 320) {
      await page.waitForTimeout(300)
      await snap('detail-320')
    }
    await close()
  }
  await viewport(360, 740)
  await el('.cd-featured .cd-feature').tap()
  await click('edit')
  await el('#cd-editor [name=title]').focus()
  await key(322, 62)
  await position('title keyboard')
  await key()
  await el('#cd-editor summary').tap()
  await el('#cd-editor [name=body]').fill('最后一项')
  await key(292, 154)
  await position('notes keyboard')
  await page.screenshot({
    path: path.join(dir, 'keyboard.png'),
    clip: { x: 0, y: 154, width: 360, height: 292 },
  })
  await key()
  await viewport(320, 290)
  await page.waitForTimeout(140)
  await position('resized keyboard')
  await layout('editor')
  await snap('short-viewport')
  await el('#cd-editor [name=startDate]').fill('9998-12-31')
  await el('#cd-editor .primary').tap()
  const output = el('#cd-editor output')
  await output.waitFor()
  const errorVisible = await output.evaluate((e) => {
    const rect = e.getBoundingClientRect()
    return (
      rect.top >= 0 && rect.bottom <= e.closest('form').querySelector('.actions').getBoundingClientRect().top
    )
  })
  if (!errorVisible) issues.push('validation under footer')
  await viewport(360, 740)
  await key(322, 62)
  await el('#modal.cd-keyboard').waitFor()
  await close()
  await el('#modal.cd-keyboard').waitFor({ state: 'detached' })
  await key()
  await page.goto(url + '/#home')
  await el('body.cd-page').waitFor({ state: 'detached' })
  assert.equal(await el('body.cd-dark').count(), 0)
  await checkHover(browser, url)
  assert.deepEqual(errors, [])
  assert.deepEqual(issues, [])
}

async function main() {
  console.log(dir)
  const backend = await serve(process.argv[2] || path.join(root, 'daybook.exe'), ['-data', dir])
  const url = process.argv[3] ? await serve(process.argv[3], ['-api-port', new URL(backend).port]) : backend
  const browser = await chromium.launch({ channel: 'msedge', headless: true })
  try {
    await smoke(browser, url)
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

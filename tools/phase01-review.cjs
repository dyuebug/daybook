// node tools/phase01-review.cjs artifacts/<独立目录>/daybook.exe [分离前端.exe]
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const { once } = require('node:events')
const { DatabaseSync } = require('node:sqlite')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { start, client } = require('./habit-home-smoke.cjs')

const root = path.resolve(__dirname, '..')
const base = fs.realpathSync(path.join(root, 'artifacts'))
const bins = process.argv.slice(2).map((file) => fs.realpathSync(file))
assert.ok(
  [1, 2].includes(bins.length) && bins.every((file) => file.startsWith(base + path.sep) && path.dirname(file) !== base),
)
const dir = fs.mkdtempSync(path.join(base, 'review-db-'))
const folder = path.join(base, 'phase-review', 'phase-01')
fs.mkdirSync(folder, { recursive: true })
const shots = fs.mkdtempSync(path.join(folder, bins.length === 1 ? 'single-' : 'split-'))
console.log('screens', path.relative(root, shots))
const children = []
async function launch() {
  const serve = async (file, args) => {
    const child = spawn(file, ['-port', '0', ...args], { windowsHide: true, cwd: dir })
    children.push(child)
    return start(child)
  }
  const api = await serve(bins[0], ['-data', dir])
  return bins.length === 1
    ? api
    : serve(bins[1], ['-api-port', new URL(api).port, '-dir', path.join(path.dirname(bins[1]), 'frontend')])
}
async function stop() {
  while (children.length) {
    const child = children.pop()
    if (child.exitCode === null && child.signalCode === null && child.pid) {
      const closed = once(child, 'close')
      child.kill()
      await closed
    }
  }
}
const sizes = [
  [360, 800],
  [390, 844],
  [430, 932],
  [768, 1024],
  [1024, 768],
  [1280, 800],
  [1366, 768],
  [1440, 900],
  [1920, 1080],
  [844, 390],
  ...[1400, 1399, 1151, 1150, 981, 980, 801, 800, 741, 740, 621, 620].map((w) => [w, 820]),
]
async function checkEdits(page, url, row, query, shots) {
  const api = client(url)
  const edit = '[data-act="edit:' + row.id + '"]'
  const mark = '[data-act="mark:' + row.id + '"]'
  for (const done of [true, false]) {
    await page.locator(mark).click()
    await page.locator(mark + (done ? '.on' : ':not(.on)')).waitFor()
    assert.equal((await api(query))[0].done, done)
  }
  const stale = await page.context().newPage()
  stale.setDefaultTimeout(8000)
  await stale.goto(url + '/#home')
  await stale.locator(edit).click()
  await page.locator(edit).click()
  await page.fill('#editor [name=title]', '修改后')
  await page.click('#editor .primary')
  await page.getByText('修改后', { exact: true }).first().waitFor()
  const saved = (await api(query))[0]
  assert.equal(saved.id, row.id)
  assert.equal(saved.date, row.date)
  await stale.fill('#editor [name=title]', '旧标签页')
  const response = stale.waitForResponse('**/api/save')
  await stale.click('#editor .primary')
  assert.equal((await response).status(), 409)
  assert.equal(await stale.inputValue('#editor [name=title]'), '旧标签页')
  assert.equal((await api(query))[0].title, '修改后')
  await stale.screenshot({ path: path.join(shots, 'conflict.png') })
  await stale.close()
  await page.reload()
  await page.getByText('修改后', { exact: true }).first().waitFor()
  await page.locator(edit).click()
  const remove = page.locator('[data-act="remove:' + row.id + '"]')
  page.once('dialog', (d) => d.dismiss())
  await remove.click()
  assert.equal((await api(query)).length, 1)
  page.once('dialog', (d) => d.accept())
  await remove.click()
  await page.locator(edit).waitFor({ state: 'detached' })
  assert.equal((await api(query)).length, 0)
  await page.reload()
  await page.locator('#quick-title').waitFor()
  assert.equal(await page.locator(edit).count(), 0)
  await page.locator('.metric.water .metric-info').filter({ hasText: '250' }).waitFor()
  console.log('edit, undo, conflict, delete OK')
}
async function checkDensity(page, url, shots) {
  await page.goto(url + '/#knowledge')
  for (const [action, field] of [
    ['new-book', 'name'],
    ['new-doc', 'title'],
  ]) {
    await page
      .locator('[data-kb="' + action + '"]:visible')
      .first()
      .click()
    await page.locator('form input[name="' + field + '"]:visible').fill('合成样本')
    await page.locator('form button[type=submit]:visible').click()
    if (action === 'new-book') await page.locator('.kb-intro').waitFor()
  }
  for (const mode of ['compact', 'comfortable']) {
    await page.click('[data-editor=tools]')
    await page.selectOption('.kb-typesetting select[name=density]', mode)
    await page.keyboard.press('Escape')
    await page.reload()
    await page.locator('[data-editor=tools]').waitFor()
    assert.equal(await page.locator('body.kb-compact').count(), Number(mode === 'compact'))
    await page.screenshot({ path: path.join(shots, mode + '.png') })
  }
  console.log('knowledge density reload OK')
}
async function checkLedger(page, url, shots) {
  await page.goto(url + '/#ledger')
  await page.locator('.ledger-totals strong').first().waitFor()
  await page.click('#top [data-act="new:expense"]')
  await page.locator('#editor select').filter({ hasText: '现金' }).first().selectOption({ label: '现金' })
  await page.fill('#editor [name=title]', '合成样本')
  await page.fill('#editor [name=amount]', '12345678.90')
  await page.fill('#editor [name=tag]', '餐饮')
  await page.click('#editor .primary')
  await page.locator('#editor').waitFor({ state: 'hidden' })
  await page.reload()
  await page.locator('.ledger-totals').filter({ hasText: '12,345,678.90' }).waitFor()
  for (const width of [360, 390, 430]) {
    await page.setViewportSize({ width, height: 800 })
    await page.locator('.fa-assets b').first().waitFor()
    await page.screenshot({ path: path.join(shots, 'ledger-' + width + '.png'), animations: 'disabled' })
    const fits = await page.locator('.fa-assets b').evaluateAll((items) =>
      items.map((item) => {
        const range = document.createRange()
        range.selectNodeContents(item)
        return range.getClientRects().length === 1 && item.scrollWidth <= item.clientWidth + 1
      }),
    )
    assert.deepEqual(fits, [true, true, true], '资产金额应完整展示 ' + width)
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
  }
}

async function run() {
  let browser
  try {
    let url = await launch()
    const api = client(url)
    const { today } = await api('info')
    const query = 'list?kind=task&day=' + today
    browser = await chromium.launch({ channel: 'msedge', headless: true })
    const page = await browser.newPage({
      hasTouch: true,
      serviceWorkers: 'block',
      viewport: { width: 390, height: 844 },
    })
    page.setDefaultTimeout(8000)
    let posts = 0
    const errors = [],
      bad = []
    page.on('pageerror', (e) => errors.push(e.name))
    page.on('console', (m) => {
      if (m.type() === 'error') {
        const status = m.text().match(/status of (\d+)/)?.[1]
        const save = m.location().url === url + '/api/save'
        if (save && ['400', '503'].includes(status)) console.log('expected save rejection', status)
        else errors.push([m.type(), status, save])
      }
    })
    page.on('request', (r) => {
      if (r.method() === 'POST' && r.url().endsWith('/api/save')) posts++
    })
    const shot = (name) => page.screenshot({ path: path.join(shots, name + '.png'), animations: 'disabled' })
    const input = page.locator('#quick-title')
    await page.goto(url + '/#home')
    await input.waitFor()
    await shot('empty')
    await input.fill('   ')
    await input.press('Enter')
    await page.locator('#toast.visible').filter({ hasText: '请填写' }).waitFor()
    assert.equal((await api(query)).length, 0)
    await page.locator('#toast.visible').waitFor({ state: 'hidden' })
    await input.fill('取消测试')
    const open = page.locator('#quick [data-act="new:task"]')
    await open.tap()
    await page.locator('#editor').waitFor()
    await shot('dialog')
    await page.emulateMedia({ colorScheme: 'dark' })
    await shot('dialog-dark')
    await page.emulateMedia({ colorScheme: 'light' })
    await page.keyboard.press('Tab')
    assert.ok(await page.evaluate(() => !!document.activeElement.closest('dialog')))
    await page.keyboard.press('Escape')
    await page.locator('#editor').waitFor({ state: 'hidden' })
    assert.equal(await page.evaluate(() => document.activeElement.getAttribute('data-act')), 'new:task')
    assert.equal((await api(query)).length, 0)
    const title = '中英 Daybook 🍵 ' + 'Abc123'.repeat(15)
    await page.route('**/api/save', (r) => r.fulfill({ status: 503, json: { error: '服务不可用' } }), { times: 1 })
    await input.fill(title)
    await input.press('Enter')
    await page.locator('#toast.visible').filter({ hasText: '结果未知' }).waitFor()
    await shot('unavailable')
    assert.equal(await input.inputValue(), title)
    assert.equal((await api(query)).length, 0)
    posts = 0
    const saved = page.waitForResponse((r) => r.url().endsWith('/api/save') && r.request().method() === 'POST')
    await input.press('Enter')
    const res = await saved
    assert.equal(res.request().headers()['x-daybook'], '1')
    const row = await res.json()
    assert.ok(row.id > 0 && row.title === title && row.date === today)
    await page.getByText(title, { exact: true }).first().waitFor()
    assert.equal(posts, 1)
    const drink = page.waitForResponse((r) => r.url().endsWith('/api/health') && r.request().method() === 'POST')
    await page.locator('[data-act=drink]').first().tap()
    const water = await drink
    assert.ok(water.ok() && water.request().postDataJSON().instance)
    await page.locator('.metric.water .metric-info').filter({ hasText: '250' }).waitFor()
    await page.reload()
    await page.getByText(title, { exact: true }).first().waitFor()
    await page.locator('.metric.water [data-act="go:water"]').first().tap()
    await page.waitForURL('**/#water')
    await page.goBack()
    await input.waitFor()
    await page.goForward()
    await page.waitForURL('**/#water')
    await page.goBack()
    await input.waitFor()
    const pages = {
      home: '#quick-title',
      health: '#health-page .hp-content:not([aria-busy])',
      'habit-stats': '#habit-report .hr-content:not([aria-busy])',
    }
    for (const [name, selector] of Object.entries(pages)) {
      await page.goto(url + '/#' + name)
      await page.locator(selector).waitFor()
      for (const [width, height] of sizes) {
        const dark = [390, 768, 1366, 1920, 801, 621].includes(width)
        await page.emulateMedia({ colorScheme: dark ? 'dark' : 'light' })
        await page.setViewportSize({ width, height })
        await page.waitForTimeout(90)
        const overflow = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)
        if (overflow > 1) bad.push([name, width, overflow])
        await shot(name + '-' + width + (dark ? '-dark' : ''))
      }
      await page.setViewportSize({ width: 1280, height: 800 })
      await page.evaluate(() => {
        document.documentElement.style.zoom = '125%'
      })
      await shot(name + '-zoom')
      await page.evaluate(() => {
        document.documentElement.style.zoom = ''
      })
    }
    console.log('layout', bad, 'errors', errors)
    await page.close()
    await stop()
    const db = new DatabaseSync(path.join(dir, 'daybook.db'), { readOnly: true })
    try {
      assert.equal(
        db.prepare("SELECT count(*) n FROM records WHERE kind='task' AND title=? AND id=?").get(title, row.id).n,
        1,
      )
      assert.equal(db.prepare("SELECT count(*) n FROM records WHERE kind='water' AND amount=250").get().n, 1)
      assert.equal(db.prepare('PRAGMA foreign_key_check').all().length, 0)
      assert.equal(db.prepare('PRAGMA integrity_check').get().integrity_check, 'ok')
    } finally {
      db.close()
    }
    url = await launch()
    const persisted = await client(url)(query)
    assert.deepEqual(
      persisted.map((x) => x.id),
      [row.id],
    )
    const context = await browser.newContext()
    const page2 = await context.newPage()
    await page2.goto(url + '/#home')
    await page2.getByText(title, { exact: true }).first().waitFor()
    await page2.locator('.metric.water .metric-info').filter({ hasText: '250' }).waitFor()
    console.log('database and restart OK')
    page2.setDefaultTimeout(8000)
    page2.on('pageerror', (e) => errors.push(e.name))
    await checkEdits(page2, url, row, query, shots)
    await checkDensity(page2, url, shots)
    await checkLedger(page2, url, shots)
    assert.deepEqual(errors, [])
    assert.deepEqual(bad, [])
  } finally {
    try {
      await browser?.close()
    } finally {
      await stop()
    }
  }
}
run().catch((e) => {
  console.error(e)
  process.exitCode = 1
})

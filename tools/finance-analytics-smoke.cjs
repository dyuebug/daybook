const { chromium } = require('playwright')
const fs = require('node:fs')
const { spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const path = require('node:path')
// 从仓库根目录执行 node tools/finance-analytics-smoke.cjs <构建的程序>。始终隔离真实账库。
const root = path.resolve(__dirname, '..')
const artifacts = path.join(root, 'artifacts')
fs.mkdirSync(artifacts, { recursive: true })
const dir = fs.mkdtempSync(path.join(artifacts, 'analytics-test-'))
const app = spawn(process.argv[2] || path.join(root, 'daybook.exe'), ['-dev', '-port', '0', '-data', dir], {
  cwd: root,
  windowsHide: true,
})
let browser, page
async function main() {
  const url = await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject('startup timed out'), 15000)
    app.stderr.on('data', (chunk) => {
      const m = String(chunk).match(/http:\/\/127\.0\.0\.1:\d+/)
      if (m) {
        clearTimeout(timer)
        resolve(m[0])
      }
    })
    app.on('error', (e) => {
      clearTimeout(timer)
      reject(e)
    })
  })
  const api = async (path, body) => {
    const r = await fetch(url + '/api/finance/' + path, {
      method: body ? 'POST' : 'GET',
      headers: { 'X-Daybook': '1', Origin: url, 'Content-Type': 'application/json' },
      body: body ? JSON.stringify(body) : undefined,
    })
    const out = await r.json()
    if (!r.ok) throw new Error(path + JSON.stringify(out))
    return out
  }
  const state = await api('state')
  const today = state.today
  const accountId = state.settings.defaultAccountId
  const expense = state.categories.find((c) => c.name === '午餐')
  const income = state.categories.find((c) => c.name === '工资')

  for (const [type, amount, categoryId, party] of [
    ['expense', '123.45', expense.id, ''],
    ['income', '5000.00', income.id, ''],
    ['borrow', '500.00', 0, '测试借款'],
  ]) {
    await api('save', {
      type,
      amount,
      categoryId,
      accountId,
      party,
      date: today,
      time: '09:00',
      title: { expense: '工作午餐', income: '工资到账', borrow: '临时周转' }[type],
      requestId: 'smoke-' + type + '-test-123',
      includeInStats: true,
      includeInBudget: true,
    })
  }
  browser = await chromium.launch({ channel: 'msedge', headless: true })
  page = await browser.newPage({ viewport: { width: 1340, height: 960 } })
  page.setDefaultTimeout(4000)
  const issues = []
  page.on('pageerror', (e) => {
    console.log('error', e)
    issues.push(e.message)
  })
  page.on('response', (r) => {
    if (r.status() >= 400) issues.push(r.status() + ' ' + r.url())
  })
  page.on('dialog', (d) => d.accept())
  const click = (act) =>
    page
      .locator('[data-act="' + act + '"]')
      .first()
      .click()
  const fill = (name, value) => page.fill('dialog [name="' + name + '"]', value)
  const save = async () => {
    await page.click('dialog .actions .primary')
    await page.locator('dialog').waitFor({ state: 'hidden' })
  }
  const navigate = async (path) => {
    await page.goto(url + '/#ledger/' + path)
    await page.waitForSelector('.book-nav')
  }
  const fit = async (label) => {
    for (const width of [1366, 768, 375, 320]) {
      await page.setViewportSize({ width, height: 940 })
      const sizes = await page.evaluate(() => ({
        doc: document.documentElement.scrollWidth,
        sections: [...document.querySelectorAll('.fa-layout section,.fp-panel,.fa-kpis,.fa-plot,.fa-ring')]
          .filter((e) => e.scrollWidth > e.clientWidth + 1)
          .map((e) => [e.className, e.clientWidth, e.scrollWidth]),
      }))
      assert.equal(sizes.doc, width, label + ' 页面宽度超出视口')
      assert.deepEqual(sizes.sections, [], label + ' 图表溢出')
      if (width === 1366 || width === 375)
        await page.screenshot({ animations: 'disabled', path: path.join(dir, label + '-' + width + '.png') })
    }
    await page.setViewportSize({ width: 1366, height: 940 })
  }
  await page.goto(url + '/#ledger')
  await page.waitForSelector('.ledger-totals')
  assert.equal(await page.locator('.ledger-totals strong').first().innerText(), '¥4,876.55')
  await fit('overview')
  await click('analytics:trend:month')
  await page.waitForSelector('[data-act="analytics:trend:month"].active')
  await click('analytics:trend:year')
  await page.waitForSelector('[data-act="analytics:trend:year"].active')
  await click('analytics:trend:custom')
  await fill('from', today)
  await fill('to', today)
  await save()
  await page.waitForSelector('[data-act="analytics:trend:custom"].active')
  await click('book:stats')
  await page.waitForSelector('.fa-comparison')
  await fit('stats')
  for (const mode of ['week', 'quarter', 'year', 'day', 'month']) {
    await click('analytics:mode:' + mode)
    await page.waitForSelector('[data-act="analytics:mode:' + mode + '"].active')
  }
  await click('analytics:shift:-1')
  await page.waitForFunction(() => document.querySelector('.fa-kpis')?.textContent.includes('¥0.00'))
  await click('analytics:mode:custom')
  await fill('from', today)
  await fill('to', today)
  await save()
  await page.waitForSelector('[data-act="analytics:mode:custom"].active')
  await click('book-private')
  await page.waitForSelector('.fa-private')
  assert.equal(await page.locator('.fa-ring').count(), 0)
  await click('book-private')
  await page.waitForSelector('.fa-ring')
  await page.locator('.fa-key').filter({ hasText: '餐饮' }).first().click()
  await page.waitForSelector('.book-row.expense')
  assert.equal(await page.locator('.book-row').count(), 1)
  assert.match(await page.locator('.ledger-filter').innerText(), /计入收支统计/)
  await click('book:budgets')
  await click('planning:edit:budget')
  await fill('name', '本月测试')
  await fill('amount', '150')
  await save()
  await page.waitForSelector('.fp-progress.warning')
  await fit('budget')
  await page.locator('[data-act^="planning:copy:"]').click()
  await fill('name', '下月测试')
  await save()
  await page.waitForFunction(() => document.querySelectorAll('.fp-panel').length === 2)
  await navigate('templates')
  await click('planning:edit:template')
  await fill('name', '模板测试')
  await fill('amount', '12.34')
  await save()
  await page.waitForSelector('[data-act^="planning:use:"]')
  await navigate('schedules')
  await click('planning:edit:schedule')
  await fill('name', '还款测试')
  await page.selectOption('dialog [name="type"]', 'repay')
  await page.selectOption('dialog [name="repay"]', { index: 1 })
  await fill('amount', '100')
  await fill('interest', '1.2')
  await save()
  await page.waitForSelector('[data-act^="planning:toggle:"]')
  await page.locator('[data-act^="planning:toggle:"]').click()
  await page.getByText('恢复', { exact: true }).waitFor()
  await navigate('loans')
  await page.waitForSelector('[data-act^="planning:settle:"]')
  await page.locator('[data-act^="planning:settle:"]').click()
  await page.waitForSelector('dialog #editor')
  assert.equal(await page.inputValue('#editor [name="amount"]'), '500.00')
  const after = await api('state')
  assert.equal(after.budgets.length, 2)
  assert.equal(after.schedules[0].transaction.interest, '1.20')
  assert.equal(after.templates[0].transaction.amount, '12.34')
  assert.deepEqual(issues, [])
  console.log('财务概览、统计、预算、模板、周期还款与借贷交互通过', dir)
}
main()
  .catch(async (e) => {
    console.error(e)
    process.exitCode = 1
  })
  .finally(async () => {
    if (browser) await browser.close()
    app.kill()
  })

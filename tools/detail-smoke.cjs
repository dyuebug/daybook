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
const dir = fs.mkdtempSync(path.join(root, 'detail-'))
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
    const { today, instance } = await api('info')
    const { id } = await api('health', { action: 'drink', instance, date: today, amount: 321 })
    const read = async () => (await api('health?' + new URLSearchParams({ instance, id }))).items[0]
    const original = await read()
    console.log('证据目录', dir)
    browser = await chromium.launch({ channel: 'msedge' })
    const p = await browser.newPage({ serviceWorkers: 'block', viewport: { width: 1366, height: 768 } })
    const errors = []
    p.on('pageerror', (e) => errors.push(e.message))
    p.setDefaultTimeout(5000)
    const trigger = p.locator(`[data-act="detail:${id}"]`)
    const panel = p.locator('#db-detail[open]')
    const note = panel.locator('textarea')
    const save = panel.locator('.primary')
    const close = panel.locator('[data-drawer-close]')
    const closed = async () => {
      await panel.waitFor({ state: 'detached' })
      await p.waitForFunction(() => !history.state?.daybookDetail)
    }
    const open = async () => {
      await trigger.click()
      await note.waitFor()
      assert.equal(await close.evaluate((e) => document.activeElement === e), true)
    }
    const shot = (name) => p.screenshot({ path: path.join(dir, name + '.png') })
    const escape = () => p.keyboard.press('Escape')
    await p.goto(url + '/#home')
    await p.locator('#quick').waitFor()
    await p.goto(url + '/#water')
    await open()
    const width = async () => (await panel.boundingBox()).width
    const compact = await width()
    assert.ok(compact < 600)
    await panel.locator('.detail-width').click()
    assert.ok((await width()) > compact)
    await p.locator('.rowbody').evaluate((el) => el.focus())
    assert.ok(await panel.evaluate((el) => el.contains(document.activeElement)))
    await p.keyboard.press('Control+k')
    assert.equal(await p.locator('#modal[open]').count(), 0)
    await shot('wide')
    await escape()
    await closed()
    assert.equal(await trigger.evaluate((e) => e === document.activeElement), true)
    await p.goForward()
    await note.waitFor()
    await p.reload()
    await note.waitFor()
    assert.equal(await p.locator('#db-detail').count(), 1)
    await p.goBack()
    await closed()
    await p.goBack()
    await p.locator('#quick').waitFor()
    await p.goForward()
    await trigger.waitFor()
    await open()
    const body = '\n备注 <&> 中文'
    await note.fill(body)
    await escape()
    await p.locator('.db-confirm .line').click()
    await p.locator('.db-confirm').waitFor({ state: 'detached' })
    await p.goBack()
    await p.locator('.db-confirm .line').click()
    await p.locator('.db-confirm').waitFor({ state: 'detached' })
    assert.equal(await note.inputValue(), body)
    p.once('dialog', (d) => d.dismiss())
    await p.evaluate(() => {
      location.hash = '#settings'
    })
    await p.waitForURL('**/#water')
    assert.equal(await note.inputValue(), body)
    let posts = 0
    p.on('request', (r) => {
      if (r.method() === 'POST' && r.url().endsWith('/api/health')) posts++
    })
    await panel.locator('form').evaluate((f) => {
      f.requestSubmit()
      f.requestSubmit()
    })
    await closed()
    await p.locator('#toast[data-kind=success]').waitFor()
    const after = await read()
    assert.equal(posts, 1)
    assert.equal(after.body, body)
    assert.equal(after.version, original.version + 1)
    for (const key of ['date', 'time', 'amount', 'measuredAt', 'title', 'timezone'])
      assert.equal(after[key], original[key])
    console.log('宽度、焦点、前进、刷新、返回、离页拦截、单笔写入及原始精度通过')

    await open()
    assert.equal(await note.inputValue(), body)
    await note.fill('冲突保留')
    await api('health', {
      action: 'update',
      instance,
      id,
      version: after.version,
      metric: 'water',
      amount: after.amount,
      body: '外部新版',
    })
    const conflict = p.waitForResponse((r) => r.url().endsWith('/api/health') && r.status() === 409)
    await save.click()
    await conflict
    await panel.locator('output[role=alert]').waitFor()
    assert.equal(await note.inputValue(), '冲突保留')
    assert.equal((await read()).body, '外部新版')
    await p.goBack()
    await p.locator('.db-confirm .primary').click()
    await closed()
    const gate = Promise.withResolvers()
    const loading = p.waitForRequest('**/api/health?*')
    const aborted = p.waitForEvent('requestfailed', (r) => r.url().includes('/api/health?'))
    await p.route(
      '**/api/health?*',
      async (route) => {
        await gate.promise
        await route.continue()
      },
      { times: 1 },
    )
    try {
      await trigger.click()
      await loading
      await close.click()
      await closed()
      await aborted
    } finally {
      gate.resolve()
    }
    await p.route('**/api/health?*', (r) => r.fulfill({ status: 503, json: { error: '暂不可用' } }), { times: 1 })
    await trigger.click()
    await panel.locator('.ds-error button').click()
    await note.waitFor()
    assert.equal(await note.inputValue(), '外部新版')
    await close.click()
    await closed()
    console.log('真实版本冲突、确认放弃、读取取消和重试通过')

    // 服务器落库后故意丢弃回执。重载须重发原包，版本只能增加一次。
    await open()
    const beforeLoss = await read()
    const packets = []
    p.on('request', (request) => {
      if (request.method() === 'POST' && request.url().endsWith('/api/health')) packets.push(request.postDataJSON())
    })
    await p.route('**/api/health', async (route) => {
      const response = await route.fetch()
      assert.ok(response.ok())
      await route.abort('failed')
    }, { times: 1 })
    await note.fill('回执丢失后的备注')
    await save.click()
    await closed()
    await p.locator('#toast[data-kind=pending]').waitFor()
    const replay = p.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/api/health'))
    await p.reload()
    assert.equal((await (await replay).json()).replayed, true)
    assert.equal(packets.length, 2)
    assert.ok(packets[0].requestId)
    assert.deepEqual(packets[1], packets[0])
    const recovered = await read()
    assert.equal(recovered.version, beforeLoss.version + 1)
    assert.equal(recovered.body, '回执丢失后的备注')
    await open()
    assert.equal(await note.inputValue(), recovered.body)
    await note.fill('外部新版')
    await save.click()
    await closed()
    assert.equal((await read()).body, '外部新版')
    console.log('备注回执丢失、刷新同号重放、版本只增一次通过')

    await p.emulateMedia({ colorScheme: 'dark' })
    for (const w of [768, 375, 320]) {
      await p.setViewportSize({ width: w, height: 740 })
      await open()
      if (w <= 600) assert.equal(await width(), w)
      assert.equal(await panel.evaluate((el) => el.scrollWidth <= el.clientWidth), true)
      await shot('dark-' + w)
      await p.goBack()
      await closed()
    }
    await p.goBack()
    await p.locator('#quick').waitFor()
    for (let i = 0; i < 50; i++) await api('health', { action: 'drink', instance, date: today, amount: 100 + i })
    await p.goto(url + '/#water')
    await p.click('[data-act="more"]')
    await open()
    await p.reload()
    await note.waitFor()
    assert.equal(await note.inputValue(), '外部新版')
    await close.click()
    await closed()
    assert.deepEqual(errors, [])
    console.log('平板、手机、全屏、双返回通过')
  } finally {
    await browser?.close()
    for (const proc of children.reverse()) if (proc.pid && proc.exitCode === null) proc.kill()
  }
}
main().catch((e) => {
  console.error(e)
  process.exitCode = 1
})

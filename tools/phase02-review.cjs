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
const dir = fs.mkdtempSync(path.join(root, 'phase02-review-'))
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
    for (let i = 0; i < 51; i++) await api('health', { action: 'drink', instance, date: today, amount: 100 + i })
    browser = await chromium.launch({ channel: 'msedge' })
    const check = async (name, route, fn) => {
      const p = await browser.newPage({ serviceWorkers: 'block', viewport: { width: 375, height: 812 } })
      const errors = []
      p.on('pageerror', (e) => errors.push(e.message))
      p.setDefaultTimeout(4500)
      try {
        await p.goto(url + '/#' + route)
        await fn(p)
        assert.deepEqual(errors, [])
        console.log('PASS', name)
      } catch (err) {
        console.error('FAIL', name, err.message.slice(0, 350))
        process.exitCode = 1
      } finally {
        await p.close()
      }
    }
    const unavailable = (r) => r.fulfill({ status: 503, json: { error: '暂不可用' } })
    await check('翻页失败后继续点击下一页', 'water', async (p) => {
      const more = p.locator('[data-act=more]')
      await more.waitFor()
      const offsets = []
      p.on('request', (r) => {
        if (r.url().includes('/api/list?')) offsets.push(new URL(r.url()).searchParams.get('offset'))
      })
      await p.route('**/api/list?*', unavailable, { times: 1 })
      await more.click()
      await p.locator('.ds-error').waitFor()
      await more.click()
      await p.locator('.ds-error').waitFor({ state: 'detached' })
      assert.deepEqual(offsets, ['50', '50'])
      assert.equal(await p.locator('.listing .row').count(), 1)
    })
    await check('第二页返回失败后重试', 'water', async (p) => {
      await p.click('[data-act=more]')
      await p.locator('[data-act=back]').waitFor()
      await p.route('**/api/list?*', unavailable, { times: 1 })
      await p.click('[data-act=back]')
      await p.locator('.ds-error').waitFor()
      assert.equal(await p.locator('.listing .row').count(), 1)
      await p.click('[data-act=retry-panel]')
      await p.locator('[data-act=more]').waitFor()
      assert.equal(await p.locator('.listing .row').count(), 50)
    })
    await check('设置同页自动刷新保留未提交目标', 'settings', async (p) => {
      const goal = p.locator('#goal input')
      await p.click('[data-am=close]')
      await goal.fill('2301')
      await goal.blur()
      const old = await goal.elementHandle()
      const first = await p.locator('#appearance').elementHandle()
      const loaded = p.waitForResponse('**/api/settings')
      await p.evaluate(() => window.dispatchEvent(new Event('focus')))
      await loaded
      await p.waitForFunction((el) => !el.isConnected, first)
      assert.equal(await goal.inputValue(), '2301')
      assert.equal(await old.evaluate((e) => e.isConnected), true)
      assert.notEqual((await api('info')).goal, 2301)
    })
    await check('保存慢回执不能覆盖后续输入', 'settings', async (p) => {
      const input = p.locator('#goal input')
      await p.click('[data-am=close]')
      const initial = await input.inputValue()
      await input.fill('2381')
      const gate = Promise.withResolvers()
      const started = p.waitForRequest((r) => r.url().endsWith('/api/settings') && r.method() === 'POST')
      let posts = 0
      await p.route('**/api/settings', async (r) => {
        if (r.request().method() === 'POST') {
          posts++
          await gate.promise
        }
        await r.continue()
      })
      await p.click('#goal .primary')
      try {
        await started
        await input.fill(initial)
        await p.locator('#goal').evaluate((f) => f.requestSubmit())
      } finally {
        gate.resolve()
      }
      await p.locator('#toast[data-kind=success]').waitFor()
      assert.equal(posts, 1)
      assert.equal((await api('info')).goal, 2381)
      assert.equal(await input.inputValue(), initial)
      // 空库在设置重绘后会再次打开模型编辑器，编辑期间主动暂停后台刷新。
      await p.click('[data-am=close]')
      await input.blur()
      const old = await p.locator('#appearance').elementHandle()
      const refreshed = p.waitForResponse('**/api/settings')
      await p.evaluate(() => window.dispatchEvent(new Event('focus')))
      await refreshed
      await p.waitForFunction((el) => !el.isConnected, old)
      assert.equal(await input.inputValue(), initial)
      await input.fill('2382')
      await p.click('#goal .primary')
      await p.waitForFunction(() => document.querySelector('#goal')?.getAttribute('aria-busy') === null)
      assert.equal((await api('info')).goal, 2382)
      assert.equal(posts, 2)
    })
    await check('删除等待期间不能并发保存', 'water', async (p) => {
      await p.locator('.listing .rowbody').first().click()
      const input = p.locator('#editor textarea')
      await input.fill('不能并发保存')
      const gate = Promise.withResolvers()
      const started = p.waitForRequest('**/api/delete')
      const writes = []
      p.on('request', (r) => {
        if (/\/api\/(save|delete)$/.test(r.url())) writes.push(new URL(r.url()).pathname)
      })
      await p.route('**/api/delete', async (route) => {
        await gate.promise
        await route.fulfill({ status: 409, json: { error: '记录已变更' } })
      })
      p.once('dialog', (dialog) => dialog.accept())
      try {
        await p.click('#editor [data-act^="remove:"]')
        await started
        await p.locator('#editor').evaluate((form) => form.requestSubmit())
      } finally {
        gate.resolve()
      }
      await p.locator('#editor output[data-kind=conflict],#toast[data-kind=success]').first().waitFor()
      assert.deepEqual(writes, ['/api/delete'])
      assert.equal(await input.inputValue(), '不能并发保存')
      assert.equal(await input.isEditable(), true)
      assert.ok((await api('list?kind=water&day=' + today)).every((row) => !row.body))
    })
    await check('禁用本地存储仍可打开本机设置并预览', 'settings', async (p) => {
      await p.addInitScript(() => {
        Object.defineProperty(window, 'localStorage', {
          get() {
            throw new DOMException('禁止存储', 'SecurityError')
          },
        })
      })
      await p.reload()
      await p.locator('#appearance, #toast[data-kind=error]').first().waitFor()
      assert.equal(await p.locator('#appearance').count(), 1)
      await p.locator('#pref-font').selectOption('large')
      assert.equal(await p.getAttribute('html', 'data-font'), 'large')
      assert.match(await p.textContent('#appearance [role=status]'), /仅本次有效/)
    })
    await check('配对失效保留普通记录', 'weight', async (p) => {
      await p.locator('.listing [data-act="new:weight"]').first().click()
      await p.fill('#editor [name=amount]', '61')
      await p.fill('#editor textarea', '未保存的中文备注')
      await p.route('**/api/save', (r) => r.fulfill({ status: 401, json: {} }), { times: 1 })
      await p.click('#editor .primary')
      await p.locator('#editor output,#pairing').first().waitFor()
      assert.equal(await p.locator('#pairing').count(), 0)
      assert.equal(await p.inputValue('#editor textarea'), '未保存的中文备注')
      assert.equal((await api('list?kind=weight&day=' + today)).length, 0)
    })
  } finally {
    await browser?.close()
    for (const proc of children.reverse()) if (proc.pid && proc.exitCode === null) proc.kill()
  }
}
main().catch((e) => {
  console.error(e)
  process.exitCode = 1
})

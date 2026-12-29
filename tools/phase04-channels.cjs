// 只接受 artifacts 子目录中的单程序，或同一批次的后端与分离前端。
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { start, client } = require('./habit-home-smoke.cjs')
const root = fs.realpathSync(path.join(__dirname, '../artifacts'))
const dev = process.argv.includes('--source')
const bins = process.argv.slice(2).filter((arg) => arg !== '--source').map((f) => fs.realpathSync(f))
assert.ok(
  [1, 2].includes(bins.length) &&
    bins.every(
      (f) => f.startsWith(root + path.sep) && path.dirname(f) === path.dirname(bins[0]) && path.dirname(f) !== root,
    ),
)
const shots = path.join(root, 'phase-review', 'phase-04')
fs.mkdirSync(shots, { recursive: true })
const dir = fs.mkdtempSync(path.join(shots, 'channels-'))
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
        dev ? path.resolve(__dirname, '../frontend') : path.join(path.dirname(bins[1]), 'frontend'),
        '-api-port',
        new URL(url).port,
      ])
    const api = client(url)
    const settings = () => api('settings')
    browser = await chromium.launch({ channel: 'msedge' })
    const p = await browser.newPage({ serviceWorkers: 'block', viewport: { width: 1366, height: 768 } })
    p.setDefaultTimeout(6500)
    const errors = []
    p.on('pageerror', e => errors.push(e.message))
    const target = (act) => p.locator('#settings-channels [data-act="' + act + ':feishu"]')
    const panel = p.locator('#settings-channels')
    const save = p.locator('#connection .primary')
    const form = p.locator('#connection')
    const waitClosed = () => form.waitFor({ state: 'hidden' })
    const address = 'https://open.feishu.cn/open-apis/bot/v2/hook/phase04-test'
    const edit = async (hook = address) => {
      await target('connect').click()
      await form.locator('[name=url]').fill(hook)
      assert.equal(await form.locator('[name=secret]').inputValue(), '')
    }
    // 所有测试请求只给临时空库添加通知配置。手动测试必须拦截，不调用外部服务。
    let testRequests = 0
    let rejectPause = true
    await p.route('**/api/settings', async route => {
      const req = route.request()
      const action = req.method() === 'POST' && req.postDataJSON().action
      if (action === 'test') {
        testRequests++
        return route.fulfill({ status: 200, json: { ok: false } })
      }
      if (action === 'pause' && rejectPause) {
        rejectPause = false
        return route.fulfill({ status: 400, json: { error: '模拟保存失败' } })
      }
      return route.continue()
    })
    await p.goto(url + '/#settings/notifications')
    await panel.waitFor()
    assert.equal(await panel.locator('.channel-row').count(), 5)
    await edit()
    await form.locator('[name=secret]').fill('phase04-synthetic-test')
    await save.click()
    await waitClosed()
    await target('channel-pause').waitFor()
    assert.equal((await settings()).signed.feishu, true)
    await target('channel-pause').click()
    await p.locator('#toast').filter({ hasText: '模拟保存失败' }).waitFor()
    assert.ok(await target('channel-pause').isEnabled())
    assert.ok(!(await settings()).paused.feishu)
    await target('channel-pause').click()
    await target('channel-resume').waitFor()
    await p.reload()
    await target('channel-resume').waitFor()
    assert.equal((await settings()).paused.feishu, true)
    await target('test').click()
    await panel.locator('.test-result.failure').waitFor()
    assert.equal(testRequests, 1)
    assert.equal(await panel.locator('.test-result.success').count(), 0)
    for (const width of [1366, 768, 375, 320]) {
      await p.setViewportSize({ width, height: 800 })
      assert.ok(await panel.evaluate(el => el.scrollWidth <= el.clientWidth + 1))
      for (const button of await panel.locator('button').all()) {
        // 检查实际命中区域，不能只比较整个面板宽度。
        await button.evaluate(el => el.scrollIntoView({ block: 'center', behavior: 'instant' }))
        await button.click({ trial: true })
      }
      await target('channel-resume').evaluate(el => el.scrollIntoView({ block: 'center', behavior: 'instant' }))
      await p.screenshot({ path: path.join(dir, 'notifications-' + width + '.png'), animations: 'disabled' })
    }
    await edit()
    await save.click()
    await waitClosed()
    await p.locator('#toast[data-kind=success]').waitFor()
    const kept = await settings()
    assert.equal(kept.signed.feishu, true)
    assert.equal(kept.paused.feishu, true)
    await edit(address + '-other')
    await save.click()
    await form.locator('output').filter({ hasText: '更换 Webhook' }).waitFor()
    assert.equal((await settings()).signed.feishu, true)
    await form.locator('[name=clearSignature]').check()
    p.once('dialog', dialog => dialog.dismiss())
    await save.click()
    assert.ok(await form.isVisible())
    assert.equal((await settings()).signed.feishu, true)
    p.once('dialog', dialog => dialog.accept())
    await save.click()
    await waitClosed()
    await p.locator('#toast').filter({ hasText: '移除签名' }).waitFor()
    assert.ok(!(await settings()).signed.feishu)
    await target('channel-resume').click()
    await target('channel-pause').waitFor()
    assert.ok(!(await settings()).paused.feishu)
    p.once('dialog', dialog => dialog.accept())
    await target('disconnect').click()
    await target('test').waitFor({ state: 'detached' })
    assert.ok(!(await settings()).channels.feishu)
    assert.deepEqual(errors, [])
    console.log('PASS 渠道配置、暂停失败与刷新、无效测试回执、签名保护和显式移除、恢复与断开', dir)
  } finally {
    await browser?.close()
    for (const proc of children.reverse()) if (proc.pid && proc.exitCode === null) proc.kill()
  }
}
main().catch((e) => {
  console.error(e)
  process.exitCode = 1
})

// 只接受 artifacts 子目录中的单程序，或同一批次的后端与分离前端。
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { start, client } = require('./habit-home-smoke.cjs')
const root = fs.realpathSync(path.join(__dirname, '../artifacts'))
const dev = process.argv.includes('--source')
const bins = process.argv
  .slice(2)
  .filter((arg) => arg !== '--source')
  .map((f) => fs.realpathSync(f))
assert.ok(
  [1, 2].includes(bins.length) &&
    bins.every(
      (f) => f.startsWith(root + path.sep) && path.dirname(f) === path.dirname(bins[0]) && path.dirname(f) !== root,
    ),
)
const shots = path.join(root, 'phase04-wechat')
fs.mkdirSync(shots, { recursive: true })
const dir = fs.mkdtempSync(path.join(shots, 'test-'))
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
    const { instance } = await api('info')
    const startState = await api('assistant?view=wechat')
    assert.equal(startState.instance, instance)
    assert.equal(startState.wechat.bound, false)
    assert.equal(startState.wechat.online, false)
    const conflict = await fetch(url + '/api/assistant/models', {
      method: 'POST',
      headers: { 'X-Daybook': '1', Origin: url, 'Content-Type': 'application/json' },
      body: JSON.stringify({ action: 'save', revision: 123 }),
    })
    assert.equal(conflict.status, 409)
    browser = await chromium.launch({ channel: 'msedge' })
    const context = await browser.newContext({ serviceWorkers: 'block', viewport: { width: 1366, height: 768 } })
    const p = await context.newPage()
    const errors = []
    p.on('pageerror', (e) => errors.push(e.message))
    p.setDefaultTimeout(6000)
    const open = (key) => p.goto(url + '/#settings/' + key)
    // 两个标签页打开同一设置，后提交的旧表单不得覆盖已保存的欢迎语。
    const tab = await p.context().newPage()
    tab.setDefaultTimeout(6000)
    const configure = async (page, text) => {
      await page.goto(url + '/#assistant/agent')
      await page.click('#wx-config summary')
      await page.fill('#wx-config textarea', text)
    }
    await configure(p, 'first')
    await configure(tab, 'second')
    const submit = async (page) => {
      const response = page.waitForResponse((r) => r.url() === url + '/api/assistant' && r.request().method() === 'POST')
      await page.click('#wx-config button')
      return (await response).status()
    }
    assert.equal(await submit(p), 200)
    await p.getByText('助手设置已保存', { exact: true }).waitFor()
    const stale = await submit(tab)
    assert.deepEqual([stale, (await api('assistant')).welcome === 'first'], [409, true])
    await tab.locator('.wx-feedback[role=alert]').waitFor()
    assert.equal(await tab.inputValue('#wx-config textarea'), 'second')
    await tab.close()
    const wx = p.locator('#settings-wechat')
    const button = (action) => wx.locator('[data-connection="' + action + '"]')
    const click = (action) => button(action).click()
    const seen = (text) => wx.getByText(text, { exact: true }).waitFor()
    const fits = async (host) =>
      assert.ok(
        await host.evaluate(
          (el) => el.scrollWidth <= el.clientWidth + 1 && document.documentElement.scrollWidth <= innerWidth + 1,
        ),
      )
    const png = await p.evaluate(() => {
      const c = document.createElement('canvas')
      c.width = c.height = 2
      return c.toDataURL().split(',')[1]
    })
    const calls = []
    const otherDir = fs.mkdtempSync(path.join(shots, 'other-'))
    const other = await service(bins[0], ['-data', otherDir])
    const otherAPI = client(other)
    assert.notEqual((await otherAPI('info')).instance, instance)
    let modelReply = {}, modelInstance, staleStatus
    let state = structuredClone(startState)
    // 禁止任何模拟扫码、发送、绑定请求穿透至真实后端。
    await p.route(/^https?:/, async (route) => {
      const req = route.request(),
        u = new URL(req.url())
      if (u.origin !== url) {
        errors.push('出现外部请求')
        return route.abort()
      }
      if (u.pathname === '/api/assistant/models' && req.method() === 'POST') {
        modelInstance = req.postDataJSON().instance
        if (!staleStatus) {
          const response = await fetch(other + '/api/assistant/models', {
            method: 'POST',
            headers: { 'X-Daybook': '1', Origin: other, 'Content-Type': 'application/json' },
            body: req.postData(),
          })
          staleStatus = response.status
          await response.text()
        }
        return route.fulfill({ json: modelReply })
      }
      if (u.pathname !== '/api/assistant') return route.continue()
      if (req.method() === 'GET') {
        if (!calls.length) return route.continue()
        return route.fulfill({ json: { ...state, action: '' } })
      }
      const data = req.postDataJSON()
      const { action } = data
      calls.push(action)
      const item = state.wechat
      if (data.instance !== instance || data.revision !== item.revision || u.searchParams.get('view') !== 'wechat') {
        errors.push('实例、身份版本或操作范围不符')
        return route.abort()
      }
      if (action === 'login') Object.assign(item, { revision: 'login', status: 'wait', qr: png })
      else if (action === 'poll' && item.status === 'wait') item.status = 'need_verifycode'
      else if (action === 'poll' && data.code === '1234') {
        Object.assign(item, { revision: 'authorized', status: 'connected', bound: true, canNotify: true, qr: '' })
        state.model = '<b>测试模型</b>'
      } else if (action === 'notify') {
        if (!data.enabled) return route.fulfill({ status: 409, json: { error: '身份已变化，请刷新状态' } })
        item.notify = true
      } else if (action === 'test') {
        const count = calls.filter((c) => c === 'test').length
        if (count === 1) return route.fulfill({ status: 400, json: { error: '测试未获确认' } })
        if (count === 2) return route.abort()
        await new Promise((r) => setTimeout(r, 120))
      } else if (action === 'disconnect') {
        state = structuredClone(startState)
      } else {
        errors.push('意外的外部操作')
        return route.abort()
      }
      return route.fulfill({ json: { ...state, action } })
    })
    await open('wechat')
    await button('login').waitFor()
    await fits(wx)
    await click('login')
    await wx.locator('canvas[width="2"]').waitFor()
    const code = wx.locator('[name=code]')
    await code.fill('1234')
    const leave = p.waitForEvent('dialog')
    p.once('dialog', (d) => d.dismiss())
    await p.evaluate(() => {
      location.hash = 'settings/overview'
    })
    await leave
    await p.waitForFunction(() => location.hash === '#settings/wechat')
    assert.equal(await code.inputValue(), '1234')
    p.once('dialog', (d) => d.dismiss())
    await click('refresh')
    assert.equal(await code.inputValue(), '1234')
    await wx.locator('[type=submit]').click()
    await seen('等待轮询确认')
    await seen('<b>测试模型</b>')
    Object.assign(state.wechat, { online: true, messageState: 'ok', messageAt: 1 })
    await click('refresh')
    await seen('已连接')
    await wx.getByText(/已处理并回复/).waitFor()
    await p.setViewportSize({ width: 375, height: 812 })
    await fits(wx)
    await click('notify')
    await seen('微信提醒已开启。')
    await click('notify')
    await seen('身份已变化，请刷新状态')
    await click('test')
    await seen('测试未获确认')
    await click('test')
    await wx.getByText(/操作结果未确认/).waitFor()
    await button('test').evaluate((el) => {
      el.click()
      el.click()
    })
    await seen('平台已受理测试消息，请在微信中核对。')
    assert.equal(calls.filter((c) => c === 'test').length, 3)
    p.once('dialog', (d) => d.accept())
    await click('disconnect')
    await seen('微信身份已解绑，微信提醒已关闭。')
    await click('login')
    await wx.locator('canvas[width="2"]').waitFor()
    const before = calls.length
    await open('notifications')
    const qq = p.locator('#settings-qq-chat')
    await qq.getByText(/消息接收 · 未连接/).waitFor()
    await fits(qq)
    await p.waitForTimeout(1450)
    assert.equal(calls.length, before)
    await open('ai')
    const models = p.locator('#assistant-models')
    await models.getByText(/保存 · HTTP 409/).waitFor()
    await models.locator('[name=name]').fill('测试服务')
    await models.locator('[name=model]').fill('test-model')
    await models.locator('[type=submit]').click()
    await models.getByText(/未确认保存结果/).waitFor()
    assert.equal(await models.locator('[name=name]').inputValue(), '测试服务')
    const staleSnapshot = await otherAPI('assistant/models')
    assert.deepEqual([staleStatus, staleSnapshot.revision, staleSnapshot.models.length], [409, 0, 0])
    // 仅版本增加但保存项缺失，不能清空输入或报告保存成功。
    modelReply = { instance, revision: 1, models: [], enabled: false, defaultId: '' }
    await models.locator('[type=submit]').click()
    await models.getByText(/未确认保存结果/).waitFor()
    assert.equal(await models.locator('[name=name]').inputValue(), '测试服务')
    assert.equal(modelInstance, instance)
    await fits(models)
    assert.deepEqual(errors, [])
    console.log('通过微信状态、扫码、配对码、提醒、冲突、测试消息防重、离页取消、QQ 入口、模型错误与未知回执。')
  } finally {
    await browser?.close()
    for (const proc of children.reverse()) if (proc.pid && proc.exitCode === null) proc.kill()
  }
}
main().catch((e) => {
  console.error(e)
  process.exitCode = 1
})

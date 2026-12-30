const { chromium } = require('playwright')
const { spawn, execFileSync } = require('node:child_process')
const fs = require('node:fs')
const assert = require('node:assert/strict')
const path = require('node:path')
const artifacts = path.join(__dirname, '../artifacts')
fs.mkdirSync(artifacts, { recursive: true })
const dir = fs.mkdtempSync(path.join(artifacts, 'smoke-'))
const servers = []
async function start(executable, args) {
  const child = spawn(executable, ['-port', '0', ...args], { windowsHide: true })
  servers.push(child)
  let timer
  try {
    return await new Promise((resolve, reject) => {
      let output = ''
      timer = setTimeout(() => reject(new Error(executable + ' startup timed out')), 10000)
      child.once('error', reject)
      child.once('close', (code) => reject(new Error(executable + ' exited (' + code + '): ' + output)))
      child.stderr.setEncoding('utf8')
      child.stderr.on('data', function onData(chunk) {
        output += chunk
        const match = output.match(/http:\/\/127\.0\.0\.1:\d+(?=[/\s])/)
        if (match) {
          child.stderr.removeListener('data', onData)
          resolve(match[0])
        }
      })
    })
  } finally {
    clearTimeout(timer)
  }
}
function stopServers() {
  while (servers.length) {
    const child = servers.pop()
    if (child.pid && child.exitCode === null && !child.killed) child.kill()
  }
}
function reportMemory(stage) {
  if (process.platform !== 'win32') return
  const [server] = servers
  const raw = execFileSync(
    'powershell.exe',
    [
      '-NoProfile',
      '-Command',
      `Get-Process -Id ${server.pid} | Select-Object WorkingSet64,PrivateMemorySize64 | ConvertTo-Json -Compress`,
    ],
    { windowsHide: true, encoding: 'utf8' },
  )
  const { WorkingSet64, PrivateMemorySize64 } = JSON.parse(raw)
  const mib = (bytes) => (bytes / 1048576).toFixed(2)
  console.log(stage, 'server working set', mib(WorkingSet64), 'MiB, private', mib(PrivateMemorySize64), 'MiB')
}
async function main() {
  console.log('Smoke artifacts:', dir)
  const backend = await start(process.argv[2] || path.join(__dirname, '../daybook.exe'), ['-data', dir])
  let url = backend
  if (process.argv[3]) {
    for (const path of ['/', '/app/main.js', '/index.html']) {
      const response = await fetch(backend + path, { signal: AbortSignal.timeout(5000) })
      assert.equal(response.status, 404, 'standalone backend should not serve ' + path)
    }
    url = await start(process.argv[3], ['-api-port', new URL(backend).port])
  }
  const headers = { 'X-Daybook': '1', Origin: url }
  const invalid = await fetch(url + '/api/info', {
    headers: { ...headers, Origin: 'https://other.invalid' },
    signal: AbortSignal.timeout(5000),
  })
  assert.equal(invalid.status, 403)
  const settings = await fetch(url + '/api/settings', { headers, signal: AbortSignal.timeout(5000) })
  assert.equal(settings.status, 200)
  const { feed, revisions } = await settings.json()
  const { instance: settingsInstance } = await (await fetch(url + '/api/info', { headers })).json()
  const qqRevision = async () => (await (await fetch(url + '/api/settings', { headers })).json()).revisions['channel.qq']
  const calendar = await fetch(url + '/calendar/' + feed + '.ics', { signal: AbortSignal.timeout(5000) })
  assert.equal(calendar.status, 200)
  assert.match(await calendar.text(), /^BEGIN:VCALENDAR\r\n/)
  const browser = await chromium.launch({ channel: 'msedge', headless: true })
  const page = await browser.newPage({ viewport: { width: 1440, height: 960 } })
  page.setDefaultTimeout(3500)
  const issues = []
  page.on('pageerror', (e) => issues.push(e.message))
  page.on('response', (r) => {
    if (r.status() >= 400 && !r.headers()['x-daybook-mock']) issues.push(r.status() + ' ' + r.url())
  })
  let cancelExit = false, folderName = ''
  page.on('dialog', (d) => {
    if (d.type() === 'prompt') return d.accept(folderName)
    return cancelExit ? d.dismiss() : d.accept()
  })
  const mockError = (route, status, error) =>
    route.fulfill({
      status,
      headers: { 'x-daybook-mock': '1' },
      json: { error },
    })
  const probes = []
  let simulateChannels = false
  let releaseProbe
  const holdProbe = new Promise((resolve) => {
    releaseProbe = resolve
  })
  await page.route('**/api/settings', async (route) => {
    const req = route.request()
    if (req.method() === 'GET' && simulateChannels) {
      return route.fulfill({
        json: {
          channels: {
            wecom: 'ready',
            feishu: 'queued',
            dingtalk: 'sent',
            qq: 'failed',
            email: 'ready',
          },
          deliveries: {
            qq: {
              planned: '2026-12-22 01:23',
              attempts: 3,
              reason: 'QQ 消息发送失败 · HTTP 403，QQ 错误码 112233',
            },
            feishu: { planned: '2026-12-22 01:25', attempts: 1, reason: '请求超时' },
          },
        },
      })
    }
    if (req.method() !== 'POST' || req.postDataJSON().action !== 'test') return route.continue()
    const body = req.postDataJSON()
    probes.push(body)
    if (probes.length === 1) {
      await holdProbe
      return mockError(route, 502, '未收到 QQ 消息回执，请检查网络、机器人凭据、目标 OpenID 和主动发送权限')
    }
    if (body.kind === 'feishu') return mockError(route, 504, '测试超时，未确认是否送达，请先检查接收端')
    return route.fulfill({ json: { ok: true } })
  })
  const click = (a) =>
    page
      .locator('[data-act="' + a + '"]:visible')
      .first()
      .click()
  const fill = (k, v) => page.locator('dialog [name="' + k + '"]').fill(v)
  const wait = (t) => page.getByText(t, { exact: true }).first().waitFor()
  const submit = async () => {
    await page.locator('dialog .primary').click()
    await page.locator('dialog').waitFor({ state: 'hidden' })
  }
  const snap = async (name) => {
    await page.waitForTimeout(280)
    await page.screenshot({ path: path.join(dir, name + '.png'), fullPage: true, mask: [page.locator('.qq-bind strong, .qq-qr, #connection input, #qq-assistant input')] })
    assert.ok(
      await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
      name + ' overflow',
    )
  }
  const go = async (k) => {
    await page.goto(url + '/#' + k)
    // 手机上侧栏默认收起，选中态仍需正确，页面内容应当可见。
    await page.locator('#side [data-act="go:' + k + '"].selected').waitFor({ state: 'attached' })
    await page.locator('#view > :visible').first().waitFor()
  }
  const jump = async (day) => {
    await click('jump')
    await fill('date', day)
    await submit()
    await page.locator('.chosen[data-act="day:' + day + '"]').waitFor()
  }
  const create = async (k, v) => {
    await click('new:choose')
    await page.locator('dialog [data-act="new:' + k + '"]').click()
    if (k === 'note') await checkWriter()
    for (const [key, value] of Object.entries(v)) await fill(key, value)
    await submit()
  }
  const checkWriter = async () => {
    assert.ok(
      await page
        .locator('#writer')
        .evaluate(
          (form) => {
            const box = form.getBoundingClientRect()
            const text = form.elements.body.getBoundingClientRect()
            const full = !form.closest('dialog') ||
              (form.clientWidth === innerWidth && form.clientHeight === innerHeight)
            return full && box.width > 0 && box.right <= innerWidth + 1 &&
              form.scrollWidth <= form.clientWidth + 1 && text.height > 0 &&
              text.top >= 0 && text.bottom <= innerHeight + 1
          },
        ),
    )
  }
  const title = '沿河走到旧书店'
  const prose =
    '早晨出门时，河面上还有一层很薄的雾。桥下有人在钓鱼，身边放着半杯热茶。\n\n顺着河堤一直走，到第二棵梧桐树再拐进去，就能看见那家旧书店。老板把一摞新收来的书搬到门口的长凳上，最上面压着一片银杏叶。\n\n下次去，记得带上那本读完的诗集。'
  const noteCard = (text) => page.locator('.note-card').filter({ hasText: text })
  const noteField = (name) => page.locator('#writer [name="' + name + '"]')
  const noteStatus = (text) => page.locator('.writer-status').filter({ hasText: text }).waitFor()
  const folder = (name) => page.locator('.memo-folders button').filter({ hasText: name }).first()
  const newNote = () => page.locator('#top [data-act="new:note"]').click()
  async function notebookTest() {
    await go('note')
    await noteCard('旅行灵感').waitFor()
    await newNote()
    await checkWriter()
    assert.ok(await page.locator('#writer .danger').isHidden())
    // 暂停第一次自动保存。期间的新输入必须由同一条记录的下一次保存接续。
    let releaseSave
    const holdSave = new Promise((resolve) => {
      releaseSave = resolve
    })
    await page.route(
      '**/api/save',
      async (route) => {
        await holdSave
        await route.continue()
      },
      { times: 1 },
    )
    const firstSave = page.waitForRequest('**/api/save')
    await noteField('title').fill(title)
    await page.keyboard.press('Enter')
    assert.ok(await page.locator('#writer textarea:focus').count())
    await noteField('body').fill('\n一 二🌿')
    await wait('3 字')
    await click('font:up')
    await wait('20 px')
    assert.equal((await firstSave).postDataJSON().title, title)
    await noteStatus('保存中')
    await noteField('body').fill('\n' + prose)
    await noteStatus('保存中')
    releaseSave()
    await noteStatus('已保存')
    await page.reload()
    await noteCard(title).click()
    assert.equal(await noteField('body').inputValue(), '\n' + prose)
    // 切换前的写入失败时，编辑器应保留原文，允许手动重试。
    await page.route('**/api/save', (route) => mockError(route, 503, '保存失败，请重试'), { times: 1 })
    await noteField('body').fill(prose + '\n后记')
    cancelExit = true
    await noteCard('旅行灵感').click()
    await noteStatus('保存失败')
    cancelExit = false
    assert.equal(await noteField('body').inputValue(), prose + '\n后记')
    await page.keyboard.press('Control+s')
    await noteStatus('已保存')
    await noteCard('旅行灵感').click()
    await page.waitForFunction(() => document.querySelector('#writer textarea')?.value.includes('城郊骑行'))
    await noteCard(title).click()
    await page.waitForFunction((title) => document.querySelector('#writer [name=title]')?.value === title, title)
    assert.equal(await noteField('body').inputValue(), prose + '\n后记')
    await noteField('body').fill(prose)
    await click('save-note')
    await noteStatus('已保存')
    await snap('writer')
    await click('focus-mode')
    await page.locator('#writer.focused').waitFor()
    assert.ok(await page.locator('.writer-footer').isHidden())
    assert.ok(await page.locator('#writer .primary').isHidden())
    assert.ok(await page.locator('.writer-status').isVisible())
    await snap('writer-focus')
    await page.keyboard.press('Escape')
    await page.locator('#writer .writer-footer').waitFor()
    const previousDate = await page.inputValue('#writer [name=date]')
    await noteField('date').fill('')
    await click('focus-mode')
    await page.keyboard.press('Control+s')
    await page.locator('#writer .writer-footer').waitFor()
    await noteField('date').fill(previousDate)
    await click('pin-note')
    await noteStatus('已保存')
    await page.locator('#writer .primary').click()
    await page.locator('#writer').waitFor({ state: 'hidden' })
    await page.reload()
    await wait(title)
    assert.equal(await page.locator('.note-card').count(), 2)
    assert.ok((await page.locator('.note-grid').innerText()).includes('<b>路线</b>'))
    await snap('notebook')
    await organizeNotes()
  }
  async function organizeNotes() {
    const search = page.locator('.memo-search input')
    await search.fill('旅行灵感')
    await noteCard(title).waitFor({ state: 'hidden' })
    await noteCard('旅行灵感').waitFor()
    await search.fill('银杏叶')
    await noteCard(title).waitFor()
    await noteCard('旅行灵感').waitFor({ state: 'hidden' })
    await search.fill('不会匹配的正文')
    await page.locator('.note-card').waitFor({ state: 'hidden' })
    await search.fill('')
    await noteCard('旅行灵感').waitFor()
    folderName = '周末'
    await click('folder-add')
    await folder(folderName).waitFor()
    await noteCard(title).waitFor({ state: 'hidden' })
    folderName = '城市漫步'
    await click('folder-rename')
    await folder(folderName).waitFor()
    await newNote()
    const folderSelect = noteField('folderId')
    assert.equal(await folderSelect.locator('option:checked').innerText(), folderName)
    // 服务器已落库但客户端没收到回包。继续写入应复用同一条记录。
    await page.route('**/api/save', async (route) => {
      const response = await route.fetch()
      assert.equal(response.status(), 200)
      await route.abort()
    }, { times: 1 })
    await noteField('body').fill('南门')
    await noteStatus('保存失败')
    await noteField('body').fill('南门集合')
    await noteStatus('已保存')
    await click('close')
    await noteCard('无标题').waitFor()
    await page.reload()
    await noteCard('南门集合').waitFor()
    assert.equal(await page.locator('.note-card').count(), 3)
    // 旧笔记置顶，排在刚刚创建的无标题笔记前。
    assert.ok((await page.locator('.note-card').first().innerText()).includes(title))
    await noteCard(title).click()
    await click('pin-note')
    await noteStatus('已保存')
    await folderSelect.selectOption({ label: folderName })
    await noteStatus('已保存')
    await click('close')
    await folder(folderName).click()
    await noteCard('旅行灵感').waitFor({ state: 'hidden' })
    await noteCard(title).waitFor()
    await noteCard('南门集合').waitFor()
    await snap('memo-folder')
    await click('folder-delete')
    await folder(folderName).waitFor({ state: 'hidden' })
    await folder('未分类').click()
    await noteCard(title).waitFor()
    await noteCard('南门集合').click()
    assert.equal(await folderSelect.inputValue(), '0')
    assert.equal(await noteField('body').inputValue(), '南门集合')
    cancelExit = true
    await click('discard-note')
    cancelExit = false
    assert.equal(await noteField('body').inputValue(), '南门集合')
    await click('discard-note')
    await noteCard('南门集合').waitFor({ state: 'hidden' })
  }
  async function testNotifications() {
    assert.equal(await page.locator('[data-act^="test:"]').count(), 0)
    simulateChannels = true
    await page.reload()
    const row = (k) => page.locator('.channel-row:has([data-act="test:' + k + '"])')
    await click('test:qq')
    await row('qq').locator('.pending').waitFor()
    assert.ok(await row('qq').locator('.soft').isDisabled())
    assert.ok(await row('qq').locator('.danger').isDisabled())
    assert.ok(await row('email').locator('.soft').isEnabled())
    releaseProbe()
    await row('qq').locator('.failure').waitFor()
    assert.match(await row('qq').innerText(), /OpenID/)
    for (const k of ['qq', 'email', 'wecom', 'feishu', 'dingtalk']) {
      await click('test:' + k)
      await row(k)
        .locator(k === 'feishu' ? '.failure' : '.success')
        .waitFor()
    }
    assert.match(await row('email').innerText(), /收件箱/)
    assert.match(await row('qq').innerText(), /\d\d:\d\d:\d\d · 测试消息已获平台受理/)
    assert.match(
      await row('qq').innerText(),
      /最近定时提醒 · 发送失败[\s\S]*01:23 · 已尝试 3 次[\s\S]*112233/,
    )
    assert.match(await row('feishu').innerText(), /等待发送[\s\S]*测试超时/)
    assert.deepEqual(
      probes,
      ['qq', 'qq', 'email', 'wecom', 'feishu', 'dingtalk'].map((kind) => ({ action: 'test', kind, instance: settingsInstance })),
    )
    await snap('notification-test')
    await page.setViewportSize({ width: 320, height: 680 })
    await snap('mobile-notification-test')
    await page.setViewportSize({ width: 1440, height: 960 })
    simulateChannels = false
    await page.reload()
    await page.locator('[data-act="connect:qq"]').waitFor()
    assert.equal(await page.locator('.test-result').count(), 0)
  }
  async function testQQBinding() {
    // 模拟分批到达的网关结果，首条记录到达后必须可以操作，不能等到连接关闭。
    await page.evaluate(() => {
      const original = window.fetch
      window.fetch = (url, options) => {
        if (url !== '/api/qq/bind') return original(url, options)
        const stream = new ReadableStream({
          start(controller) {
            const send = (text) => controller.enqueue(new TextEncoder().encode(text))
            window.binding = { ...options, send }
            if (window.failQQGateway) {
              window.failQQGateway = false
              send('{"error":"QQ 事件订阅权限不足（4014），请检查群聊和私聊事件权限，或手动填写 OpenID"}\n')
              controller.close()
              return
            }
            send('{"code":"0123')
            send('4567"}\n')
          },
        })
        return Promise.resolve(new Response(stream))
      }
    })
    const button = page.locator('.qq-bind button')
    const openid = page.locator('#connection [name=openid]')
    const save = page.locator('#connection .primary')
    const open = async () => {
      await click('connect:qq')
      await fill('appId', '123456')
      await fill('secret', 'fake-qq-secret')
    }
    const start = async (target) => {
      await page.selectOption('#connection [name=target]', target)
      await button.click()
      await wait('01234567')
      assert.match(await page.locator('.qq-bind').innerText(), target === 'group' ? /@机器人/ : /私聊/)
      assert.ok(await openid.isDisabled())
      assert.ok(await save.isDisabled())
      assert.ok(await page.locator('#connection [name=target]').isDisabled())
      assert.deepEqual(await page.evaluate(() => JSON.parse(window.binding.body)), {
        instance: settingsInstance,
        appID: '123456',
        secret: 'fake-qq-secret',
        target,
      })
    }
    await open()
    await page.evaluate(() => {
      window.failQQGateway = true
    })
    await button.click()
    await wait('QQ 事件订阅权限不足（4014），请检查群聊和私聊事件权限，或手动填写 OpenID')
    assert.ok(await openid.isEnabled())
    assert.ok(await save.isEnabled())
    await openid.fill('manual-id')
    assert.equal(await openid.inputValue(), 'manual-id')
    await start('group')
    await page.setViewportSize({ width: 320, height: 680 })
    await snap('mobile-qq-binding')
    assert.ok(await page.locator('#modal').evaluate((m) => m.scrollWidth <= m.clientWidth))
    await page.setViewportSize({ width: 1440, height: 960 })
    await button.click()
    assert.ok(await page.evaluate(() => window.binding.signal.aborted))
    await page.evaluate(() => window.binding.send('{"openID":"late-id"}\n'))
    assert.equal(await openid.inputValue(), '')
    await start('c2c')
    await page.keyboard.press('Escape')
    await page.waitForFunction(() => window.binding.signal.aborted)
    await open()
    await start('group')
    await page.evaluate(() => window.binding.send('{"error":"绑定码已过期"}\n'))
    await wait('绑定码已过期')
    assert.ok(await openid.isEnabled())
    assert.equal(await openid.inputValue(), '')
    for (const target of ['group', 'c2c']) {
      await start(target)
      await page.evaluate(() => window.binding.send('{"openID":"bound-id"}\n'))
      await wait('确认收到并保存')
      assert.equal(await openid.inputValue(), 'bound-id')
      assert.equal(await page.locator('[data-act="disconnect:qq"]').count(), 0)
      if (target === 'group') {
        await page.selectOption('#connection [name=target]', 'c2c')
        assert.equal(await openid.inputValue(), '')
      }
    }
    const request = page.waitForRequest((r) => r.url().endsWith('/api/settings') && r.method() === 'POST')
    await submit()
    assert.deepEqual((await request).postDataJSON(), {
      action: 'connect',
      instance: settingsInstance,
      revision: revisions['channel.qq'],
      kind: 'qq',
      config: { appId: '123456', secret: 'fake-qq-secret', target: 'c2c', openid: 'bound-id' },
    })
    await click('disconnect:qq')
    await page.locator('[data-act="disconnect:qq"]').waitFor({ state: 'detached' })
    await page.reload()
    await page.locator('[data-act="connect:qq"]').waitFor()
  }
  async function testQQAssistant() {
    await click('qq-setup')
    await fill('appId', '123456')
    await fill('secret', 'fake-assistant-secret')
    // 生成本地测试图片，避免把真实机器人的添加码放入仓库。
    const png = await page.evaluate(() => {
      const canvas = document.createElement('canvas')
      canvas.width = canvas.height = 128
      const ctx = canvas.getContext('2d')
      ctx.fillStyle = '#14785e'
      ctx.fillRect(0, 0, 128, 128)
      ctx.fillStyle = 'white'
      ctx.font = '16px sans-serif'
      ctx.fillText('测试图片', 32, 70)
      return canvas.toDataURL().split(',')[1]
    })
    await page.locator('#qq-assistant [name=qr]').setInputFiles({
      name: 'test.png',
      mimeType: 'image/png',
      buffer: Buffer.from(png, 'base64'),
    })
    await submit()
    await wait('绑定助手')
    await page.reload()
    await wait('绑定助手')
    await click('connect:qq')
    const save = page.locator('#connection .primary')
    const target = page.locator('#connection [name=target]')
    assert.equal(await target.inputValue(), 'c2c')
    assert.equal(await page.locator('#connection [name=secret],#connection [name=openid]').count(), 0)
    await page.locator('canvas.qq-qr[width="128"]').waitFor()
    assert.deepEqual(
      await page
        .locator('canvas.qq-qr')
        .evaluate((el) => [...el.getContext('2d').getImageData(0, 0, 1, 1).data]),
      [20, 120, 94, 255],
    )
    await click('qq-mode:custom')
    assert.equal(await page.inputValue('#connection [name=secret]'), '')
    await click('qq-mode:assistant')
    assert.ok(await save.isDisabled())
    const bindPath = '**/api/qq/bind'
    const settingsPath = '**/api/settings'
    const revision = await qqRevision()
    assert.ok(revision)
    const binds = []
    await page.route(bindPath, (route) => {
      binds.push(route.request().postDataJSON())
      return route.fulfill({ body: '{"code":"01234567"}\n{"ticket":"mock-ticket"}\n' })
    })
    // 只有模拟绑定的确认与已绑定状态需要替换。设置、读回、断开、清除仍走真实后端。
    let confirmed
    const mockConfirmation = async (route) => {
      const req = route.request()
      if (req.method() === 'POST') {
        confirmed = req.postDataJSON()
        return route.fulfill({ json: { ok: true } })
      }
      return route.fulfill({
        json: { channels: { qq: 'ready' }, qqAssistant: { ready: true, bound: true, target: 'c2c' } },
      })
    }
    await page.route(settingsPath, mockConfirmation)
    await page.click('.qq-bind button')
    await wait('确认收到并保存')
    // 内置助手只允许私聊。切换模式必须丢弃旧票据，自定义机器人仍可选群。
    assert.deepEqual(await target.locator('option').evaluateAll(els => els.map(el => el.value)), ['c2c'])
    await click('qq-mode:custom')
    await target.selectOption('group')
    assert.equal(await target.inputValue(), 'group')
    await click('qq-mode:assistant')
    assert.ok(await save.isDisabled())
    await page.click('.qq-bind button')
    await wait('确认收到并保存')
    assert.deepEqual(
      binds,
      ['c2c', 'c2c'].map((target) => ({ assistant: true, target, instance: settingsInstance })),
    )
    await page.setViewportSize({ width: 320, height: 680 })
    await snap('mobile-qq-assistant')
    assert.ok(await page.locator('#modal').evaluate((m) => m.scrollWidth <= m.clientWidth))
    await submit()
    await wait('解绑')
    assert.match(await page.locator('#view').innerText(), /日序小助手 · QQ 私聊/)
    assert.deepEqual(confirmed, { action: 'connect', kind: 'qq', ticket: 'mock-ticket', instance: settingsInstance, revision })
    await page.unroute(settingsPath, mockConfirmation)
    await page.unroute(bindPath)
    await click('disconnect:qq')
    await wait('绑定助手')
    await snap('mobile-qq-ready')
    await page.setViewportSize({ width: 1440, height: 960 })
    await click('qq-setup')
    assert.equal(await page.inputValue('#qq-assistant [name=secret]'), '')
    await click('qq-clear')
    await page.locator('#qq-assistant').waitFor({ state: 'hidden' })
    await wait('设置日序小助手')
  }
  try {
    await page.goto(url)
    await wait('今日待办')
    await snap('empty')
    reportMemory('Empty dashboard')
    await page.click('.idle img')
    assert.ok(await page.locator('#quick input:focus').count())
    await click('jump')
    const selected = await page.inputValue('#jump [name=date]')
    const otherDay = selected === '2027-12-31' ? '2028-01-01' : '2027-12-31'
    await fill('date', otherDay)
    await submit()
    await wait('当日待办')
    await click('today')
    await wait('今日待办')
    for (const title of ['整理本周项目计划', '预约周末羽毛球场地', '给阳台的花浇水']) {
      await page.fill('#quick input', title)
      await page.press('#quick input', 'Enter')
      await wait(title)
    }
    await click('mark:3')
    await page.locator('.done.task').waitFor()
    assert.equal(await page.locator('.panel-task .home-progress span').innerText(), '已完成 1 / 3')
    assert.deepEqual(await page.locator('.panel-task progress').evaluate(el => [el.value, el.max]), [1, 3])
    await click('template:0')
    assert.equal(await page.inputValue('#editor [name=title]'), '阅读 30 分钟')
    await page.keyboard.press('Escape')
    await page.locator('#editor').waitFor({state:'hidden'})
    await click('template:0')
    await submit()
    await wait('打卡')
    await click('mark:4')
    await wait('已打卡')
    await create('habit', { title: '睡前冥想', time: '22:30' })
    await create('med', { title: '模拟用药记录', tag: '测试剂量' })
    await click('drink')
    await wait('已记录 250 mL')
    await create('water', { amount: '1000' })
    await create('weight', { amount: '62.5' })
    await create('sport', { title: '骑行', amount: '45', distance: '11.8', kcal: '215' })
    await create('count', {
      title: '新年假期',
      date: new Date(Date.now() + 10 * 86400000).toISOString().slice(0, 10),
    })
    await create('note', { title: '旅行灵感', body: '城郊骑行 <b>路线</b>' })
    await wait('旅行灵感')
    await page.waitForTimeout(2600)
    await snap('dashboard')
    await notebookTest()
    await go('stats')
    await click('chart:sport')
    await wait('运动趋势 · 分钟')
    await snap('stats')
    await go('calendar')
    await page.locator('#cw .cv-month').waitFor()
    await page.goto(url + '/#calendar/classic')
    await page.locator('.grid button').first().waitFor()
    await wait('今日运势')
    await wait('仅供娱乐')
    const reading = await page.locator('.fortune').innerText()
    assert.equal(await page.locator('.grid .now i').count(), 7)
    await snap('calendar')
    await jump('2026-12-31')
    await page.locator('button.holiday-line').click()
    await wait('元旦放假 · 共 3 天')
    await click('next')
    await wait('2027年2月')
    await click('day:2027-02-06')
    await wait('农历正月初一 · 丁未羊年')
    await wait('春节放假 · 共 9 天')
    assert.equal(await page.locator('.grid .rest').count(), 9)
    await snap('calendar-spring')
    await page.locator('.agenda [data-act="new:choose"]').click()
    await page.locator('dialog [data-act="new:task"]').click()
    assert.equal(await page.inputValue('dialog [name=date]'), '2027-02-06')
    await click('close')
    await click('day:2027-02-14')
    await wait('春节调休 · 补班日')
    await page.locator('.chosen .work').waitFor()
    await jump('2028-01-01')
    await wait('本年度放假调休安排暂未收录')
    assert.equal(await page.locator('.chosen .rest').count(), 0)
    await click('today')
    await wait('今日运势')
    assert.equal(await page.locator('.fortune').innerText(), reading)
    await go('settings')
    await testNotifications()
    await testQQBinding()
    await testQQAssistant()
    for (const k of ['wecom', 'feishu', 'dingtalk', 'email']) {
      await click('connect:' + k)
      await click('close')
    }
    for (const target of ['group', 'c2c']) {
      await click('connect:qq')
      await fill('appId', '123456')
      await fill('secret', 'fake-qq-secret')
      await page.selectOption('dialog [name="target"]', target)
      await fill('openid', 'example-openid')
      if (target === 'group') await snap('qq-settings')
      await submit()
      await page.locator('[data-act="disconnect:qq"]').waitFor()
      await click('connect:qq')
      assert.equal(await page.inputValue('dialog [name="secret"]'), '')
      assert.equal(await page.inputValue('dialog [name="openid"]'), '')
      await click('close')
      await click('disconnect:qq')
      await page.locator('[data-act="disconnect:qq"]').waitFor({ state: 'detached' })
    }
    await page.fill('#goal input', '2200')
    await page.click('#goal button')
    await wait('饮水目标已更新')
    await page.waitForTimeout(2650)
    await page.setViewportSize({ width: 390, height: 844 })
    for (const k of [
      'home',
      'calendar',
      'stats',
      'task',
      'habit',
      'med',
      'weight',
      'sport',
      'water',
      'count',
      'note',
      'settings',
    ]) {
      await go(k)
      await snap('mobile-' + k)
      if (k === 'note') {
        await click('show-folders')
        await folder('未分类').waitFor()
        await snap('mobile-folders')
        await folder('未分类').click()
        await noteCard(title).click()
        await checkWriter()
        await snap('mobile-writer')
        await page.setViewportSize({ width: 320, height: 680 })
        await checkWriter()
        await snap('compact-writer')
        await page.setViewportSize({ width: 360, height: 360 })
        await checkWriter()
        await snap('short-writer')
        await page.setViewportSize({ width: 320, height: 680 })
        await click('focus-mode')
        await checkWriter()
        await click('focus-mode')
        await click('close')
        await noteCard(title).waitFor()
        await page.setViewportSize({ width: 390, height: 844 })
      }
      if (k === 'calendar') {
        await page.locator('#cw .cv-month').waitFor()
        await page.goto(url + '/#calendar/classic')
        await page.locator('.grid button').first().waitFor()
        await jump('2027-02-05')
        await wait('农历腊月廿九 · 丙午马年')
        await snap('mobile-spring')
        await page.locator('.almanac').evaluate((element) => element.scrollIntoView({ block: 'start' }))
        await page.screenshot({ path: path.join(dir, 'mobile-details.png') })
        await page.evaluate(() => window.scrollTo(0, 0))
        await page.setViewportSize({ width: 320, height: 680 })
        await snap('compact-spring')
        await page.setViewportSize({ width: 390, height: 844 })
        await click('today')
      }
    }
    await click('search')
    await page.click('#palette [data-command="legacy"]')
    await fill('q', '骑行')
    await submit()
    await wait('旅行灵感')
    await page.getByText('旅行灵感', { exact: true }).click()
    await fill('title', '骑行计划')
    await submit()
    await wait('骑行计划')
    await page.getByText('骑行计划', { exact: true }).click()
    await click('discard-note')
    await page.locator('dialog').waitFor({ state: 'hidden' })
    await page.getByText('骑行计划', { exact: true }).waitFor({ state: 'detached' })
    await go('home')
    await page.locator('[data-act="drink"]').scrollIntoViewIfNeeded()
    // 排队前刷新可能打断 IndexedDB 事务。先验证离页保护，再在请求已落盘后立刻刷新。
    const {instance} = await (await fetch(url + '/api/info', {headers})).json()
    const guarded = () => page.evaluate(() => !dispatchEvent(new Event('beforeunload',{cancelable:true})))
    assert.equal(await guarded(),false)
    await page.evaluate(key=>new Promise(ready=>{
      navigator.locks.request('daybook-habit:'+key,()=>new Promise(resolve=>{
        window.releaseWater=resolve
        ready()
      }))
    }),instance)
    const waterPost = page.waitForRequest(r=>r.url()===url+'/api/health' && r.method()==='POST')
    await click('drink')
    assert.equal(await guarded(),true)
    await page.evaluate(()=>window.releaseWater())
    const packet = (await waterPost).postDataJSON()
    assert.ok(packet.requestId)
    assert.equal(await guarded(),false)
    await page.reload()
    await wait('今日待办')
    await page.locator('.metric.water .metric-info').filter({hasText:'1500'}).waitFor()
    assert.ok((await page.locator('#view').innerText()).includes('1500'))
    const totals = await (await fetch(url+'/api/health?view=summary&metric=water&from='+packet.date+'&to='+packet.date,{headers})).json()
    assert.deepEqual(totals.items.map(r=>r.amount).sort((a,b)=>a-b),[250,250,1000])
    await require('./assistant-smoke.cjs')(page, snap)
    await require('./ledger-smoke.cjs')(page, snap)
    assert.deepEqual(issues, [])
    await require('./tasks-smoke.cjs')(browser, url)
    await require('./tasks-b-smoke.cjs')(browser, url)
    await require('./tasks-4-smoke.cjs')(browser, url)
    await require('./tasks-5-smoke.cjs')(browser, url)
    await require('./tasks-6a-smoke.cjs')(browser, url)
    await require('./tasks-6b-smoke.cjs')(browser, url)
    await require('./tasks-focus-smoke.cjs')(browser, url)
    await require('./tasks-habits-smoke.cjs')(browser, url)
    await require('./tasks-efficiency-smoke.cjs')(browser, url)
    await require('./tasks-insights-smoke.cjs')(browser, url)
    await require('./tasks-ai-smoke.cjs')(browser, url)
    await require('./tasks-9-writes-smoke.cjs')(browser, url)
    await require('./tasks-9-workspace-smoke.cjs')(browser, url)
    await require('./tasks-9-gestures-smoke.cjs')(browser, url)
    reportMemory('After desktop and mobile smoke')
    console.log(
      'Smoke passed: desktop + mobile, CRUD, all ten kinds, writer, built-in and custom QQ binding, 5 mocked notification channels, calendar, settings, stats, search, reload',
    )
  } catch (e) {
    console.error(issues)
    await snap('failed')
    throw e
  } finally {
    await browser.close()
  }
}
process.once('exit', stopServers)
main()
  .catch((e) => {
    console.error(e)
    process.exitCode = 1
  })
  .finally(stopServers)

// node tools/dialog-browser.test.mjs artifacts/<隔离构建目录>/daybook.exe
import test from 'node:test'
import { spawn } from 'node:child_process'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { createRequire } from 'node:module'

const require = createRequire(import.meta.url)
const root = fileURLToPath(new URL('../', import.meta.url))
const program = process.argv[2]
test('原生弹窗的组合输入、嵌套返回、保存状态与持久化', { skip: !program && '需显式指定独立测试程序' }, async () => {
  const { chromium } = require('playwright')
  const { start, client } = require('./habit-home-smoke.cjs')
  const base = fs.realpathSync(path.join(root, 'artifacts'))
  const exe = fs.realpathSync(program)
  assert.ok(exe.startsWith(base + path.sep) && path.dirname(exe) !== base)
  const dir = fs.mkdtempSync(path.join(base, 'dialog-db-'))
  const app = spawn(exe, ['-dev', '-port', '0', '-data', dir], { cwd: root, windowsHide: true })
  let browser
  try {
    const url = await start(app)
    browser = await chromium.launch({ channel: 'msedge', headless: true })
    const p = await browser.newPage({
      serviceWorkers: 'block',
      colorScheme: 'dark',
      viewport: { width: 375, height: 812 },
    })
    p.setDefaultTimeout(4500)
    const errors = []
    p.on('pageerror', (e) => errors.push(e.message))
    await p.goto(url + '/#home')
    await p.locator('#quick-title').waitFor()
    const api = client(url),
      today = (await api('info')).today
    let posts = 0
    p.on('request', (r) => {
      if (r.url().endsWith('/api/save')) posts++
    })
    const focus = async (s) => p.waitForFunction((selector) => document.activeElement.matches(selector), s)
    const close = async () => p.locator('#modal[open]').waitFor({ state: 'detached' })
    const press = async () => p.keyboard.press('Escape')
    const shot = async (name) => p.screenshot({ path: path.join(dir, name + '.png') })
    await p.locator('#top [data-act="new:choose"]').click()
    await p.locator('.chooser [data-act="new:task"]').click()
    await focus('#editor [name=title]')
    await p.locator('#editor [name=title]').fill('测试 <正常>&')
    await p.locator('#editor [name=title]').evaluate((el) => {
      el.dispatchEvent(new CompositionEvent('compositionstart', { bubbles: true }))
      el.form.requestSubmit()
      el.dispatchEvent(new CompositionEvent('compositionend', { bubbles: true }))
    })
    assert.equal(posts, 0)
    await press()
    await focus('.db-confirm .line')
    await shot('nested')
    await press()
    await p.locator('.db-confirm').waitFor({ state: 'detached' })
    assert.equal(await p.locator('#editor [name=title]').inputValue(), '测试 <正常>&')
    await p.locator('.choice-back').click()
    await p.locator('.db-confirm .primary').click()
    await focus('.chooser [data-act="new:task"]')
    await press()
    await close()
    await focus('#top [data-act="new:choose"]')
    console.log('nested and composition OK')
    await p.locator('#quick [data-act="new:task"]').click()
    await press()
    await close()
    await focus('#quick [data-act="new:task"]')
    await p.locator('#quick [data-act="new:task"]').click()
    await p.locator('#editor [name=title]').fill('冲突留稿')
    const body = '备注 <textarea> 测试 ＆ 中文'
    await p.locator('#editor [name=body]').fill(body)
    await p.route('**/api/save', (r) => r.fulfill({ status: 409, json: { error: '数据冲突' } }), { times: 1 })
    await p.locator('#editor .primary').click()
    await p.locator('#editor output[data-kind=conflict]').waitFor()
    await shot('conflict')
    assert.equal(await p.locator('#editor [name=title]').inputValue(), '冲突留稿')
    assert.equal((await api('list?kind=task&day=' + today)).length, 0)
    posts = 0
    const gate = Promise.withResolvers()
    await p.route(
      '**/api/save',
      async (r) => {
        await gate.promise
        await r.continue()
      },
      { times: 1 },
    )
    await p.locator('#editor .primary').click()
    await p.locator('#editor[aria-busy=true] .primary').filter({ hasText: '保存中' }).waitFor()
    await p.locator('#editor').evaluate((f) => f.requestSubmit())
    assert.equal(await p.locator('#editor output[data-kind]').count(), 0)
    await shot('pending')
    await press()
    await close()
    await p.locator('#quick [data-act="new:task"]').click()
    await p.locator('#editor [name=title]').fill('下一条草稿')
    const receipt = p.waitForResponse('**/api/save')
    gate.resolve()
    await receipt
    assert.equal(posts, 1)
    const rows = await api('list?kind=task&day=' + today)
    assert.equal(rows.length, 1)
    assert.equal(rows[0].body, body)
    await p.locator('#toast[data-kind=success]').waitFor()
    assert.equal(await p.locator('#modal[open] #editor [name=title]').inputValue(), '下一条草稿')
    await press()
    await close()
    console.log('conflict, receipt and readback OK', errors)
    // 在旧编辑器下重载首页，删除请求仍须使用编辑器打开时的版本。
    const task = rows[0]
    await p.reload()
    await p.click(`.panel-task [data-act="edit:${task.id}"]`)
    const updated = await p.request.post(url + '/api/save', {
      headers: { 'X-Daybook': '1', Origin: url },
      data: { id: task.id, kind: 'task', date: today, title: '另一窗口更新', taskVersion: task.taskVersion },
    })
    assert.equal(updated.status(), 200)
    await p.goto(url + '/#settings')
    await p.locator('#appearance').waitFor()
    await p.goto(url + '/#home')
    await p.locator('.panel-task .rowbody').filter({ hasText: '另一窗口更新' }).waitFor()
    p.once('dialog', (dialog) => dialog.accept())
    const deletion = p.waitForResponse('**/api/delete')
    await p.click('#editor [data-act^="remove:"]')
    assert.equal((await deletion).status(), 409)
    assert.deepEqual((await deletion).request().postDataJSON(), { id: task.id, taskVersion: task.taskVersion })
    await p.locator('#editor output[data-kind=conflict]').waitFor()
    assert.equal(await p.locator('#editor [name=title]').inputValue(), task.title)
    assert.equal((await api('list?kind=task&day=' + today))[0].title, '另一窗口更新')
    await press()
    await close()
    console.log('stale editor deletion returned 409 and retained updated task')
    await p.goto(url + '/#water')
    await p.locator('.listing .empty').waitFor()
    await p.click('#top [data-act="new:water"]')
    const note = '\n首行留白\n<原样保留> & 中文'
    const memo = p.locator('#editor [name=body]')
    await memo.fill(note)
    await p.click('#editor .primary')
    await close()
    const water = () => api('list?kind=water&day=' + today)
    await p.click('.listing .rowbody')
    assert.equal(await memo.inputValue(), note)
    await p.click('#editor .primary')
    await close()
    assert.deepEqual((await water()).map(row => row.body), [note])
    await p.click('.listing .rowbody')
    await memo.fill('未保存的饮水备注')
    await p.route('**/api/save', r => r.fulfill({ status: 401, json: {} }), { times: 1 })
    await p.click('#editor .primary')
    await p.locator('#modal[open] #editor output[data-kind=error]').filter({ hasText: '配对已失效' }).waitFor()
    assert.equal(await memo.inputValue(), '未保存的饮水备注')
    assert.equal(await p.locator('#pairing').count(), 0)
    assert.deepEqual((await water()).map(row => row.body), [note])
    await press()
    await close()
    console.log('leading newline round trip and 401 draft OK')
    await p.click('.listing .rowbody')
    await p.goto(url + '/#settings')
    await p.locator('#appearance').waitFor()
    const remove = p.locator('#editor [data-act^="remove:"]')
    const changeInstance = (value) => p.evaluate(async (next) => {
      const { s } = await import('/shared/state.js')
      const previous = s.instance
      s.instance = next
      return previous
    }, value)
    const originalInstance = await changeInstance('另一个模拟实例')
    const writes = []
    p.on('request', (r) => {
      if (/\/api\/(save|delete)$/.test(r.url())) writes.push(r.postDataJSON())
    })
    await p.click('#editor .primary')
    await p.locator('#editor output[data-kind=conflict]').filter({ hasText: '数据实例已改变' }).waitFor()
    p.once('dialog', (dialog) => dialog.accept())
    await remove.click()
    assert.deepEqual(writes, [])
    assert.equal(await memo.inputValue(), note)
    assert.equal((await water()).length, 1)
    await changeInstance(originalInstance)
    const [{ id }] = await water()
    p.once('dialog', (dialog) => dialog.accept())
    await remove.click()
    await close()
    assert.deepEqual(writes, [{ id }])
    assert.deepEqual(await water(), [])
    console.log('dialog instance guard and cross-route deletion OK')
    // 仅模拟前端入口可见性，权限仍由后端决定。不触发真实配对或凭据修改。
    await p.route('**/api/info', async (route) => {
      const response = await route.fetch()
      await route.fulfill({ response, json: { ...(await response.json()), local: false } })
    })
    await p.goto(url + '/#settings')
    await p.reload()
    const disconnect = p.locator('[data-act=unpair]')
    await disconnect.click()
    await focus('.db-confirm .line')
    await press()
    await focus('[data-act=unpair]')
    await disconnect.click()
    await focus('.db-confirm .line')
    await p.goto(url + '/#home')
    await p.locator('.db-confirm').waitFor({ state: 'detached' })
    await p.locator('#quick-title').waitFor()
    console.log('unpair cancellation and focus OK')
    assert.deepEqual(errors, [])
    console.log(path.relative(root, dir))
  } finally {
    try {
      await browser?.close()
    } finally {
      if (app.pid && app.exitCode === null) app.kill()
    }
  }
})

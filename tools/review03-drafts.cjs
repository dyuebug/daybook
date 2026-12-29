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
const shots = path.join(root, 'phase-review', 'phase-03')
fs.mkdirSync(shots, { recursive: true })
const dir = fs.mkdtempSync(path.join(root, 'draft-data-'))
const evidence = fs.mkdtempSync(path.join(shots, 'drafts-'))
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
    const { today } = await api('info')
    browser = await chromium.launch({ channel: 'msedge' })
    console.log('草稿证据目录', evidence)
    const failures = []
    async function check(name, test) {
      const p = await browser.newPage({ serviceWorkers: 'block', viewport: { width: 1366, height: 768 } })
      const errors = []
      p.on('pageerror', (e) => errors.push(e.message))
      p.setDefaultTimeout(5000)
      try {
        await test(p)
        assert.deepEqual(errors, [])
        console.log('PASS', name)
      } catch (error) {
        failures.push(name + ' ' + error.message)
      } finally {
        await p.close()
      }
    }
    const home = '#quick-title'
    const modelName = '#model-service [name=name]'
    // 只截取合成表单，绝不捕获配对码、订阅地址或任何密钥。
    const shot = (el, name) => el.screenshot({ path: path.join(evidence, name + '.png'), animations: 'disabled' })
    const guarded = (p) => p.evaluate(() => !window.dispatchEvent(new Event('beforeunload', { cancelable: true })))
    await check('首页提交后跨页再返回，回执更新同一待办列表并保留下一条输入', async (p) => {
      await p.goto(url + '/#home')
      const gate = Promise.withResolvers()
      await p.route('**/api/save', async (route) => {
        await gate.promise
        await route.continue()
      }, { times: 1 })
      const task = '分离验证 · 第一条'
      const next = '下一条待办 🫧'
      const started = p.waitForRequest('**/api/save')
      await p.fill(home, task)
      await p.press(home, 'Enter')
      try {
        await started
        await p.goto(url + '/#water')
        await p.locator('.listing').waitFor()
        await p.goto(url + '/#home')
        await p.locator('#quick[aria-busy]').waitFor()
        await p.fill(home, next)
      } finally {
        gate.resolve()
      }
      await p.locator('#quick:not([aria-busy])').waitFor()
      assert.equal((await api('list?kind=task&day=' + today)).filter((r) => r.title === task).length, 1)
      assert.equal(await p.inputValue(home), next)
      await shot(p.locator('#quick').locator('..'), 'home-receipt')
      assert.equal(await p.getByText(task, { exact: true }).count(), 1)
    })
    await check('编辑中的目标、模型与跨页快速输入在整页退出前受保护', async (p) => {
      await p.goto(url + '/#settings')
      await p.waitForSelector(modelName)
      assert.equal(await guarded(p), false)
      await p.fill(modelName, '临时模型')
      assert.equal(await guarded(p), true, '模型输入未受保护')
      const warning = p.waitForEvent('dialog')
      const refreshing = p.evaluate(() => location.reload())
      const prompt = await warning
      await prompt.dismiss()
      await refreshing
      assert.equal(prompt.type(), 'beforeunload')
      assert.equal(await p.inputValue(modelName), '临时模型')
      await p.fill(modelName, '')
      const initial = await p.inputValue('#goal input')
      await p.fill('#goal input', '2321')
      assert.equal(await guarded(p), true, '目标输入未受保护')
      await p.fill('#goal input', initial)
      assert.equal(await guarded(p), false)
      await p.goto(url + '/#home')
      await p.fill(home, '未添加')
      assert.equal(await guarded(p), true)
      await p.goto(url + '/#weight')
      await p.locator('.listing').waitFor()
      assert.equal(await guarded(p), true)
      await p.goBack()
      await p.waitForSelector(home)
      assert.equal(await p.inputValue(home), '未添加')
      await p.fill(home, '')
      assert.equal(await guarded(p), false)
    })
    await check('模型提交冲突后放弃重载仍保留草稿', async (p) => {
      await p.goto(url + '/#settings')
      const draft = '合成冲突测试'
      await p.fill(modelName, draft)
      await p.fill('#model-service [name=model]', 'demo')
      // 只模拟配置保存响应，完全不访问模型端点。
      await p.route('**/api/assistant/models', (r) =>
        r.fulfill({ status: 409, json: { error: '设置已更新' } }), { times: 1 })
      await p.click('#model-service [type=submit]')
      const reload = p.locator('[data-am=reload]')
      await reload.waitFor()
      await shot(p.locator('#model-service'), '409')
      let asks = 0
      p.on('dialog', async (dialog) => {
        if (++asks === 1) await dialog.dismiss()
        else await dialog.accept()
      })
      await reload.click()
      assert.equal(asks, 1)
      assert.equal(await p.inputValue(modelName), draft)
      await reload.click()
      await p.waitForSelector(modelName)
      assert.equal(asks, 2)
      assert.equal(await p.inputValue(modelName), '')
      assert.equal((await api('assistant/models')).models.length, 0)
    })
    await check('设置同实例重绘保留模型焦点与选区', async (p) => {
      await p.goto(url + '/#settings')
      await p.fill(modelName, '保持输入位置')
      await p.locator(modelName).evaluate((el) => el.setSelectionRange(1, 3))
      await p.evaluate(async () => (await import('/app/navigation.js')).render())
      assert.deepEqual(await p.locator(modelName).evaluate((el) =>
        [el === document.activeElement, el.selectionStart, el.selectionEnd, el.value]), [true, 1, 3, '保持输入位置'])
    })
    // info 切换实例时，模型读响应也必须归属于新实例。分别覆盖不一致和一致两种情况。
    async function switchModelInstance(p) {
      await p.route('**/api/assistant/models',async route => {
        const res = await route.fetch()
        await route.fulfill({response:res,json:{...await res.json(),instance:'review-changed'}})
      },{times:1})
    }
    await check('模型响应实例不一致时不展示可编辑表单', async (p) => {
      await switchModelInstance(p)
      await p.goto(url + '/#settings/ai')
      await p.waitForSelector('#assistant-models [data-am=reload]')
      assert.equal(await p.locator('#model-service').count(),0)
      await p.click('#assistant-models [data-am=reload]')
      assert.equal(await p.inputValue(modelName),'')
    })
    await check('目标保存后发现实例变化，不得继续复用旧实例模型面板', async (p) => {
      await p.goto(url + '/#settings')
      await p.fill(modelName, '上一实例的未保存配置')
      await p.route('**/api/info', async (route) => {
        const res = await route.fetch()
        await route.fulfill({ response: res, json: { ...(await res.json()), instance: 'review-changed' } })
      }, { times: 1 })
      await switchModelInstance(p)
      await p.fill('#goal input', '2203')
      await p.click('#goal .primary')
      await p.locator('#toast[data-kind=success]').waitFor()
      assert.equal((await api('info')).goal, 2203)
      assert.equal(await p.inputValue(modelName), '')
      assert.equal((await api('assistant/models')).models.length, 0)
    })
    await check('旧弹窗保存回执不得清空重新输入的同名待办', async (p) => {
      await p.goto(url + '/#home')
      const gate = Promise.withResolvers()
      const task = '同标题下一条'
      await p.fill(home, task)
      await p.click('#quick [data-act="new:task"]')
      await p.route('**/api/save', async (route) => {
        await gate.promise
        await route.continue()
      }, { times: 1 })
      const started = p.waitForRequest('**/api/save')
      try {
        await p.click('#editor .primary')
        await started
        await p.keyboard.press('Escape')
        await p.locator('#editor').waitFor({ state: 'hidden' })
        await p.fill(home, '')
        await p.fill(home, task)
      } finally {
        gate.resolve()
      }
      await p.locator('#toast[data-kind=success]').waitFor()
      assert.equal((await api('list?kind=task&day=' + today)).filter((r) => r.title === task).length, 1)
      assert.equal(await p.inputValue(home), task)
    })
    await check('切换实例后设置读取失败时清理旧表单，重试仅加载新设置', async (p) => {
      await p.goto(url + '/#settings')
      await p.fill(modelName, '不能跨实例提交')
      await p.route('**/api/settings', (r) => r.fulfill({ status: 503, json: { error: '暂时不可用' } }), { times: 1 })
      const status = await p.evaluate(async () => {
        const { s } = await import('/shared/state.js')
        s.instance = 'review-changed'
        return (await import('/app/navigation.js')).render().then(() => 0, (e) => e.status)
      })
      assert.equal(status, 503)
      await p.waitForSelector('[data-act=retry-panel]')
      assert.equal(await p.locator('#goal, #model-service').count(), 0)
      await switchModelInstance(p)
      await p.click('[data-act=retry-panel]')
      assert.equal(await p.inputValue(modelName), '')
      assert.equal((await api('assistant/models')).models.length, 0)
    })
    assert.deepEqual(failures, [])
  } finally {
    await browser?.close()
    for (const proc of children.reverse()) if (proc.pid && proc.exitCode === null) proc.kill()
  }
}
main().catch((e) => {
  console.error(e)
  process.exitCode = 1
})

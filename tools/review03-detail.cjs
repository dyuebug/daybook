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
const shots = path.join(root, 'phase-review', 'phase-03')
fs.mkdirSync(shots, { recursive: true })
const dir = fs.mkdtempSync(path.join(shots, 'detail-'))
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
    const { today, instance } = await api('info')
    const { id } = await api('health', { action: 'drink', instance, date: today, amount: 321 })
    const read = async () => (await api('health?' + new URLSearchParams({ instance, id }))).items[0]
    const original = await read()
    console.log('证据目录', dir)
    browser = await chromium.launch({ channel: 'msedge' })
    const cases = []
    const check = async (name, fn) => {
      const p = await browser.newPage({ serviceWorkers: 'block', viewport: { width: 390, height: 844 } })
      const errors = []
      p.on('pageerror', (e) => errors.push(e.message))
      p.setDefaultTimeout(3500)
      const note = p.locator('#db-detail textarea')
      const trigger = (key = id) => p.locator(`[data-act="detail:${key}"]`)
      const shot = () => p.screenshot({ path: path.join(dir, name + '.png') })
      try {
        await p.goto(url + '/#home')
        await p.locator('#quick-title').waitFor()
        await p.goto(url + '/#water')
        await trigger().waitFor()
        await fn({ p, note, trigger, shot })
        assert.deepEqual(errors, [])
        console.log('PASS', name)
      } catch (err) {
        console.log('FAIL', name, err.message.slice(0, 280))
        cases.push(name)
        await shot().catch(() => {})
      } finally {
        await p.close()
      }
    }
    await check('legacy', async ({ p, note, trigger, shot }) => {
      // 旧接口允许保留扩展字段，备注操作不能误删旧数据。
      const response = await fetch(url + '/api/save', {
        method: 'POST',
        headers: { 'X-Daybook': '1', Origin: url, 'Content-Type': 'application/json' },
        body: JSON.stringify({ title: '历史饮水', date: today, time: '00:01', kind: 'water', amount: 310,
          tag: '验证', distance: 1, kcal: 3, remind: true }),
      })
      assert.equal(response.status, 200)
      const { id } = await response.json()
      const get = async () => (await api('health?' + new URLSearchParams({ instance, id }))).items[0]
      const old = await get()
      await p.reload()
      await trigger(id).click()
      await note.fill('仅修改备注')
      await shot()
      await p.locator('#db-detail .primary').click()
      await p.locator('#toast[data-kind=success]').waitFor()
      const next = await get()
      assert.equal(next.body, '仅修改备注')
      for (const key of ['remind', 'distance', 'kcal', 'amount', 'title', 'tag', 'date', 'time', 'measuredAt'])
        assert.equal(next[key], old[key], key + ' 被改写')
    })
    await check('session', async ({ p, note, trigger, shot }) => {
      const block = Promise.withResolvers()
      const reading = Promise.withResolvers()
      await p.route('**/api/health?*', async (route) => {
        const response = await route.fetch()
        reading.resolve()
        await block.promise
        await route.fulfill({ response }).catch(() => {})
      }, { times: 1 })
      await trigger().click()
      await reading.promise
      await p.evaluate(async () => (await import('/shared/api.js')).unpair())
      block.resolve()
      await p.locator('#db-detail :is([role=alert],textarea)').first().waitFor()
      await shot()
      assert.equal(await note.count(), 0, '断开后不应展示迟到的健康详情')
      assert.match(await p.locator('#db-detail').innerText(), /配对|授权/)
    })
    await check('dirty-session', async ({ p, note, trigger, shot }) => {
      await trigger().click()
      await note.fill('未保存的备注')
      await p.evaluate(async () => (await import('/shared/api.js')).unpair())
      await shot()
      assert.equal(await note.inputValue(), '未保存的备注')
      assert.ok(await p.locator('#db-detail .primary').isDisabled(), '会话失效后仍可提交')
      assert.match(await p.locator('#db-detail').innerText(), /配对|授权/)
      assert.equal((await read()).version, original.version)
    })
    await check('skip-back', async ({ p, note, trigger, shot }) => {
      await trigger().click()
      await note.fill('未保存的备注')
      let dialogs = 0
      p.on('dialog', async (event) => { dialogs++; await event.dismiss() })
      const warned = p.waitForEvent('dialog')
      await p.evaluate(() => history.go(-2))
      await warned
      await p.waitForFunction(() => location.hash === '#water' && history.state?.daybookDetail && document.querySelector('#db-detail[open]'))
      await shot()
      assert.equal(dialogs, 1)
      assert.equal(await note.inputValue(), '未保存的备注')
    })
    assert.deepEqual(cases, [])
  } finally {
    await browser?.close()
    for (const proc of children.reverse()) if (proc.pid && proc.exitCode === null) proc.kill()
  }
}
main().catch((e) => {
  console.error(e)
  process.exitCode = 1
})

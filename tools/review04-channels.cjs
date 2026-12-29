const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { start, client } = require('./habit-home-smoke.cjs')
const root = fs.realpathSync(path.join(__dirname, '../artifacts'))
const bins = process.argv.slice(2).map(f => fs.realpathSync(f))
assert.ok([1,2].includes(bins.length) && bins.every(f =>
  f.startsWith(root + path.sep) && path.dirname(f) === path.dirname(bins[0]) && path.dirname(f) !== root))
const dir = fs.mkdtempSync(path.join(root, 'review04-channels-'))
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
      url = await service(bins[1], ['-dir', path.join(path.dirname(bins[1]), 'frontend'), '-api-port', new URL(url).port])
    const api = client(url)
    browser = await chromium.launch({channel:'msedge'})
    const page = await browser.newPage({serviceWorkers:'block'})
    page.setDefaultTimeout(6000)
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    const status = async click => {
      const [response] = await Promise.all([
        page.waitForResponse(r => r.url().endsWith('/api/settings') && r.request().method() === 'POST'),
        click(),
      ])
      return response.status()
    }
    await page.goto(url + '/#settings/preferences')
    await page.locator('#goal input').fill('2400')
    await api('settings', {requestId:undefined,action:'goal', goal:2600})
    const staleGoal = await status(() => page.click('#goal button'))
    const persisted = (await api('info')).goal
    if (staleGoal === 409) {
      await page.locator('#goal output,#toast').filter({hasText:'已变更'}).first().waitFor()
      assert.equal(await page.inputValue('#goal input'), '2400')
    }
    page.on('dialog', d => d.accept())
    await page.goto(url + '/#settings/notifications')
    await page.click('[data-act="connect:feishu"]')
    const config = {url:'https://open.feishu.cn/open-apis/bot/v2/hook/mock'}
    await page.fill('#connection [name=url]',config.url)
    await api('settings',{requestId:undefined,action:'connect', kind:'feishu', config})
    const staleChannel = await status(() => page.click('#connection .primary'))
    if (staleChannel === 409) {
      await page.locator('#connection output').filter({hasText:'已变更'}).waitFor()
      assert.ok(await page.isVisible('#connection'))
    }
    console.log({staleGoal,persisted,staleChannel})
    assert.deepEqual([staleGoal,persisted,staleChannel],[409,2600,409])
    assert.deepEqual(errors,[])
  } finally {
    await browser?.close()
    for (const proc of children.reverse()) if (proc.pid && proc.exitCode === null) proc.kill()
  }
}
main().catch(e => {console.error(e); process.exitCode = 1})

// 只接受 artifacts 子目录中的单程序，或同一批次的后端与分离前端。
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { start, client } = require('./habit-home-smoke.cjs')
const root = fs.realpathSync(path.join(__dirname, '../artifacts'))
const dev = process.argv.includes('--dev')
const bins = process.argv
  .slice(2)
  .filter((s) => s !== '--dev' && s !== '--timings')
  .map((f) => fs.realpathSync(f))
assert.ok(
  [1, 2].includes(bins.length) &&
    bins.every(
      (f) => f.startsWith(root + path.sep) && path.dirname(f) === path.dirname(bins[0]) && path.dirname(f) !== root,
    ),
)
const dir = fs.mkdtempSync(path.join(root, 'settings-review-'))
const children = []
async function service(file, args) {
  const proc = spawn(file, ['-port', '0', ...args], { cwd: dir, windowsHide: true })
  children.push(proc)
  return start(proc)
}
async function main(check, hasTouch) {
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
    const list = await api('tasks/lists', { name: '测试清单 <日程>' })
    await api('settings', { action:'goal', goal:2234, requestId:undefined })
    const evidence = path.join(root, 'phase-review', 'phase-04')
    fs.mkdirSync(evidence, { recursive: true })
    const shots = hasTouch && fs.mkdtempSync(path.join(evidence, bins.length === 1 ? 'center-single-' : 'center-split-'))
    if (shots) console.log('截图', shots)
    browser = await chromium.launch({ channel:'msedge' })
    const ctx = await browser.newContext({ hasTouch,serviceWorkers:'block', viewport:{ width:1366, height:850 } })
    const p = await ctx.newPage()
    p.setDefaultTimeout(7000)
    const errors = []
    p.on('pageerror', e => { errors.push(e.message); console.log('页面脚本异常', e.message) })
    const section = name => '.sc[data-section="' + name + '"]'
    const visit = async name => {
      await p.goto(url + '/#settings' + (name === 'index' ? '' : '/' + name))
      await p.waitForSelector(section(name))
    }
    const shot = async name => {
      await p.screenshot({ path:path.join(shots, name + '.png'), animations:'disabled' })
      const overflow = await p.evaluate(() => document.documentElement.scrollWidth - innerWidth)
      if (overflow > 1) console.log(name, overflow, await p.evaluate(() => [...document.querySelectorAll('.sc *')]
        .filter(el => el.getBoundingClientRect().right > innerWidth + 1)
        .map(el => [el.tagName, el.id, el.className, el.offsetWidth]).slice(-15)))
      assert.ok(overflow <= 1, name)
    }
    await check({p,api,url,dir,visit,section,shot,browser,instance,list})
    assert.deepEqual(errors,[])
  } finally {
    await browser?.close()
    for (const proc of children.reverse()) if (proc.pid && proc.exitCode === null) proc.kill()
  }
}
module.exports = (check, hasTouch = false) => main(check, hasTouch).catch((e) => {
  console.error(e)
  process.exitCode = 1
})

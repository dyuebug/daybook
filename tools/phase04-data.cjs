// node tools/phase04-data.cjs <独立 artifacts 子目录中的单程序，或同批次后端及分离前端>
const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { start, client } = require('./habit-home-smoke.cjs')
const root = fs.realpathSync(path.join(__dirname, '../artifacts'))
const bins = process.argv.slice(2).map((name) => fs.realpathSync(name))
assert.ok([1, 2].includes(bins.length) && bins.every((name) =>
  name.startsWith(root + path.sep) && path.dirname(name) === path.dirname(bins[0]) && path.dirname(name) !== root))
const dir = fs.mkdtempSync(path.join(root, 'settings-data-'))
const evidence = path.join(root, 'phase-review', 'phase-04')
fs.mkdirSync(evidence, { recursive: true })
const shots = fs.mkdtempSync(path.join(evidence, 'data-'))
console.log('截图', shots)
const children = []
async function launch(file, args) {
  const proc = spawn(file, ['-port', '0', ...args], { cwd: dir, windowsHide: true })
  children.push(proc)
  return start(proc)
}

async function main() {
  let browser
  try {
    let url = await launch(bins[0], ['-data', path.join(dir, 'db')])
    if (bins.length === 2) {
      url = await launch(bins[1], ['-dir', path.join(path.dirname(bins[1]), 'frontend'), '-api-port', new URL(url).port])
    }
    const api = client(url)
    const before = await api('system/storage')
    const version = await api('system/version')
    assert.equal((await api('system/status')).sharing.enabled, false)
    assert.ok(before.databaseBytes > 0 && before.taskVersion > 0 && before.attachmentBytes === 0)
    assert.equal((await api('knowledge/backups')).items.length, 0)

    browser = await chromium.launch({ channel: 'msedge' })
    const p = await browser.newPage({ viewport: { width: 1366, height: 768 }, serviceWorkers: 'block' })
    p.setDefaultTimeout(9000)
    const errors = []
    p.on('pageerror', (e) => errors.push(e.message))
    const shot = async (name) => {
      assert.ok(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), '横向溢出 ' + name)
      await p.screenshot({ path: path.join(shots, name + '.png'), animations: 'disabled' })
    }
    const system = p.locator('#settings-system')
    const data = p.locator('#settings-data')
    const visit = async (route) => p.goto(url + '/#settings/' + route)
    const loaded = async (panel) => {
      await panel.locator('.sys-facts').first().waitFor()
      await panel.locator('button[data-diagnostic]:disabled').first().waitFor({ state: 'hidden' })
    }
    await visit('system')
    await loaded(system)
    assert.equal(await system.locator('.sys-job').count(), (await api('system/jobs')).jobs.length)
    assert.ok((await system.innerText()).includes(version.version))
    assert.ok((await system.innerText()).includes('v' + before.taskVersion + ' · v' + before.calendarVersion))
    assert.equal(await system.locator('.sys-warning').count(), 0)
    await system.locator('.sys-job summary').first().click()
    await system.locator('.sys-job[open] dl').first().waitFor()
    await shot('system')
    const failure = { status: 503, json: { error: 'private-error' } }
    await p.route('**/api/system/jobs', (r) => r.fulfill(failure), { times: 1 })
    const retry = system.getByRole('button', { name: '刷新后台作业' })
    await retry.click()
    await system.locator('.sys-warning').waitFor()
    assert.ok(!(await system.innerText()).includes('private-error'))
    assert.ok((await system.innerText()).includes(version.version))
    await retry.click()
    await system.locator('.sys-job').first().waitFor()
    console.log('PASS 系统作业、版本、数据库版本和局部失败恢复')

    await visit('privacy')
    await p.click('#privacy-ledger')
    await p.click('[data-act="data:settings"]')
    const savedSettings = (await api('finance/state')).settings
    assert.equal(savedSettings.privacy, false)
    await p.check('#data-settings [name=privacy]')
    await p.click('#data-settings .primary')
    await p.locator('dialog').waitFor({ state:'hidden' })
    assert.deepEqual((await api('finance/state')).settings, { ...savedSettings, privacy: true })
    await p.goto(url + '/#ledger/overview')
    await p.waitForSelector('.ledger-totals')
    await p.reload()
    await p.waitForSelector('.ledger-totals')
    assert.equal(await p.locator('.ledger-totals strong').first().innerText(), '••••')
    await p.click('[data-act="book-private"]')
    await p.waitForFunction(() => document.querySelector('.ledger-totals strong')?.textContent?.includes('¥'))
    assert.deepEqual((await api('finance/state')).settings, savedSettings)
    console.log('PASS 财务隐私设置回读、刷新遮罩、眼睛按钮恢复与无关字段保留')

    const backupDir = path.join(dir, 'db', 'knowledge-backups')
    fs.mkdirSync(backupDir, { recursive: true })
    const onlyBroken = path.join(backupDir, '1700000000001-' + 'b'.repeat(26) + '.zip')
    fs.writeFileSync(onlyBroken, '', { flag: 'wx' })
    assert.deepEqual((await api('knowledge/backups')).items.map(item => item.invalid), [true])
    const summary = p.locator('[data-status=backup]')
    await visit('overview')
    await p.waitForFunction(() => !document.querySelector('[data-status=backup]').innerText.includes('读取中'))
    await shot('broken-only')
    assert.match(await summary.innerText(), /1 份归档无法识别/)
    fs.renameSync(onlyBroken, path.join(dir, 'broken-test.zip'))
    await p.route('**/api/knowledge/backups', r => r.fulfill({ json: {
      policy: { enabled: false, hours: 24, keep: 7, last: 0 }, items: [{ createdAt: 'invalid' }],
    } }), { times: 1 })
    await p.click('[data-sc=refresh]')
    await p.waitForSelector('[data-status=backup]:has-text("暂不可用")')
    await p.route('**/api/knowledge/backups', r => r.fulfill({ json: {
      policy: { enabled: true, hours: 12, keep: 7, last: 1700000000000 }, items: [],
    } }), { times: 1 })
    await p.click('[data-sc=refresh]')
    await p.waitForSelector('[data-status=policy]:has-text("每 12 小时")')
    assert.equal(await summary.innerText(), '暂无归档')
    await p.click('[data-sc=refresh]')
    await p.waitForSelector('[data-status=policy]:has-text("未开启")')
    await p.waitForSelector('[data-status=backup]:has-text("暂无归档")')
    console.log('PASS 损坏归档、畸形响应、历史成功与现存归档区分、恢复后刷新')

    await visit('data')
    await loaded(data)
    assert.match(await data.innerText(), /未开启/)
    await data.locator('.sys-guide summary').click()
    await data.locator('.sys-guide ol').waitFor()
    await shot('data')
    await data.locator('[href="#knowledge/backups"]').click()
    await p.click('[data-backup=integrity]')
    await p.waitForSelector('[data-backup=report]')
    await p.click('[data-backup=create]')
    await p.waitForSelector('[data-archive]')
    const archives = await api('knowledge/backups')
    assert.equal(archives.items.length, 1)
    assert.equal(archives.items[0].type, 'manual')
    await p.fill('.kb-bk-plan [name=hours]', '48')
    await p.fill('.kb-bk-plan [name=keep]', '5')
    const saved = p.waitForResponse((r) => r.url().endsWith('/api/knowledge/backups/policy') && r.status() === 200)
    await p.click('[data-backup=policy]')
    await saved
    await p.waitForSelector('[data-backup=policy]:enabled')
    const { policy } = await api('knowledge/backups')
    assert.deepEqual([policy.enabled, policy.hours, policy.keep], [false, 48, 5])
    await p.goBack()
    await loaded(data)
    assert.match(await data.innerText(), /1 份 ·/)
    await data.locator('[href="#knowledge/export"]').click()
    await p.waitForSelector('[data-portable=save]')
    await p.goBack()
    await loaded(data)
    await data.locator('[href="#ledger/data"]').click()
    await p.waitForSelector('[data-act="data:restore"]')
    const download = p.waitForEvent('download')
    await p.click('[data-act="data:backup"]')
    const backup = await download
    assert.equal(fs.readFileSync(await backup.path()).subarray(0, 2).toString(), 'PK')
    console.log('PASS 知识库检查、备份、计划持久化和导出入口，账本 ZIP 下载')

    await p.emulateMedia({ colorScheme: 'dark' })
    await p.setViewportSize({ width: 375, height: 812 })
    await visit('data')
    await loaded(data)
    await shot('mobile-data')
    await visit('system')
    await loaded(system)
    await shot('mobile-system')
    const gate = Promise.withResolvers()
    await p.route('**/api/system/storage', async (route) => {
      await gate.promise
      await route.fulfill(failure).catch(() => {})
    }, { times: 1 })
    try {
      await Promise.all([
        p.waitForRequest('**/api/system/storage'),
        system.getByRole('button', { name: '刷新数据库结构' }).click(),
      ])
      await visit('data')
      await loaded(data)
    } finally {
      gate.resolve()
    }
    await data.locator('[href="#ledger/data"]').waitFor()
    assert.equal(await data.locator('.sys-warning').count(), 0)
    assert.equal((await api('knowledge/backups')).items.length, 1)
    // 无法识别的空 ZIP 会省略 size 属性。仍需提示异常并正确汇总有效备份。
    const broken = path.join(dir, 'db', 'knowledge-backups', '1700000000000-' + 'a'.repeat(26) + '.zip')
    fs.writeFileSync(broken, '', { flag: 'wx' })
    await data.getByRole('button', { name: '刷新知识库' }).click()
    await data.getByText('1 份归档无法识别', { exact: false }).waitFor()
    assert.doesNotMatch(await data.innerText(), /NaN|undefined/)
    assert.equal((await api('knowledge/backups')).items.filter(item => !item.invalid).length, 1)
    await visit('overview')
    await p.waitForSelector('[data-status=backup]:has-text("1 份归档无法识别")')
    assert.match(await summary.innerText(), /上次归档/)
    await shot('mixed-archives')
    assert.deepEqual(errors, [])
    console.log('PASS 375px 深色视口，跨页迟到响应不覆盖当前卡片', dir)
  } finally {
    await browser?.close()
    for (const proc of children.reverse()) if (proc.pid && proc.exitCode === null) proc.kill()
  }
}
main().catch((error) => {
  console.error(error)
  process.exitCode = 1
})

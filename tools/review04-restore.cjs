// node tools/review04-restore.cjs artifacts/release-<批次>
// 只在新建目录中操作。原始测试库与恢复副本绝不同时运行。
const { spawn, execFileSync } = require('node:child_process')
const { once } = require('node:events')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { start } = require('./habit-home-smoke.cjs')
const root = fs.realpathSync(path.join(__dirname, '../artifacts'))
assert.equal(process.argv.length, 3)
const release = fs.realpathSync(process.argv[2])
assert.ok(release.startsWith(root + path.sep))
function executable(name) {
  const file = fs.realpathSync(path.join(release, name + (process.platform === 'win32' ? '.exe' : '')))
  assert.equal(path.dirname(file), release)
  return file
}
const app = executable('daybook')
const backup = executable('daybook-backup')
const cwd = fs.mkdtempSync(path.join(root, 'review04-restore-'))
const source = path.join(cwd, 'source')
const copy = path.join(cwd, 'copy')
const archive = path.join(cwd, 'archive')
function offline(action, data) {
  const args = [action, '-backup', archive]
  if (data) args.push('-data', data)
  execFileSync(backup, args, { cwd, windowsHide: true, stdio: 'pipe', timeout: 30000 })
  console.log('PASS offline', action)
}

async function withApp(dir, test) {
  const proc = spawn(app, ['-port', '0', '-data', dir], { cwd, windowsHide: true })
  try {
    const url = await start(proc)
    const api = async (route, body) => {
      const res = await fetch(url + '/api/' + route, {
        method: body ? 'POST' : 'GET',
        headers: { 'X-Daybook': '1', Origin: url, 'Content-Type': 'application/json' },
        body: body && JSON.stringify(body),
        signal: AbortSignal.timeout(15000),
      })
      assert.ok(res.ok, route + ' HTTP ' + res.status)
      return res.json()
    }
    await test(api)
  } finally {
    if (proc.pid && proc.exitCode === null && proc.signalCode === null) {
      const stopped = once(proc, 'close')
      proc.kill()
      await stopped
    }
  }
}

async function main() {
  let date, archiveId
  async function check(api, goal, amounts) {
    assert.equal((await api('info')).goal, goal)
    const records = await api('health?metric=water&from=' + date + '&to=' + date)
    assert.deepEqual(records.items.map(i => i.amount).sort((a,b) => a-b), amounts)
    const { items, policy } = await api('knowledge/backups')
    assert.deepEqual([policy.enabled, policy.hours, policy.keep], [false, 48, 5])
    assert.ok(items.length === 1 && !items[0].invalid && items[0].id === archiveId)
    assert.ok((await api('system/storage')).databaseBytes > 0)
  }
  await withApp(source, async api => {
    const info = await api('info')
    date = info.habitToday
    await api('settings', { action: 'goal', goal: 2345 })
    await api('health', { action: 'drink', requestId: 'review04-source', date, amount: 150, instance: info.instance })
    await api('knowledge/backups/policy', { enabled: false, hours: 48, keep: 5 })
    const created = await api('knowledge/backups/create', { note: '隔离恢复验收' })
    archiveId = created.id
    assert.ok(archiveId)
    await check(api, 2345, [150])
  })
  offline('create', source)
  offline('verify')
  offline('restore', copy)
  await withApp(copy, async api => {
    await check(api, 2345, [150])
    await api('settings', { action: 'goal', goal: 2567 })
    const write = { action: 'drink', requestId: 'review04-copy', date, amount: 230, instance: (await api('info')).instance }
    await api('health', write)
    await api('health', write)
    await check(api, 2567, [150, 230])
  })
  await withApp(copy, api => check(api, 2567, [150, 230]))
  await withApp(source, api => check(api, 2345, [150]))
  offline('verify')
  console.log('PASS 目标、知识库策略和归档、饮水去重、重启持久化、原库隔离', cwd)
}
main().catch(error => {
  console.error(error instanceof assert.AssertionError ? error.message : error.name)
  process.exitCode = 1
})

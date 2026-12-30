// node tools/review07-storage.cjs <artifacts 下 Phase 06 后端与备份工具所在目录> <Phase 07 构建目录>
// 每次都新建空目录。只停本脚本的子进程，所有备份在停止后进行，仅用本地规则。
const assert = require('node:assert/strict')
const { spawn, execFileSync } = require('node:child_process')
const { once } = require('node:events')
const fs = require('node:fs')
const path = require('node:path')
const { DatabaseSync } = require('node:sqlite')
const { start, client } = require('./habit-home-smoke.cjs')

const artifacts = fs.realpathSync(path.resolve(__dirname, '../artifacts'))
function binary(dir, name) {
  const file = fs.realpathSync(path.join(dir, name + '.exe'))
  assert(file.startsWith(artifacts + path.sep) && path.dirname(file) !== artifacts)
  return file
}
const legacy = binary(process.argv[2], 'daybook-backend')
const oldTool = binary(process.argv[2], 'daybook-backup')
const app = binary(process.argv[3], 'daybook')
const tool = binary(process.argv[3], 'daybook-backup')
const base = path.join(artifacts, 'phase-review', 'phase-07')
fs.mkdirSync(base, { recursive: true })
const work = fs.mkdtempSync(path.join(base, 'storage-'))
const dir = name => path.join(work, name)
const run = (bin, ...args) => execFileSync(bin, args, { cwd: work, windowsHide: true, timeout: 30000 })
async function serve(bin, name, check) {
  const child = spawn(bin, ['-port', '0', '-data', dir(name)], { cwd: work, windowsHide: true })
  const closed = once(child, 'close')
  try {
    await check(client(await start(child)))
  } finally {
    if (child.pid && child.exitCode === null && child.signalCode === null) child.kill()
    await closed
  }
}
function inspect(name, check) {
  const db = new DatabaseSync(path.join(dir(name), 'daybook.db'), { readOnly: true })
  try {
    assert.equal(db.prepare('PRAGMA integrity_check').get().integrity_check, 'ok')
    assert.equal(db.prepare('PRAGMA foreign_key_check').all().length, 0)
    check(sql => Object.values(db.prepare(sql).get())[0])
  } finally {
    db.close()
  }
}
async function measure(name, read, check) {
  const durations = []
  for (let i = 0; i <= 40; i++) {
    const then = performance.now()
    const data = await read()
    durations.push(performance.now() - then)
    check(data)
  }
  const first = durations.shift()
  durations.sort((a, b) => a - b)
  console.log(name, 'ms first / warm n=40 p50 / p95', ...[first, durations[19], durations[37]].map(x => x.toFixed(2)))
}

async function main() {
  console.log('隔离目录', path.relative(artifacts, work))
  let instance
  const goal = 2468
  fs.mkdirSync(dir('original'))
  await serve(legacy, 'original', async api => {
    instance = (await api('info')).instance
    assert(instance)
    await api('settings', { action: 'goal', goal, requestId: undefined })
    await api('tasks/lists', { name: '旧清单' })
  })
  const checkOld = sql => assert.equal(sql("SELECT count(*) FROM sqlite_schema WHERE name LIKE 'assistant_%' AND name IN ('assistant_plans','assistant_actions')"), 0)
  inspect('original', checkOld)
  run(oldTool, 'create', '-data', dir('original'), '-backup', dir('old'))
  run(tool, 'verify', '-backup', dir('old'))
  run(tool, 'restore', '-backup', dir('old'), '-data', dir('upgrade'))
  inspect('upgrade', checkOld)
  const verifyIdentity = async api => {
    const info = await api('info')
    assert.equal(info.instance, instance)
    assert.equal(info.goal, goal)
    assert((await api('tasks/catalog')).lists.some(list => list.name === '旧清单'))
  }
  const send = (api, requestId, text) => api('agent', { action: 'send', instance, modelId: 'local', requestId, text })
  const confirm = (p, requestId) => ({ action: 'confirm', requestId, instance, planId: p.id, conversationId: p.conversationId, version: p.version })
  const count = async (api, n) => assert.equal((await api('tasks?limit=20')).items.length, n)
  let saved, pending, receipt
  await serve(app, 'upgrade', async api => {
    await verifyIdentity(api)
    assert.equal((await api('agent')).plans.length, 0)
    saved = confirm(await send(api, 'send-1', '新建任务 归档前'), 'confirm-1')
    receipt = await api('agent', saved)
    assert.equal(receipt.state, 'succeeded')
    assert.equal(receipt.receipts.length, 1)
    pending = confirm(await send(api, 'send-2', '新建任务 恢复后'), 'confirm-2')
    await count(api, 1)
  })
  inspect('upgrade', sql => assert.equal(sql("SELECT value FROM prefs WHERE key='agent.schema'"), '1'))
  run(tool, 'create', '-data', dir('upgrade'), '-backup', dir('new'))
  run(tool, 'verify', '-backup', dir('new'))
  run(tool, 'restore', '-backup', dir('new'), '-data', dir('restore'))
  await serve(app, 'restore', async api => {
    await verifyIdentity(api)
    assert.deepEqual(await api('agent', saved), receipt)
    await count(api, 1)
    assert.equal((await api('agent', pending)).state, 'succeeded')
    await count(api, 2)
  })
  await serve(app, 'restore', async api => {
    await verifyIdentity(api)
    assert.equal((await api('agent', pending)).state, 'succeeded')
    await count(api, 2)
    assert.equal((await api('agent')).plans.length, 2)
    await measure('2计划 GET agent', () => api('agent'), data => assert.equal(data.plans.length, 2))
    for (let i = 0; i < 1000; i++) {
      assert.equal((await send(api, 'history-' + i, '查看任务')).state, 'succeeded')
    }
  })
  await serve(app, 'restore', async api => {
    await verifyIdentity(api)
    await measure('1002计划 GET agent', () => api('agent'), data => {
      assert.equal(data.plans.length, 100)
      assert.equal(data.plans[0].requestId, 'history-999')
      assert.equal(data.plans.at(-1).requestId, 'history-900')
    })
    await measure('1002计划 GET agent?requestId', () => api('agent?requestId=confirm-1'), data => assert.deepEqual(data, receipt))
    await count(api, 2)
  })
  inspect('restore', sql => {
    assert.equal(sql('SELECT count(*) FROM assistant_plans'), 1002)
    assert.equal(sql("SELECT count(*) FROM assistant_actions WHERE state='succeeded' OR state='waiting_confirmation'"), 1004)
    assert.equal(sql("SELECT count(*) FROM records WHERE kind='task' AND title IN ('归档前','恢复后')"), 2)
  })
  run(oldTool, 'restore', '-backup', dir('old'), '-data', dir('rollback'))
  await serve(legacy, 'rollback', verifyIdentity)
  inspect('rollback', checkOld)
  console.log('通过：旧备份、升级、恢复、重放、待确认计划写入与重启、大历史、完整性、旧版回退')
}
main().catch(err => {
  console.error(err)
  process.exitCode = 1
})

// node tools/automation09-restart.cjs artifacts/release-.../daybook.exe
// 使用新目录和随机端口，只允许站内规则。等待下一分钟的真实调度，再重启检查周期去重。
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { spawn } = require('node:child_process')
const { once } = require('node:events')
const { setTimeout: delay } = require('node:timers/promises')
const { start, client } = require('./habit-home-smoke.cjs')

const root = fs.realpathSync(path.join(__dirname,'../artifacts'))
const bin = fs.realpathSync(process.argv[2])
assert.ok(bin.startsWith(root+path.sep) && path.dirname(bin) !== root)
const dir = fs.mkdtempSync(path.join(root,'automation09-'))
let child
async function launch() {
  child = spawn(bin,['-port','0','-data',dir],{ cwd:dir, windowsHide:true })
  return client(await start(child))
}
async function stop() {
  if (!child?.pid || child.exitCode !== null || child.signalCode) return
  const exit = once(child,'exit')
  child.kill()
  await exit
}
async function verify() {
  const api = await launch()
  const {instance} = await api('info')
  const next = new Date(Date.now()+62000).toISOString()
  const rule = {template:'morning',channel:'local',zone:'UTC',time:next.slice(11,16),
    start:next.slice(0,10),end:next.slice(0,10),enabled:true}
  const created = await api('automation',{action:'save',instance,rule})
  assert.equal(created.rules.length,1)
  const deadline = Date.now()+100000
  while (!(await api('automation')).history.length) {
    assert.ok(Date.now()<deadline,'等待规则触发超时')
    await delay(1500)
  }
  const {items} = await api('notifications')
  assert.equal(items.length,1)
  const [notice] = items
  assert.equal(notice.module,'automation')
  assert.equal(notice.state,'sent')
  assert.equal(notice.read,false)
  await api('notifications',{instance,action:'read',id:notice.id,revision:notice.revision,requestId:undefined})
  await stop()
  const restored = await launch()
  const result = await restored('automation')
  assert.equal(result.instance,instance)
  assert.equal(result.history.length,1)
  assert.equal(result.history[0].attempts,1)
  assert.equal(result.history[0].cycle,rule.start)
  assert.equal(result.history[0].ruleId,created.rules[0].id)
  const after = await restored('notifications')
  assert.equal(after.items.length,1)
  assert.equal(after.items[0].id,notice.id)
  assert.equal(after.items[0].read,true)
  console.log('实际定时、重启去重与已读持久化通过')
}
verify().finally(stop).catch(e => { console.error(e); process.exitCode=1 })

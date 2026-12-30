// node tools/preferences09-recovery.cjs artifacts/release-.../daybook.exe
// 只停本测试启动的子进程。原库、备份和恢复目录均在新建的隔离目录内。
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const {spawn, execFileSync} = require('node:child_process')
const {once} = require('node:events')
const {start, client} = require('./habit-home-smoke.cjs')

const root = fs.realpathSync(path.join(__dirname,'../artifacts'))
const app = fs.realpathSync(process.argv[2])
const backup = fs.realpathSync(path.join(path.dirname(app),'daybook-backup.exe'))
assert.ok(app.startsWith(root+path.sep) && path.dirname(app)!==root && path.dirname(app)===path.dirname(backup))
const dir = fs.mkdtempSync(path.join(root,'prefs09-restore-'))
const source = fs.mkdtempSync(path.join(dir,'source-'))
const archive = path.join(dir,'backup')
const target = path.join(dir,'restored')

async function session(data, check) {
  const proc = spawn(app,['-port','0','-data',data],{cwd:dir, windowsHide:true})
  try {
    await check(client(await start(proc)))
  } finally {
    if (proc.pid && proc.exitCode===null && !proc.signalCode) {
      const stopped = once(proc,'exit')
      proc.kill()
      await stopped
    }
  }
}

async function verify() {
  let change, saved, rule
  await session(source,async api => {
    const {instance} = await api('info')
    change = {instance,version:0,action:'save',key:'drink',value:'375',confirm:true,requestId:'restore-first'}
    saved = await api('preferences',change)
    assert.equal(saved.version,1)
    const rules = await api('automation',{instance,action:'save',rule:{
      template:'morning',channel:'local',zone:'UTC',time:'08:00',enabled:false,
    }})
    rule = rules.rules[0]
    assert.equal(rule.enabled,false)
  })
  for (const args of [['create','-data',source],['verify'],['restore','-data',target]]) {
    execFileSync(backup,[...args,'-backup',archive],{cwd:dir,windowsHide:true,timeout:30000})
  }
  await session(target,async api => {
    assert.deepEqual((await api('automation')).rules,[rule])
    assert.deepEqual(await api('preferences',change),saved)
    const updated = await api('preferences',{...change,version:1,value:'425',requestId:'restore-second'})
    assert.equal(updated.version,2)
  })
  await session(target,async api => {
    const p = await api('preferences?scope=water')
    assert.equal(p.instance,change.instance)
    assert.equal(p.version,2)
    assert.deepEqual(p.items,{drink:{value:'425',enabled:true}})
    assert.deepEqual((await api('automation')).history,[])
  })
  console.log('隔离备份、验证、恢复、规则回读、偏好原包重试与再次写入重启通过')
}
verify().catch(e => { console.error(e); process.exitCode=1 })

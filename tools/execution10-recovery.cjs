// node tools/execution10-recovery.cjs artifacts/release-.../daybook.exe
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
const dir = fs.mkdtempSync(path.join(root,'execution10-restore-'))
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
  let item, instance, saved, before, template, command
  const read = api=>api(item+'?instance='+instance)
  const relations = api=>api(item+'/relations?instance='+instance)
  const library = api=>api('tasks/templates?instance='+instance)
  await session(source,async api=>{
    instance=(await api('info')).instance
    const t=await api('tasks',{instance,title:'分段交付',estimateMinutes:100,dueDate:'2029-04-01'})
    const peer=await api('tasks',{instance,title:'准备资料'})
    item='tasks/'+t.id
    const {version}=await api(item+'/relations',{instance,action:'add',direction:'before',
      version:t.version,peerId:peer.id,peerVersion:peer.version})
    before=await relations(api)
    assert.equal(before.waiting,1)
    await api('tasks/templates',{instance,action:'saveTask',sourceId:t.id,version,name:'交付模板',baseDate:'2029-03-30'})
    template=await library(api)
    assert.equal(template.items.length,1)
    const part=startAt=>({startAt,endAt:startAt+3600,timezone:'UTC'})
    const first=await api(item+'/time-block',{instance,action:'add',version,timeBlock:part(1800000000)})
    command={instance,action:'add',requestId:'restore-second',version:first.version,timeBlock:part(1800003600)}
    saved=await api(item+'/time-block',command)
    assert.equal(saved.timeBlocks.length,2)
  })
  for (const args of [['create','-data',source],['verify'],['restore','-data',target]]) {
    execFileSync(backup,[...args,'-backup',archive],{cwd:dir,windowsHide:true,timeout:30000})
  }
  const [first,second]=saved.timeBlocks
  const {blockId,...changed}=second
  changed.endAt+=600
  await session(target,async api=>{
    assert.deepEqual((await relations(api)).items,before.items)
    assert.deepEqual(await library(api),template)
    await api(item+'/time-block',command)
    assert.deepEqual((await read(api)).timeBlocks,saved.timeBlocks)
    await api(item+'/time-block',{instance,version:saved.version,requestId:'restore-edit',
      action:'set',blockId,timeBlock:changed})
  })
  await session(target,async api=>{
    const current=await read(api)
    assert.equal(current.version,saved.version+1)
    assert.equal(current.dueDate,saved.dueDate)
    assert.equal(current.estimateMinutes,100)
    assert.deepEqual(current.timeBlocks,[first,{blockId,...changed}])
    const history=await api(item+'/activity?instance='+instance)
    assert.equal(history.items.filter(x=>x.action==='block').length,3)
    assert.equal(history.originalEstimate,100)
  })
  console.log('分段、模板、依赖、动态、恢复后重试和单段改写再次重启通过',dir)
}
verify().catch(e=>{ console.error(e); process.exitCode=1 })

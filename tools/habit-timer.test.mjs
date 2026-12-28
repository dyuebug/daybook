import test from 'node:test'
import assert from 'node:assert/strict'

// 在本测试进程中只启用纯数据转换，不启动标签间广播。
globalThis.window = new EventTarget()
globalThis.BroadcastChannel = undefined
const { timerTarget, timerRecord, timerTransition } = await import('../frontend/shared/habit-timer.js')

const habit = {
  id:12,version:8,name:'骑车',
  day:{planned:true,goal:{recordType:'duration',kind:'daily',unit:'分钟'}},
}
const start = {date:'2026-12-31',startedAt:Date.parse('2026-12-31T23:59:58.576+08:00'),requestId:'timer-12'}

test('只接受计划中可换算的时长习惯和累计运动关联',()=>{
  const target = timerTarget(habit,{})
  assert.equal(target.unit,'分钟')
  assert.equal(timerTarget({...habit,archived:true},{}),null)
  assert.equal(timerTarget({...habit,day:{...habit.day,planned:false}},{}),null)
  for (const unit of ['次','页','km','']) {
    assert.equal(timerTarget({...habit,day:{planned:true,goal:{...habit.day.goal,unit}}},{}),null)
  }
  for (const metric of ['sleep','water','kcal','distance'])
    assert.equal(timerTarget(habit,{link:{mode:'sum',metric}}),null)
  assert.equal(timerTarget(habit,{link:{mode:'exists',metric:'sport'}}),null)
  const quantity = {...habit,day:{planned:true,goal:{recordType:'quantity',unit:'分钟'}}}
  assert.equal(timerTarget(quantity,{}),null)
  assert.equal(timerTarget(quantity,{link:{mode:'sum',metric:'sport'}}).metric,'sport')
})

test('跨年结束或重载后重试仍使用开始日期、时刻、原版本及同一操作标识',()=>{
  const timer = {...start,target:timerTarget(habit,{}),elapsed:90123}
  const record = timerRecord(timer,'device')
  assert.deepEqual(record,{path:'tasks/habits',body:{
    instance:'device',action:'check',id:12,version:8,amount:1.5,requestId:'timer-12',
    date:'2026-12-31',occurredAt:'2026-12-31T15:59:58.000Z',
  },label:'骑车 +1.5 分钟'})
  assert.deepEqual(timerRecord(JSON.parse(JSON.stringify(timer)),'device'),record)
})

test('运动关联只写健康原件并携带关联版本',()=>{
  const target = timerTarget(habit,{link:{metric:'sport',mode:'sum'}})
  const record = timerRecord({...start,target,elapsed:1200000},'device')
  assert.deepEqual(record,{path:'health',body:{
    instance:'device',action:'create',habitId:12,habitVersion:8,amount:20,requestId:'timer-12',
    date:'2026-12-31',metric:'sport',measuredAt:'2026-12-31T15:59:58.000Z',title:'骑车',
  },label:'骑车 +20 分钟'})
})

test('计时只换算完整秒，日目标保留三位小数，周目标只累加完整单位',()=>{
  const amount=(unit,elapsed,weekly=false)=>timerRecord({
    ...start,target:{...timerTarget(habit,{}),unit,weekly},elapsed,
  },'device').body.amount
  assert.equal(amount('秒',1499),1)
  assert.equal(amount('分钟',999),0)
  assert.equal(amount('min',1000),.017)
  assert.equal(amount('小时',5400000),1.5)
  assert.equal(amount('小时',5400000,true),1)
  assert.equal(amount('分钟',59999,true),0)
})

test('暂停跨过午夜，恢复计时不累计暂停时段，先确认放弃才删除草稿',()=>{
  const t = {...start,target:timerTarget(habit,{}),mode:'running',elapsed:0,resumedAt:start.startedAt}
  const paused = timerTransition(t,'pause',start.startedAt+1100)
  const resumed = timerTransition(JSON.parse(JSON.stringify(paused)),'resume',start.startedAt+601100)
  const stopped = timerTransition(resumed,'stop',start.startedAt+630000)
  assert.equal(stopped.elapsed,30000)
  assert.equal(timerRecord(stopped,'device').body.amount,.5)
  const abandon = timerTransition(stopped,'cancel')
  assert.equal(abandon.discard,true)
  assert.equal(timerTransition(abandon,'discard'),null)
  const interrupted = {...stopped,mode:'saving'}
  const back = timerTransition(timerTransition(interrupted,'cancel'),'back')
  assert.equal(back.mode,'saving')
  assert.deepEqual(timerRecord(back,'device'),timerRecord(interrupted,'device'))
})

import test from 'node:test'
import assert from 'node:assert/strict'
import { progressAt, timerText, duration } from '../frontend/pages/tasks/focus-time.js'

test('后台跨过截止点后倒计时封顶，跨日仅统计今天的运行区段',()=>{
  const session = {mode:'pomodoro',state:'running',planned:1500,elapsed:300,resumedAt:1000,targetAt:2200}
  assert.deepEqual(progressAt(session,1450,1300),{seconds:750,fraction:.5,due:false,today:150})
  assert.deepEqual(progressAt(session,9000,1300),{seconds:0,fraction:1,due:true,today:900})
  assert.equal(progressAt(session,900,1300).seconds,1200)
})

test('暂停时长不参与累计，休息时间不参与专注，正计时不受小时限制',()=>{
  const paused = {mode:'countup',state:'paused',elapsed:500}
  assert.equal(progressAt(paused,99999).seconds,500)
  const live = {...paused,state:'running',resumedAt:2000}
  assert.equal(progressAt(live,6700).seconds,5200)
  assert.equal(progressAt({...live,mode:'short'},6700).today,0)
  assert.equal(timerText(5200),'01:26:40')
  assert.equal(timerText(25*60),'25:00')
  assert.equal(duration(3661),'1 时 1 分 1 秒')
})

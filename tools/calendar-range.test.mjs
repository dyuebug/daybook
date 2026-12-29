import test from 'node:test'
import assert from 'node:assert/strict'
import { routeFor, step, viewDays, windowFor, indexItems } from '../frontend/pages/calendar/range.js'

test('深链接优先，非法日期、未知视图和多余路径按恢复点或今天处理',()=>{
  const saved={mode:'agenda',day:'2027-01-31'}
  assert.deepEqual(routeFor('calendar/day/2028-02-29',saved),{mode:'day',day:'2028-02-29'})
  for (const invalid of ['calendar','calendar/year/2027-02-29','calendar/month/2028-02-29/foo','calendar/week/9999-01-01','calendar/toString/2027-01-01']) {
    assert.deepEqual(routeFor(invalid,saved),saved)
  }
  assert.deepEqual(routeFor('calendar',{mode:'invalid',day:'0000-00-00'},'2026-07-15'),{mode:'month',day:'2026-07-15'})
})
test('保留期望日并夹到日期边界',()=>{
  assert.equal(step('month','2027-01-31',1),'2027-02-28')
  assert.equal(step('month','2027-02-28',1,31),'2027-03-31')
  assert.equal(step('year','2028-02-29',1),'2029-02-28')
  for(const mode of ['month','week','day','year','3day','4day','agenda']) {
    assert.equal(step(mode,'9998-12-31',1),'9998-12-31')
    assert.equal(step(mode,'1900-01-01',-1),'1900-01-01')
  }
})
test('窗口周一开始，边界外留白，直到次日的排他上界',()=>{
  assert.equal(viewDays('month','2028-02-29').length,42)
  assert.deepEqual(windowFor(viewDays('week','2028-02-29')),{from:'2028-02-28',until:'2028-03-06'})
  assert.equal(viewDays('agenda','2028-02-29').length,28)
  assert.deepEqual(viewDays('3day','9998-12-31'),['9998-12-31','',''])
  assert.equal(windowFor(viewDays('month','9998-12-31')).until,'9999-01-01')
})
test('跨日条目在当天仅计一次，午夜结束不落入次日',()=>{
  const days = viewDays('4day','2028-02-28')
  const item = {key:'event:1:single',start:'2028-02-27T22:30:00Z',end:'2028-03-01T00:00:00Z'}
  const {byDay} = indexItems(days,[item,item,{key:'note:1:business',allDay:true,startDate:days[0]}])
  assert.deepEqual(days.map(day=>byDay.get(day).length),[2,1,0,0])
})

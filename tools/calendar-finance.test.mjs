import test from 'node:test'
import assert from 'node:assert/strict'
import { financeLabel,financeDetail } from '../frontend/pages/calendar/finance.js'
import { canDrag } from '../frontend/pages/calendar/gesture-time.js'

test('财务摘要缺少金额时不补零，实际退款显示为负支出',()=>{
  const finance={kind:'daily',count:2}
  assert.equal(financeLabel({finance}),'实际 · 2 笔')
  Object.assign(finance,{income:'0.00',expense:'-42.30'})
  assert.match(financeLabel({finance}),/收 ¥0.00 . 支 −¥42.30/)
})

test('计划按用途标明金额含义，仅链接原账本',()=>{
  for(const [kind,expected,page] of [['goal','目标缺口','savings'],['repay','未还本金','loans'],
    ['collect','待收本金','loans'],['subscription','预计','subscriptions'],['schedule','预计','schedules']]) {
    const item={finance:{kind},source:'financeSummary',allDay:true,timeKind:'planned',capabilities:{move:true}}
    assert.equal(canDrag(item,'UTC'),false)
    assert.equal(financeLabel(item),'计划')
    item.finance.amount='123.45'
    assert.equal(financeLabel(item),'计划 · '+expected+' ¥123.45')
    financeDetail({open(_,body){assert.ok(body.includes('href="#ledger/'+page+'"'))}},item)
  }
})

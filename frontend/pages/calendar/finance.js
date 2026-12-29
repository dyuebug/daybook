import { currency } from '../ledger/api.js'
import { s } from '../../shared/state.js'
import { esc } from '../../shared/ui.js'

const money=value=>currency(value,{precision:s.ledgerPrecision})
const target={daily:'transactions',schedule:'schedules',subscription:'subscriptions',repay:'loans',collect:'loans',goal:'savings'}

export function financeLabel({finance:f}) {
  if (f.kind !== 'daily') {
    const label={goal:'目标缺口',repay:'未还本金',collect:'待收本金'}[f.kind] || '预计'
    return f.amount ? '计划 · '+label+' '+money(f.amount) : '计划'
  }
  return '实际 · '+f.count+' 笔'+(f.income ? ' · 收 '+money(f.income)+' / 支 '+money(f.expense) : '')
}

export function financeDetail(dialog,item) {
  const daily=item.finance.kind==='daily'
  dialog.open('账本 · '+item.title,`<div class="ct-plan">
      <b>${esc(item.startDate)}</b><span>${esc(financeLabel(item))}</span>
      <small>${daily?'按账本业务日统计，退款抵扣支出。':'此节点仅供计划参考，实际收支以账本交易为准。'}</small>
      ${item.finance.income || item.finance.amount ? '' : '<small>金额已隐藏，显示金额需本机开启并允许账本显示。</small>'}
    </div><div class="ct-actions"><a class="soft" href="#ledger/${target[item.finance.kind]}${daily?'/'+esc(item.startDate):''}">查看${daily?'账单':'计划来源'}</a><a class="line" href="#ledger">打开账本</a></div>`)
}

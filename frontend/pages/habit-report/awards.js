import { esc, icon } from '../../shared/ui.js'
import { symbol, shade, status } from '../tasks/habits-view.js'
import { habitCompanion } from '../tasks/habit-companion.js'

function medal(a) {
  const mark=a.habitId?symbol(a):icon('sun',22)
  return `<span class="hr-medal" style="--medal:${shade(a.color)}" aria-hidden="true">
    <svg viewBox="0 0 56 66"><path fill="currentColor" d="M15 41 9 64l11-5 6 6 4-22 4 22 6-6 9 5-7-25Z"/>
      <circle cx="28" cy="28" r="26"/><circle cx="28" cy="28" r="21"/></svg>${mark}</span>`
}

function earned(a) {
  const title=esc(a.habitName||'全部习惯')
  return `<article class="hr-panel hr-award" data-award="${a.id}">${medal(a)}
    <div><small>${a.habitId?`<a href="#habit/${a.habitId}">${title}</a>`:title}</small>
      <h2>${esc(a.name)}</h2><p>${esc(a.condition)}</p><time>${a.date} 获得</time></div></article>`
}

export function awards(data) {
  return `<section class="hr-panel hr-awards-top">
    ${habitCompanion({award:data.awards.length>0})}
    <h2>获得 <b>${data.awards.length}</b> 枚勋章</h2>
    <p>${data.awards.length?'每枚勋章都记下你最早达成目标的那一天。':'完成一次习惯目标，就能获得第一枚勋章。'}</p>
    <details class="hr-method"><summary>如何获得勋章</summary>
      <p>每项习惯可获得首次、连续和累计达标勋章。连续完成 2、3、7、14、30、100、365 个计划期，或累计完成 10、50、100 个计划期，即可获得相应勋章。</p>
      <p>日目标按天、周目标按周。全勤按日结算。补录和撤销会更新获得日期及有效状态，同一勋章只保留一枚。</p>
    </details></section>
    <div class="hr-collection">${data.awards.map(earned).join('')||'<a class="hr-open" href="#habit">去习惯页打卡 '+icon('arrow-right',16)+'</a>'}</div>`
}

function notice(a,award) {
  const action=award?'data-read-award="'+a.id+'"':'data-read-habit="'+a.habitId+'"'
  const href=award?'#awards':'#habit/'+a.habitId+'/'+a.date
  const text=award?(a.habitName||'全部习惯')+' · '+a.date:status(a)
  return `<div class="hr-notice" data-unread="${!a.read}">
    <a href="${href}">${award?medal(a):symbol(a)}
      <span class="hr-name"><strong>${esc(award?a.name:a.habitName)}</strong><small>${esc(text)}</small></span></a>
    ${a.read?'<small>已读</small>':`<button type="button" ${action}>标为已读</button>`}</div>`
}

export function notices(data,unreadOnly) {
  const list=(items,award)=>items.filter(a=>!unreadOnly||!a.read).map(a=>notice(a,award)).join('')||
    '<p class="hr-empty">'+(unreadOnly?'没有未读提醒':award?'还没有获得勋章':'今天没有待完成的习惯')+'</p>'
  return `<section class="hr-panel">
    <div class="hr-row"><h2>${data.unread?'未读 '+data.unread+' 条':'提醒已读完'}</h2>
      <button class="soft" data-hr="readAll" ${data.unread?'':'disabled'}>${icon('check-check',16)}全部已读</button></div>
    <div class="hr-row"><small>${data.today}</small>
      <label><input type="checkbox" data-hr-unread ${unreadOnly?'checked':''}>只看未读</label></div></section>
    <section class="hr-panel"><h2>今日待完成</h2>${list(data.pending,false)}</section>
    <section class="hr-panel"><h2>成就提醒</h2>${list(data.awards,true)}</section>`
}

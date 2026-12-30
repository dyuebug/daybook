import { esc, icon } from '../../shared/ui.js'
import { openRelated } from '../links/entries.js'
import { toast } from '../../app/dialog.js'
import { pendingRecords } from '../../shared/habit-db.js'
import { hasRecordSession, writeRecord } from '../../shared/habit-data.js'
import { quickBody } from '../../shared/habit-offline.js'
import { announceHealth } from '../../shared/health-sync.js'
import { requestId } from '../tasks/drafts.js'
import { refreshNotices } from '../tasks/notices.js'
import { healthRequest } from '../tasks/habit-measurements.js'
import { eventSummary, goalLabel, quickCheck, status } from '../tasks/habits-view.js'

function shortcut(item,id) {
  const {day,link,today}=item.habit
  if (!item.capabilities.checkIn || !day.planned || day.date!==today) return
  const {version}=item
  if (['limit','quit'].includes(day.goal.recordType)) {
    if (!day.recorded && !link) return {path:'tasks/habits',body:{action:'confirm',id,version,date:today}}
    return
  }
  return quickCheck({id,day,version},link,today)
}

function content(item,quick) {
  const {day:d,today,link}=item.habit
  const unit=d.goal.unit || '次'
  const future=d.date>today
  const summary=future?'未来计划，不能提前打卡':status({day:d})
  const label=quick?.body.action==='confirm'?'确认 0':quick?.binary?'打卡':
    (link?'记录健康数据 ':'打卡 ')+'+'+quick?.body.amount+' '+unit
  return `<div class="section-title"><h2 id="ch-heading">习惯详情</h2>
    <button type="button" class="plain" data-ch="close" aria-label="关闭习惯详情">${icon('x')}</button></div>
    <fieldset><h3>${esc(item.title)}</h3>
      <p>${esc(d.date)} · 个人时区 ${esc(item.timezone)}<br><small>个人今天 ${esc(today)}</small></p>
      <div class="ct-plan">
        <b>${esc(summary)}</b><span>${['limit','quit'].includes(d.goal.recordType)?'上限':'目标'} · ${esc(goalLabel(d.goal))}</span>
        ${d.recorded?'<span>当日合计 '+esc(d.daily+unit)+'</span>':''}
        ${link?'<small>进度来自健康记录</small>':''}
      </div>
      <p class="ch-pending" role="status" hidden></p>
      <div class="ct-actions">
        <button type="button" class="line" data-ch="detail">${future?'查看今天的习惯详情':'打开习惯详情'}</button>
        <button type="button" class="line" data-ch="links">目标与标签</button>
        ${quick?'<button type="button" class="primary" data-ch="check" disabled>'+esc(label)+'</button>':''}
      </div>
      ${future?'':'<h4>当日事件</h4><div class="ch-events" role="status">正在读取…</div>'}
    </fieldset><output role="alert"></output>`
}

export function habitDetail(root,{instance},{signal,valid,changed}) {
  const dialog=document.createElement('dialog')
  dialog.id='cw-habit'
  dialog.setAttribute('aria-labelledby','ch-heading')
  root.append(dialog)
  const find=q=>dialog.querySelector(q)
  let selected,sending=false,lastCheck
  const current=s=>s && selected===s && dialog.open && valid()
  function close() {
    selected?.controller.abort()
    selected=null
    dialog.close()
    dialog.replaceChildren()
  }
  function leave() {
    if (sending) return false
    close()
    return true
  }
  function stale(s,message) {
    if (!current(s)) return
    s.quick=null
    find('[data-ch=check]')?.remove()
    find('output').textContent=message
    changed() // 工作区在弹窗关闭后刷新
  }
  async function outbox(s) {
    if (!current(s)) return
    const rev=++s.rev
    const pending=find('.ch-pending')
    try {
      const rows=(await pendingRecords(instance)).filter(r=>r.key==='habit:'+s.id)
      if (!current(s) || rev!==s.rev) return
      if (!hasRecordSession(instance)) return stale(s,'同步已暂停，请重新连接原服务。')
      const blocked=rows.some(r=>r.state!=='pending')
      pending.hidden=!rows.length
      pending.textContent=!rows.length?'':blocked?'存在冲突或未接受的操作，请在习惯详情核对。':
        rows.length+' 笔待同步 · 进度以服务端确认为准'
      const button=find('[data-ch=check]')
      if (button) button.disabled=!s.ready || blocked ||
        rows.length>0 && (s.quick.binary || s.quick.body.action==='confirm')
    } catch {
      if (current(s) && rev===s.rev) stale(s,'无法核对本机待同步记录，请检查浏览器存储权限。')
    }
  }
  async function show(item,date) {
    if (!valid() || dialog.open || !item.habit || item.habit.day.date!==date) return
    const id=Number(item.sourceId)
    const s=selected={id,item,controller:new AbortController(),quick:shortcut(item,id),rev:0}
    dialog.innerHTML=content(item,s.quick)
    dialog.showModal()
    dialog.scrollTop=0
    const events=find('.ch-events')
    if (!events) return
    if (navigator.onLine) {
      try {
        const params=new URLSearchParams({view:'day',instance,id,date})
        const result=await healthRequest('tasks/habits?'+params,undefined,s.controller.signal)
        if (!current(s) || s.controller.signal.aborted) return
        const h=result.items[0]
        if (result.instance!==instance || result.date!==date || result.today!==item.habit.today ||
            result.timezone!==item.timezone || h?.id!==id || h.archived || h.version!==item.version) {
          events.textContent='记录已变化'
          return stale(s,'请关闭后重新核对。')
        }
        events.innerHTML=result.events.length?'<ul>'+result.events.map(e=>
          '<li>'+eventSummary(e,h.day.goal.unit)+'</li>').join('')+'</ul>':
          result.link?'来自健康记录，可在习惯详情中查看。':'当日暂无事件'
      } catch(e) {
        if (!current(s) || s.controller.signal.aborted) return
        if (navigator.onLine || e.status || e.message==='PAIR') {
          events.textContent='暂时无法读取'
          return stale(s,e.status===404?'习惯已移除。':'读取失败，请关闭后重试。')
        }
      }
    }
    if (!navigator.onLine) events.textContent='离线中，联网后可查看事件。'
    s.ready=true
    await outbox(s)
  }
  async function check(s) {
    if (!s.quick || !s.ready || find('[data-ch=check]').disabled) return
    if (lastCheck?.id===s.id && performance.now()-lastCheck.at<550) return
    lastCheck={id:s.id,at:performance.now()}
    const {title,habit}=s.item, {path}=s.quick
    if (Date.now()>=habit.dayEnd*1000) return stale(s,'个人日期已变化，请关闭后刷新。')
    const body=quickBody(s.quick,habit.dayEnd)
    if (!body) return stale(s,'请重新读取今天的计划。')
    const label=body.action==='confirm'?title+' · 确认零值':title+' +'+body.amount+' '+habit.day.goal.unit
    sending=find('fieldset').disabled=true
    find('output').textContent='正在保存…'
    try {
      const packet={...body,instance,requestId:requestId()}
      if (path==='tasks/habits') packet.detailId=0
      const result=await writeRecord(path,packet,label)
      if (!current(s)) return
      if (result.pendingSync) {
        find('output').textContent=result.needsPair?'已暂存，请重新配对后同步。':'已暂存在本机，等待同步。'
        await outbox(s)
        return
      }
      announceHealth(instance)
      refreshNotices()
      close()
      toast(path==='health'?'已保存健康记录':'已打卡')
      changed()
    } catch(e) {
      stale(s,[404,409].includes(e.status)?'记录已变化，请关闭后重新核对。':e.message)
    } finally {
      sending=false
      if (current(s)) find('fieldset').disabled=false
    }
  }
  dialog.addEventListener('click',e=>{
    e.stopPropagation()
    const s=selected
    if (!current(s) || sending) return
    const action=e.target.closest('button')?.dataset.ch
    if (action==='close') return close()
    if (action==='check') return check(s)
    if (action==='links') return openRelated(find('[data-ch=links]'),
      {kind:'habit',instance,id:String(s.id),version:s.item.version},()=>current(s))
    if (action==='detail') {
      const {day,today}=s.item.habit
      close()
      location.hash='habit/'+s.id+(day.date>today?'':'/'+day.date)
    }
  },{signal})
  dialog.addEventListener('cancel',e=>{e.preventDefault();leave()},{signal})
  window.addEventListener('daybook:outbox',e=>{
    if (e.detail.instance===instance) outbox(selected)
  },{signal})
  window.addEventListener('daybook:health-change',e=>{
    if (e.detail.instance===instance && !sending && current(selected)) {
      if (!selected.ready && find('.ch-events')) find('.ch-events').textContent='记录已更新'
      selected.controller.abort()
      stale(selected,'记录已更新，请关闭后重新核对。')
    }
  },{signal})
  signal.addEventListener('abort',()=>{close();dialog.remove()},{once:true})
  return {show,close,leave,busy:()=>dialog.open}
}

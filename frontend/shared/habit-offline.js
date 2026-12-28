import { esc } from './ui.js'
import { requestId } from '../pages/tasks/drafts.js'
import { readCards, saveCards, pendingRecords } from './habit-db.js'
import { writeRecord, syncRecords, reviewRecord, openOfflineRecords, hasRecordSession, canSyncRecords } from './habit-data.js'
import { openHabitSync } from './habit-sync-panel.js'
import { mountOfflineTools } from './habit-appearance.js'
import { prepareHabitShell } from './habit-shell.js'
import { bindTimer, timerTarget } from './habit-timer.js'
import { moodLabels, moodRecord, moodStrip } from './mood.js'

// 快捷模板会在本机留存，测量时刻必须在点击时固定。跨日补传不能依赖服务端补时。
export function quickBody({body},dayEnd) {
  if (body.action!=='create') return body
  const now=Math.floor(Date.now()/1000)
  if (dayEnd && now>=dayEnd) return null
  return {...body,measuredAt:new Date(now*1000).toISOString()}
}

// 仅保留今天快捷打卡所需的字段，不保存 API 响应、历史、备注或测量列表。
export function rememberHabits(data,quickCheck) {
  if (data.date!==data.today) return
  const cards=[]
  for (const h of data.items) {
    const link=data.home.cards[h.id]?.link
    if (!h.day.planned || h.archived || ['limit','quit'].includes(h.day.goal.recordType)) continue
    const quick=quickCheck(h,link,data.date)
    if (!quick || (quick.binary && h.day.recorded && h.day.amount>0)) continue
    cards.push({id:h.id,name:h.name,amount:h.day.amount,unit:h.day.goal.unit,timer:timerTarget(h,{link}),...quick})
  }
  const {hidden,moodMetric}=data.home.health
  return saveCards({instance:data.instance,date:data.date,dayEnd:data.home.dayEnd,cards,moodMetric:hidden?.includes(moodMetric)?null:moodMetric})
}

export function bindOutbox(root,instance,signal,onChange) {
  const panel=document.createElement('section')
  panel.className='hh-outbox'
  panel.hidden=true
  panel.setAttribute('aria-live','polite')
  root.prepend(panel)
  let revision=0, visible=[]
  async function render() {
    const id=++revision
    try {
      const rows=await pendingRecords(instance)
      if (signal.aborted || id!==revision) return
      if (!hasRecordSession(instance)) {
        onChange?.([])
        panel.hidden=false
        panel.textContent='同步已暂停，请重新连接原服务核对记录'
        return
      }
      const canSync=canSyncRecords(instance)
      onChange?.(rows)
      visible=rows.slice(0,2)
      panel.hidden=!rows.length
      panel.innerHTML=rows.length ? '<div class="hs-more"><strong>待同步 · '+rows.length+' 笔</strong>'+
        '<button type="button" data-review>'+(rows.some(r=>r.state!=='pending')?'核对差异':'查看全部')+'</button></div>'+
        visible.map(row=>{
          const reason={conflict:'版本冲突，请核对服务端记录',rejected:'服务端拒绝，请核对记录',
            blocked:'前一笔未成功，请核对后重新记录'}[row.state]
          return '<div>'+esc(row.body.date || '')+' '+esc(row.label)+(reason?' · '+reason:'')+
            (reason && canSync?' <button type="button" data-discard="'+row.seq+'">放弃本地操作</button>':'')+'</div>'
        }).join('')+(rows.some(row=>row.state==='pending') ? canSync?'<button type="button" data-sync>立即同步</button>':
          '<div>恢复连接后自动同步</div>':'') : ''
    } catch {
      panel.hidden=false
      panel.textContent='无法读取本机待同步记录，请检查浏览器存储权限'
    }
  }
  panel.addEventListener('click',async e=>{
    if (e.target.hasAttribute('data-review')) return openHabitSync()
    if (e.target.hasAttribute('data-sync')) return syncRecords()
    const row=visible.find(r=>r.seq===Number(e.target.dataset.discard))
    if (!row || !confirm('已核对服务端记录？仅放弃「'+row.label+'」这一笔本地操作，服务端记录不会被修改。')) return
    try { await reviewRecord(row) }
    catch { await render(); panel.append('无法处理这笔操作，请重新核对或检查浏览器存储权限') }
  },{signal})
  for (const name of ['daybook:outbox','online','offline','focus'])
    window.addEventListener(name,render,{signal})
  render()
  prepareHabitShell().then(ready=>{
    root.dataset.offlineShell=String(ready)
    if (!ready && !signal.aborted && !root.closest('.hh-offline')) {
      const hint=document.createElement('p')
      hint.className='hh-shell-warning'
      hint.textContent='当前无法离线刷新，断网时请保留本页。'
      panel.after(hint)
    }
  })
}

// 离线启动不伪造 session、任务列表或今日统计。恢复认证后再挂载完整页面。
export async function offlineHome(reconnect) {
  if (!/^#(habit|health|habit-stats|streak|awards|habit-notices)(\/|$)/.test(location.hash)) return false
  const instance=localStorage.getItem('habit.instance')
  if (!instance) return false
  const cache=await readCards(instance)
  if (localStorage.getItem('habit.instance')!==instance) return false
  openOfflineRecords(instance)
  const owner=new AbortController()
  const {signal}=owner
  const view=document.querySelector('#view')
  view.innerHTML='<section class="hh-offline"><h1>离线打卡</h1><p role="status">网络已断开，显示上次保存的计划</p>'+
    '<button type="button" data-connect>重新连接</button><div class="hh-pending"></div>'+
    '<div class="hh-timer-slot"></div>'+moodStrip(cache?.moodMetric,null,true)+
    (cache?.cards.length?'<h2>记入 '+esc(cache.date)+'</h2>'+cache.cards.map(c=>
      '<article data-th-id="'+esc(c.id)+'"><div><strong>'+esc(c.name)+'</strong><p>上次确认 '+esc(c.amount)+' '+esc(c.unit)+'</p></div>'+
      (c.timer?'<button type="button" data-th="timer">计时</button>':'')+
      '<button type="button" class="primary" data-th="check">'+(c.binary?'打卡':'+ '+esc(c.body.amount)+' '+esc(c.unit))+'</button></article>').join(''):'<p>没有可离线打卡的计划，联网后可查看完整记录。</p>')+'</section>'
  const root=view.firstElementChild
  mountOfflineTools(root,signal)
  bindOutbox(root.querySelector('.hh-pending'),instance,signal)
  const startTimer=bindTimer(root.querySelector('.hh-timer-slot'),instance,signal,()=>{
    root.querySelector('p').textContent='计时已保存在本机，等待同步'
  })
  let connecting=false, busy=false, timer, lastCheck
  async function resume() {
    if (connecting || signal.aborted) return
    connecting=true
    try {
      await reconnect()
      owner.abort()
      clearInterval(timer)
    } catch(e) {
      if (e.message==='PAIR') { owner.abort(); clearInterval(timer); location.reload(); return }
      root.querySelector('p').textContent='暂时无法连接，记录保留在本机'
    } finally { connecting=false }
  }
  window.addEventListener('online',resume,{signal})
  window.addEventListener('storage',()=>{
    if (!hasRecordSession(instance)) { owner.abort(); clearInterval(timer); location.reload() }
  },{signal})
  timer=setInterval(()=>{ if (navigator.onLine) resume() },15000)
  root.querySelector('[data-connect]').addEventListener('click',resume,{signal})
  root.addEventListener('click',async e=>{
    const button=e.target.closest('[data-th]')
    if (!button || busy || connecting) return
    const score=+button.dataset.score
    const card=!score && cache.cards.find(c=>c.id===Number(button.closest('article').dataset.thId))
    if (button.dataset.th==='timer') return startTimer(card.timer,cache.date,cache.dayEnd)
    const id=score?'mood':card.id
    if (lastCheck?.id===id && performance.now()-lastCheck.at<550) return
    lastCheck={id,at:performance.now()}
    busy=button.disabled=true
    try {
      if (score) await writeRecord('health',{...moodRecord(cache.moodMetric,score),instance,requestId:requestId()},'心情 · '+moodLabels[score-1])
      else {
        const body=quickBody(card,cache.dayEnd)
        if (!body) throw Error('已跨日，请联网读取今天的计划后再记录测量')
        await writeRecord(card.path,{...body,instance,requestId:requestId()},card.name+' +'+body.amount+' '+card.unit)
      }
    } catch (err) { root.querySelector('p').textContent=err.message }
    finally { busy=button.disabled=false }
  },{signal})
  return true
}

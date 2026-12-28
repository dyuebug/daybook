import { esc, icon } from './ui.js'
import { mobileLayer } from './habit-layers.js'
import { pendingRecords } from './habit-db.js'
import { recordInstance, canSyncRecords, syncingRecords, reviewRecord, syncRecords } from './habit-data.js'
import { healthRequest } from '../pages/tasks/habit-measurements.js'

const labels={pending:'待同步',conflict:'版本冲突',blocked:'前一笔未成功',rejected:'服务端未接受'}
const button=(key,text)=>'<button type="button" data-hs="'+key+'">'+text+'</button>'

function observe(callback,signal) {
  let revision=0, items=[], error=false, loaded
  function display() {
    const instance=recordInstance()
    const rows=instance && instance===loaded?items:[]
    const total=rows.length, issues=rows.filter(r=>r.state!=='pending').length
    const status=!instance?'paused':error?'error':!canSyncRecords(instance)?'offline':
      syncingRecords(instance)?'syncing':issues?'conflict':total?'pending':'synced'
    const label={
      paused:'同步暂停',error:'存储异常',offline:total?'离线 · '+total:'离线',
      syncing:'同步中',conflict:'待核对 '+issues,pending:'待同步 '+total,synced:'已同步',
    }[status]
    callback({status,label,total,issues},rows)
  }
  async function read() {
    const instance=recordInstance(), id=++revision
    try {
      const rows=instance?await pendingRecords(instance):[]
      if (signal.aborted || revision!==id || instance!==recordInstance()) return
      items=rows
      loaded=instance
      error=false
    } catch {
      if (signal.aborted || revision!==id) return
      items=[]
      error=true
    }
    display()
  }
  for (const name of ['daybook:outbox','online','offline','focus']) window.addEventListener(name,read,{signal})
  window.addEventListener('daybook:sync-progress',display,{signal})
  read()
  return read
}

export function watchHabitSync(callback,signal) {
  observe(state=>callback(state),signal)
}

function details(item) {
  return [item.date,item.time,item.endDate,item.endTime,item.measuredAt && !item.time && item.measuredAt,
    item.occurredAt,
    item.amount!=null && item.amount+(item.secondary==null?'':' / '+item.secondary)+' '+(item.unit||''),
    item.distance && item.distance+' km',item.kcal && item.kcal+' kcal',item.title,item.body,item.note]
    .filter(Boolean).join(' · ')
}

// 只读所选一笔的当日版本。编辑、删除、目标或来源变化均不提供直接覆盖操作。
async function compare({path,body:b,label,state},signal) {
  const {instance,date,action,amount}=b
  const habit=path==='health'?b.habitId:b.id
  let route
  if (habit && date) route='tasks/habits?'+new URLSearchParams({instance,view:'day',date,id:habit})
  else if (path==='health' && b.id) route='health?'+new URLSearchParams({instance,id:b.id})
  else return {text:'此操作没有可定位的原件，请到健康页核对当天记录。'}
  const data=await healthRequest(route,undefined,signal)
  if (data.instance!==instance) throw Error('服务已切换')
  const item=data.items.find(i=>i.id===(habit || b.id))
  if (!item) return {text:'原记录不存在或已删除'}
  if (!habit) return {text:details(item),version:item.version}
  const {day,version,name}=item, {unit,recordType}=day.goal
  const event=b.eventId && data.events.find(e=>e.id===b.eventId)
  const text=[name,day.recorded?'当日 '+day.amount+' '+unit:'当天未记录',
    b.eventId && (event?'对应记录 '+details(event):'原记录已撤销')].filter(Boolean).join(' · ')
  // 无独立单位字段的旧离线包，须与原快捷打卡的名称、增量及单位完整匹配。
  const sameSource=path==='health'
    ? data.link?.mode==='sum' && data.link.metric===(action==='drink'?'water':b.metric) && ['drink','create'].includes(action)
    : !data.link && action==='check'
  const additive=state!=='rejected' && sameSource && !item.archived && day.planned &&
    ['quantity','duration'].includes(recordType) && amount>0 &&
    label===name+' +'+amount+' '+unit && !b.note && !b.body && !b.secondary && !b.distance && !b.kcal
  return {text,version,add:additive?amount+' '+unit:''}
}

const hints={
  paused:'请重新连接原服务，本机未同步的记录会保留。',error:'无法读取本机记录，请检查浏览器存储权限。',
  offline:'离线操作保存在这台设备。连接原服务后将自动同步。',syncing:'正在等待个人服务确认。',
  pending:'记录保存在这台设备，稍后自动重试。',synced:'本机没有待同步的操作。',
  conflict:'请逐笔核对。未确认前不会覆盖服务端记录。',
}

export function openHabitSync() {
  if (document.querySelector('#habit-sync-panel')) return
  const dialog=document.createElement('dialog')
  dialog.id='habit-sync-panel'
  dialog.setAttribute('aria-labelledby','hs-title')
  dialog.innerHTML='<div class="hs-top"><h2 id="hs-title">同步与冲突</h2>'+
    '<button type="button" data-hs="close" aria-label="关闭">'+icon('x')+'</button></div>'+
    '<div class="hs-status" role="status"></div><div class="hs-list"></div><output role="alert"></output>'
  document.body.append(dialog)
  const owner=new AbortController(), {signal}=owner, instance=recordInstance()
  const layer=mobileLayer('habitSync',close,signal)
  const list=dialog.querySelector('.hs-list'), message=dialog.querySelector('output')
  let rows=[], snapshot, selected, loading, busy=false
  function close() {
    if (signal.aborted) return
    if (history.state?.habitSync) layer(false)
    owner.abort()
    loading?.abort()
    dialog.close()
    dialog.remove()
  }
  function render({status,label},items) {
    if (instance!==recordInstance()) return close()
    const sync=canSyncRecords(instance) && items.some(r=>r.state==='pending') && status!=='syncing'
    dialog.querySelector('.hs-status').innerHTML='<strong>'+label+'</strong>'+
      (sync?button('sync','立即同步'):status==='error'?button('read','重新读取'):'')+'<p>'+hints[status]+'</p>'
    const online=canSyncRecords(instance)
    const key=JSON.stringify([online,items.map(r=>[r.seq,r.state,r.body.requestId])])
    if (key===snapshot) return
    snapshot=key
    rows=items
    loading?.abort()
    selected=null
    list.innerHTML=rows.map(row=>{
      const {body,state}=row
      const local=details(body)
      return '<article data-row="'+row.seq+'"><strong>'+esc(row.label)+'</strong><small>'+esc(labels[state]||'待核对')+
        ' · '+esc(new Date(row.created).toLocaleString('zh-CN',{hour12:false}))+'</small>'+
        (local?'<p>本机 · '+esc(local)+'</p>':'')+
        (state!=='pending' && online?button('compare','核对差异'):'')+'</article>'
    }).join('')
  }
  async function inspect(row,article) {
    loading?.abort()
    const ctl=loading=new AbortController()
    selected=null
    list.querySelector('.hs-result')?.remove()
    const previous=list.querySelector('[aria-expanded=true]')
    if (previous) {
      previous.removeAttribute('aria-expanded')
      previous.textContent='核对差异'
    }
    const check=article.querySelector('[data-hs=compare]')
    check.setAttribute('aria-expanded','true')
    check.textContent='重新读取'
    const view=document.createElement('div')
    view.className='hs-result'
    view.setAttribute('role','status')
    view.textContent='正在读取最新记录…'
    article.append(view)
    try {
      const result=await compare(row,ctl.signal)
      if (ctl.signal.aborted || !canSyncRecords(instance)) return
      const earlier=rows.some(r=>r.key===row.key && r.seq<row.seq)
      const add=!earlier && result.add
      selected={row,add,version:result.version}
      const local=row.body.habitVersion ?? row.body.version
      view.innerHTML='<strong>服务端</strong><p>'+esc(result.text)+'</p>'+
        (result.version?'<small>本机基于版本 '+esc(local)+' · 最新版本 '+esc(result.version)+'</small>':'')+
        '<p>'+(earlier?'请先核对同一习惯的前一笔。':add?'请确认服务端尚未记入本次增量。':
          '如需修改，请先核对并保留服务端记录，再从原页面重新录入。')+'</p>'+
        '<div class="hs-choices">'+button('keep','保留服务端')+(add?button('add','另记 +'+esc(add)):'')+'</div>'
      view.scrollIntoView({block:'nearest'})
    } catch(e) {
      if (ctl.signal.aborted) return
      if (e.status===404) {
        selected={row}
        view.innerHTML='<p>服务端已找不到原记录。</p>'+button('keep','放弃本地操作')
      } else view.textContent='暂时无法读取原记录，请确认已连接原服务后重试。'
    }
  }
  async function act(e) {
    const target=e.target.closest('[data-hs]'), key=target?.dataset.hs
    if (key==='close') return close()
    if (!key) {
      if (e.target===dialog) {
        const r=dialog.getBoundingClientRect()
        if (e.clientX<r.left || e.clientX>r.right || e.clientY<r.top || e.clientY>r.bottom) close()
      }
      return
    }
    if (busy) return
    message.textContent=''
    if (key==='read') return read()
    if (key==='sync') return syncRecords()
    const article=target.closest('article')
    const row=rows.find(r=>r.seq===Number(article?.dataset.row))
    if (!row) return
    if (key==='compare') return inspect(row,article)
    if (selected?.row!==row || !canSyncRecords(instance)) return
    const add=key==='add' && selected.add
    const prompt=add?'确认向 '+row.body.date+' 另记 '+add+'？将使用新的请求号，仅追加这一笔。':
      '确认仅放弃本机的「'+row.label+'」？服务端不会被修改，其他待核对记录会保留。'
    if (!confirm(prompt)) return
    busy=true
    try {
      await reviewRecord(row,add?selected.version:null)
    } catch(e) {
      if (signal.aborted) return
      await read()
      message.textContent=e instanceof DOMException?'无法更新本机记录，请检查存储权限。':e.message
    } finally { busy=false }
  }
  dialog.addEventListener('click',act,{signal})
  dialog.addEventListener('cancel',e=>{ e.preventDefault(); close() },{signal})
  window.addEventListener('hashchange',close,{signal})
  window.addEventListener('daybook:unpair',close,{signal})
  dialog.showModal()
  layer(true)
  const read=observe(render,signal)
}

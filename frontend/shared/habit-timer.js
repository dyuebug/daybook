import { esc, icon } from './ui.js'
import { hasRecordSession, writeRecord } from './habit-data.js'
import { pendingRecords } from './habit-db.js'
import { requestId } from '../pages/tasks/drafts.js'
import { timerText } from '../pages/tasks/focus-time.js'

const seconds = new Map([
  ['秒',1],['秒钟',1],['s',1],['sec',1],
  ['分',60],['分钟',60],['min',60],
  ['时',3600],['小时',3600],['h',3600],['hr',3600],
])

export function timerTarget(h,info) {
  const { id, name, version, day } = h
  if (h.archived || !day.planned) return null
  const { unit, recordType, kind } = day.goal
  const link = info?.link
  if (link ? link.metric!=='sport' || link.mode!=='sum' : recordType!=='duration') return null
  if (!unit || !seconds.has(unit.toLowerCase())) return null
  return {id,name,version,unit,metric:link?.metric || '',weekly:kind==='weekly'}
}

function elapsed(t,now) {
  return t.elapsed + (t.mode==='running' ? Math.max(0,now-t.resumedAt) : 0)
}

// 以完整秒为基础换算。周目标只接受整数，其余沿用服务端千分位精度。
export function timerRecord(t,instance) {
  const { id, version, metric, unit, weekly, name } = t.target
  const value = Math.floor(t.elapsed/1000)/seconds.get(unit.toLowerCase())
  const amount = weekly ? Math.floor(value) : Math.round(value*1000)/1000
  const at = new Date(Math.floor(t.startedAt/1000)*1000).toISOString()
  const common = { instance, requestId:t.requestId, date:t.date, amount }
  const body = metric
    ? {...common,action:'create',metric,habitId:id,habitVersion:version,measuredAt:at,title:name}
    : {...common,action:'check',id,version,occurredAt:at}
  return {path:metric?'health':'tasks/habits',body,label:name+' +'+amount+' '+unit}
}

const button = (action,text,primary=false)=>
  '<button type="button" data-timer="'+action+'"'+(primary?' class="primary"':'')+'>'+text+'</button>'

function controls(t,instance) {
  const resume = button('resume','继续')
  if (t.discard) return button('back','返回') + button('discard','确认放弃')
  if (t.mode==='running' || t.mode==='paused')
    return (t.mode==='running'?button('pause','暂停'):resume)+button('stop','结束',true)
  const { body:{amount} } = timerRecord(t,instance)
  const valid = amount>0 && amount<=999999
  const hint = amount>999999?'超过单笔上限':t.target.weekly?'不足 1 '+t.target.unit:'用时太短'
  const save = valid ? button('save','保存 '+amount+' '+esc(t.target.unit),true) : '<span>'+esc(hint)+'</span>'
  return button('cancel','放弃')+(t.mode==='saving'?'':resume)+save
}

const labels = {running:'计时中',paused:'已暂停',confirm:'确认记录',saving:'请核对保存结果'}

export function timerTransition(t,action,now) {
  if (action==='discard') return null
  if (action==='cancel' || action==='back') return {...t,discard:action==='cancel'}
  const mode = {pause:'paused',resume:'running',stop:'confirm'}[action]
  return {...t,mode,elapsed:elapsed(t,now),resumedAt:now}
}

// 一台设备上的同一实例只保留一份活动草稿。切页、刷新和熄屏不依赖定时器持续运行。
export function bindTimer(container,instance,signal,onSaved) {
  const key = 'daybook.habit.timer.'+instance
  let state, tick, busy=false
  const read = ()=>hasRecordSession(instance) ? JSON.parse(localStorage.getItem(key)) : null
  function updateTime() {
    const time = container.querySelector('time')
    if (!time || !state) return
    const ms = elapsed(state,Date.now())
    time.textContent=timerText(Math.floor(ms/1000))
    if (state.mode==='running' && !document.hidden) tick=setTimeout(updateTime,1000-ms%1000)
  }
  function render(t,error='') {
    clearTimeout(tick)
    state=t
    container.hidden=!t && !error
    container.innerHTML=(t ? `<section class="hh-timer" aria-label="习惯计时器">
      <div class="hh-timer-title">${icon('timer',20)}<strong>${esc(t.target.name)}</strong><time role="timer"></time></div>
      <div class="hh-timer-meta">${t.discard?'放弃计时？':labels[t.mode]} · 记入 ${esc(t.date)}${t.target.metric?' · 运动':''}</div>
      <div class="hh-timer-actions">${controls(t,instance)}</div>
    </section>` : '')+(error?'<div role="alert" class="hh-timer-error">'+esc(error)+'</div>':'')
    updateTime()
  }
  function reload(error='') {
    if (signal.aborted) return
    try { render(read(),error) }
    catch { render(null,'无法读取本机计时，请检查浏览器存储权限') }
  }
  function store(t) {
    if (t) localStorage.setItem(key,JSON.stringify(t))
    else localStorage.removeItem(key)
  }
  function release(t) {
    if (JSON.parse(localStorage.getItem(key))?.requestId===t.requestId) store(null)
  }
  async function save(t) {
    const {path,body,label} = timerRecord(t,instance)
    // 页面可能在入队与收到回执之间关闭，保留原请求号、日期、版本和固定时长。
    if (t.mode==='saving' && (await pendingRecords(instance)).some(row=>row.body.requestId===t.requestId)) {
      release(t)
      return {pendingSync:true}
    }
    store({...t,mode:'saving'})
    container.querySelector('.hh-timer-meta').textContent='正在保存…'
    return writeRecord(path,body,label,()=>release(t))
  }

  async function act(action,target,date,dayEnd) {
    if (busy || signal.aborted) return
    const before = state
    busy=container.inert=true
    let result, message=''
    async function change() {
      if (signal.aborted || !hasRecordSession(instance)) return
      const t = read(), now = Date.now()
      if (action==='start') {
        if (t) {
          if (t.target.id!==target.id) message='请先结束当前计时'
          return
        }
        if (dayEnd && now>=dayEnd*1000) {
          message='已跨日，请联网读取今天的计划后再开始计时'
          return
        }
        store({target,date,requestId:requestId(),mode:'running',startedAt:now,resumedAt:now,elapsed:0})
        return
      }
      // 另一标签已操作时只刷新，不拿旧快照覆盖新的计时。
      if (!t || JSON.stringify(t)!==JSON.stringify(before)) return
      if (action!=='save') return store(timerTransition(t,action,now))
      result=await save(t)
    }
    try {
      if (navigator.locks) await navigator.locks.request(key,change)
      else await change()
    } catch (e) {
      message=e.message==='PAIR'?'请重新连接原服务后再保存':e.status?e.message:'无法保存计时，请检查浏览器存储权限'
    } finally {
      busy=container.inert=false
      reload(message)
    }
    if (result) return onSaved(result)
    if (!signal.aborted && !container.hidden) {
      container.scrollIntoView({block:'nearest'})
      container.querySelector('[data-timer=resume],[data-timer=pause],[data-timer=back],[data-timer=save]')?.focus({preventScroll:true})
    }
  }
  container.addEventListener('click',e=>{
    const action=e.target.closest('[data-timer]')?.dataset.timer
    if (action) act(action)
  },{signal})
  window.addEventListener('storage',e=>{
    if (!busy && (e.key===key || e.key==='habit.instance' || e.key===null)) reload()
  },{signal})
  window.addEventListener('daybook:unpair',()=>render(null),{signal})
  document.addEventListener('visibilitychange',()=>{ if (!busy) reload() },{signal})
  signal.addEventListener('abort',()=>clearTimeout(tick),{once:true})
  reload()
  return (target,date,dayEnd)=>act('start',target,date,dayEnd)
}

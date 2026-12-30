import { api } from '../../shared/api.js'
import { mountLinkFeed } from '../links/entries.js'
import { add, monthStart } from '../../shared/dates.js'
import { s, selectDay } from '../../shared/state.js'
import { esc, icon } from '../../shared/ui.js'
import { error, modal, toast } from '../../app/dialog.js'
import { row } from '../../shared/record-row.js'
import { taskPanel } from './task-panel.js'
import { ensureScope, openDocument } from './knowledge.js'
import { calendarContent } from './content.js'
import { sourceDialog } from './source-dialog.js'
import { financeDetail } from './finance.js'
import { focusDetail, startFocus } from './focus.js'
import { habitDetail } from './habit-detail.js'
import { taskBatch, taskDetail } from './task-detail.js'
import { createTimeBlock, blockFromWall, blockDay } from '../tasks/time-block.js'
import { exchange } from './exchange.js'
import { calendarAssistant } from './assistant.js'
import { reminders } from './reminders.js'
import { searchCalendar, analyzeCalendar } from './planning.js'
import { calendarEditor } from './editor.js'
import { calendarGestures } from './gestures.js'
import { renderView } from './views.js'
import { labels, toolbar, layers, detail } from './panels.js'
import { indexItems, locateTaskBlock, routeFor, step, validDay, viewDays, visibleEvent, windowFor } from './range.js'

const defaults = ['task','habit','count','note']
function restore(key) {
  try { return JSON.parse(localStorage.getItem(key)) || {} } catch { return {} }
}

export function mountCalendar(view, path) {
  const instance = s.instance
  const key = 'daybook.calendar.v2.' + instance
  const saved = restore(key)
  const options = {left:saved.left !== false,right:saved.right !== false}
  const m = { ...routeFor(path,saved,s.today),instance,labels,today:s.today,zone:'Local',
    queueItems:new Map(),calendars:[],prefs:{},hidden:Array.isArray(saved.hidden)?saved.hidden.filter(x=>typeof x==='string'):[],
    layers:['event',...Object.keys(labels).filter(k=>k!=='event' && (Array.isArray(saved.layers)?saved.layers:defaults).includes(k))] }
  const life = new AbortController(), {signal} = life
  const narrow = matchMedia('(max-width: 1150px)'), compact = matchMedia('(max-width: 1399px)')
  const floating = side => side === 'left' ? narrow.matches : compact.matches
  let overlay, request, record, expired = false, pending = false
  let desired = +m.day.slice(8), follow = path === 'calendar' && (!validDay(saved.day) || saved.follow === true)
  let manageOnLoad = path === 'calendar/settings'
  let rendered, deferred = false
  const hash = () => '#calendar/'+m.mode+'/'+m.day
  const valid = () => !signal.aborted && !expired && instance === s.instance && view.contains(root)
  function persist() {
    const {mode,day,hidden,layers} = m
    try { localStorage.setItem(key,JSON.stringify({mode,day,hidden,layers,follow,...options})) } catch {}
  }

  document.body.classList.add('cw-page')
  view.innerHTML = `<div id="cw">
    <div class="cw-bar" role="toolbar" aria-label="日历工具栏"></div>
    <div class="cw-banner" role="status" hidden></div>
    <div class="cw-body">
      <div id="cw-layers" class="cw-left" aria-label="日历与图层"><div class="cw-filters"></div><div class="cw-queue" hidden></div></div>
      <div class="cw-stage" aria-label="日历"></div>
      <div id="cw-details" class="cw-detail" aria-label="当日详情"></div>
    </div><button type="button" class="cw-mask" aria-label="关闭面板" data-cw="dismiss" hidden></button>
  </div>`
  const root = view.firstElementChild, find = sel => root.querySelector(sel)
  const left = find('.cw-left'), right = find('.cw-detail'), stage = find('.cw-stage')
  const filters=find('.cw-filters')
  let locate=m.taskId, locateBlock=m.blockId
  if (locate && !m.layers.includes('task')) m.layers.push('task')
  const bar = find('.cw-bar'), banner = find('.cw-banner')
  const create = document.querySelector('#top [data-act="new:choose"]')
  create.removeAttribute('data-act')
  create.innerHTML = icon('plus',18)+'新建日程'
  create.disabled = true
  create.addEventListener('click',()=>{ if (!busy() && !pending) editor.open(m) },{signal})
  const sources=sourceDialog(root,{signal,valid})
  const focus=event=>startFocus(sources,m,event)
  const content=calendarContent(sources,m,{valid,refresh,get})
  const editor = calendarEditor(root,{focus,reminders:event=>reminders(sources,m,event,refresh),relations:content.relations,saved:({day,calendarId})=>{
    if (!valid()) return
    if (calendarId) m.hidden = m.hidden.filter(id=>id !== calendarId)
    return move(m.mode,day,{metadata:true})
  }})
  function plan(task,options={}) {
    if (!valid() || pending || gestures.busy()) return
    try {
      blocks.open(task,{instance,day:m.day,zone:m.zone,...options})
    } catch (e) { toast(e.message) }
  }
  function changed(t,block) {
    if (!valid()) return
    queue.refresh()
    if (!t) return refresh()
    toast(block?'已安排执行时间':'已取消本段执行安排，任务已保留')
    if (!m.layers.includes('task')) m.layers.push('task')
    const day=block ? blockDay(block,m.zone) : m.day
    const mode=block && ['year','month','agenda'].includes(m.mode)?'day':m.mode
    return move(mode,validDay(day)?day:m.day,{target:block ? t.id : null,blockId:block?.blockId})
  }
  const blocks=createTimeBlock(root,{signal,saved:changed})
  const queue=taskPanel(root,m,{signal,valid,plan,show:id=>tasks.show(id),timeline:()=>move('day',m.day)})
  const tasks=taskDetail(root,m,{signal,valid,plan,changed})
  const habits=habitDetail(root,m,{signal,valid,changed:refresh})
  const editing=()=>sources.busy() || habits.busy() || editor.busy() || blocks.busy() || tasks.busy()
  for (const dialog of root.querySelectorAll('dialog')) dialog.addEventListener('close',()=>{
    if (deferred && valid() && !editing()) refresh()
  },{signal})
  const blocked = () => editing() || !!record || !valid() || modal.open
  function dropped(options) {
    if (blocked() || pending) return
    const {item,task,day,time,timeBlock,change}=options
    if (task) return plan(task,{day,time,timeBlock,auto:!!timeBlock})
    if (item?.source!=='task') return editor.open(m,options)
    try {
      const original={startAt:Date.parse(item.start)/1000,endAt:Date.parse(item.end)/1000,timezone:item.timezone}
      plan({id:+item.sourceId,title:item.title,version:item.version,blockId:item.blockId,timeBlock:original},
        {timeBlock:blockFromWall(change),auto:true})
    } catch (e) { toast(e.message) }
  }
  const gestures = calendarGestures(root,m,{
    signal, blocked:()=>blocked() || pending || !!overlay,
    open:dropped,
  })
  const busy = () => blocked() || gestures.busy()

  function panels() {
    for (const [side,el] of [['left',left],['right',right]]) {
      el.hidden = floating(side) ? overlay !== side : !options[side]
      el.classList.toggle('cw-float',overlay === side)
      el.setAttribute('role',overlay === side?'dialog':'region')
      if (overlay === side) el.setAttribute('aria-modal','true')
      else el.removeAttribute('aria-modal')
      find('[data-cw="'+side+'"]')?.setAttribute('aria-expanded',String(!el.hidden))
    }
    find('.cw-mask').hidden = !overlay
  }
  function toggle(side) {
    if (!floating(side)) options[side] = !options[side]
    else overlay = overlay === side ? null : side
    panels()
    persist()
    if (overlay) find('.cw-float > :not([hidden]) button, .cw-float > button')?.focus()
    else find('[data-cw="'+side+'"]')?.focus()
  }
  function dismiss() {
    const side = overlay
    overlay = null
    panels()
    if (side) find('[data-cw="'+side+'"]')?.focus()
  }
  for (const query of [narrow,compact]) query.addEventListener('change',dismiss,{signal})

  function setRoute(mode,day,replace) {
    m.day = day
    m.mode = mode
    m.mini = monthStart(day)
    m.days = viewDays(mode,day)
    selectDay(day)
    if (location.hash !== hash()) history[replace?'replaceState':'pushState'](null,'',hash())
    const focused = bar.contains(document.activeElement) ? document.activeElement.dataset : null
    bar.innerHTML = toolbar(m)
    queue.hint()
    if (focused?.cw) bar.querySelector('[data-cw="'+focused.cw+'"]')?.focus({preventScroll:true})
    if (focused?.cwView !== undefined) bar.querySelector('select').focus({preventScroll:true})
    panels()
    persist()
  }
  setRoute(m.mode,m.day,true)

  function clear() {
    s.rows = []
    m.itemsByKey = m.byDay = new Map()
    m.density = {}
    stage.replaceChildren()
    right.replaceChildren()
  }
  function lock() {
    gestures.cancel()
    expired = true
    request?.abort()
    record?.abort()
    clear()
    dismiss()
    sources.close()
    habits.close()
    tasks.close()
    queue.reset()
    left.replaceChildren()
    bar.replaceChildren()
    create.disabled = true
    stage.innerHTML = '<div class="cw-quiet">会话已变化，请重新加载页面。</div>'
  }
  window.addEventListener('daybook:unpair',lock,{signal})
  async function get(endpoint, params, abort) {
    const query = new URLSearchParams({...params,instance})
    const data = await api('calendar/'+endpoint+'?'+query,undefined,undefined,abort)
    if (data.instance !== instance) throw new Error('日历实例已改变，请重新加载')
    return data
  }
  function draw() {
    const scroll = find('[data-cw-scroll]')
    const position = scroll && [scroll.scrollLeft,scroll.scrollTop]
    const focus = document.activeElement
    const active = focus?.closest('#cw') && ['cwCalendar','cwLayer','cwDay','cwPick'].find(k=>focus.dataset[k])
    const sameDay = rendered === hash()
    filters.innerHTML = layers(m)
    right.innerHTML = detail(m)
    stage.innerHTML = renderView(m)
    if (!sameDay) right.scrollTop = 0
    const next = find('[data-cw-scroll]')
    if (position && sameDay) next.scrollTo(...position)
    else if (next.hasAttribute('data-cw-clock')) {
      const hour = m.days.includes(m.today) ? Math.max(0,+m.now.slice(11,13)-1) : +m.prefs.workStart.slice(0,2)
      next.scrollTop = hour*64
      const selected = next.querySelector('[data-cw-day="'+m.day+'"]')
      if (selected) next.scrollLeft = selected.offsetLeft - (next.clientWidth-selected.offsetWidth)/2
    }
    if (locate) {
      const id=locate, blockId=locateBlock
      locate=locateBlock=null
      const block=locateTaskBlock(m.itemsByKey.values(),id,blockId)
      const target=block ? next.querySelector('[data-cw-open="'+CSS.escape(block.key)+'"]') :
        !blockId && next.querySelector('[data-cw-open^="task:'+id+':"]')
      if (target) {
        target.scrollIntoView({block:'center',inline:'nearest'})
        target.focus({preventScroll:true})
      }
      // 同日条目过密时可能被收纳。任务页跳入仍要能打开详情。
      if (m.taskId===id) {
        m.taskId=null
        tasks.show(id,null,blockId)
      }
    }
    if (active) [...root.querySelectorAll('button,input')].find(el=>el.dataset[active]===focus.dataset[active])?.focus({preventScroll:true})
    rendered = hash()
    panels()
    if (overlay && !modal.open && !find('.cw-float').contains(document.activeElement)) {
      find('.cw-float > :not([hidden]) button, .cw-float > button')?.focus({preventScroll:true})
    }
  }
  function revealEvent(item) {
    const clock = find('[data-cw-clock]')
    const target = clock?.querySelector('[data-cw-open="' + CSS.escape(item.key) + '"]')
    // 密集日程可能折叠为集合，仍允许打开已校验过的原件。
    if (!target) return
    if (!item.allDay) {
      const top = clock.querySelector('.cv-head').getBoundingClientRect().bottom
      const room = clock.getBoundingClientRect().bottom - top
      const rect = target.getBoundingClientRect()
      // 以固定表头下方的可用区域为准，超长日程优先显示起点。
      clock.scrollTop += rect.top - top - Math.max(0, (room - rect.height) / 2)
    }
    target.focus({preventScroll:true})
  }
  async function load(metadata,reset) {
    if (!valid()) return
    if (editing()) { deferred = true; return }
    gestures.cancel()
    deferred = false
    request?.abort()
    record?.abort()
    record = null
    request = new AbortController()
    const abort = request.signal
    const current = () => !abort.aborted && valid()
    if (reset) {
      clear()
      stage.innerHTML = '<div class="cw-quiet" role="status">正在读取日历…</div>'
    }
    banner.hidden = true
    pending = true
    create.disabled = true
    stage.setAttribute('aria-busy','true')
    try {
      if (metadata || !m.prefs.defaultCalendarId) {
        const [prefs,list] = await Promise.all([get('preferences',{},abort),get('calendars',{},abort)])
        if (!current()) return
        m.prefs = prefs
        m.calendars = list.calendars
        m.canCreate = m.calendars.some(c=>c.id===prefs.defaultCalendarId)
        m.zone = prefs.timezone
      }
      // Local 没有可供浏览器换算的固定偏移。仅在定位执行块时用服务端的显示日校准。
      if (locate && m.prefs.timezone==='Local') {
        const nearby=[-2,-1,0,1,2].map(n=>add(m.day,n)).filter(validDay)
        const result=await get('range',{zone:'Local',sources:'task',...windowFor(nearby)},abort)
        if (!current()) return
        const day=locateTaskBlock(result.items,locate,locateBlock)?.start.slice(0,10)
        if (validDay(day) && day!==m.day) {
          desired=+day.slice(8)
          setRoute(m.mode,day,true)
        }
      }
      const annual = m.mode === 'year'
      const filter = {zone:m.prefs.timezone,sources:m.layers.map(k=>k==='finance'?'financeSummary':k).join(','),
        ...(!annual && m.showAmounts && m.layers.includes('finance') ? {showAmounts:1} : {}),
        calendarIds:m.calendars.filter(c=>!m.hidden.includes(c.id)).map(c=>c.id).join(',')}
      const read=()=>get(annual?'density':'range',
        {...filter,...(annual?{year:m.day.slice(0,4)}:windowFor(m.days))},abort)
      let page
      try {
        if (m.layers.includes('knowledge')) await ensureScope(abort)
        if (!current()) return
        page=await read()
      } catch (e) {
        if (!current() || !m.layers.includes('knowledge') || e.message==='PAIR') throw e
        filter.sources=filter.sources.split(',').filter(k=>k!=='knowledge').join(',')
        page=await read()
        page.complete=false
        page.layers.knowledge='unavailable'
      }
      if (!current()) return
      if (editing()) { deferred = true; return }
      m.now = page.now
      m.today = page.now.slice(0,10)
      m.zone = page.zoneName || page.zone
      if (follow && m.today !== m.day && validDay(m.today)) return move(m.mode,m.today,{today:true,replace:true})
      Object.assign(m,indexItems(m.days,page.items || []))
      m.density = page.days || {}
      create.disabled = !m.canCreate
      find('.cw-zone').textContent = m.zone === 'Local' ? '服务器本地时间' : m.zone
      if (!page.complete) {
        const unavailable = Object.keys(page.layers).filter(k=>page.layers[k]==='unavailable').map(k=>labels[k==='financeSummary'?'finance':k])
        banner.innerHTML = esc(unavailable.join('、') || '部分图层')+'暂不可用 <button data-cw="retry">重试</button>'
        banner.hidden = false
      }
      s.rows = []
      draw()
      if (m.eventRef) {
        const item = visibleEvent(m, m.eventRef)
        m.eventRef = null
        if (item) {
          revealEvent(item)
          editor.open(m,{item,day:m.day})
        } else toast('日程已变化、不可见或不属于当前实例')
      }
      if (manageOnLoad) {
        manageOnLoad = false
        if (m.prefs.canManage) editor.open(m,{manage:true})
      }
    } catch (e) {
      if (e.message === 'PAIR' && !signal.aborted && !editor.busy()) return error(e)
      if (!current()) return
      clear()
      filters.innerHTML = layers(m)
      stage.innerHTML = `<div class="cw-quiet" role="alert">${esc(e.message)}<button class="line" data-cw="retry">重新读取</button></div>`
    } finally {
      if (current()) {
        stage.setAttribute('aria-busy','false')
        pending = false
      }
    }
  }
  function move(mode,day,{today=false,stepping=false,replace=false,metadata=false,show=false,target=null,blockId=null,detailId=null,eventRef=null}={}) {
    if (!valid() || !validDay(day)) return
    locate=target
    locateBlock=blockId
    m.taskId=detailId
    m.eventRef=eventRef
    if (!stepping) desired = +day.slice(8)
    follow = today
    overlay = null
    if (show) {
      if (floating('right')) overlay = 'right'
      else options.right = true
    }
    const reset = mode !== m.mode || day !== m.day
    setRoute(mode,day,replace)
    return load(metadata,reset)
  }
  function refresh() {
    if (s.day !== m.day && validDay(s.day)) return move(m.mode,s.day)
    return load(true,!rendered)
  }

  async function openItem(item,day) {
    if (!item || !valid()) return
    if (item.knowledge) return openDocument(item.knowledge,item.sourceId)
    if (item.source === 'note') return content.note(item.sourceId)
    if (item.source === 'health') {
      location.hash='health/'+encodeURIComponent(item.health.metric)+'/'+day
      return
    }
    if (item.source === 'focus') return focusDetail(sources,item,tasks)
    if (item.source === 'habit') return habits.show(item,day)
    if (item.source === 'task') return tasks.show(+item.sourceId,item.timeKind==='preview'?item:null,item.blockId)
    if (item.source === 'event') return editor.open(m,{item,day})
    if (item.finance) return financeDetail(sources,item)
    if (day !== m.day) await move(m.mode,day,{show:true})
    if (!valid() || day !== m.day || !m.itemsByKey.has(item.key)) return
    if (right.hidden) toggle('right')
    record?.abort()
    const owner = record = new AbortController()
    try {
      const id = Number(item.sourceId)
      if (item.source === 'count') {
        const {editCount} = await import('../countdown/page.js')
        if (!owner.signal.aborted && valid() && !modal.open) await editCount(id,refresh,()=>!owner.signal.aborted && valid() && m.day===day)
        return
      }
      const {rows} = await get('day',{date:day,sources:item.source},owner.signal)
      const r = rows.find(r=>r.id===id && r.kind===item.navigation.kind)
      if (owner.signal.aborted || !valid() || modal.open || editor.busy()) return
      if (!r) return toast('记录已变化，请刷新后重试')
      s.rows = [r]
      right.querySelector('.cw-record')?.remove()
      right.querySelector('.cw-items').insertAdjacentHTML('beforebegin','<div class="cw-record">'+row(r)+'</div>')
      right.scrollTop = 0
      right.querySelector('.cw-record .rowbody')?.focus({preventScroll:true})
    } catch (e) {
      if (!owner.signal.aborted || (e.message === 'PAIR' && !signal.aborted && !editor.busy())) error(e)
    } finally { if (record === owner) record = null }
  }
  root.addEventListener('change',e=>{
    const el = e.target, {cwCalendar,cwLayer} = el.dataset
    if (el.hasAttribute('data-cw-view')) return move(el.value,m.day,{today:follow})
    if (el.hasAttribute('data-cw-amounts')) {
      m.showAmounts = el.checked && m.prefs.canManage
      return load(false,true)
    }
    if (cwLayer==='finance') m.showAmounts=false
    if (cwCalendar) m.hidden = el.checked ? m.hidden.filter(id=>id!==cwCalendar) : [...m.hidden,cwCalendar]
    else if (cwLayer) m.layers = el.checked ? [...m.layers,cwLayer] : m.layers.filter(k=>k!==cwLayer)
    else return
    persist()
    load(false,true)
  },{signal})
  root.addEventListener('click',e=>{
    const button = e.target.closest('button')
    if (!button || !valid() || e.defaultPrevented || gestures.busy()) return
    const {cw,cwDay,cwOpen,cwCreate,cwTime,cwMode,cwDate,cwPick} = button.dataset
    if (cwDay || cwPick) return move(m.mode,cwDay || cwPick,{show:!!cwDay})
    if (cwOpen && !pending) return openItem(m.itemsByKey.get(cwOpen),cwDate)
    if (cwCreate && !pending) return editor.open(m,{day:cwCreate,time:cwTime})
    if (cwMode) return move(cwMode,cwDate)
    if (cw==='note' && !busy()) return content.compose(m.day)
    if (cw==='focus' && !busy()) return focus()
    if (cw==='batch' && !busy() && !pending) return taskBatch(sources,m,changed)
    if (cw==='links' && !busy()) {
      if (overlay) dismiss()
      const dialog=sources.open(m.day+' · 项目与目标','<div data-links></div>')
      if (!dialog) return
      const feed=mountLinkFeed(dialog.find('[data-links]'),instance,m.day)
      dialog.signal.addEventListener('abort',feed.close,{once:true})
      return
    }
    if (['search','analysis','exchange','ai'].includes(cw)) {
      if (pending || !m.prefs.defaultCalendarId) return toast('请等日历读取完成')
      if (overlay) dismiss()
      if (cw==='analysis') return analyzeCalendar(sources,m,get)
      if (cw==='ai') return calendarAssistant(sources,m,get,()=>{ queue.refresh(); refresh() })
      if (cw==='exchange') return m.prefs.canManage && exchange(sources,m,refresh)
      return searchCalendar(sources,m,async ({day,key})=>{
        if (!validDay(day)) return
        const loaded=move('day',day)
        const current=request
        await loaded
        if (!valid() || request!==current || m.day!==day || busy()) return
        const item=m.itemsByKey.get(key)
        if (!item) return toast('条目已变化，请重新搜索')
        await openItem(item,day)
      })
    }
    if (cw==='queue') return queue.toggle(true)
    if (cw==='manage') return editor.open(m,{manage:true})
    if (cw==='left' || cw==='right') return toggle(cw)
    if (cw==='dismiss') return dismiss()
    if (cw==='retry') return load(true,true)
    if (cw==='today') return move(m.mode,m.today,{today:true})
    if (cw==='prev' || cw==='next') return move(m.mode,step(m.mode,m.day,cw==='prev'?-1:1,desired),{stepping:true})
    if (cw==='back' || cw==='forward') {
      m.mini = monthStart(step('month',m.mini,cw==='back'?-1:1))
      filters.innerHTML = layers(m)
      find('[data-cw="'+cw+'"]').focus({preventScroll:true})
    }
  },{signal})
  document.addEventListener('keydown',e=>{
    if (e.isComposing || e.defaultPrevented || busy()) return
    if (overlay && e.key === 'Escape') return dismiss()
    if (overlay && e.key === 'Tab') {
      const links = [...find('.cw-float').querySelectorAll('button:not(:disabled),input,select,a')].filter(el=>el.offsetWidth)
      const edge = e.shiftKey ? links[0] : links.at(-1)
      if (e.target===edge || !e.target.closest('.cw-float')) {
        e.preventDefault()
        ;(e.shiftKey ? links.at(-1) : links[0])?.focus()
      }
    }
    const day = e.target.dataset.cwDay || e.target.dataset.cwPick
    if (!day || e.ctrlKey || e.metaKey || e.altKey) return
    const offset = {ArrowLeft:-1,ArrowRight:1,ArrowUp:-7,ArrowDown:7}[e.key]
    if (!offset) return
    e.preventDefault()
    const next = add(day,offset)
    if (!validDay(next)) return
    const attr = e.target.dataset.cwPick ? 'data-cw-pick' : 'data-cw-day'
    move(m.mode,next).then(()=>{
      if (valid() && m.day === next && !pending && !editor.busy()) find('['+attr+'="'+next+'"]')?.focus()
    })
  },{signal})

  return {
    hash,valid,busy:()=>busy() || pending,refresh,lock,
    navigate(next) {
      manageOnLoad = next === 'calendar/settings'
      const route = routeFor(next,m,m.today)
      if (route.taskId && !m.layers.includes('task')) m.layers.push('task')
      return move(route.mode,route.day,{replace:true,today:next==='calendar' && follow,metadata:true,
        target:route.taskId,blockId:route.blockId,detailId:route.taskId,eventRef:route.eventRef})
    },
    leave:()=>sources.leave() && habits.leave() && blocks.leave() && tasks.leave() && editor.leave(),
    destroy() {
      gestures.cancel()
      life.abort()
      request?.abort()
      record?.abort()
      editor.destroy()
      clear()
      document.body.classList.remove('cw-page')
      view.replaceChildren()
    },
  }
}

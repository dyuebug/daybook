import { add, diff } from '../../shared/dates.js'
import { esc, icon } from '../../shared/ui.js'
import { message, preference } from './store.js'
import { predicate } from './query.js'
import { calendarKey, renderCalendar, spans } from './calendar-grid.js'
import { createCalendarPlan } from './calendar-plan.js'
import { atMinute, calendarGestures } from './calendar-gestures.js'
import { advance, clampDay, clock, firstDay, lastDay, minute, period } from './calendar-time.js'
import { blockDay, blockDrop, createTimeBlock, selectBlock } from './time-block.js'
import { clockZone } from '../calendar/layout.js'
import { api } from '../../shared/api.js'

const modes = {month:'月',week:'周',day:'日',agenda:'日程'}
const action = (name,glyph,title) => '<button type="button" data-tc="'+name+'" title="'+title+'" aria-label="'+title+'">'+icon(glyph,18)+'</button>'
const controls = '<div class="tc-controls"><div class="tc-nav">'+action('prev','chevron-left','上一个周期')+
  '<button data-tc="today">今天</button>'+action('next','chevron-right','下一个周期')+
  '<label title="跳转到日期">'+icon('calendar',17)+'<input type="date" min="'+firstDay+'" max="'+lastDay+'" aria-label="跳转到日期"></label></div>'+
  '<div class="tc-modes" role="group" aria-label="日历视图">'+Object.entries(modes).map(([id,label]) =>
    '<button data-tc-mode="'+id+'" aria-label="'+label+'视图">'+label+'</button>').join('')+'</div>'+
  '<div class="tc-options"><select aria-label="按清单筛选" name="calList"></select><select aria-label="按标签筛选" name="calTag"></select>'+
  '<label><input type="checkbox" name="calDone">已完成</label></div></div>'+
  '<div class="tc-feedback" role="status" hidden></div>'+
  '<div class="tc-layout"><div id="tk-calendar-body"></div><aside class="tc-backlog" hidden>'+
  '<header><strong>待排期</strong>'+action('close','x','关闭待排期')+'</header>'+
  '<select aria-label="待排期操作" name="queueMode"><option value="dates">调整开始和截止</option><option value="block">安排执行</option></select>'+
  '<input type="search" aria-label="搜索待排期任务" placeholder="搜索待排期任务">'+
  '<select aria-label="待排期清单" name="queueList"></select><div class="tc-queue"></div></aside></div>'

function options(select,items,label) {
  const old = select.value
  select.innerHTML = '<option value="">'+label+'</option>'+items.map(item =>
    '<option value="'+item.id+'">'+esc(item.name)+'</option>').join('')
  select.value = items.some(t=>String(t.id)===old) ? old : ''
}

function heading(mode,day,days) {
  const md = d => +d.slice(5,7)+'月'+ +d.slice(8)+'日'
  if (mode === 'month') return day.slice(0,4)+'年'+ +day.slice(5,7)+'月'
  if (mode === 'day') return day.slice(0,4)+'年'+md(day)
  const a = clampDay(days[0]), b = clampDay(days.at(-1))
  const end = a.slice(0,7) === b.slice(0,7) ? +b.slice(8)+'日' :
    (a.slice(0,4)!==b.slice(0,4) ? b.slice(0,4)+'年' : '')+md(b)
  return a.slice(0,4)+'年 '+md(a)+' – '+end
}

export function createCalendar(root,{store,signal,layer,toast,openDetail,changeScope}) {
  const m = store.model
  const find = selector => root.querySelector(selector)
  const section = find('#tk-calendar')
  section.innerHTML = controls
  const headingEl = find('#task-heading')
  find('#task-search').insertAdjacentHTML('beforebegin',
    '<div class="tc-actions" hidden><button data-tc="queue" aria-label="待排期任务" title="待排期任务" aria-controls="tc-queue">'+icon('clipboard-list',17)+'<span>待排期</span><small></small></button>'+
    '<button data-tc="create" aria-label="新建日历任务">'+icon('plus',18)+'<span>新建</span></button></div>')
  const body = find('#tk-calendar-body'), dateInput = find('.tc-nav input'), feedback = find('.tc-feedback')
  const list = find('[name=calList]'), tag = find('[name=calTag]'), done = find('[name=calDone]')
  const queue = find('.tc-backlog'), queueList = find('[name=queueList]'), search = queue.querySelector('input')
  const queueBtn = find('[data-tc=queue]'), layout = find('.tc-layout')
  const queueMode = find('[name=queueMode]')
  queue.id = 'tc-queue'
  const drawer = document.createElement('dialog')
  drawer.id = 'tc-drawer'
  drawer.setAttribute('aria-label','待排期任务')
  const preview = document.createElement('dialog')
  preview.id = 'tc-preview'
  preview.setAttribute('aria-label','重复任务预览')
  root.append(drawer,preview)
  const active = () => m.layout === 'calendar'
  const scope = document.createElement('small')
  scope.className = 'tc-scope'
  find('.tc-options').prepend(scope)
  let context
  const saved = preference('calendarMode')
  let mode = Object.hasOwn(modes,saved) ? saved : layer.mobile.matches ? 'agenda' : 'month'
  let day,days,visible = [],page,latest,loadedKey,lastLists,lastTags,lastRender,queued,anchorTime
  let folded = preference('calendarQueue') !== 'true'
  const lookup = el => {
    const key = el.closest('[data-cal-key]')?.dataset.calKey
    if (key?.startsWith('p')) return page?.previews.find(t => calendarKey(t) === key)
    if (key?.startsWith('b')) return page?.blocks.find(t=>calendarKey(t)===key)
    const task = m.items.get(+key)
    return task && el.closest('[data-cal-queue-block]') ? {...task,execution:true} : task
  }
  done.checked = preference('calendarDone') === 'true'

  const execution = createTimeBlock(root,{signal,layer,saved(task,block) {
    if (m.items.get(task.id)?.version > task.version) {
      store.refresh()
      return toast('任务已有更新，请核对最新执行安排')
    }
    if (active() && block && clockZone(m.zone)) {
      const target = blockDay(block,m.zone)
      if (target < days[0] || target > days.at(-1)) day = target
    }
    store.applySchedule(task)
    toast(block ? '已保存执行时间' : '已取消本段执行安排，保留任务')
  }})
  function planExecution(t,target,add=false) {
    const current = m.items.get(t.id)
    if (!current || current.version!==t.version || current.status==='done') {
      store.refresh()
      return toast('任务已变化，请刷新后核对')
    }
    if (store.locked(t.id) || m.drafts.state(t.id).status!=='saved') return toast('请先保存任务详情')
    const options = {instance:m.instance,day:day || m.today,zone:m.zone,add}
    if (target) {
      // Local 不能由手机或电脑猜测。仅在用户确认的具名时区内保存。
      const known = clockZone(m.zone)
      const zone = known ? m.zone : t.timeBlock?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone
      options.device = !known
      options.day = target.day
      try { options.timeBlock = blockDrop(t,target,zone) }
      catch (err) { return toast(err.message) }
    }
    execution.open(t,options)
  }
  let navigation = 0
  async function fromDetail(global,blockId,add=false) {
    const action = ++navigation
    const id = m.selected
    if (!id || store.locked(id)) return
    const task = await m.drafts.flush(id)
    const valid = () => task && action===navigation && !signal.aborted && m.selected===id && m.items.get(id)?.version===task.version &&
      m.drafts.state(id).status==='saved' && !store.locked(id)
    if (!valid()) return
    const t = selectBlock(task,blockId)
    if (!t) return toast('执行时段已变化，请重新读取任务')
    if (!global) return planExecution(t,null,add)
    let date = t.dueDate || t.startDate || m.today
    if (t.timeBlock) {
      const prefs = await api('calendar/preferences?instance='+encodeURIComponent(m.instance),undefined,undefined,signal)
      if (!valid() || prefs.instance !== m.instance) return
      date = blockDay(t.timeBlock,prefs.timezone)
    }
    location.hash = 'calendar/day/'+clampDay(date)+'/task/'+id+(blockId ? '/block/'+blockId : '')
  }

  // 冲突按全部未完成任务判断，清单和标签筛选不会隐藏冲突。重叠由用户确认。
  async function checkConflict(schedule,task) {
    if (!schedule.startTime && !schedule.dueTime) return ''
    const first = schedule.startDate || schedule.dueDate
    const last = schedule.dueDate || first
    const count = diff(last,first)+1
    // 面板打开后其他窗口仍可能改期。提交前按候选日期取一次快照，
    // 避免缓存漏报新安排，或把已移走的任务继续算作冲突。
    const until = add(first,Math.min(42,count))
    const data = await requestRange(first,until)
    const limit = count > 42 ? '超长排期仅实时检查前 42 天，后续仅核对已加载的真实任务' : ''
    const candidates = data.items.concat(data.previews,limit ? visible.filter(t=>(t.startDate || t.dueDate) >= until) : [])
    const span = {...task,...schedule}
    for (const other of candidates) {
      if (other.id === task?.id || other.status === 'done' || !(other.startTime || other.dueTime)) continue
      if (other.preview && other.sourceId === task?.id && (other.dueDate || other.startDate) === last) continue
      const lo = other.startDate || other.dueDate, hi = other.dueDate || other.startDate
      if (!lo || hi < first || lo > last) continue
      const start = lo > first ? lo : first
      const stop = hi < last ? hi : last
      // 两端及首个完整中间日即可判定连续跨天区间是否重叠。
      for (const d of new Set([start,stop,...(diff(stop,start)>1 ? [add(start,1)] : [])])) {
        const a = spans(span,d), b = spans(other,d)
        if (a && b && a.start < b.end && b.start < a.end) {
          return '与“'+other.title+'”'+(other.preview ? '的重复预览' : '')+'时间重叠'+(limit ? '。'+limit : '')
        }
      }
    }
    return limit
  }
  const planner = createCalendarPlan(root,{store,signal,layer,toast,checkConflict,committed(t) {
    const target = t.startDate || t.dueDate
    if (target && (target < days[0] || target > days.at(-1))) day = target
    store.applySchedule(t)
  }})
  function create(date=day,time) {
    planner.open({date,time,listId:+list.value || context.listId || 1,tagId:+tag.value || context.tagId || undefined})
  }
  function plan(task,change={}) {
    if (!task || task.preview) return
    if (drawer.open) drawer.close()
    if (task.execution) return planExecution(task,change.blockTarget)
    planner.open({task,...(!task.startDate && !task.dueDate ? {date:day} : {}),...change})
  }

  async function requestRange(from,until,parent=signal) {
    const data = await store.request('/calendar?'+new URLSearchParams({from,until,instance:m.instance}),undefined,parent)
    if (data.instance !== m.instance) throw Object.assign(new Error('数据目录已切换，请重新加载页面'),{status:409})
    return data
  }
  function showStatus(text='',error=false) {
    feedback.hidden = !text
    feedback.innerHTML = esc(text)+(error ? '<button data-tc="retry">重试</button>' : '')
  }
  function clearPage() {
    page = lastRender = loadedKey = null
    body.replaceChildren()
    body.removeAttribute('aria-busy')
  }
  function refresh() {
    if (!active() || signal.aborted) return
    days = period(mode,day)
    const from = clampDay(days[0]), until = add(clampDay(days.at(-1)),1)
    const key = [from,until,store.revision()].join('/')
    dateInput.value = day
    headingEl.textContent = heading(mode,day,days)
    headingEl.title = headingEl.textContent
    section.dataset.mode = mode
    for (const btn of section.querySelectorAll('[data-tc-mode]')) btn.setAttribute('aria-pressed',String(btn.dataset.tcMode===mode))
    if (latest?.key === key) return
    latest?.abort()
    latest = null
    if (key === loadedKey && page) {
      body.removeAttribute('aria-busy')
      showStatus()
      return render()
    }
    if (page && (from !== page.from || until !== page.until)) clearPage()
    showStatus('正在读取日程…')
    body.setAttribute('aria-busy','true')
    // 完成或撤销重复任务会刷新工作区，等真实后继合并后再读一次窗口。
    if (m.loading) return
    const ctl = latest = new AbortController()
    ctl.key = key
    requestRange(from,until,ctl.signal).then(data => {
      if (signal.aborted || latest !== ctl || !active()) return
      page = {...data,from,until,blocks:(data.blocks||[]).map(t=>({...t,execution:true}))}
      loadedKey = key
      anchorTime = Date.now()
      showStatus()
      store.mergeCalendar(page)
      render()
    }).catch(err => {
      if (signal.aborted || latest !== ctl) return
      clearPage()
      showStatus(message(err),true)
    }).finally(() => {
      if (latest === ctl) {
        body.removeAttribute('aria-busy')
        latest = null
      }
    })
  }
  function fitSwipe() {
    const axis = body.querySelector('.tc-timeline')
    if (axis) axis.classList.toggle('tc-swipe',mode === 'day' && axis.scrollWidth <= axis.clientWidth+1)
  }
  if (window.ResizeObserver) {
    const size = new ResizeObserver(fitSwipe)
    size.observe(body)
    signal.addEventListener('abort',()=>size.disconnect(),{once:true})
  } else window.addEventListener('resize',fitSwipe,{signal})
  function render() {
    if (!page) return
    const elapsed = Math.floor(((Date.now()-anchorTime)/1000 + page.nowUnix%60)/60)
    const now = clock((minute(page.now)+elapsed)%1440)
    const mark = mode+day
    const filters = [list.value,tag.value,done.checked,context.key].join('/')
    if (lastRender?.page === page && lastRender.mark === mark && lastRender.filters === filters) {
      const line = body.querySelector('.tc-now')
      if (line) {
        line.style.top = minute(now)/1440*100+'%'
        line.setAttribute('aria-label','现在 '+now)
      }
      return
    }
    const match = predicate({listId:list.value,tagId:tag.value,includeDone:done.checked ? '1' : '0'},m)
    const accepts = t => t && match(t) && context.match(t)
    const items = page.items.map(t=>m.items.get(t.id)).filter(accepts).concat(page.previews.filter(accepts))
    const blocks = page.blocks.filter(t=>accepts(m.items.get(t.id)?.version===t.version ? m.items.get(t.id) : t))
    const html = renderCalendar({mode,days,date:day,today:page.today,now,items,blocks,lists:m.lists})
    const previous = lastRender
    lastRender = {html,mark,page,filters}
    if (previous?.html === html && previous.mark === mark) return
    const scroller = body.firstElementChild
    const same = previous?.mark === mark
    const x = scroller?.scrollLeft || 0, y = scroller?.scrollTop || 0
    const focused = document.activeElement
    const key = focused?.closest('[data-cal-key]')?.dataset.calKey
    body.innerHTML = html
    const scroll = body.firstElementChild
    fitSwipe()
    if (same) { scroll.scrollTop = y; scroll.scrollLeft = x }
    else if (scroll.matches('.tc-timeline')) {
      const focus = body.querySelector('[data-cal-time="'+day+'"]')
      const first = focus?.querySelector('.tc-block') || body.querySelector('.tc-block')
      const minutes = days.includes(page.today) ? minute(now) : first ? parseFloat(first.style.top)*14.4 : 540
      scroll.scrollTop = Math.max(0,(minutes-100)/1440*body.querySelector('.tc-hours').offsetHeight)
      if (focus) scroll.scrollLeft = Math.max(0,focus.getBoundingClientRect().left-scroll.getBoundingClientRect().left-(scroll.clientWidth-focus.offsetWidth)/2)
    }
    if (key && scroller?.contains(focused)) body.querySelector('[data-cal-key="'+key+'"] [data-cal-open]')?.focus({preventScroll:true})
  }

  let queueLimit = 100, queueTimer
  function clearQueue() {
    clearTimeout(queueTimer)
    queueLimit = 100
    if (queued != null) queue.querySelector('.tc-queue').replaceChildren()
    queued = null
  }
  function paintQueue() {
    const block = queueMode.value==='block'
    const pending = visible.filter(t => t.status !== 'done' && (block ? !t.timeBlock : !t.startTime && !t.dueTime))
    queueBtn.querySelector('small').textContent = pending.length
    if (queue.hidden) return clearQueue()
    const match = predicate({listId:queueList.value,q:search.value},m)
    const items = pending.filter(match).sort((a,b)=>Number(a.allDay)-Number(b.allDay) || b.priority-a.priority)
    let html = items.slice(0,queueLimit).map(t => '<button type="button" data-cal-key="'+t.id+'" data-cal-drag data-cal-plan '+(block?'data-cal-queue-block':'')+'>'+
      '<span>'+esc(t.title)+'</span><small>'+esc((t.dueDate ? '截止 '+t.dueDate+' '+t.dueTime : t.startDate ? '开始 '+t.startDate : '无日期')+' · '+(m.names.get(t.listId) || ''))+'</small></button>').join('') ||
      '<p>'+(pending.length ? '没有匹配的任务' : '所有任务都已安排时间')+'</p>'
    if (items.length > queueLimit) html += '<button type="button" data-tc="more-queue">加载更多 · 剩余 '+(items.length-queueLimit)+' 项</button>'
    if (queued !== html) queue.querySelector('.tc-queue').innerHTML = queued = html
  }
  function showQueue() {
    const mobile = layer.navMode.matches
    if (!mobile && drawer.open) drawer.close()
    if (!mobile && queue.parentElement !== layout) layout.append(queue)
    queue.hidden = mobile ? !drawer.open : folded
    queueBtn.setAttribute('aria-expanded',String(!queue.hidden))
    paintQueue()
  }
  function toggleQueue() {
    if (layer.navMode.matches) {
      drawer.append(queue)
      queue.hidden = false
      drawer.showModal()
      layer.filterOpen(true)
    } else {
      folded = !folded
      preference('calendarQueue',!folded)
    }
    showQueue()
  }
  function step(direction) {
    go(advance(mode,day,direction))
  }
  function go(value,view=mode) {
    if (!value || value !== clampDay(value)) { dateInput.value = day; return }
    day = value
    mode = view
    preference('calendarMode',mode)
    refresh()
  }
  function openPreview(t) {
    preview.innerHTML = '<header><strong>重复预览</strong>'+action('dismiss','x','关闭预览')+'</header><p>'+esc(t.title)+'</p>'+
      '<small>'+esc(t.startDate || t.dueDate)+' · 第 '+t.ordinal+' 次</small>'+
      '<p>这次安排尚未生成，实际日期可能随完成时间变化。可在当前任务中选择修改本次或本次及后续。</p>'+
      '<p role="alert" hidden></p><button class="primary" data-tc="source" data-source="'+t.sourceId+'">查看当前任务</button>'
    preview.showModal()
    layer.filterOpen(true)
  }
  async function source(btn) {
    const id = +btn.dataset.source
    const current = () => !signal.aborted && preview.open && preview.contains(btn)
    const error = preview.querySelector('[role=alert]')
    btn.disabled = true
    error.hidden = true
    try {
      const t = await store.request('/'+id+'?instance='+encodeURIComponent(m.instance))
      if (!current()) return
      // 另一窗口调整过当前实例时，后续预览也可能随之变化。
      if (t.version > (m.items.get(id)?.version ?? 0)) loadedKey = null
      store.mergeCalendar({items:[t]})
      const item = m.items.get(id)
      if (t.repeating && item?.repeating && !item.archivedAt && !item.deletedAt) {
        preview.close()
        return openDetail(id)
      }
    } catch (err) {
      if (!current()) return
      if (err.status !== 404) {
        error.textContent = message(err)
        error.hidden = false
        btn.disabled = false
        btn.textContent = '重试查看'
        return
      }
    }
    preview.close()
    toast('系列已变化，请重新查看')
    store.refresh()
  }
  function onClick(e) {
    if (!active()) return
    const action = ++navigation
    const btn = e.target.closest('button')
    switch (btn?.dataset.tc) {
      case 'prev': return step(-1)
      case 'next': return step(1)
      case 'today': return go(m.today)
      case 'create': return create()
      case 'retry': return refresh()
      case 'queue': return toggleQueue()
      case 'more-queue': {
        const next = queueLimit
        queueLimit += 100
        paintQueue()
        queue.querySelectorAll('[data-cal-plan]')[next]?.focus()
        return
      }
      case 'close': return drawer.open ? drawer.close() : toggleQueue()
      case 'dismiss': return preview.close()
      case 'source': return source(btn)
    }
    if (!section.contains(e.target) && !queue.contains(e.target)) return
    if (btn?.dataset.tcMode) return go(day,btn.dataset.tcMode)
    const targetDay = btn?.dataset.calDate || btn?.dataset.calMore
    if (targetDay) return go(targetDay,btn.dataset.calMore ? 'agenda' : 'day')
    const task = lookup(e.target)
    if (task) {
      if (task.preview) return openPreview(task)
      if (btn?.hasAttribute('data-cal-plan') || e.target.closest('[data-cal-resize]')) return plan(task)
      if (task.execution && m.items.get(task.id)?.version!==task.version) {
        // 块摘要不带正文，不能覆盖完整任务缓存。
        const selected = m.selected
        return store.syncItem(task.id).then(current=>{
          if (signal.aborted || !active() || action!==navigation || m.selected!==selected || !btn?.isConnected) return
          if (current && !current.deletedAt && !current.archivedAt) openDetail(task.id)
          else store.refresh()
        })
      }
      return openDetail(task.id)
    }
    if (e.target.closest('[data-cal-key]')) return toast('任务已变化，请刷新后再试')
    const axis = e.target.closest('[data-cal-time]')
    if (axis) return create(axis.dataset.calTime,clock(atMinute(axis,e.clientY)))
    const cell = e.target.closest('[data-cal-day]')
    if (cell) create(cell.dataset.calDay)
  }
  root.addEventListener('click',onClick,{signal})
  dateInput.addEventListener('change',() => go(dateInput.value),{signal})
  for (const input of [list,tag,done]) input.addEventListener('change',() => {
    if (input !== done && context.simple) return changeScope(list.value,tag.value)
    preference('calendarDone',done.checked)
    render()
  },{signal})
  search.addEventListener('input',e => {
    clearTimeout(queueTimer)
    if (e.isComposing) return
    queueLimit = 100
    queueTimer = setTimeout(paintQueue,150)
  },{signal})
  queueList.addEventListener('change',() => { queueLimit=100; paintQueue() },{signal})
  queueMode.addEventListener('change',() => { clearQueue(); paintQueue() },{signal})
  layer.navMode.addEventListener('change',() => {
    if (active()) showQueue()
    if (preview.open) layer.filterOpen(layer.navMode.matches)
  },{signal})
  for (const dialog of [drawer,preview]) dialog.addEventListener('close',() => {
    if (dialog.open || signal.aborted) return
    if (dialog === drawer) showQueue()
    if (!root.querySelector('dialog[open]')) layer.filterOpen(false)
  },{signal})
  calendarGestures(root,{signal,mode:()=>active() ? mode : '',lookup,plan,step,toast})
  signal.addEventListener('abort',() => { latest?.abort(); clearQueue() },{once:true})

  function paint(tasks,filter) {
    const enabled = active()
    root.classList.toggle('tk-planning',enabled)
    find('#task-calendar').setAttribute('aria-current',enabled ? 'page' : 'false')
    find('.tc-actions').hidden = section.hidden = !enabled
    if (!enabled) {
      clearQueue()
      visible = []
      headingEl.title = ''
      latest?.abort()
      latest = null
      if (page || body.hasAttribute('aria-busy')) clearPage()
      return
    }
    day ||= m.today
    visible = tasks
    context = filter
    scope.textContent = filter.label
    scope.hidden = !filter.label || filter.simple
    scope.title = filter.label
    if (lastLists !== m.lists) {
      lastLists = m.lists
      const lists = m.lists.filter(l => !l.archivedAt)
      options(list,lists,'全部清单')
      options(queueList,lists,'全部清单')
    }
    if (lastTags !== m.tagList) {
      lastTags = m.tagList
      options(tag,m.tagList,'全部标签')
    }
    if (filter.key !== section.dataset.scope) {
      section.dataset.scope = filter.key
      if (filter.completed) done.checked = true
      list.value = filter.simple && filter.listId ? String(filter.listId) : ''
      tag.value = filter.simple && filter.tagId ? String(filter.tagId) : ''
    }
    showQueue()
    refresh()
  }
  return {paint,create,fromDetail,busy:()=>planner.busy() || execution.busy(),pending:()=>planner.pending() || execution.pending()}
}

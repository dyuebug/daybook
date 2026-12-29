import { add } from '../../shared/dates.js'
import { canDrag, proposal, snapTarget, taskProposal } from './gesture-time.js'
import { segment } from './layout.js'

function target({ cells, scroll, axis, header, timed }, x, y) {
  const rect = scroll.getBoundingClientRect()
  const left = axis?.getBoundingClientRect().right ?? rect.left
  const top = header?.getBoundingClientRect().bottom ?? rect.top
  if (x < left || x >= rect.right || y < top || y >= rect.bottom) return
  // 月历和全天条带叠在日期格上，命中要取鼠标下方的日期，而非条带第一天。
  for (const cell of cells) {
    const r = cell.getBoundingClientRect()
    if (x < r.left || x >= r.right || y < r.top || y >= r.bottom) continue
    return { day:cell.dataset.cvDay, minute:timed ? (y-r.top) / r.height * 1440 : null }
  }
}

function scrollEdge({ scroll, axis, header, x, y }) {
  const r = scroll.getBoundingClientRect()
  const left = axis?.getBoundingClientRect().right ?? r.left
  const top = header?.getBoundingClientRect().bottom ?? r.top
  if (x < left || x >= r.right || y < top || y >= r.bottom) return
  const dx = x < left+24 ? -8 : x > r.right-24 ? 8 : 0
  const dy = !header ? 0 : y < top+24 ? -8 : y > r.bottom-24 ? 8 : 0
  if (!dx && !dy) return
  const { scrollLeft, scrollTop } = scroll
  scroll.scrollBy(dx,dy)
  return scrollLeft !== scroll.scrollLeft || scrollTop !== scroll.scrollTop
}

function paint({ cells, timed }, preview) {
  for (const cell of cells) {
    const part = segment(preview,cell.dataset.cvDay)
    if (!part) continue
    const ghost = document.createElement('div')
    ghost.className = 'cv-preview'
    if (timed) {
      ghost.style.top = Math.min(1436,part.start)/14.4 + '%'
      ghost.style.bottom = (1440 - Math.max(part.start,part.end))/14.4 + '%'
    }
    cell.append(ghost)
  }
  if (!preview.allDay) return [preview.start,preview.end].map(s=>s.replace('T',' ')).join(' 至 ')
  const last = add(preview.endDate,-1)
  return preview.startDate + (last === preview.startDate ? '' : ' 至 ' + last) + ' · 全天'
}

function moveFocus(e) {
  if (!e.target.dataset.cwTime || e.ctrlKey || e.metaKey || e.altKey || e.isComposing) return
  const column = e.target.closest('.cv-column')
  if (!column) return
  let next
  if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
    const slots = [...column.querySelectorAll('[data-cw-time]')]
    next = slots[slots.indexOf(e.target) + (e.key === 'ArrowUp' ? -1 : 1)]
  } else if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
    const sibling = e.key === 'ArrowLeft' ? column.previousElementSibling : column.nextElementSibling
    next = sibling?.querySelector('[data-cw-time="' + e.target.dataset.cwTime + '"]')
  }
  if (!next) return
  e.preventDefault()
  next.focus({preventScroll:true})
  next.scrollIntoView({block:'nearest',inline:'nearest'})
}

export function calendarGestures(root, model, { signal, open, blocked }) {
  const capture = {signal,capture:true}
  let press, frame, suppress
  const guide = document.createElement('div')
  guide.className = 'cv-guide'

  function clear() {
    guide.remove()
    press?.scroll.querySelectorAll('.cv-preview').forEach(el=>el.remove())
  }
  function cancel() {
    if (!press) return
    cancelAnimationFrame(frame)
    clear()
    const { el, id, scroll } = press
    press = null
    scroll.classList.remove('cv-dragging')
    el.classList.remove('cv-moving')
    if (el.hasPointerCapture(id)) el.releasePointerCapture(id)
  }
  function update(x,y) {
    const to = target(press,x,y)
    const key = to && to.day + '/' + snapTarget(press,to)
    if (press.key !== key) {
      clear()
      press.key = key
      press.result = null
      if (!to) return
      try {
        const change = press.task ? taskProposal(press.task,to,model.zone,model.prefs.defaultMinutes) :
          proposal(press,to,model.zone)
        if (!change) return
        guide.textContent = paint(press,change.preview)
        press.result = change.options
      } catch (e) { guide.textContent = e.message }
      root.append(guide)
    }
    if (!guide.isConnected) return
    guide.style.left = Math.max(4,Math.min(x+12,innerWidth-guide.offsetWidth-6))+'px'
    guide.style.top = Math.max(4,y-guide.offsetHeight-12)+'px'
  }
  function track() {
    if (!press?.moving) return
    if (!press.el.isConnected || blocked()) return cancel()
    if (scrollEdge(press)) update(press.x,press.y)
    frame = requestAnimationFrame(track)
  }
  root.addEventListener('pointerdown',e=>{
    if (!e.isPrimary) return cancel()
    cancel()
    suppress = false
    // 触摸保留原生滚动和点击编辑，不在滑动时抢占指针。
    if (e.pointerType !== 'mouse' || e.button !== 0 || blocked()) return
    const el = e.target.closest('.cv-block,.cv-strip,.cv-create,[data-cw-queue-id]')
    const task = model.queueItems.get(+el?.dataset.cwQueueId)
    const scroll = task ? root.querySelector('[data-cw-clock]') : el?.closest('[data-cw-scroll]')
    if (!scroll) return
    const item = model.itemsByKey.get(el.dataset.cwOpen)
    const edge = e.target.dataset.cvResize
    if (!task && (el.dataset.cwCreate ? !model.canCreate : !canDrag(item,model.zone,edge))) return
    const timed = !!task || !!el.closest('.cv-column')
    const month = !!el.closest('.cv-month')
    const area = timed ? '.cv-hours' : month ? '.cv-month' : '.cv-belt'
    const cells = [...(month ? scroll : scroll.querySelector(area)).querySelectorAll('[data-cv-day]')].filter(c=>c.dataset.cvDay)
    const header = scroll.querySelector(timed ? '.cv-head' : '.cv-weekdays')
    const axis = scroll.querySelector('.cv-ticks')
    const p = { id:e.pointerId, x:e.clientX, y:e.clientY, el, item, edge, scroll, cells, timed, header, axis }
    p.task = task
    if (!task) p.from = target(p,p.x,p.y)
    if (task || p.from) press = p
  },{signal})
  window.addEventListener('pointermove',e=>{
    if (press?.id !== e.pointerId) return
    if (!press.el.isConnected || blocked() || !(e.buttons & 1)) return cancel()
    if (!press.moving) {
      if (Math.hypot(e.clientX-press.x,e.clientY-press.y)<5) return
      press.el.setPointerCapture(e.pointerId)
      press.el.classList.add('cv-moving')
      press.scroll.classList.add('cv-dragging')
      suppress = press.moving = true
      frame = requestAnimationFrame(track)
    }
    press.x = e.clientX
    press.y = e.clientY
    update(press.x,press.y)
  },capture)
  window.addEventListener('pointerup',e=>{
    if (press?.id !== e.pointerId) return
    if (!press.moving || !press.el.isConnected || blocked()) return cancel()
    if (press.item && press.item !== model.itemsByKey.get(press.item.key)) return cancel()
    if (press.task && press.task !== model.queueItems.get(press.task.id)) return cancel()
    update(e.clientX,e.clientY)
    const { result } = press
    cancel()
    if (result) open(result)
  },capture)
  root.addEventListener('click',e=>{
    if (!suppress || !e.detail) return
    e.preventDefault()
    e.stopImmediatePropagation()
    suppress = false
  },capture)
  root.addEventListener('keydown',moveFocus,{signal})
  root.addEventListener('focusin',e=>{
    if (!e.target.dataset.cwTime || e.target.tabIndex === 0) return
    const column = e.target.closest('.cv-column')
    const last = column?.querySelector('[data-cw-time][tabindex="0"]')
    if (last) last.tabIndex = -1
    e.target.tabIndex = 0
  },{signal})
  window.addEventListener('keydown',e=>{
    if (!press || e.key !== 'Escape' || e.isComposing) return
    e.stopImmediatePropagation()
    e.preventDefault()
    suppress = true
    cancel()
  },capture)
  for (const name of ['pointercancel','lostpointercapture']) {
    window.addEventListener(name,e=>{ if (press?.id === e.pointerId) cancel() },capture)
  }
  window.addEventListener('blur',cancel,{signal})
  signal.addEventListener('abort',cancel,{once:true})
  return { busy:()=>!!press, cancel }
}

import { clock, dropSchedule } from './calendar-time.js'

export function atMinute(el,y,resize=false) {
  const rect = el.getBoundingClientRect()
  const step = (y-rect.top)/rect.height*96
  return Math.max(0,Math.min(resize ? 1440 : 1425,(resize ? Math.round(step) : Math.floor(step))*15))
}

export function calendarGestures(root,{signal,mode,lookup,plan,step,toast}) {
  let press, suppress, frame, target
  const capture = {signal,capture:true}
  const guide = document.createElement('div')
  guide.id = 'tc-guide'
  guide.hidden = true
  root.append(guide)
  function clean() {
    clearTimeout(press?.timer)
    cancelAnimationFrame(frame)
    target?.classList.remove('tc-drop')
    press?.el.classList.remove('tc-moving')
    if (press?.el.hasPointerCapture(press.id)) press.el.releasePointerCapture(press.id)
    press = target = null
    guide.hidden = true
  }
  function destination() {
    const {x,y,resize} = press
    const hit = document.elementFromPoint(x,y)?.closest('[data-cal-time],[data-cal-day]')
    const el = hit && root.contains(hit) ? hit : null
    if (el !== target) {
      target?.classList.remove('tc-drop')
      target = el
      target?.classList.add('tc-drop')
    }
    if (!el) { guide.hidden = true; return }
    const day = el.dataset.calTime || el.dataset.calDay
    const at = el.dataset.calTime ? atMinute(el,y,resize) : null
    const allDay = !!el.closest('.tc-allday')
    guide.textContent = day+(allDay && !press.task.execution ? ' · 全天' : at == null ? '' : '  '+clock(at))
    guide.hidden = false
    guide.style.left = Math.max(4,Math.min(x+10,innerWidth-guide.offsetWidth-6))+'px'
    guide.style.top = Math.max(4,y-guide.offsetHeight-10)+'px'
    if (press.task.execution) return {blockTarget:{day,at,resize,sourceDay:press.sourceDay}}
    const proposal = dropSchedule(press.task,day,at,resize,press.sourceDay)
    if (proposal && allDay) proposal.allDay = true
    return proposal
  }
  function track() {
    if (!press?.moving) return
    if (!press.el.isConnected) return clean()
    destination()
    const scroll = target?.closest('.tc-timeline')
    if (scroll) {
      const r = scroll.getBoundingClientRect()
      if (press.y > r.bottom-32) scroll.scrollTop += 9
      else if (press.y < r.top+100 && target.dataset.calTime) scroll.scrollTop -= 9
      if (press.x < r.left+65) scroll.scrollLeft -= 8
      if (press.x > r.right-30) scroll.scrollLeft += 8
    }
    frame = requestAnimationFrame(track)
  }
  root.addEventListener('pointerdown',e => {
    clean()
    suppress = false
    if (!e.isPrimary || e.button !== 0 || mode() === '') return
    const el = e.target.closest('[data-cal-drag],[data-cal-resize]')
    const task = el && lookup(el)
    const touch = e.pointerType !== 'mouse'
    const timeline = e.target.closest('.tc-timeline')
    const horizontal = timeline && timeline.scrollWidth > timeline.clientWidth+1
    const swipe = !task && touch && !horizontal && mode() !== 'week' && e.target.closest('#tk-calendar-body') && !e.target.closest('[data-cal-key]')
    if (!swipe && (!task || task.preview)) return
    const resize = !!el?.hasAttribute('data-cal-resize')
    const source = el?.closest('[data-cal-time],[data-cal-day]')
    press = {id:e.pointerId,el:el || e.target,task,touch,swipe,resize,x:e.clientX,y:e.clientY,
      sourceDay:source?.dataset.calTime || source?.dataset.calDay}
    if (touch && task && !resize) press.timer = setTimeout(() => {
      suppress = true
      clean()
      plan(task)
    },460)
  },{signal})
  window.addEventListener('pointermove',e => {
    if (!press || press.id !== e.pointerId || press.swipe) return
    if (!press.moving) {
      if (Math.hypot(e.clientX-press.x,e.clientY-press.y)<6) return
      if (press.touch && !press.resize) { suppress = true; return clean() }
      if (!press.el.isConnected) return clean()
      suppress = press.moving = true
      press.el.setPointerCapture(e.pointerId)
      press.el.classList.add('tc-moving')
      frame = requestAnimationFrame(track)
    }
    press.x = e.clientX
    press.y = e.clientY
  },capture)
  window.addEventListener('pointerup',e => {
    if (!press || press.id !== e.pointerId) return
    const {task,swipe,x,y,moving,resize} = press
    if (swipe && Math.abs(e.clientX-x)>64 && Math.abs(e.clientY-y)<38) {
      suppress = true
      clean()
      return step(e.clientX<x ? 1 : -1)
    }
    if (!moving) return clean()
    press.x = e.clientX
    press.y = e.clientY
    const change = destination()
    clean()
    if (change) plan(task,change)
    else if (resize) toast('请将结束时间拖到开始时间之后')
  },capture)
  root.addEventListener('click',e => {
    if (suppress && e.detail) {
      e.preventDefault()
      e.stopImmediatePropagation()
      suppress = false
    }
  },capture)
  root.addEventListener('contextmenu',e => {
    if (press?.touch || suppress) e.preventDefault()
  },{signal})
  window.addEventListener('keydown',e => {
    if (press && e.key === 'Escape') { suppress = true; e.stopImmediatePropagation(); clean() }
  },capture)
  window.addEventListener('pointercancel',clean,capture)
  window.addEventListener('blur',clean,{signal})
  signal.addEventListener('abort',clean,{once:true})
}

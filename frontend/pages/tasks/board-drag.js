// 触屏只接管手柄，正文保留原生横向切列和纵向滚动。落点只预览，提交成功后再更新卡片。
export function boardDrag(grid,{signal,enabled,drop}) {
  let press, frame, mark, suppress = false
  const capture = {capture:true,signal}

  function guide(target,style) {
    if (mark?.target === target && mark?.style === style) return
    mark?.target.classList.remove(mark.style)
    mark = target && {target,style}
    target?.classList.add(style)
  }
  function cancel() {
    if (!press) return
    clearTimeout(press.timer)
    cancelAnimationFrame(frame)
    frame = null
    guide()
    grid.classList.remove('tb-dragging')
    press.card.classList.remove('tb-moving')
    if (press.button.hasPointerCapture(press.id)) press.button.releasePointerCapture(press.id)
    press = null
  }
  function start() {
    if (!press.button.isConnected || !enabled()) return cancel()
    press.active = suppress = true
    press.button.setPointerCapture(press.id)
    grid.classList.add('tb-dragging')
    press.card.classList.add('tb-moving')
  }
  function destination() {
    const {x,y,card,column} = press
    const hit = document.elementFromPoint(x,y)
    const to = hit?.closest('[data-tb-column]')
    if (!to || !grid.contains(to)) return guide()
    if (to !== column) {
      guide(to,'tb-destination')
      return [to.dataset.tbColumn,0,false]
    }
    const body = to.querySelector('.tb-cards')
    // 卡片之间留有空隙，落在间隙也算插入到下一张之前。
    const target = hit.closest('.tb-card') ||
      Array.from(body.children).find(el=>el.getBoundingClientRect().bottom > y) ||
      body.lastElementChild
    if (!target || target === card) return guide()
    const box = target.getBoundingClientRect()
    const after = y > box.top+box.height/2
    if ((after ? target.nextElementSibling : target.previousElementSibling) === card) return guide()
    guide(target,after ? 'tb-after' : 'tb-before')
    return [column.dataset.tbColumn,+target.dataset.id,after]
  }

  function edge(position,from,to) {
    return position < from || position > to ? 0 : position < from+32 ? -9 : position > to-32 ? 9 : 0
  }
  function track() {
    frame = null
    if (!press?.active || !press.button.isConnected || press.card.closest('.tb-column') !== press.column) return cancel()
    destination()
    const {x,y} = press
    const rect = grid.getBoundingClientRect()
    const left = grid.scrollLeft
    if (y < rect.top || y > rect.bottom) return
    grid.scrollLeft += edge(x,rect.left,rect.right)
    const body = document.elementFromPoint(x,y)?.closest('.tb-cards')
    if (body && grid.contains(body)) {
      const bounds = body.getBoundingClientRect(), top = body.scrollTop
      body.scrollTop += edge(y,bounds.top,bounds.bottom)
      if (top !== body.scrollTop) frame = requestAnimationFrame(track)
    }
    if (!frame && grid.scrollLeft !== left) frame = requestAnimationFrame(track)
  }

  grid.addEventListener('pointerdown',e=>{
    cancel()
    suppress = false
    if (!e.isPrimary || e.button !== 0 || !enabled()) return
    const touch = e.pointerType !== 'mouse'
    const card = e.target.closest('.tb-card')
    if (!card || e.target.closest('[data-tb-act="check"],[data-tb-act="menu"]')) return
    const button = e.target.closest('button') || card
    if (touch && !button.matches('.tb-handle')) return
    press = {card,button,touch,id:e.pointerId,column:card.closest('.tb-column'),x:e.clientX,y:e.clientY}
    if (touch) press.timer = setTimeout(start,420)
  },{signal})
  window.addEventListener('pointermove',e=>{
    if (press?.id !== e.pointerId) return
    if (!press.active) {
      if (Math.hypot(press.x-e.clientX,press.y-e.clientY) < (press.touch ? 10 : 5)) return
      if (press.touch) { suppress = true; return cancel() }
      start()
      if (!press) return
    }
    press.x = e.clientX
    press.y = e.clientY
    if (!frame) frame = requestAnimationFrame(track)
  },capture)
  window.addEventListener('pointerup',e=>{
    if (press?.id !== e.pointerId) return
    if (!press.active || !press.button.isConnected || !enabled() || press.card.closest('.tb-column') !== press.column) return cancel()
    press.x = e.clientX
    press.y = e.clientY
    const dest = destination()
    const id = +press.card.dataset.id
    cancel()
    if (dest) drop(id,...dest)
  },capture)
  grid.addEventListener('click',e=>{
    if (!suppress || !e.detail) return
    e.preventDefault()
    e.stopImmediatePropagation()
    suppress = false
  },capture)
  grid.addEventListener('contextmenu',e=>{
    if (press?.touch || suppress) e.preventDefault()
  },{signal})
  window.addEventListener('keydown',e=>{
    if (!press || e.key !== 'Escape') return
    e.stopImmediatePropagation()
    e.preventDefault()
    suppress = true
    cancel()
  },capture)
  window.addEventListener('pointercancel',cancel,capture)
  window.addEventListener('blur',cancel,{signal})
  signal.addEventListener('abort',cancel,{once:true})
  return {cancel}
}

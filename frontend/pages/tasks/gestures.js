const rowSelector = '.tk-row[data-id], .tk-child[data-id]'

export function grip() {
  return `<button type="button" class="tk-grip" aria-label="移动任务" title="拖动排序，触屏请长按，也可点击移动">
    <svg width="16" height="20" viewBox="0 0 16 20" aria-hidden="true">
      <path d="M5 4h.01M11 4h.01M5 10h.01M11 10h.01M5 16h.01M11 16h.01" stroke="currentColor" stroke-width="3" stroke-linecap="round"/>
    </svg></button>`
}

// 只在手柄上接管拖动，正文保留浏览器滚动。持久化成功前不重排节点。
export function bindGestures(root, {signal, move, select, swipe}) {
  let press, marker, frame, suppressClick = false
  const capture = {signal, capture:true}

  function mark(target, after = false) {
    if (marker === target && (!target || target.classList.contains('tk-drop-after') === after)) return
    marker?.classList.remove('tk-drop-before','tk-drop-after')
    marker = target
    marker?.classList.add(after ? 'tk-drop-after' : 'tk-drop-before')
  }

  function cancel() {
    if (!press) return
    clearTimeout(press.timer)
    cancelAnimationFrame(frame)
    frame = null
    press.row.classList.remove('tk-dragging')
    if (press.handle?.hasPointerCapture(press.pointerId)) press.handle.releasePointerCapture(press.pointerId)
    mark(null)
    press = null
  }

  function destination() {
    const {row,x,y} = press
    const target = document.elementFromPoint(x,y)?.closest(rowSelector)
    if (!target || target === row || target.parentElement !== row.parentElement ||
        target.dataset.group !== row.dataset.group || !target.querySelector('.tk-grip:enabled')) return mark(null)
    const box = target.getBoundingClientRect()
    const after = y > box.top + box.height / 2
    if ((after ? target.nextElementSibling : target.previousElementSibling) === row) return mark(null)
    mark(target,after)
  }

  function track() {
    frame = null
    if (!press.row.isConnected) return cancel()
    destination()
    const {scroll,x,y} = press
    if (!scroll) return
    const {top,bottom,left,right} = scroll.getBoundingClientRect()
    if (x < left || x > right || y < top || y > bottom) return
    const delta = y < top + 36 ? -8 : y > bottom - 36 ? 8 : 0
    const previous = scroll.scrollTop
    if (delta) scroll.scrollTop += delta
    if (previous !== scroll.scrollTop) frame = requestAnimationFrame(track)
  }

  function activate() {
    if (!press.row.isConnected) return cancel()
    suppressClick = true
    if (!press.handle) {
      const id = Number(press.row.dataset.id)
      cancel()
      select(id)
      return
    }
    press.dragging = true
    press.handle.setPointerCapture(press.pointerId)
    press.row.classList.add('tk-dragging')
  }

  root.addEventListener('pointerdown', e => {
    cancel()
    if (!e.isPrimary || e.button !== 0) return
    suppressClick = false
    const row = e.target.closest(rowSelector)
    const handle = e.target.closest('.tk-grip:enabled')
    const touch = e.pointerType !== 'mouse'
    if (!row || (!handle && !(touch && e.target.closest('.tk-row .tk-open:enabled')))) return
    press = {
      row, handle, pointerId:e.pointerId, x:e.clientX, y:e.clientY, touch,
      canSwipe:!handle && e.pointerType === 'touch' && root.classList.contains('tk-can-swipe'),
      scroll:row.closest('.tk-scroll,.tk-detail-scroll'),
      timer:touch ? setTimeout(activate,420) : null
    }
  }, {signal})

  window.addEventListener('pointermove', e => {
    if (e.pointerId !== press?.pointerId) return
    if (!press.dragging) {
      const dx = e.clientX - press.x, dy = Math.abs(e.clientY - press.y)
      if (Math.hypot(dx,dy) < (press.touch ? 10 : 5)) return
      if (press.touch) {
        suppressClick = true
        if (press.canSwipe && dy <= 32 && Math.abs(dx) > dy*2 && (!press.direction || press.direction === Math.sign(dx))) {
          clearTimeout(press.timer)
          press.direction = Math.sign(dx)
          return
        }
        return cancel()
      }
      activate()
      if (!press) return
    }
    press.x = e.clientX
    press.y = e.clientY
    if (!frame) frame = requestAnimationFrame(track)
  }, capture)

  window.addEventListener('pointerup', e => {
    if (e.pointerId !== press?.pointerId) return
    if (press.direction) {
      const {row,direction,x,y} = press
      cancel()
      const distance = (e.clientX-x)*direction, dy = Math.abs(e.clientY-y)
      if (row.isConnected && distance >= 60 && dy <= 32 && distance > dy*2) swipe(row,direction < 0 ? 'left' : 'right')
      return
    }
    if (!press.dragging || !press.row.isConnected) return cancel()
    press.x = e.clientX
    press.y = e.clientY
    destination()
    const source = press.row
    const target = marker
    const after = target?.classList.contains('tk-drop-after')
    cancel()
    if (target) move(Number(source.dataset.id), Number(target.dataset.id), after, source.matches('.tk-child'))
  }, capture)

  root.addEventListener('click', e => {
    if (!suppressClick || e.detail === 0) return
    suppressClick = false
    e.stopImmediatePropagation()
    e.preventDefault()
  }, capture)
  root.addEventListener('contextmenu', e => {
    if (press?.touch || (suppressClick && e.target.closest(rowSelector))) e.preventDefault()
  }, {signal})
  window.addEventListener('keydown', e => {
    if (!press || e.key !== 'Escape') return
    e.stopImmediatePropagation()
    e.preventDefault()
    suppressClick = true
    cancel()
  }, capture)
  window.addEventListener('pointercancel', cancel, capture)
  window.addEventListener('blur', cancel, {signal})
  signal.addEventListener('abort',cancel,{once:true})
}

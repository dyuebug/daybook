// 委托到页面根节点，目录更新后仍按稳定 ID 识别操作对象。
export function bindGestures(root, { menu, drop, signal }) {
  const listen = (name, fn, capture = false) => root.addEventListener(name, fn, { signal, capture })
  const row = '.kb-tree .kb-node[data-id]'
  let press, held, source, marked, frame

  function cancelPress() {
    clearTimeout(press?.timer)
    press = null
  }

  listen(
    'pointerdown',
    (event) => {
      cancelPress()
      held = false
      const node = event.target.closest(row)
      if (!node || !event.isPrimary || event.button !== 0 || event.pointerType === 'mouse') return
      const { clientX: x, clientY: y, pointerId } = event
      press = {
        x,
        y,
        pointerId,
        timer: setTimeout(() => {
          press = null
          if (!root.contains(node)) return
          held = true
          menu(node.dataset.id, x, y)
        }, 520),
      }
    },
    true,
  )
  listen('pointermove', (event) => {
    if (press && Math.hypot(event.clientX - press.x, event.clientY - press.y) > 9) cancelPress()
  })
  for (const name of ['pointercancel', 'pointerup', 'lostpointercapture']) {
    listen(name, (event) => {
      if (press?.pointerId === event.pointerId) cancelPress()
    })
  }
  listen('scroll', cancelPress, true)
  window.addEventListener('blur', cancelPress, { signal })
  document.addEventListener('visibilitychange', cancelPress, { signal })
  // 部分移动浏览器在长按后还会派发 contextmenu 和合成 click。
  listen('contextmenu', (event) => {
    const node = event.target.closest(row)
    if (!node) return
    event.preventDefault()
    if (held) return
    held = !!press
    cancelPress()
    const rect = node.getBoundingClientRect()
    menu(node.dataset.id, event.clientX || rect.left, event.clientY || rect.bottom)
  })
  listen(
    'click',
    (event) => {
      if (!held || !event.detail) return
      held = false
      event.preventDefault()
      event.stopImmediatePropagation()
    },
    true,
  )

  function clearTarget() {
    cancelAnimationFrame(frame)
    marked?.removeAttribute('data-kb-drop')
    marked = null
  }
  function finish() {
    clearTarget()
    source?.classList.remove('kb-dragging')
    source = null
  }
  function destination(element, y) {
    const target = element?.closest(row + ', .kb-tree [data-kb-root]')
    if (!target || target === source || !root.contains(target)) return null
    if (target.hasAttribute('data-kb-root')) return { target, position: 'inside' }
    const rect = target.getBoundingClientRect()
    const ratio = (y - rect.top) / rect.height
    const inside = target.dataset.kind === 'folder' && ratio >= 0.25 && ratio <= 0.75
    return { target, position: inside ? 'inside' : ratio < 0.5 ? 'before' : 'after' }
  }
  function highlight(element, y) {
    const hit = destination(element, y)
    if (marked !== hit?.target) marked?.removeAttribute('data-kb-drop')
    marked = hit?.target
    if (marked) marked.dataset.kbDrop = hit.position
    return hit
  }

  listen('dragstart', (event) => {
    const node = event.target.closest(row)
    if (!node) return
    if (press || held || !node.draggable) {
      event.preventDefault()
      return
    }
    source = node
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', node.dataset.id)
    node.classList.add('kb-dragging')
  })
  listen('dragover', (event) => {
    if (!source) return
    const tree = event.target.closest('.kb-tree')
    if (!tree) return clearTarget()
    const { clientX: x, clientY: y } = event
    if (highlight(event.target, y)) {
      event.preventDefault()
      event.dataTransfer.dropEffect = 'move'
    }
    cancelAnimationFrame(frame)
    const { top, bottom } = tree.getBoundingClientRect()
    const speed = y < top + 36 ? -6 : y > bottom - 36 ? 6 : 0
    if (!speed) return
    // 指针在边缘静止时也持续滚动，并按滚动后的实际位置更新落点。
    function scroll() {
      const previous = tree.scrollTop
      tree.scrollTop += speed
      if (previous === tree.scrollTop) return
      highlight(document.elementFromPoint(x, y), y)
      frame = requestAnimationFrame(scroll)
    }
    frame = requestAnimationFrame(scroll)
  })
  listen('dragleave', (event) => {
    if (!root.contains(event.relatedTarget)) clearTarget()
  })
  listen('drop', (event) => {
    if (!source) return
    event.preventDefault()
    const id = source.dataset.id
    const hit = destination(event.target, event.clientY)
    finish()
    if (hit) drop(id, hit.target.dataset.id || '', hit.position)
  })
  listen('dragend', finish)
  signal.addEventListener(
    'abort',
    () => {
      cancelPress()
      finish()
    },
    { once: true },
  )
}

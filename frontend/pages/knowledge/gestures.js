// 只有当前行的主按钮和更多操作参与 Tab 顺序，避免长目录占据整个键盘焦点链。
export function treeFocus(box, id, focus = false) {
  const row =
    (id && box.querySelector(`.kb-node[data-id="${CSS.escape(id)}"]`)) ||
    box.querySelector('.kb-node[aria-current]') ||
    box.querySelector('.kb-node')
  if (!row) return
  const previous = box.querySelector('.kb-node[aria-selected=true]')
  if (previous && previous !== row) {
    previous.removeAttribute('aria-selected')
    for (const button of previous.children) button.tabIndex = -1
  }
  row.setAttribute('aria-selected', 'true')
  for (const button of row.children) button.tabIndex = 0
  if (focus) {
    row.firstElementChild.focus({ preventScroll: true })
    row.scrollIntoView({ block: 'nearest' })
  }
}

function treeKeys(e, node, menu, rename) {
  if (e.ctrlKey || e.metaKey || e.altKey || e.isComposing || (e.shiftKey && e.key !== 'F10')) return
  const box = node.closest('.kb-tree')
  const key = e.key
  const expanded = node.getAttribute('aria-expanded')
  const level = Number(node.getAttribute('aria-level'))
  const activate = () => node.querySelector('[data-kb=select]').click()
  let target
  if (key === 'ContextMenu' || (key === 'F10' && e.shiftKey)) {
    const rect = node.getBoundingClientRect()
    menu(node.dataset.id, rect.left, rect.bottom)
  } else if (key === 'F2') rename(node.dataset.id)
  else if (key === 'ArrowRight' && expanded === 'false') activate()
  else if (key === 'ArrowLeft' && expanded === 'true') activate()
  else if (key === 'ArrowRight' && expanded === 'true') {
    const next = node.nextElementSibling
    if (Number(next?.getAttribute('aria-level')) === level + 1) target = next
  } else if (key === 'ArrowLeft') {
    let parent = node.previousElementSibling
    while (parent && Number(parent.getAttribute('aria-level')) !== level - 1) parent = parent.previousElementSibling
    if (parent?.matches('.kb-node')) target = parent
  } else if (['Home', 'End', 'ArrowDown', 'ArrowUp'].includes(key)) {
    const nodes = Array.from(box.querySelectorAll('.kb-node'))
    if (key === 'Home') target = nodes[0]
    else if (key === 'End') target = nodes.at(-1)
    else target = nodes[nodes.indexOf(node) + (key === 'ArrowDown' ? 1 : -1)]
  } else return
  e.preventDefault()
  if (target) treeFocus(box, target.dataset.id, true)
}

// 委托到页面根节点，目录更新后仍按稳定 ID 识别操作对象。
export function bindGestures(root, { menu, drop, rename, signal }) {
  const listen = (name, fn, capture = false) => root.addEventListener(name, fn, { signal, capture })
  const row = '.kb-tree .kb-node[data-id]'
  let press, held, source, marked, frame

  listen('focusin', (event) => {
    const node = event.target.closest(row)
    if (node) treeFocus(node.closest('.kb-tree'), node.dataset.id)
  })
  listen('keydown', (event) => {
    const node = event.target.closest(row)
    if (node) return treeKeys(event, node, menu, rename)
    const context = event.target.closest('.kb-context')
    if (!context || !['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
    const items = Array.from(context.querySelectorAll('button:enabled:not([hidden])'))
    if (!items.length) return
    event.preventDefault()
    const direction = event.key === 'ArrowDown' ? 1 : -1
    const index = (items.indexOf(event.target) + direction + items.length) % items.length
    const next = event.key === 'Home' ? items[0] : event.key === 'End' ? items.at(-1) : items[index]
    next.focus()
  })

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

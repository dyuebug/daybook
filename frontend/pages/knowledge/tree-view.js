import { icon } from '../../shared/ui.js'
import { treeFocus } from './gestures.js'

// 行数据保留完整的同级顺序。长目录只挂载可见区及两侧缓冲，拖动源和键盘焦点不能随滚动丢失。
export function treeView(box, signal) {
  let tree,
    active,
    host,
    rows = [],
    positions = new Map(),
    height = 38,
    frame
  const mounted = new Map()
  const virtual = () => rows.length > 300
  function paint() {
    if (!host?.isConnected) return
    const start = virtual() ? Math.max(0, Math.floor(box.scrollTop / height) - 12) : 0
    const end = virtual() ? Math.min(rows.length, start + Math.ceil(box.clientHeight / height) + 26) : rows.length
    const slots = new Set()
    for (let i = start; i < end; i++) slots.add(i)
    for (const el of host.querySelectorAll('.kb-dragging,.kb-node:focus-within')) {
      const slot = positions.get(el.dataset.id)
      if (slot !== undefined) slots.add(slot)
    }
    const indexes = [...slots].sort((a, b) => a - b)
    const draggable = !matchMedia('(pointer: coarse)').matches
    const keyFor = (row) => row.n?.id ?? 'empty:' + row.parentId
    // 先移除离屏行，避免在滚动时重新插入仍在视口中的焦点行或拖动源。
    const keep = new Set(indexes.map((i) => keyFor(rows[i])))
    for (const [key, item] of mounted) {
      if (keep.has(key)) continue
      item.el.remove()
      mounted.delete(key)
    }
    const initial = !mounted.size
    if (initial) host.innerHTML = indexes.map((i) => tree.rowHTML(rows[i], active, draggable)).join('')
    let cursor = host.firstElementChild
    for (const i of indexes) {
      const row = rows[i]
      const key = keyFor(row)
      let item = mounted.get(key)
      if (
        !item ||
        item.title !== row.n?.title ||
        item.open !== row.open ||
        item.depth !== row.depth ||
        item.index !== row.index ||
        item.count !== row.count ||
        item.active !== (active === key) ||
        item.draggable !== draggable
      ) {
        let el = cursor
        if (!initial) {
          const template = document.createElement('template')
          template.innerHTML = tree.rowHTML(row, active, draggable)
          el = template.content.firstElementChild
        }
        if (item) {
          if (cursor === item.el) cursor = el
          item.el.replaceWith(el)
        }
        item = {
          el,
          title: row.n?.title,
          open: row.open,
          depth: row.depth,
          index: row.index,
          count: row.count,
          active: active === key,
          draggable,
        }
        mounted.set(key, item)
      }
      const el = item.el
      if (el !== cursor) host.insertBefore(el, cursor)
      cursor = el.nextElementSibling
      el.style.top = virtual() ? i * height + 'px' : ''
    }
    if (!host.querySelector('[aria-selected=true]')) treeFocus(box, active)
  }

  function resize() {
    if (!host?.isConnected || !virtual()) return
    const measured = host.querySelector('.kb-node')?.offsetHeight
    // 隐藏抽屉时量不到行高。展开或切换横竖屏时用原行号保持位置。
    if (measured && measured + 2 !== height) {
      const first = box.scrollTop / height
      height = measured + 2
      host.style.height = rows.length * height + 'px'
      box.scrollTop = first * height
    }
    paint()
  }

  function reveal(id, focus = false) {
    const index = positions.get(id)
    if (index === undefined) return
    if (virtual()) {
      if (!box.clientHeight) return
      resize()
      const top = index * height + box.firstElementChild.offsetHeight
      if (top < box.scrollTop || top + height > box.scrollTop + box.clientHeight) {
        box.scrollTop = Math.max(0, top - box.clientHeight / 2)
        paint()
      }
    }
    if (focus) treeFocus(box, id, true)
    else mounted.get(id)?.el.scrollIntoView({ block: 'nearest' })
  }

  function draw(directory, current, focusId) {
    const scroll = box.scrollTop
    const previous = box.querySelector('[aria-selected=true]')?.dataset.id
    const focused = box.contains(document.activeElement)
    active = current
    if (tree !== directory || !host?.isConnected) {
      tree = directory
      mounted.clear()
      box.innerHTML = '<div data-kb-root>' + icon('library', 15) + '根目录</div><div role="presentation"></div>'
      host = box.lastElementChild
    }
    rows = tree.visibleRows()
    positions = new Map()
    rows.forEach(({ n }, i) => {
      if (n) positions.set(n.id, i)
    })
    host.classList.toggle('kb-tree-window', virtual())
    host.style.height = virtual() ? rows.length * height + 'px' : ''
    if (!rows.length) {
      host.innerHTML = '<small>暂无目录或文档</small>'
      mounted.clear()
      return
    }
    host.querySelector('small')?.remove()
    paint()
    box.scrollTop = scroll
    resize()
    if (focusId || focused) reveal(focusId || previous, true)
    else treeFocus(box, previous)
  }

  function navigate(id, key) {
    const i = positions.get(id)
    if (i === undefined) return
    if (key === 'ArrowLeft') return reveal(rows[i].n.parentId, true)
    if (key === 'ArrowRight') {
      if (rows[i + 1]?.n?.parentId === id) reveal(rows[i + 1].n.id, true)
      return
    }
    const step = key === 'ArrowUp' || key === 'End' ? -1 : 1
    let next = key === 'Home' ? 0 : key === 'End' ? rows.length - 1 : i + step
    while (rows[next] && !rows[next].n) next += step
    reveal(rows[next]?.n?.id, true)
  }

  box.addEventListener(
    'scroll',
    () => {
      if (!virtual() || frame) return
      frame = requestAnimationFrame(() => {
        frame = 0
        paint()
      })
    },
    { signal, passive: true },
  )
  const observer = typeof ResizeObserver === 'function' ? new ResizeObserver(resize) : null
  observer?.observe(box)
  window.addEventListener('resize', resize, { signal })
  signal.addEventListener(
    'abort',
    () => {
      observer?.disconnect()
      cancelAnimationFrame(frame)
      mounted.clear()
      positions.clear()
      rows = []
      host = tree = null
    },
    { once: true },
  )
  return { draw, navigate, reveal }
}

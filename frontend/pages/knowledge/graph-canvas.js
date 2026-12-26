import { graphLayout, advance, fitGraph, zoomAt } from './graph-layout.js'

function palette(canvas) {
  const css = getComputedStyle(canvas)
  const get = (name) => css.getPropertyValue('--kb-' + name).trim()
  return {
    paper: get('paper'),
    text: get('text'),
    link: get('sub'),
    accent: get('accent'),
    tag: get('graph-tag'),
    document: get('graph-document'),
    book: get('graph-book'),
  }
}

function edge(ctx, { kind, a, b, count }, colors, focus, opacity) {
  const dx = b.sx - a.sx,
    dy = b.sy - a.sy
  const d = Math.sqrt(dx * dx + dy * dy)
  if (d <= a.r + b.r) return
  const active = focus === a || focus === b
  const arrow = kind === 'link'
  ctx.globalAlpha = active ? 0.95 : opacity * (focus ? 0.08 : arrow ? 0.53 : 0.28)
  ctx.lineWidth = active ? 2 : arrow && count > 1 ? 1.5 : 1
  ctx.strokeStyle = active && arrow ? colors.accent : colors[kind]
  ctx.beginPath()
  ctx.moveTo(a.sx, a.sy)
  ctx.lineTo(b.sx, b.sy)
  if (arrow && (active || b.r >= 4)) {
    const ux = dx / d,
      uy = dy / d
    const tx = b.sx - ux * (b.r + 2),
      ty = b.sy - uy * (b.r + 2)
    const length = Math.min(active ? 9 : 6, d - a.r - b.r - 2)
    if (length > 1) {
      ctx.moveTo(tx - ux * length - uy * length * 0.55, ty - uy * length + ux * length * 0.55)
      ctx.lineTo(tx, ty)
      ctx.lineTo(tx - ux * length + uy * length * 0.55, ty - uy * length - ux * length * 0.55)
    }
  }
  ctx.stroke()
}

function symbol(ctx, p, colors, focus) {
  const { sx: x, sy: y, r, kind } = p
  ctx.globalAlpha = !focus || focus === p || focus.neighbors.has(p) ? 1 : 0.29
  if (focus === p) {
    ctx.beginPath()
    ctx.arc(x, y, r + 5, 0, Math.PI * 2)
    ctx.strokeStyle = colors[kind]
    ctx.lineWidth = 2
    ctx.stroke()
  }
  ctx.beginPath()
  if (kind === 'book') ctx.rect(x - r * 0.8, y - r * 0.8, r * 1.6, r * 1.6)
  else if (kind === 'tag') {
    ctx.moveTo(x, y - r)
    ctx.lineTo(x + r, y)
    ctx.lineTo(x, y + r)
    ctx.lineTo(x - r, y)
    ctx.closePath()
  } else ctx.arc(x, y, r, 0, Math.PI * 2)
  ctx.fillStyle = colors[kind]
  ctx.fill()
  ctx.strokeStyle = colors.paper
  ctx.lineWidth = r < 4 ? 0.8 : 1.6
  ctx.stroke()
}

function labels(ctx, candidates, colors, focus, width, height) {
  const boxes = []
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  ctx.globalAlpha = 1
  for (const p of candidates) {
    // 优先显示选中节点、直接关联和枢纽，避免密集图谱的标签遮挡。
    if (boxes.length >= 72) break
    if (p !== focus && (p.r < 3 || (focus && !focus.neighbors.has(p)))) continue
    ctx.font = (focus === p ? '600 14' : '13') + 'px system-ui, sans-serif'
    p.label ??= p.title.length <= 12 ? p.title : Array.from(p.title).slice(0, 11).join('') + '…'
    const w = Math.min(width - 6, ctx.measureText(p.label).width + 8)
    const x = Math.max(w / 2, Math.min(width - w / 2, p.sx)),
      y = p.sy + p.r + 16 > height - 10 ? p.sy - p.r - 16 : p.sy + p.r + 16
    if (boxes.some((b) => Math.abs(b.x - x) < (w + b.w) / 2 + 4 && Math.abs(b.y - y) < 21)) continue
    if (
      focus !== p &&
      candidates.some((q) => p !== q && Math.abs(q.sx - x) < w / 2 + q.r && Math.abs(q.sy - y) < q.r + 10)
    )
      continue
    boxes.push({ x, y, w })
    ctx.fillStyle = colors.paper
    ctx.fillRect(x - w / 2, y - 9, w, 18)
    ctx.fillStyle = focus === p ? colors.accent : colors.text
    ctx.fillText(p.label, x, y)
  }
}

function draw(ctx, graph, view, colors, focus, width, height) {
  ctx.clearRect(0, 0, width, height)
  const visible = []
  for (const p of graph.points) {
    p.sx = p.x * view.k + view.x
    p.sy = p.y * view.k + view.y
    p.r = Math.max(2.5, Math.min(26, p.size * view.k))
    if (p.sx >= -p.r && p.sx <= width + p.r && p.sy >= -p.r && p.sy <= height + p.r) visible.push(p)
  }
  // 密集图谱中线条反复叠加会遮住节点，仅降低普通连线的透明度权重。
  const opacity = Math.min(1, Math.max(0.055, 200 / graph.lines.length))
  for (const line of graph.lines) {
    if (focus !== line.a && focus !== line.b) edge(ctx, line, colors, focus, opacity)
  }
  if (focus)
    for (const line of graph.lines) {
      if (focus === line.a || focus === line.b) edge(ctx, line, colors, focus, opacity)
    }
  for (const p of visible) if (p !== focus) symbol(ctx, p, colors, focus)
  if (focus && visible.includes(focus)) {
    symbol(ctx, focus, colors, focus)
    visible.splice(visible.indexOf(focus), 1)
    visible.unshift(focus)
  }
  labels(ctx, visible, colors, focus, width, height)
}

function pinch(points) {
  const [a, b] = points.values()
  return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2, d: Math.max(1, Math.hypot(a.x - b.x, a.y - b.y)) }
}

export function graphCanvas(canvas, { signal, onSelect, onOpen }) {
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('当前浏览器不支持绘制图谱，请使用下方关联列表')
  const controller = new AbortController()
  const events = { signal: controller.signal }
  const pointers = new Map()
  let graph = graphLayout({ nodes: [], edges: [] }),
    colors = palette(canvas),
    view = { x: 0, y: 0, k: 1 }
  let focus,
    hover,
    drag,
    lastTap,
    frame,
    resizeObserver,
    width = 0,
    height = 0
  let autoFit = true,
    steps = 0,
    dirty = true,
    previous = 0
  let dynamic = !window.matchMedia('(prefers-reduced-motion: reduce)').matches

  function schedule(redraw = true) {
    dirty = dirty || redraw
    if (frame != null || controller.signal.aborted || document.hidden || !width || !height) return
    frame = requestAnimationFrame(render)
  }
  function render(now) {
    frame = null
    if (document.hidden || controller.signal.aborted) return
    const moving = () => dynamic && steps > 0 && !pointers.size
    if (moving() && now - previous >= 32) {
      previous = now
      const movement = advance(graph, Math.min(1, steps / 32))
      if (--steps === 0 || movement < 0.06) steps = 0
      dirty = true
    }
    if (dirty) {
      if (autoFit) view = fitGraph(graph.points, width, height)
      draw(ctx, graph, view, colors, focus || hover, width, height)
      dirty = false
    }
    if (moving()) schedule(false)
  }
  function resize() {
    const w = canvas.clientWidth,
      h = canvas.clientHeight
    view.x += (w - width) / 2
    view.y += (h - height) / 2
    width = w
    height = h
    if (!width || !height) return
    const ratio = Math.min(window.devicePixelRatio || 1, 2, 4096 / Math.max(w, h))
    canvas.width = Math.round(w * ratio)
    canvas.height = Math.round(h * ratio)
    ctx.setTransform(canvas.width / w, 0, 0, canvas.height / h, 0, 0)
    schedule()
  }
  function select(id, center = false) {
    focus = graph.byId.get(id)
    if (focus && center) {
      const k = Math.max(view.k, 1)
      view = { k, x: width / 2 - k * focus.x, y: height / 2 - k * focus.y }
      autoFit = false
      steps = 0
    }
    schedule()
  }
  function zoom(factor, anchor = { x: width / 2, y: height / 2 }) {
    autoFit = false
    view = zoomAt(view, factor, anchor)
    schedule()
  }
  function position(e) {
    const box = canvas.getBoundingClientRect()
    return { x: e.clientX - box.left, y: e.clientY - box.top }
  }
  function hit(point, touch) {
    let best,
      distance = Infinity
    for (const p of graph.points) {
      const d = (p.sx - point.x) ** 2 + (p.sy - point.y) ** 2
      if (d < distance && d <= Math.max(p.r + 4, touch ? 21 : 9) ** 2) {
        best = p
        distance = d
      }
    }
    return best
  }
  function down(e) {
    if (e.button !== 0 || pointers.size >= 2) return
    canvas.setPointerCapture(e.pointerId)
    const point = position(e)
    pointers.set(e.pointerId, point)
    drag = pointers.size === 1 ? { start: point, p: hit(point, e.pointerType !== 'mouse'), moved: false } : null
    if (!drag) lastTap = null
  }
  function move(e) {
    const point = position(e),
      prev = pointers.get(e.pointerId)
    if (!prev) {
      if (pointers.size || e.pointerType !== 'mouse') return
      const p = hit(point, false)
      if (hover !== p) {
        hover = p
        canvas.style.cursor = p ? 'pointer' : ''
        schedule()
      }
      return
    }
    if (pointers.size === 2) {
      const from = pinch(pointers)
      pointers.set(e.pointerId, point)
      const to = pinch(pointers)
      zoom(to.d / from.d, from)
      view.x += to.x - from.x
      view.y += to.y - from.y
      return
    }
    if (drag && !drag.moved && Math.hypot(point.x - drag.start.x, point.y - drag.start.y) < 5) return
    if (drag) drag.moved = true
    autoFit = false
    const dx = point.x - prev.x,
      dy = point.y - prev.y
    pointers.set(e.pointerId, point)
    if (drag?.p) {
      drag.p.pinned = true
      drag.p.x += dx / view.k
      drag.p.y += dy / view.k
      steps = 35
    } else {
      view.x += dx
      view.y += dy
    }
    schedule()
  }
  function end(e) {
    if (!pointers.delete(e.pointerId)) return
    const click = e.type === 'pointerup' && drag && !drag.moved
    const p = drag?.p
    drag = null
    schedule()
    if (!click || !p) {
      lastTap = null
      return
    }
    const now = performance.now()
    const twice = lastTap?.p === p && now - lastTap.time < 400
    lastTap = twice ? null : { p, time: now }
    select(p.id)
    if (twice && p.kind === 'document') onOpen(p.id)
    else onSelect(p.id)
  }
  function release() {
    for (const id of pointers.keys()) if (canvas.hasPointerCapture(id)) canvas.releasePointerCapture(id)
    pointers.clear()
    drag = lastTap = hover = focus = null
    canvas.style.removeProperty('cursor')
  }
  function destroy() {
    if (controller.signal.aborted) return
    controller.abort()
    resizeObserver?.disconnect()
    theme.disconnect()
    cancelAnimationFrame(frame)
    release()
    graph = graphLayout({ nodes: [], edges: [] })
    canvas.width = canvas.height = 0
  }
  canvas.addEventListener('pointerdown', down, events)
  canvas.addEventListener('pointermove', move, events)
  for (const name of ['pointerup', 'pointercancel', 'lostpointercapture']) canvas.addEventListener(name, end, events)
  canvas.addEventListener(
    'pointerleave',
    () => {
      hover = null
      canvas.style.removeProperty('cursor')
      schedule()
    },
    events,
  )
  canvas.addEventListener(
    'wheel',
    (e) => {
      e.preventDefault()
      zoom(e.deltaY > 0 ? 0.85 : 1 / 0.85, position(e))
    },
    { ...events, passive: false },
  )
  document.addEventListener(
    'visibilitychange',
    () => {
      if (document.hidden) {
        cancelAnimationFrame(frame)
        frame = null
      } else schedule()
    },
    events,
  )
  const theme = new MutationObserver(() => {
    colors = palette(canvas)
    schedule()
  })
  theme.observe(document.body, { attributes: true, attributeFilter: ['class'] })
  if (window.ResizeObserver) {
    resizeObserver = new ResizeObserver(resize)
    resizeObserver.observe(canvas)
  }
  window.addEventListener('resize', resize, events)
  signal.addEventListener('abort', destroy, { ...events, once: true })
  if (signal.aborted) destroy()
  else resize()
  return {
    setData(data) {
      if (controller.signal.aborted) return
      release()
      graph = graphLayout(data)
      autoFit = true
      steps = graph.points.length > 1 ? 80 : 0
      schedule()
    },
    select,
    zoom,
    fit() {
      autoFit = true
      schedule()
    },
    dynamic(enabled) {
      dynamic = enabled
      if (dynamic) steps = 60
      schedule()
    },
    destroy,
  }
}

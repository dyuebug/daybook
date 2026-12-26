// 只读取接口元数据。局部图谱的根节点由调用方传入，界面选中不会重建布局。
export function graphLayout({ nodes, edges }) {
  const points = nodes.map((n) => ({
    ...n,
    x: 0,
    y: 0,
    vx: 0,
    vy: 0,
    pinned: false,
    neighbors: new Set(),
    size: (n.kind === 'book' ? 11 : 8) + Math.min(10, Math.log2(1 + (n.degree || 0)) * 1.8),
  }))
  const byId = new Map(points.map((n) => [n.id, n]))
  const lines = []
  for (const e of edges) {
    const a = byId.get(e.source),
      b = byId.get(e.target)
    if (!a || !b || a === b) continue
    a.neighbors.add(b)
    b.neighbors.add(a)
    lines.push({ kind: e.kind, count: e.count, a, b })
  }
  // 静态布局也可直接使用。按连通分量广度优先放入等密度螺旋，让中心优先容纳枢纽。
  const queue = [],
    seen = new Set()
  points.sort((a, b) => b.neighbors.size - a.neighbors.size)
  function enqueue(p) {
    if (seen.has(p)) return
    seen.add(p)
    queue.push(p)
  }
  let i = 0
  for (const root of points) {
    enqueue(root)
    while (i < queue.length) {
      const p = queue[i],
        r = 56 * Math.sqrt(i),
        angle = i * 2.39996323
      p.x = Math.cos(angle) * r * 1.25
      p.y = Math.sin(angle) * r
      for (const other of p.neighbors) enqueue(other)
      i++
    }
  }
  return { points, lines, byId }
}

const cellSize = 126
function separate(p, q) {
  const dx = p.x - q.x,
    dy = p.y - q.y
  const distance2 = dx * dx + dy * dy
  if (distance2 >= cellSize * cellSize) return
  const d = Math.sqrt(distance2)
  const push = (cellSize - d) * 0.042 + Math.max(0, p.size + q.size + 14 - d) * 0.35
  const x = d ? (dx / d) * push : push,
    y = d ? (dy / d) * push : 0
  p.vx += x
  p.vy += y
  q.vx -= x
  q.vy -= y
}

// 网格只保留本轮已访问的点，避免重复计算相邻点间的排斥力。
export function advance({ points, lines }, cooling) {
  const cells = new Map()
  for (const p of points) {
    const x = Math.floor(p.x / cellSize),
      y = Math.floor(p.y / cellSize)
    const key = x + y * 65536
    for (let i = -1; i <= 1; i++)
      for (let j = -1; j <= 1; j++) {
        const group = cells.get(key + i + j * 65536)
        if (group) for (const q of group) separate(p, q)
      }
    if (!cells.has(key)) cells.set(key, [])
    cells.get(key).push(p)
  }
  for (const { a, b, kind } of lines) {
    const dx = a.x - b.x,
      dy = a.y - b.y
    const d = Math.sqrt(dx * dx + dy * dy)
    const hub = Math.sqrt(Math.max(a.neighbors.size, b.neighbors.size))
    const strength = kind === 'link' ? 0.039 : 0.017
    const pull = (Math.max(0, d - 86 - 12 * hub) * strength) / Math.max(d, 1)
    a.vx -= dx * pull
    a.vy -= dy * pull
    b.vx += dx * pull
    b.vy += dy * pull
  }
  let movement = 0
  for (const p of points) {
    if (p.pinned) {
      p.vx = p.vy = 0
      continue
    }
    p.vx = (p.vx - p.x * 0.002) * 0.68
    p.vy = (p.vy - p.y * 0.002) * 0.68
    const speed = Math.sqrt(p.vx * p.vx + p.vy * p.vy)
    const step = Math.min(1, 14 / Math.max(1, speed)) * cooling
    p.x += step * p.vx
    p.y += step * p.vy
    movement = Math.max(movement, step * speed)
  }
  return movement
}

export function fitGraph(points, width, height) {
  if (!points.length) return { x: width / 2, y: height / 2, k: 1 }
  let x0 = Infinity,
    x1 = -Infinity,
    y0 = Infinity,
    y1 = -Infinity
  for (const p of points) {
    x0 = Math.min(x0, p.x - p.size)
    x1 = Math.max(x1, p.x + p.size)
    y0 = Math.min(y0, p.y - p.size)
    y1 = Math.max(y1, p.y + p.size)
  }
  const k = Math.max(0.001, Math.min(1.55, (width * 0.81) / (x1 - x0), (height * 0.78) / (y1 - y0)))
  return { x: (width - (x1 + x0) * k) / 2, y: (height - (y1 + y0) * k) / 2 - 10, k }
}

export function zoomAt(view, factor, anchor) {
  const k = Math.max(0.018, Math.min(5, view.k * factor))
  const x = anchor.x - ((anchor.x - view.x) * k) / view.k
  const y = anchor.y - ((anchor.y - view.y) * k) / view.k
  return { x, y, k }
}

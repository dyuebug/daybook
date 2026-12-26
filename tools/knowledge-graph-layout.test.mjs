import test from 'node:test'
import assert from 'node:assert/strict'
import { graphLayout, advance, fitGraph, zoomAt } from '../frontend/pages/knowledge/graph-layout.js'

function graph(size, count) {
  const nodes = Array.from({ length: size }, (_, i) => ({
    id: String(i),
    title: '文档' + i,
    kind: i ? 'document' : 'book',
    degree: i ? 3 : size - 1,
  }))
  const edges = Array.from({ length: count }, (_, i) => ({
    source: String(i % size),
    target: String((i + Math.floor(i / size) + 1) % size),
    kind: i % size ? 'link' : 'book',
    count: 1,
  }))
  return { nodes, edges }
}

test('仅绘制已返回节点之间的真实边，保留方向和次数，不改动原始数据', () => {
  const input = graph(5, 0)
  input.edges = [
    { source: '1', target: '2', kind: 'link', count: 3 },
    { source: '2', target: '1', kind: 'link', count: 2 },
    { source: '1', target: 'missing', kind: 'link', count: 1 },
  ]
  const { lines, byId } = graphLayout(input)
  assert.equal(lines.length, 2)
  assert.equal(lines[0].a, byId.get('1'))
  assert.equal(lines[1].b, byId.get('1'))
  assert.equal(lines[0].count, 3)
  assert.equal(byId.get('1').neighbors.size, 1)
  assert.equal(byId.get('0').neighbors.size, 0)
  assert.equal(input.nodes[0].x, undefined)
})

test('缩放后鼠标或两指中点对应同一世界坐标，限制过度放大', () => {
  const a = { x: 17, y: -13, k: 0.32 },
    cursor = { x: 139, y: 212 }
  for (const factor of [0.001, 0.5, 2, 1000]) {
    const b = zoomAt(a, factor, cursor)
    assert.ok(b.k > 0 && b.k <= 5)
    for (const key of ['x', 'y']) {
      const before = (cursor[key] - a[key]) / a.k
      const after = (cursor[key] - b[key]) / b.k
      assert.ok(Math.abs(before - after) < 1e-8)
    }
  }
})

test('空图、单节点、窄屏及上限数据在动态布局后仍可完整居中，拖动固定点不漂移', () => {
  for (const [size, edges] of [
    [0, 0],
    [1, 0],
    [12, 24],
    [120, 960],
    [500, 4000],
  ]) {
    const data = graph(size, edges)
    const start = performance.now()
    const layout = graphLayout(data)
    if (size) Object.assign(layout.points[0], { x: 38, y: -24, pinned: true })
    for (let i = 80; i > 0; i--) assert.ok(Number.isFinite(advance(layout, Math.min(1, i / 32))))
    const duration = performance.now() - start
    if (size) {
      assert.equal(layout.points[0].x, 38)
      assert.equal(layout.points[0].y, -24)
    }
    assert.equal(layout.lines.length, edges)
    for (const [w, h] of [
      [278, 330],
      [900, 550],
    ]) {
      const view = fitGraph(layout.points, w, h)
      assert.ok(view.k > 0)
      for (const p of layout.points) {
        const x = view.x + view.k * p.x,
          y = view.y + view.k * p.y
        assert.ok(x >= 0 && x <= w && y >= 0 && y <= h)
      }
    }
    if (size > 1)
      console.log('隔离布局测试', size, '个节点', edges, '条边，初始化和 80 步耗时', duration.toFixed(2), 'ms')
  }
})

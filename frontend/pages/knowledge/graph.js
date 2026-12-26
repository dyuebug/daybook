import { esc } from '../../shared/ui.js'
import { query, preference, remember } from './tree.js'
import { chooseDocument, chooseFolder } from './relation-picker.js'
import { graphCanvas } from './graph-canvas.js'

const kinds = { book: '知识库', document: '文档', tag: '标签', folder: '目录', global: '全局' }
const options = (list) => list.map((item) => `<option value="${esc(item.id)}">${esc(item.name)}</option>`).join('')

function layout(books, tags) {
  return `<div class="kb-graph">
    <div class="kb-g-actions">
      <button data-g="global">全局</button><button data-g="doc">选择文档</button><button data-g="folder">选择目录</button>
      <select aria-label="知识库筛选" data-g="book"><option value="">全部知识库</option>${options(books)}</select>
      <select aria-label="标签筛选" data-g="tag"><option value="">全部标签</option>${options(tags)}</select>
      <label>深度<select data-g="depth">${[1, 2, 3, 4].map((n) => '<option>' + n + '</option>').join('')}</select></label>
      <label>上限<select data-g="limit"><option>50</option><option selected>120</option><option>250</option><option>500</option></select></label>
      <label title="排除与其他可见文档没有有效引用关系的文档"><input type="checkbox" data-g="hide">隐藏孤立</label>
      <label><input type="checkbox" data-g="dynamic">动态布局</label>
    </div>
    <div class="kb-g-meta"><strong data-g="scope"></strong><span role="status"></span>
      <button data-g="retry" hidden>重试</button><button data-kb="stats">知识统计 →</button></div>
    <div class="kb-g-grid">
      <div class="kb-g-stage">
        <canvas class="kb-graph-canvas" aria-label="关系图，可通过下方节点列表访问"></canvas>
        <div class="kb-g-key">${['document', 'book', 'tag'].map((k) => `<span class="kb-g-dot" data-kind="${k}">${kinds[k]}</span>`).join('')}</div>
        <div class="kb-g-zoom"><button data-g="minus" aria-label="缩小">−</button><button data-g="plus" aria-label="放大">＋</button>
          <button data-g="fit">适应视口</button><button data-g="center">居中</button></div>
      </div>
      <aside aria-label="节点与关联文档">
        <input type="search" data-g="search" placeholder="搜索图中节点" aria-label="搜索图中节点">
        <article aria-live="polite"></article>
        <nav aria-label="节点列表"></nav>
      </aside>
    </div>
    <small>箭头表示引用方向。拖动空白区域平移，滚轮或双指缩放，双击文档打开。节点大小反映当前图中的关联数。</small>
  </div>`
}

export async function graphPage(ctx) {
  const { root, request, signal, visit, mode, id, overlay } = ctx
  const [books, tags, home, folder] = await Promise.all([
    request('books'),
    request('tags'),
    !mode ? request('home') : null,
    mode === 'folder' ? request(query('node', { id })) : null,
  ])
  if (signal.aborted) return
  const content = root.querySelector('.kb-content')
  content.innerHTML = layout(books, tags)
  const panel = content.firstElementChild
  const get = (k) => panel.querySelector('[data-g=' + k + ']')
  const info = panel.querySelector('article'),
    list = panel.querySelector('nav'),
    status = panel.querySelector('[role=status]')
  const recent = home?.recent[0] || home?.edited[0]
  let anchor =
    mode === 'document' || mode === 'folder'
      ? { kind: mode, id, title: folder?.title }
      : recent
        ? { kind: 'document', ...recent }
        : null
  if (mode === 'book' || mode === 'tag') get(mode).value = id
  let nodes = new Map(),
    edges = [],
    active,
    seq = 0
  const open = (key) => {
    const n = nodes.get(key)
    if (n?.kind === 'document') visit(n.bookId + '/' + n.id)
    if (n?.kind === 'book') visit(n.id)
  }
  const canvas = panel.querySelector('canvas')
  const plot = canvas.getContext('2d')
    ? graphCanvas(canvas, { signal, onSelect: (key) => select(key), onOpen: open })
    : null
  if (!plot) panel.querySelector('.kb-g-stage').hidden = true
  const dynamic = get('dynamic')
  dynamic.checked = !matchMedia('(prefers-reduced-motion: reduce)').matches && preference('graphMotion', true)
  plot?.dynamic(dynamic.checked)

  function renderList() {
    const term = get('search').value.trim().toLowerCase()
    const items = [...nodes.values()].filter((n) => n.title.toLowerCase().includes(term))
    list.innerHTML =
      items
        .map(
          (
            n,
          ) => `<button class="kb-g-dot" data-node="${esc(n.id)}" data-kind="${n.kind}" aria-pressed="${n.id === active}">
      <span>${esc(n.title)}<small>${esc(n.book || kinds[n.kind])}</small></span><small>${n.degree}</small></button>`,
        )
        .join('') || '没有匹配的节点'
  }
  function select(key, center = false) {
    const n = nodes.get(key)
    active = n?.id
    plot?.select(active, center)
    get('center').disabled = !n
    for (const row of list.children) row.setAttribute('aria-pressed', String(row.dataset.node === active))
    if (!n) {
      info.textContent = nodes.size ? '选择节点，查看关联与引用。' : ''
      return
    }
    const related = []
    for (const e of edges) {
      const out = e.source === key
      if (!out && e.target !== key) continue
      const target = nodes.get(out ? e.target : e.source)
      const label =
        e.kind === 'book'
          ? out
            ? '所属库'
            : '收录'
          : e.kind === 'tag'
            ? out
              ? '标签'
              : '标记'
            : out
              ? '引用'
              : '反向引用'
      related.push(
        `<button data-node="${esc(target.id)}"><small>${label}${e.count > 1 ? ' × ' + e.count : ''}</small>${esc(target.title)}</button>`,
      )
    }
    info.innerHTML = `<small>${esc(n.book || kinds[n.kind])} · ${n.degree} 条可见关系</small><h3>${esc(n.title)}</h3>
      ${n.kind === 'tag' ? '' : `<button data-g="open" class="primary">打开${kinds[n.kind]}</button>`}
      <button data-g="focus">以此为范围</button>
      <div>${related.join('') || '图内暂无关联'}</div>`
    info.scrollTop = 0
  }
  async function load() {
    const ticket = ++seq
    const bookId = get('book').value,
      tagId = get('tag').value
    const scope = anchor?.kind || (tagId ? 'tag' : bookId ? 'book' : 'global')
    const key = anchor?.id || tagId || bookId
    get('depth').parentElement.hidden = scope !== 'document'
    get('retry').hidden = true
    get('global').setAttribute('aria-pressed', String(scope === 'global'))
    get('scope').textContent = kinds[scope]
    status.textContent = '正在加载关系…'
    nodes.clear()
    edges = []
    plot?.setData({ nodes: [], edges })
    select()
    list.replaceChildren()
    try {
      const data = await request(
        query('graph', {
          scope,
          id: key,
          bookId,
          tagId,
          limit: get('limit').value,
          depth: get('depth').value,
          hideIsolated: get('hide').checked ? '1' : '0',
        }),
      )
      if (signal.aborted || ticket !== seq) return
      nodes = new Map(data.nodes.map((n) => [n.id, n]))
      edges = data.edges
      plot?.setData(data)
      const name = anchor?.title || nodes.get(key)?.title
      get('scope').textContent = kinds[scope] + (name ? ' · ' + name : '')
      status.textContent = nodes.size
        ? `${nodes.size} 个节点 · ${edges.length} 条关系` +
          (data.truncated ? ' · 仅显示部分结果，请缩小范围或提高上限' : '')
        : '当前范围没有节点，可调整筛选条件'
      renderList()
      select(nodes.has(key) ? key : undefined)
    } catch (e) {
      if (signal.aborted || ticket !== seq) return
      status.textContent = e.message
      get('retry').hidden = false
    }
  }
  function focus(n) {
    get('book').value = get('tag').value = get('search').value = ''
    anchor = null
    if (n?.kind === 'document' || n?.kind === 'folder') anchor = n
    else if (n) get(n.kind).value = n.id
    load()
  }
  get('search').oninput = renderList
  get('search').onkeydown = (e) => {
    if (e.key === 'Enter' && !e.isComposing && list.firstElementChild) select(list.firstElementChild.dataset.node, true)
  }
  panel.onchange = (e) => {
    if (e.target === dynamic) {
      remember('graphMotion', dynamic.checked)
      plot?.dynamic(dynamic.checked)
    } else if (e.target !== get('search')) load()
  }
  panel.onclick = (e) => {
    const b = e.target.closest('button')
    if (!b) return
    if (b.dataset.node) return select(b.dataset.node, true)
    switch (b.dataset.g) {
      case 'doc':
        return chooseDocument(ctx, '选择中心文档', (d) => overlay.close(false, () => focus({ ...d, kind: 'document' })))
      case 'folder':
        return chooseFolder(ctx, books, focus)
      case 'global':
        return focus()
      case 'focus':
        return focus(nodes.get(active))
      case 'open':
        return open(active)
      case 'minus':
        return plot?.zoom(0.8)
      case 'plus':
        return plot?.zoom(1.25)
      case 'fit':
        return plot?.fit()
      case 'center':
        return plot?.select(active, true)
      case 'retry':
        return load()
    }
  }
  await load()
}

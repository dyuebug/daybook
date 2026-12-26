import { esc, icon } from '../../shared/ui.js'

export function preference(key, fallback) {
  try {
    return JSON.parse(localStorage.getItem('daybook.kb.' + key)) ?? fallback
  } catch {
    return fallback
  }
}

export function remember(key, value) {
  try {
    localStorage.setItem('daybook.kb.' + key, JSON.stringify(value))
  } catch {
    /* 隐私模式仍可使用当前会话。 */
  }
}

export const ref = ({ id, revision }) => ({ id, revision })
export const query = (path, params) => path + '?' + new URLSearchParams(params)
export const button = (action, glyph, label, id = '', text = false, cls = '') =>
  `<button type="button" class="${cls}" data-kb="${action}" data-id="${esc(id)}"
    title="${esc(label)}" aria-label="${esc(label)}">${icon(glyph, 17)}${text ? esc(label) : ''}</button>`

// 按库缓存已读取的同级列表。每个列表保留读取时的树版本，避免用新版本提交旧顺序。
export class Directory {
  constructor(bookId, request) {
    this.bookId = bookId
    this.request = request
    const saved = preference('expanded.' + bookId, [])
    this.expanded = new Set(Array.isArray(saved) ? saved : [])
    this.levels = new Map()
    this.nodes = new Map()
    this.pending = new Map()
  }

  persist() {
    remember('expanded.' + this.bookId, [...this.expanded])
  }

  contains(id, node) {
    const seen = new Set()
    while (node && !seen.has(node.id)) {
      seen.add(node.id)
      if (node.id === id) return true
      node = this.nodes.get(node.parentId)
    }
    return false
  }

  async branch(parentId, path = []) {
    if (path.includes(parentId) || path.length > 64) throw new Error('目录层级异常，请检查知识库')
    if (!this.pending.has(parentId)) {
      this.pending.set(
        parentId,
        this.request(query('tree', { bookId: this.bookId, parentId })).finally(() => this.pending.delete(parentId)),
      )
    }
    const level = await this.pending.get(parentId)
    this.levels.set(parentId, level)
    for (const node of level.nodes) this.nodes.set(node.id, node)
    for (const node of level.nodes) {
      if (node.kind === 'folder' && node.hasChildren && this.expanded.has(node.id))
        await this.branch(node.id, [...path, parentId])
    }
  }

  // 新设备、深链接或其他端移动过文档时，通过节点 ID 补全路径。
  async reveal(node) {
    let id = node.parentId
    const path = []
    while (id) {
      if (path.includes(id) || path.length >= 64) throw new Error('目录层级异常，请刷新')
      path.push(id)
      const parent = this.nodes.get(id) || (await this.request(query('node', { id })))
      if (parent.bookId !== this.bookId) throw new Error('文档位置已改变，请刷新')
      id = parent.parentId
    }
    for (const parentId of path.reverse()) {
      this.expanded.add(parentId)
      if (!this.levels.has(parentId)) await this.branch(parentId)
    }
    this.persist()
  }

  async toggle(id) {
    if (this.expanded.has(id)) this.expanded.delete(id)
    else {
      if (!this.levels.has(id)) await this.branch(id)
      this.expanded.add(id)
    }
    this.persist()
  }

  visibleRows() {
    const rows = []
    const seen = new Set()
    const walk = (parentId, depth) => {
      const nodes = this.levels.get(parentId)?.nodes || []
      if (parentId && !nodes.length) rows.push({ parentId, depth })
      nodes.forEach((n, index) => {
        if (seen.has(n.id) || depth > 64) throw new Error('目录层级异常，请检查知识库')
        seen.add(n.id)
        const open = n.kind === 'folder' && this.expanded.has(n.id)
        rows.push({ n, index, depth, open, count: nodes.length })
        if (open) walk(n.id, depth + 1)
      })
    }
    walk('', 0)
    return rows
  }

  rowHTML({ n, parentId, index, depth, open, count }, active, draggable) {
    if (!n)
      return `<div class="kb-empty-branch" role="presentation" style="--indent:${Math.min(7, depth) * 13}px">
        <span>空目录</span>${button('new-doc', 'file-plus', '在此新建文档', parentId)}
      </div>`
    const folder = n.kind === 'folder'
    const title = esc(n.title)
    const id = esc(n.id)
    return `<div class="kb-node" data-id="${id}" data-kind="${n.kind}" draggable="${draggable}"
        style="--indent:${Math.min(7, depth) * 13}px" aria-level="${depth + 1}" role="treeitem"
        aria-label="${title}" aria-posinset="${index + 1}" aria-setsize="${count}"
        ${folder ? 'aria-expanded="' + open + '"' : ''} ${n.id === active ? 'aria-current="page"' : ''}>
        <button type="button" data-kb="select" data-id="${id}" title="${title}" aria-label="${title}" tabindex="-1"
          ${folder ? 'aria-expanded="' + open + '"' : ''}>
          ${folder ? icon(open ? 'chevron-down' : 'chevron-right', 14) : '<i></i>'}
          ${icon(folder ? (open ? 'folder-open' : 'folder') : 'file-text', 16)}
          <span>${title}</span>
        </button>
        <button type="button" data-kb="more" data-id="${id}" title="更多操作" aria-label="更多操作 · ${title}" tabindex="-1" aria-haspopup="dialog">${icon('ellipsis', 17)}</button>
      </div>`
  }

  destination(source, target, position) {
    if (position === 'inside') return { parentId: target?.id || '', beforeId: '' }
    const { parentId, id } = target
    const peers = this.levels.get(parentId).nodes.filter((n) => n.id !== source.id)
    const next = peers[peers.findIndex((n) => n.id === id) + 1]
    return { parentId, beforeId: position === 'before' ? id : next?.id || '' }
  }

  async move(node, { bookId = this.bookId, parentId, beforeId }, level) {
    if (this.contains(node.id, this.nodes.get(parentId))) throw new Error('不能将目录移入自身或其子目录')
    if (bookId === this.bookId && node.parentId === parentId) {
      const { nodes, treeRevision } = level || this.levels.get(parentId)
      const ids = nodes.map((n) => n.id).filter((id) => id !== node.id)
      const index = beforeId ? ids.indexOf(beforeId) : ids.length
      if (index < 0 || ids.length !== nodes.length - 1) throw new Error('目录已变更，请刷新后重试')
      ids.splice(index, 0, node.id)
      if (ids.every((id, i) => id === nodes[i].id)) return
      return this.request('nodes/reorder', { bookId, parentId, treeRevision, ids })
    }
    return this.request('nodes/move', { ...ref(node), bookId, parentId, beforeId })
  }
}

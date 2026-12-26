import { esc, icon } from '../../shared/ui.js'
import { button, query } from './tree.js'

export function form(title, content, submit = '确定', danger = false) {
  return `<form>
    <div class="kb-heading"><h2>${esc(title)}</h2>${button('cancel', 'x', '关闭')}</div>
    ${content}
    <output role="alert"></output>
    <div class="actions"><button type="button" class="line" data-kb="cancel">取消</button>
    <button type="submit" class="primary ${danger ? 'kb-danger' : ''}">${submit}</button></div>
  </form>`
}

export function bookForm(book) {
  const icons = {
    'book-open': '书本',
    'notebook-pen': '笔记',
    leaf: '叶子',
    mountain: '山峰',
    brain: '思考',
    target: '目标',
  }
  const symbol = book?.icon || 'book-open'
  if (!Object.hasOwn(icons, symbol)) icons[symbol] = '当前图标'
  const options = Object.entries(icons)
    .map(
      ([key, label]) =>
        `<label title="${label}"><input type="radio" name="icon" aria-label="${label}" value="${esc(key)}" ${key === symbol ? 'checked' : ''}>${icon(esc(key))}</label>`,
    )
    .join('')
  return form(
    book ? '编辑知识库' : '新建知识库',
    `<label>名称<input autofocus name="name" required maxlength="200" placeholder="为知识库命名" value="${esc(book?.name)}"></label>
    <label>简介<textarea name="description" maxlength="2000" rows="3" placeholder="记录这个知识库的用途（选填）">${esc(book?.description)}</textarea></label>
    <div class="kb-look"><div>图标<div class="kb-icons">${options}</div></div>
    <label>颜色<input type="color" name="color" value="${esc(book?.color || '#12654e')}"></label></div>`,
    book ? '保存' : '创建',
  )
}

export function nodeForm(title, name, parent, hint) {
  return form(
    title,
    `${parent ? '<small>创建在 · ' + esc(parent) + '</small>' : ''}${hint ? '<small>' + esc(hint) + '</small>' : ''}
    <label>标题<input autofocus name="title" required maxlength="200" value="${esc(name)}" placeholder="请输入标题"></label>`,
    name ? '保存' : '创建',
  )
}

export function nodeMenu(node) {
  const action = (key, glyph, label) => button(key, glyph, label, node.id, true)
  return `<div class="kb-context" role="group" aria-label="节点操作"><small title="${esc(node.title)}">${esc(node.title)}</small>
    ${node.kind === 'folder' ? action('new-doc', 'file-plus', '新建文档') + action('new-folder', 'folder-plus', '新建子目录') : ''}
    ${action('rename', 'pencil-line', '重命名')}${action('move', 'folder-input', '移动到…')}
    ${action('copy-node', 'copy', '创建副本')}
    ${action('graph-node', 'link-2', '知识图谱')}
    ${node.kind === 'document' ? `<button type="button" data-kb="favorite-node" data-id="${esc(node.id)}" disabled>正在读取收藏…</button>` : ''}
    ${action('up', 'chevron-up', '上移')}${action('down', 'chevron-down', '下移')}
    ${action('delete-node', 'trash-2', '移到回收站')}
    <output role="alert"></output>
    </div>`
}

// 逐层选择目标，切换位置时丢弃前一次尚未完成的请求。
export async function movePicker(dialog, books, node, request, onMove, failure, restoring = false) {
  const options = books.map(
    (b) => `<option value="${esc(b.id)}" ${b.id === node.bookId ? 'selected' : ''}>${esc(b.name)}</option>`,
  )
  dialog.innerHTML = form(
    restoring ? '恢复到' : '移动到',
    `<small>${restoring ? '恢复' : '移动'}「${esc(node.title)}」${node.kind === 'folder' ? (restoring ? '及同批下级内容' : '及全部下级内容') : ''}${restoring ? '，重名时自动添加恢复后缀。' : ''}</small>
    <label>目标知识库<select name="bookId">${options.join('')}</select></label>
    <div class="kb-path"></div><div class="kb-dest"></div>
    <label ${restoring ? 'hidden' : ''}>插入位置<select name="beforeId"></select></label>`,
    restoring ? '确认恢复' : '确认移动',
  )
  const target = dialog.querySelector('form')
  const { bookId, beforeId } = target.elements
  const save = target.querySelector('[type=submit]')
  const dest = target.querySelector('.kb-dest')
  const path = target.querySelector('.kb-path')
  let stack = [],
    version = 0,
    level
  async function load() {
    const id = ++version
    level = null
    save.disabled = true
    beforeId.disabled = true
    beforeId.replaceChildren()
    const location = stack.length ? stack.map((n) => n.title).join(' / ') : '根目录'
    path.title = location
    path.innerHTML =
      (stack.length ? button('parent', 'arrow-left', '返回上一级') : icon('folder', 16)) +
      '<b>' +
      esc(location) +
      '</b>'
    dest.textContent = '正在读取目录…'
    try {
      const result = await request(query('tree', { bookId: bookId.value, parentId: stack.at(-1)?.id || '' }))
      if (version !== id || !target.isConnected) return
      level = result
      const peers = level.nodes.filter((n) => n.id !== node.id)
      dest.innerHTML =
        peers
          .filter((n) => n.kind === 'folder')
          .map(
            (n) =>
              `<button type="button" data-folder="${esc(n.id)}">${icon('folder', 16)}<span>${esc(n.title)}</span>${icon('chevron-right', 15)}</button>`,
          )
          .join('') || '<small>没有可进入的子目录</small>'
      beforeId.add(new Option('放在末尾', ''))
      for (const n of peers) beforeId.add(new Option('排在「' + n.title + '」之前', n.id))
      beforeId.disabled = false
      save.disabled = false
    } catch (e) {
      if (version !== id || !target.isConnected) return
      if (e.message === 'PAIR') return failure(e)
      dest.innerHTML = '<small>读取失败</small>' + button('retry-level', 'refresh-cw', '重试', '', true)
    }
  }
  bookId.onchange = () => {
    stack = []
    load()
  }
  bookId.focus()
  target.onclick = (e) => {
    const btn = e.target.closest('button')
    if (!btn) return
    if (btn.dataset.folder) stack.push(level.nodes.find((n) => n.id === btn.dataset.folder))
    else if (btn.dataset.kb === 'parent') stack.pop()
    else if (btn.dataset.kb !== 'retry-level') return
    e.stopPropagation()
    load()
  }
  target.onsubmit = (e) => {
    e.preventDefault()
    e.stopPropagation()
    if (level)
      onMove(
        {
          bookId: bookId.value,
          parentId: stack.at(-1)?.id || '',
          beforeId: beforeId.value,
          ancestors: stack.map((n) => n.id),
        },
        level,
      )
  }
  await load()
}

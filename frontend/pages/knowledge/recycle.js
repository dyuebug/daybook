import { esc, icon } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { query, button } from './tree.js'
import { form, movePicker } from './forms.js'

const kinds = { book: '知识库', folder: '目录', document: '文档', note: '快速笔记' }
const action = (key, label) => `<button type="button" data-bin="${key}">${label}</button>`
const movable = (item) => item.kind === 'folder' || item.kind === 'document'
const ref = ({ kind, id, revision, deletedAt }) => ({ kind, id, revision, deletedAt })
const path = (item) => [item.book, item.path].filter(Boolean).join(' / ')

function row(item, index) {
  const { kind, name, deletedAt, inherited, blocked } = item
  const hint = inherited
    ? '随上级删除，可单独恢复到其他位置'
    : blocked
      ? '请先恢复所属库或上级目录，也可指定其他位置'
      : ''
  const location = kind === 'book' ? '' : `<small>原位置 · ${esc(path(item))}</small>`
  return `<li data-entry="${index}">
    <label><input type="checkbox" aria-label="选择${esc(name)}"></label>
    <div class="kb-bin-info">
      <div><span>${kinds[kind]}</span><time>${esc(new Date(deletedAt).toLocaleString('zh-CN'))}</time></div>
      <strong>${esc(name)}</strong>${location}${hint ? '<small>' + hint + '</small>' : ''}
    </div>
    <div class="kb-bin-buttons" role="group" aria-label="${esc(name)} 的回收站操作">
      ${action('view', '查看')}
      ${blocked ? '' : action('restore', '恢复')}
      ${movable(item) ? action('choose', '恢复到…') : ''}
      ${inherited ? '' : action('purge', '永久删除')}
    </div>
  </li>`
}

export async function recycle({ root, request, overlay, signal, problem }) {
  const panel = document.createElement('div')
  panel.className = 'kb-recycle'
  root.querySelector('.kb-content').replaceChildren(panel)
  const choices = Object.entries(kinds)
    .map(([key, label]) => `<option value="${key}">${label}</option>`)
    .join('')
  panel.innerHTML = `<div class="kb-bin-head"><h2>回收站</h2>${action('empty', '清空回收站')}</div>
    <small>删除的内容长期保留，不会自动清空。恢复遇到同名时自动添加后缀。</small>
    <div class="kb-bin-search">
      <input type="search" placeholder="搜索名称、路径或正文" aria-label="搜索回收站" maxlength="200">
      <select aria-label="内容类型"><option value="">全部类型</option>${choices}</select>
    </div>
    <div class="kb-bin-path" hidden>${action('up', icon('arrow-left', 16) + '上一级')}<bdi></bdi></div>
    <div class="kb-bin-bulk">
      <label><input type="checkbox" data-select>全选已加载项</label><small aria-live="polite"></small>
      ${action('restore', '批量恢复')}${action('choose', '恢复到…')}${action('purge', '永久删除')}
    </div>
    <ul></ul><div role="status"></div>`
  const find = (sel) => panel.querySelector(sel)
  const { dialog } = overlay
  const search = find('[type=search]')
  const filter = find('select')
  const list = find('ul')
  const status = find('[role=status]')
  const bulk = find('.kb-bin-bulk')
  const all = find('[data-select]')
  const trail = []
  let items = [],
    generation = 0,
    timer,
    busy = false
  const valid = () => !signal.aborted && panel.isConnected
  const selected = () =>
    Array.from(list.querySelectorAll('input:checked'), (c) => items[+c.closest('li').dataset.entry])
  function sync() {
    const set = selected()
    all.checked = !!items.length && set.length === items.length
    all.indeterminate = !!set.length && !all.checked
    all.disabled = items.length > 500
    bulk.querySelector('small').textContent = '已选 ' + set.length
    for (const b of bulk.querySelectorAll('button')) {
      const inherited = set.some((i) => i.inherited)
      b.hidden = !set.length || (b.dataset.bin === 'choose' ? !set.every(movable) : inherited)
      b.disabled = set.length > 500
    }
    if (set.length > 500) bulk.querySelector('small').textContent = '最多批量操作 500 项'
  }
  async function load(more = false) {
    clearTimeout(timer)
    const seq = ++generation
    const current = trail.at(-1)
    const target = current ? { bookId: current.bookId, parentId: current.kind === 'book' ? '' : current.id } : {}
    find('.kb-bin-path').hidden = !current
    find('bdi').textContent = trail.map((t) => t.name).join(' / ')
    find('[data-bin=empty]').hidden = !!current
    if (!more) {
      items = []
      list.replaceChildren()
      bulk.hidden = true
    }
    status.textContent = '正在读取回收站…'
    try {
      const page = await request(
        query('recycle', { ...target, q: search.value.trim(), kind: filter.value, offset: items.length }),
      )
      if (seq !== generation || !valid()) return
      for (const item of page.items) {
        if (items.some((i) => i.kind === item.kind && i.id === item.id)) continue
        list.insertAdjacentHTML('beforeend', row(item, items.length))
        items.push(item)
      }
      bulk.hidden = !items.length
      sync()
      status.innerHTML = page.more
        ? action('more', '加载更多')
        : items.length
          ? ''
          : search.value || filter.value
            ? '未找到匹配内容 ' + action('reset', '清除筛选')
            : current
              ? '此目录没有已删除的内容'
              : '回收站为空'
      find('[data-bin=empty]').disabled = !items.length && !search.value && !filter.value && !current
    } catch (e) {
      if (seq !== generation || !valid()) return
      status.innerHTML = '加载失败 ' + action(more ? 'more' : 'retry', '重试')
      problem(e)
    }
  }
  function reset() {
    search.value = filter.value = ''
    return load()
  }
  async function view(item) {
    if (item.kind === 'book' || item.kind === 'folder') {
      trail.push(item)
      return reset()
    }
    const data = await request(query('recycle/view', { id: item.id, kind: item.kind }))
    if (!valid()) return
    overlay.show(`<section class="kb-bin-preview">
      <div class="kb-heading"><h2>${kinds[item.kind]}预览</h2>${button('cancel', 'x', '关闭')}</div>
      <small>${esc(path(item))}</small><h3>${esc(item.name)}</h3><pre></pre></section>`)
    dialog.querySelector('pre').textContent = data.body
  }
  async function submit(path, data) {
    if (dialog.inert || !dialog.open) return
    const active = dialog.firstElementChild
    dialog.inert = true
    active.querySelector('output').textContent = '正在处理…'
    try {
      const result = await request('recycle/' + path, data)
      if (!valid()) return
      const done = () => {
        toast(path === 'purge' ? '已永久删除所选内容' : '已恢复 ' + result.restored + ' 项')
        load()
      }
      if (active.isConnected) overlay.close(false, done)
      else done()
    } catch (e) {
      if (!valid()) return
      if (e.status === 409 || e.status === 404) {
        const done = () => {
          problem(e)
          load()
        }
        if (active.isConnected) overlay.close(false, done)
        else done()
      } else problem(e)
    } finally {
      dialog.inert = false
    }
  }
  function confirmAction(html, onConfirm) {
    overlay.show(html)
    dialog.querySelector('form').onsubmit = (e) => {
      e.preventDefault()
      e.stopPropagation()
      onConfirm(e.target)
    }
  }
  async function purge(data) {
    const result = await request('recycle/impact', data)
    if (!valid()) return
    if (!result.books && !result.folders && !result.documents && !result.notes) return toast('回收站为空')
    const title = data.all ? '清空整个回收站' : '永久删除所选内容'
    const summary = `知识库 ${result.books} 个，目录 ${result.folders} 个，文档 ${result.documents} 篇，快速笔记 ${result.notes} 条。`
    const warning = data.all
      ? '包含所有筛选范围以外的内容。'
      : result.books || result.folders
        ? '包含所选目录和库下此前单独删除的内容。'
        : ''
    confirmAction(
      form(
        title,
        `<div class="kb-bin-impact">
          <strong>${summary}</strong>
          <p>涉及 ${result.attachments} 个附件。仅移除引用，原文件保留。文档历史版本将一并删除。</p>
          ${warning ? '<p>' + warning + '</p>' : ''}
          <label>操作不可撤销，请输入「永久删除」<input name="confirm" required autocomplete="off" pattern="永久删除" maxlength="4"></label>
        </div>`,
        '永久删除',
        true,
      ),
      (form) => {
        if (!confirm('最后确认，' + title + '？\n' + summary + '\n删除后无法通过回收站恢复。')) return
        submit('purge', { ...data, token: result.token, confirm: form.elements.confirm.value })
      },
    )
  }
  async function act(control) {
    const key = control.dataset.bin
    if (key === 'reset') {
      search.focus()
      return reset()
    }
    if (key === 'up') {
      trail.pop()
      return reset()
    }
    if (key === 'more' || key === 'retry') return load(key === 'more')
    if (key === 'empty') return purge({ all: true })
    const entry = control.closest('li')
    const set = entry ? [items[+entry.dataset.entry]] : selected()
    if (!set.length) return
    const item = set[0]
    if (key === 'view') return view(item)
    const data = { items: set.map(ref) }
    if (key === 'purge') return purge(data)
    const name = set.length === 1 ? item.name : '选中的 ' + set.length + ' 项'
    if (key === 'choose') {
      const books = await request('books')
      if (!valid()) return
      if (!books.length) return toast('请先恢复知识库或新建一个知识库')
      overlay.show('<small>正在读取可用目录…</small>')
      return movePicker(
        dialog,
        books,
        { title: name, kind: item.kind, bookId: item.bookId },
        request,
        ({ bookId, parentId }) => submit('restore', { ...data, bookId, parentId }),
        problem,
        true,
      )
    }
    confirmAction(
      form(
        '恢复所选内容',
        '<p>恢复「' +
          esc(name) +
          '」到原位置？此前单独删除且没有选中的子项将继续保留在回收站。</p><small>原上级已删除时，请同时选中上级，或改用「恢复到…」。同名时自动添加恢复后缀。</small>',
        '确认恢复',
      ),
      () => submit('restore', data),
    )
  }
  panel.onclick = async (e) => {
    const control = e.target.closest('[data-bin]')
    if (!control || busy) return
    busy = true
    try {
      await act(control)
    } catch (err) {
      if (valid()) problem(err)
    } finally {
      busy = false
    }
  }
  panel.onchange = (e) => {
    if (e.target === filter) return load()
    if (e.target === all) for (const check of list.querySelectorAll('input')) check.checked = all.checked
    sync()
  }
  function debounce() {
    clearTimeout(timer)
    ++generation
    timer = setTimeout(() => load(), 220)
  }
  search.oninput = (e) => {
    if (!e.isComposing) debounce()
  }
  search.oncompositionend = debounce
  signal.addEventListener('abort', () => clearTimeout(timer), { once: true })
  await load()
}

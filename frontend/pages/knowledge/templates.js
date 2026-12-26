import { esc, icon } from '../../shared/ui.js'
import { button, query, ref } from './tree.js'
import { renderMarkdown } from './markdown.js'
import { attachmentView } from './viewer.js'
import { editTemplate, createFromTemplate } from './template-forms.js'
import { expandTemplate, userZone } from './template-values.js'

const control = (key, label, cls = '') => `<button type="button" data-tpl="${key}" class="${cls}">${label}</button>`

function library(panel, options, items, zone, context) {
  const { request, overlay, signal, id, problem } = options
  panel.className = 'kb-templates'
  panel.innerHTML = `<header><div><h2>${context ? '插入模板' : '文档模板'}</h2>
    <small>${context ? '插入到打开面板时的光标位置' : '从常用结构开始写作，也可以保存自己的 Markdown 模板。'}</small></div>
    ${context ? button('cancel', 'x', '关闭') : control('new', icon('plus', 16) + '新建模板', 'primary')}</header>
    <div class="kb-tpl-grid">
    <aside><input type="search" placeholder="搜索名称、分类或正文" aria-label="搜索模板">
      <div class="kb-tpl-fields"><select aria-label="模板来源"><option value="">全部模板</option><option value="favorite">我的收藏</option><option value="builtin">内置</option><option value="mine">自定义</option></select>
      <select aria-label="模板分类"></select></div>
      <div class="kb-tpl-list"></div></aside>
    <section><div class="kb-tpl-actions"></div>
      <div class="kb-preview"><div class="kb-body"></div></div>
      <small>${context ? '变量按当前文档预览，插入时更新时间。' : '预览使用示例位置，创建时会填入实际标题、知识库和目录。'}</small>
    </section></div>`
  const find = (selector) => panel.querySelector(selector)
  const search = find('input')
  const [filter, category] = panel.querySelectorAll('select')
  const list = find('.kb-tpl-list'),
    actions = find('.kb-tpl-actions'),
    body = find('.kb-body')
  const resources = new AbortController()
  const release = () => resources.abort()
  if (context) overlay.dialog.addEventListener('close', release, { once: true, signal: resources.signal })
  signal.addEventListener('abort', release, { once: true, signal: resources.signal })
  const attachments = attachmentView(panel, overlay, resources.signal)
  let selected,
    busy = false,
    timer
  function categories() {
    const old = category.value
    category.replaceChildren(new Option('全部分类', ''))
    for (const name of new Set(items.map((t) => t.category))) category.add(new Option(name, name))
    if (items.some((t) => t.category === old)) category.value = old
  }
  function show(item) {
    selected = item
    for (const row of list.children) row.setAttribute('aria-pressed', String(row.dataset.item === item?.id))
    actions.innerHTML = ''
    body.replaceChildren()
    if (!item) {
      body.textContent = '没有匹配的模板，试试其他分类或关键词。'
      return attachments(body, '')
    }
    actions.innerHTML = `<strong>${esc(item.name)}</strong>
      ${
        context
          ? ''
          : control('favorite', item.favorite ? '★ 已收藏' : '☆ 收藏') +
            control('copy', '复制') +
            (item.builtin ? '' : control('edit', '编辑') + control('delete', '删除', 'kb-tpl-danger'))
      }
      ${control('use', context ? '插入正文' : '创建文档', 'primary')}`
    const use = actions.querySelector('[data-tpl=use]')
    try {
      const markdown = expandTemplate(
        item.body,
        context || { title: item.name, book: '我的知识库', folder: '根目录', zone },
      )
      renderMarkdown(body, markdown, true)
      if (!markdown) body.textContent = context ? '此模板没有可插入的正文。' : '创建一篇空白文档，从第一行开始写。'
      attachments(body, markdown)
      find('.kb-preview').scrollTop = 0
      if (context) use.disabled = !markdown
    } catch (e) {
      body.textContent = e.message
      use.disabled = true
    }
  }
  function draw(prefer = selected?.id) {
    clearTimeout(timer)
    const q = search.value.trim().toLowerCase()
    const rows = items.filter(
      (t) =>
        (!category.value || t.category === category.value) &&
        (!filter.value || (filter.value === 'mine' ? !t.builtin : t[filter.value])) &&
        (!q || [t.name, t.category, t.body].some((v) => v.toLowerCase().includes(q))),
    )
    list.innerHTML = rows
      .map(
        (t) => `<button type="button" data-item="${esc(t.id)}"><span>${t.favorite ? '★ ' : ''}${esc(t.name)}</span>
    <small>${esc(t.category)} · ${t.builtin ? '内置' : '自定义'}</small></button>`,
      )
      .join('')
    show(rows.find((t) => t.id === prefer) || rows[0])
    list.querySelector('[aria-pressed=true]')?.scrollIntoView({ block: 'nearest' })
  }
  function saved(item) {
    if (!panel.isConnected) return
    items = [item, ...items.filter((t) => t.id !== item.id)]
    search.value = category.value = filter.value = ''
    categories()
    draw(item.id)
  }
  search.oninput = () => {
    clearTimeout(timer)
    timer = setTimeout(() => draw(), 130)
  }
  filter.onchange = category.onchange = () => draw()
  list.onclick = (e) => {
    const row = e.target.closest('[data-item]')
    if (row) show(items.find((t) => t.id === row.dataset.item))
  }
  panel.onclick = async (e) => {
    const key = e.target.closest('[data-tpl]')?.dataset.tpl
    if (!key || busy) return
    const item = selected
    busy = true
    try {
      if (key === 'new') return editTemplate(options, {}, saved)
      if (!item) return
      if (key === 'use') {
        if (context) return context.insert(expandTemplate(item.body, context))
        return await createFromTemplate(options, item, zone)
      }
      if (key === 'copy')
        return editTemplate(
          options,
          { name: Array.from(item.name).slice(0, 195).join('') + ' 副本', category: item.category, body: item.body },
          saved,
        )
      if (key === 'edit') return editTemplate(options, item, saved)
      if (key === 'delete' && confirm(`删除模板「${item.name}」？已创建的文档不受影响。`)) {
        await request('templates/delete', ref(item))
        items = items.filter((t) => t !== item)
        categories()
        draw()
      }
      if (key === 'favorite') {
        await request('templates/favorite', { id: item.id, enabled: !item.favorite })
        item.favorite = !item.favorite
        draw()
      }
    } catch (err) {
      problem(err)
    } finally {
      busy = false
    }
  }
  resources.signal.addEventListener('abort', () => clearTimeout(timer), { once: true })
  categories()
  draw(id || items.find((t) => t.favorite)?.id || 'builtin-daily')
  return release
}

export async function templatesPage(options) {
  const { root, request, signal } = options
  const content = root.querySelector('.kb-content')
  content.firstElementChild?.releaseTemplates?.()
  const panel = document.createElement('div')
  panel.textContent = '正在读取模板…'
  content.replaceChildren(panel)
  const [items, zone] = await Promise.all([request('templates'), userZone(request)])
  if (!signal.aborted && panel.isConnected) panel.releaseTemplates = library(panel, options, items, zone)
}

export async function pickTemplate(editor, insert) {
  const { request, overlay, signal, source, title, current } = editor
  const doc = current(),
    original = source.value,
    start = source.selectionStart,
    heading = title.value
  overlay.show('<section>正在读取模板…</section>')
  const panel = overlay.dialog.firstElementChild
  const problem = (e) => {
    if (panel.isConnected) panel.querySelector('output').textContent = e.message
  }
  try {
    const [items, zone, books, parent] = await Promise.all([
      request('templates'),
      userZone(request),
      request('books'),
      doc.parentId ? request(query('node', { id: doc.parentId })) : null,
    ])
    if (signal.aborted || !panel.isConnected) return
    const book = books.find((b) => b.id === doc.bookId)
    if (!book) throw new Error('当前知识库已变化，请刷新后重试')
    library(panel, { ...editor, problem }, items, zone, {
      zone,
      title: heading.trim(),
      book: book.name,
      folder: parent?.title,
      insert: (markdown) => overlay.close(false, () => insert(markdown, original, start, heading)),
    })
    panel.append(document.createElement('output'))
  } catch (e) {
    if (panel.isConnected) {
      panel.innerHTML = '<output></output>' + button('cancel', 'x', '关闭')
      problem(e)
    }
  }
}

import { esc, icon } from '../../shared/ui.js'
import { download } from '../../shared/api.js'
import { query } from './tree.js'

const layout = `<section class="kb-portable">
<header><h2>导出 Markdown</h2><button data-kb="shelf">${icon('arrow-left', 16)}返回知识库</button></header>
<p>导出已保存的可见内容。历史版本、快速笔记和回收站请使用知识库备份。</p>
<form>
<label>导出范围<select name="scope">
<option value="book">整个知识库</option>
<option value="folder">指定目录</option>
<option value="selected">选择多篇文档</option>
<option value="markdown">单篇 Markdown</option>
<option value="single">单篇 Markdown 与附件 ZIP</option>
<option value="all">全部知识库</option>
</select></label>
<label>知识库<select name="bookId"></select></label>
<label hidden><span>文档</span><select name="target"></select></label>
<section class="kb-portable-select" hidden>
<label>筛选文档<input name="keyword" type="search" placeholder="输入标题或目录" autocomplete="off"></label>
<div><strong></strong><button type="button" data-select="visible">选中筛选结果</button><button type="button" data-select="none">清空所选</button></div>
<ul></ul>
</section>
<div class="kb-portable-options">
<label><input type="checkbox" name="meta" checked>包含标签和创建、修改时间</label>
<label><input type="checkbox" name="personal">包含收藏和置顶顺序</label>
</div>
<small></small>
<footer><output role="status"></output><button class="primary" type="submit" data-portable="save">${icon('download', 17)}开始导出</button></footer>
</form><button type="button" class="line" data-portable="cancel" hidden>取消导出</button></section>`

function options(nodes) {
  const byID = new Map(nodes.map((n) => [n.id, n]))
  const copies = new Map()
  return nodes
    .map((n) => {
      const names = [n.title]
      let parent = byID.get(n.parentId)
      while (parent && names.length <= 64) {
        names.unshift(parent.title)
        parent = byID.get(parent.parentId)
      }
      const label = names.join(' / ')
      const count = (copies.get(label) || 0) + 1
      copies.set(label, count)
      return { ...n, label: count === 1 ? label : label + '（同名 ' + count + ' · ' + n.id.slice(-6) + '）' }
    })
    .sort((a, b) => a.label.localeCompare(b.label, 'zh-CN'))
}

function safeName(title) {
  const filename = Array.from(title.replace(/[\\/:*?"<>|]/g, '-'))
    .slice(0, 60)
    .join('')
  return /^(con|prn|aux|nul|com[1-9]|lpt[1-9])(\.|$)/i.test(filename) ? '_' + filename : filename
}

export function downloadPortable(params, title, signal) {
  const extension = params.scope === 'markdown' ? '.md' : '.zip'
  return download(query('knowledge/portable', params), safeName(title) + extension, signal)
}

export async function portable({ root, request, signal, problem, id }) {
  const content = root.querySelector('.kb-content')
  content.innerHTML = layout
  const form = content.querySelector('form')
  const { scope, bookId, target, keyword, meta, personal } = form.elements
  const list = form.querySelector('ul')
  const status = form.querySelector('output')
  const submit = form.querySelector('[type=submit]')
  const selected = new Set()
  let nodes = [],
    loaded = '',
    seq = 0,
    busy = false,
    books = []
  const valid = () => !signal.aborted && form.isConnected
  function ready() {
    const mode = scope.value
    submit.disabled =
      busy ||
      !books.length ||
      (!['all', 'book'].includes(mode) &&
        (loaded !== bookId.value || (mode === 'selected' ? !selected.size : !target.value)))
    form.querySelector('strong').textContent = '共选 ' + selected.size + ' 篇'
  }
  function filter() {
    const q = keyword.value.trim().toLowerCase()
    return nodes.filter((n) => n.kind === 'document' && n.label.toLowerCase().includes(q))
  }
  function draw() {
    list.innerHTML =
      filter()
        .map(
          (n) =>
            `<li><label><input type="checkbox" value="${esc(n.id)}" ${selected.has(n.id) ? 'checked' : ''}>${esc(n.label)}</label></li>`,
        )
        .join('') || '<li>没有符合条件的文档</li>'
    ready()
  }
  function show() {
    status.textContent = ''
    const mode = scope.value
    const raw = mode === 'markdown'
    const pick = mode === 'selected'
    const choose = raw || mode === 'single' || mode === 'folder'
    bookId.parentElement.hidden = mode === 'all'
    keyword.closest('section').hidden = !pick
    target.parentElement.hidden = !choose
    personal.parentElement.hidden = raw
    target.parentElement.firstElementChild.textContent = mode === 'folder' ? '目录' : '文档'
    form.querySelector('small').textContent = raw
      ? '仅下载 UTF-8 源文件。附件保留相对路径，如需离线查看图片，请选含附件的 ZIP。'
      : 'ZIP 内含原始附件和迁移清单。范围外的目标仍保留相对链接，离线阅读时请一起导出。' +
        (pick ? '可切换知识库继续选择。' : '')
    if (choose) {
      const kind = mode === 'folder' ? 'folder' : 'document'
      const choices = nodes.filter((n) => n.kind === kind)
      target.replaceChildren(...choices.map((n) => new Option(n.label, n.id)))
      if (choices.some((n) => n.id === id)) target.value = id
      if (!choices.length) status.textContent = kind === 'folder' ? '当前库没有目录' : '当前库没有文档'
    }
    if (pick) draw()
    ready()
  }
  async function load() {
    const round = ++seq
    if (['all', 'book'].includes(scope.value) || loaded === bookId.value) {
      show()
      return
    }
    const current = bookId.value
    nodes = []
    loaded = ''
    show()
    submit.disabled = true
    status.textContent = '正在读取目录…'
    try {
      const items = await request(query('portable/tree', { bookId: current }))
      if (!valid() || round !== seq) return
      loaded = current
      nodes = options(items)
      show()
    } catch (e) {
      if (!valid() || round !== seq) return
      nodes = []
      loaded = ''
      show()
      submit.disabled = true
      status.textContent = '读取失败，请刷新重试'
      problem(e)
    }
  }
  form.onsubmit = async (e) => {
    e.preventDefault()
    e.stopPropagation()
    if (busy || submit.disabled) return
    busy = form.inert = true
    status.textContent = '正在整理文档…'
    const mode = scope.value
    const params = {
      scope: mode,
      meta: meta.checked ? '1' : '0',
      personal: personal.checked && mode !== 'markdown' ? '1' : '0',
    }
    let title = '全部知识库'
    if (mode === 'book') {
      params.bookId = bookId.value
      title = bookId.selectedOptions[0].text
    } else if (mode === 'selected') {
      params.ids = Array.from(selected).join(',')
      title = '所选文档'
    } else if (mode !== 'all') {
      params.id = target.value
      title = nodes.find((n) => n.id === params.id).title
    }
    const controller = new AbortController()
    const cancel = content.querySelector('[data-portable=cancel]')
    const abort = () => controller.abort()
    signal.addEventListener('abort', abort, { once: true })
    cancel.hidden = false
    cancel.onclick = abort
    try {
      await downloadPortable(params, title, controller.signal)
      if (valid()) status.textContent = '已生成文件，请查看浏览器下载'
    } catch (e) {
      if (valid()) {
        if (controller.signal.aborted) {
          status.textContent = '已取消导出'
          return
        }
        status.textContent = '导出失败，可重试'
        problem(e)
      }
    } finally {
      cancel.hidden = true
      cancel.onclick = null
      signal.removeEventListener('abort', abort)
      busy = form.inert = false
      ready()
    }
  }
  form.inert = submit.disabled = true
  status.textContent = '正在读取知识库…'
  try {
    const [available, doc] = await Promise.all([request('books'), id ? request(query('node', { id })) : null])
    if (!valid()) return
    books = available
    bookId.replaceChildren(...books.map((b) => new Option(b.name, b.id)))
    if (!books.length) {
      status.textContent = '暂无可导出的知识库'
      return
    }
    if (doc) {
      scope.value = 'markdown'
      bookId.value = doc.bookId
    }
    await load()
  } finally {
    form.inert = false
  }
  scope.onchange = load
  bookId.onchange = () => {
    keyword.value = ''
    load()
  }
  target.onchange = () => {
    id = target.value
    ready()
  }
  keyword.oninput = draw
  list.onchange = (e) => {
    const input = e.target
    if (input.checked) selected.add(input.value)
    else selected.delete(input.value)
    ready()
  }
  form.querySelector('[data-select=visible]').onclick = () => {
    for (const n of filter()) selected.add(n.id)
    draw()
  }
  form.querySelector('[data-select=none]').onclick = () => {
    selected.clear()
    draw()
  }
}

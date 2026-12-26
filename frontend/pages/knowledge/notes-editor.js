import { esc } from '../../shared/ui.js'
import { draftStore } from './drafts.js'
import { bindUploads, sendAttachment } from './uploads.js'
import { button } from './tree.js'

const nonce = () => Array.from(crypto.getRandomValues(new Uint32Array(4))).join('-')

// 每次打开都分配独立的 writer。旧草稿只有在明确丢弃或对应内容提交后才删除。
export function noteEditor({ overlay, request, signal, problem, scope, labels, saved }, note) {
  overlay.show(`<div class="kb-note-editor">
    <div class="kb-heading"><h2>${note ? '编辑笔记' : '快速笔记'}</h2>${button('cancel', 'x', '关闭')}</div>
    <div class="kb-note-drafts"></div>
    <textarea autofocus name="body" rows="7" aria-label="笔记内容" placeholder="记下一个想法… 支持 Markdown、粘贴图片和拖入附件"></textarea>
    <div class="kb-note-toolbar"><small>Markdown</small></div>
    <div class="kb-notices"></div>
    <div class="kb-note-labels" aria-label="选择标签"></div>
    <div class="kb-note-add-label">
      <input type="text" maxlength="64" placeholder="添加标签" aria-label="标签名称">
      <button type="button" data-note="add-tag">添加</button>
    </div>
    <small class="kb-note-local" role="status"></small>
    <output role="alert"></output>
    <div class="actions">
      <button type="button" class="line" data-kb="cancel" data-note="close">关闭</button>
      <button type="button" class="primary" data-note="save" title="Ctrl+Enter">保存笔记</button>
    </div>
  </div>`)
  const panel = overlay.dialog.firstElementChild
  const find = (s) => panel.querySelector(s)
  const source = find('textarea')
  source.value = note?.body || ''
  source.setSelectionRange(source.value.length, source.value.length)
  const tagName = find('.kb-note-add-label input')
  const save = find('[data-note=save]')
  const add = find('[data-note=add-tag]')
  const hint = find('.kb-note-local')
  const drafts = find('.kb-note-drafts')
  const labelBox = find('.kb-note-labels')
  const abort = new AbortController()
  const end = () => abort.abort()
  signal.addEventListener('abort', end, { once: true })
  overlay.dialog.addEventListener(
    'close',
    () => {
      signal.removeEventListener('abort', end)
      end()
    },
    { once: true, signal: abort.signal },
  )
  const owner = { ...scope, id: 'note:' + (note?.id || 'new') }
  let failed = false,
    busy = false,
    composing = false,
    restored,
    requestId = nonce(),
    pendingDraft = 0
  const store = draftStore(owner, (message) => {
    failed = true
    hint.textContent = message
  })
  const selected = new Set(note?.tagIds || [])
  function renderTags() {
    labelBox.innerHTML = labels
      .map(
        (t) =>
          `<button type="button" data-label="${esc(t.id)}" aria-pressed="${selected.has(t.id)}">${esc(t.name)}</button>`,
      )
      .join('')
  }
  renderTags()
  const uploads = bindUploads({
    reader: panel,
    source,
    bar: find('.kb-note-toolbar'),
    signal: abort.signal,
    composing: () => composing,
    send: (file, s) => sendAttachment({ ...scope, id: '' }, file, s),
    onChange: () => {
      save.disabled = uploads.pending() || add.disabled
    },
  })
  // 复用文档草稿库。标题槽只保存笔记专用元数据，正文按原始 Markdown 保留。
  async function backup() {
    if (busy) return
    const latest = ++pendingDraft
    if (!failed) hint.textContent = '保存本地草稿中…'
    await store.put({
      title: JSON.stringify({ requestId, tagIds: [...selected] }),
      body: source.value,
      revision: note?.revision || 0,
    })
    if (!failed && latest === pendingDraft) hint.textContent = '已保留本地草稿'
  }
  source.oninput = backup
  source.oncompositionstart = () => {
    composing = true
  }
  source.oncompositionend = () => {
    composing = false
    backup()
  }
  labelBox.onclick = (e) => {
    const id = e.target.closest('[data-label]')?.dataset.label
    if (!id) return
    if (selected.has(id)) selected.delete(id)
    else selected.add(id)
    renderTags()
    backup()
  }
  function showDrafts(rows) {
    drafts.replaceChildren()
    for (const row of rows) {
      const line = document.createElement('div')
      const stale = (note?.revision || 0) !== row.revision
      line.innerHTML = `<small>${new Date(row.updatedAt).toLocaleString()} ${stale ? '旧版本草稿' : '未提交草稿'}</small>
        <p>${esc(row.body.slice(0, 120))}</p>
        <button type="button" data-note="recover">${stale ? '另存新笔记' : '恢复草稿'}</button>
        <button type="button" data-note="discard">放弃</button>`
      line.querySelector('[data-note=discard]').onclick = async () => {
        if (confirm('放弃这份本地草稿？') && (await store.remove(row))) line.remove()
      }
      line.querySelector('[data-note=recover]').onclick = async () => {
        if (composing || uploads.pending()) return
        const meta = JSON.parse(row.title)
        if (stale) {
          await write(
            () => request('notes/save', { ...scope, body: row.body, tagIds: meta.tagIds, requestId: meta.requestId }),
            row,
          )
          return
        }
        if (source.value !== (note?.body || '') && !confirm('用草稿替换目前的输入？')) return
        requestId = meta.requestId
        restored = row
        source.value = row.body
        selected.clear()
        for (const id of meta.tagIds) if (labels.some((t) => t.id === id)) selected.add(id)
        renderTags()
        drafts.replaceChildren()
        source.focus()
        source.setSelectionRange(source.value.length, source.value.length)
        // 原稿仍在 IndexedDB。仅在编辑后写入当前窗口，避免重复恢复产生同一份草稿。
        if (pendingDraft) await backup()
        else if (!failed) hint.textContent = '已恢复本地草稿'
      }
      drafts.append(line)
    }
  }
  store.list().then((rows) => {
    if (rows?.length && panel.isConnected) showDrafts(rows)
  })
  async function write(send, copyRow) {
    if (busy || composing || uploads.pending() || add.disabled) return
    busy = panel.inert = true
    const status = find('output')
    status.textContent = '正在保存…'
    try {
      const result = await send()
      if (!copyRow) await store.clear()
      if (copyRow || restored) await store.remove(copyRow || restored)
      if (panel.isConnected) overlay.close(false, () => saved(result))
      else if (!signal.aborted) saved(result)
    } catch (e) {
      if (panel.isConnected) problem(e)
    } finally {
      busy = panel.inert = false
    }
  }
  save.onclick = () => {
    const body = source.value
    if (!body.trim()) return problem(new Error('请先填写笔记内容'))
    write(() =>
      request('notes/save', {
        ...scope,
        id: note?.id,
        revision: note?.revision,
        body,
        requestId,
        tagIds: [...selected],
      }),
    )
  }
  add.onclick = async () => {
    const name = tagName.value.trim()
    if (!name || busy || add.disabled) return
    add.disabled = save.disabled = true
    try {
      let tag = labels.find((t) => t.name.toLowerCase() === name.toLowerCase())
      if (!tag) {
        tag = await request('tags/save', { name })
        if (!panel.isConnected) return
        labels.push(tag)
      }
      selected.add(tag.id)
      tagName.value = ''
      renderTags()
      backup()
    } catch (e) {
      if (panel.isConnected) problem(e)
    } finally {
      add.disabled = false
      save.disabled = uploads.pending()
    }
  }
  panel.onkeydown = (e) => {
    if (e.isComposing || composing || e.keyCode === 229 || e.key !== 'Enter') return
    if (e.target === tagName) {
      e.preventDefault()
      add.click()
    } else if (e.ctrlKey || e.metaKey) {
      e.preventDefault()
      save.click()
    }
  }
}

export function convertDialog({ overlay, books, request, problem, visit }, note) {
  const options = books.map((b) => `<option value="${esc(b.id)}">${esc(b.name)}</option>`).join('')
  overlay.show(`<form class="kb-note-convert">
    <div class="kb-heading"><h2>转为正式文档</h2>${button('cancel', 'x', '关闭')}</div>
    <label>文档标题<input required autofocus name="title" maxlength="200"></label>
    <label>知识库<select name="bookId">${options}</select></label>
    <label>目标目录<select name="parentId"></select></label>
    <label class="kb-note-check"><input type="checkbox" name="keep" checked>保留原笔记</label>
    <small>保留标签、附件和创建时间。取消勾选时原笔记移到回收站。</small>
    <output role="alert"></output>
    <div class="actions"><button type="button" data-kb="cancel">取消</button>
    <button type="submit" class="primary" data-note="confirm">确认转换</button></div>
  </form>`)
  const form = overlay.dialog.firstElementChild
  const { title, bookId, parentId, keep } = form.elements
  const save = form.querySelector('[type=submit]')
  const hint = form.querySelector('output')
  title.value = Array.from(
    note.body
      .trim()
      .split('\n')[0]
      .replace(/^#+\s*/, '')
      .trim(),
  )
    .slice(0, 64)
    .join('')
  title.select()
  let generation = 0,
    path = [{ id: '', title: '根目录' }]
  async function folders() {
    const seq = ++generation
    parentId.disabled = save.disabled = true
    hint.textContent = '正在读取目录…'
    const last = path.at(-1)
    parentId.replaceChildren(...path.map((f, i) => new Option('　'.repeat(i) + f.title, f.id)))
    parentId.value = last.id
    try {
      const tree = await request('tree?' + new URLSearchParams({ bookId: bookId.value, parentId: last.id }))
      if (seq !== generation || !form.isConnected) return
      const children = tree.nodes.filter((n) => n.kind === 'folder')
      for (const child of children) parentId.add(new Option('　'.repeat(path.length) + child.title, child.id))
      hint.textContent = ''
      parentId.disabled = save.disabled = false
      parentId.onchange = () => {
        const index = path.findIndex((f) => f.id === parentId.value)
        if (index < 0) path.push(children.find((f) => f.id === parentId.value))
        else path = path.slice(0, index + 1)
        folders()
      }
    } catch (e) {
      if (seq !== generation || !form.isConnected) return
      problem(e)
      const retry = document.createElement('button')
      retry.type = 'button'
      retry.textContent = '重试'
      retry.onclick = folders
      hint.append(retry)
    }
  }
  bookId.onchange = () => {
    path.length = 1
    folders()
  }
  if (books.length) folders()
  else {
    save.disabled = true
    hint.textContent = '请先在首页创建知识库。'
  }
  form.onsubmit = async (e) => {
    e.preventDefault()
    e.stopPropagation()
    if (form.inert || save.disabled) return
    form.inert = true
    hint.textContent = '正在转换…'
    try {
      const doc = await request('notes/convert', {
        id: note.id,
        revision: note.revision,
        title: title.value,
        bookId: bookId.value,
        parentId: parentId.value,
        keep: keep.checked,
      })
      if (form.isConnected) visit(doc.bookId + '/' + doc.id)
    } catch (err) {
      if (form.isConnected) problem(err)
    } finally {
      form.inert = false
    }
  }
}

import { esc, icon } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { query } from './tree.js'
import { chapterLabels } from './markdown.js'

export function internalRef(doc, section = '', alias = '') {
  const text = alias || doc.title
  const label = text && !/[\[\]|\r\n]/.test(text) ? '|' + text : ''
  return '[[id:' + doc.id + (section ? '#' + section : '') + label + ']]'
}

// 补全只在用户当前输入的未闭合引用处生效，完整的手输引用由后端按标题去歧义。
function trigger(source) {
  const end = source.selectionStart
  if (end !== source.selectionEnd) return
  const value = source.value
  const start = value.lastIndexOf('[[', end - 2)
  if (start < 0 || end < start + 2 || end - start > 1024) return
  const fragment = value.slice(start + 2, end)
  if (/[\[\]\r\n]/.test(fragment) || fragment.startsWith('id:')) return
  const beginning = start ? value.lastIndexOf('\n', start - 1) + 1 : 0
  const prefix = value.slice(beginning, start)
  if (/^(?:\t| {4})/.test(prefix) || (prefix.match(/\\+$/)?.[0].length || 0) % 2) return
  let inline = 0
  for (const [run] of prefix.matchAll(/`+/g)) {
    if (!inline || inline === run.length) inline = inline ? 0 : run.length
  }
  if (inline) return
  let fence
  for (const row of value.slice(0, beginning).matchAll(/^ {0,3}(`{3,}|~{3,})(.*)$/gm)) {
    const run = row[1]
    if (!fence) fence = run
    else if (run.startsWith(fence) && !row[2].trim()) fence = null
  }
  if (fence) return
  const [target, alias = ''] = fragment.split('|', 2)
  const index = target.indexOf('#')
  const q = (index < 0 ? target : target.slice(0, index)).trim()
  if (Array.from(q).length > 200) return
  return { start, end, fragment, q, section: index < 0 ? '' : target.slice(index + 1).trim(), alias: alias.trim() }
}

export function bindPicker({ reader, source, signal, request, current, onLinkedCreate, composing }, remember) {
  const picker = document.createElement('div')
  picker.className = 'kb-link-picker'
  picker.hidden = true
  picker.innerHTML = `<div><strong>内部链接</strong><small>输入标题，用 # 指定章节，| 设置别名</small>
    <button type="button" data-links="dismiss" aria-label="关闭补全">${icon('x', 16)}</button></div>
    <div class="kb-link-options" id="kb-link-options" role="listbox" aria-label="选择文档"></div>`
  source.after(picker)
  const list = picker.lastElementChild
  source.setAttribute('aria-controls', list.id)
  const add = document.createElement('button')
  add.type = 'button'
  add.dataset.links = 'insert'
  add.title = '插入内部链接 [['
  add.setAttribute('aria-label', '插入内部链接')
  add.textContent = '[['
  reader.querySelector('[data-format=link]').after(add)
  let pending,
    entries = [],
    selected = -1,
    timer,
    serial = 0,
    creating = false
  function dismiss() {
    clearTimeout(timer)
    serial++
    pending = null
    picker.hidden = true
    entries = []
    selected = -1
    source.removeAttribute('aria-activedescendant')
  }
  function valid(token) {
    return (
      !!token &&
      pending === token &&
      !signal.aborted &&
      !composing() &&
      source.selectionStart === token.end &&
      source.selectionEnd === token.end &&
      source.value.slice(token.start, token.end) === '[[' + token.fragment
    )
  }
  function replace(start, end, text) {
    source.focus({ preventScroll: true })
    source.setSelectionRange(start, end)
    if (!source.ownerDocument.execCommand?.('insertText', false, text)) {
      source.setRangeText(text, start, end, 'end')
      source.dispatchEvent(new Event('input', { bubbles: true }))
    }
  }
  add.onclick = () => {
    if (composing() || signal.aborted) return
    replace(source.selectionStart, source.selectionStart, '[[')
    suggest()
  }
  function choose(token, doc, section = token.section) {
    if (!valid(token)) return
    const raw = internalRef(doc, section, token.alias)
    remember(raw, { ...doc, raw, section, label: token.alias || doc.title })
    dismiss()
    // 已由输入法或用户补齐右括号时一并替换。
    const end = token.end + (source.value.startsWith(']]', token.end) ? 2 : 0)
    replace(token.start, end, raw)
    dismiss()
  }
  function select(index) {
    list.querySelector('[aria-selected=true]')?.setAttribute('aria-selected', 'false')
    selected = index
    const row = list.querySelector('[data-link-choice="' + index + '"]')
    if (!row) return
    row.setAttribute('aria-selected', 'true')
    source.setAttribute('aria-activedescendant', row.id)
    row.scrollIntoView({ block: 'nearest' })
  }
  function status(text, retry = false) {
    entries = []
    selected = -1
    source.removeAttribute('aria-activedescendant')
    list.innerHTML =
      '<small role="status">' + esc(text) + '</small>' + (retry ? '<button data-links="retry">重新搜索</button>' : '')
  }
  function render(titleMode, more = false) {
    const token = pending
    list.innerHTML = entries
      .map(({ doc, section }, i) => {
        const meta = titleMode
          ? [doc.book, doc.path, new Date(doc.updatedAt).toLocaleString('zh-CN')].filter(Boolean).join(' / ')
          : doc.title
        return `<div><button type="button" data-link-choice="${i}" id="kb-choice-${i}" role="option">
        <bdi>${esc(titleMode ? doc.title : section)}</bdi><small>${esc(meta)}</small></button>
        ${titleMode ? '<button data-chapters="' + i + '" type="button">章节</button>' : ''}</div>`
      })
      .join('')
    if (more) list.insertAdjacentHTML('beforeend', '<button data-links="more">加载更多</button>')
    if (!titleMode) list.insertAdjacentHTML('beforeend', '<button data-links="retry">返回文档选择</button>')
    else if (token.q && !more && !entries.some((x) => x.doc.title === token.q)) {
      list.insertAdjacentHTML(
        'beforeend',
        '<button data-links="create">＋ 在当前目录新建「' + esc(token.q) + '」</button>',
      )
    }
    if (!list.childElementCount) status('暂无可选文档，请输入标题')
    if (entries.length) select(0)
  }
  async function load(token, more = false, chapterDoc) {
    const seq = ++serial
    const previous = more ? entries : []
    status('正在查找…')
    try {
      if (chapterDoc) {
        const d = await request(query('document', { id: chapterDoc.id }))
        if (!valid(token) || seq !== serial) return
        entries = chapterLabels(d.body).map((section) => ({ doc: chapterDoc, section }))
        if (!entries.length) return status('没有可链接的章节', true)
        render(false)
      } else {
        const page = await request(query('links/search', { q: token.q, offset: previous.length }))
        if (!valid(token) || seq !== serial) return
        entries = previous.concat(page.items.map((doc) => ({ doc })))
        render(true, page.more)
        if (more && entries.length > previous.length) select(previous.length)
      }
    } catch (e) {
      if (valid(token) && seq === serial) status(e.message, true)
    }
  }
  async function create(token) {
    if (creating || !valid(token) || !token.q) return
    creating = true
    const doc = current()
    status('正在创建文档…')
    try {
      const { bookId, parentId, instanceId, userId } = doc
      const saved = await request('documents/create', { bookId, parentId, instanceId, userId, title: token.q })
      if (signal.aborted) return
      if (valid(token)) choose(token, saved)
      else toast('文档已创建，插入位置已改变，请重新选择')
      await onLinkedCreate?.(saved)
    } catch (e) {
      if (valid(token)) status(e.message, true)
      else if (!signal.aborted) toast(e.message)
    } finally {
      creating = false
    }
  }
  function suggest() {
    dismiss()
    if (composing() || signal.aborted || document.activeElement !== source) return
    const token = trigger(source)
    if (!token) return
    pending = token
    picker.hidden = false
    status('正在查找…')
    timer = setTimeout(() => load(token), 140)
  }
  source.addEventListener('input', suggest, { signal })
  source.addEventListener('compositionstart', dismiss, { signal })
  source.addEventListener('compositionend', () => queueMicrotask(suggest), { signal })
  source.addEventListener(
    'keydown',
    (e) => {
      if (e.isComposing || e.keyCode === 229 || composing() || !pending) return
      if (e.key === 'Escape') {
        e.preventDefault()
        return dismiss()
      }
      if (!valid(pending)) return dismiss()
      if (e.key === 'Enter' && selected >= 0) {
        e.preventDefault()
        const choice = entries[selected]
        return choose(pending, choice.doc, choice.section)
      }
      if (entries.length && ['ArrowUp', 'ArrowDown'].includes(e.key)) {
        e.preventDefault()
        select((selected + (e.key === 'ArrowUp' ? -1 : 1) + entries.length) % entries.length)
      }
    },
    { signal },
  )
  document.addEventListener(
    'selectionchange',
    () => {
      if (pending && document.activeElement === source && !valid(pending)) dismiss()
    },
    { signal },
  )
  document.addEventListener(
    'pointerdown',
    (e) => {
      if (pending && !picker.contains(e.target)) dismiss()
    },
    { signal },
  )
  picker.onpointerdown = (e) => {
    if (e.target.closest('button')) e.preventDefault()
  }
  picker.onclick = (e) => {
    const button = e.target.closest('button')
    if (!button) return
    if (!valid(pending) || button.dataset.links === 'dismiss') return dismiss()
    const { linkChoice, chapters, links } = button.dataset
    if (linkChoice !== undefined) {
      const choice = entries[Number(linkChoice)]
      return choose(pending, choice.doc, choice.section)
    }
    if (chapters !== undefined) return load(pending, false, entries[Number(chapters)].doc)
    if (links === 'create') return create(pending)
    if (links === 'retry' || links === 'more') load(pending, links === 'more')
  }
  signal.addEventListener('abort', dismiss, { once: true })
  return dismiss
}

import { icon } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { button, ref } from './tree.js'
import { bindFormat, toolbar } from './format.js'
import { reading } from './reading.js'
import { fitKeyboard } from './keyboard.js'

const modes = {
  read: ['book-open', '阅读'],
  edit: ['pencil-line', '编辑'],
  split: ['columns-2', '分屏'],
  preview: ['eye', '预览'],
}
function control(key, glyph, label, text = true) {
  return `<button type="button" data-editor="${key}" aria-label="${label}" title="${label}">${icon(glyph, 16)}${text ? label : ''}</button>`
}

function layout(id) {
  return `<div class="kb-editor-bar">
    <div class="kb-modes" role="group" aria-label="文档视图">
      ${Object.entries(modes)
        .map(([key, args]) => control(key, ...args))
        .join('')}
    </div>
    ${control('outline', 'list-tree', '查看文档大纲', false)}
    ${control('fullscreen', 'maximize-2', '全屏阅读', false)}
    ${control('save', 'save', '保存')}
  </div>
  <div class="kb-warning" role="alert" hidden></div>
  ${toolbar()}
  <div class="kb-panes">
    <div class="kb-draft">
      <input type="text" class="kb-doc-title" placeholder="文档标题" aria-label="文档标题" autocomplete="off" spellcheck="false">
      <textarea class="kb-source" aria-label="Markdown 正文" placeholder="用 Markdown 开始写作…" spellcheck="false" autocomplete="off" autocapitalize="off"></textarea>
    </div>
    <div class="kb-preview" tabindex="0" aria-label="文档内容">
      <div class="kb-paper">
        <div class="kb-title"><h2></h2>${button('more', 'ellipsis', '文档操作', id)}</div>
        <div class="kb-meta">${icon('clock-3', 14)}<time></time><span></span></div>
        <div class="kb-body"></div>
        <p class="kb-blank">这篇文档还没有正文。点击「编辑」开始写作。</p>
      </div>
    </div>
  </div>
  <div class="kb-editor-info"><span>Markdown</span><span class="kb-count"></span><span class="kb-save-state" role="status"></span></div>`
}

const normalize = (value) => value.replace(/\r\n?/g, '\n')
export function openEditor(root, doc, request, overlay, onSaved) {
  const controller = new AbortController()
  const { signal } = controller
  const reader = root.querySelector('.kb-reader')
  reader.innerHTML = layout(doc.id)
  const find = (selector) => reader.querySelector(selector)
  const action = (key) => find('[data-editor=' + key + ']')
  const source = find('.kb-source')
  const title = find('.kb-doc-title')
  const preview = find('.kb-preview')
  const bar = find('.kb-format')
  const status = find('.kb-save-state')
  const warning = find('.kb-warning')
  const sections = reading(root, doc.id, overlay, signal)
  const small = matchMedia('(max-width: 800px)')
  let mode,
    timer,
    composing = false,
    saving = false,
    full = false
  let original = normalize(doc.body)
  source.value = original
  title.value = doc.title
  const changed = () => title.value.trim() !== doc.title || source.value !== original
  const pending = () => saving || composing || changed()

  function state() {
    const dirty = changed()
    status.textContent = saving ? '保存中…' : !warning.hidden ? '保存失败' : dirty ? '未保存' : '已保存'
    status.classList.toggle('kb-unsaved', dirty)
    action('save').disabled = saving || !dirty
    action('save').hidden = mode === 'read' && !dirty && !saving
    find('.kb-editor-info').hidden = mode === 'read' && !dirty && !saving
    find('.kb-meta span').textContent = dirty ? '未保存草稿' : find('.kb-count').textContent
  }
  function update() {
    if (composing) return
    const text = source.value
    let count = 0
    for (const char of text) if (/\S/u.test(char)) count++
    find('.kb-count').textContent = count.toLocaleString('zh-CN') + ' 字'
    find('.kb-title h2').textContent = title.value.trim() || '无标题'
    const time = find('.kb-meta time')
    time.dateTime = new Date(doc.updatedAt).toISOString()
    time.textContent =
      '更新于 ' + new Date(doc.updatedAt).toLocaleString('zh-CN', { dateStyle: 'medium', timeStyle: 'short' })
    state()
    if (!preview.hidden) sections.draw(text, mode === 'read')
  }
  function input() {
    clearTimeout(timer)
    if (composing) return
    if (!changed()) warning.hidden = true
    state()
    timer = setTimeout(update, 200)
  }
  function fullscreen(enabled) {
    full = enabled
    reader.classList.toggle('kb-full', enabled)
    const toggle = action('fullscreen')
    toggle.title = enabled ? '退出全屏' : '全屏阅读'
    toggle.setAttribute('aria-label', toggle.title)
    toggle.innerHTML = icon(enabled ? 'minimize-2' : 'maximize-2', 16)
  }
  function switchMode(next) {
    if (composing || mode === next) return
    clearTimeout(timer)
    if (full) fullscreen(false)
    mode = next
    reader.dataset.mode = mode
    const editing = mode === 'edit' || mode === 'split'
    for (const key of Object.keys(modes)) action(key).setAttribute('aria-pressed', String(key === mode))
    bar.hidden = find('.kb-draft').hidden = !editing
    preview.hidden = action('outline').hidden = mode === 'edit'
    action('fullscreen').hidden = editing
    update()
    if (editing && !small.matches) source.focus({ preventScroll: true })
  }
  function warn(message) {
    warning.textContent = message
    warning.hidden = false
    state()
  }
  async function save() {
    if (saving || composing || !changed() || reader.inert) return
    const name = title.value.trim()
    if (!name || /\p{Cc}/u.test(name) || Array.from(name).length > 200) {
      warn('请填写 1 至 200 个字符的文档标题，不能含控制字符')
      if (mode !== 'split') switchMode('edit')
      title.focus()
      return
    }
    // 仅改标题时保留原始换行。正文原来统一使用 CRLF 时也沿用该格式。
    const raw = source.value
    const crlf = doc.body.includes('\r\n') && !doc.body.replaceAll('\r\n', '').includes('\n')
    const body = raw === original ? doc.body : crlf ? raw.replaceAll('\n', '\r\n') : raw
    saving = true
    warning.hidden = true
    state()
    try {
      const saved = await request('documents/save', { ...ref(doc), title: name, body })
      if (signal.aborted) return
      // 只推进基线。请求期间新输入的标题和正文仍在原控件中。
      doc = saved
      original = normalize(saved.body)
      onSaved(saved)
      update()
    } catch (e) {
      if (signal.aborted) return
      if (e.status === 409) warn('文档版本冲突。已保留本地修改，请先复制草稿，再刷新知识库查看最新版本。')
      else if (e.message === 'PAIR') warn('配对已失效。请先复制草稿，再重新配对。')
      else warn(e instanceof TypeError ? '连接失败，草稿已保留。请检查网络后重试。' : e.message)
    } finally {
      saving = false
      if (!signal.aborted) state()
    }
  }

  bindFormat(bar, source, signal, () => composing)
  fitKeyboard(reader, source, signal)
  reader.addEventListener(
    'compositionstart',
    () => {
      composing = true
      clearTimeout(timer)
    },
    { signal },
  )
  reader.addEventListener(
    'compositionend',
    () => {
      composing = false
      if (small.matches && mode === 'split') switchMode('edit')
      input()
    },
    { signal },
  )
  // 先完成按钮操作再切换焦点，避免键盘提前收起导致点击落空。
  find('.kb-editor-bar').addEventListener(
    'pointerdown',
    (event) => {
      if (event.target.closest('button') && find('.kb-draft').contains(document.activeElement)) event.preventDefault()
    },
    { signal },
  )
  find('.kb-draft').addEventListener('input', input, { signal })
  reader.addEventListener(
    'click',
    (e) => {
      const key = e.target.closest('[data-editor]')?.dataset.editor
      if (!key || composing) return
      if (key === 'save') save()
      else if (key === 'fullscreen') fullscreen(!full)
      else if (key === 'outline') sections.show()
      else if (Object.hasOwn(modes, key)) switchMode(key)
    },
    { signal },
  )
  small.addEventListener(
    'change',
    () => {
      if (small.matches && mode === 'split') switchMode('edit')
    },
    { signal },
  )
  window.addEventListener(
    'keydown',
    (e) => {
      if (overlay.drawer || document.querySelector('dialog[open]')) return
      if (e.key === 'Escape' && full && !e.isComposing) return fullscreen(false)
      if (!(e.ctrlKey || e.metaKey) || e.altKey) return
      const key = e.key.toLowerCase()
      if (key === 'k' && e.target === title) {
        e.preventDefault()
        e.stopPropagation()
      }
      if (key !== 's' || (mode === 'read' && !pending())) return
      e.preventDefault()
      e.stopPropagation()
      if (!e.isComposing && !e.repeat && e.keyCode !== 229) save()
    },
    { signal, capture: true },
  )
  window.addEventListener(
    'beforeunload',
    (event) => {
      if (!pending()) return
      event.preventDefault()
      event.returnValue = true
    },
    { signal },
  )
  switchMode('read')
  return {
    pending,
    canLeave() {
      if (saving || composing) {
        toast(saving ? '正在保存，请稍后再试' : '请先完成输入')
        return false
      }
      return !changed() || confirm('当前文档尚未保存，确定放弃修改并离开吗？')
    },
    close() {
      clearTimeout(timer)
      controller.abort()
      reader.classList.remove('kb-full')
      delete reader.dataset.mode
      reader.replaceChildren()
    },
  }
}

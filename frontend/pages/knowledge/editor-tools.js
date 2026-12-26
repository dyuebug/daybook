import { toast } from '../../app/dialog.js'
import { button, preference, remember } from './tree.js'
import { chapterTargets } from './markdown.js'
import { content, validate, normalize } from './autosave.js'
import { fallbackUndo } from './ai-apply.js'
import { userZone, templateValues } from './template-values.js'
import { editTemplate } from './template-forms.js'
import { pickTemplate } from './templates.js'
import { matches, replaceMatches, tableOfContents } from './editor-text.js'

function change(editor, start, end, text) {
  const { source, title, current, signal, composing, bar } = editor
  if (signal.aborted || composing() || bar.inert || source.readOnly) return
  const original = source.value
  const expected = original.slice(0, start) + text + original.slice(end)
  if (original === expected) return
  validate(content(current(), title.value, expected))
  source.focus({ preventScroll: true })
  source.setSelectionRange(start, end)
  try {
    document.execCommand?.(text ? 'insertText' : 'delete', false, text)
  } catch {}
  if (source.value === original) {
    source.setRangeText(text, start, end, 'end')
    source.dispatchEvent(new Event('input', { bubbles: true }))
    fallbackUndo(editor, source, original, expected, '撤销操作')
  }
}

function bindFind(editor, withEditor) {
  const { source, reader, signal, composing } = editor
  const panel = document.createElement('div')
  panel.className = 'kb-find'
  panel.hidden = true
  panel.innerHTML = `<div><input aria-label="查找正文" placeholder="查找正文" type="search"><output aria-live="polite"></output>
  <button data-find="prev" aria-label="上一个">↑</button><button data-find="next" aria-label="下一个">↓</button>
  <button data-find="close" aria-label="关闭查找">×</button></div>
  <div><input aria-label="替换为" placeholder="替换为"><button data-find="one">替换</button><button data-find="all">全部替换</button></div>`
  reader.querySelector('.kb-panes').before(panel)
  const [q, to] = panel.querySelectorAll('input')
  const count = panel.querySelector('output')
  let scanned,
    timer,
    offsets = [],
    index = 0
  function select(focus = false) {
    count.textContent = offsets.length ? index + 1 + ' / ' + offsets.length : '0 / 0'
    if (!offsets.length) return
    const pos = offsets[index]
    if (focus) source.focus({ preventScroll: true })
    source.setSelectionRange(pos, pos + q.value.length)
    const mirror = reader.querySelector('.kb-measure')
    if (mirror) {
      mirror.style.width = source.clientWidth + 'px'
      mirror.textContent = source.value.slice(0, pos) + '\u200b'
      source.scrollTop = mirror.scrollHeight - source.clientHeight / 2
      mirror.textContent = ''
    }
  }
  function scan(start = 0, highlight = true) {
    clearTimeout(timer)
    scanned = source.value
    offsets = matches(scanned, q.value)
    for (const btn of panel.querySelectorAll('button:not([data-find=close])')) btn.disabled = !offsets.length
    index = Math.max(
      0,
      offsets.findIndex((n) => n >= start),
    )
    if (highlight) select()
    else count.textContent = offsets.length + ' 处'
  }
  function hide() {
    clearTimeout(timer)
    panel.hidden = true
    offsets = []
    scanned = undefined
  }
  signal.addEventListener('abort', hide, { once: true })
  function close() {
    hide()
    if (!reader.querySelector('.kb-draft').hidden) source.focus({ preventScroll: true })
  }
  function act(key) {
    if (composing()) return
    if (key === 'close') return close()
    if (scanned !== source.value) scan(source.selectionEnd)
    if (!offsets.length) return
    if (key === 'next' || key === 'prev') {
      index = (index + (key === 'next' ? 1 : -1) + offsets.length) % offsets.length
      return select(true)
    }
    const text = source.value,
      start = offsets[index]
    try {
      if (key === 'all') {
        if (!confirm('确定替换正文中全部 ' + offsets.length + ' 处匹配？包括代码、链接和附件路径。')) return
        change(editor, 0, text.length, replaceMatches(text, q.value, to.value, offsets.length))
        scan()
      } else if (key === 'one') {
        if (text.slice(start, start + q.value.length) !== q.value) return scan()
        change(editor, start, start + q.value.length, to.value)
        scan(start + to.value.length)
      }
    } catch (e) {
      toast(e.message)
    }
  }
  const search = () => scan()
  q.oninput = (e) => {
    if (!e.isComposing) search()
  }
  q.oncompositionend = search
  panel.onclick = (e) => {
    if (e.target.dataset.find) act(e.target.dataset.find)
  }
  panel.onkeydown = (e) => {
    if (e.isComposing || e.keyCode === 229 || e.key !== 'Enter') return
    e.preventDefault()
    if (e.target === q) select(true)
    else if (e.target === to) act('one')
  }
  source.addEventListener(
    'input',
    (e) => {
      clearTimeout(timer)
      if (!panel.hidden && !e.isComposing && !composing())
        timer = setTimeout(() => scan(source.selectionEnd, false), 150)
    },
    { signal },
  )
  source.addEventListener(
    'compositionend',
    () => {
      if (!panel.hidden) scan(source.selectionEnd, false)
    },
    { signal },
  )
  function open() {
    if (reader.querySelector('.kb-draft').hidden) return
    const sel = source.value.slice(source.selectionStart, source.selectionEnd)
    if (sel && sel.length <= 256 && !sel.includes('\n')) q.value = sel
    panel.hidden = false
    q.focus()
    q.select()
    scan(source.selectionStart)
  }
  return { open: () => withEditor(open), close, hide, act, panel }
}

const tools = [
  ['insert', '插入模板'],
  ['template', '将文档存为模板'],
  ['toc', '生成目录'],
  ['find', '查找和替换'],
  ['focus', '专注模式'],
  ['full', '全屏模式'],
]
export function bindEditorTools(editor, toggleFull, withEditor) {
  const { reader, source, title, overlay, signal, request, composing } = editor
  const find = bindFind(editor, withEditor)
  const work = reader.closest('.kb-work')
  function focusMode(enabled) {
    const { selectionStart, selectionEnd, selectionDirection } = source
    work.classList.toggle('kb-focus', enabled)
    if (!source.closest('.kb-draft').hidden) {
      source.focus({ preventScroll: true })
      source.setSelectionRange(selectionStart, selectionEnd, selectionDirection)
    }
  }
  const sizes = [14, 15, 16, 17, 18, 20, 22, 24, 28, 32]
  const choices = {
    readFont: sizes,
    width: [620, 720, 820, 910, 1024, 1200, 1440],
    leading: [1.55, 1.7, 1.85, 2, 2.2],
    font: sizes,
    codeFont: [12, 13, 14, 15, 16, 17, 18, 20, 22, 24],
    density: ['comfortable', 'compact'],
  }
  const defaults = { readFont: 16, width: 820, leading: 1.85, font: 16, codeFont: 14, density: 'comfortable' }
  function apply(key, value) {
    if (!choices[key].includes(value)) value = defaults[key]
    if (key === 'density') document.body.classList.toggle('kb-compact', value === 'compact')
    else reader.style.setProperty('--kb-user-' + key, key === 'leading' ? value : value + 'px')
  }
  for (const key of Object.keys(choices)) apply(key, preference(key, defaults[key]))
  signal.addEventListener(
    'abort',
    () => {
      work.classList.remove('kb-focus')
      for (const key of Object.keys(choices)) reader.style.removeProperty('--kb-user-' + key)
    },
    { once: true },
  )
  let zone
  userZone(request)
    .then((z) => (zone = z))
    .catch(() => {})
  function insert(markdown, original, start, heading) {
    if (signal.aborted) return
    if (source.value !== original || title.value !== heading || composing())
      return toast('文档已变化，请重新选择插入位置')
    withEditor(() => {
      if (source.value !== original || title.value !== heading) return toast('文档已变化，已取消插入')
      try {
        change(editor, start, start, normalize(markdown))
      } catch (e) {
        toast(e.message)
      }
    })
  }
  const openTemplates = () => pickTemplate(editor, insert)
  // 部分浏览器关闭原生对话框时会将输入光标重置为开头，先于后续插入操作恢复选区。
  function preserveSelection() {
    const field = document.activeElement
    if (field !== source && field !== title) return
    const { value, selectionStart, selectionEnd, selectionDirection, scrollTop, scrollLeft } = field
    function restore() {
      if (field.value !== value || composing()) return
      field.setSelectionRange(selectionStart, selectionEnd, selectionDirection)
      field.scrollTop = scrollTop
      field.scrollLeft = scrollLeft
    }
    field.addEventListener('focus', restore, { once: true, signal })
    overlay.dialog.addEventListener('close', () => field.removeEventListener('focus', restore), { once: true, signal })
  }
  function execute(key) {
    if (signal.aborted || composing()) return
    if (key === 'focus') return focusMode(!work.classList.contains('kb-focus'))
    if (key === 'full') return toggleFull()
    if (key === 'find') return find.open()
    if (key === 'toc') {
      try {
        const toc = tableOfContents(chapterTargets(source.value))
        if (!toc) return toast('请先添加 Markdown 标题')
        const at = source.selectionStart
        return insert((at ? '\n\n' : '') + toc + '\n\n', source.value, at, title.value)
      } catch (e) {
        return toast(e.message)
      }
    }
  }
  function show() {
    function select(key, label) {
      const initial = preference(key, defaults[key])
      const options = choices[key].map((n) => {
        const text = key === 'density' ? (n === 'compact' ? '紧凑' : '舒适') : n + (key === 'leading' ? ' 倍' : ' px')
        return `<option value="${n}" ${n === initial ? 'selected' : ''}>${text}</option>`
      })
      return `<label>${label}<select name="${key}">${options.join('')}</select></label>`
    }
    preserveSelection()
    overlay.show(`<section class="kb-edit-tools">
      <div class="kb-heading"><h2>文档工具</h2>${button('cancel', 'x', '关闭')}</div>
      <div class="kb-extra-grid">${tools
        .map(([key, name]) => {
          const active =
            (key === 'focus' && work.classList.contains('kb-focus')) ||
            (key === 'full' && reader.classList.contains('kb-full'))
          return `<button type="button" data-extra="${key}">${active ? '退出' : ''}${name}</button>`
        })
        .join('')}</div>
      <div class="kb-heading"><h3>阅读与编辑</h3><button type="button" data-defaults>恢复默认</button></div>
      <div class="kb-extra-grid kb-typesetting">
        ${select('readFont','阅读字号')}${select('width','阅读宽度')}
        ${select('leading','阅读行距')}${select('density','布局密度')}
        ${select('font','编辑字号')}${select('codeFont','代码字号')}
      </div>
      <small>显示偏好在本机生效，不改变文档内容。</small>
      <details><summary>编辑快捷键</summary>
      <p>Ctrl + S 保存　 Ctrl + Z 撤销　 Ctrl + Y 重做</p>
      <p>Ctrl + B 加粗　 Ctrl + I 斜体　 Ctrl + K 插入链接</p>
      <p>Tab 缩进　 Shift + Tab 取消缩进</p>
      <p>Ctrl + F 查找　 F3 下一个　 Shift + F3 上一个</p>
      <p>行首输入 / 快捷插入　 [[ 选择内链　 Esc 退出</p></details>
      <small>目录按当前标题生成，插入到光标处。阅读时间按约 400 字/分钟估算。</small></section>`)
    const box = overlay.dialog.firstElementChild
    box.onchange = (e) => {
      const { name, value } = e.target
      const next = name === 'density' ? value : Number(value)
      apply(name, next)
      remember(name, next)
    }
    box.querySelector('[data-defaults]').onclick = () => {
      for (const select of box.querySelectorAll('.kb-typesetting select')) {
        select.value = defaults[select.name]
        apply(select.name, defaults[select.name])
        remember(select.name, defaults[select.name])
      }
    }
    box.onclick = (e) => {
      const key = e.target.closest('[data-extra]')?.dataset.extra
      if (!key) return
      if (key === 'insert') return openTemplates()
      if (key === 'template') return editTemplate(editor, { name: title.value, body: source.value })
      overlay.close(false, () => execute(key))
    }
  }
  function shortcut(e) {
    if (e.isComposing || e.keyCode === 229 || composing() || editor.bar.inert || e.altKey) return false
    if ((e.ctrlKey || e.metaKey) && !e.shiftKey && e.key.toLowerCase() === 'f' && reader.contains(e.target)) find.open()
    else if (e.key === 'Escape' && !find.panel.hidden) find.close()
    else if (e.key === 'F3' && !find.panel.hidden) find.act(e.shiftKey ? 'prev' : 'next')
    else if (e.key === 'Escape' && !reader.classList.contains('kb-full') && work.classList.contains('kb-focus'))
      focusMode(false)
    else return false
    e.preventDefault()
    e.stopPropagation()
    return true
  }
  return {
    show,
    shortcut,
    openTemplates,
    currentDate: () => templateValues({ zone }).date,
    hideFind: find.hide,
  }
}

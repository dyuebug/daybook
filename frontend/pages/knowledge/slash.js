import { s } from '../../shared/state.js'
import { formatSelection } from './format.js'

const commands = [
  ['h1', '一级标题', 'H1', 'heading1'],
  ['h2', '二级标题', 'H2', 'heading2'],
  ['h3', '三级标题', 'H3', 'heading3'],
  ['bullet', '无序列表', '•', 'list'],
  ['ordered', '有序列表', '1.', 'list'],
  ['task', '待办清单', '☐', 'todo 任务列表'],
  ['quote', '引用块', '“', 'blockquote'],
  ['rule', '分割线', '—', 'hr'],
  ['table', '表格', '⊞'],
  ['code', '代码块', '<>'],
  ['image', '图片', '◩', 'img'],
  ['file', '附件', '+', 'attachment'],
  ['link', '内部文档链接', '[[', 'wiki 内链'],
  ['date', '当前日期', '日', 'today'],
  ['math', '数学公式', '∑', 'latex'],
  ['mermaid', '流程图', '↳', 'flowchart'],
  ['template', '文档模板', '▤'],
  ['ai', 'AI 助手', '✧', '智能'],
]

export function slashOptions(filter, allowAI) {
  const q = filter.toLowerCase()
  return commands.filter(
    ([id, label, , aliases = '']) =>
      (id !== 'ai' || allowAI) &&
      (label.toLowerCase().includes(q) || [id, ...aliases.split(' ')].some((word) => word.startsWith(q))),
  )
}

// 限定在空行，避免网址、路径、缩进代码及围栏内的斜杠抢占回车。
export function slashTrigger(value, end) {
  if (!end || (value.length > end && value[end] !== '\n')) return
  const line = value.lastIndexOf('\n', end - 1) + 1
  if (end - line > 28) return
  const token = /^ {0,3}\/([A-Za-z0-9\u3400-\u9fff]{0,24})$/.exec(value.slice(line, end))
  if (!token) return
  let fence
  for (const [, run, suffix] of value.slice(0, line).matchAll(/^ {0,3}(`{3,}|~{3,}|\$\$)(.*)$/gm)) {
    if (!fence && (run !== '$$' || !suffix.trim())) fence = run
    else if (fence && run.startsWith(fence) && !suffix.trim()) fence = null
  }
  if (fence) return
  return { start: end - token[1].length - 1, end, filter: token[1] }
}

export function slashAIAllowed(settings, policies, bookId) {
  const policy = policies.find((p) => p.bookId === bookId)
  if (!settings.enabled || !['local', 'selected'].includes(policy?.mode)) return false
  return settings.models.some((m) => m.local || (policy.mode === 'selected' && policy.modelIds?.includes(m.id)))
}

export function slashChange(key, currentDate, prefixText = '') {
  const snippets = {
    math: ['$$\n', 'E = mc^2', '\n$$\n'],
    mermaid: ['```mermaid\n', 'flowchart TD\n  A[开始] --> B[结束]', '\n```\n'],
    link: ['[['],
    image: [''],
    file: [''],
    template: [''],
    ai: [''],
  }
  if (key === 'date') return { text: currentDate() }
  // 紧贴段落时 --- 会被解析成 Setext 标题，沿用工具栏的前置空行。
  if (key === 'rule' && /[^\n]\n {0,3}$/.test(prefixText)) return { text: '\n---\n\n' }
  if (!Object.hasOwn(snippets, key)) return formatSelection(key, '', 0, 0)
  const [prefix, body = '', suffix = ''] = snippets[key]
  return { text: prefix + body + suffix, from: prefix.length, to: prefix.length + body.length }
}

export function bindSlash({ reader, source, signal, request, composing, current, openTemplates, currentDate, openAI }) {
  const menu = document.createElement('div')
  menu.className = 'kb-slash'
  menu.id = 'kb-slash-options'
  menu.hidden = true
  menu.setAttribute('role', 'listbox')
  menu.setAttribute('aria-label', '快捷插入，输入关键词筛选，方向键选择，回车插入')
  source.after(menu)
  const controls = source.getAttribute('aria-controls')
  let token,
    selected = 0,
    permission

  function dismiss() {
    if (!token) return
    token = null
    permission = null
    menu.hidden = true
    if (controls) source.setAttribute('aria-controls', controls)
    else source.removeAttribute('aria-controls')
    if (source.getAttribute('aria-activedescendant')?.startsWith('kb-slash-'))
      source.removeAttribute('aria-activedescendant')
  }
  function valid(t) {
    return (
      t &&
      t === token &&
      !signal.aborted &&
      !composing() &&
      !source.disabled &&
      !source.readOnly &&
      document.activeElement === source &&
      source.selectionStart === t.end &&
      source.selectionEnd === t.end &&
      source.value === t.value
    )
  }
  function select(index) {
    const buttons = menu.children
    buttons[selected]?.setAttribute('aria-selected', 'false')
    selected = (index + buttons.length) % buttons.length
    const button = buttons[selected]
    button.setAttribute('aria-selected', 'true')
    source.setAttribute('aria-activedescendant', button.id)
    button.scrollIntoView({ block: 'nearest' })
  }
  function option([id, label, mark]) {
    const button = document.createElement('button')
    button.type = 'button'
    button.tabIndex = -1
    button.id = 'kb-slash-' + id
    button.dataset.slash = id
    button.setAttribute('role', 'option')
    button.setAttribute('aria-selected', 'false')
    const badge = document.createElement('span')
    badge.setAttribute('aria-hidden', 'true')
    badge.textContent = mark
    button.append(badge, label)
    return button
  }
  function show(options) {
    if (!options.length) return
    menu.replaceChildren(...options.map(option))
    menu.hidden = false
    source.setAttribute('aria-controls', menu.id)
    select(0)
  }
  function canCheckAI() {
    return s.local && openAI && !reader.closest('.kb-cached') && navigator.onLine !== false
  }
  function suggest(event) {
    if (
      signal.aborted ||
      composing() ||
      event?.isComposing ||
      source.readOnly ||
      source.disabled ||
      document.activeElement !== source ||
      source.selectionStart !== source.selectionEnd ||
      ['insertFromPaste', 'insertFromDrop', 'historyUndo', 'historyRedo'].includes(event?.inputType)
    )
      return dismiss()
    const next = slashTrigger(source.value, source.selectionStart)
    if (!next) return dismiss()
    const options = slashOptions(next.filter, true)
    const ai = options.find(([id]) => id === 'ai')
    const normal = options.filter((item) => item !== ai)
    if (!normal.length && !(ai && canCheckAI())) return dismiss()
    const pending = permission
    dismiss()
    const t = (token = { ...next, value: source.value })
    show(normal)
    // 每次打开只读一次本机配置与知识库许可，迟到的响应不能重新打开已关闭的菜单。
    if (!ai || !canCheckAI()) return
    permission =
      pending ||
      Promise.all([request('ai/settings'), request('ai/policies')])
        .then(([settings, policies]) => slashAIAllowed(settings, policies, current().bookId))
        .catch(() => false)
    permission.then((allowed) => {
      if (!valid(t)) return
      if (!allowed || !canCheckAI()) {
        if (!normal.length) dismiss()
      } else if (normal.length) menu.append(option(ai))
      else show([ai])
    })
  }
  function choose(key) {
    if (!valid(token) || (key === 'ai' && !canCheckAI())) return dismiss()
    const { start, end } = token
    const { text, from = text.length, to = from } = slashChange(key, currentDate, source.value.slice(0, start))
    dismiss()
    source.setSelectionRange(start, end)
    if (!source.ownerDocument.execCommand?.(text ? 'insertText' : 'delete', false, text)) {
      source.setRangeText(text, start, end, 'end')
      source.dispatchEvent(new Event('input', { bubbles: true }))
    }
    source.setSelectionRange(start + from, start + to)
    if (key === 'image' || key === 'file') reader.querySelector('[data-upload=' + key + ']')?.click()
    if (key === 'template') openTemplates()
    if (key === 'ai') openAI()
  }
  window.addEventListener(
    'keydown',
    (e) => {
      if (!token || e.target !== source || e.isComposing || e.keyCode === 229 || e.ctrlKey || e.metaKey || e.altKey)
        return
      if (!valid(token)) return dismiss()
      if (menu.hidden || e.shiftKey || !['Escape', 'Enter', 'ArrowUp', 'ArrowDown'].includes(e.key)) return
      e.preventDefault()
      e.stopImmediatePropagation()
      if (e.key === 'Escape') dismiss()
      else if (e.key === 'Enter') choose(menu.children[selected].dataset.slash)
      else select(selected + (e.key === 'ArrowUp' ? -1 : 1))
    },
    { capture: true, signal },
  )
  source.addEventListener('input', suggest, { signal })
  source.addEventListener('compositionstart', dismiss, { signal })
  source.addEventListener('compositionend', () => queueMicrotask(suggest), { signal })
  source.addEventListener('blur', dismiss, { signal })
  document.addEventListener(
    'selectionchange',
    () => {
      if (token && !valid(token)) dismiss()
    },
    { signal },
  )
  document.addEventListener(
    'pointerdown',
    (e) => {
      if (token && !menu.contains(e.target)) dismiss()
    },
    { signal },
  )
  menu.onpointerdown = (e) => {
    if (e.target.closest('button')) e.preventDefault()
  }
  menu.onclick = (e) => {
    const button = e.target.closest('button')
    if (button) choose(button.dataset.slash)
  }
  signal.addEventListener(
    'abort',
    () => {
      dismiss()
      menu.remove()
    },
    { once: true },
  )
  return dismiss
}

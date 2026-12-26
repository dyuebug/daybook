import { icon } from '../../shared/ui.js'

const groups = [
  [
    ['undo', 'undo-2', '撤销', 'Ctrl+Z'],
    ['redo', 'redo-2', '重做', 'Ctrl+Y'],
  ],
  [
    ['heading'],
    ['bold', 'bold', '加粗', 'Ctrl+B'],
    ['italic', 'italic', '斜体', 'Ctrl+I'],
    ['strike', 'strikethrough', '删除线'],
  ],
  [
    ['quote', 'quote', '引用'],
    ['ordered', 'list-ordered', '有序列表'],
    ['bullet', 'list', '无序列表'],
    ['task', 'list-todo', '任务列表'],
  ],
  [
    ['rule', 'minus', '分割线'],
    ['link', 'link-2', '插入链接', 'Ctrl+K'],
    ['table', 'table', '插入表格'],
    ['code', 'code', '代码块'],
  ],
  [
    ['indent', 'indent-increase', '缩进', 'Tab'],
    ['outdent', 'indent-decrease', '取消缩进', 'Shift+Tab'],
  ],
]

function control([command, glyph, label, shortcut]) {
  if (command === 'heading') {
    const levels = [1, 2, 3, 4, 5, 6].map((n) => `<option value="h${n}">标题 ${n}</option>`)
    return `<select data-format="heading" aria-label="标题级别">
      <option value="" disabled selected>标题</option>
      <option value="paragraph">正文</option>${levels.join('')}
    </select>`
  }
  const title = shortcut ? label + ' (' + shortcut + ')' : label
  return `<button type="button" data-format="${command}" aria-label="${label}" title="${title}">${icon(glyph, 17)}</button>`
}

export function toolbar() {
  return `<div class="kb-format" role="group" aria-label="Markdown 格式">${groups
    .map((group) => group.map(control).join(''))
    .join('<i aria-hidden="true"></i>')}</div>`
}

// start/end 为替换区间，from/to 为替换后的选区，均使用 textarea 的 UTF-16 偏移。
function change(start, end, text, offset = text.length, length = 0) {
  return { start, end, text, from: start + offset, to: start + offset + length }
}

const markers = {
  bullet: /^[-+*] (?!\[[ xX]\] )/,
  ordered: /^\d+[.)] /,
  task: /^[-+*] \[[ xX]\] /,
  quote: /^> ?/,
}

function lines(command, value, start, end) {
  const first = start === 0 ? 0 : value.lastIndexOf('\n', start - 1) + 1
  // 选区截止到下一行行首时，不修改该行。
  const next = value.indexOf('\n', end > start ? end - 1 : end)
  const last = next < 0 ? value.length : next
  const rows = value.slice(first, last).split('\n')
  const prefix = { quote: '> ', bullet: '- ', task: '- [ ] ' }[command]
  const clear = markers[command] && rows.every((row) => markers[command].test(row.trimStart()))
  const updated = rows.map((row, i) => {
    if (command === 'indent') return '  ' + row
    if (command === 'outdent') return row.replace(/^(?:\t| {1,2})/, '')
    if (command === 'quote') return clear ? row.replace(/^(\s*)> ?/, '$1') : prefix + row
    if (markers[command]) {
      const marker = clear ? '' : prefix || i + 1 + '. '
      return row.replace(/^(\s*)(?:[-+*] (?:\[[ xX]\] )?|\d+[.)] )?/, '$1' + marker)
    }
    const heading = command === 'paragraph' ? '' : '#'.repeat(Number(command[1])) + ' '
    return heading + row.replace(/^#{1,6}(?:[ \t]+|$)/, '')
  })
  const text = updated.join('\n')
  if (start !== end) return change(first, last, text, 0, text.length)
  const caret = Math.max(0, start - first + text.length - rows[0].length)
  return change(first, last, text, caret)
}

export function formatSelection(command, value, start, end) {
  const selected = value.slice(start, end)
  if (command === 'indent' && start === end) return change(start, end, '  ')
  const mark = { bold: '**', italic: '*', strike: '~~' }[command]
  if (mark) {
    const left = start - mark.length
    // 双星号是粗体，不应被当成已有的斜体。
    const boldOnly = command === 'italic' && value.startsWith('**', end) && !value.startsWith('***', end)
    if (!boldOnly && left >= 0 && value.slice(left, start) === mark && value.startsWith(mark, end)) {
      return change(left, end + mark.length, selected, 0, selected.length)
    }
    const label = selected || '文字'
    return change(start, end, mark + label + mark, mark.length, label.length)
  }
  if (command === 'link') {
    const label = (selected || '链接文字').replace(/([\[\]])/g, '\\$1')
    const url = 'https://'
    return change(start, end, '[' + label + '](' + url + ')', label.length + 3, url.length)
  }
  if (command === 'code') {
    const longest = (selected.match(/`+/g) || []).reduce((n, run) => Math.max(n, run.length), 2)
    const fence = '`'.repeat(longest + 1)
    const prefix = (start && value[start - 1] !== '\n' ? '\n' : '') + fence + '\n'
    const suffix = (selected.endsWith('\n') ? '' : '\n') + fence + '\n'
    return change(start, end, prefix + selected + suffix, prefix.length, selected.length)
  }
  if (command === 'table' || command === 'rule') {
    const gap = end && value[end - 1] !== '\n' ? '\n\n' : end ? '\n' : ''
    if (command === 'rule') return change(end, end, gap + '---\n\n')
    return change(end, end, gap + '| 列一 | 列二 |\n| --- | --- |\n| 内容 | 内容 |\n\n', gap.length + 2, 2)
  }
  return lines(command, value, start, end)
}

export function bindFormat(bar, source, signal, composing) {
  let selection
  function run(command) {
    if (!command || composing() || source.disabled || source.readOnly) return
    const saved = selection
    selection = null
    source.focus({ preventScroll: true })
    if (saved && source.value === saved.value)
      source.setSelectionRange(saved.start, saved.end, saved.direction)
    if (command === 'undo' || command === 'redo') {
      source.ownerDocument.execCommand?.(command)
      return
    }
    const { start, end, text, from, to } = formatSelection(
      command,
      source.value,
      source.selectionStart,
      source.selectionEnd,
    )
    if (source.value.slice(start, end) === text) return
    source.setSelectionRange(start, end)
    // 原生命令让工具栏操作与键盘输入共用撤销栈，未实现该命令时直接替换选区。
    if (!source.ownerDocument.execCommand?.('insertText', false, text)) {
      source.setRangeText(text, start, end)
      source.dispatchEvent(new Event('input', { bubbles: true }))
    }
    source.setSelectionRange(from, to)
  }

  bar.addEventListener(
    'pointerdown',
    (event) => {
      // Android 弹出原生标题选择器时可能丢焦；仅在正文未变时还原按下前的选区。
      selection = !composing() && event.target.closest('[data-format]')
        ? { value: source.value, start: source.selectionStart, end: source.selectionEnd, direction: source.selectionDirection }
        : null
      if (composing() || event.target.closest('button')) event.preventDefault()
    },
    { signal },
  )
  const forget = () => { selection = null }
  bar.addEventListener('pointercancel', forget, { signal })
  source.addEventListener('input', forget, { signal })
  source.addEventListener('keydown', forget, { signal })
  source.addEventListener('focus', forget, { signal })
  bar.addEventListener('click', (event) => run(event.target.closest('button')?.dataset.format), { signal })
  bar.addEventListener(
    'change',
    (event) => {
      run(event.target.value)
      event.target.value = ''
    },
    { signal },
  )
  source.addEventListener(
    'keydown',
    (event) => {
      if (event.altKey) return
      const modifier = event.ctrlKey || event.metaKey
      const key = event.key.toLowerCase()
      const command = modifier
        ? { b: 'bold', i: 'italic', k: 'link', z: event.shiftKey ? 'redo' : 'undo', y: 'redo' }[key]
        : key === 'tab'
          ? event.shiftKey
            ? 'outdent'
            : 'indent'
          : null
      if (!command) return
      event.stopPropagation()
      if (event.isComposing || composing() || event.keyCode === 229) return
      if ((command === 'undo' || command === 'redo') && !source.ownerDocument.execCommand) return
      event.preventDefault()
      run(command)
    },
    { signal },
  )
}

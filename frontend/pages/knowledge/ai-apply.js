import { toast } from '../../app/dialog.js'
import { content, same, validate } from './autosave.js'
import { readLatest } from './recovery.js'
import { editPlan } from './ai-writing.js'

export function unchanged(editor, snapshot) {
  const { signal, title, source, pending, current } = editor
  return !signal.aborted && !pending() && current().id === snapshot.doc.id &&
    current().revision === snapshot.doc.revision && source.value === snapshot.body && title.value === snapshot.title
}

export async function checkOriginal(editor, snapshot) {
  const remote = await readLatest(editor.request, snapshot.doc)
  if (!unchanged(editor, snapshot) || remote.revision !== snapshot.doc.revision || !same(remote, snapshot.doc))
    throw new Error('文档已变化，请复制结果并重新打开文档后核对。')
}

// 删减原文时提醒检查链接、围栏与附件。只比较源码，不读取链接或下载任何文件。
function losesMarkup(before, after) {
  const pattern = /assets\/[a-f0-9]{32}\.\w+|\]\([^)\n]+\)|\[\[[^\n]+?\]\]|^[ \t]*(?:`{3,}|~{3,})/gm
  const counts = new Map()
  for (const item of after.match(pattern) || []) counts.set(item, (counts.get(item) || 0) + 1)
  for (const item of before.match(pattern) || []) {
    if (!counts.get(item)) return true
    counts.set(item, counts.get(item) - 1)
  }
  return false
}

export function prepareChange(editor, snapshot, kind) {
  const { doc, body, title, start, end, result } = snapshot
  const isTitle = kind === 'use-title'
  const field = isTitle ? editor.title : editor.source
  const plan = isTitle
    ? { start: 0, end: title.length, text: result.trim().replace(/^#+\s+/, '') }
    : editPlan(kind, body, start, end, result)
  const original = field.value
  const expected = original.slice(0, plan.start) + plan.text + original.slice(plan.end)
  if (original === expected) throw new Error('应用后没有变化')
  validate(content(doc, isTitle ? expected : title, isTitle ? body : expected))
  if (kind === 'replace' && losesMarkup(body, expected) &&
      !confirm('部分链接、附件引用或代码围栏可能丢失。确定已核对差异并替换选区？')) return
  // dialog 关闭后浏览器才允许焦点回到编辑器。期间可能切换文档或收到新的保存结果。
  editor.overlay.close(false, () => {
    if (!unchanged(editor, snapshot)) return toast('文档已变化，已取消应用')
    editor.edit()
    field.focus({ preventScroll: true })
    field.setSelectionRange(plan.start, plan.end)
    // 与格式工具栏共用系统撤销栈，避免改写 textarea.value 清空已有撤销记录。
    try { document.execCommand?.('insertText', false, plan.text) } catch {}
    if (field.value === original) {
      field.setRangeText(plan.text, plan.start, plan.end, 'end')
      field.dispatchEvent(new Event('input', { bubbles: true }))
      fallbackUndo(editor, field, original, expected)
    }
    // 走保存队列的手动路径，保留变更前版本。失败仍由原有草稿/冲突机制接管。
    editor.save()
  })
}

// 缺少原生 insertText 支持的 WebView 只在内容仍是本次应用结果时提供一步回退。
export function fallbackUndo(editor, field, original, expected, label = '撤销 AI') {
  const undo = document.createElement('button')
  undo.type = 'button'
  undo.textContent = label
  const clean = () => {
    undo.remove()
    field.removeEventListener('input', clean)
    field.removeEventListener('keydown', shortcut, true)
    editor.signal.removeEventListener('abort', clean)
  }
  function revert() {
    if (editor.composing() || field.value !== expected) return
    clean()
    field.setRangeText(original, 0, field.value.length, 'end')
    field.dispatchEvent(new Event('input', { bubbles: true }))
    field.focus()
  }
  function shortcut(event) {
    if (event.isComposing || event.shiftKey || !(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== 'z') return
    event.preventDefault()
    event.stopImmediatePropagation()
    revert()
  }
  undo.onclick = revert
  editor.bar.prepend(undo)
  editor.signal.addEventListener('abort', clean, { once: true })
  field.addEventListener('input', clean)
  field.addEventListener('keydown', shortcut, true)
}

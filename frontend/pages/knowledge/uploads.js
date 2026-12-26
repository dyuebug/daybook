import { api } from '../../shared/api.js'

export async function sendAttachment(doc, file, signal) {
  if (globalThis.navigator?.onLine === false) throw new Error('离线时无法上传附件，请联网后重试。')
  const form = new FormData()
  form.append('documentId', doc.id)
  form.append('instanceId', doc.instanceId)
  form.append('userId', doc.userId)
  form.append('file', file)
  const result = await api('knowledge/attachments/upload', form, undefined, signal)
  return markdownFile(result)
}

export function markdownFile(result) {
  if (!/^assets\/[a-f0-9]{32}\.[a-z0-9]+$/.test(result.path)) throw new Error('附件地址无效，请重新上传')
  const label = result.name.replace(/([\\[\]*_`<>~|])/g, '\\$1')
  return (result.mime.startsWith('image/') ? '!' : '') + '[' + label + '](' + result.path + ')'
}

// 锚点和 textarea 选区均使用 UTF-16 偏移。连续相同字符中以输入后的光标区分改动位置。
function track(items, before, after, caret) {
  if (before === after) return
  let start = 0
  const delta = after.length - before.length
  const limit = Math.min(before.length, caret - Math.max(0, delta))
  while (start < limit && before[start] === after[start]) start++
  let end = before.length
  while (end > start && end + delta > start && before[end - 1] === after[end + delta - 1]) end--
  for (const item of items) {
    if (item.at > start) item.at = item.at >= end ? item.at + delta : start
  }
}

// 异步返回时只插入引用，保留当前选区、滚动和焦点。已有文字（包括所选内容）不能被覆盖。
function insert(source, at, text) {
  const { selectionStart, selectionEnd, selectionDirection, scrollTop } = source
  const move = (n) => (n >= at ? n + text.length : n)
  const doc = source.ownerDocument
  if (doc.activeElement === source) source.setSelectionRange(at, at)
  if (doc.activeElement !== source || !doc.execCommand?.('insertText', false, text)) {
    source.setRangeText(text, at, at)
    source.dispatchEvent(new Event('input', { bubbles: true }))
  }
  source.setSelectionRange(move(selectionStart), move(selectionEnd), selectionDirection)
  source.scrollTop = scrollTop
}

export function uploadQueue(source, send, notify, signal, composing) {
  const items = new Set()
  let previous,
    active,
    inserting = false
  function changed() {
    if (!items.size || inserting) return
    track(items, previous, source.value, source.selectionStart)
    previous = source.value
  }
  function remove(item, inserted = false) {
    items.delete(item)
    if (!items.size) previous = undefined
    notify(item, '', inserted)
  }
  function flush() {
    if (signal.aborted || composing()) return
    for (const item of items) {
      if (!item.markdown) continue
      const { at, markdown } = item
      const prefix = at && source.value[at - 1] !== '\n' ? '\n' : ''
      const text = prefix + markdown + '\n'
      inserting = true
      try {
        insert(source, at, text)
      } finally {
        inserting = false
      }
      // 同一位置按选择顺序排列，失败项重试后仍能插回其余附件之前。
      let later = false
      for (const other of items) {
        if (other === item) later = true
        else if (other.at > at) other.at += text.length
        else if (other.at === at) other.at += later ? text.length : prefix.length
      }
      previous = source.value
      remove(item, true)
    }
  }
  async function run() {
    if (signal.aborted || active) return
    const item = Array.from(items).find((row) => !row.failed && !row.markdown)
    if (!item) return
    active = item
    const controller = new AbortController()
    item.controller = controller
    notify(item, '上传中…')
    try {
      const markdown = await send(item.file, controller.signal)
      if (controller.signal.aborted) return
      item.markdown = markdown
      notify(item, '已上传，等待插入')
      flush()
    } catch (error) {
      if (controller.signal.aborted) return
      item.failed = true
      const message =
        error.message === 'PAIR' ? '配对已失效' : error instanceof TypeError ? '请联网后重试上传' : error.message
      notify(item, '上传失败 · ' + message)
    } finally {
      active = null
      run()
    }
  }
  function add(files, at = source.selectionEnd) {
    if (signal.aborted || !files.length) return
    if (!items.size) previous = source.value
    for (const file of files) {
      const invalid = file.size > 32 * 1024 * 1024 || file.size === 0
      const item = { file, at, invalid, failed: invalid }
      items.add(item)
      notify(item, invalid ? '上传失败 · 请选择非空且不超过 32 MiB 的文件' : '等待上传')
    }
    run()
  }
  function cancel(item) {
    item.controller?.abort()
    remove(item)
  }
  function retry(item) {
    item.failed = false
    notify(item, '等待上传')
    run()
  }
  function clear() {
    for (const item of items) cancel(item)
  }
  source.addEventListener('input', changed, { signal })
  signal.addEventListener('abort', clear, { once: true })
  return { add, retry, cancel, clear, flush, pending: () => items.size > 0 }
}

const images = 'image/jpeg,image/png,image/gif,image/webp'
const pickers = [
  [
    'image',
    '上传图片',
    images,
    '<rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8" cy="8" r="1.5"/><path d="m4 19 6-6 3 3 4-5 4 5"/>',
  ],
  [
    'file',
    '上传附件',
    images + ',.pdf,.txt,.md,.markdown,.doc,.docx,.xls,.xlsx,.zip',
    '<path d="m20 11-8.5 8.5a5.7 5.7 0 0 1-8-8L12 3a4 4 0 0 1 5.7 5.7L9 17.4a2 2 0 1 1-2.8-2.8L14 7"/>',
  ],
  ['camera', '拍照上传', 'image/*', '<path d="M3 6h4l2-3h6l2 3h4v14H3Z"/><circle cx="12" cy="13" r="4"/>'],
]

export function bindUploads({ reader, source, bar, signal, composing, send, onChange, onInserted }) {
  const notices = reader.querySelector('.kb-notices')
  let uploadId = 0
  function notify(item, message, inserted) {
    if (!message) item.row.remove()
    else {
      if (!item.row) {
        const row = document.createElement('div')
        row.className = 'kb-upload'
        row.innerHTML =
          '<span role="status"></span><button type="button">重试</button><button type="button">取消</button>'
        const [retry, cancel] = row.querySelectorAll('button')
        row.firstElementChild.id = 'kb-upload-' + ++uploadId
        retry.setAttribute('aria-describedby', row.firstElementChild.id)
        cancel.setAttribute('aria-describedby', row.firstElementChild.id)
        retry.onclick = () => queue.retry(item)
        cancel.onclick = () => queue.cancel(item)
        item.row = row
        notices.append(row)
      }
      const label = item.row.firstElementChild
      label.style.overflowWrap = 'anywhere'
      label.textContent = item.file.name + ' · ' + message
      item.row.querySelector('button').hidden = !item.failed || item.invalid
    }
    if (!signal.aborted) onChange?.()
    if (inserted && !signal.aborted && !queue.pending()) onInserted?.()
  }
  const queue = uploadQueue(source, send, notify, signal, composing)
  const divider = document.createElement('i')
  divider.setAttribute('aria-hidden', 'true')
  bar.prepend(divider)
  for (const [key, title, accept, symbol] of pickers) {
    const button = document.createElement('button')
    button.type = 'button'
    button.dataset.upload = key
    button.title = title
    button.setAttribute('aria-label', title)
    button.innerHTML = `<svg width="17" height="17" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">${symbol}</svg>`
    const input = document.createElement('input')
    input.type = 'file'
    input.hidden = true
    input.accept = accept
    input.dataset.picker = key
    if (key === 'camera') {
      input.setAttribute('capture', 'environment')
      button.className = 'kb-handheld'
    } else input.multiple = true
    let at
    button.addEventListener(
      'click',
      () => {
        if (composing() || bar.inert) return
        at = source.selectionEnd
        input.click()
      },
      { signal },
    )
    input.addEventListener(
      'change',
      () => {
        queue.add(input.files, at)
        input.value = ''
        at = undefined
      },
      { signal },
    )
    divider.before(button)
    reader.append(input)
  }
  source.addEventListener(
    'paste',
    (event) => {
      const data = event.clipboardData
      if (!data) return
      const files = data.files.length ? Array.from(data.files) : Array.from(data.items, (item) => item.getAsFile())
      const pictures = files.filter((file) => file?.type.startsWith('image/'))
      if (!pictures.length) return
      event.preventDefault()
      queue.add(pictures)
    },
    { signal },
  )
  for (const type of ['dragenter', 'dragover']) {
    source.addEventListener(
      type,
      (event) => {
        if (!event.dataTransfer?.types.includes('Files')) return
        event.preventDefault()
        event.dataTransfer.dropEffect = 'copy'
      },
      { signal },
    )
  }
  source.addEventListener(
    'drop',
    (event) => {
      if (!event.dataTransfer?.files.length) return
      event.preventDefault()
      queue.add(event.dataTransfer.files)
    },
    { signal },
  )
  // 等待编辑器结束组词并接收最后一条 input 后，再插入已上传的文件。
  reader.addEventListener('compositionend', () => setTimeout(queue.flush, 0), { signal })
  return queue
}

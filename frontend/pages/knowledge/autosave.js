export const normalize = (value) => value.replace(/\r\n?/g, '\n')

// 仅修改标题时不触碰正文。编辑统一 CRLF 的文档也沿用原换行格式。
export function content(doc, title, text) {
  const crlf = doc.body.includes('\r\n') && !/\r(?!\n)|(?<!\r)\n/.test(doc.body)
  const body = text === normalize(doc.body) ? doc.body : crlf ? text.replaceAll('\n', '\r\n') : text
  return { title: title.trim(), body }
}

export function same(a, b) {
  return a.title === b.title && a.body === b.body
}

export function sameDraft(a, b) {
  return a.title === b.title && normalize(a.body) === normalize(b.body)
}

export function validate({ title, body }) {
  if (!title || /\p{Cc}/u.test(title) || Array.from(title).length > 200)
    throw new Error('请填写 1 至 200 个字符的文档标题，不能含控制字符')
  if (body.includes('\0')) throw new Error('正文不能包含空字符')
  if (new TextEncoder().encode(body).length > 2 * 1024 * 1024) throw new Error('文档正文不能超过 2 MiB')
}

// 队列只记录保存意图，真正开始请求时再读取最新内容和基线 revision。
export function saveQueue(send, signal, delay = 1500) {
  let timer,
    active = false,
    queued
  function cancel() {
    clearTimeout(timer)
    queued = undefined
  }
  async function flush(auto = false) {
    clearTimeout(timer)
    if (signal.aborted) return
    if (active) {
      queued = queued === false ? false : auto
      return
    }
    active = true
    try {
      await send(auto)
    } finally {
      active = false
      const pending = queued
      queued = undefined
      if (pending !== undefined && !signal.aborted) void flush(pending)
    }
  }
  function input() {
    clearTimeout(timer)
    if (queued !== false) {
      queued = undefined
      timer = setTimeout(() => flush(true), delay)
    }
  }
  signal.addEventListener('abort', cancel, { once: true })
  return { cancel, input, flush }
}

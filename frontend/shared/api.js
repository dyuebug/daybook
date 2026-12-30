import { s } from './state.js'

let token = ''
// 绑定页面第一次读取的知识库实例。旧标签页不能自动切换到恢复后的实例。
let knowledgeInstance = ''
let knowledgeOwner
let sessionVersion = 0
export const knowledgeScope = () => knowledgeOwner

function forgetKnowledge() {
  sessionVersion++
  knowledgeOwner = undefined
  globalThis.dispatchEvent?.(new Event('daybook:knowledge-invalid'))
}

// 其他标签页断开或更换配对时，立即锁定旧会话，保留未同步的 IndexedDB 草稿。
globalThis.addEventListener?.('storage', (e) => {
  if (token && (e.key === 'pair' || e.key === null) && e.newValue !== token) {
    unpair(false)
    if (location.hash.startsWith('#knowledge')) location.reload()
  }
})

// 日历只在明确访问知识库投影或关联时沿用当前知识库实例。
function needsKnowledge(path,body) {
  if (path.split('?')[0] === 'links') return body?.knowledge === true || new URLSearchParams(path.split('?')[1]).get('knowledge') === '1'
  if (path === 'discover') return ['document','annotation'].includes(body?.source)
  if (path.startsWith('knowledge/') || /^tasks\/\d+\/documents(?:\?|$)/.test(path)) return true
  if (!path.startsWith('calendar/')) return false
  const [route,params]=path.split('?')
  if (route==='calendar/search') return body?.sources?.split(',').includes('knowledge')
  if (route.startsWith('calendar/relations/')) return body?.kind==='knowledge'
  const query=new URLSearchParams(params)
  if (route==='calendar/relations') return query.get('knowledge')==='1'
  return query.get('sources')?.split(',').includes('knowledge')
}

function request(path, body, { pair, signal, instance } = {}) {
  const multipart = body instanceof FormData
  const headers = { 'X-Daybook': '1' }
  const expected = instance || (s.page === 'home' && s.instance)
  if (expected && path !== 'info') headers['X-Daybook-Instance'] = expected
  if (knowledgeInstance && needsKnowledge(path,body)) headers['X-KB-Instance'] = knowledgeInstance
  if (!multipart) headers['Content-Type'] = 'application/json'
  if (pair) headers.Authorization = 'Bearer ' + pair
  return fetch('/api/' + path, {
    method: body ? 'POST' : 'GET',
    keepalive:
      (path === 'health' && body?.action === 'drink') ||
      (path === 'save' && body.kind === 'water' && !body.body) ||
      (path === 'knowledge/recent/visit' && body?.position !== undefined),
    headers,
    body: multipart ? body : body ? JSON.stringify(body) : undefined,
    signal,
  })
}

export async function api(path, body, pair = token, signal, onDelta, instance) {
  const session = sessionVersion
  const res = await request(path, body, { pair, signal, instance })
  if ((!body || path==='discover') && signal?.aborted) throw new DOMException('读取已取消', 'AbortError')
  if (res.status === 401) {
    if (session === sessionVersion) {
      forgetKnowledge()
      globalThis.dispatchEvent?.(new Event('daybook:unpair'))
    }
    throw new Error('PAIR')
  }
  const streaming = onDelta && res.ok && res.headers.get('Content-Type')?.startsWith('text/event-stream')
  const data = streaming ? null : await res.json()
  // 解析响应体期间也可能被切页取消，不能再写入知识库身份。
  if ((!body || path==='discover') && signal?.aborted) throw new DOMException('读取已取消', 'AbortError')
  if (needsKnowledge(path,body)) {
    if (session !== sessionVersion) throw new Error('登录状态已改变，请重新加载。')
    const instance = res.headers?.get?.('X-KB-Instance')
    if (data?.code === 'SCOPE_CONFLICT' || (instance && knowledgeInstance && instance !== knowledgeInstance)) {
      forgetKnowledge()
      throw Object.assign(new Error('知识库实例已改变，请保留草稿后刷新。'), { status: 409, code: 'SCOPE_CONFLICT' })
    }
    if (instance) knowledgeInstance = instance
    // 同一登录和实例内保持作用域对象稳定，退出登录或切换实例时仍由 forgetKnowledge 失效。
    if (res.ok && data?.userId && data.instanceId === instance &&
        (knowledgeOwner?.userId !== data.userId || knowledgeOwner?.instanceId !== instance))
      knowledgeOwner = { instanceId: instance, userId: data.userId }
  }
  if (!res.ok) throw Object.assign(new Error(data.error || '保存失败，请重试'), { status: res.status, code: data.code })
  if (streaming) return readGeneration(res.body, onDelta, session)
  if (onDelta && body?.stream) throw new Error('未收到预期的流式响应')
  return data
}

// 服务端每条 SSE 事件只有一行 JSON。分块可能落在汉字、换行或事件中间。
async function readGeneration(body, onDelta, session) {
  const reader = body.getReader()
  const decoder = new TextDecoder('utf-8', { fatal: true })
  let pending = '', text = ''
  try {
    while (true) {
      const chunk = await reader.read()
      if (session !== sessionVersion) throw new Error('登录状态已改变，请重新加载。')
      if (chunk.done) throw new Error('生成中断，未收到完成标记')
      const events = (pending + decoder.decode(chunk.value, { stream: true })).split(/\r?\n\r?\n/)
      pending = events.pop()
      for (const event of events) {
        const parts = /^event: (delta|done|error)\r?\ndata: (.+)$/.exec(event)
        if (!parts) throw new Error('生成响应格式错误')
        const payload = JSON.parse(parts[2])
        if (parts[1] === 'error') throw new Error(payload.error || '生成失败')
        if (parts[1] === 'done') return { text, usage: payload.usage, ...(payload.turn ? { turn: payload.turn, sessionId: payload.sessionId } : {}) }
        if (typeof payload.text !== 'string') throw new Error('生成响应格式错误')
        text += payload.text
        onDelta(payload.text)
      }
    }
  } finally {
    reader.cancel().catch(() => {})
  }
}

export async function download(path, filename, signal, body = null) {
  const res = await request(path, body, { pair: token, signal })
  if (res.status === 401) throw new Error('PAIR')
  if (!res.ok) throw new Error((await res.json()).error || '下载失败')
  const link = document.createElement('a')
  const blob = await res.blob()
  if (signal?.aborted) throw new DOMException('已取消下载', 'AbortError')
  link.href = URL.createObjectURL(blob)
  link.download = filename
  link.click()
  setTimeout(() => URL.revokeObjectURL(link.href), 60000)
}

// 认证附件以 Blob URL 在文档生命周期内使用，避免把配对凭证暴露给图片地址。
export async function attachmentBlob(path, signal) {
  const res = await request(path, null, { pair: token, signal })
  if (res.status === 401) throw new Error('PAIR')
  if (!res.ok) {
    let message = '附件读取失败'
    try {
      message = (await res.json()).error || message
    } catch {}
    throw Object.assign(new Error(message), { status: res.status })
  }
  return res.blob()
}

function savedPair() {
  try {
    return localStorage.getItem('pair') || ''
  } catch {
    // 浏览器禁止存储时仍可访问本机。无凭据请求仍须由服务端鉴权。
    return ''
  }
}

export async function startSession(code = savedPair()) {
  const pair = code.trim()
  const info = await api('info', undefined, pair)
  forgetKnowledge()
  knowledgeInstance = ''
  token = info.local ? '' : pair
  if (token) localStorage.setItem('pair', token)
  return info
}

export function unpair(remove = true) {
  globalThis.dispatchEvent?.(new Event('daybook:unpair'))
  forgetKnowledge()
  knowledgeInstance = ''
  token = ''
  if (remove) localStorage.removeItem('pair')
}

export const calendarURL = (feed) => location.origin + '/calendar/' + feed + '.ics'
export const records = (day, kind = '', offset = 0, q = '', signal) =>
  api('list?' + new URLSearchParams({ day, kind, offset, q }), null, undefined, signal)
export const metrics = (from, to, signal) => api('metrics?' + new URLSearchParams({ from, to }), null, undefined, signal)
export const ledgerSummary = (from, to) => api('ledger?' + new URLSearchParams({ from, to }))

// 先推送绑定码，通过测试后，助手返回一次性确认凭证，自定义机器人返回 OpenID。
export async function bindQQ(credentials, signal, onCode) {
  const res = await request('qq/bind', credentials, { signal })
  if (!res.ok) throw new Error((await res.json()).error || '无法开始绑定，请重试')
  let pending = ''
  let ready = false
  for await (const chunk of res.body.pipeThrough(new TextDecoderStream())) {
    const lines = (pending + chunk).split('\n')
    pending = lines.pop()
    for (const line of lines) {
      if (!line.trim()) continue
      const { error, code, openID, ticket } = JSON.parse(line)
      if (error) throw new Error(error)
      if (!ready && typeof code === 'string' && /^\d{8}$/.test(code)) {
        onCode(code)
        ready = true
        continue
      }
      const result = credentials.assistant ? ticket : openID
      if (!ready || typeof result !== 'string' || !/^[\w-]{1,256}$/.test(result)) {
        throw new Error('绑定响应无效，请重试')
      }
      return result
    }
  }
  throw new Error('绑定连接已中断，请检查接收端后重试')
}

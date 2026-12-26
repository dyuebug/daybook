let token = ''
// 绑定页面第一次读取的知识库实例。旧标签页不能自动切换到恢复后的实例。
let knowledgeInstance = ''
let knowledgeOwner
let sessionVersion = 0
export const knowledgeScope = () => knowledgeOwner

function forgetKnowledge() {
  sessionVersion++
  knowledgeOwner = undefined
}

// 其他标签页断开或更换配对时，立即锁定旧会话，保留未同步的 IndexedDB 草稿。
globalThis.addEventListener?.('storage', (e) => {
  if (token && (e.key === 'pair' || e.key === null) && e.newValue !== token) {
    unpair(false)
    if (location.hash.startsWith('#knowledge')) location.reload()
  }
})

function request(path, body, { pair, signal } = {}) {
  const multipart = body instanceof FormData
  const headers = { 'X-Daybook': '1' }
  if (knowledgeInstance && path.startsWith('knowledge/')) headers['X-KB-Instance'] = knowledgeInstance
  if (!multipart) headers['Content-Type'] = 'application/json'
  if (pair) headers.Authorization = 'Bearer ' + pair
  return fetch('/api/' + path, {
    method: body ? 'POST' : 'GET',
    keepalive:
      (path === 'save' && body.kind === 'water' && !body.body) ||
      (path === 'knowledge/recent/visit' && body?.position !== undefined),
    headers,
    body: multipart ? body : body ? JSON.stringify(body) : undefined,
    signal,
  })
}

export async function api(path, body, pair = token, signal) {
  const session = sessionVersion
  const res = await request(path, body, { pair, signal })
  if (res.status === 401) {
    if (session === sessionVersion) forgetKnowledge()
    throw new Error('PAIR')
  }
  const data = await res.json()
  if (path.startsWith('knowledge/')) {
    if (session !== sessionVersion) throw new Error('登录状态已改变，请重新加载。')
    const instance = res.headers?.get?.('X-KB-Instance')
    if (data?.code === 'SCOPE_CONFLICT' || (instance && knowledgeInstance && instance !== knowledgeInstance)) {
      forgetKnowledge()
      throw Object.assign(new Error('知识库实例已改变，请保留草稿后刷新。'), { status: 409, code: 'SCOPE_CONFLICT' })
    }
    if (instance) knowledgeInstance = instance
    if (res.ok && data?.userId && data.instanceId === instance)
      knowledgeOwner = { instanceId: instance, userId: data.userId }
  }
  if (!res.ok) throw Object.assign(new Error(data.error || '保存失败，请重试'), { status: res.status, code: data.code })
  return data
}

export async function download(path, filename) {
  const res = await request(path, null, { pair: token })
  if (res.status === 401) throw new Error('PAIR')
  if (!res.ok) throw new Error((await res.json()).error || '下载失败')
  const link = document.createElement('a')
  link.href = URL.createObjectURL(await res.blob())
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

export async function startSession(code = localStorage.getItem('pair') || '') {
  const pair = code.trim()
  const info = await api('info', undefined, pair)
  forgetKnowledge()
  knowledgeInstance = ''
  token = info.local ? '' : pair
  if (token) localStorage.setItem('pair', token)
  return info
}

export function unpair(remove = true) {
  forgetKnowledge()
  knowledgeInstance = ''
  token = ''
  if (remove) localStorage.removeItem('pair')
}

export const calendarURL = (feed) => location.origin + '/calendar/' + feed + '.ics'
export const records = (day, kind = '', offset = 0, q = '') =>
  api('list?' + new URLSearchParams({ day, kind, offset, q }))
export const metrics = (from, to) => api('metrics?' + new URLSearchParams({ from, to }))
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

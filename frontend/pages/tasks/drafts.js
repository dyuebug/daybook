// 每个任务只有一条保存队列。未确认的请求必须原样重发，后续输入单独保留。
const fields = new Set(['title', 'body', 'status', 'priority', 'listId', 'sectionId', 'tagIds', 'estimateMinutes',
  'startDate', 'startTime', 'dueDate', 'dueTime', 'allDay', 'remind','repeatScope'])
const saved = { status: 'saved', message: '已保存' }
const dirty = { status: 'dirty', message: '待保存' }
const conflict = { status: 'conflict', message: '其他页面已修改此任务，本地输入已保留' }
export const requestId = () => Array.from(crypto.getRandomValues(new Uint32Array(4)), n =>
  n.toString(16).padStart(8, '0')).join('')
const hasChanges = e => !!e.sent || Object.keys(e.patch).length > 0
function merged(e) {
  const t = { ...e.base, ...e.sent?.patch, ...e.patch }
  if (t.dueDate !== e.base.dueDate || t.dueTime !== e.base.dueTime) t.dueUnix = null
  return t
}
const changedFields = patch => Object.fromEntries(Object.entries(patch).filter(([key]) => fields.has(key)))

export function createDrafts({ instance, save, change }) {
  if (!instance) throw new Error('缺少待办数据实例')
  const entries = new Map()
  // sessionStorage 在同一标签页重载后仍可用，不同标签页不会争用同一草稿。
  const key = 'daybook.taskDrafts.' + instance
  let cache = {}, closed = false
  try {
    const data = JSON.parse(sessionStorage.getItem(key))
    if (data && typeof data === 'object' && !Array.isArray(data)) cache = data
  } catch { /* 禁用存储时仍保留内存草稿和离开提示 */ }

  function persist(e) {
    const { id, version } = e.base
    if (hasChanges(e)) cache[id] = { version, sent: e.sent, patch: e.patch, conflict: e.state.status === 'conflict' }
    else delete cache[id]
    try {
      if (Object.keys(cache).length) sessionStorage.setItem(key, JSON.stringify(cache))
      else sessionStorage.removeItem(key)
    } catch {
      if (hasChanges(e)) e.state = { ...e.state, message: e.state.message + ' · 请勿刷新，浏览器无法暂存' }
    }
  }

  function notify(e, state) {
    e.state = state
    persist(e)
    const task = merged(e)
    change(task.id, task, e.state)
    return task
  }

  function schedule(e, delay = 500) {
    clearTimeout(e.timer)
    e.timer = setTimeout(() => flush(e.base.id).catch(() => {}), delay)
  }

  function sync(task) {
    const id = task.id
    let e = entries.get(id)
    if (!e) {
      e = { base: task, state: saved, patch: {}, sent: null, failures: 0 }
      entries.set(id, e)
      const old = cache[id]
      if (old?.version && old.patch) {
        e.patch = changedFields(old.patch)
        if (old.sent?.requestId && old.sent.patch) {
          e.sent = { requestId: old.sent.requestId, version: old.sent.version, patch: changedFields(old.sent.patch) }
        }
        // 已发出但未确认的请求可能已经提交，凭原请求号让服务端识别。
        if (old.conflict || (!e.sent && task.version !== old.version)) {
          e.state = conflict
          persist(e)
        } else if (hasChanges(e)) {
          e.state = dirty
          schedule(e)
        }
      }
    } else if (task.version >= e.base.version) {
      if (e.sent) {
        if (!e.remote || task.version >= e.remote.version) e.remote = task
      } else {
        if (hasChanges(e) && task.version > e.base.version) {
          clearTimeout(e.timer)
          e.state = conflict
          persist(e)
        }
        e.base = task
      }
    }
    return merged(e)
  }

  function edit(id, patch) {
    const e = entries.get(id)
    if (closed || !e) throw new Error('任务未加载')
    const incoming = changedFields(patch)
    Object.assign(e.patch, incoming)
    // 正在保存时，输入即使改回原值也必须保留，以便撤回在途请求的修改。
    if (e.state.status === 'conflict') return notify(e, conflict)
    const baseline = { ...e.base, ...e.sent?.patch }
    for (const field of Object.keys(incoming)) {
      if (field !== 'repeatScope' && e.patch[field] === baseline[field]) delete e.patch[field]
    }
    if (Object.keys(e.patch).every(key => key === 'repeatScope')) delete e.patch.repeatScope
    if (!hasChanges(e)) {
      clearTimeout(e.timer)
      return notify(e, saved)
    }
    e.failures = 0
    schedule(e)
    return notify(e, dirty)
  }

  function active(e) {
    return !closed && entries.get(e.base.id) === e
  }

  function fail(e, err) {
    clearTimeout(e.timer)
    const pair = err.message === 'PAIR' || err.status === 401
    const retryable = !pair && (!err.status || err.status >= 500 || err.status === 408 || err.status === 429)
    const edited = Object.keys(e.patch).length > 0
    if (!retryable) {
      e.patch = { ...e.sent.patch, ...e.patch }
      e.sent = null
    }
    if (err.status === 409 || (e.remote && e.remote.version > e.base.version && !retryable)) {
      notify(e, err.status === 409 && err.message ? {...conflict,message:err.message+'，本地输入已保留'} : conflict)
      return
    }
    const retry = retryable && e.failures < 2
    const message = pair ? '配对已失效，请保留输入并重新配对' :
      retry ? '保存失败，稍后自动重试' : retryable ? '未能保存，请检查网络后重试' : err.message
    notify(e, { status: 'error', message })
    if (retry) schedule(e, 1000 * ++e.failures)
    else if (edited && err.status === 400) schedule(e)
  }

  async function drain(e) {
    const id = e.base.id
    while (active(e) && hasChanges(e)) {
      clearTimeout(e.timer)
      if (e.state.status === 'conflict') throw Object.assign(new Error(conflict.message), { status: 409 })
      if (!e.sent) {
        e.sent = { version: e.base.version, patch: e.patch, requestId: requestId() }
        e.patch = {}
      }
      notify(e, { status: 'saving', message: '保存中…' })
      const { patch, version, requestId: token } = e.sent
      let response
      try {
        response = await save(id, { ...patch, version, requestId: token })
        if (response?.id !== id || !(response.version > version)) throw new Error('待办保存响应无效')
      } catch (err) {
        if (active(e)) fail(e, err)
        throw err
      }
      if (!active(e)) return response
      e.failures = 0
      e.sent = null
      const latest = e.remote?.version > response.version ? e.remote : response
      e.remote = null
      // 恢复草稿后重放旧请求，列表可能已经拿到比该请求更新的版本。
      if (latest.version >= e.base.version) e.base = latest
      if (!hasChanges(e)) notify(e, saved)
      else if (e.base.version > response.version) notify(e, conflict)
      else persist(e)
    }
    return merged(e)
  }

  function flush(id) {
    const e = entries.get(id)
    if (closed || !e) return Promise.reject(new Error('任务未加载'))
    if (e.paused) return Promise.reject(new Error('正在载入最新任务'))
    clearTimeout(e.timer)
    if (!e.running) {
      e.running = Promise.resolve().then(() => drain(e)).finally(() => { e.running = null })
    }
    return e.running
  }

  // 放弃草稿时先暂停所有提交来源。读取失败仍保留原稿，允许手动重试。
  function pause(id) {
    const e = entries.get(id)
    if (!e || e.running) return
    clearTimeout(e.timer)
    e.paused = true
    return () => { e.paused = false }
  }

  function forget(id) {
    const e = entries.get(id)
    clearTimeout(e?.timer)
    entries.delete(id)
    if (e || cache[id]) persist({ base:{id}, patch:{} })
  }

  function discard(task) {
    forget(task.id)
    sync(task)
    return notify(entries.get(task.id), saved)
  }

  const pending = () => [...entries.values()].some(hasChanges)
  // 活动列表没有返回的任务可能已被另一端移入回收站，保留本地内容直至恢复。
  const missing = () => Object.keys(cache).map(Number).filter(id => !entries.has(id) && cache[id]?.version)
  const flushAll = () => Promise.all([...entries.values()].filter(hasChanges).map(e => flush(e.base.id)))
  function leave(event) {
    if (!pending()) return
    event.preventDefault()
    event.returnValue = true
  }
  function saveHidden() {
    if (document.hidden) flushAll().catch(() => {})
  }
  function online() {
    for (const e of entries.values()) {
      if (e.sent && e.state.status === 'error') flush(e.base.id).catch(() => {})
    }
  }
  globalThis.addEventListener?.('beforeunload', leave)
  globalThis.addEventListener?.('online', online)
  globalThis.document?.addEventListener('visibilitychange', saveHidden)
  function destroy() {
    closed = true
    for (const e of entries.values()) clearTimeout(e.timer)
    entries.clear()
    globalThis.removeEventListener?.('beforeunload', leave)
    globalThis.removeEventListener?.('online', online)
    globalThis.document?.removeEventListener('visibilitychange', saveHidden)
  }

  return { sync, edit, flush, retry: flush, pause, discard, forget, pending, missing, flushAll, destroy, state: id => entries.get(id)?.state || saved }
}

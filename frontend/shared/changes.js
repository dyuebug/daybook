// 复用原生业务事件。跨标签通知仍由各业务决定发送范围，避免广播正文。
export function publishChange(event, { instance, id, date }) {
  window.dispatchEvent(new CustomEvent(event, { detail: { instance, id, date } }))
}

// 回调用来重新读取当前视图，不依赖某一条事件的数据。同一轮匹配多次只刷新一次。
export function subscribeChange(event, { instance, id, date, signal }, refresh) {
  let closed = false, queued = false, pendingInstance
  function onChange({ detail }) {
    const expected = typeof instance === 'function' ? instance() : instance
    if (!detail || (instance !== undefined && (!expected || detail.instance !== expected)) ||
        (id !== undefined && detail.id !== id) || (date !== undefined && detail.date !== date)) return
    pendingInstance = expected
    if (queued) return
    queued = true
    queueMicrotask(() => {
      queued = false
      if (closed || (typeof instance === 'function' && instance() !== pendingInstance)) return
      refresh()
    })
  }
  function unsubscribe() {
    closed = true
    window.removeEventListener(event, onChange)
    signal?.removeEventListener('abort', unsubscribe)
  }
  if (!signal?.aborted) {
    window.addEventListener(event, onChange)
    signal?.addEventListener('abort', unsubscribe, { once: true })
  }
  return unsubscribe
}

import { api } from '../../shared/api.js'
import { writeOnce } from '../../shared/async.js'
import { s } from '../../shared/state.js'
import { skeleton } from '../../shared/controls.js'

// 刷新只替换列表。写入期间关闭分区时不取消已提交的操作，也不把结果写入后继页面。
export function collection(root, path, instance, render) {
  const controller = new AbortController(), { signal } = controller
  let read, busy = false
  const current = () => !signal.aborted && root.isConnected && s.local && instance === s.instance
  const notice = root.querySelector('[role=status]')
  function status(message, error = false) {
    if (!current()) return
    notice.textContent = message
    notice.classList.toggle('nc-error', error)
  }
  async function run(body) {
    if (!current() || busy) return
    const write = body && body.action !== 'test'
    read?.abort()
    const request = read = new AbortController()
    busy = !!body
    if (body) root.setAttribute('aria-busy','true')
    if (!body && !root.querySelector('.nc-list').hasChildNodes()) notice.innerHTML = skeleton('正在读取…')
    else status(write ? '正在保存…' : '正在读取…')
    try {
      const send = () => api(path, body && {...body, instance}, undefined,
        AbortSignal.any([request.signal, AbortSignal.timeout(20000)]), undefined, instance)
      const data = await (write ? writeOnce(send) : send())
      if (!current() || request.signal.aborted) return
      if (data?.instance !== instance) throw new Error('数据实例变化，请重新加载页面核对。')
      status('')
      render(data, body)
      return true
    } catch (err) {
      if (current() && !request.signal.aborted) status(
        err.name === 'TimeoutError' ? (write ? '保存结果未知，请刷新核对' : '读取超时，请重试') :
        err instanceof TypeError ? '连接中断，请刷新核对' : err.message, true)
    } finally {
      if (read === request) {
        busy = false
        root.removeAttribute('aria-busy')
      }
    }
  }
  return { signal, status, run, busy: () => busy, close() { controller.abort(); if (!busy) read?.abort() } }
}

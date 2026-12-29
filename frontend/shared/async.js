// 一个作用域只管理一组互斥的读取。仅显式提供相同 key 时复用在途请求。
export function readScope() {
  let active, version = 0

  function cancel() {
    const previous = active
    active = undefined
    version++
    previous?.controller.abort()
  }

  function run(read, key) {
    if (key !== undefined && active?.key === key) return active.promise
    cancel()
    const controller = new AbortController()
    const task = active = { key, controller }
    const current = () => task === active
    task.promise = (async () => {
      try {
        const value = await read({ signal: controller.signal, current, version })
        if (current()) return value
      } catch (err) {
        // 动态 import 等不支持取消的操作也可能在新页面挂载后才失败。
        if (current()) {
          controller.abort() // 同一批 Promise.all 中的其他读取不再需要继续。
          throw err
        }
      } finally {
        if (current()) active = undefined
      }
    })()
    return task.promise
  }

  return { run, cancel, get busy() { return !!active }, get version() { return version } }
}

// 只包装普通写请求本身。离线重放、专用编辑器和成功后的刷新各自处理。
export async function writeOnce(write) {
  try {
    return await write()
  } catch (err) {
    if (err.status >= 500 || err.status === 408 || err instanceof TypeError ||
        err instanceof SyntaxError || ['AbortError', 'TimeoutError'].includes(err.name)) {
      throw Object.assign(new Error('写入结果未知，请先刷新核对，避免重复提交', { cause: err }),
        { code: 'WRITE_UNKNOWN', status: err.status })
    }
    throw err
  }
}

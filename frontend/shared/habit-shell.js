let preparing

async function activate(worker, signal) {
  const registered = await worker.register('/habit-sw.js', { updateViaCache: 'none' })
  const ready = await worker.ready
  if (signal.aborted || ready.scope !== registered.scope) return false
  if (!worker.controller) {
    await new Promise(resolve => worker.addEventListener('controllerchange', resolve, { once: true, signal }))
  }
  return worker.controller?.scriptURL === new URL('/habit-sw.js', location.href).href
}

async function install() {
  if (!globalThis.isSecureContext || !navigator.serviceWorker) return false
  const controller = new AbortController()
  let timer
  try {
    // 首次安装需等新 worker 接管当前页。失败时 ready 可能一直等待。
    return await Promise.race([
      activate(navigator.serviceWorker, controller.signal),
      new Promise(resolve => { timer = setTimeout(() => resolve(false), 15000) }),
    ])
  } catch {
    return false
  } finally {
    clearTimeout(timer)
    controller.abort()
  }
}

export async function prepareHabitShell() {
  preparing ??= install()
  const ready = await preparing
  if (!ready) preparing = null
  return ready
}

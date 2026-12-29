import { readScope } from './async.js'

// 每次挂载拥有独立的事件生命周期。读取互斥，保存由调用者显式等待，销毁不触发保存。
export function createWorkspace(hooks = {}) {
  const reads = readScope()
  let context, owner, saving

  function mount(root) {
    if (context && context.root === root) return
    if (context) throw new Error('请先销毁原工作区')
    owner = new AbortController()
    context = { root, signal: owner.signal }
    try {
      const active = context
      const mounted = hooks.mount?.(active)
      if (mounted?.then)
        return Promise.resolve(mounted).catch((error) => {
          if (active === context) destroy()
          throw error
        })
      return mounted
    } catch (error) {
      destroy()
      throw error
    }
  }

  function read(action, args) {
    if (!context) return
    return reads.run((ticket) => hooks[action]?.({ ...context, ...ticket }, ...args))
  }

  function flush(...args) {
    if (!context || !hooks.flush) return Promise.resolve()
    if (saving) return saving
    const active = context
    // 先登记本次保存，再调用可能同步触发事件或切换工作区的业务回调。
    let finish, fail
    const receipt = new Promise((resolve, reject) => {
      finish = resolve
      fail = reject
    }).finally(() => {
      if (active === context) saving = undefined
    })
    saving = receipt
    try {
      finish(hooks.flush(active, ...args))
    } catch (error) {
      fail(error)
    }
    return receipt
  }

  function destroy() {
    if (!context) return
    const previous = context,
      controller = owner
    context = undefined
    saving = undefined
    reads.cancel()
    controller.abort()
    hooks.destroy?.(previous)
  }

  return {
    mount,
    refresh: (...args) => read('refresh', args),
    navigate: (...args) => read('navigate', args),
    canLeave: (...args) => !context || (hooks.canLeave?.(context, ...args) ?? !saving),
    flush,
    destroy,
  }
}

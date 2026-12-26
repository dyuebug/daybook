// 所有临时界面共用同一栈，不改变地址。浏览器返回只消费已打开的层，不重压历史阻止退出。
export function layers(root, signal) {
  const dialog = root.querySelector('dialog')
  const work = root.querySelector('.kb-work')
  const hash = location.hash
  const key = crypto.randomUUID?.() || String(performance.timeOrigin + performance.now())
  const stack = []
  let drawer = false,
    pending
  function push(type, dismiss, owner = signal) {
    if (pending || owner.aborted || stack.some((layer) => layer.type === type)) return
    const item = { type, dismiss, owner }
    history.pushState({ kb: key, depth: stack.length + 1 }, '', location.href)
    stack.push(item)
  }
  function showDrawer() {
    if (!work || drawer || pending || dialog.open) return
    drawer = true
    push('drawer', () => {
      drawer = false
      work.classList.remove('kb-drawer-open')
      if (!signal.aborted) work.querySelector('[data-kb=drawer]').focus({ preventScroll: true })
    })
    work.classList.add('kb-drawer-open')
    work.querySelector('.kb-nav [data-kb=dismiss]').focus()
  }
  function show(html, context = false) {
    if (pending || signal.aborted) return
    if (!dialog.open)
      push('dialog', () => {
        dialog.close()
        dialog.replaceChildren()
      })
    dialog.classList.toggle('kb-menu', context)
    dialog.style.removeProperty('left')
    dialog.style.removeProperty('top')
    dialog.innerHTML = html
    if (!dialog.open) dialog.showModal()
    const field = dialog.querySelector('[autofocus]')
    field?.focus()
    field?.select()
  }
  function hide(to) {
    while (stack.length > to) {
      const { owner, dismiss } = stack.pop()
      if (owner === signal || !owner.aborted) dismiss()
    }
  }
  function backTo(to, after) {
    if (pending) return
    if (to === stack.length) return after?.()
    pending = after || (() => {})
    history.go(to - stack.length)
  }
  function close(all = false, after) {
    if (!all && !dialog.open && !drawer) return after?.()
    backTo(all ? 0 : stack.length - 1, after)
  }
  function popView(type, after) {
    const index = stack.findIndex((layer) => layer.type === type)
    if (index < 0) return false
    backTo(index, after)
    return true
  }
  // 同一文档原地刷新会销毁编辑器。若正在操作抽屉，待其收起后再跳过失效的编辑层。
  function discardViews(after) {
    if (signal.aborted || location.hash !== hash) return
    let to = stack.length
    while (to && stack[to - 1].owner.aborted) to--
    backTo(to, after)
  }
  window.addEventListener(
    'popstate',
    (e) => {
      if (location.hash !== hash) return
      const to = e.state?.kb === key ? e.state.depth : 0
      if (to > stack.length) return
      hide(to)
      const next = pending
      pending = null
      discardViews(next)
    },
    { signal },
  )
  dialog.addEventListener('cancel', (e) => {
    e.preventDefault()
    if (!dialog.inert) close()
  })
  dialog.addEventListener('click', (e) => {
    if (e.target !== dialog) return
    const box = dialog.getBoundingClientRect()
    if (e.clientX < box.left || e.clientX > box.right || e.clientY < box.top || e.clientY > box.bottom) close()
  })
  signal.addEventListener('abort', () => hide(0), { once: true })
  return {
    dialog,
    show,
    showDrawer,
    close,
    pushView: push,
    popView,
    discardViews,
    get drawer() {
      return drawer
    },
  }
}

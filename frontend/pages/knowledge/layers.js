// 所有临时界面共用同一栈，不改变地址。浏览器返回只消费已打开的层，不重压历史阻止退出。
export function layers(root, signal) {
  const dialog = root.querySelector('dialog')
  const work = root.querySelector('.kb-work')
  const nav = work?.querySelector('.kb-nav')
  const trigger = work?.querySelector('[data-kb=drawer]')
  if (nav && trigger) {
    trigger.setAttribute('aria-controls', nav.id)
    trigger.setAttribute('aria-expanded', 'false')
    trigger.setAttribute('aria-haspopup', 'dialog')
  }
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
  // 目录抽屉复用桌面侧栏。嵌套操作交给原生 dialog 处理焦点。
  document.addEventListener(
    'keydown',
    (event) => {
      if (
        !drawer ||
        event.key !== 'Tab' ||
        event.isComposing ||
        event.defaultPrevented ||
        document.querySelector('dialog[open]')
      )
        return
      const items = [...nav.querySelectorAll('button:enabled, [tabindex]')].filter(
        (el) => el.tabIndex >= 0 && el.getClientRects().length && !el.closest('[inert]'),
      )
      const first = items[0]
      const last = items[items.length - 1]
      if (!nav.contains(event.target) || event.target === (event.shiftKey ? first : last)) {
        event.preventDefault()
        ;(event.shiftKey ? last : first)?.focus()
      }
    },
    { signal },
  )
  function showDrawer() {
    if (!nav || drawer || pending || dialog.open) return
    drawer = true
    trigger.setAttribute('aria-expanded', 'true')
    nav.setAttribute('role', 'dialog')
    nav.setAttribute('aria-modal', 'true')
    push('drawer', () => {
      drawer = false
      work.classList.remove('kb-drawer-open')
      nav.removeAttribute('role')
      nav.removeAttribute('aria-modal')
      trigger.setAttribute('aria-expanded', 'false')
      if (!signal.aborted) trigger.focus({ preventScroll: true })
    })
    work.classList.add('kb-drawer-open')
    work.querySelector('.kb-nav [data-kb=dismiss]').focus()
  }
  function show(html, context = false) {
    if (pending || signal.aborted) return
    if (!dialog.open) {
      const opener = document.activeElement
      push('dialog', () => {
        dialog.close()
        dialog.replaceChildren()
        if (!signal.aborted && document.activeElement === document.body) {
          const fallback = drawer
            ? nav.querySelector('[data-kb=dismiss]')
            : document.querySelector('#top [data-kb=search]')
          const target =
            opener?.isConnected && opener !== document.body && opener.getClientRects().length ? opener : fallback
          target?.focus({ preventScroll: true })
        }
      })
    }
    dialog.classList.toggle('kb-menu', context)
    dialog.style.removeProperty('left')
    dialog.style.removeProperty('top')
    dialog.innerHTML = html
    const title = dialog.querySelector('h2, .kb-context > small')
    dialog.setAttribute('aria-label', title?.textContent.trim() || '知识库操作')
    if (!dialog.open) dialog.showModal()
    const field = dialog.querySelector('[autofocus]')
    if (field) {
      field.focus()
      field.select?.()
    } else if (!dialog.contains(document.activeElement) || document.activeElement === dialog) {
      dialog.querySelector('button:enabled, input:enabled, select:enabled, textarea:enabled')?.focus()
    }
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

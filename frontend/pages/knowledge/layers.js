// 同一地址内的抽屉和浮层分别占一个历史项。移动端返回时只收起最上层。
export function layers(root, signal) {
  const dialog = root.querySelector('dialog')
  const work = root.querySelector('.kb-work')
  const hash = location.hash
  const key = crypto.randomUUID?.() || String(performance.timeOrigin + performance.now())
  let depth = 0,
    drawer = false,
    pending
  const push = () => history.pushState({ kb: key, depth: ++depth }, '', location.href)
  function showDrawer() {
    if (!work || drawer) return
    drawer = true
    push()
    work.classList.add('kb-drawer-open')
    work.querySelector('.kb-nav [data-kb=dismiss]').focus()
  }
  function show(html, context = false) {
    if (!dialog.open) push()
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
    if (dialog.open && to < depth) {
      dialog.close()
      dialog.replaceChildren()
    }
    if (drawer && !to) {
      drawer = false
      work.classList.remove('kb-drawer-open')
      work.querySelector('[data-kb=drawer]').focus()
    }
    depth = to
  }
  function close(all = false, after) {
    if (pending) return
    if (!depth) return after?.()
    pending = after || (() => {})
    history.go(all ? -depth : -1)
  }
  window.addEventListener(
    'popstate',
    (e) => {
      if (location.hash !== hash) return
      const to = e.state?.kb === key ? e.state.depth : 0
      if (to > depth) return
      hide(to)
      const next = pending
      pending = null
      next?.()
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
    get drawer() {
      return drawer
    },
  }
}

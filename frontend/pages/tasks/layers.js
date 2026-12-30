// 移动端弹层使用同一 URL 的临时历史项，返回只关闭当前层。
export function layers(root, signal, onClose) {
  const navMode = matchMedia('(max-width: 980px)')
  const mobile = matchMedia('(max-width: 740px)')
  const shade = root.querySelector('.tk-shade')
  const targets = { nav: '#task-nav', quick: '.tk-compose', detail: '#task-detail' }
  let current, previous, frame, menu = false, filter = false, returning = false
  let closeHabitDetail
  // 弹层关闭触发的 back 是异步的，期间若已打开新层，按最新界面补齐历史项。
  function alignHistory() {
    if (returning || signal.aborted || !/^#(?:task|habit|focus|insights)(?:\/|$)/.test(location.hash)) return
    const state = history.state
    // 习惯详情在表单下层。跨断点时按栈顺序逐个退回，避免并发 back 离开页面。
    if (state?.habitMenu) return
    const detail = closeHabitDetail && navMode.matches
    if ((state?.taskMenu && !menu) || (state?.taskLayer && !current) || (state?.taskFilter && !filter) ||
        (state?.habitDetail && !detail)) {
      returning = true
      history.back()
      return
    }
    if (current && !state?.taskLayer) history.pushState({taskLayer:current.name}, '', location.href)
    // 提醒中心从抽屉跳转到详情时，回退可能刚好落在原抽屉历史项。
    if (current && state?.taskLayer && state.taskLayer !== current.name) {
      history.replaceState({...state,taskLayer:current.name}, '', location.href)
    }
    if (menu && !history.state?.taskMenu) history.pushState({...history.state,taskMenu:true}, '', location.href)
    if (detail && !history.state?.habitDetail) history.pushState({...history.state,habitDetail:true}, '', location.href)
    if (filter && !history.state?.taskFilter) history.pushState({...history.state,taskFilter:true}, '', location.href)
  }
  function habitDetail(onBack) {
    closeHabitDetail = onBack
    alignHistory()
  }
  function filterOpen(value) {
    if (filter === value || (value && !navMode.matches)) return
    filter = value
    alignHistory()
  }
  function menuOpen(value) {
    if (menu === value || (value && !navMode.matches)) return
    menu = value
    alignHistory()
  }
  const viewport = window.visualViewport
  function fit() {
    if (!current) return
    root.style.setProperty('--tk-height', (viewport?.height || innerHeight) + 'px')
    root.style.setProperty('--tk-top', (viewport?.offsetTop || 0) + 'px')
    cancelAnimationFrame(frame)
    frame = requestAnimationFrame(() => {
      if (current && current.el.contains(document.activeElement) && document.activeElement.matches('input,textarea,select')) {
        document.activeElement.scrollIntoView({ block: 'nearest' })
      }
    })
  }
  function dismiss(back = true, keep = false) {
    if (!current) return
    const { el, name } = current
    current = null
    delete root.dataset.layer
    shade.hidden = true
    el.removeAttribute('role')
    el.removeAttribute('aria-modal')
    for (const item of document.querySelectorAll('[data-tk-inert]')) {
      item.inert = false
      delete item.dataset.tkInert
    }
    if (back) alignHistory()
    if (!keep) onClose(name)
    if (previous?.isConnected) previous.focus({preventScroll:true})
    previous = null
  }
  function open(name) {
    if (current || !(name === 'nav' ? navMode.matches : mobile.matches)) return
    const el = root.querySelector(targets[name])
    previous = document.activeElement
    current = { el, name }
    root.dataset.layer = name
    shade.hidden = false
    el.setAttribute('role','dialog')
    el.setAttribute('aria-modal','true')
    for (const item of document.querySelectorAll('#side,#bottom,#task-nav,.tk-heading,.tb-switch,.tk-compose,.tk-filter,.tk-scroll,#tk-calendar,#tk-board,#task-add,#task-detail,#task-batch,#task-empty')) {
      if (item !== el && !item.inert) {
        item.inert = true
        item.dataset.tkInert = ''
      }
    }
    alignHistory()
    fit()
    if (name === 'quick') el.querySelector('input').focus()
    else el.focus({ preventScroll:true })
  }
  window.addEventListener('popstate', () => {
    if (returning) {
      returning = false
      alignHistory()
      return
    }
    if (filter && !history.state?.taskFilter) {
      filter = false
      const ai = root.querySelector('#task-ai[open]')
      const block = root.querySelector('#task-time-block[open],#cw-source[open],#task-structure[open]')
      if (ai) ai.dispatchEvent(new Event('ai-back'))
      else if (block) {
        block.dispatchEvent(new Event('cancel',{cancelable:true}))
        if (block.open) filterOpen(true)
      } else root.querySelector('#task-filter-dialog[open],#task-schedule-dialog[open],#task-notices[open],#task-calendar-plan[open],#tc-drawer[open],#tc-preview[open],.tb-dialog[open],#tb-menu[open],#th-dialog[open]')?.close()
    }
    if (menu && !history.state?.taskMenu) {
      menu = false
      onClose('menu')
    }
    if (current && !history.state?.taskLayer) dismiss(false)
    if (closeHabitDetail && !history.state?.habitDetail && navMode.matches) {
      const close = closeHabitDetail
      closeHabitDetail = null
      close()
    } else if (history.state?.habitDetail && !navMode.matches) alignHistory()
  }, { signal })
  viewport?.addEventListener('resize', fit, {signal})
  viewport?.addEventListener('scroll', fit, {signal})
  root.addEventListener('focusin', fit, {signal})
  shade.addEventListener('click', () => dismiss(), {signal})
  for (const query of [navMode, mobile]) {
    query.addEventListener('change', () => {
      if (current && !(current.name === 'nav' ? navMode.matches : mobile.matches)) dismiss(true, current.name === 'detail')
      if (mobile.matches && root.querySelector('#task-detail:not([hidden])')) open('detail')
    }, {signal})
  }
  signal.addEventListener('abort', () => { dismiss(false); cancelAnimationFrame(frame) })
  // 重载后 DOM 已还原为列表，回到原列表历史项，避免第一次返回毫无变化。
  navMode.addEventListener('change',()=>{ if (closeHabitDetail) alignHistory() },{signal})
  if (history.state?.taskLayer || history.state?.taskMenu || history.state?.taskFilter || history.state?.habitDetail) alignHistory()
  return { open, dismiss, menuOpen, filterOpen, habitDetail, active: () => current?.name, mobile, navMode }
}

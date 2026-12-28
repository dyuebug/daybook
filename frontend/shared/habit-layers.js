// 每层只消费自己的同址历史项。浏览器返回时下层仍保留在 history.state 中。
export function mobileLayer(key, dismiss, signal) {
  const mobile = matchMedia('(max-width: 980px)')
  let active = false, returning = false
  function sync() {
    if (returning || signal.aborted) return
    if (active && mobile.matches) {
      if (!history.state?.[key]) history.pushState({...history.state,[key]:true},'',location.href)
    } else if (history.state?.[key]) {
      returning = true
      history.back()
    }
  }
  window.addEventListener('popstate', () => {
    if (returning) {
      returning = false
      sync()
    } else if (active && !history.state?.[key]) {
      active = false
      dismiss()
    }
  },{signal})
  mobile.addEventListener('change',sync,{signal})
  sync()
  return open => {
    active = open
    sync()
  }
}

// Android 软键盘有时只缩小 visualViewport。保持底栏在可视区内，滚动当前字段。
export function sheetViewport(dialog, signal) {
  const viewport = window.visualViewport
  let frame
  function fit() {
    if (!dialog.open) return
    const height = viewport?.height || innerHeight, top = viewport?.offsetTop || 0
    dialog.style.maxHeight = Math.max(96,height-12)+'px'
    dialog.style.top = top+'px'
    dialog.style.bottom = Math.max(0,innerHeight-height-top)+'px'
    const field = document.activeElement
    if (dialog.contains(field) && field.matches('input,textarea,select')) field.scrollIntoView({block:'nearest'})
  }
  function schedule() {
    if (!dialog.open) return
    cancelAnimationFrame(frame)
    frame = requestAnimationFrame(fit)
  }
  viewport?.addEventListener('resize',schedule,{signal})
  viewport?.addEventListener('scroll',schedule,{signal})
  dialog.addEventListener('focusin',schedule,{signal})
  signal.addEventListener('abort',()=>cancelAnimationFrame(frame),{once:true})
  return fit
}

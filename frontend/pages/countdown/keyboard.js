// Android 可能只缩小 visualViewport，100dvh 仍是键盘弹出前的高度。
export function bindKeyboard(modal) {
  if (!modal.querySelector('form')) return () => {}
  const view = window.visualViewport
  const controller = new AbortController()
  const { signal } = controller
  let frame
  function reset() {
    modal.classList.remove('cd-keyboard')
    modal.style.removeProperty('--cd-top')
    modal.style.removeProperty('--cd-height')
  }
  function fit() {
    frame = null
    if (view && view.scale === 1 && innerHeight - view.height > 80) {
      modal.style.setProperty('--cd-top', view.offsetTop + 'px')
      modal.style.setProperty('--cd-height', view.height + 'px')
      modal.classList.add('cd-keyboard')
    } else reset()

    // 也兼容直接缩短布局视口的浏览器。仅在字段被遮挡时滚动，保留选区。
    const field = document.activeElement
    if (!modal.contains(field) || !field.matches('input, textarea, select')) return
    const rect = field.getBoundingClientRect()
    const box = modal.getBoundingClientRect()
    const actions = field.form?.querySelector('.actions')?.getBoundingClientRect()
    const bottom = Math.min(box.bottom, actions?.top ?? box.bottom) - 8
    if (rect.bottom > bottom) modal.scrollTop += rect.bottom - bottom
    else if (rect.top < box.top + 8) modal.scrollTop += rect.top - box.top - 8
  }
  function schedule() {
    if (!frame) frame = requestAnimationFrame(fit)
  }
  view?.addEventListener('resize', schedule, { signal })
  view?.addEventListener('scroll', schedule, { signal })
  window.addEventListener('resize', schedule, { signal })
  modal.addEventListener('focusin', schedule, { signal })
  schedule()
  return () => {
    controller.abort()
    cancelAnimationFrame(frame)
    reset()
  }
}

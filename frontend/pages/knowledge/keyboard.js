// Android 的软键盘可能只缩小 visualViewport，布局视口仍保持原高。
export function fitKeyboard(reader, source, signal, composing) {
  const viewport = window.visualViewport
  const draft = reader.querySelector('.kb-draft')
  const mirror = document.createElement('div')
  mirror.className = 'kb-measure'
  mirror.setAttribute('aria-hidden', 'true')
  draft.append(mirror)
  let frame,
    width = innerWidth,
    height = innerHeight
  function reset() {
    reader.classList.remove('kb-keyboard', 'kb-short-keyboard')
    reader.style.removeProperty('--visible-height')
    reader.style.removeProperty('--visible-top')
  }
  function fit() {
    frame = null
    const typing = draft.contains(document.activeElement)
    // 兼容只缩小布局视口的浏览器。横竖屏改变后重新记录基准高度，捏合缩放不当作键盘。
    if (!typing || width !== innerWidth) {
      width = innerWidth
      height = innerHeight
    }
    const visible = viewport?.height || innerHeight
    const keyboard = typing && (viewport?.scale ?? 1) === 1 && Math.max(innerHeight, height) - visible > 100
    if (keyboard) {
      reader.classList.add('kb-keyboard')
      reader.classList.toggle('kb-short-keyboard', visible <= 245)
      reader.style.setProperty('--visible-height', visible + 'px')
      reader.style.setProperty('--visible-top', (viewport?.offsetTop || 0) + 'px')
    } else reset()
    if (!typing || composing() || document.activeElement !== source || !source.clientHeight) return
    // 保留 textarea 选区和原生撤销栈，长文仅在尺寸变更、粘贴或工具栏操作后测量。
    mirror.style.width = source.clientWidth + 'px'
    const caret = source.selectionDirection === 'backward' ? source.selectionStart : source.selectionEnd
    if (caret === source.value.length) {
      source.scrollTop = source.scrollHeight
      return
    }
    mirror.textContent = source.value.slice(0, caret) + '\u200b'
    const line = parseFloat(getComputedStyle(source).lineHeight)
    const bottom = mirror.scrollHeight
    mirror.textContent = ''
    if (bottom > source.scrollTop + source.clientHeight) source.scrollTop = bottom - source.clientHeight
    else if (bottom - line * 2 < source.scrollTop) source.scrollTop = Math.max(0, bottom - line * 2)
  }
  function schedule() {
    if (!frame) frame = requestAnimationFrame(fit)
  }
  for (const event of ['resize', 'scroll']) viewport?.addEventListener?.(event, schedule, { signal })
  window.addEventListener('resize', schedule, { signal })
  window.addEventListener('pageshow', schedule, { signal })
  draft.addEventListener('focusin', schedule, { signal })
  draft.addEventListener('focusout', schedule, { signal })
  source.addEventListener('compositionend', schedule, { signal })
  source.addEventListener('input', (event) => {
    if (event.isComposing || composing()) return
    if (!event.isTrusted || event.inputType === 'insertFromPaste' || event.data?.length > 1) schedule()
  }, { signal })
  const observer = window.ResizeObserver && new ResizeObserver(schedule)
  observer?.observe(source)
  signal.addEventListener('abort', () => {
    cancelAnimationFrame(frame)
    observer?.disconnect()
    mirror.remove()
    reset()
  })
}

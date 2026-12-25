// Android 的软键盘可能只缩小 visualViewport，布局视口仍保持原高。
export function fitKeyboard(reader, source, signal) {
  const viewport = window.visualViewport
  const draft = reader.querySelector('.kb-draft')
  let frame
  function fit() {
    const typing = draft.contains(document.activeElement)
    const keyboard = typing && viewport && viewport.scale === 1 && innerHeight - viewport.height > 100
    reader.classList.toggle('kb-keyboard', !!keyboard)
    if (keyboard) {
      reader.style.setProperty('--visible-height', viewport.height + 'px')
      reader.style.setProperty('--visible-top', viewport.offsetTop + 'px')
    }
    if (document.activeElement !== source || !source.clientHeight) return
    // 仅在视口变化时用相同的行宽测量光标，避免改选区打断组词。
    const mirror = document.createElement('div')
    mirror.className = 'kb-measure'
    mirror.style.width = source.clientWidth + 'px'
    const caret = source.selectionDirection === 'backward' ? source.selectionStart : source.selectionEnd
    mirror.textContent = source.value.slice(0, caret) + '\u200b'
    draft.append(mirror)
    const line = parseFloat(getComputedStyle(source).lineHeight)
    const bottom = mirror.scrollHeight
    mirror.remove()
    if (bottom > source.scrollTop + source.clientHeight) source.scrollTop = bottom - source.clientHeight
    else if (bottom - line * 2 < source.scrollTop) source.scrollTop = Math.max(0, bottom - line * 2)
  }
  function schedule() {
    cancelAnimationFrame(frame)
    frame = requestAnimationFrame(fit)
  }
  for (const event of ['resize', 'scroll']) viewport?.addEventListener(event, schedule, { signal })
  window.addEventListener('resize', schedule, { signal })
  draft.addEventListener('focusin', schedule, { signal })
  draft.addEventListener('focusout', schedule, { signal })
  signal.addEventListener('abort', () => {
    cancelAnimationFrame(frame)
    reader.classList.remove('kb-keyboard')
    reader.style.removeProperty('--visible-height')
    reader.style.removeProperty('--visible-top')
  })
}

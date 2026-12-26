// 行号只由 CSS 生成，嵌套高亮和原始换行均保留，复制仍读取 code.textContent。
function numberLines(code) {
  if (code.querySelector('.kb-code-number')) return
  const number = () => {
    const marker = document.createElement('span')
    marker.className = 'kb-code-number'
    marker.setAttribute('aria-hidden', 'true')
    return marker
  }
  const walker = document.createTreeWalker(code, NodeFilter.SHOW_TEXT)
  const nodes = []
  while (walker.nextNode()) nodes.push(walker.currentNode)
  code.prepend(number())
  for (const node of nodes) {
    if (!node.data.includes('\n')) continue
    const lines = node.data.split('\n')
    const fragment = document.createDocumentFragment()
    fragment.append(lines[0])
    for (let i = 1; i < lines.length; i++) {
      fragment.append('\n')
      if (lines[i] || i < lines.length - 1 || node !== nodes.at(-1)) fragment.append(number())
      fragment.append(lines[i])
    }
    node.replaceWith(fragment)
  }
}

function fullscreen(frame, button) {
  const dialog = document.createElement('dialog')
  dialog.className = 'kb-code-dialog'
  dialog.setAttribute('aria-label', '全屏代码')
  frame.before(dialog)
  dialog.append(frame)
  dialog.addEventListener(
    'close',
    () => {
      dialog.replaceWith(frame)
      button.textContent = '全屏'
      button.focus({ preventScroll: true })
    },
    { once: true },
  )
  button.textContent = '退出全屏'
  dialog.showModal()
  button.focus({ preventScroll: true })
}

export function enhanceCode(body) {
  for (const strip of body.querySelectorAll('.kb-code-strip')) {
    const pre = strip.nextElementSibling
    const code = pre?.querySelector('code')
    if (!code || strip.closest('.kb-code') || strip.firstChild.textContent.toLowerCase() === 'mermaid') continue
    const frame = document.createElement('div')
    frame.className = 'kb-code'
    strip.before(frame)
    const header = document.createElement('div')
    header.className = 'kb-code-header'
    frame.append(header, pre)
    header.append(strip)
    pre.tabIndex = 0
    const label = document.createElement('span')
    label.textContent = strip.firstChild.textContent
    label.title = label.textContent
    strip.firstChild.replaceWith(label)
    function control(key, name, handler) {
      const button = document.createElement('button')
      button.type = 'button'
      button.dataset.code = key
      button.textContent = name
      if (key !== 'full') button.setAttribute('aria-pressed', 'false')
      button.onclick = () => {
        if (key === 'full') return handler(button)
        const active = frame.classList.toggle('kb-code-' + key)
        button.setAttribute('aria-pressed', String(active))
        handler?.(button, active)
      }
      header.append(button)
    }
    control('wrap', '换行')
    control('lines', '行号', () => numberLines(code))
    control('fold', '折叠', (button, folded) => {
      pre.hidden = folded
      button.textContent = folded ? '展开' : '折叠'
    })
    control('full', '全屏', (button) => {
      const dialog = frame.closest('.kb-code-dialog')
      if (dialog) return dialog.close()
      if (pre.hidden) header.querySelector('[data-code=fold]').click()
      fullscreen(frame, button)
    })
  }
}

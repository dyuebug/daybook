import { esc, icon } from '../../shared/ui.js'
import { preference, remember, button } from './tree.js'
import { renderMarkdown } from './markdown.js'

// 大纲与进度只跟随独立的预览滚动区，不改动应用的 hash 路由。
export function reading(root, id, overlay, signal) {
  const preview = root.querySelector('.kb-preview')
  const body = preview.querySelector('.kb-body')
  const outline = root.querySelector('.kb-outline')
  const key = 'progress.' + id
  let headings = [],
    active = -1,
    frame,
    timer,
    last
  let fraction = Math.min(1, Math.max(0, Number(preference(key, 0)) || 0))
  const distance = () => preview.scrollHeight - preview.clientHeight
  const persist = () => remember(key, fraction)

  function highlight() {
    frame = null
    if (preview.hidden || !headings.length) return
    const top = preview.getBoundingClientRect().top + 36
    let low = 0,
      high = headings.length
    while (low < high) {
      const mid = (low + high) >> 1
      if (headings[mid].getBoundingClientRect().top <= top) low = mid + 1
      else high = mid
    }
    const end = distance() > 0 && preview.scrollTop >= distance() - 1
    const index = end ? headings.length - 1 : Math.max(0, low - 1)
    if (index === active) return
    active = index
    outline.querySelector('[aria-current]')?.removeAttribute('aria-current')
    const current = outline.querySelector('[data-section="' + index + '"]')
    current.setAttribute('aria-current', 'location')
    if (
      current.offsetTop < outline.scrollTop ||
      current.offsetTop + current.offsetHeight > outline.scrollTop + outline.clientHeight
    )
      outline.scrollTop = current.offsetTop - outline.clientHeight / 2
  }
  function schedule() {
    if (!frame) frame = requestAnimationFrame(highlight)
  }
  function scroll() {
    if (preview.hidden) return
    if (distance() > 0 && preview.closest('[data-mode=read]'))
      fraction = Math.min(1, Math.max(0, preview.scrollTop / distance()))
    clearTimeout(timer)
    timer = setTimeout(persist, 160)
    schedule()
  }
  function draw(markdown, read) {
    if (last !== markdown) {
      const previous = preview.scrollTop
      try {
        headings = renderMarkdown(body, markdown)
      } catch {
        // 解析异常也要允许阅读和编辑原文。
        headings = []
        const fallback = document.createElement('pre')
        fallback.textContent = markdown
        body.replaceChildren('无法预览，以下为 Markdown 原文。', fallback)
      }
      last = markdown
      preview.querySelector('.kb-blank').hidden = !!markdown.trim()
      preview.scrollTop = previous
      const level = headings.reduce((min, h) => Math.min(min, Number(h.tagName[1])), 6)
      const items = headings.map(
        (h, i) =>
          `<button type="button" data-section="${i}" style="--depth:${Number(h.tagName[1]) - level}">${esc(h.textContent.trim() || '无标题')}</button>`,
      )
      outline.innerHTML = `<b>${icon('list', 16)}文档大纲</b>` + (items.join('') || '<small>暂无大纲</small>')
      active = -1
    }
    if (read) preview.scrollTop = distance() * fraction
    schedule()
  }
  function jump(event) {
    const item = event.target.closest('[data-section]')
    if (!item) return
    const heading = headings[Number(item.dataset.section)]
    if (!heading) return
    const go = () => {
      preview.scrollTop += heading.getBoundingClientRect().top - preview.getBoundingClientRect().top - 16
      schedule()
    }
    if (overlay.dialog.open) overlay.close(false, go)
    else go()
  }
  function show() {
    overlay.show(
      `<div class="kb-heading"><h2>文档大纲</h2>${button('cancel', 'x', '关闭大纲')}</div><div class="kb-section-list"></div>`,
    )
    const list = overlay.dialog.querySelector('.kb-section-list')
    for (const item of outline.querySelectorAll('button,small')) list.append(item.cloneNode(true))
    list.querySelector('[aria-current]')?.scrollIntoView({ block: 'nearest' })
  }
  preview.addEventListener('scroll', scroll, { signal, passive: true })
  outline.addEventListener('click', jump, { signal })
  overlay.dialog.addEventListener('click', jump, { signal })
  window.addEventListener('resize', schedule, { signal })
  window.addEventListener('pagehide', persist, { signal })
  signal.addEventListener('abort', () => {
    clearTimeout(timer)
    cancelAnimationFrame(frame)
    persist()
    outline.innerHTML = `<b>${icon('list', 16)}文档大纲</b><small>暂无大纲</small>`
  })
  return { draw, show }
}

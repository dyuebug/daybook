import { icon } from '../../shared/ui.js'

function tool(action, glyph, label) {
  return `<button type="button" data-gallery="${action}" aria-label="${label}" title="${label}">${icon(glyph, 20)}</button>`
}

function gestures(stage, img, indicator, step) {
  const pointers = new Map()
  let scale = 1,
    x = 0,
    y = 0,
    swipe
  const clamp = (value, range) => Math.min(range, Math.max(-range, value))
  function zoom(next, dx = 0, dy = 0) {
    scale = Math.max(1, Math.min(16, next))
    x = clamp(x + dx, Math.max(0, (img.width * scale - stage.clientWidth) / 2))
    y = clamp(y + dy, Math.max(0, (img.height * scale - stage.clientHeight) / 2))
    img.style.transform = `translate(${x}px, ${y}px) scale(${scale})`
    indicator.textContent = Math.round(scale * 100) + '%'
  }
  function distance() {
    const [a, b] = pointers.values()
    return Math.max(1, Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY))
  }
  stage.onpointerdown = (e) => {
    if (e.button !== 0 || e.target.closest('button')) return
    stage.setPointerCapture(e.pointerId)
    pointers.set(e.pointerId, e)
    swipe = pointers.size === 1 && scale === 1 ? e : null
  }
  stage.onpointermove = (e) => {
    const prev = pointers.get(e.pointerId)
    if (!prev) return
    const before = pointers.size === 2 && distance()
    pointers.set(e.pointerId, e)
    if (before) zoom((scale * distance()) / before)
    else if (scale > 1) zoom(scale, e.clientX - prev.clientX, e.clientY - prev.clientY)
  }
  stage.onpointerup =
    stage.onpointercancel =
    stage.onlostpointercapture =
      (e) => {
        if (!pointers.delete(e.pointerId) || !swipe) return
        const dx = e.clientX - swipe.clientX
        const dy = e.clientY - swipe.clientY
        swipe = null
        if (e.type === 'pointerup' && Math.abs(dx) > Math.max(50, Math.abs(dy) * 1.5)) step(dx < 0 ? 1 : -1)
      }
  stage.ondblclick = () => zoom(scale > 1 ? 1 : 2)
  stage.onwheel = (event) => {
    event.preventDefault()
    zoom(scale * (event.deltaY > 0 ? 0.8 : 1.25))
  }
  return (factor) => zoom(factor ? scale * factor : 1)
}

// 沿用目录和大纲的弹层历史项。资源加载由当前文档管理，切换时忽略慢请求。
export function gallery(overlay, items, index) {
  overlay.show(`<section class="kb-gallery" aria-label="图片预览">
    <div class="kb-gallery-tools">
      <span></span>
      ${tool('copy', 'link-2', '复制图片链接')}
      ${tool('download', 'download', '下载图片')}
      ${items[index].remove ? tool('remove', 'trash-2', '移除图片引用') : ''}
      ${tool('close', 'x', '关闭预览')}
    </div>
    <div class="kb-stage"><img draggable="false"><button type="button"></button></div>
    <bdi></bdi>
    <div class="kb-gallery-tools">
      ${tool('prev', 'chevron-left', '上一张')}
      ${tool('out', 'minus', '缩小')}
      <button type="button" data-gallery="reset" aria-label="重置缩放"></button>
      ${tool('in', 'plus', '放大')}
      <a target="_blank" rel="noopener noreferrer" hidden>查看原图</a>
      ${tool('next', 'chevron-right', '下一张')}
    </div>
  </section>`)
  const panel = overlay.dialog.querySelector('.kb-gallery')
  const find = (selector) => panel.querySelector(selector)
  const stage = find('.kb-stage')
  const img = find('img')
  const original = find('a')
  const retry = find('.kb-stage button')
  const zoom = gestures(stage, img, find('[data-gallery=reset]'), show)
  let generation = 0
  function fail() {
    img.hidden = original.hidden = true
    retry.hidden = retry.disabled = false
    retry.textContent = '加载失败，点击重试'
  }
  async function show(delta) {
    const current = ++generation
    index = (index + delta + items.length) % items.length
    const item = items[index]
    find('span').textContent = `${index + 1} / ${items.length}`
    find('bdi').textContent = img.alt = item.label
    img.hidden = original.hidden = true
    retry.hidden = false
    retry.disabled = true
    retry.textContent = '正在加载…'
    zoom(0)
    try {
      const url = await item.url()
      if (!panel.isConnected || current !== generation) return
      const image = new Image()
      image.onload = () => {
        if (!panel.isConnected || current !== generation) return
        img.src = original.href = url
        img.hidden = original.hidden = false
        retry.hidden = true
      }
      image.onerror = () => {
        if (current !== generation || !panel.isConnected) return
        item.reset()
        fail()
      }
      image.src = url
    } catch {
      if (current === generation) fail()
    }
  }
  retry.onclick = () => show(0)
  const actions = {
    prev: () => show(-1),
    next: () => show(1),
    out: () => zoom(0.8),
    in: () => zoom(1.25),
    reset: () => zoom(0),
    copy: async () => {
      const current = generation
      if (!(await items[index].copy()) || current !== generation) return
      const count = find('span')
      count.textContent = '图片链接已复制'
      setTimeout(() => {
        if (current === generation) count.textContent = `${index + 1} / ${items.length}`
      }, 1800)
    },
    download: () => items[index].download(),
    remove: () => {
      if (items[index].remove()) overlay.close()
    },
    close: () => overlay.close(),
  }
  panel.onclick = (event) => {
    const action = event.target.closest('[data-gallery]')?.dataset.gallery
    if (action) actions[action]()
  }
  panel.onkeydown = (event) => {
    if (event.key === 'ArrowLeft') show(-1)
    if (event.key === 'ArrowRight') show(1)
  }
  for (const button of panel.querySelectorAll('[data-gallery=prev],[data-gallery=next]')) {
    button.disabled = items.length === 1
  }
  find('[data-gallery=close]').focus()
  show(0)
}

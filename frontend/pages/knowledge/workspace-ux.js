import { esc, icon } from '../../shared/ui.js'
import { button, preference, remember, ref } from './tree.js'
import { knowledgeScope } from '../../shared/api.js'

const clamp = (value, low, high) => Math.min(Math.max(value, low), high)

// 将临时窄屏折叠和用户偏好分开。根据工作区实际宽度计算，避免应用导航挤占正文。
export function bindPanels(work, mobile, signal, hasDocument) {
  const reader = work.querySelector('.kb-reader')
  const sides = ['left', 'right']
  const panes = {}
  let primary = 'left'
  function layout() {
    if (signal.aborted || mobile.matches) return
    const split = reader.dataset.mode === 'split'
    const available = Math.max(206, work.clientWidth - (split ? 690 : 530))
    const opposite = primary === 'left' ? 'right' : 'left'
    const shown = {
      left: !panes.left.closed,
      right: hasDocument && !panes.right.closed && reader.dataset.mode !== 'edit' && !(split && innerWidth <= 1250),
    }
    if (shown.left && shown.right && available < panes.left.min + panes.right.min) shown[opposite] = false
    const first = panes[primary]
    const maxMain = available - (shown[opposite] ? panes[opposite].min : 0)
    first.width = shown[primary] ? clamp(first.desired, first.min, maxMain) : 0
    const other = panes[opposite]
    other.width = shown[opposite] ? clamp(other.desired, other.min, available - first.width) : 0
    for (const side of sides) {
      const pane = panes[side]
      const second = panes[side === 'left' ? 'right' : 'left']
      const visible = shown[side]
      work.classList.toggle('kb-no-' + side, !visible)
      work.style.setProperty('--kb-' + side + '-size', pane.width + 'px')
      pane.toggle.setAttribute('aria-expanded', String(visible))
      pane.grip.hidden = !visible
      if (!visible) continue
      pane.max = Math.min(430, available - (second.width ? second.min : 0))
      pane.grip.setAttribute('aria-valuemax', String(pane.max))
      pane.grip.setAttribute('aria-valuenow', String(pane.width))
      pane.grip.setAttribute('aria-valuetext', pane.width + ' 像素')
    }
  }
  for (const side of sides) {
    const left = side === 'left'
    const key = side + 'Width'
    const min = left ? 206 : 180
    const normal = left ? 244 : 216
    const amount = Number(preference(key, normal))
    const grip = work.querySelector('[data-resize=' + side + ']')
    const toggle = work.querySelector('[data-kb=' + side + ']')
    const pane = (panes[side] = {
      grip,
      toggle,
      min,
      closed: preference(side, false),
      desired: Number.isFinite(amount) ? clamp(amount, min, 430) : normal,
    })
    toggle.setAttribute('aria-controls', 'kb-' + side + '-panel')
    if (!left && !hasDocument) toggle.hidden = true
    grip.setAttribute('aria-valuemin', String(min))
    const direction = left ? 1 : -1
    let drag
    const change = (width, save) => {
      pane.desired = clamp(width, min, pane.max)
      primary = side
      layout()
      if (save) remember(key, pane.desired)
    }
    grip.onpointerdown = (e) => {
      if (e.button !== 0 || !e.isPrimary) return
      grip.setPointerCapture(e.pointerId)
      drag = { id: e.pointerId, start: e.clientX, initial: pane.width }
      work.classList.add('kb-resizing')
    }
    grip.onpointermove = (e) => {
      if (e.pointerId !== drag?.id) return
      change(drag.initial + direction * (e.clientX - drag.start), false)
    }
    grip.onlostpointercapture = () => {
      if (!drag) return
      drag = null
      work.classList.remove('kb-resizing')
      remember(key, pane.desired)
    }
    grip.ondblclick = () => change(normal, true)
    grip.onkeydown = (e) => {
      const step = direction * (e.shiftKey ? 40 : 12)
      const keys = {
        ArrowLeft: pane.width - step,
        ArrowRight: pane.width + step,
        Home: min,
        End: pane.max,
        Enter: normal,
      }
      if (!Object.hasOwn(keys, e.key)) return
      e.preventDefault()
      change(keys[e.key], true)
    }
  }
  const mode = new MutationObserver(layout)
  mode.observe(reader, { attributes: true, attributeFilter: ['data-mode'] })
  const resize = window.ResizeObserver && new ResizeObserver(layout)
  resize?.observe(work)
  window.addEventListener('resize', layout, { signal })
  mobile.addEventListener('change', layout, { signal })
  signal.addEventListener(
    'abort',
    () => {
      resize?.disconnect()
      mode.disconnect()
    },
    { once: true },
  )
  layout()
  return (side, closed) => {
    panes[side].closed = closed
    if (!closed) primary = side
    remember(side, closed)
    layout()
  }
}

export async function navPicker(key, { overlay, request, visit, bookId, problem }) {
  const books = key === 'book-switch'
  const list = key === 'nav-favorites' ? 'favorites' : 'recent'
  const title = books ? '切换知识库' : list === 'recent' ? '最近访问' : '我的收藏'
  overlay.show(`<div class="kb-nav-list">
    <div class="kb-heading"><h2>${title}</h2>${button('cancel', 'x', '关闭')}</div>
    <input type="search" placeholder="按名称筛选" aria-label="筛选${title}" autofocus>
    <div role="status">正在读取…</div><div class="kb-nav-results"></div>
  </div>`)
  const panel = overlay.dialog.firstElementChild
  if (!panel) return
  const status = panel.querySelector('[role=status]')
  const result = panel.querySelector('.kb-nav-results')
  const input = panel.querySelector('input')
  try {
    const items = books
      ? (await request('books')).map((b) => ({ ...b, kind: 'book', title: b.name }))
      : (await request('home'))[list]
    if (!panel.isConnected) return
    function render() {
      const term = input.value.trim().toLowerCase()
      const rows = items
        .map((item, index) => {
          if (!item.title.toLowerCase().includes(term)) return ''
          const book = item.kind === 'book'
          const current = book && item.id === bookId
          return `<button type="button" data-nav-row="${index}" ${current ? 'aria-current="true"' : ''}>
          ${icon(book ? 'book-open' : 'file-text', 17)}<span><bdi>${esc(item.title)}</bdi>
          <small>${book ? (item.archived ? '已归档' : '知识库') : esc(item.book)}</small></span>${current ? icon('check', 16) : ''}</button>`
        })
        .join('')
      status.textContent = rows ? '' : term ? '未找到匹配项' : '暂无' + title
      result.innerHTML = rows
    }
    input.oninput = render
    input.onkeydown = (e) => {
      if (e.isComposing || !result.firstElementChild) return
      if (e.key === 'Enter') result.firstElementChild.click()
      if (e.key === 'ArrowDown') result.firstElementChild.focus()
    }
    result.onclick = (e) => {
      const item = items[e.target.closest('[data-nav-row]')?.dataset.navRow]
      if (item) visit(item.kind === 'book' ? item.id : item.bookId + '/' + item.id)
    }
    render()
  } catch (e) {
    if (!panel.isConnected) return
    if (e.message === 'PAIR') return problem(e)
    status.textContent = e.message
    result.innerHTML = button(key, 'refresh-cw', '重试', '', true)
  }
}

// 当前文档被删除后会跳回本库，撤销凭据只在本次页面切换间传递。
let recentDelete
export function markDeleted(node) {
  const state = {
    ...ref(node),
    bookId: node.bookId,
    title: node.title,
    owner: knowledgeScope(),
    until: Date.now() + 12000,
  }
  recentDelete = state
  setTimeout(() => {
    if (recentDelete === state) recentDelete = null
  }, 12000)
}
export function showUndo(root, bookId, signal, restore) {
  const state = recentDelete
  recentDelete = null
  if (!state || state.owner !== knowledgeScope() || state.bookId !== bookId || Date.now() >= state.until) return
  root.querySelector('.kb-undo-delete')?.remove()
  const box = document.createElement('div')
  box.className = 'kb-undo-delete'
  box.innerHTML = `<span role="status">「${esc(state.title)}」已移到回收站</span>
    <button type="button" data-kb="undo-delete">撤销</button>
    ${button('hide-undo', 'x', '关闭提示')}`
  root.querySelector('.kb-nav').after(box)
  function dismiss() {
    box.remove()
    clearTimeout(timer)
  }
  const timer = setTimeout(() => {
    if (!box.matches(':focus-within')) dismiss()
    else
      box.addEventListener('focusout', (event) => {
        if (!box.contains(event.relatedTarget)) dismiss()
      })
  }, state.until - Date.now())
  signal.addEventListener('abort', () => clearTimeout(timer), { once: true })
  box.onclick = (e) => {
    const control = e.target.closest('button')
    if (!control) return
    e.stopPropagation()
    if (control.dataset.kb === 'undo-delete' && state.owner === knowledgeScope()) restore(ref(state), dismiss)
    else dismiss()
  }
}

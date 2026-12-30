import { s } from '../../shared/state.js'
import { btn, esc, icon } from '../../shared/ui.js'
import { dialog } from '../../shared/forms.js'

const presets = {
  default: ['默认'],
  work: ['工作', ['priorities', 'timeline', 'tasks', 'focus', 'quick', 'notes', 'documents', 'links', 'notifications', 'sync']],
  life: ['生活', ['habits', 'health', 'water', 'quick', 'timeline', 'countdown', 'finance', 'notes', 'tasks']],
  minimal: ['极简', ['tasks', 'timeline', 'quick', 'habits']],
}
const mobileFirst = ['tasks', 'timeline', 'quick', 'habits', 'health']
const keyFor = (instance, mobile) => `daybook.home.v1.${mobile ? 'mobile' : 'desktop'}.${instance}`

// 存储只保留注册表的 ID、顺序、显隐和尺寸。未登记的条目不参与渲染。
export function normalizeLayout(cards, mobile, value) {
  const remaining = new Map(cards.map((c) => [c.id, c]))
  const list = []
  function add(item) {
    const card = remaining.get(item?.id)
    if (!card) return
    remaining.delete(card.id)
    const fallback = !mobile && card.size === 'wide' ? 'wide' : 'normal'
    const size = ['normal', 'wide'].includes(item.size) ? item.size : fallback
    list.push({ id: card.id, size, hidden: item.hidden === true })
  }
  if (Array.isArray(value)) value.forEach(add)
  if (mobile) mobileFirst.forEach((id) => add({ id }))
  for (const id of remaining.keys()) add({ id })
  if (list.length && list.every((item) => item.hidden)) return normalizeLayout(cards, mobile)
  return list
}

export function presetLayout(cards, mobile, mode) {
  const ids = Object.hasOwn(presets, mode) && presets[mode][1]
  const list = normalizeLayout(cards, mobile, ids ? ids.map((id) => ({ id })) : [])
  if (ids && list.some((item) => ids.includes(item.id))) {
    for (const item of list) item.hidden = !ids.includes(item.id)
  }
  return list
}

function read(cards, instance, mobile) {
  let value
  try {
    if (instance) value = JSON.parse(localStorage.getItem(keyFor(instance, mobile)))
  } catch {
    // 禁用本地存储和损坏的旧偏好都不能阻止首页启动。
  }
  return normalizeLayout(cards, mobile, value)
}

export function homeLayout(cards, instance, mobile) {
  return read(cards, instance, mobile).filter((item) => !item.hidden).map(({ id, size }) => ({ id, size }))
}

function row(item, card, index, count, mobile) {
  const name = esc(card.title)
  const expanded = item.size === 'wide'
  const large = mobile ? '展开' : '通栏'
  const control = (change, text, label, disabled = false) =>
    `<button type="button" data-change="${change}" title="${label}" aria-label="${label}，${name}"${disabled ? ' disabled' : ''}>${text}</button>`
  return `<li data-id="${esc(item.id)}" data-hidden="${item.hidden}">
    <span draggable="true" title="拖动排序"><i aria-hidden="true">⠿</i>${icon(card.icon, 16)}${name}</span>
    ${control('size', expanded ? large : '标准', '切换为' + (expanded ? '标准' : large), item.hidden)}
    ${control('up', icon('chevron-up', 17), '上移', !index)}
    ${control('down', icon('chevron-down', 17), '下移', index === count - 1)}
    ${control('hide', icon(item.hidden ? 'plus' : 'eye', 17), item.hidden ? '添加' : '隐藏')}
  </li>`
}

export function bindDrag(list, move) {
  let from, target
  function mark(row) {
    target?.classList.remove('drop-target')
    target = row
    target?.classList.add('drop-target')
  }
  function finish(row) {
    mark(null)
    if (from && row && from !== row) move(from.dataset.id, row.dataset.id)
    from = null
  }
  list.ondragstart = (event) => {
    from = event.target.closest('li')
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', from.dataset.id)
  }
  list.ondragover = (event) => {
    if (!from) return
    event.preventDefault()
    mark(event.target.closest('li'))
  }
  list.ondrop = (event) => {
    event.preventDefault()
    finish(event.target.closest('li'))
  }
  list.ondragend = () => finish(null)
  // 触屏只在标题上接管拖动，按钮区仍可正常上下滚动。
  list.onpointerdown = (event) => {
    if (event.pointerType !== 'touch' || !event.isPrimary || !event.target.closest('[draggable]')) return
    from = event.target.closest('li')
    list.setPointerCapture(event.pointerId)
  }
  list.onpointermove = (event) => {
    if (!list.hasPointerCapture(event.pointerId)) return
    const rect = list.getBoundingClientRect()
    if (event.clientY < rect.top + 28) list.scrollTop -= 12
    if (event.clientY > rect.bottom - 28) list.scrollTop += 12
    const row = document.elementFromPoint(event.clientX, event.clientY)?.closest('li')
    mark(row && list.contains(row) ? row : null)
  }
  list.onpointerup = (event) => {
    if (list.hasPointerCapture(event.pointerId)) finish(target)
  }
  // 鼠标进入原生拖放时也会发出 pointercancel，此时由 dragend 清理。
  list.onpointercancel = (event) => {
    if (event.pointerType === 'touch' && event.isPrimary) finish(null)
  }
}

export async function editLayout(cards, instance, mobile, onSave) {
  const { modal, show, toast } = await import('../../app/dialog.js')
  if (modal.open || s.page !== 'home' || instance !== s.instance) return
  const device = mobile ? '手机' : '桌面'
  const byId = new Map(cards.map((card) => [card.id, card]))
  let draft = read(cards, instance, mobile)
  const initial = JSON.stringify(draft)
  const modes = Object.entries(presets).map(([key, [label]]) =>
    `<button type="button" data-preset="${key}">${label}</button>`).join('')
  show(dialog('自定义首页 · ' + device, `<div id="home-layout">
    <div class="home-presets" role="group" aria-label="布局预设">${modes}</div>
    <p>拖动标题或用箭头排序。保存仅影响本浏览器的${device}布局。</p>
    <ol aria-label="首页卡片"></ol>
    <div role="status"></div>
    <div class="actions"><button type="button" data-change="reset">恢复默认</button>
      ${btn('close', '取消', 'line')}<button type="button" data-change="save" class="primary">保存布局</button></div>
  </div>`), () => {
    const root = modal.querySelector('#home-layout')
    const list = root.querySelector('ol')
    const status = root.querySelector('[role=status]')
    function draw(index, action) {
      list.innerHTML = draft.map((item, i) => row(item, byId.get(item.id), i, draft.length, mobile)).join('')
      for (const button of root.querySelectorAll('[data-preset]')) {
        const preset = presetLayout(cards, mobile, button.dataset.preset)
        button.setAttribute('aria-pressed', JSON.stringify(draft) === JSON.stringify(preset))
      }
      status.textContent = `已选 ${draft.filter((item) => !item.hidden).length} 张卡片`
      if (index == null) return
      const current = list.children[index]
      // 到达首尾时停在卡片本身，连续按 Enter 不会误触隐藏或反向移动。
      const next = current.querySelector(`[data-change="${action}"]:enabled`) || current
      if (next === current) current.tabIndex = -1
      next.focus({ preventScroll: true })
      current.scrollIntoView({ block: 'nearest' })
    }
    function move(id, target, action) {
      const from = draft.findIndex((item) => item.id === id)
      const to = draft.findIndex((item) => item.id === target)
      if (from < 0 || to < 0) return
      draft.splice(to, 0, ...draft.splice(from, 1))
      draw(to, action)
      status.textContent = `${byId.get(id).title} 已移到第 ${to + 1} 位`
    }
    function save() {
      if (!instance || s.instance !== instance) {
        status.textContent = '当前实例不可用或已切换，请刷新后重新设置。'
        return
      }
      if (initial !== JSON.stringify(read(cards, instance, mobile)) && !confirm('其他标签页已修改首页布局，确定覆盖？')) return
      try {
        localStorage.setItem(keyFor(instance, mobile), JSON.stringify(draft))
      } catch {
        status.textContent = '保存失败，请检查浏览器存储权限和可用空间。'
        return
      }
      modal.close()
      toast(device + '首页布局已保存', 'success')
      onSave()
    }
    root.onclick = (event) => {
      const button = event.target.closest('button')
      if (!button) return
      const { change, preset } = button.dataset
      if (preset || change === 'reset') {
        draft = presetLayout(cards, mobile, preset || 'default')
        draw()
        list.scrollTop = 0
        status.textContent += '，保存后生效。'
        return
      }
      if (change === 'save') return save()
      const id = button.closest('li')?.dataset.id
      const index = draft.findIndex((item) => item.id === id)
      const item = draft[index]
      if (!item) return
      if (change === 'hide') {
        if (!item.hidden && draft.filter((entry) => !entry.hidden).length === 1) {
          status.textContent = '至少保留一张卡片，请先添加其他卡片。'
          return
        }
        item.hidden = !item.hidden
      } else if (change === 'size') item.size = item.size === 'wide' ? 'normal' : 'wide'
      else return move(id, draft[index + (change === 'up' ? -1 : 1)]?.id, change)
      draw(index, change)
    }
    bindDrag(list, move)
    draw()
    const close = () => modal.close()
    window.addEventListener('hashchange', close)
    return () => window.removeEventListener('hashchange', close)
  })
}
